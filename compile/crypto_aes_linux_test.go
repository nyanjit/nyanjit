//go:build nyanjit_crypto

package compile_test

import (
	"crypto/aes"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/cpuprofile"
	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/irinterp"
	"github.com/nyanjit/nyanjit/ir"
)

// aesSchedule is the AES-128 key schedule (FIPS-197 5.2) and the
// decryption keys of the equivalent inverse cipher (5.3.5), whose middle
// keys are InvMixColumns of the encryption keys. Go's crypto/aes checks
// the result through the blocks it encrypts.
func aesSchedule(key [16]byte) (enc, dec [11][16]byte) {
	var sbox [256]byte
	mul := func(a, b byte) (p byte) {
		for ; b != 0; b >>= 1 {
			if b&1 != 0 {
				p ^= a
			}
			a = a<<1 ^ 0x1b*(a>>7)
		}
		return
	}
	for x := range 256 {
		y := byte(0)
		if x != 0 {
			y = 1
			for range 254 {
				y = mul(y, byte(x))
			}
		}
		r := func(n uint) byte { return y<<n | y>>(8-n) }
		sbox[x] = y ^ r(1) ^ r(2) ^ r(3) ^ r(4) ^ 0x63
	}
	enc[0] = key
	rcon := byte(1)
	for i := 1; i < 11; i++ {
		p := enc[i-1]
		t := [4]byte{sbox[p[13]] ^ rcon, sbox[p[14]], sbox[p[15]], sbox[p[12]]}
		for c := range 4 {
			for r := range 4 {
				t[r] ^= p[r+4*c]
				enc[i][r+4*c] = t[r]
			}
		}
		rcon = mul(rcon, 2)
	}
	dec[0], dec[10] = enc[10], enc[0]
	for i := 1; i < 10; i++ {
		k := enc[10-i]
		for c := range 4 {
			for r := range 4 {
				dec[i][r+4*c] = mul(14, k[r+4*c]) ^ mul(11, k[(r+1)%4+4*c]) ^ mul(13, k[(r+2)%4+4*c]) ^ mul(9, k[(r+3)%4+4*c])
			}
		}
	}
	return
}

// aesMemory is what an AES program reads and writes: the encryption and
// decryption round keys, a plaintext and a ciphertext, and the two results.
type aesMemory struct {
	enc, dec [11][16]byte
	plain    [16]byte
	cipher   [16]byte
	out      [2][16]byte
}

// buildAES encrypts plain and decrypts cipher with AES-128 from the
// round steps: nine AESE+AESMC (AESD+AESIMC) rounds, then AESE (AESD)
// and an xor with the last key. In a loop the state is a vector Var and
// the round key is loaded from memory by the round counter.
func buildAES(b *n.Builder, loop bool) {
	m := b.ParamNative()
	typ := ir.Vec(16, 8)
	at := func(offset uint64) n.Value { return b.Add(m, b.ConstNative(offset)) }
	key := func(base uint64, i int) n.Value { return b.VLoad(typ, at(base+16*uint64(i))) }
	// Vars are declared in the entry sequence, before any label.
	var v, i n.Var
	if loop {
		v, i = b.Var(b.VLoad(typ, at(352))), b.Var(b.ConstNative(0))
	}
	for half, step := range [2][2]intrinsic.ID{{intrinsic.AESE, intrinsic.AESMC}, {intrinsic.AESD, intrinsic.AESIMC}} {
		keys := uint64(176 * half)
		var s n.Value
		if loop {
			if half == 1 {
				b.Set(v, b.VLoad(typ, at(368)))
				b.Set(i, b.ConstNative(0))
			}
			l := b.NewLabel()
			b.Bind(l)
			k := b.VLoad(typ, b.Add(at(keys), b.ShiftLeft(b.Get(i), 4)))
			b.Set(v, b.Intrinsic(step[1], b.Intrinsic(step[0], b.Get(v), k)))
			next := b.Add(b.Get(i), b.ConstNative(1))
			b.Set(i, next)
			b.Branch(b.CompareImmediate(next, ir.BranchNotEqual, 9), l)
			s = b.Get(v)
		} else {
			s = b.VLoad(typ, at(352+16*uint64(half)))
			for i := range 9 {
				s = b.Intrinsic(step[1], b.Intrinsic(step[0], s, key(keys, i)))
			}
		}
		s = b.Xor(b.Intrinsic(step[0], s, key(keys, 9)), key(keys, 10))
		b.VStore(at(384+16*uint64(half)), s)
	}
	b.Return(b.ConstNative(0))
}

func aesUnit(t *testing.T, spec compile.TargetSpec, loop, bound, harden bool) (*compile.Unit, error) {
	t.Helper()
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, CheckSegments: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}, Context: compile.ContextForeign}
	if spec.Architecture != "" && spec.Architecture != runtime.GOARCH {
		f.Context = compile.ContextExternal
	}
	f.Harden = harden
	if bound {
		b := n.NewBuilderFor(target, f)
		buildAES(b, loop)
		return b.Lower()
	}
	b := n.NewBuilder()
	buildAES(b, loop)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return compile.Lower(target, p, f)
}

func aesProgram(t *testing.T, loop bool) *ir.SealedProgram {
	t.Helper()
	b := n.NewBuilder()
	buildAES(b, loop)
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fipsAES fills mem with the FIPS-197 Appendix C.1 key, plaintext and
// ciphertext.
func fipsAES(t *testing.T, mem *aesMemory) {
	t.Helper()
	key, _ := hex.DecodeString("000102030405060708090a0b0c0d0e0f")
	plain, _ := hex.DecodeString("00112233445566778899aabbccddeeff")
	cipher, _ := hex.DecodeString("69c4e0d86a7b0430d8cdb78070b4c55a")
	mem.enc, mem.dec = aesSchedule([16]byte(key))
	mem.plain, mem.cipher = [16]byte(plain), [16]byte(cipher)
}

// TestAESInterpreter checks the interpreter's AES steps, composed into
// AES-128 by the program, against Go's crypto/aes.
func TestAESInterpreter(t *testing.T) {
	for _, loop := range []bool{false, true} {
		p := aesProgram(t, loop)
		mem := new(aesMemory)
		var pin runtime.Pinner
		pin.Pin(mem)
		defer pin.Unpin()
		rng := rand.New(rand.NewPCG(2001, 197))
		for sample := range 64 {
			if sample == 0 {
				fipsAES(t, mem)
			} else {
				aesSample(t, rng, mem)
			}
			mem.out = [2][16]byte{}
			if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(mem)))}, nil); err != nil {
				t.Fatal(err)
			}
			if mem.out[0] != mem.cipher || mem.out[1] != mem.plain {
				t.Errorf("loop %t sample %d: encrypt %x want %x, decrypt %x want %x", loop, sample, mem.out[0], mem.cipher, mem.out[1], mem.plain)
			}
		}
	}
}

// aesSample fills mem with a random key, plaintext and the ciphertext
// crypto/aes gives, and a ciphertext of its own to decrypt.
func aesSample(t *testing.T, rng *rand.Rand, mem *aesMemory) {
	t.Helper()
	var key [16]byte
	for i := range key {
		key[i], mem.plain[i] = byte(rng.Uint32()), byte(rng.Uint32())
	}
	c, err := aes.NewCipher(key[:])
	if err != nil {
		t.Fatal(err)
	}
	c.Encrypt(mem.cipher[:], mem.plain[:])
	mem.enc, mem.dec = aesSchedule(key)
}

// TestAESExecution runs AES-128 encryption and decryption from rounds at
// both tiers, unrolled and in a loop over a vector Var, sealed and bound,
// against the interpreter and crypto/aes. The listing has one AESE (AESD)
// and one AESMC (AESIMC) per round, AESMC writing AESE's register right
// after it, the pair cores fuse.
// aesForcedSSA reports whether NYANJIT_INTERNAL_OPTIMIZED=ssa sends tier's
// programs to the SSA pipeline, which has no AES lowering and refuses them.
func aesForcedSSA(tier compile.Tier) bool {
	return tier == compile.TierOptimized && os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") == "ssa"
}

func TestAESExecution(t *testing.T) {
	requireForeign(t)
	if runtime.GOARCH != "arm64" || !cpuprofile.Host().Has("aes") {
		t.Skip("needs an arm64 host with aes")
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		if aesForcedSSA(tier) {
			continue
		}
		for _, loop := range []bool{false, true} {
			for _, bound := range []bool{false, true} {
				t.Run(fmt.Sprintf("tier%d/loop%t/bound%t", tier, loop, bound), func(t *testing.T) {
					u, err := aesUnit(t, compile.TargetSpec{Tier: tier}, loop, bound, false)
					if compile.AllocationCheckEnabled {
						// The checked allocator lowers no crypto natively.
						if u != nil || !errors.Is(err, compile.ErrUnsupported) {
							t.Fatalf("allocation check: unit %t, %v", u != nil, err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					listing, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					checkAESListing(t, listing, loop)
					tmpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					code, err := tmpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					p := aesProgram(t, loop)
					mem, oracle := new(aesMemory), new(aesMemory)
					var pin runtime.Pinner
					pin.Pin(mem)
					pin.Pin(oracle)
					defer pin.Unpin()
					rng := rand.New(rand.NewPCG(1, 197))
					for sample := range 64 {
						if sample == 0 {
							fipsAES(t, mem)
						} else {
							aesSample(t, rng, mem)
						}
						*oracle = *mem
						if _, err := irinterp.Run(p, []uint64{uint64(uintptr(unsafe.Pointer(oracle)))}, nil); err != nil {
							t.Fatal(err)
						}
						if _, err := code.Call(uintptr(unsafe.Pointer(mem))); err != nil {
							t.Fatal(err)
						}
						if mem.out != oracle.out || mem.out[0] != mem.cipher || mem.out[1] != mem.plain {
							t.Fatalf("sample %d: native %x, interpreter %x, want %x %x", sample, mem.out, oracle.out, mem.cipher, mem.plain)
						}
					}
				})
			}
		}
	}
}

// checkAESListing counts the AES instructions and checks that each
// AESMC (AESIMC) reads and writes the register the AESE (AESD) just
// before it wrote.
func checkAESListing(t *testing.T, listing string, loop bool) {
	t.Helper()
	var lines []string
	for _, l := range strings.Split(strings.ToLower(listing), "\n") {
		if f := strings.Fields(l); len(f) > 1 {
			lines = append(lines, strings.Join(f[1:], " "))
		}
	}
	rounds := 10
	if loop {
		rounds = 2
	}
	count := map[string]int{}
	pairs := 0
	for k, l := range lines {
		name, operands, _ := strings.Cut(l, " ")
		count[name]++
		if (name == "aese" || name == "aesd") && k+1 < len(lines) {
			want := map[string]string{"aese": "aesmc ", "aesd": "aesimc "}[name]
			reg, _, _ := strings.Cut(operands, ",")
			if lines[k+1] == want+reg+", "+reg {
				pairs++
			}
		}
	}
	if count["aese"] != rounds || count["aesd"] != rounds || count["aesmc"] != rounds-1 || count["aesimc"] != rounds-1 {
		t.Errorf("aese %d aesd %d aesmc %d aesimc %d, want %d, %d\n%s", count["aese"], count["aesd"], count["aesmc"], count["aesimc"], rounds, rounds-1, listing)
	}
	if want := 2 * (rounds - 1); pairs != want {
		t.Errorf("%d fused AESE+AESMC or AESD+AESIMC pairs, want %d\n%s", pairs, want, listing)
	}
	t.Logf("%d instructions: aese %d aesd %d aesmc %d aesimc %d, fused pairs %d, ins %d umov %d", len(lines), count["aese"], count["aesd"], count["aesmc"], count["aesimc"], pairs, count["ins"], count["umov"])
}

// TestAESRefusal checks that an AES ID has no portable expansion: on an
// arm64 profile without aes, on every other target, with vectors off and
// under Harden, lowering fails with an error that matches
// compile.ErrUnsupported.
func TestAESRefusal(t *testing.T) {
	for _, c := range []struct {
		name   string
		spec   compile.TargetSpec
		harden bool
	}{
		{"arm64 without aes", compile.TargetSpec{Architecture: "arm64", CPU: abi.CPUProfile{Extensions: []string{"crc32", "sha1", "sha2", "pmull"}}}, false},
		{"arm64 aes, vectors off", compile.TargetSpec{Architecture: "arm64", CPU: abi.CPUProfile{Extensions: []string{"aes"}}, Vectors: compile.VectorsOff()}, false},
		{"arm64 aes, Harden", compile.TargetSpec{Architecture: "arm64", CPU: abi.CPUProfile{Extensions: []string{"aes"}}}, true},
		{"amd64", compile.TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Level: "x86-64-v3", Extensions: []string{"sse4.2", "sha", "pclmulqdq"}}}, false},
		{"386", compile.TargetSpec{Architecture: "386"}, false},
		{"loong64", compile.TargetSpec{Architecture: "loong64"}, false},
		{"ppc64le", compile.TargetSpec{Architecture: "ppc64le"}, false},
		{"riscv64", compile.TargetSpec{Architecture: "riscv64"}, false},
		{"wasm", compile.TargetSpec{Architecture: "wasm"}, false},
		{"ebpf", compile.TargetSpec{Architecture: "ebpf"}, false},
	} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, loop := range []bool{false, true} {
				for _, bound := range []bool{false, true} {
					spec := c.spec
					spec.Tier = tier
					u, err := aesUnit(t, spec, loop, bound, c.harden)
					if u != nil || !errors.Is(err, compile.ErrUnsupported) || errors.Is(err, compile.ErrInvalidFunction) {
						t.Errorf("%s tier %d loop %t bound %t: unit %t, %v", c.name, tier, loop, bound, u != nil, err)
					} else if tier == compile.TierBaseline && !loop && !bound {
						t.Logf("%s: %v", c.name, err)
					}
				}
			}
		}
	}
	// One AES ID among SHA IDs fails the whole function, and so does each
	// ID alone.
	for _, id := range []intrinsic.ID{intrinsic.AESE, intrinsic.AESD, intrinsic.AESMC, intrinsic.AESIMC} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: tier, CPU: abi.CPUProfile{Extensions: []string{"sha2"}}})
			if err != nil {
				t.Fatal(err)
			}
			b := n.NewBuilder()
			ptr := b.ParamNative()
			x := b.VLoad(ir.Vec(16, 8), ptr)
			args := []n.Value{x, x}
			if id == intrinsic.AESMC || id == intrinsic.AESIMC {
				args = args[:1]
			}
			b.VStore(ptr, b.Intrinsic(id, args...))
			b.Return(b.ConstBits(32, 0))
			p, err := b.Finish()
			if err != nil {
				t.Fatal(err)
			}
			if u, err := compile.Lower(target, p, compile.Func{CheckSegments: true, Context: compile.ContextExternal}); u != nil || !errors.Is(err, compile.ErrUnsupported) {
				t.Errorf("%v tier %d: unit %t, %v", id, tier, u != nil, err)
			}
		}
	}
}

// TestCryptoStreamChain checks hardware results that feed later hardware
// operations in a Stream, which read the earlier result's register: SHA
// and AES chains, a result used twice, by a non-crypto operation and as a
// destructive operand that stays live, at both tiers, against the
// interpreter.
func TestCryptoStreamChain(t *testing.T) {
	requireForeign(t)
	host := cpuprofile.Host()
	if runtime.GOARCH != "arm64" || !host.Has("aes") || !host.Has("sha1") || !host.Has("sha2") {
		t.Skip("needs an arm64 host with aes, sha1 and sha2")
	}
	if compile.AllocationCheckEnabled {
		t.Skip("the checked allocator lowers no crypto natively; TestAESExecution checks the refusal")
	}
	build := func(b *n.Builder) {
		src, dst := b.ParamNative(), b.ParamNative()
		words, bytes := ir.Vec(4, 32), ir.Vec(16, 8)
		at := func(p n.Value, off uint64) n.Value { return b.Add(p, b.ConstNative(off)) }
		x, y, z := b.VLoad(words, src), b.VLoad(words, at(src, 16)), b.VLoad(words, at(src, 32))
		h := b.Intrinsic(intrinsic.SHA256H, x, y, z)
		h2 := b.Intrinsic(intrinsic.SHA256H2, y, h, z)
		c := b.Intrinsic(intrinsic.SHA1C, h, h2, h)
		e := b.Intrinsic(intrinsic.SHA1H, c)
		su := b.Intrinsic(intrinsic.SHA256SU1, h2, c, e)
		mixed := b.Xor(h, su)
		s, k := b.VLoad(bytes, at(src, 48)), b.VLoad(bytes, at(src, 64))
		r := b.Intrinsic(intrinsic.AESE, s, k)
		m := b.Intrinsic(intrinsic.AESMC, r)
		// r stays live past AESE of m: the destructive operand is copied.
		d := b.Intrinsic(intrinsic.AESD, m, r)
		i := b.Intrinsic(intrinsic.AESIMC, d)
		for j, v := range []n.Value{h, h2, c, e, su, mixed, r, m, d, i, b.Intrinsic(intrinsic.AESE, i, i)} {
			b.VStore(at(dst, 16*uint64(j)), v)
		}
		b.Return(b.ConstNative(0))
	}
	ref := n.NewBuilder()
	build(ref)
	program, err := ref.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		if aesForcedSSA(tier) {
			continue
		}
		for _, bound := range []bool{false, true} {
			checkStreamChain(t, build, program, tier, bound)
		}
	}
}

// checkStreamChain lowers build at tier and runs it against the
// interpreter's run of program.
func checkStreamChain(t *testing.T, build func(*n.Builder), program *ir.SealedProgram, tier compile.Tier, bound bool) {
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, CheckSegments: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}, Context: compile.ContextForeign}
	var u *compile.Unit
	if bound {
		b := n.NewBuilderFor(target, f)
		build(b)
		u, err = b.Lower()
	} else {
		u, err = compile.Lower(target, program, f)
	}
	if err != nil {
		t.Fatal(err)
	}
	listing, _ := u.Listing()
	tmpl, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := tmpl.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	defer code.Close()
	in, out, oracle := new([5][16]byte), new([11][16]byte), new([11][16]byte)
	var pin runtime.Pinner
	pin.Pin(in)
	pin.Pin(out)
	pin.Pin(oracle)
	defer pin.Unpin()
	rng := rand.New(rand.NewPCG(3, uint64(tier)))
	for sample := range 64 {
		for j := range in {
			for k := range in[j] {
				in[j][k] = byte(rng.Uint32())
			}
		}
		if _, err := irinterp.Run(program, []uint64{uint64(uintptr(unsafe.Pointer(in))), uint64(uintptr(unsafe.Pointer(oracle)))}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := code.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(out))); err != nil {
			t.Fatal(err)
		}
		if *out != *oracle {
			t.Fatalf("tier %d bound %t sample %d: got %x want %x\n%s", tier, bound, sample, *out, *oracle, listing)
		}
	}
	t.Logf("tier %d bound %t: %d listing lines", tier, bound, strings.Count(listing, "\n"))
}
