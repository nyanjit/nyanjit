package compile_test

import (
	"fmt"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// stackSkipStore matches a store instruction in a listing, per target.
var stackSkipStore = map[string]*regexp.Regexp{
	"arm64":   regexp.MustCompile(`^st(r|p|ur)\S* `),
	"amd64":   regexp.MustCompile(`^(mov\S* (byte|word|dword|qword) ptr \[|movsd \[)`),
	"386":     regexp.MustCompile(`^(mov\S* (byte|word|dword|qword) ptr \[|movsd \[)`),
	"riscv64": regexp.MustCompile(`^s[bhwd] `),
	"loong64": regexp.MustCompile(`^st\.[bhwd] `),
	"ppc64le": regexp.MustCompile(`^st[bhwd]u?x? `),
}

// stackSkipProgram returns a raw program with one area of words
// pointer-sized words that stores its argument to word 1 and returns it
// loaded back: it reads nothing the zeroing would have written.
func stackSkipProgram(t testing.TB, bits uint8, words int) *ir.SealedProgram {
	t.Helper()
	p := &ir.Program{StackAreas: []ir.StackArea{{Bytes: words * int(bits/8), Align: int(bits / 8)}}}
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	load, store := ir.OpLoad64, ir.OpStore64
	if bits == 32 {
		load, store = ir.OpLoad32, ir.OpStore32
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	base := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	at := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: base, B: add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64(bits / 8)})})
	add(ir.Instruction{Op: store, Bits: bits, A: at, B: x, Aligned: bits == 32})
	p.Result = add(ir.Instruction{Op: load, Bits: bits, A: at, Aligned: bits == 32})
	sealed, err := ir.SealOwned(p)
	if err != nil {
		t.Fatal(err)
	}
	return sealed
}

// stackSkipAddress matches a listing line's leading offset (386 listings
// have none).
var stackSkipAddress = regexp.MustCompile(`^\s*[0-9a-f]{4,}:?\s+`)

func stackSkipStores(arch, listing string) int {
	n := 0
	for _, l := range strings.Split(listing, "\n") {
		if stackSkipStore[arch].MatchString(stackSkipAddress.ReplaceAllString(strings.TrimSpace(l), "")) {
			n++
		}
	}
	return n
}

// Func.SkipStackAreaZeroing drops the prologue's zero stores at both tiers
// and in the SSA pipeline, keeps the frame or workspace that holds the
// areas, and changes nothing under Harden.
func TestStackAreaSkipZeroing(t *testing.T) {
	const words = 6
	for _, arch := range stackArchitectures {
		bits := pointerBits(arch)
		p := stackSkipProgram(t, bits, words)
		for _, pipeline := range []string{"optimized", "baseline", "ssa"} {
			var tg compile.Target
			var err error
			switch pipeline {
			case "optimized":
				tg, err = compile.NewTarget(compile.TargetSpec{Architecture: arch})
			case "baseline":
				tg, err = compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline})
			case "ssa":
				tg, err = compile.KeepFlagWrites(compile.TargetSpec{Architecture: arch})
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, stack := range []compile.StackPolicy{{Practice: abi.StackPlatform, BytesAvailable: 4096}, {}} {
				lower := func(skip, harden bool) (*compile.Unit, string) {
					t.Helper()
					u, err := compile.Lower(tg, p, compile.Func{ABI: abi.C, Stack: stack, SkipStackAreaZeroing: skip, Harden: harden})
					if err != nil {
						t.Fatalf("%s/%s/stack%d: %v", arch, pipeline, stack.Practice, err)
					}
					l, err := u.Listing()
					if err != nil {
						t.Fatalf("%s/%s/stack%d: %v", arch, pipeline, stack.Practice, err)
					}
					return u, l
				}
				name := fmt.Sprintf("%s/%s/stack%d", arch, pipeline, stack.Practice)
				zeroed, zl := lower(false, false)
				skipped, sl := lower(true, false)
				zr, sr := zeroed.Report(), skipped.Report()
				if zr.StackBytes() != sr.StackBytes() || zr.WorkspaceBytes() != sr.WorkspaceBytes() {
					t.Errorf("%s: %d stack and %d workspace bytes with the option, %d and %d without", name, sr.StackBytes(), sr.WorkspaceBytes(), zr.StackBytes(), zr.WorkspaceBytes())
				}
				// Six words take at least three zero stores (pairs on
				// arm64); the SSA pipeline keeps one on the last word.
				if z, s := stackSkipStores(arch, zl), stackSkipStores(arch, sl); z-s < 2 {
					t.Errorf("%s: %d stores with the option, %d without:\n%s\n---\n%s", name, s, z, sl, zl)
				}
				_, hl := lower(false, true)
				_, hsl := lower(true, true)
				// Harden blinds constants with fresh keys on every compile,
				// so its listings differ in their constants; the stores stay.
				if h, hs := stackSkipStores(arch, hl), stackSkipStores(arch, hsl); h != hs || h < stackSkipStores(arch, zl) {
					t.Errorf("%s: %d stores under Harden with the option, %d without:\n%s\n---\n%s", name, hs, h, hsl, hl)
				}
				if arch != runtime.GOARCH || runtime.GOOS != "linux" {
					continue
				}
				template, err := skipped.Template()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				code, err := template.Bind(nil)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, x := range []uintptr{0x5a5a, 7, 0x1234} {
					if got, err := code.Call(x); err != nil || got != x {
						t.Errorf("%s(%#x) = %#x, %v", name, x, got, err)
					}
				}
				code.Close()
			}
		}
	}
}
