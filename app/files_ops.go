package main

// The moves, copies, zips and unzips organize_files makes (engine_tools_files.go). Each puts a thing only where
// nothing is: a name is taken first by something empty of its own, so not even a file that came to be there a
// moment ago is written over. What takes a while is made under a name of its own beside its place, and gets its
// name once it's whole; stopped or failed, it's gone again. The folders they work in are kept open meanwhile, and
// none that a link leads to by then is gone into (files_held.go).

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	treeMax     = 200_000 // files of a folder looked at, for its size
	treeTime    = 8 * time.Second
	unzipMax    = 100_000   // files taken out of one archive
	diskKeep    = 500 << 20 // what stays free on the computer's own disk
	partSuffix  = ".chimera-part"
	copyStretch = 32 << 20
)

// findersOwn says whether a name is of what the Finder leaves in every folder it has shown, or what a stick keeps beside
// that.
func findersOwn(name string) bool { return name == ".DS_Store" || name == "._.DS_Store" }

// besideAnother says whether a file in the folder is a part of the one it's named after: a stick (FAT, ExFAT) has no room
// for a file's marks, so macOS keeps them there as ._ and its name, reads and writes them as that file's own, and takes
// them along. A file of its person's may have such a name too; it doesn't begin as those do (AppleDouble).
func (h *heldFolder) besideAnother(name string) bool {
	of, ok := strings.CutPrefix(name, "._")
	if !ok || !h.there(of) || !marksBeside(h.dir) {
		return false
	}
	f, err := h.open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	var head [4]byte
	_, err = io.ReadFull(f, head[:])
	return err == nil && string(head[:]) == "\x00\x05\x16\x07"
}

// empty says whether nothing but the Finder's own is in the folder. clear takes that away, so that the folder can go.
func (h *heldFolder) empty(clear bool) (bool, error) {
	names, err := h.names()
	if err != nil || slices.ContainsFunc(names, func(n string) bool { return !findersOwn(n) }) {
		return false, err
	}
	for _, n := range names {
		if clear && err == nil {
			if err = h.remove(n); errors.Is(err, fs.ErrNotExist) { // the one beside it has gone with it
				err = nil
			}
		}
	}
	return true, err
}

// partName is the hidden name a thing has beside its place until it's whole.
func partName(name string) string {
	if len(name) > 180 {
		name = strings.ToValidUTF8(name[:180], "")
	}
	return "." + name + "." + randomID(3) + partSuffix
}

// between holds the folders two paths are in while do is at it.
func between(from, to string, do func(in *heldFolder, name string, out *heldFolder, as string) error) error {
	in, err := holdFolder(filepath.Dir(from))
	if err != nil {
		return err
	}
	defer in.close()
	out, err := holdFolder(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer out.close()
	return do(in, filepath.Base(from), out, filepath.Base(to))
}

// otherDisk says whether a move failed because its place is on another disk.
func otherDisk(err error) bool {
	return errors.Is(err, syscall.EXDEV) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(17)) // ERROR_NOT_SAME_DEVICE
}

// moveThing moves a file or a folder.
func moveThing(ctx context.Context, from, to string) error {
	return between(from, to, func(in *heldFolder, name string, out *heldFolder, as string) error {
		err := in.put(name, out, as)
		if otherDisk(err) {
			return moveFar(ctx, in, name, out, as)
		}
		return err
	})
}

// staysToo is a move to another disk that left something where the thing was. All of it: then it's a copy now. Or some
// of it, and then the new one is the only whole one.
type staysToo struct {
	why  string
	some bool
}

func (e *staysToo) Error() string {
	if e.some {
		return "it's there, but some of it couldn't be taken away here: " + e.why
	}
	return "it's copied there, but couldn't be taken away here: " + e.why
}

// moveFar moves a thing to another disk: it's copied there, and only then taken away here. First it gets a hidden
// name, by which nobody saves it any more, and is looked over once more: what was saved while it was copied would
// be lost with it, and one with a locked file in it would go only in part.
func moveFar(ctx context.Context, in *heldFolder, name string, out *heldFolder, as string) error {
	was, err := copyIn(ctx, in, name, out, as)
	if err != nil {
		return err
	}
	aside := partName(name)
	if err := in.put(name, in, aside); err != nil {
		return &staysToo{why: osWords(err)}
	}
	if err = in.stillAs(aside, was); err == nil {
		if err = in.removeAll(aside); err == nil {
			return nil
		}
		err = &staysToo{osWords(err), in.stillAs(aside, was) != nil}
	}
	var too *staysToo
	if !errors.As(err, &too) {
		_ = out.removeAll(as)
	}
	if e := in.put(aside, in, name); e != nil && in.there(aside) {
		called := fmt.Sprintf(", and it's called `%s` there now", aside)
		if too == nil {
			return fmt.Errorf("%w%s", err, called)
		}
		too.why += called
	}
	return err
}

var errSavedMeanwhile = errors.New("it was changed while it was being copied: try it again")

// stillAs says whether a thing is as it was when it was copied, and can be taken away whole.
func (h *heldFolder) stillAs(name string, was map[string]fileNote) error {
	n, locked := 0, ""
	err := h.each(name, func(in *heldFolder, name, rel string, st fs.FileInfo) error {
		if isLocked(st) && locked == "" {
			locked = firstNonEmpty(rel, "it")
		}
		if findersOwn(name) || in.besideAnother(name) { // there as soon as a folder is opened, or changed as a file is
			return nil
		}
		if w, ok := was[rel]; !ok || !w.same(st) {
			return errSavedMeanwhile
		}
		n++
		return nil
	})
	switch {
	case err != nil:
		return err
	case n != len(was):
		return errSavedMeanwhile
	case locked != "":
		return &staysToo{why: locked + " is locked"}
	}
	return nil
}

// copyThing copies a file or a folder with everything in it, its dates and what else a Mac keeps with a file.
func copyThing(ctx context.Context, from, to string) error {
	return between(from, to, func(in *heldFolder, name string, out *heldFolder, as string) error {
		_, err := copyIn(ctx, in, name, out, as)
		return err
	})
}

// copyIn copies a thing into another folder. was is each thing in it as it was then, by its path in it.
func copyIn(ctx context.Context, in *heldFolder, name string, out *heldFolder, as string) (was map[string]fileNote, err error) {
	part := partName(as)
	was = map[string]fileNote{}
	if err = copyTo(ctx, in, name, out, part, "", was); err == nil {
		err = out.put(part, out, as)
	}
	if err != nil {
		_ = out.removeAll(part)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}
	return was, err
}

func copyTo(ctx context.Context, in *heldFolder, name string, out *heldFolder, as, rel string, was map[string]fileNote) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	st, err := in.lstat(name)
	if err != nil {
		return err
	}
	if !findersOwn(name) {
		was[rel] = in.noteOf(st)
	}
	switch {
	case st.Mode()&fs.ModeSymlink != 0:
		return linkIn(in, name, out, as)
	case st.Mode().IsRegular():
		return copyOne(ctx, in, name, out, as, rel, was)
	case !st.IsDir():
		return nil // a socket or a pipe holds nothing
	}
	from, err := in.folder(name)
	if err != nil {
		return err
	}
	defer from.close()
	if err := out.mkdir(as, 0o700); err != nil {
		return err
	}
	to, err := out.folder(as)
	if err != nil {
		return err
	}
	defer to.close()
	names, err := from.names()
	if err != nil {
		return err
	}
	// What's a part of a file comes with it. One that lies in a folder of the Mac's by itself goes first: a stick takes the
	// name for its file's marks as soon as that one is there.
	names = slices.DeleteFunc(names, from.besideAnother)
	slices.SortStableFunc(names, func(a, b string) int {
		first := map[bool]int{true: 0, false: 1}
		return first[strings.HasPrefix(a, "._")] - first[strings.HasPrefix(b, "._")]
	})
	for _, n := range names {
		if err := copyTo(ctx, from, n, to, n, pathIn(rel, n), was); err != nil {
			return err
		}
	}
	likeIt(from.self, to.self, st, st.Mode().Perm()) // once all that's in it is there: its date
	return nil
}

// copyOne copies one file, as a clone where the disk has them.
func copyOne(ctx context.Context, in *heldFolder, name string, out *heldFolder, as, rel string, was map[string]fileNote) error {
	from, err := in.open(name)
	if err != nil {
		return err
	}
	defer from.Close()
	st, err := from.Stat()
	if err != nil {
		return err
	}
	if inCloudOnly(st) || cloneFile(from, out, as) != nil { // what's only in the cloud is fetched by reading it
		to, err := out.create(as, 0o600)
		if err != nil {
			return err
		}
		if err = copyBytes(ctx, to, from); err == nil {
			likeIt(from, to, st, st.Mode().Perm())
		}
		if e := to.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		dated(out.at(as), st.ModTime())
	}
	unlock(out, as) // a clone is locked where its file is, and could neither get its name nor be taken away
	now, e1 := from.Stat()
	is, e2 := out.lstat(as)
	if err := errors.Join(e1, e2); err != nil {
		return err
	}
	n := in.noteOf(st)
	if !n.same(now) || is.Size() != st.Size() {
		return errSavedMeanwhile
	}
	if !findersOwn(name) {
		was[rel] = n
	}
	return nil
}

func copyBytes(ctx context.Context, to io.Writer, from io.Reader) (err error) {
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, err = io.CopyN(to, from, copyStretch)
		}
	}
	if err == io.EOF {
		err = nil
	}
	return err
}

// roomOn is how much may still be put on the disk a folder is on: what's free there, less what the computer needs to go
// on; a stick or another disk keeps a tenth of it at most.
func roomOn(dir string) int64 {
	free := diskFreeBytes(dir)
	if free <= 0 {
		return 1 << 40 // it doesn't say
	}
	keep := int64(diskKeep)
	if otherDevice(homeDir(), dir) {
		keep = min(keep, free/10)
	}
	return max(free-keep, 0)
}

// treeOf is how much a file or a folder holds, and when a file in it was changed last. whole: all of it was looked at.
type treeOf struct {
	files  int
	bytes  int64
	newest time.Time
	whole  bool
}

// lookOver adds up what a file or a folder holds. see may be nil; it's shown each thing, and says why to stop.
func lookOver(ctx context.Context, p string, see func(full string, d fs.DirEntry) error) (t treeOf, err error) {
	until, n := time.Now().Add(treeTime), 0
	beside := sync.OnceValue(func() bool { return marksBeside(p) })
	t.whole = true
	err = walkDir(p, func(full string, d fs.DirEntry, err error) error {
		if err != nil {
			t.whole = false
			return nil // a folder that can't be looked in is counted as it is
		}
		if n++; n > treeMax || n%512 == 0 && (time.Now().After(until) || ctx.Err() != nil) {
			t.whole = false
			return fs.SkipAll
		}
		if see != nil {
			if err := see(full, d); err != nil {
				return err
			}
		}
		st, err := d.Info()
		if err != nil || d.IsDir() || findersOwn(d.Name()) { // there as soon as a folder is opened
			return nil
		}
		if of, ok := strings.CutPrefix(d.Name(), "._"); ok && beside() && fileOrDir(filepath.Join(filepath.Dir(full), of)) {
			return nil // a part of that one (besideAnother), and changed as soon as it's opened
		}
		if t.files, t.bytes = t.files+1, t.bytes+st.Size(); st.ModTime().After(t.newest) {
			t.newest = st.ModTime()
		}
		return nil
	})
	return t, err
}

// ---------- zip ----------

// zipThing is a file or a folder to go in a zip, and its name there.
type zipThing struct{ full, name string }

// zipInto makes a zip. leave says whether a file or a folder stays out of it: f is the file, open (nil for a folder).
func zipInto(ctx context.Context, things []zipThing, to string, leave func(full string, f *os.File) bool, say func(done int)) (files int, err error) {
	out, err := holdFolder(filepath.Dir(to))
	if err != nil {
		return 0, err
	}
	defer out.close()
	part := partName(filepath.Base(to))
	f, err := out.create(part, 0o644)
	if err != nil {
		return 0, err
	}
	z := zip.NewWriter(f)
	add := func(in *heldFolder, name, as string, st fs.FileInfo) error {
		h, err := zip.FileInfoHeader(st)
		if err != nil {
			return err
		}
		h.Name = as
		if st.IsDir() {
			h.Name += "/"
			_, err = z.CreateHeader(h)
			return err
		}
		from, err := in.open(name)
		if err != nil {
			return err
		}
		defer from.Close()
		if leave(in.at(name), from) {
			return nil
		}
		if _, err := from.Seek(0, io.SeekStart); err != nil { // leave has read some of it
			return err
		}
		h.Method = zip.Deflate
		if packedAlready[strings.ToLower(path.Ext(h.Name))] {
			h.Method = zip.Store
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		if err := copyBytes(ctx, w, from); err != nil {
			return err
		}
		if files++; say != nil && files%50 == 0 {
			say(files)
		}
		return nil
	}
	for _, x := range things {
		var in *heldFolder
		if in, err = holdFolder(filepath.Dir(x.full)); err != nil {
			break
		}
		err = in.each(filepath.Base(x.full), func(in *heldFolder, name, rel string, st fs.FileInfo) error {
			switch {
			case ctx.Err() != nil:
				return ctx.Err()
			case findersOwn(name) || in.besideAnother(name) || strings.HasSuffix(name, partSuffix):
				return nil
			case st.IsDir() && leave(in.at(name), nil):
				return fs.SkipDir
			case !st.IsDir() && !st.Mode().IsRegular():
				leave(in.at(name), nil)
				return nil // a link leads elsewhere, and stays out
			}
			return add(in, name, path.Join(x.name, rel), st)
		})
		if in.close(); err != nil {
			break
		}
	}
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && files == 0 {
		err = errors.New("there's no file in it")
	}
	if err == nil {
		err = out.put(part, out, filepath.Base(to))
	}
	if err != nil {
		_ = out.remove(part)
	}
	return files, err
}

// packedAlready are files that don't get smaller in a zip.
var packedAlready = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".gif": true, ".webp": true, ".heic": true, ".avif": true, ".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true,
	".mp4": true, ".mov": true, ".m4v": true, ".mkv": true, ".webm": true, ".zip": true, ".gz": true, ".7z": true, ".rar": true, ".docx": true, ".xlsx": true, ".pptx": true, ".epub": true, ".pdf": true}

// ---------- unzip ----------

// archiveEntry is a file or a folder in an archive.
type archiveEntry struct {
	name string
	dir  bool
	link bool
	size int64
	mode fs.FileMode
	at   time.Time
	open func() (io.ReadCloser, error)
}

var (
	errZipLocked = errors.New("it's locked with a password, which Chimera doesn't open")
	errZipKind   = errors.New("Chimera unpacks .zip, .tar, .tar.gz and .tar.bz2 files")
	errZipBad    = errors.New("it's damaged, or not whole")
)

// archiveKind is the ending of an archive Chimera unpacks, "" for any other file.
func archiveKind(name string) string {
	low := strings.ToLower(name)
	for _, e := range []string{".tar.gz", ".tgz", ".tar.bz2", ".tbz2", ".tar", ".zip"} {
		if strings.HasSuffix(low, e) && len(low) > len(e) {
			return e
		}
	}
	return ""
}

// eachEntry goes through what's in an archive, in order. A zip's list is read first, and first is given how many
// files it says there are and how big.
func eachEntry(f *os.File, first func(files int, bytes int64) error, visit func(archiveEntry) error) error {
	kind := archiveKind(filepath.Base(f.Name()))
	if kind == "" {
		head := make([]byte, 4)
		if _, err := f.ReadAt(head, 0); err != nil || string(head) != "PK\x03\x04" {
			return errZipKind
		}
		kind = ".zip"
	}
	if kind == ".zip" {
		z, err := zipIn(f)
		if err != nil {
			if errors.Is(err, errDocBroken) || errors.Is(err, zip.ErrFormat) {
				return errZipBad
			}
			return err
		}
		n, bytes := 0, int64(0)
		for _, f := range z.File {
			if f.Flags&1 != 0 {
				return errZipLocked
			}
			if !f.FileInfo().IsDir() {
				n++
				bytes += int64(min(f.UncompressedSize64, 1<<50))
			}
		}
		if err := first(n, bytes); err != nil {
			return err
		}
		for _, f := range z.File {
			st := f.FileInfo()
			err := visit(archiveEntry{name: zipName(f), dir: st.IsDir() || strings.HasSuffix(f.Name, "/"), link: !st.IsDir() && !st.Mode().IsRegular(), size: int64(min(f.UncompressedSize64, 1<<50)), mode: st.Mode(), at: f.Modified, open: f.Open})
			if err != nil {
				return err
			}
		}
		return nil
	}
	var r io.Reader = f
	switch kind {
	case ".tar.gz", ".tgz":
		var err error
		if r, err = gzip.NewReader(f); err != nil {
			return errZipBad
		}
	case ".tar.bz2", ".tbz2":
		r = bzip2.NewReader(f)
	}
	t := tar.NewReader(r)
	for n := 0; ; n++ {
		h, err := t.Next()
		if err == io.EOF && n > 0 {
			return nil
		}
		if err != nil {
			return errZipBad
		}
		kind := h.Typeflag
		if kind == tar.TypeXGlobalHeader {
			continue
		}
		e := archiveEntry{name: h.Name, dir: kind == tar.TypeDir, link: kind != tar.TypeDir && kind != tar.TypeReg, size: h.Size, mode: h.FileInfo().Mode(), at: h.ModTime, open: func() (io.ReadCloser, error) { return io.NopCloser(t), nil }}
		if err := visit(e); err != nil {
			return err
		}
	}
}

// safeEntry is an entry's path as it's put on the disk: never out of its folder ("" for one that would leave it,
// or whose name can't be used).
func safeEntry(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if strings.HasPrefix(name, "/") || runtime.GOOS == "windows" && len(name) > 1 && name[1] == ':' || !utf8.ValidString(name) || len(name) > 4000 {
		return ""
	}
	var out []string
	for _, p := range strings.Split(name, "/") {
		switch {
		case p == "" || p == ".":
			continue
		case p == ".." || len(p) > 250 || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ':' && runtime.GOOS == "windows" }):
			return "" // (a Mac's Finder shows a colon as a slash: "Rent 12/23.pdf")
		case runtime.GOOS == "windows" && (strings.ContainsAny(p, `<>"|?*`) || strings.TrimRight(p, ". ") != p || windowsNames[strings.ToLower(strings.SplitN(p, ".", 2)[0])]):
			return ""
		}
		out = append(out, p)
	}
	return strings.Join(out, "/")
}

// windowsNames are names Windows keeps for itself.
var windowsNames = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true, "com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// unpacked is what came out of an archive.
type unpacked struct {
	files int
	bytes int64
	tops  []string   // the names at its top
	left  []stayedIn // what stayed in it
	runs  int        // files that say they're programs: none is made one here
}

// stayedIn is a file that stayed in its archive, or a hidden folder with n files.
type stayedIn struct {
	name, why string
	n         int
}

// leftWords says how many files stayed in an archive, and which: "3 files stayed in the zip: ...".
func (u *unpacked) leftWords() string {
	n, names := 0, []string{}
	for _, l := range u.left {
		if n += l.n; len(names) < 5 {
			s := shortLine(l.name, 80) + " (" + l.why
			if l.n > 1 {
				s += ", " + countOf(l.n, "file", "files")
			}
			names = append(names, s+")")
		}
	}
	if n == 0 {
		return ""
	}
	return countOf(n, "file", "files") + " stayed in the zip: " + strings.Join(names, ", ")
}

const quarantineMark = "com.apple.quarantine"

// unpackInto takes an archive's files out into a folder with nothing in it. refuse says why one isn't taken out ("" for
// one that is): asked by its name alone, then with its first bytes. What comes out of a file from the internet is
// marked as from there too, so macOS looks at a program among it before it starts.
func unpackInto(ctx context.Context, archive *os.File, dir *heldFolder, room int64, refuse func(name string, head []byte) string, say func(done int)) (u unpacked, err error) {
	mark, marked := fileAttr(archive, quarantineMark)
	tops, made, stayed := map[string]bool{}, map[string]bool{}, map[string]int{}
	leave := func(name, why string) {
		i, ok := stayed[name]
		if !ok {
			i, stayed[name] = len(u.left), len(u.left)
			u.left = append(u.left, stayedIn{name: name, why: why})
		}
		u.left[i].n++
	}
	top := func(name string) {
		if t, _, _ := strings.Cut(name, "/"); !tops[t] {
			tops[t], u.tops = true, append(u.tops, t)
		}
	}
	folders := func(rel string) bool { // the folders to one, made where they aren't there
		if rel == "." || made[rel] {
			return true
		}
		for i := 0; i <= len(rel); i++ {
			if at := rel[:i]; (i == len(rel) || rel[i] == '/') && !made[at] {
				if dir.root.Mkdir(at, 0o755) != nil {
					if st, err := dir.root.Lstat(at); err != nil || !st.IsDir() {
						return false
					}
				} else if f, err := dir.root.Open(at); err == nil {
					if marked {
						_ = setFileAttr(f, quarantineMark, mark)
					}
					f.Close()
				}
				made[at] = true
			}
		}
		return true
	}
	if marked {
		_ = setFileAttr(dir.self, quarantineMark, mark)
	}
	buf := make([]byte, 1<<20)
	err = eachEntry(archive, func(files int, bytes int64) error {
		if files > unzipMax {
			return fmt.Errorf("it holds %s files, and %s is the most Chimera unpacks", fmtNum(files), fmtNum(unzipMax))
		}
		if bytes > room {
			return fmt.Errorf("it's %s unpacked, and there's room for %s", humanBytes(bytes), humanBytes(room))
		}
		return nil
	}, func(e archiveEntry) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if macFork(e.name) {
			return nil
		}
		name := safeEntry(e.name)
		if name == "" {
			if e.dir && strings.Trim(e.name, "./\\") == "" { // the archive's own top
				return nil
			}
			leave(e.name, "its name can't be used here")
			return nil
		}
		if part := hiddenIn(name); part != "" {
			if !e.dir {
				leave(part, "hidden")
			}
			return nil
		}
		if e.link {
			leave(name, "a link")
			return nil
		}
		if why := refuse(name, nil); why != "" && !e.dir {
			leave(name, why)
			return nil
		}
		if e.dir {
			if !folders(name) {
				leave(name, "a file has its name")
				return nil
			}
			top(name)
			return nil
		}
		if u.files >= unzipMax {
			return fmt.Errorf("it holds over %s files, the most Chimera unpacks", fmtNum(unzipMax))
		}
		r, err := e.open()
		if err != nil {
			return errZipBad
		}
		defer r.Close()
		in := bufio.NewReaderSize(r, 64<<10)
		if e.size < keysMax {
			head, _ := in.Peek(64 << 10)
			if why := refuse(name, head); why != "" {
				leave(name, why)
				return nil
			}
		}
		if !folders(path.Dir(name)) {
			leave(name, "a file has its folder's name")
			return nil
		}
		const how = os.O_CREATE | os.O_EXCL | os.O_WRONLY
		f, err := dir.root.OpenFile(name, how, 0o644)
		if errors.Is(err, fs.ErrExist) { // two of one name, or names a Mac takes for one
			as, e := unusedName(name, func(p string) bool { _, e := dir.root.Lstat(p); return e == nil })
			if err = e; err == nil {
				name = filepath.ToSlash(as)
				f, err = dir.root.OpenFile(name, how, 0o644)
			}
		}
		if err != nil {
			return err
		}
		n := int64(0)
		for err == nil {
			if err = ctx.Err(); err != nil {
				break
			}
			var k int
			k, err = in.Read(buf)
			if n += int64(k); n > e.size && kindOfZip(archive.Name()) || u.bytes+n > room {
				err = errors.New("more comes out of it than it says it holds, so it was stopped")
				break
			}
			if k > 0 {
				if _, e := f.Write(buf[:k]); e != nil {
					err = e
				}
			}
		}
		if err == io.EOF {
			err = nil
		} else if errors.Is(err, zip.ErrChecksum) || errors.Is(err, io.ErrUnexpectedEOF) {
			err = errZipBad
		}
		dates := !e.at.IsZero() && e.at.Year() > 1980
		if marked {
			_ = setFileAttr(f, quarantineMark, mark)
		}
		if dates {
			setTime(f, e.at)
		}
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if dates {
			dated(dir.at(name), e.at)
		}
		if e.mode&0o111 != 0 {
			u.runs++
		}
		u.bytes += n
		top(name)
		if u.files++; say != nil && u.files%50 == 0 {
			say(u.files)
		}
		return nil
	})
	if err == nil && u.files == 0 && (len(u.tops) == 0 || len(u.left) > 0) {
		if err = errors.New("there's nothing in it to take out"); len(u.left) > 0 {
			err = errors.New("nothing came out of it: " + u.leftWords())
		}
	}
	return u, err
}

// hiddenIn is a path up to the first hidden name on it, "" for one with none.
func hiddenIn(name string) string {
	at := 0
	for _, p := range strings.Split(name, "/") {
		if at += len(p); strings.HasPrefix(p, ".") {
			return name[:at]
		}
		at++
	}
	return ""
}

func kindOfZip(archive string) bool { k := archiveKind(archive); return k == "" || k == ".zip" }

// unusedName is a name nothing has: "report.pdf", else "report 2.pdf", "report 3.pdf".
func unusedName(full string, taken func(string) bool) (string, error) {
	if !taken(full) {
		return full, nil
	}
	dir, base := filepath.Split(full)
	ext := ""
	for _, e := range []string{".tar.gz", ".tar.bz2"} {
		if strings.HasSuffix(strings.ToLower(base), e) && len(base) > len(e) {
			ext = base[len(base)-len(e):]
		}
	}
	if ext == "" {
		if ext = filepath.Ext(base); len(ext) > 12 || strings.Contains(ext, " ") || ext == base {
			ext = ""
		}
	}
	stem := strings.TrimSuffix(base, ext)
	for n := 2; n < 10_000; n++ {
		if p := filepath.Join(dir, fmt.Sprintf("%s %d%s", stem, n, ext)); !taken(p) {
			return p, nil
		}
	}
	return "", errors.New("every name like it is taken")
}
