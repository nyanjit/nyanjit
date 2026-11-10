package instrument_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestOptionalPassLayering(t *testing.T) {
	root := moduleRoot(t)
	gotool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("the go command is not available")
	}
	for _, pkg := range []string{"compile", "opt"} {
		for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"} {
			cmd := exec.Command(gotool, "list", "-deps", "-f", "{{.ImportPath}} {{len .GoFiles}}", "./"+pkg)
			cmd.Dir = root
			cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+arch, "CGO_ENABLED=0", "GOFLAGS=")
			data, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("linux/%s %s: %v\n%s", arch, pkg, err, data)
			}
			forbidden := module + "/opt"
			if pkg == "opt" {
				forbidden = module + "/compile"
			}
			checked := false
			for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
				fields := strings.Fields(line)
				if len(fields) != 2 {
					t.Fatalf("unexpected go list row %q", line)
				}
				if fields[0] == module+"/"+pkg && fields[1] != "0" {
					checked = true
				}
				if fields[0] == forbidden || strings.HasPrefix(fields[0], forbidden+"/") {
					t.Errorf("linux/%s: %s transitively imports %s", arch, pkg, fields[0])
				}
			}
			if !checked {
				t.Fatalf("linux/%s: no production files checked for %s", arch, pkg)
			}
		}
	}
}
