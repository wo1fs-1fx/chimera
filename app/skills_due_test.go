package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// skillsToTest is a store with four small skills, and tells which were tested; how says how a test goes.
func skillsToTest(t *testing.T, how func(name string) string) (s *SkillStore, tested func() []string) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range []string{"one", "two", "three", "four"} {
		p := filepath.Join(dir, "skills", n, "templates")
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		md := "---\nname: " + n + "\ndescription: a small page\n---\nWords.\n"
		if err := os.WriteFile(filepath.Join(dir, "skills", n, "SKILL.md"), []byte(md), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "page.html"), []byte("<html>"+n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s = NewSkillStore(nil, dir)
	var mu sync.Mutex
	var names []string
	s.test = func(dir string) SkillCheck {
		n := filepath.Base(dir)
		mu.Lock()
		names = append(names, n)
		mu.Unlock()
		_, hash, _ := skillFiles(os.DirFS(dir))
		return SkillCheck{Hash: hash, At: time.Now(), Status: how(n)}
	}
	return s, func() []string {
		mu.Lock()
		defer mu.Unlock()
		slices.Sort(names)
		return names
	}
}

func skillStatusOf(s *SkillStore, name string) string {
	if sk, ok := s.Get(name); ok && sk.Check != nil {
		return sk.Check.Status
	}
	return ""
}

// allChecked runs what checkLoop does until nothing waits.
func allChecked(s *SkillStore) {
	for {
		select {
		case name := <-s.queue:
			s.mu.Lock()
			delete(s.queued, name)
			s.mu.Unlock()
			s.wentThrough(name, s.runCheck(name))
		default:
			return
		}
	}
}

// With the internet away, the skills that need it are tried again at each start by one of them alone,
// and all of them once that one could be tested.
func TestSkillsThatNeedTheInternetAreTriedAgainByOneFirst(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", os.Args[0]) // there's one; it isn't started
	online := false
	s, tested := skillsToTest(t, func(n string) string {
		if n != "one" && !online {
			return "untested"
		}
		return "passed"
	})
	s.queueDue()
	allChecked(s)
	if got := tested(); len(got) != 4 {
		t.Fatalf("the first start tested %v", got)
	}
	s.queueDue() // the next start, still away from it
	allChecked(s)
	if got := tested(); len(got) != 5 {
		t.Fatalf("away from the internet, the next start tested %v as well", got[4:])
	}
	online = true
	s.queueDue()
	allChecked(s)
	if got := tested(); len(got) != 8 || skillStatusOf(s, "two") != "passed" || skillStatusOf(s, "three") != "passed" || skillStatusOf(s, "four") != "passed" {
		t.Fatalf("with it back: %v", got)
	}
	s.queueDue()
	allChecked(s)
	if got := tested(); len(got) != 8 {
		t.Fatalf("all tested, and tested again: %v", got)
	}
}

// The one that was to be tried first may be gone by then.
func TestTheNextSkillIsTriedWhenTheFirstIsGone(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", os.Args[0])
	online := false
	s, tested := skillsToTest(t, func(string) string {
		if online {
			return "passed"
		}
		return "untested"
	})
	s.queueDue()
	allChecked(s)
	online = true
	s.queueDue()
	first := <-s.queue
	if err := os.RemoveAll(filepath.Join(s.dir, first)); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	delete(s.queued, first)
	s.cache = nil
	s.mu.Unlock()
	s.wentThrough(first, s.runCheck(first))
	allChecked(s)
	if got := tested(); len(got) != 7 { // four at first, and the three that are left
		t.Fatalf("tested %v", got)
	}
}

// Without a Chrome, each skill is noted as not tested here once, in one go, and not at every start.
func TestWithoutChromeSkillsArentQueuedAtEveryStart(t *testing.T) {
	t.Setenv("CHIMERA_CHROME", filepath.Join(t.TempDir(), "no-such-chrome"))
	s, _ := skillsToTest(t, nil)
	s.test = nil // as it is
	s.queueDue()
	if len(s.queue) != 0 {
		t.Fatalf("%d skills queued with no Chrome here", len(s.queue))
	}
	for _, n := range []string{"one", "two", "three", "four"} {
		sk, _ := s.Get(n)
		if sk.Check == nil || sk.Check.Status != "untested" || !strings.Contains(sk.Check.Why, "there's no Chrome") {
			t.Fatalf("%s: %+v", n, sk.Check)
		}
	}
	before, err := os.Stat(s.path)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	s.queueDue() // the next start
	if after, err := os.Stat(s.path); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Error("skills.json is written again for nothing")
	}
	// A Chrome has come: one of them is tested, and says whether the others can be.
	t.Setenv("CHIMERA_CHROME", os.Args[0])
	s.test = func(string) SkillCheck { return SkillCheck{Status: "passed"} }
	s.queueDue()
	if len(s.queue) != 1 {
		t.Errorf("%d queued", len(s.queue))
	}
}
