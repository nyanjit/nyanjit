package compile

// EngineUnit reports whether the baseline engine lowered u, for tests that
// check which path a TierOptimized function took.
func EngineUnit(u *Unit) bool { return u != nil && u.baseline != nil }
