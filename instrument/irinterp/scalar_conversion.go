package irinterp

import (
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// scalarConversion recovers the ordinary IR form from a validated call.
func scalarConversion(i *ir.Instruction) (ir.Instruction, bool) {
	id := intrinsic.ID(i.Imm)
	w := i.Bits
	row := ir.Instruction{Bits: w}
	switch id {
	case intrinsic.FConvert:
		row.Op = ir.OpFConvert
	case intrinsic.FFromSigned(w):
		row.Op = ir.OpFFromSigned
	case intrinsic.FFromUnsigned(w):
		row.Op = ir.OpFFromUnsigned
	case intrinsic.FToSigned(ir.ConversionSaturate, w):
		row.Op = ir.OpFToSigned
	case intrinsic.FToUnsigned(ir.ConversionSaturate, w):
		row.Op = ir.OpFToUnsigned
	case intrinsic.FToSigned(ir.ConversionNative, w):
		row.Op = ir.OpFToSigned
		row.Imm = uint64(ir.ConversionNative)
	case intrinsic.FToUnsigned(ir.ConversionNative, w):
		row.Op = ir.OpFToUnsigned
		row.Imm = uint64(ir.ConversionNative)
	default:
		if id < intrinsic.FCompare(ir.FloatEqual) || id > intrinsic.FCompare(ir.FloatUnorderedEqual) {
			return ir.Instruction{}, false
		}
		row.Op = ir.OpFCompare
		row.Imm = uint64(id - intrinsic.FCompare(ir.FloatEqual))
		row.B = i.Args[1]
	}
	row.A = i.Args[0]
	return row, true
}
