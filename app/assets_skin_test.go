package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

// changedGLB is a GLB with its document changed, and its buffer too when asked.
func changedGLB(t *testing.T, glb []byte, doc func(map[string]any), bin func([]byte)) []byte {
	t.Helper()
	n := int(binary.LittleEndian.Uint32(glb[12:]))
	var d map[string]any
	if err := json.Unmarshal(glb[20:20+n], &d); err != nil {
		t.Fatal(err)
	}
	b := bytes.Clone(glb[20+n+8:])
	if doc != nil {
		doc(d)
	}
	if bin != nil {
		bin(b)
	}
	out, err := writeGLB(d, b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// twoSides are a GLB's materials: whether each is drawn from both sides.
func twoSides(t *testing.T, glb []byte) (out []bool) {
	t.Helper()
	if int(binary.LittleEndian.Uint32(glb[8:])) != len(glb) {
		t.Fatalf("it says it's %d bytes long, and is %d", binary.LittleEndian.Uint32(glb[8:]), len(glb))
	}
	var d skinDoc
	if n := int(binary.LittleEndian.Uint32(glb[12:])); n%4 != 0 || json.Unmarshal(glb[20:20+n], &d) != nil {
		t.Fatal("its document can't be read")
	}
	for _, m := range d.Materials {
		out = append(out, m.DoubleSided)
	}
	return out
}

func mats(d map[string]any) []any         { return d["materials"].([]any) }
func mat(d map[string]any) map[string]any { return mats(d)[0].(map[string]any) }
func primOf(d map[string]any, mesh int) map[string]any {
	return d["meshes"].([]any)[mesh].(map[string]any)["primitives"].([]any)[0].(map[string]any)
}
func both(d map[string]any) { mat(d)["doubleSided"] = true }

// twoSided is a box as the 3D tools make things: a closed skin that's marked to be drawn from both sides.
func twoSided(t *testing.T) []byte { return changedGLB(t, boxGLB(t, 8, false), both, nil) }

// A model that's closed all round is drawn from outside; one with an open edge, or that can be seen through, stays as it is.
func TestAClosedSkinIsDrawnFromOutside(t *testing.T) {
	box := twoSided(t)
	n := int(binary.LittleEndian.Uint32(box[12:]))
	var d skinDoc
	json.Unmarshal(box[20:20+n], &d)
	corners := d.BufferViews[*d.Accessors[3].BufferView].ByteOffset // of its triangles
	swap := func(b []byte) {                                        // every triangle the other way round
		for i := range 12 {
			at := corners + 6*i
			b[at], b[at+1], b[at+2], b[at+3] = b[at+2], b[at+3], b[at], b[at+1]
		}
	}
	accessor := func(d map[string]any, i int) map[string]any { return d["accessors"].([]any)[i].(map[string]any) }
	second := func(d map[string]any, change func(p map[string]any)) { // another mesh made of the same corners
		p := map[string]any{}
		for k, v := range primOf(d, 0) {
			p[k] = v
		}
		change(p)
		d["meshes"] = append(d["meshes"].([]any), map[string]any{"primitives": []any{p}})
	}
	lid := func(d map[string]any) float64 { // the box without its last side, as an accessor of its own
		a := map[string]any{}
		for k, v := range accessor(d, 3) {
			a[k] = v
		}
		a["count"] = 30
		d["accessors"] = append(d["accessors"].([]any), a)
		return float64(len(d["accessors"].([]any)) - 1)
	}
	for _, c := range []struct {
		name string
		doc  func(d map[string]any)
		bin  func(b []byte)
		want []bool
	}{
		{"a box", nil, nil, []bool{false}},
		{"solid, and said so", func(d map[string]any) { mat(d)["alphaMode"] = "OPAQUE" }, nil, []bool{false}},
		{"cut out", func(d map[string]any) { mat(d)["alphaMode"] = "MASK" }, nil, []bool{true}},
		{"glass", func(d map[string]any) { mat(d)["alphaMode"] = "BLEND" }, nil, []bool{true}},
		{"without its lid", func(d map[string]any) { accessor(d, 3)["count"] = 30 }, nil, []bool{true}},
		{"inside out", nil, swap, []bool{true}},
		{"one side turned over", nil, func(b []byte) { b[corners], b[corners+2] = b[corners+2], b[corners] }, []bool{true}},
		{"in lines", func(d map[string]any) { primOf(d, 0)["mode"] = 1 }, nil, []bool{true}},
		{"packed in a way that isn't read here", func(d map[string]any) {
			primOf(d, 0)["extensions"] = map[string]any{"KHR_draco_mesh_compression": map[string]any{}}
		}, nil, []bool{true}},
		{"its corners packed", func(d map[string]any) {
			d["bufferViews"].([]any)[0].(map[string]any)["extensions"] = map[string]any{"EXT_meshopt_compression": map[string]any{}}
		}, nil, []bool{true}},
		{"its corners given in part", func(d map[string]any) { accessor(d, 0)["sparse"] = map[string]any{"count": 1} }, nil, []bool{true}},
		{"its corners in whole numbers", func(d map[string]any) { accessor(d, 0)["componentType"] = 5122 }, nil, []bool{true}},
		{"its corners past the end", func(d map[string]any) { accessor(d, 0)["count"] = 1 << 40 }, nil, []bool{true}},
		{"a corner there isn't", nil, func(b []byte) { b[corners] = 200 }, []bool{true}},
		{"a material on two things, one of them open", func(d map[string]any) {
			second(d, func(p map[string]any) { p["indices"] = lid(d) })
		}, nil, []bool{true}},
		{"a material each, one of them open", func(d map[string]any) {
			d["materials"] = append(mats(d), map[string]any{"doubleSided": true})
			second(d, func(p map[string]any) { p["indices"], p["material"] = lid(d), 1 })
		}, nil, []bool{false, true}},
		{"a material nothing wears", func(d map[string]any) { delete(primOf(d, 0), "material") }, nil, []bool{true}},
	} {
		in := changedGLB(t, box, c.doc, c.bin)
		out := oneSided(in)
		got := twoSides(t, out)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: drawn from both sides %v, want %v", c.name, got, c.want)
		}
		if changed := slices.Contains(c.want, false); changed == bytes.Equal(in, out) {
			t.Errorf("%s: changed: %v", c.name, !changed)
		}
	}

	// Nothing else about it changes, and what's done already stays.
	out := oneSided(box)
	var was, is map[string]any
	m := int(binary.LittleEndian.Uint32(out[12:]))
	json.Unmarshal(box[20:20+n], &was)
	json.Unmarshal(out[20:20+m], &is)
	delete(mat(was), "doubleSided")
	if string(jsonOf(was)) != string(jsonOf(is)) || !bytes.Equal(box[20+n:], out[20+m:]) {
		t.Error("more than its sides changed")
	}
	if !bytes.Equal(oneSided(out), out) {
		t.Error("a second time changed it again")
	}
}

func jsonOf(v any) []byte { b, _ := json.Marshal(v); return b }

// roundGLB is a ball of some 4,000 triangles, marked to be drawn from both sides, with some of its triangles gone. Its
// corners lie among other values, and its triangles are counted in four bytes each.
func roundGLB(t *testing.T, gone int) []byte {
	t.Helper()
	const rings, round = 32, 64
	var bin bytes.Buffer
	at := func(i, k int) int { return i*(round+1) + k }
	for i := range rings + 1 {
		for k := range round + 1 {
			a, b := math.Pi*float64(i)/rings, 2*math.Pi*float64(k%round)/round
			s := math.Sin(a)
			if i == rings {
				s = 0
			}
			binary.Write(&bin, binary.LittleEndian, []float32{float32(s * math.Cos(b)), float32(math.Cos(a)), float32(-s * math.Sin(b)), 7, 7})
		}
	}
	corners := bin.Len()
	var idx []uint32
	for i := range rings {
		for k := range round {
			a, b, c, d := uint32(at(i, k)), uint32(at(i+1, k)), uint32(at(i+1, k+1)), uint32(at(i, k+1))
			idx = append(idx, a, b, c, a, c, d)
		}
	}
	middle := len(idx) / 2 / 3 * 3
	idx = append(idx[:middle:middle], idx[middle+3*gone:]...)
	binary.Write(&bin, binary.LittleEndian, idx)
	b, err := writeGLB(map[string]any{
		"asset": map[string]any{"version": "2.0"}, "materials": []any{map[string]any{"doubleSided": true}},
		"meshes":      []any{map[string]any{"primitives": []any{map[string]any{"attributes": map[string]int{"POSITION": 0}, "indices": 1, "material": 0}}}},
		"bufferViews": []any{map[string]int{"buffer": 0, "byteLength": corners, "byteStride": 20}, map[string]int{"buffer": 0, "byteOffset": corners, "byteLength": 4 * len(idx)}},
		"accessors": []any{map[string]any{"bufferView": 0, "componentType": 5126, "count": (rings + 1) * (round + 1), "type": "VEC3"},
			map[string]any{"bufferView": 1, "componentType": 5125, "count": len(idx), "type": "SCALAR"}},
		"buffers": []any{map[string]int{"byteLength": bin.Len()}}}, bin.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A triangle that thinning lost doesn't open a skin of thousands; a real hole does.
func TestASkinMayLackATriangle(t *testing.T) {
	for gone, both := range map[int]bool{0: false, 1: false, 2: false, 24: true, 200: true} {
		if got := twoSides(t, oneSided(roundGLB(t, gone))); got[0] != both {
			t.Errorf("%d triangles gone: drawn from both sides %v, want %v", gone, got[0], both)
		}
	}
}

// Whatever comes, nothing breaks: files cut off anywhere, and ones with bytes changed.
func TestATornModelStaysAsItIs(t *testing.T) {
	box := twoSided(t)
	for i := range box {
		if cut := box[:i]; !bytes.Equal(oneSided(cut), cut) {
			t.Fatalf("cut off after %d bytes, it was changed", i)
		}
	}
	for _, b := range [][]byte{nil, []byte("glTF"), []byte("a text, not a model, and longer than its head would be")} {
		if !bytes.Equal(oneSided(b), b) {
			t.Fatalf("%q was changed", b)
		}
	}
	r := rand.New(rand.NewSource(1))
	n := 20 + int(binary.LittleEndian.Uint32(box[12:]))
	for end, i := time.Now().Add(2*time.Second), 0; i < 4000 && time.Now().Before(end); i++ {
		b := bytes.Clone(box)
		for range 1 + r.Intn(3) {
			b[r.Intn(n)] = byte('0' + r.Intn(10)) // mostly in its document, where a number stands for a place
		}
		oneSided(b)
	}
}

// Everything that hands a model on goes through it: what's made for a game, what comes off the shelf, a tool's answer in a
// chat.
func TestModelsReachAGameDrawnFromOutside(t *testing.T) {
	box := twoSided(t)
	f := &fakeComputers{png: propPicture(t), glb: box}
	run := &assetRun{run: f.run, pose: f.png, makers: []assetMaker{{Name: "Studio", Image: "pic", Draw: "pic", Mesh: "mesh", Rig: "rig"}},
		finish: func(_ context.Context, mesh, _ []byte, _ finishJob, _ func(string)) ([]byte, finishFacts, error) {
			return mesh, finishFacts{Size: [3]float64{1, 1, 1}, Triangles: 12, Outline: .9}, nil
		}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	made := run.Make(ctx, []assetAsk{{Name: "keeper", Kind: kindCharacter, Look: "a keeper", Size: 1.8}, {Name: "crate", Kind: kindObject, Look: "a crate", Size: 1}})
	for _, j := range made {
		if j.err != nil || twoSides(t, j.made.Data)[0] {
			t.Errorf("%s, made: %v, drawn from both sides: %v", j.made.Name, j.err, j.err == nil && twoSides(t, j.made.Data)[0])
		}
	}
	s := newShelf(t.TempDir())
	it, err := s.Add(assetMade{assetAsk: assetAsk{Name: "chest", Kind: kindObject, Look: "a chest", Size: 1}, Data: box, MIME: "model/gltf-binary"})
	if err != nil {
		t.Fatal(err)
	}
	if m, err := offShelf(assetAsk{Name: "chest", Shelf: it.ID}, it, box, nil); err != nil || twoSides(t, m.Data)[0] {
		t.Errorf("off the shelf: %v, %v", err, twoSides(t, m.Data))
	}

	if runtime.GOOS != "darwin" || findPython() == "" || !canSandbox() {
		t.Skip("the rest runs a stand-in Head in macOS's sandbox")
	}
	a, _ := engineApp(t, nil)
	standInHead(t, a.dataDir, "meshes", `{"chimera_plugin":1,"id":"meshes","name":"Meshes","version":"1","summary":"a 3D model of a crate","task_kinds":["mesh-generation"],`+
		`"produces":["model/gltf-binary"],"optional_input":true,"entry":"run.py","interpreter":"python3"}`, "crate.glb", box)
	a.tools.scan()
	sess := a.sessions.New()
	if err := a.sessions.Save(sess); err != nil {
		t.Fatal(err)
	}
	gen := &generation{id: "g1", sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	picked := &pluginChoice{PluginCandidate: PluginCandidate{ID: "meshes", Name: "Meshes", Produces: []string{"model/gltf-binary"}}}
	ev := a.runPluginChat(ctx, gen, chatReq{}, "a crate", nil, nil, picked)
	replay, _ := gen.Subscribe()
	i := slices.IndexFunc(replay, func(e genEvent) bool { return e.Type == "file" })
	if ev.Type == "error" || i < 0 {
		t.Fatalf("the tool's answer: %+v, %d events", ev, len(replay))
	}
	if b, err := os.ReadFile(a.sessions.FilePath(sess.ID, replay[i].File.ID)); err != nil || twoSides(t, b)[0] {
		t.Errorf("in a chat: %v, drawn from both sides", err)
	}
}
