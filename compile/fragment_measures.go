package compile

import "github.com/moriyoshi/nyanjit/backend/machine"

// fragmentMeasure keeps the size and flag mask already recorded by a
// fragment's stream, one word per instruction in control scratch only.
// Unusually large sizes fall back to ordinary Append without truncation.
type fragmentMeasure uint

const unmeasuredFragment = ^fragmentMeasure(0)

func measureFragment(size int, modified machine.FlagMask) fragmentMeasure {
	if size < 0 || uint(size) >= uint(unmeasuredFragment>>4) || modified & ^(machine.FlagSign|machine.FlagZero|machine.FlagCarry|machine.FlagOther) != 0 {
		return unmeasuredFragment
	}
	return fragmentMeasure(size)<<4 | fragmentMeasure(modified)
}

func (p *physicalProgram) fragmentMeasure(n int) fragmentMeasure {
	if p.fragmentStream == nil {
		return unmeasuredFragment
	}
	modified := p.fragmentStream.ModifiedFlagsAt(n)
	return measureFragment(p.fragmentStream.SizeAt(n), modified)
}

func (e *physicalEmitter) appendMeasured(ins physicalInsn, measure fragmentMeasure) {
	if measure == unmeasuredFragment || e.hardenComparisons && ins.Op == pCompareImmediate {
		e.append(ins)
		return
	}
	long, far := ins.Long, ins.Far
	e.branchForm(&ins)
	if ins.Long != long || ins.Far != far {
		e.machineStream().Append(ins)
		return
	}
	e.machineStream().AppendMeasured(ins, int(measure>>4), machine.FlagMask(measure&15))
}
