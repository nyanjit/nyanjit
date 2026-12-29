package compile

import (
	"sync"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

type registerListKey struct {
	registers        [64]physReg
	count            uint8
	workspace        physReg
	excludeWorkspace bool
	extraBP          bool
	// asyncWithheld keeps the register asyncPreempt clobbers out of the
	// preserved list (async_safe_ssa.go).
	asyncWithheld bool
	architecture  string
}

var registerLists = struct {
	sync.RWMutex
	allocation, preserved map[registerListKey][]physReg
}{allocation: make(map[registerListKey][]physReg), preserved: make(map[registerListKey][]physReg)}

// tableMemo remembers the last lookup in each table, for a caller that
// repeats lookups with the same keys, such as one per block of a function.
type tableMemo struct {
	allocation, preserved       []physReg
	allocationKey, preservedKey registerListKey
	hasAllocation, hasPreserved bool
	// Two entry layouts: a function's entry block and its other blocks.
	entries [2]struct {
		value abiEntryLayout
		key   entryPlanKey
		ok    bool
	}
	nextEntry int
	// pass answers a control pass's repeated lookups; see passMemo.
	pass passMemo
}

// passMemo answers the lookups that a control pass repeats for each block
// without building their keys: within a pass the target and the options
// are fixed, so a lookup repeats while the home plan does. lowerPass begins
// and ends it; outside a pass it is inactive and answers nothing.
type passMemo struct {
	active                      bool
	plan                        *machine.HomePlan
	allocation, preserved       []physReg
	hasAllocation, hasPreserved bool
	// noParams is the entry layout of a block without parameters.
	noParams    abiEntryLayout
	hasNoParams bool
}

func (p *passMemo) begin() { *p = passMemo{active: true} }
func (p *passMemo) end()   { *p = passMemo{} }

// These are read-only views. Three-index slices make append allocate before
// writing, while the table avoids rebuilding a target's register lists.
func cachedAllocationRegisters(t machineTarget, p *machine.HomePlan, stack ...abi.StackPractice) []physReg {
	return memoAllocationRegisters(nil, t, p, stack...)
}

// memoAllocationRegisters is cachedAllocationRegisters, first asking memo
// when it is not nil.
func memoAllocationRegisters(memo *tableMemo, t machineTarget, p *machine.HomePlan, stack ...abi.StackPractice) []physReg {
	if memo != nil && memo.pass.hasAllocation && memo.pass.plan == p {
		return memo.pass.allocation
	}
	out := memoAllocationRegistersKeyed(memo, t, p, stack...)
	if memo != nil && memo.pass.active {
		memo.pass.plan, memo.pass.allocation, memo.pass.hasAllocation = p, out, true
	}
	return out
}

// memoAllocationRegistersKeyed is memoAllocationRegisters by the list's
// full key.
func memoAllocationRegistersKeyed(memo *tableMemo, t machineTarget, p *machine.HomePlan, stack ...abi.StackPractice) []physReg {
	key := registerListKey{workspace: t.WorkspaceRegister(), excludeWorkspace: len(stack) > 0 && stack[0] == abi.StackNoUse}
	count := t.Registers().Len()
	if p != nil {
		count += len(p.AdditionalRegisters)
	}
	if count > len(key.registers) {
		return buildAllocationRegisters(t, p, stack...)
	}
	key.count = uint8(count)
	n := len(t.Registers().AppendTo(key.registers[:0]))
	if p != nil {
		copy(key.registers[n:], p.AdditionalRegisters)
	}
	if memo != nil && memo.hasAllocation && memo.allocationKey == key {
		return memo.allocation
	}
	registerLists.RLock()
	out, ok := registerLists.allocation[key]
	registerLists.RUnlock()
	if !ok {
		out = buildAllocationRegisters(t, p, stack...)
		out = out[:len(out):len(out)]
		registerLists.Lock()
		if len(registerLists.allocation) < 512 {
			registerLists.allocation[key] = out
		}
		registerLists.Unlock()
	}
	if memo != nil {
		memo.allocation, memo.allocationKey, memo.hasAllocation = out, key, true
	}
	return out
}
func cachedPreservedRegisters(t machineTarget) []physReg { return memoPreservedRegisters(nil, t) }

// memoPreservedRegisters is cachedPreservedRegisters, first asking memo
// when it is not nil.
func memoPreservedRegisters(memo *tableMemo, t machineTarget) []physReg {
	if memo != nil && memo.pass.hasPreserved {
		return memo.pass.preserved
	}
	out := memoPreservedRegistersKeyed(memo, t)
	if memo != nil && memo.pass.active {
		memo.pass.preserved, memo.pass.hasPreserved = out, true
	}
	return out
}

// memoPreservedRegistersKeyed is memoPreservedRegisters by the list's full
// key.
func memoPreservedRegistersKeyed(memo *tableMemo, t machineTarget) []physReg {
	_, withheld := asyncWithheldRegister(t)
	key := registerListKey{architecture: t.Architecture(), extraBP: t.ABIFlavor() == abi.C && !t.managedFrames(), asyncWithheld: withheld}
	if t.Registers().Len() > len(key.registers) {
		return buildPreservedAllocatable(t)
	}
	key.count = uint8(len(t.Registers().AppendTo(key.registers[:0])))
	if memo != nil && memo.hasPreserved && memo.preservedKey == key {
		return memo.preserved
	}
	registerLists.RLock()
	out, ok := registerLists.preserved[key]
	registerLists.RUnlock()
	if !ok {
		out = buildPreservedAllocatable(t)
		out = out[:len(out):len(out)]
		registerLists.Lock()
		if len(registerLists.preserved) < 512 {
			registerLists.preserved[key] = out
		}
		registerLists.Unlock()
	}
	if memo != nil {
		memo.preserved, memo.preservedKey, memo.hasPreserved = out, key, true
	}
	return out
}

// Physical register names and membership are fixed by architecture, independent
// of the ABI, stack policy and CPU extensions. Keep the reverse lookup private
// and immutable; call-clobber handling must not rescan the set for each name.
var physicalRegistersByArchitecture = func() map[string]map[string]physReg {
	result := make(map[string]map[string]physReg, 6)
	for _, architecture := range []string{"386", "amd64", "arm64", "riscv64", "loong64", "ppc64le", "ebpf"} {
		target := newMachineTarget(compileOptions{Architecture: architecture})
		var buffer [64]physReg
		registers := target.PhysicalRegisters().AppendTo(buffer[:0])
		names := make(map[string]physReg, len(registers))
		for _, register := range registers {
			name := target.RegisterName(register)
			if _, exists := names[name]; !exists {
				names[name] = register
			}
		}
		result[architecture] = names
	}
	return result
}()
