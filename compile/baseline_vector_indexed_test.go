package compile_test

import (
	"regexp"
	"testing"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// vectorIndexedBuild builds a loop over count vectors: dst[i] = src[i] +
// src[2] + src[i+1], and dst[count+i] += src[2]. The load of src[i] and the
// store to dst[i], each at a base plus a computed offset, fold into LDR or
// STR Q with an index register on arm64, and the accesses at a constant
// offset into its scaled offset form. The address that a load and a store
// share does not fold.
func vectorIndexedBuild(b *n.Builder) {
	src, dst, count := b.Param(), b.Param(), b.Param()
	typ := ir.Vec(4, 32)
	first := b.VLoad(typ, b.Add(src, b.Const(32)))
	i := b.Var(b.Const(0))
	loop, done := b.NewLabel(), b.NewLabel()
	b.Bind(loop)
	b.Branch(b.Compare(b.Get(i), ir.BranchAboveEqual, count), done)
	off := b.ShiftLeft(b.Get(i), 4)
	x := b.Add(b.VLoad(typ, b.Add(src, off)), first)
	x = b.Add(x, b.VLoad(typ, b.Add(b.Add(src, off), b.Const(16))))
	b.VStore(b.Add(dst, off), x)
	at := b.Add(dst, b.ShiftLeft(b.Add(count, b.Get(i)), 4))
	b.VStore(at, b.Add(b.VLoad(typ, at), first))
	b.Set(i, b.Add(b.Get(i), b.Const(1)))
	b.Jump(loop)
	b.Bind(done)
	b.Return(b.Const(0))
}

// TestBaselineVectorIndexedListing checks that arm64 vector accesses at
// base plus a computed offset take the index register form, those at a
// constant offset the displaced form, and that the others keep their
// address in a register.
func TestBaselineVectorIndexedListing(t *testing.T) {
	if compile.AllocationCheckEnabled {
		t.Skip("the allocation checker lowers vectors as lanes")
	}
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: "arm64", Tier: compile.TierBaseline})
	if err != nil {
		t.Fatal(err)
	}
	b := n.NewBuilder()
	vectorIndexedBuild(b)
	p, err := testFinishRaw(b)
	if err != nil {
		t.Fatal(err)
	}
	u, err := compile.Lower(target, p, compile.Func{ABI: abi.C, Context: compile.ContextForeign, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 12}})
	if err != nil {
		t.Fatal(err)
	}
	listing, err := u.Listing()
	if err != nil {
		t.Fatal(err)
	}
	indexed := regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+(?:ldr|str) Q\d+, \[X\d+, X\d+\]$`)
	plain := regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+(?:ldr|str) Q\d+, \[X\d+\]$`)
	displaced := regexp.MustCompile(`(?m)^\s*[0-9a-f]+:?\s+(?:ldr|str) Q\d+, \[X\d+, #\d+\]$`)
	if got := len(indexed.FindAllString(listing, -1)); got != 2 {
		t.Errorf("%d indexed vector accesses, want 2:\n%s", got, listing)
	}
	if got := len(displaced.FindAllString(listing, -1)); got != 2 {
		t.Errorf("%d displaced vector accesses, want 2:\n%s", got, listing)
	}
	if got := len(plain.FindAllString(listing, -1)); got != 2 {
		t.Errorf("%d vector accesses through an address register, want 2:\n%s", got, listing)
	}
}
