package target_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
	"github.com/nyanjit/nyanjit/backend/target/amd64"
	"github.com/nyanjit/nyanjit/backend/target/arm64"
	"github.com/nyanjit/nyanjit/backend/target/i386"
	"github.com/nyanjit/nyanjit/backend/target/loong64"
	"github.com/nyanjit/nyanjit/backend/target/ppc64"
	"github.com/nyanjit/nyanjit/backend/target/riscv64"
	"golang.org/x/arch/arm64/arm64asm"
	"golang.org/x/arch/loong64/loong64asm"
	"golang.org/x/arch/ppc64/ppc64asm"
	"golang.org/x/arch/riscv64/riscv64asm"
	"golang.org/x/arch/x86/x86asm"
)

// probeInterval is the guard every frame entry assumes: one 4 KiB page.
const probeInterval = 4096

// frameEntryForm is one target's frame-entry sequence, decoded by
// golang.org/x/arch into GNU or Intel syntax, one instruction per line.
type frameEntryForm struct {
	name string
	// first is S1: how far below the entry SP the first store may land,
	// given the stores the sequence makes at once (the 386 pushes).
	first int64
	// unprobed is the largest frame whose bytes must match those captured
	// at 8ee0cdc, before stack probes (for the 386 saved-set forms, when
	// they were added), and golden their SHA-256 (one line "name frame hex"
	// per frame from min, in steps of 16).
	unprobed int
	golden   string
	// clobbers are the registers the sequence may write besides SP.
	clobbers []string
	min      int
	encode   func(frame int) ([]byte, error)
	decode   func(code []byte) (lines []string, sizes []int, err error)
	// goFrame, for a form in Go's layout, is its GoFrame: the SP table
	// must say SP moved by the frame right after the instruction that
	// moves it.
	goFrame func(code []machine.LocatedInstruction, codeBytes, frameBytes int) (goregister.Frame, error)
}

// probeStep is one decoded instruction's effect on the simulated stack.
type probeStep struct {
	kind   byte // 's': store at base+disp; 'm': dst = base + disp; 'l': dst = constant; 'o': dst |= disp; 'u': dst unknown; 'n': nothing
	dst    string
	base   string
	index  string // a store or add through base+index
	disp   int64
	update bool // the store writes its address back to base
}

var (
	x86Store   = regexp.MustCompile(`^mov (?:qword|dword) ptr \[(rsp|esp)\+0x([0-9a-f]+)\], (rsp|esp)$`)
	x86Sub     = regexp.MustCompile(`^sub (rsp|esp), 0x([0-9a-f]+)$`)
	x86Push    = regexp.MustCompile(`^push (ebx|esi|edi|ebp)$`)
	arm64Mov   = regexp.MustCompile(`^mov (x\d+|sp), (x\d+|sp)$`)
	arm64Sub   = regexp.MustCompile(`^sub (x\d+|sp), (x\d+|sp), #0x([0-9a-f]+)$`)
	arm64Store = regexp.MustCompile(`^(?:str|stur) (x\d+|xzr), \[(x\d+|sp)(?:,#(-?\d+))?\](!?)$`)
	arm64Pair  = regexp.MustCompile(`^stp x29, x30, \[(sp)(?:,#(-?\d+))?\](!?)$`)
	rvAdd      = regexp.MustCompile(`^addi (x\d+),(x\d+),(-?\d+)$`)
	rvStore    = regexp.MustCompile(`^sd (x\d+),(-?\d+)\((x\d+)\)$`)
	laAdd      = regexp.MustCompile(`^addi\.d (\$\w+), (\$\w+), (-?\d+)$`)
	laStore    = regexp.MustCompile(`^st\.d (\$\w+), (\$\w+), (-?\d+)$`)
	ppcStore   = regexp.MustCompile(`^(std|stdu) (r\d+),(-?\d+)\((r\d+)\)$`)
	ppcStoreX  = regexp.MustCompile(`^(stdx|stdux) (r\d+),(r\d+),(r\d+)$`)
	ppcAddi    = regexp.MustCompile(`^addi (r\d+),(r\d+),(-?\d+)$`)
	ppcAdd     = regexp.MustCompile(`^add (r\d+),(r\d+),(r\d+)$`)
	ppcMove    = regexp.MustCompile(`^or (r\d+),(r\d+),(r\d+)$`)
	ppcLis     = regexp.MustCompile(`^lis (r\d+),(-?\d+)$`)
	ppcOri     = regexp.MustCompile(`^ori (r\d+),(r\d+),(\d+)$`)
	ppcMflr    = regexp.MustCompile(`^mflr (r\d+)$`)
)

func atoi(t *testing.T, s string, base int) int64 {
	v, err := strconv.ParseInt(s, base, 64)
	if err != nil {
		t.Fatalf("%q: %v", s, err)
	}
	return v
}

// probeSteps parses one decoded instruction. sp names the target's stack
// pointer.
func probeSteps(t *testing.T, line string) []probeStep {
	switch {
	case x86Store.MatchString(line):
		m := x86Store.FindStringSubmatch(line)
		return []probeStep{{kind: 's', base: m[1], disp: int64(int32(uint32(atoi(t, m[2], 16))))}}
	case x86Sub.MatchString(line):
		m := x86Sub.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[1], disp: -atoi(t, m[2], 16)}}
	case x86Push.MatchString(line):
		return []probeStep{{kind: 's', base: "esp", disp: -4, update: true}}
	case arm64Mov.MatchString(line):
		m := arm64Mov.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[2]}}
	case arm64Sub.MatchString(line):
		m := arm64Sub.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[2], disp: -atoi(t, m[3], 16)}}
	case arm64Store.MatchString(line):
		m := arm64Store.FindStringSubmatch(line)
		step := probeStep{kind: 's', base: m[2], update: m[4] == "!"}
		if m[3] != "" {
			step.disp = atoi(t, m[3], 10)
		}
		return []probeStep{step}
	case arm64Pair.MatchString(line):
		m := arm64Pair.FindStringSubmatch(line)
		step := probeStep{kind: 's', base: m[1], update: m[3] == "!"}
		if m[2] != "" {
			step.disp = atoi(t, m[2], 10)
		}
		return []probeStep{step}
	case line == "nop":
		return nil
	case rvAdd.MatchString(line):
		m := rvAdd.FindStringSubmatch(line)
		if m[1] == "x0" {
			return nil
		}
		return []probeStep{{kind: 'm', dst: m[1], base: m[2], disp: atoi(t, m[3], 10)}}
	case rvStore.MatchString(line):
		m := rvStore.FindStringSubmatch(line)
		return []probeStep{{kind: 's', base: m[3], disp: atoi(t, m[2], 10)}}
	case laAdd.MatchString(line):
		m := laAdd.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[2], disp: atoi(t, m[3], 10)}}
	case laStore.MatchString(line):
		m := laStore.FindStringSubmatch(line)
		return []probeStep{{kind: 's', base: m[2], disp: atoi(t, m[3], 10)}}
	case ppcStore.MatchString(line):
		m := ppcStore.FindStringSubmatch(line)
		return []probeStep{{kind: 's', base: m[4], disp: atoi(t, m[3], 10), update: m[1] == "stdu"}}
	case ppcStoreX.MatchString(line):
		m := ppcStoreX.FindStringSubmatch(line)
		return []probeStep{{kind: 's', base: m[3], index: m[4], update: m[1] == "stdux"}}
	case ppcAddi.MatchString(line):
		m := ppcAddi.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[2], disp: atoi(t, m[3], 10)}}
	case ppcAdd.MatchString(line):
		m := ppcAdd.FindStringSubmatch(line)
		return []probeStep{{kind: 'm', dst: m[1], base: m[2], index: m[3]}}
	case ppcMove.MatchString(line):
		m := ppcMove.FindStringSubmatch(line)
		if m[2] != m[3] {
			t.Fatalf("unexpected instruction %q", line)
		}
		return []probeStep{{kind: 'm', dst: m[1], base: m[2]}}
	case ppcLis.MatchString(line):
		m := ppcLis.FindStringSubmatch(line)
		return []probeStep{{kind: 'l', dst: m[1], disp: atoi(t, m[2], 10) << 16}}
	case ppcOri.MatchString(line):
		m := ppcOri.FindStringSubmatch(line)
		if m[1] != m[2] {
			t.Fatalf("unexpected instruction %q", line)
		}
		return []probeStep{{kind: 'o', dst: m[1], disp: atoi(t, m[3], 10)}}
	case ppcMflr.MatchString(line):
		return []probeStep{{kind: 'u', dst: ppcMflr.FindStringSubmatch(line)[1]}}
	}
	t.Fatalf("unexpected instruction %q", line)
	return nil
}

// probeCheck simulates code from an entry SP of 0, whose caller has touched
// the stack at the entry SP, and returns the first violation of the
// stack-probe rule: no store and no SP value more than probeInterval below
// the lowest address touched so far; for frames above form.unprobed, the first
// store below the entry within form.first of it, SP moved once and the
// frame's bottom touched; SP at -frame at the end; and no register written
// but SP and form.clobbers.
func probeCheck(t *testing.T, form frameEntryForm, sp string, frame int, lines []string, sizes []int, cache map[string][]probeStep) string {
	regs := map[string]int64{sp: 0}
	lowest, moves, firstStore := int64(0), 0, true
	pc, movedAt := 0, 0
	for i, line := range lines {
		pc += sizes[i]
		steps, ok := cache[line]
		if !ok {
			steps = probeSteps(t, line)
			cache[line] = steps
		}
		for _, s := range steps {
			value := func(name string) (int64, bool) {
				if name == "" {
					return 0, true
				}
				v, ok := regs[name]
				return v, ok
			}
			switch s.kind {
			case 's':
				base, ok1 := value(s.base)
				index, ok2 := value(s.index)
				if !ok1 || !ok2 {
					return fmt.Sprintf("%q: store through an unknown address", line)
				}
				address := base + index + s.disp
				if address < lowest-probeInterval {
					return fmt.Sprintf("%q: store at %d, more than %d below %d", line, address, probeInterval, lowest)
				}
				if frame > form.unprobed && firstStore && address < 0 {
					firstStore = false
					if address < -form.first {
						return fmt.Sprintf("%q: first store at %d, below S1 %d", line, address, form.first)
					}
				}
				lowest = min(lowest, address)
				if s.update {
					regs[s.base] = address
					if s.base == sp && line[:4] != "push" {
						moves++
						movedAt = pc
					}
				}
			case 'm':
				base, ok1 := value(s.base)
				index, ok2 := value(s.index)
				if !ok1 || !ok2 {
					if s.dst == sp {
						return fmt.Sprintf("%q: SP from an unknown value", line)
					}
					delete(regs, s.dst)
					break
				}
				regs[s.dst] = base + index + s.disp
				if s.dst == sp {
					moves++
					movedAt = pc
				}
			case 'l':
				regs[s.dst] = s.disp
			case 'o':
				if v, ok := regs[s.dst]; ok {
					regs[s.dst] = v | s.disp
				}
			case 'u':
				delete(regs, s.dst)
			}
			if s.dst != "" && s.dst != sp {
				allowed := false
				for _, c := range form.clobbers {
					allowed = allowed || c == s.dst
				}
				if !allowed {
					return fmt.Sprintf("%q writes %s", line, s.dst)
				}
			}
			if regs[sp] < lowest-probeInterval {
				return fmt.Sprintf("%q: SP at %d, more than %d below %d", line, regs[sp], probeInterval, lowest)
			}
		}
	}
	if regs[sp] != -int64(frame) {
		return fmt.Sprintf("SP moved by %d", -regs[sp])
	}
	if form.goFrame != nil && frame != 0 {
		enter := machine.Instruction{Op: machine.OpFrameEnter, Imm: uint64(frame)}
		goFrame, err := form.goFrame([]machine.LocatedInstruction{{Instruction: enter}}, pc, frame)
		if err != nil {
			return fmt.Sprintf("GoFrame: %v", err)
		}
		if last := goFrame.SP[len(goFrame.SP)-1]; last.PC != movedAt || last.Delta != frame {
			return fmt.Sprintf("GoFrame says SP moved by %d at PC %d; it moves by %d at PC %d", last.Delta, last.PC, frame, movedAt)
		}
	}
	if frame > form.unprobed {
		if moves != 1 {
			return fmt.Sprintf("SP moved %d times", moves)
		}
		if lowest > -int64(frame) {
			return fmt.Sprintf("the frame's bottom is not touched: lowest store at %d", lowest)
		}
	}
	return ""
}

func x86Lines(mode int) func([]byte) ([]string, []int, error) {
	return func(code []byte) ([]string, []int, error) {
		var lines []string
		var sizes []int
		for len(code) > 0 {
			inst, err := x86asm.Decode(code, mode)
			if err != nil {
				return nil, nil, err
			}
			lines = append(lines, x86asm.IntelSyntax(inst, 0, nil))
			sizes = append(sizes, inst.Len)
			code = code[inst.Len:]
		}
		return lines, sizes, nil
	}
}

// wordLines decodes fixed 4-byte words, caching each word's text.
func wordLines(decode func([]byte) (string, error)) func([]byte) ([]string, []int, error) {
	cache := map[uint32]string{}
	return func(code []byte) ([]string, []int, error) {
		var lines []string
		var sizes []int
		for ; len(code) >= 4; code = code[4:] {
			word := binary.LittleEndian.Uint32(code)
			text, ok := cache[word]
			if !ok {
				var err error
				if text, err = decode(code[:4]); err != nil {
					return nil, nil, err
				}
				cache[word] = text
			}
			lines = append(lines, text)
			sizes = append(sizes, 4)
		}
		return lines, sizes, nil
	}
}

func ppc64Entry(flavor abi.Flavor) func(int) ([]byte, error) {
	profile, err := abi.NewPPC64Profile("ppc64le", flavor)
	if err != nil {
		panic(err)
	}
	emitter, err := ppc64.NewEmitter(profile, abi.StackPlatform)
	if err != nil {
		panic(err)
	}
	return func(frame int) ([]byte, error) {
		sequence, err := emitter.Expand(machine.Instruction{Op: machine.OpFrameEnter, Imm: uint64(frame)}, 0)
		if err != nil {
			return nil, err
		}
		var code []byte
		for _, ins := range sequence {
			word, err := ppc64.Encode(ins)
			if err != nil {
				return nil, err
			}
			code = binary.LittleEndian.AppendUint32(code, word)
		}
		return code, nil
	}
}

// i386Saved is the 386 saved-set entry (FrameEnterSaved) of the registers
// regs, whose pushes touch the 4·len(regs) bytes below the entry ESP.
func i386Saved(name, golden string, regs []backend.Register) frameEntryForm {
	saved := backend.NewRegisterSet(regs...)
	n := len(regs)
	return frameEntryForm{name: name, first: int64(probeInterval + 4*n), unprobed: probeInterval + 4*n, golden: golden, min: 4 * n,
		encode: func(frame int) ([]byte, error) {
			a := i386.NewByteAssembler(abi.StackPlatform)
			a.FrameEnterSaved(frame, 0, saved)
			return a.Bytes(), a.Err()
		}, decode: x86Lines(32)}
}

func frameEntryForms() []frameEntryForm {
	arm64Decode := wordLines(func(b []byte) (string, error) {
		inst, err := arm64asm.Decode(b)
		return arm64asm.GNUSyntax(inst), err
	})
	return []frameEntryForm{
		{name: "amd64", first: 4096, unprobed: 4096, golden: "ecdec87058dcbcdc1cc69342eb2c0b26486bae2432614a550a12c930d7951ab6",
			encode: func(frame int) ([]byte, error) {
				a := amd64.NewByteAssembler(abi.StackPlatform, 0)
				a.FrameEnter(frame)
				return a.Bytes(), a.Err()
			}, decode: x86Lines(64), goFrame: amd64.GoFrame},
		{name: "386", first: 4112, unprobed: 4112, golden: "c0de1b4326fd6693eb9d1d24dc35abceeb6d23fba200a1d222bcbbab9f373472", min: 16,
			encode: func(frame int) ([]byte, error) {
				a := i386.NewByteAssembler(abi.StackPlatform)
				a.FrameEnterArea(frame, 0)
				return a.Bytes(), a.Err()
			}, decode: x86Lines(32), goFrame: i386.GoFrame},
		i386Saved("386s0", "56c15f4f5a064ed2aaee686459a34a1800bcb3801ab7fc239ca9620b64ea606e", nil),
		i386Saved("386s1", "ad1f7cb69802029d8e271a2bea5fb09e7c85b389affd3c58969cd84e9577c339", []backend.Register{3}),
		i386Saved("386s3", "9d64e90c989b150b3d223f0b82421e9405fe2548b5106b249b91ac23e1adc892", []backend.Register{7, 3, 6}),
		{name: "arm64", first: 4080, unprobed: 4096, golden: "4745acd01df73628de742961348b11633bd7435f90b1cabfab66f2a4ed90fd08", clobbers: []string{"x17", "x29"},
			encode: func(frame int) ([]byte, error) {
				a := arm64.NewByteAssembler(abi.StackPlatform, 0)
				a.FrameEnter(frame)
				return a.Bytes(), a.Err()
			}, decode: arm64Decode, goFrame: arm64.GoFrame},
		{name: "arm64rec", first: 4080, unprobed: 4096, golden: "59664ef65a354aa481028ea3c2a10e017d82d2bed6faf5af1dd2572f6abcd445", clobbers: []string{"x17", "x29"}, min: 16,
			encode: func(frame int) ([]byte, error) {
				a := arm64.NewByteAssembler(abi.StackPlatform, 0)
				a.FrameRecordEnter(frame)
				return a.Bytes(), a.Err()
			}, decode: arm64Decode},
		{name: "riscv64", first: 2032, unprobed: 4096, golden: "ce6c462c885ebae149e1c7c709f50c2300476a02e4bdecfed6ae3b09ab2edac8", clobbers: []string{"x31"},
			encode: func(frame int) ([]byte, error) {
				a := riscv64.NewByteAssembler(abi.StackPlatform, 0)
				a.FrameEnter(frame)
				return a.Bytes(), a.Err()
			}, decode: wordLines(func(b []byte) (string, error) {
				inst, err := riscv64asm.Decode(b)
				return riscv64asm.GNUSyntax(inst), err
			}), goFrame: riscv64.GoFrame},
		{name: "loong64", first: 2032, unprobed: 4096, golden: "60bbf923b14e40d5903d97d42b2627fbe49027028fda1f47011290ed6b571026", clobbers: []string{"$t8"},
			encode: func(frame int) ([]byte, error) {
				a := loong64.NewByteAssembler(abi.StackPlatform, 0)
				a.FrameEnter(frame)
				return a.Bytes(), a.Err()
			}, decode: wordLines(func(b []byte) (string, error) {
				inst, err := loong64asm.Decode(b)
				return loong64asm.GNUSyntax(inst), err
			}), goFrame: loong64.GoFrame},
		{name: "ppc64c", first: 4096, unprobed: 4096, golden: "ba48104a9b87d437fa6b7ab1eefadfd3666fbdda537ecc60a462afc92784b739", clobbers: []string{"r11"}, min: 16,
			encode: ppc64Entry(abi.C), decode: wordLines(func(b []byte) (string, error) {
				inst, err := ppc64asm.Decode(b, binary.LittleEndian)
				return ppc64asm.GNUSyntax(inst, 0), err
			})},
		{name: "ppc64go", first: 4096, unprobed: 4096, golden: "5db73d36e800fcad9943919798661a7d9801a1a869a191e6206ce4f093400552", clobbers: []string{"r11", "r12"}, min: 16,
			encode: ppc64Entry(abi.Go), decode: wordLines(func(b []byte) (string, error) {
				inst, err := ppc64asm.Decode(b, binary.LittleEndian)
				return ppc64asm.GNUSyntax(inst, 0), err
			}), goFrame: ppc64.GoFrame},
	}
}

// TestFrameEntryProbes checks every frame-entry sequence, on six targets,
// in both arm64 and ppc64 layouts and in 386's saved-set forms, for every
// frame from 16 bytes (0, or the saved-set pushes, where the form takes it)
// to 1 MiB in steps of 16: decoded with golang.org/x/arch and simulated, no
// store and no SP value lands more than 4096 bytes below the lowest address
// touched so far, and above 4096 bytes the first store is within S1 of the
// entry SP, SP moves once and the frame's bottom is touched (probeCheck).
// Frames up to 4096 bytes (4112 on 386, whose pushes touch the first 16;
// 4096 plus the pushes in the saved-set forms) keep their bytes from before
// stack probes.
func TestFrameEntryProbes(t *testing.T) {
	for _, form := range frameEntryForms() {
		t.Run(form.name, func(t *testing.T) {
			sp := map[string]string{"amd64": "rsp", "386": "esp", "386s0": "esp", "386s1": "esp", "386s3": "esp", "arm64": "sp", "arm64rec": "sp", "riscv64": "x2", "loong64": "$sp", "ppc64c": "r1", "ppc64go": "r1"}[form.name]
			golden := sha256.New()
			cache := map[string][]probeStep{}
			for frame := form.min; frame <= 1<<20; frame += 16 {
				code, err := form.encode(frame)
				if err != nil {
					t.Fatalf("frame %d: %v", frame, err)
				}
				if frame <= form.unprobed {
					fmt.Fprintf(golden, "%s %d %s\n", form.name, frame, hex.EncodeToString(code))
				}
				lines, sizes, err := form.decode(code)
				if err != nil {
					t.Fatalf("frame %d: %x: %v", frame, code, err)
				}
				if problem := probeCheck(t, form, sp, frame, lines, sizes, cache); problem != "" {
					t.Fatalf("frame %d: %s\n%s", frame, problem, strings.Join(lines, "\n"))
				}
			}
			if got := hex.EncodeToString(golden.Sum(nil)); got != form.golden {
				t.Errorf("frames up to %d bytes changed: SHA-256 %s, want %s", form.unprobed, got, form.golden)
			}
		})
	}
}
