package main

// asset_tools_dust.go: 3D models from words, with one click, from the Models page's Picture and 3D tools. Dust, a small
// open model of Sandflow's, writes an object as a short program for Sand3D, Sandflow's library for Blender, and Blender
// builds it. The Head dust-3d does that (heads/dust-3d, which Chimera carries); what it needs, someone had to find,
// convert and build by hand. One click puts it all in ~/chimera-tools/dust-3d, where the Head looks first:
//
//   - gguf: Dust and the part of it that sees pictures, from mradermacher's copies on Hugging Face at one revision, each
//     held to its size and SHA-256. Which Dust goes by the Mac's memory (dustModels).
//   - sand3d: Sand3D 1.7.0 as its repository has it at that tag, known by the sum of its files.
//   - llama.cpp: the build cable pairs run (cable_llama.go), the same release by the same pins, copied from Chimera's own
//     folder when it's there. It has to be a copy: a Head may not look into Chimera's folder.
//
// Blender comes first, by its own row. Nothing here stays running: the Head starts llama.cpp's server for one model, and
// ends it with that.
//
// Dust's weights are under CC BY-NC 4.0, for non-commercial use only, which the row says before Install.
//
// How it was chosen, all from the makers' own pages and the pinned sources (Dec 23 2026):
//   - The 9B is the best of the three, the 4B nearly as good (Dust's card: 0.475, 0.712 and 0.666 on its three tests
//     against 0.467, 0.694 and 0.663; the 2B has 0.452, 0.686 and 0.627). Nobody has measured a 9B squeezed into the 4B's
//     size, so a Mac with less memory gets the 4B at the same 8 bits.
//   - Both remember 32 KB for each of the 16,384 tokens the card gives them (8 of 32 layers keep a cache, by their
//     config.json): 0.54 GB, whatever the files' size.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// dustTried says whether a real run with a real Dust has shown that all of this works
// (.claude/real-app-work/tools/try-dust.py is that run). Until then there's no row, no Head of it, and no request goes
// another way for it.
const dustTried = false

// dustOn is what everything here asks (tests, and the real run's own build, switch it on).
var dustOn = dustTried

const (
	dustHead     = "dust-3d"
	dustLeastRAM = 16 // GB

	sand3dRepo    = "Sandflow-ai/sand3d"
	sand3dVersion = "1.7.0"
	sand3dCommit  = "9b1e7c579788c2c41445a830764e47549ee5115f" // the tag v1.7.0
	sand3dSize    = 9_800_000                                  // its archive, about: it's known by what it unpacks to
	sand3dRoom    = 13_300_000
)

// sand3dTree is the sum of that commit's files (treeSum; tests stand in their own).
var sand3dTree = "5f858966fee96c8e0a16ffd513f336beeeb3ddb04de0b969a757f5c8890ec2d6"

// dustModel is one Dust: its GGUF and the one that sees pictures for it.
type dustModel struct {
	name   string
	ram    float64 // GB a Mac needs for it to be the one it gets
	sizeGB float64 // on the disk, with Sand3D and llama.cpp
	files  hfModel
}

// dustModels are the Dusts Chimera installs, the best first (tests stand in their own).
var dustModels = []dustModel{
	{name: "Dust 9B", ram: 24, sizeGB: 10.6, files: hfModel{Repo: "mradermacher/dust-research-v1-9b-GGUF", Rev: "6885f8ac7b2f4d889f2f47442df4715b5fba9361", Files: []hfFile{
		{Path: "dust-research-v1-9b.Q8_0.gguf", Size: 9533397664, SHA256: "2278c36e64d570029534fe54a084245fce15dd9939853fe4c1984e66175c8846"},
		{Path: "dust-research-v1-9b.mmproj-f16.gguf", Size: 918165984, SHA256: "d81228189afbbc8771528c7f06208191f9c6b845dbe1058b87ead6fcd780bcb4"},
	}}},
	{name: "Dust 4B", ram: dustLeastRAM, sizeGB: 5.9, files: hfModel{Repo: "mradermacher/dust-research-v1-4b-GGUF", Rev: "0d327c294d4ce0bfcf4e9ac0558a1eba1038850a", Files: []hfFile{
		{Path: "dust-research-v1-4b.Q8_0.gguf", Size: 5161517696, SHA256: "0b978ddb92f802513626c77b0fb51ce189dc5bccc7c25509411c659b53a89fe5"},
		{Path: "dust-research-v1-4b.mmproj-f16.gguf", Size: 672423488, SHA256: "a1f065377ff9ea4447866ad51a3b990bcf576543fe75a425a2c43ef449b81d5f"},
	}}},
}

var dustSpec = assetToolSpec{ID: "dust", Name: "3D models from words", Head: dustHead, Deps: []string{"blender"}, From: "Hugging Face and GitHub",
	What:    "Builds a 3D model of an object from words alone, or from a picture of it: furniture, tools, machines, buildings. Dust, a small model, writes it as a program of named parts in real sizes, and Blender builds that. You get the program too: change a number in it and build it again. It wants 8 to 13 GB of memory free while it works. To ask for it by name, say “dust”.",
	License: "Dust, the model that writes the programs, is for non-commercial use only: Sandflow gives its weights under CC BY-NC 4.0. Sand3D is under the Apache 2.0 licence, llama.cpp under the MIT licence.",
	Here:    (*App).dustHere}

// withDust is a system's tools with this one among them, after those that make 3D models from pictures.
func withDust(specs []assetToolSpec) []assetToolSpec {
	if !dustOn {
		return specs
	}
	at := slices.IndexFunc(specs, func(s assetToolSpec) bool { return s.ID == "rig" })
	return slices.Insert(slices.Clone(specs), max(at, 0), dustSpec)
}

// dustHere is what this computer's Dust takes on the disk, or why there's none for it.
func (a *App) dustHere() (sizeGB float64, whyNot string) {
	if assetPlatform != "darwin/arm64" {
		return dustModels[0].sizeGB, "Chimera installs this on Macs with Apple silicon for now."
	}
	if gb := a.ramGB(); gb > 0 && gb < dustLeastRAM && !a.ownHead(dustHead) {
		return dustModels[0].sizeGB, fmt.Sprintf("This needs a Mac with %d GB of memory or more, and this one has %.0f GB.", dustLeastRAM, gb)
	}
	return a.dustModel().sizeGB, ""
}

// ramGB is this computer's memory (0 when it isn't known), also in the first seconds, before Chimera has looked at the
// computer.
func (a *App) ramGB() float64 {
	if gb := a.sysInfo().RAMGB; gb > 0 {
		return gb
	}
	if m, ok := readMemory(); ok {
		return float64(m.all) / (1 << 30)
	}
	return 0
}

// dustModel is the Dust for this computer: the best one it has the memory for.
func (a *App) dustModel() dustModel {
	gb := a.ramGB()
	for _, m := range dustModels {
		if gb >= m.ram {
			return m
		}
	}
	return dustModels[len(dustModels)-1]
}

// dust is where all of it goes, and dustFiles where its models do.
func (p assetToolPaths) dust() string      { return filepath.Join(p.home, "chimera-tools", "dust-3d") }
func (p assetToolPaths) dustFiles() string { return filepath.Join(p.dust(), "gguf") }

// dustThere is the best Dust whose files are all there.
func dustThere(p assetToolPaths) (dustModel, bool) {
	for _, m := range dustModels {
		if m.files.missingIn(p.dustFiles()) == 0 {
			return m, true
		}
	}
	return dustModel{}, false
}

// dustPart is a folder of it that's put there as a whole: what it's called, a file it can't do without, and what the mark
// Chimera leaves in it says.
type dustPart struct{ dir, file, want string }

const dustMark = ".chimera-part"

func (p assetToolPaths) dustLlama() dustPart {
	return dustPart{filepath.Join(p.dust(), "llama.cpp"), "llama-server", llamaRelease}
}

func (p assetToolPaths) dustSand3D() dustPart {
	return dustPart{filepath.Join(p.dust(), "sand3d"), filepath.Join("src", "sand3d", "__init__.py"), sand3dTree}
}

// there says whether the part is in its place: Chimera's, or one somebody put there themselves (it has no mark).
func (d dustPart) there() bool {
	mark, err := os.ReadFile(filepath.Join(d.dir, dustMark))
	return fileExists(filepath.Join(d.dir, d.file)) && (err != nil || strings.TrimSpace(string(mark)) == d.want)
}

// put has make fill a folder beside the part's place, and only then moves it in, in the place of an older one of
// Chimera's. A folder of somebody's own stays as it is.
func (d dustPart) put(what string, make func(next string) error) error {
	if entries, err := os.ReadDir(d.dir); err == nil && len(entries) > 0 && !fileExists(filepath.Join(d.dir, dustMark)) {
		return fmt.Errorf("there's a folder of your own at %s, where %s goes. Move it somewhere else, then install this", tildePath(d.dir), what)
	}
	next := filepath.Join(filepath.Dir(d.dir), "."+filepath.Base(d.dir)+"-new")
	if err := os.RemoveAll(next); err != nil { // half of one, from when Chimera ended in the middle
		return err
	}
	defer os.RemoveAll(next)
	if err := os.MkdirAll(next, 0o755); err != nil {
		return err
	}
	if err := make(next); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(next, dustMark), []byte(d.want+"\n"), 0o644); err != nil {
		return err
	}
	if err := os.RemoveAll(d.dir); err != nil {
		return err
	}
	return os.Rename(next, d.dir)
}

// dustNeed is what its install would add.
func (a *App) dustNeed(p assetToolPaths) toolNeed {
	var n toolNeed
	if a.ownHead(dustHead) {
		return n // the person's own, with a Dust and a llama.cpp of theirs: nothing here is for it
	}
	if !p.dustLlama().there() {
		n.parts, n.room = append(n.parts, "llama.cpp"), n.room+llamaRoom
		if a.llamaHere() == "" {
			n.bytes += llamaSize - partSize(p.dustArchive()+".incomplete", llamaSize)
		}
	}
	if !p.dustSand3D().there() {
		n.parts, n.bytes, n.room = append(n.parts, "Sand3D"), n.bytes+sand3dSize, n.room+sand3dRoom
	}
	if _, ok := dustThere(p); !ok {
		m := a.dustModel()
		left := m.files.missingIn(p.dustFiles())
		n.parts, n.bytes = append(n.parts, m.name+" ("+gbWords(left)+")"), n.bytes+left
	}
	return n
}

// llamaHere is the folder of the llama.cpp Chimera got for cable pairs, when it's the release this Chimera names.
func (a *App) llamaHere() string {
	if _, release := ownLlama(a.dataDir); release != llamaRelease {
		return ""
	}
	return ownLlamaDir(a.dataDir, llamaRelease)
}

func (p assetToolPaths) dustArchive() string {
	return filepath.Join(p.dust(), "llama-"+llamaRelease+"-bin-macos-arm64.tar.gz")
}

// installDust puts what's missing in place: the small parts first, so that a trouble with one shows before the long
// download.
func (t *AssetTools) installDust(ctx context.Context, p assetToolPaths, r *assetJobRun) error {
	if d := p.dustLlama(); !d.there() {
		if err := d.put("llama.cpp", func(next string) error { return t.dustLlamaInto(ctx, next, p, r) }); err != nil {
			return dustErr(ctx, "llama.cpp", err)
		}
	}
	if d := p.dustSand3D(); !d.there() {
		t.setPhase(r, "Downloading Sand3D "+sand3dVersion+" (10 MB)")
		if err := d.put("Sand3D", func(next string) error {
			return fetchTree(ctx, codeloadBase+"/"+sand3dRepo+"/tar.gz/"+sand3dCommit, next, func(got string) error {
				if treeSum(got, nil) != sand3dTree {
					return errors.New("what came isn't the version it should be, so it was thrown away (install again to fetch it again)")
				}
				return nil
			})
		}); err != nil {
			return dustErr(ctx, "Sand3D", err)
		}
	}
	if _, ok := dustThere(p); ok {
		return nil
	}
	m := t.app.dustModel()
	t.setPhase(r, "Downloading "+m.name+" from Hugging Face")
	r.prog.reset(m.files.size())
	return hfFetchAll(ctx, m.files, func(ctx context.Context, f hfFile) error {
		return hfFetchToDir(ctx, p.dustFiles(), m.files, f, &r.prog)
	})
}

// dustErr says which part an error is about (a stop is a stop).
func dustErr(ctx context.Context, what string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%s: %w", what, err)
}

// dustLlamaInto puts llama.cpp's programs into next: a copy of the ones Chimera got for cable pairs, else the same build
// from GitHub. Either starts once before it's used.
func (t *AssetTools) dustLlamaInto(ctx context.Context, next string, p assetToolPaths, r *assetJobRun) error {
	if from := t.app.llamaHere(); from != "" {
		t.setPhase(r, "Copying llama.cpp, which runs the model")
		if out, err := exec.CommandContext(ctx, "/bin/cp", "-cR", from+"/.", next).CombinedOutput(); err != nil {
			return fmt.Errorf("cp: %v: %s", err, lastLines(string(out), 1))
		}
	} else {
		archive := p.dustArchive()
		if !sizeIs(archive, llamaSize) || checkSum(archive, llamaSize, llamaSHA256, false) != nil {
			t.setPhase(r, "Downloading llama.cpp, which runs the model ("+gbWords(llamaSize)+")")
			r.prog.reset(llamaSize)
			if err := fetchChecked(ctx, githubBase+"/ggml-org/llama.cpp/releases/download/"+llamaRelease+"/"+filepath.Base(archive), archive, llamaSize, llamaSHA256, false, &r.prog); err != nil {
				return err
			}
		}
		defer os.Remove(archive)
		if out, err := exec.CommandContext(ctx, "/usr/bin/tar", "-xzf", archive, "-C", next, "--strip-components", "1").CombinedOutput(); err != nil {
			return fmt.Errorf("it couldn't be unpacked: %v: %s", err, lastLines(string(out), 3))
		}
	}
	t.setPhase(r, "Starting llama.cpp once to check it")
	return llamaStarts(ctx, next)
}

// dustRoom has Ollama let go of the models nobody is using before Dust starts, where there isn't memory for both. (An
// engine left idle and Chimera's own ComfyUI give way already, as they do for every Head that needs the GPU.)
func (a *App) dustRoom(ctx context.Context, head string) {
	if !dustOn || head != dustHead || a.ollama == nil {
		return
	}
	want := headRoom // for a Dust of the person's own, whatever it is
	if m, ok := dustThere(a.assetToolPaths()); ok && !a.ownHead(dustHead) {
		want = m.files.size() + 3<<30 // what the Head asks for besides, and a little more
	}
	if free, known := freeMemoryNow(); known && free < want {
		a.unloadIdleOllama(ctx)
	}
}

// ---------- which requests it takes ----------

// dustAskedRe is a request that names Dust or Sand3D, or asks for what only a model written as a program can be. Not one
// about dust.
var dustAskedRe = regexp.MustCompile(`(?i)\bsand3d\b|\b(?:use|using|ask|let|try|via)\s+(?:the\s+)?dust\b|\bhave\s+dust\s+(?:make|build|model|write|do)\b|` +
	`\bdust[ -]?(?:3-?d|\d+b|head)\b|^\s*(?:with\s+)?dust\s*[:,]|\b(?:3-?d|models?|mesh|glb)\b.*\bwith\s+dust\s*[.!?]*\s*$|\b(?:cad|parametric|editable)\b`)

// dustPlace puts Dust's Head where it belongs among the Heads that could do a request, once they're ranked: first when
// it's asked for, else behind every Head that makes a 3D model too (Hunyuan3D, TRELLIS.2 and their like, which give
// textures and fine shapes). Their words fit such a request alike, and stars or an alphabet shouldn't decide it. The
// others keep their order, so having Dust changes nothing for a request they take.
func dustPlace(cs []PluginCandidate, query string, head func(id string) PluginInfo) {
	at := slices.IndexFunc(cs, func(c PluginCandidate) bool { return c.ID == dustHead })
	if !dustOn || at < 0 {
		return
	}
	to := at
	if dustAskedRe.MatchString(query) {
		to = 0
	} else {
		for i := at + 1; i < len(cs); i++ {
			if p := head(cs[i].ID); meshHead(p) || texturedHead(p) {
				to = i
			}
		}
	}
	it := cs[at]
	if to < at {
		copy(cs[to+1:at+1], cs[to:at])
	} else {
		copy(cs[at:to], cs[at+1:to+1])
	}
	cs[to] = it
}
