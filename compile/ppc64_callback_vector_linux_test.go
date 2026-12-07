//go:build linux && ppc64le

package compile_test

import (
	"bytes"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
)

// TestPPC64ForeignCallbackPreservesVector checks the dependency's C-to-Go
// boundary independently of the compiler's C-entry saves. Go may clobber V20;
// ELFv2 C callers require the entire register to survive a callback.
func TestPPC64ForeignCallbackPreservesVector(t *testing.T) {
	memory, err := execution.Scratch(48)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.FreeScratch(memory)
	clear(memory)
	for i := range 16 {
		memory[i] = byte(i + 1)
	}
	// This Go-ABI leaf deliberately destroys V20, which Go does not preserve.
	clobber, err := execution.NewCode(ppcNativeCode(t,
		ppc64.Instruction{Op: ppc64.Addi, A: 11},
		ppc64.Instruction{Op: ppc64.Lvx, A: 20, B: 3, C: 11},
		ppc64.Instruction{Op: ppc64.Addi, A: 3},
		ppc64.Instruction{Op: ppc64.Blr},
	), execution.CodeOptions{ABI: abi.Go, Signature: nativeSignature(1)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clobber.Close()
	var callbackErr error
	callback, err := execution.RegisterForeignCallback(func(x uint64) uint64 {
		_, callbackErr = clobber.Call(execution.Words(&memory[32])...)
		return x + 1
	})
	if err != nil {
		t.Fatal(err)
	}
	// C f(callback, memory): keep memory[0:16] in V20 across callback(7),
	// then expose V20 at memory[16:32]. Preserve our own caller's V20 and LR.
	// The 256-byte frame leaves the outgoing linkage and parameter homes free.
	body := ppcNativeCode(t,
		ppc64.Instruction{Op: ppc64.Mflr, A: 0},
		ppc64.Instruction{Op: ppc64.Std, A: 0, B: 1, Imm: 16},
		ppc64.Instruction{Op: ppc64.Stdu, A: 1, B: 1, Imm: -256},
		ppc64.Instruction{Op: ppc64.Addi, A: 11, Imm: 128},
		ppc64.Instruction{Op: ppc64.Stvx, A: 20, B: 1, C: 11},
		ppc64.Instruction{Op: ppc64.Std, A: 4, B: 1, Imm: 160},
		ppc64.Instruction{Op: ppc64.Addi, A: 11},
		ppc64.Instruction{Op: ppc64.Lvx, A: 20, B: 4, C: 11},
		ppc64.Instruction{Op: ppc64.Or, A: 12, B: 3, C: 3},
		ppc64.Instruction{Op: ppc64.Mtctr, A: 12},
		ppc64.Instruction{Op: ppc64.Addi, A: 3, Imm: 7},
		ppc64.Instruction{Op: ppc64.Bctrl},
		ppc64.Instruction{Op: ppc64.Ld, A: 4, B: 1, Imm: 160},
		ppc64.Instruction{Op: ppc64.Addi, A: 11, Imm: 16},
		ppc64.Instruction{Op: ppc64.Stvx, A: 20, B: 4, C: 11},
		ppc64.Instruction{Op: ppc64.Addi, A: 11, Imm: 128},
		ppc64.Instruction{Op: ppc64.Lvx, A: 20, B: 1, C: 11},
		ppc64.Instruction{Op: ppc64.Ld, A: 0, B: 1, Imm: 272},
		ppc64.Instruction{Op: ppc64.Mtlr, A: 0},
		ppc64.Instruction{Op: ppc64.Addi, A: 1, B: 1, Imm: 256},
		ppc64.Instruction{Op: ppc64.Blr},
	)
	mapped, err := execution.Map(body)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.Unmap(mapped)
	for range 4 {
		clear(memory[16:32])
		args := append([]uintptr{callback}, execution.Words(&memory[0])...)
		got := execution.CallForeign(execution.Entry(mapped), args)
		if got != 8 || callbackErr != nil {
			t.Fatalf("callback = %d, %v; want 8", got, callbackErr)
		}
		if !bytes.Equal(memory[:16], memory[16:32]) {
			t.Fatalf("C nonvolatile V20 changed: %x != %x", memory[16:32], memory[:16])
		}
	}
}
