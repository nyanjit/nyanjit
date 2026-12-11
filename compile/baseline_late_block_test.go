package compile_test

import (
	"errors"
	"github.com/nyanjit/nyanjit"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/instrument/workload"
	"github.com/nyanjit/nyanjit/ir"
)

var lateArchitectures = []string{"arm64", "amd64", "386", "riscv64", "loong64", "ppc64le"}

func lateWorkload(t *testing.T, name string, n int) *ir.SealedProgram {
	t.Helper()
	for _, w := range workload.All() {
		if w.Name == name {
			return w.Build(n)
		}
	}
	t.Fatalf("no workload %q", name)
	return nil
}

func lateFunc(depth int) compile.Func {
	return compile.Func{ABI: abi.C, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}, LateBlockSearchDepth: depth}
}

// lateChain is the length of the budget block chain that enters the i-th late
// block of the region-late workload (its first guest block has an earlier
// predecessor): the engine reaches the block from a predecessor with a search
// depth of at least one less.
func lateChain(i int) int { return []int{1, 2, 3, 4, 5}[i] }

// TestLateBlockSearchDepth checks that the baseline engine fixes a block's
// entry state from a predecessor's edge exactly when LateBlockSearchDepth
// reaches that predecessor: with region-late's chains of 1 to 5 budget blocks,
// depth d reaches the blocks whose chain has d+1 blocks or fewer, and the
// others start from the default state. At every depth the blocks are
// allocated out of layout order, and the code is not.
func TestLateBlockSearchDepth(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		for depth := 0; depth <= 5; depth++ {
			blocks, reordered, err := compile.LateBlocks(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, lateFunc(depth))
			if err != nil {
				t.Fatalf("%s depth %d: %v", arch, depth, err)
			}
			if !reordered {
				t.Errorf("%s depth %d: no block allocated out of layout order", arch, depth)
			}
			k := 0
			for _, b := range blocks {
				if !b.Late() {
					continue
				}
				if want := lateChain(k) > depth+1; b.Default != want {
					t.Errorf("%s depth %d: late block %d (chain of %d): default %v, want %v", arch, depth, b.Index, lateChain(k), b.Default, want)
				}
				k++
			}
			if k != 5 {
				t.Fatalf("%s: %d late blocks, want 5", arch, k)
			}
		}
	}
}

// TestLateBlockSearchDepthChangesCode checks that every depth between 0 and 4
// gives other code for region-late, on every target and at both tiers, and
// that depths past the longest chain change nothing.
func TestLateBlockSearchDepthChangesCode(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			var listings []string
			for depth := 0; depth <= 5; depth++ {
				l, err := lowerListingLate(p, compile.TargetSpec{Architecture: arch, Tier: tier}, lateFunc(depth))
				if err != nil {
					t.Fatalf("%s tier %d depth %d: %v", arch, tier, depth, err)
				}
				listings = append(listings, l)
			}
			for d := 1; d <= 4; d++ {
				if listings[d] == listings[d-1] {
					t.Errorf("%s tier %d: depths %d and %d give the same code", arch, tier, d-1, d)
				}
			}
			if listings[5] != listings[4] {
				t.Errorf("%s tier %d: depth 5 changes the code of depth 4", arch, tier)
			}
		}
	}
}

func lowerListingLate(p *ir.SealedProgram, spec compile.TargetSpec, f compile.Func) (string, error) {
	target, err := compile.NewTarget(spec)
	if err != nil {
		return "", err
	}
	u, err := compile.Lower(target, p, f)
	if err != nil {
		return "", err
	}
	return u.Listing()
}

// TestLateBlockEntryCachesFirstReads checks the guard of a block that a later
// block reaches first: its entry state caches only Var parts that the block
// reads before setting them. region-late's odd guest blocks leave two Vars
// unread at the start while the budget block that enters them holds them in
// registers, and its even ones read every Var first.
func TestLateBlockEntryCachesFirstReads(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		cached := 0
		for _, depth := range []int{0, 1, 4} {
			blocks, _, err := compile.LateBlocks(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, lateFunc(depth))
			if err != nil {
				t.Fatalf("%s depth %d: %v", arch, depth, err)
			}
			for _, b := range blocks {
				if !b.Late() || b.Default {
					continue
				}
				if len(b.NotReadFirst) != 0 {
					t.Errorf("%s depth %d: late block %d caches parts %v it does not read first (cached %v)", arch, depth, b.Index, b.NotReadFirst, b.Cached)
				}
				cached += len(b.Cached)
			}
		}
		if cached == 0 {
			t.Errorf("%s: no late block caches a part, so the guard is untested", arch)
		}
	}
}

// TestLateBlockDeclarationStoreSpliced checks that a declaration store in a
// block allocated out of layout order stays with its block: region-late
// declares a Var with a constant in a guest block that follows a late block,
// and the declaration store must reach the home that resolveDeclarationStores
// gives it after the splice (the execution differential checks the value).
func TestLateBlockDeclarationStoreSpliced(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		blocks, _, err := compile.LateBlocks(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, lateFunc(4))
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		found := false
		for rank, b := range blocks {
			if b.Decls != 0 && b.Order != rank {
				found = true
			}
		}
		// A 64-bit Var on 386 is a pair, whose declaration writes its home at once.
		if !found && arch != "386" {
			t.Errorf("%s: no declaration store in a block allocated out of layout order", arch)
		}
	}
}

// TestLateBlockCodeUnchangedWithoutLateBlocks checks that a program whose
// blocks all have an earlier predecessor lowers to the same code at every
// depth, and allocates in layout order.
func TestLateBlockCodeUnchangedWithoutLateBlocks(t *testing.T) {
	for _, name := range []string{"loops", "region-tail", "nested-loops", "scopes", "many-vars-loop"} {
		p := lateWorkload(t, name, 24)
		for _, arch := range lateArchitectures {
			spec := compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}
			f := lateFunc(0)
			if name == "region-tail" {
				f.Context = compile.ContextForeign
			}
			base, err := lowerListingLate(p, spec, f)
			if err != nil {
				t.Fatalf("%s %s: %v", name, arch, err)
			}
			blocks, reordered, err := compile.LateBlocks(p, spec, f)
			if err != nil {
				t.Fatalf("%s %s: %v", name, arch, err)
			}
			late := 0
			for _, b := range blocks {
				if b.Late() {
					late++
				}
			}
			if late != 0 {
				t.Fatalf("%s %s: %d late blocks", name, arch, late)
			}
			for _, depth := range []int{1, 4} {
				f.LateBlockSearchDepth = depth
				l, err := lowerListingLate(p, spec, f)
				if err != nil {
					t.Fatalf("%s %s depth %d: %v", name, arch, depth, err)
				}
				if l != base {
					t.Errorf("%s %s: depth %d changes the code of a program without a late block", name, arch, depth)
				}
			}
			if reordered {
				t.Errorf("%s %s: blocks allocated out of layout order without a late block", name, arch)
			}
		}
	}
}

// TestLateBlockSearchDepthInvalid checks that a negative depth is refused
// with ErrInvalidFunction by Lower and NewStream, at both tiers.
func TestLateBlockSearchDepthInvalid(t *testing.T) {
	p := lateWorkload(t, "region-late", 8)
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		target, err := compile.NewTarget(compile.TargetSpec{Tier: tier})
		if err != nil {
			t.Fatal(err)
		}
		for _, depth := range []int{-1, -1 << 30} {
			if _, err := compile.Lower(target, p, lateFunc(depth)); !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("tier %d depth %d: Lower: %v, want ErrInvalidFunction", tier, depth, err)
			}
			if _, err := compile.NewStream(target, lateFunc(depth)); !errors.Is(err, compile.ErrInvalidFunction) {
				t.Errorf("tier %d depth %d: NewStream: %v, want ErrInvalidFunction", tier, depth, err)
			}
		}
		if _, err := compile.Lower(target, p, lateFunc(0)); err != nil {
			t.Errorf("tier %d depth 0: %v", tier, err)
		}
	}
}

// TestLateBlockSpliceMismatch checks that blocks whose recorded code does
// not add up to the function's records return ErrBackendLimit instead of
// wrong code.
func TestLateBlockSpliceMismatch(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		err := compile.SpliceMismatch(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, lateFunc(4))
		if !errors.Is(err, compile.ErrBackendLimit) {
			t.Errorf("%s: %v, want ErrBackendLimit", arch, err)
		}
	}
}

// TestLateBlockStreamMatchesLower checks that a Stream fed region-late's
// segments, whose late blocks arrive after the blocks that enter them,
// lowers it as Lower does at every depth.
func TestLateBlockStreamMatchesLower(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
			target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
			if err != nil {
				t.Fatal(err)
			}
			for _, depth := range []int{0, 1, 4} {
				f := lateFunc(depth)
				want, err := compile.Lower(target, p, f)
				if err != nil {
					t.Fatal(err)
				}
				got, err := streamUnit(target, p, f)
				if err != nil {
					t.Fatalf("%s tier %d depth %d: %v", arch, tier, depth, err)
				}
				a, _ := want.Listing()
				b, _ := got.Listing()
				if a != b {
					t.Errorf("%s tier %d depth %d: Stream code differs from Lower's", arch, tier, depth)
				}
			}
		}
	}
}

// TestLateBlockDeclarationStoreOrder checks that the splice puts the
// function's declaration stores in layout order (resolveDeclarationStores
// matches them to their parts by order of appearance in the code): region-late
// declares a Var with a constant in each of five guest blocks, allocated out
// of order.
func TestLateBlockDeclarationStoreOrder(t *testing.T) {
	p := lateWorkload(t, "region-late", 24)
	for _, arch := range lateArchitectures {
		stores, misplaced, err := compile.DeclarationStoreOrder(p, compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, lateFunc(4))
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		if arch != "386" && stores < 2 {
			t.Errorf("%s: %d declaration stores", arch, stores)
		}
		if misplaced != 0 {
			t.Errorf("%s: %d of %d declaration stores out of layout order", arch, misplaced, stores)
		}
	}
}

// TestLateBlockSearchLattice checks that the search for a predecessor that an
// edge has reached costs the search depth times the edges, not a power of the
// depth: 60 layers of two blocks, each branching to both blocks of the layer
// before it in layout order, are all unreached when their layout turn
// comes, and each block has two unreached predecessors.
func TestLateBlockSearchLattice(t *testing.T) {
	const layers = 60
	b := nyanjit.NewBuilder()
	x, top := b.NewLabel(), b.NewLabel()
	a, c := make([]nyanjit.Label, layers+2), make([]nyanjit.Label, layers+2)
	for i := 1; i <= layers; i++ {
		a[i], c[i] = b.NewLabel(), b.NewLabel()
	}
	v := b.Var(b.Param())
	b.Jump(top)
	b.Bind(x)
	b.Return(b.Get(v))
	for i := layers; i >= 1; i-- {
		for _, l := range []nyanjit.Label{a[i], c[i]} {
			b.Bind(l)
			b.Set(v, b.Add(b.Get(v), b.Const(uint64(i))))
			if i == layers {
				b.Jump(x)
				continue
			}
			b.Branch(b.CompareImmediate(b.Get(v), ir.BranchEqual, 0), a[i+1])
			b.Jump(c[i+1])
		}
	}
	b.Bind(top)
	b.Branch(b.CompareImmediate(b.Get(v), ir.BranchEqual, 0), a[1])
	b.Jump(c[1])
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, depth := range []int{0, 1, 8, 30, 255, 1 << 20} {
		start := time.Now()
		blocks, reordered, err := compile.LateBlocks(p, compile.TargetSpec{Tier: compile.TierBaseline}, lateFunc(depth))
		if err != nil {
			t.Fatalf("depth %d: %v", depth, err)
		}
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("depth %d: %v for %d blocks", depth, d, len(blocks))
		}
		if depth >= layers && !reordered {
			t.Errorf("depth %d: blocks allocated in layout order", depth)
		}
	}
}
