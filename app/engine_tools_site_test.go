package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Set 12 (Dec 22 2026) is set 11's sixteen, the same bytes but for start_jobs' (whole pieces, handed over
// early; a job's page comes back walked through) and edit_file's (several changes at once), and check_site
// after them; its note counts the seventeen in words no older note holds. New chats get it.
func TestToolSetTwelve(t *testing.T) {
	if toolSetVersion != toolSetSite || toolDefTokens != toolDefTokensFor(toolSetSite) || !seeingSet(toolSetSite) ||
		!slices.Equal(toolSetNames[toolSetSite], append(slices.Clone(toolSetNames[toolSetSteps]), "check_site")) {
		t.Fatalf("new chats: set %d", toolSetVersion)
	}
	type schema struct {
		Description string            `json:"description"`
		Properties  map[string]schema `json:"properties"`
		Required    []string          `json:"required"`
		Items       *schema           `json:"items"`
	}
	lines := func(b json.RawMessage) []string { return strings.Split(string(b), "\n") }
	for _, sees := range []bool{false, true} {
		eleven, twelve := lines(toolDefsOf(toolSetSteps, sees)), lines(toolDefsOf(toolSetSite, sees))
		if len(twelve) != len(eleven)+1 {
			t.Fatalf("set 12 has %d lines, set 11 %d", len(twelve), len(eleven))
		}
		for i := range eleven[:len(eleven)-1] {
			changed := strings.Contains(eleven[i], `"name":"start_jobs"`) || strings.Contains(eleven[i], `"name":"edit_file"`) || strings.Contains(eleven[i], `"name":"check_page"`) || strings.Contains(eleven[i], `"name":"make_assets"`)
			if (strings.TrimSuffix(eleven[i], ",") == strings.TrimSuffix(twelve[i], ",")) == changed {
				t.Errorf("line %d (sees %v): set 12 should differ from set 11 only in start_jobs', edit_file's, check_page's and make_assets': %.80s", i, sees, twelve[i])
			}
		}
		var defs []struct {
			Function struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Parameters  schema `json:"parameters"`
			} `json:"function"`
		}
		if err := json.Unmarshal(toolDefsOf(toolSetSite, sees), &defs); err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, d := range defs {
			names = append(names, d.Function.Name)
			p := d.Function.Parameters
			switch d.Function.Name {
			case "edit_file":
				one := p.Properties["edits"].Items
				if !slices.Equal(p.Required, []string{"path"}) || one == nil || !slices.Equal(one.Required, []string{"old_string", "new_string"}) || len(one.Properties) != 3 || p.Properties["old_string"].Description == "" {
					t.Errorf("edit_file: %+v", p)
				}
			case "start_jobs":
				if !strings.Contains(d.Function.Description, "its writer fixes what's wrong with it") || !strings.Contains(d.Function.Description, "Start them as soon as what they have to fit is written down") || p.Properties["jobs"].Items.Properties["think"].Description == "" {
					t.Errorf("start_jobs: %s", d.Function.Description)
				}
			case "check_page":
				if len(p.Properties) != map[bool]int{false: 8, true: 7}[sees] || p.Properties["read_code"].Description == "" || p.Properties["steps"].Items == nil || !slices.Equal(p.Required, []string{"path"}) {
					t.Errorf("check_page (sees %v): %d properties, %+v", sees, len(p.Properties), p)
				}
			case "check_site":
				if p.Properties["paths"].Items == nil || p.Properties["proofread"].Description == "" || len(p.Required) != 0 {
					t.Errorf("check_site: %+v", p)
				}
			}
		}
		if !slices.Equal(names, toolSetNames[toolSetSite]) || len(names) != 17 {
			t.Errorf("set 12 offers %v", names)
		}
	}
	s := EngineSpec{Name: "Fake Flash"}
	skills := []string{"- platformer: a side view platform game"}
	for _, sees := range []bool{false, true} {
		note, old := s.modelNoteSees(toolSetSite, sees, skills, "notes"), s.modelNoteSees(toolSetSteps, sees, skills, "notes")
		if toolSetOfNote(note) != toolSetSite || toolSetOfNote(old) != toolSetSteps || noteSees(note) != sees || !strings.Contains(note, toolsSentenceSite+": list_files") || strings.Contains(old, toolsSentenceSite) {
			t.Errorf("set 12's note (sees %v) reads as set %d", sees, toolSetOfNote(note))
		}
		for _, w := range []string{"make_assets has Chimera make pictures for a page", "check_site walks through every page", "check_site has a site's words read through there for what doesn't agree, and check_page the code of a game or a tool", "its writer fixes what's wrong with it", "Several changes to one file go in one call", "hand over whole pieces that can be made alone", "Jobs still going when your reply ends go on"} {
			if !strings.Contains(note, w) || strings.Contains(old, w) && !strings.HasPrefix(w, "Jobs still") {
				t.Errorf("%q in set 12's note alone (sees %v):\n%s", w, sees, note)
			}
		}
	}
	if (EngineSpec{Name: "Fake Flash"}).modelNote() != s.modelNoteWith(toolSetSite, nil, "") {
		t.Error("a new chat's note isn't set 12's")
	}
	sha := func(b string) string { x := sha256.Sum256([]byte(b)); return hex.EncodeToString(x[:]) }
	for name, c := range map[string][2]string{
		"definitions":        {sha(string(toolDefsFor(toolSetSite))), "3ce8ea5887ee5a8c91667eb253680257bf3380a6bd76bb1a7d71bedbcd10991a"},
		"seeing definitions": {sha(string(toolDefsOf(toolSetSite, true))), "532610f3d0ed574d3811ae178a125e22bbb6dd254afc32e94e14c071714d6b0b"},
		"note":               {sha(s.modelNoteWith(toolSetSite, skills, "notes")), "72bd7d8b00a935718d75e8065fc05d6d6c082ad786b66b5e4eadfd5a25607818"},
		"seeing note":        {sha(s.modelNoteSees(toolSetSite, true, skills, "notes")), "8593f6f62119d7779268a6417f361a9f2823e9368b39e5414ef8ffa4be240383"},
	} {
		if c[0] != c[1] {
			t.Errorf("set 12's %s changed: %s", name, c[0])
		}
	}
}

// edit_file makes several changes to a file in one call from set 12 on: in order, each found in what the one
// before left, written once, with the ones that don't fit named. The sets before read one change, as they did.
func TestEditFileMakesSeveralChanges(t *testing.T) {
	bench := func(set int, body string) (*toolSet, func() string) {
		ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: t.TempDir(), set: set}
		p := filepath.Join(ts.folder, "a.css")
		os.WriteFile(p, []byte(body), 0o644)
		return ts, func() string { b, _ := os.ReadFile(p); return string(b) }
	}
	const css = ".a { color: red; }\n.b { color: red; }\n.c { top: 0 }\n"
	ts, now := bench(toolSetSite, css)
	res, shown, bad := toolCall(t, ts, "edit_file", `{"path":"a.css","edits":[{"old_string":".a { color: red; }","new_string":".a { color: blue; }"},{"old_string":"color: blue","new_string":"color: navy"},{"old_string":".d","new_string":".e"},{"old_string":"color: ","new_string":"background: ","replace_all":true}]}`)
	if want := ".a { background: navy; }\n.b { background: red; }\n.c { top: 0 }\n"; bad || now() != want || shown != "Changed `a.css` (3 of 4 changes)" || !strings.Contains(res, "3 of 4 changes made, in 4 places") || !strings.Contains(res, "Not made: edit 3: its old_string isn't there") {
		t.Fatalf("(%s) %s\n%s", shown, res, now())
	}
	if kept, _ := filepath.Glob(filepath.Join(ts.app.dataDir, "write-history", "*", "*")); len(kept) != 1 {
		t.Errorf("one version kept for the call, not %v", kept)
	}
	if ts.wrote["a.css"] != bytesSum([]byte(now())) {
		t.Error("the file isn't known as the model's own")
	}
	// One beside the list goes first; a list written as a string is read; an edit found twice says where.
	ts, now = bench(toolSetSite, css)
	res, _, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","old_string":".c { top: 0 }","new_string":".c { top: 1px }","edits":"[{\"old_string\":\"color: red\",\"new_string\":\"color: tan\"},{\"old_string\":\"top: 1px\",\"new_string\":\"top: 2px\"}]"}`)
	if bad || !strings.Contains(now(), "top: 2px") || strings.Contains(now(), "tan") || !strings.Contains(res, "edit 2: its old_string is there 2 times (at lines 1, 2)") {
		t.Fatalf("%s\n%s", res, now())
	}
	// None fits: nothing changes, and it says so.
	ts, now = bench(toolSetSite, css)
	if res, _, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","edits":[{"old_string":"nope","new_string":"x"}]}`); !bad || now() != css || !strings.Contains(res, "wasn't changed") {
		t.Fatalf("%v %s", bad, res)
	}
	if res, _, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","edits":{"old_string":"nope"}}`); !bad || !strings.Contains(res, "Give a list like") {
		t.Fatalf("%v %s", bad, res)
	}
	// A Windows file keeps its line ends.
	ts, now = bench(toolSetSite, "one\r\ntwo\r\nthree\r\n")
	if res, _, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","edits":[{"old_string":"one\ntwo","new_string":"1\n2"},{"old_string":"three","new_string":"3"}]}`); bad || now() != "1\r\n2\r\n3\r\n" {
		t.Fatalf("%s %q", res, now())
	}
	// Set 11 has no edits: it goes by old_string alone, and one change at a time works as before in both.
	ts, now = bench(toolSetSteps, css)
	if res, _, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","edits":[{"old_string":".c","new_string":".d"}]}`); !bad || now() != css || !strings.Contains(res, "old_string") {
		t.Fatalf("%v %s", bad, res)
	}
	for _, set := range []int{toolSetSteps, toolSetSite} {
		ts, now = bench(set, css)
		if res, shown, bad = toolCall(t, ts, "edit_file", `{"path":"a.css","old_string":".c","new_string":".d"}`); bad || !strings.Contains(now(), ".d { top") || shown != "Changed `a.css` (1 place)" {
			t.Fatalf("set %d: (%s) %s", set, shown, res)
		}
	}
}

// walkBench stands in for the walks through jobs' pages: what each finds, by the page and how often it was walked.
func walkBench(t *testing.T, found func(rel, body string, n int) []walkFault) *[]string {
	t.Helper()
	was := walkForJob
	t.Cleanup(func() { walkForJob = was })
	var mu sync.Mutex
	n := map[string]int{}
	walks := &[]string{}
	walkForJob = func(_ context.Context, folder string, pages []string, held bool) siteWalk {
		mu.Lock()
		defer mu.Unlock()
		*walks = append(*walks, strings.Join(pages, "+")+map[bool]string{true: " held"}[held])
		s := siteWalk{}
		for _, p := range pages {
			b, _ := os.ReadFile(filepath.Join(folder, p))
			n[p]++
			s.Faults = append(s.Faults, found(p, string(b), n[p])...)
			s.Pages = append(s.Pages, p)
		}
		return s
	}
	return walks
}

const mendPage = "<!doctype html><html><head><title>World</title></head><body>\n<h1>The world</h1>\n<button id=\"go\">Go</button>\n<p>Two towers.</p>\n</body></html>"

func askedToMend(r submitReq) bool { return len(r.Messages) > 2 }

// A page a job writes is walked through before the lead has it, and its writer, the same model on the same
// computer with the job still before it, fixes what's wrong with it. What the page shares with the others is
// the lead's, and told once.
func TestAJobsPageIsFixedByItsWriter(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ts, b := newJobBench(t, pc("a", "FX1", j8))
	ts.set = toolSetSite
	os.WriteFile(filepath.Join(ts.folder, "index.html"), []byte("<!doctype html><title>Home</title><p>Home"), 0o644)
	walks := walkBench(t, func(rel, body string, n int) (out []walkFault) {
		out = append(out, walkFault{Page: rel, Kind: "wide", Say: "is wider than the window at 360 pixels", Rank: 1})
		if rel == "index.html" {
			return out
		}
		if strings.Contains(body, `id="go"`) {
			out = append(out, walkFault{Page: rel, Kind: "press", At: "go", Say: "pressing the button “Go” breaks: go is not defined", Rank: 1})
		}
		if !strings.Contains(body, "Three towers") {
			out = append(out, walkFault{Page: rel, Kind: "faint", At: "p", Say: "`p` is hard to read", Rank: 2})
		}
		return append(out, walkFault{Page: rel, Kind: "link", At: "story.html", To: "story.html", Say: "a link goes to `story.html`, which isn't there", Rank: 1})
	})
	b.say = func(r submitReq, _ int) genEvent {
		if !askedToMend(r) {
			return genEvent{Type: "done", Content: "Here it is.\n\n```html\n" + mendPage + "\n```", Tokens: 100, TokPerSec: 20}
		}
		return genEvent{Type: "done", Content: "The button and the words.\n\n<<<<<<< FIND\n<button id=\"go\">Go</button>\n=======\n<button>Go</button>\n>>>>>>> END\n\n<<<<<<< FIND\n<p>Two towers.</p>\n=======\n<p>Three towers.</p>\n>>>>>>> END", Tokens: 60, TokPerSec: 20}
	}
	if res, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"world","task":"Write world.html","files":["index.html"],"save_as":"world.html"}]}`); bad {
		t.Fatal(res)
	}
	res, _, bad := toolCall(t, ts, "job_results", `{"wait_seconds":30}`)
	page, _ := os.ReadFile(filepath.Join(ts.folder, "world.html"))
	if want := strings.Replace(strings.Replace(mendPage, ` id="go"`, "", 1), "Two towers", "Three towers", 1) + "\n"; bad || string(page) != want {
		t.Fatalf("%s\n%s", res, page)
	}
	for _, w := range []string{"1 of 1 job is over", "saved as `world.html` (5 lines); 2 things fixed in it on the way", "FX1 fixed what was wrong with it (2 things)", "On `index.html` too, so it's in what the pages share", "- is wider than the window at 360 pixels", "check_site"} {
		if !strings.Contains(res, w) {
			t.Errorf("%q isn't in:\n%s", w, res)
		}
	}
	if strings.Contains(res, "story.html") {
		t.Errorf("a page still to come is told as a fault:\n%s", res)
	}
	if got := *walks; !reflect.DeepEqual(got, []string{"world.html+index.html", "world.html+index.html"}) {
		t.Errorf("walked %v", got)
	}
	b.mu.Lock()
	r := b.got[1]
	b.mu.Unlock()
	last := r.Messages[len(r.Messages)-1].Content
	if len(b.got) != 2 || r.Target != "a" || r.Model != "m-a" || r.Think != "off" || r.Messages[2].Role != "assistant" || r.Messages[1].Content != b.got[0].Messages[1].Content ||
		!strings.Contains(r.Messages[2].Content, "<h1>The world</h1>") || !strings.Contains(last, "1. Pressing the button “Go” breaks: go is not defined.\n2. `p` is hard to read.\n") || strings.Contains(last, "wider than the window at 360") ||
		!strings.Contains(last, "<<<<<<< FIND") || !strings.Contains(b.got[0].Messages[0].Content, "opened in a browser at every size") {
		t.Fatalf("asked of its writer (%d requests): %+v", len(b.got), r)
	}
	// What it shares is told once: the next page's results leave it out.
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"lore","task":"Write lore.html","files":["index.html"],"save_as":"lore.html"}]}`)
	if res, _, _ = toolCall(t, ts, "job_results", `{"wait_seconds":30}`); !strings.Contains(res, "saved as `lore.html`") || strings.Contains(res, "is wider than the window") {
		t.Errorf("told again:\n%s", res)
	}
}

// A fix that makes a page no better is taken back; one of two that fits goes in; a page the lead has changed
// meanwhile is left alone; and a page whose style sheet isn't there yet, or that nothing could open, isn't judged.
func TestWhatFixingAJobsPageLeaves(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	button := walkFault{Page: "world.html", Kind: "press", At: "go", Say: "pressing the button “Go” breaks", Rank: 1}
	faint := walkFault{Page: "world.html", Kind: "faint", At: "p", Say: "`p` is hard to read", Rank: 2}
	edit := func(find, put string) string {
		return "<<<<<<< FIND\n" + find + "\n=======\n" + put + "\n>>>>>>> END"
	}
	for _, c := range []struct {
		name  string
		set   int
		found func(rel, body string, n int) []walkFault
		why   string // the walk couldn't be made
		fix   func(n int, folder string) string
		asks  int    // requests to the writer, the job's own among them
		has   string // on the page in the end
		says  []string
		not   string
	}{
		{"no better", toolSetSite, func(_, body string, n int) []walkFault { return []walkFault{button} }, "",
			func(int, string) string { return edit("<p>Two towers.</p>", "<p>Ruined.</p>") }, 2, "<p>Two towers.</p>",
			[]string{"Still wrong with it, yours to fix:\n  - pressing the button “Go” breaks"}, "fixed"},
		{"one of two fits, then the other", toolSetSite, func(_, body string, n int) (out []walkFault) {
			if strings.Contains(body, `id="go"`) {
				out = append(out, button)
			}
			if strings.Contains(body, "Two") {
				out = append(out, faint)
			}
			return out
		}, "", func(n int, _ string) string {
			if n == 1 {
				return edit(`<button id="go">Go</button>`, "<button>Go</button>") + "\n\n" + edit("<p>nowhere on it</p>", "<p>x</p>")
			}
			return edit("<p>Two towers.</p>", "<p>Three towers.</p>")
		}, 3, "<p>Three towers.</p>", []string{"2 things fixed in it on the way"}, "Still wrong"},
		{"changed meanwhile", toolSetSite, func(_, body string, n int) []walkFault { return []walkFault{button} }, "",
			func(_ int, folder string) string {
				os.WriteFile(filepath.Join(folder, "world.html"), []byte("the lead's own"), 0o644)
				return edit("<p>Two towers.</p>", "<p>Three.</p>")
			}, 2, "the lead's own", []string{"yours to fix"}, "fixed in it"},
		{"no style sheet yet", toolSetSite, func(string, string, int) []walkFault {
			return []walkFault{button, {Page: "world.html", Kind: "missing", At: "css/site.css", To: "css/site.css", Say: "asks for a file", Rank: 1}}
		}, "", nil, 1, "Two towers", []string{"Chimera couldn't walk through it (`css/site.css` isn't there yet): check_site can."}, "yours to fix"},
		{"nothing could open it", toolSetSite, func(string, string, int) []walkFault { return nil }, "there's no Chrome", nil, 1, "Two towers", []string{"couldn't walk through it (there's no Chrome)"}, "nothing wrong"},
		{"nothing wrong", toolSetSite, func(string, string, int) []walkFault { return nil }, "", nil, 1, "Two towers", []string{"nothing wrong that can be measured"}, "yours to fix"},
		{"set 11", toolSetSteps, func(string, string, int) []walkFault { return []walkFault{button} }, "", nil, 1, "Two towers", []string{"run or read each one before you build on it"}, "walked through"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ts, b := newJobBench(t, pc("a", "FX1", j8))
			ts.set = c.set
			walkBench(t, c.found)
			if c.why != "" {
				walkForJob = func(context.Context, string, []string, bool) siteWalk { return siteWalk{Why: c.why} }
			}
			n := 0
			b.say = func(r submitReq, _ int) genEvent {
				if !askedToMend(r) {
					return genEvent{Type: "done", Content: "```html\n" + mendPage + "\n```", Tokens: 100, TokPerSec: 20}
				}
				n++
				return genEvent{Type: "done", Content: c.fix(n, ts.folder), Tokens: 60, TokPerSec: 20}
			}
			toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"world","task":"Write world.html","save_as":"world.html"}]}`)
			res, _, _ := toolCall(t, ts, "job_results", `{"wait_seconds":30}`)
			page, _ := os.ReadFile(filepath.Join(ts.folder, "world.html"))
			if !strings.Contains(string(page), c.has) || len(b.got) != c.asks {
				t.Errorf("%d requests, the page:\n%s", len(b.got), page)
			}
			for _, w := range c.says {
				if !strings.Contains(res, w) {
					t.Errorf("%q isn't in:\n%s", w, res)
				}
			}
			if strings.Contains(res, c.not) {
				t.Errorf("%q is in:\n%s", c.not, res)
			}
		})
	}
}

// While a page is walked through and fixed its computer is the job's, the job's row says which, and the job
// isn't over: a picture Chimera is making for it isn't called missing, and Stop ends it with the page as it is.
func TestAJobIsntOverUntilItsPageIs(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ts, b := newJobBench(t, pc("a", "FX1", j8))
	ts.set = toolSetSite
	ts.assets = &engineAssets{jobs: []*engineAssetJob{{paths: map[string]string{"tower": "assets/tower.png"}}}}
	walkBench(t, func(rel, body string, n int) []walkFault {
		return []walkFault{{Page: rel, Kind: "missing", At: "assets/tower.png", To: "assets/tower.png", Say: "asks for a file it doesn't get", Rank: 1},
			{Page: rel, Kind: "press", At: "go", Say: "pressing the button “Go” breaks", Rank: 1}}
	})
	fixing := make(chan struct{})
	b.say = func(r submitReq, _ int) genEvent {
		if !askedToMend(r) {
			return genEvent{Type: "done", Content: "```html\n" + mendPage + "\n```", Tokens: 100, TokPerSec: 20}
		}
		return genEvent{Type: "done", Content: "I can't.", Tokens: 3, TokPerSec: 20}
	}
	was := askRunPrompt
	askRunPrompt = func(a *App, ctx context.Context, r submitReq, emit func(genEvent)) genEvent {
		if askedToMend(r) {
			close(fixing)
			<-ctx.Done()
			return genEvent{Type: "cancelled"}
		}
		return was(a, ctx, r, emit)
	}
	defer func() { askRunPrompt = was }()
	toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"world","task":"Write world.html","save_as":"world.html"},{"name":"two","task":"second"}]}`)
	select {
	case <-fixing:
	case <-time.After(20 * time.Second):
		t.Fatal("its writer was never asked")
	}
	res, _, _ := toolCall(t, ts, "job_results", `{}`)
	if !strings.HasPrefix(res, "0 of 2 jobs are over.") || !strings.Contains(res, "to be saved as `world.html`; it's written, and Chimera walks through it while FX1 fixes what's wrong with it") || !strings.Contains(res, "two: waiting for a free computer") {
		t.Fatalf("while it's fixed:\n%s", res)
	}
	ts.jobs.mu.Lock()
	doing := ts.jobs.jobs[0].doing
	ts.jobs.mu.Unlock()
	if doing != nowFixing {
		t.Errorf("its row says %q", doing)
	}
	done := make(chan struct{})
	go func() {
		ts.jobs.mu.Lock()
		ts.jobs.stopAllLocked("the reply was stopped")
		ts.jobs.mu.Unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("Stop waits for the fix")
	}
	if page, _ := os.ReadFile(filepath.Join(ts.folder, "world.html")); string(page) != mendPage+"\n" {
		t.Errorf("the page in the end:\n%s", page)
	}
}

// check_site opens the folder's pages in a real Chrome and says what's wrong with them (page_walk.go).
func TestCheckSiteWalksThroughThePages(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: t.TempDir(), set: toolSetSite}
	if res, _, bad := toolCall(t, ts, "check_site", `{}`); !bad || !strings.Contains(res, "no .html page") {
		t.Fatalf("an empty folder: %s", res)
	}
	put := func(name, body string) { os.WriteFile(filepath.Join(ts.folder, name), []byte(body), 0o644) }
	head := `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>%s</title><link rel="stylesheet" href="s.css"></head><body><nav><a href="index.html">Home</a> <a href="world.html">World</a></nav>`
	put("s.css", "body { font: 17px/1.5 sans-serif; margin: 20px; color: #222; background: #fff } nav a, button { padding: 12px; display: inline-block } button { background: #135; color: #fff; border: 0; font: inherit }")
	put("index.html", fmt.Sprintf(head, "Home")+`<h1>Home</h1><p>Welcome to the valley.</p></body></html>`)
	put("world.html", fmt.Sprintf(head, "World")+`<h1>World</h1><p>Two towers stand here.</p><div style="width:700px;background:#eee">A wide band</div><button onclick="openMap()">Open the map</button><p><a href="maps.html">Maps</a></p></body></html>`)
	res, shown, bad := toolCall(t, ts, "check_site", `{}`)
	if bad || !strings.HasPrefix(res, "Walked through 2 pages as a visitor would") || !strings.HasPrefix(shown, "Walked through 2 pages: ") {
		t.Fatalf("(%s) %s", shown, res)
	}
	for _, w := range []string{"`world.html`: is wider than the window", "openMap is not defined", "goes to `maps.html`, which isn't there", "Fix them"} {
		if !strings.Contains(res, w) {
			t.Errorf("%q isn't in:\n%s", w, res)
		}
	}
	if strings.Contains(res, "`index.html`:") {
		t.Errorf("nothing is wrong with index.html:\n%s", res)
	}
	res, shown, bad = toolCall(t, ts, "check_site", `{"paths":["index.html"]}`)
	if bad || shown != "Walked through 1 page: nothing to fix" || !strings.Contains(res, "Nothing was wrong with what can be measured.") {
		t.Errorf("(%s) %s", shown, res)
	}
	for args, w := range map[string]string{`{"paths":["s.css"]}`: "isn't a page", `{"paths":["nope.html"]}`: "nope.html", `{"paths":["../x.html"]}`: "leads out of this chat's folder", `{"paths":{"a":1}}`: "has to be a list"} {
		if res, _, bad := toolCall(t, ts, "check_site", args); !bad || !strings.Contains(res, w) {
			t.Errorf("%s: %s", args, res)
		}
	}
	ts.set = toolSetSteps
	if res, _, bad := toolCall(t, ts, "check_site", `{}`); !bad || !strings.Contains(res, "There's no tool called") {
		t.Errorf("a set 11 chat: %s", res)
	}
}

// The first walk through a site has its words read by a model that thinks, on another computer: once, and
// again only when they've changed; what it quotes has to be on the pages.
func TestCheckSiteHasTheWordsReadThrough(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	thinks := ModelInfo{Name: "qwen4:35b", ParamsB: 35, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low", "high"}, ThinkDefault: "high"}
	mute := ModelInfo{Name: "plain:30b", ParamsB: 30, CtxMax: 65536, Caps: []string{"completion"}}
	tiny := ModelInfo{Name: "tiny:4b", ParamsB: 4, CtxMax: 65536, Caps: []string{"completion", "thinking"}, ThinkLevels: []string{"off", "low"}}
	ts, b := newJobBench(t, pc("m", "FX2", mute), pc("t", "FX5", tiny), pc("a", "FX1", thinks))
	ts.set = toolSetSite
	page := func(name, body string) string {
		filler := ""
		for i := range 16 {
			filler += fmt.Sprintf("<p>Line %d of %s: the river comes down from the hills, turns the mill and goes on to the sea, as it has for as long as anyone here can say.</p>", i, name)
		}
		return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>` + name + `</title><meta name="description" content="The valley, out now"></head><body><header><p>A valley of mills</p></header><main><h1>` + name + `</h1>` + body + filler + `</main></body></html>`
	}
	put := func(name, body string) {
		os.WriteFile(filepath.Join(ts.folder, name), []byte(page(name, body)), 0o644)
	}
	put("index.html", `<p>Nine hundred piers carry <em>the river</em> over <a href="world.html">the chasm</a>.</p>`)
	put("world.html", `<div style="display:flex"><span>CD</span><span>Aqueduct piers</span></div><div hidden><p>Folded away: the gate is locked from both sides.</p></div><p data-say="The caption of the plate, larger">Plate one</p><p><a href="index.html">Home</a></p>`)
	answer := "Here they are:\n```json\n" + `[{"page":"world.html","quote":"CD Aqueduct piers","other_page":"index.html","other_quote":"Nine hundred piers carry the river…","wrong":"400 piers on one page, 900 on the other."},
{"page":"world.html","quote":"the gate has been open for a hundred years now","other_page":"index.html","other_quote":"Nine hundred piers","wrong":"It never says so."},
{"page":"index.html","quote":"The valley, out now","other_page":"","other_quote":"","wrong":"It isn't out."}]` + "\n```"
	b.say = func(submitReq, int) genEvent {
		return genEvent{Type: "done", Content: answer, Tokens: 900, TokPerSec: 40}
	}
	res, shown, bad := toolCall(t, ts, "check_site", `{}`)
	if bad || !strings.HasSuffix(shown, "; another computer reads their words through") || !strings.Contains(res, "\n- proofread: ") || !strings.Contains(res, "Some minutes from now what it finds comes at the end of one of your tools' results") {
		t.Fatalf("(%s) %s", shown, res)
	}
	res, _, bad = toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
	for _, w := range []string{"- proofread: done by m-a on FX1", "1. `world.html` says “CD Aqueduct piers”, but `index.html` says “Nine hundred piers carry the river…”: 400 piers on one page, 900 on the other.",
		"2. `index.html` says “The valley, out now”: It isn't out.", "(1 more was left out: the words quoted aren't on the pages.)", "Look at both places of each"} {
		if bad || !strings.Contains(res, w) {
			t.Errorf("%q isn't in:\n%s", w, res)
		}
	}
	b.mu.Lock()
	r := b.got[0]
	b.mu.Unlock()
	said := r.Messages[1].Content
	if len(b.got) != 1 || r.Target != "a" || r.Think != "low" {
		t.Fatalf("%d requests: to %s, thinking %s", len(b.got), r.Target, r.Think)
	}
	for _, w := range []string{proofTask, "=== PAGE index.html\nTitle: index.html\nDescription for search engines: The valley, out now\nA valley of mills\n# index.html\nNine hundred piers carry the river over the chasm .\n", "\nCD\nAqueduct piers\nFolded away: the gate is locked from both sides.\n[The caption of the plate, larger]\nPlate one\n"} {
		if !strings.Contains(said, w) {
			t.Errorf("%q isn't in:\n%s", w, said)
		}
	}
	if strings.Count(said, "A valley of mills") != 1 {
		t.Errorf("what both pages have is said twice:\n%s", said)
	}
	// Not again by itself, nor when nothing has changed; again when it's asked after a change, or much is new.
	if res, _, _ = toolCall(t, ts, "check_site", `{}`); strings.Contains(res, "proofread") {
		t.Errorf("read again by itself:\n%s", res)
	}
	if res, _, _ = toolCall(t, ts, "check_site", `{"proofread":true}`); !strings.Contains(res, "Their words weren't given to a reader: they haven't changed since they were read.") {
		t.Errorf("read again unchanged:\n%s", res)
	}
	put("index.html", `<p>Four hundred piers carry the river.</p>`)
	if res, _, _ = toolCall(t, ts, "check_site", `{"proofread":false}`); strings.Contains(res, "proofread") {
		t.Errorf("read when it wasn't to be:\n%s", res)
	}
	gate := make(chan struct{})
	b.mu.Lock()
	b.gate["a"] = gate
	b.mu.Unlock()
	if res, _, _ = toolCall(t, ts, "check_site", `{"proofread":true}`); !strings.Contains(res, "\n- proofread 2: ") {
		t.Errorf("not read again when asked:\n%s", res)
	}
	if res, _, _ = toolCall(t, ts, "check_site", `{"proofread":true}`); !strings.Contains(res, "A reader has their words already:\n- proofread 2: ") {
		t.Errorf("handed over twice:\n%s", res)
	}
	close(gate)
	toolCall(t, ts, "job_results", `{"wait_seconds":20}`)
	// Nobody to read them: nothing is said, unless it was asked for.
	b.mu.Lock()
	b.ds = []DeviceView{pc("m", "FX2", mute)}
	b.mu.Unlock()
	put("index.html", strings.Repeat("<p>New words altogether, on each line of it.</p>", 40))
	put("world.html", `<h2>Other words</h2>`)
	if res, _, _ = toolCall(t, ts, "check_site", `{}`); strings.Contains(res, "reader") {
		t.Errorf("said without being asked:\n%s", res)
	}
	if res, _, _ = toolCall(t, ts, "check_site", `{"proofread":true}`); !strings.Contains(res, "no computer lending now has a model that thinks") {
		t.Errorf("given to one that can't think:\n%s", res)
	}
	ts.offline = true
	if res, _, bad = toolCall(t, ts, "check_site", `{"proofread":true}`); bad || !strings.Contains(res, "no other computer can take jobs in this chat") {
		t.Errorf("offline:\n%s", res)
	}
}

func TestWhatAReaderFound(t *testing.T) {
	read := "=== PAGE a.html\n# The Mill\nIt has three wheels, each turned by the river.\nOpen since 1902."
	for in, want := range map[string]string{
		"[]":                   "It found nothing that doesn't agree.",
		"I found no mistakes.": "I found no mistakes.",
		`[{"page":"a.html","quote":"each turned by the RIVER…","other_page":"","other_quote":"","wrong":"There is no river."}]`:                                              "\n1. `a.html` says “each turned by the RIVER…”: There is no river.",
		`[{"page":"a.html","quote":"It has three big wheels, each turned by the river","other_page":"a.html","other_quote":"open 1902","wrong":"x"}]`:                        "(1 more was left out: the words quoted aren't on the pages.)",
		`[{"page":"a.html","quote":"It has three big wheels, each turned by the river","other_page":"a.html","other_quote":"Open since 1902","wrong":"One word too many."}]`: "but `a.html` says “Open since 1902”: One word too many.",
	} {
		if got := proofWords(in, read); !strings.Contains(got, want) {
			t.Errorf("%s:\n%s", in, got)
		}
	}
}
