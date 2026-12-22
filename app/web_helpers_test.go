package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The Helpers panel: what an engine's reply handed to the person's other computers, read from its
// rounds and from the live jobs line, each helper in a color of its own (testdata/web_helpers_test.js,
// with Node).
func TestThePageShowsTheHelpersInTheirColors(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_helpers_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
