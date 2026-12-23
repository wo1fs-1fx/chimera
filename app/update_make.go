package main

// Making an update from the builds build.sh made: every file by its SHA-256, a manifest of them, and
// its signature. One folder, and the same as one zip to carry around.

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// makeUpdate writes the update for builds made at a time to a folder: systems says where each one's
// Chimera is (a Mac's app, or the program elsewhere). What was in that folder before goes, if it was
// an update.
func makeUpdate(key ed25519.PrivateKey, built, out string, systems map[string]string) (updateManifest, error) {
	m := updateManifest{Format: updateFormat, App: "chimera", Version: Version, Built: built, Platforms: map[string]updatePlatform{}}
	if entries, err := os.ReadDir(out); err == nil && len(entries) > 0 && !fileExists(filepath.Join(out, "manifest.json")) {
		return m, fmt.Errorf("%s holds something else than an update", out)
	}
	tmp := strings.TrimSuffix(filepath.Clean(out), string(filepath.Separator)) + ".new-" + randomID(4)
	if err := os.MkdirAll(filepath.Join(tmp, "blobs"), 0o755); err != nil {
		return m, err
	}
	defer os.RemoveAll(tmp)
	for name, from := range systems {
		p, err := packSystem(from, filepath.Join(tmp, "blobs"))
		if err != nil {
			return m, fmt.Errorf("%s: %w", from, err)
		}
		// The program has to be the one these words are about, and to take the update after this one.
		i := slices.IndexFunc(p.Files, func(f updateFile) bool { return f.Path == p.Program })
		if i < 0 {
			return m, fmt.Errorf("%s: Chimera's program isn't in it", from)
		}
		prog, err := os.ReadFile(filepath.Join(tmp, "blobs", p.Files[i].SHA256))
		if err != nil {
			return m, err
		}
		if !bytes.Contains(prog, []byte(built)) {
			return m, fmt.Errorf("%s: its program wasn't built at %s", from, built)
		}
		if !bytes.Contains(prog, []byte(publicWords(key))) {
			return m, fmt.Errorf("%s: its program doesn't take updates signed with this key, so it would be the last one it takes (build.sh puts the key in when UPDATE_KEY is set)", from)
		}
		m.Platforms[name] = p
	}
	if err := m.check(); err != nil {
		return m, err
	}
	raw, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return m, err
	}
	sig := ed25519.Sign(key, append([]byte(updateSigned), raw...))
	if _, _, err := openManifest(raw, sig, []ed25519.PublicKey{key.Public().(ed25519.PublicKey)}); err != nil {
		return m, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.json"), raw, 0o644); err != nil {
		return m, err
	}
	if err := os.WriteFile(filepath.Join(tmp, "manifest.sig"), []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		return m, err
	}
	if err := os.RemoveAll(out); err != nil {
		return m, err
	}
	return m, os.Rename(tmp, out)
}

// packSystem copies one system's files into blobs, each under its sum.
func packSystem(from, blobs string) (updatePlatform, error) {
	var p updatePlatform
	fi, err := os.Stat(from)
	if err != nil {
		return p, err
	}
	add := func(file, name string, run bool) error {
		sum := fileSum(file)
		fi, err := os.Stat(file)
		if err != nil || sum == "" {
			return fmt.Errorf("%s can't be read", name)
		}
		p.Files = append(p.Files, updateFile{Path: name, SHA256: sum, Size: fi.Size(), Run: run})
		p.Bytes += fi.Size()
		if sizeIs(filepath.Join(blobs, sum), fi.Size()) {
			return nil
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		return writeChecked(filepath.Join(blobs, sum), f, fi.Size(), sum, 0o644)
	}
	if !fi.IsDir() {
		p.Program = filepath.Base(from)
		return p, add(from, p.Program, true)
	}
	p.Program = "Contents/MacOS/chimera"
	err = filepath.WalkDir(from, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == ".DS_Store" {
			return err
		}
		rel, err := filepath.Rel(from, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			to, err := os.Readlink(file)
			if err != nil {
				return err
			}
			p.Files = append(p.Files, updateFile{Path: name, Link: filepath.ToSlash(to)})
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is neither a file nor a link", name)
		}
		return add(file, name, fi.Mode()&0o111 != 0)
	})
	return p, err
}

// zipUpdate puts an update's folder into one file.
func zipUpdate(dir, file string, built time.Time) error {
	tmp := file + ".new"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer os.Remove(tmp)
	z := zip.NewWriter(f)
	names := []string{"manifest.json", "manifest.sig"}
	blobs, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil {
		return errors.Join(err, f.Close())
	}
	for _, b := range blobs {
		names = append(names, path.Join("blobs", b.Name()))
	}
	for _, name := range names {
		err = func() error {
			from, err := os.Open(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				return err
			}
			defer from.Close()
			to, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: built.UTC()})
			if err != nil {
				return err
			}
			_, err = io.Copy(to, from)
			return err
		}()
		if err != nil {
			return errors.Join(err, f.Close())
		}
	}
	if err := errors.Join(z.Close(), f.Close()); err != nil {
		return err
	}
	return os.Rename(tmp, file)
}
