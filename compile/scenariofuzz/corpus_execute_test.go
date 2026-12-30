//go:build (linux || (darwin && arm64)) && (amd64 || arm64 || riscv64 || ppc64le || 386 || loong64)

package scenariofuzz

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

type scenarioWorldConst struct {
	Kind  byte
	Bits  uint64
	Hi    uint64
	Index uint32
}
type scenarioWorldLimits struct {
	Min, Max uint32
	HasMax   bool
}
type scenarioWorldDesc struct {
	Memory    *struct{ Limits scenarioWorldLimits }
	Sigs      []struct{ Params, Results []byte }
	FuncTypes []uint32
	Tables    []struct{ Limits scenarioWorldLimits }
	Globals   []struct{ Init scenarioWorldConst }
	Data      []struct {
		Mode   byte
		Offset scenarioWorldConst
		Bytes  []byte
	}
	Elems []struct {
		Mode   byte
		Table  uint32
		Offset scenarioWorldConst
		Init   []scenarioWorldConst
	}
	BrTables []byte
}
type scenarioCorpusTarget struct {
	id     uint64
	widths []uint8
}
type scenarioCorpusWorld struct {
	data, initial []byte
	ptr           uint64
	targets       map[uint64]scenarioCorpusTarget
	codes         []*execution.Code
	unsupported   map[int]string
	trace         *scenarioTraceBuffer
}

func scenarioCorpusWidths(p *ir.Program) []uint8 {
	var out []uint8
	for _, ins := range p.Instructions {
		if ins.Op == ir.OpParam {
			bits := ins.Bits
			if bits == 0 {
				bits = 64
			}
			out = append(out, bits)
		}
	}
	return out
}
func makeScenarioCorpusWorld(t *testing.T, records []scenarioCorpusRecord, worldPath string) *scenarioCorpusWorld {
	t.Helper()
	raw, e := os.ReadFile(worldPath)
	if e != nil {
		t.Fatal(e)
	}
	var desc scenarioWorldDesc
	if e = json.Unmarshal(raw, &desc); e != nil {
		t.Fatal(e)
	}
	const prefix = 1 << 20
	memoryBytes := 0
	if desc.Memory != nil {
		memoryBytes = int(desc.Memory.Limits.Min) * 65536
	}
	if memoryBytes > 64<<20 {
		t.Fatalf("synthetic memory limit: %d", memoryBytes)
	}
	world := &scenarioCorpusWorld{data: make([]byte, prefix+memoryBytes), targets: map[uint64]scenarioCorpusTarget{}, unsupported: map[int]string{}, trace: newScenarioTraceBuffer()}
	world.ptr = uint64(uintptr(unsafe.Pointer(&world.data[0])))
	put := func(offset int, value uint64) { binary.LittleEndian.PutUint64(world.data[offset:], value) }
	funcs, globals, slots, hostSlots, brTables, refs, entries, tables, tableEntries, sigs, scratch := 256, 32768, 65536, 69632, 73728, 81920, 98304, 163840, 167936, 196608, 200704
	ctx := world.ptr
	exitCode, exitAddr, e := buildScenarioRecorderChecked(world.trace, 0, []uint8{64, 64, 64, 64, 64}, 0)
	if e == nil {
		world.codes = append(world.codes, exitCode)
		world.targets[exitAddr] = scenarioCorpusTarget{0, []uint8{64, 64, 64, 64, 64}}
	} else {
		world.unsupported[-1] = e.Error()
	}
	put(8, exitAddr)
	put(16, world.ptr+uint64(funcs))
	put(24, 0)
	put(32, world.ptr+128)
	put(40, world.ptr+prefix)
	put(48, uint64(memoryBytes))
	put(56, world.ptr+uint64(globals))
	put(64, world.ptr+uint64(tables))
	put(72, world.ptr+uint64(sigs))
	put(80, world.ptr+uint64(slots))
	put(88, world.ptr+uint64(hostSlots))
	put(96, world.ptr+uint64(brTables))
	put(104, world.ptr+uint64(refs))
	put(112, world.ptr+uint64(scratch))
	sigIDs := make([]uint32, len(desc.Sigs))
	canonical := map[string]uint32{}
	for i, sig := range desc.Sigs {
		key := string(sig.Params) + "/" + string(sig.Results)
		id, ok := canonical[key]
		if !ok {
			id = uint32(len(canonical) + 1)
			canonical[key] = id
		}
		sigIDs[i] = id
		binary.LittleEndian.PutUint32(world.data[sigs+4*i:], id)
	}
	for _, record := range records {
		widths := scenarioCorpusWidths(record.Program)
		code, addr, err := buildScenarioRecorderChecked(world.trace, uint64(record.Function+1), widths, signatureMarks(record.Program.Signature))
		if err != nil {
			world.unsupported[record.Function] = err.Error()
			continue
		}
		world.codes = append(world.codes, code)
		world.targets[addr] = scenarioCorpusTarget{uint64(record.Function + 1), widths}
		put(funcs+8*record.Function, addr)
		entry := entries + 32*record.Function
		put(entry, addr)
		put(entry+8, ctx)
		if record.Function < len(desc.FuncTypes) {
			binary.LittleEndian.PutUint32(world.data[entry+16:], sigIDs[desc.FuncTypes[record.Function]])
		}
		put(entry+24, world.ptr+uint64(entry))
		put(refs+8*record.Function, world.ptr+uint64(entry))
	}
	for i, global := range desc.Globals {
		if global.Init.Kind == 0 {
			put(globals+16*i, global.Init.Bits)
			put(globals+16*i+8, global.Init.Hi)
		}
	}
	tableOffset := tableEntries
	for i, table := range desc.Tables {
		put(tables+16*i, world.ptr+uint64(tableOffset))
		put(tables+16*i+8, uint64(table.Limits.Min))
		tableOffset += int(table.Limits.Min) * 32
	}
	for _, elem := range desc.Elems {
		if elem.Mode != 0 || elem.Offset.Kind != 0 {
			continue
		}
		base := tableEntries
		for i := 0; i < int(elem.Table); i++ {
			base += int(desc.Tables[i].Limits.Min) * 32
		}
		for j, v := range elem.Init {
			if v.Kind != 2 {
				continue
			}
			dst := base + (int(elem.Offset.Bits)+j)*32
			src := entries + int(v.Index)*32
			copy(world.data[dst:dst+32], world.data[src:src+32])
		}
	}
	for _, seg := range desc.Data {
		if seg.Mode == 0 && seg.Offset.Kind == 0 {
			off := prefix + int(seg.Offset.Bits)
			if off < 0 || off+len(seg.Bytes) > len(world.data) {
				t.Fatal("data segment outside synthetic memory")
			}
			copy(world.data[off:], seg.Bytes)
		}
	}
	copy(world.data[brTables:], desc.BrTables)
	world.initial = append([]byte(nil), world.data...)
	return world
}
func (w *scenarioCorpusWorld) reset() { copy(w.data, w.initial); w.trace.reset() }
func (w *scenarioCorpusWorld) close() {
	for _, c := range w.codes {
		c.Close()
	}
	runtime.KeepAlive(w)
}
func scenarioCorpusReason(err error) string {
	switch {
	case errors.Is(err, irinterp.ErrStepLimit):
		return "reference-step-limit"
	case strings.Contains(err.Error(), "corpus memory"):
		return "reference-unmapped-memory"
	case strings.Contains(err.Error(), "unresolved call"):
		return "reference-unresolved-callee"
	case errors.Is(err, irinterp.ErrUnsupported):
		return "reference-unsupported"
	default:
		return "reference-error"
	}
}

var corpusCPULevels = map[string]string{"amd64": "x86-64-v1", "386": "i686", "arm64": "armv8.0-a", "riscv64": "rv64gc", "loong64": "la64v1.0", "ppc64le": "power8"}

func TestScenarioCorpus(t *testing.T) {
	path := os.Getenv("NYANJIT_CORPUS")
	if path == "" {
		t.Skip("NYANJIT_CORPUS unset")
	}
	records, e := loadScenarioCorpus(path)
	if e != nil {
		t.Fatal(e)
	}
	world := makeScenarioCorpusWorld(t, records, os.Getenv("NYANJIT_CORPUS_WORLD"))
	defer world.close()
	outPath := os.Getenv("NYANJIT_CORPUS_EXEC_OUT")
	if outPath == "" {
		outPath = t.TempDir() + "/execution.jsonl"
	}
	out, e := os.Create(outPath)
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	bw := bufio.NewWriter(out)
	defer bw.Flush()
	enc := json.NewEncoder(bw)
	first, last := 0, len(records)
	if text := os.Getenv("NYANJIT_CORPUS_RANGE"); text != "" {
		a, b, _ := strings.Cut(text, ":")
		first, _ = strconv.Atoi(a)
		last, _ = strconv.Atoi(b)
	}
	rows, runs, calls, mismatch, unexpected := 0, 0, 0, 0, 0
	counts := map[string]int{}
	record := func(row map[string]any) { rows++; counts[row["status"].(string)]++; enc.Encode(row); bw.Flush() }
	for _, entry := range records {
		if entry.Function < first || entry.Function >= last {
			continue
		}
		widths := scenarioCorpusWidths(entry.Program)
		args := make([]uint64, len(widths))
		for i := range args {
			if i == 0 {
				args[i] = world.ptr
			} else if i == 1 {
				args[i] = 512
			} else if i == 2 {
				args[i] = 1024
			} else {
				args[i] = 1
			}
		}
		world.reset()
		var wantTrace []scenarioCall
		want, refErr := runCorpusReference(entry.Program, args, &irinterp.Options{MaxSteps: 10000, Call: func(c irinterp.Call) (uint64, error) {
			target, ok := world.targets[c.Target]
			if !ok {
				return 0, fmt.Errorf("unresolved call target %#x", c.Target)
			}
			if len(c.Args) != len(target.widths) {
				return 0, fmt.Errorf("unresolved call signature: target%d args%d expected%d", target.id, len(c.Args), len(target.widths))
			}
			wantTrace = append(wantTrace, scenarioCall{target.id, append([]uint64(nil), c.Args...)})
			return scenarioHash(target.id, c.Args), nil
		}}, []corpusRange{{world.ptr, world.ptr + uint64(len(world.data))}})
		if refErr != nil {
			record(map[string]any{"function": entry.Function, "arch": runtime.GOARCH, "status": scenarioCorpusReason(refErr), "detail": refErr.Error(), "reference_calls": len(wantTrace)})
			continue
		}
		if want.Unspecified {
			record(map[string]any{"function": entry.Function, "arch": runtime.GOARCH, "status": "reference-unspecified-nan"})
			continue
		}
		for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
			for _, hard := range []bool{false, true} {
				row := map[string]any{"function": entry.Function, "arch": runtime.GOARCH, "tier": tier, "harden": hard, "reference_calls": len(wantTrace)}
				world.reset()
				f := entry.Func
				f.Context = compile.ContextForeign
				f.Harden = hard
				spec := entry.Target
				spec.Architecture = runtime.GOARCH
				spec.CPU.Level = corpusCPULevels[runtime.GOARCH]
				spec.CPU.Extensions = nil
				spec.Tier = tier
				code, err := func() (code *execution.Code, err error) {
					defer func() {
						if p := recover(); p != nil {
							err = fmt.Errorf("compile panic: %v", p)
						}
					}()
					return n.Compile(entry.Program, spec, f)
				}()
				if err != nil {
					status := "compile-error"
					if strings.Contains(err.Error(), "allocation checker:") {
						status = "allocation-finding"
					} else if errors.Is(err, compile.ErrBackendLimit) {
						status = "backend-limit"
					} else if hard && (runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64") && errors.Is(err, compile.ErrUnsupported) {
						status = "hardening-unsupported"
					}
					if status == "compile-error" || status == "allocation-finding" {
						unexpected++
					}
					row["status"], row["detail"] = status, err.Error()
					record(row)
					continue
				}
				vals := make([]any, len(args))
				for i, a := range args {
					switch widths[i] {
					case 8:
						vals[i] = uint8(a)
					case 16:
						vals[i] = uint16(a)
					case 32:
						vals[i] = uint32(a)
					default:
						vals[i] = a
					}
				}
				lo, hi, err := code.CallPair(execution.Words(vals...)...)
				runs++
				code.Close()
				got, traceErr := world.trace.entries()
				calls += len(got)
				if os.Getenv("NYANJIT_CORPUS_TRACE_CORRUPT") == "1" && len(got) > 0 && len(got[0].Args) > 0 {
					got[0].Args[0] ^= 1
				}
				low, high := uint64(lo), uint64(hi)
				if runtime.GOARCH == "386" && want.Bits > 32 {
					low = execution.Wide(lo, hi)
					high = 0
				}
				switch {
				case err != nil:
					unexpected++
					row["status"], row["detail"] = "native-error", err.Error()
				case traceErr != nil:
					row["status"], row["detail"] = "trace-error", traceErr.Error()
				case !want.Matches(low, high):
					row["status"], row["detail"] = "result-mismatch", fmt.Sprintf("got%#x:%#x want%s", low, high, want)
					mismatch++
				default:
					if err = compareScenarioTrace(wantTrace, got); err != nil {
						row["status"], row["detail"] = "trace-mismatch", err.Error()
						mismatch++
					} else {
						row["status"] = "ok"
					}
				}
				row["native_calls"] = len(got)
				record(row)
				runtime.KeepAlive(world)
			}
		}
	}
	t.Logf("corpus functions=%d rows=%d nativeRuns=%d calls=%d mismatches=%d statuses=%v recorderRefusals=%v", len(records), rows, runs, calls, mismatch, counts, world.unsupported)
	if mismatch > 0 || unexpected > 0 {
		t.Errorf("corpus mismatches=%d unexpected=%d", mismatch, unexpected)
	}
}
