package main

// The hidden Chromes (cdp.go) that run now. Each belongs to a reply, a job, a long task or a skill's
// test, which stops it when it's done with it; none may outlive Chimera, or leave its profile behind.
//
// Chimera quits with an update every other day, so what was rare no longer is: Shutdown stops those
// that still run (stopChromes), a watchdog those of a Chimera that was killed (exec_unix.go,
// exec_windows.go), and a start removes the profiles older copies left in the temporary folder.
// (On Dec 22 2026 a Mac had 185 of them, 726 MB.)

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var chromes = struct {
	sync.Mutex
	on      map[*headless]bool // whether it's a skill's test
	closed  bool               // Chimera quits: none may start any more
	leaving int                // profiles still being removed
}{on: map[*headless]bool{}}

type skillsTestKey struct{}

// aSkillsTest marks what's done with ctx as a skill's test, which nothing needs to wait for: it's made
// again (work.go).
func aSkillsTest(ctx context.Context) context.Context {
	return context.WithValue(ctx, skillsTestKey{}, true)
}

// start starts Chrome and its watchdog, unless Chimera is quitting.
func (h *headless) start(ctx context.Context) error {
	chromes.Lock()
	defer chromes.Unlock()
	if chromes.closed {
		return errors.New("Chimera is quitting")
	}
	if err := h.cmd.Start(); err != nil {
		return err
	}
	h.watch = startWatchdog(h.cmd, h.profile)
	go func() { _ = h.cmd.Wait(); close(h.exited) }()
	chromes.on[h] = ctx.Value(skillsTestKey{}) != nil
	return nil
}

// chromeEnded is called once a Chrome has been stopped: its profile goes, and its watchdog with it.
// Chrome's own crash reporter outlives it by a moment and may still write there, so what can't be
// removed yet is tried again a few times, without anybody waiting for it.
func chromeEnded(h *headless) {
	chromes.Lock()
	delete(chromes.on, h)
	chromes.leaving++
	chromes.Unlock()
	left := func() { chromes.Lock(); chromes.leaving--; chromes.Unlock() }
	h.watch.stop()
	ownChromeEnded(h) // asset_tools_chrome.go
	if dropProfile(h.profile) == nil {
		left()
		return
	}
	go func() {
		defer left()
		for _, wait := range []time.Duration{100 * time.Millisecond, 400 * time.Millisecond, time.Second, 3 * time.Second} {
			time.Sleep(wait)
			if dropProfile(h.profile) == nil {
				return
			}
		}
	}()
}

// dropProfile removes a hidden Chrome's profile, and before it the folder Chrome keeps its socket in, which it leaves
// in the temporary folder however it's ended: one for every page that's looked at. The profile has a link to it. Only
// what Chrome puts there goes, and the folder itself once it's empty. (exec_unix.go's watchdog does the same.)
func dropProfile(profile string) error {
	if at, err := os.Readlink(filepath.Join(profile, "SingletonSocket")); err == nil && filepath.Base(at) == "SingletonSocket" {
		in := filepath.Dir(at)
		for _, p := range []string{at, filepath.Join(in, "SingletonCookie"), in} {
			_ = os.Remove(p)
		}
	}
	return os.RemoveAll(profile)
}

// stopChromes stops every hidden Chrome, as Chimera quits; with last, none may start any more.
func stopChromes(last bool) {
	chromes.Lock()
	chromes.closed = chromes.closed || last
	all := make([]*headless, 0, len(chromes.on))
	for h := range chromes.on {
		all = append(all, h)
	}
	chromes.Unlock()
	var wg sync.WaitGroup
	for _, h := range all {
		wg.Add(1)
		go func() { defer wg.Done(); h.stop() }()
	}
	wg.Wait()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		chromes.Lock()
		left := chromes.leaving
		chromes.Unlock()
		if left == 0 {
			return
		}
	} // the next start removes what's left
}

func (a *App) stopChromes() { stopChromes(a.holdsFolder) } // tests start more after it

// chromesAtWork is how many hidden Chromes run for something other than a skill's test.
func chromesAtWork() int {
	chromes.Lock()
	defer chromes.Unlock()
	n := 0
	for _, test := range chromes.on {
		if !test {
			n++
		}
	}
	return n
}

// ---------- profiles left behind ----------

const (
	chromeProfileOld   = time.Hour        // none of Chimera's hidden Chromes runs for so long
	chromeProfileAfter = 20 * time.Second // after a start, which has better things to do first
)

var chromeProfileRe = regexp.MustCompile(`^chimera-chrome-\d+$`)

// sweepChromes removes the profiles that hidden Chromes of earlier copies left in the temporary folder.
func sweepChromes(tmp string, now time.Time, commands func() string) (n int, size int64) {
	entries, err := os.ReadDir(tmp)
	if err != nil {
		return 0, 0
	}
	running := ""
	for _, e := range entries {
		dir := filepath.Join(tmp, e.Name())
		if !chromeProfileRe.MatchString(e.Name()) || !e.IsDir() || !leftByChrome(dir, now) {
			continue
		}
		if running == "" {
			running = commands() + "\n" // what runs now, asked once and only when there's something to remove
		}
		if strings.Contains(running, e.Name()) {
			continue
		}
		was := folderBytes(dir)
		if dropProfile(dir) == nil {
			n, size = n+1, size+was
		}
	}
	return n, size
}

// leftByChrome says whether a folder is a Chrome's profile that nothing has touched for a while, and
// this person's: the temporary folder is everybody's on Linux.
func leftByChrome(dir string, now time.Time) bool {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || !ownFile(fi) || now.Sub(fi.ModTime()) < chromeProfileOld {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	chrome := len(entries) == 0 // it never started
	for _, e := range entries {
		switch e.Name() {
		case "Default", "Local State", "DevToolsActivePort", "First Run", "Crashpad":
			chrome = true
		}
		if in, err := e.Info(); err == nil && now.Sub(in.ModTime()) < chromeProfileOld {
			return false
		}
	}
	return chrome
}

// leftChromes is the hidden Chromes among the running programs that no Chimera looks after any more, each with its
// profile: their Chimera was ended in the moment between starting one and setting its watchdog on it. table is
// programTable's, tmp the temporary folder.
func leftChromes(table, tmp string) map[int]string {
	type program struct {
		parent, group int
		command       string
	}
	running := map[int]program{}
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		parent, _ := strconv.Atoi(f[1])
		group, _ := strconv.Atoi(f[2])
		if pid > 1 {
			running[pid] = program{parent, group, strings.Join(f[3:], " ")}
		}
	}
	left := map[int]string{}
	mark := "--user-data-dir=" + strings.TrimSuffix(tmp, "/") + "/"
	for pid, p := range running {
		_, rest, ok := strings.Cut(p.command, mark)
		name, _, _ := strings.Cut(rest, " ")
		if !ok || pid != p.group || !chromeProfileRe.MatchString(name) || !strings.Contains(p.command, "--headless=new") {
			continue
		}
		// Whoever looks after what has lost its parent: the first program, or on Linux the person's own systemd.
		parent, there := running[p.parent]
		if first, _, _ := strings.Cut(parent.command, " "); p.parent == 1 || !there || filepath.Base(first) == "systemd" {
			left[pid] = filepath.Join(tmp, name)
		}
	}
	return left
}

func folderBytes(dir string) (size int64) {
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if in, err := d.Info(); err == nil {
				size += in.Size()
			}
		}
		return nil
	})
	return size
}

// sweepChromesSoon does so a little after Chimera's start, for the copy that holds the data folder.
func (a *App) sweepChromesSoon() {
	select {
	case <-a.quit:
		return
	case <-time.After(chromeProfileAfter):
	}
	if n := endLeftChromes(os.TempDir()); n > 0 { // exec_unix.go
		log.Printf("Ended %s that a Chimera before this one had left running", countOf(n, "hidden Chrome", "hidden Chromes"))
	}
	dropOldChromes() // asset_tools_chrome.go
	if n, size := sweepChromes(os.TempDir(), time.Now(), runningCommands); n > 0 {
		log.Printf("Removed %s that hidden Chromes had left in the temporary folder (%s)", countOf(n, "folder", "folders"), fmt.Sprintf("%d MB", size>>20))
	}
}
