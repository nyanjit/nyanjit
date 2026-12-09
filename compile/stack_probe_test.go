package compile_test

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// manyCallsBuild is nyancc's large-frame reproducer, int f0(void) { int
// v0 = g(0); ... int vN = g(N); return v0 + ... + vN; }: count results of C
// calls to callee, all live until the final sum, so that they spill to a
// frame of more than 4096 bytes.
func manyCallsBuild(callee uintptr, count int) func(*n.Builder) {
	return func(b *n.Builder) {
		values := make([]n.Value, count)
		for k := range values {
			values[k] = b.CallC(b.ConstNative(uint64(callee)), b.Const(uint64(k)))
		}
		sum := values[0]
		for _, v := range values[1:] {
			sum = b.Add(sum, v)
		}
		b.Return(sum)
	}
}

// stackProbeLines are, per target, the listing's stack probe and the
// instruction that moves SP to the frame's bottom, which every probe
// precedes (on arm64 in the frame-record form; in Go's layout the frame is
// also built in X17).
var stackProbeLines = map[string][2]*regexp.Regexp{
	"amd64":   {regexp.MustCompile(`mov qword ptr \[RSP - \d+\], RSP$`), regexp.MustCompile(`sub RSP, \d+$`)},
	"386":     {regexp.MustCompile(`mov dword ptr \[ESP - \d+\], ESP$`), regexp.MustCompile(`sub ESP, \d+$`)},
	"arm64":   {regexp.MustCompile(`str XZR, \[X17\]$`), regexp.MustCompile(`mov SP, X17$`)},
	"riscv64": {regexp.MustCompile(`sd x0, 0\(x31\)$`), regexp.MustCompile(`addi x2, x31, -2048$`)},
	"loong64": {regexp.MustCompile(`st\.d r0, 0\(r20\)$`), regexp.MustCompile(`addi\.d r3, r20, -2048$`)},
	"ppc64le": {regexp.MustCompile(`stdu r11, -4096\(r11\)$`), regexp.MustCompile(`stdux? r1, `)},
}

// checkStackProbes checks that listing l, of a frame of frame bytes above
// 4096, probes the stack at least (frame-1)/4096 times before SP moves
// (riscv64 and loong64 probe every 4064 bytes, after odd steps of 2032).
func checkStackProbes(t *testing.T, name, arch, l string, frame int) {
	t.Helper()
	patterns := stackProbeLines[arch]
	probes, moved := 0, false
	for _, line := range strings.Split(l, "\n") {
		switch {
		case patterns[0].MatchString(line):
			if moved {
				t.Errorf("%s: a probe after SP moved:\n%s", name, l)
				return
			}
			probes++
		case patterns[1].MatchString(line):
			moved = true
		}
		if moved {
			break
		}
	}
	want := (frame - 1) / 4096
	if arch == "amd64" || arch == "386" {
		want++ // the bottom's probe too
	}
	if !moved || probes < want {
		t.Errorf("%s: frame %d: %d probes before SP moves (moved %v), want at least %d:\n%s", name, frame, probes, moved, want, firstLines(l, 24))
	}
}

func firstLines(l string, count int) string {
	lines := strings.Split(l, "\n")
	return strings.Join(lines[:min(count, len(lines))], "\n")
}

// TestStackProbeListings lowers the 520- and 660-value reproducers as
// ContextExternal and ContextForeign C functions on six targets, at both
// tiers and through the SSA pipeline, and checks that their frames, above
// 4096 bytes, are probed before SP moves.
func TestStackProbeListings(t *testing.T) {
	for _, pipeline := range []string{"baseline", "optimized", "ssa"} {
		t.Run(pipeline, func(t *testing.T) {
			tier := compile.TierOptimized
			switch pipeline {
			case "baseline":
				tier = compile.TierBaseline
			case "ssa":
				compile.WithSSAPipeline(t)
			}
			for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				for _, count := range []int{520, 660} {
					for _, context := range []compile.Context{compile.ContextExternal, compile.ContextForeign} {
						name := fmt.Sprintf("%s %d values context %d", arch, count, context)
						b := n.NewBuilder()
						manyCallsBuild(0x1000, count)(b)
						p, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: context, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}})
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						l, err := u.Listing()
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						frame := u.Report().StackBytes()
						if frame <= 4096 {
							t.Fatalf("%s: frame %d, want one above 4096", name, frame)
						}
						checkStackProbes(t, name, arch, l, frame)
					}
				}
			}
		})
	}
}

// TestStackBudgetErrorDetail checks that a frame above
// StackPolicy.BytesAvailable reports ErrStackRequired with the bytes needed
// and the budget, in the baseline engine and the SSA pipeline.
func TestStackBudgetErrorDetail(t *testing.T) {
	for _, pipeline := range []string{"baseline", "ssa"} {
		t.Run(pipeline, func(t *testing.T) {
			tier := compile.TierBaseline
			if pipeline == "ssa" {
				tier = compile.TierOptimized
				compile.WithSSAPipeline(t)
			}
			for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				// Straight-line and with control flow, which the SSA
				// pipeline emits separately.
				for _, control := range []bool{false, true} {
					b := n.NewBuilder()
					if control {
						skip := b.NewLabel()
						b.Branch(b.Compare(b.Param(), ir.BranchEqual, b.Const(0)), skip)
						manyCallsBuild(0x1000, 520)(b)
						b.Bind(skip)
						b.Return(b.Const(7))
					} else {
						manyCallsBuild(0x1000, 520)(b)
					}
					p, err := b.Finish()
					if err != nil {
						t.Fatal(err)
					}
					_, err = compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4000}})
					if !errors.Is(err, compile.ErrStackRequired) {
						t.Fatalf("%s control %v: %v, want ErrStackRequired", arch, control, err)
					}
					if !regexp.MustCompile(`call frame \d{4} exceeds the 4000 bytes StackPolicy\.BytesAvailable allows: `).MatchString(err.Error()) {
						t.Errorf("%s control %v: %q does not name the frame and the budget", arch, control, err)
					}
				}
			}
		})
	}
}
