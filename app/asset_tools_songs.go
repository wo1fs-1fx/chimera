package main

// asset_tools_songs.go: two installs on the Models page that work through Chimera's own ComfyUI (asset_tools_comfyui.go,
// comfy.go) besides the 3D ones (Dec 23 2026: "i want everything ive been using in chimera to really just be a 1 click
// download for another user"):
//
//   - Changing a picture (edit): FLUX.2 klein 4B, which follows an instruction ("make it night", "remove the lamp"), with
//     the picture-edit Head. Three files, 16 GB, the ones 3D scenes from a picture brings too: whichever row comes first
//     downloads them, and the other finds them there.
//   - Songs (songs): ACE-Step 1.5 turbo in one file, 10 GB, with the songs Head: words to a song, and changes to it.
//
// Each stands alone: it brings ComfyUI itself, with its Python, when no other row has yet, and none of the 3D models.

import (
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Neither row is in the app until a real run has shown that it works: installed through its own button in a copy of
// Chimera, its examples run one at a time, and what comes out looked at and measured. Then its line here becomes true, and
// nothing else has to change. Until then there's no row, no button and no install, and its Head isn't written anywhere.
const (
	editTried  = false
	songsTried = false
)

// untried, when it's anything, has both rows show before that: in tests, and in the copy of Chimera the real run builds
// for itself (go build -ldflags "-X main.untried=show").
var untried string

// rowOff says whether a row on the Models page stays out of the app for now.
func rowOff(id string) bool {
	return untried == "" && (id == editSpec.ID && !editTried || id == songsSpec.ID && !songsTried)
}

// headOff says whether a Head Chimera carries stays out with its row.
func headOff(id string) bool {
	return id == editSpec.Head && rowOff(editSpec.ID) || id == songsSpec.Head && rowOff(songsSpec.ID)
}

// rowsShown is a list of rows without the ones that stay out.
func rowsShown(all []assetToolSpec) []assetToolSpec {
	if !slices.ContainsFunc(all, func(s assetToolSpec) bool { return rowOff(s.ID) }) {
		return all
	}
	return slices.DeleteFunc(slices.Clone(all), func(s assetToolSpec) bool { return rowOff(s.ID) })
}

// comfyHeads are the Heads whose nodes an install looks for in the ComfyUI it has just put there.
func comfyHeads() []string {
	return slices.DeleteFunc([]string{"trellis-3d", "room-3d", editSpec.Head, songsSpec.Head}, headOff)
}

// songsLeastMac is the oldest macOS songs are made on: PyTorch refuses the last steps from what ACE-Step makes to sound
// (transposed convolutions over more than 65,536 samples) on a Mac older than that (PyTorch 2.15,
// aten/src/ATen/native/mps/operations/Convolution.mm, mps_convolution_backward_input).
const songsLeastMac = "15.1"

const (
	comfyACE   = "Comfy-Org/ACE-Step-1.5"
	comfyACEAt = "371bb1680f8c88d8c1083f6ffb6330d3d55bff76"
)

func init() {
	for _, m := range comfyModels["scenes"] {
		if m.Repo == comfyKlein {
			comfyModels["edit"] = append(comfyModels["edit"], m)
		}
	}
	comfyModels["songs"] = []comfyModel{
		{"checkpoints", comfyACE, comfyACEAt, hfFile{Path: "checkpoints/ace_step_1.5_turbo_aio.safetensors", Size: 10025478736, SHA256: "67b0f43aa5c51c840bd0228e6a935d8ff416ec87e5df2fc0637da17a561252bc"}},
	}
}

const (
	editWhat = "Changes a picture the way you ask and keeps the rest of it: night for day, another style, something added, taken out or in another colour. " +
		"FLUX.2 klein 4B does it, in a ComfyUI of Chimera's own that starts for a picture and stops after: there's nothing to open or keep running."
	editLicense = "FLUX.2 klein 4B and the Qwen3 4B that reads your words are under the Apache 2.0 licence, ComfyUI under the GPL 3.0."

	songsWhat = "Makes a song from your words, sung or instrumental, as an MP3 that plays in the chat, and new versions of it: another style, faster, longer, with other words. " +
		"ACE-Step 1.5 makes it, in a ComfyUI of Chimera's own that starts for a song and stops after. A model in Ollama writes the words it sings; with none there, send your own, or it's instrumental."
	songsLicense = "ACE-Step 1.5 is under the MIT licence, the Qwen3 models inside it under the Apache 2.0 one, ComfyUI under the GPL 3.0."
)

var (
	editSpec = assetToolSpec{ID: "edit", Name: "Changing a picture", Head: "picture-edit", SizeGB: 17,
		From: "Hugging Face, GitHub and the Python package index",
		What: editWhat + " About a minute a picture on a Mac Studio, and it wants about 16 GB of memory free while it works.", License: editLicense}
	songsSpec = assetToolSpec{ID: "songs", Name: "Songs", Head: "songs", SizeGB: 11,
		From: "Hugging Face, GitHub and the Python package index",
		What: songsWhat + " It wants about 16 GB of memory free while it works.", License: songsLicense}

	// The same on a PC, where PyTorch for CUDA takes more room.
	editSpecPC = assetToolSpec{ID: "edit", Name: editSpec.Name, Head: editSpec.Head, SizeGB: 23,
		From: "Hugging Face, GitHub, PyTorch's site and the Python package index", What: editWhat, License: editLicense}
	songsSpecPC = assetToolSpec{ID: "songs", Name: songsSpec.Name, Head: songsSpec.Head, SizeGB: 17,
		From: "Hugging Face, GitHub, PyTorch's site and the Python package index", What: songsWhat, License: songsLicense}
)

// ollamaPort is the port of the Ollama Chimera uses, for a Head that works through ComfyUI, may reach named ports of this
// computer alone, and asks Ollama too (it reads OLLAMA_HOST): the songs Head has a model there write its lyrics.
func (a *App) ollamaPort(m PluginManifest) []int {
	if a.ollama == nil || !slices.Contains(m.Env, "OLLAMA_HOST") {
		return nil
	}
	u, err := url.Parse(a.ollama.Client().Base)
	if err != nil {
		return nil
	}
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil
	}
	if port, err := strconv.Atoi(u.Port()); err == nil && port > 0 {
		return []int{port}
	}
	return nil
}

// ---------- what the shared ComfyUI does for them ----------

// comfyWords is the folder of its output where ComfyUI keeps the words of a picture's change as its model reads them, for
// the job after the one that read them: so the model that reads words and the one that draws, 8 GB each, are never both in
// memory. comfyPathsFor writes the file that tells it to look there, and gives the option that names it.
const comfyWords = "words"

func comfyPathsFor(work string) ([]string, error) {
	if rowOff(editSpec.ID) {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Join(work, "output", comfyWords), 0o700); err != nil {
		return nil, err
	}
	file := filepath.Join(work, "paths.yaml")
	return []string{"--extra-model-paths-config", file}, os.WriteFile(file, []byte("chimera:\n  embeddings: output/"+comfyWords+"\n"), 0o600)
}

// comfyMakes is what a Head makes with ComfyUI, for the sentences that speak of it.
func comfyMakes(m PluginManifest) string {
	is := func(kind string) bool {
		return slices.ContainsFunc(m.Produces, func(t string) bool { return strings.HasPrefix(t, kind) })
	}
	switch {
	case is("model/"):
		return "3D model"
	case is("audio/"):
		return "song"
	case is("image/"):
		return "picture"
	}
	return "3D model"
}

// comfySays has a sentence about ComfyUI starting name what this Head makes: it speaks of a 3D model.
func comfySays(m PluginManifest, s string) string {
	if what := comfyMakes(m); what != "3D model" {
		return strings.Replace(s, "which makes the model", "which makes the "+what, 1)
	}
	return s
}

// comfyMaking is what's being made with ComfyUI now.
func (a *App) comfyMaking() string {
	if a.tools != nil {
		running := a.runningGPUHeads()
		for _, p := range a.tools.installed() {
			if p.Probe.ComfyUI && slices.Contains(running, p.Manifest.Name) {
				return comfyMakes(p.Manifest)
			}
		}
	}
	return "3D model"
}
