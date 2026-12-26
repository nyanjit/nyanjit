package compile

import (
	"github.com/nyanjit/nyanjit/ir"
	"slices"
	"testing"
)

// Bypass Lower's independent context and calling-convention validation.
// Each case changes one input to the physical rewrite in isolation.
func TestWrapColdCallsGuards(t *testing.T) {
	for _, name := range []string{"main", "inline", "countdown", "foreign", "managed", "frame", "saved", "slots", "hasCall", "record", "pc", "observer", "async", "fault", "checkpoint", "tail", "tailArgs", "tailForm", "table", "params", "scope", "enter", "form", "size", "stackArg", "notC", "spill", "leaveForm", "leaveSize", "leaveEnd", "leaveRet", "missingLeave", "missingCall", "missingIR", "harden", "short", "alias"} {
		t.Run(name, func(t *testing.T) {
			e := &baselineEngine{target: &resolvedTarget{spec: TargetSpec{Tier: TierOptimized}}, archID: archARM64, frameRecord: true,
				f: Func{Context: ContextExternal, PCRelativeSymbols: true}, scopes: make([]bScope, 1), params: make([]uint32, 8),
				recs:   []bRec{{op: ir.OpCallC, n: 9}},
				blocks: []bBlock{{term: ir.TermBranch, to: 1, other: 2, reach: true}, {term: ir.TermReturn, reach: true, calls: true, end: 1}, {term: ir.TermReturn, reach: true}}}
			a := &e.alloc
			a.hasCall = true
			a.main = make([]bPhys, 0, 24)
			a.inlined = make([]bPhys, 0, 24)
			in := append(a.main, bPhys{k: pkFrameEnter, sub: 1, imm: 32, sz: 8}, bPhys{k: pkMove, sz: 4}, bPhys{k: pkCall, sub: uint8(ir.OpCallC), sz: 4}, bPhys{k: pkFrameLeave, sub: 1, imm: 32, sz: 4}, bPhys{k: pkRet, sz: 4})
			spare := &a.inlined
			frame, saved := 32, uint64(0)
			switch name {
			case "inline":
				in = append(in[:3], bPhys{k: pkJump, imm: uint64(a.epilogue)}, bPhys{k: pkLabel}, in[3], in[4])
				in, spare = e.inlineEpilogue(in, 4)
				if spare != &a.main {
					t.Fatal("wrong spare")
				}
				a.inlined = a.inlined[:0]
			case "countdown":
				// Inline a return first so main is the spare, then force
				// countdown growth to transfer the input back to main.
				a.labels, a.epilogue = 6, 5
				in = []bPhys{
					in[0],
					{k: pkLabel},
					{k: pkCmpImm, b: 1, w: 64},
					{k: pkJumpIf, sub: uint8(ir.BranchLessEqual), imm: 4},
					{k: pkLabel, imm: 1},
					{k: pkCmpImm, b: 2, w: 64},
					{k: pkJumpIf, sub: uint8(ir.BranchEqual), imm: 2},
					{k: pkJump, imm: 3},
					{k: pkLabel, imm: 2},
					in[1],
					{k: pkLabel, imm: 3},
					{k: pkOpImm, sub: uint8(ir.OpSub), a: 1, b: 1, w: 64, imm: 1},
					{k: pkJump},
					{k: pkLabel, imm: 4},
					in[2],
					{k: pkJump, imm: 5},
					{k: pkLabel, imm: 5},
					in[3], in[4],
				}
				in, spare = e.inlineEpilogue(in, len(in)-3)
				if spare != &a.main {
					t.Fatal("epilogue was not inlined")
				}
				old := in[:len(in):len(in)]
				in, spare = e.countdownBuffers(old, spare)
				if len(in) != len(old)+2 || &in[0] == &old[0] {
					t.Fatal("countdown did not grow the input")
				}
				// Leave backEdge clear to exercise the rewrite independently
				// of its loop cost policy.
			case "foreign":
				e.f.Context = ContextForeign
			case "managed":
				e.f.Context = ContextGoManaged
			case "frame":
				frame = 48
			case "saved":
				saved = 1
			case "slots":
				a.nslots++
			case "hasCall":
				a.hasCall = false
			case "record":
				e.frameRecord = false
			case "pc":
				e.f.PCRelativeSymbols = false
			case "observer":
				e.frameValues = true
			case "async":
				e.async = true
			case "fault":
				e.fault.any = true
			case "checkpoint":
				e.checkpoints = true
			case "tail", "tailArgs", "tailForm":
				// The fast block tail-calls; a jump reaches its epilogue.
				e.hasTailCall = true
				e.blocks[2].term, e.blocks[2].nArgs = ir.TermTailCall, 2
				a.tails = []bTailEpilogue{{label: 7}}
				in = append(in, bPhys{k: pkLabel, imm: 9}, bPhys{k: pkJump, imm: 7, sz: 4}, bPhys{k: pkLabel, imm: 7}, bPhys{k: pkTailCall, sub: 1, imm: 32, sz: 8})
				switch name {
				case "tailArgs":
					e.blocks[2].nArgs = 10
				case "tailForm":
					in[len(in)-1].imm = 48
				}
			case "table":
				e.hasTable = true
			case "params":
				e.params = append(e.params, 0)
			case "scope":
				e.scopes = append(e.scopes, bScope{})
			case "enter":
				in[0].k = pkMove
			case "form":
				in[0].sub = 0
			case "size":
				in[0].imm = 48
			case "stackArg":
				e.recs[0].n++
			case "notC":
				in[2].sub = uint8(ir.OpCallGo)
			case "spill":
				in[1].k = pkSpill
			case "leaveForm":
				in[3].sub = 0
			case "leaveSize":
				in[3].imm = 48
			case "leaveEnd":
				in = in[:4]
			case "leaveRet":
				in[4].k = pkMove
			case "missingLeave":
				in[3].k = pkMove
			case "missingCall":
				in[2].k = pkMove
			case "missingIR":
				e.recs[0].op = ir.OpCallGo
			case "harden":
				e.options.Harden = true
			case "short":
				in = nil
			case "alias":
				if !allocationCheckEnabled {
					return
				}
				a.inlined = in[1:1]
				defer func() {
					if recover() != "shrink wrap: overlapping buffers" {
						t.Fatal("alias not detected")
					}
				}()
			}
			before := slices.Clone(in)
			out := in
			if e.wrapFrame(frame, saved) {
				out = e.wrapColdCalls(in, spare)
			}
			if !slices.Equal(before, in) {
				t.Fatal("input overwritten")
			}
			if name == "countdown" {
				want := append(slices.Clone(before[1:len(before)-3]), before[0], before[len(before)-3], before[len(before)-2], before[len(before)-1])
				if !slices.Equal(out, want) || spare != &a.inlined {
					t.Fatal("wrong countdown frame rewrite or spare")
				}
			} else if name == "tail" {
				tail := bPhys{k: pkTailCall, sz: 4}
				want := []bPhys{before[1], before[0], before[2], before[3], before[4], before[5], tail, before[7], tail}
				if !slices.Equal(out, want) {
					t.Fatalf("wrong tail rewrite %+v", out)
				}
			} else if name == "inline" || name == "main" {
				if len(out) != 5 || out[0].k != pkMove || out[1].k != pkFrameEnter || out[2].k != pkCall || out[3].k != pkFrameLeave || out[4].k != pkRet || &out[0] != &(*spare)[:1][0] {
					t.Fatal("wrong rewrite")
				}
			} else if !slices.Equal(out, before) {
				t.Fatal("unsafe rewrite")
			}
		})
	}
}
