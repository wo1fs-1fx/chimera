package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// articlesIn stands in for Wikipedia: articles by their titles. What was read of them, and which titles were asked for,
// comes with it.
func articlesIn(t *testing.T, arts map[string]string) (read, asked *[]string) {
	was, wasWords := articlesNamed, articleWords
	t.Cleanup(func() { articlesNamed, articleWords = was, wasWords })
	read, asked = &[]string{}, &[]string{}
	articlesNamed = func(ctx context.Context, names []string) (map[string]*wikiArticle, error) {
		*asked = append(*asked, names...)
		out := map[string]*wikiArticle{}
		for _, n := range names {
			if text, ok := arts[n]; ok {
				a := &wikiArticle{Title: n}
				if text == "" { // a list of things of one name
					a.Props.Disambiguation = &text
				}
				out[n] = a
			}
		}
		return out, nil
	}
	var slot = make(chan struct{}, 1)
	articleWords = func(ctx context.Context, a *App, title string) (string, error) {
		slot <- struct{}{}
		defer func() { <-slot }()
		*read = append(*read, title)
		if arts[title] == "gone" {
			return "", errors.New("it can't be read")
		}
		return arts[title], nil
	}
	return read, asked
}

// harbourBook is a text on five games, and what Wikipedia has on them.
func harbourBook() (text string, arts map[string]string) {
	entry := func(name string, year int, says string) string {
		return fmt.Sprintf("## %s\n- released: June 3, %d\n- studio: Example Works\n- about: Captain Rosa Alves guards the harbor of Port Meridian, and the whole of its people help her in it. %s\n\n", name, year, says)
	}
	article := func(year int, more string) string {
		return fmt.Sprintf("It's a video game by Example Works, released on June 3, %d. Captain Rosa Alves guards Port Meridian. %s", year, more)
	}
	text = "# The Harbor Games\nA history of five video games.\n\n" +
		entry("Harbor Patrol", 2004, "Its best mission is Night of the Lanterns.") +
		entry("2. Harbor Patrol 2 (2006)", 2006, "Its last mission is Dust no Rain, and it goes on from Harbor Patrol.") +
		entry("Harbor Patrol: Low Tide", 2009, "Erik Kravchenko joins her.") +
		entry("Night Ferry", 2011, "It sold 4,300,000 copies.") +
		entry("The Pier", 2013, "It was the last one.")
	return text, map[string]string{
		"Harbor Patrol":                   "", // several things of that name
		"Harbor Patrol (2004 video game)": article(2004, "In Night of the Lanterns she's alone."),
		"Harbor Patrol 2":                 article(2006, "The last mission is Dust to Dust."),
		"Harbor Patrol: Low Tide":         article(2009, "Nobody joins her."),
		"Night Ferry (video game)":        article(2011, "It sold 4,100,000 copies."),
		"Night Ferry":                     "A ferry in the north that crosses at night, built by hand in 1911 for a lord and his guests.",
		"The Pier":                        article(2013, ""),
	}
}

func TestPartsWithAnArticleOfTheirOwn(t *testing.T) {
	text, _ := harbourBook()
	var got []string
	for _, p := range heldParts(text + "## Notes\nShort.\n") {
		got = append(got, p.name+": "+strings.Join(p.titles, " | "))
	}
	want := []string{
		"Harbor Patrol: Harbor Patrol (2004 video game) | Harbor Patrol (video game) | Harbor Patrol",
		"Harbor Patrol 2: Harbor Patrol 2 (2006 video game) | Harbor Patrol 2 (video game) | Harbor Patrol 2",
		"Harbor Patrol: Low Tide: Harbor Patrol: Low Tide (2009 video game) | Harbor Patrol: Low Tide (video game) | Harbor Patrol: Low Tide",
		"Night Ferry: Night Ferry (2011 video game) | Night Ferry (video game) | Night Ferry",
		"The Pier: The Pier (2013 video game) | The Pier (video game) | The Pier",
	}
	if !slices.Equal(got, want) {
		t.Errorf("its parts:\n%s", strings.Join(got, "\n"))
	}
	long := strings.Repeat("Words on it that go on and on. ", 8)
	for head, want := range map[string]string{"**Lisbon**": "Lisbon", "3) Lisbon": "Lisbon", "Lisbon (city)": "Lisbon (city)", "1984": "1984", "A": ""} {
		name := ""
		if p := heldParts("## " + head + "\n" + long + "\n## Porto\n" + long); len(p) == 2 {
			name = p[0].name
			if len(p[0].titles) != 1 || p[0].titles[0] != name {
				t.Errorf("%s: looked for as %q, though nothing says what kind of thing it is", head, p[0].titles)
			}
		}
		if name != want {
			t.Errorf("%q names %q, want %q", head, name, want)
		}
	}
}

// Each part is held to its own article: what isn't there is named, but not what another part of the text is about, and
// not where the article is about something else.
func TestATextIsHeldToItsArticles(t *testing.T) {
	text, arts := harbourBook()
	read, asked := articlesIn(t, arts)
	ts, _ := handsBench(t, nil)
	hold := func() string {
		found, held, of := ts.holdToArticles(context.Background(), text, false)
		return fmt.Sprintf("%d of %d: %s", held, of, listMissing(found, 40))
	}
	const all = "5 of 5: - under `## 2. Harbor Patrol 2 (2006)`: “Rain”\n- under `## Harbor Patrol: Low Tide`: “Erik Kravchenko”\n- under `## Night Ferry`: 4,300,000"
	if got := hold(); got != all {
		t.Errorf("held:\n%s", got)
	}
	slices.Sort(*read)
	if want := []string{"Harbor Patrol (2004 video game)", "Harbor Patrol 2", "Harbor Patrol: Low Tide", "Night Ferry (video game)", "The Pier"}; !slices.Equal(*read, want) {
		t.Errorf("read %q", *read)
	}
	if len(ts.heard) != 5 || !strings.Contains(strings.Join(ts.heard, " "), "Dust to Dust") {
		t.Errorf("what it read counts as read: %q", ts.heard)
	}
	arts["The Pier"] = strings.Repeat("A pier in the south of the country. ", 9) // its article is about something else
	if got := hold(); got != strings.Replace(all, "5 of 5", "4 of 5", 1) {
		t.Errorf("with one about something else:\n%s", got)
	}
	arts["Harbor Patrol: Low Tide"] = "gone"
	if got := hold(); !strings.HasPrefix(got, "0 of 5: ") || strings.Contains(got, "Kravchenko") {
		t.Errorf("with too few:\n%s", got)
	}
	_, arts2 := harbourBook()
	delete(arts2, "The Pier")
	delete(arts2, "Harbor Patrol 2")
	read, _ = articlesIn(t, arts2)
	if got := hold(); !strings.HasPrefix(got, "0 of 5: ") || len(*read) != 0 {
		t.Errorf("too few have one: %s, read %q", got, *read)
	}
	_, arts3 := harbourBook()
	read, asked = articlesIn(t, arts3)
	delete(arts3, "Harbor Patrol (2004 video game)") // what's left under its name is a list of things that share it
	if got := hold(); !strings.HasPrefix(got, "4 of 5: ") || slices.Contains(*read, "Harbor Patrol") {
		t.Errorf("several things of that name: %s, read %q", got, *read)
	}
	*asked = nil
	if _, held, of := ts.holdToArticles(context.Background(), text[:strings.Index(text, "## Night Ferry")], false); held != 0 || of != 3 || len(*asked) != 0 {
		t.Errorf("a text of three parts: %d of %d, asked for %q", held, of, *asked)
	}
	for what, off := range map[string]func(bool){"offline": func(on bool) { ts.offline = on }, "kept off the web": func(on bool) { ts.noWeb = on }} {
		off(true)
		if got := hold(); !strings.HasPrefix(got, "0 of 5") || len(*asked) != 0 {
			t.Errorf("%s: %s, asked for %q", what, got, *asked)
		}
		off(false)
	}
	articlesNamed = func(context.Context, []string) (map[string]*wikiArticle, error) { return nil, errors.New("not now") }
	if got := hold(); !strings.HasPrefix(got, "0 of 5") {
		t.Errorf("Wikipedia away: %s", got)
	}
}

// A model that makes a document of its own hears what isn't in the articles, and later only what's new in it.
func TestADocumentIsHeldToTheArticles(t *testing.T) {
	text, arts := harbourBook()
	articlesIn(t, arts)
	ts, _ := handsBench(t, nil)
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(ts.folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "- about: ", ""), "help her in it. ", "help her in it.\n\nIn what came of it all in the end ")
	write("book.md", text)
	write("theirs.md", text)
	ts.wrote = map[string]string{"book.md": "x"}
	say := func(from, to string) string {
		return ts.apartFromArticles(context.Background(), "convert_file", toolArgs{Path: from, SaveAs: to})
	}
	if got := say("book.md", "book.pdf"); got != "" {
		t.Errorf("a chat that never looked at the web: %q", got)
	}
	ts.webBefore = true
	for what, got := range map[string]string{"the person's own": say("theirs.md", "theirs.pdf"), "no document": say("book.md", "book.html")} {
		if got != "" {
			t.Errorf("%s: %q", what, got)
		}
	}
	first := say("book.md", "book.pdf")
	if !strings.HasPrefix(first, "\n[Chimera: held each part of it that has an article of its own on Wikipedia to that article (5 of 5 parts). These names and figures aren't in it:\n- under `## 2. Harbor Patrol 2 (2006)`: “Rain”\n") ||
		!strings.Contains(first, "“Erik Kravchenko”") || !strings.HasSuffix(first, "a wrong sentence.]") {
		t.Errorf("it hears %q", first)
	}
	if got := say("book.md", "book.pdf"); got != "" {
		t.Errorf("the same again: %q", got)
	}
	write("book.md", strings.Replace(text, "Erik Kravchenko", "Ivan Petrenko", 1))
	if got := say("book.md", "book.pdf"); !strings.Contains(got, "aren't in it:\n- under `## Harbor Patrol: Low Tide`: “Ivan Petrenko”\n") || !strings.HasSuffix(got, " 2 that you were told of before are still in it.]") {
		t.Errorf("with a new one: %q", got)
	}
	if got := ts.apartFromArticles(context.Background(), "write_file", toolArgs{Path: "again.docx", Content: strings.Replace(text, "Erik Kravchenko", "Olga Sorokina", 1)}); !strings.Contains(got, "“Olga Sorokina”") {
		t.Errorf("one it writes as Markdown: %q", got)
	}
}

func TestWhichTasksCheckFacts(t *testing.T) {
	for task, want := range map[string]bool{
		"Fact-check these entries.": true,
		"Check each entry of the file against its Wikipedia article and say what's wrong.": true,
		"Verify the dates and studios in this list.":                                       true,
		"Read this chapter and tell me which facts the sources contradict.":                true,
		"Which of these claims are wrong?":                                                 true,
		"Correct the text where the articles say otherwise.":                               true,
		"Write the history of the harbour from the web.":                                   false,
		"Check that the page works on a phone.":                                            false,
		"Look up who built the pier.":                                                      false,
	} {
		if got := jobChecksRe.MatchString(task); got != want {
			t.Errorf("%q: %v", task, got)
		}
	}
	files := "\n\nThe file `a.md`:\n````\n# A\n```\ncode\n```\nend of a\n````\n\nThe file `b.txt`:\n```\nall of b\n```"
	if got := unfenced(files); got != "# A\n```\ncode\n```\nend of a\nall of b" {
		t.Errorf("the words of the files: %q", got)
	}
	j := &remoteJob{Task: "Check these facts.", Files: files}
	if got := j.textToCheck(); !strings.HasPrefix(got, "# A") {
		t.Errorf("its files: %q", got)
	}
	if j.Files = ""; j.textToCheck() != j.Task {
		t.Errorf("in its task: %q", j.textToCheck())
	}
	if j.sees = true; j.textToCheck() != "" {
		t.Error("one that's shown pages looks at them")
	}
	if j = (&remoteJob{Task: "Shorten this.", Files: files}); j.textToCheck() != "" {
		t.Error("a job of another kind")
	}
}

// A job that checks a text begins with what isn't in the articles, and its lead hears what it says nothing of.
func TestAJobThatChecksFactsKnowsWhereToLook(t *testing.T) {
	text, arts := harbourBook()
	articlesIn(t, arts)
	ts, b := handsBench(t, func(int, submitReq) string {
		return "## Harbor Patrol 2\nThere is no mission Dust no Rain: the last one is Dust to Dust.\n\nAll the others are right."
	}, pc("a", "FX1", j27))
	if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"facts","task":"Fact-check every entry against the web.","files":["games.md"],"web":true},{"name":"short","task":"Shorten this text.","files":["games.md"],"web":false}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answers", func() bool { return ts.jobs.going() == 0 })
	for _, r := range b.reqs() {
		words := r.Messages[1].Content
		if checks := strings.HasPrefix(words, "Fact-check"); checks != strings.Contains(words, "\n\nChimera held each part of the text that has an article of its own on Wikipedia to that article (5 of 5 parts). These names and figures aren't in it:\n- under `## 2. Harbor Patrol 2 (2006)`: “Rain”\n") {
			t.Errorf("a job that checks facts: %v, and it's told\n%s", checks, words)
		}
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
	if want := "Not in Wikipedia's articles on what the text is about, and it says nothing of them: “Erik Kravchenko” (Harbor Patrol: Low Tide), 4,300,000 (Night Ferry). Look them up"; strings.Count(res, want) != 1 {
		t.Errorf("the lead hears\n%s", res)
	}
	if got := passedOver(nil, "x"); got != "" {
		t.Errorf("nothing to say: %q", got)
	}
	var many []saidClaim
	for i := range 20 {
		many = append(many, saidClaim{what: fmt.Sprint("Name", i)})
	}
	if got := passedOver(many, ""); !strings.Contains(got, "“Name13”, 6 more. Look") {
		t.Errorf("of twenty: %q", got)
	}
}
