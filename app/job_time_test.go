package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// What a model writes again takes its old one's place, with all that's under its heading and nothing twice.
func TestSectionsWrittenAgain(t *testing.T) {
	const old = "# Report\nOn two games.\n\n" +
		"## Harbor Patrol\n- studio: Example Works\n\n### Story\nRosa Alves guards the harbor of Port Meridian.\n\n### Sales\nIt sold 1,200 copies.\n\n" +
		"## Night Ferry\n- studio: Other Works\n\n### Story\nA ferry crosses the northern sound each night.\n\n### Sales\nIt sold 900 copies.\n\n" +
		"## The Pier\nIt was the last one."
	put := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(old) }
	for name, c := range map[string]struct{ now, want, beside string }{
		"several in one part": {"<part>\n## Harbor Patrol\n- studio: Example Works, Lisbon\n\n### Story\nRosa Alves guards Port Meridian.\n\n## The Pier\nIt came last.\n</part>",
			put("Example Works", "Example Works, Lisbon", "guards the harbor of Port Meridian", "guards Port Meridian", "It was the last one", "It came last"), ""},
		"without marks": {"## Harbor Patrol\n- studio: Example Works, Lisbon\n\n## The Pier\nIt came last.",
			put("Example Works", "Example Works, Lisbon", "It was the last one", "It came last"), ""},
		"one under the second's heading": {"<part>\n## Night Ferry\n\n### Sales\nIt sold 950 copies.\n</part>", put("900", "950"), ""},
		"one known by what it's about":   {"<part>\n### Story\nA ferry crosses the sound each night, whatever the weather.\n</part>", put("crosses the northern sound each night", "crosses the sound each night, whatever the weather"), ""},
		"one goes, with all under it": {"<part>\n## Night Ferry\n</part>",
			"# Report\nOn two games.\n\n## Harbor Patrol\n- studio: Example Works\n\n### Story\nRosa Alves guards the harbor of Port Meridian.\n\n### Sales\nIt sold 1,200 copies.\n\n## The Pier\nIt was the last one.", ""},
		"a part of one goes": {"<part>\n## Night Ferry\n- studio: Other Works\n\n### Sales\n</part>", put("\n\n### Sales\nIt sold 900 copies.", ""), ""},
		"a new one":          {"<part>\n## The Pier\nIt came last.\n\n## Low Tide\nIt never came out.\n</part>", put("It was the last one.", "It came last.\n\n## Low Tide\nIt never came out."), ""},
		"one more under a heading": {"<part>\n## Harbor Patrol\n- studio: Example Works\n\n### Awards\nNone.\n</part>",
			put("- studio: Example Works", "- studio: Example Works\n\n### Awards\nNone."), ""},
		"all of it, under another title": {"# The report, put right\n\n## Harbor Patrol\n- studio: Example Works, Lisbon\n\n## The Pier\nIt came last.",
			put("Example Works", "Example Works, Lisbon", "It was the last one", "It came last"), ""},
		"words beside it": {"I've put this right:\n\n## The Pier\nIt came last.", put("It was the last one", "It came last"), "I've put this right:"},
	} {
		h := &jobHands{minded: true, parts: piecesOf(old)}
		if got, beside := h.putTogether(c.now, "a.md"); got != c.want || beside != c.beside {
			t.Errorf("%s:\n%s\n--- want\n%s\n--- beside %q", name, got, c.want, beside)
		}
	}
	h := &jobHands{minded: true, parts: piecesOf("## One\nA.\n### Note\nThe first.\n### Note\nThe second.")}
	if got, _ := h.putTogether("## One\nB.\n### Note\nOne.\n### Note\nTwo.\n### Note\nThree.", "a.md"); got != "## One\nB.\n\n### Note\nOne.\n\n### Note\nTwo.\n\n### Note\nThree." {
		t.Errorf("three of one name:\n%s", got)
	}
	h = &jobHands{minded: true, code: true, parts: []string{"# setup\nx = 1"}}
	if h.keepPart("# setup\nx = 2"); len(h.parts) != 1 || h.parts[0] != "# setup\nx = 2" {
		t.Errorf("a program's part: %q", h.parts)
	}
}

// What there is of an answer when its job's time is up: whole lines, whole sections, and no half a page.
func TestWhatThereIsWhenTheTimeIsUp(t *testing.T) {
	line := func(s string) string { return s + strings.Repeat(" It has a harbor, and a pier.", 9) }
	one, two, three := "## One\n"+line("The first."), "## Two\n"+line("The second."), "## Three\n"+line("The third.")
	names := []string{"web_search", "read_url"}
	for name, c := range map[string]struct {
		h      *jobHands
		text   string
		rel    string
		whole  bool
		want   string
		beside string
	}{
		"words, without tools":          {nil, line("All of it.") + "\nAnd the la", "", false, line("All of it."), ""},
		"a file, in a fence":            {nil, "```markdown\n" + one + "\n\n## Tw", "a.md", false, one, ""},
		"next to nothing":               {nil, "It has a", "", false, "", ""},
		"parts, and one begun":          {&jobHands{names: names, parts: []string{one}}, "<part>\n" + two + "\n</part>\n<part>\n" + three + "\nAnd it", "a.md", false, one + "\n\n" + two + "\n\n" + three, ""},
		"only a heading more":           {&jobHands{names: names, parts: []string{one}}, "<part>\n" + two + "\n\n## Three", "a.md", false, one + "\n\n" + two, ""},
		"parts, and no marks":           {&jobHands{names: names, parts: []string{one}}, two + "\n\n" + three + "\nAnd it", "a.md", false, one + "\n\n" + two + "\n\n" + three, ""},
		"it was at a call":              {&jobHands{names: names, parts: []string{one}}, "<part>\n" + two + "\n</part>\n<call>{\"name\": \"read_u", "a.md", false, one + "\n\n" + two, ""},
		"it had made a call":            {&jobHands{names: names, parts: []string{one}}, "I'll read on.\n" + jobCall("read_url", `{"url": "x"}`), "a.md", true, one, ""},
		"a section, then a call":        {&jobHands{names: names, parts: []string{one}}, two + "\n" + jobCall("read_url", `{"url": "x"}`), "a.md", true, one + "\n\n" + two, ""},
		"it was thinking aloud":         {&jobHands{names: names, parts: []string{one}}, "Let me see what the second says about that, since", "a.md", false, one, ""},
		"only that":                     {&jobHands{names: names}, line("Let me see what the second says.") + "\nIt", "a.md", false, "", ""},
		"put right, half way":           {&jobHands{names: names, minded: true, parts: piecesOf(one + "\n\n" + two + "\n\n" + three)}, strings.Replace(one, "The first.", "It's the first.", 1) + "\n\n## Two\nThe seco", "a.md", false, strings.Replace(one, "The first.", "It's the first.", 1) + "\n\n" + two + "\n\n" + three, ""},
		"begun again":                   {&jobHands{names: names, parts: []string{one + "\n\n" + two, three}}, "<part>\n" + strings.Replace(two, "The second.", "It's the second.", 1) + "\n\n## Three\nThe", "a.md", false, one + "\n\n" + strings.Replace(two, "The second.", "It's the second.", 1) + "\n\n" + three, ""},
		"its last message is whole":     {&jobHands{names: names, parts: []string{one}}, two, "a.md", true, one + "\n\n" + two, ""},
		"begun again in the middle":     {&jobHands{names: names, parts: []string{one + "\n\n" + two + "\n\n" + three}}, "<part>\n## Three\nThe third. It has a harbor, and a pier. It has a harbor, and a pier. It has a harbor, and a pier. It has a har", "a.md", false, one + "\n\n" + two + "\n\n" + three, ""},
		"its first part, and a heading": {&jobHands{names: names}, "<part>\n" + two + "\n\n## Three", "a.md", false, two, ""},
		"half a page":                   {&jobHands{names: names}, "```html\n<h1>One</h1>\n<p>" + line("All of it."), "a.html", false, "", ""},
		"a page":                        {&jobHands{names: names}, "```html\n<h1>One</h1>\n```\nIt has one", "a.html", false, "```html\n<h1>One</h1>\n```\nIt has one", ""},
	} {
		was := c.h != nil && c.h.minded
		got, beside := c.h.timeUp(c.text, c.rel, c.whole)
		if got != c.want || beside != c.beside {
			t.Errorf("%s:\n%s\n--- want\n%s\n--- beside %q", name, got, c.want, beside)
		}
		if c.h != nil && c.h.minded != was {
			t.Errorf("%s: it counts as asked about its names", name)
		}
	}
}

// A job that's still at it when its time is up hands in what it has by then, and its computer isn't held out for it. One
// that has nothing fails, and its computer is held out if it wrote far slower than it lists: else the job was too long.
func TestAJobHandsInWhatItHasWhenItsTimeIsUp(t *testing.T) {
	newWebStandIns(t)
	wasTime, wasWord := jobTime, jobLastWord
	defer func() { jobTime, jobLastWord = wasTime, wasWord }()
	jobTime, jobLastWord = 700*time.Millisecond, 10*time.Millisecond
	long := strings.Repeat("The harbor was calm, and the crew went on with its work. ", 5)
	for name, c := range map[string]struct {
		says, file, line string
		lists            float64
		heldOut          bool
		among            int
	}{
		"a list, half way": {"## Two\n" + long + "\n\n## Three\n" + long + "\nAnd th", "## One\n" + long + "\n\n## Two\n" + long + "\n\n## Three\n" + long,
			"saved as `list.md` (8 lines); its time was up (1 second) before it had ended, so the end of it is missing: it ends with “…", 100, false, 0},
		"nothing yet, and slowly":            {"", "", "list: not done: FX1 hadn't answered after 1 second", 100, true, 0},
		"nothing yet, as quick as it lists":  {"", "", "list: not done: FX1 hadn't answered after 1 second", 40, false, 0},
		"nothing yet, and it lists no speed": {"", "", "list: not done: FX1 hadn't answered after 1 second", 0, false, 0},
		"nothing yet, beside another":        {"", "", "list: not done: FX1 hadn't answered after 1 second", 200, false, 2}, // that's not its computer's fault
	} {
		big := j27
		big.TokS = c.lists
		ts, b := handsBench(t, nil, pc("a", "FX1", big))
		stand := askRunPrompt
		askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
			if len(r.Messages) == 2 {
				first := jobCall("web_search", `{"query": "two"}`)
				if c.says != "" {
					first = "<part>\n## One\n" + long + "\n</part>\n" + first
				}
				return genEvent{Type: "done", Content: say(emit, first), Tokens: 300, TokPerSec: 25}
			}
			b.mu.Lock()
			b.got = append(b.got, r)
			b.mu.Unlock()
			if say(emit, c.says); c.among > 0 {
				emit(genEvent{Type: "delta", Thinking: "Let me see. ", Beside: c.among})
			}
			<-ctx.Done()
			return genEvent{Type: "cancelled"}
		}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"list","task":"Look at each of them.","web":true,"save_as":"list.md"}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		askRunPrompt = stand
		got, _ := os.ReadFile(filepath.Join(ts.folder, "list.md"))
		if want := strings.ReplaceAll(c.file, " \n", "\n"); strings.TrimSpace(strings.ReplaceAll(string(got), " \n", "\n")) != strings.TrimSpace(want) {
			t.Errorf("%s: saved\n%s\n--- want\n%s", name, got, want)
		}
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		if !strings.Contains(res, c.line) {
			t.Errorf("%s: its lead hears\n%s", name, res)
		}
		if why := ts.app.jobPaceOf().slowWords(b.ds[0], big); (why != "") != c.heldOut {
			t.Errorf("%s: its computer is held out: %q", name, why)
		}
	}
}

// say streams some words as a model's.
func say(emit func(genEvent), words string) string {
	if words != "" {
		emit(genEvent{Type: "delta", Content: words})
	}
	return words
}

// How long before the end a job is asked for its answer goes by how fast its model writes, and what it hears of its time
// only once half of that is gone.
func TestAJobKnowsItsTime(t *testing.T) {
	for speed, want := range map[float64]time.Duration{0: 6 * time.Minute, 67: 6 * time.Minute, 20: 500 * time.Second, 3: 15 * time.Minute} {
		if got := (&jobHands{speed: speed}).wordTime(); got != want {
			t.Errorf("at %.0f tokens a second: %v, want %v", speed, got, want)
		}
	}
	if got := (*jobHands)(nil).wordTime(); got != jobLastWord {
		t.Errorf("without tools: %v", got)
	}
	with := func(left time.Duration) context.Context {
		ctx, stop := context.WithDeadline(context.Background(), time.Now().Add(left))
		t.Cleanup(stop)
		return ctx
	}
	h := &jobHands{speed: 20}
	for left, want := range map[time.Duration]string{40 * time.Minute: "", 20*time.Minute + 10*time.Second: " This job has 20 minutes left, ", 5 * time.Second: " This job has 1 minute left, "} {
		if got := timeLeft(with(left)); !strings.HasPrefix(got, want) || (got == "") != (want == "") {
			t.Errorf("%v left: %q", left, got)
		}
		if once, twice := h.timeShort(with(left), 1), h.timeShort(with(left), 2); once != (left < time.Minute) || twice != (left < time.Minute) {
			t.Errorf("%v left: %v, %v", left, once, twice)
		}
	}
	if !h.timeShort(with(12*time.Minute), 2) || h.timeShort(with(12*time.Minute), 1) || h.timeShort(context.Background(), 2) || timeLeft(context.Background()) != "" {
		t.Error("with 12 minutes left, or no end at all")
	}
}
