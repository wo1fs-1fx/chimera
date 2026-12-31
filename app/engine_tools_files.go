package main

// organize_files (tool set 13): move, copy or rename files and folders, make folders, zip and unzip, and put
// things in the Trash, up to 500 changes in a call. All of them are looked at before anything is done (what isn't
// there, what's in the way, room on the disk, a place that stays closed), and what can't be done is left out and
// told. Then the person is asked once, in numbers, with the whole list to open; in the chat's own folder nobody is
// asked. They're done in order, and stop at the first that fails. A name that's taken gets " 2": nothing is
// written over, and nothing deleted for good (files_trash.go). What was done can be undone (files_undo.go).
//
// What a look at a folder past the chat's folder shows (a file that isn't there, a name like it) is told to the
// model only when the person has let it look there, by the question for the changes or one of its own.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
)

// organizeFilesReady: new chats start with it (deskCan).
var organizeFilesReady = true

const changesAtOnce = 500

// fileAsk is one change as a model asks for it.
type fileAsk struct {
	do, path, to string
	found        bool // the path is a file's real one, found by a pattern
}

// fileStep is one change as it will be made. Its paths are real ones, as they are by its turn.
type fileStep struct {
	do     string // move, copy, trash, folder, zip or unzip
	from   string
	to     string
	name   string     // the same as they're told: "~/Downloads/a.jpg", "notes.md"
	toName string     //
	dir    bool       // from is a folder
	way    bool       // a folder made because something goes into it
	things []zipThing // what goes in a zip
	lift   string     // unzip: the one thing at the archive's top, which is what it unzips to ("" for a folder of all of it)
	into   bool       // unzip: into a folder that's there, with nothing in it
	far    bool       // to another disk
	out    bool       // something of it is past the chat's folder
	unseen bool       // macOS may ask about its place, so it's only looked in after the person's yes (see)
	bytes  int64
}

func (ts *toolSet) organizeFiles(ctx context.Context, a toolArgs) (string, string, bool) {
	asks, bad := readChanges(a.Changes)
	if bad != "" {
		return bad, "Asked to sort files without saying how", true
	}
	if n := undosIn(asks); n > 0 {
		if n < len(asks) { // where the others' files are then isn't where the call says
			return `An undo goes alone, so nothing was changed. Call organize_files now with changes [{"do": "undo"}], and then once more with the other changes.`, "Didn't change anything yet: an undo goes alone", true
		}
		ts.tellOnce("undo")
		was := ts.undoneFor
		if ts.undoneFor = ""; was != "" && !ts.undoesMore() { // or the change before that one would go too
			return "It's undone already, by your call before this one: " + was, "It was undone already", false
		}
		return ts.undoAsked(ctx, n)
	}
	if res, shown, bad, ok := ts.undoMeant(ctx, asks); ok {
		return res, shown, bad
	}
	p := &filePlan{oneAsk: oneAsk{ts: ts}, seen: map[string]bool{}, names: map[string][]string{}}
	ts.say("Looking at what's there…")
	p.make(ctx, asks)
	if ctx.Err() != nil {
		return "Stopped: nothing was changed.", "Stopped before anything was changed", true
	}
	nothing := len(p.steps) == 0 || len(p.left) > p.asked/2 && p.asked > 1
	if nothing || !p.outside() {
		if err := p.mayTell(ctx); err != nil && nothing {
			return err.Error(), "Couldn't change anything" + whyShown(err), true
		}
	}
	if nothing {
		if len(p.left) == 0 {
			return "Nothing to do: everything is already where you want it.", "Nothing to change: it's all in place", false
		}
		return "Nothing was changed. " + p.leftWords(ctx, 8), "Couldn't change anything: " + p.leftShown(), true
	}
	if why := p.room(); why != "" {
		return "Nothing was changed: " + why, "Couldn't change anything: there isn't room", true
	}
	how := ""
	if p.outside() {
		var err error
		if how, err = p.ask(ctx); err != nil {
			return err.Error(), "Didn't change " + countOf(p.things(), "thing", "things") + whyShown(err), true
		}
	}
	return p.run(ctx, how)
}

// ---------- what was asked ----------

var changeWords = map[string]string{
	"move": "move", "mv": "move", "cut": "move", "copy": "copy", "cp": "copy", "duplicate": "copy", "rename": "rename", "ren": "rename",
	"trash": "trash", "delete": "trash", "remove": "trash", "rm": "trash", "del": "trash", "bin": "trash", "recycle": "trash",
	"new_folder": "folder", "mkdir": "folder", "create_folder": "folder", "make_folder": "folder", "newfolder": "folder", "folder": "folder", "create": "folder",
	"zip": "zip", "compress": "zip", "archive": "zip", "unzip": "unzip", "extract": "unzip", "uncompress": "unzip", "decompress": "unzip", "unpack": "unzip", "undo": "undo",
}

const changesHow = `Give them as changes: [{"do": "move", "path": "~/Downloads/a.jpg", "to": "~/Pictures/"}]. do is move, copy, rename, trash, new_folder, zip or unzip.`

// readChanges reads the list, forgiving of how models write one. bad is what they're told when it can't be read.
func readChanges(raw json.RawMessage) (out []fileAsk, bad string) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		raw = json.RawMessage(s)
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
			return nil, "Say what to change. " + changesHow
		}
		list = []json.RawMessage{raw}
	}
	for i, one := range list {
		m := map[string]json.RawMessage{}
		if json.Unmarshal(one, &m) != nil {
			return nil, fmt.Sprintf("Change %d can't be read, so nothing was changed. %s", i+1, changesHow)
		}
		get := func(names ...string) []string {
			for _, n := range names {
				for k, v := range m {
					var l flexNames
					if strings.EqualFold(strings.ReplaceAll(k, "-", "_"), n) && json.Unmarshal(v, &l) == nil && len(l) > 0 && strings.TrimSpace(l[0]) != "" {
						return l
					}
				}
			}
			return nil
		}
		first := func(l []string) string {
			if len(l) == 0 {
				return ""
			}
			return strings.TrimSpace(l[0])
		}
		said := first(get("do", "action", "operation", "op", "type", "change"))
		do := changeWords[strings.NewReplacer(" ", "_", "-", "_").Replace(strings.ToLower(said))]
		paths := get("path", "paths", "from", "source", "src", "file", "files", "old_path", "folder", "name")
		to := first(get("to", "destination", "dest", "target", "new_path", "new_name", "into"))
		if said == "" && to != "" {
			do = "move"
		}
		switch {
		case do == "undo":
			out = append(out, fileAsk{do: "undo"})
			continue
		case do == "":
			return nil, fmt.Sprintf("Change %d: %q isn't something organize_files does, so nothing was changed. %s", i+1, shortLine(said, 40), changesHow)
		case len(paths) == 0 && do == "folder" && to != "":
			paths, to = []string{to}, ""
		case len(paths) == 1 && do == "folder" && to != "":
			paths, to = []string{folderMeant(paths[0], to)}, ""
		case len(paths) == 0:
			return nil, fmt.Sprintf("Change %d has no path, so nothing was changed. %s", i+1, changesHow)
		case to == "" && (do == "move" || do == "copy" || do == "rename"):
			return nil, fmt.Sprintf("Change %d (%s `%s`) doesn't say where to: it needs \"to\". Nothing was changed.", i+1, do, shortLine(paths[0], 80))
		case to == "" && do == "zip" && len(paths) > 1: // several in one change are one zip
			to = path.Join(path.Dir(tidyPath(paths[0])), "Archive.zip")
		}
		for _, p := range paths {
			out = append(out, fileAsk{do: do, path: p, to: to})
		}
	}
	if len(out) == 0 {
		return nil, "There are no changes in the list. " + changesHow
	}
	return out, ""
}

// undosIn is how many of a call's changes are undos.
func undosIn(asks []fileAsk) (n int) {
	for _, a := range asks {
		if a.do == "undo" {
			n++
		}
	}
	return n
}

// folderMeant is the new folder of a change that names two places: {"path": "~/Downloads", "to": "Pictures"} is a
// Pictures in Downloads.
func folderMeant(p, to string) string {
	a, b := strings.TrimSuffix(tidyPath(p), "/"), strings.TrimSuffix(tidyPath(to), "/")
	whole := func(s string) bool { return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") }
	switch {
	case a == "" || a == "." || strings.HasPrefix(b, a+"/") || path.Base(a) == path.Base(b) && len(b) > len(a):
		return b
	case b == "" || b == "." || strings.HasPrefix(a, b+"/") || path.Base(a) == path.Base(b):
		return a
	case whole(b) && !whole(a):
		return b + "/" + a
	case whole(a) && !whole(b) || strings.HasSuffix(p, "/"):
		return a + "/" + b
	}
	return a
}

// braced writes out a pattern's {jpg,png}, once.
func braced(p string) []string {
	a, rest, ok := strings.Cut(p, "{")
	in, z, ok2 := strings.Cut(rest, "}")
	if !ok || !ok2 {
		return []string{p}
	}
	var out []string
	for _, one := range strings.Split(in, ",") {
		out = append(out, a+strings.TrimSpace(one)+z)
	}
	return out
}

// ---------- the plan ----------

type filePlan struct {
	oneAsk
	steps   []fileStep
	asked   int // changes asked for, each file of a pattern's one
	left    []*notDone
	inPlace int      // already as they're asked to be
	looks   []string // folders past the chat's folder that say so
	taken   int      // names that were taken
	notes   []string
	listed  bool                // a pattern chose files the model hasn't named
	seen    map[string]bool     // folders the person let it look in, for this call
	names   map[string][]string // names in a folder, as the disk has them
	into    bool                // the path being found is where a change goes (goesTo)
}

const holdsPrivateKey = "it holds a private key"

// notDone is a change that isn't made, and why.
type notDone struct {
	name, why string
	look      string // the folder past the chat's folder that had to be looked in to know it
	near      string // the path that isn't there: names like it are told with it
	in        string // the folder nothing matched in: what it holds is told with it
}

func (l *notDone) Error() string { return l.why }

// mayLook says whether the model may know what's in a folder past the chat's folder.
func (p *filePlan) mayLook(dir string) bool {
	return dir == "" || p.seen[dir] || p.allowed(Grant{Kind: "names", What: dir})
}

// mayTell asks the person for a look in the folders that say why something is left out, two at most. What it may
// not tell then says only that. The error is a no.
func (p *filePlan) mayTell(ctx context.Context) (no error) {
	dirs := slices.Clone(p.looks)
	for _, l := range p.left {
		dirs = append(dirs, l.look)
	}
	asked := 0
	for _, dir := range dirs {
		if p.mayLook(dir) {
			continue
		}
		if asked++; asked <= 2 && no == nil {
			_, no = p.ts.past(ctx, dir, wants{kind: "read", dir: true, names: holdsHome(dir), does: "sort files there"})
		}
		if p.seen[dir] = no == nil && asked <= 2; !p.seen[dir] {
			for _, l := range p.left {
				if l.look == dir {
					l.why, l.look, l.near, l.in = fmt.Sprintf("`%s`: you may not look there.", shortLine(l.name, 100)), "", "", ""
				}
			}
		}
	}
	return no
}

func (p *filePlan) leftWords(ctx context.Context, most int) string {
	var out []string
	for i, l := range p.left[:min(len(p.left), most)] {
		why := l.why
		if l.near != "" && i < 3 && p.mayLook(l.look) {
			tell := tellPath
			if l.look == "" {
				root := p.inChat("")
				tell = func(f string) string { return relIn(root, f) }
			}
			why += p.ts.nearHere(ctx, filepath.Dir(l.near), filepath.Base(l.near), tell)
		}
		if l.in != "" && i < 3 && p.mayLook(l.look) {
			name := tellPath(l.in)
			if l.look == "" {
				if name = relIn(p.inChat(""), l.in); name == "." {
					name = ""
				}
			}
			why += p.ts.namesIn(l.in, name)
		}
		out = append(out, why)
	}
	if more := len(p.left) - most; more > 0 {
		out = append(out, fmt.Sprintf("And %d more like that.", more))
	}
	return strings.Join(out, " ")
}

func (p *filePlan) leftShown() string {
	s := "`" + shortLine(p.left[0].name, 80) + "`"
	if len(p.left) > 1 {
		s += fmt.Sprintf(" and %d more", len(p.left)-1)
	}
	return s
}

// spot is what's at a path once the steps so far are made: where it is on the disk now ("" for what a step makes),
// whether it's there and whether it's a folder.
func (p *filePlan) spot(at string) (disk string, there, dir bool) {
	for i := len(p.steps) - 1; i >= 0; i-- {
		s := &p.steps[i]
		f := foldPath(at)
		if s.to != "" && inDir(foldPath(s.to), f) {
			top := foldPath(s.to) == f
			switch s.do {
			case "folder":
				if !top {
					return "", false, false
				}
				return "", true, true
			case "zip":
				return "", top, false
			case "unzip":
				return "", top, true
			}
			parts := strings.Split(at, string(filepath.Separator)) // its place in what was moved there, however it's written
			rest := parts[min(len(strings.Split(s.to, string(filepath.Separator))), len(parts)):]
			at = filepath.Join(append([]string{s.from}, rest...)...)
			continue
		}
		if (s.do == "move" || s.do == "trash") && inDir(foldPath(s.from), f) {
			return "", false, false
		}
	}
	st, err := os.Lstat(at)
	if err != nil {
		return "", false, false
	}
	return at, true, st.IsDir()
}

func (p *filePlan) isThere(at string) bool { _, there, _ := p.spot(at); return there }
func (p *filePlan) isDir(at string) bool   { _, there, dir := p.spot(at); return there && dir }

// inChat is a path in the chat's folder, on the disk.
func (p *filePlan) inChat(rel string) string {
	return filepath.Join(firstNonEmpty(p.ts.own(), string(filepath.Separator)+"nowhere"), filepath.FromSlash(rel))
}

// at finds a path a change names: its real place, its name as it's told, and whether it's past the chat's folder.
func (p *filePlan) at(ctx context.Context, given string, change bool) (full, name string, out bool, err error) {
	ts := p.ts
	rel, away := ts.leads(given)
	if away == "" && ts.folder == "" {
		if !change || ts.makeFolder == nil {
			return "", given, false, &notDone{why: fmt.Sprintf("`%s`: this chat has no folder yet, so a file needs its whole path, like ~/Downloads/a.jpg.", shortLine(given, 80))}
		}
		made, err := ts.makeFolder()
		if err != nil {
			return "", given, false, &notDone{why: fmt.Sprintf("`%s`: Chimera couldn't make this chat a folder.", shortLine(given, 80))}
		}
		ts.folder = made
		rel, away = ts.leads(given)
	}
	if away == "" {
		if r, ok := ts.sameInside(rel); ok {
			rel = r
		}
	}
	return p.place(ctx, rel, away, change)
}

// placeOf is at for a full path that's known already.
func (p *filePlan) placeOf(ctx context.Context, full string, change bool) (string, string, bool, error) {
	if rel, ok := p.ts.inFolder(full); ok && p.ts.folder != "" {
		return p.place(ctx, rel, "", change)
	}
	return p.place(ctx, "", full, change)
}

func (p *filePlan) place(ctx context.Context, rel, away string, change bool) (full, name string, out bool, err error) {
	ts := p.ts
	if away == "" {
		root := ts.own()
		if root == "" {
			return "", rel, false, &notDone{why: fmt.Sprintf("This chat's folder (`%s`) isn't there any more.", tellPath(ts.folder))}
		}
		if strings.Contains("/"+rel, "/.") {
			return "", rel, false, &notDone{why: fmt.Sprintf("`%s` is hidden: hidden files in the chat's folder are left alone.", rel)}
		}
		full = filepath.Join(root, filepath.FromSlash(rel))
		if real, _ := realPath(full); inDirFold(root, real) {
			if why := ts.closedHere(real); why != "" {
				return "", rel, false, &notDone{why: ts.staysClosed(rel, why, change).Error()}
			}
			if isLink(full) && !(p.into && isDir(real)) {
				return "", rel, false, &notDone{why: fmt.Sprintf("`%s` is a link, which organize_files leaves alone.", rel)}
			}
			return real, firstNonEmpty(rel, "this chat's folder"), false, nil
		}
		away = full // a link on the way leads out of it
	}
	if isLink(away) && tellPath(away) != "~" && ts.closed(away, change) == "" && !(p.into && isDir(away)) {
		here := inDir(p.inChat(""), away)
		return "", p.told(away, !here), true, &notDone{why: fmt.Sprintf("`%s` is a link, which organize_files leaves alone. Name what it leads to, if that's what's meant.", p.told(away, !here)), look: lookFor(away, !here)}
	}
	kind := "read"
	if change {
		kind = "change"
	}
	pl, err := ts.past(ctx, away, wants{kind: kind, dir: true, make: true, into: p.into, ask: func(Grant, Ask) (string, error) { return "", nil }}) // its needs are added with its step (keep)
	if err != nil {
		l := &notDone{why: err.Error()}
		if strings.Contains(l.why, "can't be opened") {
			l.look = filepath.Dir(pl.full)
		}
		return "", pl.name, true, l
	}
	return pl.full, pl.name, true, nil
}

// goesTo is at for where a change goes. That may be a disk's top or a link to a folder: they stay as they are.
func (p *filePlan) goesTo(ctx context.Context, given string) (full, name string, out bool, err error) {
	p.into = true
	defer func() { p.into = false }()
	return p.at(ctx, given, true)
}

func isLink(full string) bool {
	st, err := os.Lstat(full)
	return err == nil && st.Mode()&fs.ModeSymlink != 0
}

func (p *filePlan) make(ctx context.Context, asks []fileAsk) {
	uses := map[string]int{} // how many changes go to a place: several at one mean a folder
	for _, a := range asks {
		uses[tidyPath(a.to)]++
	}
	for _, a := range asks {
		one := []fileAsk{a}
		if a.do != "folder" && strings.ContainsAny(path.Base(tidyPath(a.path)), "*?") {
			if many, none, ok := p.matching(ctx, a); ok {
				if one = many; len(many) == 0 {
					p.asked++
					none.name = a.path
					p.left = append(p.left, none)
				}
				uses[tidyPath(a.to)] += len(many)
				p.listed = true
			}
		}
		for _, x := range one {
			if ctx.Err() != nil {
				return
			}
			if p.asked++; p.asked > changesAtOnce {
				p.steps, p.left = nil, []*notDone{{name: fmt.Sprintf("over %d changes", changesAtOnce), why: fmt.Sprintf("That's over %d changes, the most one call can make: do it in parts.", changesAtOnce)}}
				return
			}
			if err := p.add(ctx, x, uses[tidyPath(x.to)] > 1, asks); err != nil {
				var l *notDone
				if !errors.As(err, &l) {
					l = &notDone{why: err.Error()}
				}
				l.name = tidyPath(x.path)
				if x.found {
					l.name = tellPath(x.path)
				}
				if !strings.Contains(l.why, "`") {
					l.why = fmt.Sprintf("`%s`: %s", shortLine(l.name, 100), l.why)
				}
				p.left = append(p.left, l)
			}
		}
	}
}

// matching are the files a pattern names, "~/Downloads/*.jpg": those in that folder, not the hidden ones, nor the
// folder they go to. none is why, when there are none.
func (p *filePlan) matching(ctx context.Context, a fileAsk) (out []fileAsk, none *notDone, ok bool) {
	given := tidyPath(a.path)
	dir, pattern := path.Split(given)
	if full, _, _, err := p.at(ctx, given, false); err == nil && p.isThere(full) {
		return nil, nil, false // a file whose name has a star in it
	}
	none = &notDone{why: fmt.Sprintf("Nothing matches `%s`.", shortLine(a.path, 100))}
	if strings.ContainsAny(dir, "*?") {
		none.why += " A pattern works in one folder: only its last part may have a *."
	}
	in := firstNonEmpty(strings.TrimSuffix(dir, "/"), ".")
	full, name, away, err := p.at(ctx, in, false)
	if err == nil && !p.isThere(full) && !strings.ContainsAny(in, "*?") {
		err = p.missing(full, name, away)
	}
	if err != nil {
		if _, out := p.ts.leads(in); out != "" && holdsHome(out) {
			none.why = fmt.Sprintf("`%s`: the home folder itself is too much at once. Name its files one by one, or a pattern in one folder of it, like ~/Downloads/%s.", shortLine(a.path, 100), pattern)
		} else if !errors.As(err, &none) {
			none.why = err.Error()
		}
		return nil, none, true
	}
	if none.in = full; away {
		none.look = full
	}
	goal := ""
	if a.to != "" {
		if g, _, _, err := p.at(ctx, a.to, false); err == nil {
			goal = foldPath(g)
		}
	}
	if away && p.ts.opens(ctx, full) != nil {
		none.in = ""
		return nil, none, true
	}
	es, _ := readDir(full)
	var names []string // what's in it once the changes before this one are made
	for _, e := range es {
		if len(p.steps) == 0 || p.isThere(filepath.Join(full, e.Name())) {
			names = append(names, e.Name())
		}
	}
	for _, s := range p.steps {
		if n := filepath.Base(s.to); s.to != "" && foldPath(filepath.Dir(s.to)) == foldPath(full) && !slices.Contains(names, n) && p.isThere(s.to) {
			names = append(names, n)
		}
	}
	for _, n := range names {
		one := filepath.Join(full, n)
		if strings.HasPrefix(n, ".") || goal != "" && inDir(foldPath(one), goal) {
			continue
		}
		for _, pat := range braced(pattern) {
			if m, err := path.Match(strings.ToLower(pat), strings.ToLower(n)); err == nil && m {
				out = append(out, fileAsk{do: a.do, path: one, to: a.to, found: true})
				break
			}
		}
	}
	if a.do == "zip" && a.to == "" && len(out) > 1 {
		for i := range out {
			out[i].to = path.Join(dir, "Archive.zip")
		}
	}
	return out, none, true
}

// namesIn is what a folder holds, for a model whose pattern matched nothing there: asked for the installers, one
// looked for "*.installer". The newest names come first. name is the folder as it's told, "" for the chat's own.
func (ts *toolSet) namesIn(full, name string) string {
	es, err := readDir(full)
	if err != nil {
		return ""
	}
	type one struct {
		name string
		at   time.Time
	}
	var all []one
	for _, e := range es[:min(len(es), 5000)] {
		if strings.HasPrefix(e.Name(), ".") || ts.shutsTo(filepath.Join(full, e.Name())) != "" {
			continue
		}
		x := one{name: e.Name()}
		if info, err := e.Info(); err == nil {
			x.at = info.ModTime()
		}
		if e.IsDir() {
			x.name += "/"
		}
		all = append(all, x)
	}
	if len(all) == 0 {
		return ""
	}
	slices.SortStableFunc(all, func(a, b one) int { return b.at.Compare(a.at) })
	names := make([]string, 0, namesMost)
	for _, x := range all[:min(len(all), namesMost)] {
		names = append(names, "`"+shortLine(x.name, 80)+"`")
	}
	if name != "" {
		name = shownPath(name, true)
	} else {
		name = "This chat's folder"
	}
	more := ""
	if len(all) > len(names) {
		more = fmt.Sprintf(" and %s older ones, which list_files gives", fmtNum(len(all)-len(names)))
	}
	return " " + name + " holds " + strings.Join(names, ", ") + more + "."
}

const namesMost = 40

// add works out one change. The error is why it's left out.
func (p *filePlan) add(ctx context.Context, a fileAsk, many bool, all []fileAsk) error {
	ts := p.ts
	if a.do == "folder" {
		given := a.path
		if base := p.besideMoves(a.path, all); base != "" {
			given = base + "/" + tidyPath(a.path)
		}
		full, name, out, err := p.at(ctx, given, true)
		if err != nil {
			return err
		}
		if _, there, dir := p.spot(full); there {
			if dir {
				p.isSo(full, out)
				return nil
			}
			return &notDone{why: fmt.Sprintf("`%s` can't be made: a file has that name.", name), look: lookFor(full, out)}
		}
		return p.folders(full, out, false)
	}
	changes := a.do == "move" || a.do == "rename" || a.do == "trash"
	find := p.at
	if a.found {
		find = p.placeOf
	}
	from, name, out, err := find(ctx, a.path, changes)
	if err != nil {
		return err
	}
	disk, there, dir := p.spot(from)
	if !there {
		return p.missing(from, name, out)
	}
	if err := p.mayGo(from, name, disk, a.do, dir, changes, out); err != nil {
		return err
	}
	kind := "read"
	if changes {
		kind = "change"
	}
	s := fileStep{do: a.do, from: from, name: name, dir: dir, out: out}
	if changes && ts.notesFileRefused(from) != "" {
		return &notDone{why: fmt.Sprintf("`%s` is a notes file, which a model changes only when the person's message names it.", name)}
	}
	if a.do == "trash" {
		if out {
			p.need(from, kind)
		}
		p.steps = append(p.steps, s)
		return nil
	}
	if a.do == "zip" || a.do == "unzip" {
		if disk == "" {
			return &notDone{why: fmt.Sprintf("`%s` is only made by this list: do that in another call.", name)}
		}
	}
	to, toName, toOut, err := p.goal(ctx, a, &s, disk, many)
	if err != nil {
		return err
	}
	if dir && inDir(foldPath(from), foldPath(to)) && foldPath(from) != foldPath(to) {
		return &notDone{why: fmt.Sprintf("`%s` can't go into itself.", name)}
	}
	if from == to {
		p.isSo(from, out)
		return nil
	}
	if base := filepath.Base(to); base != filepath.Base(from) {
		if why := newName(base); why != "" {
			return &notDone{why: fmt.Sprintf("`%s` can't be: %s.", toName, why)}
		}
	}
	if ts.notesFileRefused(to) != "" {
		return &notDone{why: fmt.Sprintf("`%s` would be a notes file, which a model writes only when the person's message names it.", toName)}
	}
	if in := packageOn(to); in != "" {
		return &notDone{why: fmt.Sprintf("`%s` is inside `%s`, which its app looks after: nothing is put in there.", toName, in)}
	}
	s.to, s.toName, s.out = to, toName, out || toOut
	if a.do == "rename" {
		s.do = "move"
	}
	s.far = s.do == "move" && disk != "" && otherDevice(disk, to)
	if disk != "" && s.do != "unzip" && (s.far || s.do != "move" || out && !toOut) {
		if s.unseen = out && macMayAsk(disk); s.unseen {
			if st, err := os.Lstat(disk); err == nil && !dir {
				s.bytes = st.Size()
			}
		} else if s.bytes, err = p.inside(ctx, disk, name, out, toOut, s.far); err != nil {
			return err
		}
	}
	if s.do == "zip" {
		return p.addZip(s, out, toOut)
	}
	// A name that's taken gets a number, unless it's the thing's own, written another way.
	if d, taken, _ := p.spot(to); taken && !s.into && !(s.do == "move" && d != "" && sameThing(d, disk)) {
		if err := p.renumber(&s); err != nil {
			return err
		}
	}
	return p.keep(s, out, toOut, kind)
}

// keep puts a step in the plan, with the folders it needs and the yeses.
func (p *filePlan) keep(s fileStep, out, toOut bool, kind string) error {
	if err := p.folders(filepath.Dir(s.to), toOut, true); err != nil {
		return err
	}
	if out {
		p.need(s.from, kind)
	}
	if toOut {
		p.need(s.to, "change")
	}
	p.steps = append(p.steps, s)
	return nil
}

func (p *filePlan) renumber(s *fileStep) error {
	free, err := unusedName(s.to, p.isThere)
	if err != nil {
		return &notDone{why: fmt.Sprintf("`%s`: %s.", s.toName, err)}
	}
	p.taken++
	if len(p.notes) < 20 {
		p.notes = append(p.notes, fmt.Sprintf("`%s` was taken, so it's `%s`", s.toName, filepath.Base(free)))
	}
	s.to, s.toName = free, path.Join(path.Dir(s.toName), filepath.Base(free))
	return nil
}

// isSo counts a thing that's already as it's asked to be.
func (p *filePlan) isSo(full string, out bool) {
	p.inPlace++
	if out && (p.allowed(Grant{Kind: "names", What: full}) || foldPath(filepath.Dir(full)) == foldPath(homeReal()) && slices.ContainsFunc(homeFolders, func(n string) bool { return strings.EqualFold(n, filepath.Base(full)) })) {
		return // it may look in there, or it's one everybody has
	}
	if l := lookFor(full, out); l != "" && !slices.Contains(p.looks, l) {
		p.looks = append(p.looks, l)
	}
}

// lookFor is the folder past the chat's folder a thing is seen in, "" for one in the chat's folder.
func lookFor(full string, out bool) string {
	if !out {
		return ""
	}
	return filepath.Dir(full)
}

// addZip adds a thing to a zip: the same one for every change that names it.
func (p *filePlan) addZip(s fileStep, out, toOut bool) error {
	thing := zipThing{s.from, filepath.Base(s.from)}
	for i := range p.steps {
		if o := p.steps[i]; o.do == "zip" && foldPath(o.from) == foldPath(s.to) {
			free, err := unusedName(thing.name, func(n string) bool {
				return slices.ContainsFunc(o.things, func(x zipThing) bool { return strings.EqualFold(x.name, n) })
			})
			if err != nil {
				return err
			}
			thing.name = free
			if out {
				p.need(s.from, "read")
			}
			o.things, o.bytes, o.out, o.unseen = append(o.things, thing), o.bytes+s.bytes, o.out || s.out, o.unseen || s.unseen
			p.steps = append(slices.Delete(p.steps, i, i+1), o) // once all that's in it is where it's named
			return nil
		}
	}
	thingFrom, asked := s.from, s.to
	if p.isThere(s.to) {
		if err := p.renumber(&s); err != nil {
			return err
		}
	}
	if out {
		p.need(thingFrom, "read")
	}
	s.from, s.things = asked, []zipThing{thing} // from: the zip as it was asked for, so the next change finds it
	return p.keep(s, false, toOut, "")
}

// folders adds the folders a path needs that aren't there. way: only because something goes into them.
func (p *filePlan) folders(full string, out, way bool) error {
	var miss []string
	for at := full; ; at = filepath.Dir(at) {
		disk, there, dir := p.spot(at)
		if there && !dir {
			if disk != "" && isLink(disk) {
				return &notDone{why: fmt.Sprintf("`%s` is a link, which organize_files leaves alone.", p.told(at, out)), look: lookFor(at, out)}
			}
			return &notDone{why: fmt.Sprintf("`%s` is a file, so nothing can go into it.", p.told(at, out)), look: lookFor(at, out)}
		}
		if there || at == filepath.Dir(at) {
			break
		}
		if why := newName(filepath.Base(at)); why != "" {
			return &notDone{why: fmt.Sprintf("`%s` can't be made: %s.", p.told(at, out), why)}
		}
		miss = append(miss, at)
	}
	for i := len(miss) - 1; i >= 0; i-- {
		if out {
			p.need(miss[i], "change")
		}
		p.steps = append(p.steps, fileStep{do: "folder", to: miss[i], toName: p.told(miss[i], out), way: way || i > 0, out: out})
	}
	return nil
}

func (p *filePlan) told(full string, out bool) string {
	if out {
		return tellPath(full)
	}
	return relIn(p.inChat(""), full)
}

// goal is where a change goes: into a folder when "to" is one, ends in / or is where several go, else to that very
// name. Of a zip and an unzip that don't say, it's beside the thing, by its name.
func (p *filePlan) goal(ctx context.Context, a fileAsk, s *fileStep, disk string, many bool) (full, name string, out bool, err error) {
	from, dir := s.from, s.dir
	if a.do == "unzip" {
		s.unseen = s.out && macMayAsk(disk)
		if !s.unseen && archiveKind(filepath.Base(from)) == "" && string(readHead(disk, 4)) != "PK\x03\x04" {
			return "", "", false, &notDone{why: fmt.Sprintf("`%s` can't be unzipped: %s.", s.name, errZipKind), look: lookFor(from, s.out)}
		}
		stem := filepath.Base(from)
		if kind := archiveKind(stem); kind != "" {
			stem = stem[:len(stem)-len(kind)]
		} else {
			stem += " files"
		}
		if s.lift = stem; kindOfZip(from) && !s.unseen { // one thing at its top is what it unzips to, rather than a folder with that in it
			if top := archiveTop(disk); top != "" && newName(top) == "" && p.ts.notesFileRefused(top) == "" {
				stem, s.lift = top, top
			} else {
				s.lift = ""
			}
		}
		if a.to == "" {
			return p.placeOf(ctx, filepath.Join(filepath.Dir(from), stem), true)
		}
		given := p.homeOrBeside(a, s, tidyPath(a.to))
		if full, name, out, err = p.goesTo(ctx, given); err != nil {
			return
		}
		switch d, there, isDir := p.spot(full); {
		case !there:
			s.lift = ""
		case isDir && (d == "" || !macMayAsk(d) && emptyFolder(d)):
			s.lift, s.into = "", true
		case isDir:
			full, name = filepath.Join(full, stem), path.Join(name, stem)
			if !out {
				name = relIn(p.inChat(""), full)
			}
		}
		return
	}
	if a.do == "zip" && a.to == "" {
		stem := from
		if !dir {
			stem = strings.TrimSuffix(from, filepath.Ext(from))
		}
		stem = filepath.Join(filepath.Dir(stem), strings.ReplaceAll(filepath.Base(stem), ":", "-"))
		return p.placeOf(ctx, stem+".zip", true)
	}
	given := tidyPath(a.to)
	into := strings.HasSuffix(given, "/") && len(given) > 1
	given = firstNonEmpty(strings.TrimRight(given, "/"), given)
	asked := path.Base(given)
	if a.do == "rename" && !strings.Contains(given, "/") {
		if ext := filepath.Ext(from); !dir && ext != "" && filepath.Ext(given) == "" { // "Beach" for IMG_1.jpg
			asked += ext
		}
		full, name, out, err = p.placeOf(ctx, filepath.Join(filepath.Dir(from), asked), true)
		if err == nil && full == from && asked != filepath.Base(from) { // its own name written another way (below)
			full, name = filepath.Join(filepath.Dir(from), asked), path.Join(path.Dir(name), asked)
		}
		return
	}
	given = p.homeOrBeside(a, s, given)
	if a.do == "zip" && !into && archiveKind(given) != ".zip" {
		if f, _, _, err := p.goesTo(ctx, given); err != nil || !p.isDir(f) {
			given += ".zip"
		}
	}
	full, name, out, err = p.goesTo(ctx, given)
	if err != nil {
		return
	}
	if full == from && asked != filepath.Base(from) { // its own name written another way, where capitals count
		return filepath.Join(filepath.Dir(from), asked), path.Join(path.Dir(name), asked), out, nil
	}
	_, there, isDir := p.spot(full)
	if same := there && disk != "" && sameThing(full, disk); a.do != "rename" && (isDir && !same || into && !there || !there && a.do != "zip" && (many || !dir && filepath.Ext(from) != "" && filepath.Ext(full) == "")) {
		base := filepath.Base(from)
		if a.do == "zip" {
			base = strings.TrimSuffix(base, filepath.Ext(base)) + ".zip"
		}
		full, name = filepath.Join(full, base), path.Join(name, base)
		if !out {
			name = relIn(p.inChat(""), full)
		}
	}
	return
}

// homeOrBeside reads a place given without its whole path for a thing that's past the chat's folder. What's there
// in the chat's folder is that; else it's the person's own (Pictures), and for a move the folder beside the thing.
func (p *filePlan) homeOrBeside(a fileAsk, s *fileStep, given string) string {
	top, _, _ := strings.Cut(strings.Trim(given, "/"), "/")
	if !s.out || fullPath(given) != "" || top == "" || top == "." || strings.HasPrefix(top, "..") || p.isThere(p.inChat(top)) {
		return given
	}
	beside, near := filepath.ToSlash(filepath.Dir(s.from))+"/"+given, filepath.Join(filepath.Dir(s.from), top)
	if a.do == "move" && near != s.from && p.isDir(near) {
		return beside
	}
	if home := homeWord(given); home != "" {
		return home
	}
	if a.do == "move" {
		return beside
	}
	return given
}

// besideMoves is the folder a new folder's name is in, when things from past the chat's folder are moved into it:
// {"path": "~/Downloads/a.jpg", "to": "Trip/"} means the one in Downloads ("": it's in the chat's folder).
func (p *filePlan) besideMoves(given string, asks []fileAsk) string {
	given = strings.Trim(tidyPath(given), "/")
	if fullPath(tidyPath(given)) != "" || given == "" || p.isThere(p.inChat(given)) {
		return ""
	}
	top, _, _ := strings.Cut(given, "/")
	for _, a := range asks {
		if other, _, _ := strings.Cut(strings.Trim(tidyPath(a.to), "/"), "/"); a.do != "move" || !strings.EqualFold(other, top) {
			continue
		}
		if _, away := p.ts.leads(a.path); away != "" {
			real, _ := realPath(filepath.Dir(away))
			return filepath.ToSlash(real)
		}
	}
	return ""
}

// missing is why a change is left out whose file isn't there.
func (p *filePlan) missing(from, name string, out bool) error {
	for _, s := range p.steps {
		if (s.do == "move" || s.do == "trash") && inDir(foldPath(s.from), foldPath(from)) {
			return &notDone{why: fmt.Sprintf("`%s` isn't there any more by then: a change before it takes it away.", name)}
		}
	}
	l := &notDone{why: fmt.Sprintf("There's no `%s`.", name), look: lookFor(from, out)}
	dir := filepath.Dir(from)
	for up := dir; l.look != "" && up != filepath.Dir(up); up = filepath.Dir(up) { // the nearest folder that's there
		if _, err := os.Lstat(up); err == nil {
			l.look = up
			break
		}
	}
	if _, err := os.Lstat(dir); err == nil && !holdsHome(dir) {
		l.near = from
	}
	if !out {
		if h := homeWord(name); h != "" {
			l.why += " The person's own is `" + h + "`."
		}
	}
	return l
}

// mayGo is why a thing stays where it is.
func (p *filePlan) mayGo(from, name, disk, do string, dir, changes, out bool) error {
	if !dir && disk != "" {
		if st, err := os.Lstat(disk); err != nil || !st.Mode().IsRegular() {
			return &notDone{why: fmt.Sprintf("`%s` isn't an ordinary file, so it's left alone.", name), look: lookFor(from, out)}
		}
	}
	// Where macOS asks, after the yes (keysOut). What an archive holds is looked at as it comes out.
	if out && !dir && disk != "" && do != "unzip" && !macAsksToo(disk) && holdsKey(disk) {
		return p.ts.staysClosed(name, holdsPrivateKey, changes)
	}
	if !changes {
		return nil
	}
	if disk != "" {
		if st, err := os.Lstat(disk); err == nil && isLocked(st) {
			return &notDone{why: fmt.Sprintf("`%s` is locked, so it stays as it is. The person can unlock it: in the Finder, Get Info.", name), look: lookFor(from, out)}
		}
		if onlyRead(filepath.Dir(disk)) {
			return &notDone{why: fmt.Sprintf("`%s` is on a disk that can only be read, so it can't be taken away from there. It can be copied.", name), look: lookFor(from, out)}
		}
	}
	if own := p.inChat(""); inDirFold(from, own) {
		return &notDone{why: fmt.Sprintf("`%s` is this chat's own folder, or has it in it, so it stays where it is.", name)}
	}
	if foldPath(filepath.Dir(from)) == foldPath(homeReal()) {
		for _, n := range append([]string{"Library", "Public", "Applications", "Templates", "OneDrive", "iCloud Drive", "Dropbox"}, homeFolders...) {
			if strings.EqualFold(filepath.Base(from), n) {
				return &notDone{why: fmt.Sprintf("`%s` is one of the computer's own folders, which stays where it is. What's in it can be changed.", name)}
			}
		}
	}
	if in := packageOn(from); in != "" {
		return &notDone{why: fmt.Sprintf("`%s` is inside `%s`, which its app looks after: change it in that app.", name, in)}
	}
	if libraries[strings.ToLower(filepath.Ext(from))] {
		return &notDone{why: fmt.Sprintf("`%s` is an app's library: the person moves it by hand, with that app closed.", name)}
	}
	if what := p.ts.holdsShut(from); dir && what != "" {
		return &notDone{why: fmt.Sprintf("`%s` has %s in it, so it stays where it is.", name, what)}
	}
	return nil
}

// packageOn is the package a path is inside ("" for none): a folder that's one thing to its app.
func packageOn(full string) string {
	for at := filepath.Dir(full); at != filepath.Dir(at); at = filepath.Dir(at) {
		if isPackage(filepath.Base(at)) {
			return filepath.Base(at)
		}
	}
	return ""
}

// libraries are packages their app looks for where they are, and writes in while it runs.
var libraries = map[string]bool{".photoslibrary": true, ".musiclibrary": true, ".tvlibrary": true, ".imovielibrary": true, ".aplibrary": true, ".photolibrary": true, ".migratedphotolibrary": true, ".lrlibrary": true, ".theater": true}

// holdsShut is what a folder has in it that stays closed to models, by the places known ("" for nothing).
func (ts *toolSet) holdsShut(dir string) string {
	f, s := foldPath(dir), ts.shut()
	there := func(full string) bool { _, err := os.Lstat(full); return err == nil }
	for _, x := range s.others {
		if closeIn(f, x.path) && there(x.path) {
			return x.what
		}
	}
	for _, home := range s.mine {
		for _, x := range s.inHome {
			if full := filepath.Join(home, x.path); closeIn(f, full) && there(full) {
				return x.what
			}
		}
	}
	return ""
}

// inside looks through a thing before it's copied, zipped or taken to another disk: how much it is, and, when it
// comes into the chat's folder, where everything can be read, that nothing in it holds keys.
func (p *filePlan) inside(ctx context.Context, disk, name string, out, toOut, far bool) (int64, error) {
	intoChat, keys, locked := out && !toOut, "", ""
	if out {
		if err := p.ts.opens(ctx, disk); err != nil {
			return 0, err
		}
	}
	shut := func(full string) bool {
		if out {
			return len(p.ts.shut().in(foldPath(full))) > 0
		}
		return p.ts.closedHere(full) != ""
	}
	t, _ := lookOver(ctx, disk, func(full string, d fs.DirEntry) error {
		if full != disk && shut(full) || intoChat && (full != disk && p.ts.closed(full, false) != "" || !d.IsDir() && smallKey(full, d)) {
			keys = filepath.Base(full)
			return fs.SkipAll
		}
		if st, err := d.Info(); far && err == nil && isLocked(st) {
			locked = filepath.Base(full)
			return fs.SkipAll
		}
		return nil
	})
	look := lookFor(disk, out)
	switch {
	case locked != "":
		return 0, &notDone{why: fmt.Sprintf("`%s` holds `%s`, which is locked, so it can't be taken away from its disk. It can be copied.", name, locked), look: look}
	case keys != "" && keys == filepath.Base(disk):
		return 0, &notDone{why: fmt.Sprintf("`%s` holds a private key, so it doesn't come into the chat's folder.", name), look: look}
	case keys != "" && intoChat:
		return 0, &notDone{why: fmt.Sprintf("`%s` holds `%s`, where keys or passwords are kept, so it doesn't come into the chat's folder. Name the files you need one by one.", name, keys), look: look}
	case keys != "":
		return 0, &notDone{why: fmt.Sprintf("`%s` holds `%s`, where keys, passwords or an app's own data are kept, so it's left alone.", name, keys), look: look}
	case !t.whole && intoChat:
		return 0, &notDone{why: fmt.Sprintf("`%s` is too big to look through before it comes into the chat's folder. Name the files you need.", name), look: look}
	}
	return t.bytes, nil
}

// smallKey says whether a file holds a private key: those are small.
func smallKey(full string, d fs.DirEntry) bool {
	st, err := d.Info()
	return err == nil && st.Mode().IsRegular() && st.Size() < keysMax && holdsKey(full)
}

const keysMax = 256 << 10 // a file with a key in it is small

func smallKeyIn(f *os.File) bool {
	st, err := f.Stat()
	if err != nil || st.Size() >= keysMax {
		return false
	}
	head := make([]byte, 64<<10)
	n, _ := f.ReadAt(head, 0)
	return privateKeyRe.Match(head[:n])
}

// asNamed is a path with its last name as the disk has it: "A.JPG" finds a.jpg on a Mac's disk.
func (p *filePlan) asNamed(full string) string {
	dir, base := filepath.Split(full)
	names, ok := p.names[dir]
	if !ok {
		es, _ := readDir(filepath.Clean(dir))
		for _, e := range es {
			names = append(names, e.Name())
		}
		p.names[dir] = names
	}
	if slices.Contains(names, base) {
		return full
	}
	for _, n := range names {
		if foldPath(n) == foldPath(base) && sameThing(filepath.Join(dir, n), full) {
			return filepath.Join(dir, n)
		}
	}
	return full
}

// newName is why a name can't be given ("" when it can).
func newName(n string) string {
	switch {
	case n == "" || strings.HasPrefix(n, "."):
		return "a name with a dot in front is hidden"
	case strings.ContainsFunc(n, func(r rune) bool {
		return r < 0x20 || r == 0x7f || r == ':' || r == '/' || r == '\\' || unicode.Is(unicode.Cf, r) && r != 0x200d
	}):
		return "it has a character a file's name can't have"
	case len(n) > 250:
		return "the name is too long"
	case n != strings.TrimSpace(n):
		return "a name can't start or end with a space"
	case runtime.GOOS == "windows" && safeEntry(n) == "":
		return "Windows takes no such name"
	}
	return ""
}

func sameThing(a, b string) bool {
	x, e1 := os.Lstat(a)
	y, e2 := os.Lstat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

func emptyFolder(full string) bool {
	es, err := readDir(full)
	return err == nil && !slices.ContainsFunc(es, func(e fs.DirEntry) bool { return !findersOwn(e.Name()) })
}

// otherDevice says whether two places are on different disks. to may not be there yet.
func otherDevice(from, to string) bool {
	if runtime.GOOS == "windows" {
		return !strings.EqualFold(filepath.VolumeName(from), filepath.VolumeName(to))
	}
	f, err := os.Lstat(from)
	if err != nil {
		return false
	}
	st, err := os.Lstat(nearestThere(to))
	if err != nil {
		return false
	}
	a, ok1 := diskNumber(st)
	b, ok2 := diskNumber(f)
	return ok1 && ok2 && a != b
}

// nearestThere is a path, or the nearest folder above it that's there.
func nearestThere(p string) string {
	for {
		if _, err := os.Lstat(p); err == nil || p == filepath.Dir(p) {
			return p
		}
		p = filepath.Dir(p)
	}
}

// room is why the disk can't take it ("" when it can).
func (p *filePlan) room() string {
	type disk struct {
		at   string
		need int64
	}
	var disks []disk
	for _, s := range p.steps {
		if s.bytes == 0 {
			continue
		}
		at := nearestThere(s.to)
		i := slices.IndexFunc(disks, func(d disk) bool { return !otherDevice(d.at, at) })
		if i < 0 {
			disks, i = append(disks, disk{at: at}), len(disks)
		}
		disks[i].need += s.bytes
	}
	for _, d := range disks {
		if most := roomOn(d.at); d.need > most {
			free := diskFreeBytes(d.at)
			why := fmt.Sprintf("there isn't room for it, with %s free on that disk", humanBytes(free))
			if d.need <= free {
				why += fmt.Sprintf(": the last %s stays free", humanBytes(free-most))
				if !otherDevice(homeDir(), d.at) {
					why += ", so that the computer goes on working"
				}
			}
			return why + "."
		}
	}
	return ""
}

// ---------- the question ----------

// outside says whether anything past the chat's folder is touched.
func (p *filePlan) outside() bool { return len(p.needs) > 0 }

// things is how many changes there are, the folders made on the way aside.
func (p *filePlan) things() int {
	n := 0
	for _, s := range p.steps {
		if !s.way {
			n += max(len(s.things), 1)
		}
	}
	return n
}

// counted says the steps in numbers: "move 30, rename 5 and put 2 in the Trash". past: as done.
func counted(steps []fileStep, past bool) string {
	n := map[string]int{}
	for _, s := range steps {
		switch {
		case s.do == "move" && filepath.Dir(s.from) == filepath.Dir(s.to):
			n["rename"]++
		case s.do == "zip":
			n["zip"] += len(s.things)
		case s.do == "folder" && s.way:
			n["way"]++
		default:
			n[s.do]++
		}
	}
	verb := func(now, then string) string { return map[bool]string{false: now, true: then}[past] }
	var out []string
	say := func(kind, now, then, end string) {
		if n[kind] > 0 {
			out = append(out, verb(now, then)+" "+fmt.Sprint(n[kind])+end)
		}
	}
	say("move", "move", "moved", "")
	say("rename", "rename", "renamed", "")
	say("copy", "copy", "copied", "")
	say("zip", "zip", "zipped", "")
	say("unzip", "unzip", "unzipped", "")
	say("trash", "put", "put", " in the Trash")
	if folders := n["folder"]; folders > 0 || len(out) == 0 {
		if folders == 0 {
			folders = n["way"]
		}
		out = append(out, verb("make ", "made ")+countOf(folders, "folder", "folders"))
	}
	return andList(out)
}

// line is one step in words: "Move ~/Downloads/a.jpg to ~/Pictures/a.jpg".
func (s fileStep) line(past bool) string {
	verb := func(now, then string) string { return map[bool]string{false: now, true: then}[past] }
	name, to, short := s.name, s.toName, func(n string) string { return n }
	if !past { // the person reads it, and a model may have picked a name that reads as Chimera's words
		name, to, short = askPath(name), askPath(to), askName
	}
	switch s.do {
	case "move":
		if filepath.Dir(s.from) == filepath.Dir(s.to) {
			return verb("Rename ", "Renamed ") + name + " to " + short(filepath.Base(s.to))
		}
		return verb("Move ", "Moved ") + name + " to " + to
	case "copy":
		return verb("Copy ", "Copied ") + name + " to " + to
	case "trash":
		return "Put " + name + " in the Trash"
	case "folder":
		return verb("Make the folder ", "Made the folder ") + to
	case "zip":
		names := make([]string, 0, 5)
		for _, t := range s.things[:min(len(s.things), 5)] {
			names = append(names, short(t.name))
		}
		what := strings.Join(names, ", ")
		if more := len(s.things) - len(names); more > 0 {
			what += fmt.Sprintf(" and %d more", more)
		}
		return verb("Zip ", "Zipped ") + what + " into " + to
	}
	return verb("Unzip ", "Unzipped ") + name + " to " + to
}

// ask puts the one question for all of it, unless a yes the person gave covers it, and says how it was allowed.
func (p *filePlan) ask(ctx context.Context) (string, error) {
	trash := slices.ContainsFunc(p.steps, func(s fileStep) bool { return s.do == "trash" && s.out }) // asked for each time
	n := p.things()
	a := Ask{Yes: "Do it"}
	var list, way []string
	one := 0
	for i, s := range p.steps {
		if s.way {
			way = append(way, s.line(false))
		} else {
			list, one = append(list, s.line(false)), i
		}
	}
	if n == 1 { // the folders it needs are made first
		a.Title, a.Lines, list = p.single(p.steps[one]), append(way, list...), nil
	} else {
		where := p.whereWord()
		if a.Title = fmt.Sprintf("Change %d things%s?", n, where); counted(p.steps, false) == fmt.Sprintf("put %d in the Trash", n) {
			a.Title = fmt.Sprintf("Put %d things%s in the Trash?", n, strings.Replace(where, " in ", " from ", 1))
		}
		a.Lines = append(a.Lines, upperFirst(counted(p.steps, false))+".")
	}
	say := func(n int, one, more string) {
		if n == 1 {
			a.Lines = append(a.Lines, one)
		} else if n > 1 {
			a.Lines = append(a.Lines, fmt.Sprintf(more, n))
		}
	}
	say(p.taken, "One name is taken, so that one gets a 2 at its end.", "%d names are taken, so those get a number at their end.")
	far := 0
	for _, s := range p.steps {
		if s.far {
			far++
		}
	}
	say(far, "One goes to another disk: copied there first, then taken away here.", "%d go to another disk: copied there first, then taken away here.")
	say(len(p.left), "One more can't be done, and is left out.", "%d more can't be done, and are left out.")
	a.Lines = append(a.Lines, "Nothing is written over, and you can undo it afterwards.")
	if list != nil {
		for _, l := range p.left {
			list = append(list, "Left out: "+askPath(l.name))
		}
		list = append(list, way...) // last: each change says already where it goes
	}
	a.List = list
	return p.put(ctx, a, trash)
}

// single is the question for one change.
func (p *filePlan) single(s fileStep) string {
	base := askName(filepath.Base(firstNonEmpty(s.from, s.to)))
	switch {
	case s.do == "move" && filepath.Dir(s.from) == filepath.Dir(s.to):
		return fmt.Sprintf("Rename %s to %s?", base, askName(filepath.Base(s.to)))
	case s.do == "move":
		return fmt.Sprintf("Move %s to %s?", base, p.folderWord(filepath.Dir(s.to)))
	case s.do == "copy":
		return fmt.Sprintf("Copy %s to %s?", base, p.folderWord(filepath.Dir(s.to)))
	case s.do == "trash":
		return fmt.Sprintf("Put %s in the Trash?", base)
	case s.do == "folder":
		return fmt.Sprintf("Make a folder %s in %s?", base, p.folderWord(filepath.Dir(s.to)))
	case s.do == "zip":
		return fmt.Sprintf("Zip %s?", askName(s.things[0].name))
	}
	return fmt.Sprintf("Unzip %s?", base)
}

// folderWord is a folder in a question: "Pictures", "this chat's folder".
func (p *filePlan) folderWord(full string) string {
	switch {
	case inDir(p.inChat(""), full):
		return "this chat's folder"
	case tellPath(full) == "~":
		return "your home folder"
	}
	return askName(filepath.Base(full))
}

// whereWord is where a list of changes is: " in Downloads", " in Downloads and Pictures".
func (p *filePlan) whereWord() string {
	var dirs []string
	add := func(full string) {
		if full != "" && !inDir(p.inChat(""), full) {
			dirs = append(dirs, filepath.Dir(full))
		}
	}
	for _, s := range p.steps {
		if s.do != "zip" {
			add(s.from)
		}
		for _, t := range s.things {
			add(t.full)
		}
		add(s.to)
	}
	if len(dirs) == 0 {
		return ""
	}
	common := dirs[0]
	for _, d := range dirs[1:] {
		for !inDir(common, d) && common != filepath.Dir(common) {
			common = filepath.Dir(common)
		}
	}
	if !holdsHome(common) && !diskTop(common) {
		return " in " + p.folderWord(common)
	}
	var names []string
	for _, d := range dirs {
		n := "your home folder"
		if rel, ok := strings.CutPrefix(tellPath(d), "~/"); ok { // the first folder in the home folder
			first, _, _ := strings.Cut(rel, "/")
			n = askName(first)
		} else if tellPath(d) != "~" {
			n = askName(filepath.Base(d))
		}
		if !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	if len(names) > 3 {
		return fmt.Sprintf(" in %d folders", len(names))
	}
	return " in " + andList(names)
}

// ---------- doing it ----------

// keysOut leaves out files that hold a private key, in the places that are only opened after the person's yes.
func (p *filePlan) keysOut() {
	p.steps = slices.DeleteFunc(p.steps, func(s fileStep) bool {
		if !s.out || s.dir || s.from == "" || s.do == "zip" || s.do == "unzip" || !macAsksToo(s.from) || !holdsKey(s.from) {
			return false
		}
		p.left = append(p.left, &notDone{name: s.name, why: p.ts.staysClosed(s.name, holdsPrivateKey, s.do != "copy").Error()})
		return true
	})
}

// see looks into what waited for the person's yes, since macOS may ask about its place: what can't go for what's in it
// is left out now.
func (p *filePlan) see(ctx context.Context) {
	past := func(full string) bool { return !inDirFold(p.inChat(""), full) }
	var steps []fileStep
	for _, s := range p.steps {
		if !s.unseen || s.do == "unzip" {
			steps = append(steps, s)
			continue
		}
		s.bytes = 0
		look := func(full, name string) bool {
			n, err := p.inside(ctx, full, name, past(full), past(s.to), s.far)
			if s.bytes += n; err == nil || ctx.Err() != nil {
				return true
			}
			var l *notDone
			if !errors.As(err, &l) {
				l = &notDone{why: err.Error()}
			}
			l.name = name
			p.left = append(p.left, l)
			return false
		}
		if s.do == "zip" {
			s.things = slices.DeleteFunc(slices.Clone(s.things), func(x zipThing) bool { return !look(x.full, p.told(x.full, past(x.full))) })
		} else if !look(s.from, s.name) {
			continue
		}
		if s.do != "zip" || len(s.things) > 0 {
			steps = append(steps, s)
		}
	}
	p.steps = steps
}

// spare drops the folders made only for what's left out by now.
func (p *filePlan) spare() {
	steps := slices.Clone(p.steps)
	p.steps = slices.DeleteFunc(p.steps, func(f fileStep) bool {
		return f.way && !slices.ContainsFunc(steps, func(s fileStep) bool { return !s.way && inDir(f.to, s.to) })
	})
}

func (p *filePlan) run(ctx context.Context, how string) (string, string, bool) {
	ts := p.ts
	p.see(ctx)
	p.keysOut()
	if p.spare(); p.things() == 0 {
		return "Nothing was changed. " + p.leftWords(ctx, 8), "Couldn't change anything: " + p.leftShown(), true
	}
	if why := p.room(); why != "" {
		return "Nothing was changed: " + why, "Couldn't change anything: there isn't room", true
	}
	u := fileUndo{ID: randomID(8), At: time.Now()}
	if ts.permits != nil {
		u.Chat = ts.permits.chat
	}
	keep := func(done []fileStep) {
		if ts.app == nil || ts.app.dataDir == "" || len(u.Steps) == 0 {
			return
		}
		u.Words = upperFirst(counted(done, true))
		if err := ts.app.undos().keep(u); err != nil {
			log.Printf("file-undo.json: %v", err)
			return
		}
		ts.lastUndo = u.ID
	}
	var trouble error
	at, kept := 0, time.Now()
	for i := range p.steps {
		s := &p.steps[i]
		if trouble = ctx.Err(); trouble != nil {
			break
		}
		if len(p.steps) > 3 && i%5 == 0 || s.far || s.do == "copy" || s.do == "zip" || s.do == "unzip" {
			ts.say(fmt.Sprintf("Change %d of %d: %s…", i+1, len(p.steps), shortLine(lowerFirst(s.line(false)), 80)))
		}
		done, err := p.one(ctx, s)
		if s.out && how != "" && (i < 50 || err != nil) { // of a long list the first fifty, and that there were more
			ts.did(s.line(err == nil), how, err != nil)
		}
		if trouble = err; trouble != nil {
			break
		}
		at = i + 1
		if done != nil {
			done.Way = s.way
			u.Steps = append(u.Steps, *done)
			ts.undoneFor, ts.undos, ts.putBack = "", 0, 0 // the next undo is for this
			ts.moved(s)
			if ts.app != nil { // a program from the web stays one under another name, in the Trash and out of a zip
				webMoved(ts.app.dataDir, s.do, s.from, done.To, s.things)
			}
		}
		if len(u.Steps)%25 == 1 || time.Since(kept) > undoEvery {
			keep(p.steps[:at])
			kept = time.Now()
		}
	}
	if at > 50 && how != "" {
		ts.did(fmt.Sprintf("and %d more changes like them (file-undo.json has them)", at-50), how, false)
	}
	did := p.steps[:at]
	keep(did)
	if at == 0 {
		if ctx.Err() != nil {
			return "Stopped: nothing was changed.", "Stopped before anything was changed", true
		}
		why := strings.TrimSuffix(plainly(trouble).Error(), ".")
		return fmt.Sprintf("Nothing was changed. This didn't work: %s: %s.", lowerFirst(p.steps[0].line(false)), why), "Couldn't change anything: " + shortLine(why, 100), true
	}
	words := upperFirst(counted(did, true))
	if p.things() == 1 && trouble == nil {
		words = single(did)
	}
	if slices.ContainsFunc(u.Steps, func(d doneStep) bool { return d.Rest }) {
		words += ", but some of it is still where it was"
	}
	shown := words
	var out strings.Builder
	switch {
	case trouble == nil:
		out.WriteString(words + ".")
	case ctx.Err() != nil:
		fmt.Fprintf(&out, "The person stopped it. Done before that: %s. Not done: %d.", lowerFirst(words), len(p.steps)-at)
		shown = words + ", then you stopped it"
	default:
		why := strings.TrimSuffix(plainly(trouble).Error(), ".")
		fmt.Fprintf(&out, "Stopped at change %d of %d (%s): %s. Done before that: %s. Not done: %d.", at+1, len(p.steps), lowerFirst(p.steps[at].line(false)), why, lowerFirst(words), len(p.steps)-at)
		shown = words + ", then stopped: " + shortLine(why, 80)
	}
	if len(p.notes) > 0 && trouble == nil {
		out.WriteString(" " + upperFirst(strings.Join(p.notes[:min(len(p.notes), 10)], "; ")))
		if more := max(p.taken, len(p.notes)) - 10; more > 0 {
			fmt.Fprintf(&out, "; and %d more", more)
		}
		out.WriteString(".")
	}
	if p.listed { // files the model hasn't named
		out.WriteString(" They were: ")
		for i, s := range did[:min(len(did), 20)] {
			if i > 0 {
				out.WriteString("; ")
			}
			out.WriteString(lowerFirst(s.told()))
		}
		if more := len(did) - 20; more > 0 {
			fmt.Fprintf(&out, "; and %d more", more)
		}
		out.WriteString(".")
	}
	if n := len(p.left); n > 0 {
		fmt.Fprintf(&out, " Left out, %d: %s", n, p.leftWords(ctx, 8))
		if trouble == nil {
			shown += fmt.Sprintf(" (%d left out)", n)
		}
	}
	if p.inPlace > 0 {
		fmt.Fprintf(&out, " Already in place: %d.", p.inPlace)
	}
	if ts.lastUndo != "" {
		out.WriteString(` The person can undo it with the button under this. If they ask you to, call this with the change {"do": "undo"}.`)
	}
	return out.String(), shown, trouble != nil
}

// told is one change done as a model is told of it: its names in backticks, so that it's plain where each of them ends.
func (s fileStep) told() string {
	if s.do == "zip" && len(s.things) > 1 {
		var names []string
		for _, t := range s.things[:min(len(s.things), 5)] {
			names = append(names, "`"+t.name+"`")
		}
		if more := len(s.things) - len(names); more > 0 {
			names = append(names, fmt.Sprintf("%d more", more))
		}
		return "Zipped " + andList(names) + " into `" + s.toName + "`"
	}
	s.way = false
	return single([]fileStep{s})
}

// single is one change done, in words with its paths.
func single(did []fileStep) string {
	for _, s := range did {
		switch {
		case s.way:
			continue
		case s.do == "move" && filepath.Dir(s.from) == filepath.Dir(s.to):
			return fmt.Sprintf("Renamed `%s` to `%s`", s.name, filepath.Base(s.to))
		case s.do == "move":
			return fmt.Sprintf("Moved `%s` to `%s`", s.name, s.toName)
		case s.do == "copy":
			return fmt.Sprintf("Copied `%s` to `%s`", s.name, s.toName)
		case s.do == "trash":
			return fmt.Sprintf("Put `%s` in the Trash", s.name)
		case s.do == "folder":
			return fmt.Sprintf("Made the folder `%s`", s.toName)
		case s.do == "zip":
			return fmt.Sprintf("Zipped `%s` into `%s`", s.things[0].name, s.toName)
		}
		return fmt.Sprintf("Unzipped `%s` to `%s`", s.name, s.toName)
	}
	return upperFirst(counted(did, true))
}

// one makes one change. done is how it's undone, nil when there's nothing to undo.
func (p *filePlan) one(ctx context.Context, s *fileStep) (done *doneStep, err error) {
	if n := p.asNamed(s.from); s.do != "folder" && s.do != "zip" && n != s.from {
		if filepath.Base(s.to) == filepath.Base(s.from) { // it keeps the name the disk has, however the model wrote it
			s.to = filepath.Join(filepath.Dir(s.to), filepath.Base(n))
			s.toName = path.Join(path.Dir(s.toName), filepath.Base(n))
		}
		s.from, s.name = n, path.Join(path.Dir(s.name), filepath.Base(n))
	}
	d := &doneStep{Do: s.do, From: s.from, To: s.to, Dir: s.dir}
	made := func() {
		t, _ := lookOver(ctx, s.to, nil)
		d.Do, d.From, d.Files, d.Bytes, d.Newest = s.do, "", t.files, t.bytes, t.newest
	}
	switch s.do {
	case "folder":
		in, err := holdFolder(filepath.Dir(s.to))
		if err != nil {
			return nil, err
		}
		defer in.close()
		if st, err := in.lstat(filepath.Base(s.to)); err == nil && st.IsDir() {
			return nil, nil
		}
		err = in.mkdir(filepath.Base(s.to), 0o755)
		if err != nil {
			return nil, err
		}
	case "move":
		var too *staysToo
		err := moveThing(ctx, s.from, s.to)
		switch {
		case err != nil && !errors.As(err, &too):
			return nil, err
		case too != nil && too.some:
			d.Rest = true
			p.notes = append(p.notes, fmt.Sprintf("what's left at `%s` couldn't be taken away (%s), and `%s` is the whole one", s.name, too.why, s.toName))
		case too != nil:
			s.do = "copy"
			made()
			p.notes = append(p.notes, fmt.Sprintf("`%s` is a copy: the one it's of couldn't be taken away (%s)", s.toName, too.why))
		}
	case "copy":
		if err := copyThing(ctx, s.from, s.to); err != nil {
			return nil, err
		}
		made()
	case "trash":
		d.Is = noteAt(s.from)
		if d.To, err = putInTrash(ctx, s.from); err != nil {
			return nil, err
		}
		d.At = time.Now()
		return d, nil
	case "zip":
		if err := p.zip(ctx, s); err != nil {
			return nil, err
		}
		made()
	case "unzip":
		if err := p.unzip(ctx, s); err != nil {
			return nil, err
		}
		made()
		d.Was = s.into
	default:
		return nil, errors.New("that can't be done")
	}
	d.Is, d.At = noteAt(s.to), time.Now()
	return d, nil
}

// zip makes a zip. Files that hold keys stay out of it, and what's hidden in the chat's folder.
func (p *filePlan) zip(ctx context.Context, s *fileStep) error {
	ts := p.ts
	keys, hidden, links, own := 0, []string{}, []string{}, ts.own()
	files, err := zipInto(ctx, s.things, s.to, func(full string, f *os.File) bool {
		st, err := os.Lstat(full)
		switch {
		case f == nil && err == nil && st.Mode()&fs.ModeSymlink != 0:
			links = append(links, "`"+shortLine(filepath.Base(full), 80)+"`")
		case ts.shutsTo(full) != "" || f != nil && smallKeyIn(f):
			keys++
		case inDir(own, full) && strings.HasPrefix(filepath.Base(full), "."):
			hidden = append(hidden, "`"+shortLine(relIn(own, full), 80)+"`")
		default:
			return false
		}
		return true
	}, func(n int) { ts.say(fmt.Sprintf("Zipping: %s files so far…", fmtNum(n))) })
	if err != nil {
		return err
	}
	size := int64(0)
	if st, err := os.Lstat(s.to); err == nil {
		size = st.Size()
	}
	p.notes = append(p.notes, fmt.Sprintf("`%s` holds %s (%s)", s.toName, countOf(files, "file", "files"), humanBytes(size)))
	if keys > 0 {
		p.notes = append(p.notes, map[bool]string{true: "one file that holds keys or passwords", false: fmt.Sprintf("%d files that hold keys or passwords", keys)}[keys == 1]+" stayed out of it")
	}
	some := func(all []string) string {
		if n := len(all); n > 5 {
			return fmt.Sprintf("%s and %d more", strings.Join(all[:5], ", "), n-5)
		}
		return andList(all)
	}
	if len(links) > 0 {
		p.notes = append(p.notes, some(links)+" stayed out of it: "+map[bool]string{true: "it's a link", false: "they're links"}[len(links) == 1]+" to something else")
	}
	if len(hidden) > 0 {
		p.notes = append(p.notes, some(hidden)+" stayed out of it: hidden files in the chat's folder are left alone")
	}
	return nil
}

// archiveTop is the one thing at a zip's top, going by its list ("" when there are several, or none).
func archiveTop(full string) (top string) {
	z, err := openZipFile(full)
	if err != nil {
		return ""
	}
	defer z.Close()
	for _, f := range z.File {
		if m := f.Mode(); !m.IsDir() && !m.IsRegular() {
			continue // a link stays in it
		}
		if name := safeEntry(zipName(f)); name != "" && !macFork(name) && hiddenIn(name) == "" {
			t, _, _ := strings.Cut(name, "/")
			if top != "" && t != top {
				return ""
			}
			top = t
		}
	}
	return top
}

// unzip takes an archive out into a hidden folder beside its place first, so half an archive never shows. What the
// tools wouldn't write or read there stays in it: what's hidden, and what holds keys.
func (p *filePlan) unzip(ctx context.Context, s *fileStep) error {
	archive, err := openReal(s.from)
	if err != nil {
		return err
	}
	defer archive.Close()
	in, err := holdFolder(filepath.Dir(s.to))
	if err != nil {
		return err
	}
	defer in.close()
	name := filepath.Base(s.to)
	part := partName(name)
	if err := in.mkdir(part, 0o755); err != nil {
		return err
	}
	defer in.removeAll(part)
	out, err := in.folder(part)
	if err != nil {
		return err
	}
	defer out.close()
	u, err := unpackInto(ctx, archive, out, roomOn(in.dir), func(name string, head []byte) string {
		switch {
		case p.ts.notesFileRefused(name) != "":
			return "agents would read it as your notes"
		case keyName(name):
			return "such a file holds keys or passwords"
		case privateKeyRe.Match(head):
			return holdsPrivateKey[len("it "):]
		}
		return ""
	}, func(n int) { p.ts.say(fmt.Sprintf("Unzipping: %s files so far…", fmtNum(n))) })
	if err != nil {
		return err
	}
	if s.into { // what's there has nothing in it
		if was, err := in.folder(name); err == nil {
			_, _ = was.empty(true)
			was.close()
		}
		if err := in.remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	lift := ""
	if s.lift != "" && len(u.tops) == 1 {
		if st, e := out.lstat(u.tops[0]); u.tops[0] == s.lift || s.unseen && e == nil && st.IsDir() {
			lift = u.tops[0]
		}
	}
	if lift != "" {
		err = out.put(lift, in, name)
	} else {
		out.close() // Windows moves no folder that's open
		err = in.put(part, in, name)
	}
	if err != nil {
		return err
	}
	p.notes = append(p.notes, fmt.Sprintf("`%s` holds %s (%s)", s.toName, countOf(u.files, "file", "files"), humanBytes(u.bytes)))
	if left := u.leftWords(); left != "" {
		p.notes = append(p.notes, left)
	}
	if u.runs > 0 {
		p.notes = append(p.notes, map[bool]string{true: "one file in it says it's a program, and isn't made one here", false: fmt.Sprintf("%d files in it say they're programs, and aren't made ones here", u.runs)}[u.runs == 1]+": the person can unzip it themselves for that")
	}
	return nil
}

// moved keeps what the model wrote or read whole known by its new name, for the rest of the reply and, of what it
// wrote, the chat (ToolCall.Saved), and what the reply shows of what it made.
func (ts *toolSet) moved(s *fileStep) {
	switch s.do {
	case "zip":
		ts.forThem(s.to)
	case "trash":
		ts.made = slices.DeleteFunc(ts.made, func(m string) bool { return inDir(s.from, m) })
	case "move":
		for i, m := range ts.made {
			if inDir(s.from, m) {
				ts.made[i] = s.to + strings.TrimPrefix(m, s.from)
			}
		}
	}
	if s.do != "move" {
		return
	}
	if root, err := filepath.EvalSymlinks(ts.folder); err == nil && ts.folder != "" && inDir(root, s.from) && inDir(root, s.to) {
		ts.jobs.moved(relIn(root, s.from), relIn(root, s.to))
	}
	named := func(full string) string {
		if root, err := filepath.EvalSymlinks(ts.folder); err == nil && ts.folder != "" && inDir(root, full) {
			return relIn(root, full)
		}
		return full
	}
	was, now := strings.ToLower(named(s.from)), named(s.to)
	// went is a file's new name, of the one that moved or, when that's a folder, of one in it. ("research" went into
	// "build" on Dec 24 2026, and from then on a book's sources weren't known for what its helpers had written.)
	went := func(at string) (string, bool) {
		if s.dir && strings.HasPrefix(at, was+"/") || !s.dir && at == was {
			return now + at[len(was):], true
		}
		return "", false
	}
	for _, at := range slices.Collect(maps.Keys(ts.readFull)) {
		if to, ok := went(at); ok {
			sum := ts.readFull[at]
			delete(ts.readFull, at)
			ts.readFull[strings.ToLower(to)] = sum
		}
	}
	for _, at := range slices.Collect(maps.Keys(ts.wrote)) {
		if to, ok := went(at); ok {
			sum := ts.wrote[at]
			delete(ts.wrote, at)
			ts.wrote[strings.ToLower(to)] = sum
			if ts.lastSaved == nil {
				ts.lastSaved = map[string]string{}
			}
			ts.lastSaved[to] = sum
		}
	}
}

// ---------- undo, in words ----------

// lastChange is the chat's last change that isn't undone yet, and a later one that's passed over (newest).
func (ts *toolSet) lastChange(ctx context.Context) (u, passed fileUndo) {
	if ts.app != nil && ts.permits != nil && ts.permits.chat != "" {
		u, passed = ts.app.undos().newest(ctx, ts.permits.chat)
	}
	return u, passed
}

// undoAsked undoes the chat's last change, and the ones before it as far as the person plainly asked for that. n is
// how many undos the call has: some models give one for each file of a change, and small ones ask once more to be sure.
func (ts *toolSet) undoAsked(ctx context.Context, n int) (string, string, bool) {
	if ts.inOllama && ts.undos > 0 && !ts.undoesMore() {
		return "Not run: the last change is undone already, by your call before this one, and that's what they asked for. If they want the change before it undone too, they can ask for that next.",
			"Not run: the last change was undone already", true
	}
	res, shown, bad := ts.undoLast(ctx)
	for ; n > 1 && !bad && ctx.Err() == nil; n-- {
		before, passed := ts.lastChange(ctx)
		if before.ID == passed.ID { // none, or one that nothing more of can go back
			return res + " There's nothing more to undo in this chat.", shown, false
		}
		if !ts.undoesMore() {
			return res + fmt.Sprintf(` Only the last change was undone. There's one before it (%s): if they want that undone too, call organize_files again with changes [{"do": "undo"}].`, lowerFirst(before.Words)), shown, false
		}
		said, line, wrong := ts.undoLast(ctx)
		res, shown = res+" "+said, shown+" "+strings.Replace(line, "the last change", "the one before it", 1)
		if wrong {
			break
		}
	}
	return res, shown, bad
}

// undoLast puts back what the chat's last call did, for a model whose person asks for that. What's past the chat's
// folder is asked for, and one from before something else was changed: the person may mean that.
func (ts *toolSet) undoLast(ctx context.Context) (string, string, bool) {
	u, passed := ts.lastChange(ctx)
	if u.ID == "" {
		return "There's nothing to undo in this chat.", "Nothing to undo", true
	}
	if u.ID == passed.ID {
		passed = fileUndo{}
	}
	p, how := &filePlan{oneAsk: oneAsk{ts: ts}}, ""
	for _, d := range u.Steps {
		if d.Do == "trash" {
			d.To = ""
		}
		for _, at := range []string{d.From, d.To} {
			if at != "" && !inDirFold(p.inChat(""), at) {
				p.need(at, "change")
			}
		}
	}
	ask := Ask{Title: "Undo the last change to your files?", Lines: []string{u.Words + ".", "Chimera puts back what hasn't been changed since."}, Yes: "Undo it"}
	since, left := ts.changedSince(u.ID), ""
	var later []string
	if passed.ID != "" {
		left = lowerFirst(passed.Words)
		later = append(later, left+" (what's left of that can't go back now)")
	}
	if since != "" {
		later = append(later, since)
	}
	which := "the last"
	if len(later) > 0 {
		which = "an earlier"
		ask.Title = "Undo an earlier change to your files?"
		ask.Lines = []string{u.Words + ", " + whenWords(u.At, time.Now()) + ".", "Changed after that: " + strings.Join(later, ", and ") + ". That stays as it is.", ask.Lines[1]}
	}
	meant := since == "" && ts.undos > 0 && ts.undoesMore() // they asked for more than the last, and this comes next
	if len(later) > 0 && !meant || slices.ContainsFunc(p.needs, func(g Grant) bool { return !p.allowed(g) }) {
		var err error
		if how, err = ts.allow(ctx, Grant{What: "undo " + u.ID}, ask); err != nil {
			res := err.Error()
			switch {
			case since != "":
				res += " What was changed last is something else (" + since + "): this doesn't undo it. If they mean that, change it back with the tool that changed it."
			case left != "":
				res += " What was changed last is something else (" + left + "), and nothing more of that can go back now."
			}
			return res, "Didn't undo " + which + " change" + whyShown(err), true
		}
	} else if len(p.needs) > 0 {
		how = "allowed before"
	}
	back, err := ts.app.undos().undo(ctx, u.ID)
	if err != nil {
		return err.Error(), "Couldn't undo the last change", true
	}
	ts.undos, ts.putBack = ts.undos+1, ts.putBack+back.Back
	if how != "" {
		ts.did("Undid: "+lowerFirst(u.Words), how, back.Back == 0)
	}
	if back.Back == 0 {
		return back.told(), "Couldn't undo " + which + " change: " + lowerFirst(back.words()), true
	}
	res := "Undone: " + lowerFirst(u.Words) + ". " + back.told()
	if left != "" {
		res += " What's left of a later change (" + left + ") stays as it is: none of it can go back now."
	}
	return res, "Undid " + which + " change: " + lowerFirst(back.words()), false
}

// fileChange is what a call of a chat changed in files: the page's line for it, and how it's undone ("": not by
// organize_files).
type fileChange struct {
	Shown string `json:"shown"`
	Undo  string `json:"undo,omitempty"`
}

func (c fileChange) words() string {
	return lowerFirst(shortLine(strings.ReplaceAll(c.Shown, "`", ""), 100))
}

// changeOf is a call's, false for one that changed no file.
func changeOf(c ToolCall) (fileChange, bool) {
	changed := c.Undo != ""
	switch {
	case changed || c.Error:
	case c.Name == "run_command":
		changed = !strings.Contains(c.Result, noFilesChanged)
	default:
		changed = c.File != "" || len(c.Saved) > 0 || c.Name == "run_script" && strings.Contains(c.Result, scriptMadeFiles)
	}
	shown := c.Shown
	if c.File == "" && len(c.Saved) > 0 { // its jobs' files, which came while it did something else
		shown = "Saved " + andList(slices.Sorted(maps.Keys(c.Saved)))
	}
	return fileChange{shown, c.Undo}, changed
}

// changesIn are the changes a chat's replies made to files, in order.
func changesIn(msgs []SessionMessage) (out []fileChange) {
	for _, m := range msgs {
		out = append(out, m.Undos...)
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				if n, ok := changeOf(c); ok {
					out = append(out, n)
				}
			}
		}
	}
	return out
}

// leftToUndo are the changes of replies that go from their chat (one is written again, or a message before them is
// changed), from the first on that can still be put back. The reply in their place keeps them: the Undo stays in the
// chat, and what was done after it is known.
func (a *App) leftToUndo(gone []SessionMessage) []fileChange {
	all := changesIn(gone)
	if !slices.ContainsFunc(all, func(c fileChange) bool { return c.Undo != "" }) {
		return nil
	}
	open, _ := a.undos().state()
	still := func(c fileChange) bool { return slices.Contains(open, c.Undo) }
	first := slices.IndexFunc(all, still)
	if first < 0 {
		return nil
	}
	return slices.DeleteFunc(all[first:], func(c fileChange) bool { return c.Undo != "" && !still(c) })
}

// changedSince is the newest change the chat made to files after one that organize_files undoes ("" for none).
func (ts *toolSet) changedSince(undo string) string {
	for _, c := range slices.Backward(ts.changes) {
		if c.Undo == undo {
			break
		}
		if c.Undo == "" {
			return c.words()
		}
	}
	return ""
}
