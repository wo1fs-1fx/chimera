package main

import (
	"os/exec"
	"testing"
)

// The computers' marks: no two go through the same motion at once, a new task soon shows as its icon, and nothing runs once
// nothing moves (testdata/web_marks_test.js, with Node).
func TestTheComputersMarks(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	out, err := exec.Command(node, "testdata/web_marks_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

// The marks' frames are what packaging/marks-make.js makes: nobody has changed them by hand.
func TestTheMarksFramesAreMade(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	out, err := exec.Command(node, "packaging/marks-make.js", "check").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
