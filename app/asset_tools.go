package main

// asset_tools.go: one-click installs, on the Models page, of the picture and 3D tools
// that game assets are made with (assets_make.go), so another Mac in the network can
// make them without a Terminal: Z-Image Turbo (mflux and its 33 GB model) and
// Hunyuan3D 2.1's shape model (the Mac port, a Python of its own and 8 GB of weights),
// each with the Head that runs it, which Chimera carries (builtin-heads/, copies of the
// repo's heads/). On Nov 30 the person set their MacBook up by hand from a zip and had
// to install mflux and fetch the right Hunyuan3D model themselves; this does it.
//
// Everything lands where the Heads look by default and where
// scripts/chimera-studio-install.sh puts it: mflux as a uv tool (~/.local/bin), the
// picture model in the Hugging Face cache, the port in ~/chimera-tools/hunyuan3d-2.1-mac,
// rembg's model in ~/.u2net. uv itself is Chimera's own copy, fetched once into the data
// folder and checked. Versions are pinned to what runs on the Studio: mflux 0.24.0, the
// model revisions below (the Studio's 3D weights match them byte for byte), the port
// and Tencent's code at the commits the Studio's script pins, and the port's Python
// packages as frozen from its working venv (asset_tools_hunyuan3d.txt).
//
// Only shapes: game assets and rigged characters ask the 3D Head for untextured meshes, and
// texturing needs another 15 GB and a compiled extension (the Studio's script still installs it).
//
// On a Mac with Apple silicon, and on a Windows or Linux PC with an NVIDIA card, where each tool
// is a Python of its own with PyTorch for CUDA (asset_tools_win.go). Rigged characters (Dec 3, the
// person's ask: "cook them into the app so it just works out of the box") need no download of
// their own: Chimera carries the rig Head with its template (builtin-heads/rig-transfer), and its
// install installs what it builds on first, Blender (asset_tools_blender.go) and Hunyuan3D.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed builtin-heads builtin-heads/room-3d/comfyui/chimera_mps_fixes/__init__.py
var builtinHeads embed.FS

//go:embed asset_tools_hunyuan3d.txt
var hunyuanConstraints string

const (
	uvVersion    = "0.13.5"
	mfluxVersion = "0.24.0"

	hyPortRepo     = "VladimirTalyzin/hunyuan3d-2.1-mac"
	hyPortSHA      = "6f4b63bd6419406f40291bca23a7c849bcaae2a3" // as scripts/chimera-studio-install.sh pins them
	hyUpstreamRepo = "Tencent-Hunyuan/Hunyuan3D-2.1"
	hyUpstreamSHA  = "82920d643c0dc2f7bfd7255f45f62d386edfe60c"
)

// What's fetched besides the models, and where from (tests stand in their own).
var (
	githubBase   = "https://github.com"
	codeloadBase = "https://codeload.github.com"

	uvTarSize   int64 = 14365303
	uvTarSHA256       = "743f85035a1996ecb350659e01cd9faea9709829be09b1b4b03c73eaf3c9cd73" // uv-aarch64-apple-darwin.tar.gz, from its release

	u2netSize   int64 = 175997641 // rembg's background model, as rembg itself fetches it
	u2netSHA256       = "8d10d2f3bb75ae3b6d527c77944fc5e7dcd94b29809d47a739a7a728a912b491"

	// freeSpace is the room on the volume a path is on (tests make it small).
	freeSpace = diskFreeBytes
)

// zimageModel is the files mflux reads (the repository's pictures and PDF in assets/ left
// out).
var zimageModel = hfModel{Repo: "Tongyi-MAI/Z-Image-Turbo", Rev: "f332072aa78be7aecdf3ee76d5c247082da564a6", Files: []hfFile{
	{Path: "README.md", Size: 13684, Blob: "352aecd07acc46ad96d42ae6a7ef62f8f17172d5"},
	{Path: "model_index.json", Size: 467, Blob: "570c63a7c5580f63d0a8ed622324f50015dcf914"},
	{Path: "scheduler/scheduler_config.json", Size: 173, Blob: "2349bc43351afa730341d07dd44fce4ace1c4257"},
	{Path: "text_encoder/config.json", Size: 726, Blob: "e49eccdc32f36da9c09cfa0e737084f9e0105e5e"},
	{Path: "text_encoder/generation_config.json", Size: 239, Blob: "20a8a9156fc8c3f25295ca067f61fdf120d517c5"},
	{Path: "text_encoder/model-00001-of-00003.safetensors", Size: 3957900840, SHA256: "328a91d3122359d5547f9d79521205bc0a46e1f79a792dfe650e99fc2d651223"},
	{Path: "text_encoder/model-00002-of-00003.safetensors", Size: 3987450520, SHA256: "6cd087b316306a68c562436b5492edbcf6e16c6dba3a1308279caa5a58e21ca5"},
	{Path: "text_encoder/model-00003-of-00003.safetensors", Size: 99630640, SHA256: "7ca841ee75b9c61267c0c6148fd8d096d3d21b6d3e161256a9b878154f91fc52"},
	{Path: "text_encoder/model.safetensors.index.json", Size: 32819, Blob: "95c0a0059df040d75dc6c396b174382cf61d2f91"},
	{Path: "tokenizer/merges.txt", Size: 1671853, Blob: "31349551d90c7606f325fe0f11bbb8bd5fa0d7c7"},
	{Path: "tokenizer/tokenizer.json", Size: 11422654, SHA256: "aeb13307a71acd8fe81861d94ad54ab689df773318809eed3cbe794b4492dae4"},
	{Path: "tokenizer/tokenizer_config.json", Size: 9732, Blob: "417d038a63fa3de29cfde265caedae14d1a58d92"},
	{Path: "tokenizer/vocab.json", Size: 2776833, Blob: "4783fe10ac3adce15ac8f358ef5462739852c569"},
	{Path: "transformer/config.json", Size: 473, Blob: "c579190a5e03d602a2fd9647221c9d0d9441f150"},
	{Path: "transformer/diffusion_pytorch_model-00001-of-00003.safetensors", Size: 9973693184, SHA256: "95facd593e2549e8252acb571c653d57f7ddb7f1060d4e81712f152555a88804"},
	{Path: "transformer/diffusion_pytorch_model-00002-of-00003.safetensors", Size: 9973714824, SHA256: "a4bbe43ee184a1fb5af4b412d27555f532893bdc3165b1149e304ed82b5d7015"},
	{Path: "transformer/diffusion_pytorch_model-00003-of-00003.safetensors", Size: 4672282880, SHA256: "aba4e37a590e63210878160a718d916d80398f4e1f78ab6c9b2b2a00d92769fa"},
	{Path: "transformer/diffusion_pytorch_model.safetensors.index.json", Size: 48969, Blob: "a3cadc1ed28e334ef58d4e6bbda107e25168ef47"},
	{Path: "vae/config.json", Size: 805, Blob: "894fa30ac1950cef422189d2d4cef11043c62875"},
	{Path: "vae/diffusion_pytorch_model.safetensors", Size: 167666902, SHA256: "f5b59a26851551b67ae1fe58d32e76486e1e812def4696a4bea97f16604d40a3"},
}}

// hunyuanModel is Hunyuan3D 2.1's shape model, as the port's install.sh fetches it
// (its paint model left out).
var hunyuanModel = hfModel{Repo: "tencent/Hunyuan3D-2.1", Rev: "0b94677654c57bb9a6b6845cd7b704ccf551d327", Files: []hfFile{
	{Path: "README.md", Size: 3998, Blob: "cbae35b1bdbe05e418205b0421a0a04f5f76849f"},
	{Path: "hunyuan3d-dit-v2-1/config.yaml", Size: 2078, Blob: "695b7d5c6ba96a7f1f849430da23b21c682d8116"},
	{Path: "hunyuan3d-dit-v2-1/model.fp16.ckpt", Size: 7366389768, SHA256: "6b519fc7242f78e9b5f47ea4d55668fe3d944a2d27332f4ca68d29a6ff603f5e"},
	{Path: "hunyuan3d-vae-v2-1/config.yaml", Size: 409, Blob: "2421cf01f208851258a045d3d85ac4a01f93b6ed"},
	{Path: "hunyuan3d-vae-v2-1/model.fp16.ckpt", Size: 655648152, SHA256: "5cbe97f25e6e7abd4bccc80ab07524ec0c86d24118486a9ba49bb5dfb070288a"},
}}

// assetToolSpec is one tool the Models page offers to install.
type assetToolSpec struct {
	ID, Name, What, Head, License string
	From                          string   // where it downloads from, for the page's question
	SizeGB                        float64  // about what it takes once installed
	Deps                          []string // tools it builds on, installed first when they aren't ready
	Anywhere                      bool     // needs no graphics card: offered wherever there's a build of it

	// WhyNot is, for an Anywhere tool, why there's none for this computer ("": there is).
	WhyNot func() string
	// Here is, for a tool that differs from computer to computer, what it takes on this one's disk, or why there's none
	// for it.
	Here func(a *App) (sizeGB float64, whyNot string)
	// Offered is whether its row shows at all (nil: always).
	Offered func(a *App) bool
	// Now is whether a tool without a Head is ready, and what its row says of it, for one that tells by more than what
	// its install would still add. One that's ready and still needs something is an older one, which Update brings up
	// to date.
	Now func(a *App) (ready bool, note string)
}

var assetToolSpecs = []assetToolSpec{
	{ID: "zimage", Name: "Z-Image Turbo pictures", Head: "zimage-mac", SizeGB: 34, From: "Hugging Face, GitHub and the Python package index",
		What:    "Draws pictures from words, and new versions of a picture: game props, plants, ground and sky, and characters' drawings. mflux and its model, on this Mac's GPU.",
		License: "Z-Image Turbo is under the Apache 2.0 licence."},
	editSpec, // changing a picture, and songs below (asset_tools_songs.go)
	{ID: "hunyuan3d", Name: "Hunyuan3D 3D shapes", Head: "hunyuan3d-mac", SizeGB: 11, From: "Hugging Face, GitHub and the Python package index",
		What:    "Turns a picture of one object into a 3D model: game props, weapons and vehicles. Its shape model with a Python of its own; texturing isn't installed, since game assets don't use it.",
		License: "Tencent's Hunyuan3D 2.1 licence doesn't cover the EU, the UK or South Korea, what it makes included."},
	trellisSpec,
	rigSpec,
	scenesSpec,
	songsSpec,
	blenderSpec,
	chimera3dSpec,
	rembgSpec,
	chromeSpec,
}

// rigSpec is rigged characters: the rig Head and its open template, which Chimera carries, on
// Blender and the 3D Head (Dec 3).
var rigSpec = assetToolSpec{ID: "rig", Name: "Rigged characters", Head: "rig-transfer", SizeGB: 0.004, Deps: []string{"blender", "hunyuan3d"},
	From:    "Chimera itself, which carries the rig Head and its template",
	What:    "Turns a drawing of a character, standing as the template's mannequin does, into a rigged and animated 3D character for games, with 20 animations (walking, running, rolling, sword and pistol moves and more): Hunyuan3D builds its shape, and Blender puts the template's skeleton on it and paints it from the drawing. The template comes with Chimera; Blender and Hunyuan3D 3D shapes are installed first if they aren't.",
	License: "The template is built from Quaternius's public-domain packs (CC0). Tencent's Hunyuan3D 2.1 licence doesn't cover the EU, the UK or South Korea, what it makes included."}

// rembgSpec has no Head of its own: rembg's model, which Hunyuan3D's Head (and the rig Head, and
// a 3D Head made by hand on the same port) cuts the object out of its picture with. Hunyuan3D's
// install gets it too; the person asked for a button of its own (Nov 30).
var rembgSpec = assetToolSpec{ID: "rembg", Name: "Background remover", SizeGB: 0.18, From: "rembg's page on GitHub",
	What:    "Cuts the object out of its picture before a 3D shape is built from it: rembg's u2net model, which the Hunyuan3D Heads use. Hunyuan3D's install gets it too.",
	License: "U²-Net is under the Apache 2.0 licence."}

// assetPlatform is the system the installs are for (tests set "windows/amd64" or "linux/amd64"
// to try a PC's route on a Mac with stand-ins).
var assetPlatform = runtime.GOOS + "/" + runtime.GOARCH

func assetOnWindows() bool { return assetPlatform == "windows/amd64" }

// assetOnPC: a Windows or Linux PC with an Intel or AMD processor, whose tools run on an NVIDIA
// card (asset_tools_win.go).
func assetOnPC() bool { return assetPlatform == "windows/amd64" || assetPlatform == "linux/amd64" }

// assetWhere is this computer, as the page says it.
func assetWhere() string {
	if strings.HasPrefix(assetPlatform, "darwin/") {
		return "this Mac"
	}
	return "this PC"
}

// toolSpecs is the tools this system installs: a Mac's, or a PC's (asset_tools_win.go), without the rows that stay out of
// the app for now (asset_tools_songs.go).
func toolSpecs() []assetToolSpec {
	if assetOnPC() {
		return withDust(rowsShown(assetToolSpecsPC))
	}
	return withDust(rowsShown(assetToolSpecs))
}

func assetToolSpecOf(id string) (assetToolSpec, bool) {
	for _, s := range toolSpecs() {
		if s.ID == id {
			return s, true
		}
	}
	return assetToolSpec{}, false
}

// assetToolsUnsupported says why the installs can't run on this computer ("" on a Mac
// with Apple silicon, or a Windows or Linux PC).
func assetToolsUnsupported() string {
	switch {
	case assetPlatform == "darwin/arm64", assetOnPC():
		return ""
	case strings.HasPrefix(assetPlatform, "windows/"):
		return "These installs need a Windows PC with an Intel or AMD processor and an NVIDIA card."
	case strings.HasPrefix(assetPlatform, "linux/"):
		return "These installs need a Linux PC with an Intel or AMD processor and an NVIDIA card."
	case strings.HasPrefix(assetPlatform, "darwin/"):
		return "These need a Mac with Apple silicon."
	}
	return "These installs are for Macs with Apple silicon, and Windows and Linux PCs with NVIDIA cards."
}

// assetToolsWhyNot is assetToolsUnsupported, and on a PC one with no NVIDIA card.
func (a *App) assetToolsWhyNot() string {
	if why := assetToolsUnsupported(); why != "" {
		return why
	}
	if assetOnPC() && runtime.GOOS+"/"+runtime.GOARCH == assetPlatform && !a.hasNvidia() {
		if runtime.GOOS == "linux" {
			return "These need an NVIDIA graphics card with NVIDIA's own driver, and Chimera found none on this PC (nvidia-smi lists none)."
		}
		return "These need an NVIDIA graphics card, and Chimera found none on this PC."
	}
	return ""
}

// assetToolWhyNot says why one tool can't be installed here ("" when it can).
func (a *App) assetToolWhyNot(s assetToolSpec) string {
	if s.Here != nil {
		_, why := s.Here(a)
		return why
	}
	if s.Anywhere { // each says for itself where there's none of it
		if s.WhyNot == nil {
			return ""
		}
		return s.WhyNot()
	}
	if why := a.assetToolsWhyNot(); why != "" {
		return why
	}
	return a.comfyWhyNot(s)
}

// assetToolPaths is where each part goes, as the Heads look for them (their environment
// variables first).
type assetToolPaths struct {
	home, mflux, hub, port, u2net, uv string
	zimageWin, hunyuanWin             string // a PC's tools (asset_tools_win.go)
	blenderDir                        string // where Blender's install keeps its download, and on a PC Blender
	comfy                             string // Chimera's own ComfyUI (asset_tools_comfyui.go)
}

func (a *App) assetToolPaths() assetToolPaths {
	home, _ := os.UserHomeDir()
	env := func(k, def string) string {
		if v := os.Getenv(k); v != "" {
			return homePath(v)
		}
		return def
	}
	return assetToolPaths{
		home:  home,
		mflux: env("MFLUX_BIN", filepath.Join(home, ".local", "bin", "mflux-generate-z-image-turbo")),
		hub:   hfCacheDir(),
		port:  env("HUNYUAN3D_MAC_DIR", filepath.Join(home, "chimera-tools", "hunyuan3d-2.1-mac")),
		u2net: filepath.Join(env("U2NET_HOME", filepath.Join(home, ".u2net")), "u2net.onnx"),
		uv:    filepath.Join(a.dataDir, "tools", "uv", uvExe()),

		zimageWin:  env("ZIMAGE_WIN_DIR", filepath.Join(home, "chimera-tools", "zimage-win")),
		hunyuanWin: env("HUNYUAN3D_WIN_DIR", filepath.Join(home, "chimera-tools", "hunyuan3d-win")),
		blenderDir: filepath.Join(home, "chimera-tools", "blender"),
		comfy:      comfyHome(),
	}
}

func uvExe() string {
	if assetOnWindows() {
		return "uv.exe"
	}
	return "uv"
}

func (p assetToolPaths) weights() string { return filepath.Join(p.port, "weights", "Hunyuan3D-2.1") }
func (p assetToolPaths) venvPython() string {
	return filepath.Join(p.port, "venv", "bin", "python")
}

// codeThere: the port's code and Tencent's inside it.
func (p assetToolPaths) codeThere() bool {
	return fileExists(filepath.Join(p.port, "paint.py")) && fileExists(filepath.Join(p.port, "requirements_mac.txt")) &&
		fileExists(filepath.Join(p.port, "Hunyuan3D-2.1", "hy3dshape", "hy3dshape", "pipelines.py"))
}

// packagesMark is the file that says the port's Python has the pinned packages.
func (p assetToolPaths) packagesMark() string {
	return filepath.Join(p.port, "venv", ".chimera-packages")
}

func constraintsSum() string {
	h := sha256.Sum256([]byte(hunyuanConstraints))
	return hex.EncodeToString(h[:])
}

// packagesHalf is the file beside a tool's Python that says packages are going into it. They go in one by one, each with
// its name first, so an install that's stopped then leaves some there by name only, and uv takes those for installed ever
// after: a Python with this file beside it is made anew.
func packagesHalf(dir string) string { return filepath.Join(dir, ".chimera-packages-half") }

// mfluxHalf is the same for mflux, whose Python is uv's own.
func (p assetToolPaths) mfluxHalf() string { return packagesHalf(filepath.Dir(filepath.Dir(p.uv))) }

func (p assetToolPaths) mfluxThere() bool { return fileExists(p.mflux) && !fileExists(p.mfluxHalf()) }

func (p assetToolPaths) packagesThere() bool {
	b, err := os.ReadFile(p.packagesMark())
	return err == nil && strings.TrimSpace(string(b)) == constraintsSum() && fileExists(p.venvPython())
}

// toolNeed is what an install would still add: in words, and the bytes it downloads
// and the room it takes besides.
type toolNeed struct {
	parts       []string
	bytes, room int64
}

func (a *App) assetToolNeed(id string, p assetToolPaths) toolNeed {
	var n toolNeed
	if assetOnPC() && (id == "zimage" || id == "hunyuan3d") {
		return a.pcNeed(id, p)
	}
	switch id {
	case "blender":
		return a.blenderNeed(p)
	case "chimera3d":
		return a.c3dNeed(p)
	case "chrome":
		return ownChromeNeed()
	case "trellis", "scenes", "edit", "songs":
		return a.comfyNeed(id, p)
	case "dust":
		return a.dustNeed(p)
	case "zimage":
		if !p.mfluxThere() {
			n.parts, n.room = append(n.parts, "mflux"), n.room+1_300_000_000
		}
		if left := zimageModel.missingInCache(p.hub); left > 0 {
			n.parts, n.bytes = append(n.parts, "the model ("+gbWords(left)+")"), n.bytes+left
		}
	case "hunyuan3d":
		if !p.codeThere() {
			n.parts, n.room = append(n.parts, "the Mac port's code"), n.room+250_000_000
		}
		if !p.packagesThere() {
			n.parts, n.room = append(n.parts, "Python 3.11 and its packages"), n.room+4_500_000_000
		}
		if left := hunyuanModel.missingIn(p.weights()); left > 0 {
			n.parts, n.bytes = append(n.parts, "the shape model ("+gbWords(left)+")"), n.bytes+left
		}
		if !sizeIs(p.u2net, u2netSize) {
			n.parts, n.bytes = append(n.parts, "the background remover's model"), n.bytes+u2netSize-partSize(p.u2net+".incomplete", u2netSize)
		}
	case "rembg":
		if !sizeIs(p.u2net, u2netSize) {
			n.parts, n.bytes = append(n.parts, "the u2net model ("+gbWords(u2netSize)+")"), n.bytes+u2netSize-partSize(p.u2net+".incomplete", u2netSize)
		}
	}
	return n
}

// assetToolNeeds is what an install of a tool would add, its Head included (not what it
// builds on: AssetTools.needs adds that).
func (a *App) assetToolNeeds(spec assetToolSpec, p assetToolPaths) toolNeed {
	n := a.assetToolNeed(spec.ID, p)
	if spec.Head != "" && a.tools != nil && a.tools.Plugin(spec.Head) == nil && !a.headOnDisk(spec.Head) {
		if spec.ID == "rig" {
			n.parts = append(n.parts, "the rig Head with its template (from Chimera)")
		} else {
			n.parts = append(n.parts, "its Head")
		}
	}
	return n
}

// gbWords is a size in words: "33 GB", "8.0 GB", "176 MB".
func gbWords(n int64) string {
	switch {
	case n >= 10e9:
		return fmt.Sprintf("%.0f GB", float64(n)/1e9)
	case n >= 1e9:
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0f MB", max(1, float64(n)/1e6))
}

// AssetToolView is one tool on the Models page.
type AssetToolView struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	What    string        `json:"what"`
	State   string        `json:"state"`           // ready, checking, missing, running, waiting, failed, stopped, unsupported
	Note    string        `json:"note,omitempty"`  // why it isn't ready (the Head's own words when nothing's missing)
	Needs   string        `json:"needs,omitempty"` // what an install would add
	NeedGB  float64       `json:"need_gb,omitempty"`
	FreeGB  float64       `json:"free_gb,omitempty"` // 0 when it isn't known
	SizeGB  float64       `json:"size_gb"`
	License string        `json:"license,omitempty"`
	From    string        `json:"from,omitempty"`
	Where   string        `json:"where"`           // "this Mac" or "this PC"
	There   bool          `json:"there,omitempty"` // what it's for can be done here, with it or without it: there's a browser
	Job     *AssetToolJob `json:"job,omitempty"`
}

// AssetToolJob is an install under way, or how the last one ended.
type AssetToolJob struct {
	State     string  `json:"state"` // running, waiting, done, failed, stopped
	Phase     string  `json:"phase,omitempty"`
	PhaseSecs float64 `json:"phase_secs,omitempty"`
	Done      int64   `json:"done,omitempty"` // bytes of this phase's downloads
	Total     int64   `json:"total,omitempty"`
	Rate      float64 `json:"rate,omitempty"`
	Secs      float64 `json:"secs"`
	Error     string  `json:"error,omitempty"`
	After     string  `json:"after,omitempty"` // the install it's waiting for
}

// AssetTools runs the installs, one at a time (they share the network and uv's cache).
type AssetTools struct {
	app *App

	mu     sync.Mutex
	jobs   map[string]*assetJobRun
	queue  []string
	run    string
	cancel context.CancelFunc

	freeShown  int64      // the room on the disk as the page was last told it (freeAsShown)
	uvOverride string     // tests: a stand-in uv
	uvMu       sync.Mutex // held while uv is looked at or fetched: Python for scripts wants it beside the installs (script_python.go)
}

type assetJobRun struct {
	state, phase, err string
	started, phaseAt  time.Time
	ended             time.Time
	prog              dlProgress
}

func NewAssetTools(a *App) *AssetTools {
	return &AssetTools{app: a, jobs: map[string]*assetJobRun{}}
}

// Views is every tool as the Models page shows it.
func (t *AssetTools) Views() []AssetToolView {
	if t == nil {
		return nil
	}
	p := t.app.assetToolPaths()
	free := freeSpace(p.home)
	t.mu.Lock()
	t.freeShown = freeAsShown(t.freeShown, free)
	free = t.freeShown
	t.mu.Unlock()
	specs := toolSpecs()
	out := make([]AssetToolView, 0, len(specs))
	for _, s := range specs {
		if s.Offered == nil || s.Offered(t.app) {
			out = append(out, t.view(s, p, free))
		}
	}
	return out
}

// freeAsShown is a disk's free room as finely as the page shows it. It changes a little all the time,
// which is no news: the last figure stands until the room is a whole step away from it.
func freeAsShown(last, free int64) int64 {
	step := int64(1e6)
	switch {
	case free >= 100e9:
		step = 1e9
	case free >= 1e9:
		step = 1e8
	}
	if last > 0 && free > last-step && free < last+step {
		return last
	}
	return (free + step/2) / step * step
}

// view is one tool as the Models page shows it.
func (t *AssetTools) view(s assetToolSpec, p assetToolPaths, free int64) AssetToolView {
	v := AssetToolView{ID: s.ID, Name: s.Name, What: s.What, License: s.License, SizeGB: s.SizeGB, From: s.From, Where: assetWhere()}
	if s.Here != nil {
		v.SizeGB, _ = s.Here(t.app)
	}
	if why := t.app.assetToolWhyNot(s); why != "" {
		v.State, v.Note = "unsupported", why
		return v
	}
	var head *installedPlugin
	if t.app.tools != nil && s.Head != "" {
		head = t.app.tools.Plugin(s.Head)
	}
	need := t.needs(s, p)
	ready := head != nil && head.Err == "" && head.Probe.Have &&
		!(head.Probe.ComfyUI && comfyDir() == "") // what it works through was taken off this computer since it was asked
	own, said := s.Head != "" && t.app.ownHead(s.Head), ""
	switch {
	case s.ID == "blender":
		_, _, ready = t.app.blenderNow()
	case s.Now != nil:
		ready, said = s.Now(t.app)
	case s.Head == "": // nothing to probe: what's on disk says
		ready = len(need.parts) == 0
	}
	if ready && s.Now != nil && len(need.parts) > 0 {
		need = t.needs(s, p) // an install may have ended since that was looked at
	}
	older := ready && s.Now != nil && len(need.parts) > 0 // it works, and there's a newer one
	v.Job = t.jobView(s.ID)
	switch {
	case v.Job != nil && (v.Job.State == "running" || v.Job.State == "waiting"):
		v.State = v.Job.State
	case ready && !(older && v.Job != nil && v.Job.State == "failed"):
		v.State, v.Note = "ready", said
	case v.Job != nil && v.Job.State == "failed":
		v.State, v.Note = "failed", v.Job.Error
		if head != nil && len(need.parts) == 0 && strings.HasPrefix(v.Note, headSaysNo) {
			v.Note = headSaysNo + pluginNote(head) // as it says it now: it's asked again when something it waits for changes
		}
	case v.Job != nil && v.Job.State == "stopped":
		v.State = "stopped"
	case head == nil && s.Head != "" && t.app.headOnDisk(s.Head) && len(need.parts) == 0:
		v.State = "checking" // just started: the Head is there, not looked at yet
	case head != nil && strings.HasPrefix(head.Err, noSandbox) && head.Probe.Have && len(need.parts) == 0:
		// installed where Chimera can't sandbox Heads: one runs only once the person allows it
		v.State, v.Note = "allow", allowHeadsNote()
	default:
		v.State = "missing"
	}
	switch {
	case ready && s.ID == "blender":
		v.Note = t.app.blenderNote() // which Blender it is
	case s.ID == "chrome":
		v.There = chromeThere()
	}
	if !ready || older {
		if len(need.parts) > 0 {
			v.Needs = andList(need.parts)
		}
		if v.Note == "" && v.State != "allow" {
			switch {
			case s.ID == "blender":
				v.Note = t.app.blenderNote()
			case s.Now != nil:
				v.Note = said
			case own && head != nil && len(need.parts) == 0:
				v.Note = "Your own " + s.Head + " Head is installed here, which Chimera leaves as it is. It says: " + pluginNote(head)
			case head != nil && len(need.parts) == 0:
				v.Note = pluginNote(head)
			}
		}
		for _, dep := range s.Deps { // what it gets first takes its room too: the rig Head's own 4 MB aren't what Install costs
			if d, ok := assetToolSpecOf(dep); ok && !t.ready(dep) && !own {
				v.SizeGB += d.SizeGB
			}
		}
		v.From = t.comesFrom(s)
		v.NeedGB = float64(need.bytes+need.room) / 1e9 // what it takes; an install also leaves assetToolsMargin free
		v.FreeGB = freeShown(float64(free)/1e9, v.NeedGB)
	}
	return v
}

// comesFrom is where a tool's install downloads from, what it builds on and isn't here yet included.
func (t *AssetTools) comesFrom(s assetToolSpec) string {
	var from []string
	for _, dep := range s.Deps {
		if d, ok := assetToolSpecOf(dep); ok && !t.ready(dep) && !t.app.ownHead(s.Head) {
			from = append(from, strings.Split(strings.ReplaceAll(d.From, " and ", ", "), ", ")...)
		}
	}
	if len(from) == 0 {
		return s.From
	}
	if s.ID != "rig" { // whose own part Chimera carries
		from = append(from, strings.Split(strings.ReplaceAll(s.From, " and ", ", "), ", ")...)
	}
	var once []string
	for _, f := range from {
		if !slices.Contains(once, f) {
			once = append(once, f)
		}
	}
	return andList(once)
}

// ready says whether a tool is installed: ready to use, or on a PC waiting only for the
// person's OK to run Heads unsandboxed.
func (t *AssetTools) ready(id string) bool {
	s, ok := assetToolSpecOf(id)
	if !ok {
		return false
	}
	v := t.view(s, t.app.assetToolPaths(), 0)
	return v.State == "ready" || v.State == "allow"
}

// needs is what installing a tool would add, with what it builds on that isn't ready yet
// (unless its Head is someone's own, which Chimera leaves as it is: that one needs what it needs).
func (t *AssetTools) needs(s assetToolSpec, p assetToolPaths) toolNeed {
	own := t.app.assetToolNeeds(s, p)
	if s.Head != "" && t.app.ownHead(s.Head) {
		return own
	}
	var n toolNeed
	for _, dep := range s.Deps {
		d, ok := assetToolSpecOf(dep)
		if !ok || t.ready(dep) {
			continue
		}
		dn := t.needs(d, p)
		n.parts = append(n.parts, d.Name)
		n.bytes, n.room = n.bytes+dn.bytes, n.room+dn.room
	}
	n.parts = append(n.parts, own.parts...)
	n.bytes, n.room = n.bytes+own.bytes, n.room+own.room
	return n
}

// assetToolsMargin is room an install leaves free besides what it takes.
const assetToolsMargin = 2_000_000_000

// allowHeadsNote is what an installed tool still waits for where Chimera can't sandbox Heads:
// the person's OK.
func allowHeadsNote() string {
	if strings.HasPrefix(assetPlatform, "linux/") {
		return "Installed. Chimera can't sandbox Heads on this PC: " + firstOf(bwrapStuck(), "it needs bubblewrap (sudo apt install bubblewrap on Ubuntu), the better fix") + ". Until then Heads run here only once you allow them: Settings → Advanced → Heads → Run Heads without a sandbox. That's your call: they then run with your normal permissions."
	}
	return "Installed. Windows has no sandbox Chimera trusts, so Heads run on this PC only once you allow them: Settings → Advanced → Heads → Run Heads without a sandbox. That's your call: they then run with your normal permissions."
}

func (t *AssetTools) jobView(id string) *AssetToolJob {
	t.mu.Lock()
	defer t.mu.Unlock()
	r := t.jobs[id]
	if r == nil {
		return nil
	}
	j := &AssetToolJob{State: r.state, Phase: r.phase, Error: r.err}
	end := r.ended
	if r.state == "running" || r.state == "waiting" {
		end = time.Now()
	}
	j.Secs = round1(end.Sub(r.started).Seconds())
	if r.state == "running" {
		j.PhaseSecs = round1(time.Since(r.phaseAt).Seconds())
		j.Done, j.Total, j.Rate = r.prog.get()
	}
	if r.state == "waiting" && t.run != "" {
		if s, ok := assetToolSpecOf(t.run); ok {
			j.After = s.Name
		}
	}
	return j
}

// Install starts installing what a tool still lacks, or queues it behind the install
// running now; what it builds on that isn't ready is queued before it.
func (t *AssetTools) Install(id string) error {
	spec, ok := assetToolSpecOf(id)
	if !ok {
		return fmt.Errorf("there's no tool called %q", id)
	}
	if why := t.app.assetToolWhyNot(spec); why != "" && t.uvOverride == "" {
		return errors.New(why)
	}
	p := t.app.assetToolPaths()
	var first []string
	for _, dep := range spec.Deps {
		if !t.ready(dep) && !(spec.Head != "" && t.app.ownHead(spec.Head)) {
			first = append(first, dep)
		}
	}
	if why := t.noRoom(spec, p); why != "" {
		return errors.New(why)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, dep := range first {
		t.queueLocked(dep)
	}
	t.queueLocked(id)
	t.startNextLocked()
	go t.app.notify()
	return nil
}

// noRoom says how much room an install lacks here ("" when there's enough, it can't be told, or it adds nothing).
func (t *AssetTools) noRoom(spec assetToolSpec, p assetToolPaths) string {
	need := t.needs(spec, p)
	adds := need.bytes + need.room
	if free := freeSpace(p.home); adds > 0 && free > 0 && free < adds+assetToolsMargin {
		return fmt.Sprintf("%s needs about %s free on %s, and it has %s. Make some room and try again.",
			spec.Name, gbWords(adds+assetToolsMargin), assetWhere(), gbWords(free))
	}
	return ""
}

// queueLocked puts an install in the queue, unless it's running or waiting already.
func (t *AssetTools) queueLocked(id string) {
	if r := t.jobs[id]; r != nil && (r.state == "running" || r.state == "waiting") {
		return
	}
	t.jobs[id] = &assetJobRun{state: "waiting", started: time.Now()}
	t.queue = append(t.queue, id)
}

func (t *AssetTools) startNextLocked() {
	if t.run != "" || len(t.queue) == 0 {
		return
	}
	id := t.queue[0]
	t.queue = t.queue[1:]
	r := t.jobs[id]
	ctx, cancel := context.WithCancel(context.Background())
	t.run, t.cancel = id, cancel
	r.state, r.started, r.phaseAt = "running", time.Now(), time.Now()
	go t.runJob(ctx, id, r)
}

func (t *AssetTools) runJob(ctx context.Context, id string, r *assetJobRun) {
	ticking := make(chan struct{})
	go func() { // the page's progress line
		tick := time.NewTicker(1500 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				t.app.notify()
			case <-ticking:
				return
			}
		}
	}()
	err := t.install(ctx, id, r)
	close(ticking)
	t.mu.Lock()
	spec, _ := assetToolSpecOf(id)
	switch {
	case ctx.Err() != nil:
		r.state = "stopped"
		log.Printf("asset tools: %s stopped (%s)", spec.Name, r.phase)
	case err != nil:
		r.state, r.err = "failed", installWords(err)
		log.Printf("asset tools: %s failed: %v", spec.Name, err)
	default:
		r.state = "done"
		log.Printf("asset tools: %s installed in %s", spec.Name, time.Since(r.started).Round(time.Second))
	}
	r.ended = time.Now()
	t.run, t.cancel = "", nil
	t.startNextLocked()
	t.mu.Unlock()
	t.app.notify()
}

// installWords is why an install ended, for its row: in plain words where it's the internet or the disk. chimera.log
// has the error as it came.
func installWords(err error) string { return firstOf(fetchWords(err), err.Error()) }

// siteName is a download's host as people know it.
func siteName(host string) string {
	for _, k := range [][2]string{{"huggingface.co", "Hugging Face"}, {"hf.co", "Hugging Face"}, {"github.com", "GitHub"}, {"githubusercontent.com", "GitHub"}, {"googleapis.com", "Google"}} {
		if host == k[0] || strings.HasSuffix(host, "."+k[0]) {
			return k[1]
		}
	}
	return host
}

// Stop stops a tool's install (what it downloaded is kept, and the next install goes on
// from there), or takes it out of the queue.
func (t *AssetTools) Stop(id string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.run == id && t.cancel != nil {
		t.cancel()
		return
	}
	if i := slices.Index(t.queue, id); i >= 0 {
		t.queue = slices.Delete(t.queue, i, i+1)
		if r := t.jobs[id]; r != nil {
			r.state, r.ended = "stopped", time.Now()
		}
		go t.app.notify()
	}
}

// StopAll stops everything as Chimera quits.
func (t *AssetTools) StopAll() {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.queue = nil
	if t.cancel != nil {
		t.cancel()
	}
}

// waitStopped waits, as Chimera quits, until the install it stopped has put things away: a folder half copied, the
// disk image it came out of.
func (t *AssetTools) waitStopped() {
	if t == nil {
		return
	}
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		t.mu.Lock()
		over := t.run == ""
		t.mu.Unlock()
		if over {
			return
		}
	}
}

func (t *AssetTools) setPhase(r *assetJobRun, s string) {
	t.mu.Lock()
	r.phase, r.phaseAt = s, time.Now()
	r.prog.reset(0)
	t.mu.Unlock()
	log.Printf("asset tools: %s", s)
	t.app.notify()
}

func (t *AssetTools) install(ctx context.Context, id string, r *assetJobRun) error {
	p := t.app.assetToolPaths()
	var err error
	spec, _ := assetToolSpecOf(id)
	if why := t.noRoom(spec, p); why != "" { // the ones before it in the queue took some since it was asked for
		return errors.New(why)
	}
	switch {
	case id == "zimage" && assetOnPC():
		err = t.installZImagePC(ctx, p, r)
	case id == "hunyuan3d" && assetOnPC():
		err = t.installHunyuanPC(ctx, p, r)
	case id == "zimage":
		err = t.installZImage(ctx, p, r)
	case id == "hunyuan3d":
		err = t.installHunyuan(ctx, p, r)
	case id == "blender":
		err = t.installBlender(ctx, p, r)
	case id == "chimera3d":
		err = t.installChimera3D(ctx, p, r)
	case id == "chrome":
		err = t.installOwnChrome(ctx, r)
	case id == "rig" && !t.app.ownHead(spec.Head):
		err = t.depsReady(spec)
	case id == "trellis" || id == "edit" || id == "songs":
		err = t.installComfy(ctx, id, p, r)
	case id == "scenes" && !t.app.ownHead(spec.Head):
		if err = t.depsReady(spec); err == nil {
			err = t.installComfy(ctx, id, p, r)
		}
	case id == "dust" && !t.app.ownHead(spec.Head):
		if err = t.depsReady(spec); err == nil {
			err = t.installDust(ctx, p, r)
		}
	case id == "rembg":
		t.setPhase(r, "Downloading the background remover's model, u2net ("+gbWords(u2netSize)+")")
		r.prog.reset(u2netSize)
		err = fetchU2net(ctx, p, &r.prog)
	}
	if err != nil {
		return err
	}
	if spec.Head == "" {
		return nil
	}
	dir, err := t.app.installBuiltinHead(spec.Head)
	if errors.Is(err, errHeadAtWork) { // an older one of Chimera's
		t.setPhase(r, "Waiting for the job its Head is at now")
	}
	for errors.Is(err, errHeadAtWork) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		dir, err = t.app.installBuiltinHead(spec.Head)
	}
	t.setPhase(r, "Checking that "+spec.Name+" runs here")
	if err != nil {
		return fmt.Errorf("its Head couldn't be added: %w", err)
	}
	t.app.tools.refreshPython() // a PC with no Python of its own has uv's now, for the Head's run.py
	pl, err := t.app.tools.refreshPlugin(dir)
	t.app.tools.Kick()
	switch {
	case err != nil:
		return fmt.Errorf("its Head can't be read: %w", err)
	case strings.HasPrefix(pl.Err, noSandbox) && pl.Probe.Have:
		return nil // installed: on Windows it waits for the person to allow Heads (state "allow")
	case pl.Err != "":
		return errors.New(pl.Err)
	case !pl.Probe.Have && t.app.ownHead(spec.Head):
		return errors.New("your own " + spec.Head + " Head is installed here, which Chimera leaves as it is, and it says: " + strings.Join(pl.Probe.Missing, "; "))
	case !pl.Probe.Have:
		return errors.New(headSaysNo + strings.Join(pl.Probe.Missing, "; "))
	}
	return nil
}

// headSaysNo comes before a Head's own words when it has all an install brings and still can't run.
const headSaysNo = "everything is installed, but its Head says: "

// depsReady says which tool a tool builds on isn't installed (its own install, queued before
// this one, failed or was stopped).
func (t *AssetTools) depsReady(s assetToolSpec) error {
	for _, dep := range s.Deps {
		if t.ready(dep) {
			continue
		}
		d, _ := assetToolSpecOf(dep)
		if j := t.jobView(dep); j != nil && j.Error != "" {
			return fmt.Errorf("%s needs %s, which isn't installed: %s", s.Name, d.Name, j.Error)
		}
		return fmt.Errorf("%s needs %s, which isn't installed. Try again gets it first.", s.Name, d.Name)
	}
	return nil
}

func (t *AssetTools) installZImage(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if !p.mfluxThere() {
		uv, err := t.uvPath(ctx, p, r)
		if err != nil {
			return err
		}
		t.setPhase(r, "Installing mflux "+mfluxVersion+", which runs Z-Image on this Mac's GPU (about 1 GB)")
		half := p.mfluxHalf()
		if fileExists(half) {
			_ = t.uvRun(ctx, uv, "tool", "uninstall", "mflux") // it may not have come so far
		} else if err := errors.Join(os.MkdirAll(filepath.Dir(half), 0o755), os.WriteFile(half, nil, 0o644)); err != nil {
			return err
		}
		if err = t.uvRun(ctx, uv, "tool", "install", "--managed-python", "--python", "3.14", "mflux=="+mfluxVersion); err == nil {
			_ = os.Remove(half)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !p.mfluxThere() {
			if err == nil {
				err = errors.New(p.mflux + " isn't there afterwards")
			}
			return fmt.Errorf("mflux didn't install: %w", err)
		}
	}
	if zimageModel.missingInCache(p.hub) > 0 {
		t.setPhase(r, "Downloading Z-Image Turbo's model from Hugging Face")
		r.prog.reset(zimageModel.size())
		if err := hfFetchAll(ctx, zimageModel, func(ctx context.Context, f hfFile) error {
			return hfFetchToCache(ctx, p.hub, zimageModel, f, &r.prog)
		}); err != nil {
			return err
		}
	}
	if err := hfSetRef(p.hub, zimageModel); err != nil {
		return err
	}
	hfDropStale(p.hub, zimageModel)
	return nil
}

func (t *AssetTools) installHunyuan(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if !p.codeThere() {
		t.setPhase(r, "Downloading the Hunyuan3D 2.1 Mac port and Tencent's code (110 MB)")
		if !fileExists(filepath.Join(p.port, "paint.py")) || !fileExists(filepath.Join(p.port, "requirements_mac.txt")) {
			if err := fetchTarball(ctx, codeloadBase+"/"+hyPortRepo+"/tar.gz/"+hyPortSHA, p.port); err != nil {
				return fmt.Errorf("the Mac port's code: %w", err)
			}
		}
		up := filepath.Join(p.port, "Hunyuan3D-2.1")
		if !fileExists(filepath.Join(up, "hy3dshape", "hy3dshape", "pipelines.py")) {
			if err := fetchTarball(ctx, codeloadBase+"/"+hyUpstreamRepo+"/tar.gz/"+hyUpstreamSHA, up); err != nil {
				return fmt.Errorf("Tencent's code: %w", err)
			}
		}
		if !p.codeThere() {
			return errors.New("the code downloaded, but its files aren't where the port expects them")
		}
	}
	if !p.packagesThere() {
		uv, err := t.uvPath(ctx, p, r)
		if err != nil {
			return err
		}
		if err := t.ownPython(ctx, r, uv, p.port, "3.11"); err != nil {
			return err
		}
		t.setPhase(r, "Installing its Python packages: PyTorch and about 150 more (about 2 GB)")
		cons := filepath.Join(p.port, ".chimera-constraints.txt")
		if err := os.WriteFile(cons, []byte(hunyuanConstraints), 0o644); err != nil {
			return err
		}
		if err := t.uvRun(ctx, uv, "pip", "install", "--python", p.venvPython(), "-r", filepath.Join(p.port, "requirements_mac.txt"),
			"-c", cons, "torch", "torchvision"); err != nil {
			return fmt.Errorf("its Python packages didn't install: %w", err)
		}
		if err := packagesWhole(p.port, p.packagesMark(), constraintsSum()); err != nil {
			return err
		}
	}
	left := hunyuanModel.missingIn(p.weights())
	if !sizeIs(p.u2net, u2netSize) {
		left += u2netSize
	}
	if left > 0 {
		t.setPhase(r, "Downloading Hunyuan3D 2.1's shape model from Hugging Face")
		r.prog.reset(hunyuanModel.size() + u2netSize)
		if err := hfFetchAll(ctx, hunyuanModel, func(ctx context.Context, f hfFile) error {
			return hfFetchToDir(ctx, p.weights(), hunyuanModel, f, &r.prog)
		}); err != nil {
			return err
		}
		if err := fetchU2net(ctx, p, &r.prog); err != nil {
			return err
		}
	}
	return nil
}

// fetchU2net puts rembg's background model where rembg looks for it, as rembg itself
// fetches it (from its GitHub release), unless it's there already.
func fetchU2net(ctx context.Context, p assetToolPaths, prog *dlProgress) error {
	if sizeIs(p.u2net, u2netSize) {
		prog.add(u2netSize)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p.u2net), 0o755); err != nil {
		return err
	}
	if err := fetchChecked(ctx, githubBase+"/danielgatis/rembg/releases/download/v0.0.0/u2net.onnx", p.u2net, u2netSize, u2netSHA256, false, prog); err != nil {
		return fmt.Errorf("the background remover's model: %w", err)
	}
	return nil
}

// ownPython has a tool's own Python in dir/venv, packages about to go into it: made where there's none that runs, and
// anew where an install was stopped as they went in.
func (t *AssetTools) ownPython(ctx context.Context, r *assetJobRun, uv, dir, version string) error {
	venv, half := filepath.Join(dir, "venv"), packagesHalf(dir)
	if fileExists(half) || !pythonRuns(ctx, pcVenvPython(dir)) {
		t.setPhase(r, "Setting up a Python "+version+" of its own")
		args := []string{"venv", "--seed", "--managed-python", "--python", version}
		if fileExists(venv) {
			args = append(args, "--clear")
		}
		if err := t.uvRun(ctx, uv, append(args, venv)...); err != nil {
			return fmt.Errorf("its Python couldn't be set up: %w", err)
		}
	}
	return os.WriteFile(half, nil, 0o644)
}

// packagesWhole notes that a Python has all of its packages.
func packagesWhole(dir, mark, sum string) error {
	if err := os.WriteFile(mark, []byte(sum+"\n"), 0o644); err != nil {
		return err
	}
	return os.Remove(packagesHalf(dir))
}

// pythonRuns says whether a Python starts.
func pythonRuns(ctx context.Context, py string) bool {
	if !fileExists(py) {
		return false
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, py, "-c", "import sys")
	hideWindow(cmd)
	return cmd.Run() == nil
}

// uvPath is Chimera's own uv, fetched and checked the first time it's needed.
func (t *AssetTools) uvPath(ctx context.Context, p assetToolPaths, r *assetJobRun) (string, error) {
	if t.uvOverride != "" {
		return t.uvOverride, nil
	}
	for !t.uvMu.TryLock() {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	defer t.uvMu.Unlock()
	have := exec.CommandContext(ctx, p.uv, "--version")
	hideWindow(have)
	if out, err := have.Output(); err == nil && strings.Contains(string(out), " "+uvVersion) {
		return p.uv, nil
	}
	t.setPhase(r, "Getting uv "+uvVersion+", which installs Python and its packages (14 MB)")
	dir := filepath.Dir(p.uv)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name, size, sum := "uv-aarch64-apple-darwin.tar.gz", uvTarSize, uvTarSHA256
	switch {
	case assetOnWindows():
		name, size, sum = "uv-x86_64-pc-windows-msvc.zip", uvZipSize, uvZipSHA256
	case assetOnPC():
		name, size, sum = "uv-x86_64-unknown-linux-gnu.tar.gz", uvLinuxSize, uvLinuxSHA256
	}
	archive := filepath.Join(dir, name)
	url := githubBase + "/astral-sh/uv/releases/download/" + uvVersion + "/" + name
	if err := fetchChecked(ctx, url, archive, size, sum, false, &r.prog); err != nil {
		return "", fmt.Errorf("uv couldn't be fetched: %w", err)
	}
	defer os.Remove(archive)
	for _, n := range []string{"uv", "uvx"} { // an older one is taken away first: macOS ends a program that was written over in its place
		_ = os.Remove(filepath.Join(dir, n))
	}
	if assetOnWindows() {
		if err := unzipKeep(archive, dir, func(n string) bool { return n == "uv.exe" || n == "uvx.exe" }); err != nil {
			return "", fmt.Errorf("uv couldn't be unpacked: %w", err)
		}
	} else {
		f, err := os.Open(archive)
		if err != nil {
			return "", err
		}
		err = untarStrip(f, dir, func(name string) bool { return name == "uv" || name == "uvx" })
		f.Close()
		if err != nil {
			return "", fmt.Errorf("uv couldn't be unpacked: %w", err)
		}
	}
	check := exec.CommandContext(ctx, p.uv, "--version")
	hideWindow(check)
	if out, err := check.Output(); err != nil || !strings.Contains(string(out), uvVersion) {
		return "", fmt.Errorf("uv doesn't start: %v", err)
	}
	return p.uv, nil
}

// uvRun runs uv with a clean environment (no other Python's settings), stopping its
// whole process group on Stop, and gives the end of what it printed when it fails.
func (t *AssetTools) uvRun(ctx context.Context, uv string, args ...string) error {
	cmd := exec.CommandContext(ctx, uv, args...)
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "VIRTUAL_ENV", "PYTHONHOME", "PYTHONPATH", "CONDA_PREFIX", "PATH", "UV_PROJECT_ENVIRONMENT", "PIP_REQUIRE_VIRTUALENV":
			continue
		}
		env = append(env, kv)
	}
	path := filepath.Dir(uv) + ":/usr/bin:/bin:/usr/sbin:/sbin"
	if runtime.GOOS == "windows" { // Windows needs its own folders on the path to start anything
		path = filepath.Dir(uv) + string(os.PathListSeparator) + os.Getenv("PATH")
	}
	cmd.Env = append(env, "PATH="+path, "NO_COLOR=1", "UV_NO_PROGRESS=1")
	out := &tailBuffer{max: 4000}
	cmd.Stdout, cmd.Stderr = out, out
	newProcessGroup(cmd)
	cmd.Cancel = func() error { return terminateGroup(cmd) }
	cmd.WaitDelay = 10 * time.Second
	err := cmd.Start()
	if err == nil {
		watch := startWatchdog(cmd, "") // it can't outlive Chimera
		err = cmd.Wait()
		watch.stop()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("uv %s: %v: %s", args[0], err, lastLines(out.String(), 6))
	}
	return nil
}

// lastLines is the end of a program's output, for an error.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " / ")
}

// fetchTarball downloads a GitHub source archive and unpacks it into dst without its top
// folder: first beside dst, then moved in, so a stop halfway leaves nothing half there,
// and folders dst holds already (a Python, weights) stay.
func fetchTarball(ctx context.Context, rawURL, dst string) error {
	return fetchTree(ctx, rawURL, dst, nil)
}

// fetchTree is fetchTarball that shows what it unpacked to check (when given) before it's moved in.
func fetchTree(ctx context.Context, rawURL, dst string, check func(dir string) error) error {
	tmp := dst + ".partial"
	defer os.RemoveAll(tmp)
	if err := tryAgain(ctx, new(int64), func() error { return unpackOnce(ctx, rawURL, tmp) }); err != nil {
		return err
	}
	if check != nil {
		if err := check(tmp); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return err
	}
	return mergeInto(tmp, dst)
}

// unpackOnce asks once for an archive and unpacks it into tmp, from its start: GitHub makes these as they're asked for,
// and sends no part of one.
func unpackOnce(ctx context.Context, rawURL, tmp string) error {
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Chimera/"+Version)
	res, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusUnauthorized, http.StatusForbidden:
		return errBadDownload{fmt.Sprintf("%s said %s", req.URL.Host, res.Status)}
	default:
		return fmt.Errorf("%s said %s", req.URL.Host, res.Status)
	}
	stall := time.AfterFunc(dlStall, cancel)
	defer stall.Stop()
	err = untarStrip(stallReader{res.Body, stall}, tmp, nil)
	if err != nil && rctx.Err() != nil && ctx.Err() == nil {
		return errors.New("its download stalled")
	}
	return err
}

// stallReader puts a download's end by stall off each time something of it comes.
type stallReader struct {
	r     io.Reader
	stall *time.Timer
}

func (s stallReader) Read(b []byte) (int, error) {
	n, err := s.r.Read(b)
	if n > 0 {
		s.stall.Reset(dlStall)
	}
	return n, err
}

// untarStrip unpacks a .tar.gz into dir, without each name's first folder: only plain
// files and folders, nothing outside dir (a backslash parts folders too, as it does on
// Windows), 2 GB at most. keep (when given) picks files by their path.
func untarStrip(r io.Reader, dir string, keep func(string) bool) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		name := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(h.Name, `\`, "/")), "/")
		if _, rest, ok := strings.Cut(name, "/"); ok {
			name = rest
		} else {
			continue // the top folder itself, or the archive's comment
		}
		if name == "" || name == "." || strings.HasPrefix(name, "../") || keep != nil && !keep(name) {
			continue
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if total += h.Size; total > 2<<30 {
				return errBadDownload{"the archive is bigger than it should be"}
			}
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, io.LimitReader(tr, h.Size))
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		}
	}
}

// mergeInto moves what src holds into dst, folder by folder, replacing files of the
// same name and leaving dst's other files alone.
func mergeInto(src, dst string) error {
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, e := range entries {
		from, to := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		if e.IsDir() {
			if st, err := os.Lstat(to); err == nil && st.IsDir() {
				if err := mergeInto(from, to); err != nil {
					return err
				}
				continue
			}
		}
		if st, err := os.Lstat(to); err == nil && st.IsDir() != e.IsDir() {
			return fmt.Errorf("%s is in the way", to)
		}
		if err := stubborn(func() error { return os.Rename(from, to) }); err != nil {
			return err
		}
	}
	return nil
}

// headOnDisk says whether a Head of that ID is in the heads folder, looked at or not.
func (a *App) headOnDisk(id string) bool {
	return id != "" && fileExists(filepath.Join(a.dataDir, "plugins", id, "plugin.json"))
}

// headDir is where the Head of that ID is installed here ("" when it isn't).
func (a *App) headDir(id string) string {
	if a.tools != nil {
		if p := a.tools.Plugin(id); p != nil {
			return p.Dir
		}
	}
	if a.headOnDisk(id) {
		return filepath.Join(a.dataDir, "plugins", id)
	}
	return ""
}

// ownHead says whether the Head of that ID installed here is someone's own, which
// installBuiltinHead leaves as it is: not the one Chimera carries, nor an older copy Chimera put
// there that nobody changed since (FX4's rig Head built on ComfyUI, Dec 3, is one).
func (a *App) ownHead(id string) bool {
	dir := a.headDir(id)
	if dir == "" {
		return false
	}
	have := cachedHeadSum(dir)
	if have == embeddedHeadSum(id) || slices.Contains(handedOut[id], have) && a.headOnDisk(id) {
		return false
	}
	rec := a.builtinHeadsRecord()
	return rec[id] == "" || have != rec[id] || resolved(filepath.Dir(dir)) != resolved(filepath.Join(a.dataDir, "plugins"))
}

// installBuiltinHead puts one of Chimera's own Heads (builtin-heads/) into the heads
// folder, or brings the copy there up to date when it's one Chimera put there and nobody
// changed since (as Chimera's own skills are kept up to date, skills.go). Any other Head of
// that ID, the person's own copy or one they changed, stays as it is.
func (a *App) installBuiltinHead(id string) (string, error) {
	if _, err := fs.Stat(builtinHeads, "builtin-heads/"+id+"/plugin.json"); err != nil || headOff(id) {
		return "", fmt.Errorf("Chimera has no Head called %s", id)
	}
	plugins := filepath.Join(a.dataDir, "plugins")
	dst := filepath.Join(plugins, id)
	if a.tools != nil {
		if p := a.tools.Plugin(id); p != nil {
			dst = p.Dir
		}
	}
	want := embeddedHeadSum(id)
	rec := a.builtinHeadsRecord()
	if fileExists(filepath.Join(dst, "plugin.json")) {
		have := dirHeadSum(dst)
		switch {
		case have == want:
		case (rec[id] != "" && have == rec[id] || slices.Contains(handedOut[id], have)) && resolved(filepath.Dir(dst)) == resolved(plugins):
			in := headFolder(dst)
			if !in.TryLock() {
				return "", errHeadAtWork
			}
			err := writeBuiltinHead(id, dst)
			in.Unlock()
			if err != nil {
				return "", err
			}
			log.Printf("asset tools: brought Chimera's own %s Head up to date", id)
		default:
			return dst, nil // not Chimera's copy as it put it there: left alone
		}
	} else if err := writeBuiltinHead(id, dst); err != nil {
		return "", err
	}
	rec[id] = want
	a.saveBuiltinHeadsRecord(rec)
	return dst, nil
}

// errHeadAtWork is why a Head's folder stays as it is for now.
var errHeadAtWork = errors.New("it's in the middle of a job")

// headFolder is the lock on a Head's folder. Each run of the Head holds it for reading (runPlugin), and what replaces the
// folder takes it for writing: a run that has begun finds the same files to its end.
func headFolder(dir string) *sync.RWMutex {
	m, _ := headFolders.LoadOrStore(resolved(dir), new(sync.RWMutex))
	return m.(*sync.RWMutex)
}

var headFolders sync.Map // a Head's folder → its lock

// UpdateHeads brings the Heads Chimera installed, unchanged since, up to date with the ones
// it carries now (at start). One that's at work gets its turn once it's done.
func (t *AssetTools) UpdateHeads() {
	if t == nil {
		return
	}
	t.updateHeads(slices.Sorted(maps.Keys(t.app.builtinHeadsRecord())))
}

func (t *AssetTools) updateHeads(ids []string) {
	a := t.app
	var atWork []string
	for _, id := range ids {
		if !fileExists(filepath.Join(a.dataDir, "plugins", id, "plugin.json")) {
			continue
		}
		dir, err := a.installBuiltinHead(id)
		if errors.Is(err, errHeadAtWork) {
			atWork = append(atWork, id)
		} else if err == nil && a.tools != nil {
			if p := a.tools.Plugin(id); p != nil && p.Dir == dir {
				_, _ = a.tools.refreshPlugin(dir)
			}
		}
	}
	if len(atWork) > 0 {
		time.AfterFunc(headAgain, func() { t.updateHeads(atWork) })
	}
}

var headAgain = 30 * time.Second // a test makes it shorter

// headExtras are files a Head gets from another of Chimera's Heads when it's installed: the rig
// Head builds its shapes with this computer's 3D Head's own scripts, copied into its shape3d/,
// since a Head can't read another Head's folder. path in the Head → path in builtin-heads/.
func headExtras(id string) map[string]string {
	if id != "rig-transfer" {
		return nil
	}
	three := "hunyuan3d-mac"
	if assetOnPC() {
		three = "hunyuan3d-win"
	}
	return map[string]string{"shape3d/run.py": three + "/run.py", "shape3d/job.py": three + "/job.py"}
}

// builtinHeadFiles is one of Chimera's own Heads as it's installed on this computer: its files
// (path → bytes), with headExtras.
func builtinHeadFiles(id string) (map[string][]byte, error) {
	files := map[string][]byte{}
	src := "builtin-heads/" + id
	err := fs.WalkDir(builtinHeads, src, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := builtinHeads.ReadFile(name)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(name, src+"/")] = b
		return nil
	})
	if err != nil {
		return nil, err
	}
	for to, from := range headExtras(id) {
		b, err := builtinHeads.ReadFile("builtin-heads/" + from)
		if err != nil {
			return nil, err
		}
		files[to] = b
	}
	return files, nil
}

// writeBuiltinHead writes one of Chimera's own Heads into dst: beside it first, then in its place.
func writeBuiltinHead(id, dst string) error {
	files, err := builtinHeadFiles(id)
	if err != nil {
		return err
	}
	tmp := hiddenBeside(dst, "new")
	_ = os.RemoveAll(tmp)
	for name, b := range files {
		to := filepath.Join(tmp, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(to), 0o755); err == nil {
			err = os.WriteFile(to, b, 0o644)
		}
		if err != nil {
			break
		}
	}
	if err == nil { // for the copy it replaces, or a folder of that name without a plugin.json
		err = putFolder(tmp, dst)
	}
	if err != nil {
		_ = os.RemoveAll(tmp)
	}
	return err
}

// The record of which Heads Chimera put in the heads folder, and as what (a hash of their
// files), beside them: <data>/plugins/.chimera-heads.json (a file, so no Head).
func (a *App) builtinHeadsRecord() map[string]string {
	rec := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(a.dataDir, "plugins", ".chimera-heads.json")); err == nil {
		_ = json.Unmarshal(b, &rec)
	}
	return rec
}

func (a *App) saveBuiltinHeadsRecord(rec map[string]string) {
	b, _ := json.MarshalIndent(rec, "", " ")
	_ = writeFileAtomic(filepath.Join(a.dataDir, "plugins", ".chimera-heads.json"), b)
}

// embeddedHeadSum and dirHeadSum hash a Head's files (their paths and bytes; hidden files
// and Python's caches left out), the same way for the one Chimera carries, as it's installed on
// this computer, and a copy on disk.
func embeddedHeadSum(id string) string {
	key := assetPlatform + "\x00" + id
	if v, ok := embeddedSums.Load(key); ok {
		return v.(string)
	}
	files, _ := builtinHeadFiles(id)
	sum := headFilesSum(files)
	embeddedSums.Store(key, sum)
	return sum
}

var embeddedSums sync.Map // the platform and a Head's ID → embeddedHeadSum (what Chimera carries doesn't change)

// cachedHeadSum is dirHeadSum, worked out again only when the Head's files change (their names,
// sizes or times): the Models page asks on every look, and the rig Head holds 3.6 MB.
func cachedHeadSum(dir string) string {
	h := sha256.New()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "__pycache__") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && !d.IsDir() {
			fmt.Fprintf(h, "%s\x00%d\x00%d\x00", p, info.Size(), info.ModTime().UnixNano())
		}
		return nil
	})
	stamp := hex.EncodeToString(h.Sum(nil))
	if v, ok := dirSums.Load(dir); ok {
		if c := v.([2]string); c[0] == stamp {
			return c[1]
		}
	}
	sum := dirHeadSum(dir)
	dirSums.Store(dir, [2]string{stamp, sum})
	return sum
}

var dirSums sync.Map // a Head's folder → [its files' stamp, dirHeadSum]

func dirHeadSum(dir string) string {
	files := map[string][]byte{}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") || d.Name() == "__pycache__" {
			if d.IsDir() && p != dir {
				return filepath.SkipDir
			}
			if !d.IsDir() {
				return nil
			}
		}
		if !d.IsDir() && d.Type().IsRegular() {
			if rel, err := filepath.Rel(dir, p); err == nil {
				b, _ := os.ReadFile(p)
				files[filepath.ToSlash(rel)] = b
			}
		}
		return nil
	})
	return headFilesSum(files)
}

func headFilesSum(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	h := sha256.New()
	for _, n := range names {
		fmt.Fprintf(h, "%s\x00%d\x00", n, len(files[n]))
		h.Write(files[n])
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// ---------- the API ----------

func (a *App) assetToolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/asset-tools", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.assetTools.Views())
	})
	mux.HandleFunc("POST /api/asset-tools/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		if err := a.assetTools.Install(r.PathValue("id")); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, a.assetTools.Views())
	})
	mux.HandleFunc("POST /api/asset-tools/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := assetToolSpecOf(r.PathValue("id")); !ok {
			writeErr(w, http.StatusNotFound, "there's no tool called "+r.PathValue("id"))
			return
		}
		a.assetTools.Stop(r.PathValue("id"))
		writeJSON(w, http.StatusOK, a.assetTools.Views())
	})
}
