package compile

import (
	"reflect"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// Compare with eager recording, including noncanonical fields that the
// validator must still see when an engine refusal sends us to Seal.
func checkStreamSource(t *testing.T) {
	code := []ir.Instruction{
		{Op: ir.OpAdd, Type: ir.Scalar(32), A: -1 << 31, B: 1<<31 - 1, C: -1, Variable: -32768, Imm: ^uint64(0), Aligned: true, Contract: true, ByteOrder: 2, Bits: 64},
		{Op: ir.OpConst, Symbol: "late", EntryReg: -1, Variable: 1 << 16},
		{Op: ir.OpCallC, Args: []int{1, 2}, Data: []byte{3}, Effect: &abi.CallEffect{ArgumentRegisters: []string{"a"}}, Signature: &abi.Signature{Params: []abi.Word{{Bits: 32}}}},
		{Op: ir.OpLabelParam, EntryReg: -1},
		{Op: ir.OpConst, A: int(^uint(0) >> 1), B: -int(^uint(0) >> 1), C: int(^uint(0) >> 1)},
	}
	seg := ir.Segment{Code: code, Step: ir.ControlStep{End: len(code), Term: ir.TermReturn}}
	var eager segmentRecorder
	compact := segmentRecorder{compact: true}
	if err := eager.segment(&seg); err != nil {
		t.Fatal(err)
	}
	if err := compact.segment(&seg); err != nil {
		t.Fatal(err)
	}
	want, err := eager.program()
	if err != nil {
		t.Fatal(err)
	}
	code[2].Args[0] = 99
	code[2].Data[0] = 99
	code[2].Effect.ArgumentRegisters[0] = "changed"
	code[2].Signature.Params[0].Bits = 64
	clear(code)
	got, err := compact.program()
	if err != nil {
		t.Fatal(err)
	}
	call := got.Instructions[2]
	if !reflect.DeepEqual(got, want) || call.Args[0] != 1 || call.Data[0] != 3 || call.Effect.ArgumentRegisters[0] != "a" || call.Signature.Params[0].Bits != 32 {
		t.Fatalf("recording changed after Segment: %+v", got.Instructions)
	}
}
