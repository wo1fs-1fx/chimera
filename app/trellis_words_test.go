package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// headInRepo is a Head of the repo as a computer that has it lends it.
func headInRepo(t *testing.T, id string) PluginInfo {
	t.Helper()
	var m PluginManifest
	b, err := os.ReadFile(filepath.Join("..", "heads", id, "plugin.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		t.Fatal(err)
	}
	return PluginInfo{ID: m.ID, Name: m.Name, Version: m.Version, Summary: m.Summary,
		WhenToUse: m.WhenToUse, WhenNotToUse: m.WhenNotToUse, Tags: m.Tags, TaskKinds: m.TaskKinds,
		Accepts: m.Accepts, OptionalInput: m.OptionalInput, Produces: m.Produces, Have: true}
}

// The TRELLIS.2 Head's words (heads/trellis-3d/plugin.json) in the network's pool of Heads, with the 3D scene, rig and
// Hunyuan3D Heads in the words the repo has now. Installing it may only change who makes a 3D model of one object, and
// there only between Heads whose words fit about as well, where the stars decide. Rooms and scenes stay with the 3D
// scene Head, rigging with the rig Head, and pictures, songs and videos where they were.
func TestTheTrellisHeadTakesOnlyModelsOfOneObject(t *testing.T) {
	const trellis, scene, rig = "trellis-3d", "room-3d", "rig-transfer"
	pool := func(with ...string) []poolHead {
		heads := poolHeads(t)
		for i := range heads {
			if heads[i].ID == scene || heads[i].ID == rig {
				heads[i].PluginInfo = headInRepo(t, heads[i].ID)
			}
		}
		heads = append(heads, poolHead{Device: "FX4", PluginInfo: headInRepo(t, "hunyuan3d-win")}, poolHead{Device: "FX3", PluginInfo: headInRepo(t, scene)},
			poolHead{Device: "FX3", PluginInfo: headInRepo(t, "dust-3d")})
		for _, device := range with {
			heads = append(heads, poolHead{Device: device, PluginInfo: headInRepo(t, trellis)})
		}
		return heads
	}
	before, after := pool(), pool("FX3", "FX4")
	models := []string{"hunyuan3d-mac", "hunyuan3d-win", "comfyui-3d", trellis}

	for _, stars := range []int{0, 5} { // unrated, and once people like it: a score past the rig Head's and Hunyuan3D's
		h0, asker0 := poolHub(t, before, true)
		h, asker := poolHub(t, after, true)
		if stars > 0 {
			for range 3 {
				h.ratePluginLocked(trellis, stars)
			}
		}
		first := func(q, mime string) (was, is [3]string) {
			at := func(h *Hub, asker *hubDevice, heads []poolHead) [3]string {
				return [3]string{firstID(h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{})),
					firstID(h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{Target: "fx3"})),
					firstID(pluginCandidatesFrom(headsOn(heads, "FX4"), q, mime))}
			}
			return at(h0, asker0, before), at(h, asker, after)
		}
		shown := func(q, mime string) string {
			return showRanked(h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{}))
		}

		// What isn't a model of one object goes where it went.
		scenes := append(slices.Clone(roomRequests), "turn this street into a 3d scene", "rebuild this castle in blender",
			"make a 3d scene of this landscape", "turn this into a 3D environment for my game", "turn this office into a textured game level",
			"make every object in this picture its own 3d mesh and put them back together as a scene")
		rigs := []string{"rig this character", "rig this character for my game", "give this character a skeleton", "add a skeleton to this character",
			"make this character playable in my game", "make this knight a playable character", "make this a rigged, animated character",
			"can you rig and animate this character"}
		others := []string{"make this picture move", "make a video of this", "add a hat to this dog", "make it look like a watercolour painting",
			"add a soft studio shadow", "remove the background", "make it brighter", "turn this into a poster"}
		if stars == 0 { // no word of it says anything about a Head: every Head is at 0, and there the stars have always picked
			others = append(others, "what is in this picture")
		}
		for _, q := range append(append(slices.Clone(scenes), rigs...), others...) {
			if was, is := first(q, "image/jpeg"); was != is {
				t.Errorf("%q went to %v, and with the TRELLIS.2 Head there to %v: %s", q, was, is, shown(q, "image/jpeg"))
			}
		}
		for _, q := range scenes {
			if _, is := first(q, "image/jpeg"); is != [3]string{scene, scene, scene} {
				t.Errorf("%q goes to %v, want the 3D scene Head: %s", q, is, shown(q, "image/jpeg"))
			}
		}
		// Words alone never offer it: it needs a picture.
		for _, q := range []string{"make a 3d model of a rubber duck", "a textured 3d model of a robot", "generate an image of a red car", "make a song about rain"} {
			if was, is := first(q, ""); was != is || strings.Contains(shown(q, ""), trellis) {
				t.Errorf("%q, with no picture, went to %v and goes to %v: %s", q, was, is, shown(q, ""))
			}
		}
		// The gate asks the first three Heads (headGateHeads): the rig Head has to stay among them.
		const rigged = "make a rigged 3d model of this character"
		cs := h.pluginCandidatesLocked(asker, rigged, "image/jpeg", false, pluginScope{})
		if at := slices.IndexFunc(cs, func(c PluginCandidate) bool { return c.ID == rig }); at < 0 || at >= headGateHeads {
			t.Errorf("%q with the TRELLIS.2 Head rated %d: the rig Head isn't among the first %d: %s", rigged, stars, headGateHeads, showRanked(cs))
		}

		// A model of one object: one of the Heads that make those, as before, and this one offered with them.
		for _, q := range []string{"turn this duck into a 3D model", "make this into a 3d mesh", "make a 3d model of this chair", "turn this into a 3d model",
			"turn this into 3d", "3d print this", "make this car a game asset", "make a glb of this", "make a 3d model of the lamp in this photo",
			"a textured 3d model of this"} {
			_, is := first(q, "image/jpeg")
			for _, id := range is[:2] {
				if !slices.Contains(models, id) && id != scene || id == scene && q != "turn this into 3d" {
					t.Errorf("%q goes to %v: %s", q, is, shown(q, "image/jpeg"))
				}
			}
			if !strings.Contains(shown(q, "image/jpeg"), trellis) {
				t.Errorf("%q doesn't offer the TRELLIS.2 Head: %s", q, shown(q, "image/jpeg"))
			}
		}
		// On a computer with Hunyuan3D too, their words fit alike, so the stars pick; named, it's this one whatever they say.
		want := "hunyuan3d-mac"
		if stars > 0 {
			want = trellis
		}
		for _, q := range []string{"turn this into a 3d model", "make a 3d model of this chair", "a textured 3d model of this", "3d print this"} {
			if got := firstID(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{Target: "fx3"})); got != want {
				t.Errorf("%q on a Mac with both, the TRELLIS.2 Head rated %d: %s, want %s", q, stars, got, want)
			}
		}
		if got := firstID(h.pluginCandidatesLocked(asker, "make a 3d model of this chair with trellis", "image/jpeg", false, pluginScope{Target: "fx3"})); got != trellis {
			t.Errorf("asked for by name: %s", got)
		}
	}
}
