package compile

import (
	"math/rand"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	builder "github.com/nyanjit/nyanjit/builder"
	"github.com/nyanjit/nyanjit/ir"
)

// slotTestProgram declares roots root Vars, then siblings sibling scopes with
// locals Vars each; every other sibling nests one more scope with a Var.
func slotTestProgram(roots, siblings, locals int) *ir.Program {
	b := builder.NewBuilder()
	x := must(b.Param())
	acc := must(b.Var(x))
	for i := range roots {
		v := must(b.Var(must(b.Add(x, must(b.Const(uint64(i)))))))
		mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(b.Get(v))))))
	}
	for s := range siblings {
		mustDo(b.Enter())
		for i := range locals {
			value := must(b.Add(must(b.Get(acc)), must(b.Const(uint64(s*locals+i)))))
			if i%3 == 1 {
				value = must(b.ConstBits(32, uint64(i)))
			}
			v := must(b.Var(value))
			if i%3 == 1 {
				continue
			}
			mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(b.Get(v))))))
		}
		if s%2 == 1 {
			mustDo(b.Enter())
			v := must(b.Var(must(b.Get(acc))))
			mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(b.Get(v))))))
			mustDo(b.Leave())
		}
		mustDo(b.Leave())
	}
	mustDo(b.Return(must(b.Get(acc))))
	return must(b.Finish()).Clone()
}

// slotLayout lays out p's Vars with the given memory classes, as
// finishVariableSlots does after register homes are known.
func slotLayout(p *ir.Program, facts *programFacts, buffers *homeBuffers, memory []bool) *machine.HomePlan {
	plan := buffers.begin(len(p.Variables), len(facts.Scopes()))
	plan.RegionBounds = facts.ScopeBounds()
	if !planVariableSlots(plan, p, facts, buffers, 64) {
		panic("program has no sibling regions")
	}
	scopes := append(appendBuffer(&buffers.scopes, len(facts.Scopes())), facts.Scopes()...)
	buffers.scopes = scopes
	sort.Slice(scopes, func(i, j int) bool { return plan.RegionBounds[scopes[i]][0] < plan.RegionBounds[scopes[j]][0] })
	layoutVariableSlots(plan, p, facts, buffers, scopes, 2, memory)
	return plan
}

// checkSlotConflicts verifies that Vars whose regions overlap (one region
// contains the other) never share a word.
func checkSlotConflicts(t *testing.T, plan *machine.HomePlan, variableEnd int) {
	t.Helper()
	for a := range plan.Slots {
		if plan.Slots[a] < 0 || plan.Slots[a]+plan.Words[a] > variableEnd {
			t.Fatalf("Var %d at %d+%d outside the variable area ending at %d", a, plan.Slots[a], plan.Words[a], variableEnd)
		}
		ra := plan.RegionBounds[plan.VariableRegions[a]]
		for b := range a {
			rb := plan.RegionBounds[plan.VariableRegions[b]]
			if ra[0] < rb[1] && rb[0] < ra[1] && plan.Slots[a] < plan.Slots[b]+plan.Words[b] && plan.Slots[b] < plan.Slots[a]+plan.Words[a] {
				t.Fatalf("Vars %d and %d in nested regions share storage: %d+%d, %d+%d", a, b, plan.Slots[a], plan.Words[a], plan.Slots[b], plan.Words[b])
			}
		}
	}
}

func TestVariableSlotsClasses(t *testing.T) {
	p := slotTestProgram(2, 2, 3)
	facts := newProgramFacts(p)
	memory := make([]bool, len(p.Variables))
	for id, v := range p.Variables {
		memory[id] = v.Region == 0 && id%2 == 0 || v.Region != 0 && id%2 == 1
	}
	var buffers homeBuffers
	plan := slotLayout(p, facts, &buffers, memory)
	checkSlotConflicts(t, plan, plan.ReservedSlots)
	for a := range p.Variables {
		for b := range p.Variables {
			// Every memory-backed Var of a chain precedes its register-only Vars.
			ra, rb := plan.RegionBounds[plan.VariableRegions[a]], plan.RegionBounds[plan.VariableRegions[b]]
			if memory[a] && !memory[b] && ra[0] < rb[1] && rb[0] < ra[1] && plan.Slots[a] > plan.Slots[b] {
				t.Fatalf("memory-backed Var %d at %d follows register-only Var %d at %d", a, plan.Slots[a], b, plan.Slots[b])
			}
		}
	}
	sum := 2
	for _, words := range plan.Words {
		sum += words
	}
	if plan.ReservedSlots >= sum {
		t.Fatalf("siblings do not share storage: %d of %d words", plan.ReservedSlots, sum)
	}
}

// Renumbering Vars must not move them: the order inside one scope and class
// follows first use, not Var IDs.
func TestVariableSlotsRenaming(t *testing.T) {
	p := slotTestProgram(5, 4, 6)
	captures := 0
	for i := range p.ScopeExits {
		// Unread captures exercise the declaration/initial-value order.
		e := p.ScopeExits[i]
		for k := range 2 {
			p.Variables = append(p.Variables, ir.Variable{Type: ir.Type{Kind: ir.ScalarKind, Lanes: 1, LaneBits: 64}, Scope: e.Parent, Region: e.ID, Declaration: e.Enter, Initial: []int{k}, Immutable: true})
			captures++
		}
	}
	r := rand.New(rand.NewSource(20261109))
	size := len(p.Variables)
	semantic := func(p *ir.Program, order []int, memory []bool) []int {
		var buffers homeBuffers
		plan := slotLayout(p, newProgramFacts(p), &buffers, memory)
		checkSlotConflicts(t, plan, plan.ReservedSlots)
		slots := make([]int, size)
		for newID, oldID := range order {
			slots[oldID] = plan.Slots[newID]
		}
		return slots
	}
	identity := make([]int, size)
	for i := range identity {
		identity[i] = i
	}
	classes := make([]bool, size)
	for id := range classes {
		classes[id] = r.Intn(2) == 0
	}
	want := semantic(p, identity, classes)
	for trial := range 20 {
		order := slices.Clone(identity)
		if trial == 0 {
			slices.Reverse(order)
		} else {
			r.Shuffle(size, func(i, j int) { order[i], order[j] = order[j], order[i] })
		}
		q := *p
		q.Variables = make([]ir.Variable, size)
		memory := make([]bool, size)
		inverse := make([]int, size)
		for newID, oldID := range order {
			q.Variables[newID], memory[newID] = p.Variables[oldID], classes[oldID]
			inverse[oldID] = newID
		}
		q.Instructions = slices.Clone(p.Instructions)
		for i := range q.Instructions {
			if ins := &q.Instructions[i]; ins.Op == ir.OpGet || ins.Op == ir.OpSet {
				ins.Variable = inverse[ins.Variable]
			}
		}
		if got := semantic(&q, order, memory); !slices.Equal(got, want) {
			t.Fatalf("trial %d: renaming moved Vars: %v, want %v", trial, got, want)
		}
	}
}

// Programs whose Var-owning regions form one chain keep the ID-order layout.
func TestVariableSlotsChainKeepsLegacy(t *testing.T) {
	b := builder.NewBuilder()
	acc := must(b.Var(must(b.Param())))
	for i := range 3 {
		mustDo(b.Enter())
		v := must(b.Var(must(b.Const(uint64(i)))))
		mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(b.Get(v))))))
	}
	for range 3 {
		mustDo(b.Leave())
	}
	mustDo(b.Return(must(b.Get(acc))))
	p := must(b.Finish()).Clone()
	facts := newProgramFacts(p)
	var buffers homeBuffers
	plan := buffers.begin(len(p.Variables), len(facts.Scopes()))
	plan.RegionBounds = facts.ScopeBounds()
	plan.ReservedSlots = 3
	if planVariableSlots(plan, p, facts, &buffers, 64) {
		t.Fatal("chain reported as siblings")
	}
	if !slices.Equal(plan.Slots, []int{3, 4, 5, 6}) || plan.ReservedSlots != 7 {
		t.Fatalf("chain layout changed: %v reserved %d", plan.Slots, plan.ReservedSlots)
	}
}

// Planned homes never let nested Vars share storage, keep every register
// override's slot equal to its Var's slot, and never reserve more than the
// ID-order layout.
func TestVariableSlotsPlannedHomes(t *testing.T) {
	r := rand.New(rand.NewSource(61109))
	for trial := range 60 {
		p := slotTestProgram(r.Intn(30), 2+r.Intn(5), 1+r.Intn(12))
		facts := newProgramFacts(p)
		for _, arch := range []string{"amd64", "arm64", "386", "riscv64", "loong64", "ppc64le"} {
			target := newMachineTarget(compileOptions{Architecture: arch, ABI: abi.C, Stack: abi.StackPlatform})
			var buffers homeBuffers
			plan := planVariableHomesInto(p, target, facts, &buffers, false, abi.StackPlatform)
			end := plan.ReservedSlots
			if len(plan.EntrySlots) != 0 {
				end = plan.EntrySlots[0]
			}
			checkSlotConflicts(t, plan, end)
			if len(plan.EntrySlots) == 0 {
				t.Fatalf("trial %d %s: fixture has no entry slots", trial, arch)
			}
			if last := plan.EntrySlots[len(plan.EntrySlots)-1]; last >= plan.ReservedSlots {
				t.Fatalf("trial %d %s: entry slot %d outside the %d reserved words", trial, arch, last, plan.ReservedSlots)
			}
			legacy := stackAreaWords(p.StackAreas, int(target.RegisterBits()/8)) + len(plan.EntrySlots)
			for id := range p.Variables {
				legacy += plan.Words[id]
			}
			if plan.ReservedSlots > legacy {
				t.Fatalf("trial %d %s: reserved %d, ID order needs %d", trial, arch, plan.ReservedSlots, legacy)
			}
			for scope, homes := range plan.RegisterOverrides {
				for id, h := range homes {
					if h.Slot != plan.Slots[id] {
						t.Fatalf("trial %d %s: scope %d override of Var %d at %d, slot %d", trial, arch, scope, id, h.Slot, plan.Slots[id])
					}
				}
			}
		}
	}
}

func TestVariableSlotsWarm(t *testing.T) {
	p := slotTestProgram(40, 6, 20)
	facts := newProgramFacts(p)
	target := newMachineTarget(compileOptions{Architecture: "arm64", ABI: abi.C, Stack: abi.StackPlatform})
	var buffers homeBuffers
	plan := planVariableHomesInto(p, target, facts, &buffers, false, abi.StackPlatform)
	finish := func() { finishVariableSlots(plan, p, facts, target, &buffers, false, false) }
	finish()
	if allocs := testing.AllocsPerRun(1000, finish); allocs != 0 {
		t.Fatalf("warm allocation count %g", allocs)
	}
}

// One sibling pair must not make the placement of a wide region superlinear.
// The 16x size increase and generous bound leave room for scheduling and
// emulator overhead.
func TestVariableSlotsWideScaling(t *testing.T) {
	measure := func(n int) time.Duration {
		p := slotTestProgram(n, 2, 1)
		facts := newProgramFacts(p)
		memory := make([]bool, len(p.Variables))
		var buffers homeBuffers
		plan := slotLayout(p, facts, &buffers, memory)
		best := time.Duration(1<<63 - 1)
		for range 5 {
			start := time.Now()
			layoutVariableSlots(plan, p, facts, &buffers, buffers.scopes, 2, memory)
			best = min(best, time.Since(start))
		}
		if plan.ReservedSlots != n+5 {
			t.Fatalf("wide placement reserves %d", plan.ReservedSlots)
		}
		return best
	}
	small, large := measure(1024), measure(16384)
	t.Logf("wide layout: %v -> %v (%.2fx)", small, large, float64(large)/float64(small))
	if large > 64*small {
		t.Fatalf("16x wider placement takes %.1fx as long (%v -> %v)", float64(large)/float64(small), small, large)
	}
}

// slotShuffledProgram declares scopes sibling scopes with locals Vars each and
// renumbers the Vars at random. A builder's Var is first used by its
// declaration, so only renumbered IR needs the sort in layoutVariableSlots.
func slotShuffledProgram(scopes, locals int) *ir.Program {
	b := builder.NewBuilder()
	x := must(b.Param())
	acc := must(b.Var(x))
	for range scopes {
		mustDo(b.Enter())
		for range locals {
			v := must(b.Var(x))
			mustDo(b.Set(acc, must(b.Add(must(b.Get(acc)), must(b.Get(v))))))
		}
		mustDo(b.Leave())
	}
	mustDo(b.Return(must(b.Get(acc))))
	p := must(b.Finish()).Clone()
	order := rand.New(rand.NewSource(20261110)).Perm(len(p.Variables))
	variables := make([]ir.Variable, len(p.Variables))
	for oldID, newID := range order {
		variables[newID] = p.Variables[oldID]
	}
	p.Variables = variables
	for i := range p.Instructions {
		if ins := &p.Instructions[i]; ins.Op == ir.OpGet || ins.Op == ir.OpSet {
			ins.Variable = order[ins.Variable]
		}
	}
	return p
}

// slotCallProgram makes one C call in each of scopes sibling scopes. Its
// call target has the host's native width, as C call targets need.
func slotCallProgram(scopes int) *ir.Program {
	b := builder.NewBuilder()
	x := must(b.Param())
	acc := must(b.Var(x))
	for range scopes {
		mustDo(b.Enter())
		v := must(b.Var(must(b.Get(acc))))
		mustDo(b.Set(acc, must(b.CallC(must(b.ConstNative(0x1000)), must(b.Get(v)), x))))
		mustDo(b.Leave())
	}
	mustDo(b.Return(must(b.Get(acc))))
	return must(b.Finish()).Clone()
}

// The sort and the classification of calls must not allocate once warm.
func TestVariableSlotsWarmSortAndCalls(t *testing.T) {
	target := newMachineTarget(compileOptions{Architecture: "arm64", ABI: abi.C, Stack: abi.StackPlatform})
	for name, p := range map[string]*ir.Program{"sort": slotShuffledProgram(6, 20), "calls": slotCallProgram(64)} {
		t.Run(name, func(t *testing.T) {
			facts := newProgramFacts(p)
			var buffers homeBuffers
			plan := planVariableHomesInto(p, target, facts, &buffers, false, abi.StackPlatform)
			finish := func() { finishVariableSlots(plan, p, facts, target, &buffers, false, true) }
			finish()
			if allocs := testing.AllocsPerRun(1000, finish); allocs != 0 {
				t.Fatalf("warm allocation count %g", allocs)
			}
		})
	}
}

// Vars numbered out of first-use order must stay near-linear to place, and
// must be placed in first-use order. A quadratic sort would take 256x as long
// for the 16x size increase; the bound leaves room for n log n and for
// scheduling and emulator overhead.
func TestVariableSlotsSortScaling(t *testing.T) {
	for _, shape := range []struct {
		name   string
		layout func(n int) (scopes, locals int)
	}{
		{"wide", func(n int) (int, int) { return 2, n / 2 }},
		{"many", func(n int) (int, int) { return n / 8, 8 }},
	} {
		t.Run(shape.name, func(t *testing.T) {
			prepare := func(n int) func() {
				p := slotShuffledProgram(shape.layout(n))
				facts := newProgramFacts(p)
				memory := make([]bool, len(p.Variables))
				var buffers homeBuffers
				plan := slotLayout(p, facts, &buffers, memory)
				layout := func() { layoutVariableSlots(plan, p, facts, &buffers, buffers.scopes, 2, memory) }
				layout()
				byRegion := map[int][]int{}
				for id, region := range plan.VariableRegions {
					if region != 0 {
						byRegion[region] = append(byRegion[region], id)
					}
				}
				for region, ids := range byRegion {
					if slices.IsSortedFunc(ids, func(a, b int) int { return facts.VarUses(a)[0] - facts.VarUses(b)[0] }) {
						t.Fatalf("scope %d has its Vars numbered in first-use order; the sort does not run", region)
					}
					slices.SortFunc(ids, func(a, b int) int { return facts.VarUses(a)[0] - facts.VarUses(b)[0] })
					for i := 1; i < len(ids); i++ {
						if plan.Slots[ids[i-1]] >= plan.Slots[ids[i]] {
							t.Fatalf("scope %d: Var %d (slot %d) is used before Var %d (slot %d)", region, ids[i-1], plan.Slots[ids[i-1]], ids[i], plan.Slots[ids[i]])
						}
					}
				}
				return layout
			}
			// Prepare both inputs before timing. Separate setup and GC between
			// measurements can move the goroutine to a different class of CPU.
			small, large := prepare(1024), prepare(16384)
			var ratios [5]float64
			for i := range ratios {
				small() // warm the smaller working set after the large layout
				start := time.Now()
				small()
				mid := time.Now()
				large()
				ratios[i] = float64(time.Since(mid)) / float64(mid.Sub(start))
			}
			slices.Sort(ratios[:])
			t.Logf("sorted layout ratios for 16x more Vars: %.2f", ratios)
			if median := ratios[len(ratios)/2]; median > 64 {
				t.Fatalf("16x more Vars take %.1fx as long", median)
			}
		})
	}
}

func TestVariableSlotsDemandRetention(t *testing.T) {
	b := builder.NewBuilder()
	v := must(b.Var(must(b.ConstBits(64, 1))))
	for i := range 2048 {
		must(b.ConstBits(64, uint64(i+2)))
	}
	for range 2 {
		mustDo(b.Enter())
		w := must(b.Var(must(b.Get(v))))
		mustDo(b.Set(v, must(b.Get(w))))
		mustDo(b.Leave())
	}
	mustDo(b.Return(must(b.Get(v))))
	p := must(b.Finish()).Clone()
	facts := newProgramFacts(p)
	target := newMachineTarget(compileOptions{Architecture: "arm64", ABI: abi.C, Stack: abi.StackPlatform})
	var buffers homeBuffers
	for cycle := range 4 {
		planVariableHomesInto(p, target, facts, &buffers, false, abi.StackPlatform)
		buffers.decay()
		if cap(buffers.ending) < len(p.Instructions)+1 {
			t.Fatalf("cycle %d discarded the repeatedly used instruction buffer: capacity %d, demand %d", cycle, cap(buffers.ending), len(p.Instructions)+1)
		}
	}
}
