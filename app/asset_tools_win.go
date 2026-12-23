package main

// asset_tools_win.go: the picture and 3D tool installs on a PC with an NVIDIA card, Windows or
// Linux (asset_tools.go has the Mac's). The user wanted them on their PC too (Nov 30), where
// mflux and the Mac port of Hunyuan3D don't run, and on Linux when that PC moved to Ubuntu (Dec
// 3). There each tool is a Python of its own with PyTorch for CUDA, run per job by a Head Chimera
// carries (builtin-heads/zimage-win, builtin-heads/hunyuan3d-win: "win" from where they began),
// with no server to keep running:
//
//   - Z-Image Turbo with diffusers 0.42.1 (ZImagePipeline, and ZImageImg2ImgPipeline for a
//     picture redrawn, so a character's drawing can be made here too), its 20 files as plain
//     files in ~/chimera-tools/zimage-win/model; its parts take turns on a 16 GB card (model CPU
//     offload).
//   - Hunyuan3D 2.1's shape model with Tencent's code as it is (CUDA needs none of the Mac
//     port's patches) in ~/chimera-tools/hunyuan3d-win, and rembg's model in ~/.u2net.
//
// Each Python is uv's own 3.11 with torch 2.14.1 and torchvision 0.29.1 from PyTorch's CUDA
// 12.6 index (the newest torch built for Windows there, and an older driver will do than
// for 13.0; on Linux it brings NVIDIA's CUDA libraries from that index too), then the rest from a
// list resolved with uv pip compile (asset_tools_*_win.txt, the same for Windows and Linux but for
// a line that says which): diffusers 0.42 needs huggingface_hub 1.x and so transformers 5,
// while Hunyuan3D's code keeps diffusers 0.35 and transformers 4.57, hence two Pythons.
// The install then asks PyTorch whether it sees the card, and says so if it doesn't.
//
// Windows has no sandbox Chimera trusts (nor a Linux PC without bubblewrap), so a Head runs there
// only once the person turns on Settings → Advanced → Heads → Run Heads without a sandbox. That's
// their call: the install never turns it on, and the panel says what's left (state "allow").

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed asset_tools_zimage_win.txt
var zimageWinLock string

//go:embed asset_tools_hunyuan3d_win.txt
var hunyuanWinLock string

// PyTorch for CUDA, from PyTorch's own index (tests stand in their own).
var (
	torchIndexWin  = "https://download.pytorch.org/whl/cu126"
	torchWin       = "torch==2.14.1+cu126"
	torchvisionWin = "torchvision==0.29.1+cu126"

	uvZipSize   int64 = 15264056
	uvZipSHA256       = "a38b8d1902b7cfbc76b423ba1bb456f623f42064cdc72628b6075b89afd1019a" // uv-x86_64-pc-windows-msvc.zip, from its release

	uvLinuxSize   int64 = 16682639
	uvLinuxSHA256       = "f68d291c75783122dad58ab77def0e13f3233f358731db5d6d7e8715603b928f" // uv-x86_64-unknown-linux-gnu.tar.gz, from its release
)

var assetToolSpecsPC = []assetToolSpec{
	{ID: "zimage", Name: "Z-Image Turbo pictures", Head: "zimage-win", SizeGB: 40, From: "Hugging Face, GitHub, PyTorch's site and the Python package index",
		What:    "Draws pictures from words, and new versions of a picture: game props, plants, ground and sky, and characters' drawings. diffusers and its model, on this PC's NVIDIA card.",
		License: "Z-Image Turbo is under the Apache 2.0 licence."},
	editSpecPC,
	{ID: "hunyuan3d", Name: "Hunyuan3D 3D shapes", Head: "hunyuan3d-win", SizeGB: 15, From: "Hugging Face, GitHub, PyTorch's site and the Python package index",
		What:    "Turns a picture of one object into a 3D model: game props, weapons and vehicles. Its shape model with a Python of its own, on this PC's NVIDIA card; texturing isn't installed, since game assets don't use it.",
		License: "Tencent's Hunyuan3D 2.1 licence doesn't cover the EU, the UK or South Korea, what it makes included."},
	trellisSpecPC,
	rigSpec,
	scenesSpec,
	songsSpecPC,
	blenderSpec,
	chimera3dSpec,
	rembgSpec, // the background remover, as on a Mac
}

// pcVenvPython is a PC tool's Python: Scripts\python.exe in its venv on Windows, bin/python on
// Linux.
func pcVenvPython(dir string) string {
	if assetOnWindows() {
		return filepath.Join(dir, "venv", "Scripts", "python.exe")
	}
	return filepath.Join(dir, "venv", "bin", "python")
}

// pcPackagesMark says what a PC tool's Python was installed with.
func pcPackagesMark(dir string) string { return filepath.Join(dir, "venv", ".chimera-packages") }

func pcPackagesThere(dir, lock string) bool {
	b, err := os.ReadFile(pcPackagesMark(dir))
	return err == nil && strings.TrimSpace(string(b)) == lockSum(lock) && fileExists(pcVenvPython(dir)) &&
		fileExists(filepath.Join(dir, "venv", ".chimera-cuda.json"))
}

func lockSum(lock string) string {
	h := sha256.Sum256([]byte(torchIndexWin + "\n" + torchWin + "\n" + torchvisionWin + "\n" + lock))
	return hex.EncodeToString(h[:16])
}

// hunyuanWinCodeThere: Tencent's code, whose hy3dshape the Head's job imports.
func hunyuanWinCodeThere(dir string) bool {
	return fileExists(filepath.Join(dir, "Hunyuan3D-2.1", "hy3dshape", "hy3dshape", "pipelines.py"))
}

// pcNeed is what an install on a PC would still add.
func (a *App) pcNeed(id string, p assetToolPaths) toolNeed {
	var n toolNeed
	switch id {
	case "zimage":
		if !pcPackagesThere(p.zimageWin, zimageWinLock) {
			n.parts, n.room = append(n.parts, "Python 3.11 with PyTorch for CUDA and diffusers"), n.room+7_000_000_000
		}
		if left := zimageModel.missingIn(filepath.Join(p.zimageWin, "model")); left > 0 {
			n.parts, n.bytes = append(n.parts, "the model ("+gbWords(left)+")"), n.bytes+left
		}
	case "hunyuan3d":
		if !hunyuanWinCodeThere(p.hunyuanWin) {
			n.parts, n.room = append(n.parts, "Tencent's Hunyuan3D 2.1 code"), n.room+250_000_000
		}
		if !pcPackagesThere(p.hunyuanWin, hunyuanWinLock) {
			n.parts, n.room = append(n.parts, "Python 3.11 with PyTorch for CUDA and its packages"), n.room+7_000_000_000
		}
		if left := hunyuanModel.missingIn(filepath.Join(p.hunyuanWin, "weights", "Hunyuan3D-2.1")); left > 0 {
			n.parts, n.bytes = append(n.parts, "the shape model ("+gbWords(left)+")"), n.bytes+left
		}
		if !sizeIs(p.u2net, u2netSize) {
			n.parts, n.bytes = append(n.parts, "the background remover's model"), n.bytes+u2netSize-partSize(p.u2net+".incomplete", u2netSize)
		}
	}
	return n
}

func (t *AssetTools) installZImagePC(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if err := t.pcPython(ctx, p, r, p.zimageWin, zimageWinLock, "PyTorch for CUDA, diffusers and the rest"); err != nil {
		return err
	}
	model := filepath.Join(p.zimageWin, "model")
	if zimageModel.missingIn(model) > 0 {
		t.setPhase(r, "Downloading Z-Image Turbo's model from Hugging Face")
		r.prog.reset(zimageModel.size())
		if err := hfFetchAll(ctx, zimageModel, func(ctx context.Context, f hfFile) error {
			return hfFetchToDir(ctx, model, zimageModel, f, &r.prog)
		}); err != nil {
			return err
		}
	}
	return nil
}

func (t *AssetTools) installHunyuanPC(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if !hunyuanWinCodeThere(p.hunyuanWin) {
		t.setPhase(r, "Downloading Tencent's Hunyuan3D 2.1 code (106 MB)")
		if err := fetchTarball(ctx, codeloadBase+"/"+hyUpstreamRepo+"/tar.gz/"+hyUpstreamSHA, filepath.Join(p.hunyuanWin, "Hunyuan3D-2.1")); err != nil {
			return fmt.Errorf("Tencent's code: %w", err)
		}
		if !hunyuanWinCodeThere(p.hunyuanWin) {
			return errors.New("Tencent's code downloaded, but its hy3dshape isn't where it should be")
		}
	}
	if err := t.pcPython(ctx, p, r, p.hunyuanWin, hunyuanWinLock, "PyTorch for CUDA and about 70 more"); err != nil {
		return err
	}
	weights := filepath.Join(p.hunyuanWin, "weights", "Hunyuan3D-2.1")
	left := hunyuanModel.missingIn(weights)
	if !sizeIs(p.u2net, u2netSize) {
		left += u2netSize
	}
	if left > 0 {
		t.setPhase(r, "Downloading Hunyuan3D 2.1's shape model from Hugging Face")
		r.prog.reset(hunyuanModel.size() + u2netSize)
		if err := hfFetchAll(ctx, hunyuanModel, func(ctx context.Context, f hfFile) error {
			return hfFetchToDir(ctx, weights, hunyuanModel, f, &r.prog)
		}); err != nil {
			return err
		}
		if err := fetchU2net(ctx, p, &r.prog); err != nil {
			return err
		}
	}
	return nil
}

// pcPython makes a tool's own Python 3.11 on a PC.
func (t *AssetTools) pcPython(ctx context.Context, p assetToolPaths, r *assetJobRun, dir, lock, what string) error {
	return t.pcPythonOf(ctx, p, r, dir, "3.11", lock, what)
}

// pcPythonOf makes a tool's own Python on a PC: uv's of that version, PyTorch for CUDA from PyTorch's
// index, then the rest of the tool's list from the Python package index (torch is there already, so
// nothing replaces it with PyPI's build, which on Windows has no CUDA and on Linux another CUDA's
// libraries), then whether PyTorch sees the card.
func (t *AssetTools) pcPythonOf(ctx context.Context, p assetToolPaths, r *assetJobRun, dir, version, lock, what string) error {
	if pcPackagesThere(dir, lock) {
		return nil
	}
	uv, err := t.uvPath(ctx, p, r)
	if err != nil {
		return err
	}
	py := pcVenvPython(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if !pythonRuns(ctx, py) {
		t.setPhase(r, "Setting up a Python "+version+" of its own")
		args := []string{"venv", "--seed", "--managed-python", "--python", version}
		if fileExists(filepath.Join(dir, "venv")) {
			args = append(args, "--clear")
		}
		if err := t.uvRun(ctx, uv, append(args, filepath.Join(dir, "venv"))...); err != nil {
			return fmt.Errorf("its Python couldn't be set up: %w", err)
		}
	}
	torchSize := "about 2.5 GB"
	if !assetOnWindows() {
		torchSize = "about 3.5 GB, with NVIDIA's CUDA libraries"
	}
	t.setPhase(r, "Installing PyTorch for NVIDIA cards ("+torchSize+")")
	if err := t.uvRun(ctx, uv, "pip", "install", "--python", py, "--index-url", torchIndexWin, torchWin, torchvisionWin); err != nil {
		return fmt.Errorf("PyTorch didn't install: %w", err)
	}
	t.setPhase(r, "Installing its Python packages: "+what)
	req := filepath.Join(dir, ".chimera-requirements.txt")
	if err := os.WriteFile(req, []byte(lock), 0o644); err != nil {
		return err
	}
	if err := t.uvRun(ctx, uv, "pip", "install", "--python", py, "-r", req); err != nil {
		return fmt.Errorf("its Python packages didn't install: %w", err)
	}
	t.setPhase(r, "Checking that PyTorch sees the NVIDIA card")
	g, err := cudaCheck(ctx, py)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(g)
	if err := os.WriteFile(filepath.Join(dir, "venv", ".chimera-cuda.json"), b, 0o644); err != nil {
		return err
	}
	if !g.CUDA {
		fix := "Update the NVIDIA driver (Game Ready or Studio, from nvidia.com), restart the PC, then press Install again"
		if !assetOnWindows() {
			fix = "Install or update NVIDIA's own driver (on Ubuntu: Software & Updates → Additional Drivers, or sudo ubuntu-drivers install), restart, check that nvidia-smi lists the card, then press Install again"
		}
		return fmt.Errorf("PyTorch is installed but can't use an NVIDIA card here (%s). %s", firstNonEmpty(g.Why, "it sees no CUDA device"), fix)
	}
	return os.WriteFile(pcPackagesMark(dir), []byte(lockSum(lock)+"\n"), 0o644)
}

// cudaFacts is what PyTorch says about the card (the Heads read it back from the venv).
type cudaFacts struct {
	CUDA  bool   `json:"cuda"`
	Name  string `json:"name,omitempty"`
	VRAM  int64  `json:"vram,omitempty"`
	Torch string `json:"torch,omitempty"`
	Why   string `json:"why,omitempty"`
}

const cudaCheckScript = `import json
try:
    import torch
    ok = torch.cuda.is_available()
    out = {"cuda": ok, "torch": torch.__version__}
    if ok:
        out["name"] = torch.cuda.get_device_name(0)
        out["vram"] = torch.cuda.get_device_properties(0).total_memory
    else:
        out["why"] = "torch %s, built for CUDA %s, finds no CUDA device" % (torch.__version__, torch.version.cuda)
except Exception as e:
    out = {"cuda": False, "why": "%s: %s" % (type(e).__name__, e)}
print(json.dumps(out))
`

func cudaCheck(ctx context.Context, py string) (cudaFacts, error) {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(cctx, py, "-c", cudaCheckScript)
	hideWindow(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return cudaFacts{}, ctx.Err()
	}
	var g cudaFacts
	if json.Unmarshal([]byte(lastLines(string(out), 1)), &g) != nil {
		return cudaFacts{}, fmt.Errorf("its Python didn't say whether it sees the card (%v): %s", err, lastLines(string(out), 3))
	}
	return g, nil
}

// hasNvidia says whether this computer lists an NVIDIA card.
func (a *App) hasNvidia() bool {
	for _, g := range a.sysInfo().GPUs {
		if strings.Contains(strings.ToUpper(g.Name), "NVIDIA") {
			return true
		}
	}
	return false
}

// unzipKeep unpacks the files keep picks from a .zip into dir, flat (uv's Windows build).
func unzipKeep(path, dir string, keep func(string) bool) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	found := 0
	for _, f := range z.File {
		name := filepath.Base(filepath.FromSlash(f.Name))
		if f.FileInfo().IsDir() || !keep(name) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		dst, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err == nil {
			_, err = io.Copy(dst, io.LimitReader(rc, 200<<20))
			if cerr := dst.Close(); err == nil {
				err = cerr
			}
		}
		rc.Close()
		if err != nil {
			return err
		}
		found++
	}
	if found == 0 {
		return errors.New("the archive holds no uv")
	}
	return nil
}
