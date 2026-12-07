//go:build linux && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"encoding/binary"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/execution"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/backend/target/i386"
	"github.com/moriyoshi/nyanjit/backend/target/loong64"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"github.com/moriyoshi/nyanjit/backend/target/riscv64"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// Shape17 keeps integer and FP values live across an observable call. The
// ordinary trace/result oracles run too; the C entry additionally has a raw
// caller that observes callee-saved state before restoring the real host state.
func scenarioProgram17(seed int64, size int, env scenarioEnv) (*ir.SealedProgram, scenarioMeta, error) {
	m := scenarioMeta{Shape: 17, Seed: seed, Reach: map[string]int{}}
	b := n.NewBuilder()
	ctx := b.ParamNative()
	x, y, z, w, count := b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32), b.ParamBits(32)
	gp := make([]n.Value, 24+int(seed%5))
	fp := make([]n.Value, 20+int(seed%3))
	before := x
	for i := range gp {
		gp[i] = b.Add(b.Mul(x, b.ConstBits(32, uint64(3+2*i))), b.Xor(y, b.ConstBits(32, uint64(17+i))))
		before = b.Xor(before, gp[i])
	}
	fbase := b.FFromUnsigned(b.And(z, b.ConstBits(32, 65535)), 64)
	fsum := b.Float64(0)
	for i := range fp {
		fp[i] = b.FAdd(fbase, b.Float64(float64(i)+0.25))
		fsum = b.FAdd(fsum, fp[i])
	}
	before = b.Xor(before, b.FToUnsigned(fsum, 32))
	args := []n.Value{ctx, before, y, z, w, count}
	var got n.Value
	if env.goCall {
		got = b.CallGo(b.ConstNative(uintptr(env.targets[0])), args...)
	} else {
		target := b.Xor(ctx, b.ConstNative(uintptr(env.targets[0]^env.targets[0]^0x5555)))
		got = b.CallC(target, args...)
	}
	sum := b.CastUnsigned(got, 32)
	for _, v := range gp {
		sum = b.Add(sum, v)
	}
	fsum = b.Float64(0)
	for _, v := range fp {
		fsum = b.FAdd(fsum, v)
	}
	sum = b.Xor(sum, b.FToUnsigned(fsum, 32))
	b.Return(sum)
	p, err := b.Finish()
	if err != nil {
		return nil, m, err
	}
	m.Calls, m.LiveAcross = 1, len(gp)+len(fp)
	m.Instructions, m.Vars = len(p.Instructions()), len(p.Clone().Variables)
	m.Reach["live_gpr_at_call"], m.Reach["live_fpr_at_call"] = len(gp), len(fp)
	return p, m, nil
}

type scenarioCanaryRegister struct {
	name      string
	reg       backend.Register
	fp, fixed bool
}

type scenarioCanary struct {
	wrapper            *execution.Code
	target             *execution.Code
	registers          []scenarioCanaryRegister
	observed, expected []uintptr
}

// g is recorded rather than seeded: the Go runtime requires its actual value
// even while the C caller runs. ARM checks D8-D15, whose upper halves AAPCS64
// permits a callee to change. x86 SysV/cdecl preserve no FP registers.
func scenarioCanaryRegisters(arch string) []scenarioCanaryRegister {
	var out []scenarioCanaryRegister
	gp := func(prefix string, numbers []int, fixed int) {
		for _, i := range numbers {
			out = append(out, scenarioCanaryRegister{name: fmt.Sprintf("%s%d", prefix, i), reg: backend.Register(i), fixed: i == fixed})
		}
	}
	fp := func(prefix string, numbers []int) {
		for _, i := range numbers {
			out = append(out, scenarioCanaryRegister{name: fmt.Sprintf("%s%d", prefix, i), reg: backend.VectorRegister(uint8(i)), fp: true})
		}
	}
	seq := func(lo, hi int) []int {
		var x []int
		for i := lo; i <= hi; i++ {
			x = append(x, i)
		}
		return x
	}
	switch arch {
	case "arm64":
		gp("X", seq(19, 29), 28)
		fp("D", seq(8, 15))
	case "amd64":
		gp("R", []int{3, 5, 12, 13, 14, 15}, 14)
		names := []string{"RBX", "RBP", "R12", "R13", "R14", "R15"}
		for i := range out {
			out[i].name = names[i]
		}
	case "386":
		gp("R", []int{3, 6, 7, 5}, -1)
		names := []string{"EBX", "ESI", "EDI", "EBP"}
		for i := range out {
			out[i].name = names[i]
		}
	case "riscv64":
		gp("X", append([]int{8, 9}, seq(18, 27)...), 27)
		fp("F", append([]int{8, 9}, seq(18, 27)...))
	case "loong64":
		gp("R", seq(22, 31), 22)
		fp("F", seq(24, 31))
	case "ppc64le":
		gp("R", seq(14, 31), 30)
		fp("F", seq(14, 31))
	}
	return out
}

func newScenarioCanary(t *testing.T, target *execution.Code) (*scenarioCanary, error) {
	t.Helper()
	address, err := target.EntryAddress()
	if err != nil {
		return nil, err
	}
	c := &scenarioCanary{target: target, registers: scenarioCanaryRegisters(runtime.GOARCH)}
	c.observed = make([]uintptr, len(c.registers))
	c.expected = make([]uintptr, len(c.registers))
	for i, r := range c.registers {
		if r.fp {
			c.expected[i] = uintptr(uint64(0x3fe0000000000000) + uint64(i+1)*0x10000000000)
		} else {
			c.expected[i] = uintptr(uint64(0x5a000000) + uint64(i+1)*0x10101)
		}
	}
	body, frame, err := scenarioCanaryBytes(runtime.GOARCH, address, c.registers, c.observed, c.expected)
	if err != nil {
		return nil, err
	}
	// This small caller plus shape17 and its recorder stays below the foreign
	// boundary's 4KiB budget; the caller itself uses at most 512 bytes.
	_ = frame
	c.wrapper, err = execution.NewCode(body, execution.CodeOptions{ABI: abi.C, Foreign: true, Signature: canarySignature(), StackBytes: 4096}, nil)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (c *scenarioCanary) registerCounts() (gpr, fpr int) {
	for _, r := range c.registers {
		if r.fp {
			fpr++
		} else {
			gpr++
		}
	}
	return
}
func (c *scenarioCanary) close() {
	if c != nil && c.wrapper != nil {
		c.wrapper.Close()
	}
}
func (c *scenarioCanary) call(args []uintptr) (lo, hi uintptr, err error) {
	clear(c.observed)
	lo, hi, err = c.wrapper.CallPair(args...)
	runtime.KeepAlive(c.target)
	runtime.KeepAlive(c.observed)
	runtime.KeepAlive(c.expected)
	if err != nil {
		return
	}
	for i, r := range c.registers {
		if c.observed[i] != c.expected[i] {
			return lo, hi, fmt.Errorf("CANARY %s got%#x want%#x", r.name, c.observed[i], c.expected[i])
		}
	}
	return
}

// The independent caller uses the public instruction encoders directly. It
// never invokes compile.Lower, whose prologue/epilogue is what it observes.
func scenarioCanaryEncode(arch string, instructions []machine.Instruction) ([]byte, error) {
	if arch == "ppc64le" {
		profile, err := abi.NewPPC64Profile(arch, abi.C)
		if err != nil {
			return nil, err
		}
		emitter, err := ppc64.NewEmitter(profile, abi.StackPlatform)
		if err != nil {
			return nil, err
		}
		a := ppc64.NewByteAssembler()
		for _, ins := range instructions {
			expanded, err := emitter.Expand(ins, a.AssembledSize())
			if err != nil {
				return nil, err
			}
			for _, native := range expanded {
				if err := a.Visit(native); err != nil {
					return nil, err
				}
			}
		}
		return append([]byte(nil), a.Bytes()...), nil
	}
	var a interface {
		machine.Assembler
		Bytes() []byte
		Err() error
	}
	switch arch {
	case "arm64":
		a = arm64.NewByteAssembler(abi.StackPlatform, 0)
	case "amd64":
		a = amd64.NewByteAssembler(abi.StackPlatform, 0)
	case "386":
		a = i386.NewByteAssembler(abi.StackPlatform)
	case "riscv64":
		a = riscv64.NewByteAssembler(abi.StackPlatform, 0)
	case "loong64":
		a = loong64.NewByteAssembler(abi.StackPlatform, 0)
	default:
		return nil, fmt.Errorf("canary unsupported architecture %s", arch)
	}
	var prefix []byte
	for _, ins := range instructions {
		if arch == "arm64" && (ins.Op == machine.OpFrameEnter || ins.Op == machine.OpFrameLeave) {
			// A Go-style saved FP lies below SP and can be overwritten by a
			// non-leaf child. This foreign caller keeps both links inside its
			// own C frame, above the child's entire frame, instead.
			prefix = append(prefix, a.Bytes()...)
			a = arm64.NewByteAssembler(abi.StackPlatform, 0)
			frame := uint32(ins.Imm)
			words := []uint32{0xd10003ff | frame<<10, 0xf90003fd | ((frame-16)/8)<<10, 0xf90003fe | ((frame-8)/8)<<10}
			if ins.Op == machine.OpFrameLeave {
				words = []uint32{0xf94003fd | ((frame-16)/8)<<10, 0xf94003fe | ((frame-8)/8)<<10, 0x910003ff | frame<<10}
			}
			for _, word := range words {
				prefix = binary.LittleEndian.AppendUint32(prefix, word)
			}
			continue
		}
		a.SetPC(a.AssembledSize())
		if err := machine.Visit(ins, a); err != nil {
			return nil, err
		}
	}
	return append(prefix, a.Bytes()...), a.Err()
}

func scenarioCanaryBytes(arch string, entry uintptr, regs []scenarioCanaryRegister, observed, expected []uintptr) ([]byte, int, error) {
	word := 8
	if arch == "386" {
		word = 4
	}
	frame := ((len(regs)*word + 160 + 15) / 16) * 16
	if arch == "amd64" {
		frame += 8
	}
	if arch == "386" {
		frame += 12
	}
	var instructions []machine.Instruction
	emit := func(i machine.Instruction) { instructions = append(instructions, i) }
	emit(machine.Instruction{Op: machine.OpFrameEnter, Imm: uint64(frame), CallAreaBytes: func() int {
		if arch == "386" {
			return 24
		}
		return 0
	}()})
	// Save the real host state before installing distinct entry sentinels.
	for i, r := range regs {
		opcode := machine.OpSpill
		if r.fp {
			opcode = machine.OpFloatSpill
		}
		emit(machine.Instruction{Op: opcode, A: r.reg, Slot: i, Bits: 64})
	}
	var target, pointer, temp backend.Register
	switch arch {
	case "arm64":
		target, pointer, temp = 16, 16, 17
	case "amd64":
		target, pointer, temp = 11, 11, 10
	case "386":
		target, pointer, temp = 0, 1, 2
	case "riscv64":
		target, pointer, temp = 31, 31, 5
	case "loong64":
		target, pointer, temp = 20, 20, 12
	case "ppc64le":
		target, pointer, temp = 12, 12, 11
	}
	// Fixed g is compared with its real entry value, not an invalid pointer.
	for i, r := range regs {
		if !r.fixed {
			continue
		}
		emit(machine.Instruction{Op: machine.OpConst, A: pointer, Imm: uint64(uintptr(unsafe.Pointer(&expected[i])))})
		emit(machine.Instruction{Op: machine.OpStoreOffset, A: pointer, B: r.reg})
	}
	for i, r := range regs {
		if r.fixed {
			continue
		}
		dst := r.reg
		if r.fp {
			dst = temp
		}
		emit(machine.Instruction{Op: machine.OpConst, A: dst, Imm: uint64(expected[i])})
		if r.fp {
			emit(machine.Instruction{Op: machine.OpFloatMove, A: r.reg, B: temp, Bits: 64})
		}
	}
	if arch == "386" {
		for i := 0; i < 6; i++ {
			emit(machine.Instruction{Op: machine.OpLoadIncoming, A: target, Imm: uint64(4 + i*4)})
			// ESP is a valid memory base, but not a general allocated value.
			emit(machine.Instruction{Op: machine.OpStoreOffset, A: 4, B: target, Disp: uint64(i * 4)})
		}
	}
	emit(machine.Instruction{Op: machine.OpConst, A: target, Imm: uint64(entry)})
	emit(machine.Instruction{Op: machine.OpCallC})
	emit(machine.Instruction{Op: machine.OpConst, A: pointer, Imm: uint64(uintptr(unsafe.Pointer(&observed[0])))})
	for i, r := range regs {
		value := r.reg
		if r.fp {
			value = temp
			emit(machine.Instruction{Op: machine.OpFloatMove, A: temp, B: r.reg, Bits: 64})
		}
		emit(machine.Instruction{Op: machine.OpStoreOffset, A: pointer, B: value, Disp: uint64(i * word)})
	}
	for i, r := range regs {
		opcode := machine.OpReload
		if r.fp {
			opcode = machine.OpFloatReload
		}
		emit(machine.Instruction{Op: opcode, A: r.reg, Slot: i, Bits: 64})
	}
	emit(machine.Instruction{Op: machine.OpFrameLeave, Imm: uint64(frame)})
	emit(machine.Instruction{Op: machine.OpReturn})
	bytes, err := scenarioCanaryEncode(arch, instructions)
	return bytes, frame, err
}

func TestScenarioCanaryDetectsClobber(t *testing.T) {
	regs := scenarioCanaryRegisters(runtime.GOARCH)
	var probes []scenarioCanaryRegister
	for _, r := range regs {
		if !r.fixed && !r.fp {
			probes = append(probes, r)
			break
		}
	}
	for _, r := range regs {
		if r.fp {
			probes = append(probes, r)
			break
		}
	}
	for _, r := range probes {
		t.Run(r.name, func(t *testing.T) {
			var bad []machine.Instruction
			if r.fp {
				temp := backend.Register(16)
				switch runtime.GOARCH {
				case "riscv64":
					temp = 5
				case "loong64":
					temp = 12
				case "ppc64le":
					temp = 11
				}
				bad = append(bad, machine.Instruction{Op: machine.OpConst, A: temp, Imm: 0x3ff123456789abcd}, machine.Instruction{Op: machine.OpFloatMove, A: r.reg, B: temp, Bits: 64})
			} else {
				bad = append(bad, machine.Instruction{Op: machine.OpConst, A: r.reg, Imm: 0x12345678})
			}
			bad = append(bad, machine.Instruction{Op: machine.OpReturn})
			body, err := scenarioCanaryEncode(runtime.GOARCH, bad)
			if err != nil {
				t.Fatal(err)
			}
			code, err := execution.NewCode(body, execution.CodeOptions{ABI: abi.C, Signature: canarySignature()}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer code.Close()
			c, err := newScenarioCanary(t, code)
			if err != nil {
				t.Fatal(err)
			}
			defer c.close()
			_, _, err = c.call(make([]uintptr, 6))
			if err == nil {
				t.Fatal("canary accepted a corrupted callee-saved register")
			}
		})
	}
}

// Observe actual outer save/reload pairs of C-preserved registers, rather than
// inferring entry preservation merely from the IR's live-value count. This
// listing measurement is independent of the entry canary's runtime verdict.
func scenarioObserve17(arch string, unit *compile.Unit) (map[string]int, error) {
	listing, err := unit.Listing()
	if err != nil {
		return nil, err
	}
	regs := scenarioCanaryRegisters(arch)
	kinds := map[string]bool{}
	for _, r := range regs {
		kinds[strings.ToUpper(r.name)] = r.fp
	}
	type access struct {
		line     int
		location string
	}
	stores, loads := map[string]access{}, map[string]access{}
	calls := []int{}
	out := map[string]int{"frame-bytes": unit.Report().StackBytes()}
	listing = strings.ReplaceAll(listing, ";", "\n0000 ")
	for line, text := range strings.Split(listing, "\n") {
		fields := strings.Fields(strings.ToUpper(text))
		column := 1
		if arch == "386" && len(fields) > 0 && fields[0] != "0000" {
			// Ordinary 386 lines omit PCs; split records above have a
			// synthetic one. Selecting the column needs no extra allocation.
			column = 0
		}
		if len(fields) <= column {
			continue
		}
		ins := strings.Join(fields[column:], "")
		mnemonic := fields[column]
		call := strings.HasPrefix(mnemonic, "CALL") || mnemonic == "BLR" && arch == "arm64" || mnemonic == "BCTRL"
		if arch == "riscv64" {
			call = strings.HasPrefix(ins, "JALRX1,")
		}
		if arch == "loong64" {
			call = strings.HasPrefix(ins, "JIRLR1,")
		}
		if call {
			calls = append(calls, line)
		}
		if len(fields) <= column+1 {
			continue
		}
		operands := strings.Join(fields[column+1:], "")
		for _, size := range []string{"QWORDPTR", "DWORDPTR", "WORDPTR", "BYTEPTR"} {
			operands = strings.ReplaceAll(operands, size, "")
		}
		parts := strings.SplitN(operands, ",", 2)
		reg, location := "", ""
		store, load := false, false
		switch {
		case mnemonic == "PUSH":
			reg, location, store = operands, "PUSH", true
		case mnemonic == "POP":
			reg, location, load = operands, "PUSH", true
		case strings.HasPrefix(mnemonic, "MOV") && len(parts) == 2:
			if strings.HasPrefix(parts[0], "[") {
				location, reg, store = parts[0], parts[1], true
			} else if strings.HasPrefix(parts[1], "[") {
				reg, location, load = parts[0], parts[1], true
			}
		case len(parts) == 2:
			reg, location = parts[0], parts[1]
			switch mnemonic {
			case "STR", "STUR", "SD", "FSD", "ST.D", "FST.D", "STD", "STFD":
				store = true
			case "LDR", "LDUR", "LD", "FLD", "LD.D", "FLD.D", "LFD":
				load = true
			}
		}
		stack := location == "PUSH" || strings.Contains(location, "SP") || strings.Contains(location, "(X2)") && arch == "riscv64" || strings.Contains(location, "(R3)") && arch == "loong64" || strings.Contains(location, "(R1)") && arch == "ppc64le"
		if !stack || (!store && !load) {
			continue
		}
		fp, known := kinds[reg]
		if known {
			if store {
				if _, ok := stores[reg]; !ok {
					stores[reg] = access{line, location}
				}
			}
			if load {
				loads[reg] = access{line, location}
			}
		}
		class := "gpr"
		if fp || strings.HasPrefix(reg, "D") || strings.HasPrefix(reg, "F") || strings.HasPrefix(reg, "XMM") {
			class = "fpr"
		}
		if store {
			out["stack-store-"+class]++
		} else {
			out["stack-load-"+class]++
		}
	}
	if len(calls) > 0 {
		for reg, save := range stores {
			restore, ok := loads[reg]
			if !ok || save.location != restore.location || save.line >= calls[0] || restore.line <= calls[len(calls)-1] {
				continue
			}
			class := "gpr"
			if kinds[reg] {
				class = "fpr"
			}
			out["entry-save-restore-pairs-"+class]++
		}
	}
	return out, nil
}

// canarySignature is six native-word parameters and a 64-bit result.
func canarySignature() abi.Signature {
	sig := abi.Signature{Params: make([]abi.Word, 6), Results: []abi.Word{{Bits: 64}}}
	for i := range sig.Params {
		sig.Params[i] = abi.Word{Bits: uint8(strconv.IntSize)}
	}
	return sig
}
