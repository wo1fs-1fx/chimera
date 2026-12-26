package main

// Files a skill's pages load from beside them (Dec 2, the iPhone Duo skills). A skill's
// SKILL.md names files of its assets/ in metadata.beside ("duo.js"); whenever the skill
// goes with a message (giveSkills) or an engine reads it (read_skill), Chimera puts
// them into the chat's folder, making the chat one when it has none. The page the
// model writes loads them as its template does (<script src="duo.js">), as the skill's
// test had them (its assets/ are the page's folder there), so the model never writes
// them out: duo.js, the Duo block that fits a game to the iPhone Duo's screens and
// reads the thumbs, is 8 KB a local model would otherwise copy into every page, where
// a slip breaks the touch controls and the page's play (keys only) wouldn't notice.

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// besideNameRe: a file beside the pages is a plain name in the skill's assets/.
var besideNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// missingBeside is the first file the skill puts beside its pages that it doesn't have.
func missingBeside(sk *Skill) string {
	for _, n := range sk.Beside {
		if !besideNameRe.MatchString(n) || !slices.ContainsFunc(sk.Files, func(f SkillFile) bool { return f.Path == "assets/"+n }) {
			return n
		}
	}
	return ""
}

// putBeside puts a skill's files beside the page, in folder. A file already there with
// the same bytes is left as it is, and one whose first line is the skill's (an older
// copy of it) brought up to date; anything else of that name is someone's own and
// stays, which is an error. A file that's the person's to change (Yours) goes there with a
// mark, and is only brought up to date while nobody has changed it.
func putBeside(sk Skill, folder string) ([]string, error) {
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, errors.New("the chat's folder can't be opened")
	}
	var put []string
	for _, name := range sk.Beside {
		data, err := os.ReadFile(filepath.Join(sk.Dir, "assets", name))
		if err != nil || !besideNameRe.MatchString(name) {
			return put, fmt.Errorf("the skill's %s can't be read", name)
		}
		yours := slices.Contains(sk.Yours, name)
		if yours {
			data = markedCopy(data)
		}
		dst, err := saveTarget(root, name, false)
		if err != nil {
			return put, err
		}
		if st, err := os.Lstat(dst); err == nil {
			if !st.Mode().IsRegular() {
				return put, fmt.Errorf("the %s in the chat's folder isn't a plain file", name)
			}
			old, err := readReal(dst)
			if err != nil {
				return put, err
			}
			if bytes.Equal(old, data) || yours && !asItWasPut(old) {
				put = append(put, name)
				continue
			}
			if !yours && !sameFirstLine(old, data) {
				return put, fmt.Errorf("the chat's folder has a %s of its own, which Chimera leaves as it is", name)
			}
		}
		if err := writeReal(dst, data, 0o644); err != nil {
			return put, err
		}
		put = append(put, name)
	}
	return put, nil
}

// copyMark ends a file that's the person's to change: a sum of all before it, so a copy that was changed since shows it.
const copyMark = "\n// Chimera's mark: until this file is changed, a newer one may take its place. "

func markedCopy(data []byte) []byte {
	return fmt.Appendf(bytes.Clone(data), "%s%x\n", copyMark, sha256.Sum256(data))
}

func asItWasPut(copied []byte) bool {
	i := bytes.LastIndex(copied, []byte(copyMark))
	return i >= 0 && bytes.Equal(copied, markedCopy(copied[:i]))
}

// changedBeside names the files of a skill that are the person's to change and were changed in this folder: they stay, so
// what the skill's own have got since isn't in them.
func changedBeside(sk Skill, folder string) (out []string) {
	for _, n := range sk.Yours {
		if b, err := readReal(filepath.Join(folder, n)); err == nil && slices.Contains(sk.Beside, n) && !asItWasPut(b) {
			out = append(out, n)
		}
	}
	return out
}

// keptYours says so to the person.
func keptYours(names []string) string {
	if len(names) > 1 {
		return fmt.Sprintf("This chat's %s have changes of your own, so they stay as you left them.", andList(names))
	}
	return fmt.Sprintf("This chat's %s has changes of your own, so it stays as you left it.", andList(names))
}

func sameFirstLine(a, b []byte) bool {
	la, _, _ := bytes.Cut(a, []byte("\n"))
	lb, _, _ := bytes.Cut(b, []byte("\n"))
	lb = bytes.TrimSpace(lb)
	return len(lb) > 0 && bytes.Equal(bytes.TrimSpace(la), lb)
}

// besideWords is what the model is told of the files put beside its page. That they load in the chat as well has to be
// said: asked for "one complete HTML file", a model took one for a risk and drew a game's pictures point by point itself
// (Dec 26 2026).
func besideWords(put []string) string {
	if len(put) == 0 {
		return ""
	}
	it, are := "it", "it's"
	if len(put) > 1 {
		it, are = "them", "they're"
	}
	return fmt.Sprintf("Chimera put %s into this chat's folder, beside the page, as the skill's test had %s. The page loads %s as the template does, and %s there wherever the page is shown, in this chat too, so build on %s. Keep those lines, and don't write %s out, change %s or make something of your own in %s place.",
		andList(put), it, it, are, it, it, it, map[bool]string{false: "its", true: "their"}[len(put) > 1])
}

// putSkillsBeside puts the files the given skills' pages load into the chat's folder,
// making it one when it has none, and gives the skill line's words for them; what
// can't be put is a note on the reply.
func (g *GenManager) putSkillsBeside(gen *generation, names []string) string {
	var sks []Skill
	for _, n := range names {
		if sk, ok := g.app.skills.Get(n); ok && len(sk.Beside) > 0 {
			sks = append(sks, sk)
		}
	}
	if len(sks) == 0 {
		return ""
	}
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		return ""
	}
	folder := sess.Folder
	if folder == "" {
		folder, err = g.folderMaker(gen, sess.ID, sess.Title)()
	} else {
		err = os.MkdirAll(folder, 0o755)
	}
	if err != nil {
		gen.addNote("Chimera couldn't give this chat a folder for the files its page loads (" + err.Error() + "), so the page may not run here.")
		return ""
	}
	var put []string
	for _, sk := range sks {
		p, err := putBeside(sk, folder)
		put = append(put, p...)
		if err != nil {
			gen.addNote(fmt.Sprintf("Chimera couldn't put the skill %s's %s beside the page: %v.", sk.Name, andList(sk.Beside), err))
		}
		if own := changedBeside(sk, folder); len(own) > 0 {
			gen.addNote(keptYours(own))
		}
	}
	return besideWords(put)
}

// putBeside, for an engine reading a skill: its files go into the chat's folder once a
// reply, and the words for them with what read_skill gives.
func (ts *toolSet) putBeside(sk Skill) string {
	if len(sk.Beside) == 0 || ts.skills["beside:"+sk.Name] {
		return ""
	}
	ts.skills["beside:"+sk.Name] = true
	read := fmt.Sprintf("read it with read_skill (file \"assets/%s\") and put it in the page in place of its line.", sk.Beside[0])
	if ts.folder == "" && ts.makeFolder != nil {
		folder, err := ts.makeFolder()
		if err != nil {
			return fmt.Sprintf("This chat has no folder, and Chimera couldn't make one (%v), so the skill's %s isn't beside the page: %s", err, andList(sk.Beside), read)
		}
		ts.folder = folder
	}
	if ts.folder == "" {
		return fmt.Sprintf("This chat has no folder, so the skill's %s isn't beside the page: %s", andList(sk.Beside), read)
	}
	put, err := putBeside(sk, ts.folder)
	if err != nil {
		return fmt.Sprintf("Chimera couldn't put the skill's %s beside the page (%v): %s", andList(sk.Beside), err, read)
	}
	words := besideWords(put)
	if own := changedBeside(sk, ts.folder); len(own) > 0 {
		words += fmt.Sprintf(" The person has changed %s there by hand: leave it as it is.", andList(own))
	}
	return words
}
