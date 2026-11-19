package compile

// arm64ShiftedCompare reports the extra ARM64 imm12 LSL #12 form. The
// ordinary signed 12-bit range is handled by each existing caller.
func arm64ShiftedCompare(arch string, value int64) bool {
	const limit = 4095 << 12
	return arch == "arm64" && value >= -limit && value <= limit && value&4095 == 0
}
