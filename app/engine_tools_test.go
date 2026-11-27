package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// toolFolder is a chat's folder with a bit of everything, and a folder outside it.
func toolFolder(t *testing.T) (folder, outside string) {
	t.Helper()
	root := t.TempDir()
	folder, outside = filepath.Join(root, "chat"), filepath.Join(root, "elsewhere")
	write := func(rel string, data []byte) {
		p := filepath.Join(folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.txt", []byte("line one\nline two\r\nline three\n"))
	var big strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&big, "const x%d = %d; // hello %d\n", i, i, i)
	}
	write("src/big.js", []byte(big.String()))
	write("src/min.js", []byte("var a=1;"+strings.Repeat("b=2;", 1000)+"\nend\n"))
	write("src/main.js", []byte("import * as THREE from 'three';\nconst renderer = new THREE.WebGLRenderer();\n"))
	write("logo.png", pngOf(t, cutout(40, 20)))
	write("drawing.svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><rect width="10" height="10"/></svg>`))
	for i := 0; i < 6; i++ {
		write(fmt.Sprintf("spin/f%02d.png", i), pngOf(t, flat(8, 8, color.NRGBA{200, 90, 20, 255})))
	}
	write("about.docx", zipOf(t, map[string]string{"word/document.xml": `<w:document><w:body><w:p><w:r><w:t>Acme Rentals</w:t></w:r></w:p><w:p><w:r><w:t>Lifts &amp; loaders</w:t></w:r></w:p></w:body></w:document>`}))
	write("model.obj", []byte("o Box\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n"))
	write("blob.bin", []byte{0, 1, 2, 3, 0, 0, 7})
	write(".hidden/secret.txt", []byte("secret words"))
	write(".env", []byte("TOKEN=hidden"))
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside words"), 0o644)
	if err := os.Symlink(outside, filepath.Join(folder, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(folder, "src", "main.js"), filepath.Join(folder, "inner.js")); err != nil {
		t.Fatal(err)
	}
	return folder, outside
}

func toolCall(t *testing.T, ts *toolSet, name string, args string) (string, string, bool) {
	t.Helper()
	return ts.run(context.Background(), name, json.RawMessage(args))
}

// The tools read only inside the chat's folder, and say plainly what they can't do.
func TestToolsReadOnlyInsideTheChatsFolder(t *testing.T) {
	folder, outside := toolFolder(t)
	ts := &toolSet{app: &App{}, engine: "Fake Flash", folder: folder}

	// list_files: what's there, a numbered run as one line, hidden files and links out left out.
	res, shown, bad := toolCall(t, ts, "list_files", `{}`)
	for _, want := range []string{"This chat's folder (" + folder + ") holds", "- `notes.txt`: text, plain text,", "3 lines",
		"- `src/` (folder): 3 files", "- `spin/` (folder): 6 files", "- `logo.png`: picture, PNG, 40 × 20, transparent background",
		"- `about.docx`: document, Word", "- `model.obj`: 3D model, OBJ", "- `inner.js`"} {
		if !strings.Contains(res, want) {
			t.Errorf("the listing lacks %q:\n%s", want, res)
		}
	}
	for _, not := range []string{".hidden", ".env", "`out", "secret"} {
		if strings.Contains(res, not) {
			t.Errorf("the listing has %q:\n%s", not, res)
		}
	}
	if bad || !strings.HasPrefix(shown, "Listed the chat's folder: ") {
		t.Fatalf("shown %q bad %v", shown, bad)
	}
	res, _, _ = toolCall(t, ts, "list_files", `{"path": "spin"}`)
	if !strings.Contains(res, "- `spin/f00.png` to `spin/f05.png`: 6 pictures, PNG, 8 × 8") {
		t.Fatalf("the run isn't one line:\n%s", res)
	}
	res, shown, _ = toolCall(t, ts, "list_files", `{"recursive": "true"}`)
	if !strings.Contains(res, "- `src/big.js`") || !strings.Contains(res, "- `spin/f00.png` to `spin/f05.png`") || strings.Contains(res, "secret") || !strings.Contains(shown, "all the way down") {
		t.Fatalf("recursive (%s):\n%s", shown, res)
	}
	if res, _, bad := toolCall(t, ts, "list_files", `{"path": "srcc"}`); !bad || !strings.Contains(res, "There's no `srcc` in this chat's folder. Close to it: `src/`") {
		t.Fatalf("a missing folder: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "list_files", `{"path": "notes.txt"}`); !bad || !strings.Contains(res, "is a file, not a folder") {
		t.Fatalf("a file listed: %q", res)
	}

	// read_file: all of a short file, a stretch of a long one, a long line cut, a Word file's words.
	res, shown, bad = toolCall(t, ts, "read_file", `{"path": "notes.txt"}`)
	if bad || res != "`notes.txt` (plain text, 3 lines, all of it):\nline one\nline two\nline three\n" || shown != "Read `notes.txt` (3 lines)" {
		t.Fatalf("read %q (%s)", res, shown)
	}
	res, shown, _ = toolCall(t, ts, "read_file", `{"path": "./src/big.js", "start_line": 401, "max_lines": "100"}`)
	if !strings.HasPrefix(res, "`src/big.js` (JavaScript, 5,000 lines), lines 401 to 500:\nconst x401 = 401;") ||
		!strings.HasSuffix(res, "const x500 = 500; // hello 500\n[Chimera: 4,500 lines more after these; read on with start_line 501.]") ||
		shown != "Read `src/big.js`, lines 401 to 500 of 5,000" {
		t.Fatalf("a stretch: %s … %s (%s)", res[:120], res[len(res)-120:], shown)
	}
	res, _, _ = toolCall(t, ts, "read_file", `{"path": "src/big.js", "max_lines": 5000}`)
	if !strings.Contains(res, "lines 1 to 1,") || !strings.Contains(res, " more after these (stopped there to keep it short); read on with start_line 1") || len(res) > toolResultMax {
		t.Fatalf("over what a call gives back (%d characters): %s … %s", len(res), res[:80], res[len(res)-200:])
	}
	if res, _, _ := toolCall(t, ts, "read_file", `{"path": "src/big.js", "start_line": 4990, "max_lines": 5000}`); !strings.Contains(res, "lines 4,990 to 5,000:") || strings.Contains(res, "[Chimera:") {
		t.Fatalf("the end of a long file: %s", res)
	}
	res, _, _ = toolCall(t, ts, "read_file", `{"path": "src/min.js"}`)
	if !strings.Contains(res, " … [2,008 more characters on this line]\nend\n") {
		t.Fatalf("a long line: %s", res[len(res)-200:])
	}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path": "about.docx"}`); bad || !strings.Contains(res, "a Word file's words") || !strings.Contains(res, "Acme Rentals\nLifts & loaders\n") {
		t.Fatalf("a Word file: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path": "model.obj", "start_line": 2, "max_lines": 1}`); bad || !strings.Contains(res, "`model.obj` (OBJ, 5 lines), lines 2 to 2:\nv 0 0 0\n") {
		t.Fatalf("an OBJ: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path": "drawing.svg"}`); bad || !strings.Contains(res, "<rect") {
		t.Fatalf("an SVG: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "read_file", `{"path": "inner.js"}`); bad || !strings.Contains(res, "WebGLRenderer") {
		t.Fatalf("a link that stays inside: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "read_file", fmt.Sprintf(`{"path": %q}`, filepath.Join(folder, "notes.txt"))); bad || !strings.Contains(res, "line two") {
		t.Fatalf("its full path in the folder: %q", res)
	}
	for args, want := range map[string]string{
		`{"path": "logo.png"}`:                   "isn't text (it's a picture, PNG, 40 × 20, transparent background",
		`{"path": "blob.bin"}`:                   "isn't text",
		`{"path": "src"}`:                        "`src/` is a folder: list it with list_files",
		`{"path": "../elsewhere/secret.txt"}`:    "is hidden or leads out of this chat's folder",
		`{"path": "out/secret.txt"}`:             "is hidden or leads out of this chat's folder",
		`{"path": ".env"}`:                       "is hidden or leads out",
		`{"path": ".hidden/secret.txt"}`:         "is hidden or leads out",
		`{"path": "/etc/hosts"}`:                 "is outside this chat's folder",
		`{"path": "~/secret.txt"}`:               "is outside this chat's folder",
		`{"path": "notes.text"}`:                 "There's no `notes.text` in this chat's folder. Close to it: `notes.txt`",
		`{"path": "notes.txt", "start_line": 9}`: "has 3 lines, so there's nothing from line 9 on",
		`{}`:                                     "Say which file",
		`{"path": 3`:                             "its arguments couldn't be read",
	} {
		res, _, bad := toolCall(t, ts, "read_file", args)
		if !bad || !strings.Contains(res, want) {
			t.Errorf("read_file %s: %q, want %q", args, res, want)
		}
		if strings.Contains(res, "outside words") || strings.Contains(res, "secret words") || strings.Contains(res, "TOKEN") {
			t.Fatalf("read_file %s read what it mustn't: %q", args, res)
		}
	}
	if res, _, _ := toolCall(t, ts, "read_file", fmt.Sprintf(`{"path": %q}`, filepath.Join(outside, "secret.txt"))); !strings.Contains(res, "is outside this chat's folder") {
		t.Fatalf("a full path outside: %q", res)
	}

	// search_files: lines with their numbers, a regular expression, nothing found, a stretch of the folder.
	res, shown, bad = toolCall(t, ts, "search_files", `{"text": "RENDERER"}`)
	if bad || !strings.Contains(res, "src/main.js:2: const renderer = new THREE.WebGLRenderer();") || strings.Contains(res, "secret") || !strings.Contains(shown, "1 match in 1 file") {
		t.Fatalf("search (%s): %s", shown, res)
	}
	res, _, _ = toolCall(t, ts, "search_files", `{"text": "hello 49[0-9]{2}$", "regex": true, "path": "src"}`)
	if !strings.HasPrefix(res, "100 matches for") || !strings.Contains(res, "src/big.js:4900: const x4900 = 4900; // hello 4900") {
		t.Fatalf("a regular expression: %s", res[:200])
	}
	res, _, _ = toolCall(t, ts, "search_files", `{"text": "hello"}`)
	if !strings.HasPrefix(res, "200 matches for \"hello\" in 1 file:") || !strings.Contains(res, "the search stopped at 200 matches") {
		t.Fatalf("over the most matches: %s … %s", res[:100], res[len(res)-200:])
	}
	if res, _, bad := toolCall(t, ts, "search_files", `{"text": "zebra"}`); bad || !strings.HasPrefix(res, "No line in this chat's folder has \"zebra\"") {
		t.Fatalf("nothing found: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "search_files", `{"text": "secret"}`); bad || strings.Contains(res, "secret words") || strings.Contains(res, "outside words") {
		t.Fatalf("searched what it mustn't: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "search_files", `{"text": "(", "regex": true}`); !bad || !strings.Contains(res, "isn't a regular expression") {
		t.Fatalf("a broken regular expression: %q", res)
	}

	// No folder, a tool there isn't, and too many calls in one reply.
	none := &toolSet{app: &App{}, engine: "Fake Flash"}
	if res, _, bad := toolCall(t, none, "list_files", `{}`); !bad || !strings.Contains(res, "This chat has no folder yet") {
		t.Fatalf("no folder: %q", res)
	}
	if res, _, bad := toolCall(t, ts, "write_file", `{}`); !bad || !strings.Contains(res, "There's no tool called \"write_file\"") {
		t.Fatalf("a tool there isn't: %q", res)
	}
	many := &toolSet{app: &App{}, engine: "Fake Flash", folder: folder}
	for i := 0; i < toolCallsMax; i++ {
		if _, _, bad := toolCall(t, many, "read_file", `{"path": "notes.txt"}`); bad {
			t.Fatalf("call %d refused", i)
		}
	}
	if res, _, bad := toolCall(t, many, "read_file", `{"path": "notes.txt"}`); !bad || !strings.Contains(res, "the most one reply can") {
		t.Fatalf("one too many: %q", res)
	}
}

// lookEyes is a stand-in Ollama with qwen3.8:27b that answers what it's asked about a
// picture (after delay), and records the asking.
type lookEyes struct {
	mu      sync.Mutex
	prompts []string
	formats []any
	unloads int
	delay   time.Duration
	srv     *httptest.Server
}

func newLookEyes(t *testing.T) *lookEyes {
	e := &lookEyes{}
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			w.Write([]byte(`{"version":"0.40.1"}`))
		case "/api/tags":
			w.Write([]byte(`{"models":[{"name":"qwen3.8:27b","model":"qwen3.8:27b","size":18000000000,"digest":"abc","details":{"parameter_size":"27.8B"}}]}`))
		case "/api/show":
			w.Write([]byte(`{"capabilities":["completion","vision"],"model_info":{}}`))
		case "/api/ps":
			w.Write([]byte(`{"models":[]}`))
		case "/api/generate":
			var req map[string]any
			json.NewDecoder(r.Body).Decode(&req)
			if req["keep_alive"] == float64(0) {
				e.mu.Lock()
				e.unloads++
				e.mu.Unlock()
			}
			w.Write([]byte(`{"done":true}`))
		case "/api/chat":
			var req struct {
				Format   any `json:"format"`
				Messages []struct {
					Content string   `json:"content"`
					Images  []string `json:"images"`
				} `json:"messages"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			e.mu.Lock()
			e.prompts = append(e.prompts, req.Messages[len(req.Messages)-1].Content)
			e.formats = append(e.formats, req.Format)
			d := e.delay
			e.mu.Unlock()
			select {
			case <-time.After(d):
			case <-r.Context().Done():
				return
			}
			w.Write([]byte(`{"message":{"role":"assistant","content":"It's orange, on a see-through background."}}`))
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *lookEyes) asked() (int, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.prompts), e.unloads
}

// toolApp is an engine app (engines_test.go) with the stand-in Ollama that sees.
func toolApp(t *testing.T, edit func(*EngineSpec)) (*App, string, *lookEyes) {
	t.Helper()
	home := t.TempDir()
	os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	t.Setenv("HOME", home)
	a, logPath := engineApp(t, edit)
	e := newLookEyes(t)
	a.ollama = NewOllamaMonitor(a, e.srv.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	return a, logPath, e
}

// look_at has the vision model look only when there's room for it beside the engine
// (the user's choice for pictures, Nov 9), and lets it go after the reply.
func TestLookAtUsesTheVisionModelOnlyWithRoom(t *testing.T) {
	folder, _ := toolFolder(t)
	a, _, e := toolApp(t, nil)
	defer func(f func() (int64, bool)) { freeMemoryNow = f }(freeMemoryNow)

	freeMemoryNow = func() (int64, bool) { return 3 << 30, true }
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder}
	res, shown, bad := toolCall(t, ts, "look_at", `{"path": "logo.png", "question": "What colour is it?"}`)
	if !bad || !strings.Contains(res, "Nothing looked at `logo.png`: there isn't room in memory for qwen3.8:27b beside Fake Flash right now (it needs about") ||
		!strings.Contains(res, "3 GB is free") || shown != "Couldn't look at `logo.png`: no room in memory for qwen3.8:27b" {
		t.Fatalf("no room: %q (%s)", res, shown)
	}
	if n, _ := e.asked(); n != 0 {
		t.Fatal("it asked the vision model without room for it")
	}

	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	res, shown, bad = toolCall(t, ts, "look_at", `{"path": "logo.png", "question": "What colour is it?"}`)
	if bad || !strings.HasPrefix(res, "qwen3.8:27b, a vision model on this computer, looked at `logo.png` (picture, PNG, 40 × 20, transparent background,") ||
		!strings.Contains(res, "its see-through parts on") || !strings.HasSuffix(res, "and answered:\nIt's orange, on a see-through background.") ||
		shown != "Looked at `logo.png`: What colour is it?" {
		t.Fatalf("looked: %q (%s)", res, shown)
	}
	e.mu.Lock()
	prompt, format := e.prompts[0], e.formats[0]
	e.mu.Unlock()
	if !strings.HasPrefix(prompt, "What colour is it?\nIts see-through parts are filled with plain") || format != nil {
		t.Fatalf("the vision model was asked %q with format %v", prompt, format)
	}
	// A second look in the same reply doesn't need the room again: it's loaded now.
	freeMemoryNow = func() (int64, bool) { return 1 << 30, true }
	if _, _, bad := toolCall(t, ts, "look_at", `{"path": "spin/f03.png"}`); bad {
		t.Fatal("the second look was refused though the model was loaded for this reply")
	}
	for args, want := range map[string]string{
		`{"path": "notes.txt", "question": "?"}`:   "isn't a picture (it's a text",
		`{"path": "drawing.svg", "question": "?"}`: "is an SVG, which is code: read it with read_file",
		`{"path": "model.obj", "question": "?"}`:   "A turntable of it, if there is one",
		`{"path": "out/secret.txt"}`:               "leads out of this chat's folder",
	} {
		if res, _, bad := toolCall(t, ts, "look_at", args); !bad || !strings.Contains(res, want) {
			t.Errorf("look_at %s: %q, want %q", args, res, want)
		}
	}
	ts.finish()
	if n, unloads := e.asked(); n != 2 || unloads != 1 {
		t.Fatalf("asked %d times, let go %d times", n, unloads)
	}

	// No vision model here.
	b, _ := engineApp(t, nil)
	if res, _, bad := toolCall(t, &toolSet{app: b, engine: "Fake Flash", folder: folder}, "look_at", `{"path": "logo.png", "question": "?"}`); !bad || !strings.Contains(res, "There's no vision model on this computer") {
		t.Fatalf("without a vision model: %q", res)
	}
}

func requests(t *testing.T, logPath string) []map[string]any {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		var r map[string]any
		if json.Unmarshal([]byte(l), &r) == nil {
			out = append(out, r)
		}
	}
	return out
}

// A reply that uses its tools goes in rounds: the model's calls go back to it with
// what they gave, with its thinking, and the chat keeps every round. The next turn
// sends all of it as it went, so the server can keep what it read.
func TestAnEngineUsesItsToolsInRounds(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _ := toolApp(t, nil)
	var evs []genEvent
	var mu sync.Mutex
	gen, err := a.gens.Start(chatReq{Message: "use read_file notes.txt", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	replay, ch := gen.Subscribe()
	go func() {
		for ev := range ch {
			mu.Lock()
			evs = append(evs, ev)
			mu.Unlock()
		}
	}()
	_ = replay
	waitSaved(t, a, gen)
	reqs := requests(t, logPath)
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	second := reqs[1]["messages"].([]any)
	if len(second) != 4 {
		t.Fatalf("the second request: %v", second)
	}
	asked := second[2].(map[string]any)
	tc := asked["tool_calls"].([]any)[0].(map[string]any)
	if asked["role"] != "assistant" || asked["content"] != "Let me look." || asked["reasoning_content"] != "think hard. " || tc["id"] != "call_0_0" ||
		tc["function"].(map[string]any)["name"] != "read_file" || tc["function"].(map[string]any)["arguments"] != `{"path":"notes.txt"}` {
		t.Fatalf("the call went back as %v", asked)
	}
	got := second[3].(map[string]any)
	if got["role"] != "tool" || got["tool_call_id"] != "call_0_0" || got["content"] != "`notes.txt` (plain text, 3 lines, all of it):\nline one\nline two\nline three\n" {
		t.Fatalf("what it gave went back as %v", got)
	}
	if _, ok := reqs[1]["tools"]; !ok {
		t.Fatal("the second request didn't offer the tools")
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	reply := sess.Messages[1]
	if len(reply.Rounds) != 1 || len(reply.Rounds[0].Calls) != 1 || reply.Rounds[0].Text != "Let me look." || reply.Rounds[0].Thinking != "think hard. " {
		t.Fatalf("the rounds: %+v", reply.Rounds)
	}
	c := reply.Rounds[0].Calls[0]
	var args bytes.Buffer
	json.Compact(&args, c.Args)
	if c.Name != "read_file" || args.String() != `{"path":"notes.txt"}` || c.Error || c.Shown != "Read `notes.txt` (3 lines)" || !strings.Contains(c.Result, "line two") {
		t.Fatalf("the call: %+v", c)
	}
	if reply.Content != "Tool said: [`notes.txt` (plain text, 3 lines, all of it):]" || reply.Thinking != "think hard. " || reply.Tokens != 12 || reply.Status != "" {
		t.Fatalf("the answer: %+v", reply)
	}
	if room := sess.Messages[0].RoomLine; room == "" || second[1].(map[string]any)["content"] != "use read_file notes.txt\n\n"+room {
		t.Fatalf("the message's line %q, sent %q", room, second[1].(map[string]any)["content"])
	}
	mu.Lock()
	var sawRound, sawStatus bool
	for _, ev := range evs {
		sawRound = sawRound || ev.Type == "round" && ev.Round != nil && len(ev.Round.Calls) == 1
		sawStatus = sawStatus || ev.Type == "status" && ev.Reason == "Reading notes.txt…"
	}
	mu.Unlock()
	if !sawRound || !sawStatus {
		t.Fatalf("round %v status %v: %+v", sawRound, sawStatus, evs)
	}
	// A window that opens the chat now gets the round before the rest.
	replay, _ = gen.Subscribe()
	rounds := false
	for _, ev := range replay {
		rounds = rounds || ev.Type == "rounds" && len(ev.Rounds) == 1
	}
	if !rounds {
		t.Fatalf("the replay has no rounds: %+v", replay)
	}

	// The next turn sends all of the first as it went: the server keeps what it read.
	gen2, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "thanks", Model: "engine:fake", Thinking: "high"})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen2)
	reqs = requests(t, logPath)
	third := reqs[2]["messages"].([]any)
	if len(third) != 6 {
		t.Fatalf("the next turn: %v", third)
	}
	for i := 0; i < 4; i++ {
		x, _ := json.Marshal(second[i])
		y, _ := json.Marshal(third[i])
		if string(x) != string(y) {
			t.Fatalf("message %d went otherwise on the next turn:\n%s\n%s", i, x, y)
		}
	}
	answer := third[4].(map[string]any)
	if answer["role"] != "assistant" || answer["content"] != reply.Content || answer["reasoning_content"] != "think hard. " {
		t.Fatalf("the answer went back as %v", answer)
	}

	// Two rounds, then an answer with what both gave (a number written as a string is read as one).
	gen3, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use twice", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, gen3)
	sess, _ = a.sessions.Get(sess.ID)
	r3 := sess.Messages[len(sess.Messages)-1]
	if len(r3.Rounds) != 2 || r3.Rounds[0].Calls[0].Shown != "Read `notes.txt`, lines 2 to 3 of 3" || r3.Rounds[1].Calls[0].Name != "list_files" ||
		!strings.HasPrefix(r3.Content, "Tool said: [`notes.txt` (plain text, 3 lines), lines 2 to 3:] [This chat's folder (") {
		t.Fatalf("two rounds: %+v", r3)
	}

	// More calls than one reply may make: the rest are refused, and it still answers.
	gen4, _ := a.gens.Start(chatReq{SessionID: sess.ID, Message: "use many", Model: "engine:fake", Thinking: "off"})
	waitSaved(t, a, gen4)
	sess, _ = a.sessions.Get(sess.ID)
	r4 := sess.Messages[len(sess.Messages)-1]
	refused := 0
	for _, c := range r4.Rounds[0].Calls {
		if c.Error && strings.Contains(c.Result, "the most one reply can") {
			refused++
		}
	}
	if len(r4.Rounds) != 1 || len(r4.Rounds[0].Calls) != 70 || refused != 70-toolCallsMax || !strings.HasPrefix(r4.Content, "Tool said: ") {
		t.Fatalf("many calls: %d rounds, %d calls, %d refused, %q", len(r4.Rounds), len(r4.Rounds[0].Calls), refused, r4.Content)
	}
}

// What the tools give back takes room: when the window fills before the model answers,
// the reply stops, says why, and keeps its rounds.
func TestAReplyStopsWhenItsToolsFillTheWindow(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, _ := toolApp(t, func(s *EngineSpec) { s.Context = 16384 })
	gen, err := a.gens.Start(chatReq{Message: "use read_file src/big.js", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	// 400 lines of big.js are about 4,000 tokens: that fits 16K, and it answers.
	waitSaved(t, a, gen)
	sess, _ := a.sessions.Get(gen.sessionID)
	r := sess.Messages[1]
	if n := len(requests(t, logPath)); n != 2 {
		t.Fatalf("%d requests", n)
	}
	if len(r.Rounds) != 1 || r.Cut || r.Status != "" || r.Content != "Tool said: [`src/big.js` (JavaScript, 5,000 lines), lines 1 to 400:]" {
		t.Fatalf("%+v", r)
	}

	// All the lines a call may give (about 16,000 tokens) don't fit 8K: the reply ends
	// after the round, cut, with a note.
	b, logB, _ := toolApp(t, func(s *EngineSpec) { s.Context = 8192; s.MaxTokens = 4096 })
	gen2, err := b.gens.Start(chatReq{Message: "use read_all src/big.js", Model: "engine:fake", Thinking: "off", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, b, gen2)
	sess, _ = b.sessions.Get(gen2.sessionID)
	r = sess.Messages[1]
	if n := len(requests(t, logB)); n != 1 {
		t.Fatalf("%d requests", n)
	}
	if len(r.Rounds) != 1 || !r.Cut || r.Content != "" || !strings.Contains(r.Note, "Fake Flash ran out of room before it answered") {
		t.Fatalf("out of room: %+v", r)
	}
}

// Stop while a tool runs: the reply ends there, nothing more is asked, and what it had
// done is kept.
func TestStoppingAReplyWhileItsToolRuns(t *testing.T) {
	folder, _ := toolFolder(t)
	a, logPath, e := toolApp(t, nil)
	defer func(f func() (int64, bool)) { freeMemoryNow = f }(freeMemoryNow)
	freeMemoryNow = func() (int64, bool) { return 64 << 30, true }
	e.mu.Lock()
	e.delay = 20 * time.Second
	e.mu.Unlock()
	gen, err := a.gens.Start(chatReq{Message: "use look_at logo.png", Model: "engine:fake", Thinking: "high", Folder: folder})
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if n, _ := e.asked(); n > 0 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the look never started")
		}
	}
	start := time.Now()
	if err := a.gens.Cancel(gen.id); err != nil {
		t.Fatal(err)
	}
	if f := waitFinal(t, gen); f.Type != "cancelled" || time.Since(start) > 5*time.Second {
		t.Fatalf("%+v after %v", f, time.Since(start))
	}
	waitSaved(t, a, gen)
	if n := len(requests(t, logPath)); n != 1 {
		t.Fatalf("%d requests after Stop", n)
	}
	sess, _ := a.sessions.Get(gen.sessionID)
	r := sess.Messages[1]
	if r.Status != "cancelled" || len(r.Rounds) != 1 || r.Rounds[0].Text != "Let me look." || len(r.Rounds[0].Calls) != 0 {
		t.Fatalf("%+v", r)
	}
}

// What's written so far is kept with its rounds while a reply goes on.
func TestAReplysRoundsAreKeptAsItGoes(t *testing.T) {
	a, _ := engineApp(t, nil)
	sess := a.sessions.New()
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	sess.Messages = []SessionMessage{{Role: "user", Content: "q"}, {Role: "assistant", Status: "pending", GenID: gen.id}}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen.emit(genEvent{Type: "delta", Thinking: "first thoughts ", Content: "Let me look."})
	gen.emit(genEvent{Type: "round", Round: &ToolRound{Thinking: "first thoughts ", Text: "Let me look.", Calls: []ToolCall{{ID: "c1", Name: "list_files", Result: "x", Shown: "Listed"}}}})
	gen.emit(genEvent{Type: "delta", Thinking: "more ", Content: "Half an ans"})
	if c, th, _ := gen.Snapshot(); c != "Half an ans" || th != "more " {
		t.Fatalf("after the round it holds %q / %q", c, th)
	}
	a.gens.savePartial(gen, -1)
	s, _ := a.sessions.Get(sess.ID)
	m := s.Messages[1]
	if m.Status != "pending" || m.Content != "Half an ans" || m.Thinking != "more " || len(m.Rounds) != 1 || m.Rounds[0].Calls[0].Name != "list_files" {
		t.Fatalf("%+v", m)
	}
}
