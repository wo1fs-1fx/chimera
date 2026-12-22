package main

import (
	"os/exec"
	"strings"
	"testing"
)

// Every pixel icon the page asks for is there (testdata/web_icons_test.js, with Node).
func TestThePagesIconsAreAllThere(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_icons_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
