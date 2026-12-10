package foreign

import (
	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
)

// Wrap returns a C function that calls fn and saves and restores the
// callee-saved registers fn's effect declares clobbered, the frame pointer,
// g and the workspace register included, so generated code in any context
// can call it with the conventional C effect; Lower rejects, in every
// context, a call whose effect clobbers a register it relies on (the stack,
// thread and global pointers, g, the frame pointer and the registers
// lowering reserves). Wrap returns backend.ErrInvalidFunction when fn's
// effect clobbers the stack pointer or a thread or global pointer, which no
// wrapper can restore. The returned Code holds the wrapper: keep it open
// while generated code can call it.
//
// The wrapper is generated for fn: a frame that saves exactly the declared
// registers the C convention preserves, the call of fn with the argument
// registers untouched (on 386 the argument words copied to the frame's
// outgoing area, where fn finds them as cdecl puts them), the restores and a
// return with fn's results untouched. An fn whose effect, if any, declares
// only registers a C call clobbers anyway gets a wrapper that jumps to it.
// On ppc64le an effect that clobbers VRSAVE also returns
// backend.ErrInvalidFunction: no machine operation saves it. The returned
// ForeignFunc has fn's Signature and the conservative C effect; on 386,
// where Call is unsupported, call the Code's EntryAddress with CallC. Wrap
// returns execution.ErrUnsupported outside Linux on 386, amd64, arm64,
// riscv64, loong64 and ppc64le.
func Wrap(fn ForeignFunc) (ForeignFunc, *execution.Code, error) {
	if fn.address == 0 {
		return ForeignFunc{}, nil, backend.ErrInvalidFunction
	}
	if !wrapSupported {
		return ForeignFunc{}, nil, execution.ErrUnsupported
	}
	body, frame, err := wrapCode(fn)
	if err != nil {
		return ForeignFunc{}, nil, err
	}
	code, err := execution.NewCode(body, execution.CodeOptions{ABI: abi.C, Signature: fn.sig.Clone(), Foreign: true, StackBytes: frame}, nil)
	if err != nil {
		return ForeignFunc{}, nil, err
	}
	entry, err := code.EntryAddress()
	if err != nil {
		code.Close()
		return ForeignFunc{}, nil, err
	}
	return ForeignFunc{address: entry, sig: fn.sig.Clone()}, code, nil
}
