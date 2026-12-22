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
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

func (ts *toolSet) edit(a toolArgs) (string, string, bool) {
	p := strings.TrimSpace(a.Path)
	if p == "" {
		return "Say which file: edit_file needs its path in the chat's folder.", "Asked to change a file without saying which", true
	}
	shownP := "`" + p + "`"
	if why := ts.notesFileRefused(p); why != "" {
		return fmt.Sprintf("`%s` wasn't changed: %s", p, why), "Didn't change " + shownP + ": a notes file, which a model changes only when you ask for it by name", true
	}
	if ts.folder == "" {
		return "This chat has no folder yet, so there's no file to change: write it whole with write_file first (that makes the chat its folder).",
			"Couldn't change " + shownP + ": the chat has no folder", true
	}
	many, bad := ts.editsArg(a)
	if bad != "" {
		return bad, "Couldn't read the changes to " + shownP, true
	}
	if len(many) == 0 && a.OldString == "" {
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
	rel, err := cleanToolPath(ts.folder, p)
	if err == nil {
		rel, err = cleanSavePath(rel)
	}
	if err != nil {
		if errors.Is(err, errOutside) {
			err = errors.New("it's outside this chat's folder")
		}
		return fmt.Sprintf("`%s` can't be changed: %s. edit_file changes files only inside this chat's folder (%s), by a path like `src/main.js`.", p, err, ts.folder),
			"Couldn't change " + shownP, true
	}
	shownP = "`" + rel + "`"
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return fmt.Sprintf("This chat's folder (%s) isn't there any more, so nothing was changed.", ts.folder), "Couldn't change " + shownP, true
	}
	dst, err := saveTarget(root, rel, false)
	if err != nil {
		return fmt.Sprintf("`%s` can't be changed: %s.", rel, err), "Couldn't change " + shownP, true
	}
	st, err := os.Lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		near := ""
		if names := nearNames(root, rel); len(names) > 0 {
			near = " Files with names like it: " + strings.Join(names, ", ") + "."
		}
		return fmt.Sprintf("There's no `%s` in this chat's folder to change: write it with write_file.%s", rel, near), "Couldn't change " + shownP + ": it isn't there", true
	}
	if err != nil {
		return fmt.Sprintf("`%s` can't be looked at: %v", rel, err), "Couldn't change " + shownP, true
	}
	if !st.Mode().IsRegular() {
		return fmt.Sprintf("`%s` can't be changed: it's a folder or a link.", rel), "Couldn't change " + shownP, true
	}
	if st.Size() > writeMax {
		return fmt.Sprintf("`%s` is %s, over the %s edit_file changes.", rel, humanBytes(st.Size()), humanBytes(writeMax)), "Couldn't change " + shownP + ": too big", true
	}
	old, err := os.ReadFile(dst)
	if err != nil {
		return fmt.Sprintf("`%s` is there but can't be read, so it wasn't changed: %v", rel, err), "Couldn't change " + shownP, true
	}
	if !utf8.Valid(old) || bytes.IndexByte(old, 0) >= 0 {
		return fmt.Sprintf("`%s` isn't a text file, so edit_file can't change it.", rel), "Couldn't change " + shownP + ": not text", true
	}
	text := string(old)
	if len(many) > 0 {
		return ts.editMany(rel, root, dst, st.Mode().Perm(), old, many)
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
	if len(spans) == 0 {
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
		ts.left(rel, data)
		return fmt.Sprintf("`%s` already reads that way, so nothing changed.", rel), "Changed " + shownP + ": unchanged", false
	}
	kept, err := ts.keepVersion(root, rel, old)
	if err != nil {
		return fmt.Sprintf("`%s` wasn't changed: Chimera couldn't keep its old version first (%v).", rel, err), "Couldn't change " + shownP, true
	}
	if err := writeSaved(dst, data, st.Mode().Perm()); err != nil {
		return fmt.Sprintf("`%s` couldn't be changed: %v", rel, err), "Couldn't change " + shownP, true
	}
	ts.left(rel, data)
	newText := string(data)
	from := lineAt(newText, firstAt)
	to := from + strings.Count(put, "\n")
	if strings.HasSuffix(put, "\n") && to > from {
		to--
	}
	where := fmt.Sprintf("line %d", from)
	if put == "" {
		where = fmt.Sprintf("taken out at line %d", from)
	} else if to > from {
		where = fmt.Sprintf("lines %d to %d", from, to)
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
	out += " Its old version is kept at " + kept + ", outside the chat's folder, for the person."
	return out, fmt.Sprintf("Changed %s (%s)", shownP, places), false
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
		return nil, `edits couldn't be read (` + err.Error() + `). Give a list like [{"old_string": "…", "new_string": "…"}].`
	}
	if len(list) > 0 && a.OldString != "" {
		list = append([]oneEdit{{a.OldString, a.NewString, a.ReplaceAll}}, list...)
	}
	return list, ""
}

// editMany makes several changes to a file, in order, and writes it once: the ones that fit, with why any other doesn't.
func (ts *toolSet) editMany(rel, root, dst string, mode os.FileMode, old []byte, list []oneEdit) (string, string, bool) {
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
		ts.left(rel, data)
		return fmt.Sprintf("`%s` already reads that way, so nothing changed.%s", rel, not), "Changed " + shownP + ": unchanged", false
	}
	kept, err := ts.keepVersion(root, rel, old)
	if err != nil {
		return fmt.Sprintf("`%s` wasn't changed: Chimera couldn't keep its old version first (%v).", rel, err), "Couldn't change " + shownP, true
	}
	if err := writeSaved(dst, data, mode); err != nil {
		return fmt.Sprintf("`%s` couldn't be changed: %v", rel, err), "Couldn't change " + shownP, true
	}
	ts.left(rel, data)
	how := "all " + countOf(len(list), "change", "changes") + " made"
	if len(list) == 1 {
		how = "the change made"
	}
	if len(missed) > 0 {
		how = fmt.Sprintf("%d of %d changes made", len(made), len(list))
	}
	out := fmt.Sprintf("Changed `%s`: %s, in %s, and the file is %s (%s).%s Its old version is kept at %s, outside the chat's folder, for the person.",
		rel, how, countOf(places, "place", "places"), countOf(lineCount(data), "line", "lines"), humanBytes(int64(len(data))), not, kept)
	shown := fmt.Sprintf("Changed %s (%s)", shownP, countOf(places, "place", "places"))
	if len(missed) > 0 {
		shown = fmt.Sprintf("Changed %s (%d of %d changes)", shownP, len(made), len(list))
	}
	return out, shown, false
}
