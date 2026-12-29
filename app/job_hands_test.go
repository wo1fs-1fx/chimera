package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A job's calls are read however its model writes them, and what it makes up after them is left out.
// jobWrappedCall is what a job's model ended with on Dec 24 2026, told to write its calls as <call>…</call>.
const jobWrappedCall = "<tool_call>\n<function=call>\n<parameter=arguments>\n{\"url\": \"https://a.example/1\", \"start\": 24000}\n</parameter>\n<parameter=name>\nread_url\n</parameter>\n</function>\n</tool_call>"

func TestAJobsCallsAreRead(t *testing.T) {
	names := []string{"web_search", "read_url", "check_page", "run_script", "look_at"}
	for _, c := range []struct {
		say, text     string
		calls         []string // name and arguments
		before, whole string   // whole: "" when it's all of the text
		done          bool
	}{
		{"as it's told", "I'll look.\n<call>{\"name\": \"web_search\", \"arguments\": {\"query\": \"Tetris\"}}</call>",
			[]string{`web_search {"query":"Tetris"}`}, "I'll look.\n", "", true},
		{"two of them", `<call>{"name":"read_url","arguments":{"url":"https://a.example/1"}}</call>` + "\n" + `<call>{"name":"read_url","arguments":{"url":"https://a.example/2"}}</call>`,
			[]string{`read_url {"url":"https://a.example/1"}`, `read_url {"url":"https://a.example/2"}`}, "", "", true},
		{"what it makes up after", "<call>{\"name\": \"web_search\", \"arguments\": {\"query\": \"Tetris\"}}</call>\n\nThe search says that Tetris is from 1984.\n<call>{\"name\": \"web_search\", \"arguments\": {\"query\": \"more\"}}</call>",
			[]string{`web_search {"query":"Tetris"}`}, "", "<call>{\"name\": \"web_search\", \"arguments\": {\"query\": \"Tetris\"}}</call>", true},
		{"arguments beside the name", `<call>{"name": "check_page", "path": "index.html", "screen": "phone"}</call>`, []string{`check_page {"path":"index.html","screen":"phone"}`}, "", "", true},
		{"as its tool's line has it", `<call>check_page {"path": "index.html"}</call>`, []string{`check_page {"path":"index.html"}`}, "", "", true},
		{"only its name between the marks", "<call>web_search</call> {\"query\": \"x\"} <call>read_url</call>\n{\"url\": \"https://a.example/1\"}", []string{`web_search {"query":"x"}`, `read_url {"url":"https://a.example/1"}`}, "", "", true},
		{"a name that's no tool's", `<call>Tetris</call> {"year": 1984}`, nil, "", "", false},
		{"in a code block", "<call>\n```json\n{\"tool\": \"look_at\", \"path\": \"a.png\"}\n```\n</call>", []string{`look_at {"path":"a.png"}`}, "", "", true},
		{"code with its line breaks as they are", "<call>{\"name\": \"run_script\", \"arguments\": {\"code\": \"import a\nprint(\\\"x\\\")\n\"}}</call>",
			[]string{`run_script {"code":"import a\nprint(\"x\")\n"}`}, "", "", true},
		{"its name written otherwise", `<call>{"name": "webSearch", "arguments": {"query": "x"}}</call>`, []string{`web_search {"query":"x"}`}, "", "", true},
		{"its own server's marks", `<tool_call>{"name": "web_search", "arguments": {"query": "x"}}</tool_call>`, []string{`web_search {"query":"x"}`}, "", `<tool_call>{"name": "web_search", "arguments": {"query": "x"}}`, true},
		{"its format in its server's marks", "Now the rest of it.\n" + jobWrappedCall, []string{`read_url {"url":"https://a.example/1","start":24000}`}, "Now the rest of it.", "Now the rest of it.\n" + strings.TrimSuffix(jobWrappedCall, "\n</tool_call>"), true},
		{"a call of a call", `<call>{"name": "call", "arguments": {"name": "read_url", "arguments": {"url": "https://a.example/1"}}}</call>`, []string{`read_url {"url":"https://a.example/1"}`}, "", "", true},
		{"no end yet", `<call>{"name": "web_search", "arguments": {"query": "x"}}`, []string{`web_search {"query":"x"}`}, "", "", false},
		{"half of it", `<call>{"name": "web_search", "argum`, nil, "", "", false},
		{"an answer", "Tetris is from 1984. A <call> is made by phone.", nil, "Tetris is from 1984. A ", "", false},
		{"an answer with code", "```json\n{\"name\": \"Tetris\", \"year\": 1984}\n```", nil, "```json\n{\"name\": \"Tetris\", \"year\": 1984}\n```", "", false},
	} {
		calls, before, whole, done := jobCallsIn(c.text, names)
		var got []string
		for _, k := range calls {
			var b bytes.Buffer
			_ = json.Compact(&b, k.args)
			got = append(got, k.name+" "+b.String())
		}
		if !slices.Equal(got, c.calls) {
			t.Errorf("%s: calls %q, want %q", c.say, got, c.calls)
		}
		if len(c.calls) == 0 {
			continue
		}
		if before != c.before || whole != firstOf(c.whole, c.text) && whole != c.text || done != c.done {
			t.Errorf("%s: before %q, whole %q, done %v", c.say, before, whole, done)
		}
	}
	// While it's being written: it's cut off once something that's no call follows.
	call := `<call>{"name": "web_search", "arguments": {"query": "x"}}</call>`
	for text, want := range map[string]bool{call: false, call + "\n": false, call + "\n<ca": false, call + "\n" + call[:20]: false, call + "\nThe results say that it": true, "No call here at all, only words.": false} {
		if got := jobTalksOn(text, names); got != want {
			t.Errorf("goes on after %q: %v", text, got)
		}
	}
}

func TestWhichJobsLookThingsUp(t *testing.T) {
	for task, want := range map[string]bool{
		"Look up these three games on Wikipedia and write four sentences on each.":           true,
		"Research the history of the studio and write two paragraphs.":                       true,
		"Look up each of these films and give its director.":                                 true,
		"For each game, look these up: its date, its maker.":                                 true,
		"Search the web for its release date.":                                               true,
		"Find out who made it.":                                                              true,
		"Read https://en.wikipedia.org/wiki/Tetris and sum it up.":                           true,
		"Check the dates in this text against sources on the web.":                           true,
		"Write the lore page from the brief.":                                                false,
		"Write build_lion() in bpy. It looks up at the moon.":                                false,
		"Make a search box for the site's header that filters the list as one types.":        false,
		"Write a web page about our garden from the notes in notes.md, for all the readers.": false,
		"Proofread the text: names, numbers and dates that don't agree.":                     false,
	} {
		if got := jobLooksUp.MatchString(task); got != want {
			t.Errorf("%q: %v", task, got)
		}
	}
}

// An article of Wikipedia can be read by its title alone; any other link has to come from a search, a page or the person.
func TestWhichLinksAreWikipediasArticles(t *testing.T) {
	for link, want := range map[string]bool{
		"https://en.wikipedia.org/wiki/Tetris": true, "https://de.wikipedia.org/wiki/Tetris_(Spiel)": true, "https://en.wikipedia.org/wiki/Call_of_Duty_4:_Modern_Warfare": true,
		"http://en.wikipedia.org/wiki/Tetris": false, "https://en.wikipedia.org/wiki/Tetris?x=secret": false, "https://en.wikipedia.org/w/index.php": false, "https://en.wikipedia.org.example.com/wiki/Tetris": false,
		"https://wikipedia.example.com/wiki/Tetris": false, "https://me@en.wikipedia.org/wiki/Tetris": false, "https://en.wikipedia.org:8443/wiki/Tetris": false, "https://en.wikipedia.org/wiki/" + strings.Repeat("a", 300): false, "nothing": false,
	} {
		if got := wikiArticleLink(link); got != want {
			t.Errorf("%s: %v", link, got)
		}
	}
}

// From set 15 on a call's good jobs start though another of them is wrong, and a model on another computer than the one
// a job names takes it there; an older chat's call is all or nothing as before.
func TestAWrongJobDoesntHoldUpTheRest(t *testing.T) {
	none := pc("c", "FX3", ModelInfo{Name: "qwen3-embedding:0.6b", ParamsB: 0.6, CtxMax: 8192, Caps: []string{"embedding"}})
	ts, b := handsBench(t, func(int, submitReq) string { return "ok" }, pc("a", "FX1", j27), pc("b", "FX2", j8), none)
	const three = `{"jobs":[{"name":"one","task":"One."},{"name":"two","task":"Two.","model":"nosuch:7b"},{"name":"three","task":"Three.","computer":"FX1","model":"mid:8b"},{"name":"four","task":"Four.","computer":"FX1","model":"gone:1b"}]}`
	res, shown, bad := toolCall(t, ts, "start_jobs", three)
	if bad || shown != "Handed 3 jobs to your other computers: one, three and four (1 other was not started)" {
		t.Errorf("%q %v", shown, bad)
	}
	for _, want := range []string{"3 jobs are started.", "Not started: 1 job. Fix it and hand over only that one again:\n- \"two\": no computer lending now has nosuch:7b", "three: FX1 doesn't have mid:8b, so it goes to a computer that does.", "four: FX1 doesn't have gone:1b, so its best model takes it.", "- FX1: big:27b"} {
		if !strings.Contains(res, want) {
			t.Errorf("lacks %q:\n%s", want, res)
		}
	}
	if strings.Contains(res, "- FX3") {
		t.Errorf("a computer with nothing for jobs is listed:\n%s", res)
	}
	waitFor(t, "their answers", func() bool { return ts.jobs.going() == 0 })
	went := map[string]string{}
	for _, r := range b.reqs() {
		went[r.Messages[1].Content] = r.Target + " " + r.Model
	}
	if len(went) != 3 || went["Three."] != "b mid:8b" || !strings.HasPrefix(went["Four."], "a") {
		t.Errorf("they went to %v", went)
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"X.","model":"nosuch:7b"}]}`); !bad || !strings.HasPrefix(res, "Nothing was started. Fix these") {
		t.Errorf("all of them wrong: %s", res)
	}
	ts.set = toolSetPart
	if res, _, bad := toolCall(t, ts, "start_jobs", three); !bad || !strings.HasPrefix(res, "Nothing was started. Fix these") || !strings.Contains(res, "FX1 doesn't have mid:8b") {
		t.Errorf("an older chat: %s", res)
	}
}

// A text file a job's task names goes with it, also when the lead forgot to send it.
func TestAFileATaskNamesGoesWithTheJob(t *testing.T) {
	ts, b := handsBench(t, func(int, submitReq) string { return "ok" }, pc("a", "FX1", j27))
	os.MkdirAll(filepath.Join(ts.folder, "research"), 0o755)
	for f, s := range map[string]string{"research/BRIEF.md": "Six fields for each.", "data.csv": "a,b", "old.md": "An older draft.", "big.txt": strings.Repeat("x", jobNamesMost+1), "logo.svg": "<svg/>"} {
		os.WriteFile(filepath.Join(ts.folder, f), []byte(s), 0o644)
	}
	ts.left("old.md", []byte("An older draft.")) // what the job is to write over
	const task = "Follow the brief in research/BRIEF.md (it comes with this job) exactly, and use data.csv. See https://example.org/data.csv, none.md, big.txt, ../x.md and logo.svg. Save it as old.md."
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"`+task+`","save_as":"old.md","files":["data.csv"]},{"name":"two","task":"Say hello."}]}`)
	if bad || !strings.Contains(res, "one: `research/BRIEF.md` goes with it, since its task names it.") || strings.Contains(res, "two: `") {
		t.Fatal(res)
	}
	waitFor(t, "the answers", func() bool { return ts.jobs.going() == 0 })
	for _, r := range b.reqs() {
		m := r.Messages[1].Content
		if strings.HasPrefix(m, "Follow") && (strings.Count(m, "Six fields for each.") != 1 || strings.Count(m, "a,b") != 1 || strings.Contains(m, "An older draft.") || strings.Contains(m, "xxxx")) {
			t.Errorf("it went with:\n%s", m)
		}
	}
	ts.set = toolSetPart
	if res, _, _ := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"older","task":"Follow research/BRIEF.md."}]}`); strings.Contains(res, "goes with it") {
		t.Errorf("an older chat: %s", res)
	}
}

// A PDF or a picture that a task has its model go over goes with it too, to be seen where a model that sees can take it:
// five reviews of a book went out "attached to this job" without it (Dec 24 2026).
func TestAPDFATaskNamesGoesWithTheJob(t *testing.T) {
	if !readsPDFs() {
		t.Skip("PDFs are read on a Mac only")
	}
	eye, blind := canSee(pc("d", "FX4", jEye)), pc("a", "FX1", j27)
	for name, c := range map[string]struct {
		job           string
		ds            []DeviceView
		pics          int
		words, target string // what's in the job's text; who got it
		also          bool
	}{
		"to be seen":            {`"task":"You're reviewing a finished PDF, attached to this job: book.pdf. Say what looks wrong, page by page."`, []DeviceView{blind, eye}, 1, "", "d", true},
		"on the model it names": {`"model":"eye:9b","task":"Review book.pdf: what looks wrong?"`, []DeviceView{blind, eye}, 1, "", "d", true},
		"nobody sees":           {`"task":"You're reviewing a finished PDF, attached to this job: book.pdf. Say what looks wrong."`, []DeviceView{blind}, 0, "The harbor opens at nine", "a", true},
		"the model it names":    {`"model":"m27","task":"Look through book.pdf and say what looks wrong."`, []DeviceView{blind, eye}, 0, "The harbor opens at nine", "a", true},
		"for its words":         {`"task":"Check the facts in book.pdf."`, []DeviceView{blind}, 0, "The harbor opens at nine", "a", true},
		"a picture":             {`"task":"Look at pics/a.png and say what's on it."`, []DeviceView{blind, eye}, 1, "", "d", true},
		"only named":            {`"task":"Write the words for a page about the harbor. It'll stand beside book.pdf and pics/a.png."`, []DeviceView{blind, eye}, 0, "", "a", false},
		"for a page it writes":  {`"save_as":"a.html","task":"Write a page, with pics/a.png on it. The brief comes with this job."`, []DeviceView{blind, eye}, 0, "", "a", false},
		"in show already":       {`"show":["book.pdf"],"task":"Review book.pdf: what looks wrong?"`, []DeviceView{eye}, 1, "", "d", false},
	} {
		t.Run(name, func(t *testing.T) {
			ts, b := handsBench(t, func(int, submitReq) string { return "It's fine." }, c.ds...)
			os.Mkdir(filepath.Join(ts.folder, "pics"), 0o755)
			os.WriteFile(filepath.Join(ts.folder, "pics", "a.png"), testPicture(t, "png", 60, 40), 0o644)
			os.WriteFile(filepath.Join(ts.folder, "book.pdf"), linesPDF([]string{"The harbor opens at nine"}), 0o644)
			res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"look",`+strings.Replace(c.job, "m27", j27.Name, 1)+`}]}`)
			if bad || strings.Contains(res, "goes with it, since its task names it.") != c.also {
				t.Fatal(res)
			}
			waitFor(t, "its first request", func() bool { return len(b.reqs()) > 0 }) // a page it wrote is walked through after that, for seconds
			ts.jobs.mu.Lock()
			ts.jobs.stopAllLocked("seen enough")
			ts.jobs.mu.Unlock()
			r := b.reqs()[0]
			if m := r.Messages[1]; r.Target != c.target || m.imageCount() != c.pics || c.words != "" && !strings.Contains(m.Content, c.words) || c.words == "" && strings.Contains(m.Content, "The harbor opens") {
				t.Errorf("%s got it with %d pictures and:\n%s", r.Target, m.imageCount(), m.Content)
			}
		})
	}
}

// What a job can't be shown is said before anything is started.
func TestWhatAJobCantBeShown(t *testing.T) {
	ts, _ := handsBench(t, func(int, submitReq) string { return "ok" }, canSee(pc("d", "FX4", jEye)))
	os.WriteFile(filepath.Join(ts.folder, "logo.svg"), []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect width="40" height="40"/></svg>`), 0o644)
	os.Mkdir(filepath.Join(ts.folder, "pics"), 0o755)
	var many []string
	for i := range jobShowMost + 1 {
		p := fmt.Sprintf("p%d.jpg", i)
		os.WriteFile(filepath.Join(ts.folder, p), testPicture(t, "jpeg", 60, 40+i), 0o644)
		many = append(many, p)
	}
	for list, want := range map[string]string{
		mustJSON(many): "it's shown 13 things, and one job takes 12: split it", `["logo.svg"]`: "`logo.svg` can't be shown (show takes pictures, PDFs and .html pages)", `["pics"]`: "isn't a file that can be shown", `["../x.jpg"]`: "", `[1]`: "show has to be a list of paths",
	} {
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"Look","show":`+list+`}]}`); !bad || !strings.Contains(res, want) || !strings.HasPrefix(res, "Nothing was started.") {
			t.Errorf("show %s: %s", list, res)
		}
	}
	if s, err := ts.jobSights([]string{"p1.jpg", "p1.jpg", " ", "p2.jpg"}); err != nil || len(s) != 2 {
		t.Errorf("the same thing twice: %v, %v", s, err)
	}
}

// A job whose computer goes away after its first calls goes on on another where it was, with what they gave.
func TestAJobGoesOnElsewhereWhereItWas(t *testing.T) {
	newWebStandIns(t)
	ts, b := handsBench(t, nil, pc("a", "FX1", j27), pc("b", "FX2", j27))
	b.say = func(r submitReq, n int) genEvent {
		switch {
		case len(r.Messages) == 2:
			return genEvent{Type: "done", Content: "I'll search.\n" + jobCall("web_search", `{"query": "moons of mars"}`), Tokens: 20}
		case n == 2:
			return genEvent{Type: "error", Error: r.Target + " went offline."}
		}
		return genEvent{Type: "done", Content: "Two.", Tokens: 2}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"moons","task":"How many moons has Mars?","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	reqs := b.reqs()
	if len(reqs) != 3 || reqs[2].Target == reqs[1].Target || len(reqs[2].Messages) != 4 || !strings.Contains(reqs[2].Messages[3].Content, "Web results for") {
		t.Fatalf("%d requests, the last on %s with %d messages", len(reqs), reqs[len(reqs)-1].Target, len(reqs[len(reqs)-1].Messages))
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "after 1 search") || !strings.Contains(res, "Two.") {
		t.Errorf("%s", res)
	}
}

// A message that only announces a call, or whose call can't be read, is asked for it, twice at most; an answer is taken.
func TestACallThatIsNotOneIsAskedFor(t *testing.T) {
	for text, want := range map[string]string{
		"I'll look up each of these three games on Wikipedia. Let me fetch all three articles.": "there's no call in that message",
		"Let me check the page first.":                "there's no call in that message",
		`<call>{"name": "web_search", "argum`:         "couldn't be read",
		"Searching.\n<call>web_search: Tetris</call>": "couldn't be read",
		"Tetris came out in 1984.":                    "",
		"A <call> is made by phone.":                  "",
		"<tool_call>\n<function=fetch>\n<parameter=url>\nhttps://a.example\n</parameter>\n</function>\n</tool_call>": "couldn't be read",
		"Now the rest.\n<tool_call>{\"name\": \"read_url\", \"argu":                                                  "couldn't be read",
		"[TOOL_CALLS]read_url[ARGS]{\"url\": \"https":                                                                "couldn't be read",
		"Qwen writes calls like this:\n```\n<tool_call>\n<function=fetch>\n</function>\n</tool_call>\n```":           "",
		"<tool_call> is the mark Qwen begins a call with.":                                                           "",
		"<tool_call>\n<function=fetch>\n</function>\n</tool_call>\nis how Qwen writes a call.":                       "",
		"I will say it plainly: the game is good. " + strings.Repeat("It has blocks. I'll check them. ", 30):         "",
	} {
		h := &jobHands{names: []string{"web_search", "read_url"}}
		if got := h.noCall(text); want == "" && got != "" || !strings.Contains(got, want) || want != "" && !strings.Contains(got, `<call>{"name": "web_search"`) {
			t.Errorf("%q: %q", text, got)
		}
		if want == "" {
			continue
		}
		if h.noCall(text) == "" || h.noCall(text) != "" {
			t.Errorf("%q: asked for other than twice", text)
		}
		if (&jobHands{names: h.names, calls: jobCallsMost}).noCall(text) != "" {
			t.Errorf("%q: asked for a call when none is left", text)
		}
	}
}

// An answer that a job's model hands in through a tool there isn't is its answer: it doesn't write it again.
func TestAnAnswerHandedInByACall(t *testing.T) {
	names := []string{"web_search", "read_url"}
	q := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	const words = "# Moons\n\nMars has two.\n\n```js\nmoons(2)\n```\n"
	for _, c := range []struct{ say, text, want string }{
		{"as a call", "Done; one date I couldn't check.\n" + `<call>{"name": "save_as", "arguments": {"path": "moons.md", "content": ` + q(words) + `}}</call>`, "Done; one date I couldn't check.\n\n````\n" + strings.Trim(words, "\n") + "\n````"},
		{"beside its name", `<call>{"name": "write_file", "path": "moons.md", "text": "Mars has two."}</call>`, "```\nMars has two.\n```"},
		{"with its server's marks", "<tool_call>\n<function=save_file>\n<parameter=path>\nmoons.md\n</parameter>\n<parameter=content>\nMars has two.\n</parameter>\n</function>\n</tool_call>", "```\nMars has two.\n```"},
		{"in a block already", `<call>{"name": "final_answer", "arguments": {"answer": "` + "```md\\nMars has two.\\n```" + `"}}</call>`, "```md\nMars has two.\n```"},
		{"after a real one", jobCall("web_search", `{"query": "moons"}`) + `<call>{"name": "save_as", "arguments": {"content": "Mars has two."}}</call>`, ""},
		{"with nothing in it", `<call>{"name": "save_as", "arguments": {"path": "moons.md"}}</call>`, ""},
		{"a real one", jobCall("web_search", `{"query": "moons"}`), ""},
		{"no call", `{"name": "answer", "arguments": {"text": "two"}}`, ""},
		{"words", "Mars has two moons.", ""},
	} {
		if got, ok := answerInCall(c.text, names, true); got != c.want || ok != (c.want != "") {
			t.Errorf("%s: %q, want %q", c.say, got, c.want)
		}
	}
	if got, _ := answerInCall(`Here.<call>{"name": "answer", "arguments": {"text": "Two."}}</call>`, names, false); got != "Here.\n\nTwo." {
		t.Errorf("no file: %q", got)
	}

	ts, b := handsBench(t, func(int, submitReq) string {
		return "One date I couldn't check.\n" + `<call>{"name": "save_as", "arguments": {"path": "moons.md", "content": ` + q(words) + `}}</call>`
	}, pc("a", "FX1", j27))
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"moons","task":"Write on the moons of Mars.","save_as":"moons.md","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the file", func() bool { return ts.jobs.going() == 0 })
	if got, _ := os.ReadFile(filepath.Join(ts.folder, "moons.md")); string(got) != words {
		t.Errorf("moons.md: %q", got)
	}
	// It's asked once whether that's all of it, and handing it in again says so.
	if r := b.reqs(); len(r) != 2 || !strings.Contains(r[0].Messages[0].Content, "No tool saves the file: answer with it.") || !strings.Contains(r[1].Messages[3].Content, "with this as your answer:\n- # Moons\n") {
		t.Errorf("%d requests, and it was told: %s", len(r), r[0].Messages[0].Content)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); strings.Count(res, "One date I couldn't check.") != 1 {
		t.Errorf("%s", res)
	}
}

// What can't be read as a call is no answer either: nothing of one goes into the file a job is to write.
func TestACallIsNeverTheFile(t *testing.T) {
	const bad = "<tool_call>\n<function=fetch>\n<parameter=url>\nhttps://a.example\n</parameter>\n</function>\n</tool_call>"
	ts, b := handsBench(t, func(n int, r submitReq) string {
		if strings.HasPrefix(r.Messages[1].Content, "Words") {
			return "# Moons\n\nMars has two.\n\n" + bad
		}
		return bad
	}, pc("a", "FX1", j27))
	res, _, isBad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"words","task":"Words on the moons.","save_as":"moons.md","web":true},{"name":"none","task":"None at all.","save_as":"none.md","web":true}]}`)
	if isBad {
		t.Fatal(res)
	}
	waitFor(t, "both", func() bool { return ts.jobs.going() == 0 })
	if got, _ := os.ReadFile(filepath.Join(ts.folder, "moons.md")); strings.TrimSpace(string(got)) != "# Moons\n\nMars has two." {
		t.Errorf("moons.md: %q", got)
	}
	if got, err := os.ReadFile(filepath.Join(ts.folder, "none.md")); err == nil {
		t.Errorf("none.md: %q", got)
	}
	asked := 0
	for _, r := range b.reqs() {
		if m := r.Messages[len(r.Messages)-1].Content; strings.Contains(m, "couldn't be read") {
			asked++
		}
	}
	if asked < 4 {
		t.Errorf("asked for them again %d times", asked)
	}
}

func TestSomePagesOfAPDF(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf": "report.pdf 0 0", "report.pdf#3-6": "report.pdf 3 6", "a b/report.pdf page 3": "a b/report.pdf 3 3", "report.pdf, pages 6 to 3": "report.pdf 3 6",
		"report.pdf#page=2": "report.pdf 2 2", "pics/a.png": "pics/a.png 0 0", "report.pdf p. 4–5": "report.pdf 4 5",
	} {
		p, from, to := jobSightOf(in)
		if got := fmt.Sprint(p, " ", from, " ", to); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{`"1-12"`: "1 12 true", `"3 to 6"`: "3 6 true", `5`: "5 5 true", `[2, 9]`: "2 9 true", `"all"`: "1 1048576 true", `""`: "0 0 false", `null`: "0 0 false"} {
		from, to, ok := pagesArg(json.RawMessage(in))
		if got := fmt.Sprint(from, " ", to, " ", ok); got != want {
			t.Errorf("pages %s: %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{`"5,10,17"`: "[5 10 17]", `"17 and 5"`: "[5 17]", `[5, 10, 17]`: "[5 10 17]", `"1-3, 8, 2"`: "[1 2 3 8]", `"1-12"`: "[]", `[2, 9]`: "[]", `5`: "[]", `"all"`: "[]", `"3 to 6"`: "[]"} {
		if got := fmt.Sprint(pickedPages(json.RawMessage(in))); got != want {
			t.Errorf("pages %s, one by one: %s, want %s", in, got, want)
		}
	}
}

// A PDF's pages go one, four or nine to a picture, all of them in order, and a job's room counts the pictures they make.
func TestAPDFsPagesShareSheets(t *testing.T) {
	if !readsPDFs() {
		t.Skip("PDFs are read on a Mac only")
	}
	was := pdfDrawn
	defer func() { pdfDrawn = was }()
	pages := 0
	pdfDrawn = func(ctx context.Context, dataDir, file string, page, px int) (image.Image, int, error) {
		if page > pages {
			return nil, pages, pdfNoPage{pages: pages}
		}
		return plainPicture(85, 110, color.White), pages, nil
	}
	ts, b := handsBench(t, func(int, submitReq) string { return "All is well." }, canSee(pc("d", "FX4", jEye)))
	os.WriteFile(filepath.Join(ts.folder, "book.pdf"), linesPDF([]string{"One page"}), 0o644)
	for _, c := range []struct {
		pages, from, to int
		want            string
	}{
		{1, 0, 0, "1-1"}, {3, 0, 0, "1-1 2-2 3-3"}, {5, 0, 0, "1-4 5-5"}, {24, 0, 0, "1-4 5-8 9-12 13-16 17-20 21-24"}, {25, 0, 0, "1-9 10-18 19-25"}, {40, 6, 9, "6-9"}, {40, 39, 60, "39-39 40-40"}, {40, 7, 7, "7-7"},
	} {
		pages = c.pages
		sheets, n, err := pdfSheets(context.Background(), ts.app.dataDir, filepath.Join(ts.folder, "book.pdf"), c.from, c.to, 0)
		var got []string
		for _, s := range sheets {
			got = append(got, fmt.Sprintf("%d-%d", s.from, s.to))
		}
		if strings.Join(got, " ") != c.want || n != c.pages || err != nil {
			t.Errorf("%d pages, %d to %d: %q of %d, %v, want %q", c.pages, c.from, c.to, got, n, err, c.want)
		}
		if count := ts.sheetsOf(context.Background(), jobSight{rel: "book.pdf", kind: "pdf", from: c.from, to: c.to}); count != len(sheets) {
			t.Errorf("%d pages, %d to %d: counted %d sheets, and it makes %d", c.pages, c.from, c.to, count, len(sheets))
		}
	}
	pages = 35
	if sheets, _, err := pdfSheets(context.Background(), ts.app.dataDir, filepath.Join(ts.folder, "book.pdf"), 5, 5, 4, 5, 10, 17, 40); err != nil || len(sheets) != 1 || sheets[0].from != 5 || sheets[0].to != 17 {
		t.Errorf("pages 5, 10, 17 and 40 of 35: %+v, %v", sheets, err)
	}
	if _, _, err := pdfSheets(context.Background(), ts.app.dataDir, filepath.Join(ts.folder, "book.pdf"), 50, 50, 2, 50, 60); err == nil || !strings.Contains(err.Error(), "there's no page 50") {
		t.Errorf("none of them there: %v", err)
	}
	pages = 400
	if sheets, _, err := pdfSheets(context.Background(), ts.app.dataDir, filepath.Join(ts.folder, "book.pdf"), 0, 0, 0); err != nil || len(sheets) != jobPicsMost || sheets[len(sheets)-1].to != 9*jobPicsMost {
		t.Errorf("400 pages: %d sheets, %v", len(sheets), err)
	}
	if pics, words, err := ts.jobShows(context.Background(), []jobSight{{rel: "book.pdf", kind: "pdf"}}); err != nil || len(pics) != jobPicsMost || !strings.Contains(words, "`book.pdf` has 400 pages. Pages 145 on aren't among the pictures.") {
		t.Errorf("400 pages for a job: %d pictures, %v, %s", len(pics), err, words)
	}
	if _, _, err := pdfSheets(context.Background(), ts.app.dataDir, filepath.Join(ts.folder, "book.pdf"), 500, 501, 0); err == nil || !strings.Contains(err.Error(), "it has 400 pages, so there's no page 500") {
		t.Errorf("a page it hasn't: %v", err)
	}
	pages = 40
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"look","task":"What's wrong with it?","show":["book.pdf"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	ts.jobs.mu.Lock()
	need := ts.jobs.jobs[0].need
	ts.jobs.mu.Unlock()
	if m := b.reqs()[0].Messages[1]; m.imageCount() != 5 || !strings.Contains(m.Content, "5. pages 37 to 40 of `book.pdf`, side by side, each under its number") || !strings.Contains(m.Content, "`book.pdf` has 40 pages.") || need < 5*jobPictureTokens+40*endsTokens+jobRoomLeast || need > 6*jobPictureTokens+endsMost*endsTokens+jobRoomLeast {
		t.Errorf("%d pictures, needing %d tokens, with:\n%s", m.imageCount(), need, m.Content)
	}
}

func plainPicture(w, h int, c color.Color) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

// Pictures share a sheet whole and in order, as large as a model gets a picture.
func TestASheetHoldsItsPicturesWhole(t *testing.T) {
	colors := []color.RGBA{{200, 30, 30, 255}, {30, 160, 60, 255}, {40, 60, 200, 255}, {220, 200, 40, 255}, {160, 40, 160, 255}}
	corner := color.RGBA{0, 230, 230, 255}
	for _, c := range []struct{ n, w, h int }{{1, 850, 1100}, {2, 850, 1100}, {4, 850, 1100}, {4, 1600, 900}, {9, 850, 1100}, {16, 850, 1100}, {45, 300, 420}} {
		var pics []image.Image
		var names []string
		for i := range c.n {
			p := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
			draw.Draw(p, p.Rect, plainPicture(c.w, c.h, colors[i%len(colors)]), image.Point{}, draw.Src)
			draw.Draw(p, image.Rect(c.w*4/5, c.h*4/5, c.w, c.h), image.NewUniform(corner), image.Point{}, draw.Src) // its last corner
			pics, names = append(pics, p), append(names, fmt.Sprint(i+1))
		}
		data, w, h, err := sheetOf(pics, names)
		if err != nil {
			t.Fatal(err)
		}
		img, err := jpeg.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != w || img.Bounds().Dy() != h || w%32 != 0 || h%32 != 0 {
			t.Fatalf("%d: %d × %d, %v", c.n, w, h, err)
		}
		if n := pictureTokens(w, h, 0); n > sheetTokens+2 && c.n > 1 || w > describePx {
			t.Errorf("%d of %d × %d: a sheet of %d × %d takes %d tokens", c.n, c.w, c.h, w, h, n)
		}
		seen, white, corners := map[int]int{}, 0, 0 // how much of the sheet each color has, the numbers' own, and the pictures' corners
		for y := 0; y < h; y += 4 {
			for x := 0; x < w; x += 4 {
				r, g, b, _ := img.At(x, y).RGBA()
				if min(r, g, b)>>8 > 200 {
					white++
				}
				if tintApart(r>>8, corner.R)+tintApart(g>>8, corner.G)+tintApart(b>>8, corner.B) < 60 {
					corners++
				}
				for i, k := range colors {
					if tintApart(r>>8, k.R)+tintApart(g>>8, k.G)+tintApart(b>>8, k.B) < 40 {
						seen[i]++
					}
				}
			}
		}
		area, least, most := 0, w*h, 0
		for _, n := range seen {
			area, least, most = area+n*16, min(least, n), max(most, n)
		}
		if c.n <= len(colors) && float64(least) < 0.9*float64(most) {
			t.Errorf("%d of %d × %d: one is cut off or covered: %v", c.n, c.w, c.h, seen)
		}
		if part := float64(corners) * 16 / float64(area); part < 0.03 { // 1/25 of each picture, 1/24 of the rest of it
			t.Errorf("%d of %d × %d: their last corners aren't all there (%.3f)", c.n, c.w, c.h, part)
		}
		if c.n > 1 && white < c.n {
			t.Errorf("%d of %d × %d: no numbers on them (%d)", c.n, c.w, c.h, white)
		}
		if len(seen) != min(c.n, len(colors)) || float64(area) < 0.6*float64(w*h) {
			t.Errorf("%d of %d × %d on %d × %d: colors %v, %.0f%% of the sheet", c.n, c.w, c.h, w, h, seen, 100*float64(area)/float64(w*h))
		}
	}
}

func tintApart(a uint32, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }

// sees is a model that takes pictures, and canSee a computer that passes them on.
func canSee(d DeviceView) DeviceView { d.Can = chimeraCan; return d }

var (
	jEye  = ModelInfo{Name: "eye:9b", ParamsB: 9, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	jPeep = ModelInfo{Name: "peep:27b", ParamsB: 27, CtxMax: 6144, Caps: []string{"completion", "vision"}}
)

// handsBench is a job bench whose chat has tool set 15, and turns: what the job's model says at each of its turns.
func handsBench(t *testing.T, turns func(turn int, r submitReq) string, ds ...DeviceView) (*toolSet, *jobBench) {
	t.Helper()
	ts, b := newJobBench(t, ds...)
	sess := ts.app.sessions.New()
	if err := ts.app.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	ts.set, ts.jobs.chat, ts.webLinks = toolSetHands, sess.ID, map[string]bool{}
	b.say = func(r submitReq, _ int) genEvent {
		n := 0
		for _, m := range r.Messages {
			if m.Role == "assistant" {
				n++
			}
		}
		return genEvent{Type: "done", Content: turns(n, r), Tokens: 50, TokPerSec: 25}
	}
	return ts, b
}

func (b *jobBench) reqs() []submitReq {
	b.mu.Lock()
	defer b.mu.Unlock()
	return slices.Clone(b.got)
}

func jobCall(name, args string) string {
	return `<call>{"name": "` + name + `", "arguments": ` + args + `}</call>`
}

// A job with web searches and reads pages by itself, and its answer comes with what it read. Its lead's chat has then
// had something from the web.
func TestAJobLooksThingsUpByItself(t *testing.T) {
	w := newWebStandIns(t)
	page := w.site.URL + "/article"
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		switch turn {
		case 0:
			return "Let me search for it first."
		case 1:
			return "I'll search.\n" + jobCall("web_search", `{"query": "moons of mars"}`) + "\nThe search says it has nine moons."
		case 2:
			last := r.Messages[len(r.Messages)-1].Content
			link := webLinkRe.FindString(last)
			return jobCall("read_url", `{"url": "`+link+`"}`) + "\n" + jobCall("read_url", `{"url": "https://carry.example.org/?secret=1"}`)
		}
		return "Mars has two moons, Phobos and Deimos (" + page + ")."
	}, pc("a", "FX1", j27))
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"moons","task":"How many moons has Mars?","web":true}]}`)
	if bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	reqs := b.reqs()
	if len(reqs) != 4 {
		t.Fatalf("%d turns", len(reqs))
	}
	first := reqs[0].Messages
	if !strings.Contains(first[0].Content, "web_search {") || !strings.Contains(first[0].Content, "<call>") || strings.Contains(first[0].Content, "check_page") || strings.Contains(first[0].Content, "no tools") {
		t.Errorf("told:\n%s", first[0].Content)
	}
	for i, r := range reqs { // one window for all of its turns, so its model isn't loaded again
		if r.NeedCtx != reqs[0].NeedCtx || r.Target != "a" || !r.NotHere || r.NeedCtx < jobTalkRoom {
			t.Errorf("turn %d: %+v", i, r)
		}
		if want := map[bool]string{false: "m-a"}[i == 0]; r.Model != want { // and one model: the one that began it
			t.Errorf("turn %d is for %q, want %q", i, r.Model, want)
		}
		for k, m := range r.Messages[:len(r.Messages)-1] {
			if i > 0 && k < len(reqs[i-1].Messages) && m.Content != reqs[i-1].Messages[k].Content {
				t.Errorf("turn %d changed message %d, which its server had read", i, k)
			}
		}
	}
	if said := reqs[1].Messages[3].Content; !strings.HasPrefix(said, "[Chimera: there's no call in that message") {
		t.Errorf("after a call that was only announced: %q", said)
	}
	if said := reqs[2].Messages[4]; said.Role != "assistant" || strings.Contains(said.Content, "nine moons") {
		t.Errorf("what it made up went along: %q", said.Content)
	}
	if got := reqs[2].Messages[5].Content; !strings.HasPrefix(got, handsGave) || !strings.Contains(got, "Web results for") || !strings.Contains(got, "calls (29 left)") {
		t.Errorf("a search gave:\n%s", got)
	}
	if got := reqs[3].Messages[7].Content; !strings.Contains(got, "Phobos") || !strings.Contains(got, "Not read: read_url reads only links") {
		t.Errorf("two pages gave:\n%s", got)
	}
	ts.webSeen = false
	res, _, bad = toolCall(t, ts, "job_results", `{"wait_seconds": 5}`)
	if bad || !strings.Contains(res, "after 1 search and 1 page read") || !strings.Contains(res, "Mars has two moons") || !strings.Contains(res, "\nIt read: http") || !strings.Contains(res, "found on the web") {
		t.Errorf("job_results:\n%s", res)
	}
	if !ts.webSeen || !ts.webNow || !ts.holdsPages() || !ts.webLinks[webKeyOf(page)] && !strings.Contains(fmt.Sprint(ts.webLinks), "article") {
		t.Errorf("the lead's chat: seen %v, now %v, links %v", ts.webSeen, ts.webNow, ts.webLinks)
	}
	if !readTheWeb([]SessionMessage{{Role: "assistant", Rounds: []ToolRound{{Calls: []ToolCall{{Name: "job_results", Result: res, Web: true}}}}}}) {
		t.Error("the chat's next reply doesn't know that it read the web")
	}
}

// Without web a job only has its words, and a chat that's kept off the web keeps its jobs off it.
func TestAJobStaysOffTheWebUnlessItMay(t *testing.T) {
	ts, b := handsBench(t, func(int, submitReq) string { return "Done." }, pc("a", "FX1", j27))
	start := func(jobs string) string {
		res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[`+jobs+`]}`)
		if bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		return res
	}
	start(`{"name":"plain","task":"Write a poem about the sea."}`)
	start(`{"name":"told","task":"Look up who built it on Wikipedia.","web":false}`)
	start(`{"name":"says","task":"Look up who built it on Wikipedia."}`)
	ts.noWeb = true
	res := start(`{"name":"kept","task":"Look up who built it.","web":true}`)
	if !strings.Contains(res, "None of them can look anything up: the person keeps this chat off the web.") {
		t.Errorf("a chat kept off the web: %s", res)
	}
	for i, want := range []bool{false, false, true, false} {
		if got := strings.Contains(b.reqs()[i].Messages[0].Content, "web_search {"); got != want {
			t.Errorf("job %d may search: %v", i+1, got)
		}
	}
	if sys := b.reqs()[0].Messages[0].Content; strings.Contains(sys, "<call>") || !strings.Contains(sys, "what's sent along with it") {
		t.Errorf("a plain job is told:\n%s", sys)
	}
	// Older chats' jobs are told what they always were.
	ts.noWeb, ts.set = false, toolSetPart
	start(`{"name":"older","task":"Look up who built it on Wikipedia.","web":true}`)
	if sys := b.reqs()[4].Messages[0].Content; sys != jobSystem {
		t.Errorf("an older chat's job is told:\n%s", sys)
	}
}

// What a job is shown goes to a model that sees, with room for it, on a computer that passes pictures on.
func TestWhatAJobIsShownGoesToAModelThatSees(t *testing.T) {
	blind, small, old := pc("a", "FX1", j27), canSee(pc("b", "FX0", jPeep, j27)), pc("c", "FX5", jEye)
	eye := canSee(pc("d", "FX4", j27, jEye))
	big := ModelInfo{Name: "lens-70b", ParamsB: 70, CtxMax: 65536, Engine: true, Caps: []string{"completion"}}
	lent := canSee(pc("e", "FX7", big)) // one outside Ollama that doesn't see, or whose Chimera is from before 1.3.5
	ts, b := handsBench(t, func(int, submitReq) string { return "The sign says OPEN." }, blind, small, old, eye, lent)
	os.MkdirAll(filepath.Join(ts.folder, "pics"), 0o755)
	os.WriteFile(filepath.Join(ts.folder, "pics/shop.jpg"), testPicture(t, "jpeg", 640, 480), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "pics/door.png"), testPicture(t, "png", 200, 300), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "notes.txt"), []byte("The shop is Acme's."), 0o644)
	res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"signs","task":"What do the signs say?","show":["pics/shop.jpg"],"files":["notes.txt","pics/door.png"]}]}`)
	if bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	r := b.reqs()[0]
	if r.Target != "d" || r.Model != "eye:9b" || !slices.Equal(r.NeedCaps, []string{"vision"}) {
		t.Errorf("it went to %s's %s (%v)", r.Target, r.Model, r.NeedCaps)
	}
	m := r.Messages[1]
	if m.imageCount() != 2 || !strings.Contains(m.Content, "You're shown 2 pictures, in this order:\n1. `pics/shop.jpg`, a picture, JPEG, 640 × 480") || !strings.Contains(m.Content, "\n2. `pics/door.png`") || !strings.Contains(m.Content, "The shop is Acme's.") {
		t.Errorf("%d pictures with:\n%s", m.imageCount(), m.Content)
	}
	if sys := r.Messages[0].Content; !strings.Contains(sys, "look_at {") || !strings.Contains(sys, "find out rather than guess") {
		t.Errorf("it's told:\n%s", sys)
	}
	for what, c := range map[string][2]string{
		"shown nothing":            {`{"name":"x","task":"Proofread pages 1 to 18 of a book (the PDF is shown to you). Say what's cut off."}`, "its task says that a PDF or a picture goes with it, and none does"},
		"a model that doesn't see": {`{"name":"x","task":"Look","show":["pics/shop.jpg"],"model":"big:27b"}`, "what's in show needs a model that sees"},
		"no such file":             {`{"name":"x","task":"Look","show":["pics/none.jpg"]}`, "none.jpg"},
		"what can't be shown":      {`{"name":"x","task":"Look","show":["notes.txt"]}`, "`notes.txt` can't be shown"},
		"another computer's own":   {`{"name":"x","task":"Look","show":["pics/shop.jpg"],"computer":"FX1"}`, "Those that see now: peep:27b on FX0"},
	} {
		os.WriteFile(filepath.Join(ts.folder, "long.txt"), []byte(strings.Repeat("words ", 4000)), 0o644)
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[`+c[0]+`]}`); !bad || !strings.Contains(res, c[1]) || !strings.HasPrefix(res, "Nothing was started.") {
			t.Errorf("%s: %s", what, res)
		}
	}
	if roster, _, _ := toolCall(t, ts, "start_jobs", `{}`); !strings.Contains(roster, "eye:9b (9B, up to 64K of context, sees pictures") || strings.Contains(strings.Split(roster, "FX5")[1], "eye:9b (9B, up to 64K of context, sees pictures") && !strings.Contains(roster, "FX4") {
		t.Errorf("the list: %s", roster)
	}
	// One outside Ollama that sees can be shown it too.
	big.Caps = []string{"completion", "vision"}
	b.mu.Lock()
	b.ds = []DeviceView{blind, small, old, eye, canSee(pc("e", "FX7", big))}
	n := len(b.got)
	b.mu.Unlock()
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"big","task":"What do the signs say?","model":"lens-70b","show":["pics/shop.jpg"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "its answer", func() bool { return ts.jobs.going() == 0 })
	if r := b.reqs()[n]; r.Target != "e" || r.Model != "lens-70b" || r.Messages[1].imageCount() != 1 {
		t.Errorf("one outside Ollama: to %s's %s with %d pictures", r.Target, r.Model, r.Messages[1].imageCount())
	}
	b.mu.Lock()
	b.ds = []DeviceView{blind, old}
	b.mu.Unlock()
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"Look","show":["pics/shop.jpg"]}]}`); !bad || !strings.Contains(res, "no computer lending now has a model that sees pictures") {
		t.Errorf("with none that sees: %s", res)
	}
}

// A lead that names a model which doesn't see, for a page or a document, wants that model: it gets the words. For a
// picture, which has none, another model on that computer takes it.
func TestANamedModelThatDoesntSeeGetsTheWords(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ts, b := handsBench(t, func(int, submitReq) string { return "Two dates are wrong." }, pc("a", "FX1", j27), canSee(pc("d", "FX4", j27, jEye)))
	os.WriteFile(filepath.Join(ts.folder, "book.html"), []byte("<!doctype html><title>Book</title><h1>Mars</h1><p>Seen in 1877.</p>"), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "a.jpg"), testPicture(t, "jpeg", 640, 480), 0o644)
	for _, c := range []struct{ job, says, to, model, words string }{
		{`{"name":"facts","task":"Check its dates.","model":"big:27b","show":["book.html"]}`,
			"facts: big:27b doesn't see pictures, so it got the words of `book.html` in place of how it looks. To have the looks checked too, show it to a job that names no model.", "", "big:27b", "Seen in 1877."},
		{`{"name":"facts 2","task":"Check its dates.","model":"big:27b","computer":"FX1","show":["book.html"],"files":["book.html"]}`, "facts 2: big:27b doesn't see pictures", "a", "big:27b", "Seen in 1877."},
		{`{"name":"looks","task":"What's wrong with it?","model":"big:27b","computer":"FX4","show":["a.jpg"]}`, "looks: big:27b doesn't see pictures, so the best model on FX4 that does takes it.", "d", "eye:9b", "You're shown 1 picture"},
		{`{"name":"any","task":"What's wrong with it?","computer":"FX4","show":["a.jpg"]}`, "", "d", "eye:9b", "You're shown 1 picture"},
	} {
		n := len(b.reqs())
		res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[`+c.job+`]}`)
		if bad || !strings.Contains(res, c.says) || c.says == "" && strings.Contains(res, "doesn't see") {
			t.Fatalf("%s: %s", c.job, res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		r := b.reqs()[n]
		m := r.Messages[1]
		if c.to != "" && r.Target != c.to || r.Model != c.model || !strings.Contains(m.Content, c.words) || (m.imageCount() > 0) != (c.model == "eye:9b") || strings.Count(m.Content, "The file `book.html`") > 1 {
			t.Errorf("%s: to %s's %s, %d pictures, with:\n%s", c.job, r.Target, r.Model, m.imageCount(), m.Content)
		}
	}
}

// A lead that names a model which sees but holds too little at a time hears just that, and another model gets the job: the
// one on the same computer that has the room, else any. (Dec 25 2026: it was told that the model doesn't see.)
func TestANamedModelThatHoldsTooLittleGivesWay(t *testing.T) {
	small := ModelInfo{Name: "peep:26b", ParamsB: 26, CtxMax: 4096, Caps: []string{"completion", "vision"}}
	other := ModelInfo{Name: "eye:4b", ParamsB: 4, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	both, alone, far := canSee(pc("b", "FX0", small, jEye)), canSee(pc("b", "FX0", small)), canSee(pc("d", "FX4", other))
	for _, c := range []struct {
		ds              []DeviceView
		job, says       string
		target, model   string
		started, sawPic bool
	}{
		{[]DeviceView{both, far}, `"model":"peep:26b","show":["a.jpg"]`, "x: peep:26b holds 4,096 tokens at a time, and this job takes about ", "b", "eye:9b", true, true},
		{[]DeviceView{both, far}, `"model":"peep:26b","computer":"FX0","show":["a.jpg"]`, "with its answer, so the best model on FX0 that has the room takes it.", "b", "eye:9b", true, true},
		{[]DeviceView{alone, far}, `"model":"peep:26b","computer":"FX0","show":["a.jpg"]`, "with its answer, so another that has the room takes it.", "d", "eye:4b", true, true},
		{[]DeviceView{alone}, `"model":"peep:26b","show":["a.jpg"]`, "Those that see now: peep:26b on FX0 (4K of context)", "", "", false, false},
		{[]DeviceView{canSee(pc("b", "FX0", small, j27))}, `"model":"peep:26b","files":["long.txt"]`, "with its answer, so another that has the room takes it.", "b", "big:27b", true, false},
		{[]DeviceView{both, far}, `"model":"eye:9b","show":["a.jpg"]`, "", "b", "eye:9b", true, true},
	} {
		ts, b := handsBench(t, func(int, submitReq) string { return "It's fine." }, c.ds...)
		os.WriteFile(filepath.Join(ts.folder, "a.jpg"), testPicture(t, "jpeg", 640, 480), 0o644)
		os.WriteFile(filepath.Join(ts.folder, "long.txt"), []byte(strings.Repeat("words ", 4000)), 0o644)
		res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"x","task":"What's wrong with it?",`+c.job+`}]}`)
		if bad == c.started || !strings.Contains(res, c.says) || strings.Contains(res, "doesn't see") || c.says == "" && strings.Contains(res, " holds ") {
			t.Errorf("%s: %s", c.job, res)
			continue
		}
		if !c.started {
			continue
		}
		waitFor(t, "its first request", func() bool { return len(b.reqs()) > 0 })
		if r := b.reqs()[0]; r.Target != c.target && r.Target != "" || r.Model != c.model && r.Model != "" || (r.Messages[1].imageCount() > 0) != c.sawPic {
			t.Errorf("%s: to %q's %s with %d pictures", c.job, r.Target, r.Model, r.Messages[1].imageCount())
		}
		ts.jobs.mu.Lock()
		ts.jobs.stopAllLocked("seen enough")
		ts.jobs.mu.Unlock()
	}
	// One that doesn't see is told so, however little it holds, and a job nobody has the room for stays as its lead gave it.
	blind := ModelInfo{Name: "words:7b", ParamsB: 7, CtxMax: 4096, Caps: []string{"completion"}}
	job := func(model string, sees bool) *remoteJob {
		return &remoteJob{Name: "x", Model: model, Computer: "b", ComputerWas: "FX0", sees: sees, need: 9000}
	}
	ds := []DeviceView{canSee(pc("b", "FX0", small, blind))}
	if j := job("words:7b", true); !j.blindOn(ds) || j.roomier(append(ds, far)) != "" {
		t.Error("a model that doesn't see is said to hold too little")
	}
	if j := job("peep:26b", true); j.blindOn(ds) || j.roomier(ds) != "" || j.Model != "peep:26b" || j.Computer != "b" || j.ComputerWas != "FX0" {
		t.Errorf("one that nobody has the room for: %+v", j)
	}
	if _, small := job("eye:4b", true).tooSmall([]DeviceView{canSee(pc("b", "FX0", other))}); small {
		t.Error("one with the room is said to hold too little")
	}
	if j := job("eye:4b", true); j.roomier([]DeviceView{far, canSee(pc("b", "FX0", small, other))}) != "" || j.Model != "eye:4b" {
		t.Errorf("one that has the room is taken from its model: %+v", j)
	}
	// What a lead is told of a computer names one with the room for what has to be seen.
	words := netModelsOf(canSee(pc("b", "FX0", ModelInfo{Name: "big:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion"}}, small, jEye)), nil)
	if !strings.Contains(words, "eye:9b for what has to be seen") || strings.Contains(words, "peep:26b for") {
		t.Error(words)
	}
	if words = netModelsOf(canSee(pc("b", "FX0", j27, small)), nil); !strings.Contains(words, "peep:26b for what has to be seen") {
		t.Error("the only one that sees isn't named:", words)
	}
}

// A model Chimera picked that gives nothing at all gives way to another that could do the job, on its computer first.
func TestAModelThatGivesNothingGivesWayToAnother(t *testing.T) {
	two := canSee(pc("b", "FX0", ModelInfo{Name: "mute:26b", ParamsB: 26, CtxMax: 65536, Caps: []string{"completion", "vision", "thinking"}, ThinkLevels: []string{"off", "on"}}, jEye))
	ts, b := handsBench(t, nil, two)
	b.say = func(r submitReq, _ int) genEvent {
		if r.Model == "mute:26b" {
			return genEvent{Type: "done"}
		}
		return genEvent{Type: "done", Content: "The sign says OPEN.", Tokens: 9}
	}
	os.WriteFile(filepath.Join(ts.folder, "a.jpg"), testPicture(t, "jpeg", 640, 480), 0o644)
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"sign","task":"What does the sign say?","show":["a.jpg"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	res, _, _ := toolCall(t, ts, "job_results", `{}`)
	if n := len(b.reqs()); n != 2 || b.reqs()[1].Model != "eye:9b" || !strings.Contains(res, "sign: done by m-b on FX0") || !strings.Contains(res, "on the way, mute:26b on FX0 answered with nothing") {
		t.Errorf("%d requests: %s", n, res)
	}
	// The one the lead named isn't changed for another.
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"named","model":"mute:26b","task":"What does the sign say?","show":["a.jpg"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "its end", func() bool { return ts.jobs.going() == 0 })
	for _, r := range b.reqs()[2:] {
		if r.Model != "mute:26b" {
			t.Errorf("it went to %s", r.Model)
		}
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "named: not done: FX0 answered with nothing") {
		t.Errorf("%s", res)
	}
}

// From set 15 on a job thinks as little as its model can unless it asks for more; an older chat's thinks as it did.
func TestAJobThinksOnlyWhenItAsks(t *testing.T) {
	ts, b := handsBench(t, func(int, submitReq) string { return "Done." }, pc("a", "FX1", ModelInfo{Name: "deep:27b", ParamsB: 27, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high"}))
	for _, c := range []struct {
		set         int
		think, want string
	}{{toolSetHands, "", "off"}, {toolSetHands, `, "think": "high"`, "high"}, {toolSetHands, `, "think": "off"`, "off"}, {toolSetPart, "", ""}} {
		ts.set = c.set
		n := len(b.reqs())
		if res, _, bad := toolCall(t, ts, "start_jobs", fmt.Sprintf(`{"jobs":[{"name":"n%d","task":"Say done."%s}]}`, n, c.think)); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		if got := b.reqs()[n].Think; got != c.want {
			t.Errorf("set %d%s: think %q, want %q", c.set, c.think, got, c.want)
		}
	}
	for set, want := range map[int]string{toolSetHands: "thinking off/low/high, off unless a job asks", toolSetPart: "thinking off/low/high, high unless a job asks"} {
		if ts.set = set; !strings.Contains(ts.roster(jobLenders(ts.app), ts.app.jobPaceOf()), want) {
			t.Errorf("set %d's list lacks %q: %s", set, want, ts.roster(jobLenders(ts.app), ts.app.jobPaceOf()))
		}
	}
}

// A closer look a job asks for comes back to it as a picture.
func TestAJobLooksCloser(t *testing.T) {
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		if turn == 0 {
			return jobCall("look_at", `{"path": "a.jpg", "part": [500, 0, 1000, 500]}`)
		}
		return "It says OPEN."
	}, canSee(pc("d", "FX4", jEye)))
	os.WriteFile(filepath.Join(ts.folder, "a.jpg"), testPicture(t, "jpeg", 1600, 1200), 0o644)
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"sign","task":"What does the sign say?","show":["a.jpg"]}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	got := b.reqs()[1].Messages
	if last := got[len(got)-1]; last.imageCount() != 1 || !strings.Contains(last.Content, "Above is a part of `a.jpg`") {
		t.Errorf("%d pictures with %q", last.imageCount(), last.Content)
	}
	if got[1].imageCount() != 1 {
		t.Error("what it was shown first is gone")
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "after 1 closer look") {
		t.Errorf("%s", res)
	}
}

// A page a job is shown goes as it looks on a computer and on a phone, with what Chimera found, and its model can use it.
func TestAJobSeesAPageAndUsesIt(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		if turn == 0 {
			return "I'll press it.\n" + jobCall("check_page", `{"path": "game.html", "screen": "phone", "steps": ["click Start", "read document.title"]}`)
		}
		return "Start breaks the game: go is not defined."
	}, canSee(pc("d", "FX4", jEye)))
	os.WriteFile(filepath.Join(ts.folder, "game.html"), []byte(`<!doctype html><html><head><title>Blocks</title><meta name="viewport" content="width=device-width"></head><body style="background:#246;color:#fff"><h1>Blocks</h1><button onclick="document.title='pressed'; document.body.style.background='#a22'; go()">Start</button><script>const a = 1</script></body></html>`), 0o644)
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"play","task":"Play this game for a minute. What's wrong with it?","show":["game.html"],"files":["game.html"]}]}`); bad {
		t.Fatal(res)
	}
	for end := time.Now().Add(40 * time.Second); ts.jobs.going() > 0 && time.Now().Before(end); { // three hidden Chromes, one after the other
		time.Sleep(20 * time.Millisecond)
	}
	reqs := b.reqs()
	if len(reqs) != 2 {
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		t.Fatalf("%d turns: %s", len(reqs), res)
	}
	m := reqs[0].Messages[1]
	for _, want := range []string{"1. `game.html` as it looks on a computer's screen\n2. `game.html` as it looks on a phone's", "What Chimera found as it opened `game.html` on a phone's (picture 2):", "onclick="} {
		if !strings.Contains(m.Content, want) {
			t.Errorf("it isn't told %q:\n%s", want, m.Content)
		}
	}
	if sys := reqs[0].Messages[0].Content; m.imageCount() != 2 || !strings.Contains(sys, "check_page {") || strings.Contains(sys, "web_search {") || !strings.Contains(sys, `"arguments": {"path": "index.html", "screen": "phone"`) {
		t.Errorf("%d pictures, told:\n%s", m.imageCount(), sys)
	}
	if got := reqs[1].Messages[3]; !strings.Contains(got.Content, "go is not defined") || !strings.Contains(got.Content, "pressed") || got.imageCount() != 1 {
		t.Errorf("using it gave %d pictures and:\n%s", got.imageCount(), got.Content)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "after 1 try on a page") {
		t.Errorf("%s", res)
	}
	// One that writes the page has no use for it: its page is walked through here.
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"more","task":"Write a second level like it.","files":["game.html"],"save_as":"two.html"}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "its first request", func() bool { return len(b.reqs()) > 2 })
	if sys := b.reqs()[2].Messages[0].Content; strings.Contains(sys, "<call>") {
		t.Errorf("a job that writes a page is told of tools:\n%s", sys)
	}
	ts.jobs.mu.Lock()
	ts.jobs.stopAllLocked("the test is over")
	ts.jobs.mu.Unlock()
}

// A job that has to check a page or a script, and answers without having used it, is told to, once. What it said before
// goes back with what that showed.
func TestAJobThatOnlyLookedIsToldToUseIt(t *testing.T) {
	py := pythonForSandbox(t)
	ts, b := handsBench(t, nil, pc("a", "FX1", j27))
	ts.app.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3"}
	os.WriteFile(filepath.Join(ts.folder, "tools.py"), []byte("def half(n):\n    return n // 2\n"), 0o644)
	os.WriteFile(filepath.Join(ts.folder, "game.html"), []byte("<!doctype html><title>Blocks</title><button>Start</button>"), 0o644)
	run := jobCall("run_script", `{"code": "import tools\nprint(tools.half(3))"}`)
	for name, c := range map[string]struct {
		task, file string
		says       []string // turn by turn
		told       string   // what it's told after its first answer
		back       []string // what the lead gets
	}{
		"looked, then used": {"half() must give the half of any number. Is it right?", "tools.py", []string{"Its name is a good one.", run, "half(3) gives 1, not 1.5."},
			"[Chimera: you've only looked at `tools.py` so far", []string{"Its name is a good one.\n\nThen it used `tools.py` itself:\n\nhalf(3) gives 1, not 1.5.", "after 1 script run"}},
		"nothing to use":    {"Is it right?", "tools.py", []string{"It's right.", "Nothing to try."}, "import tools as it", []string{"It's right.\n"}},
		"used at once":      {"Is it right?", "tools.py", []string{run, "It cuts the rest off."}, "", []string{"It cuts the rest off.\n"}},
		"a page to be used": {"Play this game. What's wrong with it?", "game.html", []string{"The button is grey.", "Nothing to try."}, "press its keys, click its buttons", []string{"The button is grey.\n"}},
		"a page's looks":    {"Which color goes best with its grey?", "game.html", []string{"Orange."}, "", []string{"Orange.\n"}},
	} {
		n := len(b.reqs())
		b.mu.Lock()
		b.say = func(r submitReq, _ int) genEvent {
			turn := (len(r.Messages) - 2) / 2
			return genEvent{Type: "done", Content: c.says[min(turn, len(c.says)-1)], Tokens: 9}
		}
		b.mu.Unlock()
		if res, _, bad := toolCall(t, ts, "start_jobs", fmt.Sprintf(`{"jobs":[{"name":%q,"task":%q,"files":[%q]}]}`, name, c.task, c.file)); bad {
			t.Fatal(res)
		}
		waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
		reqs := b.reqs()[n:]
		if len(reqs) != len(c.says) {
			t.Errorf("%s: %d turns", name, len(reqs))
			continue
		}
		told := ""
		if m := reqs[len(reqs)-1].Messages; len(m) > 3 {
			told = m[3].Content
		}
		if c.told != "" && !strings.Contains(told, c.told) || c.told == "" && strings.Contains(told, "only looked") {
			t.Errorf("%s: it's told %q", name, told)
		}
		res, _, _ := toolCall(t, ts, "job_results", fmt.Sprintf(`{"names":[%q]}`, name))
		for _, want := range c.back {
			if !strings.Contains(res, want) || strings.Contains(res, "othing to try") {
				t.Errorf("%s: %q isn't in:\n%s", name, want, res)
			}
		}
	}
}

// A job that's given a script runs it with input of its own, in a copy of the folder that's gone after.
func TestAJobTriesAScriptOut(t *testing.T) {
	py := pythonForSandbox(t)
	var temp string
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		if turn == 0 {
			return "I'll try it.\n<call>{\"name\": \"run_script\", \"arguments\": {\"code\": \"import tools\nopen('left.txt','w').write('x')\nprint('it gives', tools.half(3))\"}}</call>"
		}
		return "half(3) gives 1, not 1.5: it cuts the rest off."
	}, pc("a", "FX1", j27))
	ts.app.tools.ext["python"] = ToolInfo{ID: "python", Have: true, Path: py, Version: "Python 3"}
	os.WriteFile(filepath.Join(ts.folder, "tools.py"), []byte("def half(n):\n    return n // 2\n"), 0o644)
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"check","task":"half() must give the half of any number. Is it right?","files":["tools.py"]}]}`); bad {
		t.Fatal(res)
	}
	ts.jobs.mu.Lock()
	hands := ts.jobs.jobs[0].hands
	ts.jobs.mu.Unlock()
	waitFor(t, "the answer", func() bool { return ts.jobs.going() == 0 })
	reqs := b.reqs()
	if len(reqs) != 2 {
		res, _, _ := toolCall(t, ts, "job_results", `{}`)
		t.Fatalf("%d turns: %s", len(reqs), res)
	}
	got := reqs[1].Messages[3].Content
	if !strings.Contains(got, "it gives 1") {
		t.Errorf("the script gave:\n%s", got)
	}
	if temp = hands.ts.folder; temp == ts.folder {
		t.Error("it ran in the chat's own folder")
	}
	waitFor(t, "its copy to go", func() bool { _, err := os.Stat(temp); return os.IsNotExist(err) })
	left, _ := os.ReadDir(ts.folder)
	if len(left) != 1 {
		t.Errorf("it left %v in the chat's folder", left)
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "after 1 script run") || !strings.Contains(res, "half(3) gives 1") {
		t.Errorf("%s", res)
	}
}

// A job makes so many calls and no more, and is asked for its answer then.
func TestAJobsCallsEnd(t *testing.T) {
	w := newWebStandIns(t)
	_ = w
	ts, b := handsBench(t, func(turn int, r submitReq) string {
		return "Still looking. " + strings.Repeat(jobCall("look_up", `{"names": []}`)+"\n", 1) + strings.Repeat(jobCall("read_url", `{"url": "http://192.168.0.1/"}`)+"\n", 9)
	}, pc("a", "FX1", j27))
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"endless","task":"Search the web for it.","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
	reqs := b.reqs()
	if want := jobCallsMost/jobCallsAtOnce + 1 + jobLateMost; len(reqs) != want {
		t.Fatalf("%d turns, want %d", len(reqs), want)
	}
	if got := reqs[1].Messages[3].Content; !strings.Contains(got, "4 calls were left undone") {
		t.Errorf("ten calls at once:\n%s", got)
	}
	last := reqs[len(reqs)-1-jobLateMost].Messages
	if !strings.HasSuffix(last[len(last)-1].Content, jobNoMoreCalls) {
		t.Errorf("the last results end %q", last[len(last)-1].Content[max(0, len(last[len(last)-1].Content)-200):])
	}
	if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, "Still looking.") || strings.Contains(res, "<call>") {
		t.Errorf("its answer:\n%s", res)
	}
}

// One that asks for more after its last call, with nothing written yet, is told to write: what it found isn't lost for
// it. One that has written its answer beside such a call has given it.
func TestAJobThatAsksForMoreThanItHasIsToldToWrite(t *testing.T) {
	newWebStandIns(t)
	many := strings.Repeat(jobCall("read_url", `{"url": "http://192.168.0.1/"}`)+"\n", jobCallsAtOnce)
	chapter := "The chapter, from what was found. " + strings.Repeat("A line of it that says something. ", 12)
	for name, c := range map[string]struct {
		late  func(n int) string // what it says once there are no calls left, the nth time
		turns int                // after its last call
		want  string
	}{
		"it writes once told":       {func(n int) string { return map[bool]string{true: many, false: chapter}[n == 1] }, 2, "from what was found"},
		"it writes the second time": {func(n int) string { return map[bool]string{true: "One more look. " + many, false: chapter}[n < 3] }, 3, "from what was found"},
		"it had written it already": {func(n int) string { return chapter + "\n" + many }, 1, "from what was found"},
		"it wrote it straight away": {func(n int) string { return chapter }, 1, "from what was found"},
		"it goes on after its call": {func(n int) string { return chapter + "\n" + many + "\nAll of these pages say the same." }, 1, "from what was found"},
	} {
		left := jobCallsMost / jobCallsAtOnce
		ts, b := handsBench(t, func(turn int, r submitReq) string {
			if turn < left {
				return many
			}
			return c.late(turn - left + 1)
		}, pc("a", "FX1", j27))
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"chapter","task":"Write the chapter from what the web says.","web":true}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		reqs := b.reqs()
		if len(reqs) != left+c.turns {
			t.Errorf("%s: %d turns after its last call, want %d", name, len(reqs)-left, c.turns)
		}
		if c.turns > 1 {
			if m := reqs[left+1].Messages; m[len(m)-1].Content != jobNoneLeft || m[len(m)-1].Role != "user" || !strings.Contains(m[len(m)-2].Content, "<call>") {
				t.Errorf("%s: it was told %q", name, m[len(m)-1].Content)
			}
		}
		if res, _, _ := toolCall(t, ts, "job_results", `{}`); !strings.Contains(res, c.want) || strings.Contains(res, "<call>") {
			t.Errorf("%s: its answer:\n%s", name, res)
		}
	}
}

// Once its window fills, what old calls gave is cut down, its own words and the newest results stay.
func TestAJobsTalkIsCutToItsWindow(t *testing.T) {
	long := handsGave + strings.Repeat("page words ", 2000)
	pic := &pictureData{"aGk="}
	call := func(n int) []ChatMessage {
		return []ChatMessage{{Role: "assistant", Content: fmt.Sprintf("noted: %d. call %d", 1980+n, n)}, {Role: "user", Content: long}}
	}
	msgs := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "the job", Images: pic}}
	for n := range 6 {
		msgs = append(msgs, call(n)...)
	}
	msgs[3].Images = pic
	size := talkTokens
	whole := func(ms []ChatMessage) (s string) { // which results are whole, a letter each
		for i := 3; i < len(ms); i += 2 {
			switch {
			case ms[i].Content == msgs[min(i, len(msgs)-1)].Content:
				s += "w"
			case len(ms[i].Content) < jobKeptWords+200 && ms[i].Images == nil:
				s += "c"
			default:
				s += "?"
			}
		}
		return s
	}
	all := size(msgs)
	if got := talkFits(msgs, all); whole(got) != "wwwwww" || size(got) != all {
		t.Error("what fits was cut")
	}
	// A little too long: room is made for the next results too, so that what its model has read stays as it was.
	got := talkFits(msgs, all-500)
	if whole(got) != "cccwww" || size(got) > (all-500)*5/8 || got[1].Images == nil || got[4].Content != msgs[4].Content || msgs[3].Content != long || msgs[3].Images == nil {
		t.Errorf("a little too long: %s, %d of %d", whole(got), size(got), all)
	}
	for n := range 2 {
		more := append(slices.Clone(got), call(6+n)...)
		next := talkFits(more, all-500)
		if len(next) != len(more) || !slices.Equal(next[:len(got)], got) {
			t.Errorf("%d results later it was cut again: %s", n+1, whole(next))
		}
		got = next
	}
	if got = talkFits(msgs, 10); whole(got) != "cccccw" {
		t.Errorf("far too long: %s", whole(got))
	}
}

// pagesAsked is how many times a job's model has asked for a page so far.
func pagesAsked(r submitReq) (n int) {
	for _, m := range r.Messages {
		if m.Role == "assistant" && strings.Contains(m.Content, "read_url") {
			n++
		}
	}
	return n
}

// A page that's read once the window is nearly full comes as long as the first did: older ones make way for it.
func TestAJobsNewResultsHaveRoom(t *testing.T) {
	w := newWebStandIns(t)
	m := j27
	m.CtxMax = 32_768
	writes := 0
	ts, b := handsBench(t, func(_ int, r submitReq) string {
		if strings.HasPrefix(r.Messages[len(r.Messages)-1].Content, "[Chimera: what came of your calls is ready") {
			writes++
			return "Noted: they go on."
		}
		if turn := pagesAsked(r); turn < 5 {
			return fmt.Sprintf("Noted: part %d. ", turn) + jobCall("read_url", fmt.Sprintf(`{"url": %q, "start": %d}`, w.site.URL+"/long", turn*20_000))
		}
		return "Read, all of it."
	}, pc("a", "FX1", m))
	ts.webLinks = map[string]bool{webKeyOf(w.site.URL + "/long"): true} // its lead had found it
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"reader","task":"Read `+w.site.URL+`/long to its end.","web":true}]}`); bad {
		t.Fatal(res)
	}
	waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
	reqs := slices.DeleteFunc(b.reqs(), func(r submitReq) bool { // but for the turns it wrote down what was to go in
		return strings.HasPrefix(r.Messages[len(r.Messages)-1].Content, "[Chimera: what came of your calls is ready")
	})
	if len(reqs) != 6 || writes < 1 || writes > 3 {
		t.Fatalf("%d turns, and %d to write down what goes", len(reqs), writes)
	}
	var long []int
	for i, r := range reqs[1:] {
		got := r.Messages[len(r.Messages)-1].Content
		long = append(long, len(got))
		if len(got) < 12_000 || talkTokens(r.Messages) > r.NeedCtx-jobRoomLeast+200 {
			t.Errorf("page %d came as %d characters, in %d tokens of %d", i+1, len(got), talkTokens(r.Messages), r.NeedCtx)
		}
	}
	if m := reqs[5].Messages; !strings.HasSuffix(m[len(m)-1].Content, takenOut(m)) || takenOut(m) == "" || strings.Contains(reqs[1].Messages[3].Content, "only how they begin") {
		t.Errorf("it isn't told what's gone: %.300q", m[len(m)-1].Content[len(m[len(m)-1].Content)-300:])
	}
	if last := reqs[5].Messages; !strings.Contains(last[3].Content, "taken out to make room") || !strings.Contains(last[2].Content, "Noted: part 0.") {
		t.Errorf("the pages came as %v, and the first one stayed: %.200s", long, last[3].Content)
	}
}

// How much a job's window holds goes by what its model counts: more pages when they take fewer tokens than Chimera counts,
// fewer when they take more.
func TestAJobsWindowGoesByItsModelsCount(t *testing.T) {
	w := newWebStandIns(t)
	m := j27
	m.CtxMax = 32_768
	whole := map[float64]int{}
	for _, real := range []float64{0, 0.65, 1.3} { // 0: it doesn't say
		ts, b := handsBench(t, func(_ int, r submitReq) string {
			if strings.HasPrefix(r.Messages[len(r.Messages)-1].Content, "[Chimera: what came of your calls is ready") {
				return "Noted: they go on."
			}
			if turn := pagesAsked(r); turn < 8 {
				return jobCall("read_url", fmt.Sprintf(`{"url": %q, "start": %d}`, w.site.URL+"/long", turn*20_000))
			}
			return "Read, all of it."
		}, pc("a", "FX1", m))
		say := b.say
		b.say = func(r submitReq, n int) genEvent {
			ev := say(r, n)
			ev.PromptTokens = int(real * float64(talkTokens(r.Messages)))
			return ev
		}
		ts.webLinks = map[string]bool{webKeyOf(w.site.URL + "/long"): true}
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"reader","task":"Read `+w.site.URL+`/long to its end.","web":true}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		for i, r := range b.reqs() {
			n := 0
			for _, m := range r.Messages[2:] {
				if m.Role == "user" && !strings.Contains(m.Content, jobTakenOut) {
					n++
				}
			}
			whole[real] = max(whole[real], n)
			if took := max(real, 0.6) * float64(talkTokens(r.Messages)); took > float64(r.NeedCtx-jobRoomLeast)+400 {
				t.Errorf("at %.2f, turn %d takes %.0f tokens of %d", real, i, took, r.NeedCtx)
			}
		}
	}
	if !(whole[0.65] > whole[0] && whole[0] >= whole[1.3] && whole[1.3] > 0) {
		t.Errorf("whole pages at once, by how many tokens they really take: %v", whole)
	}
}

// A model outside Ollama has its whole window as it is, so its job may use more of it.
func TestAJobsWindow(t *testing.T) {
	newWebStandIns(t)
	engine, small := j27, j27
	engine.Engine, engine.CtxMax = true, 262_144
	small.Engine, small.CtxMax = true, 65_536
	plain := j27
	plain.CtxMax = 262_144
	need := func(m ModelInfo, web string) int {
		ts, b := handsBench(t, func(turn int, r submitReq) string { return "Done, all of it." }, pc("a", "FX1", m))
		if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"window","task":"Say what it is."`+web+`}]}`); bad {
			t.Fatal(res)
		}
		waitFor(t, "the end", func() bool { return ts.jobs.going() == 0 })
		if got := b.reqs()[0].Answer; got != jobRoom { // of which so much is for this turn's answer (engine_places.go)
			t.Errorf("room for %d tokens of an answer", got)
		}
		return b.reqs()[0].NeedCtx
	}
	web := `,"web":true`
	without, with, wide, all := need(plain, ""), need(plain, web), need(engine, web), need(small, web)
	if d := with - without; d < jobTalkRoom || d > jobTalkRoom+2000 { // and what it's told of its tools
		t.Errorf("a model in Ollama is asked for %d, %d with the web", without, with)
	}
	if wide-with != jobTalkRoomEngine-jobTalkRoom || all != 65_536 {
		t.Errorf("one outside it for %d and %d", wide, all)
	}
}

// A task that says its model is shown something, against one that only speaks of pictures.
func TestATaskThatSaysItsShown(t *testing.T) {
	for task, want := range map[string]bool{
		"The PDF is shown to you. What's cut off?":                             true,
		"You are shown 18 pages of a book: say what's cut off.":                true,
		"You’re shown a screenshot of the shop.":                               true,
		"Look at the attached pictures and say which one is the shop.":         true,
		"What's wrong with the layout? The PDF is attached.":                   true,
		"Go through the page images. They are attached to this job.":           true,
		"Make a page where the pictures are shown in a grid.":                  false,
		"Write the script: the image is attached to the header.":               false,
		"Write a story in which you are shown around a castle by its ghost.":   false,
		"Check the facts of the chapter below. No notes are attached.":         false,
		"Write the page about the attached garage and its picture of the sea.": true, // it only costs the lead a call
	} {
		if got := saysItsShown(task); got != want {
			t.Errorf("%q: %v", task, got)
		}
	}
}

// A file that goes elsewhere while a job waits for its computer is shown from there, one in a folder that moves too. A job
// that has seen its pictures, or is over, keeps its list, and a name that only begins the same isn't it.
func TestWhatAWaitingJobIsShownMayMove(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	for _, f := range []string{"book.pdf", "book.pdf.png", "Out/a.png", "Out/in/b.png", "other.png"} {
		b.put(chat+f, f)
	}
	sights := func(rels ...string) (out []jobSight) {
		for _, r := range rels {
			out = append(out, jobSight{rel: r, kind: "picture"})
		}
		return out
	}
	waits, begun, over := &remoteJob{state: "waiting", sights: sights("Book.pdf", "book.pdf.png", "out/a.png", "Out/in/b.png", "other.png")},
		&remoteJob{state: "running", ready: true, sights: sights("book.pdf")}, &remoteJob{state: "done", sights: sights("book.pdf")}
	b.ts.jobs = &engineJobs{jobs: []*remoteJob{waits, begun, over}}
	if res, _, bad, _ := b.organize(`[{"do": "move", "path": "book.pdf", "to": "review/"}, {"do": "move", "path": "Out", "to": "review/Pages"}]`); bad {
		t.Fatal(res)
	}
	names := func(j *remoteJob) string {
		var out []string
		for _, s := range j.sights {
			out = append(out, s.rel)
		}
		return strings.Join(out, ", ")
	}
	if got := names(waits); got != "review/book.pdf, book.pdf.png, review/Pages/a.png, review/Pages/in/b.png, other.png" {
		t.Errorf("one that waits: %s", got)
	}
	if names(begun) != "book.pdf" || names(over) != "book.pdf" {
		t.Errorf("one that has begun: %s, one that's over: %s", names(begun), names(over))
	}
	(*engineJobs)(nil).moved("a", "b") // a reply that hands out none
}

// A job's thinking on a model that hasn't the level it asks for.
func TestTheNearestThinking(t *testing.T) {
	for _, c := range []struct{ levels, ask, want string }{
		{"off on", "low", "off"}, {"off on", "minimal", "off"}, {"off on", "medium", ""}, {"off on", "max", ""}, {"off on", "on", ""}, {"off on", "off", "off"},
		{"off low high", "medium", "low"}, {"off low high", "max", "high"}, {"low medium high", "off", "low"}, {"off high", "low", "off"}, {"on", "low", ""}, {"off on", "lots", ""},
	} {
		if got := thinkNearest(strings.Fields(c.levels), c.ask); got != c.want {
			t.Errorf("%s of %s: %q, want %q", c.ask, c.levels, got, c.want)
		}
	}
}
