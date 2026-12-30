//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64 && (cgo || !nyanjit_no_fakecgo))

package execution

import (
	"math"
	"reflect"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// C ABI callbacks into Go.
//
// RegisterForeignCallback inspects fn once, computes where each parameter
// arrives under the target's C convention and hands out the address of a
// 32-byte stub that loads the callback's index into a scratch register and
// jumps to callbackEntry (callback_linux_*.s, callback_arm64.s).
// callbackEntry saves the C callee-saved registers, spills the argument
// registers into a callbackFrame on the C stack and enters the Go runtime
// through runtime.cgocallback with callbackDispatch, which runs on the
// calling goroutine (or on the extra M the runtime lends to a thread C
// created), decodes the frame, calls fn and stores the result in the frame;
// callbackEntry loads it into the result registers.
//
// Runtime coupling, all of it also relied on by cgo's crosscall2:
// runtime.cgocallback (and runtime.load_g where crosscall2 calls it), whose
// contract is that the thread is in a C call made by runtime.cgocall or is a
// thread without an M, which cgocallback binds and releases around each
// callback. A panic in fn unwinds through the C frames to the Go caller of
// the C call.

const (
	callbackStubSize = 32
	// maxCallbacks bounds the registrations of a process: the table is 256
	// chunks of 256 entries.
	maxCallbacks = 1 << 16
	chunkEntries = 256
)

// callbackFrame is the block callbackEntry builds on the C stack. Its layout
// is shared with the assembly through go_asm.h. ints and floats hold the
// argument registers in order (callback_linux_$GOARCH.go and
// callback_arm64.go give their counts), stack points at the first
// stack-passed argument.
type callbackFrame struct {
	index   uintptr
	stack   unsafe.Pointer
	ints    [callbackIntRegs]uintptr
	floats  [callbackFloatRegs]uint64
	result  [2]uintptr // EAX:EDX on 386, else the first word only
	fresult uint64     // the floating point result register's contents
	rkind   uintptr    // 386: 1 loads fresult as binary32, 2 as binary64
}

type callbackKind uint8

const (
	kindBool callbackKind = iota + 1
	kindInt8
	kindInt16
	kindInt32
	kindInt64
	kindUint8
	kindUint16
	kindUint32
	kindUint64
	kindPointer
	kindFloat32
	kindFloat64
)

func (k callbackKind) float() bool { return k == kindFloat32 || k == kindFloat64 }

// size is the bytes a value of kind k takes in memory.
func (k callbackKind) size() int {
	switch k {
	case kindBool, kindInt8, kindUint8:
		return 1
	case kindInt16, kindUint16:
		return 2
	case kindInt32, kindUint32, kindFloat32:
		return 4
	case kindPointer:
		return callbackWordSize
	}
	return 8
}

// callbackPackedStack reports Apple's arm64 convention (darwin builds this
// file on arm64 only): arguments beyond the registers take the stack by
// their natural size and alignment, not in 8-byte slots as in AAPCS64.
const callbackPackedStack = runtime.GOOS == "darwin"

// wide reports a value of two 32-bit words on a 32-bit target.
func (k callbackKind) wide() bool {
	return callbackWordSize == 4 && (k == kindInt64 || k == kindUint64 || k == kindFloat64)
}

type callbackLoc uint8

const (
	locInt   callbackLoc = iota // frame.ints[index]
	locFloat                    // frame.floats[index]
	locStack                    // byte offset index from frame.stack
)

type callbackArg struct {
	kind  callbackKind
	loc   callbackLoc
	index uint16
}

type callbackInfo struct {
	fn      reflect.Value
	args    []callbackArg
	types   []reflect.Type
	result  callbackKind // 0: none
	fastN   int8         // 0..4: func(uintptr x fastN) uintptr; -1: use reflect
	fast    [4]callbackArg
	f0      func() uintptr
	f1      func(uintptr) uintptr
	f2      func(uintptr, uintptr) uintptr
	f3      func(uintptr, uintptr, uintptr) uintptr
	f4      func(uintptr, uintptr, uintptr, uintptr) uintptr
	returns bool
}

type callbackChunk [chunkEntries]atomic.Pointer[callbackInfo]

var callbacks struct {
	mu    sync.Mutex
	count int
	pages []uintptr
	table [maxCallbacks / chunkEntries]atomic.Pointer[callbackChunk]
	stubs int // stubs per page
}

// callbackEntryABI0 is the address of callbackEntry (callback_linux_*.s,
// callback_arm64.s) and callbackDispatchFV a func value of callbackDispatch,
// whose first word is the ABIInternal entry cgocallback calls.
var (
	callbackEntryABI0  uintptr
	callbackDispatchFV = callbackDispatch
)

func registerForeignCallback(fn any) (uintptr, error) {
	info, ok := newCallbackInfo(fn)
	if !ok {
		return 0, ErrInvalidCallback
	}
	if !foreignSupported() {
		return 0, foreignUnavailable()
	}
	callbacks.mu.Lock()
	defer callbacks.mu.Unlock()
	if callbacks.count >= maxCallbacks {
		return 0, ErrInvalidCallback
	}
	if callbacks.stubs == 0 {
		callbacks.stubs = pageSize() / callbackStubSize
	}
	index := callbacks.count
	if index%callbacks.stubs == 0 {
		page, err := mapCallbackPage(index, callbacks.stubs)
		if err != nil {
			return 0, err
		}
		callbacks.pages = append(callbacks.pages, page)
	}
	chunk := callbacks.table[index/chunkEntries].Load()
	if chunk == nil {
		chunk = new(callbackChunk)
		callbacks.table[index/chunkEntries].Store(chunk)
	}
	chunk[index%chunkEntries].Store(info)
	callbacks.count++
	return callbacks.pages[index/callbacks.stubs] + uintptr(index%callbacks.stubs)*callbackStubSize, nil
}

// mapCallbackPage maps a read-execute page of stubs for the indices from
// first, as many as it holds (those past maxCallbacks are never handed out).
func mapCallbackPage(first, n int) (uintptr, error) {
	code := make([]byte, n*callbackStubSize)
	for i := range n {
		stub := code[i*callbackStubSize : (i+1)*callbackStubSize]
		for j := range stub {
			stub[j] = 0xcc
		}
		writeCallbackStub(stub, uintptr(first+i), callbackEntryABI0)
	}
	mem, err := mapCode(code, nil)
	if err != nil {
		return 0, err
	}
	return entry(mem), nil
}

func kindOf(t reflect.Type) (callbackKind, bool) {
	switch t.Kind() {
	case reflect.Bool:
		return kindBool, true
	case reflect.Int8:
		return kindInt8, true
	case reflect.Int16:
		return kindInt16, true
	case reflect.Int32:
		return kindInt32, true
	case reflect.Int64:
		return kindInt64, true
	case reflect.Int:
		if t.Size() == 4 {
			return kindInt32, true
		}
		return kindInt64, true
	case reflect.Uint8:
		return kindUint8, true
	case reflect.Uint16:
		return kindUint16, true
	case reflect.Uint32:
		return kindUint32, true
	case reflect.Uint64:
		return kindUint64, true
	case reflect.Uint, reflect.Uintptr:
		if t.Size() == 4 {
			return kindUint32, true
		}
		return kindUint64, true
	case reflect.Pointer, reflect.UnsafePointer:
		return kindPointer, true
	case reflect.Float32:
		return kindFloat32, true
	case reflect.Float64:
		return kindFloat64, true
	}
	return 0, false
}

func newCallbackInfo(fn any) (*callbackInfo, bool) {
	v := reflect.ValueOf(fn)
	if !v.IsValid() || v.Kind() != reflect.Func || v.IsNil() {
		return nil, false
	}
	t := v.Type()
	if t.IsVariadic() || t.NumOut() > 1 {
		return nil, false
	}
	info := &callbackInfo{fn: v, fastN: -1}
	kinds := make([]callbackKind, t.NumIn())
	info.types = make([]reflect.Type, t.NumIn())
	for i := range kinds {
		k, ok := kindOf(t.In(i))
		if !ok {
			return nil, false
		}
		kinds[i] = k
		info.types[i] = t.In(i)
	}
	if t.NumOut() == 1 {
		k, ok := kindOf(t.Out(0))
		if !ok {
			return nil, false
		}
		info.result, info.returns = k, true
	}
	info.args = placeCallbackArgs(kinds)
	uintptrType := reflect.TypeFor[uintptr]()
	if info.returns && t.Out(0) == uintptrType && len(kinds) <= 4 {
		fast := true
		for i := range kinds {
			fast = fast && t.In(i) == uintptrType
		}
		if fast {
			info.fastN = int8(len(kinds))
			copy(info.fast[:], info.args)
			switch f := fn.(type) {
			case func() uintptr:
				info.f0 = f
			case func(uintptr) uintptr:
				info.f1 = f
			case func(uintptr, uintptr) uintptr:
				info.f2 = f
			case func(uintptr, uintptr, uintptr) uintptr:
				info.f3 = f
			case func(uintptr, uintptr, uintptr, uintptr) uintptr:
				info.f4 = f
			default:
				info.fastN = -1
			}
		}
	}
	return info, true
}

// placeCallbackArgs computes where each parameter arrives.
func placeCallbackArgs(kinds []callbackKind) []callbackArg {
	args := make([]callbackArg, len(kinds))
	ni, nf, ns := 0, 0, 0 // registers used and stack words (slots on ppc64le, bytes on darwin)
	for i, k := range kinds {
		a := callbackArg{kind: k}
		switch {
		case callbackSlots: // ppc64le: one slot per parameter
			slot := ni
			switch {
			case k.float() && nf < callbackFloatRegs:
				a.loc, a.index = locFloat, uint16(nf)
				nf++
				ni++
			case slot < callbackIntRegs:
				a.loc, a.index = locInt, uint16(slot)
				ni++
			default:
				a.loc, a.index = locStack, uint16((slot-callbackIntRegs)*8)
				ni++
			}
		case callbackIntRegs == 0: // 386: everything on the stack
			a.loc, a.index = locStack, uint16(ns*4)
			ns++
			if k.wide() {
				ns++
			}
		case k.float() && nf < callbackFloatRegs:
			a.loc, a.index = locFloat, uint16(nf)
			nf++
		case k.float() && callbackFloatInInt && ni < callbackIntRegs:
			a.loc, a.index = locInt, uint16(ni)
			ni++
		case !k.float() && ni < callbackIntRegs:
			a.loc, a.index = locInt, uint16(ni)
			ni++
		case callbackPackedStack: // ns counts bytes
			size := k.size()
			ns = (ns + size - 1) &^ (size - 1)
			a.loc, a.index = locStack, uint16(ns)
			ns += size
		default:
			a.loc, a.index = locStack, uint16(ns*8)
			ns++
		}
		args[i] = a
	}
	return args
}

// word returns the bits of argument a as C passed them; narrow values still
// carry whatever the caller left above their width.
func (f *callbackFrame) word(a callbackArg) uint64 {
	switch a.loc {
	case locInt:
		return uint64(f.ints[a.index])
	case locFloat:
		return f.floats[a.index]
	}
	p := unsafe.Add(f.stack, int(a.index))
	if callbackPackedStack {
		switch a.kind.size() {
		case 1:
			return uint64(*(*uint8)(p))
		case 2:
			return uint64(*(*uint16)(p))
		case 4:
			return uint64(*(*uint32)(p))
		}
	}
	if callbackWordSize == 4 {
		if a.kind.wide() {
			return uint64(*(*uint32)(p)) | uint64(*(*uint32)(unsafe.Add(p, 4)))<<32
		}
		return uint64(*(*uint32)(p))
	}
	return *(*uint64)(p)
}

func callbackDispatch(f *callbackFrame) {
	info := callbacks.table[f.index/chunkEntries].Load()[f.index%chunkEntries].Load()
	switch info.fastN {
	case 0:
		f.result[0] = info.f0()
		return
	case 1:
		f.result[0] = info.f1(uintptr(f.word(info.fast[0])))
		return
	case 2:
		f.result[0] = info.f2(uintptr(f.word(info.fast[0])), uintptr(f.word(info.fast[1])))
		return
	case 3:
		f.result[0] = info.f3(uintptr(f.word(info.fast[0])), uintptr(f.word(info.fast[1])), uintptr(f.word(info.fast[2])))
		return
	case 4:
		f.result[0] = info.f4(uintptr(f.word(info.fast[0])), uintptr(f.word(info.fast[1])), uintptr(f.word(info.fast[2])), uintptr(f.word(info.fast[3])))
		return
	}
	callbackReflect(info, f)
}

func callbackReflect(info *callbackInfo, f *callbackFrame) {
	in := make([]reflect.Value, len(info.args))
	for i, a := range info.args {
		in[i] = callbackValue(info.types[i], a, f.word(a))
	}
	out := info.fn.Call(in)
	if info.returns {
		callbackStoreResult(f, info.result, out[0])
	}
}

// callbackValue builds the parameter of type t from the bits word, narrowing
// by the parameter's own width: C leaves the upper bits unspecified.
func callbackValue(t reflect.Type, a callbackArg, word uint64) reflect.Value {
	v := reflect.New(t).Elem()
	switch a.kind {
	case kindBool:
		v.SetBool(word&0xff != 0)
	case kindInt8:
		v.SetInt(int64(int8(word)))
	case kindInt16:
		v.SetInt(int64(int16(word)))
	case kindInt32:
		v.SetInt(int64(int32(word)))
	case kindInt64:
		v.SetInt(int64(word))
	case kindUint8:
		v.SetUint(uint64(uint8(word)))
	case kindUint16:
		v.SetUint(uint64(uint16(word)))
	case kindUint32:
		v.SetUint(uint64(uint32(word)))
	case kindUint64:
		v.SetUint(word)
	case kindPointer:
		p := uintptr(word)
		ptr := *(*unsafe.Pointer)(unsafe.Pointer(&p))
		if t.Kind() == reflect.UnsafePointer {
			v.SetPointer(ptr)
		} else {
			v.Set(reflect.NewAt(t.Elem(), ptr).Convert(t))
		}
	case kindFloat32:
		v.SetFloat(float64(callbackFloat32(word, a)))
	case kindFloat64:
		v.SetFloat(math.Float64frombits(word))
	}
	return v
}

func callbackFloat32(word uint64, a callbackArg) float32 {
	if callbackFloat32AsDouble && a.loc == locFloat {
		return float32(math.Float64frombits(word))
	}
	return math.Float32frombits(uint32(word))
}

// callbackStoreResult leaves r, of kind k, in the frame as the C result
// registers expect it.
func callbackStoreResult(f *callbackFrame, k callbackKind, r reflect.Value) {
	switch k {
	case kindBool:
		var w uintptr
		if r.Bool() {
			w = 1
		}
		f.result[0] = w
	case kindInt8:
		f.result[0] = uintptr(int64(int8(r.Int())))
	case kindInt16:
		f.result[0] = uintptr(int64(int16(r.Int())))
	case kindInt32:
		f.result[0] = uintptr(int64(int32(r.Int())))
	case kindInt64:
		callbackStore64(f, uint64(r.Int()))
	case kindUint8:
		f.result[0] = uintptr(uint8(r.Uint()))
	case kindUint16:
		f.result[0] = uintptr(uint16(r.Uint()))
	case kindUint32:
		w := uint32(r.Uint())
		if callbackSignExtend32 {
			f.result[0] = uintptr(int64(int32(w)))
		} else {
			f.result[0] = uintptr(w)
		}
	case kindUint64:
		callbackStore64(f, r.Uint())
	case kindPointer:
		if r.Kind() == reflect.UnsafePointer {
			f.result[0] = uintptr(r.UnsafePointer())
		} else {
			f.result[0] = r.Pointer()
		}
	case kindFloat32:
		f.fresult, f.rkind = callbackFloat32Result(math.Float32bits(float32(r.Float())))
	case kindFloat64:
		f.fresult, f.rkind = math.Float64bits(r.Float()), 2
	}
}

func callbackStore64(f *callbackFrame, w uint64) {
	f.result[0] = uintptr(w)
	if callbackWordSize == 4 {
		f.result[1] = uintptr(w >> 32)
	}
}
