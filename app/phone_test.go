package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type phoneClient struct {
	t    *testing.T
	base string
	c    *http.Client
	ua   string
}

func newPhoneClient(t *testing.T, base, ua string) *phoneClient {
	jar, _ := cookiejar.New(nil)
	return &phoneClient{t: t, base: base, ua: ua, c: &http.Client{Jar: jar, Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// do sends a request as the phone's page would (X-Chimera on changes unless bare).
func (p *phoneClient) do(method, path, body string, bare bool, header ...string) (int, string, http.Header) {
	p.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, _ := http.NewRequest(method, p.base+path, rd)
	req.Header.Set("User-Agent", p.ua)
	if !bare && method != http.MethodGet {
		req.Header.Set("X-Chimera", "1")
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := p.c.Do(req)
	if err != nil {
		p.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

const iPhoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/27.1 Mobile/15E148 Safari/604.1"

// TestPairingAPhone: an unpaired phone gets only the pairing page; a code or the QR link's
// key pairs it; a paired phone gets the interface, but not what only the Mac can do.
func TestPairingAPhone(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	srv := httptest.NewServer(a.phones.guard(a.handler()))
	defer srv.Close()
	mac := httptest.NewServer(a.routes()) // the Mac's own interface, on 127.0.0.1
	defer mac.Close()
	phone := newPhoneClient(t, srv.URL, iPhoneUA)

	if code, _, h := phone.do("GET", "/", "", false); code != 303 || h.Get("Location") != "/pair" {
		t.Fatalf("unpaired GET /: %d %q, want 303 to /pair", code, h.Get("Location"))
	}
	if code, body, _ := phone.do("GET", "/pair", "", false); code != 200 || !strings.Contains(body, "Pair this phone") {
		t.Fatalf("the pairing page: %d", code)
	}
	if code, body, _ := phone.do("GET", "/api/state", "", false); code != 401 || !strings.Contains(body, "isn't paired") {
		t.Fatalf("unpaired state: %d %s", code, body)
	}
	if code, _, _ := phone.do("GET", "/manifest.webmanifest", "", false); code != 200 {
		t.Fatalf("the manifest, for a Home Screen icon: %d", code)
	}
	if code, _, _ := phone.do("GET", "/app.js", "", false); code != 303 {
		t.Fatalf("unpaired app.js: %d, want the pairing page", code)
	}
	if code, body, _ := phone.do("POST", "/api/phone/pair", `{"code":"123456"}`, false); code != 403 || !strings.Contains(body, "no pairing code waiting") {
		t.Fatalf("pairing with no code waiting: %d %s", code, body)
	}
	if code, body, _ := phone.do("GET", "/api/phone/me", "", false); code != 200 || !strings.Contains(body, `"paired":false`) {
		t.Fatalf("me, unpaired: %d %s", code, body)
	}

	// The Mac makes a code (Settings → Your phone).
	mc := newPhoneClient(t, mac.URL, "Mac")
	if code, _, _ := mc.do("POST", "/api/phone/code", "", false); code != 200 {
		t.Fatalf("a new code on the Mac: %d", code)
	}
	v := a.phones.view()
	if len(v.Code) != 6 || v.Left < 590 {
		t.Fatalf("the code: %q, %d s left", v.Code, v.Left)
	}
	if code, _, _ := phone.do("POST", "/api/phone/pair", `{"code":"`+v.Code+`"}`, true); code != 403 {
		t.Fatalf("pairing without X-Chimera: %d", code)
	}
	wrong := "000000"
	if v.Code == wrong {
		wrong = "111111"
	}
	for i := 0; i < 4; i++ {
		if code, body, _ := phone.do("POST", "/api/phone/pair", `{"code":"`+wrong+`"}`, false); code != 403 || !strings.Contains(body, "isn't the one") {
			t.Fatalf("a wrong code: %d %s", code, body)
		}
	}
	if code, body, h := phone.do("POST", "/api/phone/pair", `{"code":"`+v.Code[:3]+" "+v.Code[3:]+`"}`, false); code != 200 || !strings.Contains(body, "iPhone · Safari") {
		t.Fatalf("the right code with a space in it, after 4 wrong: %d %s", code, body)
	} else if c := h.Get("Set-Cookie"); !strings.Contains(c, "HttpOnly") || !strings.Contains(c, "SameSite=Lax") || !strings.Contains(c, "Max-Age=") {
		t.Errorf("the cookie: %s", c)
	}

	// A code pairs one phone: the same code again finds none waiting.
	if v := a.phones.view(); v.Code != "" {
		t.Errorf("Settings still shows the code that paired a phone: %q", v.Code)
	}
	again := newPhoneClient(t, srv.URL, iPhoneUA)
	if code, body, _ := again.do("POST", "/api/phone/pair", `{"code":"`+v.Code+`"}`, false); code != 403 || !strings.Contains(body, "no pairing code waiting") {
		t.Errorf("the same code for a second phone: %d %s", code, body)
	}

	// Paired: the interface and its API.
	if code, body, _ := phone.do("GET", "/", "", false); code != 200 || !strings.Contains(body, "<html") {
		t.Fatalf("paired GET /: %d", code)
	}
	if code, _, _ := phone.do("GET", "/api/state", "", false); code != 200 {
		t.Fatalf("paired state: %d", code)
	}
	if code, body, _ := phone.do("GET", "/api/phone/me", "", false); code != 200 || !strings.Contains(body, `"paired":true`) {
		t.Fatalf("me, paired: %d %s", code, body)
	}
	// The sizes its page is seen at: kept newest first, each once, shown to the Mac; only
	// from its own page, and only sizes a screen could be.
	for _, b := range []string{
		`{"w":382,"h":580,"sw":382,"sh":580,"dpr":3,"edges":"0,0,34,0"}`,
		`{"w":669,"h":867,"sw":669,"sh":867,"dpr":3}`,
		`{"w":669,"h":867,"sw":669,"sh":867,"dpr":3,"segs":"333x867+333x867","posture":"folded"}`,
		`{"w":382,"h":580,"sw":382,"sh":580,"dpr":3,"edges":"0,0,34,0"}`,
	} {
		if code, body, _ := phone.do("POST", "/api/phone/me", b, false); code != 200 {
			t.Fatalf("a size from the phone's page: %d %s", code, body)
		}
	}
	for _, c := range []struct {
		body   string
		bare   bool
		origin string
		want   int
	}{
		{`{"w":382,"h":580}`, true, "", 403},
		{`{"w":382,"h":580}`, false, "http://evil.example", 403},
		{`{"w":5,"h":580}`, false, "", 400},
		{`{"w":382,"h":580,"segs":"<b>"}`, false, "", 400},
		{`{"w":382,"h":580,"posture":"open"}`, false, "", 400},
		{`{"w":382,"h":580,"edges":"0,0,34"}`, false, "", 400},
		{`{"w":382,"h":580,"edges":"0,0,34,<b>"}`, false, "", 400},
		{`not json`, false, "", 400},
	} {
		var hdr []string
		if c.origin != "" {
			hdr = []string{"Origin", c.origin}
		}
		if code, body, _ := phone.do("POST", "/api/phone/me", c.body, c.bare, hdr...); code != c.want {
			t.Errorf("POST me %s (bare %v, origin %q): %d %s, want %d", c.body, c.bare, c.origin, code, body, c.want)
		}
	}
	unpaired := newPhoneClient(t, srv.URL, iPhoneUA)
	if code, body, _ := unpaired.do("POST", "/api/phone/me", `{"w":382,"h":580}`, false); code != 200 || !strings.Contains(body, `"paired":false`) {
		t.Errorf("a size from a phone that isn't paired: %d %s", code, body)
	}
	if devs := a.phones.view().Devices; len(devs) != 1 || len(devs[0].Screens) != 3 ||
		devs[0].Screens[0].W != 382 || devs[0].Screens[0].Edges != "0,0,34,0" || devs[0].Screens[1].Segs != "333x867+333x867" || devs[0].Screens[1].Posture != "folded" || devs[0].Screens[2].W != 669 || devs[0].Screens[2].Segs != "" {
		t.Fatalf("the sizes kept: %+v", devs)
	}
	if saved, _ := os.ReadFile(filepath.Join(a.dataDir, "phones.json")); !strings.Contains(string(saved), `"segs": "333x867+333x867"`) {
		t.Errorf("phones.json doesn't keep the sizes: %s", saved)
	}
	// What only the Mac does.
	for _, c := range []struct{ method, path, says string }{
		{"POST", "/api/quit", "Quit Chimera on the Mac"},
		{"POST", "/api/pick-folder", "folder dialog"},
		{"POST", "/api/pick-file", "file dialog"},
		{"POST", "/api/open-folder", "opens a window on the Mac"},
		{"POST", "/api/docs/open", "opens a window on the Mac"},
		{"POST", "/api/show", "opens a window on the Mac"},
		{"POST", "/api/updates/send", "updated from the computer itself"},
		{"POST", "/api/updates/install", "updated from the computer itself"},
		{"GET", "/api/window", "on the computer itself"},
		{"GET", "/api/window/line", "on the computer itself"},
		{"POST", "/api/window/answer", "on the computer itself"},
		{"POST", "/api/sessions/abc/open-page", "opens a window on the Mac"},
		{"POST", "/api/drives/eject", "Drives"},
		{"POST", "/api/live/take", "own window on the Mac"},
		{"POST", "/api/apps/chimeranode", "set on the Mac itself"},
		{"POST", "/api/programs/blender", "set on the Mac itself"},
		{"GET", "/api/phone", "paired from the Mac"}, // it holds the code
		{"GET", "/api/page-settings", "keeps its own"},
		{"PUT", "/api/page-settings", "keeps its own"},
		{"POST", "/api/page-settings/bring", "keeps its own"},
		{"POST", "/api/phone/code", "paired from the Mac"},
		{"DELETE", "/api/phone/devices/x", "paired from the Mac"},
	} {
		if code, body, _ := phone.do(c.method, c.path, "{}", false); code != 403 || !strings.Contains(body, c.says) {
			t.Errorf("%s %s from the phone: %d %s", c.method, c.path, code, body)
		}
	}
	if code, _, _ := phone.do("POST", "/api/settings", `{}`, true); code != 403 {
		t.Errorf("a change without X-Chimera: %d", code)
	}
	if code, _, _ := phone.do("POST", "/api/settings", `{}`, false, "Origin", "http://evil.example"); code != 403 {
		t.Errorf("a change from another site: %d", code)
	}
	if code, _, _ := phone.do("POST", "/api/settings", `{}`, false, "Origin", srv.URL); code != 200 {
		t.Errorf("a change from its own page: %d", code)
	}
	// A preview needs no cookie: a sandboxed page can't send one, and its token is its key.
	tok := a.previews.add("<!doctype html><p>hello</p>", "")
	stranger := newPhoneClient(t, srv.URL, iPhoneUA)
	if code, body, h := stranger.do("GET", "/preview/"+tok+"/", "", false); code != 200 || !strings.Contains(body, "hello") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("a preview without the cookie: %d %s", code, h.Get("Content-Security-Policy"))
	}
	if code, _, _ := stranger.do("GET", "/preview/"+strings.Repeat("0", 32)+"/", "", false); code != 404 {
		t.Errorf("a made-up preview: %d", code)
	}

	// The QR code's link pairs a second phone (say, the Home Screen app) with its key.
	// (That code had four wrong tries; a new one starts again from none.)
	if code, _, _ := mc.do("POST", "/api/phone/code", "", false); code != 200 {
		t.Fatalf("another code on the Mac: %d", code)
	}
	key := a.phones.pair.key
	home := newPhoneClient(t, srv.URL, iPhoneUA)
	if code, _, _ := home.do("POST", "/api/phone/pair", `{"key":"`+strings.Repeat("f", 32)+`"}`, false); code != 403 {
		t.Errorf("a wrong key: %d", code)
	}
	if code, body, _ := home.do("POST", "/api/phone/pair", `{"key":"`+key+`","app":true}`, false); code != 200 || !strings.Contains(body, "Home Screen app") {
		t.Fatalf("the link's key: %d %s", code, body)
	}
	if n := len(a.phones.view().Devices); n != 2 {
		t.Fatalf("%d phones paired, want 2", n)
	}
	saved, _ := os.ReadFile(filepath.Join(a.dataDir, "phones.json"))
	for _, c := range phone.c.Jar.Cookies(mustURL(t, srv.URL)) {
		if strings.Contains(string(saved), c.Value) {
			t.Error("phones.json holds a phone's cookie, not its hash")
		}
	}

	// Five wrong tries end a code, even for the right one after them.
	a.phones.newCode()
	code := a.phones.view().Code
	w2 := "000000"
	if code == w2 {
		w2 = "111111"
	}
	other := newPhoneClient(t, srv.URL, iPhoneUA)
	for i := 0; i < 5; i++ {
		other.do("POST", "/api/phone/pair", `{"code":"`+w2+`"}`, false)
	}
	if c, body, _ := other.do("POST", "/api/phone/pair", `{"code":"`+code+`"}`, false); c != 403 || !strings.Contains(body, "Too many") {
		t.Errorf("the right code after five wrong: %d %s", c, body)
	}
	if a.phones.view().Code != "" {
		t.Error("Settings still shows a code that can't pair")
	}
	// And a code lasts ten minutes.
	a.phones.newCode()
	a.phones.pair.until = time.Now().Add(-time.Second)
	if c, body, _ := other.do("POST", "/api/phone/pair", `{"code":"`+a.phones.pair.code+`"}`, false); c != 403 || !strings.Contains(body, "no pairing code waiting") {
		t.Errorf("an old code: %d %s", c, body)
	}

	// A phone forgets itself; the Mac removes another.
	if c, _, _ := home.do("POST", "/api/phone/forget", "", false); c != 200 {
		t.Fatalf("forget: %d", c)
	}
	if c, _, _ := home.do("GET", "/api/state", "", false); c != 401 {
		t.Errorf("after forgetting: %d", c)
	}
	devs := a.phones.view().Devices
	if len(devs) != 1 {
		t.Fatalf("%d phones after one forgot itself", len(devs))
	}
	if c, _, _ := mc.do("DELETE", "/api/phone/devices/"+devs[0].ID, "", false); c != 200 {
		t.Fatalf("the Mac removing a phone: %d", c)
	}
	if c, _, _ := phone.do("GET", "/api/state", "", false); c != 401 {
		t.Errorf("a removed phone: %d", c)
	}
	// The Mac's own interface still refuses other hosts, as before.
	req, _ := http.NewRequest("GET", mac.URL+"/api/state", nil)
	req.Host = "192.168.1.20:7470"
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 403 {
		t.Errorf("the local interface asked by another host: %v %v", err, res)
	}
}

func mustURL(t *testing.T, s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// TestThePhoneListener: switched on in Settings, Chimera listens for phones on all its
// addresses, with a code and a QR code for each; switched off, it stops.
func TestThePhoneListener(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	ln.Close()
	a.updateConfig(func(c *Config) { c.PhonePort = port })
	mac := httptest.NewServer(a.routes())
	defer mac.Close()
	defer a.phones.stop()
	mc := newPhoneClient(t, mac.URL, "Mac")
	code, body, _ := mc.do("POST", "/api/phone", `{"on":true}`, false)
	if code != 200 {
		t.Fatalf("turning it on: %d %s", code, body)
	}
	var v PhoneView
	_ = json.Unmarshal([]byte(body), &v)
	if !v.On || !v.Listening || v.Port != port || len(v.Code) != 6 {
		t.Fatalf("on: %+v", v)
	}
	for _, ad := range v.Addresses {
		if !strings.Contains(ad.Pair, "/pair?k=") || !strings.HasPrefix(ad.QR, "<svg") {
			t.Errorf("%s has no link and QR code: %+v", ad.URL, ad)
		}
	}
	phone := newPhoneClient(t, fmt.Sprintf("http://127.0.0.1:%d", port), iPhoneUA)
	if c, body, _ := phone.do("GET", "/pair", "", false); c != 200 || !strings.Contains(body, "Pair this phone") {
		t.Fatalf("the listener's pairing page: %d", c)
	}
	if c, _, _ := phone.do("GET", "/api/state", "", false); c != 401 {
		t.Fatalf("the listener without pairing: %d", c)
	}
	if !a.config().PhoneOn {
		t.Error("the setting wasn't kept")
	}
	if c, _, _ := mc.do("POST", "/api/phone", `{"on":false}`, false); c != 200 {
		t.Fatal("turning it off")
	}
	if _, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second); err == nil {
		t.Error("still listening once it's off")
	}
	if a.phones.view().Addresses[0].QR != "" {
		t.Error("a QR code while it's off")
	}
}

func TestPhoneAddressesAndNames(t *testing.T) {
	ads := phoneAddresses([]string{"studio.local"}, 7477)
	if len(ads) == 0 || ads[0].URL != "http://studio.local:7477" || ads[0].Kind != "name" {
		t.Fatalf("addresses: %+v", ads)
	}
	for _, c := range []struct {
		ua   string
		app  bool
		want string
	}{
		{iPhoneUA, false, "iPhone · Safari"},
		{iPhoneUA, true, "iPhone · Home Screen app"},
		{"Mozilla/5.0 (Linux; Android 16; Pixel 10) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Mobile Safari/537.36", false, "Android phone · Chrome"},
	} {
		if got := phoneDeviceName(c.ua, c.app); got != c.want {
			t.Errorf("%q: %q, want %q", c.ua, got, c.want)
		}
	}
}
