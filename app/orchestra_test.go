package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// orchBench is a stand-in for a network with all there is: three computers that lend, one that's off, Chimera's own
// Heads spread over them, and every app Chimera has a card for. Names and speeds are made up.
func orchBench(t *testing.T) *orchCatalogue {
	t.Helper()
	big := ModelInfo{Name: "grand:35b", ParamsB: 35, TokS: 24, ReadS: 300, CtxMax: 131072, Engine: true}
	eye := ModelInfo{Name: "scout:9b", ParamsB: 9, TokS: 48, ReadS: 2400, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	mid := ModelInfo{Name: "steady:27b", ParamsB: 27, TokS: 18, CtxMax: 32768}
	named := ModelInfo{Name: "giant:120b", ParamsB: 120, TokS: 6, CtxMax: 131072, Engine: true, ByNameOnly: true}
	c := &orchCatalogue{Here: "Workshop", Lending: []DeviceView{canSee(pc("attic", "Attic", big, named)), canSee(pc("laptop", "Laptop", eye)), canSee(pc("desk", "Desk", mid))},
		NotNow: []string{"Cellar (off)"}, Assets: orchAssetKinds(true, true, true)}
	for _, h := range handWords {
		c.JobTools = append(c.JobTools, h.name)
	}
	on := map[string][]string{"zimage-mac": {"Workshop", "Laptop"}, "zimage-win": {"Desk"}, "hunyuan3d-mac": {"Laptop"}, "hunyuan3d-win": {"Desk"}, "trellis-3d": {"Desk"}, "room-3d": {"Desk"}}
	files, err := fs.Glob(os.DirFS("builtin-heads"), "*/plugin.json")
	if err != nil || len(files) == 0 {
		t.Fatal("no Heads", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join("builtin-heads", f))
		if err != nil {
			t.Fatal(err)
		}
		p := PluginInfo{}
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(f, err)
		}
		p.Have = true
		where := on[p.ID]
		if where == nil {
			where = []string{"Workshop"}
		}
		for _, d := range where {
			c.addHead(p, d)
		}
	}
	for _, l := range strings.Split(string(toolKit{set: toolSetHands}.defs()), "\n") {
		if name := toolOfDef(l); name != "" && !slices.Contains(orchNotPlanned, name) {
			c.Tools = append(c.Tools, ToolCard{ID: name, Def: strings.TrimSuffix(l, ",")})
		}
	}
	cards, err := cardsIn(ownCardFiles)
	if err != nil {
		t.Fatal(err)
	}
	for _, card := range cards {
		var works []string
		for _, x := range card.Actions {
			works = append(works, x.Name)
		}
		c.Apps = append(c.Apps, orchAppOf(ToolCard{ID: card.ID, Def: card.def(nil)}, card, works))
	}
	return c
}

const orchGood = `Here is my plan.
{"title": "Tugboat game", "pieces": [
 {"id": "models", "by": "tool", "tool": "make_assets", "args": {"assets": [{"name": "tugboat", "kind": "vehicle", "look": "a small red tugboat", "size": 6}, {"name": "water", "kind": "ground", "look": "dark harbor water"}]}, "checks": [{"kind": "model"}]},
 {"id": "facts", "by": "job", "computer": "laptop", "tools": ["web_search", "read_url"], "makes": "facts.md", "prompt": "Find three facts about tugboats, each with its link.", "checks": [{"kind": "links", "min": 3}]},
 {"id": "eyes", "by": "job", "uses": ["assets/water.jpg", "facts.md"], "prompt": "Say whether the picture shows water, and whether the facts read well.", "checks": {"kind": "length", "min": 5}},
 {"id": "song", "by": "head", "head": "songs", "prompt": "a cheerful accordion tune", "makes": ["song.mp3"], "checks": [{"kind": "sound", "min": 20}]},
 {"id": "show", "by": "tool", "tool": "chimeramx", "args": "{\"action\": \"make\", \"song\": \"song.mp3\", \"look\": \"tide\"}", "checks": [{"kind": "look", "file": "song-visualizer.blend", "ask": "Does it glow?"}]}],
 "build": {"makes": ["game.html"], "checks": [{"kind": "page", "steps": ["press ArrowUp 2", "read document.title"]}]}}
Good luck!`

// A plan is read as models write it, and what can mean only one thing is filled in: what a piece makes, and what it
// waits for.
func TestAPlanIsReadAndFilledIn(t *testing.T) {
	c := orchBench(t)
	// among them things that aren't in a list, as models write them, and a check no .blend can have
	p, err := readOrchPlan("<think>{\"pieces\": 1}</think>" + orchGood)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.check(&p, nil); len(got) != 1 || !strings.Contains(got[0], `"show": the check look is for .html`) {
		t.Fatalf("wrong with it: %q", got)
	}
	p.Pieces[4].Checks = nil
	if got := c.check(&p, nil).words(); !strings.Contains(got, `- "show": it has no checks`) || !strings.HasPrefix(got, "Nothing was started") {
		t.Errorf("without checks: %s", got)
	}
	// written down as the rules have it, it reads the same again
	if again, err := readOrchPlan(p.text()); err != nil || strings.Contains(p.text(), `"depends_on"`) {
		t.Errorf("written down: %v\n%s", err, p.text())
	} else if c.check(&again, nil); !reflect.DeepEqual(again, p) {
		t.Errorf("it comes back otherwise:\n%+v\n%+v", again, p)
	}
	x := p.Pieces
	if !slices.Equal(x[0].Makes, []string{"assets/tugboat.glb", "assets/water.jpg"}) || x[1].Computer != "Laptop" || !slices.Equal(x[1].Makes, []string{"facts.md"}) {
		t.Errorf("made: %+v, %+v", x[0], x[1])
	}
	if !slices.Equal(x[2].DependsOn, []string{"models", "facts"}) || !slices.Equal(x[2].Show, []string{"assets/water.jpg"}) {
		t.Errorf("the one that looks waits for %v and sees %v", x[2].DependsOn, x[2].Show)
	}
	if !slices.Equal(x[4].DependsOn, []string{"song"}) || !slices.Equal(x[4].Makes, []string{"song-visualizer.blend"}) || !slices.Equal(x[4].Uses, []string{"song.mp3"}) {
		t.Errorf("the app's: %+v", x[4])
	}
	if p.Build.Checks[0].File != "game.html" {
		t.Errorf("the build's check is of %q", p.Build.Checks[0].File)
	}
	for reply, want := range map[string]string{"I can't.": "no plan in that", `{"title": "x"}`: "neither pieces nor", `{"pieces": [{"id": "a", "args": 3}]}`: "arguments have to be"} {
		if _, err := readOrchPlan(reply); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", reply, err)
		}
	}
	// what this chat made before may be read and made anew, and the person's own may not
	again := `{"title": "Faster", "pieces": [{"id": "read", "by": "job", "uses": "game.html", "prompt": "List what makes this game slow.", "checks": {"kind": "length", "min": 20}},
	 {"id": "css", "by": "job", "uses": "style.css", "makes": "style.css", "prompt": "Make it dark.", "checks": {"kind": "has", "words": "color"}}], "build": {"makes": "game.html", "checks": {"kind": "page"}}}`
	p, err = readOrchPlan(again)
	if got := c.check(&p, nil, "game.html", "style.css"); err != nil || len(got) > 0 || len(p.Pieces[0].DependsOn)+len(p.Pieces[1].DependsOn) > 0 {
		t.Errorf("made anew: %q %v %+v", got, err, p.Pieces)
	}
	p, _ = readOrchPlan(again)
	if got := c.check(&p, []string{"game.html", "style.css"}); len(got) != 2 || !strings.Contains(got[0], "the person's own file") {
		t.Errorf("the person's made anew: %q", got)
	}
	if p, err := readOrchPlan(`{"alone": "yes", "why": "it's one sum"}`); err != nil || !bool(p.Alone) || len(c.check(&p, nil)) > 0 {
		t.Errorf("alone: %+v %v", p, err)
	}
}

// What can't work is said before anything runs, each in words that name the piece and what to do about it.
func TestAPlanThatCantWorkIsToldWhy(t *testing.T) {
	c := orchBench(t)
	const ok = `"checks": [{"kind": "length", "min": 1}]`
	job := func(more string) string {
		return `{"pieces": [{"id": "a", "by": "job", "prompt": "Write.", ` + more + `, ` + ok + `}]}`
	}
	head := func(more string) string {
		return `{"pieces": [{"id": "a", "by": "head", ` + more + `, "checks": [{"kind": "picture"}]}]}`
	}
	tool := func(more string) string {
		return `{"pieces": [{"id": "a", "by": "tool", ` + more + `, ` + ok + `}]}`
	}
	for name, x := range map[string]struct{ plan, want string }{
		"alone with pieces":        {`{"alone": true, "pieces": [{"id": "a", "by": "job", "prompt": "x", ` + ok + `}]}`, "leave one of them out"},
		"no pieces":                {`{"pieces": []}`, "there are none"},
		"no such computer":         {job(`"computer": "Cellar"`), "Cellar takes no jobs now: Attic, Laptop and Desk do"},
		"a model that isn't there": {job(`"computer": "Desk", "model": "grand:35b"`), "Desk doesn't have grand:35b"},
		"a model nobody has":       {job(`"model": "tiny:1b"`), "no computer that takes jobs now has tiny:1b"},
		"shown to a blind one":     {job(`"computer": "Attic", "uses": ["pier.png"]`), "needs a model that sees"},
		"a made-up tool":           {job(`"tools": ["browse"]`), "a job's model has no tool browse: it can have web_search"},
		"a tool with nothing":      {job(`"tools": ["check_page"]`), "check_page is only for a job that has a page in uses"},
		"a writer that checks":     {job(`"makes": ["b.md"], "uses": ["old.html"], "tools": ["check_page"]`), "a job that writes a file can't use check_page"},
		"a picture from a job":     {job(`"makes": ["b.png"]`), "a job gives back words"},
		"two files from a job":     {job(`"makes": ["b.md", "c.md"]`), "a job writes one file"},
		"a model as words":         {job(`"uses": ["boat.glb"]`), "`boat.glb` isn't words"},
		"a file nobody makes":      {job(`"uses": ["x/pier.png"]`), "no piece makes (did you mean `pier.png`?)"},
		"the person's own file":    {job(`"makes": ["old.html"]`), "the person's own file"},
		"outside the folder":       {job(`"makes": ["../b.md"]`), "can't leave the chat's folder"},
		"an id nobody has":         {job(`"depends_on": ["z"]`), `it depends on "z"`},
		"no prompt":                {`{"pieces": [{"id": "a", "by": "job", ` + ok + `}]}`, "it has no prompt"},
		"nobody named":             {`{"pieces": [{"id": "a", ` + ok + `}]}`, `"by" has to be`},
		"a check there isn't":      {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", "checks": [{"kind": "beauty"}]}]}`, `there's no check "beauty"`},
		"a step there isn't":       {`{"alone": true, "build": {"makes": ["a.html"], "checks": [{"kind": "page", "steps": ["admire it"]}]}}`, "a step can click"},
		"a check of nothing":       {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", "checks": [{"kind": "has"}]}]}`, "the check has needs words"},
		"a size that can't be":     {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", "checks": [{"kind": "length", "min": 9, "max": 3}]}]}`, "nothing can be between"},

		"a Head there isn't":         {head(`"head": "paintbox", "makes": ["b.png"], "prompt": "x"`), `there's no Head "paintbox" now: there are dust-3d`},
		"a Head that isn't there":    {head(`"head": "zimage-win", "computer": "Laptop", "makes": ["b.png"], "prompt": "x"`), "Laptop doesn't run zimage-win: Desk does"},
		"a Head without its picture": {head(`"head": "hunyuan3d-mac", "makes": ["b.png"], "prompt": "x"`), "hunyuan3d-mac works from a file"},
		"a Head given a page":        {head(`"head": "zimage-mac", "uses": ["old.html"], "makes": ["b.png"], "prompt": "x"`), "doesn't take `old.html`"},
		"a Head's wrong kind":        {head(`"head": "zimage-mac", "makes": ["b.mp3"], "prompt": "x"`), "doesn't make `b.mp3`: it gives image/png"},
		"a Head's option":            {head(`"head": "zimage-mac", "makes": ["b.png"], "prompt": "x", "options": {"shape": "round"}`), "it's one of square, landscape"},
		"a Head's option's size":     {head(`"head": "zimage-mac", "makes": ["b.png"], "prompt": "x", "options": {"count": 9}`), "has to be from 1 to 4"},

		"no such tool":              {tool(`"tool": "teleport"`), `there's no tool "teleport"`},
		"a tool's missing argument": {tool(`"tool": "read_file", "args": {}`), "read_file needs path"},
		"a tool's odd argument":     {tool(`"tool": "read_file", "args": {"path": "a.md", "colour": "red"}`), "takes nothing called colour"},
		"a tool's wrong kind":       {tool(`"tool": "read_file", "args": {"path": 7}`), "path has to be text"},
		"handing on by a tool":      {tool(`"tool": "start_jobs", "args": {}`), `"by": "job"`},
		"a Head as a tool":          {tool(`"tool": "songs"`), `"head": "songs"`},
		"an app's odd action":       {tool(`"tool": "chimeradaw", "args": {"action": "sing"}`), "it's one of make, export"},
		"an app's missing value":    {tool(`"tool": "chimeramx", "args": {"action": "facts"}`), "facts needs song"},
		"an app's one of two":       {tool(`"tool": "chimeralink", "args": {"action": "send", "to": "Laptop"}`), "takes one of files and text"},
		"an app's wrong file":       {tool(`"tool": "chimeramx", "args": {"action": "facts", "song": "pier.png"}`), "has to be a file that ends in .wav"},
		"an app's file's name":      {tool(`"tool": "chimeranode", "args": {"action": "picture", "board": "Trip"}, "makes": ["trip-board.png"]`), "calls its file `Trip.png`"},
		"assets elsewhere":          {tool(`"tool": "make_assets", "args": {"assets": [{"name": "oar", "kind": "object", "look": "an oar"}]}, "makes": ["oar.glb"]`), "saves these as assets/oar.glb"},
		"assets without a list":     {tool(`"tool": "make_assets", "args": {}`), "make_assets needs a list"},
		"a circle": {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", "makes": "a.md", "uses": "c.md", ` + ok + `}, {"id": "b", "by": "job", "prompt": "x", "makes": "b.md", "uses": "a.md", ` + ok + `},
			{"id": "c", "by": "job", "prompt": "x", "makes": "c.md", "uses": "b.md", ` + ok + `}]}`, "it waits for itself: a needs c needs b needs a"},
		"two make one file": {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", "makes": "a.md", ` + ok + `}, {"id": "b", "by": "job", "prompt": "x", "makes": "A.md", ` + ok + `}]}`, `and so does "a"`},
		"one id twice":      {`{"pieces": [{"id": "a", "by": "job", "prompt": "x", ` + ok + `}, {"id": "A", "by": "job", "prompt": "x", ` + ok + `}]}`, "two pieces have this id"},
	} {
		p, err := readOrchPlan(x.plan)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := c.check(&p, []string{"old.html", "pier.png"}); !strings.Contains(got.words(), x.want) {
			t.Errorf("%s: %q, want %q", name, got, x.want)
		}
	}

	// What can't be done now is another matter than what can't be done: with nobody lending and no 3D tool the same
	// plans that work now don't.
	c.Lending, c.Assets = nil, orchAssetKinds(true, false, false)
	for plan, want := range map[string]string{
		job(`"makes": ["b.md"]`): "no other computer takes jobs now",
		tool(`"tool": "make_assets", "args": {"assets": [{"name": "oar", "kind": "object", "look": "an oar"}]}`): `nothing can make "oar" now`,
	} {
		p, _ := readOrchPlan(plan)
		if got := c.check(&p, nil); !strings.Contains(got.words(), want) {
			t.Errorf("then: %q, want %q", got, want)
		}
	}
	many := orchPlan{}
	for i := range orchPiecesMost + 1 {
		many.Pieces = append(many.Pieces, orchPiece{ID: fmt.Sprint(i)})
	}
	if got := c.check(&many, nil); !strings.Contains(got[0], "13 are more than the 12") {
		t.Errorf("thirteen: %q", got[0])
	}
}

// Each definition a plan is checked by can be read, so no tool of Chimera's is one a plan can't use.
func TestEveryToolCanBePlanned(t *testing.T) {
	c := orchBench(t)
	if len(c.Tools) != len(handsToolNames)-len(orchNotPlanned) || len(c.Apps) < 5 {
		t.Errorf("%d tools and %d apps", len(c.Tools), len(c.Apps))
	}
	cards := slices.Clone(c.Tools)
	for _, a := range c.Apps {
		cards = append(cards, a.ToolCard)
	}
	for _, x := range cards {
		var d orchDef
		if err := json.Unmarshal([]byte(x.Def), &d); err != nil || d.Function.Name != x.ID || len(d.Function.Parameters.Properties) == 0 {
			t.Errorf("%s: %v", x.ID, err)
		}
	}
	for _, h := range c.Heads {
		var o optionSchema
		if len(h.Options) > 0 && json.Unmarshal(h.Options, &o) != nil {
			t.Errorf("%s's options can't be read", h.ID)
		}
	}
}

// The catalogue says what's there now: who lends, what runs where, and nothing of what can't be used.
func TestTheCatalogueSaysWhatsThere(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.DeviceName, c.DeviceID, c.Owner = "http://127.0.0.1:1", "tok", "Workshop", "me", "Robin"
	})
	paint := PluginInfo{ID: "paint", Name: "Paint", Summary: "Paints a picture. Slowly.", Produces: []string{"image/png"}, TaskKinds: []string{"image-generation"}, Have: true,
		Options: json.RawMessage(`{"type": "object", "properties": {"count": {"type": "integer", "minimum": 1, "maximum": 4}}}`)}
	broken, kept, waits := paint, paint, paint
	broken.ID, broken.Have, broken.Note = "broken", false, "no Python"
	kept.ID, kept.NotLent = "kept", true
	waits.Have, waits.Note = false, headPaused+"grand:35b"+headPausedBy
	eye := ModelInfo{Name: "scout:9b", ParamsB: 9, TokS: 48, CtxMax: 65536, Caps: []string{"completion", "vision"}}
	far := ModelInfo{Name: "cloud:400b", ParamsB: 400, Remote: "example.com"}
	with := func(d DeviceView, owner string, ps ...PluginInfo) DeviceView {
		d.Owner, d.LendPlugins, d.Profile.Plugins = owner, true, ps
		return canSee(d)
	}
	attic, desk, idle, off := with(pc("attic", "Attic", eye, far), "Robin", paint, broken, kept), with(pc("desk", "Desk", eye), "Sam", waits, kept), pc("idle", "Shed", eye), pc("off", "Cellar")
	idle.Lending, off.Online, off.LastSeenSec = false, false, 60
	a.node.mu.Lock()
	a.node.snap = &NetSnapshot{Devices: []DeviceView{attic, desk, idle, off, with(pc("me", "Workshop", eye), "Robin")}}
	a.node.mu.Unlock()
	was := jobLenders
	jobLenders = func(*App) []DeviceView { return []DeviceView{attic, desk} }
	defer func() { jobLenders = was }()

	c := a.orchCatalogueNow(pluginScope{})
	if len(c.Lending) != 2 || len(c.Lending[0].Models) != 1 || c.Lending[0].Owner != "" || c.Lending[0].Profile.Plugins != nil {
		t.Errorf("lending: %+v", c.Lending)
	}
	if !slices.Equal(c.NotNow, []string{"Shed (on, but not lending)", "Cellar (off)"}) {
		t.Errorf("not now: %q", c.NotNow)
	}
	if len(c.Heads) != 2 || c.head("kept") == nil || !slices.Equal(c.head("kept").On, []string{"Attic"}) || !slices.Equal(c.head("paint").On, []string{"Attic", "Desk"}) || !slices.Equal(c.head("paint").Waits, []string{"Desk"}) {
		t.Errorf("Heads: %+v", c.Heads)
	}
	if !slices.Equal(c.Assets, orchAssetKinds(true, false, false)) {
		t.Errorf("assets: %v", c.Assets)
	}
	for _, n := range orchNotPlanned {
		if _, ok := c.tool(n); ok {
			t.Errorf("it offers %s", n)
		}
	}
	words := c.words()
	for _, want := range []string{"You run on Workshop", "- Attic: scout:9b (9B, writes 48 tokens a second", "sees pictures", "Not now: Shed (on, but not lending), Cellar (off).", "- web_search: search the web.", "- look_at: see a picture",
		"- paint: Paints a picture. Takes words. Gives image/png. On Attic and Desk (Desk's graphics card is with a model now, so it waits there). Options: count = 1 to 4.", "- read_file(path, ", "Kinds that can be made now: picture, plant, ground, wall, sky."} {
		if !strings.Contains(words, want) {
			t.Errorf("it doesn't say %q in\n%s", want, words)
		}
	}
	for _, not := range []string{"cloud:400b", "broken", "Slowly"} {
		if strings.Contains(words, not) {
			t.Errorf("it says %q", not)
		}
	}

	// Only the person's own devices, one device, or none but this one.
	if c := a.orchCatalogueNow(pluginScope{Private: true}); len(c.Lending) != 1 || !slices.Equal(c.head("paint").On, []string{"Attic"}) {
		t.Errorf("private: %+v", c.Lending)
	}
	if c := a.orchCatalogueNow(pluginScope{Target: "desk"}); len(c.Lending) != 1 || c.Lending[0].ID != "desk" || !slices.Equal(c.head("paint").On, []string{"Desk"}) {
		t.Errorf("one device: %+v", c.Lending)
	}
	c = a.orchCatalogueNow(pluginScope{Offline: true})
	if len(c.Lending)+len(c.Heads)+len(c.JobTools)+len(c.NotNow) > 0 || !strings.Contains(c.words(), "None of the person's other computers takes jobs") {
		t.Errorf("offline: %+v", c)
	}
	if _, ok := c.tool("web_search"); ok {
		t.Error("offline it offers the web")
	}
}

// ---------- the test requests ----------

func orchSetFile(t *testing.T, name string) orchSet {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "orchestrator", name))
	if err != nil {
		t.Fatal(err)
	}
	s, wrong := readOrchSet(b)
	for _, w := range wrong {
		t.Errorf("%s: %s", name, w)
	}
	if !strings.HasPrefix(s.Canary, "CHIMERA-ORCHESTRATOR-") {
		t.Errorf("%s has no canary", name)
	}
	return s
}

// orchMade is a piece that has a mark, for a request with these files: the plainest there is.
func orchMade(mark string, files []string, n int) (x orchPiece) {
	kind, what, _ := strings.Cut(mark, ":")
	x = orchPiece{ID: fmt.Sprintf("p%d", n), Prompt: "Do your part."}
	name := fmt.Sprintf("thing%d", n)
	asset := func(kind string) {
		x.By, x.Tool = byTool, "make_assets"
		x.Args = orchArgs{"assets": []any{map[string]any{"name": name, "kind": kind, "look": "plain"}}}
	}
	switch kind {
	case "asset":
		asset(what)
	case "gives":
		if what == "sound" {
			return orchMade("head:songs", files, n)
		}
		asset(map[string]string{"picture": kindPicture, "3d": kindObject}[what])
	case "job":
		x.By, x.Tools = byJob, orchList{what}
		if what == "" {
			x.Tools = nil
		}
		x.Uses = files
	case "head":
		x.By, x.Head, x.Makes = byHead, what, orchList{map[string]string{"songs": "song.mp3", "room-3d": "room.glb"}[what]}
		if what == "room-3d" {
			x.Uses = files
		}
	case "app":
		x.By = byTool
		id, do, _ := strings.Cut(what, ".")
		x.Tool, x.Args = id, orchArgs{"action": do}
		for k, v := range map[string]orchArgs{
			"chimerafx.apply": {"picture": "lighthouse.png", "look": "golden hour", "save_as": "warm.png"}, "chimeradaw.make": {"save_as": "night.wav"}, "chimeramx.make": {"song": "night.wav", "look": "tide"},
			"chimeranode.add": {"board": "Harbor budget", "cards": []any{map[string]any{"id": "winch"}}}, "chimeravfx.make": {"project": "Night watch", "media": []any{"lighthouse.png"}, "seconds": 10.0, "shape": "vertical"},
			"chimera3d.edit": {"commands": "help", "save_as": "stool.glb"},
		}[what] {
			x.Args[k] = v
		}
	}
	return x
}

// The test requests are whole, 50 of them with 15 held out over all groups, and each can be met: a plan with just what
// it asks for is one Chimera takes, and one that does the opposite isn't taken for good.
func TestTheRequestsCanBeMet(t *testing.T) {
	open, held := orchSetFile(t, "requests.json"), orchSetFile(t, "held-out.json")
	if len(open.Requests) != 35 || len(held.Requests) != 15 {
		t.Errorf("%d requests and %d held out", len(open.Requests), len(held.Requests))
	}
	groups, seen := map[string]int{}, map[string]bool{}
	c := orchBench(t)
	for i, r := range append(open.Requests, held.Requests...) {
		if i < len(open.Requests) {
			groups[r.Group] |= 1
		} else {
			groups[r.Group] |= 2
		}
		if seen[r.ID] || seen[r.Request] {
			t.Errorf("%s is there twice", r.ID)
		}
		seen[r.ID], seen[r.Request] = true, true
		for _, f := range r.Files {
			if !fileExists(filepath.Join("..", "orchestrator", "files", f)) {
				t.Errorf("%s: there's no %s", r.ID, f)
			}
		}
		if r.Script != "" && !fileExists(filepath.Join("..", "orchestrator", "checks", r.Script)) {
			t.Errorf("%s: there's no script %s", r.ID, r.Script)
		}
		p := orchPlan{Title: r.ID}
		for n, u := range r.Plan.Uses {
			mark, _, _ := strings.Cut(u, "|")
			x := orchMade(mark, r.Files, n)
			c.settle(&x)
			x.Checks = []orchCheck{{Kind: "length", Min: 1}}
			for _, k := range []string{"picture", "model", "sound"} {
				for _, y := range orchCheckKinds {
					if y.kind == k && orchCheckFile(y.files, x.Makes) != "" {
						x.Checks = []orchCheck{{Kind: k}}
					}
				}
			}
			if len(x.Makes) > 0 && orchGives(x.Makes[0]) == "3d" && orchCheckFile([]string{".glb"}, x.Makes) == "" {
				x.Checks = nil // a .blend, which no check opens yet
			}
			p.Pieces = append(p.Pieces, x)
		}
		p.Alone = flexBool(len(p.Pieces) == 0)
		if len(r.Gives) > 0 && bool(p.Alone) {
			p.Build = &orchBuild{Makes: r.Gives, Checks: r.Result}
		}
		if len(p.Pieces) == 0 && r.Plan.Alone != nil && !*r.Plan.Alone {
			t.Errorf("%s needs pieces and doesn't say which", r.ID)
		}
		for _, w := range c.check(&p, r.Files) {
			if !strings.Contains(w, "it has no checks") {
				t.Errorf("%s: %s", r.ID, w)
			}
		}
		if wrong := r.Plan.judge(&p, c); len(wrong) > 0 {
			t.Errorf("%s: %q", r.ID, wrong)
		}
		if r.Plan.Alone != nil {
			other := orchPlan{Alone: true}
			if *r.Plan.Alone {
				other = orchPlan{Pieces: []orchPiece{{ID: "a", By: byJob, Prompt: "Do it."}}}
			}
			if len(r.Plan.judge(&other, c)) == 0 {
				t.Errorf("%s: the opposite is as good", r.ID)
			}
		}
		if len(r.Plan.Never) > 0 {
			other := orchPlan{Pieces: append(slices.Clone(p.Pieces), orchMade(map[bool]string{true: "head:songs", false: r.Plan.Never[0]}[r.Plan.Never[0] == "head"], nil, 9))}
			c.settle(&other.Pieces[len(other.Pieces)-1])
			if wrong := r.Plan.judge(&other, c); !strings.Contains(strings.Join(wrong, " "), "a piece is ") && r.Plan.Never[0] != "tool:make_assets" {
				t.Errorf("%s: %s is let through: %q", r.ID, r.Plan.Never[0], wrong)
			}
		}
	}
	for g, in := range groups {
		if in != 3 {
			t.Errorf("group %s isn't in both files", g)
		}
	}
	if len(groups) != 9 {
		t.Errorf("%d groups", len(groups))
	}
}

// The catalogue all models are measured with is kept in the repo, so a run now and one next month are asked the same.
// UPDATE_ORCH_CATALOGUE=1 writes it anew, after which old results can't be compared with new ones.
func TestTheKeptCatalogueWorks(t *testing.T) {
	file := filepath.Join("..", "orchestrator", "catalogue.json")
	if os.Getenv("UPDATE_ORCH_CATALOGUE") != "" {
		b, err := json.MarshalIndent(orchBench(t), "", " ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var c orchCatalogue
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	again, _ := json.MarshalIndent(&c, "", " ")
	if string(again)+"\n" != string(b) {
		t.Error("it doesn't come back as it was")
	}
	p, err := readOrchPlan(orchGood)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.check(&p, nil); len(got) != 1 {
		t.Errorf("the plan that works, but for one check: %q", got)
	}
	if w := c.words(); !strings.Contains(w, "- make_assets(assets = a list of {kind") {
		t.Error("it doesn't say what goes into make_assets' list")
	}
	if w := c.words(); len(w) < 4000 || estimateTokens(w) > 12_000 {
		t.Errorf("its words are %d tokens", estimateTokens(w))
	}
}
