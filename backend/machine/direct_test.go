package machine

import (
	"encoding/binary"
	"errors"
	"testing"

	"github.com/nyanjit/nyanjit/backend"
)

func TestBranchReach(t *testing.T) {
	for _, enc := range []RelocationEncoding{RelocARM64Branch26, RelocAMD64PCRel32, Reloc386PCRel32} {
		arm := enc == RelocARM64Branch26
		code := []byte{0, 0, 0, 0xe8, 0, 0, 0, 0}
		limit, step, bias := int64(1<<31), int64(1), uint64(8)
		if arm {
			code[3] = 0
			code[7] = 0x94
			limit, step, bias = 1<<27, 4, 4
		}
		rel := []Relocation{{Encoding: enc, Symbol: "f", Offset: 4}}
		for _, d := range []int64{-limit - step, -limit, -step, 0, step, limit - step, limit} {
			pc := uint64(1<<31 + 16)
			if d > 0 {
				pc = 32
			}
			target := uint64(int64(pc) + d)
			got, err := LinkRelocationsAt(code, rel, map[string]uint64{"f": target}, pc-bias)
			if d < -limit || d >= limit {
				if !errors.Is(err, backend.ErrInvalidFunction) {
					t.Fatalf("%d %d: %v", enc, d, err)
				}
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			want := uint32(d)
			if arm {
				want = 0x94000000 | uint32(d/4)&0x3ffffff
			}
			if binary.LittleEndian.Uint32(got[4:]) != want {
				t.Fatalf("%d %d: %x", enc, d, got)
			}
		}
		reject := func(base, target uint64) {
			t.Helper()
			if _, err := LinkRelocationsAt(code, rel, map[string]uint64{"f": target}, base); !errors.Is(err, backend.ErrInvalidFunction) {
				t.Fatalf("%d: base %x target %x: %v", enc, base, target, err)
			}
		}
		reject(^uint64(0)-3, 4)
		reject(0, ^uint64(0)-3)
		if arm {
			reject(1, 8)
			reject(4, 9)
		}
		if enc == Reloc386PCRel32 {
			reject(1<<32, 1<<32+8)
		}
		code[4] = 1
		reject(0, 12)
		code[4] = 0
		if arm {
			code[7] = 0xd6
		} else {
			code[3] = 0x90
		}
		reject(0, 12)
	}
}
