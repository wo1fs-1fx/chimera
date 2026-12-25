package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What an answer says that its model never read: names and figures, and nothing that only looks like one.
func TestWhatAnAnswerHoldsFromMemory(t *testing.T) {
	read := `Harbor Patrol is a 2021 game by Example Works, published by Acme on 3 March 2021 for Windows and the Playbox 5.
Its hero, Captain Rosa Alves, guards Port Meridian; the voices are by Lena Orth's troupe. It sold 1,240,000 copies in
its first month, scored 8.5 and won the Golden Anchor. "Night of the Lanterns" is its best-known mission. José Ruiz
wrote the music. The U.S. release came later, and 27 levels were cut.`
	for name, c := range map[string]struct {
		said string
		want []string
	}{
		"all of it was read":          {"## Harbor Patrol\nExample Works made Harbor Patrol in 2021. Rosa Alves guards Port Meridian. It sold 1240000 copies, or 1,240,000, and scored 8.5.", nil},
		"names nobody read":           {"Captain Rosa Alves meets Erik Kravchenko in Port Lisbon, and the mission Down the Rabbit Hole follows.", []string{"Erik Kravchenko", "Port Lisbon", "Down the Rabbit Hole"}},
		"one name, mid-way":           {"The game goes on in Kazakhstan, where Rosa waits.", []string{"Kazakhstan"}},
		"figures":                     {"It sold 6,500,000 copies in 1999, scored 9.1, and 81% liked it; 27 levels were cut, and 14 stayed.", []string{"6,500,000", "1999", "9.1", "81"}},
		"what a sentence begins with": {"Directing Example Works was hard. Yesterday was fine. Players loved it! However, Acme paid. Nobody: Windows won.", nil},
		"days and months":             {"In December, on a Monday, American and European players waited until May.", nil},
		"somebody's":                  {"Then Mexico's Las Almas and Lena Orth's troupe; José Ruiz’s music, by Jose Ruiz.", []string{"Mexico", "Las Almas"}},
		"with small words":            {"The mission Night of the Lanterns, then Night of the Harbor and Return to Meridian.", []string{"Night of the Harbor", "Return to Meridian"}},
		"small words with a capital":  {"It has Night Of The Lanterns, El Meridian and a map, Der Alves; then Der Kowalski and Los Vientos.", []string{"Der Kowalski", "Los Vientos"}},
		"in a row":                    {"It has Alves, Meridian, Kowalski and Playbox 5, and Playbox 7.", []string{"Kowalski", "Playbox 7"}},
		"headings and labels":         {"# The Long Watch\n## Release Dates\n- **Main Developer:** Example Works\n- Second Studio: none\n| Big Title | Other Title |\n|---|---|\n| Rosa Alves | 2021 |", nil},
		"links and code":              {"See https://en.wikipedia.org/wiki/Kravchenko_Unit, [Harbor Patrol](https://example.org/Some_Page), `Grapple Shot 900` and\n```\nBig Name = 4444\n```", nil},
		"short ones":                  {"For PC, the DS, a TV and the PS5, in HD.", nil},
		"shouted":                     {"NATO sent the U.S. ships to help the US.", []string{"NATO"}},
		"German":                      {"Das Spiel ist mit einem Kapitän und einer Mannschaft im Hafen, und die Musik ist nicht von Orth, sondern von 1987.", []string{"1987"}},
		"said twice":                  {"In Kazakhstan, and in Kazakhstan again.", []string{"Kazakhstan"}},
		"a book's own parts":          {"It begins in Part III, goes on in Parts II to IV and Chapters 4 to 7, and ends in Part Ghost and Section Kowalski.", []string{"Part Ghost", "Section Kowalski"}},
		"short ways to write it":      {"It came from Acme 2021, for Meridian U.S. 3, with Alves 27, Golden Meridian and Acme 1984.", []string{"Golden Meridian", "Acme 1984"}},
	} {
		var got []string
		for _, f := range missingIn(read, c.said) {
			got = append(got, f.what)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	found := missingIn(read, "Kravchenko? No, that is Kravchenko.\n## Ghost Harbor\nIt had Kowalski and 4,300 ships.\n### Sales\nIt sold 9,900.")
	if got := listMissing(found, 40); got != "- “Kravchenko”\n- under `## Ghost Harbor`: “Kowalski”, 4,300\n- under `### Sales`: 9,900" {
		t.Errorf("the list for its model:\n%s", got)
	}
	if got := listMissing(found, 2); !strings.HasSuffix(got, "“Kowalski”\n- and 2 more") {
		t.Errorf("a short one:\n%s", got)
	}
}

func missingIn(read, said string) []saidClaim {
	found, _ := newStock(read).lookFor(said, false)
	return found
}

func TestSectionsOfAText(t *testing.T) {
	for text, want := range map[string][]string{
		"one\n\ntwo": {"one\n\ntwo"},
		"# T\nintro\n## A\na\n### A1\nb\n## B\nc\n":                  {"# T\nintro", "## A\na\n### A1\nb", "## B\nc"},
		"## A\n```md\n## not one\n```\n## B\n`code`":                 {"## A\n```md\n## not one\n```", "## B\n`code`"},
		"## Only one\ntext":                                          {"## Only one\ntext"},
		"# A\na\n# B\nb":                                             {"# A\na", "# B\nb"},
		"## G1\nx\n### s\n1\n### t\n2\n## G2\ny\n### s\n3\n### t\n4": {"## G1\nx", "### s\n1", "### t\n2", "## G2\ny", "### s\n3", "### t\n4"},
	} {
		if got := sectionsOf(text); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// pageToRead is a page the jobs of a test can read, without a website.
func pageToRead(ts *toolSet, name, content string) string {
	link := "https://example.org/" + name
	webCachePut("page "+link, webCached{page: webPage{URL: link, Title: name, Content: content}})
	ts.webLinks[webKeyOf(link)] = true
	return link
}

// Before what a job has read makes way for more, its model writes down what it needs of that: the parts of its answer
// that rest on it. Each thing it read is asked about once.
func TestAJobWritesDownWhatMakesWay(t *testing.T) {
	newWebStandIns(t)
	m := j27
	m.CtxMax = 32_768
	var links []string
	asked := 0
	ts, b := handsBench(t, nil, pc("a", "FX1", m))
	for n := 1; n <= 4; n++ {
		links = append(links, pageToRead(ts, fmt.Sprint("game-", n), fmt.Sprintf("Game%d came out in %d.\n", n, 2000+n)+strings.Repeat("Words go on and on. ", 1100)))
	}
	b.say = func(r submitReq, _ int) genEvent {
		last := r.Messages[len(r.Messages)-1].Content
		reads := 0
		for _, m := range r.Messages {
			if m.Role == "assistant" && strings.Contains(m.Content, "read_url") {
				reads++
			}
		}
		switch {
		case strings.HasPrefix(last, "[Chimera: what came of your calls is ready"):
			asked++
			// It has read all games but the newest by now, and writes about those it hasn't yet.
			var s string
			for n := 1; n < reads; n++ {
				if all := fmt.Sprint(r.Messages); strings.Contains(all, fmt.Sprintf("Game%d came out", n)) && !strings.Contains(all, fmt.Sprintf("## Game %d", n)) {
					s += fmt.Sprintf("<part>\n## Game %d\nIt came out in %d.\n</part>\n", n, 2000+n)
				}
			}
			return genEvent{Type: "done", Content: "Here they are.\n" + s + jobCall("read_url", `{"url": "`+links[0]+`"}`), Tokens: 50}
		case reads < len(links):
			return genEvent{Type: "done", Content: jobCall("read_url", `{"url": "`+links[reads]+`"}`), Tokens: 50}
		case strings.HasPrefix(last, "[Chimera: there's no call"):
			return genEvent{Type: "done", Content: "Done.", Tokens: 2}
		}
		return genEvent{Type: "done", Content: "## Game 4\nIt came out in 2004.", Tokens: 50}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"games","task":"Write about four games.","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
	res, _, _ := toolCall(t, ts, "job_results", `{}`)
	for n := 1; n <= 4; n++ {
		if strings.Count(res, fmt.Sprintf("## Game %d\nIt came out in %d.", n, 2000+n)) != 1 {
			t.Errorf("game %d isn't there once:\n%s", n, res)
		}
	}
	if asked == 0 || asked > 2 || !strings.Contains(res, "after 4 pages read") {
		t.Errorf("asked %d times to write down what it had read:\n%.300s", asked, res)
	}
	for i, r := range b.reqs() {
		if took := talkTokens(r.Messages); took > r.NeedCtx-jobRoomLeast+300 {
			t.Errorf("turn %d takes %d tokens of %d", i, took, r.NeedCtx)
		}
		for k := 3; k < len(r.Messages); k++ { // they take turns, as every model expects it
			if r.Messages[k].Role == r.Messages[k-1].Role {
				t.Errorf("turn %d: two messages of %s in a row", i, r.Messages[k].Role)
			}
		}
	}
}

func TestWhatIsWrittenDown(t *testing.T) {
	// What was there when it last wrote something down isn't asked about again, what it has read since is.
	long := handsGave + "read_url {} gave:\n" + strings.Repeat("words ", 2000)
	msgs := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "the job"}, {Role: "assistant", Content: "a"}, {Role: "user", Content: long}, {Role: "assistant", Content: "b"}, {Role: "user", Content: long}}
	got := ChatMessage{Role: "user", Content: long}
	for written, want := range map[int]bool{0: true, 4: true, 6: false} {
		if h := (&jobHands{written: written}); h.makesWay(t.Context(), msgs, got, talkTokens(msgs)+100) != want {
			t.Errorf("written down to %d: %v", written, !want)
		}
	}
	if h := (&jobHands{writes: jobWritesMost}); h.makesWay(t.Context(), msgs, got, talkTokens(msgs)+100) || (&jobHands{}).makesWay(t.Context(), msgs, got, 2*talkTokens(msgs)) {
		t.Error("asked once too often, or for nothing")
	}
	h := &jobHands{names: []string{"web_search", "read_url"}}
	if got := h.wroteDown("Noted.\n<part>\n## A\na\n</part>\n<part>\n## B\nhalf of i", true); got != "Noted.\n<part>\n## A\na\n</part>" || !slices.Equal(h.parts, []string{"## A\na"}) {
		t.Errorf("cut off: %q, kept %q", got, h.parts)
	}
	if got := h.wroteDown("<part>\n## B\nb\n</part>\n"+jobCall("web_search", `{"query": "b"}`), false); strings.Contains(got, "call") || len(h.parts) != 2 {
		t.Errorf("with a call: %q, kept %q", got, h.parts)
	}
	if got := h.wroteDown("  ", false); got == "" || len(h.parts) != 2 {
		t.Errorf("nothing: %q", got)
	}
	if s := h.writeDown(); !strings.Contains(s, "<part>") {
		t.Errorf("told: %s", s)
	}
	h.names = []string{"look_at"}
	if s := h.writeDown(); strings.Contains(s, "<part>") || h.writes != 2 {
		t.Errorf("without the web it's told: %s", s)
	}
}

// Names and figures that a job's model never read go back to it, once; the parts it changes take their places, and its
// lead hears what's left.
func TestNamesFromMemoryGoBack(t *testing.T) {
	newWebStandIns(t)
	filler := strings.Repeat("The harbor was calm and the crew went on with its work. ", 14)
	first := "# Two games\n\n## Harbor Patrol\nRosa Alves guards Port Meridian. Its map editor is called Tide Forge, and it sold 6,500,000. " + filler +
		"\n\n## Night Ferry\nMade by Example Works, with Erik Kravchenko. " + filler
	for name, c := range map[string]struct {
		then       string // what it answers with then
		file       string
		has, hasnt []string
		left       string
	}{
		"parts, put right":               {"<part>\n## Harbor Patrol\nRosa Alves guards Port Meridian. It sold 1,200.\n</part>\n<part>\n## Night Ferry\nMade by Example Works.\n</part>", "", []string{"# Two games", "It sold 1,200.", "Made by Example Works."}, []string{"Tide Forge", "Kravchenko", "calm"}, ""},
		"without their marks, in a file": {"I've put these right:\n\n## Harbor Patrol\nRosa Alves guards Port Meridian.", "games.md", []string{"# Two games", "Rosa Alves guards Port Meridian.", "Night Ferry"}, []string{"Tide Forge"}, "“Erik Kravchenko” (Night Ferry)"},
		"nothing changes":                {"Nothing has to change.", "", []string{"Tide Forge", "Kravchenko"}, nil, "“Tide Forge” (Harbor Patrol), 6,500,000 (Harbor Patrol), “Erik Kravchenko” (Night Ferry)"},
		"one goes altogether":            {"<part>\n## Harbor Patrol\n</part>\n<part>\n## Night Ferry\nMade by Example Works.\n</part>", "", []string{"# Two games", "Made by Example Works."}, []string{"Harbor Patrol", "Tide Forge"}, ""},
		"and without its marks":          {"## Harbor Patrol\n\n## Night Ferry\nMade by Example Works.", "", []string{"# Two games", "Made by Example Works."}, []string{"Harbor Patrol", "Tide Forge"}, ""},
		"all of it again, in a block":    {"Here it is:\n```markdown\n# Two games\n\n## Harbor Patrol\nRosa Alves.\n\n## Night Ferry\nExample Works.\n```", "games.md", []string{"# Two games", "Rosa Alves.", "Example Works."}, []string{"Tide Forge", "calm", "`"}, ""},
		"all of it again":                {"# Two games\n\n## Harbor Patrol\nRosa Alves.\n\n## Night Ferry\nExample Works.", "", []string{"Rosa Alves."}, []string{"Tide Forge", "calm"}, ""},
	} {
		ts, b := handsBench(t, nil, pc("a", "FX1", j27))
		page := pageToRead(ts, "both", "Harbor Patrol has Rosa Alves in Port Meridian and sold 1,200. Night Ferry is by Example Works.")
		b.say = func(r submitReq, n int) genEvent {
			switch last := r.Messages[len(r.Messages)-1].Content; {
			case len(r.Messages) == 2:
				return genEvent{Type: "done", Content: jobCall("read_url", `{"url": "`+page+`"}`), Tokens: 9}
			case strings.HasPrefix(last, "[Chimera: your answer isn't sent yet."):
				return genEvent{Type: "done", Content: c.then, Tokens: 9}
			case strings.HasPrefix(last, handsGave):
				return genEvent{Type: "done", Content: first, Tokens: 9}
			}
			t.Errorf("%s: told %.200s", name, r.Messages[len(r.Messages)-1].Content)
			return genEvent{Type: "done", Content: "?", Tokens: 1}
		}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"games","task":"Write about two games.","web":true,"save_as":"`+c.file+`"}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		reqs := b.reqs()
		if len(reqs) != 3 {
			t.Fatalf("%s: %d turns", name, len(reqs))
		}
		if told := reqs[2].Messages[len(reqs[2].Messages)-1].Content; !strings.Contains(told, "- under `## Harbor Patrol`: “Tide Forge”, 6,500,000\n- under `## Night Ferry`: “Erik Kravchenko”\n") || !strings.Contains(told, "(29 calls left)") {
			t.Errorf("%s: told\n%s", name, told)
		}
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		answer := res
		if c.file != "" {
			answer = readBack(t, ts, c.file)
		}
		answer, _, _ = strings.Cut(answer, "It read:")
		if i := strings.Index(answer, "  From memory, in nothing it read"); i >= 0 {
			answer = answer[strings.Index(answer, "```"):]
		}
		for _, w := range c.has {
			if strings.Count(answer, w) != 1 || strings.Count(answer, "## Harbor Patrol") > 1 {
				t.Errorf("%s: %q isn't there, or a part twice:\n%s", name, w, answer)
			}
		}
		for _, w := range c.hasnt {
			if strings.Contains(answer, w) {
				t.Errorf("%s: still has %q:\n%s", name, w, answer)
			}
		}
		_, left, _ := strings.Cut(res, "\n  From memory, in nothing it read: ")
		if left, _, _ = strings.Cut(left, ". Check these"); left != c.left {
			t.Errorf("%s: its lead hears %q, want %q", name, left, c.left)
		}
	}
}

// Nobody is asked about a short answer, one with next to nothing from memory, one about what it was shown, or a story.
func TestWhenNothingGoesBack(t *testing.T) {
	long := strings.Repeat("The crew went on with its work, and nobody said a word about it. ", 25)
	names := "It has Tide Forge, Erik Kravchenko, Port Lisbon and Las Almas. "
	task := &remoteJob{Task: "Write about it."}
	for name, c := range map[string]struct {
		h    jobHands
		j    *remoteJob
		said string
		asks bool
	}{
		"a long one from memory": {jobHands{searches: 1}, task, names + long, true},
		"a short one":            {jobHands{searches: 1}, task, names, false},
		"two names":              {jobHands{searches: 1}, task, "It has Tide Forge and Erik Kravchenko. " + long, false},
		"what it was shown":      {jobHands{searches: 1}, &remoteJob{Task: "Check it.", sees: true}, names + long, false},
		"a program":              {jobHands{searches: 1}, &remoteJob{Task: "Write it.", SaveAs: "game.js"}, names + long, false},
		"it looked nothing up":   {jobHands{}, task, names + long, false},
		"and should have":        {jobHands{}, &remoteJob{Task: "Look up what's known about it."}, names + long, true},
		"no calls left":          {jobHands{searches: 1, calls: jobCallsMost}, task, names + long, false},
		"asked before":           {jobHands{searches: 1, minded: true}, task, names + long, false},
	} {
		c.h.names = []string{"web_search", "look_up", "read_url"}
		say, rest := c.h.fromMemory(t.Context(), c.j, c.said, "Write about it.")
		if (say != "") != c.asks {
			t.Errorf("%s: asked %q", name, say)
		}
		if whole, _ := c.h.putTogether(rest, ""); !c.asks && strings.TrimSpace(whole) != strings.TrimSpace(c.said) {
			t.Errorf("%s: its answer is %.200q now", name, whole)
		}
	}
}

// An answer in parts is over once its model says it's all there, not with the first message that has no call.
func TestAnAnswerInPartsIsAllThere(t *testing.T) {
	newWebStandIns(t)
	for name, c := range map[string]struct {
		file  string
		turns []string
		want  string
		asked int
		words string
	}{
		"it had only begun": {"games.md", []string{"I'll write the first entries now.\n<part>\n## One\nis one\n</part>", "<part>\n## Two\nis two\n</part>\n<part>\n## Three\nis three\n</part>", "Done."},
			"## One\nis one\n\n## Two\nis two\n\n## Three\nis three", 2, ""},
		"saved again and again": {"games.md", []string{jobCall("write_file", `{"path": "games.md", "content": "## One\nis one"}`), jobCall("write_file", `{"path": "games.md", "content": "## One\nis one\n\n## Two\nis two"}`), "It's all there."},
			"## One\nis one\n\n## Two\nis two", 2, ""},
		"its last part without marks": {"", []string{"<part>\n## One\nis one\n</part>\nNobody knows who made it.", "## Two\nis two"},
			"## One\nis one\n\n## Two\nis two", 1, "Nobody knows who made it."},
		"in one go": {"", []string{"## One\nis one\n\n## Two\nis two"}, "## One\nis one\n\n## Two\nis two", 0, ""},
		"a program": {"game.js", []string{jobCall("write_file", `{"path": "game.js", "content": "let a = 1;"}`)}, "let a = 1;", 0, ""},
	} {
		ts, b := handsBench(t, func(turn int, r submitReq) string { return c.turns[min(turn, len(c.turns)-1)] }, pc("a", "FX1", j27))
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"games","task":"Write about them.","web":true,"save_as":"`+c.file+`"}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		reqs, asked := b.reqs(), 0
		for _, m := range reqs[len(reqs)-1].Messages {
			if strings.HasPrefix(m.Content, "[Chimera: there's no call in that message, so your job would end here") {
				asked++
			}
		}
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		got := res
		if c.file != "" {
			got = readBack(t, ts, c.file)
		}
		if asked != c.asked || len(reqs) != len(c.turns) || !strings.Contains(got, c.want) || strings.Count(got, "is one") != strings.Count(c.want, "is one") || !strings.Contains(res, c.words) || strings.Contains(res, "ll there") || strings.Contains(res, "I'll write") {
			t.Errorf("%s: asked %d times in %d turns, and it's\n%s\n%s", name, asked, len(reqs), got, res)
		}
		if c.asked == 2 {
			if told := reqs[2].Messages[len(reqs[2].Messages)-1].Content; !strings.Contains(told, "\n- ## One\n- ## Two\n") {
				t.Errorf("%s: told %s", name, told)
			}
		}
	}
}

// readBack is a file of the lead's folder.
func readBack(t *testing.T, ts *toolSet, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ts.folder, rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// What a search repeats of its question is no source: a made-up game's name stands in it too.
func TestAQuestionIsNoSource(t *testing.T) {
	newWebStandIns(t)
	ts, _ := handsBench(t, nil)
	for _, c := range [][2]string{{"web_search", `{"query": "Harbor Raiders 2 \"Rosa Alves\" moons of Mars"}`}, {"look_up", `{"names": ["Harbor Raiders 2"]}`}} {
		if res, _, bad := toolCall(t, ts, c[0], c[1]); !strings.Contains(res, "Harbor Raiders 2") {
			t.Fatalf("%s: %v %s", c[0], bad, res)
		}
	}
	if len(ts.heard) == 0 || !strings.Contains(ts.heard[0], "Web results for it (") { // what the stand-in finds repeats the question itself
		t.Fatalf("kept: %.400q", ts.heard)
	}
	for _, s := range ts.heard[1:] {
		if strings.Contains(s, "Raiders") {
			t.Errorf("taken for read: %.400s", s)
		}
	}
	const found = "How Wikipedia's articles on them begin.\n\n## Harbor Patrol\nhttps://w.example/Harbor_Patrol\nA game.\n\n## Patrol 2 (its article: Harbor Patrol II)\nhttps://w.example/II\nIts sequel.\n\n" +
		"## The Second One\nThe same article as Patrol 2.\n\n## Harbor Raiders\nNot found: Wikipedia has no article under that name."
	if got, want := withoutItsQuestion(found), "How Wikipedia's articles on them begin.\n\n## Harbor Patrol\nhttps://w.example/Harbor_Patrol\nA game.\n\n## Harbor Patrol II\nhttps://w.example/II\nIts sequel.\n\n\n\n"; got != want {
		t.Errorf("what was found:\n%q\nwant\n%q", got, want)
	}
}

// A document made after the web was read is looked over too: what neither its model nor its helpers have read is named, once.
func TestADocumentIsLookedOver(t *testing.T) {
	newWebStandIns(t)
	ts, b := handsBench(t, nil, pc("a", "FX1", j27))
	page := pageToRead(ts, "harbor", "Harbor Patrol is by Example Works and sold 1,200. Rosa Alves guards Port Meridian.")
	ferry := pageToRead(ts, "ferry", "Night Ferry came out in 2019. Its hero is Otto Lind.")
	b.say = func(r submitReq, _ int) genEvent {
		if len(r.Messages) == 2 {
			return genEvent{Type: "done", Content: jobCall("read_url", `{"url": "`+ferry+`"}`), Tokens: 9}
		}
		return genEvent{Type: "done", Content: "Night Ferry came out in 2019, with Otto Lind and Greta Holm.", Tokens: 9}
	}
	body := strings.Repeat("<p>Rosa Alves of Harbor Patrol keeps watch while Example Works goes on with it.</p>", 3) +
		"<p>Then Otto Lind came with Night Ferry in 2019, and it sold 1,200 on its first day.</p>"
	put := func(rel, text string) {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(ts.folder, rel)), 0o755)
		if err := os.WriteFile(filepath.Join(ts.folder, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("book.html", "<h1>The Big Book</h1><h2>Early Days</h2><div>Menu Of Things</div><p>In the early days Erik Kravchenko built all of it at Port Lisbon with Greta Holm.</p><p>9,900</p>"+body)
	over := func() string {
		return ts.madeFromMemory("convert_file", toolArgs{Path: "book.html", SaveAs: "book.pdf"})
	}
	if got := over(); got != "" {
		t.Errorf("nothing was read, and it says %s", got)
	}
	if res, _, bad := toolCall(t, ts, "read_url", `{"url": "`+page+`"}`); bad {
		t.Fatal(res)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"ferry","task":"Write about Night Ferry.","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
	want := "\n[Chimera: 4 names and figures in it are in nothing that you or your helpers have read, nor in this chat before, so they come from memory, and such details are often wrong:\n- under `## Early Days`: “Erik Kravchenko”, “Port Lisbon”, “Greta Holm”, 9,900\nLook them up or take them out before you hand it over.]"
	if got := over(); got != want {
		t.Errorf("it says %s", got)
	}
	if got := over(); got != "\n[Chimera: 4 names and figures from memory that you were told of are still in it: “Erik Kravchenko” (Early Days), “Port Lisbon” (Early Days), “Greta Holm” (Early Days) and 9,900 (Early Days). Remembering that you read them is no proof: open a page that has them and find them there, or take them out. The person is told of those that stay.]" {
		t.Errorf("the second time: %s", got)
	}
	// The person hears of what's still in it when the reply is over.
	if got := ts.unreadNote(); got != "These names and figures in book.pdf stand in nothing that was read for it, so they come from the model's memory: “Erik Kravchenko” (Early Days), “Port Lisbon” (Early Days), “Greta Holm” (Early Days) and 9,900 (Early Days). Check them before you rely on them." {
		t.Errorf("for the person: %s", got)
	}
	ts.madeFromMemory("write_file", toolArgs{Path: "book.pdf", Content: "# Book\n" + strings.Repeat("Rosa Alves of Harbor Patrol keeps watch. ", 5)})
	if got := ts.unreadNote(); got != "" || (*toolSet)(nil).unreadNote() != "" {
		t.Errorf("once they're out of it: %s", got)
	}
	put("book.html", "<h2>Early Days</h2><p>In the early days Erik Kravchenko built all of it at Port Lisbon with Igor Petrenko.</p>"+body)
	if got := over(); !strings.Contains(got, "1 name or figure in it is in nothing") || !strings.Contains(got, "it comes from memory") || !strings.Contains(got, "“Igor Petrenko”\nLook them up or take them out before you hand it over. 2 that you were told of before are still in it too.]") {
		t.Errorf("with a new one: %s", got)
	}
	// Its own files are no source, the person's are.
	ts.wrote = map[string]string{"notes.md": "x"}
	put("notes.md", "Igor Petrenko")
	put("theirs.md", "Port Lisbon, Erik Kravchenko")
	for _, f := range []string{"notes.md", "theirs.md"} {
		if res, _, bad := toolCall(t, ts, "read_file", `{"path": "`+f+`"}`); bad {
			t.Fatal(res)
		}
	}
	put("book.html", "<p>In the early days Erik Kravchenko built all of it at Port Lisbon with Igor Petrenko, Ada Brandt and Karl Voss.</p>"+body)
	if got := over(); strings.Contains(got, "Lisbon") || !strings.Contains(got, "“Ada Brandt”, “Karl Voss”") || !strings.Contains(got, "1 that you were told of before is still in it too.") {
		t.Errorf("after two files: %s", got)
	}
	// What it hands its helpers is its own words. A file of the person's among it is a source, one of its own is none.
	put("mine.md", "Ada Brandt and Karl Voss")
	ts.wrote["mine.md"] = "x"
	put("runs/2/out.md", "Karl Voss")
	put("theirs2.md", "Ada Brandt")
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"check","task":"Check this about Ada Brandt and Karl Voss in Night Ferry.","web":true,"files":["mine.md","runs/2/out.md"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end of the check", func() bool { return ts.jobs.going() == 0 })
	ts.toldMemory = nil
	if got := over(); !strings.Contains(got, "“Ada Brandt”, “Karl Voss”") {
		t.Errorf("after a job was given its own words: %s", got)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"more","task":"Say what this is.","files":["theirs2.md"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end of that", func() bool { return ts.jobs.going() == 0 })
	ts.toldMemory = nil
	put("book.html", "<p>In the early days Erik Kravchenko built all of it at Port Lisbon with Igor Petrenko, Ada Brandt, Karl Voss and Lena Frost.</p>"+body)
	if got := over(); strings.Contains(got, "Ada Brandt") || !strings.Contains(got, "“Karl Voss”, “Lena Frost”") {
		t.Errorf("after one was given the person's: %s", got)
	}
	// Mostly from elsewhere, or no document: nothing is said.
	put("other.html", strings.Repeat("<p>Then Mira Kaplan, Joss Whitlock, Petra Novak and Ivan Drago went to Port Royal in 1876 for it.</p>", 2))
	for _, a := range []toolArgs{{Path: "other.html", SaveAs: "other.pdf"}, {Path: "book.html", SaveAs: "book.png"}, {Path: "gone.html", SaveAs: "gone.pdf"}} {
		if got := ts.madeFromMemory("convert_file", a); got != "" {
			t.Errorf("%s: %s", a.SaveAs, got)
		}
	}
	// What the chat held before this reply is no news: its messages, what their tools gave, and the files they left, as they stood.
	put("notes/Old.md", "Karl Voss built it.")
	put("changed.md", "Lena Frost built it.")
	put("theirs3.md", "Mira Kaplan built it.") // not one of the chat's
	ts.before = map[string]string{"notes/old.md": bytesSum([]byte("Karl Voss built it.")), "changed.md": bytesSum([]byte("Lena Frost built it.")), "gone.md": "x", "theirs3.md": "x"}
	ts.wrote["changed.md"] = ts.before["changed.md"]
	if res, _, bad := toolCall(t, ts, "edit_file", `{"path": "changed.md", "old_string": "Lena Frost", "new_string": "Petra Novak"}`); bad {
		t.Fatal(res)
	}
	ts.talk = []ChatMessage{{Role: "user", Content: "Who is Joss Whitlock?"}, {Role: "assistant", Content: "Ivan Drago is.", extra: &engineExtra{rounds: []ToolRound{{Calls: []ToolCall{{Name: "read_url", Args: []byte(`{"url":"https://example.org"}`), Result: "Otto Falk and more"},
		{Name: "write_file", Args: []byte(`{"path":"a.docx","content":"First.\nHugo Stein ran it."}`), Result: "Wrote it."}}}}}}}
	put("book.html", "<p>Karl Voss, Lena Frost, Joss Whitlock, Ivan Drago, Otto Falk and Hugo Stein met Petra Novak, Mira Kaplan and Igor Petrenko.</p>"+body)
	ts.toldMemory = nil
	if got := over(); !strings.Contains(got, "3 names and figures in it are") || !strings.Contains(got, "“Petra Novak”, “Mira Kaplan”, “Igor Petrenko”") {
		t.Errorf("after an earlier reply: %s", got)
	}
	ts.talk, ts.before, ts.earlier = nil, nil, nil
	res, _, bad := toolCall(t, ts, "write_file", `{"path": "ferry.docx", "content": "# Night Ferry\n\nThen Otto Lind came with Night Ferry in 2019, and it sold 1,200 on its first day. Rosa Alves of Harbor Patrol, by Example Works, met Hilda Stern, Bruno Falk and Nils Aker there in Port Meridian."}`)
	if bad || !strings.Contains(res, "- under `# Night Ferry`: “Hilda Stern”, “Bruno Falk”, “Nils Aker”") {
		t.Errorf("a document written at once: %v %s", bad, res)
	}
	ts.set = toolSetPart
	if res, _, _ := toolCall(t, ts, "write_file", `{"path": "again.docx", "content": "Then Otto Lind came with Night Ferry in 2019 with Theo Marsh, Lars Bergman and Uma Reyes, and it sold 1,200."}`); strings.Contains(res, "from memory") {
		t.Errorf("a chat from before: %s", res)
	}
}

// All that the chat held before a reply counts as read, also what its model doesn't get any more, but nothing of the
// reply itself, which is saved as it goes.
func TestAllOfAChatCountsAsRead(t *testing.T) {
	ts, _ := handsBench(t, nil)
	chat := ts.jobs.chat
	ts.pictures = &pictureStore{chat: chat}
	call := func(result string) []ToolRound {
		return []ToolRound{{Calls: []ToolCall{{Name: "read_url", Args: []byte(`{"url":"https://example.org/karl-voss"}`), Result: result}}}}
	}
	save := func(ms ...SessionMessage) {
		if _, err := ts.app.sessions.Update(chat, func(s *Session) { s.Messages = ms }); err != nil {
			t.Fatal(err)
		}
	}
	save(SessionMessage{Role: "user", Content: "Read about the pier."}, SessionMessage{Role: "assistant", Content: "I did.", Rounds: call("Ada Brandt built the pier.")},
		SessionMessage{Role: "user", Content: "Now write it."}, SessionMessage{Role: "assistant", Status: "pending", Rounds: call("Lena Frost built the ferry.")})
	ts.talk = []ChatMessage{{Role: "user", Content: "Read about the pier."}, {Role: "assistant", Content: "I did."}}
	held := func() string { ts.wholeTalk = nil; return strings.Join(ts.fromBefore(), "\n") }
	if got := held(); !strings.Contains(got, "Ada Brandt") || strings.Contains(got, "Lena Frost") || strings.Contains(got, "Now write it.") {
		t.Errorf("it held:\n%s", got)
	}
	onlineHolds(t)
	if met := ts.metOnline([]heldPart{{name: "Ada Brandt"}, {name: "Lena Frost"}, {name: "Karl Voss"}}); len(met) != 2 || met[1].name != "Karl Voss" {
		t.Errorf("met online: %v", met)
	}
	save(SessionMessage{Role: "user", Content: "Now write it."})
	if got := held(); got != "Read about the pier.\nI did." {
		t.Errorf("a chat that was cut back meanwhile:\n%s", got)
	}
	ts.pictures.chat = "gone"
	if got := held(); got != "Read about the pier.\nI did." {
		t.Errorf("a chat that's gone:\n%s", got)
	}
}
