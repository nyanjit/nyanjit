//go:build nyanjit_go_write_barrier && !nyanjit_no_goregister && ((linux && (amd64 || arm64)) || (darwin && arm64)) && go1.26 && !go1.28

package compile

import (
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/goregister"
)

// The write barrier's runtime protocol, verified for Go 1.26 and 1.27 on linux/amd64
// and linux/arm64, whose runtime assembly darwin/arm64 shares (runtime/mgc.go writeBarrier, runtime/asm_amd64.s and
// asm_arm64.s gcWriteBarrier, cmd/compile/internal/ssa/writebarrier.go). To
// support another Go release, check that its runtime keeps the protocol
// store_pointer.go describes (the flag word, gcWriteBarrier2's registers,
// clobbers and frames), measure the barrier's stack chain again
// (storePointerFrameCap), and widen this file's go1.N constraints and the
// negated ones of store_pointer_off.go together.

// runtimeWriteBarrier is the runtime's write-barrier flag. Its first byte is
// true while the GC marks; the compiler loads its first 32-bit word, which
// the padding keeps zero otherwise. The runtime marks it push-linknamed.
//
//go:linkname runtimeWriteBarrier runtime.writeBarrier
var runtimeWriteBarrier struct {
	enabled bool
	pad     [3]byte
	alignme uint64
}

// writeBarrierLowering reports that this build lowers OpStorePointer.
const writeBarrierLowering = true

// writeBarrierAddresses returns the address of runtime.writeBarrier and the
// entry of runtime.gcWriteBarrier2 in this process.
func writeBarrierAddresses() (flag, barrier uintptr, err error) {
	barrier, err = goregister.RuntimeEntry("runtime.gcWriteBarrier2")
	if err != nil {
		return 0, 0, err
	}
	return uintptr(unsafe.Pointer(&runtimeWriteBarrier)), barrier, nil
}
