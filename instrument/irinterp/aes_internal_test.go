package irinterp

import (
	"bytes"
	"crypto/aes"
	"encoding/hex"
	"math/rand/v2"
	"testing"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
)

// aesExpand is the AES-128 key schedule of FIPS-197 5.2.
func aesExpand(key [16]byte) (rk [11]aesState) {
	rk[0] = key
	rcon := byte(1)
	for i := 1; i < 11; i++ {
		p := rk[i-1]
		t := [4]byte{aesSBox[p[13]] ^ rcon, aesSBox[p[14]], aesSBox[p[15]], aesSBox[p[12]]}
		for c := range 4 {
			for r := range 4 {
				t[r] ^= p[r+4*c]
				rk[i][r+4*c] = t[r]
			}
		}
		rcon = aesMul(rcon, 2)
	}
	return
}

// aesEncrypt and aesDecrypt compose AES-128 from the four steps as Arm
// code does: nine AESE+AESMC rounds, then AESE and the last key; the
// decryption uses the equivalent inverse cipher (FIPS-197 5.3.5), whose
// middle round keys are InvMixColumns of the encryption keys.
func aesEncrypt(rk [11]aesState, s aesState) aesState {
	for i := range 9 {
		s = aesInstruction(intrinsic.AESMC, aesInstruction(intrinsic.AESE, s, rk[i]), aesState{})
	}
	s = aesInstruction(intrinsic.AESE, s, rk[9])
	for i := range s {
		s[i] ^= rk[10][i]
	}
	return s
}

func aesDecrypt(rk [11]aesState, s aesState) aesState {
	for i := range 9 {
		k := aesInstruction(intrinsic.AESIMC, rk[10-i], aesState{})
		if i == 0 {
			k = rk[10]
		}
		s = aesInstruction(intrinsic.AESIMC, aesInstruction(intrinsic.AESD, s, k), aesState{})
	}
	s = aesInstruction(intrinsic.AESD, s, aesInstruction(intrinsic.AESIMC, rk[1], aesState{}))
	for i := range s {
		s[i] ^= rk[0][i]
	}
	return s
}

func TestAESReference(t *testing.T) {
	// FIPS-197 5.1.1 Figure 7 and 5.3.2 Figure 14 spot values.
	if aesSBox[0x00] != 0x63 || aesSBox[0x53] != 0xed || aesSBox[0xff] != 0x16 || aesInvSBox[0x63] != 0x00 || aesInvSBox[0x00] != 0x52 {
		t.Fatalf("S-box %#x %#x %#x, inverse %#x %#x", aesSBox[0], aesSBox[0x53], aesSBox[0xff], aesInvSBox[0x63], aesInvSBox[0])
	}
	// FIPS-197 Appendix C.1.
	key, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	plain, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	cipher, _ := hex.DecodeString("69c4e0d86a7b0430d8cdb78070b4c55a")
	rk := aesExpand([16]byte(key))
	if got := aesEncrypt(rk, aesState(plain)); !bytes.Equal(got[:], cipher) {
		t.Fatalf("encrypt %x, want %x", got, cipher)
	}
	if got := aesDecrypt(rk, aesState(cipher)); !bytes.Equal(got[:], plain) {
		t.Fatalf("decrypt %x, want %x", got, plain)
	}
	rng := rand.New(rand.NewPCG(5, 197))
	for range 256 {
		var k, p [16]byte
		for i := range k {
			k[i], p[i] = byte(rng.Uint32()), byte(rng.Uint32())
		}
		c, err := aes.NewCipher(k[:])
		if err != nil {
			t.Fatal(err)
		}
		var want [16]byte
		c.Encrypt(want[:], p[:])
		rk := aesExpand(k)
		if got := aesEncrypt(rk, p); got != want {
			t.Fatalf("key %x block %x: encrypt %x, want %x", k, p, got, want)
		}
		if got := aesDecrypt(rk, want); got != p {
			t.Fatalf("key %x: decrypt %x, want %x", k, got, p)
		}
	}
}
