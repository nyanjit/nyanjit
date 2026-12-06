package backend

import "testing"

// TestNoRegister checks that NoRegister lies outside the general and vector
// register ordinals, so no target can name it.
func TestNoRegister(t *testing.T) {
	if NoRegister < 128 || IsVectorRegister(NoRegister) {
		t.Fatalf("NoRegister %d overlaps the register ordinals", NoRegister)
	}
}
