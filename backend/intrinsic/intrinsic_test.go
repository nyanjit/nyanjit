//go:build nyanjit_crypto

package intrinsic

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/abi"
)

func TestFeatureIsolation(t *testing.T) {
	if SHA1Rounds4(4) != 0 || SHA1Rounds4(255) != 0 {
		t.Fatal("invalid round mode")
	}
	for _, test := range []struct {
		arch, feature string
		want          ID
	}{
		{"amd64", "sse4.2", CRC32C}, {"amd64", "sha", SHA256Msg1},
		{"arm64", "crc32", CRC32C}, {"arm64", "sha1", SHA1M}, {"arm64", "sha2", SHA256SU0},
	} {
		cpu, err := (abi.CPUProfile{Extensions: []string{test.feature}}).Resolved(test.arch)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []ID{0, 1<<63 | CRC32C, CRC32C, SHA256Msg1, SHA1M, SHA256SU0} {
			if id.Native(cpu) != (id == test.want) {
				t.Errorf("%s %s: %v", test.arch, test.feature, id)
			}
		}
	}
}
