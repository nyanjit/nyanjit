package compile_test

import (
	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

func testNewReturn(value uint64) (*execution.Code, error) {
	return nyanjit.Compile(&ir.Program{Instructions: []ir.Instruction{{Op: ir.OpConst, Imm: value}}, Result: 0}, compile.TargetSpec{}, compile.Func{ABI: abi.C})
}

func testNewAdd() (*execution.Code, error) {
	return nyanjit.Compile(&ir.Program{Instructions: []ir.Instruction{
		{Op: ir.OpParam, Bits: 64}, {Op: ir.OpParam, Bits: 64},
		{Op: ir.OpAdd, Bits: 64, A: 0, B: 1},
	}, Result: 2}, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 240}})
}
