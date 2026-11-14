package scenariofuzz

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

type scenarioCorpusRecord struct {
	Format   string
	Schema   int
	Producer string
	Function int
	Attempt  int
	Target   compile.TargetSpec
	Func     compile.Func
	Program  *ir.Program
}
type scenarioNamedInstruction struct {
	*ir.Instruction
	OpName string `json:"Op"`
}

func loadScenarioCorpus(path string) ([]scenarioCorpusRecord, error) {
	file, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer file.Close()
	z, e := gzip.NewReader(file)
	if e != nil {
		return nil, e
	}
	defer z.Close()
	decoder := json.NewDecoder(z)
	opcodes := map[string]ir.Opcode{}
	for i := 0; i < 256; i++ {
		opcodes[ir.Opcode(i).String()] = ir.Opcode(i)
	}
	var records []scenarioCorpusRecord
	for {
		var raw struct {
			Format   string
			Schema   int
			Producer string
			Function int
			Attempt  int
			Target   compile.TargetSpec
			Func     compile.Func
			Program  struct {
				*ir.Program
				Instructions []scenarioNamedInstruction
			}
		}
		e = decoder.Decode(&raw)
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, e
		}
		if raw.Format != "nyanjit-wao-lower" || raw.Schema != 1 {
			return nil, fmt.Errorf("unsupported corpus format %q schema%d", raw.Format, raw.Schema)
		}
		if raw.Program.Program == nil {
			return nil, fmt.Errorf("missing program")
		}
		p := raw.Program.Program
		p.Instructions = make([]ir.Instruction, len(raw.Program.Instructions))
		for i, x := range raw.Program.Instructions {
			op, ok := opcodes[x.OpName]
			if !ok {
				return nil, fmt.Errorf("unknown symbolic opcode %q", x.OpName)
			}
			if x.Instruction == nil {
				return nil, fmt.Errorf("instruction%d has no fields", i)
			}
			p.Instructions[i] = *x.Instruction
			p.Instructions[i].Op = op
		}
		records = append(records, scenarioCorpusRecord{raw.Format, raw.Schema, raw.Producer, raw.Function, raw.Attempt, raw.Target, raw.Func, p})
	}
	return records, nil
}
