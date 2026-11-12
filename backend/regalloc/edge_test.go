package regalloc

import "testing"

func TestPlanEdgeTransferSlotCycles(t *testing.T) {
	for _, tc := range []struct {
		name      string
		dst       []int
		snapshots int
	}{
		{"chain", []int{1, 2, 3}, 0},
		{"cycle", []int{1, 2, 0}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := PlanEdgeTransfer([]int{0, 1, 2}, []int{-1, -1, -1}, tc.dst,
				map[int]Home{0: {Register: -1, Slot: 0}, 1: {Register: -1, Slot: 1}, 2: {Register: -1, Slot: 2}}, []int{0, 1}, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Snapshots) != tc.snapshots || plan.Slots != tc.snapshots {
				t.Fatalf("plan %+v, want %d snapshots and slots", plan, tc.snapshots)
			}
		})
	}
}
