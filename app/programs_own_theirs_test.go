//go:build !windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// What's the person's in a chat's folder stays as it is, also what comes there while the chat's Blender runs.

// rendersTo is a script that renders a small picture to a place in the chat's folder.
func rendersTo(name string) string {
	return "import bpy\ns = bpy.context.scene\nif not s.camera:\n    s.camera = bpy.data.objects.new('Camera', bpy.data.cameras.new('Camera'))\n    s.collection.objects.link(s.camera)\ns.cycles.samples, s.render.resolution_x, s.render.resolution_y = 1, 64, 64\ns.render.filepath = '//" + name + "'\nbpy.ops.render.render(write_still=True)"
}

// A picture they attach to their next message, one a script made that they have drawn on since, and a scene of their own: a render, or
// what's built, goes beside it.
func TestWhatComesLaterStaysTheirs(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	drawn := string(circlePNG(t, 64, 64))
	puts := func(sess *Session, name, words string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(sess.Folder, name), []byte(words), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	has := func(sess *Session, name, words string) bool {
		b, _ := os.ReadFile(filepath.Join(sess.Folder, name))
		return string(b) == words
	}
	o.next(callsTool("execute_blender_code", bpyCall("import bpy\nbpy.ops.mesh.primitive_cube_add()\nbpy.context.object.name = 'Mine'")), toolsSay("One cube."))
	sess, _ := send(chatReq{Message: "Build a cube.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	puts(sess, "picture.png", drawn)
	puts(sess, "notes.txt", "a day's work")
	o.next(callsTool("execute_blender_code", bpyCall("print('looks')")), callsTool("execute_blender_code", bpyCall(rendersTo("picture.png"))),
		callsTool("execute_blender_code", bpyCall("open('notes.txt', 'w').write('mine')")), callsTool("execute_blender_code", bpyCall("import bpy\nprint(sorted(o.name for o in bpy.data.objects))")), toolsSay("There."))
	sess, reply := send(chatReq{SessionID: sess.ID, Message: "Like picture.png, please, and render it.", Model: "eyes:12b", Here: true})
	if !has(sess, "picture.png", drawn) || !has(sess, "notes.txt", "a day's work") || !thingsIn(sess.Folder)["picture-2.png"] || !slices.Equal(sess.OwnScene.Made, []string{"picture-2.png", "scene.glb"}) {
		t.Errorf("what came later: theirs is still there: %v, %v; %v; made %v", has(sess, "picture.png", drawn), has(sess, "notes.txt", "a day's work"), thingsIn(sess.Folder), sess.OwnScene.Made)
	}
	calls := roundCalls(reply)
	if s := calls[0].Result; strings.Contains(s, "It left the picture") {
		t.Errorf("their picture is told as the script's: %s", s)
	}
	if s := calls[3].Result; !strings.Contains(s, "['Camera', 'Mine']") {
		t.Errorf("the scene goes on: %s", s)
	}

	// They draw on the one that was rendered and save it in its place. What a script made and nobody else changed it writes over, though
	// the one before had gone wrong.
	puts(sess, "picture-2.png", drawn)
	for _, how := range []string{"while it runs", "once it's been started again"} {
		o.next(callsTool("execute_blender_code", bpyCall(rendersTo("picture-2.png"))), callsTool("execute_blender_code", bpyCall(rendersTo("picture-3.png")+"\nraise ValueError('as it goes')")),
			callsTool("execute_blender_code", bpyCall(rendersTo("picture-3.png")+"\nprint(s.render.filepath)")), toolsSay("Changed."))
		sess, reply = send(chatReq{SessionID: sess.ID, Message: "I've circled what's wrong.", Model: "eyes:12b", Here: true})
		if !has(sess, "picture-2.png", drawn) {
			t.Errorf("%s: what they drew is gone; %v", how, thingsIn(sess.Folder))
		}
		if s := roundCalls(reply)[2].Result; !strings.Contains(s, "It left the picture `picture-3.png`") || strings.Contains(s, "can't write to") || slices.Contains(sess.OwnScene.Made, "picture-2.png") {
			t.Errorf("%s: its own once more: %s; made %v", how, s, sess.OwnScene.Made)
		}
		a.programs.own.endOf(sess.ID)
	}
	// Also when they do it while the model is still at its last words.
	last := toolsSay("There.")
	last.then = func(map[string]any) { puts(sess, "picture-4.png", drawn) }
	o.next(callsTool("execute_blender_code", bpyCall(rendersTo("picture-4.png")+"\nbpy.ops.mesh.primitive_uv_sphere_add()")), last) // (a scene that has changed is left as a 3D model after that)
	send(chatReq{SessionID: sess.ID, Message: "A fourth.", Model: "eyes:12b", Here: true})
	o.next(callsTool("execute_blender_code", bpyCall(rendersTo("picture-4.png"))), toolsSay("Changed."))
	if sess, _ = send(chatReq{SessionID: sess.ID, Message: "As I've drawn it.", Model: "eyes:12b", Here: true}); !has(sess, "picture-4.png", drawn) {
		t.Errorf("what they drew as the reply ended is gone; %v", thingsIn(sess.Folder))
	}
	// One of theirs that they change themselves is no script's either.
	o.next(callsTool("execute_blender_code", bpyCall("print('looks')")), toolsSay("There."))
	send(chatReq{SessionID: sess.ID, Message: "Look.", Model: "eyes:12b", Here: true})
	puts(sess, "picture.png", string(circlePNG(t, 32, 32)))
	o.next(callsTool("execute_blender_code", bpyCall("print('looks again')")), toolsSay("There."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "And now?", Model: "eyes:12b", Here: true})
	if s := roundCalls(reply)[0].Result; strings.Contains(s, "It left the picture") {
		t.Errorf("a picture they changed is told as the script's: %s", s)
	}
}

// A scene.blend of their own that comes before the chat has saved one is no scene of the chat's; and what's only in its Blender, since
// the file is gone, isn't lost as that's started again.
func TestASceneOfTheirsThatComesLater(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	names := "import bpy\nbpy.ops.mesh.primitive_cube_add()\nprint(sorted(o.name for o in bpy.data.objects))"
	o.next(callsTool("blender_list_objects", `{}`), toolsSay("Nothing yet."))
	folder := chatFolderWith(t, nil)
	sess, _ := send(chatReq{Message: "What's there?", Model: "eyes:12b", Here: true, Folder: folder, WorkIn: []string{ownBlenderID}})
	if err := os.WriteFile(filepath.Join(folder, "scene.blend"), []byte("hours of their work"), 0o644); err != nil {
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall(names+"\nopen('sizes.txt', 'w').write('2 m')")), toolsSay("A cube."))
	sess, reply := send(chatReq{SessionID: sess.ID, Message: "Build a cube.", Model: "eyes:12b", Here: true})
	if b, _ := os.ReadFile(filepath.Join(folder, "scene.blend")); string(b) != "hours of their work" || sess.OwnScene == nil || sess.OwnScene.Name != "scene-2" {
		t.Errorf("theirs is %.30q now; %+v; %v\n%s", b, sess.OwnScene, thingsIn(folder), roundCalls(reply)[0].Result)
	}
	gone := func() {
		t.Helper()
		if err := os.Remove(filepath.Join(folder, "scene-2.blend")); err != nil {
			t.Fatal(err)
		}
	}
	gone()
	if err := os.WriteFile(filepath.Join(folder, "sizes.txt"), []byte("theirs"), 0o644); err != nil { // a script had made one
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall(names+"\nopen('sizes.txt', 'w')")), callsTool("execute_blender_code", bpyCall(names)), toolsSay("Another."))
	sess, reply = send(chatReq{SessionID: sess.ID, Message: "And another.", Model: "eyes:12b", Here: true})
	calls := roundCalls(reply)
	if b, _ := os.ReadFile(filepath.Join(folder, "sizes.txt")); string(b) != "theirs" || !strings.Contains(calls[1].Result, "['Cube', 'Cube.001', 'Cube.002']") || sess.OwnScene.Name != "scene-2" {
		t.Errorf("theirs %q; %+v\n%s\n%s", b, sess.OwnScene, calls[0].Result, calls[1].Result)
	}
	// A 3D model of theirs with its name isn't the one the chat leaves under each reply, before there's one of its own.
	o.next(callsTool("execute_blender_code", bpyCall("import bpy\nprint(bpy.app.version_string)")), toolsSay("5.2."))
	third, _ := send(chatReq{Message: "Which Blender is this?", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	if third.OwnScene == nil || thingsIn(third.Folder)["scene.glb"] {
		t.Fatalf("a reply that built nothing: %+v, %v", third.OwnScene, thingsIn(third.Folder))
	}
	if err := os.WriteFile(filepath.Join(third.Folder, "scene.glb"), []byte("theirs"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		o.next(callsTool("execute_blender_code", bpyCall(names)), toolsSay("A cube."))
		_, reply = send(chatReq{SessionID: third.ID, Message: "Build a cube.", Model: "eyes:12b", Here: true})
		if b, _ := os.ReadFile(filepath.Join(third.Folder, "scene.glb")); string(b) != "theirs" || len(reply.Files) != 1 || reply.Files[0].Name != "scene-2.glb" || thingsIn(third.Folder)["scene-3.glb"] {
			t.Errorf("%d: theirs is %.20q now; under the reply %+v; %v", i, b, reply.Files, thingsIn(third.Folder))
		}
	}
	// The scene keeps its name when its file is taken away. Put back, it's the chat's scene again, and nobody else's.
	a.programs.own.endOf(sess.ID)
	kept, err := os.ReadFile(filepath.Join(folder, "scene-2.blend"))
	if err != nil {
		t.Fatal(err)
	}
	gone()
	o.next(callsTool("blender_list_objects", `{}`), toolsSay("Nothing there."))
	send(chatReq{SessionID: sess.ID, Message: "What's there?", Model: "eyes:12b", Here: true})
	if err := os.WriteFile(filepath.Join(folder, "scene-2.blend"), kept, 0o644); err != nil {
		t.Fatal(err)
	}
	o.next(callsTool("execute_blender_code", bpyCall(names)), toolsSay("One more."))
	sess, reply = send(chatReq{SessionID: sess.ID, Message: "I've put it back.", Model: "eyes:12b", Here: true})
	if s := roundCalls(reply)[0].Result; !strings.Contains(s, "['Cube', 'Cube.001', 'Cube.002', 'Cube.003']") || sess.OwnScene.Name != "scene-2" || thingsIn(folder)["scene-3.blend"] {
		t.Errorf("put back: %+v; %v\n%s", sess.OwnScene, thingsIn(folder), s)
	}
}

// They save the scene in their own Blender while a script runs: theirs is kept beside it, whoever saves next, Chimera or the script
// itself, and both the model and they are told. A script that saves the scene itself is nobody else.
func TestASceneThatsSavedWhileAScriptRuns(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	o.next(callsTool("execute_blender_code", bpyCall("import bpy\nbpy.ops.mesh.primitive_cube_add()")), callsTool("execute_blender_code", bpyCall("import bpy\nbpy.ops.wm.save_mainfile()")), toolsSay("One cube."))
	sess, reply := send(chatReq{Message: "Build a cube.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	if s := roundCalls(reply)[1].Result; strings.Contains(s, "saved meanwhile") || strings.Contains(reply.Note, "saved") || len(thingsIn(sess.Folder)) != 2 {
		t.Errorf("a script that saves it itself: %s; %q; %v", s, reply.Note, thingsIn(sess.Folder))
	}
	for i, c := range []struct{ code, theirs, as string }{
		{"import bpy, time\nbpy.ops.mesh.primitive_uv_sphere_add()\nopen('runs', 'w')\ntime.sleep(1)", "hours of their work", "scene saved meanwhile.blend"},
		{"import bpy, time\nopen('runs', 'w')\ntime.sleep(1)\nbpy.ops.wm.save_mainfile()", "and another hour", "scene saved meanwhile 2.blend"},
		{"import bpy, time\nbpy.app.handlers.save_pre.clear()\nopen('runs', 'w')\ntime.sleep(1)", "and one more", "scene saved meanwhile 3.blend"}, // whatever a script did to what Blender calls as it saves
	} {
		saved := make(chan error, 1)
		go func() {
			for !fileOrDir(filepath.Join(sess.Folder, "runs")) {
				time.Sleep(10 * time.Millisecond)
			}
			saved <- errors.Join(os.Remove(filepath.Join(sess.Folder, "runs")), os.WriteFile(filepath.Join(sess.Folder, "scene.blend"), []byte(c.theirs), 0o644))
		}()
		o.next(callsTool("execute_blender_code", bpyCall(c.code)), callsTool("execute_blender_code", bpyCall("import bpy\nprint(sorted(o.name for o in bpy.data.objects))\nopen('"+c.as+"', 'w')")), toolsSay("And a ball."))
		sess, reply = send(chatReq{SessionID: sess.ID, Message: "And a ball.", Model: "eyes:12b", Here: true})
		if err := <-saved; err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(sess.Folder, c.as)); string(b) != c.theirs {
			t.Errorf("%d: theirs is gone: %v", i, thingsIn(sess.Folder))
		}
		calls := roundCalls(reply)
		if !strings.Contains(calls[0].Result, "theirs is in the chat's folder now, as `"+c.as+"`") || !strings.Contains(calls[1].Result, "['Cube', 'Sphere']") || strings.Contains(calls[1].Result, "saved meanwhile") && !calls[1].Error || !slices.Equal(sess.OwnScene.Made, []string{"scene.glb"}) {
			t.Errorf("%d: %s\n%s\n%v", i, calls[0].Result, calls[1].Result, sess.OwnScene.Made)
		}
		if !strings.Contains(reply.Note, "That version is in the chat's folder, as "+c.as+".") {
			t.Errorf("%d: the person isn't told: %q", i, reply.Note)
		}
	}
}

// The scene is saved before it's looked over. When its Blender is lost in that, the chat goes on from what was saved, and the model isn't
// told that nothing of it is there. And ten thousand things are looked over, and found by name, in a moment.
func TestABlenderThatsLostAsTheSceneIsLookedOver(t *testing.T) {
	use := realOwnBlender(t)
	o := newToolsOllama(t)
	a, send := toolsApp(t, o)
	use(a)
	was := ownAsideMost
	t.Cleanup(func() { ownAsideMost = was })
	ownAsideMost = 5 * time.Second
	o.next(callsTool("execute_blender_code", bpyCall("import bpy, time, chimera_own\nbpy.ops.mesh.primitive_cube_add()\nbpy.context.object.name = 'House'\nchimera_own.digest = lambda: time.sleep(60)")), callsTool("blender_list_objects", `{}`), toolsSay("There."))
	sess, reply := send(chatReq{Message: "Build a house.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	calls := roundCalls(reply)
	if s := calls[0].Result; strings.Contains(s, "nothing of this one is in it") || strings.Contains(s, "couldn't be saved") || !strings.Contains(s, "The scene is saved with that in it") {
		t.Errorf("what the model hears: %s", s)
	}
	if !strings.Contains(calls[1].Result, "House") || sess.OwnScene == nil || sess.OwnScene.Name != "scene" || thingsIn(sess.Folder)["scene-2.blend"] || len(reply.Files) != 1 {
		t.Errorf("it goes on without it: %s\n%+v, %v, %+v", calls[1].Result, sess.OwnScene, thingsIn(sess.Folder), reply.Files)
	}
	o.next(callsTool("execute_blender_code", bpyCall("import bpy\nme = bpy.data.objects['House'].data\nfor i in range(10000):\n    o = bpy.data.objects.new('Brick', me)\n    o.location = (3 * (i % 100), 3 * (i // 100), 0)\n    bpy.context.collection.objects.link(o)")), callsTool("execute_blender_code", bpyCall("import bpy, time, chimera_own\nt = time.time()\nprint(len(chimera_own.named('Bric', bpy.context.scene)), time.time() - t < 3)")), toolsSay("Bricks."))
	_, reply = send(chatReq{SessionID: sess.ID, Message: "Ten thousand bricks.", Model: "eyes:12b", Here: true})
	calls = roundCalls(reply)
	if calls[0].Error || !strings.Contains(calls[0].Result, "It made 10,000 objects") || !strings.Contains(calls[1].Result, "10000 True") {
		t.Errorf("%.1f s: %s\n%.1f s: %s", calls[0].Secs, calls[0].Result, calls[1].Secs, calls[1].Result)
	}
}
