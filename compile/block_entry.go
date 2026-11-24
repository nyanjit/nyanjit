package compile

import "github.com/moriyoshi/nyanjit/ir"

// blockEntry is a block's entry contract: where each label parameter is
// when the block starts, and the constant homes live there. Every edge into
// the block establishes it, and the block's allocation starts from it.
// Labels bound before one segment name the same block and share its record.
type blockEntry struct {
	registers []int   // per parameter, its register, or -1
	slots     []int   // per parameter, its first frame slot, or -1
	words     []uint8 // per parameter, its words
	// loop holds the constant homes live at entry, or nil.
	loop *loopConstantHomes
	// compactPin is the parameter amd64 compact loops keep in RCX for LOOP,
	// or -1.
	compactPin int
}

// entry returns the entry record of label's block.
func (e *Emitter) entry(label ir.Label) *blockEntry { return &e.entries[e.blockOf[label]] }
