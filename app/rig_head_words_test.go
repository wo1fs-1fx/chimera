package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The rig Head's own words (heads/rig-transfer/plugin.json) in the pool of 3 December
// (testdata/pool-heads-2026-12-03.json, its rig-transfer entry swapped for the repo's words, and the
// hunyuan3d-win that Chimera installs with the rig Head on FX4, which that file leaves out), ranked by
// 0018's rule with the library's ratings.
//
// Its "Not for" used to say "3D models of objects or vehicles". With 0018 a word found only there
// costs a Head 1.5, so "make a rigged 3d model of this character" cost it "3d" and "model": 0.08,
// under the minimum, and the rig Head wasn't even offered. Now "3D model" is in brackets.
//
// Its words must also never offer it for a plain 3D model, a room or a picture: the hub before 0018
// put star ratings first, and the rig Head's 5 stars would win any request it's offered for.
func TestTheRigHeadsWordsKeepItToRigging(t *testing.T) {
	repoHead := func(id string) PluginInfo {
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
	heads := poolHeads(t)
	for i := range heads {
		if heads[i].ID == "rig-transfer" {
			heads[i].PluginInfo = repoHead("rig-transfer")
		}
	}
	heads = append(heads, poolHead{Device: "FX4", PluginInfo: repoHead("hunyuan3d-win")})
	h, asker := poolHub(t, heads, true)
	const rig = "rig-transfer"
	best := func(q string) []PluginCandidate {
		return h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{})
	}
	ids := func(cs []PluginCandidate) []string {
		var out []string
		for _, c := range cs {
			out = append(out, c.ID)
		}
		return out
	}

	// Rigging, in its own words: the rig Head first with Best available, Run on FX4 and Offline.
	for _, q := range []string{"rig this character", "rig this character for my game", "give this character a skeleton",
		"add a skeleton to this character", "make this character playable in my game", "make this knight a playable character",
		"make this a rigged, animated character", "can you rig and animate this character"} {
		if got := firstHeads(h, asker, heads, q); got != [3]string{rig, rig, rig} {
			t.Errorf("%q: Best available, Run on FX4 and Offline pick %v; want %s: %s", q, got, rig, showRanked(best(q)))
		}
	}

	// The request the Studio found. The rig Head matches it at 0.58 again, where it wasn't offered at
	// all. "3d model" matches hunyuan3d-mac fully (1.00) and hunyuan3d-win nearly (0.92), so they lead
	// Best available, and the rig Head comes third: ahead of comfyui-3d (0.75, close enough for the rig
	// Head's stars). The gate (0019) asks three Heads, so it reaches the rig Head on both Hunyuan Heads'
	// no. With Run on FX4, hunyuan3d-win leads by more than 0.2, so the stars can't help there.
	const rigged = "make a rigged 3d model of this character"
	got := best(rigged)
	at := slices.Index(ids(got), rig)
	if at < 0 || at > 2 || got[at].Relevance < 0.5 {
		t.Errorf("%q with Best available: %s; want %s offered among the first three, at 0.5 or more", rigged, showRanked(got), rig)
	}
	if fx4 := h.pluginCandidatesLocked(asker, rigged, "image/jpeg", false, pluginScope{Target: "fx4"}); !slices.Contains(ids(fx4), rig) {
		t.Errorf("%q with Run on FX4: %s; want %s offered", rigged, showRanked(fx4), rig)
	}

	// A plain 3D model (of a character too), a room, a video or a new picture never offers it.
	never := append(append([]string{"make a 3d model of this character", "make this character 3d", "turn this character into 3d",
		"turn this character into a 3d model", "3d print this character", "make a 3d model of this person",
		"turn this knight into a 3d model", "make a game asset of this character", "make a low poly model of this",
		"make a glb of this", "turn this character into a painting of a wizard"}, roomRequests...), otherRequests...)
	for _, q := range never {
		if q == "rig this character" {
			continue
		}
		for _, cs := range [][]PluginCandidate{best(q), h.pluginCandidatesLocked(asker, q, "image/jpeg", false, pluginScope{Target: "fx4"}),
			pluginCandidatesFrom(headsOn(heads, "FX4"), q, "image/jpeg")} {
			if slices.Contains(ids(cs), rig) {
				t.Errorf("%q offers %s: %s", q, rig, showRanked(cs))
				break
			}
		}
	}
}
