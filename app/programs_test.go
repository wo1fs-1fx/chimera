package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestStandInProgram is no test: run with "stand-in" after its flags, this test program is a made-up modeling program's
// server. The words after that say how it is: "old" speaks 2025-11-25 and wants its greeting, "silent" is an old one that
// doesn't answer what it doesn't know, "later" speaks only a version that's yet to come. Each call that changes something
// goes in the file named last.
func TestStandInProgram(t *testing.T) {
	if flag.Arg(0) != "stand-in" {
		t.Skip("a server for the other tests")
	}
	how, log := flag.Arg(1), flag.Arg(2)
	note := func(s string) {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, s)
		f.Close()
	}
	note(fmt.Sprintf("started, a key of Chimera's: %q", os.Getenv("CHIMERA_TEST_KEY")))
	say := func(v any) {
		b, _ := json.Marshal(v)
		os.Stdout.Write(append(b, '\n'))
	}
	fmt.Println("Welcome! (which no server should write here)")
	fmt.Fprintln(os.Stderr, "a line of its log")
	greeted, changes := false, 0
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 64<<20)
	for in.Scan() {
		var m struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Meta      map[string]any `json:"_meta"`
				Version   string         `json:"protocolVersion"`
				Cursor    string         `json:"cursor"`
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil {
			note("not a message: " + in.Text())
			continue
		}
		answer := func(result map[string]any) {
			if how == "new" {
				result["resultType"] = "complete"
			}
			say(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		}
		fail := func(code int, words string, data any) {
			say(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": code, "message": words, "data": data}})
		}
		words := func(s string) map[string]any {
			return map[string]any{"content": []any{map[string]any{"type": "text", "text": s}}}
		}
		if len(m.ID) == 0 {
			note("told " + m.Method)
			greeted = greeted || m.Method == "notifications/initialized"
			continue
		}
		if how == "later" {
			fail(-32022, "Unsupported protocol version", map[string]any{"supported": []string{"2031-01-01"}})
			continue
		}
		if how == "new" && m.Params.Meta["io.modelcontextprotocol/protocolVersion"] != mcpVersion {
			fail(-32602, "no version", nil)
			continue
		}
		if how != "new" && !greeted && m.Method != "initialize" {
			if how != "silent" {
				fail(-32602, "Invalid request parameters", "")
			}
			continue
		}
		switch m.Method {
		case "server/discover":
			answer(map[string]any{"supportedVersions": []string{mcpVersion}, "capabilities": map[string]any{"tools": map[string]any{}}})
		case "initialize":
			say(map[string]any{"jsonrpc": "2.0", "id": "its-own", "method": "ping"})
			answer(map[string]any{"protocolVersion": m.Params.Version, "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "x", "version": "1"}})
		case "tools/list":
			tool := func(name, what, props string, looks bool) map[string]any {
				return map[string]any{"name": name, "description": what, "annotations": map[string]any{"readOnlyHint": looks},
					"inputSchema": json.RawMessage(`{"type": "object", "properties": {` + props + `}}`)}
			}
			if m.Params.Cursor == "" {
				answer(map[string]any{"nextCursor": "2", "tools": []any{
					tool("count_petals", "Counts the petals of a flower.", "", true), tool("list_objects", "Lists the scene's objects.", "", true),
					tool("render_to", "Renders the scene to a file.", `"file": {"type": "string"}, "size": {"type": "integer", "minimum": 16}`, true),
					"an odd one", tool("bad name\n", "x", "", true)}})
				continue
			}
			note("listed")
			answer(map[string]any{"tools": []any{tool("run_code", "Runs code.", `"code": {"type": "string"}`, false), tool("run_far", "Runs code far away.", "", false),
				tool("sleep", "Sleeps.", "", true), tool("fall_over", "Ends.", "", true), tool("huge", "Says too much.", "", true)}})
		case "tools/call":
			switch m.Params.Name {
			case "list_objects":
				answer(map[string]any{"content": []any{map[string]any{"type": "text", "text": "Cube, Lamp"}, map[string]any{"type": "image", "mimeType": "image/png", "data": "UE5H"},
					map[string]any{"type": "audio", "data": "x"}}})
			case "render_to", "run_code":
				changes++
				note(fmt.Sprintf("%s %v", m.Params.Name, m.Params.Arguments))
				if m.Params.Arguments["code"] == "wrong" {
					answer(words(`{"status": "error", "message": "no such object"}`))
					continue
				}
				at, _ := json.Marshal(m.Params.Arguments["file"]) // where it rendered to, as Blender's server says it
				answer(words(fmt.Sprintf(`{"status": "ok", "filepath": %s, "result": {"changes": %d}}`, at, changes)))
			case "sleep":
				note("asleep")
			case "fall_over":
				os.Exit(3)
			case "huge":
				b := []byte(strings.Repeat("x", 1<<20))
				for {
					if _, err := os.Stdout.Write(b); err != nil {
						os.Exit(0)
					}
				}
			default:
				fail(-32602, "Unknown tool: "+m.Params.Name, nil)
			}
		default:
			fail(-32601, "Method not found", nil)
		}
	}
	note("ended")
	os.Exit(0)
}

// madeUpProgram is that server as a program Chimera knows, and what it noted.
func madeUpProgram(t *testing.T, how string) (outsideProgram, func() string) {
	t.Helper()
	me, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "log")
	return outsideProgram{ID: "modeler", Name: "Modeler", Server: map[string][]string{thisSystem(): {me}}, Args: []string{"-test.run=^TestStandInProgram$", "stand-in", how, log},
			About: []string{"modeler", "render"}, First: []string{"list_objects", "run_code"}, Looks: []string{"list_objects", "sleep", "fall_over", "huge"}, Never: []string{"run_far"}},
		func() string { b, _ := os.ReadFile(log); return string(b) }
}

// Both kinds of servers are spoken with: the new one, the old ones that want a greeting, whether or not they answer the
// question which they are. One that speaks neither is said to.
func TestServersOfBothKinds(t *testing.T) {
	was := mcpProbeWait
	t.Cleanup(func() { mcpProbeWait = was })
	t.Setenv("CHIMERA_TEST_KEY", "secret")
	for _, how := range []string{"new", "old", "silent", "later"} {
		if mcpProbeWait = was; how == "silent" {
			mcpProbeWait = time.Second
		}
		p, noted := madeUpProgram(t, how)
		m, err := startMCP(context.Background(), append([]string{p.at()}, p.Args...), programEnv(), t.TempDir())
		if how == "later" {
			if err == nil || !strings.Contains(err.Error(), "2031-01-01") {
				t.Errorf("later: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", how, err)
		}
		if m.modern.Load() != (how == "new") {
			t.Errorf("%s: taken for the other kind", how)
		}
		tools, err := m.tools(context.Background())
		if err != nil || len(tools) != 9 || !tools[1].Annotations.ReadOnly {
			t.Errorf("%s: %v, %d tools", how, err, len(tools))
		}
		said, err := m.call(context.Background(), "list_objects", nil)
		if err != nil || said.Failed || said.Words != "Cube, Lamp\n(audio, which can't be used here)" || len(said.Pictures) != 1 || string(said.Pictures[0].Data) != "PNG" {
			t.Errorf("%s: %+v, %v", how, said, err)
		}
		if _, err := m.call(context.Background(), "nothing", nil); err == nil || err.Error() != "Unknown tool: nothing" {
			t.Errorf("%s: %v", how, err)
		}
		m.stop()
		if s := noted(); !m.ended() || !strings.HasSuffix(s, "ended\n") || strings.Contains(s, "secret") || strings.Contains(s, "not a message") || strings.Contains(s, "initialized") != (how != "new") {
			t.Errorf("%s: it noted %s", how, s)
		}
		if _, err := m.call(context.Background(), "list_objects", nil); !errors.Is(err, errMCPEnded) {
			t.Errorf("%s: once it has ended: %v", how, err)
		}
	}
}

// Nothing of a program is started until the person switches it on, a tool that isn't known to only look is asked about
// each time, and nobody else than the person's own reply gets one.
func TestAProgramAsksBeforeItChangesAnything(t *testing.T) {
	a, gen, ask := askingReply(t)
	p, noted := madeUpProgram(t, "old")
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	ctx := context.Background()
	if _, err := a.programs.Call(ctx, ask, "modeler/list_objects", nil, ""); err == nil || !strings.Contains(err.Error(), "isn't switched on") {
		t.Errorf("off: %v", err)
	}
	if noted() != "" {
		t.Error("it was started before the person said so")
	}
	if err := a.programs.Switch("modeler", true); err != nil {
		t.Fatal(err)
	}
	if again := NewProgramStore(a.dataDir); again.on["modeler"] != p.at() {
		t.Errorf("kept: %v", again.on)
	}
	for _, none := range []*permits{nil, {app: a}} {
		if _, err := a.programs.Call(ctx, none, "modeler/list_objects", nil, ""); !errors.Is(err, errNobodyHere) {
			t.Errorf("with nobody there: %v", err)
		}
	}
	if said, err := a.programs.Call(ctx, ask, "modeler/list_objects", nil, ""); err != nil || !strings.HasPrefix(said.Words, "Cube") {
		t.Errorf("a look: %+v, %v", said, err)
	}
	for id, want := range map[string]string{"modeler/run_far": "has no tool", "modeler/nope": "has no tool", "painter/x": "no program"} {
		if _, err := a.programs.Call(ctx, ask, id, nil, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", id, err)
		}
	}
	if _, err := a.programs.Call(ctx, ask, "modeler/render_to", orchArgs{"file": "a.png", "size": 2, "glow": 1}, ""); err == nil || !strings.Contains(err.Error(), "takes nothing called glow") {
		t.Errorf("wrong arguments: %v", err)
	}

	_, ch := gen.Subscribe()
	type got struct {
		said mcpSaid
		err  error
	}
	call := func(id string, args orchArgs, answer func(*Ask)) got {
		t.Helper()
		done := make(chan got, 1)
		go func() {
			said, err := a.programs.Call(ctx, ask, id, args, "to see it")
			done <- got{said, err}
		}()
		q := nextAsk(t, ch)
		answer(q)
		return <-done
	}
	say := func(yes bool) func(*Ask) {
		return func(q *Ask) {
			if code, body := answerIt(t, a, fmt.Sprintf(`{"ask": %q, "yes": %v}`, q.ID, yes), false); code != 200 {
				t.Errorf("%d %s", code, body)
			}
		}
	}
	// Its server calls it "read only", and it writes a file.
	r := call("modeler/render_to", orchArgs{"file": "/Users/alex/<a>.png", "size": 64}, func(q *Ask) {
		if q.Title != "Use render_to in Modeler?" || !strings.Contains(q.Code, `"file": "/Users/alex/<a>.png"`) || q.Why != "to see it" || q.Chat != "" || q.Always != "" {
			t.Errorf("the question: %+v", q)
		}
		say(false)(q)
	})
	if !errors.Is(r.err, errSaidNo) || strings.Contains(noted(), "render_to") {
		t.Errorf("a no: %v, %s", r.err, noted())
	}
	r = call("modeler/run_code", orchArgs{"code": "add(\n\"cube\")"}, func(q *Ask) {
		if q.Code != "add(\n\"cube\")" {
			t.Errorf("the code: %q", q.Code)
		}
		say(true)(q)
	})
	if r.err != nil || r.said.Failed || !strings.Contains(noted(), "run_code map[code:add(") {
		t.Errorf("a yes: %+v, %s", r, noted())
	}
	// Asked again for the next one; and one that says in its answer alone that it went wrong did.
	if r = call("modeler/run_code", orchArgs{"code": "wrong"}, say(true)); r.err != nil || !r.said.Failed {
		t.Errorf("one that goes wrong: %+v", r)
	}
	// Switched off while the person is asked.
	r = call("modeler/run_code", orchArgs{"code": "late"}, func(q *Ask) {
		if err := a.programs.Switch("modeler", false); err != nil {
			t.Error(err)
		}
		say(true)(q)
	})
	if r.err == nil || !strings.Contains(r.err.Error(), "isn't switched on") || strings.Contains(noted(), "late") {
		t.Errorf("switched off meanwhile: %v", r.err)
	}
	if s := noted(); strings.Count(s, "started") != 1 || !strings.HasSuffix(s, "ended\n") {
		t.Errorf("one server, which ended: %s", s)
	}

	// Another program at another place needs a yes of its own.
	a.programs.on["modeler"] = "/somewhere/else"
	if a.programs.use(&a.programs.knows[0]) != "" {
		t.Error("a yes for another place counts here")
	}
}

// A server that hangs, ends or never stops talking keeps nobody waiting, and the next call gets a new one.
func TestAServerThatMisbehaves(t *testing.T) {
	a, _, ask := askingReply(t)
	p, noted := madeUpProgram(t, "new")
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	was := programCallMost
	t.Cleanup(func() { programCallMost = was })
	if err := a.programs.Switch("modeler", true); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	fine := func(after string) {
		t.Helper()
		if _, err := a.programs.Call(ctx, ask, "modeler/list_objects", nil, ""); err != nil {
			t.Errorf("after %s: %v", after, err)
		}
	}
	fine("nothing")
	programCallMost = 300 * time.Millisecond
	if _, err := a.programs.Call(ctx, ask, "modeler/sleep", nil, ""); err == nil || !strings.Contains(err.Error(), "took longer") {
		t.Errorf("one that hangs: %v", err)
	}
	programCallMost = was
	fine("one that hung")
	if s := noted(); !strings.Contains(s, "told notifications/cancelled") {
		t.Errorf("it wasn't called off: %s", s)
	}
	for _, tool := range []string{"fall_over", "huge"} {
		if _, err := a.programs.Call(ctx, ask, "modeler/"+tool, nil, ""); err == nil || !strings.Contains(err.Error(), "ended") {
			t.Errorf("%s: %v", tool, err)
		}
		fine(tool)
	}
	if n := strings.Count(noted(), "started"); n != 3 {
		t.Errorf("%d servers", n)
	}
}

// A server that takes all the memory there is is ended before the computer goes down with it, and the next call gets a new one.
func TestAProgramsServerCantTakeAllTheMemory(t *testing.T) {
	mem := newMadeUpMemory(t)
	a, _, ask := askingReply(t)
	p, noted := madeUpProgram(t, "new")
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	if err := a.programs.Switch("modeler", true); err != nil {
		t.Fatal(err)
	}
	call := func(tool string) error {
		_, err := a.programs.Call(t.Context(), ask, "modeler/"+tool, nil, "")
		return err
	}
	if err := call("list_objects"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- call("sleep") }()
	waitFor(t, "the call", func() bool { return strings.Contains(noted(), "asleep") })
	mem.out.Store(90)
	mem.short.Store(true)
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "its server ended: it took more memory than this computer has") {
			t.Errorf("the call hears: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("it goes on taking memory")
	}
	mem.short.Store(false)
	mem.out.Store(0)
	if err := call("list_objects"); err != nil || strings.Count(noted(), "started") != 2 {
		t.Errorf("the next call: %v, %d servers", err, strings.Count(noted(), "started"))
	}
}

// Switched off, a program is let go of at once, also in the middle of a call; who waits for it gets none of it either. And
// while it's busy, a new request's catalogue doesn't wait for it.
func TestAProgramIsLetGoOfAtOnce(t *testing.T) {
	a, _, ask := askingReply(t)
	p, noted := madeUpProgram(t, "new")
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	was := programTurnMost
	t.Cleanup(func() { programTurnMost = was })
	programTurnMost = 200 * time.Millisecond
	call := func(tool string) chan error {
		done := make(chan error, 1)
		go func() {
			_, err := a.programs.Call(context.Background(), ask, "modeler/"+tool, nil, "")
			done <- err
		}()
		return done
	}
	ended := func(what string, done chan error, says string) {
		t.Helper()
		select {
		case err := <-done:
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("%s: %v", what, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: it goes on", what)
		}
	}
	for i, end := range []func(){func() {
		if err := a.programs.Switch("modeler", false); err != nil {
			t.Error(err)
		}
	}, a.programs.Stop} { // the second as Chimera quits
		if err := a.programs.Switch("modeler", true); err != nil {
			t.Fatal(err)
		}
		busy := call("sleep")
		waitFor(t, "the call", func() bool { return strings.Count(noted(), "asleep") == i+1 })
		c := &orchCatalogue{Here: "Workshop"}
		start := time.Now()
		a.addPrograms(context.Background(), c, pluginScope{}, "Render a gate")
		if took := time.Since(start); took > 3*time.Second || len(c.Outside) > 0 || !slices.Equal(c.NotNow, []string{"Modeler (busy with something else)"}) {
			t.Errorf("a request meanwhile: %s, %v, %v", took, c.Outside, c.NotNow)
		}
		waits := call("list_objects")
		time.Sleep(100 * time.Millisecond)
		end()
		ended("the call", busy, "switched off")
		ended("the one that waited", waits, "isn't switched on")
		waitFor(t, "its server's end", func() bool { return strings.Count(noted(), "ended\n") == i+1 })
		if n := strings.Count(noted(), "started"); n != i+1 {
			t.Errorf("%d servers, not %d", n, i+1)
		}
	}
	// A yes that's gone by the time its server would be started doesn't start one.
	s := NewProgramStore(a.dataDir)
	l := s.liveAt("modeler", p.at())
	if l == nil || s.liveAt("modeler", "/somewhere/else") != nil || s.liveAt("painter", p.at()) != nil {
		t.Fatal("a server is there for the yes at that place alone")
	}
	l.over()
	if err := l.ready(context.Background(), append([]string{p.at()}, p.Args...), nil); err == nil || l.server != nil || strings.Count(noted(), "started") != 2 {
		t.Errorf("it was started though it's off: %v, %s", err, noted())
	}
}

// A catalogue holds a few tools of an open program that's switched on, for a request about such work.
func TestACatalogueHoldsAFewOfAProgramsTools(t *testing.T) {
	a, _, _ := askingReply(t)
	p, noted := madeUpProgram(t, "new")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	p.Port = l.Addr().(*net.TCPAddr).Port
	a.programs.knows = []outsideProgram{p}
	t.Cleanup(a.programs.Stop)
	look := func(scope pluginScope, request string) (*orchCatalogue, []string) {
		c := &orchCatalogue{Here: "Workshop"}
		a.addPrograms(context.Background(), c, scope, request)
		var ids []string
		for _, o := range c.Outside {
			ids = append(ids, o.id())
		}
		return c, ids
	}
	const about = "Render my flower and count its petals"
	if _, ids := look(pluginScope{}, about); len(ids) > 0 {
		t.Errorf("off: %v", ids)
	}
	if err := a.programs.Switch("modeler", true); err != nil {
		t.Fatal(err)
	}
	for what, s := range map[string]pluginScope{"Write me a poem": {}, about: {Target: "another"}} {
		if _, ids := look(s, what); len(ids) > 0 {
			t.Errorf("%s: %v", what, ids)
		}
	}
	if noted() != "" {
		t.Error("it was started for nothing")
	}
	c, ids := look(pluginScope{}, about)
	if !slices.Equal(ids, []string{"modeler/list_objects", "modeler/run_code", "modeler/count_petals"}) {
		t.Errorf("offered: %v", ids)
	}
	// Its word that it only looks counts for a tool Chimera knows as one.
	if len(c.Outside) == 3 && (!c.Outside[0].Reads || c.Outside[1].Reads || c.Outside[2].Reads) {
		t.Errorf("%+v", c.Outside)
	}
	plan, err := readOrchPlan(`{"pieces": [{"id": "a", "by": "tool", "tool": "modeler/run_code", "args": {"code": "add()"}, "checks": {"kind": "length", "min": 1}}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if wrong := c.check(&plan, nil); len(wrong) > 0 {
		t.Error(wrong.words())
	}
	l.Close()
	if c, ids := look(pluginScope{}, about); len(ids) > 0 || !slices.Equal(c.NotNow, []string{"Modeler (not open, or its MCP add-on is off)"}) {
		t.Errorf("closed: %v, %v", ids, c.NotNow)
	}
}

// Blender's own card agrees with itself, and the switch works from the page.
func TestBlendersCard(t *testing.T) {
	p := ownPrograms[0]
	for _, n := range p.Looks {
		if slices.Contains(p.Never, n) || strings.Contains(n, "execute") || strings.Contains(n, "render") || strings.Contains(n, "jump") {
			t.Errorf("%s isn't one that only looks", n)
		}
	}
	a, _, _ := askingReply(t)
	mine, _ := madeUpProgram(t, "new")
	a.programs.knows = []outsideProgram{mine, {ID: "gone", Name: "Gone"}}
	mux := http.NewServeMux()
	a.programRoutes(mux)
	do := func(method, path, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	if code, body := do("GET", "/api/programs", ""); code != 200 || !strings.Contains(body, `"on":false`) || strings.Contains(body, `"on":true`) {
		t.Errorf("%d %s", code, body)
	}
	if code, body := do("POST", "/api/programs/modeler", `{"on": true}`); code != 200 || !strings.Contains(body, `"on":true`) {
		t.Errorf("%d %s", code, body)
	}
	for path, body := range map[string]string{"/api/programs/gone": `{"on": true}`, "/api/programs/nope": `{"on": true}`, "/api/programs/modeler": `{}`} {
		if code, _ := do("POST", path, body); code != 404 && code != 400 {
			t.Errorf("%s: %d", path, code)
		}
	}
}

// CHIMERA_TEST_OPEN_BLENDER is a Blender (5.1 or newer) that this opens a window of its own with: a new scene, its first
// settings and the MCP add-on that's installed for it. A plan has the objects listed, a crate added and a picture taken,
// as a request would, and a no changes nothing. CHIMERA_TEST_KEEP is a folder for the picture.
func TestARealBlenderWithItsServer(t *testing.T) {
	blender, p := os.Getenv("CHIMERA_TEST_OPEN_BLENDER"), &ownPrograms[0]
	if blender == "" || p.at() == "" {
		t.Skip("CHIMERA_TEST_OPEN_BLENDER isn't set, or Blender's server isn't here")
	}
	open := func() bool { return portBusy(p.Port) }
	if open() {
		t.Fatal("a Blender listens already, and what's open in it may be the person's")
	}
	cmd := exec.Command(blender, "--factory-startup", "--online-mode", "--no-window-focus", "--window-geometry", "60", "60", "1200", "800", "--python-expr",
		"import bpy\nbpy.context.preferences.view.show_splash = False\nbpy.ops.preferences.addon_enable(module='bl_ext.user_default.mcp')")
	cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir()) // where it puts the scene it's closed with
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	waitFor(t, "Blender to listen", open)

	const code = "import bpy\nbpy.ops.mesh.primitive_cube_add(size=1.5, location=(2.6, -1.2, 0.75))\nbpy.context.object.name = 'Crate'\nresult = {'made': bpy.context.object.name}"
	quoted, _ := json.Marshal(code)
	r, _, m := orchRunBench(t, `{"title": "A crate", "pieces": [
	 {"id": "before", "by": "tool", "tool": "blender/get_objects_summary", "checks": [{"kind": "has", "words": ["Cube", "Camera", "Light"]}, {"kind": "lacks", "words": ["Crate"]}]},
	 {"id": "crate", "by": "tool", "tool": "blender/execute_blender_code", "args": {"code": `+string(quoted)+`}, "depends_on": ["before"], "checks": [{"kind": "has", "words": ["Crate"]}]},
	 {"id": "after", "by": "tool", "tool": "blender/get_objects_summary", "depends_on": ["crate"], "checks": [{"kind": "has", "words": ["Crate"]}]},
	 {"id": "view", "by": "tool", "tool": "blender/get_screenshot_of_area_as_image", "args": {"area_ui_type": "VIEW_3D"}, "makes": ["view.png"], "depends_on": ["after"], "checks": [{"kind": "picture", "min": 400}]}],
	 "build": {"makes": "crate.md", "checks": [{"kind": "has", "words": ["view.png"]}]}}`, "Write crate.md: what's in the scene now, and `view.png` under it.")
	r.req.Text = "Put a crate beside the cube in my Blender scene and show me the view."
	a := r.app
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	a.gens.mu.Lock()
	a.gens.gens[gen.id] = gen
	a.gens.mu.Unlock()
	r.permits = &permits{app: a, gen: gen, chat: sess.ID}
	t.Cleanup(a.programs.Stop)
	if err := a.programs.Switch(p.ID, true); err != nil {
		t.Fatal(err)
	}
	a.addPrograms(t.Context(), r.cat, pluginScope{}, r.req.Text)
	_, ch := gen.Subscribe()
	asked, yes := make(chan *Ask, 9), atomic.Bool{}
	yes.Store(true)
	go func() { // the person
		for ev := range ch {
			if ev.Type == "ask" && ev.Ask != nil {
				asked <- ev.Ask
				answerIt(t, a, fmt.Sprintf(`{"ask": %q, "yes": %v}`, ev.Ask.ID, yes.Load()), false)
			}
		}
	}()
	line, err := r.before(t.Context())
	if err != nil {
		t.Fatal(err, r.rec.Tries)
	}
	for _, d := range r.done {
		if d.State != pieceDone {
			t.Errorf("%s: %s, %s\n%s", d.ID, d.State, d.Why, truncate(d.Answer, 600))
		}
		t.Logf("%s: %s in %.1f s: %s", d.ID, d.State, d.Secs, truncate(d.Answer, 300))
	}
	if len(asked) != 1 {
		t.Errorf("%d questions, and only the code can change anything", len(asked))
	} else if q := <-asked; q.Code != code || q.Title != "Use execute_blender_code in Blender?" {
		t.Errorf("the question: %+v", q)
	}
	if !strings.Contains(line, "view.png") || !strings.Contains(line, "Crate") {
		t.Errorf("the build hears:\n%s", line)
	}
	if talk := m.asked[0]; !strings.Contains(talk[len(talk)-1].Content, "- blender/execute_blender_code(code): ") {
		t.Error("the model isn't told of Blender's tools")
	}
	if at := os.Getenv("CHIMERA_TEST_KEEP"); at != "" {
		b, _ := os.ReadFile(filepath.Join(r.ts.folder, "view.png"))
		if err := os.WriteFile(filepath.Join(at, "view.png"), b, 0o644); err != nil {
			t.Error(err)
		}
	}

	call := func(tool string, args orchArgs) (mcpSaid, error) {
		return a.programs.Call(t.Context(), r.permits, p.ID+"/"+tool, args, "")
	}
	if said, err := call("execute_blender_code", orchArgs{"code": "import bpy\nresult = {'at': bpy.data.objects['Barrel'].name}"}); err != nil || !said.Failed || !strings.Contains(said.Words, "Barrel") {
		t.Errorf("code that goes wrong: %+v, %v", said, err)
	}
	yes.Store(false)
	if _, err := call("execute_blender_code", orchArgs{"code": "import bpy\nbpy.data.objects.remove(bpy.data.objects['Crate'])"}); !errors.Is(err, errSaidNo) {
		t.Errorf("a no: %v", err)
	}
	if said, err := call("get_objects_summary", nil); err != nil || !strings.Contains(said.Words, "Crate") {
		t.Errorf("after the no: %+v, %v", said, err)
	}
}
