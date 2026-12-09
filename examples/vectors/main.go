// Command vectors runs AXPY over int16 slices (y[i] += a*x[i]) with nyanjit's
// portable SIMD vectors, compiled with native vectors and without.
//
// A vector is an ir.Type such as ir.Vec(8, 16): eight 16-bit lanes in 128
// bits. Lane-wise operations reuse the scalar names (Add, Mul, Xor, FAdd,
// ...), VLoad and VStore move a vector to and from memory, and Splat repeats
// a scalar in every lane. The program names no registers or instruction
// sets: compile.TargetSpec.Vectors chooses the lowering. The default,
// compile.VectorsAuto(), uses SSE2 on amd64, NEON on arm64, LSX on loong64
// (when the CPU has it) and VSX on ppc64le; with compile.VectorsOff(), on
// riscv64, and on 386 for a loop like this one, every lane becomes scalar
// code. (386 keeps vectors native in straight-line programs only, which is
// why examples/sha256, the bigger SIMD example, unrolls its rounds.) Both
// policies must compute the same results, and this program checks that
// they do.
//
// The kernel takes its slices through Data views (SliceParam): x.Index(i)
// bounds-checks element i and Addr gives its address, which VLoad reads
// eight lanes from. The loop condition i+8 <= len(x), with len(y) >= len(x)
// checked first, keeps the other seven lanes in bounds, and a scalar loop
// handles the last len(x)%8 elements.
//
// What to look at: Report.VectorOperations lists each vector operation with
// its lowering class (Native, Expanded, Split or Scalarized), and the
// listing shows the vector instructions themselves. With VectorsOff every
// operation is Scalarized. Not every operation is native everywhere: SSE2,
// for example, multiplies 16-bit lanes (PMULLW) but not 32-bit ones, which
// the same program with ir.Vec(4, 32) would compute lane by lane.
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/op"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// axpy builds func(x, y []int16, a int16) uintptr: y[i] += a*x[i] for every
// i below len(x), wrapping like Go's int16. It returns 0, or 1 without a
// change when y is shorter than x.
func axpy() (*ir.SealedProgram, error) {
	b := nyanjit.NewBuilder()
	x, y := nyanjit.SliceParam[int16](b), nyanjit.SliceParam[int16](b)
	a := b.ParamBits(16)
	i16x8 := ir.Vec(8, 16)
	av := b.Splat(i16x8, a) // a in all eight lanes
	n := x.Len()
	i := b.Var(b.ConstNative(0))
	eight, tail, done, short := b.NewLabel(), b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Branch(b.Compare(y.Len(), ir.BranchBelow, n), short)

	// Eight lanes per iteration while i+8 <= n.
	b.Bind(eight)
	b.Branch(b.Compare(b.Add(b.Get(i), b.ConstNative(8)), ir.BranchAbove, n), tail)
	// An indexed view lasts until the next Index, so load x[i:i+8] first.
	ax := b.Mul(av, b.VLoad(i16x8, x.Index(b.Get(i), done).Addr()))
	yi := y.Index(b.Get(i), done).Addr()
	b.VStore(yi, b.Add(ax, b.VLoad(i16x8, yi)))
	b.Set(i, b.Add(b.Get(i), b.ConstNative(8)))
	b.Jump(eight)

	// The remaining elements, one at a time.
	b.Bind(tail)
	b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, n), done)
	ax = b.Mul(a, x.Index(b.Get(i), done).Load())
	ye := y.Index(b.Get(i), done)
	ye.Store(b.Add(ax, ye.Load()))
	b.Set(i, b.Add(b.Get(i), b.ConstNative(1)))
	b.Jump(tail)

	b.Bind(done)
	b.Return(b.ConstNative(0))
	b.Bind(short)
	b.Return(b.ConstNative(1)) // y is shorter than x
	return b.Finish()
}

// compileAXPY lowers program for the host with vectors, binds it, and
// returns the code with its vector operations and listing.
func compileAXPY(program *ir.SealedProgram, vectors compile.VectorPolicy) (*execution.Code, []abi.VectorOperation, string, error) {
	target, err := compile.NewTarget(compile.TargetSpec{Vectors: vectors})
	if err != nil {
		return nil, nil, "", err
	}
	unit, err := compile.Lower(target, program, compile.Func{ABI: abi.C})
	if err != nil {
		return nil, nil, "", err
	}
	listing, err := unit.Listing()
	if err != nil {
		return nil, nil, "", err
	}
	template, err := unit.Template()
	if err != nil {
		return nil, nil, "", err
	}
	code, err := template.Bind(nil)
	if err != nil {
		return nil, nil, "", err
	}
	return code, unit.Report().VectorOperations(), listing, nil
}

// run computes AXPY with both policies, checks them against Go, and prints
// what each lowered to.
func run(w io.Writer) error {
	program, err := axpy()
	if err != nil {
		return err
	}
	const a = 3
	x := make([]int16, 19) // two vector iterations and a tail of three
	want := make([]int16, len(x))
	for k := range x {
		x[k] = int16(k*k) - 7
		want[k] = a*x[k] + int16(100*k)
	}
	for _, policy := range []struct {
		name    string
		vectors compile.VectorPolicy
	}{{"VectorsAuto", compile.VectorsAuto()}, {"VectorsOff", compile.VectorsOff()}} {
		code, operations, listing, err := compileAXPY(program, policy.vectors)
		if err != nil {
			return fmt.Errorf("%s: %w", policy.name, err)
		}
		y := make([]int16, len(x))
		for k := range y {
			y[k] = int16(100 * k)
		}
		status, err := code.Call(execution.Words(x, y, int16(a))...)
		code.Close()
		if err != nil {
			return err
		}
		if status != 0 || !slices.Equal(y, want) {
			return fmt.Errorf("%s: status %d, y = %v, want %v", policy.name, status, y, want)
		}
		fmt.Fprintf(w, "%s: y = %v\n", policy.name, y)
		native := false
		for _, v := range operations {
			fmt.Fprintf(w, "  %-8s %d x %d-bit lanes: %s\n", op.Opcode(v.Operation), v.Type.Lanes, v.Type.LaneBits, v.Lowering)
			native = native || v.Lowering != abi.Scalarized
		}
		if native {
			fmt.Fprintf(w, "  vector instructions:\n    %s\n", strings.Join(vectorInstructions(listing), "\n    "))
		}
	}
	return nil
}

// vectorRegister matches a 128-bit register operand: XMM on amd64, Q or V
// with an arrangement on arm64, VR on loong64 LSX, and VS or V on ppc64le.
var vectorRegister = regexp.MustCompile(`\b(xmm\d+|Q\d+|V\d+\.\d*[BHSD]|vr\d+|vs\d+|v\d+)\b`)

// vectorInstructions returns the listing lines that name a vector register.
func vectorInstructions(listing string) []string {
	var out []string
	for _, line := range strings.Split(listing, "\n") {
		if vectorRegister.MatchString(line) {
			out = append(out, strings.TrimSpace(line))
		}
	}
	return out
}

func main() {
	if err := run(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
