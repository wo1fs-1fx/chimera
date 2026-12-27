package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"math"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// paintedHill is a GLB of n by n fields of ground, painted smoothly from one end to the other. Its skin is cut into small
// pieces that lie anywhere on the texture, as a tool's own packing leaves them; upside down turns the texture over.
func paintedHill(t *testing.T, n int, upsideDown bool) []byte {
	t.Helper()
	return hill(t, n, upsideDown, 0, "")
}

// hill is the same with a grain of so much in its paint, which has faces side by side differ either way; a Mac's tool
// marks its files, others say who they are or nothing.
func hill(t *testing.T, n int, upsideDown bool, grain float64, by string) []byte {
	t.Helper()
	const piece, side = 4, 512 // fields a side in a piece, and points of the texture
	across := (n + piece - 1) / piece
	cell := side / across
	r := rand.New(rand.NewSource(5))
	place := r.Perm(across * across)
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	var pos, uv []float32
	var idx []uint32
	for py := range across {
		for px := range across {
			at := place[py*across+px]
			ox, oy := at%across*cell, at/across*cell
			for y := range cell {
				for x := range cell {
					wx, wy := (float64(px)+float64(x)/float64(cell))/float64(across), (float64(py)+float64(y)/float64(cell))/float64(across)
					g := func(v float64) uint8 { return uint8(min(max(v+grain*(r.Float64()-0.5), 0), 255)) }
					img.SetNRGBA(ox+x, oy+y, color.NRGBA{g(30 + 200*wx), g(40 + 180*wy), g(120 + 100*math.Sin(6*wx+4*wy)), 255})
				}
			}
			base := uint32(len(pos) / 3)
			for y := range piece + 1 {
				for x := range piece + 1 {
					wx, wy := float64(px*piece+x), float64(py*piece+y)
					pos = append(pos, float32(wx), float32(math.Sin(wx/3)+math.Cos(wy/4)), float32(wy))
					v := (float64(oy) + 1 + float64(y)/piece*float64(cell-2)) / side
					if upsideDown {
						v = 1 - v
					}
					uv = append(uv, float32((float64(ox)+1+float64(x)/piece*float64(cell-2))/side), float32(v))
				}
			}
			for y := range uint32(piece) {
				for x := range uint32(piece) {
					a := base + y*(piece+1) + x
					idx = append(idx, a, a+piece+1, a+1, a+1, a+piece+1, a+piece+2)
				}
			}
		}
	}
	var bin bytes.Buffer
	var views, accessors []map[string]any
	add := func(data any, count int, kind string, component int) {
		from := bin.Len()
		binary.Write(&bin, binary.LittleEndian, data)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": from, "byteLength": bin.Len() - from})
		if count > 0 {
			accessors = append(accessors, map[string]any{"bufferView": len(views) - 1, "count": count, "type": kind, "componentType": component})
		}
	}
	add(pos, len(pos)/3, "VEC3", 5126)
	add(uv, len(uv)/2, "VEC2", 5126)
	add(idx, len(idx), "SCALAR", 5125)
	accessors[1]["min"], accessors[1]["max"] = []float32{0.1, 0.2}, []float32{0.8, 0.7}
	pic := encodedPNG(t, img)
	for len(pic)%4 != 0 {
		pic = append(pic, 0)
	}
	add(pic, 0, "", 0)
	js, err := json.Marshal(map[string]any{"asset": map[string]any{"version": "2.0", "generator": by}, "buffers": []any{map[string]any{"byteLength": bin.Len()}}, "bufferViews": views, "accessors": accessors,
		"images": []any{map[string]any{"bufferView": 3, "mimeType": "image/png"}}, "textures": []any{map[string]any{"source": 0}},
		"materials": []any{map[string]any{"name": "PBR_Material", "pbrMetallicRoughness": map[string]any{"baseColorTexture": map[string]any{"index": 0}}}},
		"meshes":    []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0, "TEXCOORD_0": 1}, "indices": 2, "material": 0}}}},
		"nodes":     []any{map[string]any{"mesh": 0}}, "scenes": []any{map[string]any{"nodes": []int{0}}}})
	if err != nil {
		t.Fatal(err)
	}
	for len(js)%4 != 0 {
		js = append(js, ' ')
	}
	var out bytes.Buffer
	out.WriteString("glTF")
	binary.Write(&out, binary.LittleEndian, []uint32{2, uint32(28 + len(js) + bin.Len()), uint32(len(js))})
	out.WriteString("JSON")
	out.Write(js)
	binary.Write(&out, binary.LittleEndian, uint32(bin.Len()))
	out.WriteString("BIN\x00")
	out.Write(bin.Bytes())
	return out.Bytes()
}

// textureAt reads where on its texture a GLB's corners lie.
func textureAt(t *testing.T, glb []byte) [][2]float32 {
	t.Helper()
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	var d skinDoc
	if err := json.Unmarshal(glb[20:20+n], &d); err != nil {
		t.Fatal(err)
	}
	uv, ok := d.places(d.Meshes[0].Primitives[0].Attributes["TEXCOORD_0"], glb[20+n+8:])
	if !ok {
		t.Fatal("no places")
	}
	return uv
}

// Dec 26 2026: what had been taken for a poor 3D painter since October had its textures upside down.
func TestATextureThatsUpsideDownIsTurned(t *testing.T) {
	right, wrong := paintedHill(t, 32, false), paintedHill(t, 32, true)
	if !bytes.Equal(paintUpright(right), right) {
		t.Fatal("one that lies right was turned over")
	}
	got := paintUpright(wrong)
	if bytes.Equal(got, wrong) {
		t.Fatal("one that's upside down was left so")
	}
	a, b := textureAt(t, got), textureAt(t, right)
	for i := range a {
		if math.Abs(float64(a[i][0]-b[i][0])) > 1e-6 || math.Abs(float64(a[i][1]-b[i][1])) > 1e-6 {
			t.Fatalf("corner %d lies at %v and not at %v", i, a[i], b[i])
		}
	}
	if int(binary.LittleEndian.Uint32(got[8:])) != len(got) || strings.Contains(string(got[20:20+int(binary.LittleEndian.Uint32(got[12:]))]), `"min"`) {
		t.Error("the file's own length, or its range of those places, is wrong now")
	}
	if !bytes.Equal(paintUpright(got), got) {
		t.Error("and it's turned over again")
	}
	// too few faces to tell by: a plant is two pictures crossed
	if few := paintedHill(t, 8, true); !bytes.Equal(paintUpright(few), few) {
		t.Error("a model of 128 faces was judged")
	}
	for _, b := range [][]byte{nil, []byte("glTF"), []byte("no model at all, only words, a few of them"), right[:200], slices.Concat(right[:20], []byte("{"), right[21:])} {
		if !bytes.Equal(paintUpright(b), b) {
			t.Errorf("%.12q… was changed", b)
		}
	}
}

// Where faces side by side differ much either way, one that fits only a little better turned over stays as it is, unless
// the file comes from the tool that turns them all.
func TestPaintThatHardlyTellsIsTurnedOnlyForTheMacsTool(t *testing.T) {
	const mac = "https://github.com/mikedh/trimesh"
	for _, c := range []struct {
		upsideDown bool
		by         string
		turned     bool
	}{{false, "", false}, {false, mac, false}, {true, "", false}, {true, "Khronos glTF Blender I/O v5.2.2", false}, {true, mac, true}} {
		in := hill(t, 32, c.upsideDown, 230, c.by)
		if got := paintUpright(in); bytes.Equal(got, in) == c.turned {
			t.Errorf("upside down %v, by %q: turned %v", c.upsideDown, c.by, !c.turned)
		}
	}
}

// Whatever way a model comes in, its paint is turned over: from a tool in a chat, and from one that makes a game's things.
func TestAModelsPaintIsTurnedWhereverItComesIn(t *testing.T) {
	wrong, right := paintedHill(t, 32, true), paintedHill(t, 32, false)
	same := func(got []byte) bool { return textureAt(t, got)[7] == textureAt(t, right)[7] }
	for _, paints := range []bool{true, false} {
		f := &fakeComputers{png: propPicture(t), glb: wrong}
		var given []byte
		run := &assetRun{run: f.run, makers: []assetMaker{{Name: "Studio", Image: "pic"}, {Device: "fx2", Name: "FX2", Mesh: "mesh", Paints: paints}},
			finish: func(_ context.Context, mesh, _ []byte, _ finishJob, _ func(string)) ([]byte, finishFacts, error) {
				given = mesh
				return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 12, Outline: .9}, nil
			}}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		made := run.Make(ctx, []assetAsk{{Name: "hill", Kind: kindObject, Look: "a hill", Size: 1}})
		cancel()
		if len(made) != 1 || made[0].err != nil || same(given) != paints {
			t.Errorf("made for a game, with its own paint %v: %v, the right way up %v", paints, made[0].err, same(given))
		}
	}
	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("the rest runs a stand-in Head in macOS's sandbox")
	}
	a, _ := engineApp(t, nil)
	standInHead(t, a.dataDir, "hills", `{"chimera_plugin":1,"id":"hills","name":"Hills","version":"1","summary":"a 3D model of a hill","task_kinds":["mesh-generation"],`+
		`"produces":["model/gltf-binary"],"optional_input":true,"entry":"run.py","interpreter":"python3"}`, "hill.glb", wrong)
	a.tools.scan()
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ev := a.runPluginChat(ctx, gen, chatReq{}, "a hill", nil, nil, &pluginChoice{PluginCandidate: PluginCandidate{ID: "hills", Name: "Hills", Produces: []string{"model/gltf-binary"}}})
	replay, _ := gen.Subscribe()
	i := slices.IndexFunc(replay, func(e genEvent) bool { return e.Type == "file" })
	if ev.Type == "error" || i < 0 {
		t.Fatalf("the tool's answer: %+v, %d events", ev, len(replay))
	}
	if b, err := os.ReadFile(a.sessions.FilePath(sess.ID, replay[i].File.ID)); err != nil || !same(b) {
		t.Errorf("in a chat: %v, upside down", err)
	}
}

// A tool whose paint had been left out of games for that now has its models keep it.
func TestAMacsOwnPaintCounts(t *testing.T) {
	head := PluginInfo{ID: "hunyuan3d-mac", Have: true, TaskKinds: []string{"mesh-generation"}, Produces: []string{"model/gltf-binary"}, Accepts: []string{"image/png"}, Caps: []string{"mesh-gen", "image-to-3d"}}
	var plain, paints assetMaker
	plain.add([]PluginInfo{head})
	head.Caps = append(head.Caps, "pbr-texture")
	paints.add([]PluginInfo{head})
	if plain.Paints || !paints.Paints || paints.Mesh != "hunyuan3d-mac" {
		t.Errorf("%+v / %+v", plain, paints)
	}
}
