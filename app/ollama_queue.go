package main

import (
	"cmp"
	"context"
	"log"
	"maps"
	"slices"
	"sync"
	"time"
)

// Ollama's line, and how no computer stands still in it (the evening of Dec 30 2026).
//
// Ollama loads one thing at a time. Whoever asks for a model that isn't loaded, or for another window than it's loaded with,
// waits there until there's room, and everybody else who needs something loaded stands behind, the smallest helper too. Room
// comes when nobody has used what's loaded for its keep-alive, 15 minutes. Whoever asks for that meanwhile goes straight in and
// begins them anew. And one that's called off keeps its place: the line stands until its turn has come. So a run's step for a
// second big model, asked for while two chats used the first, left a Mac Studio with nothing new loaded for 18 minutes.
//
// So Chimera keeps count of what it has going there itself, and
//
//   - has a step take the window its model is loaded with, when that's big enough: another one would load it anew,
//   - has a step wait outside of Ollama while what it needs would push out a model that's being used here, or somebody stands in
//     the line already (turn). The line stays open for whatever fits beside. What somebody sent here from another computer waits
//     there too, but for as long as it takes, and no step of a run goes in ahead of it that it would then have to wait for, neither
//     Hydra's nor a script's,
//   - and lets go of a loaded model by itself once nothing here uses it any more and somebody stands in the line for its room, or
//     stood there and was called off (move).
//
// A reply that this computer's person waits for never waits outside. That others were at it at the same time is known here as
// well: how fast a model writes then isn't how fast it is (ChatStats.beside).

// Tests shorten these.
var (
	queueLook   = 2 * time.Second  // how often it's looked whether the way is free
	queueStands = 5 * time.Second  // whoever has had no answer for this long, with the model not loaded as asked, stands in the line
	queueMost   = 15 * time.Minute // a step that was shut out for this long is given back (turn), but no message of somebody's
)

// queuedAsk is one question that this Chimera has for the Ollama here.
type queuedAsk struct {
	model  string
	window int       // the one it asks for; 0: Ollama's usual one
	reply  bool      // it's for a reply that's written here for this computer's person
	person bool      // it's a message that somebody sent from another computer (queueTurn)
	far    bool      // its model runs elsewhere, so nothing is loaded for it
	sent   time.Time // zero while it's still on its way there
	got    bool      // Ollama has answered: its model is there
	beside bool      // others were at it meanwhile
	soon   *time.Timer

	outside time.Duration // how long it had to wait before it went there (turn)
}

// ollamaQueue is what goes on in it.
type ollamaQueue struct {
	app *App

	mu      sync.Mutex
	asks    []*queuedAsk
	outside []*queuedAsk         // the messages from other computers that wait outside (turn)
	owes    map[string]time.Time // since when: loaded models that somebody who was called off had to wait for: they're let go once nothing uses them
	lets    map[string]time.Time // when Chimera let go of a loaded model last (move)
	tends   bool                 // somebody looks after it (tend)
	change  chan struct{}        // closed when something here changes
}

// changedLocked wakes whoever waits for a change.
func (q *ollamaQueue) changedLocked() {
	if q.change != nil {
		close(q.change)
		q.change = nil
	}
}

// waits gives the channel of the next change, for a select.
func (q *ollamaQueue) waits() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.change == nil {
		q.change = make(chan struct{})
	}
	return q.change
}

func (q *ollamaQueue) addLocked(a *queuedAsk) {
	if slices.Contains(q.asks, a) {
		return
	}
	for _, o := range q.asks {
		o.beside, a.beside = true, true
	}
	q.asks = append(q.asks, a)
	q.outside = slices.DeleteFunc(q.outside, func(o *queuedAsk) bool { return o == a })
	q.changedLocked()
}

// begin counts a question that goes to Ollama now: place, where one was kept for it (turn), else a new one. q may be nil, for a
// client that nobody keeps count of.
func (q *ollamaQueue) begin(ctx context.Context, place *queuedAsk, model string, options map[string]any) *queuedAsk {
	if place == nil {
		n, _ := optNumber(options["num_ctx"])
		place = &queuedAsk{model: model, window: int(n)}
	}
	if q == nil {
		return place
	}
	m, _ := q.app.ollamaModel(model)
	q.mu.Lock()
	defer q.mu.Unlock()
	q.addLocked(place)
	if ctx.Err() == nil { // else it never gets there
		place.sent, place.far = time.Now(), m.Remote != ""
		place.soon = time.AfterFunc(queueStands, q.tend)
	}
	return place
}

// answers is told that a question's model has begun to answer.
func (q *ollamaQueue) answers(a *queuedAsk) {
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if a.got = true; a.soon != nil {
		a.soon.Stop()
	}
	q.changedLocked()
}

// over ends a question, and says whether others were at it at the same time. load is how long Ollama says it loaded something
// for it. One that was called off before its first word may leave the line standing.
func (q *ollamaQueue) over(ctx context.Context, a *queuedAsk, load int64) (beside bool) {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if a.soon != nil {
		a.soon.Stop()
	}
	q.asks = slices.DeleteFunc(q.asks, func(o *queuedAsk) bool { return o == a })
	if load > int64(queueLoaded) { // for one that came after somebody was called off: the line has moved on since
		maps.DeleteFunc(q.owes, func(_ string, since time.Time) bool { return a.sent.After(since) })
	}
	q.changedLocked()
	if ctx.Err() != nil && !a.got && !a.far && !a.sent.IsZero() {
		go q.gaveUp(a)
	}
	return a.beside
}

// queueLoaded is how long a load takes at least: with everything there Ollama still says a tenth of a second.
const queueLoaded = 500 * time.Millisecond

// busy is whether something here asks Ollama for anything now, also for a model that's still being loaded.
func (q *ollamaQueue) busy() bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.asks) > 0
}

// uses is whether something here asks for a model now.
func (q *ollamaQueue) uses(model string) bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.ContainsFunc(q.asks, func(a *queuedAsk) bool { return normModel(a.model) == normModel(model) })
}

// ---------- what's loaded ----------

// here is whether it's this computer's own Ollama: about another one's nobody here knows enough.
func (q *ollamaQueue) here() bool {
	return q != nil && q.app != nil && q.app.ollama != nil && ollamaAway(q.app.ollama.Client().Base) == ""
}

func (q *ollamaQueue) loaded(ctx context.Context) ([]ollamaPS, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return q.app.ollama.Client().PS(ctx)
}

func (p ollamaPS) is(model string) bool {
	return normModel(p.Name) == normModel(model) || normModel(p.Model) == normModel(model)
}

// suits is whether a question for a model and a window goes straight into what's loaded.
func (q *ollamaQueue) suits(p ollamaPS, model string, window int) bool {
	if !p.is(model) {
		return false
	}
	m, _ := q.app.ollamaModel(model)
	return window <= 0 || p.Context <= 0 || p.Context == window || m.mlx // (one on MLX takes any)
}

func (q *ollamaQueue) suited(loaded []ollamaPS, a *queuedAsk) bool {
	return slices.ContainsFunc(loaded, func(p ollamaPS) bool { return q.suits(p, a.model, a.window) })
}

// takesGB is about how much memory a model takes in a window.
func takesGB(m ModelInfo, window int) float64 {
	return m.SizeGB() + overheadGB(m.SizeGB()) + kvBytes(m)*float64(max(window, minCtx))/1e9
}

// pushes is whether loading a model in a window pushes out one of those that are loaded: itself in another window, or whatever
// leaves it too little memory. What isn't known pushes nothing out.
func (q *ollamaQueue) pushes(loaded []ollamaPS, model string, window int) bool {
	taken := 0.0
	for _, p := range loaded {
		if p.is(model) {
			return true
		}
		taken += float64(cmp.Or(p.SizeVRAM, p.Size)) / 1e9
	}
	m, ok := q.app.ollamaModel(model)
	sys := q.app.sysInfo()
	if !ok || sys.OS == "" || len(loaded) == 0 || m.Remote != "" {
		return false
	}
	usable, _ := usableMemory(sys)
	return taken+takesGB(m, window) > usable*maxShare
}

// apart is whether two can't have their models loaded side by side: whoever comes second waits for the first.
func (q *ollamaQueue) apart(loaded []ollamaPS, a, b *queuedAsk) bool {
	m, _ := q.app.ollamaModel(a.model)
	if m.Remote != "" {
		return false
	}
	as := ollamaPS{Name: a.model, Context: a.window, SizeVRAM: int64(takesGB(m, a.window) * 1e9)}
	if i := slices.IndexFunc(loaded, func(p ollamaPS) bool { return q.suits(p, a.model, a.window) }); i >= 0 {
		as = loaded[i]
	}
	return !q.suits(as, b.model, b.window) && q.pushes([]ollamaPS{as}, b.model, b.window)
}

// atItLocked is whether something here is at a loaded model: a question that's in it, or a reply for this computer's person,
// which may be at its tools between two of them. at is how many replies each model has (GenManager.repliesWith).
func (q *ollamaQueue) atItLocked(p ollamaPS, at map[string]int) (used, reply bool) {
	between := at[normModel(p.Name)]
	for _, a := range q.asks {
		if !p.is(a.model) {
			continue
		}
		in := a.got || q.suits(p, a.model, a.window)
		used, reply = used || in, reply || in && a.reply
		if a.reply {
			between--
		}
	}
	return used || between > 0, reply || between > 0
}

func (q *ollamaQueue) replies(loaded []ollamaPS) map[string]int {
	at := map[string]int{}
	for _, p := range loaded {
		at[normModel(p.Name)] = q.app.gens.repliesWith(p.Name)
	}
	return at
}

// repliesWith is how many replies for this computer's person are being written with a model of its Ollama now, one that's at its
// tools too. A run's own steps aren't among them, nor one whose model waits for something to be made (standBy), or has waited a
// while for its person's answer: for the ten minutes a question stays open, a step for another model stood still behind it.
func (g *GenManager) repliesWith(model string) (n int) {
	if g == nil {
		return 0
	}
	for _, gen := range g.going(func(*generation) bool { return true }) {
		gen.mu.Lock()
		if gen.status == "running" && !gen.waits && !gen.led && !gen.asksInVain() && gen.meta.Local && normModel(gen.meta.Model) == normModel(model) {
			n++
		}
		gen.mu.Unlock()
	}
	return n
}

// ---------- before a question goes there ----------

// queueTurn is what somebody wants of Ollama.
type queueTurn struct {
	model  string
	window int              // the one it's to have when the model has to be loaded for it,
	enough int              // and the smallest that will do when it's there already; 0: that one
	step   bool             // it can wait outside: nobody here sits in front of it,
	person bool             // but somebody does at another computer, and waits for it (ollamaQueue.outside)
	led    bool             // it's of a run, whose next one is ready at once: it lets such a message go first (passesLocked)
	reply  bool             // it's for a reply that's written here (queuedAsk)
	says   func(waits bool) // told that it does, and that it goes on
}

// turn waits until a question can go to Ollama, and keeps its place there, which says the window to ask for. nil for a step that
// was shut out for queueMost: somebody else may be able to do it. Not so for what somebody sent here from another computer: they may
// have picked a model of this one, and would get an error for their patience. And while a run's step lets one of those go first, and
// that is answered, its time doesn't count: a script sends each to one computer, and would have lost it.
func (q *ollamaQueue) turn(ctx context.Context, t queueTurn) *queuedAsk {
	place := &queuedAsk{model: t.model, window: t.window, reply: t.reply, person: t.step && t.person}
	if !q.here() {
		return place
	}
	if t.enough <= 0 {
		t.enough = t.window
	}
	began, since, told := time.Now(), time.Now(), false
	for {
		change := q.waits()
		loaded, err := q.loaded(ctx)
		window := q.windowFor(loaded, t)
		at := q.replies(loaded)
		q.mu.Lock()
		place.window = window
		shut := t.step && q.shutLocked(loaded, at, place)
		stays := shut || t.led && q.passesLocked(loaded, place)
		if !stays || err != nil || ctx.Err() != nil {
			q.addLocked(place)
			q.mu.Unlock()
			if told {
				place.outside = time.Since(began)
				t.says(false)
			}
			return place
		}
		if place.person && !slices.Contains(q.outside, place) {
			q.outside = append(q.outside, place)
		}
		lets := !shut || t.led && slices.ContainsFunc(q.asks, func(a *queuedAsk) bool { return a.person })
		q.mu.Unlock()
		if lets {
			since = time.Now() // a message goes first, or is being answered by now
		} else if !t.person && time.Since(since) > queueMost {
			return nil
		}
		if !told {
			told = true
			t.says(true)
		}
		select {
		case <-ctx.Done():
		case <-change:
		case <-time.After(queueLook):
		}
	}
}

// enoughWindow is the smallest window that will do for a step that takes so many tokens, where its model is loaded already: what
// it takes is an estimate, and what it writes may be longer than that, so never one of the smallest unless that's its own.
func enoughWindow(own, need int) int {
	return min(own, max(roomyBuckets[len(roomyBuckets)-1], ctxBucket(need, 0)))
}

// queueWaits is what a step says while it waits outside. Whoever shares out Hydra's jobs goes by how it begins (stepWaits).
func queueWaits(computer string) string { return stepWaits + "a reply on " + computer + " comes first" }

// stepWaits begins what a step says that stands still for its computer's own person (yoursFirst.tell too).
const stepWaits = "Waits: "

// windowFor is the window to ask for: the one the model is loaded with when that's big enough.
func (q *ollamaQueue) windowFor(loaded []ollamaPS, t queueTurn) int {
	for _, p := range loaded {
		if m, _ := q.app.ollamaModel(t.model); p.is(t.model) && p.Context > 0 && p.Context >= t.enough && !m.mlx {
			return p.Context
		}
	}
	return t.window
}

// shutLocked is whether a step that went to Ollama now would stand in its line, or keep somebody waiting who does: into a model
// that has to go for somebody it goes only as long as a reply here keeps that loaded anyway.
func (q *ollamaQueue) shutLocked(loaded []ollamaPS, at map[string]int, place *queuedAsk) bool {
	stands := len(q.owes) > 0 || slices.ContainsFunc(q.asks, func(a *queuedAsk) bool { // (whoever wants the very same is loaded with it)
		return !a.got && !a.far && !q.suited(loaded, a) && !(normModel(a.model) == normModel(place.model) && a.window == place.window)
	})
	var used []ollamaPS
	for _, p := range loaded {
		in, reply := q.atItLocked(p, at)
		if q.suits(p, place.model, place.window) {
			return stands && !reply
		}
		if in {
			used = append(used, p)
		}
	}
	return stands || q.pushes(used, place.model, place.window)
}

// passesLocked is whether a step that went to Ollama now would have a message from another computer wait for longer: one that waits
// outside already, or has just gone there and still has no model. Only a run's steps are asked, Hydra's and a script's: there would
// always be one more. Whatever else comes is over soon (the answer after a thought that was ended, Hydra's look at a message, a
// question of Remus's), and standing back as well, it stood for up to 15 minutes beside a reply that kept its model loaded anyway.
// A run rests beside such a reply too, though the message has to wait for that in any case: whatever went in meanwhile would still be
// at it when the reply is over, and where somebody here writes on and off, the model would never be free for the message.
func (q *ollamaQueue) passesLocked(loaded []ollamaPS, place *queuedAsk) bool {
	return slices.ContainsFunc(slices.Concat(q.outside, q.asks), func(o *queuedAsk) bool { return o.person && !o.got && q.apart(loaded, place, o) })
}

// ---------- the line itself ----------

// inTheWay is whether a loaded model is what somebody in the line waits for. After a while anything that's loaded may be.
func (q *ollamaQueue) inTheWay(p ollamaPS, loaded []ollamaPS, a *queuedAsk) bool {
	return p.is(a.model) || time.Since(a.sent) > 3*queueStands || !slices.ContainsFunc(loaded, func(o ollamaPS) bool { return o.is(a.model) }) && q.pushes(loaded, a.model, a.window)
}

// gaveUp is for a question that was called off before its first word. Where it stood in the line it still does, for Ollama: what
// it waited for has to go before anybody else gets something loaded.
func (q *ollamaQueue) gaveUp(a *queuedAsk) {
	if !q.here() {
		return
	}
	loaded, err := q.loaded(context.Background())
	if err != nil || q.suited(loaded, a) { // it was being read, or loaded
		return
	}
	q.mu.Lock()
	for _, p := range loaded {
		if q.inTheWay(p, loaded, a) {
			if q.owes == nil {
				q.owes = map[string]time.Time{}
			}
			if name := normModel(p.Name); q.owes[name].IsZero() {
				q.owes[name] = time.Now()
			}
		}
	}
	owes := len(q.owes) > 0
	q.mu.Unlock()
	if owes {
		q.tend()
	}
}

// tend sees to it that the line moves, for as long as somebody stands in it.
func (q *ollamaQueue) tend() {
	if !q.here() {
		return
	}
	q.mu.Lock()
	already := q.tends
	q.tends = true
	q.mu.Unlock()
	if already {
		return
	}
	go func() {
		for {
			change := q.waits()
			if !q.move() {
				return
			}
			select {
			case <-q.app.quit:
				q.mu.Lock()
				q.tends = false
				q.mu.Unlock()
				return
			case <-change:
			case <-time.After(queueLook):
			}
		}
	}()
}

// move lets go of what's loaded, in the way of somebody and used by nothing here any more. (What another program has going in it
// is still written to its end.) It says whether there's more to look after.
func (q *ollamaQueue) move() (more bool) {
	loaded, err := q.loaded(context.Background())
	at := q.replies(loaded)
	q.mu.Lock()
	var stand []*queuedAsk
	for _, a := range q.asks {
		if !a.got && !a.far && !a.sent.IsZero() && time.Since(a.sent) >= queueStands && !q.suited(loaded, a) {
			stand = append(stand, a)
		}
	}
	var goes []string
	if err != nil { // it's gone, and with it whatever it had loaded
		q.owes = nil
	} else {
		for name := range q.owes {
			if !slices.ContainsFunc(loaded, func(p ollamaPS) bool { return p.is(name) }) {
				delete(q.owes, name)
			}
		}
		for _, p := range loaded {
			if used, _ := q.atItLocked(p, at); !used && time.Since(q.lets[normModel(p.Name)]) > 4*queueStands && (!q.owes[normModel(p.Name)].IsZero() || slices.ContainsFunc(stand, func(a *queuedAsk) bool { return q.inTheWay(p, loaded, a) })) {
				goes = append(goes, p.Name)
			}
		}
	}
	if more = len(stand) > 0 || len(q.owes) > 0; !more {
		q.tends = false
	}
	q.mu.Unlock()
	for _, name := range goes {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := q.app.ollama.Client().Unload(ctx, name); err == nil {
			q.mu.Lock()
			if q.lets == nil {
				q.lets = map[string]time.Time{}
			}
			if time.Since(q.lets[normModel(name)]) > time.Minute { // (another program may be at it, and then it goes once that's done)
				log.Printf("ollama: let go of %s, which nothing here uses, for what waits to be loaded", name)
			}
			q.lets[normModel(name)] = time.Now()
			delete(q.owes, normModel(name))
			q.mu.Unlock()
		}
		cancel()
	}
	return more
}
