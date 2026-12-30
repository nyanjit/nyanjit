//go:build (linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)) || (darwin && arm64)

package execution

import (
	"reflect"
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// securityReturnBytes returns native code that returns at once.
func securityReturnBytes() []byte {
	switch runtime.GOARCH {
	case "amd64", "386":
		return []byte{0xc3}
	case "arm64":
		return []byte{0xc0, 0x03, 0x5f, 0xd6}
	case "riscv64":
		return []byte{0x67, 0x80, 0, 0}
	case "loong64":
		return []byte{0x20, 0, 0, 0x4c}
	case "ppc64le":
		return []byte{0x20, 0, 0x80, 0x4e}
	}
	panic("unsupported test architecture")
}

// TestNativeWordsAreHostWords checks that a Signature from SignatureOf,
// whose int, uintptr and pointer words are NativeWidth, describes an entry
// on this host: NewCode accepts it, keeps it at the host's pointer width,
// and Func binds the function type it came from and calls it.
func TestNativeWordsAreHostWords(t *testing.T) {
	type fn = func(uintptr, int, *uint64) uint64
	sig, err := SignatureOf(reflect.TypeFor[fn]())
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range sig.Params {
		if w.Bits != abi.NativeWidth {
			t.Fatalf("SignatureOf gave %+v, want native words", sig.Params)
		}
	}
	c, err := NewCode(securityReturnBytes(), CodeOptions{ABI: abi.Go, Signature: sig}, nil)
	if err != nil {
		t.Fatalf("NewCode with native words: %v", err)
	}
	defer c.Close()
	for _, w := range c.options.Signature.Params {
		if w.Bits != pointerBits {
			t.Fatalf("kept words %+v, want %d-bit words", c.options.Signature.Params, pointerBits)
		}
	}
	var f fn
	if err := c.Func(&f); err != nil {
		t.Fatalf("Func: %v", err)
	}
	if runtime.GOARCH != "386" {
		// The entry returns at once: the result register is the first
		// argument register in Go's register ABI.
		if got := f(0x1234, -1, nil); got != 0x1234 {
			t.Fatalf("f returned %#x", got)
		}
	}
	// A 64-bit word where the type has an int is still a mismatch on a
	// 32-bit host, and a match on a 64-bit one.
	wide := sig.Clone()
	wide.Params[1] = abi.Word{Kind: abi.WordSigned, Bits: 64}
	err = checkFuncType(reflect.TypeFor[fn](), CodeOptions{ABI: abi.Go, Signature: wide})
	if (pointerBits == 64) != (err == nil) {
		t.Fatalf("int against a 64-bit WordSigned on a %d-bit host: %v", pointerBits, err)
	}
}
