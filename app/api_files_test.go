package main

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// A chat's files are served inline only when they're raster images or sounds the chat can play;
// everything else is a download.
func TestServedFileType(t *testing.T) {
	cases := []struct {
		name string
		data []byte
		want string
	}{
		{"png", []byte("\x89PNG\r\n\x1a\n0000IHDR"), "image/png"},
		{"mp3 with ID3", []byte("ID3\x04\x00\x00\x00\x00\x00\x00rest"), "audio/mpeg"},
		{"wav", []byte("RIFF\x24\x00\x00\x00WAVEfmt "), "audio/wave"},
		{"ogg", []byte("OggS\x00\x02\x00\x00\x00\x00"), "audio/ogg"},
		{"flac", []byte("fLaC\x00\x00\x00\x22"), "audio/flac"},
		{"mp4", []byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41"), "video/mp4"},
		{"webm", []byte("\x1a\x45\xdf\xa3\x9f\x42\x86\x81\x01"), "video/webm"},
		{"html", []byte("<html><script>alert(1)</script>"), "application/octet-stream"},
		{"svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "image/svg+xml"},
		{"svg with a header", []byte("\ufeff<?xml version=\"1.0\"?>\n<!-- made by hand -->\n<!DOCTYPE svg PUBLIC \"-//W3C//DTD SVG 1.1//EN\" \"http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd\" [ <!ENTITY a \"b\"> ]>\n<svg width='4'>"), "image/svg+xml"},
		{"a page with an svg in it", []byte("<html><body><svg xmlns='http://www.w3.org/2000/svg'/></body></html>"), "application/octet-stream"},
		{"words before an svg", []byte("Here it is: <svg/>"), "application/octet-stream"},
		{"svgfoo", []byte("<svgfoo>"), "application/octet-stream"},
		{"glb", []byte("glTF\x02\x00\x00\x00"), "application/octet-stream"},
	}
	for _, c := range cases {
		if got := servedFileType(c.data); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The player seeks with range requests, which http.ServeContent answers.
func TestServedSoundAnswersRanges(t *testing.T) {
	data := append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), bytes.Repeat([]byte{0xAA}, 1000)...)
	req := httptest.NewRequest("GET", "/api/files/s/a.mp3", nil)
	req.Header.Set("Range", "bytes=100-199")
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", servedFileType(data))
	http.ServeContent(w, req, "", time.Time{}, bytes.NewReader(data))
	if w.Code != http.StatusPartialContent || w.Body.Len() != 100 || w.Header().Get("Content-Type") != "audio/mpeg" {
		t.Fatalf("got %d, %d bytes, %q", w.Code, w.Body.Len(), w.Header().Get("Content-Type"))
	}
}

// Through the route a chat's files are served by: a Head's video plays inline and seeks with
// ranges (0012), and a page a Head sent still only downloads, sandboxed.
func TestAChatsVideosPlayInlineAndPagesDownload(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	s := a.sessions.New()
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	mp4 := append([]byte("\x00\x00\x00\x20ftypisom\x00\x00\x02\x00isomiso2avc1mp41"), bytes.Repeat([]byte{0}, 500)...)
	vid, err := a.sessions.SaveFile(s.ID, "clip.mp4", "video/mp4", mp4)
	if err != nil {
		t.Fatal(err)
	}
	page, _ := a.sessions.SaveFile(s.ID, "x.html", "text/html", []byte("<html><script>alert(1)</script></html>"))
	const drawn = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360"><script>alert(1)</script><rect width="9" height="9"/></svg>`
	drawing, _ := a.sessions.SaveFile(s.ID, "sign.svg", sniffMIME("sign.svg", []byte(drawn)), []byte(drawn))
	mux := http.NewServeMux()
	a.fileRoutes(mux)
	get := func(id, rng string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/files/"+s.ID+"/"+id, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, req)
		return w
	}
	w := get(vid.ID, "")
	if w.Code != 200 || w.Header().Get("Content-Type") != "video/mp4" || w.Header().Get("Content-Disposition") != "" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Body.Len() != len(mp4) {
		t.Fatalf("the video: %d %v, %d bytes", w.Code, w.Header(), w.Body.Len())
	}
	if w = get(vid.ID, "bytes=10-19"); w.Code != http.StatusPartialContent || w.Body.Len() != 10 {
		t.Fatalf("a range of it: %d, %d bytes", w.Code, w.Body.Len())
	}
	if w = get(page.ID, ""); w.Header().Get("Content-Type") != "application/octet-stream" || w.Header().Get("Content-Disposition") != "attachment" {
		t.Fatalf("a page: %v", w.Header())
	}
	// An SVG shows as a picture, whose scripts a browser never runs; opened by itself it's a file to save, sandboxed.
	if w = get(drawing.ID, ""); w.Header().Get("Content-Type") != "image/svg+xml" || w.Header().Get("Content-Disposition") != "attachment" ||
		w.Header().Get("Content-Security-Policy") != "default-src 'none'; sandbox" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("an SVG: %v", w.Header())
	}
	if drawing.MIME != "image/svg+xml" || drawing.Width != 640 || drawing.Height != 360 {
		t.Errorf("an SVG is kept as %+v", drawing)
	}
}

// A script in an SVG that a tool made runs nowhere: a chat shows the file as a picture, and whatever frames it, embeds it or
// goes to it gets a download at most. Tried in a real Chrome, where the same drawing served plainly does run its script.
func TestAToolsSVGNeverRunsItsScript(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := &App{sessions: NewSessionStore(t.TempDir())}
	s := a.sessions.New()
	var mu sync.Mutex
	ran := map[string]int{}
	mux := http.NewServeMux()
	a.fileRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	drawn := func(which string) []byte {
		at := srv.URL + "/ran?by=" + which
		return []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 640 360" width="640" height="360" onload="fetch('` + at + `')"><script>fetch('` + at + `')</script><rect width="640" height="360" style="fill:#c81e1e"/></svg>`)
	}
	mux.HandleFunc("GET /ran", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ran[r.URL.Query().Get("by")]++
	})
	mux.HandleFunc("GET /plain", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Write(drawn("plain"))
	})
	made, _ := a.sessions.SaveFile(s.ID, "sign.svg", "image/svg+xml", drawn("tool"))
	tool := srv.URL + "/api/files/" + s.ID + "/" + made.ID

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	rig, why := startPageRig(ctx, false)
	if rig == nil {
		t.Fatal(why)
	}
	defer rig.stop()
	for _, at := range []string{srv.URL + "/plain", tool} {
		page := fmt.Sprintf(`<!doctype html><html><body><img id="i" src="%[1]s"><iframe src="%[1]s"></iframe><object data="%[1]s" type="image/svg+xml"></object><embed src="%[1]s" type="image/svg+xml"></body></html>`, at)
		if run := rig.run(ctx, page, "", "", "await T.wait(1200); return document.getElementById('i').naturalWidth + ' wide'", "test"); run.Said != "640 wide" {
			t.Fatalf("%s doesn't show as a picture: %q %v", at, run.Said, run.Problems)
		}
	}
	// Going there downloads it (which this Chrome refuses), so the page is still the one it was.
	if run := rig.run(ctx, `<!doctype html><html><body>here</body></html>`, "", "", "location.href = '"+tool+"'; await T.wait(1200); return document.body.textContent", "test"); run.Said != "here" {
		t.Fatalf("a page that goes to it ends as %q %v", run.Said, run.Problems)
	}
	mu.Lock()
	defer mu.Unlock()
	if ran["tool"] != 0 {
		t.Fatalf("its script ran %d times", ran["tool"])
	}
	if ran["plain"] == 0 {
		t.Fatal("the plain one's script didn't run either: this proves nothing")
	}
}
