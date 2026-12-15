//go:build nyanjit_crypto

package compile_test

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math/bits"
	"math/rand/v2"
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

type vec [4]uint32

func rol(x uint32, n int) uint32 { return bits.RotateLeft32(x, n) }

func ch(x, y, z uint32) uint32 { return z ^ (x & (y ^ z)) }

func maj(x, y, z uint32) uint32 { return x&y | (x|y)&z }

func s0(x uint32) uint32 { return rol(x, -7) ^ rol(x, -18) ^ x>>3 }

func s1(x uint32) uint32 { return rol(x, -17) ^ rol(x, -19) ^ x>>10 }

func rev(x vec) vec { return vec{x[3], x[2], x[1], x[0]} }

func round1(x vec, e uint32, w vec, mode int) vec {
	a, b, c, d := x[0], x[1], x[2], x[3]
	for _, k := range w {
		f := b ^ c ^ d
		if mode == 0 {
			f = ch(b, c, d)
		} else if mode == 2 {
			f = maj(b, c, d)
		}
		a, b, c, d, e = rol(a, 5)+f+e+k, a, rol(b, 30), c, d
	}
	return vec{a, b, c, d}
}

func round2(x, y vec, w []uint32) (vec, vec) {
	a, b, c, d := x[0], x[1], x[2], x[3]
	e, f, g, h := y[0], y[1], y[2], y[3]
	for _, k := range w {
		t := h + (rol(e, -6) ^ rol(e, -11) ^ rol(e, -25)) + ch(e, f, g) + k
		u := (rol(a, -2) ^ rol(a, -13) ^ rol(a, -22)) + maj(a, b, c)
		a, b, c, d, e, f, g, h = t+u, a, b, c, d+t, e, f, g
	}
	return vec{a, b, c, d}, vec{e, f, g, h}
}

func next256(x, y vec) vec {
	return vec{x[0] + s0(x[1]), x[1] + s0(x[2]), x[2] + s0(x[3]), x[3] + s0(y[0])}
}

func end256(x, y vec) vec {
	a, b := x[0]+s1(y[2]), x[1]+s1(y[3])
	return vec{a, b, x[2] + s1(a), x[3] + s1(b)}
}

func reference(arm bool, x, y, z vec) (o [11]vec) {
	if arm {
		for m := range 3 {
			o[m] = round1(x, y[0], z, m)
		}
		o[3] = vec{rol(x[0], -2)}
		o[4] = vec{x[0] ^ x[2] ^ z[0], x[1] ^ x[3] ^ z[1], x[2] ^ y[0] ^ z[2], x[3] ^ y[1] ^ z[3]}
		a := rol(x[0]^y[1], 1)
		o[5] = vec{a, rol(x[1]^y[2], 1), rol(x[2]^y[3], 1), rol(x[3]^a, 1)}
		o[6], _ = round2(x, y, z[:])
		_, o[7] = round2(y, x, z[:])
		o[8] = next256(x, y)
		o[9] = end256(vec{x[0] + y[1], x[1] + y[2], x[2] + y[3], x[3] + z[0]}, z)
	} else {
		for m, k := range []uint32{0x5a827999, 0x6ed9eba1, 0x8f1bbcdc, 0xca62c1d6} {
			w := rev(y)
			for i := range w {
				w[i] += k
			}
			o[m] = rev(round1(rev(x), 0, w, m))
		}
		o[4] = y
		o[4][3] += rol(x[3], -2)
		o[5] = vec{x[0] ^ y[2], x[1] ^ y[3], x[2] ^ x[0], x[3] ^ x[1]}
		a := rol(x[3]^y[2], 1)
		o[6] = vec{rol(x[0]^a, 1), rol(x[1]^y[0], 1), rol(x[2]^y[1], 1), a}
		l, r := round2(vec{y[3], y[2], x[3], x[2]}, vec{y[1], y[0], x[1], x[0]}, z[:2])
		o[7] = vec{r[1], r[0], l[1], l[0]}
		o[8] = next256(x, y)
		o[9] = end256(x, y)
	}
	var data [8]byte
	binary.LittleEndian.PutUint32(data[:], y[0])
	binary.LittleEndian.PutUint32(data[4:], y[1])
	for i := range 4 {
		o[10][i] = ^crc32.Update(^x[0], crc32.MakeTable(crc32.Castagnoli), data[:1<<i])
	}
	return
}

func buildCrypto(b *n.Builder, arm bool) {
	src, dst := b.ParamNative(), b.ParamNative()
	typ := ir.Vec(4, 32)
	x := b.VLoad(typ, src)
	second := b.Add(src, b.ConstNative(16))
	y := b.VLoad(typ, second)
	z := b.VLoad(typ, b.Add(src, b.ConstNative(32)))
	var outputs []n.Value
	if arm {
		outputs = []n.Value{
			b.Intrinsic(intrinsic.SHA1C, x, y, z),
			b.Intrinsic(intrinsic.SHA1P, x, y, z),
			b.Intrinsic(intrinsic.SHA1M, x, y, z),
			b.Intrinsic(intrinsic.SHA1H, x),
			b.Intrinsic(intrinsic.SHA1SU0, x, y, z),
			b.Intrinsic(intrinsic.SHA1SU1, x, y),
			b.Intrinsic(intrinsic.SHA256H, x, y, z),
			b.Intrinsic(intrinsic.SHA256H2, x, y, z),
			b.Intrinsic(intrinsic.SHA256SU0, x, y),
			b.Intrinsic(intrinsic.SHA256SU1, x, y, z),
		}
	} else {
		outputs = []n.Value{
			b.Intrinsic(intrinsic.SHA1Rounds4(0), x, y),
			b.Intrinsic(intrinsic.SHA1Rounds4(1), x, y),
			b.Intrinsic(intrinsic.SHA1Rounds4(2), x, y),
			b.Intrinsic(intrinsic.SHA1Rounds4(3), x, y),
			b.Intrinsic(intrinsic.SHA1NextE, x, y),
			b.Intrinsic(intrinsic.SHA1Msg1, x, y),
			b.Intrinsic(intrinsic.SHA1Msg2, x, y),
			b.Intrinsic(intrinsic.SHA256Rounds2, x, y, z),
			b.Intrinsic(intrinsic.SHA256Msg1, x, y),
			b.Intrinsic(intrinsic.SHA256Msg2, x, y),
		}
	}
	for i, v := range outputs {
		b.VStore(b.Add(dst, b.ConstNative(uint64(16*i))), v)
	}
	acc := b.CastUnsigned(b.Load32(src), 32)
	data := b.Load64(second)
	for k, w := range []uint8{8, 16, 32, 64} {
		v := data
		if w != 64 {
			v = b.CastUnsigned(data, w)
		}
		b.Store32(b.Add(dst, b.ConstNative(uint64(160+4*k))), b.Intrinsic(intrinsic.CRC32C, acc, v))
	}
	b.Return(b.ConstNative(0))
}

func cryptoUnit(t *testing.T, spec compile.TargetSpec, arm, bound bool) *compile.Unit {
	t.Helper()
	target, err := compile.NewTarget(spec)
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, CheckSegments: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}, Context: compile.ContextForeign}
	if spec.Architecture != "" && spec.Architecture != runtime.GOARCH {
		f.Context = compile.ContextExternal
	}
	var u *compile.Unit
	if bound {
		b := n.NewBuilderFor(target, f)
		buildCrypto(b, arm)
		u, err = b.Lower()
	} else {
		b := n.NewBuilder()
		buildCrypto(b, arm)
		p, e := b.Finish()
		if e != nil {
			t.Fatal(e)
		}
		u, err = compile.Lower(target, p, f)
	}
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestCryptoExecution(t *testing.T) {
	requireForeign(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, arm := range []bool{true, false} {
			for _, bound := range []bool{false, true} {
				for _, scalar := range []bool{false, true} {
					t.Run(fmt.Sprintf("tier%d/arm%v/bound%v/scalar%v", tier, arm, bound, scalar), func(t *testing.T) {
						spec := compile.TargetSpec{Tier: tier}
						if scalar {
							spec.Vectors = compile.VectorsOff()
							if runtime.GOARCH == "amd64" {
								spec.CPU.Level = "x86-64-v1"
							}
							if runtime.GOARCH == "arm64" {
								spec.CPU.Level = "armv8.0-a"
							}
						}
						u := cryptoUnit(t, spec, arm, bound)
						listing, err := u.Listing()
						if err != nil {
							t.Fatal(err)
						}
						lower := strings.ToLower(listing)
						t.Logf("sha=%d crc=%d", strings.Count(lower, "sha"), strings.Count(lower, "crc32"))
						if scalar && (strings.Contains(lower, "crc32") || strings.Contains(lower, "sha1") || strings.Contains(lower, "sha256")) {
							t.Fatal("optional instructions on baseline")
						}
						tmpl, err := u.Template()
						if err != nil {
							t.Fatal(err)
						}
						code, err := tmpl.Bind(nil)
						if err != nil {
							t.Fatal(err)
						}
						defer code.Close()
						rng := rand.New(rand.NewPCG(13, 71))
						in := new([3]vec)
						b := n.NewBuilder()
						buildCrypto(b, arm)
						program, err := b.Finish()
						if err != nil {
							t.Fatal(err)
						}
						oracle := new([11]vec)
						out := new([11]vec)
						var pin runtime.Pinner
						pin.Pin(in)
						pin.Pin(oracle)
						pin.Pin(out)
						defer pin.Unpin()
						for sample := range 128 {
							for a := range in {
								for j := range in[a] {
									v := rng.Uint32()
									if sample == 0 {
										v = 0
									}
									if sample == 1 {
										v = 0xffffffff
									}
									in[a][j] = v
								}
							}
							want := reference(arm, in[0], in[1], in[2])
							if _, err := irinterp.Run(program, []uint64{uint64(uintptr(unsafe.Pointer(in))), uint64(uintptr(unsafe.Pointer(oracle)))}, nil); err != nil || *oracle != want {
								t.Fatalf("sample %d: interpreter %x, %v want %x", sample, *oracle, err, want)
							}
							if _, err = code.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(out))); err != nil {
								t.Fatal(err)
							}
							for j, w := range want {
								if out[j] != w {
									t.Fatalf("sample %d output %d: got %x want %x", sample, j, out[j], w)
								}
							}
						}
					})
				}
			}
		}
	}
	t.Log(cpuprofile.Host())
}

const testCryptoEnabled = true

func checkCryptoListings(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "386", "ppc64le", "loong64", "riscv64"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, arm := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/tier%d/arm%v", arch, tier, arm), func(t *testing.T) {
					spec := compile.TargetSpec{Architecture: arch, Tier: tier}
					if arch == "arm64" {
						spec.CPU.Extensions = []string{"sha1", "sha2", "crc32"}
					}
					if arch == "amd64" {
						spec.CPU.Extensions = []string{"sse4.2", "sha"}
					}
					u := cryptoUnit(t, spec, arm, false)
					if _, err := u.Template(); err != nil {
						t.Fatal(err)
					}
					l, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					l = strings.ToLower(l)
					if compile.AllocationCheckEnabled || compile.UnitPipeline(u) == "ssa" {
						if strings.Contains(l, "crc32") || strings.Contains(l, "sha1") || strings.Contains(l, "sha256") {
							t.Error("native crypto on a scalar-only path")
						}
						return
					}
					if (arch == "amd64" || arch == "arm64") && strings.Count(l, "crc32") != 4 {
						t.Errorf("missing crc32: %d", strings.Count(l, "crc32"))
					}
					if arm && arch == "arm64" || !arm && arch == "amd64" {
						if !strings.Contains(l, "sha1") || !strings.Contains(l, "sha256") {
							t.Errorf("missing SHA")
						}
					}
				})
			}
		}
	}
}

func TestCryptoCRCOnly(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, native := range []bool{true, false} {
			spec := compile.TargetSpec{Architecture: "amd64", Tier: tier, CPU: abi.CPUProfile{Level: "x86-64-v1"}, Vectors: compile.VectorsOff()}
			if native {
				spec.CPU.Extensions = []string{"sse4.2"}
			}
			target, err := compile.NewTarget(spec)
			if err != nil {
				t.Fatal(err)
			}
			for _, bound := range []bool{false, true} {
				f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, CheckSegments: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}}
				b := n.NewBuilder()
				if bound {
					b = n.NewBuilderFor(target, f)
				}
				acc, data := b.ParamBits(32), b.ParamBits(64)
				for _, width := range []uint8{8, 16, 32, 64} {
					acc = b.Intrinsic(intrinsic.CRC32C, acc, b.CastUnsigned(data, width))
				}
				b.Return(acc)
				var u *compile.Unit
				if bound {
					u, err = b.Lower()
				} else {
					p, e := b.Finish()
					if e != nil {
						t.Fatal(e)
					}
					u, err = compile.Lower(target, p, f)
				}
				if err != nil {
					t.Fatal(err)
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatal(err)
				}
				want := 0
				if native && !compile.AllocationCheckEnabled && compile.UnitPipeline(u) != "ssa" {
					want = 4
				}
				if got := strings.Count(strings.ToLower(listing), "crc32"); got != want {
					t.Errorf("tier %v bound %v: got %d crc32, want %d", tier, bound, got, want)
				}
			}
		}
	}
}
