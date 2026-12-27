package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"math/rand"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// A character as the rig tool makes them, made up here: a skeleton with that tool's names, its arms out, a skin of tubes
// round the limbs, and the movements it's looked at in.

type aBone struct {
	name, parent string
	at           vec3
}

func walkerBones() []aBone {
	bones := []aBone{{"root", "", vec3{}}, {"pelvis", "root", vec3{0, .95, 0}}, {"spine_01", "pelvis", vec3{0, 1.05, 0}}, {"spine_02", "spine_01", vec3{0, 1.2, 0}},
		{"spine_03", "spine_02", vec3{0, 1.35, 0}}, {"neck_01", "spine_03", vec3{0, 1.5, 0}}, {"Head", "neck_01", vec3{0, 1.6, 0}}}
	for side, s := range map[string]float64{"_l": 1, "_r": -1} {
		bones = append(bones, aBone{"clavicle" + side, "spine_03", vec3{.04 * s, 1.45, 0}}, aBone{"upperarm" + side, "clavicle" + side, vec3{.18 * s, 1.42, 0}},
			aBone{"lowerarm" + side, "upperarm" + side, vec3{.45 * s, 1.42, 0}}, aBone{"hand" + side, "lowerarm" + side, vec3{.7 * s, 1.42, 0}},
			aBone{"index_01" + side, "hand" + side, vec3{.8 * s, 1.42, 0}},
			aBone{"thigh" + side, "pelvis", vec3{.1 * s, .92, 0}}, aBone{"calf" + side, "thigh" + side, vec3{.1 * s, .5, 0}},
			aBone{"foot" + side, "calf" + side, vec3{.1 * s, .1, 0}}, aBone{"ball" + side, "foot" + side, vec3{.1 * s, .03, .13}})
	}
	return bones
}

type walkerIs struct {
	follow func(p vec3) string       // the bone a corner follows ("": the nearest ones, as it should)
	base   bool                      // it stands on a plinth, which follows its feet
	named  func(bone string) string  // other names for its bones
	still  bool                      // it has no movements
	change func(doc map[string]any)  // the file's JSON before it's written
	bin    func(name string, at int) // told where each part of the file lies
}

func walker(t *testing.T, is walkerIs) []byte {
	t.Helper()
	bones := walkerBones()
	slices.SortStableFunc(bones[7:], func(a, b aBone) int { return strings.Compare(a.name[len(a.name)-1:], b.name[len(b.name)-1:]) }) // (a map's order isn't one)
	index := map[string]int{}
	for i, b := range bones {
		index[b.name] = i
	}
	var points []vec3
	var order []uint32
	tube := func(from, to vec3, r float64) { // rings of eight, two centimetres apart
		d := sub3(to, from)
		long := math.Sqrt(dot3(d, d))
		x := cross3(d, vec3{.3, .5, .8})
		l := math.Sqrt(dot3(x, x))
		x = vec3{x[0] / l, x[1] / l, x[2] / l}
		y := cross3(d, x)
		y = vec3{y[0] / long, y[1] / long, y[2] / long}
		n := int(long / .02)
		start := uint32(len(points))
		for i := range n + 1 {
			f := float64(i) / float64(n)
			for k := range 8 {
				c, s := math.Cos(float64(k)*math.Pi/4), math.Sin(float64(k)*math.Pi/4)
				var p vec3
				for a := range 3 {
					p[a] = from[a] + f*d[a] + r*(c*x[a]+s*y[a])
				}
				points = append(points, p)
				if i > 0 {
					a, b := start+uint32(8*(i-1)+k), start+uint32(8*(i-1)+(k+1)%8)
					order = append(order, a, b, a+8, b, b+8, a+8)
				}
			}
		}
	}
	tube(vec3{0, .9, 0}, vec3{0, 1.5, 0}, .13)
	tube(vec3{0, 1.5, 0}, vec3{0, 1.8, 0}, .09)
	for _, s := range []float64{1, -1} {
		tube(vec3{.12 * s, 1.42, 0}, vec3{.85 * s, 1.42, 0}, .04)
		tube(vec3{.1 * s, .9, 0}, vec3{.1 * s, .06, 0}, .06)
		tube(vec3{.1 * s, .04, -.05}, vec3{.1 * s, .04, .2}, .035)
	}
	if is.base {
		start := uint32(len(points))
		for i := range 18 {
			for k := range 12 {
				points = append(points, vec3{-.255 + .03*float64(i), 0, -.15 + .03*float64(k)})
				if i > 0 && k > 0 {
					a := start + uint32(12*i+k)
					order = append(order, a, a-1, a-12, a-1, a-13, a-12)
				}
			}
		}
	}
	var bin bytes.Buffer
	var views, accessors []any
	add := func(v any, count, comp int, typ string, name string) int {
		if is.bin != nil {
			is.bin(name, bin.Len())
		}
		start := bin.Len()
		binary.Write(&bin, binary.LittleEndian, v)
		views = append(views, map[string]any{"buffer": 0, "byteOffset": start, "byteLength": bin.Len() - start})
		for bin.Len()%4 != 0 {
			bin.WriteByte(0)
		}
		accessors = append(accessors, map[string]any{"bufferView": len(views) - 1, "componentType": comp, "count": count, "type": typ})
		return len(accessors) - 1
	}
	var pos, weights []float32
	var joints []uint8
	for _, p := range points {
		type near struct {
			bone int
			d    float64
		}
		var all []near
		for i, b := range bones[1:] {
			d := math.Inf(1)
			for _, c := range bones {
				if c.parent == b.name {
					d = min(d, toBone(p, b.at, c.at))
				}
			}
			if math.IsInf(d, 1) {
				d = howFar(p, b.at)
			}
			if p[1] < .06 && !strings.HasPrefix(b.name, "foot") && !strings.HasPrefix(b.name, "ball") { // what's at the floor follows the feet
				d += 1
			}
			all = append(all, near{i + 1, d})
		}
		slices.SortStableFunc(all, func(a, b near) int { return int(math.Copysign(1, a.d-b.d)) })
		var w [4]float64
		sum := 0.0
		for k := range 4 {
			w[k] = math.Pow(all[k].d+.01, -8)
			sum += w[k]
		}
		if is.follow != nil {
			if b := is.follow(p); b != "" {
				all[0].bone, w, sum = index[b], [4]float64{1}, 1
			}
		}
		for k := range 4 {
			joints, weights = append(joints, uint8(all[k].bone)), append(weights, float32(w[k]/sum))
		}
		pos = append(pos, float32(p[0]), float32(p[1]), float32(p[2]))
	}
	attributes := map[string]int{"POSITION": add(pos, len(points), 5126, "VEC3", "points"), "JOINTS_0": add(joints, len(points), 5121, "VEC4", "joints"),
		"WEIGHTS_0": add(weights, len(points), 5126, "VEC4", "weights")}
	idx := add(order, len(order), 5125, "SCALAR", "order")
	var inverse []float32
	var nodes, js []any
	for i, b := range bones {
		inverse = append(inverse, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, float32(-b.at[0]), float32(-b.at[1]), float32(-b.at[2]), 1)
		at, kids := b.at, []int{}
		if b.parent != "" {
			at = sub3(b.at, bones[index[b.parent]].at)
		}
		for k, c := range bones {
			if c.parent == b.name {
				kids = append(kids, k)
			}
		}
		name := b.name
		if is.named != nil {
			name = is.named(name)
		}
		n := map[string]any{"name": name, "translation": at}
		if len(kids) > 0 {
			n["children"] = kids
		}
		nodes, js = append(nodes, n), append(js, i)
	}
	skin := add(inverse, len(bones), 5126, "MAT4", "inverse")
	nodes = append(nodes, map[string]any{"name": "body", "mesh": 0, "skin": 0})
	doc := map[string]any{"asset": map[string]any{"version": "2.0"}, "scene": 0, "scenes": []any{map[string]any{"nodes": []int{0, len(bones)}}},
		"nodes": nodes, "skins": []any{map[string]any{"joints": js, "inverseBindMatrices": skin}},
		"meshes": []any{map[string]any{"primitives": []any{map[string]any{"attributes": attributes, "indices": idx}}}}}
	if !is.still {
		turn := func(axis vec3, degrees float64) []float32 {
			s, c := math.Sincos(degrees * math.Pi / 360)
			return []float32{float32(s * axis[0]), float32(s * axis[1]), float32(s * axis[2]), float32(c)}
		}
		x, y, z := vec3{1, 0, 0}, vec3{0, 1, 0}, vec3{0, 0, 1}
		var clips []any
		for _, clip := range []struct {
			name  string
			turns map[string][]float32
		}{
			{"Walk", map[string][]float32{"thigh_l": turn(x, -25), "thigh_r": turn(x, 25), "calf_r": turn(x, 15), "upperarm_l": turn(z, -70), "upperarm_r": turn(z, 70)}},
			{"Interact", map[string][]float32{"upperarm_r": turn(y, 60), "lowerarm_r": turn(y, 30), "upperarm_l": turn(z, -70)}},
			{"PistolAim", map[string][]float32{"upperarm_l": turn(y, -80), "upperarm_r": turn(y, 80)}},
		} {
			times := add([]float32{0, .4, 1}, 3, 5126, "SCALAR", "times")
			var channels, samplers []any
			for _, b := range bones {
				if q := clip.turns[b.name]; q != nil {
					samplers = append(samplers, map[string]any{"input": times, "output": add(slices.Concat([]float32{0, 0, 0, 1}, q, q), 3, 5126, "VEC4", "turns")})
					channels = append(channels, map[string]any{"sampler": len(samplers) - 1, "target": map[string]any{"node": index[b.name], "path": "rotation"}})
				}
			}
			clips = append(clips, map[string]any{"name": clip.name, "channels": channels, "samplers": samplers})
		}
		doc["animations"] = clips
	}
	doc["bufferViews"], doc["accessors"], doc["buffers"] = views, accessors, []any{map[string]any{"byteLength": bin.Len()}}
	if is.change != nil {
		is.change(doc)
	}
	return glbWith(t, doc, bin.Bytes())
}

func glbWith(t *testing.T, doc map[string]any, bin []byte) []byte {
	t.Helper()
	j, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for len(j)%4 != 0 {
		j = append(j, ' ')
	}
	var out bytes.Buffer
	out.WriteString("glTF")
	binary.Write(&out, binary.LittleEndian, []uint32{2, uint32(28 + len(j) + len(bin)), uint32(len(j))})
	out.WriteString("JSON")
	out.Write(j)
	binary.Write(&out, binary.LittleEndian, uint32(len(bin)))
	out.WriteString("BIN\x00")
	out.Write(bin)
	return out.Bytes()
}

const again = " Made again, it usually comes right."

// What each fault does, in the words Chimera says it with: a hand that follows the thigh, as where an arm hung against the
// body in the drawing; an upper arm half of which stays behind; a statue's plinth.
var (
	handOnThigh = walkerIs{follow: func(p vec3) string {
		if p[0] < -.72 {
			return "thigh_r"
		}
		return ""
	}}
	armLeftBehind = walkerIs{follow: func(p vec3) string {
		if p[0] > .16 && p[0] < .3 && p[1] > 1.3 {
			return "clavicle_l"
		}
		return ""
	}}
	handOnThighSays   = "Its rig is off: skin at its right hand follows its right thigh, which pulls it out of shape as it moves." + again
	armLeftBehindSays = "Its rig is off: as it moves, the skin is pulled apart at its left upper arm and its chest." + again
)

func TestASkinThatFollowsTheWrongBonesIsTold(t *testing.T) {
	both := func(p vec3) string {
		if x := math.Abs(p[0]); x > .16 && x < .3 && p[1] > 1.3 {
			return map[bool]string{true: "clavicle_l", false: "clavicle_r"}[p[0] > 0]
		}
		return ""
	}
	other := func(b string) string { return "mixamorig:" + strings.ReplaceAll(b, "_", "") }
	for name, c := range map[string]struct {
		is   walkerIs
		says string
	}{
		"a sound one":                                      {walkerIs{}, ""},
		"a hand on the thigh's bone":                       {handOnThigh, handOnThighSays},
		"which needs no movement to be told":               {walkerIs{follow: handOnThigh.follow, still: true}, handOnThighSays},
		"an upper arm left behind":                         {armLeftBehind, armLeftBehindSays},
		"which only a movement shows":                      {walkerIs{follow: armLeftBehind.follow, still: true}, ""},
		"a plinth":                                         {walkerIs{base: true}, "What it stands on is part of its skin, so it bends with every step. Ask for it without a base."},
		"another tool's skeleton, whose names say nothing": {walkerIs{follow: handOnThigh.follow, named: other}, ""},
		"a patch of a leg that follows the root": {walkerIs{follow: func(p vec3) string {
			if p[0] > .02 && p[0] < .2 && p[1] > .55 && p[1] < .7 {
				return "root"
			}
			return ""
		}}, ""},
		"both arms": {walkerIs{follow: both}, "Its rig is off: as it moves, the skin is pulled apart at both its upper arms and its chest." + again},
	} {
		if got := rigTrouble(walker(t, c.is)); got != c.says {
			t.Errorf("%s: %q, want %q", name, got, c.says)
		}
	}
}

func TestWhatIsntAReadableRigSaysNothing(t *testing.T) {
	good := walker(t, handOnThigh)
	if rigTrouble(good) == "" {
		t.Fatal("the one these are made from has to say something")
	}
	for name, glb := range map[string][]byte{"nothing": nil, "words": []byte("glTF and then some more words here"), "half a file": good[:len(good)/2],
		"no skeleton": boxGLB(t, 8, false), "a picture": propPicture(t)} {
		if got := rigTrouble(glb); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	// A bone that hangs from itself, and joints that aren't there, must not hold anything up.
	for name, change := range map[string]func(map[string]any){
		"a ring of bones": func(d map[string]any) { d["nodes"].([]any)[3].(map[string]any)["children"] = []int{1} },
		"a joint too many": func(d map[string]any) {
			d["skins"].([]any)[0].(map[string]any)["joints"] = []int{0, 1, 2, 999}
		},
		"a huge step between its corners": func(d map[string]any) {
			d["bufferViews"].([]any)[0].(map[string]any)["byteStride"] = 1 << 62
		},
		"no triangles": func(d map[string]any) { d["meshes"].([]any)[0].(map[string]any)["primitives"] = []any{} },
		"one bone":     func(d map[string]any) { d["skins"].([]any)[0].(map[string]any)["joints"] = []int{1} },
		"clips without keys, or without a joint to move": func(d map[string]any) {
			for i, c := range d["animations"].([]any) {
				c.(map[string]any)[[]string{"samplers", "channels"}[i%2]] = []any{}
			}
			d["skins"].([]any)[0].(map[string]any)["joints"] = []int{0, 1, 2}
		},
		"no bone at all": func(d map[string]any) { d["skins"].([]any)[0].(map[string]any)["joints"] = []int{} },
	} {
		glb := walker(t, walkerIs{follow: handOnThigh.follow, change: change})
		if got := rigTrouble(glb); got != "" {
			t.Errorf("%s: %q", name, got)
		}
		readRig(glb) // nothing catches what goes wrong here
		if m, ok := readDrawn(glb); ok && strings.Contains(name, "step") {
			t.Errorf("%s: read all the same, %d corners", name, len(m.points))
		}
	}
}

// Files come from other computers too: whatever is wrong in one, looking it over ends, and soon.
func TestNoOddModelStopsTheChecks(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	began := time.Now()
	for _, whole := range [][]byte{walker(t, walkerIs{}), chair(t)} {
		n := 20 + int(binary.LittleEndian.Uint32(whole[12:]))
		for i := range 160 {
			b := slices.Clone(whole)
			for range 1 + rng.Intn(6) {
				if i%2 == 0 { // a digit of its description
					if at := 20 + rng.Intn(n-20); b[at] >= '0' && b[at] <= '9' {
						b[at] = byte('0' + rng.Intn(10))
					}
				} else { // its numbers: some become no number at all, or a huge one
					at := n + 8 + rng.Intn((len(b)-n-8)/4)*4
					binary.LittleEndian.PutUint32(b[at:], []uint32{0x7fc00000, 0x7f800000, 0xff800000, 0x7f7fffff, rng.Uint32()}[rng.Intn(5)])
				}
			}
			rigTrouble(b)
			if m, ok := readDrawn(b); ok && i%8 < 2 {
				m.hasUp()
				m.waysSheet([]int{0, 1, 2, 3, 4, 5})
				if i%32 < 2 {
					standsRight(t.Context(), b, propPicture(t), nil)
				}
			}
			turnedGLB(b, 1+i%5)
		}
	}
	if took := time.Since(began); took > 90*time.Second {
		t.Errorf("it took %s", took)
	}
}

// Whatever goes wrong with a file all the same, it ends there.
func TestAFileThatCantBeLookedOverEndsNothing(t *testing.T) {
	did := func() (out []byte, note string) {
		out = []byte("as it was")
		defer unharmed("a test")
		var none []string
		return []byte(none[len(note)]), "not reached"
	}
	if out, note := did(); string(out) != "as it was" || note != "" {
		t.Errorf("%s, %q", out, note)
	}
	glb := chair(t)
	if out, note := standsRight(t.Context(), glb, nil, func(context.Context, []byte) (int, bool) { panic("a test") }); !bytes.Equal(out, glb) || note != "" {
		t.Errorf("a look that went wrong: %d bytes, %q", len(out), note)
	}
	if worstParts(map[string]int{"": 3, "left shin": 2}) != "some of its parts" {
		t.Error("nothing above the hips is torn, and it's named")
	}
}

func TestARigsFindingsGoWithTheToolsOwnWarnings(t *testing.T) {
	off, fine := walker(t, handOnThigh), walker(t, walkerIs{})
	for _, c := range []struct {
		summary string
		glb     []byte
		want    string
	}{
		{"Rigged the knight.", off, "Rigged the knight. Warning: " + handOnThighSays},
		{"Rigged. Warning: its feet were guessed.", off, "Rigged. Warning: its feet were guessed. " + handOnThighSays},
		{"Rigged. Warning: its feet were guessed.", fine, "Rigged. Warning: its feet were guessed."},
		{"Rigged.", nil, "Rigged."}, {"", off, "Warning: " + handOnThighSays},
	} {
		if got := rigSays(c.summary, c.glb); got != c.want {
			t.Errorf("%q: %q", c.summary, got)
		}
	}
}

func TestThePageShowsWhatsOffWithAModel(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_model_notes_test.js").CombinedOutput(); err != nil {
		t.Errorf("%s", out)
	}
}
