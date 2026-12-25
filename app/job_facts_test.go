package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// factsReader answers as a model that's asked about the parts of harbourBook, each beside its article.
func factsReader(ask string) string {
	switch title, _, _ := strings.Cut(strings.TrimPrefix(ask, "ARTICLE (Wikipedia, \""), "\")"); title {
	case "Harbor Patrol (2004 video game)":
		return "I went through it.\n\nALL RIGHT"
	case "Harbor Patrol 2":
		return "WRONG | Its last mission is Dust no Rain | The last mission is Dust to Dust.\nNOT THERE | the whole of its people help her in it\nNOT THERE | it won three prizes in Lisbon"
	case "Harbor Patrol: Low Tide":
		return "- **WRONG** | “Erik Kravchenko joins her” | \"Nobody joins her\"\n- **WRONG** | “Erik Kravchenko joins her.” | \"Nobody joins her\""
	case "Night Ferry (video game)":
		return "1. WRONG | It sold … copies. | it sold fewer than that"
	}
	return "The pier entry looks fine to me."
}

func factsAsked(rs []submitReq) (parts, talk []submitReq) {
	for _, r := range rs {
		if r.Messages[0].Content == factsSystem {
			parts = append(parts, r)
		} else {
			talk = append(talk, r)
		}
	}
	return parts, talk
}

// A job that checks a text's facts holds each part of it to that part's own article first, a question each, and only then
// looks up what's left. What came of the parts goes to its lead as it stands.
func TestAJobHoldsEachPartToItsOwnArticle(t *testing.T) {
	text, arts := harbourBook()
	text += "## Lighthouse Keeper\n- released: 2015\n- studio: Example Works\n- about: Captain Rosa Alves climbs the lighthouse of Port Meridian, and stays there for a winter with a dog and a lamp that never goes out.\n"
	articlesIn(t, arts)
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		if ask := r.Messages[1].Content; strings.HasPrefix(ask, "ARTICLE") {
			return factsReader(ask)
		}
		return "The Lighthouse Keeper never came out: no page has it."
	}, pc("a", "FX1", j27))
	onlineHolds(t)
	ts.asked = "Have the entries in games.md fact-checked."
	if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"facts","task":"Fact-check every entry against the web.","files":["games.md"],"web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	parts, talk := factsAsked(b.reqs())
	if len(parts) != 5 || len(talk) != 1 {
		t.Fatalf("%d parts, %d turns after them", len(parts), len(talk))
	}
	for i, name := range []string{"Harbor Patrol", "Harbor Patrol 2", "Harbor Patrol: Low Tide", "Night Ferry", "The Pier"} {
		ask := parts[i].Messages[1].Content
		if len(parts[i].Messages) != 2 || !strings.Contains(ask, "TEXT (one part of a longer text, about \""+name+"\"):\n## ") || strings.Count(ask, "- studio:") != 1 || strings.Count(ask, "It's a video game by") != 1 || strings.Contains(ask, "Fact-check") {
			t.Errorf("part %d is asked about with\n%s", i+1, ask)
		}
		if parts[i].NeedCtx != talk[0].NeedCtx || parts[i].Options["num_predict"] != factsAnswer || parts[i].Target != "a" || i > 0 && parts[i].Model != "m-a" {
			t.Errorf("part %d is sent with %d tokens of window, to %s on %s, %v", i+1, parts[i].NeedCtx, parts[i].Model, parts[i].Target, parts[i].Options)
		}
	}
	if talk[0].Options != nil || talk[0].Model != "m-a" {
		t.Errorf("its talk goes to %s with %v", talk[0].Model, talk[0].Options)
	}
	told := talk[0].Messages[1].Content
	for _, want := range []string{"Fact-check every entry against the web.", "The file `games.md`:", "Chimera has had you hold 4 parts of the text to their own articles on Wikipedia already",
		"look up what the text claims in the parts that weren't: Lighthouse Keeper; The Pier. Then, as far as your calls go, look up what's marked NOT THERE and matters"} {
		if !strings.Contains(told, want) {
			t.Errorf("without %q it's told\n%s", want, told)
		}
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
	const list = "4 of the text's 6 parts. WRONG: the article says otherwise. NOT THERE: the article says nothing of it, so it's from elsewhere or made up. A reader can be mistaken: look at what the article says before you change something.\n\n" +
		"### Harbor Patrol 2\n- WRONG: “Its last mission is Dust no Rain”. The article: “The last mission is Dust to Dust.”\n- NOT THERE: “the whole of its people help her in it”\n\n" +
		"### Harbor Patrol: Low Tide\n- WRONG: “Erik Kravchenko joins her”. The article: “Nobody joins her”\n\n" +
		"### Night Ferry\n- WRONG: “It sold … copies”. Its reader says of the article: it sold fewer than that\n- Not in the article either: 4,300,000 (Night Ferry)\n\n" +
		"Nothing found in: Harbor Patrol.\n\nWithout an article of their own: Lighthouse Keeper.\n\nNot checked, since the answer couldn't be read: The Pier.\n\n" +
		"The Lighthouse Keeper never came out: no page has it."
	if !strings.Contains(res, list) || strings.Contains(res, "three prizes") {
		t.Errorf("the lead hears\n%s\n--- want\n%s", res, list)
	}
	if !strings.Contains(res, "after 5 parts held to their articles") {
		t.Errorf("its line:\n%s", res)
	}
}

// Only a job that checks a text does so, and one that nobody asked for looks up only what has come from the web.
func TestOnlyFactChecksGoPartByPart(t *testing.T) {
	text, arts := harbourBook()
	articlesIn(t, arts)
	ts, b := handsBench(t, func(int, submitReq) string { return "ALL RIGHT, as far as I can see, and that's all there is to it." }, pc("a", "FX1", j27))
	for name, text := range map[string]string{"games.md": text, "sums.py": "print(1 + 1)\n"} {
		if err := os.WriteFile(filepath.Join(ts.folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := 0
	for _, c := range []struct {
		asked, online, task, files, web string
		want                            int
	}{
		{"Have games.md fact-checked.", "", "Fact-check every entry against the web.", "", "true", 5},
		{"Have games.md fact-checked.", "", "Shorten this text.", "", "true", 0},
		{"Have games.md fact-checked.", "", "Fact-check every entry.", "", "false", 0},
		{"Have games.md fact-checked.", "", "Fact-check every entry, and run the sums.", `,"sums.py"`, "false", 0},
		{"Make me a booklet of my notes.", "", "Fact-check every entry against the web.", "", "true", 0},
		{"Write about them, please.", harbourOnline, "Fact-check every entry against the web.", "", "true", 5},
	} {
		onlineHolds(t, c.online)
		ts.asked = c.asked
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"`+c.task+`","files":["games.md"`+c.files+`],"web":`+c.web+`}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		parts, _ := factsAsked(b.reqs())
		if len(parts)-before != c.want {
			t.Errorf("%q, %q, web %s: %d parts", c.asked, c.task, c.web, len(parts)-before)
		}
		before = len(parts)
	}
}

// A computer that goes away in the middle loses nothing: the next one goes on with the part it was at. When none can go
// on, what came of the parts is handed in.
func TestPartsHeldStayHeld(t *testing.T) {
	text, arts := harbourBook()
	articlesIn(t, arts)
	ts, b := handsBench(t, nil, pc("a", "FX1", j27), pc("b", "FX2", j14))
	onlineHolds(t)
	ts.asked = "Fact-check games.md."
	if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	b.say = func(r submitReq, n int) genEvent {
		ask := r.Messages[1].Content
		if !strings.HasPrefix(ask, "ARTICLE") {
			return genEvent{Type: "error", Error: "the model was unloaded"}
		}
		if r.Target == "a" && strings.Contains(ask, "Low Tide\"):") {
			return genEvent{Type: "error", Error: "FX1 went offline"}
		}
		return genEvent{Type: "done", Content: factsReader(ask), Tokens: 50, TokPerSec: 25}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"facts","task":"Fact-check every entry against the web, and write what you find.","files":["games.md"],"save_as":"found.md","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	parts, talk := factsAsked(b.reqs())
	if slices.ContainsFunc(talk, func(r submitReq) bool { return r.Target == "a" }) {
		t.Error("the computer that went away was asked for more")
	}
	var at []string
	for _, r := range parts {
		title, _, _ := strings.Cut(strings.TrimPrefix(r.Messages[1].Content, "ARTICLE (Wikipedia, \""), "\")")
		at = append(at, r.Target+" "+title)
	}
	if want := []string{"a Harbor Patrol (2004 video game)", "a Harbor Patrol 2", "a Harbor Patrol: Low Tide", "b Harbor Patrol: Low Tide", "b Night Ferry (video game)", "b The Pier"}; !slices.Equal(at, want) {
		t.Errorf("asked %q", at)
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
	if !strings.Contains(res, "facts: done by") || !strings.Contains(res, "what was left to look up wasn't: ") || !strings.Contains(res, "saved as `found.md`") {
		t.Errorf("the lead hears\n%s", res)
	}
	got, _ := os.ReadFile(filepath.Join(ts.folder, "found.md"))
	if !strings.HasPrefix(string(got), "Chimera had each of these held to its own article on Wikipedia, one at a time and sentence by sentence: 4 of the text's 5 parts.") || !strings.Contains(string(got), "“Its last mission is Dust no Rain”. The article: “The last mission is Dust to Dust.”") {
		t.Errorf("its file:\n%s", got)
	}
}

// A third of a job's time is kept for what has to be looked up: the parts that there's no time for are named.
func TestPartsThereIsNoTimeFor(t *testing.T) {
	was := jobTime
	jobTime = 1500 * time.Millisecond
	defer func() { jobTime = was }()
	text, arts := harbourBook()
	articlesIn(t, arts)
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		if ask := r.Messages[1].Content; strings.HasPrefix(ask, "ARTICLE") {
			time.Sleep(600 * time.Millisecond)
			return factsReader(ask)
		}
		return "```markdown\nThe rest is right, by the pages I read.\n```"
	}, pc("a", "FX1", j27))
	onlineHolds(t)
	ts.asked = "Fact-check games.md."
	if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"facts","task":"Fact-check every entry against the web.","files":["games.md"],"web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	parts, talk := factsAsked(b.reqs())
	if len(parts) != 2 || len(talk) == 0 || !strings.Contains(talk[0].Messages[1].Content, "in the parts that weren't: Harbor Patrol: Low Tide; Night Ferry; The Pier. Then") {
		t.Fatalf("%d parts, %d turns", len(parts), len(talk))
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
	if !strings.Contains(res, "2 of the text's 5 parts.") || !strings.Contains(res, "Not checked, since the job's time was up: Harbor Patrol: Low Tide; Night Ferry; The Pier.\n\nThe rest is right, by the pages I read.") {
		t.Errorf("the lead hears\n%s", res)
	}
}

func TestWhatAPartsReaderSays(t *testing.T) {
	p := heldPart{name: "Night Ferry", title: "Night Ferry (video game)", text: "## Night Ferry\nIt’s set in the 1960s, and sold 4,300,000 copies in “one” week.", article: "Night Ferry is set in 1911. It sold 4,100,000 copies in its first week."}
	for say, want := range map[string][]factsFind{
		"WRONG | set in the 1960s | is set in 1911":                                    {{"set in the 1960s", "is set in 1911", true, true}},
		"wrong: set in the 1960s":                                                      {{"set in the 1960s", "", true, false}},
		"* NOT THERE | in “one” week | -":                                              {{quote: "in “one” week"}},
		"NOT THERE | It's set in ... one week.\nWRONG | It's set in ... one week. | x": {{quote: "It's set in ... one week"}},
		"WRONG | sold 9 copies | It sold 4,100,000 copies\nWRONG | … | x":              nil,
		"All right.": nil,
	} {
		if got, ok := factsFound(say, p); !ok || !slices.Equal(got, want) {
			t.Errorf("%q: %v %+v", say, ok, got)
		}
	}
	if got, ok := factsFound("It all looks fine, nothing is WRONG with it.", p); ok || got != nil {
		t.Errorf("no answer to be read: %v %v", got, ok)
	}
	if ask := p.ask(1 << 20); !strings.Contains(ask, "in its first week.\n\nTEXT") || strings.Contains(ask, "cut off") {
		t.Errorf("asked with\n%s", ask)
	}
	p.article = strings.Repeat("The ferry crosses the sound at night.\n", 400)
	for room, most := range map[int]int{9000: 9000, 100: factsLeast} {
		ask := p.ask(room)
		if n := strings.Count(ask, "The ferry crosses the sound at night.\n"); n < most/38-2 || n > most/38 || !strings.Contains(ask, "\n[…]\n\nTEXT") || !strings.Contains(ask, "list nothing as NOT THERE.") {
			t.Errorf("room for %d characters: %d lines of it", room, n)
		}
	}
	for s, want := range map[string]string{
		"```markdown\n# A\nb\n```":            "# A\nb",
		"# A\n```\nb\n```":                    "# A\n```\nb\n```",
		"```\nb\n```\nThat's all of it.":      "```\nb\n```\nThat's all of it.",
		"Nothing to add.":                     "Nothing to add.",
		"```md\n# A\n\n- one\n- two\n```\n\n": "# A\n\n- one\n- two",
	} {
		if got := unfencedText(s); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
	var none *factsCheck
	if none.done() != 0 || none.next() != "" || none.with("x") != "x" {
		t.Error("a job that checks nothing")
	}
}
