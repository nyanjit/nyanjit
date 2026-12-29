package compile_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/target/wasm"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// wasmRunScript runs groups of calls in node, one process for all: each
// group in a fresh instance of its module, after its memory writes, its
// calls in order, and its memory reads at the end. Arguments and results
// are decimal strings, floats as their bits, so that NaN payloads survive.
const wasmRunScript = `
import { readFileSync } from "node:fs";
const request = JSON.parse(readFileSync(0, "utf8"));
const modules = request.modules.map((m) => { try { return new WebAssembly.Module(Buffer.from(m, "base64")); } catch (e) { return String(e); } });
const f32 = new Float32Array(1), u32 = new Uint32Array(f32.buffer);
const f64 = new Float64Array(1), u64 = new BigUint64Array(f64.buffer);
const arg = (t, v) => {
  switch (t) {
  case "i64": return BigInt.asIntN(64, BigInt(v));
  case "f32": u32[0] = Number(v); return f32[0];
  case "f64": u64[0] = BigInt(v); return f64[0];
  default: return Number(BigInt.asIntN(32, BigInt(v)));
  }
};
const result = (t, v) => {
  switch (t) {
  case "i64": return BigInt.asUintN(64, v).toString();
  case "f32": f32[0] = v; return String(u32[0]);
  case "f64": f64[0] = v; return u64[0].toString();
  default: return String(v >>> 0);
  }
};
const groups = (request.groups ?? []).map((g) => {
  const m = modules[g.module];
  if (typeof m === "string") return { error: m };
  let exports;
  try { exports = new WebAssembly.Instance(m, {}).exports; } catch (e) { return { error: String(e) }; }
  const memory = () => Buffer.from(exports.memory.buffer);
  for (const w of g.writes ?? []) memory().set(Buffer.from(w.data, "base64"), w.at);
  const calls = g.calls.map((c) => {
    try {
      const fn = exports[c.func];
      let r = fn(...c.args.map((v, i) => arg(c.params[i], v)));
      if (r === undefined) r = []; else if (!Array.isArray(r)) r = [r];
      return { results: r.map((v, i) => result(c.results[i], v)) };
    } catch (e) {
      return { error: String(e) };
    }
  });
  return { calls, reads: (g.reads ?? []).map((r) => memory().subarray(r.at, r.at + r.len).toString("base64")) };
});
process.stdout.write(JSON.stringify({ groups }));
`

type wasmSpan struct {
	At  uint32 `json:"at"`
	Len uint32 `json:"len"`
}

type wasmWrite struct {
	At   uint32 `json:"at"`
	Data []byte `json:"data"`
}

// wasmCall is one call of an exported function; params and results are
// the Wasm types of its words.
type wasmCall struct {
	Func    string   `json:"func"`
	Args    []string `json:"args"`
	Params  []string `json:"params"`
	Results []string `json:"results"`
}

// wasmGroup is a run of calls in one fresh instance.
type wasmGroup struct {
	Module int         `json:"module"`
	Writes []wasmWrite `json:"writes,omitempty"`
	Calls  []wasmCall  `json:"calls"`
	Reads  []wasmSpan  `json:"reads,omitempty"`
}

type wasmCallReply struct {
	Results []string `json:"results"`
	Error   string   `json:"error"`
}

type wasmGroupReply struct {
	Calls []wasmCallReply `json:"calls"`
	Reads [][]byte        `json:"reads"`
	Error string          `json:"error"`
}

// wasmNode returns node's path, skipping the test without it.
func wasmNode(t *testing.T) string {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to run WebAssembly with")
	}
	return node
}

// wasmRun runs groups of calls of modules in one node process.
func wasmRun(t *testing.T, modules [][]byte, groups []wasmGroup) []wasmGroupReply {
	t.Helper()
	node := wasmNode(t)
	in, err := json.Marshal(struct {
		Modules [][]byte    `json:"modules"`
		Groups  []wasmGroup `json:"groups"`
	}{modules, groups})
	if err != nil {
		t.Fatal(err)
	}
	// A wrong body may loop.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", wasmRunScript)
	cmd.Stdin = bytes.NewReader(in)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var reply struct {
		Groups []wasmGroupReply `json:"groups"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatalf("node replied %q: %v", out.String(), err)
	}
	if len(reply.Groups) != len(groups) {
		t.Fatalf("node gave %d groups for %d", len(reply.Groups), len(groups))
	}
	return reply.Groups
}

// wasmFunc is a function of a test module: its name and program.
type wasmFunc struct {
	name    string
	program ir.Input
}

// wasmFuncOptions are the Func options Wasm code is lowered with.
func wasmFuncOptions() compile.Func {
	return compile.Func{ABI: abi.C, Context: compile.ContextExternal}
}

// wasmTarget returns the Wasm target at tier.
func wasmTarget(t testing.TB, tier compile.Tier) compile.Target {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "wasm", Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	return target
}

// wasmLowered is a lowered function as a module takes it.
type wasmLowered struct {
	function wasm.Function
	listing  string
}

// wasmLower lowers fn for target with f into a module function.
func wasmLower(target compile.Target, f compile.Func, fn wasmFunc) (wasmLowered, error) {
	u, err := compile.Lower(target, fn.program, f)
	if err != nil {
		return wasmLowered{}, err
	}
	tpl, err := u.Template()
	if err != nil {
		return wasmLowered{}, err
	}
	code, err := tpl.Bytes(nil)
	if err != nil {
		return wasmLowered{}, err
	}
	listing, err := u.Listing()
	if err != nil {
		return wasmLowered{}, err
	}
	return wasmLowered{
		function: wasm.Function{Name: fn.name, Signature: tpl.Report().Signature(), Code: code, Relocations: tpl.Relocations()},
		listing:  listing,
	}, nil
}

// wasmModule lowers functions into one module with pages of memory.
func wasmModule(t *testing.T, target compile.Target, f compile.Func, pages uint32, functions ...wasmFunc) ([]byte, map[string]wasmLowered) {
	t.Helper()
	m := &wasm.Module{Pages: pages}
	lowered := map[string]wasmLowered{}
	for _, fn := range functions {
		l, err := wasmLower(target, f, fn)
		if err != nil {
			t.Fatalf("%s: %v", fn.name, err)
		}
		if _, err := m.Add(l.function); err != nil {
			t.Fatalf("%s: %v\n%s", fn.name, err, l.listing)
		}
		lowered[fn.name] = l
	}
	module, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return module, lowered
}

// wasmTypeName is a word's Wasm type, as the runner names it.
func wasmTypeName(w abi.Word) string {
	switch {
	case w.Kind == abi.WordFloat && w.Bits == 32:
		return "f32"
	case w.Kind == abi.WordFloat:
		return "f64"
	case w.Bits == 64:
		return "i64"
	}
	return "i32"
}

// wasmCallOf makes a call of fn with the words of sig.
func wasmCallOf(name string, sig abi.Signature, args ...uint64) wasmCall {
	c := wasmCall{Func: name}
	for i, w := range sig.Params {
		c.Params = append(c.Params, wasmTypeName(w))
		c.Args = append(c.Args, strconv.FormatUint(args[i], 10))
	}
	for _, w := range sig.Results {
		c.Results = append(c.Results, wasmTypeName(w))
	}
	return c
}

// value parses a reply's result k.
func (r wasmCallReply) value(k int) (uint64, error) {
	if r.Error != "" {
		return 0, fmt.Errorf("%s", r.Error)
	}
	if k >= len(r.Results) {
		return 0, fmt.Errorf("%d results", len(r.Results))
	}
	return strconv.ParseUint(r.Results[k], 10, 64)
}
