package abi

import (
	"errors"
	"slices"
	"testing"
)

func TestWasmCPUProfile(t *testing.T) {
	cpu, err := (CPUProfile{}).Resolved("wasm")
	if err != nil || cpu.Level() != "2.0" || len(cpu.AppendExtensions(nil)) != 0 {
		t.Fatalf("default: %v, %v", cpu, err)
	}
	cpu, err = (CPUProfile{Level: "2.0", Extensions: []string{"Tail-Call", "relaxed-simd", "memory64"}}).Resolved("wasm")
	if err != nil {
		t.Fatal(err)
	}
	if got := cpu.AppendExtensions(nil); !slices.Equal(got, []string{"memory64", "relaxed-simd", "tail-call"}) {
		t.Fatalf("extensions %v", got)
	}
	if !cpu.Has("tail-call") || !cpu.Has("memory64") || !cpu.Has("relaxed-simd") || cpu.Has("simd") {
		t.Fatal("Has")
	}
	for _, bad := range []CPUProfile{{Level: "3.0"}, {Level: "1.0"}, {Extensions: []string{"threads"}}, {Extensions: []string{"avx"}}} {
		if _, err := bad.Resolved("wasm"); !errors.Is(err, ErrInvalidSpec) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	if _, err := (CPUProfile{Extensions: []string{"tail-call"}}).Resolved("amd64"); !errors.Is(err, ErrInvalidSpec) {
		t.Errorf("tail-call on amd64: %v", err)
	}
}
