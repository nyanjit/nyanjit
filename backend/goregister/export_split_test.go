//go:build !nyanjit_no_goregister && ((linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64))

package goregister

import "runtime"

// SplitCheckCovers exposes splitCheckCovers to the external tests.
var SplitCheckCovers = splitCheckCovers

// ValidFrames checks frames against code as Register does.
func ValidFrames(code []byte, frames []Frame) error {
	return validFrames(layoutForVersion(runtime.Version()), code, frames)
}

// SplitPrologues reports whether this build registers Splittable frames.
const SplitPrologues = splitPrologues
