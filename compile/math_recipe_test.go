package compile

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"unsafe"

	"github.com/nyanjit/nyanjit/backend/intrinsic"
	"github.com/nyanjit/nyanjit/ir"
)

func TestMathRecipeGraph(t *testing.T) {
	call := func(id uint64, x uint16) mathRow { return mathRow{op: ir.OpIntrinsic, flags: 1, imm: id, a: x} }
	leaf := mathRow{op: ir.OpFSqrt, flags: 1}
	g := mathGraph{1: {call(2, 0), call(3, 1), {op: ir.OpFAdd, flags: 2, a: 1, b: 2}}, 2: {call(4, 0)}, 3: {call(4, 0)}, 4: {leaf}}
	rows, err := g.flatten(1)
	if err != nil || len(rows) != 3 || rows[1].a != 1 || rows[2].a != 1 || rows[2].b != 2 {
		t.Fatalf("%v %v", rows, err)
	}
	for _, id := range []uint64{1, 4, 5} {
		g[4] = []mathRow{call(id, 0)}
		if _, err := g.flatten(1); !errors.Is(err, ErrInvalidFunction) {
			t.Fatal(id, err)
		}
	}
	g[4] = make([]mathRow, maxMathRows/2)
	for i := range g[4] {
		g[4][i] = leaf
	}
	if _, err := g.flatten(1); !errors.Is(err, ErrBackendLimit) {
		t.Fatal(err)
	}
	g[4] = []mathRow{call(1, 1)}
	if _, err := g.flatten(4); !errors.Is(err, ErrInvalidFunction) {
		t.Fatal(err)
	}
}

// A binary32 hyperbolic call uses the binary64 child on a computed value.
// Narrowing that argument or the child result changes numerical behavior.
func TestHyperbolicRecipes(t *testing.T) {
	for _, id := range []intrinsic.ID{intrinsic.FSinh, intrinsic.FCosh, intrinsic.FTanh} {
		children := 0
		for _, compact := range mathRecipes[id] {
			var row ir.Instruction
			compact.decodeInto(&row)
			if row.Op != ir.OpIntrinsic {
				continue
			}
			children++
			if row.Imm != uint64(intrinsic.FExp) || row.Bits != 64 || len(row.Args) != 1 || row.Args[0] == 0 {
				t.Fatalf("%s child %+v", id, row)
			}
		}
		if children != 1 {
			t.Fatalf("%s has %d children", id, children)
		}
		p := &ir.Program{Instructions: []ir.Instruction{{Op: ir.OpParam, Bits: 32}}}
		rows, err := mathPlans.get(id)
		if err != nil {
			t.Fatal(err)
		}
		appendMath(p, rows, []int{0}, 32)
		p.Result = len(p.Instructions) - 1
		if err := p.Validate(); err != nil {
			t.Fatal(id, err)
		}
		for j, row := range p.Instructions {
			wantConvert := j == 1 || j == p.Result
			if row.Op == ir.OpIntrinsic || (row.Op == ir.OpFConvert) != wantConvert {
				t.Fatalf("%s row %d: %v", id, j, row)
			}
		}
	}
}

func TestLazyMathPlans(t *testing.T) {
	cache := mathPlanCache{graph: mathPlans.graph}
	for _, bad := range []intrinsic.ID{0, intrinsic.FNeg, intrinsic.FSin | 1<<63} {
		if _, err := cache.get(bad); !errors.Is(err, ErrInvalidFunction) {
			t.Fatalf("%v: %v", bad, err)
		}
	}
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			rows, err := cache.get(intrinsic.FCeil)
			if err != nil || len(rows) == 0 {
				t.Errorf("FCeil: %v", err)
			}
		})
	}
	group.Wait()
	for id := intrinsic.FSin; id <= intrinsic.FHypot; id++ {
		if id != intrinsic.FCeil && cache.slots[id-intrinsic.FSin].rows != nil {
			t.Fatalf("FCeil warmed %v", id)
		}
	}
	for id := intrinsic.FSin; id <= intrinsic.FHypot; id++ {
		want, err := mathRecipes.flatten(id)
		if err != nil {
			t.Fatal(id, err)
		}
		rows, err := cache.get(id)
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Fatalf("%v differs from checked expansion: %v", id, err)
		}
		before := append([]mathRow(nil), rows...)
		args := []int{1, 0}[:mathArity(id)]
		appendMath(&ir.Program{}, rows, args, 32)
		if !reflect.DeepEqual(rows, before) {
			t.Fatal("mutated shared recipe", id)
		}
	}
}

func TestCompactMathRows(t *testing.T) {
	if unsafe.Sizeof(mathRow{}) != 16 {
		t.Fatal("unexpected recipe row size", unsafe.Sizeof(mathRow{}))
	}
	for id, rows := range mathRecipes {
		for j, r := range rows {
			// Reused space may contain pointers and fields from a previous call.
			i := ir.Instruction{Args: []int{9}, Symbol: "stale", Data: []byte{1}, Contract: true, Variable: 1}
			r.decodeInto(&i)
			var clean ir.Instruction
			r.decodeInto(&clean)
			if !reflect.DeepEqual(i, clean) || len(i.Inputs()) != int(r.flags&3) {
				t.Fatalf("%s row %d: %+v", id, j, i)
			}
			for _, input := range i.Inputs() {
				if input < 0 || input >= mathArity(id)+j {
					t.Fatalf("%s row %d: bad input %d", id, j, input)
				}
			}
		}
	}
}
