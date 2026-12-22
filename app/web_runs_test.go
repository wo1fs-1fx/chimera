package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// pageAgrees runs a check of the page's code (testdata/<script>, with Node), given what Chimera's side came to
// as a file, so the two can't drift apart.
func pageAgrees(t *testing.T, script string, given any) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	args := []string{"testdata/" + script}
	if given != nil {
		b, err := json.Marshal(given)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(t.TempDir(), "given.json")
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, p)
	}
	out, err := exec.Command(node, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// A finished run folds into one bar that says how long it thought, its tokens and how much it did
// (testdata/web_runs_test.js; the user's ask, Dec 22 2026).
func TestAFinishedRunFoldsIntoOneBar(t *testing.T) { pageAgrees(t, "web_runs_test.js", nil) }
