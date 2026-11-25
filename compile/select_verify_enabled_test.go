package compile

// The package's tests, in both test packages, run the selection verifier
// that production builds skip.
func init() { selectionVerifyEnabled = true }
