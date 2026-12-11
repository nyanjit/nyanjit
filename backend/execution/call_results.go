package execution

import (
	"github.com/nyanjit/nyanjit/backend/abi"
)

// CallResults invokes the entry with raw native ABI argument words, as Call
// does, and stores its result words in results: one native word per result
// word (two for a 64-bit word on 386), narrow integers extended by kind, a
// float as its bits. It serves every entry: one result word (Call's), a C
// entry's 128-bit result (CallPair's), and a Go entry of several result
// words, whose results come back in Go's result registers (on 386 in its
// ABI0 result area) through a per-target trampoline: the call uses no
// reflection and allocates nothing beyond Call's own variadic slice, and a
// Go entry that needs a workspace gets one per call, as with Call.
// ErrResultWidth when len(results) differs from the entry's result words;
// the other errors are Call's.
//
// Like Call, it does not check pointer validity: WordPointer words travel as
// raw words, and a pointer result is a uintptr the collector does not see;
// pass arguments through Words to keep their roots alive.
//
//go:uintptrescapes
func (c *Code) CallResults(results []uintptr, args ...uintptr) error {
	if c == nil || c.entry == 0 || !c.beginCall() {
		return ErrClosed
	}
	defer c.endCall()
	return c.callResults(results, args)
}

// resultNativeWords is the number of native result words of the entry: one
// native-width word when Results is empty.
func (o *CodeOptions) resultNativeWords() int {
	words := 0
	for _, w := range o.Signature.Results {
		words += nativeWords(w)
	}
	if len(o.Signature.Results) == 0 {
		words = nativeWords(abi.Word{Bits: 64})
	}
	return words
}

// callResults is CallResults for a caller that holds an admission of c.
func (c *Code) callResults(results, args []uintptr) error {
	if len(results) != c.options.resultNativeWords() {
		return ErrResultWidth
	}
	if c.multi != nil {
		return c.callMulti(results, args)
	}
	lo, hi, err := c.callAdmitted(true, args)
	if err != nil {
		return err
	}
	lo, hi = c.result.apply(lo, hi)
	results[0] = lo
	if len(results) > 1 {
		results[1] = hi
	}
	return nil
}
