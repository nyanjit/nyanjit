package arm64

// The AAPCS64 frame record: a frame whose record (FP, then LR) is at its
// bottom, so that X29 points at it, as the platform ABI lays out C frames.
// FrameEnter keeps Go's layout instead (LR at 0(SP), FP below SP at
// -8(SP)), which the Go runtime's unwinder requires.

// validRecordFrame reports whether frame takes the record forms: 16-byte
// aligned and within the pre-indexed STP's and post-indexed LDP's reach.
func validRecordFrame(frame int) bool {
	return frame >= 16 && frame <= 496 && frame%16 == 0
}

// FrameRecordEnter opens a frame of frameBytes (16-byte aligned, 16..496)
// with the AAPCS64 frame record at its bottom: STP X29, X30,
// [SP, #-frameBytes]! then MOV X29, SP. FP is at 0(SP) and LR at 8(SP), the
// address of spill slot 0, which the caller leaves unused. The record is
// stored as SP moves.
func (e *ByteAssembler) FrameRecordEnter(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	e.words = append(e.words,
		0xA9800000|(uint32(-frameBytes/8)&0x7f)<<15|30<<10|31<<5|29, // STP X29, X30, [SP, #-frameBytes]!
		0x910003FD, // MOV X29, SP
	)
}

// FrameRecordLeave closes such a frame: LDP X29, X30, [SP], #frameBytes.
func (e *ByteAssembler) FrameRecordLeave(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	e.words = append(e.words, 0xA8C00000|uint32(frameBytes/8)<<15|30<<10|31<<5|29)
}

// TailCallRecord closes such a frame as FrameRecordLeave does, then
// jumps to the C call target: LDP X29, X30, [SP], #frameBytes; BR X16.
func (e *ByteAssembler) TailCallRecord(frameBytes int) {
	if !e.require(validRecordFrame(frameBytes)) {
		return
	}
	e.FrameRecordLeave(frameBytes)
	e.words = append(e.words, 0xD61F0200) // BR X16
}

func (e *TextAssembler) FrameRecordEnter(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameRecordEnter(frameBytes) }) {
		return
	}
	e.line("stp X29, X30, [SP, #-%d]!", frameBytes)
	e.line("mov X29, SP")
}

func (e *TextAssembler) FrameRecordLeave(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.FrameRecordLeave(frameBytes) }) {
		return
	}
	e.line("ldp X29, X30, [SP], #%d", frameBytes)
}

func (e *TextAssembler) TailCallRecord(frameBytes int) {
	if !e.valid(func(enc *ByteAssembler) { enc.TailCallRecord(frameBytes) }) {
		return
	}
	e.line("ldp X29, X30, [SP], #%d", frameBytes)
	e.line("br X16")
}
