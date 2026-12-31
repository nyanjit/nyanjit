package intrinsic

import (
	"strings"
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func TestFeatureIsolation(t *testing.T) {
	t.Run("allocation", checkIDAllocation)
	if SHA1Rounds4(4) != 0 || SHA1Rounds4(255) != 0 {
		t.Fatal("invalid round mode")
	}
	for _, test := range []struct {
		arch, feature string
		want          ID
	}{
		{"amd64", "sse4.2", CRC32C}, {"amd64", "sha", SHA256Msg1},
		{"arm64", "crc32", CRC32C}, {"arm64", "sha1", SHA1M}, {"arm64", "sha2", SHA256SU0},
		{"arm64", "aes", AESE},
	} {
		cpu, err := (abi.CPUProfile{Extensions: []string{test.feature}}).Resolved(test.arch)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []ID{0, 1<<63 | CRC32C, CRC32C, SHA256Msg1, SHA1M, SHA256SU0, AESE} {
			if id.Native(cpu) != (id == test.want) {
				t.Errorf("%s %s: %v", test.arch, test.feature, id)
			}
		}
	}
}

// Keep the arity oracle independent of Result and the crypto descriptor table.
func checkIDAllocation(t *testing.T) {
	scalar := abi.ValueType{Kind: abi.ScalarKind, Lanes: 1, LaneBits: 64}
	word := abi.ValueType{Kind: abi.ScalarKind, Lanes: 1, LaneBits: 32}
	lanes := abi.ValueType{Kind: abi.VectorKind, Lanes: 4, LaneBits: 32}
	bytes := abi.ValueType{Kind: abi.VectorKind, Lanes: 16, LaneBits: 8}
	poly := abi.ValueType{Kind: abi.VectorKind, Lanes: 2, LaneBits: 64}
	families := []struct {
		name       string
		start, end ID
		arg        abi.ValueType
		count      ID
	}{
		{"crypto", cryptoStart, cryptoEnd, lanes, 25},
		{"carryless", carrylessStart, carrylessEnd, poly, 4},
		{"math", mathStart, mathEnd, scalar, 28},
		{"sign", signStart, signEnd, scalar, 3},
		{"estimate", estimateStart, estimateEnd, lanes, 2},
	}
	seen := map[ID]string{}
	names := map[string]ID{}
	for _, f := range families {
		if f.start == 0 || f.end <= f.start || f.end-f.start != f.count {
			t.Fatalf("%s: unexpected range [%d,%d)", f.name, f.start, f.end)
		}
		for id := f.start; id < f.end; id++ {
			if prev := seen[id]; prev != "" {
				t.Fatalf("ID %d overlaps %s and %s", id, prev, f.name)
			}
			seen[id] = f.name
		}
	}
	for _, f := range families {
		for id := f.start; id < f.end; id++ {
			name := id.String()
			if name == "" || strings.HasPrefix(name, "intrinsic(") || names[name] != 0 {
				t.Fatalf("ID %d: invalid or duplicate name %q", id, name)
			}
			names[name] = id
			arg := f.arg
			if id == CRC32C {
				arg = word
			}
			if id >= AESE && id <= AESIMC {
				arg = bytes
			}
			arity := 1
			if id >= cryptoStart && id < cryptoEnd {
				arity = 2
				switch id {
				case SHA1H, AESMC, AESIMC:
					arity = 1
				case SHA256Rounds2, SHA1C, SHA1P, SHA1M, SHA1SU0, SHA256H, SHA256H2, SHA256SU1:
					arity = 3
				}
			} else if id >= carrylessStart && id < carrylessEnd || id == FAtan2 || id == FPow || id == FHypot || id == FCopySign {
				arity = 2
			}
			args := [4]abi.ValueType{arg, arg, arg, arg}
			for n := 0; n <= len(args); n++ {
				got, ok := id.Result(args[:n]...)
				if ok != (n == arity) || ok && got != arg {
					t.Fatalf("%s: arity %d returned %v, %t", name, n, got, ok)
				}
			}
		}
	}
	for id := ID(0); id <= estimateEnd; id++ {
		if seen[id] == "" && !strings.HasPrefix(id.String(), "intrinsic(") {
			t.Fatalf("unallocated ID %d resolves to %s", id, id)
		}
	}
}

// AES functions take and return sixteen bytes, and only arm64 "aes"
// lowers them natively.
func TestAESShape(t *testing.T) {
	bytes := abi.ValueType{Kind: abi.VectorKind, Lanes: 16, LaneBits: 8}
	words := abi.ValueType{Kind: abi.VectorKind, Lanes: 4, LaneBits: 32}
	for _, id := range []ID{AESE, AESD, AESMC, AESIMC} {
		args := []abi.ValueType{bytes, bytes}
		if id == AESMC || id == AESIMC {
			args = args[:1]
		}
		if got, ok := id.Result(args...); !ok || got != bytes {
			t.Errorf("%v: %v %t", id, got, ok)
		}
		args[0] = words
		if _, ok := id.Result(args...); ok {
			t.Errorf("%v accepts Vec(4, 32)", id)
		}
		for _, c := range []struct {
			arch string
			ext  []string
			want bool
		}{{"arm64", []string{"aes"}, true}, {"arm64", []string{"sha2", "pmull"}, false}, {"amd64", []string{"sse4.2", "sha", "pclmulqdq"}, false}} {
			cpu, err := (abi.CPUProfile{Extensions: c.ext}).Resolved(c.arch)
			if err != nil {
				t.Fatal(err)
			}
			if id.Native(cpu) != c.want {
				t.Errorf("%v on %s %v: Native %t", id, c.arch, c.ext, !c.want)
			}
		}
	}
	if AESE.String() != "AESE" || AESIMC.String() != "AESIMC" || SHA1Rounds4(0).String() != "SHA1Rounds4(0)" {
		t.Error("names")
	}
}
