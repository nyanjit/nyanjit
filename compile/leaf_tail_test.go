package compile_test

import (
	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestLeafTailListing(t *testing.T) {
	for _, m := range []string{"direct", "indirect", "mixed", "twotails", "harden", "foreign", "call", "fault", "frame"} {
		t.Run(m, func(t *testing.T) {
			b := n.NewBuilder()
			x := b.Param()
			target := b.Symbol("f")
			if m == "indirect" {
				target = x
			}
			var done n.Label
			if m == "mixed" || m == "fault" || m == "twotails" {
				done = b.NewLabel()
			}
			switch m {
			case "call":
				x = b.CallC(b.Symbol("g"), x)
			case "frame":
				x = b.CastUnsigned(b.FrameAddress(), 64)
			case "fault":
				x = b.Load64(x)
				b.OnFault(done)
			case "mixed", "twotails":
				b.Branch(b.IsZero(x), done)
			}
			b.TailCallC(target, x)
			if m == "mixed" || m == "fault" || m == "twotails" {
				b.Bind(done)
				if m == "twotails" {
					b.TailCallC(b.Symbol("g"), x)
				} else {
					b.Return(b.Const(1))
				}
			}
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Harden: m == "harden", PCRelativeSymbols: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			if m == "foreign" {
				f.Context = compile.ContextForeign
				f.PCRelativeSymbols = false
			}
			s := compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}
			u, err := lowerUnit(p, s, f)
			if err != nil {
				t.Fatal(err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			t.Log(l)
			if m == "foreign" && (runtime.GOOS != "linux" || runtime.GOARCH != "arm64") {
				// A foreign template is emitted only for the host.
				if u.Report().StackBytes() != 0 {
					t.Fatal("frame kept")
				}
				return
			}
			a, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			ft, err := u.FrameTable()
			if err != nil {
				t.Fatal(err)
			}
			r := u.Report()
			switch m {
			case "harden", "call", "frame":
				if r.StackBytes() == 0 {
					t.Fatal("missing frame")
				}
				return
			case "foreign", "fault":
				// A foreign entry and a faulting access leave the frame out too.
				if r.StackBytes() != 0 || len(ft.Rows) != 1 || ft.Rows[0].CFAOffset != 0 {
					t.Fatal("frame kept:", ft, r)
				}
				return
			}
			if r.StackBytes() != 0 || !r.HasFunctionCalls() || len(ft.Rows) != 1 || ft.Rows[0].CFARegister != 31 || ft.Rows[0].CFAOffset != 0 || len(ft.Rows[0].Saved) != 0 || strings.Contains(l, "ret") != (m == "mixed") {
				t.Fatal(ft, r)
			}
			if m == "direct" || m == "indirect" {
				if ft.CodeBytes != 4 && m == "direct" {
					t.Fatal(ft)
				}
			}
			rel := a.Relocations()
			if m == "indirect" {
				// A frameless tail branches through the target's register.
				if len(rel) != 0 || !strings.Contains(l, "br X") {
					t.Fatal(rel)
				}
			} else if len(rel) == 0 || rel[0].Encoding != machine.RelocARM64Branch26 || m == "twotails" && len(rel) != 2 {
				t.Fatal(rel)
			}
			s.Tier = compile.TierBaseline
			base, err := lowerUnit(p, s, f)
			if err != nil {
				t.Fatal(err)
			}
			br := base.Report()
			// The baseline tier leaves the frame out as well.
			if br.StackBytes() != 0 || !slices.Equal(r.ClobberedRegisters(), br.ClobberedRegisters()) || !slices.Equal(r.ClobberedFPRegisters(), br.ClobberedFPRegisters()) || r.FlagsClobbered() != br.FlagsClobbered() {
				t.Fatal(r, br)
			}
		})
	}
}

func TestLeafTailPaths(t *testing.T) {
	for _, mode := range []string{"empty", "swap", "three", "area", "pressure", "switch", "prior", "asyncScope", "checkpoint", "mixedSwap"} {
		t.Run(mode, func(t *testing.T) {
			b := n.NewBuilder()
			x, y := b.Param(), b.Param()
			a := b.Symbol("a")
			switch mode {
			case "empty":
				l := b.NewLabel()
				b.Branch(b.IsZero(x), l)
				b.Return(b.Const(1))
				b.Bind(l)
				b.TailCallC(a, x, y)
			case "asyncScope":
				b.Enter(builder.AsyncSafe)
				z := b.Add(x, y)
				b.Leave(z)
				b.TailCallC(a, z)
			case "checkpoint":
				b.Checkpoint(b.CastNative(x), b.CastNative(y))
				b.TailCallC(a, y)
			case "mixedSwap":
				l := b.NewLabel()
				b.Branch(b.IsZero(x), l)
				b.TailCallC(a, y, x)
				b.Bind(l)
				b.Return(b.Const(0))
			case "swap":
				b.TailCallC(a, y, x)
			case "three":
				l, r := b.NewLabel(), b.NewLabel()
				b.Branch(b.IsZero(x), l)
				b.Branch(b.IsZero(y), r)
				b.TailCallC(a, x, y)
				b.Bind(l)
				b.TailCallC(b.Symbol("b"), y, x)
				b.Bind(r)
				b.TailCallC(b.Symbol("c"), x, y)
			case "area":
				b.TailCallC(a, x)
			case "pressure":
				var v []n.Value
				for i := range 40 {
					v = append(v, b.Load64(b.Add(x, b.Const(uint64(8*i)))))
				}
				for _, w := range v {
					y = b.Add(y, w)
				}
				b.TailCallC(a, y)
			case "switch":
				var labs []n.Label
				for range 12 {
					labs = append(labs, b.NewLabel())
				}
				def := b.NewLabel()
				b.Switch(x, labs, def)
				for i, l := range labs {
					b.Bind(l)
					b.TailCallC(a, b.Const(uint64(i)))
				}
				b.Bind(def)
				b.Return(x)
			case "prior":
				v := b.Var(x)
				z := b.CallC(b.Symbol("other"), y)
				b.TailCallC(a, b.Get(v), z)
			}
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			if mode == "area" {
				q := p.Clone()
				q.StackAreas = []ir.StackArea{{Bytes: 32, Align: 8}}
				p, err = ir.Seal(q)
				if err != nil {
					t.Fatal(err)
				}
			}
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, PCRelativeSymbols: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}}
			u, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, f)
			if err != nil {
				t.Fatal(err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			ft, err := u.FrameTable()
			if err != nil {
				t.Fatal(err)
			}
			a1, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			t.Log(l)
			r := u.Report()
			if mode == "switch" && !strings.Contains(l, "ldrsw X17") || mode == "pressure" && !strings.Contains(l, "stp X19, X20") || mode == "prior" && !strings.Contains(l, "str X19") {
				t.Fatal(l)
			}
			if mode == "mixedSwap" && (!strings.Contains(l, "cbz X0") || !strings.Contains(l, "movz X0, #0x0") || !strings.Contains(l, "ret")) {
				t.Fatal(l)
			}
			if mode == "empty" || mode == "swap" || mode == "three" || mode == "mixedSwap" {
				if r.StackBytes() != 0 || len(ft.Rows) != 1 || ft.Rows[0].CFARegister != 31 || ft.Rows[0].CFAOffset != 0 || len(ft.Rows[0].Saved) != 0 || strings.Contains(l, "stp ") || strings.Contains(l, "ldp ") || !strings.Contains(l, "b <a>") {
					t.Fatal(l, ft)
				}
				if mode == "three" && len(a1.Relocations()) != 3 || mode == "swap" && strings.Count(l, "mov ") < 3 || mode == "empty" && (!strings.Contains(l, "ret") || !strings.Contains(l, "cbz X0, 0xc") || !strings.Contains(l, "000c  b <a>")) {
					t.Fatal(l)
				}
			} else if r.StackBytes() == 0 || !strings.Contains(l, "stp X29, X30") || !strings.Contains(l, "ldp X29, X30") {
				t.Fatal(l, ft)
			}
		})
	}
}
