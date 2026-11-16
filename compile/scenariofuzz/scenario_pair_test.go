//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"strings"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// The pair fixture is a leaf: the in-process foreign-call boundary does not
// support a 128-bit result. Its trace is empty, and both result words matter.
func scenarioProgram18(seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(64), b.ParamBits(64), b.ParamBits(64), b.ParamBits(64), b.ParamBits(32)
	a := b.CastUnsigned(ctx, 64)
	other := x
	if seed%3 == 0 {
		other = y
	}
	c := b.Add(b.CastUnsigned(other, 64), b.ConstBits(64, 0x9234567800000003))
	lo, hi := b.Mul(a, c), b.MulHigh(a, c)
	meta := scenarioMeta{Shape: 18, Seed: seed, Reach: map[string]int{"pair_returns": 1}}
	switch seed % 3 {
	case 0:
		meta.Reach["pair_ssa_returns"] = 1
	case 1:
		lo = b.Xor(b.CastUnsigned(x, 64), b.CastUnsigned(z, 64))
		hi = b.Add(b.CastUnsigned(ctx, 64), b.CastUnsigned(w, 64))
		vlow, vhigh := b.Var(lo), b.Var(hi)
		lo, hi = b.Get(vlow), b.Get(vhigh)
		meta.Reach["pair_var_returns"] = 1
	case 2:
		lo = y
		hi = b.Sub(b.ConstBits(64, 0xfedcba9801234567), b.CastUnsigned(w, 64))
		vhigh, vlow := b.Var(hi), b.Var(lo)
		lo, hi = b.Get(vlow), b.Get(vhigh)
		meta.Reach["pair_var_returns"] = 1
	}
	_ = count
	b.Return(b.Concat(lo, hi))
	p, err := b.Finish()
	if err == nil {
		raw := p.Clone()
		meta.Instructions, meta.Vars = len(raw.Instructions), len(raw.Variables)
	}
	return p, meta, err
}

// This observes final move patterns, rather than treating reversed IR words
// as proof that the allocated ABI registers actually crossed.
func scenarioObserve1819(shape int, arch string, u *compile.Unit) map[string]int {
	out := map[string]int{}
	if shape != 18 && shape != 19 {
		return out
	}
	listing, err := u.Listing()
	if err != nil {
		return out
	}
	if shape == 18 {
		pair := map[string][2]string{
			"arm64": {"X0", "X1"}, "amd64": {"RAX", "RDX"},
			"riscv64": {"x10", "x11"}, "loong64": {"r4", "r5"},
			"ppc64le": {"r3", "r4"},
		}[arch]
		if pair[0] != "" {
			lines := strings.Split(listing, "\n")
			for i, line := range lines {
				if !scenarioListingMove(line, pair[1], pair[0]) {
					continue
				}
				if i+1 < len(lines) && scenarioListingWrites(lines[i+1], pair[0]) {
					out["pair_high_in_low_abi"]++
					if i > 0 && scenarioListingSpills(lines[i-1], pair[1]) {
						out["pair_both_abi_registers_crossed"]++
					}
				}
			}
		}
	}
	if shape == 19 && (arch == "amd64" || arch == "386") {
		scenarioObserveX86Narrow(listing, out)
	}
	return out
}

// scenarioObserveX86Narrow counts the 8- and 16-bit add, sub and imul forms
// in a shape 19 listing: amd64's narrow-register forms, and the full-register
// operation that a zero-extension of its destination ends (386, and amd64's
// 8-bit imul). It also counts those whose destination was first copied from
// another register (the 386 right-operand reuse class), and the
// zero-extensions of a 16- or 8-bit register (the amd64 imul narrowing class).
func scenarioObserveX86Narrow(listing string, out map[string]int) {
	// Mnemonics are lower case and registers upper case. One pass with
	// no per-line allocation keeps this cheap under QEMU.
	type line struct{ mnemonic, dst, src string }
	parse := func(text string) line {
		text = strings.TrimSpace(text)
		if i := strings.IndexByte(text, ' '); i >= 4 && strings.Trim(text[:i], "0123456789abcdef") == "" {
			text = strings.TrimSpace(text[i:]) // 386 listings omit some PCs
		}
		mnemonic, operands, _ := strings.Cut(text, " ")
		dst, src, _ := strings.Cut(operands, ", ")
		return line{mnemonic, dst, src}
	}
	var previous, current line
	rest := listing
	for rest != "" {
		var text string
		text, rest, _ = strings.Cut(rest, "\n")
		for text != "" {
			var part string
			part, text, _ = strings.Cut(text, ";")
			next := parse(part)
			scenarioCountX86Narrow(previous, current, next, out)
			previous, current = current, next
		}
	}
	scenarioCountX86Narrow(previous, current, line{}, out)
}

// scenarioCountX86Narrow counts l given the line before and after it.
func scenarioCountX86Narrow(before, l, after struct{ mnemonic, dst, src string }, out map[string]int) {
	switch l.mnemonic {
	case "add", "sub", "imul":
		width := scenarioX86RegisterBits(l.dst)
		if width > 16 && after.mnemonic == "movzx" && scenarioX86Family(after.src) == scenarioX86Family(l.dst) {
			width = scenarioX86RegisterBits(after.src)
		}
		if width != 8 && width != 16 {
			return
		}
		key := "x86_narrow8_" + l.mnemonic
		if width == 16 {
			key = "x86_narrow16_" + l.mnemonic
		}
		out[key]++
		if before.mnemonic == "mov" && scenarioX86Family(before.dst) == scenarioX86Family(l.dst) &&
			scenarioX86RegisterBits(before.src) >= 32 && scenarioX86Family(before.src) != scenarioX86Family(l.dst) {
			out[key+"_after_copy"]++
		}
	case "movzx":
		switch scenarioX86RegisterBits(l.src) {
		case 8:
			out["x86_zero_extend8"]++
		case 16:
			out["x86_zero_extend16"]++
		}
	}
}

func scenarioX86Family(r string) string {
	if len(r) >= 2 && r[0] == 'R' && r[1] >= '0' && r[1] <= '9' {
		return strings.TrimRight(r, "WDB")
	}
	if len(r) == 3 && (r[0] == 'R' || r[0] == 'E') {
		r = r[1:]
	}
	if len(r) == 3 && r[2] == 'L' {
		r = r[:2] // SIL, DIL, BPL, SPL
	}
	if len(r) == 2 && (r[1] == 'X' || r[1] == 'L' || r[1] == 'H') && strings.ContainsRune("ABCD", rune(r[0])) {
		r = r[:1]
	}
	return r
}

func scenarioX86RegisterBits(r string) int {
	switch {
	case len(r) >= 2 && r[0] == 'R' && r[1] >= '0' && r[1] <= '9':
		switch r[len(r)-1] {
		case 'B':
			return 8
		case 'W':
			return 16
		case 'D':
			return 32
		}
		return 64
	case len(r) == 3 && r[0] == 'R':
		return 64
	case len(r) == 3 && r[0] == 'E':
		return 32
	case r == "SIL" || r == "DIL" || r == "BPL" || r == "SPL" || len(r) == 2 && (r[1] == 'L' || r[1] == 'H') && strings.ContainsRune("ABCD", rune(r[0])):
		return 8
	case r == "AX" || r == "BX" || r == "CX" || r == "DX" || r == "SI" || r == "DI" || r == "BP" || r == "SP":
		return 16
	}
	return 0
}

func scenarioListingMove(line, dst, src string) bool {
	fields := strings.Fields(strings.NewReplacer(",", " ", "\t", " ").Replace(line))
	for i, field := range fields {
		if (field == "mov" || field == "move" || field == "mr" || field == "addi" || field == "or") && i+2 < len(fields) && fields[i+1] == dst && fields[i+2] == src {
			return true
		}
	}
	return false
}

func scenarioListingSpills(line, src string) bool {
	fields := strings.Fields(strings.NewReplacer(",", " ", "\t", " ").Replace(line))
	for i, field := range fields {
		if (field == "str" || field == "stur" || field == "sd" || field == "st.d" || field == "std") && i+1 < len(fields) && fields[i+1] == src {
			return true
		}
		if field == "mov" && len(fields) > i+3 && fields[len(fields)-1] == src && strings.Contains(line, "[") {
			return true
		}
	}
	return false
}

func scenarioListingWrites(line, dst string) bool {
	fields := strings.Fields(strings.NewReplacer(",", " ", "\t", " ").Replace(line))
	for i, field := range fields {
		if (field == "mov" || field == "move" || field == "mr" || field == "addi" || field == "or" || field == "ld" || field == "ldr" || field == "ldur" || field == "ld.d") && i+1 < len(fields) && fields[i+1] == dst {
			return true
		}
	}
	return false
}
