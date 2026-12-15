package compile

import (
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// instructionCapacity bounds successful legalization without building a
// second program. Native operations cost one instruction per 128-bit piece;
// scalar fallbacks include unpacking and repacking. boundary is still unused
// here, so it marks inputs whose lazy extraction has already been counted.
// The lowering overwrites every mark with that source instruction's boundary.
func (l *vectorLegalizer) instructionCapacity() int {
	vectors := 0
	total, limit := 0, legalizedBudget(len(l.source.Instructions))
	add := func(n int) { total = min(limit, total+n) }
	unpack := func(id int) {
		if !l.native || l.boundary[id] != 0 {
			return
		}
		ins := &l.source.Instructions[id]
		t := ins.ValueType()
		if t.Kind == ir.VectorKind && t.Bits()%128 == 0 ||
			ins.Op == ir.OpVCompare && ins.Bits == 8 && ins.Imm == uint64(ir.BranchEqual) && t.Lanes == 16 {
			add(int(t.Lanes))
			l.boundary[id] = 1
		}
	}
	var inputs [4]int
	for i := range l.source.Instructions {
		ins := &l.source.Instructions[i]
		if ins.Op == ir.OpIntrinsic {
			primitive := primitiveMath(*ins)
			ins = &primitive
		}
		operation := ins.Op
		if _, ok := carrylessSelector(ins); ok {
			operation = carrylessOp
		} else if isIntrinsic(ins.Op) {
			// A CRC bit takes five integer operations. SHA-256 expands
			// at most four rounds plus lane extraction and packing.
			if isEstimate(ins) {
				if l.arch == "amd64" && l.native && l.engine {
					add(int(ins.Type.Lanes) / 4)
				} else {
					unpack(ins.Args[0])
					add(80 * int(ins.Type.Lanes))
				}
			} else if isSign(ins) {
				add(5)
			} else if isMath(ins) {
				rows, _ := mathPlans.get(intrinsic.ID(ins.Imm))
				add(len(rows) + len(ins.Args) + 1)
			} else if isCRC(ins) {
				add(8 + 5*int(l.source.Instructions[ins.Args[1]].ValueType().LaneBits))
			} else {
				add(160)
			}
			continue
		}
		t := ins.ValueType()
		lanes := int(t.Lanes)
		switch ins.Op {
		case ir.OpGet, ir.OpSet:
			v := l.source.Variables[ins.Variable].Type
			add(int(v.Lanes))
			continue
		case ir.OpScopeEnter, ir.OpScopeLeave:
			add(1)
			continue
		case ir.OpStackAddress:
			add(4) // address plus optional 16-byte alignment
			continue
		}
		if !ins.IsVector() {
			if narrowMemoryFallback(*ins, l.arch) || l.byteMemory && ins.NarrowMemoryBits() != 0 {
				add(3 + 7*int(ins.Bits/8))
			} else {
				add(1)
			}
			continue
		}
		vectors++
		pieces := int(t.Bits() / 128)
		native := l.native && t.Kind == ir.VectorKind && t.Bits()%128 == 0 &&
			nativeVectorOperation(l.arch, operation, t, l.info.Features) &&
			(ins.ByteOrder == ir.ByteOrderNative || ins.ByteOrder == ir.ByteOrderLittleEndian)
		if native {
			switch ins.Op {
			case ir.OpVLoad, ir.OpVStore:
				// Each nonzero offset needs a constant and an addition;
				// cross-width addresses need a cast per piece as well.
				add(pieces + 2*(pieces-1))
				if l.source.Instructions[ins.A].ValueType() != ir.Scalar(l.bits) {
					add(pieces)
				}
			case ir.OpVInsert, ir.OpVInsertZero:
				add(1)
			default:
				add(pieces)
			}
			continue
		}
		for _, id := range ins.InputsInto(inputs[:0]) {
			unpack(id)
		}
		pack := 0
		if l.native && t.Kind == ir.VectorKind && t.Bits()%128 == 0 {
			pack = lanes + pieces // zero vector followed by lane inserts
		}
		switch operation {
		case ir.OpVLoad, ir.OpVStore:
			word := int(ins.Bits / 8)
			perLane := 1
			if ins.Bits < 64 {
				perLane = 6*word - 2 // byte loads, casts, shifts and ORs
				if ins.Op == ir.OpVStore {
					perLane = 4*word - 3 // shifts and byte stores
				}
			}
			add(lanes*perLane + 2*(lanes-1))
			if l.source.Instructions[ins.A].ValueType() != ir.Scalar(l.bits) {
				add(lanes)
			}
			if ins.Op == ir.OpVLoad {
				add(pack)
			}
		case ir.OpVSplat, ir.OpVInsert, ir.OpVInsertZero, ir.OpVShuffle:
			add(pack)
		case ir.OpVExtract:
			add(1) // scalar extraction aliases a lane; native extraction emits one
		case ir.OpVMaskBits:
			add(3*int(l.source.Instructions[ins.A].ValueType().Lanes) + 2)
		case ir.OpVCompare:
			add(7 * lanes)
		case carrylessOp:
			add(2 + 571*(lanes/2) + pack)
		default:
			add(lanes + pack)
		}
	}
	if l.stack != nil {
		add(1 + 3*l.stack.words)
	}
	// Most vector rows produce one lowering report, including split operations.
	if vectors > cap(l.reports) {
		l.reports = make([]abi.VectorOperation, 0, vectors)
	}
	return total
}
