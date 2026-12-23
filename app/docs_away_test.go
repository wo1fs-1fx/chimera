package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
