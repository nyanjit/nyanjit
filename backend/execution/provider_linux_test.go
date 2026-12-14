//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package execution

import (
	"debug/elf"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Exercise the linker's choice of provider in a real downstream binary.
// Only this disposable module has a purego dependency.
func TestCgoProviderCoexistence(t *testing.T) {
	if testing.Short() {
		t.Skip("builds downstream binaries")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip(err)
	}
	host, err := elf.Open(goTool)
	if err != nil {
		t.Skip(err)
	}
	defer host.Close()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	guest, err := elf.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer guest.Close()
	if host.Machine != guest.Machine {
		t.Skip("requires native Go toolchain")
	}
	dir := t.TempDir()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	write := func(file, content string) {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", fmt.Sprintf(`module probe
go 1.26.0
require github.com/nyanjit/nyanjit/backend v0.0.0
require github.com/ebitengine/purego v0.12.0-alpha.2
replace github.com/nyanjit/nyanjit/backend => %q
`, root))
	probe := func(tag, provider string, conflict bool) {
		t.Helper()
		write("main.go", `package main
import (
 "errors"
 e "github.com/nyanjit/nyanjit/backend/execution"
 `+provider+`
)
func main(){
 pc,err:=e.RegisterForeignCallback(func()uintptr{return 42})
 if `+fmt.Sprint(provider == "")+` {
 if !errors.Is(err,e.ErrUnsupported){panic("callback accepted without provider")}
 defer func(){if !errors.Is(recover().(error),e.ErrUnsupported){panic("wrong error")}}()
 e.CallForeign(1,nil)
 panic("missing panic")
 }
 if err!=nil||e.CallForeign(pc,nil)!=42{panic("callback failed")}
}
`)
		cmd := exec.Command("go", "build", "-buildmode=exe", "-mod=mod", "-tags="+tag, "-o", "probe", ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if conflict {
			if err == nil || !strings.Contains(string(out), "duplicated definition") || !strings.Contains(string(out), "_cgo_") {
				t.Fatalf("expected provider conflict: %v %s", err, out)
			}
			return
		}
		if err != nil {
			t.Fatalf("%v %s", err, out)
		}
		path := filepath.Join(dir, "probe")
		if provider == "" {
			binary, err := elf.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer binary.Close()
			for _, prog := range binary.Progs {
				if prog.Type == elf.PT_INTERP || prog.Type == elf.PT_DYNAMIC {
					t.Fatalf("provider-free executable has %s", prog.Type)
				}
			}
		}
		if out, err := exec.Command(path).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
	}
	const provider = `_ "github.com/ebitengine/purego"`
	probe("", provider, true)
	probe("nyanjit_no_fakecgo", provider, false)
	probe("nyanjit_no_fakecgo", "", false)
}
