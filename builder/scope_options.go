package builder

// ScopeOption configures a scope that Enter opens.
type ScopeOption func(*scopeOptions)

// scopeOptions collects the ScopeOptions of one Enter.
type scopeOptions struct {
	asyncSafe bool
}

// AsyncSafe, passed to Enter, lets the Go runtime preempt the scope's code
// asynchronously in a ContextGoManaged function (ir.ScopeExit.AsyncSafe).
// Nested scopes inherit it. Mark the scope around a loop that makes no call
// and may run long.
func AsyncSafe(o *scopeOptions) { o.asyncSafe = true }

// scopeFlag is a Builder's per-scope state, indexed by scope ID.
type scopeFlag uint8

const (
	// scopeTerminated: the scope's entry sequence has ended, so it may
	// declare no more Vars.
	scopeTerminated scopeFlag = 1 << iota
	// scopeAsyncSafe: Enter had AsyncSafe; Leave sets the ScopeExit's mark.
	scopeAsyncSafe
)
