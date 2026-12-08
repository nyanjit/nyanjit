package compile_test

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	n "github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/compile"
	"github.com/moriyoshi/nyanjit/ir"
)

// TestFrameTableLibgcc is the frame tables' L2 check: real unwinders walk
// nyanjit code with CIE/FDE bytes written from Unit.FrameTable.
//
// For each target and tier it lowers ContextExternal C functions
// f1(fp2, cbp, x), which calls fp2(cbp, x) through a pointer, and f2(cbp, x),
// which calls cbp(x), in several frame shapes: small, above 496 bytes, above
// 4,096 bytes (stack probes), with values live across the call
// (callee-saved registers), and with an early return laid out before the
// call (an inline epilogue). It writes their Template.Bytes as .byte data
// and an .eh_frame with one CIE and one FDE per unit (pc_begin `.4byte f -
// .`, a PC-relative relocation), links them with a C main whose callback cb
// calls libgcc's _Unwind_Backtrace and glibc's backtrace(), runs the
// executable and checks that both unwinders report cb's return address in
// f2, f2's in f1 and f1's in the C caller, each the address a probe
// function observed as its own return address at the same call site. It
// then plants faults into the rows before writing the FDE (the generated
// code never changes) and checks that L2 catches each one that is visible
// at a call site.
//
// glibc's backtrace() walks the ppc64le back chain rather than the FDEs, and
// on 386 falls back to the EBP chain where libgcc stops; _Unwind_Backtrace
// reads the tables on every target.
//
// It needs Docker, QEMU and sysroots, so it runs only with
// NYANJIT_FRAME_LIBGCC=1. The toolchains:
//   - arm64 on an arm64 host: the host's gcc, -static, run natively;
//   - amd64, loong64, ppc64le: the GCC 14 cross compilers in the
//     bao-ci-cross image, -static;
//   - 386: bao-ci-cross clang-19 and x86_64-linux-gnu-ld -m elf_i386,
//     dynamic against sysroot-i386 (libc6-dev and libgcc-s1 added);
//   - riscv64: bao-ci-cross clang-19, then a host ld.lld (or rust-lld),
//     dynamic against sysroot-riscv64 (libc6-dev and libgcc-s1 added).
//
// The executables run through the nyanjit-qemu skill's run.sh (QEMU 10 user
// mode, the sysroot as QEMU_LD_PREFIX; natively on the host's own arch). A
// target whose tools are missing is skipped with the reason. Settings:
//   - NYANJIT_FRAME_LIBGCC_ARCHS: a comma-separated subset of the six;
//   - NYANJIT_FRAME_LIBGCC_TMP: the scratch directory holding the sysroots
//     and QEMU (default: the nearest .agents-workspace/tmp above the working
//     directory); the build directory is made under it and removed unless
//     NYANJIT_FRAME_LIBGCC_KEEP=1;
//   - NYANJIT_FRAME_LIBGCC_LLD: the riscv64 linker;
//   - NYANJIT_FRAME_LIBGCC_BUILD_CPUS (default 6-11) and
//     NYANJIT_FRAME_LIBGCC_DOCKER_CPUS (default 14-17) pin the builds;
//     NYANJIT_CPUS (default here 12-17) pins the runs;
//   - NYANJIT_FRAME_LIBGCC_VERBOSE=1 logs listings, rows and outputs.
//
// Planted faults, each applied to one shape's units in its own executable:
//   - cfa: f2's CFA offset 16 bytes off wherever SP has moved;
//   - ra-missing: f2's return address save dropped from every row;
//   - epilogue: the row that reopens the frame after an inline epilogue's
//     return deleted, in f1 and f2 (shapes with an early return only);
//   - Resume's Undefined row is not planted: L2 sees frames only at call
//     sites, and no call follows a Resume's stack switch (L1 covers it).
//
// A fault is call-site visible when it changes the state at a unit's
// return address minus one, where the unwinders look the caller up; such a
// fault must be caught (a chain mismatch, a missing chain or a failed run).
// An invisible one is only logged.
func TestFrameTableLibgcc(t *testing.T) {
	if os.Getenv("NYANJIT_FRAME_LIBGCC") != "1" {
		t.Skip("set NYANJIT_FRAME_LIBGCC=1 to run the libgcc unwinding check (needs Docker, QEMU and sysroots)")
	}
	env, err := newLibgccEnv()
	if err != nil {
		t.Skip(err)
	}
	if os.Getenv("NYANJIT_FRAME_LIBGCC_KEEP") != "1" {
		t.Cleanup(func() { os.RemoveAll(env.out) })
	} else {
		t.Logf("build directory %s", env.out)
	}
	archs := []string{"amd64", "386", "arm64", "riscv64", "loong64", "ppc64le"}
	if s := os.Getenv("NYANJIT_FRAME_LIBGCC_ARCHS"); s != "" {
		archs = strings.Split(s, ",")
	}
	for _, arch := range archs {
		t.Run(arch, func(t *testing.T) {
			if reason := env.missing(arch); reason != "" {
				t.Skip(reason)
			}
			libgccArch(t, env, arch)
		})
	}
}

// libgccShape is one frame shape of f1 and f2.
type libgccShape struct {
	name  string
	live  int  // values live across the call
	area  int  // bytes of stack data live across the call (0, 640 or 4800)
	early bool // an early return laid out before the call
	x     uint64
}

var libgccShapes = []libgccShape{
	{name: "small", x: 0x11},
	{name: "early", live: 1, early: true, x: 0x99},
	{name: "saved", live: 10, early: true, x: 0x2345},
	{name: "mid", live: 3, area: 640, x: 0x77},
	{name: "large", live: 3, area: 4800, early: true, x: 0x1234567},
}

var libgccFaults = []string{"cfa", "ra-missing", "epilogue"}

// libgccTarget is a target's DWARF entry state and toolchain.
type libgccTarget struct {
	cfaRegister  uint16
	entryOffset  int  // the CFA at entry: SP plus this
	raAtEntry    bool // amd64 and 386: the return address is at CFA-word
	word         int
	returnColumn uint16
}

var libgccTargets = map[string]libgccTarget{
	"amd64":   {cfaRegister: 7, entryOffset: 8, raAtEntry: true, word: 8, returnColumn: 16},
	"386":     {cfaRegister: 4, entryOffset: 4, raAtEntry: true, word: 4, returnColumn: 8},
	"arm64":   {cfaRegister: 31, word: 8, returnColumn: 30},
	"riscv64": {cfaRegister: 2, word: 8, returnColumn: 1},
	"loong64": {cfaRegister: 3, word: 8, returnColumn: 1},
	"ppc64le": {cfaRegister: 1, word: 8, returnColumn: 65},
}

// libgccEnv holds the tools the check needs.
type libgccEnv struct {
	tmp, out, runner, lld          string
	buildCPUs, dockerCPUs, runCPUs string
	dockerOK, verbose              bool
}

func newLibgccEnv() (*libgccEnv, error) {
	wd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	e := &libgccEnv{
		tmp:        os.Getenv("NYANJIT_FRAME_LIBGCC_TMP"),
		lld:        os.Getenv("NYANJIT_FRAME_LIBGCC_LLD"),
		buildCPUs:  libgccSetting("NYANJIT_FRAME_LIBGCC_BUILD_CPUS", "6-11"),
		dockerCPUs: libgccSetting("NYANJIT_FRAME_LIBGCC_DOCKER_CPUS", "14-17"),
		runCPUs:    libgccSetting("NYANJIT_CPUS", "12-17"),
		verbose:    os.Getenv("NYANJIT_FRAME_LIBGCC_VERBOSE") == "1",
	}
	for dir := wd; ; dir = filepath.Dir(dir) {
		if e.tmp == "" && libgccIsDir(filepath.Join(dir, ".agents-workspace", "tmp")) {
			e.tmp = filepath.Join(dir, ".agents-workspace", "tmp")
		}
		if run := filepath.Join(dir, ".agents", "skills", "nyanjit-qemu", "run.sh"); e.runner == "" && libgccIsFile(run) {
			e.runner = run
		}
		if filepath.Dir(dir) == dir {
			break
		}
	}
	if e.tmp == "" {
		return nil, errors.New("no .agents-workspace/tmp above the working directory (set NYANJIT_FRAME_LIBGCC_TMP)")
	}
	if e.runner == "" {
		return nil, errors.New("no .agents/skills/nyanjit-qemu/run.sh above the working directory")
	}
	if e.lld == "" {
		if p, err := exec.LookPath("ld.lld"); err == nil {
			e.lld = p
		} else if home, err := os.UserHomeDir(); err == nil {
			e.lld = filepath.Join(home, ".rustup/toolchains/stable-aarch64-unknown-linux-gnu/lib/rustlib/aarch64-unknown-linux-gnu/bin/rust-lld")
		}
	}
	if _, err := exec.LookPath("docker"); err == nil {
		e.dockerOK = exec.Command("docker", "image", "inspect", "--format", "{{.Id}}", "bao-ci-cross").Run() == nil
	}
	if e.out, err = os.MkdirTemp(e.tmp, "frame-libgcc-"); err != nil {
		return nil, err
	}
	return e, nil
}

func libgccSetting(name, fallback string) string {
	if s := os.Getenv(name); s != "" {
		return s
	}
	return fallback
}

func libgccIsDir(p string) bool  { s, err := os.Stat(p); return err == nil && s.IsDir() }
func libgccIsFile(p string) bool { s, err := os.Stat(p); return err == nil && !s.IsDir() }

func (e *libgccEnv) sysroot(arch string) string {
	switch arch {
	case "amd64":
		return filepath.Join(e.tmp, "todo-continue-20261106/sysroot-amd64")
	case "386":
		return filepath.Join(e.tmp, "todo-continue-20261106/sysroot-i386")
	case "riscv64":
		return filepath.Join(e.tmp, "stream-flagmask-20261106/sysroot-riscv64")
	case "loong64":
		return filepath.Join(e.tmp, "todo-third-20261106/sysroot-loong64")
	case "ppc64le":
		return filepath.Join(e.tmp, "todo-third-20261106/sysroot-ppc64el")
	}
	return ""
}

func (e *libgccEnv) qemuBin() string {
	return filepath.Join(e.tmp, "review-staged-20261106/qemu10/usr/bin")
}

// libgccTriple is the multiarch directory of the 386 and riscv64 sysroots.
var libgccTriple = map[string]string{"386": "i386-linux-gnu", "riscv64": "riscv64-linux-gnu"}

// missing names what arch lacks, or returns "".
func (e *libgccEnv) missing(arch string) string {
	if _, ok := libgccTargets[arch]; !ok {
		return "unknown arch " + arch
	}
	if arch == runtime.GOARCH {
		if arch != "arm64" {
			return "a native build is set up for arm64 hosts only"
		}
		if _, err := exec.LookPath("gcc"); err != nil {
			return "no host gcc"
		}
		return ""
	}
	if !e.dockerOK {
		return "no docker or no bao-ci-cross image"
	}
	qemu := map[string]string{"amd64": "qemu-x86_64", "386": "qemu-i386", "arm64": "qemu-aarch64", "riscv64": "qemu-riscv64", "loong64": "qemu-loongarch64", "ppc64le": "qemu-ppc64le"}[arch]
	if !libgccIsFile(filepath.Join(e.qemuBin(), qemu)) {
		return "no " + filepath.Join(e.qemuBin(), qemu)
	}
	if sr := e.sysroot(arch); sr == "" || !libgccIsDir(sr) {
		return "no sysroot for " + arch
	}
	if triple := libgccTriple[arch]; triple != "" {
		lib := filepath.Join(e.sysroot(arch), "usr/lib", triple)
		for _, f := range []string{"crt1.o", "libc.so", "libgcc_s.so.1"} {
			if !libgccIsFile(filepath.Join(lib, f)) {
				return "sysroot lacks " + filepath.Join(lib, f) + " (libc6-dev and libgcc-s1)"
			}
		}
	}
	if arch == "riscv64" && !libgccIsFile(e.lld) {
		return "no riscv64 linker (set NYANJIT_FRAME_LIBGCC_LLD to an ld.lld)"
	}
	return ""
}

// libgccUnit is one lowered function: its code and table.
type libgccUnit struct {
	name    string
	code    []byte
	table   compile.FrameTable
	listing string
}

// libgccExe is one executable to build: a tier, and a fault planted in one
// shape ("" for none).
type libgccExe struct {
	name, tier, fault, shape string
	units                    []libgccUnit // f1 and f2 per shape, the mutated ones mutated
	mutated                  map[string]compile.FrameTable
}

func libgccArch(t *testing.T, env *libgccEnv, arch string) {
	tg := libgccTargets[arch]
	dir := filepath.Join(env.out, arch)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var exes []*libgccExe
	planted := map[string]bool{}
	for _, tier := range []compile.Tier{compile.TierBaseline, compile.TierOptimized} {
		tierName := map[compile.Tier]string{compile.TierBaseline: "baseline", compile.TierOptimized: "optimized"}[tier]
		units := libgccLower(t, arch, tier, tierName, env.verbose)
		exes = append(exes, &libgccExe{name: tierName, tier: tierName, units: units})
		for _, fault := range libgccFaults {
			for _, shape := range libgccShapes {
				mutated := map[string]compile.FrameTable{}
				var faulty []libgccUnit
				for _, u := range units {
					if ft, ok := libgccPlant(fault, shape, u, tg); ok {
						mutated[u.name] = u.table
						u.table = ft
					}
					faulty = append(faulty, u)
				}
				if len(mutated) == 0 {
					continue
				}
				exes = append(exes, &libgccExe{name: tierName + "-" + fault + "-" + shape.name, tier: tierName, fault: fault, shape: shape.name, units: faulty, mutated: mutated})
				planted[tierName+" "+fault] = true
			}
		}
		for _, fault := range libgccFaults {
			if !planted[tierName+" "+fault] {
				t.Logf("%s: no shape gives fault %s a place to go (no call after an inline epilogue)", tierName, fault)
			}
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "main.c"), []byte(libgccMainC()), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, x := range exes {
		s, err := libgccAssembly(arch, x.units)
		if err != nil {
			t.Fatalf("%s: %v", x.name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "f-"+x.name+".S"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names := make([]string, len(exes))
	for k, x := range exes {
		names[k] = x.name
	}
	if out, err := env.build(arch, dir, names); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, x := range exes {
		out, runErr := env.run(arch, filepath.Join(dir, "probe-"+x.name))
		if env.verbose {
			t.Logf("%s %s output (err %v):\n%s", arch, x.name, runErr, out)
		}
		chains := libgccParse(out)
		if x.fault == "" {
			if runErr != nil {
				t.Errorf("%s: run failed: %v\n%s", x.name, runErr, out)
			}
			for _, shape := range libgccShapes {
				if why := libgccCheck(chains, shape, tg.word, x.units); why != "" {
					t.Errorf("%s %s: %s\n%s", x.name, shape.name, why, out)
				}
			}
			if !t.Failed() {
				t.Logf("%s: both unwinders walk cb -> f2 -> f1 -> C in all %d shapes", x.name, len(libgccShapes))
			}
			continue
		}
		var shape libgccShape
		for _, s := range libgccShapes {
			if s.name == x.shape {
				shape = s
			}
		}
		visible := libgccVisible(chains[shape.name], x)
		why := libgccCheck(chains, shape, tg.word, x.units)
		if runErr != nil {
			why = fmt.Sprintf("run failed (%v); %s", runErr, why)
		}
		switch {
		case visible != "" && why == "":
			t.Errorf("%s: fault visible at a call site (%s) but not caught:\n%s", x.name, visible, out)
		case visible != "":
			t.Logf("%s: caught (%s): %s", x.name, visible, libgccFirstLine(why))
		case why != "":
			t.Logf("%s: not call-site visible, caught anyway: %s", x.name, libgccFirstLine(why))
		default:
			t.Logf("%s: not call-site visible, not caught", x.name)
		}
	}
}

func libgccFirstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// libgccLower lowers f1 and f2 of every shape for arch at tier.
func libgccLower(t *testing.T, arch string, tier compile.Tier, tierName string, verbose bool) []libgccUnit {
	t.Helper()
	tg := libgccTargets[arch]
	target, err := compile.NewTarget(compile.TargetSpec{Architecture: arch, Tier: tier})
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{ABI: abi.C, Context: compile.ContextExternal, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 1 << 16}}
	var units []libgccUnit
	for _, shape := range libgccShapes {
		for _, first := range []bool{true, false} {
			name := "f2_" + shape.name
			if first {
				name = "f1_" + shape.name
			}
			b := n.NewBuilder()
			libgccBuild(b, uint8(8*tg.word), shape, first)
			p, err := b.Finish()
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			u, err := compile.Lower(target, p, f)
			if err != nil {
				t.Fatalf("%s %s: %v", tierName, name, err)
			}
			listing, _ := u.Listing()
			frame := u.Report().StackBytes()
			if shape.area > 4096 && frame <= 4096 || shape.area > 496 && frame <= 496 {
				t.Fatalf("%s %s: frame %d bytes, want one above %d", tierName, name, frame, min(shape.area, 4096))
			}
			tmpl, err := u.Template()
			if err != nil {
				t.Fatalf("%s %s: %v", tierName, name, err)
			}
			code, err := tmpl.Bytes(nil)
			if err != nil {
				t.Fatalf("%s %s: %v", tierName, name, err)
			}
			ft, err := u.FrameTable()
			if err != nil {
				t.Fatalf("%s %s: FrameTable: %v", tierName, name, err)
			}
			if verbose {
				t.Logf("%s %s: frame %d\n%s\n%s", tierName, name, frame, listing, libgccRows(ft))
			}
			if err := libgccCheckTable(ft, tg, len(code)); err != nil {
				t.Fatalf("%s %s: %v\n%s\n%s", tierName, name, err, listing, libgccRows(ft))
			}
			if shape.live >= 10 && !slices.ContainsFunc(libgccAllSaves(ft), func(r uint16) bool { return r != tg.returnColumn }) {
				t.Fatalf("%s %s: %d values live across the call but no callee-saved register saved:\n%s\n%s", tierName, name, shape.live, listing, libgccRows(ft))
			}
			units = append(units, libgccUnit{name: name, code: code, table: ft, listing: listing})
		}
	}
	return units
}

// libgccBuild builds f1(fp2, cbp, x) = fp2(cbp, x) + live + area + 1 or
// f2(cbp, x) = cbp(x) + live + area + 2, pw-bit words, after an early
// return of 7 for x == 0 when shape.early.
func libgccBuild(b *n.Builder, pw uint8, shape libgccShape, first bool) {
	target := b.ParamBits(pw)
	var cbp n.Value
	if first {
		cbp = b.ParamBits(pw)
	}
	x := b.ParamBits(pw)
	b.Results(abi.Word{Bits: pw})
	if shape.early {
		work := b.NewLabel()
		b.Branch(b.CompareImmediate(x, ir.BranchNotEqual, 0), work)
		b.Return(b.ConstBits(pw, 7))
		b.Bind(work)
	}
	live, useArea := libgccLive(shape, pw)
	vs := make([]n.Value, live)
	for k := range vs {
		vs[k] = b.Xor(x, b.ConstBits(pw, libgccConst(k)))
	}
	var area n.Data
	last := ""
	if useArea {
		area, last = libgccArea(b, pw, shape.area)
		area.At("[0]").Store(x)
		area.At(last).Store(x)
	}
	if pw < 64 {
		target = b.CastUnsigned(target, 64)
	}
	word := abi.Word{Bits: pw}
	sig := abi.Signature{Params: []abi.Word{word}, Results: []abi.Word{word}}
	args := []n.Value{x}
	if first {
		sig.Params = []abi.Word{word, word}
		args = []n.Value{cbp, x}
	}
	s := b.Call(abi.C, target, sig, args...)[0]
	for _, v := range vs {
		s = b.Add(s, v)
	}
	if useArea {
		s = b.Add(s, area.At(last).Load())
	}
	add := uint64(2)
	if first {
		add = 1
	}
	b.Return(b.Add(s, b.ConstBits(pw, add)))
}

func libgccConst(k int) uint64 { return uint64(k)*0x9e37 + 1 }

// libgccLive is the count of values shape keeps live across the call, and
// whether it uses stack data. Stack data addresses are the emitting
// process's pointer width, so on 386 the frame grows through as many more
// live 32-bit values instead.
func libgccLive(shape libgccShape, pw uint8) (int, bool) {
	if pw == 32 && shape.area > 0 {
		return shape.live + shape.area/4, false
	}
	return shape.live, shape.area > 0
}

// libgccArea declares bytes of stack data of pw-bit words and returns it
// with the path of its last element.
func libgccArea(b *n.Builder, pw uint8, bytes int) (n.Data, string) {
	switch {
	case pw == 64 && bytes == 640:
		return n.StackData[[80]uint64](b), "[79]"
	case pw == 64 && bytes == 4800:
		return n.StackData[[600]uint64](b), "[599]"
	case pw == 32 && bytes == 640:
		return n.StackData[[160]uint32](b), "[159]"
	case pw == 32 && bytes == 4800:
		return n.StackData[[1200]uint32](b), "[1199]"
	}
	panic("libgccArea: unsupported size")
}

// libgccWant is the result of f1_shape(f2_shape, cb, x), cb(x) = 3x.
func libgccWant(shape libgccShape, word int) uint64 {
	x := shape.x
	r := 3 * x
	live, useArea := libgccLive(shape, uint8(8*word))
	for _, add := range []uint64{2, 1} {
		for k := range live {
			r += x ^ libgccConst(k)
		}
		if useArea {
			r += x
		}
		r += add
	}
	if word == 4 {
		r &= 0xffffffff
	}
	return r
}

// libgccCheckTable checks the table's form: rows from 0 in order within
// the code, the entry state first, the target's return column.
func libgccCheckTable(ft compile.FrameTable, tg libgccTarget, size int) error {
	if ft.ReturnColumn != tg.returnColumn {
		return fmt.Errorf("return column %d, want %d", ft.ReturnColumn, tg.returnColumn)
	}
	if ft.CodeBytes <= 0 || ft.CodeBytes > size {
		return fmt.Errorf("CodeBytes %d outside the %d bytes of code", ft.CodeBytes, size)
	}
	if len(ft.Rows) == 0 || ft.Rows[0].Offset != 0 {
		return errors.New("no row at offset 0")
	}
	if !libgccSameState(ft.Rows[0], libgccEntry(tg)) {
		return fmt.Errorf("first row %s, want the entry state %s", libgccRow(ft.Rows[0]), libgccRow(libgccEntry(tg)))
	}
	for k := 1; k < len(ft.Rows); k++ {
		if ft.Rows[k].Offset <= ft.Rows[k-1].Offset || ft.Rows[k].Offset >= ft.CodeBytes {
			return fmt.Errorf("row %d at offset %#x out of order or past the code", k, ft.Rows[k].Offset)
		}
	}
	return nil
}

func libgccEntry(tg libgccTarget) compile.FrameRow {
	r := compile.FrameRow{CFARegister: tg.cfaRegister, CFAOffset: tg.entryOffset}
	if tg.raAtEntry {
		r.Saved = []compile.FrameSave{{Register: tg.returnColumn, Offset: -tg.word}}
	}
	return r
}

func libgccSameState(a, b compile.FrameRow) bool {
	return a.Undefined == b.Undefined && a.CFARegister == b.CFARegister && a.CFAOffset == b.CFAOffset && slices.Equal(a.Saved, b.Saved)
}

func libgccAllSaves(ft compile.FrameTable) []uint16 {
	var regs []uint16
	for _, r := range ft.Rows {
		for _, s := range r.Saved {
			if !slices.Contains(regs, s.Register) {
				regs = append(regs, s.Register)
			}
		}
	}
	return regs
}

func libgccRow(r compile.FrameRow) string {
	if r.Undefined {
		return fmt.Sprintf("%#x undefined", r.Offset)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%#x cfa=r%d%+d", r.Offset, r.CFARegister, r.CFAOffset)
	for _, s := range r.Saved {
		fmt.Fprintf(&b, " r%d@cfa%+d", s.Register, s.Offset)
	}
	return b.String()
}

func libgccRows(ft compile.FrameTable) string {
	var b strings.Builder
	fmt.Fprintf(&b, "code %#x bytes, return column %d\n", ft.CodeBytes, ft.ReturnColumn)
	for _, r := range ft.Rows {
		b.WriteString(libgccRow(r) + "\n")
	}
	return b.String()
}

// libgccStateAt is the row in force at offset.
func libgccStateAt(ft compile.FrameTable, offset int) compile.FrameRow {
	var row compile.FrameRow
	for _, r := range ft.Rows {
		if r.Offset > offset {
			break
		}
		row = r
	}
	return row
}

// libgccPlant returns u's table with fault planted, if fault applies to u
// in shape.
func libgccPlant(fault string, shape libgccShape, u libgccUnit, tg libgccTarget) (compile.FrameTable, bool) {
	if !strings.HasSuffix(u.name, "_"+shape.name) {
		return compile.FrameTable{}, false
	}
	ft := u.table
	rows := make([]compile.FrameRow, len(ft.Rows))
	for k, r := range ft.Rows {
		r.Saved = slices.Clone(r.Saved)
		rows[k] = r
	}
	entry := ft.Rows[0]
	changed := false
	switch fault {
	case "cfa":
		if !strings.HasPrefix(u.name, "f2_") {
			return ft, false
		}
		for k := range rows {
			if !rows[k].Undefined && rows[k].CFAOffset != entry.CFAOffset {
				rows[k].CFAOffset += 16
				changed = true
			}
		}
	case "ra-missing":
		if !strings.HasPrefix(u.name, "f2_") {
			return ft, false
		}
		for k := range rows {
			before := len(rows[k].Saved)
			rows[k].Saved = slices.DeleteFunc(rows[k].Saved, func(s compile.FrameSave) bool { return s.Register == ft.ReturnColumn })
			changed = changed || len(rows[k].Saved) != before
		}
	case "epilogue":
		if !shape.early {
			return ft, false
		}
		opened := false
		for k := 1; k < len(rows); k++ {
			if !libgccSameState(rows[k-1], entry) {
				opened = true
				continue
			}
			if opened && rows[k-1].Offset != 0 && !libgccSameState(rows[k], entry) && !rows[k].Undefined {
				rows = slices.Delete(rows, k, k+1)
				changed = true
				break
			}
		}
	}
	if !changed {
		return ft, false
	}
	// Merge rows that now repeat their predecessor.
	merged := rows[:1]
	for _, r := range rows[1:] {
		prev := merged[len(merged)-1]
		if libgccSameState(prev, r) {
			continue
		}
		merged = append(merged, r)
	}
	ft.Rows = merged
	return ft, true
}

// libgccVisible says whether x's fault changes a mutated unit's state at
// its call site (its return address minus one), or returns "".
func libgccVisible(c *libgccChain, x *libgccExe) string {
	if c == nil {
		return ""
	}
	var parts []string
	for name, orig := range x.mutated {
		ra, base := c.raF1, c.syms["f1"]
		if strings.HasPrefix(name, "f2_") {
			ra, base = c.ra0, c.syms["f2"]
		}
		if ra == 0 || base == 0 || ra <= base {
			continue
		}
		at := int(ra-base) - 1
		var mutated compile.FrameTable
		for _, u := range x.units {
			if u.name == name {
				mutated = u.table
			}
		}
		was, now := libgccStateAt(orig, at), libgccStateAt(mutated, at)
		if !libgccSameState(was, now) {
			parts = append(parts, fmt.Sprintf("%s at %#x: %s, was %s", name, at, libgccRow(now), libgccRow(was)))
		}
	}
	slices.Sort(parts)
	return strings.Join(parts, "; ")
}

// libgccChain is what main printed for one shape.
type libgccChain struct {
	syms                    map[string]uint64 // f1, f2
	raRun, raF1, ra0        uint64
	unwind, backtrace       []uint64
	result                  uint64
	haveResult, haveUnwinds bool
}

func libgccParse(out string) map[string]*libgccChain {
	chains := map[string]*libgccChain{}
	get := func(name string) *libgccChain {
		c := chains[name]
		if c == nil {
			c = &libgccChain{syms: map[string]uint64{}}
			chains[name] = c
		}
		return c
	}
	num := func(s string) uint64 {
		v, _ := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
		return v
	}
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) < 3 {
			continue
		}
		c := get(f[1])
		switch {
		case f[0] == "sym" && len(f) == 4:
			c.syms[f[2]] = num(f[3])
		case f[0] == "chain" && len(f) == 4:
			c.raRun, c.raF1 = num(f[2]), num(f[3])
		case f[0] == "ra0":
			c.ra0 = num(f[2])
		case f[0] == "unwind" || f[0] == "backtrace":
			var pcs []uint64
			for _, s := range f[3:] {
				pcs = append(pcs, num(s))
			}
			if f[0] == "unwind" {
				c.unwind = pcs
			} else {
				c.backtrace, c.haveUnwinds = pcs, true
			}
		case f[0] == "result":
			c.result, c.haveResult = num(f[2]), true
		}
	}
	return chains
}

// libgccCheck compares a shape's chain with the expected one, or returns
// "" when it matches.
func libgccCheck(chains map[string]*libgccChain, shape libgccShape, word int, units []libgccUnit) string {
	c := chains[shape.name]
	if c == nil || !c.haveUnwinds {
		return "no backtraces printed"
	}
	size := map[string]int{}
	for _, u := range units {
		size[u.name[:2]+"@"+u.name[3:]] = u.table.CodeBytes
	}
	in := func(pc uint64, fn string) bool {
		base := c.syms[fn]
		return base != 0 && pc > base && pc <= base+uint64(size[fn+"@"+shape.name])
	}
	var why []string
	if !in(c.ra0, "f2") || !in(c.raF1, "f1") {
		why = append(why, fmt.Sprintf("probe return addresses %#x, %#x not in f2 and f1", c.ra0, c.raF1))
	}
	want := []uint64{c.ra0, c.raF1, c.raRun}
	for _, w := range []struct {
		name string
		pcs  []uint64
	}{{"_Unwind_Backtrace", c.unwind}, {"backtrace", c.backtrace}} {
		if len(w.pcs) < 4 || !slices.Equal(w.pcs[1:4], want) {
			shown := w.pcs[:min(len(w.pcs), 6)]
			why = append(why, fmt.Sprintf("%s reports %#x (%d PCs), want [cb] %#x", w.name, shown, len(w.pcs), want))
		}
	}
	if !c.haveResult {
		why = append(why, "no result")
	} else if want := libgccWant(shape, word); c.result != want {
		why = append(why, fmt.Sprintf("result %#x, want %#x", c.result, want))
	}
	return strings.Join(why, "\n")
}

// libgccMainC is the C side: cb, the probes and main.
func libgccMainC() string {
	var b strings.Builder
	b.WriteString(`#include <execinfo.h>
#include <stdint.h>
#include <stdio.h>
#include <unwind.h>

typedef unsigned long W;
typedef W (*cb_t)(W);
typedef W (*f2_t)(cb_t, W);
typedef W (*f1_t)(f2_t, cb_t, W);
`)
	for _, s := range libgccShapes {
		fmt.Fprintf(&b, "extern W f1_%s(f2_t, cb_t, W);\nextern W f2_%s(cb_t, W);\n", s.name, s.name)
	}
	b.WriteString(`
static const char *chain = "";
static volatile uintptr_t probe_ra;

struct walk {
	int n;
	uintptr_t pc[64];
};

static _Unwind_Reason_Code step(struct _Unwind_Context *ctx, void *arg)
{
	struct walk *w = arg;
	if (w->n == 64)
		return _URC_END_OF_STACK;
	w->pc[w->n++] = (uintptr_t)_Unwind_GetIP(ctx);
	return _URC_NO_REASON;
}

#define RA() ((uintptr_t)__builtin_extract_return_addr(__builtin_return_address(0)))

__attribute__((noinline)) W cb(W x)
{
	struct walk w = {0};
	void *bt[64];
	int i, n;
	printf("ra0 %s %#lx\n", chain, (unsigned long)RA());
	fflush(stdout);
	_Unwind_Backtrace(step, &w);
	printf("unwind %s %d", chain, w.n);
	for (i = 0; i < w.n; i++)
		printf(" %#lx", (unsigned long)w.pc[i]);
	printf("\n");
	fflush(stdout);
	n = backtrace(bt, 64);
	printf("backtrace %s %d", chain, n);
	for (i = 0; i < n; i++)
		printf(" %#lx", (unsigned long)(uintptr_t)bt[i]);
	printf("\n");
	fflush(stdout);
	return x * 3;
}

__attribute__((noinline)) W probe1(f2_t g, cb_t c, W x)
{
	(void)g, (void)c;
	probe_ra = RA();
	return x;
}

__attribute__((noinline)) W probe2(cb_t c, W x)
{
	(void)c;
	probe_ra = RA();
	return x;
}

/* run makes every call of f1 from one call site, which probe1 measures. */
__attribute__((noinline)) W run(f1_t f, f2_t g, cb_t c, W x)
{
	W r = f(g, c, x);
	__asm__ volatile("" : "+r"(r));
	return r;
}

static const struct {
	const char *name;
	f1_t f1;
	f2_t f2;
	W x;
} chains[] = {
`)
	for _, s := range libgccShapes {
		fmt.Fprintf(&b, "\t{\"%s\", f1_%s, f2_%s, %#x},\n", s.name, s.name, s.name, s.x)
	}
	b.WriteString(`};

int main(void)
{
	unsigned i;
	for (i = 0; i < sizeof chains / sizeof chains[0]; i++) {
		uintptr_t ra_run, ra_f1;
		W r;
		chain = chains[i].name;
		printf("sym %s f1 %#lx\nsym %s f2 %#lx\n", chain, (unsigned long)(uintptr_t)chains[i].f1, chain, (unsigned long)(uintptr_t)chains[i].f2);
		run(probe1, chains[i].f2, cb, chains[i].x);
		ra_run = probe_ra;
		run(chains[i].f1, probe2, cb, chains[i].x);
		ra_f1 = probe_ra;
		printf("chain %s %#lx %#lx\n", chain, (unsigned long)ra_run, (unsigned long)ra_f1);
		fflush(stdout);
		r = run(chains[i].f1, chains[i].f2, cb, chains[i].x);
		printf("result %s %#lx\n", chain, (unsigned long)r);
		fflush(stdout);
	}
	return 0;
}
`)
	return b.String()
}

// libgccAssembly writes units as .byte code and an .eh_frame of one CIE
// and one FDE per unit.
func libgccAssembly(arch string, units []libgccUnit) (string, error) {
	tg := libgccTargets[arch]
	var tables []compile.FrameTable
	for _, u := range units {
		tables = append(tables, u.table)
	}
	w := newLibgccCFI(tg, tables)
	var b strings.Builder
	b.WriteString("\t.text\n")
	for _, u := range units {
		fmt.Fprintf(&b, "\t.balign 64\n\t.globl %s\n\t.type %s, %%function\n%s:\n", u.name, u.name, u.name)
		libgccBytes(&b, u.code)
		fmt.Fprintf(&b, "\t.size %s, .-%s\n", u.name, u.name)
	}
	fmt.Fprintf(&b, "\n\t.section .eh_frame,\"a\",%%progbits\n\t.balign %d\n", tg.word)
	eh := w.cie()
	libgccBytes(&b, eh)
	pos := len(eh)
	for _, u := range units {
		prefix, tail, err := w.fde(pos, u.table)
		if err != nil {
			return "", fmt.Errorf("%s: %w", u.name, err)
		}
		libgccBytes(&b, prefix)
		fmt.Fprintf(&b, "\t.4byte %s - .\n", u.name)
		libgccBytes(&b, tail)
		pos += len(prefix) + 4 + len(tail)
	}
	b.WriteString("\t.section .note.GNU-stack,\"\",%progbits\n")
	return b.String(), nil
}

func libgccBytes(b *strings.Builder, data []byte) {
	for k := 0; k < len(data); k += 16 {
		b.WriteString("\t.byte ")
		for j, c := range data[k:min(k+16, len(data))] {
			if j > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(b, "%d", c)
		}
		b.WriteString("\n")
	}
}

// DWARF call frame instructions the writer uses.
const (
	dwCFAAdvanceLoc       = 0x40
	dwCFAAdvanceLoc1      = 0x02
	dwCFAAdvanceLoc2      = 0x03
	dwCFAAdvanceLoc4      = 0x04
	dwCFARestoreExtended  = 0x06
	dwCFAUndefined        = 0x07
	dwCFASameValue        = 0x08
	dwCFADefCFA           = 0x0c
	dwCFADefCFARegister   = 0x0d
	dwCFADefCFAOffset     = 0x0e
	dwCFAOffsetExtendedSF = 0x11
	dwEHPEPCRelSData4     = 0x1b
	libgccCodeAlignment   = 1
	libgccMaxReturnColumn = 255 // CIE version 1 stores it in a byte
	libgccAugmentationZR  = "zR"
	libgccCIEVersion      = 1
)

// libgccCFI is the test's CIE/FDE writer: one CIE per target, one FDE per
// unit over [0, CodeBytes).
type libgccCFI struct {
	tg              libgccTarget
	dataAlign       int
	initial         compile.FrameRow // the CIE's state
	returnColumnCIE bool             // the CIE gives the return column a rule
}

func newLibgccCFI(tg libgccTarget, tables []compile.FrameTable) *libgccCFI {
	w := &libgccCFI{tg: tg, initial: libgccEntry(tg), returnColumnCIE: tg.raAtEntry}
	// The data alignment factor: the word, if every save offset is a
	// multiple of it.
	w.dataAlign = -tg.word
	for _, ft := range tables {
		for _, r := range ft.Rows {
			for _, s := range r.Saved {
				if s.Offset%tg.word != 0 {
					w.dataAlign = -1
				}
			}
		}
	}
	return w
}

func (w *libgccCFI) cie() []byte {
	body := []byte{0, 0, 0, 0, libgccCIEVersion}
	body = append(body, libgccAugmentationZR...)
	body = append(body, 0)
	body = binary.AppendUvarint(body, libgccCodeAlignment)
	body = libgccSLEB(body, int64(w.dataAlign))
	body = append(body, byte(w.tg.returnColumn))
	body = binary.AppendUvarint(body, 1)
	body = append(body, dwEHPEPCRelSData4)
	body = w.state(body, nil, w.initial)
	return libgccPad(body, w.tg.word)
}

// libgccPad pads body with DW_CFA_nop so that its length field and body
// end at an align boundary, and prepends the length.
func libgccPad(body []byte, align int) []byte {
	for (len(body)+4)%align != 0 {
		body = append(body, 0)
	}
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(body))), body...)
}

// fde returns the FDE at offset pos of the section, split around its
// pc_begin field, which the assembler fills.
func (w *libgccCFI) fde(pos int, ft compile.FrameTable) (prefix, tail []byte, err error) {
	if ft.ReturnColumn > libgccMaxReturnColumn || ft.ReturnColumn != w.tg.returnColumn {
		return nil, nil, fmt.Errorf("return column %d", ft.ReturnColumn)
	}
	tail = binary.LittleEndian.AppendUint32(nil, uint32(ft.CodeBytes))
	tail = binary.AppendUvarint(tail, 0) // no augmentation data
	prev := w.initial
	last := 0
	fresh := false // after an Undefined row: restate everything
	for _, r := range ft.Rows {
		if r.CFAOffset < 0 {
			return nil, nil, fmt.Errorf("row %s: negative CFA offset", libgccRow(r))
		}
		if d := r.Offset - last; d > 0 {
			switch {
			case d < 0x40:
				tail = append(tail, dwCFAAdvanceLoc|byte(d))
			case d < 0x100:
				tail = append(tail, dwCFAAdvanceLoc1, byte(d))
			case d < 0x10000:
				tail = binary.LittleEndian.AppendUint16(append(tail, dwCFAAdvanceLoc2), uint16(d))
			default:
				tail = binary.LittleEndian.AppendUint32(append(tail, dwCFAAdvanceLoc4), uint32(d))
			}
			last = r.Offset
		}
		if r.Undefined {
			tail = binary.AppendUvarint(append(tail, dwCFAUndefined), uint64(ft.ReturnColumn))
			fresh = true
			continue
		}
		if fresh {
			tail = w.state(tail, nil, r)
			fresh = false
		} else {
			tail = w.state(tail, &prev, r)
		}
		prev = r
	}
	// length counts the CIE pointer, pc_begin and tail.
	for (4+4+4+len(tail))%w.tg.word != 0 {
		tail = append(tail, 0)
	}
	prefix = binary.LittleEndian.AppendUint32(nil, uint32(4+4+len(tail)))
	prefix = binary.LittleEndian.AppendUint32(prefix, uint32(pos+4)) // back to the CIE at 0
	return prefix, tail, nil
}

// state appends the instructions that take the rules from prev to cur; a
// nil prev restates cur completely (the CIE, and after DW_CFA_undefined).
func (w *libgccCFI) state(out []byte, prev *compile.FrameRow, cur compile.FrameRow) []byte {
	switch {
	case prev != nil && prev.CFARegister == cur.CFARegister && prev.CFAOffset != cur.CFAOffset:
		out = binary.AppendUvarint(append(out, dwCFADefCFAOffset), uint64(cur.CFAOffset))
	case prev != nil && prev.CFARegister != cur.CFARegister && prev.CFAOffset == cur.CFAOffset:
		out = binary.AppendUvarint(append(out, dwCFADefCFARegister), uint64(cur.CFARegister))
	case prev == nil || prev.CFARegister != cur.CFARegister || prev.CFAOffset != cur.CFAOffset:
		out = binary.AppendUvarint(append(out, dwCFADefCFA), uint64(cur.CFARegister))
		out = binary.AppendUvarint(out, uint64(cur.CFAOffset))
	}
	var was []compile.FrameSave
	if prev != nil {
		was = prev.Saved
	}
	regs := map[uint16]bool{}
	for _, s := range append(slices.Clone(was), cur.Saved...) {
		regs[s.Register] = true
	}
	if prev == nil && w.returnColumnCIE {
		regs[w.tg.returnColumn] = true
	}
	order := make([]uint16, 0, len(regs))
	for r := range regs {
		order = append(order, r)
	}
	slices.Sort(order)
	find := func(list []compile.FrameSave, reg uint16) (int, bool) {
		for _, s := range list {
			if s.Register == reg {
				return s.Offset, true
			}
		}
		return 0, false
	}
	for _, reg := range order {
		now, saved := find(cur.Saved, reg)
		before, had := find(was, reg)
		switch {
		case saved && (prev == nil || !had || before != now):
			out = binary.AppendUvarint(append(out, dwCFAOffsetExtendedSF), uint64(reg))
			out = libgccSLEB(out, int64(now/w.dataAlign))
		case !saved && reg == w.tg.returnColumn && w.returnColumnCIE:
			// The CIE saves it; a row without it says the register holds
			// the value.
			out = binary.AppendUvarint(append(out, dwCFASameValue), uint64(reg))
		case !saved && (had || prev == nil):
			out = binary.AppendUvarint(append(out, dwCFARestoreExtended), uint64(reg))
		}
	}
	return out
}

func libgccSLEB(out []byte, v int64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v == 0 && c&0x40 == 0 || v == -1 && c&0x40 != 0 {
			return append(out, c)
		}
		out = append(out, c|0x80)
	}
}

// build compiles main.c and every f-NAME.S in dir into probe-NAME.
func (e *libgccEnv) build(arch, dir string, names []string) ([]byte, error) {
	cflags := "-O1 -g0 -fno-omit-frame-pointer -fno-optimize-sibling-calls -funwind-tables"
	var script bytes.Buffer
	script.WriteString("set -e\n")
	var hostLinks [][]string
	switch arch {
	case "arm64", "amd64", "loong64", "ppc64le":
		cc := map[string]string{"arm64": "gcc", "amd64": "x86_64-linux-gnu-gcc", "loong64": "loongarch64-linux-gnu-gcc", "ppc64le": "powerpc64le-linux-gnu-gcc"}[arch]
		fmt.Fprintf(&script, "%s %s -c -o main.o main.c\n", cc, cflags)
		for _, name := range names {
			fmt.Fprintf(&script, "%s -static -o probe-%s main.o f-%s.S\n", cc, name, name)
		}
	case "386":
		sr := e.sysroot(arch)
		lib := filepath.Join(sr, "usr/lib", libgccTriple[arch])
		fmt.Fprintf(&script, "clang-19 --target=i686-linux-gnu --sysroot=%s %s -fno-pic -c -o main.o main.c\n", sr, cflags)
		for _, name := range names {
			fmt.Fprintf(&script, "clang-19 --target=i686-linux-gnu -c -o f-%s.o f-%s.S\n", name, name)
			fmt.Fprintf(&script, "x86_64-linux-gnu-ld -m elf_i386 --sysroot=%[1]s --eh-frame-hdr --hash-style=gnu -dynamic-linker /lib/ld-linux.so.2 -o probe-%[3]s %[2]s/crt1.o %[2]s/crti.o main.o f-%[3]s.o -L%[2]s -rpath-link %[2]s %[2]s/libgcc_s.so.1 -lc %[2]s/crtn.o\n", sr, lib, name)
		}
	case "riscv64":
		sr := e.sysroot(arch)
		lib := filepath.Join(sr, "usr/lib", libgccTriple[arch])
		fmt.Fprintf(&script, "clang-19 --target=riscv64-linux-gnu --sysroot=%s %s -fno-pic -mno-relax -c -o main.o main.c\n", sr, cflags)
		for _, name := range names {
			fmt.Fprintf(&script, "clang-19 --target=riscv64-linux-gnu -mno-relax -c -o f-%s.o f-%s.S\n", name, name)
			hostLinks = append(hostLinks, []string{e.lld, "-flavor", "gnu", "--sysroot=" + sr, "--eh-frame-hdr", "--hash-style=gnu", "-no-pie",
				"-dynamic-linker", "/lib/ld-linux-riscv64-lp64d.so.1", "-o", "probe-" + name,
				lib + "/crt1.o", lib + "/crti.o", "main.o", "f-" + name + ".o", "-L" + lib, "-rpath-link", lib, lib + "/libgcc_s.so.1", "-lc", lib + "/crtn.o"})
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "build.sh"), script.Bytes(), 0o644); err != nil {
		return nil, err
	}
	var cmd *exec.Cmd
	if arch == runtime.GOARCH {
		cmd = exec.Command("taskset", "-c", e.buildCPUs, "timeout", "-k", "10", "600", "bash", "build.sh")
	} else {
		args := []string{"-c", e.buildCPUs, "timeout", "-k", "10", "900", "docker", "run", "--rm",
			"--name", fmt.Sprintf("nyanjit-frame-libgcc-%s-%d", arch, os.Getpid()),
			"--cpuset-cpus=" + e.dockerCPUs, "--network", "none", "-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
			"-v", dir + ":" + dir, "-w", dir}
		if sr := e.sysroot(arch); libgccTriple[arch] != "" {
			args = append(args, "-v", sr+":"+sr+":ro")
		}
		args = append(args, "bao-ci-cross", "timeout", "800", "bash", "build.sh")
		cmd = exec.Command("taskset", args...)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return out, err
	}
	for _, link := range hostLinks {
		cmd := exec.Command("taskset", append([]string{"-c", e.buildCPUs, "timeout", "-k", "10", "120"}, link...)...)
		cmd.Dir = dir
		if o, err := cmd.CombinedOutput(); err != nil {
			return append(out, o...), err
		}
	}
	return out, nil
}

// run runs exe through the nyanjit-qemu runner.
func (e *libgccEnv) run(arch, exe string) (string, error) {
	cmd := exec.Command(e.runner, arch, exe)
	cmd.Env = append(os.Environ(), "NYANJIT_CPUS="+e.runCPUs, "NYANJIT_TIMEOUT=60", "NYANJIT_QEMU_BIN="+e.qemuBin())
	if arch != runtime.GOARCH {
		cmd.Env = append(cmd.Env, "NYANJIT_SYSROOT="+e.sysroot(arch))
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}
