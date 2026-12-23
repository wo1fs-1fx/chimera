package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

func macOllamaApps() []string {
	return []string{"/Applications/Ollama.app", filepath.Join(homeDir(), "Applications", "Ollama.app")}
}

// Command-line installs that a Finder-launched app won't find on its PATH.
func ollamaBinaries() []string {
	var out []string
	if p, err := exec.LookPath("ollama"); err == nil {
		out = append(out, p)
	}
	switch runtime.GOOS {
	case "darwin":
		out = append(out, "/opt/homebrew/bin/ollama", "/usr/local/bin/ollama", "/Applications/Ollama.app/Contents/Resources/ollama")
	case "linux":
		out = append(out, "/usr/local/bin/ollama", "/usr/bin/ollama")
	case "windows":
		out = append(out, filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Ollama", "ollama.exe"))
	}
	var existing []string
	for _, p := range out {
		if fileExists(p) {
			existing = append(existing, p)
		}
	}
	return existing
}

func windowsOllamaApp() string {
	for _, p := range []string{
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Ollama", "ollama app.exe"),
		`C:\Program Files\Ollama\ollama app.exe`,
	} {
		if fileExists(p) {
			return p
		}
	}
	return ""
}

func ollamaInstalled() bool {
	switch runtime.GOOS {
	case "darwin":
		for _, p := range macOllamaApps() {
			if fileExists(p) {
				return true
			}
		}
	case "windows":
		if windowsOllamaApp() != "" {
			return true
		}
	}
	return len(ollamaBinaries()) > 0
}

// startOllama opens the Ollama app (or `ollama serve`) in the background.
func startOllama() error {
	switch runtime.GOOS {
	case "darwin":
		for _, p := range macOllamaApps() {
			if fileExists(p) {
				return exec.Command("open", "-a", p).Run()
			}
		}
	case "windows":
		if p := windowsOllamaApp(); p != "" {
			return exec.Command(p).Start()
		}
	}
	bins := ollamaBinaries()
	if len(bins) == 0 {
		return errOllamaMissing
	}
	cmd := exec.Command(bins[0], "serve")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// openURL shows the interface, in a browser app window when possible.
func openURL(u string, appWindow bool) {
	if appWindow && openAppWindow(u) {
		return
	}
	switch deskOS {
	case "darwin":
		_ = letGo("open", u)
	case "windows":
		_ = letGo("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		_ = letGo(staying(deskProgram(deskOS, "xdg-open"), u)...)
	}
}

func openAppWindow(u string) bool {
	args := []string{"--app=" + u, "--window-size=1340,900"}
	switch deskOS {
	case "darwin":
		if name := appBrowser(); name != "" { // picks.go
			return letGo(append([]string{"open", "-na", name, "--args"}, args...)...) == nil
		}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		local := os.Getenv("LOCALAPPDATA")
		for _, p := range []string{
			filepath.Join(pf86, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(pf, "Microsoft", "Edge", "Application", "msedge.exe"),
			filepath.Join(pf, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(pf86, "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(local, "Google", "Chrome", "Application", "chrome.exe"),
		} {
			if fileExists(p) {
				return letGo(append([]string{p}, args...)...) == nil
			}
		}
	default:
		for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"} {
			if p := deskProgram(deskOS, name); p != "" {
				return letGo(staying(p, args...)...) == nil
			}
		}
	}
	return false
}

// letGo starts a program that goes on by itself. Nobody waits for what it does, but once it has ended it's cleared
// away: on Linux and a Mac it would stay in the list of programs until Chimera ends.
func letGo(line ...string) error {
	cmd := exec.Command(line[0], line[1:]...)
	if deskOS == "linux" {
		detach(cmd) // Ctrl-C in the terminal Chimera runs in isn't meant for it
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// inService says whether this Chimera runs in a service of its person's systemd (tests say so themselves).
var inService = sync.OnceValue(func() bool {
	b, _ := os.ReadFile("/proc/self/cgroup")
	unit, own := serviceIn(string(b))
	return unit != "" && own
})

// staying is the command line for a program that goes on when Chimera ends: what Chimera opens for its person, an app,
// a page in their browser, its own window. systemd ends everything in a service together with it, also when it's only
// restarted, or stopped for an update. So a Chimera that runs as one starts such a program in a scope of its own:
// systemd-run makes the scope and then turns into the program, which keeps its environment and its exit status.
func staying(program string, args ...string) []string {
	line := append([]string{program}, args...)
	if deskOS != "linux" || !inService() {
		return line
	}
	run := ownScope.program()
	if run == "" {
		return line
	}
	return append([]string{run, "--user", "--scope", "--collect", "--quiet", "--"}, line...)
}

// ownScope is what's known of systemd-run on this computer.
var ownScope = &scopeTry{}

type scopeTry struct {
	mu    sync.Mutex
	works bool
	tried time.Time
}

// program is systemd-run, when it does give a program a scope of its own here ("" when not). That's tried with one that
// does nothing, since what goes wrong later couldn't be told from the program's own trouble. One that failed is tried
// again after a minute.
func (s *scopeTry) program() string {
	run := deskProgram("linux", "systemd-run")
	if run == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.works && (s.tried.IsZero() || time.Since(s.tried) > time.Minute) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.works, s.tried = exec.CommandContext(ctx, run, "--user", "--scope", "--collect", "--quiet", "--", "true").Run() == nil, time.Now()
	}
	if !s.works {
		return ""
	}
	return run
}
