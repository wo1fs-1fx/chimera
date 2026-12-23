package main

// The fence an app's program runs in for a model (apps_run.go). It's the one Heads have (plugins.go): the home
// folders are hidden but for what the card names, nothing is written outside the run's own folder, the one kept
// for the app and what the card names, and there's no network. A card may open it to this computer's own servers
// (an app that's open and takes calls), or to every network for one whose work that is. On a Mac it also can't
// start another app, use the clipboard or script another program, but for an action that opens a window.
//
// Files the model named are readable one by one, and with a 3D model those it names itself. Chimera's own data folder stays hidden whatever a card says.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// fenced is how the program is started in its fence. drop takes away what the fence needed. ok is false when this
// computer has no fence and its owner hasn't chosen to do without.
func (r *appRun) fenced(prog string, args []string) (argv []string, drop func(), ok bool) {
	drop = func() {}
	bare := append([]string{prog}, args...)
	f, app := r.c.card.Fence, r.c.ts.app
	if f == nil {
		return bare, drop, true
	}
	reads := []string{r.c.h.path}
	if r.c.card.files == nil && r.c.card.dir != "" {
		reads = append(reads, r.c.card.dir)
	}
	writes := []string{r.dir, r.keep}
	open := append(r.places(f.Read), r.places(f.Write)...)
	reads = append(reads, pluginReadPaths(r.c.card.ID, open, app.dataDir, "")...)
	writes = append(writes, pluginReadPaths(r.c.card.ID, r.places(f.Write), app.dataDir, "")...)
	var given []string // the files where they are
	for _, v := range r.c.vals {
		for _, file := range v.files {
			if r.own[file.full] != "" { // a copy, in the run's own folder
				continue
			}
			given = append(given, file.full)
			for _, b := range file.beside {
				given = append(given, filepath.Join(filepath.Dir(file.full), filepath.FromSlash(b)))
			}
		}
	}
	hide := []string{app.dataDir}
	switch runtime.GOOS {
	case "darwin":
		argv, _, ok := macPluginSandbox(prog, args, reads, writes, hide, pluginNet{})
		if ok {
			argv[2] += macGiven(given) + r.macRules(f.Net) // the profile stands after sandbox-exec -p
			return argv, drop, true
		}
	case "linux":
		stage, _ := os.MkdirTemp("/tmp", "chimera-stage-*") // for the namespace fence, outside the folders it hides
		if stage != "" {
			drop = func() { _ = os.RemoveAll(stage) }
		}
		if argv, _, ok := linuxPluginSandbox(prog, args, append(reads, given...), writes, hide, stage, f.Net == "this computer" || f.Net == "open", false); ok {
			return argv, drop, true
		}
	}
	return bare, drop, app.config().UnsandboxedHeads
}

// macGiven lets a program read files by their own paths alone. The fence goes by where a file is, so when a link has been
// put in one's place, what that leads to stays closed. (Heads' reads are let in with what they lead to.)
func macGiven(files []string) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	rule := func(what string, paths []string) {
		b.WriteString("\n(allow " + what)
		for _, p := range paths {
			fmt.Fprintf(&b, " (literal %s)", sbplQuote(p))
		}
		b.WriteString(")")
	}
	rule("file-read*", files)
	rule("file-read-metadata", ancestors(files))
	return b.String()
}

// macRules are the rules a card adds to the Heads' profile, which allows no network. Later rules win.
func (r *appRun) macRules(net string) string {
	var b strings.Builder
	switch net {
	case "open":
		b.WriteString("\n(allow network*)")
	case "this computer":
		b.WriteString("\n(allow network* (remote ip \"localhost:*\"))\n(allow network* (local ip \"localhost:*\"))")
	}
	if net == "open" || net == "this computer" {
		b.WriteString("\n(deny network*")
		for _, p := range r.c.ts.app.ownPorts() { // Chimera's own interface and hub, whatever else
			fmt.Fprintf(&b, " (remote ip \"localhost:%d\") (local ip \"localhost:%d\")", p, p)
		}
		b.WriteString(")")
	}
	if net == "this computer" { // the two above let it out to the internet too: "local" is this end of any connection
		b.WriteString("\n(deny network-outbound (require-not (remote ip \"localhost:*\")))")
	}
	if r.a.Effect != appOpens {
		b.WriteString("\n(deny appleevent-send)\n(deny process-exec* (literal \"/usr/bin/open\") (literal \"/usr/bin/osascript\") (literal \"/usr/bin/pbcopy\") (literal \"/usr/bin/pbpaste\") (literal \"/usr/sbin/screencapture\") (literal \"/usr/bin/security\"))" +
			"\n(deny mach-lookup (global-name \"com.apple.pasteboard.1\"))")
	}
	return b.String()
}

// places are the folders a card's fence names: from the home folder (~/), or from the app ({app}/).
func (r *appRun) places(paths []string) (out []string) {
	for _, p := range paths {
		rest, home := strings.CutPrefix(p, "~/")
		switch {
		case home && homeDir() != "":
			out = append(out, filepath.Join(homeDir(), filepath.FromSlash(rest)))
		case strings.HasPrefix(p, "{app}"):
			out = append(out, appPath(p, r.c.h.path))
		}
	}
	return out
}
