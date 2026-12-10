package compile

import "github.com/nyanjit/nyanjit/ir"

// CTR countdown loops (ppc64le, PreferCompactLoops), as targetppc64's
// FuseLoops selects them for the optimized tier: a loop whose latch is
//
//	addi c, c, -1 ; cmpdi c, 0 ; bne header
//
// and whose body neither touches c nor uses CTR becomes
//
//	header: mtctr c ; body: ... ; bdnz body ; li c, 0
//
// Every entry to the header initializes CTR, the back edge targets the body
// after it, and c is zero after the loop as before. Loops with calls or
// jump tables, side entries (a jump table's entries included), early exits,
// other back edges to the header or a CTR loop inside keep their compare,
// as do loops with a block in an async-safe scope, since asyncPreempt
// returns through CTR. CR0 is dead across records
// (baseline_ppc64target.go), so dropping the latch's compare strands no
// reader.

// ctrBranch in the d of a pkJumpIf or pkJumpIfLong makes it BDNZ (the long
// form: BDZ over a B).
const ctrBranch = 2

// ctrLoops returns ps with the CTR loops it selects rewritten.
func (e *baselineEngine) ctrLoops(ps []bPhys) []bPhys {
	at := make([]int32, e.alloc.labels)
	for i := range at {
		at[i] = -1
	}
	for i := range ps {
		if ps[i].k == pkLabel {
			at[ps[i].imm] = int32(i)
		}
	}
	type ctrLoop struct{ header, latch, compare, branch int32 }
	var loops []ctrLoop
	occupied := make([]bool, len(ps))
	for j := range ps {
		br := &ps[j]
		if br.k != pkJumpIf || br.d != 0 || br.sub != uint8(ir.BranchNotEqual) || j == 0 {
			continue
		}
		h, cmp := int(at[br.imm]), j-1
		cp := &ps[cmp]
		if h < 0 || h >= cmp || occupied[j] || cp.k != pkCmpImm || cp.imm != 0 || cp.w != 64 || !ctrCounter(cp.b) {
			continue
		}
		c := cp.b
		k := cmp - 1
		for k > h && !ctrTouches(&ps[k], c) {
			k--
		}
		if k <= h || !ctrDecrement(&ps[k], c) {
			continue
		}
		valid := true
		for i := range ps {
			p := &ps[i]
			inside := i > h && i < j
			if inside && (occupied[i] || i != k && i != cmp && (ctrForbidden(p) || ctrTouches(p, c))) {
				valid = false
				break
			}
			if i >= h && i <= j && p.k == pkLabel && p.sub&bLabelAsyncSafe != 0 {
				// asyncPreempt returns through CTR: a loop in a marked
				// block keeps its compare (async_safe_vmx.go).
				valid = false
				break
			}
			if p.k == pkJumpTable && !inside {
				for _, l := range jumpTableLabels(e.seqs, p) {
					if to := int(at[l]); to > h && to <= j {
						valid = false // a side entry
					}
				}
			}
			if !valid {
				break
			}
			if p.k != pkJump && p.k != pkJumpIf {
				continue
			}
			to := int(at[p.imm])
			if i != j && i >= h && i <= j && to == h || // another back edge to the header
				(i < h || i > j) && to > h && to <= j || // a side entry
				inside && (to < h || to >= k) { // an early exit, or a branch past the decrement
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		loops = append(loops, ctrLoop{int32(h), int32(k), int32(cmp), int32(j)})
		for i := h; i <= j; i++ {
			occupied[i] = true
		}
	}
	if len(loops) == 0 {
		return ps
	}
	out := make([]bPhys, 0, len(ps)+3*len(loops))
	add := func(p bPhys) {
		p.sz = uint8(e.arch.size(e, &p))
		out = append(out, p)
	}
	next := 0
	for _, l := range loops {
		body := e.newLabel()
		out = append(out, ps[next:l.header+1]...)
		c := ps[l.compare].b
		add(bPhys{k: pkSetCount, a: c})
		add(bPhys{k: pkLabel, imm: uint64(body)})
		out = append(out, ps[l.header+1:l.latch]...)
		out = append(out, ps[l.latch+1:l.compare]...)
		add(bPhys{k: pkJumpIf, d: ctrBranch, imm: uint64(body)})
		add(bPhys{k: pkConst, a: c})
		next = int(l.branch) + 1
	}
	return append(out, ps[next:]...)
}

// ctrCounter reports whether general register c may be a CTR loop's
// counter: not R0, which some forms read as zero, nor the engine's cycle and
// transit registers (R11, R12), which expansions write.
func ctrCounter(c int8) bool {
	return c > 0 && c < fpBase && c != 1 && c != ppcCycle && c != ppcTransit
}

// ctrDecrement reports whether p is c = c - 1 at 64 bits.
func ctrDecrement(p *bPhys, c int8) bool {
	return p.k == pkOpImm && p.w == 64 && p.a == c && p.b == c &&
		(p.sub == uint8(ir.OpSub) && p.imm == 1 || p.sub == uint8(ir.OpAdd) && p.imm == ^uint64(0))
}

// ctrTouches reports conservatively whether p may read or write register c:
// any of its register fields naming c counts.
func ctrTouches(p *bPhys, c int8) bool {
	switch p.k {
	case pkLabel, pkJump, pkJumpIf, pkAlign:
		return false
	}
	return p.a == c || p.b == c || p.c == c || p.d == c
}

// ctrForbidden reports whether p, inside a loop body, keeps the loop from
// using CTR: calls, tail calls and jump tables write CTR, and returns leave
// the loop.
func ctrForbidden(p *bPhys) bool {
	switch p.k {
	case pkCall, pkSyscall, pkTailCall, pkRet, pkFrameEnter, pkFrameLeave, pkSetCount, pkTable, pkJumpTable:
		return true
	case pkJumpIf, pkJumpIfLong:
		return p.d != 0
	}
	return false
}
