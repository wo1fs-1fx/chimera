package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

// Pictures for a page are asked for in a model's own words, each drawn in the shape it wants, and have a share of the
// Detail of their own: a game's budget is what it was.
func TestPicturesForAPageAreAskedFor(t *testing.T) {
	entries, ok := assetEntries([]byte(`[
 {"name": "Harbour at dusk", "kind": "picture", "look": "a harbour at dusk. ", "shape": "wide", "size": 3},
 {"name": "keeper", "kind": "Portrait", "look": "an old lighthouse keeper"},
 {"name": "top", "kind": "banner", "look": "waves"},
 {"name": "thumb", "kind": "image", "look": "a coil of rope", "aspect": "1:1"},
 {"name": "story", "kind": "photo", "look": "a stair", "size": "9:16"},
 {"name": "map", "kind": "illustration", "look": "a chart of the bay"},
 {"name": "sky", "kind": "background", "look": "a grey sky"},
 {"name": "crate", "kind": "crate", "look": "a crate", "size": 1}]`))
	asks := assetsFrom(entries)
	if !ok || len(asks) != 8 {
		t.Fatalf("%v %+v", ok, asks)
	}
	want := []struct{ name, shape, file string }{{"harbour-at-dusk", "wide", ".jpg"}, {"keeper", "portrait", ".jpg"}, {"top", "wide", ".jpg"}, {"thumb", "square", ".jpg"},
		{"story", "tall", ".jpg"}, {"map", "landscape", ".jpg"}, {"sky", "", ".jpg"}, {"crate", "", ".glb"}}
	for i, w := range want {
		a := asks[i]
		if a.Name != w.name || a.Shape != w.shape || assetPath(a) != "assets/"+w.name+w.file || (a.Kind == kindPicture) != (w.file == ".jpg" && w.name != "sky") || a.Kind == kindPicture && a.Size != 0 {
			t.Errorf("%d: %+v at %s", i, a, assetPath(a))
		}
	}
	// The picture tool hears the shape in words it takes one from, and none that change what's in the picture.
	words, opts := assetPicture(asks[1])
	if words != "an old lighthouse keeper. A vertical picture." || opts["shape"] != "portrait" || opts["width"] != 832 || opts["height"] != 1216 {
		t.Errorf("a portrait is asked for as %q %v", words, opts)
	}
	if words, _ = assetPicture(assetAsk{Kind: kindPicture, Look: "A gate. Painted key-art still, Key Art for a game, a keyboard"}); words != "A gate. Painted concept art still, concept art for a game, a keyboard. A horizontal picture." {
		t.Errorf("a key in every picture: %q", words)
	}
	run, err := os.ReadFile("../heads/zimage-mac/run.py")
	if err != nil {
		t.Fatal(err)
	}
	for shape, wh := range pictureShapes {
		say := shapeSays[shape] + " picture"
		_, says, _ := strings.Cut(string(run), `"shape": r"`)
		says, _, _ = strings.Cut(says, "\n")
		if !strings.Contains(says, shapeSays[shape]) || !strings.Contains(string(run), `"`+shape+`": (`) || wh[0]%8 != 0 || wh[1]%8 != 0 {
			t.Errorf("the picture tool doesn't take %q for %s", say, shape)
		}
	}

	var many []assetAsk
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		many = append(many, assetAsk{Name: n, Kind: kindPicture, Look: "x"})
	}
	kept, note := withinBudget(many, detailBudgets["low"], nil)
	if len(kept) != 6 || note != "Left out g and h: more than a message may have made here (6 pictures)." {
		t.Errorf("low: %d kept, %q", len(kept), note)
	}
	kept, note = withinBudget(append(slices.Clone(many), assetAsk{Name: "oak", Kind: kindPlant, Look: "x"}), detailBudgets["low"], nil)
	if len(kept) != 6 || !strings.Contains(note, "no plants, ground, walls or sky, and 6 pictures for a page)") {
		t.Errorf("low, with a plant: %d kept, %q", len(kept), note)
	}
	if kept, note = withinBudget([]assetAsk{{Name: "sky", Kind: kindSky}, {Name: "ground", Kind: kindGround}, {Name: "a", Kind: kindPicture}}, assetBudget{Flats: 1, Pictures: 1}, nil); len(kept) != 2 || strings.Contains(note, " a:") {
		t.Errorf("a picture took a sky's place: %+v %q", kept, note)
	}
	off := detailBudgets["off"]
	if kept, _ = withinBudget(many, off, nil); len(kept) != 0 {
		t.Errorf("off: %+v", kept)
	}
}

// A page's pictures come as JPEGs at the paths the engine was told, not on the shelf, and one that sees is shown all of
// them at once, each once.
func TestAnEngineHasPicturesMadeForItsPage(t *testing.T) {
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("runs stand-in Heads in macOS's sandbox")
	}
	a, _, _, _, _ := seeingApp(t, nil)
	draws := func(w, h int, c color.Color) []byte {
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		vmcFill(img, img.Rect, c)
		b, _ := encodePNG(img)
		return b
	}
	standInHead(t, a.dataDir, "draws", `{"chimera_plugin":1,"id":"draws","name":"Draws","version":"1","summary":"x","task_kinds":["image-generation"],"accepts":["image/png"],"optional_input":true,"produces":["image/png"],"entry":"run.py","interpreter":"python3"}`, "p.png", draws(8, 8, color.White))
	a.tools.scan()
	var mu sync.Mutex
	asked := map[string]map[string]any{}
	broken := false
	a.assetSteps = func(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
		var in struct {
			Request string
			Options map[string]any
		}
		json.Unmarshal(input, &in)
		mu.Lock()
		defer mu.Unlock()
		asked[in.Request] = in.Options
		if broken {
			return []StepFile{{Name: "p.png", Data: []byte("\x89PNG\r\n\x1a\nnot one")}}, "", nil
		}
		c := map[bool]color.Color{true: color.RGBA{200, 30, 30, 255}, false: color.RGBA{30, 60, 200, 255}}[strings.Contains(in.Request, "red")]
		return []StepFile{{Name: "p.png", Data: draws(int(in.Options["width"].(float64)), int(in.Options["height"].(float64)), c)}}, "", nil
	}
	folder := t.TempDir()
	const chat = "0123456789ab"
	if err := a.sessions.Save(&Session{ID: chat, Title: "a page"}); err != nil {
		t.Fatal(err)
	}
	ea := a.gens.newEngineAssets(nil, "", chatReq{Detail: "low"})
	ea.sees = true
	ts := &toolSet{app: a, engine: "Fake Flash", folder: folder, set: toolSetVersion, assets: ea, sees: true, pictures: a.picturesOf(chat), limit: 1024}
	res, shown, bad := toolCall(t, ts, "make_assets", `{"style": "Oil painting; dim light", "assets": [{"name": "red", "kind": "picture", "look": "a red door", "shape": "portrait"}, {"name": "blue", "kind": "picture", "look": "a blue door"}]}`)
	if bad || shown != "Asked Chimera for 2 pictures" {
		t.Fatalf("%v %q: %s", bad, shown, res)
	}
	for _, want := range []string{"Chimera is making 2 pictures on this computer. Each is saved into this chat's folder as soon as it's ready, at these paths, which your page loads them by.\n",
		"- `assets/red.jpg`" + ` (picture "red"): about 832 × 1216 pixels.`, "- `assets/blue.jpg`" + ` (picture "blue"): about 1344 × 768 pixels.`,
		"Go on with the page meanwhile, against these paths.", "it shows you all of them at once"} {
		if !strings.Contains(res, want) {
			t.Errorf("make_assets lacks %q:\n%s", want, res)
		}
	}
	for _, no := range []string{"GLTFLoader", "metres", "the game", "in code", "without a style"} {
		if strings.Contains(res, no) {
			t.Errorf("a page's pictures are told of as a game's (%q):\n%s", no, res)
		}
	}
	res, _, bad = toolCall(t, ts, "asset_status", `{"wait_seconds": 30}`)
	if bad || !strings.Contains(res, "2 of 2 assets ready:") || !strings.Contains(res, "`assets/red.jpg`"+` (picture "red"): 832 × 1216 pixels, `) ||
		!strings.Contains(res, "\nAbove are the new pictures on one sheet, numbered: 1 `assets/red.jpg`, 2 `assets/blue.jpg`. Look closely") {
		t.Fatalf("asset_status: %s", res)
	}
	p := ts.lastPic
	if p == nil || p.W != 1024 || p.H%32 != 0 {
		t.Fatalf("the sheet: %+v", p)
	}
	b, err := a.sessions.Copy(chat, p.Sum)
	if err != nil {
		t.Fatal(err)
	}
	sheet, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || sheet.Bounds().Dx() != p.W || sheet.Bounds().Dy() != p.H {
		t.Fatalf("the sheet kept: %v %v", err, sheet.Bounds())
	}
	at := func(x, y int) (r, b uint32) { r, _, b, _ = sheet.At(x, y).RGBA(); return r >> 8, b >> 8 }
	if r, b := at(256, 200); r < 150 || b > 90 { // the first in the left half, whole and upright in its place
		t.Errorf("the left half's middle is %d %d", r, b)
	}
	if r, _ := at(60, 300); r > 90 {
		t.Error("the upright picture was stretched across its place")
	}
	if r, b := at(768, 200); r > 90 || b < 150 {
		t.Errorf("the right half's middle is %d %d", r, b)
	}
	for name, wh := range map[string][2]int{"red": {832, 1216}, "blue": {1344, 768}} {
		b, err := os.ReadFile(filepath.Join(folder, "assets", name+".jpg"))
		if err != nil {
			t.Fatal(err)
		}
		if c, err := jpeg.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width != wh[0] || c.Height != wh[1] {
			t.Errorf("%s: %v %+v", name, err, c)
		}
	}
	mu.Lock()
	if o := asked["Oil painting: a red door. Dim light. A vertical picture."]; o["shape"] != "portrait" {
		t.Errorf("the tool was asked %v", asked)
	}
	mu.Unlock()
	if n := len(a.shelf.List()); n != 0 {
		t.Errorf("%d of a page's pictures are on the shelf", n)
	}
	// Seen once: the next look at how it goes shows only what's new.
	ts.lastPic = nil
	if res, _, _ = toolCall(t, ts, "asset_status", `{}`); ts.lastPic != nil || strings.Contains(res, "Above ") {
		t.Errorf("shown again: %s", res)
	}
	// A page that shows one picture twice is told that another can be painted, while there are any left.
	const hint = "Pictures the site could do with: a picture is shown twice where another could be. make_assets has them painted in its look, in about half a minute each while you go on (kind picture, 4 more in this reply)."
	page := func(second string) string {
		return `<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Doors</title><style>body{font:17px/1.5 sans-serif;margin:20px} img{max-width:100%;height:auto}</style></head><body><h1>Doors</h1><p><img src="assets/red.jpg" alt="the red door" width="416" height="608"></p><p><img src="assets/` + second + `.jpg" alt="another door" width="416"></p></body></html>`
	}
	if chromePath() != "" {
		for second, told := range map[string]bool{"red": true, "blue": false} {
			os.WriteFile(filepath.Join(folder, "index.html"), []byte(page(second)), 0o644)
			if res, _, bad = toolCall(t, ts, "check_site", `{"proofread": false}`); bad || strings.Contains(res, hint) != told {
				t.Errorf("the second one %s: %s", second, res)
			}
		}
		os.Remove(filepath.Join(folder, "index.html"))
	}
	if off := a.gens.newEngineAssets(nil, "", chatReq{Detail: "off"}); off.canPaint() != 0 || (*engineAssets)(nil).canPaint() != 0 || ea.canPaint() != 4 {
		t.Errorf("%d pictures with Detail off, %d of 4 left", off.canPaint(), ea.canPaint())
	}

	// What this reply took counts: four of the six are left. One made again under its name isn't counted, and takes
	// the old one's place.
	reds := func(name string) bool {
		b, err := os.ReadFile(filepath.Join(folder, "assets", name))
		if err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		r, _, bl, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
		return r > bl
	}
	if reds("blue.jpg") {
		t.Fatal("the blue one is red")
	}
	res, _, _ = toolCall(t, ts, "make_assets", `{"assets": [{"name": "blue", "kind": "picture", "look": "a red gate"}, {"name": "c", "kind": "picture", "look": "c"}, {"name": "d", "kind": "picture", "look": "d"}, {"name": "e", "kind": "picture", "look": "e"}, {"name": "f", "kind": "picture", "look": "f"}, {"name": "g", "kind": "picture", "look": "g"}]}`)
	if !strings.Contains(res, "- `assets/blue.jpg`"+` (picture "blue"): about 1344 × 768 pixels. It takes the place of the one there.`) ||
		!strings.Contains(res, "Left out g: more than a message may have made here (4 pictures), after what this reply's earlier make_assets took.") {
		t.Errorf("a second call: %s", res)
	}
	if res, _, _ = toolCall(t, ts, "asset_status", `{"wait_seconds": 30}`); ts.lastPic == nil || !strings.Contains(res, "1 `assets/blue.jpg`, 2 `assets/c.jpg`, 3 `assets/d.jpg`") || !strings.Contains(res, "6 of 6 assets ready:") {
		t.Errorf("the new ones: %s", res)
	}
	if !reds("blue.jpg") {
		t.Error("the one made again isn't in the old one's place")
	}
	if ea.used.Pictures != 6 || ea.redone != 1 {
		t.Errorf("%d pictures counted and %d made again", ea.used.Pictures, ea.redone)
	}
	mu.Lock()
	if asked["Oil painting: a red gate. Dim light. A horizontal picture."] == nil { // in the style of the call before it
		t.Errorf("made again as %v", asked)
	}
	mu.Unlock()
	// One the page's writer has changed since isn't written over, and after three of them they count again.
	os.WriteFile(filepath.Join(folder, "assets", "c.jpg"), []byte("mine"), 0o644)
	if res, _, _ = toolCall(t, ts, "make_assets", `{"assets": [{"name": "c", "kind": "picture", "look": "a red c"}, {"name": "d", "kind": "picture", "look": "a red d"}, {"name": "e", "kind": "picture", "look": "a red e"}]}`); !strings.Contains(res, "- `assets/c.jpg` (") || !strings.Contains(res, "Left out e: ") {
		t.Errorf("a third call: %s", res)
	}
	if res, _, _ = toolCall(t, ts, "asset_status", `{"wait_seconds": 30}`); !strings.Contains(res, "`assets/c-2.jpg` (picture \"c\")") || !reds("d.jpg") || reds("e.jpg") {
		t.Errorf("over a changed one: %s", res)
	}
	if b, _ := os.ReadFile(filepath.Join(folder, "assets", "c.jpg")); string(b) != "mine" {
		t.Error("a changed picture was written over")
	}

	// More than a sheet holds come on the next one.
	lot := &engineAssetJob{made: map[string]assetMade{}}
	for i := range sheetMost + 2 {
		a := assetAsk{Name: fmt.Sprintf("p%02d", i+1), Kind: kindPicture}
		lot.asks, lot.made[a.Name] = append(lot.asks, a), assetMade{assetAsk: a, Path: "assets/" + a.Name + ".jpg", Data: draws(64, 48, color.White)}
	}
	for i, want := range []string{"16 `assets/p16.jpg`. Look closely", "1 `assets/p17.jpg`, 2 `assets/p18.jpg`. Look closely", ""} {
		got := ts.showNewPictures([]*engineAssetJob{lot})
		if !strings.Contains(got, want) || strings.HasSuffix(got, " 2 more are new: the next asset_status shows them.") != (i == 0) || (want == "") != (got == "") {
			t.Errorf("sheet %d: %s", i+1, got)
		}
	}

	// An engine that doesn't see isn't told of a sheet; a picture that can't be read fails; none left is said plainly.
	broken = true
	blind := &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetVersion, assets: a.gens.newEngineAssets(nil, "", chatReq{Detail: "medium"})}
	if res, _, _ = toolCall(t, blind, "make_assets", `{"assets": [{"name": "x", "kind": "picture", "look": "x"}, {"name": "y", "kind": "picture", "look": "y"}]}`); strings.Contains(res, "shows you") ||
		!strings.Contains(res, "The pictures came without a style, so they may not look like one set: give style with the next ones.") {
		t.Errorf("blind: %s", res)
	}
	if res, _, _ = toolCall(t, blind, "asset_status", `{"wait_seconds": 30}`); !strings.Contains(res, `"x" (picture) wasn't made: the picture can't be read`) || strings.Contains(res, "Above ") {
		t.Errorf("a broken picture: %s", res)
	}
	// What came to nothing gives its place back, up to half of what the Detail allows.
	if n, u := blind.assets.canPaint(), blind.assets.used.Pictures; n != 12 || u != 2 {
		t.Errorf("after two that failed %d can be painted, %d counted", n, u)
	}
	var lots []string
	for i := range 12 {
		lots = append(lots, fmt.Sprintf(`{"name": "n%d", "kind": "picture", "look": "Oil painting: n%d"}`, i, i))
	}
	toolCall(t, blind, "make_assets", `{"assets": [`+strings.Join(lots, ",")+`]}`)
	if res, _, _ = toolCall(t, blind, "asset_status", `{"wait_seconds": 30}`); !strings.Contains(res, `"n11" (picture) wasn't made`) || blind.assets.canPaint() != 4 {
		t.Errorf("after fourteen that failed %d can be painted: %s", blind.assets.canPaint(), res)
	}
	// Over the Detail alone, a page's pictures aren't models to build in code.
	blind.assets.used.Pictures = 30
	if res, _, bad = toolCall(t, blind, "make_assets", `{"assets": [{"name": "z", "kind": "picture", "look": "z"}]}`); !bad || !strings.HasPrefix(res, "Nothing was made. Go on without them. Left out z: more than a message may have made here") {
		t.Errorf("one over the Detail: %v %q", bad, res)
	}
	// One that names a child isn't painted when nothing could look at it: the page's writer hears so at once.
	broken = false
	room := freeMemoryNow
	freeMemoryNow = func() (int64, bool) { return 1 << 30, true }
	child := &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetVersion, assets: a.gens.newEngineAssets(nil, "", chatReq{Detail: "medium"})}
	const cant = "it names a child, and no vision model can look at it now to see that every child in it is dressed. Ask for one without a child in it."
	if res, _, bad = toolCall(t, child, "make_assets", `{"assets": [{"name": "boy", "kind": "picture", "look": "a drowned boy"}]}`); !bad || res != `Nothing was made; "boy": `+cant || child.assets.canPaint() != 12 {
		t.Errorf("a child nothing can look at: %v %q, %d left", bad, res, child.assets.canPaint())
	}
	if res, _, bad = toolCall(t, child, "make_assets", `{"assets": [{"name": "boy", "kind": "picture", "look": "a drowned boy"}, {"name": "sailor", "kind": "picture", "look": "a drowned sailor"}], "style": "oils"}`); bad ||
		!strings.Contains(res, "- \"boy\" (picture) won't be made: "+cant+"\n") || !strings.Contains(res, "Chimera is making 1 picture ") {
		t.Errorf("a child and a sailor: %v %s", bad, res)
	}
	toolCall(t, child, "asset_status", `{"wait_seconds": 30}`)
	freeMemoryNow = room
	mu.Lock()
	for words := range asked {
		if strings.Contains(words, "boy") {
			t.Errorf("painted all the same: %q", words)
		}
	}
	mu.Unlock()
	a.tools.mu.Lock()
	a.tools.plugins = nil
	a.tools.mu.Unlock()
	none := &toolSet{app: a, engine: "Fake Flash", folder: t.TempDir(), set: toolSetVersion, assets: a.gens.newEngineAssets(nil, "", chatReq{Detail: "medium"})}
	if ea.canPaint() != 0 || none.assets.canPaint() != 0 {
		t.Errorf("%d left once all are used, %d with no picture tool", ea.canPaint(), none.assets.canPaint())
	}
	if res, _, bad = toolCall(t, none, "make_assets", `{"assets": [{"name": "x", "kind": "picture", "look": "x"}]}`); !bad || res != `Nothing was made; "x": no picture tool is online. Go on without them.` {
		t.Errorf("no picture tool: %v %q", bad, res)
	}
	it, err := a.shelf.Add(assetMade{assetAsk: assetAsk{Name: "ground", Kind: kindGround, Look: "mud", Size: 4}, Data: draws(8, 8, color.Black), MIME: "image/png"})
	if err != nil {
		t.Fatal(err)
	}
	if res, _, bad = toolCall(t, none, "make_assets", `{"assets": [{"name": "x", "kind": "picture", "look": "x"}, {"name": "ground", "kind": "ground", "look": "mud", "shelf": "`+it.ID+`"}]}`); bad ||
		!strings.Contains(res, `- "x" (picture) won't be made: no picture tool is online. Go on without it.`) {
		t.Errorf("one from the shelf and a picture none can make: %v %s", bad, res)
	}
}

// A page's pictures are painted alike: the medium first, then what's in each, then the rest of the style, whether the
// style came with the call or in the look, and nothing of it is cut off.
func TestAPagesPicturesArePaintedAlike(t *testing.T) {
	const kassia = "Kassia, a wake-keeper of thirty-four, iron-grey hair shorn close and braided at the sides, a chalk smear of funeral ash across her forehead; wrapped in undyed wool the colour of wet stone, a tall iron lantern in both hands"
	long := kassia + "; " + strings.Repeat("standing on dark churned ground, ", 20) + "a dead olive branch behind her"
	for i, c := range []struct{ look, style, want string }{
		{kassia, "Dark Romantic oil painting; cracked brushwork, verdigris and bone white; cold mist.", "Dark Romantic oil painting: " + kassia + ". Cracked brushwork, verdigris and bone white; cold mist"},
		{kassia + ". Style: dark Romantic-era oil painting like a ruin painter; fine craquelure; solemn; absolutely no text, letters, signatures, frames or watermarks.", "",
			"Dark Romantic-era oil painting like a ruin painter: " + kassia + ". Fine craquelure; solemn"},
		{long + ". Style: oil painting; cold mist", "", "Oil painting: " + long + ". Cold mist"}, // all of it, past a game character's 400
		{"a red door. Style: a photo", "Flat screen print, two colours", "Flat screen print: a red door. Two colours"},
		{"a red door", "watercolour", "Watercolour: a red door"},
		{"a red door", "Style: ink drawing. Fine lines, no words or letters. White ground", "Ink drawing: a red door. Fine lines. White ground"},
		{"a red door", strings.Repeat("very ", 30) + "old", "a red door. " + "Very " + strings.Repeat("very ", 29) + "old"},
		{"a freestyle: swimmer, without any text on the cap, in a blue pool. The style of the pool is plain", "", "a freestyle: swimmer, in a blue pool. The style of the pool is plain"},
		{"", "", ""},
	} {
		if words, _ := pageWords(assetAsk{Kind: kindPicture, Look: c.look, Style: c.style, Shape: "square"}); words != c.want+". A square picture." {
			t.Errorf("%d: %q\nnot %q", i, words, c.want)
		}
	}
	entries, _ := assetEntries([]byte(`[{"name": "k", "kind": "picture", "look": "` + long + `", "style": "ink"}, {"name": "man", "kind": "character", "look": "` + long + `"}]`))
	if asks := assetsFrom(entries); asks[0].Look != long || asks[0].Style != "ink" || len([]rune(asks[1].Look)) != characterLookMax || asks[1].Style != "" {
		t.Errorf("read as %d and %d characters, %q", len(asks[0].Look), len(asks[1].Look), asks[0].Style)
	}

	ea := &engineAssets{}
	styles := func(style string, asks ...assetAsk) (out []string) {
		ea.styled(asks, style)
		for _, a := range asks {
			out = append(out, a.Style)
		}
		return out
	}
	pic, own, man := assetAsk{Kind: kindPicture, Look: "a door"}, assetAsk{Kind: kindPicture, Look: "a door. Style: ink"}, assetAsk{Kind: kindCharacter, Look: "a man"}
	for _, c := range []struct{ got, want []string }{
		{styles("", pic, man), []string{"", ""}},
		{styles("oil", pic, own, man, assetAsk{Kind: kindPicture, Look: "a door", Style: "chalk"}), []string{"oil", "oil", "", "chalk"}},
		{styles("", pic, own), []string{"oil", ""}}, // a later call's match, unless it says its own
	} {
		if !slices.Equal(c.got, c.want) {
			t.Errorf("styles %q, not %q", c.got, c.want)
		}
	}
}

// The making says who makes a page's pictures, and one sheet holds as many as may be asked for.
func TestAPagesPicturesAreMadeElsewhere(t *testing.T) {
	here, fx1, fx2 := assetMaker{Name: "FX3", Image: "z", Draw: "z"}, assetMaker{Device: "1", Name: "FX1", Image: "z", Mesh: "h"}, assetMaker{Device: "2", Name: "FX2", Image: "z"}
	pics := []assetAsk{{Name: "a", Kind: kindPicture}, {Name: "b", Kind: kindPicture}}
	if got := makersWords(pics, []assetMaker{here, fx1, fx2}, true); got != "(the pictures on FX1 and FX2 while you write here)" {
		t.Error(got)
	}
	if got := makersWords(pics, []assetMaker{fx1}, true); got != "(the pictures on FX1)" {
		t.Error(got)
	}
	if got := makersWords(pics, []assetMaker{here, fx1}, false); got != "(the pictures on FX1; the rest on this computer)" { // it helps now
		t.Error(got)
	}
	if got := makersWords(append(pics, assetAsk{Name: "s", Kind: kindSky}), []assetMaker{here, fx1, fx2}, true); got != "(the pictures on FX1 and FX2 while you write here; the rest on this computer)" {
		t.Error(got)
	}
	img := image.NewRGBA(image.Rect(0, 0, 64, 48))
	one, _ := encodePNG(img)
	for n := 1; n <= sheetMost; n++ {
		data, w, h, err := contactSheet(slices.Repeat([][]byte{one}, n))
		if err != nil || w != 1024 && n > 1 || h%32 != 0 || h > 1024 || len(data) == 0 {
			t.Errorf("%d pictures: %d × %d %v", n, w, h, err)
		}
	}
	// One alone is shown as it is: nothing on it, and nothing round it.
	for _, wh := range [][4]int{{1344, 768, 1024, 576}, {832, 1216, 704, 1024}, {64, 48, 64, 64}} {
		pic := image.NewRGBA(image.Rect(0, 0, wh[0], wh[1]))
		vmcFill(pic, pic.Rect, color.RGBA{200, 30, 30, 255})
		b, _ := encodePNG(pic)
		data, w, h, err := contactSheet([][]byte{b})
		if err != nil || w != wh[2] || h != wh[3] {
			t.Errorf("%v: %d × %d %v", wh, w, h, err)
			continue
		}
		shown, _, err := image.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		for _, at := range []image.Point{{2, 2}, {12, 12}, {w - 3, 2}, {2, h - 3}, {w - 3, h - 3}, {w / 2, h / 2}} {
			if r, g, _, _ := shown.At(at.X, at.Y).RGBA(); r>>8 < 170 || g>>8 > 70 {
				t.Errorf("%v: something else is at %v", wh, at)
			}
		}
	}
}
