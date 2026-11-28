package compile_test

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/builder"
	"github.com/moriyoshi/nyanjit/compile"
)

// Each target with a speculation barrier starts every hardened label with it
// and clamps the checked index; targets without one reject the control graph.
func TestHardenControlBarrierPerTarget(t *testing.T) {
	if builder.NativeBits != 64 {
		t.Skip("cross-target fixture uses 64-bit builder addresses")
	}
	b := nyanjit.NewBuilder()
	base, index, count := b.ParamNative(), b.ParamNative(), b.ParamNative()
	bad := b.NewLabel()
	b.Return(b.LoadBits(b.IndexedAddress(base, index, count, 1, bad), 8))
	b.Bind(bad)
	b.Return(b.ConstBits(8, 0))
	p, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	f := compile.Func{Context: compile.ContextExternal, Harden: true, Stack: compile.StackPolicy{Practice: abi.StackPlatform, BytesAvailable: 4096}}
	for _, tier := range []compile.Tier{compile.TierOptimized, compile.TierBaseline} {
		for _, arch := range []string{"amd64", "arm64", "ppc64le", "riscv64", "loong64"} {
			listing, err := lowerListing(p, compile.TargetSpec{Architecture: arch, Tier: tier}, f)
			if arch == "riscv64" || arch == "loong64" {
				if !errors.Is(err, compile.ErrUnsupported) {
					t.Errorf("%s tier %d: hardened control flow accepted without a speculation barrier: %v", arch, tier, err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s tier %d: %v", arch, tier, err)
			}
			if n, clamp := hardenedBounds(arch, listing); n < 2 || clamp == "" {
				t.Errorf("%s tier %d: %d barriers, clamp %q:\n%s", arch, tier, n, clamp, listing)
			}
		}
	}
}

// x86Registers names the registers of a ModRM reg field with REX.R on amd64,
// and without it on 386.
var x86Registers = [2][]string{
	{"EAX", "ECX", "EDX", "EBX", "ESP", "EBP", "ESI", "EDI"},
	{"RAX", "RCX", "RDX", "RBX", "RSP", "RBP", "RSI", "RDI", "R8", "R9", "R10", "R11", "R12", "R13", "R14", "R15"},
}

var (
	cmovae = regexp.MustCompile(`\.byte (4[0-9a-f] )?0f 43 ([0-9a-f]{2})$`)
	csel   = regexp.MustCompile(`csel (X\d+), X\d+, X\d+, lo$`)
	isel   = regexp.MustCompile(`isel (r\d+), r\d+, r\d+, 0$`)
)

// clampRow returns the register that row, a listing row of arch, writes when
// it is a bounds clamp: CMOVAE on amd64 and 386 (which the listing spells as
// bytes), CSEL ..., lo on arm64 and ISEL ..., 0 on ppc64le.
func clampRow(arch, row string) (string, bool) {
	row = strings.TrimSpace(row)
	switch arch {
	case "amd64", "386":
		m := cmovae.FindStringSubmatch(row)
		if m == nil || arch == "386" && m[1] != "" {
			return "", false
		}
		modrm, _ := strconv.ParseUint(m[2], 16, 8)
		reg := int(modrm>>3) & 7
		if arch == "386" {
			return x86Registers[0][reg], true
		}
		if m[1] != "" {
			rex, _ := strconv.ParseUint(strings.TrimSpace(m[1]), 16, 8)
			reg |= int(rex>>2&1) << 3
		}
		return x86Registers[1][reg], true
	case "arm64":
		if m := csel.FindStringSubmatch(row); m != nil {
			return m[1], true
		}
	case "ppc64le":
		if m := isel.FindStringSubmatch(row); m != nil {
			return m[1], true
		}
	}
	return "", false
}

// hardenedBounds counts the speculation barriers in a hardened listing of
// arch and returns the register its first bounds clamp writes, or "".
func hardenedBounds(arch, listing string) (barriers int, clamp string) {
	barrier := map[string]string{"amd64": "lfence", "386": "lfence", "arm64": "dsb sy", "ppc64le": "ori r31, r31, 0"}[arch]
	for _, row := range strings.Split(listing, "\n") {
		if strings.HasSuffix(strings.TrimSpace(row), barrier) {
			barriers++
		}
		if r, ok := clampRow(arch, row); ok && clamp == "" {
			clamp = r
		}
	}
	return barriers, clamp
}
