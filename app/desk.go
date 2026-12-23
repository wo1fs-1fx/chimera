package main

// What the computer tool does goes through this computer's own programs: a Mac's open, pbcopy and screencapture, a
// Linux desktop's xdg-open, wl-copy and notify-send, PowerShell on Windows. Each is started with its arguments
// apart, never through a shell, and gets text on its standard input or in its environment, so no words of a model
// become part of a command. What isn't there is said plainly. In Chimera's own window on a Mac the window program
// helps (askDesk, window/mac's Desk.swift): messages come from Chimera itself, and it knows an app's windows.
//
// In tests nothing of the person's is touched: CHIMERA_DESK_PROGRAMS names a folder of stand-ins, and then no other
// program is started; CHIMERA_TEST_QUIET (a test copy of the app) means none at all.

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// desk is this computer, for the computer tool.
type desk struct {
	app      *App
	os       string   // darwin, linux or windows
	env      []string // Linux: where its desktop is, when Chimera wasn't started from it
	wayland  bool
	noScreen bool // Linux: nobody is logged in at its screen
}

var deskOS = runtime.GOOS // tests try the other systems' ways with stand-ins

// desk looks at this computer's desktop. A Chimera that runs as a service on Linux doesn't know its person's
// desktop: systemd does.
func (a *App) desk(ctx context.Context) desk {
	d := desk{app: a, os: deskOS}
	if d.os != "linux" {
		return d
	}
	screen := os.Getenv("DISPLAY")
	wayland := os.Getenv("WAYLAND_DISPLAY")
	if screen == "" && wayland == "" {
		s, _ := d.run(ctx, "", nil, "systemctl", "--user", "show-environment")
		for _, l := range strings.Split(s, "\n") {
			k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
			switch k {
			case "DISPLAY":
				screen = v
			case "WAYLAND_DISPLAY":
				wayland = v
			case "XAUTHORITY", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE", "XDG_RUNTIME_DIR", "XDG_DATA_DIRS", "DBUS_SESSION_BUS_ADDRESS":
			default:
				continue
			}
			if v != "" && !strings.HasPrefix(v, "$'") {
				d.env = append(d.env, k+"="+v)
			}
		}
	}
	d.wayland, d.noScreen = wayland != "", screen == "" && wayland == ""
	return d
}

// deskProgram is where one of those programs is ("": it isn't here).
func deskProgram(system, name string) string {
	if dir, set := os.LookupEnv("CHIMERA_DESK_PROGRAMS"); set {
		if p := filepath.Join(dir, name); dir != "" && fileExists(p) {
			return p
		}
		return ""
	}
	if os.Getenv("CHIMERA_TEST_QUIET") != "" {
		return ""
	}
	switch system {
	case "darwin":
		for _, d := range []string{"/usr/bin/", "/usr/sbin/", "/bin/"} {
			if fileExists(d + name) {
				return d + name
			}
		}
		return ""
	case "windows":
		if p := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe"); name == "powershell" && fileExists(p) {
			return p
		}
		return ""
	}
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// has says which of these programs is here, the first of them ("": none).
func (d desk) has(names ...string) string {
	for _, n := range names {
		if deskProgram(d.os, n) != "" {
			return n
		}
	}
	return ""
}

var deskTime = 20 * time.Second // the longest one of these programs is waited for

// run starts one and gives what it prints. in is its standard input; more goes into its environment.
func (d desk) run(ctx context.Context, in string, more []string, name string, args ...string) (string, error) {
	p := deskProgram(d.os, name)
	if p == "" {
		return "", fmt.Errorf("%s isn't on this computer", name)
	}
	return d.runLine(ctx, in, more, name, append([]string{p}, args...))
}

func (d desk) runLine(ctx context.Context, in string, more []string, name string, line []string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, deskTime)
	defer cancel()
	cmd := exec.CommandContext(cctx, line[0], line[1:]...)
	hideWindow(cmd)
	cmd.Stdin = strings.NewReader(in)
	cmd.Env = append(append(append(os.Environ(), "LANG=en_US.UTF-8", "LC_ALL="), d.env...), more...)
	var out bytes.Buffer
	errs := &tailBuffer{max: 600}
	cmd.Stdout, cmd.Stderr = &out, errs
	cmd.WaitDelay = time.Second // one that leaves something of its own behind (wl-copy) doesn't hold this up
	err := cmd.Run()
	if cctx.Err() != nil {
		return "", errors.New(name + " took too long")
	}
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if s := shortLine(strings.TrimSpace(errs.String()), 200); s != "" {
			return out.String(), errors.New(s)
		}
		return out.String(), fmt.Errorf("%s failed", name)
	}
	return out.String(), nil
}

// powershell runs a script of Chimera's own; what a model gave goes in vars, which the script reads as $env:CHIMERA_….
func (d desk) powershell(ctx context.Context, in, script string, vars map[string]string) (string, error) {
	var env []string
	for k, v := range vars {
		env = append(env, "CHIMERA_"+k+"="+v)
	}
	sort.Strings(env)
	return d.run(ctx, in, env, "powershell", "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-STA", "-Command",
		"$ErrorActionPreference='Stop'; $ProgressPreference='SilentlyContinue'; [Console]::InputEncoding=[Text.Encoding]::UTF8; [Console]::OutputEncoding=[Text.Encoding]::UTF8\n"+script)
}

// ---------- opening ----------

// openFile opens a file or a folder in the app the person has for it, whose name it gives where it's known. On a Mac the
// window program settles the app first and gives it the file, so one that's swapped for something that runs in that
// moment (by a server a command left running, say) is still only a document.
func (d desk) openFile(ctx context.Context, full string) (in string, err error) {
	if d.os == "darwin" {
		if got, ok := d.app.shell.askDesk(ctx, "open", shellSays{Text: full}); ok {
			switch {
			case got.OK:
				return got.Text, nil
			case got.Why == "runs":
				return "", fmt.Errorf("it opens in %s, which would run it. The person can open it themselves if they trust it", got.Text)
			}
			return "", errors.New(got.Why)
		}
	}
	return "", d.open(ctx, full)
}

// open opens a file, a folder or a link with the system's own opener.
func (d desk) open(ctx context.Context, what string) error {
	switch d.os {
	case "darwin":
		_, err := d.run(ctx, "", nil, "open", what)
		return err
	case "windows":
		_, err := d.powershell(ctx, "", "Start-Process -FilePath $env:CHIMERA_WHAT", map[string]string{"WHAT": what})
		return err
	}
	return d.launch(ctx, "xdg-open", what)
}

var launchLook = 4 * time.Second

// launch starts a program that may turn into the app it opens: it's left running when it doesn't end soon.
func (d desk) launch(ctx context.Context, name string, args ...string) error {
	p := deskProgram(d.os, name)
	if p == "" {
		return fmt.Errorf("%s isn't on this computer", name)
	}
	line := staying(p, args...)
	cmd := exec.Command(line[0], line[1:]...)
	cmd.Env = append(os.Environ(), d.env...)
	hideWindow(cmd)
	newProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s couldn't open it", name)
		}
		return nil
	case <-time.After(launchLook):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// deskApp is an app on this computer.
type deskApp struct {
	name string
	at   string // a Mac's: its folder; Linux: its .desktop file; Windows: its AppID
	exec string // Linux: its program's name
}

// macAppFolders are where a Mac's apps are installed (tests set their own). An app anywhere else, one that was just
// downloaded say, isn't opened by its name.
var macAppFolders = func() []string {
	return []string{"/Applications", "/Applications/Utilities", "/System/Applications", "/System/Applications/Utilities", filepath.Join(homeDir(), "Applications"), "/System/Library/CoreServices/Finder.app"}
}

// linuxAppFolders are where a Linux desktop's apps are listed, as they're installed for everyone or by Flatpak and
// Snap. Not ~/.local/share/applications: anything may write a file there.
var linuxAppFolders = func() []string {
	dirs := filepath.SplitList(os.Getenv("XDG_DATA_DIRS"))
	if len(dirs) == 0 {
		dirs = []string{"/usr/local/share", "/usr/share"}
	}
	dirs = append(dirs, "/var/lib/flatpak/exports/share", filepath.Join(homeDir(), ".local/share/flatpak/exports/share"), "/var/lib/snapd/desktop")
	var out []string
	for _, p := range dirs {
		if p = filepath.Join(p, "applications"); filepath.IsAbs(p) && p != filepath.Join(homeDir(), ".local/share/applications") && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// apps are the apps installed here.
func (d desk) apps(ctx context.Context) (out []deskApp) {
	add := func(a deskApp) {
		if a.name != "" && !slices.ContainsFunc(out, func(o deskApp) bool { return strings.EqualFold(o.name, a.name) }) {
			out = append(out, a)
		}
	}
	switch d.os {
	case "darwin":
		for _, dir := range macAppFolders() {
			if strings.HasSuffix(dir, ".app") {
				if isDir(dir) {
					add(deskApp{name: strings.TrimSuffix(filepath.Base(dir), ".app"), at: dir})
				}
				continue
			}
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				p := filepath.Join(dir, e.Name())
				if n, ok := strings.CutSuffix(e.Name(), ".app"); ok {
					add(deskApp{name: n, at: p})
				} else if e.IsDir() && !strings.HasPrefix(e.Name(), ".") { // "Adobe Photoshop 2026/Adobe Photoshop 2026.app"
					in, _ := os.ReadDir(p)
					for _, i := range in {
						if n, ok := strings.CutSuffix(i.Name(), ".app"); ok {
							add(deskApp{name: n, at: filepath.Join(p, i.Name())})
						}
					}
				}
			}
		}
	case "linux":
		for _, dir := range linuxAppFolders() {
			files, _ := filepath.Glob(filepath.Join(dir, "*.desktop"))
			for _, f := range files {
				if b, err := os.ReadFile(f); err == nil && len(b) < 1<<20 {
					add(appEntry(f, string(b)))
				}
			}
		}
	case "windows":
		s, _ := d.powershell(ctx, "", "Get-StartApps | ForEach-Object { $_.Name + \"`t\" + $_.AppID }", nil)
		for _, l := range strings.Split(s, "\n") {
			if n, id, ok := strings.Cut(strings.TrimSpace(l), "\t"); ok && !strings.Contains(id, "://") {
				add(deskApp{name: n, at: id})
			}
		}
	}
	return out
}

// appEntry reads an app's .desktop file (no name: it isn't one people open).
func appEntry(file, text string) deskApp {
	a := deskApp{at: file}
	in := false
	app := true
	name := ""
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "[Desktop Entry]"
			continue
		}
		k, v, ok := strings.Cut(l, "=")
		if !in || !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "Name":
			name = v
		case "Exec":
			if f := strings.Fields(v); len(f) > 0 {
				a.exec = filepath.Base(strings.Trim(f[0], `"`))
			}
		case "Type":
			app = app && v == "Application"
		case "NoDisplay", "Hidden":
			app = app && !strings.EqualFold(v, "true")
		}
	}
	if app && a.exec != "" {
		a.name = name
	}
	return a
}

// findApp is the app a name means: the one called that, or the only one whose name holds its words. close are the
// ones it could be otherwise.
func findApp(apps []deskApp, name string) (hit deskApp, close []string) {
	name = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(name), ".app"))
	low := strings.ToLower(name)
	words := strings.Fields(low)
	var held []deskApp
	for _, a := range apps {
		n, first := strings.ToLower(a.name), ""
		if n == low {
			return a, nil
		}
		for _, w := range strings.Fields(n) {
			first += string([]rune(w)[0])
		}
		if len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(n, w) && !(len(w) > 1 && strings.Contains(first, w)) }) { // VS Code
			held = append(held, a)
		}
	}
	if len(held) == 1 {
		return held[0], nil
	}
	for _, a := range held {
		close = append(close, a.name)
	}
	if len(close) == 0 { // a letter or two off
		for _, a := range apps {
			if n := strings.ToLower(a.name); len(low) > 3 && (strings.HasPrefix(n, low[:3]) || lettersApart(n, low) <= 2) {
				close = append(close, a.name)
			}
		}
	}
	return deskApp{}, close[:min(len(close), 6)]
}

// lettersApart is how many letters two words differ by.
func lettersApart(a, b string) int {
	x, y := []rune(a), []rune(b)
	row := make([]int, len(y)+1)
	for j := range row {
		row[j] = j
	}
	for i := 1; i <= len(x); i++ {
		last := row[0]
		row[0] = i
		for j := 1; j <= len(y); j++ {
			was := row[j]
			if x[i-1] != y[j-1] {
				last++
			}
			row[j] = min(row[j]+1, row[j-1]+1, last)
			last = was
		}
	}
	return row[len(y)]
}

// openApp opens an app, or brings it forward when it's open.
func (d desk) openApp(ctx context.Context, a deskApp) error {
	switch d.os {
	case "darwin":
		_, err := d.run(ctx, "", nil, "open", "-a", a.at)
		return err
	case "windows":
		_, err := d.powershell(ctx, "", `Start-Process ("shell:AppsFolder\" + $env:CHIMERA_APP)`, map[string]string{"APP": a.at})
		return err
	}
	if d.has("gio") != "" {
		return d.launch(ctx, "gio", "launch", a.at)
	}
	if d.has("gtk-launch") != "" {
		return d.launch(ctx, "gtk-launch", strings.TrimSuffix(filepath.Base(a.at), ".desktop"))
	}
	return errors.New("this computer has neither gio nor gtk-launch, which open apps on Linux")
}

// ---------- which apps are open ----------

var (
	lsApp  = regexp.MustCompile(`^\s*\d+\) "(.*)" ASN:`)
	lsPath = regexp.MustCompile(`bundle path="([^"]*)"`)
)

// running are the apps that are open, by their names, and the one in front ("": not known).
func (d desk) running(ctx context.Context) (out []string, inFront string, err error) {
	add := func(n string) {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	switch d.os {
	case "darwin":
		if got, ok := d.app.shell.askDesk(ctx, "apps", shellSays{}); ok {
			for _, n := range got.Names {
				add(n)
			}
			inFront = got.Text
			break
		}
		s, err := d.run(ctx, "", nil, "lsappinfo", "list")
		if err != nil {
			return nil, "", err
		}
		name, path := "", ""
		for _, l := range strings.Split(s, "\n") {
			if g := lsApp.FindStringSubmatch(l); g != nil {
				name, path = g[1], ""
			} else if g := lsPath.FindStringSubmatch(l); g != nil {
				path = g[1]
			} else if strings.Contains(l, `type="Foreground"`) && name != "" {
				if n, ok := strings.CutSuffix(filepath.Base(path), ".app"); ok {
					name = n // what the Finder calls it
				}
				add(name)
				name = ""
			}
		}
	case "windows":
		s, err := d.powershell(ctx, "", "Get-Process | Where-Object { $_.MainWindowHandle -ne 0 } | ForEach-Object { $n = $null; try { $n = $_.MainModule.FileVersionInfo.FileDescription } catch {}; if (-not $n) { $n = $_.ProcessName }; $n } | Sort-Object -Unique", nil)
		if err != nil {
			return nil, "", err
		}
		for _, l := range strings.Split(s, "\n") {
			add(l)
		}
	default: // Wayland tells no program which windows there are: the apps whose programs run are what can be known
		running := map[string]bool{}
		for _, n := range procNames() {
			running[n] = true
		}
		for _, a := range d.apps(ctx) {
			if running[a.exec] || len(a.exec) > 15 && running[a.exec[:15]] {
				add(a.name)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, inFront, nil
}

// procNames are the programs that run on Linux, by name (tests set their own).
var procNames = func() (out []string) {
	files, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, f := range files {
		if b, err := os.ReadFile(f); err == nil {
			out = append(out, strings.TrimSpace(string(b)))
		}
	}
	return out
}

// front brings an app that's open to the front.
func (d desk) front(ctx context.Context, a deskApp) error {
	switch {
	case d.os == "windows":
		_, err := d.powershell(ctx, "", "$p = Get-Process | Where-Object { $_.MainWindowHandle -ne 0 -and ($_.MainModule.FileVersionInfo.FileDescription -eq $env:CHIMERA_APP -or $_.ProcessName -eq $env:CHIMERA_APP) } | Select-Object -First 1; if (-not $p) { throw 'it has no window' }; if (-not (New-Object -ComObject WScript.Shell).AppActivate($p.Id)) { throw 'Windows kept it back' }",
			map[string]string{"APP": a.name})
		return err
	case d.os == "linux" && !d.wayland && d.has("wmctrl") != "":
		_, err := d.run(ctx, "", nil, "wmctrl", "-a", a.name)
		return err
	}
	return d.openApp(ctx, a) // opening one that's open brings it forward (on Wayland, where the app takes it so)
}

// ---------- the clipboard ----------

// copyText puts text on the clipboard.
func (d desk) copyText(ctx context.Context, text string) error {
	switch d.os {
	case "darwin":
		_, err := d.run(ctx, text, nil, "pbcopy")
		return err
	case "windows":
		_, err := d.powershell(ctx, text, "$t = [Console]::In.ReadToEnd(); Set-Clipboard -Value $t", nil)
		return err
	}
	for _, c := range d.clips() {
		if d.has(c[0]) == "" {
			continue
		}
		args := map[string][]string{"wl-copy": {"--type", "text/plain;charset=utf-8"}, "xclip": {"-selection", "clipboard"}, "xsel": {"--clipboard", "--input"}}[c[0]]
		_, err := d.runLine(ctx, text, nil, c[0], staying(deskProgram(d.os, c[0]), args...)) // it holds what's copied for as long as it runs
		return err
	}
	return d.noClip()
}

// clips are Linux's clipboard programs, the one that writes and the one that reads.
func (d desk) clips() [][2]string {
	wl, x := [][2]string{{"wl-copy", "wl-paste"}}, [][2]string{{"xclip", "xclip"}, {"xsel", "xsel"}}
	if d.wayland {
		return append(wl, x...)
	}
	return x
}

func (d desk) noClip() error {
	if d.wayland {
		return errors.New("the clipboard needs wl-clipboard here (sudo apt install wl-clipboard)")
	}
	return errors.New("the clipboard needs xclip here (sudo apt install xclip)")
}

// clipping is what's on the clipboard.
type clipping struct {
	text    string
	picture []byte // a PNG
	files   []string
	secret  bool // the app it came from marked it as a password
	shut    bool // the system keeps Chimera from it
}

func (c clipping) empty() bool { return c.text == "" && len(c.picture) == 0 && len(c.files) == 0 }

const clipMax = 200_000 // characters read from the clipboard

// passwordMarks are the kinds a password manager puts beside what it copies, on Linux and Windows. (On a Mac the
// window program looks for its own: pbpaste can't tell.)
var passwordMarks = regexp.MustCompile(`x-kde-passwordManagerHint|ExcludeClipboardContentFromMonitorProcessing`)

// paste reads the clipboard.
func (d desk) paste(ctx context.Context) (c clipping, err error) {
	defer func() {
		c.text = strings.ReplaceAll(strings.ToValidUTF8(c.text, ""), "\r\n", "\n")
		if utf8.RuneCountInString(c.text) > clipMax {
			c.text = string([]rune(c.text)[:clipMax])
		}
		if !bytes.HasPrefix(c.picture, []byte("\x89PNG")) {
			c.picture = nil
		}
	}()
	if d.os == "linux" {
		for _, p := range d.clips() {
			name := p[1]
			if d.has(name) == "" {
				continue
			}
			args := func(kind string) []string {
				return map[string][]string{
					"wl-paste kinds": {"--list-types"}, "wl-paste text": {"--no-newline", "--type", "text"}, "wl-paste picture": {"--no-newline", "--type", "image/png"},
					"xclip kinds": {"-selection", "clipboard", "-t", "TARGETS", "-o"}, "xclip text": {"-selection", "clipboard", "-o"}, "xclip picture": {"-selection", "clipboard", "-t", "image/png", "-o"},
					"xsel text": {"--clipboard", "--output"}}[name+" "+kind]
			}
			kinds := ""
			if a := args("kinds"); a != nil {
				kinds, _ = d.run(ctx, "", nil, name, a...)
			}
			if c.secret = passwordMarks.MatchString(kinds); c.secret {
				return c, nil
			}
			c.text, _ = d.run(ctx, "", nil, name, args("text")...) // an empty one is an error for some
			if c.text == "" && strings.Contains(kinds, "image/png") {
				s, _ := d.run(ctx, "", nil, name, args("picture")...)
				c.picture = []byte(s)
			}
			return c, nil
		}
		return c, d.noClip()
	}
	file, done, err := d.app.deskFile("clip")
	if err != nil {
		return c, err
	}
	defer done()
	if d.os == "windows" {
		s, err := d.powershell(ctx, "", `Add-Type -AssemblyName System.Windows.Forms, System.Drawing
$d = [Windows.Forms.Clipboard]::GetDataObject()
if ($d -and $d.GetFormats() -contains 'ExcludeClipboardContentFromMonitorProcessing') { 'secret'; return }
$t = Get-Clipboard -Raw
if ($t) { [IO.File]::WriteAllText($env:CHIMERA_FILE, $t); 'text'; return }
$i = [Windows.Forms.Clipboard]::GetImage()
if ($i) { $i.Save($env:CHIMERA_FILE, [Drawing.Imaging.ImageFormat]::Png); 'picture' }`, map[string]string{"FILE": file})
		return c.from(strings.TrimSpace(s), file), err
	}
	if got, ok := d.app.shell.askDesk(ctx, "clipboard", shellSays{Text: file}); ok {
		if !got.OK {
			return c, errors.New(got.Why)
		}
		if got.Holds == "files" {
			c.files = got.Names
		}
		return c.from(got.Holds, file), nil
	}
	if c.text, err = d.run(ctx, "", nil, "pbpaste"); err != nil || c.text != "" {
		return c, err
	}
	if s, err := d.run(ctx, "", nil, "osascript", "-e", "the clipboard as «class PNGf»"); err == nil {
		c.picture, _ = hex.DecodeString(strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(s), "«data PNGf"), "»"))
	}
	return c, nil
}

// from takes what a program that looked at the clipboard left in file.
func (c clipping) from(holds, file string) clipping {
	switch holds {
	case "secret":
		c.secret = true
	case "shut":
		c.shut = true
	case "text":
		b, _ := os.ReadFile(file)
		c.text = string(b)
	case "picture":
		if st, err := os.Stat(file); err == nil && st.Size() <= screenshotMB {
			c.picture, _ = os.ReadFile(file)
		}
	}
	return c
}

// deskFile is a file of Chimera's own for a moment: a screenshot or what's copied, before the person has said yes.
func (a *App) deskFile(ending string) (file string, done func(), err error) {
	dir := filepath.Join(a.dataDir, "desk")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", nil, errors.New(osWords(err))
	}
	old, _ := os.ReadDir(dir) // one a Chimera that was cut off left behind
	for _, e := range old {
		if st, err := e.Info(); err == nil && time.Since(st.ModTime()) > time.Hour {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
	file = filepath.Join(dir, randomID(10)+"."+ending)
	return file, func() { _ = os.Remove(file) }, nil
}

// ---------- the screen ----------

// screenshot takes a picture of the screen, or of one app's window, into file. shows says what's on it.
func (d desk) screenshot(ctx context.Context, app, file string) (shows string, err error) {
	shows = "the whole screen"
	switch d.os {
	case "darwin":
		args := []string{"-x", "-t", "png"}
		if app != "" {
			got, ok := d.app.shell.askDesk(ctx, "windows", shellSays{Name: app})
			switch {
			case !ok:
				return "", errors.New("one app's window can only be found from Chimera's own window, which isn't open. Leave what out for the whole screen")
			case len(got.Windows) == 0:
				return "", fmt.Errorf("%s has no window on the screen", app)
			}
			args = append(args, "-o", "-l", strconv.Itoa(got.Windows[0]))
			shows = app + "'s window"
		}
		_, err = d.run(ctx, "", nil, "screencapture", append(args, file)...)
	case "windows":
		if app != "" {
			return "", errors.New("on Windows only the whole screen can be taken: leave what out")
		}
		// On a screen that shows things bigger (125%, usual on a laptop) Windows tells a program that knows nothing of it a
		// smaller one, and the picture would be its top left part.
		const real = `try { Add-Type -Namespace Chimera -Name Screen -MemberDefinition '[DllImport("user32.dll")] public static extern bool SetProcessDpiAwarenessContext(IntPtr how); [DllImport("user32.dll")] public static extern bool SetProcessDPIAware();'; ` +
			`try { $ok = [Chimera.Screen]::SetProcessDpiAwarenessContext([IntPtr](-4)) } catch { $ok = $false }; if (-not $ok) { [void][Chimera.Screen]::SetProcessDPIAware() } } catch {}; `
		_, err = d.powershell(ctx, "", real+"Add-Type -AssemblyName System.Windows.Forms, System.Drawing; $s = [Windows.Forms.SystemInformation]::VirtualScreen; $b = New-Object Drawing.Bitmap $s.Width, $s.Height; $g = [Drawing.Graphics]::FromImage($b); $g.CopyFromScreen($s.Location, [Drawing.Point]::Empty, $s.Size); $b.Save($env:CHIMERA_FILE, [Drawing.Imaging.ImageFormat]::Png)",
			map[string]string{"FILE": file})
	default:
		if app != "" {
			return "", errors.New("on Linux only the whole screen can be taken: leave what out")
		}
		list := []string{"gnome-screenshot", "spectacle", "grim"}
		if !d.wayland {
			list = []string{"gnome-screenshot", "spectacle", "scrot", "maim", "import"}
		}
		name := d.has(list...)
		if name == "" {
			return "", errors.New("a screenshot needs gnome-screenshot here (sudo apt install gnome-screenshot)")
		}
		args := map[string][]string{"gnome-screenshot": {"-f", file}, "spectacle": {"-b", "-n", "-f", "-o", file}, "import": {"-window", "root", file}}[name]
		if args == nil {
			args = []string{file}
		}
		_, err = d.run(ctx, "", nil, name, args...)
	}
	if err != nil {
		return "", err
	}
	if st, e := os.Stat(file); e != nil || st.Size() == 0 {
		return "", errors.New("the screen gave no picture")
	}
	return shows, nil
}

// ---------- a message on the screen ----------

// errMessagesOff: the person switched Chimera's messages off in their system, and that holds.
var errMessagesOff = errors.New("messages from Chimera are switched off in System Settings, Notifications")

// mayMessage says why messages won't show, as a reminder is set: macOS asks the person about them the first time, which
// is better done now than when it's due. No answer in a few seconds is no reason.
func (d desk) mayMessage(ctx context.Context) error {
	switch d.os {
	case "darwin":
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if got, ok := d.app.shell.askDesk(ctx, "notify", shellSays{}); ok && !got.OK && got.Why == "off" {
			return errMessagesOff
		}
	case "linux":
		if d.has("notify-send") == "" {
			return errNoNotifySend
		}
	}
	return nil
}

var errNoNotifySend = errors.New("a message needs notify-send here (sudo apt install libnotify-bin)")

// message shows a message on the screen: title is who it's from. A reminder makes a sound where the system has one
// for it, and stays until it's seen where it can.
func (d desk) message(ctx context.Context, title, text string, reminder bool) error {
	switch d.os {
	case "darwin":
		loud := map[bool]int{true: 1}[reminder]
		if got, ok := d.app.shell.askDesk(ctx, "notify", shellSays{Name: title, Text: text, Count: loud}); ok {
			switch {
			case got.OK:
				return nil
			case got.Why == "off":
				return errMessagesOff
			}
		}
		// Without Chimera's own window, or where macOS won't have it: as a script's message.
		_, err := d.run(ctx, "", nil, "osascript", "-e", "on run argv", "-e", "display notification (item 1 of argv) with title (item 2 of argv)", "-e", "end run", "--", text, title)
		return err
	case "windows":
		_, err := d.powershell(ctx, "", `[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType=WindowsRuntime] > $null
$x = [Windows.UI.Notifications.ToastNotificationManager]::GetTemplateContent([Windows.UI.Notifications.ToastTemplateType]::ToastText02)
$t = $x.GetElementsByTagName('text')
$t.Item(0).AppendChild($x.CreateTextNode($env:CHIMERA_TITLE)) > $null
$t.Item(1).AppendChild($x.CreateTextNode($env:CHIMERA_TEXT)) > $null
[Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier('{1AC14E77-02E7-4E5D-B744-2EB1AE5198B7}\WindowsPowerShell\v1.0\powershell.exe').Show([Windows.UI.Notifications.ToastNotification]::new($x))`,
			map[string]string{"TITLE": title, "TEXT": text})
		return err
	}
	if d.has("notify-send") == "" {
		return errNoNotifySend
	}
	args := []string{"--app-name=Chimera"}
	if reminder {
		args = append(args, "--urgency=critical")
	}
	plain := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;") // a desktop reads tags in it
	_, err := d.run(ctx, "", nil, "notify-send", append(args, "--", title, plain.Replace(text))...)
	return err
}

// ---------- how it's doing ----------

// battery is how full the battery is, and whether it's charging ("": there's none).
func (d desk) battery(ctx context.Context) string {
	switch d.os {
	case "darwin":
		s, _ := d.run(ctx, "", nil, "pmset", "-g", "batt")
		return macBattery(s)
	case "windows":
		s, _ := d.powershell(ctx, "", "$b = Get-CimInstance Win32_Battery | Select-Object -First 1; if ($b) { \"$($b.EstimatedChargeRemaining) $($b.BatteryStatus)\" }", nil)
		if f := strings.Fields(s); len(f) == 2 {
			return f[0] + "%" + map[bool]string{true: ", on battery", false: ", plugged in"}[f[1] == "1"]
		}
	case "linux":
		dirs, _ := filepath.Glob(filepath.Join(powerSupplies, "BAT*"))
		for _, p := range dirs {
			full, _ := os.ReadFile(filepath.Join(p, "capacity"))
			how, _ := os.ReadFile(filepath.Join(p, "status"))
			if n := strings.TrimSpace(string(full)); n != "" {
				return n + "%" + map[string]string{"Charging": ", charging", "Discharging": ", on battery", "Full": ", full"}[strings.TrimSpace(string(how))]
			}
		}
	}
	return ""
}

var powerSupplies = "/sys/class/power_supply" // tests set their own

var battLine = regexp.MustCompile(`(\d{1,3})%; ([a-zA-Z ]+);(?: (\d+:\d\d) remaining)?`)

func macBattery(s string) string {
	g := battLine.FindStringSubmatch(s)
	if g == nil {
		return ""
	}
	out := g[1] + "%"
	switch {
	case strings.HasPrefix(g[2], "charging"):
		out += ", charging"
		if g[3] != "" && g[3] != "0:00" {
			out += ", " + g[3] + " until it's full"
		}
	case strings.HasPrefix(g[2], "discharging"):
		out += ", on battery"
		if g[3] != "" && g[3] != "0:00" {
			out += ", about " + g[3] + " left"
		}
	default:
		out += ", plugged in"
	}
	return out
}

// busiest are the programs that use the most of the processor now, by name, never what they were started with.
func (d desk) busiest(ctx context.Context) (out []string) {
	var s string
	switch d.os {
	case "darwin":
		s, _ = d.run(ctx, "", nil, "ps", "-Aceo", "pcpu=,comm=", "-r")
	case "linux":
		s, _ = d.run(ctx, "", nil, "ps", "-eo", "pcpu=,comm=", "--sort=-pcpu")
	case "windows":
		s, _ = d.powershell(ctx, "", "Get-CimInstance Win32_PerfFormattedData_PerfProc_Process | Where-Object { $_.Name -notin '_Total','Idle' } | Sort-Object PercentProcessorTime -Descending | Select-Object -First 8 | ForEach-Object { \"$($_.PercentProcessorTime) $($_.Name)\" }", nil)
	}
	sum := map[string]float64{}
	var names []string
	for _, l := range strings.Split(s, "\n") {
		n, name, ok := strings.Cut(strings.TrimSpace(l), " ")
		v, err := strconv.ParseFloat(strings.ReplaceAll(n, ",", "."), 64)
		name, _, _ = strings.Cut(strings.TrimSpace(name), "#") // Windows counts them: chrome#3
		if !ok || err != nil || name == "" || name == "ps" {
			continue
		}
		if _, had := sum[name]; !had {
			names = append(names, name)
		}
		sum[name] += v
	}
	sort.SliceStable(names, func(i, j int) bool { return sum[names[i]] > sum[names[j]] })
	for _, n := range names {
		if sum[n] < 5 || len(out) == 5 {
			break
		}
		out = append(out, fmt.Sprintf("%s %.0f%%", n, sum[n]))
	}
	return out
}

// ---------- through the window program ----------

// deskDid is the window program's answer to something it was asked to do (window/mac's Desk.swift).
type deskDid struct {
	ID      int      `json:"id"`
	OK      bool     `json:"ok"`
	Why     string   `json:"why"`   // notify: "off" (the person switched them off); else what went wrong
	Holds   string   `json:"holds"` // the clipboard: text or picture (in the file it was told), files (Names), secret, shut, or nothing
	Text    string   `json:"text"`  // the words in a picture; the app in front; the one a file opened in
	Names   []string `json:"names"`
	Windows []int    `json:"windows"`
}

// askDesk has the window program do something for the computer tool: open (a file), notify, clipboard, apps (that are open), windows
// (an app's, the one in front first), screen (whether macOS lets Chimera take pictures of it; Name "ask" has it ask
// the person) or words (what a picture says). ok is false when there's no window program, or it doesn't answer.
func (s *shellLine) askDesk(ctx context.Context, what string, m shellSays) (got deskDid, ok bool) {
	if s.kindNow() != "mac" {
		return got, false
	}
	ch := make(chan deskDid, 1)
	s.mu.Lock()
	if s.did == nil {
		s.did = map[int]chan deskDid{}
	}
	s.pickNext++
	m.ID = s.pickNext
	s.did[m.ID] = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.did, m.ID)
		s.mu.Unlock()
	}()
	m.Type, m.Why = "desk", what
	if !s.say(m) {
		return got, false
	}
	t := time.NewTimer(deskTime)
	defer t.Stop()
	select {
	case got = <-ch:
		return got, got.ID == m.ID
	case <-ctx.Done():
	case <-t.C:
	}
	return got, false
}

// heardDesk takes the window program's answer ("did {…}").
func (s *shellLine) heardDesk(line string) {
	var d deskDid
	if json.Unmarshal([]byte(line), &d) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.did[d.ID]; ch != nil {
		select {
		case ch <- d:
		default:
		}
	}
}
