package scenariofuzz

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/ir"
)

func TestScenarioCorpusSymbolicFormat(t *testing.T) {
	for _, test := range []struct {
		name, opcode string
		schema       int
		valid        bool
	}{{"symbolic", "OpConst", 1, true}, {"unknown-opcode", "OpNotAnOperation", 1, false}, {"unknown-schema", "OpConst", 2, false}} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "one.jsonl.gz")
			f, e := os.Create(path)
			if e != nil {
				t.Fatal(e)
			}
			z := gzip.NewWriter(f)
			row := map[string]any{"Format": "nyanjit-wao-lower", "Schema": test.schema, "Program": map[string]any{"Instructions": []any{map[string]any{"Op": test.opcode, "Bits": 64, "Imm": 7}}, "Result": 0}}
			if e = json.NewEncoder(z).Encode(row); e != nil {
				t.Fatal(e)
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			if e = f.Close(); e != nil {
				t.Fatal(e)
			}
			rows, e := loadScenarioCorpus(path)
			if test.valid {
				if e != nil || len(rows) != 1 || len(rows[0].Program.Instructions) != 1 || rows[0].Program.Instructions[0].Op != ir.OpConst {
					t.Fatalf("symbolic decode rows%d err%v", len(rows), e)
				}
			} else if e == nil || !strings.Contains(e.Error(), "unsupported") && !strings.Contains(e.Error(), "unknown symbolic") {
				t.Fatalf("bad format accepted: %v", e)
			}
		})
	}
}
