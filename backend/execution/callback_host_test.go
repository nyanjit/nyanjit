//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package execution

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"runtime"
	"runtime/debug"
	"sync"
	"testing"
	"unsafe"
)

// stackCall is the block stackCaller (callback_caller_*_test.go) reads:
// a C call with up to eight integer and thirteen floating point argument
// registers, stack-passed argument words, and both result registers.
type stackCall struct {
	target uintptr
	ints   [8]uintptr
	floats [13]uint64
	nstack uintptr
	ret    [2]uintptr
	fret   uint64
	mode   uintptr // 386: 1 stores ST0 as binary32, 2 as binary64
	stack  [64]uintptr
}

var (
	stackCallerOnce sync.Once
	stackCallerAddr uintptr
	stackCallSink   []*stackCall
	stackCallMu     sync.Mutex
)

func stackCaller(t testing.TB) uintptr {
	stackCallerOnce.Do(func() {
		mem, err := Map(stackCallerCode)
		if err != nil {
			t.Fatal(err)
		}
		stackCallerAddr = entry(mem)
	})
	return stackCallerAddr
}

// callC performs the C call c describes. c lives on the heap, which does not
// move, so it stays valid when a callback grows the goroutine's stack.
func callC(t testing.TB, c *stackCall) {
	stackCallMu.Lock()
	stackCallSink = append(stackCallSink[:0], c)
	stackCallMu.Unlock()
	CallForeign(stackCaller(t), []uintptr{uintptr(unsafe.Pointer(c))})
	runtime.KeepAlive(c)
}

// setUintptrArgs sets the one uintptr argument of a call to a func(uintptr)
// uintptr callback.
func setUintptrArgs(c *stackCall, x uintptr) {
	marshal(rand.New(rand.NewSource(int64(x))), c, []argType{argTypeOf(reflect.TypeFor[uintptr]())}, []uint64{uint64(x)})
}

type argType struct {
	t     reflect.Type
	size  int
	float bool
}

func argTypeOf(t reflect.Type) argType {
	k := t.Kind()
	return argType{t, int(t.Size()), k == reflect.Float32 || k == reflect.Float64}
}

func (a argType) isPointer() bool {
	return a.t.Kind() == reflect.Pointer || a.t.Kind() == reflect.UnsafePointer
}

func (a argType) signed() bool {
	switch a.t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return true
	}
	return false
}

var (
	pinned [64]*byte
	// callbackTypes are the accepted parameter and result types.
	callbackTypes = []reflect.Type{
		reflect.TypeFor[bool](), reflect.TypeFor[int8](), reflect.TypeFor[int16](), reflect.TypeFor[int32](),
		reflect.TypeFor[int64](), reflect.TypeFor[uint8](), reflect.TypeFor[uint16](), reflect.TypeFor[uint32](),
		reflect.TypeFor[uint64](), reflect.TypeFor[int](), reflect.TypeFor[uint](), reflect.TypeFor[uintptr](),
		reflect.TypeFor[*byte](), reflect.TypeFor[unsafe.Pointer](), reflect.TypeFor[float32](), reflect.TypeFor[float64](),
	}
)

func init() {
	for i := range pinned {
		pinned[i] = new(byte)
	}
}

// randomBits draws a value of a: its canonical bits (zero above its size).
func randomBits(r *rand.Rand, a argType) uint64 {
	switch {
	case a.t.Kind() == reflect.Bool:
		return uint64(r.Intn(2))
	case a.isPointer():
		return uint64(uintptr(unsafe.Pointer(pinned[r.Intn(len(pinned))])))
	case a.t.Kind() == reflect.Float32:
		return uint64(math.Float32bits(float32(r.NormFloat64() * 1e3)))
	case a.t.Kind() == reflect.Float64:
		return math.Float64bits(r.NormFloat64() * 1e6)
	}
	v := r.Uint64()
	if a.size < 8 {
		v &= 1<<(8*a.size) - 1
	}
	return v
}

// valueOf builds the Go value of type a holding bits.
func valueOf(a argType, bits uint64) reflect.Value {
	v := reflect.New(a.t).Elem()
	switch a.t.Kind() {
	case reflect.Bool:
		v.SetBool(bits != 0)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		shift := 64 - 8*a.size
		v.SetInt(int64(bits<<shift) >> shift)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		v.SetUint(bits)
	case reflect.Pointer:
		p := uintptr(bits)
		v.Set(reflect.NewAt(a.t.Elem(), *(*unsafe.Pointer)(unsafe.Pointer(&p))))
	case reflect.UnsafePointer:
		p := uintptr(bits)
		v.SetPointer(*(*unsafe.Pointer)(unsafe.Pointer(&p)))
	case reflect.Float32:
		v.SetFloat(float64(math.Float32frombits(uint32(bits))))
	case reflect.Float64:
		v.SetFloat(math.Float64frombits(bits))
	}
	return v
}

// bitsOf is valueOf's inverse.
func bitsOf(a argType, v reflect.Value) uint64 {
	switch a.t.Kind() {
	case reflect.Bool:
		if v.Bool() {
			return 1
		}
		return 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		w := uint64(v.Int())
		if a.size < 8 {
			w &= 1<<(8*a.size) - 1
		}
		return w
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return v.Uint()
	case reflect.Pointer:
		return uint64(v.Pointer())
	case reflect.UnsafePointer:
		return uint64(uintptr(v.UnsafePointer()))
	case reflect.Float32:
		return uint64(math.Float32bits(float32(v.Float())))
	}
	return math.Float64bits(v.Float())
}

// argWord is how a C caller leaves bits in a register or slot: narrow values
// carry junk above their width (the ABI leaves it unspecified).
func argWord(r *rand.Rand, a argType, bits uint64) uint64 {
	if a.size >= 8 {
		return bits
	}
	return bits | r.Uint64()<<(8*a.size)
}

// marshal places the arguments as the target's C convention does, written
// independently of the production placement tables.
func marshal(r *rand.Rand, c *stackCall, args []argType, bits []uint64) {
	var stack []uint64
	ni, nf := 0, 0
	putInt := func(w uint64) bool {
		limit := map[string]int{"amd64": 6, "arm64": 8, "riscv64": 8, "loong64": 8, "ppc64le": 8}[runtime.GOARCH]
		if ni >= limit {
			return false
		}
		c.ints[ni] = uintptr(w)
		ni++
		return true
	}
	putFloat := func(a argType, b uint64) bool {
		limit := map[string]int{"amd64": 8, "arm64": 8, "riscv64": 8, "loong64": 8, "ppc64le": 13}[runtime.GOARCH]
		if nf >= limit {
			return false
		}
		switch {
		case a.size == 4 && runtime.GOARCH == "riscv64":
			c.floats[nf] = 0xffffffff00000000 | b // NaN-boxed
		case a.size == 4 && runtime.GOARCH == "ppc64le":
			c.floats[nf] = math.Float64bits(float64(math.Float32frombits(uint32(b))))
		case a.size == 4:
			c.floats[nf] = b | r.Uint64()<<32
		default:
			c.floats[nf] = b
		}
		nf++
		return true
	}
	switch runtime.GOARCH {
	case "386":
		for i, a := range args {
			if a.size == 8 {
				stack = append(stack, bits[i]&0xffffffff, bits[i]>>32)
			} else {
				stack = append(stack, uint64(uint32(argWord(r, a, bits[i]))))
			}
		}
	case "ppc64le":
		// One doubleword slot per parameter; a float in a floating point
		// register leaves its slot's integer register unused.
		for i, a := range args {
			slot := ni
			switch {
			case a.float && putFloat(a, bits[i]):
				ni++
			case slot < 8:
				ni = slot
				putInt(argWord(r, a, bits[i]))
			default:
				for len(stack) <= slot-8 {
					stack = append(stack, 0)
				}
				stack[slot-8] = argWord(r, a, bits[i])
				ni++
			}
		}
	default:
		floatInInt := runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64"
		// Apple's arm64 convention packs stack arguments by their natural
		// size and alignment; the others give each an 8-byte slot.
		var packed []byte
		push := func(a argType, w uint64) {
			if runtime.GOOS != "darwin" {
				stack = append(stack, w)
				return
			}
			for len(packed)%a.size != 0 {
				packed = append(packed, byte(r.Uint32()))
			}
			packed = binary.LittleEndian.AppendUint64(packed, w)[:len(packed)+a.size]
		}
		for i, a := range args {
			switch {
			case a.float:
				if !putFloat(a, bits[i]) && !(floatInInt && putInt(argWord(r, a, bits[i]))) {
					push(a, argWord(r, a, bits[i]))
				}
			case !putInt(argWord(r, a, bits[i])):
				push(a, argWord(r, a, bits[i]))
			}
		}
		for len(packed)%8 != 0 {
			packed = append(packed, byte(r.Uint32()))
		}
		for i := 0; i < len(packed); i += 8 {
			stack = append(stack, binary.LittleEndian.Uint64(packed[i:]))
		}
	}
	for i, w := range stack {
		c.stack[i] = uintptr(w)
	}
	c.nstack = uintptr(len(stack))
}

// checkResult compares the result registers after a C call with the result
// bits want of type a.
func checkResult(t *testing.T, c *stackCall, a argType, want uint64) {
	t.Helper()
	switch {
	case a.t.Kind() == reflect.Float32:
		var got uint64
		switch runtime.GOARCH {
		case "riscv64":
			if c.fret>>32 != 0xffffffff {
				t.Fatalf("float32 result %#x is not NaN-boxed", c.fret)
			}
			got = c.fret & 0xffffffff
		case "ppc64le":
			got = uint64(math.Float32bits(float32(math.Float64frombits(c.fret))))
		default:
			got = c.fret & 0xffffffff
		}
		if got != want {
			t.Fatalf("float32 result %#x, want %#x", got, want)
		}
	case a.t.Kind() == reflect.Float64:
		if c.fret != want {
			t.Fatalf("float64 result %#x, want %#x", c.fret, want)
		}
	default:
		got := uint64(c.ret[0])
		if runtime.GOARCH == "386" && a.size == 8 {
			got |= uint64(c.ret[1]) << 32
		}
		if a.size >= 8 || runtime.GOARCH == "386" {
			if got != want && a.size >= 4 {
				t.Fatalf("result %#x, want %#x", got, want)
			}
		}
		mask := ^uint64(0)
		if a.size < 8 {
			mask = 1<<(8*a.size) - 1
		}
		if got&mask != want {
			t.Fatalf("result %#x, want %#x (%s)", got&mask, want, a.t)
		}
		if runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64" {
			// LP64D: narrow results arrive extended to the register: 32-bit
			// values sign-extended, narrower ones by their own signedness.
			ext := want
			switch {
			case a.size == 4:
				ext = uint64(int64(int32(want)))
			case a.size < 4 && a.signed():
				shift := 64 - 8*a.size
				ext = uint64(int64(want<<shift) >> shift)
			}
			if a.size < 8 && !a.isPointer() && uint64(c.ret[0]) != ext {
				t.Fatalf("result register %#x, want the extended %#x (%s)", c.ret[0], ext, a.t)
			}
		}
	}
}

type callbackCase struct {
	params []reflect.Type
	result reflect.Type // nil: none
}

func (cc callbackCase) String() string {
	s := "func("
	for i, p := range cc.params {
		if i > 0 {
			s += ","
		}
		s += p.String()
	}
	s += ")"
	if cc.result != nil {
		s += " " + cc.result.String()
	}
	return s
}

// run registers a callback of this shape, calls it from C with random
// arguments rounds times and checks what the callback saw and what C got back.
func (cc callbackCase) run(t *testing.T, r *rand.Rand, rounds int) {
	t.Helper()
	params := make([]argType, len(cc.params))
	for i, p := range cc.params {
		params[i] = argTypeOf(p)
	}
	var res argType
	var out []reflect.Type
	if cc.result != nil {
		res = argTypeOf(cc.result)
		out = []reflect.Type{cc.result}
	}
	var got []reflect.Value
	var wantResult uint64
	ft := reflect.FuncOf(cc.params, out, false)
	fn := reflect.MakeFunc(ft, func(in []reflect.Value) []reflect.Value {
		got = append(got[:0], in...)
		if cc.result == nil {
			return nil
		}
		return []reflect.Value{valueOf(res, wantResult)}
	})
	address, err := RegisterForeignCallback(fn.Interface())
	if err != nil {
		t.Fatalf("%s: %v", cc, err)
	}
	for range rounds {
		bits := make([]uint64, len(params))
		for i, a := range params {
			bits[i] = randomBits(r, a)
		}
		if cc.result != nil {
			wantResult = randomBits(r, res)
		}
		c := new(stackCall)
		c.target = address
		if runtime.GOARCH == "386" && cc.result != nil && res.float {
			c.mode = uintptr(res.size / 4)
		}
		marshal(r, c, params, bits)
		got = got[:0]
		callC(t, c)
		if len(got) != len(params) {
			t.Fatalf("%s: callback saw %d arguments", cc, len(got))
		}
		for i, a := range params {
			if g := bitsOf(a, got[i]); g != bits[i] {
				t.Fatalf("%s: argument %d = %#x, want %#x", cc, i, g, bits[i])
			}
		}
		if cc.result != nil {
			checkResult(t, c, res, wantResult)
		}
	}
}

func TestCallbackEveryKindAndPosition(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	r := rand.New(rand.NewSource(1))
	for _, kind := range callbackTypes {
		for _, result := range append([]reflect.Type{nil}, callbackTypes...) {
			// kind at every position behind integer fillers, float fillers
			// (which push it to the stack on other targets) and both.
			for pos := range 11 {
				for filler := range 3 {
					params := make([]reflect.Type, 0, pos+1)
					for i := range pos {
						switch {
						case filler == 0, filler == 2 && i%2 == 0:
							params = append(params, reflect.TypeFor[int64]())
						default:
							params = append(params, reflect.TypeFor[float64]())
						}
					}
					params = append(params, kind)
					if result == nil && pos%3 != 0 || result != nil && pos%5 != 0 && result != kind {
						continue // keep the matrix to a reasonable size
					}
					callbackCase{params, result}.run(t, r, 2)
				}
			}
		}
	}
}

func TestCallbackRandomShapes(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	r := rand.New(rand.NewSource(2))
	n := 1500
	if testing.Short() {
		n = 200
	}
	for range n {
		params := make([]reflect.Type, r.Intn(17))
		for i := range params {
			params[i] = callbackTypes[r.Intn(len(callbackTypes))]
		}
		var result reflect.Type
		if r.Intn(4) != 0 {
			result = callbackTypes[r.Intn(len(callbackTypes))]
		}
		callbackCase{params, result}.run(t, r, 2)
	}
}

// TestCallbackUintptrShapes covers the reflect-free path (zero to four
// uintptr parameters) and the first shapes past it, with a named function
// type, which takes the reflect path.
func TestCallbackUintptrShapes(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	r := rand.New(rand.NewSource(3))
	u := reflect.TypeFor[uintptr]()
	for n := range 17 {
		params := make([]reflect.Type, n)
		for i := range params {
			params[i] = u
		}
		callbackCase{params, u}.run(t, r, 3)
	}
	type named func(uintptr) uintptr
	address, err := RegisterForeignCallback(named(func(x uintptr) uintptr { return x ^ 0x55 }))
	if err != nil {
		t.Fatal(err)
	}
	if got := CallForeign(address, []uintptr{0xf0}); got != 0xf0^0x55 {
		t.Fatalf("named function type = %#x", got)
	}
	for _, f := range []any{
		func() uintptr { return 7 },
		func(a uintptr) uintptr { return a + 1 },
		func(a, b uintptr) uintptr { return a + b },
		func(a, b, c uintptr) uintptr { return a + b + c },
		func(a, b, c, d uintptr) uintptr { return a + b + c + d },
	} {
		address, err := RegisterForeignCallback(f)
		if err != nil {
			t.Fatal(err)
		}
		n := reflect.TypeOf(f).NumIn()
		args := []uintptr{1, 2, 3, 4}[:n]
		want := uintptr(7)
		if n > 0 {
			want = 0
			for _, a := range args {
				want += a
			}
		}
		if n == 1 {
			want = 2
		}
		if got := CallForeign(address, args); got != want {
			t.Fatalf("%d parameters: %d, want %d", n, got, want)
		}
	}
}

func TestCallbackInvalid(t *testing.T) {
	if !foreignSupported() {
		if _, err := RegisterForeignCallback(func() {}); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("valid callback without provider: %v", err)
		}
	}
	type s struct{ a int }
	var nilFunc func()
	for name, fn := range map[string]any{
		"nil":          nil,
		"not a func":   42,
		"nil func":     nilFunc,
		"variadic":     func(...uintptr) {},
		"two results":  func() (uintptr, uintptr) { return 0, 0 },
		"string":       func(string) {},
		"string out":   func() string { return "" },
		"struct":       func(s) {},
		"slice":        func([]byte) {},
		"interface":    func(any) {},
		"map":          func(map[int]int) {},
		"chan":         func(chan int) {},
		"func":         func(func()) {},
		"complex":      func(complex128) {},
		"error out":    func() error { return nil },
		"array":        func([2]int) {},
		"struct out":   func() s { return s{} },
		"slice result": func() []int { return nil },
	} {
		if _, err := RegisterForeignCallback(fn); !errors.Is(err, ErrInvalidCallback) {
			t.Errorf("%s: %v, want ErrInvalidCallback", name, err)
		}
	}
}

// TestCallbackCap fills the table: the 65,536th registration of the process
// succeeds, the next is refused, and every stub, the first and last of each
// page among them, reaches its own callback. The registry is then rewound so
// later tests can register.
func TestCallbackCap(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	callbacks.mu.Lock()
	saved := callbacks.count
	callbacks.mu.Unlock()
	t.Cleanup(func() {
		callbacks.mu.Lock()
		defer callbacks.mu.Unlock()
		if callbacks.stubs == 0 {
			return
		}
		keep := (saved + callbacks.stubs - 1) / callbacks.stubs
		for _, p := range callbacks.pages[keep:] {
			_ = unmapCode(unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&p))), pageSize()))
		}
		for i := saved; i < callbacks.count; i++ {
			callbacks.table[i/chunkEntries].Load()[i%chunkEntries].Store(nil)
		}
		callbacks.pages, callbacks.count = callbacks.pages[:keep], saved
	})
	addresses := make([]uintptr, 0, maxCallbacks)
	seen := map[uintptr]bool{}
	for i := saved; i < maxCallbacks; i++ {
		tag := uintptr(i)
		address, err := RegisterForeignCallback(func(x uintptr) uintptr { return x + tag })
		if err != nil {
			t.Fatalf("registration %d: %v", i, err)
		}
		if seen[address] {
			t.Fatalf("registration %d: address %#x reused", i, address)
		}
		seen[address] = true
		addresses = append(addresses, address)
	}
	if _, err := RegisterForeignCallback(func() {}); !errors.Is(err, ErrInvalidCallback) {
		t.Fatalf("registration past the cap: %v, want ErrInvalidCallback", err)
	}
	stubs := pageSize() / callbackStubSize
	for k, address := range addresses {
		i := saved + k
		if i%stubs > 1 && i%stubs < stubs-2 && i%97 != 0 {
			continue
		}
		if got := CallForeign(address, []uintptr{1000}); got != 1000+uintptr(i) {
			t.Fatalf("callback %d = %d, want %d", i, got, 1000+uintptr(i))
		}
	}
}

func TestCallbackConcurrentRegistration(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 50 {
				tag := uintptr(g*1000 + i)
				address, err := RegisterForeignCallback(func(x uintptr) uintptr { return x*3 + tag })
				if err != nil {
					t.Error(err)
					return
				}
				if got := CallForeign(address, []uintptr{5}); got != 15+tag {
					t.Errorf("goroutine %d callback %d = %d", g, i, got)
					return
				}
			}
		}()
	}
	wg.Wait()
}

type callbackPanic struct{ n uintptr }

// TestCallbackPanicUnwindsThroughC: a panic in a callback unwinds the C
// frames and is recovered by the Go caller of the C call; later calls and
// callbacks work, repeatedly.
func TestCallbackPanicUnwindsThroughC(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	address, err := RegisterForeignCallback(func(x uintptr) uintptr {
		if x%2 == 1 {
			panic(callbackPanic{x})
		}
		return x + 1
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := range uintptr(9) {
		c := &stackCall{target: address}
		setUintptrArgs(c, i)
		func() {
			defer func() {
				p := recover()
				if i%2 == 1 && p != (callbackPanic{i}) {
					t.Errorf("call %d: recovered %v", i, p)
				}
				if i%2 == 0 && p != nil {
					t.Errorf("call %d: panic %v", i, p)
				}
			}()
			callC(t, c)
			if c.ret[0] != i+1 {
				t.Errorf("call %d = %d", i, c.ret[0])
			}
		}()
	}
}

//go:noinline
func growStack(n int) int {
	var pad [1024]byte
	pad[n%1024] = byte(n)
	if n == 0 {
		return int(pad[0])
	}
	return growStack(n-1) + int(pad[n%1024])
}

// TestCallbackMovesStackAndCollects: callbacks that grow the goroutine's
// stack (moving the frame the C call was made from and everything C holds
// pointers into, here the heap-allocated call block) and run GC, while other
// goroutines allocate.
func TestCallbackMovesStackAndCollects(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	defer debug.SetGCPercent(debug.SetGCPercent(20))
	address, err := RegisterForeignCallback(func(a, b uintptr, p *byte, f float64) uintptr {
		growStack(100 + int(a)%50)
		runtime.GC()
		if *p != 7 || f != 1.5 {
			return 0
		}
		return a + b
	})
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var churn sync.WaitGroup
	for range 3 {
		churn.Add(1)
		go func() {
			defer churn.Done()
			var keep [][]byte
			for {
				select {
				case <-stop:
					return
				default:
				}
				keep = append(keep, make([]byte, 1<<12))
				if len(keep) > 64 {
					keep = keep[:0]
				}
			}
		}()
	}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seven := pinned[g]
			*seven = 7
			for i := range 20 {
				r := rand.New(rand.NewSource(int64(g*100 + i)))
				c := new(stackCall)
				c.target = address
				a, b := uintptr(g), uintptr(i)
				marshal(r, c, []argType{argTypeOf(reflect.TypeFor[uintptr]()), argTypeOf(reflect.TypeFor[uintptr]()),
					argTypeOf(reflect.TypeFor[*byte]()), argTypeOf(reflect.TypeFor[float64]())},
					[]uint64{uint64(a), uint64(b), uint64(uintptr(unsafe.Pointer(seven))), math.Float64bits(1.5)})
				callC(t, c)
				runtime.KeepAlive(seven)
				if c.ret[0] != a+b {
					t.Errorf("goroutine %d call %d = %d, want %d", g, i, c.ret[0], a+b)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(stop)
	churn.Wait()
}

// TestCallbackReentrant: C calls Go, which calls C, which calls Go, five
// deep, with the unwinding of a panic from the innermost level.
func TestCallbackReentrant(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	var address uintptr
	var boom bool
	var depth func(n uintptr) uintptr
	depth = func(n uintptr) uintptr {
		if n == 0 {
			if boom {
				panic("innermost")
			}
			return 1
		}
		c := &stackCall{target: address}
		setUintptrArgs(c, n-1)
		callC(t, c)
		return c.ret[0] + n
	}
	var err error
	address, err = RegisterForeignCallback(func(n uintptr) uintptr { return depth(n) })
	if err != nil {
		t.Fatal(err)
	}
	c := &stackCall{target: address}
	setUintptrArgs(c, 5)
	callC(t, c)
	if c.ret[0] != 1+1+2+3+4+5 {
		t.Fatalf("re-entrant result %d", c.ret[0])
	}
	boom = true
	defer func() {
		boom = false
		if p := recover(); p != "innermost" {
			t.Fatalf("recovered %v, want the innermost panic", p)
		}
		callC(t, c) // the callback table and the stacks survived
	}()
	setUintptrArgs(c, 5)
	callC(t, c)
	t.Fatal("no panic")
}

// TestCallbackFromCThreads: threads that C creates (pthread_create, start
// routine a callback) enter Go, allocate, grow their stack, collect, and
// call C and Go again; the runtime lends each an M for the callback.
func TestCallbackFromCThreads(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	create, err := dlFind("pthread_create")
	if err != nil {
		t.Skip(err)
	}
	join, _ := dlFind("pthread_join")
	var done sync.WaitGroup
	var mu sync.Mutex
	results := map[uintptr]uintptr{}
	var inner uintptr
	inner, err = RegisterForeignCallback(func(x uintptr) uintptr { return x * 2 })
	if err != nil {
		t.Fatal(err)
	}
	start, err := RegisterForeignCallback(func(arg uintptr) uintptr {
		growStack(120)
		buf := make([]byte, 1<<16)
		buf[arg] = 1
		runtime.GC()
		c := &stackCall{target: inner}
		setUintptrArgs(c, arg)
		callC(t, c)
		mu.Lock()
		results[arg] = c.ret[0] + uintptr(buf[arg])
		mu.Unlock()
		return arg + 100
	})
	if err != nil {
		t.Fatal(err)
	}
	const threads = 8
	for round := range 4 {
		tids := new([threads]uintptr)
		for i := range threads {
			done.Add(1)
			go func() {
				defer done.Done()
				arg := uintptr(round*threads + i)
				if r := CallForeign(create, Words(&tids[i], uintptr(0), start, arg)); r != 0 {
					t.Errorf("pthread_create = %d", r)
				}
			}()
		}
		done.Wait()
		for i := range threads {
			var ret uintptr
			if r := CallForeign(join, Words(tids[i], &ret)); r != 0 {
				t.Errorf("pthread_join = %d", r)
			}
			if want := uintptr(round*threads+i) + 100; ret != want {
				t.Errorf("thread %d returned %d, want %d", i, ret, want)
			}
		}
	}
	for k := range uintptr(4 * threads) {
		if results[k] != k*2+1 {
			t.Errorf("thread %d recorded %d", k, results[k])
		}
	}
}

func TestCallbackRegistrationDoesNotAllocateOnCall(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	address, err := RegisterForeignCallback(func(x uintptr) uintptr { return x + 1 })
	if err != nil {
		t.Fatal(err)
	}
	args := []uintptr{1}
	if n := testing.AllocsPerRun(100, func() { CallForeign(address, args) }); n != 0 {
		t.Fatalf("a call through the reflect-free path allocates %v times", n)
	}
}

// regCheck is the block regChecker (callback_caller_*_test.go) uses:
// sentinels for the callee-saved registers (integer ones, then floating
// point ones; ppc64le's CR after them; vectors in vsent), and what the
// registers held after the call.
type regCheck struct {
	hdr    [32]uint64 // 0 target, 1 argument, 2 result
	sent   [64]uint64
	after  [64]uint64
	vsent  [32]uint64
	vafter [32]uint64
}

// calleeSaved lists the registers the C ABI of this target requires a callee
// to preserve, as regChecker stores them in after.
func calleeSaved() (names []string) {
	rng := func(prefix string, from, to int) {
		for i := from; i <= to; i++ {
			names = append(names, fmt.Sprintf("%s%d", prefix, i))
		}
	}
	switch runtime.GOARCH {
	case "arm64":
		rng("X", 19, 27)
		names = append(names, "X28", "X29")
		rng("D", 8, 15)
	case "amd64":
		names = []string{"BX", "BP", "R12", "R13", "R14", "R15"}
	case "386":
		names = []string{"EBX", "ESI", "EDI", "EBP"}
	case "riscv64":
		names = []string{"X8", "X9"}
		rng("X", 18, 27)
		names = append(names, "F8", "F9")
		rng("F", 18, 27)
	case "loong64":
		rng("R", 22, 31)
		rng("F", 24, 31)
	case "ppc64le":
		rng("R", 14, 31)
		rng("F", 14, 31)
	}
	return names
}

// TestCallbackPreservesCalleeSaved: the C callee-saved registers survive a
// callback whose Go code clobbers registers (stack growth, GC, allocation and
// a nested C call and callback), on every path out of it, including the
// return of a panic recovered inside.
func TestCallbackPreservesCalleeSaved(t *testing.T) {
	if !foreignSupported() {
		t.Skip("no C-call provider")
	}
	mem, err := Map(regCheckerCode)
	if err != nil {
		t.Fatal(err)
	}
	checker := entry(mem)
	var inner uintptr
	inner, err = RegisterForeignCallback(func(x uintptr) uintptr { return x + 1 })
	if err != nil {
		t.Fatal(err)
	}
	address, err := RegisterForeignCallback(func(x uintptr) uintptr {
		growStack(60)
		s := 0
		for i := range 64 {
			b := make([]byte, 128+i)
			s += len(b)
		}
		runtime.GC()
		clobberVectors()
		func() {
			defer func() { recover() }()
			panic("inside")
		}()
		c := &stackCall{target: inner}
		setUintptrArgs(c, x)
		callC(t, c)
		return x + uintptr(s&1) + 1
	})
	if err != nil {
		t.Fatal(err)
	}
	names := calleeSaved()
	for round := range 6 {
		c := new(regCheck)
		c.hdr[0], c.hdr[1] = uint64(address), uint64(round)
		sentinel := func(i int) uint64 { return 0x5a5a0000_5a000000 | uint64(round+1)<<32 | uint64(i+1)<<8 }
		n := len(names)
		for i := range 32 {
			c.sent[i] = sentinel(i)
		}
		for i := range 32 {
			c.vsent[i] = sentinel(100 + i)
		}
		if runtime.GOARCH == "ppc64le" {
			c.sent[n] = 0x00555000 // CR2-CR4 nonzero
		}
		CallForeign(checker, []uintptr{uintptr(unsafe.Pointer(c))})
		if got := uintptr(c.hdr[2]); got != uintptr(round)+1+uintptr(1) && got != uintptr(round)+1 {
			t.Fatalf("callback returned %d (hdr %v)", got, c.hdr[:4])
		}
		mask := ^uint64(0)
		if runtime.GOARCH == "386" {
			mask = 0xffffffff
		}
		for i, name := range names {
			if c.after[i]&mask != c.sent[i]&mask {
				t.Errorf("callee-saved %s = %#x after the callback, want %#x", name, c.after[i], c.sent[i])
			}
		}
		if runtime.GOARCH == "ppc64le" {
			if (c.after[n]^c.sent[n])&0x00fff000 != 0 {
				t.Errorf("CR2-CR4 = %#x after the callback, want %#x", c.after[n], c.sent[n])
			}
			for i := range 24 {
				if c.vafter[i] != c.vsent[i] {
					t.Errorf("V%d word %d = %#x after the callback, want %#x", 20+i/2, i%2, c.vafter[i], c.vsent[i])
				}
			}
		}
		runtime.KeepAlive(c)
	}
}

// clobberVectors runs code that destroys the callee-saved floating point and
// vector registers Go does not preserve (ppc64le also V20-V31), as a Go
// callback may.
func clobberVectors() {
	clobberOnce.Do(func() {
		for _, code := range [][]byte{clobberFPCode, clobberVectorsCode} {
			if len(code) == 0 {
				continue
			}
			mem, err := Map(code)
			if err != nil {
				panic(err)
			}
			clobberAddrs = append(clobberAddrs, entry(mem))
		}
	})
	for _, a := range clobberAddrs {
		CallForeign(a, nil)
	}
}

var (
	clobberOnce  sync.Once
	clobberAddrs []uintptr
)

// TestCallbackStackPlacement checks where arm64 callbacks read stack
// arguments, against offsets written out by hand: AAPCS64 gives each an
// 8-byte slot, Apple packs them by natural size and alignment.
func TestCallbackStackPlacement(t *testing.T) {
	if runtime.GOARCH != "arm64" {
		t.Skip("arm64 placement")
	}
	var kinds []callbackKind
	for range 8 {
		kinds = append(kinds, kindInt64)
	}
	kinds = append(kinds, kindInt8, kindInt16, kindBool, kindInt32, kindPointer)
	for range 8 {
		kinds = append(kinds, kindFloat64)
	}
	kinds = append(kinds, kindFloat32, kindFloat64)
	want := []uint16{0, 8, 16, 24, 32, 40, 48}
	if runtime.GOOS == "darwin" {
		want = []uint16{0, 2, 4, 8, 16, 24, 32}
	}
	var got []uint16
	for _, a := range placeCallbackArgs(kinds) {
		if a.loc == locStack {
			got = append(got, a.index)
		}
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("stack offsets %v, want %v", got, want)
	}
}
