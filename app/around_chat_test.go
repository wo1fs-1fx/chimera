package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A chat that's there but couldn't be written (a full disk) isn't one that doesn't exist.
func TestAChatThatCantBeWrittenIsStillThere(t *testing.T) {
	a, srv, sess, _ := chatServer(t)
	os.MkdirAll(filepath.Join(a.sessions.dir, "files"), 0o755)
	os.Chmod(a.sessions.dir, 0o555)
	defer os.Chmod(a.sessions.dir, 0o755)
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/"+sess.ID, map[string]any{"title": "Another"}, true); code != 500 || !strings.Contains(string(b), "Couldn't save that: its permissions don't let Chimera at it.") {
		t.Fatalf("%d %s", code, b)
	}
	// Nor is it said to be deleted, and it keeps its pictures.
	pic := filepath.Join(a.sessions.dir, "files", sess.ID, "a.png")
	os.MkdirAll(filepath.Dir(pic), 0o755)
	os.WriteFile(pic, []byte("x"), 0o644)
	if code, _, b := call(t, srv, "POST", "/api/sessions/delete", map[string]any{"ids": []string{sess.ID}}, true); code != 500 || !strings.Contains(string(b), "Couldn't delete that: its permissions don't let Chimera at it.") {
		t.Fatalf("%d %s", code, b)
	}
	if _, err := os.Stat(pic); err != nil {
		t.Fatal(err)
	}
	if code, _, b := call(t, srv, "PATCH", "/api/sessions/nochatofmine", map[string]any{"title": "Another"}, true); code != 404 {
		t.Fatalf("%d %s", code, b)
	}
}
