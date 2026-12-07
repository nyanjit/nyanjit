//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64) && go1.27 && !go1.28 && !nyanjit_no_split_prologue

package compile

import (
	"runtime"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/ir"
)

// spDelta is the SP delta table gives at pc.
func spDelta(table []goregister.SPPoint, pc int) int {
	delta := 0
	for _, point := range table {
		if point.PC > pc {
			break
		}
		delta = point.Delta
	}
	return delta
}

// TestSplitUnwindTable checks the Go unwind table of a Go-managed function
// at both tiers and in the SSA pipeline: SP delta zero through the stack
// check and from the slow path to the end of the code, the frame's delta
// after the frame is entered.
func TestSplitUnwindTable(t *testing.T) {
	if !goregister.Supported() {
		t.Skip("runtime module layout is unsupported")
	}
	pointer, align := uint8(64), 8
	if runtime.GOARCH == "386" {
		pointer, align = 32, 4
	}
	p := &ir.Program{Arity: 2, StackAreas: []ir.StackArea{{Bytes: 1024, Align: align}}}
	add := func(ins ir.Instruction) int {
		p.Instructions = append(p.Instructions, ins)
		return len(p.Instructions) - 1
	}
	x := add(ir.Instruction{Op: ir.OpParam, Bits: 64})
	y := add(ir.Instruction{Op: ir.OpParam, Bits: 32})
	base := add(ir.Instruction{Op: ir.OpStackAddress, Bits: pointer})
	add(ir.Instruction{Op: ir.OpStore64, Bits: 64, A: base, B: x})
	p.Result = add(ir.Instruction{Op: ir.OpAdd, Bits: 64, A: add(ir.Instruction{Op: ir.OpLoad64, Bits: 64, A: base}), B: add(ir.Instruction{Op: ir.OpCastUnsigned, Bits: 64, A: y})})
	f := Func{ABI: abi.Go, Context: ContextGoManaged, AssumePointerFree: true, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	for _, c := range []struct {
		name string
		tier Tier
		ssa  bool
	}{{"baseline", TierBaseline, false}, {"optimized", TierOptimized, false}, {"ssa", TierOptimized, true}} {
		t.Run(c.name, func(t *testing.T) {
			if c.ssa {
				WithSSAPipeline(t)
			}
			u, err := lowerUnit(p, TargetSpec{Tier: c.tier}, f)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := u.Template(); err != nil {
				t.Fatal(err)
			}
			var info goUnwindInfo
			slow := -1
			if u.baseline != nil {
				if info, err = u.baseline.goUnwind(); err != nil {
					t.Fatal(err)
				}
				slow = int(u.baseline.labels[u.baseline.splitSlow])
			} else {
				info = u.emission.goUnwind
				slow = resolveSplit(&u.physical)
			}
			if slow <= 0 || slow >= info.CodeBytes || info.FrameBytes < 1024 {
				t.Fatalf("slow path at %d of %d bytes, frame %d", slow, info.CodeBytes, info.FrameBytes)
			}
			if spDelta(info.SP, 0) != 0 {
				t.Errorf("entry at delta %d", spDelta(info.SP, 0))
			}
			entered := false
			for pc := 0; pc < info.CodeBytes; pc++ {
				d := spDelta(info.SP, pc)
				entered = entered || d == info.FrameBytes
				if pc >= slow && d != 0 {
					t.Fatalf("slow path PC %d at delta %d: %+v", pc, d, info.SP)
				}
			}
			if !entered {
				t.Errorf("no PC at the frame's delta: %+v", info.SP)
			}
		})
	}
}
