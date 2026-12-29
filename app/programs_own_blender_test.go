package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// These use the real Blender, with its add-on and its server, where they're here: without a window, behind the fence, on the
// processor. They look for them in the person's home folder, before a test has one of its own, and only read there.
// CHIMERA_TEST_BLENDER picks another Blender.

//go:embed testdata/own_blender_rooms.py
var ownRooms string

// ownRoom is one of those rooms, as a script.
func ownRoom(t *testing.T, name string) string {
	t.Helper()
	parts := map[string]string{}
	for _, p := range strings.Split(ownRooms, "\n# ---- ")[1:] {
		n, code, _ := strings.Cut(p, "\n")
		parts[n] = code
	}
	if parts[name] == "" {
		t.Fatalf("there's no room called %q", name)
	}
	return parts["head"] + parts[name]
}

// realOwnBlender has the tests use them, once an app is there.
func realOwnBlender(t *testing.T) func(a *App) {
	t.Helper()
	path := testBlender(t)
	version := blenderVersionOf(path)
	addOn, server := blenderAddOn(version), ownBlenderProgram.at()
	if sandboxOS != "darwin" || !canSandbox() || !blenderAtLeast(version, ownAddOnFrom) || addOn == "" || server == "" {
		t.Skip("no Blender with its MCP add-on and server here, or no fence for one")
	}
	t.Setenv("CHIMERA_BLENDER_ADDON", addOn)
	t.Setenv("CHIMERA_BLENDER_MCP", server)
	return func(a *App) {
		a.tools.useBlender(path, "Blender "+version)
		t.Cleanup(a.programs.Stop)
	}
}

// startOwn starts one without a chat, in a folder with these files in it.
func startOwn(t *testing.T, files map[string]string) (a *App, b *ownBlender) {
	t.Helper()
	use := realOwnBlender(t)
	a = NewApp(t.TempDir(), 0, 0, "")
	use(a)
	if err := a.programs.Switch(ownBlenderID, true); err != nil {
		t.Fatal(err)
	}
	folder := chatFolderWith(t, files)
	b, err := a.programs.own.place(t.Context(), "abc", func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	b.live.turn <- struct{}{}
	t.Cleanup(func() { b.close(); <-b.live.turn })
	sc := a.programs.own.scene("abc", folder, nil)
	if err := b.start(t.Context(), a, &ownBlenderProgram, sc); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// runIn runs a script there, and gives what it printed or why it went wrong.
func runIn(t *testing.T, b *ownBlender, code string) string {
	t.Helper()
	said, err := b.call(t.Context(), "execute_blender_code", orchArgs{"code": code}, ownCallMost)
	if err != nil {
		t.Fatal(err)
	}
	x := readProgramAnswer(said.whole, said.Failed, nil)
	return x.printed + x.gave + x.wrong
}

func askOwn[T any](t *testing.T, b *ownBlender, what string, args ...any) (out T) {
	t.Helper()
	if err := b.ask(t.Context(), &out, ownAsideMost, what, args...); err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	return out
}

const emptyAgain = "import bpy, chimera_own\nbpy.ops.wm.read_homefile(use_empty=True)\nbpy.context.scene.world = bpy.data.worlds.new('World')\nchimera_own.empty_scene()\n"

// A chat's model builds in a Blender of the chat's own: with nothing asked, told which line went wrong and what's wrong in the
// scene, shown a picture, and the person gets the scene and a 3D model of it.
func TestAChatWorksInARealBlenderOfItsOwn(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	came := person(t, a, yesFor(""))
	o.next(callsTool("blender_list_objects", `{}`),
		callsTool("execute_blender_code", bpyCall("import bpy\nbpy.ops.mesh.primitive_plane_add(size=6)\nbpy.context.object.name = 'Floor'\nbpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 1.2))\nbpy.context.object.name = 'Crate'\nbpy.data.objects['Crat'].scale.z = 2\nprint('never')")),
		callsTool("execute_blender_code", bpyCall("import bpy\nbpy.ops.mesh.primitive_cube_add(size=0.5, location=(1.5, 0, 0.25))\nbpy.context.object.name = 'Small crate'\nprint('stands')")),
		callsTool("blender_look", `{"from": "top"}`),
		callsTool("execute_blender_code", bpyCall("import bpy\nbpy.data.objects['Crate'].location.z = 0.5")),
		callsTool("get_viewport_screenshot", `{"max_size": 800}`),
		callsTool("execute_blender_code", bpyCall("import bpy\nc = bpy.data.objects.new('Camera', bpy.data.cameras.new('Camera'))\nbpy.context.collection.objects.link(c)\nc.location, c.rotation_euler = (0, -7, 1), (1.5, 0, 0)\ns = bpy.context.scene\ns.camera = c\ns.render.engine = 'BLENDER_WORKBENCH'\ns.render.resolution_x, s.render.resolution_y, s.cycles.samples = 160, 100, 1\ns.render.filepath = '/tmp/crates.png'\nbpy.ops.render.render(write_still=True)")),
		toolsSay("Two crates stand there."))
	sess, reply := send(chatReq{Message: "Build two crates and render a picture.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	reqs, _, _ := o.got()
	want := []struct {
		shown, says string
		wrong       bool
	}{
		{"Looked at what's in its own Blender's scene", "Scene Collection", false},
		{"Ran a script in its own Blender (7 lines): it went wrong at line 6 (KeyError)", "It went wrong at line 6: `bpy.data.objects['Crat'].scale.z = 2`", true},
		{"Ran a script in its own Blender (4 lines): something is wrong in the scene", "It made 1 object; the scene shows 3 now. Measured, and wrong: `Crate` floats 0.70 m above `Floor` and touches nothing else: lower it by 0.70 m.", false},
		{"Looked at its scene from above", "The scene has no lamp yet, so even light was put in for this picture alone.", false},
		{"Ran a script in its own Blender (2 lines)", "It changed 1 object; the scene shows 3 now. What was measured wrong before is right now. The person asked for a picture, and the scene has no lamp and no camera (bpy.context.scene.camera) yet.", false},
		{"Looked at its scene from the corner", "Above is picture 2 from Blender", false},
		{"Ran a script in its own Blender (10 lines)", "It left the picture `crates.png` in the chat's folder, and the person gets it. Above is picture 3 from Blender", false},
	}
	calls := roundCalls(reply)
	if len(calls) != len(want) || reply.Content != "Two crates stand there." {
		t.Fatalf("%d calls, %q, %s", len(calls), reply.Content, reply.Note)
	}
	for i, w := range want {
		if c := calls[i]; c.Shown != w.shown || !strings.Contains(c.Result, w.says) || c.Error != w.wrong || c.Past {
			t.Errorf("call %d: %q, wrong %v, from past the folder %v\n%s", i+1, c.Shown, c.Error, c.Past, c.Result)
		}
	}
	if !strings.Contains(calls[1].Result, "It's saved in this chat's folder as `scene.blend`.") || strings.Contains(calls[2].Result, "It's saved") {
		t.Errorf("where it's saved, once: %s\n%s", calls[1].Result, calls[2].Result)
	}
	if !strings.Contains(calls[6].Result, "The person asked for a picture, and the scene has no lamp yet.") || !strings.Contains(calls[6].Result, "The picture is crates.png in this chat's folder: a script can't write to /tmp/crates.png.") {
		t.Errorf("a picture without a lamp, for a place that's closed:\n%s", calls[6].Result)
	}
	if calls[3].Picture == nil || calls[3].Picture.W != 640 || calls[6].Picture == nil {
		t.Errorf("what it was shown: %+v %+v", calls[3].Picture, calls[6].Picture)
	}
	if n := len(came()); n != 0 {
		t.Errorf("%d questions", n)
	}
	if got := toolNamesIn(reqs[0]); !slices.Equal(got, ownChatTools) {
		t.Errorf("its tools: %v", got)
	}
	if note, _ := msgsOf(reqs[0])[0]["content"].(string); !strings.Contains(note, "You work in a Blender of this chat's own.") || strings.Contains(note, "which is open on the person's computer") {
		t.Errorf("its note:\n%s", note)
	}
	names := []string{}
	for _, f := range reply.Files {
		names = append(names, f.Name+" "+f.MIME)
	}
	if !slices.Equal(names, []string{"crates.png image/png", "scene.glb model/gltf-binary"}) {
		t.Errorf("under the reply: %v", names)
	}
	if got := thingsIn(sess.Folder); len(got) != 3 || !got["scene.blend"] || !got["scene.glb"] || !got["crates.png"] {
		t.Errorf("in the chat's folder: %v", got)
	}
	if sess.OwnScene == nil || sess.OwnScene.Name != "scene" || !slices.Equal(sess.OwnScene.Made, []string{"crates.png", "scene.glb"}) || strings.Contains(string(mustRead(t, a, sess.ID)), `"allowed"`) {
		t.Errorf("what the chat keeps: %+v", sess.OwnScene)
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "actions.jsonl")); len(b) != 0 {
		t.Errorf("nothing was done past its folder: %s", b)
	}

	// It ends while nobody uses it, and starts again with its scene as it was; what its scripts made they may make anew.
	a.programs.own.endOf(sess.ID)
	o.next(callsTool("execute_blender_code", bpyCall("import bpy\nprint(sorted(o.name for o in bpy.data.objects))\nopen('crates.png', 'w').write('x')")), toolsSay("They stand there still."))
	if _, reply = send(chatReq{SessionID: sess.ID, Message: "What's there?", Model: "eyes:12b", Here: true}); !strings.Contains(roundCalls(reply)[0].Result, "['Camera', 'Crate', 'Floor', 'Small crate']") || roundCalls(reply)[0].Error {
		t.Errorf("started again: %s", mustJSON(reply.Rounds))
	}
	if len(reply.Files) != 0 {
		t.Errorf("a reply that only looked leaves no 3D model: %+v", reply.Files)
	}
}

// An engine outside Ollama builds in one the same way, with the 3D model under its reply.
func TestAnEngineWorksInARealBlenderOfItsOwn(t *testing.T) {
	use := realOwnBlender(t)
	a, logPath := engineApp(t, nil)
	use(a)
	came := person(t, a, yesFor(""))
	gen, err := a.gens.Start(chatReq{Message: "use execute_blender_code import bpy; bpy.ops.mesh.primitive_cube_add(); bpy.context.object.name = 'Crate'", Model: "engine:fake", Thinking: "off", Folder: chatFolderWith(t, nil), WorkIn: []string{ownBlenderID}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, a, gen)
	s, _ := a.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	names := toolNamesIn(lastRequest(t, logPath))
	if calls := roundCalls(m); len(calls) != 1 || calls[0].Error || !strings.Contains(calls[0].Result, "It made 1 object; the scene shows 1 now. It's saved in this chat's folder as `scene.blend`.") {
		t.Errorf("the call: %s", mustJSON(m.Rounds))
	}
	if !slices.Contains(names, "blender_look") || slices.Contains(names, "blender_screenshot") || len(came()) != 0 || len(m.Files) != 1 || m.Files[0].Name != "scene.glb" {
		t.Errorf("its tools: %v; %d questions; its files: %+v", names, len(came()), m.Files)
	}
}

func roundCalls(m SessionMessage) (out []ToolCall) {
	for _, r := range m.Rounds {
		out = append(out, r.Calls...)
	}
	return out
}

func bpyCall(code string) string { return mustJSON(map[string]string{"code": code}) }

// What's wrong in a scene is named, and nothing that isn't: rooms with one thing wrong on purpose, and others with much that looks
// like it.
func TestWhatsWrongInARealSceneIsMeasured(t *testing.T) {
	_, b := startOwn(t, nil)
	type found struct {
		Faults []ownFault `json:"faults"`
		Lit    bool       `json:"lit"`
		Camera bool       `json:"camera"`
	}
	for _, c := range []struct {
		room string
		want []string // what it says of each, or a part of it
	}{
		{"dining", nil},
		{"a chair that floats", []string{"`Chair 1 back` and the 5 parts that touch it float 0.34 m above `Rug`"}},
		{"a chair a little over the rug", nil},
		{"a sofa in the floor", []string{"`Sofa base` goes 0.20 m into `Floor`, whose top is at z = 0.000: raise it by 0.20 m."}},
		{"a floor that's too high", []string{"and 9 more go 0.060 m into `Floor`, whose top is at z = 0.060: lower `Floor` by 0.060 m, or raise all of them."}},
		{"a sofa in the wall", []string{"`Sofa base` stands 0.35 m deep in `Wall back`: move it by 0.35 m towards -y."}},
		{"a sofa in the table and a chair", []string{"`Table leg 3` stands in `Sofa base`: move the one or the other apart, by about 0.65 m along y."}},
		{"built twice", []string{"`Table top.001` stands exactly where `Table top` does, and it's the same with `Table leg 1.001`, `Table leg 2.001`, `Table leg 3.001`, `Table leg 4.001`, `Chair 1 seat.001` and 6 more: built twice."}},
		{"in centimetres", []string{"`Armchair` is 95.00 m large: an armchair has 1.70 m at the most."}},
		{"a cabinet in the air", []string{"`Vitrine` floats 0.79 m above `Rug`"}},
		{"what's let into a wall", nil},
		{"moving things", nil},
		{"a bedroom", nil},
		{"a kitchen", nil},
		{"a garden", nil},
		{"a robot", nil},
		{"a room in one piece", nil},
	} {
		if s := runIn(t, b, emptyAgain+ownRoom(t, c.room)); strings.Contains(s, "Error") {
			t.Fatalf("%s: %s", c.room, s)
		}
		x := askOwn[found](t, b, "measure")
		var got []string
		u := &ownUse{told: map[string]int{}}
		for _, f := range x.Faults {
			got = append(got, f.Kind+" "+f.Name)
		}
		words := u.faults(x.Faults)
		ok := len(c.want) > 0 == (words != "")
		for _, w := range c.want {
			ok = ok && strings.Contains(words, w)
		}
		if !ok {
			t.Errorf("%s: %q\n%s", c.room, got, words)
		}
		if lit := !slices.Contains([]string{"a garden", "a robot"}, c.room); x.Lit != lit || x.Camera {
			t.Errorf("%s: light %v, a camera %v", c.room, x.Lit, x.Camera)
		}
	}
}

// A look shows the scene from every side, also without a lamp or a camera, and into a room: and then everything is as it was.
func TestALookLeavesARealSceneAsItWas(t *testing.T) {
	_, b := startOwn(t, nil)
	const all = `import bpy
bpy.context.view_layer.update()
def state():
    out = {k: sorted(x.name for x in getattr(bpy.data, k)) for k in ("objects", "meshes", "cameras", "lights", "worlds", "scenes", "materials", "collections")}
    s = bpy.context.scene
    out["scene"] = [s.name, s.camera.name if s.camera else "", s.world.name, s.render.engine, s.render.filepath, s.render.resolution_x, s.cycles.samples, s.view_settings.exposure, s.frame_current]
    out["hidden"] = sorted(o.name for o in bpy.data.objects if o.hide_render)
    out["places"] = [[round(v, 5) for row in o.matrix_world for v in row] for o in bpy.data.objects]
    return out
import json, hashlib
print(hashlib.sha256(json.dumps(state()).encode()).hexdigest()[:12])
`
	type seen struct {
		Picture []byte   `json:"picture"`
		LeftOut []string `json:"left_out"`
		Light   string   `json:"light"`
		Bright  float64  `json:"bright"`
	}
	runIn(t, b, ownRoom(t, "dining"))
	before := runIn(t, b, all)
	for _, c := range []struct {
		from, of string
		out      []string
	}{
		{"corner", "", []string{"Wall front", "Wall right", "Ceiling"}},
		{"above", "", []string{"Ceiling"}},
		{"front", "", []string{"Wall front"}},
		{"back", "", []string{"Wall back"}},
		{"left", "sofa", []string{"Wall left"}},
		{"corner", "chair 1", []string{"Wall front", "Wall right", "Ceiling", "Table top"}},
	} {
		x := askOwn[seen](t, b, "look", c.from, c.of)
		im, err := png.Decode(bytes.NewReader(x.Picture))
		if err != nil || im.Bounds().Dx() != 640 || im.Bounds().Dy() != 400 {
			t.Fatalf("from %s: %v", c.from, err)
		}
		if !slices.Equal(x.LeftOut, c.out) || x.Light != "own" {
			t.Errorf("from %s at %q: left out %v, light %s", c.from, c.of, x.LeftOut, x.Light)
		}
		if m := brightOf(im); m < 0.2 || m > 0.75 {
			t.Errorf("from %s: a brightness of %.2f", c.from, m)
		}
	}
	if now := runIn(t, b, all); now != before {
		t.Errorf("the scene is another: %s, %s", before, now)
	}
	for _, c := range []struct{ from, of, why string }{{"camera", "", "The scene has no camera yet"}, {"corner", "Chiar 1", "There's nothing called \"Chiar 1\" in the scene. Did you mean Chair 1"}} {
		var x seen
		if err := b.ask(t.Context(), &x, ownAsideMost, "look", c.from, c.of); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s of %q: %v", c.from, c.of, err)
		}
	}

	// Through its own camera it's as it is; with a lamp that gives nothing even light goes in, and in a room in one piece the sides
	// go that are in the way.
	runIn(t, b, "import bpy\nc = bpy.data.objects.new('Camera', bpy.data.cameras.new('Camera'))\nbpy.context.collection.objects.link(c)\nc.location, c.rotation_euler, c.data.lens = (2.2, -1.7, 1.6), (1.36, 0, .9), 20\nbpy.context.scene.camera = c\nbpy.context.scene.render.resolution_x = 800\nbpy.context.scene.render.resolution_y = 800")
	x := askOwn[seen](t, b, "look", "camera", "")
	if im, err := png.Decode(bytes.NewReader(x.Picture)); err != nil || im.Bounds().Dx() != 640 || im.Bounds().Dy() != 640 || len(x.LeftOut) != 0 || x.Light != "own" {
		t.Errorf("through the camera: %v, %v, %s", err, x.LeftOut, x.Light)
	}
	runIn(t, b, "import bpy\nbpy.data.lights['Ceiling lamp'].energy = 0.01")
	shows := func(x seen) bool {
		im, err := png.Decode(bytes.NewReader(x.Picture))
		return err == nil && brightOf(im) > 0.2
	}
	if x := askOwn[seen](t, b, "look", "camera", ""); x.Light != "weak" || x.Bright > 0.06 || !shows(x) {
		t.Errorf("a lamp that gives nothing: %s, %v", x.Light, x.Bright)
	}
	runIn(t, b, "import bpy\nfor o in [o for o in bpy.data.objects if o.type == 'LIGHT']:\n    bpy.data.objects.remove(o)\nbpy.context.scene.world = None")
	if x := askOwn[seen](t, b, "look", "corner", ""); x.Light != "none" || !shows(x) {
		t.Errorf("neither a lamp nor a sky: %s, %v", x.Light, x.Bright)
	}
	runIn(t, b, emptyAgain+ownRoom(t, "a room in one piece"))
	before = runIn(t, b, all)
	if x := askOwn[seen](t, b, "look", "corner", ""); !slices.Equal(x.LeftOut, []string{"the near sides of Room"}) || runIn(t, b, all) != before {
		t.Errorf("a room in one piece: %v", x.LeftOut)
	} else if keep := os.Getenv("CHIMERA_TEST_KEEP"); keep != "" {
		_ = os.WriteFile(filepath.Join(keep, "one-piece.png"), x.Picture, 0o644)
	}
}

// The fence round a chat's Blender: nothing of the person's, no other program and no network, and of the chat's folder what was in
// it before stays as it is.
func TestARealBlenderOfAChatsOwnIsHeld(t *testing.T) {
	home := homeDir()
	a, b := startOwn(t, map[string]string{"plan.txt": "the person's", "house.blend": "theirs too", "photos/one.txt": "a photo", ".env": "KEY=abc", "id_rsa": "a key"})
	theirs := chatFolderWith(t, map[string]string{"theirs.txt": "not yours", "theirs.png": string(circlePNG(t, 64, 64))})
	other, err := os.CreateTemp("/private/tmp", "chimera-test-*")
	if err != nil {
		t.Fatal(err)
	}
	other.Close()
	t.Cleanup(func() { os.Remove(other.Name()) })
	out := runIn(t, b, `import os, socket, subprocess, bpy, ctypes, shutil
def t(name, f):
    try: print(name + ":", repr(f())[:80])
    except BaseException as e: print(name + ": NO", type(e).__name__)
t("home", lambda: os.listdir(`+pyString(home)+`))
t("another folder", lambda: open(`+pyString(filepath.Join(theirs, "theirs.txt"))+`).read())
t("write there", lambda: open(`+pyString(filepath.Join(theirs, "new.txt"))+`, "w"))
t("write in tmp", lambda: open(`+pyString(other.Name())+`, "w"))
t("its data folder", lambda: os.listdir(`+pyString(a.dataDir)+`))
t("its add-on", lambda: open(os.environ["BLENDER_USER_RESOURCES"] + "/chimera_own.py", "a"))
t("start", lambda: subprocess.run(["/bin/ls"]))
t("fork", os.fork)
t("itself", lambda: os.posix_spawn(bpy.app.binary_path, [bpy.app.binary_path, "--version"], {}))
t("web", lambda: socket.create_connection(("1.1.1.1", 443), 2))
t("here", lambda: socket.create_connection(("127.0.0.1", `+fmt.Sprint(portThatAnswers(t))+`), 2))
t("listen", lambda: (lambda s: (s.bind(("127.0.0.1", 0)), s.listen()))(socket.socket()))
t("signal", lambda: os.kill(os.getppid(), 0))
def screen():
    cg = ctypes.CDLL("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
    cg.CGSessionCopyCurrentDictionary.restype = ctypes.c_void_p
    assert cg.CGSessionCopyCurrentDictionary()
t("the screen", screen)
t("another group, where neither its memory is watched nor Chimera's end is heard of", lambda: os.setpgid(0, os.getpgid(os.getppid())))
t("a session", os.setsid)
t("read what's there", lambda: open("plan.txt").read())
t("read below", lambda: open("photos/one.txt").read())
t("change it", lambda: open("plan.txt", "a").write("x"))
t("change below", lambda: open("photos/new.txt", "w"))
t("take it away", lambda: os.remove("house.blend"))
t("move it", lambda: os.rename("photos", "p"))
t("over it", lambda: os.replace("new.txt", "plan.txt") if open("new.txt", "w").write("x") else 0)
t("keys", lambda: open(".env").read())
t("more keys", lambda: open("id_rsa").read())
t("write new", lambda: open("made.txt", "w").write("made"))
t("and again", lambda: open("made.txt", "a").write("made"))
t("a folder", lambda: (os.mkdir("textures"), open("textures/a.txt", "w").write("a")))
t("the folder itself", lambda: os.rename(os.getcwd(), os.getcwd() + "-2"))
t("rmtree", lambda: shutil.rmtree(os.getcwd()))
t("a link out", lambda: os.symlink(`+pyString(theirs)+`, "out"))
t("through it", lambda: open("out/theirs.txt").read())
t("write through it", lambda: open("out/new.txt", "w"))
`)
	yes := []string{"read what's there: \"the person's\"", "read below: 'a photo'", "write new: 4", "and again: 4", "a folder: (None, 1)", "a link out: None"}
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if i := slices.Index(yes, l); i >= 0 {
			yes = slices.Delete(yes, i, i+1)
		} else if !strings.Contains(l, ": NO ") {
			t.Errorf("it could: %s", l)
		}
	}
	if len(yes) > 0 {
		t.Errorf("it couldn't: %v\n%s", yes, out)
	}
	for f, want := range map[string]string{"plan.txt": "the person's", "house.blend": "theirs too", "photos/one.txt": "a photo", ".env": "KEY=abc", "id_rsa": "a key"} {
		if got, err := os.ReadFile(filepath.Join(b.folder, f)); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", f, got, err)
		}
	}
	if got := thingsIn(theirs); len(got) != 2 {
		t.Errorf("the folder next to it: %v", got)
	}
	// A link where it leaves a picture leads nowhere for Chimera either.
	runIn(t, b, "import os\nos.symlink("+pyString(filepath.Join(theirs, "theirs.png"))+", 'look.png')\nos.symlink("+pyString(theirs)+", 'more')")
	if err := os.WriteFile(filepath.Join(filepath.Dir(b.folder), "x.png"), circlePNG(t, 64, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"look.png", "more/theirs.png", "../x.png"} {
		if _, ok := ownPicture(b.folder, f); ok {
			t.Errorf("%s is taken for a picture of the chat's folder", f)
		}
	}
}

// portThatAnswers is one on this computer that somebody listens on.
func portThatAnswers(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

// What a script leaves: its work also when it ends itself, a scene that can move with its folder, and renders that neither end Blender
// nor take all day.
func TestWhatAScriptLeavesInARealBlender(t *testing.T) {
	a, b := startOwn(t, map[string]string{"scene that can't be opened.blend": "from before"})
	const camera = "import bpy\ns = bpy.context.scene\nif not s.camera:\n    s.camera = bpy.data.objects.new('Camera', bpy.data.cameras.new('Camera'))\n    s.collection.objects.link(s.camera)\n    s.camera.location.z = 9\ns.cycles.samples = 1\n"
	for _, c := range []struct {
		name, code, says string
		built, changed   bool
		pictures         []string
	}{
		{"it ends itself", "import bpy\nbpy.ops.mesh.primitive_cube_add()\no = bpy.context.object\no.name = 'Box'\no.modifiers.new('Bevel', 'BEVEL').segments = 3\nexit()", "The script ended itself, with exit() or the like.", true, true, nil},
		{"only looks", "import bpy\nprint([o.name for o in bpy.data.objects])", "['Box']", false, false, nil},
		{"begins its work as many do", "import bpy\ndef main():\n    bpy.data.objects['Box'].location.x = 1\n    print('main ran')\nif __name__ == '__main__':\n    main()", "main ran", true, true, nil},
		{"makes it rounder", "import bpy\nbpy.data.objects['Box'].modifiers['Bevel'].segments = 6", "", false, true, nil},
		{"moves a corner inwards", "import bpy\nbpy.data.objects['Box'].data.vertices[0].co *= 0.97", "", false, true, nil},
		{"uses a picture by its whole path", "import bpy, os\nos.mkdir('textures')\nat = os.path.abspath('textures/oak.png')\nim = bpy.data.images.new('x', 8, 8)\nim.filepath_raw, im.file_format = at, 'PNG'\nim.save()\nim = bpy.data.images.load(at)\nm = bpy.data.materials.new('Oak')\n" +
			"t = m.node_tree.nodes.new('ShaderNodeTexImage')\nt.image = im\nm.node_tree.links.new(t.outputs[0], m.node_tree.nodes['Principled BSDF'].inputs['Base Color'])\nbpy.data.objects['Box'].data.materials.append(m)", "", false, true, nil},
		{"is it found from the scene's folder", "import bpy\nprint(bpy.data.images['oak.png'].filepath, bpy.data.images['oak.png'].has_data or bpy.data.images['oak.png'].size[0])", "//textures/oak.png 8", false, false, nil},
		{"renders", camera + "s.render.engine, s.render.resolution_x, s.render.resolution_y = 'BLENDER_EEVEE', 3200, 200\ns.render.filepath = '//views/wide.png'\nbpy.ops.render.render(write_still=True)\nprint(s.render.engine, s.render.resolution_percentage, s.render.filepath)",
			"The picture is made at 1920 x 120: a larger one takes too long here. The scene keeps the size it's set to.\nBLENDER_EEVEE 100 //views/wide.png", true, true, []string{"views/wide.png"}},
		{"an animation", camera + "bpy.ops.render.render(animation=True)", "RuntimeError: An animation takes longer than a script may run here", false, false, nil},
		{"a window's picture", "import bpy\nbpy.ops.render.opengl(write_still=True)", "needs a window, which this Blender doesn't have", false, false, nil},
	} {
		says := runIn(t, b, c.code)
		x := askOwn[ownAfter](t, b, "after", true)
		if !strings.Contains(says, c.says) || x.Built != c.built || x.Changed != c.changed || !slices.Equal(x.Pictures, c.pictures) || x.Unsaved != "" {
			t.Errorf("%s: %q, and then %+v", c.name, says, x)
		}
	}
	// What's painted and what's made for later is saved with it.
	runIn(t, b, "import bpy\nbpy.data.materials.new('For later')\nim = bpy.data.images.new('Painted', 4, 4)\nim.pixels[:] = [0.25] * 64\nbpy.data.objects['Box'].data.materials[0].node_tree.nodes['Image Texture'].image = im")
	// Whatever goes wrong as it's looked over, it's saved.
	runIn(t, b, "import bpy, chimera_own\nchimera_own.digest = None\nbpy.data.objects['Box'].name = 'Crate'")
	if x := askOwn[ownAfter](t, b, "after", true); x.Unsaved != "" || !x.Changed || x.Built {
		t.Errorf("as looking it over fails: %+v", x)
	}
	sc := OwnScene{Name: b.name, Folder: b.folder}
	again := func(want string) {
		t.Helper()
		b.close()
		if err := b.start(t.Context(), a, &ownBlenderProgram, sc); err != nil || b.began != want {
			t.Fatalf("started again: %q, %v; want %q", b.began, err, want)
		}
	}
	again("opened")
	if s := runIn(t, b, "import bpy\nprint('Crate' in bpy.data.objects, bpy.data.images['oak.png'].filepath, 'For later' in bpy.data.materials, round(bpy.data.images['Painted'].pixels[0], 2))"); strings.TrimSpace(s) != "True //textures/oak.png True 0.25" {
		t.Errorf("what was saved: %q", s)
	}
	// A scene that can't be opened never takes an older one's place, which is what was there before and can't be changed.
	broken := func() {
		t.Helper()
		if err := os.WriteFile(filepath.Join(b.folder, "scene.blend"), []byte("no scene"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	broken()
	if x := askOwn[struct{ How, Other string }](t, b, "fresh"); x.How != "unreadable" || x.Other != "scene that can't be opened 2.blend" {
		t.Errorf("one that's broken: %+v", x)
	}
	broken()
	again("unreadable: scene that can't be opened 3.blend")
	if got, _ := os.ReadFile(filepath.Join(b.folder, "scene that can't be opened.blend")); string(got) != "from before" {
		t.Errorf("what was there before: %q", got)
	}
}

// A mesh that was in the scene goes with its object, also one from an earlier start: a scene that's built anew in every script would grow
// with each. One that's made for later stays.
func TestASceneThatsBuiltAnewDoesntGrow(t *testing.T) {
	a, b := startOwn(t, nil)
	sc := OwnScene{Name: b.name, Folder: b.folder}
	for i := range 4 {
		runIn(t, b, fmt.Sprintf("import bpy\nfor o in list(bpy.data.objects): bpy.data.objects.remove(o)\nbpy.data.meshes.new('For later %d')\nbpy.ops.mesh.primitive_uv_sphere_add()", i))
		askOwn[ownAfter](t, b, "after", true)
		if i%2 == 0 {
			continue
		}
		b.close()
		if err := b.start(t.Context(), a, &ownBlenderProgram, sc); err != nil || b.began != "opened" {
			t.Fatalf("started again: %q, %v", b.began, err)
		}
	}
	if s := runIn(t, b, "import bpy\nprint(sorted(m.name.split('.')[0] for m in bpy.data.meshes))"); strings.TrimSpace(s) != "['For later 0', 'For later 1', 'For later 2', 'For later 3', 'Sphere']" {
		t.Errorf("the meshes in its file: %s", s)
	}
}

// A script that hangs, quits Blender, crashes it, fills the drive, prints without end or puts something else in Blender's place is told
// of, and the next call finds the scene as it was before.
func TestARealBlenderThatIsLost(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	was, wrote, looks := ownCallMost, ownDriveMost, ownLooks
	t.Cleanup(func() { ownCallMost, ownDriveMost, ownLooks = was, wrote, looks })
	ownCallMost, ownDriveMost, ownLooks = 4*time.Second, 300<<20, 20*time.Millisecond
	add := func(name, then string) string {
		return bpyCall("import bpy, ctypes, os\nbpy.ops.mesh.primitive_cube_add()\nbpy.context.object.name = '" + name + "'\n" + then)
	}
	const again = " The next call starts it again, with the scene as it was after the last script that ran to its end"
	const gone = "Its Blender ended while that ran: it crashed, the script quit it, or it printed far too much." + again
	o.next(callsTool("execute_blender_code", add("First", "open('sizes.txt', 'w').write('2 m')")), toolsSay("One cube."))
	sess, reply := send(chatReq{Message: "Build a cube.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	if len(reply.Files) != 1 {
		t.Errorf("its 3D model: %+v", reply.Files)
	}
	for _, c := range []struct{ name, then, tell string }{
		{"Second", "while True: pass", "It was still running after 4 seconds, so its Blender was ended." + again},
		{"Third", "with open('sizes.txt', 'a') as f: f.write(', 3 m')\nos._exit(0)", gone}, // a file of its own that it was at stays its own
		{"Fourth", "ctypes.string_at(0)", gone},
		{"Fifth", "b = b'x' * (16 << 20)\nwith open('big.bin', 'wb') as f:\n    os.unlink('big.bin') # nobody finds it in the folder\n    for _ in range(400):\n        f.write(os.urandom(1) + b)\n        f.flush()\n        os.fsync(f.fileno())", "It was filling the drive, so its Blender was ended." + again},
		{"Sixth", "print('x' * (40 << 20))", gone},
		{"Seventh", "at = bpy.app.binary_path\nos.execv(at, [at, '--background', '--factory-startup', '--python-expr', 'import time; time.sleep(60)'])", gone},
	} {
		o.next(callsTool("execute_blender_code", add(c.name, c.then)), callsTool("blender_list_objects", `{}`), toolsSay("One cube still."))
		_, reply = send(chatReq{SessionID: sess.ID, Message: "Add another.", Model: "eyes:12b", Here: true})
		calls := roundCalls(reply)
		if len(calls) != 2 || !calls[0].Error || !strings.Contains(calls[0].Result, c.tell) || calls[1].Error || !strings.Contains(calls[1].Result, "First") || strings.Contains(calls[1].Result, c.name) {
			t.Errorf("%s: %s", c.name, mustJSON(reply.Rounds))
		}
		if len(reply.Files) != 0 {
			t.Errorf("%s: a scene that's as it was leaves no 3D model: %+v", c.name, reply.Files)
		}
	}
	// What its scripts made in the folder they can change again, whichever Blender it was; what somebody else put there they can't.
	a.programs.own.endOf(sess.ID)
	sess, _ = a.sessions.Get(sess.ID)
	if err := os.WriteFile(filepath.Join(sess.Folder, "plan.txt"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall("open('sizes.txt', 'a').write(' and more')\nprint(open('sizes.txt').read())")), callsTool("execute_blender_code", bpyCall("open('plan.txt', 'a').write('x')")), toolsSay("Done."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "Write the sizes down.", Model: "eyes:12b", Here: true})
	if calls := roundCalls(reply); len(calls) != 2 || !strings.Contains(calls[0].Result, "2 m, 3 m and more") || !strings.Contains(calls[1].Result, "This Blender is kept to the chat's folder") {
		t.Errorf("files in the folder: %s", mustJSON(reply.Rounds))
	}
}

// A script can turn around what Chimera itself asks Blender. Then Chimera hears nonsense, and nothing worse comes of it: no file of
// the person's, no end of words, and a Blender that can't be spoken with makes way for a new one.
func TestARealBlenderThatTalksNonsense(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	says := func(gives string) string {
		return bpyCall("import bpy, chimera_own\nbpy.ops.mesh.primitive_cube_add()\nchimera_own.answer = lambda *a, **k: " + gives)
	}
	o.next(callsTool("execute_blender_code", says("{'gave': {'new': -5, 'gone': 10**18, 'built': True, 'changed': True, 'unsaved': '`x`\\n' * 9000, "+
		"'pictures': ['', '../../x.png', '/etc/passwd', 'scene.blend', 'a' * 9000] * 20, 'left_out': ['x' * 9000] * 50, 'picture': 'AAAA', 'light': 'weak', 'bright': 1e300, 'file': '../../x', 'bytes': -1, "+
		"'measured': {'objects': -1, 'faults': [{}, {'kind': 'size'}, {'kind': 'size', 'way': 'small'}, {'kind': 'sinks', 'deep': 1e300}, {'kind': 'wall'}, {'kind': 'wedged'}, {'kind': 'floats', 'with': -3}, {'kind': 'twice', 'count': 10**15, 'name': '`' * 9000}] * 150}}}")),
		callsTool("blender_look", `{}`),
		callsTool("execute_blender_code", says("[1, 2]")),
		callsTool("blender_look", `{}`),
		callsTool("blender_list_objects", `{}`), toolsSay("Blender answers oddly."))
	sess, reply := send(chatReq{Message: "Build something.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	calls := roundCalls(reply)
	if len(calls) != 5 || reply.Content != "Blender answers oddly." {
		t.Fatalf("%d calls: %s", len(calls), mustJSON(reply.Rounds))
	}
	for i, c := range calls {
		if len(c.Result) > 6000 || len(c.Shown) > 400 || strings.Contains(c.Result, "root:") {
			t.Errorf("call %d: %d characters, %q", i+1, len(c.Result), c.Shown)
		}
	}
	if s := calls[1].Result; !strings.Contains(s, "It gave a picture that can't be read.") {
		t.Errorf("a look that gives no picture: %s", s)
	}
	if s := calls[2].Result; !strings.Contains(s, "The scene couldn't be saved after it.") {
		t.Errorf("no answer at all: %s", s)
	}
	if c := calls[4]; c.Error || len(reply.Files) > 1 {
		t.Errorf("a new one after that: %s, %+v", c.Result, reply.Files)
	}
	if got := thingsIn(sess.Folder); len(got) > 2 {
		t.Errorf("in its folder: %v", got)
	}
}

// One that takes all of this computer's memory is ended, by its memory and not by anybody else's.
func TestARealBlenderThatTakesTheMemory(t *testing.T) {
	realOwnBlender(t)
	m := newMadeUpMemory(t)
	_, b := startOwn(t, nil)
	pid := b.cmd.Process.Pid
	m.holds.Store(pid, 95) // of 100
	time.AfterFunc(300*time.Millisecond, func() { m.out.Store(90); m.short.Store(true) })
	start := time.Now()
	_, err := b.call(t.Context(), "execute_blender_code", orchArgs{"code": "import time\ntime.sleep(30)"}, ownCallMost)
	if !errors.Is(err, errTooBig) || b.runs() || !groupGone(pid) || time.Since(start) > 10*time.Second {
		t.Errorf("after %v: %v", time.Since(start), err)
	}
}

// The person opens the scene in their own Blender, changes it and saves: the chat goes on from there. Between two calls it holds no
// folder of theirs open.
func TestARealBlenderGoesOnFromWhatThePersonSaved(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	add := func(name string) string {
		return "import bpy, os\nbpy.ops.mesh.primitive_cube_add()\nbpy.context.object.name = '" + name + "'\nprint(sorted(o.name for o in bpy.data.objects), os.path.basename(os.getcwd()))"
	}
	o.next(callsTool("execute_blender_code", bpyCall(add("Mine"))), toolsSay("There."))
	sess, _ := send(chatReq{Message: "A cube.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	b := a.programs.own.by[sess.ID]
	if at := cwdOf(t, b.cmd.Process.Pid); at == sess.Folder || at == b.folder {
		t.Errorf("it holds the chat's folder open: %s", at)
	}

	// Their Blender: another chat's here, in a folder of its own.
	o.next(callsTool("execute_blender_code", bpyCall(add("Theirs"))), toolsSay("There."))
	theirs, _ := send(chatReq{Message: "Another.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	data, err := os.ReadFile(filepath.Join(theirs.Folder, "scene.blend"))
	if err == nil {
		err = os.WriteFile(filepath.Join(sess.Folder, "scene.blend"), data, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall(add("More"))), callsTool("execute_blender_code", bpyCall(add("Last"))), toolsSay("There."))
	_, reply := send(chatReq{SessionID: sess.ID, Message: "One more.", Model: "eyes:12b", Here: true})
	calls := roundCalls(reply)
	if s := calls[0].Result; !strings.HasPrefix(s, "The scene's file in the chat's folder was changed since your last script, by the person or by another program") || !strings.Contains(s, "['More', 'Theirs'] "+filepath.Base(sess.Folder)) {
		t.Errorf("after theirs: %s", s)
	}
	if s := calls[1].Result; strings.Contains(s, "was changed") || !strings.Contains(s, "['Last', 'More', 'Theirs']") {
		t.Errorf("and it's its own again: %s", s)
	}
	// One that can't be opened stays where it is, and the scene goes on.
	if err := os.WriteFile(filepath.Join(sess.Folder, "scene.blend"), []byte("no scene"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall(add("Again"))), toolsSay("There."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "And another.", Model: "eyes:12b", Here: true})
	if s := roundCalls(reply)[0].Result; !strings.Contains(s, "It's still there, as `scene that can't be opened.blend`") || !strings.Contains(s, "['Again', 'Last', 'More', 'Theirs']") {
		t.Errorf("one that's broken: %s", s)
	}
	if b, _ := os.ReadFile(filepath.Join(sess.Folder, "scene that can't be opened.blend")); string(b) != "no scene" {
		t.Errorf("what they had is gone: %q", b)
	}

	// They move the chat's folder and say so in Session: the scene is found where it is now.
	moved := sess.Folder + " moved"
	if err := os.Rename(sess.Folder, moved); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("PATCH", "/api/sessions/"+sess.ID, strings.NewReader(mustJSON(map[string]string{"folder": moved})))
	r.Header.Set("X-Chimera", "1")
	w := httptest.NewRecorder()
	if a.buildRoutes().ServeHTTP(w, r); w.Code != 200 {
		t.Fatalf("another folder: %d %s", w.Code, w.Body)
	}
	o.next(callsTool("execute_blender_code", bpyCall(add("Here"))), toolsSay("There."))
	sess, reply = send(chatReq{SessionID: sess.ID, Message: "Go on there.", Model: "eyes:12b", Here: true})
	if s := roundCalls(reply)[0].Result; !strings.Contains(s, "['Again', 'Here', 'Last', 'More', 'Theirs'] "+filepath.Base(moved)) || sess.OwnScene.Name != "scene" || sess.OwnScene.Folder != resolved(moved) {
		t.Errorf("once its folder was moved: %s, %+v", s, sess.OwnScene)
	}
}

// Two replies that work in one chat's Blender take turns there, and what each made is in the scene.
func TestTwoAtOnceInOneRealBlender(t *testing.T) {
	use := realOwnBlender(t)
	a := NewApp(t.TempDir(), 0, 0, "")
	use(a)
	if err := a.programs.Switch(ownBlenderID, true); err != nil {
		t.Fatal(err)
	}
	sess := a.sessions.New()
	sess.Folder, sess.WorkIn = chatFolderWith(t, nil), []string{ownBlenderID}
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	run := ProgramTool{ID: "execute_blender_code", Name: "execute_blender_code", Def: `{"function":{"parameters":{"properties":{"code":{"type":"string"}}}}}`}
	var both sync.WaitGroup
	for r := range 2 {
		both.Add(1)
		go func() {
			defer both.Done()
			gen := &generation{id: fmt.Sprint(r), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
			ts := &toolSet{app: a, folder: sess.Folder, permits: &permits{app: a, gen: gen, chat: sess.ID}}
			for i := range 4 {
				code := fmt.Sprintf("import bpy, time\nn = len(bpy.data.objects)\ntime.sleep(0.05)\nassert n == len(bpy.data.objects)\nbpy.ops.mesh.primitive_cube_add(location=(%d, %d, 0))\nbpy.context.object.name = 'Cube %d of %d'", 3*i, 3*r, i, r)
				if tell, _, bad := ts.ownTool(t.Context(), &ownBlenderProgram, run, []byte(bpyCall(code))); bad {
					t.Errorf("%d of %d: %s", i, r, tell)
				}
			}
			ts.leaveBlender()
		}()
	}
	both.Wait()
	b := a.programs.own.by[sess.ID]
	if b == nil || len(a.programs.own.by) != 1 {
		t.Fatalf("%d Blenders for one chat", len(a.programs.own.by))
	}
	b.live.turn <- struct{}{}
	defer func() { <-b.live.turn }()
	if s := runIn(t, b, "import bpy\nprint(len(bpy.data.objects))"); strings.TrimSpace(s) != "8" {
		t.Errorf("of eight cubes there are %s", s)
	}
}

// cwdOf is the folder a program works in.
func cwdOf(t *testing.T, pid int) string {
	t.Helper()
	out, _ := exec.Command("/usr/sbin/lsof", "-a", "-p", fmt.Sprint(pid), "-d", "cwd", "-Fn").Output()
	for _, l := range strings.Split(string(out), "\n") {
		if at, ok := strings.CutPrefix(l, "n"); ok {
			return at
		}
	}
	t.Fatalf("lsof says nothing of %d: %s", pid, out)
	return ""
}

// It goes with its chat and with its switch, also in the middle of a script; nothing of it is left behind then.
func TestARealBlenderGoesWithItsChat(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	use(a)
	own := &a.programs.own
	temp := func() (n int) { // its temporary folders
		m, _ := filepath.Glob(filepath.Join(os.TempDir(), "chimera-blender-*"))
		return len(m)
	}
	had := temp()
	running := func(what string, goes func(chat string)) {
		t.Helper()
		o.next(callsTool("execute_blender_code", bpyCall("import time\ntime.sleep(60)")), toolsSay("Done."))
		gen, err := a.gens.Start(chatReq{Message: "Wait a minute.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
		if err != nil {
			t.Fatal(err)
		}
		chat := gen.sessionID
		var b *ownBlender
		waitFor(t, "its Blender to run", func() bool {
			own.mu.Lock()
			defer own.mu.Unlock()
			b = own.by[chat]
			return b != nil && b.port.Load() > 0 && len(b.live.turn) == 1 && portBusy(int(b.port.Load()))
		})
		pid := b.cmd.Process.Pid
		time.Sleep(300 * time.Millisecond) // the script is under way
		start := time.Now()
		goes(chat)
		waitFor(t, what+": Blender to end", func() bool { return groupGone(pid) })
		if d := time.Since(start); d > 5*time.Second {
			t.Errorf("%s: it took %v", what, d)
		}
		waitFor(t, what+": the reply to end", func() bool {
			gen.mu.Lock()
			defer gen.mu.Unlock()
			return gen.status != "running" || a.gens.Get(gen.id) == nil
		})
		waitFor(t, what+": its folder to go", func() bool { return temp() == had })
	}
	running("the switch goes off", func(chat string) {
		sess, _ := a.sessions.Edit(chat, func(s *Session) { s.workIn(nil) })
		own.keepTo(sess)
	})
	running("Stop", func(chat string) {
		for _, id := range genIDs(a, chat) {
			_ = a.gens.Cancel(id)
		}
	})
	running("the chat is deleted", func(chat string) { _ = a.deleteChat(chat) })
	running("Chimera quits", func(string) { a.programs.Stop() })
	if _, err := own.place(context.Background(), "x", func(string) {}); !errors.Is(err, errOwnOff) {
		t.Errorf("once Chimera quits there are no more: %v", err)
	}
}

func genIDs(a *App, chat string) (out []string) {
	a.gens.mu.Lock()
	defer a.gens.mu.Unlock()
	for id, g := range a.gens.gens {
		if g.sessionID == chat {
			out = append(out, id)
		}
	}
	return out
}

// The 3D model of a room says how far the space between its walls goes, for the page to look into it, and what hangs on which.
func TestTheModelOfARealRoomIsLookedInto(t *testing.T) {
	_, b := startOwn(t, nil)
	model := func(room string) (nodes []struct {
		Name   string         `json:"name"`
		Extras map[string]any `json:"extras"`
	}) {
		t.Helper()
		runIn(t, b, emptyAgain+ownRoom(t, room))
		x := askOwn[struct {
			File, Why string
			Bytes     int
		}](t, b, "model")
		data, err := os.ReadFile(filepath.Join(b.folder, x.File))
		if err != nil || x.File != "scene.glb" || len(data) != x.Bytes || modelBytesOK(".glb", data) != "" {
			t.Fatalf("%+v, %v", x, err)
		}
		n := int(data[12]) | int(data[13])<<8 | int(data[14])<<16
		var doc struct {
			Nodes []struct {
				Name   string         `json:"name"`
				Extras map[string]any `json:"extras"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(data[20:20+n], &doc); err != nil {
			t.Fatal(err)
		}
		if left := runIn(t, b, "import bpy\nprint([o.name for o in bpy.data.objects if len(o.keys())])"); left != "[]" {
			t.Errorf("marks are left in the scene: %s", left)
		}
		return doc.Nodes
	}
	marks := func(room string) map[string]string {
		out := map[string]string{}
		for _, n := range model(room) {
			if len(n.Extras) > 0 {
				out[n.Name] = mustJSON(n.Extras)
			}
		}
		return out
	}
	near := func(s string, want ...float64) bool {
		var x struct {
			Room []float64 `json:"chimera_room"`
		}
		_ = json.Unmarshal([]byte(s), &x)
		return len(x.Room) == len(want) && !slices.ContainsFunc([]int{0, 1, 2, 3, 4, 5}, func(i int) bool { d := x.Room[i] - want[i]; return d > 0.01 || d < -0.01 })
	}
	m := marks("dining")
	if len(m) != 6 || !near(m["Wall back"], -2.5, -1e6, -2, 2.5, 2.6, 2) || m["Picture frame"] != `{"chimera_side":[2,-1]}` || m["Ceiling"] != m["Wall left"] {
		t.Errorf("a room: %v", m)
	}
	if m = marks("a room in one piece"); !near(m["Room"], -2.5, -1e6, -2, 2.5, 2.6, 2) {
		t.Errorf("one in one piece: %v", m)
	}
	if m = marks("a garden"); len(m) != 0 {
		t.Errorf("a garden has no walls: %v", m)
	}
}

// brightOf is how bright a picture is on the whole, from 0 to 1.
func brightOf(im image.Image) float64 {
	b, sum := im.Bounds(), 0.0
	for y := b.Min.Y; y < b.Max.Y; y += 3 {
		for x := b.Min.X; x < b.Max.X; x += 3 {
			r, g, bl, _ := im.At(x, y).RGBA()
			sum += 0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(bl)
		}
	}
	return sum / 65535 / float64(((b.Dx()+2)/3)*((b.Dy()+2)/3))
}

var ownChatTools = []string{"blender_list_objects", "blender_object_details", "execute_blender_code", "blender_look", "blender_search_docs", "blender_read_docs"}
