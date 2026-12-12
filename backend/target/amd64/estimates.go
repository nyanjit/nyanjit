package amd64

import (
	"fmt"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/op"
)

func simdSpecial(i machine.Instruction) bool {
	return i.Op == machine.OpVZeroUpper || i.Op == machine.OpVZeroAll || i.Op == machine.OpIntrinsic && (i.Imm == uint64(intrinsic.RCPPS) || i.Imm == uint64(intrinsic.RSQRTPS))
}

// simdEncoding is shared by layout and both visitors. A zero profile
// denotes baseline amd64, which includes SSE2.
func simdEncoding(i machine.Instruction, p abi.ResolvedCPU, text bool) (code [4]byte, n int, line string) {
	if i.ByteOrder != op.ByteOrderNative {
		return
	}
	if i.Op != machine.OpIntrinsic {
		if !p.Has("avx") {
			return
		}
		if i.Op == machine.OpVZeroAll {
			return [4]byte{0xc5, 0xfc, 0x77}, 3, "vzeroall"
		}
		return [4]byte{0xc5, 0xf8, 0x77}, 3, "vzeroupper"
	}
	if i.Bits != 32 || !validVectorRegister(i.A) || !validVectorRegister(i.B) {
		return
	}
	a, b := backend.VectorNumber(i.A), backend.VectorNumber(i.B)
	if a >= 8 || b >= 8 {
		code[0] = 0x40 | a>>3<<2 | b>>3
		n++
	}
	opcode, name := byte(0x53), "rcpps"
	if intrinsic.ID(i.Imm) == intrinsic.RSQRTPS {
		opcode, name = 0x52, "rsqrtps"
	}
	code[n], code[n+1], code[n+2] = 0x0f, opcode, 0xc0|(a&7)<<3|b&7
	if text {
		line = fmt.Sprintf("%s xmm%d, xmm%d", name, a, b)
	}
	return code, n + 3, line
}
