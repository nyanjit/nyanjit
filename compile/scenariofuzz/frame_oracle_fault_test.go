package scenariofuzz

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
)

// frameFault plants one fault in a copy of a frame table, or reports that
// the table has no place for it.
type frameFault struct {
	name  string
	archs []string // nil: every target
	// programs are the edge programs it is planted in.
	programs []string
	plant    func(arch string, code []byte, t *compile.FrameTable) bool
}

func cloneFrameTable(t compile.FrameTable) compile.FrameTable {
	t.Rows = slices.Clone(t.Rows)
	for k := range t.Rows {
		t.Rows[k].Saved = slices.Clone(t.Rows[k].Saved)
	}
	return t
}

// entryCFA is CFA-SP at entry.
func entryCFA(arch string) int {
	switch arch {
	case "amd64":
		return 8
	case "386":
		return 4
	}
	return 0
}

// instructionAfter returns the offset of the instruction after the one at
// pc.
func instructionAfter(arch string, code []byte, pc int) int {
	in, err := foArches[arch].decode(code, pc)
	if err != nil {
		return pc + 4
	}
	return pc + in.size
}

var frameFaults = []frameFault{
	{
		name:     "a row one instruction late (the prologue's SP move)",
		programs: []string{"edge/calls/4", "edge/calls/70"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			r := &t.Rows[1]
			late := instructionAfter(arch, code, r.Offset)
			if len(t.Rows) > 2 && late >= t.Rows[2].Offset {
				// Merge it into the next row instead.
				t.Rows = slices.Delete(t.Rows, 1, 2)
				return true
			}
			r.Offset = late
			return true
		},
	},
	{
		name:     "a wrong CFA offset after the SP move",
		programs: []string{"edge/calls/4", "edge/calls/600"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			for k := range t.Rows {
				if t.Rows[k].CFAOffset > entryCFA(arch) {
					t.Rows[k].CFAOffset += 16
					return true
				}
			}
			return false
		},
	},
	{
		name:     "a save offset off by a word",
		programs: []string{"edge/calls/12"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			for k := range t.Rows {
				for j := range t.Rows[k].Saved {
					if s := &t.Rows[k].Saved[j]; s.Register != t.ReturnColumn || !foArches[arch].raMem {
						s.Offset += 8
						return true
					}
				}
			}
			return false
		},
	},
	{
		name:     "a missing save row (the return address)",
		programs: []string{"edge/calls/4"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			hit := false
			for k := range t.Rows {
				t.Rows[k].Saved = slices.DeleteFunc(t.Rows[k].Saved, func(s compile.FrameSave) bool {
					hit = hit || s.Register == t.ReturnColumn
					return s.Register == t.ReturnColumn
				})
			}
			return hit
		},
	},
	{
		name:     "no body row after an inline epilogue's return (post-epilogue code and stubs left in the entry state)",
		programs: []string{"edge/calls/0", "edge/calls/1", "edge/calls/4", "edge/calls/40", "edge/tail/1"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			for k := 1; k+1 < len(t.Rows); k++ {
				if t.Rows[k].CFAOffset == entryCFA(arch) && !t.Rows[k].Undefined && t.Rows[k+1].CFAOffset > entryCFA(arch) {
					t.Rows = slices.Delete(t.Rows, k+1, k+2)
					return true
				}
			}
			return false
		},
	},
	{
		// Above 4096 bytes the record's frame is built in X17 and probed,
		// and SP moves once, at MOV SP, X17.
		name:     "the arm64 large frame record's SP move taken at its first step",
		archs:    []string{"arm64"},
		programs: []string{"edge/calls/600", "edge/area/5000"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			if t.Rows[1].Offset <= 4 {
				return false
			}
			t.Rows[1].Offset = 4
			return true
		},
	},
	{
		name:     "ppc64le LR at CFA+0",
		archs:    []string{"ppc64le"},
		programs: []string{"edge/calls/4"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			hit := false
			for k := range t.Rows {
				for j := range t.Rows[k].Saved {
					if s := &t.Rows[k].Saved[j]; s.Register == 65 && s.Offset == 16 {
						s.Offset, hit = 0, true
					}
				}
			}
			return hit
		},
	},
	{
		name:     "a missing 386 OpLocalAddress dip",
		archs:    []string{"386"},
		programs: []string{"edge/checkpoint"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			for k := 1; k+1 < len(t.Rows); k++ {
				if t.Rows[k].CFAOffset == t.Rows[k-1].CFAOffset+4 && t.Rows[k+1].CFAOffset == t.Rows[k-1].CFAOffset && !t.Rows[k-1].Undefined {
					t.Rows = slices.Delete(t.Rows, k, k+2)
					return true
				}
			}
			return false
		},
	},
	{
		name:     "a missing Undefined at Resume",
		programs: []string{"edge/checkpoint", "edge/resume-only"},
		plant: func(arch string, code []byte, t *compile.FrameTable) bool {
			for k := 1; k < len(t.Rows); k++ {
				if t.Rows[k].Undefined {
					t.Rows = slices.Delete(t.Rows, k, k+1)
					// Keep consecutive rows distinct.
					if k < len(t.Rows) && slices.Equal(t.Rows[k].Saved, t.Rows[k-1].Saved) && t.Rows[k].CFAOffset == t.Rows[k-1].CFAOffset && !t.Rows[k].Undefined {
						t.Rows = slices.Delete(t.Rows, k, k+1)
					}
					return true
				}
			}
			return false
		},
	},
}

// TestFrameTableOracleFaults plants each fault of frameFaults in real
// tables and checks that the oracle rejects every planted table, and accepts
// the table as built.
func TestFrameTableOracleFaults(t *testing.T) {
	programs := map[string]frameProgram{}
	for _, p := range frameEdgePrograms(t) {
		programs[p.name] = p
	}
	stack := compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 20}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: stack}
	for _, fault := range frameFaults {
		archs := fault.archs
		if archs == nil {
			archs = frameArchs
		}
		for _, arch := range archs {
			// A checkpoint's operands have the target's pointer width, so
			// a process's Builder cannot build the edge checkpoint programs
			// for a target of another pointer width until it emits native
			// widths.
			if (arch == "386") != (strconv.IntSize == 32) && slices.ContainsFunc(fault.programs, func(name string) bool {
				return strings.HasPrefix(name, "edge/checkpoint") || name == "edge/resume-only"
			}) {
				continue
			}
			for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
				if err != nil {
					t.Fatal(err)
				}
				planted := 0
				for _, name := range fault.programs {
					u, err := compile.Lower(target, programs[name].p, f)
					if err != nil {
						t.Fatalf("%s %s: %v", arch, name, err)
					}
					ft, err := u.FrameTable()
					if err != nil {
						t.Fatalf("%s %s: %v", arch, name, err)
					}
					code, err := frameCode(u)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := checkFrameTable(arch, code, ft, false); err != nil {
						t.Fatalf("%s %s: the table as built fails: %v", arch, name, err)
					}
					bad := cloneFrameTable(ft)
					if !fault.plant(arch, code, &bad) {
						continue
					}
					planted++
					if _, err := checkFrameTable(arch, code, bad, false); err == nil {
						t.Errorf("%s tier %d %s: %s: not caught\n%s", arch, tier, name, fault.name, frameRowsText(bad))
					} else if testing.Verbose() {
						t.Logf("%s tier %d %s: %s: caught: %.120s", arch, tier, name, fault.name, err)
					}
				}
				if planted == 0 {
					t.Errorf("%s tier %d: %s: no table to plant it in", arch, tier, fault.name)
				}
			}
		}
	}
}
