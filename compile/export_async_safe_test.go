package compile

import (
	"runtime"

	"github.com/moriyoshi/nyanjit/backend/goregister"
)

// AsyncSafeRanges returns the async-safe PC ranges that u's Template would
// register, for any target architecture, and the unit's code: nil ranges for
// a unit without async-safe blocks or one the SSA pipeline lowered. On the
// host it runs goUnwind's checks; elsewhere, whose frames GoFrame cannot
// describe, the layout check only.
func AsyncSafeRanges(u *Unit) ([]goregister.PCRange, []byte, error) {
	b := u.baseline
	if b == nil {
		return nil, nil, nil
	}
	if b.boundary != boundaryManaged || !b.facts.asyncSafe {
		return nil, b.code, nil
	}
	if b.architecture == runtime.GOARCH {
		info, err := b.goUnwind()
		return info.AsyncSafe, b.code, err
	}
	ranges := b.asyncSafeRanges()
	return ranges, b.code, b.checkAsyncSafeLayout(len(b.code), ranges)
}

// AsyncPreemptionRelease is asyncPreemptionRelease, the Go-version gate.
var AsyncPreemptionRelease = asyncPreemptionRelease

// AsyncPreemption reports this process's gate.
func AsyncPreemption() bool { return asyncPreemption }
