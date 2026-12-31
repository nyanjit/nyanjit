package irinterp

import (
	"math/bits"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

// crypto evaluates the raw reflected CRC recurrence, SHA instructions on
// little-endian lanes and AES round steps on bytes. Keep Intel's reversed
// state layout at the edges.
func (m *machine) crypto(i int, ins *ir.Instruction) bool {
	id := intrinsic.ID(ins.Imm)
	if id == intrinsic.CRC32C {
		a, b := m.vals[ins.Args[0]], m.vals[ins.Args[1]]
		crc, x := uint32(a.x), b.x
		for range width(&m.ops[ins.Args[1]]) {
			bit := (crc ^ uint32(x)) & 1
			crc = crc>>1 ^ (0-bit)&0x82f63b78
			x >>= 1
		}
		m.vals[i] = value{x: uint64(crc), t: merge(a, b)}
		return true
	}
	if id >= intrinsic.AESE && id <= intrinsic.AESIMC {
		m.aes(i, id, ins.Args)
		return true
	}
	if id < intrinsic.SHA1NextE || id > intrinsic.SHA1Rounds4(3) {
		return false
	}
	var args [3]value
	var words [3][4]uint32
	for j, v := range ins.Args {
		args[j] = m.vals[v]
		for k, x := range args[j].lanes {
			words[j][k] = uint32(x)
		}
	}
	out := shaInstruction(id, words[0], words[1], words[2])
	m.vals[i] = value{lanes: []uint64{uint64(out[0]), uint64(out[1]), uint64(out[2]), uint64(out[3])}, t: merge(args[:len(ins.Args)]...)}
	return true
}

func shaInstruction(id intrinsic.ID, x, y, z [4]uint32) (out [4]uint32) {
	rot := bits.RotateLeft32
	switch id {
	case intrinsic.SHA1H:
		out[0] = rot(x[0], -2)
	case intrinsic.SHA1NextE:
		out = y
		out[3] += rot(x[3], -2)
	case intrinsic.SHA1Msg1:
		out = [4]uint32{x[0] ^ y[2], x[1] ^ y[3], x[2] ^ x[0], x[3] ^ x[1]}
	case intrinsic.SHA1SU0:
		for i, v := range [4]uint32{x[2], x[3], y[0], y[1]} {
			out[i] = x[i] ^ v ^ z[i]
		}
	case intrinsic.SHA1SU1, intrinsic.SHA1Msg2:
		// The last recurrence reads the first newly produced word.
		lane := func(i int) int {
			if id == intrinsic.SHA1Msg2 {
				return 3 - i
			}
			return i
		}
		for i := range 3 {
			out[lane(i)] = rot(x[lane(i)]^y[lane(i+1)], 1)
		}
		out[lane(3)] = rot(x[lane(3)]^out[lane(0)], 1)
	case intrinsic.SHA256SU0, intrinsic.SHA256Msg1:
		for i, v := range [4]uint32{x[1], x[2], x[3], y[0]} {
			out[i] = x[i] + (rot(v, -7) ^ rot(v, -18) ^ v>>3)
		}
	case intrinsic.SHA256SU1, intrinsic.SHA256Msg2:
		if id == intrinsic.SHA256SU1 {
			for i, v := range [4]uint32{y[1], y[2], y[3], z[0]} {
				x[i] += v
			}
			y = z
		}
		for i := range out {
			v := y[2+i%2]
			if i >= 2 {
				v = out[i-2]
			}
			out[i] = x[i] + (rot(v, -17) ^ rot(v, -19) ^ v>>10)
		}
	case intrinsic.SHA256H, intrinsic.SHA256H2, intrinsic.SHA256Rounds2:
		rounds := 4
		if id == intrinsic.SHA256H2 {
			x, y = y, x
		}
		if id == intrinsic.SHA256Rounds2 {
			rounds = 2
			x, y = [4]uint32{y[3], y[2], x[3], x[2]}, [4]uint32{y[1], y[0], x[1], x[0]}
		}
		for _, k := range z[:rounds] {
			a, b, c, d := x[0], x[1], x[2], x[3]
			e, f, g, h := y[0], y[1], y[2], y[3]
			t := h + k + (rot(e, -6) ^ rot(e, -11) ^ rot(e, -25)) + (e&f ^ (^e)&g)
			u := (rot(a, -2) ^ rot(a, -13) ^ rot(a, -22)) + (a&b ^ a&c ^ b&c)
			x, y = [4]uint32{t + u, a, b, c}, [4]uint32{d + t, e, f, g}
		}
		if rounds == 2 {
			return [4]uint32{y[1], y[0], x[1], x[0]}
		}
		if id == intrinsic.SHA256H2 {
			return y
		}
		return x
	default:
		mode, e := id-intrinsic.SHA1C, y[0]
		intel := id >= intrinsic.SHA1Rounds4(0)
		reverse := func(v [4]uint32) [4]uint32 { return [4]uint32{v[3], v[2], v[1], v[0]} }
		if intel {
			mode, e = id-intrinsic.SHA1Rounds4(0), 0
			x, z = reverse(x), reverse(y)
			k := [4]uint32{0x5a827999, 0x6ed9eba1, 0x8f1bbcdc, 0xca62c1d6}[mode]
			for i := range z {
				z[i] += k
			}
		}
		for _, w := range z {
			a, b, c, d := x[0], x[1], x[2], x[3]
			f := b ^ c ^ d
			switch mode {
			case 0:
				f = b&c ^ (^b)&d
			case 2:
				f = b&c ^ b&d ^ c&d
			}
			x, e = [4]uint32{rot(a, 5) + f + e + w, a, rot(b, -2), c}, d
		}
		if intel {
			return reverse(x)
		}
		return x
	}
	return
}
