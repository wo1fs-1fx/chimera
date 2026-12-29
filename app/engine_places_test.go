package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- who goes next, without a server ----------

// TestWhoGoesOnAServerNext goes through the rules of the line one by one: who is let on beside others, who waits, and for what.
func TestWhoGoesOnAServerNext(t *testing.T) {
	type stand struct {
		s     *seat
		said  chan bool
		ended chan error
	}
	ctx := context.Background()
	server := company{most: 3, pool: 10000}
	come := func(p *places, lent bool, wants int) *stand {
		x := &stand{s: &seat{lent: lent, end: func() {}}, said: make(chan bool, 100), ended: make(chan error, 1)}
		var plan func() company
		if wants > 0 { // 0: it has to be alone
			plan = func() company { return company{server.most, server.pool, wants} }
		}
		waits := make(chan struct{})
		go func() {
			var once sync.Once
			x.ended <- p.join(ctx, x.s, plan, func(short bool) { x.said <- short; once.Do(func() { close(waits) }) })
		}()
		select { // it's on the server, or in line
		case err := <-x.ended:
			x.ended <- err
		case <-waits:
		case <-time.After(5 * time.Second):
			t.Fatal("it neither goes nor waits")
		}
		return x
	}
	on := func(x *stand) bool {
		select {
		case err := <-x.ended:
			x.ended <- err
			return err == nil
		case <-time.After(50 * time.Millisecond):
			return false
		}
	}
	// share is a reply that had it to itself letting others on, with as much kept for it as it wants.
	share := func(p *places, x *stand, wants int) {
		t.Helper()
		if stayed, err := p.keep(ctx, x.s, company{server.most, server.pool, wants}, nil, nil); !stayed || err != nil {
			t.Fatalf("it didn't stay: %v", err)
		}
	}
	line := func() *places { return &places{mu: &sync.Mutex{}} }

	// The first has it to itself until it says otherwise. Then as many come as there are places, and as fit.
	p := line()
	a, b, c, d := come(p, true, 3000), come(p, true, 3000), come(p, true, 3000), come(p, true, 1000)
	if !on(a) || !a.s.alone || on(b) || on(c) || on(d) {
		t.Fatal("the first should have the server to itself")
	}
	if share(p, a, 3000); !on(b) || !on(c) || b.s.alone || on(d) {
		t.Fatal("three places, and three that fit: the second and the third should be on, the fourth not")
	}
	if p.leave(a.s); !on(d) {
		t.Fatal("a place is free, and the fourth isn't on it")
	}
	for _, x := range []*stand{b, c, d} {
		p.leave(x.s)
	}
	if len(p.on)+len(p.line) != 0 {
		t.Fatalf("all have left: %d on, %d in line", len(p.on), len(p.line))
	}

	// One that doesn't fit beside the others waits, says that it's for want of room, and nobody goes before it.
	p = line()
	a, b, c = come(p, true, 6000), come(p, true, 5000), come(p, true, 100)
	share(p, a, 6000)
	if on(b) || on(c) {
		t.Fatal("no room for the second, and the third shouldn't go before it")
	}
	for end := time.Now().Add(2 * time.Second); ; {
		if short := <-b.said; short {
			break
		} else if time.Now().After(end) {
			t.Fatal("the second never said that there's no room for it")
		}
	}
	if share(p, a, 4000); !on(b) || !on(c) { // the first needs less for its next request
		t.Fatal("there's room for both now")
	}

	// It takes more as it writes, of what nobody has, and stops when that's gone.
	a.s.reads, b.s.reads = 3000, 4400
	if a.s.more(100) != true || a.s.room != 4000 {
		t.Fatalf("within its room: %d kept", a.s.room)
	}
	if !a.s.more(600) || a.s.room != 4900 { // 10,000 less 5,000, 100 and its own
		t.Fatalf("past its room it gets what there is: %d kept", a.s.room)
	}
	if a.s.more(1500) {
		t.Fatal("all of the window is kept for somebody, and it went on")
	}
	if p.leave(b.s); !a.s.more(1500) || a.s.room != 4900+placeStep {
		t.Fatalf("there's room again: %d kept", a.s.room)
	}

	// One that has to be alone waits for the others to be off, and those that come after it wait behind it.
	p = line()
	a, b = come(p, true, 1000), come(p, true, 0)
	c = come(p, true, 1000)
	share(p, a, 1000)
	if on(b) || on(c) {
		t.Fatal("one that has to be alone, and one behind it, went on beside another")
	}
	if p.leave(a.s); !on(b) || !b.s.alone || on(c) {
		t.Fatal("the one that has to be alone should be, now")
	}
	if share(p, b, 1000); !on(c) {
		t.Fatal("done with that, it lets others on")
	}

	// One on the server that needs it to itself gets off, and is the next: before those that came after it.
	d = come(p, true, 1000)
	e := come(p, true, 1000)
	if !on(d) || on(e) {
		t.Fatal("three places")
	}
	type back struct {
		stayed bool
		err    error
	}
	alone := make(chan back, 1)
	go func() {
		stayed, err := p.solo(ctx, b.s, nil, func(bool) {})
		alone <- back{stayed, err}
	}()
	waitUntil(t, "it to be in line", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return slices.Contains(p.line, b.s) })
	if p.leave(c.s); on(e) {
		t.Fatal("one that came later went before it")
	}
	// Another that's on the server gets off as well for one that came before it, as soon as its request is over.
	kept := make(chan back, 1)
	go func() {
		stayed, err := p.keep(ctx, d.s, company{3, 10000, 1000}, func() company { return company{3, 10000, 1000} }, func(bool) {})
		kept <- back{stayed, err}
	}()
	if r := <-alone; r.stayed || r.err != nil || !b.s.alone {
		t.Fatalf("by itself: %+v", r)
	}
	if share(p, b, 1000); (<-kept).stayed || !on(e) {
		t.Fatal("the one that made way, and the one behind it, should be on again")
	}

	// A step for another computer doesn't go beside a reply of this computer's own, but that goes beside such a step. While
	// steps wait for that, more of this computer's own go, for a while.
	was := placePassed
	defer func() { placePassed = was }()
	p = line()
	ours, step, more := come(p, false, 1000), come(p, true, 1000), come(p, false, 1000)
	if share(p, ours, 1000); on(step) || !on(more) {
		t.Fatal("beside a reply of this computer's own: another of its own should be on, a step for another computer not")
	}
	placePassed = 0
	late := come(p, false, 1000)
	if on(late) {
		t.Fatal("the step has waited long enough: nobody should go before it")
	}
	if stayed, _ := p.keep(ctx, ours.s, company{3, 10000, 1200}, nil, nil); !stayed {
		t.Fatal("a reply of this computer's own got off the server for a step for another")
	}
	p.leave(ours.s)
	if on(step) || on(late) {
		t.Fatal("there's one of this computer's own on it still")
	}
	if p.leave(more.s); !on(step) || !step.s.alone {
		t.Fatal("now the step should be on")
	}
	if share(p, step, 1000); !on(late) {
		t.Fatal("this computer's own goes beside a step for another")
	}

	// The same while it waits for want of room, or for the server to itself: one of this computer's own that fits goes before it, for
	// a while. Another step for others doesn't.
	for what, wants := range map[string]int{"for want of room": 8000, "for the server to itself": 0} {
		placePassed = was
		p = line()
		writes := come(p, true, 3000)
		share(p, writes, 3000)
		waits, behind, mine := come(p, true, wants), come(p, true, 100), come(p, false, 1000)
		if on(waits) || on(behind) || !on(mine) {
			t.Fatalf("a step waits %s: one of this computer's own that fits should be on, a step that came later not", what)
		}
		placePassed = 0
		if again := come(p, false, 1000); on(again) {
			t.Fatalf("a step has waited long enough %s, and was passed again", what)
		}
		if p.leave(writes.s); on(waits) || on(behind) {
			t.Fatalf("a step that waited %s went beside one of this computer's own", what)
		}
		if p.leave(mine.s); !on(waits) {
			t.Fatalf("the step that waited %s is next", what)
		}
	}

	// One that's stopped as it waits is out of the line, and lets those behind it go.
	p = line()
	a = come(p, true, 1000)
	stopped, stop := context.WithCancel(ctx)
	gone := make(chan error, 1)
	s := &seat{lent: true, end: func() {}}
	go func() { gone <- p.join(stopped, s, nil, func(bool) {}) }()
	waitUntil(t, "it to be in line", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.line) == 1 })
	b = come(p, true, 1000)
	share(p, a, 1000)
	if on(b) {
		t.Fatal("it went before the one that has to be alone")
	}
	if stop(); <-gone == nil || !on(b) {
		t.Fatal("the one before it was stopped, and it waits")
	}

	// With a server of one place it's one at a time.
	server.most = 1
	p = line()
	a, b = come(p, true, 100), come(p, false, 100)
	if share(p, a, 100); on(b) {
		t.Fatal("two on a server with one place")
	}
	if p.leave(a.s); !on(b) {
		t.Fatal("the next one's turn")
	}
}

// Whatever comes, one that has the server to itself is alone on it, no more are on it than it has places, what's kept for them
// fits its window, and everybody gets their turn.
func TestPlacesHoldWhateverComes(t *testing.T) {
	const most, pool = 3, 60000
	p := &places{mu: &sync.Mutex{}}
	wrong := make(chan string, 100)
	look := func(what string) {
		p.mu.Lock()
		defer p.mu.Unlock()
		alone, work, kept := 0, 0, 0
		for _, s := range p.on {
			if kept += s.room; s.alone {
				alone++
			}
			if !s.rests {
				work++
			}
			if s.room < 0 {
				alone = 100
			}
		}
		if alone > 0 && len(p.on) > 1 || len(p.on) > most || work > 1 && kept > pool {
			select {
			case wrong <- fmt.Sprintf("%s: %d on the server, %d at work, %d of them alone, %d tokens kept of %d", what, len(p.on), work, alone, kept, pool):
			default:
			}
		}
	}
	var all sync.WaitGroup
	for i := range 40 {
		all.Add(1)
		go func() {
			defer all.Done()
			r := rand.New(rand.NewSource(int64(i)))
			for range 25 {
				ctx, cancel := context.WithCancel(context.Background())
				if r.Intn(8) == 0 {
					time.AfterFunc(time.Duration(r.Intn(3000))*time.Microsecond, cancel)
				}
				s := &seat{lent: r.Intn(3) > 0, end: func() {}}
				plan := func(wants int) func() company { return func() company { return company{most, pool, wants} } }
				say := func(bool) {}
				first := plan(1000 + r.Intn(30000))
				if r.Intn(6) == 0 {
					first = nil
				}
				if p.join(ctx, s, first, say) != nil {
					cancel()
					continue
				}
				for range 1 + r.Intn(4) {
					look("on")
					if r.Intn(8) == 0 {
						if _, err := p.solo(ctx, s, nil, say); err != nil {
							break
						}
						if !s.alone {
							wrong <- "by itself, and not alone"
						}
						look("by itself")
					}
					wants := 1000 + r.Intn(40000)
					stayed, err := p.keep(ctx, s, company{most, pool, wants}, plan(wants), say)
					for err == nil && !stayed {
						stayed, err = p.keep(ctx, s, company{most, pool, wants}, plan(wants), say)
					}
					if err != nil {
						break
					}
					look("kept")
					s.reads = max(wants-placeSpare-500, 0)
					over := s.asks()
					for n := range r.Intn(30) {
						if !s.more(n * 100) {
							break
						}
					}
					look("written")
					if over() < 0 {
						wrong <- "it shared the server for less than no time"
					}
					look("at rest")
					if r.Intn(10) == 0 {
						if s.setAside(ctx, r.Intn(20000), 1000) != nil {
							break
						}
						look("aside")
						s.asks()()
					}
					if r.Intn(4) == 0 {
						time.Sleep(time.Duration(r.Intn(300)) * time.Microsecond)
					}
				}
				p.leave(s)
				cancel()
			}
		}()
	}
	done := make(chan struct{})
	go func() { all.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		p.mu.Lock()
		t.Fatalf("somebody waits for ever: %d on, %d in line", len(p.on), len(p.line))
	}
	select {
	case w := <-wrong:
		t.Fatal(w)
	default:
	}
	if len(p.on)+len(p.line) != 0 || p.asked.Load() != 0 {
		t.Fatalf("at the end: %d on, %d in line, %d asked", len(p.on), len(p.line), p.asked.Load())
	}
}

// How long two were at the server at the same time.
func TestTheTimeSharedIsCounted(t *testing.T) {
	p := &places{mu: &sync.Mutex{}}
	a, b := &seat{at: p}, &seat{at: p}
	near := func(got, want time.Duration) bool {
		return got >= want-15*time.Millisecond && got < want+150*time.Millisecond
	}
	overA := a.asks()
	time.Sleep(60 * time.Millisecond)
	if a.beside() != 0 {
		t.Errorf("by itself it's one of %d", a.beside())
	}
	overB := b.asks()
	time.Sleep(60 * time.Millisecond)
	if a.beside() != 2 {
		t.Errorf("two at once, and it says %d", a.beside())
	}
	if got := overB(); !near(got, 60*time.Millisecond) {
		t.Errorf("the second shared all of its time, 60 ms: %v", got)
	}
	time.Sleep(60 * time.Millisecond)
	if got := overA(); !near(got, 60*time.Millisecond) {
		t.Errorf("the first shared 60 ms of its 180: %v", got)
	}
	overA = a.asks()
	time.Sleep(20 * time.Millisecond)
	if got := overA(); got != 0 {
		t.Errorf("alone again: %v", got)
	}
}

// What a server says it holds counts for more than a text's length does: what a reply reads is put right by it, and its answer
// keeps the room it had, as far as there is.
func TestWhatAServerHoldsCounts(t *testing.T) {
	p, ctx := &places{mu: &sync.Mutex{}}, context.Background()
	a, b := &seat{end: func() {}, reads: 1000}, &seat{end: func() {}, reads: 1000}
	p.join(ctx, a, nil, nil)
	p.keep(ctx, a, company{2, 10000, 3000}, nil, nil)
	defer a.asks()()
	if a.weigh(1200); a.reads != 1000 || a.room != 3000 {
		t.Errorf("about as much as was counted: it reads %d, %d kept", a.reads, a.room)
	}
	if a.weigh(2500); !a.more(0) || a.reads != 2500 || a.room != 4500 {
		t.Errorf("by itself: it reads %d, %d kept", a.reads, a.room)
	}
	p.join(ctx, b, func() company { return company{2, 10000, 3000} }, nil)
	defer b.asks()()
	if b.weigh(2500 + 4500); !b.more(0) || b.reads != 4500 || b.room != 5500 { // all there is
		t.Errorf("beside it: it reads %d, %d kept", b.reads, b.room)
	}
	if b.weigh(2500 + 4500 + 600); b.more(0) || b.room != 5500 {
		t.Errorf("more than there is: it goes on, with %d kept", b.room)
	}
}

// What's kept for a reply that is at its tools is there for one that needs it in the middle of an answer, not for whoever comes, and
// not for a step of another computer's when it's a reply of this one's own. It takes it again before it goes on, or waits.
func TestARestingRepliesRoomIsThereForOthers(t *testing.T) {
	ctx, say := context.Background(), func(bool) {}
	kept := func(wants int) func() company { return func() company { return company{3, 10000, wants} } }
	for _, c := range []struct{ rests, writes, may bool }{{false, false, true}, {false, true, false}, {true, true, true}, {true, false, true}} { // whether they're for another computer
		p := &places{mu: &sync.Mutex{}}
		s, o := &seat{lent: c.rests, end: func() {}, reads: 1000}, &seat{lent: c.writes, end: func() {}, reads: 1000}
		first, second := s, o
		if c.writes && !c.rests { // a step only goes on first: none goes beside a reply of this computer's own
			first, second = o, s
		}
		p.join(ctx, first, nil, say)
		p.keep(ctx, first, company{3, 10000, 5000}, nil, say)
		p.join(ctx, second, kept(5000), say)
		over, done := s.asks(), o.asks()
		if o.more(4000) {
			t.Errorf("%+v: it took what's kept for one that's being written", c)
		}
		if over(); !s.rests {
			t.Errorf("%+v: its request is over, and it doesn't rest", c)
		}
		if got := o.more(4000); got != c.may || got && (o.room != 5000+placeStep || s.room != 5000-placeStep) {
			t.Errorf("%+v: it goes on %v, with %d kept, %d for the other", c, got, o.room, s.room)
		}
		if c.may {
			if !o.more(9800) || s.room != 0 { // to the window's end and past it, as one by itself
				t.Errorf("%+v: with nobody else at work it stops, %d kept for the other", c, s.room)
			}
			back := make(chan bool, 1)
			go func() { stayed, _ := p.keep(ctx, s, company{3, 10000, 5000}, kept(5000), say); back <- stayed }()
			waitUntil(t, "it to stand in line for its room", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return slices.Contains(p.line, s) })
			done()
			p.leave(o)
			if <-back || s.rests {
				t.Errorf("%+v: it was on the server all the while", c)
			}
		}
	}
	// From the moment it has its room again nobody takes it, before it asks for more and as it does.
	for what, again := range map[string]func(p *places, s *seat){
		"its next round":              func(p *places, s *seat) { p.keep(ctx, s, company{3, 10000, 5000}, nil, say) },
		"something aside":             func(p *places, s *seat) { s.aside(1000, 1000) },
		"once more with a new server": func(p *places, s *seat) { p.share(s, 5000) },
		"what it does by itself":      func(p *places, s *seat) { s.asks() },
	} {
		p := &places{mu: &sync.Mutex{}}
		s, o := &seat{end: func() {}, reads: 1000}, &seat{end: func() {}, reads: 1000}
		p.join(ctx, s, nil, say)
		p.keep(ctx, s, company{3, 10000, 5000}, nil, say)
		p.join(ctx, o, kept(5000), say)
		s.asks()()
		if again(p, s); o.more(4000) || s.room != 5000 {
			t.Errorf("%s: it has %d left", what, s.room)
		}
	}
	// One who comes waits, as long as it may take.
	p := &places{mu: &sync.Mutex{}}
	s, o := &seat{end: func() {}}, &seat{end: func() {}}
	p.join(ctx, s, nil, say)
	p.keep(ctx, s, company{3, 10000, 5000}, nil, say)
	s.asks()()
	came := make(chan error, 1)
	go func() { came <- p.join(ctx, o, kept(6000), say) }()
	waitUntil(t, "it to be in line", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.line) == 1 && p.line[0].short })
	if stayed, _ := p.keep(ctx, s, company{3, 10000, 5000}, nil, say); !stayed || s.room != 5000 {
		t.Errorf("its room is gone: stayed %v, %d kept", stayed, s.room)
	}
	p.leave(s)
	if <-came != nil {
		t.Error("the one who came")
	}
}

// ---------- with a server ----------

// TestFakePlacesServer is not a test: it's a stand-in for llama.cpp's server with several places, run as an engine's command:
// "… -- fake-places <port> <log> -c <window> -np <places> [old|silent|drafts|fails <file>]" (it doesn't come up while that's there,
// which is once). What it says of itself is as llama-server says it (GET
// /props and /slots of Dec 2026). Its places share its window when LLAMA_ARG_KV_UNIFIED says so, else each has a part ("old":
// it doesn't know the variable; "silent": it says nothing of its window and places). When what they hold together is more than
// its window every reply on it ends, as with the real one ("drafts": in the words of one that drafts tokens). It writes down when each request begins and ends, and how many it
// was at then. What a request has it do is in its newest message: "write 40 every 5" (pieces, milliseconds; "slowly 100": the
// first hundred take their time; "think": it's all thinking), "until <file>"
// (it writes until that's there), "die <file>" (then it ends by itself), "noroom <file>" (then its chip has no room to compute,
// for nobody on it, until it's started again), "full <file>" (then its window has no room, once, for nobody on it).
func TestFakePlacesServer(t *testing.T) {
	args := flag.Args()
	if len(args) < 7 || args[0] != "fake-places" {
		t.Skip("only runs as an engine for the other tests")
	}
	port, logPath, how := args[1], args[2], strings.Join(args[7:], " ")
	if file, ok := strings.CutPrefix(how, "fails "); ok && os.Remove(file) == nil {
		os.Exit(1)
	}
	window, _ := strconv.Atoi(args[4])
	n, _ := strconv.Atoi(args[6])
	shares := os.Getenv("LLAMA_ARG_KV_UNIFIED") == "1" && how != "old"
	full := "Context size has been exceeded."
	if how == "drafts" {
		full = "post_decode() failed: speculative batch index 9 is not inside the current sub-batch [0, 8)"
	}
	each := window
	if !shares {
		each = (window/n + 255) / 256 * 256
	}
	var mu sync.Mutex
	note := func(what map[string]any) {
		b, _ := json.Marshal(what)
		if f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			f.Write(append(b, '\n'))
			f.Close()
		}
	}
	type place struct {
		busy         bool
		holds, wrote int
		fails        chan string
	}
	places := make([]*place, n)
	for i := range places {
		places[i] = &place{fails: make(chan string, 1)}
	}
	free := make(chan *place, n)
	for _, p := range places {
		free <- p
	}
	at, stuck := 0, false
	all := func(says string) { // with mu held: what goes wrong goes wrong for everybody
		for _, p := range places {
			if p.busy {
				select {
				case p.fails <- says:
				default:
				}
			}
		}
	}
	note(map[string]any{"ev": "start", "window": window, "env": os.Getenv("LLAMA_ARG_KV_UNIFIED")})
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	go func() { // in its own time, like a real one: by then it has noted the requests that nobody listens to any more
		<-stop
		time.Sleep(150 * time.Millisecond)
		os.Exit(0)
	}()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"status":"ok"}`)) })
	mux.HandleFunc("GET /props", func(w http.ResponseWriter, r *http.Request) {
		says := map[string]any{"default_generation_settings": map[string]any{"params": map[string]any{"seed": 4294967295, "temperature": 0.8, "n_predict": -1, "stream": true}, "n_ctx": each},
			"total_slots": n, "model_alias": "tiny.gguf", "model_path": "/models/tiny.gguf", "modalities": map[string]any{"vision": false, "video": false, "audio": false},
			"endpoint_slots": true, "endpoint_props": false, "endpoint_metrics": false, "chat_template": strings.Repeat("{{ x }}", 1000), "build_info": "b13642-0a1b2c3d", "is_sleeping": false}
		if how == "silent" {
			delete(says, "total_slots")
			delete(says, "default_generation_settings")
		}
		json.NewEncoder(w).Encode(says)
	})
	mux.HandleFunc("GET /slots", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var out []map[string]any
		for i, p := range places {
			out = append(out, map[string]any{"id": i, "n_ctx": each, "speculative": false, "is_processing": p.busy, "id_task": i, "n_prompt_tokens": p.holds, "n_prompt_tokens_processed": p.holds,
				"n_prompt_tokens_cache": 0, "params": map[string]any{"stream": true}, "next_token": []any{map[string]any{"has_next_token": p.busy, "n_remain": -1, "n_decoded": p.wrote}}})
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			Most int `json:"max_tokens"`
		}
		body, _ := bufio.NewReader(r.Body).ReadBytes(0)
		_ = json.Unmarshal(body, &req)
		words, prompt := "", 0
		for _, m := range req.Messages {
			if strings.Contains(m.Content, "FIGURES") { // a token each
				prompt += len(m.Content)
			} else {
				prompt += len(m.Content) / 4
			}
			if m.Role == "user" {
				words = asTyped(m.Content)
				switch {
				case strings.Contains(m.Content, "Sum up what you had worked out"):
					words = "write 200"
				case strings.Contains(m.Content, "Your summary is below"):
					words = "write 40"
				}
			}
		}
		if prompt >= each {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"error":{"code":400,"message":"request (%d tokens) exceeds the available context size (%d tokens), try increasing it","type":"exceed_context_size_error","n_prompt_tokens":%d,"n_ctx":%d}}`, prompt, each, prompt, each)
			return
		}
		var p *place
		select {
		case p = <-free:
		case <-r.Context().Done():
			return
		}
		mu.Lock()
		for len(p.fails) > 0 {
			<-p.fails
		}
		p.busy, p.holds, p.wrote = true, 0, 0
		at++
		began := at
		note(map[string]any{"ev": "begin", "at": at, "words": words, "body": string(body)})
		held := func() (all int) {
			for _, o := range places {
				if o.busy {
					all += o.holds
				}
			}
			return all
		}
		// A real one reads for seconds: what somebody who has just gone held is free before there's no more room.
		for end := time.Now().Add(2 * time.Second); shares && held()+prompt > window && time.Now().Before(end); mu.Lock() {
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
		}
		if p.holds = prompt; shares && held() > window {
			all(full)
		}
		if stuck {
			all("Compute error.")
		}
		mu.Unlock()
		most := began
		done := func(why string) {
			mu.Lock()
			defer mu.Unlock()
			if p.busy {
				p.busy, p.holds = false, 0
				at--
				note(map[string]any{"ev": "end", "at": at, "words": words, "why": why, "most": most, "wrote": p.wrote})
			}
		}
		defer func() { done("gone"); free <- p }()
		fl := w.(http.Flusher)
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(v any) { b, _ := json.Marshal(v); fmt.Fprintf(w, "data: %s\n\n", b); fl.Flush() }
		send(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": nil}, "finish_reason": nil}}})
		f := strings.Fields(words)
		pieces, every, slowly, file, says := 3, 1, 0, "", "content"
		for i := range f {
			num := func(k int) int {
				if k < len(f) {
					v, _ := strconv.Atoi(f[k])
					return v
				}
				return 0
			}
			switch f[i] {
			case "write":
				pieces = num(i + 1)
			case "every":
				every = num(i + 1)
			case "slowly":
				slowly = num(i + 1)
			case "think":
				says = "reasoning_content"
			case "until", "die", "noroom", "full":
				if i+1 < len(f) {
					pieces, every, file = 1<<30, 5, f[i+1]
				}
			}
		}
		finish := "stop"
		for i := 0; i < pieces; i++ {
			if file != "" && fileExists(file) {
				switch {
				case strings.Contains(words, "die "):
					os.Exit(3)
				case strings.Contains(words, "noroom "):
					mu.Lock()
					stuck = true
					all("Compute error.")
					mu.Unlock()
				case strings.Contains(words, "full "):
					os.Remove(file)
					mu.Lock()
					all(full)
					mu.Unlock()
				default:
					pieces = i
					continue
				}
				file = ""
			}
			select {
			case <-r.Context().Done():
				return
			case says := <-p.fails:
				done(says)
				send(map[string]any{"error": map[string]any{"code": 500, "message": says, "type": "server_error"}})
				return
			case <-time.After(time.Duration(every) * time.Millisecond):
			}
			if i < slowly {
				time.Sleep(5 * time.Millisecond)
			}
			mu.Lock()
			p.wrote++
			p.holds++
			most = max(most, at)
			tooMuch := shares && held() > window
			if tooMuch {
				all(full)
			}
			over := !shares && p.holds >= each || p.wrote >= req.Most
			mu.Unlock()
			if tooMuch {
				continue
			}
			send(map[string]any{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{says: fmt.Sprintf("w%d ", i)}}}})
			if over {
				finish = "length"
				break
			}
		}
		mu.Lock()
		wrote, now := p.wrote, most
		mu.Unlock()
		done(finish)
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": finish}}})
		send(map[string]any{"choices": []any{}, "usage": map[string]int{"prompt_tokens": prompt, "completion_tokens": wrote},
			"timings": map[string]float64{"prompt_n": 1000, "prompt_per_second": 500 / float64(now), "predicted_n": 50, "predicted_per_second": 60 / float64(now)}})
		fmt.Fprint(w, "data: [DONE]\n\n")
		fl.Flush()
	})
	_ = (&http.Server{Addr: "127.0.0.1:" + port, Handler: mux}).ListenAndServe()
}

// placesEvent is a line of what the stand-in wrote down.
type placesEvent struct {
	Ev     string `json:"ev"` // start, begin, end
	At     int    `json:"at"` // the replies it was at then, this one among them as it begins
	Most   int    `json:"most"`
	Wrote  int    `json:"wrote"`
	Window int    `json:"window"`
	Env    string `json:"env"`
	Words  string `json:"words"`
	Why    string `json:"why"`
	Body   string `json:"body"`
}

func placesLog(t *testing.T, path string) (out []placesEvent) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var e placesEvent
		if json.Unmarshal([]byte(l), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// mostAtOnce is how many replies the stand-in ever wrote at once.
func mostAtOnce(log []placesEvent) (n int) {
	for _, e := range log {
		n = max(n, e.At)
	}
	return n
}

func countEvents(log []placesEvent, ev string) (n int) {
	for _, e := range log {
		if e.Ev == ev {
			n++
		}
	}
	return n
}

// placesApp is an app with an engine, "many", whose server is the stand-in with so many places and a window of 60,000 tokens, and
// which does so many steps at once.
func placesApp(t *testing.T, places, steps int, edit func(*EngineSpec)) (*App, string) {
	t.Helper()
	a, log := engineApp(t, func(s *EngineSpec) {
		log := s.Command[len(s.Command)-1]
		s.ID, s.Name, s.Context, s.MaxTokens, s.Lend = "many", "Many", 60000, 0, true
		s.Command = []string{os.Args[0], "-test.run=^TestFakePlacesServer$", "--", "fake-places", "{port}", log, "-c", "{context}", "-np", strconv.Itoa(places)}
		if edit != nil {
			edit(s)
		}
	})
	a.updateConfig(func(c *Config) { c.MaxSlots = steps })
	return a, log
}

// going is a reply under way in a test.
type going struct {
	stop context.CancelFunc
	done chan struct{}

	mu     sync.Mutex
	final  genEvent
	said   []string
	notes  []string
	text   string // as it stands, words that were taken back left out
	beside int
}

// begins has the engine write a reply; run nil: a step for another computer, held to 1,000 tokens.
func begins(a *App, id, words string, run *engineRun) *going {
	if run == nil {
		run = &engineRun{Lent: true, MaxTokens: 1000}
	}
	none := ""
	r := *run
	r.Note, r.NoTools, r.Thinking = &none, true, firstOf(r.Thinking, "off")
	ctx, cancel := context.WithCancel(context.Background())
	g := &going{stop: cancel, done: make(chan struct{})}
	go func() {
		final := a.engines.RunWith(ctx, id, []ChatMessage{{Role: "user", Content: words}}, r, func(ev genEvent) {
			g.mu.Lock()
			defer g.mu.Unlock()
			switch ev.Type {
			case "status":
				g.said = append(g.said, ev.Reason)
			case "note":
				g.notes = append(g.notes, ev.Reason)
			case "delta":
				g.text += ev.Content
				g.beside = max(g.beside, ev.Beside)
			case "replay":
				g.text = ev.Content
			}
		})
		g.mu.Lock()
		g.final = final
		g.mu.Unlock()
		close(g.done)
	}()
	return g
}

func (g *going) ends(t *testing.T) genEvent {
	t.Helper()
	select {
	case <-g.done:
	case <-time.After(60 * time.Second):
		t.Fatalf("a reply never ended; it said %q", g.says())
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.final
}

func (g *going) says() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return strings.Join(g.said, " | ")
}

// wrote is how many pieces of its text there are; -1 when they aren't the ones it was asked for, in their order.
func (g *going) wrote() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	pieces := strings.Fields(g.text)
	for i, p := range pieces {
		if p != fmt.Sprint("w", i) {
			return -1
		}
	}
	return len(pieces)
}

// writes waits until the reply has its first word.
func (g *going) writes(t *testing.T) {
	t.Helper()
	waitUntil(t, "a reply to write", func() bool { return g.wrote() > 0 })
}

// writesOn waits until it has written some more.
func (g *going) writesOn(t *testing.T) {
	t.Helper()
	had := g.wrote()
	waitUntil(t, "a reply to write on", func() bool { return g.wrote() > had+10 })
}

const waitsForMany = "Waiting for Many to finish another reply…"

// As many replies go side by side as the server has places for, and no more than this computer does steps at once. The others
// wait, and say so. A server with one place, or one that doesn't say, writes one at a time, whatever the setting says.
func TestRepliesGoSideBySideWhereAServerHasPlaces(t *testing.T) {
	for name, c := range map[string]struct {
		places, steps, want int
		how                 string
	}{
		"three places, three steps":   {3, 3, 3, ""},
		"three places, two steps":     {3, 2, 2, ""},
		"two places, four steps":      {2, 4, 2, ""},
		"three places, one step":      {3, 1, 1, ""},
		"one place":                   {1, 4, 1, ""},
		"a server that says nothing":  {4, 4, 1, "silent"},
		"a server that splits it all": {3, 3, 3, "old"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, log := placesApp(t, c.places, c.steps, func(s *EngineSpec) {
				if c.how != "" {
					s.Command = append(s.Command, c.how)
				}
			})
			go func() { a.engines.Start(context.Background(), "many", nil) }()
			waitEngine(t, a, "many", "ready")
			end := filepath.Join(t.TempDir(), "end")
			var all []*going
			for range c.want + 2 {
				all = append(all, begins(a, "many", "until "+end, nil))
			}
			waitUntil(t, "as many to write as may", func() bool { return countEvents(placesLog(t, log), "begin") == c.want })
			waitUntil(t, "the others to say that they wait", func() bool {
				n := 0
				for _, g := range all {
					if strings.Contains(g.says(), waitsForMany) {
						n++
					}
				}
				return n >= 2
			})
			time.Sleep(100 * time.Millisecond) // and no more come
			if n := countEvents(placesLog(t, log), "begin"); n != c.want {
				t.Errorf("%d began, want %d", n, c.want)
			}
			writes := c.want
			if writes < 2 {
				writes = 0 // it's the usual
			}
			if v := engineView(t, a, "many"); !v.Busy || v.Status != "ready" || v.Writes != writes {
				t.Errorf("while they write: %+v", v)
			}
			os.WriteFile(end, nil, 0o644)
			for i, g := range all {
				if f := g.ends(t); f.Type != "done" || g.wrote() < 0 {
					t.Errorf("reply %d: %+v", i, f)
				}
			}
			l := placesLog(t, log)
			if got := mostAtOnce(l); got != c.want || countEvents(l, "begin") != c.want+2 || countEvents(l, "start") != 1 {
				t.Errorf("%d at once at most, %d in all, %d starts; want %d, %d and 1", got, countEvents(l, "begin"), countEvents(l, "start"), c.want, c.want+2)
			}
			// The page says how many places it has and whether those share its window, also once it has stopped.
			has := c.places
			if c.how == "silent" {
				has = 1
			}
			says := func(when string) {
				if v := engineView(t, a, "many"); v.Busy || v.Writes != 0 || v.Places != has || v.Shares != (c.how == "" && has > 1) {
					t.Errorf("%s: busy %v, writes %d, %d places, shared %v", when, v.Busy, v.Writes, v.Places, v.Shares)
				}
			}
			says("done")
			a.engines.Stop("many")
			says("stopped")
		})
	}
}

// Two meet only when both fit in the window. Else the second waits until the first is done, and says why.
func TestTwoMeetOnlyWhenBothFit(t *testing.T) {
	long := strings.Repeat("All work and no play makes a long chat. ", 2000) // 26,000 tokens or so, as Chimera counts them
	a, log := placesApp(t, 3, 3, nil)
	end := filepath.Join(t.TempDir(), "end")
	first := begins(a, "many", long+"until "+end, nil)
	first.writes(t)
	short := begins(a, "many", "write 5", nil) // a short one does
	if f := short.ends(t); f.Type != "done" || short.beside != 2 {
		t.Fatalf("a short one beside it: %+v, one of %d", f, short.beside)
	}
	second := begins(a, "many", long+"write 10", &engineRun{Lent: true, MaxTokens: 20000})
	waitUntil(t, "it to say that there's no room", func() bool {
		return strings.Contains(second.says(), "Waiting for Many to finish another reply: there isn't room for this one beside it yet…")
	})
	time.Sleep(100 * time.Millisecond)
	if n := countEvents(placesLog(t, log), "begin"); n != 2 {
		t.Fatalf("%d began beside each other", n)
	}
	os.WriteFile(end, nil, 0o644)
	if f, g := first.ends(t), second.ends(t); f.Type != "done" || g.Type != "done" || second.wrote() != 10 {
		t.Fatalf("the two: %+v, %+v", f, g)
	}
	if l := placesLog(t, log); mostAtOnce(l) != 2 {
		t.Fatalf("%d at once", mostAtOnce(l))
	}
}

// Stopping one leaves the others writing, on the server or in line.
func TestStoppingOneReplyLeavesTheOthers(t *testing.T) {
	a, log := placesApp(t, 2, 2, nil)
	end := filepath.Join(t.TempDir(), "end")
	one, two := begins(a, "many", "one until "+end, nil), begins(a, "many", "two until "+end, nil)
	one.writes(t)
	two.writes(t)
	three := begins(a, "many", "three until "+end, nil)
	four := begins(a, "many", "four until "+end, nil)
	waitUntil(t, "both to wait", func() bool { return three.says() == waitsForMany && four.says() == waitsForMany })
	three.stop()
	if f := three.ends(t); f.Type != "cancelled" || three.wrote() != 0 {
		t.Fatalf("one stopped as it waited: %+v", f)
	}
	one.stop()
	if f := one.ends(t); f.Type != "cancelled" {
		t.Fatalf("one stopped as it wrote: %+v", f)
	}
	four.writes(t) // it has its place
	two.writesOn(t)
	os.WriteFile(end, nil, 0o644)
	if f, g := two.ends(t), four.ends(t); f.Type != "done" || g.Type != "done" {
		t.Fatalf("the others: %+v, %+v", f, g)
	}
	l := placesLog(t, log)
	if countEvents(l, "start") != 1 || countEvents(l, "begin") != 3 {
		t.Fatalf("%d starts, %d began", countEvents(l, "start"), countEvents(l, "begin"))
	}
}

// When a server dies under several, each that was on it ends saying so, with what it had written, as one by itself does. Those
// that waited go on: one of them starts it again, once, and they write side by side.
func TestAServerThatDiesUnderSeveral(t *testing.T) {
	a, log := placesApp(t, 2, 2, nil)
	dir := t.TempDir()
	now, end := filepath.Join(dir, "now"), filepath.Join(dir, "end")
	one := begins(a, "many", "one until "+end, nil)
	one.writes(t)
	two := begins(a, "many", "two die "+now, nil)
	two.writes(t)
	three, four := begins(a, "many", "three until "+end, nil), begins(a, "many", "four until "+end, nil)
	waitUntil(t, "two to wait", func() bool { return three.says() == waitsForMany && four.says() == waitsForMany })
	os.WriteFile(now, nil, 0o644)
	for _, g := range []*going{one, two} {
		if f := g.ends(t); f.Type != "error" || !strings.HasPrefix(f.Error, "Many stopped in the middle of its reply (Many stopped by itself") || !strings.HasSuffix(f.Error, "What it wrote is kept above.") || g.wrote() < 1 {
			t.Errorf("on the server as it died: %s %q, it had written %d pieces", f.Type, f.Error, g.wrote())
		}
	}
	three.writes(t)
	four.writes(t)
	os.WriteFile(end, nil, 0o644)
	if f, g := three.ends(t), four.ends(t); f.Type != "done" || g.Type != "done" {
		t.Fatalf("those that waited: %+v (%s), %+v (%s)", f, three.says(), g, four.says())
	}
	l := placesLog(t, log)
	if countEvents(l, "start") != 2 || countEvents(l, "begin") != 4 || mostAtOnce(l) != 2 {
		t.Fatalf("%d starts, %d began, %d at once", countEvents(l, "start"), countEvents(l, "begin"), mostAtOnce(l))
	}
}

// Its chip has no room to compute: all it was writing hear that. It's started again once, and those that hadn't begun to write
// are asked once more beside each other; one that had begun ends as one by itself does.
func TestAServerWithNoRoomToComputeUnderSeveral(t *testing.T) {
	was := freeBesideWait
	freeBesideWait = 10 * time.Millisecond
	defer func() { freeBesideWait = was }()
	a, log := placesApp(t, 3, 3, nil)
	dir := t.TempDir()
	now, end := filepath.Join(dir, "now"), filepath.Join(dir, "end")
	one := begins(a, "many", "one noroom "+now, nil)
	one.writes(t)
	// These two read for a while before their first word.
	two, three := begins(a, "many", "two write 40 every 2000", nil), begins(a, "many", "three until "+end+" every 2000", nil)
	waitUntil(t, "all three to be on it", func() bool { return countEvents(placesLog(t, log), "begin") == 3 })
	os.WriteFile(now, nil, 0o644)
	if f := one.ends(t); f.Type != "error" || !strings.Contains(f.Error, "had no room to compute") || one.wrote() < 1 {
		t.Errorf("the one that had begun: %s %q", f.Type, f.Error)
	}
	two.writes(t)
	three.writes(t)
	two.stop()
	os.WriteFile(end, nil, 0o644)
	if f := three.ends(t); f.Type != "done" {
		t.Errorf("one that hadn't: %+v; it said %s", f, three.says())
	}
	two.ends(t)
	l := placesLog(t, log)
	again := 0
	for i, e := range l {
		if e.Ev == "start" && i > 0 {
			again = mostAtOnce(l[i:])
		}
	}
	if countEvents(l, "start") != 2 || countEvents(l, "begin") != 5 || again != 2 {
		t.Errorf("%d starts, %d began, %d at once after the second start; %q, %q", countEvents(l, "start"), countEvents(l, "begin"), again, two.says(), three.says())
	}
	if n := strings.Count(two.says()+three.says(), "Restarting Many, whose graphics chip had no room to compute…"); n != 1 {
		t.Errorf("it was started again %d times: %q, %q", n, two.says(), three.says())
	}
}

// A chat that needs a longer window has the server started again, but not under somebody else's reply: it waits until that's
// done, nobody who came later goes before it, and those who wait go on waiting. Then they write on the bigger one.
func TestNoServerIsStartedAgainUnderAnothersReply(t *testing.T) {
	long := strings.Repeat("All work and no play makes a long chat. ", 3000) // 40,000 tokens or so
	a, log := placesApp(t, 3, 3, func(s *EngineSpec) { s.Context, s.MaxContext = 32768, 65536 })
	end := filepath.Join(t.TempDir(), "end")
	one, two := begins(a, "many", "one until "+end, nil), begins(a, "many", "two until "+end, nil)
	one.writes(t)
	two.writes(t)
	grows := begins(a, "many", long+"write 5", nil)
	waitUntil(t, "it to wait", func() bool { return grows.says() == waitsForMany })
	later := begins(a, "many", "later write 5", nil)
	waitUntil(t, "one that came later to wait too", func() bool { return later.says() == waitsForMany })
	one.writesOn(t)
	if l := placesLog(t, log); countEvents(l, "start") != 1 || countEvents(l, "begin") != 2 {
		t.Fatalf("under their replies: %d starts, %d began", countEvents(l, "start"), countEvents(l, "begin"))
	}
	os.WriteFile(end, nil, 0o644)
	for i, g := range []*going{one, two, grows, later} {
		if f := g.ends(t); f.Type != "done" {
			t.Errorf("reply %d: %+v; it said %s", i, f, g.says())
		}
	}
	at, windows := 0, []int{}
	for _, e := range placesLog(t, log) {
		switch e.Ev {
		case "begin":
			at++
		case "end":
			at--
		case "start":
			if windows = append(windows, e.Window); at != 0 {
				t.Errorf("it was started again under %d replies", at)
			}
		}
	}
	if !slices.Equal(windows, []int{32768, 65536}) {
		t.Errorf("its windows: %d", windows)
	}
	if v := engineView(t, a, "many"); v.RunningContext != 65536 || !v.Grown {
		t.Errorf("after it: %+v", v)
	}
}

// A window that's full with several on it: the one that needs more stops in time, and is written anew once it has the server to
// itself; the others write on. That's so for a reply of this computer's own and for a step for another. Only one whose words
// can't be taken back, since its host is an older Chimera, ends there as at any window's end. Nothing ever makes the server end
// them all.
func TestAWindowTheyShareThatIsFull(t *testing.T) {
	for name, run := range map[string]engineRun{"a reply here": {}, "a step for another computer": {Lent: true}, "one for an older host": {Lent: true, Stays: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, log := placesApp(t, 2, 2, func(s *EngineSpec) { s.Context = 51200 })
			end := filepath.Join(t.TempDir(), "end")
			// 32,000 tokens of it are the first's, its answer's among them. That leaves room for a second and what most answers take.
			first := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2000)+"until "+end, &engineRun{Lent: true, MaxTokens: 5000})
			first.writes(t)
			// But the second writes 20,000.
			run.MaxTokens = 30000
			second := begins(a, "many", "write 20000 every 0", &run)
			if run.Stays {
				f := second.ends(t)
				if f.Type != "done" || f.DoneReason != "length" || second.wrote() < 14000 || second.wrote() >= 20000 || f.Tokens < second.wrote() || f.Tokens > second.wrote()*5/4 {
					t.Fatalf("it ended as %+v with %d pieces", f, second.wrote())
				}
			} else {
				waitUntil(t, "it to stop and wait", func() bool {
					return strings.Contains(second.says(), "Waiting for the other replies on Many, which have the rest of its window: this step is written anew after them…")
				})
				if second.wrote() != 0 {
					t.Error("what it had written is still there")
				}
			}
			first.writesOn(t)
			os.WriteFile(end, nil, 0o644)
			if f := first.ends(t); f.Type != "done" || f.DoneReason != "" {
				t.Fatalf("the first: %+v", f)
			}
			if !run.Stays {
				if f := second.ends(t); f.Type != "done" || f.DoneReason != "" || second.wrote() != 20000 {
					t.Fatalf("written anew: %+v with %d pieces", f, second.wrote())
				}
				if want := "Other replies had the rest of the window it shares with them on Many, so Chimera had 1 step of it written anew, by itself."; !slices.Contains(second.notes, want) {
					t.Errorf("its notes: %q", second.notes)
				}
			}
			for _, e := range placesLog(t, log) {
				if strings.Contains(e.Why, "exceeded") {
					t.Errorf("the server's window was full, and it ended %.30q", e.Words)
				}
			}
		})
	}
}

// The same when the server is at nobody else as it stops: the other has only been let on, and is still to ask.
func TestAWindowThatIsFullWithOneStillToAsk(t *testing.T) {
	a, _ := placesApp(t, 2, 2, func(s *EngineSpec) { s.Context = 51200 })
	begins(a, "many", "write 1", nil).ends(t) // it's up
	a.engines.mu.Lock()
	p := a.engines.placesLocked("many")
	a.engines.mu.Unlock()
	other := &seat{end: func() {}, id: "many"}
	if err := p.join(context.Background(), other, nil, func(bool) {}); err != nil {
		t.Fatal(err)
	}
	p.keep(context.Background(), other, company{2, 51200, 32000}, nil, nil)
	long := begins(a, "many", "write 20000 every 0", &engineRun{MaxTokens: 30000})
	waitUntil(t, "it to stop and wait, or to end", func() bool {
		select {
		case <-long.done:
			return true
		default:
			return strings.Contains(long.says(), "this step is written anew after them…")
		}
	})
	p.leave(other)
	if f := long.ends(t); f.Type != "done" || f.DoneReason != "" || long.wrote() != 20000 || len(long.notes) != 1 {
		t.Errorf("%+v with %d pieces, its notes %q", f, long.wrote(), long.notes)
	}
}

// A step for another computer has as much of the window kept for its answer as its asker counted on. Another that finds too little
// left waits, rather than begin and be written anew.
func TestAStepHasTheRoomItsAskerCountedOn(t *testing.T) {
	for asked, both := range map[int]bool{0: true, 18000: true, 30000: false} {
		a, log := placesApp(t, 2, 2, nil) // 60,000
		end := filepath.Join(t.TempDir(), "end")
		first := begins(a, "many", "first until "+end, &engineRun{Lent: true, Answer: asked})
		first.writes(t)
		second := begins(a, "many", "second until "+end, &engineRun{Lent: true, Answer: asked})
		if both {
			second.writes(t)
		} else {
			waitUntil(t, "the second to wait", func() bool { return strings.Contains(second.says(), "there isn't room for this one beside it yet…") })
		}
		os.WriteFile(end, nil, 0o644)
		if f, g := first.ends(t), second.ends(t); f.Type != "done" || g.Type != "done" {
			t.Errorf("room for %d tokens: %+v, %+v", asked, f, g)
		}
		if n := mostAtOnce(placesLog(t, log)); (n == 2) != both {
			t.Errorf("room for %d tokens: %d at once", asked, n)
		}
	}
	// Not more than it may write at all.
	a, log := placesApp(t, 2, 2, nil)
	end := filepath.Join(t.TempDir(), "end")
	first, second := begins(a, "many", "first until "+end, &engineRun{Lent: true, Answer: 50000, MaxTokens: 2000}), begins(a, "many", "second until "+end, &engineRun{Lent: true, Answer: 50000, MaxTokens: 2000})
	first.writes(t)
	second.writes(t)
	os.WriteFile(end, nil, 0o644)
	first.ends(t)
	second.ends(t)
	if n := mostAtOnce(placesLog(t, log)); n != 2 {
		t.Errorf("held to 2,000 tokens, with room for 50,000 asked for: %d at once", n)
	}
}

// A server that finds its window full ends all it's writing, with these words. Then each is written anew by itself, one after the
// other. One whose words can't be taken back ends as one by itself does: with what the server said, once.
func TestAServerThatEndsThemAllForWantOfRoom(t *testing.T) {
	const llama, drafts = "Context size has been exceeded.", "post_decode() failed: speculative batch index 9 is not inside the current sub-batch [0, 8)"
	for name, c := range map[string]struct {
		how, says string
		stays     bool
	}{"two on it": {"", llama, false}, "two on one that drafts": {"drafts", drafts, false}, "one of them for an older host": {"", llama, true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, log := placesApp(t, 2, 2, func(s *EngineSpec) {
				if c.how != "" {
					s.Command = append(s.Command, c.how)
				}
			})
			now := filepath.Join(t.TempDir(), "now")
			step := begins(a, "many", "step full "+now+" write 200", &engineRun{Lent: true, MaxTokens: 1000, Stays: c.stays})
			step.writes(t)
			mine := begins(a, "many", "mine write 200 every 5", &engineRun{MaxTokens: 1000})
			mine.writes(t)
			os.WriteFile(now, nil, 0o644)
			if f := step.ends(t); c.stays {
				if f.Type != "error" || f.Error != "Many: "+c.says || step.wrote() < 1 || len(step.notes) != 0 {
					t.Errorf("the step: %+v with %d pieces, its notes %q", f, step.wrote(), step.notes)
				}
			} else if f.Type != "done" || step.wrote() != 200 || len(step.notes) != 1 {
				t.Errorf("the step: %+v with %d pieces, its notes %q", f, step.wrote(), step.notes)
			}
			if f := mine.ends(t); f.Type != "done" || mine.wrote() != 200 || len(mine.notes) != 1 {
				t.Errorf("this computer's own: %+v with %d pieces, its notes %q", f, mine.wrote(), mine.notes)
			}
			l, at, again := placesLog(t, log), 0, 0
			for _, e := range l {
				if e.Ev == "begin" {
					if at++; at > 2 && e.At > 1 {
						t.Errorf("%.20q was written anew beside another", e.Words)
					} else if at > 2 {
						again++
					}
				}
			}
			if want := map[bool]int{false: 2, true: 1}[c.stays]; again != want || countEvents(l, "start") != 1 {
				t.Errorf("%d written anew, want %d; %d starts", again, want, countEvents(l, "start"))
			}
		})
	}
	// With one on it that's as it always was, whoever's it is.
	for name, run := range map[string]engineRun{"one of this computer's own on it": {}, "one for another computer on it": {Lent: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, places := range []int{1, 2} {
				a, log := placesApp(t, places, 2, nil)
				now := filepath.Join(t.TempDir(), "now")
				run.MaxTokens = 1000
				one := begins(a, "many", "one full "+now, &run)
				one.writes(t)
				os.WriteFile(now, nil, 0o644)
				if f := one.ends(t); f.Type != "error" || f.Error != "Many: "+llama || one.wrote() < 1 || countEvents(placesLog(t, log), "begin") != 1 {
					t.Errorf("%d places: %+v with %d pieces, %d asked", places, f, one.wrote(), countEvents(placesLog(t, log), "begin"))
				}
			}
		})
	}
}

// A text takes more tokens than its length says: a table of figures, one for each. The server says what it holds as the answer
// begins, and Chimera goes by that: the reply waits, and the server is never so full that it ends them all.
func TestATextFullOfFiguresCountsAsItsServerCountsIt(t *testing.T) {
	a, log := placesApp(t, 2, 2, nil)
	end := filepath.Join(t.TempDir(), "end")
	first := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2000)+"until "+end, &engineRun{Lent: true, MaxTokens: 5000}) // 20,000 there
	first.writes(t)
	table := begins(a, "many", "FIGURES "+strings.Repeat("1 2 3 4 5 6 7 8 9 0 ", 1900)+"write 5", &engineRun{Lent: true, MaxTokens: 5000}) // 38,000 there, a third of that here
	waitUntil(t, "it to wait", func() bool { return strings.Contains(table.says(), "this step is written anew after them…") })
	if table.wrote() != 0 {
		t.Error("its words had gone out")
	}
	os.WriteFile(end, nil, 0o644)
	if f, g := first.ends(t), table.ends(t); f.Type != "done" || g.Type != "done" || g.DoneReason != "" || table.wrote() != 5 {
		t.Fatalf("the two: %+v, %+v", f, g)
	}
	if l := placesLog(t, log); countEvents(l, "start") != 1 || slices.ContainsFunc(l, func(e placesEvent) bool { return strings.Contains(e.Why, "exceeded") }) {
		t.Errorf("%+v", l)
	}
}

// Also when it's the first that takes more than its length says: whoever comes after it is let on by what its server holds, not by a
// guess, or the window would be full as that one's text is read, and the server would end them both.
func TestWhoeverComesIsLetOnByWhatTheServerHolds(t *testing.T) {
	for name, lent := range map[string]bool{"a reply here": false, "a step for another computer": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a, log := placesApp(t, 2, 2, nil)
			end := filepath.Join(t.TempDir(), "end")
			table := begins(a, "many", "FIGURES "+strings.Repeat("1 2 3 4 5 6 7 8 9 0 ", 2200)+"until "+end, &engineRun{Lent: lent, MaxTokens: 5000}) // 44,000 there, a third of that by its length
			table.writes(t)
			next := begins(a, "many", strings.Repeat("All work and no play makes a long chat. ", 2000)+"write 5", &engineRun{Lent: lent, MaxTokens: 5000}) // 20,000 there
			waitUntil(t, "the next to wait", func() bool { return strings.Contains(next.says(), "there isn't room for this one beside it yet…") })
			table.writesOn(t)
			if n := countEvents(placesLog(t, log), "begin"); n != 1 {
				t.Errorf("%d began", n)
			}
			os.WriteFile(end, nil, 0o644)
			if f, g := table.ends(t), next.ends(t); f.Type != "done" || g.Type != "done" || next.wrote() != 5 || len(table.notes)+len(next.notes) != 0 {
				t.Errorf("the two: %+v %q, %+v %q", f, table.notes, g, next.notes)
			}
		})
	}
}

// This computer's own replies aren't slowed by steps for others: such a step waits until they're done, also while more of them
// come. One of its own goes on beside the steps that are being written, at once.
func TestStepsForOthersWaitForThisComputersOwnReplies(t *testing.T) {
	a, log := placesApp(t, 3, 3, nil)
	dir := t.TempDir()
	first, end := filepath.Join(dir, "first"), filepath.Join(dir, "end")
	step := begins(a, "many", "step until "+first, nil)
	step.writes(t)
	mine := begins(a, "many", "mine until "+end, &engineRun{MaxTokens: 1000})
	mine.writes(t)
	if mine.says() == waitsForMany {
		t.Error("it waited for a step of another computer's")
	}
	other := begins(a, "many", "other write 3", nil)
	waitUntil(t, "a step to wait", func() bool { return other.says() == waitsForMany })
	too := begins(a, "many", "too write 3", &engineRun{MaxTokens: 1000})
	if f := too.ends(t); f.Type != "done" || too.beside != 3 {
		t.Fatalf("another of this computer's own: %+v, one of %d", f, too.beside)
	}
	os.WriteFile(first, nil, 0o644)
	step.ends(t)
	time.Sleep(50 * time.Millisecond)
	if n := countEvents(placesLog(t, log), "begin"); n != 3 {
		t.Fatalf("a step went beside this computer's own reply (%d began)", n)
	}
	os.WriteFile(end, nil, 0o644)
	if f, g := mine.ends(t), other.ends(t); f.Type != "done" || g.Type != "done" {
		t.Fatalf("%+v, %+v", f, g)
	}
}

// Nor do they stand behind a step for another computer that has to wait since there's no room for it: one that fits is written at
// once, beside the step that's under way. The one that waits is next.
func TestThisComputersOwnGoBeforeAStepThatWaits(t *testing.T) {
	a, log := placesApp(t, 2, 2, func(s *EngineSpec) { s.Context = 32768 }) // as on a laptop
	end := filepath.Join(t.TempDir(), "end")
	step := begins(a, "many", "step until "+end, &engineRun{Lent: true})
	step.writes(t)
	other := begins(a, "many", "other write 3", &engineRun{Lent: true})
	waitUntil(t, "the second step to wait", func() bool { return strings.Contains(other.says(), "there isn't room for this one beside it yet…") })
	mine := begins(a, "many", "mine write 3", &engineRun{MaxTokens: 2000})
	if f := mine.ends(t); f.Type != "done" || mine.beside != 2 || mine.wrote() != 3 {
		t.Errorf("this computer's own: %+v, one of %d; it said %q", f, mine.beside, mine.says())
	}
	step.writesOn(t)
	os.WriteFile(end, nil, 0o644)
	if f, g := step.ends(t), other.ends(t); f.Type != "done" || g.Type != "done" {
		t.Errorf("the steps: %+v, %+v", f, g)
	}
	if l := placesLog(t, log); countEvents(l, "begin") != 3 || mostAtOnce(l) != 2 || countEvents(l, "start") != 1 {
		t.Errorf("%d began, %d at once, %d starts", countEvents(l, "begin"), mostAtOnce(l), countEvents(l, "start"))
	}
}

// A speed measured while the server wrote other replies too is a part of its speed: it isn't kept as this computer's. The reply
// itself shows how fast it was written.
func TestASharedSpeedIsntTheComputers(t *testing.T) {
	a, _ := placesApp(t, 3, 3, nil)
	kept := func() perfEntry { return a.perf.Get("engine:many") }
	if f := begins(a, "many", "write 60", nil).ends(t); f.TokPerSec != 60 || kept().TokS != 60 || kept().Runs != 1 || kept().PromptTokS != 500 {
		t.Fatalf("by itself: %v a second, kept %+v", f.TokPerSec, kept())
	}
	var all []*going
	end := filepath.Join(t.TempDir(), "end")
	for range 3 {
		all = append(all, begins(a, "many", "until "+end, nil))
	}
	for _, g := range all {
		g.writes(t)
	}
	for _, g := range all {
		g.writesOn(t)
	}
	os.WriteFile(end, nil, 0o644)
	for _, g := range all {
		if f := g.ends(t); f.TokPerSec != 20 || g.beside != 3 {
			t.Fatalf("one of three: %v a second, one of %d", f.TokPerSec, g.beside)
		}
	}
	if kept().TokS != 60 || kept().Runs != 1 || kept().PromptTokS != 500 {
		t.Errorf("after three at once it's kept as %+v", kept())
	}
	if begins(a, "many", "write 60", nil).ends(t); kept().Runs != 2 {
		t.Errorf("by itself again: %+v", kept())
	}
}

// What a reply that's alone asks is what it asked before there were places, to the letter: testdata/engine_asks_1.5.4.json was
// written by 1.5.4 with this same function. Whatever the server has, and however many steps this computer does at once.
func TestAReplyByItselfAsksAsItDid(t *testing.T) {
	b, err := os.ReadFile("testdata/engine_asks_1.5.4.json")
	if err != nil {
		t.Fatal(err)
	}
	var before map[string][]string
	if err := json.Unmarshal(b, &before); err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]int{{0, 1}, {4, 4}, {1, 4}} { // its places (0: it doesn't say), and the steps at once
		now := asksByItself(t, c[0], c[1])
		if len(now) != len(before) {
			t.Errorf("%d kinds of replies, and %d were kept", len(now), len(before))
		}
		for what, asks := range before {
			if !slices.Equal(now[what], asks) {
				t.Errorf("with %d places and %d steps at once, %s asks\n%s\nit was\n%s", c[0], c[1], what, strings.Join(now[what], "\n"), strings.Join(asks, "\n"))
			}
		}
	}
}

// asksByItself has an engine write replies of every kind, one after the other, and gives what its server was asked for each.
func asksByItself(t *testing.T, places, steps int) map[string][]string {
	t.Helper()
	a, log := engineApp(t, func(s *EngineSpec) {
		s.Context, s.MaxTokens = 65536, 0
		s.Command = append(s.Command, "{context}") // so that it says its window
	})
	if places > 0 {
		if err := os.WriteFile(log+".places", []byte(strconv.Itoa(places)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.updateConfig(func(c *Config) { c.MaxSlots = steps })
	long, none, out, seen := strings.Repeat("All work and no play makes a long chat. ", 2000), "", map[string][]string{}, 0
	for _, r := range []struct {
		what, words string
		run         engineRun
	}{
		{"a step", "which tea is it", engineRun{Lent: true}},
		{"a step held to 1,000 tokens", "which tea is it", engineRun{Lent: true, MaxTokens: 1000}},
		{"a long step in a window it asked for", long + "which tea is it", engineRun{Lent: true, Window: 32768}},
		{"a reply", "which tea is it", engineRun{Thinking: "off"}},
		{"a long one", long + "which tea is it", engineRun{Thinking: "off"}},
		{"one that thinks", "which tea is it", engineRun{Thinking: "high", Sampling: map[string]any{"temperature": 0.5, "top_p": 0.9}}},
		{"one that thinks its room full", "thinklong about the rooms", engineRun{Thinking: "high"}},
	} {
		r.run.Note, r.run.NoTools = &none, true
		if f := a.engines.RunWith(context.Background(), "fake", []ChatMessage{{Role: "user", Content: r.words}}, r.run, func(genEvent) {}); f.Type != "done" {
			t.Fatalf("%s: %+v", r.what, f)
		}
		asks := requestsIn(t, log)
		for _, ask := range asks[seen:] {
			delete(ask, "_at") // the stand-in's own count
			b, _ := json.Marshal(ask)
			out[r.what] = append(out[r.what], strings.ReplaceAll(string(b), long, "{long}"))
		}
		seen = len(asks)
	}
	return out
}

// An engine that has been idle long enough stops, but not while one of several still writes.
func TestAnEngineIsIdleOnceTheLastOfThemIsDone(t *testing.T) {
	a, _ := placesApp(t, 2, 2, nil)
	end := filepath.Join(t.TempDir(), "end")
	one, two := begins(a, "many", "write 3", nil), begins(a, "many", "until "+end, nil)
	one.ends(t)
	two.writes(t)
	go a.engines.idleLoop()
	defer a.Quit()
	long := func() { // as if the last use was long ago
		a.engines.mu.Lock()
		a.engines.engines["many"].lastUsed = time.Now().Add(-24 * time.Hour)
		a.engines.mu.Unlock()
		a.engines.turned.give()
	}
	long()
	two.writesOn(t)
	if st := engineStatus(a, "many"); st != "ready" {
		t.Fatalf("it's %s under a reply", st)
	}
	os.WriteFile(end, nil, 0o644)
	if f := two.ends(t); f.Type != "done" {
		t.Fatalf("%+v", f)
	}
	long()
	waitEngine(t, a, "many", "stopped")
}
