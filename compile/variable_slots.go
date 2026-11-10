package compile

import (
	"cmp"
	"slices"
	"sort"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

// planVariableSlots assigns every Var its own backing slot in ID order, the
// layout for programs whose Var-owning regions form one ancestor chain. It
// reports whether two of those regions are disjoint siblings: scope intervals
// are laminar, so their intersection is empty exactly when they do not form
// a chain. Only then can finishVariableSlots let siblings share storage.
func planVariableSlots(plan *machine.HomePlan, p *ir.Program, facts *programFacts, buffers *homeBuffers, wordBits int) (siblings bool) {
	for id, v := range p.Variables {
		plan.VariableRegions[id], plan.VariableBits[id] = v.Region, uint8(v.Type.Bits())
		plan.Slots[id] = plan.ReservedSlots
		plan.Words[id] = (int(v.Type.Bits()) + wordBits - 1) / wordBits
		plan.ReservedSlots += plan.Words[id]
		plan.Captures[id] = v.Immutable
	}
	if len(p.ScopeExits) == 0 {
		return false
	}
	// Slice-indexed bounds keep this test cheap for programs with many scopes.
	scopes := facts.Scopes()
	dense := scopes[0] == 0 && scopes[len(scopes)-1] == len(scopes)-1
	bounds := resetBufferTracked(&buffers.bankCounts, &buffers.history.bankCounts, len(scopes))
	bounds[facts.ScopeIndex(0)] = [2]int{0, len(p.Instructions)}
	for i := range p.ScopeExits {
		e := &p.ScopeExits[i]
		scope := e.ID
		if !dense {
			scope = facts.ScopeIndex(scope)
		}
		bounds[scope] = [2]int{e.Enter + 1, e.Position}
	}
	start, end, previous := 0, int(^uint(0)>>1), -1
	for _, region := range plan.VariableRegions {
		if region == previous {
			continue
		}
		previous = region
		if !dense {
			region = facts.ScopeIndex(region)
		}
		start, end = max(start, bounds[region][0]), min(end, bounds[region][1])
		if start >= end {
			return true
		}
	}
	return false
}

// variableSlotMemory keeps backing slots that lowering accesses ahead of
// register-only homes. Register homes still spill when a scope changes their
// register or a call clobbers it, even with SSA Var promotion disabled.
func variableSlotMemory(plan *machine.HomePlan, p *ir.Program, facts *programFacts, t machineTarget, buffers *homeBuffers, managedCalls, hasCalls bool) []bool {
	memory := resetBufferTracked(&buffers.active, &buffers.history.active, len(p.Variables))
	for id := range memory {
		memory[id] = buffers.ending[id] != 0
	}
	if !hasCalls {
		return memory
	}
	for pos := range p.Instructions {
		ins := &p.Instructions[pos]
		if ins.Op != ir.OpCallC && ins.Op != ir.OpCallGo && ins.Op != ir.OpSyscall {
			continue
		}
		kind, flavor, floats := abi.FunctionCall, abi.C, abi.FloatPassing(ins.Imm)
		if ins.Op == ir.OpSyscall {
			kind = abi.SystemCall
			floats = 0
		}
		if ins.Op == ir.OpCallGo {
			flavor = abi.Go
		}
		args := ins.Args[1:]
		// In a managed context a C call goes through the Go ABI bridge, whose
		// clobbers are broader than the C call's own.
		bridged := managedCalls && ins.Op == ir.OpCallC
		if bridged {
			flavor, floats = abi.Go, 0
			args = ins.Args
		}
		words := buffers.callWords[:0]
		for _, arg := range args {
			width := (int(instructionBits(p.Instructions[arg])) + int(t.RegisterBits()) - 1) / int(t.RegisterBits())
			if bridged && t.RegisterBits() == 32 {
				width = 2
			}
			words = append(words, width)
		}
		effect, err := floatCallEffect(abi.CallSpec{Architecture: t.Architecture(), Kind: kind, ABI: flavor, ArgumentCount: len(words), ArgumentWords: words, Floats: floats})
		for _, id := range plan.RegisterVariables[facts.ScopeAt(pos)] {
			h, _ := plan.Lookup(facts.ScopeAt(pos), id)
			name := t.RegisterName(physReg(h.Register))
			if err != nil || slices.Contains(effect.ClobberedRegisters, name) || slices.Contains(effect.ClobberedFPRegisters, name) || slices.Contains(effect.ArgumentRegisters, name) || name == effect.NumberRegister || name == effect.ResultRegister || kind == abi.SystemCall && t.Architecture() == "386" && name == "EDX" {
				memory[id] = true
			}
		}
	}
	return memory
}

// finishVariableSlots lets sibling scopes share Var storage once register
// homes are known. The caller runs it only when planVariableSlots found
// sibling regions. Register overrides carry their Var's backing slot, so the
// overrides of every Var whose slot moved are updated to keep Lookup
// consistent.
func finishVariableSlots(plan *machine.HomePlan, p *ir.Program, facts *programFacts, t machineTarget, buffers *homeBuffers, managedCalls, hasCalls bool) {
	old := plan.ReservedSlots
	first := stackAreaWords(p.StackAreas, int(t.RegisterBits()/8))
	memory := variableSlotMemory(plan, p, facts, t, buffers, managedCalls, hasCalls)
	state, moved := layoutVariableSlots(plan, p, facts, buffers, buffers.scopes, first, memory)
	// Entry homes follow the shared variable area.
	moveVariableEntrySlots(plan, old)
	if moved == 0 {
		return
	}
	for i := range buffers.rows {
		row := &buffers.rows[i]
		for _, id := range row.ids {
			if state[id] == slotMoved {
				h := row.homes[id]
				h.Slot = plan.Slots[id]
				row.homes[id] = h
			}
		}
	}
}

const (
	slotUnplaced = iota
	slotKept
	slotMoved
)

// layoutVariableSlots places Vars in two classes. Memory-backed Vars of a
// scope follow their ancestors' memory-backed Vars; register-only Vars of a
// scope follow their ancestors' register-only Vars and every memory-backed
// Var of the scope's subtree, so the slots that lowering accesses come first.
// Siblings start at the same offsets. Within one scope and class, Vars keep
// the order of their first Get or Set, which does not depend on Var IDs;
// Vars without one follow, ordered by declaration and initial values. A nil
// memory puts every Var in the first class. scopes lists every scope ID
// sorted by start, so parents precede their descendants.
//
// The returned state marks each Var slotKept or slotMoved; moved counts the
// Vars whose slot changed. Work is O(V + S), plus a sort of the scopes whose
// Vars are not numbered in first-use order.
func layoutVariableSlots(plan *machine.HomePlan, p *ir.Program, facts *programFacts, buffers *homeBuffers, scopes []int, first int, memory []bool) (state []int, moved int) {
	n := len(scopes)
	// Scope IDs are sorted and distinct, so they are their own ordinals
	// exactly when they run from 0 to n-1, as for builder programs.
	dense := facts.Scopes()[0] == 0 && facts.Scopes()[n-1] == n-1
	index := func(scope int) int {
		if dense {
			return scope
		}
		return facts.ScopeIndex(scope)
	}
	words := resetBufferTracked(&buffers.bankCounts, &buffers.history.bankCounts, n)
	base := resetBufferTracked(&buffers.visibleCounts, &buffers.history.visibleCounts, n)
	// sub holds, per scope, the end of the memory-backed Vars on its chain
	// and then in its subtree; the last pass reuses it for the end of the
	// register-only Vars on its chain.
	sub := resetBufferTracked(&buffers.demand, &buffers.history.demand, n)
	parents := resetBufferTracked(&buffers.fpDemand, &buffers.history.fpDemand, n)
	for i := range parents {
		parents[i] = -1
	}
	for i := range p.ScopeExits {
		e := &p.ScopeExits[i]
		parents[index(e.ID)] = index(e.Parent)
	}
	// ends[i] is first the number of Vars in scopes before i, then the end
	// of scope i's run of Var IDs in order.
	ends := resetBufferTracked(&buffers.banks, &buffers.history.banks, n+1)
	for id, region := range plan.VariableRegions {
		class := 0
		if memory != nil && !memory[id] {
			class = 1
		}
		i := index(region)
		words[i][class] += plan.Words[id]
		ends[i+1]++
	}
	for _, scope := range scopes {
		i := index(scope)
		if parent := parents[i]; parent >= 0 {
			base[i][0] = base[parent][0] + words[parent][0]
		}
		sub[i] = base[i][0] + words[i][0]
	}
	for k := n - 1; k >= 0; k-- {
		i := index(scopes[k])
		if parent := parents[i]; parent >= 0 {
			sub[parent] = max(sub[parent], sub[i])
		}
	}
	peak := 0
	for _, scope := range scopes {
		i := index(scope)
		start, inherited := sub[i], 0
		if parent := parents[i]; parent >= 0 {
			inherited = sub[parent]
			start = max(start, inherited)
		}
		peak = max(peak, sub[i], start+words[i][1])
		base[i][1] = start
		sub[i] = inherited
		if words[i][1] != 0 {
			sub[i] = start + words[i][1]
		}
	}
	for i := 1; i <= n; i++ {
		ends[i] += ends[i-1]
	}
	order := resetBufferTracked(&buffers.bankData, &buffers.history.bankData, len(p.Variables))
	for id, region := range plan.VariableRegions {
		i := index(region)
		order[ends[i]] = id
		ends[i]++
	}
	firstUse := resetBufferTracked(&buffers.outer, &buffers.history.outer, len(p.Variables))
	for id := range firstUse {
		firstUse[id] = len(p.Instructions)
		if uses := facts.VarUses(id); len(uses) != 0 {
			firstUse[id] = uses[0]
		}
	}
	// Uses are distinct positions. Only captures without a Get can tie;
	// identical ones are interchangeable.
	compare := func(a, b int) int {
		if c := cmp.Compare(firstUse[a], firstUse[b]); c != 0 || firstUse[a] != len(p.Instructions) {
			return c
		}
		va, vb := &p.Variables[a], &p.Variables[b]
		if c := cmp.Compare(va.Declaration, vb.Declaration); c != 0 {
			return c
		}
		return slices.Compare(va.Initial, vb.Initial)
	}
	state = resetBufferTracked(&buffers.cursors, &buffers.history.cursors, len(p.Variables))
	start := 0
	for i := range n {
		run := order[start:ends[i]]
		start = ends[i]
		for j := 1; j < len(run); j++ {
			if compare(run[j-1], run[j]) > 0 {
				slices.SortFunc(run, compare)
				break
			}
		}
		for _, id := range run {
			class := 0
			if memory != nil && !memory[id] {
				class = 1
			}
			state[id] = slotKept
			if slot := first + base[i][class]; slot != plan.Slots[id] {
				plan.Slots[id] = slot
				state[id] = slotMoved
				moved++
			}
			base[i][class] += plan.Words[id]
		}
	}
	plan.ReservedSlots = first + peak
	return state, moved
}

// oversizedVariableSlots recognizes an already certain storage rejection.
// For one-word Vars, no layout needs fewer words than the maximum
// ancestor-chain population. Register homes cannot reduce reserved backing
// storage. Keep the normal emission limit check and its error text, but do
// not assign registers for a plan that it must reject.
func oversizedVariableSlots(plan *machine.HomePlan, p *ir.Program, facts *programFacts, buffers *homeBuffers, wordBits int, siblings bool) bool {
	if len(p.Variables) <= maxSpillSlots {
		return false
	}
	for _, width := range plan.Words {
		if width != 1 {
			return false
		}
	}
	delta := resetBufferTracked(&buffers.ending, &buffers.history.ending, len(p.Instructions)+1)
	for _, region := range plan.VariableRegions {
		bounds := plan.RegionBounds[region]
		delta[bounds[0]]++
		delta[bounds[1]]--
	}
	current, peak := 0, 0
	for _, change := range delta {
		current += change
		peak = max(peak, current)
	}
	first := stackAreaWords(p.StackAreas, wordBits/8)
	entry := plan.ReservedSlots - first - len(p.Variables)
	if first+peak+entry <= maxSpillSlots {
		return false
	}
	if siblings {
		// With one class, the ancestor-first layout of one-word Vars needs
		// exactly the maximum chain population.
		old := plan.ReservedSlots
		scopes := append(appendBufferTracked(&buffers.scopes, &buffers.history.scopes, len(facts.Scopes())), facts.Scopes()...)
		buffers.scopes = scopes
		bounds := facts.ScopeBounds()
		sort.Slice(scopes, func(i, j int) bool { return bounds[scopes[i]][0] < bounds[scopes[j]][0] })
		layoutVariableSlots(plan, p, facts, buffers, scopes, first, nil)
		moveVariableEntrySlots(plan, old)
	}
	return true
}

func moveVariableEntrySlots(plan *machine.HomePlan, old int) {
	variableEnd := old
	if len(plan.EntrySlots) != 0 {
		variableEnd = plan.EntrySlots[0]
	}
	shift := plan.ReservedSlots - variableEnd
	for i := range plan.EntrySlots {
		plan.EntrySlots[i] += shift
	}
	plan.ReservedSlots = old + shift
}
