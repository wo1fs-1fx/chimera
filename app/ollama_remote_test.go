package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// remoteOllama is a stand-in Ollama that lists two small models of its own, and for each job Chimera gives a model by
// itself a better one that it only passes on to a server elsewhere. It keeps which models were asked, and for what.
type remoteOllama struct {
	srv   *httptest.Server
	mu    sync.Mutex
	asked []string // the model of each request that has it write, see or number something
	last  map[string]any
}

var remoteModels = []struct {
	name, params, caps string
	size               int64
	remote             bool
}{
	{"gpt-oss:120b-cloud", "116.8B", "completion,tools,thinking", 384, true},
	{"qwen3.8:397b-cloud", "397B", "completion,tools,thinking,vision", 384, true},
	{"qwen3:4b-instruct-cloud", "4B", "completion,tools", 384, true},
	{"qwen3-embedding:0.6b-cloud", "0.6B", "embedding", 384, true},
	{"hydra:1.0", "4B", "completion", 384, true},
	{"mine:14b", "14B", "completion,tools", 9_000_000_000, false},
	{"mine:6b", "6B", "completion", 4_000_000_000, false},
}

func newRemoteOllama(t *testing.T) *remoteOllama {
	o := &remoteOllama{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  string
			Stream *bool
		}
		var raw json.RawMessage
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&raw)
			json.Unmarshal(raw, &req)
		}
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.21"}`))
		case "/api/tags":
			var list []string
			for _, m := range remoteModels {
				where := ""
				if m.remote {
					name, _, _ := strings.Cut(m.name, "-cloud")
					where = fmt.Sprintf(`"remote_model":%q,"remote_host":"https://ollama.com:443",`, name)
				}
				list = append(list, fmt.Sprintf(`{"name":%q,"model":%q,%s"size":%d,"digest":%q,"details":{"parameter_size":%q}}`, m.name, m.name, where, m.size, m.name, m.params))
			}
			fmt.Fprintf(w, `{"models":[%s]}`, strings.Join(list, ","))
		case "/api/show":
			for _, m := range remoteModels {
				if m.name == req.Model {
					fmt.Fprintf(w, `{"capabilities":%s,"model_info":{"general.architecture":"x","x.context_length":131072}}`, mustJSON(strings.Split(m.caps, ",")))
				}
			}
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/chat", "/api/embed", "/api/generate":
			o.mu.Lock()
			o.asked, o.last = append(o.asked, req.Model), map[string]any{}
			json.Unmarshal(raw, &o.last)
			o.mu.Unlock()
			if req.Stream != nil && !*req.Stream {
				w.Write([]byte(`{"message":{"role":"assistant","content":"{\"searches\": []}"},"done":true}`))
				return
			}
			fmt.Fprintf(w, "%s\n%s\n", `{"message":{"role":"assistant","content":"ok"},"done":false}`, mustJSON(endLineOf("stop", 10, 2)))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(o.srv.Close)
	return o
}

// got is which models were asked since the last time, and the newest request.
func (o *remoteOllama) got() ([]string, map[string]any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	asked := o.asked
	o.asked = nil
	return asked, o.last
}

// A model that Ollama only passes on to a server elsewhere, a cloud model, has a chat when a person picks it by name,
// as it always had, but never this computer's tools, and no chat that's Offline. Nothing Chimera chooses by itself
// goes to one: what's asked with Best available, or in a job of Chimera's own, can hold the person's files.
func TestAModelThatRunsElsewhereIsUsedOnlyByItsName(t *testing.T) {
	o := newRemoteOllama(t)
	t.Setenv("HOME", t.TempDir())
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
	a.sysMu.Unlock()
	a.ollama.check()
	ask := func(req chatReq) SessionMessage {
		t.Helper()
		gen, err := a.gens.Start(req)
		if err != nil {
			t.Fatalf("%+v: %v", req, err)
		}
		waitSaved(t, a, gen)
		s, err := a.sessions.Get(gen.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		return s.Messages[len(s.Messages)-1]
	}

	models := a.annotate(a.ollama.State().Models)
	if len(models) != len(remoteModels) {
		t.Fatalf("%d models", len(models))
	}
	for _, m := range models {
		i := slices.IndexFunc(remoteModels, func(r struct {
			name, params, caps string
			size               int64
			remote             bool
		}) bool {
			return r.name == m.Name
		})
		if want := map[bool]string{true: "ollama.com"}[remoteModels[i].remote]; m.Remote != want || autoPick(m) == remoteModels[i].remote || (m.EstTokS > 0) == remoteModels[i].remote {
			t.Errorf("%s: runs on %q (want %q), picked by itself %v, about %v tokens a second here", m.Name, m.Remote, want, autoPick(m), m.EstTokS)
		}
	}

	// The tools: Best available has the best one here, with the files' words. The cloud's biggest has none, even by name.
	folder := chatFolderWith(t, map[string]string{"taxes.txt": "Income 2025: 12345 euros\n"})
	if v := a.ollamaToolsView(models); v.Best != "mine:14b" || v.Models["gpt-oss:120b-cloud"].Why != "runs on ollama.com, so it can't have this computer's tools" || v.Models["mine:14b"].Why != "" {
		t.Errorf("the switch: %s", mustJSON(v))
	}
	ask(chatReq{Message: "What was my income?", ToolsOn: true, Folder: folder})
	if asked, last := o.got(); !slices.Contains(asked, "mine:14b") || slices.ContainsFunc(asked, func(m string) bool { return !strings.HasPrefix(m, "mine:") }) || last["tools"] == nil {
		t.Errorf("with the switch on and Best available: %v, tools %v", asked, last["tools"] != nil)
	}
	ask(chatReq{Message: "What was my income?", ToolsOn: true, Folder: folder, Model: "gpt-oss:120b-cloud", Here: true})
	asked, last := o.got()
	if !slices.Contains(asked, "gpt-oss:120b-cloud") || last["tools"] != nil || strings.Contains(mustJSON(last), "taxes.txt") {
		t.Errorf("by its name: %v, %s", asked, shortened1500(mustJSON(last)))
	}
	if _, err := a.gens.Start(chatReq{Message: "Read this", ToolsOn: true, Model: "gpt-oss:120b-cloud", Here: true, Attachments: []chatAttachment{{Upload: "x", Path: "costs.csv"}}}); err == nil {
		t.Error("it was given a file to read with its tools")
	}

	// Without tools: Best available, here and Offline, and Offline by its name.
	for _, req := range []chatReq{{Message: "Hello there"}, {Message: "Hello there", Offline: true}} {
		ask(req)
		if asked, _ := o.got(); !slices.Contains(asked, "mine:14b") || slices.ContainsFunc(asked, func(m string) bool { return !strings.HasPrefix(m, "mine:") }) {
			t.Errorf("Best available, Offline %v: %v", req.Offline, asked)
		}
	}
	const no = "gpt-oss:120b-cloud runs on ollama.com, not on this computer, so an Offline chat can't use it: pick another model, or Hydra 1.0 in place of Offline (Session, Model)"
	if _, err := a.gens.Start(chatReq{Message: "Hello there", Model: "gpt-oss:120b-cloud", Offline: true}); err == nil || err.Error() != no {
		t.Errorf("Offline, by its name: %v", err)
	}
	// Nor when that isn't known yet as the message is sent, with Ollama still to start.
	if ev := a.runLocalPrompt(context.Background(), submitReq{Model: "gpt-oss:120b-cloud", Messages: []ChatMessage{{Role: "user", Content: "Hello"}}, offline: true}, "", func(genEvent) {}); ev.Type != "error" || ev.Error != no+"." {
		t.Errorf("Offline, by its name, as Ollama comes up: %+v", ev)
	}
	gen := &generation{id: "g", sessionID: "s", status: "running", subs: map[chan genEvent]struct{}{}}
	if a.gens.run(gen, chatReq{Model: "gpt-oss:120b-cloud", Here: true, Offline: true}, []ChatMessage{{Role: "user", Content: "Hello"}}); gen.final == nil || gen.final.Error != no+"." {
		t.Errorf("a reply that got that far: %+v", gen.final)
	}
	if asked, _ := o.got(); len(asked) > 0 {
		t.Errorf("Offline asked %v", asked)
	}

	// The jobs Chimera gives a model by itself. The cloud's are the fastest, once they've been timed.
	for _, r := range remoteModels {
		if r.remote {
			a.perf.Record(r.name, ChatStats{EvalCount: 900, EvalDuration: 1e9})
		}
	}
	models = a.annotate(a.ollama.State().Models)
	for what, has := range map[string]bool{
		"describing pictures": func() bool { _, ok := a.describeModel(); return ok }(),
		"looking at a render": func() bool { _, ok := a.lookModel(); return ok }(),
		"numbering documents": a.docs.embedModel() != "",
		"seeing by itself":    a.picturesRoute(chatReq{}).sees,
	} {
		if has {
			t.Errorf("%s has a model elsewhere", what)
		}
	}
	if m, err := a.compactModel(); err != nil || m.Name != "mine:14b" {
		t.Errorf("summing up: %q %v", m.Name, err)
	}
	if m, _ := a.docs.rerankModel(context.Background()); m != "mine:6b" {
		t.Errorf("sorting passages: %q", m)
	}
	if m, _ := a.skillPicker(context.Background(), "gpt-oss:120b-cloud", 0); m != "" {
		t.Errorf("picking a skill for a chat with one: %q", m)
	}
	if m, ok := fastestChatModel(models); !ok || m.Name != "mine:6b" {
		t.Errorf("reading a Head's options: %q", m.Name)
	}
	if m := smallestChatModel(models); m != "mine:6b" {
		t.Errorf("seeing whether Ollama runs models: %q", m)
	}
	for _, prefer := range []string{"largest", "fastest", "worker"} {
		if m, ok := pickLocalModel(models, "", nil, prefer, helperModel); !ok || !strings.HasPrefix(m.Name, "mine:") {
			t.Errorf("planning, reviewing and steps (%s): %q", prefer, m.Name)
		}
	}
	gen = &generation{id: "g2", sessionID: "s", subs: map[chan genEvent]struct{}{}}
	gen.emit(genEvent{Type: "assigned", Model: "qwen3.8:397b-cloud", Local: true})
	if f := a.gens.newPicFinder(context.Background(), gen, chatReq{}); f.lookerModel() != "" {
		t.Errorf("checking a reply's pictures: %q", f.lookerModel())
	}

	// And what this computer says it's good for.
	var elsewhere []ModelInfo
	for _, m := range models {
		if m.Remote != "" {
			elsewhere = append(elsewhere, m)
		}
	}
	if best := bestFor(DeviceProfile{}, elsewhere); len(best) > 0 {
		t.Errorf("best for %v by models elsewhere", best)
	}
	for _, ti := range a.tools.List() {
		if strings.Contains(ti.Via, "cloud") {
			t.Errorf("%s through %s", ti.Name, ti.Via)
		}
	}
	if help := a.helpItems([]DemandView{{Caps: []string{"vision"}, Unmet: 2}}, models, nil, "off"); slices.ContainsFunc(help, func(h HelpItem) bool { return strings.Contains(h.Model, "cloud") }) {
		t.Errorf("suggested: %s", mustJSON(help))
	}
}

// With another computer's address for Ollama in Settings, its models have chats as they always had, and none of this
// computer's tools: what those read here would go over there with every message.
func TestAnOllamaOnAnotherComputerHasNoToolsHere(t *testing.T) {
	for base, want := range map[string]string{
		"http://127.0.0.1:11434": "", "http://127.0.0.5:1": "", "http://[::1]:11434": "", "http://localhost:11434": "", "http://LocalHost:11434": "",
		"http://192.0.2.7:11434": "192.0.2.7", "http://100.101.102.103:11434": "100.101.102.103", "http://mac-mini.local:11434": "mac-mini.local",
		"https://ollama.example.com:443": "ollama.example.com", "http://[2001:db8::7]:11434": "2001:db8::7",
	} {
		if got := ollamaAway(base); got != want {
			t.Errorf("%s is on %q, want %q", base, got, want)
		}
	}
	own, _ := net.InterfaceAddrs()
	for _, o := range own { // this computer by its address in a network
		if n, ok := o.(*net.IPNet); ok && ollamaAway("http://"+net.JoinHostPort(n.IP.String(), "11434")) != "" {
			t.Errorf("%s is this computer's own", n.IP)
		}
	}

	o := newRemoteOllama(t)
	a, send := toolsApp(t, &toolsOllama{srv: o.srv})
	at := func(base string) { // the stand-in answers for whichever computer that is
		c := NewOllamaClient(base)
		c.hc = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, strings.TrimPrefix(o.srv.URL, "http://"))
		}}}
		a.ollama.mu.Lock()
		a.ollama.client = c
		a.ollama.mu.Unlock()
		a.ollama.check()
	}
	folder := chatFolderWith(t, map[string]string{"taxes.txt": "Income 2025: 12345 euros\n"})
	req := chatReq{Message: "What was my income?", ToolsOn: true, Folder: folder}
	named := req
	named.Model, named.Here = "mine:14b", true
	for base, tools := range map[string]bool{"http://192.0.2.7:11434": false, "http://localhost:11434": true} {
		at(base)
		v := a.ollamaToolsView(a.annotate(a.ollama.State().Models))
		if why, best := v.Models["mine:14b"].Why, v.Best; tools && (why != "" || best != "mine:14b") || !tools && (why != "runs on 192.0.2.7, so it can't have this computer's tools" || best != "") {
			t.Errorf("%s: the switch says %q, best %q", base, why, best)
		}
		for _, r := range []chatReq{req, named} {
			_, m := send(r)
			asked, last := o.got()
			if !slices.Contains(asked, "mine:14b") || m.Content != "ok" || (last["tools"] != nil) != tools || strings.Contains(mustJSON(last), "running on this person's own computer") != tools {
				t.Errorf("%s, %q: %v, tools %v: %s", base, r.Model, asked, last["tools"] != nil, shortened1500(mustJSON(last)))
			}
		}
	}
}

// Lent to the network, such a model runs a step that names it. The hub never picks it, nor does a hub from before it
// was told where one runs, which goes by "by name only"; and no model is told of it among what other computers lend.
func TestAModelThatRunsElsewhereIsLentByItsNameOnly(t *testing.T) {
	o := newRemoteOllama(t)
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.sysMu.Lock()
	a.sys = SysInfo{OS: "macOS", OSVersion: "26.2", Chip: "Apple M4 Max", RAMGB: 64, Cores: 16}
	a.sysMu.Unlock()
	a.ollama.check()
	lent := a.node.lentModels()
	if len(lent) != len(remoteModels) {
		t.Fatalf("%d lent", len(lent))
	}
	for _, m := range lent {
		b, _ := json.Marshal(m)
		if cloud := !strings.HasPrefix(m.Name, "mine:"); strings.Contains(string(b), `"by_name_only":true,"remote":"ollama.com"`) != cloud || strings.Contains(string(b), "by_name_only") != cloud {
			t.Errorf("the network hears %s", b)
		}
	}

	var elsewhere []ModelInfo
	for _, m := range lent {
		if m.Remote != "" {
			elsewhere = append(elsewhere, m)
		}
	}
	h := helperTestHub(t)
	d := lender("fx2", "FX2", "Ana", elsewhere...)
	h.st.Devices["fx2"] = d
	for _, st := range []*hubStep{{}, {Prefer: "largest"}, {Prefer: "fastest"}, {Prefer: "worker"}, {PreferModel: helperModel}, {NeedCaps: []string{"vision"}}} {
		st.Exclude = map[string]bool{}
		if m, _, ok := h.fits(d, st); ok {
			t.Errorf("a step that names no model (%+v) went to %s", st, m)
		}
		if top := h.largestLocked(st); top != 0 {
			t.Errorf("a step waits for a model of %vB elsewhere", top)
		}
	}
	if h.helperFreeLocked(&hubStep{PreferModel: helperModel, Exclude: map[string]bool{}, Created: time.Now()}, nil) {
		t.Error("a step waits for a helper that runs elsewhere")
	}
	if m, _, ok := h.fits(d, &hubStep{Model: "gpt-oss:120b-cloud", Exclude: map[string]bool{}}); !ok || m != "gpt-oss:120b-cloud" {
		t.Errorf("a step that names it: %q %v", m, ok)
	}

	dev := DeviceView{ID: "fx2", Name: "FX2", Online: true, Lending: true, OllamaOK: true, Can: []string{"images"}, Models: elsewhere}
	if c := characterCheckersIn([]DeviceView{dev}, "me", "Ana", false, characterChecker{}); len(c) > 0 {
		t.Errorf("a drawing would be sent to %+v", c)
	}
	if m, ok := jobModel(dev); ok {
		t.Errorf("a job would go to %s", m.Name)
	}
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceID = "http://127.0.0.1:1", "tok", "me" })
	a.node.mu.Lock()
	a.node.snap = &NetSnapshot{Network: NetInfo{Can: chimeraCan}, Devices: []DeviceView{dev}}
	a.node.mu.Unlock()
	if r := a.picturesRoute(chatReq{}); r.sees {
		t.Errorf("a picture with Best available would go to %+v", r)
	}
	// What an engine is told of who can take its jobs, and what jobs it started.
	asked, _, _ := (&toolSet{app: a, engine: "Fake Flash"}).askComputer(context.Background(), toolArgs{Task: "Say hello", Computer: "FX9"})
	ts, b := newJobBench(t, pc("a", "FX1", append([]ModelInfo{j14}, elsewhere...)...))
	b.say = func(submitReq, int) genEvent { return genEvent{Type: "done", Content: "Hello.", Tokens: 3} }
	started, _, bad := toolCall(t, ts, "start_jobs", `{"jobs":[{"name":"one","task":"Say hello"}]}`)
	if !strings.HasPrefix(asked, "FX9 isn't lending in this network right now. Lending now: FX2") || bad || !strings.HasPrefix(started, "One job is started") && !strings.HasPrefix(started, "1 job is started") {
		t.Errorf("asked: %s; started: %s", asked, started)
	}
	for what, w := range map[string]string{"the computers that take jobs": rosterWords([]DeviceView{dev}, nil), "a computer that isn't there": asked, "a job started": started} {
		if strings.Contains(w, "cloud") {
			t.Errorf("%s: an engine is told of it: %s", what, w)
		}
	}
}

func TestWhereAModelRuns(t *testing.T) {
	for _, c := range []struct {
		tag  ollamaTag
		want string
	}{
		{ollamaTag{Name: "qwen3:4b"}, ""},
		{ollamaTag{Name: "my-cloud:7b"}, ""}, // a name says nothing
		{ollamaTag{RemoteModel: "gpt-oss:120b", RemoteHost: "https://ollama.com:443"}, "ollama.com"},
		{ollamaTag{RemoteModel: "x:7b", RemoteHost: "http://100.101.102.103:11434"}, "100.101.102.103"},
		{ollamaTag{RemoteModel: "x:7b", RemoteHost: "other.example"}, "other.example"},
		{ollamaTag{RemoteModel: "x:7b"}, "another computer"},
		{ollamaTag{RemoteHost: "elsew\u202ehere.example\u200b"}, "elsewhere.example"},
	} {
		if got := remoteOf(c.tag); got != c.want {
			t.Errorf("%+v: %q, want %q", c.tag, got, c.want)
		}
	}
}
