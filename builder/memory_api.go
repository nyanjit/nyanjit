package builder

import (
	"fmt"
	"github.com/moriyoshi/nyanjit/ir"
)

func (b *Builder) normalizeAddress(address Value) (Value, error) {
	if err := requireScalars("Address", address); err != nil {
		return Value{}, err
	}
	var err error
	address, err = b.materialize(address)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(address) {
		return Value{}, ErrInvalidFunction
	}
	switch t := address.Type(); {
	case t == ir.Scalar(32):
		return b.CastUnsigned(address, native)
	case t == ir.Scalar(64) || t == ir.Native():
		return address, nil
	default:
		return Value{}, ErrInvalidFunction
	}
}

// fastAddress reports whether address is a valid native or 64-bit address,
// which LoadBits and StoreBits use as it is.
func (b *Builder) fastAddress(address Value) bool {
	return b.valid(address) && (address.Type() == ir.Native() || address.Type() == ir.Scalar(64))
}

func (b *Builder) nativeByteAddress(address Value, offset int) (Value, error) {
	if offset == 0 {
		return address, nil
	}
	delta, err := b.ConstNative(uint64(offset))
	if err != nil {
		return Value{}, err
	}
	return b.Add(address, delta)
}

// LoadBits reads a little-endian unsigned integer and gives it the requested
// virtual width. Widths up to 32 bits permit arbitrary byte alignment in
// ordinary user memory, without atomicity guarantees. Wider accesses require
// target alignment. The address is native, 64 or 32 bits wide.
func (b *Builder) LoadBits(address Value, bits uint8) (Value, error) {
	if err := requireScalars("LoadBits", address); err != nil {
		return Value{}, err
	}
	var err error
	address, err = b.materialize(address)
	if err != nil {
		return Value{}, err
	}
	if !validScalarBits(bits) && bits != 128 {
		return Value{}, ErrInvalidFunction
	}
	if bits <= 32 && b.fastAddress(address) {
		return b.loadNarrow(address, bits, false)
	}
	if bits == 64 && b.fastAddress(address) {
		return b.load64Order(address, ir.ByteOrderLittleEndian)
	}
	address, err = b.normalizeAddress(address)
	if err != nil {
		return Value{}, err
	}
	if bits == 128 {
		return loadWide(b, address)
	}
	if bits == 64 {
		return b.load64Order(address, ir.ByteOrderLittleEndian)
	}
	var value Value
	switch bits {
	case 8:
		value, err = b.Load8(address)
	case 16:
		value, err = b.Load16(address)
	case 32:
		value, err = b.Load32(address)
	}
	if err != nil {
		return Value{}, err
	}
	return b.CastUnsigned(value, bits)
}

// StoreBits writes a width-matched integer to memory, at a native, 64- or
// 32-bit address, in little-endian order. Widths up to 32 bits permit arbitrary byte alignment in ordinary user
// memory, without atomicity guarantees. Wider accesses require target alignment.
func (b *Builder) StoreBits(address, value Value) error {
	if err := requireScalars("StoreBits", address, value); err != nil {
		return err
	}
	var err error
	address, err = b.materialize(address)
	if err != nil {
		return err
	}
	value, err = b.materialize(value)
	if err != nil {
		return err
	}
	if b.fastAddress(address) && b.valid(value) && value.Type().LaneBits <= 32 {
		return b.storeNarrow(address, value, value.Type().LaneBits, false)
	}
	if b.fastAddress(address) && b.valid(value) && value.Type().LaneBits == 64 {
		return b.store64Order(address, value, ir.ByteOrderLittleEndian)
	}
	address, err = b.normalizeAddress(address)
	if err != nil {
		return err
	}
	if value.composite != nil {
		if !b.validComposite(value) || value.Type().LaneBits != 128 {
			return ErrInvalidFunction
		}
		return storeWide(b, address, value)
	}
	if !b.valid(value) {
		return ErrInvalidFunction
	}
	bits := value.Type().LaneBits
	if bits == 64 {
		return b.store64Order(address, value, ir.ByteOrderLittleEndian)
	}
	wide, err := b.CastUnsigned(value, 64)
	if err != nil {
		return err
	}
	switch bits {
	case 8:
		return b.Store8(address, wide)
	case 16:
		return b.Store16(address, wide)
	case 32:
		return b.Store32(address, wide)
	default:
		return ErrInvalidFunction
	}
}

// Load16 reads a little-endian unsigned integer as Scalar(16). The address
// may have native, 64- or 32-bit width and any byte alignment. Ordinary user memory
// is required; this API provides neither atomic nor device-memory semantics.
func (b *Builder) Load16(address Value) (Value, error) { return b.loadNarrow(address, 16, false) }

// Load32 is Load16's 32-bit counterpart and returns Scalar(32).
func (b *Builder) Load32(address Value) (Value, error) { return b.loadNarrow(address, 32, false) }

// Store16 writes the low 16 bits of a 16- or 64-bit scalar, leaving adjacent
// bytes untouched. Addresses have native, 64- or 32-bit width and any byte
// alignment.
// Like Load16, it accesses ordinary user memory without atomicity guarantees.
func (b *Builder) Store16(address, value Value) error {
	return b.storeNarrow(address, value, 16, false)
}

// Store32 is Store16's 32-bit counterpart, accepting a 32- or 64-bit scalar.
func (b *Builder) Store32(address, value Value) error {
	return b.storeNarrow(address, value, 32, false)
}

func (b *Builder) loadNarrow(address Value, bits uint8, aligned bool) (Value, error) {
	if err := requireScalars("Load", address); err != nil {
		return Value{}, err
	}
	var err error
	address, err = b.materialize(address)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(address) || !addressType(address.Type()) {
		return Value{}, ErrInvalidFunction
	}
	op := opLoad8
	if bits == 16 {
		op = opLoad16
	}
	if bits == 32 {
		op = opLoad32
	}
	return b.append(instruction{Op: op, A: address.id, Bits: bits, ByteOrder: ir.ByteOrderLittleEndian, Aligned: aligned && bits != 8}), nil
}
func (b *Builder) storeNarrow(address, value Value, bits uint8, aligned bool) error {
	if err := requireScalars("Store", address, value); err != nil {
		return err
	}
	var err error
	address, err = b.materialize(address)
	if err != nil {
		return err
	}
	value, err = b.materialize(value)
	if err != nil {
		return err
	}
	if !b.valid(address) || !b.valid(value) || !addressType(address.Type()) || value.Type() != ir.Scalar(bits) && value.Type() != ir.Scalar(64) {
		return fmt.Errorf("store %d bits: address type %v (want native, 64 or 32 bits), data type %v (want %d or 64 bits): %w", bits, address.Type(), value.Type(), bits, ErrInvalidFunction)
	}
	op := opStore8
	if bits == 16 {
		op = opStore16
	}
	if bits == 32 {
		op = opStore32
	}
	b.append(instruction{Op: op, A: address.id, B: value.id, Bits: bits, ByteOrder: ir.ByteOrderLittleEndian, Aligned: aligned && bits != 8})
	return nil
}

// SignExtend interprets the low 8, 16, or 32 bits as a signed integer and
// returns its uint64 two's-complement representation. With width
// ir.NativeWidth, value must be native: it is sign-extended from the target's
// pointer width (from 32 bits on 386; on the 64-bit targets it is value).
func (b *Builder) SignExtend(value Value, width uint8) (Value, error) {
	if err := requireScalars("SignExtend", value); err != nil {
		return Value{}, err
	}
	if value.expression != nil {
		if !b.validExpression(value) || !signExtendWidth(value.Type(), width) {
			return Value{}, ErrInvalidFunction
		}
		return value.SignExtend(width), nil
	}
	var err error
	value, err = b.materialize(value)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(value) || !signExtendWidth(value.Type(), width) {
		return Value{}, ErrInvalidFunction
	}
	return b.append(instruction{Op: opSignExtend, A: value.id, Imm: uint64(width)}), nil
}

// IndexedAddress branches to outOfBounds unless index is unsigned-less-than count.
// It resumes in a fresh in-bounds block and returns base + index*scale there.
// Values defined before the call dominate that block and stay usable there.
// The returned address and arithmetic aliases cannot
// be stored in Vars or passed across control edges; check again in each block.
// Raw addresses remain subject to host lifetime rules.
func (b *Builder) IndexedAddress(base, index, count Value, scale uint64, outOfBounds Label) (Value, error) {
	if !b.canAppend() {
		return Value{}, ErrInvalidFunction
	}
	outOfRange, ok := b.localLabel(outOfBounds)
	if !ok || b.control.privateLabels[outOfRange] {
		return Value{}, b.labelError("IndexedAddress", outOfBounds)
	}
	var err error
	base, err = b.materialize(base)
	if err != nil {
		return Value{}, err
	}
	index, err = b.materialize(index)
	if err != nil {
		return Value{}, err
	}
	count, err = b.materialize(count)
	if err != nil {
		return Value{}, err
	}
	if !b.valid(base) || !b.valid(index) || !b.valid(count) {
		return Value{}, ErrInvalidFunction
	}
	if err := requireScalars("IndexedAddress", base, index, count); err != nil {
		return Value{}, err
	}
	if base.Type() != index.Type() || index.Type() != count.Type() || base.Type() != ir.Scalar(64) && base.Type() != ir.Native() {
		return Value{}, ErrInvalidFunction
	}
	predicate, err := b.Compare(index, ir.BranchBelow, count)
	if err != nil {
		return Value{}, err
	}
	// The continuation receives base and index on its one edge, so that a
	// hardened bounds check can clamp the index it passes.
	valid := b.newLabel()
	if _, err := b.branch(predicate, valid, []Value{base, index}, outOfRange, nil, true); err != nil {
		return Value{}, err
	}
	params, err := b.bindParamsBits(valid, []uint8{base.Type().LaneBits, index.Type().LaneBits})
	if err != nil {
		return Value{}, err
	}
	if b.control.privateLabels == nil {
		b.control.privateLabels = make(map[ir.Label]bool)
	}
	b.control.privateLabels[valid] = true
	address, err := b.addScaled(params[0], params[1], scale)
	if err == nil {
		b.markCheckedAddress(address)
	}
	return address, err
}

// signExtendWidth reports whether a value of type t can be sign-extended
// from width bits: 8, 16 or 32 bits of an integer scalar, or ir.NativeWidth
// of a native one.
func signExtendWidth(t ir.Type, width uint8) bool {
	if width == native {
		return t == ir.Native()
	}
	return (width == 8 || width == 16 || width == 32) && t.Kind == ir.ScalarKind && t.Lanes == 1 && integerBits(t.LaneBits)
}
