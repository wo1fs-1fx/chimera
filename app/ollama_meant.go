package main

// What small models mean by some of their calls, for the models in Ollama (ollama_tools.go). On Dec 22 2026 Qwen3 4B,
// asked for small jobs on the files in a chat's folder, had organize_files for them and still put one file's name in
// place of the other's with edit_file, took all the words out of a file to delete it, asked for "pictures/" where
// there were two pictures, and looked through the person's whole home folder for "this folder". None of those does
// what was asked, and it said each time that it was done. A line that names the call to make puts it right
// (cantLine), so that's what such a call is answered with, where the person plainly asked for that (ollama_asked.go).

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
	hereAsk  = regexp.MustCompile(`(?i)\b(?:this|the current) (?:folder|directory)\b|\b(?:in|from) here\b`)
	wholeAsk = regexp.MustCompile(`(?i)\b(?:computer|mac|macbook|pc|laptop|machine|disk|drive|home (?:folder|directory)|desktop|downloads|documents|everywhere|anywhere|somewhere)\b|~|\ball (?:of )?my (?:files|folders)\b`)
	fileName = regexp.MustCompile(`^[^\n/\\]{1,200}\.[A-Za-z0-9]{1,8}$`)
	endings  = regexp.MustCompile(`^\W*\.?([a-z0-9]{2,5})\W*$`)
	bareKind = regexp.MustCompile(`^(?:png|jpe?g|gif|webp|heic|tiff?|bmp|mp3|mp4|mov|m4a|wav|pdf|docx?|xlsx?|pptx?|csv|txt|zip)$`)

	// notFound: a command that has another name here. inFolderWords: a path in one.
	notFound      = regexp.MustCompile(`\b(python|pip): (?:command )?not found|command not found: (python|pip)\b`)
	inFolderWords = regexp.MustCompile(`[^\s"'=;|&()]+`)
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
		if ts.meansHere(a.Path, false) || insteadOfHome(a.Path) != "" && ts.namesHere(ctx, a.Text) {
			args, _ = json.Marshal(map[string]any{"text": a.Text, "regex": bool(a.Regex)})
		} else if tidyPath(a.Path) == "" || tidyPath(a.Path) == "." {
			more = ts.lookFurther(a.Text) // what's found here may only mention it: a letter about the lease, not the lease
		}
	case "read_file", "look_at", "edit_file":
		if rel := ts.hereInstead(a.Path); rel != "" {
			args, a.Path = withArg(name, args, "path", rel), rel
		}
	case "run_command":
		if c := ts.inItsFolder(a.Command, a.Folder); c != a.Command {
			args, a.Command = withArg(name, args, "command", c), c
		}
	case "run_script":
		if rel := ts.scriptHere(a.Path); rel != "" && strings.TrimSpace(a.Code) != "" { // told to run the tests, it gave some of its own as well
			args, _ = json.Marshal(map[string]any{"path": rel, "args": a.Args})
			more = "\n[Chimera: it's `" + rel + "` that ran, not the code given with it. To run code, give it without a path.]"
		}
	case "write_file":
		if told := ts.wouldEmpty(a); told != "" {
			return told, "Didn't write `" + shortLine(tidyPath(a.Path), 80) + "`: it would have been left empty", true
		}
	}
	result, shown, bad := ts.runOne(ctx, name, args)
	if bad {
		result = ts.callInstead(ctx, name, a, result)
	}
	if name == "search_files" && (bad || strings.HasPrefix(result, "No line in")) {
		more = "" // it says where to look next itself (nearest)
	}
	return result + more, shown, bad
}

// lookFurther is what a search of the chat's folder that found something is told with: where else to look.
func (ts *toolSet) lookFurther(text string) string {
	if hereAsk.MatchString(ts.newest) || insteadOfHome("~") == "" || filepath.Clean(ts.folder) == filepath.Join(homeDir(), "Documents") {
		return ""
	}
	return "\n[Chimera: only this chat's folder was searched. If the answer isn't in these, call search_files next with path \"~/Documents\" and text " + asGiven(shortLine(text, 60)) + ".]"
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
	entries, err := readDir(ts.own())
	return err == nil && slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return !strings.HasPrefix(e.Name(), ".") })
}

// wouldEmpty is what a write that takes all the words out of a file in the chat's folder is answered with ("": it
// doesn't): that's how a small model deletes one. Told how it's done it does it, so that's said only of a file that's
// to go.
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
	del := ""
	if asksToThrow(ts.newest, rel) {
		del = " To delete it, " + changeCall("trash", rel, "")
	}
	return "Nothing was written: `" + rel + "` would be left empty." + del + " If they want it empty, give a line break as its content."
}

// asGiven is words in quotes as a model is to give them: JSON, with & and < as they are.
func asGiven(s string) string {
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSpace(b.String())
}

// toSort says whether the person's newest message asks for files to be moved, renamed or the like. Which old photos are
// to go may have to be seen first.
func (ts *toolSet) toSort() bool {
	does := whatsAskedFor(ts.newest, ts.has)
	return does.call == "organize_files" || !does.throws && strings.HasSuffix(does.call, "organize_files")
}

// scriptHere is a Python script of the chat's folder by its path there ("": there's none).
func (ts *toolSet) scriptHere(p string) string {
	rel, out := ts.leads(p)
	if rel == "" || out != "" || ts.folder == "" || strings.ToLower(path.Ext(rel)) != ".py" {
		return ""
	}
	if st, err := os.Lstat(filepath.Join(ts.folder, filepath.FromSlash(rel))); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return rel
}

// changeCall is a call to organize_files as a model is told to make it.
func changeCall(do, p, to string) string {
	c := `{"do": "` + do + `", "path": ` + asGiven(p)
	if to != "" {
		c += `, "to": ` + asGiven(to)
	}
	return "call organize_files with changes [" + c + "}]."
}

// callInstead is what a call that went wrong gave (result), or the call that does what was meant.
func (ts *toolSet) callInstead(ctx context.Context, name string, a toolArgs, result string) string {
	switch name {
	case "read_file":
		if looksPicture(a.Path) && strings.Contains(result, "isn't text (it's a") && ts.toSort() {
			return "There are no words in `" + tidyPath(a.Path) + "` to read: it's a picture. It needn't be read to be moved, renamed or copied: call organize_files now, with a change for each file that's meant, by its name."
		}
	case "edit_file":
		p := tidyPath(a.Path)
		old, now := strings.Trim(a.OldString, " \t\r\n`\"'"), strings.Trim(a.NewString, " \t\r\n`\"'")
		switch {
		case !ts.has("organize_files") || len(a.Edits) > 0 || p == "":
		case old == "" && now == "" && !gaveMore(a) && asksToThrow(ts.newest, p):
			return "Nothing was changed. To delete the file, " + changeCall("trash", p, "") + " To change it, give as old_string the text that's there now."
		case strings.HasPrefix(result, "old_string isn't in") && (old == p || strings.EqualFold(old, path.Base(p))) && fileName.MatchString(now) && asksToRename(ts.newest, p, now):
			return "Nothing was changed: `" + old + "` is the file's name, not words in it. To rename it, " + changeCall("rename", p, now)
		}
	case "organize_files":
		asks, bad := readChanges(a.Changes)
		if bad != "" || ofMadeUp(ts.newest) || !strings.Contains(result, "There's no `") || !slices.ContainsFunc(asks, func(x fileAsk) bool { return fullPath(tidyPath(x.path)) == "" }) {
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
		if again, why := ts.commandAgain(a, result); again != "" {
			return result + "\n[Chimera: " + why + ". Call run_command again now with command " + asGiven(again) + ".]"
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

// gaveMore says whether an edit came with something besides the text to find and what to put there: the words of the
// file under another name, say, which it doesn't want gone then.
func gaveMore(a toolArgs) bool {
	for k := range a.gave {
		if !slices.Contains([]string{"path", "old_string", "new_string", "replace_all"}, k) {
			return true
		}
	}
	return false
}

// namesHere says whether what a search is for is the name of a file in the chat's folder, or the kinds of files there
// are in it (".jpg|.png"): the ones here are meant then, whatever else has such a name.
func (ts *toolSet) namesHere(ctx context.Context, text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	files := ts.filesHere(ctx)
	if text == "" || len(files) == 0 {
		return false
	}
	has := func(is func(name string) bool) bool {
		return slices.ContainsFunc(files, func(f string) bool { return is(strings.ToLower(path.Base(strings.Trim(f, "`")))) })
	}
	if has(func(n string) bool { return n == text }) {
		return true
	}
	kinds := strings.FieldsFunc(text, func(r rune) bool { return r == '|' || r == ',' || r == ' ' || r == ';' })
	found := false
	for _, k := range kinds {
		m := endings.FindStringSubmatch(k)
		if m == nil || !strings.ContainsAny(k, ".*") && !bareKind.MatchString(k) {
			return false
		}
		found = found || has(func(n string) bool { return path.Ext(n) == "."+m[1] })
	}
	return found
}

// hereInstead is a file of the chat's folder that a model put in the home folder ("~/sea.png"), where there's none by
// that name ("": it isn't that).
func (ts *toolSet) hereInstead(p string) string {
	full := fullPath(tidyPath(p))
	if full == "" || ts.folder == "" || !inDir(homeDir(), full) || inDir(ts.folder, full) {
		return ""
	}
	if _, err := os.Lstat(full); err == nil {
		return ""
	}
	rel := relIn(homeDir(), full)
	if st, err := os.Lstat(filepath.Join(ts.folder, filepath.FromSlash(rel))); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return rel
}

// inItsFolder is a command without the folder it runs in at the start of its paths: Qwen3 4B gave "python3
// project/test_sums.py" with the folder "project", and gave it again when it was told.
func (ts *toolSet) inItsFolder(command, folder string) string {
	in := strings.Trim(strings.TrimPrefix(tidyPath(folder), "./"), "/")
	if in == "" || in == "." || ts.folder == "" || fullPath(tidyPath(folder)) != "" {
		return command
	}
	at := filepath.Join(ts.folder, filepath.FromSlash(in))
	there := func(p string) bool { _, err := os.Lstat(filepath.Join(at, filepath.FromSlash(p))); return err == nil }
	return inFolderWords.ReplaceAllStringFunc(command, func(w string) string {
		if rest, ok := strings.CutPrefix(strings.TrimPrefix(w, "./"), in+"/"); ok && rest != "" && !there(w) && there(rest) {
			return rest
		}
		return w
	})
}

// commandAgain is a command that went wrong (result) since a program has another name here, with that name ("": it
// didn't).
func (ts *toolSet) commandAgain(a toolArgs, result string) (again, why string) {
	m := notFound.FindStringSubmatch(result)
	if m == nil || ts.app == nil || ts.app.tools == nil || ts.app.tools.Path("python") == "" {
		return "", ""
	}
	as := firstOf(m[1], m[2])
	again = regexp.MustCompile(`(^|[\s;&|(])`+as+`(\s|$)`).ReplaceAllString(a.Command, "${1}"+as+"3${2}")
	if again == a.Command {
		return "", ""
	}
	return again, "it's called " + as + "3 here"
}

// withArg is a call's arguments with one of them changed.
func withArg(tool string, args json.RawMessage, name, to string) json.RawMessage {
	m := map[string]json.RawMessage{}
	if json.Unmarshal(args, &m) != nil {
		return args
	}
	for k := range m { // under its own name alone: models have others for it
		if k != name && argName(tool, k) == name {
			delete(m, k)
		}
	}
	m[name] = jsonString(to)
	b, err := json.Marshal(m)
	if err != nil {
		return args
	}
	return b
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
	err = walkDir(root, func(p string, d fs.DirEntry, err error) error {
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
		if d.Type().IsRegular() && ts.shutsTo(p) == "" {
			out = append(out, "`"+relIn(root, p)+"`")
		}
		return nil
	})
	if err != nil || len(out) > nearFiles || met > 10*nearFiles {
		return nil
	}
	return out
}
