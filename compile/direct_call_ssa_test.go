package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// TestDirectCallsThroughSSA lowers C calls and tail calls to a symbol with
// PCRelativeSymbols through the SSA pipeline (forced, as the engine takes
// these programs itself): calls are direct on arm64, amd64 and 386, tail
// calls are direct on arm64, framed ones included (the frame-record form),
// and amd64, 386 and riscv64 tail calls load the symbol and jump through the
// call-target register.
func TestDirectCallsThroughSSA(t *testing.T) {
	old := optimizedSSA
	optimizedSSA = true
	defer func() { optimizedSSA = old }()
	direct := map[string]machine.RelocationEncoding{"arm64": machine.RelocARM64Branch26, "amd64": machine.RelocAMD64PCRel32, "386": machine.Reloc386PCRel32}
	native := abi.Word{Kind: abi.WordUnsigned, Bits: ir.NativeWidth}
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64"} {
		for _, shape := range []string{"call", "tail", "framed tail"} {
			t.Run(arch+" "+shape, func(t *testing.T) {
				pb := ir.NewProgramBuilder()
				e := pb.Entry()
				x := pb.Param(e, native)
				symbol := func(name string) int {
					return pb.Append(e, ir.Instruction{Op: ir.OpConst, Bits: ir.NativeWidth, Symbol: name})
				}
				if shape == "framed tail" {
					x = pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: ir.NativeWidth, Args: []int{symbol("prior"), x}})
				}
				callee := symbol("callee")
				if shape == "call" {
					r := pb.Append(e, ir.Instruction{Op: ir.OpCallC, Bits: ir.NativeWidth, Args: []int{callee, x}})
					pb.Return(e, r)
				} else {
					pb.TailCall(e, callee, x)
				}
				p, err := pb.Seal()
				if err != nil {
					t.Fatal(err)
				}
				f := Func{ABI: abi.C, Context: ContextExternal, PCRelativeSymbols: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
				u, err := lowerUnit(p, TargetSpec{Architecture: arch, Tier: TierOptimized}, f)
				if err != nil {
					t.Fatal(err)
				}
				if u.baseline != nil {
					t.Fatal("not lowered by the SSA pipeline")
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				tpl, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				tail := shape != "call"
				enc, isDirect := direct[arch]
				isDirect = isDirect && (!tail || arch == "arm64")
				// One relocation for callee: a direct call loads no address.
				var rels []machine.Relocation
				for _, r := range tpl.Relocations() {
					if r.Symbol == "callee" {
						rels = append(rels, r)
					}
				}
				if len(rels) != 1 || (rels[0].Encoding == enc && enc != 0) != isDirect {
					t.Fatalf("callee relocations %+v, direct %v:\n%s", rels, isDirect, listing)
				}
				if isDirect && strings.Contains(listing, "br X16") {
					t.Fatalf("direct tail through X16:\n%s", listing)
				}
			})
		}
	}
}
