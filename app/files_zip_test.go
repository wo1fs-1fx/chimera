package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// inArchive is a file to put in a test's archive.
type inArchive struct {
	name, words string
	mode        os.FileMode
}

func zipWith(t *testing.T, files ...inArchive) string {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		h.SetMode(f.mode)
		w, err := z.CreateHeader(h)
		if err == nil {
			_, err = io.WriteString(w, f.words)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func tarWith(t *testing.T, files ...inArchive) string {
	t.Helper()
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		err := w.WriteHeader(&tar.Header{Name: f.name, Typeflag: tar.TypeReg, Mode: int64(f.mode.Perm()), Size: int64(len(f.words))})
		if err == nil {
			_, err = io.WriteString(w, f.words)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

const aKey = "-----BEGIN RSA PRIVATE KEY-----\nabc\n"

// An archive is no way round what the tools leave alone beside it: files that hold keys and hidden ones stay in it,
// how many is told, and nothing that comes out can run.
func TestWhatStaysInAnArchive(t *testing.T) {
	files := []inArchive{{"backup/notes.txt", "notes", 0o644}, {"backup/run.sh", "#!/bin/sh\necho hi\n", 0o755}, {"backup/.env", "TOKEN=1", 0o644}, {"backup/id_rsa", "x", 0o600}, {"backup/server.txt", aKey, 0o644},
		{"backup/.git/config", "[core]", 0o644}, {"backup/.git/hooks/pre-commit", "#!/bin/sh\n", 0o755}, {"backup/sub/.hidden/a/b.txt", "b", 0o644}, {"backup/sub/c.txt", "c", 0o600}}
	// (Of a folder macOS asks about, an archive's own first bytes are only looked at after the yes.)
	for name, words := range map[string]string{"Downloads/backup.zip": zipWith(t, files...), "Downloads/backup.tar": tarWith(t, files...), "Pictures/backup.tar": tarWith(t, files...)} {
		b := newDeskBench(t)
		b.put(name, words)
		res, shown, bad, asked := b.organize(`[{"do": "unzip", "path": "~/` + name + `", "to": "got"}]`)
		if bad || len(asked) != 1 || !strings.HasPrefix(shown, "Unzipped `~/"+name+"` to `got`") {
			t.Fatalf("%s: %s", name, res)
		}
		for _, want := range []string{"6 files stayed in the zip: ", "backup/.env (hidden)", "backup/id_rsa (such a file holds keys or passwords)", "backup/server.txt (holds a private key)", "backup/.git (hidden, 2 files)", "backup/sub/.hidden (hidden)",
			"one file in it says it's a program, and isn't made one here: the person can unzip it themselves for that"} {
			if !strings.Contains(res, want) {
				t.Errorf("%s: it doesn't say %q: %s", name, want, res)
			}
		}
		b.have(chatHome+"/got", "backup/notes.txt", "backup/run.sh", "backup/sub/c.txt")
		for _, f := range []string{"notes.txt", "run.sh", "sub/c.txt"} {
			if st, err := os.Stat(filepath.Join(b.folder, "got", "backup", filepath.FromSlash(f))); err != nil || runtime.GOOS != "windows" && st.Mode() != 0o644 {
				t.Errorf("%s: %s has %v, %v", name, f, st.Mode(), err)
			}
		}
		b.ts.refused = nil
		if res, _, bad, _ := b.call("read_file", `{"path": "got/backup/id_rsa"}`); !bad || !strings.Contains(res, "There's no `got/backup/id_rsa`") {
			t.Errorf("%s: the key can be read: %s", name, res)
		}
	}

	// One that holds nothing else gives nothing, and says why.
	b := newDeskBench(t)
	b.put(chatHome+"/keys.zip", zipWith(t, inArchive{".ssh/config", "x", 0o644}, inArchive{".ssh/id_rsa", aKey, 0o600}))
	if res, _, bad, _ := b.organize(`[{"do": "unzip", "path": "keys.zip"}]`); !bad || !strings.Contains(res, "nothing came out of it: 2 files stayed in the zip: .ssh (hidden, 2 files).") {
		t.Errorf("only hidden ones: %s", res)
	}
	b.have(chatHome, "keys.zip", "notes.md")
}

// What comes out of a file from the internet is from there too, on a Mac: macOS looks at a program among it before it
// starts.
func TestWhatComesOutIsMarkedAsTheArchiveIs(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("a Mac's marks")
	}
	const mark = "0083;5f000000;Chrome;"
	marked := func(full string) bool {
		f, err := os.Open(full)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		m, ok := fileAttr(f, quarantineMark)
		return ok && string(m) == mark
	}
	for _, from := range []bool{true, false} {
		b := newDeskBench(t)
		for _, at := range []string{b.put(chatHome+"/tool.zip", zipWith(t, inArchive{"tool/run.command", "echo hi", 0o755}, inArchive{"tool/in/readme.txt", "x", 0o644})), b.put(chatHome+"/two.zip", zipWith(t, inArchive{"a.txt", "a", 0o644}, inArchive{"b.txt", "b", 0o644}))} {
			if !from {
				continue
			}
			f, _ := os.OpenFile(at, os.O_RDWR, 0)
			if err := setFileAttr(f, quarantineMark, []byte(mark)); err != nil {
				t.Skip("no marks on this disk")
			}
			f.Close()
		}
		if res, _, bad, _ := b.organize(`[{"do": "unzip", "path": "tool.zip"}, {"do": "unzip", "path": "two.zip"}]`); bad {
			t.Fatal(res)
		}
		for _, p := range []string{"tool", "tool/run.command", "tool/in", "tool/in/readme.txt", "two", "two/a.txt"} {
			if marked(filepath.Join(b.folder, filepath.FromSlash(p))) != from {
				t.Errorf("%s is marked %v, the archive %v", p, !from, from)
			}
		}
	}
}

// Zipping leaves out what's hidden in the chat's folder, which no other tool there goes near, and says which: a site's
// zip would hold its .git and its passwords. Of the person's own folder it's their files, but for keys.
func TestAZipLeavesHiddenFilesOut(t *testing.T) {
	b := newDeskBench(t)
	for _, root := range []string{chatHome + "/site/", "Pictures/site/"} {
		for _, f := range []string{"index.html", ".htaccess", ".git/config", "in/.note", "in/a.txt", "id_rsa"} {
			b.put(root+f, f)
		}
		b.put(root+"in/k.txt", aKey)
	}
	res, _, bad, _ := b.organize(`[{"do": "zip", "path": "site"}]`)
	if bad || !strings.Contains(res, "`site.zip` holds 2 files (") || !strings.Contains(res, "2 files that hold keys or passwords stayed out of it") || !strings.Contains(res, "`site/.git`, `site/.htaccess` and `site/in/.note` stayed out of it: hidden files in the chat's folder are left alone") {
		t.Errorf("%s", res)
	}
	names := func(p string) (out []string) {
		for n := range zipWords(t, filepath.Join(b.home, filepath.FromSlash(p))) {
			if !strings.HasSuffix(n, "/") {
				out = append(out, n)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := names(chatHome + "/site.zip"); !slices.Equal(got, []string{"site/in/a.txt", "site/index.html"}) {
		t.Errorf("site.zip holds %q", got)
	}
	if res, _, bad, _ = b.organize(`[{"do": "zip", "path": "~/Pictures/site", "to": "~/Pictures/site.zip"}]`); bad || strings.Contains(res, "hidden files") {
		t.Errorf("%s", res)
	}
	if got := names("Pictures/site.zip"); !slices.Equal(got, []string{"site/.git/config", "site/.htaccess", "site/in/.note", "site/in/a.txt", "site/index.html"}) {
		t.Errorf("the person's site.zip holds %q", got)
	}
}

// What a zip doesn't take is said, links too: with the folder in the Trash after it they'd be gone without a word. And a
// colon in a name, which a Mac's Finder shows as a slash, comes out of a zip again.
func TestLinksAndColonsInAZip(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("neither is there")
	}
	b := newDeskBench(t)
	b.put("Documents/Site/v2/index.html", "<h1>hi</h1>")
	b.put("Documents/Site/Rent 12:23.txt", "rent")
	for name, to := range map[string]string{"current": "v2", "README": "Rent 12:23.txt"} {
		if err := os.Symlink(to, filepath.Join(b.home, "Documents", "Site", name)); err != nil {
			t.Fatal(err)
		}
	}
	res, _, bad, _ := b.organize(`[{"do": "zip", "path": "~/Documents/Site"}]`)
	if bad || !strings.Contains(res, "`~/Documents/Site.zip` holds 2 files (") || !strings.Contains(res, "`README` and `current` stayed out of it: they're links to something else") {
		t.Errorf("a folder with links in it: %s", res)
	}
	if res, _, bad, _ := b.organize(`[{"do": "unzip", "path": "~/Documents/Site.zip", "to": "~/Documents/out"}]`); bad {
		t.Errorf("out of it again: %s", res)
	}
	b.have("Documents/out/Site", "Rent 12:23.txt", "v2/index.html")
	if res, _, bad, _ := b.organize(`[{"do": "zip", "path": "~/Documents/Site/Rent 12:23.txt"}]`); bad || !fileExists(filepath.Join(b.home, "Documents", "Site", "Rent 12-23.zip")) {
		t.Errorf("one such file: %s", res)
	}
}
