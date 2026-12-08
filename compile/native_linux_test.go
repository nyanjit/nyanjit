//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"fmt"
	"runtime"
	"testing"
	"unsafe"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irinterp"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestNativeExecutes runs native programs on this host at both tiers and
// through the SSA pipeline, and compares each result with the interpreter's
// at this host's pointer width: on 386, native values are 32 bits.
func TestNativeExecutes(t *testing.T) {
	inputs := [][2]uint64{{0, 0}, {1, 2}, {0x7fffffff, 3}, {0x80000000, 0xffffffff}, {^uint64(0), 5}, {0x123456789abcdef0, 0xfedcba9876543210}, {100, 1 << 31}}
	f := compile.Func{ABI: abi.C, Stack: nativePlatform}
	for _, ssa := range []bool{false, true} {
		t.Run(fmt.Sprintf("ssa=%v", ssa), func(t *testing.T) {
			if ssa {
				compile.WithSSAPipeline(t)
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				if ssa && tier == compile.TierBaseline {
					continue
				}
				for _, c := range nativeCases[:3] {
					program := nativeSeal(t, c.program(t, nativeWidth))
					target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
					if err != nil {
						t.Fatal(err)
					}
					u, err := compile.Lower(target, program, f)
					if err != nil {
						t.Fatalf("%s: %v", c.name, err)
					}
					template, err := u.Template()
					if err != nil {
						t.Fatalf("%s: %v", c.name, err)
					}
					code, err := template.Bind(nil)
					if err != nil {
						t.Fatalf("%s: %v", c.name, err)
					}
					for _, in := range inputs {
						args := []uint64{in[0], in[1]}
						var got uintptr
						switch c.name {
						case "loop":
							args = []uint64{in[0] & 0xffff}
							got, err = code.Call(uintptr(args[0]))
						case "memory":
							host, interpreted := [4]uint32{uint32(in[0]), uint32(in[1]), 7, 9}, [4]uint32{uint32(in[0]), uint32(in[1]), 7, 9}
							got, err = code.Call(uintptr(unsafe.Pointer(&host[0])))
							args = []uint64{uint64(uintptr(unsafe.Pointer(&interpreted[0])))}
							want, ierr := irinterp.Run(program, args, nil)
							runtime.KeepAlive(&interpreted)
							if ierr != nil || !want.Matches(uint64(got), 0) || host != interpreted {
								t.Errorf("tier %d %s %#x: native %#x %v, interpreter %v %v", tier, c.name, in, got, host, want, interpreted)
							}
							continue
						default:
							got, err = code.Call(uintptr(in[0]), uintptr(in[1]))
						}
						if err != nil {
							t.Fatal(err)
						}
						want, err := irinterp.Run(program, args, nil)
						if err != nil {
							t.Fatal(err)
						}
						if !want.Matches(uint64(got), 0) {
							t.Errorf("tier %d %s %#x: native %#x, interpreter %v", tier, c.name, args, got, want)
						}
					}
					code.Close()
				}
			}
		})
	}
}

// TestNativeExecutesOnTarget checks a native comparison immediate on this
// host: -1 compares as all ones at the host's pointer width.
func TestNativeExecutesOnTarget(t *testing.T) {
	program := nativeSeal(t, &ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: nativeWidth},
		{Op: ir.OpConst, Bits: nativeWidth, Imm: ^uint64(0)},
		{Op: ir.OpCompare, Bits: nativeWidth, A: 0, B: 1, Imm: uint64(ir.BranchEqual)},
	}, Result: 2})
	code, err := nyanjit.Compile(program, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: nativePlatform})
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	for _, x := range []uintptr{0, ^uintptr(0), ^uintptr(0) >> 1} {
		got, err := code.Call(x)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]uintptr{true: 1}[x == ^uintptr(0)]; got != want {
			t.Errorf("%#x == native -1: %d, want %d", x, got, want)
		}
	}
}
