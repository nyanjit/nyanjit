package compile

import "testing"

func TestShortBranchBody(t *testing.T) {
	const reach = 1 << 15
	arm := arm64BaselineArch{}
	e := baselineEngine{archID: archARM64}
	for _, kind := range []int8{bBitBranch, bSignBranch, bNarrowSignBranch} {
		branch := bPhys{k: pkJumpIf, d: kind, sz: 4}
		for _, delta := range []int{-4, 0, 4} {
			distance := reach + delta
			if arm.longBranch(&branch, 0, distance) != (delta >= 0) || arm.longBranch(&branch, distance, 0) != (delta > 0) {
				t.Fatalf("kind %d at distance %d", kind, distance)
			}
			// The loop header is between the forward branch and its target.
			// Reserve the maximum 60 bytes, then trim with the final PCs.
			records := []bPhys{branch}
			for pc := 4; pc < distance-64; pc += 4 {
				records = append(records, bPhys{k: pkMove, sz: 4})
			}
			records = append(records, bPhys{k: pkLabel, imm: 1}, bPhys{k: pkJump, imm: 1, sz: 4}, bPhys{k: pkLabel})
			records = baselineReserveLoopPadding(records, 2, "arm64", 64)
			size := 0
			for _, p := range records {
				size += int(p.sz)
			}
			if size != distance || e.shortBranchBody(size) != (delta < 0) {
				t.Fatalf("reserved size %d, want %d", size, distance)
			}
			labels := make([]int32, 2)
			trimmed := baselineTrimLoopPadding(records, labels, 64)
			if trimmed > size || labels[1]%64 != 0 || e.shortBranchBody(size) && arm.longBranch(&branch, 0, int(labels[0])) {
				t.Fatalf("invalid padded layout %v", labels)
			}
		}
	}
	for _, id := range []uint8{archAMD64, archOther} {
		e.archID = id
		if e.shortBranchBody(4) {
			t.Fatalf("skipped relaxation on arch %d", id)
		}
	}
}
