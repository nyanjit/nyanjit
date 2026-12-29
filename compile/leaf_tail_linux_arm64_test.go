//go:build linux && arm64

package compile_test

import (
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/compile"
)

func TestLeafTailNative(t *testing.T) {
	requireForeign(t)
	for _, name := range []string{"direct", "indirect", "mixed"} {
		t.Run(name, func(t *testing.T) {
			external := compile.Func{ABI: abi.C, Context: compile.ContextExternal, PCRelativeSymbols: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
			lower := func(b *n.Builder, f compile.Func) *compile.Unit {
				t.Helper()
				p, err := b.Finish()
				if err != nil {
					t.Fatal(err)
				}
				u, err := lowerUnit(p, compile.TargetSpec{Architecture: "arm64", Tier: compile.TierOptimized}, f)
				if err != nil {
					t.Fatal(err)
				}
				return u
			}
			template := func(u *compile.Unit) *execution.Template {
				t.Helper()
				a, err := u.Template()
				if err != nil {
					t.Fatal(err)
				}
				return a
			}
			// A noncommutative result makes both halves of the argument swap observable.
			b := n.NewBuilder()
			x, y := b.Param(), b.Param()
			b.Return(b.Add(x, b.Mul(y, b.Const(3))))
			sink := lower(b, external)
			if sink.Report().StackBytes() != 0 {
				t.Fatal("unexpected target frame")
			}
			target, err := template(sink).Bytes(nil)
			if err != nil {
				t.Fatal(err)
			}

			b = n.NewBuilder()
			x, y = b.Param(), b.Param()
			switch name {
			case "indirect":
				b.TailCallC(b.Param(), y, x)
			case "mixed":
				done := b.NewLabel()
				b.Branch(b.IsZero(x), done)
				b.TailCallC(b.Symbol("sink"), y, x)
				b.Bind(done)
				b.Return(x)
			default:
				b.TailCallC(b.Symbol("sink"), y, x)
			}
			u := lower(b, external)
			listing, err := u.Listing()
			if err != nil {
				t.Fatal(err)
			}
			if u.Report().StackBytes() != 0 || strings.Contains(listing, "stp X29, X30") {
				t.Fatalf("unexpected frame:\n%s", listing)
			}
			a := template(u)
			rel := a.Relocations()
			if name == "indirect" {
				// A frameless tail branches through the target's register.
				if len(rel) != 0 || !strings.Contains(listing, "br X") {
					t.Fatal(listing)
				}
			} else if len(rel) != 1 || rel[0].Encoding != machine.RelocARM64Branch26 || rel[0].Symbol != "sink" {
				t.Fatal(listing, rel)
			}

			// Bind rejects external templates. Link the only possible relocation
			// within a single image. Its branch displacement is independent of base.
			const base = 0x10000
			size := u.Report().CodeBytes()
			var symbols execution.Symbols
			if len(rel) != 0 {
				symbols = execution.Symbols{"sink": base + uint64(size)}
			}
			body, err := a.LinkAt(symbols, base)
			if err != nil {
				t.Fatal(err)
			}
			if len(body) != size {
				t.Fatalf("body length %d, want %d", len(body), size)
			}
			image, err := execution.NewCode(append(body, target...), execution.CodeOptions{ABI: abi.C, Foreign: true}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer image.Close()
			addr, err := image.EntryAddress()
			if err != nil {
				t.Fatal(err)
			}

			b = n.NewBuilder()
			args := []n.Value{b.Param(), b.Param()}
			if name == "indirect" {
				args = append(args, b.Param())
			}
			b.Return(b.CallC(b.Symbol("callee"), args...))
			foreign := external
			foreign.Context = compile.ContextForeign
			foreign.PCRelativeSymbols = false
			caller, err := template(lower(b, foreign)).Bind(execution.Symbols{"callee": uint64(addr)})
			if err != nil {
				t.Fatal(err)
			}
			defer caller.Close()
			check := func(x, y, want uintptr) {
				t.Helper()
				args := []uintptr{x, y}
				if name == "indirect" {
					args = append(args, addr+uintptr(size))
				}
				got, err := caller.Call(args...)
				if err != nil || got != want {
					t.Fatalf("(%#x,%#x) = %#x, %v, want %#x", x, y, got, err, want)
				}
			}
			for i := uintptr(1); i <= 65536; i++ {
				y := i * 0x9e3779b97f4a7c15
				check(i, y, y+3*i)
				if name == "mixed" {
					check(0, i, 0)
				}
			}
		})
	}
}
