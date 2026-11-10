package riscv64

import "testing"

func TestRegisterViews(t *testing.T) {
	for n := range uint32(32) {
		if !validRegister(gp, n) || !validRegister(fp, n) || registerViews[gp][n].file == registerViews[fp][n].file {
			t.Fatalf("files at %d", n)
		}
	}
	if registerViews[gp][0].file != 2 || registerName(gp, 0) != "x0" {
		t.Fatal("x0 is fixed zero")
	}
}
