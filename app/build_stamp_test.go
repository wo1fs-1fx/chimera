package main

import (
	"os"
	"regexp"
	"testing"
	"time"
)

// A build knows when it was made: build.sh's stamp, else its own file's time, as the
// logo's small text shows it.
func TestABuildKnowsWhenItWasMade(t *testing.T) {
	b := builtWords()
	when, err := time.Parse(time.RFC3339, b)
	if err != nil || when.IsZero() || time.Since(when) < 0 || time.Since(when) > 24*time.Hour {
		t.Fatalf("this test build says it was made %q", b)
	}
}

// Every update has a number of its own, so that people can keep track of them: the front page, the guide and the newest
// part of the release notes name the one this code will be.
func TestEveryUpdateHasItsNumberAndItsNotes(t *testing.T) {
	for file, says := range map[string]string{
		"../README.md":     `<h1 align="center">Chimera (\S+)</h1>`,
		"../docs/guide.md": `Put the same version on all your computers \((\S+) now`,
		"../CHANGELOG.md":  `(?m)^### (\d+\.\d+\.\d+)[: ]`,
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Skipf("only the code is here: %v", err)
		}
		if m := regexp.MustCompile(says).FindSubmatch(b); m == nil || string(m[1]) != Version {
			t.Errorf("%s is about %q, and this is Chimera %s", file, m, Version)
		}
	}
	b, _ := os.ReadFile("../CHANGELOG.md")
	if row := regexp.MustCompile(`(?m)^\| \*\*(\S+)\*\* \| [^|]+ \| [^|]{8,} \|$`).FindSubmatch(b); row == nil || string(row[1]) != Version {
		t.Errorf("the list of versions starts with %q", row)
	}
}
