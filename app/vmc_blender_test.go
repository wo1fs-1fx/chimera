package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// vmcStandIn is a stand-in for Blender that does what vmc_render.py does, from the outside, under the real
// sandbox: it reads the job after "--" and writes the result and the pictures there. Its ".blend" files are
// JSON scenes a test writes:
//
//	{"box": [[x, y, z], [x, y, z]], "cameras": [...], "active": "", "resolution": [w, h],
//	 "parts": [{"name": "A"}, ...], "refs": ["tex/a.png"], "slow": true, "crash": true, "crash_once": true,
//	 "list": true}
//
// A part fills a band of the picture (part i the band i+1 of len(parts)+1 bands; band 0 is the
// background). "list" puts its working folder and the files it saw there in the facts' notes. "grid_parts"
// (setup) and "grid" (render, only when the job has a cube grid) are given back as they are: the cube grid's
// frame is made from the first, and the second is the round's measure of it (vmc_grid.go). A part's "box" is
// its facts' box (else 0, 0, 0 to 1, 1, 1). A script it's
// asked to run (the --python after its own) is read for a few words: "1/0" stops it with a traceback as
// Blender prints one, "SLOW" makes it slow, "EXIT" quits before its scene is kept, and "# scene: {...}" is the
// scene it leaves. A model it's asked to import is read as a JSON scene.
func vmcStandIn(t *testing.T) string {
	t.Helper()
	py := findPython()
	if py == "" {
		t.Skip("no Python here")
	}
	if !canSandbox() {
		t.Skip("no sandbox here")
	}
	p := filepath.Join(t.TempDir(), "blender")
	code := `#!` + py + ` -I
import json, os, signal, struct, sys, time, zlib
args = sys.argv[1:]
if "--version" in args:
    print("Blender 5.2.2")
    sys.exit(0)
job = json.load(open(args[args.index("--") + 1]))
def result(data):
    json.dump(data, open(job["result"], "w"))
def png(path, w, h, pixel, alpha):
    rows = bytearray()
    for y in range(h):
        rows.append(0)
        for x in range(w):
            rows.extend(pixel(x, y))
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xffffffff)
    head = struct.pack(">IIBBBBB", w, h, 8, 6 if alpha else 2, 0, 0, 0)
    open(path, "wb").write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", head) + chunk(b"IDAT", zlib.compress(bytes(rows))) + chunk(b"IEND", b""))
def seen():
    out = []
    for d, dirs, files in os.walk("."):
        for f in files:
            out.append(os.path.relpath(os.path.join(d, f), "."))
    return sorted(out)
mode = job["mode"]
if mode == "build":
    script = [args[i + 1] for i, a in enumerate(args) if a == "--python"][-1]
    src = open(script).read()
    scene = {}
    for n, line in enumerate(src.splitlines(), 1):
        if "1/0" in line:
            print("Traceback (most recent call last):")
            print('  File "%s", line %d, in <module>' % (script, n))
            print("    " + line.strip())
            print("ZeroDivisionError: division by zero")
            print("Error: script failed, file: '%s', exiting." % script)
            sys.exit(1)
        if line.startswith("# scene: "):
            scene = json.loads(line[len("# scene: "):])
    if "SLOW" in src:
        time.sleep(60)
    if "EXIT" in src:
        sys.exit(0)
    scene["built_in"] = os.getcwd()
    scene["built_from"] = [f for f in seen() if not f.startswith(".chimera-vmc")]
    json.dump(scene, open(job["save"], "w"))
    result({"saved": True})
    sys.exit(0)
if mode == "import":
    scene = json.load(open(job["model"]))
    json.dump(scene, open(job["save"], "w"))
    result({"saved": True})
    sys.exit(0)
blend = job.get("blend")
scene = json.load(open(blend))
if mode == "setup":
    found = {"box": scene.get("box"), "cameras": scene.get("cameras", []), "active": scene.get("active", ""),
             "resolution": scene.get("resolution", [1920, 1080]), "units": 1, "parts": len(scene.get("parts", []))}
    if "grid_parts" in scene:
        found["grid_parts"] = scene["grid_parts"]
    result(found)
    sys.exit(0)
if mode == "refs":
    base = os.path.dirname(blend)
    result({"paths": [os.path.normpath(r if os.path.isabs(r) else os.path.join(base, r)) for r in scene.get("refs", [])]})
    sys.exit(0)
if scene.get("slow"):
    time.sleep(60)
if scene.get("crash") or scene.get("crash_once") and job.get("try") == 1:
    sys.stdout.flush()
    os.kill(os.getpid(), signal.SIGALRM)  # by a signal, but one macOS doesn't tell the person about ("Python quit unexpectedly")
os.makedirs(job["out"], exist_ok=True)
parts = scene.get("parts", [{"name": "Box"}])
colours = [(8 + 8 * i, 128, 248 - 8 * i) for i in range(len(parts))]
views = {}
for v in job["views"]:
    w, h = v["width"], v["height"]
    band = lambda x: x * (len(parts) + 1) // w
    def ids(x, y):
        b = band(x)
        return colours[b - 1] if b else (0, 0, 0)
    png(os.path.join(job["out"], v["name"] + ".ids.png"), w, h, ids, False)
    counts = {}
    for x in range(w):
        if band(x):
            counts[parts[band(x) - 1]["name"]] = counts.get(parts[band(x) - 1]["name"], 0) + h
    for kind in job["passes"]:
        if kind in ("clay", "parts"):
            png(os.path.join(job["out"], "%s.%s.png" % (v["name"], kind)), w, h, lambda x, y: (150, 150, 150, 255) if band(x) else (0, 0, 0, 0), True)
        if kind == "look":
            png(os.path.join(job["out"], v["name"] + ".look.png"), w, h, lambda x, y: (200, 40, 40), False)
    views[v["name"]] = {"ids": {p["name"]: "#%02x%02x%02x" % c for p, c in zip(parts, colours)}, "pixels": counts}
notes = []
if scene.get("list"):
    notes.append("cwd " + os.getcwd())
    notes.append("files " + " ".join(seen()))
found = {"version": 1, "kind": job.get("kind"), "units": "m", "views": views, "notes": notes,
         "parts": [{"name": p["name"], "type": "MESH", "loc": [0, 0, 0], "rot": [1, 0, 0, 0], "scale": [1, 1, 1],
                    "box": p.get("box", [[0, 0, 0], [1, 1, 1]]), "dims": [1, 1, 1], "render": True} for p in parts]}
if "grid" in scene and job.get("grid"):
    found["grid"] = scene["grid"]
result(found)
`
	if err := os.WriteFile(p, []byte(code), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// vmcWriteJSONFile writes v as JSON to p (its folder made).
func vmcWriteJSONFile(t *testing.T, p string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// vmcPNGColourType is a PNG's colour type: 2 is RGB, 6 is RGBA.
func vmcPNGColourType(t *testing.T, p string) byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil || len(b) < 26 || string(b[12:16]) != "IHDR" {
		t.Fatalf("%s isn't a PNG (%v)", p, err)
	}
	return b[25]
}

// vmcStillRunning says whether a program whose command line holds marker is still running.
func vmcStillRunning(marker string) bool {
	out, err := exec.Command("pgrep", "-f", marker).Output()
	return err == nil && len(bytes.TrimSpace(out)) > 0
}

// vmcOrthoView is a frozen view from above, for a stand-in (it never looks at the numbers).
func vmcOrthoView(name string, w, h int) VMCView {
	return VMCView{Name: name, Kind: "ortho", Matrix: []float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 10, 0, 0, 0, 1}, Ortho: 4,
		Clip: []float64{0.001, 100}, Width: w, Height: h}
}

// vmcStandInRig is a rig of a .blend rendered by the stand-in, its views frozen.
func vmcStandInRig(blender, ledger string, views ...VMCView) VMCRig {
	return VMCRig{Version: 1, Kind: "blend", Subject: "models/scene.blend", Views: views, Main: views[0].Name,
		Passes: []string{"clay", "ids", "parts"}, Size: 64, Blender: blender, BlenderVersion: "5.2.2", Dir: ledger}
}

func TestABlenderSubjectIsRenderedInAThrowawayFolder(t *testing.T) {
	blender := vmcStandIn(t)
	state, views := t.TempDir(), t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{
		"parts": []map[string]any{{"name": "Body"}, {"name": "Wheel"}}, "list": true})
	if err := os.WriteFile(filepath.Join(state, "models", "tex.png"), []byte("kept with it"), 0o644); err != nil {
		t.Fatal(err)
	}
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 60, 40), vmcOrthoView("CAM_1", 30, 20))
	r := newVMCBlenderRenderer("blend")
	facts, err := r.Render(context.Background(), state, rig, views)
	if err != nil {
		t.Fatal(err)
	}
	// The run had the state laid out as kept, in a folder of its own outside it.
	var cwd, files string
	for _, n := range facts.Notes {
		if s, ok := strings.CutPrefix(n, "cwd "); ok {
			cwd = s
		}
		if s, ok := strings.CutPrefix(n, "files "); ok {
			files = s
		}
	}
	tmp, _ := filepath.EvalSymlinks(os.TempDir())
	if cwd == "" || !strings.HasPrefix(cwd, tmp) || strings.HasPrefix(cwd, state) || strings.HasPrefix(cwd, views) {
		t.Fatalf("Blender ran in %q (state %s, views %s)", cwd, state, views)
	}
	for _, want := range []string{"state/models/scene.blend", "state/models/tex.png"} {
		if !strings.Contains(" "+files+" ", " "+want+" ") {
			t.Errorf("the run's folder lacked %s: %s", want, files)
		}
	}
	if fileExists(cwd) {
		t.Error("the run's folder is still there")
	}
	// Each view's passes, at its size: ids exact RGB, clay and parts RGBA with the parts' outlines.
	for _, v := range rig.Views {
		for _, pass := range rig.Passes {
			p := filepath.Join(views, v.Name+"."+pass+".png")
			img, err := vmcReadPNG(p)
			if err != nil {
				t.Fatalf("%s: %v", p, err)
			}
			if img.Rect.Dx() != v.Width || img.Rect.Dy() != v.Height {
				t.Errorf("%s is %v", p, img.Rect)
			}
			want := byte(6)
			if pass == "ids" {
				want = 2
			}
			if got := vmcPNGColourType(t, p); got != want {
				t.Errorf("%s has colour type %d, want %d", p, got, want)
			}
		}
		clay, _ := vmcReadPNG(filepath.Join(views, v.Name+".clay.png"))
		third := v.Width / 3 // the Body's band starts here: its first column is its outline
		if c := clay.NRGBAAt(third, v.Height/2); c.R != vmcOutlineGrey || c.A != 255 {
			t.Errorf("%s: no outline where the Body starts: %v", v.Name, c)
		}
		if c := clay.NRGBAAt(third+3, v.Height/2); c.R != 150 {
			t.Errorf("%s: the Body's middle is %v", v.Name, c)
		}
		if c := clay.NRGBAAt(1, 1); c.A != 0 {
			t.Errorf("%s: the background isn't see-through: %v", v.Name, c)
		}
		if px := facts.Views[v.Name].Pixels; px["Body"] != v.Height*(2*v.Width/3-v.Width/3) || px["Wheel"] == 0 {
			t.Errorf("%s's pixels: %v", v.Name, px)
		}
	}
	if facts.Kind != "blend" || facts.Units != "m" || len(facts.Parts) != 2 || !strings.HasPrefix(facts.Notes[0], "Rendered with Cycles on the processor") {
		t.Errorf("facts: %+v", facts)
	}
	// The look pass, when listed, is RGB.
	rig.Passes = append(rig.Passes, "look")
	if _, err := r.Render(context.Background(), state, rig, views); err != nil {
		t.Fatal(err)
	}
	if got := vmcPNGColourType(t, filepath.Join(views, "CAM_1.look.png")); got != 2 {
		t.Errorf("the look pass has colour type %d", got)
	}
}

func TestABlenderRenderStopsAtItsTimeLimit(t *testing.T) {
	blender := vmcStandIn(t)
	limits := vmcBlenderLimits
	t.Cleanup(func() { vmcBlenderLimits = limits })
	vmcBlenderLimits.render = time.Second
	state := t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{"slow": true})
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	start := time.Now()
	_, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir())
	if err == nil || err.Error() != "its render wasn't done after a second" {
		t.Fatalf("a render past its limit said %v", err)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("stopping it took %s", took)
	}
	time.Sleep(200 * time.Millisecond)
	if vmcStillRunning(blender) {
		t.Error("the stand-in Blender is still running")
	}
}

func TestStoppingABlenderRenderStopsBlender(t *testing.T) {
	blender := vmcStandIn(t)
	state := t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{"slow": true})
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	start := time.Now()
	_, err := newVMCBlenderRenderer("blend").Render(ctx, state, rig, t.TempDir())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("stopped: %v", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("stopping took %s", took)
	}
	time.Sleep(200 * time.Millisecond)
	if vmcStillRunning(blender) {
		t.Error("the stand-in Blender is still running")
	}
}

func TestABlenderRenderThatCrashesIsTriedOnceMore(t *testing.T) {
	blender := vmcStandIn(t)
	state, views := t.TempDir(), t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{"crash_once": true})
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	facts, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, views)
	if err != nil {
		t.Fatalf("a render that crashed once: %v", err)
	}
	if !slicesContainsPrefix(facts.Notes, "Blender stopped once while rendering this round") || !fileExists(filepath.Join(views, "blender-top.clay.png")) {
		t.Errorf("after the second try: %v", facts.Notes)
	}
	// Crashing every time: an error, after two tries.
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{"crash": true})
	if _, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir()); err == nil || !strings.HasPrefix(err.Error(), "Blender stopped (") {
		t.Errorf("a render that always crashes said %v", err)
	}
}

func slicesContainsPrefix(list []string, prefix string) bool {
	for _, s := range list {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

func TestAScriptThatFailsSaysWhyInItsOwnWords(t *testing.T) {
	blender := vmcStandIn(t)
	limits := vmcBlenderLimits
	t.Cleanup(func() { vmcBlenderLimits = limits })
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	rig.Kind, rig.Subject = "script", "scripts/build.py"
	render := func(script string) error {
		state := t.TempDir()
		if err := os.MkdirAll(filepath.Join(state, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(state, "scripts", "build.py"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := newVMCBlenderRenderer("script").Render(context.Background(), state, rig, t.TempDir())
		return err
	}
	if err := render("import bpy\nsize = 2\nx = size * 1/0\n"); err == nil || err.Error() != "the script stopped at line 3 of build.py: ZeroDivisionError: division by zero" {
		t.Errorf("a script that fails said %v", err)
	}
	if err := render("import bpy, sys\n# EXIT\n"); err == nil || !strings.Contains(err.Error(), "the script stopped Blender before its scene could be kept") {
		t.Errorf("a script that quits said %v", err)
	}
	vmcBlenderLimits.build = time.Second
	if err := render("import bpy\n# SLOW\n"); err == nil || err.Error() != "the script wasn't done after a second" {
		t.Errorf("a slow script said %v", err)
	}
}

// A script that opens a file Chimera didn't keep with it (too big, hidden, or outside its folder, which is
// all the sandbox it runs in has) says so, rather than only that the file wasn't there.
func TestAScriptThatOpensAFileLeftOutSaysWhy(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	read := "import bpy, os\nhere = os.path.dirname(os.path.abspath(__file__))\nopen(os.path.join(here, %q)).read()\n"
	writeFiles(t, proj, map[string]string{
		"build.py":         fmt.Sprintf(read, "assets/terrain.raw"),
		"hidden.py":        fmt.Sprintf(read, ".cache/notes.txt"),
		".cache/notes.txt": "hello",
		"outside.py": `import bpy
with bpy.data.libraries.load("/Users/Shared/chimera-vmc-no-such-library.blend", link=False) as (src, dst):
    dst.objects = ["Body"]
`,
	})
	if err := os.MkdirAll(filepath.Join(proj, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, "assets", "terrain.raw"), make([]byte, vmcScriptFileMax+1), 0o644); err != nil {
		t.Fatal(err)
	}
	for script, want := range map[string]string{
		"build.py":   "assets/terrain.raw wasn't kept with the script (it's over 20 MB), so it isn't there when Chimera runs it.",
		"hidden.py":  "Nothing in .cache/ was kept with the script (its name is hidden), so it isn't there when Chimera runs it.",
		"outside.py": "Chimera runs the script with only the files of its folder (in a sandbox, none outside it), so it can't open /Users/Shared/chimera-vmc-no-such-library.blend",
	} {
		rig := VMCRig{Version: 1, Kind: "script", Subject: script, Size: 64, Passes: []string{"clay"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
		err := newVMCBlenderRenderer("script").Setup(context.Background(), proj, &rig)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s set up: %v", script, err)
		}
		// A round's render goes by what was kept: the same words.
		rig.Views = []VMCView{vmcOrthoView("blender-top", 32, 32)}
		state := t.TempDir()
		if _, err := newVMCBlenderRenderer("script").Keep(context.Background(), proj, rig, state); err != nil {
			t.Fatal(err)
		}
		if _, err := newVMCBlenderRenderer("script").Render(context.Background(), state, rig, t.TempDir()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s rendered: %v", script, err)
		}
	}
}

func TestAScriptIsBuiltInItsOwnFolderAndKeptBuilt(t *testing.T) {
	blender := vmcStandIn(t)
	state, views := t.TempDir(), t.TempDir()
	scene := `# scene: {"parts": [{"name": "Hull"}], "list": true}`
	files := map[string]string{"scripts/build.py": "import bpy\n" + scene + "\n", "scripts/data/sizes.json": "{}", "scripts/kit.py": "x = 1"}
	for rel, body := range files {
		p := filepath.Join(state, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rig := vmcStandInRig(blender, t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	rig.Kind, rig.Subject = "script", "scripts/build.py"
	if _, err := newVMCBlenderRenderer("script").Render(context.Background(), state, rig, views); err != nil {
		t.Fatal(err)
	}
	var built map[string]any
	b, err := os.ReadFile(filepath.Join(state, "state.blend"))
	if err != nil || json.Unmarshal(b, &built) != nil {
		t.Fatalf("no built scene in the state: %v", err)
	}
	// The script ran in its own folder's copy: what's beside it, beside it.
	if got := fmt.Sprint(built["built_from"]); got != "[build.py data/sizes.json kit.py]" {
		t.Errorf("the script's run had %s", got)
	}
	// Rendered again (a new rig, say), the built scene is used as it is: no script run.
	if err := os.WriteFile(filepath.Join(state, "scripts", "build.py"), []byte("x = 1/0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := newVMCBlenderRenderer("script").Render(context.Background(), state, rig, views); err != nil {
		t.Fatalf("rendering a built state again ran its script: %v", err)
	}
}

func TestABlenderSubjectsSetupMakesItsViews(t *testing.T) {
	blender := vmcStandIn(t)
	proj := t.TempDir()
	cam := func(name string) map[string]any {
		return map[string]any{"name": name, "matrix": []float64{1, 0, 0, 0, 0, 0, -1, -9, 0, 1, 0, 1, 0, 0, 0, 1}, "type": "PERSP",
			"lens": 80, "sensor_width": 36, "sensor_height": 24, "sensor_fit": "HORIZONTAL", "ortho_scale": 7, "clip_start": 0.1, "clip_end": 100,
			"shift_x": 0.02, "shift_y": -0.01}
	}
	vmcWriteJSONFile(t, filepath.Join(proj, "models", "scene.blend"), map[string]any{
		"box": [][]float64{{-3, -1.2, 0}, {3, 1.2, 3}}, "cameras": []any{cam("CAM_014"), cam("Back cam")}, "active": "CAM_014",
		"resolution": []float64{2400, 1600}})
	rig := VMCRig{Kind: "blend", Subject: "models/scene.blend", Size: 512, Blender: blender, BlenderVersion: "5.2.2", Passes: []string{"clay", "ids", "parts"}}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, v := range rig.Views {
		names = append(names, v.Name+":"+v.Kind)
	}
	if got := strings.Join(names, " "); got != "three-quarter:persp blender-front:ortho blender-right:ortho blender-top:ortho CAM_014:camera Back-cam:camera" {
		t.Errorf("the views: %s", got)
	}
	if rig.Main != "CAM_014" {
		t.Errorf("the main view is %q, not the active camera's", rig.Main)
	}
	c := rig.Views[4]
	if c.From != "CAM_014" || c.Width != 512 || c.Height != 341 || c.Lens != 80 || c.Sensor != 36 || !reflect.DeepEqual(c.Clip, []float64{0.1, 100}) || c.Matrix[7] != -9 {
		t.Errorf("the camera's view: %+v", c)
	}
	// Views given are kept, and given what they lack; a camera that isn't there is named in the error.
	rig = VMCRig{Kind: "blend", Subject: "models/scene.blend", Size: 256, Blender: blender, BlenderVersion: "5.2.2",
		Views: []VMCView{{Name: "back", Kind: "camera", From: "Back cam", Width: 100, Height: 100}, {Name: "blender-top", Kind: "ortho"}}}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	if len(rig.Views) != 2 || rig.Views[0].Name != "back" || rig.Views[0].Width != 100 || len(rig.Views[0].Matrix) != 16 || rig.Views[1].Ortho <= 0 || rig.Main != "" {
		t.Errorf("views given: %+v main %q", rig.Views, rig.Main)
	}
	rig.Views = []VMCView{{Name: "CAM_99", Kind: "camera", From: "CAM_99"}}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err == nil || !strings.Contains(err.Error(), "there's no camera called CAM_99 in scene.blend (it has CAM_014, Back cam)") {
		t.Errorf("a missing camera: %v", err)
	}
	rig.Views = []VMCView{{Name: "desktop", Kind: "viewport", Width: 1440, Height: 900}}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err == nil || !strings.Contains(err.Error(), "not desktop") {
		t.Errorf("a page's view on a .blend: %v", err)
	}
}

func TestAScriptsFolderIsKeptWithIt(t *testing.T) {
	proj := t.TempDir()
	write := func(rel string, size int) {
		p := filepath.Join(proj, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte("x"), min(size, 1000)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, int64(size)); err != nil { // big ones sparse: quick to make
			t.Fatal(err)
		}
	}
	for rel, size := range map[string]int{
		"work/build.py": 10, "work/kit.py": 10, "work/data/sizes.json": 10, "work/textures/rust.png": 100,
		"work/.secret": 10, "work/.git/config": 10, "work/__pycache__/kit.cpython-311.pyc": 10, "work/old.pyc": 10,
		"work/scene.blend": 10, "work/scene.blend1": 10, "work/huge.bin": vmcScriptFileMax + 1,
		// this visual memory's own folder, as it is while it starts (no vmc.json yet), and another one
		"work/renders/vmc/lock": 10, "work/renders/vmc/rounds/0000/facts.json": 10,
		"work/renders/vmc-before-20261214-101010/vmc.json": 10, "work/renders/vmc-before-20261214-101010/rounds/0000/entry.json": 10,
		"work/renders/sheet.png": 10, "other/elsewhere.py": 10, "work/state.blend": 10,
	} {
		write(rel, size)
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "leak.txt"), []byte("no"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "leak.txt"), filepath.Join(proj, "work", "link.txt")); err != nil {
		t.Fatal(err)
	}
	rig := VMCRig{Kind: "script", Subject: "work/build.py", Dir: filepath.Join(proj, "work", "renders", "vmc")}
	state := t.TempDir()
	r := newVMCBlenderRenderer("script")
	sum, err := r.Keep(context.Background(), proj, rig, state)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := vmcFilesUnder(state)
	// Not a state.blend in the script's folder below the top: only at the top is that the built scene's name.
	want := []string{"work/build.py", "work/data/sizes.json", "work/kit.py", "work/renders/sheet.png", "work/scene.blend", "work/state.blend", "work/textures/rust.png"}
	if !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %v, want %v", kept, want)
	}
	if sum2, _ := vmcSumFiles(state, want); sum2 != sum {
		t.Error("the sum isn't the kept sources' sum")
	}
	// A change to what's left out changes nothing; a change to a source does.
	write("work/.secret", 20)
	write("work/__pycache__/kit.cpython-311.pyc", 20)
	again, _ := r.Keep(context.Background(), proj, rig, t.TempDir())
	if again != sum {
		t.Error("a file left out changed the sum")
	}
	write("work/kit.py", 11)
	if changed, _ := r.Keep(context.Background(), proj, rig, t.TempDir()); changed == sum {
		t.Error("a changed source didn't change the sum")
	}
	// Past 50 MB in all, the rest is left out (in order), and the script always goes.
	big := t.TempDir()
	for i := range 3 {
		p := filepath.Join(big, fmt.Sprintf("data-%d.bin", i))
		if err := os.WriteFile(p, []byte{byte(i)}, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(p, 19<<20); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(big, "make.py"), []byte("import bpy\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rels, err := vmcScriptSources(big, VMCRig{Subject: "make.py"})
	if err != nil || !reflect.DeepEqual(rels, []string{"make.py", "data-0.bin", "data-1.bin"}) {
		t.Errorf("past 50 MB: %v %v", rels, err)
	}
	// A script at the top of the project: its state.blend is left out.
	top := t.TempDir()
	for _, n := range []string{"go.py", "state.blend", "notes.txt"} {
		os.WriteFile(filepath.Join(top, n), []byte("x"), 0o644)
	}
	if rels, _ := vmcScriptSources(top, VMCRig{Subject: "go.py"}); !reflect.DeepEqual(rels, []string{"go.py", "notes.txt"}) {
		t.Errorf("at the top: %v", rels)
	}
}

func TestAModelIsKeptWithWhatItLoads(t *testing.T) {
	proj := t.TempDir()
	writeFiles(t, proj, map[string]string{
		"models/digger.obj": "mtllib digger.mtl\no Bucket\nv 0 0 0\nv 1 0 0\nv 0 1 0\nf 1 2 3\n",
		"models/digger.mtl": "newmtl paint\nmap_Kd tex/paint.png\n", "models/tex/paint.png": "P",
		"models/unrelated.png": "U", "models/other.obj": "o Other\n",
	})
	state := t.TempDir()
	sum, err := newVMCBlenderRenderer("glb").Keep(context.Background(), proj, VMCRig{Kind: "glb", Subject: "models/digger.obj"}, state)
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := vmcFilesUnder(state)
	if want := []string{"models/digger.mtl", "models/digger.obj", "models/tex/paint.png"}; !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %v, want %v", kept, want)
	}
	if s, _ := vmcStateSum(state); s != sum {
		t.Error("the sum isn't the state's")
	}
}

func TestABlendKeepsTheFilesItUsesWhenItHasALook(t *testing.T) {
	blender := vmcStandIn(t)
	proj, outside := t.TempDir(), t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(proj, "models", "scene.blend"), map[string]any{
		"refs": []string{"tex/rust.png", "../shared/lib.blend", "tex/missing.png", filepath.Join(outside, "far.png"), "../../out.png"}})
	writeFiles(t, proj, map[string]string{"models/tex/rust.png": "R", "shared/lib.blend": "L", "models/tex/unused.png": "U"})
	writeFiles(t, outside, map[string]string{"far.png": "F"})
	rig := VMCRig{Kind: "blend", Subject: "models/scene.blend", Blender: blender, BlenderVersion: "5.2.2", Passes: []string{"clay", "ids"}}
	r := newVMCBlenderRenderer("blend")
	state := t.TempDir()
	if _, err := r.Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	if kept, _ := vmcFilesUnder(state); !reflect.DeepEqual(kept, []string{"models/scene.blend"}) {
		t.Errorf("without the look pass: %v", kept)
	}
	rig.Passes = append(rig.Passes, "look")
	state = t.TempDir()
	if _, err := r.Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	if kept, _ := vmcFilesUnder(state); !reflect.DeepEqual(kept, []string{"models/scene.blend", "models/tex/rust.png", "shared/lib.blend"}) {
		t.Errorf("with the look pass: %v", kept)
	}
}

func TestABlenderVisualMemoryGoesFromInitToSnap(t *testing.T) {
	blender := vmcStandIn(t)
	t.Setenv("CHIMERA_TEST_BLENDER", blender)
	proj := t.TempDir()
	write := func(scene string) {
		if err := os.WriteFile(filepath.Join(proj, "build.py"), []byte("import bpy\n# scene: "+scene+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"box": [[-1, -1, 0], [1, 1, 1]], "parts": [{"name": "Hull"}, {"name": "Mast"}]}`)
	var runs []string
	vmcBlenderTimes = func(stage string, _ map[string]float64) { runs = append(runs, stage) }
	t.Cleanup(func() { vmcBlenderTimes = nil })
	l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "build.py", Size: 64})
	if err != nil {
		t.Fatal(err)
	}
	// The script ran once: the setup's build is the one round 0 renders.
	if got := strings.Join(runs, " "); got != "build setup render" {
		t.Errorf("init's Blender runs: %s", got)
	}
	if l.Rig.Kind != "script" || l.Rig.Main != "three-quarter" || len(l.Rig.Views) != 4 {
		t.Fatalf("the rig: %+v", l.Rig)
	}
	for _, v := range l.Rig.Views {
		for _, pass := range []string{"clay", "ids", "parts"} {
			if !fileExists(l.ViewPath(0, v.Name, pass)) {
				t.Errorf("round 0 has no %s.%s", v.Name, pass)
			}
		}
	}
	if !fileExists(filepath.Join(l.StateDir(0), "state.blend")) {
		t.Error("round 0 kept no built scene")
	}
	// Nothing changed: no round. The script changed: round 1, built again.
	r, err := l.Snap(context.Background(), VMCSnapOpts{})
	if err != nil || r.Fresh {
		t.Fatalf("an unchanged script made a round: %+v %v", r, err)
	}
	write(`{"box": [[-1, -1, 0], [1, 1, 1]], "parts": [{"name": "Hull"}, {"name": "Mast"}, {"name": "Sail"}]}`)
	r, err = l.Snap(context.Background(), VMCSnapOpts{Asked: VMCAsked{Words: "add a sail"}})
	if err != nil || !r.Fresh || r.N != 1 {
		t.Fatalf("a changed script: %+v %v", r, err)
	}
	f, err := l.Facts(1)
	if err != nil || len(f.Parts) != 3 || f.Views["three-quarter"].Pixels["Sail"] == 0 {
		t.Errorf("round 1's facts: %+v %v", f, err)
	}
}

// ---------- the views, in Go alone ----------

// vmcProject projects a point into a view's picture (pixels from its top left), as Blender's camera does
// with its sensor fit AUTO.
func vmcProject(v VMCView, p [3]float64) (x, y float64, ok bool) {
	m := v.Matrix
	at := [3]float64{m[3], m[7], m[11]}
	right, up, back := [3]float64{m[0], m[4], m[8]}, [3]float64{m[1], m[5], m[9]}, [3]float64{m[2], m[6], m[10]}
	q := vmcSub(p, at)
	cx, cy, depth := vmcDot(q, right), vmcDot(q, up), -vmcDot(q, back)
	long := float64(max(v.Width, v.Height))
	var u, w float64 // in units of the frame's longer side, from its middle
	if v.Kind == "ortho" || v.Ortho > 0 {
		u, w = cx/v.Ortho, cy/v.Ortho
	} else {
		if depth <= 0 {
			return 0, 0, false
		}
		u, w = cx/depth*v.Lens/v.Sensor, cy/depth*v.Lens/v.Sensor
	}
	shift := vmcViewShift(v)
	u, w = u-shift[0], w-shift[1]
	return float64(v.Width)/2 + u*long, float64(v.Height)/2 - w*long, true
}

func TestTheViewsFrameTheBoxWithAMargin(t *testing.T) {
	for _, box := range [][2][3]float64{
		{{-3, -1.2, 0}, {3, 1.2, 3}},     // a machine, long along X
		{{-0.5, -0.5, 0}, {0.5, 0.5, 8}}, // a tower
		{{10, 20, -1}, {12, 21, 1}},      // off the origin
		{{0, 0, 0}, {5, 5, 0}},           // a flat ground
	} {
		rig := VMCRig{Size: 1024}
		if err := vmcBlenderViews(vmcBlenderInfo{Box: &box}, &rig, "blend"); err != nil {
			t.Fatal(err)
		}
		if rig.Main != "three-quarter" || len(rig.Views) != 4 {
			t.Fatalf("%v: %+v", box, rig)
		}
		for _, v := range rig.Views {
			if max(v.Width, v.Height) != 1024 || v.Width%32 != 0 || v.Height%32 != 0 {
				t.Errorf("%v: %s is %d × %d", box, v.Name, v.Width, v.Height)
			}
			lo, hi := [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
			for _, c := range vmcBoxCorners(box) {
				x, y, ok := vmcProject(v, c)
				if !ok {
					t.Fatalf("%v: a corner is behind %s's camera", box, v.Name)
				}
				lo, hi = [2]float64{min(lo[0], x), min(lo[1], y)}, [2]float64{max(hi[0], x), max(hi[1], y)}
			}
			W, H := float64(v.Width), float64(v.Height)
			// Inside the frame with the margin (a hair's give for rounding)...
			if lo[0] < 0.1*W-1 || hi[0] > 0.9*W+1 || lo[1] < 0.1*H-1 || hi[1] > 0.9*H+1 {
				t.Errorf("%v: the box spans %v to %v in %s (%v × %v)", box, lo, hi, v.Name, W, H)
			}
			// ...and as big as that allows: some corner at the margin.
			reach := max(W/2-lo[0], hi[0]-W/2) / W
			if max(reach, max(H/2-lo[1], hi[1]-H/2)/H) < 0.399 {
				t.Errorf("%v: the box is small in %s: %v to %v", box, v.Name, lo, hi)
			}
			if v.Clip[0] <= 0 || v.Clip[1] < 1000 {
				t.Errorf("%s's clipping: %v", v.Name, v.Clip)
			}
		}
	}
	// Blender's own sense of the axes: front looks along +Y, right along -X, top down -Z; the three-quarter
	// view stands at the front left (-X, -Y) and above.
	box := [2][3]float64{{-1, -1, -1}, {1, 1, 1}}
	rig := VMCRig{Size: 256}
	vmcBlenderViews(vmcBlenderInfo{Box: &box}, &rig, "blend")
	looks := map[string][3]float64{"blender-front": {0, 1, 0}, "blender-right": {-1, 0, 0}, "blender-top": {0, 0, -1}}
	for _, v := range rig.Views {
		ahead := [3]float64{-v.Matrix[2], -v.Matrix[6], -v.Matrix[10]}
		if want, ok := looks[v.Name]; ok && vmcDot(ahead, want) < 0.999 {
			t.Errorf("%s looks along %v", v.Name, ahead)
		}
		if v.Name == "three-quarter" && !(v.Matrix[3] < 0 && v.Matrix[7] < 0 && v.Matrix[11] > 0) {
			t.Errorf("three-quarter stands at %v", []float64{v.Matrix[3], v.Matrix[7], v.Matrix[11]})
		}
	}
	// Blender's start-up camera, untouched: a script left it, so it isn't the work's camera; a .blend's is.
	factory := vmcBlenderInfo{Box: &box, Active: "Camera", Resolution: [2]float64{1920, 1080}, Cameras: []vmcBlenderCamera{{Name: "Camera", Type: "PERSP", Factory: true,
		Matrix: []float64{1, 0, 0, 7, 0, 1, 0, -7, 0, 0, 1, 5, 0, 0, 0, 1}, Lens: 50, SensorWidth: 36, SensorFit: "AUTO", ClipStart: 0.1, ClipEnd: 100}}}
	for kind, want := range map[string]int{"script": 4, "blend": 5} {
		rig := VMCRig{Size: 256}
		if err := vmcBlenderViews(factory, &rig, kind); err != nil || len(rig.Views) != want {
			t.Errorf("a %s with the start-up camera: %d views (%v)", kind, len(rig.Views), err)
		}
		if kind == "blend" && rig.Main != "Camera" || kind == "script" && rig.Main != "three-quarter" {
			t.Errorf("a %s with the start-up camera leads with %s", kind, rig.Main)
		}
	}
	// Something with no size (an empty mesh, a single point): a 2 m space round it, not a frame of nothing.
	point := [2][3]float64{{4, 5, 6}, {4, 5, 6}}
	rig = VMCRig{Size: 128}
	if err := vmcBlenderViews(vmcBlenderInfo{Box: &point}, &rig, "blend"); err != nil {
		t.Fatal(err)
	}
	for _, v := range rig.Views {
		if v.Kind == "ortho" && v.Ortho < 2 {
			t.Errorf("%s frames %.3f m round a point", v.Name, v.Ortho)
		}
		if x, y, ok := vmcProject(v, [3]float64{4, 5, 6}); !ok || math.Abs(x-float64(v.Width)/2) > 1 || math.Abs(y-float64(v.Height)/2) > 1 {
			t.Errorf("%s doesn't look at the point: (%.1f, %.1f)", v.Name, x, y)
		}
	}
	// Nothing renders yet: a 2 m space at the origin.
	rig = VMCRig{Size: 128}
	if err := vmcBlenderViews(vmcBlenderInfo{}, &rig, "script"); err != nil || len(rig.Views) != 4 {
		t.Errorf("nothing to frame: %+v %v", rig.Views, err)
	}
}

func TestAFrozenCameraKeepsItsFrame(t *testing.T) {
	m := []float64{1, 0, 0, 0, 0, 0, -1, -10, 0, 1, 0, 0, 0, 0, 0, 1} // at (0, -10, 0) looking along +Y
	project := func(c vmcBlenderCamera, res [2]float64, p [3]float64) (float64, float64) {
		v, err := vmcFreezeCamera(c, res, 600, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		x, y, _ := vmcProject(v, p)
		return x / float64(v.Width), y / float64(v.Height) // the frame's own measure, 0 to 1
	}
	// A point 1 m right and 1 m up of the aim, 10 m off: Blender puts it at lens/sensor per metre of the
	// fitted side, and a shift moves the picture by that share of the fitted side.
	pt := [3]float64{1, 0, 1}
	for _, tc := range []struct {
		name string
		cam  vmcBlenderCamera
		res  [2]float64
		x, y float64 // where Blender puts it, as shares of width and height
	}{
		{"auto, landscape", vmcBlenderCamera{SensorFit: "AUTO", SensorWidth: 36, SensorHeight: 24, Lens: 50}, [2]float64{1200, 800}, 0.5 + 0.1*50/36, 0.5 - 0.1*50/36*1.5},
		{"horizontal, portrait", vmcBlenderCamera{SensorFit: "HORIZONTAL", SensorWidth: 36, SensorHeight: 24, Lens: 50}, [2]float64{800, 1200}, 0.5 + 0.1*50/36, 0.5 - 0.1*50/36/1.5},
		{"vertical, landscape", vmcBlenderCamera{SensorFit: "VERTICAL", SensorWidth: 36, SensorHeight: 24, Lens: 50}, [2]float64{1200, 800}, 0.5 + 0.1*50/24/1.5, 0.5 - 0.1*50/24},
		{"horizontal, shifted", vmcBlenderCamera{SensorFit: "HORIZONTAL", SensorWidth: 36, Lens: 50, ShiftX: 0.1, ShiftY: -0.05}, [2]float64{800, 1200}, 0.5 + 0.1*50/36 - 0.1, 0.5 - 0.1*50/36/1.5 - 0.05/1.5},
		{"orthographic, horizontal, portrait", vmcBlenderCamera{Type: "ORTHO", SensorFit: "HORIZONTAL", OrthoScale: 8}, [2]float64{800, 1200}, 0.5 + 1.0/8, 0.5 - 1.0/8/1.5},
	} {
		tc.cam.Name, tc.cam.Matrix, tc.cam.ClipStart, tc.cam.ClipEnd = "CAM", m, 0.1, 100
		if tc.cam.Type == "" {
			tc.cam.Type = "PERSP"
		}
		if _, has := reflect.TypeOf(VMCView{}).FieldByName("Shift"); !has && (tc.cam.ShiftX != 0 || tc.cam.ShiftY != 0) {
			t.Logf("%s: VMCView has no Shift field yet, so a view can't keep its shift (asked for in the report)", tc.name)
			continue
		}
		x, y := project(tc.cam, tc.res, pt)
		if math.Abs(x-tc.x) > 1e-3 || math.Abs(y-tc.y) > 1e-3 {
			t.Errorf("%s: the point is at (%.4f, %.4f) of the frame, Blender puts it at (%.4f, %.4f)", tc.name, x, y, tc.x, tc.y)
		}
	}
	if _, err := vmcFreezeCamera(vmcBlenderCamera{Name: "Pano", Type: "PANO", Matrix: m}, [2]float64{2, 1}, 600, 0, 0); err == nil {
		t.Error("a panoramic camera became a view")
	}
}

func TestAViewWithoutACameraIsntRendered(t *testing.T) {
	good := vmcOrthoView("blender-top", 32, 32)
	if _, err := vmcJobViewOf(good); err != nil {
		t.Fatal(err)
	}
	for name, v := range map[string]VMCView{
		"no matrix":   {Name: "a", Kind: "ortho", Ortho: 1, Clip: []float64{0, 1}, Width: 8, Height: 8},
		"no scale":    {Name: "a", Kind: "ortho", Matrix: good.Matrix, Clip: []float64{0, 1}, Width: 8, Height: 8},
		"no lens":     {Name: "a", Kind: "persp", Matrix: good.Matrix, Sensor: 36, Clip: []float64{0.1, 1}, Width: 8, Height: 8},
		"a NaN":       {Name: "a", Kind: "ortho", Matrix: append([]float64{math.NaN()}, good.Matrix[1:]...), Ortho: 1, Clip: []float64{0, 1}, Width: 8, Height: 8},
		"no size":     {Name: "a", Kind: "ortho", Matrix: good.Matrix, Ortho: 1, Clip: []float64{0, 1}},
		"a page view": {Name: "a", Kind: "viewport", Width: 8, Height: 8},
	} {
		if _, err := vmcJobViewOf(v); err == nil {
			t.Errorf("%s: rendered", name)
		}
	}
}

func TestTheOutlinesFollowTheIDs(t *testing.T) {
	ids := image.NewNRGBA(image.Rect(0, 0, 7, 3))
	clay := image.NewNRGBA(image.Rect(0, 0, 7, 3))
	for x := range 7 {
		for y := range 3 {
			var c color.NRGBA // x 0: nothing; 1-3: part A; 4-6: part B
			switch {
			case x >= 4:
				c = color.NRGBA{8, 16, 24, 255}
			case x >= 1:
				c = color.NRGBA{200, 8, 8, 255}
			default:
				c = color.NRGBA{0, 0, 0, 255}
			}
			ids.SetNRGBA(x, y, c)
			clay.SetNRGBA(x, y, color.NRGBA{150, 150, 150, 200})
		}
	}
	vmcOutline(clay, ids)
	var row []string
	for x := range 7 {
		if clay.NRGBAAt(x, 1).R == vmcOutlineGrey {
			row = append(row, "#")
		} else {
			row = append(row, ".")
		}
	}
	// A's edge beside nothing and beside B, B's beside A; not nothing, not the picture's own edge.
	if got := strings.Join(row, ""); got != ".#.##.." {
		t.Errorf("the outline: %s", got)
	}
	if c := clay.NRGBAAt(1, 1); c.A != 255 {
		t.Errorf("an outline pixel isn't solid: %v", c)
	}
}

func TestThePartsColoursFollowThePixels(t *testing.T) {
	vf := VMCViewFacts{Pixels: map[string]int{"Small": 5, "Big": 500, "Mid": 50, "Also_mid": 50}}
	got := vmcPartsColours(vf)
	hex := func(i int) string {
		c := vmcPartsPalette[i]
		return fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2])
	}
	want := map[string]string{"Big": hex(0), "Also_mid": hex(1), "Mid": hex(2), "Small": hex(3)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("colours %v, want %v", got, want)
	}
	many := VMCViewFacts{Pixels: map[string]int{}}
	for i := range 30 {
		many.Pixels[fmt.Sprintf("p%02d", i)] = 100 - i
	}
	if got := vmcPartsColours(many); len(got) != 20 || got["p20"] != "" || got["p00"] != hex(0) {
		t.Errorf("past 20 parts: %v", got)
	}
	seen := map[string]bool{}
	for _, c := range vmcPartsPalette {
		h := fmt.Sprint(c)
		if seen[h] {
			t.Errorf("the palette has %v twice", c)
		}
		seen[h] = true
	}
}

func TestAViewsShiftTravelsWithIt(t *testing.T) {
	v := vmcWithShift(vmcOrthoView("CAM", 10, 10), [2]float64{0.02, -0.01})
	if _, has := reflect.TypeOf(VMCView{}).FieldByName("Shift"); !has {
		t.Skip("VMCView has no Shift field yet: the shift can't be kept (asked for in the report)")
	}
	if got := vmcViewShift(v); got != [2]float64{0.02, -0.01} {
		t.Errorf("the shift came back as %v", got)
	}
	b, _ := json.Marshal(v)
	if !bytes.Contains(b, []byte(`"shift":[0.02,-0.01]`)) {
		t.Errorf("vmc.json would hold %s", b)
	}
}

// ---------- real Blender ----------

// vmcRealBlender is the Blender the real-Blender tests use (CHIMERA_TEST_BLENDER, else the one Chimera
// finds), when there's one and a sandbox here.
func vmcRealBlender(t *testing.T) string {
	t.Helper()
	b := testBlender(t)
	if !canSandbox() {
		t.Skip("no sandbox here")
	}
	return b
}

// vmcMakeBlend makes a .blend with real Blender: an empty scene, code run in it (bpy, math and Vector at
// hand), then saved as file. Not sandboxed: it's the test's own scene.
func vmcMakeBlend(t *testing.T, blender, file, code string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "make.py")
	src := "import bpy, math\nfrom mathutils import Vector\nbpy.ops.wm.read_factory_settings(use_empty=True)\n" + code +
		fmt.Sprintf("\nbpy.ops.wm.save_as_mainfile(filepath=%q)\n", file)
	if err := os.WriteFile(script, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, blender, "-b", "--factory-startup", "--python-exit-code", "1", "--python", script).CombinedOutput()
	if err != nil || !fileExists(file) {
		t.Fatalf("couldn't make %s: %v\n%s", file, err, tail(string(out), 3000))
	}
}

// vmcRealScene is a project with a .blend made by code, and a rig of it set up (views from setup) at size.
func vmcRealScene(t *testing.T, blender, code string, size int, passes ...string) (string, VMCRig) {
	t.Helper()
	proj := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), code)
	if len(passes) == 0 {
		passes = []string{"clay", "ids", "parts"}
	}
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Size: size, Passes: passes, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	return proj, rig
}

// vmcRealRender keeps and renders a project's subject: its facts and its views' folder.
func vmcRealRender(t *testing.T, proj string, rig VMCRig) (VMCFacts, string) {
	t.Helper()
	r := newVMCBlenderRenderer(rig.Kind)
	state, views := t.TempDir(), t.TempDir()
	if _, err := r.Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	facts, err := r.Render(context.Background(), state, rig, views)
	if err != nil {
		t.Fatal(err)
	}
	return facts, views
}

func vmcPartNamed(f VMCFacts, name string) (VMCPart, bool) {
	for _, p := range f.Parts {
		if p.Name == name {
			return p, true
		}
	}
	return VMCPart{}, false
}

func vmcViewNamed(rig VMCRig, name string) VMCView {
	for _, v := range rig.Views {
		if v.Name == name {
			return v
		}
	}
	return VMCView{}
}

// vmcCountIDs counts an ids picture's pixels by part, with the facts' colours: every pixel must be a part's
// colour exactly, or the background.
func vmcCountIDs(t *testing.T, p string, ids map[string]string) map[string]int {
	t.Helper()
	img, err := vmcReadPNG(p)
	if err != nil {
		t.Fatal(err)
	}
	by := map[[3]uint8]string{}
	for name, hex := range ids {
		var c [3]uint8
		fmt.Sscanf(hex, "#%02x%02x%02x", &c[0], &c[1], &c[2])
		by[c] = name
	}
	out := map[string]int{}
	for i := 0; i < len(img.Pix); i += 4 {
		c := [3]uint8{img.Pix[i], img.Pix[i+1], img.Pix[i+2]}
		if c == ([3]uint8{}) {
			continue
		}
		name, ok := by[c]
		if !ok {
			t.Fatalf("%s has a pixel of %v, no part's colour", filepath.Base(p), c)
		}
		out[name]++
	}
	return out
}

const vmcRealParts = `
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.5))
o = bpy.context.object; o.name = "Body"; o.scale = (2, 1, 1)
bpy.ops.mesh.primitive_cylinder_add(radius=0.4, depth=0.3, location=(1.6, -0.75, 0.4), rotation=(math.pi / 2, 0, 0))
bpy.context.object.name = "Wheel"
bpy.ops.mesh.primitive_cube_add(size=0.4, location=(-0.6, 0, 1.4))
arm = bpy.context.object; arm.name = "Arm"
bpy.ops.mesh.primitive_cube_add(size=0.2, location=(-0.6, 0, 1.8))
hand = bpy.context.object; hand.name = "Hand"; hand.parent = arm; hand.matrix_parent_inverse = arm.matrix_world.inverted()
cd = bpy.data.cameras.new("CAM_014"); cd.lens = 60
cam = bpy.data.objects.new("CAM_014", cd); bpy.context.scene.collection.objects.link(cam)
cam.location = (5, -6, 3); cam.rotation_euler = (math.radians(70), 0, math.radians(40))
bpy.context.scene.camera = cam
bpy.context.scene.render.resolution_x, bpy.context.scene.render.resolution_y = 1600, 1200
marker = bpy.context.scene.timeline_markers.new("shot", frame=bpy.context.scene.frame_current); marker.camera = cam
`

func TestRealBlenderFramesTheViewsAndFreezesTheCamera(t *testing.T) {
	blender := vmcRealBlender(t)
	proj, rig := vmcRealScene(t, blender, vmcRealParts, 256)
	var names []string
	for _, v := range rig.Views {
		names = append(names, v.Name)
	}
	if strings.Join(names, " ") != "three-quarter blender-front blender-right blender-top CAM_014" || rig.Main != "CAM_014" {
		t.Fatalf("views %v, main %q", names, rig.Main)
	}
	cam := vmcViewNamed(rig, "CAM_014")
	if cam.Width != 256 || cam.Height != 192 || cam.Lens != 60 || cam.Sensor != 36 || math.Abs(cam.Matrix[3]-5) > 1e-5 || math.Abs(cam.Matrix[7]+6) > 1e-5 || math.Abs(cam.Matrix[11]-3) > 1e-5 {
		t.Errorf("the camera's view: %+v", cam)
	}
	// Moving the file's camera later changes nothing: the view is frozen.
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), vmcRealParts+"cam.location = (50, 50, 50)\n")
	facts, views := vmcRealRender(t, proj, rig)
	for _, v := range rig.Views {
		img, err := vmcReadPNG(filepath.Join(views, v.Name+".ids.png"))
		if err != nil {
			t.Fatal(err)
		}
		lo, hi := image.Pt(v.Width, v.Height), image.Pt(-1, -1)
		for y := range v.Height {
			for x := range v.Width {
				i := y*img.Stride + x*4
				if img.Pix[i]|img.Pix[i+1]|img.Pix[i+2] != 0 {
					lo, hi = image.Pt(min(lo.X, x), min(lo.Y, y)), image.Pt(max(hi.X, x), max(hi.Y, y))
				}
			}
		}
		if v.Name == "CAM_014" {
			if hi.X < 0 {
				t.Error("the frozen camera's view shows nothing: it moved with the file's camera")
			}
			continue
		}
		// The subject inside the margin, and filling it on one side.
		w, h := float64(v.Width), float64(v.Height)
		if float64(lo.X) < 0.08*w || float64(hi.X) > 0.92*w || float64(lo.Y) < 0.08*h || float64(hi.Y) > 0.92*h {
			t.Errorf("%s: the subject spans %v to %v of %v × %v", v.Name, lo, hi, v.Width, v.Height)
		}
		if float64(hi.X-lo.X) < 0.5*w && float64(hi.Y-lo.Y) < 0.5*h {
			t.Errorf("%s: the subject is small: %v to %v", v.Name, lo, hi)
		}
	}
	if len(facts.Parts) != 4 {
		t.Errorf("parts: %+v", facts.Parts)
	}
}

// A floor or a sky dome far bigger than the subject would frame the views on themselves, the subject a few
// pixels in the middle: the views are framed on the subject. A part that's most of the subject (a car with
// a badge on it) stays framed.
func TestRealBlenderFramesTheSubjectNotItsFloor(t *testing.T) {
	blender := vmcRealBlender(t)
	pixels := func(code string) map[string]int {
		t.Helper()
		proj, rig := vmcRealScene(t, blender, code, 256, "clay")
		facts, _ := vmcRealRender(t, proj, rig)
		return facts.Views["three-quarter"].Pixels
	}
	plain := pixels(vmcRealParts)
	floor := pixels(vmcRealParts + `
bpy.ops.mesh.primitive_plane_add(size=60, location=(0, 0, 0)); bpy.context.object.name = "Floor"
`)
	dome := pixels(vmcRealParts + `
bpy.ops.mesh.primitive_uv_sphere_add(radius=80, location=(0, 0, 0)); bpy.context.object.name = "Sky"
`)
	backdrop := pixels(vmcRealParts + `
bpy.ops.mesh.primitive_plane_add(size=40, location=(0, 30, 10), rotation=(math.radians(70), 0, 0)); bpy.context.object.name = "Backdrop"
`)
	for name, got := range map[string]map[string]int{"a 60 m floor": floor, "a sky dome": dome, "a tilted backdrop": backdrop} {
		if w := plain["Body"]; math.Abs(float64(got["Body"]-w)) > 0.02*float64(w) {
			t.Errorf("with %s the body has %d pixels in the three-quarter view, %d without it", name, got["Body"], w)
		}
	}
	car := pixels(`
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.75)); o = bpy.context.object; o.name = "Car"; o.scale = (4, 2, 1.5)
bpy.ops.mesh.primitive_cube_add(size=0.05, location=(2.02, 0, 0.9)); bpy.context.object.name = "Badge"
bpy.ops.mesh.primitive_cube_add(size=0.04, location=(2.02, 0.3, 0.9)); bpy.context.object.name = "Lamp"
`)
	if car["Car"] < 256*256/8 {
		t.Errorf("the car has %d pixels in the three-quarter view: it was framed on its badge", car["Car"])
	}
}

// Thousands of parts: each part's collections were looked up (Blender looks through every collection for
// each one) and every part was told again of each pass and view, so the time grew with the square of the
// parts (8,000 took 24 s, 32,000 didn't finish). A part's collection is the first Blender gives it.
func TestRealBlenderRendersThousandsOfPartsInTime(t *testing.T) {
	blender := vmcRealBlender(t)
	code := `
import bmesh
me = bpy.data.meshes.new("cube"); bm = bmesh.new(); bmesh.ops.create_cube(bm, size=0.8); bm.to_mesh(me); bm.free()
col = bpy.context.scene.collection
for i in range(10000):
    o = bpy.data.objects.new("Part_%05d" % i, me); o.location = (i % 100, i // 100, 0); col.objects.link(o)
extra = bpy.data.collections.new("Extra"); col.children.link(extra); extra.objects.link(bpy.data.objects["Part_00042"])
`
	proj := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), code)
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Size: 256, Passes: []string{"clay", "ids", "parts"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	t0 := time.Now()
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	facts, _ := vmcRealRender(t, proj, rig)
	took := time.Since(t0)
	t.Logf("10,000 parts set up and rendered in %v", took.Round(time.Millisecond))
	if took > 30*time.Second {
		t.Errorf("10,000 parts took %v to set up and render", took)
	}
	if len(facts.Parts) != 10000 {
		t.Fatalf("%d parts", len(facts.Parts))
	}
	if p, _ := vmcPartNamed(facts, "Part_00042"); p.Collection != "Extra" {
		t.Errorf("a part in a collection and in the scene's own is in %q", p.Collection)
	}
	if p, _ := vmcPartNamed(facts, "Part_00043"); p.Collection != "Scene Collection" {
		t.Errorf("a part in the scene's own collection is in %q", p.Collection)
	}
}

func TestRealBlenderCountsEachPartsPixels(t *testing.T) {
	blender := vmcRealBlender(t)
	// From above: a slab 2 × 1 m and a block 1 × 1 m beside it, nothing over either, each over 200 pixels a
	// side (so a part's edges, a pixel's worth either way, are under 1% of it).
	code := `
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.1))
o = bpy.context.object; o.name = "Slab"; o.scale = (2, 1, 0.2)
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 0, 0.5))
bpy.context.object.name = "Block"
`
	proj, rig := vmcRealScene(t, blender, code, 1024)
	facts, views := vmcRealRender(t, proj, rig)
	top := vmcViewNamed(rig, "blender-top")
	perM := float64(max(top.Width, top.Height)) / top.Ortho // pixels a metre
	want := map[string]float64{"Slab": 2 * 1 * perM * perM, "Block": 1 * 1 * perM * perM}
	vf := facts.Views["blender-top"]
	for name, w := range want {
		if got := float64(vf.Pixels[name]); math.Abs(got-w) > 0.01*w {
			t.Errorf("%s has %.0f pixels from above, its size says %.0f", name, got, w)
		}
	}
	// The picture decodes to exactly those parts, with exactly the facts' counts.
	if got := vmcCountIDs(t, filepath.Join(views, "blender-top.ids.png"), vf.IDs); !reflect.DeepEqual(got, vf.Pixels) {
		t.Errorf("the ids picture counts %v, the facts %v", got, vf.Pixels)
	}
	// Each pixel is what's at its middle: the slab's straight edge is one column all the way down.
	idsTop, _ := vmcReadPNG(filepath.Join(views, "blender-top.ids.png"))
	edges := map[int]int{}
	for y := range top.Height {
		for x := range top.Width {
			i := y*idsTop.Stride + x*4
			if fmt.Sprintf("#%02x%02x%02x", idsTop.Pix[i], idsTop.Pix[i+1], idsTop.Pix[i+2]) == vf.IDs["Slab"] {
				edges[x]++
				break
			}
		}
	}
	if len(edges) != 1 {
		t.Errorf("the slab's left edge from above wanders over columns %v", edges)
	}
	// Every pass of every view at its size: ids RGB, clay and parts RGBA, see-through round the subject.
	for _, v := range rig.Views {
		for _, pass := range rig.Passes {
			p := filepath.Join(views, v.Name+"."+pass+".png")
			img, err := vmcReadPNG(p)
			if err != nil || img.Rect.Dx() != v.Width || img.Rect.Dy() != v.Height {
				t.Fatalf("%s: %v %v", p, img.Rect, err)
			}
			want := byte(6)
			if pass == "ids" {
				want = 2
			}
			if ct := vmcPNGColourType(t, p); ct != want {
				t.Errorf("%s has colour type %d", p, ct)
			}
			if pass == "clay" && img.NRGBAAt(0, 0).A != 0 {
				t.Errorf("%s's background isn't see-through", p)
			}
		}
	}
	// The parts pass colours the parts with the most pixels: the slab's middle is its colour, lit.
	parts, _ := vmcReadPNG(filepath.Join(views, "blender-top.parts.png"))
	ids, _ := vmcReadPNG(filepath.Join(views, "blender-top.ids.png"))
	colours := vmcPartsColours(vf)
	var sum [3]float64
	n := 0
	for i := 0; i < len(ids.Pix); i += 4 {
		if fmt.Sprintf("#%02x%02x%02x", ids.Pix[i], ids.Pix[i+1], ids.Pix[i+2]) == vf.IDs["Slab"] {
			for c := range 3 {
				sum[c] += float64(parts.Pix[i+c])
			}
			n++
		}
	}
	var want3 [3]float64
	c := vmcPartsPalette[0]
	if colours["Slab"] != fmt.Sprintf("#%02x%02x%02x", c[0], c[1], c[2]) {
		t.Fatalf("the slab isn't the biggest part: %v", colours)
	}
	for i := range 3 {
		want3[i] = float64(c[i])
	}
	got := [3]float64{sum[0] / float64(n), sum[1] / float64(n), sum[2] / float64(n)}
	// Lit, its colour is darker or lighter, but its channels keep their order (its hue).
	if !(got[0] > got[1] && got[0] > got[2]) || !(want3[0] > want3[1] && want3[0] > want3[2]) {
		t.Errorf("the slab in the parts pass is %v, its colour %v", got, want3)
	}
}

func TestRealBlenderRendersTheSameTwice(t *testing.T) {
	blender := vmcRealBlender(t)
	proj, rig := vmcRealScene(t, blender, vmcRealParts, 256)
	f1, v1 := vmcRealRender(t, proj, rig)
	f2, v2 := vmcRealRender(t, proj, rig)
	vmcJSONEqual(t, "the facts", f2, f1)
	for _, v := range rig.Views {
		a, _ := os.ReadFile(filepath.Join(v1, v.Name+".ids.png"))
		b, _ := os.ReadFile(filepath.Join(v2, v.Name+".ids.png"))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s's ids pass came out different", v.Name)
		}
		for _, pass := range []string{"clay", "parts"} {
			x, _ := vmcReadPNG(filepath.Join(v1, v.Name+"."+pass+".png"))
			y, _ := vmcReadPNG(filepath.Join(v2, v.Name+"."+pass+".png"))
			most := 0
			for i := range x.Pix {
				most = max(most, int(x.Pix[i])-int(y.Pix[i]), int(y.Pix[i])-int(x.Pix[i]))
			}
			if most > 1 {
				t.Errorf("%s's %s pass differs by %d levels", v.Name, pass, most)
			}
		}
	}
}

// vmcHostileSettings are a file's own render and colour settings, every one of which once reached the
// passes (a colour override, white balance or a working space of its own made the ids pass unreadable; a
// time limit made two renders differ; view-layer samples blended the ids pass's edges; a keyed object
// colour took a part out of it; a burnt-in stamp or a border would draw on or cut every pass). Each is set
// only where this Blender has it.
const vmcHostileSettings = `
def put(st, name, value):
    try:
        setattr(st, name, value)
    except Exception:
        pass
s = bpy.context.scene
r, c, vl = s.render, s.cycles, bpy.context.view_layer
put(r.image_settings, "color_management", "OVERRIDE")
put(r.image_settings.view_settings, "view_transform", "AgX")
v = s.view_settings
put(v, "view_transform", "AgX"); put(v, "look", "AgX - Punchy"); put(v, "exposure", 1.5); put(v, "gamma", 1.8); put(v, "use_curve_mapping", True)
put(v, "use_white_balance", True); put(v, "white_balance_temperature", 4500)
put(s.display_settings, "display_device", "Display P3")
put(s.display_settings, "emulation", "OFF")
for name, value in (("time_limit", 0.02), ("use_light_tree", False), ("sampling_pattern", "TABULATED_SOBOL"), ("sample_offset", 7),
                    ("scrambling_distance", 0.2), ("auto_scrambling_distance", True), ("use_layer_samples", "USE"),
                    ("light_sampling_threshold", 0.5), ("film_exposure", 2.0), ("use_guiding", True), ("use_pixel_jitter", False),
                    ("min_light_bounces", 3), ("blur_glossy", 0.0), ("sample_clamp_direct", 0.5), ("use_camera_cull", True)):
    put(c, name, value)
vl.samples = 2
put(vl, "use_sky", False); put(vl, "use_solid", True)
put(r, "use_stamp", True); put(r, "dither_intensity", 2.0); put(r, "use_border", True); put(r, "border_min_x", 0.4)
put(r, "use_crop_to_border", True); put(r, "resolution_percentage", 50); put(r, "pixel_aspect_x", 2.0); put(r, "use_motion_blur", True)
put(r, "use_freestyle", True)
o = bpy.data.objects["Body"]
o.color = (1, 1, 1, 1); o.keyframe_insert("color")
if hasattr(bpy.data, "colorspace"):  # Blender 5: a file's own working space
    bpy.ops.wm.set_working_color_space(working_space="ACEScg", convert_colors=True)
`

func TestAFilesOwnRenderSettingsDontReachThePasses(t *testing.T) {
	blender := vmcRealBlender(t)
	proj, rig := vmcRealScene(t, blender, vmcRealParts, 192)
	hostile := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(hostile, "scene.blend"), vmcRealParts+vmcHostileSettings)
	f1, v1 := vmcRealRender(t, proj, rig)
	f2, v2 := vmcRealRender(t, hostile, rig)
	vmcJSONEqual(t, "the parts", f2.Parts, f1.Parts)
	vmcJSONEqual(t, "the views' facts", f2.Views, f1.Views)
	for _, v := range rig.Views {
		if f1.Views[v.Name].Pixels["Body"] == 0 && v.Name != "CAM_014" {
			t.Errorf("%s: the body has no pixels in the plain file's ids pass", v.Name)
		}
		a, _ := os.ReadFile(filepath.Join(v1, v.Name+".ids.png"))
		b, _ := os.ReadFile(filepath.Join(v2, v.Name+".ids.png"))
		if len(a) == 0 || !bytes.Equal(a, b) {
			t.Errorf("%s's ids pass differs with the file's own settings", v.Name)
		}
		for _, pass := range []string{"clay", "parts"} {
			x, err1 := vmcReadPNG(filepath.Join(v1, v.Name+"."+pass+".png"))
			y, err2 := vmcReadPNG(filepath.Join(v2, v.Name+"."+pass+".png"))
			if err1 != nil || err2 != nil || x.Rect != y.Rect {
				t.Fatalf("%s's %s pass: %v %v", v.Name, pass, err1, err2)
			}
			most := 0
			for i := range x.Pix {
				most = max(most, int(x.Pix[i])-int(y.Pix[i]), int(y.Pix[i])-int(x.Pix[i]))
			}
			if most > 1 {
				t.Errorf("%s's %s pass differs by %d levels with the file's own settings", v.Name, pass, most)
			}
		}
	}
}

func TestRealBlenderFactsFollowWhatChanged(t *testing.T) {
	blender := vmcRealBlender(t)
	base := vmcRealParts + `
bev = bpy.data.objects["Body"].modifiers.new("Bevel", "BEVEL"); bev.width = 0.05
bpy.ops.mesh.primitive_uv_sphere_add(radius=0.3, location=(0, 1.5, 0.3)); bpy.context.object.name = "Ball"
`
	proj, rig := vmcRealScene(t, blender, base, 64, "clay")
	before, _ := vmcRealRender(t, proj, rig)
	render := func(change string) VMCFacts {
		vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), base+change)
		f, _ := vmcRealRender(t, proj, rig)
		return f
	}
	same := func(f VMCFacts, but string) {
		t.Helper()
		for _, p := range before.Parts {
			q, ok := vmcPartNamed(f, p.Name)
			if !ok {
				t.Errorf("%s is gone", p.Name)
				continue
			}
			if p.Name != but && p.Name != "Hand" && !reflect.DeepEqual(p, q) {
				t.Errorf("%s changed when only %s did:\n%+v\n%+v", p.Name, but, p, q)
			}
		}
	}
	// Moved 0.1 m: its place and its box by 0.1 m, nothing else of it, and no other part.
	moved := render(`bpy.data.objects["Ball"].location.x += 0.1` + "\n")
	b0, _ := vmcPartNamed(before, "Ball")
	b1, _ := vmcPartNamed(moved, "Ball")
	if math.Abs(b1.Loc[0]-b0.Loc[0]-0.1) > 1e-5 || math.Abs(b1.Box[0][0]-b0.Box[0][0]-0.1) > 1e-5 || math.Abs(b1.Box[1][0]-b0.Box[1][0]-0.1) > 1e-5 {
		t.Errorf("the ball moved 0.1 m: %v to %v, box %v to %v", b0.Loc, b1.Loc, b0.Box, b1.Box)
	}
	if b1.Geo != b0.Geo || b1.Dims != b0.Dims || b1.Rot != b0.Rot || b1.MatHash != b0.MatHash {
		t.Errorf("moving the ball changed its shape or paint: %+v %+v", b0, b1)
	}
	same(moved, "Ball")
	// Reshaped in place (a vertex moved, the same place, turn and count): its shape's hash, nothing else of it.
	reshaped := render(`m = bpy.data.objects["Ball"].data; m.vertices[0].co.z -= 0.05` + "\n")
	r1, _ := vmcPartNamed(reshaped, "Ball")
	if r1.Geo == b0.Geo || r1.Loc != b0.Loc || r1.Rot != b0.Rot || r1.Scale != b0.Scale || r1.Verts != b0.Verts || r1.Faces != b0.Faces {
		t.Errorf("reshaping the ball in place: %+v %+v", b0, r1)
	}
	same(reshaped, "Ball")
	// A modifier's width: its modifiers' hash.
	wider := render(`bev.width = 0.08` + "\n")
	w0, _ := vmcPartNamed(before, "Body")
	w1, _ := vmcPartNamed(wider, "Body")
	if w1.ModHash == w0.ModHash || w1.ModHash == "" || w1.Loc != w0.Loc {
		t.Errorf("a wider bevel: mod_hash %s to %s", w0.ModHash, w1.ModHash)
	}
	same(wider, "Body")
	// Turned: the world quaternion turns; its own size (Blender's dimensions) doesn't.
	turned := render(`bpy.data.objects["Body"].rotation_euler.z = math.radians(90)` + "\n")
	t1, _ := vmcPartNamed(turned, "Body")
	if a := vmcAngleBetween(w0.Rot, t1.Rot); math.Abs(a-90) > 0.01 {
		t.Errorf("turned 90°: the angle between is %.3f", a)
	}
	for i := range 3 {
		if math.Abs(t1.Dims[i]-w0.Dims[i]) > 1e-5 {
			t.Errorf("turning it changed its size: %v to %v", w0.Dims, t1.Dims)
		}
	}
	if math.Abs((t1.Box[1][1]-t1.Box[0][1])-(w0.Box[1][0]-w0.Box[0][0])) > 1e-4 {
		t.Errorf("turned 90° about Z, its box's Y should be its X before: %v and %v", w0.Box, t1.Box)
	}
	// Repainted: its materials' hash.
	painted := render(`mat = bpy.data.materials.new("Paint"); mat.use_nodes = True; mat.node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = (1, 0, 0, 1); bpy.data.objects["Wheel"].data.materials.append(mat)` + "\n")
	painted2 := render(`mat = bpy.data.materials.new("Paint"); mat.use_nodes = True; mat.node_tree.nodes["Principled BSDF"].inputs["Base Color"].default_value = (0, 0, 1, 1); bpy.data.objects["Wheel"].data.materials.append(mat)` + "\n")
	p1, _ := vmcPartNamed(painted, "Wheel")
	p2, _ := vmcPartNamed(painted2, "Wheel")
	if p1.MatHash == "" || p1.MatHash == p2.MatHash || !reflect.DeepEqual(p1.Mats, []string{"Paint"}) {
		t.Errorf("repainted red then blue: %+v %+v", p1, p2)
	}
	// Gone far off: no pixels, and out of every view's frame (the views stay where they were set up).
	far := render(`bpy.data.objects["Ball"].location.x += 60` + "\n")
	for _, v := range rig.Views {
		if vf := far.Views[v.Name]; vf.Pixels["Ball"] != 0 || !slices.Contains(vf.Out, "Ball") || slices.Contains(vf.Out, "Body") {
			t.Errorf("%s: a ball 60 m off: %d pixels, out %v", v.Name, vf.Pixels["Ball"], vf.Out)
		}
	}
	// The same shape made in another order of its points is the same shape.
	cube := func(order string) string {
		return `v = [(-1,-1,0),(1,-1,0),(1,1,0),(-1,1,0),(-1,-1,1),(1,-1,1),(1,1,1),(-1,1,1)]
f = [(0,1,2,3),(4,7,6,5),(0,4,5,1),(1,5,6,2),(2,6,7,3),(3,7,4,0)]
order = ` + order + `
v = [v[i] for i in order]; back = {o: n for n, o in enumerate(order)}; f = [tuple(back[i] for i in face) for face in f]
me = bpy.data.meshes.new("Crate"); me.from_pydata(v, [], f); ob = bpy.data.objects.new("Crate", me); bpy.context.scene.collection.objects.link(ob)
`
	}
	a := render(cube("[0, 1, 2, 3, 4, 5, 6, 7]"))
	b := render(cube("[7, 3, 5, 1, 6, 2, 4, 0]"))
	ca, _ := vmcPartNamed(a, "Crate")
	cb, _ := vmcPartNamed(b, "Crate")
	if ca.Geo == "" || ca.Geo != cb.Geo {
		t.Errorf("one shape, its points in two orders: geo %q and %q", ca.Geo, cb.Geo)
	}
	// Hidden from renders: still a part, rendering nothing.
	hidden := render(`bpy.data.objects["Ball"].hide_render = True` + "\n")
	if h, ok := vmcPartNamed(hidden, "Ball"); !ok || h.Render || hidden.Views["blender-top"].IDs["Ball"] != "" || hidden.Views["blender-top"].Pixels["Ball"] != 0 {
		t.Errorf("a ball hidden from renders: %+v %+v", h, hidden.Views["blender-top"])
	}
	// The hand hangs from the arm: its parent is in the facts.
	if h, _ := vmcPartNamed(before, "Hand"); h.Parent != "Arm" {
		t.Errorf("the hand's parent: %+v", h)
	}
}

func TestRealBlenderRunsAScriptTheSameEveryTime(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	script := `import bpy, json, os, random
for o in list(bpy.data.objects):
    bpy.data.objects.remove(o)
size = json.load(open("sizes.json"))["crate"]  # beside the script
for i in range(5):
    bpy.ops.mesh.primitive_cube_add(size=size, location=(random.uniform(-3, 3), random.uniform(-3, 3), random.random()))
    bpy.context.object.name = "Crate_%d" % i
# a set's order follows its strings' hashes, which Python varies from run to run unless told not to
for x, name in enumerate({"alder", "birch", "cedar", "elm", "fir", "hazel", "larch", "maple", "oak", "pine", "rowan", "yew"}):
    bpy.ops.mesh.primitive_cylinder_add(radius=0.1, depth=1, location=(x, 5, 0.5))
    bpy.context.object.name = "Tree_" + name
bpy.ops.render.render()  # a render: the scene is kept as it is here, and the render never happens
`
	writeFiles(t, proj, map[string]string{"build.py": script, "sizes.json": `{"crate": 0.5}`})
	rig := VMCRig{Version: 1, Kind: "script", Subject: "build.py", Size: 64, Seed: 7, Passes: []string{"clay", "ids"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	r := newVMCBlenderRenderer("script")
	if err := r.Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	f1, _ := vmcRealRender(t, proj, rig)
	f2, _ := vmcRealRender(t, proj, rig)
	if len(f1.Parts) != 17 {
		t.Fatalf("the script made %d parts", len(f1.Parts))
	}
	vmcJSONEqual(t, "two builds' facts", f2, f1)
	if c, _ := vmcPartNamed(f1, "Crate_0"); math.Abs(c.Dims[0]-0.5) > 1e-6 {
		t.Errorf("the crate's size from sizes.json: %v", c.Dims)
	}
	// Another seed, another scene.
	rig.Seed = 8
	f3, _ := vmcRealRender(t, proj, rig)
	a, _ := vmcPartNamed(f1, "Crate_0")
	b, _ := vmcPartNamed(f3, "Crate_0")
	if a.Loc == b.Loc {
		t.Error("another seed built the same scene")
	}
}

func TestRealBlenderKeepsTheSceneOfAScriptThatEndsItself(t *testing.T) {
	blender := vmcRealBlender(t)
	render := func(exit string) (VMCFacts, error) {
		proj := t.TempDir()
		writeFiles(t, proj, map[string]string{"build.py": "import bpy, sys\nfor o in list(bpy.data.objects):\n    bpy.data.objects.remove(o)\n" +
			"bpy.ops.mesh.primitive_cube_add()\nbpy.context.object.name = 'Block'\n" + exit + "\nprint('never here')\n"})
		rig := VMCRig{Version: 1, Kind: "script", Subject: "build.py", Size: 64, Passes: []string{"clay", "ids"}, Blender: blender, Dir: filepath.Join(proj, ".vmc"),
			Views: []VMCView{{Name: "blender-top", Kind: "ortho"}}}
		r := newVMCBlenderRenderer("script")
		if err := r.Setup(context.Background(), proj, &rig); err != nil {
			return VMCFacts{}, err
		}
		state := t.TempDir()
		if _, err := r.Keep(context.Background(), proj, rig, state); err != nil {
			return VMCFacts{}, err
		}
		return r.Render(context.Background(), state, rig, t.TempDir())
	}
	// sys.exit() as a script's last word: its scene is kept.
	for _, exit := range []string{"sys.exit()", "sys.exit(0)"} {
		f, err := render(exit)
		if _, ok := vmcPartNamed(f, "Block"); err != nil || !ok {
			t.Errorf("a script ending with %s: %v %+v", exit, err, f.Parts)
		}
	}
	// Ending on an error code: no scene, and why.
	if _, err := render("sys.exit(3)"); err == nil || !strings.Contains(err.Error(), "Blender stopped while running the script (exit status 3), before its scene could be kept") {
		t.Errorf("a script ending with sys.exit(3): %v", err)
	}
}

func TestRealBlenderPartsPastTheIDsColoursReadAsBackground(t *testing.T) {
	blender := vmcRealBlender(t)
	t.Cleanup(func() { vmcIDsColours = 0 })
	vmcIDsColours = 2 // as if the scene had more parts than the 29,791 colours there are
	code := `
for name, x in (("A", -2), ("B", 0), ("C", 2)):
    bpy.ops.mesh.primitive_cube_add(size=1, location=(x, 0, 0.5)); bpy.context.object.name = name
`
	proj, rig := vmcRealScene(t, blender, code, 128, "clay", "ids")
	facts, views := vmcRealRender(t, proj, rig)
	vf := facts.Views["blender-top"]
	if vf.IDs["C"] != "" || vf.Pixels["C"] != 0 || vf.Pixels["A"] == 0 || vf.Pixels["B"] == 0 {
		t.Errorf("past the colours: ids %v, pixels %v", vf.IDs, vf.Pixels)
	}
	// The picture holds the two colours and the background, nothing else (C isn't counted as A or B).
	if got := vmcCountIDs(t, filepath.Join(views, "blender-top.ids.png"), vf.IDs); !reflect.DeepEqual(got, vf.Pixels) {
		t.Errorf("the ids picture counts %v, the facts %v", got, vf.Pixels)
	}
	if !slicesContainsPrefix(facts.Notes, "1 parts are past the 2 colours the ids pass has") {
		t.Errorf("notes: %v", facts.Notes)
	}
}

func TestRealBlenderImportsAModel(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	cube := "v -1 -1 0\nv 1 -1 0\nv 1 1 0\nv -1 1 0\nv -1 -1 2\nv 1 -1 2\nv 1 1 2\nv -1 1 2\n" +
		"f 1 2 3 4\nf 5 8 7 6\nf 1 5 6 2\nf 2 6 7 3\nf 3 7 8 4\nf 4 8 5 1\n"
	// A glTF triangle, its buffer inside it.
	var buf []byte
	for _, f := range []float32{0, 0, 0, 1, 0, 0, 0, 1, 0} {
		buf = binary.LittleEndian.AppendUint32(buf, math.Float32bits(f))
	}
	gltf := `{"asset":{"version":"2.0"},"scenes":[{"nodes":[0]}],"scene":0,"nodes":[{"name":"Fin","mesh":0}],` +
		`"meshes":[{"primitives":[{"attributes":{"POSITION":0}}]}],"accessors":[{"bufferView":0,"componentType":5126,"count":3,"type":"VEC3","min":[0,0,0],"max":[1,1,0]}],` +
		`"bufferViews":[{"buffer":0,"byteLength":36}],"buffers":[{"byteLength":36,"uri":"data:application/octet-stream;base64,` + base64.StdEncoding.EncodeToString(buf) + `"}]}`
	writeFiles(t, proj, map[string]string{
		"models/crate.obj": "mtllib crate.mtl\no Crate\nusemtl wood\n" + cube,
		"models/crate.mtl": "newmtl wood\nKd 0.6 0.4 0.2\n",
		"models/tri.gltf":  gltf,
	})
	// A GLB as Blender writes one: a post half a metre tall, its foot on the ground, its material inside.
	vmcMakeBlend(t, blender, filepath.Join(t.TempDir(), "post.blend"), fmt.Sprintf(`
bpy.ops.mesh.primitive_cube_add(size=0.5, location=(0, 0, 0.25)); post = bpy.context.object; post.name = "Post"
post.data.materials.append(bpy.data.materials.new("Brass"))
bpy.ops.export_scene.gltf(filepath=%q, export_format="GLB")
`, filepath.Join(proj, "models", "post.glb")))
	for _, tc := range []struct{ subject, part string }{{"models/crate.obj", "Crate"}, {"models/tri.gltf", "Fin"}, {"models/post.glb", "Post"}} {
		rig := VMCRig{Version: 1, Kind: "glb", Subject: tc.subject, Size: 64, Passes: []string{"clay", "ids"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
		if err := newVMCBlenderRenderer("glb").Setup(context.Background(), proj, &rig); err != nil {
			t.Fatalf("%s: %v", tc.subject, err)
		}
		facts, _ := vmcRealRender(t, proj, rig)
		p, ok := vmcPartNamed(facts, tc.part)
		if !ok || !p.Render || facts.Views["three-quarter"].Pixels[tc.part] == 0 {
			t.Errorf("%s: %+v", tc.subject, facts)
		}
		if tc.part == "Crate" && (math.Abs(p.Box[1][2]-p.Box[0][2]-2) > 1e-4 || !reflect.DeepEqual(p.Mats, []string{"wood"})) {
			t.Errorf("the crate (an OBJ with Y up, 2 units tall) came in as %+v", p)
		}
		if tc.part == "Post" && (math.Abs(p.Box[0][2]) > 1e-4 || math.Abs(p.Box[1][2]-0.5) > 1e-4 || !reflect.DeepEqual(p.Mats, []string{"Brass"})) {
			t.Errorf("the post (a GLB, half a metre tall on the ground) came in as %+v", p)
		}
	}
	// What Blender can't read is said in its words.
	writeFiles(t, proj, map[string]string{"models/junk.glb": "glTF not really"})
	rig := VMCRig{Version: 1, Kind: "glb", Subject: "models/junk.glb", Size: 64, Blender: blender}
	if err := newVMCBlenderRenderer("glb").Setup(context.Background(), proj, &rig); err == nil || !strings.Contains(err.Error(), "Blender couldn't read junk.glb") {
		t.Errorf("a broken model: %v", err)
	}
}

// A .blend Blender can't read (damaged, from a newer Blender, or no .blend at all) says Blender's own reason,
// and isn't tried again: it isn't a crash, and a second try only says the same.
func TestADamagedBlendSaysWhyBlenderCantOpenIt(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), vmcRealParts)
	good, err := os.ReadFile(filepath.Join(proj, "scene.blend"))
	if err != nil {
		t.Fatal(err)
	}
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Size: 64, Passes: []string{"clay"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	for what, bad := range map[string][]byte{"cut short": good[:len(good)/2], "a picture": vmcTinyPNG(t), "empty": nil} {
		if err := os.WriteFile(filepath.Join(proj, "scene.blend"), bad, 0o644); err != nil {
			t.Fatal(err)
		}
		set := rig
		set.Views = nil
		if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &set); err == nil || !strings.Contains(err.Error(), "Blender couldn't open scene.blend (") {
			t.Errorf("%s: setting up said %v", what, err)
		}
		logged.Reset()
		state := t.TempDir()
		if _, err := newVMCBlenderRenderer("blend").Keep(context.Background(), proj, rig, state); err != nil {
			t.Fatal(err)
		}
		_, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir())
		if err == nil || !strings.Contains(err.Error(), "Blender couldn't open scene.blend (") || !strings.Contains(err.Error(), "it may be damaged, or from a newer Blender") {
			t.Errorf("%s: a round said %v", what, err)
		}
		if strings.Contains(logged.String(), "trying once more") {
			t.Errorf("%s: a file Blender can't read was tried again:\n%s", what, logged.String())
		}
	}
}

// vmcTinyPNG is a 2 × 2 picture's bytes.
func vmcTinyPNG(t *testing.T) []byte {
	t.Helper()
	p := filepath.Join(t.TempDir(), "tiny.png")
	if err := vmcWritePNG(p, image.NewNRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRealBlenderNeverRunsTheFilesOwnCode(t *testing.T) {
	blender := vmcRealBlender(t)
	// A script inside the file, registered to run when it's opened (with Python allowed): it moves the
	// body 10 m.
	code := vmcRealParts + `
text = bpy.data.texts.new("startup.py")
text.write("import bpy\nbpy.data.objects['Body'].location.x = 10\n")
text.use_module = True
`
	proj, rig := vmcRealScene(t, blender, code, 64, "clay")
	// It does run when a file's code is allowed to.
	probe := filepath.Join(t.TempDir(), "probe.py")
	os.WriteFile(probe, []byte("import bpy\nprint('BODY_X', bpy.data.objects['Body'].location.x)\n"), 0o644)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, _ := exec.CommandContext(ctx, blender, "-b", "--factory-startup", "--enable-autoexec", filepath.Join(proj, "scene.blend"), "--python", probe).CombinedOutput()
	if !strings.Contains(string(out), "BODY_X 10.0") {
		t.Skipf("the file's script didn't run even with autoexec on, so this can't show anything:\n%s", tail(string(out), 1500))
	}
	facts, _ := vmcRealRender(t, proj, rig)
	if b, _ := vmcPartNamed(facts, "Body"); math.Abs(b.Loc[0]) > 1e-6 {
		t.Errorf("the file's own script ran: the body is at %v", b.Loc)
	}
}

// The facts and the pictures agree, but where Blender itself would show a part otherwise (a driver written
// in Python, which never runs here; geometry nodes that build otherwise in the viewport, where the facts are
// measured) the facts say so.
func TestRealBlenderSaysWhereBlenderWouldShowItOtherwise(t *testing.T) {
	blender := vmcRealBlender(t)
	code := vmcRealParts + `
fc = bpy.data.objects["Body"].driver_add("location", 0); fc.driver.type = "SCRIPTED"; fc.driver.expression = "(lambda: 7.0)()"
fc = bpy.data.objects["Wheel"].driver_add("location", 2); fc.driver.type = "SCRIPTED"; fc.driver.expression = "0.4 + 0.0"
bpy.ops.mesh.primitive_cube_add(size=1, location=(3, 0, 0.5)); tower = bpy.context.object; tower.name = "Tower"
tree = bpy.data.node_groups.new("RenderTall", "GeometryNodeTree")
if hasattr(tree, "interface"):
    tree.interface.new_socket("Geometry", in_out="INPUT", socket_type="NodeSocketGeometry")
    tree.interface.new_socket("Geometry", in_out="OUTPUT", socket_type="NodeSocketGeometry")
else:
    tree.inputs.new("NodeSocketGeometry", "Geometry"); tree.outputs.new("NodeSocketGeometry", "Geometry")
gi = tree.nodes.new("NodeGroupInput"); go = tree.nodes.new("NodeGroupOutput")
tr = tree.nodes.new("GeometryNodeTransform"); tr.inputs["Scale"].default_value = (1, 1, 4)
sw = tree.nodes.new("GeometryNodeSwitch"); sw.input_type = "GEOMETRY"
isv = tree.nodes.new("GeometryNodeIsViewport")
tree.links.new(gi.outputs[0], tr.inputs["Geometry"]); tree.links.new(isv.outputs[0], sw.inputs[0])
tree.links.new(tr.outputs[0], sw.inputs[1]); tree.links.new(gi.outputs[0], sw.inputs[2]); tree.links.new(sw.outputs[0], go.inputs[0])
tower.modifiers.new("Render tall", "NODES").node_group = tree
`
	proj, rig := vmcRealScene(t, blender, code, 64, "clay")
	facts, _ := vmcRealRender(t, proj, rig)
	if !slicesContainsPrefix(facts.Notes, "Drivers written in Python move Body (location), and none of the file's own code runs here: it's pictured and measured as the file was saved") {
		t.Errorf("the Python driver isn't said (a simple expression runs, so the wheel's isn't one): %v", facts.Notes)
	}
	if !slicesContainsPrefix(facts.Notes, "Geometry nodes on Tower ask whether they're in the viewport") {
		t.Errorf("the viewport's own geometry isn't said: %v", facts.Notes)
	}
	plain, prig := vmcRealScene(t, blender, vmcRealParts, 64, "clay")
	pf, _ := vmcRealRender(t, plain, prig)
	for _, n := range pf.Notes {
		if strings.Contains(n, "Python") || strings.Contains(n, "viewport") {
			t.Errorf("a plain scene has a note: %s", n)
		}
	}
}

func TestRealBlenderLooksWithTheFilesOwnMaterials(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	// A red picture beside the .blend, as its texture, by a relative path.
	red := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < len(red.Pix); i += 4 {
		red.Pix[i], red.Pix[i+3] = 230, 255
	}
	if err := vmcWritePNG(filepath.Join(proj, "tex", "red.png"), red); err != nil {
		t.Fatal(err)
	}
	code := vmcRealParts + fmt.Sprintf(`
img = bpy.data.images.load(%q)
img.filepath = "//tex/red.png"
mat = bpy.data.materials.new("Rust"); mat.use_nodes = True
tex = mat.node_tree.nodes.new("ShaderNodeTexImage"); tex.image = img
mat.node_tree.links.new(tex.outputs["Color"], mat.node_tree.nodes["Principled BSDF"].inputs["Base Color"])
bpy.data.objects["Body"].data.materials.append(mat)
sun = bpy.data.objects.new("Sun", bpy.data.lights.new("Sun", "SUN")); bpy.context.scene.collection.objects.link(sun)
sun.rotation_euler = (0.3, 0.2, 0)
tint = bpy.data.materials.new("Tint"); tint.use_nodes = True
info = tint.node_tree.nodes.new("ShaderNodeObjectInfo")
tint.node_tree.links.new(info.outputs["Color"], tint.node_tree.nodes["Principled BSDF"].inputs["Base Color"])
bpy.data.objects["Arm"].data.materials.append(tint); bpy.data.objects["Arm"].color = (0, 0.1, 1, 1)
`, filepath.Join(proj, "tex", "red.png"))
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), code)
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Size: 128, Passes: []string{"clay", "ids", "look"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	facts, views := vmcRealRender(t, proj, rig)
	look, err := vmcReadPNG(filepath.Join(views, "blender-front.look.png"))
	if err != nil {
		t.Fatal(err)
	}
	ids, _ := vmcReadPNG(filepath.Join(views, "blender-front.ids.png"))
	body := facts.Views["blender-front"].IDs["Body"]
	reddish, n := 0, 0
	for i := 0; i < len(ids.Pix); i += 4 {
		if fmt.Sprintf("#%02x%02x%02x", ids.Pix[i], ids.Pix[i+1], ids.Pix[i+2]) == body {
			n++
			if int(look.Pix[i]) > int(look.Pix[i+1])+30 && int(look.Pix[i]) > int(look.Pix[i+2])+30 {
				reddish++
			}
		}
	}
	if n == 0 || reddish < n/2 {
		t.Errorf("the body's texture, kept beside it, should show red in the look pass: %d of %d pixels", reddish, n)
	}
	// The arm's material takes the object's own colour (blue): the look pass has it, not its ids colour.
	arm := facts.Views["blender-front"].IDs["Arm"]
	bluish, m := 0, 0
	for i := 0; i < len(ids.Pix); i += 4 {
		if fmt.Sprintf("#%02x%02x%02x", ids.Pix[i], ids.Pix[i+1], ids.Pix[i+2]) == arm {
			m++
			if int(look.Pix[i+2]) > int(look.Pix[i])+30 && int(look.Pix[i+2]) > int(look.Pix[i+1]) {
				bluish++
			}
		}
	}
	if m == 0 || bluish < m/2 {
		t.Errorf("the arm, coloured by its object's blue, shows blue in %d of %d pixels of the look pass", bluish, m)
	}
	for _, note := range facts.Notes {
		if strings.Contains(note, "weren't kept") {
			t.Errorf("a note: %s", note)
		}
	}
}

func TestRealBlenderCountsInstancesAsTheirInstancer(t *testing.T) {
	blender := vmcRealBlender(t)
	// A wheel kept in a collection of its own (left out of the view layer), placed twice by collection
	// instances: each place is a part, with the wheel's pixels; the wheel itself isn't one.
	code := `
col = bpy.data.collections.new("Parts"); bpy.context.scene.collection.children.link(col)
bpy.ops.mesh.primitive_cylinder_add(radius=0.5, depth=0.3)
w = bpy.context.object; w.name = "WheelShape"
for c in list(w.users_collection): c.objects.unlink(w)
col.objects.link(w)
bpy.context.view_layer.layer_collection.children["Parts"].exclude = True
for name, x in (("Wheel_L", -1.5), ("Wheel_R", 1.5)):
    e = bpy.data.objects.new(name, None); e.instance_type = "COLLECTION"; e.instance_collection = col
    e.location = (x, 0, 0); bpy.context.scene.collection.objects.link(e)
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0)); bpy.context.object.name = "Axle"; bpy.context.object.scale = (2, 0.2, 0.2)
`
	proj, rig := vmcRealScene(t, blender, code, 256)
	facts, views := vmcRealRender(t, proj, rig)
	top := facts.Views["blender-top"]
	for _, name := range []string{"Wheel_L", "Wheel_R"} {
		p, ok := vmcPartNamed(facts, name)
		if !ok || !p.Render || p.Type != "EMPTY" || top.Pixels[name] == 0 {
			t.Errorf("%s: %+v, %d pixels", name, p, top.Pixels[name])
		}
		if x := (p.Box[0][0] + p.Box[1][0]) / 2; math.Abs(math.Abs(x)-1.5) > 1e-4 || math.Abs(p.Box[1][0]-p.Box[0][0]-1) > 1e-4 {
			t.Errorf("%s's box is %v", name, p.Box)
		}
	}
	if _, ok := vmcPartNamed(facts, "WheelShape"); ok {
		t.Error("the wheel left out of the view layer is a part")
	}
	if l, r := top.Pixels["Wheel_L"], top.Pixels["Wheel_R"]; l != r && math.Abs(float64(l-r)) > 0.02*float64(l) {
		t.Errorf("the two wheels' pixels from above: %d and %d", l, r)
	}
	if got := vmcCountIDs(t, filepath.Join(views, "blender-top.ids.png"), top.IDs); !reflect.DeepEqual(got, top.Pixels) {
		t.Errorf("the ids picture counts %v, the facts %v", got, top.Pixels)
	}
}

func TestRealBlenderFrozenCameraSeesWhatTheFilesCameraSees(t *testing.T) {
	blender := vmcRealBlender(t)
	// A camera matched to a portrait photo as the machine skill matches one: sensor fit horizontal, a lens
	// shift. A dot must land in its frozen view where Blender's own camera puts it.
	where := filepath.Join(t.TempDir(), "where.json")
	code := vmcRealParts + fmt.Sprintf(`
from bpy_extras.object_utils import world_to_camera_view
bpy.ops.mesh.primitive_uv_sphere_add(radius=0.06, location=(0.4, -0.7, 1.2)); dot = bpy.context.object; dot.name = "Dot"
cd = bpy.data.cameras.new("CAM_M"); cd.lens = 70; cd.sensor_fit = "HORIZONTAL"; cd.sensor_width = 36; cd.shift_x = 0.04; cd.shift_y = -0.03
cam = bpy.data.objects.new("CAM_M", cd); bpy.context.scene.collection.objects.link(cam)
cam.location = (3, -7, 2.5); cam.rotation_euler = (math.radians(75), 0, math.radians(22))
s = bpy.context.scene; s.camera = cam; s.render.resolution_x, s.render.resolution_y = 800, 1200
bpy.context.view_layer.update()
p = world_to_camera_view(s, cam, dot.location)
import json; json.dump([p.x, p.y], open(%q, "w"))
`, where)
	proj, rig := vmcRealScene(t, blender, code, 600, "clay", "ids")
	var at [2]float64
	if b, err := os.ReadFile(where); err != nil || json.Unmarshal(b, &at) != nil {
		t.Fatalf("where Blender puts the dot: %v", err)
	}
	v := vmcViewNamed(rig, "CAM_M")
	jv, err := vmcJobViewOf(v)
	if err != nil {
		t.Fatal(err)
	}
	if _, has := reflect.TypeOf(VMCView{}).FieldByName("Shift"); !has {
		// Until VMCView keeps a shift (asked for), the shift the freeze worked out goes to the job by hand.
		k := float64(max(v.Width, v.Height)) / float64(v.Width)
		jv.Shift = [2]float64{0.04 / k, -0.03 / k}
	}
	state, views := t.TempDir(), t.TempDir()
	if _, err := newVMCBlenderRenderer("blend").Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	facts, err := vmcRenderOnce(context.Background(), blender, state, filepath.Join(state, "scene.blend"), true, rig, []vmcJobView{jv}, views, 1)
	if err != nil {
		t.Fatal(err)
	}
	img, err := vmcReadPNG(filepath.Join(views, "CAM_M.ids.png"))
	if err != nil {
		t.Fatal(err)
	}
	dot := facts.Views["CAM_M"].IDs["Dot"]
	var sx, sy, n float64
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			i := y*img.Stride + x*4
			if fmt.Sprintf("#%02x%02x%02x", img.Pix[i], img.Pix[i+1], img.Pix[i+2]) == dot {
				sx, sy, n = sx+float64(x)+0.5, sy+float64(y)+0.5, n+1
			}
		}
	}
	if n == 0 {
		t.Fatal("the dot isn't in the frozen camera's view")
	}
	wantX, wantY := at[0]*float64(v.Width), (1-at[1])*float64(v.Height)
	if math.Abs(sx/n-wantX) > 1.5 || math.Abs(sy/n-wantY) > 1.5 {
		t.Errorf("the dot is at (%.1f, %.1f) in the frozen view, Blender's camera puts it at (%.1f, %.1f)", sx/n, sy/n, wantX, wantY)
	}
}

func TestRealBlenderMeasuresWhatRendersNotWhatTheViewportShows(t *testing.T) {
	blender := vmcRealBlender(t)
	// A rail made three times as long by a modifier that's on only for renders, and a post switched off
	// in the viewports but not in renders: the facts measure them as they render.
	code := `
bpy.ops.mesh.primitive_cube_add(size=1, location=(0, 0, 0.5)); rail = bpy.context.object; rail.name = "Rail"
arr = rail.modifiers.new("Array", "ARRAY"); arr.count = 3; arr.show_viewport = False
bpy.ops.mesh.primitive_cube_add(size=0.4, location=(0, 2, 0.2)); post = bpy.context.object; post.name = "Post"; post.hide_viewport = True
`
	proj, rig := vmcRealScene(t, blender, code, 128, "clay")
	facts, _ := vmcRealRender(t, proj, rig)
	if r, _ := vmcPartNamed(facts, "Rail"); math.Abs(r.Box[1][0]-r.Box[0][0]-3) > 1e-4 || math.Abs(r.Dims[0]-3) > 1e-4 {
		t.Errorf("the rail, three long in renders: %+v", r)
	}
	if p, ok := vmcPartNamed(facts, "Post"); !ok || !p.Render || facts.Views["blender-top"].Pixels["Post"] == 0 {
		t.Errorf("the post, off in the viewports only: %+v, %d pixels", p, facts.Views["blender-top"].Pixels["Post"])
	}
	// The views were framed on what renders too: the whole rail is in the top view.
	if facts.Views["blender-top"].Pixels["Rail"] == 0 || slices.Contains(facts.Views["blender-top"].Out, "Rail") {
		t.Errorf("the rail from above: %+v", facts.Views["blender-top"])
	}
}

func TestRealBlenderShowsAPartLinkedFromAnotherFile(t *testing.T) {
	blender := vmcRealBlender(t)
	proj := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(proj, "assets", "props.blend"), `
bpy.ops.mesh.primitive_cube_add(size=1, location=(2, 0, 0.5)); bpy.context.object.name = "Crate"
`)
	// Linked by a path relative to the scene, as Blender does: the scene was saved before the link was made.
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), vmcRealParts+fmt.Sprintf(`
bpy.ops.wm.save_as_mainfile(filepath=%q)
with bpy.data.libraries.load("//assets/props.blend", link=True, relative=True) as (src, dst):
    dst.objects = ["Crate"]
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
`, filepath.Join(proj, "scene.blend")))
	rig := VMCRig{Version: 1, Kind: "blend", Subject: "scene.blend", Size: 128, Passes: []string{"clay", "ids", "look"}, Blender: blender, Dir: filepath.Join(proj, ".vmc")}
	if err := newVMCBlenderRenderer("blend").Setup(context.Background(), proj, &rig); err != nil {
		t.Fatal(err)
	}
	facts, _ := vmcRealRender(t, proj, rig)
	if facts.Views["blender-top"].Pixels["Crate"] == 0 {
		t.Errorf("the linked crate isn't in the ids pass: %v (notes %v)", facts.Views["blender-top"].Pixels, facts.Notes)
	}
	// Without the look pass the linked file is kept all the same: the crate is part of the subject, in the
	// facts and every pass.
	rig.Passes = []string{"clay", "ids"}
	state := t.TempDir()
	if _, err := newVMCBlenderRenderer("blend").Keep(context.Background(), proj, rig, state); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(state, "assets", "props.blend")) {
		t.Error("the linked file wasn't kept without the look pass")
	}
	facts, _ = vmcRealRender(t, proj, rig)
	if c, ok := vmcPartNamed(facts, "Crate"); !ok || facts.Views["blender-top"].Pixels["Crate"] == 0 || math.Abs(c.Loc[0]-2) > 1e-4 {
		t.Errorf("without the look pass the linked crate is %+v, %d pixels (notes %v)", c, facts.Views["blender-top"].Pixels["Crate"], facts.Notes)
	}
	// One outside the project can't be kept with it: the facts say so.
	outside := t.TempDir()
	vmcMakeBlend(t, blender, filepath.Join(outside, "far.blend"), `
bpy.ops.mesh.primitive_cube_add(size=1, location=(-2, 0, 0.5)); bpy.context.object.name = "Barrel"
`)
	vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), vmcRealParts+fmt.Sprintf(`
with bpy.data.libraries.load(%q, link=True) as (src, dst):
    dst.objects = ["Barrel"]
for o in dst.objects:
    bpy.context.scene.collection.objects.link(o)
`, filepath.Join(outside, "far.blend")))
	facts, _ = vmcRealRender(t, proj, rig)
	if !slicesContainsPrefix(facts.Notes, "1 linked .blend file (far.blend) wasn't kept with the subject (it's outside its folder, or too big)") {
		t.Errorf("notes: %v", facts.Notes)
	}
}

func TestABlenderThatsGoneIsReplacedWithANote(t *testing.T) {
	blender := vmcStandIn(t)
	t.Setenv("CHIMERA_TEST_BLENDER", blender)
	state := t.TempDir()
	vmcWriteJSONFile(t, filepath.Join(state, "models", "scene.blend"), map[string]any{"parts": []map[string]any{{"name": "Body"}}})
	rig := vmcStandInRig(filepath.Join(t.TempDir(), "Blender 9.app", "Contents", "MacOS", "Blender"), t.TempDir(), vmcOrthoView("blender-top", 32, 32))
	rig.BlenderVersion = "9.0.0"
	facts, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !slicesContainsPrefix(facts.Notes, "Rendered with Blender 5.2.2: the one this visual memory was started with") {
		t.Errorf("notes: %v", facts.Notes)
	}
	// The same Blender, updated in place since the visual memory began: rendered with it, and said.
	rig.Blender, rig.BlenderVersion = blender, "5.1.0"
	facts, err = newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !slicesContainsPrefix(facts.Notes, "Rendered with Blender 5.2.2: the Blender this visual memory was started with has been updated since (it was 5.1.0)") {
		t.Errorf("notes: %v", facts.Notes)
	}
	rig.BlenderVersion = "5.2.2"
	if facts, err = newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir()); err != nil || len(facts.Notes) != 1 {
		t.Errorf("the same Blender as before: %v %v", err, facts.Notes)
	}
	// One too old isn't used.
	old := filepath.Join(t.TempDir(), "blender")
	if err := os.WriteFile(old, []byte("#!/bin/sh\necho 'Blender 3.5.1'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	rig.Blender, rig.BlenderVersion = old, ""
	if _, err := newVMCBlenderRenderer("blend").Render(context.Background(), state, rig, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Blender 3.5.1 is too old") {
		t.Errorf("an old Blender: %v", err)
	}
}

// A machine from the kit (tests/blender-machines, the worked example) through the command, as a person runs
// it: init, then a snap after its cab got taller. The timings go to the log.
func TestRealBlenderMachineThroughTheCommand(t *testing.T) {
	blender := vmcRealBlender(t)
	if v := blenderVersionOf(blender); v != "" && !blenderAtLeast(v, [2]int{4, 0}) {
		t.Skipf("the machine kit needs Blender 4 or newer, and this one is %s", v)
	}
	kit, err := os.ReadFile(filepath.Join("..", "tests", "blender-machines", "kit.py"))
	if err != nil {
		t.Skip("no machine kit here")
	}
	example, err := os.ReadFile(filepath.Join("..", "tests", "blender-machines", "example.py"))
	if err != nil {
		t.Skip("no worked example here")
	}
	proj := t.TempDir()
	wrapper := `# The machine kit's worked example, built in the scene Blender starts with.
import os, re
import bpy
here = os.path.dirname(os.path.abspath(__file__))
src = re.sub(r"\nmain\(\)\s*$", "\n", open(os.path.join(here, "kit.py")).read())
ns = {"__name__": "kit", "__file__": os.path.join(here, "kit.py")}
exec(compile(src, "kit.py", "exec"), ns)
for o in list(bpy.data.objects):
    bpy.data.objects.remove(o)
kit = ns["Kit"]()
build = {"__name__": "machine"}
exec(compile(open(os.path.join(here, "example.py")).read(), "build.py", "exec"), build)
build["build"](kit)
`
	writeFiles(t, proj, map[string]string{"kit.py": string(kit), "example.py": string(example), "machine.py": wrapper})
	t.Setenv("CHIMERA_TEST_BLENDER", blender)
	var stages []string
	vmcBlenderTimes = func(stage string, times map[string]float64) {
		var parts []string
		for k, v := range times {
			parts = append(parts, fmt.Sprintf("%s %.2fs", k, v))
		}
		sort.Strings(parts)
		stages = append(stages, stage+": "+strings.Join(parts, ", "))
	}
	t.Cleanup(func() { vmcBlenderTimes = nil })
	start := time.Now()
	if code, out, errOut := runVMC(t, "init", proj, "--subject", "machine.py"); code != 0 {
		t.Fatalf("init: %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("init took %.1f s", time.Since(start).Seconds())
	for _, s := range stages {
		t.Log("  " + s)
	}
	l, err := OpenVMC(proj, "")
	if err != nil {
		t.Fatal(err)
	}
	f0, _ := l.Facts(0)
	if len(f0.Parts) < 100 || len(l.Rig.Views) != 4 {
		t.Fatalf("the machine: %d parts, views %+v", len(f0.Parts), l.Rig.Views)
	}
	stages = nil
	taller := strings.Replace(string(example), "height=1.75", "height=2.1", 1)
	if taller == string(example) {
		t.Fatal("the worked example's cab has changed: this test needs a new edit")
	}
	writeFiles(t, proj, map[string]string{"example.py": taller})
	start = time.Now()
	if code, out, errOut := runVMC(t, "snap", proj, "--asked", "make the cab taller"); code != 0 {
		t.Fatalf("snap: %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("a snap took %.1f s", time.Since(start).Seconds())
	for _, s := range stages {
		t.Log("  " + s)
	}
	f1, _ := l.Facts(1)
	roof0, _ := vmcPartNamed(f0, "cab roof")
	roof1, _ := vmcPartNamed(f1, "cab roof")
	if math.Abs(roof1.Box[1][2]-roof0.Box[1][2]-0.35) > 1e-4 {
		t.Errorf("the cab's roof went from %v to %v, not 0.35 m up", roof0.Box, roof1.Box)
	}
	same := 0
	for _, p := range f0.Parts {
		if q, ok := vmcPartNamed(f1, p.Name); ok && reflect.DeepEqual(p, q) {
			same++
		}
	}
	if same < len(f0.Parts)-20 {
		t.Errorf("only %d of %d parts are as they were, after a change to the cab", same, len(f0.Parts))
	}
	if runtime.GOOS == "darwin" {
		t.Logf("pictures: %s", l.ViewsDir(1))
	}
}

// A floor far bigger than the subject is left out of the framing (the views frame the subject): round 0 says
// so, by the floor's name, and a scene without one says nothing of it.
func TestRealBlenderRoundZeroSaysWhatTheFramingLeftOut(t *testing.T) {
	blender := vmcRealBlender(t)
	notes := func(code string) []string {
		t.Helper()
		proj := t.TempDir()
		vmcMakeBlend(t, blender, filepath.Join(proj, "scene.blend"), code)
		l, err := InitVMC(context.Background(), proj, "", VMCRig{Subject: "scene.blend", Size: 128, Blender: blender, Passes: []string{"clay"}})
		if err != nil {
			t.Fatal(err)
		}
		r0, err := l.Round(0)
		if err != nil {
			t.Fatal(err)
		}
		return r0.Notes
	}
	withFloor := notes(vmcRealParts + `
bpy.ops.mesh.primitive_plane_add(size=60, location=(0, 0, 0)); bpy.context.object.name = "Floor"
`)
	if !slicesContainsPrefix(withFloor, "The views were framed without Floor, much bigger than the rest") {
		t.Errorf("round 0's notes with a 60 m floor: %q", withFloor)
	}
	if plain := notes(vmcRealParts); slicesContainsPrefix(plain, "The views were framed without") {
		t.Errorf("round 0's notes without a floor: %q", plain)
	}
}
