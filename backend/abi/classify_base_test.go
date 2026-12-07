package abi_test

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
)

// testdata/classify_base.txt.gz records, for each architecture, flavor,
// argument word shape and float placement, the entry layout and the
// outbound call effect that the tree before Signatures computed (the
// compiler's entry layout with its float rewrite, and abi.PreflightCall
// with ArgumentCount, ArgumentWords and a float bit mask). Lines are
//
//	E|arch|flavor|words|floats|ok|arguments|result
//	C|arch|kind|flavor|words|floats|ok|argument registers|arguments|result register|result|effects
//
// or end in ERR. words has one digit per argument, its native word count;
// floats is the old mask in hex: bit i marks argument i, bits 62 and 63 a
// binary32 or binary64 result.

const (
	oldResult32 = uint64(1) << 62
	oldResult64 = uint64(1) << 63
)

// baseSignature converts an old shape to its Signature: a float-marked
// argument is a WordFloat, others WordUnsigned, each of its native words'
// width (64 bits on 64-bit targets), and one result word.
func baseSignature(arch, words string, floats uint64) abi.Signature {
	var sig abi.Signature
	sig.Params = []abi.Word{}
	for i, c := range words {
		w := abi.Word{Bits: 64}
		if arch == "386" && c == '1' {
			w.Bits = 32
		}
		if floats&(1<<i) != 0 {
			w.Kind = abi.WordFloat
		}
		sig.Params = append(sig.Params, w)
	}
	switch {
	case floats&oldResult32 != 0:
		sig.Results = []abi.Word{{Kind: abi.WordFloat, Bits: 32}}
	case floats&oldResult64 != 0:
		sig.Results = []abi.Word{{Kind: abi.WordFloat, Bits: 64}}
	default:
		sig.Results = []abi.Word{{Bits: 64}}
	}
	return sig
}

func formatLocation(v abi.ValueLocation) string {
	var parts []string
	for _, w := range v.Words {
		switch w.Storage {
		case abi.Register:
			parts = append(parts, "r:"+w.Register)
		case abi.Stack:
			parts = append(parts, fmt.Sprintf("s:%d", w.StackOffset))
		default:
			parts = append(parts, fmt.Sprintf("f:%d", w.Slot))
		}
	}
	return strings.Join(parts, "+")
}

func formatLocations(vs []abi.ValueLocation) string {
	var parts []string
	for _, v := range vs {
		parts = append(parts, formatLocation(v))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// TestClassificationMatchesBase checks that ClassifyEntry and PreflightCall
// with Signatures place every word where the old interfaces did.
func TestClassificationMatchesBase(t *testing.T) {
	file, err := os.Open("testdata/classify_base.txt.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 1<<16), 1<<20)
	lines := 0
	for scanner.Scan() {
		lines++
		line := scanner.Text()
		f := strings.Split(line, "|")
		atoi := func(s string) int {
			n, err := strconv.Atoi(s)
			if err != nil {
				t.Fatalf("%s: %v", line, err)
			}
			return n
		}
		switch f[0] {
		case "E":
			arch, flavor, words := f[1], abi.Flavor(atoi(f[2])), f[3]
			floats, _ := strconv.ParseUint(f[4], 16, 64)
			layout, err := abi.ClassifyEntry(arch, flavor, baseSignature(arch, words, floats))
			if f[5] == "ERR" {
				if err == nil {
					t.Errorf("%s: classified %+v, want an error", line, layout)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", line, err)
				continue
			}
			if got := formatLocations(layout.Arguments); got != f[6] {
				t.Errorf("%s: arguments %s", line, got)
			}
			if len(layout.Results) != 1 || formatLocation(layout.Results[0]) != f[7] {
				t.Errorf("%s: results %s", line, formatLocations(layout.Results))
			}
		case "C":
			arch, kind, flavor, words := f[1], abi.CallKind(atoi(f[2])), abi.Flavor(atoi(f[3])), f[4]
			floats, _ := strconv.ParseUint(f[5], 16, 64)
			effect, err := abi.PreflightCall(abi.CallSpec{Architecture: arch, Kind: kind, ABI: flavor, Signature: baseSignature(arch, words, floats)})
			if f[6] == "ERR" {
				if err == nil {
					t.Errorf("%s: preflight %+v, want an error", line, effect)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", line, err)
				continue
			}
			rest := fmt.Sprintf("%v/%v/%v/%s/%v/%v/%v/%v/%d/%d", effect.ClobberedRegisters, effect.ClobberedFPRegisters, effect.ClobberedSpecialRegisters,
				effect.NumberRegister, effect.FlagsClobbered, effect.MayReadMemory, effect.MayWriteMemory, effect.RequiresCallStack, effect.StackAlignment, effect.Precision)
			if got := strings.Join(effect.ArgumentRegisters, ","); got != f[7] {
				t.Errorf("%s: argument registers %s", line, got)
			}
			if got := formatLocations(effect.ArgumentLocations); got != f[8] {
				t.Errorf("%s: arguments %s", line, got)
			}
			if len(effect.ResultLocations) != 1 || formatLocation(effect.ResultLocations[0]) != f[10] {
				t.Errorf("%s: results %s", line, formatLocations(effect.ResultLocations))
			}
			// The old 386 effects left ResultRegister empty for an x87 result.
			if len(effect.ResultRegisters) != 1 || f[9] != "" && effect.ResultRegisters[0] != f[9] {
				t.Errorf("%s: result registers %v", line, effect.ResultRegisters)
			}
			if rest != f[11] {
				t.Errorf("%s: effects %s", line, rest)
			}
			if !effect.Signature.Equal(baseSignature(arch, words, floats)) {
				t.Errorf("%s: effect signature %+v", line, effect.Signature)
			}
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if lines < 4000 {
		t.Fatalf("%d lines", lines)
	}
}
