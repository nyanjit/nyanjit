package arm64

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/op"
)

func TestRegisterViews(t *testing.T) {
	for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
		for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
			p := NewPolicy(flavor, stack)
			if p.RegisterName(31) != "SP/XZR" || p.Registers().Contains(31) || p.PhysicalRegisters().Contains(31) {
				t.Fatal("register 31 must be descriptive and outside register sets")
			}
		}
	}

	for n := uint32(0); n < 32; n++ {
		scalar := registerViews[sd][1][n]
		vector := registerViews[vq][0][n]
		if scalar.file != vector.file || scalar.index != vector.index {
			t.Fatalf("S%d and V%d do not alias", n, n)
		}
		if scalar.name == vector.name {
			t.Fatal("aliased views lost their distinct names")
		}
	}
	if validRegister(xn, 31) || !validRegister(xnOrSP, 31) || !validRegister(xnOrZR, 31) {
		t.Fatal("register 31 overlay validation")
	}
	if registerViews[xnOrSP][2][31].file == registerViews[xnOrZR][2][31].file {
		t.Fatal("SP aliases ZR")
	}
	for _, tc := range []struct {
		name, want string
		emit       func(*TextAssembler)
	}{
		{"load", "ldr XZR, [SP]", func(e *TextAssembler) { e.Load64(31, 31) }},
		{"store", "strb WZR, [SP]", func(e *TextAssembler) { e.Store8(31, 31) }},
		{"register add", "adds XZR, XZR, XZR", func(e *TextAssembler) { e.Binary(op.OpAdd, 64, 31, 31, 31) }},
		{"immediate add", "adds XZR, SP, #1", func(e *TextAssembler) { e.BinaryImmediate(op.OpAdd, 64, 31, 31, 1) }},
		{"logical immediate", "orr W1, WZR, #0xff", func(e *TextAssembler) { e.BinaryImmediate(op.OpOr, 32, 1, 31, 255) }},
		{"compare", "cmp SP, #1", func(e *TextAssembler) { e.CompareImmediate(31, 1) }},
		{"decrement", "subs XZR, SP, #1", func(e *TextAssembler) { e.Decrement(31, 31) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := NewTextAssembler(abi.StackPlatform, 0)
			tc.emit(e)
			if e.Err() != nil || !strings.Contains(e.Text(), tc.want) {
				t.Fatalf("%q, %v; want %q", e.Text(), e.Err(), tc.want)
			}
		})
	}
	e := NewByteAssembler(abi.StackPlatform, 0)
	e.BinaryImmediateNoFlags(op.OpAdd, 64, 31, 1, 1)
	if e.Err() == nil || !strings.Contains(e.Err().Error(), "overlaid register") || !strings.Contains(e.Err().Error(), "xn") {
		t.Fatalf("%v", e.Err())
	}
}

// The same used operand must not name SP and ZR in different words of a plan.
func TestRegisterOverlayExpansions(t *testing.T) {
	rejected := []machine.Instruction{
		{Op: machine.OpSelect, A: 0, B: 31, C: 2, D: 3},
		{Op: machine.OpDec, A: 31, B: 1, PreserveFlags: true},
	}
	for _, w := range []uint8{8, 16} {
		for _, operation := range []op.Opcode{op.OpLeadingZeros, op.OpTrailingZeros} {
			rejected = append(rejected, machine.Instruction{Op: machine.OpCountZeros, A: 31, B: 1, Bits: w, Arithmetic: operation})
		}
	}
	for _, w := range []uint8{8, 16, 32, 64} {
		for _, operation := range []op.Opcode{op.OpShiftLeft, op.OpShiftRight, op.OpShiftRightArithmetic} {
			rejected = append(rejected, machine.Instruction{Op: machine.OpShiftBy, A: 0, B: 1, C: 31, Bits: w, Arithmetic: operation})
		}
		for _, operation := range []op.Opcode{op.OpDiv, op.OpDivSigned} {
			rejected = append(rejected, machine.Instruction{Op: machine.OpDivide, A: 0, B: 1, C: 31, Bits: w, Arithmetic: operation, Imm: uint64(op.DivisionAllOnes)})
		}
	}
	for n, i := range rejected {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			for _, stack := range []abi.StackPractice{abi.StackNoUse, abi.StackPlatform} {
				b := NewByteAssembler(stack, 0)
				x := NewTextAssembler(stack, 0)
				for _, err := range []error{machine.Visit(i, b), machine.Visit(i, x)} {
					if !errors.Is(err, machine.ErrInvalidInstruction) || !strings.Contains(err.Error(), "overlaid register") || !strings.Contains(err.Error(), "xn") {
						t.Fatalf("%+v: %v", i, err)
					}
				}
				if b.Bytes() != nil || PhysicalSize(i, stack, 0) != 0 {
					t.Fatalf("rejected form has bytes/size: %+v", i)
				}
				// Its ordinary-register neighbor is still accepted, with matching size.
				if i.A == 31 {
					i.A = 30
				}
				if i.B == 31 {
					i.B = 30
				}
				if i.C == 31 {
					i.C = 30
				}
				b = NewByteAssembler(stack, 0)
				x = NewTextAssembler(stack, 0)
				if err := machine.Visit(i, b); err != nil {
					t.Fatal(err)
				}
				if err := machine.Visit(i, x); err != nil {
					t.Fatal(err)
				}
				if len(b.Bytes()) != PhysicalSize(i, stack, 0) || x.AssembledSize() != len(b.Bytes()) {
					t.Fatalf("neighbor size mismatch: %+v", i)
				}
				// Restore the rejected input for the next stack policy.
				i = rejected[n]
			}
		})
	}
	// Register 31 remains usable in fields that consistently name SP or ZR.
	for _, i := range []machine.Instruction{
		{Op: machine.OpCountZeros, A: 31, B: 31, Bits: 32, Arithmetic: op.OpLeadingZeros},
		{Op: machine.OpCountZeros, A: 31, B: 31, Bits: 64, Arithmetic: op.OpTrailingZeros},
		{Op: machine.OpCountZeros, A: 0, B: 31, Bits: 8, Arithmetic: op.OpLeadingZeros},
		{Op: machine.OpShiftBy, A: 31, B: 31, C: 31, Bits: 32, Arithmetic: op.OpRotateLeft},
		{Op: machine.OpShiftBy, A: 31, B: 31, C: 31, Bits: 64, Arithmetic: op.OpRotateRight},
		{Op: machine.OpDivide, A: 31, B: 31, C: 31, Bits: 64, Arithmetic: op.OpDiv},
		{Op: machine.OpDivide, A: 31, B: 31, C: 31, Bits: 64, Arithmetic: op.OpRem, Imm: uint64(op.DivisionAllOnes)},
		{Op: machine.OpDec, A: 31, B: 31},
		{Op: machine.OpDec, A: 0, B: 31, PreserveFlags: true},
	} {
		b := NewByteAssembler(abi.StackPlatform, 0)
		x := NewTextAssembler(abi.StackPlatform, 0)
		if err := machine.Visit(i, b); err != nil {
			t.Fatalf("%+v: %v", i, err)
		}
		if err := machine.Visit(i, x); err != nil {
			t.Fatal(err)
		}
		if len(b.Bytes()) != PhysicalSize(i, abi.StackPlatform, 0) || x.AssembledSize() != len(b.Bytes()) {
			t.Fatalf("valid overlay size: %+v", i)
		}
	}
}

func TestLogicalImmediateOverlaidDestination(t *testing.T) {
	for _, operation := range []op.Opcode{op.OpAnd, op.OpOr, op.OpXor} {
		for _, preserve := range []bool{false, true} {
			for _, width := range []uint8{8, 16, 32, 64} {
				i := machine.Instruction{Op: machine.OpBinaryImmediate, Arithmetic: operation, A: 31, B: 1, Imm: 0xff, Bits: width, PreserveFlags: preserve}
				rejected := operation != op.OpAnd || preserve
				b := NewByteAssembler(abi.StackPlatform, 0)
				x := NewTextAssembler(abi.StackPlatform, 0)
				for _, err := range []error{machine.Visit(i, b), machine.Visit(i, x)} {
					if rejected {
						if !errors.Is(err, machine.ErrInvalidInstruction) || !strings.Contains(err.Error(), "overlaid register") || !strings.Contains(err.Error(), "xn") {
							t.Fatalf("%+v: %v", i, err)
						}
					} else if err != nil {
						t.Fatalf("ANDS XZR rejected: %v", err)
					}
				}
				if rejected {
					if b.Bytes() != nil || PhysicalSize(i, abi.StackPlatform, 0) != 0 {
						t.Fatalf("invalid size/bytes: %+v", i)
					}
				} else if len(b.Bytes()) != PhysicalSize(i, abi.StackPlatform, 0) {
					t.Fatal("ANDS size")
				}
				i.A = 30
				b = NewByteAssembler(abi.StackPlatform, 0)
				if err := machine.Visit(i, b); err != nil || len(b.Bytes()) != PhysicalSize(i, abi.StackPlatform, 0) {
					t.Fatalf("valid neighbor: %+v %v", i, err)
				}
			}
		}
	}
}
