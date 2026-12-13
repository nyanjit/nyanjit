//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"regexp"
	"strconv"
	"strings"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// Constants are bit patterns, not binary64 encodings of the same number.
// The non-argument FP results stay live across the call and two label edges;
// constants used again afterwards must be rematerialized in binary32 format.
func scenarioProgram21(seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	pressure := 36 + int(seed%3)*4
	if size > 400 {
		pressure += min(20, (size-400)/100)
	}
	meta := scenarioMeta{Shape: 21, Seed: seed, Loops: 1, LiveAcross: pressure, Reach: map[string]int{}}
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	acc := b.Var(b.Float32(0.125))
	hash := b.Var(b.Xor(z, w))
	left := b.Var(count)
	head, done := b.NewLabel(), b.NewLabel()
	branch, join := b.NewLabel(), b.NewLabel()
	b.Jump(head)
	b.Bind(head)
	b.Branch(b.IsZero(b.Get(left)), done)
	input := b.FFromUnsigned(b.And(x, b.ConstBits(32, 31)), 32)
	patterns := []uint64{0x3dcccccd, 0x3eaaaaab, 0x3f800001, 0x3f000001, 0x3e4ccccd, 0x3f7fffff}
	constants := make([]n.Value, pressure)
	live := make([]n.Value, pressure)
	for i := range live {
		bits := patterns[i%len(patterns)]
		if i >= len(patterns) {
			bits += uint64((i / len(patterns)) * 2)
		}
		constants[i] = b.ConstBits(32, bits)
		live[i] = b.FAdd(input, constants[i])
	}
	got := scenarioCall2021(b, ctx, env, 0, []n.Value{live[0], live[len(live)-1], constants[0], b.Get(hash), b.Get(left)})
	meta.Calls++
	b.Set(hash, b.Xor(b.Get(hash), got))
	gotFloat := b.FFromUnsigned(b.And(got, b.ConstBits(32, 63)), 32)
	b.Branch(b.IsZero(b.And(y, b.ConstBits(32, 1))), branch)
	b.Set(acc, b.FAdd(gotFloat, constants[0]))
	b.Jump(join)
	b.Bind(branch)
	b.Set(acc, b.FSub(gotFloat, constants[1]))
	b.Jump(join)
	b.Bind(join)
	sum := b.Get(acc)
	for i, value := range live {
		sum = b.FAdd(sum, b.FAdd(value, constants[(i+int(seed%int64(len(constants))))%len(constants)]))
	}
	// Observe both halves through integer loads. A widened single store
	// corrupts the canary, and a truncated double leaves stale bytes.
	slot := n.StackData[struct {
		Lo, Hi uint32
		Align  uint64
	}](b)
	addr := slot.Addr()
	upper := b.Add(addr, b.ConstNative(4))
	b.Store32(upper, b.ConstBits(32, 0xa55aa55a))
	slot.At("Lo").Store(sum)
	b.Set(hash, b.Add(b.Get(hash), b.Xor(b.Load32(addr), b.Load32(upper))))
	reloaded := b.FAdd(slot.Field("Lo"), b.Float32(0.25))
	b.Store64(addr, b.FConvert(reloaded, 64))
	b.Set(hash, b.Xor(b.Get(hash), b.Add(b.Load32(addr), b.Load32(upper))))
	b.Set(acc, sum)
	got2 := scenarioCall2021(b, ctx, env, 1, []n.Value{b.Get(acc), constants[0], constants[1], b.Get(hash), b.Get(left)})
	meta.Calls++
	b.Set(hash, b.Add(b.Get(hash), got2))
	b.Set(left, b.Sub(b.Get(left), b.ConstBits(32, 1)))
	b.Jump(head)
	b.Bind(done)
	b.Return(b.Xor(b.Get(acc), b.Get(hash)))
	meta.Reach["float32_constants_ir"] = pressure
	meta.Reach["float32_values_live_across_call_ir"] = pressure
	meta.Reach["float32_values_across_label_ir"] = pressure
	meta.Reach["float32_constant_uses_after_call_ir"] = pressure + 4
	return scenarioFinish2021(b, meta)
}

// These are actual emitted instruction counts, separate from IR intent.
// A literal load may be the first materialization or a rematerialization;
// the static listing cannot distinguish their allocator provenance.
func scenarioObserve2021(shape int, arch string, u *compile.Unit) map[string]int {
	out := map[string]int{}
	if shape != 21 {
		return out
	}
	listing, err := u.Listing()
	if err != nil {
		return out
	}
	lines := strings.Split(strings.ToLower(listing), "\n")
	seen := map[int64]bool{}
	for index, line := range lines {
		literal, spill, reload := false, false, false
		switch arch {
		case "arm64":
			literal = strings.Contains(line, "ldr s") && strings.Contains(line, "literal")
			spill = (strings.Contains(line, "str s") || strings.Contains(line, "str d")) && strings.Contains(line, "[sp")
			reload = (strings.Contains(line, "ldr s") || strings.Contains(line, "ldr d")) && strings.Contains(line, "[sp")
		case "amd64", "386":
			literal = strings.Contains(line, "movss") && strings.Contains(line, "literal")
			if (strings.Contains(line, "movss") || strings.Contains(line, "movsd")) && (strings.Contains(line, "[rsp") || strings.Contains(line, "[esp")) {
				// The rendered destination precedes the first comma.
				comma := strings.IndexByte(line, ',')
				if comma >= 0 {
					spill = strings.Contains(line[:comma], "[")
					reload = !spill
				}
			}
		case "riscv64":
			literal = strings.Contains(line, "flw ") && strings.Contains(line, "(x31)")
			spill = (strings.Contains(line, "fsw ") || strings.Contains(line, "fsd ")) && strings.Contains(line, "(x2)")
			reload = (strings.Contains(line, "flw ") || strings.Contains(line, "fld ")) && strings.Contains(line, "(x2)")
		case "ppc64le":
			literal = strings.Contains(line, "lfs ") && strings.Contains(line, "(r11)")
			spill = (strings.Contains(line, "stfs ") || strings.Contains(line, "stfd ")) && strings.Contains(line, "(r1)")
			reload = (strings.Contains(line, "lfs ") || strings.Contains(line, "lfd ")) && strings.Contains(line, "(r1)")
		case "loong64":
			literal = strings.Contains(line, "fld.s ") && strings.Contains(line, "(r19)")
			spill = (strings.Contains(line, "fst.s ") || strings.Contains(line, "fst.d ")) && strings.Contains(line, "(r3)")
			reload = (strings.Contains(line, "fld.s ") || strings.Contains(line, "fld.d ")) && strings.Contains(line, "(r3)")
		}
		if literal {
			out["float32_literal_loads_physical"]++
			if address, ok := scenarioLiteralAddress21(arch, lines, index); ok {
				if seen[address] {
					out["float32_repeat_literal_loads_physical"]++
				}
				seen[address] = true
			}
		}
		if spill {
			out["float_stack_stores_physical"]++
		}
		if reload {
			out["float_stack_loads_physical"]++
		}
	}
	return out
}

// Resolve the literal address using the documented PC-relative expansion.
// Repeated loads of one pool entry demonstrate its materialization at more
// than one physical point; this is not a private allocator-hook counter.
func scenarioLiteralAddress21(arch string, lines []string, i int) (int64, bool) {
	line := lines[i]
	parse := func(pattern, text string, base int) (int64, bool) {
		match := scenarioLiteralPatterns21[pattern].FindStringSubmatch(text)
		if len(match) < 2 {
			return 0, false
		}
		n, e := strconv.ParseInt(match[1], base, 64)
		return n, e == nil
	}
	switch arch {
	case "arm64":
		n, ok := parse(`, (0x[0-9a-f]+) # literal`, line, 0)
		return n, ok
	case "amd64", "386":
		n, ok := parse(`literal(?: \+)? (0x[0-9a-f]+)`, line, 0)
		return n, ok
	case "riscv64":
		if i == 0 {
			return 0, false
		}
		pc, ok := parse(`^\s*([0-9a-f]+)`, lines[i-1], 16)
		if !ok {
			return 0, false
		}
		hi, ok := parse(`auipc x31, 0x([0-9a-f]+)`, lines[i-1], 16)
		if !ok {
			return 0, false
		}
		if hi >= 1<<19 {
			hi -= 1 << 20
		}
		lo, ok := parse(`, (-?[0-9]+)\(x31\)`, line, 10)
		return pc + (hi << 12) + lo, ok
	case "loong64":
		if i == 0 {
			return 0, false
		}
		pc, ok := parse(`^\s*([0-9a-f]+)`, lines[i-1], 16)
		if !ok {
			return 0, false
		}
		hi, ok := parse(`pcaddu12i r19, 0x([0-9a-f]+)`, lines[i-1], 16)
		if !ok {
			return 0, false
		}
		if hi >= 1<<19 {
			hi -= 1 << 20
		}
		lo, ok := parse(`, (-?[0-9]+)\(r19\)`, line, 10)
		return pc + (hi << 12) + lo, ok
	case "ppc64le":
		if i == 0 {
			return 0, false
		}
		pc, ok := parse(`^\s*([0-9a-f]+):`, line, 16)
		if !ok {
			return 0, false
		}
		hi, ok := parse(`addis r11, r11, (-?[0-9]+)`, lines[i-1], 10)
		if !ok {
			return 0, false
		}
		lo, ok := parse(`, (-?[0-9]+)\(r11\)`, line, 10)
		return pc - 8 + (hi << 16) + lo, ok
	}
	return 0, false
}

var scenarioLiteralPatterns21 = func() map[string]*regexp.Regexp {
	patterns := []string{`, (0x[0-9a-f]+) # literal`, `pcaddu12i r19, 0x([0-9a-f]+)`, `, (-?[0-9]+)\(r19\)`, `literal(?: \+)? (0x[0-9a-f]+)`, `^\s*([0-9a-f]+)`, `auipc x31, 0x([0-9a-f]+)`, `, (-?[0-9]+)\(x31\)`, `^\s*([0-9a-f]+):`, `addis r11, r11, (-?[0-9]+)`, `, (-?[0-9]+)\(r11\)`}
	out := map[string]*regexp.Regexp{}
	for _, pattern := range patterns {
		out[pattern] = regexp.MustCompile(pattern)
	}
	return out
}()
