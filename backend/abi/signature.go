package abi

import "slices"

// WordKind is the class of one word at a call boundary.
type WordKind uint8

const (
	// WordUnsigned is an integer that C conventions zero-extend. It is the
	// zero value.
	WordUnsigned WordKind = iota
	// WordSigned is an integer that C conventions sign-extend.
	WordSigned
	// WordFloat is an IEEE binary32 or binary64 pattern that travels in a
	// floating point register.
	WordFloat
	// WordPointer is a Go pointer, nil or to a live Go object, of the
	// target's pointer width. C call arguments and results reject it.
	WordPointer
)

// Word is one scalar argument or result: its kind and its width in bits,
// 8, 16, 32 or 64 (32 or 64 for WordFloat, the target's pointer width for
// WordPointer). A 128-bit integer is two 64-bit WordUnsigned words, low
// word first.
type Word struct {
	Kind WordKind
	Bits uint8
}

// Signature lists the words of a call boundary's parameters and results in
// order. A Go aggregate appears decomposed as Go's register ABI assigns it:
// a string is a pointer and a length, an interface two pointers, a slice a
// pointer and two lengths, a struct its fields.
type Signature struct {
	Params, Results []Word
}

// Equal reports whether s and t list the same words.
func (s Signature) Equal(t Signature) bool {
	return slices.Equal(s.Params, t.Params) && slices.Equal(s.Results, t.Results)
}

// Clone returns a copy of s that shares no storage with it.
func (s Signature) Clone() Signature {
	if s.Params == nil && s.Results == nil {
		return s
	}
	words := make([]Word, len(s.Params)+len(s.Results))
	n := copy(words, s.Params)
	if s.Params != nil {
		s.Params = words[:n:n]
	}
	if s.Results != nil {
		s.Results = words[n : n+copy(words[n:], s.Results) : len(words)]
	}
	return s
}

// validWord reports whether w is a well-formed word for architecture: an
// integer of 8 to 64 bits, a binary32 or binary64 float, or a pointer of the
// architecture's pointer width.
func validWord(architecture string, w Word) bool {
	switch w.Kind {
	case WordUnsigned, WordSigned:
		return w.Bits == 8 || w.Bits == 16 || w.Bits == 32 || w.Bits == 64
	case WordFloat:
		return w.Bits == 32 || w.Bits == 64
	case WordPointer:
		return w.Bits == pointerBits(architecture)
	}
	return false
}

// pointerBits is the pointer width of architecture.
func pointerBits(architecture string) uint8 {
	if architecture == "386" {
		return 32
	}
	return 64
}

// nativeWords is the number of native stack or register words w occupies on
// architecture: two for a 64-bit value on 386, otherwise one.
func nativeWords(architecture string, w Word) int {
	if architecture == "386" && w.Bits == 64 {
		return 2
	}
	return 1
}

// floatWords counts the WordFloat words of words.
func floatWords(words []Word) int {
	n := 0
	for _, w := range words {
		if w.Kind == WordFloat {
			n++
		}
	}
	return n
}

// integerPair reports whether results are the two 64-bit WordUnsigned words
// of a 128-bit integer.
func integerPair(results []Word) bool {
	return len(results) == 2 && results[0] == Word{Bits: 64} && results[1] == Word{Bits: 64}
}
