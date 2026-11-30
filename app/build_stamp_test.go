package main

import (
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
