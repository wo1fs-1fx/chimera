package main

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// treeNow is what a folder holds: each file's words by its path, where its links lead, and its folders (ending in /).
func treeNow(root string) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir():
			out[rel+"/"] = ""
		case d.Type()&fs.ModeSymlink != 0:
			to, _ := os.Readlink(p)
			out[rel] = "-> " + to
		default:
			b, _ := os.ReadFile(p)
			if z, err := zip.OpenReader(p); err == nil {
				b = []byte("an archive")
				z.Close()
			}
			out[rel] = string(b)
		}
		return nil
	})
	return out
}

func treesDiffer(a, b map[string]string) (out []string) {
	for k, v := range a {
		if w, ok := b[k]; !ok {
			out = append(out, k+" is gone")
		} else if v != w {
			out = append(out, k+" is another")
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k+" is new")
		}
	}
	slices.Sort(out)
	return out
}

// Whatever a model asks for, in whatever order and with whatever names: no file is lost or written over, and an
// undo puts everything back as it was. Made-up lists of changes on made-up folders; 5,500 were tried when it was
// written.
func TestNothingIsLostAndAllOfItComesBack(t *testing.T) {
	names := []string{"x.txt", "y.txt", "X 2.txt", "x 2.txt", "photo.JPG", "a.tar.gz", ".hidden", "we*ird.txt", "ü é.txt", "-dash.txt", "long name, with comma.txt", "noend", "[b].txt", "x.txt.txt"}
	dirs := []string{"", "a", "b", "a/b", "c d", "x.app", "a/deep/er"}
	undone := 0
	for seed := range 80 {
		t.Run(fmt.Sprint("round ", seed), func(t *testing.T) { // each with an app of its own, gone when it ends
			r := rand.New(rand.NewSource(int64(seed)))
			pick := func(of []string) string { return of[r.Intn(len(of))] }
			b := newDeskBench(t)
			root, pre := chatHome, ""
			if seed%3 == 0 {
				root, pre = "Downloads", "~/Downloads/"
			}
			full := filepath.Join(b.home, filepath.FromSlash(root))
			for k := range 4 + r.Intn(9) {
				b.put(root+"/"+strings.TrimPrefix(pick(dirs)+"/", "/")+pick(names), fmt.Sprintf("words %d of round %d", k, seed))
			}
			if r.Intn(3) == 0 {
				os.MkdirAll(filepath.Join(full, "empty"), 0o755)
			}
			if r.Intn(2) == 0 {
				os.Symlink(pick([]string{"x.txt", "a", "../x.txt", "nowhere", filepath.Join(b.home, "Documents")}), filepath.Join(full, "link.txt"))
			}
			before := treeNow(full)
			var paths []string
			for p := range before {
				paths = append(paths, strings.TrimSuffix(p, "/"))
			}
			slices.Sort(paths)
			from := func() string {
				return pre + pick([]string{"*.txt", pick(dirs[1:]) + "/*", "nothing.txt", pick(paths), pick(paths), pick(paths), pick(paths), pick(paths)})
			}
			to := func() string {
				return pre + pick([]string{"new folder/", "new/in new/", pick(paths), pick(dirs[1:]) + "/", pick(names), pick(dirs[1:]) + "/" + pick(names)})
			}
			var changes []map[string]string
			for range 1 + r.Intn(9) {
				c := map[string]string{"do": pick([]string{"move", "move", "copy", "rename", "trash", "new_folder", "zip", "unzip"}), "path": from()}
				switch c["do"] {
				case "move", "copy":
					c["to"] = to()
				case "rename":
					c["to"] = pick([]string{pick(names), to()})
				case "zip":
					c["to"] = pick([]string{"", pre + "All.zip"})
				case "unzip":
					c["path"] = pre + "All.zip"
				}
				changes = append(changes, c)
			}
			asked, _ := json.Marshal(changes)
			res, _, _, _ := b.organize(string(asked))
			after := treeNow(full)
			there := map[string]bool{}
			for _, tree := range []map[string]string{after, treeNow(filepath.Join(b.home, ".local/share/Trash/files"))} {
				for _, words := range tree {
					there[words] = true
				}
			}
			for p, words := range before {
				if !strings.HasSuffix(p, "/") && !there[words] {
					t.Fatalf("%s is lost\n%s\n%s", p, asked, res)
				}
			}
			if b.a.undos().newest(b.ts.permits.chat).ID == "" {
				if d := treesDiffer(before, after); len(d) > 0 {
					t.Fatalf("no undo is kept, and %q\n%s\n%s", d, asked, res)
				}
				return
			}
			undone++
			out, _, _, _ := b.organize(`[{"do": "undo"}]`)
			if d := treesDiffer(before, treeNow(full)); len(d) > 0 {
				t.Fatalf("after the undo %q\nit held %q\n%s\n%s\n%s", d, paths, asked, res, out)
			}
		})
	}
	if undone < 30 {
		t.Fatalf("only %d of them changed anything", undone)
	}
}
