package main

// Your phone (Settings → Your phone): Chimera on a phone on the same Wi-Fi. A second
// listener on all of this computer's addresses (phonePortDefault, 7477) serves the same
// page and API as the local one, to phones paired with a code. An unpaired request gets
// the pairing page and nothing else; a paired one carries a cookie whose SHA-256 is kept
// in phones.json. A code (6 digits, or the longer key in the QR code's link) is made on
// this computer only, lasts 10 minutes, pairs one phone and allows 5 wrong tries. What
// only makes sense at the Mac itself (its folder dialog, the Finder, drives, quitting,
// pairing more phones) is refused from a phone. Previews keep working without the cookie,
// since a sandboxed page can't send it: their token (randomID(16)) is their key. Plain
// HTTP, so for a home network, not the internet.

import (
	"context"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	phonePortDefault = 7477
	phoneCookie      = "chimera_phone"
	phoneCodeLife    = 10 * time.Minute
	phoneCodeTries   = 5
	phoneSeenEvery   = time.Minute
	phoneMax         = 20 // phones paired at once
)

// PhoneDevice is a paired phone (or tablet, or a phone's Home Screen app, which keeps
// its own cookies apart from Safari's).
type PhoneDevice struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Hash   string    `json:"hash"` // SHA-256 of its cookie
	Paired time.Time `json:"paired"`
	Seen   time.Time `json:"seen,omitempty"`
	Addr   string    `json:"addr,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	// The sizes Chimera's page was seen at on it, newest first (phone.js sends them; Settings
	// shows them), so the Duo skills can be checked against a real phone's screens.
	Screens []PhoneScreen `json:"screens,omitempty"`
}

// PhoneScreen is a size the page was seen at on a phone: its viewport in CSS px, the
// screen's, and the fold when Safari tells the page about it.
type PhoneScreen struct {
	W       int       `json:"w"`                 // innerWidth
	H       int       `json:"h"`                 // innerHeight
	SW      int       `json:"sw,omitempty"`      // screen.width
	SH      int       `json:"sh,omitempty"`      // screen.height
	DPR     float64   `json:"dpr,omitempty"`     // devicePixelRatio
	Segs    string    `json:"segs,omitempty"`    // Viewport Segments, "333x867+333x867" side by side or "951x290/951x290" stacked
	Posture string    `json:"posture,omitempty"` // Device Posture: continuous or folded
	App     bool      `json:"app,omitempty"`     // opened from the Home Screen (display-mode: standalone)
	Edges   string    `json:"edges,omitempty"`   // the edges the phone keeps (safe-area insets): "top,right,bottom,left"
	At      time.Time `json:"at"`
}

const phoneScreensMax = 12

var (
	phoneSegsRe  = regexp.MustCompile(`^\d{1,5}x\d{1,5}([+/]\d{1,5}x\d{1,5}){1,3}$`)
	phoneEdgesRe = regexp.MustCompile(`^\d{1,3},\d{1,3},\d{1,3},\d{1,3}$`)
)

// ok says whether a size a phone sent is one a screen could be.
func (s PhoneScreen) ok() bool {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	return in(s.W, 100, 8000) && in(s.H, 100, 8000) && in(s.SW, 0, 8000) && in(s.SH, 0, 8000) &&
		s.DPR >= 0 && s.DPR <= 8 && (s.Segs == "" || phoneSegsRe.MatchString(s.Segs)) &&
		(s.Posture == "" || s.Posture == "continuous" || s.Posture == "folded") &&
		(s.Edges == "" || phoneEdgesRe.MatchString(s.Edges))
}

// sameAs: the same size and fold, whenever it was seen.
func (s PhoneScreen) sameAs(o PhoneScreen) bool {
	return s.W == o.W && s.H == o.H && s.SW == o.SW && s.SH == o.SH && s.Segs == o.Segs && s.Posture == o.Posture && s.App == o.App && s.Edges == o.Edges
}

// sawScreen keeps a size a paired phone's page was seen at: newest first, each once.
func (pm *PhoneManager) sawScreen(id string, s PhoneScreen) {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for i := range pm.devices {
		d := &pm.devices[i]
		if d.ID != id {
			continue
		}
		s.At = time.Now()
		kept := []PhoneScreen{s}
		for _, o := range d.Screens {
			if !o.sameAs(s) && len(kept) < phoneScreensMax {
				kept = append(kept, o)
			}
		}
		d.Screens = kept
		pm.saveLocked()
		return
	}
}

type phonePairing struct {
	code  string // 6 digits, to type
	key   string // the QR code link's longer key
	until time.Time
	tries int
}

// PhoneManager keeps the paired phones and runs the phone listener.
type PhoneManager struct {
	app  *App
	path string

	mu      sync.Mutex
	devices []PhoneDevice
	pair    *phonePairing
	dirty   bool // a Seen to save
	srv     *http.Server
	port    int    // listening on
	err     string // why it isn't listening
	names   []string
	namesAt time.Time
}

func newPhoneManager(a *App) *PhoneManager {
	pm := &PhoneManager{app: a, path: filepath.Join(a.dataDir, "phones.json")}
	var saved struct {
		Devices []PhoneDevice `json:"devices"`
	}
	if b, err := os.ReadFile(pm.path); err == nil {
		if json.Unmarshal(b, &saved) == nil {
			pm.devices = saved.Devices
		}
	}
	return pm
}

func (pm *PhoneManager) saveLocked() {
	b, _ := json.MarshalIndent(map[string]any{"devices": pm.devices}, "", "  ")
	if err := writeFileAtomic(pm.path, b); err != nil {
		log.Printf("phones: saving: %v", err)
	}
	pm.dirty = false
	pm.app.changed(revPhones)
}

// sync starts or stops the listener to match the settings.
func (pm *PhoneManager) sync() {
	cfg := pm.app.config()
	port := cfg.PhonePort
	if port <= 0 {
		port = phonePortDefault
	}
	pm.mu.Lock()
	defer pm.mu.Unlock()
	defer pm.app.changed(revPhones)
	if !cfg.PhoneOn {
		if pm.srv != nil {
			_ = pm.srv.Close()
			pm.srv, pm.port = nil, 0
			log.Printf("phones: stopped listening")
		}
		pm.err = ""
		return
	}
	if pm.srv != nil && pm.port == port {
		return
	}
	if pm.srv != nil {
		_ = pm.srv.Close()
		pm.srv = nil
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		pm.err = fmt.Sprintf("Port %d is taken on this computer, so phones can't reach Chimera (%v).", port, err)
		pm.port = 0
		log.Printf("phones: %s", pm.err)
		return
	}
	srv := &http.Server{Handler: pm.guard(pm.app.handler()), ReadHeaderTimeout: 10 * time.Second}
	pm.srv, pm.port, pm.err = srv, port, ""
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("phones: listener stopped: %v", err)
		}
	}()
	log.Printf("phones: listening on port %d for paired phones", port)
}

// stop closes the listener (Chimera is quitting) and saves when a phone was last seen.
func (pm *PhoneManager) stop() {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	if pm.srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = pm.srv.Shutdown(ctx)
		cancel()
		pm.srv = nil
	}
	if pm.dirty {
		pm.saveLocked()
	}
}

func phoneHash(token string) string {
	h := sha256.Sum256([]byte(token))
	return hex.EncodeToString(h[:])
}

// deviceFor is the paired phone a request comes from, or nil.
func (pm *PhoneManager) deviceFor(r *http.Request) *PhoneDevice {
	c, err := r.Cookie(phoneCookie)
	if err != nil || len(c.Value) < 32 {
		return nil
	}
	h := []byte(phoneHash(c.Value))
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for i := range pm.devices {
		if subtle.ConstantTimeCompare(h, []byte(pm.devices[i].Hash)) == 1 {
			d := pm.devices[i]
			if now := time.Now(); now.Sub(d.Seen) > phoneSeenEvery {
				pm.devices[i].Seen = now
				pm.devices[i].Addr = remoteIP(r)
				pm.dirty = true
				pm.saveLocked()
			}
			return &d
		}
	}
	return nil
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type phoneKey struct{}

// phoneOf is the paired phone a request came through, or nil for the local interface.
func phoneOf(r *http.Request) *PhoneDevice {
	d, _ := r.Context().Value(phoneKey{}).(*PhoneDevice)
	return d
}

// phonePublic are the files the pairing page and a Home Screen icon need before pairing.
var phonePublic = map[string]bool{
	"/manifest.webmanifest": true, "/img/apple-touch-icon.png": true, "/img/favicon-32.png": true,
	"/img/favicon-64.png": true, "/img/icon-192.png": true, "/img/icon-512.png": true,
	"/img/icon-maskable-512.png": true, "/favicon.ico": true,
}

// guard lets paired phones through to next, and everyone else only to pairing.
func (pm *PhoneManager) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/preview/") {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		}
		switch {
		case p == "/pair" || p == "/pair/":
			pm.servePairPage(w, r)
			return
		case p == "/api/phone/pair":
			pm.handlePair(w, r)
			return
		case p == "/api/phone/me":
			pm.handleMe(w, r)
			return
		case strings.HasPrefix(p, "/preview/"): // a sandboxed page can't send the cookie: its token is its key
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), phonePreviewKey{}, true)))
			return
		case phonePublic[p] && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			next.ServeHTTP(w, r)
			return
		}
		dev := pm.deviceFor(r)
		if dev == nil {
			if (r.Method == http.MethodGet || r.Method == http.MethodHead) && !strings.HasPrefix(p, "/api/") {
				http.Redirect(w, r, "/pair", http.StatusSeeOther)
				return
			}
			writeErr(w, http.StatusUnauthorized, "This phone isn't paired with Chimera any more: open the pairing page and type the code from your Mac.")
			return
		}
		if why := phoneRefused(r); why != "" {
			writeErr(w, http.StatusForbidden, why)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if r.Header.Get("X-Chimera") != "1" || !phoneSameOrigin(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
		}
		if p == "/api/phone/forget" && r.Method == http.MethodPost {
			pm.forget(w, r, dev.ID)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), phoneKey{}, dev)))
	})
}

// phoneSameOrigin: a request that says where it comes from comes from this listener's page.
func phoneSameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	if o == "" {
		return true
	}
	u, err := url.Parse(o)
	return err == nil && strings.EqualFold(u.Host, r.Host)
}

// phoneRefused says why a paired phone can't do this, or "".
func phoneRefused(r *http.Request) string {
	p := r.URL.Path
	if p == "/api/window" || strings.HasPrefix(p, "/api/window/") { // linux_window.go
		return "That's for Chimera's window on the computer itself."
	}
	if strings.HasPrefix(p, "/v1/") {
		return "Not here."
	}
	if strings.HasPrefix(p, "/api/phone") && p != "/api/phone/forget" {
		return "Phones are paired from the Mac: Chimera → Settings → Your phone."
	}
	if strings.HasPrefix(p, "/api/page-settings") {
		return "A phone keeps its own page's settings."
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return ""
	}
	switch {
	case p == "/api/quit":
		return "Quit Chimera on the Mac itself: from your phone you couldn't open it again."
	case p == "/api/pick-folder":
		return "The folder dialog opens on the Mac: pick it there, or type the folder's path."
	case p == "/api/pick-file":
		return "The file dialog opens on the Mac: pick it there, or type the file's path."
	case p == "/api/open-folder", p == "/api/docs/open", p == "/api/show", strings.HasSuffix(p, "/open-page"):
		return "That opens a window on the Mac: do it there."
	case strings.HasPrefix(p, "/api/drives/"):
		return "Drives are set up on the Mac itself."
	case strings.HasPrefix(p, "/api/updates/"):
		return "Chimera is updated from the computer itself."
	case strings.HasPrefix(p, "/api/live/"):
		return "That's for Chimera's own window on the Mac."
	case strings.HasPrefix(p, "/api/edit3d/"):
		return "Models are edited in Chimera's window on the Mac: Chimera3D Studio runs there."
	case strings.HasPrefix(p, "/api/apps/"):
		return "Which apps models may use is set on the Mac itself: Chimera → Settings."
	case strings.HasPrefix(p, "/api/programs/"):
		return "Which programs a chat may work in is set on the Mac itself the first time: a chat's Session, under Connectors."
	}
	return ""
}

// ---------- pairing ----------

var codeRe = regexp.MustCompile(`\D`)

// handlePair pairs the phone asking with the code it typed or the key in its link.
func (pm *PhoneManager) handlePair(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeErr(w, http.StatusMethodNotAllowed, "POST a code.")
		return
	}
	if r.Header.Get("X-Chimera") != "1" || !phoneSameOrigin(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var req struct {
		Code string `json:"code"`
		Key  string `json:"key"`
		App  bool   `json:"app"` // asked from a Home Screen app
	}
	_ = readJSON(r, &req, 4096)
	code := codeRe.ReplaceAllString(req.Code, "")
	pm.mu.Lock()
	p := pm.pair
	why := ""
	switch {
	case p == nil || time.Now().After(p.until):
		why = "There's no pairing code waiting. On your Mac, open Chimera → Settings → Your phone and press New code."
	case p.tries >= phoneCodeTries:
		why = "Too many wrong codes. On your Mac, press New code in Chimera → Settings → Your phone."
	case req.Key != "" && subtle.ConstantTimeCompare([]byte(req.Key), []byte(p.key)) == 1:
	case len(code) == 6 && subtle.ConstantTimeCompare([]byte(code), []byte(p.code)) == 1:
	default:
		p.tries++
		why = "That code isn't the one on your Mac."
		if p.tries >= phoneCodeTries {
			why = "That code isn't right, and that was the last try. On your Mac, press New code."
		}
	}
	if why != "" {
		pm.mu.Unlock()
		pm.app.changed(revPhones) // the tries the code has left
		writeErr(w, http.StatusForbidden, why)
		return
	}
	token := randomID(32)
	dev := PhoneDevice{ID: randomID(6), Name: phoneDeviceName(r.UserAgent(), req.App), Hash: phoneHash(token),
		Paired: time.Now(), Seen: time.Now(), Addr: remoteIP(r), Agent: phoneClip(r.UserAgent(), 200)}
	pm.devices = append(pm.devices, dev)
	pm.pair = nil // a code pairs one phone: another (the Home Screen app, say) gets a new one
	sort.SliceStable(pm.devices, func(i, j int) bool { return pm.devices[i].Paired.After(pm.devices[j].Paired) })
	if len(pm.devices) > phoneMax {
		pm.devices = pm.devices[:phoneMax]
	}
	pm.saveLocked()
	pm.mu.Unlock()
	log.Printf("phones: paired %s (%s)", dev.Name, dev.Addr)
	http.SetCookie(w, &http.Cookie{Name: phoneCookie, Value: token, Path: "/", MaxAge: 400 * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	pm.app.notify()
	writeJSON(w, 200, map[string]any{"ok": true, "name": dev.Name})
}

func (pm *PhoneManager) handleMe(w http.ResponseWriter, r *http.Request) {
	d := pm.deviceFor(r)
	if d == nil {
		writeJSON(w, 200, map[string]any{"paired": false})
		return
	}
	if r.Method == http.MethodPost { // the size its page is seen at now (phone.js)
		if r.Header.Get("X-Chimera") != "1" || !phoneSameOrigin(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var s PhoneScreen
		if err := readJSON(r, &s, 4<<10); err != nil || !s.ok() {
			writeErr(w, 400, "That isn't a screen's size.")
			return
		}
		pm.sawScreen(d.ID, s)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	writeJSON(w, 200, map[string]any{"paired": true, "id": d.ID, "name": d.Name, "since": d.Paired})
}

func (pm *PhoneManager) forget(w http.ResponseWriter, r *http.Request, id string) {
	pm.remove(id)
	http.SetCookie(w, &http.Cookie{Name: phoneCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (pm *PhoneManager) remove(id string) bool {
	pm.mu.Lock()
	defer pm.mu.Unlock()
	for i, d := range pm.devices {
		if d.ID == id {
			pm.devices = append(pm.devices[:i], pm.devices[i+1:]...)
			pm.saveLocked()
			return true
		}
	}
	return false
}

// newCode makes a pairing code and link key, good for phoneCodeLife.
func (pm *PhoneManager) newCode() {
	n, err := crand.Int(crand.Reader, big.NewInt(1000000))
	if err != nil {
		n = big.NewInt(int64(time.Now().UnixNano() % 1000000))
	}
	digits := fmt.Sprintf("%06d", n.Int64())
	pm.mu.Lock()
	pm.pair = &phonePairing{code: digits, key: randomID(16), until: time.Now().Add(phoneCodeLife)}
	pm.mu.Unlock()
	pm.app.changed(revPhones)
}

func phoneClip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func phoneDeviceName(ua string, app bool) string {
	kind := "Phone"
	switch {
	case strings.Contains(ua, "iPhone"):
		kind = "iPhone"
	case strings.Contains(ua, "iPad"):
		kind = "iPad"
	case strings.Contains(ua, "Android") && strings.Contains(ua, "Mobile"):
		kind = "Android phone"
	case strings.Contains(ua, "Android"):
		kind = "Android tablet"
	case strings.Contains(ua, "Macintosh"):
		kind = "Mac or iPad"
	case strings.Contains(ua, "Windows"):
		kind = "Windows computer"
	}
	if app {
		return kind + " · Home Screen app"
	}
	if strings.Contains(ua, "CriOS") || strings.Contains(ua, "Chrome") {
		return kind + " · Chrome"
	}
	if strings.Contains(ua, "Safari") {
		return kind + " · Safari"
	}
	return kind
}

// ---------- what the Mac's Settings show ----------

// PhoneAddr is an address a phone can open Chimera at.
type PhoneAddr struct {
	URL  string `json:"url"`
	Kind string `json:"kind"` // name (Bonjour), lan, tailscale
	Pair string `json:"pair"` // the link with the pairing key, while a code waits
	QR   string `json:"qr,omitempty"`
}

// PhoneDeviceView is a paired phone as Settings lists it.
type PhoneDeviceView struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Paired time.Time `json:"paired"`
	Seen   time.Time `json:"seen,omitempty"`
	Addr   string    `json:"addr,omitempty"`
	// The sizes its page was seen at, newest first.
	Screens []PhoneScreen `json:"screens,omitempty"`
}

// PhoneView is Settings → Your phone.
type PhoneView struct {
	On        bool              `json:"on"`
	Listening bool              `json:"listening"`
	Port      int               `json:"port"`
	Error     string            `json:"error,omitempty"`
	Addresses []PhoneAddr       `json:"addresses"`
	Code      string            `json:"code,omitempty"`
	Left      int               `json:"left,omitempty"` // seconds the code has left
	Tries     int               `json:"tries,omitempty"`
	Devices   []PhoneDeviceView `json:"devices"`
}

func (pm *PhoneManager) view() PhoneView {
	cfg := pm.app.config()
	port := cfg.PhonePort
	if port <= 0 {
		port = phonePortDefault
	}
	names := pm.hostNames()
	pm.mu.Lock()
	v := PhoneView{On: cfg.PhoneOn, Listening: pm.srv != nil, Port: port, Error: pm.err, Devices: []PhoneDeviceView{}}
	if pm.port != 0 {
		v.Port = pm.port
	}
	var key string
	if p := pm.pair; p != nil && time.Now().Before(p.until) && p.tries < phoneCodeTries {
		v.Code, key, v.Tries = p.code, p.key, p.tries
		v.Left = int(time.Until(p.until).Seconds())
	}
	for _, d := range pm.devices {
		v.Devices = append(v.Devices, PhoneDeviceView{ID: d.ID, Name: d.Name, Paired: d.Paired, Seen: d.Seen, Addr: d.Addr,
			Screens: append([]PhoneScreen(nil), d.Screens...)})
	}
	pm.mu.Unlock()
	for _, a := range phoneAddresses(names, v.Port) {
		if key != "" && v.On {
			a.Pair = a.URL + "/pair?k=" + key
			if svg, err := qrSVG(a.Pair); err == nil {
				a.QR = svg
			}
		}
		v.Addresses = append(v.Addresses, a)
	}
	return v
}

// hostNames is this computer's Bonjour name (studio.local), looked up once a minute.
func (pm *PhoneManager) hostNames() []string {
	pm.mu.Lock()
	if time.Since(pm.namesAt) < time.Minute {
		n := pm.names
		pm.mu.Unlock()
		return n
	}
	pm.mu.Unlock()
	var names []string
	name := ""
	if runtime.GOOS == "darwin" {
		if out, err := exec.Command("scutil", "--get", "LocalHostName").Output(); err == nil {
			name = strings.TrimSpace(string(out))
		}
	}
	if name == "" {
		if h, err := os.Hostname(); err == nil {
			name, _, _ = strings.Cut(h, ".")
		}
	}
	if regexp.MustCompile(`^[A-Za-z0-9-]{1,63}$`).MatchString(name) {
		names = append(names, strings.ToLower(name)+".local")
	}
	pm.mu.Lock()
	pm.names, pm.namesAt = names, time.Now()
	pm.mu.Unlock()
	return names
}

// phoneAddresses are the addresses a phone can reach this computer at: its Bonjour name
// first, then its addresses on the local network, then Tailscale's.
func phoneAddresses(names []string, port int) []PhoneAddr {
	var out, ts []PhoneAddr
	for _, n := range names {
		out = append(out, PhoneAddr{URL: fmt.Sprintf("http://%s:%d", n, port), Kind: "name"})
	}
	ifaces, _ := net.Interfaces()
	seen := map[string]bool{}
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := ipn.IP.To4()
			if ip == nil || seen[ip.String()] {
				continue
			}
			seen[ip.String()] = true
			u := "http://" + ip.String() + ":" + strconv.Itoa(port)
			switch {
			case ip.IsPrivate():
				out = append(out, PhoneAddr{URL: u, Kind: "lan"})
			case tailscaleNet.Contains(ip):
				ts = append(ts, PhoneAddr{URL: u, Kind: "tailscale"})
			}
		}
	}
	return append(out, ts...)
}

// phoneRoutes are Settings → Your phone's routes, for the Mac's own page (a phone is
// refused them by the guard, phoneRefused).
func (a *App) phoneRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/phone", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.phones.view())
	})
	mux.HandleFunc("POST /api/phone", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On *bool `json:"on"`
		}
		_ = readJSON(r, &req, 1<<10)
		if req.On != nil {
			on := *req.On
			a.updateConfig(func(c *Config) { c.PhoneOn = on })
			a.phones.sync()
			if on {
				a.phones.newCode()
			}
		}
		writeJSON(w, 200, a.phones.view())
	})
	mux.HandleFunc("POST /api/phone/code", func(w http.ResponseWriter, r *http.Request) {
		a.phones.newCode()
		writeJSON(w, 200, a.phones.view())
	})
	mux.HandleFunc("DELETE /api/phone/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !a.phones.remove(r.PathValue("id")) {
			writeErr(w, 404, "There's no phone like that paired.")
			return
		}
		writeJSON(w, 200, a.phones.view())
	})
}

// servePairPage is the page a phone that isn't paired gets.
func (pm *PhoneManager) servePairPage(w http.ResponseWriter, r *http.Request) {
	b, err := webFS.ReadFile("web/pair.html")
	if err != nil {
		http.Error(w, "missing", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer") // the link's key stays out of anything it loads
	_, _ = w.Write(b)
}
