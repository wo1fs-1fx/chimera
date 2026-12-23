package main

// What a search that finds nothing tells a model in Ollama. A small one looks for "grocery" where the file says
// groceries, or for three words that never stand together, takes the first "no" for an answer and tells the person
// there's nothing (trials of Dec 22 2026). So it's given the lines that come closest and the files with it in their
// name, and told how to look past the chat's folder.

import (
	"bufio"
	"context"
	"fmt"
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

func looksPicture(p string) bool {
	return slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".avif", ".tif", ".tiff", ".bmp"}, strings.ToLower(filepath.Ext(p)))
}

// nearest is what comes closest to a search for text that found no line: searched are the text files it read, and
// paths every file it met, with name the way each is named to the model.
func (ts *toolSet) nearest(ctx context.Context, text string, searched, paths []string, name func(string) string, outside bool) string {
	for _, p := range paths { // a file's name isn't among its words
		if strings.EqualFold(filepath.Base(p), strings.TrimSpace(text)) && ts.closed(p, false) == "" {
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
		if holds(filepath.Base(p)) > 0 && len(names) < 8 && ts.closed(p, false) == "" {
			names = append(names, "`"+name(p)+"`")
		}
	}
	best, read := 0, 0
	for _, p := range searched {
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
	} else if !outside && len(names) == 0 && len(paths) > 0 && len(paths) <= nearFiles {
		// The word it looked for is the model's own: the files' names may tell it where the answer is.
		var all []string
		for _, p := range paths {
			if ts.closed(p, false) == "" {
				all = append(all, "`"+name(p)+"`")
			}
		}
		b.WriteString(" The folder holds " + strings.Join(all, ", ") + ".")
	}
	if len(names) > 0 {
		b.WriteString(map[bool]string{true: "\n", false: " "}[len(lines) > 0] + "In a file's name: " + strings.Join(names, ", ") + ".")
	}
	word := ""
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) > len(word) && len(w) <= 40 && !slices.Contains(nearSmall, strings.ToLower(w)) {
			word = strings.ToLower(w)
		}
	}
	switch { // the next call to make, spelled out: told only what it could do, a small model asks the person whether it may
	case len(names) > 0 && len(lines) == 0:
		p, call := strings.Trim(names[0], "`"), "read_file"
		if ts.toSort() {
			b.WriteString("\n[Chimera: next, call organize_files with a change for each file that's meant, by its name.]")
			break
		}
		if looksPicture(p) {
			if call = "look_at"; !ts.has(call) {
				break
			}
		}
		fmt.Fprintf(&b, "\n[Chimera: next, call %s with path %q.]", call, p)
	case word == "":
	case !outside:
		fmt.Fprintf(&b, "\n[Chimera: if it isn't in one of these, look in their other folders next: call search_files with path \"~/Documents\" and text %q. Don't ask the person first: Chimera does.]", word)
	case len(lines) == 0:
		fmt.Fprintf(&b, "\n[Chimera: next, look for another word they may have used for it, or for a file by its name: call list_files with path \"~\" and name %q.]", word)
	}
	return b.String()
}
