package compile_test

import (
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
)

// Probe the runtime, since a dependency can supply C calls even in a
// nyanjit_no_fakecgo build. The probe is never executed.
func requireForeign(t *testing.T) {
	t.Helper()
	c, err := execution.NewCode([]byte{0, 0, 0, 0}, execution.CodeOptions{ABI: abi.C, Foreign: true}, nil)
	if errors.Is(err, execution.ErrUnsupported) {
		t.Skip("no C-call provider")
	}
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
