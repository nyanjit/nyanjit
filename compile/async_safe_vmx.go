package compile

// ppc64le state that asyncPreempt does not restore (Go 1.26 and 1.27,
// runtime/preempt_ppc64x.s): it saves R3-R29 but R12 and R13, CR, XER,
// FPSCR and the 64-bit FPRs F0-F31, which are doubleword 0 of VSR0-31. So
// doubleword 1 of VSR0-31, all of VSR32-63 (the VMX registers v0-v31),
// VSCR and VRSAVE do not survive, CTR returns the interrupted PC and R0
// reads as zero. The engine and the SSA pipeline keep scalar floating-point
// values in the FPRs, where only doubleword 0 matters, and vectors in v2-v31
// (ppc64VMX); R0 and the expansion temporaries v0, v1, R11 and R12 live
// within one record or instruction (safe at its first PC only,
// ppc64AsyncStartOnly), and nothing reads VSCR or VRSAVE.
//
// What can be live across records is a vector in a VMX register and a CTR
// loop's count. ppc64AsyncLiveness finds both by decoding the final code: a
// backward data-flow over the records with branches and labels as joins
// that makes every PC unsafe where a VMX register or CTR is live. It is
// exact for the forms the encoders emit and conservative otherwise: an
// unknown VMX or VSX form reads every register it names and kills none. The
// allocation then decides how much is safe: in a marked block the engine
// keeps no vector in a register across the block's entry (vectorHomesAt),
// so every loop in a marked scope has a safe PC per iteration, and neither
// pipeline forms a CTR loop that spans a marked block.

// ppc64CTRState is CTR's bit in a ppc64le async state mask; bits 0-31 are
// v0-v31 (VSR32-63).
const ppc64CTRState = uint64(1) << 32

// ppc64AsyncWord returns the VMX registers and CTR that ppc64le
// instruction w reads and writes (whole-register writes only), and whether
// it is a branch.
func ppc64AsyncWord(w uint32) (reads, writes uint64, branch bool) {
	op := w >> 26
	t, a, b, c := (w>>21)&31, (w>>16)&31, (w>>11)&31, (w>>6)&31
	v := func(n uint32) uint64 { return uint64(1) << n }
	// vsr is the state bit of a 6-bit VSR number: VSR32-63 only.
	vsr := func(n uint32) uint64 {
		if n >= 32 {
			return v(n - 32)
		}
		return 0
	}
	switch op {
	case 4: // VMX: VA, VX and VC forms, and the integer multiply-adds
		switch {
		case w&0x3f == 48 || w&0x3f == 49 || w&0x3f == 51: // maddhd, maddhdu, maddld: GPRs
			return 0, 0, false
		case w&0x3f == 34: // vmladduhm (VA)
			return v(a) | v(b) | v(c), v(t), false
		case ppc64VC(w & 0x3ff):
			return v(a) | v(b), v(t), false
		case ppc64VX(w & 0x7ff):
			switch w & 0x7ff {
			case 780, 844, 908: // vspltis*: SIM in VRA
				return 0, v(t), false
			case 524, 588: // vspltb, vsplth: UIM in VRA
				return v(b), v(t), false
			}
			return v(a) | v(b), v(t), false
		}
		// Unknown: every field may name a register it reads.
		return v(t) | v(a) | v(b) | v(c), 0, false
	case 16: // bc: BO bit 2 clear decrements and tests CTR
		if t&4 == 0 {
			return ppc64CTRState, 0, true
		}
		return 0, 0, true
	case 18: // b
		return 0, 0, true
	case 19:
		switch (w >> 1) & 0x3ff {
		case 528: // bcctr
			return ppc64CTRState, 0, true
		case 16: // bclr
			if t&4 == 0 {
				return ppc64CTRState, 0, true
			}
			return 0, 0, true
		}
		return 0, 0, false
	case 31:
		xo := (w >> 1) & 0x3ff
		x := (w&1)<<5 | t // XT or XS of an X-form VSX access
		switch xo {
		case 467, 339: // mtspr, mfspr
			if a|b<<5 == 9 { // CTR
				if xo == 467 {
					return 0, ppc64CTRState, false
				}
				return ppc64CTRState, 0, false
			}
			return 0, 0, false
		case 6, 38, 103, 359: // lvsl, lvsr, lvx, lvxl
			return 0, v(t), false
		case 7, 39, 71: // lvebx, lvehx, lvewx: one element
			return v(t), 0, false
		case 135, 167, 199, 231, 487: // VMX stores
			return v(t), 0, false
		case 12, 76, 268, 269, 301, 332, 524, 588, 780, 781, 812, 813, 844, 876, // VSX loads
			179, 211, 243, 403, 435: // mtvsrd, mtvsrwa, mtvsrwz, mtvsrws, mtvsrdd
			return 0, vsr(x), false
		case 140, 396, 397, 429, 652, 716, 908, 909, 940, 941, 972, 1004, // VSX stores
			51, 115, 307: // mfvsrd, mfvsrwz, mfvsrld
			return vsr(x), 0, false
		}
		return 0, 0, false
	case 57: // lxsd, lxssp (DS form: VRT)
		if w&3 >= 2 {
			return 0, v(t), false
		}
		return 0, 0, false
	case 60: // XX1-XX4: XT, XA, XB (and XC for xxsel)
		reads = vsr((w>>2)&1<<5|a) | vsr((w>>1)&1<<5|b)
		if (w>>4)&3 == 3 {
			reads |= vsr((w>>3)&1<<5 | c)
		}
		return reads, vsr((w&1)<<5 | t), false
	case 61:
		switch {
		case w&7 == 1: // lxv
			return 0, vsr((w>>3)&1<<5 | t), false
		case w&7 == 5: // stxv
			return vsr((w>>3)&1<<5 | t), 0, false
		case w&3 >= 2: // stxsd, stxssp (DS form: VRS)
			return v(t), 0, false
		}
		return 0, 0, false
	}
	return 0, 0, false
}

// ppc64VX reports a VX-form extended opcode of the engine's vector forms
// (backend/target/ppc64 vxName), which write VRT.
func ppc64VX(xo uint32) bool {
	switch xo {
	case 0, 64, 128, 192, 1024, 1088, 1152, 1216, 1028, 1156, 1220, 1284, 137, 457,
		260, 324, 388, 1476, 516, 580, 644, 1732, 772, 836, 900, 964, 4, 68, 132, 196,
		524, 588, 780, 844, 908:
		return true
	}
	return false
}

// ppc64VC reports a VC-form compare (vcName) with its record bit clear.
func ppc64VC(xo uint32) bool {
	switch xo {
	case 6, 70, 134, 199, 774, 838, 902, 967, 518, 582, 646, 711, 7, 71, 135:
		return true
	}
	return false
}

// ppc64AsyncEffect returns the state that code, one record or instruction,
// reads before writing it, and writes. Code with a branch inside writes
// nothing for certain, and after its first branch only the writes before
// that branch hide a read (a branch may skip the others).
func ppc64AsyncEffect(code []byte) (reads, kills uint64) {
	branch := false
	for k := 0; k+4 <= len(code); k += 4 {
		w := uint32(code[k]) | uint32(code[k+1])<<8 | uint32(code[k+2])<<16 | uint32(code[k+3])<<24
		r, wr, br := ppc64AsyncWord(w)
		reads |= r &^ kills
		if !branch {
			kills |= wr
		}
		branch = branch || br
	}
	if branch && len(code) > 4 {
		kills = 0
	}
	return reads, kills
}

// Control flow of one unit (record or instruction) for
// ppc64AsyncLiveness.
const (
	flowNext   uint8 = iota // falls through
	flowJump                // continues at its target only
	flowBranch              // continues at its target or falls through
	flowStop                // leaves the function (return, tail call)
	flowTable               // continues at any of its targets
)

// ppc64Flow is one unit of code [start, end) and where it continues.
type ppc64Flow struct {
	start, end int
	kind       uint8
	target     int   // a target PC (flowJump, flowBranch)
	targets    []int // flowTable
}

// ppc64AsyncLiveness returns, for each unit, the VMX registers and CTR
// (ppc64CTRState) live at its first PC: a backward data-flow over units,
// iterated until the live-ins at branch targets settle. A target that is no
// unit's start is live in everything (it cannot be followed).
func ppc64AsyncLiveness(units []ppc64Flow, code []byte) []uint64 {
	n := len(units)
	live := make([]uint64, n+1)
	reads, kills := make([]uint64, n), make([]uint64, n)
	first := make(map[int]int, n)
	for i := n - 1; i >= 0; i-- {
		u := &units[i]
		reads[i], kills[i] = ppc64AsyncEffect(code[u.start:u.end])
		first[u.start] = i
	}
	at := func(pc int) uint64 {
		if i, ok := first[pc]; ok {
			return live[i]
		}
		return ^uint64(0)
	}
	for changed := true; changed; {
		changed = false
		for i := n - 1; i >= 0; i-- {
			u := &units[i]
			out := uint64(0)
			switch u.kind {
			case flowNext:
				out = live[i+1]
			case flowJump:
				out = at(u.target)
			case flowBranch:
				out = live[i+1] | at(u.target)
			case flowTable:
				for _, t := range u.targets {
					out |= at(t)
				}
			}
			in := reads[i] | out&^kills[i]
			if in != live[i] {
				live[i], changed = in, true
			}
		}
	}
	return live[:n]
}

// asyncPPC64Liveness makes each body record that VMX state or CTR is live
// into unsafe (ppc64AsyncLiveness over all of u's records, the code after
// the body included).
func (u *baselineUnit) asyncPPC64Liveness(grain []uint8, pcs []int) {
	phys := u.phys
	labelPC := make(map[uint64]int)
	for i := range phys {
		if phys[i].k == pkLabel {
			labelPC[phys[i].imm] = pcs[i]
		}
	}
	// A label without a record is no unit's start: everything is live
	// there.
	target := func(label uint64) int {
		if pc, ok := labelPC[label]; ok {
			return pc
		}
		return -1
	}
	units := make([]ppc64Flow, len(phys))
	for i := range phys {
		p := &phys[i]
		f := ppc64Flow{start: pcs[i], end: pcs[i+1]}
		switch p.k {
		case pkJump:
			f.kind, f.target = flowJump, target(p.imm)
		case pkJumpIf, pkJumpIfLong:
			f.kind, f.target = flowBranch, target(p.imm)
		case pkRet, pkTailCall:
			f.kind = flowStop
		case pkJumpTable:
			// Its MTCTR writes CTR before its BCTR reads it, but the
			// BCL between them hides the write from ppc64AsyncEffect:
			// the record has no effect of its own. Its entries are in
			// the pkData records, no code.
			f.kind, f.end = flowTable, f.start
			for _, l := range jumpTableLabels(u.sequences, p) {
				f.targets = append(f.targets, target(uint64(l)))
			}
		case pkData:
			f.kind, f.end = flowStop, f.start
		}
		units[i] = f
	}
	live := ppc64AsyncLiveness(units, u.code)
	for i := range grain {
		if live[i] != 0 {
			grain[i] = asyncNone
		}
	}
}

// vectorHomesAt reports whether block t's entry state keeps every vector
// in memory: a marked ppc64le block, whose entry is then free of VMX state
// (async_safe_vmx.go).
func (e *baselineEngine) vectorHomesAt(t int32) bool {
	return e.async && e.blocks[t].async && e.target.architecture == "ppc64le"
}
