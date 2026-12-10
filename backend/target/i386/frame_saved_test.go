package i386

import (
	"bufio"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/backend/machine"
	"golang.org/x/arch/x86/x86asm"
)

var savedNames = map[string]backend.Register{"EAX": 0, "ECX": 1, "EDX": 2, "EBX": 3, "ESP": 4, "EBP": 5, "ESI": 6, "EDI": 7}

// savedForm assembles one saved-set form on a byte and a text assembler.
func savedForm(t *testing.T, method string, frame, disp int, saved backend.RegisterSet) (*ByteAssembler, *TextAssembler) {
	t.Helper()
	e, x := NewByteAssembler(abi.StackPlatform), NewTextAssembler(abi.StackPlatform)
	switch method {
	case "FrameEnterSaved":
		e.FrameEnterSaved(frame, 0, saved)
		x.FrameEnterSaved(frame, 0, saved)
	case "FrameLeaveSaved":
		e.FrameLeaveSaved(frame, saved)
		x.FrameLeaveSaved(frame, saved)
	case "TailCallSaved":
		i := machine.Instruction{Op: machine.OpTailCall, Imm: uint64(frame), Disp: uint64(disp)}
		if err, xerr := e.TailCallSaved(i, saved), x.TailCallSaved(i, saved); err != e.Err() || xerr != x.Err() {
			t.Fatalf("%s: returned %v, %v; Err %v, %v", method, err, xerr, e.Err(), x.Err())
		}
	default:
		t.Fatalf("unknown method %q", method)
	}
	return e, x
}

// decodeSaved decodes code into Intel syntax with the text assembler's
// spelling normalized away: lower case, no spaces, hexadecimal numbers.
func decodeSaved(t *testing.T, code []byte) []string {
	t.Helper()
	var out []string
	for len(code) > 0 {
		inst, err := x86asm.Decode(code, 32)
		if err != nil {
			t.Fatalf("%x: %v", code, err)
		}
		out = append(out, normalizeSaved(x86asm.IntelSyntax(inst, 0, nil)))
		code = code[inst.Len:]
	}
	return out
}

var savedNumber = regexp.MustCompile(`\b[0-9]+\b|\b0x[0-9a-f]+\b`)

func normalizeSaved(line string) string {
	line = strings.ReplaceAll(strings.ToLower(line), " ", "")
	line = savedNumber.ReplaceAllStringFunc(line, func(s string) string {
		v, err := strconv.ParseUint(s, 0, 32)
		if err != nil {
			return s
		}
		return "0x" + strconv.FormatUint(v, 16)
	})
	line = savedNegative.ReplaceAllStringFunc(line, func(s string) string {
		// x86asm prints a negative disp32 unsigned.
		v, _ := strconv.ParseUint(s[3:len(s)-1], 16, 32)
		return "-0x" + strconv.FormatUint(uint64(-int64(int32(uint32(v)))), 16) + "]"
	})
	return strings.ReplaceAll(line, "+0x0]", "]")
}

var savedNegative = regexp.MustCompile(`\+0x[89a-f][0-9a-f]{7}\]`)

// textSaved splits a text assembler's output into instructions.
func textSaved(x *TextAssembler) []string {
	var out []string
	for _, line := range x.lines {
		for _, ins := range strings.Split(line, "; ") {
			out = append(out, normalizeSaved(ins))
		}
	}
	return out
}

// TestFrameSavedForms assembles the saved-set rows of FORMS.md, which
// TestDocumentedForms skips (they name methods, not opcodes): the byte
// count, the rejections, the instructions the constraints quote, and the
// text form against the decoded bytes.
func TestFrameSavedForms(t *testing.T) {
	file, err := os.Open("FORMS.md")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	example := regexp.MustCompile(`^(?:F|Imm)=(\d+)(?: Disp=(\d+))? \{([A-Z ]*)\}$`)
	quoted := regexp.MustCompile("`([^`]*)`")
	rows := 0
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		cells := strings.Split(scanner.Text(), "|")
		if len(cells) < 6 || !strings.HasPrefix(strings.TrimSpace(cells[1]), "`") || !strings.HasSuffix(strings.TrimSpace(cells[1]), "Saved`") {
			continue
		}
		rows++
		method := strings.Trim(strings.TrimSpace(cells[1]), "`")
		m := example.FindStringSubmatch(strings.Trim(strings.TrimSpace(cells[2]), "`"))
		if m == nil {
			t.Fatalf("FORMS.md:%d: example %q", line, cells[2])
		}
		frame, _ := strconv.Atoi(m[1])
		disp, _ := strconv.Atoi("0" + m[2])
		var regs []backend.Register
		for _, r := range strings.Fields(m[3]) {
			regs = append(regs, savedNames[r])
		}
		e, x := savedForm(t, method, frame, disp, backend.NewRegisterSet(regs...))
		size := strings.TrimSpace(cells[3])
		if size == "rejected" {
			if e.Err() == nil || x.Err() == nil || len(e.Bytes()) != 0 || len(x.lines) != 0 {
				t.Errorf("FORMS.md:%d: accepted: %x %q", line, e.Bytes(), x.Text())
			}
			continue
		}
		if e.Err() != nil || x.Err() != nil {
			t.Fatalf("FORMS.md:%d: %v, %v", line, e.Err(), x.Err())
		}
		if want, _ := strconv.Atoi(size); len(e.Bytes()) != want || len(x.Bytes()) != want {
			t.Errorf("FORMS.md:%d: %d bytes (text %d), want %d", line, len(e.Bytes()), len(x.Bytes()), want)
		}
		text := textSaved(x)
		if decoded := decodeSaved(t, e.Bytes()); strings.Join(decoded, ";") != strings.Join(text, ";") {
			t.Errorf("FORMS.md:%d: decoded %q, text %q", line, decoded, text)
		}
		for _, q := range quoted.FindAllStringSubmatch(cells[4], -1) {
			snippet := q[1]
			if strings.Contains(snippet, "imm32") || !regexp.MustCompile(`^(push|pop|add|sub|jmp|mov) `).MatchString(snippet) {
				continue
			}
			var want []string
			for _, ins := range strings.Split(snippet, "; ") {
				want = append(want, normalizeSaved(ins))
			}
			if !strings.Contains(";"+strings.Join(text, ";")+";", ";"+strings.Join(want, ";")+";") {
				t.Errorf("FORMS.md:%d: text %q lacks %q", line, text, snippet)
			}
		}
	}
	if rows < 14 {
		t.Fatalf("read %d saved-set rows from FORMS.md", rows)
	}
}

// TestFrameSaved checks every set of the four registers in two orders and
// frames around the probe and imm8 boundaries: the pushes in the fixed
// order, the pops in the reverse one, the leave and the tail call undoing
// the enter, the decoded bytes against the text, and FrameBytesSaved.
func TestFrameSaved(t *testing.T) {
	for mask := range 16 {
		var regs []backend.Register
		for k, r := range savedOrder {
			if mask&(1<<k) != 0 {
				regs = append(regs, r)
			}
		}
		n := len(regs)
		reversed := make([]backend.Register, n)
		for i, r := range regs {
			reversed[n-1-i] = r
		}
		for _, saved := range []backend.RegisterSet{backend.NewRegisterSet(regs...), backend.NewRegisterSet(reversed...)} {
			var pushes, pops []string
			for _, r := range regs {
				pushes = append(pushes, "push"+strings.ToLower(name(r)))
				pops = append([]string{"pop" + strings.ToLower(name(r))}, pops...)
			}
			for _, rest := range []int{0, 4, 124, 128, 4092, 4096, 4100, 8192, 1<<20 - 4*n} {
				frame := 4*n + rest
				enter, xe := savedForm(t, "FrameEnterSaved", frame, 0, saved)
				leave, xl := savedForm(t, "FrameLeaveSaved", frame, 0, saved)
				tail, xt := savedForm(t, "TailCallSaved", frame, 0, saved)
				if frame == 0 {
					if tail.Err() != nil || len(tail.Bytes()) != 2 {
						t.Errorf("tail {%v} 0: %v %x", regs, tail.Err(), tail.Bytes())
					}
					continue
				}
				for _, a := range []*ByteAssembler{enter, leave, tail} {
					if a.Err() != nil {
						t.Fatalf("{%v} %d: %v", regs, frame, a.Err())
					}
				}
				for _, c := range []struct {
					what string
					a    *ByteAssembler
					x    *TextAssembler
				}{{"enter", enter, xe}, {"leave", leave, xl}, {"tail", tail, xt}} {
					if got, want := decodeSaved(t, c.a.Bytes()), textSaved(c.x); strings.Join(got, ";") != strings.Join(want, ";") {
						t.Errorf("%s {%v} %d: decoded %q, text %q", c.what, regs, frame, got, want)
					}
				}
				got := decodeSaved(t, enter.Bytes())
				if strings.Join(got[:n], ";") != strings.Join(pushes, ";") {
					t.Errorf("enter {%v} %d: %q", regs, frame, got)
				}
				adjust := 0
				if rest != 0 {
					adjust = 1
					if last := got[len(got)-1]; last != "subesp,0x"+strconv.FormatInt(int64(rest), 16) {
						t.Errorf("enter {%v} %d: ends with %q", regs, frame, last)
					}
				}
				if probes := len(got) - n - adjust; probes != savedProbes(rest) || rest > probeInterval && probes != (rest+probeInterval-1)/probeInterval {
					t.Errorf("enter {%v} %d: %d probes", regs, frame, probes)
				}
				got = decodeSaved(t, leave.Bytes())
				if strings.Join(got[adjust:], ";") != strings.Join(pops, ";") || rest != 0 && got[0] != "addesp,0x"+strconv.FormatInt(int64(rest), 16) {
					t.Errorf("leave {%v} %d: %q", regs, frame, got)
				}
				if want := append(append([]byte(nil), leave.Bytes()...), 0xff, 0xe0); string(tail.Bytes()) != string(want) {
					t.Errorf("tail {%v} %d: %x, want %x", regs, frame, tail.Bytes(), want)
				}
				if n == 4 {
					// The four-register frame's bytes, without OpFrameEnter's
					// SUB ESP, 0.
					generic := NewByteAssembler(abi.StackPlatform)
					generic.FrameEnterArea(frame, 0)
					if rest != 0 && string(generic.Bytes()) != string(enter.Bytes()) {
						t.Errorf("{%v} %d: %x, FrameEnterArea %x", regs, frame, enter.Bytes(), generic.Bytes())
					}
				}
			}
			for _, frame := range []int{4*n - 4, 1<<20 + 4} {
				if frame < 0 {
					continue
				}
				for _, method := range []string{"FrameEnterSaved", "FrameLeaveSaved", "TailCallSaved"} {
					if e, x := savedForm(t, method, frame, 0, saved); e.Err() == nil || x.Err() == nil || len(e.Bytes()) != 0 || len(x.lines) != 0 {
						t.Errorf("%s {%v} %d: accepted %x", method, regs, frame, e.Bytes())
					}
				}
			}
			for _, slots := range []int{0, 1, 3, 4, 5, 9, 100} {
				for _, callArea := range []int{0, 4, 8, 20} {
					f := FrameBytesSaved(slots, false, callArea, saved)
					if f != 4*n+(4*slots+15)&^15 {
						t.Errorf("{%v} slots %d: %d bytes", regs, slots, f)
					}
					f = FrameBytesSaved(slots, true, callArea, saved)
					if (f+4)%16 != 0 || f < 4*n+4*slots+callArea || f >= 4*n+4*slots+callArea+16 {
						t.Errorf("{%v} slots %d call area %d: %d bytes", regs, slots, callArea, f)
					}
					if n == 4 {
						for _, call := range []bool{false, true} {
							if got, want := FrameBytesSaved(slots, call, callArea, saved), FrameBytesForCallArea(slots, call, callArea); got != want {
								t.Errorf("slots %d call %v area %d: %d, FrameBytesForCallArea %d", slots, call, callArea, got, want)
							}
						}
					}
				}
			}
		}
	}
	for _, saved := range []backend.RegisterSet{backend.NewRegisterSet(0), backend.NewRegisterSet(4), backend.NewRegisterSet(3, 3), backend.NewRegisterSet(3, 6, 7, 5, 3), backend.NewRegisterSet(backend.VectorRegister(3))} {
		if f := FrameBytesSaved(1, true, 0, saved); f != 0 {
			t.Errorf("FrameBytesSaved %v: %d", saved, f)
		}
		for _, method := range []string{"FrameEnterSaved", "FrameLeaveSaved", "TailCallSaved"} {
			if e, x := savedForm(t, method, 64, 0, saved); e.Err() == nil || x.Err() == nil || len(e.Bytes()) != 0 || len(x.lines) != 0 {
				t.Errorf("%s %v: accepted %x", method, saved, e.Bytes())
			}
		}
	}
	// Spill slots follow the enter's call area, incoming words its frame.
	for _, x := range []*TextAssembler{NewTextAssembler(abi.StackPlatform)} {
		x.FrameEnterSaved(12, 8, backend.NewRegisterSet(3, 5))
		x.Spill(0, 1)
		x.IncomingWord(1, 4)
		if want := "push EBX; push EBP; sub ESP, 4\nmov dword ptr [ESP + 12], EAX\nmov ECX, dword ptr [ESP + 16]\n"; x.Err() != nil || x.Text() != want {
			t.Errorf("slots: %v\n%s", x.Err(), x.Text())
		}
	}
}
