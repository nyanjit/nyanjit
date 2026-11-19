package compile

import (
	"encoding/binary"
	"fmt"
	"math"
	"unsafe"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/ir"
)

// Compact existing long branches once, then jointly grow literal loads and
// branches. Every remaining change increases a form's size, so the loop
// terminates and no later growth can invalidate a previously checked load.
func relaxControlLayout(stream *machine.Stream, labels []int, bound []bool, target machineTarget) ([]int, error) {
	return relaxControlLayoutPadding(stream, labels, bound, target, false)
}

// Reserve up to 12 bytes of pool-rounding slack when padding will be trimmed.
func relaxControlLayoutPadding(stream *machine.Stream, labels []int, bound []bool, target machineTarget, padding bool) ([]int, error) {
	labels, err := machine.RelaxBranches(stream, labels, bound, target.BranchFits)
	if err != nil {
		return nil, fmt.Errorf("relax control branches: %w: %w", ErrInvalidFunction, err)
	}
	if target.Architecture() != "arm64" {
		return labels, nil
	}
	labels, err = foldARM64BranchOverJump(stream, labels, bound, target)
	if err != nil {
		return nil, err
	}
	for {
		before := stream.PC()
		slack := 0
		if padding {
			slack = 12
		}
		labels, err = relaxLiteralStreamSlack(stream, labels, bound, "arm64", slack)
		if err != nil {
			return nil, err
		}
		labels, err = growControlBranches(stream, labels, bound, target.BranchFits)
		if err != nil {
			return nil, err
		}
		if stream.PC() == before {
			return labels, nil
		}
	}
}

// foldARM64BranchOverJump folds a conditional branch over an unconditional
// branch only when the unconditional branch is not independently labeled and
// the final destination fits the conditional's short form. Later layout growth
// may still promote the result to its long form.
func foldARM64BranchOverJump(stream *machine.Stream, labels []int, bound []bool, target machineTarget) ([]int, error) {
	code := stream.Instructions()
	possible := false
	for i := 0; i+1 < len(code); i++ {
		if code[i+1].Op == machine.OpJump && (code[i].Op == machine.OpJumpIf || code[i].Op == machine.OpBranchZero || code[i].Op == machine.OpBranchBit) {
			possible = true
			break
		}
	}
	if !possible {
		return labels, nil
	}
	layout := stream.Layout()
	labelIndices := make([]int, len(labels))
	atLabel := make([]bool, len(code)+1)
	for i, pc := range labels {
		if !bound[i] {
			continue
		}
		n, ok := layout.InstructionAt(pc)
		if !ok {
			return nil, machine.ErrInvalidBranch
		}
		labelIndices[i] = n
		atLabel[n] = true
	}
	remove := make([]bool, len(code))
	var replacements map[int]machine.Instruction
	for i := 0; i+1 < len(code); i++ {
		branch, jump := code[i], code[i+1]
		if branch.Op != machine.OpJumpIf && branch.Op != machine.OpBranchZero && branch.Op != machine.OpBranchBit {
			continue
		}
		if jump.Op != machine.OpJump || atLabel[i+1] || branch.Imm >= uint64(len(labels)) || jump.Imm >= uint64(len(labels)) || !bound[branch.Imm] || !bound[jump.Imm] || labelIndices[branch.Imm] != i+2 {
			continue
		}
		branch.Condition ^= 1
		branch.Imm, branch.Long, branch.Far = jump.Imm, false, false
		if !target.BranchFits(branch, layout.PC(i), labels[branch.Imm], stream.Size(branch)) {
			continue
		}
		if replacements == nil {
			replacements = make(map[int]machine.Instruction)
		}
		replacements[i] = branch
		remove[i+1] = true
	}
	if len(replacements) == 0 {
		return labels, nil
	}
	newCode := make([]machine.Instruction, 0, len(code)-len(replacements))
	newIndex := make([]int, len(code)+1)
	for i, ins := range code {
		newIndex[i] = len(newCode)
		if remove[i] {
			continue
		}
		if replacement, ok := replacements[i]; ok {
			ins = replacement
		}
		newCode = append(newCode, ins)
	}
	newIndex[len(code)] = len(newCode)
	stream.ReplaceKeepingFacts(newCode)
	newLayout := stream.Layout()
	for i := range labels {
		if bound[i] {
			labels[i] = newLayout.PC(newIndex[labelIndices[i]])
		}
	}
	return labels, nil
}

// growControlBranches preserves label indices while promoting branches whose
// short forms no longer reach. It deliberately does not shrink again: literal
// growth can move a target outside a short branch's range on the next round.
func growControlBranches(stream *machine.Stream, labels []int, bound []bool,
	fits func(machine.Instruction, int, int, int) bool) ([]int, error) {
	insns := stream.Instructions()
	layout := stream.Layout()
	labelIndices := make([]int, len(labels))
	for n, pc := range labels {
		if bound[n] {
			id, ok := layout.InstructionAt(pc)
			if !ok {
				return nil, machine.ErrInvalidBranch
			}
			labelIndices[n] = id
		}
	}
	// Every decision reads the layout before growth; nothing is rewritten
	// until all of them succeed.
	var grown []int
	var wider []machine.Instruction
	for n, i := range insns {
		switch i.Op {
		case machine.OpJump, machine.OpJumpIf, machine.OpBranchZero, machine.OpBranchBit, machine.OpLoop:
		default:
			continue
		}
		if i.Imm >= uint64(len(labels)) || !bound[int(i.Imm)] {
			return nil, machine.ErrInvalidBranch
		}
		size := stream.SizeAt(n)
		if fits(i, layout.PC(n), labels[int(i.Imm)], size) {
			continue
		}
		larger := i
		if !i.Long {
			larger.Long = true
		} else if !i.Far {
			larger.Far = true
		}
		if stream.Size(larger) <= size {
			return nil, &LimitError{Kind: LimitBranchRange, Needed: distance(layout.PC(n), labels[int(i.Imm)]), Arch: "arm64",
				Detail: fmt.Sprintf("branch at %#x to %#x", layout.PC(n), labels[int(i.Imm)])}
		}
		grown, wider = append(grown, n), append(wider, larger)
	}
	if grown == nil {
		return labels, nil
	}
	for k, n := range grown {
		stream.ReplaceAt(n, wider[k])
	}
	layout = stream.Layout()
	for n := range labels {
		if bound[n] {
			labels[n] = layout.PC(labelIndices[n])
		}
	}
	return labels, nil
}

// relaxLiteralStream grows ARM literal loads before branch relaxation. Labels
// follow instruction indices while the pool and code sizes reach a fixed point.
func relaxLiteralStream(stream *machine.Stream, labels []int, bound []bool, arch string) ([]int, error) {
	return relaxLiteralStreamSlack(stream, labels, bound, arch, 0)
}

func relaxLiteralStreamSlack(stream *machine.Stream, labels []int, bound []bool, arch string, slack int) ([]int, error) {
	if arch != "arm64" {
		return labels, nil
	}
	// Every load reaches forward to the pool after the code. When even an
	// undeduplicated pool ends within a short load's reach, none grows.
	hasLiteral := false
	reach := 0
	for n, ins := range stream.Instructions() {
		reach += stream.SizeAt(n)
		if isPoolUser(ins.Op) {
			hasLiteral = true
			reach += 15 + len(ins.Data)
		}
	}
	if !hasLiteral || reach+15+slack < 1<<20 {
		return labels, nil
	}
	original := stream.Instructions()
	var layout machine.Layout
	if len(labels) != 0 {
		layout = stream.Layout()
	}
	positions := make([]int, len(original)+1)
	labelIndices := make([]int, len(labels))
	for n, pc := range labels {
		if !bound[n] {
			continue
		}
		id, ok := layout.InstructionAt(pc)
		if !ok {
			return nil, machine.ErrInvalidBranch
		}
		labelIndices[n] = id
	}
	poolOffsets := map[string]int{}
	poolBytes := 0
	var loads []int
	for n, i := range original {
		if !isPoolUser(i.Op) {
			continue
		}
		loads = append(loads, n)
		if _, ok := poolOffsets[string(i.Data)]; !ok {
			alignment := poolAlignment(i.Op, i.Imm, i.Data)
			offset := (poolBytes + alignment - 1) &^ (alignment - 1)
			poolOffsets[string(i.Data)] = offset
			poolBytes = offset + len(i.Data)
		}
	}
	// longSize holds the size of each load promoted to the long form, or
	// zero; promotions are installed once the layout settles.
	longSize := make([]int, len(loads))
	promoted := false
	for {
		next := 0
		for n := range original {
			// The stream already validated and measured each original
			// instruction. Literal promotion is the only rewrite.
			size := stream.SizeAt(n)
			if next < len(loads) && loads[next] == n {
				if longSize[next] != 0 {
					size = longSize[next]
				}
				next++
			}
			positions[n+1] = positions[n] + size
		}
		base := (positions[len(original)] + 15) &^ 15
		changed := false
		for k, n := range loads {
			i := original[n]
			delta := int64(base+poolOffsets[string(i.Data)]) - int64(positions[n])
			if delta < -(1<<31) || delta >= 1<<31 {
				return nil, &LimitError{Kind: LimitBranchRange, Needed: int(min(max(delta, -delta), math.MaxInt)), Limit: 1<<31 - 1, Arch: "arm64",
					Detail: fmt.Sprintf("literal pool load at %#x", positions[n])}
			}
			// A literal address's long form reaches 4095 pages (ADR plus
			// ADD or SUB with LSL #12).
			if i.Op == machine.OpLiteralAddress && (delta < -(4095<<12) || delta > 4095<<12+4095) {
				return nil, &LimitError{Kind: LimitBranchRange, Needed: int(min(max(delta, -delta), math.MaxInt)), Limit: 4095<<12 + 4095, Arch: "arm64",
					Detail: fmt.Sprintf("literal pool address at %#x", positions[n])}
			}
			if !i.Long && longSize[k] == 0 && (delta < -(1<<20) || delta+int64(slack) >= 1<<20) {
				i.Long = true
				longSize[k] = stream.Size(i)
				changed, promoted = true, true
			}
		}
		if !changed {
			break
		}
	}
	if !promoted {
		return labels, nil
	}
	for k, n := range loads {
		if longSize[k] != 0 {
			i := original[n]
			i.Long = true
			stream.ReplaceAt(n, i)
		}
	}
	for n := range labels {
		if bound[n] {
			labels[n] = positions[labelIndices[n]]
		}
	}
	return labels, nil
}

// validateTrimmedLiteralReach checks the final, trimmed layout before Lower
// returns a lazy unit. Pool rounding can increase a forward displacement even
// though the code was shortened. Ordinary functions need no pool map here.
func validateTrimmedLiteralReach(stream *machine.Stream, arch string) error {
	if arch != "arm64" {
		return nil
	}
	reach := stream.PC() + 15
	for _, ins := range stream.Instructions() {
		if isPoolUser(ins.Op) {
			reach += 15 + len(ins.Data)
		}
	}
	const addressLimit = 4095<<12 + 4095
	if reach <= addressLimit {
		return nil
	}
	base := (stream.PC() + 15) &^ 15
	offsets := make(map[string]int)
	poolBytes, pc := 0, 0
	for n, ins := range stream.Instructions() {
		if isPoolUser(ins.Op) {
			key := string(ins.Data)
			offset, ok := offsets[key]
			if !ok {
				alignment := poolAlignment(ins.Op, ins.Imm, ins.Data)
				offset = (poolBytes + alignment - 1) &^ (alignment - 1)
				offsets[key] = offset
				poolBytes = offset + len(ins.Data)
			}
			delta := int64(base) + int64(offset) - int64(pc)
			limit := int64(1<<31 - 1)
			detail := "literal pool load"
			if ins.Op == machine.OpLiteralAddress {
				limit = addressLimit
				detail = "literal pool address"
			}
			if delta > limit || delta < -limit-1 {
				return &LimitError{Kind: LimitBranchRange, Needed: int(min(max(delta, -delta), math.MaxInt)), Limit: int(limit), Arch: "arm64", Detail: fmt.Sprintf("%s at %#x", detail, pc)}
			}
		}
		pc += stream.SizeAt(n)
	}
	return nil
}

func relaxFunctionLiterals(program *physicalProgram, emitter machineEmitter, arch string) error {
	if arch != "arm64" {
		return nil
	}
	hasLiteral := false
	for n := range program.code.count() {
		hasLiteral = hasLiteral || isPoolUser(program.code.opAt(n))
	}
	if !hasLiteral {
		return nil
	}
	// Measure first: relaxLiteralStream changes nothing while even an
	// undeduplicated pool ends within a short load's reach, and then the
	// program needs only its PCs, not a copy into a stream.
	pc, reach := 0, 0
	var batch [decodeBatch]machine.Instruction
	for first := 0; first < program.code.count(); {
		insns := program.code.decodeFrom(first, batch[:])
		for i := range insns {
			program.code.setPC(first+i, pc)
			pc += emitter.instructionSize(insns[i])
			if isPoolUser(insns[i].Op) {
				reach += 15 + len(insns[i].Data)
			}
		}
		first += len(insns)
	}
	if reach+pc+15 < 1<<20 {
		program.codeBytes = pc
		return nil
	}
	stream := machine.NewStream(machine.StreamOptions{Size: emitter.instructionSize, ModifiedFlags: func(machine.Instruction) machine.FlagMask { return 0 }})
	for n := range program.code.count() {
		stream.Append(program.code.at(n))
	}
	if _, err := relaxLiteralStream(stream, nil, nil, arch); err != nil {
		return err
	}
	program.code.reset()
	program.codeBytes = 0
	for n, i := range stream.Instructions() {
		program.code.add(&i, program.codeBytes)
		program.codeBytes += stream.SizeAt(n)
	}
	return nil
}

// finishOrMeasureLiterals returns the code size including the literal pool.
// Assembling kinds finish the pool now; unit layouts only measure it and
// leave finishing to the first listing or encoding.
func finishOrMeasureLiterals(program *physicalProgram, kind emissionKind) int {
	if kind.layout() {
		program.literalsPending = true
		return measureLiteralBytes(*program)
	}
	finishLiterals(program)
	return program.codeBytes
}

// measureLiteralBytes accounts for the final pool without copying payloads,
// patching literal operands, or appending data instructions.
func measureLiteralBytes(program physicalProgram) int {
	entries := map[string]bool{}
	bytes := 0
	for n := range program.code.count() {
		if !isPoolUser(program.code.opAt(n)) {
			continue
		}
		i := program.code.at(n)
		// Literal payloads never change once selected, so this local map
		// can key on them without copying.
		key := unsafe.String(unsafe.SliceData(i.Data), len(i.Data))
		if entries[key] {
			continue
		}
		entries[key] = true
		alignment := poolAlignment(i.Op, i.Imm, i.Data)
		bytes = (bytes + alignment - 1) &^ (alignment - 1)
		bytes += len(i.Data)
	}
	if bytes == 0 {
		return program.codeBytes
	}
	return ((program.codeBytes + 15) &^ 15) + ((bytes + 15) &^ 15)
}

// literalAlignment keeps scalar constants naturally aligned and vectors
// 16-byte aligned. The pool itself starts and ends on a 16-byte boundary.
func literalAlignment(data []byte) int {
	if len(data) == 4 || len(data) == 8 {
		return len(data)
	}
	return 16
}

// finishLiterals places immutable, deduplicated entries after the last return,
// then resolves each load against the final physical PCs.
func finishLiterals(program *physicalProgram) {
	program.literalsPending = false
	entries := map[string]int{}
	var data []byte
	base := (program.codeBytes + 15) &^ 15
	for index := range program.code.count() {
		if !isPoolUser(program.code.opAt(index)) {
			continue
		}
		ins := program.code.at(index)
		offset, ok := entries[string(ins.Data)]
		if !ok {
			alignment := poolAlignment(ins.Op, ins.Imm, ins.Data)
			offset = (len(data) + alignment - 1) &^ (alignment - 1)
			data = append(data, make([]byte, offset-len(data))...)
			data = append(data, ins.Data...)
			entries[string(ins.Data)] = offset
		}
		program.code.setDisp(index, uint64(base+offset))
	}
	if len(data) == 0 {
		return
	}
	data = append(data, make([]byte, ((len(data)+15)&^15)-len(data))...)
	pad := base - program.codeBytes
	body := append(make([]byte, pad), data...)
	program.code.add(&physicalInsn{Op: machine.OpLiteralData, Data: body}, program.codeBytes)
	program.codeBytes += len(body)
}

// literalBytes renders a literal in the little-endian layout shared by every
// supported target.
func literalBytes(bits uint8, value uint64) []byte {
	endian := binary.LittleEndian
	if bits == 32 {
		out := make([]byte, 4)
		endian.PutUint32(out, uint32(value))
		return out
	}
	out := make([]byte, 8)
	endian.PutUint64(out, value)
	return out
}

// literalAddress loads the address of data, placed in the literal pool, into
// general register dst. data is immutable and may be shared.
func (e *physicalEmitter) literalAddress(dst physReg, data []byte) {
	e.hasLiteral = true
	e.append(physicalInsn{Op: machine.OpLiteralAddress, A: dst, Imm: 8, Data: data})
}

// isPoolUser reports whether op places Data in the literal pool.
func isPoolUser(op machine.Opcode) bool {
	return op == machine.OpLiteralLoad || op == machine.OpLiteralAddress
}

// poolAlignment is the pool alignment of a literal instruction's Data.
func poolAlignment(op machine.Opcode, imm uint64, data []byte) int {
	alignment := literalAlignment(data)
	if op == machine.OpLiteralAddress && int(imm) > alignment {
		alignment = int(imm)
	}
	return alignment
}

func (e *physicalEmitter) literal(dst physReg, bits uint8, data []byte) {
	e.hasLiteral = true
	e.append(physicalInsn{Op: machine.OpLiteralLoad, A: dst, Bits: bits, Data: append([]byte(nil), data...)})
}

// literalValue loads a scalar literal, rendering it straight into storage
// carved from the emitter's literal arena. Literal data is never modified.
func (e *physicalEmitter) literalValue(dst physReg, bits uint8, value uint64) {
	if e.arm64ScalarLiterals && !e.harden && (bits == 32 || bits == 64) {
		if bits == 32 {
			value = uint64(uint32(value))
		}
		if value == 0 {
			e.append(physicalInsn{Op: machine.OpVector, Arithmetic: ir.OpVZero, A: dst})
			return
		}
		ins := physicalInsn{Op: machine.OpConst, A: dst, Bits: bits, Imm: value}
		if e.size(ins) == 4 {
			e.append(ins)
			return
		}

	}
	e.hasLiteral = true
	size := 8
	if bits == 32 {
		size = 4
	}
	data := carve(&e.literalArena, size)[:size]
	if bits == 32 {
		binary.LittleEndian.PutUint32(data, uint32(value))
	} else {
		binary.LittleEndian.PutUint64(data, value)
	}
	e.append(physicalInsn{Op: machine.OpLiteralLoad, A: dst, Bits: bits, Data: data})
}

// foldFloatLiterals removes GPR-only constant materialization when an FP
// consumer can load the bit pattern directly from its code object's pool.
func foldFloatLiterals(program machineProgram, temps *allocationTemps) machineProgram {
	needsOperands := false
	for n := range program.Instructions {
		i := &program.Instructions[n]
		if i.Op == mFloatBinary || i.Op == mFloatUnary || i.Op == mFloatFMA {
			needsOperands = true
			break
		}
	}
	if needsOperands {
		program.Instructions = append(appendBufferTracked(&temps.literalInstructions, &temps.history.literalInstructions, len(program.Instructions)), program.Instructions...)
		temps.literalInstructions = program.Instructions
		for n := range program.Instructions {
			i := &program.Instructions[n]
			switch i.Op {
			case mFloatBinary, mFloatUnary, mFloatFMA:
				ids := [3]int{i.A, i.B, i.C}
				count := 3
				if i.Op == mFloatUnary {
					count = 1
				} else if i.Op != mFloatFMA {
					count = 2
				}
				for j, id := range ids[:count] {
					if program.Values[id].Class != backend.Float && program.Values[id].Constant && program.Values[id].Symbol == "" {
						i.LiteralMask |= 1 << j
					}
				}
			}
		}
	}
	var operandBuffer [4]int
	uses := resetBufferTracked(&temps.literalUses, &temps.history.literalUses, len(program.Values))
	for n := range program.Instructions {
		i := &program.Instructions[n]
		for _, id := range i.InputsInto(operandBuffer[:0]) {
			uses[id]++
		}
	}
	uses[program.Result]++
	for _, id := range program.Exports {
		uses[id]++
	}
	for _, id := range program.ResultParts {
		uses[id]++
	}
	dead := false
	for n := range program.Instructions {
		i := &program.Instructions[n]
		if i.Op == mConst && uses[i.Dst] == 0 {
			dead = true
			break
		}
	}
	if !dead {
		return program
	}
	if !needsOperands {
		program.Instructions = append(appendBufferTracked(&temps.literalInstructions, &temps.history.literalInstructions, len(program.Instructions)), program.Instructions...)
		temps.literalInstructions = program.Instructions
	}
	out := program.Instructions[:0]
	boundary := make([]int, len(program.Instructions)+1)
	for pos, i := range program.Instructions {
		boundary[pos] = len(out)
		if i.Op == mConst && uses[i.Dst] == 0 {
			continue
		}
		out = append(out, i)
	}
	boundary[len(program.Instructions)] = len(out)
	program.Scopes = append([]machine.SelectedScope(nil), program.Scopes...)
	for n := range program.Scopes {
		s := &program.Scopes[n]
		s.Start, s.End = boundary[s.Start], boundary[s.End]
	}
	program.Instructions = out
	return program
}
