package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Index again while a collection's drive isn't plugged in, or while the system keeps Chimera out of its folder, keeps
// what was indexed from it, and says so; a folder that's gone for good goes, as before.
func TestACollectionKeepsWhatIsOnAnUnpluggedDrive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("drives are letters there")
	}
	o := newDocsOllama(t)
	a := docsApp(t, o)
	root, was := t.TempDir(), mountRoots
	mountRoots = map[string]int{filepath.Join(root, "Volumes"): 1}
	defer func() { mountRoots = was }()
	vault, away := filepath.Join(root, "Volumes", "Vault"), filepath.Join(root, "in a drawer")
	manuals, notes := filepath.Join(vault, "Manuals"), filepath.Join(root, "Notes")
	writeFiles(t, manuals, map[string]string{"kx033.md": kxDoc, "more/pins.txt": "Grease the digger's pins every ten hours of work.\n"})
	writeFiles(t, notes, map[string]string{"bread.md": "# Bread\n\nBake the loaf in a hot oven for forty minutes.\n"})
	c, err := a.docs.Add("Both", []string{manuals, notes})
	if err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	index := func() DocCollection {
		t.Helper()
		if err := a.docs.Index(c.ID); err != nil {
			t.Fatal(err)
		}
		if job := waitIndexed(t, a); job.Phase != "done" {
			t.Fatalf("the job: %+v", job)
		}
		got, _ := a.docs.Get(c.ID)
		return got
	}
	finds := func(q, words string) bool {
		t.Helper()
		hits, _, err := a.docs.Search(context.Background(), []string{c.ID}, q, 1)
		return err == nil && len(hits) == 1 && strings.Contains(hits[0].Text, words)
	}
	if got, _ := a.docs.Get(c.ID); got.Files != 3 || got.Passages != 5 || got.Note != "" {
		t.Fatalf("indexed: %+v", got)
	}

	// Unplugged, and a note changed meanwhile: only that is numbered, and the drive's passages are still found.
	if err := os.Rename(vault, away); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	writeFiles(t, notes, map[string]string{"bread.md": "# Bread\n\nBake the loaf in a hot oven for fifty minutes.\n"})
	n := o.embeds()
	got := index()
	if got.Files != 3 || got.Passages != 5 || got.Skips != 0 || got.Note != "Vault isn't plugged in, so what was indexed from it before is kept." {
		t.Fatalf("unplugged: %+v", got)
	}
	if o.embeds() != n+1 || !finds("how big is a scoop", "450 mm wide") || !finds("grease pins", "ten hours") || !finds("bread oven", "fifty minutes") {
		t.Fatalf("unplugged: %d numbered", o.embeds()-n)
	}
	// With no embedding model now, and then with one again, what's kept is numbered from its words.
	model := func(none bool) {
		o.mu.Lock()
		o.noEmbed = none
		o.mu.Unlock()
		a.ollama.mu.Lock()
		a.ollama.lastTags = time.Time{}
		a.ollama.mu.Unlock()
		a.ollama.check()
	}
	model(true)
	if got = index(); got.Passages != 5 || got.Model != "" || !strings.HasPrefix(got.Note, "Vault isn't plugged in, so what was indexed from it before is kept. Searched by words only") || !finds("6911-6603-0", "450 mm wide") {
		t.Fatalf("words only: %+v", got)
	}
	model(false)
	if got = index(); got.Passages != 5 || got.Dims != 64 || !finds("how big is a scoop", "450 mm wide") {
		t.Fatalf("numbered again: %+v", got)
	}
	// Another folder can be added meanwhile.
	writeFiles(t, root, map[string]string{"Soup/leek.md": "Leek soup is made with cream, potatoes and a little nutmeg.\n"})
	if _, err := a.docs.Edit(c.ID, nil, []string{manuals, notes, filepath.Join(root, "Soup")}); err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	if got, _ = a.docs.Get(c.ID); got.Files != 4 || !finds("leek cream nutmeg", "Leek soup") || !finds("6911-6603-0", "450 mm wide") {
		t.Fatalf("another folder: %+v", got)
	}
	if _, err := a.docs.Edit(c.ID, nil, []string{manuals, notes, filepath.Join(root, "Stew")}); err == nil || !strings.HasSuffix(err.Error(), "Stew isn't there") {
		t.Fatalf("a new folder that isn't there: %v", err)
	}
	if _, err := a.docs.Edit(c.ID, nil, []string{manuals, notes}); err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	// Plugged in again: read as it is, only what changed numbered.
	if err := os.Rename(away, vault); err != nil {
		t.Fatal(err)
	}
	n = o.embeds()
	if got = index(); got.Files != 3 || got.Note != "" || o.embeds() != n {
		t.Fatalf("back: %+v, %d numbered", got, o.embeds()-n)
	}

	// A folder in it that Chimera isn't let into.
	if os.Getuid() != 0 {
		shut := filepath.Join(manuals, "more")
		os.Chmod(shut, 0)
		got = index()
		os.Chmod(shut, 0o755)
		if got.Files != 3 || got.Note != "Chimera couldn't read more (its permissions don't let Chimera at it), so what was indexed from it before is kept." || !finds("grease pins", "ten hours") {
			t.Fatalf("not let in: %+v", got)
		}
	}
	// Gone while its drive is there: out of the index.
	if err := os.RemoveAll(manuals); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, vault, map[string]string{"else.md": "Something else.\n"})
	if got = index(); got.Files != 1 || got.Note != "" || got.Skips != 1 || got.Skipped[0].Why != "it isn't there any more" || finds("6911-6603-0", "450 mm wide") {
		t.Fatalf("gone: %+v", got)
	}
}

// Index again while Ollama isn't running leaves a collection its numbers, and says why; a new one is searched by words.
func TestACollectionKeepsItsNumbersWhileOllamaIsOff(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"kx033.md": kxDoc})
	c, err := a.docs.Add("Machines", []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	was, _ := a.docs.Get(c.ID)
	o.srv.Close()
	a.ollama.check()
	if err := a.docs.Index(c.ID); err != nil {
		t.Fatal(err)
	}
	job := waitIndexed(t, a)
	if job.Phase != "failed" || job.Error != "Ollama isn't running. What was indexed before is kept: index it again once Ollama is there" {
		t.Fatalf("the job: %+v", job)
	}
	if got, _ := a.docs.Get(c.ID); got.Model != was.Model || got.Model == "" || got.Dims != was.Dims || got.Passages != 3 || got.Note != "" {
		t.Fatalf("%+v, was %+v", got, was)
	}
	n, err := a.docs.Add("New", []string{dir})
	if err != nil {
		t.Fatal(err)
	}
	waitIndexed(t, a)
	if got, _ := a.docs.Get(n.ID); got.Passages != 3 || !strings.HasPrefix(got.Note, "Ollama isn't running. So it's searched by words only") {
		t.Fatalf("a new one: %+v", got)
	}
}

// A folder and one inside it, both picked: each file is read once, whichever came first.
func TestAFolderInsideAnotherIsReadOnce(t *testing.T) {
	o := newDocsOllama(t)
	a := docsApp(t, o)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"Manuals/kx033.md": kxDoc, "Manuals/service/pins.txt": "Grease the digger's pins every ten hours of work.\n"})
	for name, sources := range map[string][]string{"the outer first": {"Manuals", "Manuals/service", "Manuals/kx033.md"}, "the inner first": {"Manuals/service", "Manuals"}} {
		for i, s := range sources {
			sources[i] = filepath.Join(dir, filepath.FromSlash(s))
		}
		c, err := a.docs.Add(name, sources)
		if err != nil {
			t.Fatal(err)
		}
		waitIndexed(t, a)
		hits, _, _ := a.docs.Search(context.Background(), []string{c.ID}, "grease pins hours", 5)
		n := 0
		for _, h := range hits {
			if strings.Contains(h.Text, "ten hours") {
				n++
			}
		}
		if got, _ := a.docs.Get(c.ID); got.Files != 2 || got.Passages != 4 || n != 1 {
			t.Errorf("%s: %d files, %d passages, %d hits with the same words", name, got.Files, got.Passages, n)
		}
	}
}

// A folder macOS keeps to itself until it's asked: what to do is said to the person.
func TestAFolderMacOSKeepsChimeraOutOf(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's own question")
	}
	no := &fs.PathError{Op: "open", Path: "/Volumes", Err: syscall.EPERM}
	if got := awayWhy("/Volumes", no) + "." + letIn("/Volumes", no); got != "macOS doesn't let Chimera read Volumes. Let it in under System Settings, Privacy & Security, Files and Folders." {
		t.Fatal(got)
	}
	if got := letIn("/Volumes", &fs.PathError{Op: "open", Path: "/Volumes", Err: syscall.EACCES}); got != "" {
		t.Fatalf("a folder's own permissions: %q", got)
	}
}

// A drive that isn't there is named, wherever the system puts its drives.
func TestADriveThatIsntPluggedInIsNamed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("drives are letters there")
	}
	root, was := t.TempDir(), mountRoots
	mountRoots = map[string]int{root + "/Volumes": 1, root + "/media": 2}
	defer func() { mountRoots = was }()
	writeFiles(t, root, map[string]string{"Volumes/Here/a.txt": "x", "media/alex/Stick/a.txt": "x"})
	if err := os.MkdirAll(root+"/Volumes/Left empty", 0o755); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{"/Volumes/Here/docs": "", "/Volumes/Gone/docs": "Gone", "/Volumes/Gone": "Gone", "/Volumes/Left empty/docs": "Left empty",
		"/media/alex/Stick/docs": "", "/media/alex/Backup/docs": "Backup", "/media/alex": "", "/home/alex/docs": ""} {
		if got := driveAway(root + p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}
}
