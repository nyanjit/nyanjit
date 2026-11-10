package machine

// AppendMeasured appends ins using its known encoded size and a conservative
// mask of the Sign, Zero, Carry and Other flags it changes, without querying
// the stream's Size, ModifiedFlags or FlagFacts callbacks. The caller must supply the
// size and mask for this exact instruction and target configuration.
//
// Facts for modified flags are invalidated; other facts and their aliases
// survive. FlagOther counts as a writer without changing arithmetic facts.
// No new arithmetic facts are inferred, so BindFlagValue has nothing
// to bind after this call. Instructions has the same borrowing rules as after
// Append. A negative size panics before the stream is changed.
func (s *Stream) AppendMeasured(ins Instruction, size int, modified FlagMask) {
	if size < 0 {
		panic("machine: negative measured instruction size")
	}
	s.pending = 0
	s.previousZero, s.lastOp, s.lastImm = s.flags.Zero, ins.Op, ins.Imm
	s.flags.Modified = modified
	if modified&FlagSign != 0 {
		s.flags.Sign = FlagFact{}
	}
	if modified&FlagZero != 0 {
		s.flags.Zero = FlagFact{}
	}
	if modified&FlagCarry != 0 {
		s.flags.Carry = FlagFact{}
	}
	if len(s.instructions) == cap(s.instructions) {
		s.growInstructions()
	}
	s.instructions = append(s.instructions, ins)
	s.sizes = append(s.sizes, size)
	s.pc += size
	mark := uint8(modified)
	if modified != 0 {
		mark |= flagWriter
		s.flagWriters++
	}
	s.marks = append(s.marks, mark)
}
