package main

// How often this computer looks for its tools (tools.go), and what a look costs. A look reads folders
// and small files. It starts a program only for one it hasn't asked before, or that has changed since,
// and has a running ComfyUI list its nodes only when it isn't the one that did already.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"maps"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	toolsEvery   = time.Minute     // while a window is open here or the network may use the tools
	toolsAlone   = 5 * time.Minute // while neither is so
	toolSaysFor  = 10 * time.Minute
	comfyListFor = 10 * time.Minute
	probeAtMost  = time.Hour // apart, for a Head that can't run here
)

// rest is how long to wait for the next look. What puts a tool in place says so itself (Kick).
func (t *ToolScanner) rest() time.Duration {
	if t.app.watching() {
		return toolsEvery
	}
	if t.app.node != nil {
		if lending, _ := t.app.node.Lending(); lending {
			return toolsEvery
		}
	}
	return toolsAlone
}

// pageOpened is called as the page is opened: what it shows of the tools is a minute old at most.
func (t *ToolScanner) pageOpened() {
	if t == nil {
		return
	}
	t.mu.Lock()
	old := !t.last.IsZero() && time.Since(t.last) > toolsEvery
	t.mu.Unlock()
	if old {
		t.Kick()
	}
}

// probeKept is how long a Head's probe counts. One that can't run here is asked again more and more
// seldom while nobody has the page open: Ollama and ComfyUI, which such Heads mostly wait for, have it
// asked at once when they come, as do a new Blender or Python, a change to its folder and Try. One that
// didn't answer at all is asked again soon.
func (t *ToolScanner) probeKept(p *installedPlugin) time.Duration {
	if p.late {
		return lateAgain
	}
	if p.Probe.Have || t.app.watching() {
		return pluginProbeEvery
	}
	return min(pluginProbeEvery<<min(p.fails, 8), probeAtMost)
}

// programSays is what a program prints (its version, say), asked again only when its file has changed or
// ten minutes have passed.
func programSays(timeout time.Duration, p string, args ...string) string {
	return saysWhile(fileFace(p), timeout, p, args...)
}

// saysWhile is what a program prints as long as mark, which its answer goes by, is the same. One that
// says nothing may only have been slow, on a busy computer: it's asked at the next two looks as well,
// and what it said before stands meanwhile.
func saysWhile(mark string, timeout time.Duration, p string, args ...string) string {
	key := strings.Join(append([]string{p}, args...), "\x00")
	saidMu.Lock()
	was, ok := said[key]
	saidMu.Unlock()
	same := ok && was.mark == mark
	if same && time.Since(was.at) < toolSaysFor && (was.silent == 0 || was.silent >= 3) {
		return was.words
	}
	now := programSaid{mark: mark, at: time.Now(), words: runOut(timeout, p, args...)}
	if now.words == "" {
		now.silent = 1
		if same {
			now.silent = min(was.silent, 2) + 1
			if now.silent < 3 {
				now.words = was.words
			}
		}
		if now.silent < 3 {
			saidNothing.Add(1)
		}
	}
	saidMu.Lock()
	said[key] = now
	saidMu.Unlock()
	return now.words
}

// saidNothing counts the programs that were asked and said nothing, but may yet: the look after such a one comes
// askAgainIn later, not in a minute or five. (A computer that has just started is busy with much else.)
var (
	saidNothing atomic.Int64
	askAgainIn  = 10 * time.Second
)

type programSaid struct {
	mark, words string
	at          time.Time
	silent      int // how often in a row it said nothing
}

var (
	saidMu sync.Mutex
	said   = map[string]programSaid{}
)

// fileFace tells a file from another in its place: where it really is, its size and its time.
func fileFace(p string) string {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	fi, err := os.Stat(real)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%s %d %d", real, fi.Size(), fi.ModTime().UnixNano())
}

const applesPython = "/usr/bin/python3"

// developerTools says whether Apple's developer tools are installed: without them a Mac's own python3
// only offers to install them, in a window. xcode-select knows, and is asked again when one of the
// places it goes by has changed. (Tests set their own.)
var developerTools = func() bool {
	at, _ := os.Readlink("/var/db/xcode_select_link")
	for _, p := range []string{"/Library/Developer/CommandLineTools", "/Applications/Xcode.app"} {
		at += "|" + fileFace(p)
	}
	return saysWhile(at, 3*time.Second, "xcode-select", "-p") != ""
}

// comfySeen is the ComfyUI running on this computer, as it was last asked.
type comfySeen struct {
	base     string    // where it answers (tests put one elsewhere)
	lookedAt time.Time // the last look, whatever it found
	here     bool
	keeps    bool      // the line to it stays open between looks
	listedAt time.Time // when it gave its list of nodes, which is long
	nodes    uint64    // that list, as a number
	info     ToolInfo
}

// look asks whether a ComfyUI is running, and what it can make. came says that one is there which
// wasn't at the last look, or which has started again or got other nodes since.
func (c *comfySeen) look() (info ToolInfo, here, came bool) {
	was, now := *c, time.Now()
	c.lookedAt, c.here = now, false
	hc := http.Client{Timeout: 1500 * time.Millisecond, Transport: sharedTransport}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	// The line to it is kept open between looks. It being the same one, so is the program at its other end.
	same := false
	asking := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { same = i.Reused }})
	base := c.base
	if base == "" {
		base = "http://127.0.0.1:8188"
	}
	req, err := http.NewRequestWithContext(asking, "GET", base+"/system_stats", nil)
	if err != nil {
		return info, false, false
	}
	resp, err := hc.Do(req)
	if err != nil {
		return info, false, false
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return info, false, false
	}
	c.here, c.keeps = true, was.keeps || same
	// Lines nobody uses are closed after a while, so another line soon after the last look is what counts.
	again := !same && was.keeps && now.Sub(was.lookedAt) < toolsEvery+15*time.Second
	if was.here && same && now.Sub(was.listedAt) < comfyListFor {
		return c.info, true, false
	}
	req, err = http.NewRequestWithContext(ctx, "GET", base+"/object_info", nil)
	if err != nil {
		return info, false, false
	}
	hc.Timeout = 4 * time.Second
	var nodes map[string]json.RawMessage
	if resp, err := hc.Do(req); err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		resp.Body.Close()
		_ = json.Unmarshal(b, &nodes)
	}
	c.info = comfyInfo(nodes)
	c.listedAt, c.nodes = now, namesHash(nodes)
	if len(nodes) == 0 {
		c.listedAt = time.Time{} // it was busy, or still starting: asked again at the next look
	}
	return c.info, true, !was.here || again || c.nodes != was.nodes
}

func namesHash(nodes map[string]json.RawMessage) uint64 {
	h := fnv.New64a()
	for _, n := range slices.Sorted(maps.Keys(nodes)) {
		_, _ = io.WriteString(h, n+"\x00")
	}
	return h.Sum64()
}
