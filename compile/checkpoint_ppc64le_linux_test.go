//go:build linux && ppc64le

package compile_test

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	targetppc64 "github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/ir"
)

// ppcRaw assembles native ppc64le code: instructions, and raw words for
// those the target does not describe.
type ppcRaw struct {
	t *testing.T
	a *targetppc64.ByteAssembler
}

func (p ppcRaw) i(ins targetppc64.Instruction) {
	p.t.Helper()
	if err := p.a.Visit(ins); err != nil {
		p.t.Fatalf("%+v: %v", ins, err)
	}
}

func (p ppcRaw) word(w uint32) {
	p.t.Helper()
	if err := p.a.Data(binary.LittleEndian.AppendUint32(nil, w)); err != nil {
		p.t.Fatal(err)
	}
}

// mfspr r11, VRSAVE and mtspr VRSAVE, r11.
const (
	rawMfVRSAVE11 = 0x7d6042a6
	rawMtVRSAVE11 = 0x7d6043a6
)

func (p ppcRaw) code() []byte {
	p.t.Helper()
	mem, err := execution.Map(p.a.Bytes())
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { execution.Unmap(mem) })
	return mem
}

type ppcI = targetppc64.Instruction

// TestCheckpointPPC64NonvolatileState resumes a Checkpoint past a native
// frame that changes CR2, V20 and VRSAVE without restoring them, as C code
// that a Resume skips may. The native caller of the checkpointing function
// set them before the call and must find its values after it.
func TestCheckpointPPC64NonvolatileState(t *testing.T) {
	scratch, err := execution.Scratch(4096)
	if err != nil {
		t.Fatal(err)
	}
	defer execution.FreeScratch(scratch)
	base := uintptr(unsafe.Pointer(unsafe.SliceData(scratch)))
	// mem: V20's pattern at 0, V20 after the call at 16, VRSAVE's pattern
	// at 32 and VRSAVE after the call at 40, f's result at 48; the
	// clobbering V20 at 64.
	mem := scratch[:128]
	for k := range 16 {
		mem[k] = byte(0xa0 + k)
		mem[64+k] = 0xee
	}
	binary.LittleEndian.PutUint64(mem[32:], 0x5a5a1234)

	// clobber(record, value, resumer, junk) loads V20 from junk, sets CR2 to
	// 0101 and VRSAVE to 0x1111, then jumps to resumer(record, value).
	c := ppcRaw{t, targetppc64.NewByteAssembler()}
	c.i(ppcI{Op: targetppc64.Lvx, A: 20, B: 0, C: 6})
	c.i(ppcI{Op: targetppc64.Addis, A: 11, B: 0, Imm: 0x0050})
	c.i(ppcI{Op: targetppc64.Mtcrf, A: 11, Imm: 0x20})
	c.i(ppcI{Op: targetppc64.Addi, A: 11, B: 0, Imm: 0x1111})
	c.word(rawMtVRSAVE11)
	c.i(ppcI{Op: targetppc64.Or, A: 12, B: 5, C: 5})
	c.i(ppcI{Op: targetppc64.Mtctr, A: 12})
	c.i(ppcI{Op: targetppc64.Bctr})
	clobber := uintptr(unsafe.Pointer(unsafe.SliceData(c.code())))

	// caller(f, mem) saves its own CR, V20, VRSAVE and R31, sets CR2 to
	// 1010, V20 and VRSAVE to mem's patterns, calls f, stores what it finds
	// in mem and returns CR.
	r := ppcRaw{t, targetppc64.NewByteAssembler()}
	r.i(ppcI{Op: targetppc64.Mflr, A: 0})
	r.i(ppcI{Op: targetppc64.Std, A: 0, B: 1, Imm: 16})
	r.i(ppcI{Op: targetppc64.Stdu, A: 1, B: 1, Imm: -96})
	r.i(ppcI{Op: targetppc64.Std, A: 31, B: 1, Imm: 40})
	r.i(ppcI{Op: targetppc64.Mfcr, A: 0})
	r.i(ppcI{Op: targetppc64.Std, A: 0, B: 1, Imm: 48})
	r.i(ppcI{Op: targetppc64.Addi, A: 11, B: 0, Imm: 64})
	r.i(ppcI{Op: targetppc64.Stvx, A: 20, B: 1, C: 11})
	r.word(rawMfVRSAVE11)
	r.i(ppcI{Op: targetppc64.Std, A: 11, B: 1, Imm: 56})
	r.i(ppcI{Op: targetppc64.Or, A: 31, B: 4, C: 4})
	r.i(ppcI{Op: targetppc64.Lvx, A: 20, B: 0, C: 31})
	r.i(ppcI{Op: targetppc64.Addis, A: 11, B: 0, Imm: 0x00a0})
	r.i(ppcI{Op: targetppc64.Mtcrf, A: 11, Imm: 0x20})
	r.i(ppcI{Op: targetppc64.Ld, A: 11, B: 31, Imm: 32})
	r.word(rawMtVRSAVE11)
	r.i(ppcI{Op: targetppc64.Or, A: 12, B: 3, C: 3})
	r.i(ppcI{Op: targetppc64.Mtctr, A: 12})
	r.i(ppcI{Op: targetppc64.Bctrl})
	r.i(ppcI{Op: targetppc64.Std, A: 3, B: 31, Imm: 48})
	r.i(ppcI{Op: targetppc64.Addi, A: 11, B: 0, Imm: 16})
	r.i(ppcI{Op: targetppc64.Stvx, A: 20, B: 31, C: 11})
	r.word(rawMfVRSAVE11)
	r.i(ppcI{Op: targetppc64.Std, A: 11, B: 31, Imm: 40})
	r.i(ppcI{Op: targetppc64.Mfcr, A: 3})
	r.i(ppcI{Op: targetppc64.Ld, A: 11, B: 1, Imm: 56})
	r.word(rawMtVRSAVE11)
	r.i(ppcI{Op: targetppc64.Addi, A: 11, B: 0, Imm: 64})
	r.i(ppcI{Op: targetppc64.Lvx, A: 20, B: 1, C: 11})
	r.i(ppcI{Op: targetppc64.Ld, A: 0, B: 1, Imm: 48})
	r.i(ppcI{Op: targetppc64.Mtcrf, A: 0, Imm: 0x38})
	r.i(ppcI{Op: targetppc64.Ld, A: 31, B: 1, Imm: 40})
	r.i(ppcI{Op: targetppc64.Addi, A: 1, B: 1, Imm: 96})
	r.i(ppcI{Op: targetppc64.Ld, A: 0, B: 1, Imm: 16})
	r.i(ppcI{Op: targetppc64.Mtlr, A: 0})
	r.i(ppcI{Op: targetppc64.Blr})
	caller := r.code()

	for _, tier := range checkpointTiers {
		e := newCPEnv()
		resumer := e.resumer(t, tier)
		f := bfEntry(t, bfCode(t, tier, checkpointFunc, func(b *n.Builder) {
			r := b.Checkpoint(b.ConstNative(uint64(e.record(0))), e.key(b))
			old := e.increment(b)
			again := b.NewLabel()
			b.Branch(b.CompareImmediate(old, ir.BranchNotEqual, 0), again)
			b.CallC(b.ConstNative(uint64(clobber)), b.ConstNative(uint64(e.record(0))), b.ConstNative(9), b.ConstNative(uint64(resumer)), b.ConstNative(uint64(base+64)))
			b.Return(b.ConstNative(999))
			b.Bind(again)
			b.Return(r)
		}))
		clear(mem[16:32])
		binary.LittleEndian.PutUint64(mem[40:], 0)
		binary.LittleEndian.PutUint64(mem[48:], 0)
		var words execution.ArgumentWords
		words[0], words[1] = f, base
		cr := execution.Call(abi.C, execution.Entry(caller), &words, 0)
		if got := binary.LittleEndian.Uint64(mem[48:]); got != 9 {
			t.Errorf("tier %d: f returned %d, want 9", tier, got)
		}
		if field := cr >> 20 & 0xf; field != 0xa {
			t.Errorf("tier %d: CR2 is %#x after the call, want 0xa", tier, field)
		}
		for k := range 16 {
			if mem[16+k] != mem[k] {
				t.Errorf("tier %d: V20 is % x after the call, want % x", tier, mem[16:32], mem[:16])
				break
			}
		}
		if got := uint32(binary.LittleEndian.Uint64(mem[40:])); got != 0x5a5a1234 {
			t.Errorf("tier %d: VRSAVE is %#x after the call, want 0x5a5a1234", tier, got)
		}
		runtime.KeepAlive(e.words)
	}
}
