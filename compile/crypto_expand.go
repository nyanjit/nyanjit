//go:build nyanjit_crypto

package compile

import (
	"slices"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

func nativeCRC(cpu abi.ResolvedCPU) bool { return intrinsic.CRC32C.Native(cpu) }

type shaWords [4]int
type cryptoFeatures struct {
	cpu    abi.ResolvedCPU
	stream bool
	// results holds this segment's hardware results in a Stream, by
	// source ID: a later operation on one reads its register, not a
	// packing of its extracted lanes, so AESMC can follow AESE in place.
	results []streamResult
}

// streamResult is the native piece of hardware result source.
type streamResult struct{ source, piece int }

// startSegment forgets the last segment's results: a value is used in
// its own block.
func (l *vectorLegalizer) startSegment() { l.crypto.results = l.crypto.results[:0] }

// streamInput is the native piece of input v in a Stream: the register of
// v if it is an earlier hardware result, or v's lanes packed.
func (l *vectorLegalizer) streamInput(t ir.Type, v int) int {
	if k, ok := slices.BinarySearchFunc(l.crypto.results, v, func(r streamResult, v int) int { return r.source - v }); ok {
		return l.crypto.results[k].piece
	}
	l.native = true
	piece := l.pack(t, l.values[v].lanes).pieces[0].id
	l.native = false
	return piece
}

func (l *vectorLegalizer) enableCrypto(o compileOptions) { l.crypto.cpu = resolvedFeatures(o) }

// Incremental Streams keep scalar lanes across segment boundaries. Pack
// just the arguments of a hardware SHA or AES operation and extract its
// result; a later hardware operation in the segment reads the result's
// register instead (streamInput).
func (l *vectorLegalizer) streamCrypto(e *baselineEngine) {
	if e.options.Harden || allocationCheckEnabled {
		return
	}
	l.enableCrypto(e.options)
	if (e.archID == archAMD64 || e.archID == archARM64) && vectorInfo(e.options).PreferredBits == 128 {
		l.crypto.stream = true
		e.nativeVectors = true
	}
}

func (l *vectorLegalizer) cryptoOperation(id int, i ir.Instruction) error {
	fn := intrinsic.ID(i.Imm)
	input := i.Args
	if fn == intrinsic.CRC32C {
		a, b := l.values[input[0]].lanes[0], l.values[input[1]].lanes[0]
		width := l.source.Instructions[input[1]].ValueType().LaneBits
		if fn.Native(l.crypto.cpu) {
			i.Args = []int{a, b}
			a = l.emit(i)
		} else {
			// Fold a word at a time. No initial or final complement.
			one, zero, poly := l.constant(32, 1), l.constant(32, 0), l.constant(32, 0x82f63b78)
			for offset := uint8(0); offset < width; offset += 32 {
				v := b
				if offset != 0 {
					v = l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 64, A: b, Imm: 32})
				}
				if width != 32 {
					v = l.cast(v, 32)
				}
				a = l.binary(ir.OpXor, 32, a, v)
				for range min(width, 32) {
					bit := l.binary(ir.OpAnd, 32, a, one)
					mask := l.binary(ir.OpSub, 32, zero, bit)
					hi := l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 32, A: a, Imm: 1})
					a = l.binary(ir.OpXor, 32, hi, l.binary(ir.OpAnd, 32, mask, poly))
				}
			}
		}
		l.values[id] = legalizedValue{lanes: l.lane(a)}
		return nil
	}
	native := fn.Native(l.crypto.cpu) && (l.crypto.stream || l.engine && l.native)
	if !l.crypto.stream {
		for _, v := range input {
			native = native && len(l.values[v].pieces) == 1
		}
	}
	if !native && fn >= intrinsic.AESE && fn <= intrinsic.AESIMC {
		// The AES functions have no portable expansion.
		return unsupportedf("%v requires arm64 aes and a native vector lowering", fn)
	}
	report := abi.VectorOperation{Position: id, Operation: uint8(i.Op), Type: i.Type, Lowering: abi.Scalarized}
	if native {
		report.Lowering = abi.Native
		i.Args = make([]int, len(input))
		for j, v := range input {
			if l.crypto.stream {
				i.Args[j] = l.streamInput(i.Type, v)
			} else {
				i.Args[j] = l.values[v].pieces[0].id
			}
		}
		pieces := carve(&l.pieceArena, 1)
		piece := l.emit(i)
		l.values[id] = legalizedValue{pieces: append(pieces, vectorPiece{piece, i.Type, true})}
		if l.crypto.stream {
			// Dead extracts emit nothing.
			l.values[id] = legalizedValue{lanes: l.unpack(id)}
			l.crypto.results = append(l.crypto.results, streamResult{id, piece})
		}
	} else {
		var w [3]shaWords
		for j, v := range input {
			copy(w[j][:], l.unpack(v))
		}
		result := l.expandSHA(fn, w[0], w[1], w[2])
		l.values[id] = l.pack(i.Type, append(l.lanesFor(4), result[:]...))
	}
	l.reports = append(l.reports, report)
	return nil
}

func (l *vectorLegalizer) expandSHA(fn intrinsic.ID, x, y, z shaWords) shaWords {
	add := func(a, b int) int { return l.binary(ir.OpAdd, 32, a, b) }
	xor := func(a, b int) int { return l.binary(ir.OpXor, 32, a, b) }
	and := func(a, b int) int { return l.binary(ir.OpAnd, 32, a, b) }
	rol := func(a, n int) int {
		return l.emit(ir.Instruction{Op: ir.OpRotateLeft, Bits: 32, A: a, Imm: uint64(n & 31)})
	}
	shr := func(a, n int) int { return l.emit(ir.Instruction{Op: ir.OpShiftRight, Bits: 32, A: a, Imm: uint64(n)}) }
	ch := func(a, b, c int) int { return xor(c, and(a, xor(b, c))) }
	maj := func(a, b, c int) int { return xor(and(a, b), and(xor(a, b), c)) }
	sigma := func(a, r, s, t int) int { return xor(xor(rol(a, -r), rol(a, -s)), rol(a, -t)) }
	s0 := func(a int) int { return xor(xor(rol(a, -7), rol(a, -18)), shr(a, 3)) }
	s1 := func(a int) int { return xor(xor(rol(a, -17), rol(a, -19)), shr(a, 10)) }
	rev := func(v shaWords) shaWords { return shaWords{v[3], v[2], v[1], v[0]} }
	switch fn {
	case intrinsic.SHA1Rounds4(0), intrinsic.SHA1Rounds4(1), intrinsic.SHA1Rounds4(2), intrinsic.SHA1Rounds4(3), intrinsic.SHA1C, intrinsic.SHA1P, intrinsic.SHA1M:
		mode := fn - intrinsic.SHA1C
		e := y[0]
		if fn >= intrinsic.SHA1Rounds4(0) {
			// Intel packs E into the first message word and adds K internally.
			mode = fn - intrinsic.SHA1Rounds4(0)
			k := l.constant(32, [4]uint64{0x5a827999, 0x6ed9eba1, 0x8f1bbcdc, 0xca62c1d6}[mode])
			x, z, e = rev(x), rev(y), l.constant(32, 0)
			for j := range z {
				z[j] = add(z[j], k)
			}
		}
		a, b, c, d := x[0], x[1], x[2], x[3]
		for _, k := range z {
			var f int
			switch mode {
			case 0:
				f = ch(b, c, d)
			case 2:
				f = maj(b, c, d)
			default:
				f = xor(b, xor(c, d))
			}
			a, b, c, d, e = add(add(rol(a, 5), f), add(e, k)), a, rol(b, 30), c, d
		}
		r := shaWords{a, b, c, d}
		if fn >= intrinsic.SHA1Rounds4(0) {
			return rev(r)
		}
		return r
	case intrinsic.SHA1H:
		zero := l.constant(32, 0)
		return shaWords{rol(x[0], 30), zero, zero, zero}
	case intrinsic.SHA1NextE:
		y[3] = add(y[3], rol(x[3], 30))
		return y
	case intrinsic.SHA1Msg1:
		return shaWords{xor(x[0], y[2]), xor(x[1], y[3]), xor(x[2], x[0]), xor(x[3], x[1])}
	case intrinsic.SHA1SU0:
		return shaWords{xor(xor(x[0], x[2]), z[0]), xor(xor(x[1], x[3]), z[1]), xor(xor(x[2], y[0]), z[2]), xor(xor(x[3], y[1]), z[3])}
	case intrinsic.SHA1SU1, intrinsic.SHA1Msg2:
		if fn == intrinsic.SHA1Msg2 {
			x, y = rev(x), rev(y)
		}
		a := rol(xor(x[0], y[1]), 1)
		r := shaWords{a, rol(xor(x[1], y[2]), 1), rol(xor(x[2], y[3]), 1), rol(xor(x[3], a), 1)}
		if fn == intrinsic.SHA1Msg2 {
			return rev(r)
		}
		return r
	case intrinsic.SHA256H, intrinsic.SHA256H2, intrinsic.SHA256Rounds2:
		rounds := 4
		if fn == intrinsic.SHA256Rounds2 {
			x, y = shaWords{y[3], y[2], x[3], x[2]}, shaWords{y[1], y[0], x[1], x[0]}
			rounds = 2
		} else if fn == intrinsic.SHA256H2 {
			x, y = y, x
		}
		a, b, c, d := x[0], x[1], x[2], x[3]
		e, f, g, h := y[0], y[1], y[2], y[3]
		for _, k := range z[:rounds] {
			t := add(add(h, sigma(e, 6, 11, 25)), add(ch(e, f, g), k))
			u := add(sigma(a, 2, 13, 22), maj(a, b, c))
			a, b, c, d, e, f, g, h = add(t, u), a, b, c, add(d, t), e, f, g
		}
		if rounds == 2 {
			return shaWords{f, e, b, a}
		}
		if fn == intrinsic.SHA256H2 {
			return shaWords{e, f, g, h}
		}
		return shaWords{a, b, c, d}
	case intrinsic.SHA256Msg1, intrinsic.SHA256SU0:
		return shaWords{add(x[0], s0(x[1])), add(x[1], s0(x[2])), add(x[2], s0(x[3])), add(x[3], s0(y[0]))}
	case intrinsic.SHA256Msg2, intrinsic.SHA256SU1:
		if fn == intrinsic.SHA256SU1 {
			x = shaWords{add(x[0], y[1]), add(x[1], y[2]), add(x[2], y[3]), add(x[3], z[0])}
			y = z
		}
		a, b := add(x[0], s1(y[2])), add(x[1], s1(y[3]))
		return shaWords{a, b, add(x[2], s1(a)), add(x[3], s1(b))}
	}
	panic("invalid SHA opcode")
}
