package main

import (
	"os"
	"strings"
	"testing"
)

// A chat that's there but couldn't be written (a full disk) isn't one that doesn't exist.
func TestAChatThatCantBeWrittenIsStillThere(t *testing.T) {
	a, srv, sess, _ := chatServer(t)
	os.Chmod(a.sessions.dir, 0o555)
	defer os.Chmod(a.sessions.dir, 0o755)
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"title": "Another"}, true); code != 500 || !strings.Contains(string(b), "This chat couldn't be saved: ") {
		t.Fatalf("%d %s", code, b)
	}
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/nochatofmine", map[string]any{"title": "Another"}, true); code != 404 {
		t.Fatalf("%d %s", code, b)
	}
}
