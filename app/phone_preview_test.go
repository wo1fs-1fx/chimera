package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestChimerasKeyScriptGoesFirst: withPhoneScript puts the script right after <head>, else
// <html>, else the doctype, else at the very start, once, and changes nothing else.
func TestChimerasKeyScriptGoesFirst(t *testing.T) {
	for _, c := range []struct{ page, after string }{
		{`<!doctype html><html lang="en"><head><meta charset="utf-8"><script>go()</script>`, `<head>`},
		{"<!DOCTYPE html>\n<HTML><HEAD data-x=\"1\"><title>t</title>", `<HEAD data-x="1">`},
		{`<html><header>not the head</header><canvas></canvas>`, `<html>`},
		{`<!doctype html><canvas id=c></canvas><script>draw()</script>`, `<!doctype html>`},
		{"  <!DOCTYPE html >\n<p>x", `<!DOCTYPE html >`},
		{`<canvas id=c></canvas><script>draw()</script>`, ``},
	} {
		out := withPhoneScript(c.page)
		at := strings.Index(out, phonePageScript)
		if at < 0 || strings.Count(out, phonePageScript) != 1 {
			t.Fatalf("not once in %q", c.page)
		}
		if strings.Replace(out, phonePageScript, "", 1) != c.page {
			t.Errorf("the page changed beyond the script: %q", out)
		}
		if !strings.HasSuffix(out[:at], c.after) || (c.after == "" && at != 0) {
			t.Errorf("%q: the script comes after %q, want after %q", c.page, out[:at], c.after)
		}
	}
	for name, want := range map[string]bool{"a.html": true, "b/Level.HTM": true, "game.js": false, "notes.html.txt": false, "style.css": false} {
		if isPageFile(name) != want {
			t.Errorf("isPageFile(%q) = %v", name, !want)
		}
	}
}

// TestAPhonesPagesGetChimerasKeyScript: a page shown through the phone listener starts with
// Chimera's key script (so the chat's thumb controls can play a game written for a keyboard);
// the Mac's own previews, and a page's other files, are served exactly as written.
func TestAPhonesPagesGetChimerasKeyScript(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.phones.guard(a.handler()))
	defer srv.Close()
	mac := httptest.NewServer(a.routes())
	defer mac.Close()
	phone := newPhoneClient(t, srv.URL, iPhoneUA) // a preview's token is its key: no cookie needed
	onMac := newPhoneClient(t, mac.URL, "Mac")

	page := "<!doctype html><html><head><title>Run</title></head><body><canvas></canvas><script src=\"game.js\"></script></body></html>"
	script := "addEventListener('keydown', (e) => go(e.code));"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "levels"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": page, "levels/two.HTM": page, "game.js": script} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	shown := a.previews.add(page, dir)               // a page from a reply, its files beside it in the chat's folder
	written := a.previews.addFile("index.html", dir) // a page a model wrote with its tools, read from the folder
	for _, c := range []struct {
		what, path string
		client     *phoneClient
		want       string
	}{
		{"a reply's page on the phone", "/preview/" + shown + "/", phone, withPhoneScript(page)},
		{"a reply's page on the Mac", "/preview/" + shown + "/", onMac, page},
		{"a page in its folder on the phone", "/preview/" + shown + "/levels/two.HTM", phone, withPhoneScript(page)},
		{"a page in its folder on the Mac", "/preview/" + shown + "/levels/two.HTM", onMac, page},
		{"the page's script on the phone", "/preview/" + shown + "/game.js", phone, script},
		{"a page a model wrote, on the phone", "/preview/" + written + "/", phone, withPhoneScript(page)},
		{"a page a model wrote, on the Mac", "/preview/" + written + "/", onMac, page},
	} {
		code, body, h := c.client.do("GET", c.path, "", false)
		if code != 200 || body != c.want {
			t.Errorf("%s: %d, %d bytes, want %d", c.what, code, len(body), len(c.want))
		}
		if !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
			t.Errorf("%s: not sandboxed (%q)", c.what, h.Get("Content-Security-Policy"))
		}
		if strings.HasSuffix(c.path, ".HTM") && !strings.HasPrefix(h.Get("Content-Type"), "text/html") {
			t.Errorf("%s: served as %q", c.what, h.Get("Content-Type"))
		}
	}
}
