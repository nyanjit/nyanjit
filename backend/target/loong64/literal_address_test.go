package loong64_test

import (
	"encoding/binary"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend"
	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/loong64"
)

// decodeLiteralAddress checks that b is PCADDU12I d + ADDI.D d, d and returns
// d and the PC-relative offset the pair adds.
func decodeLiteralAddress(t *testing.T, b []byte) (backend.Register, int64) {
	t.Helper()
	if len(b) != 8 {
		t.Fatalf("encoded %d bytes: %x", len(b), b)
	}
	upper, lower := binary.LittleEndian.Uint32(b), binary.LittleEndian.Uint32(b[4:])
	if upper&0xfe000000 != 0x1c000000 || lower&0xffc00000 != 0x02c00000 {
		t.Fatalf("not PCADDU12I + ADDI.D: %08x %08x", upper, lower)
	}
	d := backend.Register(upper & 31)
	if lower&31 != uint32(d) || lower>>5&31 != uint32(d) {
		t.Fatalf("ADDI.D %08x does not add to r%d in place", lower, d)
	}
	hi := int64(int32(upper<<7) >> 12)
	lo := int64(int32(lower<<10) >> 20)
	return d, hi*4096 + lo
}

func TestLiteralAddressReach(t *testing.T) {
	if strconv.IntSize == 32 {
		t.Skip("full signed-32-bit reach requires a PC above 2 GiB")
	}
	pc := int64(1) << 32
	for _, a := range []backend.Register{4, 19, 31} {
		for _, delta := range []int64{-(1 << 31), -(1 << 31) + 2047, -2049, -2048, -2047, -1, 0, 1, 2047, 2048, 4095, 4096, (1 << 31) - 2049} {
			i := machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: uint64(pc + delta)}
			e := loong64.NewByteAssembler(abi.StackPlatform, 0)
			e.SetPC(int(pc))
			if err := machine.Visit(i, e); err != nil {
				t.Fatalf("r%d delta %d: %v", a, delta, err)
			}
			d, got := decodeLiteralAddress(t, e.Bytes())
			if d != a || got != delta {
				t.Fatalf("r%d delta %d: encoded r%d offset %d", a, delta, d, got)
			}
			// Size and reserved-register writes come from the same plan,
			// which measures at PC 0 (as for OpLiteralLoad).
			measured := i
			measured.Disp = uint64(max(delta, 0))
			if size := loong64.PhysicalSize(measured, abi.StackPlatform, 0); size != 8 {
				t.Fatalf("size %d, want 8", size)
			}
			var want []backend.Register
			if a == 19 {
				want = []backend.Register{19}
			}
			if got := loong64.ImplicitWrites(measured, abi.StackPlatform, 0); !reflect.DeepEqual(got, want) {
				t.Fatalf("r%d: implicit writes %v, want %v", a, got, want)
			}
			text := loong64.NewTextAssembler(abi.StackPlatform, 0)
			text.SetPC(int(pc))
			if err := machine.Visit(i, text); err != nil {
				t.Fatalf("text r%d delta %d: %v", a, delta, err)
			}
			hi := (delta + 2048) >> 12
			r := "r" + strconv.Itoa(int(a))
			want2 := []string{
				"0000  pcaddu12i " + r + ", 0x" + strconv.FormatUint(uint64(hi)&0xfffff, 16),
				"0004  addi.d " + r + ", " + r + ", " + strconv.FormatInt(delta-hi*4096, 10),
			}
			if got := strings.Split(strings.TrimSpace(text.Text()), "\n"); !reflect.DeepEqual(got, want2) {
				t.Fatalf("text %q, want %q", got, want2)
			}
		}
	}
	for _, delta := range []int64{-(1 << 31) - 1, (1 << 31) - 2048, 1 << 32} {
		e := loong64.NewByteAssembler(abi.StackPlatform, 0)
		e.SetPC(int(pc))
		err := machine.Visit(machine.Instruction{Op: machine.OpLiteralAddress, A: 4, Disp: uint64(pc + delta)}, e)
		if !errors.Is(err, backend.ErrBackendLimit) {
			t.Fatalf("delta %d: %v, want ErrBackendLimit", delta, err)
		}
	}
}

func TestLiteralAddressRejectsInvalidDestination(t *testing.T) {
	for _, a := range []backend.Register{0, 32, backend.VectorRegister(4)} {
		i := machine.Instruction{Op: machine.OpLiteralAddress, A: a, Disp: 0x100}
		if err := machine.Visit(i, loong64.NewByteAssembler(abi.StackPlatform, 0)); err == nil {
			t.Fatalf("A=%d accepted", a)
		}
		if size := loong64.PhysicalSize(i, abi.StackPlatform, 0); size != 0 {
			t.Fatalf("A=%d sized %d", a, size)
		}
	}
	// The encoder reads A and Disp only: pool placement fields change nothing.
	plain := machine.Instruction{Op: machine.OpLiteralAddress, A: 5, Disp: 0x40}
	placed := plain
	placed.Data, placed.Imm = []byte{1, 2, 3, 4, 5, 6, 7, 8}, 8
	a, b := loong64.NewByteAssembler(abi.StackPlatform, 0), loong64.NewByteAssembler(abi.StackPlatform, 0)
	if machine.Visit(plain, a) != nil || machine.Visit(placed, b) != nil || !reflect.DeepEqual(a.Bytes(), b.Bytes()) {
		t.Fatalf("Data/Imm changed the encoding: %x vs %x", a.Bytes(), b.Bytes())
	}
	if loong64.ModifiedFlags(plain) != 0 || len((loong64.Policy{}).SpecialWrites(plain)) != 0 {
		t.Fatal("OpLiteralAddress reports flag or status writes")
	}
}
