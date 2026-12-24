package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What an old call gave is cut to how it begins, each call's by itself, with its fence closed: a page's title, link and
// first facts stay.
func TestOldResultsKeepHowTheyBegin(t *testing.T) {
	page := "Harbor Patrol - Example\nhttps://en.example.org/wiki/Harbor_Patrol\nIts text, from the page itself:\n````\n# Harbor Patrol\n\nReleased November 5, 2021\n" + strings.Repeat("A line about how it's played.\n", 200) + "````\n\nLinks on it:\n- https://en.example.org/a"
	got := handsGave + "read_url {\"url\":\"https://en.example.org/wiki/Harbor_Patrol\"} gave:\n" + page + "\n\nlook_up {\"names\":[\"a\"]} gave:\nA is a letter." +
		"\n\nweb_search {\"query\":\"b\"} gave:\n" + strings.Repeat("A result with some words. ", 200) + "\n\n[Chimera: go on: make more calls (3 left), or give your answer, with no call in it.]"
	short := shortResults(got, 400)
	for _, want := range []string{"read_url {\"url\":\"https://en.example.org/wiki/Harbor_Patrol\"} gave:\nHarbor Patrol - Example\n", "Released November 5, 2021\n", "\n````\n" + jobTakenOut + "\n\nlook_up", "gave:\nA is a letter.\n\nweb_search {\"query\":\"b\"} gave:\nA result"} {
		if !strings.Contains(short, want) {
			t.Errorf("%q isn't in it:\n%s", want, short)
		}
	}
	if !strings.HasPrefix(short, handsGave) || strings.Count(short, jobTakenOut) != 2 || len(short) > 1400 || strings.Contains(short, "Links on it") {
		t.Errorf("%d characters:\n%s", len(short), short)
	}
	if again := shortResults(short, 400); again != short {
		t.Errorf("cut once more it's another:\n%s", again)
	}
	if got := cutLines("é"+strings.Repeat("é", 400), 101); !strings.HasPrefix(got, "éé") || strings.ContainsRune(got, '\uFFFD') || !strings.HasSuffix(got, jobTakenOut) {
		t.Errorf("one long line: %q", got)
	}

	msgs := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "job"}, {Role: "assistant", Content: "c"}, {Role: "user", Content: got}, {Role: "assistant", Content: "c"}, {Role: "user", Content: got}}
	if s := takenOut(msgs); s != "" {
		t.Errorf("nothing was taken out: %q", s)
	}
	fits := talkFits(msgs, talkTokens(msgs)-10)
	if s := takenOut(fits); !strings.Contains(s, "2 older results show") || !strings.Contains(s, "Don't fill it in from memory") {
		t.Errorf("%q", s)
	}
	if !strings.Contains(fits[3].Content, "Released November 5, 2021") || fits[5].Content != got || msgs[3].Content != got {
		t.Error("cut too much, or the wrong one")
	}
	// Once there's hardly any room, even the beginnings give way.
	var many []ChatMessage
	for range 12 {
		many = append(many, ChatMessage{Role: "assistant", Content: "c"}, ChatMessage{Role: "user", Content: got})
	}
	many = append(msgs[:2:2], many...)
	if n := talkTokens(talkFits(many, 10_000)); n > 10_000 {
		t.Errorf("%d tokens of 10,000", n)
	}
}

// A long answer's parts are kept as they come, one that's written better takes its place, and the last message may be
// the last part, all of it once more, or only a word.
func TestAnAnswerInParts(t *testing.T) {
	parts, rest := partsIn("I have it.\n<part>\n## One\nText.\n</part>\nNow the next.\n<PART n=2>\n```markdown\n## Two\n\nMore.\n```\n</part>\nGoing on.")
	if !slices.Equal(parts, []string{"## One\nText.", "## Two\n\nMore."}) || rest != "I have it.\n\nNow the next.\n\nGoing on." {
		t.Errorf("%q, and %q", parts, rest)
	}
	if parts, rest = partsIn("<part>## One\n<part>\n## Two\nIt never ends"); !slices.Equal(parts, []string{"## One", "## Two\nIt never ends"}) || rest != "" {
		t.Errorf("without their ends: %q, and %q", parts, rest)
	}
	if parts, rest = partsIn("A `partial` answer, <particle> and all"); parts != nil || rest != "A `partial` answer, <particle> and all" {
		t.Errorf("none: %q, and %q", parts, rest)
	}
	long := "## Two\n" + strings.Repeat("It goes on. ", 30)
	for name, c := range map[string]struct {
		before       []string
		last, rel    string
		want, beside string
	}{
		"no parts":              {nil, "The answer.", "a.md", "The answer.", ""},
		"a word that it's done": {[]string{"<part>## One\nA</part> next", "<part>" + long + "</part>"}, "Both chapters are written. I couldn't find the sales.", "a.md", "## One\nA\n\n" + strings.TrimSpace(long), "Both chapters are written. I couldn't find the sales."},
		"the last part, marked": {[]string{"<part>## One\nA</part>"}, "Here's the last.\n<part>" + long + "</part>", "a.md", "## One\nA\n\n" + strings.TrimSpace(long), "Here's the last."},
		"and unmarked":          {[]string{"<part>## One\nA</part>"}, long, "a.md", "## One\nA\n\n" + strings.TrimSpace(long), ""},
		"all of it once more":   {[]string{"<part>## One\nA</part>", "<part>## Two\nB</part>"}, "```markdown\n## One\nA, better\n\n## Two\nB, better\n```", "a.md", "## One\nA, better\n\n## Two\nB, better", ""},
		"one written better":    {[]string{"<part>## One\nA</part>", "<part>## Two\nB</part>", "<part>## One\nA, better</part>"}, "Done.", "", "## One\nA, better\n\n## Two\nB", "Done."},
		"nothing more to say":   {[]string{"<part>## One\nA</part>"}, "", "a.md", "## One\nA", ""},
		"a page":                {[]string{"<part><section>One</section></part>"}, "<section>Two</section>", "a.html", "```\n<section>One</section>\n\n<section>Two</section>\n```", ""},
	} {
		h := &jobHands{}
		for _, b := range c.before {
			h.keepParts(b)
		}
		if got, beside := h.putTogether(c.last, c.rel); got != c.want || beside != c.beside {
			t.Errorf("%s: %q, beside %q", name, got, beside)
		}
	}
	// A list begun again: what was there gets its newer words where it stood, and the rest follows. Things that only have a
	// heading in common stay apart, and one that's only mentioned stays as it was.
	const first = "# Verdicts\n\n## Harbor Patrol\nIt's by Example Works, from March 2004, for Windows and phones, with sources.\n\n## Night Ferry\nMade in 2019 by Otto Lind's studio, which never made another one after that, so the date stands.\n\n## Sources\nThe article about Harbor Patrol."
	for name, c := range map[string]struct {
		before []string
		last   string
		want   string
	}{
		"begun again": {[]string{"<part>" + first + "</part>"}, "<part>## Harbor Patrol\nExample Works, March 2004, Windows and phones.\n\n## Night Ferry\n(as before)\n\n## Coin Run\nIt never came out.</part>",
			"# Verdicts\n\n## Harbor Patrol\nExample Works, March 2004, Windows and phones.\n\n## Night Ferry\nMade in 2019 by Otto Lind's studio, which never made another one after that, so the date stands.\n\n## Sources\nThe article about Harbor Patrol.\n\n## Coin Run\nIt never came out."},
		"in the last message, without marks": {[]string{"<part>" + first + "</part>"}, "# Verdicts\n\n## Harbor Patrol\nExample Works, March 2004, Windows and phones.\n\n## Coin Run\n" + strings.TrimSpace(strings.Repeat("It goes on. ", 110)),
			"# Verdicts\n\n## Harbor Patrol\nExample Works, March 2004, Windows and phones.\n\n## Night Ferry\nMade in 2019 by Otto Lind's studio, which never made another one after that, so the date stands.\n\n## Sources\nThe article about Harbor Patrol.\n\n## Coin Run\n" + strings.TrimSpace(strings.Repeat("It goes on. ", 110))},
		"each with a story": {[]string{"<part>## Harbor Patrol\n### Story\nA guard watches the harbor.\n### Legacy\nIt sold well.</part>"}, "<part>## Night Ferry\n### Story\nA guard watches the harbor.\n### Legacy\nIt sold well.</part>",
			"## Harbor Patrol\n### Story\nA guard watches the harbor.\n### Legacy\nIt sold well.\n\n## Night Ferry\n### Story\nA guard watches the harbor.\n### Legacy\nIt sold well."},
		"another's story, its name left out": {[]string{"<part>## Harbor Patrol\n### Story\nA guard watches the harbor all night long.\n### Legacy\nIt sold well.</part>"}, "<part>### Story\nThree children cross the river without paying.</part>",
			"## Harbor Patrol\n### Story\nA guard watches the harbor all night long.\n### Legacy\nIt sold well.\n\n### Story\nThree children cross the river without paying."},
		"only its first, in other words": {[]string{"<part>## Harbor Patrol\nIt never came out anywhere.\n\n## Night Ferry\nMade in 2019.</part>"}, "<part>## Harbor Patrol\nExample Works made this one.</part>",
			"## Harbor Patrol\nExample Works made this one.\n\n## Night Ferry\nMade in 2019."},
	} {
		h := &jobHands{}
		for _, b := range c.before {
			h.keepParts(b)
		}
		if got, _ := h.putTogether(c.last, "a.md"); got != c.want {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, c.want)
		}
	}
	h := &jobHands{code: true} // in a program nothing is a heading
	h.keepParts("<part># Helpers\nimport math\nimport random\n\n# Main\nprint(1)</part>")
	h.keepParts("<part># More\nx = 2\n\n# Helpers\nimport math\nimport random</part>")
	if len(h.parts) != 2 || h.parts[1] != "# More\nx = 2\n\n# Helpers\nimport math\nimport random" {
		t.Errorf("a program: %q", h.parts)
	}
	if got, beside := (*jobHands)(nil).putTogether("As it is.", ""); got != "As it is." || beside != "" {
		t.Errorf("a job without tools: %q %q", got, beside)
	}
}

// A job that reads for each part of its file writes it as it goes, and the file is its parts.
func TestAJobWritesItsFileInParts(t *testing.T) {
	newWebStandIns(t)
	search := func(q string) string { return jobCall("web_search", fmt.Sprintf(`{"query": %q}`, q)) }
	for name, c := range map[string]struct {
		says         []string
		file, beside string
	}{
		"to its end": {[]string{search("one"), "<part>\n## One\nFrom what it found.\n</part>\n" + search("two"), "<part>\n## Two\nMore of it.\n</part>\nI couldn't find the sales of the second."},
			"## One\nFrom what it found.\n\n## Two\nMore of it.\n", "I couldn't find the sales of the second."},
		"with words after its call": {[]string{search("one"), "<part>\n## One\nFrom what it found.\n</part>\n" + search("two") + "\n<part>\n## Two\nThat it made up before it had looked.\n</part>", "## Two\nWhat it then read."},
			"## One\nFrom what it found.\n\n## Two\nWhat it then read.\n", ""},
	} {
		dir := t.TempDir()
		ts, b := handsBench(t, func(turn int, r submitReq) string { return c.says[min(turn, len(c.says)-1)] }, pc("a", "FX1", j27))
		ts.folder = dir
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"book","task":"Write a chapter on the two of them.","web":true,"save_as":"book.md"}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		got, _ := os.ReadFile(filepath.Join(dir, "book.md"))
		if string(got) != c.file {
			t.Errorf("%s: %q", name, got)
		}
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		if strings.Contains(res, "<part>") || c.beside != "" && !strings.Contains(res, c.beside) || c.beside == "" && strings.Contains(res, "It said beside") {
			t.Errorf("%s:\n%s", name, res)
		}
		if sys := b.reqs()[0].Messages[0].Content; !strings.Contains(sys, "\n</part>\n<call>") || strings.Contains(sys, jobOneAnswer) {
			t.Errorf("it isn't told that it can:\n%s", sys)
		}
	}
}

// An article is read as its text alone: no menus, languages, footnote marks, sources or boxes of links, nor the data its
// editor keeps in it.
func TestAWikisPageIsItsArticle(t *testing.T) {
	w := newWebStandIns(t)
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	p, err := a.webFetch(context.Background(), w.site.URL+"/wiki/Harbor_Patrol")
	if err != nil {
		t.Fatal(err)
	}
	want := `# Harbor Patrol

2021 video game

Developer Example Works
Release November 5, 2021

Harbor Patrol is a 2021 game. It sold well.

## Reception

Critics liked it.

### Sales

Two million.

## See also

Night Patrol`
	if got := strings.Join(strings.Fields(p.Content), " "); got != strings.Join(strings.Fields(want), " ") || !strings.Contains(p.Content, "\n## Reception\n") {
		t.Errorf("it reads:\n%s", p.Content)
	}
	if p.Title != "Harbor Patrol - Example" || !slices.ContainsFunc(p.Links, func(l string) bool { return strings.HasSuffix(l, "/wiki/Source") }) {
		t.Errorf("%q, links %q", p.Title, p.Links)
	}
}
