//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/binary"
	"fmt"
	"github.com/nyanjit/nyanjit/ir"
	"reflect"
	"runtime"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/execution"
	"github.com/nyanjit/nyanjit/compile"
)

const scenarioMaxArgs = 16
const scenarioRows = 8192
const scenarioRowBytes = 8 * (2 + scenarioMaxArgs)

type scenarioCall struct {
	Target uint64
	Args   []uint64
}
type scenarioTraceBuffer struct {
	data []byte
	ptr  uintptr
}

func newScenarioTraceBuffer() *scenarioTraceBuffer {
	b := &scenarioTraceBuffer{data: make([]byte, 8+scenarioRows*scenarioRowBytes)}
	b.ptr = uintptr(unsafe.Pointer(&b.data[0]))
	return b
}
func (b *scenarioTraceBuffer) reset() { clear(b.data) }
func (b *scenarioTraceBuffer) entries() ([]scenarioCall, error) {
	count := int(binary.LittleEndian.Uint32(b.data))
	if count > scenarioRows {
		return nil, fmt.Errorf("trace overflow: %d calls", count)
	}
	out := make([]scenarioCall, count)
	for i := range out {
		off := 8 + i*scenarioRowBytes
		argc := int(binary.LittleEndian.Uint64(b.data[off+8:]))
		if argc > scenarioMaxArgs {
			return nil, fmt.Errorf("call %d bad argc %d", i, argc)
		}
		out[i].Target = binary.LittleEndian.Uint64(b.data[off:])
		out[i].Args = make([]uint64, argc)
		for j := range out[i].Args {
			out[i].Args[j] = binary.LittleEndian.Uint64(b.data[off+16+8*j:])
		}
	}
	return out, nil
}
func scenarioHash(id uint64, args []uint64) uint64 {
	r := uint32(0x9e3779b9) ^ uint32(id*131)
	for i, a := range args {
		r = (r^uint32(a))*uint32(33+2*i) + uint32(a>>32)
	}
	return uint64(r)
}
func compareScenarioTrace(want, got []scenarioCall) error {
	if len(want) != len(got) {
		return fmt.Errorf("call count got%d want%d", len(got), len(want))
	}
	for i := range want {
		if want[i].Target != got[i].Target {
			return fmt.Errorf("call%d target got%d want%d", i, got[i].Target, want[i].Target)
		}
		if len(want[i].Args) != len(got[i].Args) {
			return fmt.Errorf("call%d argc got%d want%d", i, len(got[i].Args), len(want[i].Args))
		}
		for j := range want[i].Args {
			if want[i].Args[j] != got[i].Args[j] {
				return fmt.Errorf("call%d arg%d got%#x want%#x", i, j, got[i].Args[j], want[i].Args[j])
			}
		}
	}
	return nil
}

// buildScenarioRecorder binds its trace buffer as a constant. Arguments need
// no reserved context slot, so the same recorder also accepts corpus callees.
func buildScenarioRecorder(t *testing.T, buf *scenarioTraceBuffer, id uint64, widths []uint8, floats uint64) (*execution.Code, uint64) {
	t.Helper()
	c, addr, err := buildScenarioRecorderChecked(buf, id, widths, floats)
	if err != nil {
		t.Fatal(err)
	}
	return c, addr
}
func buildScenarioRecorderChecked(buf *scenarioTraceBuffer, id uint64, widths []uint8, floats uint64) (*execution.Code, uint64, error) {
	if len(widths) > scenarioMaxArgs {
		return nil, 0, fmt.Errorf("recorder arity %d exceeds%d", len(widths), scenarioMaxArgs)
	}
	b := n.NewBuilder()
	args := make([]n.Value, len(widths))
	for i, bits := range widths {
		args[i] = b.ParamBits(bits)
	}
	base := b.ConstNative(uint64(buf.ptr))
	count := b.Load32(base)
	// Wrap the bounded row address while preserving the true count for diagnostics.
	row := b.And(count, b.ConstBits(32, scenarioRows-1))
	dest := b.Add(base, b.Add(b.ConstNative(8), b.Mul(b.CastNative(row), b.ConstNative(scenarioRowBytes))))
	b.Store64(dest, b.Const(id))
	b.Store64(b.Add(dest, b.ConstNative(8)), b.Const(uint64(len(args))))
	hash := b.ConstBits(32, uint64(uint32(0x9e3779b9)^uint32(id*131)))
	for i, a := range args {
		v := b.CastUnsigned(a, 64)
		b.Store64(b.Add(dest, b.ConstNative(uint64(16+8*i))), v)
		lo := b.CastUnsigned(v, 32)
		hi := b.CastUnsigned(b.ShiftRight(v, 32), 32)
		hash = b.Add(b.Mul(b.Xor(hash, lo), b.ConstBits(32, uint64(33+2*i))), hi)
	}
	b.Store32(base, b.Add(count, b.ConstBits(32, 1)))
	b.Return(b.CastUnsigned(hash, 64))
	p, err := b.Finish()
	if err != nil {
		return nil, 0, err
	}
	if floats != 0 {
		sig, err := markedSignature(widths, floats, nil)
		if err != nil {
			return nil, 0, err
		}
		q := p.Clone()
		q.Signature = sig
		if p, err = ir.SealOwned(q); err != nil {
			return nil, 0, err
		}
	}
	code, err := n.Compile(p, compile.TargetSpec{}, compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 32768}})
	if err != nil {
		return nil, 0, err
	}
	addr, err := code.EntryAddress()
	if err != nil {
		return nil, 0, err
	}
	runtime.KeepAlive(buf)
	return code, uint64(addr), nil
}

var scenarioGoBuffer *scenarioTraceBuffer

//go:noinline
func scenarioGoRecorder(ctx uintptr, a, b, c, d, e uint32) uint64 {
	args := []uint64{uint64(ctx), uint64(a), uint64(b), uint64(c), uint64(d), uint64(e)}
	buf := scenarioGoBuffer
	count := int(binary.LittleEndian.Uint32(buf.data))
	row := count
	if row >= scenarioRows {
		row = scenarioRows - 1
	}
	off := 8 + row*scenarioRowBytes
	binary.LittleEndian.PutUint64(buf.data[off:], 3)
	binary.LittleEndian.PutUint64(buf.data[off+8:], 6)
	for i, a := range args {
		binary.LittleEndian.PutUint64(buf.data[off+16+8*i:], a)
	}
	binary.LittleEndian.PutUint32(buf.data, uint32(count+1))
	return scenarioHash(3, args)
}
func scenarioGoAddress() uint64 { return uint64(reflect.ValueOf(scenarioGoRecorder).Pointer()) }

func TestScenarioTraceNegativeControls(t *testing.T) {
	base := []scenarioCall{{1, []uint64{2, 3}}, {2, []uint64{5, 7}}}
	for _, test := range []struct {
		name string
		got  []scenarioCall
	}{{"argument", []scenarioCall{{1, []uint64{2, 4}}, {2, []uint64{5, 7}}}}, {"target", []scenarioCall{{2, []uint64{2, 3}}, {2, []uint64{5, 7}}}}, {"order", []scenarioCall{{2, []uint64{5, 7}}, {1, []uint64{2, 3}}}}, {"missing", base[:1]}, {"duplicate", append(append([]scenarioCall{}, base...), base[0])}} {
		t.Run(test.name, func(t *testing.T) {
			if err := compareScenarioTrace(base, test.got); err == nil {
				t.Fatal("bad trace accepted")
			}
		})
	}
}

// This control compiles a recorder that swaps two recorded arguments. The
// caller returns zero, so its result oracle passes while trace equality fails.
func TestScenarioTraceExecutionNegativeControl(t *testing.T) {
	requireForeign(t)

	buf := newScenarioTraceBuffer()
	b := n.NewBuilder()
	x, y := b.ParamBits(32), b.ParamBits(32)
	base := b.ConstNative(uint64(buf.ptr))
	b.Store32(base, b.ConstBits(32, 1))
	b.Store64(b.Add(base, b.ConstNative(8)), b.Const(1))
	b.Store64(b.Add(base, b.ConstNative(16)), b.Const(2))
	b.Store64(b.Add(base, b.ConstNative(24)), b.CastUnsigned(y, 64))
	b.Store64(b.Add(base, b.ConstNative(32)), b.CastUnsigned(x, 64))
	b.Return(b.Const(0))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	leaf, err := n.Compile(p, compile.TargetSpec{}, f)
	if err != nil {
		t.Fatal(err)
	}
	defer leaf.Close()
	addr, err := leaf.EntryAddress()
	if err != nil {
		t.Fatal(err)
	}
	b = n.NewBuilder()
	v := b.ParamBits(32)
	b.CallC(b.ConstNative(uint64(addr)), v, b.ConstBits(32, 7))
	b.Return(b.ConstBits(32, 0))
	p, err = b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	caller, err := n.Compile(p, compile.TargetSpec{}, f)
	if err != nil {
		t.Fatal(err)
	}
	defer caller.Close()
	lo, hi, err := caller.CallPair(execution.Words(uint32(11))...)
	if err != nil {
		t.Fatal(err)
	}
	if lo != 0 || hi != 0 {
		t.Fatalf("result oracle should pass: got%x:%x", hi, lo)
	}
	got, err := buf.entries()
	if err != nil {
		t.Fatal(err)
	}
	want := []scenarioCall{{1, []uint64{11, 7}}}
	if err = compareScenarioTrace(want, got); err == nil {
		t.Fatal("swapped recorded arguments escaped trace oracle")
	}
	runtime.KeepAlive(buf)
}
