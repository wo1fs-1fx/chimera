package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

const testSkillPage = `<!doctype html><html><head><meta charset="utf-8"><title>T</title></head><body style="margin:0;background:#123">
<canvas id="c" width="320" height="200"></canvas>
<script>
"use strict";
const ctx = document.getElementById("c").getContext("2d");
ctx.fillStyle = "#e33"; ctx.fillRect(20, 20, 120, 80);
window.started = false;
window.addEventListener("keydown", (e) => { if (e.code === "Space") window.started = true; });
</script></body></html>
`

// writeTestSkill makes a skill's folder: its SKILL.md, a page in templates/ and, when
// given, its test.
func writeTestSkill(t *testing.T, root, name, desc, keywords, page, test string) string {
	t.Helper()
	dir := filepath.Join(root, name)
	for _, d := range []string{"templates", "tests"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	md := "---\nname: " + name + "\ndescription: " + desc + "\n"
	if keywords != "" {
		md += "metadata:\n  keywords: " + keywords + "\n"
	}
	md += "---\n\n# " + name + "\n\n## Procedure\nCopy the template.\n"
	files := map[string]string{"SKILL.md": md}
	if page != "" {
		files["templates/"+name+".html"] = page
	}
	if test != "" {
		files["tests/"+name+".test.js"] = test
	}
	for p, s := range files {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(p)), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// trustSkill marks a skill as tested and passed, as it is now.
func trustSkill(t *testing.T, s *SkillStore, name string) {
	t.Helper()
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
	sk, ok := s.Get(name)
	if !ok {
		t.Fatalf("no skill %s", name)
	}
	s.mu.Lock()
	if s.st.Checks == nil {
		s.st.Checks = map[string]*SkillCheck{}
	}
	s.st.Checks[name] = &SkillCheck{Hash: sk.Hash, At: time.Now(), Status: "passed"}
	s.cache = nil
	s.mu.Unlock()
}

func freshSkills(s *SkillStore) {
	s.mu.Lock()
	s.cache = nil
	s.mu.Unlock()
}

// A skill's header, as Claude Code and Hermes write them, and what's refused.
func TestSkillHeadersAreRead(t *testing.T) {
	for _, c := range []struct {
		md, name, desc string
		kw             []string
		err            string
	}{
		{"---\nname: platformer\ndescription: Run and jump.\nmetadata:\n  keywords: jump, Platform Game\n---\n\n# Body\n", "platformer", "Run and jump.", []string{"jump", "platform game"}, ""},
		{"---\nname: 'quoted'\ndescription: \"Says \\\"hi\\\": twice\"\nkeywords: [a, \"b c\"]\n---\nx", "quoted", `Says "hi": twice`, []string{"a", "b c"}, ""},
		{"---\nname: folded\ndescription: >\n  One line\n  and another.\nmetadata:\n  keywords:\n    - x\n    - y z\n---\n", "folded", "One line and another.", []string{"x", "y z"}, ""},
		{"\uFEFF---\r\nname: crlf\r\ndescription: Windows lines.\r\n---\r\nbody", "crlf", "Windows lines.", nil, ""},
		{"# No header\n", "", "", nil, "has to start with a header"},
		{"---\nname: Bad Name\ndescription: x\n---\n", "Bad Name", "x", nil, "can't be a skill's name"},
		{"---\nname: nodesc\n---\n", "nodesc", "", nil, "no description"},
		{"---\nname: open\ndescription: never closed\n", "", "", nil, "no closing"},
	} {
		name, desc, kw, _, err := parseSkillMD(c.md)
		if name != c.name || desc != c.desc || !reflect.DeepEqual(kw, c.kw) {
			t.Errorf("%q gave %q, %q, %q", c.md, name, desc, kw)
		}
		if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%q: error %v, want %q", c.md, err, c.err)
		}
	}
	// A folder named otherwise than its SKILL.md says isn't used.
	root := t.TempDir()
	dir := writeTestSkill(t, root, "alpha", "A.", "", testSkillPage, "")
	os.Rename(dir, filepath.Join(root, "other"))
	if sk, err := readSkillDir(filepath.Join(root, "other")); err != nil || !strings.Contains(sk.Problem, `its folder is "other"`) {
		t.Fatalf("a misnamed folder: %+v %v", sk, err)
	}
}

// Chimera's own skills go into the skills folder; the person's changes, removals and
// own skills are left as they are, and an older unchanged copy is updated.
func TestChimerasOwnSkillsAreInstalledAndKept(t *testing.T) {
	dir := t.TempDir()
	s := NewSkillStore(nil, dir)
	s.installBuiltins()
	sk, ok := s.Get("canvas-game")
	if !ok || !sk.Builtin || sk.Edited || !sk.Offered || sk.Problem != "" || sk.Why != "" {
		t.Fatalf("canvas-game after install: %+v", sk)
	}
	if len(sk.Files) < 3 || sk.Files[0].Path != "SKILL.md" || !strings.HasPrefix(sk.Files[1].Path, "templates/") {
		t.Fatalf("its files: %+v", sk.Files)
	}
	base := filepath.Join(dir, "skills", "canvas-game")
	md := filepath.Join(base, "SKILL.md")
	b, _ := os.ReadFile(md)
	os.WriteFile(md, append(b, []byte("\nMy own note.\n")...), 0o644)
	freshSkills(s)
	if sk, _ = s.Get("canvas-game"); !sk.Edited || sk.Offered || !strings.Contains(sk.Why, "not tested") {
		t.Fatalf("changed by the person: %+v", sk)
	}
	s.installBuiltins()
	if b2, _ := os.ReadFile(md); !strings.Contains(string(b2), "My own note.") {
		t.Fatal("Chimera starting again wrote over the person's change")
	}
	if err := s.Restore("canvas-game"); err != nil {
		t.Fatal(err)
	}
	freshSkills(s)
	if sk, _ = s.Get("canvas-game"); sk.Edited || !sk.Offered {
		t.Fatalf("restored: %+v", sk)
	}
	// An older copy of Chimera's own, unchanged since it was put there, gets the newer one.
	tpl := filepath.Join(base, "templates", "canvas-game.html")
	os.WriteFile(tpl, []byte("<!doctype html><title>old</title>"), 0o644)
	_, h, _ := skillFiles(os.DirFS(base))
	s.st.Builtins["canvas-game"] = h
	s.installBuiltins()
	if b, _ := os.ReadFile(tpl); !strings.Contains(string(b), "Star Dodger") {
		t.Fatal("an unchanged older copy wasn't updated")
	}
	// Removed, it stays out when Chimera starts again, until it's restored.
	if err := s.Remove("canvas-game"); err != nil {
		t.Fatal(err)
	}
	s.installBuiltins()
	if _, err := os.Stat(base); err == nil {
		t.Fatal("a removed skill came back")
	}
	if NewSkillStore(nil, dir).st.Removed[0] != "canvas-game" {
		t.Fatal("the removal wasn't kept")
	}
	if err := s.Restore("canvas-game"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tpl); err != nil {
		t.Fatal("restore didn't bring it back")
	}
	// The person's own skill of that name is left alone.
	dir2 := t.TempDir()
	own := filepath.Join(dir2, "skills", "canvas-game")
	os.MkdirAll(own, 0o755)
	os.WriteFile(filepath.Join(own, "SKILL.md"), []byte("---\nname: canvas-game\ndescription: Mine.\n---\n"), 0o644)
	s2 := NewSkillStore(nil, dir2)
	s2.installBuiltins()
	if sk, _ := s2.Get("canvas-game"); sk.Description != "Mine." || sk.Builtin {
		t.Fatalf("someone's own skill: %+v", sk)
	}
}

// What's offered: switched on, readable and tested as it is now; and the list an
// engine's note gives, each description cut to 60 characters, 4,500 in all.
func TestWhatsOfferedAndTheEnginesList(t *testing.T) {
	dir := t.TempDir()
	s := NewSkillStore(nil, dir)
	root := filepath.Join(dir, "skills")
	writeTestSkill(t, root, "alpha", "Alpha makes a thing that takes more words than sixty characters to say well.", "alpha", testSkillPage, "")
	writeTestSkill(t, root, "beta", "Beta.", "", testSkillPage, "")
	if len(s.Offered()) != 0 {
		t.Fatal("the person's own skills were offered untested")
	}
	trustSkill(t, s, "alpha")
	trustSkill(t, s, "beta")
	lines := s.IndexLinesFor(toolSetEdit)
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "- alpha: Alpha makes") || !strings.HasSuffix(lines[0], "…") ||
		utf8.RuneCountInString(strings.TrimPrefix(lines[0], "- alpha: ")) != skillIndexDesc || lines[1] != "- beta: Beta." {
		t.Fatalf("the list: %q", lines)
	}
	note := (EngineSpec{Name: "Fake"}).modelNoteWith(toolSetSkills, lines, "")
	if !strings.Contains(note, "The skills:\n"+lines[0]+"\n"+lines[1]) || toolSetOfNote(note) != toolSetSkills {
		t.Fatalf("set 3's note:\n%s", note)
	}
	s.SetOff("beta", true)
	if sk, _ := s.Get("beta"); sk.Offered || sk.Why != "switched off" || len(s.Offered()) != 1 {
		t.Fatalf("switched off: %+v", sk)
	}
	s.SetOff("", true)
	if sk, _ := s.Get("alpha"); sk.Offered || sk.Why != "skills are switched off" {
		t.Fatalf("all off: %+v", sk)
	}
	s.SetOff("", false)
	s.SetOff("beta", false)
	sk, _ := s.Get("beta")
	s.st.Checks["beta"] = &SkillCheck{Hash: sk.Hash, Status: "failed", Why: "templates/beta.html: script error: x"}
	freshSkills(s)
	if sk, _ := s.Get("beta"); sk.Offered || !strings.HasPrefix(sk.Why, "its test failed: templates/beta.html") {
		t.Fatalf("a failed test: %+v", sk)
	}
	// Changed, it needs testing again.
	os.WriteFile(filepath.Join(root, "alpha", "templates", "alpha.html"), []byte(testSkillPage+"<!-- changed -->"), 0o644)
	freshSkills(s)
	if sk, _ := s.Get("alpha"); sk.Offered || sk.Why != "not tested yet" {
		t.Fatalf("changed since its test: %+v", sk)
	}
	// Many skills: the list stops at 4,500 characters.
	for i := 0; i < 90; i++ {
		n := "many-" + strings.Repeat("x", 2) + string(rune('a'+i%26)) + string(rune('a'+i/26))
		writeTestSkill(t, root, n, strings.Repeat("Words about it ", 6), "", testSkillPage, "")
		trustSkill(t, s, n)
	}
	total := 0
	for _, l := range s.IndexLinesFor(toolSetEdit) {
		total += len(l) + 1
	}
	if total > skillIndexMax || total < skillIndexMax-200 {
		t.Fatalf("the list is %d characters", total)
	}
	// Saving through the store: a new skill, a change, a bad name, a path out.
	if _, err := s.Save("", map[string]string{"SKILL.md": "---\nname: gamma\ndescription: G.\n---\n", "templates/g.html": testSkillPage}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save("gamma", map[string]string{"SKILL.md": "---\nname: delta\ndescription: G.\n---\n"}, nil); err == nil {
		t.Fatal("a skill's name changed")
	}
	if _, err := s.Save("gamma", map[string]string{"../x.html": "x"}, nil); err == nil {
		t.Fatal("a path out of the skill was written")
	}
	if _, err := s.Save("gamma", nil, []string{"templates/g.html"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "gamma", "templates", "g.html")); err == nil {
		t.Fatal("a file to take out was kept")
	}
	if name, err := s.Import(filepath.Join(root, "beta")); err == nil || name != "" {
		t.Fatal("importing a skill over one of the same name")
	}
}

// On a busy computer a page gets few frames, and a game goes on only in those: a skill's test waits by the page's time and
// sees every frame, and one that waits for what never comes still ends.
func TestASkillsTestWaitsByThePagesTime(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	root := t.TempDir()
	page := func(work int) string { // each frame takes so many ms, and moves the game on by a tenth of a second at most
		return fmt.Sprintf(`<!doctype html><body><h1>A slow page</h1><script>
window.time = 0; window.n = 0;
let last = performance.now();
(function frame() {
  const now = performance.now();
  time += Math.min(0.1, (now - last) / 1000); last = now; n++;
  while (performance.now() - now < %d);
  requestAnimationFrame(frame);
})();
</script></body>`, work)
	}
	slow := writeTestSkill(t, root, "slow", "S.", "", page(300), `
const from = time;
await T.until(() => time > from + 0.55, 1000, "it goes on, slowly");
const at = n;
for (let k = 1; k < 5; k++) await T.until(() => n === at + k, 1000, "frame " + k + " is seen");
return "seen";
`)
	quick := writeTestSkill(t, root, "quick", "Q.", "", page(0), `
for (let k = 0; k < 20; k++) { const at = n; await T.until(() => n === at + 3, 1000, "each frame is seen"); }
const t0 = performance.now();
let why = "";
try { await T.until(() => false, 300, "never"); } catch (e) { why = e.message; }
T.assert(why === "never" && performance.now() - t0 < 2500, "it gives up in time: " + why + " after " + (performance.now() - t0));
window.requestAnimationFrame = () => 0; // a page that isn't drawn at all
const t1 = performance.now();
try { await T.until(() => false, 200); } catch (e) { why = e.message; }
T.assert(why === "waited 200 ms in vain" && performance.now() - t1 < 6000, "so it does without frames: " + why + " after " + (performance.now() - t1));
await T.until(() => false, 100, "the line is told");
`)
	if c := checkSkillDir(nil, slow); c.Status != "passed" || c.Pages[0].Said != "seen" {
		t.Errorf("a page with three frames a second: %+v", c)
	}
	if c := checkSkillDir(nil, quick); c.Status != "failed" || !strings.Contains(c.Why, "its test failed: the line is told (tests/quick.test.js, line 11)") {
		t.Errorf("a page with a wait in vain: %+v", c)
	}
}

// The test Chimera runs before offering a skill, in a real hidden Chrome: what passes,
// and each kind of fault it finds.
func TestTheSkillCheckFindsWhatsBroken(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	root := t.TempDir()
	good := writeTestSkill(t, root, "good", "Good.", "", testSkillPage, "await T.key(\"Space\");\nT.assert(window.started, \"Space starts it\");\nreturn \"started\";\n")
	os.MkdirAll(filepath.Join(good, "assets"), 0o755)
	os.WriteFile(filepath.Join(good, "templates", "fetches.html"), []byte(`<!doctype html><body><p id="p">waiting</p><script>fetch("data.json").then((r) => r.json()).then((d) => { document.getElementById("p").textContent = d.word; });</script></body>`), 0o644)
	os.WriteFile(filepath.Join(good, "assets", "data.json"), []byte(`{"word":"loaded"}`), 0o644)
	os.WriteFile(filepath.Join(good, "tests", "fetches.test.js"), []byte(`await T.until(() => document.getElementById("p").textContent === "loaded", 3000, "it loads its file from assets/");`), 0o644)
	c := checkSkillDir(nil, good)
	if c.Status != "passed" || len(c.Pages) != 2 || c.Pages[1].Said != "started" || c.Pages[1].Test != "tests/good.test.js" {
		t.Fatalf("a good skill: %+v", c)
	}
	storage := writeTestSkill(t, root, "storage", "S.", "", strings.Replace(testSkillPage, "window.started = false;", "localStorage.setItem(\"k\", \"1\");", 1), "")
	failing := writeTestSkill(t, root, "failing", "F.", "", testSkillPage, "T.assert(true, \"fine\");\nT.assert(window.started, \"Space starts it\");\n")
	blank := writeTestSkill(t, root, "blank", "B.", "", `<!doctype html><body><script src="missing.js"></script></body>`, "")
	// A function of the page's that throws when a long test calls it, far down a long page:
	// the line is the test's own, not the page's line read as one of the test's.
	throws := writeTestSkill(t, root, "throws", "T.", "", strings.Replace(testSkillPage, "window.started = false;",
		strings.Repeat("\n", 300)+"window.boom = () => { throw new Error(\"the page broke\"); };", 1),
		strings.Repeat("T.assert(true, \"fine\");\n", 499)+"window.boom();\n")
	for dir, want := range map[string][]string{
		storage: {"script error", "localStorage"},
		failing: {"its test failed: Space starts it (tests/failing.test.js, line 2)"},
		blank:   {"looks blank", "missing.js`: not in the skill's assets/ folder"},
		throws:  {"its test failed: the page broke (tests/throws.test.js, line 500)"},
	} {
		c := checkSkillDir(nil, dir)
		for _, w := range want {
			if c.Status != "failed" || !strings.Contains(c.Why, w) {
				t.Errorf("%s: %s, %q (want %q)", filepath.Base(dir), c.Status, c.Why, w)
			}
		}
	}
	none := writeTestSkill(t, root, "words", "Only words.", "", "", "")
	if c := checkSkillDir(nil, none); c.Status != "none" {
		t.Fatalf("a skill with no pages: %+v", c)
	}
	// A library from the internet that can't be reached: not tested, rather than failed.
	away := writeTestSkill(t, root, "away", "A.", "", `<!doctype html><body><canvas id="c"></canvas><script src="https://chimera-test.invalid/lib.js"></script><script>Lib.start();</script></body>`, "")
	if c := checkSkillDir(nil, away); c.Status != "untested" || !strings.Contains(c.Why, "loads something from the internet") || !c.Pages[0].Offline {
		t.Fatalf("offline: %s %q", c.Status, c.Why)
	}
	// Through the store: tested in the background, kept with its hash, then offered.
	dir := t.TempDir()
	s := NewSkillStore(nil, dir)
	writeTestSkill(t, filepath.Join(dir, "skills"), "good", "Good.", "", testSkillPage, "await T.key(\"Space\");\nT.assert(window.started);")
	freshSkills(s)
	if c := s.runCheck("good"); c == nil || c.Status != "passed" {
		t.Fatalf("the store's check: %+v", c)
	}
	if sk, _ := NewSkillStore(nil, dir).Get("good"); !sk.Offered || sk.Check == nil || sk.Check.Status != "passed" {
		t.Fatalf("after its check: %+v", sk)
	}
}

// Every one of Chimera's own skills passes its test: what "tested when Chimera was
// built" means for the skills a model is given without a test on its computer.
func TestChimerasOwnSkillsPassTheirTests(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	names := builtinNames()
	if len(names) == 0 {
		t.Fatal("no skills are built in")
	}
	for _, n := range names {
		t.Run(n, func(t *testing.T) { // by name, so a few can run in one process and the rest in others
			sk, err := readSkillDir(filepath.Join("skills", n))
			if err != nil || sk.Problem != "" {
				t.Errorf("%s: %v %s", n, err, sk.Problem)
				return
			}
			most := int64(16_500)
			if sk.Assets { // a game built from Chimera's models has more to it
				most = 22_000
			}
			for _, f := range sk.Files {
				if strings.HasPrefix(f.Path, "templates/") && f.Bytes > most {
					t.Errorf("%s: %s is %d bytes, over what a local model rewrites quickly", n, f.Path, f.Bytes)
				}
			}
			c := checkSkillDir(nil, filepath.Join("skills", n))
			if c.Status != "passed" {
				t.Errorf("%s: %s: %s", n, c.Status, c.Why)
			}
			for _, p := range c.Pages {
				if p.Test == "" {
					t.Errorf("%s: %s has no test", n, p.Path)
				}
			}
		})
	}
}

// read_skill: a skill's notes and files, one file, what's refused, and only in set 3.
func TestEnginesReadSkills(t *testing.T) {
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	ctx := context.Background()
	ts := &toolSet{app: a, set: toolSetSkills}
	out, shown, failed := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game"}`))
	if failed || shown != "Read the skill canvas-game" || !strings.Contains(out, "The skill canvas-game (one of Chimera's own, tested when Chimera was built).") ||
		!strings.Contains(out, "## Procedure") || !strings.Contains(out, "- templates/canvas-game.html (") || !strings.Contains(out, "- tests/canvas-game.test.js (") ||
		!strings.HasSuffix(out, "build from it: it runs as it is. "+skillPlanLine) {
		t.Fatalf("its notes: %v %q\n%s", failed, shown, out)
	}
	if out, _, _ := ts.run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game"}`)); !strings.HasPrefix(out, "Already read in this reply") {
		t.Fatalf("again: %s", out)
	}
	out, shown, failed = ts.run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game","file":"templates/canvas-game.html"}`))
	if failed || shown != "Read templates/canvas-game.html from the skill canvas-game" || !strings.Contains(out, "as it was tested. Build from it: keep what works and change what you're asked to. "+skillPlanLine+"\n<!doctype html>") || !strings.Contains(out, "Star Dodger") {
		t.Fatalf("its template: %q %s", shown, out[:min(300, len(out))])
	}
	ts2 := &toolSet{app: a, set: toolSetSkills}
	if out, _, failed := ts2.run(ctx, "read_skill", json.RawMessage(`{"path":"canvas-game/templates/canvas-game.html"}`)); failed || !strings.Contains(out, "Star Dodger") {
		t.Fatalf("named as a path: %s", out)
	}
	if out, _, failed := ts2.run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game"}`)); failed || !strings.Contains(out, "Its files:") {
		t.Fatalf("its notes after its template: %s", out)
	}
	if sk, _ := a.skills.Get("canvas-game"); sk.Used != 2 {
		t.Fatalf("used %d times in two replies", sk.Used)
	}
	if out, _, failed := ts2.run(ctx, "read_skill", json.RawMessage(`{"name":"nope"}`)); !failed || !strings.Contains(out, `There's no skill called "nope". The skills are `) || !strings.Contains(out, "canvas-game") {
		t.Fatalf("no such skill: %s", out)
	}
	if out, _, failed := ts2.run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game","file":"templates/nope.html"}`)); !failed || !strings.Contains(out, "has no file templates/nope.html") || !strings.Contains(out, "Its files are SKILL.md, ") {
		t.Fatalf("no such file: %s", out)
	}
	a.skills.SetOff("canvas-game", true)
	if out, _, failed := (&toolSet{app: a, set: toolSetSkills}).run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game"}`)); !failed || out != "The skill canvas-game can't be used now: switched off." {
		t.Fatalf("switched off: %s", out)
	}
	if out, _, failed := (&toolSet{app: a, set: toolSetMake}).run(ctx, "read_skill", json.RawMessage(`{"name":"canvas-game"}`)); !failed || !strings.Contains(out, `There's no tool called "read_skill" in this chat`) || !strings.Contains(out, "Newer chats have more") {
		t.Fatalf("a set-2 chat: %s", out)
	}
}

// A new engine chat's note lists the skills, kept with the chat; a change reaches it
// once as a line on the next message.
func TestNewEngineChatsListTheSkills(t *testing.T) {
	a, logPath := engineApp(t, nil)
	root := a.skills.dir
	writeTestSkill(t, root, "alpha", "Alpha.", "", testSkillPage, "")
	trustSkill(t, a.skills, "alpha")
	gen, err := a.gens.Start(chatReq{Message: "hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	req := lastRequest(t, logPath)
	_, note := msgText(req["messages"].([]any)[0])
	if !strings.Contains(note, toolsSentenceReach+": list_files") || !strings.Contains(note, "The skills:\n- alpha: Alpha.") {
		t.Fatalf("the note:\n%s", note)
	}
	id := gen.sessionID
	sess, _ := a.sessions.Get(id)
	if names := toolNamesIn(req); !reflect.DeepEqual(names, sess.Start.ToolNames) || !slices.Contains(names, "read_skill") {
		t.Fatalf("offered %v", names)
	}
	if sess.Start.Tools != toolSetVersion || !reflect.DeepEqual(sess.Start.Skills, []string{"- alpha: Alpha."}) || sess.Start.Note != note {
		t.Fatalf("its start: %+v", sess.Start)
	}
	writeTestSkill(t, root, "beta", "Beta.", "", testSkillPage, "")
	trustSkill(t, a.skills, "beta")
	g2, _ := a.gens.Start(chatReq{SessionID: id, Message: "next", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g2)
	msgs := lastRequest(t, logPath)["messages"].([]any)
	_, last := msgText(msgs[len(msgs)-1])
	line := "[Chimera: its skills changed since this chat was told them.\n\nNew or changed skills that read_skill can read:\n- beta: Beta.]"
	if asTyped(last) != "next\n\n"+line {
		t.Fatalf("the next message went as %q", last)
	}
	if _, n2 := msgText(msgs[0]); n2 != note {
		t.Fatal("the note changed")
	}
	g3, _ := a.gens.Start(chatReq{SessionID: id, Message: "third", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g3)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	_, last = msgText(msgs[len(msgs)-1])
	_, second := msgText(msgs[3])
	if asTyped(last) != "third" || !strings.HasPrefix(second, "next\n\n"+line) {
		t.Fatalf("the third went as %q, the second as %q", last, second)
	}
	a.skills.SetOff("alpha", true)
	g4, _ := a.gens.Start(chatReq{SessionID: id, Message: "fourth", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, g4)
	msgs = lastRequest(t, logPath)["messages"].([]any)
	_, last = msgText(msgs[len(msgs)-1])
	if asTyped(last) != "fourth\n\n[Chimera: its skills changed since this chat was told them.\n\nNo longer offered (switched off or taken out): alpha.]" {
		t.Fatalf("the fourth went as %q", last)
	}
}

// skillOllama is a stand-in Ollama with qwen3:14b: it answers a skill pick (not streamed)
// with pick, and chats with reply ("ok" when it's empty), keeping what each was asked.
type skillOllama struct {
	srv    *httptest.Server
	mu     sync.Mutex
	pick   string
	reply  string
	loaded bool
	picks  []map[string]any
	chats  [][]ChatMessage
}

func newSkillOllama(t *testing.T) *skillOllama {
	o := &skillOllama{pick: `{"skills":["alpha"]}`, loaded: true}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`))
		case "/api/ps":
			if o.loaded {
				w.Write([]byte(`{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"context_length":16384}]}`))
			} else {
				w.Write([]byte(`{"models":[]}`))
			}
		case "/api/chat":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["stream"] == false {
				o.picks = append(o.picks, req)
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": o.pick}, "done": true})
				return
			}
			b, _ := json.Marshal(req["messages"])
			var msgs []ChatMessage
			json.Unmarshal(b, &msgs)
			o.chats = append(o.chats, msgs)
			reply := o.reply
			if reply == "" {
				reply = "ok"
			}
			b, _ = json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 1})
			w.Write(append(b, '\n'))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *skillOllama) counts() (picks, chats int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.picks), len(o.chats)
}

func (o *skillOllama) lastChat() []ChatMessage {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.chats[len(o.chats)-1]
}

// A chat on an Ollama model (no tools) gets a skill picked for it: only when its words
// point at one, by a model in memory here, else by the words; kept with the message
// and sent the same on later turns.
func TestOllamaChatsGetASkillPicked(t *testing.T) {
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.SkillsAuto = true }) // skills picked by their words, as before Dec 2
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	root := a.skills.dir
	writeTestSkill(t, root, "alpha", "Racing starter.", "racing, race, game", testSkillPage, "")
	writeTestSkill(t, root, "beta", "Snake starter.", "snake, game", testSkillPage, "")
	trustSkill(t, a.skills, "alpha")
	trustSkill(t, a.skills, "beta")

	gen, err := a.gens.Start(chatReq{Message: "make a racing game with Mars in the background", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	id := gen.sessionID
	if p, _ := o.counts(); p != 1 {
		t.Fatalf("%d picks asked", p)
	}
	o.mu.Lock()
	pick := o.picks[0]
	o.mu.Unlock()
	fb, _ := json.Marshal(pick["format"])
	pm, _ := json.Marshal(pick["messages"])
	if opts, _ := pick["options"].(map[string]any); opts["num_ctx"] != float64(16384) {
		t.Fatalf("the pick asked with %v, not the window the model is loaded with", pick["options"])
	}
	if pick["think"] != false || !strings.Contains(string(fb), `"enum":["alpha","beta"]`) || !strings.Contains(string(pm), "make a racing game with Mars") ||
		!strings.Contains(string(pm), "- alpha: Racing starter.") {
		t.Fatalf("the pick was asked as %s\n%s", fb, pm)
	}
	sent := o.lastChat()
	first := sent[len(sent)-1].Content
	sess, _ := a.sessions.Get(id)
	if !strings.HasPrefix(first, "make a racing game with Mars in the background\n\n"+sess.Messages[0].TimeLine+"\n\n[Chimera: a tested skill from Chimera fits this message: alpha.") ||
		!strings.Contains(first, "## The skill alpha: templates/alpha.html, tested as it is\n\n```html\n<!doctype html>") {
		t.Fatalf("the message went as %q", first)
	}
	if !reflect.DeepEqual(sess.Messages[0].Skills, []string{"alpha"}) || sess.Messages[0].SkillLine == "" || sess.Messages[0].Content != "make a racing game with Mars in the background" {
		t.Fatalf("saved as %+v", sess.Messages[0])
	}
	if sk, _ := a.skills.Get("alpha"); sk.Used != 1 {
		t.Fatalf("alpha used %d times", sk.Used)
	}

	// The next turn sends it the same, and words that point at nothing ask nothing.
	g2, _ := a.gens.Start(chatReq{SessionID: id, Message: "now make it faster", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g2)
	if p, _ := o.counts(); p != 1 {
		t.Fatalf("%d picks asked after a message with no skill's words", p)
	}
	sent = o.lastChat()
	sess, _ = a.sessions.Get(id)
	if sent[1].Content != first || sent[len(sent)-1].Content != "now make it faster\n\n"+sess.Messages[2].TimeLine {
		t.Fatalf("the next turn went as %+v", sent)
	}
	// A skill given already isn't given again; Write again asks nothing.
	g3, _ := a.gens.Start(chatReq{SessionID: id, Message: "make the racing game have two players", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g3)
	o.mu.Lock()
	last := o.picks[len(o.picks)-1]
	o.mu.Unlock()
	if fb, _ := json.Marshal(last["format"]); !strings.Contains(string(fb), `"enum":["beta"]`) {
		t.Fatalf("the second pick offered %s", fb)
	}
	before, _ := o.counts()
	g4, _ := a.gens.Start(chatReq{SessionID: id, Regenerate: true, Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g4)
	if p, _ := o.counts(); p != before {
		t.Fatal("Write again asked for a pick")
	}

	// The model says none fits: nothing goes with it.
	o.mu.Lock()
	o.pick = `{"skills":[]}`
	o.mu.Unlock()
	g5, _ := a.gens.Start(chatReq{Message: "which snake game was the first one?", Model: "qwen3:14b", Here: true})
	waitSaved(t, a, g5)
	if s, _ := a.sessions.Get(g5.sessionID); s.Messages[0].SkillLine != "" || len(s.Messages[0].Skills) != 0 {
		t.Fatalf("a question got %v", s.Messages[0].Skills)
	}

	// No model here to ask (nothing in memory, the chat's model chosen by the network):
	// a message asking to make something takes the skill its words point at most.
	o.mu.Lock()
	o.loaded = false
	o.mu.Unlock()
	a.ollama.check()
	before, _ = o.counts()
	g6, _ := a.gens.Start(chatReq{Message: "make a snake game please", Model: "qwen3:14b"})
	waitSaved(t, a, g6)
	if p, _ := o.counts(); p != before {
		t.Fatal("a pick was asked with no model in memory")
	}
	if s, _ := a.sessions.Get(g6.sessionID); !reflect.DeepEqual(s.Messages[0].Skills, []string{"beta"}) {
		t.Fatalf("by the words: %v", s.Messages[0].Skills)
	}
	if got := pickByWords(&skillJob{text: "is a snake game hard to make?", cands: []Skill{{Name: "beta", Keywords: []string{"snake"}}}}); got != nil {
		t.Fatalf("a question got %v by its words", got)
	}

	// The model in memory busy with another reply here isn't asked (Ollama would answer
	// only after it): the words decide at once.
	o.mu.Lock()
	o.loaded = true
	o.mu.Unlock()
	a.ollama.check()
	busy := &generation{id: "other", status: "running", subs: map[chan genEvent]struct{}{}, meta: genEvent{Local: true, Model: "qwen3:14b"}}
	a.gens.mu.Lock()
	a.gens.gens[busy.id] = busy
	a.gens.mu.Unlock()
	before, _ = o.counts()
	g7, _ := a.gens.Start(chatReq{Message: "make a snake game with two players", Model: "qwen3:14b"})
	waitSaved(t, a, g7)
	a.gens.mu.Lock()
	delete(a.gens.gens, busy.id)
	a.gens.mu.Unlock()
	if p, _ := o.counts(); p != before {
		t.Fatal("a pick was asked of a model busy with another reply")
	}
	if s, _ := a.sessions.Get(g7.sessionID); !reflect.DeepEqual(s.Messages[0].Skills, []string{"beta"}) {
		t.Fatalf("by the words while it was busy: %v", s.Messages[0].Skills)
	}
}

// The hidden Chrome a skill's test or check_page starts can't outlive Chimera: when
// Chimera ends (here, its end of the watchdog's pipe closes), Chrome's group is stopped.
func TestAHiddenChromeEndsWithChimera(t *testing.T) {
	chrome := chromePath()
	if chrome == "" || runtime.GOOS == "windows" {
		t.Skip("no Chrome here, or no watchdog")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	h, err := startHeadless(ctx, chrome, 400, 300)
	if err != nil {
		t.Fatal(err)
	}
	defer h.stop()
	if h.watch == nil {
		t.Fatal("no watchdog for Chrome")
	}
	beside := socketFolder(t, h.profile)
	loseWatch(h.watch) // as when Chimera is killed
	select {
	case <-h.exited:
	case <-time.After(15 * time.Second):
		t.Fatal("Chrome kept running after Chimera ended")
	}
	waitFor(t, "its profile to go with it", func() bool { return !fileExists(h.profile) })
	if fileExists(beside) {
		t.Errorf("%s stayed", beside)
	}
	if !groupGone(h.cmd.Process.Pid) {
		time.Sleep(time.Second) // its helpers go with the group
		if !groupGone(h.cmd.Process.Pid) {
			t.Fatal("Chrome's helpers kept running")
		}
	}
}

// Of a skill with several templates, only the one the message names goes with it.
func TestOnlyTheTemplateAMessageNamesGoes(t *testing.T) {
	sk := Skill{Name: "grid-games", Files: []SkillFile{{Path: "SKILL.md"}, {Path: "templates/snake.html"}, {Path: "templates/tic-tac-toe.html"}, {Path: "tests/snake.test.js"}}}
	for _, c := range []struct {
		msg        string
		send, left []string
	}{
		{"make a snake game where the snake is a train", []string{"templates/snake.html"}, []string{"templates/tic-tac-toe.html"}},
		{"can you make tic tac toe with emoji", []string{"templates/tic-tac-toe.html"}, []string{"templates/snake.html"}},
		{"make a grid game", []string{"templates/snake.html", "templates/tic-tac-toe.html"}, nil},
		{"make a tictactoe board", []string{"templates/tic-tac-toe.html"}, []string{"templates/snake.html"}},
		{"make a game with snakes on a grid", []string{"templates/snake.html"}, []string{"templates/tic-tac-toe.html"}},
	} {
		send, left := skillTemplatesFor(sk, c.msg)
		if !reflect.DeepEqual(send, c.send) || !reflect.DeepEqual(left, c.left) {
			t.Errorf("%q sends %v, leaves %v", c.msg, send, left)
		}
	}
	// A name's generic words needn't be there, the rest in any order; a name may be one
	// word or split, a word with an s or without the name's.
	puzzles := Skill{Name: "puzzle-games", Files: []SkillFile{{Path: "templates/game-2048.html"}, {Path: "templates/minesweeper.html"}, {Path: "templates/sudoku.html"}}}
	boards := Skill{Name: "board-games", Files: []SkillFile{{Path: "templates/chess.html"}, {Path: "templates/checkers.html"}}}
	for _, c := range []struct {
		sk   Skill
		msg  string
		send []string
	}{
		{puzzles, "make a 2048 game with a space theme", []string{"templates/game-2048.html"}},
		{puzzles, "make a mine sweeper game", []string{"templates/minesweeper.html"}},
		{puzzles, "make minesweeper and sudoku", []string{"templates/minesweeper.html", "templates/sudoku.html"}},
		{puzzles, "make a puzzle game", []string{"templates/game-2048.html", "templates/minesweeper.html", "templates/sudoku.html"}},
		{boards, "make a checker game where I play red", []string{"templates/checkers.html"}},
		{boards, "make a chess game I can play against the computer", []string{"templates/chess.html"}},
		{boards, "make a game of draughts", []string{"templates/chess.html", "templates/checkers.html"}},
	} {
		if send, _ := skillTemplatesFor(c.sk, c.msg); !reflect.DeepEqual(send, c.send) {
			t.Errorf("%q sends %v, want %v", c.msg, send, c.send)
		}
	}
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	g, _ := a.skills.Get("grid-games")
	line, names := a.skillLine([]Skill{g}, "make a snake game")
	if !reflect.DeepEqual(names, []string{"grid-games"}) || !strings.Contains(line, "templates/snake.html, tested as it is") || strings.Contains(line, "templates/tic-tac-toe.html, tested as it is") ||
		!strings.Contains(line, "It also has templates/tic-tac-toe.html, left out here") {
		t.Fatalf("the line for snake: %d characters\n%s", len(line), line[:min(600, len(line))])
	}

	// Three templates that don't all fit: the ones that do go, the last is named as left
	// out for room, rather than the whole skill being dropped.
	dir := writeTestSkill(t, a.skills.dir, "three", "Three big games.", "trio", "", "")
	big := testSkillPage + strings.Repeat("<!-- a long template -->\n", 700) // about 18,000 characters
	for _, n := range []string{"one", "two", "three"} {
		if err := os.WriteFile(filepath.Join(dir, "templates", n+".html"), []byte(big), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	freshSkills(a.skills)
	three, _ := a.skills.Get("three")
	line, names = a.skillLine([]Skill{three}, "make a trio game")
	if !reflect.DeepEqual(names, []string{"three"}) || len(line) > skillLineMax+1000 || !strings.Contains(line, "templates/one.html, tested as it is") ||
		!strings.Contains(line, "templates/three.html, tested as it is") || strings.Contains(line, "templates/two.html, tested as it is") ||
		!strings.Contains(line, "It also has templates/two.html, left out here for room") {
		t.Fatalf("three big templates: %d characters, %v\n%s", len(line), names, line[:min(900, len(line))])
	}
	line, _ = a.skillLine([]Skill{three}, "make game two")
	if !strings.Contains(line, "templates/two.html, tested as it is") || strings.Contains(line, "templates/one.html, tested as it is") ||
		!strings.Contains(line, "left out here: the message names the one below") {
		t.Fatalf("the one named: %s", line[:min(900, len(line))])
	}
}

// A model named outright whose window can't hold the message, the skill and the answer
// isn't given the skill (the reply says why); one that can is, with room for the answer.
func TestASkillIsLeftOutWhereItWontFit(t *testing.T) {
	o := newSkillOllama(t)
	a, _ := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	big := testSkillPage + strings.Repeat("<!-- a long template -->\n", 900) // about 23,000 characters
	writeTestSkill(t, a.skills.dir, "alpha", "Racing starter.", "racing", big, "")
	trustSkill(t, a.skills, "alpha")
	alpha, _ := a.skills.Get("alpha")
	a.node.mu.Lock()
	a.node.snap = &NetSnapshot{Devices: []DeviceView{{ID: "fx4", Name: "FX4", Online: true, Lending: true,
		Models: []ModelInfo{{Name: "gemma4:12b", CtxMax: 8192}, {Name: "qwen3.5:9b", CtxMax: 32768}}}}}
	a.node.mu.Unlock()
	ctx := context.Background()

	gen := &generation{id: "g1", sessionID: "nowhere", status: "running", subs: map[chan genEvent]struct{}{}}
	hist := []ChatMessage{{Role: "user", Content: "make a racing game"}}
	h, room := a.gens.applySkills(ctx, gen, &skillJob{text: "make a racing game", cands: []Skill{alpha}}, hist, chatReq{Model: "gemma4:12b", Target: "fx4"})
	if room != 0 || h[0].Content != "make a racing game" || !strings.Contains(gen.note, "Chimera's skill alpha was left out") || !strings.Contains(gen.note, "gemma4:12b on FX4 holds 8K") {
		t.Fatalf("8K: room %d, note %q, sent %q", room, gen.note, h[0].Content[:min(80, len(h[0].Content))])
	}

	s := a.sessions.New()
	s.Messages = []SessionMessage{{Role: "user", Content: "make a racing game", At: time.Now()}, {Role: "assistant", Status: "pending", GenID: "g2", At: time.Now()}}
	if err := a.sessions.Save(s); err != nil {
		t.Fatal(err)
	}
	gen2 := &generation{id: "g2", sessionID: s.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	hist = []ChatMessage{{Role: "user", Content: "make a racing game"}}
	h, room = a.gens.applySkills(ctx, gen2, &skillJob{text: "make a racing game", cands: []Skill{alpha}}, hist, chatReq{Model: "qwen3.5:9b", Target: "fx4"})
	if room < len(big)/3 || !strings.Contains(h[0].Content, "a tested skill from Chimera fits this message: alpha") || gen2.note != "" {
		t.Fatalf("32K: room %d, note %q", room, gen2.note)
	}
	if need := historyTokens(h) + 2048 + room; ctxBucket(need, 32768) != 32768 {
		t.Fatalf("the reply would ask for %d tokens, a %d window", need, ctxBucket(need, 32768))
	}
	if got, _ := a.sessions.Get(s.ID); !reflect.DeepEqual(got.Messages[0].Skills, []string{"alpha"}) {
		t.Fatalf("saved as %v", got.Messages[0].Skills)
	}
}

// Picking by words alone: a longer phrase says more than a word, and a word and its
// plural count once (the second batch of skills, Nov 28).
func TestPickingByWordsPrefersTheLongerPhrase(t *testing.T) {
	fps := Skill{Name: "first-person-3d", Keywords: []string{"first person shooter", "fps game", "3d shooter", "zombie fps"}}
	topdown := Skill{Name: "top-down-shooter", Keywords: []string{"shooter", "top-down shooter", "zombies", "zombie", "shooting game"}}
	canvas := Skill{Name: "canvas-game", Keywords: []string{"game", "games", "arcade"}}
	for _, c := range []struct {
		text string
		want string
	}{
		{"make a first person shooter with zombies", "first-person-3d"},
		{"make a top down zombie shooter", "top-down-shooter"},
		{"make a shooter where zombies attack my house", "top-down-shooter"},
		{"make an arcade game", "canvas-game"},
	} {
		got := pickByWords(&skillJob{text: c.text, cands: []Skill{canvas, fps, topdown}})
		if len(got) != 1 || got[0].Name != c.want {
			t.Errorf("%q picked %v, want %s", c.text, got, c.want)
		}
	}
}

// A phrase still matches with a word or two between its words, in order: a real test chat,
// "make a first person zombie shooter in 3d", missed first-person-3d without it (Nov 28).
func TestAPhraseMatchesWithWordsBetween(t *testing.T) {
	fps := Skill{Name: "first-person-3d", Keywords: []string{"first person shooter"}}
	for _, c := range []struct {
		text string
		hit  bool
	}{
		{"make a first person zombie shooter in 3d", true},
		{"make a first person, fast, scary shooter", true},
		{"make a first person game", false},
		{"make a shooter for the first person who asks", false},
		{"first of all, a person with a really very long shooter", false},
	} {
		if got := len(skillHits(fps, skillWords(c.text))) > 0; got != c.hit {
			t.Errorf("%q: hit %v", c.text, got)
		}
	}
	// A phrase of two words takes one word between, not two.
	links := Skill{Name: "link-in-bio", Keywords: []string{"links page", "kanban board"}}
	for _, c := range []struct {
		text string
		hit  bool
	}{
		{"make a links page for my bakery", true},
		{"make a kanban style board", true},
		{"make the links on the page open in new tabs", false},
		{"make a kanban for my team, on a board", false},
	} {
		if got := len(skillHits(links, skillWords(c.text))) > 0; got != c.hit {
			t.Errorf("%q: hit %v", c.text, got)
		}
	}
}

// The chip that suggests one, or two, under the message box (testdata/web_skillhint_test.js, with Node).
func TestThePageSuggestsASkill(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_skillhint_test.js").CombinedOutput(); err != nil {
		t.Fatalf("%s\n%v", out, err)
	}
}

// Each of Chimera's own skills gets the requests meant for it when the words decide (no
// model in memory to ask), and its keywords don't take another's: the night's test
// prompts of Nov 28 and requests that sit between two skills.
func TestEachOfChimerasSkillsGetsItsRequests(t *testing.T) {
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	all := a.skills.Offered()
	if len(all) < 34 {
		t.Fatalf("%d of Chimera's skills offered", len(all))
	}
	pick := func(text string) string {
		words := skillWords(text)
		var cands []Skill
		for _, sk := range all {
			if !sk.Style && len(skillHits(sk, words)) > 0 { // a style is only given when called
				cands = append(cands, sk)
			}
		}
		got := pickByWords(&skillJob{text: text, cands: cands})
		if len(got) == 0 {
			return ""
		}
		return got[0].Name
	}
	for _, c := range []struct{ text, want string }{
		{"make a chess game I can play against the computer", "board-games"},
		{"make a checkers game where I play red against the computer", "board-games"},
		{"make a board game against the computer", "board-games"},
		{"make a 2048 game with a space theme", "puzzle-games"},
		{"make a minesweeper game", "puzzle-games"},
		{"make a sudoku game with three difficulty levels", "puzzle-games"},
		{"make a text adventure where I explore a haunted lighthouse", "text-adventure"},
		{"make a choose your own adventure story about a space station running out of air", "text-adventure"},
		{"make a physics sandbox where I can drop boxes and balls and drag them around", "physics-sandbox"},
		{"make a plinko game with real physics", "physics-sandbox"},
		{"make a space shooter where my ship fights waves of aliens and a boss", "space-shooter"},
		{"make a bullet hell shmup with neon colors", "space-shooter"},
		{"make flashcards to learn spanish words", "flashcards"},
		{"make flash cards to study for my biology exam", "flashcards"},
		{"make a spaced repetition study app for the periodic table", "flashcards"},
		{"make a page of charts for a coffee shop: monthly sales, a pie chart of drinks and a heatmap of busy hours", "charts"},
		{"make a sankey diagram of where my monthly budget goes", "charts"},
		{"make a bar chart of my weekly running distance", "charts"},
		{"make a sortable data table of 40 employees with search and csv export", "data-table"},
		{"make a csv viewer where I can paste data and filter the columns", "data-table"},
		{"make a kanban board for planning my youtube videos", "kanban-board"},
		{"make a scrum board for a small software team", "kanban-board"},
		{"make a mortgage calculator with a chart of the payments", "calculator"},
		{"make a calorie and macro calculator for a gym", "calculator"},
		{"make a timeline of the history of space exploration", "timeline-stepper"},
		{"make a step by step onboarding guide for a new photo editing app", "timeline-stepper"},
		{"make a code diff viewer that compares two versions of a python function", "code-viewer"},
		{"make a javascript playground where I can run code and see the console", "code-playground"},
		{"make a portfolio website for a 3D artist", "portfolio-site"},
		{"make an online resume website for a mechanical engineer", "portfolio-site"},
		{"make a documentation site for a weather API", "docs-site"},
		{"make a wiki for my tabletop RPG campaign", "docs-site"},
		{"make an online store for a sneaker brand", "storefront"},
		{"make an ecommerce site that sells house plants", "storefront"},
		{"make a link in bio page for a music producer", "link-in-bio"},
		{"make a links page for my bakery's instagram", "link-in-bio"},
		{"make a product comparison page for three electric bikes", "comparison-cards"},
		{"make a pricing plan comparison for a cloud storage app", "comparison-cards"},
		{"make a third person shooter where a marine fights zombies", "third-person-shooter"},
		{"build me a third-person shooter set in a ruined city", "third-person-shooter"},
		{"make me a third person zombie shooter with cars to hide behind", "third-person-shooter"},
		{"make an over the shoulder shooter in a desert town", "third-person-shooter"},
		{"make a third person sword fighting game with a knight", "third-person-duel"},
		// The older skills keep theirs.
		{"make a quiz about world capitals", "quiz-app"},
		{"make a trivia quiz about 90s movies", "quiz-app"},
		{"make a sales dashboard for a car dealership", "dashboard"},
		{"make an admin dashboard with kpis", "dashboard"},
		{"make a snake game", "grid-games"},
		{"make a tic tac toe game", "grid-games"},
		{"make a connect four game", "grid-games"},
		{"make a top-down zombie survival shooter", "top-down-shooter"},
		{"make a website for my landscaping company", "landing-page"},
		{"make a landing page for a meditation app", "landing-page"},
		{"make a to-do list for my moving house tasks", "list-app"},
		{"make a platformer where a cat jumps across rooftops", "platformer"},
		{"make a first person zombie shooter in 3d", "first-person-3d"},
		{"make a blackjack game with a neon casino look", "card-games"},
		{"make a turn-based battle game where wizards cast fire and ice spells", "turn-based-battle"},
		{"make a minecraft style block world where I can break and place blocks", "voxel-world"},
		{"make an endless runner where a robot jumps over cacti", "endless-runner"},
		{"make a top-down racing game on Mars", "racing-game"},
		{"make a flappy style game where a bat flies through caves", "one-button-flyer"},
		// The second night set's other words for the same skills.
		{"create a chess board where I play black against an AI", "board-games"},
		{"make a vertical shooter with power-ups and a boss fight", "space-shooter"},
		{"make study cards for learning Japanese hiragana", "flashcards"},
		{"make a task board for planning my band's tour", "kanban-board"},
		{"make a developer portfolio for a game programmer", "portfolio-site"},
		{"make a 2048 clone where the tiles are planets", "puzzle-games"},
		{"make an interactive fiction game set in a rainy cyberpunk city", "text-adventure"},
		{"make a page of graphs for my solar panels: a line chart per day and a bar chart per month", "charts"},
		{"make a compound interest calculator for my savings", "calculator"},
		{"make a user guide for my 3D printer", "docs-site"},
		{"make a linktree style page for a tattoo artist", "link-in-bio"},
		{"make a marble run with ramps and a goal", "physics-sandbox"},
		{"make a data grid of my vinyl record collection with filters", "data-table"},
		{"make a product roadmap page for a drone startup", "timeline-stepper"},
		{"make a syntax highlighter page for my python and javascript snippets", "code-viewer"},
		{"make an online shop for handmade candles with a shopping cart", "storefront"},
		{"make a comparison table of three laptops for students", "comparison-cards"},
		{"build a checkers game against the computer with a wooden look", "board-games"},
		{"build minesweeper with a neon look", "puzzle-games"},
		{"make a story game where I'm a knight searching for a lost dragon", "text-adventure"},
		{"make a slingshot game that knocks over towers of blocks", "physics-sandbox"},
		{"make a galaxy shooter where enemies fly in formations", "space-shooter"},
		{"make an anki style flashcard app for medical terms", "flashcards"},
		{"make a heatmap of my gym visits by weekday and hour", "charts"},
		{"make an admin table of orders with paging and csv export", "data-table"},
		{"make a trello style board for my wedding to-dos", "kanban-board"},
		{"make a tip calculator for splitting a restaurant bill", "calculator"},
		{"make a multi step form for booking a dog grooming appointment", "timeline-stepper"},
		{"make a code playground where I can run javascript and see the output", "code-playground"},
		{"make a javascript repl for practicing array methods", "code-playground"},
		{"make a page where I can try javascript and see what it logs", "code-playground"},
		{"make a photography portfolio for a wedding photographer", "portfolio-site"},
		{"make a knowledge base for a small IT help desk", "docs-site"},
		{"make a merch store for my band", "storefront"},
		{"make a creator page with all my links for my gaming channel", "link-in-bio"},
		{"make a feature comparison page for three project management apps", "comparison-cards"},
		{"make a sudoku with pencil marks and hints", "puzzle-games"},
		{"make a third person fighter game: I play a knight against a skeleton warrior", "third-person-duel"},
		{"build a simple 3d sword fighting game with rigged characters", "third-person-duel"},
		{"make a souls like duel in a castle courtyard", "third-person-duel"},
		{"create a third-person melee combat game", "third-person-duel"},
		// The iPhone Duo skills (Dec 2).
		{"make a game for my iphone duo where a bee collects flowers", "duo-game"},
		{"make a touch game for a foldable phone with a virtual joystick", "duo-game"},
		{"make a mobile game where you dodge falling rocks", "duo-game"},
		{"make a 3d twin stick shooter for my iphone duo", "duo-3d"},
		{"make a 3d mobile game where a robot fights drones", "duo-3d"},
		{"make a 3d game for my foldable phone with knights and skeletons", "duo-3d"},
		// Pictures that live from their light and weather (Dec 25 2026).
		{"make an atmospheric 3d scene of a harbour in the fog", "atmosphere"},
		{"make a moody 3d scene of a campfire in the snow", "atmosphere"},
		{"build an artistic three.js scene of a lighthouse at night", "atmosphere"},
		{"make a small work of art in three.js: a boat on a dark lake", "atmosphere"},
		{"make a piece of 3d art with northern lights over a frozen lake", "atmosphere"},
		{"make an animated 3d ocean at night for my wall", "atmosphere"},
		{"make a 3d night scene with a lighthouse and a stormy sea", "atmosphere"},
		// Pixel art, drawn with a kit (Dec 26 2026).
		{"make a parallax scene of a harbour at night in the rain", "parallax"},
		{"make me a layered painting of a mountain village in the snow", "parallax"},
		{"make a landing page with a parallax effect for my bakery", "landing-page"},
		{"make pixel art of a small harbour at night", "pixel-art"},
		{"make me a tileset of dithered textures for a dungeon", "pixel-art"},
		{"create 8-bit textures of stone, moss and lava", "pixel-art"},
		{"draw an animated sprite of a ghost with a lantern, i want to save it as a png", "pixel-art"},
		{"make 16-bit sprites of a fox, an owl and a bear", "pixel-art"},
		{"make a sprite sheet of a slime that hops", "pixel-art"},
		{"make it look like an old vhs tape", "fx"},
		{"make me a page with sliders to color grade a photo", "fx"},
		{"create a crt effect with scanlines", "fx"},
		{"make it look like a 35mm film with film grain", "fx"},
		{"make a 3d viewer for a sprite of mine", "three-scene"},
		{"make a three.js page that shows my excavator and lets me turn it", "three-scene"},
		{"make a 3d viewer for a model of my house", "three-scene"},
		{"write me a short story about a storm at sea", ""},
		{"make a landing page for a northern lights tour", "landing-page"},
		// Words that point elsewhere or at nothing (Nov 28's keyword changes).
		{"make a physics based platformer game", "platformer"},
		{"make a multiple choice game about dogs", "quiz-app"},
		{"make a space themed racing game", "racing-game"},
		{"make me a personal website", "portfolio-site"},
		{"make a calculator app with big buttons", "calculator"},
		{"write a blender script that bakes a 2048 px texture", ""},
		{"write a python client from the api documentation", ""},
		{"make the links on the page open in new tabs", ""},
		{"write me a short story about a dragon", ""},
	} {
		if got := pick(c.text); got != c.want {
			t.Errorf("%q went to %q, want %s", c.text, got, c.want)
		}
	}
	// A game in pixel art gets the game's own starting point and what its pictures are drawn with; pictures for a game only that.
	both := func(text string) (names []string) {
		words := skillWords(text)
		var cands []Skill
		for _, sk := range all {
			if !sk.Style && len(skillHits(sk, words)) > 0 {
				cands = append(cands, sk)
			}
		}
		for _, sk := range pickByWords(&skillJob{text: text, cands: cands, offer: true}) {
			names = append(names, sk.Name)
		}
		return names
	}
	for text, want := range map[string]string{
		"make a pixel art platformer with a fox":                               "platformer pixel-art",
		"make a space shooter with 8-bit sprites":                              "space-shooter pixel-art",
		"build an endless runner in pixel art where a cat runs over the roofs": "endless-runner pixel-art",
		"make a platformer with a fox":                                         "platformer",
		"make 8-bit sprites for my platformer game":                            "pixel-art",
		"make pixel art textures of brick and moss for a first person shooter": "pixel-art",
		"make a pixel art picture of a harbour":                                "pixel-art",
		"make a platformer with a crt filter":                                  "platformer fx",
		"make a racing game with a game boy look":                              "racing-game fx",
		"make a small harbour scene in three.js with film grain":               "three-scene fx",
		"make a noir detective text adventure":                                 "text-adventure",
		"make a platformer with sound fx":                                      "platformer",
		"add a vhs look to my game":                                            "fx",
		"put some film grain and a vignette on it":                             "fx",
		"can you give it a crt effect?":                                        "fx",
		"give the zombies a minesweeper hat":                                   "",
		"add two more levels to the platformer":                                "",
		"why does film grain look good?":                                       "",
	} {
		if got := strings.Join(both(text), " "); got != want {
			t.Errorf("%q went to %q, want %q", text, got, want)
		}
	}
	// What's meant for a program of its own gets no page's starting point, whatever its words are about.
	for text, want := range map[string]string{
		"write a blender script that adds film grain and a vignette in the compositor": "",
		"write a python script that adds film grain to a video with ffmpeg":            "",
		"make a lut for davinci resolve that looks like kodak film":                    "",
		"make a vhs effect in after effects":                                           "",
		"make a crt shader for blender":                                                "",
		"add film grain to my blender render":                                          "",
		"write a python script that draws charts with matplotlib":                      "",
		"make a page that shows my blender renders with film grain":                    "fx",
		"make a flashcards app to learn python functions":                              "flashcards",
		"make a landing page for my blender add-on":                                    "landing-page",
	} {
		if got := strings.Join(a.suggestSkills("", text, chatReq{}), " "); got != want {
			t.Errorf("for %q it suggests %q, want %q", text, got, want)
		}
	}
	// One that adds to a page is offered again in a chat it was given to; one to build from isn't.
	sess := a.sessions.New()
	sess.Messages = []SessionMessage{{Role: "user", Content: "/platformer /fx a fox", Skills: []string{"platformer", "fx"}}, {Role: "assistant", Content: "Here it is."}}
	a.sessions.Save(sess)
	if got := strings.Join(a.suggestSkills(sess.ID, "make it look like an old vhs tape", chatReq{}), " "); got != "fx" {
		t.Errorf("in a chat that has it already: %q", got)
	}
	if got := strings.Join(a.suggestSkills(sess.ID, "make a platformer with a crt filter", chatReq{}), " "); got != "fx" {
		t.Errorf("a platformer again: %q", got)
	}
	// Where skills are picked by themselves, it goes with a new page, never over one the chat has.
	if j := a.skillJobFor(&Session{}, "make a platformer with a crt filter", chatReq{}, false); j == nil || !hasSkill(j.cands, "fx") {
		t.Errorf("a new page picks %+v", j)
	}
	sess.Messages[1].Content = "Here it is.\n\n```html\n<!doctype html>\n<html><body><canvas></canvas><script>draw()</script></body></html>\n```"
	if j := a.skillJobFor(sess, "make it look like an old vhs tape", chatReq{}, false); j != nil {
		t.Errorf("over the page it picks %+v", j.cands)
	}
	if got := pickByWords(&skillJob{text: "add a vhs look to my game", cands: []Skill{{Name: "fx", Keywords: []string{"vhs look"}, Adds: true}}}); len(got) != 0 {
		t.Errorf("adding to something isn't making it: %+v", got)
	}
	// A third-person shooter isn't a sword fight (the user's marine and zombies, Nov 29).
	for _, text := range []string{"make a third person zombie shooter",
		"hey can u make a simple third person shooter game with a marine in a ghillie suit who is shooting zombies?"} {
		words := skillWords(text)
		if sk, _ := a.skills.Get("third-person-duel"); len(skillHits(sk, words)) > 0 {
			t.Errorf("the sword duel claims %q", text)
		}
	}
}

// A chat that started from a game takes no other game's starting point by its words,
// and Ask it to fix that's message takes none at all; a /name still adds one. One real
// follow-up saying "zombies" pulled the top-down shooter into a third-person shooter.
func TestAGameChatTakesNoOtherGame(t *testing.T) {
	a, _ := engineApp(t, nil)
	a.skills.installBuiltins()
	req := chatReq{Detail: "off"}
	picks := func(j *skillJob) []string {
		var out []string
		if j != nil {
			for _, sk := range j.cands {
				out = append(out, sk.Name)
			}
		}
		return out
	}
	after := func(skill string) *Session {
		return &Session{Messages: []SessionMessage{{Role: "user", Content: "make it", Skills: []string{skill}}, {Role: "assistant", Content: "done"}}}
	}
	game := after("third-person-shooter")
	if got := picks(a.skillJobFor(&Session{}, "make the zombies faster", req, false)); !contains(got, "top-down-shooter") {
		t.Fatalf("a new chat: %v", got)
	}
	if got := picks(a.skillJobFor(game, "make the zombies faster", req, false)); len(got) != 0 {
		t.Fatalf("a game chat: %v", got)
	}
	if got := picks(a.skillJobFor(game, "and a dashboard of my kills", req, false)); !contains(got, "dashboard") {
		t.Fatalf("a game chat asking for an app: %v", got)
	}
	if got := picks(a.skillJobFor(after("dashboard"), "now a zombie game", req, false)); !contains(got, "top-down-shooter") {
		t.Fatalf("an app chat: %v", got)
	}
	fix := pageFixAsk + " Chimera played it in a hidden Chrome and found:\n- script error. Line 6 is `zombies = [];`\n\nFix that and send the whole page again, as one HTML file."
	if j := a.skillJobFor(&Session{}, fix, req, false); j != nil {
		t.Fatalf("Ask it to fix that picked %v", picks(j))
	}
	signal, _ := a.skills.Get("signal")
	if got := picks(a.calledJob(game, "/signal restyle the zombies menu", req, []Skill{signal})); len(got) != 0 {
		t.Fatalf("a style called in a game chat: %v", got)
	}
	topDown, _ := a.skills.Get("top-down-shooter")
	if j := a.calledJob(game, "/top-down-shooter a top-down level too", req, []Skill{topDown}); len(j.called) != 1 {
		t.Fatalf("called by name: %+v", j.called)
	}
	for _, n := range []string{"canvas-game", "third-person-shooter", "card-games", "three-scene"} {
		if sk, ok := a.skills.Get(n); !ok || !sk.Game {
			t.Errorf("%s isn't marked a game", n)
		}
	}
	for _, n := range []string{"dashboard", "dark-ui", "landing-page", "code-playground"} {
		if sk, ok := a.skills.Get(n); !ok || sk.Game {
			t.Errorf("%s is marked a game", n)
		}
	}
}

// Skills go only when a message calls them by /name, unless Settings lets Chimera pick them
// (Dec 2, the user's: a website on FX2 got a look picked by its words, which took over the
// request). Nothing is picked or asked, a /name still goes, the page is told which skill the
// words fit, and a new engine chat's note says to use one only when the person asks; a chat
// keeps the note it started with when the setting changes.
func TestSkillsGoOnlyWhenCalled(t *testing.T) {
	o := newSkillOllama(t)
	a, logPath := engineApp(t, nil)
	a.ollama = NewOllamaMonitor(a, o.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	writeTestSkill(t, a.skills.dir, "alpha", "Racing starter.", "racing, race, game", testSkillPage, "")
	trustSkill(t, a.skills, "alpha")
	if a.config().SkillsAuto {
		t.Fatal("skills are picked by themselves by default")
	}
	words := "make a racing game with Mars in the background"
	gen, err := a.gens.Start(chatReq{Message: words, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	if p, c := o.counts(); p != 0 || c != 1 {
		t.Fatalf("%d picks asked, %d chats", p, c)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	if u := sess.Messages[0]; u.SkillLine != "" || len(u.Skills) > 0 {
		t.Fatalf("the message went with %v: %q", u.Skills, u.SkillLine)
	}
	if last := o.lastChat(); strings.Contains(last[len(last)-1].Content, "tested skill") {
		t.Fatalf("the model was given a skill: %q", last[len(last)-1].Content)
	}

	// The page is told which skill the words fit, and none for a question or a message that calls one.
	if got := a.suggestSkills("", words, chatReq{}); !reflect.DeepEqual(got, []string{"alpha"}) {
		t.Fatalf("suggested %v", got)
	}
	for _, s := range []string{"/alpha " + words, "what makes a racing game fun?", "hello there friend", ""} {
		if got := a.suggestSkills("", s, chatReq{}); got != nil {
			t.Fatalf("%q: suggested %v", s, got)
		}
	}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()
	body := strings.NewReader(`{"text":"` + words + `"}`)
	req, _ := http.NewRequest("POST", srv.URL+"/api/skills/suggest", body)
	req.Header.Set("X-Chimera", "1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var got struct{ Skills []string }
	json.NewDecoder(res.Body).Decode(&got)
	res.Body.Close()
	if res.StatusCode != 200 || !reflect.DeepEqual(got.Skills, []string{"alpha"}) {
		t.Fatalf("the route: %d %v", res.StatusCode, got.Skills)
	}

	// Called by name, it goes, and no model is asked to pick.
	g2, err := a.gens.Start(chatReq{Message: "/alpha " + words, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	s2, _ := a.sessions.Get(g2.sessionID)
	if u := s2.Messages[0]; !reflect.DeepEqual(u.Skills, []string{"alpha"}) || u.SkillLine == "" {
		t.Fatalf("called by name, it went with %v", u.Skills)
	}
	if p, _ := o.counts(); p != 0 {
		t.Fatalf("%d picks asked", p)
	}

	// A new engine chat's note lists the skills, to use only when asked.
	g3, err := a.gens.Start(chatReq{Message: "hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g3)
	_, note := msgText(lastRequest(t, logPath)["messages"].([]any)[0])
	if !strings.Contains(note, "Use one only when the person asks for it") || !strings.Contains(note, "The skills:\n- alpha: Racing starter.") ||
		strings.Contains(note, "When a request matches one") || !strings.Contains(note, toolsSentenceReach+": list_files") {
		t.Fatalf("the note:\n%s", note)
	}
	spec, _ := a.engines.Spec("fake")
	kit := a.startKit(spec.context(), false)
	if v := engineView(t, a, "fake"); v.NoteTokens != estimateTokens(spec.noteFor(kit, true, a.deskFacts(), a.skillIndexFor(toolSetVersion), withDiagrams(diagramsFor(kit), "")))+roomLineTokens+kit.tokens() {
		t.Fatalf("a new chat's note is counted as %d tokens", v.NoteTokens)
	}

	// With Settings' switch on: picked by the model here, and the note's words from before.
	a.updateConfig(func(c *Config) { c.SkillsAuto = true })
	g4, err := a.gens.Start(chatReq{Message: words, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g4)
	s4, _ := a.sessions.Get(g4.sessionID)
	if p, _ := o.counts(); p != 1 || !reflect.DeepEqual(s4.Messages[0].Skills, []string{"alpha"}) {
		t.Fatalf("%d picks asked; it went with %v", p, s4.Messages[0].Skills)
	}
	g5, err := a.gens.Start(chatReq{Message: "hello", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g5)
	s5, _ := a.sessions.Get(g5.sessionID)
	if s5.Start.Note != spec.noteFor(kitOf(s5.Start), false, a.deskFacts(), s5.Start.Skills, withDiagrams(diagramsFor(kitOf(s5.Start)), notesBlock(s5.Start.Notes))) || !strings.Contains(s5.Start.Note, "When a request matches one") {
		t.Fatalf("with the switch on, the note:\n%s", s5.Start.Note)
	}

	// The chat that started while skills went only by name keeps its note.
	g6, err := a.gens.Start(chatReq{SessionID: g3.sessionID, Message: "again", Model: "engine:fake", Thinking: "off"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g6)
	if _, n := msgText(lastRequest(t, logPath)["messages"].([]any)[0]); n != note {
		t.Fatal("the chat's note changed with the setting")
	}
}

// A skill open in one window as another changes it (testdata/web_skills_test.js, with Node).
func TestAnOpenSkillShowsWhatAnotherWindowSaved(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	out, err := exec.Command(node, "testdata/web_skills_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// A skill's file may hold a folder of colour tables (/fx's looks.js), and its window still shows and saves it (Dec 26 2026: over
// 200 KB it said that the file isn't text).
func TestASkillsWindowTakesALargeFile(t *testing.T) {
	a, _ := engineApp(t, nil)
	dir := writeTestSkill(t, a.skills.dir, "veil", "A veil over a picture.", "veil", testSkillPage, "")
	os.MkdirAll(filepath.Join(dir, "assets"), 0o755)
	looks := "window.looks = [\n" + strings.Repeat(`"`+strings.Repeat("AbC9", 36000)+"\",\n", 20) + "];\n"
	os.WriteFile(filepath.Join(dir, "assets", "looks.js"), []byte(looks), 0o644)
	ask := func(method, body string) (int, string) {
		req := httptest.NewRequest(method, "http://127.0.0.1:7470/api/skills/veil", strings.NewReader(body))
		req.Header.Set("X-Chimera", "1")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	var got struct {
		Files []skillFileView `json:"files"`
	}
	code, body := ask("GET", "")
	json.Unmarshal([]byte(body), &got)
	if i := slices.IndexFunc(got.Files, func(f skillFileView) bool { return f.Path == "assets/looks.js" }); code != 200 || i < 0 || got.Files[i].Text != looks {
		t.Fatalf("a file of %s isn't shown (%d)", humanBytes(int64(len(looks))), code)
	}
	put := func(text string) (int, string) {
		b, _ := json.Marshal(map[string]any{"files": map[string]string{"assets/looks.js": text}})
		return ask("PUT", string(b))
	}
	if code, body := put(looks + "// one more\n"); code != 200 {
		t.Fatalf("it can't be saved: %d %s", code, body)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "assets", "looks.js")); string(b) != looks+"// one more\n" {
		t.Fatal("what was saved isn't what was sent")
	}
	if sk, _ := a.skills.Get("veil"); sk.Problem != "" {
		t.Fatalf("with it the skill can't be used: %s", sk.Problem)
	}
	if code, body := put(strings.Repeat("x", skillFileMax+1)); code == 200 || !strings.Contains(body, "over the 6 MB a skill's file may be") {
		t.Fatalf("one that's too large: %d %s", code, body)
	}
}
