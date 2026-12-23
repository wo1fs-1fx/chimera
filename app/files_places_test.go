package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The chat's own folder is its own however its name was typed, and by a link in it: nothing is asked there, and what
// a link is, is told.
func TestSortingInTheChatsFolderAsItWasTyped(t *testing.T) {
	const chat = chatHome + "/"
	if runtime.GOOS == "darwin" { // where a.txt and A.TXT are one file
		b := newDeskBench(t)
		b.put(chat+"Straße/a.txt", "a")
		b.ts.folder = filepath.Join(b.home, "documents", "chimera", "MY CHAT")
		for _, c := range []string{`{"do": "rename", "path": "notes.md", "to": "n.md"}`, `{"do": "new_folder", "path": "new"}`, `{"do": "copy", "path": "straße/A.TXT", "to": "new/"}`, `{"do": "zip", "path": "Straße", "to": "s.zip"}`, `{"do": "unzip", "path": "s.zip", "to": "out"}`, `{"do": "trash", "path": "Straße/a.txt"}`} {
			if res, _, bad, asked := b.organize("[" + c + "]"); bad || len(asked) > 0 {
				t.Errorf("%s: %s, asked %d times", c, res, len(asked))
			}
		}
	}
	if runtime.GOOS == "windows" {
		return // links want a right of their own there
	}
	b := newDeskBench(t)
	link := filepath.Join(b.home, "to my chat")
	if err := os.Symlink(b.folder, link); err != nil {
		t.Fatal(err)
	}
	b.ts.folder = link
	if res, _, bad, asked := b.organize(`[{"do": "copy", "path": "notes.md", "to": "in/"}, {"do": "zip", "path": "in"}]`); bad || len(asked) > 0 {
		t.Errorf("a folder given by a link: %s, asked %d times", res, len(asked))
	}
	b = newDeskBench(t)
	b.put(chat+"builds/3/out.txt", "o")
	if err := os.Symlink(filepath.Join("builds", "3"), filepath.Join(b.folder, "latest")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ change, want string }{
		{`{"do": "copy", "path": "notes.md", "to": "latest/"}`, "Copied `notes.md` to `builds/3/notes.md`"},
		{`{"do": "move", "path": "latest/out.txt", "to": "latest/o2.txt"}`, "Renamed `latest/out.txt` to `o2.txt`"},
		{`{"do": "trash", "path": "latest"}`, "`latest` is a link, which organize_files leaves alone."},
		{`{"do": "copy", "path": "notes.md", "to": "latest/more/n.md"}`, "Copied `notes.md` to `latest/more/n.md`"},
	} {
		if res, _, _, asked := b.organize("[" + c.change + "]"); !strings.Contains(res, c.want) || len(asked) > 0 {
			t.Errorf("%s: %s, asked %d times; not %q", c.change, res, len(asked), c.want)
		}
	}
	b.have(chat+"builds/3", "notes.md", "o2.txt", "more/n.md")
}

// A chat may have its folder in ~/Library, where an app keeps its add-ons: what's in it is the chat's, whatever the
// folders in it are called, but for keys.
func TestSortingInAFolderInTheLibrary(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's Library")
	}
	b := newDeskBench(t)
	const mine = "Library/Application Support/Blender/5.2/scripts/addons/mine/"
	b.put(mine+"start.py", "import bpy\n")
	b.put(mine+"ops/tools/bevel.py", "def bevel():\n    return 'needle'\n")
	b.put(mine+"keys/server.txt", aKey)
	b.ts.folder = filepath.Join(b.home, filepath.FromSlash(mine))
	b.answer = "no"
	for _, c := range []struct{ tool, args, want string }{
		{"list_files", `{"name": "bevel"}`, "ops/tools/bevel.py"},
		{"search_files", `{"text": "needle"}`, "ops/tools/bevel.py"},
		{"organize_files", `{"changes": [{"do": "copy", "path": "ops", "to": "ops2"}]}`, "Copied `ops` to `ops2`"},
		{"organize_files", `{"changes": [{"do": "zip", "path": "ops"}]}`, "`ops.zip` holds 1 file"},
		{"organize_files", `{"changes": [{"do": "move", "path": "ops2/tools/bevel.py", "to": "old/"}]}`, "Moved `ops2/tools/bevel.py` to `old/bevel.py`"},
		{"organize_files", `{"changes": [{"do": "zip", "path": "keys"}]}`, "there's no file in it"},
	} {
		if res, _, _, asked := b.call(c.tool, c.args); !strings.Contains(res, c.want) || len(asked) > 0 {
			t.Errorf("%s %s: %s, asked %d times; not %q", c.tool, c.args, res, len(asked), c.want)
		}
	}
	// What's beside it stays closed.
	b.put("Library/Application Support/Blender/5.2/config/token.txt", "secret")
	if res, _, bad, asked := b.organize(`[{"do": "copy", "path": "~/Library/Application Support/Blender/5.2/config/token.txt", "to": "t.txt"}]`); !bad || len(asked) > 0 || strings.Contains(res, "secret") {
		t.Errorf("beside it: %s, asked %d times", res, len(asked))
	}
}

// A question's whole list has what's done first and the folders made for it last, and says how many it has no room for.
func TestTheQuestionsListHasEveryChange(t *testing.T) {
	b := newDeskBench(t)
	b.answer = "no"
	var ch []string
	for i := range 4 {
		b.put(fmt.Sprintf("Downloads/p%d.jpg", i), "p")
		ch = append(ch, fmt.Sprintf(`{"do": "move", "path": "~/Downloads/p%d.jpg", "to": "~/Downloads/s%d/%s"}`, i, i, strings.Repeat("d/", 260)))
	}
	ch = append(ch, `{"do": "copy", "path": "~/Documents/plan.txt", "to": "the plan.txt"}`, `{"do": "trash", "path": "~/Downloads/lease.txt"}`)
	res, _, _, asked := b.organize("[" + strings.Join(ch, ",") + "]")
	if len(asked) != 1 || len(asked[0].List) < 100 {
		t.Fatalf("%s: %+v", res, asked)
	}
	a := asked[0] // as the page gets it
	if len(a.List) != askListMax+1 || !strings.HasPrefix(a.List[0], "Move ") || !strings.HasPrefix(a.List[4], "Copy ~/Documents/plan.txt") || !strings.Contains(a.List[5], "lease.txt") || !strings.HasPrefix(a.List[6], "Make the folder ") {
		t.Errorf("the list has %d lines: %q", len(a.List), a.List[:min(len(a.List), 8)])
	}
	if want := fmt.Sprintf("And %d more, which this list has no room for.", 6+4*261-askListMax); a.List[len(a.List)-1] != want {
		t.Errorf("it ends with %q, not %q", a.List[len(a.List)-1], want)
	}
	if a = cleanAsk(Ask{List: []string{"one", "two"}}); !slices.Equal(a.List, []string{"one", "two"}) {
		t.Errorf("a short one: %q", a.List)
	}
}

// Files go to the top of a stick, as anybody puts them there; the stick itself isn't moved or thrown away.
func TestSortingOntoAStick(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macDisks is a Mac's")
	}
	b := newDeskBench(t)
	was := macDisks
	macDisks = filepath.Join(b.home, "Volumes")
	t.Cleanup(func() { macDisks = was })
	for _, p := range []string{"Volumes/STICK/old/x.txt", "Downloads/a.jpg", "Downloads/b.jpg"} {
		b.put(p, p)
	}
	if res, _, bad, _ := b.organize(`[{"do": "copy", "path": "~/Downloads/*.jpg", "to": "~/Volumes/STICK/"}]`); bad {
		t.Errorf("photos to its top: %s", res)
	}
	b.have("Volumes/STICK", "a.jpg", "b.jpg", "old/x.txt")
	for _, c := range []string{`{"do": "trash", "path": "~/Volumes/STICK"}`, `{"do": "move", "path": "~/Volumes/STICK", "to": "~/Pictures/STICK"}`} {
		if res, _, bad, _ := b.organize("[" + c + "]"); !bad {
			t.Errorf("%s: %s", c, res)
		}
	}
	b.have("Volumes/STICK", "a.jpg", "b.jpg", "old/x.txt")
}

// Real disks: one that can only be read, a small stick, and a camera's card with a photo protected on it.
func TestSortingOnRealDisks(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("CHIMERA_TEST_DISK") == "" {
		t.Skip("set CHIMERA_TEST_DISK=1 to make small disk images and sort files on them")
	}
	disk := func(b *deskBench, name, format, size string, readOnly bool, fill func(at string)) string {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		img, at := filepath.Join(dir, "d.dmg"), filepath.Join(b.home, "Volumes", name)
		was := macDisks
		macDisks = filepath.Dir(at)
		t.Cleanup(func() { macDisks = was })
		run := func(args ...string) {
			t.Helper()
			if out, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %v %s", args, err, out)
			}
		}
		away := func() { exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", at).Run() }
		os.MkdirAll(at, 0o755)
		run("create", "-quiet", "-size", size, "-fs", format, "-volname", name, img)
		run("attach", "-quiet", "-nobrowse", "-mountpoint", at, img)
		t.Cleanup(away)
		fill(at)
		if readOnly {
			away()
			os.MkdirAll(at, 0o755)
			run("attach", "-quiet", "-nobrowse", "-readonly", "-mountpoint", at, img)
		}
		return at
	}
	has := func(at string, want ...string) { // macOS keeps a file's marks beside it there, as ._name
		t.Helper()
		for _, p := range want {
			if !fileExists(filepath.Join(at, filepath.FromSlash(p))) {
				t.Errorf("there's no %s on %s", p, filepath.Base(at))
			}
		}
	}
	photos := func(at string) {
		os.Mkdir(filepath.Join(at, "Photos"), 0o755)
		for _, n := range []string{"1.jpg", "2.jpg", "3.jpg"} {
			if err := os.WriteFile(filepath.Join(at, "Photos", n), []byte("photo "+n), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	b := newDeskBench(t)
	at := disk(b, "CARD", "APFS", "20m", true, photos)
	if !onlyRead(at) || onlyRead(b.home) {
		t.Errorf("only read: %v, and the home folder %v", onlyRead(at), onlyRead(b.home))
	}
	res, _, bad, asked := b.organize(`[{"do": "move", "path": "~/Volumes/CARD/Photos/1.jpg", "to": "~/Pictures/"}]`)
	if !bad || !strings.Contains(res, "is on a disk that can only be read, so it can't be taken away from there. It can be copied.") || b.read("Pictures/1.jpg") != "" {
		t.Errorf("moved from a disk that can only be read: %s (asked %d)", res, len(asked))
	}
	b.ts.refused = nil
	if res, _, bad, _ = b.organize(`[{"do": "copy", "path": "~/Volumes/CARD/Photos", "to": "~/Pictures/Photos"}]`); bad || b.read("Pictures/Photos/3.jpg") != "photo 3.jpg" {
		t.Errorf("copied from it: %s", res)
	}

	b = newDeskBench(t)
	at = disk(b, "STICK", "MS-DOS FAT16", "20m", false, photos)
	if most, _ := mayTake(at); most < 15<<20 || most > 20<<20 {
		t.Errorf("room for %s on a stick of 20 MB", humanBytes(most))
	}
	b.put("Downloads/in.zip", zipWith(t, inArchive{"in/a.txt", "a", 0o644}))
	for _, c := range []string{`{"do": "copy", "path": "~/Downloads/lease.txt", "to": "~/Volumes/STICK/"}`, `{"do": "unzip", "path": "~/Downloads/in.zip", "to": "~/Volumes/STICK/in"}`, `{"do": "move", "path": "~/Volumes/STICK/Photos/1.jpg", "to": "~/Pictures/"}`, `{"do": "zip", "path": "~/Volumes/STICK/Photos"}`} {
		if res, _, bad, _ := b.organize("[" + c + "]"); bad {
			t.Errorf("%s: %s", c, res)
		}
	}
	has(at, "Photos.zip", "Photos/2.jpg", "in/in/a.txt", "lease.txt")

	b = newDeskBench(t)
	at = disk(b, "EOS", "MS-DOS FAT32", "40m", false, photos)
	if out, err := exec.Command("/usr/bin/chflags", "uchg", filepath.Join(at, "Photos", "2.jpg")).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	for want, c := range map[string]string{
		"Copied 3": `{"do": "copy", "path": "~/Volumes/EOS/Photos/*.jpg", "to": "~/Pictures/Shoot/"}`,
		"which is locked, so it can't be taken away": `{"do": "move", "path": "~/Volumes/EOS/Photos", "to": "~/Pictures/Moved"}`,
	} {
		b.ts.refused = nil
		if res, _, _, _ := b.organize("[" + c + "]"); !strings.Contains(res, want) {
			t.Errorf("%s: %s", c, res)
		}
	}
	b.have("Pictures", "Shoot/1.jpg", "Shoot/2.jpg", "Shoot/3.jpg")
	has(at, "Photos/1.jpg", "Photos/2.jpg", "Photos/3.jpg")
}

// A name macOS wrote with a space or an apostrophe of its own is tried as it writes them, with no look at a folder.
func TestNamesAsMacOSWritesThem(t *testing.T) {
	b := newDeskBench(t)
	const shot, letter = "Screenshot 2026-12-22 at 9.41.07\u202fAM.png", "Alex\u2019s letter at 5\u202fPM.txt"
	b.put("Desktop/"+shot, "x")
	b.put("Desktop/in/"+letter, "x")
	desk := filepath.Join(b.home, "Desktop")
	for _, c := range []struct {
		look  bool
		parts []string
		want  string
	}{
		{false, []string{"Screenshot 2026-12-22 at 9.41.07 AM.png"}, shot},
		{false, []string{"in", "Alex's letter at 5 PM.txt"}, "in/" + letter},
		{false, []string{"Screenshot 2026-12-22 at 9.41.08 AM.png"}, ""},
		{false, []string{"in", "alex' s letter.txt"}, ""},
	} {
		got, ok := sameBelow(desk, c.parts, c.look)
		if ok != (c.want != "") || ok && got != filepath.Join(desk, filepath.FromSlash(c.want)) {
			t.Errorf("%q gave %q %v", c.parts, got, ok)
		}
	}
}
