package main

// Fetching one file of a big model (bigmodels.go): up to 110 GB over a home line, for hours. Hugging Face
// gives one connection a few megabytes a second at times, so eight fetch a piece each, one after another from
// the front of the file to its end. What's on the drive is written down beside the file every few seconds
// (after the drive was told to keep it), so a broken line, sleep, a crash or a drive that's pulled out costs
// a few seconds of it, never the file. Nothing here gives up because the line is bad: only a person's Stop, a
// full drive, and a page that has said for a good while that it won't give the file end it. The file is checked
// once it's whole (checkBigFile) and gets its name after that.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Variables, for tests.
var (
	bigConnections = 8
	bigPieceMost   = int64(256 << 20) // a connection's piece: near the end of a file smaller ones, so that all end together
	bigPieceLeast  = int64(16 << 20)
	bigSaveEvery   = 10 * time.Second
	bigTick        = time.Second      // the look at the connections, while a file is fetched
	bigRetryLeast  = time.Second      // between two tries that brought nothing, at first
	bigRetryMost   = 30 * time.Second // and at most
	bigPauseLeast  = time.Second      // what a server asks for when it asks for less
	bigCrawlAfter  = 20 * time.Second // how long a connection may be far slower than the others
	bigQuietAfter  = 10 * time.Second // nothing came for so long: the page says that it waits
	bigNoFor       = 10 * time.Minute // how long a page has to say no (it's gone, sign in) before it counts: pages have bad minutes
	bigBuffer      = int64(1 << 20)   // what a connection gathers before it's written: whole pages, past the file cache
	bigKeep        = (*os.File).Sync  // has the drive keep what was written to a file
	bigWrite       = (*os.File).WriteAt
)

// bigClient fetches the models. It speaks HTTP/1.1 on purpose (that's what the empty map says): with HTTP/2 the
// eight would be one connection.
var bigClient = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	TLSHandshakeTimeout:   20 * time.Second,
	ResponseHeaderTimeout: time.Minute,
	IdleConnTimeout:       90 * time.Second,
	MaxIdleConnsPerHost:   8,
	DisableCompression:    true,
	TLSNextProto:          map[string]func(string, *tls.Conn) http.RoundTripper{},
}}

// errBigPage is a page's answer that asking again won't change, in words for the person.
type errBigPage struct{ msg string }

func (e errBigPage) Error() string { return e.msg }

var (
	errBigSignIn = errBigPage{"That page wants you to sign in or accept its terms first, so Chimera can't get it."}
	errBigOther  = errBigPage{"Hugging Face has another file there now than the one Chimera knows."}
)

// Why a file, or a connection, can't go on by itself.
var (
	errBigFull    = errors.New("the drive is full")
	errBigGone    = errors.New("the drive isn't there")
	errBigFormat  = errors.New("the drive's format can't hold files over 4 GB")
	errBigDrive   = errors.New("the drive has trouble")
	errBigWrong   = errors.New("it isn't the published file")
	errBigWhole   = errors.New("the server gives no pieces of a file") // it goes on over one connection
	errBigStalled = errors.New("nothing came for a while")
	errBigCrawls  = errors.New("it's far slower than the others")
	errBigAwake   = errors.New("this computer slept")
)

// errBigLater is an answer to come back for: after a while, or after as long as it says.
type errBigLater struct {
	msg   string
	after time.Duration // 0: it didn't say
	slow  bool          // it asked for fewer requests
}

func (e errBigLater) Error() string { return e.msg }

// ---------- what's missing of a file ----------

// span is a stretch of a file: from From up to To, without To.
type span struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

func (s span) size() int64 { return max(0, s.To-s.From) }

// spans are stretches of a file, in order and apart.
type spans []span

func (l spans) size() (n int64) {
	for _, s := range l {
		n += s.size()
	}
	return n
}

// without is l less x.
func (l spans) without(x span) spans {
	out := l[:0:0]
	for _, s := range l {
		if x.size() == 0 || x.To <= s.From || x.From >= s.To {
			out = append(out, s)
			continue
		}
		for _, part := range []span{{s.From, x.From}, {x.To, s.To}} {
			if part.size() > 0 {
				out = append(out, part)
			}
		}
	}
	return out
}

// with is l and x.
func (l spans) with(x span) spans {
	if x.size() == 0 {
		return l
	}
	out := l[:0:0]
	for _, s := range l {
		switch {
		case s.To < x.From:
			out = append(out, s)
		case x.To < s.From:
			out = append(out, x)
			x = s
		default: // they touch
			x = span{min(x.From, s.From), max(x.To, s.To)}
		}
	}
	return append(out, x)
}

// ---------- the line to Hugging Face ----------

// bigLine is how the line is, for all connections of a model's download: when one may ask, what it waits for,
// and how fast bytes come. While nothing gets through one connection tries for all of them.
type bigLine struct {
	probe chan struct{} // whoever holds it tries

	mu    sync.Mutex
	fails int       // tries since the last byte
	until time.Time // no one tries again before then
	pause time.Time // nor before then, whatever comes meanwhile: the server asked for it
	why   string    // net (no way there), later (it's there and can't now), slow (it asked for a pause)
	turnN int       // the try the count stands at: eight connections that break together are one
	last  time.Time // when a byte last came
	no    time.Time // since when the page's answer is no
	busy  int       // connections that write down what came: they don't listen meanwhile
	woke  chan struct{}

	came  atomic.Int64 // bytes that came, for the speed
	seen  [16]lineLook // the last looks at that, one a second
	seenN int
}

type lineLook struct {
	at time.Time
	n  int64
}

func newBigLine() *bigLine {
	return &bigLine{probe: make(chan struct{}, 1), last: time.Now(), woke: make(chan struct{})}
}

// turn waits until a connection may ask. The turn it gets back is for bad, and done, which it calls when it has
// heard one way or the other, lets the next one try.
func (l *bigLine) turn(ctx context.Context) (n int, done func(), err error) {
	for {
		if err := ctx.Err(); err != nil {
			return 0, nil, err
		}
		wait, trouble, n, woke := l.now()
		if wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-woke:
			case <-ctx.Done():
			}
			t.Stop()
			continue
		}
		if !trouble {
			return n, func() {}, nil
		}
		select {
		case l.probe <- struct{}{}:
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
		if wait, trouble, n, _ = l.now(); wait > 0 || !trouble { // the one before has heard by now: it got through, or it's to wait
			<-l.probe
			continue
		}
		return n, sync.OnceFunc(func() { <-l.probe }), nil
	}
}

// now is how long a connection has to wait before it asks, and whether nothing gets through.
func (l *bigLine) now() (wait time.Duration, trouble bool, n int, woke chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return max(time.Until(l.until), time.Until(l.pause)), l.fails > 0, l.turnN, l.woke
}

// good: bytes came.
func (l *bigLine) good(n int64) {
	l.came.Add(n)
	l.mu.Lock()
	l.last, l.no = time.Now(), time.Time{}
	if l.fails > 0 {
		l.fails, l.until, l.why = 0, time.Time{}, ""
		l.turnN++
	}
	l.mu.Unlock()
}

// bad: turn n brought nothing. The next try waits a little longer each time, or as long as the server asks.
// It says whether the answer has been no for so long that it counts.
func (l *bigLine) bad(n int, err error) (no bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if n != l.turnN {
		return false // counted already, or it got through meanwhile
	}
	l.turnN++
	l.fails++
	l.why = "net"
	l.until = time.Now().Add(min(bigRetryLeast<<min(l.fails-1, 10), bigRetryMost))
	var later errBigLater
	var page errBigPage
	switch {
	case errors.As(err, &page):
		l.why = "later"
		if l.no.IsZero() {
			l.no = time.Now()
		}
		return time.Since(l.no) >= bigNoFor
	case errors.As(err, &later):
		l.why = "later"
		if later.slow {
			l.why = "slow"
		}
		if later.after > 0 {
			l.pause = time.Now().Add(max(later.after, bigPauseLeast))
		}
	}
	return false
}

// again has everyone ask at once: this computer has just woken up. Only what's left of a pause that the server asked for
// still holds.
func (l *bigLine) again(slept time.Duration) {
	l.mu.Lock()
	l.until, l.pause, l.last, l.no = time.Time{}, l.pause.Add(-slept), time.Now(), time.Time{}
	if time.Until(l.pause) <= 0 {
		l.fails, l.why = 0, ""
	}
	l.turnN++
	close(l.woke)
	l.woke = make(chan struct{})
	l.mu.Unlock()
}

// begin: a file is next. Until its first bytes come the page doesn't say that it waits.
func (l *bigLine) begin() {
	l.mu.Lock()
	l.last = time.Now()
	l.mu.Unlock()
}

// writing: a connection begins to write down what came (1), or has done so (-1).
func (l *bigLine) writing(n int) {
	l.mu.Lock()
	l.busy += n
	l.last = time.Now()
	l.mu.Unlock()
}

// look notes how much has come, once a second (bigGet.watch).
func (l *bigLine) look(now time.Time) {
	l.mu.Lock()
	l.seen[l.seenN%len(l.seen)] = lineLook{now, l.came.Load()}
	l.seenN++
	l.mu.Unlock()
}

// state is how fast bytes come (a second, over the last quarter of a minute), and what the line waits for,
// until when ("" while they come).
func (l *bigLine) state() (rate float64, why string, until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fails > 0 {
		if l.pause.After(l.until) {
			return 0, l.why, l.pause
		}
		return 0, l.why, l.until
	}
	if l.busy == 0 && time.Since(l.last) > bigQuietAfter {
		return 0, "net", time.Time{}
	}
	if l.seenN == 0 {
		return 0, "", time.Time{}
	}
	first := l.seen[max(0, l.seenN-len(l.seen))%len(l.seen)]
	last := l.seen[(l.seenN-1)%len(l.seen)]
	if dt := last.at.Sub(first.at).Seconds(); dt >= 1 {
		rate = float64(last.n-first.n) / dt
	}
	return rate, "", time.Time{}
}

// retryAfter is how long a server asks to be left alone: Retry-After, in seconds or as a date, else what's
// left of Hugging Face's own count (RateLimit: "resolvers";r=0;t=123). 0 when it doesn't say.
func retryAfter(h http.Header) time.Duration {
	most := 15 * time.Minute
	v := strings.TrimSpace(h.Get("Retry-After"))
	if n, err := strconv.Atoi(v); err == nil && n >= 0 {
		return min(time.Duration(min(n, 86400))*time.Second, most)
	}
	if t, err := http.ParseTime(v); err == nil {
		return min(max(time.Until(t), 0), most)
	}
	if m := rateLimitRe.FindStringSubmatch(h.Get("RateLimit")); m != nil {
		n, _ := strconv.Atoi(m[1])
		return min(time.Duration(n)*time.Second, most)
	}
	return 0
}

var rateLimitRe = regexp.MustCompile(`;\s*t=(\d{1,5})(?:\D|$)`)

// ---------- one file ----------

// bigGet is one file on its way.
type bigGet struct {
	url   string
	part  string // where it's put together: its name with .incomplete (what's missing of it is in its notes, bigNotes)
	size  int64
	sum   string
	line  *bigLine
	there func() bool // whether the drive it goes to is there
	full  func() bool // whether that drive is as full as it may get (nil: until it takes no more)

	have atomic.Int64 // bytes that are on the drive

	mu      sync.Mutex
	f       *os.File
	missing spans
	claims  map[int]span // what each connection is on, from where it is
	conns   map[int]*bigConn
	pace    float64 // what a connection brings a second here, lately
	dirty   bool    // something came since what's missing was last written down
}

// bigConn is a connection as watch looks at it.
type bigConn struct {
	stop   context.CancelCauseFunc
	last   time.Time // when a byte last came (guarded by bigGet.mu)
	since  time.Time // and how many since then
	got    int64
	writes bool // it writes down what it has
}

// bigPartFile is what's written down of a file that isn't whole yet.
type bigPartFile struct {
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Missing spans  `json:"missing"`
}

func bigPartName(dst string) string { return dst + ".incomplete" }

// bigPartHas is how much of a file an earlier download left beside dst (0: nothing, or nothing it can go on from).
func bigPartHas(dst string, size int64, sum string) int64 {
	part := bigPartName(dst)
	st, err := os.Lstat(part)
	if err != nil || !st.Mode().IsRegular() {
		return 0
	}
	return size - readBigPart(part, size, sum, st.Size()).size()
}

// bigNotes are where it's written down what's missing of the file at part: the note, and the next one until it has the
// note's name.
func bigNotes(part string) []string { return []string{part + ".json", part + ".json.tmp"} }

// readBigPart is what's missing of the file at part, holding that many bytes: all of it when nothing says. A crash, or a
// drive that's pulled out, may leave one of its notes torn. Whatever is whole was right when it was written, and there's
// only ever less missing, so the one with the least counts.
func readBigPart(part string, size int64, sum string, holds int64) spans {
	missing := spans{{0, size}}
	for _, note := range bigNotes(part) {
		if l, ok := readBigNote(note, size, sum); ok && l.size() < missing.size() {
			missing = l
		}
	}
	return missing.with(span{min(holds, size), size}) // what the file is too short to hold isn't there, whatever is written down
}

func readBigNote(path string, size int64, sum string) (missing spans, ok bool) {
	var p bigPartFile
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &p) != nil || p.Size != size || !strings.EqualFold(p.SHA256, sum) || len(p.Missing) > 1000 {
		return nil, false
	}
	for _, s := range p.Missing {
		if s.From < 0 || s.To > size || s.size() == 0 {
			return nil, false
		}
		missing = missing.with(s)
	}
	return missing, true
}

// writeBigNote writes a note and waits until the drive has it: one that got no further than its name would be empty after
// a crash.
func writeBigNote(path string, b []byte) error {
	_ = os.Remove(path)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err = f.Write(b); err == nil {
		err = bigKeep(f)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// fetch gets what's missing of the file and leaves it whole in part. It ends when it has it, when ctx does,
// or with one of the reasons above.
func (g *bigGet) fetch(ctx context.Context) error {
	if st, err := os.Lstat(g.part); err == nil && !st.Mode().IsRegular() {
		return errBigPage{filepath.Base(g.part) + " is in the way: it isn't a file."}
	}
	f, err := os.OpenFile(g.part, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return g.driveTrouble(err)
	}
	defer f.Close()
	noCache(f)
	withHoles(f)
	st, err := f.Stat()
	if err != nil {
		return g.driveTrouble(err)
	}
	g.mu.Lock()
	g.f, g.claims, g.conns = f, map[int]span{}, map[int]*bigConn{}
	g.missing = readBigPart(g.part, g.size, g.sum, st.Size())
	left := g.missing.size()
	g.dirty = left == g.size
	g.mu.Unlock()
	if left == g.size && st.Size() > 0 { // nothing in it to go on from
		if err := f.Truncate(0); err != nil {
			return g.driveTrouble(err)
		}
	}
	g.have.Store(g.size - left)
	if left == 0 {
		return nil
	}
	if err := g.save(); err != nil { // the drive can hold what's missing, and it's this file's from the start
		return err
	}
	g.line.begin()
	watched, unwatch := context.WithCancel(ctx)
	seen := make(chan struct{})
	go func() { defer close(seen); g.watch(watched) }()
	for {
		if err = g.pieces(ctx); !errors.Is(err, errBigWhole) {
			break
		}
		log.Printf("big models: %s comes over one connection: its server gives no pieces", filepath.Base(g.part))
		if err = g.stream(ctx); err != nil || g.left() == 0 {
			break
		}
	}
	unwatch()
	<-seen
	if serr := g.save(); err == nil {
		err = serr
	}
	return err
}

// save writes down what's missing, once the drive has what isn't.
func (g *bigGet) save() error {
	g.mu.Lock()
	if !g.dirty {
		g.mu.Unlock()
		return nil
	}
	b, _ := json.Marshal(bigPartFile{Size: g.size, SHA256: g.sum, Missing: g.missing})
	g.dirty = false
	g.mu.Unlock()
	err := bigKeep(g.f)
	if err == nil { // the folder isn't made: on a drive that's gone it would be made on the computer's own
		note := bigNotes(g.part)
		if err = writeBigNote(note[1], b); err == nil {
			err = os.Rename(note[1], note[0])
		}
	}
	if err != nil {
		g.mu.Lock()
		g.dirty = true
		g.mu.Unlock()
		return g.driveTrouble(err)
	}
	return nil
}

// driveTrouble is what a drive's error means.
func (g *bigGet) driveTrouble(err error) error {
	switch {
	case driveFull(err):
		return errBigFull
	case errors.Is(err, syscall.EFBIG):
		return errBigFormat
	case !g.there():
		return errBigGone
	}
	log.Printf("big models: %s can't be written: %v", g.part, err)
	return fmt.Errorf("%w (%w)", errBigDrive, err)
}

// pieces fetches what's missing over several connections. The first one goes ahead: what it hears says
// whether there's any point in the others.
func (g *bigGet) pieces(ctx context.Context) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	heard := make(chan struct{})
	hear := sync.OnceFunc(func() { close(heard) })
	var wg sync.WaitGroup
	run := func(n int) {
		defer wg.Done()
		if err := g.connection(ctx, n, hear); err != nil {
			cancel(err)
		}
	}
	wg.Add(1)
	go run(0)
	select {
	case <-heard:
	case <-ctx.Done():
	}
	more := int(min(int64(bigConnections), (g.left()+bigPieceLeast-1)/bigPieceLeast))
	for n := 1; n < more && ctx.Err() == nil; n++ {
		wg.Add(1)
		go run(n)
		_ = rest(ctx, 50*time.Millisecond)
	}
	wg.Wait()
	if g.left() == 0 {
		return nil
	}
	return context.Cause(ctx)
}

// left is how much is missing.
func (g *bigGet) left() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.missing.size()
}

// connection fetches one piece after another until there's none left to take.
func (g *bigGet) connection(ctx context.Context, n int, heard func()) error {
	buf := alignedBuf(int(bigBuffer))
	for g.claim(n) {
		for g.onIt(n).size() > 0 {
			turn, done, err := g.line.turn(ctx)
			if err != nil {
				return context.Cause(ctx)
			}
			got, err := g.ask(ctx, n, buf, func() { done(); heard() })
			err = g.weigh(ctx, turn, got, err)
			done()
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// weigh decides what a request's end means: nil to ask again, or go on.
func (g *bigGet) weigh(ctx context.Context, turn int, got int64, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	switch {
	case errors.Is(err, errBigFull), errors.Is(err, errBigGone), errors.Is(err, errBigFormat), errors.Is(err, errBigDrive),
		errors.Is(err, errBigWhole):
		return err
	case errors.Is(err, errBigAwake), errors.Is(err, errBigCrawls):
		return nil
	case got > 0: // it broke off after bringing something: it's asked for the rest
		if err := rest(ctx, 200*time.Millisecond); err != nil {
			return context.Cause(ctx)
		}
		return nil
	}
	if g.line.bad(turn, err) {
		return err
	}
	return nil
}

// claim gives connection n the next piece nobody is on, from the front of the file: false when there's none.
func (g *bigGet) claim(n int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.claims, n)
	free := g.missing
	for _, s := range g.claims {
		free = free.without(s)
	}
	if len(free) == 0 {
		return false
	}
	s := free[0]
	size := min(max(free.size()/int64(4*bigConnections), bigPieceLeast), bigPieceMost)
	if to := (s.From + size) / bigBuffer * bigBuffer; to > s.From && to < s.To { // whole pages for each
		s.To = to
	}
	g.claims[n] = s
	return true
}

func (g *bigGet) onIt(n int) span {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.claims[n]
}

// ask has the server send what connection n is on, and writes it down as it comes. heard is told once it comes.
// It says how much came.
func (g *bigGet) ask(ctx context.Context, n int, buf []byte, heard func()) (int64, error) {
	s := g.onIt(n)
	whole := s == span{0, g.size}
	r, err := g.open(ctx, n, s, whole)
	if err != nil {
		return 0, err
	}
	defer r.close()
	r.heard = heard
	began := time.Now()
	for at := s.From; at < s.To; {
		room := min(bigBuffer-at%bigBuffer, s.To-at)
		k, err := io.ReadFull(r, buf[:room])
		if k > 0 {
			if werr := g.write(n, buf[:k], at); werr != nil {
				return r.got, werr
			}
			at += int64(k)
			g.wrote(n, at-int64(k), at)
		}
		if err != nil {
			return r.got, r.why(err)
		}
	}
	g.mu.Lock()
	g.paced(float64(r.got) / max(time.Since(began).Seconds(), 0.001))
	g.mu.Unlock()
	return r.got, nil
}

// paced notes what a connection brought a second (with g.mu held).
func (g *bigGet) paced(rate float64) {
	if g.pace == 0 {
		g.pace = rate
	}
	g.pace += (rate - g.pace) / 5
}

// stream gets the file over one connection from its start, for a server that gives no pieces. What's there
// already isn't written again, and none of it is lost when the connection breaks: then pieces are asked for once
// more, since it may have been something on the way that gave none.
func (g *bigGet) stream(ctx context.Context) error {
	g.mu.Lock()
	g.claims = map[int]span{}
	g.mu.Unlock()
	turn, done, err := g.line.turn(ctx)
	if err != nil {
		return context.Cause(ctx)
	}
	defer done()
	got, err := g.streamed(ctx, alignedBuf(int(bigBuffer)), done)
	return g.weigh(ctx, turn, got, err)
}

func (g *bigGet) streamed(ctx context.Context, buf []byte, heard func()) (int64, error) {
	r, err := g.open(ctx, 0, span{0, g.size}, true)
	if err != nil {
		return 0, err
	}
	defer r.close()
	r.heard = heard
	for at := int64(0); at < g.size; {
		k, err := io.ReadFull(r, buf[:min(bigBuffer, g.size-at)])
		to := at + int64(k)
		g.mu.Lock()
		need := g.missing.size() != g.missing.without(span{at, to}).size()
		g.mu.Unlock()
		if need {
			if werr := g.write(0, buf[:k], at); werr != nil {
				return r.got, werr
			}
			g.wrote(-1, at, to)
		}
		at = to
		g.mu.Lock()
		over := len(g.missing.without(span{0, at})) == 0
		g.mu.Unlock()
		if over && err == nil {
			return r.got, nil
		}
		if err != nil {
			return r.got, r.why(err)
		}
	}
	return r.got, nil
}

// write puts what connection n brought on the drive. A drive may take its time over it: one whose format can't have gaps in
// a file (exFAT) fills those first. That isn't held against the line, nor against the connection.
func (g *bigGet) write(n int, b []byte, at int64) error {
	began := time.Now()
	g.writing(n, 1, 0)
	_, err := bigWrite(g.f, b, at)
	g.writing(n, -1, time.Since(began))
	if err != nil {
		return g.driveTrouble(err)
	}
	return nil
}

func (g *bigGet) writing(n, more int, took time.Duration) {
	g.line.writing(more)
	g.mu.Lock()
	defer g.mu.Unlock()
	if c := g.conns[n]; c != nil {
		c.writes, c.last, c.since = more > 0, time.Now(), c.since.Add(took)
	}
}

// wrote notes that a stretch is on the drive (connection n's, -1: nobody's).
func (g *bigGet) wrote(n int, from, to int64) {
	g.mu.Lock()
	was := g.missing.size()
	g.missing = g.missing.without(span{from, to})
	now := g.missing.size()
	if n >= 0 {
		c := g.claims[n]
		c.From = to
		g.claims[n] = c
	}
	g.dirty = true
	g.mu.Unlock()
	g.have.Add(was - now)
}

// bigAnswer is a server's answer as it's read: every byte is noted for the connection and the line.
type bigAnswer struct {
	g     *bigGet
	n     int
	ctx   context.Context
	body  io.ReadCloser
	heard func()
	got   int64
	close func()
}

func (r *bigAnswer) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		if r.got == 0 && r.heard != nil {
			defer r.heard()
		}
		r.got += int64(n)
		r.g.line.good(int64(n))
		r.g.mu.Lock()
		if c := r.g.conns[r.n]; c != nil {
			c.last = time.Now()
			c.got += int64(n)
		}
		r.g.mu.Unlock()
	}
	return n, err
}

// why is why reading it ended: what watch stopped it for, when it did.
func (r *bigAnswer) why(err error) error {
	if r.ctx.Err() != nil {
		return context.Cause(r.ctx)
	}
	return err
}

// open asks for a stretch of the file (all of it: without saying so, which every server understands) and
// checks what the answer is.
func (g *bigGet) open(ctx context.Context, n int, s span, whole bool) (*bigAnswer, error) {
	rctx, cancel := context.WithCancelCause(ctx)
	conn := &bigConn{stop: cancel, last: time.Now(), since: time.Now()}
	g.mu.Lock()
	g.conns[n] = conn
	g.mu.Unlock()
	end := func() {
		g.mu.Lock()
		if g.conns[n] == conn {
			delete(g.conns, n)
		}
		g.mu.Unlock()
		cancel(nil)
	}
	res, err := bigAsk(rctx, g.url, s, whole)
	if err == nil {
		if err = bigAnswerOK(res, g.url, s, whole, g.size); err != nil {
			res.Body.Close()
		}
	} else if rctx.Err() != nil {
		err = context.Cause(rctx)
	}
	if err != nil {
		end()
		return nil, err
	}
	return &bigAnswer{g: g, n: n, ctx: rctx, body: res.Body, close: func() { res.Body.Close(); end() }}, nil
}

// bigAsk asks a server for a stretch of a file.
func bigAsk(ctx context.Context, rawURL string, s span, whole bool) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, errBigPage{err.Error()}
	}
	if !whole {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", s.From, s.To-1))
	}
	req.Header.Set("User-Agent", "Chimera/"+Version)
	return bigClient.Do(req)
}

var contentRangeRe = regexp.MustCompile(`^bytes (\d+)-(\d+)/(\d+|\*)$`)

// bigAnswerOK says whether an answer is that stretch of a file of that size, or what else it means.
func bigAnswerOK(res *http.Response, asked string, s span, whole bool, size int64) error {
	// A page's own answer counts for good; what it sends on to (a store with addresses that run out) is asked again.
	own := false
	if u, err := url.Parse(asked); err == nil && res.Request != nil {
		own = res.Request.URL.Host == u.Host
	}
	switch code := res.StatusCode; {
	case code == http.StatusPartialContent && !whole:
		m := contentRangeRe.FindStringSubmatch(res.Header.Get("Content-Range"))
		if m == nil {
			return errBigLater{msg: "the server didn't say which piece it sent"}
		}
		if from, _ := strconv.ParseInt(m[1], 10, 64); from != s.From {
			return errBigLater{msg: "the server sent another piece"}
		}
		if total, err := strconv.ParseInt(m[3], 10, 64); err == nil && total != size {
			return errBigOther
		}
		return nil
	case code == http.StatusOK:
		if res.ContentLength >= 0 && res.ContentLength != size {
			return errBigOther
		}
		if !whole {
			return errBigWhole
		}
		return nil
	case code == http.StatusTooManyRequests, code == http.StatusServiceUnavailable:
		after := retryAfter(res.Header)
		if after == 0 && code == http.StatusTooManyRequests {
			after = bigRetryMost
		}
		return errBigLater{msg: res.Request.URL.Host + " said " + res.Status, after: after, slow: code == http.StatusTooManyRequests}
	case own && (code == http.StatusUnauthorized || code == http.StatusForbidden):
		return errBigSignIn
	case own && (code == http.StatusNotFound || code == http.StatusGone):
		return errBigPage{"Hugging Face doesn't have this file any more."}
	case code == http.StatusRequestedRangeNotSatisfiable:
		return errBigOther
	case code >= 500, code == http.StatusRequestTimeout, !own:
		return errBigLater{msg: res.Request.URL.Host + " said " + res.Status}
	}
	return errBigPage{"Hugging Face said " + res.Status + "."}
}

// bigSlept is how long this computer slept between two looks at the time: the clock Go counts with stood still, the one
// on the wall didn't. (A variable, for tests.)
var bigSlept = func(last, now time.Time) time.Duration { return now.Round(0).Sub(last.Round(0)) - now.Sub(last) }

// watch looks at the connections once a second while a file is fetched: one that brings nothing, or far less
// than the others, is asked again; all are when this computer has slept; and what's missing is written down now
// and then.
func (g *bigGet) watch(ctx context.Context) {
	tick := time.NewTicker(bigTick)
	defer tick.Stop()
	last, saved := time.Now(), time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if slept := bigSlept(last, now); slept > 20*time.Second {
			log.Printf("big models: this computer slept for %s; asking again", slept.Round(time.Second))
			g.line.again(slept)
			g.stopConns(errBigAwake)
		}
		last = now
		g.line.look(now)
		g.lookAtConns(now)
		if now.Sub(saved) >= bigSaveEvery {
			saved = now
			err := g.save()
			if err == nil && g.full != nil && g.full() {
				err = errBigFull
			}
			if err != nil {
				g.stopConns(err) // they end with it: it's what stopped the file
			}
		}
	}
}

func (g *bigGet) stopConns(why error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, c := range g.conns {
		c.stop(why)
	}
}

// lookAtConns has a connection ask again that brings nothing, or far less than one usually does here: the last
// piece of a file would take an hour over it that another connection brings in a minute.
func (g *bigGet) lookAtConns(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for n, c := range g.conns {
		if c.writes {
			continue
		}
		on := now.Sub(c.since)
		if now.Sub(c.last) > dlStall {
			c.stop(errBigStalled)
			continue
		}
		if on < bigCrawlAfter {
			continue
		}
		rate := float64(c.got) / on.Seconds()
		if rate < g.pace/10 && float64(g.claims[n].size()) > rate*60 {
			g.pace *= 0.7 // when it's the whole line that's slow now, that's soon the usual pace
			c.stop(errBigCrawls)
			continue
		}
		g.paced(rate)
		c.since, c.got = now, 0
	}
}

// ---------- its check ----------

// checkBigFile reads a whole file back and compares it with its published SHA-256. seen is told of every bit
// read; easy says that the computer is wanted for something else, and the reading takes its time then.
func checkBigFile(ctx context.Context, path string, size int64, sum string, seen func(int64), easy func() bool) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	noCache(f)
	if st, err := f.Stat(); err != nil {
		return err
	} else if st.Size() != size {
		return errBigWrong
	}
	h, buf := sha256.New(), alignedBuf(copyIO)
	for at := int64(0); at < size; {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		k := int(min(copyIO, size-at))
		began := time.Now()
		if _, err := f.ReadAt(buf[:k], at); err != nil {
			return err
		}
		h.Write(buf[:k])
		at += int64(k)
		seen(int64(k))
		if easy != nil && easy() {
			if err := rest(ctx, 3*time.Since(began)); err != nil {
				return context.Cause(ctx)
			}
		}
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), sum) {
		return errBigWrong
	}
	return nil
}
