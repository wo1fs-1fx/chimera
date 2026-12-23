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
	ParamsB     float64    `json:"params_b"`
	About       string     `json:"about"` // what it's good for
	Licence     string     `json:"licence"`
	LicenceNote string     `json:"licence_note"` // what one that isn't a plain open one asks
	Builds      []bigBuild `json:"builds"`
}

// bigBuild is the model's files for some computers: a smaller build where there's less memory.
type bigBuild struct {
	Build     string        `json:"build"`
	UnderGB   float64       `json:"under_gb"` // for computers with less memory than this
	FromGB    float64       `json:"from_gb"`  // or with this much or more
	Context   int           `json:"context"`  // the longest window it was made for
	KVKB      float64       `json:"kv_kb"`    // what a token of a chat takes of the memory
	Thinking  []string      `json:"thinking"`
	Start     string        `json:"start"` // the level it starts with
	Experts   int           `json:"experts"`
	Uses      int           `json:"uses"`
	AlwaysGB  float64       `json:"always_gb"`
	ExpertsGB float64       `json:"experts_gb"`
	TablesGB  float64       `json:"tables_gb"`
	Files     []bigFileSpec `json:"files"`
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

func (o bigOffer) build(name string) (bigBuild, bool) {
	for _, b := range o.Builds {
		if b.Build == name {
			return b, true
		}
	}
	return bigBuild{}, false
}

func (b bigBuild) size() bigSize {
	return bigSize{Always: b.AlwaysGB, Experts: b.ExpertsGB, Token: b.ExpertsGB * float64(b.Uses) / float64(b.Experts), Of: b.Experts, Use: b.Uses}
}

// bytes is what the build takes on a drive.
func (b bigBuild) bytes() (n int64) {
	for _, f := range b.Files {
		n += f.Size
	}
	return n
}

func (b bigBuild) sees() bool {
	for _, f := range b.Files {
		if f.Role == "projector" {
			return true
		}
	}
	return false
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
