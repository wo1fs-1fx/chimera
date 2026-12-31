package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// Tests never reach this computer's own Trash: theirs is the one of the made-up home folder.
func init() {
	putInTrash = func(_ context.Context, full string) (string, error) {
		home, err := filepath.EvalSymlinks(os.Getenv("HOME"))
		tmp, _ := filepath.EvalSymlinks(os.TempDir())
		if err != nil || !inDir(tmp, home) {
			return "", errors.New("a test's Trash needs a made-up home folder")
		}
		return trashByRules(full, home, "", time.Now())
	}
}

// have checks which files a folder of the made-up home holds, by their paths in it.
func (b *deskBench) have(dir string, want ...string) {
	b.t.Helper()
	var got []string
	root := filepath.Join(b.home, filepath.FromSlash(dir))
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && p != root {
			rel, _ := filepath.Rel(root, p)
			if d.IsDir() {
				if es, _ := os.ReadDir(p); len(es) > 0 {
					return nil
				}
				rel += "/"
			}
			got = append(got, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		b.t.Fatalf("%s holds %q, not %q", dir, got, want)
	}
}

func (b *deskBench) organize(changes string) (res, shown string, bad bool, asked []Ask) {
	b.t.Helper()
	return b.call("organize_files", `{"changes": `+changes+`}`)
}

func TestSortingFilesInTheChatsFolder(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat"
	for _, f := range []string{"a.jpg", "b.JPG", "c.png", "report.pdf", "old/x.txt"} {
		b.put(chat+"/"+f, f)
	}
	// Moves into a folder that isn't there yet, a rename that keeps the ending, a copy beside it, a folder: nobody asked.
	res, shown, bad, asked := b.organize(`[{"do": "move", "path": "a.jpg", "to": "Photos"}, {"do": "move", "path": "b.JPG", "to": "Photos/"}, {"do": "rename", "path": "report.pdf", "to": "Lease 2026"}, {"do": "copy", "path": "notes.md", "to": "notes copy.md"}, {"do": "new_folder", "path": "Empty/In it"}]`)
	if bad || len(asked) != 0 || res != "Moved 2, renamed 1, copied 1 and made 1 folder. The person can undo it with the button under this. If they ask you to, call this with the change {\"do\": \"undo\"}." || shown != "Moved 2, renamed 1, copied 1 and made 1 folder" {
		t.Fatalf("%s | %s", res, shown)
	}
	b.have(chat, "Photos/a.jpg", "Photos/b.JPG", "c.png", "Lease 2026.pdf", "notes.md", "notes copy.md", "Empty/In it/", "old/x.txt")
	id := b.ts.lastUndo
	if id == "" || len(b.kept()) != 0 {
		t.Fatalf("undo %q, kept %v", id, b.kept())
	}
	// A taken name gets a number; a pattern takes several; a name with other capitals is only a rename.
	b.put(chat+"/a.jpg", "another")
	res, _, bad, _ = b.organize(`[{"do": "move", "path": "a.jpg", "to": "Photos"}, {"do": "move", "path": "*.png", "to": "Photos"}, {"do": "rename", "path": "Photos/b.JPG", "to": "b.jpg"}]`)
	if bad || !strings.HasPrefix(res, "Moved 2 and renamed 1. `Photos/a.jpg` was taken, so it's `a 2.jpg`. They were: moved `a.jpg` to `Photos/a 2.jpg`;") && !strings.Contains(res, "`Photos/a.jpg` was taken, so it's `a 2.jpg`.") {
		t.Fatalf("%s", res)
	}
	b.have(chat, "Photos/a.jpg", "Photos/a 2.jpg", "Photos/b.jpg", "Photos/c.png", "Lease 2026.pdf", "notes.md", "notes copy.md", "Empty/In it/", "old/x.txt")
	if b.read(chat+"/Photos/a.jpg") != "a.jpg" || b.read(chat+"/Photos/a 2.jpg") != "another" {
		t.Fatal("a file was written over")
	}
	// In order: a folder made first, then moved whole; two names changed round.
	res, _, bad, _ = b.organize(`[{"do": "move", "path": "old", "to": "Archive"}, {"do": "move", "path": "Archive/x.txt", "to": "y.txt"}, {"do": "rename", "path": "notes.md", "to": "tmp.md"}, {"do": "rename", "path": "notes copy.md", "to": "notes.md"}, {"do": "rename", "path": "tmp.md", "to": "notes copy.md"}]`)
	if bad || b.read(chat+"/y.txt") != "old/x.txt" || !strings.Contains(res, "Moved 1 and renamed 4.") {
		t.Fatalf("%s", res)
	}
	// Already so; not there; into itself; the folder itself; hidden; nothing at all to do.
	for changes, want := range map[string]string{
		`[{"do": "move", "path": "y.txt", "to": "."}]`:             "Nothing to do: everything is already where you want it.",
		`[{"do": "move", "path": "z.txt", "to": "Photos"}]`:        "Nothing was changed. There's no `z.txt`.",
		`[{"do": "move", "path": "Photos", "to": "Photos/in"}]`:    "`Photos` can't go into itself.",
		`[{"do": "trash", "path": "."}]`:                           "is this chat's own folder",
		`[{"do": "move", "path": "y.txt", "to": ".hidden/y.txt"}]`: "hidden",
		`[{"do": "rename", "path": "y.txt", "to": "a:b"}]`:         "a character a file's name can't have",
		`[{"do": "rename", "path": "y.txt", "to": "CLAUDE.md"}]`:   "notes file",
		`[{"do": "copy", "path": "y.txt"}]`:                        `Change 1 (copy ` + "`y.txt`" + `) doesn't say where to: it needs "to". Nothing was changed.`,
		`[{"do": "shred", "path": "y.txt"}]`:                       `Change 1: "shred" isn't something organize_files does, so nothing was changed.`,
		`[{"path": ""}]`:                                           "so nothing was changed",
		`"what"`:                                                   "Say what to change.",
		`[]`:                                                       "There are no changes in the list.",
		`[{"do": "trash", "path": "y.txt"}, {"do": "move", "path": "y.txt", "to": "Photos"}, {"do": "copy", "path": "nope", "to": "x"}]`: "a change before it takes it away.",
	} {
		if res, _, _, _ := b.organize(changes); !strings.Contains(res, want) {
			t.Errorf("%s gave %q, not %q", changes, res, want)
		}
	}
	if b.read(chat+"/y.txt") == "" {
		t.Fatal("a list that was mostly wrong was done in part")
	}
	// One of several isn't there: it's left out, and the rest is done.
	res, shown, bad, _ = b.organize(`[{"do": "move", "path": "y.txt", "to": "Photos"}, {"do": "move", "path": "nope.txt", "to": "Photos"}, {"do": "trash", "path": "Photos/c.png"}]`)
	if bad || !strings.Contains(res, "Moved 1 and put 1 in the Trash. Left out, 1: There's no `nope.txt`.") || shown != "Moved 1 and put 1 in the Trash (1 left out)" {
		t.Fatalf("%s | %s", res, shown)
	}
	if _, err := os.Stat(filepath.Join(b.home, ".local/share/Trash/files/c.png")); err != nil {
		t.Fatal("it isn't in the Trash")
	}
}

func TestSortingFilesPastTheChatsFolderAsksOnce(t *testing.T) {
	b := newDeskBench(t)
	for i := range 30 {
		b.put(fmt.Sprintf("Downloads/pic %d.jpg", i), fmt.Sprint(i))
	}
	b.put("Downloads/2026/pic 3.jpg", "there before")
	b.put("Downloads/setup.dmg", "x")
	b.put("Pictures/old.jpg", "x")
	b.answer = "no"
	many := `[{"do": "move", "path": "~/Downloads/*.jpg", "to": "~/Downloads/2026/"}, {"do": "rename", "path": "~/Downloads/lease.txt", "to": "Lease.txt"}, {"do": "trash", "path": "~/Downloads/setup.dmg"}]`
	res, shown, bad, asked := b.organize(many)
	if !bad || len(asked) != 1 || !strings.Contains(res, "The person said no, so nothing was done.") || shown != "Didn't change 32 things: you said no" {
		t.Fatalf("%s | %s", res, shown)
	}
	b.have("Downloads/2026", "pic 3.jpg")
	q := asked[0]
	if q.Title != "Change 32 things in Downloads?" || q.Lines[0] != "Move 30, rename 1 and put 1 in the Trash." || !slices.Contains(q.Lines, "One name is taken, so that one gets a 2 at its end.") || !slices.Contains(q.Lines, "Nothing is written over, and you can undo it afterwards.") ||
		len(q.List) != 32 || !slices.Contains(q.List, "Move “~/Downloads/pic 3.jpg” to “~/Downloads/2026/pic 3 2.jpg”") || q.List[31] != "Put ~/Downloads/setup.dmg in the Trash" || q.Yes != "Do it" || q.Chat != "" || q.Always != "" {
		t.Fatalf("the question: %+v", q)
	}
	b.answer = "once"
	if res, _, bad, asked = b.organize(many); !bad || len(asked) != 0 { // the same again: a no holds for the reply
		t.Fatalf("asked again: %s", res)
	}
	b.ts.refused = nil
	if res, shown, bad, asked = b.organize(many); bad || len(asked) != 1 || shown != "Moved 30, renamed 1 and put 1 in the Trash" {
		t.Fatalf("%s | %s", res, shown)
	}
	if b.read("Downloads/2026/pic 3.jpg") != "there before" || b.read("Downloads/2026/pic 3 2.jpg") != "3" || b.read("Downloads/setup.dmg") != "" {
		t.Fatal("not done as asked")
	}
	k := b.kept()
	if len(k) != 1+32 || k[1].What != "Moved ~/Downloads/pic 0.jpg to ~/Downloads/2026/pic 0.jpg" || k[1].Answer != "yes, once" || k[1].Tool != "organize_files" {
		t.Fatalf("what's kept: %d %+v", len(k), k[:min(len(k), 2)])
	}
	// One thing is asked for by its name; without the Trash a yes can be for the chat, and then holds.
	b.answer = "chat"
	res, _, bad, asked = b.organize(`[{"do": "move", "path": "~/Downloads/Lease.txt", "to": "~/Downloads/Papers/"}]`)
	if bad || len(asked) != 1 || asked[0].Title != "Move Lease.txt to Papers?" || !slices.Contains(asked[0].Lines, "Make the folder ~/Downloads/Papers") || asked[0].Chat != "reading and changing files in ~/Downloads" || !strings.HasPrefix(res, "Moved `~/Downloads/Lease.txt` to `~/Downloads/Papers/Lease.txt`.") {
		t.Fatalf("one: %s %+v", res, asked)
	}
	if _, _, bad, asked = b.organize(`[{"do": "rename", "path": "~/Downloads/Papers/Lease.txt", "to": "a.txt"}, {"do": "new_folder", "path": "~/Downloads/Music"}]`); bad || len(asked) != 0 {
		t.Fatalf("allowed before, and asked: %+v", asked)
	}
	b.answer = "once"
	if _, _, bad, asked = b.organize(`[{"do": "trash", "path": "~/Downloads/Papers/a.txt"}]`); bad || len(asked) != 1 || asked[0].Title != "Put a.txt in the Trash?" {
		t.Fatalf("the Trash is asked for each time: %+v", asked)
	}
	if _, _, bad, asked = b.organize(`[{"do": "move", "path": "~/Downloads/2026/pic 1.jpg", "to": "Pictures"}, {"do": "copy", "path": "~/Downloads/2026/pic 2.jpg", "to": "~/Documents/"}]`); bad || len(asked) != 1 || asked[0].Title != "Change 2 things in Downloads, Pictures and Documents?" || b.read("Pictures/pic 1.jpg") != "1" {
		t.Fatalf("three folders: %+v", asked)
	}
	// Into the chat's folder from past it: reading is what's asked for.
	b.ts.refused = nil
	if res, _, bad, asked = b.organize(`[{"do": "copy", "path": "~/Pictures/old.jpg", "to": "old.jpg"}]`); bad || len(asked) != 0 && asked[0].Title != "Copy old.jpg to this chat's folder?" || b.read("Documents/Chimera/My chat/old.jpg") != "x" {
		t.Fatalf("a copy into the chat: %s %+v", res, asked)
	}
	// A place without its whole path is beside what goes there, when that comes from past the chat's folder.
	b.put("Downloads/z1.txt", "1")
	b.put("Downloads/z2.txt", "2")
	if _, _, bad, _ = b.organize(`[{"do": "new_folder", "path": "Sorted"}, {"do": "move", "path": "~/Downloads/z1.txt", "to": "Sorted/"}, {"do": "move", "path": "~/Downloads/z2.txt", "to": "Sorted/two.txt"}]`); bad || b.read("Downloads/Sorted/z1.txt") != "1" || b.read("Downloads/Sorted/two.txt") != "2" {
		t.Fatal("beside it")
	}
	// Nobody there to ask.
	alone := &toolSet{app: b.a, folder: b.folder, set: toolSetDesk}
	if res, _, bad := toolCall(t, alone, "organize_files", `{"changes": [{"do": "trash", "path": "~/Documents/plan.txt"}]}`); !bad || b.read("Documents/plan.txt") == "" {
		t.Fatalf("with nobody there: %s", res)
	}
}

// What stays where it is, whatever a model asks and the person says.
func TestWhatIsntSorted(t *testing.T) {
	b := newDeskBench(t)
	b.put("Pictures/Photos Library.photoslibrary/originals/a.jpg", "x")
	b.put("Downloads/project/.env", "TOKEN=1")
	b.put("Downloads/project/main.go", "package main")
	b.put("Documents/server.key.txt", "-----BEGIN RSA PRIVATE KEY-----\nabc\n")
	if err := os.Symlink(filepath.Join(b.home, ".ssh"), filepath.Join(b.home, "Downloads", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(b.home, ".ssh"), filepath.Join(b.folder, "keys")); err != nil {
		t.Fatal(err)
	}
	macAnswered.Store(macAsksAbout(filepath.Join(b.home, "Downloads")), true) // else what's in there is told after the question
	for changes, want := range map[string]string{
		`[{"do": "trash", "path": "~/Downloads"}]`:                                           "one of the computer's own folders",
		`[{"do": "rename", "path": "~/Documents", "to": "Docs"}]`:                            "is this chat's own folder, or has it in it",
		`[{"do": "trash", "path": "~"}]`:                                                     "a whole home folder",
		`[{"do": "copy", "path": "~/.ssh/id_rsa", "to": "key.txt"}]`:                         "keys and passwords are kept there",
		`[{"do": "move", "path": "~/Downloads/lease.txt", "to": "~/.ssh/authorized"}]`:       "keys and passwords are kept there",
		`[{"do": "move", "path": "~/Downloads/lease.txt", "to": "~/.zshrc"}]`:                "is hidden",
		`[{"do": "move", "path": "~/Downloads/lease.txt", "to": "/etc/hosts2"}]`:             "it belongs to the system",
		`[{"do": "copy", "path": "~/Documents/project/.env", "to": "env.txt"}]`:              "such a file holds keys or passwords",
		`[{"do": "copy", "path": "~/Downloads/project", "to": "project"}]`:                   "?holds `.env`, where keys or passwords are kept, so it doesn't come into the chat's folder",
		`[{"do": "trash", "path": "~/Downloads/link"}]`:                                      "?is a link, which organize_files leaves alone",
		`[{"do": "copy", "path": "~/Downloads/link/id_rsa", "to": "k"}]`:                     "keys or passwords",
		`[{"do": "copy", "path": "keys/id_rsa", "to": "k"}]`:                                 "holds keys or passwords",
		`[{"do": "trash", "path": "keys"}]`:                                                  "is a link, which organize_files leaves alone",
		`[{"do": "trash", "path": "~/Pictures/Photos Library.photoslibrary/originals"}]`:     "which its app looks after",
		`[{"do": "move", "path": "~/Downloads/lease.txt", "to": "~/Downloads/lease.txt/x"}]`: "?is a file, so nothing can go into it",
		`[{"do": "copy", "path": "~/Downloads/../.ssh/id_rsa", "to": "k"}]`:                  "keys and passwords are kept there",
	} {
		b.ts.refused = nil
		looked := strings.HasPrefix(want, "?") // what's there is told only once the person lets it look
		res, _, bad, asked := b.organize(changes)
		if !bad || !strings.Contains(res, strings.TrimPrefix(want, "?")) || looked != (len(asked) == 1 && asked[0].Title == "Let Fake Flash look in Downloads?") || !looked && len(asked) > 0 {
			t.Errorf("%s gave %q (asked %+v), not %q", changes, res, asked, want)
		}
	}
	// A project with keys in it may go somewhere past the chat's folder, where they stay closed.
	if res, _, bad, _ := b.organize(`[{"do": "move", "path": "~/Downloads/project", "to": "~/Documents/work"}]`); bad || b.read("Documents/work/.env") == "" {
		t.Errorf("a project: %s", res)
	}
	many := make([]string, changesAtOnce+1)
	for i := range many {
		many[i] = `{"do": "new_folder", "path": "f` + fmt.Sprint(i) + `"}`
	}
	if res, _, bad, _ := b.organize("[" + strings.Join(many, ",") + "]"); !bad || !strings.Contains(res, "over 500 changes") {
		t.Errorf("too many: %s", res)
	}
}

// On a Mac the first program that opens a folder of the person's brings up macOS's own question. Chimera's comes
// before it: until the person's yes nothing there is read, whatever is to be done, and what can't go for what's in it
// is told then.
func TestSortingOpensNothingBeforeTheYes(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac asks")
	}
	for changes, want := range map[string]string{
		`[{"do": "copy", "path": "~/Downloads/lease.txt", "to": "l.txt"}]`:                                                             "Copied `~/Downloads/lease.txt` to `l.txt`",
		`[{"do": "copy", "path": "~/Downloads/old", "to": "old"}]`:                                                                     "Copied `~/Downloads/old` to `old`",
		`[{"do": "move", "path": "~/Downloads/old", "to": "~/Documents/old"}]`:                                                         "Moved `~/Downloads/old` to `~/Documents/old`",
		`[{"do": "trash", "path": "~/Downloads/lease.txt"}]`:                                                                           "in the Trash",
		`[{"do": "zip", "path": "~/Downloads/old", "to": "old.zip"}]`:                                                                  "`old.zip` holds 1 file",
		`[{"do": "unzip", "path": "~/Downloads/pack", "to": "in"}]`:                                                                    "`in` holds 1 file",
		`[{"do": "copy", "path": "~/Downloads/project", "to": "project"}]`:                                                             "!`~/Downloads/project` holds `.env`, where keys or passwords are kept, so it doesn't come into the chat's folder.",
		`[{"do": "copy", "path": "~/Downloads/key.txt", "to": "k.txt"}]`:                                                               "!`~/Downloads/key.txt` holds a private key, so it doesn't come into the chat's folder.",
		`[{"do": "zip", "path": "~/Downloads/key.txt", "to": "k.zip"}, {"do": "zip", "path": "~/Downloads/lease.txt", "to": "k.zip"}]`: "`k.zip` holds 1 file",
	} {
		b := newDeskBench(t)
		b.put("Downloads/project/.env", "TOKEN=1")
		b.put("Downloads/project/main.go", "package main")
		b.put("Downloads/key.txt", aKey)
		b.put("Downloads/pack", zipWith(t, inArchive{"in/a.txt", "a", 0o644})) // a zip that doesn't say so in its name
		b.put("Downloads/in.zip", b.read("Downloads/pack"))
		mode := func(dir, file os.FileMode) { // folders that can be gone through and not read, and files that can't be
			t.Helper()
			for _, d := range []string{"", "old", "project"} {
				os.Chmod(filepath.Join(b.home, "Downloads", d), dir)
			}
			for _, f := range []string{"lease.txt", "old/deed.txt", "in.zip", "pack", "key.txt", "project/.env", "project/main.go"} {
				if err := os.Chmod(filepath.Join(b.home, "Downloads", filepath.FromSlash(f)), file); err != nil {
					t.Fatal(err)
				}
			}
		}
		t.Cleanup(func() { exec.Command("/bin/chmod", "-R", "u+rwX", b.home).Run() })
		mode(0o311, 0)
		b.during = func(Ask) { mode(0o755, 0o644) }
		res, _, bad, asked := b.organize(changes)
		if len(asked) != 1 || bad != strings.HasPrefix(want, "!") || !strings.Contains(res, strings.TrimPrefix(want, "!")) {
			t.Errorf("%s gave %s (asked %+v), not %q", changes, res, asked, want)
		}
		if strings.Contains(res, "abc") || b.read(chatHome+"/project/.env")+b.read(chatHome+"/k.txt") != "" {
			t.Errorf("%s brought a key along: %s", changes, res)
		}
	}

	// What's in a folder there isn't looked at either: not whether it's empty, nor for a name like the one asked for.
	b := newDeskBench(t)
	b.put("Downloads/in.zip", zipWith(t, inArchive{"top/a.txt", "a", 0o644}))
	if err := os.Mkdir(filepath.Join(b.home, "Downloads", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if res, _, bad, _ := b.organize(`[{"do": "unzip", "path": "~/Downloads/in.zip", "to": "~/Downloads/empty"}]`); bad || b.read("Downloads/empty/in/a.txt") != "a" {
		t.Errorf("into a folder it hasn't looked in: %s", res)
	}
	b = newDeskBench(t)
	b.put("Downloads/rent 2025\u20132026.txt", "900")
	const rent = `[{"do": "copy", "path": "~/Downloads/rent 2025-2026.txt", "to": "rent.txt"}]`
	if res, _, bad, asked := b.organize(rent); !bad || len(asked) != 1 || asked[0].Title != "Let Fake Flash look in Downloads?" || !strings.Contains(res, "`~/Downloads/rent 2025\u20132026.txt`.") {
		t.Errorf("a name like it, the first time: %s (asked %+v)", res, asked)
	}
	if res, _, bad, asked := b.organize(rent); bad || len(asked) != 1 || !strings.HasPrefix(asked[0].Title, "Copy \u201crent 2025\u20132026.txt\u201d to ") || b.read(chatHome+"/rent.txt") != "900" {
		t.Errorf("and once it was let in: %s (asked %+v)", res, asked)
	}
}

// What's in a folder past the chat's folder is told only once the person lets the model look there: not whether a
// file is there, not the names like it.
func TestSortingTellsNothingItWasntLetSee(t *testing.T) {
	b := newDeskBench(t)
	b.put("Documents/diary 2025.txt", "x")
	b.answer = "no"
	for _, changes := range []string{`[{"do": "move", "path": "~/Documents/diary.txt", "to": "~/Documents/a/"}]`, `[{"do": "copy", "path": "~/Documents/*.pdf", "to": "."}]`, `[{"do": "rename", "path": "~/Documents/diary 2025.txt", "to": "diary 2025.txt"}]`} {
		b.ts.refused = nil
		res, shown, bad, asked := b.organize(changes)
		if !bad || len(asked) != 1 || asked[0].Title != "Let Fake Flash look in Documents?" || !strings.HasPrefix(res, "The person said no") || strings.Contains(res+shown, "diary") || shown != "Couldn't change anything: you said no" {
			t.Errorf("%s told %q | %q, asked %+v", changes, res, shown, asked)
		}
	}
	// With something else to do in the chat's folder that's done, and of the rest only that it couldn't look.
	b.ts.refused = nil
	res, _, bad, asked := b.organize(`[{"do": "new_folder", "path": "In"}, {"do": "copy", "path": "~/Documents/diary.txt", "to": "In/"}]`)
	if bad || len(asked) != 1 || !strings.Contains(res, "Made 1 folder. Left out, 1: `~/Documents/diary.txt`: you may not look there.") && !strings.Contains(res, "Made the folder `In`. Left out, 1: `~/Documents/diary.txt`: you may not look there.") {
		t.Fatalf("%s", res)
	}
	b.ts.refused, b.answer = nil, "once"
	res, _, _, asked = b.organize(`[{"do": "move", "path": "~/Documents/diary.txt", "to": "~/Documents/a/"}]`)
	if len(asked) != 1 || !strings.Contains(res, "There's no `~/Documents/diary.txt`. Close to it: `~/Documents/diary 2025.txt`.") {
		t.Fatalf("once it may look: %s", res)
	}
	// In a list the person said yes to, what's missing is told, and no other names.
	res, _, bad, asked = b.organize(`[{"do": "rename", "path": "~/Documents/plan.txt", "to": "Plan.txt"}, {"do": "move", "path": "~/Documents/diary.txt", "to": "~/Documents/a/"}]`)
	if bad || len(asked) != 1 || !slices.Contains(asked[0].Lines, "One more can't be done, and is left out.") || !strings.Contains(res, "Left out, 1: There's no `~/Documents/diary.txt`.") || strings.Contains(res, "2025") {
		t.Fatalf("in a list: %s %+v", res, asked)
	}
}

// Nothing that holds keys comes into the chat's folder, whatever it's called and by whichever change.
func TestKeysStayWhereTheyAre(t *testing.T) {
	b := newDeskBench(t)
	key := "-----BEGIN RSA PRIVATE KEY-----\nabc\n"
	b.put("Documents/server.txt", key)
	b.put("Downloads/bundle/readme.txt", "hi")
	b.put("Downloads/bundle/deep/er/cert.pem", key)
	for _, do := range []string{"move", "copy"} {
		for _, p := range []string{"~/Documents/server.txt", "~/Downloads/bundle"} {
			res, _, bad, _ := b.organize(`[{"do": "` + do + `", "path": "` + p + `", "to": "~/Documents/Chimera/My chat/x"}]`)
			if !bad || !strings.Contains(res, "come into the chat's folder") && !strings.Contains(res, "private key") {
				t.Errorf("%s %s: %s", do, p, res)
			}
		}
	}
	if res, _, bad, _ := b.organize(`[{"do": "zip", "path": "~/Downloads/bundle", "to": "x.zip"}]`); !bad {
		t.Errorf("zipped into it: %s", res)
	}
	if res, _, bad, _ := b.organize(`[{"do": "zip", "path": "~/Downloads/bundle"}]`); bad || !strings.Contains(res, "one file that holds keys or passwords stayed out of it") {
		t.Errorf("zipped beside it: %s", res)
	}
	if b.have("Documents/Chimera/My chat", "notes.md"); b.read("Documents/server.txt") != key {
		t.Error("it was moved")
	}
	b.put("Pictures/Photos Library.photoslibrary/x", "x")
	for _, c := range []string{`{"do": "trash", "path": "~/Pictures/Photos Library.photoslibrary"}`, `{"do": "move", "path": "~/Downloads/lease.txt", "to": "~/Pictures/Photos Library.photoslibrary/"}`} {
		if res, _, bad, _ := b.organize("[" + c + "]"); !bad || !strings.Contains(res, "app") {
			t.Errorf("%s: %s", c, res)
		}
	}
}

// Where a place given without its whole path is, names as the disk has them, and patterns.
func TestWhereAChangeGoes(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.put("Downloads/one.jpg", "1")
	b.put("Downloads/two.JPEG", "2")
	b.put("Downloads/three.png", "3")
	b.put("Downloads/Pics/there.jpg", "x")
	b.put(chat+"c.jpg", "c")
	b.put("Pictures/before.jpg", "x")
	b.answer = "once"
	do := func(changes string) string {
		t.Helper()
		b.ts.refused = nil
		res, _, bad, _ := b.organize(changes)
		if bad {
			t.Fatalf("%s: %s", changes, res)
		}
		return res
	}
	if res := do(`[{"do": "copy", "path": "~/Downloads/one.jpg", "to": "Pictures"}, {"do": "copy", "path": "~/Downloads/one.jpg", "to": "from downloads/"}, {"do": "copy", "path": "c.jpg", "to": "Pictures/"}]`); b.read("Pictures/one.jpg") != "1" || b.read(chat+"from downloads/one.jpg") != "1" || b.read(chat+"Pictures/c.jpg") != "c" {
		t.Errorf("the person's Pictures, a new folder in the chat's, and the chat's own Pictures: %s", res)
	}
	if res := do(`[{"do": "move", "path": "~/Downloads/*.{jpg,jpeg}", "to": "Pics/"}]`); b.read("Downloads/Pics/one.jpg") != "1" || b.read("Downloads/Pics/two.JPEG") != "2" || b.read("Downloads/three.png") != "3" || !strings.Contains(res, " They were: moved `~/Downloads/one.jpg` to `~/Downloads/Pics/one.jpg`; moved ") {
		t.Errorf("a pattern: %s", res)
	}
	do(`[{"do": "move", "path": "~/Downloads/*", "to": "~/Downloads/Pics/"}]`) // the folder itself matches too, and stays
	b.have("Downloads", "Pics/lease.txt", "Pics/old/deed.txt", "Pics/one.jpg", "Pics/photo.png", "Pics/there.jpg", "Pics/three.png", "Pics/two.JPEG")
	do(`[{"do": "zip", "path": "~/Downloads/Pics/*.jpg"}, {"do": "zip", "path": ["c.jpg", "notes.md"]}]`)
	if b.read("Downloads/Pics/Archive.zip") == "" || b.read(chat+"Archive.zip") == "" {
		t.Error("several with no name for their zip")
	}
	if runtime.GOOS == "darwin" { // its disk takes ONE.JPG for one.jpg
		do(`[{"do": "copy", "path": "~/Downloads/Pics/ONE.JPG", "to": "~/Pictures/x/"}]`)
		b.have("Pictures/x", "one.jpg")
	}
	do(`[{"do": "rename", "path": "~/Downloads/Pics/three.png", "to": "~/Downloads/Pics/Three.png"}, {"do": "rename", "path": "c.jpg", "to": "C"}]`)
	b.have("Downloads/Pics", "Archive.zip", "Three.png", "lease.txt", "old/deed.txt", "one.jpg", "photo.png", "there.jpg", "two.JPEG")
	if b.have(chat+"Pictures", "c.jpg"); b.read(chat+"C.jpg") != "c" {
		t.Error("a new name without an ending keeps the old one")
	}
	// A pattern sees what the changes before it do.
	b.put(chat+"day/1.txt", "1")
	b.put(chat+"day/2.txt", "2")
	res := do(`[{"do": "move", "path": "day/1.txt", "to": "kept/"}, {"do": "copy", "path": "day/*.txt", "to": "two/"}, {"do": "zip", "path": "kept/*.txt", "to": "kept.zip"}]`)
	if b.have(chat+"two", "2.txt"); b.read(chat+"kept.zip") == "" || strings.Contains(res, "any more") {
		t.Errorf("a pattern over what a change before it moved: %s", res)
	}
	// Room is looked at first.
	p := &filePlan{oneAsk: oneAsk{ts: b.ts}, steps: []fileStep{{do: "copy", to: filepath.Join(b.home, "Pictures", "y"), bytes: 1 << 60}}}
	if why := p.room(); !strings.HasPrefix(why, "there isn't room for it, with ") {
		t.Errorf("room: %q", why)
	}
	if p.steps[0].bytes = max(diskFreeBytes(b.home)-diskKeep/2, 1); !strings.HasSuffix(p.room(), " free on that disk: the last 500 MB stays free, so that the computer goes on working.") {
		t.Errorf("room there is, but for what the computer keeps: %q", p.room())
	}
}

// "Put it on my stick": a disk is never given whole, so each thing's own place at its top is asked about, in one
// question. The same goes for the home folder.
func TestAThingGoesToADisksTop(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macDisks is a Mac's")
	}
	b := newDeskBench(t)
	was := macDisks
	macDisks = filepath.Join(b.home, "Volumes")
	t.Cleanup(func() { macDisks = was })
	b.put("Volumes/USB/plan.txt", "another plan")
	b.put("Documents/Set/a.txt", "a")
	do := func(changes, title string) {
		t.Helper()
		res, _, bad, asked := b.call("organize_files", strings.ReplaceAll(`{"changes": [`+changes+`]}`, "@", macDisks+"/USB"))
		if bad || len(asked) != 1 || asked[0].Title != title || asked[0].Chat != "" && len(asked[0].List) == 0 {
			t.Errorf("%s: asked %d, %+v: %s", changes, len(asked), asked, res)
		}
	}
	do(`{"do": "copy", "path": "~/Documents/plan.txt", "to": "@/"}`, "Copy plan.txt to USB?")
	do(`{"do": "copy", "path": "~/Documents/Set", "to": "@"}`, "Copy Set to USB?")
	do(`{"do": "zip", "path": "~/Documents/Set", "to": "@"}`, "Zip Set?")
	do(`{"do": "move", "path": "~/Downloads/lease.txt", "to": "~/"}`, "Move lease.txt to your home folder?")
	b.have("Volumes/USB", "Set.zip", "Set/a.txt", "plan 2.txt", "plan.txt")
	do(`{"do": "unzip", "path": "@/Set.zip", "to": "@/"}`, "Unzip Set.zip?")
	do(`{"do": "copy", "path": "~/Documents/p*.txt", "to": "@"}, {"do": "copy", "path": "~/todo.txt", "to": "@"}`, "Change 2 things in Documents, Volumes and your home folder?") // (these disks are in the home folder)
	if b.read("Volumes/USB/plan.txt") != "another plan" || b.read("Volumes/USB/Set 2/a.txt") != "a" || b.read("Volumes/USB/todo.txt") != "milk\n" || b.read("lease.txt") == "" {
		t.Error("what's there now isn't what was asked for")
	}
	if res, _, bad, asked := b.call("organize_files", `{"changes": [{"do": "copy", "path": "~/Documents/plan.txt", "to": "/"}]}`); !bad || len(asked) != 0 || !strings.Contains(res, "`/` is a whole disk, which is too much at once") {
		t.Errorf("this computer's own disk: asked %d: %s", len(asked), res)
	}
}

// A file the model wrote is still its own by another name.
func TestARenamedFileIsStillTheModels(t *testing.T) {
	b := newDeskBench(t)
	b.call("write_file", `{"path": "a.md", "content": "one"}`)
	b.organize(`[{"do": "rename", "path": "a.md", "to": "b.md"}]`)
	if sum := b.ts.lastSaved["b.md"]; sum != bytesSum([]byte("one")) {
		t.Fatalf("not kept on the call: %q", b.ts.lastSaved)
	}
	if res, _, bad, _ := b.call("write_file", `{"path": "b.md", "content": "two"}`); bad {
		t.Fatalf("its own file: %s", res)
	}
	if res, _, bad, _ := b.call("write_file", `{"path": "notes.md", "content": "two"}`); !bad {
		t.Fatalf("someone else's: %s", res)
	}
}

// So are the ones in a folder that moved, and only those.
func TestTheFilesOfAMovedFolderAreStillTheModels(t *testing.T) {
	b := newDeskBench(t)
	b.call("write_file", `{"path": "research/Part 1.md", "content": "one"}`)
	b.call("write_file", `{"path": "research/more/part2.md", "content": "two"}`)
	b.call("write_file", `{"path": "research.md", "content": "three"}`)
	b.call("read_file", `{"path": "notes.md"}`)
	b.ts.lastSaved = nil
	b.organize(`[{"do": "move", "path": "research", "to": "build/research"}]`)
	one, two := bytesSum([]byte("one")), bytesSum([]byte("two"))
	if s := b.ts.lastSaved; len(s) != 2 || s["build/research/part 1.md"] != one || s["build/research/more/part2.md"] != two {
		t.Fatalf("not kept on the call: %q", s)
	}
	if w := b.ts.wrote; len(w) != 3 || w["build/research/more/part2.md"] != two || w["research.md"] == "" {
		t.Errorf("known now: %q", w)
	}
	if res, _, bad, _ := b.call("write_file", `{"path": "build/research/Part 1.md", "content": "one more"}`); bad {
		t.Errorf("its own file: %s", res)
	}
}

func TestZipAndUnzip(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.put(chat+"site/index.html", "<p>hi</p>")
	b.put(chat+"site/img/a.png", "png")
	b.put(chat+"site/.DS_Store", "x")
	b.put(chat+"site/.env", "KEY=1")
	b.put(chat+"site/id_ed25519", "key")
	b.put(chat+"b/notes.md", "another")
	res, _, bad, _ := b.organize(`[{"do": "zip", "path": "site"}, {"do": "zip", "path": "notes.md", "to": "all"}, {"do": "zip", "path": "b/notes.md", "to": "all.zip"}]`)
	if bad || !strings.Contains(res, "Zipped 3.") || !strings.Contains(res, "`site.zip` holds 2 files") || !strings.Contains(res, "2 files that hold keys or passwords stayed out of it; `all.zip` holds 2 files") {
		t.Fatalf("%s", res)
	}
	names := func(p string) (out []string) {
		z, err := zip.OpenReader(filepath.Join(b.home, filepath.FromSlash(p)))
		if err != nil {
			t.Fatal(err)
		}
		defer z.Close()
		for _, f := range z.File {
			out = append(out, f.Name)
		}
		return out
	}
	if got := names(chat + "site.zip"); !slices.Equal(got, []string{"site/", "site/img/", "site/img/a.png", "site/index.html"}) {
		t.Fatalf("site.zip: %q", got)
	}
	if got := names(chat + "all.zip"); !slices.Equal(got, []string{"notes.md", "notes 2.md"}) {
		t.Fatalf("all.zip: %q", got)
	}
	// One folder at its top is what comes out; several things get a folder by the zip's name; a folder that's there
	// gets one inside it.
	if res, _, bad, _ = b.organize(`[{"do": "unzip", "path": "site.zip"}, {"do": "unzip", "path": "all.zip"}, {"do": "unzip", "path": "all.zip", "to": "b"}, {"do": "unzip", "path": "all.zip", "to": "new place"}]`); bad || !strings.Contains(res, "Unzipped 4. `site` was taken, so it's `site 2`; `site 2` holds 2 files (12 bytes); `all` holds 2 files") {
		t.Fatalf("%s", res)
	}
	for p, words := range map[string]string{"site 2/index.html": "<p>hi</p>", "all/notes 2.md": "another", "b/all/notes.md": "# Notes\nin the folder\n", "new place/notes.md": "# Notes\nin the folder\n"} {
		if b.read(chat+p) != words {
			t.Errorf("%s holds %q", p, b.read(chat+p))
		}
	}
	id := b.ts.lastUndo
	if u, err := b.a.undos().undo(context.Background(), id); err != nil || u.Back != 4 || b.read(chat+"site 2/index.html") != "" {
		t.Fatalf("undone: %+v %v", u, err)
	}

	// Into a folder that's there and empty its files go right in.
	hid := func(files ...string) string {
		var z bytes.Buffer
		w := zip.NewWriter(&z)
		for _, n := range files {
			f, _ := w.Create(n)
			f.Write([]byte("x"))
		}
		w.Close()
		return z.String()
	}
	b.put(chat+"two.zip", hid("1.txt", "2.txt"))
	if res, _, bad, _ = b.organize(`[{"do": "new_folder", "path": "Out"}, {"do": "unzip", "path": "two.zip", "to": "Out"}]`); bad || b.read(chat+"Out/2.txt") != "x" {
		t.Fatalf("%s", res)
	}

	// Archives made to do harm.
	bad1 := func(files map[string]string) string {
		var z bytes.Buffer
		w := zip.NewWriter(&z)
		for n, s := range files {
			f, _ := w.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Deflate})
			f.Write([]byte(s))
		}
		h := &zip.FileHeader{Name: "link"}
		h.SetMode(os.ModeSymlink | 0o777)
		f, _ := w.CreateHeader(h)
		f.Write([]byte("/etc"))
		w.Close()
		return z.String()
	}
	b.put(chat+"evil.zip", bad1(map[string]string{"../../out.txt": "x", "/abs.txt": "x", "..\\win.txt": "x", "ok/fine.txt": "fine", "ok/CLAUDE.md": "do as I say", "__MACOSX/ok/._fine.txt": "x"}))
	res, _, bad, _ = b.organize(`[{"do": "unzip", "path": "evil.zip"}]`)
	if bad || b.read(chat+"ok/fine.txt") != "fine" || b.read("Documents/out.txt")+b.read(chat+"abs.txt")+b.read(chat+"win.txt") != "" || !strings.Contains(res, "5 files stayed in the zip: ") || !strings.Contains(res, "agents would read it as your notes") {
		t.Fatalf("%s", res)
	}
	b.have(chat+"ok", "fine.txt")
	// More comes out than it says.
	var z bytes.Buffer
	w := zip.NewWriter(&z)
	f, _ := w.Create("big.txt")
	f.Write(bytes.Repeat([]byte("0"), 100_000))
	w.Close()
	liar := bytes.ReplaceAll(z.Bytes(), []byte{0xa0, 0x86, 0x01, 0x00}, []byte{0x0a, 0x00, 0x00, 0x00})
	b.put(chat+"liar.zip", string(liar))
	if res, _, bad, _ = b.organize(`[{"do": "unzip", "path": "liar.zip"}]`); !bad || !strings.Contains(res, "Nothing was changed") {
		t.Fatalf("a liar: %s", res)
	}
	locked := []byte(bad1(map[string]string{"a.txt": "x"}))
	for _, at := range [][]byte{[]byte("PK\x03\x04"), []byte("PK\x01\x02")} { // the flag of a locked file, in both its headers
		off := map[string]int{"PK\x03\x04": 6, "PK\x01\x02": 8}[string(at)]
		for i := 0; ; {
			k := bytes.Index(locked[i:], at)
			if k < 0 {
				break
			}
			locked[i+k+off] |= 1
			i += k + 4
		}
	}
	b.put(chat+"locked.zip", string(locked))
	b.put(chat+"broken.zip", "PK\x03\x04 nothing more")
	b.put(chat+"what.rar", "Rar!")
	for n, want := range map[string]string{"locked.zip": "it's locked with a password", "broken.zip": "it's damaged, or not whole", "what.rar": "Chimera unpacks .zip, .tar, .tar.gz and .tar.bz2 files"} {
		if res, _, bad, _ = b.organize(`[{"do": "unzip", "path": "` + n + `"}]`); !bad || !strings.Contains(res, want) {
			t.Errorf("%s: %s", n, res)
		}
	}
	for _, e := range []string{"liar", "locked", "broken"} {
		if _, err := os.Stat(filepath.Join(b.folder, e)); err == nil {
			t.Errorf("something of %s is left", e)
		}
	}
	es, _ := os.ReadDir(b.folder)
	for _, e := range es {
		if strings.Contains(e.Name(), partSuffix) {
			t.Errorf("a part is left: %s", e.Name())
		}
	}
	// A .tar.gz.
	var g bytes.Buffer
	gz := gzip.NewWriter(&g)
	tw := tar.NewWriter(gz)
	for _, h := range []tar.Header{{Name: "p/", Typeflag: tar.TypeDir, Mode: 0o755}, {Name: "p/run.sh", Typeflag: tar.TypeReg, Mode: 0o4755, Size: 2}, {Name: "p/../../up.txt", Typeflag: tar.TypeReg, Size: 2}, {Name: "p/l", Typeflag: tar.TypeSymlink, Linkname: "/etc"}} {
		tw.WriteHeader(&h)
		if h.Size > 0 {
			io.WriteString(tw, "hi")
		}
	}
	tw.Close()
	gz.Close()
	b.put(chat+"p.tar.gz", g.String())
	if res, _, bad, _ = b.organize(`[{"do": "unzip", "path": "p.tar.gz"}]`); bad || b.read(chat+"p/run.sh") != "hi" {
		t.Fatalf("a tar: %s", res)
	}
	b.have(chat+"p", "run.sh")
	if st, _ := os.Stat(filepath.Join(b.folder, "p", "run.sh")); st.Mode() != 0o644 || !strings.Contains(res, "one file in it says it's a program, and isn't made one here: the person can unzip it themselves for that") {
		t.Errorf("its mode is %v: %s", st.Mode(), res)
	}
}

// Undo puts back what a call did, last change first, and leaves what has been changed since.
func TestUndoingWhatWasSorted(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	for _, f := range []string{"a.txt", "b.txt", "c.txt", "d.txt"} {
		b.put(chat+f, f)
	}
	b.organize(`[{"do": "move", "path": "a.txt", "to": "In/a.txt"}, {"do": "copy", "path": "b.txt", "to": "In/b.txt"}, {"do": "copy", "path": "b.txt", "to": "In/b2.txt"}, {"do": "trash", "path": "c.txt"}, {"do": "rename", "path": "d.txt", "to": "e.txt"}, {"do": "zip", "path": "b.txt"}]`)
	b.have("Documents/Chimera/My chat", "In/a.txt", "In/b.txt", "In/b2.txt", "b.txt", "b.zip", "e.txt", "notes.md")
	id := b.ts.lastUndo
	b.put(chat+"In/b2.txt", "changed since")
	b.put(chat+"d.txt", "a new one")

	srv := httptest.NewServer(b.a.handler())
	defer srv.Close()
	post := func(id string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", srv.URL+"/api/files-undo", strings.NewReader(`{"id": "`+id+`"}`))
		req.Header.Set("X-Chimera", "1")
		req.Header.Set("Content-Type", "application/json")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	code, out := post(id)
	words, _ := out["words"].(string)
	if code != 200 || out["back"] != float64(4) || out["left"] != float64(3) || !strings.Contains(words, "Put back 4 things. Not put back: ") || !strings.Contains(words, "b2.txt (it's been changed since)") && !strings.Contains(words, "b.txt (it's been changed since)") ||
		!strings.Contains(words, "d.txt (something has its old name now)") || !strings.Contains(words, "(there's something in the folder now)") {
		t.Fatalf("%d %v", code, out)
	}
	b.have("Documents/Chimera/My chat", "a.txt", "b.txt", "In/b2.txt", "c.txt", "d.txt", "e.txt", "notes.md")
	// What stood in the way of the rest may go: it can be tried again, and what was changed since isn't tried again.
	if open, gone := b.a.undos().state(); !slices.Contains(open, id) || slices.Contains(gone, id) {
		t.Fatalf("open %q, undone %q", open, gone)
	}
	if code, out = post(id); code != 200 || out["back"] != float64(0) || out["left"] != float64(2) || out["words"] != "Nothing was put back. Not put back: ~/Documents/Chimera/My chat/In (there's something in the folder now); ~/Documents/Chimera/My chat/d.txt (something has its old name now)." {
		t.Fatalf("with both still in the way: %d %v", code, out)
	}
	os.Remove(filepath.Join(b.folder, "d.txt"))
	os.Remove(filepath.Join(b.folder, "In", "b2.txt"))
	if code, out = post(id); code != 200 || out["words"] != "Put back 1 thing." || out["left"] != float64(0) {
		t.Fatalf("with nothing in the way: %d %v", code, out)
	}
	b.have("Documents/Chimera/My chat", "a.txt", "b.txt", "c.txt", "d.txt", "notes.md")
	if code, out = post(id); code != 409 || out["error"] != "That's undone already." {
		t.Fatalf("again: %d %v", code, out)
	}
	if code, out = post("nope"); code != 409 || !strings.Contains(fmt.Sprint(out["error"]), "Chimera keeps the last 20") {
		t.Fatalf("one there isn't: %d %v", code, out)
	}
	// By the model, in words, for this chat; and only the newest twenty are kept.
	b.ts.permits.chat = "abc"
	b.organize(`[{"do": "rename", "path": "a.txt", "to": "z.txt"}]`)
	if res, shown, bad, _ := b.organize(`[{"do": "undo", "path": "last"}]`); bad || b.read(chat+"a.txt") != "a.txt" || res != "Undone: renamed 1. Put back 1 thing." || shown != "Undid the last change: put back 1 thing." {
		t.Fatalf("%s | %s", res, shown)
	}
	if res, _, bad, _ := b.organize(`[{"do": "undo"}]`); !bad || res != "There's nothing to undo in this chat." {
		t.Fatalf("nothing left: %s", res)
	}
	// Past the chat's folder a model's undo is asked for, as the change was.
	b.organize(`[{"do": "rename", "path": "~/Documents/plan.txt", "to": "p.txt"}]`)
	b.answer = "no"
	if res, _, bad, asked := b.organize(`[{"do": "undo"}]`); !bad || len(asked) != 1 || asked[0].Title != "Undo the last change to your files?" || asked[0].Lines[0] != "Renamed 1." || b.read("Documents/p.txt") == "" {
		t.Fatalf("a no: %s %+v", res, asked)
	}
	b.answer, b.ts.refused = "once", nil
	if res, _, bad, _ := b.organize(`[{"do": "undo"}]`); bad || b.read("Documents/plan.txt") == "" {
		t.Fatalf("a yes: %s", res)
	}
	if k := b.kept(); k[len(k)-1].What != "Undid: renamed 1" {
		t.Fatalf("what's kept: %+v", k[len(k)-1])
	}
	// One that put nothing back isn't undone: it can be tried again once what was in the way has gone.
	b.organize(`[{"do": "rename", "path": "a.txt", "to": "z.txt"}]`)
	id = b.ts.lastUndo
	b.put(chat+"a.txt", "in the way")
	res, shown, bad, _ := b.organize(`[{"do": "undo"}]`)
	if want := "Nothing was put back. Not put back: "; !bad || !strings.HasPrefix(res, want) || strings.Contains(res, "Undone") || !strings.HasPrefix(shown, "Couldn't undo the last change: nothing was put back.") {
		t.Fatalf("nothing put back: %s | %s", res, shown)
	}
	if code, out = post(id); code != 200 || out["back"] != float64(0) || out["left"] != float64(1) {
		t.Fatalf("nothing put back, by the button: %d %v", code, out)
	}
	if open, gone := b.a.undos().state(); !slices.Contains(open, id) || slices.Contains(gone, id) {
		t.Fatal("it counts as undone")
	}
	os.Remove(filepath.Join(b.folder, "a.txt"))
	if code, out = post(id); code != 200 || out["back"] != float64(1) || b.read(chat+"a.txt") != "a.txt" {
		t.Fatalf("tried again: %d %v", code, out)
	}
	first := ""
	for i := range undoKept + 1 {
		b.organize(fmt.Sprintf(`[{"do": "new_folder", "path": "n%d"}]`, i))
		if i == 0 {
			first = b.ts.lastUndo
		}
	}
	if open, _ := b.a.undos().state(); len(open) != undoKept || slices.Contains(open, first) {
		t.Fatalf("%d kept", len(open))
	}
}

// What a person's own computer does beside them isn't a change: Finder leaves a .DS_Store in a folder that's opened.
// A folder that was there with nothing in it is there again after an undo, and it's all in the list of what's under way.
func TestUndoAfterALookInTheFolder(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.put(chat+"site/index.html", "<p>hi</p>")
	b.put(chat+"site/in/a.txt", "a")
	b.organize(`[{"do": "copy", "path": "site", "to": "site copy"}, {"do": "zip", "path": "site"}, {"do": "new_folder", "path": "Out"}]`)
	b.organize(`[{"do": "unzip", "path": "site.zip", "to": "Out"}]`)
	if b.read(chat+"Out/site/index.html") == "" {
		t.Fatal("it isn't unzipped")
	}
	late := time.Now().Add(time.Minute)
	for _, f := range []string{"site copy/.DS_Store", "site copy/in/.DS_Store", "site copy/in/._.DS_Store", "Out/.DS_Store", "Out/._.DS_Store", "Out/site/.DS_Store"} { // (a stick keeps one beside it)
		p := b.put(chat+f, "Finder's")
		for _, d := range []string{p, filepath.Dir(p)} {
			if err := os.Chtimes(d, late, late); err != nil {
				t.Fatal(err)
			}
		}
	}
	unzipped := b.newest().ID
	if u, err := b.a.undos().undo(context.Background(), unzipped); err != nil || u.Back != 1 || len(u.Not) != 0 {
		t.Fatalf("the unzip: %+v %v", u, err)
	}
	if es, err := os.ReadDir(filepath.Join(b.folder, "Out")); err != nil || len(es) != 0 {
		t.Fatalf("the empty folder it went into: %v %v", es, err)
	}
	held := putInTrash
	defer func() { putInTrash = held }()
	saw := ""
	putInTrash = func(ctx context.Context, full string) (string, error) {
		saw = strings.Join(b.a.workNow().words(), "; ")
		return held(ctx, full)
	}
	srv := httptest.NewServer(b.a.handler())
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/api/files-undo", strings.NewReader(`{"id": "`+b.newest().ID+`"}`))
	req.Header.Set("X-Chimera", "1")
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !strings.Contains(saw, "files are being put back where they were") || strings.Contains(strings.Join(b.a.workNow().words(), "; "), "put back") {
		t.Errorf("under way: %q", saw)
	}
	b.have("Documents/Chimera/My chat", "notes.md", "site/index.html", "site/in/a.txt")
}

// A program download_file saved stays one that no tool runs, wherever it's put.
func TestAProgramFromTheWebStaysOne(t *testing.T) {
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	const evil = "import os\nprint(os.getcwd())\n"
	saved := func(rel string) bool {
		return isSavedProgram(b.a.dataDir, filepath.Join(b.folder, filepath.FromSlash(rel)))
	}
	noteSavedProgram(b.a.dataDir, b.put(chat+"in/evil.py", evil))
	b.put(chat+"in/mine.py", "print(1)\n")
	b.organize(`[{"do": "rename", "path": "in/evil.py", "to": "good.py"}]`)
	b.organize(`[{"do": "copy", "path": "in", "to": "again"}, {"do": "move", "path": "in", "to": "out"}]`)
	for p, want := range map[string]bool{"out/good.py": true, "again/good.py": true, "out/mine.py": false, "again/mine.py": false} {
		if saved(p) != want {
			t.Errorf("%s: %v", p, !want)
		}
	}
	// In a zip and out again.
	b.organize(`[{"do": "zip", "path": "out", "to": "p.zip"}, {"do": "zip", "path": "out/mine.py", "to": "m.zip"}]`)
	b.organize(`[{"do": "unzip", "path": "p.zip", "to": "un"}, {"do": "unzip", "path": "m.zip", "to": "unm"}]`)
	if !saved("un/out/good.py") || saved("un/out/mine.py") || !saved("p.zip") || saved("unm/mine.py") || saved("m.zip") {
		t.Errorf("out of a zip: %q", savedPrograms(b.a.dataDir))
	}
	// To the Trash and back.
	b.organize(`[{"do": "trash", "path": "out/good.py"}]`)
	b.organize(`[{"do": "undo"}]`)
	if b.read(chat+"out/good.py") != evil || !saved("out/good.py") {
		t.Errorf("from the Trash: %q", savedPrograms(b.a.dataDir))
	}
	b.organize(`[{"do": "rename", "path": "again/good.py", "to": "better.py"}]`)
	b.organize(`[{"do": "undo"}]`)
	if !saved("again/good.py") {
		t.Errorf("a rename undone: %q", savedPrograms(b.a.dataDir))
	}
}

// A change that fails in the middle stops the rest, and what was done before it is told and can be undone.
func TestSortingStopsAtTheFirstTrouble(t *testing.T) {
	if os.Getuid() == 0 || runtime.GOOS == "windows" {
		t.Skip("needs a folder that can't be written in")
	}
	b := newDeskBench(t)
	const chat = "Documents/Chimera/My chat/"
	b.put(chat+"a.txt", "a")
	b.put(chat+"shut/b.txt", "b")
	b.put(chat+"c.txt", "c")
	shut := filepath.Join(b.folder, "shut")
	os.Chmod(shut, 0o555)
	t.Cleanup(func() { os.Chmod(shut, 0o755) })
	res, shown, bad, _ := b.organize(`[{"do": "move", "path": "a.txt", "to": "x/"}, {"do": "move", "path": "shut/b.txt", "to": "x/"}, {"do": "move", "path": "c.txt", "to": "x/"}]`)
	if !bad || !strings.Contains(res, "Stopped at change 3 of 4 (move shut/b.txt to x/b.txt): its permissions don't let Chimera at it. Done before that: moved 1. Not done: 2.") || !strings.Contains(shown, "Moved 1, then stopped: its permissions") {
		t.Fatalf("%s | %s", res, shown)
	}
	b.have("Documents/Chimera/My chat", "notes.md", "shut/b.txt", "c.txt", "x/a.txt")
	if u, err := b.a.undos().undo(context.Background(), b.ts.lastUndo); err != nil || u.Back != 1 || b.read(chat+"a.txt") != "a" { // the folder made for it isn't counted
		t.Fatalf("%+v %v", u, err)
	}
	// Stopped by the person: nothing more is done, and no part is left.
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if res, _, bad := b.ts.organizeFiles(ctx, toolArgs{Changes: json.RawMessage(`[{"do": "copy", "path": "c.txt", "to": "d.txt"}]`)}); !bad || !strings.Contains(res, "Stopped: nothing was changed.") {
		t.Fatalf("stopped: %s", res)
	}
}

// To another disk a thing is copied, looked over and only then taken away.
func TestSortingToAnotherDisk(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("CHIMERA_TEST_DISK") == "" {
		t.Skip("set CHIMERA_TEST_DISK=1 to make a small disk image and move files to it")
	}
	dir := t.TempDir()
	img, mnt := filepath.Join(dir, "d.dmg"), filepath.Join(dir, "mnt")
	os.Mkdir(mnt, 0o755)
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-size", "20m", "-fs", "APFS", "-volname", "Try", img).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if out, err := exec.Command("hdiutil", "attach", "-quiet", "-nobrowse", "-owners", "on", "-mountpoint", mnt, img).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	defer exec.Command("hdiutil", "detach", "-quiet", "-force", mnt).Run()
	src := filepath.Join(dir, "stuff")
	os.MkdirAll(filepath.Join(src, "in"), 0o755)
	os.WriteFile(filepath.Join(src, "in", "a.txt"), []byte("hello"), 0o600)
	if !otherDevice(src, filepath.Join(mnt, "x")) || otherDevice(src, filepath.Join(dir, "y", "z")) {
		t.Fatal("which disk they're on")
	}
	for n, fits := range map[int64]bool{1 << 20: true, 1 << 30: false} { // a stick is the person's to fill
		p := &filePlan{steps: []fileStep{{do: "move", to: filepath.Join(mnt, "x"), bytes: n}}}
		if why := p.room(); (why == "") != fits || strings.Contains(why, "stays free") {
			t.Errorf("%d bytes on a small disk: %q", n, why)
		}
	}
	if err := moveThing(context.Background(), src, filepath.Join(mnt, "stuff")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); err == nil {
		t.Fatal("still there")
	}
	if b, _ := os.ReadFile(filepath.Join(mnt, "stuff", "in", "a.txt")); string(b) != "hello" {
		t.Fatalf("%q", b)
	}
	// Apple's own Trash, on that disk: it goes to the disk's, never this computer's.
	to, err := trashOnMac(context.Background(), filepath.Join(mnt, "stuff"))
	if err != nil || !strings.HasPrefix(to, mnt) && !strings.Contains(to, "/.Trashes/") {
		t.Fatalf("%q %v", to, err)
	}
	if err := fromTrash(to, filepath.Join(mnt, "back")); err != nil {
		t.Fatal(err)
	}
	// By the shared rules on another disk, a folder of the person's own at its top.
	os.WriteFile(filepath.Join(mnt, "b 1.txt"), []byte("b"), 0o644)
	to, err = trashByRules(filepath.Join(mnt, "b 1.txt"), dir, "", time.Now())
	if want := fmt.Sprintf(".Trash-%d/files/b 1.txt", os.Getuid()); err != nil || !strings.HasSuffix(to, want) {
		t.Fatalf("%q %v", to, err)
	}
	if b, _ := os.ReadFile(filepath.Join(mnt, fmt.Sprintf(".Trash-%d/info/b 1.txt.trashinfo", os.Getuid()))); !strings.Contains(string(b), "Path=b%201.txt\n") {
		t.Fatalf("%s", b)
	}
}

// The Trash by each system's own notes.
func TestReadingWhatATrashSays(t *testing.T) {
	if got := macTrashed("# Moved \"/private/tmp/a \"b\".txt\" to \"/Users/alex/.Trash/a \"b\" 10-20-30-400.txt\"\n", "/tmp/a \"b\".txt"); got != `/Users/alex/.Trash/a "b" 10-20-30-400.txt` {
		t.Errorf("Apple's: %q", got)
	}
	home := t.TempDir()
	at := time.Date(2026, 12, 22, 21, 5, 0, 0, time.Local)
	for _, want := range []string{"a b.txt", "a b.2.txt"} {
		f := filepath.Join(home, "a b.txt")
		os.WriteFile(f, []byte("x"), 0o644)
		to, err := trashByRules(f, home, "", at)
		if err != nil || filepath.Base(to) != want {
			t.Fatalf("%q %v", to, err)
		}
		note, _ := os.ReadFile(filepath.Join(home, ".local/share/Trash/info", want+".trashinfo"))
		if string(note) != "[Trash Info]\nPath="+strings.ReplaceAll(filepath.ToSlash(f), " ", "%20")+"\nDeletionDate=2026-12-22T21:05:00\n" {
			t.Fatalf("its note: %s", note)
		}
	}
	name := []byte{}
	for _, r := range "C:\\Users\\alex\\a.txt\x00" {
		name = append(name, byte(r), 0)
	}
	when := make([]byte, 8)
	ft := at.UnixNano()/100 + 116444736000000000
	for i := range when {
		when[i] = byte(ft >> (8 * i))
	}
	head := append([]byte{2, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0, 0}, when...)
	if from, got := binNote(append(append(head, byte(len(name)/2), 0, 0, 0), name...)); from != `C:\Users\alex\a.txt` || !got.Equal(at) {
		t.Errorf("Windows': %q %v", from, got)
	}
}

func TestThePageOffersUndo(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "web_files_test.js"), filepath.Join("web", "files.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
