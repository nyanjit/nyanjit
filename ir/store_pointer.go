package ir

// validateStorePointer checks OpStorePointer: A a preceding 32-bit, 64-bit
// or native scalar address, B a preceding 64-bit or native scalar, the
// pointer, and a width of
// 64 bits (Bits 0 or 64) with no Type. The IR accepts it on every target;
// lowering decides where it is supported (§4.11).
func validateStorePointer(ins *Instruction, index int, ops []Instruction) error {
	if instructionWidth(ins) != 64 || ins.Type != (Type{}) {
		return invalidAt(ops, index, "StorePointer has Bits 64 and no type")
	}
	if ins.A < 0 || ins.A >= index || !variableValue(ops[ins.A]) {
		return invalidAt(ops, index, "StorePointer needs a preceding address")
	}
	if t := ops[ins.A].ValueType(); t.Kind != ScalarKind || !addressWidth(t.LaneBits) {
		return invalidAt(ops, index, "StorePointer needs a 32-bit, 64-bit or native scalar address")
	}
	if ins.B < 0 || ins.B >= index || !variableValue(ops[ins.B]) {
		return invalidAt(ops, index, "StorePointer needs a preceding value")
	}
	if t := ops[ins.B].ValueType(); t.Kind != ScalarKind || t.LaneBits != 64 && t.LaneBits != NativeWidth {
		return invalidAt(ops, index, "StorePointer needs a 64-bit or native scalar value")
	}
	return nil
}
