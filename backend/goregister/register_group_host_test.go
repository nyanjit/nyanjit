//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister

import (
	"bytes"
	"errors"
	"math/rand/v2"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// findFuncIndex looks up pc as runtime.findfunc does with table: the bucket
// and subbucket give a first index, and the scan moves forward to the last
// function starting at or before pc.
func findFuncIndex(table []byte, entries []int, length, pc int) int {
	b := pc / funcTabBucketBytes
	i := pc % funcTabBucketBytes / funcTabSubbucketBytes
	row := table[b*(4+funcTabSubbuckets):]
	idx := int(uint32(row[0])|uint32(row[1])<<8|uint32(row[2])<<16|uint32(row[3])<<24) + int(row[4+i])
	end := func(k int) int {
		if k+1 < len(entries) {
			return entries[k+1]
		}
		return length
	}
	for end(idx) <= pc {
		idx++
	}
	return idx
}

func TestFindFuncTabIndexesEveryPC(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for trial := range 200 {
		length := 16 + 16*random.IntN(1200)
		var entries []int
		for pc := 0; pc < length; {
			entries = append(entries, pc)
			step := 16 * (1 + random.IntN(8))
			if trial%3 == 0 {
				step = 16 // the densest layout: 256 functions per bucket
			}
			pc += step
		}
		table := findFuncTab(entries, length)
		for k, start := range entries {
			end := length
			if k+1 < len(entries) {
				end = entries[k+1]
			}
			for _, pc := range []int{start, (start + end) / 2, end - 1} {
				// The subbucket's first index never passes the owner.
				b, i := pc/funcTabBucketBytes, pc%funcTabBucketBytes/funcTabSubbucketBytes
				row := table[b*(4+funcTabSubbuckets):]
				first := int(uint32(row[0])|uint32(row[1])<<8|uint32(row[2])<<16|uint32(row[3])<<24) + int(row[4+i])
				if first > k {
					t.Fatalf("trial %d: pc %#x of function %d starts its scan at %d", trial, pc, k, first)
				}
				if got := findFuncIndex(table, entries, length, pc); got != k {
					t.Fatalf("trial %d: pc %#x found function %d, want %d", trial, pc, got, k)
				}
			}
		}
	}
}

// retCode returns n bytes of return instructions for this host.
func retCode(n int) []byte {
	word := []byte{0xc3}
	switch runtime.GOARCH {
	case "arm64":
		word = []byte{0xc0, 0x03, 0x5f, 0xd6}
	case "riscv64":
		word = []byte{0x67, 0x80, 0, 0}
	case "loong64":
		word = []byte{0x20, 0, 0, 0x4c}
	case "ppc64le":
		word = []byte{0x20, 0, 0x80, 0x4e}
	}
	return bytes.Repeat(word, n/len(word))
}

func TestValidFramesCoverCode(t *testing.T) {
	if !Supported() {
		t.Skip("unsupported Go runtime")
	}
	layout := layoutForVersion(runtime.Version())
	code := retCode(64)
	frame := func(offset, size int) Frame {
		return Frame{Offset: offset, CodeBytes: size, SP: []SPPoint{{PC: 0, Delta: 0}}, PointerFree: true}
	}
	if err := validFrames(layout, code, []Frame{frame(0, 16), frame(16, 32), frame(48, 16)}); err != nil {
		t.Fatalf("three functions: %v", err)
	}
	for name, frames := range map[string][]Frame{
		"none":             nil,
		"gap":              {frame(0, 16), frame(32, 32)},
		"overlap":          {frame(0, 32), frame(16, 48)},
		"short":            {frame(0, 48), frame(48, 8)},
		"first too small":  {frame(0, 8), frame(8, 56)},
		"uncovered end":    {frame(0, 16), frame(16, 16)},
		"past the end":     {frame(0, 16), frame(16, 64)},
		"not at offset 0":  {frame(16, 48)},
		"out of order":     {frame(16, 48), frame(0, 16)},
		"not pointer-free": {{Offset: 0, CodeBytes: 64, SP: []SPPoint{{PC: 0, Delta: 0}}}},
	} {
		if err := validFrames(layout, code, frames); !errors.Is(err, ErrInvalidFrame) {
			t.Errorf("%s: %v, want ErrInvalidFrame", name, err)
		}
	}
}

func TestSplittableFrameBounds(t *testing.T) {
	if !Supported() {
		t.Skip("unsupported Go runtime")
	}
	layout := layoutForVersion(runtime.Version())
	code := retCode(16)
	nosplit := nosplitFrameLimit()
	for _, test := range []struct {
		frameBytes int
		splittable bool
		want       error
	}{
		{nosplit, false, nil},
		{nosplit + 16, false, ErrInvalidFrame},
		// Splittable code must begin with a stack check covering the
		// frame (split_check_host_test.go covers the accepted ones).
		{nosplit + 16, true, ErrInvalidFrame},
		{maxSplitFrameBytes + 16, true, ErrInvalidFrame},
	} {
		info := Frame{CodeBytes: len(code), FrameBytes: test.frameBytes, SP: []SPPoint{{PC: 0, Delta: 0}}, PointerFree: true, Splittable: test.splittable}
		want := test.want
		if test.splittable && !splitPrologues {
			want = ErrUnsupported
		}
		m, err := newJITModule(layout, code, []Frame{info})
		if !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Fatalf("frame %d splittable %t: %v, want %v", test.frameBytes, test.splittable, err, want)
		}
		if m != nil {
			m.pinner.Unpin()
			if err := syscall.Munmap(m.storage); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestRegisterSeveralFunctions registers three functions as one module and
// checks that the runtime finds each by its PCs and names it.
func TestRegisterSeveralFunctions(t *testing.T) {
	if !Supported() {
		t.Skip("unsupported Go runtime")
	}
	page := syscall.Getpagesize()
	mem, err := syscall.Mmap(-1, 0, 2*page, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
	if err != nil {
		t.Fatal(err)
	}
	// A 4 KiB function spans a whole bucket, so its neighbours use
	// subbuckets of two different buckets.
	offsets := []int{0, 16, 48, 48 + 4096, 48 + 4096 + 16}
	length := 48 + 4096 + 64
	copy(mem, retCode(length))
	if err := syscall.Mprotect(mem, syscall.PROT_READ|syscall.PROT_EXEC); err != nil {
		t.Fatal(err)
	}
	code := mem[:length]
	names := []string{"goregister.groupA", "goregister.groupB", "goregister.groupC", "goregister.groupD", "goregister.groupE"}
	frames := make([]Frame, len(offsets))
	for i, offset := range offsets {
		end := length
		if i+1 < len(offsets) {
			end = offsets[i+1]
		}
		frames[i] = Frame{Name: names[i], Offset: offset, CodeBytes: end - offset, SP: []SPPoint{{PC: 0, Delta: 0}}, PointerFree: true}
	}
	used, _ := RegisteredFunctions()
	linked, err := Register(code, frames)
	if err != nil || !linked {
		t.Fatalf("Register = (%t, %v)", linked, err)
	}
	if after, _ := RegisteredFunctions(); after != used+1 {
		t.Fatalf("registrations %d -> %d, want one more", used, after)
	}
	base := uintptr(unsafeAddress(code))
	for i, frame := range frames {
		for _, pc := range []int{frame.Offset, frame.Offset + frame.CodeBytes/2, frame.Offset + frame.CodeBytes - 1} {
			fn := runtime.FuncForPC(base + uintptr(pc))
			if fn == nil || fn.Name() != names[i] || fn.Entry() != base+uintptr(frame.Offset) {
				t.Fatalf("pc %#x: %v, want %s at %#x", pc, fn, names[i], frame.Offset)
			}
		}
	}
}

func unsafeAddress(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

// A point that repeats its predecessor's delta would end the runtime's
// table there (a zero change ends a pcvalue table): encodePCValues folds it
// into the previous entry, whose range then reaches the next change.
func TestEncodePCValuesFoldsRepeatedDeltas(t *testing.T) {
	q := pcQuantum()
	points := []SPPoint{{PC: 0, Delta: 0}, {PC: 4 * q, Delta: 32}, {PC: 8 * q, Delta: 0}, {PC: 12 * q, Delta: 0}, {PC: 14 * q, Delta: 16}}
	folded, err := encodePCValues(16*q, points)
	if err != nil {
		t.Fatal(err)
	}
	want, err := encodePCValues(16*q, append(points[:3:3], points[4]))
	if err != nil || !bytes.Equal(folded, want) {
		t.Fatalf("folded %x, want %x (%v)", folded, want, err)
	}
	if _, err := encodePCValues(16*q, []SPPoint{{PC: 0, Delta: 0}, {PC: 4 * q, Delta: 8}, {PC: 4 * q, Delta: 8}}); !errors.Is(err, ErrInvalidFrame) {
		t.Fatalf("repeated PC: %v", err)
	}
}
