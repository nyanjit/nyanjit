package compile

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// callGoThroughNarrowCast is a 64-bit Var whose Get, cast to 32 bits, is a
// CallGo target: the program builder makes for an indirect Go call on a 386
// host. ContextExternal accepts it with the Go ABI on every target.
func callGoThroughNarrowCast(t *testing.T) *ir.SealedProgram {
	t.Helper()
	scalar := ir.Scalar(64)
	sealed, err := ir.SealOwned(&ir.Program{
		Variables: []ir.Variable{{Type: scalar, Declaration: 1, Initial: []int{0}}},
		Instructions: []ir.Instruction{
			{Op: ir.OpParam, Bits: 64},
			{Op: ir.OpSet, Bits: 64, Type: scalar},
			{Op: ir.OpGet, Bits: 64, Type: scalar},
			{Op: ir.OpCastUnsigned, Bits: 32, A: 2},
			{Op: ir.OpCallGo, Args: []int{3, 0}},
		},
		ScopeExits: []ir.ScopeExit{}, Arity: 1, Result: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// TestCallGoTargetPinUsesTargetWidth checks that the Vars a CallGo target
// pins depend on the target's address width, not the host's. A 32-bit cast
// keeps a 386 address, so the Var stays in its home there; on a 64-bit
// target it truncates, and the Var is promoted. Before the fix, the host's
// word size decided this, so 386 code emitted on a 64-bit host differed from
// 386's own, and 64-bit code emitted on a 386 host differed from theirs.
func TestCallGoTargetPinUsesTargetWidth(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: pins an SSA listing frozen on a 386 host
	withVarPromotion(t)
	sealed := callGoThroughNarrowCast(t)
	if sealed.Instructions()[1].Op != ir.OpSet || sealed.Instructions()[2].Op != ir.OpGet {
		t.Fatal("the program's Var opcodes moved")
	}
	f := Func{ABI: abi.Go, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
	for _, test := range []struct {
		arch string
		kept int
	}{{"386", 1}, {"amd64", 0}, {"arm64", 0}, {"riscv64", 0}, {"ppc64le", 0}, {"loong64", 0}} {
		target, err := NewTarget(TargetSpec{Architecture: test.arch})
		if err != nil {
			t.Fatal(err)
		}
		view, facts, err := validatedSource(sealed)
		if err != nil {
			t.Fatal(err)
		}
		promoted := promoteVariables(view, facts, promotionPolicyFor(target.resolved().options(f)))
		if got := len(promoted.Variables); got != test.kept {
			t.Errorf("%s: %d Vars kept in homes, want %d", test.arch, got, test.kept)
		}
	}
	// The listing a 386 host gives for its own target, from qemu-i386.
	const want386 = `push EBX; push ESI; push EDI; push EBP; sub ESP, 28
mov EAX, dword ptr [ESP + 48]
mov EBX, dword ptr [ESP + 52]
mov dword ptr [ESP + 16], EAX
mov dword ptr [ESP + 20], EBX
mov ECX, dword ptr [ESP + 16]
mov EDX, dword ptr [ESP + 20]
mov ESI, ECX
mov dword ptr [ESP + 0], EAX
mov dword ptr [ESP + 4], EBX
mov EAX, ESI
call EAX
mov EAX, dword ptr [ESP + 8]
mov EDX, dword ptr [ESP + 12]
add ESP, 28; pop EBP; pop EDI; pop ESI; pop EBX
mov dword ptr [ESP + 12], EAX
mov dword ptr [ESP + 16], EDX
ret
`
	target, err := NewTarget(TargetSpec{Architecture: "386"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := Lower(target, sealed, f)
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	if listing != want386 {
		t.Errorf("386 listing differs from a 386 host's:\n%s", listing)
	}
}
