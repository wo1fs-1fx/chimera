package main

// Copying a model to another drive, checked, and testing how fast a drive
// reads (drives.go). Everything reads and writes around the file cache
// (F_NOCACHE, drives_darwin.go): a 473 GB model would otherwise push everything
// else out of memory, and a check read from memory would check nothing.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	copyIO      = 8 << 20  // bytes a read or a write, as InferSSD reads
	copyChunk   = 64 << 20 // bytes a checked piece
	copyWorkers = 8
	speedReads  = 16 // reads at a time in a speed test
)

// A speed test reads for this long, and writes a test file of this size when
// the drive has no big file to read (tests make them smaller).
var (
	speedReadFor  = 8 * time.Second
	speedTestFile = int64(4 << 30)
)

// copyItem is one file of a model and where it goes.
type copyItem struct {
	Src, Dst string
	Size     int64

	have   bool   // Dst is already there at this size: read and compared, not copied
	part   string // where it's written before it gets its name
	sums   [][32]byte
	srcMod time.Time
	src    *os.File
	dst    *os.File // the part file, for writing
}

func (it *copyItem) chunks() int { return int((it.Size + copyChunk - 1) / copyChunk) }

func (it *copyItem) span(c int) (int64, int64) {
	off := int64(c) * copyChunk
	return off, min(off+copyChunk, it.Size)
}

// alignedBuf is a buffer on a page boundary (16 KB on Apple silicon), so reads
// and writes that skip the cache go straight to the drive.
func alignedBuf(n int) []byte {
	const align = 16 << 10
	b := make([]byte, n+align)
	off := int(uintptr(unsafe.Pointer(&b[0])) & (align - 1))
	if off != 0 {
		off = align - off
	}
	return b[off : off+n : off+n]
}

// sumChunk reads chunk c of f and returns its SHA-256; with to, it also writes
// what it read there (a copy).
func sumChunk(f *os.File, it *copyItem, c int, buf []byte, to *os.File) ([32]byte, error) {
	off, end := it.span(c)
	h := sha256.New()
	for o := off; o < end; o += copyIO {
		n := int(min(copyIO, end-o))
		if _, err := f.ReadAt(buf[:n], o); err != nil { // a short read is an error too
			return [32]byte{}, fmt.Errorf("reading %s at %s: %v", filepath.Base(f.Name()), humanSize(o), err)
		}
		h.Write(buf[:n])
		if to != nil {
			if _, err := to.WriteAt(buf[:n], o); err != nil {
				return [32]byte{}, fmt.Errorf("writing %s: %v", filepath.Base(to.Name()), err)
			}
		}
	}
	var s [32]byte
	copy(s[:], h.Sum(nil))
	return s, nil
}

// copyHook lets a test change a destination between the copy and its check.
var copyHook func(phase string, it *copyItem)

// copyChecked copies files to where they go through hidden part files, reads
// every chunk back from the destination and compares it with what was read
// from the source, copies a chunk that comes back different again (twice at
// most, after a second look, since one wrong read isn't a wrong copy), and only
// then gives each file its name. A file already there at the same size is read
// and compared instead. Another file of that name is never replaced, whoever's it
// is: the copy ends, and says where that one is. It returns how many chunks had to
// be copied again. On an error or a stop the part files go.
func copyChecked(ctx context.Context, items []*copyItem, progress func(phase string, done, total int64)) (int, error) {
	var recopied atomic.Int64
	defer func() {
		for _, it := range items {
			if it.src != nil {
				it.src.Close()
			}
			if it.dst != nil {
				it.dst.Close()
			}
			if it.part != "" {
				os.Remove(it.part) // gone by now when it got its name
			}
		}
	}()
	var total int64
	for _, it := range items {
		st, err := os.Stat(it.Src)
		if err != nil {
			return 0, err
		}
		it.Size, it.srcMod, it.sums = st.Size(), st.ModTime(), make([][32]byte, (st.Size()+copyChunk-1)/copyChunk)
		total += it.Size
		if dt, err := os.Stat(it.Dst); err == nil && !dt.Mode().IsRegular() {
			return 0, fmt.Errorf("%s is in the way (it isn't a file)", it.Dst)
		} else if err == nil && dt.Size() != it.Size {
			return 0, anotherThere(it.Dst)
		} else if err == nil {
			it.have = true
		}
		if it.src, err = os.Open(it.Src); err != nil {
			return 0, err
		}
		noCache(it.src)
	}
	start := func(it *copyItem) error {
		if err := os.MkdirAll(filepath.Dir(it.Dst), 0o755); err != nil {
			return err
		}
		it.part = filepath.Join(filepath.Dir(it.Dst), "."+filepath.Base(it.Dst)+".chimera-part")
		f, err := os.OpenFile(it.part, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		noCache(f)
		it.dst = f
		return f.Truncate(it.Size)
	}

	// The copy: each chunk read from the source, summed, written to the part file.
	pass := func(list []*copyItem) error {
		var sum int64
		for _, it := range list {
			sum += it.Size
			if !it.have {
				if err := start(it); err != nil {
					return err
				}
			}
		}
		phase := "copy"
		if allHave(list) {
			phase = "read"
		}
		err := eachChunk(ctx, list, func(buf []byte, it *copyItem, c int) error {
			var to *os.File
			if !it.have {
				to = it.dst
			}
			s, err := sumChunk(it.src, it, c, buf, to)
			it.sums[c] = s
			return err
		}, func(done int64) { progress(phase, done, sum) })
		if err != nil {
			return err
		}
		for _, it := range list {
			if st, err := os.Stat(it.Src); err != nil || st.Size() != it.Size || !st.ModTime().Equal(it.srcMod) {
				return fmt.Errorf("%s changed while it was being copied: try again when nothing is writing it", filepath.Base(it.Src))
			}
			if it.dst != nil {
				if err := it.dst.Sync(); err != nil { // on a Mac, all the way to the drive (F_FULLFSYNC)
					return fmt.Errorf("writing %s: %v", it.Dst, err)
				}
			}
		}
		if copyHook != nil {
			for _, it := range list {
				copyHook("copied", it)
			}
		}

		// The check: every chunk read back from the destination drive.
		readers := map[*copyItem]*os.File{}
		defer func() {
			for _, f := range readers {
				f.Close()
			}
		}()
		for _, it := range list {
			p := it.Dst
			if !it.have {
				p = it.part
			}
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			noCache(f)
			readers[it] = f
		}
		return eachChunk(ctx, list, func(buf []byte, it *copyItem, c int) error {
			f := readers[it]
			if s, err := sumChunk(f, it, c, buf, nil); err == nil && s == it.sums[c] {
				return nil
			}
			if s, err := sumChunk(f, it, c, buf, nil); err == nil && s == it.sums[c] {
				log.Printf("drives: %s at %s read back wrong once, then right", filepath.Base(it.Dst), humanSize(int64(c)*copyChunk))
				return nil
			}
			if it.have { // the file there differs
				return anotherThere(it.Dst)
			}
			for range 2 {
				s, err := sumChunk(it.src, it, c, buf, it.dst)
				if err != nil {
					return err
				}
				if s != it.sums[c] {
					return fmt.Errorf("%s gave different bytes on a second read: try again when nothing is writing it", filepath.Base(it.Src))
				}
				if err := it.dst.Sync(); err != nil {
					return err
				}
				if copyHook != nil {
					copyHook("recopied", it)
				}
				if s, err := sumChunk(f, it, c, buf, nil); err == nil && s == it.sums[c] {
					recopied.Add(1)
					log.Printf("drives: %s at %s read back wrong; copied again", filepath.Base(it.Dst), humanSize(int64(c)*copyChunk))
					return nil
				}
			}
			return fmt.Errorf("the copy of %s read back different from the original at %s, three times: the drive may be failing", filepath.Base(it.Dst), humanSize(int64(c)*copyChunk))
		}, func(done int64) { progress("check", done, sum) })
	}
	if err := pass(items); err != nil {
		return int(recopied.Load()), err
	}
	for _, it := range items { // one may have been put there meanwhile
		if _, err := os.Lstat(it.Dst); err == nil && !it.have {
			return int(recopied.Load()), anotherThere(it.Dst)
		}
	}
	for _, it := range items {
		if it.have {
			continue
		}
		if err := it.dst.Close(); err != nil {
			return int(recopied.Load()), err
		}
		it.dst = nil
		if err := os.Rename(it.part, it.Dst); err != nil {
			return int(recopied.Load()), err
		}
		it.part = ""
		syncDir(filepath.Dir(it.Dst))
	}
	return int(recopied.Load()), nil
}

func anotherThere(path string) error {
	return fmt.Errorf("Another file called %s is in %s. Move it away, then copy again.", filepath.Base(path), filepath.Dir(path))
}

func allHave(list []*copyItem) bool {
	for _, it := range list {
		if !it.have {
			return false
		}
	}
	return true
}

func syncDir(dir string) {
	if f, err := os.Open(dir); err == nil {
		_ = f.Sync()
		f.Close()
	}
}

// eachChunk runs fn on every chunk of the files, copyWorkers at a time, the
// biggest files' chunks spread out so every drive in a stripe stays busy, and
// tells done how many bytes are through.
func eachChunk(ctx context.Context, list []*copyItem, fn func(buf []byte, it *copyItem, c int) error, done func(int64)) error {
	type task struct {
		it *copyItem
		c  int
	}
	var tasks []task
	for _, it := range list {
		for c := range it.chunks() {
			tasks = append(tasks, task{it, c})
		}
	}
	// Files in turn (one chunk of each, then the next of each): reading one file
	// start to end at a time would leave the other workers waiting on one stretch.
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].c < tasks[j].c })
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan task)
	var through atomic.Int64
	var first error
	var once sync.Once
	var wg sync.WaitGroup
	for range copyWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := alignedBuf(copyIO)
			for t := range ch {
				if cctx.Err() != nil {
					continue
				}
				if err := fn(buf, t.it, t.c); err != nil {
					once.Do(func() { first = err; cancel() })
					continue
				}
				off, end := t.it.span(t.c)
				done(through.Add(end - off))
			}
		}()
	}
feed:
	for _, t := range tasks {
		select {
		case ch <- t:
		case <-cctx.Done():
			break feed
		}
	}
	close(ch)
	wg.Wait()
	if first != nil {
		return first
	}
	return ctx.Err()
}

// readSpeed reads random 8 MiB pieces of the files for about dur, speedReads
// at a time and around the cache, and returns the bytes a second it got (and
// how many bytes it read).
func readSpeed(ctx context.Context, files []string, dur time.Duration) (float64, int64, error) {
	type file struct {
		f    *os.File
		size int64
	}
	var fs []file
	var total int64
	defer func() {
		for _, f := range fs {
			f.f.Close()
		}
	}()
	for _, p := range files {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		st, err := f.Stat()
		if err != nil || st.Size() < copyIO {
			f.Close()
			continue
		}
		noCache(f)
		fs = append(fs, file{f, st.Size()})
		total += st.Size()
	}
	if len(fs) == 0 {
		return 0, 0, errors.New("there's nothing big enough on it to read")
	}
	pick := func(r *rand.Rand) (*os.File, int64) { // a file by its size, then a place in it
		n := r.Int64N(total)
		for _, f := range fs {
			if n < f.size {
				return f.f, r.Int64N(f.size/copyIO) * copyIO
			}
			n -= f.size
		}
		return fs[0].f, 0
	}
	var read atomic.Int64
	var failed firstErr
	deadline := time.Now().Add(dur)
	started := time.Now()
	var wg sync.WaitGroup
	for w := range speedReads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), uint64(w)))
			buf := alignedBuf(copyIO)
			for time.Now().Before(deadline) && ctx.Err() == nil {
				f, off := pick(r)
				n, err := f.ReadAt(buf, off)
				if err != nil && n == 0 {
					failed.set(err)
					return
				}
				read.Add(int64(n))
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return 0, 0, err
	}
	if e := failed.get(); e != nil && read.Load() == 0 {
		return 0, 0, e
	}
	return float64(read.Load()) / time.Since(started).Seconds(), read.Load(), nil
}

// writeSpeed writes a test file of size bytes, copyWorkers parts at a time and
// around the cache, makes sure it's on the drive, and returns bytes a second.
func writeSpeed(ctx context.Context, path string, size int64) (float64, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	noCache(f)
	if err := f.Truncate(size); err != nil {
		return 0, err
	}
	src := alignedBuf(copyIO)
	r := rand.New(rand.NewPCG(1, 2))
	for i := 0; i+8 <= len(src); i += 8 { // not zeros: nothing may squeeze them
		v := r.Uint64()
		for k := range 8 {
			src[i+k] = byte(v >> (8 * k))
		}
	}
	pieces := size / copyIO
	var next atomic.Int64
	var failed firstErr
	started := time.Now()
	var wg sync.WaitGroup
	for range copyWorkers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				i := next.Add(1) - 1
				if i >= pieces {
					return
				}
				if _, err := f.WriteAt(src, i*copyIO); err != nil {
					failed.set(err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if e := failed.get(); e != nil {
		return 0, e
	}
	if err := f.Sync(); err != nil {
		return 0, err
	}
	return float64(pieces*copyIO) / time.Since(started).Seconds(), nil
}

// firstErr keeps the first error any worker had.
type firstErr struct {
	mu  sync.Mutex
	err error
}

func (f *firstErr) set(err error) {
	f.mu.Lock()
	if f.err == nil {
		f.err = err
	}
	f.mu.Unlock()
}

func (f *firstErr) get() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}
