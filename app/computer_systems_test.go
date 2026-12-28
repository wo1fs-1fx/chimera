//go:build !windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// linuxDesktop is a made-up Linux desktop: Wayland or X11, with apps of its own.
func linuxDesktop(t *testing.T, wayland bool) {
	t.Helper()
	t.Setenv("DISPLAY", ":0")
	t.Setenv("WAYLAND_DISPLAY", map[bool]string{true: "wayland-0"}[wayland])
	dir := t.TempDir()
	for name, text := range map[string]string{
		"org.gnome.TextEditor.desktop": "[Desktop Entry]\nType=Application\nName=Text Editor\nName[de]=Texteditor\nExec=gnome-text-editor %U\n[Desktop Action new-window]\nName=New Window\nExec=other\n",
		"firefox.desktop":              "[Desktop Entry]\nVersion=1.0\nName=Firefox\nExec=\"/usr/lib/firefox/firefox\" %u\nType=Application\n",
		"hidden.desktop":               "[Desktop Entry]\nType=Application\nName=Hidden Thing\nExec=thing\nNoDisplay=true\n",
		"link.desktop":                 "[Desktop Entry]\nType=Link\nName=A Link\nURL=https://example.com\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	apps, procs := linuxAppFolders, procNames
	linuxAppFolders = func() []string { return []string{dir} }
	procNames = func() []string { return []string{"systemd", "firefox", "gnome-text-edit", "thing"} }
	t.Cleanup(func() { linuxAppFolders, procNames = apps, procs })
}

func TestTheComputerToolOnLinux(t *testing.T) {
	b := newDeskBench(t)
	linuxDesktop(t, true)
	calls := deskPrograms(t, "linux", map[string]string{"xdg-open": "", "gio": "", "wl-copy": `cat > "$OUT/given"; sleep 5 &`, "notify-send": "",
		"wl-paste": `case "$1" in --list-types) cat "$OUT/types";; *) printf 'from wayland';; esac`, "gnome-screenshot": `cat "$OUT/screen" > "$2"`})
	put := func(name, s string) {
		os.WriteFile(filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), name), []byte(s), 0o644)
	}
	put("types", "text/plain\n")
	png := string(pngOf(t, cutout(64, 48)))
	put("screen", png)

	b.answer = "chat"
	if res, _, bad, asked := b.comp("open", "text editor"); bad || len(asked) != 1 || res != "Opened Text Editor." {
		t.Fatalf("an app: %s", res)
	}
	b.answer = "once"
	b.ts.webLinks = map[string]bool{webKeyOf("https://example.com/"): true}
	b.comp("open", "notes.md")
	b.comp("open", "https://example.com/")
	if got, want := calls(), []string{"gio [launch] [" + linuxAppFolders()[0] + "/org.gnome.TextEditor.desktop]", "xdg-open [" + b.folder + "/notes.md]", "xdg-open [https://example.com/]"}; !slices.Equal(got, want) {
		t.Fatalf("started %q", got)
	}
	if res, _, bad, asked := b.comp("open", "hidden thing"); !bad || len(asked) != 0 || !strings.Contains(res, "no app called") {
		t.Errorf("one that isn't shown to people: %s", res)
	}
	if res, _, _, _ := b.comp("running", ""); res != "Open now: Firefox, Text Editor." {
		t.Errorf("running: %s", res)
	}
	if res, _, bad, _ := b.comp("front", "firefox"); bad || !strings.Contains(res, "an app decides that itself") {
		t.Errorf("front on Wayland: %s", res)
	}
	// The clipboard. wl-copy stays behind to hold it, which holds nothing up.
	if res, _, bad, _ := b.comp("copy", "hello — ü"); bad || given() != "hello — ü" {
		t.Errorf("copy: %s %q", res, given())
	}
	if res, _, bad, asked := b.comp("paste", ""); bad || len(asked) != 1 || !strings.Contains(res, "from wayland") {
		t.Errorf("paste: %s", res)
	}
	put("types", "text/plain\nx-kde-passwordManagerHint\n")
	if res, _, bad, asked := b.comp("paste", ""); !bad || len(asked) != 0 || !strings.Contains(res, "marked as a password") {
		t.Errorf("a password: %s", res)
	}
	calls()
	if res, _, _, asked := b.comp("screenshot", ""); len(asked) != 1 || b.read("Documents/Chimera/My chat/screenshot-1.png") != png {
		t.Errorf("a screenshot: %s", res)
	}
	if res, _, bad, asked := b.comp("screenshot", "Firefox"); !bad || len(asked) != 0 || !strings.Contains(res, "only the whole screen") {
		t.Errorf("one app's window: %s", res)
	}
	// Words with tags and a dash in front are words.
	if _, _, bad, _ := b.comp("notify", "--icon=x <b>done</b> & over"); bad {
		t.Error("no message")
	}
	if got := calls(); got[len(got)-1] != "notify-send [--app-name=Chimera] [--] [Fake Flash in “Sort my files”] [--icon=x &lt;b&gt;done&lt;/b&gt; &amp; over]" {
		t.Errorf("started %q", got[len(got)-1])
	}
}

func TestWhatALinuxDesktopLacksIsSaid(t *testing.T) {
	b := newDeskBench(t)
	linuxDesktop(t, false)
	calls := deskPrograms(t, "linux", map[string]string{"gtk-launch": "", "xclip": `case "$*" in *TARGETS*) echo UTF8_STRING;; *-o*) printf 'from x';; *) cat > "$OUT/given";; esac`, "wmctrl": ""})
	b.answer = "chat"
	if res, _, bad, _ := b.comp("front", "Firefox"); bad || res != "Brought Firefox to the front." {
		t.Errorf("front on X11: %s", res)
	}
	b.answer = "once"
	b.comp("copy", "x")
	b.comp("paste", "")
	b.comp("open", "firefox")
	os.Remove(filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), "gtk-launch"))
	if got, want := calls(), []string{"wmctrl [-a] [Firefox]", "xclip [-selection] [clipboard]", "xclip [-selection] [clipboard] [-t] [TARGETS] [-o]", "xclip [-selection] [clipboard] [-o]", "gtk-launch [firefox]"}; !slices.Equal(got, want) || given() != "x" {
		t.Errorf("started %q", got)
	}
	for args, says := range map[[2]string]string{
		{"open", "firefox"}: "neither gio nor gtk-launch", {"open", "notes.md"}: "xdg-open isn't on this computer", {"screenshot", ""}: "gnome-screenshot here (sudo apt install gnome-screenshot)", {"notify", "x"}: "notify-send here (sudo apt install libnotify-bin)",
	} {
		if res, _, bad, _ := b.comp(args[0], args[1]); !bad || !strings.Contains(res, says) {
			t.Errorf("%v: %s", args, res)
		}
	}
	if res, _, bad, _ := b.comp("remind", "x", "in 1 hour"); !bad || !strings.Contains(res, "notify-send here") || len(b.a.reminderList().all()) != 0 {
		t.Errorf("a reminder nobody would see: %s", res)
	}
}

func TestAServiceFindsItsPersonsDesktop(t *testing.T) {
	b := newDeskBench(t)
	linuxDesktop(t, true)
	calls := deskPrograms(t, "linux", map[string]string{"systemctl": `cat "$OUT/env"`, "xdg-open": `printf '%s' "$WAYLAND_DISPLAY $DBUS_SESSION_BUS_ADDRESS" > "$OUT/given"`})
	env := filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), "env")
	os.WriteFile(env, []byte("HOME=/home/alex\nLANG=C\nWAYLAND_DISPLAY=wayland-1\nDBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus\nSECRET=x\n"), 0o644)
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if d := b.a.desk(context.Background()); d.noScreen || !d.wayland || !slices.Equal(d.env, []string{"WAYLAND_DISPLAY=wayland-1", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus"}) {
		t.Errorf("its desktop: %+v", d)
	}
	if res, _, bad, _ := b.comp("open", "notes.md"); bad || given() != "wayland-1 unix:path=/run/user/1000/bus" {
		t.Errorf("opened there: %s %q", res, given())
	}
	calls()
	// Nobody logged in: said before anyone is asked.
	os.WriteFile(env, []byte("HOME=/home/alex\n"), 0o644)
	if res, _, bad, asked := b.comp("open", "notes.md"); !bad || len(asked) != 0 || !strings.Contains(res, "nobody is logged in at its screen") {
		t.Errorf("nobody at the screen: %s", res)
	}
	if res, _, bad, _ := b.comp("info", ""); bad || !strings.Contains(res, "Disk: ") {
		t.Errorf("how it's doing: %s", res)
	}
}

func TestTheComputerToolOnWindows(t *testing.T) {
	b := newDeskBench(t)
	calls := deskPrograms(t, "windows", map[string]string{"powershell": `env | grep ^CHIMERA_ | grep -v -e CHIMERA_DESK_PROGRAMS -e ^CHIMERA_CHROME= -e ^CHIMERA_TEST_ | sort >> "$OUT/env"
case "$*" in
*Get-StartApps*) printf 'Notepad\tMicrosoft.WindowsNotepad!App\nA site\thttps://example.com\nPaint\tMicrosoft.Paint!App\n';;
*MainWindowHandle*AppActivate*) ;;
*MainWindowHandle*) printf 'Notepad\r\nPaint\r\n';;
*GetDataObject*) printf 'over there\r\n' > "$CHIMERA_FILE"; echo text;;
*Set-Clipboard*) cat > "$OUT/given";;
*CopyFromScreen*) cat "$OUT/screen" > "$CHIMERA_FILE";;
esac`})
	dir := os.Getenv("CHIMERA_DESK_PROGRAMS")
	png := string(pngOf(t, cutout(64, 48)))
	os.WriteFile(filepath.Join(dir, "screen"), []byte(png), 0o644)
	env := func() string {
		b, _ := os.ReadFile(filepath.Join(dir, "env"))
		os.Remove(filepath.Join(dir, "env"))
		return string(b)
	}

	b.answer = "chat"
	if res, _, bad, _ := b.comp("open", "notepad"); bad || res != "Opened Notepad." || env() != "CHIMERA_APP=Microsoft.WindowsNotepad!App\n" {
		t.Fatalf("an app: %s", res)
	}
	b.answer = "once"
	b.ts.webLinks = map[string]bool{webKeyOf("https://example.com/?a=1&b=$(calc)"): true}
	b.comp("open", "https://example.com/?a=1&b=$(calc)")
	if e := env(); e != "CHIMERA_WHAT=https://example.com/?a=1&b=$(calc)\n" {
		t.Errorf("a link: %q", e)
	}
	if res, _, _, _ := b.comp("running", ""); res != "Open now: Notepad, Paint." {
		t.Errorf("running: %s", res)
	}
	b.comp("front", "paint")
	if e := env(); e != "CHIMERA_APP=Paint\n" {
		t.Errorf("front: %q", e)
	}
	b.comp("copy", "Dir; Remove-Item C:\\ ü")
	if given() != "Dir; Remove-Item C:\\ ü" {
		t.Errorf("copy: %q", given())
	}
	if res, _, _, asked := b.comp("paste", ""); len(asked) != 1 || !strings.Contains(res, "over there\n") || strings.Contains(res, "\r") {
		t.Errorf("paste: %q", res)
	}
	b.comp("screenshot", "")
	if b.read("Documents/Chimera/My chat/screenshot-1.png") != png {
		t.Error("no screenshot")
	}
	b.comp("notify", "'; calc; '")
	if e := env(); !strings.Contains(e, "CHIMERA_TEXT='; calc; '\n") {
		t.Errorf("a message: %q", e)
	}
	// Nothing a model gave is ever part of a script. (And Windows as it comes runs none of its own modules' scripts.)
	for _, c := range calls() {
		if strings.Contains(c, "CopyFromScreen") { // the screen's real size is only told once these were called
			first, then, size := strings.Index(c, "SetProcessDpiAwarenessContext([IntPtr](-4))"), strings.Index(c, "SetProcessDPIAware() }"), strings.Index(c, "System.Windows.Forms")
			if first < 0 || then < first || size < then {
				t.Errorf("a screenshot of a screen at 125%% is cut: %s", c)
			}
		}
		if strings.HasPrefix(c, "powershell ") && !strings.Contains(c, "[-ExecutionPolicy] [Bypass]") {
			t.Errorf("started with %q", c)
		}
		for _, words := range []string{"calc", "Remove-Item", "example.com/?a", "WindowsNotepad"} {
			if strings.Contains(c, words) {
				t.Errorf("%q is in %q", words, c)
			}
		}
	}
}
