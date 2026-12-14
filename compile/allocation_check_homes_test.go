//go:build nyanjit_alloc_check

package compile

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
)

func TestAllocationCheckerIndexedHomes(t *testing.T) {
	for _, name := range []string{"spill", "restore", "allowed", "other-region", "overlap", "snapshot"} {
		t.Run(name, func(t *testing.T) {
			c := allocationCheckTestVM(t)
			homes := map[int]machine.Home{}
			for i := range 80 {
				h := machine.Home{Slot: 2 * i, Register: -1}
				homes[i] = h
				c.homes[i] = []uint64{c.fresh(), c.fresh()}
				c.slots[h.Slot], c.slots[h.Slot+1] = c.homes[i][0], c.homes[i][1]
			}
			homes[0] = machine.Home{Register: 3}
			c.regs[3] = c.homes[0][0]
			if name == "overlap" {
				homes[2] = homes[1]
				c.homes[2] = c.homes[1]
			}
			plan := &machine.HomePlan{Regions: map[int]map[int]machine.Home{0: homes, 1: {1: {Register: -1, Slot: 6}}}}
			c.started = true
			for range 20 {
				if err := c.checkVarHomes(plan, 0, -1); err != nil {
					t.Fatal(err)
				}
			}
			if (c.homeChecks == nil) != (name == "overlap") {
				t.Fatal("unexpected home index state")
			}
			region := 0
			want := "slot 3 lost Var 1 part 1"
			switch name {
			case "spill", "restore", "overlap":
				c.regs[5] = c.fresh()
				if err := c.physical(physicalInsn{Op: machine.OpSpill, A: 5, Slot: 3}); err != nil {
					t.Fatal(err)
				}
				if name == "restore" {
					c.writeSlot(3, c.homes[1][1])
					want = ""
				} else if name == "overlap" {
					want = "slot 3 lost Var"
				}
			case "allowed":
				c.regs[3] = c.fresh()
				if err := c.checkVarHomes(plan, 0, 3); err != nil {
					t.Fatal(err)
				}
				want = "lost Var 0 part 0"
			case "other-region":
				region = 1
				want = "slot 6 lost Var 1 part 0"
			case "snapshot":
				var p physicalProgram
				p.attachAllocationSnapshot(c)
				if p.snapshot == nil || p.snapshot.state.homeChecks != nil {
					t.Fatal("snapshot retained mutable index")
				}
				return
			}
			err := c.checkVarHomes(plan, region, -1)
			if want == "" && err != nil || want != "" && (!allocationCheckFailure(err) || !strings.Contains(err.Error(), want)) {
				t.Fatalf("want %q, got %v", want, err)
			}
		})
	}
}
