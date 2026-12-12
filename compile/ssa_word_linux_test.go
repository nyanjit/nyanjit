//go:build linux && (amd64 || arm64 || loong64 || riscv64 || ppc64le)

package compile_test

import (
	"runtime"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

func TestSSAWordPredicates(t *testing.T) {
	compile.WithSSAPipeline(t)
	cases := []struct {
		name string
		cond func(*n.Builder, n.Value, n.Value) n.Predicate
	}{
		{"value", func(b *n.Builder, a, c n.Value) n.Predicate {
			return b.Compare(b.SignExtend(a, 32), ir.BranchLess, b.SignExtend(c, 32))
		}},
		{"branch", func(b *n.Builder, a, c n.Value) n.Predicate {
			return b.Compare(b.SignExtend(a, 32), ir.BranchLess, b.SignExtend(c, 32))
		}},
		{"cast", func(b *n.Builder, a, c n.Value) n.Predicate {
			return b.Compare(b.CastUnsigned(a, 32), ir.BranchBelow, b.CastUnsigned(c, 32))
		}},
		{"cast-signed", func(b *n.Builder, a, c n.Value) n.Predicate {
			return b.Compare(b.CastUnsigned(a, 32), ir.BranchLess, b.CastUnsigned(c, 32))
		}},
		{"wide-reader", func(b *n.Builder, a, c n.Value) n.Predicate {
			return b.Compare(b.CastUnsigned(a, 64), ir.BranchBelow, b.SignExtend(c, 32))
		}},
		{"bit-63", func(b *n.Builder, a, _ n.Value) n.Predicate {
			return b.IsZero(b.And(a, b.Const(1<<63)))
		}},
		{"bit-31", func(b *n.Builder, a, _ n.Value) n.Predicate {
			return b.IsZero(b.And(a, b.ConstBits(32, 1<<31))).Not()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := n.NewBuilder()
			var a, c n.Value
			wide := tc.name == "cast" || tc.name == "cast-signed" || tc.name == "bit-63"
			if wide {
				a, c = b.ParamBits(64), b.ParamBits(64)
			} else {
				a, c = b.ParamBits(32), b.ParamBits(32)
			}
			predicate := tc.cond(b, a, c)
			if tc.name == "value" {
				b.Return(b.PredicateValue(predicate, 64))
			} else {
				yes := b.NewLabel()
				b.Branch(predicate, yes)
				b.Return(b.Const(0))
				b.Bind(yes)
				b.Return(b.Const(1))
			}
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			f := compile.Func{ABI: abi.C}
			listing, err := lowerListing(p, compile.TargetSpec{}, f)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("\n%s", listing)
			if runtime.GOARCH == "arm64" {
				switch tc.name {
				case "value", "branch", "cast":
					if !strings.Contains(listing, "cmp W") || strings.Contains(listing, "sbfm") || strings.Contains(listing, "ubfm") {
						t.Errorf("32-bit comparison materialized an extension:\n%s", listing)
					}
				case "bit-31", "bit-63":
					if (!strings.Contains(listing, "tbz ") && !strings.Contains(listing, "tbnz ")) ||
						strings.Contains(listing, "and ") || strings.Contains(listing, "ands ") {
						t.Errorf("single-bit branch materialized the mask:\n%s", listing)
					}
				}
			}
			tmpl, err := lowerTemplate(p, compile.TargetSpec{}, f)
			if err != nil {
				t.Fatal(err)
			}
			code, err := tmpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			patterns := []uint64{0, 1, 0x7fffffff, 0x80000000, 0xffffffff, 1 << 63, ^uint64(0)}
			for _, x := range patterns {
				for _, y := range patterns {
					irX, irY := x, y
					if !wide {
						irX, irY = uint64(uint32(x)), uint64(uint32(y))
						x = irX | 0xa500000000000000
						y = irY | 0x5a00000000000000
					}
					want, err := irinterp.Run(p, []uint64{irX, irY}, nil)
					if err != nil {
						t.Fatal(err)
					}
					got, err := code.Call(uintptr(x), uintptr(y))
					if err != nil || uint64(got) != want.Lo {
						t.Errorf("args %#x,%#x: got %d (%v), want %d", x, y, got, err, want.Lo)
					}
				}
			}
		})
	}
}
