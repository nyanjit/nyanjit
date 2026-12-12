package compile

import (
	"fmt"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// Exercise reservation before running each operation, so a later exact-size
// compaction cannot hide growth of the legalization buffer.
func checkVectorCapacity(t *testing.T, source *ir.Program, options compileOptions, byteMemory bool) {
	t.Helper()
	if err := source.Validate(); err != nil {
		t.Fatal(err)
	}
	arch := targetArchitecture(options)
	bits := uint8(64)
	if arch == "386" {
		bits = 32
	}
	info := vectorInfo(options)
	l := vectorLegalizer{source: source, out: &ir.Program{}, arch: arch, bits: bits,
		byteMemory: byteMemory, info: info, values: make([]legalizedValue, len(source.Instructions)),
		boundary: make([]int, len(source.Instructions)+1)}
	l.native = legalizerNative(info, false) && source.Control == nil && len(source.Variables) == 0
	l.initializeVariables()
	if len(source.StackAreas) != 0 {
		l.prepareStack()
	}
	capacity := l.instructionCapacity()
	l.out.Instructions = make([]ir.Instruction, 0, capacity)
	storage := unsafe.SliceData(l.out.Instructions)
	check := func() {
		if cap(l.out.Instructions) != capacity || unsafe.SliceData(l.out.Instructions) != storage {
			t.Fatalf("estimate %d grew to %d instructions (capacity %d)", capacity, len(l.out.Instructions), cap(l.out.Instructions))
		}
	}
	for id, ins := range source.Instructions {
		if l.stack != nil && id == l.stack.zeroAt {
			l.zeroStack()
			check()
		}
		l.boundary[id] = len(l.out.Instructions)
		if err := l.operation(id, ins); err != nil {
			t.Fatal(err)
		}
		check()
	}
	if l.stack != nil && l.stack.zeroAt == len(source.Instructions) {
		l.zeroStack()
		check()
	}
}

func TestVectorLegalizationCapacity(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		for _, scalar := range []bool{false, true} {
			spec := TargetSpec{Architecture: arch}
			if scalar {
				spec.Vectors = VectorsOff()
			}
			options := mustTarget(t, spec).options(Func{})
			for _, bits := range []uint8{8, 16, 32, 64} {
				for _, lanes := range []uint16{2, 4, 8, 16, 32, 64} {
					typ := ir.Vec(lanes, bits)
					if typ == (ir.Type{}) {
						continue
					}
					for _, op := range []ir.Opcode{ir.OpAdd, ir.OpMul, ir.OpXor, ir.OpRotateLeft, ir.OpShiftRightArithmetic, ir.OpIntrinsic} {
						if op == ir.OpIntrinsic && bits != 64 {
							continue
						}
						p := laneMoveProgram(typ, typ, op, nil, 0)
						p.Instructions[4].B = 3
						if op == ir.OpIntrinsic {
							p.Instructions[4] = ir.Instruction{Op: op, Type: typ, Bits: 64, Args: []int{2, 3}, Imm: uint64(intrinsic.VCarrylessMul(0, 0))}
						}
						if op == ir.OpRotateLeft || op == ir.OpShiftRightArithmetic {
							p.Instructions[4].B, p.Instructions[4].Imm = 0, 3
						}
						t.Run(fmt.Sprintf("%s/scalar%v/%dx%d/op%d", arch, scalar, lanes, bits, op), func(t *testing.T) {
							checkVectorCapacity(t, p, options, false)
						})
					}
					p := laneMoveProgram(typ, typ, ir.OpVShuffle, laneIndices(int(lanes), func(i int) int { return (i*3 + 1) % int(2*lanes) }), 0)
					checkVectorCapacity(t, p, options, false)
					for _, condition := range []ir.BranchCondition{ir.BranchEqual, ir.BranchLessEqual} {
						b := builder.NewBuilder()
						address := must(b.ParamNative())
						x := must(b.VLoad(typ, address))
						y := must(b.Splat(typ, must(b.ConstBits(bits, 1))))
						y = must(b.InsertLane(y, 1, must(b.ExtractLane(x, 0))))
						mustDo(b.Return(must(b.MaskBits(must(b.VCompare(x, condition, y))))))
						sealed, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						checkVectorCapacity(t, sealed.Clone(), options, false)
					}
					if bits <= 32 && ir.Vec(lanes, 2*bits) != (ir.Type{}) {
						for _, op := range []ir.Opcode{ir.OpVExtendUnsigned, ir.OpVExtendSigned} {
							checkVectorCapacity(t, laneMoveProgram(typ, ir.Vec(lanes, 2*bits), op, nil, 0), options, false)
						}
					}
				}
			}
		}
	}
}

func TestVectorVariableLegalizationCapacity(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		b := builder.NewBuilder()
		address := must(b.ParamNative())
		x := must(b.VLoad(ir.Vec(16, 32), address))
		v := must(b.Var(x))
		mustDo(b.Set(v, must(b.Add(must(b.Get(v)), x))))
		mustDo(b.VStore(address, must(b.Get(v))))
		mustDo(b.Return(must(b.Const(0))))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		checkVectorCapacity(t, p.Clone(), mustTarget(t, TargetSpec{Architecture: arch}).options(Func{}), false)
	}
}

func TestLegalizationCapacityIncludesByteMemoryAndStack(t *testing.T) {
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		bits := uint8(64)
		if arch == "386" {
			bits = 32
		}
		options := mustTarget(t, TargetSpec{Architecture: arch}).options(Func{})
		for _, order := range []ir.ByteOrder{ir.ByteOrderNative, ir.ByteOrderBigEndian} {
			for _, byteMemory := range []bool{false, true} {
				p := &ir.Program{Result: 2, StackAreas: []ir.StackArea{{Bytes: 1032, Align: int(bits / 8)}}, Instructions: []ir.Instruction{
					{Op: ir.OpParam, Bits: bits},
					{Op: ir.OpStackAddress, Bits: bits},
					{Op: ir.OpLoad32, Bits: 32, A: 0, ByteOrder: order},
					{Op: ir.OpStore32, Bits: 32, A: 1, B: 2, ByteOrder: order},
				}}
				checkVectorCapacity(t, p, options, byteMemory)
			}
		}
	}
}
