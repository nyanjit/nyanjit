package varfuzz

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// TestEBPFInterpreterCopy keeps varfuzz's copy of the eBPF test interpreter
// identical to backend/target/ebpf/vm_test.go.
func TestEBPFInterpreterCopy(t *testing.T) {
	original, err := os.ReadFile("../../backend/target/ebpf/vm_test.go")
	if err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile("ebpf_vm_copy_test.go")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(string(original), "package ebpf", "// Code copied from backend/target/ebpf/vm_test.go; TestEBPFInterpreterCopy\n// keeps it identical. DO NOT EDIT.\n\npackage varfuzz", 1)
	if string(copied) != want {
		t.Fatal("compile/varfuzz/ebpf_vm_copy_test.go differs from backend/target/ebpf/vm_test.go: copy it again")
	}
}

// ebpfLink lowers the entry and the call leaves for eBPF and links them into
// one image, the entry first.
func ebpfLink(t *testing.T, target compile.Target, f compile.Func, entry *ir.SealedProgram, leaves bool) ([]byte, string, error) {
	t.Helper()
	programs := []*ir.SealedProgram{entry}
	names := []string{"entry"}
	if leaves {
		for arity := 1; arity <= 3; arity++ {
			p, err := nativeLeafProgram(arity)
			if err != nil {
				t.Fatal(err)
			}
			programs, names = append(programs, p), append(names, fmt.Sprintf("leaf%d", arity))
		}
	}
	const base = 0x10000
	var image []byte
	var relocations []machine.Relocation
	starts := map[string]uint64{}
	listing := ""
	for i, p := range programs {
		u, err := compile.Lower(target, p, f)
		if err != nil {
			return nil, "", err
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		// Placeholder values for the lddw symbols; the link below patches
		// them, and direct calls keep their zero imm until then.
		placeholders := map[string]uint64{}
		for _, r := range tpl.Relocations() {
			placeholders[r.Symbol] = 1
		}
		code, err := tpl.Bytes(placeholders)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			listing, _ = u.Listing()
		}
		starts[names[i]] = base + uint64(len(image))
		for _, r := range tpl.Relocations() {
			r.Offset += len(image)
			relocations = append(relocations, r)
		}
		image = append(image, code...)
	}
	used := map[string]uint64{}
	for _, r := range relocations {
		used[r.Symbol] = starts[r.Symbol]
	}
	linked, err := machine.LinkRelocationsAt(image, relocations, used, base)
	if err != nil {
		t.Fatal(err)
	}
	return linked, listing, nil
}

// TestEBPFIntegerSweep lowers random integer programs, with and without
// calls, for eBPF, runs them in the test interpreter and compares with the
// Program interpreter.
func TestEBPFIntegerSweep(t *testing.T) {
	count := 400
	if testing.Short() {
		count = 60
	}
	if s := os.Getenv("NYANJIT_VAR_SWEEP"); s != "" {
		v, e := strconv.Atoi(s)
		if e != nil || v < 1 {
			t.Fatal("invalid NYANJIT_VAR_SWEEP")
		}
		count = v
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
	for _, calls := range []bool{false, true} {
		accepted, limits, failures := 0, 0, 0
		for index := int64(0); accepted < count; index++ {
			p := generateBytes(sweepBytes(uint64(index)), index, false, calls)
			params := [3]uint64{uint64(index) * 0x8123456789abcdef, uint64(uint32(index)), uint64(index) ^ 0x88776655}
			want, bad := Interpret(p, params)
			if bad != "" {
				continue
			}
			accepted++
			b, src, why := Emit(p, &Targets{symbolic: true})
			if why != "" {
				t.Fatalf("emit %s", why)
			}
			prog, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			code, listing, err := ebpfLink(t, target, f, prog, calls)
			if err != nil {
				if errors.Is(err, compile.ErrBackendLimit) {
					limits++
					continue
				}
				t.Fatalf("calls %v seed%d lower: %v\n%s", calls, index, err, src)
			}
			got, err := runVM(code, 0, [5]uint64{params[0], params[1], params[2]}, nil, 1<<22)
			if err != nil || got != want {
				failures++
				if failures <= 5 {
					t.Errorf("calls %v seed%d: got %#x want %#x err %v\n%s\n%s", calls, index, got, want, err, src, listing)
				}
			}
		}
		t.Logf("eBPF integer programs (calls %v) %d, over limits %d, failures %d", calls, accepted, limits, failures)
		if failures > 0 {
			t.Fatalf("%d of %d failed", failures, accepted)
		}
	}
}
