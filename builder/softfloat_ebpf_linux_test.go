package builder

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
)

var updateEBPFSoftfloat = flag.Bool("update", false, "rewrite the softfloat_functions.bin of backend/target/ebpf and backend/target/wasm")

// ebpfSoftfloatFile holds the recipes lowered for eBPF, which ebpf.Link
// adds to the programs that call them.
const ebpfSoftfloatFile = "../backend/target/ebpf/softfloat_functions.bin"

// ebpfSoftfloatName is f's function name, as compile's softfloat pass
// calls it (compile/ebpf_softfloat.go).
func ebpfSoftfloatName(f softFunc) string {
	const prefix = "__nyanjit_softfloat_"
	switch f.op {
	case softCompare:
		return fmt.Sprintf("%scompare%d_%d", prefix, f.cond, f.from)
	case softConvert:
		return fmt.Sprintf("%sconvert%dto%d", prefix, f.from, f.to)
	case softFromSigned, softFromUnsigned, softToSigned, softToUnsigned:
		names := map[softOp]string{softFromSigned: "fromsigned", softFromUnsigned: "fromunsigned", softToSigned: "tosigned", softToUnsigned: "tounsigned"}
		return fmt.Sprintf("%s%s%dto%d", prefix, names[f.op], f.from, f.to)
	}
	names := map[softOp]string{softAdd: "add", softSub: "sub", softMul: "mul", softDiv: "div", softSqrt: "sqrt", softFMA: "fma", softMin: "min", softMax: "max"}
	return fmt.Sprintf("%s%s%d", prefix, names[f.op], f.from)
}

// ebpfSoftfloatFunctions lowers every recipe for eBPF in
// softfloat_functions.bin's format (backend/target/ebpf/softfloat.go).
func ebpfSoftfloatFunctions(t *testing.T) []byte {
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "ebpf", Tier: compile.TierOptimized})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 512}}
	var out bytes.Buffer
	functions := softFuncs()
	binary.Write(&out, binary.LittleEndian, uint32(len(functions)))
	for _, sf := range functions {
		p, err := softfloatRecipe(t, sf).Finish()
		if err != nil {
			t.Fatal(err)
		}
		u, err := compile.Lower(target, p, f)
		if err != nil {
			t.Fatalf("%v: %v", sf, err)
		}
		tpl, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		if len(tpl.Relocations()) != 0 {
			t.Fatalf("%v: a softfloat function has relocations: %v", sf, tpl.Relocations())
		}
		code, err := tpl.Bytes(nil)
		if err != nil {
			t.Fatal(err)
		}
		name := ebpfSoftfloatName(sf)
		binary.Write(&out, binary.LittleEndian, uint16(len(name)))
		out.WriteString(name)
		binary.Write(&out, binary.LittleEndian, uint16(u.Report().StackBytes()))
		binary.Write(&out, binary.LittleEndian, uint32(len(code)))
		out.Write(code)
	}
	return out.Bytes()
}

// TestEBPFSoftfloatFunctions checks that softfloat_functions.bin holds the
// recipes as NyanJIT lowers them for eBPF today; -update rewrites it. The
// functions themselves are run against irinterp in compile's eBPF tests.
func TestEBPFSoftfloatFunctions(t *testing.T) {
	want := ebpfSoftfloatFunctions(t)
	if *updateEBPFSoftfloat {
		if err := os.WriteFile(ebpfSoftfloatFile, want, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote %d bytes", len(want))
		return
	}
	got, err := os.ReadFile(ebpfSoftfloatFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s is stale: go test ./builder -run TestEBPFSoftfloatFunctions -update", ebpfSoftfloatFile)
	}
}
