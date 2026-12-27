package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What models write in a plan without a slip of thought is put right and not sent back. Every slip here is one that a real
// model made in the first 50 plans (Dec 27 2026).
func TestSmallSlipsInAPlanArePutRight(t *testing.T) {
	c := orchBench(t)
	const ok = `"checks": [{"kind": "length", "min": 1}]`
	piece := func(more string) string { return `{"pieces": [{"id": "a", ` + more + `}]}` }
	for name, x := range map[string]struct {
		plan string
		is   func(p *orchPlan) bool
	}{
		"make_assets' own names, everywhere": {`{"pieces": [{"id": "art", "by": "tool", "tool": "make_assets", "args": {"assets": [{"name": "boat", "kind": "character", "look": "a boat with a face"}, {"name": "hero", "kind": "picture", "look": "a harbor"}]},
			"makes": ["assets/boat.glb", "assets/hero.png"], "checks": [{"kind": "look", "file": "assets/hero.png", "ask": "Is hero.png a harbor?"}]},
			{"id": "eyes", "by": "job", "uses": ["assets/hero.png"], "prompt": "Say what assets/hero.png shows.", ` + ok + `}],
			"build": {"makes": ["index.html"], "checks": [{"kind": "has", "words": ["hero.png", "assets/boat.glb"]}]}}`, func(p *orchPlan) bool {
			art, eyes := p.Pieces[0], p.Pieces[1]
			return slices.Equal(art.Makes, []string{"characters/boat.glb", "assets/hero.jpg"}) && art.Checks[0].File == "assets/hero.jpg" && art.Checks[0].Ask == "Is hero.jpg a harbor?" &&
				slices.Equal(eyes.Uses, []string{"assets/hero.jpg"}) && slices.Equal(eyes.DependsOn, []string{"art"}) && eyes.Prompt == "Say what assets/hero.jpg shows." &&
				slices.Equal(p.Build.Checks[0].Words, []string{"hero.jpg", "characters/boat.glb"})
		}},
		"the one file it can only be": {piece(`"by": "tool", "tool": "make_assets", "args": {"assets": [{"name": "oar", "kind": "object", "look": "an oar"}]}, "makes": ["wooden-paddle.glb"]`), func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[0].Makes, []string{"assets/oar.glb"}) && p.Pieces[0].Checks[0].Kind == "model"
		}},
		"a Head's own ending": {piece(`"by": "head", "head": "zimage-mac", "prompt": "a fox", "makes": ["fox.jpg"], "checks": [{"kind": "picture", "file": "fox.jpg"}]`), func(p *orchPlan) bool {
			return p.Pieces[0].Makes[0] == "fox.png" && p.Pieces[0].Checks[0].File == "fox.png"
		}},
		"a Head called like a tool": {piece(`"by": "tool", "tool": "zimage-mac", "computer": "Laptop", "args": {"prompt": "a fox", "count": 2, "name": "fox"}, "makes": ["fox.png"]`), func(p *orchPlan) bool {
			a := p.Pieces[0]
			return a.By == byHead && a.Head == "zimage-mac" && a.Tool == "" && a.Prompt == "a fox" && len(a.Options) == 1 && a.Options["count"] != nil && a.Computer == "Laptop" && a.Checks[0].Kind == "picture"
		}},
		"a Head's computer among its args": {piece(`"by": "tool", "tool": "zimage-mac", "args": {"prompt": "a fox", "computer": "Laptop"}, "makes": ["fox.png"]`), func(p *orchPlan) bool {
			return p.Pieces[0].Computer == "Laptop" && len(p.Pieces[0].Options) == 0
		}},
		"a Head's file among its options": {piece(`"by": "head", "head": "hunyuan3d-mac", "options": {"image": "pier.png"}, "makes": ["pier.glb"]`), func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[0].Uses, []string{"pier.png"}) && len(p.Pieces[0].Options) == 0 && p.Pieces[0].Checks[0].Kind == "model"
		}},
		"a writer that would check itself": {piece(`"by": "job", "prompt": "Write.", "uses": ["old.html"], "makes": ["b.md"], "tools": ["read_file", "write_file", "check_page", "web_search"], ` + ok), func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[0].Tools, []string{"web_search"})
		}},
		"a reader of what's before it": {piece(`"by": "job", "prompt": "Judge it.", "uses": ["story.txt"], "tools": ["read_file", "search_files"]`), func(p *orchPlan) bool {
			return len(p.Pieces[0].Tools) == 0 && p.Pieces[0].Checks[0].Kind == "length"
		}},
		"words that are shown": {piece(`"by": "job", "prompt": "Judge it.", "show": ["story.txt", "pier.png"], "computer": "Laptop"`), func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[0].Show, []string{"pier.png"}) && slices.Contains(p.Pieces[0].Uses, "story.txt")
		}},
		"a model that's elsewhere": {piece(`"by": "job", "prompt": "Write.", "computer": "Desk", "model": "grand:35b"`), func(p *orchPlan) bool {
			return p.Pieces[0].Computer == "" && p.Pieces[0].Model == "grand:35b"
		}},
		"what only a job has": {piece(`"by": "tool", "tool": "read_file", "computer": "Attic", "model": "grand:35b", "tools": ["read_file"], "args": {"path": "story.txt"}, "makes": ["story.txt"], "checks": [{"kind": "has", "file": "story.txt", "words": ["sea"]}]`), func(p *orchPlan) bool {
			a := p.Pieces[0]
			return a.Computer == "" && a.Model == "" && a.Tools == nil && len(a.Makes) == 0 && a.Checks[0].File == ""
		}},
		"a Head's options among its args": {piece(`"by": "head", "head": "trellis-3d", "args": {"options": {"texture": true}, "seed": 7}, "uses": ["pier.png"], "makes": ["pier.glb"]`), func(p *orchPlan) bool {
			a := p.Pieces[0]
			return len(a.Args) == 0 && len(a.Options) == 2 && a.Options["texture"] == true && a.Options["seed"] == 7.0
		}},
		"a job called a Head": {piece(`"by": "head", "prompt": "Read the story and write a page about it.", "uses": ["story.txt"], "makes": ["about.md"], ` + ok), func(p *orchPlan) bool {
			return p.Pieces[0].By == byJob
		}},
		"a new file with no ending": {piece(`"by": "tool", "tool": "chimeradaw", "args": {"action": "make", "style": "roll", "save_as": "night"}, "makes": ["night.wav"]`), func(p *orchPlan) bool {
			return p.Pieces[0].Args["save_as"] == "night.wav" && p.Pieces[0].Checks[0].Kind == "sound"
		}},
		"all that the pieces made, checked at the end": {`{"pieces": [{"id": "a", "by": "job", "prompt": "Write.", "makes": ["one.py"], ` + ok + `}, {"id": "b", "by": "job", "prompt": "Write.", "makes": ["two.py"], ` + ok + `}],
			"build": {"makes": ["which.md"], "checks": [{"kind": "runs", "words": ["level"]}, {"kind": "length", "min": 20}]}}`, func(p *orchPlan) bool {
			k := p.Build.Checks
			return len(k) == 3 && k[0].File == "one.py" && k[1].File == "two.py" && k[1].Words[0] == "level" && k[2].File == "which.md"
		}},
		"what a piece made, checked at the end": {`{"pieces": [{"id": "lamp", "by": "job", "prompt": "Write.", "makes": ["lamp.py"], ` + ok + `}], "build": {"checks": [{"kind": "runs", "file": "lamp.py"}]}}`, func(p *orchPlan) bool {
			return p.Build.Checks[0].File == "lamp.py"
		}},
		"a file there's no check for": {piece(`"by": "tool", "tool": "chimeramx", "args": {"action": "make", "song": "pier.wav", "look": "tide"}, "uses": ["pier.wav"], "makes": ["pier-visualizer.blend"], "checks": [{"kind": "picture"}]`), func(p *orchPlan) bool {
			return len(p.Pieces[0].Checks) == 0
		}},
		"an app's action beside its args": {piece(`"by": "tool", "tool": "chimerafx", "action": "apply", "args": {"look": "warm", "picture": "pier.png", "save_as": "pier-warm.png"}, "uses": ["pier.png", "looks/warm.json"], "makes": ["pier-warm.png"]`), func(p *orchPlan) bool {
			a := p.Pieces[0]
			return a.Action == "" && a.Args["action"] == "apply" && slices.Equal(a.Uses, []string{"pier.png"}) && a.Checks[0].Kind == "picture"
		}},
		"an answer kept in a file": {`{"pieces": [{"id": "facts", "by": "tool", "tool": "look_up", "args": {"names": ["Tetris"]}, "makes": ["facts.md"], "checks": [{"kind": "has", "file": "facts.md", "words": ["Tetris"]}]},
			{"id": "line", "by": "job", "uses": ["facts.md"], "prompt": "Say it in a line."}]}`, func(p *orchPlan) bool {
			a, b := p.Pieces[0], p.Pieces[1]
			return len(a.Makes) == 0 && a.Checks[0].File == "" && len(b.Uses) == 0 && slices.Equal(b.DependsOn, []string{"facts"})
		}},
		"an answer that's to be a file": {piece(`"by": "tool", "tool": "look_up", "args": {"names": ["Tetris"]}, "makes": ["facts.md"]`), func(p *orchPlan) bool {
			return len(p.Pieces[0].Makes) == 0 && p.Build != nil && slices.Equal(p.Build.Makes, []string{"facts.md"})
		}},
		"a picture that's only waited for": {`{"pieces": [{"id": "photo", "by": "head", "head": "zimage-mac", "prompt": "a fox", "makes": ["fox.png"]}, {"id": "line", "by": "job", "computer": "Attic", "depends_on": "photo", "prompt": "Write a line about a fox."},
			{"id": "eyes", "by": "job", "depends_on": "photo", "tools": ["look_at"], "prompt": "Say what it shows."}]}`, func(p *orchPlan) bool {
			return len(p.Pieces[1].Uses) == 0 && slices.Equal(p.Pieces[2].Show, []string{"fox.png"})
		}},
		"the files of the one before": {`{"pieces": [{"id": "draft", "by": "job", "prompt": "Write.", "makes": ["b.md"], "checks": [{"kind": "length", "min": 9}]}, {"id": "eyes", "by": "job", "depends_on": "draft", "tools": ["read_file"], "prompt": "Judge it."}]}`, func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[1].Uses, []string{"b.md"}) && len(p.Pieces[1].Tools) == 0
		}},
		"the person's file, put right": {`{"pieces": [{"id": "why", "by": "job", "uses": ["old.html"], "prompt": "Find what's wrong."}], "build": {"makes": ["old.html"], "checks": [{"kind": "page"}]}}`, func(p *orchPlan) bool {
			return len(p.Pieces[0].DependsOn) == 0 && slices.Equal(p.Build.Makes, []string{"old.html"})
		}},
		"a draft the build goes on from": {`{"pieces": [{"id": "draft", "by": "job", "prompt": "Write the page.", "makes": ["new.html"]}, {"id": "eyes", "by": "job", "uses": ["new.html"], "prompt": "Judge it."}], "build": {"makes": ["new.html"]}}`, func(p *orchPlan) bool {
			return slices.Equal(p.Pieces[1].DependsOn, []string{"draft"})
		}},
	} {
		p, wrong := readOrchTry(x.plan, false, c, []string{"old.html", "pier.png", "story.txt", "pier.wav"}, nil)
		if p == nil || len(wrong) > 0 || !x.is(p) {
			t.Errorf("%s: %q\n%s", name, wrong, p.text())
			continue
		}
		// It's told to the model as it is now, and stays like that when it's read again.
		again, wrong := readOrchTry(p.shown(x.plan), false, c, []string{"old.html", "pier.png", "story.txt", "pier.wav"}, nil)
		if again == nil || len(wrong) > 0 || again.settled || again.text() != p.text() {
			t.Errorf("%s, once more: %q\n%s\n%s", name, wrong, p.text(), again.text())
		}
	}

	// A build that's checked makes the file the request names.
	for asked, want := range map[string]string{"Write a to-do list, todo.html, that looks like notes.txt.": "todo.html", "Make old.html darker.": "old.html", "Make a to-do list.": ""} {
		c.asked = asked
		p, wrong := readOrchTry(`{"alone": true, "build": {"checks": [{"kind": "page"}]}}`, false, c, []string{"old.html"}, nil)
		if want == "" && !strings.Contains(wrong.words(), "the check page is for .html") || want != "" && (len(wrong) > 0 || !slices.Equal(p.Build.Makes, []string{want}) || p.Build.Checks[0].File != want) {
			t.Errorf("%s: %q %+v", asked, wrong, p.Build)
		}
	}

	// What the person asked for by its name isn't called something else.
	fox := piece(`"by": "head", "head": "zimage-mac", "prompt": "a fox", "makes": ["fox.jpg"]`)
	c.asked = "Paint me a fox, as Fox.jpg."
	if _, wrong := readOrchTry(fox, false, c, nil, nil); !strings.Contains(wrong.words(), "doesn't make `fox.jpg`: it gives image/png") {
		t.Errorf("a name the person gave: %q", wrong)
	}
	c.asked = ""

	// What takes a thought goes back to the model.
	for plan, want := range map[string]string{
		piece(`"by": "tool", "tool": "make_assets", "args": {"assets": [{"name": "knight", "kind": "character", "look": "a knight"}]}, "makes": ["knight.png"]`): "won't make `knight.png`: it saves these as characters/knight.glb",
		piece(`"by": "job", "prompt": "Write.", "makes": ["b.md"]`):                                                                                                                                                  "it has no checks",
		piece(`"by": "job", "prompt": "Judge the page.", "tools": ["check_page"]`):                                                                                                                                   "check_page is only for a job that has a page in uses",
		piece(`"by": "job", "prompt": "Read it.", "tools": ["read_file"]`):                                                                                                                                           "read_file is only for a job",
		piece(`"by": "job", "prompt": "Write.", "computer": "Desk", "model": "tiny:1b"`):                                                                                                                             "Desk doesn't have tiny:1b",
		`{"pieces": [{"id": "p", "by": "head", "head": "zimage-mac", "prompt": "a barrel", "makes": ["barrel.png"]}], "build": {"makes": ["barrel.glb"]}}`:                                                           "a build only writes words, pages and scripts: have a piece make it, by dust-3d",
		piece(`"by": "tool", "tool": "make_assets", "args": {"assets": [{"name": "oar", "kind": "object", "look": "an oar"}, {"name": "net", "kind": "object", "look": "a net"}]}, "makes": ["one.glb", "two.glb"]`): "saves these as assets/oar.glb and assets/net.glb",
	} {
		if _, wrong := readOrchTry(plan, false, c, []string{"old.html"}, nil); !strings.Contains(wrong.words(), want) {
			t.Errorf("%s\n%q, want %q", plan, wrong, want)
		}
	}
}

// The brackets of a long plan, and what's said around it, are no reason to ask for it again.
func TestAPlanIsReadInSpiteOfItsBrackets(t *testing.T) {
	const a, b = `{"id": "a", "by": "job", "prompt": "Write."}`, `"build": {"makes": ["b.md"]}`
	for name, x := range map[string]struct {
		said   string
		pieces int
		build  bool
	}{
		"one too many before the rest":    {`{"pieces": [` + a + `]}, ` + b + `, "note": "All in one."}`, 1, true},
		"one too many at the end":         {`{"pieces": [` + a + `], ` + b + `}}}`, 1, true},
		"one too many in a piece":         {`{"pieces": [{"id": "a", "by": "job"}, "prompt": "Write.", "makes": ["a.md"]}, ` + a + `], ` + b + `}`, 2, true},
		"one too few":                     {`{"pieces": [` + a + `, {"id": "b", "by": "job", "prompt": "Write.", "checks": [{"kind": "length", "min": 3}, ` + a[:0] + `], ` + b + `}`, 2, false},
		"the end forgotten":               {`{"pieces": [` + a + `], "build": {"makes": ["b.md"]`, 1, true},
		"a comma too many":                {`{"pieces": [` + a + `,], ` + b + `,}`, 1, true},
		"line breaks in what's quoted":    {"{\"pieces\": [{\"id\": \"a\", \"by\": \"job\", \"prompt\": \"Write\n\tit isn\\'t long.\"}]}", 1, false},
		"a remark before it":              {`Let me see {the file} first. ` + `{"pieces": [` + a + `], ` + b + `}`, 1, true},
		"the second one after a doubt":    {`{"alone": true, "why": "It's small."}` + "\n\nWait — it needs a piece.\n\n" + `{"pieces": [` + a + `], ` + b + `}` + "\n\nThat's better.", 1, true},
		"an example after it":             {`{"pieces": [` + a + `], ` + b + `}` + "\n\nA check looks like this: " + `{"kind": "page"}`, 1, true},
		"in a fence, with a thought":      {"<think>{\"pieces\": 1}</think>```json\n{\"pieces\": [" + a + "]}\n```", 1, false},
		"quoted brackets are no brackets": {`{"pieces": [{"id": "a", "by": "job", "prompt": "Write }]} and \"{[\"."}]}`, 1, false},
	} {
		p, err := readOrchPlan(x.said)
		if err != nil || len(p.Pieces) != x.pieces || (p.Build != nil) != x.build || p.Pieces[0].Prompt == "" && name != "one too many in a piece" {
			t.Errorf("%s: %v %+v", name, err, p)
		}
		if !json.Valid([]byte(p.as)) {
			t.Errorf("%s: it's reminded of what isn't JSON: %s", name, p.as)
		}
	}
	// One without a slip is its own words, to the letter.
	whole := "{\n  \"pieces\": [ " + a + " ],\n  " + b + "\n}"
	if p, err := readOrchPlan("Here:\n" + whole + "\nGood luck!"); err != nil || p.as != whole || p.shown("") != whole {
		t.Errorf("%v %q", err, p.as)
	}
	// Of one that was cut off nothing is guessed.
	for _, cut := range []string{`{"pieces": [` + a + `, {"id": "b"`, `{"pieces": [` + a + `]`} {
		if _, wrong := readOrchTry(cut, true, orchBench(t), nil, nil); len(wrong) != 1 || !strings.Contains(wrong[0], "cut off") {
			t.Errorf("%s: %q", cut, wrong)
		}
	}
}

// A build may leave a piece's file as it is, for it was made just now; and it changes the person's own when they asked for
// that. One it never touched is no result.
func TestABuildGoesOnFromWhatIsThere(t *testing.T) {
	_, o, send := orchChatBench(t, func(submitReq, int) genEvent {
		return genEvent{Type: "done", Content: "```markdown\nA lighthouse in amber light.\n```", Tokens: 8}
	})
	folder := chatFolderWith(t, map[string]string{"mine.md": "Lamps I liek."})
	draft := `{"title": "Lamps", "pieces": [{"id": "draft", "by": "job", "prompt": "Write a line about lamps, as Markdown.", "makes": "lamps.md", "checks": [{"kind": "has", "words": ["amber"]}]}],
	 "build": {"makes": "lamps.md", "checks": [{"kind": "has", "words": ["amber"]}]}}`
	o.next(toolsSay(draft), toolsSay("It's good as it is: say so."), toolsSay("It's in lamps.md."))
	s, m := send(chatReq{Message: "Write about lamps.", Model: "tiny:4b", Here: true, ToolsOn: true, Folder: folder, Orchestra: true})
	if _, _, left := o.got(); m.Status != "" || m.Content != "It's in lamps.md." || left != 0 {
		t.Errorf("a draft left as it is: %q %q (%s), left %d", m.Status, m.Content, m.Error, left)
	}

	right := `{"title": "Put right", "pieces": [{"id": "read", "by": "tool", "tool": "read_file", "args": {"path": "mine.md"}}], "build": {"makes": "mine.md", "checks": [{"kind": "lacks", "words": ["liek"]}, {"kind": "has", "words": ["Lamps"]}]}}`
	o.next(toolsSay(right), toolsSay("Put the slip in mine.md right."), toolsSay("Done."), callsTool("read_file", `{"path": "mine.md"}`),
		callsTool("edit_file", `{"path": "mine.md", "old_string": "liek", "new_string": "like"}`), toolsSay("Now it's right."))
	_, m = send(chatReq{SessionID: s.ID, Message: "There's a slip in mine.md: put it right.", Model: "tiny:4b", Here: true, ToolsOn: true, Orchestra: true})
	asked, _, left := o.got()
	if b, _ := os.ReadFile(filepath.Join(folder, "mine.md")); m.Status != "" || m.Content != "Now it's right." || left != 0 || string(b) != "Lamps I like." {
		t.Errorf("the person's own: %q %q (%s), left %d: %q", m.Status, m.Content, m.Error, left, b)
	}
	if !slices.ContainsFunc(asked, func(q map[string]any) bool { return strings.Contains(lastOf(q), "it's as it was before you began") }) {
		t.Error("nothing was done to it at first, and nobody said so")
	}
}
