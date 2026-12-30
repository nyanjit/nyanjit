//go:build (linux || (darwin && arm64)) && (arm64 || amd64 || 386 || riscv64 || loong64 || ppc64le)

package scenariofuzz

import (
	"runtime"
	"testing"

	"github.com/nyanjit/nyanjit/backend/execution"
)

func TestScenarioRecorderWide(t *testing.T) {
	buf := newScenarioTraceBuffer()
	widths := scenarioWidths(6, true)
	c, _ := buildScenarioRecorder(t, buf, 11, widths, 0)
	defer c.Close()
	args := []uint64{0x1234, 7, 0x1234567887654321, 13, 0xabcdef0123456789, 19}
	lo, hi, e := c.CallPair(execution.Words(uintptr(args[0]), uint32(args[1]), args[2], uint32(args[3]), args[4], uint32(args[5]))...)
	runtime.KeepAlive(buf)
	if e != nil {
		t.Fatal(e)
	}
	got, e := buf.entries()
	if e != nil {
		t.Fatal(e)
	}
	want := []scenarioCall{{Target: 11, Args: args}}
	if e = compareScenarioTrace(want, got); e != nil {
		t.Fatal(e)
	}
	if uint64(lo) != scenarioHash(11, args) || hi != 0 {
		t.Fatalf("hash got%x:%x", hi, lo)
	}
	got[0].Args[2] ^= 1 << 32
	if e = compareScenarioTrace(want, got); e == nil {
		t.Fatal("upperwordcorruptionescapedtrace")
	}
}
