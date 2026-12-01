package target_test

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/moriyoshi/nyanjit/backend/abi"
	"github.com/moriyoshi/nyanjit/backend/machine"
	"github.com/moriyoshi/nyanjit/backend/target/amd64"
	"github.com/moriyoshi/nyanjit/backend/target/arm64"
	"github.com/moriyoshi/nyanjit/backend/target/i386"
	"github.com/moriyoshi/nyanjit/backend/target/ppc64"
	"golang.org/x/arch/arm64/arm64asm"
)

func overlayListing(t *testing.T, dir string, ins machine.Instruction, row formRow) (string, error) {
	t.Helper()
	if dir == "ppc64" {
		profile, _ := abi.NewPPC64Profile("ppc64le", abi.C)
		level := abi.PPC64Power8
		if row.ppcLevel != 0 {
			level = row.ppcLevel
		}
		e, err := ppc64.NewEmitterForCPU(profile, abi.StackPlatform, false, level)
		if err != nil {
			t.Fatal(err)
		}
		a := ppc64.NewTextAssembler()
		if ins.Op == machine.OpLiteralData {
			return a.Text(), a.Data(ins.Data)
		}
		code, err := e.Expand(ins, 0)
		if err != nil {
			return "", err
		}
		for _, i := range code {
			if err = a.Visit(i); err != nil {
				return "", err
			}
		}
		return a.Text(), nil
	}
	var a interface {
		machine.Assembler
		Text() string
		Err() error
	}
	switch dir {
	case "arm64":
		e := arm64.NewTextAssembler(abi.StackPlatform, 0)
		if row.lse {
			cpu, _ := (abi.CPUProfile{Extensions: []string{"lse"}}).Resolved("arm64")
			e.WithCPU(cpu)
		}
		a = e
	case "amd64":
		a = amd64.NewTextAssembler(abi.StackPlatform, 0)
	case "i386":
		a = i386.NewTextAssembler(abi.StackPlatform)
	default:
		t.Fatal(dir)
	}
	if err := machine.Visit(ins, a); err != nil {
		return "", err
	}
	return a.Text(), a.Err()
}

// Mutate each physical register field of every accepted documented form,
// including unused fields. The latter must keep being ignored. Both paths
// must agree on overlays as well as on any instruction-specific alias rules.
func TestDocumentedRegisterOverlays(t *testing.T) {
	badARM := regexp.MustCompile(`\b[WX]31\b`)
	count := 0
	for _, target := range formTargets(t) {
		if target.dir != "arm64" && target.dir != "ppc64" && target.dir != "amd64" && target.dir != "i386" {
			continue
		}
		rows, err := readForms(target.dir + "/FORMS.md")
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if _, err := strconv.Atoi(row.bytes); err != nil {
				continue
			}
			base, err := parseForm(row.opcode, row.example)
			if err != nil {
				t.Fatal(err)
			}
			configured := target
			if row.ppcLevel != 0 {
				configured = ppcFormTarget(t, row.ppcLevel)
			}
			if row.lse {
				cpu, _ := (abi.CPUProfile{Extensions: []string{"lse"}}).Resolved("arm64")
				configured.assemble = visitTarget(func() interface {
					machine.Assembler
					Bytes() []byte
					Err() error
				} {
					return arm64.NewByteAssembler(abi.StackPlatform, 0).WithCPU(cpu)
				})
			}
			numbers := []uint64{31}
			if target.dir == "ppc64" {
				numbers = []uint64{0}
			}
			if target.dir == "amd64" || target.dir == "i386" {
				numbers = []uint64{4, 5, 6, 7, 8, 12}
			}
			for _, field := range []string{"A", "B", "C", "D", "E", "HighA", "HighB", "HighC"} {
				for _, number := range numbers {
					ins := base
					reflect.ValueOf(&ins).Elem().FieldByName(field).SetUint(number)
					code, be := configured.assemble(ins)
					listing, te := overlayListing(t, target.dir, ins, row)
					count++
					where := fmt.Sprintf("%s:%d %s=%d", target.dir, row.line, field, number)
					if (be == nil) != (te == nil) {
						t.Errorf("%s bytes=%v text=%v", where, be, te)
					}
					if te == nil && target.dir == "arm64" {
						checkARMOverlayEncoding(t, where, code, listing)
					}
					if te == nil && target.dir == "arm64" && badARM.MatchString(listing) {
						t.Errorf("%s unnamed overlay: %s", where, listing)
					}
					if te == nil && strings.Contains(listing, "%!") {
						t.Errorf("%s malformed listing: %s", where, listing)
					}
				}
			}
		}
	}
	t.Logf("%d documented-form register mutations", count)
}

func TestRegisterViewSizeAllocations(t *testing.T) {
	for _, target := range formTargets(t) {
		t.Run(target.dir, func(t *testing.T) {
			ins := machine.Instruction{Op: machine.OpMove, A: 3, B: 2}
			target.size(ins)
			n := testing.AllocsPerRun(1000, func() {
				if target.size(ins) == 0 {
					panic("invalid fixture")
				}
			})
			if n != 0 {
				t.Fatalf("size allocated %g times", n)
			}
		})
	}
}

// The ISA decoder independently identifies SP fields. Alias mnemonics can
// omit implicit ZR operands, but never omit an explicit SP operand.
func checkARMOverlayEncoding(t *testing.T, where string, code []byte, listing string) {
	t.Helper()
	sp := armSPNames
	for _, line := range strings.Split(strings.TrimSpace(listing), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[1], ".") {
			continue
		}
		pc, err := strconv.ParseUint(fields[0], 16, 32)
		if err != nil || int(pc)+4 > len(code) {
			continue
		}
		inst, err := arm64asm.Decode(code[pc : pc+4])
		if err != nil {
			continue
		}
		want := sp.FindAllString(inst.String(), -1)
		got := sp.FindAllString(line, -1)
		if fmt.Sprint(want) != fmt.Sprint(got) {
			t.Errorf("%s at %x: SP view %v, decoder %v (%v), listing %s", where, pc, got, want, inst, line)
		}
	}
}

var armSPNames = regexp.MustCompile(`\bW?SP\b`)
