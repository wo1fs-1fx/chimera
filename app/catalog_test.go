package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every model the Models page lists says when its maker released it and under what licence: a real
// day or month that isn't in the future, or releaseUnknown when no date could be found, which the
// page gets as none.
func TestEveryCatalogModelHasADateAndALicence(t *testing.T) {
	type entry struct{ name, released, license string }
	var all []entry
	for _, c := range catalog {
		all = append(all, entry{c.Tag, c.Released, c.License})
	}
	for _, o := range bigOffers() { // and the big ones for the drive (bigmodels.json)
		all = append(all, entry{o.Name, o.Released, o.Licence})
	}
	soon := time.Now().UTC().Add(24 * time.Hour) // a date is a day somewhere
	for _, e := range all {
		if strings.TrimSpace(e.license) == "" {
			t.Errorf("%s has no licence", e.name)
		}
		if e.released == releaseUnknown {
			continue
		}
		layout := "2006-01-02"
		if len(e.released) == len("2006-01") {
			layout = "2006-01"
		}
		d, err := time.Parse(layout, e.released)
		if err != nil || !releaseRe.MatchString(e.released) || d.Format(layout) != e.released {
			t.Errorf("%s: released %q isn't a day (2026-12-04) or a month (2026-12), nor %q", e.name, e.released, releaseUnknown)
			continue
		}
		if d.After(soon) {
			t.Errorf("%s: released %s, which is still to come", e.name, e.released)
		}
	}

	// A date that couldn't be found goes to the page as none.
	c := rateCatalogItem(CatalogItem{Tag: "made-up:1b", SizeGB: 1, ParamsB: 1, Released: releaseUnknown, License: "MIT"}, 60, 400, "darwin")
	if c.Released != "" {
		t.Fatalf("an unknown date went to the page as %q", c.Released)
	}
}

// Dec 2026, from another Claude agent's picks: four models came in, sixteen they supersede went out,
// Devstral Small 2 stays, and none leaves part of itself on the SSD.
func TestTheCatalogTakesTheDecemberPicks(t *testing.T) {
	retired := []string{"llama3.2:3b", "qwen2.5-coder:7b", "qwen2.5-coder:14b", "llama3.2-vision:11b",
		"deepseek-r1:8b", "deepseek-r1:14b", "deepseek-r1:32b", "magistral:24b", "llama3.3:70b", "qwen3-coder:30b",
		"qwen3-coder-next", "qwen3-next:80b", "qwen3-vl:4b", "qwen3-vl:8b", "qwen3.6:27b", "qwen3.6:35b"}
	for _, tag := range retired {
		if _, ok := catalogItem(tag); ok {
			t.Errorf("%s is still in the catalog", tag)
		}
	}
	added := map[string]string{ // each with the date its maker gave
		"qwen4:35b-a3b": "2026-12-04", "inkling-2-mini:26b-a5b": "2026-11-20",
		"flint-1.1:40b-a2b": "2026-12-02", "frob/ternary-bonsai-2.5": "2026-11-24",
	}
	for tag, released := range added {
		c, ok := catalogItem(tag)
		if !ok {
			t.Errorf("%s isn't in the catalog", tag)
			continue
		}
		if c.Released != released || c.License != "Apache 2.0" {
			t.Errorf("%s: released %q under %q, want %s under Apache 2.0", tag, c.Released, c.License, released)
		}
	}
	if _, ok := catalogItem("devstral-small-2:24b"); !ok {
		t.Error("Devstral Small 2 went too: it was to stay")
	}
	if n, _ := catalogItem("nemotron3:33b"); contains(n.Caps, "audio") || contains(n.Roles, "audio") {
		t.Errorf("nemotron3:33b takes audio (caps %v, roles %v), but Ollama's tag takes text and pictures only", n.Caps, n.Roles)
	}
	if len(catalog) != 40-len(retired)+len(added) {
		t.Errorf("the catalog has %d models, want %d", len(catalog), 40-len(retired)+len(added))
	}
	seen := map[string]bool{}
	for _, c := range catalog {
		if seen[normModel(c.Tag)] {
			t.Errorf("%s is listed twice", c.Tag)
		}
		seen[normModel(c.Tag)] = true
		if c.DiskOnlyGB != 0 { // Ollama keeps a lookup table in memory: an 8-bit Qwen 4 held all of its
			t.Errorf("%s counts %.1f GB as left on the SSD, which Ollama doesn't do", c.Tag, c.DiskOnlyGB)
		}
	}
}

// A role's pick is the biggest model that fits with room to spare (the smallest for "fast"). Of two the
// same size, it's the newer: Ternary Bonsai 2.5 over Bonsai 2, both 27B in 8.3 GB.
func TestAPickOfTwoTheSameSizeIsTheNewer(t *testing.T) {
	get := func(tag string) CatalogItem {
		c, ok := catalogItem(tag)
		if !ok {
			t.Fatalf("%s isn't in the catalog", tag)
		}
		c.Fit = "comfortable"
		return c
	}
	pick := func(role string, items ...CatalogItem) string {
		return bestPicks(items)[role]
	}
	bonsai, ternary, qwen9 := get("bonsai-2:27b"), get("frob/ternary-bonsai-2.5"), get("qwen3.5:9b")
	for _, items := range [][]CatalogItem{{qwen9, bonsai, ternary}, {ternary, qwen9, bonsai}} {
		for _, role := range []string{"general", "vision"} {
			if got := pick(role, items...); got != ternary.Tag {
				t.Errorf("%s: picked %s, want the newer %s", role, got, ternary.Tag)
			}
		}
	}
	items := []CatalogItem{bonsai, ternary}
	bestPicks(items)
	if items[0].Best || !items[1].Best {
		t.Errorf("marked best: Bonsai 2 %v, Ternary Bonsai 2.5 %v", items[0].Best, items[1].Best)
	}

	// "fast" takes the smallest, and of two the same size the newer: Nemotron 3 Nano 4B (Mar 16) over Qwen 3.5 4B
	// (Mar 2), were that not the recommended one.
	qwen4B := get("qwen3.5:4b")
	qwen4B.RecommendedFor = nil
	if got := pick("fast", qwen4B, get("nemotron-3-nano:4b")); got != "nemotron-3-nano:4b" {
		t.Errorf("fast: picked %s, want nemotron-3-nano:4b", got)
	}
	if got := pick("fast", get("nemotron-3-nano:4b"), get("qwen3.5:2b")); got != "qwen3.5:2b" {
		t.Errorf("fast: picked %s, want the smaller qwen3.5:2b", got)
	}
	if got := pick("fast", get("nemotron-3-nano:4b"), get("qwen3.5:2b"), get("qwen3.5:4b")); got != "qwen3.5:4b" {
		t.Errorf("fast: picked %s, want the recommended qwen3.5:4b", got)
	}
	// A bigger model still beats a newer one: Devstral Small 2 24B (Dec 2025) over Qwen 3.5 9B (Mar 2026).
	if got := pick("coding", qwen9, get("devstral-small-2:24b")); got != "devstral-small-2:24b" {
		t.Errorf("coding: picked %s, want the bigger devstral-small-2:24b", got)
	}
	// A date that isn't known is older than any.
	unknown := ternary
	unknown.Released = ""
	if got := pick("general", unknown, bonsai); got != bonsai.Tag {
		t.Errorf("general: picked %s over one with a date", got)
	}
	// Only those with room to spare count.
	tight := ternary
	tight.Fit = "tight"
	if got := pick("general", bonsai, tight); got != bonsai.Tag {
		t.Errorf("general: picked %s, which is a tight fit", got)
	}
}

// A model recommended for a role (from another Claude agent's picks, Dec 2026) is its pick where it fits with
// room to spare, over a bigger one; where none does, the biggest that fits, as before.
func TestRecommendedModelsWinTheirRoles(t *testing.T) {
	want := map[string][]string{
		"qwen4:35b-a3b": {"general", "coding", "reasoning", "vision", "planner"},
		"gemma4:e4b":    {"audio"}, "gemma4:12b": {"audio"}, "gemma4:26b": {"audio"},
		"qwen3-embedding:0.6b": {"embeddings"}, "qwen3.5:4b": {"fast"},
	}
	for _, c := range catalog {
		if strings.Join(c.RecommendedFor, ",") != strings.Join(want[c.Tag], ",") {
			t.Errorf("%s is recommended for %v, want %v", c.Tag, c.RecommendedFor, want[c.Tag])
		}
		for _, r := range c.RecommendedFor {
			if !contains(c.Roles, r) {
				t.Errorf("%s is recommended for %s, which isn't one of its roles %v", c.Tag, r, c.Roles)
			}
		}
	}

	picksOn := func(sys SysInfo, goos string) map[string]string {
		usable, _ := usableMemory(sys)
		out := make([]CatalogItem, len(catalog))
		for i, c := range catalog {
			out[i] = rateCatalogItem(c, usable, memoryBandwidth(sys), goos)
		}
		return bestPicks(out)
	}
	check := func(where string, got, want map[string]string) {
		for _, role := range roleOrder {
			if got[role] != want[role] {
				t.Errorf("%s, %s: picked %q, want %q", where, role, got[role], want[role])
			}
		}
	}
	// A 96 GB Mac: Qwen 4 for coding too, not the bigger Flint 1.1, and the biggest Gemma 4 for audio.
	check("a 96 GB Mac", picksOn(SysInfo{OS: "macOS", RAMGB: 96, Chip: "Apple M3 Ultra"}, "darwin"), map[string]string{
		"planner": "qwen4:35b-a3b", "general": "qwen4:35b-a3b", "coding": "qwen4:35b-a3b", "reasoning": "qwen4:35b-a3b",
		"vision": "qwen4:35b-a3b", "audio": "gemma4:26b", "fast": "qwen3.5:4b", "embeddings": "qwen3-embedding:0.6b",
		"images": "x/z-image-turbo",
	})
	// A 36 GB Mac, where Qwen 4 doesn't fit and Gemma 4 26B only just: the biggest that fit, and Gemma 4 12B.
	check("a 36 GB Mac", picksOn(SysInfo{OS: "macOS", RAMGB: 36, Chip: "Apple M4 Max"}, "darwin"), map[string]string{
		"planner": "devstral-small-2:24b", "general": "frob/ternary-bonsai-2.5", "coding": "devstral-small-2:24b",
		"reasoning": "gpt-oss:20b", "vision": "frob/ternary-bonsai-2.5", "audio": "gemma4:12b", "fast": "qwen3.5:4b",
		"embeddings": "qwen3-embedding:0.6b", "images": "x/z-image-turbo",
	})

	// The rule on made-up models.
	mk := func(tag string, params float64, fit string, rec ...string) CatalogItem {
		return CatalogItem{Tag: tag, ParamsB: params, Roles: []string{"coding"}, RecommendedFor: rec, Fit: fit, Released: "2026-06-01"}
	}
	big := mk("big", 40, "comfortable")
	for _, tc := range []struct {
		what  string
		items []CatalogItem
		want  string
	}{
		{"a recommended model over a bigger one", []CatalogItem{big, mk("rec", 35, "comfortable", "coding")}, "rec"},
		{"a recommended model that's a tight fit doesn't count", []CatalogItem{big, mk("rec", 35, "tight", "coding")}, "big"},
		{"of two recommended, the bigger", []CatalogItem{big, mk("rec", 12, "comfortable", "coding"), mk("rec2", 26, "comfortable", "coding")}, "rec2"},
		{"recommended for another role only", []CatalogItem{big, mk("rec", 35, "comfortable", "audio")}, "big"},
	} {
		if got := bestPicks(tc.items)["coding"]; got != tc.want {
			t.Errorf("%s: picked %q, want %q", tc.what, got, tc.want)
		}
	}
	newer := mk("newer", 26, "comfortable", "coding")
	newer.Released = "2026-11-01"
	if got := bestPicks([]CatalogItem{mk("older", 26, "comfortable", "coding"), newer})["coding"]; got != "newer" {
		t.Errorf("of two recommended the same size: picked %q, want the newer", got)
	}
}

// A model whose download leaves part of itself on the SSD is judged by what it keeps in memory. On a 36 GB Mac
// (25.9 GB for models) one that keeps 20.5 of 32 GB is a tight fit; held whole, it doesn't fit at all.
func TestAModelFitsByTheMemoryItUses(t *testing.T) {
	c := CatalogItem{Tag: "made-up:35b", SizeGB: 32.04, DiskOnlyGB: 11.52, ParamsB: 35, ActiveB: 3, KVKB: 20, Caps: []string{"tools"}}
	whole := c
	whole.DiskOnlyGB = 0
	if got := rateCatalogItem(c, 25.9, 410, "darwin"); got.Fit != "tight" || got.NeedGB < 20.5 || got.NeedGB > 25.9 {
		t.Errorf("a catalog model keeping 20.5 GB in memory: %s, needs %.1f GB; want tight, a little more than 20.5", got.Fit, got.NeedGB)
	}
	if got := rateCatalogItem(whole, 25.9, 410, "darwin"); got.Fit != "too_big" {
		t.Errorf("the same model held whole in memory: %s, want too_big", got.Fit)
	}
}

// The page dates the catalog: each model's month, a New mark for the last 60 days, and Newest first
// (testdata/web_catalog_test.js, with Node), on the real catalog too.
func TestThePageDatesTheCatalog(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the page's code with")
	}
	items := make([]CatalogItem, len(catalog)) // as a 96 GB Mac's page gets them
	for i, c := range catalog {
		items[i] = rateCatalogItem(c, 77.3, 819, "darwin")
	}
	roles := rolesSorted(bestPicks(items))
	data, err := json.Marshal(map[string]any{"items": items, "roles": roles})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "catalog.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, "testdata/web_catalog_test.js", file).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}

// A speed in tokens is given for a model that writes, and not for one that only draws, speaks or numbers words, downloaded
// or not: the one that reads aloud was said to do "about 4349 tokens/s here".
func TestOnlyAModelThatWritesHasASpeed(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.sys, a.ollama.state.Status = SysInfo{OS: "macOS", RAMGB: 96, Chip: "Apple M3 Ultra"}, "running"
	for _, here := range []bool{false, true} {
		items, _ := a.catalogFor()
		for _, c := range items {
			silent := len(c.Caps) == 1 && contains([]string{"embedding", "image", "audio"}, c.Caps[0])
			if (c.EstTokS == 0) != silent || c.Installed != here {
				t.Errorf("%s: about %.0f tokens/s, installed: %v", c.Tag, c.EstTokS, c.Installed)
			}
			a.ollama.state.Models = append(a.ollama.state.Models, downloaded(c))
		}
	}
}
