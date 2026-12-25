package main

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
)

// The big models Chimera offers with one click (bigmodels.json, made into the cards of Models → Browse by
// bigmodels_view.go). Every file is pinned: its page on Hugging Face at one commit, its size and its SHA-256.
// To offer another build, change the list; a test reads it line by line, and another asks Hugging Face for
// every file (CHIMERA_TEST_NET=1).

//go:embed bigmodels.json
var bigModelsJSON []byte

// bigOffer is one model of the list.
type bigOffer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Released string `json:"released"`
	// Same are pieces of a name, small letters and figures only, by which an engine the person set up
	// themselves is known as the same model.
	Same        []string   `json:"same"`
	About       string     `json:"about"` // what it's good for
	Licence     string     `json:"licence"`
	LicenceNote string     `json:"licence_note"` // what one that isn't a plain open one asks
	Builds      []bigBuild `json:"builds"`
}

// bigBuild is the model's files for some computers: a smaller build where there's less memory.
type bigBuild struct {
	Build   string  `json:"build"`
	UnderGB float64 `json:"under_gb"` // for computers with less memory than this
	FromGB  float64 `json:"from_gb"`  // or with this much or more
	bigTraits
	Files []bigFileSpec `json:"files"`
}

// bigTraits is what running a model goes by. A model that's here keeps its own (bigModel): the list may have
// another build of it by then.
type bigTraits struct {
	ParamsB   float64  `json:"params_b,omitempty"`
	Context   int      `json:"context,omitempty"` // the longest window it was made for
	Stretch   int      `json:"stretch,omitempty"` // and one past that which we saw it read well in, its sense of place stretched (engine_stretch.go)
	KVKB      float64  `json:"kv_kb,omitempty"`   // what a token of a chat takes of the memory (0: nobody measured it)
	Thinking  []string `json:"thinking,omitempty"`
	Start     string   `json:"start,omitempty"` // the level it starts with
	Off       string   `json:"off,omitempty"`   // the reasoning_effort that means no thinking (EngineSpec.ThinkingOff)
	Experts   int      `json:"experts,omitempty"`
	Uses      int      `json:"uses,omitempty"`
	AlwaysGB  float64  `json:"always_gb"`
	ExpertsGB float64  `json:"experts_gb"`
	TablesGB  float64  `json:"tables_gb,omitempty"`
	TokenGB   float64  `json:"token_gb,omitempty"` // what a token uses of the experts, where their number isn't known
}

// bigFileSpec is one file of a build. Role is model (its parts, the first one first), table (a lookup table,
// saved under the name of the part it stands for, where InferSSD looks for it), projector (its eyes) or draft
// (the small model that writes ahead, found by its name beside the others).
type bigFileSpec struct {
	Repo   string `json:"repo"`
	Rev    string `json:"rev"`
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Role   string `json:"role"`
	SaveAs string `json:"save_as"`
}

// url is where the file is fetched from.
func (f bigFileSpec) url() string {
	parts := strings.Split(f.Path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return hfBase + "/" + f.Repo + "/resolve/" + f.Rev + "/" + strings.Join(parts, "/")
}

var bigOffers = sync.OnceValue(func() []bigOffer {
	var out []bigOffer
	if err := json.Unmarshal(bigModelsJSON, &out); err != nil {
		panic("bigmodels.json: " + err.Error()) // a test reads it
	}
	return out
})

func bigOfferOf(id string) (bigOffer, bool) {
	for _, o := range bigOffers() {
		if o.ID == id {
			return o, true
		}
	}
	return bigOffer{}, false
}

// buildFor is the build for a computer with that much memory (its first one while that isn't known).
func (o bigOffer) buildFor(ramGB float64) bigBuild {
	for _, b := range o.Builds {
		if (b.UnderGB == 0 || ramGB < b.UnderGB) && ramGB >= b.FromGB {
			return b
		}
	}
	return o.Builds[0]
}

func (t bigTraits) size() bigSize {
	s := bigSize{Always: t.AlwaysGB, Experts: t.ExpertsGB, Token: t.TokenGB, Of: t.Experts, Use: t.Uses}
	if t.Experts > 0 {
		s.Token = t.ExpertsGB * float64(t.Uses) / float64(t.Experts)
	}
	return s
}

// bytes is what the build takes on a drive.
func (b bigBuild) bytes() (n int64) {
	for _, f := range b.Files {
		n += f.Size
	}
	return n
}

// lettersOf is a name in small letters and figures only, by which two of them are held against each other:
// "Qwen3.8-Flash-Next-IQ4_XS" has "qwen38flashnext" in it.
func lettersOf(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			return r
		}
		return -1
	}, s)
}
