package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"
)

// The picture Head (heads/zimage-mac), the 3D Head (heads/hunyuan3d-mac) and the rig Head
// (heads/rig-transfer) all take pictures, so their words have to keep them apart: each is
// offered first for its own requests, and never for another's (between offered Heads, star
// ratings decide).
func TestThePictureHeadAndThe3DHeadGetTheirOwnRequests(t *testing.T) {
	load := func(dir string) PluginInfo {
		var m PluginManifest
		b, err := os.ReadFile(filepath.Join("..", "heads", dir, "plugin.json"))
		if err == nil {
			err = json.Unmarshal(b, &m)
		}
		if err != nil {
			t.Fatal(err)
		}
		return PluginInfo{ID: m.ID, Name: m.Name, Summary: m.Summary, WhenToUse: m.WhenToUse, Tags: m.Tags,
			TaskKinds: m.TaskKinds, Accepts: m.Accepts, OptionalInput: m.OptionalInput}
	}
	heads := []PluginInfo{load("zimage-mac"), load("hunyuan3d-mac"), load("rig-transfer")}
	// The Heads a request would offer, best first, as localPluginCandidates ranks them.
	ranked := func(text, mime string) []string {
		terms := pluginTerms(text, mime != "")
		type scored struct {
			id  string
			rel float64
		}
		var out []scored
		for _, p := range heads {
			if mime != "" && !acceptsType(p.Accepts, mime) || mime == "" && len(p.Accepts) > 0 && !p.OptionalInput {
				continue
			}
			if rel := pluginRelevance(terms, p); len(terms) == 0 || rel >= pluginMinRelevance {
				out = append(out, scored{p.ID, rel})
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].rel > out[j].rel })
		var ids []string
		for _, s := range out {
			ids = append(ids, s.id)
		}
		return ids
	}
	pic, three, rig := "zimage-mac", "hunyuan3d-mac", "rig-transfer"
	for _, c := range []struct {
		text, mime, first string
		never             string
	}{
		{"rig this character", "image/png", rig, pic},
		{"rig this guy for my game", "image/jpeg", rig, pic},
		{"make this a rigged, animated character", "image/png", rig, pic},
		{"give it a skeleton and animations", "image/webp", rig, three},
		{"animate this so it can walk in my game", "image/png", rig, ""},
		{"turn this character into a painting of a wizard", "image/png", pic, rig},
		{"turn this character into a wizard", "image/png", "", rig},
		{"turn this into a knight in steel armor, keep it 35%", "image/png", pic, rig},
		{"make a realistic version of this as a medieval knight in full steel plate armor, empty hands, same pose, keep it 35%", "image/png", pic, rig},
		{"a full body photo of him standing in a forest, three of them", "image/png", "", rig},
		{"make a 3d model of this", "image/png", three, rig},
		{"turn this into a textured glb mesh", "image/png", three, rig},
		{"make it look like a watercolor painting", "image/png", pic, rig},
		{"make a picture of a fox in the snow", "", pic, ""},
		{"draw a castle on a hill", "", pic, ""},
		{"generate a wallpaper of mountains at dawn", "", pic, ""},
		{"make a website for my bakery", "", "", pic},
		{"make it look like a watercolor painting", "image/png", pic, ""},
		{"give me a photorealistic version of this", "image/jpeg", pic, ""},
		{"turn it into a pencil sketch", "image/webp", pic, three},
		{"turn this into a real photograph", "image/png", pic, three},
		{"make a 3d model of this", "image/png", three, pic},
		{"turn this into a textured glb mesh", "image/png", three, pic},
		{"add a studio shadow", "image/png", "", pic},
	} {
		got := ranked(c.text, c.mime)
		first := ""
		if len(got) > 0 {
			first = got[0]
		}
		if first != c.first || c.never != "" && slices.Contains(got, c.never) {
			t.Errorf("%q (%s) offers %v: want %q first and never %q", c.text, c.mime, got, c.first, c.never)
		}
	}
}
