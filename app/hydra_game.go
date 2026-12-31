package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/rand"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Hydra's way with a pixel game (hydra_way.go): worlds, monsters, weapons, a boss, music, each made by itself by whichever
// computer is free, and more of them later. Two scripts did it first, in the night to Dec 29 2026 (a game with four worlds
// in 22 minutes, then four more worlds, seven bosses and a shop for it in 22 more), and the user liked what came of it.
//
//	the plan       several at once, each held against its form by a program, then a vote (hydra_game_plan.go, _words.go)
//	the pieces     a file each, tried alone in a hidden Chrome and sent back with the fault and its line (_piece.go, _chrome.go)
//	the better     with Keep improving the big ones are made two or three times, and picked from pictures
//	played         a program joins them, a robot plays and sets how hard it is (_play.go), and the page is opened as the chat does
//	mended         what a program still finds goes back once more
//
// The models give all that's content: a program only says what form an answer has, tries it, sets numbers and joins. A first
// version is in the chat as soon as it can be played, and one with more in it takes its place about every minute, and at Stop
// (_grows.go); never a worse one.
//
// How much of everything there's to be is read out of the message (_asks.go), and a plan with less than that goes back. A later
// message that wants more in it goes on from the folder as it is then (_folder.go), and one that wants something in it to be
// different has only that made again (_change.go). What somebody has changed there by hand stays (_hands.go). A hidden Chrome
// is stopped before a piece can fill the memory (_memory.go).

func hydraGameWay() *hydraWay {
	return &hydraWay{id: "game", name: "A pixel game",
		when: `a new 2D pixel art action game with several worlds, monsters and weapons, or one that's to be big and rich. What comes is seen from the side: the hero runs from left to right by himself, and one has him jump and shoot. That suits every such game whose request says nothing else about how it's played. Not for a game in which one walks about freely, or that's seen from above or in 3D, nor for a puzzle, cards, a casino, a board game, a race, sports or building something, nor for a game that's to be small and simple`,
		sure: `Which kind of game is asked for above? Answer with one word:
action (seen from the side: somebody runs, jumps, swims or flies from left to right, and fights or dodges), walking (one walks about freely, in a town, a house, a hall or on a map), above (seen from above), 3D, puzzle, board, cards, casino, race, sports, building, quiz, story, other.`, saysSure: "action", notSure: gameAloneKind,
		phases: func(l *hydraLead) []RunPhase {
			return gamePhases(l, "The plan", "The pieces")
		},
		work: (*hydraLead).aGame}
}

// hydraMoreGameWay is the way to add to the game a chat has, nil when it has none that Hydra made.
func hydraMoreGameWay(a *App, s *Session) *hydraWay {
	if len(gamesOfChat(s)) == 0 {
		return nil
	}
	return &hydraWay{id: "more", name: "More for the game",
		when: `to put more into the pixel game that's here in this chat: more worlds, monsters, weapons, bosses, things to pick up, or a shop. Not for a change to something that's in it already, a question about it, or another game`,
		phases: func(l *hydraLead) []RunPhase {
			return gamePhases(l, "What's added", "The new pieces")
		},
		work: (*hydraLead).moreGame}
}

func gamePhases(l *hydraLead, plan, pieces string) []RunPhase {
	p := []RunPhase{{ID: "plan", Name: plan}, {ID: "pieces", Name: pieces}, {ID: "pick", Name: "The better ones"}, {ID: "play", Name: "Played through"}, {ID: "mend", Name: "Mended"}}
	if !l.req.Better { // everything is made once
		p = slices.Delete(p, 2, 3)
	}
	return p
}

// gamesOfChat is the folders of the games a chat has from Hydra, the newest first.
func gamesOfChat(s *Session) (out []string) {
	if s == nil {
		return nil
	}
	runs := longRunsOf(s)
	for i := len(runs) - 1; i >= 0; i-- {
		at := runs[i].Folder
		if at == "" {
			continue
		}
		tries := []string{at}
		if s.Folder != "" { // the chat's folder may have been moved since
			tries = append(tries, filepath.Join(s.Folder, filepath.Base(at)), s.Folder)
		}
		for _, dir := range tries {
			if isGame(dir) {
				if !slices.Contains(out, dir) {
					out = append(out, dir)
				}
				break
			}
		}
	}
	return out
}

var gameWhichRe = regexp.MustCompile(`(?i)(?:^|[^\pL])(?:(first|erstes?|erste[nr]?|premier|primer|primo)|(second|zweites?|zweite[nr]?|deuxième|segundo|secondo)|(third|drittes?|dritte[nr]?|troisième|tercero?|terzo)) (?:pixel )?(?:games?|spiel|jeu|juego|gioco)(?:$|[^\pL])`)

// gameOfChat is the game a message is about: the one it names, by its title or as the first or second one, else the newest.
// "" when there's none.
func gameOfChat(s *Session, message string) string {
	games := gamesOfChat(s)
	if len(games) < 2 {
		return strings.Join(games, "")
	}
	plain := func(s string) string {
		return " " + strings.Trim(pictureSlugRe.ReplaceAllString(plainLetters.Replace(strings.ToLower(s)), " "), " ") + " "
	}
	said, best, most := plain(message), "", 0
	for _, dir := range games {
		title := plain(gameText(seeFolder(dir).plan["title"], 80))
		if n := len(title); n > 4 && n > most && strings.Contains(said, title) {
			best, most = dir, n
		}
	}
	if best != "" {
		return best
	}
	if m := gameWhichRe.FindStringSubmatch(message); m != nil {
		for i := range min(3, len(games)) {
			if m[i+1] != "" {
				return games[len(games)-1-i]
			}
		}
	}
	return games[0]
}

func (l *hydraLead) aGame() hydraEnd {
	g := newGameWork(l)
	defer g.close()
	return g.run()
}

func (l *hydraLead) moreGame() hydraEnd {
	g := newGameWork(l)
	defer g.close()
	if why := g.goesOn(); why != "" {
		return hydraEnd{Why: why}
	}
	return g.run()
}

// goesOn reads the game the message is about, as it is in its folder now. Why there's none to go on with, or "".
func (g *gameWork) goesOn() (why string) {
	l := g.l
	s, err := l.app.sessions.Get(l.run)
	if err != nil {
		return "The chat is gone."
	}
	dir := gameOfChat(s, l.goal)
	if dir == "" {
		return "There's no game in this chat's folder any more."
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if g.old, err = readGame(dir); err != nil {
		return "The game as it is now can't be read: " + err.Error() + ". Nothing was added, and nothing of it was changed."
	}
	g.was, g.page = seeFolder(dir), g.old.index
	for name, v := range numbersOf(gameJSON(g.old.tune.js()), g.was.worlds) {
		g.hand[name] = v
	}
	g.old.hand = g.hand
	for _, k := range g.old.plan.keys() { // the game goes on without them, so more can be added
		kind, _ := gamePieceOf(k)
		if _, ok := g.old.pieces[k]; !ok && slices.Contains([]string{"hero", "world", "monster", "boss"}, kind) {
			g.nofile = append(g.nofile, path.Join(g.old.in, k+".js"))
		}
	}
	g.first = messageBefore(s, dir)
	home, err := filepath.EvalSymlinks(s.Folder)
	g.moves = s.Folder == "" || err != nil || !insideRoot(home, dir)
	return ""
}

// messageBefore is the message a game was made for.
func messageBefore(s *Session, dir string) string {
	real := func(p string) string {
		if at, err := filepath.EvalSymlinks(p); err == nil {
			return at
		}
		return p
	}
	for _, is := range []func(folder string) bool{
		func(folder string) bool { return real(folder) == real(dir) },
		func(folder string) bool { return filepath.Base(folder) == filepath.Base(dir) }, // the chat's folder was moved since
	} {
		for i := range s.Messages {
			if r := s.Messages[i].LongRun; r != nil && r.Folder != "" && i > 0 && is(r.Folder) {
				return s.Messages[i-1].Content
			}
		}
	}
	return ""
}

// gameWork makes a game, or more of one.
type gameWork struct {
	l      *hydraLead
	goal   string    // the message, without the /names in it
	first  string    // the one the game was made for, when there's more to add
	old    *gameLaid // the game that's there; nil: it's a new one
	moves  bool      // the chat has got another folder since: all of the game goes there, and the old one stays as it is
	asks   gameAsks  // what the message asks for
	want   gameWant  // and what the plan is to have
	plan   *gamePlan // read it with thePlan: somebody may change a name in it while the pieces are made
	planMu sync.RWMutex
	lacks  []string    // what was asked for and isn't in the plan either
	none   []string    // names that exist in other games
	blind  atomic.Bool // there's no Chrome to try anything in, or none that starts
	dir    string      // pictures and versions, until it's over
	began  time.Time

	mu    sync.Mutex
	made  map[string][]*gameMade // the versions of each piece that can be used
	again time.Time              // until when pieces are made a second and a third time
	lanes []hydraLane            // who is there, as last looked
	seen  time.Time

	doing    map[gameJob]*gameDoing // how it stands with each piece (hydra_game_grows.go)
	needed   time.Time              // since when all is there that a game needs
	early    int                    // 1: a first version was begun beside the pieces, 2: one with everything (ripe)
	growing  bool                   // one is being made
	begun    time.Time              // when that began,
	newest   map[string]*gameMade   // and what there was then
	callsOff context.CancelFunc     // calls off a newer one: soon there's a better one
	pieced   bool                   // the pieces are over

	beside  sync.WaitGroup // what goes on beside the pieces
	tries   sync.WaitGroup // pieces that are being tried: who was called off may still be at it when the pieces are over
	over    bool           // no more tries: it's being closed
	joining sync.Mutex     // one version at a time
	shown   *gameVersion   // the one in the chat
	last    string         // why the newest one isn't

	brought map[string]string // the sums of the files that were put into the chat, by their names
	was     *gameSeen         // what the folder had when it was last looked at (hydra_game_hands.go)
	page    []byte            // the page there, as somebody may have changed it
	hand    map[string]any    // the numbers somebody set, and those the game had
	kept    []string          // the copies of what was there before, and of which files one can't tell from the new ones what was in them
	keptNow bool              // the last version made one
	torn    bool              // it couldn't be brought, and not all of what was there be put back
	redone  []string
	unread  []string // and which couldn't be read at all while versions were made
	nofile  []string // the pieces of the game that's there whose files are gone

	asWas   bool        // nothing is added: what's made takes the place of what's there (hydra_game_change.go)
	wish    *gameWish   // what is to be different
	told    []string    // what became of each change, for the reply
	replans bool        // whether the plan is another one by itself: a name, something taken out,
	changes []string    // the pieces that were changed,
	tuned   []string    // and the numbers
	had     []string    // what's wrong with the game that's there, as it is now
	theirs  []gameBroke // what breaks in it that isn't ours
}

// gameMade is a version of a piece.
type gameMade struct {
	gameTried
	key, js string
	try     int
	at      string // its picture
}

// gameVersion is a game that was joined, played and put into the chat.
type gameVersion struct {
	rank   int
	plan   *gamePlan
	pieces gamePieces
	made   map[string]*gameMade // which of the pieces were made for it
	played *gamePlayed          // nil: nobody could play it
	brief  bool                 // it was only looked at shortly, after Stop
}

func newGameWork(l *hydraLead) *gameWork {
	g := &gameWork{l: l, goal: l.goal, made: map[string][]*gameMade{}, brought: map[string]string{}, hand: map[string]any{}, began: time.Now()}
	g.blind.Store(chromePath() == "")
	if l.app != nil && l.app.skills != nil {
		g.goal = withoutCallsOf(l.goal, l.app.skills.List())
	}
	g.dir, _ = os.MkdirTemp("", "chimera-game-*")
	return g
}

// withoutCallsOf is a message without the skills it calls: its steps would call them again.
func withoutCallsOf(text string, list []Skill) string {
	if called := calledIn(text, list); len(called) > 0 {
		return strings.TrimSpace(withoutCalls(text, called))
	}
	return text
}

// close waits until every hidden Chrome is closed.
func (g *gameWork) close() {
	g.beside.Wait()
	g.mu.Lock()
	g.over = true
	g.mu.Unlock()
	g.tries.Wait()
	if g.dir != "" {
		_ = os.RemoveAll(g.dir)
	}
}

// run is the whole of it.
func (g *gameWork) run() hydraEnd {
	l := g.l
	if g.old != nil {
		g.asks = readAsks(g.goal, true)
		if g.want = moreWant(g.asks, g.old.plan, g.rate(), l.req.Better); g.want.nothing() {
			return hydraEnd{Why: "There's no room in the game for more of that: it has all there can be."}
		}
		if !g.moves { // what's new goes where the game is
			_ = l.app.changeRun(l.run, func(r *LongRun, _ *SessionMessage) error { r.Folder = g.old.from; return nil })
		}
	} else {
		g.asks = readAsks(g.goal, false)
		g.want = firstWant(g.asks, g.rate(), l.req.Better)
	}
	if why := g.cannotWrite(); why != "" {
		return hydraEnd{Why: why}
	}
	if g.old == nil && !g.blind.Load() { // one that's there and doesn't start is known before anybody waits for it with a piece
		t, err := gameTabIn(l.ctx, g.dir, true)
		if err == nil {
			t.close()
		}
		g.cannotTry(err)
	}
	if why := g.opensNow(); why != "" {
		return hydraEnd{Why: why}
	}
	if err := g.makePlan(); err != nil {
		return g.end(err)
	}
	if g.old == nil {
		l.named(g.thePlan().Title)
	} else {
		l.named(g.thePlan().Title + ", more of it")
	}
	g.makePieces()
	g.mu.Lock()
	if g.callsOff != nil && !l.req.Better { // the version with everything comes now
		g.callsOff()
	}
	g.mu.Unlock()
	g.beside.Wait()
	if !l.stopped() && l.req.Better {
		g.pick()
	}
	if !l.stopped() {
		l.phase("play", 0, "")
		g.join(2, "A version with everything in it")
		l.phaseOver("play")
	}
	if !l.stopped() {
		g.mend()
	}
	return g.end(nil)
}

// opensNow opens the game that's there before anything is added: what's wrong with it now isn't the new pieces' fault, and to
// one that doesn't even begin nothing is added.
func (g *gameWork) opensNow() (why string) {
	if g.old == nil || g.blind.Load() {
		return ""
	}
	g.l.phase("plan", 0, "The game is tried as it is now")
	faults, err := g.opens(g.l.ctx, g.old)
	if err != nil && !errors.Is(err, errNoStart) {
		faults, err = g.opens(g.l.ctx, g.old) // (a Chrome that was ended, or a computer that was too busy)
	}
	switch {
	case g.l.stopped(), g.cannotTry(err):
		return ""
	case err != nil:
		return "The game doesn't begin as it is now: " + strings.TrimPrefix(err.Error(), "it ") + ". Nothing was added, and nothing of it was changed."
	}
	g.had = faults
	if i := slices.IndexFunc(faults, func(f string) bool {
		return strings.HasSuffix(f, gameNoBegin) || strings.HasSuffix(f, gameShowsNothing)
	}); i >= 0 {
		if k := slices.IndexFunc(faults, func(f string) bool { return strings.Contains(f, ".js") }); k >= 0 {
			i = k // that says more
		}
		_, says, _ := strings.Cut(faults[i], ": ")
		return "The game doesn't begin as it is now: " + says + ". Nothing was added, and nothing of it was changed."
	}
	return ""
}

// ---------- who is there, and how long things take ----------

// there is the computers that take work now. Asked many times a second it looks every two seconds.
func (g *gameWork) there() []hydraLane {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.seen) > hydraLook {
		g.lanes, g.seen = g.l.lanes(), time.Now()
	}
	return g.lanes
}

const gameSpeedUnknown = 25 // tokens a second, for a model nobody has timed

// laneSpeed is about how many tokens a second a lane writes while the others of its computer write too: four answers at
// once come to two and a half times one.
func laneSpeed(on hydraLane, lanes []hydraLane) float64 {
	n := 0
	for _, o := range lanes {
		if o.device == on.device && o.here == on.here {
			n++
		}
	}
	n = max(n, 1)
	speed := on.speed
	if speed <= 0 {
		speed = gameSpeedUnknown
	}
	return speed * (1 + .5*float64(n-1)) / float64(n)
}

// rate is how many tokens a second all of them write together, with the waiting there is between two answers.
func (g *gameWork) rate() float64 {
	lanes, sum := g.there(), 0.0
	for _, on := range lanes {
		sum += laneSpeed(on, lanes)
	}
	return max(.65*sum, 5)
}

// slow is whether a lane is much slower than the quickest: what's large goes to the others as long as one is there.
func (g *gameWork) slow(on hydraLane) bool {
	best := 0.0
	lanes := g.there()
	for _, o := range lanes {
		best = max(best, laneSpeed(o, lanes))
	}
	return laneSpeed(on, lanes) < .5*best
}

// most is how long an answer of usually so many tokens may take there. It's only for one that hangs: a world has had 10,000
// tokens, a computer may have something else to do, and what's merely slow is done over by another one (hydra_share.go).
func (g *gameWork) most(on hydraLane, tokens float64) time.Duration {
	return min(max(time.Duration(4*tokens/laneSpeed(on, g.there()))*time.Second, hydraMost), 45*time.Minute)
}

// longest is about how long the slowest that's there takes for so many tokens.
func (g *gameWork) longest(tokens float64) time.Duration {
	least := 0.0
	lanes := g.there()
	for _, on := range lanes {
		if s := laneSpeed(on, lanes); !g.slow(on) && (least == 0 || s < least) {
			least = s
		}
	}
	if least == 0 {
		least = gameSpeedUnknown
	}
	return time.Duration(tokens/least) * time.Second
}

// gameUntil is a time from now, not shorter and not longer than that.
func gameUntil(d, least, most time.Duration) time.Time {
	return time.Now().Add(min(max(d, least), most))
}

// ---------- the plan ----------

// gameDraft is one plan.
type gameDraft struct {
	plan   *gamePlan
	faults []gameFault
	raw    map[string]any
	right  bool // nothing is wrong with it that matters
}

// How long the others may go on writing once one plan is right: this share of what that one took, within these bounds. A
// third plan is seldom the best by so much that everybody should wait for it: on Dec 29 2026 it was four minutes.
const gameGrace = .4

var gameGraceLeast, gameGraceMost = 10 * time.Second, 45 * time.Second // vars for tests

const gameNoneOfThese = `it can get more worlds, monsters, weapons, bosses, things to pick up and a shop, and it isn't clear which of these you want. Say how many of what, as in "two more worlds". What's in it already can be changed as well, as in "make the hero's coat red"`

// makePlan has several plans made and the best one picked.
func (g *gameWork) makePlan() error {
	l, lanes := g.l, g.there()
	if len(lanes) == 0 {
		return errors.New("no computer is there for it")
	}
	n := min(3, len(lanes))
	l.phase("plan", 0, map[bool]string{true: "The plan is being written", false: upperFirst(numberWord(n)) + " plans are being written, then the best one is taken"}[n == 1])
	defer l.phaseOver("plan")
	if g.names(); l.stopped() {
		return l.ctx.Err()
	}
	switch { // now that somebody else has read it as well
	case g.old == nil:
	case g.want.nothing():
		return errors.New("there's no room in it for more of that: it has all there can be")
	case g.asks.other != "" && g.asks.beside(g.old.plan).nothing(): // a double jump, and nothing there can be more of
		return errors.New(gameNoneOfThese)
	}
	ways := slices.Clone(gameWays)
	rand.Shuffle(len(ways), func(i, j int) { ways[i], ways[j] = ways[j], ways[i] })
	enough, stop := context.WithCancel(l.ctx)
	defer stop()
	var mu sync.Mutex
	half := make([]*gameDraft, n) // the best of each so far: one that's nearly finished when the time is up counts too
	who, began, failed := planners(lanes, n), time.Now(), make([]bool, n)
	came := func(i int, d *gameDraft) {
		mu.Lock()
		defer mu.Unlock()
		if half[i] != nil && (half[i].right && !d.right || half[i].right == d.right && len(d.faults) >= len(half[i].faults)) || enough.Err() != nil {
			return
		}
		half[i] = d
		right := 0
		for _, x := range half {
			if x != nil && x.right {
				right++
			}
		}
		switch need := map[bool]int{true: n, false: min(2, n)}[l.req.Better]; {
		case !d.right:
		case right >= need:
			stop()
		case right == 1:
			rest := "The others get a moment more, and the best one is taken"
			if n == 2 {
				rest = "The other one gets a moment more, and the better one is taken"
			}
			l.phase("plan", 0, fmt.Sprintf("One of %s plans is there: %s. %s", numberWord(n), planSays(d.plan, nil), rest))
			grace := time.Duration(gameGrace * float64(time.Since(began)))
			if l.req.Better {
				grace *= 3
			}
			time.AfterFunc(min(max(grace, gameGraceLeast), gameGraceMost), stop)
		}
	}
	var jobs []hydraJob[bool]
	for i := range n {
		jobs = append(jobs, hydraJob[bool]{Key: fmt.Sprint(i),
			Fit: func(on hydraLane) bool { // three heads are better than one three times, as long as they're there
				mine := func(o hydraLane) bool { return o.device == who[i].device && o.here == who[i].here }
				mu.Lock()
				not := failed[i]
				mu.Unlock()
				return not || mine(on) || !slices.ContainsFunc(g.there(), mine) || time.Since(began) > g.longest(5000)
			},
			Do: func(job context.Context, on hydraLane) (bool, error) {
				ctx, over := context.WithCancel(job)
				defer over()
				defer context.AfterFunc(enough, over)()
				err := g.draft(ctx, on, i, ways[i%len(ways)], func(d *gameDraft) { came(i, d) })
				if enough.Err() != nil {
					return true, nil // there's enough to pick from
				}
				if err != nil {
					mu.Lock()
					failed[i] = true
					mu.Unlock()
				}
				return true, err
			}})
	}
	hydraShare(l, hydraPool{Enough: .6, Late: 1.5, Until: gameUntil(3*g.longest(9000), 5*time.Minute, 40*time.Minute)}, jobs)
	stop()
	var drafts, right []*gameDraft
	mu.Lock()
	for _, d := range half {
		if d != nil {
			if p := d.plan.settled(g.want, d.faults); p != nil {
				d = &gameDraft{plan: p, faults: d.faults, right: d.right}
				if drafts = append(drafts, d); d.right {
					right = append(right, d)
				}
			}
		}
	}
	mu.Unlock()
	if l.stopped() {
		return l.ctx.Err()
	}
	if len(right) > 0 { // one that a program had to mend is only taken when there's no other
		drafts = right
	}
	if len(drafts) == 0 {
		return errors.New("no plan came that a game can be made of")
	}
	if len(drafts) > 1 {
		var names []string
		for _, d := range drafts {
			if s := d.plan.Title; g.old == nil && !slices.Contains(names, s) {
				names = append(names, s)
			}
		}
		says := upperFirst(numberWord(len(drafts))) + " plans are there and are compared"
		if len(names) > 1 {
			says += ": " + andList(names)
		}
		l.phase("plan", 0, says)
	}
	g.plan = g.vote(drafts)
	g.lacks = g.thePlan().lacks(g.want, g.oldPlan())
	l.phase("plan", 0, g.thePlan().newest())
	return nil
}

// planners are who plans: the quickest of the computers with the biggest model, each another one where there are enough.
func planners(lanes []hydraLane, n int) (who []hydraLane) {
	list := slices.Clone(lanes)
	slices.SortStableFunc(list, func(a, b hydraLane) int {
		if a.seat != b.seat {
			return a.seat - b.seat
		}
		return int(1000*(b.params+min(b.speed, 900)/1000)) - int(1000*(a.params+min(a.speed, 900)/1000))
	})
	return list[:min(n, len(list))]
}

// gameHeard is what a model said about the message: what exists by the names in it, and, where a program couldn't read it,
// how much it asks for.
type gameHeard struct {
	names []string
	asks  gameAsks
}

// names asks what exists already by the name the message gives: a program can't know, and a plan is refused with one of them.
// Of a message with numbers it couldn't read, in another language or in words of its own, it asks how many those are too.
func (g *gameWork) names() {
	n := min(2, len(g.there()))
	var jobs []hydraJob[gameHeard]
	ask := g.goal
	if g.first != "" {
		ask = g.first + "\n" + g.goal
	}
	words := fmt.Sprintf(gameNamesWords, ask, "", "")
	if g.asks.open {
		words = fmt.Sprintf(gameNamesWords, ask, fmt.Sprintf(gameCountWords, map[bool]string{true: "The last line", false: "It"}[g.first != ""]), gameCountForm)
	}
	if g.old == nil && g.l.before != "" { // it may have been named earlier in the chat
		words = g.l.before + "\n" + words
	}
	fit := g.quickFirst()
	for i := range n {
		jobs = append(jobs, hydraJob[gameHeard]{Key: fmt.Sprint(i), Fit: fit, Do: func(ctx context.Context, on hydraLane) (h gameHeard, err error) {
			said, err := g.l.send(ctx, on, hydraPrompt{Phase: "plan", Title: "What there is by that name", Doing: "thinking", Words: words, Most: 2 * time.Minute})
			if err != nil {
				return h, err
			}
			raw := gameJSON(said.Text)
			if raw == nil {
				return h, errors.New("that can't be read")
			}
			for _, v := range append(gameList(raw["names"]), raw["named"]) {
				if s := gameText(v, 60); len(s) > 2 && len(s) < 50 {
					h.names = append(h.names, s)
				}
			}
			h.asks = gameCountsOf(raw["asks for"])
			g.l.says(said.Chat, map[bool]string{true: "nothing", false: countOf(len(h.names), "name", "names")}[len(h.names) == 0])
			return h, nil
		}})
	}
	var all []string
	var asks []gameAsks
	for _, h := range hydraShare(g.l, hydraPool{Tries: 1, Enough: .5, Late: 1, Until: gameUntil(g.longest(2500), 40*time.Second, 4*time.Minute)}, jobs) {
		for _, s := range h.names {
			if !slices.Contains(all, s) {
				all = append(all, s)
			}
		}
		asks = append(asks, h.asks)
	}
	slices.Sort(all)
	g.none = all
	if g.asks.open && g.asks.heard(asks) {
		log.Printf("hydra: the message asks for %s", g.asks.inWords())
		if g.old != nil {
			g.want = moreWant(g.asks, g.old.plan, g.rate(), g.l.req.Better)
		} else {
			g.want = firstWant(g.asks, g.rate(), g.l.req.Better)
		}
	}
}

// quick is whether a lane isn't much slower than the quickest: for a short question it isn't worth waiting for one that is.
func (g *gameWork) quick(on hydraLane) bool { return !g.slow(on) }

// quickFirst is quick for a while. After that the slower ones may too: the quick ones have something else to do.
func (g *gameWork) quickFirst() func(on hydraLane) bool {
	at := time.Now()
	return func(on hydraLane) bool { return g.quick(on) || time.Since(at) > gameQuickOnly }
}

const gameQuickOnly = 12 * time.Second

// draft has one plan made, and only its faulty parts sent back. Each that's better than the one before is told.
func (g *gameWork) draft(ctx context.Context, on hydraLane, i int, way string, better func(*gameDraft)) error {
	ask := ""
	if g.old == nil {
		ask = gamePlanAsk(g.goal, g.l.lately, g.none, g.want, way)
	} else {
		ask = gameMoreAsk(g.first, g.goal, g.old.plan, g.none, g.want, way)
	}
	q := hydraPrompt{Phase: "plan", Title: "Plan " + string(rune('A'+i)), Doing: "thinking", Words: ask, Most: g.most(on, 4000)}
	said, err := g.l.send(ctx, on, q)
	var best *gameDraft
	var parts []string // that were asked for again
	for k := 0; ; k++ {
		if err != nil && strings.TrimSpace(said.Text) == "" { // called off, or its computer went away: that's no plan that can't be read
			break
		}
		raw := gameJSONOf(said.Text, parts)
		unread := raw == nil && best != nil // then its old faults are still the ones to mend
		if !unread {
			if best != nil { // the parts that were asked for again, in the place of the old ones
				whole := maps.Clone(best.raw)
				maps.Copy(whole, raw)
				raw = whole
			}
			p, faults := readGamePlan(raw, g.want, g.oldPlan(), g.none)
			d := &gameDraft{plan: p, faults: faults, raw: raw}
			d.right = p != nil && !slices.ContainsFunc(faults, func(f gameFault) bool { return !f.small || k == 0 }) // the small ones are sent back once
			if p != nil && (best == nil || d.right && !best.right || len(faults) < len(best.faults)) {
				if best != nil {
					d.faults = stillSo(faults, best.faults)
				}
				best = d
				better(best)
			} else if best != nil {
				best.faults = stillSo(best.faults, best.faults)
			}
			g.l.says(said.Chat, planSays(p, faults))
		}
		if best != nil && best.right || k == 3 || err != nil {
			break
		}
		q.Chat, q.Words = said.Chat, fmt.Sprintf(gameWholeAgain, gameNoJSON()[0].text)
		if best != nil {
			parts = nil
			for _, f := range best.faults {
				if !slices.Contains(parts, f.part) {
					parts = append(parts, f.part)
				}
			}
			q.Words = fmt.Sprintf(gamePartsWords, faultLines(best.faults, 12), gameQuoted(parts))
			if unread {
				q.Words = gameUnread + q.Words
			}
		}
		said, err = g.l.send(ctx, on, q)
	}
	if best != nil {
		return nil // what's left of its faults a program puts right (settled)
	}
	if err == nil {
		err = errors.New("it can't be read")
	}
	return err
}

// stillSo marks the faults that were there before: said the same way twice, they came back the same way too.
func stillSo(now, before []gameFault) (out []gameFault) {
	for _, f := range now {
		if !strings.HasPrefix(f.text, gameStill) && slices.ContainsFunc(before, func(o gameFault) bool { return o.key == f.key }) {
			f.text = gameStill + f.text
		}
		out = append(out, f)
	}
	return out
}

const gameStill = "Still so: "

func (g *gameWork) oldPlan() *gamePlan {
	if g.old == nil {
		return nil
	}
	return g.old.plan
}

// planSays is what came of a plan, for its row.
func planSays(p *gamePlan, faults []gameFault) string {
	if p == nil {
		return "can't be read"
	}
	var out []string
	count := func(n int, one, many string) {
		if n > 0 {
			out = append(out, countOf(n, one, many))
		}
	}
	worlds, monsters, weapons, bosses, wares := p.counts(true)
	count(worlds, "world", "worlds")
	count(monsters, "monster", "monsters")
	if worlds+monsters == 0 {
		count(weapons, "weapon", "weapons")
		count(bosses, "boss", "bosses")
		count(wares, "thing to buy", "things to buy")
	}
	count(len(faults), "fault left", "faults left")
	return strings.Join(out, ", ")
}

// counts is how much there is of everything, or only of what's new.
func (p *gamePlan) counts(onlyNew bool) (worlds, monsters, weapons, bosses, wares int) {
	add := func(n *int, isNew bool) {
		if isNew || !onlyNew {
			*n++
		}
	}
	for _, x := range p.Worlds {
		add(&worlds, x.isNew)
	}
	for _, x := range p.Monsters {
		add(&monsters, x.isNew)
	}
	for _, x := range p.Weapons {
		add(&weapons, x.isNew)
	}
	for _, x := range p.allBosses() {
		add(&bosses, x.isNew)
	}
	for _, x := range p.Wares {
		add(&wares, x.isNew)
	}
	return
}

// vote takes the best plan: each pair is compared twice, the other way round the second time, and only what's said both
// times counts. One with a name of an existing game is out as long as there's another.
func (g *gameWork) vote(drafts []*gameDraft) *gamePlan {
	own := slices.DeleteFunc(slices.Clone(drafts), func(d *gameDraft) bool {
		return slices.ContainsFunc(d.faults, func(f gameFault) bool {
			return strings.HasPrefix(f.key, "copied") || strings.HasPrefix(f.key, "there")
		})
	})
	if len(own) > 0 {
		drafts = own
	}
	if len(drafts) == 1 {
		return drafts[0].plan
	}
	var pairs []gamePair
	for a := range drafts {
		for b := a + 1; b < len(drafts); b++ {
			pairs = append(pairs, gamePair{"plan", a, b})
		}
	}
	more := g.old != nil
	points := g.prefer("plan", pairs, g.quickFirst(), 90*time.Second, func(p gamePair, a, b int) hydraPrompt {
		one, two := drafts[a].plan.toCompare(more), drafts[b].plan.toCompare(more)
		words := fmt.Sprintf(gameVoteWords, g.goal, one, two)
		if more {
			words = fmt.Sprintf(gameMoreVoteWords, g.goal, g.old.plan.inWords(), one, two)
		}
		return hydraPrompt{Title: "Which plan is better", Words: words}
	})
	best := 0
	for i, d := range drafts {
		if n, m := points["plan"][i], points["plan"][best]; n > m || n == m && len(d.faults) < len(drafts[best].faults) {
			best = i
		}
	}
	return drafts[best].plan
}

// ---------- pairs ----------

type gamePair struct {
	what string
	a, b int
}

var gameBetterRe = regexp.MustCompile(`(?i)better"?\s*[:=]\s*"?\s*(?:number\s*|plan\s*)?([12])`)

// prefer shows two things at a time to whoever is free and fits, and gives a point to the one that's called better in
// both orders: of the pairs of Dec 29 2026 six in ten were.
func (g *gameWork) prefer(phase string, pairs []gamePair, fit func(hydraLane) bool, least time.Duration, ask func(p gamePair, a, b int) hydraPrompt) map[string]map[int]int {
	var jobs []hydraJob[int]
	for i, p := range pairs {
		for turn := range 2 {
			a, b := p.a, p.b
			if turn == 1 {
				a, b = b, a
			}
			jobs = append(jobs, hydraJob[int]{Key: fmt.Sprint(i, turn), Fit: fit, Do: func(ctx context.Context, on hydraLane) (int, error) {
				q := ask(p, a, b)
				q.Phase, q.Doing, q.Most = phase, "reading", min(g.most(on, 300), 4*time.Minute)
				said, err := g.l.send(ctx, on, q)
				if err != nil {
					return 0, err
				}
				m := gameBetterRe.FindStringSubmatch(said.Text)
				if m == nil {
					return 0, errors.New("it doesn't say which")
				}
				g.l.says(said.Chat, map[string]string{"1": "the first", "2": "the second"}[m[1]])
				if m[1] == "1" {
					return a, nil
				}
				return b, nil
			}})
		}
	}
	said := hydraShare(g.l, hydraPool{Tries: 2, Enough: .9, Until: gameUntil(time.Duration(float64(len(jobs))*400/g.rate())*time.Second+g.longest(3000), least, 15*time.Minute)}, jobs)
	points := map[string]map[int]int{}
	for i, p := range pairs {
		if points[p.what] == nil {
			points[p.what] = map[int]int{}
		}
		one, ok1 := said[fmt.Sprint(i, 0)]
		two, ok2 := said[fmt.Sprint(i, 1)]
		if ok1 && ok2 && one == two {
			points[p.what][one]++
		}
	}
	return points
}

// ---------- the pieces ----------

// newKeys is the pieces to make, the ones a first version needs before the others.
func (g *gameWork) newKeys() []string {
	p := g.thePlan()
	var early, late []string
	add := func(first bool, key string) {
		if first {
			early = append(early, key)
		} else {
			late = append(late, key)
		}
	}
	var worlds []string
	for _, w := range p.Worlds {
		if w.isNew {
			worlds = append(worlds, w.ID)
		}
	}
	at := worlds[:min(2, len(worlds))] // the first worlds, and who lives there
	if p.Hero.isNew {
		add(true, "hero")
	}
	for _, w := range worlds {
		add(slices.Contains(at, w), "world-"+w)
	}
	for i, w := range p.Weapons {
		if w.isNew {
			add(i == 0, "weapon-"+w.ID)
		}
	}
	n := 0
	for _, m := range p.Monsters {
		if m.isNew {
			lives := slices.ContainsFunc(m.Worlds, func(w string) bool { return slices.Contains(at, w) })
			if lives {
				n++
			}
			add(lives && n <= 4, "monster-"+m.ID)
		}
	}
	for _, b := range p.allBosses() {
		if b.isNew {
			add(false, "boss-"+b.ID)
		}
	}
	if p.Shop != nil && p.Shop.isNew {
		late = append(late, "coin", "shop")
	}
	for _, x := range p.Pickups {
		if x.isNew {
			late = append(late, "pickup-"+x.ID)
		}
	}
	for _, x := range p.Wares {
		if x.isNew {
			late = append(late, "ware-"+x.ID)
		}
	}
	for _, w := range worlds {
		late = append(late, "music-"+w)
	}
	if p.Shop != nil && p.Shop.isNew {
		late = append(late, "music-shop")
	}
	if g.old == nil || g.old.pieces["music-boss"].file == nil {
		if slices.ContainsFunc(p.allBosses(), func(b *gameBoss) bool { return b.isNew }) {
			late = append(late, "music-boss")
		}
	}
	if g.old == nil {
		late = append(late, "effects")
	}
	return append(early, late...)
}

// gameTwice is how often a kind is made with Keep improving: what one sees most three times.
var gameTwice = map[string]int{"hero": 3, "world": 3, "boss": 3, "monster": 2, "shop": 2}

type gameJob struct {
	key string
	try int
}

// makePieces has all pieces made, the first version of each before the second of any.
func (g *gameWork) makePieces() {
	keys := g.newKeys()
	var list []gameJob
	for try := 1; try <= 3; try++ {
		for _, k := range keys {
			kind, _ := gamePieceOf(k)
			if try == 1 || g.l.req.Better && !g.blind.Load() && try <= gameTwice[kind] {
				list = append(list, gameJob{k, try})
			}
		}
	}
	cost, doing := 0.0, map[gameJob]*gameDoing{}
	for _, j := range list {
		kind, _ := gamePieceOf(j.key)
		cost += gameTokens[kind]
		doing[j] = &gameDoing{title: g.stepOf(j), since: time.Now()}
	}
	g.l.phase("pieces", len(list), withClicks(g.thePlan().newest()))
	defer g.l.phaseOver("pieces")
	takes := time.Duration(cost/g.rate()) * time.Second
	// The limit is for the case that nothing goes on any more. What's made again is over when the time is that was reckoned.
	g.again = gameUntil(takes*3/2, 10*time.Minute, 2*time.Hour)
	g.mu.Lock()
	g.doing = doing
	g.mu.Unlock()
	ctx, over := context.WithCancel(g.l.ctx)
	defer over()
	go func() {
		defer hydraNet("the look after a game's pieces", nil)
		g.watches(ctx, over)
	}()
	g.make(ctx, gameUntil(4*takes+3*g.longest(9000), 15*time.Minute, 8*time.Hour), list)
	g.mu.Lock()
	g.pieced = true
	g.mu.Unlock()
}

// make has whoever is free make the next, until enough is done. What's large goes to the quicker ones while one of them is
// there, and a second one of something comes after the first ones of all.
func (g *gameWork) make(enough context.Context, until time.Time, list []gameJob) {
	var jobs []hydraJob[*gameMade]
	for _, j := range list {
		kind, _ := gamePieceOf(j.key)
		large := slices.Contains([]string{"hero", "world", "boss", "shop"}, kind)
		jobs = append(jobs, hydraJob[*gameMade]{Key: fmt.Sprint(j.key, " ", j.try),
			Fit: func(on hydraLane) bool {
				return (!large || !g.slow(on) || g.wasStuck(j)) && (j.try == 1 || !g.firstsWait())
			},
			Do: func(ctx context.Context, on hydraLane) (*gameMade, error) {
				return g.noted(ctx, j, func() (*gameMade, error) {
					if j.try > 1 { // there's one of it: this is only for a better one
						if time.Now().After(g.again) {
							return nil, nil
						}
						var over context.CancelFunc
						ctx, over = context.WithDeadline(ctx, g.again.Add(g.longest(6000)))
						defer over()
					}
					return g.piece(ctx, on, "pieces", j, until)
				})
			},
			Done: func(m *gameMade) {
				if m != nil {
					g.keep(m)
					g.ripe()
				}
			}})
	}
	hydraShare(g.l, hydraPool{Until: until, Over: enough}, jobs)
}

func (g *gameWork) keep(m *gameMade) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.made[m.key] = append(g.made[m.key], m)
}

// best is the pieces of the next version: of each the one with the fewest faults, the first of those. A piece that was
// picked or mended is alone there.
func (g *gameWork) best() map[string]*gameMade {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := map[string]*gameMade{}
	for key, all := range g.made {
		for _, m := range all {
			if b := out[key]; b == nil || len(m.faults) < len(b.faults) || len(m.faults) == len(b.faults) && m.try < b.try {
				out[key] = m
			}
		}
	}
	return out
}

// worlds is the worlds there are by now, for whoever is tried in front of them.
func (g *gameWork) worlds() gamePieces {
	out := gamePieces{}
	if g.old != nil {
		for k, c := range g.old.pieces {
			if strings.HasPrefix(k, "world-") {
				out[k] = c
			}
		}
	}
	for k, m := range g.best() {
		if strings.HasPrefix(k, "world-") {
			out[k] = gameCode{js: m.js}
		}
	}
	return out
}

// stepOf is what a piece's step is called.
func (g *gameWork) stepOf(j gameJob) string {
	title := g.thePlan().titleOf(j.key)
	if j.try > 1 {
		title += fmt.Sprintf(" (%d)", j.try)
	}
	return title
}

// piece is one computer's work on one piece: it writes it, a program tries it, and what that found goes back, three times
// at most.
func (g *gameWork) piece(ctx context.Context, on hydraLane, phase string, j gameJob, until time.Time) (best *gameMade, err error) {
	kind, _ := gamePieceOf(j.key)
	title := g.stepOf(j)
	if phase == "mend" {
		title = g.thePlan().titleOf(j.key)
	}
	q := hydraPrompt{Phase: phase, Title: title, Doing: "writing", Words: g.thePlan().brief(j.key, j.try), Most: g.most(on, 4000)}
	look := 2
	if kind == "music" || kind == "effects" {
		look = 0
	} else if g.l.req.Better && gameTwice[kind] > 1 { // two of them will be compared
		look = 3
	}
	said, err := g.l.send(ctx, on, q)
	if err != nil {
		return nil, err
	}
	g.spoke(j)
	defer func() {
		if best != nil && best.at != "" {
			g.shows(said.Chat, g.thePlan().titleOf(j.key), best.at)
		}
	}()
	drowned := false
	var was []gameFault // of the version before
	for k := 0; ; k++ {
		m := g.tried(ctx, j, gameCodeOf(said.Text), look)
		if m.err != nil && ctx.Err() != nil {
			break
		}
		if best == nil || betterTry(best.gameTried, m.gameTried) {
			best = m
		}
		g.l.says(said.Chat, best.says(k))
		only := len(best.faults) == 1 && best.faults[0].key == "drowns" // the frame puts a light line around it
		if len(best.faults) == 0 || only && drowned || k == 3 || time.Until(until) < 40*time.Second {
			break
		}
		drowned = only
		q.Chat, q.Words = said.Chat, fmt.Sprintf(gameBack, firstOf(faultLines(gameStillSo(m.faults, was), 6), "- It got no better."))
		was = m.faults
		if said, err = g.l.send(ctx, on, q); err != nil {
			break
		}
	}
	switch {
	case best != nil && usable(best.gameTried):
		return best, nil
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case best != nil && len(best.faults) > 0:
		return nil, errors.New(strings.Join(faultKeys(best.faults), ", "))
	case err != nil:
		return nil, err
	}
	return nil, errors.New("nothing came of it")
}

// gameStillSo marks the faults that the last answer was to mend and didn't.
func gameStillSo(now, was []gameFault) (out []gameFault) {
	for _, f := range now {
		if slices.ContainsFunc(was, func(o gameFault) bool { return o.key == f.key }) {
			f.text = "Still so, what was changed didn't help: " + f.text
		}
		out = append(out, f)
	}
	return out
}

// shows puts a picture of a piece under the answer that made it: whoever opens its row sees it, before there's a game.
func (g *gameWork) shows(chat, title, file string) {
	b, err := os.ReadFile(file)
	if err != nil || g.l.app == nil {
		return
	}
	s, err := g.l.app.sessions.Get(chat)
	if err != nil || len(s.Messages) == 0 {
		return
	}
	f, err := g.l.app.sessions.SaveFile(chat, folderNameFrom(title)+".jpg", "image/jpeg", b)
	if err != nil {
		return
	}
	_, _ = g.l.app.sessions.Edit(chat, func(s *Session) {
		if m := &s.Messages[len(s.Messages)-1]; m.Role == "assistant" {
			m.Files = append(m.Files, f)
		}
	})
}

// tried tries a version. Without a Chrome, or when none comes up, it's looked at as text only.
func (g *gameWork) tried(ctx context.Context, j gameJob, js string, look int) *gameMade {
	m := &gameMade{key: j.key, js: js, try: j.try}
	if g.blind.Load() {
		m.gameTried = readPiece(g.thePlan(), j.key, js)
		return m
	}
	g.mu.Lock()
	if g.over {
		g.mu.Unlock()
		m.err = context.Canceled
		return m
	}
	g.tries.Add(1)
	g.mu.Unlock()
	defer g.tries.Done()
	m.gameTried = tryPiece(ctx, g.thePlan(), j.key, js, g.worlds(), look)
	if m.err != nil && ctx.Err() == nil { // no Chrome came up any more. (A piece that doesn't answer is none that can be used: tryPiece)
		log.Printf("hydra: %s couldn't be tried: %v", j.key, m.err)
		m.gameTried = readPiece(g.thePlan(), j.key, js)
	}
	if len(m.picture) > 0 {
		if at := filepath.Join(g.dir, fmt.Sprintf("%s-%d-%s.jpg", j.key, j.try, randomID(4))); os.WriteFile(at, m.picture, 0o600) == nil {
			m.at = at
		}
		m.picture = nil
	}
	return m
}

// says is what came of a piece, for its row. again is how often it went back.
func (m *gameMade) says(again int) string {
	if !usable(m.gameTried) {
		if len(m.faults) == 0 {
			return "couldn't be tried"
		}
		return "can't be used yet: " + m.faults[0].plain()
	}
	s := map[bool]string{true: "couldn't be tried", false: "works"}[m.read]
	if again > 2 {
		s += fmt.Sprintf(", sent back %d times", again)
	} else if again > 0 {
		s += ", " + map[int]string{1: "sent back once", 2: "sent back twice"}[again]
	}
	if n := len(m.faults); n > 0 {
		s += ", " + countOf(n, "fault left", "faults left") + ": " + m.faults[0].plain()
	}
	return s
}

// plain is a fault in the person's words.
func (f gameFault) plain() string {
	kind, what, _ := strings.Cut(f.key, " ")
	if s := map[string]string{"no": "there's no code in the answer", "breaks": "it breaks", "hangs": "it never comes to an end", "forbidden": "it does what only the frame may", "sample": "it's a copy of the example",
		"none": "it never appears", "silent": "it never shoots", "harmless": "it never hits anything", "does": "it doesn't do what it should", "moves": "it moves otherwise than planned", "attacks": "it attacks otherwise than planned",
		"shoots": "it shoots otherwise than planned", "drowns": "it's hard to see in its world", "unfair": "it hits too often", "large": "it's too large to jump over", "dark": "it's too dark", "plain": "it has few details",
		"still": "it hardly moves", "too": "it shoots too often", "unpainted": "a part of it isn't painted", "slow": "it takes too much work", "away": "it can't be hit for long", "quiet": "it does nothing for long", "near": "it comes too near"}[kind]; s != "" {
		return s
	}
	switch {
	case kind == "lacks" && what != "":
		return "the picture “" + what + "” is missing"
	case what != "" && slices.Contains([]string{"picture", "small", "cut", "size"}, kind):
		return map[string]string{"picture": "a picture can't be drawn", "small": "a picture is too small", "cut": "a picture is cut off", "size": "a picture has the wrong size"}[kind]
	}
	return kind
}

// readPiece looks at a piece without trying it: is there code, does it make what it should, does it leave the page alone.
func readPiece(p *gamePlan, key, js string) (r gameTried) {
	kind, id := gamePieceOf(key)
	t := &gameTrial{plan: p, key: key, kind: kind, id: id, js: js, lines: strings.Split(js, "\n")}
	switch {
	case js == "":
		t.bad("no code", 0, "There is no complete code block with %s(…) in the answer. It was missing or cut off.", kind)
		return gameTried{faults: t.faults}
	case !regexp.MustCompile(`\b` + kind + `\s*\(`).MatchString(js):
		t.bad("no call", 0, "It never calls %s", gameCall(kind, id))
	case alikeSample(js, kind) > .45:
		t.bad("sample", 0, "It repeats the sample. The sample only shows the form: make the piece that was asked for.")
	}
	t.forbidden()
	return gameTried{faults: t.faults, stage: 2, read: true}
}

// ---------- the better of several ----------

// pick has models that see compare the pieces made several times, in pairs of pictures.
func (g *gameWork) pick() {
	several := map[string][]*gameMade{}
	var pairs []gamePair
	g.mu.Lock()
	for key, all := range g.made {
		least := len(all[0].faults)
		for _, m := range all {
			least = min(least, len(m.faults))
		}
		ok := slices.DeleteFunc(slices.Clone(all), func(m *gameMade) bool { return m.at == "" || least == 0 && len(m.faults) > 0 })
		if len(ok) < 2 {
			continue
		}
		slices.SortFunc(ok, func(a, b *gameMade) int { return a.try - b.try })
		several[key] = ok
	}
	g.mu.Unlock()
	keys := []string{}
	for k := range several {
		keys = append(keys, k)
	}
	rank := func(k string) int {
		kind, _ := gamePieceOf(k)
		return slices.Index([]string{"hero", "boss", "world", "shop", "monster"}, kind)
	}
	slices.SortFunc(keys, func(a, b string) int { return 100*(rank(a)-rank(b)) + strings.Compare(a, b) })
	for _, k := range keys {
		for a := range several[k] {
			for b := a + 1; b < len(several[k]); b++ {
				pairs = append(pairs, gamePair{k, a, b})
			}
		}
	}
	sees := slices.ContainsFunc(g.there(), func(on hydraLane) bool { return on.sees })
	if len(pairs) == 0 || !sees {
		g.l.phase("pick", 0, "")
		g.l.phaseOver("pick")
		return
	}
	g.l.phase("pick", 2*len(pairs), "")
	defer g.l.phaseOver("pick")
	g.oneGround(several)
	points := g.prefer("pick", pairs, func(on hydraLane) bool { return on.sees }, time.Minute, func(p gamePair, a, b int) hydraPrompt {
		kind, _ := gamePieceOf(p.what)
		all := several[p.what]
		return hydraPrompt{Title: g.thePlan().titleOf(p.what) + ": which is better", Pics: g.numbered(all[a].at, all[b].at),
			Words: fmt.Sprintf(gameLookWords, g.thePlan().titleOf(p.what)+": "+g.thePlan().whatOf(p.what), gameSees[kind])}
	})
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, k := range keys {
		best := several[k][0]
		for i, m := range several[k] {
			if n, was := points[k][i], points[k][slices.Index(several[k], best)]; n > was || n == was && len(m.faults) < len(best.faults) {
				best = m
			}
		}
		g.made[k] = []*gameMade{best}
	}
}

// oneGround takes the pictures anew, all of a piece in front of the same world: the first hero was made before there was
// one, and stood on a bare field beside the others (Dec 29 2026).
func (g *gameWork) oneGround(several map[string][]*gameMade) {
	worlds := g.worlds()
	var wg sync.WaitGroup
	for key, all := range several {
		if strings.HasPrefix(key, "world-") {
			continue
		}
		for _, m := range all {
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer hydraNet("a picture of a game's piece", nil)
				b, err := pictureOf(g.l.ctx, g.thePlan(), m.key, m.js, worlds, 3)
				if err != nil {
					return // it has the one from before
				}
				at := filepath.Join(g.dir, fmt.Sprintf("%s-%d-%s.jpg", m.key, m.try, randomID(4)))
				if os.WriteFile(at, b, 0o600) == nil {
					g.mu.Lock()
					m.at = at
					g.mu.Unlock()
				}
			}()
		}
	}
	wg.Wait()
}

// numbered is two pictures by the names number-1 and number-2, as the question calls them.
func (g *gameWork) numbered(one, two string) (out []string) {
	dir, err := os.MkdirTemp(g.dir, "pair-*")
	if err != nil {
		return []string{one, two}
	}
	for i, p := range []string{one, two} {
		at := filepath.Join(dir, fmt.Sprintf("number-%d.jpg", i+1))
		if b, err := os.ReadFile(p); err != nil || os.WriteFile(at, b, 0o600) != nil {
			return []string{one, two}
		}
		out = append(out, at)
	}
	return out
}
