package compile

import (
	"encoding/binary"
	"fmt"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// loopNopData is immutable after initialization. Literal emission reads data
// without modifying it; sharing avoids an allocation for each loop header.
var loopNopData = func() map[string]*[64][]byte {
	out := make(map[string]*[64][]byte)
	for _, arch := range []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"} {
		var patterns [64][]byte
		for n := 0; n < len(patterns); n++ {
			if arch != "amd64" && arch != "386" && n%4 != 0 {
				continue
			}
			data := make([]byte, n)
			if arch == "amd64" || arch == "386" {
				forms := [][]byte{{}, {0x90}, {0x66, 0x90}, {0x0f, 0x1f, 0x00}, {0x0f, 0x1f, 0x40, 0x00}, {0x0f, 0x1f, 0x44, 0x00, 0x00}, {0x66, 0x0f, 0x1f, 0x44, 0x00, 0x00}, {0x0f, 0x1f, 0x80, 0, 0, 0, 0}, {0x0f, 0x1f, 0x84, 0, 0, 0, 0, 0}, {0x66, 0x0f, 0x1f, 0x84, 0, 0, 0, 0, 0}}
				for i := 0; i < n; {
					count := min(9, n-i)
					copy(data[i:], forms[count])
					i += count
				}
			} else {
				var nop uint32
				switch arch {
				case "arm64":
					nop = 0xd503201f
				case "riscv64":
					nop = 0x00000013
				case "loong64":
					nop = 0x03400000
				case "ppc64le":
					nop = 0x60000000
				}
				for i := 0; i < n; i += 4 {
					binary.LittleEndian.PutUint32(data[i:i+4], nop)
				}
			}
			patterns[n] = data
		}
		out[arch] = &patterns
	}
	return out
}()

func isCold(cold []bool, id int) bool { return id < len(cold) && cold[id] }

// loopNopTable returns the patterns of arch, or nil. The switch avoids a map
// lookup for each pad.
func loopNopTable(arch string) *[64][]byte {
	switch arch {
	case "arm64":
		return loopNopARM64
	case "amd64":
		return loopNopAMD64
	}
	return loopNopData[arch]
}

var loopNopARM64, loopNopAMD64 = loopNopData["arm64"], loopNopData["amd64"]

func loopNops(arch string, n int) []byte {
	patterns := loopNopTable(arch)
	ok := patterns != nil
	if !ok || n < 0 || n >= len(patterns) || (n != 0 && patterns[n] == nil) {
		panic("invalid loop padding")
	}
	return patterns[n]
}

// reserveLoopPadding inserts maximum-sized padding before any label targeted
// by a backwards branch or table entry that it dominates (loop_headers.go).
// Label operands remain indices until branch resolution. Pad slices identify
// these instructions after relaxation. A label with cold[id] set, the rejoin
// point of a compiler generated out-of-line path that only that path branches
// to, is never a header; cold may be nil.
func reserveLoopPadding(stream *machine.Stream, labels []int, bound []bool, cold []bool, arch string, alignment int) (map[*byte]bool, error) {
	if arch == "ebpf" {
		// LoopAlignment is ignored on eBPF: a VM's dispatch does not depend
		// on where an instruction is.
		return nil, nil
	}
	code := stream.Instructions()
	// Most functions have no backward targets. Avoid all layout buffers for them.
	hasHeader, pc := false, 0
	for i, ins := range code {
		switch ins.Op {
		case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
			if ins.Imm < uint64(len(labels)) && bound[ins.Imm] && labels[ins.Imm] <= pc && !isCold(cold, int(ins.Imm)) {
				hasHeader = true
			}
		case machine.OpJumpTable:
			for _, id := range ins.Table {
				if id >= 0 && id < len(labels) && bound[id] && labels[id] <= pc {
					hasHeader = true
				}
			}
		}
		pc += stream.SizeAt(i)
	}
	if !hasHeader {
		return nil, nil
	}
	layout := stream.Layout()
	headers := make([]bool, len(code)+1)
	indices := make([]int, len(labels))
	for i := range labels {
		if !bound[i] {
			continue
		}
		index, ok := layout.InstructionAt(labels[i])
		if !ok {
			return nil, machine.ErrInvalidBranch
		}
		indices[i] = index
	}
	flow := newLoopFlow(len(code), len(labels))
	defer flow.release()
	for i := range labels {
		if bound[i] {
			flow.bind(i, indices[i])
		}
	}
	for i := range code {
		ins := &code[i]
		switch ins.Op {
		case machine.OpJump:
			flow.set(i, loopJump, int(ins.Imm))
		case machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
			flow.set(i, loopBranch, int(ins.Imm))
		case machine.OpJumpTable:
			flow.set(i, loopJump, ins.Table...)
		case machine.OpReturn, machine.OpTailCall, machine.OpTrap, machine.OpJumpRegister:
			flow.set(i, loopStop)
		default:
			flow.set(i, loopPlain)
		}
	}
	mark := func(id int, pc, at int) error {
		if id < 0 || id >= len(labels) || !bound[id] {
			return machine.ErrInvalidBranch
		}
		if labels[id] <= pc && !isCold(cold, id) && flow.header(id, at) {
			headers[indices[id]] = true
		}
		return nil
	}
	for i, ins := range code {
		switch ins.Op {
		case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
			if ins.Imm >= uint64(len(labels)) {
				return nil, machine.ErrInvalidBranch
			}
			if err := mark(int(ins.Imm), layout.PC(i), i); err != nil {
				return nil, err
			}
		case machine.OpJumpTable:
			for _, id := range ins.Table {
				if err := mark(id, layout.PC(i), i); err != nil {
					return nil, err
				}
			}
		}
	}
	unit := 4
	if arch == "amd64" || arch == "386" {
		unit = 1
	}
	pads := make(map[*byte]bool)
	out := make([]machine.Instruction, 0, len(code))
	positions := make([]int, len(code)+1)
	pc = 0
	for i := 0; i <= len(code); i++ {
		if headers[i] {
			data := loopNops(arch, alignment-unit)
			pads[&data[0]] = true
			out = append(out, machine.Instruction{Op: machine.OpLiteralData, Data: data})
			pc += len(data)
		}
		positions[i] = pc
		if i < len(code) {
			out = append(out, code[i])
			pc += stream.SizeAt(i)
		}
	}
	for i := range labels {
		if bound[i] {
			labels[i] = positions[indices[i]]
		}
	}
	stream.ReplaceKeepingFacts(out)
	return pads, nil
}

// trimLoopPadding recomputes padding from the entry forward after branch and
// literal forms settle. Trimming only removes bytes, so branch distances do
// not grow; ResolveBranches still validates every final displacement. The
// rounded pool start can move less than a load before it, so trailing-data
// reach is checked here, before a lazy Unit can be returned from Lower.
func trimLoopPadding(stream *machine.Stream, labels []int, bound []bool, pads map[*byte]bool, arch string, alignment int) ([]int, error) {
	layout := stream.Layout()
	code := stream.Instructions()
	indices := make([]int, len(labels))
	for i := range labels {
		if bound[i] {
			index, ok := layout.InstructionAt(labels[i])
			if !ok {
				return nil, machine.ErrInvalidBranch
			}
			indices[i] = index
		}
	}
	positions := make([]int, len(code)+1)
	pc := 0
	for i, ins := range code {
		positions[i] = pc
		if ins.Op == machine.OpLiteralData && len(ins.Data) > 0 && pads[&ins.Data[0]] {
			count := (-pc) & (alignment - 1)
			if count > len(ins.Data) {
				return nil, fmt.Errorf("loop alignment cannot pad %d bytes: %w", count, ErrInvalidFunction)
			}
			if count == 0 {
				ins.Data = ins.Data[:0]
			} else {
				ins.Data = loopNops(arch, count)
			}
			stream.ReplaceAt(i, ins)
		}
		pc += stream.SizeAt(i)
	}
	positions[len(code)] = pc
	for i := range labels {
		if bound[i] {
			labels[i] = positions[indices[i]]
		}
	}
	return labels, validateTrimmedLiteralReach(stream, arch)
}

// baselineReserveLoopPadding adds maximum-sized records before backwards
// branch targets.
func baselineReserveLoopPadding(records []bPhys, nlabels int, arch string, alignment int) []bPhys {
	out, _ := baselineReserveLoopPaddingScratch(records, nlabels, arch, alignment, nil, nil)
	return out
}

// baselineReserveLoopPaddingScratch is baselineReserveLoopPadding with the
// engine's sequences, which hold the labels of the jump tables' entries
// (branch targets too), and a buffer for the label PCs.
func baselineReserveLoopPaddingScratch(records []bPhys, nlabels int, arch string, alignment int, seqs []bSequence, scratch []int32) ([]bPhys, bool) {
	// One pass finds every label's PC and the headers of the backward
	// branches. A jump of nonzero size reaches a label bound later at a
	// greater PC, so it goes back exactly when its label is bound. A
	// zero-size jump may meet its label at its own PC, and a jump table's
	// entries are in the sequences: baselineLoopHeaders settles those.
	both := growInt32(scratch, 3*nlabels)
	labelPC, marks, labelAt := both[:nlabels], both[nlabels:2*nlabels], both[2*nlabels:]
	for i := range labelPC {
		labelPC[i] = -1
	}
	// A group of zero-sized records occupies one PC. Insert before the whole
	// group so aliases and hardened labels remain after the same pad: find
	// the start of each group that holds a header, then shift the records
	// between the insertion points, last first, so existing backing storage
	// can be reused. at holds the starts in order.
	var buffer [16]int
	at := buffer[:0]
	// The jumps (record and label) and the backward ones' candidates, for
	// the single-entry check (loop_headers.go).
	type jump struct{ at, label int32 }
	var jumpBuffer [32]jump
	var candidateBuffer [16]jump
	jumps, candidates := jumpBuffer[:0], candidateBuffer[:0]
	pc := 0
	settle := false
	for i := range records {
		p := &records[i]
		switch p.k {
		case pkLabel:
			labelPC[p.imm] = int32(pc)
			labelAt[p.imm] = int32(i)
		case pkJump, pkJumpIf, pkJumpIfLong:
			jumps = append(jumps, jump{int32(i), int32(p.imm)})
			if settle || p.k == pkJump && p.d == bColdRejoin {
				break
			}
			if labelPC[p.imm] >= 0 {
				candidates = append(candidates, jump{int32(i), int32(p.imm)})
				start := int(labelAt[p.imm])
				if records[start].sz == 0 {
					for start > 0 && records[start-1].sz == 0 {
						start--
					}
				}
				// Nested loops can close in reverse order. Use the
				// label scan below instead of shifting the list for each one.
				if len(at) == 0 || at[len(at)-1] < start {
					at = append(at, start)
				} else if at[len(at)-1] > start {
					settle = true
				}
			} else if p.sz == 0 {
				settle = true
			}
		case pkJumpTable:
			settle = true
		}
		pc += int(p.sz)
	}
	if !settle && len(at) != 0 {
		// A header whose region from it to one of its branches back is
		// entered nowhere else dominates that branch. Any other takes the
		// dominators below.
		singleEntry := func(c jump) bool {
			from := labelAt[c.label]
			for _, j := range jumps {
				if j.at >= from && j.at <= c.at {
					continue
				}
				if q := labelAt[j.label]; labelPC[j.label] >= 0 && q > from && q <= c.at {
					return false
				}
			}
			return true
		}
		for _, c := range candidates {
			natural := false
			for _, d := range candidates {
				if d.label == c.label && singleEntry(d) {
					natural = true
					break
				}
			}
			if !natural {
				settle = true
				break
			}
		}
	}
	if settle {
		// Collect headers in layout order from the complete label PCs,
		// keeping only those that dominate their backward branch.
		at = at[:0]
		if !baselineLoopHeaders(records, labelPC, labelAt, marks, seqs) {
			return records, false
		}
		for i := range records {
			p := &records[i]
			if p.k != pkLabel || marks[p.imm] == 0 {
				continue
			}
			start := i
			if p.sz == 0 {
				for start > 0 && records[start-1].sz == 0 {
					start--
				}
			}
			if len(at) == 0 || at[len(at)-1] != start {
				at = append(at, start)
			}
		}
	}
	if len(at) == 0 {
		return records, false
	}
	unit := 4
	if arch == "amd64" || arch == "386" {
		unit = 1
	}
	end := len(records)
	records = append(records, make([]bPhys, len(at))...)
	for k := len(at) - 1; k >= 0; k-- {
		start := at[k]
		copy(records[start+k+1:end+k+1], records[start:end])
		records[start+k] = bPhys{k: pkAlign, sz: uint8(alignment - unit)}
		end = start
	}
	return records, true
}

// baselineLoopHeaders sets marks (one entry per label, valid when it
// returns true) for the labels that a jump (or an entry of a jump table) at
// or after them branches back to and that dominate it (loop_headers.go), and
// returns whether any is set. labelPC holds every label's PC and labelAt the
// index of its record.
func baselineLoopHeaders(records []bPhys, labelPC, labelAt, marks []int32, seqs []bSequence) bool {
	found := false
	set := func(label uint64) {
		if !found {
			clear(marks)
			found = true
		}
		marks[label] = 1
	}
	// The jumps, table entries included, for the single-entry check; the
	// flow and its dominators only when a region fails it.
	type jump struct{ at, label int32 }
	var jumpBuffer [32]jump
	jumps := jumpBuffer[:0]
	for i := range records {
		p := &records[i]
		switch p.k {
		case pkJump, pkJumpIf, pkJumpIfLong:
			jumps = append(jumps, jump{int32(i), int32(p.imm)})
		case pkJumpTable:
			for _, l := range jumpTableLabels(seqs, p) {
				jumps = append(jumps, jump{int32(i), int32(l)})
			}
		}
	}
	var flow *loopFlow
	defer func() {
		if flow != nil {
			flow.release()
		}
	}()
	natural := func(label, at int) bool {
		if from := labelAt[label]; int(from) <= at {
			entered := false
			for _, j := range jumps {
				if j.at >= from && int(j.at) <= at {
					continue
				}
				if q := labelAt[j.label]; labelPC[j.label] >= 0 && q > from && int(q) <= at {
					entered = true
					break
				}
			}
			if !entered {
				return true
			}
		}
		if flow == nil {
			flow = newLoopFlow(len(records), len(labelPC))
			for l := range labelPC {
				if labelPC[l] >= 0 {
					flow.bind(l, int(labelAt[l]))
				}
			}
			for i := range records {
				p := &records[i]
				switch p.k {
				case pkJump:
					flow.set(i, loopJump, int(p.imm))
				case pkJumpIf, pkJumpIfLong:
					flow.set(i, loopBranch, int(p.imm))
				case pkJumpTable:
					flow.set(i, loopJump, jumpTableLabels(seqs, p)...)
				case pkRet, pkTailCall:
					flow.set(i, loopStop)
				default:
					flow.set(i, loopPlain)
				}
			}
		}
		return flow.header(label, at)
	}
	pc := 0
	for i := range records {
		p := &records[i]
		switch p.k {
		case pkJump, pkJumpIf, pkJumpIfLong:
			if !(p.k == pkJump && p.d == bColdRejoin) && labelPC[p.imm] >= 0 && int(labelPC[p.imm]) <= pc && natural(int(p.imm), i) {
				set(p.imm)
			}
		case pkJumpTable:
			for _, l := range jumpTableLabels(seqs, p) {
				if labelPC[l] >= 0 && int(labelPC[l]) <= pc && natural(l, i) {
					set(uint64(l))
				}
			}
		}
		pc += int(p.sz)
	}
	return found
}

func baselineTrimLoopPadding(records []bPhys, labels []int32, alignment int) int {
	pc := 0
	for i := range records {
		p := &records[i]
		if p.k == pkAlign {
			p.sz = uint8((-pc) & (alignment - 1))
		}
		if p.k == pkLabel {
			labels[p.imm] = int32(pc)
		}
		pc += int(p.sz)
	}
	return pc
}

func baselineEmitAlignment(enc baselineEncoder, arch string, size int) error {
	if size == 0 {
		return nil
	}
	ins := machine.Instruction{Op: machine.OpLiteralData, Data: loopNops(arch, size)}
	switch a := enc.(type) {
	case *i386Enc:
		return a.a.Literal(ins)
	case *ppc64Encoder:
		if a.asm != nil {
			return a.asm.Data(ins.Data)
		}
		return a.text.Data(ins.Data)
	case interface {
		Literal(machine.Instruction) error
	}:
		return a.Literal(ins)
	default:
		return fmt.Errorf("baseline loop padding encoder %T: %w", enc, ErrInvalidFunction)
	}
}
