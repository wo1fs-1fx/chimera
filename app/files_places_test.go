package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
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

// disk is a real disk in the bench's ~/Volumes, a small image with what fill puts on it. again takes it out and puts it
// in again.
func (b *deskBench) disk(name, format, size string, fill func(at string)) (at string, again func(how ...string)) {
	t := b.t
	t.Helper()
	if runtime.GOOS != "darwin" || os.Getenv("CHIMERA_TEST_DISK") == "" {
		t.Skip("set CHIMERA_TEST_DISK=1 to make small disk images and sort files on them")
	}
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
	put := func(how ...string) {
		t.Helper()
		os.MkdirAll(at, 0o755)
		run(append([]string{"attach", "-quiet", "-nobrowse", "-mountpoint", at, img}, how...)...)
	}
	away := func() { exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", at).Run() }
	run("create", "-quiet", "-size", size, "-fs", format, "-volname", name, img)
	put()
	t.Cleanup(away)
	fill(at)
	return at, func(how ...string) { t.Helper(); away(); put(how...) }
}

// Real disks: one that can only be read, a small stick, and a camera's card with a photo protected on it.
func TestSortingOnRealDisks(t *testing.T) {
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
	at, again := b.disk("CARD", "APFS", "20m", photos)
	again("-readonly")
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
	at, _ = b.disk("STICK", "MS-DOS FAT16", "20m", photos)
	if room := roomOn(at); room < 15<<20 || room > 20<<20 {
		t.Errorf("room for %s on a stick of 20 MB", humanBytes(room))
	}
	b.put("Downloads/in.zip", zipWith(t, inArchive{"in/a.txt", "a", 0o644}))
	for _, c := range []string{`{"do": "copy", "path": "~/Downloads/lease.txt", "to": "~/Volumes/STICK/"}`, `{"do": "unzip", "path": "~/Downloads/in.zip", "to": "~/Volumes/STICK/in"}`, `{"do": "move", "path": "~/Volumes/STICK/Photos/1.jpg", "to": "~/Pictures/"}`, `{"do": "zip", "path": "~/Volumes/STICK/Photos"}`} {
		if res, _, bad, _ := b.organize("[" + c + "]"); bad {
			t.Errorf("%s: %s", c, res)
		}
	}
	has(at, "Photos.zip", "Photos/2.jpg", "in/in/a.txt", "lease.txt")

	b = newDeskBench(t)
	at, _ = b.disk("EOS", "MS-DOS FAT32", "40m", photos)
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

// A folder moved off a stick, or onto another disk, is there whole, whatever its files are called. What can't be taken
// away where it was is told as that, and the Undo leaves the whole one alone.
func TestMovingAFolderBetweenDisks(t *testing.T) {
	const ue = "Z\u00fcrich" // as a PC or a camera writes it: macOS lists it with the two signs of an old Mac
	for _, format := range []string{"ExFAT", "MS-DOS FAT32", "HFS+J", "APFS"} {
		b := newDeskBench(t)
		at, _ := b.disk("STICK", format, "40m", func(at string) {
			os.MkdirAll(filepath.Join(at, "Trip", ue), 0o755)
			for _, n := range []string{"1.jpg", "(1).jpg", ue + ".jpg", ue + "/" + ue + " empty.txt", ue + "/2.jpg"} {
				os.WriteFile(filepath.Join(at, "Trip", n), []byte(strings.Repeat("photo", strings.Count(n, "jpg"))), 0o644)
			}
			os.Symlink("1.jpg", filepath.Join(at, "Trip", ue+" link"))
			os.WriteFile(filepath.Join(at, ue+" plan.txt"), []byte("plan"), 0o644)
		})
		for _, c := range []struct{ change, want string }{
			{`{"do": "move", "path": "~/Volumes/STICK/Trip", "to": "~/Pictures/Trip"}`, "Moved `~/Volumes/STICK/Trip` to `~/Pictures/Trip`. The person"},
			{`{"do": "rename", "path": "~/Volumes/STICK/` + ue + ` plan.txt", "to": "plan.txt"}`, "Renamed "},
		} {
			if res, _, bad, _ := b.organize("[" + c.change + "]"); bad || !strings.Contains(res, c.want) {
				t.Errorf("%s: %s: %s", format, c.change, res)
			}
		}
		if _, err := os.Lstat(filepath.Join(at, "Trip")); err == nil || !fileExists(filepath.Join(at, "plan.txt")) {
			t.Errorf("%s: the stick holds %q", format, treeNow(at))
		}
		came := ue
		if format != "APFS" {
			came = "Zu\u0308rich"
		}
		b.have("Pictures/Trip", "1.jpg", "(1).jpg", came+".jpg", came+" link", came+"/2.jpg", came+"/"+came+" empty.txt")
	}

	b := newDeskBench(t)
	b.disk("Backup", "APFS", "20m", func(string) {})
	for _, n := range []string{"1.jpg", "2.jpg", "kept/3.jpg"} {
		b.put("Pictures/Trip/"+n, "photo "+n)
	}
	kept := filepath.Join(b.home, "Pictures", "Trip", "kept")
	if out, err := exec.Command("/bin/chmod", "+a", "everyone deny delete", kept).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Cleanup(func() { exec.Command("/bin/chmod", "-RN", kept).Run() })
	res, shown, bad, _ := b.organize(`[{"do": "move", "path": "~/Pictures/Trip", "to": "~/Volumes/Backup/Trip"}]`)
	if bad || !strings.Contains(res, "What's left at `~/Pictures/Trip` couldn't be taken away (its permissions don't let Chimera at it), and `~/Volumes/Backup/Trip` is the whole one.") ||
		shown != "Moved `~/Pictures/Trip` to `~/Volumes/Backup/Trip`, but some of it is still where it was" {
		t.Errorf("%s (%s)", res, shown)
	}
	for range 2 { // the whole one stays where it is until its old place is free
		u := b.undoNow(b.ts.lastUndo)
		if u.Back != 0 || !strings.Contains(u.words(), "~/Pictures/Trip (some of it stayed there, and is in its way)") || !b.undoOpen(b.ts.lastUndo) {
			t.Errorf("undone: %s", u.words())
		}
		b.have("Volumes/Backup/Trip", "1.jpg", "2.jpg", "kept/3.jpg")
	}
	exec.Command("/bin/chmod", "-RN", kept).Run()
	os.RemoveAll(filepath.Join(b.home, "Pictures", "Trip"))
	if u := b.undoNow(b.ts.lastUndo); u.words() != "Put back 1 thing." {
		t.Errorf("undone after that: %s", u.words())
	}
	b.have("Pictures/Trip", "1.jpg", "2.jpg", "kept/3.jpg")
}

// A camera's card or a small stick is FAT, and there macOS gives a file the day's date with every new name. Photos go
// off it all the same, and keep their dates: moved, copied onto it, renamed on it, back out of the Trash, and when they
// have to stay.
func TestPhotosOnACameraCardKeepTheirDates(t *testing.T) {
	summer, fall := time.Date(2026, 7, 14, 18, 30, 0, 0, time.Local), time.Date(2026, 10, 3, 9, 0, 0, 0, time.Local)
	for _, format := range []string{"MS-DOS FAT32", "MS-DOS FAT16"} {
		b := newDeskBench(t)
		old := func(p string) {
			os.MkdirAll(filepath.Dir(p), 0o755)
			for _, err := range []error{os.WriteFile(p, []byte("photo"), 0o644), os.Chtimes(p, summer, summer)} {
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		at, again := b.disk("CARD", format, "40m", func(at string) {
			for _, n := range []string{"DCIM/1.jpg", "DCIM/2.jpg", "DCIM/3.jpg", "trip/4.jpg", "a.jpg", "b.jpg", "c.jpg"} {
				old(filepath.Join(at, n))
			}
		})
		again()
		if !datesNames(at) || datesNames(b.home) { // elsewhere another date is somebody's save
			t.Errorf("%s: gives files another date: %v, and the home folder %v", format, datesNames(at), datesNames(b.home))
		}
		old(filepath.Join(b.home, "Pictures", "d.jpg"))
		for _, c := range []struct{ change, want string }{
			{`{"do": "move", "path": "~/Volumes/CARD/DCIM/*.jpg", "to": "~/Pictures/Summer/"}`, "Moved 3"},
			{`{"do": "move", "path": "~/Volumes/CARD/trip", "to": "~/Pictures/trip"}`, "Moved `~/Volumes/CARD/trip`"},
			{`{"do": "rename", "path": "~/Volumes/CARD/a.jpg", "to": "beach.jpg"}`, "Renamed"},
			{`{"do": "copy", "path": "~/Pictures/d.jpg", "to": "~/Volumes/CARD/"}`, "Copied"},
			{`{"do": "trash", "path": "~/Volumes/CARD/b.jpg"}`, "Put `~/Volumes/CARD/b.jpg` in the Trash"},
		} {
			if res, _, bad, _ := b.organize("[" + c.change + "]"); bad || !strings.Contains(res, c.want) {
				t.Errorf("%s: %s: %s", format, c.change, res)
			}
		}
		if u := b.undoNow(b.ts.lastUndo); u.Back != 1 {
			t.Errorf("%s: %s", format, u.words())
		}
		for _, p := range []string{"Pictures/Summer/1.jpg", "Pictures/Summer/2.jpg", "Pictures/Summer/3.jpg", "Pictures/trip/4.jpg", "Volumes/CARD/beach.jpg", "Volumes/CARD/d.jpg", "Volumes/CARD/b.jpg"} {
			if st, err := os.Stat(filepath.Join(b.home, p)); err != nil || !st.ModTime().Equal(summer) {
				t.Errorf("%s: %s: %v %v", format, p, st, err)
			}
		}
		// One that's changed while it's copied stays, with the date it has then.
		c, n := filepath.Join(at, "c.jpg"), 0
		ctx := meanwhile{context.Background(), func() {
			if n++; n == 2 {
				os.Chtimes(c, fall, fall)
			}
		}}
		if err := moveThing(ctx, c, filepath.Join(b.home, "Pictures", "c.jpg")); !errors.Is(err, errSavedMeanwhile) {
			t.Errorf("%s: changed while it was copied: %v", format, err)
		}
		if st, err := os.Stat(c); err != nil || !st.ModTime().Equal(fall) || b.read("Pictures/c.jpg") != "" {
			t.Errorf("%s: what had to stay: %v %v", format, st, err)
		}
	}
}

// On a stick macOS keeps a file's marks in another one beside it. That's a part of the file: it isn't copied, zipped or
// counted by itself, and an Undo goes on when it has changed, as it does with a look in the Finder.
func TestWhatAStickKeepsBesideAFile(t *testing.T) {
	const from = "com.apple.metadata:kMDItemWhereFroms"
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(args[0], args[1:]...).CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, format := range []string{"ExFAT", "MS-DOS FAT32", "APFS"} {
		b := newDeskBench(t)
		at, _ := b.disk("STICK", format, "40m", func(at string) {
			os.Mkdir(filepath.Join(at, "Web"), 0o755)
			for _, n := range []string{"._note", "note", "(1).jpg", "2.jpg"} { // the first is somebody's own
				os.WriteFile(filepath.Join(at, "Web", n), []byte("photo "+n), 0o644)
			}
			for _, n := range []string{"(1).jpg", "2.jpg"} {
				run("/usr/bin/xattr", "-w", from, "example.com", filepath.Join(at, "Web", n))
			}
		})
		look := func(dir string) { // in the Finder
			p := b.put(dir+"/.DS_Store", "Finder's")
			run("/usr/bin/chflags", "hidden", p)
		}
		stick := func(p string) string { return filepath.Join(at, filepath.FromSlash(p)) }
		do := func(change, want string) string {
			t.Helper()
			res, _, bad, _ := b.organize("[" + change + "]")
			if bad || !strings.Contains(res, want) {
				t.Errorf("%s: %s: %s", format, change, res)
			}
			return b.ts.lastUndo
		}
		undone := func(id, want string) {
			t.Helper()
			if u := b.undoNow(id); u.words() != want {
				t.Errorf("%s: %s", format, u.words())
			}
		}
		// Copied on the stick and off it, each file has its marks and nothing else came along.
		do(`{"do": "copy", "path": "~/Volumes/STICK/Web", "to": "~/Pictures/Web"}`, "Copied ")
		b.have("Pictures/Web", "._note", "note", "(1).jpg", "2.jpg")
		do(`{"do": "copy", "path": "~/Volumes/STICK/Web", "to": "~/Volumes/STICK/Again"}`, "Copied ")
		for _, p := range []string{filepath.Join(b.home, "Pictures", "Web", "(1).jpg"), stick("Again/(1).jpg"), stick("Again/2.jpg")} {
			if got := run("/usr/bin/xattr", "-p", from, p); got != "example.com" {
				t.Errorf("%s: the marks of %s: %q", format, p, got)
			}
		}
		if got := b.read("Volumes/STICK/Again/._note"); got != "photo ._note" {
			t.Errorf("%s: somebody's own: %q", format, got)
		}
		do(`{"do": "zip", "path": "~/Volumes/STICK/Web"}`, "`~/Volumes/STICK/Web.zip` holds 4 files (")
		if got := zipWords(t, stick("Web.zip")); len(got) != 4 || got["Web/._note"] != "photo ._note" {
			t.Errorf("%s: the zip holds %q", format, got)
		}
		// On the Mac's own disk it's a file like any other, and it gets to a stick too.
		b.put("Pictures/Old/(1).jpg", "photo")
		b.put("Pictures/Old/._(1).jpg", "\x00\x05\x16\x07\x00\x02\x00\x00left from a stick")
		do(`{"do": "copy", "path": "~/Pictures/Old", "to": "~/Pictures/New"}`, "Copied ")
		b.have("Pictures/New", "(1).jpg", "._(1).jpg")
		do(`{"do": "copy", "path": "~/Pictures/Old", "to": "~/Volumes/STICK/Old"}`, "Copied ")

		b.put("Music/a.mp3", "a song")
		song := do(`{"do": "move", "path": "~/Music/a.mp3", "to": "~/Volumes/STICK/Songs/"}`, "Moved ")
		trip := do(`{"do": "copy", "path": "~/Pictures/Web", "to": "~/Volumes/STICK/Trip"}`, "Copied ")
		look("Volumes/STICK/Songs")
		look("Volumes/STICK/Trip")
		run("/usr/bin/xattr", "-w", "com.apple.lastuseddate#PS", "just now", stick("Trip/2.jpg")) // it was opened
		undone(trip, "Put back 1 thing.")
		undone(song, "Put back 1 thing.")
		if b.read("Music/a.mp3") != "a song" || fileOrDir(stick("Songs")) || fileOrDir(stick("Trip")) {
			t.Errorf("%s: undone, the stick holds %q", format, treeNow(at))
		}
		os.Mkdir(stick("Out"), 0o755)
		look("Volumes/STICK/Out")
		do(`{"do": "unzip", "path": "~/Volumes/STICK/Web.zip", "to": "~/Volumes/STICK/Out"}`, "Unzipped `~/Volumes/STICK/Web.zip` to `~/Volumes/STICK/Out`")
	}
}

// In a chat whose folder is on a stick a file that's saved anew is one file, whatever its name, and Undo of where it was
// put still knows it.
func TestFilesSavedAnewOnAStick(t *testing.T) {
	const ue = "Z\u00fcrich.txt" // as a PC writes it
	for _, format := range []string{"ExFAT", "MS-DOS FAT32"} {
		b := newDeskBench(t)
		at, _ := b.disk("STICK", format, "40m", func(at string) { os.Mkdir(filepath.Join(at, "Site"), 0o755) })
		b.folder = filepath.Join(at, "Site")
		b.ts.folder = b.folder
		for how, save := range b.savedAnew() {
			b.put("Volumes/STICK/Site/"+ue, "some words\n")
			b.organize(`[{"do": "move", "path": "*.txt", "to": "sorted/"}]`)
			id := b.ts.lastUndo
			save("sorted/" + ue)
			now := b.read("Volumes/STICK/Site/sorted/" + ue)
			if got, _ := os.ReadDir(filepath.Join(b.folder, "sorted")); now == "some words\n" || len(slices.DeleteFunc(got, func(e os.DirEntry) bool { return strings.HasPrefix(e.Name(), "._") })) != 1 {
				t.Errorf("%s, %s: it holds %q; %v", format, how, now, got)
			}
			if u := b.undoNow(id); u.words() != "Put back 1 thing." || b.read("Volumes/STICK/Site/"+ue) != now {
				t.Errorf("%s, %s: %s", format, how, u.words())
			}
		}
	}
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
