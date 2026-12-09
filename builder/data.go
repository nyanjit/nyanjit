package builder

import (
	"fmt"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
	"reflect"
	"strconv"
)

// Data views a scalar, struct, array or slice in host Go layout. Root parameters
// and their At views use an address Var, so they work across blocks, as do
// ValueCell and SliceCell roots, whose address is compiled in. Index views
// cannot cross a block boundary: take a fresh Index in the destination block.
// Index emits its own bounds branch. Indexed views expire at calls/syscalls;
// obtain a fresh Index afterwards. Raw saved addresses obey host lifetime rules.
// Reads are emitted at use without caching; keep snapshots in your own Vars.
// A Data and its Builder must not be used concurrently.
type Data struct {
	builder    *Builder
	root       Var
	local      Value
	blockStart int
	indexed    bool
	epoch      uint64
	rooted     bool
	layout     *dataLayout
	offset     uintptr
	writable   bool
	// stack is a StackData view's area index plus one.
	stack int
	// cell marks a ValueCell or SliceCell view and the views derived from
	// it, which are read-only down to the slices they reach. constant marks
	// a cell root, whose base is the compiled-in address.
	cell, constant bool
	address        uintptr
	// cellSlice marks a SliceCell root and its Rebase views: the base is
	// the first of cellLen elements, and there is no header.
	cellSlice bool
	cellLen   uintptr
}

// Data views make the program host-bound: they set the program's
// HostPointerBits to this process's pointer width (ir.Program), so it lowers
// only for targets of that width. Addresses (Addr, Base, Rebase, Index) are
// native Values (ir.NativeWidth), as are int, uint and uintptr fields and
// slice lengths.

// ValueParam adds one native-width parameter addressing a read-only boxed
// struct or array supplied by execution.Words. T must consist of integers,
// bools, floats, structs, arrays and slices of those types. Slice backing arrays
// remain writable, even when their header belongs to a read-only region.
func ValueParam[T any](b *Builder) (Data, error) {
	return newDataParam(b, reflect.TypeFor[T](), "ValueParam", false, false)
}

// PointerParam adds one native-width parameter for a writable *T, where T is
// a transferable struct or array. Checked typed calls reject nil pointers.
func PointerParam[T any](b *Builder) (Data, error) {
	return newDataParam(b, reflect.TypeFor[T](), "PointerParam", true, false)
}

// SliceParam adds one native-width parameter for a []E header supplied by
// execution.Words. Elements are writable; headers cannot be written with Store.
// A nil slice has length zero and no valid element index.
func SliceParam[E any](b *Builder) (Data, error) {
	return newDataParam(b, reflect.TypeFor[[]E](), "SliceParam", false, true)
}
func newDataParam(b *Builder, t reflect.Type, name string, writable, slice bool) (Data, error) {
	if !slice && t.Kind() != reflect.Struct && t.Kind() != reflect.Array {
		return Data{}, fmt.Errorf("%s: type %s must be a struct or array: %w", name, t, ErrInvalidFunction)
	}
	layout, invalid := cachedDataLayout(t)
	if invalid != nil {
		return Data{}, fmt.Errorf("%s: field %q has unsupported type %s: %w", name, invalid.path, invalid.typ, ErrInvalidFunction)
	}
	base, err := b.ParamNative()
	if err != nil {
		return Data{}, fmt.Errorf("%s: %w", name, err)
	}
	b.hostBound = true
	if b.parameterTypes == nil {
		b.parameterTypes = make(map[int]reflect.Type)
	}
	parameterType := t
	if writable {
		parameterType = reflect.PointerTo(t)
	}
	b.parameterTypes[b.arity-1] = parameterType
	b.sig.Params[len(b.sig.Params)-1].Kind = abi.WordPointer
	root, err := b.Var(base)
	if err != nil {
		return Data{}, fmt.Errorf("%s: %w", name, err)
	}
	return Data{builder: b, root: root, rooted: true, layout: layout, writable: writable}, nil
}
func (d Data) viewError(method, reason string) error {
	return fmt.Errorf("Data.%s: %s: %w", method, reason, ErrInvalidFunction)
}
func (d Data) valid() bool {
	if d.layout == nil || d.builder == nil {
		return false
	}
	if d.indexed && d.epoch != d.builder.dataEpoch {
		return false
	}
	if d.stack != 0 {
		return d.stack <= len(d.builder.stackAreas)
	}
	if d.constant {
		return true
	}
	if d.rooted {
		return d.builder.validVar(d.root)
	}
	return d.blockStart == d.currentBlock() && d.builder.Valid(d.local) && d.local.Type() == ir.Native()
}
func (d Data) currentBlock() int {
	if d.builder != nil && d.builder.control != nil {
		return d.builder.control.start
	}
	return 0
}

func (d Data) baseValue() (Value, error) {
	if !d.valid() {
		return Value{}, d.viewError("Base", "uninitialized or expired view; use a fresh Index in this block")
	}
	if d.stack != 0 {
		return d.builder.stackAddress(d.stack - 1)
	}
	if d.constant {
		return d.builder.ConstNative(uint64(d.address))
	}
	if d.rooted {
		return d.builder.Get(d.root)
	}
	return d.builder.materialize(d.local)
}

// Base returns the underlying native-width base without the static At offset.
// Roots emit Get on their address Var. Invalid views return an invalid Value.
// Indexed bases cannot be passed to control edges or stored in Vars.
func (d Data) Base() Value { base, _ := d.baseValue(); return base }

// Rebase makes a block-local view, preserving type, offset and writability.
// Indexed views remain confined to their original block, even after Rebase.
// The replacement base must retain the original Go type's alignment.
// The new base must have native width and belong to this Builder's current
// block. An invalid base is reported by the next operation on the returned view.
func (d Data) Rebase(base Value) Data {
	d.rooted, d.root, d.local, d.stack, d.constant = false, Var{}, base, 0, false
	if !d.indexed {
		d.blockStart = d.currentBlock()
	}
	return d
}

// At selects dotted fields and constant array indexes, e.g. "Rows[1].Cells"
// or "[2].ID" on an array. A slice ends a path: use Index for its elements.
// At emits no load, preserving region writability and root-Var addressing.
func (d Data) At(path string) (Data, error) {
	bad := func(reason string) (Data, error) { return Data{}, d.viewError("At("+strconv.Quote(path)+")", reason) }
	if !d.valid() {
		return bad("view is uninitialized or unavailable in this scope/block")
	}
	if path == "" {
		return bad("empty field path; use Load for the current view")
	}
	for pos := 0; pos < len(path); {
		if d.layout.typ.Kind() == reflect.Slice {
			return bad("slice paths end at the header; use Index")
		}
		if path[pos] == '[' {
			if d.layout.typ.Kind() != reflect.Array {
				return bad("indexing a non-array view")
			}
			pos++
			start := pos
			for pos < len(path) && path[pos] >= '0' && path[pos] <= '9' {
				pos++
			}
			if pos == start || pos == len(path) || path[pos] != ']' {
				return bad("expected a constant nonnegative array index followed by ]")
			}
			index, err := strconv.ParseUint(path[start:pos], 10, 64)
			if err != nil || index >= uint64(d.layout.typ.Len()) {
				return bad("array index out of bounds")
			}
			d.offset += uintptr(index) * d.layout.elem.typ.Size()
			d.layout = d.layout.elem
			pos++
		} else {
			start := pos
			for pos < len(path) && path[pos] != '.' && path[pos] != '[' && path[pos] != ']' {
				pos++
			}
			if pos == start || d.layout.typ.Kind() != reflect.Struct {
				return bad("expected a struct field name")
			}
			f, ok := d.layout.fields[path[start:pos]]
			if !ok {
				return bad("unknown field " + path[start:pos])
			}
			d.layout, d.offset = f.layout, d.offset+f.offset
		}
		if pos == len(path) {
			return d, nil
		}
		if path[pos] == '[' {
			continue
		}
		if path[pos] != '.' || pos+1 == len(path) || path[pos+1] == '[' {
			return bad("expected . followed by a field name")
		}
		pos++
	}
	return bad("invalid path")
}

// Addr returns the view's native address including its static offset. Raw stores
// bypass Store's checks: writing to a read-only region is undefined, and Go
// pointer words and slice headers must not be stored.
func (d Data) Addr() (Value, error) {
	if d.constant && d.valid() {
		return d.builder.ConstNative(uint64(d.address + d.offset))
	}
	base, err := d.baseValue()
	if err != nil {
		return Value{}, err
	}
	if d.offset == 0 {
		return base, nil
	}
	delta, err := d.builder.ConstNative(uint64(d.offset))
	if err != nil {
		return Value{}, err
	}
	return d.builder.Add(base, delta)
}
func (d Data) load(address Value, bits uint8) (Value, error) {
	b := d.builder
	if bits == 64 {
		return b.Load64(address)
	}
	return b.loadNarrow(address, bits, true)
}

// hostWordBits is the width of a Go int, uint, uintptr or pointer in this
// process, whose layouts Data views use.
const hostWordBits = strconv.IntSize

// loadNative loads a host-width word (an int, uint, uintptr or pointer) as
// a native Value.
func (d Data) loadNative(address Value) (Value, error) {
	v, err := d.load(address, hostWordBits)
	if err != nil {
		return Value{}, err
	}
	return d.builder.CastNative(v)
}

// Load reads a scalar leaf at its declared width, zero-extending integers.
// Use SignExtend for signed fields. Bools have width 8; int, uint and uintptr
// are native Values; floats use the IEEE bit-pattern Values expected by
// Float32/Float64 and floating-point operations.
func (d Data) Load() (Value, error) {
	if !d.valid() || d.layout.bits == 0 {
		return Value{}, d.viewError("Load", "view must be an available scalar leaf")
	}
	address, err := d.Addr()
	if err != nil {
		return Value{}, err
	}
	if d.layout.native {
		return d.loadNative(address)
	}
	return d.load(address, d.layout.bits)
}

// Field is At(path) followed by Load, emitting a fresh read on every invocation.
func (d Data) Field(path string) (Value, error) {
	field, err := d.At(path)
	if err != nil {
		return Value{}, err
	}
	return field.Load()
}

// Store writes a matching-width scalar in a writable region; floats use IEEE
// bits. Aggregates and slice headers cannot be stored. Slice backing arrays are
// writable even when their headers belong to read-only ValueParam regions.
// ValueCell and SliceCell views, and the slices they reach, are read-only.
// An int, uint or uintptr leaf takes a native Value.
func (d Data) Store(value Value) error {
	if !d.valid() || !d.writable || d.layout.bits == 0 {
		return d.viewError("Store", "view must be a writable scalar leaf")
	}
	want := ir.Scalar(d.layout.bits)
	if d.layout.native {
		want = ir.Native()
	}
	if value.Type() != want || !d.builder.Valid(value) {
		return d.viewError("Store", "value must be in scope and match the scalar leaf width (native for int, uint and uintptr)")
	}
	address, err := d.Addr()
	if err != nil {
		return err
	}
	if d.layout.native {
		if value, err = d.builder.CastUnsigned(value, d.layout.bits); err != nil {
			return err
		}
	}
	switch d.layout.bits {
	case 8:
		return d.builder.Store8(address, value)
	case 16:
		return d.builder.storeNarrow(address, value, 16, true)
	case 32:
		return d.builder.storeNarrow(address, value, 32, true)
	default:
		return d.builder.Store64(address, value)
	}
}

// Len returns a native constant array length or freshly loads a slice's
// length as a native Value.
func (d Data) Len() (Value, error) {
	if !d.valid() {
		return Value{}, d.viewError("Len", "view is uninitialized or unavailable")
	}
	if d.layout.typ.Kind() == reflect.Array {
		return d.builder.ConstNative(uint64(d.layout.typ.Len()))
	}
	if d.cellSlice {
		return d.builder.ConstNative(uint64(d.cellLen))
	}
	if d.layout.typ.Kind() != reflect.Slice {
		return Value{}, d.viewError("Len", "view must be an array or slice")
	}
	header, err := d.Addr()
	if err != nil {
		return Value{}, err
	}
	at, err := d.builder.nativeByteAddress(header, hostWordBits/8)
	if err != nil {
		return Value{}, err
	}
	return d.loadNative(at)
}

// Index checks unsigned bounds and branches to outOfBounds on failure, then
// resumes in a fresh block with an element view. Values defined before the call
// dominate that block and stay usable there. Indexed views expire at
// calls/syscalls; take a fresh Index afterwards, including after callbacks.
// Array elements inherit writability; slice elements are writable, except
// within ValueCell and SliceCell views.
func (d Data) Index(index Value, outOfBounds Label) (Data, error) {
	if !d.valid() || d.layout.typ.Kind() != reflect.Array && d.layout.typ.Kind() != reflect.Slice {
		return Data{}, d.viewError("Index", "view must be an available array or slice")
	}
	if !d.builder.Valid(index) || !integerType(index.Type()) {
		return Data{}, d.viewError("Index", "index must be an in-scope scalar of at most 64 bits or native")
	}
	b := d.builder
	address, err := d.Addr()
	if err != nil {
		return Data{}, err
	}
	var count Value
	writable := d.writable
	if d.cellSlice {
		count, err = b.ConstNative(uint64(d.cellLen))
	} else if d.layout.typ.Kind() == reflect.Slice {
		// The header's words are host-width; they are cast to the
		// comparison width below.
		at, e := b.nativeByteAddress(address, hostWordBits/8)
		if e != nil {
			return Data{}, e
		}
		count, err = d.load(at, hostWordBits)
		if err == nil {
			address, err = d.load(address, hostWordBits)
		}
		writable = !d.cell
	} else {
		count, err = b.ConstNative(uint64(d.layout.typ.Len()))
	}
	if err != nil {
		return Data{}, err
	}
	// The bounds check compares at 64 bits for a 64-bit index, which a
	// 32-bit target must not truncate, and at native width otherwise.
	bits := native
	if index.Type() == ir.Scalar(64) {
		bits = 64
	}
	index, err = b.CastUnsigned(index, bits)
	if err != nil {
		return Data{}, err
	}
	address, err = b.CastUnsigned(address, bits)
	if err != nil {
		return Data{}, err
	}
	count, err = b.CastUnsigned(count, bits)
	if err != nil {
		return Data{}, err
	}
	address, err = b.IndexedAddress(address, index, count, uint64(d.layout.elem.typ.Size()), outOfBounds)
	if err != nil {
		return Data{}, err
	}
	address, err = b.CastNative(address)
	if err != nil {
		return Data{}, err
	}
	return Data{builder: b, local: address, blockStart: d.currentBlock(), layout: d.layout.elem, writable: writable, indexed: true, epoch: b.dataEpoch, cell: d.cell}, nil
}
