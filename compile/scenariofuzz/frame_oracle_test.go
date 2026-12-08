package scenariofuzz

// The frame-table oracle (L1): it decodes a unit's linked code with
// golang.org/x/arch, runs it abstractly from the entry along every edge, and
// checks Unit.FrameTable at every instruction boundary it reaches. It tracks
// SP relative to the CFA, SP-relative temporaries (arm64 X17, riscv64 X31,
// loong64 R20, ppc64le R11), constants, the frame's memory words, and which
// callee-saved registers and return address still hold their caller's
// values. At each boundary the row's CFA must equal the simulated SP plus
// CFAOffset, every listed save's word must hold that register's caller value
// (at or above SP), and every tracked register not listed must still hold
// its caller's value. A boundary where SP is lost (a Resume's move to
// another stack) must be Undefined, and an Undefined row must cover such a
// boundary. Returns and tail jumps must restore the entry state. Calls
// clobber the caller-saved registers, the link register and the memory
// below SP.

import (
	"container/heap"
	"encoding/binary"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/moriyoshi/nyanjit/compile"
	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/loong64/loong64asm"
	"golang.org/x/arch/ppc64/ppc64asm"
	"golang.org/x/arch/riscv64/riscv64asm"
	"golang.org/x/arch/x86/x86asm"
)

const (
	foZero uint16 = 0xfffe // a hard-wired zero register
	foNone uint16 = 0xffff // no register: a constant base
)

const (
	fvUnknown uint8 = iota
	fvCaller        // n: the DWARF register whose caller value this is
	fvSP            // n: the address relative to the CFA
	fvConst
)

type foVal struct {
	k uint8
	n int64
}

const (
	feSet          uint8 = iota + 1 // dst = base + imm (foNone: the constant imm)
	feCopy                          // dst = src
	feClobber                       // dst = unknown
	feStore                         // [base+imm] = src, width bytes
	feStoreUnknown                  // [base+imm] = unknown, width bytes
	feLoad                          // dst = [base+imm], width bytes
	feShl                           // dst = base << imm
	feOr                            // dst = base | imm
	feMovk                          // dst = dst with bits [imm2, imm2+16) set to imm
	feStoreIdx                      // [base+idx] = src, width bytes
	feLoadIdx                       // dst = [base+idx], width bytes
	feAddReg                        // dst = base + idx
)

type foEff struct {
	op                  uint8
	dst, src, base, idx uint16
	imm, imm2           int64
	width               int
}

const (
	flFall uint8 = iota
	flJump
	flCond
	flCall
	flRet
	flCondRet
	flIndirect
	flTrap
)

type foInst struct {
	size    int
	text    string
	flow    uint8
	target  int
	reg     uint16 // an indirect jump's register
	effects []foEff
	// tableLoad marks the load of a jump table entry (jtIndex is its index
	// register on arm64 and 386).
	tableLoad bool
	jtIndex   uint16
}

// foArch is one target's oracle.
type foArch struct {
	name     string
	word     int64
	sp, ra   uint16
	entryCFA int64
	raMem    bool
	// align is the instruction alignment of jump-table targets.
	align  int
	decode func(code []byte, pc int) (foInst, error)
	// countReg is the register whose last constant is a jump table's
	// highest index (or foNone: the table load's index register).
	countReg uint16
	// calleeSaved are the C ABI's callee-saved registers, the return
	// address register excluded; alias maps a column to the one the oracle
	// tracks (ppc64le CR3 and CR4 to CR2).
	calleeSaved []uint16
	alias       func(uint16) uint16
	// linkReg is the link register a call writes.
	linkReg uint16
	// all are the registers the oracle starts with their caller values.
	all []uint16
}

func (a *foArch) col(c uint16) uint16 {
	if a.alias != nil {
		return a.alias(c)
	}
	return c
}

// foRegs is the number of register columns the oracle tracks.
const foRegs = 128

type foState struct {
	regs [foRegs]foVal
	mem  map[int64]foVal
	// hist holds each register's last constant load, for jump tables.
	hist    map[uint16]int64
	lost    bool
	pending bool   // a jump table entry was just loaded
	index   uint16 // its index register
}

func (s *foState) clone() *foState {
	return &foState{regs: s.regs, mem: cloneMap(s.mem), hist: cloneMap(s.hist), lost: s.lost, pending: s.pending, index: s.index}
}

func cloneMap[K comparable, V any](m map[K]V) map[K]V {
	out := make(map[K]V, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// foUnit is one unit under the oracle.
type foUnit struct {
	a       *foArch
	code    []byte
	table   compile.FrameTable
	tracked []uint16 // the columns checked: callee-saved and the return address
	saved   map[uint16]bool
	// belowSP allows saves below SP (Go's arm64 layout keeps FP there).
	belowSP bool
	visited map[int]*foState
	errs    []string
	// stats
	boundaries, undefined int
	lostAt                []int
	intactUndefined       []int
}

func (u *foUnit) errorf(format string, args ...any) {
	if len(u.errs) < 8 {
		u.errs = append(u.errs, fmt.Sprintf(format, args...))
	}
}

func (u *foUnit) val(s *foState, r uint16) foVal {
	switch r {
	case foZero, foNone:
		return foVal{fvConst, 0}
	}
	if c := u.a.col(r); c < foRegs {
		return s.regs[c]
	}
	return foVal{}
}

func (u *foUnit) set(s *foState, r uint16, v foVal) {
	if r == foZero || r == foNone {
		return
	}
	if r = u.a.col(r); r < foRegs {
		s.regs[r] = v
	}
}

// apply runs the effects of in on s.
func (u *foUnit) apply(s *foState, in *foInst) {
	w := u.a.word
	for _, e := range in.effects {
		switch e.op {
		case feSet:
			b := foVal{fvConst, 0}
			if e.base != foNone {
				b = u.val(s, e.base)
			}
			if b.k == fvSP || b.k == fvConst {
				u.set(s, e.dst, foVal{b.k, b.n + e.imm})
			} else if e.imm == 0 {
				u.set(s, e.dst, b) // a move
			} else {
				u.set(s, e.dst, foVal{})
			}
			if b.k == fvConst || e.base == foNone {
				s.hist[e.dst] = b.n + e.imm
			}
		case feShl, feOr:
			b := u.val(s, e.base)
			if e.imm == 0 {
				u.set(s, e.dst, b) // a move, or ppc64le's ORI 31,31,0 barrier
				continue
			}
			if b.k != fvConst {
				u.set(s, e.dst, foVal{})
				continue
			}
			v := b.n << e.imm
			if e.op == feOr {
				v = b.n | e.imm
			}
			u.set(s, e.dst, foVal{fvConst, v})
			s.hist[e.dst] = v
		case feMovk:
			b := u.val(s, e.dst)
			if b.k != fvConst {
				u.set(s, e.dst, foVal{})
				continue
			}
			v := b.n&^(0xffff<<e.imm2) | e.imm<<e.imm2
			u.set(s, e.dst, foVal{fvConst, v})
			s.hist[e.dst] = v
		case feCopy:
			u.set(s, e.dst, u.val(s, e.src))
		case feClobber:
			u.set(s, e.dst, foVal{})
		case feStore, feStoreUnknown:
			b := u.val(s, e.base)
			if b.k != fvSP {
				continue // not the stack, as far as the oracle knows
			}
			addr := b.n + e.imm
			v := foVal{}
			if e.op == feStore {
				v = u.val(s, e.src)
			}
			if int64(e.width) == w && addr%w == 0 {
				if v.k == fvUnknown {
					delete(s.mem, addr)
				} else {
					s.mem[addr] = v
				}
				continue
			}
			for a := addr &^ (w - 1); a < addr+int64(e.width); a += w {
				delete(s.mem, a)
			}
			if e.op == feStore && e.width == 16 && addr%w == 0 && v.k == fvCaller {
				// A whole vector register's save: its column at the
				// first word.
				s.mem[addr] = v
			}
		case feStoreIdx, feLoadIdx, feAddReg:
			b, x := u.val(s, e.base), u.val(s, e.idx)
			if b.k == fvConst && x.k == fvSP {
				b, x = x, b
			}
			if e.op == feAddReg && b.k == fvConst && x.k == fvConst {
				u.set(s, e.dst, foVal{fvConst, b.n + x.n})
				continue
			}
			if b.k != fvSP || x.k != fvConst {
				if e.op != feStoreIdx {
					u.set(s, e.dst, foVal{})
				}
				continue
			}
			addr := b.n + x.n
			switch e.op {
			case feAddReg:
				u.set(s, e.dst, foVal{fvSP, addr})
			case feLoadIdx:
				u.set(s, e.dst, s.mem[addr])
			default:
				w := u.a.word
				for a := addr &^ (w - 1); a < addr+int64(e.width); a += w {
					delete(s.mem, a)
				}
				if v := u.val(s, e.src); v.k != fvUnknown && (int64(e.width) == w || e.width == 16 && v.k == fvCaller) {
					s.mem[addr] = v
				}
			}
		case feLoad:
			b := u.val(s, e.base)
			if b.k == fvSP && int64(e.width) == w {
				u.set(s, e.dst, s.mem[b.n+e.imm])
			} else if b.k == fvSP && e.width == 16 {
				u.set(s, e.dst, s.mem[b.n+e.imm])
			} else {
				u.set(s, e.dst, foVal{})
			}
		}
	}
	if sp := s.regs[u.a.sp]; sp.k != fvSP {
		s.lost = true
	} else {
		s.lost = false
	}
}

// call clobbers what a call clobbers.
func (u *foUnit) call(s *foState) {
	for r := range s.regs {
		if uint16(r) != u.a.sp && !u.saved[uint16(r)] {
			s.regs[r] = foVal{}
		}
	}
	if sp := s.regs[u.a.sp]; sp.k == fvSP {
		for a := range s.mem {
			if a < sp.n && !u.belowSP {
				delete(s.mem, a)
			}
		}
	}
	s.hist = map[uint16]int64{}
}

func (u *foUnit) row(pc int) *compile.FrameRow {
	rows := u.table.Rows
	i := sort.Search(len(rows), func(i int) bool { return rows[i].Offset > pc }) - 1
	if i < 0 {
		return nil
	}
	return &rows[i]
}

// check compares state s at pc with the table.
func (u *foUnit) check(pc int, s *foState, text string) {
	u.boundaries++
	r := u.row(pc)
	if r == nil {
		u.errorf("%#x: no row", pc)
		return
	}
	if s.lost {
		u.lostAt = append(u.lostAt, pc)
		if !r.Undefined {
			u.errorf("%#x %s: SP is lost, yet the row (at %#x) is not Undefined", pc, text, r.Offset)
		}
		return
	}
	if r.Undefined && u.undescribable(s) {
		// A tracked register's caller value is only in another register
		// (ppc64le's LR in R11 around a BCL): Undefined is the table's
		// only way to say so.
		u.lostAt = append(u.lostAt, pc)
		return
	}
	if r.Undefined {
		u.undefined++
		u.intactUndefined = append(u.intactUndefined, pc)
		return
	}
	sp := s.regs[u.a.sp]
	if r.CFARegister != u.a.sp || int64(r.CFAOffset) != -sp.n {
		u.errorf("%#x %s: CFA is r%d%+d, the code has SP at CFA%+d", pc, text, r.CFARegister, r.CFAOffset, sp.n)
	}
	listed := map[uint16]bool{}
	for k, sv := range r.Saved {
		if k > 0 && r.Saved[k-1].Register >= sv.Register {
			u.errorf("%#x: Saved not in increasing register order", pc)
		}
		listed[sv.Register] = true
		c := u.a.col(sv.Register)
		addr := int64(sv.Offset)
		if got := s.mem[addr]; got.k != fvCaller || uint16(got.n) != c {
			u.errorf("%#x %s: r%d saved at CFA%+d, which holds %v", pc, text, sv.Register, sv.Offset, got)
		}
		if addr < sp.n && !u.belowSP {
			u.errorf("%#x %s: r%d saved at CFA%+d, below SP (CFA%+d)", pc, text, sv.Register, sv.Offset, sp.n)
		}
	}
	for _, c := range u.tracked {
		if listed[c] {
			continue
		}
		if u.a.raMem && c == u.a.ra {
			u.errorf("%#x: the return address is not listed", pc)
			continue
		}
		if v := u.val(s, c); v.k != fvCaller || uint16(v.n) != u.a.col(c) {
			u.errorf("%#x %s: r%d is not listed, and holds %v, not its caller's value", pc, text, c, v)
		}
	}
}

// undescribable reports a state no row can describe: a tracked register
// whose caller value is neither in it nor in a frame word at or above SP.
func (u *foUnit) undescribable(s *foState) bool {
	sp := s.regs[u.a.sp]
	for _, c := range u.tracked {
		col := u.a.col(c)
		if v := u.val(s, c); v.k == fvCaller && uint16(v.n) == col {
			continue
		}
		found := false
		for a, v := range s.mem {
			found = found || v.k == fvCaller && uint16(v.n) == col && a >= sp.n
		}
		if !found {
			return true
		}
	}
	return false
}

// exit checks that a return or a tail jump leaves the entry state.
func (u *foUnit) exit(pc int, s *foState, text string) {
	sp := s.regs[u.a.sp]
	if sp.k != fvSP || sp.n != -u.a.entryCFA {
		u.errorf("%#x %s: exit with SP %v, not CFA%+d", pc, text, sp, -u.a.entryCFA)
		return
	}
	for _, c := range u.tracked {
		if u.a.raMem && c == u.a.ra {
			if v := s.mem[-u.a.entryCFA]; v.k != fvCaller || uint16(v.n) != c {
				u.errorf("%#x %s: exit with the return address slot holding %v", pc, text, v)
			}
			continue
		}
		if v := u.val(s, c); v.k != fvCaller || uint16(v.n) != u.a.col(c) {
			u.errorf("%#x %s: exit with r%d holding %v", pc, text, c, v)
		}
	}
}

// frameKey is the part of a state the table describes, for joins.
func (u *foUnit) frameKey(s *foState) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v %v|", s.lost, s.regs[u.a.sp])
	for _, c := range u.tracked {
		v := u.val(s, c)
		fmt.Fprintf(&b, "%d:%v,", c, v.k == fvCaller && uint16(v.n) == u.a.col(c))
	}
	var slots []int64
	for a, v := range s.mem {
		if v.k == fvCaller {
			slots = append(slots, a)
		}
	}
	slices.Sort(slots)
	for _, a := range slots {
		fmt.Fprintf(&b, "%d=%d;", a, s.mem[a].n)
	}
	return b.String()
}

// meet returns the state that holds at a join of a and b: what both agree
// on. A join keeps only the frame's facts (caller values, SP-relative
// addresses), not constants, so loops settle in a few passes.
func (u *foUnit) meet(pc int, a, b *foState) *foState {
	out := &foState{mem: map[int64]foVal{}, hist: map[uint16]int64{}, lost: a.lost || b.lost,
		pending: a.pending && b.pending && a.index == b.index, index: a.index}
	for r, v := range a.regs {
		if b.regs[r] == v && v.k != fvConst {
			out.regs[r] = v
		}
	}
	for m, v := range a.mem {
		if b.mem[m] == v && v.k != fvConst {
			out.mem[m] = v
		}
	}
	// The last constant loads, which a jump table's count comes from, are
	// kept where they agree; they only shrink.
	for r, v := range a.hist {
		if w, ok := b.hist[r]; ok && w == v {
			out.hist[r] = v
		}
	}
	if !a.lost && !b.lost && a.regs[u.a.sp] != b.regs[u.a.sp] {
		u.errorf("%#x: two SP values meet: %v and %v", pc, a.regs[u.a.sp], b.regs[u.a.sp])
		out.regs[u.a.sp] = a.regs[u.a.sp]
	}
	return out
}

func sameState(a, b *foState) bool {
	if a.lost != b.lost || a.pending != b.pending || a.regs != b.regs || len(a.mem) != len(b.mem) || len(a.hist) != len(b.hist) {
		return false
	}
	for m, v := range a.mem {
		if w, ok := b.mem[m]; !ok || w != v {
			return false
		}
	}
	for r, v := range a.hist {
		if w, ok := b.hist[r]; !ok || w != v {
			return false
		}
	}
	return true
}

// run walks the unit from the entry to a fixed point, then checks every
// boundary it reached with the state that holds there on every path.
func (u *foUnit) run() {
	a := u.a
	t := &u.table
	if len(t.Rows) == 0 || t.Rows[0].Offset != 0 {
		u.errorf("the first row is not at 0")
		return
	}
	for k := 1; k < len(t.Rows); k++ {
		if t.Rows[k].Offset <= t.Rows[k-1].Offset {
			u.errorf("rows out of order at %d", k)
		}
		p, q := t.Rows[k-1], t.Rows[k]
		if p.Undefined == q.Undefined && p.CFARegister == q.CFARegister && p.CFAOffset == q.CFAOffset && slices.Equal(p.Saved, q.Saved) {
			u.errorf("rows %d and %d are equal", k-1, k)
		}
	}
	if last := t.Rows[len(t.Rows)-1].Offset; last >= t.CodeBytes {
		u.errorf("a row at %#x, past the code (%#x)", last, t.CodeBytes)
	}
	if t.ReturnColumn != a.ra {
		u.errorf("return column %d, want %d", t.ReturnColumn, a.ra)
	}
	entry := &foState{mem: map[int64]foVal{}, hist: map[uint16]int64{}}
	entry.regs[a.sp] = foVal{fvSP, -a.entryCFA}
	// Every register starts with its caller's value; only the tracked
	// ones must keep it where no save is listed.
	for _, c := range a.all {
		entry.regs[a.col(c)] = foVal{fvCaller, int64(a.col(c))}
	}
	if a.raMem {
		entry.mem[-a.entryCFA] = foVal{fvCaller, int64(a.ra)}
	}
	states := map[int]*foState{0: entry}
	decoded := map[int]*foInst{}
	work := &foQueue{0}
	queued := map[int]bool{0: true}
	exits := map[int]string{}
	push := func(pc int, s *foState) {
		if pc < 0 || pc >= t.CodeBytes {
			u.errorf("a branch to %#x, outside the code", pc)
			return
		}
		old, ok := states[pc]
		if ok {
			m := u.meet(pc, old, s)
			if sameState(m, old) {
				return
			}
			s = m
		}
		states[pc] = s
		if !queued[pc] {
			queued[pc] = true
			heap.Push(work, pc)
		}
	}
	for steps := 0; work.Len() > 0; steps++ {
		if steps > 4000000 {
			u.errorf("no fixed point")
			return
		}
		pc := heap.Pop(work).(int)
		queued[pc] = false
		s := states[pc]
		in := decoded[pc]
		if in == nil {
			d, err := a.decode(u.code, pc)
			if err != nil {
				u.errorf("%#x: %v", pc, err)
				continue
			}
			in = &d
			decoded[pc] = in
		}
		next := s.clone()
		u.apply(next, in)
		if in.tableLoad {
			next.pending, next.index = true, in.jtIndex
		} else if in.flow != flIndirect && !isAddOnly(in) {
			next.pending = false
		}
		end := pc + in.size
		switch in.flow {
		case flFall:
			push(end, next)
		case flJump:
			push(in.target, next)
		case flCond:
			push(in.target, next.clone())
			push(end, next)
		case flCall:
			u.call(next)
			push(end, next)
		case flRet:
			exits[pc] = in.text
		case flCondRet:
			exits[pc] = in.text
			push(end, next)
		case flTrap:
		case flIndirect:
			switch {
			case s.pending:
				count := a.countReg
				if count == foNone {
					count = s.index
				}
				n, ok := s.hist[count]
				if !ok || n < 1 || n > 1<<16 {
					u.errorf("%#x: a jump table without its count", pc)
					continue
				}
				start := end
				next.pending = false
				for k := 0; k <= int(n); k++ {
					if start+4*k+4 > len(u.code) {
						u.errorf("%#x: a jump table past the code", pc)
						break
					}
					d := int32(binary.LittleEndian.Uint32(u.code[start+4*k:]))
					target := start + int(d)
					if target%a.align != 0 {
						u.errorf("%#x: a misaligned jump table target %#x", pc, target)
						continue
					}
					push(target, next.clone())
				}
			case s.lost || next.lost:
				// A Resume's jump to another stack.
			default:
				exits[pc] = in.text
			}
		}
	}
	pcs := make([]int, 0, len(states))
	for pc := range states {
		pcs = append(pcs, pc)
	}
	slices.Sort(pcs)
	for _, pc := range pcs {
		text := ""
		if in := decoded[pc]; in != nil {
			text = in.text
		}
		u.check(pc, states[pc], text)
	}
	for pc, text := range exits {
		u.exit(pc, states[pc], text)
	}
	// Every Undefined row must cover a boundary where SP was lost.
	for k, r := range t.Rows {
		if !r.Undefined {
			continue
		}
		end := t.CodeBytes
		if k+1 < len(t.Rows) {
			end = t.Rows[k+1].Offset
		}
		covers := false
		for _, pc := range u.lostAt {
			covers = covers || pc >= r.Offset && pc < end
		}
		if !covers {
			u.errorf("an Undefined row at %#x covers no lost boundary", r.Offset)
		}
	}
}

// foQueue is the walk's work list, lowest offset first.
type foQueue []int

func (q foQueue) Len() int           { return len(q) }
func (q foQueue) Less(i, j int) bool { return q[i] < q[j] }
func (q foQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *foQueue) Push(x any)        { *q = append(*q, x.(int)) }
func (q *foQueue) Pop() any {
	old := *q
	x := old[len(old)-1]
	*q = old[:len(old)-1]
	return x
}

// isAddOnly reports an instruction between a jump table's load and its
// jump: an addition, or ppc64le's sign extension and MTCTR.
func isAddOnly(in *foInst) bool {
	t := strings.ToLower(in.text)
	return strings.HasPrefix(t, "add") || strings.HasPrefix(t, "extsw") || strings.HasPrefix(t, "mtspr spreg(9)")
}

// foTracked returns the columns the oracle checks for a unit of abiGo.
func foTracked(a *foArch, abiGo bool) []uint16 {
	if abiGo {
		if a.name == "arm64" {
			return []uint16{29, a.ra}
		}
		return []uint16{a.ra}
	}
	return append(slices.Clone(a.calleeSaved), a.ra)
}

// checkFrameTable runs the oracle over code with table t.
func checkFrameTable(arch string, code []byte, t compile.FrameTable, abiGo bool) (*foUnit, error) {
	a := foArches[arch]
	if a == nil {
		return nil, fmt.Errorf("no oracle for %s", arch)
	}
	if t.CodeBytes > len(code) {
		return nil, fmt.Errorf("CodeBytes %d, code %d", t.CodeBytes, len(code))
	}
	u := &foUnit{a: a, code: code[:t.CodeBytes], table: t, tracked: foTracked(a, abiGo), saved: map[uint16]bool{}, belowSP: abiGo}
	for _, c := range a.calleeSaved {
		u.saved[a.col(c)] = true
	}
	if abiGo {
		u.saved = map[uint16]bool{}
		for _, c := range u.tracked {
			if c != a.ra {
				u.saved[c] = true
			}
		}
	}
	u.run()
	if len(u.errs) > 0 {
		return u, fmt.Errorf("%s", strings.Join(u.errs, "\n"))
	}
	return u, nil
}

func foRange(from, to uint16) []uint16 {
	var out []uint16
	for r := from; r <= to; r++ {
		out = append(out, r)
	}
	return out
}

var foArches = map[string]*foArch{
	"arm64": {name: "arm64", word: 8, sp: 31, ra: 30, align: 4, decode: foARM64, countReg: foNone, linkReg: 30,
		calleeSaved: append(foRange(19, 29), foRange(72, 79)...), all: append(foRange(0, 30), foRange(64, 95)...)},
	"amd64": {name: "amd64", word: 8, sp: 7, ra: 16, entryCFA: 8, raMem: true, align: 1, decode: foX86(64), countReg: foNone,
		calleeSaved: []uint16{3, 6, 12, 13, 14, 15}, all: append(foRange(0, 6), foRange(8, 15)...)},
	"386": {name: "386", word: 4, sp: 4, ra: 8, entryCFA: 4, raMem: true, align: 1, decode: foX86(32), countReg: foNone,
		calleeSaved: []uint16{3, 5, 6, 7}, all: []uint16{0, 1, 2, 3, 5, 6, 7}},
	"riscv64": {name: "riscv64", word: 8, sp: 2, ra: 1, align: 4, decode: foRISCV64, countReg: 31, linkReg: 1,
		calleeSaved: slices.Concat([]uint16{8, 9}, foRange(18, 27), []uint16{40, 41}, foRange(50, 59)), all: append([]uint16{1}, foRange(3, 63)...)},
	"loong64": {name: "loong64", word: 8, sp: 3, ra: 1, align: 4, decode: foLoong64, countReg: 20, linkReg: 1,
		calleeSaved: slices.Concat(foRange(22, 31), foRange(56, 63)), all: append([]uint16{1, 2}, foRange(4, 63)...)},
	"ppc64le": {name: "ppc64le", word: 8, sp: 1, ra: 65, align: 4, decode: foPPC64, countReg: foNone, linkReg: 65,
		calleeSaved: slices.Concat(foRange(14, 31), foRange(46, 63), foRange(97, 108), []uint16{70}),
		all:         slices.Concat([]uint16{0}, foRange(2, 63), foRange(77, 108), []uint16{65, 66, 70}),
		alias: func(c uint16) uint16 {
			if c == 71 || c == 72 {
				return 70
			}
			return c
		}},
}

// ---- arm64 ----

var arm64Mem = regexp.MustCompile(`^\[([^,\]]+)(?:,#(-?\d+))?\](!?)(?:,#(-?\d+))?$`)
var arm64Vector = regexp.MustCompile(`^V(\d+)\.`)
var arm64Imm = regexp.MustCompile(`^#(-?(?:0x)?[0-9a-f]+)(?:, LSL #(\d+))?$`)

func arm64Col(a arm64asm.Arg) (uint16, int, bool) {
	switch r := a.(type) {
	case arm64asm.Reg:
		return arm64RegCol(r)
	case arm64asm.RegSP:
		if arm64asm.Reg(r) == arm64asm.SP || arm64asm.Reg(r) == arm64asm.WSP {
			return 31, 8, true
		}
		return arm64RegCol(arm64asm.Reg(r))
	case arm64asm.RegisterWithArrangement, arm64asm.RegisterWithArrangementAndIndex:
		// Vn.<T> or Vn.<T>[i]: the whole register, conservatively.
		if m := arm64Vector.FindStringSubmatch(r.String()); m != nil {
			return uint16(64 + atoi64(m[1])), 16, true
		}
	}
	return 0, 0, false
}

func arm64RegCol(r arm64asm.Reg) (uint16, int, bool) {
	switch {
	case r >= arm64asm.W0 && r <= arm64asm.W30:
		return uint16(r - arm64asm.W0), 4, true
	case r == arm64asm.WZR:
		return foZero, 4, true
	case r >= arm64asm.X0 && r <= arm64asm.X30:
		return uint16(r - arm64asm.X0), 8, true
	case r == arm64asm.XZR:
		return foZero, 8, true
	case r >= arm64asm.B0 && r <= arm64asm.B31:
		return uint16(64 + r - arm64asm.B0), 1, true
	case r >= arm64asm.H0 && r <= arm64asm.H31:
		return uint16(64 + r - arm64asm.H0), 2, true
	case r >= arm64asm.S0 && r <= arm64asm.S31:
		return uint16(64 + r - arm64asm.S0), 4, true
	case r >= arm64asm.D0 && r <= arm64asm.D31:
		return uint16(64 + r - arm64asm.D0), 8, true
	case r >= arm64asm.Q0 && r <= arm64asm.Q31:
		return uint16(64 + r - arm64asm.Q0), 16, true
	case r >= arm64asm.V0 && r <= arm64asm.V31:
		return uint16(64 + r - arm64asm.V0), 16, true
	}
	return 0, 0, false
}

func atoi64(s string) int64 {
	v, err := strconv.ParseInt(s, 0, 64)
	if err != nil {
		u, err := strconv.ParseUint(s, 0, 64)
		if err != nil {
			panic(fmt.Sprintf("bad immediate %q", s))
		}
		return int64(u)
	}
	return v
}

// arm64Address returns a MemImmediate's base, offset, pre-index and
// post-index amounts.
func arm64Address(a arm64asm.Arg) (base uint16, off int64, pre, post bool, ok bool) {
	m, isMem := a.(arm64asm.MemImmediate)
	if !isMem {
		return 0, 0, false, false, false
	}
	match := arm64Mem.FindStringSubmatch(strings.ReplaceAll(m.String(), " ", ""))
	if match == nil {
		return 0, 0, false, false, false
	}
	base, _, ok = arm64Col(m.Base)
	if !ok {
		return 0, 0, false, false, false
	}
	if match[2] != "" {
		off = atoi64(match[2])
	}
	if match[4] != "" {
		off, post = atoi64(match[4]), true
	}
	return base, off, match[3] == "!", post, true
}

func arm64ImmValue(a arm64asm.Arg) (int64, bool) {
	switch v := a.(type) {
	case arm64asm.Imm:
		return int64(v.Imm), true
	case arm64asm.Imm64:
		return int64(v.Imm), true
	case arm64asm.ImmShift:
		m := arm64Imm.FindStringSubmatch(v.String())
		if m == nil {
			return 0, false
		}
		x := atoi64(m[1])
		if m[2] != "" {
			x <<= atoi64(m[2])
		}
		return x, true
	}
	return 0, false
}

func arm64Target(pc int, a arm64asm.Arg) int {
	return pc + int(a.(arm64asm.PCRel))
}

func foARM64(code []byte, pc int) (foInst, error) {
	if pc+4 > len(code) {
		return foInst{}, fmt.Errorf("truncated")
	}
	inst, err := arm64asm.Decode(code[pc : pc+4])
	if err != nil {
		return foInst{}, fmt.Errorf("arm64 decode %08x: %v", binary.LittleEndian.Uint32(code[pc:]), err)
	}
	in := foInst{size: 4, text: inst.String()}
	args := inst.Args
	name := inst.Op.String()
	dst := func(k int) {
		if c, _, ok := arm64Col(args[k]); ok {
			in.effects = append(in.effects, foEff{op: feClobber, dst: c})
		}
	}
	switch inst.Op {
	case arm64asm.B:
		if _, isCond := args[0].(arm64asm.Cond); isCond {
			in.flow, in.target = flCond, arm64Target(pc, args[1])
		} else {
			in.flow, in.target = flJump, arm64Target(pc, args[0])
		}
		return in, nil
	case arm64asm.CBZ, arm64asm.CBNZ:
		in.flow, in.target = flCond, arm64Target(pc, args[1])
		return in, nil
	case arm64asm.TBZ, arm64asm.TBNZ:
		in.flow, in.target = flCond, arm64Target(pc, args[2])
		return in, nil
	case arm64asm.BL, arm64asm.BLR:
		in.flow = flCall
		return in, nil
	case arm64asm.BR:
		in.flow = flIndirect
		in.reg, _, _ = arm64Col(args[0])
		return in, nil
	case arm64asm.RET:
		in.flow = flRet
		return in, nil
	case arm64asm.BRK, arm64asm.HLT:
		in.flow = flTrap
		return in, nil
	case arm64asm.SVC:
		in.effects = append(in.effects, foEff{op: feClobber, dst: 0})
		return in, nil
	case arm64asm.CMP, arm64asm.CMN, arm64asm.TST, arm64asm.CCMP, arm64asm.CCMN, arm64asm.FCMP, arm64asm.FCMPE, arm64asm.FCCMP, arm64asm.FCCMPE,
		arm64asm.NOP, arm64asm.HINT, arm64asm.YIELD, arm64asm.DMB, arm64asm.DSB, arm64asm.ISB, arm64asm.PRFM, arm64asm.PRFUM, arm64asm.CLREX, arm64asm.MSR:
		return in, nil
	case arm64asm.ADR:
		c, _, _ := arm64Col(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: c, base: foNone, imm: int64(arm64Target(pc, args[1]))})
		return in, nil
	case arm64asm.ADD, arm64asm.SUB:
		d, _, ok1 := arm64Col(args[0])
		b, _, ok2 := arm64Col(args[1])
		imm, ok3 := arm64ImmValue(args[2])
		if ok1 && ok2 && ok3 && args[3] == nil {
			if inst.Op == arm64asm.SUB {
				imm = -imm
			}
			in.effects = append(in.effects, foEff{op: feSet, dst: d, base: b, imm: imm})
		} else {
			dst(0)
		}
		return in, nil
	case arm64asm.MOV:
		d, _, _ := arm64Col(args[0])
		if imm, ok := arm64ImmValue(args[1]); ok {
			in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: imm})
		} else if s, width, ok := arm64Col(args[1]); ok && width == 8 {
			in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: s})
		} else {
			dst(0)
		}
		return in, nil
	case arm64asm.MOVZ, arm64asm.MOVN:
		d, _, _ := arm64Col(args[0])
		if imm, ok := arm64ImmValue(args[1]); ok {
			if inst.Op == arm64asm.MOVN {
				imm = ^imm
			}
			in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: imm})
		} else {
			dst(0)
		}
		return in, nil
	case arm64asm.MOVK:
		d, _, _ := arm64Col(args[0])
		is, ok := args[1].(arm64asm.ImmShift)
		m := arm64Imm.FindStringSubmatch(is.String())
		if ok && m != nil {
			shift := int64(0)
			if m[2] != "" {
				shift = atoi64(m[2])
			}
			in.effects = append(in.effects, foEff{op: feMovk, dst: d, imm: atoi64(m[1]), imm2: shift})
		} else {
			dst(0)
		}
		return in, nil
	}
	switch {
	case strings.HasPrefix(name, "ST") && (strings.HasPrefix(name, "STR") || strings.HasPrefix(name, "STUR") || strings.HasPrefix(name, "STP") || strings.HasPrefix(name, "STNP") || strings.HasPrefix(name, "STLR")):
		pair := strings.HasPrefix(name, "STP") || strings.HasPrefix(name, "STNP")
		memArg := 1
		if pair {
			memArg = 2
		}
		s0, width, _ := arm64Col(args[0])
		switch {
		case strings.HasSuffix(name, "B"):
			width = 1
		case strings.HasSuffix(name, "H"):
			width = 2
		}
		base, off, pre, post, ok := arm64Address(args[memArg])
		if !ok {
			if m, isExt := args[memArg].(arm64asm.MemExtend); isExt {
				_ = m // a register-indexed store: its address is unknown
			}
			return in, nil
		}
		addr := off
		if post {
			addr = 0
		}
		in.effects = append(in.effects, foEff{op: feStore, src: s0, base: base, imm: addr, width: width})
		if pair {
			s1, _, _ := arm64Col(args[1])
			in.effects = append(in.effects, foEff{op: feStore, src: s1, base: base, imm: addr + int64(width), width: width})
		}
		if pre || post {
			in.effects = append(in.effects, foEff{op: feSet, dst: base, base: base, imm: off})
		}
		return in, nil
	case strings.HasPrefix(name, "LDADD") || strings.HasPrefix(name, "LDCLR") || strings.HasPrefix(name, "LDEOR") || strings.HasPrefix(name, "LDSET") ||
		strings.HasPrefix(name, "LDSMAX") || strings.HasPrefix(name, "LDSMIN") || strings.HasPrefix(name, "LDUMAX") || strings.HasPrefix(name, "LDUMIN") || strings.HasPrefix(name, "SWP"):
		dst(1)
		return in, nil
	case strings.HasPrefix(name, "CASP"):
		dst(0)
		dst(1)
		return in, nil
	case strings.HasPrefix(name, "STXR") || strings.HasPrefix(name, "STLXR") || strings.HasPrefix(name, "STXP") || strings.HasPrefix(name, "STLXP"):
		dst(0)
		return in, nil
	case strings.HasPrefix(name, "ST"):
		// Other stores (ST1, STADD, ...): no register written.
		return in, nil
	case strings.HasPrefix(name, "LD"):
		pair := strings.HasPrefix(name, "LDP") || strings.HasPrefix(name, "LDNP") || strings.HasPrefix(name, "LDXP") || strings.HasPrefix(name, "LDAXP")
		memArg := 1
		if pair {
			memArg = 2
		}
		d0, width, _ := arm64Col(args[0])
		if name == "LDRSW" || name == "LDURSW" || strings.HasPrefix(name, "LDRB") || strings.HasPrefix(name, "LDRH") || strings.HasPrefix(name, "LDRS") || strings.HasPrefix(name, "LDURB") || strings.HasPrefix(name, "LDURH") || strings.HasPrefix(name, "LDURS") {
			width = 0 // narrow or sign-extending: the value is not a word
		}
		if name == "LDRSW" {
			if m, isExt := args[1].(arm64asm.MemExtend); isExt {
				in.tableLoad = true
				in.jtIndex, _, _ = arm64Col(m.Index)
			}
		}
		base, off, pre, post, ok := arm64Address(args[memArg])
		if !ok {
			dst(0)
			if pair {
				dst(1)
			}
			return in, nil
		}
		addr := off
		if post {
			addr = 0
		}
		in.effects = append(in.effects, foEff{op: feLoad, dst: d0, base: base, imm: addr, width: width})
		if pair {
			d1, w1, _ := arm64Col(args[1])
			in.effects = append(in.effects, foEff{op: feLoad, dst: d1, base: base, imm: addr + int64(w1), width: w1})
		}
		if pre || post {
			in.effects = append(in.effects, foEff{op: feSet, dst: base, base: base, imm: off})
		}
		return in, nil
	}
	dst(0)
	return in, nil
}

// ---- x86 ----

var x86Cols64 = map[x86asm.Reg]uint16{}
var x86Cols32 = map[x86asm.Reg]uint16{}

func init() {
	order64 := []uint16{0, 2, 1, 3, 7, 6, 4, 5} // RAX RCX RDX RBX RSP RBP RSI RDI
	groups := [][]x86asm.Reg{
		{x86asm.AL, x86asm.CL, x86asm.DL, x86asm.BL, x86asm.SPB, x86asm.BPB, x86asm.SIB, x86asm.DIB, x86asm.R8B, x86asm.R9B, x86asm.R10B, x86asm.R11B, x86asm.R12B, x86asm.R13B, x86asm.R14B, x86asm.R15B},
		{x86asm.AX, x86asm.CX, x86asm.DX, x86asm.BX, x86asm.SP, x86asm.BP, x86asm.SI, x86asm.DI, x86asm.R8W, x86asm.R9W, x86asm.R10W, x86asm.R11W, x86asm.R12W, x86asm.R13W, x86asm.R14W, x86asm.R15W},
		{x86asm.EAX, x86asm.ECX, x86asm.EDX, x86asm.EBX, x86asm.ESP, x86asm.EBP, x86asm.ESI, x86asm.EDI, x86asm.R8L, x86asm.R9L, x86asm.R10L, x86asm.R11L, x86asm.R12L, x86asm.R13L, x86asm.R14L, x86asm.R15L},
		{x86asm.RAX, x86asm.RCX, x86asm.RDX, x86asm.RBX, x86asm.RSP, x86asm.RBP, x86asm.RSI, x86asm.RDI, x86asm.R8, x86asm.R9, x86asm.R10, x86asm.R11, x86asm.R12, x86asm.R13, x86asm.R14, x86asm.R15},
	}
	for _, g := range groups {
		for k, r := range g {
			if k < 8 {
				x86Cols64[r] = order64[k]
				x86Cols32[r] = uint16(k)
			} else {
				x86Cols64[r] = uint16(k)
			}
		}
	}
	for k, r := range []x86asm.Reg{x86asm.AH, x86asm.CH, x86asm.DH, x86asm.BH} {
		x86Cols64[r] = order64[k]
		x86Cols32[r] = uint16(k)
	}
	for k := range 16 {
		x86Cols64[x86asm.X0+x86asm.Reg(k)] = uint16(17 + k)
		x86Cols32[x86asm.X0+x86asm.Reg(k)] = uint16(21 + k)
	}
}

func x86RegWidth(r x86asm.Reg) int {
	switch {
	case r >= x86asm.AL && r <= x86asm.R15B:
		return 1
	case r >= x86asm.AX && r <= x86asm.R15W:
		return 2
	case r >= x86asm.EAX && r <= x86asm.R15L:
		return 4
	case r >= x86asm.RAX && r <= x86asm.R15:
		return 8
	}
	return 16
}

func foX86(mode int) func([]byte, int) (foInst, error) {
	cols := x86Cols64
	word := 8
	sp, ax, dx, cx := uint16(7), uint16(0), uint16(1), uint16(2)
	if mode == 32 {
		cols, word, sp, cx, dx = x86Cols32, 4, 4, 1, 2
	}
	return func(code []byte, pc int) (foInst, error) {
		inst, err := x86asm.Decode(code[pc:], mode)
		if err != nil {
			return foInst{}, fmt.Errorf("x86 decode % x: %v", code[pc:min(pc+8, len(code))], err)
		}
		in := foInst{size: inst.Len, text: x86asm.IntelSyntax(inst, uint64(pc), nil)}
		args := inst.Args
		col := func(a x86asm.Arg) (uint16, int, bool) {
			r, ok := a.(x86asm.Reg)
			if !ok {
				return 0, 0, false
			}
			c, ok := cols[r]
			return c, x86RegWidth(r), ok
		}
		clobber := func(c uint16) { in.effects = append(in.effects, foEff{op: feClobber, dst: c}) }
		dst := func(a x86asm.Arg) {
			if c, _, ok := col(a); ok {
				clobber(c)
			} else if m, ok := a.(x86asm.Mem); ok {
				in.effects = append(in.effects, x86Store(m, cols, foNone, inst.MemBytes, true, pc, inst.Len)...)
			}
		}
		rel := func(a x86asm.Arg) int { return pc + inst.Len + int(a.(x86asm.Rel)) }
		switch inst.Op {
		case x86asm.JMP:
			if _, ok := args[0].(x86asm.Rel); ok {
				in.flow, in.target = flJump, rel(args[0])
			} else {
				in.flow = flIndirect
				in.reg, _, _ = col(args[0])
			}
			return in, nil
		case x86asm.JA, x86asm.JAE, x86asm.JB, x86asm.JBE, x86asm.JE, x86asm.JG, x86asm.JGE, x86asm.JL, x86asm.JLE, x86asm.JNE,
			x86asm.JNO, x86asm.JNP, x86asm.JNS, x86asm.JO, x86asm.JP, x86asm.JS, x86asm.JCXZ, x86asm.JECXZ, x86asm.JRCXZ:
			in.flow, in.target = flCond, rel(args[0])
			return in, nil
		case x86asm.CALL:
			if r, ok := args[0].(x86asm.Rel); ok && r == 0 {
				// CALL to the next instruction: a push of its address.
				in.effects = append(in.effects, foEff{op: feSet, dst: sp, base: sp, imm: -int64(word)},
					foEff{op: feStore, src: foNone, base: sp, width: word})
				return in, nil
			}
			in.flow = flCall
			return in, nil
		case x86asm.RET:
			in.flow = flRet
			return in, nil
		case x86asm.UD2, x86asm.HLT, x86asm.INT:
			if inst.Op == x86asm.INT {
				clobber(ax)
				return in, nil
			}
			in.flow = flTrap
			return in, nil
		case x86asm.PUSH:
			src := foNone
			if c, _, ok := col(args[0]); ok {
				src = c
			}
			in.effects = append(in.effects, foEff{op: feSet, dst: sp, base: sp, imm: -int64(word)},
				foEff{op: feStore, src: src, base: sp, width: word})
			if src == foNone {
				in.effects[1].op = feStoreUnknown
			}
			return in, nil
		case x86asm.POP:
			c, _, _ := col(args[0])
			in.effects = append(in.effects, foEff{op: feLoad, dst: c, base: sp, width: word},
				foEff{op: feSet, dst: sp, base: sp, imm: int64(word)})
			return in, nil
		case x86asm.CMP, x86asm.TEST, x86asm.BT, x86asm.NOP, x86asm.LFENCE, x86asm.MFENCE, x86asm.SFENCE, x86asm.PAUSE,
			x86asm.PREFETCHT0, x86asm.PREFETCHT1, x86asm.PREFETCHT2, x86asm.PREFETCHNTA, x86asm.PREFETCHW,
			x86asm.UCOMISS, x86asm.UCOMISD, x86asm.COMISS, x86asm.COMISD, x86asm.PTEST:
			return in, nil
		case x86asm.CPUID:
			clobber(ax)
			clobber(cx)
			clobber(dx)
			clobber(3)
			return in, nil
		case x86asm.MUL, x86asm.DIV, x86asm.IDIV, x86asm.RDTSC, x86asm.CDQ, x86asm.CQO, x86asm.CWD, x86asm.CMPXCHG8B, x86asm.CMPXCHG16B:
			clobber(ax)
			clobber(dx)
			if inst.Op == x86asm.CMPXCHG8B || inst.Op == x86asm.CMPXCHG16B {
				dst(args[0])
			}
			return in, nil
		case x86asm.IMUL:
			if args[1] == nil {
				clobber(ax)
				clobber(dx)
				return in, nil
			}
		case x86asm.SYSCALL:
			clobber(ax)
			clobber(cx)
			clobber(11)
			return in, nil
		case x86asm.XCHG, x86asm.XADD:
			dst(args[0])
			dst(args[1])
			return in, nil
		case x86asm.CMPXCHG:
			dst(args[0])
			clobber(ax)
			return in, nil
		case x86asm.STOSB, x86asm.STOSW, x86asm.STOSD, x86asm.STOSQ, x86asm.MOVSB, x86asm.MOVSW, x86asm.MOVSD, x86asm.MOVSQ:
			clobber(cx)
			clobber(cols[x86asm.EDI])
			clobber(cols[x86asm.ESI])
			return in, nil
		case x86asm.LEA:
			d, _, _ := col(args[0])
			m := args[1].(x86asm.Mem)
			switch {
			case m.Index == 0 && m.Base == x86asm.RIP:
				in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(pc+inst.Len) + m.Disp})
			case m.Index == 0 && m.Base != 0:
				if b, _, ok := col(m.Base); ok {
					in.effects = append(in.effects, foEff{op: feSet, dst: d, base: b, imm: m.Disp})
					return in, nil
				}
				clobber(d)
			default:
				clobber(d)
			}
			return in, nil
		case x86asm.MOV:
			if d, width, ok := col(args[0]); ok {
				switch s := args[1].(type) {
				case x86asm.Imm:
					if width >= 4 {
						in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(s)})
						if width == 4 {
							in.effects[0].imm = int64(uint32(s))
						}
						return in, nil
					}
				case x86asm.Reg:
					if sc, sw, ok := col(s); ok && width == word && sw == word {
						in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: sc})
						return in, nil
					}
				case x86asm.Mem:
					if b, ok := x86Base(s, cols); ok && width == word {
						in.effects = append(in.effects, foEff{op: feLoad, dst: d, base: b, imm: s.Disp, width: word})
						return in, nil
					}
				}
				clobber(d)
				return in, nil
			}
			if m, ok := args[0].(x86asm.Mem); ok {
				src := foNone
				known := false
				if c, _, ok := col(args[1]); ok {
					src, known = c, true
				}
				in.effects = append(in.effects, x86Store(m, cols, src, inst.MemBytes, !known, pc, inst.Len)...)
				return in, nil
			}
		case x86asm.MOVSXD:
			if m, ok := args[1].(x86asm.Mem); ok && m.Index != 0 && m.Scale == 4 {
				in.tableLoad = true
				in.jtIndex, _, _ = col(m.Index)
			}
		case x86asm.ADD, x86asm.SUB:
			if d, width, ok := col(args[0]); ok && width == word {
				if imm, ok := args[1].(x86asm.Imm); ok {
					v := int64(imm)
					if inst.Op == x86asm.SUB {
						v = -v
					}
					in.effects = append(in.effects, foEff{op: feSet, dst: d, base: d, imm: v})
					return in, nil
				}
				if m, ok := args[1].(x86asm.Mem); ok && mode == 32 && m.Index != 0 && m.Scale == 4 && inst.Op == x86asm.ADD {
					in.tableLoad = true
					in.jtIndex, _, _ = col(m.Index)
				}
			}
		}
		dst(args[0])
		return in, nil
	}
}

func x86Base(m x86asm.Mem, cols map[x86asm.Reg]uint16) (uint16, bool) {
	if m.Index != 0 || m.Base == 0 || m.Segment != 0 {
		return 0, false
	}
	c, ok := cols[m.Base]
	return c, ok
}

func x86Store(m x86asm.Mem, cols map[x86asm.Reg]uint16, src uint16, width int, unknown bool, pc, size int) []foEff {
	b, ok := x86Base(m, cols)
	if !ok {
		return nil
	}
	op := feStore
	if unknown {
		op = feStoreUnknown
	}
	return []foEff{{op: op, src: src, base: b, imm: m.Disp, width: width}}
}

// ---- riscv64 ----

func rvCol(a riscv64asm.Arg) (uint16, bool) {
	r, ok := a.(riscv64asm.Reg)
	if !ok {
		return 0, false
	}
	switch {
	case r == riscv64asm.X0:
		return foZero, true
	case r >= riscv64asm.X1 && r <= riscv64asm.X31:
		return uint16(r - riscv64asm.X0), true
	case r >= riscv64asm.F0 && r <= riscv64asm.F31:
		return uint16(32 + r - riscv64asm.F0), true
	}
	return 0, false
}

func foRISCV64(code []byte, pc int) (foInst, error) {
	inst, err := riscv64asm.Decode(code[pc:])
	if err != nil {
		return foInst{}, fmt.Errorf("riscv64 decode % x: %v", code[pc:min(pc+4, len(code))], err)
	}
	in := foInst{size: inst.Len, text: riscv64asm.GNUSyntax(inst)}
	args := inst.Args
	name := inst.Op.String()
	clobber := func(k int) {
		if c, ok := rvCol(args[k]); ok {
			in.effects = append(in.effects, foEff{op: feClobber, dst: c})
		}
	}
	simm := func(a riscv64asm.Arg) int64 {
		switch v := a.(type) {
		case riscv64asm.Simm:
			return int64(v.Imm)
		case riscv64asm.Uimm:
			return int64(v.Imm)
		}
		panic(fmt.Sprintf("riscv64 immediate %T", a))
	}
	switch inst.Op {
	case riscv64asm.JAL:
		d, _ := rvCol(args[0])
		target := pc + int(simm(args[1]))
		if d == foZero {
			in.flow, in.target = flJump, target
		} else {
			in.flow = flCall
		}
		return in, nil
	case riscv64asm.JALR:
		d, _ := rvCol(args[0])
		ro := args[1].(riscv64asm.RegOffset)
		base, _ := rvCol(ro.OfsReg)
		switch {
		case d != foZero:
			in.flow = flCall
		case base == 1 && ro.Ofs.Imm == 0:
			in.flow = flRet
		default:
			in.flow, in.reg = flIndirect, base
		}
		return in, nil
	case riscv64asm.BEQ, riscv64asm.BNE, riscv64asm.BLT, riscv64asm.BGE, riscv64asm.BLTU, riscv64asm.BGEU:
		in.flow, in.target = flCond, pc+int(simm(args[2]))
		return in, nil
	case riscv64asm.EBREAK:
		in.flow = flTrap
		return in, nil
	case riscv64asm.ECALL:
		in.effects = append(in.effects, foEff{op: feClobber, dst: 10})
		return in, nil
	case riscv64asm.FENCE, riscv64asm.FENCE_I:
		return in, nil
	case riscv64asm.ADDI:
		d, _ := rvCol(args[0])
		b, _ := rvCol(args[1])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: b, imm: simm(args[2])})
		return in, nil
	case riscv64asm.ADDIW:
		d, _ := rvCol(args[0])
		b, _ := rvCol(args[1])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: b, imm: simm(args[2])})
		return in, nil
	case riscv64asm.LUI:
		d, _ := rvCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(int32(uint32(simm(args[1])) << 12))})
		return in, nil
	case riscv64asm.AUIPC:
		d, _ := rvCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(pc) + int64(int32(uint32(simm(args[1]))<<12))})
		return in, nil
	case riscv64asm.SLLI:
		d, _ := rvCol(args[0])
		b, _ := rvCol(args[1])
		in.effects = append(in.effects, foEff{op: feShl, dst: d, base: b, imm: simm(args[2])})
		return in, nil
	case riscv64asm.SB, riscv64asm.SH, riscv64asm.SW, riscv64asm.SD, riscv64asm.FSW, riscv64asm.FSD:
		s, _ := rvCol(args[0])
		ro := args[1].(riscv64asm.RegOffset)
		b, _ := rvCol(ro.OfsReg)
		width := map[riscv64asm.Op]int{riscv64asm.SB: 1, riscv64asm.SH: 2, riscv64asm.SW: 4, riscv64asm.SD: 8, riscv64asm.FSW: 4, riscv64asm.FSD: 8}[inst.Op]
		in.effects = append(in.effects, foEff{op: feStore, src: s, base: b, imm: int64(ro.Ofs.Imm), width: width})
		return in, nil
	case riscv64asm.LD, riscv64asm.FLD:
		d, _ := rvCol(args[0])
		ro := args[1].(riscv64asm.RegOffset)
		b, _ := rvCol(ro.OfsReg)
		in.effects = append(in.effects, foEff{op: feLoad, dst: d, base: b, imm: int64(ro.Ofs.Imm), width: 8})
		return in, nil
	case riscv64asm.ADD:
		d, _ := rvCol(args[0])
		b, _ := rvCol(args[1])
		x, _ := rvCol(args[2])
		in.effects = append(in.effects, foEff{op: feAddReg, dst: d, base: b, idx: x})
		return in, nil
	case riscv64asm.LW:
		in.tableLoad = true
	}
	if strings.HasPrefix(name, "B") && !strings.HasPrefix(name, "BCLR") && !strings.HasPrefix(name, "BEXT") && !strings.HasPrefix(name, "BINV") && !strings.HasPrefix(name, "BSET") {
		return foInst{}, fmt.Errorf("riscv64: unmodeled branch %s", name)
	}
	clobber(0)
	return in, nil
}

// ---- loong64 ----

func laCol(a loong64asm.Arg) (uint16, bool) {
	r, ok := a.(loong64asm.Reg)
	if !ok {
		return 0, false
	}
	switch {
	case r == loong64asm.R0:
		return foZero, true
	case r >= loong64asm.R1 && r <= loong64asm.R31:
		return uint16(r - loong64asm.R0), true
	case r >= loong64asm.F0 && r <= loong64asm.F31:
		return uint16(32 + r - loong64asm.F0), true
	}
	return 0, false
}

func laImm(a loong64asm.Arg) int64 {
	switch v := a.(type) {
	case loong64asm.Simm16:
		return int64(v.Imm)
	case loong64asm.Simm32:
		return int64(v.Imm)
	case loong64asm.OffsetSimm:
		return int64(v.Imm)
	case loong64asm.Uimm:
		return int64(v.Imm)
	}
	panic(fmt.Sprintf("loong64 immediate %T", a))
}

func foLoong64(code []byte, pc int) (foInst, error) {
	if pc+4 > len(code) {
		return foInst{}, fmt.Errorf("truncated")
	}
	inst, err := loong64asm.Decode(code[pc : pc+4])
	if err != nil {
		return foInst{}, fmt.Errorf("loong64 decode %08x: %v", binary.LittleEndian.Uint32(code[pc:]), err)
	}
	in := foInst{size: 4, text: loong64asm.GNUSyntax(inst)}
	args := inst.Args
	name := inst.Op.String()
	clobber := func(k int) {
		if c, ok := laCol(args[k]); ok {
			in.effects = append(in.effects, foEff{op: feClobber, dst: c})
		}
	}
	switch name {
	case "B":
		in.flow, in.target = flJump, pc+int(laImm(args[0]))
		return in, nil
	case "BL":
		in.flow = flCall
		return in, nil
	case "BEQ", "BNE", "BLT", "BGE", "BLTU", "BGEU":
		in.flow, in.target = flCond, pc+int(laImm(args[2]))
		return in, nil
	case "BEQZ", "BNEZ", "BCEQZ", "BCNEZ":
		in.flow, in.target = flCond, pc+int(laImm(args[1]))
		return in, nil
	case "JIRL":
		d, _ := laCol(args[0])
		b, _ := laCol(args[1])
		switch {
		case d != foZero:
			in.flow = flCall
		case b == 1 && laImm(args[2]) == 0:
			in.flow = flRet
		default:
			in.flow, in.reg = flIndirect, b
		}
		return in, nil
	case "BREAK":
		in.flow = flTrap
		return in, nil
	case "SYSCALL":
		in.effects = append(in.effects, foEff{op: feClobber, dst: 4})
		return in, nil
	case "DBAR", "IBAR", "PRELD", "PRELDX":
		return in, nil
	case "ADDI.D", "ADDI.W":
		d, _ := laCol(args[0])
		b, _ := laCol(args[1])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: b, imm: laImm(args[2])})
		return in, nil
	case "ORI":
		d, _ := laCol(args[0])
		b, _ := laCol(args[1])
		in.effects = append(in.effects, foEff{op: feOr, dst: d, base: b, imm: laImm(args[2])})
		return in, nil
	case "ANDI":
		if d, _ := laCol(args[0]); d == foZero {
			return in, nil // NOP
		}
	case "LU12I.W":
		d, _ := laCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(int32(uint32(laImm(args[1])) << 12))})
		return in, nil
	case "PCADDI":
		d, _ := laCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(pc) + laImm(args[1])<<2})
		return in, nil
	case "PCADDU12I":
		d, _ := laCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: int64(pc) + laImm(args[1])<<12})
		return in, nil
	case "ST.D", "ST.W", "ST.H", "ST.B", "FST.D", "FST.S", "STPTR.D", "STPTR.W":
		s, _ := laCol(args[0])
		b, _ := laCol(args[1])
		width := map[string]int{"ST.D": 8, "ST.W": 4, "ST.H": 2, "ST.B": 1, "FST.D": 8, "FST.S": 4, "STPTR.D": 8, "STPTR.W": 4}[name]
		in.effects = append(in.effects, foEff{op: feStore, src: s, base: b, imm: laImm(args[2]), width: width})
		return in, nil
	case "LD.D", "FLD.D", "LDPTR.D":
		d, _ := laCol(args[0])
		b, _ := laCol(args[1])
		in.effects = append(in.effects, foEff{op: feLoad, dst: d, base: b, imm: laImm(args[2]), width: 8})
		return in, nil
	case "ADD.D":
		d, _ := laCol(args[0])
		b, _ := laCol(args[1])
		x, _ := laCol(args[2])
		in.effects = append(in.effects, foEff{op: feAddReg, dst: d, base: b, idx: x})
		return in, nil
	case "LD.W":
		in.tableLoad = true
	}
	if strings.HasPrefix(name, "ST") || strings.HasPrefix(name, "FST") || strings.HasPrefix(name, "VST") || strings.HasPrefix(name, "XVST") {
		// Indexed and vector stores: their addresses are not tracked.
		return in, nil
	}
	clobber(0)
	return in, nil
}

// ---- ppc64le ----

func ppcCol(a ppc64asm.Arg) (uint16, bool) {
	r, ok := a.(ppc64asm.Reg)
	if !ok {
		return 0, false
	}
	switch {
	case r >= ppc64asm.R0 && r <= ppc64asm.R31:
		return uint16(r - ppc64asm.R0), true
	case r >= ppc64asm.F0 && r <= ppc64asm.F31:
		return uint16(32 + r - ppc64asm.F0), true
	case r >= ppc64asm.V0 && r <= ppc64asm.V31:
		return uint16(77 + r - ppc64asm.V0), true
	case r >= ppc64asm.VS0 && r <= ppc64asm.VS31:
		return uint16(32 + r - ppc64asm.VS0), true
	case r >= ppc64asm.VS32 && r <= ppc64asm.VS63:
		return uint16(77 + r - ppc64asm.VS32), true
	}
	return 0, false
}

// ppcBase is a D-form base: R0 reads as zero.
func ppcBase(a ppc64asm.Arg) uint16 {
	c, _ := ppcCol(a)
	if c == 0 {
		return foZero
	}
	return c
}

func ppcImm(a ppc64asm.Arg) int64 {
	switch v := a.(type) {
	case ppc64asm.Imm:
		return int64(v)
	case ppc64asm.Offset:
		return int64(v)
	case ppc64asm.PCRel:
		return int64(v)
	case ppc64asm.Label:
		return int64(v)
	}
	panic(fmt.Sprintf("ppc64 immediate %T", a))
}

func ppcCR(a ppc64asm.Arg) (int, bool) {
	c, ok := a.(ppc64asm.CondReg)
	if !ok || c < ppc64asm.CR0 || c > ppc64asm.CR7 {
		return 0, false
	}
	return int(c - ppc64asm.CR0), true
}

func foPPC64(code []byte, pc int) (foInst, error) {
	if pc+4 > len(code) {
		return foInst{}, fmt.Errorf("truncated")
	}
	inst, err := ppc64asm.Decode(code[pc:pc+4], binary.LittleEndian)
	if err != nil {
		return foInst{}, fmt.Errorf("ppc64 decode %08x: %v", binary.LittleEndian.Uint32(code[pc:]), err)
	}
	in := foInst{size: 4, text: inst.String()}
	args := inst.Args
	name := inst.Op.String()
	clobber := func(c uint16) { in.effects = append(in.effects, foEff{op: feClobber, dst: c}) }
	branchTarget := func(a ppc64asm.Arg) int {
		if l, ok := a.(ppc64asm.Label); ok {
			return int(l)
		}
		return pc + int(ppcImm(a))
	}
	always := func() bool { return args[0] != nil && ppcImm(args[0])&0x14 == 0x14 }
	switch name {
	case "b":
		in.flow, in.target = flJump, branchTarget(args[0])
		return in, nil
	case "bl":
		in.flow = flCall
		return in, nil
	case "bc":
		in.flow, in.target = flCond, branchTarget(args[2])
		if always() {
			in.flow = flJump
		}
		return in, nil
	case "bcl":
		if t := branchTarget(args[2]); t == pc+4 && always() {
			clobber(65) // the local address idiom: LR = the next PC
			return in, nil
		}
		in.flow = flCall
		return in, nil
	case "bclr":
		in.flow = flCondRet
		if always() {
			in.flow = flRet
		}
		return in, nil
	case "bcctr":
		in.flow, in.reg = flIndirect, 66
		return in, nil
	case "bcctrl", "bclrl":
		in.flow = flCall
		return in, nil
	case "sc":
		clobber(3)
		return in, nil
	case "tw", "td":
		if ppcImm(args[0]) == 31 {
			in.flow = flTrap
		}
		return in, nil
	case "twi", "tdi", "sync", "lwsync", "isync", "hwsync", "nop", "dcbt", "dcbtst", "eieio":
		return in, nil
	case "li":
		d, _ := ppcCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: ppcImm(args[1])})
		return in, nil
	case "lis":
		d, _ := ppcCol(args[0])
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: foNone, imm: ppcImm(args[1]) << 16})
		return in, nil
	case "addi", "addis":
		d, _ := ppcCol(args[0])
		imm := ppcImm(args[2])
		if name == "addis" {
			imm <<= 16
		}
		in.effects = append(in.effects, foEff{op: feSet, dst: d, base: ppcBase(args[1]), imm: imm})
		return in, nil
	case "ori", "oris":
		d, _ := ppcCol(args[0])
		s, _ := ppcCol(args[1])
		imm := ppcImm(args[2])
		if name == "oris" {
			imm <<= 16
		}
		in.effects = append(in.effects, foEff{op: feOr, dst: d, base: s, imm: imm})
		return in, nil
	case "mr", "or":
		d, _ := ppcCol(args[0])
		s, _ := ppcCol(args[1])
		if name == "mr" || args[2] == args[1] {
			in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: s})
			return in, nil
		}
	case "mfspr":
		d, _ := ppcCol(args[0])
		switch args[1].(ppc64asm.SpReg) {
		case 8:
			in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: 65})
		case 9:
			in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: 66})
		default:
			clobber(d)
		}
		return in, nil
	case "mtspr":
		s, _ := ppcCol(args[1])
		switch args[0].(ppc64asm.SpReg) {
		case 8:
			in.effects = append(in.effects, foEff{op: feCopy, dst: 65, src: s})
		case 9:
			in.effects = append(in.effects, foEff{op: feCopy, dst: 66, src: s})
		}
		return in, nil
	case "mfcr":
		d, _ := ppcCol(args[0])
		in.effects = append(in.effects, foEff{op: feCopy, dst: d, src: 70})
		return in, nil
	case "mtcrf", "mtocrf":
		s, _ := ppcCol(args[1])
		if ppcImm(args[0])&0x38 != 0 {
			in.effects = append(in.effects, foEff{op: feCopy, dst: 70, src: s})
		}
		return in, nil
	case "std", "stdu", "stw", "stwu", "sth", "stb", "stfd", "stfs", "stfdu":
		s, _ := ppcCol(args[0])
		b := ppcBase(args[2])
		width := map[string]int{"std": 8, "stdu": 8, "stw": 4, "stwu": 4, "sth": 2, "stb": 1, "stfd": 8, "stfs": 4, "stfdu": 8}[name]
		off := ppcImm(args[1])
		in.effects = append(in.effects, foEff{op: feStore, src: s, base: b, imm: off, width: width})
		if strings.HasSuffix(name, "u") {
			in.effects = append(in.effects, foEff{op: feSet, dst: b, base: b, imm: off})
		}
		return in, nil
	case "stdx", "stdux", "stvx":
		s, _ := ppcCol(args[0])
		b := ppcBase(args[1])
		x, _ := ppcCol(args[2])
		// The address is b + x, which the oracle tracks when x is a
		// constant (a scratch register: R11 or R12).
		width := 8
		if name == "stvx" {
			width = 16
		}
		in.effects = append(in.effects, foEff{op: feStoreIdx, src: s, base: b, idx: x, width: width})
		if name == "stdux" {
			in.effects = append(in.effects, foEff{op: feAddReg, dst: b, base: b, idx: x})
		}
		return in, nil
	case "ld", "ldu", "lfd", "lfdu":
		d, _ := ppcCol(args[0])
		b := ppcBase(args[2])
		off := ppcImm(args[1])
		in.effects = append(in.effects, foEff{op: feLoad, dst: d, base: b, imm: off, width: 8})
		if strings.HasSuffix(name, "u") {
			in.effects = append(in.effects, foEff{op: feSet, dst: b, base: b, imm: off})
		}
		return in, nil
	case "lwz":
		// A jump table's entry load (lwz b, 0(b)), kept until bctr.
		in.tableLoad = true
		in.jtIndex, _ = ppcCol(args[0])
	case "lvx", "ldx":
		d, _ := ppcCol(args[0])
		b := ppcBase(args[1])
		x, _ := ppcCol(args[2])
		width := 8
		if name == "lvx" {
			width = 16
		}
		in.effects = append(in.effects, foEff{op: feLoadIdx, dst: d, base: b, idx: x, width: width})
		return in, nil
	}
	if bf, ok := ppcCR(args[0]); ok {
		// Compares write field BF.
		if bf >= 2 && bf <= 4 {
			clobber(70)
		}
		return in, nil
	}
	if strings.HasPrefix(name, "st") {
		return in, nil
	}
	if c, ok := ppcCol(args[0]); ok {
		clobber(c)
	}
	return in, nil
}
