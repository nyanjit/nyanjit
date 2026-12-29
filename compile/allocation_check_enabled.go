//go:build nyanjit_alloc_check

package compile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"sync/atomic"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/regalloc"
	"github.com/nyanjit/nyanjit/ir"
)

const allocationCheckEnabled = true

// The checker consumes the allocated machine stream, not the allocator's
// proposed moves. Residency locations are obligations, never proof that a move
// happened. Tokens denote bits, so a copy preserves a token. A selected result
// introduces a new token; arithmetic and encoder correctness remain the other
// oracles' responsibility.
//
// A separate check covers the final moves in finishPair.
// Direct edges separately track binary32 images. Within a block,
// width tokens do not prove binary32 register
// representation: a 64-bit literal can satisfy a 32-bit use without proving
// riscv64 NaN-boxing or ppc64le's single-precision format in a 64-bit FPR.
// Residency and home metadata still supply obligations. Flags, memory effects,
// encoded slot aliasing and Stream rewrites are outside this model; baseline
// checking covers frames/storage, not full SSA/Var identity, and Online and
// specialized paired386/vector operand reads remain incomplete.
type allocationChecker struct {
	stableSteps int

	homeChecks     *allocationHomeChecks
	loopHomes      *loopConstantHomes
	loopRestores   uint64
	literalTokens  map[string]uint64
	entryHomes     map[int]exportLocation
	callWitnesses  []allocationCallSummary
	slotWrite      map[int]int
	stepWrites     [256]bool
	lastWrite      [256]int
	resultGroup    regalloc.Group
	resultDeclared bool
	inputRegs      [4]physReg
	inputCount     int
	aliasGroup     regalloc.Group
	resultStart    int
	narrowed       map[[2]uint64]uint64
	composites     map[string]uint64
	parts          map[uint64][]uint64
	outgoing       map[uint64]uint64
	err            error
	widths         map[uint64]uint8
	program        machineProgram
	target         machineTarget
	emitter        *physicalEmitter
	alloc          *regalloc.Residency
	regs           [256]uint64
	slots          map[int]uint64
	incoming       map[int]uint64
	values         [][]uint64
	live           []liveValue
	liveSet        []bool
	homes          map[int][]uint64
	constants      map[uint64]uint64
	constantValues map[uint64]uint64
	symbols        map[string]uint64
	next           uint64
	cursor         int
	position       int
	pending        machineInstruction
	pendingRegion  int
	started        bool
	// homePlan and region give the Var homes the block ends with, which
	// every edge out of it keeps (see allocationEdgeChecker.end).
	homePlan *machine.HomePlan
	region   int
}

var allocationCheckTotals struct {
	discardedTrials                                                        atomic.Uint64
	optimizedFrames, baselineFrames, baselinePhysical                      atomic.Uint64
	blocks, selected, physical, calls, homeSets, homeTransitions, findings atomic.Uint64
	cycles, cycleSlots, cycleAllLive, cyclePreservedLive                   atomic.Uint64
}

func newAllocationChecker(p machineProgram, t machineTarget, e *physicalEmitter, a *regalloc.Residency) *allocationChecker {
	c := &allocationChecker{entryHomes: map[int]exportLocation{}, widths: map[uint64]uint8{}, program: p, homePlan: p.HomePlan, target: t, emitter: e, alloc: a, slots: map[int]uint64{}, incoming: map[int]uint64{}, homes: map[int][]uint64{}, constants: map[uint64]uint64{}, symbols: map[string]uint64{}, values: make([][]uint64, len(p.Values)), cursor: len(e.machineStream().Instructions())}
	allocationCheckTotals.blocks.Add(1)
	entryRegs := map[int]int{}
	for id, v := range p.Values {
		if v.EntryReg < 0 || v.Constant {
			continue
		}
		if old, exists := entryRegs[v.EntryReg]; exists && old != id {
			c.err = c.fail(t.RegisterName(physReg(v.EntryReg)), fmt.Sprintf("distinct entry SSA values v%d and v%d share a register", old, id), 1, 0)
		}
		entryRegs[v.EntryReg] = id
	}
	for id, v := range p.Values {
		words := int(v.Words)
		if words == 0 || v.Class == backend.Float || v.Class == backend.Vector {
			words = 1
		}
		if v.Constant {
			c.values[id] = make([]uint64, words)
			for k := range words {
				x := v.Imm
				if t.RegisterBits() == 32 && v.Class == backend.General {
					x = uint64(uint32(x >> uint(32*k)))
				}
				if v.Symbol != "" {
					if t.RegisterBits() == 32 && k > 0 {
						c.values[id][k] = c.constant(0)
					} else {
						c.values[id][k] = c.symbol(v.Symbol)
					}
				} else {
					c.values[id][k] = c.constant(x)
				}
			}
			continue
		}
		g := a.Group(id)
		if v.EntrySlot >= 0 && a.Remaining(id) > 0 {
			home := exportLocation{Slot: v.EntrySlot, Register: -1, Bits: v.Bits}
			if r, ok := g.First(); ok {
				home.Register = int(r)
			}
			c.entryHomes[v.EntrySlot] = home
		}
		loc := a.Locations()[id]
		if g.Words == 0 && v.EntrySlot < 0 && loc.IncomingWords == 0 {
			continue
		}
		c.values[id] = make([]uint64, words)
		c.addLive(id)
		for k := range words {
			tok := uint64(0)
			if k < int(g.Words) {
				tok = c.regs[g.Registers[k]]
			}
			if v.EntrySlot >= 0 {
				tok = c.slots[v.EntrySlot+k]
			}
			if k < int(loc.IncomingWords) {
				tok = c.incoming[loc.Incoming[k]]
			}
			if tok == 0 {
				tok = c.fresh()
			}
			c.values[id][k] = tok
			c.widths[tok] = min(c.width(tok), allocationValueWidth(v, t.RegisterBits()))
			if k < int(g.Words) {
				c.regs[g.Registers[k]] = tok
			}
			if v.EntrySlot >= 0 {
				c.slots[v.EntrySlot+k] = tok
			}
			if k < int(loc.IncomingWords) {
				c.incoming[loc.Incoming[k]] = tok
			}
		}
		if v.EntrySlot >= 0 && (v.Class == backend.Float || v.Class == backend.Vector) {
			for k := range valueStorageWords(v, t.RegisterBits()) {
				c.slots[v.EntrySlot+k] = c.part(c.values[id][0], k)
			}
		}
	}
	// Home slots shared with block entry values have the same symbolic bits.
	if p.HomePlan != nil {
		for id := range p.HomePlan.Slots {
			if h, ok := p.HomePlan.Lookup(p.HomeRegion, id); ok {
				n := 1
				if id < len(p.HomePlan.Words) {
					n = p.HomePlan.Words[id]
				}
				if n < 1 {
					n = 1
				}
				ts := make([]uint64, n)
				for k := range n {
					tok := c.slots[h.Slot+k]
					if h.Register >= 0 {
						tok = c.regs[physReg(h.Register)]
					}
					if tok == 0 {
						tok = c.fresh()
					}
					if h.Register >= 0 && backend.IsVectorRegister(physReg(h.Register)) {
						bits := h.Bits
						if bits == 0 {
							bits = uint8(n) * t.RegisterBits()
						}
						c.widths[tok] = min(c.width(tok), bits)
						ts[k] = c.part(tok, k)
					} else {
						// A slot-only scalar home can occupy less than a
						// word. Reloading its declared width preserves its bits.
						width := t.RegisterBits()
						if h.Register < 0 && h.Bits != 0 {
							width = min(width, h.Bits)
						}
						c.widths[tok] = min(c.width(tok), width)
						ts[k] = tok
					}
					c.slots[h.Slot+k] = ts[k]
					if h.Register >= 0 {
						c.regs[physReg(h.Register)] = tok
					}
				}
				c.homes[id] = ts
			}
		}
	}
	c.loopHomes = e.loopHomes
	if c.loopHomes != nil {
		for _, home := range c.loopHomes.homes {
			if c.regs[home.reg] != 0 && c.err == nil {
				c.err = c.fail(t.RegisterName(home.reg), "conflicting loop entry register", 0, c.regs[home.reg])
			}
		}
		c.seedLoopConstants(c.loopHomes)
	}
	return c
}
func (c *allocationChecker) fresh() uint64 {
	c.next++
	if c.widths == nil {
		c.widths = map[uint64]uint8{}
	}
	c.widths[c.next] = 64
	return c.next
}
func (c *allocationChecker) constant(x uint64) uint64 {
	if t := c.constants[x]; t != 0 {
		return t
	}
	t := c.fresh()
	c.constants[x] = t
	if c.constantValues == nil {
		c.constantValues = map[uint64]uint64{}
	}
	c.constantValues[t] = x
	c.widths[t] = uint8(max(1, bits.Len64(x)))
	return t
}
func (c *allocationChecker) symbol(x string) uint64 {
	if t := c.symbols[x]; t != 0 {
		return t
	}
	t := c.fresh()
	c.symbols[x] = t
	c.widths[t] = c.target.RegisterBits()
	return t
}
func (c *allocationChecker) fail(location, what string, want, got uint64) error {
	if os.Getenv("NYANJIT_ALLOC_CHECK_TRACE") == "1" {
		fmt.Fprintf(os.Stderr, "CHECK selected %+v\n", c.pending)
		fmt.Fprintf(os.Stderr, "CHECK result group=%+v inputs=%d/%v source token=%d width=%d\n", c.resultGroup, c.inputCount, c.inputRegs, c.token(c.pending.A, 0), c.width(c.token(c.pending.A, 0)))
		stream := c.emitter.machineStream().Instructions()
		for i := max(0, c.cursor-8); i < min(len(stream), c.cursor+1); i++ {
			p := stream[i]
			fmt.Fprintf(os.Stderr, "CHECK physical %d op=%d A=%d B=%d C=%d slot=%d imm=%x\n", i, p.Op, p.A, p.B, p.C, p.Slot, p.Imm)
		}
	}
	return fmt.Errorf("%w: %s selected position %d physical position %d: %s lost %s (token %d, found %d)", errAllocationCheck, c.target.Architecture(), c.position, c.cursor, location, what, want, got)
}
func (c *allocationChecker) step(pos int, ins machineInstruction, region, allowed int) error {
	if c.err == nil {
		if err := c.flush(region, allowed); err != nil {
			c.err = err
		}
	}
	c.position = pos
	c.pending = ins
	c.pendingRegion = region
	c.started = true
	c.stepWrites = [256]bool{}
	c.resultDeclared = false
	c.inputCount = 0
	c.aliasGroup = regalloc.Group{}
	c.resultStart = -1
	allocationCheckTotals.selected.Add(1)
	return nil
}
func (c *allocationChecker) end(region, allowed int) error {
	c.region = region
	if c.err == nil {
		if e := c.flush(region, allowed); e != nil {
			c.err = e
		}
	}
	return nil
}
func (c *allocationChecker) token(id, word int) uint64 {
	if id < 0 || id >= len(c.values) || word >= len(c.values[id]) {
		return 0
	}
	return c.values[id][word]
}

// The low word of a token is stable once split, including when
// a later alias narrows its width. Keep only the expected word. The
// backing slot and register still need checking on every step.
type liveValue struct {
	id  int
	low uint64
}

func (c *allocationChecker) addLive(id int) {
	if c.liveSet == nil {
		c.liveSet = make([]bool, len(c.values))
	}
	if !c.liveSet[id] {
		c.liveSet[id] = true
		c.live = append(c.live, liveValue{id: id})
	}
}
func (c *allocationChecker) flush(region, allowed int) error {
	if c.err != nil {
		return c.err
	}
	if !c.started {
		return nil
	}
	ins := c.pending
	stream := c.emitter.machineStream().Instructions()
	for c.cursor < len(stream) {
		p := stream[c.cursor]
		if err := c.physical(p); err != nil {
			return err
		}
		c.cursor++
		allocationCheckTotals.physical.Add(1)
	}
	if c.err != nil {
		return c.err
	}
	if err := c.checkLoopConstants(c.loopHomes); err != nil {
		return err
	}
	if ins.Op == machine.SelectedHomeSet {
		allocationCheckTotals.homeSets.Add(1)
		h, ok := c.program.HomePlan.Lookup(c.pendingRegion, ins.Variable)
		if !ok {
			h = machine.Home{Slot: c.program.HomePlan.Slots[ins.Variable], Register: -1}
		}
		h.Slot += int(ins.Imm) * int(64/c.target.RegisterBits())
		source := c.program.Values[ins.A]
		words := valueStorageWords(source, c.target.RegisterBits())
		if h.Register >= 0 && !backend.IsVectorRegister(physReg(h.Register)) {
			words = 1
		}
		ts := make([]uint64, words)
		for k := range words {
			want := c.token(ins.A, k)
			if source.Class == backend.Float || source.Class == backend.Vector {
				want = c.part(c.token(ins.A, 0), k)
			}
			got := c.slots[h.Slot+k]
			if h.Register >= 0 {
				got = c.regs[physReg(h.Register)]
				want = c.token(ins.A, 0)
			}
			if want != 0 && want != got {
				return c.fail(c.homeName(h, k), fmt.Sprintf("new Var %d word %d", ins.Variable, k), want, got)
			}
			ts[k] = got
			if h.Register >= 0 && backend.IsVectorRegister(physReg(h.Register)) {
				ts[k] = c.part(got, k)
			}
		}
		off := int(ins.Imm) * int(64/c.target.RegisterBits())
		old := c.homes[ins.Variable]
		if c.homeChecks != nil {
			if len(old) < off+words {
				c.homeChecks = nil
			} else {
				c.homeChecks.pending = append(c.homeChecks.pending, ins.Variable)
			}
		}
		for len(old) < off+words {
			old = append(old, 0)
		}
		copy(old[off:off+words], ts)
		c.homes[ins.Variable] = old

	}
	if ins.Op == machine.SelectedHomeBoundary {
		allocationCheckTotals.homeTransitions.Add(1)
	}
	// Old SSA obligations are checked before a new definition is bound. Merely
	// having a spill copy does not license corruption of a resident register.
	for i := 0; i < len(c.live); {
		v := &c.live[i]
		id := v.id
		if c.alloc.Remaining(id) == 0 {
			c.liveSet[id] = false
			last := len(c.live) - 1
			c.live[i] = c.live[last]
			c.live = c.live[:last]
			continue
		}
		i++
		ts := c.values[id]
		if id == ins.Dst {
			v.low = 0
			continue
		}
		if len(ts) == 0 {
			continue
		}
		g := c.alloc.Group(id)
		loc := c.alloc.Locations()[id]
		for k := range int(g.Words) {
			if k >= len(ts) {
				break
			}
			if got := c.regs[g.Registers[k]]; ts[k] != 0 && got != ts[k] {
				return c.fail(c.target.RegisterName(g.Registers[k]), fmt.Sprintf("live SSA v%d word %d", id, k), ts[k], got)
			}
		}
		if loc.Slot >= 0 {
			for k := range int(loc.SlotWords) {
				want := ts[min(k, len(ts)-1)]
				if len(ts) == 1 {
					if k == 0 {
						if v.low == 0 {
							v.low = c.part(ts[0], 0)
						}
						want = v.low
					} else {
						want = c.part(ts[0], k)
					}
				}
				if got := c.slots[loc.Slot+k]; want != 0 && got != want {
					return c.fail(fmt.Sprintf("slot %d", loc.Slot+k), fmt.Sprintf("live SSA v%d word %d", id, k), want, got)
				}
			}
		}
	}
	if ins.Dst >= 0 && ins.Dst < len(c.values) && ins.Op != mConst {
		g := c.resultGroup
		if !c.resultDeclared {
			g = c.alloc.Group(ins.Dst)
		}
		if g.Words > 0 {
			ts := make([]uint64, int(g.Words))
			for k, r := range g.Registers[:g.Words] {
				ts[k] = c.regs[r]
				if (!c.stepWrites[r] || c.resultStart >= 0 && c.lastWrite[r] < c.resultStart) && !c.resultAlias(r, k) {
					return c.fail(c.target.RegisterName(r), fmt.Sprintf("result SSA v%d word %d was not written in its defining step", ins.Dst, k), 1, 0)
				}
				if ts[k] == 0 {
					return c.fail(c.target.RegisterName(r), fmt.Sprintf("result SSA v%d word %d is uninitialized", ins.Dst, k), 1, 0)
				}
				c.widths[ts[k]] = min(c.width(ts[k]), allocationValueWidth(c.program.Values[ins.Dst], c.target.RegisterBits()))

			}
			if ins.Op == machine.SelectedHomeGet {
				want := c.homes[ins.Variable]
				part := int(ins.Imm) * int(64/c.target.RegisterBits())
				for k, t := range ts {
					j := part + k
					if backend.IsVectorRegister(g.Registers[k]) && j < len(want) {
						need := valueStorageWords(c.program.Values[ins.Dst], c.target.RegisterBits())
						if j+need <= len(want) {
							token := c.combine(want[j : j+need])
							if token != 0 && t != token {
								return c.fail(c.target.RegisterName(g.Registers[k]), fmt.Sprintf("Var %d word %d", ins.Variable, j), token, t)
							}
							continue
						}
					}
					if j < len(want) && want[j] != 0 && t != want[j] {
						return c.fail(c.target.RegisterName(g.Registers[k]), fmt.Sprintf("Var %d part %d", ins.Variable, j), want[j], t)
					}
				}
			}
			c.values[ins.Dst] = ts
			if c.alloc.Remaining(ins.Dst) > 0 {
				c.addLive(ins.Dst)
			}
		}
	}
	for _, id := range ins.InputsInto(nil) {
		if c.alloc.Remaining(id) > 0 && len(c.values[id]) > 0 {
			c.addLive(id)
		}
	}
	return c.checkVarHomes(c.program.HomePlan, region, allowed)
}

// While the region and home widths stay fixed, only writes to a slot
// or a Var can change a verified slot obligation. Register homes are
// always checked, including a previously allowed register.
type allocationHomeChecks struct {
	plan      *machine.HomePlan
	region    int
	owners    map[int]int
	registers int
	pending   []int
}

func (c *allocationChecker) writeSlot(slot int, token uint64) {
	c.slots[slot] = token
	if h := c.homeChecks; h != nil {
		if id, ok := h.owners[slot]; ok {
			h.pending = append(h.pending, id)
		}
	}
}

func (c *allocationChecker) checkVarHomes(plan *machine.HomePlan, region, allowed int) error {
	if h := c.homeChecks; h != nil && h.plan == plan && h.region == region {
		for _, id := range h.pending {
			if home, ok := plan.Lookup(region, id); ok {
				if err := c.checkVarHome(id, home, c.homes[id], allowed); err != nil {
					return err
				}
			}
		}
		h.pending = h.pending[:h.registers]
		return nil
	}
	c.homeChecks = nil
	if plan == nil {
		return nil
	}
	var index *allocationHomeChecks
	// Short regions (notably deeply nested scopes) rarely amortize
	// building an index. Count consecutive checks without a transition.
	if region != c.pendingRegion || !c.started {
		c.stableSteps = 0
	} else {
		c.stableSteps++
	}
	if len(c.homes) >= 64 && c.stableSteps >= 16 {
		c.stableSteps = 0
		index = &allocationHomeChecks{plan: plan, region: region, owners: make(map[int]int, len(c.homes))}
	}
	for id, ts := range c.homes {
		h, ok := plan.Lookup(region, id)
		if !ok {
			continue
		}
		if err := c.checkVarHome(id, h, ts, allowed); err != nil {
			return err
		}
		if index != nil {
			if h.Register >= 0 {
				index.pending = append(index.pending, id)
				index.registers++
			} else {
				for k := range ts {
					slot := h.Slot + k
					// Do not assume a one-to-one home layout when checking it.
					if _, shared := index.owners[slot]; shared {
						index = nil
						break
					}
					index.owners[slot] = id
				}
			}
		}
	}
	c.homeChecks = index
	return nil
}

func (c *allocationChecker) checkVarHome(id int, h machine.Home, ts []uint64, allowed int) error {
	if h.Register >= 0 {
		if h.Register == allowed || len(ts) == 0 || ts[0] == 0 {
			return nil
		}
		want := ts[0]
		if backend.IsVectorRegister(physReg(h.Register)) {
			want = c.combine(ts)
		}
		if got := c.regs[physReg(h.Register)]; got != want {
			return c.fail(c.homeName(h, 0), fmt.Sprintf("Var %d part 0", id), want, got)
		}
		return nil
	}
	for k, t := range ts {
		if t != 0 {
			if got := c.slots[h.Slot+k]; got != t {
				return c.fail(c.homeName(h, k), fmt.Sprintf("Var %d part %d", id, k), t, got)
			}
		}
	}
	return nil
}

func (c *allocationChecker) homeName(h machine.Home, word int) string {
	if h.Register >= 0 {
		return c.target.RegisterName(physReg(h.Register))
	}
	return fmt.Sprintf("slot %d", h.Slot+word)
}

func (c *allocationChecker) physical(p machine.Instruction) error {
	if c.loopHomes != nil && allocationCallOp(p) {
		c.loopRestores = c.loopHomes.mask[1]
	}
	resultWidth := c.physicalResultWidth(p)
	defer c.markWrites(p)
	if err := c.physicalReads(p); err != nil {
		return err
	}
	if c.started {
		read := func(r physReg, id, word int) error {
			want := c.token(id, word)
			if want != 0 && c.regs[r] != want {
				return c.fail(c.target.RegisterName(r), fmt.Sprintf("SSA machine operand v%d word %d (including last use)", id, word), want, c.regs[r])
			}
			return nil
		}
		in := c.pending
		if p.Op == machine.OpFloatBinary && in.Op == mFloatBinary || p.Op == machine.OpFloatCompare && in.Op == mFloatCompare {
			if e := read(p.B, in.A, 0); e != nil {
				return e
			}
			if e := read(p.C, in.B, 0); e != nil {
				return e
			}
		}
		if p.Op == machine.OpFloatFMA && in.Op == mFloatFMA {
			if e := read(p.B, in.A, 0); e != nil {
				return e
			}
			if e := read(p.C, in.B, 0); e != nil {
				return e
			}
			if e := read(p.D, in.C, 0); e != nil {
				return e
			}
		}
		if p.Op == machine.OpFloatUnary && in.Op == mFloatUnary || p.Op == machine.OpIntToFloat && in.Op == mIntToFloat || p.Op == machine.OpFloatToInt && in.Op == mFloatToInt {
			if e := read(p.B, in.A, 0); e != nil {
				return e
			}
			if p.Op == machine.OpIntToFloat && c.target.RegisterBits() == 32 && len(c.values[in.A]) > 1 {
				if e := read(p.HighB, in.A, 1); e != nil {
					return e
				}
			}
		}
	}
	switch p.Op {
	case machine.OpMove, machine.OpVectorMove:
		c.regs[p.A] = c.transfer(c.regs[p.B], allocationTransferWidth(p, c.target.RegisterBits()))
		return nil
	case machine.OpFloatMove:
		width := allocationTransferWidth(p, c.target.RegisterBits())

		if c.target.RegisterBits() == 32 && width == 64 {
			if backend.IsVectorRegister(p.A) && !backend.IsVectorRegister(p.B) {
				c.regs[p.A] = c.combine([]uint64{c.regs[p.B], c.regs[p.HighB]})
			} else if !backend.IsVectorRegister(p.A) && backend.IsVectorRegister(p.B) {
				c.regs[p.A], c.regs[p.HighA] = c.part(c.regs[p.B], 0), c.part(c.regs[p.B], 1)
			} else if !backend.IsVectorRegister(p.A) {
				c.regs[p.A], c.regs[p.HighA] = c.regs[p.B], c.regs[p.HighB]
			} else {
				c.regs[p.A] = c.transfer(c.regs[p.B], width)
			}
		} else {
			c.regs[p.A] = c.transfer(c.regs[p.B], width)
		}
		return nil
	case machine.OpSpill, machine.OpFloatSpill, machine.OpVectorSpill, machine.OpSaveCFloat, machine.OpSaveCVector:
		n := spillSlotWords(p.Op, p.Bits, int(c.target.RegisterBits()))
		for k := range n {
			c.writeSlot(p.Slot+k, c.part(c.transfer(c.regs[p.A], allocationTransferWidth(p, c.target.RegisterBits())), k))
		}
		return nil
	case machine.OpReload, machine.OpFloatReload, machine.OpVectorReload, machine.OpRestoreCFloat, machine.OpRestoreCVector:
		ts := make([]uint64, spillSlotWords(p.Op, p.Bits, int(c.target.RegisterBits())))
		for k := range ts {
			ts[k] = c.slots[p.Slot+k]
		}
		c.regs[p.A] = c.transfer(c.combine(ts), allocationTransferWidth(p, c.target.RegisterBits()))
		return nil
	case machine.OpNarrow:
		tok := c.regs[p.B]
		w := uint8(p.Imm)
		if w >= c.width(tok) {
			c.regs[p.A] = tok
		} else {
			c.regs[p.A] = c.transfer(tok, w)
		}
		return nil
	case machine.OpSignExtend:
		tok := c.regs[p.B]
		w := uint8(p.Imm)
		if w == 64 || w > c.width(tok) {
			c.regs[p.A] = tok
		} else {
			c.regs[p.A] = c.fresh()
		}
		return nil
	case machine.OpLoadIncoming:
		c.regs[p.A] = c.incoming[int(p.Imm)]
		return nil
	case machine.OpConst:
		c.regs[p.A] = c.constant(p.Imm)
		return nil
	case machine.OpSymbol:
		c.regs[p.A] = c.symbol(p.Symbol)
		if c.target.RegisterBits() == 32 && p.Bits == 64 {
			c.regs[p.HighA] = c.constant(0)
		}
		return nil
	case machine.OpLiteralLoad:
		width := p.Bits
		if width == 0 {
			width = uint8(len(p.Data) * 8)
		}
		if width > 64 {
			if c.literalTokens == nil {
				c.literalTokens = map[string]uint64{}
			}
			key := string([]byte{width}) + string(p.Data)
			tok := c.literalTokens[key]
			if tok == 0 {
				tok = c.fresh()
				c.widths[tok] = width
				c.literalTokens[key] = tok
			}
			c.regs[p.A] = tok
			return nil
		}
		x := uint64(0)
		if len(p.Data) >= 8 {
			x = binary.LittleEndian.Uint64(p.Data)
		} else if len(p.Data) >= 4 {
			x = uint64(binary.LittleEndian.Uint32(p.Data))
		}
		c.regs[p.A] = c.constant(x)
		return nil
	case machine.OpStoreOffset:
		if c.target.Architecture() == "386" && p.A == 4 {
			if c.outgoing == nil {
				c.outgoing = map[uint64]uint64{}
			}
			c.outgoing[p.Disp] = c.regs[p.B]
		}
		return nil
	case machine.OpCallC, machine.OpCallSymbol, machine.OpCallGo, machine.OpSyscall:
		allocationCheckTotals.calls.Add(1)
		if err := c.call(p); err != nil {
			return err
		}
		return nil
	case machine.OpSaveLink:
		if r, ok := c.target.ReturnAddress().GeneralRegister(); ok {
			c.writeSlot(p.Slot, c.regs[r])
		}
		return nil
	case machine.OpRestoreLink:
		if r, ok := c.target.ReturnAddress().GeneralRegister(); ok {
			c.regs[r] = c.slots[p.Slot]
		}
		return nil
	case machine.OpStore8, machine.OpStore16, machine.OpStore32, machine.OpStore64, machine.OpStoreAddress, machine.OpCompareImmediate, machine.OpCompareRegister, machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop, machine.OpReturn, machine.OpFrameEnter, machine.OpFrameLeave, machine.OpBarrier, machine.OpPrefetch, machine.OpHint, machine.OpLiteralData, machine.OpSaveCondition, machine.OpRestoreCondition, machine.OpSetCount, machine.OpTailCall:
		// Memory stores through arbitrary IR pointers do not address allocator
		// spill storage. Explicit spill opcodes above are the only slot writes.
	case machine.OpAtomic:
		if p.Arithmetic != ir.OpAtomicStore {
			c.regs[p.A] = c.fresh()
			c.widths[c.regs[p.A]] = min(p.Bits, c.target.RegisterBits())
			if c.target.RegisterBits() == 32 && p.Bits == 64 {
				c.regs[p.HighA] = c.fresh()
				c.widths[c.regs[p.HighA]] = 32
			}
		}
	case machine.OpVector:
		// An untyped VZero is also the arm64 scalar +0 literal form.
		// Its low scalar bits are exactly the canonical zero token.
		if p.Arithmetic == ir.OpVZero && p.VectorType.Kind == ir.InvalidKind {
			c.regs[p.A] = c.constant(0)
			return nil
		}
		if p.Arithmetic != ir.OpVStore {
			c.regs[p.A] = c.fresh()
			c.widths[c.regs[p.A]] = resultWidth
			if c.target.RegisterBits() == 32 && p.Arithmetic == ir.OpVExtract && p.Bits == 64 {
				c.regs[p.HighA] = c.fresh()
				c.widths[c.regs[p.HighA]] = 32
			}
		}
	case machine.OpMulWide:
		c.regs[0], c.regs[2] = c.fresh(), c.fresh()
		c.widths[c.regs[0]], c.widths[c.regs[2]] = 32, 32
	default:
		c.regs[p.A] = c.fresh()
		c.widths[c.regs[p.A]] = resultWidth
		if c.target.RegisterBits() == 32 && p.Bits == 64 && (p.Op == machine.OpFloatToInt || p.Op == machine.OpDivide || p.Op == machine.OpShift || p.Op == machine.OpShiftBy) {
			c.regs[p.HighA] = c.fresh()
		}
	}
	if provider, ok := c.target.(interface {
		ImplicitWrites(machine.Instruction) []backend.Register
	}); ok {
		for _, r := range provider.ImplicitWrites(p) {
			if c.target.Architecture() == "amd64" {
				if p.Op == machine.OpShiftBy && (p.Arithmetic == ir.OpRotateLeft || p.Arithmetic == ir.OpRotateRight) && r == 11 {
					continue
				}
				if p.Op == machine.OpMulHigh {
					if t, ok := c.target.(*amd64Target); ok {
						if t.profile.Has("bmi2") && r == 0 || !t.profile.Has("bmi2") && r == 11 {
							continue
						}
					}
				}
				if p.Op == machine.OpCountZeros {
					if t, ok := c.target.(*amd64Target); ok {
						if p.Arithmetic == ir.OpLeadingZeros && t.profile.Has("lzcnt") || p.Arithmetic == ir.OpTrailingZeros && p.Bits >= 32 && t.profile.Has("bmi1") {
							continue
						}
					}
				}
			}
			if r != p.A {
				c.regs[r] = c.fresh()
			}
		}
	}
	return nil
}
func (c *allocationChecker) call(p machine.Instruction) error {
	ins := c.pending
	flavor, kind := abi.C, abi.FunctionCall
	if p.Op == machine.OpCallGo {
		flavor = abi.Go
	}
	if p.Op == machine.OpSyscall {
		kind = abi.SystemCall
	}
	words := selectedArgumentWordsInto(c.program, ins.Args[1:], nil)
	effect, e := abi.PreflightCall(callSpec(c.target.Architecture(), kind, flavor, len(ins.Args)-1, words, floatPassing(ins.Imm)))
	if e != nil {
		return e
	}
	names := physicalRegistersByArchitecture[c.target.Architecture()]
	// Every fixed argument is checked before applying the call's clobber set.
	// Stack-passed 386 arguments have a separate outgoing area, not spill slots.
	if c.target.Architecture() != "386" || kind == abi.SystemCall {
		for i, id := range ins.Args {
			name := effect.NumberRegister
			if i == 0 && kind == abi.FunctionCall {
				if p.Op == machine.OpCallSymbol {
					continue // a direct call takes no target register
				}
				name = c.target.RegisterName(c.target.CallTargetRegister())
			}
			if i > 0 {
				if i-1 >= len(effect.ArgumentRegisters) {
					continue
				}
				name = effect.ArgumentRegisters[i-1]
			}
			r, ok := names[name]
			if !ok {
				continue
			}
			want := c.token(id, 0)
			if want != 0 && c.regs[r] != want {
				return c.fail(name, fmt.Sprintf("call operand v%d argument %d", id, i-1), want, c.regs[r])
			}
		}
	}

	if c.target.Architecture() == "386" && kind == abi.FunctionCall {
		if want := c.token(ins.Args[0], 0); want != 0 && want != c.regs[0] {
			return c.fail("EAX", fmt.Sprintf("call target v%d", ins.Args[0]), want, c.regs[0])
		}
		off := uint64(0)
		for i, id := range ins.Args[1:] {
			for k := 0; k < words[i]; k++ {
				want := c.token(id, k)
				if want != 0 {
					if got := c.outgoing[off]; got != want {
						return c.fail(fmt.Sprintf("outgoing stack offset %d", off), fmt.Sprintf("call argument %d v%d word %d", i, id, k), want, got)
					}
				}
				off += 4
			}
		}
	}
	summary := c.callSummary(p)
	c.callWitnesses = append(c.callWitnesses, summary)
	for _, r := range summary.clobbers {
		c.regs[r] = c.fresh()
	}
	for r, tok := range c.regs {
		if summary.custom {
			continue
		}
		if limit := allocationIndependentPreservedBits(c.target, p, physReg(r)); limit > 0 && c.width(tok) > limit {
			c.regs[r] = c.fresh()
		}
	}
	return nil
}

var _ = ir.OpConst

func (c *allocationChecker) advance() error {
	if c.err != nil {
		return c.err
	}
	stream := c.emitter.machineStream().Instructions()
	for c.cursor < len(stream) {
		if err := c.physical(stream[c.cursor]); err != nil {
			c.err = err
			return err
		}
		c.cursor++
		allocationCheckTotals.physical.Add(1)
	}
	// markWrites records its findings, such as a write into a reserved
	// constant home, in c.err.
	return c.err
}
func (c *allocationChecker) operands(ids []int, regs []physReg, flags bool) (err error) {
	c.inputCount = copy(c.inputRegs[:], regs)
	if len(regs) > 0 {
		c.aliasGroup = regalloc.SingleRegister(regs[0])
	}
	defer func() {
		if err != nil {
			c.err = err
			err = nil
		}
	}()
	if e := c.advance(); e != nil {
		return e
	}
	for k, id := range ids {
		if flags && k == 0 {
			continue
		}
		want := c.token(id, 0)
		if want != 0 && want != c.regs[regs[k]] {
			return c.fail(c.target.RegisterName(regs[k]), fmt.Sprintf("SSA operand v%d (including last use)", id), want, c.regs[regs[k]])
		}
	}
	return nil
}

type allocationMoverCheck struct{ checker *allocationChecker }

func (m *allocationMoverCheck) bindChecker(c *allocationChecker) { m.checker = c }
func (m *allocationMoverCheck) checkGroup(id int, g regalloc.Group) {
	c := m.checker
	if c == nil || c.err != nil {
		return
	}
	if e := c.advance(); e != nil {
		return
	}
	for k, r := range g.Registers[:g.Words] {
		want := c.token(id, k)
		if want != 0 && c.regs[r] != want {
			c.err = c.fail(c.target.RegisterName(r), fmt.Sprintf("SSA transfer v%d word %d (including last use)", id, k), want, c.regs[r])
			return
		}
	}
}

// Each edge is interpreted from the predecessor's value homes. Requiring each
// outgoing edge to establish the target's formal homes is the join rule: all
// predecessors must satisfy the same label-parameter obligations.
type allocationEdgeChecker struct {
	images                *edgeImages
	vm                    *allocationChecker
	ids, registers, slots []int
	words                 []uint8
	expected              [][]uint64
}

func newAllocationEdgeChecker(t machineTarget, e *physicalEmitter, ids []int, homes map[int]exportLocation, slots map[int]int, registers, destSlots []int, words []uint8) *allocationEdgeChecker {
	vm := &allocationChecker{target: t, emitter: e, slots: map[int]uint64{}, incoming: map[int]uint64{}, constants: map[uint64]uint64{}, symbols: map[string]uint64{}, cursor: len(e.machineStream().Instructions())}
	out := &allocationEdgeChecker{vm: vm, ids: ids, registers: registers, slots: destSlots, words: words, expected: make([][]uint64, len(ids))}
	out.seedImages(homes)
	byID := map[int][]uint64{}
	for i, id := range ids {
		h, ok := homes[id]
		if homes == nil {
			s, exists := slots[id]
			ok = exists
			h = exportLocation{Register: -1, Slot: s}
		}
		if !ok {
			continue
		}
		n := int(words[i])
		if n < 1 {
			n = 1
		}
		ts := byID[id]
		if ts == nil {
			ts = make([]uint64, n)
			for k := range n {
				if h.Constant {
					bits := h.Immediate
					if t.RegisterBits() == 32 {
						bits = uint64(uint32(bits >> uint(32*k)))
					}
					ts[k] = vm.constant(bits)
				} else {
					ts[k] = vm.fresh()
					vm.widths[ts[k]] = t.RegisterBits()
					if h.Bits != 0 {
						vm.widths[ts[k]] = min(h.Bits, t.RegisterBits())
					}
				}
			}
			byID[id] = ts
		}
		out.expected[i] = ts
		if h.Register >= 0 {
			tok := ts[0]
			if backend.IsVectorRegister(physReg(h.Register)) {
				tok = vm.combine(ts)
				if h.Bits != 0 {
					vm.widths[tok] = h.Bits
				}
			}
			vm.regs[physReg(h.Register)] = tok
		} else if h.Slot >= 0 {
			for k, v := range ts {
				vm.slots[h.Slot+k] = v
			}
		}
	}
	return out
}

// catchUp models the code emitted since the last call, which every path
// through the edge runs (a branch's predicate).
func (e *allocationEdgeChecker) catchUp() error {
	if e == nil {
		return nil
	}
	start := e.vm.cursor
	if err := e.vm.advance(); err != nil {
		return err
	}
	if e.images != nil {
		for _, ins := range e.vm.emitter.machineStream().Instructions()[start:e.vm.cursor] {
			e.images.step(ins)
		}
	}
	return nil
}

// skip passes over the code emitted since the last call, which this edge's
// path does not run (the other side of a branch).
func (e *allocationEdgeChecker) skip() {
	if e != nil {
		e.vm.cursor = len(e.vm.emitter.machineStream().Instructions())
	}
}

func (e *allocationEdgeChecker) end() error {
	if err := e.catchUp(); err != nil {
		return err
	}
	// Edges stay in one scope region and edge code writes no Var home.
	if err := e.vm.checkVarHomes(e.vm.homePlan, e.vm.region, -1); err != nil {
		allocationCheckTotals.findings.Add(1)
		return err
	}
	for i, ts := range e.expected {
		for k, want := range ts {
			got := e.vm.slots[e.slots[i]+k]
			where := fmt.Sprintf("slot %d", e.slots[i]+k)
			if e.registers[i] >= 0 {
				if k > 0 {
					break
				}
				got = e.vm.regs[physReg(e.registers[i])]
				if backend.IsVectorRegister(physReg(e.registers[i])) {
					want = e.vm.combine(ts)
				}
				where = e.vm.target.RegisterName(physReg(e.registers[i]))
			}
			if want != got {
				allocationCheckTotals.findings.Add(1)
				return e.vm.fail(where, fmt.Sprintf("label parameter %d from SSA v%d word %d", i, e.ids[i], k), want, got)
			}
		}
	}
	return e.checkImages()
}

func (c *allocationChecker) cycle(available, live, keepers int, temporary bool) {
	if os.Getenv("NYANJIT_ALLOC_CHECK_CYCLES") == "1" {
		fmt.Fprintf(os.Stderr, "CHECK cycle-summary pos=%d eligible=%d live=%d preserved-live=%d register-scratch=%v slot-fallback=%v\n", c.position, available, live, keepers, temporary, !temporary)
	}

	allocationCheckTotals.cycles.Add(1)
	if !temporary {
		allocationCheckTotals.cycleSlots.Add(1)
	}
	if available > 0 && available == live {
		allocationCheckTotals.cycleAllLive.Add(1)
	}
	if keepers > 0 {
		allocationCheckTotals.cyclePreservedLive.Add(1)
	}
}
func (c *allocationChecker) cycleCandidate(r physReg, owner int, home, overwritten bool) {
	if os.Getenv("NYANJIT_ALLOC_CHECK_CYCLES") == "1" {
		remaining, slot := 0, -1
		if owner >= 0 {
			remaining = c.alloc.Remaining(owner)
			slot = c.alloc.Locations()[owner].Slot
		}
		fmt.Fprintf(os.Stderr, "CHECK cycle pos=%d candidate=%s owner=%d remaining=%d slot=%d home=%v clobbered=%v\n", c.position, c.target.RegisterName(r), owner, remaining, slot, home, overwritten)
	}
}

func (c *allocationChecker) width(tok uint64) uint8 {
	if w := c.widths[tok]; w != 0 {
		return w
	}
	return 64
}

func (c *allocationChecker) part(token uint64, word int) uint64 {
	if token == 0 {
		return 0
	}
	if value, ok := c.constantValues[token]; ok {
		shift := uint(word) * uint(c.target.RegisterBits())
		if shift >= 64 {
			return c.constant(0)
		}
		value >>= shift
		if c.target.RegisterBits() == 32 {
			value = uint64(uint32(value))
		}
		return c.constant(value)
	}
	if word > 0 && word*int(c.target.RegisterBits()) >= int(c.width(token)) {
		return c.constant(0)
	}
	if c.width(token) > c.target.RegisterBits() {
		if c.parts == nil {
			c.parts = map[uint64][]uint64{}
		}
		if c.composites == nil {
			c.composites = map[string]uint64{}
		}
		if c.parts[token] == nil {
			n := (int(c.width(token)) + int(c.target.RegisterBits()) - 1) / int(c.target.RegisterBits())
			xs := make([]uint64, n)
			for k := range xs {
				xs[k] = c.fresh()
				c.widths[xs[k]] = min(c.target.RegisterBits(), c.width(token)-uint8(k)*c.target.RegisterBits())
			}
			c.parts[token] = xs
			c.composites[fmt.Sprint(xs)] = token
		}
	}
	if xs := c.parts[token]; word < len(xs) {
		return xs[word]
	}
	return token
}
func (c *allocationChecker) combine(xs []uint64) uint64 {
	if len(xs) == 0 {
		return 0
	}
	same := true
	for _, x := range xs[1:] {
		same = same && x == xs[0]
	}
	if same && len(xs) == 1 {
		return xs[0]
	}
	if len(xs)*int(c.target.RegisterBits()) <= 64 {
		value, known := uint64(0), true
		for k, token := range xs {
			part, ok := c.constantValues[token]
			known = known && ok
			value |= part << (uint(k) * uint(c.target.RegisterBits()))
		}
		if known {
			return c.constant(value)
		}
	}
	if c.composites == nil {
		c.composites = map[string]uint64{}
	}
	if c.parts == nil {
		c.parts = map[uint64][]uint64{}
	}
	key := fmt.Sprint(xs)
	if t := c.composites[key]; t != 0 {
		return t
	}
	t := c.fresh()
	c.composites[key] = t
	c.parts[t] = append([]uint64(nil), xs...)
	width := 0
	for k, x := range xs {
		width = max(width, k*int(c.target.RegisterBits())+int(min(c.width(x), c.target.RegisterBits())))
	}
	c.widths[t] = uint8(width)
	return t
}

var errAllocationCheck = errors.New("allocation checker")

func allocationCheckFailure(err error) bool { return errors.Is(err, errAllocationCheck) }

// checkBlockEntries checks the entry records themselves: within a block no
// two parameters share a register or a slot word, no parameter register is
// a Var home or one of the block's constant homes, and no parameter slot is
// a Var home's.
func checkBlockEntries(e *Emitter, t machineTarget) error {
	for block, entry := range e.entries {
		fail := func(what string) error {
			allocationCheckTotals.findings.Add(1)
			return fmt.Errorf("%w: %s: block %d entry record: %s", errAllocationCheck, t.Architecture(), block, what)
		}
		var registers homeMask
		slots := map[int]bool{}
		for i, r := range entry.registers {
			if r >= 0 {
				switch reg := physReg(r); {
				case registers.contains(reg):
					return fail(fmt.Sprintf("parameter %d shares %s", i, t.RegisterName(reg)))
				case e.claims.varHome(reg):
					return fail(fmt.Sprintf("parameter %d is in Var home %s", i, t.RegisterName(reg)))
				case entry.loop.reserves(reg):
					return fail(fmt.Sprintf("parameter %d is in constant home %s", i, t.RegisterName(reg)))
				}
				registers.add(physReg(r))
			}
			if slot := entry.slots[i]; slot >= 0 {
				for k := range max(1, int(entry.words[i])) {
					if slots[slot+k] || slot+k < e.homeSlots {
						return fail(fmt.Sprintf("parameter %d slot word %d is taken", i, slot+k))
					}
					slots[slot+k] = true
				}
			}
		}
	}
	return nil
}

// A failing speculative allocation is discarded normally. A checker finding
// becomes fatal only if that allocation would otherwise return usable code.
func (c *allocationChecker) allocationResult(err error) error {
	if c.err == nil {
		return err
	}
	if err != nil {
		allocationCheckTotals.discardedTrials.Add(1)
		return err
	}
	allocationCheckTotals.findings.Add(1)
	return c.err
}
func (c *allocationChecker) recordedError() error { return c.err }

// checkPairExit tracks the two source words independently of the allocation
// walk. Even equal values must be safe to move when the registers overlap.
func checkPairExit(code []physicalInsn, low, high, abiLow, abiHigh physReg, scratch, slots int) error {
	regs := map[physReg]int{low: 1, high: 2}
	var saved int
	for _, ins := range code {
		switch ins.Op {
		case pMove:
			regs[ins.A] = regs[ins.B]
		case pSpill, pReload:
			if ins.Slot != scratch || scratch >= slots {
				return fmt.Errorf("%w: invalid pair exit slot %d", errAllocationCheck, ins.Slot)
			}
			if ins.Op == pSpill {
				saved = regs[ins.A]
			} else {
				regs[ins.A] = saved
			}
		default:
			return fmt.Errorf("%w: unexpected pair exit operation %v", errAllocationCheck, ins.Op)
		}
	}
	if regs[abiLow] != 1 || regs[abiHigh] != 2 {
		return fmt.Errorf("%w: pair exit lost a word moving (%d,%d) to (%d,%d)", errAllocationCheck, low, high, abiLow, abiHigh)
	}
	return nil
}
