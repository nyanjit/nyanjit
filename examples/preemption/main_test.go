package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestPreemptionExample(t *testing.T) {
	if why := unavailable(); why != "" {
		t.Skip(why)
	}
	var out strings.Builder
	if err := run(&out, true, 10); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, "the loop returned") || !strings.Contains(text, "ticked 10 times") {
		t.Fatalf("unexpected output:\n%s", text)
	}
	t.Log(out.String())
}

// TestPreemptionControl runs the unmarked loop in a child process (this test
// binary again, TestPreemptionChild) and checks that it does not return.
func TestPreemptionControl(t *testing.T) {
	if why := unavailable(); why != "" {
		t.Skip(why)
	}
	if testing.Short() {
		t.Skip("spins a child process for two seconds")
	}
	if os.Getenv("QEMU_LD_PREFIX") != "" || os.Getenv("QEMU_CPU") != "" {
		t.Skip("QEMU user mode does not run a child test binary")
	}
	var out strings.Builder
	if err := control(&out, []string{os.Args[0], "-test.run=^TestPreemptionChild$"}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	t.Log(out.String())
}

// TestPreemptionChild is TestPreemptionControl's child: it never returns.
func TestPreemptionChild(t *testing.T) {
	if os.Getenv(childEnv) == "" {
		t.Skip("run by TestPreemptionControl")
	}
	if err := run(os.Stdout, false, 10); err != nil {
		t.Fatal(err)
	}
}
