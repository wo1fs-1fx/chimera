package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The page draws only what's seen (web/awake.js): news draws the view that shows, a page nobody can see draws
// nothing and plays nothing, and each goes on where it was once it's seen. Node runs the page's own code
// (testdata/web_awake_test.js); tests/window/still.py counts it in a browser.
func TestThePageDrawsOnlyWhatsSeen(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_awake_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
