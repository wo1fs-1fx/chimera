package main

// A curated set of Ollama models, so each computer can download what fits it
// well (with headroom, to avoid models that barely fit and then time out),
// and the network ends up with the same models for the same jobs. Beside it,
// a few builds of models for an engine (llama.cpp or ds4) rather than Ollama:
// Chimera can't download those, so they're suggestions, set up by hand.

import (
	"math"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

type CatalogItem struct {
	Tag        string   `json:"tag"`
	Label      string   `json:"label"`
	SizeGB     float64  `json:"size_gb"`
	DiskOnlyGB float64  `json:"disk_only_gb,omitempty"` // the part of the download that stays on the SSD, never in memory (memFit)
	ParamsB    float64  `json:"params_b"`
	ActiveB    float64  `json:"active_b,omitempty"`
	CtxK       int      `json:"ctx_k"`
	Caps       []string `json:"caps"`
	Roles      []string `json:"roles"`
	Blurb      string   `json:"blurb"`
	Released   string   `json:"released,omitempty"` // when its maker released it: "2026-12-04", or "2026-12" when only the month is known; "" when it isn't known
	License    string   `json:"license"`
	MacOnly    bool     `json:"mac_only,omitempty"`
	NoMac      bool     `json:"no_mac,omitempty"` // no Metal build: Nvidia/AMD/CPU only
	KVKB       float64  `json:"-"`                // KV cache per token of context, when known from the architecture
	// RecommendedFor are the roles a model is recommended for (from another Claude agent's picks for this
	// pool, Dec 2026): where it fits with room to spare, it's the pick for them over a bigger model.
	RecommendedFor []string `json:"recommended_for,omitempty"`

	// For this computer:
	Fit        string   `json:"fit"`     // comfortable, tight, too_big, unsupported
	NeedGB     float64  `json:"need_gb"` // memory with an 8K context
	Installed  bool     `json:"installed"`
	Best       bool     `json:"best"`
	EstTokS    float64  `json:"est_tok_s,omitempty"`
	OverLimit  bool     `json:"over_limit,omitempty"` // bigger than your lending limit
	NetDevices []string `json:"net_devices"`          // devices in the network that have it
	NetMixed   bool     `json:"net_mixed,omitempty"`  // devices have different versions
}

// releaseUnknown is a catalog model's Released when no date could be found for
// it: the page then shows none, and it's the oldest when picks are compared.
const releaseUnknown = "unknown"

// The curated catalog. Every tag was confirmed on ollama.com (Oct 24, 2026, and again on Dec 15,
// 2026); sizes are the default tag's download. Rough tiers: small/fast → coding → vision →
// reasoning → big → embeddings → media. Picture and 3D-mesh generation are mostly NOT Ollama models
// (and Ollama's own image models are Mac only so far): they're Heads wrapping ComfyUI, Hunyuan3D and
// the like — see ../heads/.
//
// Released is when the model's maker released it (not when Ollama added a tag), and License is its
// licence as the maker names it; the comment above each entry says where both were read (Dec 15, 2026).
// Dec 2026, from another Claude agent's picks for this pool: Qwen 4, Inkling 2 Mini, Flint 1.1 and
// Ternary Bonsai 2.5 came in, and sixteen 2024 and 2025 models they supersede went out (Llama 3.2 and
// 3.3, Qwen 2.5 Coder, DeepSeek-R1, Magistral, Qwen3-Coder, Qwen3-Next, Qwen3-VL and Qwen 3.6).
var catalog = []CatalogItem{
	// ---- small and fast (1–4B) ----
	// Mar 2, 2026: Qwen's news (github.com/QwenLM/Qwen3.8: "Qwen3.5-9B, Qwen3.5-4B, Qwen3.5-2B ... are now
	// available"). Apache 2.0: its Hugging Face card. The same for the 4B and 9B.
	// "Fast" is recommended to be the 4B, not the smaller 2B: Chimera's own small questions (which passages
	// of a search answer it, what to look up on the web, the words a picture is drawn anew from) go to a chat
	// model of 3B to 9B (docs_rerank.go), and from 36 GB on nothing else recommended is one.
	{Tag: "qwen3.5:2b", Label: "Qwen 3.5 2B", SizeGB: 2.7, ParamsB: 2, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"fast"}, Released: "2026-03-02", License: "Apache 2.0", Blurb: "Tiny and quick. Good for routing, short answers and small machines."},
	{Tag: "qwen3.5:4b", Label: "Qwen 3.5 4B", SizeGB: 3.3, ParamsB: 4, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"fast", "general", "vision"}, RecommendedFor: []string{"fast"}, Released: "2026-03-02", License: "Apache 2.0", Blurb: "Small Qwen that also looks at images and thinks step by step, in under 4 GB."},
	// Mar 16, 2026: NVIDIA's Hugging Face card ("Release Date: 3/16/2026"; its blog post came a day later).
	// NVIDIA Nemotron Open Model License: the same card (Ollama's copy names NVIDIA's Open Model License).
	{Tag: "nemotron-3-nano:4b", Label: "Nemotron 3 Nano 4B", SizeGB: 2.8, ParamsB: 4, CtxK: 256, Caps: []string{"tools", "thinking"}, Roles: []string{"fast", "reasoning"}, Released: "2026-03-16", License: "NVIDIA Nemotron Open Model License", Blurb: "NVIDIA's 4B with switchable reasoning and tool use, built for quick local agents."},
	// Apr 2, 2026: Google's announcement (blog.google: "Today, we are introducing Gemma 4"; Hugging Face's
	// post the same day. Google's release notes say March 31). Apache 2.0: Gemma 4's model card. Also 26B.
	{Tag: "gemma4:e4b", Label: "Gemma 4 E4B", SizeGB: 6.6, ParamsB: 8, CtxK: 128, Caps: []string{"tools", "thinking", "vision", "audio"}, Roles: []string{"fast", "general", "vision", "audio"}, RecommendedFor: []string{"audio"}, Released: "2026-04-02", License: "Apache 2.0", Blurb: "Google's small Gemma 4 (4.5B effective): text, images and audio in under 7 GB."},
	{Tag: "qwen3.5:9b", Label: "Qwen 3.5 9B", SizeGB: 6.6, ParamsB: 9, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "coding", "reasoning", "fast"}, Released: "2026-03-02", License: "Apache 2.0", Blurb: "Solid all-rounder that fits almost anything."},

	// ---- coding ----
	// Dec 9, 2025: Mistral's news (mistral.ai/news/devstral-2-vibe-cli). Apache 2.0 for Small 2: the same post.
	{Tag: "devstral-small-2:24b", Label: "Devstral Small 2 24B", SizeGB: 15, ParamsB: 24, CtxK: 384, Caps: []string{"tools", "vision"}, Roles: []string{"coding", "planner"}, Released: "2025-12-09", License: "Apache 2.0", Blurb: "Mistral's agentic coder: explores whole codebases, edits many files, reads screenshots."},
	// Dec 2, 2026: no post of Recursive's gives a date; its release notes put rec v0.1.3, "runs Flint 1.1",
	// on 2026-12-02, the day its Hugging Face repo (RecursiveSI/flint-v1.1) was made. Apache 2.0: its card.
	{Tag: "flint-1.1:40b-a2b", Label: "Flint 1.1 40B-A2B", SizeGB: 24, ParamsB: 39.8, ActiveB: 2.5, CtxK: 256, Caps: []string{"tools", "thinking"}, Roles: []string{"coding"}, Released: "2026-12-02", License: "Apache 2.0", Blurb: "Recursive's coding-agent model; 2.5B active, so it's fast in agent loops."},

	// ---- vision ----
	// Feb 3, 2026: Z.ai's post introducing it (its Hugging Face card gives no date). MIT: its card.
	{Tag: "glm-ocr", Label: "GLM-OCR 0.9B", SizeGB: 2.7, ParamsB: 0.9, CtxK: 128, Caps: []string{"vision", "tools"}, Roles: []string{"vision"}, Released: "2026-02-03", License: "MIT", Blurb: "Tiny document reader: scans, tables and formulas to text."},
	// Jun 3, 2026: Google's release notes ("Release of Gemma 4 12B Unified") and its post. Apache 2.0: the post.
	{Tag: "gemma4:12b", Label: "Gemma 4 12B", SizeGB: 8.0, ParamsB: 12, CtxK: 256, Caps: []string{"tools", "thinking", "vision", "audio"}, Roles: []string{"general", "reasoning", "vision", "audio"}, RecommendedFor: []string{"audio"}, Released: "2026-06-03", License: "Apache 2.0", Blurb: "Sees images and hears audio. Strong for its size."},
	// Sep 17, 2026: PrismML's news (prismml.com/news). Apache 2.0: the same.
	{Tag: "bonsai-2:27b", Label: "Bonsai 2 27B (ternary)", SizeGB: 8.3, ParamsB: 27, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"vision", "general"}, Released: "2026-09-17", License: "Apache 2.0", Blurb: "A 27B vision model squeezed into 8.3 GB with ternary weights: a big model on a small GPU."},
	// Nov 24, 2026: PrismML's news ("November 24, 2026"). Apache 2.0: the same. Ollama has no tag of its own for
	// it yet: frob's is the Q2_0 file of prism-ml/Ternary-Bonsai-2.5-27B-GGUF.
	{Tag: "frob/ternary-bonsai-2.5", Label: "Ternary Bonsai 2.5 27B", SizeGB: 8.3, ParamsB: 27, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "vision"}, Released: "2026-11-24", License: "Apache 2.0", Blurb: "PrismML's Qwen 3.8 27B in ternary weights: a 27B model with vision in 8 GB. Shared on Ollama by someone else until an official tag exists."},

	// ---- reasoning ----
	// Aug 5, 2025: OpenAI (openai.com/index/introducing-gpt-oss). Apache 2.0: the same. Also 120b.
	{Tag: "gpt-oss:20b", Label: "gpt-oss 20B", SizeGB: 14, ParamsB: 21, ActiveB: 3.6, CtxK: 128, KVKB: 48, Caps: []string{"tools", "thinking"}, Roles: []string{"reasoning", "general"}, Released: "2025-08-05", License: "Apache 2.0", Blurb: "Fast reasoning model (mixture of experts). Runs in 16 GB."},

	// ---- general, mid to big ----
	{Tag: "gemma4:26b", Label: "Gemma 4 26B", SizeGB: 18, ParamsB: 26, ActiveB: 4, CtxK: 256, Caps: []string{"tools", "thinking", "vision", "audio"}, Roles: []string{"general", "vision", "audio"}, RecommendedFor: []string{"audio"}, Released: "2026-04-02", License: "Apache 2.0", Blurb: "Mixture of experts with vision and audio. Quick for its size."},
	// Nov 20, 2026: Thinking Machines (thinkingmachines.ai/news/inkling-2-mini; its card: "Date of release:
	// November 20, 2026"). Apache 2.0: its Hugging Face card.
	{Tag: "inkling-2-mini:26b-a5b", Label: "Inkling 2 Mini 26B-A5B", SizeGB: 20, ParamsB: 26, ActiveB: 5.4, CtxK: 1024, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "coding", "vision"}, Released: "2026-11-20", License: "Apache 2.0", Blurb: "Thinking Machines' native 4-bit agent model with a 1M window, for 32 GB+ Macs."},
	// Aug 14, 2026: Qwen's news (github.com/QwenLM/Qwen3.8). Apache 2.0: its Hugging Face card.
	{Tag: "qwen3.8:27b", Label: "Qwen 3.8 27B", SizeGB: 18, ParamsB: 27, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "coding", "reasoning", "planner"}, Released: "2026-08-14", License: "Apache 2.0", Blurb: "One dense 27B for coding, research, long agent runs, images and long video."},
	// Apr 28, 2026: NVIDIA's blog (it names it Nemotron 3 Nano Omni 30B-A3B). NVIDIA Open Model Agreement:
	// its Hugging Face card. No audio: NVIDIA's model hears speech and sees video, but every tag on
	// ollama.com/library/nemotron3 gives its input as "Text, Image" (Dec 15, 2026).
	{Tag: "nemotron3:33b", Label: "Nemotron 3 Omni 33B", SizeGB: 21, ParamsB: 33, CtxK: 128, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"vision", "general"}, Released: "2026-04-28", License: "NVIDIA Open Model Agreement", Blurb: "NVIDIA's model for images and text. NVIDIA's own also hears speech and sees video, but Ollama's build takes text and pictures only."},
	// Dec 4, 2026: Qwen's news (github.com/QwenLM/Qwen3.8-Flash-Next) and Unsloth's guide ("Released December 4,
	// 2026 under Apache 2.0"); Apache 2.0 on its Hugging Face card too. The tag says it requires Ollama
	// 0.40.21. No DiskOnlyGB: Ollama keeps Qwen 4's lookup table in memory (an 8-bit import into Ollama
	// held all 21.8 GB of it, Dec 11 2026); the engine builds below leave it on the SSD.
	{Tag: "qwen4:35b-a3b", Label: "Qwen 4 35B-A3B", SizeGB: 37, ParamsB: 35, ActiveB: 3, CtxK: 1024, KVKB: 20, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "coding", "reasoning", "vision", "planner"}, RecommendedFor: []string{"general", "coding", "reasoning", "vision", "planner"}, Released: "2026-12-04", License: "Apache 2.0", Blurb: "Qwen's newest, and on Qwen's own tests the best open model under 50B for coding and agents. Only 3B is active, so it's quick. Needs Ollama 0.40.21 or newer."},
	// Oct 15, 2026: NVIDIA's blog ("Super VL and Bolt 74B-A9B are available now") and its Hugging Face card.
	// OpenMDW License 1.1: the card. Ollama: "Apple Silicon / Metal is not currently supported".
	{Tag: "nemotron-3.5-bolt:74b-a9b", Label: "Nemotron 3.5 Bolt 74B-A9B", SizeGB: 25, ParamsB: 74, ActiveB: 9, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"general", "vision", "planner"}, NoMac: true, Released: "2026-10-15", License: "OpenMDW License 1.1", Blurb: "Fast 74B mixture of experts with vision in 25 GB — Nvidia/AMD only, no Metal build."},
	{Tag: "gpt-oss:120b", Label: "gpt-oss 120B", SizeGB: 65, ParamsB: 117, ActiveB: 5.1, CtxK: 128, KVKB: 72, Caps: []string{"tools", "thinking"}, Roles: []string{"planner", "reasoning"}, Released: "2025-08-05", License: "Apache 2.0", Blurb: "The network's brain: plans long tasks and reviews work. Needs ~96 GB."},
	// Oct 15, 2026: NVIDIA's blog (Nemotron 3.5 Super VL) and its Hugging Face card. OpenMDW License 1.1: the card.
	{Tag: "nemotron-3.5-super:120b", Label: "Nemotron 3.5 Super 120B-A12B", SizeGB: 80, ParamsB: 120, ActiveB: 12, CtxK: 1024, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"planner", "reasoning", "vision"}, Released: "2026-10-15", License: "OpenMDW License 1.1", Blurb: "NVIDIA's 1M-context vision model for a 96 GB machine."},
	// Feb 24, 2026: Qwen's news ("Qwen3.5-122B-A10B, Qwen3.5-35B-A3B, and Qwen3.5-27B are released"). Apache 2.0.
	{Tag: "qwen3.5:122b", Label: "Qwen 3.5 122B", SizeGB: 81, ParamsB: 122, ActiveB: 10, CtxK: 256, Caps: []string{"tools", "thinking", "vision"}, Roles: []string{"planner"}, Released: "2026-02-24", License: "Apache 2.0", Blurb: "Largest option here, with vision. Needs 128 GB."},

	// ---- embeddings ----
	// Feb 14, 2024: Nomic's post on v1.5, which Ollama's tag is. Apache 2.0: its Hugging Face card.
	{Tag: "nomic-embed-text", Label: "Nomic Embed", SizeGB: 0.27, ParamsB: 0.14, CtxK: 8, Caps: []string{"embedding"}, Roles: []string{"embeddings"}, Released: "2024-02-14", License: "Apache 2.0", Blurb: "Tiny embedding model for searching the library."},
	// Sep 4, 2025: Google's release notes and post. Gemma Terms of Use: its card (Gemma 4 is Apache 2.0, this isn't).
	{Tag: "embeddinggemma", Label: "EmbeddingGemma", SizeGB: 0.62, ParamsB: 0.3, CtxK: 2, Caps: []string{"embedding"}, Roles: []string{"embeddings"}, Released: "2025-09-04", License: "Gemma Terms of Use", Blurb: "Google's small multilingual embedding model."},
	// Jun 5, 2025: Qwen's blog (qwenlm.github.io/blog/qwen3-embedding). Apache 2.0: the same.
	{Tag: "qwen3-embedding:0.6b", Label: "Qwen3 Embedding 0.6B", SizeGB: 0.64, ParamsB: 0.6, CtxK: 32, Caps: []string{"embedding"}, Roles: []string{"embeddings"}, RecommendedFor: []string{"embeddings"}, Released: "2025-06-05", License: "Apache 2.0", Blurb: "Small modern text and code embedder with a 32K window."},
	// Jan 30, 2024: BAAI's news (github.com/FlagOpen/FlagEmbedding: "1/30/2024: Release BGE-M3"). MIT: its card.
	{Tag: "bge-m3:567m", Label: "BGE-M3", SizeGB: 1.2, ParamsB: 0.567, CtxK: 8, Caps: []string{"embedding"}, Roles: []string{"embeddings"}, Released: "2024-01-30", License: "MIT", Blurb: "Multilingual embeddings (100+ languages) with an 8K window; good for long documents."},

	// ---- media (Ollama's own; Mac only so far — for Nvidia use a Head, see ../heads/) ----
	// Nov 26, 2025: Tongyi-MAI's news (github.com/Tongyi-MAI/Z-Image). Apache 2.0: its Hugging Face card.
	{Tag: "x/z-image-turbo", Label: "Z-Image Turbo", SizeGB: 13, ParamsB: 6, Caps: []string{"image"}, Roles: []string{"images"}, MacOnly: true, Released: "2025-11-26", License: "Apache 2.0", Blurb: "Makes images from text. Experimental, Mac only for now."},
	// Jan 15, 2026: Black Forest Labs' post (bfl.ai/blog). Apache 2.0 for the 4B: the same (its 9B isn't open).
	{Tag: "x/flux2-klein:4b", Label: "FLUX.2 Klein 4B", SizeGB: 5.7, ParamsB: 4, Caps: []string{"image"}, Roles: []string{"images"}, MacOnly: true, Released: "2026-01-15", License: "Apache 2.0", Blurb: "Fast image generator with readable in-image text. Mac only for now; wants ~13 GB."},
	// Oct 20, 2026: Gradium's post open-sourcing Phonon (shown in April as a closed beta). Apache 2.0 for the
	// English 31M, the default tag: the same post (its 40M models aren't for commercial use).
	{Tag: "phonon", Label: "Phonon TTS", SizeGB: 0.113, ParamsB: 0.031, CtxK: 8, Caps: []string{"audio"}, Roles: []string{"audio"}, MacOnly: true, Released: "2026-10-20", License: "Apache 2.0", Blurb: "Reads text aloud (English) through Ollama's speech API. Apple Silicon only, Ollama 0.40.9+."},
}

// EngineBuild is a model's files for an engine (llama.cpp or ds4) rather than
// Ollama. Chimera runs such a model once engines.json describes it, but it
// doesn't download or set one up, so the Models page shows these as
// suggestions, each judged on the memory it uses here.
type EngineBuild struct {
	Label       string  `json:"label"`
	Via         string  `json:"via"`  // the engine it runs in: llama.cpp or ds4
	Repo        string  `json:"repo"` // its Hugging Face repo
	Quant       string  `json:"quant"`
	SizeGB      float64 `json:"size_gb"`      // the download
	DiskOnlyGB  float64 `json:"disk_only_gb"` // the part that stays on the SSD: the lookup table, read a few rows a token
	ParamsB     float64 `json:"params_b"`
	ActiveB     float64 `json:"active_b,omitempty"`
	KVKB        float64 `json:"-"` // as CatalogItem's
	Released    string  `json:"released,omitempty"`
	License     string  `json:"license"`
	LicenseNote string  `json:"license_note,omitempty"` // what a licence that isn't a plain open one asks
	Blurb       string  `json:"blurb"`

	// For this computer:
	MemGB  float64 `json:"mem_gb"`  // what it keeps in memory: the download less what stays on the SSD
	NeedGB float64 `json:"need_gb"` // memory with an 8K context
	Fit    string  `json:"fit"`     // comfortable, tight, too_big, unknown
}

const qwenCommunityNote = "Free to use, change and share. A business that offers models as a service, or sells an AI coding or office assistant, needs a separate licence from Qwen to use it commercially; using it inside your own company doesn't."

// Builds of Qwen 4 and Qwen 3.8 Flash Next for an engine, from another Claude agent's picks for this pool
// (Dec 2026). Each model keeps a lookup table (its n-gram "engram" embedding) that the engine reads only a few
// rows of per token, so llama.cpp (memory-mapped, with Unsloth's flags) and ds4 leave it on the SSD: that's
// DiskOnlyGB, the last part of Unsloth's files. Sizes are the files' on Hugging Face (Dec 15, 2026).
var engineBuilds = []EngineBuild{
	// Qwen 4 35B-A3B: Dec 4, 2026 and Apache 2.0, as its Ollama entry. unsloth/Qwen4-35B-A3B-GGUF has two parts
	// a quant, the second the table (11.52 GB; 21.76 GB in the 8-bit), and Unsloth's guide gives the first,
	// "Weights with engram on disk", as each one's memory. KVKB: Chimera read 20,480 bytes a token from
	// Qwen 4's config.
	{Label: "Qwen 4 35B-A3B (3-bit)", Via: "llama.cpp", Repo: "unsloth/Qwen4-35B-A3B-GGUF", Quant: "UD-Q3_K_XL", SizeGB: 30.88, DiskOnlyGB: 11.52, ParamsB: 35, ActiveB: 3, KVKB: 20, Released: "2026-12-04", License: "Apache 2.0", Blurb: "Qwen 4 at 3 bits, the smallest of these."},
	{Label: "Qwen 4 35B-A3B (4-bit)", Via: "llama.cpp", Repo: "unsloth/Qwen4-35B-A3B-GGUF", Quant: "UD-IQ4_XS", SizeGB: 32.04, DiskOnlyGB: 11.52, ParamsB: 35, ActiveB: 3, KVKB: 20, Released: "2026-12-04", License: "Apache 2.0", Blurb: "Qwen 4 at 4 bits, for a 32 to 36 GB Mac."},
	{Label: "Qwen 4 35B-A3B (4-bit XL)", Via: "llama.cpp", Repo: "unsloth/Qwen4-35B-A3B-GGUF", Quant: "UD-Q4_K_XL", SizeGB: 36.24, DiskOnlyGB: 11.52, ParamsB: 35, ActiveB: 3, KVKB: 20, Released: "2026-12-04", License: "Apache 2.0", Blurb: "A larger 4-bit Qwen 4, for a 48 GB Mac, or a 16 GB graphics card with 32 GB of RAM, where llama.cpp keeps some of its experts in RAM (--n-cpu-moe)."},
	{Label: "Qwen 4 35B-A3B (8-bit)", Via: "llama.cpp", Repo: "unsloth/Qwen4-35B-A3B-GGUF", Quant: "UD-Q8_K_XL", SizeGB: 62.29, DiskOnlyGB: 21.76, ParamsB: 35, ActiveB: 3, KVKB: 20, Released: "2026-12-04", License: "Apache 2.0", Blurb: "Qwen 4 at 8 bits, for 64 GB or more."},
	// Qwen 3.8 Flash Next 125B-A6B: Aug 26, 2026, Qwen's news ("We release Qwen3.8-Flash-Next",
	// github.com/QwenLM/Qwen3.8-Flash-Next). Qwen Community License 1.0: its Hugging Face card and LICENSE.
	// unsloth/Qwen3.8-Flash-Next-GGUF has four parts a quant, the fourth the 28.80 GB table.
	{Label: "Qwen 3.8 Flash Next 125B-A6B", Via: "llama.cpp", Repo: "unsloth/Qwen3.8-Flash-Next-GGUF", Quant: "UD-IQ4_XS", SizeGB: 93.67, DiskOnlyGB: 28.80, ParamsB: 125, ActiveB: 6, Released: "2026-08-26", License: "Qwen Community License 1.0", LicenseNote: qwenCommunityNote, Blurb: "Qwen's 125B with 6B active, the biggest that fits a 96 GB Mac."},
	{Label: "Qwen 3.8 Flash Next 125B-A6B (3-bit)", Via: "llama.cpp", Repo: "unsloth/Qwen3.8-Flash-Next-GGUF", Quant: "UD-Q3_K_XL", SizeGB: 89.46, DiskOnlyGB: 28.80, ParamsB: 125, ActiveB: 6, Released: "2026-08-26", License: "Qwen Community License 1.0", LicenseNote: qwenCommunityNote, Blurb: "Flash Next at 3 bits, leaving a 96 GB Mac a little room for other work."},
	// ds4's own (antirez/qwen3.8-flash-next-gguf, one 177.28 GB file): ds4's docs/MODELS.md give 69.74 GiB
	// (74.88 GB) for its resident weights, before runtime buffers; the rest is its table at 16 bits.
	{Label: "Qwen 3.8 Flash Next 125B-A6B (ds4)", Via: "ds4", Repo: "antirez/qwen3.8-flash-next-gguf", Quant: "Q4", SizeGB: 177.28, DiskOnlyGB: 102.40, ParamsB: 125, ActiveB: 6, Released: "2026-08-26", License: "Qwen Community License 1.0", LicenseNote: qwenCommunityNote, Blurb: "ds4's own build, the fastest on a Mac in others' tests, which raised the Mac's GPU memory limit (a system setting) to hold it."},
}

var roleOrder = []string{"planner", "general", "coding", "reasoning", "vision", "audio", "fast", "embeddings", "images"}

var roleNames = map[string]string{
	"planner": "Planner (biggest brain)", "general": "General", "coding": "Coding", "reasoning": "Reasoning",
	"vision": "Vision", "audio": "Audio", "fast": "Fast and small", "embeddings": "Embeddings", "images": "Image generation",
}

// memFit is how a model that keeps memGB in memory fits a computer with usable
// GB for models: what it needs with an 8K context, and comfortable, tight,
// too_big or unknown. Only what stays in memory counts: a lookup table an
// engine leaves on the SSD doesn't (DiskOnlyGB).
func memFit(memGB, kvKB, paramsB, usable float64) (float64, string) {
	kv := kvKB * 1024
	if kv <= 0 {
		kv = kvGuessBytes(paramsB)
	}
	need := memGB + overheadGB(memGB) + kv*8192/1e9
	switch {
	case usable <= 0:
		return need, "unknown"
	case need <= usable*comfortShare:
		return need, "comfortable"
	case need <= usable*maxShare:
		return need, "tight"
	}
	return need, "too_big"
}

// catalogFor rates every catalog model for this computer and marks the best pick per role.
func (a *App) catalogFor() ([]CatalogItem, map[string]string) {
	sys := a.sysInfo()
	usable, _ := usableMemory(sys)
	bw := memoryBandwidth(sys)
	cfg := a.config()
	installed := map[string]ModelInfo{}
	for _, m := range a.annotate(a.ollama.Offered()) {
		installed[normModel(m.Name)] = m
	}
	// Who in the network has what (and whether versions match).
	netHas := map[string][]string{}
	netDigests := map[string]map[string]bool{}
	_, _, _, snap := a.node.view(true)
	if snap != nil {
		for _, d := range snap.Devices {
			for _, m := range d.Models {
				k := normModel(m.Name)
				netHas[k] = append(netHas[k], d.Name)
				if netDigests[k] == nil {
					netDigests[k] = map[string]bool{}
				}
				if m.Digest != "" {
					netDigests[k][m.Digest] = true
				}
			}
		}
	}
	out := make([]CatalogItem, len(catalog))
	for i, c := range catalog {
		c = rateCatalogItem(c, usable, bw, runtime.GOOS)
		k := normModel(c.Tag)
		inst, have := installed[k]
		c.Installed = have
		if have && inst.Fits != "" && c.Fit != "unsupported" { // measured beats guessed
			c.Fit, c.NeedGB = inst.Fits, inst.NeedGB
			if s := inst.Speed(); s > 0 {
				c.EstTokS = s
			}
		}
		c.OverLimit = cfg.MaxModelGB > 0 && c.SizeGB > cfg.MaxModelGB
		c.NetDevices = netHas[k]
		if c.NetDevices == nil {
			c.NetDevices = []string{}
		}
		c.NetMixed = len(netDigests[k]) > 1
		out[i] = c
	}
	return out, bestPicks(out)
}

// rateCatalogItem is how a catalog model would do on a computer with usable GB
// for models, bandwidth bw and operating system goos, before what's installed
// there is known: the memory it needs with an 8K context (only what it keeps in
// memory counts, not DiskOnlyGB), whether that fits, and a guess at its speed.
func rateCatalogItem(c CatalogItem, usable, bw float64, goos string) CatalogItem {
	if c.Released == releaseUnknown {
		c.Released = ""
	}
	mem := c.SizeGB - c.DiskOnlyGB
	need8k, fit := memFit(mem, c.KVKB, c.ParamsB, usable)
	c.NeedGB, c.Fit = round1(need8k), fit
	if c.MacOnly && goos != "darwin" || c.NoMac && goos == "darwin" {
		c.Fit = "unsupported"
	}
	active := 1.0
	if c.ActiveB > 0 && c.ParamsB > 0 {
		active = c.ActiveB / c.ParamsB
	}
	if !contains(c.Caps, "embedding") && !contains(c.Caps, "image") {
		c.EstTokS = estTokS(mem, active, bw)
	}
	return c
}

// bestPicks marks the best pick per role among the models that fit comfortably:
// one recommended for it if any fits so, else any; of those the biggest (the
// smallest for "fast"), and of two the same size the newer.
func bestPicks(out []CatalogItem) map[string]string {
	best := map[string]string{}
	for _, role := range roleOrder {
		idx := pickAmong(out, role, true)
		if idx < 0 {
			idx = pickAmong(out, role, false)
		}
		if idx >= 0 {
			out[idx].Best = true
			best[role] = out[idx].Tag
		}
	}
	return best
}

// pickAmong is the index of the best pick for role among the models that fit
// comfortably (only those recommended for it, when recommended), or -1.
func pickAmong(out []CatalogItem, role string, recommended bool) int {
	idx := -1
	for i, c := range out {
		if !contains(c.Roles, role) || c.Fit != "comfortable" || recommended && !contains(c.RecommendedFor, role) {
			continue
		}
		if idx < 0 || betterPick(role, c, out[idx]) {
			idx = i
		}
	}
	return idx
}

// betterPick says whether c is a better pick for role than the one so far.
func betterPick(role string, c, than CatalogItem) bool {
	if c.ParamsB != than.ParamsB {
		if role == "fast" {
			return c.ParamsB < than.ParamsB
		}
		return c.ParamsB > than.ParamsB
	}
	return releasedOn(c.Released) > releasedOn(than.Released)
}

var releaseRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])(-(0[1-9]|[12]\d|3[01]))?$`)

// releasedOn is a release date as the catalog gives it, to compare: the date
// itself ("2026-12-04", or "2026-12" when only the month is known, which comes
// before that month's days), or "" when it isn't known, before every date.
func releasedOn(s string) string {
	if releaseRe.MatchString(s) {
		return s
	}
	return ""
}

// engineBuildsFor rates the engine builds for a computer with usable GB for
// models, on the memory each keeps: its download less the table left on the SSD.
func engineBuildsFor(usable float64) []EngineBuild {
	out := make([]EngineBuild, len(engineBuilds))
	for i, b := range engineBuilds {
		if b.Released == releaseUnknown {
			b.Released = ""
		}
		mem := b.SizeGB - b.DiskOnlyGB
		need, fit := memFit(mem, b.KVKB, b.ParamsB, usable)
		b.MemGB, b.NeedGB, b.Fit = round1(mem), round1(need), fit
		out[i] = b
	}
	return out
}

// kvGuessBytes is a rough KV cache size per token of context for a model
// whose architecture we don't know: about 128 KB for an 8B model, growing
// slower than the parameter count (bigger models mostly add width, and
// grouped-query attention keeps the cache small).
func kvGuessBytes(paramsB float64) float64 {
	if paramsB <= 0 {
		paramsB = 8
	}
	return 131072 * math.Pow(paramsB/8, 0.45)
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func catalogItem(tag string) (CatalogItem, bool) {
	for _, c := range catalog {
		if normModel(c.Tag) == normModel(tag) {
			return c, true
		}
	}
	return CatalogItem{}, false
}

// rolesSorted returns roles in display order with friendly names.
func rolesSorted(best map[string]string) []map[string]string {
	var out []map[string]string
	for _, r := range roleOrder {
		out = append(out, map[string]string{"role": r, "name": roleNames[r], "tag": best[r]})
	}
	sort.SliceStable(out, func(i, j int) bool { return false })
	return out
}

func lowerAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strings.ToLower(s)
	}
	return out
}
