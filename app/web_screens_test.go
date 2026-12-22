package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The small screens in the Helpers panel: each plays what a helper does, closes in on its status light and
// opens again (testdata/web_screens_test.js, with Node).
func TestTheHelpersScreensTurnIntoTheirLights(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_screens_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
