package compile_test

import (
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// displaceVarintProgram is nyancc's get_varint (testdata/perf/varint_parse.c)
// as it lowers it: every local a Var from zero, set before it is read, in a
// leaf without loops. It returns 1 to 4 and stores the value through out.
func displaceVarintProgram() *ir.SealedProgram {
	b := n.NewBuilder()
	p, out := b.Param(), b.Param()
	zero := b.Const(0)
	va, vb, vc := b.Var(zero), b.Var(zero), b.Var(zero)
	b.Set(va, b.CastUnsigned(b.Load8(p), 64))
	l2, l3, l4 := b.NewLabel(), b.NewLabel(), b.NewLabel()
	b.Branch(b.Compare(b.Get(va), ir.BranchAboveEqual, b.Const(0x80)), l2)
	b.Store64(out, b.Get(va))
	b.Return(b.Const(1))
	b.Bind(l2)
	b.Set(vb, b.CastUnsigned(b.Load8(b.Add(p, b.Const(1))), 64))
	b.Set(va, b.Or(b.ShiftLeft(b.Get(va), 7), b.And(b.Get(vb), b.Const(0x7f))))
	b.Branch(b.Compare(b.And(b.Get(vb), b.Const(0x80)), ir.BranchNotEqual, b.Const(0)), l3)
	b.Branch(b.IsZero(b.Get(va)), l3)
	b.Store64(out, b.Get(va))
	b.Return(b.Const(2))
	b.Bind(l3)
	b.Set(vc, b.CastUnsigned(b.Load8(b.Add(p, b.Const(2))), 64))
	b.Set(va, b.Or(b.ShiftLeft(b.Get(va), 7), b.And(b.Get(vc), b.Const(0x7f))))
	b.Branch(b.Compare(b.Get(vc), ir.BranchBelow, b.Const(0x80)), l4)
	b.Branch(b.IsZero(b.CastUnsigned(b.Load8(b.Add(p, b.Const(3))), 64)), l4)
	b.Store64(out, b.Xor(b.Get(va), b.CastUnsigned(b.Load8(b.Add(p, b.Const(3))), 64)))
	b.Return(b.Const(4))
	b.Bind(l4)
	b.Store64(out, b.Get(va))
	b.Return(b.Const(3))
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// displaceLocalProgram is nyancc's address-taken local, x = p[0];
// use(&x); x += p[1]; return x, with a second area accessed at offset 24,
// for pointer width bits.
func displaceLocalProgram(bits uint8) *ir.SealedProgram {
	pr := &ir.Program{StackAreas: []ir.StackArea{{Bytes: 16, Align: 8}, {Bytes: 64, Align: 8}}}
	add := func(ins ir.Instruction) int {
		pr.Instructions = append(pr.Instructions, ins)
		return len(pr.Instructions) - 1
	}
	load, store := ir.OpLoad64, ir.OpStore64
	if bits == 32 {
		load, store = ir.OpLoad32, ir.OpStore32
	}
	p := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	fn := add(ir.Instruction{Op: ir.OpParam, Bits: bits})
	x := add(ir.Instruction{Op: load, Bits: bits, A: p})
	sa := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	add(ir.Instruction{Op: store, Bits: bits, A: sa, B: x})
	sa2 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits, Imm: 1})
	off := add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 24})
	at := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: sa2, B: off})
	add(ir.Instruction{Op: store, Bits: bits, A: at, B: x})
	sa3 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	add(ir.Instruction{Op: ir.OpCallC, Bits: bits, Args: []int{fn, sa3}})
	sa4 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	y := add(ir.Instruction{Op: load, Bits: bits, A: sa4})
	pof := add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: uint64(bits / 8)})
	pa := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: p, B: pof})
	z := add(ir.Instruction{Op: load, Bits: bits, A: pa})
	s := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: y, B: z})
	sa5 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	add(ir.Instruction{Op: store, Bits: bits, A: sa5, B: s})
	sa6 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits, Imm: 1})
	off6 := add(ir.Instruction{Op: ir.OpConst, Bits: bits, Imm: 24})
	at6 := add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: sa6, B: off6})
	w := add(ir.Instruction{Op: load, Bits: bits, A: at6})
	sa7 := add(ir.Instruction{Op: ir.OpStackAddress, Bits: bits})
	v := add(ir.Instruction{Op: load, Bits: bits, A: sa7})
	pr.Result = add(ir.Instruction{Op: ir.OpAdd, Bits: bits, A: v, B: w})
	sealed, err := ir.SealOwned(pr)
	if err != nil {
		panic(err)
	}
	return sealed
}

// displaceB6Program is nyanvm's B6 shape: a constant stored at cpu+296
// (Store64(Add(cpu, Literal(296)), Const(6))), a 32-bit store at cpu+300,
// an address that a store and a load share, and one that later blocks
// read.
func displaceB6Program() *ir.SealedProgram {
	b := n.NewBuilder()
	cpu, q := b.Param(), b.Param()
	b.Store64(b.Add(cpu, b.Const(296)), b.Const(6))
	b.Store32(b.Add(cpu, b.Const(300)), q)
	a := b.Add(cpu, b.Const(304))
	b.Store64(a, q)
	x := b.Load64(a)
	l := b.NewLabel()
	c := b.Add(cpu, b.Const(312))
	b.Branch(b.IsZero(q), l)
	b.Store64(c, b.Const(7))
	b.Bind(l)
	y := b.Load64(c)
	b.Return(b.Add(x, y))
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// displaceVectorProgram is nyanvm's F3 shape: vector loads and stores at
// p plus 352, 16, 64 and -16.
func displaceVectorProgram() *ir.SealedProgram {
	b := n.NewBuilder()
	p := b.Param()
	t := ir.Vec(4, 32)
	x := b.VLoad(t, b.Add(p, b.Const(352)))
	y := b.VLoad(t, b.Add(p, b.Const(16)))
	b.VStore(b.Add(p, b.Const(64)), b.Add(x, y))
	b.VStore(b.Add(p, b.Const(-16&0xffffffffffffffff)), x)
	b.Return(b.Const(0))
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// displaceListing lowers p for arch at TierBaseline as an external C
// function and returns its listing and stack bytes.
func displaceListing(t *testing.T, arch string, p ir.Input) (string, int) {
	t.Helper()
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
	u, err := lowerUnit(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, f)
	if err != nil {
		t.Fatalf("%s: %v", arch, err)
	}
	l, err := u.Listing()
	if err != nil {
		t.Fatalf("%s: %v", arch, err)
	}
	return l, u.Report().StackBytes()
}

// displaceCount counts the lines of listing l that pattern matches.
func displaceCount(l, pattern string) int {
	return len(regexp.MustCompile(`(?m)`+pattern).FindAllString(l, -1))
}

// TestBaselineDeadHomeLeaf checks that by default get_varint's Vars, which
// live in registers alone, get no home: the leaf builds no frame, on every
// target but 386 (whose 64-bit Vars are register pairs and keep their
// declaration stores).
func TestBaselineDeadHomeLeaf(t *testing.T) {
	for _, arch := range []string{"arm64", "amd64", "riscv64", "loong64", "ppc64le"} {
		if l, stack := displaceListing(t, arch, displaceVarintProgram()); stack != 0 {
			t.Errorf("%s: %d stack bytes, want none:\n%s", arch, stack, l)
		}
	}
}

// TestBaselineDisplacedListing checks that the accesses of
// displaceB6Program at cpu+296 to +312 take the displacement form on the
// targets that fold addresses (all but 386), though a constant lies
// between the first add and its store, two accesses read the third add and
// later blocks read the fourth: no address add remains.
func TestBaselineDisplacedListing(t *testing.T) {
	for _, c := range []struct {
		arch, access, add string
		accesses, adds    int
	}{
		{"arm64", `(?:ldr|str) [XW]\d+, \[X\d+, #(?:296|300|304|312)\]$`, `add X\d+, X\d+, #`, 6, 0},
		{"amd64", `ptr \[R\w+ \+ (?:296|300|304|312)\]`, `lea R\w+, \[R\w+ \+`, 6, 0},
		{"loong64", `(?:ld|st)\.[wd] r\d+, (?:296|300|304|312)\(r\d+\)$`, `addi\.d r\d+, r\d+, (?:296|300|304|312)$`, 6, 0},
		{"ppc64le", `(?:ld|std|stw) r\d+, (?:296|300|304|312)\(r\d+\)$`, `addi r\d+, r\d+, (?:296|300|304|312)$`, 6, 0},
		// The 32-bit store is not marked aligned: riscv64 stores it byte
		// by byte from its address.
		{"riscv64", `(?:ld|sd) x\d+, (?:296|304|312)\(x\d+\)$`, `addi x\d+, x\d+, (?:296|300|304|312)$`, 5, 1},
	} {
		l, _ := displaceListing(t, c.arch, displaceB6Program())
		if got := displaceCount(l, c.access); got != c.accesses {
			t.Errorf("%s: %d displaced accesses, want %d:\n%s", c.arch, got, c.accesses, l)
		}
		if got := displaceCount(l, c.add); got != c.adds {
			t.Errorf("%s: %d address adds, want %d:\n%s", c.arch, got, c.adds, l)
		}
	}
}

// displaceCrossProgram computes cpu+312 before a branch and reads and
// writes it after, where cpu is also read: the add folds into every access
// across the blocks, since its base is live there.
func displaceCrossProgram() *ir.SealedProgram {
	b := n.NewBuilder()
	cpu, q := b.Param(), b.Param()
	c := b.Add(cpu, b.Const(312))
	l := b.NewLabel()
	b.Branch(b.IsZero(q), l)
	b.Store64(c, b.Const(7))
	b.Bind(l)
	b.Return(b.Add(b.Load64(c), b.Load64(cpu)))
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// TestBaselineCrossBlockDisplacedListing checks that an add of a dominating
// block folds into accesses of later blocks when its base is live there.
func TestBaselineCrossBlockDisplacedListing(t *testing.T) {
	for _, c := range []struct{ arch, access, add string }{
		{"arm64", `(?:ldr|str) X\d+, \[X\d+, #312\]$`, `add X\d+, X\d+, #`},
		{"amd64", `ptr \[R\w+ \+ 312\]`, `lea R\w+, \[R\w+ \+`},
		{"loong64", `(?:ld|st)\.d r\d+, 312\(r\d+\)$`, `addi\.d r\d+, r\d+, 312`},
		{"riscv64", `(?:ld|sd) x\d+, 312\(x\d+\)$`, `addi x\d+, x\d+, 312`},
		{"ppc64le", `(?:ld|std) r\d+, 312\(r\d+\)$`, `addi r\d+, r\d+, 312`},
	} {
		l, _ := displaceListing(t, c.arch, displaceCrossProgram())
		if got := displaceCount(l, c.access); got != 2 {
			t.Errorf("%s: %d displaced accesses, want 2:\n%s", c.arch, got, l)
		}
		if got := displaceCount(l, c.add); got != 0 {
			t.Errorf("%s: %d address adds, want none:\n%s", c.arch, got, l)
		}
	}
}

// TestBaselineStackLocalListing checks that the address-taken locals of
// displaceLocalProgram are read and written at the stack pointer plus
// their offset: the only address built is the call's argument.
func TestBaselineStackLocalListing(t *testing.T) {
	for _, c := range []struct{ arch, access, address string }{
		{"arm64", `(?:ldr|str) X\d+, \[SP, #\d+\]$`, `add X\d+, SP, #`},
		{"amd64", `qword ptr \[RSP(?: \+ \d+)?\], R|R\w+, qword ptr \[RSP(?: \+ \d+)?\]`, `lea R\w+, \[RSP`},
		{"loong64", `(?:ld|st)\.d r\d+, \d+\(r3\)$`, `addi\.d r(?:[0-24-9]|\d\d), r3, `},
		{"riscv64", `(?:ld|sd) x\d+, \d+\(x2\)$`, `addi x(?:[013-9]|\d\d), x2, `},
		{"ppc64le", `(?:ld|std) r\d+, \d+\(r1\)$`, `addi r(?:[02-9]|\d\d), r1, `},
	} {
		l, _ := displaceListing(t, c.arch, displaceLocalProgram(64))
		if got := displaceCount(l, c.address); got != 1 {
			t.Errorf("%s: %d stack addresses built, want 1:\n%s", c.arch, got, l)
		}
		// The prologue's zeroing and saves, then the six accesses.
		if got := displaceCount(l, c.access); got < 6 {
			t.Errorf("%s: %d stack accesses, want at least 6:\n%s", c.arch, got, l)
		}
	}
}

// TestBaselineVectorDisplacedListing checks that arm64 folds the vector
// accesses at p plus 352, 16 and 64 into LDR and STR Q's scaled offset,
// and keeps the address of the one at -16, which has no form.
func TestBaselineVectorDisplacedListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker lowers vectors as lanes")
	}
	l, _ := displaceListing(t, "arm64", displaceVectorProgram())
	if got := displaceCount(l, `(?:ldr|str) Q\d+, \[X0, #(?:352|16|64)\]$`); got != 3 {
		t.Errorf("%d displaced vector accesses, want 3:\n%s", got, l)
	}
	if got := displaceCount(l, `(?:add|sub) X\d+, X0, #`); got != 1 {
		t.Errorf("%d address adds, want 1:\n%s", got, l)
	}
}
