package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// byHand changes a file of a game as somebody would.
func byHand(t *testing.T, dir, name, from, to string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || !strings.Contains(string(b), from) {
		t.Errorf("%s doesn't have %q: %v\n%s", name, from, err, b)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Replace(string(b), from, to, 1)), 0o644); err != nil {
		t.Error(err)
	}
}

// keptIn is the copies in a game's folder: their folders, and the files in the newest.
func keptIn(t *testing.T, dir string) (stamps []string, files map[string]string) {
	t.Helper()
	entries, _ := os.ReadDir(filepath.Join(dir, gameBefore))
	for _, e := range entries {
		stamps = append(stamps, e.Name())
	}
	if len(stamps) > 0 {
		files = readAll(t, filepath.Join(dir, gameBefore, stamps[len(stamps)-1]))
	}
	return stamps, files
}

func gameReply(s *Session) string { return s.Messages[len(s.Messages)-1].Content }

// What somebody changed in the three files every version writes: the page with a start of their own, words of their own in
// the plan, who lives where, how hard it is. It all stays, and what can't go along, like a comment, is in the copy.
func TestWhatSomebodyChangedStays(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	byHand(t, dir, "index.html", "<script>FRAME.start(", "<h1 id=\"mine\">For Alex</h1>\n<script type=\"text/javascript\">\n// my own start\nwindow.mine = 1;\nFRAME.start(")
	byHand(t, dir, "index.html", "background: #07080d", "background: #102030")
	byHand(t, dir, "index.html", "<script src=\"pieces/pickup-alba-gift-b.js\"></script>\n", "") // they want it no more
	byHand(t, dir, "plan.js", "window.PLAN = {", "// my own note\nwindow.PLAN = {\n \"credits\": \"Alex\",")
	byHand(t, dir, "plan.js", "\"name\": \"Alba Beast B\",", "\"name\": \"Alba Beast B\", \"speed\": 7,")
	b, _ := os.ReadFile(filepath.Join(dir, "plan.js"))
	alone := strings.ReplaceAll(strings.ReplaceAll(string(b), "\"worlds\": [\n    \"alba-place-a\",\n    \"alba-place-b\"\n   ]", "\"worlds\": [\"alba-place-a\"]"), "\"worlds\": [\n    \"alba-place-b\",\n    \"alba-place-a\"\n   ]", "\"worlds\": [\"alba-place-b\"]")
	if err := os.WriteFile(filepath.Join(dir, "plan.js"), []byte(alone), 0o644); err != nil {
		t.Fatal(err)
	}
	byHand(t, dir, "tune.js", `"hearts": 3`, `"hearts": 5 /* I need them */`)
	byHand(t, dir, "tune.js", `"hard": [0.85,0.85]`, `"hard": [0.5,1.8]`)
	before := readAll(t, dir)
	was, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if was.plan.livingIn("alba-place-a") > 2 || was.plan.livingIn("alba-place-b") > 2 {
		t.Fatalf("not as it was meant: %s", was.plan.inWords())
	}

	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more weapon"}, nil)
	after := readAll(t, dir)
	for name, wants := range map[string][]string{
		"index.html": {`<h1 id="mine">For Alex</h1>`, "// my own start\nwindow.mine = 1;\nFRAME.start(", "background: #102030", `<script src="pieces/weapon-brix-tool-a.js"></script>`},
		"plan.js":    {`"credits": "Alex"`, `"speed": 7`, `"Brix Tool A"`},
		"tune.js":    {`"hearts": 5`, `"hard": [0.5,1.8]`},
	} {
		for _, want := range wants {
			if !strings.Contains(after[name], want) {
				t.Errorf("%s doesn't have %q:\n%s", name, want, after[name])
			}
		}
	}
	if strings.Contains(after["index.html"], "pickup-alba-gift-b.js") {
		t.Error("what somebody took out of the page is back in it")
	}
	if i, k := strings.Index(after["index.html"], "weapon-brix"), strings.Index(after["index.html"], "// my own start"); i > k {
		t.Error("the new piece comes after the game has begun")
	}
	now, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range was.plan.Monsters {
		if o := now.plan.monster(m.ID); o == nil || !slices.Equal(o.Worlds, m.Worlds) {
			t.Errorf("%s lives somewhere else now: %+v", m.Name, o)
		}
	}
	stamps, kept := keptIn(t, dir)
	if len(stamps) != 1 || kept["plan.js"] != before["plan.js"] || kept["tune.js"] != before["tune.js"] || kept["index.html"] != before["index.html"] {
		t.Errorf("no copy of it as it was: %q, %d files", stamps, len(kept))
	}
	if want := "`plan.js` and `tune.js` had to be written anew. What you changed there is taken over, and word for word they're in `before/" + stamps[0] + "`."; r.State != "done" || !strings.Contains(gameReply(s), want) {
		t.Errorf("%s: it doesn't say %q:\n%s", r.State, want, gameReply(s))
	}

	// again, and again: only the last two copies stay, and nothing is said when nothing was changed by hand
	for _, message := range []string{"One more weapon", "A new weapon, please"} {
		time.Sleep(1100 * time.Millisecond) // the copies are known by the second
		s, r = gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: message}, nil)
	}
	if stamps, _ = keptIn(t, dir); len(stamps) != 2 || strings.Contains(gameReply(s), gameBefore+"/") {
		t.Errorf("%d copies are left, %s: %s", len(stamps), r.State, gameReply(s))
	}
}

// The numbers somebody has set stay when a robot plays it for more: how hard a world is, what a boss takes, how quick
// somebody is, the prices.
func TestTheRobotLeavesTheirNumbers(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	byHand(t, dir, "tune.js", `"hard": [0.85,0.85]`, `"hard": [0.5,1.8]`)
	byHand(t, dir, "tune.js", `"boss": {"alba-giant-a":{"hp":35,"ease":0.8}}`, `"boss": {"alba-giant-a":{"hp":150,"ease":1.3}}`)
	byHand(t, dir, "tune.js", `"slow": {}`, `"slow": {"alba-beast-a":0.4}`)
	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more weapon, and one more monster in the first world"}, nil)
	tune := readAll(t, dir)["tune.js"]
	for _, want := range []string{`"hard": [0.5,1.8]`, `"alba-giant-a":{"hp":150,"ease":1.3}`, `"slow": {"alba-beast-a":0.4`} {
		if !strings.Contains(tune, want) {
			t.Errorf("%s is gone:\n%s", want, tune)
		}
	}
	if r.State != "done" || !strings.Contains(gameReply(s), "has more in it now") {
		t.Errorf("%s: %s", r.State, gameReply(s))
	}
	// one they made too hard for the robot keeps nothing new out
	byHand(t, dir, "tune.js", `"hard": [0.5,1.8]`, `"hard": [0.5,3]`)
	s, r = gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more world."}, nil)
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h := g.tune.hard; r.Made != 1 || len(h) != 3 || h[1] != 3 || g.tune.boss["brix-giant-a"].HP == 0 || g.tune.boss["alba-giant-a"].HP != 150 {
		t.Errorf("brought %d times, the worlds are %v hard, %+v: %s", r.Made, h, g.tune.boss, gameReply(s))
	}
}

// Somebody plays the first version and changes a name, a number and the page while the rest is still being made.
func TestHandsWhileAGameIsMade(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	changed := make(chan bool)
	stand := &gameStand{before: func(ctx context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.Contains(q.Title, "The boss") {
			select {
			case <-changed:
			case <-ctx.Done():
			}
		}
		return ctx.Err()
	}}
	s, r := gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, func(l *hydraLead) {
		defer close(changed)
		for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			now, _ := a.sessions.Get(l.run)
			if run := longRunOf(now); run.Made > 0 {
				byHand(t, run.Folder, "plan.js", `"name": "Alba Beast A"`, `"mood": "grim", "name": "Bert"`)
				byHand(t, run.Folder, "tune.js", `"hearts": 3`, `"hearts": 9 /* nine lives */`)
				byHand(t, run.Folder, "tune.js", `"hard": [0.85,0.85]`, `"hard": [0.6,0.85]`)
				byHand(t, run.Folder, "index.html", "#07080d", "#102030")
				byHand(t, run.Folder, "frame.js", "// ---- letters", "// mine\n// ---- letters")
				return
			}
		}
		t.Error("no first version came")
	})
	files := readAll(t, r.Folder)
	for name, wants := range map[string][]string{"plan.js": {`"name": "Bert"`, `"mood": "grim"`, `"Alba Giant A"`}, "tune.js": {`"hearts": 9`, `"hard": [0.6,0.85]`}, "index.html": {"#102030", "boss-alba-giant-a.js"}, "frame.js": {"// mine\n"}, "pieces/boss-alba-giant-a.js": {"boss("}} {
		for _, want := range wants {
			if !strings.Contains(files[name], want) {
				t.Errorf("%s: %q is gone", name, want)
			}
		}
	}
	if !strings.Contains(gameReply(s), "`pieces/monster-alba-beast-a.js` is Bert") {
		t.Errorf("the reply doesn't know the new name: %s", gameReply(s))
	}
	if _, kept := keptIn(t, r.Folder); r.Made != 2 || !strings.Contains(kept["tune.js"], "nine lives") || !strings.Contains(gameReply(s), "`tune.js` had to be written anew") {
		t.Errorf("brought %d times, kept %d files: %s", r.Made, len(kept), gameReply(s))
	}

	// and one who is in the middle of a line as the next version comes finds their file in the copy
	changed = make(chan bool)
	s, r = gameAsksFor(t, a, stand, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, func(l *hydraLead) {
		defer close(changed)
		for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			now, _ := a.sessions.Get(l.run)
			if run := longRunOf(now); run.Made > 0 {
				byHand(t, run.Folder, "plan.js", `"name": "Alba Beast A",`, `"name": "Bert`)
				return
			}
		}
	})
	stamps, kept := keptIn(t, r.Folder)
	if len(stamps) != 1 || !strings.Contains(kept["plan.js"], `"name": "Bert`) || !strings.Contains(readAll(t, r.Folder)["plan.js"], "Alba Giant A") {
		t.Fatalf("%q: %s", stamps, kept["plan.js"])
	}
	if want := "`plan.js` couldn't be read while this was made (a comma, a quote or a bracket is wrong), so the last changes there aren't in the game. As you had it, it's in `before/" + stamps[0] + "`."; !strings.Contains(gameReply(s), want) {
		t.Errorf("it doesn't say %q:\n%s", want, gameReply(s))
	}
}

// A file that can't be read, or a page that begins no game any more, ends it before anybody has worked. A hero whose file
// was taken away doesn't: the game goes on without it too.
func TestAGameThatCannotBeAddedTo(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	for _, x := range []struct{ file, from, to, says string }{
		{"tune.js", `"hearts": 3,`, `"hearts": 7`, "its tune.js can't be read: a comma, a quote or a bracket in it is wrong"},
		{"plan.js", `"title": "Alba Run",`, `"title": "Alba Run"`, "its plan.js can't be read: a comma, a quote or a bracket in it is wrong"},
		{"index.html", "", "", "its index.html has no script any more that begins the game"},
	} {
		chat, dir := smallGame(t, a)
		if x.from == "" {
			if err := os.WriteFile(filepath.Join(dir, x.file), []byte("<h1>Soon</h1>"), 0o644); err != nil {
				t.Fatal(err)
			}
		} else {
			byHand(t, dir, x.file, x.from, x.to)
		}
		before := readAll(t, dir)
		stand := &gameStand{}
		s, r := gameAsksFor(t, a, stand, chat, chatReq{Message: "One more weapon."}, nil)
		if len(stand.asked) > 0 || !strings.Contains(r.Says+gameReply(s), x.says) || !reflect.DeepEqual(readAll(t, dir), before) {
			t.Errorf("%s: %d answers, %q", x.file, len(stand.asked), r.Says)
		}
	}
	chat, dir := smallGame(t, a)
	if err := os.Rename(filepath.Join(dir, "pieces", "hero.js"), filepath.Join(dir, "pieces", "hero-old.js")); err != nil {
		t.Fatal(err)
	}
	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more world."}, nil)
	files := readAll(t, dir)
	if r.State != "done" || files["pieces/world-brix-place-a.js"] == "" || files["pieces/hero.js"] != "" || files["pieces/hero-old.js"] == "" || !strings.Contains(gameReply(s), "`pieces/hero.js` isn't there") {
		t.Errorf("%s: %s", r.State, gameReply(s))
	}
}

// A chat with two games: the one the message names gets it, else the newest.
func TestTwoGamesInOneChat(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, first := smallGame(t, a)
	s, err := a.sessions.Get(chat)
	if err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(s.Folder, "Sea")
	copied := map[string][]byte{}
	for name, b := range readAll(t, first) {
		copied[name] = []byte(b)
	}
	if err := writeGameFiles(second, copied); err != nil {
		t.Fatal(err)
	}
	byHand(t, second, "plan.js", `"title": "Alba Run"`, `"title": "Sea Run"`)
	at := time.Now()
	s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: "Another one", At: at}, SessionMessage{Role: "assistant", Content: "Here", At: at, LongRun: &LongRun{Hydra: true, Kind: "hydra-game", State: "done", Began: at, Folder: second, Made: 1}})
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	for message, want := range map[string]string{
		"One more world for Alba Run, the first game, please.": first, "one more world for the first game": first, "Noch eine Welt für das erste Spiel": first,
		"One more world": second, "Two monsters for SEA RUN": second, "more monsters for the second game, please": second, "my first game ever! Add a shop": first,
	} {
		if got := gameOfChat(s, message); got != want {
			t.Errorf("%q: %s", message, got)
		}
	}
	if m := messageBefore(s, second); m != "Another one" {
		t.Errorf("the second game was made for %q", m)
	}
	other := readAll(t, second)
	_, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more world for Alba Run, please."}, nil)
	if r.State != "done" || r.Folder != first || !strings.Contains(readAll(t, first)["plan.js"], "Brix Place A") || !reflect.DeepEqual(readAll(t, second), other) {
		t.Errorf("%s in %s", r.State, r.Folder)
	}
}

// Before anybody works for it, it's tried whether anything can be written where the game will go.
func TestAFolderNothingCanBeWrittenIn(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nobody can keep this one out")
	}
	noChrome(t)
	a := gameApp(t)
	s := a.sessions.New()
	s.Title, s.Folder = "A pixel game", filepath.Join(t.TempDir(), "locked")
	if err := os.Mkdir(s.Folder, 0o555); err != nil {
		t.Fatal(err)
	}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(s.Folder, 0o755)
	run := func(message string, want int) *LongRun {
		t.Helper()
		l := a.newHydraLead(s.ID, chatReq{Message: message}, message)
		stand := &gameStand{}
		l.lanes, l.send = func() []hydraLane { return gameLanes }, stand.send
		g := newGameWork(l)
		defer g.close()
		now := time.Now()
		if _, err := a.sessions.Edit(s.ID, func(s *Session) {
			s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: message, At: now}, SessionMessage{Role: "assistant", At: now, LongRun: &LongRun{Hydra: true, State: "working", Began: now, Phases: gamePhases(l, "a", "b")}})
		}); err != nil {
			t.Fatal(err)
		}
		end := g.run()
		if len(stand.asked) != want || !strings.Contains(end.Why, "its permissions don't let Chimera at it") || !strings.Contains(end.Why, "nothing was begun") {
			t.Errorf("%d answers: %q", len(stand.asked), end.Why)
		}
		return nil
	}
	run("A pixel game with two worlds, three monsters and one weapon.", 0)
	// the same for a game that's there, also when it's only the folder of its pieces
	for _, in := range []string{"", "pieces"} {
		chat, dir := smallGame(t, a)
		if err := os.Chmod(filepath.Join(dir, in), 0o555); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(filepath.Join(dir, in), 0o755)
		stand := &gameStand{}
		if _, r := gameAsksFor(t, a, stand, chat, chatReq{Message: "One more world"}, nil); len(stand.asked) > 0 || !strings.Contains(r.Says, "Nothing can be written in this chat's folder") {
			t.Errorf("%s: %d answers: %q", in, len(stand.asked), r.Says)
		}
	}
}

// A version that can only be copied in part, for a full disk or a file that can't be written, leaves the game as it was.
func TestAVersionThatCannotBeCopied(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	if err := os.Mkdir(filepath.Join(dir, "pieces", "weapon-brix-tool-a.js"), 0o755); err != nil { // nothing can be written there
		t.Fatal(err)
	}
	before := readAll(t, dir)
	s, r := gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "One more weapon."}, nil)
	if after := readAll(t, dir); !reflect.DeepEqual(after, before) {
		t.Errorf("%d files, and there were %d", len(after), len(before))
	}
	if stamps, _ := keptIn(t, dir); r.Made != 0 || len(stamps) != 0 || !strings.Contains(gameReply(s), "The game stays as it was: it couldn't be put into the chat's folder: pieces/weapon-brix-tool-a.js couldn't be copied") {
		t.Errorf("brought %d times, %q: %s", r.Made, stamps, gameReply(s))
	}
}

// Where in a page the pieces have to be by, however somebody begins the game.
func TestWhereAGameBegins(t *testing.T) {
	for page, want := range map[string]string{
		"<p>\n  <script>FRAME.start(x)</script>":                                                                        "<p>\n",
		"<p>\n<script type=\"module\">\n// mine\nif (y) FRAME . start (x)</script>":                                     "<p>\n",
		"<script src=\"a.js\"></script>\n<SCRIPT>\nlet a = 1;\nFRAME.start(x)</SCRIPT>":                                 "<script src=\"a.js\"></script>\n",
		"<!-- <script>FRAME.start(x)</script> -->\n<script>FRAME.start(y)</script>":                                     "<!-- <script>FRAME.start(x)</script> -->\n",
		"<script src=\"pieces/hero.js\"></script>\n<script src='pieces/effects.js'></script>\n<script src=\"mine.js\">": "<script src=\"pieces/hero.js\"></script>\n<script src='pieces/effects.js'></script>\n",
		"<p>FRAME.start(</p>": "none",
		"<h1>Soon</h1>":       "none",
	} {
		got := "none"
		if at := gameBegins([]byte(page)); at >= 0 {
			got = page[:at]
		}
		if got != want {
			t.Errorf("%q: after %q, not %q", page, got, want)
		}
	}
}

// A Chrome that's there and doesn't start is as none: the whole game comes, and nobody says that its page was opened.
func TestWhenNoChromeStarts(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Skip(err)
	}
	t.Setenv("CHIMERA_CHROME", bad)
	if chromePath() == "" {
		t.Skip("it isn't taken for a Chrome")
	}
	a := gameApp(t)
	s, r := gameAsksFor(t, a, &gameStand{}, "", chatReq{Message: "A pixel game with two worlds, three monsters and one weapon."}, nil)
	files := readAll(t, r.Folder)
	if r.State != "done" || files["pieces/boss-alba-giant-a.js"] == "" || files["pieces/pickup-alba-gift-b.js"] == "" || strings.Contains(gameReply(s), "the page opens") || !strings.Contains(gameReply(s), "**Not tried out:** the hidden browser doesn't start on this computer just now") {
		t.Fatalf("%s, %d files: %s", r.State, len(files), gameReply(s))
	}
	if s, r = gameAsksFor(t, a, &gameStand{}, s.ID, chatReq{Message: "One more world"}, nil); r.State != "done" || readAll(t, r.Folder)["pieces/world-brix-place-a.js"] == "" {
		t.Errorf("%s: %s", r.State, gameReply(s))
	}
}

// What was only read, since no Chrome starts, isn't said to work: not in a new piece's row, nor in a changed one's.
func TestAPieceNobodyTriedIsntSaidToWork(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "chrome")
	if err := os.WriteFile(bad, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Skip(err)
	}
	t.Setenv("CHIMERA_CHROME", bad)
	a := gameApp(t)
	run := make(chan string, 1)
	stand := &gameStand{wish: []string{`{"parts": [{"key": "hero", "different": "His coat is blue."}]}`}, before: func(context.Context, hydraLane, hydraPrompt) error {
		id := <-run
		defer func() { run <- id }()
		return a.changeRun(id, func(r *LongRun, _ *SessionMessage) error {
			for i := len(r.Steps); i < 99; i++ { // the stand-in's answers have no chats of their own: a row for each, as a real run has
				r.Steps = append(r.Steps, RunStep{Chat: fmt.Sprint("chat", i+1), Title: "-", Status: "running"})
			}
			return nil
		})
	}}
	chat := ""
	for _, x := range []struct{ message, says string }{{"A pixel game with two worlds, three monsters and one weapon.", "couldn't be tried"}, {"Make the hero's coat blue", "changed, couldn't be tried"}} {
		s, r := gameAsksBy(t, a, stand, chat, chatReq{Message: x.message}, func(s *Session) *hydraWay {
			return map[bool]*hydraWay{true: hydraGameWay(), false: hydraChangeGameWay(s)}[chat == ""]
		}, func(l *hydraLead) { run <- l.run })
		<-run
		said := []string{}
		for _, st := range r.Steps {
			said = append(said, st.Says)
		}
		if r.State != "done" || !slices.Contains(said, x.says) || strings.Contains(strings.Join(said, " "), "works") {
			t.Errorf("%q: its rows say %q: %s", x.message, said, gameReply(s))
		}
		chat = s.ID
	}
}

// Three versions of the same thing: what somebody changed from one to the next goes into the program's.
func TestWhatChangedGoesIntoTheNewOne(t *testing.T) {
	read := func(s string) (v any) {
		if err := json.Unmarshal([]byte(strings.ReplaceAll(s, "'", `"`)), &v); err != nil {
			t.Fatal(s, err)
		}
		return v
	}
	for name, x := range map[string][4]string{
		"nothing":          {`{'a': 1}`, `{'a': 1}`, `{'a': 2, 'b': 3}`, `{'a': 2, 'b': 3}`},
		"a value":          {`{'a': 1, 'c': 1}`, `{'a': 5, 'c': 1}`, `{'a': 2, 'b': 3, 'c': 4}`, `{'a': 5, 'b': 3, 'c': 4}`},
		"a new word":       {`{'a': 1}`, `{'a': 1, 'mine': [1]}`, `{'a': 2}`, `{'a': 2, 'mine': [1]}`},
		"one taken out":    {`{'a': 1, 'b': 1}`, `{'a': 1}`, `{'a': 2, 'b': 2, 'c': 3}`, `{'a': 2, 'c': 3}`},
		"a row":            {`['a', 'b']`, `['a', 'b', 'x']`, `['a', 'b', 'new']`, `['a', 'b', 'x', 'new']`},
		"a row, less":      {`['a', 'b']`, `['a']`, `['a', 'b', 'new']`, `['a', 'new']`},
		"by their ids":     {`[{'id': 'a', 'n': 1}, {'id': 'b', 'n': 1}]`, `[{'id': 'a', 'n': 7}, {'id': 'b', 'n': 1}]`, `[{'id': 'a', 'n': 1}, {'id': 'b', 'n': 2}, {'id': 'c', 'n': 3}]`, `[{'id': 'a', 'n': 7}, {'id': 'b', 'n': 2}, {'id': 'c', 'n': 3}]`},
		"another order":    {`[{'id': 'a'}, {'id': 'b'}]`, `[{'id': 'b'}, {'id': 'a'}]`, `[{'id': 'a'}, {'id': 'b'}, {'id': 'c'}]`, `[{'id': 'b'}, {'id': 'c'}, {'id': 'a'}]`},
		"one more, a less": {`[{'id': 'a'}, {'id': 'b'}]`, `[{'id': 'a'}, {'id': 'x', 'n': 9}]`, `[{'id': 'a'}, {'id': 'b'}, {'id': 'c'}]`, `[{'id': 'a'}, {'id': 'x', 'n': 9}, {'id': 'c'}]`},
	} {
		got, _ := json.Marshal(foldIn(read(x[0]), read(x[1]), read(x[2])))
		want, _ := json.Marshal(read(x[3]))
		if string(got) != string(want) {
			t.Errorf("%s: %s, not %s", name, got, want)
		}
	}
	// a plan with words of their own is written with them, and read again as the same
	raw := gameJSON(`{"title": "A", "mine": {"b": [1, "x < y"]}, "hero": {"name": "H", "hat": true}, "worlds": [{"name": "W", "id": "w", "far": 3}], "monsters": [{"name": "M", "worlds": ["w"]}], "weapons": [], "bosses": []}`)
	p, err := planOf(raw)
	if err != nil {
		t.Fatal(err)
	}
	text := string(gamePlanFile(p.clone()))
	for _, want := range []string{`"x < y"`, `"hat": true`, `"far": 3`, `"id": "m"`} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is gone:\n%s", want, text)
		}
	}
	if q, err := planOf(gameWindowed([]byte(text), "window.PLAN")); err != nil || string(gamePlanFile(q)) != text || !q.deep() {
		t.Errorf("read again it's another one: %v\n%s", err, gamePlanFile(q))
	}
	if n := fmt.Sprint(numbersOf(gameJSON(`{"hard": [1, 2], "boss": {"x": {"hp": 3}}, "hearts": 4}`), []string{"a", "b"})); n != "map[boss:x:map[hp:3] hard:a:1 hard:b:2 hearts:4]" {
		t.Error(n)
	}
}

// What somebody writes as the frame takes it, and a plan has in another form, stays: a price like 12.5 or "30", numbers in
// quotes, a monster's only world without brackets.
func TestWhatTheFrameTakesToo(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "Add a shop"}, nil)
	prices := regexp.MustCompile(`"price": [^,\n]+`)
	was := prices.FindAllString(readAll(t, dir)["plan.js"], -1)
	for i, price := range []string{`"price": 12.5`, `"price": "30"`, `"mine": 7`} { // and one whose price is taken away
		byHand(t, dir, "plan.js", was[i], price)
	}
	worlds := regexp.MustCompile(`(?s)"worlds": \[[^\]{]*\]`).FindString(readAll(t, dir)["plan.js"]) // the first monster's
	byHand(t, dir, "plan.js", worlds, `"worlds": "alba-place-b"`)
	byHand(t, dir, "tune.js", `"hard": [0.85,0.85]`, `"hard": ["1.5",0.85]`)
	secs := regexp.MustCompile(`"secs": [\d.]+`).FindString(readAll(t, dir)["tune.js"])
	byHand(t, dir, "tune.js", secs, `"secs": "60"`)
	byHand(t, dir, "tune.js", `"boss": {"alba-giant-a":{"hp":35,"ease":0.8}}`, `"boss": {"alba-giant-a":{"hp":"50","ease":0.8}}`)
	s, r := gameChanges(t, a, &gameStand{wish: []string{`{"names": [{"key": "monster-alba-beast-b", "name": "Bert"}]}`}}, chat, "Call Alba Beast B Bert")
	g, err := readGame(dir)
	if err != nil || r.Made != 1 {
		t.Fatalf("%v: %s", err, gameReply(s))
	}
	if got := prices.FindAllString(readAll(t, dir)["plan.js"], 3); !slices.Equal(got, []string{`"price": 13`, `"price": 30`, `"price": 20`}) {
		t.Errorf("the prices are %q", got)
	}
	if m := g.plan.Monsters[0]; !slices.Equal(m.Worlds, []string{"alba-place-b"}) {
		t.Errorf("%s lives in %q", m.Name, m.Worlds)
	}
	if g.tune.hard[0] != 1.5 || g.tune.secs != 60 || g.tune.boss["alba-giant-a"] != (gameBossTune{50, .8}) {
		t.Errorf("hard %v, secs %v, boss %v", g.tune.hard, g.tune.secs, g.tune.boss)
	}
	// also when it's changed while something is made
	stand := &gameStand{wish: []string{`{"parts": [{"key": "hero", "different": "His coat is blue."}]}`}}
	stand.before = func(_ context.Context, _ hydraLane, q hydraPrompt) error {
		if strings.HasPrefix(q.Title, "The hero") && strings.Contains(readAll(t, dir)["tune.js"], `"secs": 60`) {
			byHand(t, dir, "tune.js", `"secs": 60`, `"secs": "45"`)
			byHand(t, dir, "plan.js", `"price": 30`, `"price": "31"`)
		}
		return nil
	}
	gameChanges(t, a, stand, chat, "Make the hero blue")
	if files := readAll(t, dir); !strings.Contains(files["tune.js"], `"secs": 45`) || !strings.Contains(files["plan.js"], `"price": 31`) {
		t.Errorf("%s, %q", regexp.MustCompile(`"secs": [^,]+`).FindString(files["tune.js"]), prices.FindAllString(files["plan.js"], 3))
	}
}

// A shop whose money somebody has taken out of plan.js is one all the same, for the frame and here: it had ended Chimera itself.
func TestAShopWithoutItsMoney(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	gameAsksFor(t, a, &gameStand{}, chat, chatReq{Message: "Add a shop"}, nil)
	byHand(t, dir, "plan.js", regexp.MustCompile(`(?s) "money": \{.*?\},\n`).FindString(readAll(t, dir)["plan.js"]), "")
	s, r := gameChanges(t, a, &gameStand{wish: []string{`{"names": [{"key": "coin", "name": "Shells"}]}`}}, chat, "Call the coins shells")
	if g, err := readGame(dir); err != nil || g.plan.Money == nil || g.plan.Money.Name != "Shells" || g.plan.Shop == nil || r.State != "done" || !strings.Contains(gameReply(s), "- Coins is called Shells now.") {
		t.Errorf("%v: %s", err, gameReply(s))
	}
}

// Where no copy of what was there can be made nothing takes its place, and that's known before anybody works for it.
func TestNoPlaceForTheCopy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nobody can keep this one out")
	}
	noChrome(t)
	a := gameApp(t)
	for what, begins := range map[string]bool{"a file": true, "a folder": true, "a folder, later": false} {
		chat, dir := smallGame(t, a)
		byHand(t, dir, "plan.js", "window.PLAN = {", "// Alex: the crab is named after our dog\nwindow.PLAN = {")
		byHand(t, dir, "pieces/hero.js", "hand: [28, 22],", "hand: [28, 22], /* Alex drew him */")
		at := filepath.Join(dir, gameBefore)
		lock := func() (err error) {
			if what == "a file" {
				return os.WriteFile(at, []byte("What the game was like before\n"), 0o644)
			}
			return os.Mkdir(at, 0o555)
		}
		stand := &gameStand{wish: []string{`{"parts": [{"key": "hero", "different": "His coat is blue."}]}`}}
		if begins {
			if err := lock(); err != nil {
				t.Fatal(err)
			}
		} else {
			stand.before = func(_ context.Context, _ hydraLane, q hydraPrompt) error {
				if strings.HasPrefix(q.Title, "The hero") {
					_ = lock()
				}
				return nil
			}
		}
		before := readAll(t, dir)
		s, r := gameChanges(t, a, stand, chat, "Make the hero's coat blue")
		_ = os.Chmod(at, 0o755)
		after := readAll(t, dir)
		if delete(after, gameBefore); before[gameBefore] != "" {
			delete(before, gameBefore)
		}
		says := r.Says + gameReply(s)
		if !reflect.DeepEqual(after, before) || r.Made != 0 || begins != (len(stand.asked) == 0) || begins && !strings.Contains(says, "Nothing was begun: what's there now would be copied into `before` in the game's folder first, and nothing can be written there: "+map[string]string{"a file": "it's a file, not a folder.", "a folder": "its permissions don't let Chimera at it."}[what]+" Give it another name") || !begins && !strings.Contains(says, "The game stays as it was: no copy of what was there could be put into `before`: ") {
			t.Errorf("%s: %d answers, brought %d times: %s", what, len(stand.asked), r.Made, says)
		}
	}
}

// One file that can't be written, like one that's locked in the Finder, and the whole game is as it was, with all its copies.
func TestALockedFileInTheGame(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("nobody can keep this one out")
	}
	noChrome(t)
	a := gameApp(t)
	// putting back goes on behind the file that can't be, and says when something couldn't be
	g := &gameWork{kept: []string{"2026-12-29 10.00.00"}}
	for range 12 { // (the files come in any order)
		dir := t.TempDir()
		files, before := map[string][]byte{}, map[string][]byte{}
		for _, name := range []string{"a.js", "b.js", "c.js", "tune.js"} {
			files[name], before[name] = []byte("new"), []byte("old")
		}
		if err := writeGameFiles(dir, map[string][]byte{"a.js": []byte("new"), "b.js": []byte("new"), "c.js": []byte("new"), "tune.js": []byte("old")}); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "tune.js"), 0o444); err != nil {
			t.Fatal(err)
		}
		if g.torn = !g.takesBack(dir, files, maps.Clone(before)); g.torn || !reflect.DeepEqual(readAll(t, dir), map[string]string{"a.js": "old", "b.js": "old", "c.js": "old", "tune.js": "old"}) || g.asBefore() != " Nothing in its folder was changed." {
			t.Fatalf("%v: %v", g.torn, readAll(t, dir))
		}
		if err := errors.Join(os.WriteFile(filepath.Join(dir, "a.js"), []byte("new"), 0o644), os.WriteFile(filepath.Join(dir, "b.js"), []byte("new"), 0o644), os.Chmod(filepath.Join(dir, "a.js"), 0o444)); err != nil {
			t.Fatal(err)
		}
		if g.torn = !g.takesBack(dir, files, maps.Clone(before)); !g.torn || readAll(t, dir)["b.js"] != "old" || !strings.Contains(g.asBefore(), "they're in `before/2026-12-29 10.00.00`") {
			t.Fatalf("%v: %v, %s", g.torn, readAll(t, dir), g.asBefore())
		}
	}
	// the same as somebody meets it
	if _, err := exec.LookPath("chflags"); err != nil {
		t.Skip("no Finder's lock here")
	}
	chat, dir := smallGame(t, a)
	for i, key := range []string{"hero", "monster-alba-beast-a", "monster-alba-beast-b", "monster-alba-beast-c"} {
		tune := filepath.Join(dir, "tune.js")
		if i == 2 {
			if out, err := exec.Command("chflags", "uchg", tune).CombinedOutput(); err != nil {
				t.Skip(string(out))
			}
			defer func() { _ = exec.Command("chflags", "nouchg", tune).Run() }()
		}
		before := readAll(t, dir)
		s, r := gameChanges(t, a, &gameStand{wish: []string{`{"parts": [{"key": "` + key + `", "different": "It is blue."}, {"key": "world-alba-place-a", "different": "It is blue."}, {"key": "world-alba-place-b", "different": "It is blue."}], "numbers": [{"of": "hearts", "make it": ` + fmt.Sprint(5+i) + `}]}`}}, chat, "Make "+key+" blue")
		if locked := i >= 2; locked != (r.Made == 0) || locked && (!reflect.DeepEqual(readAll(t, dir), before) || !strings.Contains(gameReply(s), "it may be locked") || !strings.Contains(gameReply(s), "Nothing in its folder was changed.")) {
			t.Errorf("message %d: brought %d times, %d files and %d before: %s", i+1, r.Made, len(readAll(t, dir)), len(before), gameReply(s))
		}
		time.Sleep(1100 * time.Millisecond) // the copies are known by the second
	}
	if stamps, _ := keptIn(t, dir); len(stamps) != 2 {
		t.Errorf("two times it was changed, and there are copies of %q", stamps)
	}
}

// A weapon somebody made by hand hits as hard as they made it, and a boss takes as much, whatever is changed later.
func TestAWeaponSomebodyMade(t *testing.T) {
	a := gameApp(t)
	chat, dir := smallGame(t, a)
	made := strings.NewReplacer("alba-tool-a", "big-gun", "damage: 1 }", "damage: 9 }").Replace(readAll(t, dir)["pieces/weapon-alba-tool-a.js"])
	if err := os.WriteFile(filepath.Join(dir, "pieces", "weapon-big-gun.js"), []byte(made), 0o644); err != nil {
		t.Fatal(err)
	}
	byHand(t, dir, "plan.js", ` "weapons": [`, ` "weapons": [{"name": "Big Gun", "id": "big-gun", "what": "Alex made it", "shoots": "straight"},`)
	byHand(t, dir, "index.html", `<script src="pieces/weapon-alba-tool-a.js"></script>`, "<script src=\"pieces/weapon-alba-tool-a.js\"></script>\n<script src=\"pieces/weapon-big-gun.js\"></script>")
	byHand(t, dir, "tune.js", `"boss": {"alba-giant-a":{"hp":35,"ease":0.8}}`, `"boss": {}`)
	laid, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	laid.hand = map[string]any{}
	if hand := laid.begins().hand; !hand["power:big-gun"] || !hand["boss:alba-giant-a"] || !hand["slow:alba-beast-a"] {
		t.Errorf("the robot may change what they made: %v", hand)
	}
	if chromePath() == "" {
		t.Skip("no Chrome here, so there's no robot either")
	}
	s, r := gameChanges(t, a, &gameStand{wish: []string{`{"names": [{"key": "monster-alba-beast-a", "name": "Bert"}]}`}}, chat, "Call Alba Beast A Bert")
	g, err := readGame(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.tune.power)+len(g.tune.boss) > 0 || r.Made != 1 || !strings.Contains(gameReply(s), "**Tried out:**") {
		t.Errorf("weapons hit %v times as hard as they were made, and a boss takes %v: %s", g.tune.power, g.tune.boss, gameReply(s))
	}
}

// What's there at the very moment a change is ready: half a line in plan.js costs only what was changed there, and a folder
// that's gone by then isn't made anew with five files in it.
func TestTheMomentAChangeIsReady(t *testing.T) {
	noChrome(t)
	a := gameApp(t)
	at := func(do func()) *gameStand {
		once := false
		return &gameStand{wish: []string{`{"parts": [{"key": "hero", "different": "His coat is blue."}]}`}, before: func(_ context.Context, _ hydraLane, q hydraPrompt) error {
			if strings.HasPrefix(q.Title, "The hero") && !once {
				once = true
				do()
			}
			return nil
		}}
	}
	chat, dir := smallGame(t, a)
	s, r := gameChanges(t, a, at(func() { byHand(t, dir, "plan.js", `"name": "Alba Beast A",`, `"name": "Bert`) }), chat, "Make the hero blue")
	if says := gameReply(s); r.Made != 1 || !strings.Contains(readAll(t, dir)["pieces/hero.js"], "#2040e0") || !strings.Contains(says, "- The hero, Alba: his coat is blue.") || !strings.Contains(says, "`plan.js` couldn't be read while this was made") {
		t.Errorf("brought %d times: %s", r.Made, says)
	}
	chat, dir = smallGame(t, a)
	before := readAll(t, dir)
	s, r = gameChanges(t, a, at(func() {
		if err := os.Rename(dir, dir+" (mine)"); err != nil {
			t.Error(err)
		}
	}), chat, "Make the hero blue")
	if _, err := os.Stat(dir); err == nil || r.Made != 0 || !reflect.DeepEqual(readAll(t, dir+" (mine)"), before) || !strings.Contains(gameReply(s), "The game stays as it was: its folder was moved, renamed or deleted while this was made.") {
		t.Errorf("%d files in a new folder: %s", len(readAll(t, dir)), gameReply(s))
	}
}
