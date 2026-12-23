package main

// A chat's folder's notes file (CHIMERA.md, else AGENTS.md, else CLAUDE.md: the one
// folderNotes reads), seen and changed from the chat's Session panel (Nov 27, the user's
// ask). Writing it is the same as saving a file there (save_files.go): only that name at
// the top of the chat's folder, never through a link, written whole. A chat that started
// with the file is told what changed on your next message, as with any notes (chat_notes.go).

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const notesFileMax = 100_000 // bytes you can write from the page; models read the first 20,000 characters

type notesFileView struct {
	Folder string `json:"folder"`
	Name   string `json:"name"`             // the file it reads, or CHIMERA.md for a new one
	Exists bool   `json:"exists"`           // it's there now
	Text   string `json:"text"`             // all of it, as it is on disk
	Skip   string `json:"skip,omitempty"`   // why chats leave it out (planted words, can't be read)
	Unread string `json:"unread,omitempty"` // it's there, but Chimera can't read it: it isn't written over then
	Others string `json:"others,omitempty"` // a later name in the order that's also there, so not read
}

// notesFileIn finds the folder's notes file as folderNotes does: the first of the names
// that's a plain file (not a link or a folder).
func notesFileIn(folder string) (name string, exists bool, others string) {
	for _, n := range folderNoteNames {
		fi, err := os.Lstat(filepath.Join(folder, n))
		if err != nil || !fi.Mode().IsRegular() {
			continue
		}
		if name == "" {
			name, exists = n, true
		} else if others == "" {
			others = n
		}
	}
	if name == "" {
		name = folderNoteNames[0]
	}
	return name, exists, others
}

func readNotesFile(folder string) (notesFileView, error) {
	v := notesFileView{Folder: folder}
	if folder == "" {
		return v, nil
	}
	v.Name, v.Exists, v.Others = notesFileIn(folder)
	if !v.Exists {
		return v, nil
	}
	var raw []byte
	f, err := os.Open(filepath.Join(folder, v.Name))
	if err == nil {
		raw, err = io.ReadAll(io.LimitReader(f, notesFileMax+1))
		f.Close()
	}
	if err != nil {
		v.Skip = "Chimera couldn't read it."
		v.Unread = "Chimera can't read " + v.Name + " there, so it leaves it alone. Its permissions may be why."
		return v, nil
	}
	if len(raw) > notesFileMax {
		return v, errors.New("it's over 100 KB: change it in a text editor")
	}
	if !utf8.Valid(raw) { // some of its letters would come back as question marks, and be saved as those
		return v, errors.New(v.Name + " is in an older text encoding, and saving it here would damage it: change it in a text editor")
	}
	v.Text = string(raw)
	if _, _, skip := folderNotes(folder); skip != "" {
		v.Skip = skip
	}
	return v, nil
}

// writeNotesFile writes the folder's notes file whole: the one there, else CHIMERA.md.
func writeNotesFile(folder, text string) (notesFileView, error) {
	if len(text) > notesFileMax {
		return notesFileView{}, errors.New("that's over 100 KB: keep a notes file short, the models read its first 20,000 characters")
	}
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return notesFileView{}, errors.New("the chat's folder isn't there")
	}
	name, exists, _ := notesFileIn(root)
	if v, err := readNotesFile(root); err == nil && v.Unread != "" { // what's in it would be gone, and nobody saw it
		return notesFileView{}, errors.New(v.Unread)
	}
	dst, err := saveTarget(root, name, false)
	if err != nil {
		return notesFileView{}, err
	}
	mode := os.FileMode(0o644)
	if exists {
		st, err := os.Lstat(dst)
		if err != nil || !st.Mode().IsRegular() {
			return notesFileView{}, errors.New("there's a folder or a link by that name")
		}
		mode = st.Mode().Perm()
	}
	if err := writeReal(dst, []byte(text), mode); err != nil {
		return notesFileView{}, err
	}
	return readNotesFile(folder)
}

// GET and PUT /api/sessions/{id}/notes-file ({text}): the chat's folder's notes file.
func (a *App) handleNotesFile(w http.ResponseWriter, r *http.Request) {
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if r.Method == http.MethodGet {
		v, err := readNotesFile(sess.Folder)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, v)
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &req, notesFileMax*2); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if sess.Folder == "" {
		writeErr(w, 409, "This chat has no folder yet: choose one in Session first.")
		return
	}
	v, err := writeNotesFile(sess.Folder, cleanFileText(req.Text))
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	a.changed(revNotes)
	writeJSON(w, 200, v)
}

// cleanFileText keeps a file's words as typed, without the control, zero-width and
// direction characters cleanNoteText also takes out (line ends become \n).
func cleanFileText(s string) string {
	var b strings.Builder
	for _, r := range strings.ToValidUTF8(strings.ReplaceAll(s, "\r\n", "\n"), "") {
		if (r != '\n' && r != '\t' && unicode.IsControl(r)) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}
