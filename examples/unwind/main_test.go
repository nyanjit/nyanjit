package main

import (
	"strings"
	"testing"
)

// TestUnwindExample lowers f for every target; ContextExternal code is
// never run, so the test runs on any host.
func TestUnwindExample(t *testing.T) {
	for arch, want := range map[string][]string{
		"amd64":   {"DW_CFA_def_cfa r7, 8", "DW_CFA_offset_extended_sf r16, CFA-8", "DW_CFA_offset_extended_sf r3, CFA-48"},
		"386":     {"DW_CFA_def_cfa r4, 4", "DW_CFA_offset_extended_sf r8, CFA-4", "DW_CFA_offset_extended_sf r3, CFA-8"},
		"arm64":   {"DW_CFA_def_cfa r31, 0", "DW_CFA_offset_extended_sf r30, CFA-56", "DW_CFA_offset_extended_sf r19, CFA-48"},
		"riscv64": {"DW_CFA_def_cfa r2, 0", "DW_CFA_offset_extended_sf r1, CFA-48", "DW_CFA_offset_extended_sf r18, CFA-40"},
		"loong64": {"DW_CFA_def_cfa r3, 0", "DW_CFA_offset_extended_sf r1, CFA-48", "DW_CFA_offset_extended_sf r23, CFA-40"},
		"ppc64le": {"DW_CFA_def_cfa r1, 0", "DW_CFA_offset_extended_sf r65, CFA+16", "DW_CFA_offset_extended_sf r14, CFA-32"},
	} {
		t.Run(arch, func(t *testing.T) {
			var out strings.Builder
			if err := run(&out, arch); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			for _, s := range append(want, "f on "+arch, "FDE [0, ") {
				if !strings.Contains(text, s) {
					t.Errorf("output lacks %q:\n%s", s, text)
				}
			}
		})
	}
}
