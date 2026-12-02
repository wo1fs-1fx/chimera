package main

import (
	"os/exec"
	"strings"
	"testing"
)

// What the chat page shows of an engine that sees pictures (engine_pictures.go): the switch,
// the pictures a message and a tool call showed it, and the window's parts
// (testdata/web_sight_test.js, with Node).
func TestThePageShowsWhatAnEngineSees(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_sight_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
