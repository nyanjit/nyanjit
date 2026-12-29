package ebpf

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

// The cpu v4 and atomic forms, run in the interpreter against Go.

// pcOf is the PC of seq[k] as assemble places it.
func pcOf(seq []machine.Instruction, k int) int {
	pc := 0
	for _, ins := range seq[:k] {
		pc += PhysicalSize(ins, abi.StackPlatform, 0)
	}
	return pc
}

func signExtend(v uint64, w uint8) uint64 {
	if w == 64 {
		return v
	}
	return uint64(int64(v<<(64-w)) >> (64 - w))
}

func TestEncoderSignedDivide(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	vals := append(operands(r, 40), 1<<31, 0xffffffff80000000)
	for _, w := range []uint8{32, 64} {
		for _, arith := range []op.Opcode{op.OpDivSigned, op.OpRemSigned} {
			for _, semantics := range []op.DivisionSemantics{op.DivisionZero, op.DivisionAllOnes, op.DivisionUnchecked} {
				for _, regs := range aliasings {
					for _, a := range vals {
						for _, b := range vals[:24] {
							a, b := a&mask(w), b&mask(w)
							if regs[1] == regs[2] {
								a = b // the second constant overwrites the first
							}
							if semantics == op.DivisionUnchecked && b == 0 {
								continue
							}
							sa, sb := int64(signExtend(a, w)), int64(signExtend(b, w))
							var want int64
							switch {
							case b == 0 && arith == op.OpRemSigned:
								want = sa
							case b == 0 && semantics == op.DivisionAllOnes:
								want = -1
							case b == 0:
								want = 0
							case arith == op.OpDivSigned:
								want = sa / sb
							default:
								want = sa % sb
							}
							seq := []machine.Instruction{constant(regs[1], a), constant(regs[2], b),
								{Op: machine.OpDivide, Arithmetic: arith, Bits: w, A: regs[0], B: regs[1], C: regs[2], Imm: uint64(semantics)}, toR0(regs[0])}
							if got, want := runSeq(t, seq, nil), uint64(want)&mask(w); got != want {
								t.Fatalf("%v/%d %v regs %v: %#x, %#x: got %#x, want %#x", arith, w, semantics, regs, a, b, got, want)
							}
						}
					}
				}
			}
		}
	}
}

func TestEncoderLongBranches(t *testing.T) {
	vals := []uint64{0, 1, 5, 6, 1 << 63, ^uint64(0), 0x7fffffff}
	for c := op.BranchEqual; c <= op.BranchAbove; c++ {
		for _, a := range vals {
			for _, b := range vals {
				// r0 = 1; if !(a c b) r0 = 2: a long branch over the move, and
				// a long jump to the return.
				seq := []machine.Instruction{
					constant(1, a), constant(2, b), constant(r0, 1),
					{Op: machine.OpCompareRegister, A: 1, B: 2},
					{Op: machine.OpJumpIf, Condition: c, Long: true},
					constant(r0, 2),
					{Op: machine.OpJump, Long: true},
				}
				seq[4].Imm = uint64(pcOf(seq, len(seq)))
				seq[6].Imm = seq[4].Imm
				if got, want := runSeq(t, seq, nil), map[bool]uint64{true: 1, false: 2}[holds(c, 64, a, b)]; got != want {
					t.Fatalf("%v %#x %#x: got %d, want %d\n%s", c, a, b, got, want, listing(assemble(t, seq)))
				}
			}
		}
	}
	for _, nz := range []bool{false, true} {
		for _, v := range []uint64{0, 1, 1 << 40} {
			cond := op.BranchEqual
			if nz {
				cond = op.BranchNotEqual
			}
			seq := []machine.Instruction{constant(1, v), constant(r0, 1),
				{Op: machine.OpBranchZero, A: 1, Bits: 64, Condition: cond, Long: true},
				constant(r0, 2)}
			seq[2].Imm = uint64(pcOf(seq, len(seq)))
			if got, want := runSeq(t, seq, nil), map[bool]uint64{true: 1, false: 2}[(v != 0) == nz]; got != want {
				t.Fatalf("branch zero nz=%v %#x: got %d, want %d", nz, v, got, want)
			}
		}
	}
	// A gotol beyond 16 bits of slots, both ways.
	a := NewByteAssembler(abi.StackPlatform, 0)
	far := 40000
	a.JumpForm(8*(far+2), true) // over the pad to the exit
	a.SetPC(8)
	// The back target: r0 = 7, exit.
	a.Constant(r0, 7)
	a.Ret()
	for range far - 1 {
		a.Move(1, 2)
	}
	a.SetPC(8 * (far + 2))
	a.JumpForm(8, true)
	if a.Err() != nil {
		t.Fatal(a.Err())
	}
	if got, err := runVM(a.Bytes(), 0, [5]uint64{}, nil, 1<<16); err != nil || got != 7 {
		t.Fatalf("far gotol: got %d (%v), want 7", got, err)
	}
}

func TestEncoderSignExtendingLoads(t *testing.T) {
	memory := make([]byte, 64)
	for i := range memory {
		memory[i] = byte(0x71 + 37*i)
	}
	for _, w := range []uint8{8, 16, 32} {
		for _, off := range []uint64{0, 3, 9, 40000} {
			if off == 40000 {
				// Through r9: r1 is moved below the region first.
				seq := []machine.Instruction{{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: 1, B: 1, Imm: uint64(-int64(off) + 4)},
					{Op: machine.OpLoadOffset, Bits: w, Arithmetic: op.OpSignExtend, A: 2, B: 1, Disp: off}, toR0(2)}
				want := signExtend(binary.LittleEndian.Uint64(append(memory[4:], make([]byte, 8)...))&mask(w), w)
				if got := runSeq(t, seq, memory); got != want {
					t.Fatalf("%d bits far: got %#x, want %#x", w, got, want)
				}
				continue
			}
			seq := []machine.Instruction{{Op: machine.OpLoadOffset, Bits: w, Arithmetic: op.OpSignExtend, A: 2, B: 1, Disp: off}, toR0(2)}
			want := signExtend(binary.LittleEndian.Uint64(append(memory[off:], make([]byte, 8)...))&mask(w), w)
			if got := runSeq(t, seq, memory); got != want {
				t.Fatalf("%d bits at %d: got %#x, want %#x", w, off, got, want)
			}
			// Indexed: r1 + r3*1 + off.
			seq = []machine.Instruction{constant(3, 0), {Op: machine.OpLoadAddress, Bits: w, Arithmetic: op.OpSignExtend, A: 2, B: 1, C: 3, Imm: 1, Disp: off}, toR0(2)}
			if got := runSeq(t, seq, memory); got != want {
				t.Fatalf("%d bits indexed at %d: got %#x, want %#x", w, off, got, want)
			}
		}
	}
}

// TestEncoderAtomics runs every atomic operation at every width, with the
// address in an ordinary register and in r9, against Go, checking the old
// value and the memory around the field.
func TestEncoderAtomics(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	vals := operands(r, 30)
	arithmetic := []op.Opcode{op.OpAtomicLoad, op.OpAtomicStore, op.OpAtomicAdd, op.OpAtomicAnd, op.OpAtomicOr,
		op.OpAtomicXor, op.OpAtomicSwap, op.OpAtomicCompareSwap}
	for _, w := range []uint8{8, 16, 32, 64} {
		n := int(w / 8)
		for _, o := range arithmetic {
			for _, at := range []int{0, n, 2 * n, 3 * n, 8} {
				for _, base := range []backend.Register{2, scratch} {
					for k, x := range vals {
						y := vals[(k*7+3)%len(vals)]
						initial := make([]byte, 40)
						for i := range initial {
							initial[i] = byte(r.Uint32())
						}
						old := binary.LittleEndian.Uint64(append(initial[at:], make([]byte, 8)...)) & mask(w)
						x, y := x&mask(w), y&mask(w)
						if o == op.OpAtomicCompareSwap && k%2 == 0 {
							x = old // the swap succeeds
						}
						var next uint64
						result := old
						switch o {
						case op.OpAtomicLoad:
							next = old
						case op.OpAtomicStore:
							next, result = x, 0
						case op.OpAtomicAdd:
							next = old + x
						case op.OpAtomicAnd:
							next = old & x
						case op.OpAtomicOr:
							next = old | x
						case op.OpAtomicXor:
							next = old ^ x
						case op.OpAtomicSwap:
							next = x
						case op.OpAtomicCompareSwap:
							next = old
							if old == x {
								next = y
							}
						}
						want := bytes.Clone(initial)
						for i := range n {
							want[at+i] = byte(next >> (8 * i))
						}
						// r1 is the region; the address is r1 + 4 in base, Disp at-4.
						ins := machine.Instruction{Op: machine.OpAtomic, Arithmetic: o, Bits: w, A: 3, B: base, C: 6, D: 7, Disp: uint64(int64(at - 4))}
						if o == op.OpAtomicStore {
							ins.A = 0
						}
						seq := []machine.Instruction{
							{Op: machine.OpBinaryImmediate, Arithmetic: op.OpAdd, Bits: 64, A: base, B: 1, Imm: 4},
							constant(6, x), constant(7, y), constant(3, 0x5a5a), ins,
						}
						if o != op.OpAtomicStore {
							seq = append(seq, toR0(3))
						} else {
							seq = append(seq, constant(r0, 0))
						}
						memory := bytes.Clone(initial)
						name := fmt.Sprintf("%v/%d at %d base r%d %#x %#x", o, w, at, base, x, y)
						// The forms: an atomic on the field at 32 and 64
						// bits, a cmpxchg on its word or two fences below.
						atomics, fences := 0, 0
						code := assemble(t, seq)
						for pc := 0; pc+8 <= len(code); pc += 8 {
							if code[pc] == 0x18 {
								pc += 8
							} else if code[pc]&0xe7 == classSTX|modeATOMIC {
								atomics++
								if code[pc+1]&0xf == 10 {
									fences++
								}
							}
						}
						forms := 1
						if w < 32 && (o == op.OpAtomicLoad || o == op.OpAtomicStore) {
							forms = 2
						}
						if atomics-fences != forms%2 || fences != forms-forms%2 {
							t.Fatalf("%s: %d atomics of which %d fences\n%s", name, atomics, fences, listing(code))
						}
						if got := runSeq(t, seq, memory); got != result {
							t.Fatalf("%s: got %#x, want %#x\n%s", name, got, result, listing(assemble(t, seq)))
						}
						if !bytes.Equal(memory, want) {
							t.Fatalf("%s: memory %x, want %x\n%s", name, memory, want, listing(assemble(t, seq)))
						}
					}
				}
			}
		}
	}
}
