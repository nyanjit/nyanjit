//go:build (linux && (arm64 || amd64 || 386 || riscv64 || ppc64le || loong64)) || (darwin && arm64)

package compile

import (
	"fmt"
	"runtime"

	"github.com/nyanjit/nyanjit/backend/goregister"
	"github.com/nyanjit/nyanjit/backend/machine"
	targetamd64 "github.com/nyanjit/nyanjit/backend/target/amd64"
	targetarm64 "github.com/nyanjit/nyanjit/backend/target/arm64"
	targeti386 "github.com/nyanjit/nyanjit/backend/target/i386"
	targetloong64 "github.com/nyanjit/nyanjit/backend/target/loong64"
	targetppc64 "github.com/nyanjit/nyanjit/backend/target/ppc64"
	targetriscv64 "github.com/nyanjit/nyanjit/backend/target/riscv64"
)

// goUnwindFromProgram describes a native managed frame to the Go unwinder
// with the host target's GoFrame. Go calls additionally need the frame open:
// the runtime walks through it from their return PCs. slow is the PC of
// the split prologue's slow path, which runs at SP delta zero to the end of
// the code (split_prologue.go), or negative for none.
func goUnwindFromProgram(program physicalProgram, slow int) (goUnwindInfo, error) {
	return goUnwindFor(runtime.GOARCH, program, slow)
}

// goUnwindFor is goUnwindFromProgram with architecture's GoFrame, which
// describes a frame of any target (the async-safe tests check other
// targets' ranges on the host).
func goUnwindFor(architecture string, program physicalProgram, slow int) (goUnwindInfo, error) {
	var goFrame func([]machine.LocatedInstruction, int, int) (goregister.Frame, error)
	switch architecture {
	case "amd64":
		goFrame = targetamd64.GoFrame
	case "arm64":
		goFrame = targetarm64.GoFrame
	case "386":
		goFrame = targeti386.GoFrame
	case "riscv64":
		goFrame = targetriscv64.GoFrame
	case "loong64":
		goFrame = targetloong64.GoFrame
	case "ppc64le":
		goFrame = targetppc64.GoFrame
	default:
		return goUnwindInfo{}, ErrUnsupported
	}
	frame, err := goFrame(goFrameCode(&program.code), program.codeBytes, program.stackBytes)
	if err != nil {
		return goUnwindInfo{}, fmt.Errorf("%w: %w", ErrInvalidFunction, err)
	}
	point := 0
	for n := range program.code.count() {
		for point+1 < len(frame.SP) && frame.SP[point+1].PC <= program.code.pcAt(n) {
			point++
		}
		if program.code.opAt(n) == pCallGo && frame.SP[point].Delta == 0 {
			return goUnwindInfo{}, ErrStackRequired
		}
	}
	if slow >= 0 {
		if slow >= program.codeBytes || frame.SP[len(frame.SP)-1].PC > slow {
			return goUnwindInfo{}, fmt.Errorf("split prologue slow path at %d: %w", slow, ErrInvalidFunction)
		}
		// A point that repeats its predecessor's delta would end the
		// runtime's table early.
		if last := frame.SP[len(frame.SP)-1]; last.PC == slow {
			frame.SP = frame.SP[:len(frame.SP)-1]
		}
		if frame.SP[len(frame.SP)-1].Delta != 0 {
			frame.SP = append(frame.SP, goregister.SPPoint{PC: slow, Delta: 0})
		}
	}
	return goUnwindInfo{CodeBytes: frame.CodeBytes, FrameBytes: frame.FrameBytes, SP: frame.SP}, nil
}
