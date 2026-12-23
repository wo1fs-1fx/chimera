package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// deskFiles reads everything under a folder, by its path in it.
func deskFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(dir, p)
			out[rel] = string(b)
		}
		return nil
	})
	return out
}

const (
	deskFile = "applications/chimera.desktop"
	desk192  = "icons/hicolor/192x192/apps/chimera.png"
	desk512  = "icons/hicolor/512x512/apps/chimera.png"
)

func writeDeskFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChimeraPutsItselfAmongTheApps(t *testing.T) {
	share := filepath.Join(t.TempDir(), "share")
	put := func(exe string, anew, want bool) {
		t.Helper()
		wrote, err := writeDesktopEntry(share, exe, anew)
		if err != nil || wrote != want {
			t.Fatalf("%s (anew %v): wrote %v, %v", exe, anew, wrote, err)
		}
	}
	// As Chimera starts, nothing is there and nothing is put there: maybe it's only a service here.
	put("/home/alex/Chimera/chimera", false, false)
	if f := deskFiles(t, share); len(f) > 0 {
		t.Fatalf("a start alone put %d files there", len(f))
	}
	// Its window opens.
	put("/home/alex/Chimera/chimera", true, true)
	f := deskFiles(t, share)
	for _, line := range []string{"[Desktop Entry]", "Type=Application", "Name=Chimera", "Exec=/home/alex/Chimera/chimera", "TryExec=/home/alex/Chimera/chimera",
		"Icon=chimera", "StartupWMClass=chimera", "StartupNotify=true", "SingleMainWindow=true"} {
		if !strings.Contains(f[deskFile], line+"\n") {
			t.Errorf("no %q in\n%s", line, f[deskFile])
		}
	}
	for path, src := range map[string]string{desk192: "web/img/icon-192.png", desk512: "web/img/icon-512.png"} {
		if b, _ := webFS.ReadFile(src); f[path] != string(b) || len(b) == 0 {
			t.Errorf("%s isn't %s", path, src)
		}
	}
	if len(f) != 3 {
		t.Errorf("%d files, want the entry and two icons", len(f))
	}
	// Opened again, there's nothing to do, and nothing is written.
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	for p := range f {
		_ = os.Chtimes(filepath.Join(share, p), old, old)
	}
	put("/home/alex/Chimera/chimera", true, false)
	put("/home/alex/Chimera/chimera", false, false)
	for p := range f {
		if fi, err := os.Stat(filepath.Join(share, p)); err != nil || !fi.ModTime().Equal(old) {
			t.Errorf("%s was written again (%v)", p, err)
		}
	}
	// It's somewhere else now: its own entry goes along as it starts.
	put("/opt/chimera/chimera", false, true)
	if f = deskFiles(t, share); !strings.Contains(f[deskFile], "\nExec=/opt/chimera/chimera\n") {
		t.Error(f[deskFile])
	}
	// An icon of Chimera's that's older, or gone, is put right with it.
	older := strings.Replace(f[deskFile], deskIconSums, deskIconSums+shortSum([]byte("an older icon"))+",", 1)
	body, _, _ := strings.Cut(older, deskSum)
	writeDeskFile(t, filepath.Join(share, deskFile), body+deskSum+shortSum([]byte(body))+"\n")
	writeDeskFile(t, filepath.Join(share, desk192), "an older icon")
	_ = os.Remove(filepath.Join(share, desk512))
	put("/opt/chimera/chimera", false, true)
	if now := deskFiles(t, share); now[desk192] != f[desk192] || now[desk512] != f[desk512] || now[deskFile] != f[deskFile] {
		t.Error("the older icon stayed, or the entry isn't as it was")
	}
	// Someone changed the entry: it's theirs.
	theirs := strings.Replace(f[deskFile], "Name=Chimera", "Name=Alex's Chimera", 1)
	writeDeskFile(t, filepath.Join(share, deskFile), theirs)
	put("/somewhere/else/chimera", true, false)
	if now := deskFiles(t, share); now[deskFile] != theirs {
		t.Error("an entry that someone changed was written over")
	}
}

func TestWhatOthersPutAmongTheAppsStays(t *testing.T) {
	for name, text := range map[string]string{
		"another program of that name":                "[Desktop Entry]\nType=Application\nName=UCSF Chimera\nExec=/usr/local/bin/chimera %F\nIcon=chimera\n",
		"one that opens the browser, changed by hand": "[Desktop Entry]\nType=Application\nName=Chimera\nComment=Mine\nExec=xdg-open http://127.0.0.1:7470\nCategories=Utility;\n",
		"an empty one": "",
	} {
		share := t.TempDir()
		writeDeskFile(t, filepath.Join(share, deskFile), text)
		if wrote, err := writeDesktopEntry(share, "/home/alex/Chimera/chimera", true); wrote || err != nil {
			t.Errorf("%s: wrote %v, %v", name, wrote, err)
		}
		if f := deskFiles(t, share); f[deskFile] != text || len(f) != 1 {
			t.Errorf("%s: %d files, %q", name, len(f), f[deskFile])
		}
	}
	// A link somebody made there.
	share := t.TempDir()
	real := filepath.Join(t.TempDir(), "mine.desktop")
	writeDeskFile(t, real, "mine")
	_ = os.MkdirAll(filepath.Join(share, "applications"), 0o755)
	if err := os.Symlink(real, filepath.Join(share, deskFile)); err != nil {
		t.Skip(err)
	}
	if wrote, err := writeDesktopEntry(share, "/home/alex/Chimera/chimera", true); wrote || err != nil {
		t.Errorf("a link: wrote %v, %v", wrote, err)
	}
	if b, _ := os.ReadFile(real); string(b) != "mine" {
		t.Error("wrote through a link")
	}
	// Another program's icon of that name.
	share = t.TempDir()
	writeDeskFile(t, filepath.Join(share, desk192), "a molecule")
	if wrote, err := writeDesktopEntry(share, "/home/alex/Chimera/chimera", true); !wrote || err != nil {
		t.Fatalf("wrote %v, %v", wrote, err)
	}
	if f := deskFiles(t, share); f[desk192] != "a molecule" || f[desk512] == "" || strings.Contains(entryLine(f[deskFile], deskIconSums), ",") {
		t.Errorf("another program's icon: %q, %q", f[desk192], entryLine(f[deskFile], deskIconSums))
	}
}

// The setup script for Linux put an entry there that opens the page in the browser: from the first start of a
// Chimera that has a window here, it opens Chimera.
func TestTheSetupScriptsEntryIsBroughtUpToDate(t *testing.T) {
	share := t.TempDir()
	writeDeskFile(t, filepath.Join(share, deskFile), "[Desktop Entry]\nType=Application\nName=Chimera\nComment=Open Chimera\nExec=xdg-open http://127.0.0.1:7470\nIcon="+
		share+"/icons/chimera.png\nCategories=Utility;\n")
	writeDeskFile(t, filepath.Join(share, "icons/chimera.png"), "its icon")
	if wrote, err := writeDesktopEntry(share, "/home/alex/Chimera/chimera", false); !wrote || err != nil {
		t.Fatalf("wrote %v, %v", wrote, err)
	}
	f := deskFiles(t, share)
	if !strings.Contains(f[deskFile], "\nExec=/home/alex/Chimera/chimera\n") || f[desk192] == "" || f["icons/chimera.png"] != "its icon" {
		t.Errorf("%d files\n%s", len(f), f[deskFile])
	}
}

// execOf reads an entry's Exec as the desktop does: first what a text in an entry stands for, then the words
// of a command line, then the % codes.
func execOf(t *testing.T, entry string) []string {
	t.Helper()
	line := []rune(strings.ReplaceAll(entryLine(entry, "Exec="), `\\`, `\`))
	var words []string
	word, in, quoted := "", false, false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quoted && c == '\\' && i+1 < len(line) && strings.ContainsRune("\"`$\\", line[i+1]):
			i++
			word += string(line[i])
		case c == '"':
			quoted, in = !quoted, true
		case c == ' ' && !quoted:
			if in {
				words = append(words, word)
			}
			word, in = "", false
		case !quoted && strings.ContainsRune("'\\><~|&;$*?#()`", c):
			t.Fatalf("a %q outside quotes in %s", c, string(line))
		default:
			word, in = word+string(c), true
		}
	}
	if quoted {
		t.Fatalf("a quote that doesn't end in %s", string(line))
	}
	if in {
		words = append(words, word)
	}
	for i, w := range words {
		if strings.Contains(strings.ReplaceAll(w, "%%", ""), "%") {
			t.Fatalf("a %% code in %s", w)
		}
		words[i] = strings.ReplaceAll(w, "%%", "%")
	}
	return words
}

func TestAProgramsPathStaysOneWordInItsEntry(t *testing.T) {
	for _, exe := range []string{"/home/alex/Chimera/chimera", "/home/alex/My Apps/chimera", `/a"b/chimera`, "/a`b/chimera", "/a$HOME/chimera", `/a\b/chimera`,
		"/100%/chimera", "/a;b&c/chimera", "/it's/chimera", "/é/日本/chimera", `/a \" $(rm) %f/chimera`, "/~/#x/chimera"} {
		entry, err := desktopEntry(exe, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := execOf(t, entry); len(got) != 1 || got[0] != exe {
			t.Errorf("%s opens %q", exe, got)
		}
		if got := strings.ReplaceAll(entryLine(entry, "TryExec="), `\\`, `\`); got != exe {
			t.Errorf("%s is looked for at %s", exe, got)
		}
		if !ownDesktopEntry(entry, "/home/alex/.local/share") {
			t.Errorf("%s: not known as its own", exe)
		}
	}
	for _, exe := range []string{"/a\nExec=evil/chimera", "/a\tb/chimera", "chimera", ""} {
		if entry, err := desktopEntry(exe, nil); err == nil {
			t.Errorf("%q made an entry:\n%s", exe, entry)
		}
	}
}

func TestOnlyALastingProgramGoesAmongTheApps(t *testing.T) {
	t.Setenv("HOME", "/home/alex")
	t.Setenv("XDG_CACHE_HOME", "/home/alex/cache")
	t.Setenv("TMPDIR", "/scratch")
	for exe, want := range map[string]bool{"/home/alex/Chimera/chimera": true, "/home/alex/Downloads/chimera": true, "/opt/chimera": true, "/tmpfiles/chimera": true,
		"/tmp/x/chimera": false, "/home/alex/.cache/.fr-ab12/chimera": false, "/home/alex/cache/x/chimera": false, "/run/user/1000/chimera": false, "/scratch/chimera": false} {
		if lastingPlace(exe) != want {
			t.Errorf("%s: %v", exe, !want)
		}
	}
}

// Only the Chimera on the person's own data folder is the one to open from the apps.
func TestATestCopyStaysOutOfTheApps(t *testing.T) {
	newWindowRig(t, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "share"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	a.holdsFolder = true
	a.putDesktopEntry(true)
	b := NewApp(defaultDataDir(), 0, 0, "http://127.0.0.1:1")
	b.putDesktopEntry(true) // it doesn't run there: a command-line tool, or a test
	b.holdsFolder = true
	onLinux = false
	b.putDesktopEntry(true)
	if f := deskFiles(t, filepath.Join(home, "share")); len(f) > 0 {
		t.Errorf("put %d files among the apps", len(f))
	}
	// (The one that is: this test's program is in a folder that goes away, so it isn't put there either.)
	if exe, _ := os.Executable(); lastingPlace(exe) {
		onLinux = true
		b.putDesktopEntry(true)
		if f := deskFiles(t, filepath.Join(home, "share")); len(f) != 3 {
			t.Errorf("%d files", len(f))
		}
	}
}
