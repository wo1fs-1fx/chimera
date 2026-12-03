package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Each chat answers with its own model, and the page decides which (testdata/web_model_test.js,
// with Node): opening a chat puts the picker on the model its newest reply came from, when that's
// offered, so a chat continued on a phone (whose picker starts on Best available) goes on with it.
func TestThePageKeepsEachChatsModel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_model_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
