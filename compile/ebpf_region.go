package compile

import (
	"reflect"
	"strings"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/ir"
)

// TargetSpec.RegionBits confines an eBPF function's accesses to a region of
// 1<<bits bytes whose base is a hidden first argument in R1
// (.agents/docs/ebpf-target-design.md, section 3, "Memory addresses"). An
// access at address a, the IR offset already folded into it, goes to
// base + (a & mask); a call passes the base on in R1, except to a softfloat
// function, a pure leaf that knows nothing of the region; the parameters
// are in R2-R5, at most four. Symbols are region offsets and are masked
// like any address.
//
// Stack areas are outside the region. An access whose address is a stack
// area's (OpStackAddress) or that plus a constant folds onto R10 and stays
// unmasked; any other use of a stack area's address, which masking would
// send into the region, is refused (checkEBPFRegion), as is an atomic on
// one, an area aligned above its 8-byte slots and a big-endian access.
//
// The tiers build this differently:
//   - the baseline engine keeps the base in R7, which the VM preserves
//     across calls, and masks in R9 as it encodes each access
//     (ebpfBaselineArch);
//   - the SSA pipeline rewrites the source first (ebpfRegionSource): the
//     base becomes the first OpParam, each access's address the masked sum
//     and each call's first argument the base, so the rest of the pipeline
//     lowers an ordinary eBPF function and allocates the base like any
//     value live across calls, in a VM-preserved register where it can.
//     Vector accesses would wrap as a whole there, and lane by lane on the
//     engine, so a program with them is the engine's (ebpfRegionEngineOnly).

// ebpfStackRole is how checkEBPFRegion classifies a value under RegionBits.
type ebpfStackRole uint8

const (
	ebpfClean ebpfStackRole = iota
	// ebpfStackBase is an OpStackAddress.
	ebpfStackBase
	// ebpfStackOffset is an OpAdd of an OpStackAddress and a constant.
	ebpfStackOffset
)

// ebpfAccess reports whether ins is a load, store or atomic, whose address
// is its A.
func ebpfAccess(ins *ir.Instruction) bool {
	switch ins.Op {
	case ir.OpLoad8, ir.OpLoad16, ir.OpLoad32, ir.OpLoad64, ir.OpStore8, ir.OpStore16, ir.OpStore32, ir.OpStore64:
		return true
	}
	return isAtomic(ins.Op)
}

// checkEBPFRegion checks p's stack areas for RegionBits and returns each
// value's role: an access whose address is not clean is at R10, unmasked.
func checkEBPFRegion(p *ir.Program) ([]ebpfStackRole, error) {
	roles := make([]ebpfStackRole, len(p.Instructions))
	numeric := func(v int) bool {
		return v >= 0 && v < len(p.Instructions) && p.Instructions[v].Op == ir.OpConst && p.Instructions[v].Symbol == ""
	}
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		switch {
		case ins.Op == ir.OpStackAddress:
			if int(ins.Imm) < len(p.StackAreas) && p.StackAreas[ins.Imm].Align > 8 {
				return nil, unsupportedf("stack area %d aligned to %d under RegionBits on ebpf: its address is rounded at run time, a value", ins.Imm, p.StackAreas[ins.Imm].Align)
			}
			roles[id] = ebpfStackBase
		case ins.Op == ir.OpAdd && (roles[ins.A] == ebpfStackBase && numeric(ins.B) || roles[ins.B] == ebpfStackBase && numeric(ins.A)):
			off := p.Instructions[ins.B].Imm
			if roles[ins.B] == ebpfStackBase {
				off = p.Instructions[ins.A].Imm
			}
			if int64(off) < -1<<14 || int64(off) >= 1<<14 {
				return nil, unsupportedf("a stack area's address plus %#x under RegionBits on ebpf, beyond what folds onto R10", off)
			}
			roles[id] = ebpfStackOffset
		}
	}
	refuse := func(id int) error {
		return unsupportedf("a stack area's address used as a value under RegionBits at value %d on ebpf: masking would send it into the region", id)
	}
	var buffer [3]int
	for id := range p.Instructions {
		ins := &p.Instructions[id]
		inputs := ins.InputsInto(buffer[:0])
		for k, v := range inputs {
			if v < 0 || v >= len(roles) || roles[v] == ebpfClean {
				continue
			}
			switch {
			case roles[id] == ebpfStackOffset && roles[v] == ebpfStackBase:
				// The offset folds into the accesses that read it.
			case k == 0 && ebpfAccess(ins) && !isAtomic(ins.Op) && len(ins.Args) == 0:
				if order := ins.ByteOrder.Resolve(ir.ByteOrderLittleEndian); order != ir.ByteOrderLittleEndian {
					return nil, unsupportedf("a big-endian access to a stack area under RegionBits at value %d on ebpf", id)
				}
			default:
				return nil, refuse(id)
			}
		}
	}
	// Results, edges, Var initial values and scope exports are values too.
	var escaped error
	view := *p
	view.Instructions = nil
	remapUses(&view, func(v int) int {
		if escaped == nil && v >= 0 && v < len(roles) && roles[v] != ebpfClean {
			escaped = refuse(v)
		}
		return v
	}, nil)
	return roles, escaped
}

// ebpfRegionEngineOnly reports whether program, lowered under RegionBits,
// is the baseline engine's alone: one with vector accesses, which the
// engine masks lane by lane (ebpfRegionSource refuses them).
func ebpfRegionEngineOnly(program ir.Input, region uint8) bool {
	if region == 0 || program == nil {
		return false
	}
	var view ir.Program
	if _, err := validatedSourceInto(program, &view); err != nil {
		return false
	}
	for i := range view.Instructions {
		if o := view.Instructions[i].Op; o == ir.OpVLoad || o == ir.OpVStore {
			return true
		}
	}
	return false
}

// ebpfRegionSource rewrites p, which the caller owns, for the SSA pipeline
// under RegionBits bits: a hidden first parameter, the base; each access
// that is not at a stack area at base + (address & mask); and the base as
// the first argument of each call to a function that is not a softfloat
// one.
func ebpfRegionSource(p *ir.Program, bits uint8) error {
	roles, err := checkEBPFRegion(p)
	if err != nil {
		return err
	}
	code := p.Instructions
	params := 0
	for i := range code {
		switch o := code[i].Op; {
		case o == ir.OpParam:
			params++
		case o == ir.OpVLoad || o == ir.OpVStore:
			return unsupportedf("a vector access under RegionBits in the SSA pipeline at value %d on ebpf", i)
		}
	}
	if params > len(ebpfRegionParams) {
		return ebpfRegionArityError(params, "entry parameters")
	}
	// A program without parameters may branch back to its entry block,
	// which a parameter's block may not be entered by: the base then gets
	// an entry block of its own.
	fresh := false
	if c := p.Control; c != nil && params == 0 && len(c.Steps) != 0 && c.Steps[0].IsLabel {
		for _, step := range c.Steps {
			if !step.IsLabel {
				break
			}
			if len(c.Params) > step.Label && c.Params[step.Label] != 0 {
				return unsupportedf("an entry block with label parameters under RegionBits on ebpf")
			}
		}
		fresh = true
	}
	// masked marks the accesses to mask and called the calls that pass the
	// base, before the operands are renumbered.
	masked, called := make([]bool, len(code)), make([]bool, len(code))
	for i := range code {
		ins := &code[i]
		masked[i] = ebpfAccess(ins) && len(ins.Args) == 0 && roles[ins.A] == ebpfClean
		if ins.Op == ir.OpCallC && len(ins.Args) != 0 {
			t := ins.Args[0]
			called[i] = t >= 0 && t < i && code[t].Op == ir.OpConst && code[t].Symbol != "" && !strings.HasPrefix(code[t].Symbol, ebpfSoftfloatPrefix)
		}
	}
	boundary := make([]int, len(code)+1)
	boundary[0] = 1 // the base
	for k := range code {
		n := 1
		switch {
		case masked[k]:
			n = 4 // mask, and, add, access
		case called[k] && len(code[k].Args)-1 > len(ebpfRegionParams):
			return ebpfRegionArityError(len(code[k].Args)-1, "call arguments")
		}
		boundary[k+1] = boundary[k] + n
	}
	value := func(x int) int {
		if x < 0 || x >= len(code) {
			return x
		}
		return boundary[x+1] - 1
	}
	remapUses(p, value, nil)
	for k := range p.Variables {
		v := &p.Variables[k]
		v.Declaration = boundary[v.Declaration]
	}
	for k := range p.ScopeExits {
		e := &p.ScopeExits[k]
		e.Enter, e.Position = boundary[e.Enter], boundary[e.Position]
		for j, x := range e.Hidden {
			e.Hidden[j] = value(x)
		}
	}
	if c := p.Control; c != nil {
		entry := true
		for k := range c.Steps {
			s := &c.Steps[k]
			if s.IsLabel {
				continue
			}
			s.Start, s.End = boundary[s.Start], boundary[s.End]
			if entry && !fresh {
				// The base is the entry block's first instruction.
				s.Start, s.Arity, entry = 0, s.Arity+1, false
			}
		}
		if fresh {
			c.Steps = append([]ir.ControlStep{{Start: 0, End: 1, Term: ir.TermJump, To: c.Steps[0].Label, Arity: 1}}, c.Steps...)
		}
	}
	if p.Signature.Params != nil {
		p.Signature.Params = append([]abi.Word{{Kind: abi.WordUnsigned, Bits: 64}}, p.Signature.Params...)
	}
	if p.ParameterTypes != nil {
		p.ParameterTypes = append([]reflect.Type{nil}, p.ParameterTypes...)
	}
	out := make([]ir.Instruction, 0, boundary[len(code)])
	out = append(out, ir.Instruction{Op: ir.OpParam, Bits: 64})
	mask := uint64(1)<<bits - 1
	for k, ins := range code {
		switch {
		case masked[k]:
			at := len(out)
			out = append(out,
				ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: mask},
				ir.Instruction{Op: ir.OpAnd, Bits: 64, A: ins.A, B: at},
				ir.Instruction{Op: ir.OpAdd, Bits: 64, A: 0, B: at + 1})
			ins.A = at + 2
		case called[k]:
			ins.Args = append([]int{ins.Args[0], 0}, ins.Args[1:]...)
			if ins.Signature != nil {
				sig := ins.Signature.Clone()
				sig.Params = append([]abi.Word{{Kind: abi.WordUnsigned, Bits: 64}}, sig.Params...)
				ins.Signature = &sig
			}
			if ins.Effect != nil {
				// A custom effect lists the arguments in R2-R5, as the
				// engine places them; here the base is the first.
				effect := ins.Effect.Clone()
				effect.ArgumentRegisters = append([]string{"R1"}, effect.ArgumentRegisters...)
				if effect.ArgumentLocations != nil {
					effect.ArgumentLocations = append([]abi.ValueLocation{abi.RegisterValue("R1")}, effect.ArgumentLocations...)
				}
				ins.Effect = &effect
			}
		}
		out = append(out, ins)
	}
	p.Instructions = out
	return nil
}

// ebpfRegionReport removes the base, the hidden first parameter that
// ebpfRegionSource added, from u's report: the parameters it lists are the
// function's own, in R2-R5.
func ebpfRegionReport(u *Unit) {
	r := &u.report
	if len(r.ArgumentRegisters) != 0 {
		r.ArgumentRegisters = r.ArgumentRegisters[1:]
	}
	if len(r.ArgumentLocations) != 0 {
		r.ArgumentLocations = r.ArgumentLocations[1:]
	}
	if len(r.Signature.Params) != 0 {
		r.Signature = r.Signature.Clone()
		r.Signature.Params = r.Signature.Params[1:]
	}
	u.view = abi.ReportOf(*r)
}
