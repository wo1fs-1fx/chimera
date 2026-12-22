package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// secondBench is a game's making with stand-in computers: FX1 draws, FX2 and FX4 make 3D shapes, and what
// becomes of each shape is the test's to say. Its log is what each did, in order: "1 begins crate" is the first
// computer to be at the crate, "2 …" the second.
type secondBench struct {
	run *assetRun
	mu  sync.Mutex
	log []string
	on  map[string][]string // the computers at each shape, as they came to it
}

func newSecondBench(t *testing.T, does func(ctx context.Context, b *secondBench, nth int, what string) error) *secondBench {
	t.Helper()
	glb, _, err := cardGLB("x", mustCut(t), 1)
	if err != nil {
		t.Fatal(err)
	}
	pic := propPicture(t)
	was, wasUnknown := secondMore, secondUnknown
	t.Cleanup(func() { secondMore, secondUnknown = was, wasUnknown })
	secondMore, secondUnknown = 60*time.Millisecond, 100*time.Millisecond
	b := &secondBench{on: map[string][]string{}}
	b.run = &assetRun{
		makers: []assetMaker{{Name: "Studio"}, {Device: "fx1", Name: "FX1", Image: "pic"}, {Device: "fx4", Name: "FX4", Mesh: "mesh"}, {Device: "fx2", Name: "FX2", Mesh: "mesh"}},
		run: func(ctx context.Context, m assetMaker, head string, input []byte, _ func(string, float64)) ([]StepFile, string, error) {
			if head == "pic" {
				return []StepFile{{Name: "p.png", Data: pic}}, "", nil
			}
			b.run.mu.Lock()
			what := ""
			for _, s := range b.run.going {
				if s.place == m.Name {
					what = s.job.made.Name
				}
			}
			b.run.mu.Unlock()
			b.mu.Lock()
			b.on[what] = append(b.on[what], m.Name)
			nth := len(b.on[what])
			b.mu.Unlock()
			say := func(did string) {
				b.mu.Lock()
				b.log = append(b.log, fmt.Sprintf("%d %s %s", nth, did, what))
				b.mu.Unlock()
			}
			say("begins")
			err := does(ctx, b, nth, what)
			switch {
			case ctx.Err() != nil:
				say("stopped at")
				return nil, "", context.Canceled
			case err != nil:
				say("fails at")
				return nil, "", err
			}
			say("makes")
			return []StepFile{{Name: "m.glb", Data: glb}}, "", nil
		},
		finish: func(_ context.Context, mesh, _ []byte, _ finishJob, _ func(string)) ([]byte, finishFacts, error) {
			time.Sleep(50 * time.Millisecond) // the one that was beaten has stopped before the shape is finished
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 10, Outline: 1}, nil
		},
	}
	return b
}

func (b *secondBench) lines() []string { b.mu.Lock(); defer b.mu.Unlock(); return slices.Clone(b.log) }

// until waits for a line that holds words, and then until only going steps are being done (0: however many).
func (b *secondBench) until(ctx context.Context, words string, going int) {
	for ; ctx.Err() == nil; time.Sleep(2 * time.Millisecond) {
		if !strings.Contains(strings.Join(b.lines(), ", "), words) {
			continue
		}
		b.run.mu.Lock()
		k := len(b.run.going)
		b.run.mu.Unlock()
		if going == 0 || k == going {
			return
		}
	}
}

// make has the bench make things, in at most a few seconds.
func (b *secondBench) make(t *testing.T, ctx context.Context, names ...string) []*assetJob {
	t.Helper()
	var asks []assetAsk
	for _, n := range names {
		asks = append(asks, assetAsk{Name: n, Kind: kindObject, Look: "a " + n, Size: 1})
	}
	done := make(chan []*assetJob, 1)
	go func() { done <- b.run.Make(ctx, asks) }()
	select {
	case jobs := <-done:
		return jobs
	case <-time.After(10 * time.Second):
		t.Fatalf("never done: %q", b.lines())
	}
	return nil
}

// A shape that takes far too long where it is gets made by an idle computer too, and the first of the two that's
// done counts: the other one stops, and neither made it nor failed at it.
func TestAShapeThatTakesTooLongIsMadeElsewhereToo(t *testing.T) {
	var stuck string // the first shape begun: its first computer never gets anywhere
	b := newSecondBench(t, func(ctx context.Context, b *secondBench, nth int, what string) error {
		b.mu.Lock()
		if stuck == "" {
			stuck = what
		}
		hangs := stuck == what && nth == 1
		b.mu.Unlock()
		if hangs {
			<-ctx.Done()
		} else if nth == 2 {
			b.run.mu.Lock() // asset_status says both while they're at it
			for _, j := range b.run.jobs {
				if on := strings.Split(j.onNow, " and "); j.made.Name == what && (len(on) != 2 || j.stepNow != "mesh") {
					t.Errorf("the %s is %q on %q", what, j.stepNow, j.onNow)
				}
			}
			b.run.mu.Unlock()
		}
		return nil
	})
	for _, j := range b.make(t, context.Background(), "crate", "lantern") {
		at := b.on[j.made.Name]
		if j.err != nil || !slices.Equal(j.where, []string{"FX1", at[len(at)-1]}) || len(at) != map[bool]int{true: 2, false: 1}[j.made.Name == stuck] {
			t.Errorf("%s: %v, made on %v, begun on %v", j.made.Name, j.err, j.where, at)
		}
	}
	if got := b.lines(); !slices.Contains(got, "2 makes "+stuck) || !slices.Contains(got, "1 stopped at "+stuck) || len(got) != 6 {
		t.Errorf("the %s was stuck: %q", stuck, got)
	}
	slow, quick := b.on[stuck][0], b.on[stuck][1]
	lane := map[string]string{"FX2": "fx2", "FX4": "fx4"}
	if d, ok := b.run.took[lane[quick]+" mesh"]; !ok || d <= 0 || b.run.took[lane[slow]+" mesh"] != 0 {
		t.Errorf("how long a shape took: %v", b.run.took)
	}
	for _, k := range b.run.makersOver() {
		if k.On == slow && len(k.Made)+len(k.Not) != 0 || k.On == quick && len(k.Made) != 2 || k.Why != "" {
			t.Errorf("%s: made %q, couldn't %q (%s)", k.On, k.Made, k.Not, k.Why)
		}
	}
}

// The one that was slow may still be done first; and when either fails, the other goes on with it.
func TestEitherOfTwoAtOneShapeMayBeDoneFirst(t *testing.T) {
	forever := func(ctx context.Context, _ *secondBench) error { <-ctx.Done(); return nil }
	afterTwo := func(err error) func(context.Context, *secondBench) error { // once the second is at it too
		return func(ctx context.Context, b *secondBench) error { b.until(ctx, "2 begins", 0); return err }
	}
	alone := func(err error) func(context.Context, *secondBench) error { // once the other has failed
		return func(ctx context.Context, b *secondBench) error { b.until(ctx, "fails at", 1); return err }
	}
	killed, full := errors.New("killed"), errors.New("out of memory")
	for _, c := range []struct {
		what          string
		first, second func(context.Context, *secondBench) error
		by            int // which of them made it (0: neither)
		log           string
	}{
		{"the first is done after all", afterTwo(nil), forever, 1, "1 begins lantern, 2 begins lantern, 1 makes lantern, 2 stopped at lantern"},
		{"the second fails", alone(nil), afterTwo(full), 1, "1 begins lantern, 2 begins lantern, 2 fails at lantern, 1 makes lantern"},
		{"the first fails", afterTwo(killed), alone(nil), 2, "1 begins lantern, 2 begins lantern, 1 fails at lantern, 2 makes lantern"},
		{"both fail", afterTwo(killed), alone(full), 0, "1 begins lantern, 2 begins lantern, 1 fails at lantern, 2 fails at lantern"},
	} {
		b := newSecondBench(t, func(ctx context.Context, b *secondBench, nth int, _ string) error {
			return map[int]func(context.Context, *secondBench) error{1: c.first, 2: c.second}[nth](ctx, b)
		})
		j := b.make(t, context.Background(), "lantern")[0]
		want := []string{"FX1"}
		if c.by > 0 {
			want = append(want, b.on["lantern"][c.by-1])
		}
		if !slices.Equal(j.where, want) || (j.err == nil) != (c.by > 0) || c.by == 0 && j.err != full {
			t.Errorf("%s: made on %v, want %v; %v", c.what, j.where, want, j.err)
		}
		if got := strings.Join(b.lines(), ", "); got != c.log {
			t.Errorf("%s: %s", c.what, got)
		}
		couldnt := 0
		for _, k := range b.run.makersOver() {
			couldnt += len(k.Not)
		}
		if couldnt != strings.Count(c.log, "fails") {
			t.Errorf("%s: %d of them couldn't make it", c.what, couldnt)
		}
	}
}

// How long it waits: twice what one like it took the idle computer, and a while more; or, before it has made any,
// a time of its own. A rig is this computer's alone, one that's done on two already isn't begun on a third, and a
// reply that's stopped stops them all.
func TestWhenASecondComputerBegins(t *testing.T) {
	was, wasUnknown := secondMore, secondUnknown
	t.Cleanup(func() { secondMore, secondUnknown = was, wasUnknown })
	secondMore, secondUnknown = 45*time.Second, 4*time.Minute
	fx1, fx2, fx4 := assetMaker{Device: "fx1", Name: "FX1", Mesh: "m"}, assetMaker{Device: "fx2", Name: "FX2", Mesh: "m", Rig: "r"}, assetMaker{Device: "fx4", Name: "FX4", Mesh: "m", Rig: "r"}
	for _, c := range []struct {
		what   string
		kind   string
		began  time.Duration // ago
		took   time.Duration // one like it, on FX4 (0: none yet)
		avoid  string
		twin   bool
		begins bool
	}{
		{"twice as long as FX4 takes, and more", "mesh", 100 * time.Second, 27 * time.Second, "", false, true},
		{"not yet twice as long, and more", "mesh", 98 * time.Second, 27 * time.Second, "", false, false},
		{"longer than a first one is waited for", "mesh", 241 * time.Second, 0, "", false, true},
		{"not that long yet", "mesh", 239 * time.Second, 0, "", false, false},
		{"FX4 failed at it", "mesh", time.Hour, 27 * time.Second, "fx4", false, false},
		{"it's on two already", "mesh", time.Hour, 27 * time.Second, "", true, false},
		{"a rig", "rig", time.Hour, 27 * time.Second, "", false, false},
	} {
		r := &assetRun{makers: []assetMaker{fx1, fx2, fx4}}
		r.setup()
		s := &assetStep{job: &assetJob{}, kind: c.kind, avoid: map[string]bool{c.avoid: true}, lane: "fx2", began: time.Now().Add(-c.began)}
		if c.twin {
			s.twin = &assetStep{lane: "fx1"}
		}
		r.going = []*assetStep{s}
		if c.took > 0 {
			r.took["fx4 "+c.kind] = c.took
		}
		r.mu.Lock()
		got := r.secondLocked(fx4)
		own := r.secondLocked(fx2) // its own step isn't its to begin again
		wakes := time.Until(r.wakeAt)
		r.mu.Unlock()
		if (got != nil) != c.begins || own != nil || got != nil && (got.twin != s || s.twin != got || got.job != s.job) {
			t.Errorf("%s: %+v, on its own computer %+v", c.what, got, own)
		}
		if later := !c.begins && c.kind == "mesh" && c.avoid == "" && !c.twin; later != (wakes > 0) || later && wakes > 3*time.Second {
			t.Errorf("%s: looks again in %s", c.what, wakes)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	b := newSecondBench(t, func(ctx context.Context, b *secondBench, nth int, _ string) error {
		if nth == 2 {
			cancel()
		}
		<-ctx.Done()
		return nil
	})
	if j := b.make(t, ctx, "lantern")[0]; j.err == nil || len(b.lines()) != 4 {
		t.Errorf("stopped: %v, %q", j.err, b.lines())
	}
}
