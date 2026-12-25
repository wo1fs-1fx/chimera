package main

import (
	"encoding/json"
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
	// It gets the parts that are left, and neither the others nor what came of them, which it would write out again.
	told := talk[0].Messages[1].Content
	for want, in := range map[string]bool{"Fact-check every entry against the web.\n\nChimera has had you hold 4 parts of the text to their own articles on Wikipedia already": true,
		"What's left for you: Lighthouse Keeper; The Pier. Look up on the web what the text claims there.": true, "That's all that's left of the text:\n```\n": true, "\n## The Pier\n": true, "\n## Lighthouse Keeper\n": true,
		"\n## Night Ferry\n": false, "\n## Harbor Patrol": false, "Dust no Rain": false, "WRONG": false} {
		if strings.Contains(told, want) != in {
			t.Errorf("%q in it is %v:\n%s", want, !in, told)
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

// With nothing left of the text, the job's model does what else it was asked for, and says nothing when that's nothing. A
// text that stands in the task itself stays there.
func TestWhenEachPartHadAnArticle(t *testing.T) {
	text, arts := harbourBook()
	articlesIn(t, arts)
	for name, c := range map[string]struct {
		pier, says, ends string
		inTask           bool
		told             []string
	}{
		"nothing more":  {"ALL RIGHT", "**Nothing to add.**", "Nothing found in: Harbor Patrol; The Pier.", false, []string{"The file `games.md`:", "\n## Night Ferry\n", "5 parts of the text", "answer only: NOTHING TO ADD"}},
		"its spelling":  {"ALL RIGHT", "“Lisbon” is spelled right.", "The Pier.\n\n“Lisbon” is spelled right.", false, []string{"answer only: NOTHING TO ADD"}},
		"in its task":   {"Hm.", "The pier is real.", "couldn't be read: The Pier.\n\nThe pier is real.", true, []string{"\n## Night Ferry\n", "What's left for you: The Pier. Look up on the web"}},
		"not a word":    {"ALL RIGHT", " ", "Nothing found in: Harbor Patrol; The Pier.", false, nil},
		"in some words": {"ALL RIGHT", "I have nothing to add to the list, but the title is wrong.", "I have nothing to add to the list, but the title is wrong.", false, nil},
	} {
		ts, b := handsBench(t, func(turn int, r submitReq) string {
			ask := r.Messages[1].Content
			if strings.HasPrefix(ask, "ARTICLE (Wikipedia, \"The Pier") {
				return c.pier
			} else if strings.HasPrefix(ask, "ARTICLE") {
				return factsReader(ask)
			}
			return c.says
		}, pc("a", "FX1", j27))
		onlineHolds(t)
		ts.asked = "Have the entries in games.md fact-checked."
		if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		job := map[string]any{"name": "facts", "task": "Fact-check every entry against the web, and look at the spelling.", "web": true}
		if c.inTask {
			job["task"] = "Fact-check every entry against the web:\n\n" + text
		} else {
			job["files"] = []string{"games.md"}
		}
		args, _ := json.Marshal(map[string]any{"jobs": []any{job}})
		if res, _, bad := toolCall(t, ts, "start_jobs", string(args)); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		_, talk := factsAsked(b.reqs())
		if len(talk) == 0 {
			t.Fatalf("%s: it wasn't asked for the rest", name)
		}
		for _, want := range c.told {
			if told := talk[0].Messages[1].Content; !strings.Contains(told, want) || strings.Contains(told, "That's all that's left") {
				t.Errorf("%s: without %q it's told\n%s", name, want, told)
			}
		}
		res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
		if at := strings.Index(res, c.ends); at < 0 || strings.Contains(strings.ToLower(res), "nothing to add") != (name == "in some words") {
			t.Errorf("%s: the lead hears\n%s", name, res)
		}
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
	if len(parts) != 2 || len(talk) == 0 || !strings.Contains(talk[0].Messages[1].Content, "What's left for you: Harbor Patrol: Low Tide; Night Ferry; The Pier. Look up") {
		t.Fatalf("%d parts, %d turns", len(parts), len(talk))
	}
	res, _, _ := toolCall(t, ts, "job_results", `{"wait_for":"all"}`)
	if !strings.Contains(res, "2 of the text's 5 parts.") || !strings.Contains(res, "Not checked, since the job's time was up: Harbor Patrol: Low Tide; Night Ferry; The Pier.\n\nThe rest is right, by the pages I read.") {
		t.Errorf("the lead hears\n%s", res)
	}
}

// A model that can thinks a little about each part, or as its lead says, and with none for the last ones when there's no
// time for more. The rest of the job goes on as it was asked for.
func TestPartsAreThoughtAbout(t *testing.T) {
	if again := (&remoteJob{Think: "high", noThink: true, thought: "off"}); again.partsThink(ModelInfo{ThinkLevels: []string{"off", "low", "high"}, Engine: true}) != "off" {
		t.Error("a job that came back with nothing thinks about its parts all the same")
	}
	was := jobTime
	defer func() { jobTime = was }()
	text, arts := harbourBook()
	articlesIn(t, arts)
	windows := map[string]int{}
	thinks := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 262144, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high", Engine: true}
	for name, c := range map[string]struct {
		model   ModelInfo
		think   string
		time    time.Duration
		levels  string // of its parts
		most    int    // tokens for the first one
		talking string
	}{
		"by itself":              {thinks, "", 45 * time.Minute, "low low low low low", factsAnswer + jobThinkRoomLow, "off"},
		"as its lead says":       {thinks, "high", 45 * time.Minute, "high high high high high", factsAnswer + jobThinkRoom, "high"},
		"not at all":             {thinks, "off", 45 * time.Minute, "off off off off off", factsAnswer, "off"},
		"one that doesn't think": {j27, "", 45 * time.Minute, "    ", factsAnswer, ""},
		"short of time":          {thinks, "", 3 * time.Second, "low low off off off", factsAnswer + jobThinkRoomLow, "off"},
	} {
		jobTime = c.time
		ts, b := handsBench(t, nil, pc("a", "FX1", c.model))
		onlineHolds(t)
		ts.asked = "Fact-check games.md."
		if err := os.WriteFile(filepath.Join(ts.folder, "games.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b.say = func(r submitReq, n int) genEvent {
			ask := r.Messages[1].Content
			if !strings.HasPrefix(ask, "ARTICLE") {
				return genEvent{Type: "done", Content: "The pier is real.", Tokens: 50, TokPerSec: 25}
			}
			if c.time < time.Minute && r.Think == "low" { // 0.75 s, of which it writes for 0.7: two of them go into its two seconds, not three
				time.Sleep(750 * time.Millisecond)
				return genEvent{Type: "done", Content: factsReader(ask), Tokens: 70, TokPerSec: 100}
			}
			return genEvent{Type: "done", Content: factsReader(ask), Tokens: 50, TokPerSec: 25}
		}
		think := ""
		if c.think != "" {
			think = `,"think":"` + c.think + `"`
		}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"facts","task":"Fact-check every entry against the web.","files":["games.md"],"web":true`+think+`}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		parts, talk := factsAsked(b.reqs())
		var levels []string
		for _, r := range parts {
			levels = append(levels, r.Think)
			if most := map[bool]int{true: factsAnswer, false: c.most}[r.Think == "off"]; r.Options["num_predict"] != most || r.NeedCtx != parts[0].NeedCtx || r.NeedCtx < most+factsLeast/3 {
				t.Errorf("%s: a part thought about at %q gets %v tokens in a window of %d", name, r.Think, r.Options["num_predict"], r.NeedCtx)
			}
		}
		if got := strings.Join(levels, " "); got != c.levels || len(talk) == 0 || talk[0].Think != c.talking || talk[0].Options != nil {
			t.Errorf("%s: its parts at %q, then %d turns", name, got, len(talk))
		}
		windows[name] = parts[0].NeedCtx
	}
	// Its thinking about them has its place in the window, too.
	if got := windows["by itself"] - windows["not at all"]; got != jobThinkRoomLow {
		t.Errorf("thinking a little takes %d tokens more of the window: %v", got, windows)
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
	if none.done() != 0 || none.next("a", "b", "c") != "abc" || none.with("x") != "x" {
		t.Error("a job that checks nothing")
	}
}
