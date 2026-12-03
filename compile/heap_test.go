package compile_test

// onHeap returns p after making it escape to the heap. A test that hands
// generated code (or irinterp) the address of a Go buffer as an integer
// allocates the buffer through it, or passes it the array's address: a
// buffer on the goroutine stack moves when the stack grows during the call,
// and the stores then land in the old stack.
func onHeap[T any](p T) T {
	heapEscape(p)
	return p
}

// heapEscape is called through a variable, so its argument escapes.
var heapEscape = func(any) {}
