package main

import (
	"slices"
	"strings"
	"testing"
)

// The words of the picture-edit and songs Heads (heads/*/plugin.json) in the network's pool of Heads (FX3's and FX4's,
// FX4's own comfyui-music and comfyui-image among them), with this Mac's others in the words the repo has now. Songs go
// to a Head that makes songs, changes to a picture to one that edits pictures, and everything else where it went before
// they were there.
func TestSongsAndChangesToPicturesGoToTheirHeads(t *testing.T) {
	const songs, edit = "songs", "picture-edit"
	pool := func(with ...string) []poolHead {
		heads := poolHeads(t)
		for i := range heads {
			if id := heads[i].ID; id == "room-3d" || id == "rig-transfer" {
				heads[i].PluginInfo = headInRepo(t, id)
			}
		}
		for _, id := range append([]string{"trellis-3d", "room-3d", "dust-3d"}, with...) {
			heads = append(heads, poolHead{Device: "FX3", PluginInfo: headInRepo(t, id)})
		}
		return heads
	}
	before, after := pool(), pool(songs, edit)
	h0, asker0 := poolHub(t, before, true)
	h, asker := poolHub(t, after, true)
	ranked := func(h *Hub, asker *hubDevice, q, mime, device string) []PluginCandidate {
		return h.pluginCandidatesLocked(asker, q, mime, false, pluginScope{Target: device})
	}
	ids := func(cs []PluginCandidate) (out []string) {
		for _, c := range cs {
			out = append(out, c.ID)
		}
		return out
	}
	offline := func(heads []poolHead, q, mime string) []string {
		return ids(pluginCandidatesFrom(headsOn(heads, "FX3"), q, mime))
	}

	// Songs, from words alone. FX4's own music Head fits some as well as this one: either will do. On this computer and
	// Offline it's this one.
	for _, q := range []string{"make me a lofi hip hop beat to study to", "write a song about my dog", "compose a soundtrack for my game", "a jingle for my bakery", "generate a dubstep song",
		"sing me a lullaby", "make an instrumental piano track", "I need background music for a video", "make a birthday song for Alex", "a sad piano ballad in A minor", "techno, 130 bpm", "theme tune for my podcast"} {
		if got := firstID(ranked(h, asker, q, "", "")); got != songs && got != "comfyui-music" {
			t.Errorf("%q goes to %s: %s", q, got, showRanked(ranked(h, asker, q, "", "")))
		}
		if got := firstID(ranked(h, asker, q, "", "fx3")); got != songs {
			t.Errorf("%q on this computer goes to %s", q, got)
		}
		if got := offline(after, q, ""); len(got) == 0 || got[0] != songs {
			t.Errorf("%q Offline goes to %v", q, got)
		}
	}
	// The gate asks the first three Heads: this one is among them wherever a song is asked for.
	if cs := ids(ranked(h, asker, "make a rap about coding", "", "")); slices.Index(cs, songs) < 0 || slices.Index(cs, songs) >= headGateHeads {
		t.Errorf("a rap goes to %v", cs)
	}
	// Words about words aren't songs, and a picture is drawn, whoever's in it.
	for _, q := range []string{"make me a playlist for a road trip", "a playlist of 80s music", "recommend me some music", "write a poem about rain", "write a poem", "draw a red car",
		"generate an image of a piano", "a picture of a singer on stage", "make a 3d model of a guitar", "write a story about a singer"} {
		if got := ids(ranked(h, asker, q, "", "")); slices.Contains(got, songs) {
			t.Errorf("%q offers the songs Head: %s", q, showRanked(ranked(h, asker, q, "", "")))
		}
	}
	for _, q := range []string{"draw a red car", "generate an image of a piano", "a picture of a singer on stage", "make a picture of a band playing a song", "draw me a watercolour of a fox", "a painting of a castle at night", "make a 3d model of a rubber duck", "make a video of the sea"} {
		was, is := ids(ranked(h0, asker0, q, "", "")), ids(ranked(h, asker, q, "", ""))
		if len(was) == 0 || len(is) == 0 || was[0] != is[0] {
			t.Errorf("%q went to %v and goes to %v", q, was, is)
		}
		if slices.Contains(is, edit) { // it needs a picture: never offered for words alone
			t.Errorf("%q offers the Head that changes pictures: %v", q, is)
		}
	}

	// A change to a picture that's attached: an editor first, and on this computer this one, before Z-Image, which can only
	// draw it anew.
	for _, q := range []string{"make it look like a watercolour painting", "add a goblin driving it", "make it night", "remove the lamp", "make the car blue", "change the background to a beach", "turn this into a cartoon",
		"give him a hat", "make it winter", "remove the text", "remove the background", "put snow on the roof", "turn it into a pencil drawing", "replace the dog with a cat", "draw this in anime style", "make it brighter"} {
		if got := firstID(ranked(h, asker, q, "image/jpeg", "")); got != edit && got != "comfyui-image" {
			t.Errorf("%q goes to %s: %s", q, got, showRanked(ranked(h, asker, q, "image/jpeg", "")))
		}
		if got := firstID(ranked(h, asker, q, "image/jpeg", "fx3")); got != edit {
			t.Errorf("%q on this computer goes to %s: %s", q, got, showRanked(ranked(h, asker, q, "image/jpeg", "fx3")))
		}
	}
	// What else is asked of a picture goes where it went: 3D, scenes, videos, rigs, questions, a picture with no words.
	for _, q := range []string{"turn this into a 3d model", "make a 3d model of this chair", "3d print this", "a textured 3d model of this", "turn this room into a 3d scene", "make this street a 3d scene in blender",
		"make a video of this", "rig this character", "give this character a skeleton", "make a rigged 3d model of this character", "what is in this picture", "how many people are in this photo", "describe this", "upscale this", ""} {
		for _, device := range []string{"", "fx4"} {
			was, is := ids(ranked(h0, asker0, q, "image/jpeg", device)), ids(ranked(h, asker, q, "image/jpeg", device))
			if (len(was) == 0) != (len(is) == 0) || len(was) > 0 && was[0] != is[0] {
				t.Errorf("%q (%s) went to %v and goes to %v", q, device, was, is)
			}
		}
	}

	// With nothing else there, as for somebody who has these two alone, they aren't offered what they can't do.
	two := []PluginInfo{headInRepo(t, songs), headInRepo(t, edit)}
	for _, q := range []string{"turn this into a 3d model", "make a video of this", "animate this picture", "describe this photo", "upscale this photo to 4k", "a question about this picture: what style is it", "rap about this photo"} {
		if got := ids(pluginCandidatesFrom(two, q, "image/jpeg")); len(got) > 0 {
			t.Errorf("%q is offered to %v", q, got)
		}
	}

	// ("move" is in "remove": those words went to FX4's editor before, and may go to either now.)
	if got := firstID(ranked(h, asker, "make this picture move", "image/jpeg", "")); got != edit && got != "comfyui-image" {
		t.Errorf("a picture that should move goes to %s", got)
	}

	// The picture above: Heads that edit are asked before one that draws, whatever their stars, and only about changes.
	with := func(id string, caps ...string) PluginCandidate {
		for _, c := range ranked(h, asker, "", "image/png", "fx3") {
			if c.ID == id {
				c.Caps = caps
				return c
			}
		}
		t.Fatalf("no %s", id)
		return PluginCandidate{}
	}
	draws, edits := with("zimage-mac", "image-generation"), with(edit, "image-edit")
	for _, use := range pictureUses {
		got := ids(pictureCandidates([]PluginCandidate{draws, edits}, use))
		if want := map[string][]string{"edit": {edit, "zimage-mac"}}[use.kind]; !slices.Equal(got, want) {
			t.Errorf("for %s: %v, want %v", use.kind, got, want)
		}
	}
	if drawsAnew(edits) || !editsPictures(edits) {
		t.Error("the Head that changes pictures counts as one that can only draw")
	}
	// The song above: one that takes songs and gives songs back.
	cs := ranked(h, asker, "make it jazz", "audio/mpeg", "")
	if len(cs) != 1 || cs[0].ID != songs || !makesSongs(cs[0]) {
		t.Errorf("a change to a song goes to %s", showRanked(cs))
	}
}

// Neither Head makes what a game asks for: the makers of its pictures and shapes stay who they were.
func TestSongsAndPictureChangesMakeNoGameAssets(t *testing.T) {
	m := assetMaker{Name: "a computer"}
	m.add([]PluginInfo{headInRepo(t, "songs"), headInRepo(t, "picture-edit")})
	if m.Mesh != "" || m.Image != "" || m.Rig != "" {
		t.Errorf("a computer with the two makes %+v", m)
	}
	was, is := assetMaker{}, assetMaker{}
	was.add([]PluginInfo{headInRepo(t, "zimage-mac"), headInRepo(t, "hunyuan3d-mac")})
	is.add([]PluginInfo{headInRepo(t, "picture-edit"), headInRepo(t, "songs"), headInRepo(t, "zimage-mac"), headInRepo(t, "hunyuan3d-mac")})
	if was.Image != is.Image || was.Mesh != is.Mesh {
		t.Errorf("it was %+v and is %+v", was, is)
	}
}

// Their words stay plain: what they say of themselves is read by the gate and shown in Settings.
func TestTheTwoHeadsSayWhatTheyDo(t *testing.T) {
	for _, id := range []string{"songs", "picture-edit"} {
		p := headInRepo(t, id)
		for _, s := range []string{p.Summary, p.WhenToUse} {
			if len(s) < 60 || len(s) > 420 || strings.ContainsAny(s, "—{}") {
				t.Errorf("%s: %q", id, s)
			}
		}
	}
}
