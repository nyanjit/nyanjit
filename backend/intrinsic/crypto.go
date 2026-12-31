package intrinsic

import "github.com/nyanjit/nyanjit/backend/abi"

const cryptoStart ID = 1

// CRC32C updates a 32-bit accumulator. SHA functions use four 32-bit lanes.
// The two SHA families follow Intel and Arm lane order respectively.
// AES functions use sixteen bytes, byte 0 the lowest lane, as the Arm
// instructions define the state. They have no portable expansion.
const (
	CRC32C ID = cryptoStart + iota
	SHA1NextE
	SHA1Msg1
	SHA1Msg2
	SHA256Rounds2
	SHA256Msg1
	SHA256Msg2
	SHA1C
	SHA1P
	SHA1M
	SHA1H
	SHA1SU0
	SHA1SU1
	SHA256H
	SHA256H2
	SHA256SU0
	SHA256SU1
	AESE   // AESE(state, key ir.Vec(16, 8)) ir.Vec(16, 8) = ShiftRows(SubBytes(state ^ key)); arm64 "aes"
	AESD   // AESD(state, key ir.Vec(16, 8)) ir.Vec(16, 8) = InvSubBytes(InvShiftRows(state ^ key))
	AESMC  // AESMC(x ir.Vec(16, 8)) ir.Vec(16, 8) = MixColumns(x)
	AESIMC // AESIMC(x ir.Vec(16, 8)) ir.Vec(16, 8) = InvMixColumns(x)
	rounds4
	cryptoEnd = rounds4 + 4
)

// SHA1Rounds4 selects Intel SHA1RNDS4 mode 0 through 3. Other modes return zero.
func SHA1Rounds4(mode uint8) ID {
	if mode > 3 {
		return 0
	}
	return rounds4 + ID(mode)
}

type function struct {
	name         string
	arity        int
	amd64, arm64 string
}

var functions = [cryptoEnd]function{
	CRC32C:        {"CRC32C", 2, "sse4.2", "crc32"},
	SHA1NextE:     {"SHA1NextE", 2, "sha", ""},
	SHA1Msg1:      {"SHA1Msg1", 2, "sha", ""},
	SHA1Msg2:      {"SHA1Msg2", 2, "sha", ""},
	SHA256Rounds2: {"SHA256Rounds2", 3, "sha", ""},
	SHA256Msg1:    {"SHA256Msg1", 2, "sha", ""},
	SHA256Msg2:    {"SHA256Msg2", 2, "sha", ""},
	SHA1C:         {"SHA1C", 3, "", "sha1"},
	SHA1P:         {"SHA1P", 3, "", "sha1"},
	SHA1M:         {"SHA1M", 3, "", "sha1"},
	SHA1H:         {"SHA1H", 1, "", "sha1"},
	SHA1SU0:       {"SHA1SU0", 3, "", "sha1"},
	SHA1SU1:       {"SHA1SU1", 2, "", "sha1"},
	SHA256H:       {"SHA256H", 3, "", "sha2"},
	SHA256H2:      {"SHA256H2", 3, "", "sha2"},
	SHA256SU0:     {"SHA256SU0", 2, "", "sha2"},
	SHA256SU1:     {"SHA256SU1", 3, "", "sha2"},
	AESE:          {"AESE", 2, "", "aes"},
	AESD:          {"AESD", 2, "", "aes"},
	AESMC:         {"AESMC", 1, "", "aes"},
	AESIMC:        {"AESIMC", 1, "", "aes"},
	rounds4:       {"SHA1Rounds4(0)", 2, "sha", ""},
	rounds4 + 1:   {"SHA1Rounds4(1)", 2, "sha", ""},
	rounds4 + 2:   {"SHA1Rounds4(2)", 2, "sha", ""},
	rounds4 + 3:   {"SHA1Rounds4(3)", 2, "sha", ""},
}

// Result checks the input signature and returns its result type on success.
func (id ID) cryptoResult(args ...abi.ValueType) (abi.ValueType, bool) {
	if id < cryptoStart || id >= cryptoEnd || len(args) != functions[id].arity {
		return abi.ValueType{}, false
	}
	t := abi.ValueType{Kind: abi.VectorKind, Lanes: 4, LaneBits: 32}
	if id.aes() {
		t = abi.ValueType{Kind: abi.VectorKind, Lanes: 16, LaneBits: 8}
	}
	if id == CRC32C {
		t = abi.ValueType{Kind: abi.ScalarKind, Lanes: 1, LaneBits: 32}
		x := args[1]
		if args[0] != t || x.Kind != abi.ScalarKind || x.Lanes != 1 || x.LaneBits != 8 && x.LaneBits != 16 && x.LaneBits != 32 && x.LaneBits != 64 {
			return abi.ValueType{}, false
		}
	} else {
		for _, a := range args {
			if a != t {
				return abi.ValueType{}, false
			}
		}
	}
	return t, true
}

// Native reports hardware support in cpu. Lowering policies can still force expansion.
func (id ID) cryptoNative(cpu abi.ResolvedCPU) bool {
	if id < cryptoStart || id >= cryptoEnd {
		return false
	}
	f := &functions[id]
	switch cpu.Architecture() {
	case "amd64":
		return f.amd64 != "" && cpu.Has(f.amd64)
	case "arm64":
		return f.arm64 != "" && cpu.Has(f.arm64)
	}
	return false
}

// aes reports the AES round functions, which have no portable expansion.
func (id ID) aes() bool { return id >= AESE && id <= AESIMC }

func (id ID) cryptoName() string {
	if id >= cryptoStart && id < cryptoEnd {
		return functions[id].name
	}
	return ""
}
