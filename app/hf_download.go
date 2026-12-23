package main

// hf_download.go: fetches what the picture and 3D tools' installs need (asset_tools.go)
// without Python or git: a model's files from Hugging Face at a pinned revision, and
// single files from GitHub. Each file goes into its own ".incomplete" part first, goes on
// from what that part holds after a stop or a dropped connection, and is checked before
// it takes its name: an LFS file by its SHA-256, a small one by its git blob hash, the
// rest by a SHA-256 pinned here. A model a Python library loads goes into the Hugging
// Face cache, laid out as huggingface_hub lays it out (blobs named by those hashes,
// snapshots/<revision>/ linking to them, refs/main), so the library finds it offline
// and `hf download` counts it as there. A file another download is writing (its lock in
// the cache's .locks/, which huggingface_hub takes too) is waited for, not written twice.

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// hfBase is Hugging Face's address (tests stand in their own).
var hfBase = "https://huggingface.co"

// dlStall is how long a download may go without a byte before it's asked again, and dlQuiet how long before its speed
// isn't told any more.
var (
	dlStall = 60 * time.Second
	dlQuiet = 8 * time.Second
)

var dlClient = func() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ResponseHeaderTimeout = 60 * time.Second
	return &http.Client{Transport: tr}
}()

// hfFile is one file of a model at a pinned revision.
type hfFile struct {
	Path   string
	Size   int64
	SHA256 string // an LFS file's
	Blob   string // a small file's git blob hash
}

// etag is the name huggingface_hub gives a file's blob: an LFS file's SHA-256, else its
// git blob hash.
func (f hfFile) etag() string {
	if f.SHA256 != "" {
		return f.SHA256
	}
	return f.Blob
}

// hfModel is the files of a model repository at one commit.
type hfModel struct {
	Repo  string
	Rev   string
	Files []hfFile
}

func (m hfModel) size() (n int64) {
	for _, f := range m.Files {
		n += f.Size
	}
	return n
}

func (m hfModel) url(f hfFile) string {
	parts := strings.Split(f.Path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return hfBase + "/" + m.Repo + "/resolve/" + m.Rev + "/" + strings.Join(parts, "/")
}

// hfCacheDir is where huggingface_hub keeps models, as the picture Head looks for them:
// $HF_HUB_CACHE, else ~/.cache/huggingface/hub.
func hfCacheDir() string {
	if d := os.Getenv("HF_HUB_CACHE"); d != "" {
		return homePath(d)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".cache", "huggingface", "hub")
}

// homePath is a path from the environment with a leading ~ made the home folder's.
func homePath(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func hfRepoDir(cache, repo string) string {
	return filepath.Join(cache, "models--"+strings.ReplaceAll(repo, "/", "--"))
}

// sizeIs says whether path (followed through links) is a file of exactly size bytes.
func sizeIs(path string, size int64) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() == size
}

// partSize is how much of a file an .incomplete part already holds (none past its size).
func partSize(part string, size int64) int64 {
	if st, err := os.Stat(part); err == nil && st.Mode().IsRegular() && st.Size() <= size {
		return st.Size()
	}
	return 0
}

// missingInCache is how many bytes of the model the cache still lacks at its revision:
// a file counts as there when its snapshot link or its blob (from any revision) is, and
// a part already downloaded counts.
func (m hfModel) missingInCache(cache string) (n int64) {
	root := hfRepoDir(cache, m.Repo)
	for _, f := range m.Files {
		blob := filepath.Join(root, "blobs", f.etag())
		if sizeIs(filepath.Join(root, "snapshots", m.Rev, filepath.FromSlash(f.Path)), f.Size) || sizeIs(blob, f.Size) {
			continue
		}
		n += f.Size - partSize(blob+".incomplete", f.Size)
	}
	return n
}

// missingIn is the same for a model kept as plain files in dir (no cache).
func (m hfModel) missingIn(dir string) (n int64) {
	for _, f := range m.Files {
		dst := filepath.Join(dir, filepath.FromSlash(f.Path))
		if !sizeIs(dst, f.Size) {
			n += f.Size - partSize(dst+".incomplete", f.Size)
		}
	}
	return n
}

// dlProgress counts the bytes of a set of downloads, and how fast they come lately.
type dlProgress struct {
	mu          sync.Mutex
	done, total int64
	rate        float64 // bytes a second, lately
	at          time.Time
	atDone      int64
}

func (p *dlProgress) reset(total int64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.done, p.total, p.rate, p.at, p.atDone = 0, total, 0, time.Now(), 0
	p.mu.Unlock()
}

func (p *dlProgress) add(n int64) {
	if p == nil || n == 0 {
		return
	}
	p.mu.Lock()
	p.done += n
	if p.at.IsZero() {
		p.at = time.Now()
	}
	if dt := time.Since(p.at).Seconds(); dt >= 2 {
		r := float64(p.done-p.atDone) / dt
		if r < 0 {
			r = 0
		}
		if p.rate == 0 {
			p.rate = r
		} else {
			p.rate = 0.6*p.rate + 0.4*r
		}
		p.at, p.atDone = time.Now(), p.done
	}
	p.mu.Unlock()
}

func (p *dlProgress) get() (done, total int64, rate float64) {
	if p == nil {
		return 0, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.at) > dlQuiet {
		return min(p.done, p.total), p.total, 0 // nothing comes now, so how fast it came says nothing
	}
	return min(p.done, p.total), p.total, p.rate
}

// errBadDownload is a file that came out wrong, or a server that refuses it: asking
// again won't help.
type errBadDownload struct{ msg string }

func (e errBadDownload) Error() string { return e.msg }

// uvNoWay is what uv, which fetches Python and its packages by itself, says when it couldn't reach them.
var uvNoWay = regexp.MustCompile(`(?i)error sending request|dns error|tcp connect error|connection (?:reset|closed)|timed out|network timeout|error decoding response body`)

// fetchWords is what a person is told when a download failed for want of the internet, or of room ("" for any other
// error, which says it itself): Get "https://...": dial tcp: lookup ... means nothing to most people.
func fetchWords(err error) string {
	var ue *url.Error
	var oe *net.OpError // (net.Error would be a permission denied, too)
	s, from := err.Error(), "What it downloads from"
	switch {
	case driveFull(err), strings.Contains(s, "No space left on device"), strings.Contains(s, "not enough space on the disk"): // and as uv says it, on a Mac or Linux and on Windows
		return "The disk is full. Make some room and try again: it goes on from what it has."
	case errors.As(err, new(*tls.CertificateVerificationError)): // something answers (or the clock is wrong)
		return ""
	case errors.As(err, &ue):
		if u, bad := url.Parse(ue.URL); bad == nil && u.Hostname() != "" {
			from = siteName(u.Hostname())
		}
	case errors.As(err, &oe), errors.Is(err, io.ErrUnexpectedEOF), strings.Contains(s, ": uv ") && uvNoWay.MatchString(s):
	default:
		return ""
	}
	return from + " can't be reached from this computer now. Try again once it's on the internet: it goes on from what it has."
}

// fetchChecked downloads rawURL to dst through dst+".incomplete", going on from what that
// holds, retrying a dropped or stalled connection a few times, then checks it against
// sum (gitBlob: a git blob hash, else a SHA-256; "" checks only the size) before giving
// it its name. prog counts its bytes (nil: nothing counts them).
func fetchChecked(ctx context.Context, rawURL, dst string, size int64, sum string, gitBlob bool, prog *dlProgress) error {
	part := dst + ".incomplete"
	counted := int64(0)
	if err := tryAgain(ctx, &counted, func() error { return fetchOnce(ctx, rawURL, part, size, &counted, prog) }); err != nil {
		return err
	}
	if err := checkSum(part, size, sum, gitBlob); err != nil {
		if errors.As(err, new(errBadDownload)) { // what couldn't be read back just now may be fine
			_ = os.Remove(part)
			prog.add(-counted)
		}
		return err
	}
	return stubborn(func() error { return os.Rename(part, dst) })
}

// dlAgain is how long a download waits before it's asked again the first time, then twice as long each time (a
// variable for tests).
var dlAgain = time.Second

// tryAgain asks once, and five times more when the connection drops or stalls. A download that has come on since (got
// counts its bytes) gets all its tries again: a long one drops more often than that on some lines.
func tryAgain(ctx context.Context, got *int64, once func() error) error {
	last := int64(0)
	for try := 0; ; try++ {
		err := once()
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if *got >= last+1<<20 {
			try, last = 0, *got
		}
		var bad errBadDownload
		if errors.As(err, &bad) || driveFull(err) || try >= 5 {
			return err
		}
		select {
		case <-time.After(dlAgain << try):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// fetchOnce asks once for what part still lacks and adds it on.
func fetchOnce(ctx context.Context, rawURL, part string, size int64, counted *int64, prog *dlProgress) error {
	f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	have, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	restart := func() error {
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		prog.add(-*counted)
		*counted, have = 0, 0
		return nil
	}
	if have > size {
		if err := restart(); err != nil {
			return err
		}
	}
	prog.add(have - *counted)
	*counted = have
	if have == size {
		return nil
	}
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return errBadDownload{err.Error()}
	}
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	req.Header.Set("User-Agent", "Chimera/"+Version)
	res, err := dlClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	host := req.URL.Host
	switch {
	case res.StatusCode == http.StatusPartialContent && have > 0:
	case res.StatusCode == http.StatusOK:
		if have > 0 { // it sent the whole file again
			if err := restart(); err != nil {
				return err
			}
		}
	case res.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		if err := restart(); err != nil {
			return err
		}
		return errors.New("its download had to start over")
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return errBadDownload{fmt.Sprintf("%s said %s", host, res.Status)}
	default:
		return fmt.Errorf("%s said %s", host, res.Status)
	}
	stall := time.AfterFunc(dlStall, cancel)
	defer stall.Stop()
	buf := make([]byte, 1<<20)
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			stall.Reset(dlStall)
			if have+int64(n) > size {
				_ = restart()
				return errBadDownload{"it's bigger than the published file"}
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			have += int64(n)
			prog.add(int64(n))
			*counted = have
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if rctx.Err() != nil && ctx.Err() == nil {
				return errors.New("its download stalled")
			}
			return rerr
		}
	}
	if have != size {
		return fmt.Errorf("its download stopped at %s of %s", humanBytes(have), humanBytes(size))
	}
	return f.Sync()
}

// checkSum checks a downloaded file against its published hash.
func checkSum(path string, size int64, sum string, gitBlob bool) error {
	if sum == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var h hash.Hash = sha256.New()
	if gitBlob {
		h = sha1.New()
		fmt.Fprintf(h, "blob %d\x00", size)
	}
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(sum) {
		return errBadDownload{"it came out different from the published file, so it was thrown away (install again to fetch it again)"}
	}
	return nil
}

// hfFetchToCache puts one file of a model into the Hugging Face cache, as huggingface_hub
// does: its blob, then the snapshot's link to it.
func hfFetchToCache(ctx context.Context, cache string, m hfModel, f hfFile, prog *dlProgress) error {
	root := hfRepoDir(cache, m.Repo)
	snap := filepath.Join(root, "snapshots", m.Rev, filepath.FromSlash(f.Path))
	if sizeIs(snap, f.Size) {
		prog.add(f.Size)
		return nil
	}
	blob := filepath.Join(root, "blobs", f.etag())
	if sizeIs(blob, f.Size) {
		prog.add(f.Size)
	} else {
		unlock, err := lockWait(ctx, filepath.Join(cache, ".locks", filepath.Base(root), f.etag()+".lock"))
		if err != nil {
			return err
		}
		err = func() error {
			defer unlock()
			if sizeIs(blob, f.Size) { // another download finished it meanwhile
				prog.add(f.Size)
				return nil
			}
			if err := os.MkdirAll(filepath.Dir(blob), 0o755); err != nil {
				return err
			}
			return fetchChecked(ctx, m.url(f), blob, f.Size, f.etag(), f.SHA256 == "", prog)
		}()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Path, err)
		}
	}
	if err := os.MkdirAll(filepath.Dir(snap), 0o755); err != nil {
		return err
	}
	rel, err := filepath.Rel(filepath.Dir(snap), blob)
	if err != nil {
		return err
	}
	_ = os.Remove(snap) // a link to a blob that isn't there
	return os.Symlink(rel, snap)
}

// hfSetRef points the cache's main ref at the model's revision, which is how
// huggingface_hub (and the picture Head) find its snapshot.
func hfSetRef(cache string, m hfModel) error {
	refs := filepath.Join(hfRepoDir(cache, m.Repo), "refs")
	if err := os.MkdirAll(refs, 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(refs, "main"), []byte(m.Rev), 0o644)
}

// hfDropStale removes the .incomplete parts in a model's blobs that no download holds
// the lock of: an interrupted `hf download` leaves them, and the picture Head reads any
// part there as a download still going.
func hfDropStale(cache string, m hfModel) {
	root := hfRepoDir(cache, m.Repo)
	entries, _ := os.ReadDir(filepath.Join(root, "blobs"))
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".incomplete") {
			continue
		}
		unlock, ok := lockTry(filepath.Join(cache, ".locks", filepath.Base(root), strings.TrimSuffix(name, ".incomplete")+".lock"))
		if !ok {
			continue
		}
		_ = os.Remove(filepath.Join(root, "blobs", name))
		unlock()
	}
}

// hfFetchToDir puts one file of a model into dir as a plain file (a model a program
// reads from its own folder, not through huggingface_hub).
func hfFetchToDir(ctx context.Context, dir string, m hfModel, f hfFile, prog *dlProgress) error {
	dst := filepath.Join(dir, filepath.FromSlash(f.Path))
	if sizeIs(dst, f.Size) {
		prog.add(f.Size)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := fetchChecked(ctx, m.url(f), dst, f.Size, f.etag(), f.SHA256 == "", prog); err != nil {
		return fmt.Errorf("%s: %w", f.Path, err)
	}
	return nil
}

// hfFetchAll fetches a model's files three at a time, the biggest first, and stops the
// rest at the first that fails.
func hfFetchAll(ctx context.Context, m hfModel, fetch func(context.Context, hfFile) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	files := slices.Clone(m.Files)
	slices.SortStableFunc(files, func(a, b hfFile) int { return int(min(1, max(-1, b.Size-a.Size))) })
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	for _, f := range files {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(f hfFile) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := fetch(ctx, f); err != nil {
				once.Do(func() { first = err; cancel() })
			}
		}(f)
	}
	wg.Wait()
	if first != nil && !errors.Is(first, context.Canceled) {
		return first
	}
	return ctx.Err()
}
