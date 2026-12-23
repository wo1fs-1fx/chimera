package main

// What a search that finds nothing tells a model in Ollama. A small one looks for "grocery" where the file says
// groceries, or for three words that never stand together, takes the first "no" for an answer and tells the person
// there's nothing (trials of Dec 22 2026). So it's given the lines that come closest and the files with it in their
// name, and told how to look past the chat's folder.

import (
	"bufio"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

const (
	nearMost  = 12       // the most lines given
	nearRead  = 40 << 20 // the most read for them
	nearFiles = 40       // the most files a folder has for all of them to be named
)

// nearWords are the words of a search worth looking for one by one, without the endings that change: "groceries" and
// "grocery" are both "grocer".
func nearWords(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) < 3 || slices.Contains(nearSmall, w) {
			continue
		}
		for _, end := range []string{"ies", "ing", "es", "ed", "s", "y", "e"} {
			if stem, ok := strings.CutSuffix(w, end); ok && len(stem) >= 4 {
				w = stem
				break
			}
		}
		if !slices.Contains(out, w) && len(out) < 8 {
			out = append(out, w)
		}
	}
	return out
}

var nearSmall = strings.Fields("the and for with from that this what when where which who whose how much many did does was were are has have had you your his her our their its about into than then them they any all not can will")

// insteadOfHome is where a search of the person's whole home folder looks, which is too much at once: their Documents.
// "" when path isn't the home folder, or there are none.
func insteadOfHome(p string) string {
	full := fullPath(tidyPath(p))
	if full == "" || !holdsHome(filepath.Clean(full)) {
		return ""
	}
	if st, err := os.Stat(filepath.Join(homeDir(), "Documents")); err != nil || !st.IsDir() {
		return ""
	}
	return "~/Documents"
}

// searchNear is search_files, which for a model in Ollama says more when it finds nothing, and looks in the person's
// Documents when it's asked for the whole home folder.
func (ts *toolSet) searchNear(ctx context.Context, a toolArgs) (string, string, bool) {
	if !ts.inOllama {
		return ts.search(ctx, a)
	}
	first := ""
	if in := insteadOfHome(a.Path); in != "" {
		a.Path, first = in, "The whole home folder is too much at once, so `"+in+"` was searched. "
	}
	ts.searched = nil
	res, shown, bad := ts.search(ctx, a)
	if !bad && !bool(a.Regex) && strings.HasPrefix(res, "No line in ") {
		res = capResult(res + ts.nearest(ctx, a, res))
	}
	return first + res, shown, bad
}

// nearest is what comes closest to a search that found no line in the text files it looked through (ts.searched), what
// else is there by name, and the next call to make. said is what the search gave: what it names isn't named again.
func (ts *toolSet) nearest(ctx context.Context, a toolArgs, said string) string {
	text := a.Text
	in, outside := ts.leads(a.Path)
	name := tellPath
	var paths []string // every file of the chat's folder; past it, only those looked through
	if outside == "" {
		root, err := filepath.EvalSymlinks(ts.folder)
		if err != nil {
			return ""
		}
		name = func(p string) string { return relIn(root, p) }
		top := filepath.Join(root, filepath.FromSlash(in))
		if st, err := os.Stat(top); err != nil || !st.IsDir() {
			return ""
		}
		_ = filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return nil
			case p != top && strings.HasPrefix(d.Name(), "."):
				if d.IsDir() {
					return filepath.SkipDir
				}
			case d.Type().IsRegular() && ts.closed(p, false) == "":
				if paths = append(paths, p); len(paths) >= listWalkMax || ctx.Err() != nil {
					return filepath.SkipAll
				}
			}
			return nil
		})
		slices.SortFunc(paths, func(a, b string) int {
			if natLess(a, b) {
				return -1
			}
			return 1
		})
	} else if st, err := os.Stat(outside); err != nil || !st.IsDir() {
		return ""
	} else {
		paths = ts.searched
	}
	for _, p := range paths { // a file's name isn't among its words
		if strings.EqualFold(filepath.Base(p), strings.TrimSpace(text)) {
			return fmt.Sprintf(" It's the name of a file there: call read_file with path %q.", name(p))
		}
	}
	words := nearWords(text)
	holds := func(s string) int {
		s, n := strings.ToLower(s), 0
		for _, w := range words {
			if strings.Contains(s, w) {
				n++
			}
		}
		return n
	}
	var names, lines []string
	for _, p := range paths {
		if holds(filepath.Base(p)) > 0 && len(names) < 8 {
			names = append(names, "`"+name(p)+"`")
		}
	}
	best, read := 0, 0
	for _, p := range ts.searched {
		if len(words) == 0 || read > nearRead || ctx.Err() != nil {
			break
		}
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
		for n := 1; sc.Scan(); n++ {
			l := sc.Text()
			read += len(l) + 1
			k := holds(l)
			if k > best {
				best, lines = k, nil
			}
			if k > 0 && k == best && len(lines) < nearMost {
				at := 0
				for _, w := range words {
					if at = strings.Index(strings.ToLower(l), w); at >= 0 {
						break
					}
				}
				lines = append(lines, fmt.Sprintf("%s:%d: %s", name(p), n, around(l, max(at, 0), 240)))
			}
			if n%4096 == 0 && ctx.Err() != nil {
				break
			}
		}
		f.Close()
	}
	var b strings.Builder
	if len(lines) > 0 {
		b.WriteString(" These lines come closest:\n" + strings.Join(lines, "\n"))
	} else if outside == "" && len(names) == 0 && len(paths) > 0 && len(paths) <= nearFiles {
		// The word it looked for is the model's own: the files' names may tell it where the answer is.
		var all []string
		for _, p := range paths {
			all = append(all, "`"+name(p)+"`")
		}
		b.WriteString(" The folder holds " + strings.Join(all, ", ") + ".")
	}
	if more := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return strings.Contains(said, n) }); len(more) > 0 {
		b.WriteString(map[bool]string{true: "\n", false: " "}[len(lines) > 0] + "In a file's name: " + strings.Join(more, ", ") + ".")
	}
	word := ""
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > len(word) && len(w) <= 40 && !slices.Contains(nearSmall, strings.ToLower(w)) {
			word = strings.ToLower(w)
		}
	}
	switch { // the next call to make, spelled out: told only what it could do, a small model asks the person whether it may
	case len(names) > 0 && len(lines) == 0:
		fmt.Fprintf(&b, "\n[Chimera: next, call read_file with path %q.]", strings.Trim(names[0], "`"))
	case word == "":
	case outside == "":
		fmt.Fprintf(&b, "\n[Chimera: if it isn't in one of these, look in their other folders next: call search_files with path \"~/Documents\" and text %q. Don't ask the person first: Chimera does.]", word)
	case len(lines) == 0:
		fmt.Fprintf(&b, "\n[Chimera: next, look for another word they may have used for it, or for a file by its name: call list_files with path \"~\" and name %q.]", word)
	}
	return b.String()
}
