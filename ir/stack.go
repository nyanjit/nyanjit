package ir

// maxStackAreaBytes bounds one stack area and the sum of a function's areas.
// Target frame budgets are tighter.
const maxStackAreaBytes = 1 << 16

// StackArea is fixed-size, function-lifetime storage that OpStackAddress
// addresses. It is zeroed when the function is entered, unless the function
// is lowered with compile.Func.SkipStackAreaZeroing.
type StackArea struct {
	Bytes int // 1 … 1<<16
	Align int // a power of two, 1 … 1<<16; targets accept up to 2048
}

func validateStackAreas(areas []StackArea) error {
	total := 0
	for i, area := range areas {
		if area.Bytes < 1 || area.Bytes > maxStackAreaBytes {
			return invalidRule("stack area %d: size %d is not 1 to %d bytes", i, area.Bytes, maxStackAreaBytes)
		}
		if area.Align < 1 || area.Align > maxStackAreaBytes || area.Align&(area.Align-1) != 0 {
			return invalidRule("stack area %d: alignment %d is not a power of two from 1 to %d", i, area.Align, maxStackAreaBytes)
		}
		total += area.Bytes
		if total > maxStackAreaBytes {
			return invalidRule("stack areas need %d bytes, more than %d", total, maxStackAreaBytes)
		}
	}
	return nil
}

// StackAreas returns the borrowed, read-only stack area table.
func (p *SealedProgram) StackAreas() []StackArea { return p.program().StackAreas }
