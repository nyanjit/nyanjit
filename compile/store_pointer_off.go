//go:build !(nyanjit_go_write_barrier && !nyanjit_no_goregister && linux && (amd64 || arm64) && go1.27 && !go1.28)

package compile

// writeBarrierLowering reports that this build does not lower
// OpStorePointer (store_pointer_go127.go).
const writeBarrierLowering = false

func writeBarrierAddresses() (flag, barrier uintptr, err error) { return 0, 0, ErrUnsupported }
