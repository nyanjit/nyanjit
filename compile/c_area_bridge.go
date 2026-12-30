//go:build (linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile

import (
	"sync"
	"unsafe"
)

// The area bridge's Go side (stack_bridge.go has the protocol). Each call
// owns its buffer, so a callback that runs another bridged call takes
// another one.

// areaPoolLimit bounds the region a pooled buffer holds; a larger one
// takes a fresh buffer, which is dropped after the call. Pooled buffers
// come in classes from areaPoolMinimum bytes, doubling, plus 15 bytes of
// slack for the alignment to the region; a region aligned above 16 needs
// more slack, align - 1 bytes, which it takes from the class's bytes.
const (
	areaPoolMinimum = 128
	areaPoolClasses = 6
	areaPoolLimit   = areaPoolMinimum << (areaPoolClasses - 1)
	areaAlignment   = 16
)

// areaBuffer is a noscan buffer for a region copy.
type areaBuffer struct {
	bytes []byte
}

var areaPools [areaPoolClasses]sync.Pool

// areaBridgeEvent says what areaBridgeHook observes.
type areaBridgeEvent uint8

const (
	// areaFresh: a buffer allocated for one call, which no pool sees.
	areaFresh areaBridgeEvent = iota
	// areaPooled: a buffer taken from a pool.
	areaPooled
	// areaReturned: a pooled buffer cleared and about to be returned.
	areaReturned
)

// areaBridgeHook, when set, observes every buffer the bridge takes and
// returns, with all its bytes. Tests set it while no other bridged call
// runs.
var areaBridgeHook func(event areaBridgeEvent, buffer []byte)

// areaCall is one bridged call's state.
type areaCall struct {
	buffer *areaBuffer
	// pooled: buffer returns to areaPools[class].
	pooled bool
	class  int
	// data is the region's copy, congruent to raw modulo the region's
	// alignment.
	data []byte
	used int
	size uintptr
}

// areaClass returns the pool class of a size-byte region aligned to align
// bytes, or -1: the smallest class whose buffers hold size bytes and the
// align - 1 bytes of slack.
func areaClass(size, align uintptr) int {
	need := size + align - areaAlignment
	if size > areaPoolLimit || need > areaPoolLimit {
		return -1
	}
	class := 0
	for need > areaPoolMinimum<<class {
		class++
	}
	return class
}

// take sets c.data to a buffer of size bytes congruent to raw modulo align,
// a power of two of at least 16: a pooled one unless the function is
// hardened or the region too large.
func (c *areaCall) take(size, raw, align uintptr, hardened bool) {
	c.size, c.pooled, c.class = size, false, areaClass(size, align)
	if !hardened && c.class >= 0 {
		if b, _ := areaPools[c.class].Get().(*areaBuffer); b != nil {
			c.buffer, c.pooled = b, true
		} else {
			c.buffer, c.pooled = &areaBuffer{bytes: make([]byte, areaPoolMinimum<<c.class+areaAlignment-1)}, true
		}
		if hook := areaBridgeHook; hook != nil {
			hook(areaPooled, c.buffer.bytes)
		}
	} else {
		c.buffer = &areaBuffer{bytes: make([]byte, size+align-1)}
		if hook := areaBridgeHook; hook != nil {
			hook(areaFresh, c.buffer.bytes)
		}
	}
	base := uintptr(unsafe.Pointer(unsafe.SliceData(c.buffer.bytes)))
	off := int((raw - base) & (align - 1))
	c.data = c.buffer.bytes[off : off+int(size)]
	c.used = off + int(size)
}

// release returns a pooled buffer, cleared where the call used it.
func (c *areaCall) release() {
	if !c.pooled {
		return
	}
	clear(c.buffer.bytes[:c.used])
	if hook := areaBridgeHook; hook != nil {
		hook(areaReturned, c.buffer.bytes)
	}
	areaPools[c.class].Put(c.buffer)
	c.buffer, c.data = nil, nil
}

// enter copies the region into a buffer and returns the callee and the C
// arguments of the record, translated: words gets one native word per
// argument, two for a wide one (386).
func (c *areaCall) enter(region unsafe.Pointer, layout uint64, words []uintptr) (callee uintptr, n int) {
	size := uintptr(layout & areaLayoutMask)
	at := (*uint64)(unsafe.Add(region, uintptr(layout>>areaLayoutRecordShift&areaLayoutMask)))
	record := unsafe.Slice(at, areaRecordArguments+int(*(*uint64)(unsafe.Add(unsafe.Pointer(at), 8*areaRecordHeader))&0xff))
	// The region's address where the generated code stored the
	// arguments: a move since, in the bridge's prologue, shifts region
	// but not the words.
	raw := uintptr(record[areaRecordRaw])
	align := uintptr(areaAlignment)
	if shift := layout >> areaLayoutAlignShift & areaLayoutAlignMask; shift != 0 {
		align = 1 << shift
	}
	c.take(size, raw, align, layout&areaLayoutHardened != 0)
	copy(c.data, unsafe.Slice((*byte)(region), size))
	base := uintptr(unsafe.Pointer(unsafe.SliceData(c.data)))
	header := record[areaRecordHeader]
	count := int(header & 0xff)
	stack := uint16(header >> areaHeaderStackShift)
	maybe := uint16(header >> areaHeaderMaybeShift)
	wide := uint16(header >> areaHeaderWideShift)
	for k := range count {
		arg := record[areaRecordArguments+k]
		bit := uint16(1) << k
		if a := uintptr(arg); stack&bit != 0 || maybe&bit != 0 && a-raw <= size {
			arg = uint64(a - raw + base)
		}
		words[n] = uintptr(arg)
		n++
		if wide&bit != 0 {
			words[n] = uintptr(arg >> 32)
			n++
		}
	}
	return uintptr(record[areaRecordCallee]), n
}

// leave copies the buffer back through region, which the runtime has
// adjusted if the stack moved during the call, and releases the buffer.
func (c *areaCall) leave(region unsafe.Pointer) {
	copy(unsafe.Slice((*byte)(region), c.size), c.data)
	c.release()
}
