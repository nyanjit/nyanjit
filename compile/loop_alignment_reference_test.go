package compile

import (
	"math/rand"
	"slices"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
)

func referenceReserveLoopPadding(records []bPhys, nlabels int, arch string, alignment int, seqs []bSequence, scratch []int32) ([]bPhys, bool) {
	// Straight-line functions need no per-label or record buffers.
	hasBranch := false
	for _, p := range records {
		if p.k == pkJump || p.k == pkJumpIf || p.k == pkJumpIfLong || p.k == pkJumpTable {
			hasBranch = true
			break
		}
	}
	if !hasBranch {
		return records, false
	}
	labelPC := growInt32(scratch, nlabels)
	labelAt := make([]int, nlabels)
	pc := 0
	for i, p := range records {
		if p.k == pkLabel {
			labelPC[p.imm] = int32(pc)
			labelAt[p.imm] = i
		}
		pc += int(p.sz)
	}
	// reaches reports whether a path of records from the first reaches
	// record to without passing record avoid (-1: none).
	reaches := func(to, avoid int) bool {
		seen := make([]bool, len(records)+1)
		work := []int{0}
		for len(work) > 0 {
			i := work[len(work)-1]
			work = work[:len(work)-1]
			if i == avoid || i > len(records) || seen[i] {
				continue
			}
			seen[i] = true
			if i == to {
				return true
			}
			if i == len(records) {
				continue
			}
			p := records[i]
			switch p.k {
			case pkJump:
				work = append(work, labelAt[p.imm])
				continue
			case pkJumpIf, pkJumpIfLong:
				work = append(work, labelAt[p.imm])
			case pkJumpTable:
				for _, l := range jumpTableLabels(seqs, &p) {
					work = append(work, labelAt[l])
				}
				continue
			case pkRet, pkTailCall:
				continue
			}
			work = append(work, i+1)
		}
		return false
	}
	// A label is a header of the branch at record i when it dominates it:
	// every path from the first record to i passes the label. A branch no
	// path reaches counts.
	dominates := func(label int32, i int) bool {
		return !reaches(i, -1) || !reaches(i, labelAt[label])
	}
	// backward calls f with each label that p, record i at pc, branches
	// back to and that dominates it.
	backward := func(p *bPhys, i, pc int, f func(label int32)) {
		switch p.k {
		case pkJump, pkJumpIf, pkJumpIfLong:
			if int(labelPC[p.imm]) <= pc && dominates(int32(p.imm), i) {
				f(int32(p.imm))
			}
		case pkJumpTable:
			for _, l := range jumpTableLabels(seqs, p) {
				if int(labelPC[l]) <= pc && dominates(int32(l), i) {
					f(int32(l))
				}
			}
		}
	}
	pc = 0
	any := false
	for i := range records {
		backward(&records[i], i, pc, func(int32) { any = true })
		if any {
			break
		}
		pc += int(records[i].sz)
	}
	if !any {
		return records, false
	}
	headers := make([]bool, nlabels)
	pc = 0
	for i := range records {
		backward(&records[i], i, pc, func(l int32) { headers[l] = true })
		pc += int(records[i].sz)
	}
	unit := 4
	if arch == "amd64" || arch == "386" {
		unit = 1
	}
	// A group of zero-sized records occupies one PC. Insert before the whole
	// group so aliases and hardened labels remain after the same pad.
	count := 0
	for i := 0; i < len(records); {
		j, header := i, false
		for j < len(records) && records[j].sz == 0 {
			p := records[j]
			if p.k == pkLabel && headers[p.imm] {
				header = true
			}
			j++
		}
		if header {
			count++
		}
		if j == i {
			i++
		} else {
			i = j
		}
	}
	old := len(records)
	records = append(records, make([]bPhys, count)...)
	// Move groups backwards, so existing backing storage can be reused.
	dst := len(records)
	for end := old; end > 0; {
		start := end - 1
		if records[start].sz == 0 {
			for start > 0 && records[start-1].sz == 0 {
				start--
			}
		}
		header := false
		for i := start; i < end; i++ {
			p := records[i]
			if p.k == pkLabel && headers[p.imm] {
				header = true
			}
		}
		dst -= end - start
		copy(records[dst:], records[start:end])
		if header {
			dst--
			records[dst] = bPhys{k: pkAlign, sz: uint8(alignment - unit)}
		}
		end = start
	}
	return records, true
}

// TestReserveLoopPaddingMatchesReference compares the one-pass
// implementation with the earlier multi-pass one, given the natural-loop
// rule by a path search of its own, on random record streams of labels
// (each bound once), branches (some of zero size), jump tables, returns and
// plain records.
func TestReserveLoopPaddingMatchesReference(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for iter := 0; iter < 20000; iter++ {
		nlabels := 1 + rng.Intn(6)
		var records []bPhys
		var seqs []bSequence
		for _, l := range rng.Perm(nlabels) {
			// Bind labels in random order among other records.
			for k := rng.Intn(4); k > 0; k-- {
				records = append(records, randomPhys(rng, nlabels, &seqs))
			}
			records = append(records, bPhys{k: pkLabel, imm: uint64(l)})
		}
		for k := rng.Intn(4); k > 0; k-- {
			records = append(records, randomPhys(rng, nlabels, &seqs))
		}
		arch := []string{"arm64", "amd64"}[rng.Intn(2)]
		want, wantPadded := referenceReserveLoopPadding(slices.Clone(records), nlabels, arch, 64, seqs, nil)
		got, gotPadded := baselineReserveLoopPaddingScratch(slices.Clone(records), nlabels, arch, 64, seqs, nil)
		if wantPadded != gotPadded || !slices.Equal(want, got) {
			t.Fatalf("iteration %d: padded %v, want %v\ngot  %v\nwant %v\nfrom %v", iter, gotPadded, wantPadded, got, want, records)
		}
	}
}

func randomPhys(rng *rand.Rand, nlabels int, seqs *[]bSequence) bPhys {
	switch rng.Intn(7) {
	case 5:
		return bPhys{k: pkRet, sz: 4}
	case 0:
		return bPhys{k: pkJump, imm: uint64(rng.Intn(nlabels)), sz: uint8(rng.Intn(2) * 4)}
	case 1:
		return bPhys{k: pkJumpIf, imm: uint64(rng.Intn(nlabels)), sz: 4}
	case 2:
		return bPhys{k: pkJumpIfLong, imm: uint64(rng.Intn(nlabels)), sz: 8}
	case 3:
		table := make([]int, 1+rng.Intn(3))
		for i := range table {
			table[i] = rng.Intn(nlabels)
		}
		*seqs = append(*seqs, bSequence{ins: []machine.Instruction{{Table: table}}})
		return bPhys{k: pkJumpTable, imm: uint64(len(*seqs) - 1), sz: 8}
	default:
		return bPhys{k: pkSpill, sz: uint8(rng.Intn(3) * 4)}
	}
}
