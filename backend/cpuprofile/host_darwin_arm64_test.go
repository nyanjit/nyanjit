//go:build darwin && arm64

package cpuprofile_test

import (
	"testing"

	"github.com/nyanjit/nyanjit/backend/cpuprofile"
	"golang.org/x/sys/cpu"
)

// TestHostProfileDarwin checks that the host profile of a darwin/arm64
// process carries the extensions that golang.org/x/sys/cpu reads from the
// hw.optional sysctls (v0.42.0 and later), and that every Apple M-series
// core has: CRC32, SHA-1, SHA-256, AES, PMULL, LSE and LRCPC (the M1 is at
// least armv8.4-a). None has SVE.
func TestHostProfileDarwin(t *testing.T) {
	p := cpuprofile.Host()
	t.Logf("host profile: level %q, extensions %v", p.Level, p.Extensions)
	t.Logf("x/sys/cpu: %+v", cpu.ARM64)
	for _, e := range []string{"crc32", "sha1", "sha2", "aes", "pmull", "lse", "lrcpc"} {
		if !p.Has(e) {
			t.Errorf("host profile lacks %q", e)
		}
	}
	for _, e := range []string{"sve", "sve2"} {
		if p.Has(e) {
			t.Errorf("host profile has %q, which no Apple core has", e)
		}
	}
}
