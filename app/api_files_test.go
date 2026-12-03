package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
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
		{"svg", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"), "application/octet-stream"},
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
}
