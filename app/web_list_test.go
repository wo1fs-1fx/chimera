package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The chat list's menus (app.js): a chat renamed in its row, and a group moved up or down. Node runs the page's own
// code (testdata/web_list_test.js).
func TestTheChatListsMenus(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_list_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
