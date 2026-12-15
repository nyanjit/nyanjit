package compile_test

import (
	"fmt"
	"math"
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
	"github.com/nyanjit/nyanjit/ir"
)

func packedUnit(spec compile.TargetSpec, bound bool, build func(*n.Builder)) (*compile.Unit, error) {
	target, err := compile.NewTarget(spec)
	if err != nil {
		return nil, err
	}
	f := compile.Func{ABI: abi.C, CheckSegments: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 65536}, Context: compile.ContextExternal}
	if spec.Architecture == runtime.GOARCH {
		f.Context = compile.ContextForeign
	}
	if bound {
		b := n.NewBuilderFor(target, f)
		build(b)
		return b.Lower()
	}
	b := n.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		return nil, err
	}
	return compile.Lower(target, p, f)
}

func TestPackedEstimatesAndClears(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, bound := range []bool{false, true} {
			for _, lanes := range []uint16{4, 8} {
				t.Run(fmt.Sprintf("tier%d/bound%v/x%d", tier, bound, lanes), func(t *testing.T) {
					spec := compile.TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Extensions: []string{"avx"}}, Tier: tier}
					u, err := packedUnit(spec, bound, func(b *n.Builder) {
						src, dst := b.ParamNative(), b.ParamNative()
						v := b.VLoad(ir.Vec(lanes, 32), src)
						x := b.Intrinsic(intrinsic.RCPPS, v)
						b.VZeroUpper()
						y := b.Intrinsic(intrinsic.RSQRTPS, v)
						b.VZeroAll()
						b.VStore(dst, x)
						b.VStore(b.Add(dst, b.ConstNative(32)), y)
						b.VStore(b.Add(dst, b.ConstNative(64)), v)
						b.Return(b.ConstNative(0))
					})
					if err != nil {
						t.Fatal(err)
					}
					s, err := u.Listing()
					if err != nil {
						t.Fatal(err)
					}
					s = strings.ToLower(s)
					pieces := int(lanes / 4)
					if compile.AllocationCheckEnabled {
						pieces = 0
					}
					for name, count := range map[string]int{"rcpps": pieces, "rsqrtps": pieces, "vzeroupper": 1, "vzeroall": 1} {
						if strings.Count(s, name) != count {
							t.Fatalf("%s count, listing\n%s", name, s)
						}
					}
					if len(u.Report().ClobberedFPRegisters()) != 16 {
						t.Fatal(u.Report().ClobberedFPRegisters())
					}
					want := abi.Native
					if lanes == 8 {
						want = abi.Split
					}
					if compile.AllocationCheckEnabled {
						want = abi.Scalarized
					}
					found := 0
					for _, op := range u.Report().VectorOperations() {
						if op.Operation == uint8(ir.OpIntrinsic) {
							found++
							if op.Type != ir.Vec(lanes, 32) || op.Lowering != want {
								t.Fatal(op)
							}
						}
					}
					if found != 2 {
						t.Fatal(u.Report().VectorOperations())
					}
					tmpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					if runtime.GOARCH != "amd64" {
						return
					}
					cpu, err := cpuprofile.Host().Resolved("amd64")
					if err != nil || !cpu.Has("avx") {
						t.Skip("requires AVX")
					}
					requireForeign(t)
					code, err := tmpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					in := &[8]float32{1, 3, 7, 11, 5, 9, 25, 2}
					out := new([24]float32)
					var pin runtime.Pinner
					pin.Pin(in)
					pin.Pin(out)
					defer pin.Unpin()
					if _, err = code.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(out))); err != nil {
						t.Fatal(err)
					}
					for k, v := range in[:lanes] {
						if out[k+16] != v || !(math.Abs(float64(out[k])*float64(v)-1) <= 0.000367 && math.Abs(float64(out[k+8])*math.Sqrt(float64(v))-1) <= 0.000367) {
							t.Fatalf("lane %d: %v", k, out)
						}
					}
				})
			}
		}
	}
}

func TestPackedGuards(t *testing.T) {
	for _, id := range []intrinsic.ID{intrinsic.RCPPS, intrinsic.RSQRTPS} {
		for _, args := range [][]ir.Type{nil, {ir.Scalar(32)}, {ir.Vec(4, 64)}, {ir.Vec(2, 32)}, {ir.Vec(4, 32), ir.Vec(4, 32)}} {
			if _, ok := id.Result(args...); ok {
				t.Fatal(id, args)
			}
		}
	}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, bound := range []bool{false, true} {
			for _, all := range []bool{false, true} {
				for _, arch := range []string{"arm64", "amd64", "386", "loong64", "ppc64le", "riscv64"} {
					spec := compile.TargetSpec{Architecture: arch, Tier: tier}
					if arch == "amd64" {
						spec.CPU.Level = "x86-64-v1"
					}
					_, err := packedUnit(spec, bound, func(b *n.Builder) {
						if all {
							b.VZeroAll()
						} else {
							b.VZeroUpper()
						}
						b.Return(b.ConstNative(1))
					})
					if err == nil {
						t.Fatal("accepted clear", arch, bound, tier, all)
					}
				}
			}
		}
	}
}

func TestPackedPortable(t *testing.T) {
	for _, arch := range []string{"amd64", "arm64", "386", "loong64", "riscv64", "ppc64le"} {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			for _, bound := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/tier%d/bound%v", arch, tier, bound), func(t *testing.T) {
					spec := compile.TargetSpec{Architecture: arch, Tier: tier}
					if arch == "amd64" {
						spec.Vectors = compile.VectorsOff()
					}
					u, err := packedUnit(spec, bound, func(b *n.Builder) {
						src, dst := b.ParamNative(), b.ParamNative()
						v := b.VLoad(ir.Vec(8, 32), src)
						b.VStore(dst, b.Intrinsic(intrinsic.RCPPS, v))
						b.VStore(b.Add(dst, b.ConstNative(32)), b.Intrinsic(intrinsic.RSQRTPS, v))
						b.Return(b.ConstNative(0))
					})
					if err != nil {
						t.Fatal(err)
					}
					count := 0
					for _, r := range u.Report().VectorOperations() {
						if r.Operation == uint8(ir.OpIntrinsic) {
							count++
							if r.Lowering != abi.Scalarized {
								t.Fatal(r)
							}
						}
					}
					if count != 2 {
						t.Fatal(u.Report().VectorOperations())
					}
					tmpl, err := u.Template()
					if err != nil {
						t.Fatal(err)
					}
					if arch != runtime.GOARCH {
						return
					}
					requireForeign(t)
					code, err := tmpl.Bind(nil)
					if err != nil {
						t.Fatal(err)
					}
					defer code.Close()
					in := new([8]uint32)
					out := new([16]uint32)
					var pin runtime.Pinner
					pin.Pin(in)
					pin.Pin(out)
					defer pin.Unpin()
					seed := uint32(761)
					for sample := range 130 {
						switch sample {
						case 0:
							*in = [8]uint32{0, 0x80000000, 1, 0x807fffff, 0x7f800000, 0xff800000, 0xff800123, 0x7fc00456}
						case 1:
							*in = [8]uint32{0x800000, 0x7e800000, 0x7e800001, 0xff7fffff, 0xbf800000, 0x40000000, 0x3f800000, 0x7e7fffff}
						default:
							for j := range in {
								seed = seed*1664525 + 1013904223
								in[j] = seed
							}
						}
						if _, err = code.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(out))); err != nil {
							t.Fatal(err)
						}
						for k, bits := range in {
							sign, mag := bits&0x80000000, bits&0x7fffffff
							for j := range 2 {
								got := out[8*j+k]
								var want uint32
								switch {
								case mag > 0x7f800000:
									want = bits | 0x400000
								case mag < 0x800000:
									want = sign | 0x7f800000
								case j == 1 && sign != 0:
									want = 0xffc00000
								case j == 0 && mag == 0x7e800000:
									want = sign | 0x800000
								case mag == 0x7f800000 || j == 0 && mag > 0x7e800000:
									want = sign
								default:
									x := float64(math.Float32frombits(bits))
									if j == 1 {
										x = math.Sqrt(x)
									}
									if math.Abs(float64(math.Float32frombits(got))*x-1) <= 1.5/4096 {
										continue
									}
									t.Fatalf("estimate %d(%08x) = %08x exceeds error bound", j, bits, got)
								}
								if got != want {
									t.Fatalf("estimate %d(%08x) = %08x want %08x", j, bits, got, want)
								}
							}
						}
					}
				})
			}
		}
	}
}

// No FP values are allocated here. Only the architectural effect can
// account for the XMM clobbers, and duplicate clears must both survive.
func TestAVXClearReport(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		spec := compile.TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Extensions: []string{"avx"}}, Tier: tier}
		for _, all := range []bool{false, true} {
			u, err := packedUnit(spec, false, func(b *n.Builder) {
				for range 2 {
					if all {
						b.VZeroAll()
					} else {
						b.VZeroUpper()
					}
				}
				b.Return(b.ConstNative(0))
			})
			if err != nil {
				t.Fatal(err)
			}
			name, want := "vzeroupper", 0
			if all {
				name, want = "vzeroall", 16
			}
			s, err := u.Listing()
			if err != nil || strings.Count(strings.ToLower(s), name) != 2 {
				t.Fatal(err, s)
			}
			if got := u.Report().ClobberedFPRegisters(); len(got) != want || u.Report().FPStatusModified() {
				t.Fatal(name, got)
			}
		}
	}
}

func TestAVXClearLoop(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, bound := range []bool{false, true} {
			spec := compile.TargetSpec{Architecture: "amd64", CPU: abi.CPUProfile{Extensions: []string{"avx"}}, Tier: tier}
			u, err := packedUnit(spec, bound, func(b *n.Builder) {
				count := b.Param()
				k, acc := b.Var(count), b.Var(b.Float64(0.5))
				loop, done := b.NewLabel(), b.NewLabel()
				b.Bind(loop)
				b.Branch(b.IsZero(b.Get(k)), done)
				x := b.FAdd(b.Get(acc), b.Float64(1.5))
				b.VZeroAll()
				b.Set(acc, b.FAdd(x, b.Get(acc)))
				b.Set(k, b.Sub(b.Get(k), b.Const(1)))
				b.Jump(loop)
				b.Bind(done)
				b.Return(b.Get(acc))
			})
			if err != nil {
				t.Fatal(tier, bound, err)
			}
			if runtime.GOARCH != "amd64" {
				continue
			}
			cpu, err := cpuprofile.Host().Resolved("amd64")
			if err != nil || !cpu.Has("avx") {
				t.Skip("requires AVX")
			}
			tmpl, err := u.Template()
			if err != nil {
				t.Fatal(err)
			}
			requireForeign(t)
			code, err := tmpl.Bind(nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			for j, want := range []float64{0.5, 2.5, 6.5, 14.5, 30.5} {
				got, err := code.Call(uintptr(j))
				if err != nil || uint64(got) != math.Float64bits(want) {
					s, _ := u.Listing()
					t.Fatalf("%v/%v n=%d got %x want %g %v\n%s", tier, bound, j, got, want, err, s)
				}
			}
		}
	}
}

func TestPackedSSE2Baseline(t *testing.T) {
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		spec := compile.TargetSpec{Architecture: "amd64", Tier: tier, CPU: abi.CPUProfile{Level: "x86-64-v1"}}
		u, err := packedUnit(spec, false, func(b *n.Builder) {
			src, dst := b.ParamNative(), b.ParamNative()
			x := b.VLoad(ir.Vec(8, 32), src)
			b.VStore(dst, b.Intrinsic(intrinsic.RCPPS, b.Intrinsic(intrinsic.RSQRTPS, x)))
			b.Return(b.ConstNative(0))
		})
		if err != nil {
			t.Fatal(err)
		}
		text, err := u.Listing()
		if err != nil {
			t.Fatal(err)
		}
		text = strings.ToLower(text)
		if !compile.AllocationCheckEnabled && (tier == compile.TierBaseline || os.Getenv("NYANJIT_INTERNAL_OPTIMIZED") != "ssa") {
			if strings.Count(text, "rcpps") != 2 || strings.Count(text, "rsqrtps") != 2 {
				t.Fatal(text)
			}
		}
	}
}
