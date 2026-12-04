package main

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// How the hub and Offline rank Heads (rankPluginCandidates): the most relevant
// first, what a Head says it's not for counted against it, and star ratings
// deciding only between Heads that match about as well. The pool's Heads on 3
// December (testdata/pool-heads-2026-12-03.json: FX3's and FX4's, in the words
// of their plugin.json) are routed with the phrasings room-3d's words were
// tuned with, from a photo of a room and of single objects.

// poolHead is a Head and the computer that has it.
type poolHead struct {
	PluginInfo
	Device string `json:"device"`
}

func poolHeads(t *testing.T) []poolHead {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "pool-heads-2026-12-03.json"))
	if err != nil {
		t.Fatal(err)
	}
	var heads []poolHead
	if err := json.Unmarshal(b, &heads); err != nil {
		t.Fatal(err)
	}
	for i := range heads {
		heads[i].Have = true
	}
	return heads
}

// fx2Heads stand in for FX2's two rated Heads, which take requests whenever FX2
// lends: a mesh Head (two 5-star ratings) and a shadow Head (one). Their own
// words aren't in the repo; these match every request below exactly as theirs do.
var fx2Heads = []poolHead{
	{Device: "FX2", PluginInfo: PluginInfo{ID: "glb-mesh", Name: "Picture to 3D mesh (GLB)", Have: true,
		Summary:      "An untextured mesh of the one thing in a picture, as GLB.",
		WhenToUse:    "Someone wants a mesh of one object they photographed, for a game engine or AR.",
		WhenNotToUse: "Scenes, rooms, landscapes or several objects; people; colours; questions about a picture.",
		Tags:         []string{"3d", "3d mesh", "mesh", "glb", "gltf"}, TaskKinds: []string{"3d", "mesh"},
		Accepts: []string{"image/png", "image/jpeg", "image/webp"}, Produces: []string{"model/gltf-binary", "image/png"}}},
	{Device: "FX2", PluginInfo: PluginInfo{ID: "studio-shadow", Name: "Studio shadow", Have: true,
		Summary:      "A clean product shot with a soft shadow under the thing, rendered in Blender.",
		WhenToUse:    "A cut-out of a machine, vehicle or product that needs a believable shadow.",
		WhenNotToUse: "People, animals, rooms or landscapes; questions about a picture.",
		Tags:         []string{"shadows", "drop shadow", "studio", "white background", "backdrop", "cutout", "packshot"},
		TaskKinds:    []string{"image", "blender"}, Accepts: []string{"image/png", "image/jpeg", "image/webp"}, Produces: []string{"image/png"}}},
}

// poolHub is a hub where each computer lends its Heads, and an asker. rated
// gives the Heads the library's ratings and uses at 19:16 CST on 3 December.
func poolHub(t *testing.T, heads []poolHead, rated bool) (*Hub, *hubDevice) {
	t.Helper()
	h := helperTestHub(t)
	devices := map[string]*hubDevice{}
	for _, p := range heads {
		d := devices[p.Device]
		if d == nil {
			d = lender(strings.ToLower(p.Device), p.Device, "Ana")
			d.lendPlugins = true
			devices[p.Device] = d
			h.st.Devices[d.ID] = d
		}
		d.profile.Plugins = append(d.profile.Plugins, p.PluginInfo)
		d.profile.Tools = append(d.profile.Tools, ToolInfo{ID: "plugin:" + p.ID, Have: true})
	}
	for _, d := range devices {
		h.syncPluginEntriesLocked(d)
	}
	if rated {
		for id, stars := range map[string][]int{"zimage-mac": {5}, "rig-transfer": {5}, "glb-mesh": {5, 5}, "studio-shadow": {5}} {
			for _, s := range stars {
				h.ratePluginLocked(id, s)
			}
		}
		for id, n := range map[string]int{"comfyui-3d": 7, "comfyui-image": 10, "comfyui-video": 6, "comfyui-music": 2,
			"hunyuan3d-mac": 6, "rig-transfer": 5, "zimage-mac": 86, "room-3d": 2, "glb-mesh": 6, "studio-shadow": 4} {
			if e := h.pluginEntryLocked(id); e != nil {
				e.Uses = n
			}
		}
	}
	asker := &hubDevice{ID: "a", Name: "Phone", Owner: "Ana", online: true, lastSeen: time.Now()}
	h.st.Devices[asker.ID] = asker
	return h, asker
}

func headsOn(heads []poolHead, device string) []PluginInfo {
	var out []PluginInfo
	for _, p := range heads {
		if p.Device == device {
			out = append(out, p.PluginInfo)
		}
	}
	return out
}

func firstID(cs []PluginCandidate) string {
	if len(cs) == 0 {
		return ""
	}
	return cs[0].ID
}

// firstHeads is the Head that would run a request with a JPEG of it, with Best
// available, with Run on FX4, and on FX4 Offline.
func firstHeads(h *Hub, asker *hubDevice, heads []poolHead, q string) [3]string {
	return [3]string{
		firstID(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})),
		firstID(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{Target: "fx4"})),
		firstID(pluginCandidatesFrom(headsOn(heads, "FX4"), q, "image/jpeg")),
	}
}

// showRanked shows candidates as "id relevance (uncapped) stars" for a failure message.
func showRanked(cs []PluginCandidate) string {
	var parts []string
	for _, c := range cs {
		parts = append(parts, fmt.Sprintf("%s %.2f (%.2f) %.2f", c.ID, c.Relevance, c.match, c.Score))
	}
	return strings.Join(parts, ", ")
}

// The phrasings room-3d's words were tuned with (pipeline-tests/room2scene/routing/route_sim.py on FX4).
var (
	roomRequests = []string{"turn this room into a 3D scene", "make this room 3D", "make a 3D model of this room",
		"rebuild this office in 3D", "recreate this room in blender", "make this into a game level",
		"turn my bedroom into a 3d environment", "3d scene from this photo", "can you make this office a 3d scene for my game",
		"make every object in this room 3d", "turn this into a 3d room", "build this kitchen in 3d"}
	otherRequests = []string{"turn this duck into a 3D model", "make this into a 3d mesh", "make a 3d model of this chair",
		"turn this into 3d", "3d print this", "make this car a game asset", "rig this character", "make this picture move",
		"make a video of this", "add a hat to this dog", "make a 3d model of the lamp in this photo"}
)

// A photo of a room goes to the room Head, and one of a single object (or a
// character, a video, an edit) never does: with Best available, with Run on
// FX4, and Offline.
func TestARoomGoesToTheRoomHeadAndASingleObjectDoesnt(t *testing.T) {
	heads := poolHeads(t)
	h, asker := poolHub(t, heads, true)
	for _, q := range roomRequests {
		if got := firstHeads(h, asker, heads, q); got != [3]string{"room-3d", "room-3d", "room-3d"} {
			t.Errorf("%q: Best available, Run on FX4 and Offline pick %v; want room-3d: %s", q, got,
				showRanked(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})))
		}
	}
	for _, q := range otherRequests {
		if got := firstHeads(h, asker, heads, q); slices.Contains(got[:], "room-3d") {
			t.Errorf("%q: Best available, Run on FX4 and Offline pick %v; want anything but room-3d: %s", q, got,
				showRanked(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})))
		}
	}
	// The one stars, then relevance capped at 1, then uses got wrong: "a 3D model" matches comfyui-3d
	// fully too, and its uses won. It says it isn't for "whole scenes or rooms".
	got := h.pluginCandidatesLocked(asker, "make a 3D model of this room", "image/jpeg", false, pluginScope{})
	rel := map[string]float64{}
	for _, c := range got {
		rel[c.ID] = c.Relevance
	}
	if firstID(got) != "room-3d" || rel["room-3d"] != 1 || rel["comfyui-3d"] != 0.75 || rel["hunyuan3d-mac"] != 0.75 {
		t.Fatalf("a 3D model of this room: %s", showRanked(got))
	}
	// Relevance is compared before the cap: comfyui-3d and room-3d both match "a textured game
	// level" fully (1.00 shown), room-3d more of it (1.67 against 1.00). Capped, comfyui-3d won it.
	const level = "turn this office into a textured game level"
	if got := firstHeads(h, asker, heads, level); got != [3]string{"room-3d", "room-3d", "room-3d"} {
		t.Errorf("%q: Best available, Run on FX4 and Offline pick %v: %s", level, got,
			showRanked(h.pluginCandidatesLocked(asker, level, "image/jpeg", false, pluginScope{})))
	}
}

// A Head's star rating decides only between Heads that match a request about
// as well. One 5-star rating for room-3d doesn't take single objects to it,
// one for comfyui-3d doesn't take rooms, and when FX2 lends, its rated Heads
// don't take rooms, nor objects they match only half as well. A photo with no
// words matches every Head equally, so the stars still pick, as before.
func TestStarsDontWinRequestsAHeadOnlyHalfMatches(t *testing.T) {
	heads := poolHeads(t)
	h, asker := poolHub(t, heads, true)
	h.ratePluginLocked("room-3d", 5) // a score of 4.0, against comfyui-3d's 3.5
	for _, q := range otherRequests {
		got := firstHeads(h, asker, heads, q)
		if q == "turn this into 3d" { // room-3d and comfyui-3d match it equally (0.67): the stars pick
			if got[0] != "room-3d" || got[1] != "room-3d" || got[2] != "comfyui-3d" {
				t.Errorf("%q: %v; want the better rated room-3d (Offline has no ratings)", q, got)
			}
			continue
		}
		if slices.Contains(got[:], "room-3d") {
			t.Errorf("%q with room-3d rated 5: %v: %s", q, got, showRanked(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})))
		}
	}

	h, asker = poolHub(t, heads, true)
	h.ratePluginLocked("comfyui-3d", 5)
	for _, q := range roomRequests {
		if got := firstHeads(h, asker, heads, q); got != [3]string{"room-3d", "room-3d", "room-3d"} {
			t.Errorf("%q with comfyui-3d rated 5: %v: %s", q, got, showRanked(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})))
		}
	}

	// Before 0018, FX2's mesh Head (two 5-star ratings) came first for 10 of the 12 room phrasings at
	// 0.50 to 0.67, and its shadow Head for "recreate this room in blender" at 0.42.
	all := append(slices.Clone(heads), fx2Heads...)
	h, asker = poolHub(t, all, true)
	for _, q := range append(slices.Clone(roomRequests), "a 3D scene of this room", "recreate my bedroom in blender") {
		if got := firstID(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})); got != "room-3d" {
			t.Errorf("%q with FX2 lending: %s; want room-3d", q, showRanked(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})))
		}
	}
	// Its mesh Head comes first only where it matches about as well as the best: "a 3d mesh" (1.00
	// against 0.92) and "turn this into 3d" (0.50 against 0.67). Not a duck, a chair or a lamp, which
	// it matches half as well (0.50 against 1.00 or more).
	nearTies := []string{"make this into a 3d mesh", "turn this into 3d"}
	for _, q := range otherRequests {
		got := h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})
		if first := firstID(got); first == "room-3d" || slices.Contains(nearTies, q) != (first == "glb-mesh") {
			t.Errorf("%q with FX2 lending: %s", q, showRanked(got))
		}
	}
	// A photo with no words: every Head is at 0, so the stars decide, then uses, as before 0018:
	// FX2's mesh Head (4.25) while FX2 lends, zimage-mac (4.00, 86 uses) otherwise.
	if got := h.pluginCandidatesLocked(asker, "", "image/jpeg", false, pluginScope{}); firstID(got) != "glb-mesh" {
		t.Errorf("a photo with no words, FX2 lending: %s", showRanked(got))
	}
	if h0, asker0 := poolHub(t, heads, true); firstID(h0.pluginCandidatesLocked(asker0, "", "image/jpeg", false, pluginScope{})) != "zimage-mac" {
		t.Errorf("a photo with no words: %s", showRanked(h0.pluginCandidatesLocked(asker0, "", "image/jpeg", false, pluginScope{})))
	}
	// One weak word apart is about as well: comfyui-image's own example ("change the truck to red")
	// gives it 1.08 for "an image of a red car" against zimage-mac's 0.92, and zimage-mac's stars win.
	if got := h.pluginCandidatesLocked(asker, "generate an image of a red car", "", false, pluginScope{}); firstID(got) != "zimage-mac" {
		t.Errorf("an image of a red car: %s", showRanked(got))
	}
}

// A word of the request that a Head says it's not for, and doesn't say it
// does, counts against it: the word itself or with an ending, never inside
// another word, and never what the Head put in brackets.
func TestWhatAHeadIsNotForCountsAgainstIt(t *testing.T) {
	byID := map[string]PluginInfo{}
	for _, p := range poolHeads(t) {
		byID[p.ID] = p.PluginInfo
	}
	match := func(q string, p PluginInfo) float64 { return round2(pluginMatch(pluginTerms(q, true), p)) }
	const q = "make a 3D model of this room"
	// "3d" and "model" are in comfyui-3d's name (3 each), and its "whole scenes or rooms" costs it 1.5.
	if got := match(q, byID["comfyui-3d"]); got != 0.75 {
		t.Errorf("comfyui-3d: %.2f, want 0.75", got)
	}
	without := byID["comfyui-3d"]
	without.WhenNotToUse = ""
	if got := match(q, without); got != 1 {
		t.Errorf("comfyui-3d without when_not_to_use: %.2f, want 1", got)
	}
	// room-3d's "(a 3D model Head does those)" is in brackets: "model" costs it nothing.
	if got := match(q, byID["room-3d"]); got != 1 {
		t.Errorf("room-3d: %.2f, want 1", got)
	}
	// A word a Head says it does isn't held against it: comfyui-image isn't for "questions about images", but it makes images.
	if got := round2(pluginMatch(pluginTerms("generate an image of a castle", false), byID["comfyui-image"])); got != 0.92 {
		t.Errorf("comfyui-image for an image of a castle: %.2f, want 0.92", got)
	}

	p := PluginInfo{ID: "x", Name: "X", WhenNotToUse: "Bedrooms, characters, rigging and mushrooms (rooms and cars are fine)."}
	for word, want := range map[string]float64{"bedroom": -0.25, "character": -0.25, "rig": -0.25, "mushroom": -0.25,
		"room": 0, "car": 0, "fine": 0} {
		if got := pluginMatch([]string{word}, p); got != want {
			t.Errorf("%q against %q: %.2f, want %.2f", word, p.WhenNotToUse, got, want)
		}
	}
	if got := relevanceOf(pluginMatch([]string{"bedroom"}, p)); got != 0 {
		t.Errorf("a relevance below nothing shows as %.2f, want 0", got)
	}
	if got := withoutBrackets("a (b (c) d) e) f"); got != "a   e) f" {
		t.Errorf("withoutBrackets: %q", got)
	}
}

// The most relevant candidate leads; stars decide only within pluginRatingBand
// of the most relevant one left; then relevance, uses and the ID. The same
// candidates in any order rank the same.
func TestRelevanceLeadsAndStarsPickBetweenHeadsThatMatchAboutAsWell(t *testing.T) {
	cands := []PluginCandidate{
		{ID: "a", match: 1, Score: 3.5},
		{ID: "b", match: 0.83, Score: 4}, // within 0.2 of a: its stars put it first
		{ID: "c", match: 0.75, Score: 5}, // 0.25 behind a: relevance keeps it behind both
		{ID: "d", match: 0.75, Score: 3.5, Uses: 9},
		{ID: "e", match: 0.75, Score: 3.5},
		{ID: "f", match: 0.25, Score: 4.4},
		{ID: "g", match: 1.5, Score: 3}, // far ahead of everything: first, whatever its stars
	}
	want := "g b a c d e f"
	for seed := range uint64(50) {
		cs := slices.Clone(cands)
		r := rand.New(rand.NewPCG(seed, 1))
		r.Shuffle(len(cs), func(i, j int) { cs[i], cs[j] = cs[j], cs[i] })
		rankPluginCandidates(cs)
		var ids []string
		for _, c := range cs {
			ids = append(ids, c.ID)
		}
		if got := strings.Join(ids, " "); got != want {
			t.Fatalf("seed %d: %s, want %s", seed, got, want)
		}
	}
}

// Offline ranks the Heads installed here as the hub ranks them when nobody
// has rated or used them yet.
func TestTheHubAndOfflineRankHeadsAlike(t *testing.T) {
	heads := poolHeads(t)
	h, asker := poolHub(t, heads, false)
	fx4 := headsOn(heads, "FX4")
	show := func(cs []PluginCandidate) string {
		var parts []string
		for _, c := range cs {
			parts = append(parts, fmt.Sprintf("%s %.2f", c.ID, c.Relevance))
		}
		return strings.Join(parts, ", ")
	}
	for _, r := range []struct{ q, mime string }{
		{"", "image/jpeg"}, {"generate an image of a red car", ""}, {"make a song about rain", ""},
		{"make a 3d model of a rubber duck", ""}, {"a video of a cat chasing a laser", ""},
	} {
		hub := show(h.pluginCandidatesLocked(asker, r.q, r.mime, false, pluginScope{Target: "fx4"}))
		if off := show(pluginCandidatesFrom(fx4, r.q, r.mime)); hub != off {
			t.Errorf("%q (%s): the hub has %s, Offline %s", r.q, r.mime, hub, off)
		}
	}
	for _, q := range append(append(slices.Clone(roomRequests), otherRequests...), "turn this office into a textured game level") {
		hub := show(h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{Target: "fx4"}))
		if off := show(pluginCandidatesFrom(fx4, q, "image/jpeg")); hub != off {
			t.Errorf("%q: the hub has %s, Offline %s", q, hub, off)
		}
	}
}
