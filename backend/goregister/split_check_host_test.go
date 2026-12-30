//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister_test

import (
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/amd64"
	"github.com/nyanjit/nyanjit/backend/target/arm64"
	"github.com/nyanjit/nyanjit/backend/target/i386"
	"github.com/nyanjit/nyanjit/backend/target/loong64"
	"github.com/nyanjit/nyanjit/backend/target/ppc64"
	"github.com/nyanjit/nyanjit/backend/target/riscv64"
)

// TestSplitCheckCovers decodes every target's stack check, as its encoder
// writes it, and finds the frame it covers; other code is no check.
func TestSplitCheckCovers(t *testing.T) {
	type assembler interface {
		machine.Assembler
		Bytes() []byte
		Err() error
	}
	profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
	if err != nil {
		t.Fatal(err)
	}
	emitter, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, abi.PPC64Power8)
	if err != nil {
		t.Fatal(err)
	}
	visit := func(newAssembler func() assembler) func(machine.Instruction) []byte {
		return func(ins machine.Instruction) []byte {
			a := newAssembler()
			a.SetPC(0)
			if machine.Visit(ins, a) != nil || a.Err() != nil {
				return nil
			}
			return a.Bytes()
		}
	}
	stack := abi.StackPlatform
	for arch, encode := range map[string]func(machine.Instruction) []byte{
		"amd64":   visit(func() assembler { return amd64.NewByteAssembler(stack, 0) }),
		"386":     visit(func() assembler { return i386.NewByteAssembler(stack) }),
		"arm64":   visit(func() assembler { return arm64.NewByteAssembler(stack, 0) }),
		"riscv64": visit(func() assembler { return riscv64.NewByteAssembler(stack, 0) }),
		"loong64": visit(func() assembler { return loong64.NewByteAssembler(stack, 0) }),
		"ppc64le": func(ins machine.Instruction) []byte {
			sequence, err := emitter.Expand(ins, 0)
			if err != nil {
				return nil
			}
			a := ppc64.NewByteAssembler()
			for _, native := range sequence {
				if a.Visit(native) != nil {
					return nil
				}
			}
			return a.Bytes()
		},
	} {
		for _, frame := range []int{0, 16, 128, 144, 1024, 2176, 2192, 4096, 4112, 1 << 16, 1<<20 - 16} {
			code := encode(machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: 0x100})
			if code == nil {
				t.Fatalf("%s: frame %d does not encode", arch, frame)
			}
			code = append(code, make([]byte, 0x100)...)
			want := max(frame, 128)
			if covers, ok := goregister.SplitCheckCovers(arch, code); !ok || covers != want {
				t.Errorf("%s: frame %d decodes as %d, %t", arch, frame, covers, ok)
			}
		}
		// Forged checks (security review R2, I6): a branch that does not
		// reach past the check into the code, and x86 large forms whose
		// compare or second branch is missing.
		for _, frame := range []int{100, 1024, 1 << 16} {
			length := len(encode(machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: 0x100}))
			for _, disp := range []int{0, 4, length, 0x200} {
				code := encode(machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: uint64(disp)})
				if code == nil {
					continue
				}
				code = append(code, make([]byte, 0x100-len(code))...)
				if covers, ok := goregister.SplitCheckCovers(arch, code); ok {
					t.Errorf("%s: frame %d branching to %#x decodes as a check of %d", arch, frame, disp, covers)
				}
			}
			if arch != "amd64" && arch != "386" || frame <= 4096 {
				continue
			}
			valid := append(encode(machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: 0x100}), make([]byte, 0x100)...)
			for _, back := range []int{10, 6, 2} { // in the compare, in the JBE's opcode
				forged := append([]byte(nil), valid...)
				forged[length-back] ^= 0x40
				if covers, ok := goregister.SplitCheckCovers(arch, forged); ok {
					t.Errorf("%s: a large check with byte %d changed decodes as %d", arch, length-back, covers)
				}
			}
		}
		more := encode(machine.Instruction{Op: machine.OpMoreStack, A: 12})
		if arch == "amd64" || arch == "386" {
			more = encode(machine.Instruction{Op: machine.OpMoreStack, A: 0})
		}
		for _, code := range [][]byte{nil, make([]byte, 64), append(more, make([]byte, 60)...)} {
			if covers, ok := goregister.SplitCheckCovers(arch, code); ok {
				t.Errorf("%s: %x decodes as a check of %d", arch, code[:min(len(code), 8)], covers)
			}
		}
	}
}

// TestRegisterChecksSplittable: a Splittable frame must begin with a stack
// check that covers it (security review R2, L2): raw bytes that only claim
// it are rejected.
func TestRegisterChecksSplittable(t *testing.T) {
	if !goregister.Supported() || !goregister.SplitPrologues {
		t.Skip("no split prologues in this build")
	}
	check := hostCheck(t)
	frame := func(code []byte, frameBytes int) []goregister.Frame {
		return []goregister.Frame{{CodeBytes: len(code), FrameBytes: frameBytes, SP: []goregister.SPPoint{{PC: 0, Delta: 0}}, PointerFree: true, Splittable: true}}
	}
	for _, size := range []int{1024, 4096, 1 << 16} {
		code := append(check(size), make([]byte, 256)...)
		if err := goregister.ValidFrames(code, frame(code, size)); err != nil {
			t.Errorf("frame %d with its check: %v", size, err)
		}
		if err := goregister.ValidFrames(code, frame(code, size+16)); err == nil {
			t.Errorf("frame %d above its check's %d accepted", size+16, size)
		}
		raw := make([]byte, len(code))
		if err := goregister.ValidFrames(raw, frame(raw, size)); err == nil {
			t.Errorf("frame %d without a check accepted", size)
		}
	}
}

// hostCheck returns an encoder of the host's stack check for a frame.
func hostCheck(t *testing.T) func(int) []byte {
	t.Helper()
	ins := func(frame int) machine.Instruction {
		return machine.Instruction{Op: machine.OpStackCheck, Imm: uint64(frame), Disp: 0x100}
	}
	type assembler interface {
		machine.Assembler
		Bytes() []byte
		Err() error
	}
	stack := abi.StackPlatform
	var newAssembler func() assembler
	switch runtime.GOARCH {
	case "amd64":
		newAssembler = func() assembler { return amd64.NewByteAssembler(stack, 0) }
	case "386":
		newAssembler = func() assembler { return i386.NewByteAssembler(stack) }
	case "arm64":
		newAssembler = func() assembler { return arm64.NewByteAssembler(stack, 0) }
	case "riscv64":
		newAssembler = func() assembler { return riscv64.NewByteAssembler(stack, 0) }
	case "loong64":
		newAssembler = func() assembler { return loong64.NewByteAssembler(stack, 0) }
	case "ppc64le":
		profile, err := abi.NewPPC64Profile("ppc64le", abi.C)
		if err != nil {
			t.Fatal(err)
		}
		emitter, err := ppc64.NewEmitterForCPU(profile, stack, false, abi.PPC64Power8)
		if err != nil {
			t.Fatal(err)
		}
		return func(frame int) []byte {
			sequence, err := emitter.Expand(ins(frame), 0)
			if err != nil {
				t.Fatal(err)
			}
			a := ppc64.NewByteAssembler()
			for _, native := range sequence {
				if err := a.Visit(native); err != nil {
					t.Fatal(err)
				}
			}
			return a.Bytes()
		}
	}
	return func(frame int) []byte {
		a := newAssembler()
		if err := machine.Visit(ins(frame), a); err != nil || a.Err() != nil {
			t.Fatalf("frame %d: %v %v", frame, err, a.Err())
		}
		return a.Bytes()
	}
}
