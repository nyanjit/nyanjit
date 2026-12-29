package integration

import (
	"bufio"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The Go releases whose runtime protocols nyanjit has verified (split
// prologues, Go calls of several result words, the write barrier and
// asynchronous preemption) are named in two places: the go1.N build
// constraints of the gate files, and the runtime checks of the release
// string (goregister's layoutForVersion and verifiedLayout, compile's
// asyncPreemptionRelease). verifiedGoReleaseConstraint is the range every
// gated constraint must name: the lowest verified release and the first
// unverified one.
var verifiedGoReleaseConstraint = []string{"go1.26", "go1.28"}

var goReleaseTag = regexp.MustCompile(`\bgo1\.[0-9]+\b`)

// TestVerifiedGoReleaseGates checks that every build constraint in the
// repository that names a Go release names the same verified range, so a
// new release is enabled in all gate files together (the per-release
// checklist in ARCHITECTURE.md).
func TestVerifiedGoReleaseGates(t *testing.T) {
	var gated int
	// The repository root, this package being integration/.
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".agents", ".agents-workspace", "e2e", "testdata":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "package ") {
				break
			}
			if !strings.HasPrefix(line, "//go:build ") {
				continue
			}
			tags := goReleaseTag.FindAllString(line, -1)
			if len(tags) == 0 {
				continue
			}
			gated++
			slices.Sort(tags)
			if !slices.Equal(slices.Compact(tags), verifiedGoReleaseConstraint) {
				t.Errorf("%s: %q names Go releases %v, want the verified range %v", path, line, tags, verifiedGoReleaseConstraint)
			}
		}
		return scanner.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if gated == 0 {
		t.Fatal("no gated build constraint found")
	}
}
