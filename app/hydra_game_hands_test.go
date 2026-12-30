package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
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
