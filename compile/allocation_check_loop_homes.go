//go:build nyanjit_alloc_check

package compile

import "github.com/moriyoshi/nyanjit/backend/machine"

func (c *allocationChecker) seedLoopConstants(homes *loopConstantHomes) {
	if homes != nil {
		for _, home := range homes.homes {
			c.regs[home.reg] = c.constant(home.key.imm)
		}
	}
}

func (c *allocationChecker) checkLoopConstants(homes *loopConstantHomes) error {
	if homes != nil {
		for _, home := range homes.homes {
			want := c.constant(home.key.imm)
			if c.regs[home.reg] != want || c.loopRestores&(uint64(1)<<(uint(home.reg)%64)) != 0 {
				return c.fail(c.target.RegisterName(home.reg), "loop constant home", want, c.regs[home.reg])
			}
		}
	}
	return nil
}

func (c *allocationChecker) checkLoopHomeWrite(ins machine.Instruction, reg physReg) {
	if !c.loopHomes.reserves(reg) || allocationCallOp(ins) || c.err != nil {
		return
	}
	bit := uint64(1) << (uint(reg) % 64)
	for _, home := range c.loopHomes.homes {
		if home.reg != reg {
			continue
		}
		want := c.constant(home.key.imm)
		if c.loopRestores&bit != 0 && c.regs[reg] == want && (ins.Op == machine.OpConst || ins.Op == machine.OpLiteralLoad || ins.Op == machine.OpVector) {
			c.loopRestores &^= bit
			return
		}
		c.err = c.fail(c.target.RegisterName(reg), "write to reserved loop constant home", want, c.regs[reg])
		return
	}
}

// Check the instructions actually emitted by one edge, including label
// transfers. The destination contract is independent of the decision to emit
// the entry writes. Internal edges start with the source block's contract.
func checkLoopConstantEdge(t machineTarget, e *physicalEmitter, from, to *loopConstantHomes, start int) error {
	if to == nil {
		return nil
	}
	c := allocationChecker{target: t, emitter: e, cursor: start, constants: map[uint64]uint64{}, symbols: map[string]uint64{}, slots: map[int]uint64{}, incoming: map[int]uint64{}}
	c.seedLoopConstants(from)
	if err := c.advance(); err != nil {
		return err
	}
	return c.checkLoopConstants(to)
}
