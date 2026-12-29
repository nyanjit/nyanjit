package varfuzz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmSweepScript calls, in one node process, every program of every
// module once per argument list, each module in one instance, and returns
// the i64 results in decimal or the error each call threw.
const wasmSweepScript = `
import { readFileSync } from "node:fs";
const request = JSON.parse(readFileSync(0, "utf8"));
const replies = request.modules.map((m) => {
  let exports;
  try { exports = new WebAssembly.Instance(new WebAssembly.Module(Buffer.from(m.code, "base64")), {}).exports; }
  catch (e) { return { error: String(e) }; }
  return { results: m.calls.map((c) => {
    try { return BigInt.asUintN(64, exports[c.func](BigInt.asIntN(64, BigInt(c.args[0])), Number(BigInt.asIntN(32, BigInt(c.args[1]))), Number(BigInt.asIntN(32, BigInt(c.args[2]))))).toString(); }
    catch (e) { return "error: " + String(e); }
  }) };
});
process.stdout.write(JSON.stringify(replies));
`

type wasmSweepCall struct {
	Func string    `json:"func"`
	Args [3]string `json:"args"`
}

type wasmSweepModule struct {
	Code  []byte          `json:"code"`
	Calls []wasmSweepCall `json:"calls"`
}

type wasmSweepReply struct {
	Results []string `json:"results"`
	Error   string   `json:"error"`
}

// wasmSweepRun runs modules in node, skipping the test without node.
func wasmSweepRun(t *testing.T, modules []wasmSweepModule) []wasmSweepReply {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to run WebAssembly with")
	}
	in, err := json.Marshal(struct {
		Modules []wasmSweepModule `json:"modules"`
	}{modules})
	if err != nil {
		t.Fatal(err)
	}
	// A wrong body may loop.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", wasmSweepScript)
	cmd.Stdin = bytes.NewReader(in)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var replies []wasmSweepReply
	if err := json.Unmarshal(out.Bytes(), &replies); err != nil {
		t.Fatalf("node replied %q: %v", out.String(), err)
	}
	if len(replies) != len(modules) {
		t.Fatalf("node gave %d replies for %d modules", len(replies), len(modules))
	}
	return replies
}

// wasmLowered lowers p for Wasm into a module function named name.
func wasmLowered(target compile.Target, f compile.Func, name string, p ir.Input) (wasm.Function, string, error) {
	u, err := compile.Lower(target, p, f)
	if err != nil {
		return wasm.Function{}, "", err
	}
	tpl, err := u.Template()
	if err != nil {
		return wasm.Function{}, "", err
	}
	code, err := tpl.Bytes(nil)
	if err != nil {
		return wasm.Function{}, "", err
	}
	listing, _ := u.Listing()
	return wasm.Function{Name: name, Signature: tpl.Report().Signature(), Code: code, Relocations: tpl.Relocations()}, listing, nil
}

// wasmSweep lowers count random programs (with float operations when fp
// is set, and with calls to the varfuzz leaves when calls is), runs them in
// node and compares with irinterp at 32-bit pointers, Wasm's native width.
func wasmSweep(t *testing.T, fp, calls bool, count int) {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal}
	var leaves []wasm.Function
	for arity := 1; arity <= 3; arity++ {
		p, err := nativeLeafProgram(arity)
		if err != nil {
			t.Fatal(err)
		}
		leaf, _, err := wasmLowered(target, f, fmt.Sprintf("leaf%d", arity), p)
		if err != nil {
			t.Fatal(err)
		}
		leaves = append(leaves, leaf)
	}
	type program struct {
		name, src, listing string
		params             [3]uint64
		want               irinterp.Result
		function           wasm.Function
	}
	const perModule = 200
	var programs []program
	refused, unsupported, limits := 0, 0, 0
	options := &irinterp.Options{PointerBits: 32, Call: func(c irinterp.Call) (uint64, error) { return calleeFormula(c.Args), nil },
		Symbols: map[string]uint64{"leaf1": 0x1000, "leaf2": 0x2000, "leaf3": 0x3000}}
	for index := int64(0); len(programs) < count; index++ {
		p := generateBytes(sweepBytes(uint64(index)), index, fp, calls)
		b, src, why := Emit(p, &Targets{symbolic: true})
		if why != "" {
			t.Fatalf("emit %s", why)
		}
		prog, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		params := [3]uint64{uint64(index) * 0x8123456789abcdef, uint64(uint32(index)), uint64(uint32(uint64(index) ^ 0x88776655))}
		want, err := irinterp.Run(prog, params[:], options)
		if err != nil {
			// The interpreter refuses memory at a pointer width other than
			// this host's.
			if unsupported == 0 {
				t.Logf("seed%d: %v", index, err)
			}
			unsupported++
			continue
		}
		name := fmt.Sprintf("p%d", index)
		function, listing, err := wasmLowered(target, f, name, prog)
		switch {
		case errors.Is(err, compile.ErrUnsupported):
			refused++
			continue
		case errors.Is(err, compile.ErrBackendLimit):
			limits++
			continue
		case err != nil:
			t.Fatalf("calls %v seed%d lower: %v\n%s", calls, index, err, src)
		}
		programs = append(programs, program{name: name, src: src, listing: listing, params: params, want: want, function: function})
	}
	var modules []wasmSweepModule
	for start := 0; start < len(programs); start += perModule {
		batch := programs[start:min(start+perModule, len(programs))]
		m := &wasm.Module{Pages: 1}
		if calls {
			for _, leaf := range leaves {
				if _, err := m.Add(leaf); err != nil {
					t.Fatal(err)
				}
			}
		}
		var sweep wasmSweepModule
		for _, p := range batch {
			if _, err := m.Add(p.function); err != nil {
				t.Fatalf("%s: %v\n%s", p.name, err, p.listing)
			}
			args := [3]string{}
			for i, v := range p.params {
				args[i] = strconv.FormatUint(v, 10)
			}
			sweep.Calls = append(sweep.Calls, wasmSweepCall{Func: p.name, Args: args})
		}
		code, err := m.Encode()
		if err != nil {
			t.Fatal(err)
		}
		sweep.Code = code
		modules = append(modules, sweep)
	}
	replies := wasmSweepRun(t, modules)
	failures := 0
	for k, reply := range replies {
		if reply.Error != "" {
			// Find the function: the module's function index counts the
			// leaves first.
			var index int
			if _, err := fmt.Sscanf(reply.Error[strings.Index(reply.Error, "#"):], "#%d", &index); err == nil {
				if calls {
					index -= len(leaves)
				}
				if index >= 0 && k*perModule+index < len(programs) {
					p := programs[k*perModule+index]
					t.Fatalf("module %d: %s: %s\n%s\n%s", k, p.name, reply.Error, p.src, p.listing)
				}
			}
			t.Fatalf("module %d: %s", k, reply.Error)
		}
		for i, result := range reply.Results {
			p := programs[k*perModule+i]
			got, err := strconv.ParseUint(result, 10, 64)
			if err != nil || !p.want.Matches(got, 0) {
				failures++
				if failures <= 3 {
					t.Errorf("fp %v calls %v %s: got %s, want %v\n%s\n%s", fp, calls, p.name, result, p.want, p.src, p.listing)
				}
			}
		}
	}
	t.Logf("wasm programs (fp %v, calls %v): %d run, %d refused, %d over limits, %d the interpreter does not run at 32 bits, %d failures",
		fp, calls, len(programs), refused, limits, unsupported, failures)
	if failures > 0 {
		t.Fatalf("%d of %d failed", failures, len(programs))
	}
}

// TestWasmIntegerSweep lowers random integer programs, with and without
// calls, for Wasm, runs them in node and compares them with irinterp.
func TestWasmIntegerSweep(t *testing.T) {
	count := wasmSweepCount(t)
	for _, calls := range []bool{false, true} {
		wasmSweep(t, false, calls, count)
	}
}

// TestWasmFloatSweep is TestWasmIntegerSweep with floating-point operations.
func TestWasmFloatSweep(t *testing.T) {
	count := wasmSweepCount(t)
	for _, calls := range []bool{false, true} {
		wasmSweep(t, true, calls, count)
	}
}

func wasmSweepCount(t *testing.T) int {
	count := 2000
	if testing.Short() {
		count = 200
	}
	if s := os.Getenv("NYANJIT_VAR_SWEEP"); s != "" {
		v, err := strconv.Atoi(s)
		if err != nil || v < 1 {
			t.Fatal("invalid NYANJIT_VAR_SWEEP")
		}
		count = v
	}
	return count
}
