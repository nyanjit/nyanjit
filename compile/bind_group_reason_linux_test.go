//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile

import (
	"errors"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/builder"
)

// TestBindGroupSaysWhy checks that BindGroup's ErrInvalidCodeOptions names
// the member and the reason: a template that is not ContextGoManaged, or,
// in a build without split prologues, a Go-managed one without them.
func TestBindGroupSaysWhy(t *testing.T) {
	template := func(f Func) *execution.Template {
		b := builder.NewBuilder()
		x := must(b.Param())
		mustDo(b.Return(must(b.Add(x, must(b.Const(1))))))
		p, err := b.Finish()
		if err != nil {
			t.Fatal(err)
		}
		u, err := lowerUnit(p, TargetSpec{}, f)
		if err != nil {
			t.Fatal(err)
		}
		tp, err := u.Template()
		if err != nil {
			t.Fatal(err)
		}
		return tp
	}
	stack := StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 640}
	native := template(Func{ABI: abi.Go, Stack: stack})
	managed := template(Func{ABI: abi.Go, Context: ContextGoManaged, AssumePointerFree: true, Stack: stack})
	cases := map[string]struct {
		member execution.Member
		want   string
	}{
		"native": {execution.Member{Name: "leaf", Template: native}, `BindGroup member 1 ("leaf") is not a ContextGoManaged template`},
	}
	if !splitPrologues {
		cases["managed"] = struct {
			member execution.Member
			want   string
		}{execution.Member{Name: "f", Template: managed}, `BindGroup member 0 ("f") has no split prologue: this build gives Go-managed functions none (they need Go 1.26 or 1.27`}
	}
	for name, c := range cases {
		members := []execution.Member{{Name: "first", Template: managed}, c.member}
		if !splitPrologues {
			// Every Go-managed member lacks a split prologue.
			members = members[1:]
		}
		codes, err := execution.BindGroup(members, nil)
		if err == nil {
			for _, code := range codes {
				code.Close()
			}
			t.Errorf("%s: accepted", name)
			continue
		}
		if !splitPrologues && name == "native" {
			c.want = `BindGroup member 0 ("leaf") is not a ContextGoManaged template`
		}
		if !errors.Is(err, execution.ErrInvalidCodeOptions) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want ErrInvalidCodeOptions saying %q", name, err, c.want)
		}
	}
}
