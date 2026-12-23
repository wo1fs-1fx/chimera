package main

// ollama_runtime.go: the files of Chimera's own Ollama (ollama_builtin.go runs it). Which version it
// is, where it comes from and what's in it are pinned in ollama_runtime.txt.
//
// On a Mac it comes inside the app, packed into one file (packaging/ollama.sh makes that), and is
// unpacked once. On Linux and Windows nothing comes with Chimera: it's downloaded from Ollama's own
// release on GitHub, and only onto a computer that has no Ollama at all. Either way it lands in
// <data>/ollama/<version>/: first in a folder beside it, checked there against its pinned hashes, then
// given its name, and a file called .ok last of all. A folder without a right .ok is never used: it's
// what a crash or a full disk left, and it's made again.

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"chimera/zstd"
)

//go:embed ollama_runtime.txt
var ollamaRuntimeList string

// ollamaPins is ollama_runtime.txt, read.
type ollamaPins struct {
	Version  string
	Releases map[string]pinnedFile // Ollama's own files on GitHub, by system ("linux-amd64")
	Mac      []pinnedFile          // everything in the Mac's packed file
}

type pinnedFile struct {
	Path   string
	Size   int64
	SHA256 string
	Mode   os.FileMode
}

var (
	pinVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)
	pinSumRe     = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// readOllamaPins reads the list. A line it can't make sense of is an error, not skipped: a file
// missing from the list would be a file nobody checks.
func readOllamaPins(text string) (ollamaPins, error) {
	p := ollamaPins{Releases: map[string]pinnedFile{}}
	for i, line := range strings.Split(text, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		bad := fmt.Errorf("ollama_runtime.txt, line %d: %q", i+1, line)
		pin := func(name, size, sum string) (pinnedFile, bool) {
			n, err := strconv.ParseInt(size, 10, 64)
			ok := err == nil && n >= 0 && pinSumRe.MatchString(sum) && insideOnly(name)
			return pinnedFile{Path: name, Size: n, SHA256: sum, Mode: 0o644}, ok
		}
		switch {
		case f[0] == "version" && len(f) == 2 && pinVersionRe.MatchString(f[1]):
			p.Version = f[1]
		case f[0] == "release" && len(f) == 5:
			r, ok := pin(f[2], f[3], f[4])
			if !ok || strings.Contains(f[2], "/") {
				return p, bad
			}
			p.Releases[f[1]] = r
		case f[0] == "mac" && len(f) == 5:
			m, ok := pin(f[4], f[2], f[1])
			mode, err := strconv.ParseUint(f[3], 8, 32)
			if !ok || err != nil || mode&^0o777 != 0 {
				return p, bad
			}
			m.Mode = os.FileMode(mode)
			p.Mac = append(p.Mac, m)
		default:
			return p, bad
		}
	}
	if p.Version == "" {
		return p, errors.New("ollama_runtime.txt names no version")
	}
	return p, nil
}

// insideOnly says whether a path from an archive or a list stays in the folder it's unpacked into:
// relative, with forward slashes, no step up, no drive, nothing Clean would change.
func insideOnly(name string) bool {
	return name != "" && name != "." && !strings.ContainsAny(name, "\\:\x00") && !path.IsAbs(name) &&
		path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../")
}

// ollamaRuntime is an Ollama that Chimera can run itself.
type ollamaRuntime struct {
	Version string
	Dir     string // where its server runs
	Exe     string
	Own     bool // Chimera's own; else one that's installed on this computer
}

// ollamaExeName is the name the server's program gets here. Ollama's own app, when it finds the port
// taken, stops every program called "ollama": this one it leaves alone, so a reply isn't cut off.
const ollamaExeName = "chimera-ollama"

// ollamaFetchRoom is what a computer needs free for the download and what it unpacks to.
const ollamaFetchRoom = 6e9

// freeBytesAt is diskFreeBytes (0: not known); tests stand in their own.
var freeBytesAt = diskFreeBytes

// ollamaUnpackMax is far more than a release unpacks to: an archive past it isn't one.
const ollamaUnpackMax = 16 << 30

// ownDir is where Chimera's own Ollama of the pinned version is, or will be.
func (b *builtinOllama) ownDir() string { return filepath.Join(b.root, b.pins.Version) }

// ownExe is its server's program, from ownDir.
func (b *builtinOllama) ownExe() string {
	switch {
	case strings.HasPrefix(b.system, "linux"):
		return filepath.Join("bin", ollamaExeName)
	case strings.HasPrefix(b.system, "windows"):
		return ollamaExeName + ".exe"
	}
	return ollamaExeName
}

// ownMark is what .ok starts with: the version, and the hash of what it was unpacked from (of the
// list, on a Mac), so that a folder made from another list or file is made again.
func (b *builtinOllama) ownMark() string {
	sum := b.pins.Releases[b.system].SHA256
	if strings.HasPrefix(b.system, "darwin") {
		h := sha256.New()
		for _, f := range b.pins.Mac {
			fmt.Fprintln(h, f.SHA256, f.Mode, f.Path)
		}
		sum = hex.EncodeToString(h.Sum(nil))
	}
	return b.pins.Version + " " + sum
}

// packName is the packed file's name for a Mac: it carries its version, so that an update can tell
// whether another computer has it already.
func (p ollamaPins) packName() string { return "ollama-" + p.Version + "-darwin-arm64.tar.xz" }

// ollamaPackAt is the packed Ollama that came with this program, or "": in the Mac app's Resources,
// or beside the program (one built and run by hand).
func ollamaPackAt(exe string, pins ollamaPins) string {
	dir := filepath.Dir(realDir(exe))
	for _, p := range []string{filepath.Join(dir, "..", "Resources", pins.packName()), filepath.Join(dir, pins.packName())} {
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return filepath.Clean(p)
		}
	}
	return ""
}

// ownReady is Chimera's own Ollama, unpacked and whole: its .ok says so, and every file it lists has
// its size. deep reads each file again and checks its hash too, on a Mac (after a start that failed:
// 0.3 s on the Studio).
func (b *builtinOllama) ownReady(deep bool) (ollamaRuntime, bool) {
	dir := b.ownDir()
	rt := ollamaRuntime{Version: b.pins.Version, Dir: dir, Exe: filepath.Join(dir, b.ownExe()), Own: true}
	text, err := os.ReadFile(filepath.Join(dir, ".ok"))
	if err != nil {
		return rt, false
	}
	lines := strings.Split(strings.TrimSpace(string(text)), "\n")
	if lines[0] != b.ownMark() || len(lines) < 2 {
		return rt, false
	}
	for _, l := range lines[1:] {
		size, name, ok := strings.Cut(l, " ")
		n, err := strconv.ParseInt(size, 10, 64)
		if !ok || err != nil || !insideOnly(name) || !sizeIs(filepath.Join(dir, filepath.FromSlash(name)), n) {
			return rt, false
		}
	}
	if deep && strings.HasPrefix(b.system, "darwin") {
		if err := checkPinned(context.Background(), dir, b.pins.Mac); err != nil {
			log.Printf("ollama: Chimera's own isn't whole any more (%v)", err)
			return rt, false
		}
	}
	return rt, sizeIsMore(rt.Exe)
}

func sizeIsMore(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// checkPinned checks a folder against a list: each file there with its size and hash, and nothing
// else in it but .ok.
func checkPinned(ctx context.Context, dir string, files []pinnedFile) error {
	want := map[string]pinnedFile{}
	for _, f := range files {
		want[f.Path] = f
	}
	seen := 0
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		name := filepath.ToSlash(rel)
		if d.IsDir() || name == ".ok" {
			return nil
		}
		f, ok := want[name]
		if !ok || !d.Type().IsRegular() {
			return fmt.Errorf("%s doesn't belong in it", name)
		}
		if !sizeIs(p, f.Size) {
			return fmt.Errorf("%s has another size", name)
		}
		if err := checkSum(p, f.Size, f.SHA256, false); err != nil {
			if errors.As(err, new(errBadDownload)) {
				return fmt.Errorf("%s isn't what it should be", name)
			}
			return err
		}
		seen++
		return nil
	})
	if err == nil && seen != len(want) {
		err = fmt.Errorf("%d of its %d files are there", seen, len(want))
	}
	return err
}

// ---------- what's being got ready, for the page ----------

// ollamaGetting is how far getting Ollama ready is.
type ollamaGetting struct {
	What  string  `json:"what"` // download, or unpack
	Done  int64   `json:"done"`
	Total int64   `json:"total"`
	Rate  float64 `json:"rate,omitempty"` // bytes a second, lately (a download's)
}

// words is that in a line: "Getting Ollama ready: 640 MB of 1.7 GB".
func (g *ollamaGetting) words() string {
	if g == nil || g.What != "download" || g.Total <= 0 {
		return "Getting Ollama ready"
	}
	return "Getting Ollama ready: " + decimalBytes(g.Done) + " of " + decimalBytes(g.Total)
}

// decimalBytes is a size as downloads are given: 640 MB, 1.7 GB.
func decimalBytes(n int64) string {
	if n >= 999_500_000 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%d MB", (n+500_000)/1_000_000)
}

// countReader counts what's read through it.
type countReader struct {
	r    io.Reader
	prog *dlProgress
}

func (c countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.prog.add(int64(n))
	return n, err
}

// ---------- a Mac's: unpacked from the file in the app ----------

// unpackMac unpacks the packed file into ownDir.
func (b *builtinOllama) unpackMac(ctx context.Context, pack string) error {
	f, err := os.Open(pack)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(b.root, 0o755); err != nil {
		return err
	}
	var need int64
	for _, p := range b.pins.Mac {
		need += p.Size
	}
	if free := freeBytesAt(b.root); free > 0 && free < need+need/10 {
		return fmt.Errorf("it needs %s of free space to unpack, and this Mac has %s", decimalBytes(need), decimalBytes(free))
	}
	b.showGetting("unpack", st.Size())
	started := time.Now()
	return b.placeOwn(ctx, func(tmp string) error {
		// Read from here rather than by its path: what macOS marks the app's files with (that they
		// were downloaded) isn't passed on to the programs in it, which are checked below.
		cmd := exec.CommandContext(ctx, "/usr/bin/tar", "-xJf", "-", "-C", tmp)
		cmd.Stdin = countReader{f, &b.prog}
		cmd.Env = engineEnv()
		cmd.WaitDelay = 5 * time.Second
		newProcessGroup(cmd)
		if out, err := cmd.CombinedOutput(); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("it couldn't be unpacked: %s", firstOf(lastLines(string(out), 2), err.Error()))
		}
		if err := checkPinned(ctx, tmp, b.pins.Mac); err != nil {
			return fmt.Errorf("what came with Chimera isn't whole: %w", err)
		}
		for _, p := range b.pins.Mac {
			if err := os.Chmod(filepath.Join(tmp, filepath.FromSlash(p.Path)), p.Mode); err != nil {
				return err
			}
		}
		log.Printf("ollama: unpacked Chimera's own Ollama %s in %.1f s", b.pins.Version, time.Since(started).Seconds())
		return nil
	})
}

// placeOwn has fill put Chimera's own Ollama into a folder beside ownDir, then gives that its name
// and writes .ok last. What an earlier try left goes first.
func (b *builtinOllama) placeOwn(ctx context.Context, fill func(tmp string) error) error {
	if err := os.MkdirAll(b.root, 0o755); err != nil {
		return err
	}
	b.sweepOwn()
	tmp, err := os.MkdirTemp(b.root, ownTempPrefix)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	in := filepath.Join(tmp, "in")
	if err := os.Mkdir(in, 0o755); err != nil {
		return err
	}
	if err := fill(in); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	ok := []string{b.ownMark()}
	err = filepath.WalkDir(in, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		st, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(in, p)
		ok = append(ok, fmt.Sprintf("%d %s", st.Size(), filepath.ToSlash(rel)))
		return nil
	})
	if err != nil {
		return err
	}
	dir := b.ownDir()
	if _, err := os.Lstat(dir); err == nil { // one that isn't whole, or made from another list
		if err := os.Rename(dir, filepath.Join(tmp, "old")); err != nil {
			return err
		}
	}
	if err := os.Rename(in, dir); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".ok"), []byte(strings.Join(ok, "\n")+"\n"), 0o644)
}

const ownTempPrefix = ".getting-"

// sweepOwn removes what a try that was cut off left behind: nothing else makes folders of that name,
// and one Chimera at a time uses this data folder.
func (b *builtinOllama) sweepOwn() {
	left, _ := filepath.Glob(filepath.Join(b.root, ownTempPrefix+"*"))
	for _, p := range left {
		_ = os.RemoveAll(p)
	}
}

// dropOlder removes the versions before the one that answers now, and downloads of theirs: until
// then they're kept.
func (b *builtinOllama) dropOlder() {
	entries, _ := os.ReadDir(b.root)
	for _, e := range entries {
		name := e.Name()
		p := filepath.Join(b.root, name)
		switch {
		case e.IsDir() && pinVersionRe.MatchString(name) && name != b.pins.Version && fileExists(filepath.Join(p, ".ok")):
			log.Printf("ollama: Ollama %s answers, so Chimera's own %s goes", b.pins.Version, name)
			_ = os.RemoveAll(p)
		case e.Type().IsRegular() && ownDownloadRe.MatchString(name) && !strings.HasPrefix(name, b.pins.Version+"-"):
			_ = os.Remove(p)
		}
	}
}

var ownDownloadRe = regexp.MustCompile(`^\d+\.\d+\.\d+-ollama-[A-Za-z0-9._-]+(\.incomplete)?$`)

// ---------- Linux and Windows: downloaded ----------

// fetchOwn downloads Ollama's release for this system and unpacks it into ownDir. A download that was
// cut off goes on from where it was.
func (b *builtinOllama) fetchOwn(ctx context.Context) error {
	rel, ok := b.pins.Releases[b.system]
	if !ok {
		return errOllamaMissing
	}
	if err := os.MkdirAll(b.root, 0o755); err != nil {
		return err
	}
	dst := filepath.Join(b.root, b.pins.Version+"-"+rel.Path)
	have := partSize(dst+".incomplete", rel.Size)
	if sizeIs(dst, rel.Size) {
		have = rel.Size
	}
	if free := freeBytesAt(b.root); free > 0 && free < ollamaFetchRoom-have {
		return fmt.Errorf("it needs about %s of free space here, and this computer has %s", decimalBytes(ollamaFetchRoom-have), decimalBytes(free))
	}
	b.showGetting("download", rel.Size)
	if have < rel.Size || checkSum(dst, rel.Size, rel.SHA256, false) != nil {
		_ = os.Remove(dst)
		url := githubBase + "/ollama/ollama/releases/download/v" + b.pins.Version + "/" + rel.Path
		log.Printf("ollama: this computer has no Ollama, so Chimera downloads %s (%s) from %s", b.pins.Version, decimalBytes(rel.Size), url)
		if err := fetchChecked(ctx, url, dst, rel.Size, rel.SHA256, false, &b.prog); err != nil {
			return err
		}
	}
	started := time.Now()
	b.showGetting("unpack", rel.Size)
	err := b.placeOwn(ctx, func(tmp string) error {
		from := "bin/ollama"
		if strings.HasPrefix(b.system, "windows") {
			from = "ollama.exe"
			if err := unzipAll(ctx, dst, tmp, ollamaUnpackMax); err != nil {
				return fmt.Errorf("it couldn't be unpacked: %w", err)
			}
		} else {
			f, err := os.Open(dst)
			if err != nil {
				return err
			}
			defer f.Close()
			if err := untarWhole(ctx, zstd.NewReader(countReader{f, &b.prog}), tmp, ollamaUnpackMax); err != nil {
				return fmt.Errorf("it couldn't be unpacked: %w", err)
			}
		}
		if err := os.Rename(filepath.Join(tmp, filepath.FromSlash(from)), filepath.Join(tmp, b.ownExe())); err != nil {
			return fmt.Errorf("its archive has no %s", from)
		}
		return os.WriteFile(filepath.Join(tmp, "OLLAMA_LICENSE"), []byte(ollamaLicense), 0o644)
	})
	if err != nil {
		return err
	}
	_ = os.Remove(dst) // unpacked: the archive isn't needed again
	log.Printf("ollama: Ollama %s is here, unpacked in %.0f s", b.pins.Version, time.Since(started).Seconds())
	return nil
}

//go:embed packaging/ollama-licenses/OLLAMA_LICENSE
var ollamaLicense string

// untarWhole unpacks a tar into dir with everything a release holds: files, folders, and links that
// stay inside dir. Links are made after all the files, so nothing is ever written through one.
func untarWhole(ctx context.Context, r io.Reader, dir string, max int64) error {
	type link struct{ at, to string }
	var links []link
	var total int64
	buf := make([]byte, 1<<20)
	tr := tar.NewReader(r)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(h.Name, "./"), "/")
		if name == "" || name == "." {
			continue
		}
		if !insideOnly(name) {
			return fmt.Errorf("the archive names %q, outside its own folder", h.Name)
		}
		to := filepath.Join(dir, filepath.FromSlash(name))
		if h.Typeflag != tar.TypeDir {
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return err
			}
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if total += h.Size; total > max {
				return errors.New("the archive is bigger than it should be")
			}
			mode := os.FileMode(0o644)
			if h.Mode&0o111 != 0 {
				mode = 0o755
			}
			f, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, mode)
			if err != nil {
				return err
			}
			_, err = io.CopyBuffer(struct{ io.Writer }{f}, struct{ io.Reader }{ctxReader{ctx, tr}}, buf)
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			target := path.Join(path.Dir(name), h.Linkname)
			if path.IsAbs(h.Linkname) || !insideOnly(target) {
				return fmt.Errorf("the archive links %q to %q, outside its own folder", h.Name, h.Linkname)
			}
			links = append(links, link{to, h.Linkname})
		case tar.TypeLink: // another name for a file it already gave
			from := strings.TrimPrefix(h.Linkname, "./")
			if !insideOnly(from) {
				return fmt.Errorf("the archive links %q to %q, outside its own folder", h.Name, h.Linkname)
			}
			if st, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(from))); err != nil || !st.Mode().IsRegular() {
				return fmt.Errorf("the archive links %q to %q, which it doesn't have", h.Name, h.Linkname)
			}
			if err := os.Link(filepath.Join(dir, filepath.FromSlash(from)), to); err != nil {
				return err
			}
		default:
			return fmt.Errorf("the archive holds %q, which is no file, folder or link", h.Name)
		}
	}
	for _, l := range links {
		if err := os.Symlink(l.to, l.at); err != nil {
			return err
		}
	}
	return nil
}

// ctxReader stops reading once ctx ends.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// ---------- one that's installed ----------

// installedOllama is the newest Ollama installed on this computer whose server Chimera could run
// itself, without opening its app: on a Mac the app's or a command line's, on Linux the command
// line's, on Windows the app's.
func (b *builtinOllama) installedOllama() (ollamaRuntime, bool) {
	var best ollamaRuntime
	add := func(exe, version string) {
		if version != "" && fileExists(exe) && (best.Exe == "" || versionLess(best.Version, version)) {
			best = ollamaRuntime{Version: version, Dir: filepath.Dir(exe), Exe: exe}
		}
	}
	if runtime.GOOS == "darwin" {
		for _, app := range macOllamaApps() {
			add(filepath.Join(app, "Contents", "Resources", "ollama"), bundleVersion(app))
		}
	}
	for _, exe := range ollamaBinaries() {
		if !strings.Contains(exe, ".app/Contents/") { // read from its app, above
			add(exe, b.ollamaVersionOf(exe))
		}
	}
	return best, best.Exe != ""
}

type seenOllama struct {
	mod     time.Time
	size    int64
	version string
}

var ollamaVersionRe = regexp.MustCompile(`version is (\d+\.\d+\.\d+)`)

// ollamaVersionOf asks an ollama program for its version, once for each program as it is.
func (b *builtinOllama) ollamaVersionOf(exe string) string {
	st, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	b.mu.Lock()
	seen, ok := b.versions[exe]
	b.mu.Unlock()
	if ok && seen.mod.Equal(st.ModTime()) && seen.size == st.Size() {
		return seen.version
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "--version")
	cmd.Env = append(engineEnv(), "OLLAMA_HOST=127.0.0.1:1") // its own version, not a running server's
	hideWindow(cmd)
	out, _ := cmd.CombinedOutput()
	v := ""
	if all := ollamaVersionRe.FindAllSubmatch(out, -1); len(all) > 0 { // the program's own comes last
		v = string(all[len(all)-1][1])
	}
	b.mu.Lock()
	b.versions[exe] = seenOllama{st.ModTime(), st.Size(), v}
	b.mu.Unlock()
	return v
}

// ---------- the model store ----------

// storeKeeps says whether every whole file in a model store is named by a model this Ollama can read.
// Ollama tidies its store when it starts: it deletes what no model it knows of uses. A newer Ollama
// may keep its models in a way an older one can't read, and the older one would then delete them. So
// where a file isn't accounted for, Chimera's own is started without that tidying (storeEnv).
func storeKeeps(dir string) bool {
	blobs, err := os.ReadDir(filepath.Join(dir, "blobs"))
	if err != nil {
		return true // no store yet, or none that can be read: nothing here is known to be in danger
	}
	used := map[string]bool{}
	var names func(data []byte, depth int)
	names = func(data []byte, depth int) {
		for _, m := range blobNameRe.FindAllSubmatch(data, -1) {
			blob := "sha256-" + string(m[1])
			if used[blob] {
				continue
			}
			used[blob] = true
			if depth > 0 { // a list of manifests names them as files of the store
				if st, err := os.Stat(filepath.Join(dir, "blobs", blob)); err == nil && st.Size() < 1<<20 {
					if in, err := os.ReadFile(filepath.Join(dir, "blobs", blob)); err == nil {
						names(in, depth-1)
					}
				}
			}
		}
	}
	for _, layout := range []string{"manifests", "manifests-v2"} { // all that 0.40.21 reads
		files, _ := filepath.Glob(filepath.Join(dir, layout, "*", "*", "*", "*"))
		for _, f := range files {
			if to, err := filepath.EvalSymlinks(f); err == nil {
				used[filepath.Base(to)] = true // a newer manifest is a link to a file of the store
			}
			if st, err := os.Stat(f); err == nil && st.Mode().IsRegular() && st.Size() < 1<<20 {
				if data, err := os.ReadFile(f); err == nil {
					names(data, 2)
				}
			}
		}
	}
	for _, e := range blobs {
		if wholeBlobRe.MatchString(e.Name()) && !used[strings.Replace(e.Name(), ":", "-", 1)] {
			return false
		}
	}
	return true
}

var (
	blobNameRe  = regexp.MustCompile(`sha256[:-]([0-9a-f]{64})`)
	wholeBlobRe = regexp.MustCompile(`^sha256[-:][0-9a-f]{64}$`)
)

// ownStore is where a model store is that the person chose, or "" for Ollama's usual place: what
// $OLLAMA_MODELS says, else the folder set in Ollama's own app.
func ownStore(app ollamaAppSettings) string {
	if d := os.Getenv("OLLAMA_MODELS"); d != "" {
		return d
	}
	if app.Models != "" {
		if st, err := os.Stat(app.Models); err == nil && st.IsDir() {
			return app.Models
		}
	}
	return ""
}

// storeDirs are the folders Ollama's models may be in on this computer, the likeliest first.
func storeDirs() []string {
	var dirs []string
	add := func(d string) {
		if d != "" && !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	add(os.Getenv("OLLAMA_MODELS"))
	if s, ok := chosenStore.Load().(string); ok {
		add(s) // set in Ollama's app: what Chimera's own was started with
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".ollama", "models"))
	}
	return dirs
}
