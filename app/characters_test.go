package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestCharactersAreAskedForByTheirBlock(t *testing.T) {
	asks, note, asked := charactersAsked("Two fighters:\n```chimera-characters\n[{\"name\": \"Sir Knight!\", \"look\": \"a knight  in steel\"},\n {\"name\": \"sir knight\", \"description\": \"another\"}]\n```\nThen the game.")
	if !asked || note != "" || len(asks) != 2 || asks[0] != (characterAsk{"sir-knight", "a knight in steel"}) || asks[1].Name != "sir-knight-2" || asks[1].Look != "another" {
		t.Fatalf("got %+v %q %v", asks, note, asked)
	}
	if asks, _, _ := charactersAsked("````markdown\n```chimera-characters\n[{\"name\":\"x\",\"look\":\"y\"}]\n```\n````"); asks != nil {
		t.Fatalf("a block quoted inside another counted: %+v", asks)
	}
	if _, _, asked := charactersAsked("```json\n[{\"name\":\"x\",\"look\":\"y\"}]\n```"); asked {
		t.Fatal("a json block asked")
	}
	if asks, note, asked := charactersAsked("~~~chimera-characters\n{\"characters\": [{\"look\": \"a goblin\"}]}\n~~~"); !asked || note != "" || len(asks) != 1 || asks[0].Name != "character" {
		t.Fatalf("got %+v %q", asks, note)
	}
	if asks, note, asked := charactersAsked("```chimera-characters\nknight and skeleton\n```"); !asked || asks != nil || !strings.Contains(note, "couldn't be read") {
		t.Fatalf("got %+v %q %v", asks, note, asked)
	}
	five := "```chimera-characters\n[" + strings.Repeat(`{"name":"a","look":"b"},`, 4) + `{"name":"a","look":"b"}]` + "\n```"
	if asks, note, _ := charactersAsked(five); len(asks) != 4 || !strings.Contains(note, "first 4") {
		t.Fatalf("got %d %q", len(asks), note)
	}
}

func TestACharactersFileIsRead(t *testing.T) {
	b, err := os.ReadFile("skills/third-person-duel/assets/characters/knight.glb")
	if err != nil {
		t.Fatal(err)
	}
	f, err := readCharacterGLB(b)
	if err != nil {
		t.Fatal(err)
	}
	if f.Height < 1.6 || f.Height > 2.0 || len(f.Clips) != 9 || !f.Bones["hand_r"] || !f.Bones["Head"] ||
		!slices.ContainsFunc(f.Clips, func(c string) bool { return strings.HasPrefix(c, "SwordAttack 1.5") }) {
		t.Fatalf("read %+v", f)
	}
	sheet := characterSheet([]madeCharacter{{characterAsk: characterAsk{"knight", "a knight"}, Path: "characters/knight.glb", GLB: b, Facts: f}}, []string{`"ghost" couldn't be made: no`})
	for _, want := range []string{"- characters/knight.glb (\"knight\": a knight)", "faces +Z", "SwordAttack 1.5", "Bones include hand_r", `- "ghost" couldn't be made`, "Now write the whole game"} {
		if !strings.Contains(sheet, want) {
			t.Errorf("the sheet lacks %q:\n%s", want, sheet)
		}
	}
}

// fakeMakers installs a picture Head and a rig Head that hand back fixed files.
func fakeMakers(t *testing.T, dataDir string) {
	t.Helper()
	glb, err := os.ReadFile("skills/third-person-duel/assets/characters/knight.glb")
	if err != nil {
		t.Fatal(err)
	}
	png := "\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\x0aIDATx\x9cc\x00\x01\x00\x00\x05\x00\x01\x0d\x0a\x2d\xb4\x00\x00\x00\x00IEND\xaeB`\x82"
	head := `import json, os, re, shutil, sys
if "--probe" in sys.argv:
    print(json.dumps({"have": True, "caps": [], "missing": []})); sys.exit(0)
here, out = os.path.dirname(os.path.abspath(__file__)), sys.argv[1]
req = json.load(sys.stdin)
base = re.sub(r"\.\w+$", "", req["image"]["name"])
sys.stderr.write(json.dumps({"event": "progress", "fraction": 0.5, "message": "halfway"}) + "\n")
`
	write := func(dir string, files map[string][]byte) {
		for name, data := range files {
			p := filepath.Join(dataDir, "plugins", dir, name)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write("fake-picture", map[string][]byte{
		"plugin.json": []byte(`{"chimera_plugin":1,"id":"fake-picture","name":"Fake pictures","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`),
		"pic.png":     []byte(png),
		"run.py": []byte(head + `assert "keep it 22%" in req["request"] and base == "pose", req["request"]
shutil.copy(os.path.join(here, "pic.png"), os.path.join(out, "drawn.png"))
print(json.dumps({"ok": True, "summary": "drawn", "files": [{"path": "drawn.png"}]}))
`)})
	write("fake-rig", map[string][]byte{
		"plugin.json":          []byte(`{"chimera_plugin":1,"id":"fake-rig","name":"Fake rig","version":"1","summary":"x","pose_picture":"templates/t/pose.png","accepts":["image/png"],"produces":["model/gltf-binary","image/png","text/html"],"entry":"run.py","interpreter":"python3"}`),
		"templates/t/pose.png": []byte(png),
		"body.glb":             glb,
		"run.py": []byte(head + `if base == "ghost":
    print(json.dumps({"ok": False, "error": "Couldn't use that picture: it isn't standing."})); sys.exit(0)
shutil.copy(os.path.join(here, "body.glb"), os.path.join(out, base + "_rigged.glb"))
shutil.copy(os.path.join(here, "templates", "t", "pose.png"), os.path.join(out, base + "_poses.png"))
open(os.path.join(out, base + "_viewer.html"), "w").write("<p>")
print(json.dumps({"ok": True, "summary": "Rigged. Warning: it doesn't stand like the template.", "files": [{"path": base + "_poses.png"}, {"path": base + "_viewer.html"}, {"path": base + "_rigged.glb"}]}))
`)})
}

func TestAModelAsksForCharactersAndBuildsWithThem(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	var mu sync.Mutex
	var chats [][]ChatMessage
	ask := "Asking for them.\n```chimera-characters\n[{\"name\":\"knight\",\"look\":\"a knight\"},{\"name\":\"ghost\",\"look\":\"a ghost\"},{\"name\":\"skeleton\",\"look\":\"a skeleton\"}]\n```"
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/version":
			io.WriteString(w, `{"version":"0.40.1"}`)
		case "/api/tags":
			io.WriteString(w, `{"models":[{"name":"qwen3:14b","model":"qwen3:14b","size":9000000000,"digest":"q","details":{"parameter_size":"14.8B"}}]}`)
		case "/api/show":
			io.WriteString(w, `{"capabilities":["completion"],"model_info":{"qwen3.context_length":40960,"general.parameter_count":14800000000}}`)
		case "/api/ps":
			io.WriteString(w, `{"models":[]}`)
		case "/api/chat":
			var req struct {
				Messages []ChatMessage `json:"messages"`
				Stream   bool          `json:"stream"`
				Options  map[string]any
			}
			json.NewDecoder(r.Body).Decode(&req)
			if !req.Stream { // a skill pick
				io.WriteString(w, `{"message":{"role":"assistant","content":"{\"skills\":[\"duel\"]}"},"done":true}`)
				return
			}
			mu.Lock()
			chats = append(chats, req.Messages)
			mu.Unlock()
			reply := ask
			if strings.Contains(req.Messages[len(req.Messages)-1].Content, "your characters are ready") {
				reply = "Here it is:\n```js\nconsole.log('game')\n```"
			}
			b, _ := json.Marshal(map[string]any{"message": map[string]string{"role": "assistant", "content": reply}, "done": true, "eval_count": 3})
			w.Write(append(b, '\n'))
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer ollama.Close()
	t.Setenv("HOME", t.TempDir()) // the chat's folder is made under it
	a, _ := engineApp(t, nil)
	a.updateConfig(func(c *Config) { c.SkillsAuto = true }) // skills picked by their words, as before Dec 2
	a.ollama = NewOllamaMonitor(a, ollama.URL)
	a.sysMu.Lock()
	a.sys = detectSysInfo()
	a.sysMu.Unlock()
	a.ollama.check()
	fakeMakers(t, a.dataDir)
	a.tools.scan()
	if _, why := a.characterMakers(); why != "" {
		t.Fatal(why)
	}
	dir := writeTestSkill(t, a.skills.dir, "duel", "Duel starter.", "duel, fight", testSkillPage, "")
	md, _ := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(strings.Replace(string(md), "metadata:\n", "metadata:\n  characters: \"true\"\n", 1)), 0o644)
	trustSkill(t, a.skills, "duel")
	if sk, _ := a.skills.Get("duel"); !sk.Characters {
		t.Fatalf("the skill doesn't ask for characters: %+v", sk)
	}
	if slices.ContainsFunc(a.skills.IndexLinesFor(toolSetEdit), func(l string) bool { return strings.HasPrefix(l, "- duel") }) {
		t.Fatal("engines are offered a skill they can't use")
	}

	gen, err := a.gens.Start(chatReq{Message: "make a duel fight game", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	events, ch := gen.Subscribe()
	var next string
	for _, ev := range events {
		next += ev.Next
	}
	if ch != nil {
		for ev := range ch {
			next += ev.Next
		}
	}
	waitSaved(t, a, gen)
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Messages) != 4 || next == "" {
		t.Fatalf("%d messages, next %q: %+v", len(sess.Messages), next, sess.Messages)
	}
	// A skill that asks only for characters is told what else Chimera can make too (its
	// sky, ground and props), as an engine reading it is.
	if line := sess.Messages[0].SkillLine; !strings.Contains(line, "[Chimera: with the computers that are here now a ") {
		t.Fatalf("a characters skill's chat wasn't told what Chimera can make: %q", line[max(0, len(line)-300):])
	}
	first, by, last := sess.Messages[1], sess.Messages[2], sess.Messages[3]
	var names []string
	for _, f := range first.Files {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{"knight.glb", "knight-drawing.png", "knight-poses.png", "skeleton.glb", "skeleton-drawing.png", "skeleton-poses.png"}) {
		t.Fatalf("the reply that asked has %v", names)
	}
	if !strings.Contains(first.Note, "Chimera made knight and skeleton here") || !strings.Contains(first.Note, `"ghost" couldn't be made`) {
		t.Fatalf("its note: %q", first.Note)
	}
	if by.By != byChimera || by.Role != "user" || !strings.Contains(by.Content, "characters/knight.glb") || !strings.Contains(by.Content, "characters/skeleton.glb") ||
		!strings.Contains(by.Content, "doesn't stand like the template") || !strings.Contains(by.Content, `"ghost" couldn't be made`) {
		t.Fatalf("Chimera's message: %+v", by)
	}
	if last.Role != "assistant" || last.Status != "" || !strings.Contains(last.Content, "console.log") {
		t.Fatalf("the next reply: %+v", last)
	}
	have, err := os.ReadFile(filepath.Join(sess.Folder, "characters", "knight.glb"))
	want, _ := os.ReadFile("skills/third-person-duel/assets/characters/knight.glb")
	if err != nil || string(have) != string(oneSided(want)) || string(have) == string(want) { // as it was made, but drawn from outside (assets_skin.go)
		t.Fatalf("the knight in %q: %v", sess.Folder, err)
	}
	mu.Lock()
	second := chats[len(chats)-1]
	mu.Unlock()
	if len(chats) != 2 || second[len(second)-1].Content != by.Content || !strings.Contains(second[len(second)-3].Content, "[Chimera: a tested skill") {
		t.Fatalf("the model got %d chats; the second ended %+v", len(chats), second)
	}

	// Writing the next reply again keeps Chimera's message as Chimera's, and asks no characters.
	g2, err := a.gens.Start(chatReq{SessionID: sess.ID, Regenerate: true, Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g2)
	if s, _ := a.sessions.Get(sess.ID); len(s.Messages) != 4 || s.Messages[2].By != byChimera {
		t.Fatalf("after Write again: %+v", s.Messages)
	}

	// Asking later in the same chat makes them again, and Chimera hands them over again.
	g4, err := a.gens.Start(chatReq{SessionID: sess.ID, Message: "remake the characters", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g4)
	if s, _ := a.sessions.Get(sess.ID); len(s.Messages) != 8 || s.Messages[6].By != byChimera || len(s.Messages[5].Files) != 6 {
		t.Fatalf("asking again gave %d messages", len(s.Messages))
	}

	// A chat that never had such a skill: the block is only text.
	g3, err := a.gens.Start(chatReq{Message: "hello there", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g3)
	if s, _ := a.sessions.Get(g3.sessionID); len(s.Messages) != 2 || len(s.Messages[1].Files) != 0 || s.Folder != "" {
		t.Fatalf("a chat with no skill made characters: %+v", s.Messages)
	}

	// The skill called by its name (skills_command.go) is told the same.
	g5, err := a.gens.Start(chatReq{Message: "/duel two knights", Model: "qwen3:14b", Here: true})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, g5)
	if s, _ := a.sessions.Get(g5.sessionID); !slices.Contains(s.Messages[0].Skills, "duel") || !strings.Contains(s.Messages[0].SkillLine, "[Chimera: with the computers that are here now a ") {
		t.Fatalf("/duel's line: %v %q", s.Messages[0].Skills, s.Messages[0].SkillLine[max(0, len(s.Messages[0].SkillLine)-300):])
	}
}
