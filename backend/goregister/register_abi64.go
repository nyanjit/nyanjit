//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// These layouts mirror runtime/symtab.go moduledata and runtime/runtime2.go
// _func for the supported Go release families.
type jitPCHeader struct {
	magic          uint32
	pad1, pad2     uint8
	minLC, ptrSize uint8
	nfunc, nfiles  uintptr
	unused         uintptr
	funcnameOffset uintptr
	cuOffset       uintptr
	filetabOffset  uintptr
	pctabOffset    uintptr
	pclnOffset     uintptr
}

type jitFuncTab struct {
	entryoff uint32
	funcoff  uint32
}

type jitBitvector struct {
	n        int32
	bytedata *byte
}

type jitModulePrefix struct {
	pcHeader     *jitPCHeader
	funcnametab  []byte
	cutab        []uint32
	filetab      []byte
	pctab        []byte
	pclntable    []byte
	ftab         []jitFuncTab
	findfunctab  uintptr
	minpc, maxpc uintptr

	text, etext           uintptr
	noptrdata, enoptrdata uintptr
	data, edata           uintptr
	bss, ebss             uintptr
	noptrbss, enoptrbss   uintptr
	covctrs, ecovctrs     uintptr
	end, gcdata, gcbss    uintptr
}

type jitModuleData126 struct {
	jitModulePrefix
	types, etypes uintptr
	rodata        uintptr
	gofunc        uintptr
	epclntab      uintptr

	textsectmap  []byte // nil; same slice layout as []runtime.textsect
	typelinks    []int32
	itablinks    []unsafe.Pointer
	ptab         []byte // nil; same slice layout as []runtime.ptabEntry
	pluginpath   string
	pkghashes    []byte // nil; same slice layout as []runtime.modulehash
	inittasks    []unsafe.Pointer
	modulename   string
	modulehashes []byte // nil; same slice layout as []runtime.modulehash
	hasmain      uint8
	bad          bool
	gcdatamask   jitBitvector
	gcbssmask    jitBitvector
	typemap      map[int32]unsafe.Pointer
	next         *jitModuleData126
}

type jitModuleData127 struct {
	jitModulePrefix
	types, typedesclen, etypes uintptr
	itaboffset, itabsize       uintptr
	rodata                     uintptr
	gofunc                     uintptr
	epclntab                   uintptr

	textsectmap  []byte // nil; same slice layout as []runtime.textsect
	ptab         []byte // nil; same slice layout as []runtime.ptabEntry
	pluginpath   string
	pkghashes    []byte // nil; same slice layout as []runtime.modulehash
	inittasks    []unsafe.Pointer
	modulename   string
	modulehashes []byte // nil; same slice layout as []runtime.modulehash
	hasmain      uint8
	bad          bool
	gcdatamask   jitBitvector
	gcbssmask    jitBitvector
	typemap      map[unsafe.Pointer]unsafe.Pointer
	next         *jitModuleData127
}

//go:linkname jitLastModule runtime.lastmoduledatap
var jitLastModule unsafe.Pointer

// Capture the executable module before any JIT/plugin modules are appended.
var jitRuntimeModule = jitLastModule

//go:linkname jitPluginLastModuleInit plugin.lastmoduleinit
func jitPluginLastModuleInit() (string, map[string]any, []unsafe.Pointer, string)

type jitRegisteredModule struct {
	module   unsafe.Pointer
	layout   runtimeLayout
	storage  []byte
	code     []byte
	metadata []byte
	lookup   []byte
	funcdata []byte
	name     string
	pinner   runtime.Pinner
}

var jitRegistry struct {
	sync.Mutex
	modules []*jitRegisteredModule
}
var jitModuleSequence atomic.Uint64

var registrationLimit = MaxRegisteredFunctions

// RegisteredFunctions returns permanent registrations and their process limit.
func RegisteredFunctions() (used, limit int) {
	jitRegistry.Lock()
	defer jitRegistry.Unlock()
	return len(jitRegistry.modules), registrationLimit
}

// IsRegisteredPC reports whether pc belongs to any permanently registered JIT
// mapping, independently of its chosen function name.
func IsRegisteredPC(pc uintptr) bool {
	jitRegistry.Lock()
	defer jitRegistry.Unlock()
	for _, m := range jitRegistry.modules {
		start := uintptr(unsafe.Pointer(&m.code[0]))
		if pc >= start && pc-start < uintptr(len(m.code)) {
			return true
		}
	}
	return false
}

var jitEmptyGCProg = [1]byte{0}

// moduleSlabBytes is the size of each mapping that moduledata mirrors are
// carved from.
const moduleSlabBytes = 256 << 10

// moduleSlab packs the moduledata mirrors into shared anonymous mappings,
// outside the Go heap, in registration order. The runtime's findmoduledatap
// walks the module list on every lookup of a PC outside the executable,
// which includes every signal that lands outside Go code, and visits each
// mirror's text bounds and next pointer: packed, the walk crosses a few
// pages instead of one page per module. Mirrors are never unmapped.
var moduleSlab struct {
	sync.Mutex
	chunk []byte
	free  [][]byte // mirrors returned before publication
}

// allocModuleStorage returns zeroed storage for one moduledata mirror.
func allocModuleStorage(size int) ([]byte, error) {
	moduleSlab.Lock()
	defer moduleSlab.Unlock()
	size = (size + 63) &^ 63
	for i, b := range moduleSlab.free {
		if len(b) == size {
			moduleSlab.free = append(moduleSlab.free[:i], moduleSlab.free[i+1:]...)
			clear(b)
			return b, nil
		}
	}
	if len(moduleSlab.chunk) < size {
		chunk, err := syscall.Mmap(-1, 0, max(moduleSlabBytes, size),
			syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_PRIVATE|syscall.MAP_ANON)
		if err != nil {
			return nil, err
		}
		moduleSlab.chunk = chunk
	}
	b := moduleSlab.chunk[:size:size]
	moduleSlab.chunk = moduleSlab.chunk[size:]
	return b, nil
}

// freeModuleStorage takes back a mirror the runtime never saw.
func freeModuleStorage(b []byte) {
	moduleSlab.Lock()
	moduleSlab.free = append(moduleSlab.free, b)
	moduleSlab.Unlock()
}

type runtimeLayout uint8

const (
	layoutUnknown runtimeLayout = iota
	layout126
	layout127
)

func layoutForVersion(version string) runtimeLayout {
	for _, candidate := range []struct {
		prefix string
		layout runtimeLayout
	}{{"go1.26", layout126}, {"go1.27", layout127}} {
		if version == candidate.prefix {
			return candidate.layout
		}
		if patch, ok := strings.CutPrefix(version, candidate.prefix+"."); ok {
			if _, err := strconv.ParseUint(patch, 10, 32); err == nil {
				return candidate.layout
			}
		}
	}
	return layoutUnknown
}

func validRuntimeAnchor(layout runtimeLayout, module unsafe.Pointer) bool {
	if module == nil {
		return false
	}
	prefix := (*jitModulePrefix)(module)
	if prefix.pcHeader == nil || prefix.pcHeader.magic != 0xfffffff1 ||
		prefix.pcHeader.ptrSize != uint8(unsafe.Sizeof(uintptr(0))) || int(prefix.pcHeader.minLC) != pcQuantum() {
		return false
	}
	switch layout {
	case layout126:
		return (*jitModuleData126)(module).next == nil
	case layout127:
		return (*jitModuleData127)(module).next == nil
	default:
		return false
	}
}

// Supported reports whether the running Go release has a known module layout.
func Supported() bool { return layoutForVersion(runtime.Version()) != layoutUnknown }

func pcQuantum() int {
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "ppc64le" || runtime.GOARCH == "loong64" {
		return 4
	}
	if runtime.GOARCH == "riscv64" {
		return 2
	}
	return 1
}

func encodePCValues(length int, points []SPPoint) ([]byte, error) {
	quantum := pcQuantum()
	if length <= 0 || length%quantum != 0 || len(points) == 0 || points[0].PC != 0 {
		return nil, ErrInvalidFrame
	}
	var result []byte
	var tmp [binary.MaxVarintLen32]byte
	previous := int32(-1)
	for i := 0; i < len(points); {
		point := points[i]
		value := int32(point.Delta)
		// A zero change ends the runtime's table, so one entry covers the
		// following points that repeat its value.
		next := i + 1
		for next < len(points) && int32(points[next].Delta) == value {
			if points[next].PC <= points[next-1].PC {
				return nil, ErrInvalidFrame
			}
			next++
		}
		end := length
		if next < len(points) {
			end = points[next].PC
		}
		if point.PC < 0 || point.PC >= end || end > length || point.PC%quantum != 0 || end%quantum != 0 {
			return nil, ErrInvalidFrame
		}
		change := value - previous
		encoded := uint32(change<<1) ^ uint32(change>>31)
		n := binary.PutUvarint(tmp[:], uint64(encoded))
		result = append(result, tmp[:n]...)
		n = binary.PutUvarint(tmp[:], uint64((end-point.PC)/quantum))
		result = append(result, tmp[:n]...)
		previous = value
		i = next
	}
	return append(result, 0), nil
}

func align8(value int) int { return (value + 7) &^ 7 }

// maxSplitFrameBytes bounds a Splittable frame: the runtime grows the
// goroutine stack to hold it, so only a sanity bound applies.
const maxSplitFrameBytes = 1 << 20

// minFunctionBytes is the linker's MINFUNC: findfunctab's 256-byte
// subbuckets can then index at most 256 functions per 4,096-byte bucket.
const minFunctionBytes = 16

// The findfunctab geometry of runtime/symtab.go (abi.FuncTabBucketSize).
const (
	funcTabBucketBytes    = 4096
	funcTabSubbuckets     = 16
	funcTabSubbucketBytes = funcTabBucketBytes / funcTabSubbuckets
)

// nosplitFrameLimit is the largest frame of a function without a split
// prologue, which runs in Go's 800-byte nosplit allowance.
func nosplitFrameLimit() int {
	switch runtime.GOARCH {
	case "amd64", "arm64", "loong64", "riscv64":
		// Leave 160 bytes of Go's 800-byte nosplit reserve for gateways.
		// LoongArch/RISC-V morestack switches to g0 without a user-stack
		// frame; outgoing argument homes count toward FrameBytes already.
		// The LoongArch invocation gateway uses 40 bytes and automatic
		// NOSPLIT leaves have at most 120 bytes (strictly < StackSmall=128).
		return 640
	case "ppc64le":
		return 640
	}
	return 240
}

// validFrames checks that frames describe functions covering code in order.
func validFrames(layout runtimeLayout, code []byte, frames []Frame) error {
	frameAlignment := int(unsafe.Sizeof(uintptr(0)))
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "riscv64" || runtime.GOARCH == "loong64" {
		frameAlignment = 16
	}
	if len(code) == 0 || len(frames) == 0 || len(frames) > len(code)/minFunctionBytes+1 ||
		len(code)%pcQuantum() != 0 || uint64(len(code)) > uint64(^uint32(0)) {
		return ErrInvalidFrame
	}
	next := 0
	for i := range frames {
		info := &frames[i]
		limit := nosplitFrameLimit()
		if info.Splittable {
			if !splitPrologues || !verifiedLayout(layout) {
				return ErrUnsupported
			}
			limit = maxSplitFrameBytes
		}
		if !info.PointerFree || info.Offset != next || info.CodeBytes <= 0 ||
			info.CodeBytes > len(code)-info.Offset || info.CodeBytes%pcQuantum() != 0 ||
			len(frames) > 1 && i+1 < len(frames) && info.CodeBytes < minFunctionBytes ||
			info.FrameBytes < 0 || info.FrameBytes > limit || info.FrameBytes%frameAlignment != 0 ||
			info.ArgBytes < 0 || info.ArgBytes > 4096 || info.ArgBytes%frameAlignment != 0 ||
			strings.IndexByte(info.Name, 0) >= 0 {
			return ErrInvalidFrame
		}
		for _, point := range info.SP {
			if point.Delta < 0 || point.Delta > info.FrameBytes {
				return ErrInvalidFrame
			}
		}
		if len(info.AsyncSafe) != 0 {
			if err := validAsyncSafe(layout, info); err != nil {
				return err
			}
		}
		if info.Splittable {
			// The assertion is checked: the function must begin with a
			// stack check that covers its frame.
			if covers, ok := splitCheckCovers(runtime.GOARCH, code[info.Offset:info.Offset+info.CodeBytes]); !ok || covers < info.FrameBytes {
				return ErrInvalidFrame
			}
		}
		next += info.CodeBytes
	}
	if next != len(code) {
		return ErrInvalidFrame
	}
	return nil
}

// functionTables are one function's PC value tables, appended to pctab.
type functionTables struct {
	pcsp, unsafePC, stackPC, unknownPC int
}

func appendFunctionTables(pctab []byte, info *Frame) ([]byte, functionTables, error) {
	var offsets functionTables
	for _, table := range []struct {
		offset *int
		points []SPPoint
	}{
		{&offsets.pcsp, info.SP},
		{&offsets.unsafePC, unsafePoints(info)},
		{&offsets.stackPC, []SPPoint{{PC: 0, Delta: 0}}},
		{&offsets.unknownPC, []SPPoint{{PC: 0, Delta: -1}}},
	} {
		encoded, err := encodePCValues(info.CodeBytes, table.points)
		if err != nil {
			return nil, functionTables{}, err
		}
		*table.offset = len(pctab)
		pctab = append(pctab, encoded...)
	}
	return pctab, offsets, nil
}

// verifiedLayout reports whether the runtime of layout has the protocols
// beyond module registration verified: the split prologue's (g.stackguard0's
// offset, Go's 800-byte nosplit allowance, runtime.morestack_noctxt's link
// convention and the spill area; split_on.go) and the asynchronous
// preemption contract (asyncPreemptible). Go 1.26 and 1.27 keep both
// unchanged. To support another release, check those against its runtime
// (runtime/stack.go, runtime2.go, asm_<arch>.s morestack, preempt.go,
// preempt_<arch>.s, signal_<arch>.go, traceback.go) and add its layout here,
// with the go1.N constraints of split_on.go and the negated ones of
// split_off.go, and compile's asyncPreemptionRelease.
func verifiedLayout(layout runtimeLayout) bool {
	return layout == layout126 || layout == layout127
}

// asyncPreemptible reports whether frames may register async-safe ranges
// for the runtime of layout. The runtime contract they rely on (the
// conditions of isAsyncSafePoint, the registers each asyncPreempt saves,
// the stores each signal context's pushCall makes below SP, the unwinder's
// rules for an injected call, and that an asynchronous stop neither moves
// nor shrinks the stack) is verified for Go 1.26 and 1.27 (verifiedLayout).
func asyncPreemptible(layout runtimeLayout) bool { return verifiedLayout(layout) }

// validAsyncSafe checks a frame's AsyncSafe ranges: sorted, disjoint,
// non-empty, at PC-quantum boundaries and inside its code, on a runtime
// whose preemption protocol is verified.
func validAsyncSafe(layout runtimeLayout, info *Frame) error {
	if !asyncPreemptible(layout) {
		return ErrUnsupported
	}
	quantum, end := pcQuantum(), 0
	for _, r := range info.AsyncSafe {
		if r.Start < end || r.End <= r.Start || r.End > info.CodeBytes || r.Start%quantum != 0 || r.End%quantum != 0 {
			return ErrInvalidFrame
		}
		end = r.End
	}
	return nil
}

// unsafePoints is a frame's PCDATA_UnsafePoint table: abi.UnsafePointUnsafe
// (-2) everywhere but its AsyncSafe ranges, which are abi.UnsafePointSafe
// (-1). Adjacent ranges merge.
func unsafePoints(info *Frame) []SPPoint {
	if len(info.AsyncSafe) == 0 {
		return []SPPoint{{PC: 0, Delta: -2}}
	}
	points := make([]SPPoint, 0, 2*len(info.AsyncSafe)+1)
	at := 0
	for _, r := range info.AsyncSafe {
		switch {
		case r.Start > at:
			points = append(points, SPPoint{PC: at, Delta: -2}, SPPoint{PC: r.Start, Delta: -1})
		case len(points) == 0:
			points = append(points, SPPoint{PC: r.Start, Delta: -1})
		}
		at = r.End
	}
	if at < info.CodeBytes {
		points = append(points, SPPoint{PC: at, Delta: -2})
	}
	return points
}

// findFuncTab builds the runtime's findfunctab for functions starting at
// entries within length bytes, as cmd/link's findfunctab does: each
// subbucket names the first function overlapping it, as a delta from its
// bucket's first.
func findFuncTab(entries []int, length int) []byte {
	buckets := (length + funcTabBucketBytes - 1) / funcTabBucketBytes
	indexes := make([]int, buckets*funcTabSubbuckets)
	for i := range indexes {
		indexes[i] = len(entries)
	}
	for i, start := range entries {
		end := length
		if i+1 < len(entries) {
			end = entries[i+1]
		}
		for pc := start; pc < end; pc += funcTabSubbucketBytes {
			indexes[pc/funcTabSubbucketBytes] = min(indexes[pc/funcTabSubbucketBytes], i)
		}
		last := (end - 1) / funcTabSubbucketBytes
		indexes[last] = min(indexes[last], i)
	}
	table := make([]byte, buckets*(4+funcTabSubbuckets))
	for b := range buckets {
		base := indexes[b*funcTabSubbuckets]
		binary.NativeEndian.PutUint32(table[b*(4+funcTabSubbuckets):], uint32(base))
		for j := range funcTabSubbuckets {
			table[b*(4+funcTabSubbuckets)+4+j] = uint8(indexes[b*funcTabSubbuckets+j] - base)
		}
	}
	return table
}

func newJITModule(layout runtimeLayout, code []byte, frames []Frame) (*jitRegisteredModule, error) {
	if err := validFrames(layout, code, frames); err != nil {
		return nil, err
	}
	pctab := []byte{0} // A zero offset means an absent PC table.
	tables := make([]functionTables, len(frames))
	for i := range frames {
		var err error
		if pctab, tables[i], err = appendFunctionTables(pctab, &frames[i]); err != nil {
			return nil, err
		}
	}

	// pclntable: nfunc+1 functab entries, the last one the end of the code,
	// then each function's _func with its two PC data and two funcdata
	// offsets, aligned to 8 bytes.
	const funcSize = 44 + 2*4 + 2*4
	n := len(frames)
	funcOff := align8(8 * (n + 1))
	functab := make([]byte, funcOff+n*align8(funcSize))
	names := []byte{0}
	entries := make([]int, n)
	for i := range frames {
		info := &frames[i]
		entries[i] = info.Offset
		off := funcOff + i*align8(funcSize)
		binary.NativeEndian.PutUint32(functab[8*i:], uint32(info.Offset))
		binary.NativeEndian.PutUint32(functab[8*i+4:], uint32(off))
		functionName := info.Name
		if functionName == "" {
			functionName = "goregister.generated"
		}
		fn := functab[off:]
		binary.NativeEndian.PutUint32(fn[0:], uint32(info.Offset))
		binary.NativeEndian.PutUint32(fn[4:], uint32(len(names))) // name offset zero means unnamed
		names = append(append(names, functionName...), 0)
		binary.NativeEndian.PutUint32(fn[8:], uint32(info.ArgBytes))
		binary.NativeEndian.PutUint32(fn[16:], uint32(tables[i].pcsp))
		binary.NativeEndian.PutUint32(fn[20:], uint32(tables[i].unknownPC))
		binary.NativeEndian.PutUint32(fn[24:], uint32(tables[i].unknownPC))
		binary.NativeEndian.PutUint32(fn[28:], 2)          // unsafe point and stack-map index
		binary.NativeEndian.PutUint32(fn[32:], ^uint32(0)) // no compilation unit
		if len(info.AsyncSafe) == 0 {
			fn[41] = 4 // abi.FuncFlagAsm: no asynchronous preemption
		}
		fn[43] = 2 // argument and local pointer maps
		binary.NativeEndian.PutUint32(fn[44:], uint32(tables[i].unsafePC))
		binary.NativeEndian.PutUint32(fn[48:], uint32(tables[i].stackPC))
	}
	binary.NativeEndian.PutUint32(functab[8*n:], uint32(len(code)))
	// Both maps have one entry and zero pointer bits. Managed pointers are
	// excluded until value types and liveness are available.
	funcdata := make([]byte, 8)
	binary.NativeEndian.PutUint32(funcdata, 1)

	files := []byte("?\x00")
	headerSize := int(unsafe.Sizeof(jitPCHeader{}))
	nameOff := headerSize
	cuOff := nameOff + len(names)
	fileOff := cuOff
	pctabOff := fileOff + len(files)
	pclnOff := align8(pctabOff + len(pctab))
	metadata := make([]byte, pclnOff+len(functab))
	copy(metadata[nameOff:], names)
	copy(metadata[fileOff:], files)
	copy(metadata[pctabOff:], pctab)
	copy(metadata[pclnOff:], functab)
	hdr := (*jitPCHeader)(unsafe.Pointer(&metadata[0]))
	hdr.magic, hdr.minLC, hdr.ptrSize = 0xfffffff1, uint8(pcQuantum()), uint8(unsafe.Sizeof(uintptr(0)))
	hdr.nfunc = uintptr(n)
	hdr.funcnameOffset = uintptr(nameOff)
	hdr.cuOffset = uintptr(cuOff)
	hdr.filetabOffset = uintptr(fileOff)
	hdr.pctabOffset = uintptr(pctabOff)
	hdr.pclnOffset = uintptr(pclnOff)
	buckets := findFuncTab(entries, len(code))
	name := fmt.Sprintf("goregister.module.%d", jitModuleSequence.Add(1))
	start := uintptr(unsafe.Pointer(&code[0]))
	// plugin.lastmoduleinit compares even empty data, BSS, and type ranges
	// inclusively. Distinct pinned metadata gives each code-only module a
	// distinct zero-length range.
	anchor := uintptr(unsafe.Pointer(&metadata[0]))
	// runtime.moduledata embeds NotInHeap. Keep the mirror outside the Go
	// heap as the normal linker and dynamic loader do.
	moduleBytes := int(unsafe.Sizeof(jitModuleData126{}))
	if layout == layout127 {
		moduleBytes = int(unsafe.Sizeof(jitModuleData127{}))
	}
	storage, err := allocModuleStorage(moduleBytes)
	if err != nil {
		return nil, err
	}
	module := unsafe.Pointer(&storage[0])
	prefix := jitModulePrefix{
		pcHeader: hdr, funcnametab: metadata[nameOff:cuOff],
		filetab: metadata[fileOff:pctabOff], pctab: metadata[pctabOff:pclnOff],
		pclntable:   metadata[pclnOff:],
		ftab:        unsafe.Slice((*jitFuncTab)(unsafe.Pointer(&metadata[pclnOff])), n+1),
		findfunctab: uintptr(unsafe.Pointer(&buckets[0])),
		minpc:       start, maxpc: start + uintptr(len(code)),
		text: start, etext: start + uintptr(len(code)),
		data: anchor, edata: anchor,
		bss: anchor, ebss: anchor,
		gcdata: uintptr(unsafe.Pointer(&jitEmptyGCProg[0])),
		gcbss:  uintptr(unsafe.Pointer(&jitEmptyGCProg[0])),
	}
	funcDataAddress := uintptr(unsafe.Pointer(&funcdata[0]))
	endPCLN := uintptr(unsafe.Pointer(&metadata[len(metadata)-1])) + 1
	switch layout {
	case layout126:
		*(*jitModuleData126)(module) = jitModuleData126{
			jitModulePrefix: prefix,
			types:           anchor, etypes: anchor,
			gofunc: funcDataAddress, epclntab: endPCLN,
			pluginpath: name, modulename: name,
		}
	case layout127:
		*(*jitModuleData127)(module) = jitModuleData127{
			jitModulePrefix: prefix,
			types:           anchor, etypes: anchor,
			gofunc: funcDataAddress, epclntab: endPCLN,
			pluginpath: name, modulename: name,
		}
	default:
		freeModuleStorage(storage)
		return nil, ErrUnsupported
	}
	retained := &jitRegisteredModule{module: module, layout: layout, storage: storage, code: code, metadata: metadata, lookup: buckets, funcdata: funcdata, name: name}
	retained.pinner.Pin(&metadata[0])
	retained.pinner.Pin(&buckets[0])
	retained.pinner.Pin(&funcdata[0])
	return retained, nil
}

// Register publishes the functions frames describe, which together cover
// code, as one Go module: one registration of MaxRegisteredFunctions.
// A Splittable frame's code must begin with a stack check (each target's
// OpStackCheck) that covers its FrameBytes; Register returns
// ErrInvalidFrame otherwise. Code must already be executable and remain
// immutable. It retains runtime
// metadata for the process lifetime. linked reports whether the runtime can
// see the module; once true, the caller must never unmap code, even if
// Register returns an error.
func Register(code []byte, frames []Frame) (linked bool, err error) {
	layout := layoutForVersion(runtime.Version())
	if layout == layoutUnknown {
		return false, ErrUnsupported
	}
	jitRegistry.Lock()
	defer jitRegistry.Unlock()
	if len(jitRegistry.modules) >= registrationLimit {
		return false, ErrRegistrationLimit
	}
	retained, err := newJITModule(layout, code, frames)
	if err != nil {
		return false, err
	}
	if !validRuntimeAnchor(layout, jitLastModule) {
		retained.pinner.Unpin()
		freeModuleStorage(retained.storage)
		return false, ErrUnsupported
	}
	// plugin.lastmoduleinit uses inclusive text endpoints. Reject touching
	// ranges before publication, rather than letting the runtime abort.
	start := uintptr(unsafe.Pointer(&code[0]))
	end := start + uintptr(len(code))
	for _, previous := range jitRegistry.modules {
		oldStart := uintptr(unsafe.Pointer(&previous.code[0]))
		oldEnd := oldStart + uintptr(len(previous.code))
		if start <= oldEnd && oldStart <= end {
			retained.pinner.Unpin()
			freeModuleStorage(retained.storage)
			return false, fmt.Errorf("registered text [%#x,%#x] touches [%#x,%#x]: %w", start, end, oldStart, oldEnd, ErrInvalidFrame)
		}
	}
	// Retain every backing object before the runtime can see its moduledata.
	jitRegistry.modules = append(jitRegistry.modules, retained)
	switch layout {
	case layout126:
		(*jitModuleData126)(jitLastModule).next = (*jitModuleData126)(retained.module)
	case layout127:
		(*jitModuleData127)(jitLastModule).next = (*jitModuleData127)(retained.module)
	}
	jitLastModule = retained.module
	_, _, _, errstr := jitPluginLastModuleInit()
	if errstr != "" {
		switch layout {
		case layout126:
			(*jitModuleData126)(retained.module).bad = true
		case layout127:
			(*jitModuleData127)(retained.module).bad = true
		}
		return true, fmt.Errorf("nyanjit: Go module registration: %s", errstr)
	}
	return true, nil
}
