package compile

import "github.com/moriyoshi/nyanjit/ir"

// ProgramSegments exposes the segment splitter to package compile_test.
var ProgramSegments = programSegments

// AllocationCheckEnabled reports whether the allocation checker is built in,
// which keeps the baseline tier's vectors scalar.
const AllocationCheckEnabled = allocationCheckEnabled

// SealSegments seals the concatenation of segs as a TierOptimized Stream
// does, which rejects what ir.Seal rejects.
func SealSegments(segs []ir.Segment) error {
	r := getSegmentRecorder()
	defer putSegmentRecorder(r)
	for i := range segs {
		if err := r.segment(&segs[i]); err != nil {
			return err
		}
	}
	_, err := r.sealed()
	return err
}
