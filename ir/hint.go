package ir

import "github.com/nyanjit/nyanjit/backend/op"

// HintKind names the processor hint of OpHint; see op.HintKind.
type HintKind = op.HintKind

const (
	HintSpinPause = op.HintSpinPause
	HintNop       = op.HintNop
)
