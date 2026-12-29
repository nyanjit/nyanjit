package ebpf

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
)

// Policy describes eBPF to instruction selection and register allocation.
type Policy struct {
	flavor abi.Flavor
	stack  abi.StackPractice
}

// NewPolicy returns the policy for a function of flavor on stack.
func NewPolicy(f abi.Flavor, s abi.StackPractice) Policy { return Policy{flavor: f, stack: s} }

// Barrier reports which barriers the target provides. Without the atomics
// extension it runs one thread, so ordering holds by itself; code cannot be
// changed while it runs, and nothing bounds speculation.
func (Policy) Barrier(kind machine.Barrier) machine.BarrierContract {
	switch kind {
	case machine.BarrierMemory, machine.BarrierLoad, machine.BarrierStore:
		return machine.BarrierArchitectural
	}
	return machine.BarrierUnavailable
}
