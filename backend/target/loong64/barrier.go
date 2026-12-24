package loong64

import "github.com/nyanjit/nyanjit/backend/machine"

// The dbar hints order earlier loads before later accesses (0x14) and earlier
// stores before later stores (0x1a); a core that does not implement a hint
// executes dbar 0. LoongArch defines no speculation barrier. Loongson states that its cores
// mitigate bounds-check bypass internally, but that is not an ISA contract.
var barriers = [...]struct {
	contract machine.BarrierContract
	word     uint32
	text     string
}{
	machine.BarrierMemory:      {machine.BarrierArchitectural, 0x38720000, "dbar 0"},
	machine.BarrierInstruction: {machine.BarrierArchitectural, 0x38728000, "ibar 0"},
	machine.BarrierLoad:        {machine.BarrierArchitectural, 0x38720014, "dbar 0x14"},
	machine.BarrierStore:       {machine.BarrierArchitectural, 0x3872001a, "dbar 0x1a"},
}

// Barrier reports what the target's barrier for kind rests on.
func (Policy) Barrier(kind machine.Barrier) machine.BarrierContract {
	if !kind.Valid() || int(kind) >= len(barriers) {
		return machine.BarrierUnavailable
	}
	return barriers[kind].contract
}

// BarrierSize is the encoded size of kind's barrier, or 0 when unavailable.
func BarrierSize(kind machine.Barrier) int {
	if (Policy{}).Barrier(kind) == machine.BarrierUnavailable {
		return 0
	}
	return 4
}

func (e *ByteAssembler) Barrier(kind machine.Barrier) error {
	if !e.require(kind.Valid()) {
		return e.err
	}
	if BarrierSize(kind) == 0 {
		return machine.ErrUnsupportedOperation
	}
	e.emit(barriers[kind].word)
	if e.listing {
		e.describe("%s", barriers[kind].text)
	}
	return nil
}
