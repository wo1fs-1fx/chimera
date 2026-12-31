package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A piece of a pixel game (hydra_game.go), tried by itself: does it break, is every picture there and whole, does the
// monster move and attack as the plan says, does the weapon hit, are the notes notes. The robot measures it in a hidden
// Chrome (hydra_game/robot.js, hydra_game_chrome.go), and what's found here goes back to whoever wrote it, with the line.
// No model is asked what it thinks of a piece: in the night to Dec 29 2026 the faults models named weren't there, and of
// the 166 that a program had measured 85 were mended by the next answer.

// gameTried is what came of a try.
type gameTried struct {
	faults  []gameFault
	stage   int    // 0: there's no code, 1: it broke before it could be measured, 2: it was measured
	picture []byte // what it looks like, for a pick
	err     error  // it couldn't be tried: it was stopped, or Chrome went away
	read    bool   // it was only read, since no Chrome came up to try it in (readPiece)
}

var (
	gameKinds   = `hero|world|monster|weapon|boss|pickup|effects|music|ware|shop|coin`
	gameCallRe  = regexp.MustCompile(`\b(?:` + gameKinds + `)\s*\(`)
	gameBareRe  = regexp.MustCompile(`(?ms)^\s*(?:` + gameKinds + `)\s*\(.*`)
	gameExports = regexp.MustCompile(`(?m)^\s*(?:import\b.*|export default\s*)$`)
	// what a piece may not do itself: the frame does all that, and in a page of its own it would break the others.
	gameForbids = regexp.MustCompile(`(?:^|[^.\w$]|\b(?:window|globalThis|self)\.)(document|localStorage|fetch|XMLHttpRequest|addEventListener|requestAnimationFrame|setInterval|eval|importScripts|WebSocket|location|parent)\s*(?:[.(\[=]|$)`)
	gameNoCode  = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|//.*$")
	gameSpaces  = regexp.MustCompile(`\s+`)
	gameLoops   = regexp.MustCompile(`\bwhile\s*\(|for\s*\(\s*;`)
)

// gameCodeOf is the code block with the piece in it. One that was cut off gives nothing.
func gameCodeOf(answer string) string {
	answer = gameThought.ReplaceAllString(answer, "")
	blocks, js := gameBlocks(answer), ""
	for _, b := range blocks {
		text := strings.TrimSpace(b.text)
		if whole := !b.open || strings.HasSuffix(text, ");"); whole && gameCallRe.MatchString(text) && len(text) > len(js) {
			js = text
		}
	}
	if len(blocks) == 0 { // written without a block
		if s := strings.TrimSpace(gameBareRe.FindString(answer)); strings.HasSuffix(s, ")") || strings.HasSuffix(s, ");") {
			js = s
		}
	}
	return strings.TrimSpace(gameExports.ReplaceAllString(js, ""))
}

// alikeSample is how much of the sample a piece repeats, from 0 to 1.
func alikeSample(js, kind string) float64 {
	lines := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '\n' }) {
			if l = gameSpaces.ReplaceAllString(l, ""); len(l) > 24 {
				out[l] = true
			}
		}
		return out
	}
	sample, mine, same := lines(gameSample(kind)), lines(js), 0
	for l := range sample {
		if mine[l] {
			same++
		}
	}
	return float64(same) / float64(max(1, len(sample)))
}

// ---------- what the robot measures ----------

type gamePic struct {
	W, H, Frames, Colours int
	Across, Down          float64 // how much of its width and height is painted
	Tile                  bool
	Range                 float64 // of a tile: from its darkest to its lightest
	Cut                   struct{ Left, Right, Top, Bottom float64 }
	Was                   []int // the size it was given, when the frame gave it more room
	Mean                  []float64
	Moves                 float64
}

type gameBroke struct {
	Key, Where, Message, Stack string
}

type gameThrew struct {
	Threw, Stack string
	Broke        *gameBroke
	None         bool
}

type monsterTried struct {
	gameThrew
	Secs, Ground, Hops, High, Low, First, Own, Begins, Quickest, Shots, Asked, FirstShot, Burst float64
	Lobbed, Dropped, Straight                                                                   bool
	W, H, Swing, Turns, Hides, Hidden, Guards, Ends, Ms, Met, Hurt                              float64
}

type bossTried struct {
	gameThrew
	Shoots, Lobs, Drops, Bursts, Charges, Calls    bool
	Shots, Quickest, Left, Low, Out, Longest, Hurt float64
}

type weaponTried struct {
	gameThrew
	Shots, Volley, DPS, High, Spread, Speed, Gravity, Far, Wave, Bounces, Splits, Chains float64
	Rise, Lands, Down                                                                    float64 // of one that's thrown: its vy, how far ahead it comes down (0: not in the picture), and what it does to somebody who stands there
	Every                                                                                *float64
	Both                                                                                 []float64
	Pierce, Homing, Back, Rises, Fell                                                    bool
}

type worldTried struct {
	gameThrew
	Ms, Light, Colours, Unpainted, Far, Near, Floats, Ridges float64
	Ground, Block                                            bool
	Missing, Floating                                        []string
}

type tuneLine struct {
	N, Notes, Different, Low, High float64
	Bad                            []string
}

type musicTried struct {
	gameThrew
	Tempo, Beat float64
	Lead, Bass  tuneLine
	BeatBad     string
}

type pickupTried struct {
	gameThrew
	Heals, Shield, Slow, Fury, Blast bool
	Points                           float64
}

type shopTried struct {
	gameThrew
	Unpainted, Light, Colours float64
}

// ---------- a try ----------

// gameTrial holds one piece against what it was to be.
type gameTrial struct {
	plan     *gamePlan
	key      string
	kind, id string
	js       string
	lines    []string
	pics     map[string]gamePic
	faults   []gameFault
}

// bad notes a fault. line is where it is, 0 when that isn't known: then the line isn't quoted.
func (t *gameTrial) bad(key string, line int, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if line > 0 && line <= len(t.lines) {
		text += fmt.Sprintf(" (line %d: %s)", line, capRunes(strings.TrimSpace(t.lines[line-1]), 160))
	}
	t.faults = append(t.faults, gameFault{key: key, text: text, line: line})
}

// shows adds to the last fault how it can be done.
func (t *gameTrial) shows(word string) {
	if way := gameShown[word]; way != "" {
		t.faults[len(t.faults)-1].text += " One way that works: " + way
	}
}

// at is the first line that has it, 0 for none.
func (t *gameTrial) at(re string) int {
	r := regexp.MustCompile(re)
	return slices.IndexFunc(t.lines, r.MatchString) + 1
}

// tryPiece tries a piece by itself. worlds are those that are there by now: what a monster stands in front of. look: how
// many times as large a picture of it is to be, 0 for none.
func tryPiece(ctx context.Context, plan *gamePlan, key, js string, worlds gamePieces, look int) (r gameTried) {
	if !plan.names(key) { // somebody has taken it out of plan.js since: there's nothing to hold it against
		return readPiece(plan, key, js)
	}
	kind, id := gamePieceOf(key)
	t := &gameTrial{plan: plan, key: key, kind: kind, id: id, js: js, lines: strings.Split(js, "\n")}
	defer func() { r.faults = t.faults }()
	if js == "" {
		t.bad("no code", 0, "There is no complete code block with %s(…) in the answer. It was missing or cut off.", kind)
		return r
	}
	r.stage = 1
	if t.forbidden() {
		return r
	}
	if alikeSample(js, kind) > .45 {
		t.bad("sample", 0, "It repeats the sample. The sample only shows the form: make the piece that was asked for.")
	}
	for try, had := 1, len(t.faults); ; try++ {
		tab, over, err := t.alone(ctx, worlds)
		if err != nil { // no Chrome came up: that says nothing about the piece
			r.err = err
			return r
		}
		done, err := t.measure(tab, worlds)
		if done && err == nil && look > 0 {
			r.picture, _ = tab.sheet(key, t.placeOf(worlds), look)
		}
		over()
		if ctx.Err() != nil {
			r.err = ctx.Err()
			return r
		}
		if errors.Is(err, errGameSilent) && try == 1 { // that may be Chrome's own doing: another one says whether it is
			t.faults, t.pics = t.faults[:had], nil
			continue
		}
		var stuck *gameHangs
		switch {
		case errors.As(err, &stuck):
			line := gameLineIn(key, stuck.where)
			if line == 0 {
				line = slices.IndexFunc(t.lines, gameLoops.MatchString) + 1
			}
			round := "" // what the loop goes over, as far as that's known (page_stuck.go)
			if _, s, ok := strings.Cut(stuck.where, "; "); ok {
				round = " " + sentence(upperFirst(s))
			}
			if stuck.full {
				had := ""
				if stuck.held > 0 {
					had = " it had " + humanBytes(stuck.held) + ", more than the whole game ever needs, and went on."
				}
				t.bad("hangs", line, "It fills the memory:%s Something grows in a loop that never ends: count up in it, or give it an end.%s", had, round)
			} else {
				t.bad("hangs", line, "It never comes to an end: an endless loop, or far too much work in one step.%s", round)
			}
		case errors.Is(err, errGameSilent):
			t.bad("hangs", slices.IndexFunc(t.lines, gameLoops.MatchString)+1, "With it the page stops answering, or dies: an endless loop, far too much work in one step, or something that grows and grows.")
		case err != nil:
			t.bad("breaks", 0, "It could not be tried: %v", err)
		case done:
			r.stage = 2
		}
		return r
	}
}

// alone lays a piece with nothing but the worlds into a folder of its own, for a hidden Chrome.
func (t *gameTrial) alone(ctx context.Context, worlds gamePieces) (tab *gameTab, over func(), err error) {
	dir, err := os.MkdirTemp("", "chimera-game-*")
	if err != nil {
		return nil, nil, err
	}
	pieces := gamePieces{t.key: {js: t.js}}
	if t.kind != "world" {
		for k, c := range worlds {
			pieces[k] = c
		}
	}
	laid := &gameLaid{plan: t.plan, pieces: pieces, tune: newGameTune(len(t.plan.Worlds)), in: gameIn}
	if err = laid.write(ctx, dir, true); err == nil {
		tab, err = gameTabIn(ctx, dir, true)
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, err
	}
	return tab, func() { tab.close(); os.RemoveAll(dir) }, nil
}

// pictureOf is a picture of a piece that was tried already, in front of these worlds.
func pictureOf(ctx context.Context, plan *gamePlan, key, js string, worlds gamePieces, times int) ([]byte, error) {
	if !plan.names(key) {
		return nil, errors.New("it isn't in the plan any more")
	}
	kind, id := gamePieceOf(key)
	t := &gameTrial{plan: plan, key: key, kind: kind, id: id, js: js}
	tab, over, err := t.alone(ctx, worlds)
	if err != nil {
		return nil, err
	}
	defer over()
	if err := tab.open("try.html", gameDesk); err != nil {
		return nil, err
	}
	return tab.sheet(key, t.placeOf(worlds), times)
}

// forbidden looks for what only the frame may do.
func (t *gameTrial) forbidden() bool {
	for i, l := range t.lines {
		if m := gameForbids.FindStringSubmatch(gameNoCode.ReplaceAllString(l, "")); m != nil {
			t.bad("forbidden", i+1, "A piece may not use %s: the frame does all that.", m[1])
			return true
		}
	}
	return false
}

// measure has the robot measure it. done: it could be measured to the end.
func (t *gameTrial) measure(tab *gameTab, worlds gamePieces) (done bool, err error) {
	if err := tab.open("try.html", gameDesk); err != nil {
		return false, err
	}
	var bad []struct {
		What, File, Stack string
		Line              int
	}
	if err := tab.ask("BAD", 10*time.Second, &bad); err != nil {
		return false, err
	}
	for _, b := range bad {
		if b.File == t.key+".js" || strings.Contains(b.Stack, t.key+".js") {
			line := b.Line
			if b.File != t.key+".js" || line == 0 {
				line = gameLineIn(t.key, b.Stack)
			}
			t.bad("breaks", line, "It breaks when it is read: %s", strings.TrimPrefix(b.What, "Uncaught "))
			return false, nil
		}
	}
	there := false
	if err := tab.ask("!!FRAME.pieces["+jsArg(t.key)+"]", 10*time.Second, &there); err != nil {
		return false, err
	}
	if !there {
		t.bad("no call", 0, `It never calls %s`, gameCall(t.kind, t.id))
		return false, nil
	}
	if t.kind != "music" && t.kind != "effects" {
		if err := t.look(tab); err != nil {
			return false, err
		}
	}
	arg := func(into any) error { return tab.ask("TRY."+t.kind+"("+jsArg(t.id)+")", gameTryTime, into) }
	switch t.kind {
	case "hero":
		t.hero()
	case "monster":
		var m monsterTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		apart := struct {
			D          *float64
			Of, Behind []float64
		}{}
		w := t.placeOf(worlds)
		if _, real := worlds["world-"+w]; real {
			if err := tab.ask("TRY.apart("+jsArg(t.key)+", "+jsArg(w)+")", 20*time.Second, &apart); err != nil {
				return false, err
			}
		}
		t.monster(m)
		if apart.D != nil && *apart.D < 34 {
			t.bad("drowns", t.at(`\bgo\s*:`), "It drowns in its world: its average colour is rgb(%s), what lies behind it rgb(%s). Make its large shapes clearly lighter, darker or of another colour.", gameRGB(apart.Of), gameRGB(apart.Behind))
		}
	case "boss":
		var m bossTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.boss(m)
	case "weapon":
		var m weaponTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.weapon(m)
	case "pickup":
		var m pickupTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.pickup(m)
	case "world":
		var m worldTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.world(m)
	case "shop":
		var m shopTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.shop(m)
	case "ware", "coin":
		var m gameThrew
		if err := arg(&m); err != nil || t.broke(m) {
			return false, err
		}
		t.small()
	case "music":
		var m musicTried
		if err := arg(&m); err != nil || t.broke(m.gameThrew) {
			return false, err
		}
		t.music(m)
	case "effects":
		var m map[string]any
		if err := arg(&m); err != nil {
			return false, err
		}
		t.effects(m)
	}
	return true, nil
}

// gameTryTime is how long the robot may take over a piece: it plays a few minutes of the game with it, which takes this
// computer a second.
var gameTryTime = 25 * time.Second

// broke is whether it broke while it was measured.
func (t *gameTrial) broke(m gameThrew) bool {
	b := m.Broke
	if b == nil && m.Threw != "" {
		b = &gameBroke{Message: m.Threw, Stack: m.Stack}
	}
	if b == nil || b.Key != "" && b.Key != t.key {
		return false
	}
	t.bad("breaks", gameLineIn(t.key, b.Stack), "It breaks in %s: %s", firstOf(b.Where, "the game"), b.Message)
	return true
}

// look measures its pictures.
func (t *gameTrial) look(tab *gameTab) error {
	var pics map[string]json.RawMessage
	if err := tab.ask("TRY.pics("+jsArg(t.key)+")", 30*time.Second, &pics); err != nil {
		return err
	}
	t.pics = map[string]gamePic{}
	for name, b := range pics {
		var p gamePic
		if json.Unmarshal(b, &p) == nil && p.W > 0 {
			t.pics[name] = p
		}
	}
	var left struct {
		BadArt []struct{ Key, Name, Message, Stack string }
	}
	if err := tab.ask("TRY.left()", 10*time.Second, &left); err != nil {
		return err
	}
	n := 0
	for _, b := range left.BadArt {
		if b.Key == t.key && n < 3 {
			t.bad("picture "+b.Name, gameLineIn(t.key, b.Stack), `The picture "%s" cannot be drawn: %s`, b.Name, b.Message)
			n++
		}
	}
	return nil
}

// placeOf is the world a piece is shown in.
func (t *gameTrial) placeOf(worlds gamePieces) string {
	var in []string
	switch t.kind {
	case "monster":
		in = t.plan.monster(t.id).Worlds
	case "boss":
		if w := t.plan.bossOf(t.id).World; w != "" {
			in = []string{w}
		}
	}
	if len(in) == 0 {
		for _, w := range t.plan.Worlds {
			in = append(in, w.ID)
		}
	}
	for _, w := range in {
		if _, ok := worlds["world-"+w]; ok {
			return w
		}
	}
	return in[0]
}

// sheet is a picture of a piece: in front of its world, and large.
func (t *gameTab) sheet(key, world string, times int) ([]byte, error) {
	var size []int
	if err := t.ask(fmt.Sprintf("TRY.sheet(%s, %s, %d)", jsArg(key), jsArg(world), times), 30*time.Second, &size); err != nil {
		return nil, err
	}
	if len(size) != 2 {
		return nil, errors.New("it has no picture")
	}
	if _, err := t.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": size[0], "height": size[1], "deviceScaleFactor": 1, "mobile": false}); err != nil {
		return nil, err
	}
	return t.picture(size[0], size[1])
}

// ---------- held against what it was to be ----------

func gameRGB(v []float64) string {
	var out []string
	for _, x := range v {
		out = append(out, fmt.Sprintf("%.0f", x))
	}
	return strings.Join(out, ", ")
}

func percentOf(v float64) int { return int(math.Round(v * 100)) }

// size is what a picture may measure, least and most.
type gameSize struct{ w, h int }

// pic holds a picture against its form: there, large enough in its size, not cut off, of the right size, moving, rich.
func (t *gameTrial) pic(name string, least float64, small, large gameSize, moves float64) {
	q, ok := t.pics[name]
	if !ok {
		t.bad("lacks "+name, 0, `The picture "%s" is missing.`, name)
		return
	}
	if q.Tile {
		return
	}
	line := t.at(`["']?\b` + regexp.QuoteMeta(name) + `["']?\s*[:(]`)
	if q.Across < least || q.Down < least {
		t.bad("small "+name, line, `The picture "%s" is %d x %d points, but what is painted in it fills only %d %% of its width and %d %% of its height: draw it larger, or make its size smaller.`, name, q.W, q.H, percentOf(q.Across), percentOf(q.Down))
	}
	var cut []string
	for _, c := range []struct {
		side string
		by   float64
		of   int
	}{{"left", q.Cut.Left, q.W}, {"right", q.Cut.Right, q.W}, {"top", q.Cut.Top, q.H}, {"bottom", q.Cut.Bottom, q.H}} {
		if c.by >= max(3, .08*float64(c.of)) {
			cut = append(cut, fmt.Sprintf("by %.0f points at the %s", c.by, c.side))
		}
	}
	wrong := q.W < small.w || q.H < small.h || q.W > large.w || q.H > large.h
	switch {
	case len(cut) > 0:
		t.bad("cut "+name, line, `The picture "%s" is cut off: its shapes go beyond its size %d x %d, %s. Move or shrink them, or make the size larger.`, name, q.W, q.H, strings.Join(cut, " and "))
	case wrong && len(q.Was) == 2:
		t.bad("cut "+name, line, `The shapes of the picture "%s" go far beyond its size %d x %d: with all of them it is %d x %d, and at most %d x %d is right. Move or shrink them.`, name, q.Was[0], q.Was[1], q.W, q.H, large.w, large.h)
		wrong = false
	}
	if wrong {
		t.bad("size "+name, line, `The picture "%s" has the size %d x %d: from %d x %d to %d x %d is right.`, name, q.W, q.H, small.w, small.h, large.w, large.h)
	}
	if moves > 0 && q.Frames < 2 {
		t.bad("still "+name, line, `The picture "%s" does not move: put it into art.moving with draw(p, t).`, name)
	} else if moves > 0 && q.Moves < moves {
		t.bad("still "+name, line, `The frames of "%s" hardly differ (at most %.1f %% of its points): let its parts move by 2 points or more with Math.sin(t * TURN).`, name, q.Moves*100)
	}
	tones := 5
	if t.kind == "coin" || least < .5 { // what's small by nature: a coin, a spark in the air
		tones = 3
	}
	if q.Colours < tones {
		t.bad("plain "+name, line, `The picture "%s" has only %d tones: more shapes and colours, please.`, name, q.Colours)
	}
}

// another says whether it has a picture besides the one it moves with.
func (t *gameTrial) another() bool {
	for name := range t.pics {
		if name != "go" {
			return true
		}
	}
	return false
}

func (t *gameTrial) hero() {
	least, most := gameSize{26, 30}, gameSize{54, 54}
	t.pic("run", .6, least, most, .05)
	t.pic("jump", .5, least, most, 0)
	t.pic("hurt", .5, least, most, 0)
	if t.at(`\bhand\s*:\s*\[`) == 0 {
		t.bad("hand", 0, "hand: [x, y] is missing.")
	}
}

func (t *gameTrial) monster(m monsterTried) {
	x, move := t.plan.monster(t.id), t.at(`\bmove\s*\(`)
	t.pic("go", .65, gameSize{22, 18}, gameSize{74, 68}, .03)
	if m.None {
		t.bad("none", 0, "It never comes into being.")
		return
	}
	if off := m.offFrom(x); len(off) > 0 {
		t.bad("moves", move, "It should be one that %s (%s). What is not so: %s. Measured while it could be seen (%v s): on the ground %d %% of the time, its feet between %.0f and %.0f points above the ground, %.0f at the beginning; its own speed %.0f on average, %.0f at the start, %.0f at its fastest (minus is to the left).",
			x.Moves, gameMeans(gameMoves, x.Moves), strings.Join(off, "; "), m.Secs, percentOf(m.Ground), m.Low, m.High, m.First, m.Own, m.Begins, m.Quickest)
		t.shows(x.Moves)
	}
	shoot := t.at(`G\.shoot\s*\(`)
	if off := m.offInAttack(x.Attacks); off != "" {
		line := shoot
		if line == 0 || x.Attacks == "charges" || x.Attacks == "guards" {
			line = move
		}
		t.bad("attacks", line, `It should be one whose attack "%s": %s. What is not so: %s.`, x.Attacks, gameMeans(gameAttacks, x.Attacks), off)
		t.shows(x.Attacks)
	}
	if m.Asked > 9*max(1, m.Secs) {
		t.bad("too many shots", shoot, "It calls G.shoot %.0f times in %v seconds: let it wait between two attacks.", m.Asked, m.Secs)
	}
	if m.W > 60 || m.H > 54 {
		t.bad("large", 0, "It is %.0f x %.0f points large to the touch: too large to be jumped over.", m.W, m.H)
	}
	if m.Met > 0 && m.Hurt/m.Met > .6 {
		t.bad("unfair", move, "A player with quick hands was hit %.0f times in %.0f meetings: let it be slower, lower or shoot less often.", m.Hurt, m.Met)
	}
	if m.Ms > 2 {
		t.bad("slow", move, "One step with it takes %v thousandths of a second: far too much work in move().", m.Ms)
	}
	if !slices.Contains([]string{"touch", "charges", "guards"}, x.Attacks) && !t.another() {
		t.bad("lacks shot", 0, `The picture "shot" is missing: what it shoots.`)
	}
}

// offFrom is in what a monster moves otherwise than planned: each with what was measured, and what's right. Told only that it
// should circle, with all that was measured, a model mended the wrong thing three times: its feet touched the ground
// (Dec 29 2026).
func (m monsterTried) offFrom(x *gameMonster) (off []string) {
	is := func(right bool, format string, args ...any) {
		if !right {
			off = append(off, fmt.Sprintf(format, args...))
		}
	}
	grounded := func(least float64) {
		is(m.Ground >= least, "it is in the air for %d %% of the time, and has to stay on the ground", percentOf(1-m.Ground))
	}
	switch x.Moves {
	case "walks":
		grounded(.9)
		is(m.Begins >= -65 && m.Begins <= 40, "m.vx is %.0f at the start: from -35 to 15 is right", m.Begins)
	case "runs":
		grounded(.85)
		is(m.Quickest <= -38, "it is never quicker to the left than m.vx = %.0f: from -45 to -90 is right", m.Quickest)
	case "hops":
		is(m.Hops >= 2, "it makes %.0f hops of 14 points or more: two at least", m.Hops)
	case "flies":
		is(m.Low >= 12, "its feet come down to %.0f points above the ground: never lower than 15", m.Low)
		is(m.High-m.Low >= 7, "it goes up and down by only %.0f points: 8 at least", m.High-m.Low)
	case "swoops":
		is(m.First >= 50, "it comes in %.0f points above the ground: 70 at least", m.First)
		is(m.High-m.Low >= 35, "it goes down by only %.0f points: 40 at least", m.High-m.Low)
	case "rises":
		is(m.First < -4, "it begins %.0f points above the ground, and has to begin below it: m.y = G.ground + 40 in start", m.First)
		is(m.High >= 0, "it never comes out of the ground: its feet stay %.0f points below", -m.High)
	case "stays":
		grounded(.9)
		if x.Attacks == "charges" { // it stands until it rushes
			is(math.Abs(m.Begins) <= 14, "m.vx is %.0f at the start: 0 is right", m.Begins)
		} else {
			is(math.Abs(m.Own) <= 14, "m.vx is %.0f on average: 0 is right", m.Own)
		}
	case "circles":
		is(m.Low >= 8, "its feet come down to %.0f points above the ground: never lower than 12, so the middle of its way has to be higher", m.Low)
		is(m.High-m.Low >= 13, "it goes up and down by only %.0f points: 15 at least", m.High-m.Low)
		is(m.Swing >= 60, "m.vx swings by only %.0f in all: between about -90 and 60 is right", m.Swing)
		is(m.Turns >= 1, "it never flies back to the right")
	case "blinks":
		is(m.Hidden >= 1, "m.hidden was never true")
		is(m.Hides <= .75*max(.1, m.Secs), "m.hidden was true for %v of the %v s: 0.3 to 0.6 s each time is right", m.Hides, m.Secs)
	}
	return off
}

// offInAttack is what isn't as planned in how a monster attacks, "" for nothing.
func (m monsterTried) offInAttack(attacks string) string {
	switch attacks {
	case "charges":
		if m.Quickest <= m.Begins-70 {
			return ""
		}
		return fmt.Sprintf("its own speed is %.0f at the start and %.0f at its fastest", m.Begins, m.Quickest)
	case "guards":
		if m.Guards >= .12 && m.Guards <= .85 {
			return ""
		}
		return fmt.Sprintf("m.guard was true %d %% of the time", percentOf(m.Guards))
	case "explodes":
		if m.Ends >= 3 {
			return ""
		}
		return fmt.Sprintf("end(m, G) shot %.0f times", m.Ends)
	case "shoots", "lobs", "drops", "bursts":
	default:
		return ""
	}
	switch {
	case m.Shots == 0 && m.Asked == 0: // (what it waited for began anew each time it vanished, on Dec 29 2026)
		return fmt.Sprintf("G.shoot was never called in the %v s it could be seen, so what it waits for comes too late or never", m.Secs)
	case m.Shots == 0:
		return "G.shoot was only called when it was out of the picture or already at the hero"
	case attacks == "bursts" && m.Burst < 3:
		return fmt.Sprintf("at most %.0f shots came at once", m.Burst)
	case attacks == "shoots" && !m.Straight:
		return "none of its shots flew towards the hero: their vx was too small"
	case attacks == "lobs" && !m.Lobbed:
		return "none of its shots went up first and fell then: a vy of about -190 and a gravity of about 420 are needed"
	case attacks == "drops" && !m.Dropped:
		return "none of its shots fell from 45 points above the ground or higher: it was too low, or threw them up or far to the side"
	}
	return ""
}

func (t *gameTrial) boss(m bossTried) {
	x, move := t.plan.bossOf(t.id), t.at(`\bmove\s*\(`)
	least, most := gameSize{52, 48}, gameSize{106, 102}
	if t.plan.greatest(x) {
		least, most = gameSize{80, 74}, gameSize{134, 130}
	}
	t.pic("go", .7, least, most, .02)
	if m.None {
		t.bad("none", 0, "It never comes into being.")
		return
	}
	did := map[string]bool{"shoots": m.Shoots, "lobs": m.Lobs, "drops": m.Drops, "bursts": m.Bursts, "charges": m.Charges, "calls": m.Calls}
	var miss []string
	for _, a := range x.Attacks {
		if !did[a] {
			miss = append(miss, fmt.Sprintf("%s (%s)", a, gameMeans(gameBossAttacks, a)))
		}
	}
	if len(miss) > 0 {
		t.bad("attacks", move, "In 40 seconds these attacks of it were never seen: %s. Seen: %.0f shots, its fastest speed to the left %.0f.", strings.Join(miss, ", "), m.Shots, -m.Quickest)
	}
	if m.Out > .15 || m.Low > 70 {
		t.bad("away", move, "It cannot be hit for much of the time: %d %% of the time it is outside of the picture, and its feet are never lower than %.0f points above the ground.", percentOf(m.Out), m.Low)
	}
	if m.Left > 60 && m.Left < 130 && !slices.Contains(x.Attacks, "charges") {
		t.bad("near", move, "It comes as near as x = %.0f, and the hero stands at 62: keep it in the right half.", m.Left)
	}
	if m.Longest > 9 && m.Shots > 0 {
		t.bad("quiet", move, "For %v seconds it does nothing at all.", m.Longest)
	}
	if m.Hurt > 18 {
		t.bad("unfair", move, "A player with quick hands was hit %.0f times in 40 seconds: more time between the attacks, slower shots.", m.Hurt)
	}
	if !t.another() {
		t.bad("lacks shot", 0, `The picture "shot" is missing: what it throws.`)
	}
}

func (t *gameTrial) weapon(m weaponTried) {
	x, fire, shot := t.plan.weapon(t.id), t.at(`\bfire\s*\(`), t.at(`G\.shot\s*\(`)
	t.pic("held", .6, gameSize{10, 5}, gameSize{42, 28}, 0)
	t.pic("bullet", .4, gameSize{3, 3}, gameSize{32, 28}, 0)
	if m.Shots == 0 {
		t.bad("silent", fire, "Nothing comes out: fire(G, x, y) has to call G.shot({ … }).")
		return
	}
	every, both := 9.0, append(slices.Clone(m.Both), 0, 0)
	if m.Every != nil && *m.Every > 0 {
		every = *m.Every
	}
	shoots := map[string]bool{"straight": m.Volley == 1 && !m.Pierce && math.Abs(m.Gravity) < 60, "rapid": every <= .14, "spread": m.Volley >= 3 && m.Spread >= 50, "arc": m.Gravity >= 200 && m.Rises,
		"pierce": m.Pierce && both[1] > 0, "homing": m.High > 0 && m.Homing, "boomerang": m.Back, "wave": m.Wave >= 10, "short": m.Far <= 130, "bounces": m.Bounces >= 2, "splits": m.Splits >= 1, "chains": m.Chains >= 1}
	if shot == 0 {
		shot = fire
	}
	if !shoots[x.Shoots] {
		sinks := ""
		if m.Fell && x.Shoots != "arc" {
			sinks = " Most of its shots end in the ground: they sink more than 17 points below the hand."
		}
		t.bad("shoots", shot, `It should shoot like this: "%s": %s. Measured: %.0f at once, one every %v s, speed %.0f to the right, spread %.0f, gravity %.0f, up and down by %.0f points, it reaches %.0f points, goes through things: %s, finds its target: %s, comes back: %s, bounces off the ground: %.0f times, breaks into pieces: %s, jumps on to another monster: %s.%s`,
			x.Shoots, gameMeans(gameShoots, x.Shoots), m.Volley, every, m.Speed, m.Spread, m.Gravity, m.Wave, m.Far, yesNo(m.Pierce), yesNo(m.Homing), yesNo(m.Back), m.Bounces, yesNo(m.Splits > 0), yesNo(m.Chains > 0), sinks)
		t.shows(x.Shoots)
	}
	if m.DPS == 0 && both[0] == 0 && m.Down == 0 && x.Shoots != "homing" {
		if off := m.offTheMark(); off != "" {
			t.bad("harmless", shot, "It never hits a monster: %s", off)
		} else {
			t.bad("harmless", shot, "It never hits a monster that stands on the ground 90 to 140 points ahead.")
		}
	}
}

const (
	gameHandHigh = 17  // points above the ground, about: from there a shot flies
	gameThrown   = 150 // and so far ahead what's thrown should come down, about
)

// offTheMark is where a shot that's thrown comes down instead of on somebody, and what's right, "" for one that isn't thrown.
// Told only that it never hits a monster 90 to 140 points ahead, four computers threw theirs farther and farther (Dec 30 2026).
func (m weaponTried) offTheMark() string {
	if m.Gravity < 200 || m.Rise >= -20 || m.Speed <= 0 {
		return ""
	}
	secs := (-m.Rise + math.Sqrt(m.Rise*m.Rise+2*m.Gravity*gameHandHigh)) / m.Gravity // until it's down again
	lands, where := m.Speed*secs, "beyond the right edge of the picture: it flies over all of them"
	if m.Lands > 0 {
		lands = m.Lands
	}
	if lands < gameThrown {
		where = "before anybody is there"
	} else if m.Lands > 0 {
		where = "too far away"
	}
	return fmt.Sprintf("it comes down about %.0f points ahead, %s. Let it come down 100 to 200 points ahead: with this vy and this gravity that's a vx of about %.0f.", lands, where, math.Round(gameThrown/secs/10)*10)
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func (t *gameTrial) pickup(m pickupTried) {
	x := t.plan.pickup(t.id)
	t.pic("item", .55, gameSize{12, 12}, gameSize{38, 38}, .01)
	does := map[string]bool{"heals": m.Heals, "shields": m.Shield, "points": m.Points > 0, "slows time": m.Slow, "faster shots": m.Fury, "clears the screen": m.Blast}
	if !does[x.Does] {
		t.bad("does", t.at(`\btake\s*\(`), `take(G) does not do what it should ("%s": %s).`, x.Does, gameMeans(gameDoes, x.Does))
	}
}

func (t *gameTrial) world(m worldTried) {
	sky, far := t.at(`\bsky\s*\(`), t.at(`\bfar\s*:`)
	if m.Unpainted > .02 {
		t.bad("unpainted", sky, "%d %% of the sky is not painted: begin sky() with p.fade(0, 0, w, h, …).", percentOf(m.Unpainted))
	}
	if len(m.Missing) > 0 {
		t.bad("names", far, "far, near or floats name pictures that are not in art: %s.", strings.Join(m.Missing, ", "))
	}
	if m.Far < 2 {
		t.bad("far", far, `"far" has %.0f pictures: two or three are asked for.`, m.Far)
	}
	if m.Near < 1 {
		t.bad("near", t.at(`\bnear\s*:`), `"near" has no picture.`)
	}
	if !m.Ground {
		t.bad("ground", 0, "art.tiles.ground is missing: { colours, tone(x, y) }.")
	} else if g, ok := t.pics["ground"]; ok && g.Range < .15 {
		t.bad("ground flat", t.at(`\bground\s*:`), "The ground is one plain tone: use more of the range from 0 to 1 in tone(x, y).")
	}
	if b := t.pics["block"]; !m.Block {
		t.bad("block", 0, "art.sprites.block is missing: the thing to jump over.")
	} else if b.W > 36 || b.H > 36 {
		t.bad("size block", t.at(`\bblock\s*:`), "The block is %d x %d points: at most 28 x 28, or it cannot be jumped over.", b.W, b.H)
	}
	if m.Ridges < 1 {
		t.bad("ridges", 0, `"ridges" is missing.`)
	}
	if m.Light < 22 {
		t.bad("dark", sky, "It is too dark: its average light is %.0f of 255. At least 35.", m.Light)
	}
	if m.Colours < 24 {
		t.bad("plain", sky, "It has only %.0f colours: more shapes and light.", m.Colours)
	}
	names := []string{}
	for n := range t.pics {
		if n != "ground" && n != "block" {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	for _, n := range names {
		least := .5
		if slices.Contains(m.Floating, n) { // motes and glints are small, and that's right
			least = .3
		}
		t.pic(n, least, gameSize{4, 4}, gameSize{130, 140}, 0)
	}
}

func (t *gameTrial) music(m musicTried) {
	lead, bass := t.at(`\blead\s*:`), t.at(`\bbass\s*:`)
	if len(m.Lead.Bad)+len(m.Bass.Bad) > 0 {
		line := lead
		if len(m.Lead.Bad) == 0 {
			line = bass
		}
		t.bad("notes", line, `These are no notes: %s. A note is like F#4, "-" holds, "." rests.`, strings.Join(append(slices.Clone(m.Lead.Bad), m.Bass.Bad...), " "))
	}
	if m.Lead.N < 32 || m.Lead.N > 256 { // half a bar at its end is filled up by the frame
		t.bad("lead", lead, "The lead has %.0f signs: 64 or 128 are asked for.", m.Lead.N)
	}
	if m.Lead.Different < 5 {
		t.bad("monotone", lead, "The lead has only %.0f different notes.", m.Lead.Different)
	}
	if m.Bass.N < 16 || m.Bass.Notes < 3 {
		t.bad("bass", bass, "The bass is missing or nearly empty.")
	}
	if m.Lead.Notes > 0 && (m.Lead.High > 2200 || m.Lead.Low < 120) {
		t.bad("range", lead, "The lead goes from %.0f to %.0f hertz: keep it from C4 to C6.", m.Lead.Low, m.Lead.High)
	}
	if m.Tempo < 60 || m.Tempo > 200 {
		t.bad("tempo", t.at(`\btempo\s*:`), "tempo is %v: 80 to 170.", m.Tempo)
	}
	if m.BeatBad != "" {
		t.bad("beat", t.at(`\bbeat\s*:`), `The beat has the signs "%s": only x, s, h and . are known.`, m.BeatBad)
	}
}

// small is a thing to buy, or what one collects.
func (t *gameTrial) small() {
	if t.kind == "ware" {
		t.pic("item", .5, gameSize{14, 14}, gameSize{38, 38}, .008)
		if t.plan.ware(t.id).Does == "companion" {
			t.pic("go", .55, gameSize{12, 10}, gameSize{36, 36}, .02)
			if _, ok := t.pics["shot"]; !ok {
				t.bad("lacks shot", 0, `The picture "shot" is missing: what the companion shoots.`)
			}
		}
		return
	}
	t.pic("item", .5, gameSize{7, 7}, gameSize{20, 20}, .02)
	if m := t.pics["item"].Mean; len(m) == 3 && .3*m[0]+.59*m[1]+.11*m[2] < 95 {
		t.bad("dark item", t.at(`\bitem\s*:`), "It is too dark to be seen on the way: its average colour is rgb(%s). Make it bright.", gameRGB(m))
	}
}

func (t *gameTrial) shop(m shopTried) {
	sky := t.at(`\bsky\s*\(`)
	t.pic("keeper", .55, gameSize{30, 44}, gameSize{80, 108}, .01)
	if m.Unpainted > .02 {
		t.bad("unpainted", sky, "%d %% of the place is not painted: begin sky() with p.fade(0, 0, w, h, …).", percentOf(m.Unpainted))
	}
	if m.Light > 165 {
		t.bad("bright", sky, "It is too bright for light letters: its average light is %.0f of 255. At most 140.", m.Light)
	}
	if m.Colours < 13 {
		t.bad("plain", sky, "The place has only %.0f colours: more shapes and light.", m.Colours)
	}
}

func (t *gameTrial) effects(m map[string]any) {
	var miss []string
	seen, n := map[string]bool{}, 0
	for _, name := range []string{"jump", "foe", "hit", "kill", "hurt", "shield", "pick", "world", "boss", "win", "lose", "start"} {
		if s, _ := m[name].(string); s == "" || s == "none" || s == "wrong" {
			miss = append(miss, name)
		} else {
			seen[s], n = true, n+1
		}
	}
	if len(miss) > 0 {
		t.bad("lacks", 0, "These sounds are missing or not of the form [[pitch, seconds], …]: %s.", strings.Join(miss, ", "))
	}
	if float64(len(seen)) < .8*float64(n) {
		t.bad("alike", 0, "Several of the sounds are the same.")
	}
}

// ---------- which version is kept ----------

// gameFatal are the faults a piece can't be used with. With any other it's in the game until a better one comes.
var gameFatal = []string{"no code", "breaks", "no call", "hangs", "forbidden", "sample", "none", "silent", "lacks go", "lacks run", "lacks item", "lacks keeper", "does", "harmless"}

func usable(r gameTried) bool {
	return r.stage == 2 && !slices.ContainsFunc(r.faults, func(f gameFault) bool { return slices.Contains(gameFatal, f.key) })
}

// betterTry is whether a mended version is kept: with fewer faults, and none that's new. As long as the old one broke
// before it could be measured, what only shows now isn't new.
func betterTry(old, now gameTried) bool {
	if now.stage != old.stage {
		return now.stage > old.stage
	}
	if len(now.faults) >= len(old.faults) {
		return false
	}
	had := faultKeys(old.faults)
	return !slices.ContainsFunc(now.faults, func(f gameFault) bool { return !slices.Contains(had, f.key) })
}

// faultLines is what a model is told of its piece, a line for each fault.
func faultLines(list []gameFault, most int) string {
	var out []string
	for _, f := range list[:min(most, len(list))] {
		out = append(out, "- "+f.text)
	}
	return strings.Join(out, "\n")
}
