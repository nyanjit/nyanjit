package compile

// SetWasmSlotFolds turns the Wasm emitter's stack slot folds on or off,
// for the size comparison of compile_test, and returns the old setting.
func SetWasmSlotFolds(on bool) bool {
	old := wasmSlotFoldEnabled
	wasmSlotFoldEnabled = on
	return old
}
