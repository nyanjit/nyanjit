package varfuzz

import (
	"encoding/binary"
	"fmt"
	"testing"

	targetebpf "github.com/nyanjit/nyanjit/backend/target/ebpf"
)

// rbpfInsn is one raw eBPF instruction.
func rbpfInsn(op, dst, src uint8, off int16, imm int32) []byte {
	b := make([]byte, 8)
	b[0], b[1] = op, dst|src<<4
	binary.LittleEndian.PutUint16(b[2:], uint16(off))
	binary.LittleEndian.PutUint32(b[4:], uint32(imm))
	return b
}

// rbpfLoad is lddw dst, v.
func rbpfLoad(dst uint8, v uint64) []byte {
	return append(rbpfInsn(0x18, dst, 0, 0, int32(uint32(v))), rbpfInsn(0, 0, 0, 0, int32(uint32(v>>32)))...)
}

// TestEBPFRBPFInstructions runs every ALU, ALU32 and conditional jump form
// of cpu v3, with register and immediate operands over edge values, on
// rbpf and on the test interpreter, and compares them. rbpf 0.4.3 departs
// from RFC 9669 in two ways, which the test skips and NyanJIT avoids:
//   - a 64-bit jump's negative immediate is zero-extended for the equality
//     and unsigned conditions (the RFC sign-extends it), so the encoder
//     compares negative immediates as registers;
//   - a 32-bit remainder by zero leaves the destination's upper half (the
//     RFC zeroes it), which NyanJIT never sees, since it keeps 32-bit values
//     zero-extended.
//
// Any other difference fails.
func TestEBPFRBPFInstructions(t *testing.T) {
	vm := startRBPF(t)
	values := []uint64{0, 1, 2, 7, 31, 32, 63, 64, 0x7f, 0x80, 0xffff, 0x7fffffff, 0x80000000, 0xffffffff, 0x100000000,
		1<<63 - 1, 1 << 63, ^uint64(0), ^uint64(1), 0xfffffff7, 0xfffffffffffffff7, 0x123456789abcdef0}
	imms := []int32{0, 1, 2, 7, 31, 32, 63, -1, -2, -9, 0x7fffffff, -0x80000000, 0x8000, -0x8000}
	alu := map[uint8]string{0x00: "add", 0x10: "sub", 0x20: "mul", 0x30: "div", 0x40: "or", 0x50: "and", 0x60: "lsh", 0x70: "rsh",
		0x90: "mod", 0xa0: "xor", 0xb0: "mov", 0xc0: "arsh"}
	jmp := map[uint8]string{0x10: "jeq", 0x20: "jgt", 0x30: "jge", 0x40: "jset", 0x50: "jne", 0x60: "jsgt", 0x70: "jsge",
		0xa0: "jlt", 0xb0: "jle", 0xc0: "jslt", 0xd0: "jsle"}
	failures := 0
	check := func(name string, code []byte) {
		t.Helper()
		p := &targetebpf.Program{Code: code, Functions: []targetebpf.Function{{Name: "f", Start: 0, StackBytes: 0}}}
		got, _, err := vm.run(p, make([]byte, 8))
		want, werr := runVM(code, 0, [5]uint64{vmRegionBase}, make([]byte, 8), 1000)
		if (err == nil) != (werr == nil) || err == nil && got != want {
			failures++
			if failures <= 400 {
				t.Errorf("%s: rbpf %#x (%v), interpreter %#x (%v)", name, got, err, want, werr)
			}
		}
	}
	for _, class := range []uint8{0x07, 0x04} { // ALU64, ALU
		for code, name := range alu {
			for _, a := range values {
				for _, b := range values {
					if class == 0x04 && code == 0x90 && uint32(b) == 0 && a>>32 != 0 {
						continue // rbpf's 32-bit remainder by zero
					}
					prog := append(append(rbpfLoad(2, a), rbpfLoad(3, b)...), rbpfInsn(class|code|0x08, 2, 3, 0, 0)...)
					prog = append(append(prog, rbpfInsn(0xbf, 0, 2, 0, 0)...), rbpfInsn(0x95, 0, 0, 0, 0)...)
					check(fmt.Sprintf("class %#x %s %#x, %#x", class, name, a, b), prog)
				}
				for _, imm := range imms {
					if class == 0x04 && code == 0x90 && imm == 0 && a>>32 != 0 {
						continue // rbpf's 32-bit remainder by zero
					}
					prog := append(rbpfLoad(2, a), rbpfInsn(class|code, 2, 0, 0, imm)...)
					prog = append(append(prog, rbpfInsn(0xbf, 0, 2, 0, 0)...), rbpfInsn(0x95, 0, 0, 0, 0)...)
					check(fmt.Sprintf("class %#x %s %#x, imm %d", class, name, a, imm), prog)
				}
			}
		}
		// neg
		for _, a := range values {
			prog := append(rbpfLoad(2, a), rbpfInsn(class|0x80, 2, 0, 0, 0)...)
			prog = append(append(prog, rbpfInsn(0xbf, 0, 2, 0, 0)...), rbpfInsn(0x95, 0, 0, 0, 0)...)
			check(fmt.Sprintf("class %#x neg %#x", class, a), prog)
		}
	}
	// byte swaps to big- and little-endian
	for _, src := range []uint8{0, 1} {
		for _, imm := range []int32{16, 32, 64} {
			for _, a := range values {
				prog := append(rbpfLoad(2, a), rbpfInsn(0xd4|src<<3, 2, 0, 0, imm)...)
				prog = append(append(prog, rbpfInsn(0xbf, 0, 2, 0, 0)...), rbpfInsn(0x95, 0, 0, 0, 0)...)
				check(fmt.Sprintf("end %d to %d %#x", src, imm, a), prog)
			}
		}
	}
	for _, class := range []uint8{0x05, 0x06} { // JMP, JMP32
		for code, name := range jmp {
			body := func(a uint64, jump []byte) []byte {
				prog := append(append(rbpfLoad(2, a), rbpfInsn(0xb7, 0, 0, 0, 0)...), jump...)
				prog = append(append(prog, rbpfInsn(0x05, 0, 0, 1, 0)...), rbpfInsn(0xb7, 0, 0, 0, 1)...)
				return append(prog, rbpfInsn(0x95, 0, 0, 0, 0)...)
			}
			for _, a := range values {
				for _, b := range values {
					check(fmt.Sprintf("class %#x %s %#x, %#x", class, name, a, b), append(rbpfLoad(3, b), body(a, rbpfInsn(class|code|0x08, 2, 3, 1, 0))...))
				}
				for _, imm := range imms {
					if class == 0x05 && imm < 0 && code != 0x40 && code != 0x60 && code != 0x70 && code != 0xc0 && code != 0xd0 {
						continue // rbpf zero-extends the immediate
					}
					check(fmt.Sprintf("class %#x %s %#x, imm %d", class, name, a, imm), body(a, rbpfInsn(class|code, 2, 0, 1, imm)))
				}
			}
		}
	}
	if failures > 0 {
		t.Logf("%d differences", failures)
	}
}
