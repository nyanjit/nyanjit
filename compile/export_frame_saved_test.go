package compile

import (
	"fmt"
	"slices"

	"golang.org/x/arch/x86/x86asm"
)

// I386FramePushes checks a 386 baseline unit's frame operations in its
// machine code, decoded: every leave and framed tail call pops, in the
// reverse order, the registers its enter pushes and adds back what the
// enter subtracts from ESP; the pushes are the callee-saved registers the
// unit saves (all four in Go's four-register frame); and the frame bytes
// are the pushes and the adjustment. It returns the number of frame
// operations checked (0 for a unit of the SSA pipeline or without a frame).
func I386FramePushes(u *Unit) (int, error) {
	b := u.baseline
	if b == nil || b.architecture != "386" {
		return 0, nil
	}
	decode := func(code []byte) ([]x86asm.Inst, error) {
		var out []x86asm.Inst
		for len(code) > 0 {
			inst, err := x86asm.Decode(code, 32)
			if err != nil {
				return nil, err
			}
			out = append(out, inst)
			code = code[inst.Len:]
		}
		return out, nil
	}
	// gp returns the engine register of a decoded register operand.
	gp := func(a x86asm.Arg) int8 {
		r, ok := a.(x86asm.Reg)
		if !ok || r < x86asm.EAX || r > x86asm.EDI {
			return -1
		}
		return int8(r - x86asm.EAX)
	}
	adjust := func(inst x86asm.Inst, op x86asm.Op) (int, bool) {
		if inst.Op != op || gp(inst.Args[0]) != x86ESP {
			return 0, false
		}
		imm, ok := inst.Args[1].(x86asm.Imm)
		return int(int32(imm)), ok
	}
	var pushes []int8
	sub, n, pc := 0, 0, 0
	for i := range b.phys {
		p := &b.phys[i]
		start := pc
		pc += int(p.sz)
		if p.k != pkFrameEnter && p.k != pkFrameLeave && p.k != pkTailCall || p.k == pkTailCall && p.imm == 0 {
			continue
		}
		insts, err := decode(b.code[start:pc])
		if err != nil {
			return n, fmt.Errorf("record %d at %d: %v", i, start, err)
		}
		n++
		switch p.k {
		case pkFrameEnter:
			pushes, sub = pushes[:0], 0
			for _, inst := range insts {
				switch {
				case inst.Op == x86asm.PUSH:
					pushes = append(pushes, gp(inst.Args[0]))
				case inst.Op == x86asm.MOV:
					// A stack probe.
				default:
					v, ok := adjust(inst, x86asm.SUB)
					if !ok {
						return n, fmt.Errorf("enter at %d: %v", start, inst)
					}
					sub += v
				}
			}
			want := []int8{x86EBX, x86ESI, x86EDI, x86EBP}
			if p.sub&i386SavedForm != 0 {
				want = want[:0]
				for _, r := range i386SavedRegs {
					if b.facts.saved&regBit(r) != 0 {
						want = append(want, r)
					}
				}
			}
			if !slices.Equal(pushes, want) {
				return n, fmt.Errorf("enter at %d pushes %v, the unit saves %v", start, pushes, want)
			}
			if 4*len(pushes)+sub != int(p.imm) {
				return n, fmt.Errorf("enter at %d: %d pushes and %d bytes for a frame of %d", start, len(pushes), sub, p.imm)
			}
		default:
			var pops []int8
			add := 0
			for _, inst := range insts {
				switch {
				case inst.Op == x86asm.POP:
					pops = append(pops, gp(inst.Args[0]))
				case inst.Op == x86asm.MOV && p.k == pkTailCall && len(pops) == 0 && add == 0:
					// The argument copies.
				case inst.Op == x86asm.JMP && p.k == pkTailCall:
				default:
					v, ok := adjust(inst, x86asm.ADD)
					if !ok || len(pops) != 0 {
						return n, fmt.Errorf("leave at %d: %v", start, inst)
					}
					add += v
				}
			}
			slices.Reverse(pops)
			if !slices.Equal(pops, pushes) || add != sub {
				return n, fmt.Errorf("leave at %d pops %v (reversed) after ADD ESP, %d; the enter pushes %v and subtracts %d", start, pops, add, pushes, sub)
			}
		}
	}
	return n, nil
}
