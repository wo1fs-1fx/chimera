package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// putSkill writes a skill's files into dir/name, all of them last changed an hour ago.
func putSkill(t *testing.T, dir, name string, files map[string]string) string {
	t.Helper()
	home := filepath.Join(dir, name)
	for p, text := range files {
		full := filepath.Join(home, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	settleSkill(t, home)
	return home
}

// settleSkill dates everything in a skill's folder an hour back, as if it had lain there.
func settleSkill(t *testing.T, home string) {
	t.Helper()
	ago := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := filepath.Walk(home, func(p string, _ os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, ago, ago)
	}); err != nil {
		t.Fatal(err)
	}
}

const cachedSkillMD = "---\nname: %s\ndescription: A test skill.\n---\n# Notes\n"

// Looking at the skills reads their files once; after that only a file or folder that changed is
// read again, whatever changed it.
func TestASkillIsReadAgainOnlyWhenItChanges(t *testing.T) {
	dir := t.TempDir()
	s := &SkillStore{dir: dir, checking: map[string]bool{}, queued: map[string]bool{}, queue: make(chan string, 8)}
	md := strings.Replace(cachedSkillMD, "%s", "one", 1)
	one := putSkill(t, dir, "one", map[string]string{"SKILL.md": md, "templates/page.html": "<p>first</p>", "tests/page.test.js": "T.assert(1)"})
	putSkill(t, dir, "two", map[string]string{"SKILL.md": strings.Replace(cachedSkillMD, "%s", "two", 1), "templates/page.html": "<p>two</p>"})
	look := func() Skill {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cacheAt = time.Time{} // the list is over 2 s old
		for _, sk := range s.listLocked() {
			if sk.Name == "one" {
				return sk
			}
		}
		return Skill{}
	}
	first := look()
	read := s.reads[one]
	if first.Hash == "" || read == nil {
		t.Fatalf("not read: %+v", first)
	}
	if got := look(); got.Hash != first.Hash || s.reads[one] != read {
		t.Fatal("a skill nothing changed in was read again")
	}
	// The hash is still the one kept in skills.json: every file's path and bytes.
	if _, want, _ := skillFiles(os.DirFS(one)); want != first.Hash {
		t.Fatalf("hash %s, want %s", first.Hash, want)
	}

	page := filepath.Join(one, "templates", "page.html")
	was, err := os.Stat(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		what string
		do   func() error
	}{
		{"a file written over with as many letters", func() error { return os.WriteFile(page, []byte("<p>later</p>"), 0o644) }},
		{"a file put back as it was, its old date too, but longer", func() error {
			if err := os.WriteFile(page, []byte("<p>later!</p>"), 0o644); err != nil {
				return err
			}
			return os.Chtimes(page, was.ModTime(), was.ModTime())
		}},
		{"a new file", func() error { return os.WriteFile(filepath.Join(one, "templates", "b.html"), []byte("b"), 0o644) }},
		{"a file renamed", func() error {
			return os.Rename(filepath.Join(one, "templates", "b.html"), filepath.Join(one, "templates", "c.html"))
		}},
		{"a file taken out", func() error { return os.Remove(filepath.Join(one, "templates", "c.html")) }},
		{"a new folder with a file", func() error {
			if err := os.MkdirAll(filepath.Join(one, "assets", "deep"), 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(one, "assets", "deep", "x.txt"), []byte("x"), 0o644)
		}},
		{"its SKILL.md", func() error {
			return os.WriteFile(filepath.Join(one, "SKILL.md"), []byte(strings.Replace(md, "A test skill.", "A best skill.", 1)), 0o644)
		}},
	} {
		before := look()
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		if got := look(); got.Hash == before.Hash {
			t.Errorf("%s wasn't noticed", c.what)
		}
		settleSkill(t, one)
		look()
		read := s.reads[one]
		if look(); s.reads[one] != read {
			t.Errorf("after %s: read again though nothing changed since", c.what)
		}
	}
	if got := look(); got.Description != "A best skill." {
		t.Errorf("its description is still %q", got.Description)
	}

	// A folder that goes is gone from the list, and from what's kept.
	if err := os.RemoveAll(one); err != nil {
		t.Fatal(err)
	}
	if got := look(); got.Name != "" || s.reads[one] != nil {
		t.Errorf("a skill taken out is still there: %+v", got)
	}
}

// Two changes in one tick of a coarse clock: a file written just before it was read is read again
// until its time is old enough to tell the next change by.
func TestASkillChangedJustNowIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	s := &SkillStore{dir: dir, checking: map[string]bool{}, queued: map[string]bool{}, queue: make(chan string, 8)}
	home := putSkill(t, dir, "one", map[string]string{"SKILL.md": strings.Replace(cachedSkillMD, "%s", "one", 1), "templates/page.html": "aaaa"})
	page := filepath.Join(home, "templates", "page.html")
	now := time.Now().Truncate(time.Second)
	put := func(text string) { // as a drive that keeps whole seconds would
		if err := os.WriteFile(page, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(page, now, now); err != nil {
			t.Fatal(err)
		}
	}
	hash := func() string {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.cacheAt = time.Time{}
		return s.listLocked()[0].Hash
	}
	put("bbbb")
	first := hash()
	put("cccc")
	if hash() == first {
		t.Fatal("the second change in the same second wasn't noticed")
	}
}

// A file dated in the future (copied from a computer whose clock is wrong) isn't read for ever.
func TestASkillDatedInTheFutureIsReadOnce(t *testing.T) {
	dir := t.TempDir()
	s := &SkillStore{dir: dir, checking: map[string]bool{}, queued: map[string]bool{}, queue: make(chan string, 8)}
	home := putSkill(t, dir, "one", map[string]string{"SKILL.md": strings.Replace(cachedSkillMD, "%s", "one", 1)})
	later := time.Now().Add(24 * time.Hour)
	if err := os.Chtimes(filepath.Join(home, "SKILL.md"), later, later); err != nil {
		t.Fatal(err)
	}
	s.List()
	read := s.reads[home]
	s.cacheAt = time.Time{}
	if s.List(); read == nil || s.reads[home] != read {
		t.Error("read again")
	}
}

// All of Chimera's own skills, looked at as the engines' view does: the first look reads them,
// the next ones only compare times (run with -bench Skill; about 1 ms against 21 on an M3 Ultra).
func BenchmarkSkillListAtRest(b *testing.B) {
	s := NewSkillStore(nil, b.TempDir())
	s.installBuiltins()
	ago := time.Now().Add(-time.Hour)
	_ = filepath.Walk(s.dir, func(p string, _ os.FileInfo, _ error) error { return os.Chtimes(p, ago, ago) })
	s.List()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.cacheAt = time.Time{}
		if len(s.List()) == 0 {
			b.Fatal("no skills")
		}
	}
}
