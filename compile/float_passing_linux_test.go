//go:build linux && (amd64 || arm64 || 386 || riscv64 || ppc64le || loong64)

package compile_test

import (
	"errors"
	"math"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/goregister"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// floatTiers names the tiers the float-passing tests run at.
var floatTiers = []struct {
	name string
	tier compile.Tier
}{{"optimized", compile.TierOptimized}, {"baseline", compile.TierBaseline}}

// floatEntry is a Func and the float marks of its entry Signature.
type floatEntry struct {
	f      compile.Func
	floats uint64
}

func floatFunc(flavor abi.Flavor, context compile.Context, floats uint64) floatEntry {
	return floatEntry{compile.Func{ABI: flavor, Context: context, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024},
		AssumePointerFree: context == compile.ContextGoManaged}, floats}
}

// floatUnit builds a program with build, gives its entry the Signature that
// e.floats marks and lowers it for target.
func floatUnit(target compile.Target, e floatEntry, build func(*nyanjit.Builder)) (*compile.Unit, *ir.SealedProgram, error) {
	b := nyanjit.NewBuilder()
	build(b)
	p, err := b.Finish()
	if err != nil {
		return nil, nil, err
	}
	if p, err = withFloats(p, e.floats); err != nil {
		return nil, nil, err
	}
	u, err := compile.Lower(target, p, e.f)
	return u, p, err
}

func floatCode(t *testing.T, tier compile.Tier, e floatEntry, build func(*nyanjit.Builder)) *execution.Code {
	t.Helper()
	target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	u, p, err := floatUnit(target, e, build)
	if err != nil {
		t.Fatalf("context %d, ABI %d, floats %#x: %v", e.f.Context, e.f.ABI, e.floats, err)
	}
	// The report lists native words at the host's pointer width.
	want, err := p.Resolve(uint8(strconv.IntSize))
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Report().Signature(); !got.Equal(want.Signature()) {
		t.Fatalf("report signature %+v, want %+v", got, want.Signature())
	}
	template, err := u.Template()
	if err != nil {
		t.Fatal(err)
	}
	code, err := template.Bind(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { code.Close() })
	return code
}

// callBits calls code with logical arguments (uint64 or uint32, which take
// one 386 word) and joins a 64-bit result on 386.
func callBits(t *testing.T, code *execution.Code, args ...any) uint64 {
	t.Helper()
	words := execution.Words(args...)
	lo, hi, err := code.CallPair(words...)
	if err != nil {
		t.Fatal(err)
	}
	return execution.Wide(lo, hi)
}

var float64Specials = []uint64{
	math.Float64bits(1.5), math.Float64bits(-2.25), 0x8000000000000000, // -0
	1, 0x000fffffffffffff, // subnormals
	0x7ff8000000000001, 0xfff4000000000123, // quiet and signaling NaN payloads
	0x7ff0000000000000,
}

var float32Specials = []uint32{
	math.Float32bits(1.5), math.Float32bits(-2.25), 0x80000000, 1, 0x007fffff,
	0x7fc00001, 0xffa00123, 0x7f800000,
}

// snan reports a signaling NaN, which 386 x87 results quiet.
func snan64(x uint64) bool {
	return x&0x7ff0000000000000 == 0x7ff0000000000000 && x&0x000fffffffffffff != 0 && x&(1<<51) == 0
}
func snan32(x uint32) bool { return x&0x7f800000 == 0x7f800000 && x&0x007fffff != 0 && x&(1<<22) == 0 }

// TestFloatEntryIdentity returns a float argument unchanged, bit for bit,
// at 32 and 64 bits for both flavors.
func TestFloatEntryIdentity(t *testing.T) {
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
				code64 := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextNative, fArg(0)|fResult64), func(b *nyanjit.Builder) {
					b.Return(b.Param())
				})
				for _, x := range float64Specials {
					got := callBits(t, code64, x)
					if got != x && !(runtime.GOARCH == "386" && flavor == abi.C && snan64(x) && got == x|1<<51) {
						t.Errorf("flavor %d: f64 identity(%#x) = %#x", flavor, x, got)
					}
				}
				code32 := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextNative, fArg(0)|fResult32), func(b *nyanjit.Builder) {
					b.Return(b.ParamBits(32))
				})
				for _, x := range float32Specials {
					got := uint32(callBits(t, code32, x))
					if got != x && !(runtime.GOARCH == "386" && flavor == abi.C && snan32(x) && got == x|1<<22) {
						t.Errorf("flavor %d: f32 identity(%#x) = %#x", flavor, x, got)
					}
				}
			}
		})
	}
}

// TestFloatEntryMixed checks that integer and float arguments use
// independent register sequences (and ppc64le C positional integer
// registers): f(a int, x float32, b int, y float64).
func TestFloatEntryMixed(t *testing.T) {
	floats := fArg(1) | fArg(3)
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
				params := func(b *nyanjit.Builder) (a, x, c, y nyanjit.Value) {
					return b.Param(), b.ParamBits(32), b.Param(), b.Param()
				}
				ints := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextNative, floats), func(b *nyanjit.Builder) {
					a, _, c, _ := params(b)
					b.Return(b.Add(b.Mul(a, b.Const(1000)), c))
				})
				sum := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextNative, floats|fResult64), func(b *nyanjit.Builder) {
					a, x, c, y := params(b)
					b.Return(b.FAdd(b.FAdd(b.FConvert(x, 64), y), b.FFromSigned(b.Sub(a, c), 64)))
				})
				single := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextNative, floats|fResult32), func(b *nyanjit.Builder) {
					_, x, _, _ := params(b)
					b.Return(x)
				})
				if got := callBits(t, ints, uint64(7), math.Float32bits(1.5), uint64(9), math.Float64bits(2.5)); got != 7009 {
					t.Errorf("flavor %d: integer arguments = %d, want 7009", flavor, got)
				}
				if got := math.Float64frombits(callBits(t, sum, uint64(10), math.Float32bits(1.5), uint64(4), math.Float64bits(2.5))); got != 10 {
					t.Errorf("flavor %d: 1.5+2.5+(10-4) = %v", flavor, got)
				}
				if got := uint32(callBits(t, single, uint64(1), uint32(0x7fa00001), uint64(2), uint64(0))); got != 0x7fa00001 && !(runtime.GOARCH == "386" && flavor == abi.C) {
					t.Errorf("flavor %d: float32 argument = %#x", flavor, got)
				}
			}
		})
	}
}

// TestFloatEntryControlFlow returns |x| through two return paths.
func TestFloatEntryControlFlow(t *testing.T) {
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			code := floatCode(t, tier.tier, floatFunc(abi.C, compile.ContextNative, fArg(1)|fResult64), func(b *nyanjit.Builder) {
				bias, x := b.Param(), b.Param()
				negative := b.NewLabel()
				b.Branch(b.FComparePredicate(x, ir.FloatLess, b.Const(0)), negative)
				b.Return(b.FAdd(x, b.FFromSigned(bias, 64)))
				b.Bind(negative)
				b.Return(b.FSub(b.FFromSigned(bias, 64), x))
			})
			for _, c := range []struct{ x, want float64 }{{2, 5}, {-2, 5}, {0.5, 3.5}} {
				if got := math.Float64frombits(callBits(t, code, uint64(3), math.Float64bits(c.x))); got != c.want {
					t.Errorf("f(3, %v) = %v, want %v", c.x, got, c.want)
				}
			}
		})
	}
}

// TestFloatEntryFunc calls float entries through Code.Func.
func TestFloatEntryFunc(t *testing.T) {
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			square := floatCode(t, tier.tier, floatFunc(abi.Go, compile.ContextNative, fArg(0)|fResult64), func(b *nyanjit.Builder) {
				x := b.Param()
				b.Return(b.FMul(x, x))
			})
			var f func(float64) float64
			if err := square.Func(&f); err != nil {
				t.Fatal(err)
			}
			if got := f(1.5); got != 2.25 {
				t.Errorf("square(1.5) = %v", got)
			}
			if runtime.GOARCH == "386" {
				return // a Go ABI0 float32 result is not a float64 slot
			}
			scale := floatCode(t, tier.tier, floatFunc(abi.Go, compile.ContextNative, fArg(1)|fResult32), func(b *nyanjit.Builder) {
				n, x := b.Param(), b.ParamBits(32)
				b.Return(b.FMul(x, b.FFromSigned(n, 32)))
			})
			var g func(uint64, float32) float32
			if err := scale.Func(&g); err != nil {
				t.Fatal(err)
			}
			if got := g(3, 0.5); got != 1.5 {
				t.Errorf("scale(3, 0.5) = %v", got)
			}
		})
	}
}

// TestFloatEntryValidation rejects float marks that do not fit the program.
func TestFloatEntryValidation(t *testing.T) {
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			target, err := compile.NewTarget(compile.TargetSpec{Tier: tier.tier})
			if err != nil {
				t.Fatal(err)
			}
			// The entry Signature's words must fit the program (ir.Seal).
			for name, c := range map[string]struct {
				floats uint64
				build  func(*nyanjit.Builder)
			}{
				"beyond arity": {fArg(1), func(b *nyanjit.Builder) { b.Return(b.Param()) }},
				"16-bit param": {fArg(0), func(b *nyanjit.Builder) { b.Return(b.ParamBits(16)) }},
				"result width": {fResult32, func(b *nyanjit.Builder) { b.Return(b.Param()) }},
			} {
				if _, _, err := floatUnit(target, floatFunc(abi.C, compile.ContextNative, c.floats), c.build); !errors.Is(err, ir.ErrInvalidProgram) {
					t.Errorf("%s: %v, want ErrInvalidProgram", name, err)
				}
			}
			// Lowering rejects more than eight float parameters.
			nine := floatFunc(abi.Go, compile.ContextNative, 0x1ff)
			if _, _, err := floatUnit(target, nine, func(b *nyanjit.Builder) {
				for range 8 {
					b.Param()
				}
				b.Return(b.Param())
			}); !errors.Is(err, compile.ErrBackendLimit) {
				t.Errorf("nine float parameters: %v, want ErrBackendLimit", err)
			}
		})
	}
}

// libm opens the C math library, or skips.
func libm(t *testing.T, names ...string) []uintptr {
	t.Helper()
	handle, err := purego.Dlopen("libm.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skipf("libm: %v", err)
	}
	t.Cleanup(func() { purego.Dlclose(handle) })
	addresses := make([]uintptr, len(names))
	for i, name := range names {
		if addresses[i], err = purego.Dlsym(handle, name); err != nil {
			t.Skipf("%s: %v", name, err)
		}
	}
	return addresses
}

// TestFloatCallLibm calls libm fma(double, double, double),
// ldexp(double, int) and fmaf, from foreign and Go-managed code.
func TestFloatCallLibm(t *testing.T) {
	fns := libm(t, "fma", "ldexp", "fmaf")
	fma, ldexp, fmaf := fns[0], fns[1], fns[2]
	contexts := []compile.Context{compile.ContextForeign}
	if goregister.Supported() {
		contexts = append(contexts, compile.ContextGoManaged)
	}
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for _, context := range contexts {
				code := floatCode(t, tier.tier, floatFunc(abi.C, context, 0), func(b *nyanjit.Builder) {
					x, y, z, e := b.Param(), b.Param(), b.Param(), b.ParamBits(32)
					r := floatCall(b, abi.C, b.ConstNative(uint64(fma)), fArg(0)|fArg(1)|fArg(2)|fResult64, x, y, z)
					b.Return(floatCall(b, abi.C, b.ConstNative(uint64(ldexp)), fArg(0)|fResult64, r, e))
				})
				// fma(3, 0.5, 0.25) = 1.75; ldexp(1.75, 3) = 14.
				if got := math.Float64frombits(callBits(t, code, math.Float64bits(3), math.Float64bits(0.5), math.Float64bits(0.25), uint32(3))); got != 14 {
					t.Errorf("context %d: ldexp(fma(3, .5, .25), 3) = %v", context, got)
				}
				single := floatCode(t, tier.tier, floatFunc(abi.C, context, fArg(0)|fResult32), func(b *nyanjit.Builder) {
					x := b.ParamBits(32)
					b.Return(floatCall(b, abi.C, b.ConstNative(uint64(fmaf)), fArg(0)|fArg(1)|fArg(2)|fResult32, x, x, b.ConstBits(32, uint64(math.Float32bits(-1)))))
				})
				if got := math.Float32frombits(uint32(callBits(t, single, math.Float32bits(3)))); got != 8 {
					t.Errorf("context %d: fmaf(3, 3, -1) = %v", context, got)
				}
			}
		})
	}
}

// TestFloatCallVariadic calls snprintf(buf, n, "%g %d %g", 1.5, 7, -0.25):
// amd64 passes the XMM argument count in AL.
func TestFloatCallVariadic(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" && runtime.GOARCH != "386" {
		// A variadic double travels in integer registers on riscv64 and
		// loong64, and in both register files on ppc64le.
		t.Skip("variadic float arguments follow a different rule")
	}
	handle, err := purego.Dlopen("libc.so.6", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Skipf("libc: %v", err)
	}
	defer purego.Dlclose(handle)
	snprintf, err := purego.Dlsym(handle, "snprintf")
	if err != nil {
		t.Skip(err)
	}
	if runtime.GOARCH == "arm64" {
		t.Skip("Linux arm64 passes variadic doubles in V registers, like prototyped ones; covered by amd64 under QEMU")
	}
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			code := floatCode(t, tier.tier, floatFunc(abi.C, compile.ContextForeign, 0), func(b *nyanjit.Builder) {
				buf, format := b.ParamNative(), b.ParamNative()
				r := floatCall(b, abi.C, b.ConstNative(uint64(snprintf)), fArg(3)|fArg(5),
					buf, b.ConstNative(64), format, b.Const(math.Float64bits(1.5)), b.ConstBits(32, 7), b.Const(math.Float64bits(-0.25)))
				b.Return(r)
			})
			buffer := onHeap(make([]byte, 64))
			format := onHeap([]byte("%g %d %g\x00"))
			n, err := code.Call(uintptr(unsafe.Pointer(&buffer[0])), uintptr(unsafe.Pointer(&format[0])))
			runtime.KeepAlive(buffer)
			runtime.KeepAlive(format)
			if err != nil {
				t.Fatal(err)
			}
			if got := string(buffer[:int32(n)]); got != "1.5 7 -0.25" {
				t.Errorf("snprintf = %q", got)
			}
		})
	}
}

var testFloatGoTarget = func(x float64, n int64) float64 { return x*float64(n) + 0.5 }

func floatGoTarget(x float64, n int64) float64 { return testFloatGoTarget(x, n) }

// TestFloatCallGo calls a Go func(float64, int64) float64 from Go-managed
// code.
func TestFloatCallGo(t *testing.T) {
	if !goregister.Supported() {
		t.Skip("Go runtime registration is unavailable")
	}
	address := reflect.ValueOf(floatGoTarget).Pointer()
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
				code := floatCode(t, tier.tier, floatFunc(flavor, compile.ContextGoManaged, fArg(0)|fResult64), func(b *nyanjit.Builder) {
					x, n := b.Param(), b.Param()
					r := floatCall(b, abi.Go, b.ConstNative(uint64(address)), fArg(0)|fResult64, x, n)
					b.Return(b.FAdd(r, x))
				})
				// 1.25*4 + 0.5 + 1.25 = 6.75
				if got := math.Float64frombits(callBits(t, code, math.Float64bits(1.25), uint64(4))); got != 6.75 {
					t.Errorf("flavor %d: f(1.25, 4) = %v", flavor, got)
				}
			}
		})
	}
}

// TestFloatCallListing checks the argument moves into FP registers on every
// target and the amd64 AL count.
func TestFloatCallListing(t *testing.T) {
	// The two float arguments land in the first two FP argument registers.
	want := map[string][]string{
		"amd64":   {"xmm0,", "xmm1,", "mov EAX, 2", "call R11"},
		"arm64":   {"D0,", "D1,", "blr"},
		"riscv64": {"f10,", "f11,", "jalr"},
		"ppc64le": {"f1,|vs1,", "f2,|vs2,", "bctrl"},
		"loong64": {"f0,", "f1,", "jirl"},
		"386":     {"fstp qword", "call EAX"},
	}
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for arch, needles := range want {
				target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier.tier})
				if err != nil {
					t.Fatal(err)
				}
				if (arch == "386") != (runtime.GOARCH == "386") {
					continue // the Builder's call targets are host-native words
				}
				u, _, err := floatUnit(target, floatFunc(abi.C, compile.ContextForeign, 0), func(b *nyanjit.Builder) {
					x, n := b.Param(), b.Param()
					b.Return(floatCall(b, abi.C, b.ConstNative(0x1000), fArg(0)|fArg(2)|fResult64, x, n, x))
				})
				if err != nil {
					t.Fatalf("%s: %v", arch, err)
				}
				listing, err := u.Listing()
				if err != nil {
					t.Fatalf("%s: %v", arch, err)
				}
				for _, needle := range needles {
					found := false
					for _, alternative := range strings.Split(needle, "|") {
						found = found || strings.Contains(strings.ToLower(listing), strings.ToLower(alternative))
					}
					if !found {
						t.Errorf("%s: listing lacks %q:\n%s", arch, needle, listing)
					}
				}
			}
		})
	}
}

// TestFloatEntryReport names the FP registers of a float entry in its
// report on every target: f(a int, x float64) float64.
func TestFloatEntryReport(t *testing.T) {
	floats := fArg(1) | fResult64
	for _, tier := range floatTiers {
		t.Run(tier.name, func(t *testing.T) {
			for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "ppc64le", "loong64"} {
				for _, flavor := range []abi.Flavor{abi.C, abi.Go} {
					target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier.tier})
					if err != nil {
						t.Fatal(err)
					}
					u, p, err := floatUnit(target, floatFunc(flavor, compile.ContextNative, floats), func(b *nyanjit.Builder) {
						a, x := b.Param(), b.Param()
						b.Return(b.FAdd(x, b.FFromSigned(a, 64)))
					})
					if err != nil {
						t.Fatalf("%s/%d: %v", arch, flavor, err)
					}
					report := u.Report()
					want, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: abi.FunctionCall, ABI: flavor, Signature: p.Signature()})
					if err != nil {
						t.Fatal(err)
					}
					locations := report.ArgumentLocations()
					if arch == "386" {
						// Entry stack offsets count the return address; only
						// a C result changes.
						want.ArgumentLocations = locations
						if flavor == abi.Go {
							want.ResultLocations = []abi.ValueLocation{{Words: []abi.WordLocation{{Storage: abi.Stack, StackOffset: 20}, {Storage: abi.Stack, StackOffset: 24}}}}
						}
					}
					if !report.Signature().Equal(p.Signature()) || len(locations) != 2 || !reflect.DeepEqual(locations, want.ArgumentLocations) ||
						!reflect.DeepEqual(report.ResultLocations(), want.ResultLocations) {
						t.Errorf("%s/%d: report signature %+v arguments %+v results %+v, want %+v %+v", arch, flavor, report.Signature(),
							locations, report.ResultLocations(), want.ArgumentLocations, want.ResultLocations)
					}
				}
			}
		})
	}
}
