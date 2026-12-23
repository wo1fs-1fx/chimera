package main

// The moves, copies, zips and unzips organize_files makes (engine_tools_files.go). Each puts a thing only where
// nothing is: a name is taken first by something empty of its own, so not even a file that came to be there a
// moment ago is written over. What takes a while is made under a name of its own beside its place, and gets its
// name once it's whole; stopped or failed, it's gone again.

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const (
	treeMax     = 200_000 // files of a folder looked at, for its size
	treeTime    = 8 * time.Second
	unzipMax    = 100_000 // files taken out of one archive
	diskKeep    = 500 << 20
	partSuffix  = ".chimera-part"
	copyStretch = 32 << 20
)

// partName is the hidden name a thing has beside its place until it's whole.
func partName(to string) string {
	base := filepath.Base(to)
	if len(base) > 180 {
		base = strings.ToValidUTF8(base[:180], "")
	}
	return filepath.Join(filepath.Dir(to), "."+base+"."+randomID(3)+partSuffix)
}

// putAt gives a thing its place, which nothing may have.
func putAt(from, to string) error {
	st, err := os.Lstat(from)
	if err != nil {
		return err
	}
	if there, err := os.Lstat(to); err == nil {
		if !os.SameFile(st, there) {
			return fs.ErrExist
		}
		return os.Rename(from, to) // only its capitals change
	}
	rename := os.Rename
	switch {
	case !st.IsDir():
		f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		f.Close()
	case runtime.GOOS != "windows": // there a folder is never put over another
		if err := os.Mkdir(to, 0o700); err != nil {
			return err
		}
		rename = syscall.Rename // os.Rename takes no folder that's there, the empty one just made either
	}
	if err := rename(from, to); err != nil {
		if there, e := os.Lstat(to); e == nil && (there.IsDir() || there.Size() == 0) {
			_ = os.Remove(to) // the empty thing that held its place
		}
		return err
	}
	return nil
}

// otherDisk says whether a move failed because its place is on another disk.
func otherDisk(err error) bool {
	return errors.Is(err, syscall.EXDEV) || runtime.GOOS == "windows" && errors.Is(err, syscall.Errno(17)) // ERROR_NOT_SAME_DEVICE
}

// moveThing moves a file or a folder. To another disk it's copied, looked over, and only then taken away here.
func moveThing(ctx context.Context, from, to string) error {
	err := putAt(from, to)
	if !otherDisk(err) {
		return err
	}
	if err := copyThing(ctx, from, to); err != nil {
		return err
	}
	if err := sameTree(from, to); err != nil {
		os.RemoveAll(to)
		return err
	}
	if err := os.RemoveAll(from); err != nil {
		return fmt.Errorf("it's copied there, but couldn't be taken away here: %s", osWords(err))
	}
	return nil
}

// copyThing copies a file or a folder with everything in it, its dates and what else a Mac keeps with a file.
func copyThing(ctx context.Context, from, to string) error {
	part := partName(to)
	err := errors.ErrUnsupported
	if runtime.GOOS == "darwin" {
		if err = exec.CommandContext(ctx, "/bin/cp", "-Rpc", from, part).Run(); err != nil && ctx.Err() == nil { // a clone, where the disk has them
			os.RemoveAll(part)
			err = exec.CommandContext(ctx, "/bin/cp", "-Rp", from, part).Run()
		}
	}
	if err != nil && ctx.Err() == nil {
		os.RemoveAll(part)
		err = copyTree(ctx, from, part)
	}
	if err == nil {
		err = sameTree(from, part)
	}
	if err == nil {
		err = putAt(part, to)
	}
	if err != nil {
		os.RemoveAll(part)
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return err
}

func copyTree(ctx context.Context, from, to string) error {
	var dates []struct {
		p string
		t time.Time
	}
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		st, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			dates = append(dates, struct {
				p string
				t time.Time
			}{dst, st.ModTime()})
			return os.Mkdir(dst, st.Mode().Perm()|0o700)
		case st.Mode()&fs.ModeSymlink != 0:
			l, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(l, dst)
		case !st.Mode().IsRegular():
			return nil // a socket or a pipe holds nothing
		}
		return copyWhole(ctx, p, dst, st)
	})
	for i := len(dates) - 1; err == nil && i >= 0; i-- { // after what's in them
		_ = os.Chtimes(dates[i].p, dates[i].t, dates[i].t)
	}
	return err
}

func copyWhole(ctx context.Context, from, to string, st fs.FileInfo) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	for err == nil {
		if err = ctx.Err(); err == nil {
			_, err = io.CopyN(out, in, copyStretch)
		}
	}
	if err == io.EOF {
		err = nil
	}
	if e := out.Close(); err == nil {
		err = e
	}
	if err == nil {
		_ = os.Chmod(to, st.Mode().Perm())
		_ = os.Chtimes(to, st.ModTime(), st.ModTime())
	}
	return err
}

// sameTree looks whether a copy has all that's in what it was made from, each file as big.
func sameTree(a, b string) error {
	return filepath.WalkDir(a, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(a, p)
		was, err := d.Info()
		if err != nil {
			return err
		}
		if !was.IsDir() && !was.Mode().IsRegular() && was.Mode()&fs.ModeSymlink == 0 {
			return nil
		}
		is, err := os.Lstat(filepath.Join(b, rel))
		if err != nil || is.Mode().Type() != was.Mode().Type() || was.Mode().IsRegular() && is.Size() != was.Size() {
			return errors.New("the copy isn't whole")
		}
		return nil
	})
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
	t.whole = true
	err = filepath.WalkDir(p, func(full string, d fs.DirEntry, err error) error {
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
		if err != nil || d.IsDir() || d.Name() == ".DS_Store" { // Finder's own, there as soon as a folder is opened
			return nil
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

// zipInto makes a zip. leave says whether a file stays out of it (one that holds keys); left counts those.
func zipInto(ctx context.Context, things []zipThing, to string, leave func(full string) bool, say func(done int)) (files, left int, err error) {
	part := partName(to)
	f, err := os.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, 0, err
	}
	z := zip.NewWriter(f)
	for _, x := range things {
		err = filepath.WalkDir(x.full, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.Name() == ".DS_Store" || strings.HasSuffix(d.Name(), partSuffix) {
				return nil
			}
			if leave(p) {
				left++
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			st, err := d.Info()
			if err != nil {
				return err
			}
			if !d.IsDir() && !st.Mode().IsRegular() {
				return nil // a link leads elsewhere, and stays out
			}
			rel, _ := filepath.Rel(x.full, p)
			h, err := zip.FileInfoHeader(st)
			if err != nil {
				return err
			}
			h.Name = path.Join(x.name, filepath.ToSlash(rel))
			if d.IsDir() {
				h.Name += "/"
				_, err = z.CreateHeader(h)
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
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			for err == nil {
				if err = ctx.Err(); err == nil {
					_, err = io.CopyN(w, in, copyStretch)
				}
			}
			if err != io.EOF {
				return err
			}
			if files++; say != nil && files%50 == 0 {
				say(files)
			}
			return nil
		})
		if err != nil {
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
		err = putAt(part, to)
	}
	if err != nil {
		os.Remove(part)
	}
	return files, left, err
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
func eachEntry(full string, first func(files int, bytes int64) error, visit func(archiveEntry) error) error {
	kind := archiveKind(filepath.Base(full))
	if kind == "" {
		if head := readHead(full, 4); string(head) != "PK\x03\x04" {
			return errZipKind
		}
		kind = ".zip"
	}
	if kind == ".zip" {
		z, err := openZipFile(full)
		if err != nil {
			if errors.Is(err, errDocBroken) || errors.Is(err, zip.ErrFormat) {
				return errZipBad
			}
			return err
		}
		defer z.Close()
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
	f, err := os.Open(full)
	if err != nil {
		return err
	}
	defer f.Close()
	var r io.Reader = f
	switch kind {
	case ".tar.gz", ".tgz":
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
	if strings.HasPrefix(name, "/") || len(name) > 1 && name[1] == ':' || !utf8.ValidString(name) || len(name) > 4000 {
		return ""
	}
	var out []string
	for _, p := range strings.Split(name, "/") {
		switch {
		case p == "" || p == ".":
			continue
		case p == ".." || len(p) > 250 || strings.ContainsFunc(p, func(r rune) bool { return r < 0x20 || r == 0x7f || r == ':' && runtime.GOOS != "linux" }):
			return ""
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
	tops  []string // the names at its top
	left  []string // what stayed in it: links, names no disk takes, notes files
}

// unpackInto takes an archive's files out into a folder that's there and empty. refuse says why a name isn't
// taken out ("" for one that is).
func unpackInto(ctx context.Context, archive, dir string, room int64, refuse func(name string) string, say func(done int)) (u unpacked, err error) {
	tops := map[string]bool{}
	leave := func(name, why string) {
		if len(u.left) < 200 {
			u.left = append(u.left, shortLine(name, 80)+" ("+why+")")
		}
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
		if e.link {
			leave(name, "a link")
			return nil
		}
		if why := refuse(name); why != "" && !e.dir {
			leave(name, why)
			return nil
		}
		top, _, _ := strings.Cut(name, "/")
		full := filepath.Join(dir, filepath.FromSlash(name))
		if e.dir {
			if err := os.MkdirAll(full, 0o755); err != nil {
				leave(name, "a file has its name")
				return nil
			}
			if !tops[top] {
				tops[top], u.tops = true, append(u.tops, top)
			}
			return nil
		}
		if u.files++; u.files > unzipMax {
			return fmt.Errorf("it holds over %s files, the most Chimera unpacks", fmtNum(unzipMax))
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			leave(name, "a file has its folder's name")
			return nil
		}
		r, err := e.open()
		if err != nil {
			return errZipBad
		}
		defer r.Close()
		perm := fs.FileMode(0o644)
		if e.mode&0o100 != 0 {
			perm = 0o755
		}
		f, err := os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
		if errors.Is(err, fs.ErrExist) { // two of one name, or names a Mac takes for one
			full, err = unusedName(full, func(p string) bool { _, e := os.Lstat(p); return e == nil })
			if err == nil {
				f, err = os.OpenFile(full, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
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
			k, err = r.Read(buf)
			if n += int64(k); n > e.size && kindOfZip(archive) || u.bytes+n > room {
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
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return err
		}
		if !e.at.IsZero() && e.at.Year() > 1980 {
			_ = os.Chtimes(full, e.at, e.at)
		}
		u.bytes += n
		if !tops[top] {
			tops[top], u.tops = true, append(u.tops, top)
		}
		if say != nil && u.files%50 == 0 {
			say(u.files)
		}
		return nil
	})
	if err == nil && u.files == 0 && len(u.tops) == 0 {
		err = errors.New("there's nothing in it to take out")
	}
	return u, err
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

// keepQuarantine marks what came out of a file from the internet as from there too, so macOS looks at a program
// among it before it starts.
func keepQuarantine(ctx context.Context, from, to string) {
	if runtime.GOOS != "darwin" {
		return
	}
	mark, err := exec.CommandContext(ctx, "/usr/bin/xattr", "-p", "com.apple.quarantine", from).Output()
	if m := strings.TrimSpace(string(mark)); err == nil && m != "" {
		_ = exec.CommandContext(ctx, "/usr/bin/xattr", "-r", "-w", "com.apple.quarantine", m, to).Run()
	}
}
