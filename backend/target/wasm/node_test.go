package wasm

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"testing"
	"time"
)

// runScript reads a request on standard input and writes the reply on
// standard output, both JSON: which modules validate (with the compile
// error of those that do not), and the results of the cases, each in a
// fresh instance.
const runScript = `
import { readFileSync } from "node:fs";
const request = JSON.parse(readFileSync(0, "utf8"));
const bytes = request.modules.map((m) => Buffer.from(m, "base64"));
const valid = bytes.map((b) => WebAssembly.validate(b));
const errors = bytes.map((b) => { try { new WebAssembly.Module(b); return ""; } catch (e) { return String(e); } });
const text = (v) => (typeof v === "bigint" ? v.toString() : String(v));
const replies = (request.cases ?? []).map((c) => {
  try {
    const { exports } = new WebAssembly.Instance(new WebAssembly.Module(bytes[c.module]), {});
    const memory = () => Buffer.from(exports.memory.buffer);
    for (const w of c.writes ?? []) memory().set(Buffer.from(w.data, "base64"), w.at);
    const args = (c.args ?? []).map((a) => (a.type === "i64" ? BigInt(a.value) : Number(a.value)));
    let results = exports[c.func](...args);
    if (results === undefined) results = [];
    else if (!Array.isArray(results)) results = [results];
    return {
      results: results.map(text),
      reads: (c.reads ?? []).map((r) => memory().subarray(r.at, r.at + r.len).toString("base64")),
    };
  } catch (e) {
    return { error: String(e) };
  }
});
process.stdout.write(JSON.stringify({ valid, errors, replies }));
`

type nodeArg struct {
	Type  string `json:"type"` // i32, i64, f32 or f64
	Value string `json:"value"`
}

type nodeBytes struct {
	At   uint32 `json:"at"`
	Data []byte `json:"data"`
}

type nodeSpan struct {
	At  uint32 `json:"at"`
	Len uint32 `json:"len"`
}

// nodeCase is one call of an exported function, in a fresh instance.
type nodeCase struct {
	Module int         `json:"module"`
	Func   string      `json:"func"`
	Args   []nodeArg   `json:"args"`
	Writes []nodeBytes `json:"writes"`
	Reads  []nodeSpan  `json:"reads"`
}

// nodeReply is what a case gave: the results in decimal, the memory read
// back, or the error it threw.
type nodeReply struct {
	Results []string `json:"results"`
	Reads   [][]byte `json:"reads"`
	Error   string   `json:"error"`
}

// nodeRun validates every module with WebAssembly.validate and runs the
// cases, in one node process. It skips the test without node.
func nodeRun(t *testing.T, modules [][]byte, cases []nodeCase) (valid []bool, errors []string, replies []nodeReply) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node to run WebAssembly with")
	}
	in, err := json.Marshal(struct {
		Modules [][]byte   `json:"modules"`
		Cases   []nodeCase `json:"cases"`
	}{modules, cases})
	if err != nil {
		t.Fatal(err)
	}
	// A wrong module may loop.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, "--input-type=module", "-e", runScript)
	cmd.Stdin = bytes.NewReader(in)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node: %v\n%s", err, stderr.String())
	}
	var reply struct {
		Valid   []bool      `json:"valid"`
		Errors  []string    `json:"errors"`
		Replies []nodeReply `json:"replies"`
	}
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil {
		t.Fatalf("node replied %q: %v", out.String(), err)
	}
	if len(reply.Valid) != len(modules) || len(reply.Replies) != len(cases) {
		t.Fatalf("node gave %d validations and %d replies for %d modules and %d cases", len(reply.Valid), len(reply.Replies), len(modules), len(cases))
	}
	return reply.Valid, reply.Errors, reply.Replies
}

// nodeValidate fails the test unless node's WebAssembly.validate accepts
// every module.
func nodeValidate(t *testing.T, modules ...[]byte) {
	t.Helper()
	valid, errors, _ := nodeRun(t, modules, nil)
	for i, ok := range valid {
		if !ok {
			t.Errorf("module %d does not validate: %s", i, errors[i])
		}
	}
}
