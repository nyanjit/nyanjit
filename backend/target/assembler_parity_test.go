package target_test

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/target/amd64"
	"github.com/nyanjit/nyanjit/backend/target/arm64"
	"github.com/nyanjit/nyanjit/backend/target/ebpf"
	"github.com/nyanjit/nyanjit/backend/target/i386"
	"github.com/nyanjit/nyanjit/backend/target/loong64"
	"github.com/nyanjit/nyanjit/backend/target/ppc64"
	"github.com/nyanjit/nyanjit/backend/target/riscv64"
)

// Every target keeps listing production off the byte assembler's API.
// Exercise the shared contract without requiring identical target constructors.
func TestAssemblerParity(t *testing.T) {
	type code interface {
		Bytes() []byte
		AssembledSize() int
		Reset()
	}
	type listing interface {
		Text() string
		AssembledSize() int
	}
	type pair struct {
		b code
		x listing
	}
	const stack = abi.StackPlatform
	targets := map[string]pair{
		"amd64":   {amd64.NewByteAssembler(stack, 0), amd64.NewTextAssembler(stack, 0)},
		"arm64":   {arm64.NewByteAssembler(stack, 0), arm64.NewTextAssembler(stack, 0)},
		"i386":    {i386.NewByteAssembler(stack), i386.NewTextAssembler(stack)},
		"loong64": {loong64.NewByteAssembler(stack, 0), loong64.NewTextAssembler(stack, 0)},
		"ppc64":   {ppc64.NewByteAssembler(), ppc64.NewTextAssembler()},
		"riscv64": {riscv64.NewByteAssembler(stack, 0), riscv64.NewTextAssembler(stack, 0)},
		"ebpf":    {ebpf.NewByteAssembler(stack, 0), ebpf.NewTextAssembler(stack, 0)},
	}
	for _, target := range formTargets(t) {
		if _, ok := targets[target.dir]; !ok {
			t.Errorf("missing assembler pair for %s", target.dir)
		}
	}
	for name, p := range targets {
		t.Run(name, func(t *testing.T) {
			if _, ok := p.b.(interface{ Text() string }); ok {
				t.Error("byte assembler exposes Text")
			}
			for _, a := range []any{p.b, p.x} {
				switch v := a.(type) {
				case interface{ Ret() }:
					v.Ret()
				case interface{ Visit(ppc64.Instruction) error }:
					if err := v.Visit(ppc64.Instruction{Op: ppc64.Blr}); err != nil {
						t.Fatal(err)
					}
				default:
					t.Fatalf("%T cannot emit a return", a)
				}
			}
			n := len(p.b.Bytes())
			if n == 0 || p.b.AssembledSize() != n || p.x.AssembledSize() != n || strings.TrimSpace(p.x.Text()) == "" {
				t.Errorf("return: %d bytes, byte size %d, listing size %d, text %q", n, p.b.AssembledSize(), p.x.AssembledSize(), p.x.Text())
			}
			p.b.Reset()
			if len(p.b.Bytes()) != 0 || p.b.AssembledSize() != 0 {
				t.Error("reset retained code")
			}
		})
	}
}
