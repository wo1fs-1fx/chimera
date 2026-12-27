package main

// Saving a message's files into its chat's folder ("Save files" under a message on
// the chat page). An engine can't write files, so it prints each one in a fenced
// code block with its path on the line above (modelNote asks it to); the page finds
// those blocks (fileBlocks in app.js) and sends them here. A file lands only in the
// chat's folder, by its relative path as written (the code that loads it uses that
// path, so it's refused rather than renamed), never through a link out of the
// folder; a different file already there is replaced only when asked; and nothing
// is made runnable unless asked, and then only a script ending .command or .sh.

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

type saveFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Replace bool   `json:"replace,omitempty"` // a different file has that name: replace it
	Run     bool   `json:"run,omitempty"`     // let it run when double-clicked (.command and .sh only)
}

// saveResult is what happened to one file or, in a dry run, what would.
type saveResult struct {
	Path   string `json:"path"`
	Status string `json:"status"` // a dry run: new, same, changed or refused; else saved, same, skipped, refused or failed
	Reason string `json:"reason,omitempty"`
	Lines  int    `json:"lines,omitempty"` // the file already there: its lines
	Runs   bool   `json:"runs,omitempty"`  // it's allowed to run (now)
}

const saveFilesMax = 500

// handleSaveFiles: POST /api/sessions/{id}/save-files {files, dry}. A chat with no
// folder gets one, as when files are attached (not in a dry run).
func (a *App) handleSaveFiles(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Files []saveFile `json:"files"`
		Dry   bool       `json:"dry"`
	}
	if err := readJSON(r, &req, 64<<20); err != nil || len(req.Files) == 0 {
		writeErr(w, 400, "no files")
		return
	}
	if len(req.Files) > saveFilesMax {
		writeErr(w, 400, fmt.Sprintf("save up to %d files at once", saveFilesMax))
		return
	}
	id := r.PathValue("id")
	sess, err := a.sessions.Get(id)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	folder, made := sess.Folder, false
	if folder == "" && !req.Dry {
		if folder, err = a.sessions.NewFolder(sess.Title); err != nil {
			writeErr(w, 500, "couldn't make a folder for this chat: "+err.Error())
			return
		}
		made = true
		if _, err := a.sessions.Edit(id, func(s *Session) {
			if s.Folder == "" {
				s.Folder = folder
			} else {
				folder, made = s.Folder, false // one was picked meanwhile
			}
		}); err != nil {
			writeErr(w, 500, err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]any{"folder": folder, "made": made, "results": a.saveChatFiles(folder, req.Files, req.Dry)})
}

// saveChatFiles saves files into folder (or, dry, says what saving would do).
func (a *App) saveChatFiles(folder string, files []saveFile, dry bool) []saveResult {
	out := make([]saveResult, len(files))
	root := ""
	if folder != "" {
		if !dry {
			_ = os.MkdirAll(folder, 0o755)
		}
		if real, err := filepath.EvalSymlinks(folder); err == nil {
			root = real
		} else if !dry {
			for i, f := range files {
				out[i] = saveResult{Path: f.Path, Status: "failed", Reason: "the chat's folder isn't there"}
			}
			return out
		}
	}
	seen := map[string]bool{} // most Mac disks don't tell case apart
	for i, f := range files {
		res := &out[i]
		res.Path = f.Path
		refuse := func(why string) { res.Status, res.Reason = "refused", why }
		rel, err := cleanSavePath(f.Path)
		if err == nil && seen[strings.ToLower(rel)] {
			err = errors.New("another file here has that name")
		}
		if err != nil {
			refuse(err.Error())
			continue
		}
		seen[strings.ToLower(rel)] = true
		res.Path = rel
		if root == "" { // a dry run in a chat with no folder yet: all of them are new
			res.Status = "new"
			continue
		}
		dst, err := saveTarget(root, rel, !dry)
		if err != nil {
			refuse(err.Error())
			continue
		}
		exists, mode := false, os.FileMode(0o644)
		var have []byte
		if st, err := os.Lstat(dst); err == nil {
			if !st.Mode().IsRegular() {
				refuse("there's a folder or a link by that name")
				continue
			}
			if have, err = os.ReadFile(dst); err != nil {
				refuse("can't read the file already there")
				continue
			}
			exists, mode = true, st.Mode().Perm()
			res.Lines, res.Runs = lineCount(have), mode&0o111 != 0
		} else if !errors.Is(err, os.ErrNotExist) {
			refuse("can't look at that path")
			continue
		}
		content := f.Content
		if low := strings.ToLower(rel); strings.HasSuffix(low, ".bat") || strings.HasSuffix(low, ".cmd") {
			content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\n", "\r\n") // Windows' own line ends
		}
		same := exists && string(have) == content
		run := f.Run && isScriptName(rel)
		if dry {
			switch {
			case same:
				res.Status = "same"
			case exists:
				res.Status = "changed"
			default:
				res.Status = "new"
			}
			continue
		}
		if run {
			mode |= (mode & 0o444) >> 2 // runnable by whoever can read it
		}
		switch {
		case same:
			res.Status = "same"
			if run && !res.Runs {
				if err := os.Chmod(dst, mode); err != nil {
					res.Reason = "couldn't let it run: " + err.Error()
				} else {
					res.Runs = true
				}
			}
		case exists && !f.Replace:
			res.Status, res.Reason = "skipped", "a different file has that name"
		default:
			if err := a.savedOver(dst, func() error { return writeReal(dst, []byte(content), mode) }); err != nil {
				res.Status, res.Reason = "failed", err.Error()
			} else {
				res.Status, res.Runs = "saved", mode&0o111 != 0
			}
		}
	}
	return out
}

// cleanSavePath checks a file's path for the chat's folder: relative, staying
// inside it, no hidden files, and nothing a file name can't hold here. It isn't
// changed to fit, since the code that loads the file uses the path as written.
func cleanSavePath(p string) (string, error) {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	if p == "" {
		return "", errors.New("that file has no path")
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") || (len(p) > 1 && p[1] == ':') {
		return "", errors.New("only paths inside the chat's folder")
	}
	var parts []string
	for _, seg := range strings.Split(p, "/") {
		switch {
		case seg == "" || seg == ".":
			continue
		case seg == "..":
			return "", errors.New("a path can't leave the chat's folder")
		case strings.HasPrefix(seg, "."):
			return "", errors.New("hidden files aren't saved")
		case utf8.RuneCountInString(seg) > 100:
			return "", fmt.Errorf("%q is too long a name", seg)
		case seg != strings.TrimSpace(seg) || safeAttachName(seg) != seg:
			return "", fmt.Errorf("%q has characters a file name can't have here", seg)
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "", errors.New("that file has no path")
	}
	if len(parts) > 16 {
		return "", errors.New("that file is too many folders deep")
	}
	return strings.Join(parts, "/"), nil
}

// saveTarget is where a file goes in the chat's folder (root, with its links
// resolved), by its real path there. The deepest folder on the way that exists must lead to a folder
// inside root, since it may be a link; with create, the missing ones are made in it.
func saveTarget(root, rel string, create bool) (string, error) {
	dst := filepath.Join(root, filepath.FromSlash(rel))
	dir := filepath.Dir(dst)
	have := dir
	for {
		if _, err := os.Lstat(have); err == nil || have == root || filepath.Dir(have) == have {
			break
		}
		have = filepath.Dir(have)
	}
	real, err := filepath.EvalSymlinks(have)
	if err != nil || !insideRoot(root, real) {
		return "", errors.New("that path leads out of the chat's folder")
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", filepath.Base(have))
	}
	if real != have { // a link to another folder in it: the file's own place is there
		rest, _ := filepath.Rel(have, dst)
		dst = filepath.Join(real, rest)
	}
	if create && have != dir {
		if err := makeFolder(filepath.Dir(dst)); errors.Is(err, errElsewhere) {
			return "", errors.New("that path leads out of the chat's folder")
		} else if err != nil {
			return "", err
		}
	}
	return dst, nil
}

func insideRoot(root, p string) bool {
	return p == root || strings.HasPrefix(p, root+string(filepath.Separator))
}

// isScriptName: a file that can be let run from the Finder.
func isScriptName(p string) bool {
	low := strings.ToLower(p)
	return strings.HasSuffix(low, ".command") || strings.HasSuffix(low, ".sh")
}

// writeSaved writes a file whole: into a hidden file beside it, then renamed over it.
func writeSaved(dst string, data []byte, mode os.FileMode) error {
	in, err := heldAsItIs(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer in.close()
	return in.save(filepath.Base(dst), data, mode)
}

// writeReal is writeSaved for a place in a chat's folder or past it, by its real path: not through a link that's on the
// way by then (files_held.go).
func writeReal(dst string, data []byte, mode os.FileMode) error {
	in, err := holdFolder(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer in.close()
	return in.save(filepath.Base(dst), data, mode)
}

var staysWithIt = inItsPlace // tests play a system that has nothing of the kind

func (h *heldFolder) save(name string, data []byte, mode os.FileMode) error {
	tmp := ".chimera-save-" + randomID(6)
	f, err := h.create(tmp, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if e := f.Chmod(mode); err == nil && runtime.GOOS != "windows" { // it takes the file's name with its mode
		err = e
	}
	var access []byte
	if was, e := h.open(name); e == nil { // to its person it's the same file as before
		access = staysWithIt(was, f)
		was.Close()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = renameIn(h, tmp, h, name)
	}
	if err != nil {
		_ = h.remove(tmp)
		return err
	}
	if access != nil {
		if now, e := h.open(name); e == nil {
			setAccess(now, access)
			now.Close()
		}
	}
	return nil
}

func lineCount(b []byte) int {
	if len(b) == 0 {
		return 0
	}
	n := strings.Count(string(b), "\n")
	if b[len(b)-1] != '\n' {
		n++
	}
	return n
}
