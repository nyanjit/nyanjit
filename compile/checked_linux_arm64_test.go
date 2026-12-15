package compile_test

import (
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
)

func TestARM64CheckedWordRun(t *testing.T) {
	t.Setenv(selectReturnEnv, "1")
	for _, kind := range returnGuardCases {
		t.Run(kind, func(t *testing.T) {
			p := checkedReturn(t, kind)
			u, err := lowerUnit(p, compile.TargetSpec{Tier: compile.TierOptimized}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			// A partial conversion can leave a jump to a deleted label.
			// Reject it before executing the generated code.
			if kind == "and" || kind == "or" {
				l, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(l, "csel ") {
					t.Fatalf("compound predicate lost a branch\n%s", l)
				}
			}
			tpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			code, err := tpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			for _, args := range [][3]uint64{{1, 24, 1}, {1, 24, 7}, {5, 2, 5}, {5, 2, 7}, {0, ^uint64(8), 17}, {^uint64(8), ^uint64(0), 17}} {
				want, err := irinterp.Run(p, args[:], nil)
				if err != nil {
					t.Fatal(err)
				}
				got, err := code.Call(uintptr(args[0]), uintptr(args[1]), uintptr(args[2]))
				if err != nil || uint64(got) != want.Lo {
					t.Fatalf("%#x: got %#x (%v), want %#x", args, got, err, want.Lo)
				}
			}
		})
	}
	vals := []uint64{0, 1, 2, 3, 1 << 32, 1 << 62, 1<<63 - 1, 1 << 63, 1<<63 + 1, ^uint64(1), ^uint64(0)}
	for _, kind := range checkedWordCases {
		t.Run(kind, func(t *testing.T) {
			p := checkedWord(t, kind)
			code, err := n.Compile(p, compile.TargetSpec{Tier: compile.TierOptimized}, compile.Func{ABI: abi.C})
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			ref, data := onHeap(new(uint64)), onHeap(new(uint64))
			for _, x := range vals {
				for _, y := range vals {
					*ref, *data = x, x
					want, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(ref))), y}, nil)
					if err != nil {
						t.Fatal(err)
					}
					got, err := code.Call(uintptr(unsafe.Pointer(data)), uintptr(y))
					if err != nil || uint64(got) != want.Lo || *data != *ref {
						t.Fatalf("(%#x,%#x): got %#x stored %#x (%v), want %#x stored %#x", x, y, got, *data, err, want.Lo, *ref)
					}
				}
			}
			runtime.KeepAlive(data)
			runtime.KeepAlive(ref)
		})
	}
}
