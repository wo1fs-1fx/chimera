package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The excavator test of Dec 15 (VMC test 4, Qwen3.8 Flash Next with its tools): the person asked for a script
// called excavator.py, and the model wrote two checks of its own beside it, check_apply.py (a cube of its own,
// to try transform_apply) and check_framing.py (it runs excavator.py, then renders a preview). The newest of
// them when the visual memory was switched on was check_framing.py, which Chimera picked.
const (
	vmcTest4Asked = "Write a Blender Python script called excavator.py in this chat's folder (use write_file) that builds a simple orange tracked excavator from basic shapes: two tracks, an upper body, a cab, a boom, a stick and a bucket, each its own object with a clear name (Track_L, Track_R, Body, Cab, Boom, Stick, Bucket), standing on a ground plane, with a camera that frames it and a sun light. It has to run on its own with blender -b --python excavator.py. Don't render it."
	vmcTest4Apply = `import bpy

bpy.ops.object.select_all(action="SELECT")
bpy.ops.object.delete()

bpy.ops.mesh.primitive_cube_add(size=1.0, location=(0.0, -0.95, 0.45))
obj = bpy.context.active_object
print("after add:      location", tuple(obj.location))
obj.scale = (3.4, 0.7, 0.9)
bpy.ops.object.transform_apply(scale=True)
print("after apply:    location", tuple(obj.location))
bpy.context.view_layer.update()
print("matrix_world t: ", tuple(obj.matrix_world.translation))
`
	vmcTest4Framing = `import runpy
import bpy

runpy.run_path("excavator.py", run_name="__main__")

scene = bpy.context.scene
scene.render.engine = "CYCLES"
scene.cycles.device = "CPU"
scene.cycles.samples = 16
scene.render.resolution_x = 480
scene.render.resolution_y = 300
scene.render.filepath = "runs/preview.png"
scene.render.image_settings.file_format = "PNG"
bpy.ops.render.render(write_still=True)
print("preview written")
`
)

// vmcTest4Excavator is a stand-in for the excavator script: a Blender script some kilobytes long.
var vmcTest4Excavator = "\"\"\"excavator.py - build a simple orange tracked excavator from basic shapes.\"\"\"\n\nimport bpy\n\n" +
	strings.Repeat("bpy.ops.mesh.primitive_cube_add(size=1.0, location=(0.0, 0.0, 0.5))\n", 40)

type vmcPickFile struct {
	rel, data string
	age       time.Duration // how long ago it last changed
}

// vmcTest4Files are the excavator test's three scripts, as the folder had them when the visual memory was
// switched on: check_apply.py, then excavator.py, then check_framing.py, the newest.
func vmcTest4Files() []vmcPickFile {
	return []vmcPickFile{
		{"check_apply.py", vmcTest4Apply, 12 * time.Minute},
		{"excavator.py", vmcTest4Excavator, 4 * time.Minute},
		{"check_framing.py", vmcTest4Framing, 2 * time.Minute},
	}
}

// vmcPickFolder is a chat folder holding files, each last changed its age ago.
func vmcPickFolder(t *testing.T, files ...vmcPickFile) string {
	t.Helper()
	folder := t.TempDir()
	vmcPickWrite(t, folder, files...)
	return folder
}

func vmcPickWrite(t *testing.T, folder string, files ...vmcPickFile) {
	t.Helper()
	now := time.Now()
	for _, f := range files {
		p := filepath.Join(folder, filepath.FromSlash(f.rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.data), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-f.age), now.Add(-f.age)); err != nil {
			t.Fatal(err)
		}
	}
}

// vmcPickChat is a chat on folder whose person wrote each of asked, each answered by reply.
func vmcPickChat(folder, reply string, asked ...string) *Session {
	s := &Session{Folder: folder}
	at := time.Now().Add(-time.Hour)
	for _, words := range asked {
		s.Messages = append(s.Messages, SessionMessage{Role: "user", Content: words, At: at}, SessionMessage{Role: "assistant", Content: reply, At: at})
	}
	return s
}

// Picking by itself, Chimera takes the file the person's own messages name, of the likeliest kind: the
// excavator test's excavator.py, not the newer check the model wrote beside it, however the person wrote the
// name; a page they named, not a newer page or the page in a reply. The rule as it was decides among the files
// they named, and when they named none. What the model or Chimera wrote names nothing, a name that's part of a
// longer one or of another folder's path doesn't count, and a picture or a 3D model they named doesn't come
// before the work (a reference photo, a model a game loads), nor is a picture they attached ever picked.
func TestAPickTakesTheFileThePersonNamed(t *testing.T) {
	test4 := vmcPickFolder(t, vmcTest4Files()...)
	if got := vmcChatPickFor(vmcPickChat(test4, "Done.", vmcTest4Asked), time.Time{}); got != "excavator.py" {
		t.Errorf("the excavator test picked %q, want excavator.py", got)
	}
	for _, words := range []string{"Make the boom longer in `Excavator.py`.", "run ./excavator.py again", "open " + test4 + "/excavator.py",
		`the script "excavator.py": make the cab smaller`, "excavator.py's boom is too short", "fix line 12 of excavator.py:12, please"} {
		if got := vmcChatPickFor(vmcPickChat(test4, "Done.", words), time.Time{}); got != "excavator.py" {
			t.Errorf("%q picked %q, want excavator.py", words, got)
		}
	}
	// Only the person's own words: the model's replies and Chimera's own message name check_apply.py (the
	// oldest), and the person named nothing, so it's the rule as it was.
	s := vmcPickChat(test4, "I wrote check_apply.py to see what transform_apply does.", "build a simple orange tracked excavator in Blender")
	s.Messages = append(s.Messages, SessionMessage{Role: "user", By: byChimera, Content: "Chimera made check_apply.py's characters."})
	if got := vmcChatPickFor(s, time.Time{}); got != "excavator.py" {
		t.Errorf("a name in the model's reply or Chimera's message: picked %q, want excavator.py", got)
	}
	// Two files of one kind named: the rule as it was among them (a check that runs the other gives way).
	if got := vmcChatPickFor(vmcPickChat(test4, "ok", "write excavator.py, then check_framing.py to render it"), time.Time{}); got != "excavator.py" {
		t.Errorf("both named: picked %q", got)
	}

	// How a file is named: by its own name or its path, a word of its own in any case; not as part of a longer
	// name or of another folder's path, which leaves the newer b.py.
	two := vmcPickFolder(t, vmcPickFile{"a.py", "import bpy\n", 20 * time.Minute}, vmcPickFile{"b.py", "import bpy\n", 10 * time.Minute},
		vmcPickFile{"old/c.py", "import bpy\n", time.Hour})
	for words, want := range map[string]string{
		"change a.py":                     "a.py",
		"A.PY is the one":                 "a.py",
		"see (a.py).":                     "a.py",
		"a.py.":                           "a.py",
		"my_a.py":                         "b.py",
		"a.py.bak":                        "b.py",
		"a.pyc":                           "b.py",
		"old/a.py":                        "b.py",
		"../a.py":                         "b.py",
		"the_a.py and a.py-backup":        "b.py",
		"data.a.py":                       "b.py",
		"c.py, in old":                    "old/c.py", // its own name alone names it, in a folder too
		"/somewhere/else/a.py":            "b.py",
		"nothing named":                   "b.py",
		"open " + two + "/a.py":           "a.py",
		"open " + two + "/old/../a.py":    "b.py",
		"open " + two + "/old/c.py, then": "old/c.py",
	} {
		if got := vmcChatPickFor(vmcPickChat(two, "ok", words), time.Time{}); got != want {
			t.Errorf("%q picked %q, want %q", words, got, want)
		}
	}
	// A page named beside a newer page; a file in a folder by its path there, or its own name alone.
	sub := vmcPickFolder(t, vmcPickFile{"site/index.html", "<!doctype html><title>bakery</title>", 30 * time.Minute},
		vmcPickFile{"draft.html", "<!doctype html><title>draft</title>", 5 * time.Minute})
	bakery := "make a landing page for the bakery in site/index.html"
	if got := vmcChatPickFor(vmcPickChat(sub, "ok", bakery), time.Time{}); got != "site/index.html" {
		t.Errorf("a page named beside a newer page: picked %q", got)
	}
	// The page in a reply is weighed against the file the names give as before: it goes when it's the newer
	// (a chat whose page went into the file it named once, and has changed in its replies since), not when
	// it's older; a newer file the person didn't name doesn't count against it.
	for _, c := range []struct {
		age  time.Duration
		want string
	}{{0, vmcChatReplyPage}, {15 * time.Minute, vmcChatReplyPage}, {45 * time.Minute, "site/index.html"}} {
		page := vmcPickChat(sub, "```html\n<!doctype html><html><body>a page in the reply</body></html>\n```", bakery)
		page.Messages[1].At = time.Now().Add(-c.age)
		if got := vmcChatPickFor(page, time.Time{}); got != c.want {
			t.Errorf("a page in a reply %v old beside the page named: picked %q, want %q", c.age, got, c.want)
		}
	}
	for words, want := range map[string]string{
		"make index.html brighter":           "site/index.html",
		"see ./site/index.html":              "site/index.html",
		"old/site/index.html is the old one": "draft.html",
		"./index.html":                       "draft.html", // the folder's own index.html, which isn't there
	} {
		if got := vmcChatPickFor(vmcPickChat(sub, "ok", words), time.Time{}); got != want {
			t.Errorf("%q picked %q, want %q", words, got, want)
		}
	}
	// The likeliest kind first: a picture and a 3D model the person named don't come before an unnamed page.
	game := vmcPickFolder(t, vmcPickFile{"game.html", "<!doctype html><title>game</title>", time.Hour},
		vmcPickFile{"refs/photo.jpg", "jpeg", time.Minute}, vmcPickFile{"assets/knight.glb", "glTF", time.Minute})
	if got := vmcChatPickFor(vmcPickChat(game, "ok", "make a game like refs/photo.jpg with assets/knight.glb in it"), time.Time{}); got != "game.html" {
		t.Errorf("a named picture and model beside the work: picked %q", got)
	}
	// A picture the person attached is never picked by itself, named or not.
	att := vmcPickFolder(t, vmcPickFile{"poster.png", "png", time.Hour}, vmcPickFile{"reference.png", "png", time.Minute})
	withRef := vmcPickChat(att, "ok", "make me a poster like reference.png")
	withRef.Messages[0].Attached = []AttachedFile{{Path: "reference.png", Kind: "picture"}}
	if got := vmcChatPickFor(withRef, time.Time{}); got != "poster.png" {
		t.Errorf("a picture the person attached and named: picked %q", got)
	}
}

// With no file named, a smaller Blender script that runs one other with runpy's run_path (as a statement of its
// own, or as __main__) gives way to the one it runs: the excavator test's check_framing.py to excavator.py. One
// that runs several (a scene put together from its parts), one bigger than what it runs (the work, running a
// helper), one that only loads another's functions, one that runs it with exec or in a comment, and one that
// runs a file that isn't a Blender script stay as the rule had them: the newest.
func TestAScriptThatRunsTheWorkGivesWayToIt(t *testing.T) {
	asked := "build a simple orange tracked excavator in Blender"
	if got := vmcChatPickFor(vmcPickChat(vmcPickFolder(t, vmcTest4Files()...), "ok", asked), time.Time{}); got != "excavator.py" {
		t.Errorf("the excavator test with no file named picked %q, want excavator.py", got)
	}
	work := vmcPickFile{"excavator.py", vmcTest4Excavator, 30 * time.Minute}
	for _, c := range []struct {
		why, runner string
		gives       bool
	}{
		{"as __main__, over lines", "import os, runpy\nimport bpy\n\nrunpy.run_path(  # the work :)\n    os.path.join(os.path.dirname(__file__), \"excavator.py\"),\n    run_name=\"__main__\",\n)\nbpy.ops.render.render(write_still=True)\n", true},
		{"a paren in a string first", "import runpy, bpy\nrunpy.run_path(init_globals={\"why\": \"a look :)\"}, path_name=\"excavator.py\")\n", true},
		{"the same one twice", "import runpy, bpy\nrunpy.run_path(\"excavator.py\")\nbpy.context.scene.render.resolution_x = 480\nrunpy.run_path(\"excavator.py\")\n", true},
		{"its result kept, as __main__", "import runpy, bpy\ng = runpy.run_path('./excavator.py', run_name='__main__')\n", true},
		{"run_path alone", "from runpy import run_path\nimport bpy\n\nrun_path(r\"C:\\work\\excavator.py\")\nbpy.context.scene.render.resolution_x = 480\n", true},
		{"a statement in a block", "import runpy, bpy\nif True:\n    runpy.run_path(\"excavator.py\")\n", true},
		{"its functions loaded", "import runpy, bpy\nns = runpy.run_path(\"excavator.py\")\nns[\"build\"]()\n", false},
		{"exec", "import bpy\nexec(open(\"excavator.py\").read())\n", false},
		{"in a comment", "import runpy, bpy\n# runpy.run_path(\"excavator.py\", run_name=\"__main__\")\nbpy.ops.mesh.primitive_cube_add()\n", false},
		{"a name only printed", "import runpy, bpy\nrunpy.run_path(\"setup.py\")\nprint(\"excavator.py\")\n", false},
		{"two of them", "import runpy, bpy\nrunpy.run_path(\"excavator.py\")\nrunpy.run_path(\"tracks.py\")\n", false},
		{"left open", "import runpy, bpy\nrunpy.run_path(\"excavator.py\"\n", false},
		{"bigger than what it runs", "import runpy, bpy\nrunpy.run_path(\"excavator.py\")\n" + strings.Repeat("bpy.ops.mesh.primitive_uv_sphere_add()\n", 120), false},
	} {
		folder := vmcPickFolder(t, work, vmcPickFile{"tracks.py", "import bpy\n" + strings.Repeat("bpy.ops.mesh.primitive_cube_add()\n", 120), 40 * time.Minute},
			vmcPickFile{"run.py", c.runner, time.Minute})
		want := "run.py"
		if c.gives {
			want = "excavator.py"
		}
		if got := vmcChatPickFor(vmcPickChat(folder, "ok", asked), time.Time{}); got != want {
			t.Errorf("%s: picked %q, want %q", c.why, got, want)
		}
	}
	// A run of a file that isn't a Blender script (no bpy): the one that runs it is the work.
	plain := vmcPickFolder(t, vmcPickFile{"data.py", "print('" + strings.Repeat("x", 4000) + "')\n", 30 * time.Minute},
		vmcPickFile{"scene.py", "import runpy, bpy\nrunpy.run_path(\"data.py\")\n", time.Hour}, vmcPickFile{"other.py", "import bpy\n", 2 * time.Hour})
	if got := vmcChatPickFor(vmcPickChat(plain, "ok", asked), time.Time{}); got != "scene.py" {
		t.Errorf("a run of a file that isn't a Blender script: picked %q", got)
	}
	// The whole chain: a check that runs a check that runs the work.
	chain := vmcPickFolder(t, work, vmcPickFile{"check_a.py", "import runpy, bpy\nrunpy.run_path(\"excavator.py\")\n" + strings.Repeat("#\n", 50), 5 * time.Minute},
		vmcPickFile{"check_b.py", "import runpy, bpy\nrunpy.run_path(\"check_a.py\")\n", time.Minute})
	if got := vmcChatPickFor(vmcPickChat(chain, "ok", asked), time.Time{}); got != "excavator.py" {
		t.Errorf("a chain of checks: picked %q", got)
	}
}

// vmcStandInScript is a Blender script the stand-in Blender (vmcStandIn) builds a scene of one part from.
func vmcStandInScript(src, part string) string {
	return src + fmt.Sprintf("# scene: {\"box\": [[0, 0, 0], [4, 2, 3]], \"parts\": [{\"name\": %q, \"box\": [[0, 0, 0], [4, 2, 3]]}]}\n", part)
}

// The excavator test in a chat, as it went: its folder as it was, the person's first message naming
// excavator.py, and the visual memory switched on with nothing chosen. It pictures excavator.py, picked by
// Chimera (so a reply's work can still move it on).
func TestTurningItOnPicturesTheScriptThePersonNamed(t *testing.T) {
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	e := newVMCSnapEnv(t)
	files := vmcTest4Files()
	for i := range files {
		files[i].data = vmcStandInScript(files[i].data, strings.TrimSuffix(files[i].rel, ".py"))
	}
	vmcPickWrite(t, e.folder, files...)
	e.send(vmcTest4Asked, "Done: excavator.py builds it, and check_framing.py renders a preview of it.")
	e.set(map[string]any{"on": true})
	e.wait()
	v := e.view()
	if v.Subject != "excavator.py" || v.Kind != "script" || v.Round != 0 || !vmcChatReadRecord(e.folder).Auto {
		t.Fatalf("switched on: subject %q (%s), round %d, error %q", v.Subject, v.Kind, v.Round, v.Error)
	}
}

// A subject Chimera picked keeps to a file the person named: it doesn't give way to a newer one they didn't
// (a picture the reply drew beside it), and one they didn't name gives way to the one they did that the reply
// made, not to a newer one beside it.
func TestAPickedSubjectKeepsToTheFileThePersonNamed(t *testing.T) {
	t.Run("named, it stays", func(t *testing.T) {
		e := newVMCSnapEnv(t)
		e.set(map[string]any{"on": true}) // picks art/poster.png: the only thing there
		e.wait()
		time.Sleep(20 * time.Millisecond)
		vmcTestPicture(t, filepath.Join(e.folder, "art", "drawing.png"), 400, 300, vmcBlue, 20, 20)
		e.send("make the colours of art/poster.png warmer", "Here's a sketch first: art/drawing.png.")
		if v := e.view(); v.Subject != "art/poster.png" || len(v.Rounds) != 1 {
			t.Fatalf("a newer picture the person didn't name took the place of the one they did: %q, %d rounds", v.Subject, len(v.Rounds))
		}
	})
	t.Run("unnamed, it gives way to the named", func(t *testing.T) {
		e := newVMCSnapEnv(t)
		e.set(map[string]any{"on": true})
		e.wait()
		time.Sleep(20 * time.Millisecond)
		vmcTestPicture(t, filepath.Join(e.folder, "art", "sign.png"), 400, 300, vmcBlue, 20, 20)
		vmcTestPicture(t, filepath.Join(e.folder, "art", "zz-sketch.png"), 400, 300, vmcRed, 20, 20)
		later := time.Now().Add(time.Second)
		os.Chtimes(filepath.Join(e.folder, "art", "zz-sketch.png"), later, later)
		e.send("draw the shop's sign as art/sign.png", "Here it is: art/sign.png, and a sketch.")
		if v := e.view(); v.Subject != "art/sign.png" || v.Round != 0 || !vmcChatReadRecord(e.folder).Auto {
			t.Fatalf("the picked subject didn't give way to the file the person named: %q, round %d", v.Subject, v.Round)
		}
	})
	t.Run("a page in a reply still takes over, as before", func(t *testing.T) {
		if chromePath() == "" {
			t.Skip("no Chrome here")
		}
		t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
		e := newVMCSnapEnv(t)
		vmcPickWrite(t, e.folder, vmcPickFile{"build.py", vmcStandInScript("import bpy\n", "Sign"), time.Minute})
		e.send("write build.py, a Blender script for the shop's sign", "Done: build.py.")
		e.set(map[string]any{"on": true})
		e.wait()
		if v := e.view(); v.Subject != "build.py" || v.Round != 0 {
			t.Fatalf("switched on: %q, round %d, error %q", v.Subject, v.Round, v.Error)
		}
		time.Sleep(20 * time.Millisecond)
		e.send("now show the sign on a web page", "Here's the page.\n\n```html\n<!doctype html><html><body><h1>The sign</h1></body></html>\n```")
		if v := e.view(); v.Subject != vmcChatReplyPage || v.Round != 0 {
			t.Fatalf("the page in the reply didn't take over the script it named: %q, round %d, error %q", v.Subject, v.Round, v.Error)
		}
	})
}

// A script Chimera picked doesn't give way to a check a reply wrote beside it that runs it (outside the
// script's own folder, so the script's round didn't change), but does to other work made since, as before.
func TestAPickedScriptDoesntGiveWayToACheckThatRunsIt(t *testing.T) {
	t.Setenv("CHIMERA_TEST_BLENDER", vmcStandIn(t))
	e := newVMCSnapEnv(t)
	vmcPickWrite(t, e.folder, vmcPickFile{"src/excavator.py", vmcStandInScript(vmcTest4Excavator, "Body"), time.Minute})
	e.set(map[string]any{"on": true})
	e.wait()
	if v := e.view(); v.Subject != "src/excavator.py" || v.Round != 0 {
		t.Fatalf("switched on: %q, round %d, error %q", v.Subject, v.Round, v.Error)
	}
	time.Sleep(20 * time.Millisecond)
	vmcPickWrite(t, e.folder, vmcPickFile{"check_framing.py", vmcStandInScript(strings.ReplaceAll(vmcTest4Framing, `"excavator.py"`, `"src/excavator.py"`), "Framing"), 0})
	e.send("make the excavator's boom longer", "I wrote check_framing.py to look at it.")
	if v := e.view(); v.Subject != "src/excavator.py" || len(v.Rounds) != 1 {
		t.Fatalf("a check that runs the subject took its place: %q, %d rounds", v.Subject, len(v.Rounds))
	}
	time.Sleep(20 * time.Millisecond)
	vmcPickWrite(t, e.folder, vmcPickFile{"tracks.py", vmcStandInScript("import bpy\n", "Tracks"), 0})
	e.send("and the tracks?", "They're in tracks.py now.")
	if v := e.view(); v.Subject != "tracks.py" || v.Round != 0 {
		t.Fatalf("other work made since: %q, round %d", v.Subject, v.Round)
	}
	var rec vmcChatRecord
	if b, err := os.ReadFile(vmcChatRecordPath(e.folder)); err != nil || json.Unmarshal(b, &rec) != nil || !rec.Auto {
		t.Fatalf("the record: %s %v", b, err)
	}
}
