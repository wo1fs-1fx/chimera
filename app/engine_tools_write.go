package main

// write_file (tool set 2, the user's pick on Nov 27): an engine's model creates or
// changes a file in the chat's folder itself, instead of printing it for Save files.
// It goes by Save files' rules (save_files.go): a path inside the folder as written,
// never renamed to fit, no hidden files, no link out of the folder on the way, no
// folder or link in the way, a .bat or .cmd with Windows line ends, written whole
// through a hidden file beside it, and nothing made runnable. A version it replaces
// or adds to is kept first, outside the folder, in Chimera's data folder
// (write-history/, by folder), so the person can get it back.
//
// Since Nov 29 (the user's yes, after Qwen3.8 Flash Next's game tests lost 10 and 12
// minutes of writing to refusals): a chat with no folder gets one, as Save files and
// attachments make one, and a file the model wrote in this chat, unchanged since, is
// written over without mode replace. Anyone else's file still needs replace.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	writeMax        = 2 << 20   // bytes one write may hold
	writeOldMax     = 256 << 20 // and the biggest file one may replace or add to
	writesMax       = 200       // writes in one reply
	writeHistoryMax = 400       // versions kept for one folder; the oldest go first, but for two of each file (keepVersion)
)

func (ts *toolSet) write(ctx context.Context, a toolArgs) (string, string, bool) {
	p := strings.TrimSpace(a.Path)
	if p == "" {
		return "Say which file: write_file needs its path in the chat's folder.", "Asked to write a file without saying which", true
	}
	p = ts.asRead(p)
	shownP := "`" + p + "`"
	if why := ts.notesFileRefused(p); why != "" {
		return fmt.Sprintf("`%s` wasn't written: %s", p, why), "Didn't write " + shownP + ": a notes file, which a model writes only when you ask for it by name", true
	}
	outside := "" // where it goes past the chat's folder, from tool set 13 on (engine_tools_desk_where.go)
	if ts.set >= toolSetDesk {
		_, outside = ts.leads(p)
	}
	if !a.gave["content"] && a.gave != nil {
		return "Nothing was written: write_file needs content, what goes in the file.", "Couldn't write " + shownP + ": it gave nothing to write", true
	}
	if ts.folder == "" && outside == "" && ts.makeFolder == nil {
		return "This chat has no folder yet, so there's nowhere to write: the person can pick one (Session, Folder) or attach files, which makes one. " +
				"Until then, put each file in its own fenced code block with its path in backticks on the line above, and Chimera offers to save them.",
			"Couldn't write " + shownP + ": the chat has no folder", true
	}
	ts.writes++
	if ts.writes > writesMax {
		return fmt.Sprintf("Not written: this reply has written %d files, the most one reply can. Say what's left to write.", writesMax),
			"Not written: the most writes one reply can make", true
	}
	mode := strings.ToLower(strings.TrimSpace(a.Mode))
	switch mode {
	case "", "create", "new", "write":
		mode = "create"
	case "replace", "overwrite":
		mode = "replace"
	case "append", "add":
		mode = "append"
	default:
		return fmt.Sprintf("%q isn't a mode write_file has: use create, replace or append.", a.Mode), "Couldn't write " + shownP, true
	}
	if len(a.Content) > writeMax {
		return fmt.Sprintf("That's %s, over the %s one write can hold: write the file in parts (create, then append).", humanBytes(int64(len(a.Content))), humanBytes(writeMax)),
			"Couldn't write " + shownP + ": too big", true
	}
	if why := falseDocument(p, a.Content); why != "" {
		return why, "Didn't write " + shownP + ": plain text under that name would be a broken document", true
	}
	made := ""
	if ts.folder == "" && outside == "" {
		folder, err := ts.makeFolder()
		if err != nil {
			return fmt.Sprintf("This chat has no folder, and Chimera couldn't make one for it (%v), so nothing was written. "+
					"Put each file in its own fenced code block with its path in backticks on the line above instead, and Chimera offers to save them.", err),
				"Couldn't write " + shownP + ": the chat has no folder", true
		}
		ts.folder, made = folder, folder
	}
	does := map[string]string{"replace": "write over", "append": "add to"}[mode] // with one that's there (question)
	if at := strings.ToLower(firmPath(outside)); mode == "create" && firstOf(ts.wrote[at], ts.readFull[at]) != "" {
		does = "write over" // one it has read or written: it may without saying so
	}
	to, tell, shown, bad := ts.writeTarget(ctx, p, outside, firstOf(does, "write")+" "+thisFile)
	if bad {
		return tell, shown, true
	}
	rel, root, dst, err := to.name, to.root, to.dst, error(nil)
	shownP = "`" + rel + "`"
	if why := ts.notesFileRefused(filepath.Base(dst)); why != "" { // by the name it has there, however it was written
		return fmt.Sprintf("`%s` wasn't written: %s", rel, why), "Didn't write " + shownP + ": a notes file, which a model writes only when you ask for it by name", true
	}
	if other := caseTwin(dst); other != "" {
		return fmt.Sprintf("`%s` can't be written: there's already `%s` beside it, whose name differs only in capitals, and on this computer's disk they'd be the same file. Use that name, or another.",
			rel, path.Join(path.Dir(rel), other)), "Couldn't write " + shownP + ": a name like it is there", true
	}
	var old []byte
	exists, perm := false, os.FileMode(0o644)
	if st, err := os.Lstat(dst); err == nil {
		if !st.Mode().IsRegular() {
			return fmt.Sprintf("`%s` can't be written: there's a folder or a link by that name.", rel), "Couldn't write " + shownP, true
		}
		if st.Size() > writeOldMax { // its old version is kept first, and read for it
			return fmt.Sprintf("`%s` is there and holds %s, too much for Chimera to keep its old version, so it wasn't changed. Use another name.", rel, humanBytes(st.Size())), "Didn't write " + shownP + ": too big a file is there", true
		}
		if old, err = readFile(dst); err != nil {
			return fmt.Sprintf("`%s` is there but can't be read, so it wasn't changed: %s.%s", rel, osWords(err), macDoor(dst, err)), "Couldn't write " + shownP, true
		}
		exists, perm = true, st.Mode().Perm()
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Sprintf("`%s` can't be looked at: %s.", rel, osWords(err)), "Couldn't write " + shownP, true
	}
	mine := exists && ts.wrote[strings.ToLower(to.file)] == bytesSum(old)
	if exists && !mine && mode == "create" && madeKinds[extOf(rel)] != "" {
		return documentThere(rel, int64(len(old))), "Didn't write " + shownP + ": it's already there", true
	}
	if why := ts.notRead(to); why != "" { // made up, instead of read (engine_tools_meant.go)
		return why, "Didn't write " + shownP + " yet: it hadn't read what it's from", true
	}
	doc, tell, shown, bad := ts.documentFrom(ctx, to, a.Content, mode == "append" && exists) // a Word file, a PDF (engine_tools_documents.go)
	if bad {
		return tell, shown, true
	}
	own := false // the model's own file, as it left it: written over without mode replace
	if exists && mode == "create" {
		sum, was := ts.wrote[strings.ToLower(to.file)]
		switch {
		case was && sum == bytesSum(old):
			mode, own = "replace", true
		case ts.readFull[strings.ToLower(to.file)] == bytesSum(old): // it has just read all of it: it knows what it writes over
			mode = "replace"
		case was:
			return fmt.Sprintf("`%s` has changed since you wrote it (%s, %s now): someone else changed it, so it wasn't written over. Read it first, then write it with mode replace to write over it (Chimera keeps the old version)%s.",
				rel, countOf(lineCount(old), "line", "lines"), humanBytes(int64(len(old))), ts.orEdit()), "Didn't write " + shownP + ": it has changed since", true
		default:
			return fmt.Sprintf("`%s` is already there (%s, %s): write it with mode replace to write over it (Chimera keeps the old version), or append to add to its end%s. Read it first if you haven't.",
				rel, countOf(lineCount(old), "line", "lines"), humanBytes(int64(len(old))), ts.orEdit()), "Didn't write " + shownP + ": it's already there", true
		}
	}
	content := a.Content
	if low := strings.ToLower(rel); strings.HasSuffix(low, ".bat") || strings.HasSuffix(low, ".cmd") {
		content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\n", "\r\n") // Windows' own line ends
	}
	data := []byte(content)
	if doc != nil {
		data = doc.data
	}
	if mode == "append" && exists {
		if ts.set >= toolSetDesk {
			data = []byte(onItsOwnLine(old, content))
		}
		if ts.set >= toolSetDesk && givesAllOfIt(old, content) { // the whole file again, with something more: not twice
			mode, data = "replace", []byte(content)
		} else {
			data = append(append([]byte(nil), old...), data...)
		}
	}
	if exists && string(old) == string(data) {
		ts.left(to.file, data)
		size := countOf(lineCount(old), "line", "lines")
		if doc != nil {
			size = humanBytes(int64(len(old)))
		}
		return fmt.Sprintf("`%s` already holds exactly that (%s), so nothing changed.", rel, size),
			"Wrote " + shownP + ": unchanged", false
	}
	kept := ""
	if exists {
		if kept, err = ts.keepVersion(root, to.rel, old); err != nil {
			return fmt.Sprintf("`%s` wasn't changed: Chimera couldn't keep its old version first (%s).", rel, osWords(err)), "Couldn't write " + shownP, true
		}
	}
	if !exists {
		if outside != "" {
			err = makeFolder(root)
		} else {
			dst, err = saveTarget(root, to.rel, true)
		}
		if err != nil {
			return fmt.Sprintf("`%s` can't be written: %s.", rel, osWords(err)), "Couldn't write " + shownP, true
		}
	}
	// A new file is 0644; a replaced one keeps its own mode. Nothing is made runnable.
	to.dst = dst
	if err := ts.save(to, data, perm, exists); err != nil {
		return fmt.Sprintf("`%s` couldn't be written: %s.%s", rel, osWords(err), macDoor(dst, err)), "Couldn't write " + shownP + ": " + osWords(err), true
	}
	ts.left(to.file, data)
	lines := lineCount(data)
	size := humanBytes(int64(len(data)))
	in := " in this chat's folder"
	if outside != "" {
		in = ""
	}
	var out string
	switch {
	case doc != nil:
		out, shown = documentWrote(doc, rel, in, exists, mine)
		ts.forThem(dst)
	case !exists && mode != "create":
		out = fmt.Sprintf("Wrote `%s`"+in+": it wasn't there, so it's a new file, %s (%s).", rel, countOf(lines, "line", "lines"), size)
		shown = fmt.Sprintf("Wrote %s (new, %s)", shownP, countOf(lines, "line", "lines"))
	case !exists:
		out = fmt.Sprintf("Wrote `%s`"+in+": a new file, %s (%s).", rel, countOf(lines, "line", "lines"), size)
		shown = fmt.Sprintf("Wrote %s (new, %s)", shownP, countOf(lines, "line", "lines"))
	case mode == "append":
		added := lineCount([]byte(content))
		out = fmt.Sprintf("Added %s to the end of `%s`: it's %s now (%s).", countOf(added, "line", "lines"), rel, countOf(lines, "line", "lines"), size)
		shown = fmt.Sprintf("Added to %s (%s)", shownP, countOf(added, "line", "lines"))
	case own:
		out = fmt.Sprintf("Replaced `%s`, which you wrote in this chat and nobody has changed since: it was %s, it's %s now (%s).",
			rel, countOf(lineCount(old), "line", "lines"), countOf(lines, "line", "lines"), size)
		shown = fmt.Sprintf("Replaced %s (%s)", shownP, countOf(lines, "line", "lines"))
	default:
		out = fmt.Sprintf("Replaced `%s`: it was %s, it's %s now (%s).", rel, countOf(lineCount(old), "line", "lines"), countOf(lines, "line", "lines"), size)
		shown = fmt.Sprintf("Replaced %s (%s)", shownP, countOf(lines, "line", "lines"))
	}
	if ts.set >= toolSetDesk && exists && mode == "replace" && doc == nil {
		out += changedLines(old, data)
	}
	if kept != "" {
		out += ts.keptWords(kept)
	}
	out += ts.pageShown(to)
	if made != "" { // the path ends its sentence: ", where its pages run from" was taken for a part of the folder's name
		out += " This chat had no folder, so Chimera made one, and everything you write by its name alone goes there: `" + tellPath(made) + "`."
		shown += ", in the chat's new folder"
	}
	return out, shown, false
}

// asRead is a path as it will be read, so what's checked by its name (a notes file, a document) is what's written.
func (ts *toolSet) asRead(p string) string {
	if ts.set >= toolSetDesk {
		return tidyPath(p)
	}
	return strings.TrimSpace(strings.Trim(p, "`\"'")) // cleanToolPath takes the same off
}

// writeOver changes a file of the person's own in its place, rather than putting a new one there as writeSaved
// does: its tags, its dates and who may open it stay with it. When it can't be written whole, what it held is
// put back (its old version is kept besides).
func writeOver(dst string, data []byte) error {
	in, err := holdFolder(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer in.close()
	f, err := in.openAs(filepath.Base(dst), os.O_RDWR) // nothing in it changes until it's known to be that file
	if err != nil {
		return err
	}
	old, err := io.ReadAll(f)
	if err == nil {
		put := func(b []byte) error {
			err := f.Truncate(0)
			if err == nil {
				_, err = f.WriteAt(b, 0)
			}
			return errors.Join(err, f.Sync())
		}
		if err = put(data); err != nil {
			_ = put(old)
		}
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return err
}

// writeTo is the file a write or an edit goes to.
type writeTo struct {
	name string // as the model and the page are told it
	root string // the folder its old versions are kept by: the chat's, or past it the file's own
	rel  string // its path there
	dst  string // on the disk
	file string // as the chat keeps it (left): its path in the chat's folder, or past it the full one
	past bool   // past the chat's folder
}

// save puts data in the file; there says it was there before.
func (ts *toolSet) save(to writeTo, data []byte, mode os.FileMode, there bool) error {
	return ts.app.savedOver(to.dst, func() error {
		if to.past && there {
			return writeOver(to.dst, data)
		}
		return writeReal(to.dst, data, mode)
	})
}

// writeTarget is where write_file writes: in the chat's folder by Save files' rules, or past it (outside, its
// full path) once the person allows it: does is what the question says of it. bad: it can't, and tell and shown say why.
func (ts *toolSet) writeTarget(ctx context.Context, p, outside, does string) (to writeTo, tell, shown string, bad bool) {
	shownP := "`" + p + "`"
	if outside != "" {
		pl, err := ts.past(ctx, outside, wants{kind: "change", does: does, make: true})
		if err != nil {
			return to, err.Error(), "Couldn't write `" + pl.name + "`" + whyShown(err), true
		}
		if pl.missing {
			if _, err := cleanSavePath(filepath.Base(pl.full)); err != nil {
				return to, fmt.Sprintf("`%s` can't be written: %s.", pl.name, err), "Couldn't write `" + pl.name + "`", true
			}
		}
		return writeTo{name: pl.name, root: filepath.Dir(pl.full), rel: filepath.Base(pl.full), dst: pl.full, file: pl.full, past: true}, "", "", false
	}
	rel, err := cleanToolPath(ts.folder, p)
	if ts.set >= toolSetDesk {
		rel, _ = ts.leads(p)
		if r, ok := ts.sameInside(rel); ok { // there, under a name written another way
			rel, err = r, nil
		}
	}
	if err == nil {
		rel, err = cleanSavePath(rel)
	}
	if err != nil {
		if errors.Is(err, errOutside) {
			err = errors.New("it's outside this chat's folder")
		}
		if ts.set >= toolSetDesk {
			return to, fmt.Sprintf("`%s` can't be written: %s.", p, err), "Couldn't write " + shownP, true
		}
		return to, fmt.Sprintf("`%s` can't be written: %s. write_file writes only inside this chat's folder (`%s`), by a path like `src/main.js`.", p, err, ts.folder),
			"Couldn't write " + shownP, true
	}
	shownP = "`" + rel + "`"
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return to, fmt.Sprintf("This chat's folder (`%s`) isn't there any more, so nothing was written.", ts.folder), "Couldn't write " + shownP + ": the chat's folder isn't there any more", true
	}
	dst, err := saveTarget(root, rel, false)
	if err == nil && ts.set >= toolSetDesk {
		if why := ts.closedHere(dst); why != "" {
			err = errors.New(why)
		}
	}
	if err != nil {
		return to, fmt.Sprintf("`%s` can't be written: %s.", rel, err), "Couldn't write " + shownP, true
	}
	return writeTo{name: rel, root: root, rel: rel, dst: dst, file: rel}, "", "", false
}

// left keeps what the model has just left in a file: on the call (ToolCall.File and
// Sum) and for the rest of the reply (ts.wrote). file is its path in the chat's folder, or
// past it its full one.
func (ts *toolSet) left(file string, data []byte) {
	sum := bytesSum(data)
	ts.lastFile, ts.lastSum = file, sum
	if ts.wrote == nil {
		ts.wrote = map[string]string{}
	}
	ts.wrote[strings.ToLower(file)] = sum
}

// sawWhole keeps that the model has read all of a file, as it is now: it may write over it without saying
// replace (small models lost a round, and once 12,000 tokens of thinking, to that refusal).
func (ts *toolSet) sawWhole(pl place) {
	if ts.set < toolSetDesk {
		return
	}
	file := pl.rel
	if pl.outside {
		file = pl.full
	}
	if ts.readFull == nil {
		ts.readFull = map[string]string{}
	}
	ts.readFull[strings.ToLower(file)] = fileSum(pl.full)
}

// keptWords says where a file's old version is.
func (ts *toolSet) keptWords(kept string) string {
	if ts.set >= toolSetDesk {
		return " Its old version is kept for the person, at `" + tellPath(kept) + "`."
	}
	return " Its old version is kept for the person outside the chat's folder, at `" + kept + "`."
}

// orEdit points to edit_file, for a chat whose tools have it.
func (ts *toolSet) orEdit() string {
	if ts.has("edit_file") {
		return ", or change only what needs changing with edit_file"
	}
	return ""
}

// bytesSum is a file's bytes as ToolCall.Sum keeps them: a SHA-256 in hex.
func bytesSum(data []byte) string {
	s := sha256.Sum256(data)
	return hex.EncodeToString(s[:])
}

// caseTwin is another entry beside dst whose name differs from its own only in
// capitals ("" when there's none). Most Mac disks don't tell those apart, so writing
// one would write over the other (and rename it).
func caseTwin(dst string) string {
	entries, err := readDir(filepath.Dir(dst))
	if err != nil {
		return ""
	}
	base := filepath.Base(dst)
	for _, e := range entries {
		if n := e.Name(); n != base && strings.EqualFold(n, base) {
			return n
		}
	}
	return ""
}

// writeHistoryDir is where the versions write_file replaced are kept for a folder:
// in Chimera's data folder, by a short hash of the folder's path and its name.
func (ts *toolSet) writeHistoryDir(root string) string {
	base := os.TempDir()
	if ts.app != nil && ts.app.dataDir != "" {
		base = ts.app.dataDir
	}
	sum := sha256.Sum256([]byte(root))
	name := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < ' ' {
			return '-'
		}
		return r
	}, filepath.Base(root))
	if len(name) > 40 {
		name = name[:40]
	}
	return filepath.Join(base, "write-history", hex.EncodeToString(sum[:6])+"-"+strings.TrimLeft(name, "."))
}

// keepVersion keeps a file's old bytes before write_file changes it, numbered, and
// says where. The oldest go once a folder has writeHistoryMax, which one reply can make
// (ollama_goes_on.go). Two of each file stay: the first, which is how it was before anything
// here changed it, and what it held as this reply began to. Those may be the person's own.
func (ts *toolSet) keepVersion(root, rel string, old []byte) (string, error) {
	ts.keepEarlier(rel, old)
	dir := ts.writeHistoryDir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	entries, _ := os.ReadDir(dir)
	var nums []int
	for _, e := range entries {
		if n, err := strconv.Atoi(strings.SplitN(e.Name(), "-", 2)[0]); err == nil {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	next := 1
	if len(nums) > 0 {
		next = nums[len(nums)-1] + 1
	}
	flat := strings.ReplaceAll(rel, "/", "__")
	name := fmt.Sprintf("%04d-%s-%s", next, time.Now().Format("20060102-150405"), flat)
	dst := filepath.Join(dir, name)
	if err := writeSaved(dst, old, 0o644); err != nil {
		return "", err
	}
	ts.lastFrom, ts.lastKept = bytesSum(old), dst
	if ts.asFound == nil {
		ts.asFound = map[string]string{}
	}
	if at := filepath.Join(dir, flat); ts.asFound[at] == "" {
		ts.asFound[at] = name
	}
	if extra := len(entries) + 1 - writeHistoryMax; extra > 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names) // numbered with leading zeros: oldest first
		had := map[string]bool{}
		for _, n := range names {
			parts := strings.SplitN(n, "-", 4)
			of := parts[len(parts)-1] // the file, behind the number, the day and the time
			if extra > 0 && had[of] && ts.asFound[filepath.Join(dir, of)] != n {
				os.Remove(filepath.Join(dir, n))
				extra--
			}
			had[of] = true
		}
	}
	return dst, nil
}
