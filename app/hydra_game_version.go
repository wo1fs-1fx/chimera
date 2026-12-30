package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The versions of a pixel game (hydra_game.go): what there is by now is joined, played by the robot, opened as the chat
// shows it, and only then it takes the place of the one before. What a program still finds goes back once more, and at the
// end a program puts the reply together from the plan and what was measured.

// ---------- joined and played ----------

// ripe has a version joined beside the pieces: a first one as soon as it can be played, with a hero, two worlds, four
// monsters and a weapon, or with one whole world more; and one more when every piece is there while others are made again.
func (g *gameWork) ripe() {
	best := g.best()
	n := func(kind string) (n int) {
		for k := range best {
			if strings.HasPrefix(k, kind+"-") {
				n++
			}
		}
		return n
	}
	worlds, monsters, _, _, _ := g.thePlan().counts(true)
	enough := false
	if g.old == nil {
		enough = best["hero"] != nil && n("world") >= min(2, worlds) && n("monster") >= min(4, monsters) && n("weapon") >= 1
	} else if worlds > 0 { // one of the new worlds, with somebody in it and its boss
		for _, w := range g.thePlan().Worlds {
			lives, boss := 0, true
			for _, m := range g.thePlan().Monsters {
				if m.isNew && slices.Contains(m.Worlds, w.ID) && best["monster-"+m.ID] != nil {
					lives++
				}
			}
			for _, b := range g.thePlan().allBosses() {
				if b.isNew && b.World == w.ID {
					boss = best["boss-"+b.ID] != nil
				}
			}
			enough = enough || w.isNew && best["world-"+w.ID] != nil && lives >= min(2, monsters) && boss
		}
	}
	all := !slices.ContainsFunc(g.newKeys(), func(k string) bool { return best[k] == nil })
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.l.stopped():
	case enough && g.early == 0 && !all: // with everything there, the version with everything comes at once
		g.early = 1
		g.aside(func() { g.join(0, "A first version") })
	case all && g.early < 2 && g.l.req.Better && !g.blind.Load():
		g.early = 2
		g.aside(func() { g.join(1, "A version with everything in it") })
	}
}

// aside does something while the pieces go on.
func (g *gameWork) aside(do func()) {
	g.beside.Add(1)
	go func() {
		defer g.beside.Done()
		defer hydraNet("a version of a game", nil)
		do()
	}()
}

// join puts together what there is, has the robot play it, opens the page, and puts it into the chat when it's all right.
func (g *gameWork) join(rank int, name string) {
	g.joining.Lock()
	defer g.joining.Unlock()
	if g.shown != nil && g.shown.rank >= rank || g.l.stopped() {
		return
	}
	ctx, began, best := g.l.ctx, time.Now(), g.best()
	tabs := gameChromes
	if rank < 2 { // the pieces are still being tried
		tabs = 2
	}
	for k, m := range best {
		if m.brokeJoined() {
			delete(best, k)
		}
	}
	var laid *gameLaid
	again := false
	for range 6 { // a piece that breaks only now is left out, and mended after
		if laid = g.laid(best); laid == nil {
			g.last = firstOf(g.last, map[bool]string{true: "nothing came that works in it", false: "nothing came that a game can be made of"}[g.old != nil])
			return
		}
		v := &gameVersion{rank: rank, plan: laid.plan, pieces: laid.pieces}
		if g.blind.Load() {
			g.show(laid, v, name)
			return
		}
		played, err := laid.played(ctx, tabs, time.Now().Add(95*time.Second))
		if ctx.Err() != nil {
			return
		}
		if played != nil && g.broken(best, played) || g.hung(best, err) || g.cannotTry(err) {
			continue
		}
		if err != nil {
			log.Printf("hydra: the game couldn't be played (%s): %v", name, err)
			if !again { // a Chrome that was ended, or a computer that was too busy
				again = true
				continue
			}
			g.last = "it stops answering while it's played" // whoever got that would sit before a picture that stands still
			return
		}
		laid = laid.with(laid.plan, played.tune)
		v.played = played
		faults, err := g.opens(ctx, laid)
		if ctx.Err() != nil {
			return
		}
		if g.hung(best, err) || g.cannotTry(err) {
			continue
		}
		if err != nil {
			log.Printf("hydra: the finished page couldn't be opened (%s): %v", name, err)
			if !again {
				again = true
				continue
			}
			g.last = "its page stops answering"
			return
		}
		faults = slices.DeleteFunc(faults, func(f string) bool { return slices.Contains(g.had, f) }) // the game that's there has them too
		if key := g.faultyIn(faults, best); key != "" && g.leaves(best, key, &gameBroke{Key: key, Where: "the finished page", Message: faults[0]}) {
			continue
		}
		log.Printf("hydra: %s: %d pieces, faults %q, won %v, %.0f s", name, len(laid.pieces), faults, playedWords(played), time.Since(began).Seconds())
		if why := g.worse(v, faults); why != "" {
			g.last = why
			return
		}
		g.show(laid, v, name)
		return
	}
	g.last = "too many of its pieces break when they're joined"
}

// cannotTry is whether no Chrome starts any more. Then the game goes on as on a computer without one, and the reply says so.
func (g *gameWork) cannotTry(err error) bool {
	if !errors.Is(err, errNoStart) {
		return false
	}
	log.Printf("hydra: %v, so the game isn't tried out", err)
	g.blind.Store(true)
	return true
}

func playedWords(p *gamePlayed) string {
	if p == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d of %d, past %v", p.won, p.of, p.past)
}

// laid is the game with these pieces, and those that were there. nil: there isn't enough for one.
func (g *gameWork) laid(best map[string]*gameMade) *gameLaid {
	g.hands()
	q := &gameLaid{pieces: gamePieces{}, in: gameIn, index: g.page, hand: maps.Clone(g.hand)}
	dir, made := g.place()
	if g.old != nil {
		q.kit, q.index, q.from, q.in = g.old.kit, g.old.index, g.old.from, g.old.in
		if g.page != nil {
			q.index = g.page
		}
		if made == 0 || dir == "" {
			dir = g.old.from
		}
	}
	if g.old != nil || made > 0 { // as it is at this moment: somebody may be at it
		if now, err := readGame(dir); err == nil {
			for k, c := range now.pieces {
				if g.asWas && best[k] != nil { // it's the one that's to be changed
					continue
				}
				_, theirs := g.brought[path.Join(now.in, k+".js")]
				if g.old != nil {
					_, there := g.old.pieces[k]
					theirs = theirs && !there
				}
				if !theirs { // the others came with a version before this one
					q.pieces[k] = c
				}
			}
			if q.kit = now.kit; g.old == nil && len(q.pieces) > 0 {
				q.from = dir // a piece of theirs may load a file that lies there
			}
		} else if g.old != nil {
			for k, c := range g.old.pieces { // what can't be read is told at the end (keptWords)
				if !g.asWas || best[k] == nil {
					q.pieces[k] = c
				}
			}
		}
	}
	for k, m := range best {
		if _, theirs := q.pieces[k]; !theirs && g.thePlan().names(k) { // (somebody may have taken it out of plan.js)
			q.pieces[k] = gameCode{js: m.js}
		}
	}
	q.had = map[string]bool{}
	if g.old != nil {
		for k := range g.old.pieces {
			q.had[path.Join(g.old.in, k+".js")] = true
		}
	}
	for src := range g.brought {
		q.had[src] = true
	}
	q.plan = g.planWith(q.pieces)
	worlds, monsters, weapons, _, _ := q.plan.counts(false)
	if worlds == 0 || monsters == 0 || weapons == 0 {
		return nil
	}
	if g.old == nil {
		if _, ok := q.pieces["hero"]; !ok {
			return nil
		}
		if _, ok := q.pieces["world-"+q.plan.Worlds[0].ID]; !ok {
			return nil
		}
		return q
	}
	if g.asWas {
		q.plan, q.redone = g.asChanged(q.plan, best), map[string]bool{}
		for k := range best {
			q.redone[k] = true
		}
		return q
	}
	worlds, monsters, weapons, bosses, wares := q.plan.counts(true) // is there anything new in it?
	if worlds+monsters+weapons+bosses+wares+len(onlyNew(q.plan.Pickups)) == 0 {
		return nil
	}
	return q
}

// planWith is the plan with only what there are pieces for.
func (g *gameWork) planWith(pieces gamePieces) *gamePlan {
	return g.thePlan().without(func(key string) bool { _, ok := pieces[key]; return ok })
}

// broken takes the pieces that broke while it was played out of the next version. What was there before is theirs: it's only
// noted, for the reply.
func (g *gameWork) broken(best map[string]*gameMade, played *gamePlayed) (ours bool) {
	var theirs []gameBroke
	for _, b := range played.broke {
		if g.leaves(best, b.Key, &b) {
			ours = true
		} else {
			theirs = append(theirs, b)
		}
	}
	played.broke = nil
	g.mu.Lock()
	g.theirs = theirs
	g.mu.Unlock()
	return ours
}

// leaves takes a piece that broke out of the next version and notes why, so that it's mended. false: it isn't one of ours.
func (g *gameWork) leaves(best map[string]*gameMade, key string, b *gameBroke) bool {
	m := best[key]
	if m == nil {
		return false
	}
	t := &gameTrial{lines: strings.Split(m.js, "\n")}
	t.bad("breaks", gameLineIn(key, b.Stack), gameBrokeJoined+" in %s: %s", firstOf(b.Where, "a step"), b.Message)
	g.mu.Lock()
	m.faults = append(m.faults, t.faults...)
	g.mu.Unlock()
	delete(best, key)
	return true
}

// brokeJoined is whether it broke in the joined game, and nobody has mended it yet.
func (m *gameMade) brokeJoined() bool {
	return slices.ContainsFunc(m.faults, func(f gameFault) bool { return strings.HasPrefix(f.text, gameBrokeJoined) })
}

const gameBrokeJoined = "In the joined game it breaks"

// hung takes the piece out that keeps the game from going on, when it's known which one that is.
func (g *gameWork) hung(best map[string]*gameMade, err error) (found bool) {
	for _, h := range hangsIn(err) {
		for key := range best {
			if strings.Contains(h.where, key+".js") {
				found = g.leaves(best, key, &gameBroke{Key: key, Where: "a loop without an end", Message: h.Error(), Stack: h.where}) || found
				break
			}
		}
	}
	return found
}

// hangsIn is all the pages that hung, of the several that played at once.
func hangsIn(err error) (out []*gameHangs) {
	switch x := err.(type) {
	case nil:
	case *gameHangs:
		out = append(out, x)
	case interface{ Unwrap() []error }:
		for _, e := range x.Unwrap() {
			out = append(out, hangsIn(e)...)
		}
	case interface{ Unwrap() error }:
		out = hangsIn(x.Unwrap())
	}
	return out
}

// faultyIn is the piece a fault of the finished page names.
func (g *gameWork) faultyIn(faults []string, best map[string]*gameMade) string {
	for _, f := range faults {
		for key := range best {
			if strings.Contains(f, key+".js") {
				return key
			}
		}
	}
	return ""
}

func (g *gameWork) opens(ctx context.Context, laid *gameLaid) ([]string, error) {
	dir, err := os.MkdirTemp(g.dir, "version-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := laid.write(ctx, dir, false); err != nil {
		return nil, err
	}
	if laid.from != "" {
		laid.goAlong(ctx, dir, map[string][]byte{})
		if err := laid.write(ctx, dir, false); err != nil {
			return nil, err
		}
	}
	return gameOpens(ctx, dir, nil)
}

// even is the numbers of a game nobody could play: easier than even, so that somebody gets through.
func (g *gameWork) even(laid *gameLaid) *gameTune {
	t := laid.begins()
	for i, w := range laid.plan.Worlds {
		if !t.hand["hard:"+w.ID] {
			t.hard[i] = .85
		}
	}
	for _, b := range laid.plan.allBosses() {
		if _, ok := t.boss[b.ID]; !ok {
			t.boss[b.ID] = gameBossTune{HP: 35, Ease: .8}
		}
	}
	return t
}

// worse is why a version doesn't take the place of the one in the chat, or of the game that's there, "" when it does.
func (g *gameWork) worse(v *gameVersion, faults []string) string {
	if len(faults) > 0 {
		return faults[0]
	}
	switch {
	case v.played == nil: // nobody can play here
	case g.old != nil && !v.played.plays():
		return "in one of its worlds more than half fell"
	case g.shown != nil && v.played.worst() < .25 && v.played.worst() < g.shown.played.worst():
		return "hardly anybody would get through one of its worlds"
	}
	if g.shown != nil && len(v.pieces) < len(g.shown.pieces) {
		return "it has less in it"
	}
	return ""
}

// show puts a version into the chat. What somebody has in the folder isn't written over: their pieces stay, what they
// changed in the three files every version writes goes along (hands), and as it was it's kept beside (keepsBefore).
func (g *gameWork) show(laid *gameLaid, v *gameVersion, name string) {
	dir, err := os.MkdirTemp(g.dir, "shown-*")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	if laid.tune == nil || g.blind.Load() {
		laid = laid.with(laid.plan, g.even(laid))
	}
	if g.hands() { // they changed something while it was played
		laid = laid.with(g.asChanged(g.planWith(laid.pieces), g.best()), laid.tune.clone())
		laid.index = g.page
		for name, x := range g.hand {
			laid.tune.put(laid.plan, name, x)
		}
	}
	files, err := laid.files(false)
	if err != nil {
		log.Printf("hydra: a version of the game couldn't be written: %v", err)
		return
	}
	folder, made := g.place()
	there, before := "", map[string][]byte{} // where it goes when a game is there already, and what's there of these files
	switch {
	case made > 0:
		there = folder
	case g.old != nil && g.moves:
		laid.goAlong(g.l.ctx, dir, files)
	case g.old != nil:
		there = g.old.from
	}
	if there != "" && g.old != nil && !isGame(there) { // only what's new would come into a new one by that name
		g.last = "its folder was moved, renamed or deleted while this was made"
		return
	}
	if there != "" {
		whole := isGame(there)
		for name, b := range files {
			now, err := readReal(filepath.Join(there, filepath.FromSlash(name)))
			if err == nil {
				before[name] = now
			}
			was, ours := g.brought[name]
			switch written := slices.Contains(gameWritten, name); {
			case name == "index.html": // what's shown has to be among them
			case err == nil && bytes.Equal(now, b), laid.pieces[strings.TrimSuffix(path.Base(name), ".js")].file != nil,
				!written && ours && err == nil && gameSum(now) != was,       // theirs from now on
				!written && ours && whole && errors.Is(err, fs.ErrNotExist): // they took it away
				delete(files, name)
			}
		}
		if err := g.keepsBefore(there, files); err != nil {
			g.last = "no copy of what was there could be put into `" + gameBefore + "`: " + strings.TrimSuffix(osWords(err), ".")
			return
		}
	}
	if err = writeGameFiles(dir, files); err == nil {
		err = g.l.app.runBrings(context.Background(), g.l.run, runBrought{Folder: dir, Show: []string{"index.html"}})
	}
	if err != nil {
		g.torn = !g.takesBack(there, files, before)
		g.l.app.logRun(g.l.run, err)
		g.last = "it couldn't be put into the chat's folder: " + strings.TrimSuffix(err.Error(), ".")
		return
	}
	g.keepsTwo(there)
	for name, b := range files {
		g.brought[name] = gameSum(b)
	}
	folder, _ = g.place()
	g.was = seeGame(func(name string) []byte {
		if b, ok := files[name]; ok {
			return b
		}
		b, _ := readReal(filepath.Join(folder, name))
		return b
	})
	g.page = g.was.file["index.html"]
	g.mu.Lock()
	g.shown = v
	g.mu.Unlock()
	worlds, monsters, _, _, _ := laid.plan.counts(false)
	phase := map[int]string{0: "pieces", 1: "pieces", 2: "play", 3: "mend"}[v.rank]
	g.l.phase(phase, 0, withClicks(fmt.Sprintf("%s can be played: %s and %s", name, countOf(worlds, "world", "worlds"), countOf(monsters, "monster", "monsters"))))
}

// takesBack puts a folder back as it was when a version could only be copied into it in part: the disk is full, a file can't
// be written. Half of a version is no game. false: not all of it could be put back.
func (g *gameWork) takesBack(folder string, files, before map[string][]byte) bool {
	if folder == "" {
		return true
	}
	for name := range files { // first what's new: that makes room
		if at := filepath.Join(folder, filepath.FromSlash(name)); before[name] == nil {
			if st, err := os.Lstat(at); err == nil && st.Mode().IsRegular() {
				_ = os.Remove(at)
			}
		}
	}
	for name, b := range before { // what's as it was needn't be written: it may be what can't be
		if now, err := readReal(filepath.Join(folder, filepath.FromSlash(name))); files[name] == nil || err == nil && bytes.Equal(now, b) {
			delete(before, name)
		}
	}
	if err := writeGameFiles(folder, before); err != nil {
		log.Printf("hydra: the game couldn't be put back as it was: %v", err)
		return false
	}
	if n := len(g.kept); n > 0 && g.keptNow {
		_ = os.RemoveAll(filepath.Join(folder, gameBefore, g.kept[n-1]))
		g.kept = g.kept[:n-1]
	}
	return true
}

// asBefore says of a folder whose game stays as it was that it does, or where the files are that couldn't be put back.
func (g *gameWork) asBefore() string {
	if n := len(g.kept); g.torn && n > 0 {
		return fmt.Sprintf(" Some of its files are the new ones all the same, since not all could be put back: as they were, they're in `%s/%s`.", gameBefore, g.kept[n-1])
	}
	return " Nothing in its folder was changed."
}

// place is the folder the run's versions are in, and how many there have been.
func (g *gameWork) place() (folder string, made int) {
	if s, err := g.l.app.sessions.Get(g.l.run); err == nil {
		if r := longRunOf(s); r != nil {
			return r.Folder, r.Made
		}
	}
	return "", 0
}

// ---------- mended ----------

// mend has what a program still finds put right, and what never came made. A version is kept only when it has fewer
// faults and none that's new.
func (g *gameWork) mend() {
	best := g.best()
	var missing []gameJob
	for _, k := range g.newKeys() {
		if best[k] == nil {
			missing = append(missing, gameJob{k, 9})
		}
	}
	var faulty []*gameMade
	for k, m := range best {
		if g.thePlan().names(k) && slices.ContainsFunc(m.faults, func(f gameFault) bool {
			return f.line > 0 && f.key != "drowns" || f.key == "breaks" || strings.HasPrefix(f.key, "lacks")
		}) && !g.blind.Load() {
			faulty = append(faulty, m)
		}
	}
	slices.SortFunc(faulty, func(a, b *gameMade) int { return 100*(len(b.faults)-len(a.faults)) + strings.Compare(a.key, b.key) })
	if len(missing)+len(faulty) == 0 {
		g.l.phase("mend", 0, "")
		g.l.phaseOver("mend")
		return
	}
	g.l.phase("mend", len(missing)+len(faulty), "")
	defer g.l.phaseOver("mend")
	until := gameUntil(4*g.longest(9000), 6*time.Minute, time.Hour)
	better := 0
	jobs := []hydraJob[*gameMade]{}
	takes := func(m *gameMade) {
		if m != nil {
			g.mu.Lock()
			g.made[m.key] = []*gameMade{m}
			g.mu.Unlock()
			better++
		}
	}
	for _, m := range faulty {
		jobs = append(jobs, hydraJob[*gameMade]{Key: m.key, Done: takes, Do: func(ctx context.Context, on hydraLane) (*gameMade, error) { return g.mended(ctx, on, m) }})
	}
	for _, j := range missing {
		jobs = append(jobs, hydraJob[*gameMade]{Key: j.key, Done: takes, Do: func(ctx context.Context, on hydraLane) (*gameMade, error) { return g.piece(ctx, on, "mend", j, until) }})
	}
	hydraShare(g.l, hydraPool{Tries: 2, Until: until}, jobs)
	if better > 0 && !g.l.stopped() {
		g.l.phase("mend", 0, "What was mended is played once more")
		g.join(3, "The finished game")
	}
}

// mended shows somebody a piece with what's wrong in it. nil: it came back no better.
func (g *gameWork) mended(ctx context.Context, on hydraLane, m *gameMade) (*gameMade, error) {
	kind, id := gamePieceOf(m.key)
	how := g.thePlan().contract(m.key)
	if kind != "music" && kind != "effects" {
		how = gameShapes + "\n\n" + how
	}
	if id != "" {
		how += fmt.Sprintf("\nThe id in the first line stays %q.", id)
	}
	said, err := g.l.send(ctx, on, hydraPrompt{Phase: "mend", Title: "Mending: " + g.thePlan().titleOf(m.key), Doing: "writing", Words: fmt.Sprintf(gameMendWords, how, m.js, faultLines(m.faults, 5)), Most: g.most(on, 4000)})
	if err != nil {
		return nil, err
	}
	now := g.tried(ctx, gameJob{m.key, m.try}, gameCodeOf(said.Text), 2)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	was := m.gameTried
	if m.brokeJoined() {
		was.stage = 1 // it can't be in the game as it is
	}
	if !betterTry(was, now.gameTried) || !usable(now.gameTried) {
		g.l.says(said.Chat, "no better")
		return nil, nil
	}
	g.l.says(said.Chat, now.says(0))
	if now.at != "" {
		g.shows(said.Chat, g.thePlan().titleOf(m.key), now.at)
	}
	return now, nil
}

// ---------- the end ----------

// end is the reply: what the game is, how it's played, what's in it, where its files are. A program puts it together from
// the plan and what was measured, and says only what's so of the version that's in the chat.
func (g *gameWork) end(err error) hydraEnd {
	g.beside.Wait()
	stopped := g.l.stopped()
	v := g.shown
	if v == nil {
		why := g.last
		if err != nil {
			why = err.Error()
		}
		if stopped {
			why = "it was stopped before anything could be played"
		}
		if g.old != nil {
			return hydraEnd{Text: "The game stays as it was: " + firstOf(why, "nothing new came that works in it") + "." + g.asBefore(), Says: "Nothing was added"}
		}
		if stopped {
			return hydraEnd{Says: "It was stopped before anything could be played"}
		}
		return hydraEnd{Why: "No game came of it: " + firstOf(why, "nothing came that works") + "."}
	}
	return hydraEnd{Text: g.reply(v, stopped), Says: g.line(v)}
}

// line is what stands under the block's title.
func (g *gameWork) line(v *gameVersion) string {
	p, more := v.plan, ""
	if g.old != nil {
		more = "more "
	}
	worlds, monsters, weapons, bosses, wares := p.counts(g.old != nil)
	var out []string
	if p.Shop != nil && (p.Shop.isNew || g.old == nil) {
		out, wares = append(out, "a shop"), 0
	}
	for _, x := range []struct {
		n         int
		one, many string
	}{{wares, "thing to buy", "things to buy"}, {bosses, "boss", "bosses"}, {weapons, "weapon", "weapons"}, {monsters, "monster", "monsters"}, {worlds, "world", "worlds"}} {
		if x.n > 0 {
			out = append(out, countOf(x.n, more+x.one, more+x.many))
		}
	}
	if len(out) == 0 {
		return "It has more in it"
	}
	slices.Reverse(out) // the largest first
	return andList(out[:min(4, len(out))])
}

func gameNames[T interface{ called() string }](list []T) string {
	var out []string
	for _, x := range list {
		out = append(out, x.called())
	}
	return andList(out)
}

func (n *gameNamed) called() string { return n.Name }

func onlyNew[T interface{ fresh() bool }](list []T) (out []T) {
	for _, x := range list {
		if x.fresh() {
			out = append(out, x)
		}
	}
	return out
}

func (n *gameNamed) fresh() bool { return n.isNew }

func (g *gameWork) reply(v *gameVersion, stopped bool) string {
	p := v.plan
	var b strings.Builder
	say := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }
	if stopped {
		say("It was stopped, so this is as far as it came. ")
	}
	if g.old == nil {
		say("**%s** is a pixel art game. %s\n\n", p.Title, sentence(p.Story))
		say("**What's in it:** %s", sentence(g.inIt(p)))
	} else {
		say("**%s** has more in it now. %s\n\n", p.Title, sentence(p.newest()))
		say("**What's new:** %s What was there is as it was.", sentence(g.inIt(p)))
	}
	if left := g.missing(p); left != "" {
		say(" %s", left)
		if v.rank < 2 && !stopped && g.last != "" {
			say(" A version with more in it was made, and it isn't here because of this: %s.", strings.TrimSuffix(g.last, "."))
		}
	}
	if len(g.want.less) > 0 {
		say(" You asked for %s, and that's more than is made in one go: write that you want more of them, and it goes on from here.", andList(g.want.less))
	}
	for _, x := range g.want.notes {
		say(" %s", x)
	}
	if v.played != nil && len(v.played.eased) > 0 {
		say(" %s a little easier than before, now that somebody new lives there.", andList(v.played.eased)+map[bool]string{true: " is", false: " are"}[len(v.played.eased) == 1])
	}
	if n := len(g.nofile); n > 0 {
		say(" `%s` isn't there%s, so a plain box stands in for it.", g.nofile[0], map[bool]string{true: ", and " + countOf(n-1, "other file isn't", "others aren't")}[n > 1])
	}
	if s := g.keptWords(); s != "" {
		say("%s", s)
	}
	if c := g.old.changeIn(g.goal); c != "" {
		say(" What's to be different about what was there (“%s”) isn't done yet: write that in a message of its own.", c)
	}
	if len(g.lacks) > 0 {
		say(" No plan had all you asked for: %s less than that. Write that you want more of them, and they're added.", andList(g.lacks))
	}
	say("\n\n**How it's played:** the hero runs by himself. Space jumps, and once more in the air jumps higher; X shoots for as long as you hold it. With a mouse or a finger the left half of the picture jumps and the right half shoots. P is a pause, M turns the sound off. After a fall you can begin the same world again.")
	if len(p.Wares) > 0 {
		say(" Between two worlds the arrows and Space buy something, or a click or a tap.")
	}
	b.WriteString("\n\n" + g.triedOut(v))
	for _, x := range g.theirs {
		say(" Something that was there before breaks, and was left as it is: `%s`, %s.", strings.TrimPrefix(g.old.in+"/"+x.Key+".js", "/"), firstOf(map[bool]string{true: fmt.Sprintf("line %d (%s)", gameLineIn(x.Key, x.Stack), x.Message)}[gameLineIn(x.Key, x.Stack) > 0], x.Message))
	}
	if len(g.had) > 0 && len(g.theirs) == 0 {
		say(" Something was wrong with it before, and was left as it is: %s.", strings.TrimSuffix(g.had[0], "."))
	}
	say("\n\n**Its files** are in this chat's folder. `index.html` is the game. Each thing has a file of its own%s, and `plan.js` and `tune.js` hold the names and how hard it is, so one thing can be changed by hand. With Hydra on, write here what else you want in it, like two more worlds, or what's to be different, like a red coat for the hero.", g.example(p))
	return b.String()
}

// inIt is what there is, or what's new.
func (g *gameWork) inIt(p *gamePlan) string {
	more := g.old != nil
	worlds, monsters, weapons, pickups, bosses, wares := p.Worlds, p.Monsters, p.Weapons, p.Pickups, p.allBosses(), p.Wares
	if more {
		worlds, monsters, weapons, pickups, bosses, wares = onlyNew(worlds), onlyNew(monsters), onlyNew(weapons), onlyNew(pickups), onlyNew(bosses), onlyNew(wares)
	}
	var out []string
	add := func(n int, one, many, names string) {
		if n > 0 {
			s := countOf(n, one, many)
			if names != "" {
				s += " (" + names + ")"
			}
			out = append(out, s)
		}
	}
	add(len(worlds), "world", "worlds", gameNames(worlds))
	add(len(monsters), "monster", "monsters", "")
	add(len(weapons), "weapon", "weapons", gameNames(weapons))
	add(len(pickups), "thing to pick up", "things to pick up", "")
	add(len(bosses), "boss", "bosses", gameNames(bosses))
	if p.Shop != nil && (p.Shop.isNew || !more) {
		out = append(out, fmt.Sprintf("a shop between two worlds, %s, with %s to buy for the %s you collect", p.Shop.Name, countOf(len(p.Wares), "thing", "things"), p.Money.Name))
	} else {
		add(len(wares), "thing to buy", "things to buy", gameNames(wares))
	}
	return andList(out)
}

// missing is what was planned and isn't there.
func (g *gameWork) missing(p *gamePlan) string {
	there := map[string]bool{}
	for _, k := range p.keys() {
		there[k] = true
	}
	var out []string
	for _, k := range g.thePlan().keys() {
		if kind, _ := gamePieceOf(k); !there[k] && kind != "music" && kind != "effects" {
			out = append(out, strings.TrimPrefix(strings.TrimPrefix(g.thePlan().titleOf(k), "To pick up: "), "To buy: "))
		}
	}
	if len(out) == 0 {
		return ""
	}
	return "Planned and not there: " + andList(out) + "."
}

// triedOut is what a program measured of the version that's shown.
func (g *gameWork) triedOut(v *gameVersion) string {
	p := v.played
	switch {
	case p == nil && chromePath() == "":
		return "**Not tried out:** there's no Chrome on this computer to play it in" + getChrome() + ", so nobody has checked it. A piece that breaks is left out by itself, and the game goes on."
	case p == nil:
		return "**Not tried out:** the hidden browser doesn't start on this computer just now, so nobody has checked it. A piece that breaks is left out by itself, and the game goes on."
	case p.of == 0:
		return "**Tried out:** the page opens and begins, but nobody could play it to its end."
	}
	s := fmt.Sprintf("**Tried out:** a program with a person's hands played it from the beginning %d times and got to the end %d times. Such a game takes it about %s.", p.of, p.won, gameMinutesWords(p.middle))
	if p.bare != nil {
		s += " It's made for somebody who buys things on the way."
	}
	return s
}

// gameShut stands under a reply of a model that has no tools, in a chat with a game: it sees nothing of the game's files.
// What helps comes behind it, and with Hydra on that's to say what's wanted.
const (
	gameShut       = "This model is told what's in the game, but it can't open or change its files."
	gameShutSwitch = " To have something in the game changed, or more put into it, switch on Hydra, or Let it use this computer (Session, Connectors), and write that again."
	gameShutSay    = " To have something in the game changed, or more put into it, say what and how, as in \"make the hero's coat red\" or \"add a world on the moon\": then Hydra does it."
)

func gameMinutesWords(secs float64) string {
	if n := int(secs/60 + .5); n > 1 {
		return fmt.Sprintf("%d minutes", n)
	}
	return "a minute"
}

// example names one of the files.
func (g *gameWork) example(p *gamePlan) string {
	in := gameIn
	if g.old != nil {
		in = g.old.in
	}
	for _, m := range p.Monsters {
		if m.isNew {
			return fmt.Sprintf(" (`%s` is %s)", strings.TrimPrefix(in+"/monster-"+m.ID+".js", "/"), m.Name)
		}
	}
	return ""
}
