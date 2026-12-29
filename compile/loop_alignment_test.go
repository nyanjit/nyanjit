package compile

import (
	"errors"
	"runtime"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

func TestLoopAlignmentTargetSpec(t *testing.T) {
	for _, n := range []int{-1, 2, 8, 15, 17, 48, 128} {
		_, err := NewTarget(TargetSpec{Architecture: "arm64", LoopAlignment: n})
		if !errors.Is(err, ErrInvalidFunction) || !errors.Is(err, abi.ErrInvalidSpec) {
			t.Errorf("alignment %d: %v", n, err)
		}
	}
	for _, n := range []int{0, 1, 16, 32, 64} {
		want := n
		if n == 0 {
			want = 16
		}
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			tg, err := NewTarget(TargetSpec{Architecture: "arm64", LoopAlignment: n, Tier: tier})
			if err != nil || tg.Spec().LoopAlignment != want {
				t.Fatalf("alignment %d tier %d: target %v, error %v", n, tier, tg, err)
			}
		}
	}
}

// TestLoopAlignmentDefaultIdentity checks that 0 and 16 name one Target and 1
// a different one.
func TestLoopAlignmentDefaultIdentity(t *testing.T) {
	zero, err0 := NewTarget(TargetSpec{Architecture: "arm64"})
	sixteen, err16 := NewTarget(TargetSpec{Architecture: "arm64", LoopAlignment: 16})
	one, err1 := NewTarget(TargetSpec{Architecture: "arm64", LoopAlignment: 1})
	if err0 != nil || err16 != nil || err1 != nil {
		t.Fatal(err0, err16, err1)
	}
	if zero != sixteen || zero == one {
		t.Errorf("identity: zero %p sixteen %p one %p", zero, sixteen, one)
	}
}

func TestLoopAlignmentLayoutPrototype(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, alignment := range []int{16, 32, 64} {
			s := machine.NewStream(machine.StreamOptions{Size: func(i machine.Instruction) int {
				if i.Op == machine.OpLiteralData {
					return len(i.Data)
				}
				return 4
			}})
			for _, i := range []machine.Instruction{
				{Op: machine.OpMove}, {Op: machine.OpMove}, {Op: machine.OpJump, Imm: 0},
				{Op: machine.OpJumpTable, Table: []int{1, 2, 0}}, {Op: machine.OpReturn},
			} {
				s.Append(i)
			}
			labels := []int{4, 8, 0}
			bound := []bool{true, true, true}
			pads, err := reserveLoopPadding(s, labels, bound, nil, arch, alignment)
			if err != nil {
				t.Fatalf("%s/%d reserve: %v", arch, alignment, err)
			}
			labels, err = trimLoopPadding(s, labels, bound, pads, arch, alignment)
			if err != nil {
				t.Fatalf("%s/%d trim: %v", arch, alignment, err)
			}
			for _, pc := range labels {
				if pc%alignment != 0 {
					t.Errorf("%s/%d header at %d", arch, alignment, pc)
				}
			}
		}
	}
}

func TestBaselineLoopAlignmentLayoutPrototype(t *testing.T) {
	// Close inner loops first, then repeat an earlier target. Each
	// distinct header must still receive exactly one pad in layout order.
	records := []bPhys{{k: pkLabel}, {k: pkOp, sz: 4}, {k: pkLabel, imm: 1}, {k: pkOp, sz: 4}, {k: pkJumpIf, imm: 1, sz: 4}, {k: pkJumpIf, sz: 4}, {k: pkJumpIf, imm: 1, sz: 4}}
	records = baselineReserveLoopPadding(records, 2, "arm64", 16)
	if len(records) != 9 || records[0].k != pkAlign || records[3].k != pkAlign {
		t.Fatalf("nested header padding: %v", records)
	}

	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, alignment := range []int{16, 32, 64} {
			// Two labels at the same PC must both land after the same pad.
			records := []bPhys{{k: pkOp, sz: 4}, {k: pkLabel, imm: 0}, {k: pkLabel, imm: 1}, {k: pkOp, sz: 4}, {k: pkJump, imm: 1, sz: 4}}
			records = baselineReserveLoopPadding(records, 2, arch, alignment)
			labels := make([]int32, 2)
			size := baselineTrimLoopPadding(records, labels, alignment)
			if labels[0] != labels[1] || int(labels[0])%alignment != 0 || size != alignment+8 {
				t.Errorf("%s/%d labels=%v size=%d", arch, alignment, labels, size)
			}
		}
	}
}

func TestLoopAlignmentEmittedTargets(t *testing.T) {
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n := pb.Param(entry, abi.Word{Bits: 64})
	loop, done := pb.NewBlock(ir.Scalar(64)), pb.NewBlock(ir.Scalar(64))
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: n}, done, []int{n}, loop, []int{n})
	v := pb.BlockParam(loop, 0)
	one := pb.Append(loop, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	next := pb.Append(loop, ir.Instruction{Op: ir.OpSub, Bits: 64, A: v, B: one})
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: next}, loop, []int{next}, done, []int{next})
	pb.Return(done, pb.BlockParam(done, 0))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	if allocationCheckEnabled && !optimizedSSA {
		t.Run("missing back edge", func(t *testing.T) { checkMissingBackEdge(t, p) })
	}
	checked := 0
	for _, arch := range []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"} {
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			for _, alignment := range []int{16, 32, 64} {
				target, err := NewTarget(TargetSpec{Architecture: arch, Tier: tier, LoopAlignment: alignment})
				if err != nil {
					t.Fatal(err)
				}
				u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
				if err != nil {
					t.Fatalf("%s/%d/%d: %v", arch, tier, alignment, err)
				}
				check := func(source, targetPC int) {
					if targetPC <= source {
						checked++
						if targetPC%alignment != 0 {
							t.Errorf("%s/%d/%d: back edge %d -> %d", arch, tier, alignment, source, targetPC)
						}
					}
				}
				if u.baseline != nil {
					pc := 0
					for _, ins := range u.baseline.phys {
						// A forward edge's stub after the body jumps back to a
						// block that is not a loop head (bColdRejoin).
						if (ins.k == pkJump || ins.k == pkJumpIf || ins.k == pkJumpIfLong) && !(ins.k == pkJump && ins.d == bColdRejoin) {
							check(pc, int(u.baseline.labels[ins.imm]))
						}
						pc += int(ins.sz)
					}
				} else {
					c := &u.optimizedUnit.physical.code
					for i := 0; i < c.count(); i++ {
						ins, pc := c.at(i), c.pcAt(i)
						switch ins.Op {
						case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
							check(pc, int(ins.Imm))
						case machine.OpJumpTable:
							for _, dest := range ins.Table {
								check(pc, dest)
							}
						}
					}
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no back edges observed")
	}
	t.Logf("checked %d emitted back edges", checked)
}

func TestLoopAlignmentBranchReach(t *testing.T) {
	cases := []struct {
		arch   string
		branch machine.Opcode
		limit  int
		bits   uint8
	}{
		{"amd64", machine.OpBranchZero, 128, 64}, {"386", machine.OpJumpIf, 128, 32},
		{"arm64", machine.OpBranchBit, 1 << 15, 64}, {"arm64", machine.OpBranchZero, 1 << 20, 64}, {"arm64", machine.OpJumpIf, 1 << 20, 64},
		{"riscv64", machine.OpJumpIf, 1 << 12, 64}, {"riscv64", machine.OpJump, 1 << 20, 64},
		{"loong64", machine.OpJumpIf, 1 << 17, 64}, {"ppc64le", machine.OpJumpIf, 1 << 15, 64},
	}
	for _, tc := range cases {
		for _, delta := range []int{-64, -4, 0, 4, 64} {
			options := mustTarget(t, TargetSpec{Architecture: tc.arch}).options(Func{})
			target, emitter := newMachineTarget(options), newMachineEmitter(options)
			s := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
			branch := machine.Instruction{Op: tc.branch, Bits: tc.bits, A: 0, Imm: 1, Long: true, Condition: ir.BranchEqual}
			if tc.arch == "amd64" {
				branch.A = 1
			}
			s.Append(branch)
			fill := tc.limit + delta - 64
			fill &= ^3
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, fill)})
			head := s.PC()
			s.Append(machine.Instruction{Op: machine.OpLiteralData, Data: make([]byte, 32)})
			// The branch goes past the loop, so the loop's header
			// dominates its back edge and is padded.
			s.Append(machine.Instruction{Op: machine.OpJump, Imm: 0})
			end := s.PC()
			s.Append(machine.Instruction{Op: machine.OpReturn})
			labels, bound := []int{head, end}, []bool{true, true}
			pads, err := reserveLoopPadding(s, labels, bound, nil, tc.arch, 64)
			if err == nil {
				labels, err = relaxControlLayout(s, labels, bound, target)
			}
			if err == nil {
				labels, err = trimLoopPadding(s, labels, bound, pads, tc.arch, 64)
			}
			var resolved []machine.LocatedInstruction
			if err == nil {
				resolved, err = machine.ResolveBranches(s, labels, bound, target.BranchFits)
			}
			if err != nil {
				t.Errorf("%s/%d/%d: %v", tc.arch, tc.branch, delta, err)
				continue
			}
			if tc.arch == runtime.GOARCH {
				physical := physicalProgram{codeBytes: s.PC()}
				for _, loc := range resolved {
					physical.code.add(&loc.Instruction, loc.PC)
				}
				encoded, err := assembleProgram(physical, newMachineAssembler(options, emitNative))
				if err != nil || len(encoded.code) != s.PC() {
					t.Errorf("%s/%d/%d: encoded %d, expected %d: %v", tc.arch, tc.branch, delta, len(encoded.code), s.PC(), err)
				}
			}
			if labels[0]%64 != 0 {
				t.Errorf("%s/%d/%d: header at %d", tc.arch, tc.branch, delta, labels[0])
			}
		}
	}
}

func TestBaselineLoopAlignmentBranchReach(t *testing.T) {
	cases := []struct {
		arch  string
		kind  uint8
		limit int
	}{
		{"arm64", pkJumpIf, 1 << 20},
		{"riscv64", pkJumpIf, 1 << 12}, {"riscv64", pkJump, 1 << 20},
		{"loong64", pkJumpIf, 1 << 17}, {"ppc64le", pkJumpIf, 1 << 15},
	}
	for _, tc := range cases {
		for _, delta := range []int{-64, -4, 0, 4, 64} {
			target := mustTarget(t, TargetSpec{Architecture: tc.arch, Tier: TierBaseline})
			options := target.options(Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			arch := baselineArchFor(tc.arch)
			e := &baselineEngine{target: target, options: options, arch: arch, m: arch.model(options)}
			branch := bPhys{k: tc.kind, sub: uint8(ir.BranchEqual), imm: 1}
			branch.sz = uint8(arch.size(e, &branch))
			move := bPhys{k: pkMove, a: 1, b: 2}
			move.sz = uint8(arch.size(e, &move))
			if branch.sz == 0 || move.sz == 0 {
				t.Fatalf("%s: zero instruction size", tc.arch)
			}
			n := (tc.limit + delta - 64) / int(move.sz)
			records := make([]bPhys, 0, n+8)
			records = append(records, branch)
			for i := 0; i < n; i++ {
				records = append(records, move)
			}
			records = append(records, bPhys{k: pkLabel, imm: 0})
			for i := 0; i < 8; i++ {
				records = append(records, move)
			}
			back := bPhys{k: pkJump, imm: 0}
			back.sz = uint8(arch.size(e, &back))
			// The branch goes past the loop, so the loop's header
			// dominates its back edge and is padded.
			records = append(records, back, bPhys{k: pkLabel, imm: 1})
			records = baselineReserveLoopPadding(records, 2, tc.arch, 64)
			labels := make([]int32, 2)
			layout := func() int {
				pc := 0
				for _, p := range records {
					if p.k == pkLabel {
						labels[p.imm] = int32(pc)
					}
					pc += int(p.sz)
				}
				return pc
			}
			size := layout()
			relax, _ := arch.(baselineRelaxer)
			for changed := true; changed; {
				changed = false
				pc := 0
				for i := range records {
					p := &records[i]
					if p.k == pkJumpIf && arch.longBranch(p, pc, int(labels[p.imm])) {
						p.k, p.sz, changed = pkJumpIfLong, uint8(arch.size(e, &bPhys{k: pkJumpIfLong})), true
					} else if relax != nil && (p.k == pkJump || p.k == pkJumpIfLong) && relax.relax(e, p, pc, int(labels[p.imm])) {
						changed = true
					}
					pc += int(p.sz)
				}
				if changed {
					size = layout()
				}
			}
			size = baselineTrimLoopPadding(records, labels, 64)
			if labels[0]%64 != 0 {
				t.Errorf("%s/%d/%d header %d", tc.arch, tc.kind, delta, labels[0])
			}
			enc := arch.encoder(e, false)
			end, err := arch.encode(e, enc, records, 0, labels)
			if err != nil || enc.Err() != nil || end != size || enc.AssembledSize() != size {
				t.Errorf("%s/%d/%d size=%d encoded=%d asm=%d err=%v encoder=%v", tc.arch, tc.kind, delta, size, end, enc.AssembledSize(), err, enc.Err())
			}
		}
	}
}

func loopTestX86NopLen(b []byte) int {
	i := 0
	if len(b) > 0 && b[0] == 0x66 {
		i = 1
	}
	if len(b) > i && b[i] == 0x90 {
		return i + 1
	}
	if len(b) < i+3 || b[i] != 0x0f || b[i+1] != 0x1f {
		return -1
	}
	modrm := b[i+2]
	if modrm>>3&7 != 0 {
		return -1
	}
	mod, rm, n := modrm>>6, modrm&7, i+3
	if mod == 3 {
		return n
	}
	if rm == 4 {
		if len(b) <= n {
			return -1
		}
		sib := b[n]
		n++
		if mod == 0 && sib&7 == 5 {
			n += 4
		}
	} else if mod == 0 && rm == 5 {
		n += 4
	}
	switch mod {
	case 1:
		n++
	case 2:
		n += 4
	}
	if n > len(b) {
		return -1
	}
	return n
}

func TestLoopAlignmentX86Nops(t *testing.T) {
	checked := 0
	for _, arch := range []string{"386", "amd64"} {
		for n := 1; n <= 63; n++ {
			b := loopNops(arch, n)
			for i := 0; i < len(b); {
				step := loopTestX86NopLen(b[i:])
				if step <= 0 {
					t.Fatalf("%s/%d: bad nop at %d: %x", arch, n, i, b)
				}
				i += step
			}
			checked++
		}
	}
	if loopTestX86NopLen([]byte{0x48, 0x90}) > 0 {
		t.Fatal("decoder accepted mutated 386 nop")
	}
	t.Logf("checked %d x86 pad lengths", checked)
}

func TestLoopAlignmentHardenedBarriers(t *testing.T) {
	WithSSAPipeline(t) // SSA pipeline: reads the SSA unit's physical code
	pb := ir.NewProgramBuilder()
	entry := pb.Entry()
	n := pb.Param(entry, abi.Word{Bits: 64})
	loop := pb.NewBlock(ir.Scalar(64))
	done := pb.NewBlock(ir.Scalar(64))
	pb.Branch(entry, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchEqual, Value: n}, done, []int{n}, loop, []int{n})
	v := pb.BlockParam(loop, 0)
	one := pb.Append(loop, ir.Instruction{Op: ir.OpConst, Bits: 64, Imm: 1})
	next := pb.Append(loop, ir.Instruction{Op: ir.OpSub, Bits: 64, A: v, B: one})
	pb.Branch(loop, &ir.PredicateExpr{Kind: ir.PredicateCompare, Condition: ir.BranchNotEqual, Value: next}, loop, []int{next}, done, []int{next})
	pb.Return(done, pb.BlockParam(done, 0))
	p, err := pb.Seal()
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, arch := range []string{"arm64", "amd64", "386", "ppc64le"} {
		for _, tier := range []Tier{TierOptimized, TierBaseline} {
			target := mustTarget(t, TargetSpec{Architecture: arch, Tier: tier, LoopAlignment: 64})
			u, err := Lower(target, p, Func{ABI: abi.C, Context: ContextExternal, Harden: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}})
			if err != nil {
				t.Fatalf("%s/%d: %v", arch, tier, err)
			}
			found := false
			if tier == TierBaseline {
				phys := u.baseline.phys
				pc := 0
				for i, x := range phys {
					if x.k == pkAlign {
						if i+2 >= len(phys) || phys[i+1].k != pkLabel || phys[i+2].k != pkBarrier {
							t.Errorf("%s baseline: pad not before label and barrier", arch)
						} else {
							found = true
						}
						if (pc+int(x.sz))%64 != 0 {
							t.Errorf("%s baseline: misaligned", arch)
						}
					}
					pc += int(x.sz)
				}
			} else {
				c := &u.optimizedUnit.physical.code
				for i := 0; i+1 < c.count(); i++ {
					x, y := c.at(i), c.at(i+1)
					if x.Op == machine.OpLiteralData && y.Op == machine.OpBarrier && y.Barrier == machine.BarrierSpeculation {
						if c.pcAt(i+1)%64 != 0 {
							t.Errorf("%s optimized: misaligned", arch)
						}
						found = true
					}
				}
			}
			if !found {
				t.Errorf("%s/%d: no aligned header followed by barrier", arch, tier)
			} else {
				checked++
			}
		}
	}
	t.Logf("checked %d hardened target/tier cases", checked)
}

// Drop the analysis flag after allocation while retaining the physical loop.
type missingBackEdgeArch struct{ arm64BaselineArch }

func (a missingBackEdgeArch) frame(e *baselineEngine, slots int, call bool) (int, error) {
	e.alloc.backEdge = false
	return a.arm64BaselineArch.frame(e, slots, call)
}

func checkMissingBackEdge(t *testing.T, p *ir.SealedProgram) {
	target := mustTarget(t, TargetSpec{Architecture: "arm64", Tier: TierOptimized, LoopAlignment: 32})
	if target.resolved().ssa {
		t.Skip("shared engine disabled")
	}
	s, err := NewStream(target, Func{ABI: abi.C, Context: ContextExternal})
	if err != nil {
		t.Fatal(err)
	}
	if err := programSegments(p.Clone(), s.Segment); err != nil {
		t.Fatal(err)
	}
	if s.baseline == nil {
		t.Fatal("loop bypassed the shared engine")
	}
	s.baseline.arch = missingBackEdgeArch{}
	if u, err := s.Unit(); u != nil || !allocationCheckFailure(err) || !strings.Contains(err.Error(), "arm64: baseline loop padding") {
		t.Fatalf("missing back edge escaped the loop padding check: %v", err)
	}
}
