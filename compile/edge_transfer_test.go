package compile

import (
	"fmt"
	"testing"
)

// Simulate the emitted stores against an independent parallel-copy oracle.
// Constants and register writers must wait for slot readers too.
func TestEdgeSlotOrder(t *testing.T) {
	for _, tc := range []struct {
		name     string
		src, dst []int
		temps    int
	}{
		{"chain", []int{0, 1, 2}, []int{1, 2, 3}, 0},
		{"cycle", []int{0, 1, 2}, []int{1, 2, 0}, 1},
		{"fanout", []int{0, 0, 1, 2}, []int{1, 3, 2, 0}, 1},
		{"two-cycles", []int{0, 1, 2, 3}, []int{1, 0, 3, 2}, 2},
		{"constant-writer", []int{-1, 0, 1}, []int{0, 1, 2}, 0},
		{"register-writer", []int{-2, 0, 1}, []int{0, 1, 2}, 0},
		{"no-op", []int{0, 0, 1}, []int{0, 2, 3}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) { checkEdgeSlotOrder(t, tc.src, tc.dst, tc.temps) })
	}
	// Every source assignment to four distinct destinations, including fanout,
	// no-ops, constants, and chains ending outside the destination set.
	for n := 0; n < 1296; n++ {
		src := make([]int, 4)
		x := n
		for i := range src {
			src[i] = x%6 - 1
			x /= 6
		}
		t.Run(fmt.Sprint(n), func(t *testing.T) { checkEdgeSlotOrder(t, src, []int{0, 1, 2, 3}, -1) })
	}
}

func checkEdgeSlotOrder(t *testing.T, src, dst []int, temps int) {
	t.Helper()
	ids, regs := make([]int, len(src)), make([]int, len(src))
	homes := make(map[int]exportLocation, len(src))
	initial := map[int]uint64{}
	for i := 0; i < 8; i++ {
		initial[i] = uint64(i + 17)
	}
	want := make([]uint64, len(src))
	for i, s := range src {
		ids[i], regs[i] = i, -1
		h := exportLocation{Register: -1, Slot: s}
		switch s {
		case -1:
			h.Constant, h.Immediate = true, 991
			want[i] = 991
		case -2:
			h.Register = 3
			want[i] = 992
		default:
			want[i] = initial[s]
		}
		homes[i] = h
	}
	plan, err := planEdgeTransfer(ids, regs, dst, homes, []physReg{3, 4, 5}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if temps >= 0 && (plan.slots != temps || len(plan.snapshots) != temps) {
		t.Fatalf("plan %+v, want %d temporaries", plan, temps)
	}
	sources := make([]exportLocation, len(src))
	for slot, relative := range plan.snapshots {
		initial[100+relative] = initial[slot]
	}
	for i := range sources {
		h := homes[i]
		if relative, ok := plan.snapshots[h.Slot]; h.Register < 0 && h.Slot >= 0 && ok {
			h.Slot = 100 + relative
		}
		sources[i] = h
	}
	order, err := orderEdgeSlots(nil, sources, regs, dst)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range order {
		h := sources[i]
		v := h.Immediate
		if h.Register >= 0 {
			v = 992
		} else if h.Slot >= 0 {
			v = initial[h.Slot]
		}
		initial[dst[i]] = v
	}
	for i, d := range dst {
		if got := initial[d]; got != want[i] {
			t.Fatalf("src %v dst %v order %v plan %+v: destination %d = %d, want %d", src, dst, order, plan, d, got, want[i])
		}
	}
}
