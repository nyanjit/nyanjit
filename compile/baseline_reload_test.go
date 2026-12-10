package compile_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unsafe"

	n "github.com/nyanjit/nyanjit"
	"github.com/nyanjit/nyanjit/backend/abi"
	"github.com/nyanjit/nyanjit/compile"
	"github.com/nyanjit/nyanjit/ir"
)

// reloadKinds are the shapes reloadProgram builds. Each computes x as the
// sum of the two words at p and p+8, stores it to a local of the frame and
// reads a local back. "ref" returns x itself (the store is the only access
// of the local); "reload" reads the slot just stored, which needs no load:
// x's register still holds it. The others change one thing between the
// store and the read, or in the read, so that it stays.
var reloadKinds = []string{"ref", "reload", "label", "join", "fence", "register", "width", "offset", "narrow"}

// reloadProgram builds f(p) of kind (see reloadKinds) as a program of
// pointer-width parameters.
func reloadProgram(kind string) *ir.SealedProgram {
	b := n.NewBuilder()
	p := b.ParamNative()
	x := b.Add(b.Load64(p), b.Load64(b.Add(p, b.ConstNative(8))))
	if kind == "offset" {
		d := n.StackData[[2]uint64](b)
		d.At("[0]").Store(x)
		b.Return(b.Add(d.At("[1]").Load(), b.Const(5)))
	} else {
		d := n.StackData[uint64](b)
		d.Store(x)
		switch kind {
		case "ref":
			b.Return(x)
		case "reload":
			b.Return(d.Load())
		case "label":
			// The read starts a block that a label begins.
			l := b.NewLabel()
			b.Jump(l)
			b.Bind(l)
			b.Return(d.Load())
		case "join":
			// The read follows a join: another path stores there too.
			l := b.NewLabel()
			b.Branch(b.IsZero(b.Load64(b.Add(p, b.ConstNative(16)))), l)
			d.Store(b.Load64(b.Add(p, b.ConstNative(24))))
			b.Bind(l)
			b.Return(d.Load())
		case "fence":
			b.Fence()
			b.Return(d.Load())
		case "register":
			// x lives on, so the read gets another register.
			b.Return(b.Add(d.Load(), x))
		case "width":
			b.Return(b.CastUnsigned(b.Load32(d.Addr()), 64))
		case "narrow":
			b.Return(b.CastUnsigned(b.Load8(d.Addr()), 64))
		}
	}
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// reloadFaultProgram stores x to p+16 and reads it back through a faulting
// access (OnFault): the read stays, with its fault table entry.
func reloadFaultProgram() *ir.SealedProgram {
	b := n.NewBuilder()
	p := b.ParamNative()
	x := b.Add(b.Load64(p), b.Load64(b.Add(p, b.ConstNative(8))))
	b.Store64(b.Add(p, b.ConstNative(16)), x)
	h := b.NewLabel()
	v := b.Load64(b.Add(p, b.ConstNative(16)))
	b.OnFault(h)
	b.Return(v)
	b.Bind(h)
	b.Return(b.Const(0))
	s, err := b.Finish()
	if err != nil {
		panic(err)
	}
	return s
}

// reloadLoads is the regexp of a load from the stack pointer, by
// target.
var reloadLoads = map[string]string{
	"arm64":   `ldr[bh]? [XW]\d+, \[SP, #\d+\]$`,
	"amd64":   `(?:R|E)\w+, \w+ ptr \[RSP(?: \+ \d+)?\]$`,
	"loong64": `ld\.[bhwd]u? r\d+, \d+\(r3\)$`,
	"riscv64": `l[bhwd]u? x\d+, \d+\(x2\)$`,
	"ppc64le": `l(?:d|wz|bz|hz) r\d+, \d+\(r1\)$`,
}

// TestBaselineReloadListing checks that the read of a local just stored
// from the register that holds the value emits nothing (the kinds' baseline
// is the number of stack loads of "ref": the frame's own restores), and
// that every read that differs in one respect stays: another path joins
// before it (a label), a fence lies between, the register differs, the
// width or the displacement differs. riscv64 allocates the read's register
// apart from x's here, so its "reload" keeps the read.
func TestBaselineReloadListing(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("StackData ties the programs to this process's pointer width; the targets listed here are 64-bit")
	}
	for arch, pattern := range reloadLoads {
		loads := map[string]int{}
		for _, kind := range reloadKinds {
			l, _ := displaceListing(t, arch, reloadProgram(kind))
			loads[kind] = displaceCount(l, pattern)
			t.Logf("%s/%s: %d stack loads", arch, kind, loads[kind])
			if arch == "riscv64" && kind == "width" {
				continue // reads the word byte by byte through a register
			}
			if kind != "ref" && kind != "reload" && loads[kind] <= loads["ref"] {
				t.Errorf("%s/%s: %d stack loads, want more than the %d of ref (the read is dropped):\n%s", arch, kind, loads[kind], loads["ref"], l)
			}
		}
		switch {
		case arch == "riscv64":
			if loads["reload"] != loads["ref"]+1 {
				t.Errorf("%s/reload: %d stack loads, want %d", arch, loads["reload"], loads["ref"]+1)
			}
		case loads["reload"] != loads["ref"]:
			l, _ := displaceListing(t, arch, reloadProgram("reload"))
			t.Errorf("%s/reload: %d stack loads, want the %d of ref:\n%s", arch, loads["reload"], loads["ref"], l)
		}
	}
}

// TestBaselineReloadFault checks that a faulting read (OnFault) of the
// address just stored keeps its load, which its fault table entry names.
func TestBaselineReloadFault(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("the programs use this process's pointer width; the targets listed here are 64-bit")
	}
	load := regexp.MustCompile(`\b(?:ldr|ld|ld\.d)\b|mov \w+, qword ptr`)
	for arch := range reloadLoads {
		f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 14}}
		u, err := lowerUnit(reloadFaultProgram(), compile.TargetSpec{Architecture: arch, Tier: compile.TierBaseline}, f)
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		l, err := u.Listing()
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		table, err := u.FaultTable()
		if err != nil || len(table.Entries) != 1 {
			t.Fatalf("%s: fault table %v (%v), want one entry:\n%s", arch, table.Entries, err, l)
		}
		var line string
		for _, s := range strings.Split(l, "\n") {
			s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ":"))
			if i := strings.IndexAny(s, " :"); i > 0 {
				if off, err := strconv.ParseInt(strings.TrimSuffix(s[:i], ":"), 16, 64); err == nil && int(off) == table.Entries[0].Start {
					line = s
				}
			}
		}
		if !load.MatchString(line) {
			t.Errorf("%s: the fault entry at %#x names %q, want a load:\n%s", arch, table.Entries[0].Start, line, l)
		}
	}
}
