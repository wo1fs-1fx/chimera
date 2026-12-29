package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// What a run made stands under its block: its pages play there, and its pictures, 3D models, films and songs show as they
// do under any reply. Until Dec 28 2026 a run could only leave words, so a scene that four computers had been at for three
// hours ended in "1 of 5 repairs made the film better" (the user: "in this screenshot id think the whale scene would be
// here but i dont see it").
//
// Whoever leads the run names a folder on this computer, and what in it is to be shown:
//
//	PATCH /api/runs/{id}  {made: {folder: "/…/harbour", show: ["index.html", "film/dawn.png"]}}
//
// All of the folder is copied into the chat's own. So a page finds what it loads, whatever becomes of the script's folder,
// and a model can go on with it when you write on in the run's chat. It may come while the run goes on, and again with
// each version: the newer files take the older ones' places.

// runBrought is what a run brings.
type runBrought struct {
	Folder string   `json:"folder"`
	Show   []string `json:"show"`
}

const (
	runMadeFiles = 5000      // files in the folder
	runMadeBytes = 2 << 30   // and what they may take together
	runMadeShown = 24        // of them shown under the block
	runMadeOne   = 200 << 20 // a picture, a 3D model or a film, of which the chat keeps a copy
)

// runBrings puts what a run made into its chat, and says there what's to be shown of it.
func (a *App) runBrings(ctx context.Context, id string, q runBrought) error {
	from, err := cleanChatFolder(q.Folder)
	if err == nil {
		from, err = filepath.EvalSymlinks(from)
	}
	if err != nil {
		return err
	}
	show, err := runShows(from, q.Show)
	if err != nil {
		return err
	}
	a.runBringing.Lock() // two versions at once would come out mixed
	defer a.runBringing.Unlock()
	defer a.underWay("what a run made is being copied into its chat")()
	s, err := a.sessions.Get(id)
	if err != nil {
		return err
	}
	run := longRunOf(s)
	if run == nil {
		return os.ErrNotExist
	}
	folder, to, err := a.runFolder(s, run)
	if err != nil {
		return err
	}
	if to != from {
		files, err := runCopies(from, to)
		if err != nil {
			return err
		}
		for _, rel := range files {
			if err := copyIntoChat(ctx, from, to, rel); err != nil {
				return fmt.Errorf("%s couldn't be copied into the chat's folder: %s", rel, osWords(err))
			}
		}
	}
	under, err := filepath.Rel(folder, to) // where in the chat's folder it went: "." nearly always
	if err != nil {
		return err
	}
	var pages []string
	var files, was []SessionFile
	for _, rel := range show {
		at := path.Join(filepath.ToSlash(under), rel)
		if ext := strings.ToLower(path.Ext(rel)); ext == ".html" || ext == ".htm" {
			pages = append(pages, at)
			continue
		}
		data, err := readInside(to, rel)
		if err != nil {
			return err
		}
		f, err := a.sessions.SaveFile(id, path.Base(rel), madeMIME(rel), data)
		if err != nil {
			return err
		}
		f.Path = at
		files = append(files, f)
	}
	if s.Start == nil { // a run from before 1.5.2 has none
		// Outside Edit: it reads the groups, which takes the chats' lock. Inside it, 1.5.2 waited for itself for good, and with it
		// whoever opened a chat (Dec 28 2026, on the user's Mac).
		a.startOlder(s, time.Now())
		if _, err := a.sessions.Edit(id, func(now *Session) {
			if now.Start == nil {
				now.Start = s.Start
			}
		}); err != nil {
			return err
		}
	}
	if err := a.tellRun(id, func(r *LongRun, m *SessionMessage) error {
		was = m.Files
		r.Made, r.Folder = r.Made+1, to
		m.Pages, m.Files = pages, files
		return nil
	}); err != nil {
		return err
	}
	for _, f := range was { // the version before's
		_ = os.Remove(a.sessions.FilePath(id, f.ID))
	}
	return nil
}

// runShows is what's to be shown of a folder, each by its path in it: index.html when nothing is named.
func runShows(folder string, asked []string) ([]string, error) {
	if len(asked) == 0 {
		asked = []string{"index.html"}
	}
	if len(asked) > runMadeShown {
		return nil, fmt.Errorf("a run shows up to %d things", runMadeShown)
	}
	var show []string
	for _, p := range asked {
		rel, err := cleanToolPath(folder, p)
		if err != nil || rel == "" {
			return nil, fmt.Errorf("%q isn't a file in that folder", p)
		}
		full, err := insideFolder(folder, rel)
		if err != nil {
			return nil, fmt.Errorf("there's no %q in that folder", p)
		}
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%q isn't a file in that folder", p)
		}
		if st.Size() > runMadeOne {
			return nil, fmt.Errorf("%q is %s, and %s is the most that can be shown", p, humanBytes(st.Size()), humanBytes(runMadeOne))
		}
		show = append(show, rel)
	}
	return show, nil
}

// runFolder is the chat's folder and the place in it for what its run made: all of it when Chimera made that folder for
// the run, a folder of its own there when you picked it, so that nothing of yours is written over.
func (a *App) runFolder(s *Session, run *LongRun) (folder, to string, err error) {
	if s.Folder != "" {
		if folder, err = cleanChatFolder(s.Folder); err == nil {
			folder, err = filepath.EvalSymlinks(folder)
		}
	}
	if s.Folder == "" || err != nil { // none yet, or it's gone from the disk
		made, err := a.sessions.NewFolder(s)
		if err != nil {
			return "", "", err
		}
		if folder, err = filepath.EvalSymlinks(made); err != nil {
			return "", "", err
		}
		// The run knows it as its own from now on: when what follows breaks off, the next try goes there and not into one within it.
		_, err = a.sessions.Edit(s.ID, func(s *Session) {
			s.Folder = made
			if r := longRunOf(s); r != nil {
				r.Folder = folder
			}
		})
		return folder, folder, err
	}
	if run.Folder != "" && (run.Folder == folder || insideRoot(folder, run.Folder)) {
		return folder, run.Folder, os.MkdirAll(run.Folder, 0o755)
	}
	name := folderNameFrom(s.Title)
	for i := 1; i < 1000; i++ { // one that isn't there yet: an earlier run's stays, and so does a folder of yours with that name
		sub := name
		if i > 1 {
			sub = fmt.Sprintf("%s %d", name, i)
		}
		if to, err = saveTarget(folder, sub+"/x", false); err != nil {
			return "", "", err
		}
		to = filepath.Dir(to)
		if err = os.Mkdir(to, 0o755); errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return "", "", err
		}
		_, err = a.sessions.Edit(s.ID, func(s *Session) { // the next version goes there as well, also when this one breaks off
			if r := longRunOf(s); r != nil {
				r.Folder = to
			}
		})
		return folder, to, err
	}
	return "", "", errors.New("there are too many folders called " + name)
}

// runCopies is the files of from that to doesn't have as they are, by their paths there. Hidden ones and links stay behind.
func runCopies(from, to string) ([]string, error) {
	var out []string
	n, size := 0, int64(0)
	err := walkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != from && strings.HasPrefix(d.Name(), ".") || p == to {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		if n, size = n+1, size+st.Size(); n > runMadeFiles || size > runMadeBytes {
			return fmt.Errorf("that folder holds more than a run can bring (%s files, %s): name one with just what it made", fmtNum(runMadeFiles), humanBytes(runMadeBytes))
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		if have, err := os.Lstat(filepath.Join(to, rel)); err == nil && have.Mode().IsRegular() && have.Size() == st.Size() && have.ModTime().Equal(st.ModTime()) {
			return nil
		}
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err == nil && n == 0 {
		err = errors.New("there's nothing in that folder")
	}
	return out, err
}

// copyIntoChat copies a file into the chat's folder at its own path, over the one that's there. On a Mac's own disk that
// takes no room.
func copyIntoChat(ctx context.Context, from, root, rel string) error {
	dst, err := saveTarget(root, rel, true)
	if err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(dst), ".chimera-save-"+randomID(6))
	if err := ownCopy(ctx, filepath.Join(from, filepath.FromSlash(rel)), tmp); err != nil {
		return err
	}
	_ = os.Chmod(tmp, 0o644)
	if err := renameOver(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// runSaid is a reply's words as a model gets them when its chat goes on: a run's say as well where what it made is.
func runSaid(m SessionMessage) string {
	if m.LongRun == nil {
		return m.Content
	}
	at := slices.Clone(m.Pages)
	for _, f := range m.Files {
		if f.Path != "" {
			at = append(at, f.Path)
		}
	}
	if len(at) == 0 {
		return m.Content
	}
	return strings.TrimSpace(m.Content + "\n\n[Chimera: what came of this run is in this chat's folder, and the person sees it here: " + andList(at) + ".]")
}
