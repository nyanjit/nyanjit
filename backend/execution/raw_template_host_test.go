//go:build (linux && (amd64 || arm64 || 386 || riscv64 || loong64 || ppc64le)) || (darwin && arm64)

package execution

import (
	"errors"
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
)

// TestRawTemplatesBind binds raw templates as NyanVM does: a filler of zero
// bytes with zero CodeOptions, which nothing runs, before a code in one
// BindAll, and raw C code with a stack bound, plain and Foreign. A filler
// that fails to bind would leave NyanVM on its interpreter without a word.
func TestRawTemplatesBind(t *testing.T) {
	a, err := NewArena(64 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	filler := NewTemplate(make([]byte, 10*64), nil, nil, CodeOptions{}, goregister.Frame{})
	alone, err := a.BindAll([]*Template{filler}, nil)
	if err != nil {
		t.Fatalf("BindAll of the filler: %v", err)
	}
	alone[0].Close()
	if c, err := filler.Bind(nil); err != nil {
		t.Fatalf("Bind of the filler: %v", err)
	} else {
		c.Close()
	}
	// 200 bytes fits a non-foreign entry's stack on every host (240 bytes on
	// 32-bit ones, 640 on 64-bit ones).
	stacked := NewTemplate(returnBytes(41, 0), nil, nil, CodeOptions{ABI: abi.C, StackBytes: 200}, goregister.Frame{})
	foreign := NewTemplate(returnBytes(43, 0), nil, nil, CodeOptions{ABI: abi.C, Foreign: true, StackBytes: 2048}, goregister.Frame{})
	codes, err := a.BindAll([]*Template{filler, stacked, filler, foreign}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The fillers' pages stay for the others.
	codes[0].Close()
	codes[2].Close()
	for i, want := range map[int]uintptr{1: 41, 3: 43} {
		if got, err := codes[i].Call(); err != nil || got != want {
			t.Fatalf("code %d = %d, %v; want %d", i, got, err, want)
		}
	}
	codes[1].Close()
	codes[3].Close()
	checkArenaEmpty(t, a)
	// A Foreign entry's frame is bounded by the system stack it runs on.
	limit := 1 << 20
	if runtime.GOOS == "darwin" {
		limit = 256 << 10
	}
	for _, bytes := range []int{limit, limit + 1} {
		_, err := NewTemplate(returnBytes(1, 0), nil, nil, CodeOptions{ABI: abi.C, Foreign: true, StackBytes: bytes}, goregister.Frame{}).Bind(nil)
		if bytes == limit && err != nil || bytes > limit && !errors.Is(err, backend.ErrBackendLimit) {
			t.Fatalf("Foreign frame of %d bytes: %v", bytes, err)
		}
	}
}

// TestEntryKindsBind checks that entries with float words and Go entries of
// several results, which stage 1 of the darwin port refused, bind on every
// host through Bind, BindIn, BindAll, Batch.Add and NewCode
// (TestBatchGoManaged covers Go-managed code).
func TestEntryKindsBind(t *testing.T) {
	f64 := abi.Word{Kind: abi.WordFloat, Bits: 64}
	body := returnBytes(42, 8)
	cases := []struct {
		name    string
		options CodeOptions
	}{
		{"float parameter", CodeOptions{ABI: abi.C, Signature: abi.Signature{Params: []abi.Word{f64}}}},
		{"float result", CodeOptions{ABI: abi.C, Signature: abi.Signature{Results: []abi.Word{f64}}}},
		{"foreign float", CodeOptions{ABI: abi.C, Foreign: true, Signature: abi.Signature{Params: []abi.Word{f64}}}},
		{"Go results", CodeOptions{ABI: abi.Go, Signature: abi.Signature{Results: []abi.Word{{Bits: 64}, {Bits: 64}}}}},
	}
	a, err := NewArena(1 << 20)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, tc := range cases {
		tm := NewTemplate(body, nil, nil, tc.options, goregister.Frame{})
		check := func(how string, c *Code, err error) {
			t.Helper()
			if err != nil {
				t.Errorf("%s through %s: %v", tc.name, how, err)
				return
			}
			c.Close()
		}
		c, err := tm.Bind(nil)
		check("Bind", c, err)
		c, err = tm.BindIn(a, nil)
		check("BindIn", c, err)
		codes, err := a.BindAll([]*Template{returnTemplate(1, 0, false), tm}, nil)
		if err != nil {
			t.Errorf("%s through BindAll: %v", tc.name, err)
		} else {
			for _, c := range codes {
				c.Close()
			}
		}
		b := NewBatch()
		if _, err = b.Add(tm, nil); err != nil {
			t.Errorf("%s through Batch.Add: %v", tc.name, err)
		}
		b.Discard()
		c, err = NewCode(body, tc.options, nil)
		check("NewCode", c, err)
	}
	checkArenaEmpty(t, a)
}
