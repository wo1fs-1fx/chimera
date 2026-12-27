package main

// An orchestrator's plan (Dec 26 2026, the user's ask): a request as pieces, each with what it makes, who does it, with
// which tools, the prompt it gets, what it takes from other pieces, and how a program can tell that it came out right.
// A long task's steps (hydra.go) have a title and instructions alone, and those stay as they are.
//
// A piece is done in one of three ways, by what Chimera has already:
//   - job:  a model on another computer (start_jobs' jobs, engine_tools_jobs.go), with a few tools (job_hands.go)
//   - head: a Head, on a computer that has it
//   - tool: one call to a tool of this computer, make_assets and the person's apps among them, or to one of another
//     program's, where that's open ("blender/list_objects", orchestra_outside.go)
//
// The orchestrator then builds the result here from what came back, or does all of it itself ("alone").
//
// Nothing starts before the whole plan is checked against the catalogue it was written from (orchestra_catalogue.go).
// What's wrong is told in words the model can act on, all of it at once. What can mean only one thing is put right and
// not told: a piece that takes another's file waits for it, whether or not the plan says so.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path"
	"regexp"
	"slices"
	"strings"
)

const (
	orchPiecesMost = 12 // more is no plan but a list of everything
	byJob          = "job"
	byHead         = "head"
	byTool         = "tool"
)

// orchPlan is a plan as the model writes it, in JSON.
type orchPlan struct {
	Title  string      `json:"title"`
	Alone  flexBool    `json:"alone,omitempty"` // it needs no pieces: the orchestrator does it itself
	Why    string      `json:"why,omitempty"`
	Pieces []orchPiece `json:"pieces,omitempty"`
	Build  *orchBuild  `json:"build,omitempty"` // what's made of the pieces here (nil: they are the result)

	as      string // the object it was read from, in the model's own words
	settled bool   // Chimera put something right in it (orchestra_settle.go), so it isn't quite that any more
}

// orchPiece is one part of the work. Its fields stand in the order a plan has them (orchPlan.text): who does it, what it
// takes, what it's told, what it makes, and how to tell that it's right.
type orchPiece struct {
	ID        string     `json:"id"`
	Title     string     `json:"title,omitempty"`
	By        string     `json:"by"` // job, head or tool
	Head      string     `json:"head,omitempty"`
	Tool      string     `json:"tool,omitempty"`
	Computer  string     `json:"computer,omitempty"`
	Model     string     `json:"model,omitempty"`
	Tools     orchList   `json:"tools,omitempty"` // what a job's model may use
	Uses      orchList   `json:"uses,omitempty"`  // files it takes: the person's, or other pieces'
	Show      orchList   `json:"show,omitempty"`  // a job's: those of them its model has to see, not only read
	DependsOn orchList   `json:"depends_on,omitempty"`
	Args      orchArgs   `json:"args,omitempty"`    // the tool's
	Options   orchArgs   `json:"options,omitempty"` // a Head's
	Prompt    string     `json:"prompt,omitempty"`  // a job's or a Head's, whole: it's all they know
	Makes     orchList   `json:"makes,omitempty"`   // the files it gives, by their paths in the chat's folder (none: it answers in words)
	Checks    orchChecks `json:"checks,omitempty"`
	Action    string     `json:"action,omitempty"` // an app's, which belongs among args: settleBy puts it there
}

// orchBuild is what the orchestrator makes itself at the end.
type orchBuild struct {
	Makes  orchList   `json:"makes,omitempty"`
	Checks orchChecks `json:"checks,omitempty"`
}

// orchCheck is one thing a program can find out about what was made. The test requests' checks are the same.
type orchCheck struct {
	Kind  string    `json:"kind"`            // one of orchCheckKinds
	File  string    `json:"file,omitempty"`  // which file ("": the only one, or the first the check fits)
	Steps orchList  `json:"steps,omitempty"` // page: what's done with it, as check_page's steps
	Args  orchList  `json:"args,omitempty"`  // runs: what the script is given
	Words orchList  `json:"words,omitempty"` // what has to be in it, or not
	Min   flexFloat `json:"min,omitempty"`
	Max   flexFloat `json:"max,omitempty"`
	Ask   string    `json:"ask,omitempty"` // look: a yes or no question to a model that sees
}

type orchCheckKind struct {
	kind, does string
	files      []string
	needs      string
	like       string // how one is written, where that isn't plain
}

// orchCheckKinds are the checks there are: what each finds out, the files it's for (nil: words of any kind), and what
// it can't do without.
var orchCheckKinds = []orchCheckKind{
	{"page", "opens without an error, each of steps works, and what its read steps give has words in it", []string{".html", ".htm"}, "",
		`{"kind": "page", "steps": ["type 12 into #eggs", "click #go", "press ArrowUp 2", "read document.querySelector('#sum').textContent"], "words": ["144"]}`},
	{"runs", "runs to its end, with args, and prints words", []string{".py"}, "", `{"kind": "runs", "args": ["2026-01-15"], "words": ["Thursday"]}`},
	{"has", "has all of words in it", nil, "words", ""},
	{"lacks", "has none of words in it", nil, "words", ""},
	{"length", "is min to max words long", nil, "size", `{"kind": "length", "min": 250, "max": 400}`},
	{"links", "names min different links or more", nil, "min", ""},
	{"json", "is whole JSON, with words among its keys", []string{".json"}, "", ""},
	{"rows", "is a table of min to max rows, with words as columns", []string{".csv", ".tsv"}, "", ""},
	{"picture", "is a picture, min pixels wide or more", []string{".png", ".jpg", ".jpeg", ".webp"}, "", ""},
	{"model", "is a 3D model that loads", []string{".glb", ".obj", ".stl", ".ply"}, "", ""},
	{"sound", "can be played, for min to max seconds", []string{".wav", ".mp3", ".m4a", ".flac", ".ogg", ".aiff"}, "", ""},
	{"look", "a model that sees says yes to ask", []string{".html", ".htm", ".png", ".jpg", ".jpeg", ".webp", ".glb", ".pdf"}, "ask",
		`{"kind": "look", "ask": "Does the picture show a red boat?"}`},
}

// orchList is a list of words, or the one there is. (flexStrings cuts one with spaces in it into several.)
type orchList []string

func (l *orchList) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil { // null too
		*l = nil
		if one = strings.TrimSpace(one); one != "" {
			*l = orchList{one}
		}
		return nil
	}
	return (*flexStrings)(l).UnmarshalJSON(b)
}

// orchChecks is a list of checks, or the one there is.
type orchChecks []orchCheck

func (l *orchChecks) UnmarshalJSON(b []byte) error {
	var one orchCheck
	if json.Unmarshal(b, &one) == nil && one.Kind != "" {
		*l = orchChecks{one}
		return nil
	}
	var list []orchCheck
	err := json.Unmarshal(b, &list)
	*l = list
	return err
}

// orchArgs are a call's arguments, also as models write them now and then: as a string of JSON.
type orchArgs map[string]any

func (a *orchArgs) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		if s = strings.TrimSpace(s); s == "" {
			return nil
		}
		b = []byte(s)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		return errors.New("arguments have to be an object, like {\"path\": \"notes.md\"}")
	}
	*a = m
	return nil
}

// readOrchPlan reads the plan in a model's reply: the last whole one, for models think better of a first one.
func readOrchPlan(reply string) (orchPlan, error) { return orchPlanIn(reply, false) }

// orchPlanIn is readOrchPlan, of a reply that may have been cut off: then nothing is read that doesn't end by itself.
func orchPlanIn(reply string, cut bool) (orchPlan, error) {
	if _, after, ok := strings.Cut(reply, thinkEnd); ok {
		reply = after
	}
	why := errors.New("there's no plan in that: answer with one JSON object, whole")
	for _, o := range slices.Backward(orchObjects(reply, cut)) {
		var p orchPlan
		var has map[string]json.RawMessage
		if json.Unmarshal([]byte(o), &has) != nil {
			continue
		}
		if err := json.Unmarshal([]byte(o), &p); err != nil && (has["pieces"] != nil || has["alone"] != nil || has["build"] != nil) {
			return orchPlan{}, fmt.Errorf("the plan can't be read: %v", err)
		} else if err == nil && (bool(p.Alone) || p.Pieces != nil || p.Build != nil) {
			p.as = o
			return p, nil
		}
		why = errors.New(`the plan has neither pieces nor "alone": true`)
	}
	return orchPlan{}, why
}

// orchObjects are the JSON objects in a model's words, one after another, with the slips mended that models make in long
// ones (Dec 27 2026, the first 50 real plans). cut: the words were cut off, so one that doesn't end is none.
func orchObjects(s string, cut bool) (out []string) {
	for {
		i := strings.IndexByte(s, '{')
		if i < 0 {
			return out
		}
		o, n := orchObject(s[i:], cut)
		if o != "" {
			out = append(out, o)
		}
		s = s[i+n:]
	}
}

// orchGoesOn is what follows an object that was closed too early: a comma, and one more of its keys.
var orchGoesOn = regexp.MustCompile(`^\s*,\s*"(?:[^"\\]|\\.)*"\s*:`)

// orchObject reads the object that s begins with ("" when it isn't one), and how much of s it takes. Mended are: a bracket too
// many, one too few, a comma before a bracket, and line breaks and odd escapes in what's quoted.
func orchObject(s string, cut bool) (string, int) {
	var out, open []byte
	quoted := false
	shut := func(from int) { // the brackets that are open from there on
		if t := bytes.TrimRight(out, " \t\r\n"); bytes.HasSuffix(t, []byte(",")) {
			out = t[:len(t)-1]
		}
		for ; len(open) > from; open = open[:len(open)-1] {
			out = append(out, map[byte]byte{'{': '}', '[': ']'}[open[len(open)-1]])
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quoted && c == '\\' && i+1 < len(s):
			if i++; strings.IndexByte(`"\/bfnrtu`, s[i]) < 0 {
				out = append(out, '\\')
			}
			out = append(out, '\\', s[i])
			continue
		case quoted && c < ' ':
			out = append(out, map[byte]string{'\n': `\n`, '\t': `\t`}[c]...)
			continue
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			open = append(open, c)
		case c == '}' || c == ']':
			at := bytes.LastIndexByte(open, map[byte]byte{'}': '{', ']': '['}[c])
			if at < 0 || c == '}' && (at == 0 || open[at-1] == '[') && orchGoesOn.MatchString(s[i+1:]) {
				continue // one too many
			}
			if shut(at); at == 0 {
				return string(out), i + 1
			}
			continue
		}
		out = append(out, c)
	}
	if cut || quoted {
		return "", len(s)
	}
	shut(0)
	return string(out), len(s)
}

// text is a plan as the rules' example has it (orchExample), a piece to a line: the one way it's written in what a model
// learns from. Of what Chimera filled in, it leaves out what the rules say goes without saying: that a piece waits for
// whoever makes its files, and which file a check is of where there's one.
func (p *orchPlan) text() string {
	bare := func(checks orchChecks, makes orchList) orchChecks {
		checks = slices.Clone(checks)
		for i := range checks {
			if len(makes) == 1 && strings.EqualFold(checks[i].File, makes[0]) {
				checks[i].File = ""
			}
		}
		return checks
	}
	var b strings.Builder
	b.WriteString(`{"title": ` + spacedJSON(p.Title))
	if len(p.Pieces) == 0 {
		b.WriteString(`, "alone": true`)
	}
	if p.Why != "" {
		b.WriteString(`, "why": ` + spacedJSON(p.Why))
	}
	makes := map[string]string{}
	for _, x := range p.Pieces {
		for _, m := range x.Makes {
			makes[strings.ToLower(m)] = x.ID
		}
	}
	for i, x := range p.Pieces {
		b.WriteString(map[bool]string{true: `, "pieces": [`, false: ","}[i == 0] + "\n ")
		x.DependsOn = slices.DeleteFunc(slices.Clone(x.DependsOn), func(id string) bool {
			return slices.ContainsFunc(x.Uses, func(u string) bool { return makes[strings.ToLower(u)] == id })
		})
		x.Checks = bare(x.Checks, x.Makes)
		b.WriteString(spacedJSON(x))
	}
	if len(p.Pieces) > 0 {
		b.WriteByte(']')
	}
	if p.Build != nil {
		b.WriteString(map[bool]string{true: ",\n ", false: ", "}[len(p.Pieces) > 0] + `"build": ` + spacedJSON(orchBuild{Makes: p.Build.Makes, Checks: bare(p.Build.Checks, p.Build.Makes)}))
	}
	return b.String() + "}"
}

// spacedJSON is JSON on one line, with a space after each comma and colon, as it's written by hand.
func spacedJSON(v any) string {
	var raw, b bytes.Buffer
	enc := json.NewEncoder(&raw)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "null"
	}
	in, escaped := false, false
	for _, c := range bytes.TrimSpace(raw.Bytes()) {
		b.WriteByte(c)
		switch {
		case escaped:
			escaped = false
		case in && c == '\\':
			escaped = true
		case c == '"':
			in = !in
		case !in && (c == ',' || c == ':'):
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// orchWrong is what's wrong with a plan, each with the piece it's about.
type orchWrong []string

func (w *orchWrong) add(where, format string, args ...any) {
	*w = append(*w, fmt.Sprintf("%q: ", where)+fmt.Sprintf(format, args...))
}

// words is that for the model that wrote the plan ("": it's right).
func (w orchWrong) words() string {
	if len(w) == 0 {
		return ""
	}
	return "Nothing was started, for the plan can't work yet:\n- " + strings.Join(w, "\n- ") + "\nAnswer with the whole plan again, with that put right."
}

// check says all that keeps a plan from working with what there is, before any of it runs. given are the person's own
// files, by their paths in the chat's folder, and own those this chat's replies made before, which may be made anew. It
// fills in what can mean only one thing.
func (c *orchCatalogue) check(p *orchPlan, given []string, own ...string) (wrong orchWrong) {
	was := p.text()
	c.settle(p, given)
	p.settled = p.settled || p.text() != was
	switch {
	case bool(p.Alone) && len(p.Pieces) > 0:
		wrong.add("alone", "it's true, and there are pieces too: leave one of them out")
	case !bool(p.Alone) && len(p.Pieces) == 0:
		wrong.add("pieces", `there are none: name them, or say "alone": true`)
	case len(p.Pieces) > orchPiecesMost:
		wrong.add("pieces", "%d are more than the %d a plan may have: put together what one model can do at once", len(p.Pieces), orchPiecesMost)
	}
	f := orchFiles{from: map[string]string{}, paths: map[string]string{}, own: map[string]bool{}}
	for i, g := range slices.Concat(given, own) {
		low := strings.ToLower(g)
		f.from[low], f.paths[low], f.own[low] = "", g, i >= len(given)
	}
	ids := map[string]string{} // as they're written, by their lower case
	for i := range p.Pieces {
		x := &p.Pieces[i]
		if x.ID = strings.TrimSpace(x.ID); x.ID == "" {
			x.ID = fmt.Sprintf("p%d", i+1)
		}
		if _, twice := ids[strings.ToLower(x.ID)]; twice {
			wrong.add(x.ID, "two pieces have this id")
			continue
		}
		ids[strings.ToLower(x.ID)] = x.ID
		f.madeBy(x.ID, x.Makes, &wrong)
	}
	if p.Build != nil {
		f.madeBy("build", p.Build.Makes, &wrong)
		var there []string // it may check what the pieces made, too, by name
		for _, k := range p.Build.Checks {
			for _, x := range p.Pieces {
				if hasFold(x.Makes, k.File) && !hasFold(p.Build.Makes, k.File) && !hasFold(there, k.File) {
					there = append(there, k.File)
				}
			}
		}
		orchChecksOK("build", p.Build.Checks, slices.Concat(p.Build.Makes, there), &wrong)
		c.buildOK(p, &wrong)
	}
	for i := range p.Pieces {
		x := &p.Pieces[i]
		x.DependsOn = f.waitsFor(x, ids, &wrong)
		c.pieceOK(x, &wrong)
		orchChecksOK(x.ID, x.Checks, x.Makes, &wrong)
		if can := orchCheckNames(x.Makes); len(x.Checks) == 0 && can != "" { // (of a .blend it's only seen that it's there)
			wrong.add(x.ID, "it has no checks: say how a program can tell that it's right (%s)", can)
		}
	}
	if circle := orchCircle(p.Pieces); len(circle) > 0 {
		wrong.add(circle[0], "it waits for itself: %s", strings.Join(circle, " needs "))
	}
	return wrong
}

// settlePiece fills in what of a piece can mean only one thing: who does it, and the files its call makes and takes.
func (c *orchCatalogue) settlePiece(x *orchPiece) {
	x.By = strings.ToLower(strings.TrimSpace(x.By))
	if x.By == "" {
		switch {
		case x.Head != "":
			x.By = byHead
		case x.Tool != "":
			x.By = byTool
		case x.Prompt != "":
			x.By = byJob
		}
	}
	c.settleBy(x)
	for _, s := range x.Show { // what's shown goes along
		if !hasFold(x.Uses, s) {
			x.Uses = append(x.Uses, s)
		}
	}
	if x.By == byJob {
		for _, u := range x.Uses {
			if isShownPicture(fileExt(u)) && !hasFold(x.Show, u) {
				x.Show = append(x.Show, u)
			}
		}
	}
	if x.By != byTool {
		return
	}
	if x.Tool == "make_assets" && len(x.Makes) == 0 {
		if asks, err := x.assets(); err == nil {
			for _, a := range asks {
				x.Makes = append(x.Makes, assetPath(a))
			}
		}
	}
	if a := c.app(x.Tool); a != nil {
		a.settle(x)
	}
}

// settle notes the files an app's action takes and makes, which stand in its arguments.
func (a *orchApp) settle(x *orchPiece) {
	act := a.action(x)
	if act == nil {
		return
	}
	named := false
	for _, p := range a.Params {
		if !act.takes(p.Name) {
			continue
		}
		if p.Type == "new_file" && x.Args[p.Name] == nil && len(x.Makes) == 1 && x.Args != nil {
			x.Args[p.Name] = x.Makes[0]
		}
		for _, file := range orchWordsIn(x.Args[p.Name]) {
			switch p.Type {
			case "file", "files":
				if !hasFold(x.Uses, file) {
					x.Uses = append(x.Uses, file)
				}
			case "new_file":
				if named = true; !hasFold(x.Makes, file) {
					x.Makes = append(x.Makes, file)
				}
			}
		}
	}
	if act.New != "" && !named && len(x.Makes) == 0 {
		x.Makes = orchList{a.newName(act, x)}
	}
}

// action is the app's action a piece calls (nil: there's none by that name).
func (a *orchApp) action(x *orchPiece) *appAction {
	name, _ := x.Args["action"].(string)
	for i := range a.Actions {
		if a.Actions[i].Name == name {
			return &a.Actions[i]
		}
	}
	return nil
}

// newName is what the app calls the file an action makes when nobody names it, as its run will (appRun.newFile).
func (a *orchApp) newName(act *appAction, x *orchPiece) string {
	ext := path.Ext(act.New)
	stem := cardMarkRe.ReplaceAllStringFunc(strings.TrimSuffix(act.New, ext), func(m string) string {
		name := strings.Trim(m, "{}")
		words := orchWordsIn(x.Args[name])
		if len(words) == 0 {
			return ""
		}
		if slices.ContainsFunc(a.Params, func(p appParam) bool { return p.Name == name && (p.Type == "file" || p.Type == "files") }) {
			return strings.TrimSuffix(path.Base(words[0]), path.Ext(words[0]))
		}
		return shortLine(cleanNoteText(words[0], true), 60)
	})
	return safeAttachName(strings.Trim(strings.ReplaceAll(stem, "/", "-"), " .-…") + ext)
}

// assets is what a piece asks make_assets for.
func (x *orchPiece) assets() ([]assetAsk, error) {
	b, err := json.Marshal(x.Args)
	if err != nil {
		return nil, err
	}
	return assetsFromArgs(b)
}

func hasFold(list []string, s string) bool {
	return slices.ContainsFunc(list, func(x string) bool { return strings.EqualFold(x, s) })
}

// orchWordsIn is an argument's words: one, or a list of them.
func orchWordsIn(v any) (out []string) {
	switch y := v.(type) {
	case string:
		out = append(out, y)
	case []any:
		for _, x := range y {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
	}
	return slices.DeleteFunc(out, func(s string) bool { return strings.TrimSpace(s) == "" })
}

// ---------- what goes from piece to piece ----------

// orchFiles are the files a plan speaks of, by their lower case: which piece makes each ("": it's there already), and
// which of those that are there this chat's replies made.
type orchFiles struct {
	from, paths map[string]string
	own         map[string]bool
}

func (f orchFiles) madeBy(id string, makes orchList, wrong *orchWrong) {
	for i, m := range makes {
		rel, err := cleanSavePath(m)
		if err != nil {
			wrong.add(id, "makes `%s`: %v", m, err)
			continue
		}
		makes[i] = rel
		low := strings.ToLower(rel)
		if by, had := f.from[low]; had && id == "build" {
			continue // it goes on from that one: a piece's draft, or the person's file they asked to have changed, as in any chat
		} else if !had || by == "" && f.own[low] {
			f.from[low], f.paths[low] = id, rel
		} else if by == "" {
			wrong.add(id, "makes `%s`, which is the person's own file: use another name", rel)
		} else {
			wrong.add(id, "makes `%s`, and so does %q", rel, by)
		}
	}
}

// waitsFor is what a piece waits for: what it says, and whoever makes the files it takes.
func (f orchFiles) waitsFor(x *orchPiece, ids map[string]string, wrong *orchWrong) (deps orchList) {
	add := func(id string) {
		if !slices.Contains(deps, id) {
			deps = append(deps, id)
		}
	}
	for _, d := range x.DependsOn {
		if id, ok := ids[strings.ToLower(strings.TrimSpace(d))]; ok {
			add(id)
		} else {
			wrong.add(x.ID, "it depends on %q, and no piece has that id", d)
		}
	}
	if x.By == byTool { // a tool takes what its call names: a file that's nobody's and isn't in there is of no use to it
		x.Uses = slices.DeleteFunc(x.Uses, func(u string) bool {
			_, there := f.from[strings.ToLower(u)]
			return !there && !slices.ContainsFunc(slices.Collect(maps.Values(x.Args)), func(v any) bool { return hasFold(orchWordsIn(v), u) })
		})
	}
	for _, u := range x.Uses {
		by, ok := f.from[strings.ToLower(u)]
		if f.own[strings.ToLower(u)] && (by == "build" || by == x.ID) {
			by = "" // the file as it is now, which that one then makes anew
		}
		switch {
		case ok && by == "build":
			wrong.add(x.ID, "it uses `%s`, which is only made at the end, by the build", u)
		case ok && by != "":
			add(by)
		case !ok:
			near := ""
			for low, p := range f.paths {
				if path.Base(low) == strings.ToLower(path.Base(u)) {
					near = fmt.Sprintf(" (did you mean `%s`?)", p)
				}
			}
			wrong.add(x.ID, "it uses `%s`, which the person didn't give and no piece makes%s", u, near)
		}
	}
	return deps
}

// orchCircle is the pieces that wait for each other, from one of them round to itself (nil: there's no circle).
func orchCircle(pieces []orchPiece) []string {
	needs := map[string]orchList{}
	for _, x := range pieces {
		needs[x.ID] = x.DependsOn
	}
	over := map[string]bool{}
	var walk func(id string, way []string) []string
	walk = func(id string, way []string) []string {
		if i := slices.Index(way, id); i >= 0 {
			return append(way[i:], id)
		}
		if over[id] {
			return nil
		}
		for _, d := range needs[id] {
			if circle := walk(d, append(slices.Clone(way), id)); circle != nil {
				return circle
			}
		}
		over[id] = true
		return nil
	}
	for _, x := range pieces {
		if circle := walk(x.ID, nil); circle != nil {
			return circle
		}
	}
	return nil
}

// ---------- who does it ----------

// pieceOK checks that a piece can be done the way it says, with what there is.
func (c *orchCatalogue) pieceOK(x *orchPiece, wrong *orchWrong) {
	bad := func(format string, args ...any) { wrong.add(x.ID, format, args...) }
	switch x.By {
	case byJob:
		if x.Head != "" || x.Tool != "" {
			bad(`it's a job, and names a Head or a tool of this computer too: "by" says which it is, and a job's tools go in "tools"`)
		}
		c.jobOK(x, bad)
	case byHead:
		c.headOK(x, bad)
	case byTool:
		c.toolOK(x, bad)
	default:
		bad(`"by" has to be job, head or tool`)
	}
	if x.By != byJob {
		if len(x.Tools) > 0 {
			bad(`only a job has "tools"`)
		}
		if x.Model != "" {
			bad("only a job names a model")
		}
	}
	if x.By == byTool && !strings.Contains(x.Tool, "/") && x.Computer != "" && !strings.EqualFold(x.Computer, c.Here) {
		bad("a tool runs on %s: leave computer out", c.Here)
	}
}

// jobOK checks a job as start_jobs would, with the same rules (remoteJob's).
func (c *orchCatalogue) jobOK(x *orchPiece, bad func(string, ...any)) {
	x.Prompt, x.Model = strings.TrimSpace(x.Prompt), strings.TrimSpace(x.Model)
	switch {
	case x.Prompt == "":
		bad("it has no prompt")
		return
	case len(x.Prompt) > askTaskMax:
		bad("its prompt is over the %s one may be", countOf(askTaskMax, "character", "characters"))
		return
	case len(c.Lending) == 0:
		bad("no other computer takes jobs now, so there's nobody to do it: do it here, in the build")
		return
	}
	j := &remoteJob{Name: x.ID, Task: x.Prompt, Model: x.Model, not: map[string]bool{}, need: estimateTokens(x.Prompt) + jobRoomLeast}
	if len(x.Makes) > 1 {
		bad("a job writes one file, and this one is to make %d: make each a job of its own", len(x.Makes))
	} else if len(x.Makes) == 1 {
		j.SaveAs = x.Makes[0]
		if err := jobWritesWords(j.SaveAs); err != nil {
			bad("makes `%s`: %v", j.SaveAs, err)
		}
	}
	if name := strings.TrimSpace(x.Computer); name != "" {
		i := slices.IndexFunc(c.Lending, func(d DeviceView) bool { return strings.EqualFold(d.Name, name) || d.ID == name })
		if i < 0 {
			bad("%s takes no jobs now: %s", name, c.lenderNames())
			return
		}
		j.Computer, j.ComputerWas = c.Lending[i].ID, c.Lending[i].Name
		x.Computer = j.ComputerWas
	}
	c.jobTools(x, j, bad)
	if slices.ContainsFunc(c.Lending, j.fitsOn) {
		return
	}
	plain := &remoteJob{Computer: j.Computer, Model: j.Model, not: map[string]bool{}}
	switch {
	case slices.ContainsFunc(c.Lending, plain.fitsOn): // it's what it's shown, or its length
		bad("%s", j.nowhere(c.Lending))
	case j.Model != "" && j.Computer != "":
		bad("%s doesn't have %s", j.ComputerWas, j.Model)
	case j.Model != "":
		bad("no computer that takes jobs now has %s", j.Model)
	default:
		bad("the models there only take jobs that name them: give computer and model")
	}
}

// jobTools checks a job's tools against what jobs with such files get (handsFor), and says what it takes to have one.
func (c *orchCatalogue) jobTools(x *orchPiece, j *remoteJob, bad func(string, ...any)) {
	page, script, reads := false, false, false
	for _, u := range x.Uses {
		ext := fileExt(u)
		shown := hasFold(x.Show, u)
		switch {
		case isPageFile(u):
			page = true
		case ext == ".py":
			script = true
		case ext == ".pdf" || documentExt[ext]:
			reads = true
		case !shown && jobWritesWords(u) != nil:
			bad("`%s` isn't words, and only words and pictures go with a job", u)
		}
		if shown {
			j.sights = append(j.sights, jobSight{rel: u})
		}
	}
	if j.sees = len(j.sights) > 0; j.sees {
		j.need += min(len(j.sights), jobPicsMost) * jobPictureTokens
	}
	web := slices.ContainsFunc(x.Tools, func(t string) bool { return t == "web_search" || t == "look_up" || t == "read_url" })
	if web {
		j.need += jobRoomLeast
	}
	gets := j.handsFor(web, page, script, reads)
	x.Tools = slices.DeleteFunc(x.Tools, func(t string) bool {
		switch t {
		case "write_file", "edit_file": // its answer is the file
			return j.SaveAs != ""
		case "read_file", "search_files": // what goes with a job stands in its prompt
			return !slices.Contains(gets, t) && (j.SaveAs != "" || len(x.Uses) > 0)
		case "check_page", "run_script": // what it writes has the plan's checks
			return !slices.Contains(gets, t) && j.SaveAs != ""
		}
		return false
	})
	for _, t := range x.Tools {
		switch {
		case strings.Contains(t, "/"):
			bad(`%s isn't for a job's model: call it in a piece of its own, with "by": "tool"`, t)
		case !slices.ContainsFunc(handWords, func(h struct{ name, words string }) bool { return h.name == t }):
			bad("a job's model has no tool %s: it can have %s", t, andList(c.JobTools))
		case !slices.Contains(c.JobTools, t):
			bad("%s can't be used right now", t)
		case slices.Contains(gets, t):
		default:
			bad("%s is only for a job that %s", t, map[string]string{"look_at": "is shown something: name it in show", "check_page": "has a page in uses",
				"run_script": "has a .py file in uses", "read_file": "has a page, a script or a document in uses", "search_files": "has a page, a script or a document in uses"}[t])
		}
	}
}

func (c *orchCatalogue) lenderNames() string {
	var names []string
	for _, d := range c.Lending {
		names = append(names, d.Name)
	}
	return map[bool]string{true: "only " + andList(names) + " does", false: andList(names) + " do"}[len(names) == 1]
}

// headOK checks that a Head is there, takes what it's given and gives what it's to make.
func (c *orchCatalogue) headOK(x *orchPiece, bad func(string, ...any)) {
	h := c.head(x.Head)
	if h == nil {
		var ids []string
		for _, h := range c.Heads {
			ids = append(ids, h.ID)
		}
		if len(ids) == 0 {
			bad("no Head can run now")
			return
		}
		bad("there's no Head %q now: there are %s", x.Head, andList(ids))
		return
	}
	x.Head = h.ID
	if x.Tool != "" {
		bad("it names a Head and a tool: one of them")
	}
	if x.Computer != "" && !hasFold(h.On, x.Computer) {
		bad("%s doesn't run %s: %s", x.Computer, h.ID, andList(h.On)+map[bool]string{true: " does", false: " do"}[len(h.On) == 1])
	}
	words := len(h.Accepts) == 0 || h.OptionalInput
	switch {
	case len(x.Uses) > 1:
		bad("%s takes one file, not %d", h.ID, len(x.Uses))
	case len(x.Uses) == 1 && len(h.Accepts) == 0:
		bad("%s takes only words, no file", h.ID)
	case len(x.Uses) == 1 && !acceptsType(h.Accepts, orchType(x.Uses[0])):
		bad("%s doesn't take `%s`: it takes %s", h.ID, x.Uses[0], strings.Join(h.Accepts, ", "))
	case len(x.Uses) == 0 && !words:
		bad("%s works from a file (%s): name it in uses, with a piece that makes it if there's none", h.ID, strings.Join(h.Accepts, ", "))
	case len(x.Uses) == 0 && strings.TrimSpace(x.Prompt) == "":
		bad("it has no prompt")
	}
	if len(x.Makes) == 0 {
		bad("it makes nothing: name the file it gives (%s) in makes", strings.Join(h.Produces, ", "))
	}
	for _, m := range x.Makes {
		if !acceptsType(h.Produces, orchType(m)) {
			bad("%s doesn't make `%s`: it gives %s", h.ID, m, strings.Join(h.Produces, ", "))
		}
	}
	var o optionSchema
	_ = json.Unmarshal(h.Options, &o)
	orchArgsOK(h.ID, x.Options, o.Properties, nil, bad)
}

// orchType is a file's type by its name's ending ("": not known).
func orchType(p string) string {
	switch ext := fileExt(p); ext {
	case ".obj", ".stl", ".ply":
		return "model/" + ext[1:]
	case ".aiff", ".aif":
		return "audio/aiff"
	default:
		return mimeBase(vmcPageTypes[ext])
	}
}

// toolOK checks a call to one of this computer's tools, or of the person's apps, by its own definition.
func (c *orchCatalogue) toolOK(x *orchPiece, bad func(string, ...any)) {
	if strings.Contains(x.Tool, "/") {
		c.outsideOK(x, bad)
		return
	}
	card, ok := c.tool(x.Tool)
	app := c.app(x.Tool)
	if app != nil {
		card, ok = app.ToolCard, true
	}
	switch {
	case ok:
	case x.Tool == "":
		bad("it names no tool")
		return
	case slices.Contains(orchNotPlanned, x.Tool):
		bad(`%s isn't for a plan: for work on another computer write a piece with "by": "job"`, x.Tool)
		return
	case c.head(x.Tool) != nil:
		bad(`%s is a Head: write "by": "head", "head": %q`, x.Tool, x.Tool)
		return
	default:
		bad("there's no tool %q here now", x.Tool)
		return
	}
	var d orchDef
	if err := json.Unmarshal([]byte(card.Def), &d); err != nil {
		bad("%s can't be used in a plan", x.Tool) // its definition can't be read: none of Chimera's own (tested)
		return
	}
	if x.Tool == "make_assets" {
		c.assetsOK(x, bad)
		return // it reads its list in many ways, and says itself what's wrong with one
	}
	orchArgsOK(x.Tool, x.Args, d.Function.Parameters.Properties, d.Function.Parameters.Required, bad)
	if app != nil {
		app.callOK(x, bad)
	}
}

// assetsOK checks what's asked of make_assets: that it can be made now, and that the plan knows where it will be.
func (c *orchCatalogue) assetsOK(x *orchPiece, bad func(string, ...any)) {
	asks, err := x.assets()
	if err != nil {
		bad("%v", err)
		return
	}
	var paths []string
	for _, a := range asks {
		paths = append(paths, assetPath(a))
		if !slices.Contains(c.Assets, a.Kind) {
			bad("nothing can make %q now, a %s: only %s", a.Name, a.Kind, andList(c.Assets))
		}
	}
	for _, m := range x.Makes {
		if !hasFold(paths, m) {
			bad("make_assets won't make `%s`: it saves these as %s", m, andList(paths))
		}
	}
}

// callOK checks what an app's definition can't say: what the action it's asked for takes and needs, and its files' kinds.
func (a *orchApp) callOK(x *orchPiece, bad func(string, ...any)) {
	act := a.action(x)
	if act == nil {
		return // orchArgsOK has said so
	}
	name := act.Name
	var one []string
	names := false // it may be told what to call its file
	for _, p := range a.Params {
		names = names || p.Type == "new_file" && act.takes(p.Name)
	}
	if len(x.Makes) > 0 && !names {
		if act.New == "" {
			bad("%s's %s gives no file, only words: leave makes out", a.ID, name)
		} else if made := a.newName(act, x); !hasFold(x.Makes, made) {
			bad("%s's %s calls its file `%s`: name that in makes", a.ID, name, made)
		}
	}
	for _, k := range sortedKeys(x.Args) {
		if k != "action" && !act.takes(k) && slices.ContainsFunc(a.Params, func(p appParam) bool { return p.Name == k }) {
			bad("%s's %s doesn't take %s", a.ID, name, k)
		}
		if slices.Contains(act.OneOf, k) {
			one = append(one, k)
		}
	}
	for _, n := range act.Needs {
		if _, ok := x.Args[n]; !ok {
			bad("%s's %s needs %s", a.ID, name, n)
		}
	}
	if len(act.OneOf) > 0 && len(one) != 1 {
		bad("%s's %s takes one of %s, and only one", a.ID, name, andList(act.OneOf))
	}
	for _, p := range a.Params {
		if len(p.Ends) == 0 {
			continue
		}
		for _, file := range orchWordsIn(x.Args[p.Name]) {
			if !slices.Contains(p.Ends, strings.TrimPrefix(fileExt(file), ".")) {
				bad("%s's %s has to be a file that ends in .%s, not `%s`", a.ID, p.Name, strings.Join(p.Ends, ", ."), file)
			}
		}
	}
}

// ---------- arguments ----------

// orchArgsOK checks a call's arguments by the names, kinds and choices its definition gives.
func orchArgsOK(what string, args orchArgs, props map[string]optionSchema, need []string, bad func(string, ...any)) {
	for _, n := range need {
		if v, ok := args[n]; !ok || v == nil {
			bad("%s needs %s", what, n)
		}
	}
	for _, k := range sortedKeys(args) {
		s, ok := props[k]
		if !ok {
			if len(props) == 0 {
				bad("%s takes nothing called %s", what, k)
			} else {
				bad("%s takes nothing called %s: it takes %s", what, k, andList(sortedKeys(orchAnyMap(props))))
			}
			continue
		}
		if args[k] == nil {
			delete(args, k)
			continue
		}
		if why := orchArgWrong(s, args[k]); why != "" {
			bad("%s's %s %s", what, k, why)
		}
	}
}

func orchAnyMap(m map[string]optionSchema) map[string]any {
	out := map[string]any{}
	for k := range m {
		out[k] = nil
	}
	return out
}

// orchArgWrong is what's wrong with an argument ("": nothing).
func orchArgWrong(s optionSchema, v any) string {
	if len(s.Enum) > 0 {
		var of []string
		for _, e := range s.Enum {
			if fmt.Sprint(e) == fmt.Sprint(v) {
				return ""
			}
			of = append(of, fmt.Sprint(e))
		}
		return fmt.Sprintf("can't be %v: it's one of %s", v, strings.Join(of, ", "))
	}
	kind, ok := "", true
	switch s.Type {
	case "string":
		_, ok = v.(string)
		kind = "text"
	case "boolean":
		_, ok = v.(bool)
		kind = "true or false"
	case "number", "integer":
		var n float64
		n, ok = v.(float64)
		kind = "a number"
		if s.Type == "integer" && ok && n != math.Trunc(n) {
			ok, kind = false, "a whole number"
		}
		if ok && (s.Minimum != nil && n < *s.Minimum || s.Maximum != nil && n > *s.Maximum) {
			switch {
			case s.Minimum == nil:
				return fmt.Sprintf("can be %.10g at most", *s.Maximum)
			case s.Maximum == nil:
				return fmt.Sprintf("has to be %.10g at least", *s.Minimum)
			}
			return fmt.Sprintf("has to be from %.10g to %.10g", *s.Minimum, *s.Maximum)
		}
	case "array":
		var list []any
		list, ok = v.([]any)
		kind = "a list"
		for i, x := range list {
			if s.Items != nil {
				if why := orchArgWrong(*s.Items, x); why != "" {
					return fmt.Sprintf("has a wrong entry %d: it %s", i+1, why)
				}
			}
		}
	case "object":
		_, ok = v.(map[string]any)
		kind = "an object"
	}
	if !ok {
		return "has to be " + kind
	}
	return ""
}

// ---------- how to tell it's right ----------

// orchCheckNames are the checks that can be made of what a piece makes, for the model.
func orchCheckNames(makes []string) string {
	var out []string
	for _, k := range orchCheckKinds {
		if orchCheckFile(k.files, makes) != "" || len(makes) == 0 && k.files == nil {
			out = append(out, k.kind+": "+k.does)
		}
	}
	return strings.Join(out, "; ")
}

// orchWordFile says whether a file is one whose words can be read.
func orchWordFile(p string) bool {
	ext := fileExt(p)
	return ext == ".pdf" || ext == ".docx" || jobWritesWords(p) == nil && !isShownPicture(ext) && !strings.HasPrefix(orchType(p), "audio/") && !strings.HasPrefix(orchType(p), "video/")
}

// orchCheckFile is the first of the files a check of that kind is for.
func orchCheckFile(kinds, files []string) string {
	for _, f := range files {
		if kinds == nil && orchWordFile(f) || slices.Contains(kinds, fileExt(f)) {
			return f
		}
	}
	return ""
}

// orchChecksOK checks the checks themselves, and gives each its file.
func orchChecksOK(where string, checks []orchCheck, makes []string, wrong *orchWrong) {
	for i := range checks {
		k := &checks[i]
		k.Kind = strings.ToLower(strings.TrimSpace(k.Kind))
		at := slices.IndexFunc(orchCheckKinds, func(x orchCheckKind) bool { return x.kind == k.Kind })
		if at < 0 {
			var names []string
			for _, x := range orchCheckKinds {
				names = append(names, x.kind)
			}
			wrong.add(where, "there's no check %q: there are %s", k.Kind, andList(names))
			continue
		}
		kind := orchCheckKinds[at]
		if k.File != "" && !hasFold(makes, k.File) {
			wrong.add(where, "the check %s is of `%s`, which isn't made here", k.Kind, k.File)
			continue
		}
		files := makes
		if k.File != "" {
			files = []string{k.File}
		}
		if k.File = orchCheckFile(kind.files, files); k.File == "" && (kind.files != nil || len(files) > 0) {
			what := "words"
			if kind.files != nil {
				what = strings.Join(kind.files, ", ")
			}
			wrong.add(where, "the check %s is for %s, and there's none here", k.Kind, what)
		}
		switch {
		case kind.needs == "words" && len(k.Words) == 0:
			wrong.add(where, "the check %s needs words", k.Kind)
		case kind.needs == "ask" && strings.TrimSpace(k.Ask) == "":
			wrong.add(where, "the check look needs ask, a question that yes or no answers")
		case kind.needs == "min" && k.Min <= 0, kind.needs == "size" && k.Min <= 0 && k.Max <= 0:
			wrong.add(where, "the check %s needs min%s", k.Kind, map[bool]string{true: " or max"}[kind.needs == "size"])
		}
		if lo, hi := float64(k.Min), float64(k.Max); !(lo >= 0 && hi >= 0 && lo+hi < math.MaxInt32) || hi > 0 && hi < lo { // ("inf" and "nan" read as numbers)
			wrong.add(where, "the check %s has a min and a max that nothing can be between", k.Kind)
		}
		if len(k.Steps) > 0 && k.Kind != "page" {
			wrong.add(where, "only the check page has steps")
		} else if len(k.Steps) > 0 {
			b, _ := json.Marshal(k.Steps)
			if _, why := stepsArg(b); why != "" {
				wrong.add(where, "the check page: %s", strings.TrimPrefix(why, "Not checked: "))
			}
		}
	}
}
