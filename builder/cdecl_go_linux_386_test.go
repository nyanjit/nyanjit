//go:build linux && 386

package builder_test

import (
	"testing"

	"github.com/moriyoshi/nyanjit/builder"
)

// Test386CallGoSubwordRules records Go and C calls with adjacent narrow
// arguments: the Builder accepts both, since lowering packs a Go call's
// words as Go's ABI0 does.
func Test386CallGoSubwordRules(t *testing.T) {
	for _, bits := range [][]uint8{{8, 16, 8, 32}, {8, 8}, {16, 16}, {16, 8}, {32, 8, 16}, {8}, {16}, {8, 32, 16}, {16, 64, 8}} {
		for _, goCall := range []bool{true, false} {
			b := builder.NewBuilder()
			target, err := b.ConstNative(1)
			if err != nil {
				t.Fatal(err)
			}
			args := make([]builder.Value, len(bits))
			for i, w := range bits {
				args[i], err = b.ConstBits(w, 1)
				if err != nil {
					t.Fatal(err)
				}
			}
			if goCall {
				_, err = b.CallGo(target, args...)
			} else {
				_, err = b.CallC(target, args...)
			}
			if err != nil {
				t.Fatalf("goCall%v args%v: %v", goCall, bits, err)
			}
		}
	}
}
