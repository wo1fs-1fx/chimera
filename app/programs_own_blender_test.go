package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// realOwnBlender has the tests use the real Blender, its add-on and its server, when they're here: looked for in the person's home
// folder, before a test has one of its own. They only read there. CHIMERA_TEST_BLENDER picks another Blender.
func realOwnBlender(t *testing.T) func(a *App) {
	t.Helper()
	path := testBlender(t)
	version := blenderVersionOf(path)
	addOn, server := blenderAddOn(version), ownBlenderProgram.at()
	if !canSandbox() || sandboxOS != "darwin" || !blenderAtLeast(version, ownAddOnFrom) || addOn == "" || server == "" {
		t.Skip("no Blender with its MCP add-on and server here, or no fence for one")
	}
	t.Setenv("CHIMERA_BLENDER_ADDON", addOn)
	t.Setenv("CHIMERA_BLENDER_MCP", server)
	return func(a *App) {
		a.tools.useBlender(path, "Blender "+version)
		t.Cleanup(a.programs.Stop)
	}
}

func roundCalls(m SessionMessage) (out []ToolCall) {
	for _, r := range m.Rounds {
		out = append(out, r.Calls...)
	}
	return out
}

func bpyCall(code string) string { return mustJSON(map[string]string{"code": code}) }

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
		callsTool("blender_look", `{"of": "Crate"}`), toolsSay("Two crates stand there."))
	sess, reply := send(chatReq{Message: "Build two crates.", Model: "eyes:12b", Here: true, WorkIn: []string{ownBlenderID}})
	reqs, _, _ := o.got()
	for i, c := range roundCalls(reply) {
		t.Logf("%d. %s (%v, %.1f s)\n%s", i+1, c.Shown, c.Error, c.Secs, c.Result)
	}
	t.Logf("note: %s\ntools: %v\nfolder: %v\nfiles: %+v\nscene: %+v\nreply note: %s", msgsOf(reqs[0])[0]["content"], toolNamesIn(reqs[0]), thingsIn(sess.Folder), reply.Files, sess.OwnScene, reply.Note)
	if len(came()) != 0 {
		t.Errorf("asked: %+v", came())
	}
	for _, f := range []string{"scene.blend", "scene.glb"} {
		if st, err := os.Stat(filepath.Join(sess.Folder, f)); err != nil || st.Size() < 1000 {
			t.Errorf("%s: %v", f, err)
		}
	}
	if !slices.ContainsFunc(reply.Files, func(f SessionFile) bool { return f.Name == "scene.glb" && strings.HasPrefix(f.MIME, "model/") }) {
		t.Errorf("its files: %+v", reply.Files)
	}
}
