package main

// Files and folders gone by as they're open, not by their names alone. A tool looks at a path first: where it leads,
// whether that place stays closed, whether the person said yes to it. It opens it a moment later, and in between a
// program left running in the chat's folder can put a link in a folder's place there, one to ~/.ssh say. So what's
// opened is asked where it is once it's open (openedAt), and isn't used when that's somewhere else than its path says;
// and what's made, moved or taken away is, in its open folder (heldFolder), which no name can change any more.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	errElsewhere = errors.New("the folder it's in leads somewhere else now")
	errNoFile    = errors.New("it isn't an ordinary file")
)

// isAt says whether an open file or folder is the one at a real path, one that no link leads to.
func isAt(f *os.File, full string) bool {
	at, says := openedAt(f)
	if !says || sameSpot(at, full) {
		return true
	}
	h, err := holdFolder(filepath.Dir(full)) // a file with several names may say another of them
	if err != nil {
		return false
	}
	defer h.close()
	a, e1 := f.Stat()
	b, e2 := h.lstat(filepath.Base(full))
	return e1 == nil && e2 == nil && os.SameFile(a, b)
}

// sameSpot says whether two real paths are one place. /var, /tmp and /etc are links macOS itself makes.
func sameSpot(a, b string) bool {
	plain := func(p string) string {
		p = firmPath(p)
		if rest, ok := strings.CutPrefix(p, "/private/"); ok && runtime.GOOS == "darwin" {
			if top, _, _ := strings.Cut(rest, "/"); slices.Contains([]string{"var", "tmp", "etc"}, top) {
				p = "/" + rest
			}
		}
		return foldPath(p)
	}
	return plain(a) == plain(b)
}

// openReal opens a file or a folder by its real path, and none that a link leads to now. What's neither, like a pipe that a
// program has just put in a file's place, is an error (openPlain).
func openReal(full string) (*os.File, error) {
	for range 3 { // a program that saves a file puts a new one in its place, at that very moment too
		f, err := openPlain(full)
		if err != nil || isAt(f, full) {
			return f, err
		}
		f.Close()
	}
	return nil, &fs.PathError{Op: "open", Path: full, Err: errElsewhere}
}

// ---------- the places the tools work in ----------

// worked are the places the tools' calls work in at the moment, by their real paths, and how many calls each. What
// reads files for them reads attached files and the person's documents too, by paths with links of their own: only
// what's in one of these has to be where its path says.
var worked = struct {
	sync.RWMutex
	in map[string]int
}{in: map[string]int{}}

// workIn has what's opened in a place be there really, until done is called.
func workIn(full string) (done func()) {
	full = foldPath(firmPath(full))
	worked.Lock()
	worked.in[full]++
	worked.Unlock()
	return sync.OnceFunc(func() {
		worked.Lock()
		if worked.in[full]--; worked.in[full] <= 0 {
			delete(worked.in, full)
		}
		worked.Unlock()
	})
}

func workedIn(full string) bool {
	worked.RLock()
	defer worked.RUnlock()
	if len(worked.in) == 0 {
		return false
	}
	for at := foldPath(firmPath(full)); ; at = filepath.Dir(at) {
		if worked.in[at] > 0 {
			return true
		}
		if at == filepath.Dir(at) {
			return false
		}
	}
}

// openFile is os.Open for what reads files here, the tools' own places looked at (openReal).
func openFile(full string) (*os.File, error) {
	if workedIn(full) {
		return openReal(full)
	}
	return os.Open(full)
}

func readFile(full string) ([]byte, error) {
	f, err := openFile(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// readReal reads a file by its real path (openReal).
func readReal(full string) ([]byte, error) {
	f, err := openReal(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// readInside reads a file in a chat's folder.
func readInside(folder, rel string) ([]byte, error) {
	full, err := insideFolder(folder, rel)
	if err != nil {
		return nil, err
	}
	return readReal(full)
}

// readDir is os.ReadDir by openFile.
func readDir(full string) ([]fs.DirEntry, error) {
	f, err := openFile(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	es, err := f.ReadDir(-1)
	slices.SortFunc(es, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })
	return es, err
}

// walkDir is filepath.WalkDir by readDir: a folder that's a link by the time it's gone into is an error to fn.
func walkDir(root string, fn fs.WalkDirFunc) error {
	return fs.WalkDir(dirsOf(root), ".", func(p string, d fs.DirEntry, err error) error {
		return fn(filepath.Join(root, filepath.FromSlash(p)), d, err)
	})
}

type dirsOf string

func (r dirsOf) at(name string) string                      { return filepath.Join(string(r), filepath.FromSlash(name)) }
func (r dirsOf) Open(name string) (fs.File, error)          { return openFile(r.at(name)) }
func (r dirsOf) Stat(name string) (fs.FileInfo, error)      { return os.Lstat(r.at(name)) }
func (r dirsOf) ReadDir(name string) ([]fs.DirEntry, error) { return readDir(r.at(name)) }

// forProgram is a file as another program is given it: from a place the tools work in, which could be another by the
// time that opens it, a copy in dir.
func forProgram(ctx context.Context, full, dir string) (string, error) {
	if !workedIn(full) {
		return full, nil
	}
	to := filepath.Join(dir, "in"+strings.ToLower(filepath.Ext(full)))
	return to, ownCopy(ctx, full, to)
}

// ownCopy copies a file for a program that opens it by its path. On a Mac's own disk that takes no room and no time.
func ownCopy(ctx context.Context, from, to string) error {
	in, err := openFile(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if err = ownCopyOf(ctx, in, to); err == nil {
		err = os.Chmod(to, 0o600)
	}
	return err
}

// ownCopyOf is ownCopy of a file that's open, with its dates and who may open it.
func ownCopyOf(ctx context.Context, in *os.File, to string) error {
	st, err := in.Stat()
	if err != nil {
		return err
	}
	dir, err := heldAsItIs(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer dir.close()
	name := filepath.Base(to)
	if !inCloudOnly(st) && cloneFile(in, dir, name) == nil {
		unlock(dir, name)
		return nil
	}
	if st.Size() > roomOn(dir.dir) {
		return fmt.Errorf("there isn't room on this computer's disk to work on it (%s free)", humanBytes(diskFreeBytes(dir.dir)))
	}
	out, err := dir.create(name, 0o600)
	if err != nil {
		return err
	}
	if err = copyBytes(ctx, out, in); err == nil {
		likeIt(in, out, st, st.Mode().Perm())
	}
	if err = errors.Join(err, out.Close()); err != nil {
		_ = dir.remove(name)
		return err
	}
	dated(to, st.ModTime())
	return nil
}

// ---------- a folder kept open ----------

// heldFolder is a folder kept open. What's done by it is done in that very folder, whatever has its name by then.
type heldFolder struct {
	dir      string   // its path
	root     *os.Root // nil: gone by its path alone (byPath)
	self     *os.File // the folder itself, open
	numbered bool     // its disk gives a file a number that stays
}

// holdFolder opens a folder by its real path, and none that a link leads to now.
func holdFolder(dir string) (*heldFolder, error) {
	h, err := heldAsItIs(dir)
	if err == nil && !isAt(h.self, dir) {
		h.close()
		return nil, &fs.PathError{Op: "open", Path: dir, Err: errElsewhere}
	}
	return h, err
}

// heldAsItIs opens a folder wherever its path leads.
func heldAsItIs(dir string) (*heldFolder, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	self, err := root.Open(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	return &heldFolder{dir, root, self, keepsNumbers(dir)}, nil
}

// byPath is a folder that's gone by its path: the Trash, which macOS lets no program look in.
func byPath(dir string) *heldFolder { return &heldFolder{dir: dir, numbered: keepsNumbers(dir)} }

// holdMade holds a folder, made first where it isn't there, with the ones above it.
func holdMade(dir string) (*heldFolder, error) {
	h, err := holdFolder(dir)
	if up := filepath.Dir(dir); errors.Is(err, fs.ErrNotExist) && up != dir {
		over, err := holdMade(up)
		if err != nil {
			return nil, err
		}
		defer over.close()
		if err := over.mkdir(filepath.Base(dir), 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		return over.folder(filepath.Base(dir))
	}
	return h, err
}

// makeFolder makes a folder, with the ones above it that aren't there.
func makeFolder(dir string) error {
	h, err := holdMade(dir)
	if err == nil {
		h.close()
	}
	return err
}

func (h *heldFolder) close() {
	if h.root != nil {
		h.self.Close()
		h.root.Close()
	}
}

func (h *heldFolder) at(name string) string { return filepath.Join(h.dir, name) }

func (h *heldFolder) lstat(name string) (fs.FileInfo, error) {
	if h.root == nil {
		return os.Lstat(h.at(name))
	}
	return h.root.Lstat(name)
}

func (h *heldFolder) there(name string) bool { _, err := h.lstat(name); return err == nil }

// open opens a file in the folder, the one that has its name there: not one a link by that name leads to.
func (h *heldFolder) open(name string) (*os.File, error) {
	return h.openAs(name, os.O_RDONLY)
}

func (h *heldFolder) openAs(name string, how int) (*os.File, error) {
	st, err := h.lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() && !st.IsDir() {
		return nil, &fs.PathError{Op: "open", Path: h.at(name), Err: errNoFile}
	}
	f, err := h.root.OpenFile(name, how, 0)
	if err != nil {
		return nil, err
	}
	if now, err := f.Stat(); err != nil || !os.SameFile(st, now) {
		f.Close()
		return nil, &fs.PathError{Op: "open", Path: h.at(name), Err: errElsewhere}
	}
	return f, nil
}

// folder is a folder in it, kept open too.
func (h *heldFolder) folder(name string) (*heldFolder, error) {
	st, err := h.lstat(name)
	if err != nil {
		return nil, err
	}
	root, err := h.root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	self, err := root.Open(".")
	if err == nil {
		if now, e := self.Stat(); e != nil || !os.SameFile(st, now) {
			self.Close()
			err = &fs.PathError{Op: "open", Path: h.at(name), Err: errElsewhere}
		}
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return &heldFolder{h.at(name), root, self, h.numbered}, nil
}

// create makes a file where there's nothing by that name.
func (h *heldFolder) create(name string, perm fs.FileMode) (*os.File, error) {
	const how = os.O_CREATE | os.O_EXCL | os.O_RDWR
	if h.root == nil {
		return os.OpenFile(h.at(name), how, perm)
	}
	return h.root.OpenFile(name, how, perm)
}

func (h *heldFolder) mkdir(name string, perm fs.FileMode) error {
	if h.root == nil {
		return os.Mkdir(h.at(name), perm)
	}
	return h.root.Mkdir(name, perm)
}

// remove takes away a file, or a folder with nothing in it.
func (h *heldFolder) remove(name string) error {
	take := func(name string) error {
		if h.root == nil {
			return os.Remove(h.at(name))
		}
		return h.root.Remove(name)
	}
	err := take(name)
	if own := h.ownName(name, err); own != "" {
		err = take(own)
	}
	return err
}

// rename gives a thing in this folder a name in another one.
func (h *heldFolder) rename(name string, to *heldFolder, as string) error {
	err := renameIn(h, name, to, as)
	if own := h.ownName(name, err); own != "" {
		err = renameIn(h, own, to, as)
	}
	return err
}

// ownName is a thing's name as its disk has it, when err says there's nothing by the name the disk itself listed (""
// else). macOS lists the ü that a PC or a camera put on a stick as one sign as two, and takes nothing away from it by
// that name, or gives it no other.
func (h *heldFolder) ownName(name string, err error) string {
	if !errors.Is(err, fs.ErrNotExist) || !h.there(name) {
		return ""
	}
	if own := filepath.Base(diskSpelling(h.at(name))); own != name && foldPath(own) == foldPath(name) {
		return own
	}
	return ""
}

// removeAll takes away a thing with all that's in it: what Chimera made itself, or has copied and looked over.
func (h *heldFolder) removeAll(name string) error {
	st, err := h.lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.IsDir() {
		in, err := h.folder(name)
		if err != nil {
			return err
		}
		defer in.close()
		if st.Mode().Perm()&0o300 != 0o300 { // nothing can be taken out of one that can't be written
			_ = in.self.Chmod(st.Mode().Perm() | 0o700)
		}
		names, err := in.names()
		if err != nil {
			return err
		}
		for _, n := range names {
			if e := in.removeAll(n); err == nil {
				err = e
			}
		}
		if err != nil {
			return err
		}
	}
	return h.remove(name)
}

// put gives a thing in this folder a place in another one, which nothing may have.
func (h *heldFolder) put(name string, to *heldFolder, as string) error {
	st, err := h.lstat(name)
	if err != nil {
		return err
	}
	if there, err := to.lstat(as); err == nil {
		if !os.SameFile(st, there) {
			return fs.ErrExist
		}
		return h.rename(name, to, as) // only its capitals change
	}
	switch { // something empty of its own takes the name first
	case !st.IsDir():
		var f *os.File
		if f, err = to.create(as, 0o600); err == nil {
			f.Close()
		}
	case runtime.GOOS != "windows": // there a folder is never put over another
		err = to.mkdir(as, 0o700)
	}
	if err != nil {
		return err
	}
	if err := h.rename(name, to, as); err != nil {
		if there, e := to.lstat(as); e == nil && (there.IsDir() || there.Size() == 0) {
			to.remove(as) // the empty thing that held its place
		}
		return err
	}
	to.datedAs(as, st.Size(), st.ModTime())
	return nil
}

// datedAs gives a file in the folder the date it had. With every new name macOS gives one on a FAT disk, a camera's card
// or a small stick, the day's.
func (h *heldFolder) datedAs(name string, size int64, at time.Time) {
	st, err := h.lstat(name)
	if err != nil || h.root == nil || !st.Mode().IsRegular() || st.Size() != size || st.ModTime().Equal(at) || !datesNames(h.dir) {
		return
	}
	if f, err := h.open(name); err == nil {
		setTime(f, at)
		f.Close()
	}
}

// each goes through a thing in the folder and all that's in it: visit gets each with the open folder it's in, its name
// there and its path in the thing ("" for the thing itself). fs.SkipDir from it leaves a folder out.
func (h *heldFolder) each(name string, visit func(in *heldFolder, name, rel string, st fs.FileInfo) error) error {
	return h.eachIn(name, "", visit)
}

func (h *heldFolder) eachIn(name, rel string, visit func(in *heldFolder, name, rel string, st fs.FileInfo) error) error {
	st, err := h.lstat(name)
	if err != nil {
		return err
	}
	if err := visit(h, name, rel, st); err != nil || !st.IsDir() {
		if errors.Is(err, fs.SkipDir) {
			return nil
		}
		return err
	}
	in, err := h.folder(name)
	if err != nil {
		return err
	}
	defer in.close()
	names, err := in.names()
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := in.eachIn(n, pathIn(rel, n), visit); err != nil {
			return err
		}
	}
	return nil
}

func pathIn(rel, name string) string {
	if rel == "" {
		return name
	}
	return rel + "/" + name
}

// names are what's in the folder, in order.
func (h *heldFolder) names() ([]string, error) {
	f, err := h.root.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	names, err := f.Readdirnames(-1)
	slices.Sort(names)
	return names, err
}

// ---------- a file by more than its name ----------

// fileNote is what a file or a folder is known by beside its name.
type fileNote struct {
	Dir  bool      `json:"dir,omitempty"`
	Size int64     `json:"size,omitempty"`
	Time time.Time `json:"time,omitzero"` // when it was saved last
	No   uint64    `json:"no,omitempty"`  // its number on its disk (0: that gives none)
	Born time.Time `json:"born,omitzero"` // when it was made (zero: the system doesn't say)
}

func (h *heldFolder) noteOf(st fs.FileInfo) fileNote {
	n := fileNote{Dir: st.IsDir(), Born: bornAt(st)}
	if h.numbered {
		n.No = numberOnDisk(st)
	}
	if !n.Dir { // a folder's change with what's in it
		n.Size, n.Time = st.Size(), st.ModTime()
	}
	return n
}

// noteAt is the note of what's at a real path (nil: nothing is, or it can't be looked at).
func noteAt(full string) *fileNote {
	h, err := holdFolder(filepath.Dir(full))
	if err != nil {
		return nil
	}
	defer h.close()
	st, err := h.lstat(filepath.Base(full))
	if err != nil {
		return nil
	}
	n := h.noteOf(st)
	return &n
}

// same says whether something is what the note is of, and nobody has saved it since.
func (n fileNote) same(st fs.FileInfo) bool {
	if n.Dir != st.IsDir() || !n.Dir && n.Size != st.Size() {
		return false
	}
	if !n.Dir && n.Size == 0 { // a stick gives an empty file another number and time as it gets another name
		return true
	}
	return (n.No == 0 || n.No == numberOnDisk(st)) && (n.Dir || n.Time.Equal(st.ModTime()))
}

// isIt says whether something is what the note is of, whatever was done to it since: by its number, by when it was
// made, which a program that saves a file as a new one keeps, or for a file by its size and time.
func (n fileNote) isIt(st fs.FileInfo) bool {
	switch {
	case n.Dir != st.IsDir():
		return false
	case n.No != 0 && n.No == numberOnDisk(st), !n.Born.IsZero() && n.Born.Equal(bornAt(st)):
		return true
	case n.Dir:
		return n.No == 0 && n.Born.IsZero()
	}
	return n.Size == st.Size() && n.Time.Equal(st.ModTime())
}
