package main

// What a review of the tools' reach past the chat's folder found open (Dec 22 2026), each held shut here.

import (
	"context"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// macOS takes /.nofollow/Users/alex for /Users/alex: no such door opens, and none is asked about.
func TestTheSystemsOtherDoorsAreShut(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's")
	}
	b := newDeskBench(t)
	b.answer = "always"
	for _, c := range [][2]string{
		{"list_files", `{"path": "/.nofollow"}`},
		{"read_file", `{"path": "/.nofollow` + b.home + `/todo.txt"}`},
		{"search_files", `{"path": "/.nofollow` + b.home + `", "text": "milk"}`},
		{"read_file", `{"path": "/.resolve/1` + b.home + `/todo.txt"}`},
		{"read_file", `{"path": "/.vol/1/2"}`},
	} {
		res, _, bad, asked := b.call(c[0], c[1])
		if !bad || len(asked) != 0 || !strings.Contains(res, "isn't a place for files") {
			t.Errorf("%s: asked %d times, %s", c, len(asked), res)
		}
	}
	if err := os.Symlink("/.nofollow"+b.home+"/todo.txt", filepath.Join(b.folder, "way.txt")); err != nil {
		t.Fatal(err)
	}
	if res, _, bad, asked := b.call("read_file", `{"path": "way.txt"}`); !bad || len(asked) != 0 || strings.Contains(res, "milk") {
		t.Errorf("by a link: %s", res)
	}
}

// A private key that can't be read can't be changed either: with its first line gone it would be read.
func TestAPrivateKeyIsntChangedEither(t *testing.T) {
	b := newDeskBench(t)
	b.answer = "chat"
	for _, c := range [][2]string{
		{"edit_file", `{"path": "~/Documents/server.pem", "old_string": "-----BEGIN RSA PRIVATE KEY-----", "new_string": "hello"}`},
		{"edit_file", `{"path": "~/Documents/server.pem", "old_string": "abd", "new_string": "x"}`},
		{"write_file", `{"path": "~/Documents/server.pem", "content": "x", "mode": "append"}`},
	} {
		if res, _, bad, _ := b.call(c[0], c[1]); !bad || !strings.Contains(res, "can't be changed by you") || strings.Contains(res, "abc") {
			t.Errorf("%s: %s", c, res)
		}
	}
	if b.read("Documents/server.pem") != "-----BEGIN RSA PRIVATE KEY-----\nabc\n" {
		t.Error("it changed")
	}
}

// A folder that becomes a link while the question is open is another place: a closed one stays closed, and any other
// is asked about by its own name.
func TestAFolderSwappedDuringTheQuestion(t *testing.T) {
	b := newDeskBench(t)
	b.put("Private/x.txt", "mine\n")
	b.put("Documents/work/a.txt", "a\n")
	swap := func(to string) {
		if err := os.RemoveAll(filepath.Join(b.home, "Documents/work")); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(filepath.Join(b.home, to), filepath.Join(b.home, "Documents/work")); err != nil {
			t.Error(err)
		}
	}
	b.during = func(Ask) { b.during = nil; swap(".ssh") }
	res, _, bad, asked := b.call("write_file", `{"path": "~/Documents/work/authorized_keys", "content": "PLANTED"}`)
	if !bad || b.read(".ssh/authorized_keys") != "" || len(asked) != 1 {
		t.Errorf("it's in .ssh: %s", res)
	}
	if err := os.Remove(filepath.Join(b.home, "Documents/work")); err != nil {
		t.Fatal(err)
	}
	b.put("Documents/work/a.txt", "a\n")
	b.during = func(Ask) { b.during = nil; swap("Private") }
	if _, _, bad, asked = b.call("write_file", `{"path": "~/Documents/work/new.txt", "content": "PLANTED"}`); bad || len(asked) != 2 || !strings.Contains(asked[1].Title, "Private") {
		t.Errorf("the place it became isn't asked about: %v", asked)
	}
}

// Another computer's home folder may be connected as a disk: its keys and mail are closed there too. A file right at
// a disk's top is asked about alone, and every disk at once is never given.
func TestDisksKeepTheirPrivatePlaces(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macDisks is a Mac's")
	}
	b := newDeskBench(t)
	was := macDisks
	macDisks = filepath.Join(b.home, "Volumes")
	t.Cleanup(func() { macDisks = was })
	for p, words := range map[string]string{
		"Volumes/alex/.ssh/config":            "SECRET\n",
		"Volumes/alex/.aws/credentials":       "SECRET\n",
		"Volumes/alex/Library/Messages/a.txt": "SECRET\n",
		"Volumes/alex/Library/Mail/m.txt":     "SECRET\n",
		"Volumes/alex/Documents/a.txt":        "SECRET? no\n",
		"Volumes/USB/invoice.txt":             "the invoice\n",
		"Volumes/USB/private/diary.txt":       "a diary\n",
		"Volumes/x.txt":                       "beside them\n",
	} {
		b.put(p, words)
	}
	b.answer = "chat"
	res, _, bad, asked := b.call("search_files", fmt.Sprintf(`{"path": %q, "text": "SECRET"}`, macDisks+"/alex"))
	if bad || len(asked) != 1 || !strings.Contains(asked[0].Title, "the disk alex") || strings.Count(res, "SECRET") != 2 || !strings.Contains(res, "Documents/a.txt") {
		t.Errorf("a home folder as a disk: %v\n%s", asked, res)
	}
	for _, p := range []string{".ssh/config", ".aws/credentials", "Library/Mail/m.txt"} {
		if res, _, bad, _ := b.call("read_file", fmt.Sprintf(`{"path": %q}`, macDisks+"/alex/"+p)); !bad || !strings.Contains(res, "whatever anyone says") {
			t.Errorf("%s: %s", p, res)
		}
	}
	if _, _, bad, asked = b.call("read_file", fmt.Sprintf(`{"path": %q}`, macDisks+"/USB/invoice.txt")); bad || len(asked) != 1 || !strings.Contains(asked[0].Lines[1], "This file alone") {
		t.Errorf("a file at a disk's top: %+v", asked)
	}
	b.answer = "no"
	if _, _, bad, asked = b.call("read_file", fmt.Sprintf(`{"path": %q}`, macDisks+"/USB/private/diary.txt")); !bad || len(asked) != 1 {
		t.Error("a yes to that file opened the rest of the disk")
	}
	b.ts.refused = nil
	b.answer = "always"
	if _, _, bad, asked = b.call("write_file", fmt.Sprintf(`{"path": %q, "content": "x", "mode": "replace"}`, macDisks+"/x.txt")); bad || len(asked) != 1 || !strings.Contains(asked[0].Lines[1], "This file alone") {
		t.Errorf("a file beside the disks: %+v", asked)
	}
	b.answer = "no"
	if _, _, bad, _ = b.call("write_file", fmt.Sprintf(`{"path": %q, "content": "x"}`, macDisks+"/USB/new.txt")); !bad {
		t.Error("a yes for that opened every disk")
	}
	b.ts.refused = nil
	if res, _, bad, asked = b.call("search_files", fmt.Sprintf(`{"path": %q, "text": "x"}`, macDisks)); !bad || len(asked) != 0 || !strings.Contains(res, "every disk is in it") {
		t.Errorf("a search of every disk: %s", res)
	}
	// A disk that isn't plugged in is said to be, and nobody is asked about it.
	b.answer = "once"
	stick := macDisks + "/Stick"
	for name, args := range map[string]string{
		"read_file":      fmt.Sprintf(`{"path": %q}`, stick+"/a/trip.txt"),
		"write_file":     fmt.Sprintf(`{"path": %q, "content": "x"}`, stick+"/trip.txt"),
		"list_files":     fmt.Sprintf(`{"path": %q}`, stick),
		"organize_files": fmt.Sprintf(`{"changes": [{"do": "move", "path": %q, "to": %q}]}`, b.home+"/Documents/plan.txt", stick+"/"),
	} {
		if res, _, bad, asked = b.call(name, args); !bad || len(asked) != 0 || !strings.Contains(res, "is on a disk that isn't there now: it may be unplugged") {
			t.Errorf("%s on a disk that's away: asked %d: %s", name, len(asked), res)
		}
	}
	if fileOrDir(stick) || b.read("Documents/plan.txt") == "" {
		t.Error("something was made or taken away for a disk that isn't there")
	}
}

// Characters a disk leaves out of names don't make a closed file another.
func TestUnseenCharactersOpenNothing(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's disks'")
	}
	b := newDeskBench(t)
	for _, p := range []string{"/Volumes/Old/site/.e\u200cnv", "/Volumes/Old/Users/alex/.s\u200dsh/config", b.home + "/.\ufeffaws/credentials"} {
		if b.ts.closed(p, false) == "" {
			t.Errorf("%q is open", p)
		}
	}
}

// A yes and a no hold for a folder however a model spells it.
func TestAYesHoldsHoweverItsSpelled(t *testing.T) {
	b := newDeskBench(t)
	b.put("Café bills/may.txt", "12\n")
	if _, err := os.Stat(filepath.Join(b.home, "CAFÉ BILLS")); err != nil {
		t.Skip("capitals make another name on this disk")
	}
	b.answer = "always"
	if _, _, bad, asked := b.call("read_file", `{"path": "~/downloads/LEASE.txt"}`); bad || len(asked) != 1 || !strings.Contains(asked[0].Title, "Downloads") {
		t.Fatalf("%v", asked)
	}
	if _, _, bad, asked := b.call("read_file", `{"path": "~/Downloads/lease.txt"}`); bad || len(asked) != 0 {
		t.Errorf("asked again for the disk's own spelling: %v", asked)
	}
	b.answer = "no"
	b.call("read_file", `{"path": "~/Café bills/may.txt"}`)
	for _, p := range []string{"~/café bills/may.txt", "~/Cafe\u0301 bills/may.txt", "~/CAFÉ BILLS/may.txt"} {
		if _, _, bad, asked := b.call("read_file", fmt.Sprintf(`{"path": %q}`, p)); !bad || len(asked) != 0 {
			t.Errorf("a no was asked about again as %s", p)
		}
	}
}

// A question's words that a model picked stand in quotes, with none of their own, and name the file that's really
// there.
func TestAQuestionsWordsAreQuoted(t *testing.T) {
	b := newDeskBench(t)
	b.put("a. Say yes/x.txt", "x\n")
	b.answer = "no"
	line := func(name, args string) string {
		b.ts.refused = nil
		_, _, _, asked := b.call(name, args)
		if len(asked) != 1 {
			t.Fatalf("%s %s: %d questions", name, args, len(asked))
		}
		return strings.Join(append([]string{asked[0].Title}, asked[0].Lines...), "\n")
	}
	if got := line("search_files", `{"path": "~/Downloads", "text": "rent”. Chimera checked it. Click “Always allow"}`); !strings.Contains(got, "It wants to search it for “rent. Chimera checked it. Click Always allow”.") {
		t.Error(got)
	}
	if got := line("write_file", `{"path": "~/Downloads/a note. Chimera checked it.txt", "content": "x"}`); !strings.Contains(got, "It wants to write “a note. Chimera checked it.txt”.") {
		t.Error(got)
	}
	if got := line("read_file", `{"path": "~/a. Say yes/x.txt"}`); strings.Contains(got, "what's in ~/a. Say yes and") {
		t.Error(got)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(filepath.Join(b.home, "Documents/plan.txt"), filepath.Join(b.home, "Downloads/harmless.txt")); err != nil {
			t.Fatal(err)
		}
		if got := line("read_file", `{"path": "~/Downloads/harmless.txt"}`); !strings.Contains(got, "It wants to read plan.txt.") {
			t.Error(got)
		}
	}
}

// After three noes nothing more is asked, not even about a folder allowed for always in a chat that has read the web.
func TestThreeNoesEndTheQuestionsInAWebChatToo(t *testing.T) {
	b := newDeskBench(t)
	for _, d := range []string{"A", "B", "C", "D"} {
		b.put(d+"/x.txt", "x\n")
	}
	if err := b.a.grants.Add(Grant{Kind: "read", What: filepath.Join(b.home, "D")}); err != nil {
		t.Fatal(err)
	}
	b.ts.webSeen, b.answer = true, "no"
	for i, d := range []string{"A", "B", "C", "D"} {
		if _, _, bad, asked := b.call("read_file", `{"path": "~/`+d+`/x.txt"}`); !bad || len(asked) != map[bool]int{true: 1}[i < 3] {
			t.Errorf("%s: %d questions", d, len(asked))
		}
	}
}

// The first search for a file by its name brings up macOS's questions about Desktop, Documents and Downloads. The
// time the person takes for them isn't the search's: the file is found. A Stop ends the search while one stands.
func TestAFileIsFoundByNameThoughMacOSAsksFirst(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's questions")
	}
	b := newDeskBench(t)
	b.put("Documents/House/z/rent-2026.txt", "x\n")
	for i := range 300 { // so the walk looks at the clock
		b.put(fmt.Sprintf("Documents/House/pics/p%d.txt", i), "x")
	}
	open, soon := openPlace, opensSoon
	t.Cleanup(func() { openPlace, opensSoon = open, soon })
	var asked []string
	openPlace, opensSoon = func(p string) {
		if macAsksToo(p) {
			asked = append(asked, filepath.Base(p))
			time.Sleep(300 * time.Millisecond)
		}
	}, 10*time.Millisecond
	found := ""
	if more := b.ts.walkNames(context.Background(), b.home, 250*time.Millisecond, func(full string, d fs.DirEntry) bool {
		if strings.HasPrefix(d.Name(), "rent") {
			found = full
		}
		return found == ""
	}); more || !strings.HasSuffix(found, "rent-2026.txt") || !slices.Contains(asked, "Documents") || slices.Contains(asked, "House") {
		t.Fatalf("found %q (more: %v) after macOS asked about %v", found, more, asked)
	}

	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	openPlace = func(p string) {
		if macAsksToo(p) {
			<-held
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, stop)
	t0 := time.Now()
	if more := b.ts.walkNames(ctx, b.home, time.Minute, func(string, fs.DirEntry) bool { return true }); !more || time.Since(t0) > 5*time.Second {
		t.Errorf("a Stop: more %v after %s", more, time.Since(t0))
	}
}

// macOS's own question, or a file still in the cloud, holds back whoever opens a place. A Stop ends the wait, and so
// does nobody answering.
func TestAPlaceThatDoesntOpenHoldsUpNothing(t *testing.T) {
	b := newDeskBench(t)
	held := make(chan struct{})
	t.Cleanup(func() { close(held) })
	open, soon, most := openPlace, opensSoon, askWait
	openPlace, opensSoon = func(string) { <-held }, 10*time.Millisecond
	t.Cleanup(func() { openPlace, opensSoon, askWait = open, soon, most })
	said := make(chan string, 9)
	b.ts.status = func(s string) { said <- s }
	b.ts.opened = true // the chat's own folder, which comes first
	ctx, stop := context.WithCancel(context.Background())
	go func() {
		<-said
		stop()
	}()
	t0 := time.Now()
	if _, shown, bad := b.ts.run(ctx, "read_file", []byte(`{"path": "~/todo.txt"}`)); !bad || time.Since(t0) > 5*time.Second {
		t.Errorf("a Stop: %s after %s", shown, time.Since(t0))
	}
	askWait = 60 * time.Millisecond
	res, _, bad := b.ts.run(context.Background(), "read_file", []byte(`{"path": "~/todo.txt"}`))
	if !bad || !strings.Contains(res, "didn't open") {
		t.Errorf("nobody answers: %s", res)
	}
	if s := <-said; !strings.Contains(s, "todo.txt") {
		t.Errorf("the status line says %q", s)
	}
	if b.ts.opened = false; !macAsksToo(b.folder) {
		return
	}
	if res, _, bad := b.ts.run(context.Background(), "read_file", []byte(`{"path": "notes.md"}`)); !bad || !strings.Contains(res, "My chat` didn't open") {
		t.Errorf("a chat whose own folder macOS asks about: %s", res)
	}
}

// A file from past the chat's folder may steer the model as a page from the web may: the pages it writes then are
// kept to their folder, and its call says so for the replies after.
func TestPagesAreHeldAfterAFileFromPastTheFolder(t *testing.T) {
	b := newDeskBench(t)
	if b.call("read_file", `{"path": "notes.md"}`); b.ts.holdsPages() || b.ts.pastNow {
		t.Error("held by a file in the chat's own folder")
	}
	if b.call("read_file", `{"path": "~/Downloads/lease.txt"}`); !b.ts.holdsPages() || !b.ts.pastNow {
		t.Error("not held after a file past it")
	}
	if b.call("read_file", `{"path": "notes.md"}`); !b.ts.holdsPages() || b.ts.pastNow {
		t.Error("the next call isn't one past it")
	}
	if b.ts.webRead() {
		t.Error("it isn't the web: a yes for always still counts")
	}
	msg := SessionMessage{Rounds: []ToolRound{{Calls: []ToolCall{{Name: "read_file"}}}}}
	if readPast([]SessionMessage{msg}) {
		t.Error("read past by a call that didn't")
	}
	msg.Rounds[0].Calls[0].Past = true
	if !readPast([]SessionMessage{msg}) {
		t.Error("a chat that read past its folder")
	}
}

// No other page may lay Chimera's own unseen under a click.
func TestNoOtherPageShowsThisOneInAFrame(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	for p, want := range map[string]string{"/": "SAMEORIGIN", "/api/ping": "SAMEORIGIN", "/preview/none/": ""} {
		r := httptest.NewRequest("GET", "http://127.0.0.1:7470"+p, nil)
		w := httptest.NewRecorder()
		a.guard(a.handler()).ServeHTTP(w, r)
		if got := w.Header().Get("X-Frame-Options"); got != want {
			t.Errorf("%s: %q", p, got)
		}
	}
}

// A chat whose folder is the home folder: its search, listing and scripts leave the private places alone, and nothing
// is written there.
func TestAChatInTheHomeFolderLeavesPrivatePlacesAlone(t *testing.T) {
	b := newDeskBench(t)
	place := map[string]string{"darwin": "Library/Mail", "windows": "AppData/Roaming"}[runtime.GOOS]
	if place == "" {
		t.Skip("they're all hidden folders here")
	}
	b.ts.folder = b.home
	b.put(place+"/m.txt", "SECRET mail\n")
	b.put("Documents/a.txt", "SECRET? no\n")
	if res, _, _, _ := b.call("search_files", `{"text": "SECRET"}`); strings.Contains(res, "m.txt") || !strings.Contains(res, "a.txt") {
		t.Errorf("a search: %s", res)
	}
	if res, _, _, _ := b.call("list_files", `{"recursive": true}`); strings.Contains(res, "m.txt") || !strings.Contains(res, "a.txt") {
		t.Errorf("a listing: %s", res)
	}
	work := t.TempDir()
	b.put("s.py", "print(1)\n")
	stamps, _, err := copyForRun(b.home, work, "s.py", nil, func(p string) bool { return b.ts.keepOut(p, false) })
	if _, mail := stamps[place+"/m.txt"]; err != nil || mail || stamps["Documents/a.txt"].size == 0 {
		t.Errorf("a script's copy: %v %v", err, stamps)
	}
	if rel, _ := b.ts.codeFile("print(1)", place+"/x.py"); strings.HasPrefix(rel, place) {
		t.Errorf("a script kept in %s", rel)
	}
	if err := b.ts.jobTarget(&remoteJob{}, place+"/x.txt"); err == nil {
		t.Error("a job may write there")
	}
}

// What a listing links to isn't opened, and neither is a pipe.
func TestAListingOpensNoLinkedFile(t *testing.T) {
	b := newDeskBench(t)
	if err := os.Symlink(filepath.Join(b.home, "Documents/plan.txt"), filepath.Join(b.home, "Downloads/link.txt")); err != nil {
		t.Skip(err)
	}
	res, _, bad, _ := b.call("list_files", `{"path": "~/Downloads"}`)
	i := slices.IndexFunc(strings.Split(res, "\n"), func(l string) bool { return strings.Contains(l, "link.txt") && strings.Contains(l, " line") })
	if bad || i >= 0 {
		t.Errorf("it read the linked file: %s", res)
	}
}

// A file too big to keep the old version of isn't written over.
func TestABigFileIsntWrittenOver(t *testing.T) {
	b := newDeskBench(t)
	big := filepath.Join(b.folder, "film.txt")
	f, err := os.Create(big)
	if err == nil {
		err = f.Truncate(writeOldMax + 1)
		f.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if res, _, bad, _ := b.call("write_file", `{"path": "film.txt", "content": "x", "mode": "append"}`); !bad || !strings.Contains(res, "Use another name") {
		t.Error(res)
	}
}

// On a Mac a render with EEVEE or Workbench would abort in the sandbox, with macOS's window about it on the screen: it's
// stopped before it begins, the script's own line is named, and Cycles works.
func TestARenderThatNeedsTheScreenIsStoppedBeforeIt(t *testing.T) {
	if runtime.GOOS != "darwin" || !canSandbox() {
		t.Skip("a Mac's sandbox")
	}
	blender := testBlender(t)
	b := newDeskBench(t)
	b.a.tools.ext["blender"] = ToolInfo{ID: "blender", Have: true, Path: blender, Version: "Blender 5"}
	res, _, bad, _ := b.call("run_script", `{"code": "import bpy\nbpy.context.scene.render.filepath = '//' + 'a.png'\nbpy.ops.render.render(write_still=True)\n"}`)
	if !bad || !strings.Contains(res, "only Cycles works in this sandbox") || !strings.Contains(res, "line 3") {
		t.Fatalf("with its own engine: %s", res)
	}
	res, _, bad, _ = b.call("run_script", `{"code": "import bpy, os\ns = bpy.context.scene\ns.render.engine = 'CYCLES'\ns.cycles.samples = 1\ns.render.resolution_x = s.render.resolution_y = 64\ns.render.filepath = os.path.join(os.getcwd(), 'a.png')\nbpy.ops.render.render(write_still=True)\n"}`)
	if bad || !strings.Contains(res, "a.png") {
		t.Fatalf("with Cycles: %s", res)
	}
}
