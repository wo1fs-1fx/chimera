package main

// Whether this computer can hold a program back: a command, a script, a Head. On a Mac that's sandbox-exec, which
// always works. On Linux it's bubblewrap, or for some of them unshare where bubblewrap doesn't do. Both have the kernel
// make namespaces for them, and being installed isn't enough: Ubuntu 24.04 lets no program of an ordinary person do that
// unless it has an AppArmor profile that says so, and many containers let none. So each is tried once, with something
// that does nothing, before anything relies on it. Where it can't, this computer has no fence, and the reason it gave
// is what the person reads.

import (
	"context"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// sandboxOS is whose ways are gone by (tests try the others' with stand-ins).
var sandboxOS = runtime.GOOS

// fenceTry is a program that can hold others back, and whether it does here.
type fenceTry struct {
	name string
	args []string // what it's tried with

	mu    sync.Mutex
	path  string
	why   string // why it can't ("": it can)
	tried time.Time
}

var (
	// With the namespaces and mounts the fences ask of it, each of which may be what isn't allowed.
	tryBwrap = &fenceTry{name: "bwrap", args: []string{"--die-with-parent", "--new-session", "--unshare-all", "--ro-bind", "/", "/", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp", "--", "true"}}
	// unshare's own sandbox goes on without a mount that fails: here it counts.
	tryUnshare = &fenceTry{name: "unshare", args: []string{"-rnm", "--", "/bin/sh", "-c", "mount -t tmpfs tmpfs /tmp"}}

	fenceKept  = 10 * time.Minute // how long what a try said is gone by
	fenceAgain = 20 * time.Second // and one that failed, once something is to be held back (fencesAgain)

	fenceTryFor = 5 * time.Second
)

// here is the program, when it can hold others back here. why is what keeps it from that, when it's installed. A try
// that failed longer ago than again is made once more.
func (f *fenceTry) here(again time.Duration) (program, why string) {
	p, err := exec.LookPath(f.name)
	if err != nil {
		return "", ""
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := fenceKept
	if f.why != "" {
		kept = min(again, kept)
	}
	if f.path != p || time.Since(f.tried) > kept {
		was := f.why
		f.path, f.why = p, f.try(p)
		if f.tried = time.Now(); f.why != "" && f.why != was {
			log.Printf("%s is installed but can't hold anything back here: %s", f.name, f.why)
		}
	}
	if f.why != "" {
		return "", f.why
	}
	return p, ""
}

func (f *fenceTry) try(p string) (why string) {
	ctx, cancel := context.WithTimeout(context.Background(), fenceTryFor)
	defer cancel()
	cmd := exec.CommandContext(ctx, p, f.args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.WaitDelay = time.Second
	said := &tailBuffer{max: 600}
	cmd.Stderr = said
	err := cmd.Run()
	switch {
	case err == nil:
		return ""
	case ctx.Err() != nil:
		return "it didn't end"
	}
	lines := strings.Split(strings.TrimSpace(said.String()), "\n")
	return firstOf(shortLine(strings.TrimPrefix(lines[len(lines)-1], f.name+": "), 160), err.Error())
}

// fencesAgain is for when something is to be held back: what couldn't start a while ago is tried again, since the
// person may have put it right. (What's asked every few seconds, for the page, goes by the last try.)
func fencesAgain() {
	if sandboxOS != "linux" {
		return
	}
	if p, _ := tryBwrap.here(fenceAgain); p == "" {
		tryUnshare.here(fenceAgain)
	}
}

func macHasSandbox() bool {
	_, err := exec.LookPath("sandbox-exec")
	return err == nil
}

// checkSandboxOK says whether this computer has a sandbox strong enough for
// scripts and commands: macOS's, or bubblewrap on Linux (unshare's doesn't
// confine writes).
func checkSandboxOK() bool {
	switch sandboxOS {
	case "darwin":
		return macHasSandbox()
	case "linux":
		p, _ := tryBwrap.here(fenceKept)
		return p != ""
	}
	return false
}

// canSandbox reports whether this computer can safely run an untrusted script or a Head.
func canSandbox() bool {
	if sandboxOS != "linux" || checkSandboxOK() {
		return checkSandboxOK()
	}
	p, _ := tryUnshare.here(fenceKept)
	return p != ""
}

// appArmorSays is where Ubuntu says whether it keeps ordinary programs from making namespaces.
var appArmorSays = "/proc/sys/kernel/apparmor_restrict_unprivileged_userns"

// bwrapStuck is why bubblewrap doesn't work though it's installed, for the person ("": it works, or it isn't here).
func bwrapStuck() string {
	if sandboxOS != "linux" {
		return ""
	}
	_, why := tryBwrap.here(fenceKept)
	if why == "" {
		return ""
	}
	why = "bubblewrap can't start here: " + why
	if b, _ := os.ReadFile(appArmorSays); strings.TrimSpace(string(b)) == "1" {
		why += "; Ubuntu's AppArmor keeps it from that, and Chimera's guide says under Linux how to allow it"
	}
	return why
}

// noSandboxHere is why commands and scripts have no sandbox on this Linux, for a pair of brackets ("": they have one).
func noSandboxHere() string {
	if sandboxOS != "linux" || checkSandboxOK() {
		return ""
	}
	return firstOf(bwrapStuck(), "it needs bubblewrap: sudo apt install bubblewrap")
}

// inBrackets puts a reason after what it's the reason for ("": nothing).
func inBrackets(why string) string {
	if why == "" {
		return ""
	}
	return " (" + why + ")"
}

// noSandbox begins what's said of a Head where Chimera can't sandbox one.
const noSandbox = "this computer can't sandbox Heads ("

// noSandboxNote says that, and what helps.
func noSandboxNote() string {
	if why := bwrapStuck(); why != "" {
		return noSandbox + why + "). You can choose to run them without one: Settings → Heads."
	}
	return noSandbox + "it needs macOS, or bwrap or unshare on Linux). On Windows you can choose to run them without one: Settings → Heads."
}
