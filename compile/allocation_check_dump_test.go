//go:build nyanjit_alloc_check

package compile

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

func TestAllocationCheckerDump(t *testing.T) {
	path := os.Getenv("NYANJIT_ALLOC_CHECK_DUMP")
	if path == "" {
		t.Skip("NYANJIT_ALLOC_CHECK_DUMP unset")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var p ir.Program
	if e = json.Unmarshal(raw, &p); e != nil {
		t.Fatal(e)
	}
	tg, e := NewTarget(TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Level: "x86-64-v1"}})
	if e != nil {
		t.Fatal(e)
	}
	_, e = Lower(tg, &p, Func{ABI: abi.C, Context: ContextExternal, Stack: StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 60000}})
	t.Logf("instructions=%d Vars=%d diagnostic=%v", len(p.Instructions), len(p.Variables), e)
	if e != nil {
		t.Fatal(e)
	}
}
