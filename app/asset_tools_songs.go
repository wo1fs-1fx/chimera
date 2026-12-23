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
	editWhat    = "Changes a picture the way you ask: another style, night for day, something added, taken out or in another colour."
	editLicense = "FLUX.2 klein 4B and the Qwen3 4B that reads your words are under the Apache 2.0 licence, ComfyUI under the GPL 3.0."

	songsWhat    = "Makes a song from your words, sung or instrumental, as an MP3 that plays in the chat."
	songsLicense = "ACE-Step 1.5 is under the MIT licence, ComfyUI under the GPL 3.0."
)

var (
	editSpec = assetToolSpec{ID: "edit", Name: "Changing a picture", Head: "picture-edit", SizeGB: 17,
		From: "Hugging Face, GitHub and the Python package index", What: editWhat, License: editLicense}
	songsSpec = assetToolSpec{ID: "songs", Name: "Songs", Head: "songs", SizeGB: 11,
		From: "Hugging Face, GitHub and the Python package index", What: songsWhat, License: songsLicense}

	// The same on a PC, where PyTorch for CUDA takes more room.
	editSpecPC = assetToolSpec{ID: "edit", Name: editSpec.Name, Head: editSpec.Head, SizeGB: 23,
		From: "Hugging Face, GitHub, PyTorch's site and the Python package index", What: editWhat, License: editLicense}
	songsSpecPC = assetToolSpec{ID: "songs", Name: songsSpec.Name, Head: songsSpec.Head, SizeGB: 17,
		From: "Hugging Face, GitHub, PyTorch's site and the Python package index", What: songsWhat, License: songsLicense}
)
