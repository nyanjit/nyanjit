//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister

import (
	"encoding/binary"
	"errors"
	"reflect"
	"syscall"
	"testing"
	"unsafe"
)

// asyncModule builds frames' module without publishing it and returns, per
// frame, its _func flag byte and its decoded PCDATA_UnsafePoint table.
func asyncModule(t *testing.T, layout runtimeLayout, code []byte, frames []Frame) ([]byte, [][]SPPoint) {
	t.Helper()
	m, err := newJITModule(layout, code, frames)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		m.pinner.Unpin()
		_ = syscall.Munmap(m.storage)
	}()
	hdr := (*jitPCHeader)(unsafe.Pointer(&m.metadata[0]))
	pcln := m.metadata[hdr.pclnOffset:]
	pctab := m.metadata[hdr.pctabOffset:hdr.pclnOffset]
	flags := make([]byte, len(frames))
	tables := make([][]SPPoint, len(frames))
	for i := range frames {
		fn := pcln[binary.NativeEndian.Uint32(pcln[8*i+4:]):]
		flags[i] = fn[41]
		tables[i] = decodePCValues(t, pctab[binary.NativeEndian.Uint32(fn[44:]):])
	}
	return flags, tables
}

// decodePCValues decodes a pcvalue table into its (PC, value) runs.
func decodePCValues(t *testing.T, table []byte) []SPPoint {
	t.Helper()
	var out []SPPoint
	value, pc := int32(-1), 0
	for {
		delta, n := binary.Uvarint(table)
		if n <= 0 {
			t.Fatal("bad pcvalue table")
		}
		table = table[n:]
		if delta == 0 && out != nil {
			return out
		}
		value += int32(-(delta & 1) ^ delta>>1)
		length, n := binary.Uvarint(table)
		table = table[n:]
		out = append(out, SPPoint{PC: pc, Delta: int(value)})
		pc += int(length) * pcQuantum()
	}
}

// TestAsyncSafeTables checks a frame's registration: without ranges, as
// before (FuncFlagAsm, every PC unsafe), with them FuncFlagAsm clear and
// -1 in exactly the ranges.
func TestAsyncSafeTables(t *testing.T) {
	q := pcQuantum()
	code := make([]byte, 64*q)
	plain := Frame{CodeBytes: 32 * q, SP: []SPPoint{{PC: 0, Delta: 0}}, PointerFree: true}
	marked := plain
	marked.Offset = 32 * q
	marked.AsyncSafe = []PCRange{{2 * q, 5 * q}, {5 * q, 6 * q}, {10 * q, 32 * q}}
	flags, tables := asyncModule(t, layout127, code, []Frame{plain, marked})
	if flags[0] != 4 {
		t.Errorf("frame without ranges: flag %#x, want FuncFlagAsm (4)", flags[0])
	}
	if want := []SPPoint{{0, -2}}; !reflect.DeepEqual(tables[0], want) {
		t.Errorf("frame without ranges: unsafe points %v, want %v", tables[0], want)
	}
	if flags[1] != 0 {
		t.Errorf("frame with ranges: flag %#x, want 0", flags[1])
	}
	if want := []SPPoint{{0, -2}, {2 * q, -1}, {6 * q, -2}, {10 * q, -1}}; !reflect.DeepEqual(tables[1], want) {
		t.Errorf("frame with ranges: unsafe points %v, want %v", tables[1], want)
	}
	// A range from the entry.
	marked.AsyncSafe = []PCRange{{0, q}}
	if _, tables = asyncModule(t, layout127, code, []Frame{plain, marked}); !reflect.DeepEqual(tables[1], []SPPoint{{0, -1}, {q, -2}}) {
		t.Errorf("range at the entry: unsafe points %v", tables[1])
	}
}

// TestAsyncSafeRejects checks the ranges' rules, and that only the verified
// layouts (Go 1.26 and 1.27) accept them (the version gate).
func TestAsyncSafeRejects(t *testing.T) {
	q := pcQuantum()
	code := make([]byte, 16*q)
	base := Frame{CodeBytes: 16 * q, SP: []SPPoint{{PC: 0, Delta: 0}}, PointerFree: true}
	for _, test := range []struct {
		name   string
		ranges []PCRange
	}{
		{"empty", []PCRange{{q, q}}},
		{"reversed", []PCRange{{2 * q, q}}},
		{"overlapping", []PCRange{{0, 3 * q}, {2 * q, 4 * q}}},
		{"unsorted", []PCRange{{4 * q, 5 * q}, {0, q}}},
		{"beyond the code", []PCRange{{q, 17 * q}}},
		{"negative", []PCRange{{-q, q}}},
	} {
		frame := base
		frame.AsyncSafe = test.ranges
		if err := validFrames(layout127, code, []Frame{frame}); !errors.Is(err, ErrInvalidFrame) {
			t.Errorf("%s: %v, want ErrInvalidFrame", test.name, err)
		}
	}
	if q > 1 {
		frame := base
		frame.AsyncSafe = []PCRange{{1, q}}
		if err := validFrames(layout127, code, []Frame{frame}); !errors.Is(err, ErrInvalidFrame) {
			t.Errorf("unaligned: %v, want ErrInvalidFrame", err)
		}
	}
	frame := base
	frame.AsyncSafe = []PCRange{{q, 2 * q}}
	if err := validFrames(layout127, code, []Frame{frame}); err != nil {
		t.Errorf("Go 1.27: %v", err)
	}
	if err := validFrames(layout126, code, []Frame{frame}); err != nil {
		t.Errorf("Go 1.26: %v", err)
	}
	if err := validFrames(layoutUnknown, code, []Frame{frame}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unknown release: %v, want ErrUnsupported", err)
	}
}
