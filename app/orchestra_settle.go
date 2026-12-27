package main

// What Chimera puts right in an orchestrator's plan by itself, because only one thing can be meant. The first plans that a real
// model wrote (Dec 27 2026, the 50 test requests) were good ones, and most were sent back all the same: for a file's name that
// only the tool decides, for a Head called the way a tool is, for a tool that a job can't have and doesn't need. Each new try
// takes up to a minute, and has slips of its own. What needs a thought goes back as before (orchestra_plan.go).

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
)

// settle puts all of it right, piece by piece, before the plan is checked.
func (c *orchCatalogue) settle(p *orchPlan, given []string) {
	for i := range p.Pieces {
		x := &p.Pieces[i]
		if x.ID = strings.TrimSpace(x.ID); x.ID == "" {
			x.ID = fmt.Sprintf("p%d", i+1)
		}
		c.settlePiece(x)
	}
	c.settleNames(p)
	c.settleWords(p)
	for i := range p.Pieces {
		settleChecks(&p.Pieces[i])
	}
	c.settleBuild(p, given)
}

// orchNamed are the names of files in a request.
var orchNamed = regexp.MustCompile(`[\p{L}\p{N}_][\p{L}\p{N}_./-]*\.[A-Za-z][A-Za-z0-9]{0,4}\b`)

// settleBuild has a build that's checked and doesn't say what it makes make the files that the request names, of the kinds the
// checks are for: those that nobody else makes and that aren't there yet, or, with none of those, the person's own.
func (c *orchCatalogue) settleBuild(p *orchPlan, given []string) {
	if p.Build == nil {
		return
	}
	// A check that names no file, and is for none that the build makes, is of what the pieces made.
	var checks orchChecks
	for _, k := range p.Build.Checks {
		i := slices.IndexFunc(orchCheckKinds, func(o orchCheckKind) bool { return strings.EqualFold(o.kind, k.Kind) })
		if i < 0 || orchCheckKinds[i].files == nil || k.File != "" || orchCheckFile(orchCheckKinds[i].files, p.Build.Makes) != "" {
			checks = append(checks, k)
			continue
		}
		n := len(checks)
		for _, x := range p.Pieces {
			for _, m := range x.Makes {
				if slices.Contains(orchCheckKinds[i].files, fileExt(m)) {
					one := k
					one.File = m
					checks = append(checks, one)
				}
			}
		}
		if len(checks) == n {
			checks = append(checks, k)
		}
	}
	p.Build.Checks = checks
	if len(p.Build.Makes) > 0 {
		return
	}
	var fits []string // the endings of what's checked
	for _, k := range p.Build.Checks {
		if i := slices.IndexFunc(orchCheckKinds, func(o orchCheckKind) bool { return strings.EqualFold(o.kind, k.Kind) }); i >= 0 && k.File == "" && k.Kind != "look" {
			fits = append(fits, orchCheckKinds[i].files...)
		}
	}
	var fresh, theirs orchList
	for _, f := range orchNamed.FindAllString(c.asked, -1) {
		made := slices.ContainsFunc(p.Pieces, func(x orchPiece) bool { return hasFold(x.Makes, f) })
		switch {
		case !slices.Contains(fits, fileExt(f)) || made || hasFold(fresh, f) || hasFold(theirs, f):
		case hasFold(given, f):
			theirs = append(theirs, f)
		default:
			fresh = append(fresh, f)
		}
	}
	if p.Build.Makes = fresh; len(fresh) == 0 {
		p.Build.Makes = theirs
	}
}

// orchOnlyLook are the tools that make nothing.
var orchOnlyLook = []string{"list_files", "read_file", "search_files", "look_at", "check_page", "check_site", "web_search", "read_url", "look_up"}

// settleWords has what one piece says in words go to those that want it. Models have a tool that only answers save its answer
// in a file: a piece that uses that file waits for the answer instead, which goes along with its prompt, and one that nobody
// uses is written by the build, for somebody wants it. And a job that waits for a piece which writes files is given them.
func (c *orchCatalogue) settleWords(p *orchPlan) {
	for i := range p.Pieces {
		x := &p.Pieces[i]
		if !c.onlyWords(x) {
			continue
		}
		for _, m := range x.Makes {
			used := false
			for j := range p.Pieces {
				if y := &p.Pieces[j]; hasFold(y.Uses, m) {
					used = true
					same := func(f string) bool { return strings.EqualFold(f, m) }
					y.Uses, y.Show = slices.DeleteFunc(y.Uses, same), slices.DeleteFunc(y.Show, same)
					if !hasFold(y.DependsOn, x.ID) {
						y.DependsOn = append(y.DependsOn, x.ID)
					}
				}
			}
			if !used {
				if p.Build == nil {
					p.Build = &orchBuild{}
				}
				if !hasFold(p.Build.Makes, m) {
					p.Build.Makes = append(p.Build.Makes, m)
				}
			}
		}
		x.Makes = nil
		x.Checks = slices.DeleteFunc(x.Checks, func(k orchCheck) bool { // of a file there won't be
			i := slices.IndexFunc(orchCheckKinds, func(o orchCheckKind) bool { return strings.EqualFold(o.kind, k.Kind) })
			return i >= 0 && orchCheckKinds[i].files != nil
		})
		for j := range x.Checks {
			x.Checks[j].File = ""
		}
	}
	for i := range p.Pieces {
		x := &p.Pieces[i]
		if x.By != byJob {
			continue
		}
		for _, id := range x.DependsOn {
			for _, y := range p.Pieces {
				if !strings.EqualFold(y.ID, strings.TrimSpace(id)) || y.ID == x.ID || slices.ContainsFunc(y.Makes, func(m string) bool { return hasFold(x.Uses, m) }) {
					continue
				}
				for _, m := range y.Makes {
					switch {
					case isShownPicture(fileExt(m)):
						if slices.Contains(x.Tools, "look_at") { // else it may only be waiting for it
							x.Uses, x.Show = append(x.Uses, m), append(x.Show, m)
						}
					case jobWritesWords(m) == nil:
						x.Uses = append(x.Uses, m)
					}
				}
			}
		}
	}
}

// onlyWords says whether a piece is a call that gives nothing but words.
func (c *orchCatalogue) onlyWords(x *orchPiece) bool {
	if x.By != byTool {
		return false
	}
	if slices.Contains(orchOnlyLook, x.Tool) {
		return true
	}
	a := c.app(x.Tool)
	if a == nil {
		return false
	}
	act := a.action(x)
	return act != nil && act.New == "" && !slices.ContainsFunc(a.Params, func(p appParam) bool { return p.Type == "new_file" && act.takes(p.Name) })
}

// settleBy has a piece done by what it names: a Head that's called like a tool is a Head, with its prompt and its options where
// those go.
func (c *orchCatalogue) settleBy(x *orchPiece) {
	if _, tool := c.tool(x.Tool); x.By == byTool && !tool && c.head(x.Tool) != nil {
		x.By, x.Head, x.Tool = byHead, x.Tool, ""
		if x.Options == nil {
			x.Options = orchArgs{}
		}
		for k, v := range x.Args {
			x.Options[k] = v
		}
		x.Args = nil
	}
	if x.By == byHead && x.Head == "" && x.Tool == "" && x.Prompt != "" && !slices.ContainsFunc(x.Makes, func(m string) bool { return jobWritesWords(m) != nil }) {
		x.By = byJob // it's told what to write, and no Head is named
	}
	if x.By == byHead { // what a tool has in args a Head has in options, and some put the one into the other
		for _, from := range []orchArgs{x.Args, orchArgsIn(x.Args["options"]), orchArgsIn(x.Options["options"])} {
			for k, v := range from {
				if k == "options" {
					continue
				}
				if x.Options == nil {
					x.Options = orchArgs{}
				}
				if _, there := x.Options[k]; !there {
					x.Options[k] = v
				}
			}
		}
		x.Args = nil
		delete(x.Options, "options")
	}
	if x.By != byJob { // only a job has them
		x.Tools, x.Model = nil, ""
	}
	if s := strings.TrimSpace(x.Action); s != "" && x.By == byTool && c.app(x.Tool) != nil && x.Args["action"] == nil {
		if x.Args == nil {
			x.Args = orchArgs{}
		}
		x.Args["action"] = s
	}
	x.Action = ""
	switch x.By {
	case byJob:
		// What's no picture isn't shown: its words go along with the job.
		x.Show = slices.DeleteFunc(x.Show, func(f string) bool {
			if ext := fileExt(f); isShownPicture(ext) || ext == ".pdf" || isPageFile(f) {
				return false
			}
			if !hasFold(x.Uses, f) {
				x.Uses = append(x.Uses, f)
			}
			return true
		})
		// A model that isn't on the computer it's asked of goes where it is.
		if at, has := c.lends(x.Computer, x.Model); at && !has {
			if _, has = c.lends("", x.Model); has {
				x.Computer = ""
			}
		}
	case byTool:
		c.settleEndings(x)
		if !strings.Contains(x.Tool, "/") {
			x.Computer = "" // its tools are this computer's
		}
		if slices.Contains(orchOnlyLook, x.Tool) { // the file it looks at is none it makes
			for _, v := range x.Args {
				for _, w := range orchWordsIn(v) {
					x.Makes = slices.DeleteFunc(x.Makes, func(m string) bool { return strings.EqualFold(m, w) })
				}
			}
		}
	case byHead:
		h := c.head(x.Head)
		for k, v := range x.Options {
			s, words := v.(string)
			if h == nil || !words || h.option(k) {
				continue
			}
			switch strings.ToLower(k) {
			case "prompt", "text", "description":
				if x.Prompt == "" {
					x.Prompt = s
				}
			case "file", "image", "picture", "input":
				if s != "" && !hasFold(x.Uses, s) {
					x.Uses = append(x.Uses, s)
				}
			case "computer":
				if x.Computer == "" {
					x.Computer = s
				}
			case "name", "title", "id": // what the plan calls it, which no Head has a use for
			default:
				continue
			}
			delete(x.Options, k)
		}
	}
}

// lends says whether a computer of that name ("": any) takes jobs, and whether one of those has the model.
func (c *orchCatalogue) lends(name, model string) (at, has bool) {
	if model = strings.TrimSpace(model); model == "" {
		return false, false
	}
	name = strings.TrimSpace(name)
	for _, d := range c.Lending {
		if name == "" || strings.EqualFold(d.Name, name) || d.ID == name {
			at = true
			has = has || slices.ContainsFunc(d.Models, func(m ModelInfo) bool { return strings.EqualFold(m.Name, model) })
		}
	}
	return at, has
}

// buildOK says what a build can't make by itself: a model, a song or a film comes from a tool made for it.
func (c *orchCatalogue) buildOK(p *orchPlan, wrong *orchWrong) {
	for _, m := range p.Build.Makes {
		kind := orchGives(m)
		if kind != "3d" && kind != "video" && fileExt(m) != ".mp3" {
			continue
		}
		if slices.ContainsFunc(p.Pieces, func(x orchPiece) bool {
			return slices.ContainsFunc(x.Makes, func(f string) bool { return orchGives(f) == kind })
		}) {
			continue // it may go on from that one
		}
		var who []string
		for _, h := range c.Heads {
			if slices.ContainsFunc(h.Produces, func(t string) bool { return mimeBase(t) == orchType(m) }) {
				who = append(who, h.ID)
			}
		}
		if kind == "3d" && slices.Contains(c.Assets, kindObject) {
			who = append(who, "make_assets")
		}
		if len(who) > 0 {
			wrong.add("build", "makes `%s`, and a build only writes words, pages and scripts: have a piece make it, by %s", m, strings.Join(who, " or "))
		}
	}
}

// orchArgsIn is an argument that holds arguments (nil: it doesn't).
func orchArgsIn(v any) orchArgs {
	m, _ := v.(map[string]any)
	return m
}

// settleEndings gives a new file of an app's the ending that this kind of file has, when it has none.
func (c *orchCatalogue) settleEndings(x *orchPiece) {
	a := c.app(x.Tool)
	if a == nil {
		return
	}
	for _, p := range a.Params {
		s, words := x.Args[p.Name].(string)
		if p.Type != "new_file" || len(p.Ends) == 0 || !words || s == "" || path.Ext(s) != "" {
			continue
		}
		is := s + "." + p.Ends[0]
		for _, m := range x.Makes { // as the plan calls it, if it does
			if strings.EqualFold(strings.TrimSuffix(m, path.Ext(m)), s) && slices.Contains(p.Ends, strings.TrimPrefix(fileExt(m), ".")) {
				is = m
			}
		}
		x.Args[p.Name] = is
	}
}

// option says whether a Head has an option of that name.
func (h *orchHead) option(name string) bool {
	var o optionSchema
	if json.Unmarshal(h.Options, &o) != nil {
		return false
	}
	_, ok := o.Properties[name]
	return ok
}

// settleChecks gives a piece the one check that goes without saying, where it has none: that a picture is one, that a model
// loads. How words have to be is for the plan to say.
func settleChecks(x *orchPiece) {
	if orchCheckNames(x.Makes) == "" {
		x.Checks = nil // there's no check for files like these
	}
	if len(x.Checks) > 0 {
		return
	}
	if len(x.Makes) == 0 && (x.By == byTool || x.By == byJob) { // it answers in words, which the one that leads reads itself
		x.Checks = orchChecks{{Kind: "length", Min: 1}}
		return
	}
	var checks orchChecks
	for _, m := range x.Makes {
		i := slices.IndexFunc(orchCheckKinds, func(k orchCheckKind) bool {
			return k.needs == "" && k.kind != "runs" && slices.Contains(k.files, fileExt(m))
		})
		if i < 0 {
			return
		}
		checks = append(checks, orchCheck{Kind: orchCheckKinds[i].kind, File: m})
	}
	x.Checks = checks
}

// settleNames gives files the names their makers give them, everywhere in the plan: nobody but make_assets knows that it saves
// a picture as a .jpg, and a character in characters/. One that the person asked for by its name keeps it: how it comes to be
// is for the plan to say.
func (c *orchCatalogue) settleNames(p *orchPlan) {
	for i := range p.Pieces {
		for _, n := range c.namesFor(&p.Pieces[i]) {
			if !strings.Contains(strings.ToLower(c.asked), strings.ToLower(path.Base(n[0]))) {
				p.rename(n[0], n[1])
			}
		}
	}
}

// namesFor are the files of a piece that will be called something else, each with what it will be called.
func (c *orchCatalogue) namesFor(x *orchPiece) (out [][2]string) {
	switch {
	case x.By == byTool && x.Tool == "make_assets":
		asks, err := x.assets()
		if err != nil {
			return nil
		}
		var free, left []string // what it makes and the plan doesn't name, and the other way round
		for _, a := range asks {
			if at := assetPath(a); !hasFold(x.Makes, at) {
				free = append(free, at)
			}
		}
		for _, m := range x.Makes {
			if !slices.ContainsFunc(asks, func(a assetAsk) bool { return strings.EqualFold(assetPath(a), m) }) {
				left = append(left, m)
			}
		}
		for _, m := range left {
			// (Of the same kind: a picture that's called like the character that would be made is another thing, and a thought.)
			same := func(at string) bool {
				return strings.EqualFold(orchStem(at), orchStem(m)) && orchGives(at) == orchGives(m)
			}
			if i := slices.IndexFunc(free, same); i >= 0 {
				out = append(out, [2]string{m, free[i]})
				free = slices.Delete(free, i, i+1)
			}
		}
		if len(left) == len(out)+1 && len(free) == 1 { // the one that's left can only be the one that's left
			i := slices.IndexFunc(left, func(m string) bool {
				return !slices.ContainsFunc(out, func(n [2]string) bool { return n[0] == m })
			})
			if orchGives(left[i]) == orchGives(free[0]) {
				out = append(out, [2]string{left[i], free[0]})
			}
		}
	case x.By == byHead && len(x.Makes) == 1:
		h, m := c.head(x.Head), x.Makes[0]
		if h == nil || acceptsType(h.Produces, orchType(m)) {
			return nil
		}
		kind, _, _ := strings.Cut(orchType(m), "/")
		for _, t := range h.Produces {
			if ext := orchEnding(t); ext != "" && strings.HasPrefix(t, kind+"/") {
				return [][2]string{{m, strings.TrimSuffix(m, path.Ext(m)) + ext}}
			}
		}
	}
	return out
}

// orchStem is a file's name without its folder and its ending.
func orchStem(p string) string { return strings.TrimSuffix(path.Base(p), path.Ext(p)) }

// orchEnding is what the files of a type end in, for the types that Heads give ("": they may be anything).
func orchEnding(mime string) string {
	return map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "model/gltf-binary": ".glb", "audio/mpeg": ".mp3", "audio/wav": ".wav",
		"video/mp4": ".mp4"}[mimeBase(mime)]
}

// rename has the plan call a file something else, wherever it's spoken of.
func (p *orchPlan) rename(was, is string) {
	if was == is {
		return
	}
	p.settled = true
	names := func(l orchList) {
		for i := range l {
			if strings.EqualFold(l[i], was) {
				l[i] = is
			}
		}
	}
	words := func(s string) string {
		s = replaceWord(s, was, is)
		if a, b := path.Base(was), path.Base(is); a != b {
			s = replaceWord(s, a, b)
		}
		return s
	}
	checks := func(l orchChecks) {
		for i := range l {
			if strings.EqualFold(l[i].File, was) {
				l[i].File = is
			}
			for _, w := range []orchList{l[i].Words, l[i].Steps, l[i].Args} {
				for j := range w {
					w[j] = words(w[j])
				}
			}
			l[i].Ask = words(l[i].Ask)
		}
	}
	for i := range p.Pieces {
		x := &p.Pieces[i]
		names(x.Makes)
		names(x.Uses)
		names(x.Show)
		checks(x.Checks)
		x.Prompt = words(x.Prompt)
		for k, v := range x.Args {
			if s, ok := v.(string); ok && x.Tool != "make_assets" {
				x.Args[k] = words(s)
			}
		}
	}
	if p.Build != nil {
		names(p.Build.Makes)
		checks(p.Build.Checks)
	}
}
