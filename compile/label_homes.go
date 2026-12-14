package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Label parameter homes follow values, not positions. Threading orders a
// block's parameters by its own needs, so the same value is parameter 3 of
// one label and parameter 8 of the next; positional homes would move it on
// every edge. Instead each parameter joins a class with every value passed to
// it (union-find over instruction IDs, linear in edge arguments), and a class
// keeps one register, or one slot, in every label where it can:
//
//   - Labels are assigned in layout order. A parameter first takes its
//     class's register (or slot) if no other parameter of the label holds
//     it; two parameters of one class, or classes that took the same
//     register in labels that did not meet, get another home there.
//     (Assigning the labels with the most parameters first helped a small
//     loop but cost 0.1 to 4% of code in wao's large functions.)
//   - A class without a register takes a free one of its bank: a volatile
//     register no class has claimed yet, then any free volatile register,
//     then a free preserved one. The preserved ones are those the Var homes
//     added (HomePlan.AdditionalRegisters) and, in a function with a loop,
//     the target's other preserved registers, each saved once per entry.
//   - A class whose value a block passes on from before a call it makes
//     (the class is live across the call) first takes a preserved register
//     no class has claimed, when that call keeps them (C calls and system
//     calls) and sits in a loop (see preservingCallInLoop). The per-block
//     allocator would otherwise move the value to a preserved register
//     before the call and back after.
//   - FP parameters take FP registers, and fall back to general ones.
//   - A parameter wider than a register (a 386 pair, a 128-bit scalar) and
//     one past the free registers takes a slot. A class keeps its slots in
//     every label, so slots no longer grow with labels times parameters, and
//     no other class shares those slots.
//
// Constant arguments are not joined: a constant passed to many parameters
// would put unrelated values into one class. When values rotate through every
// parameter position of a loop, all of them merge into one class; a label
// where one class holds more parameters than there are registers keeps the
// positional rule (parameter i takes the i-th register), which moves less
// on its edges than the one register the class could keep.

// labelClasses holds the union-find state over instruction IDs.
type labelClasses struct {
	parent []int32 // parent ID + 1; 0 for a root
	// home holds, per root, its register + 1 in bits 0-8, its first slot index + 1 in
	// bits 9-29 and labelCrossesCall; 0 for none.
	home  []int32
	param []int32 // per label parameter (label base + index): its instruction ID + 1
	base  []int32 // per label: index of its first parameter in param
	// Each class has a list of frame slots in order of use. The head
	// records the label stamp and the last slot used by that label.
	slotStart, slotNext, slotStamp, slotLast []int32
	// roots is scratch for one label's parameter classes (see crowded).
	roots []int32
	// order lists the labels that are their own alias and have
	// parameters, in layout order.
	order []int32
	loops bool // the layout has a back edge
}

const labelCrossesCall = 1 << 30

func (c *labelClasses) find(x int) int {
	for c.parent[x] != 0 {
		p := int(c.parent[x]) - 1
		if q := c.parent[p]; q != 0 {
			c.parent[x] = q // path halving
		}
		x = p
	}
	return x
}

func (c *labelClasses) union(x, y int) {
	if x, y = c.find(x), c.find(y); x != y {
		c.parent[y] = int32(x) + 1
	}
}

// root returns the class of label's parameter i, or -1.
func (c *labelClasses) root(label, i int) int {
	if id := c.param[int(c.base[label])+i]; id != 0 {
		return c.find(int(id) - 1)
	}
	return -1
}

// crowded reports whether one class holds more than limit of label's count
// parameters. That happens when values rotate through every parameter
// position of a loop, which merges them all into one class; positional
// homes then cost less to move between than the few registers classes
// could keep.
func (c *labelClasses) crowded(label, count, limit int) bool {
	if count <= limit {
		return false
	}
	roots := c.roots[:0]
	for i := range count {
		roots = append(roots, int32(c.root(label, i)))
	}
	slices.Sort(roots)
	run := 0
	for i, r := range roots {
		if i > 0 && r == roots[i-1] && r >= 0 {
			run++
		} else {
			run = 1
		}
		if r >= 0 && run > limit {
			return true
		}
	}
	return false
}

func (c *labelClasses) register(root int) int {
	if root < 0 {
		return -1
	}
	return int(c.home[root]&0x1ff) - 1
}

func (c *labelClasses) slot(root int) int {
	if root < 0 {
		return -1
	}
	return int(c.home[root]>>9&0x1fffff) - 1
}

func (c *labelClasses) crosses(root int) bool {
	return root >= 0 && c.home[root]&labelCrossesCall != 0
}

func (c *labelClasses) setRegister(root, r int) {
	if root >= 0 && c.register(root) < 0 {
		c.home[root] |= int32(r + 1)
	}
}

func (c *labelClasses) setSlot(root, s int) {
	if root >= 0 && c.slot(root) < 0 {
		c.home[root] |= int32(s+1) << 9
	}
}

// takeSlot restarts at the class head for each label. Repeated uses in
// one label advance to distinct slots. Edges join only equal types, so
// every member of the class needs the same number of words.
func (c *labelClasses) takeSlot(e *Emitter, root, words int, stamp int32) (int, error) {
	head := c.slot(root)
	index := head
	if head >= 0 && c.slotStamp[head] == stamp {
		index = int(c.slotNext[c.slotLast[head]]) - 1
	}
	if index < 0 {
		if e.reservedSlots+words > maxSpillSlots {
			return 0, spillStorageLimitError(e.reservedSlots+words, e.reservedSlots, maxSpillSlots)
		}
		index = len(c.slotStart)
		c.slotStart = append(c.slotStart, int32(e.reservedSlots))
		e.reservedSlots += words
		if head < 0 {
			head = index
			c.setSlot(root, head)
		} else {
			c.slotNext[c.slotLast[head]] = int32(index + 1)
		}
	}
	c.slotStamp[head] = stamp
	c.slotLast[head] = int32(index)
	return int(c.slotStart[index]), nil
}

// newLabelClasses joins every label parameter with the values its incoming
// edges pass. aliasOf maps a label to the label whose homes it shares.
// managedCalls is compileOptions.ManagedCalls, under which C calls pass
// through Go and keep no preserved register.
func newLabelClasses(b *loweringInput, aliasOf []int, managedCalls bool, buffers *controlBuffers) labelClasses {
	control, n := b.control, len(b.code)
	params := 0
	for _, count := range control.Params {
		params += count
	}
	labels, steps := len(control.Labels), len(control.Steps)
	widest := 0
	for _, count := range control.Params {
		widest = max(widest, count)
	}
	// Each newly allocated slot consumes at least one parameter and
	// one frame word. Index the records independently of frame offsets.
	slots := min(params, maxSpillSlots)
	buffer := resetBufferTracked(&buffers.labelClasses, &buffers.history.labelClasses, 2*n+params+3*labels+steps+1+4*slots+widest)
	c := labelClasses{parent: buffer[:n:n], home: buffer[n : 2*n : 2*n]}
	buffer = buffer[2*n:]
	c.slotStart, buffer = buffer[:0:slots], buffer[slots:]
	c.slotNext, buffer = buffer[:slots:slots], buffer[slots:]
	c.slotStamp, buffer = buffer[:slots:slots], buffer[slots:]
	c.slotLast, buffer = buffer[:slots:slots], buffer[slots:]
	c.roots, buffer = buffer[:widest:widest], buffer[widest:]
	c.param, buffer = buffer[:params:params], buffer[params:]
	c.base, buffer = buffer[:labels:labels], buffer[labels:]
	c.order, buffer = buffer[:0:labels], buffer[labels:]
	at, depth := buffer[:labels:labels], buffer[labels:]
	next := int32(0)
	for label, count := range control.Params {
		c.base[label] = next
		next += int32(count)
	}
	label := -1
	for s, step := range control.Steps {
		if step.IsLabel {
			at[step.Label] = int32(s) + 1
			label = aliasOf[step.Label]
			if label == step.Label && control.Params[label] != 0 {
				c.order = append(c.order, int32(label))
			}
			continue
		}
		// Only blocks with parameters are scanned. A block may read a
		// parameter twice; the last read wins, as in lowering.
		if label >= 0 && control.Params[label] != 0 {
			for id := step.Start; id < step.End; id++ {
				if ins := b.code[id]; ins.Op == opLabelParam && int(ins.Imm) < control.Params[label] {
					c.param[int(c.base[label])+int(ins.Imm)] = int32(id) + 1
				}
			}
		}
		label = -1
	}
	join := func(to int, args []int, from int) {
		if to < 0 || to >= labels {
			return
		}
		if position := int(at[to]) - 1; position >= 0 && position <= from {
			depth[position]++
			depth[from+1]--
			c.loops = true
		}
		to = aliasOf[to]
		for j, arg := range args {
			if j >= control.Params[to] || arg < 0 || arg >= n || b.code[arg].Op == opConst {
				continue
			}
			if id := c.param[int(c.base[to])+j]; id != 0 {
				c.union(int(id)-1, arg)
			}
		}
	}
	for s, step := range control.Steps {
		if step.IsLabel {
			continue
		}
		switch step.Term {
		case ir.TermJump:
			join(step.To, step.Args, s)
		case ir.TermBranch:
			join(step.To, step.Args, s)
			join(step.Other, step.OtherArgs, s)
		case ir.TermSwitch:
			join(step.To, step.Args, s)
			for _, to := range step.Cases {
				join(to, step.Args, s)
			}
		}
	}
	if !c.loops {
		return c
	}
	// A block in a loop that passes on a value from before its last call
	// keeping the preserved registers carries that value across the call.
	// Only blocks that pass values are scanned, from the end.
	open := int32(0)
	for s, step := range control.Steps {
		open += depth[s]
		if step.IsLabel || open == 0 || len(step.Args)+len(step.OtherArgs) == 0 {
			continue
		}
		last := -1
		for id := step.End - 1; id >= step.Start; id-- {
			if op := b.code[id].Op; op == opSyscall || op == opCallC && !managedCalls {
				last = id
				break
			}
		}
		if last < 0 {
			continue
		}
		for _, args := range [2][]int{step.Args, step.OtherArgs} {
			for _, arg := range args {
				if arg >= 0 && arg < last && b.code[arg].Op != opConst {
					c.home[c.find(arg)] |= labelCrossesCall
				}
			}
		}
	}
	return c
}

// assignLabelHomes fills e's label words, registers and slots for every
// label that is its own alias. registers lists the general registers label
// homes may use, volatile ones first; fpRegisters the FP ones.
func assignLabelHomes(e *Emitter, b *loweringInput, options compileOptions, target machineTarget, registers, fpRegisters []physReg,
	floating func(int) []bool, aliasOf []int, buffers *controlBuffers, labelInts *[]int, labelBytes *[]uint8) error {
	control := b.control
	params := false
	for _, count := range control.Params {
		params = params || count != 0
	}
	if !params {
		return nil
	}
	classes := newLabelClasses(b, aliasOf, options.ManagedCalls, buffers)
	volatile := len(registers)
	if b.homes != nil {
		for i, r := range registers {
			if slices.Contains(b.homes.AdditionalRegisters, r) {
				volatile = i
				break
			}
		}
	}
	positional := registers
	plain := options.plainHomes || options.withholdPreserved
	if classes.loops && !plain {
		// In a function with a loop, a preserved register costs one save per
		// entry where a slot costs memory traffic on every edge.
		var buffer [96]physReg
		all := append(buffer[:0], registers...)
		for _, r := range preservedAllocatable(target) {
			if !slices.Contains(registers, r) && !e.claims.varHome(r) {
				all = append(all, r)
			}
		}
		registers = all
	}
	preserved := registers[volatile:]
	var taken [256]int32 // the label (stamp) that holds a register
	var claimed [256]bool
	// pick returns the first register of list that the label does not hold,
	// preferring one no class has claimed among the first preferred ones.
	// Claims are never undone, so *skip, the length of list's prefix of
	// claimed registers, only grows; the search for an unclaimed register
	// starts after it.
	pick := func(list []physReg, preferred int, skip *int, stamp int32) int {
		for *skip < preferred && claimed[list[*skip]] {
			*skip++
		}
		for _, r := range list[*skip:preferred] {
			if taken[r] != stamp && !claimed[r] {
				return int(r)
			}
		}
		for _, r := range list {
			if taken[r] != stamp {
				return int(r)
			}
		}
		return -1
	}
	pickUnclaimed := func(list []physReg, skip *int, stamp int32) int {
		for *skip < len(list) && claimed[list[*skip]] {
			*skip++
		}
		for _, r := range list[*skip:] {
			if taken[r] != stamp && !claimed[r] {
				return int(r)
			}
		}
		return -1
	}
	var skipFP, skipGeneral, skipPreserved int
	stamp := int32(0)
	assign := func(label int) error {
		count := control.Params[label]
		if count == 0 {
			return nil
		}
		stamp++
		words := carve(labelBytes, count)[:count]
		regs := carve(labelInts, count)[:count]
		slots := carve(labelInts, count)[:count]
		entry := e.entry(ir.Label(label))
		entry.words, entry.registers, entry.slots = words, regs, slots
		fp := floating(label)
		bank, fpSkip := fpRegisters, &skipFP
		mask := e.loopHomesOf(ir.Label(label))
		if mask != nil {
			var available [32]physReg
			bank = available[:0]
			for _, r := range fpRegisters {
				if !mask.reserves(r) {
					bank = append(bank, r)
				}
			}
			local := 0
			fpSkip = &local
		}
		bits := int(target.RegisterBits())
		if classes.crowded(label, count, len(registers)) {
			// The positional rule: the i-th FP and the i-th general
			// parameter take the i-th register of their bank. Overflow
			// parameters reuse their class slot when this label has not
			// taken it, keeping crowded labels from growing the frame.
			registerIndex, fpIndex := 0, 0
			for i := range regs {
				words[i] = uint8((int(control.ParamBits[label][i]) + bits - 1) / bits)
				regs[i], slots[i] = -1, -1
				if i < len(fp) && fp[i] && fpIndex < len(bank) {
					regs[i] = int(bank[fpIndex])
					fpIndex++
					continue
				} else if words[i] == 1 && registerIndex < len(positional) {
					regs[i] = int(positional[registerIndex])
					registerIndex++
					continue
				}
				slot, err := classes.takeSlot(e, classes.root(label, i), int(words[i]), stamp)
				if err != nil {
					return err
				}
				slots[i] = slot
			}
		} else {
			for i := range regs {
				words[i] = uint8((int(control.ParamBits[label][i]) + bits - 1) / bits)
				regs[i], slots[i] = -1, -1
				r := classes.register(classes.root(label, i))
				isFP := i < len(fp) && fp[i]
				if r >= 0 && taken[r] != stamp && !mask.reserves(physReg(r)) && backend.IsVectorRegister(physReg(r)) == isFP && (isFP || words[i] == 1) {
					regs[i], taken[r] = r, stamp
				}
			}
			for i := range regs {
				if regs[i] >= 0 {
					continue
				}
				root := classes.root(label, i)
				if i < len(fp) && fp[i] {
					if r := pick(bank, len(bank), fpSkip, stamp); r >= 0 {
						regs[i], taken[r], claimed[r] = r, stamp, true
						classes.setRegister(root, r)
						continue
					}
				}
				if words[i] == 1 {
					r := -1
					if classes.crosses(root) && !plain {
						r = pickUnclaimed(preserved, &skipPreserved, stamp)
					}
					if r < 0 {
						r = pick(registers, volatile, &skipGeneral, stamp)
					}
					if r >= 0 {
						regs[i], taken[r], claimed[r] = r, stamp, true
						classes.setRegister(root, r)
						continue
					}
				}
				slot, err := classes.takeSlot(e, classes.root(label, i), int(words[i]), stamp)
				if err != nil {
					return err
				}
				slots[i] = slot
			}
		}
		// Edges write preserved homes after the entry's saves are planned;
		// record them now instead of repeating the pass (see Emitter.lower).
		if target.ABIFlavor() == abi.C {
			for _, r := range regs {
				if r >= 0 && slices.Contains(preserved, physReg(r)) {
					e.preserve[r] = true
				}
			}
		}
		return nil
	}
	for _, label := range classes.order {
		if e.entry(ir.Label(label)).registers == nil {
			if err := assign(int(label)); err != nil {
				return err
			}
		}
	}
	for label := range control.Params {
		if aliasOf[label] == label && e.entry(ir.Label(label)).registers == nil {
			if err := assign(label); err != nil {
				return err
			}
		}
	}
	return nil
}
