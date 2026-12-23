package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The Romulus & Remus panel under a reply, in every way the two can end (testdata/web_twins_test.js, with Node).
func TestThePageShowsRomulusAndRemus(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_twins_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
