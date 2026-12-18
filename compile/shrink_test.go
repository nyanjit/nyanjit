package compile_test

import (
	"fmt"
	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"slices"
	"strings"
	"testing"
)

func TestWrapColdCalls(t *testing.T) {
	for _, mode := range []string{"fast", "indirect", "baseline", "two", "always", "lr", "fp", "harden", "live", "fault", "noPC", "foreign", "managed"} {
		t.Run(mode, func(t *testing.T) {
			f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, PCRelativeSymbols: mode != "noPC", Harden: mode == "harden", Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			switch mode {
			case "foreign":
				f.Context, f.PCRelativeSymbols = compile.ContextForeign, false
			case "managed":
				f.Context, f.PCRelativeSymbols, f.AssumePointerFree = compile.ContextGoManaged, false, true
			}
			tier := compile.TierOptimized
			if mode == "baseline" {
				tier = compile.TierBaseline
			}
			b := n.NewBuilder()
			x := b.Param()
			target := b.Symbol("helper")
			if mode == "indirect" {
				target = b.ParamNative()
			}
			var fast n.Label
			if mode != "always" {
				fast = b.NewLabel()
				if mode == "fault" {
					x = b.Load64(x)
					b.OnFault(fast)
				}
				b.Branch(b.IsZero(x), fast)
			}
			v := b.CallC(target, x)
			switch mode {
			case "two":
				v = b.CallC(target, v)
			case "live":
				v = b.Add(v, x)
			case "lr":
				v = b.CastUnsigned(b.ReturnAddress(), 64)
			case "fp":
				v = b.CastUnsigned(b.FrameAddress(), 64)
			}
			b.Return(v)
			if mode != "always" {
				b.Bind(fast)
				b.Return(b.Const(3))
			}
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			u, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64", Tier: tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			l, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if mode == "managed" {
				lines := strings.Split(strings.TrimSpace(l), "\n")
				entry := 0
				if compile.SplitPrologues {
					if !strings.Contains(lines[0], "ldr X16, [X28, #16]") {
						t.Fatal(l)
					}
					entry = 4
				}
				if len(lines) <= entry || !strings.Contains(lines[entry], "str X30, [SP, #-") {
					t.Fatalf("missing managed frame\n%s", l)
				}
				return
			}
			ft, err := u.FrameTable()
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(l), "\n")
			if mode != "fast" && mode != "indirect" {
				if !strings.Contains(lines[0], "stp X29, X30") {
					t.Fatalf("expected ordinary entry\n%s", l)
				}
				return
			}
			t.Logf("%s\n%+v", l, ft)
			if strings.Contains(lines[0], "stp") || strings.Count(l, "ldp X29, X30") != 1 || len(ft.Rows) != 3 || ft.ReturnColumn != 30 {
				t.Fatal("missing shrink")
			}
			for i, line := range lines {
				if !strings.Contains(line, "stp X29, X30") {
					continue
				}
				var pc int
				if _, err := fmt.Sscanf(line, "%x", &pc); err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(lines[i+1], "mov X29, SP") || !strings.Contains(lines[i+2], "bl") || !strings.Contains(lines[i+3], "ldp X29, X30") {
					t.Fatal("split call frame")
				}
				for j, off := range []int{0, pc + 4, pc + 16} {
					r := ft.Rows[j]
					var saved []compile.FrameSave
					cfa := 0
					if j == 1 {
						cfa = 32
						saved = []compile.FrameSave{{Register: 29, Offset: -32}, {Register: 30, Offset: -24}}
					}
					if r.Offset != off || r.Undefined || r.CFARegister != 31 || r.CFAOffset != cfa || !slices.Equal(r.Saved, saved) {
						t.Fatalf("row %d %+v", j, r)
					}
				}
			}
		})
	}
}
