package irinterp

import "github.com/nyanjit/nyanjit/backend/intrinsic"

// aesState is the sixteen-byte AES state as the Arm instructions hold
// it: byte 0 the lowest lane, byte r+4c row r of column c (FIPS-197 3.4).
type aesState [16]byte

// aesSBox and aesInvSBox are FIPS-197 5.1.1 and 5.3.2, computed from
// their definition: the multiplicative inverse in GF(2^8) modulo
// x^8+x^4+x^3+x+1, with 0 mapped to 0, then the affine transformation
// b ^ rotl(b,1) ^ rotl(b,2) ^ rotl(b,3) ^ rotl(b,4) ^ 0x63.
var aesSBox, aesInvSBox = aesBoxes()

// aesMul multiplies in GF(2^8) modulo 0x11b (FIPS-197 4.2).
func aesMul(a, b byte) byte {
	var p byte
	for b != 0 {
		if b&1 != 0 {
			p ^= a
		}
		hi := a & 0x80
		a <<= 1
		if hi != 0 {
			a ^= 0x1b
		}
		b >>= 1
	}
	return p
}

func aesBoxes() (box, inv [256]byte) {
	rotl := func(b byte, n uint) byte { return b<<n | b>>(8-n) }
	for x := range 256 {
		var y byte
		// The inverse is x^254, x^-1 for x != 0 and 0 for 0.
		if x != 0 {
			y = 1
			for range 254 {
				y = aesMul(y, byte(x))
			}
		}
		s := y ^ rotl(y, 1) ^ rotl(y, 2) ^ rotl(y, 3) ^ rotl(y, 4) ^ 0x63
		box[x], inv[s] = s, byte(x)
	}
	return
}

// aesInstruction is AESE, AESD, AESMC or AESIMC of x and, for the first
// two, key.
func aesInstruction(id intrinsic.ID, x, key aesState) (out aesState) {
	switch id {
	case intrinsic.AESE, intrinsic.AESD:
		for i := range x {
			x[i] ^= key[i]
		}
		for r := range 4 {
			for c := range 4 {
				if id == intrinsic.AESE {
					// ShiftRows: row r moves left by r columns.
					out[r+4*c] = aesSBox[x[r+4*((c+r)%4)]]
				} else {
					// InvShiftRows: row r moves right by r columns.
					out[r+4*((c+r)%4)] = aesInvSBox[x[r+4*c]]
				}
			}
		}
	case intrinsic.AESMC, intrinsic.AESIMC:
		m := [4]byte{2, 3, 1, 1}
		if id == intrinsic.AESIMC {
			m = [4]byte{14, 11, 13, 9}
		}
		for c := range 4 {
			for r := range 4 {
				var v byte
				for k := range 4 {
					v ^= aesMul(m[(k-r+4)%4], x[k+4*c])
				}
				out[r+4*c] = v
			}
		}
	}
	return
}

// aes evaluates an AES intrinsic on sixteen 8-bit lanes.
func (m *machine) aes(i int, id intrinsic.ID, args []int) {
	var in [2]aesState
	var vals [2]value
	for j, v := range args {
		vals[j] = m.vals[v]
		for k, x := range vals[j].lanes {
			in[j][k] = byte(x)
		}
	}
	out := aesInstruction(id, in[0], in[1])
	lanes := make([]uint64, len(out))
	for k, b := range out {
		lanes[k] = uint64(b)
	}
	m.vals[i] = value{lanes: lanes, t: merge(vals[:len(args)]...)}
}
