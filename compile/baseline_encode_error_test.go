package compile

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nyanjit/nyanjit/backend/machine"
)

// TestBaselineEncodeErrorClassification: an operand the encoder rejects for
// a validated program is a compiler bug, so it is not reported as a backend
// limit; other encoder failures and real limits keep their classes.
func TestBaselineEncodeErrorClassification(t *testing.T) {
	err := baselineEncodeError(fmt.Errorf("loong64 addi immediate 2048: %w", machine.ErrInvalidInstruction))
	if errors.Is(err, ErrBackendLimit) || errors.Is(err, ErrInvalidFunction) || errors.Is(err, ErrUnsupported) {
		t.Fatalf("invalid operand classified as a user-facing error: %v", err)
	}
	var limit *LimitError
	if errors.As(err, &limit) || !errors.Is(err, machine.ErrInvalidInstruction) {
		t.Fatalf("invalid operand error lost its cause or became a LimitError: %v", err)
	}
	limit = &LimitError{Kind: LimitBranchRange}
	if got := baselineEncodeError(limit); !errors.Is(got, ErrBackendLimit) || !errors.As(got, new(*LimitError)) {
		t.Fatalf("LimitError changed class: %v", got)
	}
	if got := baselineEncodeError(errors.New("other")); !errors.Is(got, ErrBackendLimit) {
		t.Fatalf("other encoder error lost ErrBackendLimit: %v", got)
	}
}
