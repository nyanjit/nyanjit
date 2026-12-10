package op

// HintKind names the processor hint of an OpHint. An instruction's Imm holds
// it. Each kind is one instruction on every target; the targets' FORMS.md
// list them.
type HintKind uint8

const (
	// HintSpinPause marks one poll of a spin-wait loop, one that waits for
	// another thread to change memory. The target's spin-loop hint may delay
	// the thread briefly and give shared core resources to sibling hardware
	// threads, as x86 PAUSE does, or do nothing. It orders no memory.
	HintSpinPause HintKind = iota + 1
	// HintNop is the target's canonical no-operation instruction.
	HintNop

	hintEnd
)

// Valid reports whether k is a defined HintKind.
func (k HintKind) Valid() bool { return k >= HintSpinPause && k < hintEnd }
