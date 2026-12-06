//go:build linux && (arm64 || amd64 || riscv64 || ppc64le || loong64 || 386)

package compile_test

import (
	"bytes"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
)

// fvWord is the native word size.
const fvWord = unsafe.Sizeof(uintptr(0))

// fvCode lowers build at tier for fn, binds it and returns the Code and
// its Unit.
func fvCode(t *testing.T, tier compile.Tier, fn compile.Func, build func(*n.Builder)) (*execution.Code, *compile.Unit) {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilderFor(target, fn)
	build(b)
	u, err := b.Lower()
	if err != nil {
		t.Fatalf("tier %d: lower: %v", tier, err)
	}
	tmpl, err := u.Template()
	if err != nil {
		t.Fatalf("tier %d: template: %v", tier, err)
	}
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatalf("tier %d: bind: %v", tier, err)
	}
	t.Cleanup(func() { code.Close() })
	return code, u
}

// fvCallPattern is the machine code of the engine's C call on this host:
// the return address of a call is the address just after it.
func fvCallPattern() (pattern []byte, step int) {
	switch runtime.GOARCH {
	case "arm64":
		return []byte{0x00, 0x02, 0x3f, 0xd6}, 4 // BLR X16
	case "amd64":
		return []byte{0x41, 0xff, 0xd3}, 1 // CALL R11
	case "386":
		return []byte{0xff, 0xd0}, 1 // CALL EAX
	case "riscv64":
		return []byte{0xe7, 0x80, 0x0f, 0x00}, 4 // JALR RA, 0(X31)
	case "loong64":
		return []byte{0x81, 0x02, 0x00, 0x4c}, 4 // JIRL R1, R20, 0
	case "ppc64le":
		return []byte{0x21, 0x04, 0x80, 0x4e}, 4 // BCTRL
	}
	return nil, 0
}

// fvSpan returns c's entry and its code length, after checking that the
// code at the entry is u's.
func fvSpan(t *testing.T, u *compile.Unit, c *execution.Code) (entry uintptr, code []byte) {
	t.Helper()
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err = tmpl.Bytes(nil)
	if err != nil {
		t.Fatal(err)
	}
	entry = bfEntry(t, c)
	live := unsafe.Slice(*(**byte)(unsafe.Pointer(&entry)), len(code))
	if !bytes.Equal(live, code) {
		t.Fatalf("the code at the entry %#x is not the unit's", entry)
	}
	return entry, code
}

// fvReturnSites returns the address just after each C call in the code of
// u, bound as c.
func fvReturnSites(t *testing.T, u *compile.Unit, c *execution.Code) []uintptr {
	t.Helper()
	entry, code := fvSpan(t, u, c)
	pattern, step := fvCallPattern()
	var sites []uintptr
	for at := 0; at+len(pattern) <= len(code); at += step {
		if bytes.Equal(code[at:at+len(pattern)], pattern) {
			sites = append(sites, entry+uintptr(at+len(pattern)))
		}
	}
	return sites
}

// fvCallC calls h through CallC with args and returns its result at the
// native width: a C call's result is 64 bits on 386 too.
func fvCallC(b *n.Builder, h n.Value, args ...n.Value) n.Value {
	r := b.CallC(h, args...)
	if r.Bits() != builder.NativeBits {
		r = b.CastUnsigned(r, builder.NativeBits)
	}
	return r
}

// fvShape builds the body of a function f(h, ...) before it reads a frame
// value: nothing (a leaf), a call of h, or a call of h with many values
// live across it, which gives a large frame.
type fvShape struct {
	name  string
	build func(b *n.Builder, h, out n.Value)
}

var fvShapes = []fvShape{
	{"leaf", func(*n.Builder, n.Value, n.Value) {}},
	{"call", func(b *n.Builder, h, out n.Value) {
		b.StoreBits(b.Add(out, b.ConstNative(3*fvWord)), fvCallC(b, h, b.ConstNative(41)))
	}},
	{"large", func(b *n.Builder, h, out n.Value) {
		vs := cpValues(b, h, 90)
		r := fvCallC(b, h, b.ConstNative(41))
		b.StoreBits(b.Add(out, b.ConstNative(3*fvWord)), b.Add(r, cpCombine(b, vs, nil)))
	}},
}

// fvLeaf compiles h(x) = x+1, the C function the shapes call.
func fvLeaf(t *testing.T, tier compile.Tier) uintptr {
	c, _ := fvCode(t, tier, checkpointFunc, func(b *n.Builder) {
		b.Return(b.Add(b.ParamNative(), b.ConstNative(1)))
	})
	return bfEntry(t, c)
}

// fvCheckLarge checks that a large shape's frame takes arm64's large frame
// record, above 496 bytes.
func fvCheckLarge(t *testing.T, shape string, u *compile.Unit) {
	t.Helper()
	if shape == "large" && runtime.GOARCH == "arm64" && u.Report().StackBytes() <= 496 {
		t.Fatalf("large shape has a frame of %d bytes", u.Report().StackBytes())
	}
}

// TestReturnAddress: g calls f twice, through CallC, and stores what each
// call returns, f's ReturnAddress; each is the address just after the call
// in g. Called from Go, f's return address is outside its code.
func TestReturnAddress(t *testing.T) {
	for _, tier := range checkpointTiers {
		h := fvLeaf(t, tier)
		for _, shape := range fvShapes {
			fc, fu := fvCode(t, tier, checkpointFunc, func(b *n.Builder) {
				hv, out := b.ParamNative(), b.ParamNative()
				shape.build(b, hv, out)
				b.Return(b.ReturnAddress())
			})
			fvCheckLarge(t, shape.name, fu)
			f := bfEntry(t, fc)
			gc, gu := fvCode(t, tier, checkpointFunc, func(b *n.Builder) {
				fv, hv, out := b.ParamNative(), b.ParamNative(), b.ParamNative()
				b.StoreBits(out, fvCallC(b, fv, hv, out))
				b.StoreBits(b.Add(out, b.ConstNative(fvWord)), fvCallC(b, fv, hv, out))
				b.Return(b.ConstNative(0))
			})
			sites := fvReturnSites(t, gu, gc)
			if len(sites) != 2 {
				t.Fatalf("tier %d %s: g has %d calls, want 2", tier, shape.name, len(sites))
			}
			out := onHeap(new([4]uintptr))
			cpCall(t, gc, f, h, uintptr(unsafe.Pointer(out)))
			for k := range 2 {
				if out[k] != sites[k] {
					t.Errorf("tier %d %s: call %d returned %#x, want %#x", tier, shape.name, k, out[k], sites[k])
				}
			}
			wantH := uintptr(42)
			if shape.name == "large" {
				wantH += cpCombined(h, 90, 0)
			}
			if shape.name != "leaf" && out[3] != wantH {
				t.Errorf("tier %d %s: h's result %#x, want %#x", tier, shape.name, out[3], wantH)
			}
			entry, code := fvSpan(t, fu, fc)
			if ra := cpCall(t, fc, h, uintptr(unsafe.Pointer(out))); ra == 0 || ra >= entry && ra < entry+uintptr(len(code)) {
				t.Errorf("tier %d %s: called from Go, the return address %#x is 0 or in f's code", tier, shape.name, ra)
			}
			runtime.KeepAlive(out)
		}
	}
}

// TestReturnAddressGoABI reads the return address in a Go-ABI function
// called through the Code.Call gateway: a Go return PC, outside its code.
func TestReturnAddressGoABI(t *testing.T) {
	goFunc := compile.Func{ABI: abi.Go, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}}
	for _, tier := range checkpointTiers {
		c, u := fvCode(t, tier, goFunc, func(b *n.Builder) {
			x := b.ParamNative()
			b.Return(b.Add(b.ReturnAddress(), b.Sub(x, x)))
		})
		entry, code := fvSpan(t, u, c)
		if ra := cpCall(t, c, 5); ra == 0 || ra >= entry && ra < entry+uintptr(len(code)) {
			t.Errorf("tier %d: the return address %#x is 0 or in the code", tier, ra)
		}
	}
}

// fvSavedOffset builds the address where f's prologue saved its return
// address, from its CFA and its frame bytes: the word below the CFA on amd64
// and 386, the AAPCS64 frame record's LR on arm64, RA at the frame's bottom
// on riscv64 and loong64, and the ELFv2 LR save word above the CFA on
// ppc64le.
func fvSavedOffset(b *n.Builder, cfa, frame n.Value) n.Value {
	switch runtime.GOARCH {
	case "amd64", "386":
		return b.Sub(cfa, b.ConstNative(fvWord))
	case "arm64":
		return b.Add(b.Sub(cfa, frame), b.ConstNative(8))
	case "ppc64le":
		return b.Add(cfa, b.ConstNative(16))
	}
	return b.Sub(cfa, frame)
}

// fvSaves reports whether a function of shape has its return address in
// memory where fvSavedOffset finds it: always on amd64 and 386, and with a
// frame that saves the link register elsewhere.
func fvSaves(shape string) bool {
	return shape != "leaf" || runtime.GOARCH == "amd64" || runtime.GOARCH == "386"
}

// TestFrameAddress: g calls f(h, frame, out), which stores its return
// address, its CFA and the word where its prologue saved the return
// address, and returns its CFA; g returns its own CFA. f's CFA is g's stack
// pointer at the call: g's CFA less g's frame (and the return address
// word on amd64 and 386).
func TestFrameAddress(t *testing.T) {
	for _, tier := range checkpointTiers {
		h := fvLeaf(t, tier)
		for _, shape := range fvShapes {
			fc, fu := fvCode(t, tier, checkpointFunc, func(b *n.Builder) {
				hv, frame, out := b.ParamNative(), b.ParamNative(), b.ParamNative()
				shape.build(b, hv, out)
				ra, cfa := b.ReturnAddress(), b.FrameAddress()
				b.StoreBits(out, ra)
				b.StoreBits(b.Add(out, b.ConstNative(fvWord)), cfa)
				if fvSaves(shape.name) {
					b.StoreBits(b.Add(out, b.ConstNative(2*fvWord)), b.LoadBits(fvSavedOffset(b, cfa, frame), builder.NativeBits))
				}
				b.Return(cfa)
			})
			fvCheckLarge(t, shape.name, fu)
			f := bfEntry(t, fc)
			gc, gu := fvCode(t, tier, checkpointFunc, func(b *n.Builder) {
				fv, hv, frame, out := b.ParamNative(), b.ParamNative(), b.ParamNative(), b.ParamNative()
				r := fvCallC(b, fv, hv, frame, out)
				b.StoreBits(b.Add(out, b.ConstNative(3*fvWord)), b.Sub(r, b.LoadBits(b.Add(out, b.ConstNative(fvWord)), builder.NativeBits)))
				b.Return(b.FrameAddress())
			})
			sites := fvReturnSites(t, gu, gc)
			if len(sites) != 1 {
				t.Fatalf("tier %d %s: g has %d calls, want 1", tier, shape.name, len(sites))
			}
			out := onHeap(new([4]uintptr))
			gCFA := cpCall(t, gc, f, h, uintptr(fu.Report().StackBytes()), uintptr(unsafe.Pointer(out)))
			ra, fCFA, saved := out[0], out[1], out[2]
			if out[3] != 0 {
				t.Errorf("tier %d %s: f returned a CFA %#x from the one it stored", tier, shape.name, out[3])
			}
			want := uintptr(gu.Report().StackBytes())
			if runtime.GOARCH == "amd64" || runtime.GOARCH == "386" {
				want += fvWord
			}
			if fCFA >= gCFA || gCFA-fCFA != want {
				t.Errorf("tier %d %s: f's CFA %#x, g's %#x: want g's less %d", tier, shape.name, fCFA, gCFA, want)
			}
			if ra != sites[0] {
				t.Errorf("tier %d %s: return address %#x, want %#x", tier, shape.name, ra, sites[0])
			}
			if fvSaves(shape.name) && saved != ra {
				t.Errorf("tier %d %s: the saved return address %#x, want %#x", tier, shape.name, saved, ra)
			}
			runtime.KeepAlive(out)
		}
	}
}
