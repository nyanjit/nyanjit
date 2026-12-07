package compile

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/ir"
)

// LimitKind names the backend limit a LimitError reports.
type LimitKind uint8

const (
	// LimitSpillWords is the spill storage a function needs, in words,
	// including the homes reserved for variables and parameters.
	LimitSpillWords LimitKind = iota + 1
	// LimitFrameBytes is a stack frame's size in bytes, such as a Go-managed
	// frame above the target's managed-frame limit.
	LimitFrameBytes
	// LimitPredicateNodes is a branch predicate's expanded size in nodes,
	// counting each use of a shared subtree. The limit is ir.MaxPredicateNodes.
	LimitPredicateNodes
	// LimitBranchRange is a branch or literal-pool displacement in bytes
	// beyond what the target's instruction can reach.
	LimitBranchRange
	// LimitArguments is an argument or parameter count: an entry's arity, a
	// label's parameters, or an outbound call's arguments.
	LimitArguments
	// LimitCrossBlockValues is the work of carrying values across blocks:
	// one unit per block a value is live into, plus one per edge into that
	// block (a value a switch passes to a successor only because another
	// successor needs it counts one unit). The limit is 8 per instruction
	// of the lowered program plus 65,536.
	LimitCrossBlockValues
)

var limitKindNames = [...]string{
	LimitSpillWords:       "spill words",
	LimitFrameBytes:       "frame bytes",
	LimitPredicateNodes:   "predicate nodes",
	LimitBranchRange:      "branch range",
	LimitArguments:        "arguments",
	LimitCrossBlockValues: "cross-block values",
}

// String returns the kind's name, for example "spill words".
func (k LimitKind) String() string {
	if int(k) < len(limitKindNames) && limitKindNames[k] != "" {
		return limitKindNames[k]
	}
	return "LimitKind(" + strconv.Itoa(int(k)) + ")"
}

// LimitError reports a function that exceeds a numeric backend limit. It
// wraps ErrBackendLimit, so errors.Is(err, ErrBackendLimit) holds; use
// errors.As to read the numbers, for example to split a function or move
// values out of registers before compiling it again.
//
// Backend limits without a LimitKind, such as an operation the target
// cannot lower or a result of more words than the boundary returns, wrap
// ErrBackendLimit in an error whose text names the limit.
type LimitError struct {
	// Kind says which limit was exceeded and the unit of Needed and Limit.
	Kind LimitKind
	// Needed is the amount the function needs. Counting can stop once it
	// passes the limit, so Needed may be a lower bound; it is still above
	// Limit. Zero means the amount is unknown.
	Needed int
	// Limit is the largest amount the target accepts. Zero means unknown.
	Limit int
	// Arch is the target architecture when the message names it. It may be
	// empty even for a limit that varies by target.
	Arch string
	// Detail says where the limit was reached, for people; its wording is not
	// part of the API.
	Detail string
}

// Error describes the limit, for example "spill storage needs 4100 words
// (reserved homes/parameters 12), limit 4096: nyanjit: function exceeds
// backend limits".
func (e *LimitError) Error() string {
	var b strings.Builder
	if e.Arch != "" {
		b.WriteString(e.Arch)
		b.WriteByte(' ')
	}
	needed := strconv.Itoa(e.Needed)
	switch {
	case e.Needed == 0:
		b.WriteString(e.Kind.String() + " over the limit")
	case e.Kind == LimitSpillWords:
		b.WriteString("spill storage needs " + needed + " words")
	case e.Kind == LimitFrameBytes:
		b.WriteString("frame needs " + needed + " bytes")
	case e.Kind == LimitPredicateNodes:
		b.WriteString("predicate needs at least " + needed + " expanded nodes")
	case e.Kind == LimitBranchRange:
		b.WriteString("displacement of " + needed + " bytes is out of range")
	case e.Kind == LimitArguments:
		b.WriteString(needed + " arguments")
	case e.Kind == LimitCrossBlockValues:
		b.WriteString("carrying values across blocks needs " + needed + " units")
	default:
		b.WriteString(e.Kind.String() + " needs " + needed)
	}
	if e.Detail != "" {
		b.WriteString(" (" + e.Detail + ")")
	}
	if e.Limit != 0 {
		b.WriteString(", limit " + strconv.Itoa(e.Limit))
	}
	b.WriteString(": ")
	b.WriteString(ErrBackendLimit.Error())
	return b.String()
}

// Unwrap returns ErrBackendLimit.
func (e *LimitError) Unwrap() error { return ErrBackendLimit }

// limitf returns ErrBackendLimit for a backend limit without a LimitKind,
// formatted to name the limit and the values that broke it.
func limitf(format string, args ...any) error {
	return fmt.Errorf(format+": %w", append(args, ErrBackendLimit)...)
}

// stackBudgetError reports a frame and its outgoing call space of needed
// bytes above the available StackPolicy.BytesAvailable, as
// ErrStackRequired.
func stackBudgetError(needed, available int) error {
	return fmt.Errorf("call frame %d exceeds the %d bytes StackPolicy.BytesAvailable allows: %w", needed, available, ErrStackRequired)
}

// flavorName names an ABI flavor in messages.
func flavorName(f abi.Flavor) string {
	switch f {
	case abi.C:
		return "C"
	case abi.Go:
		return "Go"
	}
	return "ABI " + strconv.Itoa(int(f))
}

func entryArityError(arity int, architecture string) error {
	return &LimitError{Kind: LimitArguments, Needed: arity, Limit: abi.MaxArgumentsFor(architecture), Arch: architecture, Detail: "entry parameters"}
}

// predicateLimitError reports a predicate whose count stopped above the limit.
func predicateLimitError(detail string) error {
	return &LimitError{Kind: LimitPredicateNodes, Needed: ir.MaxPredicateNodes + 1, Limit: ir.MaxPredicateNodes, Detail: detail}
}

// distance is the byte distance between two PCs.
func distance(from, to int) int {
	if to < from {
		return from - to
	}
	return to - from
}

// callArgumentsError reports a call with count arguments where the target
// takes limit, as PreflightCall reports it, so both tiers return the same
// *LimitError.
func callArgumentsError(op ir.Opcode, count, limit int, architecture string) error {
	detail := "C call"
	switch op {
	case ir.OpSyscall:
		detail = "system call"
	case ir.OpCallGo:
		detail = "Go call"
	}
	return &LimitError{Kind: LimitArguments, Needed: count, Limit: limit, Arch: architecture, Detail: detail}
}

// callArgumentLimit mirrors abi.PreflightCall's argument-count limit.
func callArgumentLimit(spec abi.CallSpec) (int, string) {
	limit := abi.MaxArgumentsFor(spec.Architecture)
	if spec.Architecture == "" {
		limit = abi.MaxArguments()
	}
	switch {
	case spec.Kind == abi.SystemCall:
		return min(limit, 6), "system call"
	case spec.ABI == abi.Go && spec.Architecture == "":
		return abi.MaxGoCallArguments(), "Go call"
	case spec.ABI == abi.Go:
		return abi.MaxGoCallArgumentsFor(spec.Architecture), "Go call"
	}
	return limit, "C call"
}
