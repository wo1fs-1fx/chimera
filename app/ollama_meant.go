package main

// What small models mean by some of their calls, for the models in Ollama (ollama_tools.go). On Dec 22 2026 Qwen3 4B,
// asked for small jobs on the files in a chat's folder, had organize_files for them and still put one file's name in
// place of the other's with edit_file, took all the words out of a file to delete it, asked for "pictures/" where
// there were two pictures, and looked through the person's whole home folder for "this folder". None of those does
// what was asked, and it said each time that it was done. A line that names the call to make puts it right
// (cantLine), so that's what such a call is answered with.

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var (
	// hereAsk: the person means the chat's folder. wholeAsk: they may mean more of this computer than that.
	hereAsk  = regexp.MustCompile(`(?i)\b(?:this|the|current|same) (?:folder|directory)\b|\b(?:in|from) here\b`)
	wholeAsk = regexp.MustCompile(`(?i)\b(?:computer|mac|macbook|pc|laptop|machine|disk|drive|home (?:folder|directory)|desktop|downloads|documents|everywhere|anywhere|somewhere)\b|~|\ball (?:of )?my (?:files|folders)\b`)
	fileName = regexp.MustCompile(`^[^\n/\\]{1,200}\.[A-Za-z0-9]{1,8}$`)

	// notFound: a command that has another name here. noSuchFile: one that went for a file that isn't there.
	notFound   = regexp.MustCompile(`\b(python|pip): (?:command )?not found|command not found: (python|pip)\b`)
	noSuchFile = regexp.MustCompile(`(?i)no such file or directory|can't open file|cannot find (?:the )?(?:file|path|module)`)
)

// runMeant is runOne, with what a model in Ollama means by a call put right.
func (ts *toolSet) runMeant(ctx context.Context, name string, args json.RawMessage) (string, string, bool) {
	if !ts.inOllama || !ts.has(name) {
		return ts.runOne(ctx, name, args)
	}
	a, wrong := readArgs(name, args)
	if wrong != "" {
		return ts.runOne(ctx, name, args)
	}
	more := ""
	switch name {
	case "list_files":
		if a.Name == "" && ts.meansHere(a.Path, true) {
			args, _ = json.Marshal(map[string]any{"recursive": bool(a.Recursive)})
			more = "\n[Chimera: this is this chat's folder, where to look first. To find a file somewhere else, call list_files with path \"~\" and name a word of its name, like \"lease\".]"
		}
	case "search_files":
		if ts.meansHere(a.Path, false) {
			args, _ = json.Marshal(map[string]any{"text": a.Text, "regex": bool(a.Regex)})
		}
	case "write_file":
		if told := ts.wouldEmpty(a); told != "" {
			return told, "Didn't write `" + shortLine(tidyPath(a.Path), 80) + "`: it would have been left empty", true
		}
	}
	result, shown, bad := ts.runOne(ctx, name, args)
	if bad {
		return ts.callInstead(ctx, name, a, result), shown, bad
	}
	return result + more, shown, bad
}

// meansHere says whether a place a model wants to look through, the whole home folder or more, stands for the chat's
// own folder: when the person said "this folder", and for a list also when they spoke of no other place.
func (ts *toolSet) meansHere(place string, list bool) bool {
	full := fullPath(tidyPath(place))
	if full == "" || ts.folder == "" || !holdsHome(filepath.Clean(full)) {
		return false
	}
	if !hereAsk.MatchString(ts.newest) && (!list || wholeAsk.MatchString(ts.newest)) {
		return false
	}
	entries, err := os.ReadDir(ts.folder)
	return err == nil && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return !strings.HasPrefix(e.Name(), ".") })
}

// wouldEmpty is what a write that takes all the words out of a file in the chat's folder is answered with ("": it
// doesn't): that's how a small model deletes one.
func (ts *toolSet) wouldEmpty(a toolArgs) string {
	if a.Content != "" || !a.gave["content"] || !ts.has("organize_files") || slices.Contains([]string{"append", "add"}, strings.ToLower(strings.TrimSpace(a.Mode))) {
		return ""
	}
	rel, out := ts.leads(a.Path)
	if rel == "" || out != "" || ts.folder == "" {
		return ""
	}
	st, err := os.Lstat(filepath.Join(ts.folder, filepath.FromSlash(rel)))
	if err != nil || !st.Mode().IsRegular() || st.Size() == 0 {
		return ""
	}
	return "Nothing was written: `" + rel + "` would be left empty. To delete it, " + changeCall("trash", rel, "") + " If they want it empty, give a line break as its content."
}

// changeCall is a call to organize_files as a model is told to make it.
func changeCall(do, p, to string) string {
	c := `{"do": "` + do + `", "path": ` + string(jsonString(p))
	if to != "" {
		c += `, "to": ` + string(jsonString(to))
	}
	return "call organize_files with changes [" + c + "}]."
}

// callInstead is what a call that went wrong gave (result), or the call that does what was meant.
func (ts *toolSet) callInstead(ctx context.Context, name string, a toolArgs, result string) string {
	switch name {
	case "edit_file":
		p := tidyPath(a.Path)
		old, now := strings.Trim(a.OldString, " \t\r\n`\"'"), strings.Trim(a.NewString, " \t\r\n`\"'")
		switch {
		case !ts.has("organize_files") || len(a.Edits) > 0 || p == "":
		case old == "" && now == "" && !a.gave["edits"]:
			return "Nothing was changed. To delete the file, " + changeCall("trash", p, "") + " To change it, give as old_string the text that's there now."
		case strings.HasPrefix(result, "old_string isn't in") && (old == p || strings.EqualFold(old, path.Base(p))) && fileName.MatchString(now):
			return "Nothing was changed: `" + old + "` is the file's name, not words in it. To rename it, " + changeCall("rename", p, now)
		}
	case "organize_files":
		asks, bad := readChanges(a.Changes)
		if bad != "" || !strings.Contains(result, "There's no `") || !slices.ContainsFunc(asks, func(x fileAsk) bool { return fullPath(tidyPath(x.path)) == "" }) {
			break
		}
		holds := ts.filesHere(ctx)
		if len(holds) == 0 {
			break
		}
		each := ""
		if slices.ContainsFunc(asks, func(x fileAsk) bool { return x.do == "zip" }) {
			each = ", all with the same to"
		}
		return result + " This chat's folder holds " + strings.Join(holds, ", ") + ".\n[Chimera: call organize_files again now, with a change for each file that's meant, by its name" + each + ".]"
	case "run_command":
		if m := notFound.FindStringSubmatch(result); m != nil && ts.app != nil && ts.app.tools != nil && ts.app.tools.Path("python") != "" {
			as := firstOf(m[1], m[2])
			return result + "\n[Chimera: it's called " + as + "3 here. Call run_command again now with " + as + "3 in place of " + as + ".]"
		}
		in := strings.Trim(tidyPath(a.Folder), "/")
		if in != "" && in != "." && noSuchFile.MatchString(result) && regexp.MustCompile(`(?:^|[\s"'=./])`+regexp.QuoteMeta(in)+`/`).MatchString(a.Command) {
			return result + "\n[Chimera: it already runs in `" + in + "`: leave `" + in + "/` out of the command.]"
		}
	case "computer":
		do := strings.ToLower(strings.TrimSpace(a.Do))
		if also := deskAlso[do]; also != "" {
			do = also
		}
		if do == "remind" && strings.TrimSpace(a.What) == "" {
			return "No reminder was set: what is missing. Call computer again now with what: the thing they want to be reminded of, in their words."
		}
	}
	return result
}

// filesHere are the names of the files in the chat's folder and the folders in it, nil when there are too many to
// name.
func (ts *toolSet) filesHere(ctx context.Context) []string {
	root, err := filepath.EvalSymlinks(ts.folder)
	if ts.folder == "" || err != nil {
		return nil
	}
	var out []string
	met := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil || p == root:
			return nil
		case strings.HasPrefix(d.Name(), "."):
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if met++; met > 10*nearFiles || len(out) > nearFiles {
			return fs.SkipAll
		}
		if d.Type().IsRegular() && ts.closed(p, false) == "" {
			out = append(out, "`"+relIn(root, p)+"`")
		}
		return nil
	})
	if err != nil || len(out) > nearFiles || met > 10*nearFiles {
		return nil
	}
	return out
}
