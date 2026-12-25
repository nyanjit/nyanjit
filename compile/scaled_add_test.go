package compile_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// scaledAddForms are the inner operations of a 64-bit add: "shiftK" is
// (x<<K) + z and "shift/swap" z + (x<<2), which amd64 folds into one LEA for
// K of 1, 2 or 3. The forms that keep the inner operation: "shift4",
// (x<<4) + z, which no LEA scales; "shift/or", (x<<2) | z, which is ORR with
// LSL #2 on arm64 and no LEA on amd64; and the multiplies "mul" x*y + z,
// "swap" z + x*y, "square" x*x + z, "same" x*y + x, "wide" x*1000003 + z,
// "five" x*5 + z (ADD with LSL #2 on arm64) and "between/x" and
// "between/y", x*y + (x+1) and x*y + (y+1).
var scaledAddForms = []string{"mul", "swap", "square", "same", "wide", "shift1", "shift2", "shift3", "shift/swap", "five", "shift4", "shift/or", "between/x", "between/y"}

// scaledAddKinds are the other readers of the inner value that keep it: one
// in the block ("other", which xors it into the result), the branch, a
// call argument, a later block, an edge argument and the result (with
// the sum stored). "constant" makes the addend a constant.
var scaledAddKinds = []string{"other", "branch", "call", "later", "edge", "result", "constant"}

// scaledAddInner is form's inner operation of x and y.
func scaledAddInner(form string, x, y uint64) uint64 {
	switch form {
	case "square":
		return x * x
	case "wide":
		return x * 1000003
	case "five":
		return x * 5
	case "shift1":
		return x << 1
	case "shift2", "shift/swap", "shift/or":
		return x << 2
	case "shift3":
		return x << 3
	case "shift4":
		return x << 4
	}
	return x * y
}

// scaledAddModel is the result of scaledAddBuilt(form, kind) for x, y and z,
// and the value it stores for kind "result".
func scaledAddModel(form, kind string, x, y, z uint64) (result, stored uint64) {
	v := scaledAddInner(form, x, y)
	addend := z
	switch {
	case kind == "constant":
		addend = 12345
	case form == "same":
		addend = x
	case form == "between/x":
		addend = x + 1
	case form == "between/y":
		addend = y + 1
	}
	sum := v + addend
	if form == "shift/or" {
		sum = v | addend
	}
	switch kind {
	case "other":
		return sum ^ v, 0
	case "branch":
		if v != 0 {
			return sum + 1, 0
		}
		return sum, 0
	case "later", "edge":
		return sum + v, 0
	case "result":
		return v, sum
	}
	return sum, 0
}

// scaledAddBuilt builds form's sum of three 64-bit parameters, with kind's
// other reader of the inner value (none for kind ""). Kind "result" takes
// the address to store the sum at as a fourth parameter. Kind "edge", in IR
// with a label parameter, takes form "mul" or "shift2" only.
func scaledAddBuilt(t testing.TB, form, kind string) *ir.SealedProgram {
	t.Helper()
	if kind == "edge" {
		pb := ir.NewProgramBuilder()
		entry := pb.Entry()
		x, y, z := pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64}), pb.Param(entry, abi.Word{Bits: 64})
		var v int
		switch form {
		case "mul":
			v = pb.Append(entry, ir.Instruction{Op: ir.OpMul, Bits: 64, A: x, B: y})
		case "shift2":
			v = pb.Append(entry, ir.Instruction{Op: ir.OpShiftLeft, Bits: 64, A: x, Imm: 2})
		default:
			t.Fatalf("edge: form %q", form)
		}
		sum := pb.Append(entry, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: v, B: z})
		label := pb.NewBlock(ir.Scalar(64))
		pb.Jump(entry, label, v)
		pb.Return(label, pb.Append(label, ir.Instruction{Op: ir.OpAdd, Bits: 64, A: sum, B: pb.BlockParam(label, 0)}))
		p, err := pb.Seal()
		if err != nil {
			t.Fatalf("%s %s: %v", form, kind, err)
		}
		return p
	}
	b := n.NewBuilder()
	x, y, z := b.ParamBits(64), b.ParamBits(64), b.ParamBits(64)
	var address n.Value
	if kind == "result" {
		address = b.ParamBits(64)
	}
	var v n.Value
	switch form {
	case "square":
		v = b.Mul(x, x)
	case "wide":
		v = b.Mul(x, b.ConstBits(64, 1000003))
	case "five":
		v = b.Mul(x, b.ConstBits(64, 5))
	case "shift1", "shift2", "shift3", "shift4", "shift/swap", "shift/or":
		k := uint8(2)
		if form != "shift/swap" && form != "shift/or" {
			k = form[5] - '0'
		}
		v = b.ShiftLeft(x, k)
	default:
		v = b.Mul(x, y)
	}
	addend := z
	switch {
	case kind == "constant":
		addend = b.ConstBits(64, 12345)
	case form == "same":
		addend = x
	case form == "between/x":
		addend = b.Add(x, b.ConstBits(64, 1))
	case form == "between/y":
		addend = b.Add(y, b.ConstBits(64, 1))
	}
	var sum n.Value
	switch form {
	case "swap", "shift/swap":
		sum = b.Add(addend, v)
	case "shift/or":
		sum = b.Or(v, addend)
	default:
		sum = b.Add(v, addend)
	}
	switch kind {
	case "", "constant":
		b.Return(sum)
	case "other":
		b.Return(b.Xor(sum, v))
	case "branch":
		other := b.NewLabel()
		b.Branch(b.Compare(v, ir.BranchNotEqual, b.ConstBits(64, 0)), other)
		b.Return(sum)
		b.Bind(other)
		b.Return(b.Add(sum, b.ConstBits(64, 1)))
	case "call":
		b.Return(b.Add(sum, b.CallC(b.ConstNative(0x1000), v)))
	case "later":
		next := b.NewLabel()
		b.Jump(next)
		b.Bind(next)
		b.Return(b.Add(sum, v))
	case "result":
		b.Store64(address, sum)
		b.Return(v)
	default:
		t.Fatalf("kind %q", kind)
	}
	p, err := b.Finish()
	if err != nil {
		t.Fatalf("%s %s: %v", form, kind, err)
	}
	return p
}

var (
	scaled      = regexp.MustCompile(`lea R\w+, \[R\w+ \+ R\w+\*[248]\]`)
	scaledAddFn = compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1024}}
)

// On amd64 a 64-bit add of a shift by 1, 2 or 3 is one LEA, at both tiers,
// and a multiply keeps its IMUL. arm64 keeps its shifted ADD and ORR and
// its MUL and ADD.
func TestScaledAddListing(t *testing.T) {
	skipForcedSSA(t)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		for _, form := range scaledAddForms {
			shift := strings.HasPrefix(form, "shift")
			t.Run(fmt.Sprintf("%v/%s", tier, form), func(t *testing.T) {
				p := scaledAddBuilt(t, form, "")
				l, err := lowerListing(p, compile.TargetSpec{Architecture: "arm64", Tier: tier}, compile.Func{})
				if err != nil {
					t.Fatal(err)
				}
				switch {
				case form == "shift/or":
					if !regexp.MustCompile(`orr X\d+, X\d+, X\d+, lsl #2`).MatchString(l) {
						t.Errorf("arm64: want ORR with a shifted register in\n%s", l)
					}
				case shift || form == "five":
					if !regexp.MustCompile(`add X\d+, X\d+, X\d+, lsl #\d`).MatchString(l) {
						t.Errorf("arm64: want ADD with a shifted register in\n%s", l)
					}
				case strings.HasPrefix(form, "between"):
				case !strings.Contains(l, " mul X") || !strings.Contains(l, " add X"):
					t.Errorf("arm64: want MUL and ADD in\n%s", l)
				}
				if l, err = lowerListing(p, compile.TargetSpec{Architecture: "amd64", Tier: tier}, compile.Func{}); err != nil {
					t.Fatal(err)
				}
				switch {
				case form == "shift4" || form == "shift/or":
					if scaled.MatchString(l) || !strings.Contains(l, "shl") {
						t.Errorf("amd64: want SHL and no scaled LEA in\n%s", l)
					}
				case shift:
					if !scaled.MatchString(l) || strings.Contains(l, "shl") || strings.Contains(l, " add ") {
						t.Errorf("amd64: want only the scaled LEA in\n%s", l)
					}
				case !strings.Contains(l, "imul") || scaled.MatchString(l):
					t.Errorf("amd64: want IMUL in\n%s", l)
				}
			})
		}
	}
}

// On amd64 another reader of the shift keeps it, as do a constant addend,
// hardening and 32 bits.
func TestScaledAddKept(t *testing.T) {
	skipForcedSSA(t)
	for _, form := range []string{"shift2"} {
		for _, kind := range append(scaledAddKinds, "harden") {
			t.Run(form+"/"+kind, func(t *testing.T) {
				f := compile.Func{Harden: kind == "harden"}
				if kind == "call" {
					f = scaledAddFn
				}
				k := kind
				if kind == "harden" {
					k = ""
				}
				l, err := lowerListing(scaledAddBuilt(t, form, k), compile.TargetSpec{Architecture: "amd64", Tier: compile.TierOptimized}, f)
				if err != nil {
					t.Fatal(err)
				}
				if scaled.MatchString(l) {
					t.Errorf("unexpected fold in\n%s", l)
				}
			})
		}
	}
	// 32 bits: no 32-bit LEA form.
	b := n.NewBuilder()
	x, y, z := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	b.Return(b.Add(b.Add(b.Mul(x, y), z), b.Add(b.ShiftLeft(x, 2), z)))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	l, err := lowerListing(p, compile.TargetSpec{Architecture: "amd64", Tier: compile.TierOptimized}, compile.Func{})
	if err != nil {
		t.Fatal(err)
	}
	if scaled.MatchString(l) {
		t.Errorf("32 bits: unexpected fold in\n%s", l)
	}
}
