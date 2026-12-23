package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Two of the page's dialogs (app.js): a new collection's folders, and a folder's notes file, which something else may
// change meanwhile. Node runs the page's own code (testdata/web_dialogs_test.js).
func TestThePagesDialogs(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_dialogs_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
