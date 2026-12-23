package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The page inside Chimera's own window (window/): what it says there that a browser's page doesn't, what it says
// you'd lose if the window went now, WebKit, which draws it there, set to draw it as Chrome did, and the pages in chats
// that wait for a click since they may keep it from answering. Node runs the page's own code (testdata/web_in_app_test.js,
// web_unsaved_test.js, web_webkit_test.js, web_held_test.js and web_drops_test.js).
func TestThePageInChimerasOwnWindow(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	for _, f := range []string{"web_in_app_test.js", "web_unsaved_test.js", "web_webkit_test.js", "web_held_test.js", "web_drops_test.js"} {
		out, err := exec.Command(node, "testdata/"+f).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", f, err, out)
		}
		t.Logf("%s: %s", f, strings.TrimSpace(string(out)))
	}
}
