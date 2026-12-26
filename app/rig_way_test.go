package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// A standing figure lies about as near the rig's template from behind as from the front. By that alone a knight with a
// long skirt was rigged the wrong way round, by 0.4 mm, and walked backwards in every clip (Dec 25 2026). His toes say
// which way he faces, and a model whose feet say nothing stays the way its picture shows it.
func TestTheRigFacesAFigureForward(t *testing.T) {
	blender := testBlender(t)
	head, err := filepath.Abs(filepath.Join("builtin-heads", "rig-transfer"))
	if err != nil {
		t.Fatal(err)
	}
	out := runBlender(t, blender, t.TempDir(), `import json, math, sys
sys.dont_write_bytecode = True
head = sys.argv[sys.argv.index("--") + 1]
sys.path.insert(0, head)
import bpy
import numpy as np
import rig as R

got = {}
for name, tried, ahead in (
        ("the knight", {0: 30.4, 90: 53.7, 180: 30.0, 270: 54.1}, 1),
        ("a watchman", {0: 21.9, 90: 58.8, 180: 35.6, 270: 57.7}, 1),
        ("the knight, given from behind", {0: 30.0, 90: 54.1, 180: 30.4, 270: 53.7}, -1),
        ("a robe down to the ground", {0: 30.4, 90: 53.7, 180: 30.0, 270: 54.1}, 0),
        ("a robe given from behind", {0: 35.6, 90: 57.7, 180: 21.9, 270: 58.8}, 0),
        ("a train that looks like toes", {0: 25.0, 90: 53.7, 180: 30.0, 270: 54.1}, -1),
        ("nearer from behind, but with its toes to the front", {0: 35.6, 90: 57.7, 180: 21.9, 270: 58.8}, 1),
        ("given from its left", {0: 53.7, 90: 30.4, 180: 54.1, 270: 30.0}, 1),
        ("given from its right", {0: 53.7, 90: 30.0, 180: 54.1, 270: 30.4}, -1),
        ("a robe given from its right", {0: 53.7, 90: 30.4, 180: 54.1, 270: 30.0}, 0)):
    got[name] = R.way_round(tried, lambda yaw: ahead)

bpy.ops.wm.read_factory_settings(use_empty=True)
tmpl = head + "/templates/open-male"
meta = json.load(open(tmpl + "/template.json"))
with bpy.data.libraries.load(tmpl + "/template.blend", link=False) as (src, dst):
    dst.objects = src.objects
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
bpy.context.view_layer.update()
rig = next(o for o in bpy.context.scene.objects if o.type == "ARMATURE")
source = R.Source(rig)
body = source.rest.astype(np.float32)
lo, height = body.min(0), float(np.ptp(body[:, 2]))


def turned(p, degrees):
    a = math.radians(degrees)
    return p @ np.array([[math.cos(a), math.sin(a), 0], [-math.sin(a), math.cos(a), 0], [0, 0, 1]], dtype=np.float32)


def feet(front, back):
    """Two shins and two feet that reach so far, of a figure 1 m tall."""
    shins = [(s * 0.1, y, z) for s in (-1, 1) for y in np.linspace(-0.02, 0.02, 9) for z in (0.12, 0.15, 0.18)]
    return np.array(shins + [(s * 0.1, y, 0.0) for s in (-1, 1) for y in np.linspace(-front, back, 60)] + [(0, 0, 1.0)], dtype=np.float32)


got["toes"] = [R.toes(turned(body, d)) for d in (0, 90, 180, 270)]
got["toes and heels"] = [R.toes(feet(*r)) for r in ((0.13, 0.04), (0.04, 0.13), (0.12, 0.25), (0.085, 0.06), (0.06, 0.02))]
ring = np.array([[0.3 * math.cos(a), 0.3 * math.sin(a), lo[2] + 0.02 * k] for a in np.linspace(0, 6.28, 400) for k in range(20)], dtype=np.float32)
got["toes under a robe"] = R.toes(np.concatenate([body, ring]))



def placed(p, degrees):
    me = bpy.data.meshes.new("given")
    me.from_pydata([tuple(q) for q in turned(p, degrees)], [], source.tris)
    ob = bpy.data.objects.new("given", me)
    bpy.context.scene.collection.objects.link(ob)
    return R.place(ob, source, meta, tuple(meta["silhouette"]), (1024, 1024))["yaw"]


# For real: the template's own body, and one turned round to look back from the knees up, which lies nearer from behind.
got["placed"] = [placed(body, d) for d in (0, 90, 180, 270)]
back = body.copy()
up = back[:, 2] > lo[2] + 0.25 * height
back[up, 1] = back[up, 1].min() + back[up, 1].max() - back[up, 1]
got["placed by its toes"] = [placed(back, d) for d in (0, 90, 270)]
print("WAYS " + json.dumps(got))
`, head)
	i := strings.Index(out, "WAYS ")
	var got map[string]any
	if i < 0 || json.Unmarshal([]byte(strings.SplitN(out[i+5:], "\n", 2)[0]), &got) != nil {
		t.Fatalf("no answer:\n%s", tail(out, 2000))
	}
	for name, want := range map[string]string{
		"the knight": "0", "a watchman": "0", "the knight, given from behind": "180", "a robe down to the ground": "0", "a robe given from behind": "180",
		"a train that looks like toes": "0", "nearer from behind, but with its toes to the front": "0",
		"given from its left": "90", "given from its right": "270", "a robe given from its right": "270",
		"toes": "[1,0,-1,0]", "toes and heels": "[1,-1,0,0,0]", "toes under a robe": "0", "placed": "[0,270,180,90]", "placed by its toes": "[0,270,90]",
	} {
		if b, _ := json.Marshal(got[name]); string(b) != want {
			t.Errorf("%s: %s, want %s", name, b, want)
		}
	}
}
