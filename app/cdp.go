package main

// A small client for Chrome's DevTools protocol, for check_page (engine_tools_page.go):
// headless Chrome started with a fresh profile, a WebSocket to one of its pages (the
// standard library has none, so this is a minimal client: text frames, fragments,
// ping, close), and calls with their answers matched by id, events in order on a
// channel. tests/screenshots/cdp.py is the same thing in Python.

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// cdpMsg is a message from Chrome: an answer (ID set) or an event (Method set).
type cdpMsg struct {
	ID     int64           `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

// cdpConn is one WebSocket to a page's DevTools.
type cdpConn struct {
	c       net.Conn
	r       *bufio.Reader
	wmu     sync.Mutex
	mu      sync.Mutex
	next    int64
	pending map[int64]chan cdpMsg
	events  chan cdpMsg
	done    chan struct{}
	err     error
}

// cdpDial opens a WebSocket to a DevTools URL (ws://127.0.0.1:port/devtools/page/…).
// No Origin header goes with it, so Chrome doesn't ask for --remote-allow-origins.
func cdpDial(ctx context.Context, wsURL string) (*cdpConn, error) {
	u, err := url.Parse(wsURL)
	if err != nil || u.Scheme != "ws" {
		return nil, fmt.Errorf("not a DevTools address: %q", wsURL)
	}
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	key := make([]byte, 16)
	_, _ = rand.Read(key)
	k := base64.StdEncoding.EncodeToString(key)
	if dl, ok := ctx.Deadline(); ok {
		_ = c.SetDeadline(dl)
	}
	req := "GET " + u.RequestURI() + " HTTP/1.1\r\nHost: " + u.Host + "\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + k + "\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if _, err := io.WriteString(c, req); err != nil {
		c.Close()
		return nil, err
	}
	r := bufio.NewReaderSize(c, 1<<16)
	res, err := http.ReadResponse(r, nil)
	if err != nil {
		c.Close()
		return nil, err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusSwitchingProtocols {
		c.Close()
		return nil, fmt.Errorf("DevTools refused the connection: %s", res.Status)
	}
	_ = c.SetDeadline(time.Time{})
	cc := &cdpConn{c: c, r: r, pending: map[int64]chan cdpMsg{}, events: make(chan cdpMsg, 4096), done: make(chan struct{})}
	go cc.readLoop()
	return cc, nil
}

// send writes one masked frame (op 1 text, 9 ping, 10 pong, 8 close).
func (cc *cdpConn) send(op byte, payload []byte) error {
	cc.wmu.Lock()
	defer cc.wmu.Unlock()
	hdr := []byte{0x80 | op}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n < 1<<16:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		hdr = binary.BigEndian.AppendUint64(hdr, uint64(n))
	}
	mask := make([]byte, 4)
	_, _ = rand.Read(mask)
	hdr = append(hdr, mask...)
	body := make([]byte, n)
	for i := range payload {
		body[i] = payload[i] ^ mask[i%4]
	}
	_, err := cc.c.Write(append(hdr, body...))
	return err
}

// readFrame reads one whole message (joining fragments), answering pings.
func (cc *cdpConn) readMessage() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(cc.r, h[:]); err != nil {
			return nil, err
		}
		fin, op := h[0]&0x80 != 0, h[0]&0x0f
		masked := h[1]&0x80 != 0
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(cc.r, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(cc.r, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > 256<<20 {
			return nil, errors.New("a DevTools message over 256 MB")
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(cc.r, mask[:]); err != nil {
				return nil, err
			}
		}
		payload := make([]byte, n)
		if _, err := io.ReadFull(cc.r, payload); err != nil {
			return nil, err
		}
		if masked {
			for i := range payload {
				payload[i] ^= mask[i%4]
			}
		}
		switch op {
		case 8:
			return nil, io.EOF
		case 9:
			_ = cc.send(10, payload)
			continue
		case 10:
			continue
		}
		msg = append(msg, payload...)
		if fin {
			return msg, nil
		}
	}
}

func (cc *cdpConn) readLoop() {
	defer close(cc.done)
	for {
		b, err := cc.readMessage()
		if err != nil {
			cc.mu.Lock()
			cc.err = err
			for id, ch := range cc.pending {
				close(ch)
				delete(cc.pending, id)
			}
			cc.mu.Unlock()
			close(cc.events)
			return
		}
		var m cdpMsg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID != 0 {
			cc.mu.Lock()
			ch := cc.pending[m.ID]
			delete(cc.pending, m.ID)
			cc.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		if m.Method != "" {
			select {
			case cc.events <- m:
			default: // a page that logs without end: the oldest events are what's kept
			}
		}
	}
}

// call sends a method and waits for its answer.
func (cc *cdpConn) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	cc.mu.Lock()
	if cc.err != nil {
		cc.mu.Unlock()
		return nil, cc.err
	}
	cc.next++
	id := cc.next
	ch := make(chan cdpMsg, 1)
	cc.pending[id] = ch
	cc.mu.Unlock()
	if params == nil {
		params = map[string]any{}
	}
	b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err := cc.send(1, b); err != nil {
		return nil, err
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return nil, errors.New("Chrome closed the connection")
		}
		if m.Error != nil {
			return nil, fmt.Errorf("%s: %s", method, m.Error.Message)
		}
		return m.Result, nil
	case <-ctx.Done():
		cc.mu.Lock()
		delete(cc.pending, id)
		cc.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (cc *cdpConn) close() {
	_ = cc.send(8, nil)
	cc.c.Close()
	<-cc.done
}

// ---------- headless Chrome ----------

// chromePath is the Chrome (or Chromium, or Edge) that hidden ones are started from on this computer, "" when there's
// none. On a Mac that's Chimera's own, where it has one (asset_tools_chrome.go): while a hidden one runs from the
// person's, macOS takes that for open, and a click on it opens nothing. Without it, or when it doesn't start, it's the
// person's, as everywhere else. CHIMERA_CHROME names one to use instead of any.
func chromePath() string {
	if p := os.Getenv("CHIMERA_CHROME"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
		return ""
	}
	own := ownChromePath()
	if own != "" && ownChromeUnsupported() == "" && !ownChromeRests(own) {
		return own
	}
	return firstOf(personsChrome(), own)
}

// personsChrome is the person's own Chrome, Chromium or Edge, "" when they have none.
func personsChrome() string {
	var tries []string
	switch runtime.GOOS {
	case "darwin":
		for _, app := range []string{"Google Chrome.app/Contents/MacOS/Google Chrome", "Chromium.app/Contents/MacOS/Chromium",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge"} {
			tries = append(tries, filepath.Join(systemApplications, app))
			if home, err := os.UserHomeDir(); err == nil {
				tries = append(tries, filepath.Join(home, "Applications", app))
			}
		}
	case "linux":
		tries, _ = linuxChromes(exec.LookPath) // chrome_where.go
	case "windows":
		tries = windowsChromes(os.Getenv)
	}
	for _, p := range tries {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// windowsChromes is where a Chrome is on Windows, and after it Edge, which every Windows has.
func windowsChromes(env func(string) string) (tries []string) {
	for _, app := range [][]string{{"Google", "Chrome", "Application", "chrome.exe"}, {"Microsoft", "Edge", "Application", "msedge.exe"}} {
		for _, in := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			if d := env(in); d != "" {
				tries = append(tries, filepath.Join(append([]string{d}, app...)...))
			}
		}
	}
	return tries
}

// headless is a running headless Chrome: its process (in a group of its own, so
// stopping it stops its helpers too) and its fresh profile, both gone after stop.
// A watchdog stops the group and removes the profile if Chimera dies first, killed in
// the middle of a skill's test, say, which once left a Chrome running; and Chimera
// stops those still running as it quits (chromes.go).
type headless struct {
	cmd     *exec.Cmd
	profile string
	port    int
	exited  chan struct{} // closed once Chrome's main process has ended
	watch   *childWatch
	stopped sync.Once
}

// startHeadless starts Chrome headless, with a profile of its own (none of the
// person's) and DevTools on a free port it picks, and waits for it to say which.
// extra are more switches (heldChrome's, to keep its pages off the internet).
// Where Chimera's own doesn't start, the person's is started instead. With no other
// here it has all of ctx's time, 40 seconds or more for a page's check, and counts as
// one that doesn't start once that was over.
func startHeadless(ctx context.Context, chrome string, width, height int, extra ...string) (*headless, error) {
	if ownChromeApp(chrome) == "" {
		return startThisChrome(ctx, chrome, width, height, extra...)
	}
	soon, over := ctx, context.CancelFunc(func() {})
	if os.Getenv("CHIMERA_CHROME") == "" && personsChrome() != "" {
		soon, over = context.WithTimeout(ctx, ownChromeWait) // so that there's time left for theirs
	}
	defer over()
	began := time.Now()
	h, err := startOwnChrome(soon, chrome, width, height, extra...) // asset_tools_chrome.go
	if (ctx.Err() == nil || time.Since(began) > 3*ownChromeWait) && ownChromeFell(chrome, err) {
		if next := chromePath(); next != "" && next != chrome {
			if errors.Is(err, errChromeLate) {
				ownChromeSlow(chrome)
			}
			return startThisChrome(ctx, next, width, height, extra...)
		}
	}
	return h, err
}

// startThisChrome starts that one and no other.
func startThisChrome(ctx context.Context, chrome string, width, height int, extra ...string) (*headless, error) {
	h, err := tryHeadless(ctx, chrome, width, height, extra...)
	if errors.Is(err, errChromeAtStart) && ctx.Err() == nil {
		// Seen once in thousands of starts, on a Mac: a Chrome that starts just as another one ends looks for its own
		// parts in the copy of the app that the other is removing. The next one starts.
		h, err = tryHeadless(ctx, chrome, width, height, extra...)
	}
	return h, err
}

var (
	errChromeAtStart = errors.New("Chrome stopped as it started")
	errChromeLate    = errors.New("Chrome didn't start in time")
)

func tryHeadless(ctx context.Context, chrome string, width, height int, extra ...string) (*headless, error) {
	profile, err := os.MkdirTemp("", "chimera-chrome-*")
	if err != nil {
		return nil, err
	}
	args := []string{"--headless=new", "--remote-debugging-port=0", "--user-data-dir=" + profile,
		"--no-first-run", "--no-default-browser-check", "--hide-scrollbars", "--mute-audio", "--disable-extensions",
		"--disable-sync", "--disable-background-networking", "--disable-component-update", "--disable-default-apps",
		// Half a minute after its start a Chrome wakes Google's updater, a dozen programs, to look for a newer one. That's for
		// the person's own Chrome to do.
		"--disable-updater-scheduler",
		// The last two are for Macs. Chrome copies its whole app (1,945 files) to a folder macOS hides at each start, where
		// the copy stays until the Mac is started again; without that it's there in half the time. And it opens every USB
		// device, to say when a page could use one, and macOS keeps half of those connections after Chrome has ended, also
		// until then: 213,000 of them after a day of tests on a Mac with 20 devices.
		"--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication,MacAppCodeSignClone,WebUsbDeviceDetection",
		"--password-store=basic", "--use-mock-keychain", fmt.Sprintf("--window-size=%d,%d", width, height)}
	args = append(append(args, extra...), "about:blank")
	cmd := chromeCommand(chrome, profile, args)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	withoutShaders(cmd) // page_stuck.go
	newProcessGroup(cmd)
	hideWindow(cmd)
	h := &headless{cmd: cmd, profile: profile, exited: make(chan struct{})}
	if err := h.start(ctx); err != nil { // chromes.go
		dropProfile(profile)
		return nil, err
	}
	exited := h.exited
	file := filepath.Join(profile, "DevToolsActivePort")
	for {
		if b, err := os.ReadFile(file); err == nil {
			if line, _, _ := strings.Cut(string(b), "\n"); strings.TrimSpace(line) != "" {
				if p, err := strconv.Atoi(strings.TrimSpace(line)); err == nil && p > 0 {
					h.port = p
					return h, nil
				}
			}
		}
		select {
		case <-exited:
			h.stop()
			return nil, errChromeAtStart
		case <-ctx.Done():
			h.stop()
			return nil, errChromeLate
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var errChromeStopped = errors.New("Chrome stopped as it opened a page")

// pageSocket is the DevTools address of Chrome's first page.
func (h *headless) pageSocket(ctx context.Context) (string, error) {
	for {
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/json/list", h.port), nil)
		res, err := http.DefaultClient.Do(req)
		if err == nil {
			var pages []struct {
				Type string `json:"type"`
				WS   string `json:"webSocketDebuggerUrl"`
			}
			err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&pages)
			res.Body.Close()
			if err == nil {
				for _, p := range pages {
					if p.Type == "page" && p.WS != "" {
						return p.WS, nil
					}
				}
			}
		}
		select {
		case <-h.exited:
			return "", errChromeStopped
		case <-ctx.Done():
			return "", errors.New("Chrome's page didn't come up in time")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// stop ends Chrome and everything it started, and removes its profile. A second call waits for the first.
func (h *headless) stop() {
	if h != nil {
		h.stopped.Do(h.end)
	}
}

func (h *headless) end() {
	defer chromeEnded(h)
	_ = terminateGroup(h.cmd)
	select {
	case <-h.exited:
	case <-time.After(1500 * time.Millisecond):
	}
	killGroup(h.cmd) // its helpers too, whatever is left of the group
	select {
	case <-h.exited:
	case <-time.After(2 * time.Second):
	}
}
