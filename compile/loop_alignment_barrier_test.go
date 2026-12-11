//go:build nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.26 && !go1.28

package compile_test

import (
	"github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/builder"
)

// The write barrier's slow path, in the baseline engine and the SSA
// pipeline, jumps back to its store: with the other constructs, its rejoin
// label is not a loop header while a real loop in the function is.
func init() {
	coldKinds = append(coldKinds, coldKind{name: "write-barrier", managed: true, add: func(b *nyanjit.Builder, x, y nyanjit.Value, av builder.Var) {
		b.StorePointer(x, y)
	}})
}
