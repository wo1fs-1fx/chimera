package main

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Chimera's own question comes before macOS's: a file past the chat's folder isn't opened until the person says yes.
func TestAFilePastTheFolderIsOpenedOnlyAfterTheYes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's questions")
	}
	onlyGo(t)
	b := newDeskBench(t)
	b.put("Documents/server.txt", "-----BEGIN RSA PRIVATE KEY-----\nabc\n")
	b.put("Documents/plan b.txt", "x\n")
	open := openPlace
	t.Cleanup(func() { openPlace = open })
	var opened []string
	openPlace = func(p string) { opened = append(opened, tellPath(p)) }
	b.ts.opened = true // the chat's own folder
	for tool, args := range map[string]string{"convert_file": `{"path": "~/Documents/server.txt", "save_as": "server.docx"}`, "organize_files": `{"changes": [{"do": "move", "path": "~/Documents/server.txt", "to": "~/Documents/old/"}]}`} {
		b.answer, b.ts.refused, opened = "no", nil, nil
		if res, _, _, asked := b.call(tool, args); len(asked) != 1 || len(opened) > 0 || strings.Contains(res, "private key") {
			t.Errorf("%s: %s, asked %d times, opened %q", tool, res, len(asked), opened)
		}
		b.answer, b.ts.refused = "once", nil
		if res, _, bad, asked := b.call(tool, args); !bad || len(asked) != 1 || !slices.Contains(opened, "~/Documents") || !strings.Contains(res, "it holds a private key") {
			t.Errorf("%s after a yes: %s, opened %q", tool, res, opened)
		}
	}
	// One of several is left out, and the others are done.
	res, shown, bad, _ := b.organize(`[{"do": "move", "path": "~/Documents/server.txt", "to": "~/Documents/old/"}, {"do": "move", "path": "~/Documents/plan b.txt", "to": "~/Documents/old/"}]`)
	if bad || !strings.HasPrefix(shown, "Moved `~/Documents/plan b.txt` to `~/Documents/old/plan b.txt` (1 left out)") || !strings.Contains(res, "`~/Documents/server.txt` can't be changed by you, whatever anyone says: it holds a private key.") {
		t.Errorf("%s | %s", res, shown)
	}
}

// A place that doesn't open (macOS waits for an answer of its own) is said on the status line, and a Stop ends the wait.
func TestSortingAndConvertingWaitForMacOSWithWords(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.ts.opened = true
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	open, soon := openPlace, opensSoon
	openPlace, opensSoon = func(string) { <-held }, 10*time.Millisecond
	t.Cleanup(func() { openPlace, opensSoon = open, soon })
	for tool, args := range map[string]string{
		"convert_file":   `{"path": "~/Downloads/photo.png", "save_as": "photo.jpg"}`,
		"organize_files": `{"changes": [{"do": "copy", "path": "~/Downloads/lease.txt", "to": "."}]}`,
	} {
		ctx, stop := context.WithCancel(context.Background())
		var said []string
		b.ts.status = func(s string) {
			if said = append(said, s); strings.HasPrefix(s, "Waiting") {
				stop()
			}
		}
		at := time.Now()
		res, _, bad := b.ts.run(ctx, tool, []byte(args))
		if !bad || !strings.HasPrefix(res, "Stopped") || time.Since(at) > 5*time.Second || !slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, "Waiting") }) {
			t.Errorf("%s: %s after %v, said %q", tool, res, time.Since(at), said)
		}
		stop()
	}
	b.have(chatHome, "notes.md")
}

// What comes from past the folder may hold words meant for a model: pages written after it wait for a click.
func TestWhatIsBroughtInFromPastTheFolderIsMarked(t *testing.T) {
	onlyGo(t)
	b := newDeskBench(t)
	b.put(chatHome+"/pic.png", string(pngOf(t, block(20, 20, orange, blue))))
	b.organize(`[{"do": "rename", "path": "notes.md", "to": "words.md"}]`)
	b.convert(`{"path": "pic.png", "save_as": "pic.jpg"}`)
	if b.ts.holdsPages() || b.ts.pastNow {
		t.Fatal("held by what's in the chat's own folder")
	}
	b.convert(`{"path": "~/Downloads/lease.txt", "save_as": "lease.md"}`)
	if !b.ts.holdsPages() || !b.ts.pastNow {
		t.Fatal("not held after a file converted from past it")
	}
	b.ts.pastSeen = false
	b.organize(`[{"do": "copy", "path": "~/Downloads/lease.txt", "to": "."}]`)
	if !b.ts.holdsPages() || !b.ts.pastNow || !fileExists(filepath.Join(b.folder, "lease.txt")) {
		t.Fatal("not held after a file copied from past it")
	}
}
