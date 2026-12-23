package main

// A skill's folder is read and hashed once, and again only when something in it changed. The
// skills are listed for every look at the engines (each chat's note names the skills), several
// times a minute while a window is open; reading and hashing them all each time was the most
// this program did at rest. So the times and sizes of a skill's files and folders are kept with
// what was read, and a look compares those: a changed file has another time or size, and a file
// added, renamed or taken out changes the time of its folder.

import (
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// skillMark is a file or folder of a skill as it was when the skill was read.
type skillMark struct {
	path string
	mode fs.FileMode // only what kind of thing it is
	size int64
	mod  time.Time
}

// skillRead is a skill as its folder said, with the marks of all that was read for it.
type skillRead struct {
	sk    *Skill
	marks []skillMark
	at    time.Time // when it was read
}

// skillMarkSettles is how long after a change a file's time is trusted to tell the next change
// apart: some drives keep times to the second, or to two.
const skillMarkSettles = 2 * time.Second

func markOf(path string, fi fs.FileInfo) skillMark {
	m := skillMark{path: path, mode: fi.Mode().Type(), mod: fi.ModTime()}
	if fi.Mode().IsRegular() {
		m.size = fi.Size()
	}
	return m
}

// same says the skill's files and folders are as they were when it was read. One changed just
// before it was read isn't sure to look different after another change, so then it's read again.
func (r *skillRead) same() bool {
	for i, m := range r.marks {
		if r.at.Sub(m.mod).Abs() < skillMarkSettles {
			return false
		}
		look := os.Lstat
		if i == 0 {
			look = os.Stat // its SKILL.md, which is read through a link too
		}
		fi, err := look(m.path)
		if err != nil {
			return false
		}
		if now := markOf(m.path, fi); now.mode != m.mode || now.size != m.size || !now.mod.Equal(m.mod) {
			return false
		}
	}
	return len(r.marks) > 0
}

// readSkill is readSkillDir with what was read before for that folder, when nothing in it changed.
func (s *SkillStore) readSkill(dir string) (*skillRead, error) {
	if r := s.reads[dir]; r != nil && r.same() {
		return r, nil
	}
	r := &skillRead{at: time.Now()}
	md := filepath.Join(dir, "SKILL.md")
	fi, err := os.Stat(md)
	if err != nil {
		return nil, err
	}
	r.marks = append(r.marks, markOf(md, fi)) // before it's read, so a change meanwhile shows
	sk, err := readSkillDirMarked(dir, func(p string, fi fs.FileInfo) {
		r.marks = append(r.marks, markOf(filepath.Join(dir, filepath.FromSlash(p)), fi))
	})
	if err != nil {
		return nil, err
	}
	r.sk = sk
	return r, nil
}
