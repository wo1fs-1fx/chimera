package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// bigHub stands in for Hugging Face: pages that send on to a store on another address, which sends files in
// pieces. Its knobs make it as bad as a home line gets.
type bigHub struct {
	t           *testing.T
	page, store *httptest.Server
	mu          sync.Mutex
	files       map[string][]byte // by their address on the page, from /resolve/ on
	long        map[string]int64  // how long some of them are: past what's in files they're zeros
	asked       []string          // what the store was asked for: "<path> <range>"

	breakAfter atomic.Int64 // a connection is cut after so many bytes (0: never)
	whole      atomic.Bool  // it gives no pieces
	refuse     atomic.Int32 // so many requests at the page are answered with say
	say        atomic.Int32
	wait       atomic.Value // its Retry-After
	stall      atomic.Int32 // so many answers of the store bring nothing
	down       atomic.Bool  // nothing gets through: connections are cut before an answer
	gone       atomic.Value // the part of a path that isn't on its page any more
	crawl      atomic.Int32 // so many answers come a few bytes at a time
	wrong      atomic.Int32 // so many answers have a byte wrong
	slow       atomic.Int64 // nanoseconds before every 16 KB
	hold       atomic.Int64 // once so many bytes were sent no more are, until it's 0 again: that's the middle of a download
	open, most atomic.Int32 // answers under way, and the most there were at once
	sent       atomic.Int64
	times      []time.Time           // when the page was asked
	api        func(path string) any // what its API says of a path (nil: it isn't there)
}

func newBigHub(t *testing.T) *bigHub {
	h := &bigHub{t: t, files: map[string][]byte{}, long: map[string]int64{}}
	h.wait.Store("")
	h.gone.Store("")
	cut := func(w http.ResponseWriter) {
		if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
			c.Close()
		}
	}
	h.store = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.down.Load() {
			cut(w)
			return
		}
		h.mu.Lock()
		b, ok := h.files[r.URL.Path]
		size := max(len(b), int(h.long[r.URL.Path]))
		h.asked = append(h.asked, r.URL.Path+" "+r.Header.Get("Range"))
		h.mu.Unlock()
		if !ok {
			http.Error(w, "no such file", 404)
			return
		}
		from, to := 0, size
		if v := r.Header.Get("Range"); v != "" && !h.whole.Load() {
			var last int
			if n, _ := fmt.Sscanf(v+strconv.Itoa(size-1), "bytes=%d-%d", &from, &last); strings.HasSuffix(v, "-") && n == 2 && from < size {
				// all the rest, as a download of one file asks (fetchOnce)
			} else if _, err := fmt.Sscanf(v, "bytes=%d-%d", &from, &last); err != nil || from > last || last >= size {
				h.t.Errorf("a range that isn't one: %q of %d bytes", v, size)
			}
			to = last + 1
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, last, size))
			w.Header().Set("Content-Length", strconv.Itoa(to-from))
			w.WriteHeader(206)
		} else {
			w.Header().Set("Content-Length", strconv.Itoa(size))
		}
		if to > len(b) {
			if to-from > 1<<26 {
				h.t.Errorf("%d bytes asked for at once of %s, which is %d long: nobody needs those", to-from, r.URL.Path, size)
				cut(w)
				return
			}
			b = append(bytes.Clone(b[min(from, len(b)):]), make([]byte, to-max(from, len(b)))...)
			from, to = 0, len(b)
		}
		n := h.open.Add(1)
		defer h.open.Add(-1)
		for most := h.most.Load(); n > most && !h.most.CompareAndSwap(most, n); most = h.most.Load() {
		}
		rc := http.NewResponseController(w)
		if h.stall.Add(-1) >= 0 {
			_ = rc.Flush()
			<-r.Context().Done()
			return
		}
		crawls, wrong := h.crawl.Add(-1) >= 0, to-from > 64 && h.wrong.Add(-1) >= 0 // not the look at whether it's there
		body, sent := b[from:to], 0
		if wrong {
			body = bytes.Clone(body)
			body[len(body)/2] ^= 1
		}
		for len(body) > 0 {
			k := min(16<<10, len(body))
			if crawls {
				k = min(8, len(body))
				time.Sleep(20 * time.Millisecond)
			}
			if most := h.breakAfter.Load(); most > 0 && int64(sent+k) > most {
				if k = int(most) - sent; k > 0 {
					h.sent.Add(int64(k))
					_, _ = w.Write(body[:k])
					_ = rc.Flush()
				}
				cut(w)
				return
			}
			if d := h.slow.Load(); d > 0 {
				time.Sleep(time.Duration(d))
			}
			for most := h.hold.Load(); most > 0 && h.sent.Load() >= most && r.Context().Err() == nil; most = h.hold.Load() {
				time.Sleep(time.Millisecond)
			}
			if h.down.Load() {
				cut(w)
				return
			}
			h.sent.Add(int64(k)) // before: whoever has the last byte finds them all counted
			if _, err := w.Write(body[:k]); err != nil {
				return
			}
			_ = rc.Flush()
			sent += k
			body = body[k:]
		}
	}))
	t.Cleanup(h.store.Close)
	h.page = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h.down.Load() {
			cut(w)
			return
		}
		h.mu.Lock()
		h.times = append(h.times, time.Now())
		h.mu.Unlock()
		if h.refuse.Add(-1) >= 0 {
			if v := h.wait.Load().(string); v != "" {
				w.Header().Set("Retry-After", v)
			}
			w.WriteHeader(int(h.say.Load()))
			return
		}
		if at, ok := strings.CutPrefix(r.URL.RequestURI(), "/api/models/"); ok {
			if said := h.api(at); said != nil {
				if strings.HasSuffix(at, "?recursive=true") { // a long list comes in parts
					w.Header().Set("Link", `<`+h.page.URL+`/api/models/`+at+`&cursor=2>; rel="next"`)
				}
				writeJSON(w, 200, said)
				return
			}
			writeErr(w, 401, "Repository not found")
			return
		}
		if v := h.gone.Load().(string); v != "" && strings.Contains(r.URL.Path, v) {
			http.Error(w, "Entry not found", 404)
			return
		}
		http.Redirect(w, r, h.store.URL+r.URL.Path, http.StatusFound)
	}))
	t.Cleanup(h.page.Close)
	was := hfBase
	hfBase = h.page.URL
	t.Cleanup(func() { hfBase = was; bigClient.CloseIdleConnections() })
	return h
}

// anew counts what's sent from nothing again, once no answer is under way any more.
func (h *bigHub) anew() {
	for end := time.Now().Add(bigTestMost); h.open.Load() > 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
	}
	h.sent.Store(0)
}

// add puts a made-up file of that size on the page.
func (h *bigHub) add(repo, path string, size int, seed uint64) bigFileSpec {
	b := make([]byte, size)
	r := rand.New(rand.NewPCG(seed, 7))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	copy(b, "GGUF")
	sum := sha256.Sum256(b)
	f := bigFileSpec{Repo: repo, Rev: strings.Repeat("ab", 20), Path: path, Size: int64(size), SHA256: hex.EncodeToString(sum[:]), Role: "model", SaveAs: filepath.Base(path)}
	h.mu.Lock()
	h.files["/"+repo+"/resolve/"+f.Rev+"/"+path] = b
	h.mu.Unlock()
	return f
}

func (h *bigHub) bytesOf(f bigFileSpec) []byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.files["/"+f.Repo+"/resolve/"+f.Rev+"/"+f.Path]
}

// smallBigDownloads makes the pieces and waits of a download those of a test.
func smallBigDownloads(t *testing.T) {
	type was struct {
		p *time.Duration
		v time.Duration
	}
	var ds []was
	for p, v := range map[*time.Duration]time.Duration{&bigSaveEvery: 50 * time.Millisecond, &bigTick: 10 * time.Millisecond, &bigRetryLeast: 5 * time.Millisecond,
		&bigRetryMost: 40 * time.Millisecond, &bigPauseLeast: 10 * time.Millisecond, &bigCrawlAfter: 150 * time.Millisecond, &bigQuietAfter: 300 * time.Millisecond, &bigNoFor: 100 * time.Millisecond, &dlStall: 400 * time.Millisecond} {
		ds = append(ds, was{p, *p})
		*p = v
	}
	most, least, buf := bigPieceMost, bigPieceLeast, bigBuffer
	bigPieceMost, bigPieceLeast, bigBuffer = 256<<10, 64<<10, 16<<10
	t.Cleanup(func() {
		for _, d := range ds {
			*d.p = d.v
		}
		bigPieceMost, bigPieceLeast, bigBuffer = most, least, buf
	})
}

func newBigGet(f bigFileSpec, dir string) *bigGet {
	return &bigGet{url: f.url(), part: bigPartName(filepath.Join(dir, f.SaveAs)), size: f.Size, sum: f.SHA256, line: newBigLine(), there: func() bool { return fileExists(dir) }}
}

// arrived checks that a file is whole in its part, and that what's written down of it says so.
func arrived(t *testing.T, h *bigHub, f bigFileSpec, dir string) {
	t.Helper()
	part := bigPartName(filepath.Join(dir, f.SaveAs))
	got, err := os.ReadFile(part)
	if err != nil || !bytes.Equal(got, h.bytesOf(f)) {
		t.Fatalf("%s isn't what the page has (%d of %d bytes, %v)", f.SaveAs, len(got), f.Size, err)
	}
	if err := checkBigFile(context.Background(), part, f.Size, f.SHA256, func(int64) {}, nil); err != nil {
		t.Fatal("its check: ", err)
	}
	if n := bigPartHas(filepath.Join(dir, f.SaveAs), f.Size, f.SHA256); n != f.Size {
		t.Errorf("written down: %d of %d bytes", n, f.Size)
	}
}

// countEveryByte is for tests of how much was sent: nothing is asked for again just because the computer is busy.
func countEveryByte() { dlStall, bigCrawlAfter = bigTestMost, bigTestMost }

// bigTestMost is how long a test waits for something at most. All of it takes a second or two, unless the computer is
// busy with everybody else's tests.
const bigTestMost = 90 * time.Second

func bigFetched(t *testing.T, g *bigGet) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), bigTestMost)
	defer cancel()
	err := g.fetch(ctx)
	if ctx.Err() != nil {
		t.Fatalf("not done after %s: %d of %d bytes, %v", bigTestMost, g.have.Load(), g.size, err)
	}
	return err
}

func TestABigFileComesInPieces(t *testing.T) {
	smallBigDownloads(t)
	countEveryByte()
	h, dir := newBigHub(t), t.TempDir()
	h.slow.Store(int64(time.Millisecond))
	f := h.add("acme/Big-GGUF", "Q4/Big one-00001-of-00002.gguf", 3_000_017, 1)
	g := newBigGet(f, dir)
	if err := bigFetched(t, g); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	if g.have.Load() != f.Size || h.sent.Load() != f.Size {
		t.Errorf("%d bytes counted and %d sent for a file of %d", g.have.Load(), h.sent.Load(), f.Size)
	}
	if n := h.most.Load(); n < 2 || n > 8 {
		t.Errorf("%d connections at once, want several and never more than 8", n)
	}
	// One that's small enough comes in one go, and nothing is asked for a file that's there.
	small := h.add("acme/Big-GGUF", "mmproj-Big.gguf", 40_000, 2)
	h.asked, h.most = nil, atomic.Int32{}
	if err := bigFetched(t, newBigGet(small, dir)); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, small, dir)
	if len(h.asked) != 1 || h.most.Load() != 1 {
		t.Errorf("a small file: %q", h.asked)
	}
	if err := bigFetched(t, newBigGet(small, dir)); err != nil || len(h.asked) != 1 {
		t.Errorf("a file that's there was asked for again: %v, %q", err, h.asked)
	}
}

// However often the line breaks, a file comes as long as something does: today's downloads give up after six.
func TestABigFileOutlastsABadLine(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(h *bigHub)
		most int64 // of the file's bytes sent twice
	}{
		{"it breaks off after every 20 KB", func(h *bigHub) {
			h.breakAfter.Store(20_000)
			bigRetryLeast, bigRetryMost, dlStall, bigCrawlAfter = time.Minute, time.Minute, time.Minute, time.Minute
		}, 0}, // each brought something: that's no reason to wait, nor to fetch any of it again
		{"answers that bring nothing", func(h *bigHub) { h.stall.Store(11) }, 1_000_000},
		{"no pieces", func(h *bigHub) { h.whole.Store(true) }, 2_000_003}, // the first answer, which it leaves: some of it is on its way by then
		{"no pieces, and it breaks off", func(h *bigHub) {
			h.whole.Store(true)
			h.breakAfter.Store(700_000)
			go func() { time.Sleep(300 * time.Millisecond); h.breakAfter.Store(0) }()
		}, 1 << 40},
		{"one connection crawls", func(h *bigHub) { h.slow.Store(int64(2 * time.Millisecond)); h.crawl.Store(1) }, 1_000_000},
		{"it can't now", func(h *bigHub) { h.say.Store(502); h.refuse.Store(9) }, 1_000_000},
		{"nothing gets through for a while", func(h *bigHub) {
			h.slow.Store(int64(time.Millisecond))
			go func() {
				time.Sleep(60 * time.Millisecond)
				h.down.Store(true)
				time.Sleep(400 * time.Millisecond)
				h.down.Store(false)
			}()
		}, 1_000_000},
	} {
		t.Run(c.name, func(t *testing.T) {
			smallBigDownloads(t)
			h, dir := newBigHub(t), t.TempDir()
			f := h.add("acme/Big-GGUF", "Big.gguf", 2_000_003, 3)
			c.do(h)
			if err := bigFetched(t, newBigGet(f, dir)); err != nil {
				t.Fatal(err)
			}
			arrived(t, h, f, dir)
			if again := h.sent.Load() - f.Size; again > c.most {
				t.Errorf("%d bytes were sent twice", again)
			}
		})
	}
}

// A server that asks for a pause gets it: nobody asks before it's over, whatever comes over the other connections
// meanwhile, and then one asks first.
func TestABigDownloadWaitsWhenItsAskedTo(t *testing.T) {
	smallBigDownloads(t)
	h, dir := newBigHub(t), t.TempDir()
	f := h.add("acme/Big-GGUF", "Big.gguf", 1_500_000, 4)
	h.say.Store(429)
	h.wait.Store("1")
	h.refuse.Store(1)
	g, began := newBigGet(f, dir), time.Now()
	done := make(chan error, 1)
	go func() { done <- g.fetch(context.Background()) }()
	for end := time.Now().Add(bigTestMost); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if rate, why, until := g.line.state(); why != "slow" {
			continue
		} else if rate != 0 || until.Before(began.Add(time.Second)) || time.Until(until) > time.Second {
			t.Errorf("in the pause: %v, %s", rate, until.Sub(began))
		}
		break
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	h.mu.Lock()
	second := h.times[1].Sub(began)
	h.mu.Unlock()
	if second < 900*time.Millisecond {
		t.Errorf("asked again after %s, in the pause", second)
	}
	// The pause holds while bytes come over a connection that was open before it.
	l := newBigLine()
	n, _, _ := l.turn(context.Background())
	l.bad(n, errBigLater{msg: "429", after: 200 * time.Millisecond, slow: true})
	l.good(100)
	at := time.Now()
	if _, _, err := l.turn(context.Background()); err != nil || time.Since(at) < 150*time.Millisecond {
		t.Errorf("a pause was over after %s", time.Since(at))
	}
	for v, want := range map[string]time.Duration{"30": 30 * time.Second, "0": 0, "": 0, "soon": 0, "999999": 15 * time.Minute, "Mon, 02 Jan 2006 15:04:05 GMT": 0} {
		if got := retryAfter(http.Header{"Retry-After": {v}}); got != want {
			t.Errorf("Retry-After %q: %s, want %s", v, got, want)
		}
	}
	if got := retryAfter(http.Header{http.CanonicalHeaderKey("RateLimit"): {`"resolvers";r=0;t=123`}}); got != 123*time.Second {
		t.Errorf("RateLimit: %s", got)
	}
	date := http.Header{"Retry-After": {time.Now().Add(time.Minute).UTC().Format(http.TimeFormat)}}
	if got := retryAfter(date); got < 50*time.Second || got > time.Minute {
		t.Errorf("a date: %s", got)
	}
}

// A drive may take longer over what it's given than a line may be quiet. That isn't said to be the internet, and no
// connection is ended for it.
func TestASlowDriveIsntTheInternet(t *testing.T) {
	smallBigDownloads(t)
	h, dir := newBigHub(t), t.TempDir()
	f := h.add("acme/one", "One.gguf", 3_000_017, 5)
	was, ready := bigWrite, make(chan struct{})
	var waits atomic.Int32
	bigWrite = func(f *os.File, b []byte, at int64) (int, error) {
		waits.Add(1)
		<-ready
		return was(f, b, at)
	}
	t.Cleanup(func() { bigWrite = was })
	g := newBigGet(f, dir)
	done := make(chan error, 1)
	go func() { done <- g.fetch(context.Background()) }()
	for end := time.Now().Add(bigTestMost); int(waits.Load()) < bigConnections; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%d connections have something to write", waits.Load())
		}
	}
	time.Sleep(2 * bigQuietAfter)
	if _, why, _ := g.line.state(); why != "" {
		t.Errorf("a slow drive: it waits for %q", why)
	}
	close(ready)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)

	g = newBigGet(f, dir)
	ended := map[int]error{}
	conn := func(n int) *bigConn {
		return &bigConn{stop: func(why error) { ended[n] = why }, last: time.Now().Add(-time.Hour), since: time.Now().Add(-time.Hour), got: 1}
	}
	g.pace, g.claims, g.conns = 1e9, map[int]span{0: {0, 1e9}, 1: {1e9, 2e9}, 2: {2e9, 3e9}}, map[int]*bigConn{0: conn(0), 1: conn(1), 2: conn(2)}
	g.writing(0, 1, 0)
	g.writing(1, 1, 0)
	g.writing(1, -1, time.Hour)
	g.conns[0].last = time.Now().Add(-time.Hour)
	dlStall, bigCrawlAfter = time.Minute, time.Minute
	g.lookAtConns(time.Now())
	if len(ended) != 1 || !errors.Is(ended[2], errBigStalled) {
		t.Errorf("one that writes, one that has, and one that brings nothing: %v", ended)
	}
}

// Tries that break together are one; the wait grows with each, to half a minute, and is over with the first byte. When
// nothing has come for a while the page hears that it waits.
func TestHowTheLineIsHeld(t *testing.T) {
	l := newBigLine()
	for i, want := range []time.Duration{1, 2, 4, 8, 16, 30, 30} {
		turn, before := l.turnN, time.Now()
		for range 8 {
			l.bad(turn, errors.New("cut off"))
		}
		if _, why, until := l.state(); why != "net" || until.Before(before.Add(want*time.Second)) || time.Until(until) > want*time.Second {
			t.Errorf("after %d tries: %q, %s", i+1, why, until.Sub(before))
		}
	}
	l.good(10)
	if _, why, _ := l.state(); why != "" {
		t.Errorf("bytes came: %q", why)
	}
	l.last = time.Now().Add(-bigQuietAfter - time.Second)
	if _, why, _ := l.state(); why != "net" {
		t.Errorf("nothing for a while: %q", why)
	}
	l.begin()
	if _, why, _ := l.state(); why != "" {
		t.Errorf("another file is asked for: %q", why)
	}
	// A page's no counts once it has said so for a good while and nothing else.
	l.bad(l.turnN, errBigSignIn)
	l.no = l.no.Add(-bigNoFor)
	l.good(10)
	if l.bad(l.turnN, errBigSignIn) {
		t.Error("a page that gave something meanwhile counts as gone")
	}
	l.no = l.no.Add(-bigNoFor)
	if !l.bad(l.turnN, errBigSignIn) {
		t.Error("a page that says no all the time doesn't count as gone")
	}
}

// What a server's answers mean: a page's no counts, the store's it sends on to is asked again, and another file than the
// one that's wanted is told from it.
func TestWhatAnAnswerMeans(t *testing.T) {
	later := func(after time.Duration, slow bool) func(error) bool {
		return func(err error) bool {
			var l errBigLater
			return errors.As(err, &l) && l.after == after && l.slow == slow
		}
	}
	is := func(want error) func(error) bool {
		return func(err error) bool { return errors.Is(err, want) || err == want }
	}
	for _, c := range []struct {
		code   int
		host   string
		header string // "Name: value"
		length int64
		whole  bool // the whole file was asked for, not bytes 10 to 19 of its 100
		ok     func(error) bool
	}{
		{206, "", "Content-Range: bytes 10-19/100", 10, false, is(nil)},
		{206, "", "Content-Range: bytes 10-19/*", 10, false, is(nil)},
		{206, "", "", 10, false, later(0, false)},
		{206, "", "Content-Range: bytes 0-9/100", 10, false, later(0, false)},
		{206, "", "Content-Range: bytes 10-19/101", 10, false, is(errBigOther)},
		{200, "", "", 100, false, is(errBigWhole)},
		{200, "", "", -1, false, is(errBigWhole)},
		{200, "", "", 101, false, is(errBigOther)},
		{200, "", "", 100, true, is(nil)},
		{200, "", "", 99, true, is(errBigOther)},
		{416, "", "", 0, false, is(errBigOther)},
		{429, "", "", 0, false, later(bigRetryMost, true)},
		{429, "", "Retry-After: 7", 0, false, later(7*time.Second, true)},
		{503, "", "Retry-After: 7", 0, false, later(7*time.Second, false)},
		{503, "", "", 0, false, later(0, false)},
		{500, "", "", 0, false, later(0, false)},
		{408, "", "", 0, false, later(0, false)},
		{401, "", "", 0, false, is(errBigSignIn)},
		{403, "store.example", "", 0, false, later(0, false)}, // its address ran out
		{404, "store.example", "", 0, false, later(0, false)},
		{404, "", "", 0, false, is(errBigPage{"Hugging Face doesn't have this file any more."})},
		{400, "", "", 0, false, is(errBigPage{"Hugging Face said 400 Bad Request."})},
	} {
		h := http.Header{}
		if name, v, ok := strings.Cut(c.header, ": "); ok {
			h.Set(name, v)
		}
		res := &http.Response{StatusCode: c.code, Status: fmt.Sprintf("%d %s", c.code, http.StatusText(c.code)), Header: h, ContentLength: c.length,
			Request: &http.Request{URL: &url.URL{Scheme: "https", Host: cmp.Or(c.host, "page.example"), Path: "/x"}}}
		if err := bigAnswerOK(res, "https://page.example/x", span{10, 20}, c.whole, 100); !c.ok(err) {
			t.Errorf("%d %s %q, %d long: %v", c.code, c.host, c.header, c.length, err)
		}
	}
}

// What a drive's error means, and how big the pieces are that the connections take: big ones first, small ones at the
// end, so that none is left alone with a big one.
func TestWhatADrivesErrorMeans(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("these are a Mac's and Linux's errors")
	}
	there := true
	g := &bigGet{part: "a.gguf.incomplete", there: func() bool { return there }, claims: map[int]span{}}
	for _, c := range []struct {
		err, want error
	}{{syscall.ENOSPC, errBigFull}, {syscall.EDQUOT, errBigFull}, {syscall.EFBIG, errBigFormat}, {syscall.EIO, errBigDrive}, {syscall.ENOENT, errBigDrive}} {
		if err := g.driveTrouble(&fs.PathError{Op: "write", Path: "x", Err: c.err}); !errors.Is(err, c.want) {
			t.Errorf("%v: %v, want %v", c.err, err, c.want)
		}
	}
	there = false
	if err := g.driveTrouble(&fs.PathError{Op: "write", Path: "x", Err: syscall.EIO}); !errors.Is(err, errBigGone) {
		t.Errorf("a drive that went: %v", err)
	}
	for _, c := range []struct {
		missing spans
		want    span
	}{
		{spans{{0, 100 << 30}}, span{0, 256 << 20}},
		{spans{{5, 100 << 30}}, span{5, 256 << 20}}, // up to a whole page
		{spans{{0, 1 << 30}}, span{0, 32 << 20}},
		{spans{{0, 64 << 20}}, span{0, 16 << 20}},
		{spans{{3 << 20, 13 << 20}, {50 << 20, 60 << 20}}, span{3 << 20, 13 << 20}},
	} {
		g.missing = c.missing
		if !g.claim(0) || g.claims[0] != c.want {
			t.Errorf("of %v: %v, want %v", c.missing, g.claims[0], c.want)
		}
	}
	if !g.claim(1) || g.claims[1] != (span{50 << 20, 60 << 20}) || g.claim(2) {
		t.Errorf("the next ones: %v", g.claims)
	}
}

// Once this computer has slept, nothing is waited for: a connection that died meanwhile is asked again at once, and so is
// a page that didn't answer or wanted a pause that's long over.
func TestABigDownloadGoesOnAfterSleep(t *testing.T) {
	for name, do := range map[string]func(h *bigHub){
		"its connection is dead": func(h *bigHub) { h.stall.Store(1) },
		"nothing got through":    func(h *bigHub) { h.down.Store(true) },
		"it was to wait":         func(h *bigHub) { h.say.Store(429); h.wait.Store("600"); h.refuse.Store(1) },
	} {
		t.Run(name, func(t *testing.T) {
			smallBigDownloads(t)
			dlStall, bigRetryLeast, bigRetryMost = time.Minute, time.Minute, time.Minute
			var woke atomic.Bool
			was := bigSlept
			bigSlept = func(last, now time.Time) time.Duration {
				if woke.CompareAndSwap(true, false) {
					return time.Hour
				}
				return was(last, now)
			}
			t.Cleanup(func() { bigSlept = was })
			h, dir := newBigHub(t), t.TempDir()
			f := h.add("acme/Big-GGUF", "Big.gguf", 600_000, 5)
			do(h)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			g, done := newBigGet(f, dir), make(chan error, 1)
			go func() { done <- g.fetch(ctx) }()
			time.Sleep(200 * time.Millisecond)
			if n := g.have.Load(); n != 0 {
				t.Errorf("%d bytes came before", n)
			}
			h.down.Store(false)
			woke.Store(true)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(bigTestMost / 3): // before what it waits for is over by itself
				cancel()
				t.Fatalf("it still waits: %v", <-done)
			}
			arrived(t, h, f, dir)
		})
	}
	l := newBigLine() // after a nap the rest of a pause still holds
	n, _, _ := l.turn(context.Background())
	l.bad(n, errBigLater{msg: "429", after: 10 * time.Minute, slow: true})
	l.again(time.Minute)
	if _, why, until := l.state(); why != "slow" || time.Until(until) < 8*time.Minute || time.Until(until) > 9*time.Minute {
		t.Errorf("the rest of the pause: %q, %s", why, time.Until(until))
	}
}

// Stopped, it goes on from where it was; cut off without a word, from what was last written down; and what the
// drive doesn't hold isn't there, whatever is written down.
func TestABigFileGoesOnFromWhereItWas(t *testing.T) {
	smallBigDownloads(t)
	countEveryByte()
	h, dir := newBigHub(t), t.TempDir()
	h.hold.Store(2_000_000)
	f := h.add("acme/Big-GGUF", "Big.gguf", 3_000_000, 5)
	dst := filepath.Join(dir, f.SaveAs)
	ctx, stop := context.WithCancelCause(context.Background())
	why := errors.New("the person's Stop")
	g := newBigGet(f, dir)
	go func() {
		for g.have.Load() < f.Size/3 {
			time.Sleep(time.Millisecond)
		}
		stop(why)
	}()
	if err := g.fetch(ctx); !errors.Is(err, why) {
		t.Fatalf("stopped: %v", err)
	}
	had := bigPartHas(dst, f.Size, f.SHA256)
	if had < f.Size/3 || had >= f.Size || had != g.have.Load() {
		t.Fatalf("%d bytes written down, %d counted", had, g.have.Load())
	}
	if fileExists(dst) {
		t.Error("it has its name already")
	}
	h.hold.Store(0)
	h.anew()
	g = newBigGet(f, dir)
	if err := bigFetched(t, g); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	if h.sent.Load() != f.Size-had {
		t.Errorf("%d bytes sent for the %d that were missing", h.sent.Load(), f.Size-had)
	}

	// A crash: more is in the file than was written down, and the part near the end never got there.
	part := bigPartName(dst)
	left := func(missing spans, holds int64) {
		b, _ := json.Marshal(bigPartFile{Size: f.Size, SHA256: f.SHA256, Missing: missing})
		if err := os.WriteFile(part+".json", b, 0o644); err != nil {
			t.Fatal(err)
		}
		all := bytes.Clone(h.bytesOf(f))
		for _, s := range missing {
			clear(all[s.From:s.To])
		}
		if err := os.WriteFile(part, all[:holds], 0o644); err != nil {
			t.Fatal(err)
		}
		h.sent.Store(0)
	}
	left(spans{{100_000, 200_000}, {900_000, 900_001}}, 2_500_000)
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	if h.sent.Load() != 100_001+500_000 {
		t.Errorf("%d bytes sent", h.sent.Load())
	}
	// A crash while its note was written: that one is torn, and the next has everything but its name. Or that's an older one.
	note := bigPartName(dst) + ".json"
	left(spans{{100_000, 200_000}}, f.Size)
	if err := errors.Join(os.Rename(note, note+".tmp"), os.WriteFile(note, []byte(`{"size":30`), 0o644)); err != nil {
		t.Fatal(err)
	}
	if n := bigPartHas(dst, f.Size, f.SHA256); n != f.Size-100_000 {
		t.Errorf("beside a torn note %d bytes count", n)
	}
	older, _ := json.Marshal(bigPartFile{Size: f.Size, SHA256: f.SHA256, Missing: spans{{100_000, 900_000}}})
	left(spans{{100_000, 200_000}}, f.Size)
	if err := os.WriteFile(note+".tmp", older, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	if h.sent.Load() != 100_000 {
		t.Errorf("beside an older note %d bytes were sent", h.sent.Load())
	}
	// From a server that gives no pieces, what's here isn't written again.
	left(spans{{100_000, f.Size}}, f.Size)
	mine := bytes.Clone(h.bytesOf(f))
	mine[5] ^= 1
	if err := os.WriteFile(part, mine, 0o644); err != nil {
		t.Fatal(err)
	}
	h.whole.Store(true)
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Fatal(err)
	}
	h.whole.Store(false)
	if got, err := os.ReadFile(part); err != nil || !bytes.Equal(got, mine) {
		t.Errorf("what was here was written again (%v)", err)
	}
	// What nobody knows anything about, and is longer besides, is begun anew.
	if err := errors.Join(os.Remove(note), os.WriteFile(part, make([]byte, f.Size+100_000), 0o644)); err != nil {
		t.Fatal(err)
	}
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Fatal(err)
	}
	arrived(t, h, f, dir)
	// Before anything comes it's written down that this file is on its way: the drive takes that, or it's said at once.
	bigSaveEvery = time.Hour
	h.stall.Store(1 << 20)
	ctx, stop = context.WithCancelCause(context.Background())
	another := f
	another.SaveAs = "Another.gguf"
	ended := make(chan error, 1)
	go func() { ended <- newBigGet(another, dir).fetch(ctx) }()
	note = bigPartName(filepath.Join(dir, another.SaveAs)) + ".json"
	for end := time.Now().Add(bigTestMost); !fileExists(note); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Error("nothing was written down as it began")
			break
		}
	}
	stop(why)
	<-ended
	// What says something else than the file it's for is no help: it's fetched from the start.
	for _, bad := range []string{"", "{", `{"size":3000000,"sha256":"00","missing":[]}`, `{"size":3000000,"sha256":"` + f.SHA256 + `","missing":[{"from":5,"to":4}]}`,
		`{"size":3000000,"sha256":"` + f.SHA256 + `","missing":[{"from":-5,"to":4}]}`, `{"size":3000000,"sha256":"` + f.SHA256 + `","missing":[{"from":5,"to":4000000}]}`} {
		if err := os.WriteFile(part+".json", []byte(bad), 0o644); err != nil {
			t.Fatal(err)
		}
		if n := bigPartHas(dst, f.Size, f.SHA256); n != 0 {
			t.Errorf("%q counts for %d bytes", bad, n)
		}
	}
}

func TestWhatEndsABigDownload(t *testing.T) {
	smallBigDownloads(t)
	h, dir := newBigHub(t), t.TempDir()
	f := h.add("acme/Big-GGUF", "Big.gguf", 400_000, 6)
	for _, c := range []struct {
		say  int32
		want string
	}{
		{401, "That page wants you to sign in or accept its terms first, so Chimera can't get it."},
		{403, "That page wants you to sign in or accept its terms first, so Chimera can't get it."},
		{404, "Hugging Face doesn't have this file any more."},
		{451, "Hugging Face said 451 Unavailable For Legal Reasons."},
	} {
		h.say.Store(c.say)
		h.refuse.Store(1 << 20)
		began := time.Now()
		if err := bigFetched(t, newBigGet(f, dir)); err == nil || err.Error() != c.want || time.Since(began) < bigNoFor {
			t.Errorf("%d: %v after %s", c.say, err, time.Since(began))
		}
	}
	h.refuse.Store(0)
	other := f
	other.Size++ // the page has a file of another size
	if err := bigFetched(t, newBigGet(other, t.TempDir())); !errors.Is(err, errBigOther) {
		t.Errorf("another size: %v", err)
	}
	// A page's bad minute is none of that: it's asked again.
	bigNoFor = bigTestMost
	h.say.Store(404)
	h.refuse.Store(3)
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Errorf("three times a page that isn't there, then the file: %v", err)
	}
	if err := os.Remove(bigPartName(filepath.Join(dir, f.SaveAs))); err != nil {
		t.Fatal(err)
	}
	// The drive is as full as it may get.
	g := newBigGet(f, dir)
	g.full = func() bool { return true }
	h.anew()
	h.hold.Store(200_000) // it isn't all here before that's looked at
	if err := bigFetched(t, g); !errors.Is(err, errBigFull) {
		t.Errorf("no room left: %v", err)
	}
	h.anew()
	// The folder goes while it comes, as a drive's does that's pulled out. It isn't made again.
	gone := filepath.Join(dir, "drive")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	g = newBigGet(f, gone)
	go func() {
		for g.have.Load() == 0 {
			time.Sleep(time.Millisecond)
		}
		_ = os.RemoveAll(gone)
		h.hold.Store(0) // it hears of that with the next bytes there are to write down
	}()
	if err := bigFetched(t, g); !errors.Is(err, errBigGone) {
		t.Errorf("its folder is gone: %v", err)
	}
	if fileExists(gone) {
		t.Error("the folder of a drive that's gone was made again")
	}
	if err := bigFetched(t, newBigGet(f, gone)); !errors.Is(err, errBigGone) {
		t.Errorf("begun with no drive: %v", err)
	}
	// A link where its part would be isn't followed.
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(elsewhere, bigPartName(filepath.Join(dir, f.SaveAs))+"x"); err == nil {
		linked := f
		linked.SaveAs = "Linked.gguf"
		_ = os.Rename(bigPartName(filepath.Join(dir, f.SaveAs))+"x", bigPartName(filepath.Join(dir, linked.SaveAs)))
		if err := bigFetched(t, newBigGet(linked, dir)); err == nil || fileExists(elsewhere) {
			t.Errorf("a link was written through: %v", err)
		}
	}
}

func TestABigFileIsCheckedByReadingItBack(t *testing.T) {
	smallBigDownloads(t)
	h, dir := newBigHub(t), t.TempDir()
	f := h.add("acme/Big-GGUF", "Big.gguf", 300_000, 7)
	h.wrong.Store(1)
	if err := bigFetched(t, newBigGet(f, dir)); err != nil {
		t.Fatal(err)
	}
	part, seen := bigPartName(filepath.Join(dir, f.SaveAs)), int64(0)
	if err := checkBigFile(context.Background(), part, f.Size, f.SHA256, func(n int64) { seen += n }, nil); !errors.Is(err, errBigWrong) || seen != f.Size {
		t.Errorf("a wrong byte: %v after %d bytes", err, seen)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := checkBigFile(ctx, part, f.Size, f.SHA256, func(int64) {}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	if err := checkBigFile(context.Background(), part, f.Size+1, f.SHA256, func(int64) { t.Error("one of another size was read") }, nil); !errors.Is(err, errBigWrong) {
		t.Errorf("another size: %v", err)
	}
	asked := 0
	if err := checkBigFile(context.Background(), part, f.Size, f.SHA256, func(int64) {}, func() bool { asked++; return true }); !errors.Is(err, errBigWrong) || asked != 1 {
		t.Errorf("asked %d times whether the computer is wanted for something else (%v)", asked, err)
	}
}

// The smallest of the list's files, from the real Hugging Face: over several connections, stopped in the middle and gone
// on with, it's the published one.
func TestARealFileComesFromHuggingFace(t *testing.T) {
	if os.Getenv("CHIMERA_TEST_NET") != "1" {
		t.Skip("downloads 6 MB from Hugging Face; CHIMERA_TEST_NET=1 runs it")
	}
	var f bigFileSpec
	for _, o := range bigOffers() {
		for _, b := range o.Builds {
			for _, x := range b.Files {
				if f.Size == 0 || x.Size < f.Size {
					f = x
				}
			}
		}
	}
	if f.Size > 10<<20 {
		t.Fatalf("the smallest one, %s, has %d bytes: too many for a test", f.Path, f.Size)
	}
	least := bigPieceLeast
	bigPieceLeast = 1 << 20
	t.Cleanup(func() { bigPieceLeast = least })
	dir := t.TempDir()
	g := newBigGet(f, dir)
	ctx, stop := context.WithTimeout(context.Background(), bigTestMost)
	defer stop()
	go func() {
		for g.have.Load() < f.Size/4 && ctx.Err() == nil {
			time.Sleep(time.Millisecond)
		}
		stop()
	}()
	err := g.fetch(ctx)
	had := bigPartHas(filepath.Join(dir, f.SaveAs), f.Size, f.SHA256)
	t.Logf("%s: %d of %d bytes, then stopped (%v)", f.Path, had, f.Size, err)
	if had == 0 {
		t.Error("nothing was kept")
	}
	g = newBigGet(f, dir)
	if err := bigFetched(t, g); err != nil {
		t.Fatal(err)
	}
	if err := checkBigFile(context.Background(), g.part, f.Size, f.SHA256, func(int64) {}, nil); err != nil {
		t.Error(err)
	}
}

func TestStretchesOfAFile(t *testing.T) {
	l := spans{{0, 100}}
	for _, c := range []struct {
		do   func()
		want string
	}{
		{func() { l = l.without(span{10, 20}) }, "[{0 10} {20 100}]"},
		{func() { l = l.without(span{90, 200}) }, "[{0 10} {20 90}]"},
		{func() { l = l.without(span{5, 5}) }, "[{0 10} {20 90}]"},
		{func() { l = l.with(span{12, 15}) }, "[{0 10} {12 15} {20 90}]"},
		{func() { l = l.with(span{10, 12}) }, "[{0 15} {20 90}]"},
		{func() { l = l.with(span{95, 95}) }, "[{0 15} {20 90}]"},
		{func() { l = l.with(span{89, 99}) }, "[{0 15} {20 99}]"},
		{func() { l = l.without(span{0, 1000}) }, "[]"},
	} {
		if c.do(); fmt.Sprint(l) != c.want {
			t.Fatalf("%v, want %s", l, c.want)
		}
	}
}

// Eight connections are eight only without HTTP/2, which Hugging Face speaks too.
func TestABigDownloadSpeaksHTTP1(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Proto) }))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	tr := bigClient.Transport.(*http.Transport).Clone()
	defer tr.CloseIdleConnections()
	if tr.TLSClientConfig == nil {
		tr.TLSClientConfig = &tls.Config{}
	}
	tr.TLSClientConfig.RootCAs = srv.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	res, err := (&http.Client{Transport: tr}).Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if b := make([]byte, 20); res.Proto != "HTTP/1.1" {
		n, _ := res.Body.Read(b)
		t.Errorf("%s, and the server says %s", res.Proto, b[:n])
	}
}
