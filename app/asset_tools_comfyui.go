package main

// asset_tools_comfyui.go: the installs on the Models page that work through ComfyUI (Dec 22 2026: "is there a way to
// bake our own version of comfyUI into the app"). The person sees two rows beside the other picture and 3D tools, and
// never ComfyUI:
//
//   - 3D models with textures (trellis): Chimera's own ComfyUI and what one object needs, TRELLIS.2, the model it looks
//     at the picture with, its two decoders and the one that cuts the object out: 9 GB, with the trellis-3d Head.
//   - 3D scenes from a picture (scenes): seven more files, 29 GB, on the first row and Blender, with the room-3d Head.
//
// Everything is in ~/chimera-tools/comfyui: ComfyUI's code at one commit, in ComfyUI/ (a GitHub archive, checked by what
// it unpacks to), a Python 3.12 of its own in venv/ with a pinned list of packages (asset_tools_comfyui*.txt), and the
// models in models/, once, for every Head that uses them. On a Mac Chimera's fixes for Apple's GPU go into its
// custom_nodes (the room-3d Head carries them). comfy.go starts it and stops it.
//
// A ComfyUI the person has themselves is never changed. A model file it has already, the same size and the same
// SHA-256, isn't downloaded again: on a Mac it's cloned (both share the same bytes on the drive until one changes, so
// it takes no room), elsewhere linked, or copied when it's on another drive.

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed asset_tools_comfyui.txt
var comfyLockMac string

//go:embed asset_tools_comfyui_win.txt
var comfyLockPC string

const (
	comfyRepo   = "Comfy-Org/ComfyUI"
	comfyCommit = "99f408ea70e14e524683b6f207ff9e149cb939e8" // its v0.47.2
	comfyNode   = "chimera_mps_fixes"                        // what room-3d carries in comfyui/, for ComfyUI's custom_nodes
	comfyPython = "3.12"
)

// comfyTree is what that commit's archive unpacks to (treeSum). The archive itself is made by GitHub when it's asked
// for, and its bytes may differ from one year to the next; the files in it can't. A variable, for tests.
var comfyTree = "8b8acf943e520d805c50a5f943d4230e7b2cfbe88236611e69e7c5bcdad69b0b"

// comfyModel is one model file as ComfyUI keeps it: in which folder of its models, and where it's downloaded from.
type comfyModel struct {
	Dir       string
	Repo, Rev string
	hfFile
}

func (m comfyModel) name() string            { return path.Base(m.Path) }
func (m comfyModel) at(models string) string { return filepath.Join(models, m.Dir, m.name()) }
func (m comfyModel) from() string {
	return hfModel{Repo: m.Repo, Rev: m.Rev}.url(m.hfFile)
}

const (
	comfyPixal   = "Comfy-Org/Pixal3D"
	comfyPixalAt = "18e1dedea2294d98e81a74897e6e760fb268ac07"
	comfyKlein   = "Comfy-Org/Flux-2-Klein-4B"
	comfyKleinAt = "5b3abca5c0dc1ecd4eaf3340868d09063fc1c965"
	comfyZ       = "Comfy-Org/Z-Image-Turbo"
	comfyZAt     = "6fc90a3b1b653e935a0d175e260736de25b84df5"
)

// comfyModels are the files each row adds, at pinned revisions of Comfy-Org's repositories (what the Heads' workflows
// name; TestTheComfyRowsBringWhatTheHeadsAskFor).
var comfyModels = map[string][]comfyModel{
	"trellis": {
		{"diffusion_models", "Comfy-Org/TRELLIS.2", "430a9d09b2416687018c8fe8edced2ad4858a439", hfFile{Path: "diffusion_models/trellis_2_int8_convrot.safetensors", Size: 5253048192, SHA256: "d01952ad137213f6a868f86b6b877026276f84af5eec23069217475a0bad3a31"}},
		{"clip_vision", comfyPixal, comfyPixalAt, hfFile{Path: "clip_vision/dino_v3_L_naf_fp32.safetensors", Size: 1215214176, SHA256: "4ad2ec4e0879a5b5b04cd97325cc37da954a7b6edca5170b86510f17f2b2290f"}},
		{"vae", comfyPixal, comfyPixalAt, hfFile{Path: "vae/trellis_2_shape_vae_bf16.safetensors", Size: 1095844024, SHA256: "de0cb4949a76c59ee5c091a995a69bcc8c51d5aeda939f0c641a50d2a72341f4"}},
		{"vae", comfyPixal, comfyPixalAt, hfFile{Path: "vae/trellis_2_texture_vae_bf16.safetensors", Size: 948461364, SHA256: "714e5ebf094a610e12a8e3b5175c18a62f37f6ea4218acb6073644456b73ab0e"}},
		{"background_removal", "Comfy-Org/BiRefNet", "884af709e9b795d89dafbf97f29c8d6a2386f5c6", hfFile{Path: "background_removal/birefnet.safetensors", Size: 444473596, SHA256: "9ab37426bf4de0567af6b5d21b16151357149139362e6e8992021b8ce356a154"}},
	},
	"scenes": {
		{"diffusion_models", comfyPixal, comfyPixalAt, hfFile{Path: "diffusion_models/pixal3d_int8_convrot.safetensors", Size: 5584555824, SHA256: "4621eac3b715484f79303c7152af641fe0b2b14f4d0e3d394fd6922d00f955ec"}},
		{"geometry_estimation", "Comfy-Org/MoGe", "1484985258ba7ef45c314144fcf0e90924ffbf44", hfFile{Path: "geometry_estimation/moge_2_vitl_normal_fp16.safetensors", Size: 661859924, SHA256: "cb1a692d03235671e959e81360d7b4d9f44aefadb1f852d6ca6aa17799d5e31f"}},
		{"diffusion_models", comfyKlein, comfyKleinAt, hfFile{Path: "split_files/diffusion_models/flux-2-klein-4b.safetensors", Size: 7751105712, SHA256: "ec3d4e733a771f61c052fb4856c48b336c55eaf2c65487c2a1faeb9bbda7a343"}},
		{"text_encoders", comfyKlein, comfyKleinAt, hfFile{Path: "split_files/text_encoders/qwen_3_4b.safetensors", Size: 8044982048, SHA256: "6c671498573ac2f7a5501502ccce8d2b08ea6ca2f661c458e708f36b36edfc5a"}},
		{"vae", comfyKlein, comfyKleinAt, hfFile{Path: "split_files/vae/flux2-vae.safetensors", Size: 336211292, SHA256: "868fe7b343cc8f3a19dbcfcafbc3d5f888802be3f89bd81b65b3621a066ce8f3"}},
		{"diffusion_models", comfyZ, comfyZAt, hfFile{Path: "split_files/diffusion_models/z_image_turbo_int8_convrot.safetensors", Size: 6201001296, SHA256: "be517ebd47c912a5626a588e1aeea43e6be4a43c0cdcd2b48a2a780d9f358635"}},
		{"vae", comfyZ, comfyZAt, hfFile{Path: "split_files/vae/ae.safetensors", Size: 335304388, SHA256: "afc8e28272cd15db3919bacdb6918ce9c1ed22e96cb12c4d5ed0fba823529e38"}},
	},
}

const comfyLicense = "TRELLIS.2 and the model that cuts the object out (BiRefNet) are under the MIT licence, ComfyUI under the GPL 3.0. TRELLIS.2 looks at the picture through Meta's DINOv3: installing it accepts Meta's DINOv3 licence, which is free, for paid work too, but not for weapons, military or nuclear use."

const comfyScenesLicense = "MoGe-2, which measures the picture, is for non-commercial use only: Microsoft gives its weights under CC BY-NC-SA 4.0. Pixal3D is under the MIT licence, FLUX.2 klein 4B and Z-Image Turbo under Apache 2.0."

const (
	trellisWhat = "Turns a picture of one object into a 3D model with its colours, metal, roughness and bumps, thinned for games. TRELLIS.2 makes it, in a ComfyUI of Chimera's own that starts for a model and stops after: there's nothing to open or keep running."
	scenesWhat  = "Rebuilds what a picture shows (a room, a street, a landscape) as a 3D scene: each thing in it a model of its own with its textures, put where the picture shows it. A long job: 20 minutes to over an hour. It also needs a model in Ollama that reads pictures (qwen3.5:9b, or any Qwen that does)."
)

var trellisSpec = assetToolSpec{ID: "trellis", Name: "3D models with textures", Head: "trellis-3d", SizeGB: 10,
	From: "Hugging Face, GitHub and the Python package index",
	What: trellisWhat + " About 4 minutes a model on a Mac Studio, and it wants about 16 GB of memory free while it works.", License: comfyLicense}

var scenesSpec = assetToolSpec{ID: "scenes", Name: "3D scenes from a picture", Head: "room-3d", SizeGB: 29, Deps: []string{"blender", "trellis"},
	From: "Hugging Face", What: scenesWhat, License: comfyScenesLicense}

// trellisSpecPC is the same on a PC, where PyTorch for CUDA takes more room.
var trellisSpecPC = assetToolSpec{ID: "trellis", Name: trellisSpec.Name, Head: trellisSpec.Head, SizeGB: 16,
	From: "Hugging Face, GitHub, PyTorch's site and the Python package index",
	What: trellisWhat + " A few minutes a model on a card with 16 GB.", License: comfyLicense}

// comfyWhyNot says why a row can't be installed on this Mac ("" when it can): PyTorch's builds, MLX's (mflux) and
// onnxruntime's (Hunyuan3D, which the rig Head builds on) want macOS 14, and songs a newer one still (songsLeastMac). One
// that works here already does.
func (a *App) comfyWhyNot(s assetToolSpec) string {
	if s.Head == "" || !strings.HasPrefix(assetPlatform, "darwin/") {
		return ""
	}
	if p := a.tools.Plugin(s.Head); p != nil && p.Probe.Have {
		return ""
	}
	least := "14"
	if s.ID == songsSpec.ID {
		least = songsLeastMac
	}
	major, _, _ := strings.Cut(a.sysInfo().OSVersion, ".")
	if _, err := strconv.Atoi(major); err == nil && versionLess(a.sysInfo().OSVersion, least) {
		return "This needs macOS " + least + " or newer, and this Mac has macOS " + a.sysInfo().OSVersion + "."
	}
	return ""
}

// comfyLockSum is what its Python's mark says once that list is in it.
func comfyLockSum() string {
	if assetOnPC() {
		return lockSum(comfyLockPC)
	}
	h := sha256.Sum256([]byte(comfyLockMac))
	return hex.EncodeToString(h[:16])
}

func comfyCode(dir string) string { return filepath.Join(dir, "ComfyUI") }

const comfyUnfinished = "unfinished"

// comfyMark is the file that says ComfyUI's code is one Chimera put there, and which version (comfyUnfinished while
// it's being put there).
func comfyMark(dir string) string { return filepath.Join(comfyCode(dir), ".chimera-code") }

// comfyStartOver makes room for ComfyUI's code. Nothing of another version stays: what's there is Chimera's own copy, by
// its mark. The new mark comes first, so a copy cut off half way is known as Chimera's, and as unfinished.
func comfyStartOver(dir string) error {
	if err := os.RemoveAll(comfyCode(dir)); err != nil {
		return err
	}
	if err := os.MkdirAll(comfyCode(dir), 0o755); err != nil {
		return err
	}
	return os.WriteFile(comfyMark(dir), []byte(comfyUnfinished+"\n"), 0o644)
}

// comfyCutOff says whether Chimera ended as it was putting ComfyUI's code there: what's there isn't all of it.
func comfyCutOff(dir string) bool {
	b, _ := os.ReadFile(comfyMark(dir))
	return strings.TrimSpace(string(b)) == comfyUnfinished
}

// comfyCodeThere says whether ComfyUI's code is there, at the commit this Chimera pins.
func comfyCodeThere(dir string) bool {
	b, err := os.ReadFile(comfyMark(dir))
	return err == nil && strings.TrimSpace(string(b)) == comfyTree && fileExists(filepath.Join(comfyCode(dir), "main.py"))
}

func comfyPackagesThere(dir string) bool {
	b, err := os.ReadFile(pcPackagesMark(dir))
	return err == nil && strings.TrimSpace(string(b)) == comfyLockSum() && fileExists(pcVenvPython(dir))
}

// comfyTriedMark is the file that says this ComfyUI has started here once and worked. An install stopped after its
// packages went in, as its models came, still owes that start.
func comfyTriedMark(dir string) string { return filepath.Join(dir, "venv", ".chimera-tried") }

func comfyTried(dir string) bool {
	b, err := os.ReadFile(comfyTriedMark(dir))
	return err == nil && strings.TrimSpace(string(b)) == comfyTree+" "+comfyLockSum()
}

// comfyNeed is what one of the rows would still add.
func (a *App) comfyNeed(id string, p assetToolPaths) toolNeed {
	var n toolNeed
	if id == "scenes" && a.ownHead("room-3d") {
		return n // the person's own, on a ComfyUI of theirs: nothing here is for it
	}
	if id != "scenes" { // that one builds on the first row
		if !comfyCodeThere(p.comfy) {
			n.parts, n.room = append(n.parts, "ComfyUI"), n.room+60_000_000
		}
		if !comfyPackagesThere(p.comfy) {
			if assetOnPC() {
				n.parts, n.room = append(n.parts, "Python 3.12 with PyTorch for CUDA and its packages"), n.room+7_000_000_000
			} else {
				n.parts, n.room = append(n.parts, "Python 3.12 and its packages"), n.room+1_200_000_000
			}
		}
	}
	models, theirs, left := filepath.Join(p.comfy, "models"), 0, int64(0)
	for _, m := range comfyModels[id] {
		to := m.at(models)
		if sizeIs(to, m.Size) {
			continue
		}
		part := partSize(to+".incomplete", m.Size)
		if f := theirComfyFile(p, m, false); f != "" && part == 0 {
			if theirs++; !sameDrive(f, p.comfy) { // a copy of its own, then
				n.room += m.Size
			}
			continue
		}
		left += m.Size - part
	}
	if left > 0 {
		n.parts, n.bytes = append(n.parts, "its models ("+gbWords(left)+")"), n.bytes+left
	}
	if theirs > 0 {
		n.parts = append(n.parts, countOf(theirs, "model file", "model files")+" your own ComfyUI has already (no download)")
	}
	return n
}

// theirComfyFolders are the models folders of a ComfyUI the person may have set up themselves: where its Heads were told
// it is, and where it's usually put. asked: they've clicked Install. Only then is their Documents folder looked in, where
// ComfyUI's own app keeps its models: macOS may ask them whether Chimera may, which nothing drawn on a page should.
func theirComfyFolders(p assetToolPaths, asked bool) []string {
	var out []string
	add := func(dir string) {
		if dir = filepath.Clean(dir); !slices.Contains(out, dir) && dir != filepath.Join(p.comfy, "models") {
			out = append(out, dir)
		}
	}
	if d := os.Getenv("COMFYUI_DIR"); d != "" {
		add(filepath.Join(homePath(d), "models"))
	}
	for _, d := range []string{".local/share/comfyui", "ComfyUI", "comfyui"} {
		add(filepath.Join(p.home, filepath.FromSlash(d), "models"))
	}
	if asked {
		add(filepath.Join(p.home, "Documents", "ComfyUI", "models"))
	}
	return out
}

// sameDrive says whether two paths are on one drive (or volume), as far as can be told: a file can then be in both
// places and take its room once.
func sameDrive(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.VolumeName(a), filepath.VolumeName(b))
	}
	there := func(p string) string { // where it is, or will be: the nearest folder above it that's there
		for !fileExists(p) && p != filepath.Dir(p) {
			p = filepath.Dir(p)
		}
		return p
	}
	x, xok := driveOf(there(a))
	y, yok := driveOf(there(b))
	return !xok || !yok || x == y
}

// theirComfyFile is that model file in the person's own ComfyUI, by its name and size ("" when it isn't there). Two of
// the folders had other names in older ones.
func theirComfyFile(p assetToolPaths, m comfyModel, asked bool) string {
	dirs := []string{m.Dir}
	switch m.Dir {
	case "diffusion_models":
		dirs = append(dirs, "unet")
	case "text_encoders":
		dirs = append(dirs, "clip")
	}
	for _, models := range theirComfyFolders(p, asked) {
		for _, d := range dirs {
			if f := filepath.Join(models, d, m.name()); sizeIs(f, m.Size) {
				return f
			}
		}
	}
	return ""
}

// macPythons are the places a Mac's Python 3 may be, for the Heads' run.py: Homebrew's, python.org's, the developer
// tools' (findPython leaves that one out without them: it only asks the person to install them), and uv's own, which
// these installs fetch: a Mac with none of the others has that one.
func macPythons() []string {
	out := []string{"/opt/homebrew/bin/python3", "/usr/local/bin/python3", applesPython}
	found, _ := filepath.Glob(filepath.Join(homeDir(), ".local", "share", "uv", "python", "cpython-3.*-macos-aarch64-none", "bin", "python3"))
	for _, f := range found {
		if f = resolved(f); !slices.Contains(out, f) { // where it really is: one of them is a link to another
			out = append(out, f)
		}
	}
	return out
}

// installComfy is the install of any of the rows on ComfyUI.
func (t *AssetTools) installComfy(ctx context.Context, id string, p assetToolPaths, r *assetJobRun) error {
	c, fresh := t.app.comfy, false
	if c == nil {
		return errors.New("this Chimera can't start its own ComfyUI")
	}
	if id != "scenes" {
		var err error
		if fresh, err = t.installComfyItself(ctx, p, r); err != nil {
			return err
		}
	}
	if err := t.comfyModelFiles(ctx, comfyModels[id], p, r); err != nil {
		return err
	}
	if id == "scenes" || !fresh && comfyTried(p.comfy) || (runtime.GOOS == "windows" && !t.app.config().UnsandboxedHeads) { // there it starts once Heads may run
		return nil
	}
	_ = os.Remove(comfyTriedMark(p.comfy))
	resume, err := c.pause(ctx, func(s string) { t.setPhase(r, s) })
	if err != nil {
		return err
	}
	defer resume()
	t.setPhase(r, "Starting ComfyUI once to check it (the first start can take a few minutes)")
	nodes := comfyClasses(comfyHeads()...)
	if !assetOnPC() {
		nodes = append(nodes, "ChimeraMPSConv3dFix")
	}
	err = c.check(ctx, nodes)
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case err == nil:
		return os.WriteFile(comfyTriedMark(p.comfy), []byte(comfyTree+" "+comfyLockSum()+"\n"), 0o644)
	case strings.Contains(err.Error(), noSandbox): // the row says what it waits for (state "allow")
		return nil
	}
	_ = os.Remove(pcPackagesMark(p.comfy)) // not installed after all: the next try goes through its packages again
	return fmt.Errorf("ComfyUI is installed, but it doesn't work here: %w", err)
}

// installComfyItself puts ComfyUI, its Python and its packages in place, once nobody is working with it. fresh says
// whether anything of it changed.
func (t *AssetTools) installComfyItself(ctx context.Context, p assetToolPaths, r *assetJobRun) (fresh bool, err error) {
	code := comfyCode(p.comfy)
	if fileExists(filepath.Join(code, "main.py")) && !fileExists(comfyMark(p.comfy)) {
		return false, fmt.Errorf("there's a ComfyUI in %s that Chimera didn't put there. Move it somewhere else, and install this again", code)
	}
	codeOK := comfyCodeThere(p.comfy) && treeSum(code, comfyNotCode) == comfyTree
	var fix []byte
	fixAt := filepath.Join(code, "custom_nodes", comfyNode, "__init__.py")
	if !assetOnPC() {
		if fix, err = builtinHeads.ReadFile("builtin-heads/room-3d/comfyui/" + comfyNode + "/__init__.py"); err != nil {
			return false, err
		}
	}
	have, _ := os.ReadFile(fixAt)
	fixOK := assetOnPC() || bytes.Equal(have, fix)
	packagesOK := comfyPackagesThere(p.comfy)
	if codeOK && fixOK && packagesOK {
		return false, nil
	}
	resume, err := t.app.comfy.pause(ctx, func(s string) { t.setPhase(r, s) })
	if err != nil {
		return false, err
	}
	defer resume()
	if !codeOK {
		t.setPhase(r, "Downloading ComfyUI (13 MB)")
		if err := fetchTree(ctx, codeloadBase+"/"+comfyRepo+"/tar.gz/"+comfyCommit, code, func(dir string) error {
			if treeSum(dir, nil) != comfyTree {
				return errors.New("what came isn't the version it should be, so it was thrown away (install again to fetch it again)")
			}
			return comfyStartOver(p.comfy)
		}); err != nil {
			return false, fmt.Errorf("ComfyUI: %w", err)
		}
		if err := os.WriteFile(comfyMark(p.comfy), []byte(comfyTree+"\n"), 0o644); err != nil {
			return false, err
		}
	}
	if !assetOnPC() { // the code's own folder may be a new one
		if err := os.MkdirAll(filepath.Dir(fixAt), 0o755); err != nil {
			return false, err
		}
		if err := os.WriteFile(fixAt, fix, 0o644); err != nil {
			return false, err
		}
	}
	if packagesOK {
		return true, nil
	}
	if assetOnPC() {
		return true, t.pcPythonOf(ctx, p, r, p.comfy, comfyPython, comfyLockPC, "PyTorch for CUDA and about 70 more")
	}
	uv, err := t.uvPath(ctx, p, r)
	if err != nil {
		return false, err
	}
	py, venv := pcVenvPython(p.comfy), filepath.Join(p.comfy, "venv")
	if !pythonRuns(ctx, py) {
		t.setPhase(r, "Setting up a Python "+comfyPython+" of its own")
		args := []string{"venv", "--seed", "--managed-python", "--python", comfyPython}
		if fileExists(venv) {
			args = append(args, "--clear")
		}
		if err := t.uvRun(ctx, uv, append(args, venv)...); err != nil {
			return false, fmt.Errorf("its Python couldn't be set up: %w", err)
		}
	}
	t.setPhase(r, "Installing its Python packages: PyTorch and about 70 more (about 350 MB)")
	req := filepath.Join(p.comfy, ".chimera-requirements.txt")
	if err := os.WriteFile(req, []byte(comfyLockMac), 0o644); err != nil {
		return false, err
	}
	if err := t.uvRun(ctx, uv, "pip", "install", "--python", py, "-r", req); err != nil {
		return false, fmt.Errorf("its Python packages didn't install: %w", err)
	}
	return true, os.WriteFile(pcPackagesMark(p.comfy), []byte(comfyLockSum()+"\n"), 0o644)
}

// comfyModelFiles gets a row's model files: from the person's own ComfyUI where it has the same ones, the rest from
// Hugging Face, three at a time.
func (t *AssetTools) comfyModelFiles(ctx context.Context, all []comfyModel, p assetToolPaths, r *assetJobRun) error {
	models := filepath.Join(p.comfy, "models")
	var todo, theirs, rest []comfyModel
	for _, m := range all {
		if to := m.at(models); !sizeIs(to, m.Size) {
			todo = append(todo, m)
			if partSize(to+".incomplete", m.Size) == 0 && theirComfyFile(p, m, true) != "" {
				theirs = append(theirs, m)
			} else {
				rest = append(rest, m)
			}
		}
	}
	if len(todo) == 0 {
		return nil
	}
	if len(theirs) > 0 {
		t.setPhase(r, "Checking "+countOf(len(theirs), "model file", "model files")+" your own ComfyUI has, to share instead of downloading (yours stay as they are)")
		r.prog.reset(sizeOf(theirs))
		var mu sync.Mutex
		if err := eachComfyModel(ctx, theirs, func(ctx context.Context, m comfyModel) error {
			how, err := takeTheirs(ctx, theirComfyFile(p, m, true), m.at(models), m, &r.prog)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil { // not the same file after all, or it couldn't be shared: downloaded like the rest
				log.Printf("asset tools: %s from the person's own ComfyUI: %v; downloading it", m.name(), err)
				mu.Lock()
				rest = append(rest, m)
				mu.Unlock()
				return nil
			}
			log.Printf("asset tools: %s: %s from the person's own ComfyUI", m.name(), how)
			return nil
		}); err != nil {
			return err
		}
	}
	if len(rest) == 0 {
		return nil
	}
	t.setPhase(r, "Downloading its models from Hugging Face ("+countOf(len(rest), "file", "files")+")")
	r.prog.reset(sizeOf(rest))
	return eachComfyModel(ctx, rest, func(ctx context.Context, m comfyModel) error {
		to := m.at(models)
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := fetchChecked(ctx, m.from(), to, m.Size, m.SHA256, false, &r.prog); err != nil {
			return fmt.Errorf("%s: %w", m.name(), err)
		}
		return nil
	})
}

func sizeOf(ms []comfyModel) (n int64) {
	for _, m := range ms {
		n += m.Size
	}
	return n
}

// eachComfyModel does something for each file, three at a time, the biggest first (hfFetchAll).
func eachComfyModel(ctx context.Context, ms []comfyModel, do func(context.Context, comfyModel) error) error {
	files, by := hfModel{}, map[string]comfyModel{}
	for _, m := range ms {
		files.Files = append(files.Files, m.hfFile)
		by[m.Path] = m
	}
	return hfFetchAll(ctx, files, func(ctx context.Context, f hfFile) error { return do(ctx, by[f.Path]) })
}

// takeTheirs has a model file of the person's own ComfyUI at dst too, once its SHA-256 says it's the same one, and says
// how: cloned (a Mac's drive keeps one copy of the bytes until either file changes; cp -c copies between two drives),
// linked (one file with two names), or copied (it's on another drive).
func takeTheirs(ctx context.Context, src, dst string, m comfyModel, prog *dlProgress) (how string, err error) {
	if src == "" {
		return "", errors.New("it's gone")
	}
	if src, err = filepath.EvalSymlinks(src); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(io.MultiWriter(h, progWriter{prog}), ctxReader{ctx, in}, make([]byte, 4<<20)); err != nil {
		return "", err
	}
	if hex.EncodeToString(h.Sum(nil)) != m.SHA256 {
		return "", errors.New("it has the size but not the content of the published one")
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", err
	}
	part := dst + ".sharing"
	_ = os.Remove(part)
	defer os.Remove(part)
	if runtime.GOOS == "darwin" {
		if out, err := exec.CommandContext(ctx, "/bin/cp", "-c", src, part).CombinedOutput(); err != nil {
			return "", fmt.Errorf("cp: %v: %s", err, lastLines(string(out), 1))
		}
		how = "cloned"
	} else if os.Link(src, part) == nil {
		how = "linked"
	} else {
		if _, err := in.Seek(0, io.SeekStart); err != nil {
			return "", err
		}
		out, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
		if err != nil {
			return "", err
		}
		_, err = io.Copy(out, ctxReader{ctx, in})
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return "", err
		}
		how = "copied"
	}
	if !sizeIs(part, m.Size) {
		return "", errors.New("it came out another size")
	}
	return how, stubborn(func() error { return os.Rename(part, dst) })
}

// progWriter counts what's written to it.
type progWriter struct{ p *dlProgress }

func (w progWriter) Write(b []byte) (int, error) { w.p.add(int64(len(b))); return len(b), nil }

// treeSum is a hash of a folder's files: their paths and bytes. skip leaves some out.
func treeSum(dir string, skip func(rel string, d fs.DirEntry) bool) string {
	var names []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		switch {
		case skip != nil && skip(rel, d):
			if d.IsDir() {
				return filepath.SkipDir
			}
		case d.Type().IsRegular():
			names = append(names, rel)
		}
		return nil
	})
	slices.Sort(names)
	h := sha256.New()
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			return ""
		}
		fmt.Fprintf(h, "%s\x00%d\x00", n, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// comfyNotCode is what's in ComfyUI's folder besides its code: Chimera's mark and fixes, and what Python compiled.
func comfyNotCode(rel string, d fs.DirEntry) bool {
	return rel == ".chimera-code" || rel == "custom_nodes/"+comfyNode || d.Name() == "__pycache__"
}

// handedOut are the fingerprints (dirHeadSum) of copies of a Head from Chimera's repository that were put in by hand
// before Chimera carried it, with nothing changed: room-3d 0.2.5, as it was on Dec 5 and Dec 8, whole and as its
// install.sh copies it. They aren't someone's own: Install brings one up to date. Nothing else touches it.
var handedOut = map[string][]string{"room-3d": {"1992049121b34ac4c8756267ad20adb2", "8c1484d069f95bed8d5636e4af5a8e74",
	"2cbff9c51dae039980829358f638e838", "6c1b2343f4440a8c0d3378f07b6c6d1c"}}
