package main

// edit_file (tool set 4, Nov 29, the user's yes): an engine's model changes part of a
// text file in the chat's folder by swapping an exact stretch of it (old_string) for
// new text, instead of writing the whole file again. Qwen3.8 Flash Next, writing at
// about 14 tokens a second, took 11 minutes to write a 31 KB game again for a
// four-line fix. It goes by write_file's rules (engine_tools_write.go): only inside
// the chat's folder, by Save files' paths, written whole through a hidden file beside
// it, its mode kept, and its old version kept first in Chimera's write history.
//
// old_string has to be found once, unless replace_all says every place. When it isn't
// found as it is, the spaces and tabs at the ends of lines are left out of both and it
// is looked for again, since models copy lines without them; past that nothing is
// guessed, and the reply says where its first line is, if anywhere.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

func (ts *toolSet) edit(ctx context.Context, a toolArgs) (string, string, bool) {
	p, _ := sourceOf(a.Path)
	if p == "" {
		return "Say which file: edit_file needs its path in the chat's folder.", "Asked to change a file without saying which", true
	}
	p = ts.asRead(p)
	shownP := "`" + p + "`"
	if why := ts.notesFileRefused(p); why != "" {
		return fmt.Sprintf("`%s` wasn't changed: %s", p, why), "Didn't change " + shownP + ": a notes file, which a model changes only when you ask for it by name", true
	}
	outside := "" // a file past the chat's folder, from tool set 13 on (engine_tools_desk_where.go)
	if ts.set >= toolSetDesk {
		_, outside = ts.leads(p)
	}
	if ts.folder == "" && outside == "" {
		return "This chat has no folder yet, so there's no file to change: write it whole with write_file first (that makes the chat its folder).",
			"Couldn't change " + shownP + ": the chat has no folder", true
	}
	many, bad := ts.editsArg(a)
	if bad != "" {
		return bad, "Couldn't read the changes to " + shownP, true
	}
	if len(many) == 0 && a.OldString == "" {
		if ts.set >= toolSetDesk && a.NewString != "" {
			return "Nothing was changed: old_string is empty. To add this at the end of the file, call write_file with mode append and only what's new as its content. To change something, give as old_string the text that's there now.",
				"Couldn't change " + shownP + ": nothing to find", true
		}
		return "Say what to change: old_string is the text to find in the file, exactly as it is there. To write a whole file, use write_file.",
			"Couldn't change " + shownP + ": nothing to find", true
	}
	if len(many) == 0 && a.OldString == a.NewString {
		return "old_string and new_string are the same, so there's nothing to change.", "Didn't change " + shownP + ": nothing to change", true
	}
	ts.writes++
	if ts.writes > writesMax {
		return fmt.Sprintf("Not changed: this reply has written or changed files %d times, the most one reply can. Say what's left to change.", writesMax),
			"Not changed: the most writes one reply can make", true
	}
	to, tell, shown, notThere := ts.editTarget(ctx, p, outside)
	if notThere {
		return tell, shown, true
	}
	rel, root, dst := to.name, to.root, to.dst
	shownP = "`" + rel + "`"
	if why := ts.notesFileRefused(filepath.Base(dst)); why != "" { // by the name it has there, however it was written
		return fmt.Sprintf("`%s` wasn't changed: %s", rel, why), "Didn't change " + shownP + ": a notes file, which a model changes only when you ask for it by name", true
	}
	st, err := os.Lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		near := ""
		if ts.set >= toolSetDesk {
			near = ts.nearHere(ctx, root, filepath.Base(dst), func(p string) string { return relIn(root, p) })
		} else if names := nearNames(root, rel); len(names) > 0 {
			near = " Files with names like it: " + strings.Join(names, ", ") + "."
		}
		return fmt.Sprintf("There's no `%s` in this chat's folder to change: write it with write_file.%s", rel, near), "Couldn't change " + shownP + ": it isn't there", true
	}
	if err != nil {
		return fmt.Sprintf("`%s` can't be looked at: %s.", rel, osWords(err)), "Couldn't change " + shownP, true
	}
	if !st.Mode().IsRegular() {
		return fmt.Sprintf("`%s` can't be changed: it's a folder or a link.", rel), "Couldn't change " + shownP, true
	}
	document := func(text bool) (string, string, bool) {
		why := documentEdit(rel, text)
		return why, "Couldn't change " + shownP + ": a document, which is written again whole", why != ""
	}
	if madeKinds[extOf(rel)] != "" {
		if tell, shown, bad := document(false); bad {
			return tell, shown, true
		}
	}
	if st.Size() > writeMax {
		return fmt.Sprintf("`%s` is %s, over the %s edit_file changes.", rel, humanBytes(st.Size()), humanBytes(writeMax)), "Couldn't change " + shownP + ": too big", true
	}
	old, err := readFile(dst)
	if err != nil {
		return fmt.Sprintf("`%s` is there but can't be read, so it wasn't changed: %s.%s", rel, osWords(err), macDoor(dst, err)), "Couldn't change " + shownP, true
	}
	plain := utf8.Valid(old) && bytes.IndexByte(old, 0) < 0
	if tell, shown, bad := document(plain); bad {
		return tell, shown, true
	}
	if _, as := olderText(dst, st.Size(), old[:min(len(old), 64<<10)]); as != "" {
		if as != brokenUTF8 {
			as += ", an older way to save letters"
		}
		return fmt.Sprintf("`%s` is text in %s, so edit_file can't change it. Read it with read_file and write it whole with write_file, mode replace: it's saved in today's way then.", rel, as), "Couldn't change " + shownP + ": it's in " + as, true
	}
	if !plain {
		return fmt.Sprintf("`%s` isn't a text file, so edit_file can't change it.", rel), "Couldn't change " + shownP + ": not text", true
	}
	text := string(old)
	if len(many) > 0 {
		return ts.editMany(to, st.Mode().Perm(), old, many)
	}
	find, put := a.OldString, a.NewString
	if strings.Contains(text, "\r\n") && !strings.Contains(find, "\r\n") { // a Windows file's own line ends
		find = strings.ReplaceAll(strings.ReplaceAll(find, "\r\n", "\n"), "\n", "\r\n")
		put = strings.ReplaceAll(strings.ReplaceAll(put, "\r\n", "\n"), "\n", "\r\n")
	}
	spans, loose := exactSpans(text, find), false
	if len(spans) == 0 {
		spans, loose = looseSpans(text, find), true
	}
	if len(spans) == 0 && ts.inOllama { // or with other spaces in front of its lines (ollama_slips.go)
		if s, p, ok := indentSpan(text, find, put); ok {
			spans, put, loose = [][2]int{s}, p, false
		}
	}
	if len(spans) == 0 {
		if near := nearLines(text, find); near != "" {
			return fmt.Sprintf("old_string isn't in `%s`. %s", rel, near), "Couldn't change " + shownP + ": what to change isn't there", true
		}
		return fmt.Sprintf("old_string isn't in `%s`%s. Read that part with read_file and copy it exactly, spaces and line breaks included.", rel, firstLineHint(text, find)),
			"Couldn't change " + shownP + ": what to change isn't there", true
	}
	if len(spans) > 1 && !bool(a.ReplaceAll) {
		var at []string
		for _, s := range spans[:min(len(spans), 10)] {
			at = append(at, fmt.Sprint(lineAt(text, s[0])))
		}
		more := ""
		if len(spans) > 10 {
			more = fmt.Sprintf(" and %d more", len(spans)-10)
		}
		return fmt.Sprintf("old_string is in `%s` %d times (at lines %s%s): take in a line or two around the one you mean so it's found once, or set replace_all to change every one.",
			rel, len(spans), strings.Join(at, ", "), more), "Couldn't change " + shownP + ": what to change is there more than once", true
	}
	var b strings.Builder
	last := 0
	firstAt := -1
	for _, s := range spans {
		b.WriteString(text[last:s[0]])
		if firstAt < 0 {
			firstAt = b.Len()
		}
		b.WriteString(put)
		last = s[1]
	}
	b.WriteString(text[last:])
	data := []byte(b.String())
	if bytes.Equal(data, old) {
		ts.left(to.file, data)
		return fmt.Sprintf("`%s` already reads that way, so nothing changed.", rel), "Changed " + shownP + ": unchanged", false
	}
	kept, err := ts.keepVersion(root, to.rel, old)
	if err != nil {
		return fmt.Sprintf("`%s` wasn't changed: Chimera couldn't keep its old version first (%s).", rel, osWords(err)), "Couldn't change " + shownP, true
	}
	if err := ts.save(to, data, st.Mode().Perm(), true); err != nil {
		return fmt.Sprintf("`%s` couldn't be changed: %s.%s", rel, osWords(err), macDoor(dst, err)), "Couldn't change " + shownP, true
	}
	ts.left(to.file, data)
	newText := string(data)
	from := lineAt(newText, firstAt)
	until := from + strings.Count(put, "\n")
	if strings.HasSuffix(put, "\n") && until > from {
		until--
	}
	where := fmt.Sprintf("line %d", from)
	if put == "" {
		where = fmt.Sprintf("taken out at line %d", from)
	} else if until > from {
		where = fmt.Sprintf("lines %d to %d", from, until)
	}
	places := countOf(len(spans), "place", "places")
	out := fmt.Sprintf("Changed `%s` in %s: ", rel, places)
	if len(spans) == 1 {
		out += "it's " + where + " now"
	} else {
		out += "the first is " + where + " now"
	}
	out += fmt.Sprintf(", and the file is %s (%s).", countOf(lineCount(data), "line", "lines"), humanBytes(int64(len(data))))
	if loose {
		out += " (old_string matched once the spaces at the ends of its lines were left out.)"
	}
	out += ts.keptWords(kept)
	if ts.inOllama && len(spans) == 1 && put != "" {
		out += readsNow(newText, from, until)
	}
	return out, fmt.Sprintf("Changed %s (%s)", shownP, places), false
}

// editTarget is the file edit_file changes: in the chat's folder, or past it (outside, its full path) once the
// person allows it. A file that's there is changed whatever characters its name has ("Invoice #12.txt").
// bad: it can't, and tell and shown say why.
func (ts *toolSet) editTarget(ctx context.Context, p, outside string) (to writeTo, tell, shown string, bad bool) {
	shownP := "`" + p + "`"
	if outside != "" {
		if rel := ts.meantHere(ctx, outside, wants{}); rel != "" {
			return to, notThereButHere(outside, rel) + " Call this again with that.", "Couldn't change `" + tellPath(outside) + "`: it's in the chat's folder, under another path", true
		}
		pl, err := ts.past(ctx, outside, wants{kind: "change", does: "change " + thisFile})
		if err != nil {
			return to, err.Error(), "Couldn't change `" + pl.name + "`" + whyShown(err), true
		}
		return writeTo{name: pl.name, root: filepath.Dir(pl.full), rel: filepath.Base(pl.full), dst: pl.full, file: pl.full, past: true}, "", "", false
	}
	rel, err := cleanToolPath(ts.folder, p)
	if ts.set >= toolSetDesk {
		rel, _ = ts.leads(p)
		err = nil
	}
	if err == nil {
		if r, ok := ts.sameInside(rel); ok {
			rel = r
		} else {
			rel, err = cleanSavePath(rel)
		}
	}
	if err != nil {
		if errors.Is(err, errOutside) {
			err = errors.New("it's outside this chat's folder")
		}
		if ts.set >= toolSetDesk {
			return to, fmt.Sprintf("`%s` can't be changed: %s.", p, err), "Couldn't change " + shownP, true
		}
		return to, fmt.Sprintf("`%s` can't be changed: %s. edit_file changes files only inside this chat's folder (`%s`), by a path like `src/main.js`.", p, err, ts.folder),
			"Couldn't change " + shownP, true
	}
	shownP = "`" + rel + "`"
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return to, fmt.Sprintf("This chat's folder (`%s`) isn't there any more, so nothing was changed.", ts.folder), "Couldn't change " + shownP + ": the chat's folder isn't there any more", true
	}
	dst, err := saveTarget(root, rel, false)
	if err == nil && ts.set >= toolSetDesk {
		if why := ts.closedHere(dst); why != "" {
			err = errors.New(why)
		}
	}
	if err != nil {
		return to, fmt.Sprintf("`%s` can't be changed: %s.", rel, err), "Couldn't change " + shownP, true
	}
	return writeTo{name: rel, root: root, rel: rel, dst: dst, file: rel}, "", "", false
}

// nearLines gives the lines of the file most like old_string, as they are, when it isn't there: most misses are
// a word or a space off, and with the lines at hand the next try fits.
func nearLines(text, find string) string {
	from, n := closestLines(text, find)
	if from < 0 {
		return ""
	}
	part := strings.TrimRight(strings.Join(strings.Split(text, "\n")[from:from+n], "\n"), "\r\n")
	if len(part) > 2000 {
		return ""
	}
	fence, lines := tickFence(part), fmt.Sprintf("Lines %d to %d are", from+1, from+n)
	if n == 1 {
		lines = fmt.Sprintf("Line %d is", from+1)
	}
	return fmt.Sprintf("%s the most like it:\n%s\n%s\n%s\nCopy what you mean from there exactly, spaces and line breaks included.", lines, fence, part, fence)
}

// closestLines is where in text the lines most like find's are, and how many, as long as they're clearly like it
// (-1: none are).
func closestLines(text, find string) (from, n int) {
	want := strings.Split(strings.Trim(find, "\r\n"), "\n")
	have := strings.Split(text, "\n")
	if n = len(want); n > 30 || n > len(have) || len(have) > 20_000 || strings.TrimSpace(find) == "" {
		return -1, 0
	}
	words := func(l string) []string {
		return strings.FieldsFunc(strings.ToLower(l), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	in := map[string]int{}
	total := 0
	for _, l := range want {
		for _, w := range words(l) {
			in[w]++
			total++
		}
	}
	if total == 0 {
		return -1, 0
	}
	haves := make([][]string, len(have))
	for i, l := range have {
		haves[i] = words(l)
	}
	best, at := 0.0, -1
	for i := 0; i+n <= len(have); i++ {
		left, hit, all := maps.Clone(in), 0, 0
		for _, ws := range haves[i : i+n] {
			for _, w := range ws {
				all++
				if left[w] > 0 {
					left[w]--
					hit++
				}
			}
		}
		if score := 2 * float64(hit) / float64(total+all); score > best {
			best, at = score, i
		}
	}
	if best < 0.6 {
		return -1, 0
	}
	return at, n
}

// exactSpans is where find is in text, as byte spans that don't overlap.
func exactSpans(text, find string) [][2]int {
	var out [][2]int
	for i := 0; ; {
		j := strings.Index(text[i:], find)
		if j < 0 {
			return out
		}
		out = append(out, [2]int{i + j, i + j + len(find)})
		i += j + len(find)
	}
}

// looseSpans is where find is in text with the spaces and tabs at the ends of lines
// left out of both, as spans of text itself. A stretch that ends at a line's end takes
// in that line's trailing spaces too, so they go with what it replaces.
func looseSpans(text, find string) [][2]int {
	ft := trimLineEnds(find)
	if strings.TrimSpace(ft) == "" {
		return nil
	}
	// The text without trailing spaces, and where each of its bytes came from.
	var b strings.Builder
	from := make([]int, 0, len(text))
	for i := 0; i < len(text); {
		end := strings.IndexByte(text[i:], '\n')
		line := text[i:]
		if end >= 0 {
			line = text[i : i+end]
		}
		kept := strings.TrimRight(line, " \t\r")
		for k := 0; k < len(kept); k++ {
			b.WriteByte(kept[k])
			from = append(from, i+k)
		}
		if end < 0 {
			break
		}
		b.WriteByte('\n')
		from = append(from, i+end)
		i += end + 1
	}
	norm := b.String()
	var out [][2]int
	for _, s := range exactSpans(norm, ft) {
		start, last := from[s[0]], from[s[1]-1]
		end := last + 1
		if text[last] != '\n' { // the stretch ends inside a line: take in that line's trailing spaces when it ends there
			rest := text[end:]
			if nl := strings.IndexByte(rest, '\n'); nl >= 0 && strings.TrimRight(rest[:nl], " \t\r") == "" {
				end += len(strings.TrimRight(rest[:nl], "\r"))
			} else if nl < 0 && strings.TrimSpace(rest) == "" {
				end = len(text)
			}
		}
		out = append(out, [2]int{start, end})
	}
	return out
}

// trimLineEnds leaves out the spaces, tabs and carriage returns at the end of each line.
func trimLineEnds(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t\r")
	}
	return strings.Join(lines, "\n")
}

// lineAt is the line (from 1) that byte i of text is on.
func lineAt(text string, i int) int {
	return strings.Count(text[:min(max(i, 0), len(text))], "\n") + 1
}

// firstLineHint says where find's first line is in text when the whole of it isn't
// there, so the model can read those lines and copy them: " (its first line is at
// lines 12 and 40, but what follows it there differs)", or "" when it's nowhere.
func firstLineHint(text, find string) string {
	first := ""
	for _, l := range strings.Split(find, "\n") {
		if strings.TrimSpace(l) != "" {
			first = strings.TrimSpace(l)
			break
		}
	}
	if first == "" {
		return ""
	}
	var at []string
	for i, l := range strings.Split(text, "\n") {
		if strings.Contains(l, first) {
			at = append(at, fmt.Sprint(i+1))
			if len(at) == 5 {
				break
			}
		}
	}
	switch {
	case len(at) == 0:
		return ""
	case strings.Count(strings.TrimSpace(find), "\n") == 0:
		return fmt.Sprintf(" (it is on line %s, but not exactly as you wrote it)", strings.Join(at, ", "))
	case len(at) == 1:
		return fmt.Sprintf(" (its first line is at line %s, but what follows it there differs)", at[0])
	}
	return fmt.Sprintf(" (its first line is at lines %s, but what follows it there differs)", strings.Join(at, ", "))
}

// oneEdit is one of the changes edit_file makes at once (tool set 12, Dec 22 2026: overnight on Dec 21, 280 of
// the lead's 477 tool calls each made one change to one file, against a limit of 60 calls a reply).
type oneEdit struct {
	OldString  string   `json:"old_string"`
	NewString  string   `json:"new_string"`
	ReplaceAll flexBool `json:"replace_all"`
}

// editsArg is edit_file's list of changes, one given beside it first. The sets before 12 don't read it.
func (ts *toolSet) editsArg(a toolArgs) (list []oneEdit, bad string) {
	raw := strings.TrimSpace(string(a.Edits))
	if ts.set < toolSetSite || raw == "" || raw == "null" {
		return nil, ""
	}
	var s string
	if json.Unmarshal([]byte(raw), &s) == nil { // the list, written as a string
		raw = s
	}
	if err := json.Unmarshal([]byte(raw), &list); err != nil {
		return nil, `edits couldn't be read: it isn't a list of changes. Give a list like [{"old_string": "…", "new_string": "…"}].`
	}
	if len(list) > 0 && a.OldString != "" {
		list = append([]oneEdit{{a.OldString, a.NewString, a.ReplaceAll}}, list...)
	}
	return list, ""
}

// editMany makes several changes to a file, in order, and writes it once: the ones that fit, with why any other doesn't.
func (ts *toolSet) editMany(to writeTo, mode os.FileMode, old []byte, list []oneEdit) (string, string, bool) {
	rel, root, dst := to.name, to.root, to.dst
	shownP := "`" + rel + "`"
	text, crlf := string(old), strings.Contains(string(old), "\r\n")
	var missed []string
	var made []int // which edits, from 1
	places := 0
	for i, e := range list {
		miss := func(format string, args ...any) {
			missed = append(missed, fmt.Sprintf("edit %d: ", i+1)+fmt.Sprintf(format, args...))
		}
		find, put := e.OldString, e.NewString
		if crlf && !strings.Contains(find, "\r\n") { // a Windows file's own line ends
			find = strings.ReplaceAll(strings.ReplaceAll(find, "\r\n", "\n"), "\n", "\r\n")
			put = strings.ReplaceAll(strings.ReplaceAll(put, "\r\n", "\n"), "\n", "\r\n")
		}
		if find == "" {
			miss("it has no old_string")
			continue
		}
		if find == put {
			miss("its old_string and new_string are the same")
			continue
		}
		spans := exactSpans(text, find)
		if len(spans) == 0 {
			spans = looseSpans(text, find)
		}
		switch {
		case len(spans) == 0:
			miss("its old_string isn't there%s", firstLineHint(text, find))
			continue
		case len(spans) > 1 && !bool(e.ReplaceAll):
			var at []string
			for _, s := range spans[:min(len(spans), 6)] {
				at = append(at, fmt.Sprint(lineAt(text, s[0])))
			}
			miss("its old_string is there %d times (at lines %s): take in a line or two around the one you mean, or set replace_all", len(spans), strings.Join(at, ", "))
			continue
		}
		var b strings.Builder
		last := 0
		for _, s := range spans {
			b.WriteString(text[last:s[0]])
			b.WriteString(put)
			last = s[1]
		}
		b.WriteString(text[last:])
		text = b.String()
		made, places = append(made, i+1), places+len(spans)
	}
	not := ""
	if len(missed) > 0 {
		not = fmt.Sprintf(" Not made: %s. Read those parts with read_file and copy them exactly.", strings.Join(missed, "; "))
	}
	if len(made) == 0 {
		return fmt.Sprintf("`%s` wasn't changed.%s", rel, not), "Couldn't change " + shownP + ": none of the changes fit", true
	}
	data := []byte(text)
	if bytes.Equal(data, old) {
		ts.left(to.file, data)
		return fmt.Sprintf("`%s` already reads that way, so nothing changed.%s", rel, not), "Changed " + shownP + ": unchanged", false
	}
	kept, err := ts.keepVersion(root, to.rel, old)
	if err != nil {
		return fmt.Sprintf("`%s` wasn't changed: Chimera couldn't keep its old version first (%s).", rel, osWords(err)), "Couldn't change " + shownP, true
	}
	if err := ts.save(to, data, mode, true); err != nil {
		return fmt.Sprintf("`%s` couldn't be changed: %s.%s", rel, osWords(err), macDoor(dst, err)), "Couldn't change " + shownP, true
	}
	ts.left(to.file, data)
	how := "all " + countOf(len(list), "change", "changes") + " made"
	if len(list) == 1 {
		how = "the change made"
	}
	if len(missed) > 0 {
		how = fmt.Sprintf("%d of %d changes made", len(made), len(list))
	}
	out := fmt.Sprintf("Changed `%s`: %s, in %s, and the file is %s (%s).%s",
		rel, how, countOf(places, "place", "places"), countOf(lineCount(data), "line", "lines"), humanBytes(int64(len(data))), not) + ts.keptWords(kept)
	shown := fmt.Sprintf("Changed %s (%s)", shownP, countOf(places, "place", "places"))
	if len(missed) > 0 {
		shown = fmt.Sprintf("Changed %s (%d of %d changes)", shownP, len(made), len(list))
	}
	return out, shown, false
}
