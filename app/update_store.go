package main

// Where updates are kept: the data folder's updates/, a folder for each, named after when it was
// built, with manifest.json, manifest.sig and blobs/, every file under its SHA-256. `chimera
// --add-update <folder or zip>` puts one there (and tells the Chimera that's running), as does an
// update that comes over the network. Two are kept. A computer that got one from its network's host
// has only the files for its own system; it can update itself with them, and nobody else.

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	updatesKept = 2
	// What stays free on a disk an update is put on.
	updateRoom = 200 << 20
)

var updateNameRe = regexp.MustCompile(`^[0-9]{8}T[0-9]{6}Z$`)

type updatePackage struct {
	dir      string
	manifest updateManifest
	raw, sig []byte
	key      string          // which key signed it
	from     string          // the computer it came from over the network; "" when it was put here by hand
	have     map[string]bool // the systems it holds every file for
}

// whole says whether every file of it is here, for every system.
func (p *updatePackage) whole() bool { return p != nil && len(p.have) == len(p.manifest.Platforms) }

func (p *updatePackage) blob(sum string) string { return filepath.Join(p.dir, "blobs", sum) }

type updateStore struct {
	dir  string
	keys func() []ed25519.PublicKey

	mu   sync.Mutex
	pkgs []*updatePackage // the newest first
	read time.Time        // the folder's own time when it was last read
	said map[string]bool  // what couldn't be taken, said in the log once
}

func newUpdateStore(dataDir string) *updateStore {
	return &updateStore{dir: filepath.Join(dataDir, "updates"), keys: acceptedUpdateKeys, said: map[string]bool{}}
}

// look reads the folder again if something was put in or taken out since: true when what's there has
// changed. It costs one question to the disk when nothing has.
func (s *updateStore) look() bool {
	fi, err := os.Stat(s.dir)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		had := len(s.pkgs) > 0
		s.pkgs, s.read = nil, time.Time{}
		return had
	}
	if fi.ModTime().Equal(s.read) {
		return false
	}
	return s.readLocked(fi.ModTime())
}

func (s *updateStore) readLocked(at time.Time) bool {
	before := s.wordsLocked()
	s.read = at
	entries, _ := os.ReadDir(s.dir)
	var pkgs []*updatePackage
	for _, e := range entries {
		if !e.IsDir() || !updateNameRe.MatchString(e.Name()) {
			continue
		}
		p, err := s.open(filepath.Join(s.dir, e.Name()))
		if err != nil {
			if !s.said[e.Name()] {
				s.said[e.Name()] = true
				log.Printf("updates: %s can't be used: %v", e.Name(), err)
			}
			continue
		}
		pkgs = append(pkgs, p)
	}
	slices.SortFunc(pkgs, func(a, b *updatePackage) int { return b.manifest.builtTime().Compare(a.manifest.builtTime()) })
	if len(pkgs) > updatesKept { // it's a name this folder gives, with a signed update in it: ours to clear away
		for _, p := range pkgs[updatesKept:] {
			_ = os.RemoveAll(p.dir)
		}
		pkgs = pkgs[:updatesKept]
		if fi, err := os.Stat(s.dir); err == nil {
			s.read = fi.ModTime()
		}
	}
	s.pkgs = pkgs
	return s.wordsLocked() != before
}

func (s *updateStore) wordsLocked() string {
	var b strings.Builder
	for _, p := range s.pkgs {
		fmt.Fprint(&b, p.manifest.Built, " ", len(p.have), " ", p.from, "\n")
	}
	return b.String()
}

// open reads one update's folder. Its files are only looked at by size: each was checked against its
// sum when it was put there, and is again before it's used.
func (s *updateStore) open(dir string) (*updatePackage, error) {
	raw, err := readUpTo(filepath.Join(dir, "manifest.json"), updateManifestMax)
	if err != nil {
		return nil, err
	}
	sig, err := readUpdateSig(filepath.Join(dir, "manifest.sig"))
	if err != nil {
		return nil, err
	}
	m, key, err := openManifest(raw, sig, s.keys())
	if err != nil {
		return nil, err
	}
	if updateName(m.Built) != filepath.Base(dir) {
		return nil, errors.New("its folder has another update's name")
	}
	p := &updatePackage{dir: dir, manifest: m, raw: raw, sig: sig, key: key, have: map[string]bool{}}
	for name, sys := range m.Platforms {
		if !slices.ContainsFunc(sys.Files, func(f updateFile) bool { return f.Link == "" && !sizeIs(p.blob(f.SHA256), f.Size) }) {
			p.have[name] = true
		}
	}
	var note struct {
		From string `json:"from"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "note.json")); err == nil && json.Unmarshal(b, &note) == nil {
		p.from = cutWords(note.From, 60)
	}
	return p, nil
}

func readUpTo(file string, most int64) ([]byte, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, most+1))
	if err == nil && int64(len(b)) > most {
		err = fmt.Errorf("%s is too long", filepath.Base(file))
	}
	return b, err
}

func readUpdateSig(file string) ([]byte, error) {
	b, err := readUpTo(file, 1024)
	if err != nil {
		return nil, err
	}
	return updateSig(string(b))
}

func updateSig(words string) ([]byte, error) {
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(words))
	if err != nil {
		return nil, errUnsigned
	}
	return sig, nil
}

// all is the updates here, the newest first.
func (s *updateStore) all() []*updatePackage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.pkgs)
}

// offered is the update this computer has for the others: its newest whole one.
func (s *updateStore) offered() *updatePackage {
	for _, p := range s.all() {
		if p.whole() {
			return p
		}
	}
	return nil
}

// madeAt is the update built at a time, if it's here.
func (s *updateStore) madeAt(built string) *updatePackage {
	for _, p := range s.all() {
		if p.manifest.Built == built {
			return p
		}
	}
	return nil
}

// file is where the file with this sum is, and its size: only files that a signed update here names.
func (s *updateStore) file(sum string) (string, int64, bool) {
	if !updateSumRe.MatchString(sum) {
		return "", 0, false
	}
	for _, p := range s.all() {
		for _, sys := range p.manifest.Platforms {
			for _, f := range sys.Files {
				if f.Link == "" && f.SHA256 == sum && sizeIs(p.blob(sum), f.Size) {
					return p.blob(sum), f.Size, true
				}
			}
		}
	}
	return "", 0, false
}

// ---------- one on its way in ----------

// updateIn is an update being put together: a folder of its own until every file is there, then one
// of the store's. The parts of one that comes over the network stay for the next try.
type updateIn struct {
	store    *updateStore
	dir      string
	manifest updateManifest
	raw, sig []byte
	from     string
	files    []updateFile // each once, the big ones first
}

// begin takes a manifest and makes ready for the files of systems (nil: all of them). kind names what
// it's for, and says whether what an earlier try left may be gone on from: "" starts afresh.
func (s *updateStore) begin(raw, sig []byte, systems []string, from, kind string) (*updateIn, error) {
	m, _, err := openManifest(raw, sig, s.keys())
	if err != nil {
		return nil, err
	}
	if systems == nil {
		systems = m.platforms()
	}
	in := &updateIn{store: s, manifest: m, raw: raw, sig: sig, from: from}
	seen := map[string]bool{}
	for _, name := range systems {
		sys, ok := m.Platforms[name]
		if !ok {
			return nil, fmt.Errorf("it holds no Chimera for this computer (%s)", name)
		}
		for _, f := range sys.Files {
			if f.Link == "" && !seen[f.SHA256] {
				seen[f.SHA256] = true
				in.files = append(in.files, f)
			}
		}
	}
	slices.SortStableFunc(in.files, func(a, b updateFile) int { return int(min(max(b.Size-a.Size, -1), 1)) })
	if kind == "" {
		in.dir = filepath.Join(s.dir, ".adding-"+randomID(6))
	} else {
		in.dir = filepath.Join(s.dir, "."+kind+"-"+updateName(m.Built))
		if old, err := os.ReadFile(filepath.Join(in.dir, "manifest.json")); err != nil || !bytes.Equal(old, raw) {
			_ = os.RemoveAll(in.dir)
		}
	}
	if err := os.MkdirAll(filepath.Join(in.dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(in.dir, "manifest.json"), raw); err != nil {
		return nil, err
	}
	if err := writeFileAtomic(filepath.Join(in.dir, "manifest.sig"), []byte(base64.StdEncoding.EncodeToString(sig)+"\n")); err != nil {
		return nil, err
	}
	if from != "" {
		b, _ := json.Marshal(map[string]string{"from": from})
		if err := writeFileAtomic(filepath.Join(in.dir, "note.json"), b); err != nil {
			return nil, err
		}
	}
	return in, nil
}

func (in *updateIn) blob(sum string) string { return filepath.Join(in.dir, "blobs", sum) }

// missing is the files that aren't there yet.
func (in *updateIn) missing() []updateFile {
	var out []updateFile
	for _, f := range in.files {
		if !sizeIs(in.blob(f.SHA256), f.Size) {
			out = append(out, f)
		}
	}
	return out
}

// room says whether the disk has the space for what's still missing.
func (in *updateIn) room() error {
	var need int64
	for _, f := range in.missing() {
		need += f.Size - in.part(f)
	}
	return updateSpace(in.dir, need)
}

func updateSpace(dir string, need int64) error {
	if free := diskFree(dir); free > 0 && free < need+updateRoom {
		return fmt.Errorf("there isn't room on the disk: it needs %s, and %s is free", humanBytes(need+updateRoom), humanBytes(free))
	}
	return nil
}

// diskFree is diskFreeBytes. (Tests stand in a full disk.)
var diskFree = diskFreeBytes

// take puts one file in, from r, if its bytes are the ones the manifest names.
func (in *updateIn) take(f updateFile, r io.Reader) error {
	part := in.blob(f.SHA256) + ".part"
	if err := writeChecked(part, r, f.Size, f.SHA256, 0o600); err != nil {
		_ = os.Remove(part)
		return err
	}
	return renameOver(part, in.blob(f.SHA256))
}

// part is how much of a file an earlier try left.
func (in *updateIn) part(f updateFile) int64 { return partSize(in.blob(f.SHA256)+".part", f.Size) }

// more goes on with a file from byte from, which has to be where its part ends, and puts it in its
// place once all of it is there and right. What came stays for the next try when r stops early.
func (in *updateIn) more(f updateFile, from int64, r io.Reader, tick func(n int64)) error {
	part := in.blob(f.SHA256) + ".part"
	w, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	at, err := w.Seek(0, io.SeekEnd)
	if err == nil && at != from {
		if from != 0 {
			err = fmt.Errorf("%d bytes of it are here, not %d", at, from)
		} else if err = w.Truncate(0); err == nil {
			at, err = w.Seek(0, io.SeekStart)
		}
	}
	buf := make([]byte, 1<<20)
	for err == nil && at < f.Size {
		tick(0)
		n, rerr := r.Read(buf[:min(int64(len(buf)), f.Size-at)])
		if n > 0 {
			if _, err = w.Write(buf[:n]); err != nil {
				break
			}
			at += int64(n)
			tick(int64(n))
		}
		if rerr != nil && at < f.Size {
			if err = rerr; rerr == io.EOF {
				err = io.ErrUnexpectedEOF
			}
		}
	}
	if err == nil {
		err = w.Sync()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if fileSum(part) != f.SHA256 {
		_ = os.Remove(part)
		return errWrongFile
	}
	return renameOver(part, in.blob(f.SHA256))
}

// errWrongFile is a file whose bytes aren't the ones the manifest names.
var errWrongFile = errors.New("a file in it isn't the one that was signed")

// writeChecked writes exactly size bytes of r to a new file and makes sure of their sum.
func writeChecked(file string, r io.Reader, size int64, sum string, mode os.FileMode) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, size+1))
	if err == nil && (n != size || hex.EncodeToString(h.Sum(nil)) != sum) {
		err = errWrongFile
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// keep makes an update whose files are all there one of the store's.
func (in *updateIn) keep() error {
	if len(in.missing()) > 0 {
		return errors.New("some of its files aren't there yet")
	}
	s := in.store
	s.mu.Lock()
	defer s.mu.Unlock()
	to := filepath.Join(s.dir, updateName(in.manifest.Built))
	if old, err := s.open(to); err == nil && bytes.Equal(old.raw, in.raw) {
		// It's here already, perhaps with the files of fewer systems.
		for _, f := range in.files {
			if fileSum(old.blob(f.SHA256)) != f.SHA256 { // it isn't, or the disk has spoilt it since
				if err := os.Rename(in.blob(f.SHA256), old.blob(f.SHA256)); err != nil {
					return err
				}
			}
		}
		if in.from == "" { // now it has been put here by hand as well, and is offered to the network's host
			_ = os.Remove(filepath.Join(to, "note.json"))
		}
		_ = os.RemoveAll(in.dir)
	} else {
		_ = os.RemoveAll(to)
		if err := renameOver(in.dir, to); err != nil {
			return err
		}
	}
	now := time.Now()
	_ = os.Chtimes(s.dir, now, now) // a Chimera that's running sees that something changed
	delete(s.said, filepath.Base(to))
	if fi, err := os.Stat(s.dir); err == nil {
		now = fi.ModTime()
	}
	s.readLocked(now)
	return nil
}

func (in *updateIn) drop() { _ = os.RemoveAll(in.dir) }

// sweep clears away what an earlier Chimera was putting together and never finished.
func (s *updateStore) sweep() {
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		kind, _, ok := strings.Cut(strings.TrimPrefix(e.Name(), "."), "-")
		if !ok || !strings.HasPrefix(e.Name(), ".") || !slices.Contains([]string{"adding", "getting", "offered"}, kind) {
			continue
		}
		if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > 3*24*time.Hour {
			_ = os.RemoveAll(filepath.Join(s.dir, e.Name()))
		}
	}
}

// ---------- from a folder or a zip ----------

// updateFrom opens an update's files by name: manifest.json, manifest.sig, blobs/<sum>.
type updateFrom func(name string) (io.ReadCloser, error)

// updateAt opens an update that lies somewhere on this computer: the folder build.sh made, or its zip.
func updateAt(file string) (updateFrom, func(), error) {
	fi, err := os.Stat(file)
	if err != nil {
		return nil, nil, err
	}
	if fi.IsDir() {
		return func(name string) (io.ReadCloser, error) {
			p := filepath.Join(file, filepath.FromSlash(name))
			if fi, err := os.Lstat(p); err != nil {
				return nil, err
			} else if !fi.Mode().IsRegular() {
				return nil, fmt.Errorf("%s isn't a file", name)
			}
			return os.Open(p)
		}, func() {}, nil
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, nil, fmt.Errorf("%s is neither a folder nor a zip", filepath.Base(file))
	}
	// Zipped by hand, everything is inside one folder more.
	top := ""
	for _, f := range z.File {
		if path.Base(f.Name) == "manifest.json" && !strings.HasPrefix(f.Name, "__MACOSX/") && (top == "" || len(f.Name) < len(top)) {
			top = f.Name
		}
	}
	top = strings.TrimSuffix(top, "manifest.json")
	return func(name string) (io.ReadCloser, error) {
		for _, f := range z.File {
			if f.Name == top+name && f.Mode().IsRegular() {
				return f.Open()
			}
		}
		return nil, fmt.Errorf("%s isn't in it", name)
	}, func() { z.Close() }, nil
}

func (open updateFrom) read(name string, most int64) ([]byte, error) {
	f, err := open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, most+1))
	if err == nil && int64(len(b)) > most {
		err = fmt.Errorf("%s is too long", name)
	}
	return b, err
}

// add puts an update that lies on this computer into the store, if it's signed, not older than this
// build and every file of it is right.
func (s *updateStore) add(file, version, stamp string) (updateManifest, error) {
	var none updateManifest
	if len(s.keys()) == 0 {
		return none, errNoUpdateKey
	}
	open, done, err := updateAt(file)
	if err != nil {
		return none, err
	}
	defer done()
	raw, err := open.read("manifest.json", updateManifestMax)
	if err != nil {
		return none, fmt.Errorf("there's no update in it (%w)", err)
	}
	words, err := open.read("manifest.sig", 1024)
	if err != nil {
		return none, errUnsigned
	}
	sig, err := updateSig(string(words))
	if err != nil {
		return none, err
	}
	in, err := s.begin(raw, sig, nil, "", "")
	if err != nil {
		return none, err
	}
	defer in.drop() // (once it's kept there's nothing left to drop)
	m := in.manifest
	if mine := stampTime(stamp); !mine.IsZero() && (m.builtTime().Before(mine) || versionLess(m.Version, version)) {
		return none, fmt.Errorf("that's an older Chimera (built %s) than the one here (built %s)", m.Built, stamp)
	}
	if m.builtTime().After(time.Now().Add(48 * time.Hour)) {
		return none, fmt.Errorf("it says it was built at %s, which hasn't come yet: the clock of the computer that built it was wrong", m.Built)
	}
	if err := in.room(); err != nil {
		return none, err
	}
	for _, f := range in.files {
		r, err := open("blobs/" + f.SHA256)
		if err != nil {
			return none, fmt.Errorf("a file is missing from it: %s", f.Path)
		}
		err = in.take(f, r)
		r.Close()
		if err != nil {
			return none, fmt.Errorf("%s: %w", f.Path, err)
		}
	}
	return m, in.keep()
}

// errNoUpdateKey is a build that takes updates from nobody.
var errNoUpdateKey = errors.New("this Chimera was built without an update key, so it can't take updates")

// cutWords is words from another computer, cut to a length: nobody there decides how much room they
// take here.
func cutWords(s string, most int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "")), " ")
	if r := []rune(s); len(r) > most {
		return strings.TrimSpace(string(r[:most-1])) + "…"
	}
	return s
}
