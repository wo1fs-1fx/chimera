package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// On Linux a file for each program says what it holds. Four hundred of them were read anew for each hidden Chrome, twenty times
// a second: now only what's new is asked for its group, and only a Chrome's own programs for what they hold.
func TestLookingAtMemoryReadsLittle(t *testing.T) {
	dir := t.TempDir()
	program := func(pid, group, kb int) {
		at := filepath.Join(dir, fmt.Sprint(pid))
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, s := range map[string]string{"stat": fmt.Sprintf("%d (a (strange) name) S 1 %d %d 0 -1\n", pid, group, group), "status": fmt.Sprintf("Name:\tx\nVmRSS:\t 999999 kB\nRssAnon:\t%8d kB\nVmSwap:\t       4 kB\n", kb)} {
			if err := os.WriteFile(filepath.Join(at, name), []byte(s), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	for pid := 1000; pid < 1400; pid++ {
		program(pid, max(pid/10*10, 1040), 96) // each ten are a group, and the first fifty are one as well
	}
	reads := 0
	p := &gameProc{dir: dir, read: func(name string) ([]byte, error) { reads++; return os.ReadFile(name) }}
	look := func() (all []int64) { // as lookAtHolders does, for four Chromes
		p.at, reads = time.Time{}, 0
		for _, group := range []int{1060, 1070, 1080, 1090} {
			all = append(all, p.holds(group)>>10)
		}
		return all
	}
	if got := look(); !slices.Equal(got, []int64{1000, 1000, 1000, 1000}) || reads != 440 {
		t.Errorf("the first look: %d kB with %d files", got, reads)
	}
	if got := look(); !slices.Equal(got, []int64{1000, 1000, 1000, 1000}) || reads != 40 {
		t.Errorf("the second look: %d kB with %d files", got, reads)
	}
	program(2000, 1070, 500000) // a Chrome begins another program, and one of its own is over
	_ = os.RemoveAll(filepath.Join(dir, "1081"))
	if got := look(); !slices.Equal(got, []int64{1000, 501004, 900, 1000}) || reads != 41 {
		t.Errorf("with a new one: %d kB with %d files", got, reads)
	}
	program(1091, 5, 96) // a number that went to somebody else is known within a second
	p.anew = time.Time{}
	if got := look(); got[3] != 900 {
		t.Errorf("with somebody else's: %d kB", got)
	}
}

// A computer that's short of memory ends a hidden Chrome's page, and Linux does so before anything else. That says nothing about
// the piece: it isn't sent back for a loop that fills the memory, another Chrome tries it.
func TestAPageThatTheComputerEnds(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	dir := t.TempDir()
	if err := writeGameFiles(dir, map[string][]byte{"index.html": []byte("<!doctype html><title>x</title><script>window.x = 1;</script>")}); err != nil {
		t.Fatal(err)
	}
	tab, err := gameTabIn(t.Context(), dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer tab.close()
	if err := tab.open("index.html", gameDesk); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); tab.holds.most.Load() == 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
	}
	_, _ = tab.call("Page.crash", nil)
	if err = tab.ask("x", 5*time.Second, nil); !errors.Is(err, errGameSilent) {
		t.Errorf("it held %s: %v", humanBytes(tab.holds.most.Load()), err)
	}
}
