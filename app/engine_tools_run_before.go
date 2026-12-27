package main

// What a chat's earlier scripts made, for the next one (Dec 24 2026). A script runs in a copy of the chat's folder, and
// what it makes comes back into the folder's runs/<N>/. The copy for the next one left runs/ out, so that one found
// nothing of it: not by the path its model had just been told, nor where the script before had put it. Of the 80
// scripts that models wrote one night to look into a PDF, 19 stopped there, and each was written out again.
//
// Now a script finds everything in runs/, and what this chat's own scripts made also where they put it, as in a folder
// that keeps what's written to it. Tools that read a file find it there too.

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// How much of the earlier runs a script's copy gets beside the folder's own files, the newest runs first, and how many
// files of runs/ are looked at for it: a project of the person's own may keep a hundred thousand there (variables, for
// tests).
var (
	runBeforeFilesMax = 1000
	runBeforeBytesMax = int64(200 << 20)
	runBeforeLookMax  = 10_000
)

// backInFolder is what a model is told of the files a script made that came back (copyBack): the run's folder follows.
const backInFolder = "Copied into this chat's folder, in "

var backInRun = regexp.MustCompile(regexp.QuoteMeta(backInFolder) + `runs/(\d+)/`)

// runsOf are the runs in the chat's folder's runs/ that its own scripts left there, by their numbers.
func runsOf(msgs []SessionMessage) map[int]bool {
	out := map[int]bool{}
	for _, m := range msgs {
		if m.Orchestra != nil {
			for _, n := range m.Orchestra.Runs {
				out[n] = true
			}
		}
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				if c.Name != "run_script" {
					continue
				}
				if x := backInRun.FindStringSubmatch(c.Result); x != nil {
					n, _ := strconv.Atoi(x[1])
					out[n] = true
				}
			}
		}
	}
	return out
}

// newestRuns are the names in the folder's runs/: the runs from the newest on, then what else is in there.
func newestRuns(root string) []string {
	entries, _ := readDir(filepath.Join(root, "runs"))
	number := func(name string) int {
		if n, err := strconv.Atoi(name); err == nil {
			return n
		}
		return -1
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	slices.SortStableFunc(out, func(a, b string) int { return cmp.Compare(number(b), number(a)) })
	return out
}

// earlierRuns gives bring each file of the folder's runs/ a new run should find, and what it's called there: by its
// path in the folder, and one a run of this chat's (mine) made also where that put it. The newest of a name comes
// first. not keeps a folder out, as it does for the rest of the chat's folder.
func earlierRuns(root string, mine map[int]bool, not func(dir string) bool, bring func(rel, as string, size int64)) {
	looked := 0
	for _, name := range newestRuns(root) {
		n, err := strconv.Atoi(name)
		own := err == nil && mine[n]
		_ = walkDir(filepath.Join(root, "runs", name), func(p string, d fs.DirEntry, err error) error {
			if looked++; looked > runBeforeLookMax {
				return filepath.SkipAll
			}
			if err != nil {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || d.IsDir() && (d.Name() == "__pycache__" || not != nil && not(p)) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			info, err := d.Info()
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			r, _ := filepath.Rel(root, p)
			r = filepath.ToSlash(r)
			bring(r, r, info.Size())
			if as, ok := strings.CutPrefix(r, "runs/"+name+"/"); ok && own {
				bring(r, as, info.Size())
			}
			return nil
		})
	}
}

// keepRun has the next script find what run n made, and is what the model is told of that, once a reply: it knows its
// scripts to run in a copy that's gone after. One that had its finished file in runs/ asked the person for a command to
// copy it to where they wanted it, and waited ten minutes for a yes (Dec 24 2026): organize_files asks nobody there.
func (ts *toolSet) keepRun(n int) string {
	if ts.runs == nil {
		ts.runs = map[int]bool{}
	}
	ts.runs[n] = true
	if ts.toldRuns {
		return ""
	}
	ts.toldRuns = true
	told := " The next script finds them there, and also where this one put them."
	if ts.has("organize_files") {
		told += " If one belongs in the folder itself, copy it there with organize_files, which asks nobody."
	}
	return told
}

// madeBefore is where a file or folder is that a script of this chat's made as rel, when the chat's folder itself has
// none by that name: in the newest run that made one.
func (ts *toolSet) madeBefore(rel string) (string, bool) {
	if ts.folder == "" || rel == "" {
		return "", false
	}
	for _, n := range slices.Backward(slices.Sorted(maps.Keys(ts.runs))) {
		p := fmt.Sprintf("runs/%d/%s", n, rel)
		if _, err := insideFolder(ts.folder, p); err == nil {
			return p, true
		}
	}
	return "", false
}
