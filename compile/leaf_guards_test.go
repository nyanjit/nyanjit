package compile

import (
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/ir"
)

// Isolate each frame requirement even when public lowering would reject
// that combination earlier or introduce a second reason to keep the frame.
func TestLeafTailGuards(t *testing.T) {
	// The cases accepted besides ok: the baseline tier, a foreign entry, a
	// stub that only moves, and faulting accesses whose handlers take the
	// fault address from the carrier (no fault slot).
	accepted := map[string]bool{"ok": true, "tier": true, "context": true, "stub": true, "faultDirect": true}
	for _, name := range []string{"ok", "arch", "tier", "harden", "record", "context", "abi", "call", "go", "syscall", "observer", "fault", "faultDirect", "async", "checkpoint", "table", "scope", "incoming", "saved", "slot", "area", "stub", "stubCall", "stubTail", "none", "cost", "symbol", "outgoing", "conditional", "physical"} {
		t.Run(name, func(t *testing.T) {
			e := &baselineEngine{target: &resolvedTarget{spec: TargetSpec{Tier: TierOptimized}}, archID: archARM64, frameRecord: true,
				f: Func{Context: ContextExternal, ABI: abi.C, PCRelativeSymbols: true}, scopes: make([]bScope, 1), params: make([]uint32, 8), blocks: []bBlock{{term: ir.TermTailCall, nArgs: 9}}}
			e.fault.slot = -1
			a := &e.alloc
			a.tails = []bTailEpilogue{{label: 7, symbol: 1}}
			a.main = []bPhys{{k: pkJumpIf, imm: 6}, {k: pkJump, imm: 7}}
			var saved uint64
			switch name {
			case "arch":
				e.archID = archAMD64
			case "tier":
				e.target.spec.Tier = TierBaseline
			case "harden":
				e.options.Harden = true
			case "record":
				e.frameRecord = false
			case "context":
				e.f.Context = ContextForeign
			case "abi":
				e.f.ABI = abi.Go
			case "call":
				e.hasCall = true
			case "go":
				e.hasGoCall = true
			case "syscall":
				e.hasSyscall = true
			case "observer":
				e.frameValues = true
			case "fault":
				// A handler that reads the fault address from its slot.
				e.fault.any, e.fault.slot = true, 0
			case "faultDirect":
				e.fault.any = true
			case "async":
				e.async = true
			case "checkpoint":
				e.checkpoints = true
			case "table":
				e.hasTable = true
			case "scope":
				e.scopes = nil
			case "incoming":
				e.params = append(e.params, 0)
			case "saved":
				saved = 1 << 19
			case "slot":
				a.nslots++
			case "area":
				e.stack.areas = []ir.StackArea{{Bytes: 8, Align: 8}}
			case "stub":
				a.stubs = []bPhys{{k: pkLabel, imm: 9}, {k: pkMove}, {k: pkJump, imm: 6}}
			case "stubCall":
				a.stubs = []bPhys{{k: pkLabel, imm: 9}, {k: pkCall}, {k: pkJump, imm: 6}}
			case "stubTail":
				a.stubs = []bPhys{{k: pkLabel, imm: 9}, {k: pkJump, imm: 7}}
			case "none":
				a.tails = nil
			case "cost":
				a.tails = make([]bTailEpilogue, 17)
			case "symbol":
				e.f.PCRelativeSymbols = false
			case "outgoing":
				e.blocks[0].nArgs++
			case "conditional":
				a.main[0].imm = 7
			case "physical":
				a.main[0].k = pkReload
			}
			before := slices.Clone(a.main)
			ok := e.arm64LeafTails(saved)
			if accepted[name] {
				if !ok || a.main[0] != before[0] || a.main[1] != (bPhys{k: pkTailCall, sub: arm64DirectTail, imm: 1, sz: 4}) {
					t.Fatal("wrong redirect")
				}
			} else if ok || !slices.Equal(before, a.main) {
				t.Fatal("unsafe frame removal")
			}
		})
	}
}

func TestLeafTailDroppedLabels(t *testing.T) {
	if !allocationCheckEnabled {
		t.Skip("allocation checker only")
	}
	for _, k := range []uint8{pkJump, pkJumpIf, pkJumpIfLong, pkJumpTable} {
		e := new(baselineEngine)
		e.alloc.tails = []bTailEpilogue{{label: 7}}
		e.seqs = []bSequence{{ins: []machine.Instruction{{Table: []int{3, 7}}}}}
		p := bPhys{k: k, imm: 7}
		if k == pkJumpTable {
			p.imm = 0
		}
		func() {
			defer func() {
				if recover() != "arm64 leaf tail: branch to dropped label" {
					t.Fatalf("missed kind %d", k)
				}
			}()
			e.checkDroppedTailLabels([]bPhys{p})
		}()
	}
}

// TestFaultCarrierDirect checks when a handler may take the fault address
// from the carrier: the stub's moves after its save must leave X16 alone,
// an FP register's constant included (built in X16), and the reload must be
// the first record of its block.
func TestFaultCarrierDirect(t *testing.T) {
	for _, name := range []string{"ok", "move", "moveFrom", "fpConst", "later", "other"} {
		t.Run(name, func(t *testing.T) {
			e := &baselineEngine{target: &resolvedTarget{architecture: "arm64"}, archID: archARM64, arch: arm64BaselineArch{}}
			e.m.transit = arm64X16
			e.fault.slot = 0
			a := &e.alloc
			a.nslots = 1
			a.stubs = []bPhys{{k: pkLabel, imm: 9}, {k: pkSpill, a: arm64X16, imm: 0}, {k: pkMove, a: 1, b: 2}, {k: pkJump, imm: 5}}
			a.main = []bPhys{{k: pkLabel, imm: 5}, {k: pkReload, w: 64, a: 3, imm: 0}, {k: pkRet}}
			switch name {
			case "move":
				a.stubs[2].a = arm64X16
			case "moveFrom":
				a.stubs[2].b = arm64X16
			case "fpConst":
				a.stubs[2] = bPhys{k: pkConst, a: fpBase + 1, imm: 0x4004000000000000}
			case "later":
				a.main = []bPhys{{k: pkLabel, imm: 5}, {k: pkMove, a: 4, b: 5}, {k: pkReload, w: 64, a: 3, imm: 0}, {k: pkRet}}
			case "other":
				a.stubs = append(a.stubs, bPhys{k: pkReload, a: 6, imm: 0})
			}
			e.faultCarrierDirect()
			direct := e.fault.slot < 0
			if direct != (name == "ok") {
				t.Fatalf("direct %v", direct)
			}
			if direct && (a.nslots != 0 || len(a.stubs) != 3 || a.main[1].k != pkMove || a.main[1].b != arm64X16 || a.main[1].a != 3) {
				t.Fatalf("rewrite %+v %+v", a.stubs, a.main)
			}
		})
	}
}
