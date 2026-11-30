package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// The page's 3D logo (web/chimera-3d, played by chimera-logo-3d.js): every clip the
// player can ask for is in the app and goes out as video on any system (Windows and
// Linux don't always know .webm and .mov), with ranges, which Safari asks for; and the
// stills it shows with reduced motion are there too.
func TestThe3DLogosClipsAreServedAsVideo(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.routes())
	t.Cleanup(srv.Close)
	get := func(path, rng string) (int, string, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+"/"+path, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, res.Header.Get("Content-Type"), string(b)
	}

	code, _, page := get("", "")
	if code != 200 || !strings.Contains(page, `<script src="chimera-3d/chimera-logo-3d.js"></script>`) ||
		strings.Index(page, "chimera-logo-3d.js") > strings.Index(page, `<script src="app.js">`) {
		t.Fatalf("the page loads the player before app.js: %d", code)
	}
	code, _, js := get("chimera-3d/chimera-logo-3d.js", "")
	if code != 200 {
		t.Fatalf("the player: %d", code)
	}
	clips := regexp.MustCompile(`(\w+): \['(?:loop|once)', \d+\]`).FindAllStringSubmatch(js, -1)
	if len(clips) != 20 {
		t.Fatalf("the player lists %d clips, want 20", len(clips))
	}
	for _, c := range clips {
		if code, ct, b := get("chimera-3d/webm/"+c[1]+".webm", ""); code != 200 || ct != "video/webm" || len(b) < 1000 {
			t.Errorf("%s.webm: %d %q, %d bytes", c[1], code, ct, len(b))
		}
		if code, ct, b := get("chimera-3d/hevc/"+c[1]+".mov", "bytes=0-99"); code != 206 || ct != "video/quicktime" || len(b) != 100 {
			t.Errorf("%s.mov from a range: %d %q, %d bytes", c[1], code, ct, len(b))
		}
	}
	// The stills: each pose of the switch and the lit logo (reduced motion), and the header's mark.
	for _, s := range []string{"sw_disconnected", "sw_connecting", "sw_connected", "sw_draining", "sw_paused", "logo_lit", "brand-mark@1x", "brand-mark@2x", "brand-mark@3x"} {
		if code, ct, b := get("chimera-3d/stills/"+s+".png", ""); code != 200 || ct != "image/png" || !strings.HasPrefix(b, "\x89PNG") {
			t.Errorf("%s.png: %d %q", s, code, ct)
		}
	}
	// The WebP set isn't shipped: the page keeps its SVG marks where neither video plays.
	if code, _, _ := get("chimera-3d/webp/logo_spin_loop.webp", ""); code != 404 {
		t.Errorf("the WebP set is shipped after all: %d", code)
	}
}
