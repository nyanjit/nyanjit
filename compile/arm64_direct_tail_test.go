package compile_test

import (
	"fmt"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/compile"
)

func TestARM64DirectTailLargeSymbol(t *testing.T) {
	for _, name := range []string{"leaf", "framed"} {
		t.Run(name, func(t *testing.T) {
			b := n.NewBuilder()
			x := b.Param()
			if name == "framed" {
				x = b.CallC(b.Symbol("prior"), x)
			}
			// Keep the tail symbol index above the 496-byte frame threshold.
			// The direct branch immediate identifies a symbol, not a stack adjustment.
			for i := 0; i < 600; i++ {
				x = b.Xor(x, b.CastUnsigned(b.Symbol(fmt.Sprintf("s%d", i)), 64))
			}
			b.TailCallC(b.Symbol("tail"), x)
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, PCRelativeSymbols: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
			u, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, f)
			if err != nil {
				t.Fatal(err)
			}
			if name == "framed" && u.Report().StackBytes() == 0 {
				t.Fatal("missing call frame")
			}
			a, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			pc := -1
			for _, r := range a.Relocations() {
				if r.Symbol == "tail" && r.Encoding == machine.RelocARM64Branch26 {
					pc = r.Offset
				}
			}
			if pc < 0 {
				t.Fatal("missing direct tail branch")
			}
			ft, err := u.FrameTable()
			if err != nil {
				t.Fatal(err)
			}
			var at *compile.FrameRow
			for i, row := range ft.Rows {
				if i > 0 && row.Offset <= ft.Rows[i-1].Offset {
					t.Fatalf("unordered frame rows: %+v", ft.Rows)
				}
				if row.Offset <= pc {
					at = &ft.Rows[i]
				}
			}
			if at == nil || at.Undefined || at.CFARegister != 31 || at.CFAOffset != 0 || len(at.Saved) != 0 {
				t.Fatalf("tail at %d: frame row %+v", pc, at)
			}
		})
	}
}
