package execution

import (
	"encoding/binary"
	"runtime"
	"strconv"
	"sync"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/abi"
)

// The result path of a Go entry of several result words. A Go ABIInternal
// entry returns each integer or pointer word in the next integer result
// register and each float word in the next FP one (on 386, in ABI0's result
// area after the arguments), so one trampoline per target loads the argument
// registers as the float trampolines do, enters the code and stores every
// result register a Signature can use into a multiCall block, which the
// entry's multiPlan then reads word by word. Nothing here allocates and no
// reflection is involved.

// maxResultInts and maxResultFloats bound the result registers of a Go entry
// of several words (abi.ClassifyEntry's limits: loong64 has the most integer
// ones, every target at most eight FP ones); on 386, rgp holds the nine words
// of ABI0's result area.
const (
	maxResultInts   = 18
	maxResultFloats = 8
)

// multiCall is floatCall (the target and the argument registers) with the
// result registers a trampoline stores after the call. words is the argument
// words of the 386 frame (packGo386): its results follow them.
type multiCall struct {
	floatCall
	words uintptr
	rgp   [maxResultInts]uintptr
	rfp   [maxResultFloats]uint64
}

// The trampolines retain the block's address across CALL.
var multiCallBlocks = sync.Pool{New: func() any { return new(multiCall) }}

// A resultSlot says where one result word of a Go entry comes back.
type resultSlot struct {
	// index is the result register in its class (rfp for a float word, rgp
	// otherwise), or on 386 the byte offset in the result area.
	index  uint16
	bits   uint8
	float  bool
	signed bool
}

// multiPlan places the result words of a Go entry of several results; it is
// computed once when its Code is made.
type multiPlan struct {
	slots []resultSlot
	words int // native result words
}

// multiPlanOf returns the plan of an entry with options, nil unless it is a
// Go entry of several result words.
func multiPlanOf(options CodeOptions) *multiPlan {
	sig := options.Signature
	if len(sig.Results) < 2 || options.ABI != abi.Go {
		return nil
	}
	p := &multiPlan{slots: make([]resultSlot, len(sig.Results))}
	var offsets []int
	if strconv.IntSize == 32 {
		_, offsets = go386Offsets(sig.Params, sig.Results)
	}
	nextGP, nextFP := 0, 0
	for i, w := range sig.Results {
		s := resultSlot{bits: w.Bits, float: w.Kind == abi.WordFloat, signed: w.Kind == abi.WordSigned}
		switch {
		case offsets != nil:
			s.index = uint16(offsets[i] - offsets[0])
		case s.float:
			s.index = uint16(nextFP)
			nextFP++
		default:
			s.index = uint16(nextGP)
			nextGP++
		}
		p.slots[i] = s
		p.words += nativeWords(w)
	}
	return p
}

// fillMulti places c's entry and the native words args of its parameters in
// block, packed into ABI0's frame on 386.
func (c *Code) fillMulti(block *multiCall, args []uintptr) {
	block.target = c.entry
	switch {
	case strconv.IntSize == 32:
		copy(block.gp[:], args)
		block.words = uintptr(packGo386At(c.options.Signature.Params, c.args386, &block.gp))
	case c.floats != nil:
		c.floats.fill(&block.floatCall, args)
	default:
		copy(block.gp[:], args)
	}
}

// extend returns the register word x of a result of the given width as the
// native word its kind makes of it.
func extend(x uintptr, bits uint8, signed bool) uintptr {
	if bits == 0 || int(bits) >= strconv.IntSize {
		return x
	}
	shift := uint(strconv.IntSize) - uint(bits)
	if signed {
		return uintptr(int(x<<shift) >> shift)
	}
	return x << shift >> shift
}

// store writes the result words of a finished call to results.
func (p *multiPlan) store(block *multiCall, results []uintptr) {
	k := 0
	if strconv.IntSize == 32 {
		area := (*[len(block.rgp) * 4]byte)(unsafe.Pointer(&block.rgp))
		for _, s := range p.slots {
			off := int(s.index)
			switch {
			case s.bits == 64:
				results[k] = uintptr(binary.LittleEndian.Uint32(area[off:]))
				results[k+1] = uintptr(binary.LittleEndian.Uint32(area[off+4:]))
				k += 2
				continue
			case s.bits == 32:
				results[k] = uintptr(binary.LittleEndian.Uint32(area[off:]))
			case s.bits == 16:
				results[k] = extend(uintptr(binary.LittleEndian.Uint16(area[off:])), 16, s.signed)
			default:
				results[k] = extend(uintptr(area[off]), 8, s.signed)
			}
			k++
		}
		return
	}
	for _, s := range p.slots {
		switch {
		case s.float && s.bits == 32:
			bits := block.rfp[s.index]
			if runtime.GOARCH == "ppc64le" {
				results[k] = uintptr(narrowDouble(bits))
			} else {
				results[k] = uintptr(uint32(bits))
			}
		case s.float:
			results[k] = uintptr(block.rfp[s.index])
		default:
			results[k] = extend(block.rgp[s.index], s.bits, s.signed)
		}
		k++
	}
}

// callMulti enters c, whose multi plan is non-nil, with args, a call
// admitted by the caller, and stores its result words in results (the
// length of which the caller has checked).
func (c *Code) callMulti(results, args []uintptr) error {
	if len(args) != c.argumentWords() {
		return ErrArity
	}
	var workspace uintptr
	if c.options.WorkspaceBytes != 0 {
		mem, err := Scratch(c.options.WorkspaceBytes)
		if err != nil {
			return err
		}
		defer FreeScratch(mem)
		workspace = uintptr(unsafe.Pointer(&mem[0]))
	}
	block := multiCallBlocks.Get().(*multiCall)
	c.fillMulti(block, args)
	enterResults(c.options.GoManaged, block, workspace)
	c.multi.store(block, results)
	*block = multiCall{}
	multiCallBlocks.Put(block)
	// A Words argument owns the Go memory its words address.
	runtime.KeepAlive(args)
	return nil
}

// go386ArgOffsets returns the ABI0 frame offsets of a 386 Go entry's
// parameter words, computed once with its Code, or nil for another entry.
func go386ArgOffsets(options CodeOptions) []int {
	if strconv.IntSize != 32 || options.ABI != abi.Go {
		return nil
	}
	offsets, _ := go386Offsets(options.Signature.Params, nil)
	return offsets
}
