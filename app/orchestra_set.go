package main

// The test requests for an orchestrator (orchestrator/ in the repo, whose README says how they're kept) and what a
// plan for one of them has to be like. A program judges both: first the plan, against the catalogue it was written
// from, and then what was made, by the same checks a plan's own pieces have (orchCheckKinds).

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// orchSet is a file of requests.
type orchSet struct {
	Canary   string    `json:"canary"` // marks the file, so that it can be found in what a model was trained on
	Requests []orchAsk `json:"requests"`
}

// orchAsk is one request.
type orchAsk struct {
	ID      string      `json:"id"`
	Group   string      `json:"group"`
	Request string      `json:"request"`
	Files   []string    `json:"files,omitempty"` // the person's files that come with it, in orchestrator/files
	Plan    orchExpect  `json:"plan"`
	Gives   []string    `json:"gives,omitempty"`  // the files the request asks for by name (none: an answer in words)
	Script  string      `json:"script,omitempty"` // a program in orchestrator/checks, run in the folder with the result: it ends well when that's right
	Result  []orchCheck `json:"result"`
}

// orchExpect is what a good plan for a request has. It asks for no more than has to be so: there are many good plans.
type orchExpect struct {
	Alone *bool    `json:"alone,omitempty"` // true: no pieces; false: some; left out: either will do
	Most  int      `json:"most,omitempty"`  // pieces, at most
	Uses  []string `json:"uses,omitempty"`  // marks (orchPiece.marks) that some piece has, each or one of several: "head:songs|app:chimeradaw"
	Never []string `json:"never,omitempty"` // marks that no piece has
	Why   string   `json:"why,omitempty"`
}

// marks are what a piece is, in words an expectation can name: who does it, with what, and what kind of file it gives.
func (x *orchPiece) marks(c *orchCatalogue) (out []string) {
	out = append(out, x.By)
	switch x.By {
	case byJob:
		for _, t := range x.Tools {
			out = append(out, "job:"+t)
		}
		if len(x.Show) > 0 {
			out = append(out, "job:sees")
		}
	case byHead:
		out = append(out, "head:"+x.Head)
	case byTool:
		if c.app(x.Tool) == nil {
			out = append(out, "tool:"+x.Tool)
			if from, _, ok := strings.Cut(x.Tool, "/"); ok {
				out = append(out, "from:"+from)
			}
			break
		}
		do, _ := x.Args["action"].(string)
		out = append(out, "app:"+x.Tool, "app:"+x.Tool+"."+do)
	}
	if x.Tool == "make_assets" {
		if asks, err := x.assets(); err == nil {
			for _, a := range asks {
				out = append(out, "asset:"+a.Kind)
			}
		}
	}
	for _, m := range x.Makes {
		out = append(out, "gives:"+orchGives(m))
	}
	return out
}

// orchGives is a file's kind in a word: picture, 3d, sound, video, page or words.
func orchGives(p string) string {
	switch kind, _, _ := strings.Cut(orchType(p), "/"); {
	case kind == "image":
		return "picture"
	case kind == "model" || fileExt(p) == ".blend":
		return "3d"
	case kind == "audio":
		return "sound"
	case kind == "video":
		return "video"
	case isPageFile(p):
		return "page"
	}
	return "words"
}

// judge says what a plan that can work lacks for this request (nil: it's a good one).
func (e orchExpect) judge(p *orchPlan, c *orchCatalogue) (wrong []string) {
	n := len(p.Pieces)
	switch {
	case e.Alone != nil && *e.Alone && n > 0:
		wrong = append(wrong, fmt.Sprintf("it splits what one model does best alone, into %s", countOf(n, "piece", "pieces")))
	case e.Alone != nil && !*e.Alone && n == 0:
		wrong = append(wrong, "it does alone what needs other tools or computers")
	}
	if e.Most > 0 && n > e.Most {
		wrong = append(wrong, fmt.Sprintf("it has %d pieces, where %d do at most", n, e.Most))
	}
	var marks []string
	for i := range p.Pieces {
		marks = append(marks, p.Pieces[i].marks(c)...)
	}
	has := func(m string) bool { return slices.Contains(marks, m) }
	for _, u := range e.Uses {
		if !slices.ContainsFunc(strings.Split(u, "|"), has) {
			wrong = append(wrong, "no piece is "+strings.ReplaceAll(u, "|", " or "))
		}
	}
	for _, u := range e.Never {
		if has(u) {
			wrong = append(wrong, "a piece is "+u)
		}
	}
	return wrong
}

// readOrchSet reads a file of requests, and says all that's wrong with it.
func readOrchSet(b []byte) (s orchSet, wrong []string) {
	if err := json.Unmarshal(b, &s); err != nil {
		return s, []string{err.Error()}
	}
	seen := map[string]bool{}
	for i := range s.Requests {
		r := &s.Requests[i]
		bad := func(format string, args ...any) { wrong = append(wrong, r.ID+": "+fmt.Sprintf(format, args...)) }
		if r.ID == "" || r.Group == "" || strings.TrimSpace(r.Request) == "" {
			bad("it has no id, group or request")
		}
		if seen[r.ID] {
			bad("two requests have this id")
		}
		seen[r.ID] = true
		if len(r.Result) == 0 {
			bad("nothing checks its result")
		}
		var checks orchWrong
		orchChecksOK(r.ID, r.Result, r.Gives, &checks)
		wrong = append(wrong, checks...)
		for _, g := range r.Gives {
			if !strings.Contains(strings.ToLower(r.Request), strings.ToLower(g)) {
				bad("its checks are of `%s`, and the request doesn't say to call it that", g)
			}
		}
	}
	return s, wrong
}
