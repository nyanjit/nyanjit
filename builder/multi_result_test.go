package builder

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestMultiResultBuilder covers nyancc's two reports: a Go-ABI function
// declaring two 64-bit results and returning two values lowered with
// "function exceeds backend limits", and a Go call of two result words
// failed Finish. The Builder now emits a return of two values and an
// OpCallResult after the call, and both lower (on Go 1.26 and 1.27; see
// compile/multi_result_linux_test.go for their execution).
func TestMultiResultBuilder(t *testing.T) {
	u := abi.Word{Bits: 64}
	b := NewBuilder()
	x, _ := b.Param()
	y, _ := b.Param()
	if err := b.Results(u, u); err != nil {
		t.Fatal(err)
	}
	if err := b.Return(x, y); err != nil {
		t.Fatal(err)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if parts := p.ResultParts(); len(parts) != 2 {
		t.Fatalf("result parts %v", parts)
	}
	f := compile.Func{ABI: abi.Go, Context: compile.ContextGoManaged, AssumePointerFree: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	if _, err := lowerUnit(p, compile.TargetSpec{Architecture: "amd64"}, f); err != nil && compileMultiResults {
		t.Fatal(err)
	}

	b = NewBuilder()
	x, _ = b.Param()
	target, _ := b.ConstNative(1)
	sig := abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{u, {Kind: abi.WordFloat, Bits: 32}, {Kind: abi.WordSigned, Bits: 8}}}
	vs, err := b.Call(abi.Go, target, sig, x)
	if err != nil || len(vs) != 3 {
		t.Fatalf("Call = %v, %v", vs, err)
	}
	if vs[1].Type() != ir.Scalar(32) || vs[2].Type() != ir.Scalar(8) {
		t.Fatalf("result types %v %v", vs[1].Type(), vs[2].Type())
	}
	s, _ := b.Add(vs[0], x)
	if err := b.Return(s); err != nil {
		t.Fatal(err)
	}
	p, err = b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	code := p.Instructions()
	call := vs[0].id
	for k := 1; k < 3; k++ {
		if ins := code[call+k]; ins.Op != ir.OpCallResult || ins.A != call || ins.Imm != uint64(k) {
			t.Fatalf("instruction %d: %+v", call+k, ins)
		}
	}
	if _, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64"}, f); err != nil && compileMultiResults {
		t.Fatal(err)
	}
	// A C call returns one word or a 128-bit integer's two halves.
	b = NewBuilder()
	x, _ = b.Param()
	target, _ = b.ConstNative(2)
	if vs, err := b.Call(abi.C, target, abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{u, u}}, x); err != nil || len(vs) != 2 {
		t.Fatalf("C pair: %v, %v", vs, err)
	}
	if _, err := b.Call(abi.C, target, abi.Signature{Params: []abi.Word{u}, Results: []abi.Word{u, u, u}}, x); err == nil {
		t.Fatal("a C call of three results was accepted")
	}
}
