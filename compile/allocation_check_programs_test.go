//go:build nyanjit_alloc_check

package compile_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/instrument/irconform"
)

// The checker must accept these conformance programs. Each one exercises a
// model rule that a planted fault or a false finding once showed was needed:
// definition writes, widths, physical reads, entry homes and target aliases.
func TestAllocationCheckerConformancePrograms(t *testing.T) {
	tests := []struct{ name, arch, program string }{
		{"definition", "arm64", "control/vector-label-and-var"},
		{"width", "arm64", "params/float-merge-64"},
		{"physical-read", "amd64", "integer/OpSelect-8"},
		{"entry-home", "arm64", "control/prefetch-0"},
		{"i386-mask-alias", "386", "integer/OpAdd-8"},
		{"ppc-rotate-alias", "ppc64le", "shift/OpRotateLeft-8-1"},
		{"i386-atomic-high", "386", "memory/atomic-OpAtomicLoad-64-0"},
		{"ppc-extract-alias", "ppc64le", "control/vector-label-and-var"},
		{"ppc-count-alias", "ppc64le", "integer/OpOnesCount-8-live"},
	}
	cases := irconform.Cases()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			for _, c := range cases {
				if c.Name == test.program {
					p, err := c.Build()
					if err != nil {
						t.Fatal(err)
					}
					if len(c.Signature.Params) != 0 || len(c.Signature.Results) != 0 {
						if p, err = withSignature(p, c.Signature); err != nil {
							t.Fatal(err)
						}
					}
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: test.arch})
					if err != nil {
						t.Fatal(err)
					}
					_, err = compile.Lower(target, p, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 16384}})
					if err != nil {
						t.Fatal(err)
					}
					return
				}
			}
			t.Fatal("missing conformance program", test.program)
		})
	}
}
