package main

// chimera pool serve / fetch: a split model's stage for another computer, without copying the whole model.
//
// serve (on the computer that has the model) reads the GGUF shards' headers and shares, on the home network and
// behind a random token, only what one stage reads: every shard's header (the loader opens them all) and the
// tensors of the stage's layers, plus the embedding for a first stage and the output head for a last one. It also
// shares the files of a folder (the stage runner and its libraries, and this program) for the other computer to run.
//
// fetch (on the other computer) makes each shard a sparse file of its full size, writes the shared ranges into it
// at their own offsets, checks each range's SHA-256, and goes on from where it stopped: the loader sees the model
// it expects, and what the stage never reads takes no room on that computer's disk.

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ggufTensorInfo struct {
	Name   string
	Offset int64 // from the shard's start
	Bytes  int64
}

// readGGUFTensors gives a GGUF file's tensors with their absolute offsets and sizes (each size up to the next
// tensor, so it holds the alignment padding), where its data starts, and its integer and string keys.
func readGGUFTensors(path string) ([]ggufTensorInfo, int64, map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, 0, nil, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	var pos int64
	read := func(v any) error {
		if err := binary.Read(r, binary.LittleEndian, v); err != nil {
			return err
		}
		pos += int64(binary.Size(v))
		return nil
	}
	readStr := func() (string, error) {
		var n uint64
		if err := read(&n); err != nil {
			return "", err
		}
		if n > 1<<26 {
			return "", errors.New("a string past 64 MiB")
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		pos += int64(n)
		return string(b), nil
	}
	scalar := map[uint32]int{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}
	skip := func(n int64) error {
		if _, err := r.Discard(int(n)); err != nil {
			return err
		}
		pos += n
		return nil
	}
	var value func(t uint32) (string, error)
	value = func(t uint32) (string, error) {
		switch {
		case t == 8:
			return readStr()
		case t == 9:
			var et uint32
			var n uint64
			if err := read(&et); err != nil {
				return "", err
			}
			if err := read(&n); err != nil {
				return "", err
			}
			if sz, ok := scalar[et]; ok {
				return "", skip(int64(n) * int64(sz))
			}
			for i := uint64(0); i < n; i++ {
				if _, err := value(et); err != nil {
					return "", err
				}
			}
			return "", nil
		case t == 4 || t == 5:
			var v uint32
			err := read(&v)
			return strconv.FormatUint(uint64(v), 10), err
		case t == 10 || t == 11:
			var v uint64
			err := read(&v)
			return strconv.FormatUint(v, 10), err
		}
		sz, ok := scalar[t]
		if !ok {
			return "", fmt.Errorf("unknown GGUF value type %d", t)
		}
		return "", skip(int64(sz))
	}
	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil || string(magic[:]) != "GGUF" {
		return nil, 0, nil, fmt.Errorf("%s is not a GGUF file", path)
	}
	pos = 4
	var version uint32
	var nt, nkv uint64
	if err := read(&version); err != nil {
		return nil, 0, nil, err
	}
	if err := read(&nt); err != nil {
		return nil, 0, nil, err
	}
	if err := read(&nkv); err != nil {
		return nil, 0, nil, err
	}
	kv := map[string]string{}
	for i := uint64(0); i < nkv; i++ {
		k, err := readStr()
		if err != nil {
			return nil, 0, nil, err
		}
		var t uint32
		if err := read(&t); err != nil {
			return nil, 0, nil, err
		}
		v, err := value(t)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("%s: key %s: %w", path, k, err)
		}
		if !strings.HasPrefix(k, "tokenizer.") {
			kv[k] = v
		}
	}
	type raw struct {
		name string
		off  uint64
	}
	var ts []raw
	for i := uint64(0); i < nt; i++ {
		name, err := readStr()
		if err != nil {
			return nil, 0, nil, err
		}
		var nd uint32
		if err := read(&nd); err != nil {
			return nil, 0, nil, err
		}
		if err := skip(int64(nd) * 8); err != nil {
			return nil, 0, nil, err
		}
		var typ uint32
		var off uint64
		if err := read(&typ); err != nil {
			return nil, 0, nil, err
		}
		if err := read(&off); err != nil {
			return nil, 0, nil, err
		}
		ts = append(ts, raw{name, off})
	}
	align := int64(32)
	if a, err := strconv.ParseInt(kv["general.alignment"], 10, 64); err == nil && a > 0 {
		align = a
	}
	start := (pos + align - 1) / align * align
	sort.Slice(ts, func(i, j int) bool { return ts[i].off < ts[j].off })
	out := make([]ggufTensorInfo, len(ts))
	for i, t := range ts {
		end := st.Size()
		if i+1 < len(ts) {
			end = start + int64(ts[i+1].off)
		}
		out[i] = ggufTensorInfo{Name: t.name, Offset: start + int64(t.off), Bytes: end - (start + int64(t.off))}
	}
	return out, start, kv, nil
}

var poolBlockRe = regexp.MustCompile(`^blk\.(\d+)\.`)

// poolStageWants says whether a stage running layers [first, last) of n reads a tensor.
func poolStageWants(name string, first, last, n int) bool {
	if m := poolBlockRe.FindStringSubmatch(name); m != nil {
		l, _ := strconv.Atoi(m[1])
		return l >= first && l < last
	}
	switch {
	case strings.HasPrefix(name, "token_embd"):
		return first == 0
	case strings.HasPrefix(name, "output"):
		return last == n
	}
	return true // anything else is small: keep it
}

type poolRange struct {
	Off    int64  `json:"off"`
	Len    int64  `json:"len"`
	SHA256 string `json:"sha256"`
}

type poolShard struct {
	Name   string      `json:"name"`
	Size   int64       `json:"size"`
	Ranges []poolRange `json:"ranges"`
}

type poolFile struct {
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Exec   bool   `json:"exec"`
}

type poolManifest struct {
	Model  string      `json:"model"`
	First  int         `json:"first"`
	Last   int         `json:"last"`
	Layers int         `json:"layers"`
	Shards []poolShard `json:"shards"`
	Files  []poolFile  `json:"files"`
	Bytes  int64       `json:"bytes"` // what a fetch moves
}

// poolShardPaths: the model's shards, from its first one (name-00001-of-000NN.gguf) or a lone file.
func poolShardPaths(first string) ([]string, error) {
	m := regexp.MustCompile(`^(.*)-00001-of-(\d{5})\.gguf$`).FindStringSubmatch(first)
	if m == nil {
		return []string{first}, nil
	}
	n, _ := strconv.Atoi(m[2])
	var out []string
	for i := 1; i <= n; i++ {
		p := fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[2])
		if _, err := os.Stat(p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func poolHashRange(path string, off, n int64) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, io.NewSectionReader(f, off, n)); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// buildPoolManifest lists what a stage running layers [first, last) reads: each shard's header and its tensors,
// adjacent ones merged.
func buildPoolManifest(firstShard string, first, last int, files []string) (*poolManifest, error) {
	return buildPoolManifestHashing(firstShard, first, last, files, true)
}

func buildPoolManifestHashing(firstShard string, first, last int, files []string, hashing bool) (*poolManifest, error) {
	paths, err := poolShardPaths(firstShard)
	if err != nil {
		return nil, err
	}
	_, _, kv0, err := readGGUFTensors(paths[0])
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(kv0[kv0["general.architecture"]+".block_count"])
	if n <= 0 {
		return nil, errors.New("the model's block count isn't in its first shard")
	}
	if last <= 0 || last > n {
		last = n
	}
	if first < 0 || first >= last {
		return nil, fmt.Errorf("layers [%d, %d) aren't a stage of a %d-layer model", first, last, n)
	}
	m := &poolManifest{Model: filepath.Base(paths[0]), First: first, Last: last, Layers: n}
	type job struct {
		shard, rng int
		path       string
	}
	var jobs []job
	for si, p := range paths {
		ts, start, _, err := readGGUFTensors(p)
		if err != nil {
			return nil, err
		}
		st, err := os.Stat(p)
		if err != nil {
			return nil, err
		}
		sh := poolShard{Name: filepath.Base(p), Size: st.Size(), Ranges: []poolRange{{Off: 0, Len: start}}}
		for _, t := range ts {
			if !poolStageWants(t.Name, first, last, n) || t.Bytes <= 0 {
				continue
			}
			lr := &sh.Ranges[len(sh.Ranges)-1]
			if t.Offset <= lr.Off+lr.Len+(1<<20) && lr.Len < 1<<30 {
				lr.Len = t.Offset + t.Bytes - lr.Off
			} else {
				sh.Ranges = append(sh.Ranges, poolRange{Off: t.Offset, Len: t.Bytes})
			}
		}
		for ri, r := range sh.Ranges {
			m.Bytes += r.Len
			jobs = append(jobs, job{si, ri, p})
		}
		m.Shards = append(m.Shards, sh)
	}
	if !hashing {
		jobs = nil
	}
	// every range's SHA-256, a few at a time
	var wg sync.WaitGroup
	var mu sync.Mutex
	var firstErr error
	sem := make(chan struct{}, 8)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			r := &m.Shards[j.shard].Ranges[j.rng]
			h, err := poolHashRange(j.path, r.Off, r.Len)
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			r.SHA256 = h
		}(j)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	for _, p := range files {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		h, err := poolHashRange(p, 0, st.Size())
		if err != nil {
			return nil, err
		}
		m.Files = append(m.Files, poolFile{Name: filepath.Base(p), Size: st.Size(), SHA256: h, Exec: st.Mode()&0o111 != 0})
		m.Bytes += st.Size()
	}
	return m, nil
}

func poolToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// poolServeHandler serves a manifest's ranges and files under /<token>/.
func poolServeHandler(token string, m *poolManifest, shardPaths map[string]string, filePaths map[string]string) http.Handler {
	mux := http.NewServeMux()
	base := "/" + token + "/"
	mux.HandleFunc(base+"manifest.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m)
	})
	serveFile := func(w http.ResponseWriter, r *http.Request, path string) {
		f, err := os.Open(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		st, _ := f.Stat()
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, "", st.ModTime(), f)
	}
	mux.HandleFunc(base+"shard/", func(w http.ResponseWriter, r *http.Request) {
		p, ok := shardPaths[strings.TrimPrefix(r.URL.Path, base+"shard/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, p)
	})
	mux.HandleFunc(base+"file/", func(w http.ResponseWriter, r *http.Request) {
		p, ok := filePaths[strings.TrimPrefix(r.URL.Path, base+"file/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		serveFile(w, r, p)
	})
	return mux
}

func runPoolServeCLI(args []string) int {
	fs := flag.NewFlagSet("chimera pool serve", flag.ContinueOnError)
	model := fs.String("model", "", "the model's first GGUF shard")
	layers := fs.String("layers", "", "the stage's layers, first:last (last empty for through the end)")
	files := fs.String("files", "", "a folder whose files go with it (the stage runner and its libraries)")
	listen := fs.String("listen", ":7496", "address to share on (the home network)")
	dry := fs.Bool("dry-run", false, "print what the stage would move, per shard, and quit (nothing hashed or shared)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	parts := strings.SplitN(*layers, ":", 2)
	first, err1 := strconv.Atoi(parts[0])
	last := 0
	if len(parts) == 2 && parts[1] != "" {
		last, _ = strconv.Atoi(parts[1])
	}
	if *model == "" || err1 != nil || len(parts) != 2 {
		fmt.Fprintln(os.Stderr, "pool serve: --model and --layers first:last are needed")
		return 2
	}
	var extra []string
	if *files != "" {
		ents, _ := os.ReadDir(*files)
		for _, e := range ents {
			if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
				extra = append(extra, filepath.Join(*files, e.Name()))
			}
		}
	}
	if self, err := os.Executable(); err == nil {
		extra = append(extra, self)
	}
	start := time.Now()
	if *dry {
		m, err := buildPoolManifestHashing(*model, first, last, nil, false)
		if err != nil {
			fmt.Fprintln(os.Stderr, "pool serve:", err)
			return 1
		}
		var all int64
		for _, sh := range m.Shards {
			var n int64
			for _, r := range sh.Ranges {
				n += r.Len
			}
			all += sh.Size
			fmt.Printf("%-50s %7.2f GiB of %7.2f GiB in %d ranges\n", sh.Name, float64(n)/(1<<30), float64(sh.Size)/(1<<30), len(sh.Ranges))
		}
		fmt.Printf("layers [%d, %d) of %d: %.2f GiB of the model's %.2f GiB\n", m.First, m.Last, m.Layers, float64(m.Bytes)/(1<<30), float64(all)/(1<<30))
		return 0
	}
	m, err := buildPoolManifest(*model, first, last, extra)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool serve:", err)
		return 1
	}
	shards := map[string]string{}
	paths, _ := poolShardPaths(*model)
	for _, p := range paths {
		shards[filepath.Base(p)] = p
	}
	fileMap := map[string]string{}
	for _, p := range extra {
		fileMap[filepath.Base(p)] = p
	}
	token := poolToken()
	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool serve:", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "pool serve: layers [%d, %d) of %d: %.2f GiB to move (%d files with it), checked in %.0f s\n",
		m.First, m.Last, m.Layers, float64(m.Bytes)/(1<<30), len(m.Files), time.Since(start).Seconds())
	fmt.Fprintf(os.Stderr, "pool serve: on the other computer: chimera pool fetch --from http://<this computer's address>%s/%s\n", portOf(*listen), token)
	if err := http.Serve(ln, poolServeHandler(token, m, shards, fileMap)); err != nil {
		fmt.Fprintln(os.Stderr, "pool serve:", err)
		return 1
	}
	return 0
}

func portOf(listen string) string {
	if i := strings.LastIndex(listen, ":"); i >= 0 {
		return listen[i:]
	}
	return ""
}

// poolFetch brings a stage's ranges and files from a serve into dir. It returns what it moved.
func poolFetch(base, dir string, conns int, logf func(string, ...any)) (int64, error) {
	base = strings.TrimSuffix(base, "/")
	resp, err := http.Get(base + "/manifest.json")
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return 0, fmt.Errorf("the manifest: %s", resp.Status)
	}
	var m poolManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	type job struct {
		url, path string
		r         poolRange
		exec      bool
		file      bool
	}
	var jobs []job
	for _, sh := range m.Shards {
		p := filepath.Join(dir, sh.Name)
		f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
		if err != nil {
			return 0, err
		}
		if st, _ := f.Stat(); st.Size() != sh.Size {
			if err := f.Truncate(sh.Size); err != nil { // a sparse file of the shard's size
				f.Close()
				return 0, err
			}
		}
		f.Close()
		for _, r := range sh.Ranges {
			jobs = append(jobs, job{url: base + "/shard/" + sh.Name, path: p, r: r})
		}
	}
	for _, fl := range m.Files {
		jobs = append(jobs, job{url: base + "/file/" + fl.Name, path: filepath.Join(dir, fl.Name),
			r: poolRange{Off: 0, Len: fl.Size, SHA256: fl.SHA256}, exec: fl.Exec, file: true})
	}
	var moved int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	errs := make(chan error, len(jobs))
	sem := make(chan struct{}, conns)
	for _, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func(j job) {
			defer wg.Done()
			defer func() { <-sem }()
			if j.file {
				if st, err := os.Stat(j.path); err == nil && st.Size() == j.r.Len {
					if h, _ := poolHashRange(j.path, 0, j.r.Len); h == j.r.SHA256 {
						return
					}
				}
			} else if h, _ := poolHashRange(j.path, j.r.Off, j.r.Len); h == j.r.SHA256 {
				return // there already: a fetch goes on from where it stopped
			}
			for try := 0; try < 3; try++ {
				err := poolFetchRange(j.url, j.path, j.r, j.file)
				if err == nil {
					h, herr := poolHashRange(j.path, j.r.Off, j.r.Len)
					if herr == nil && h == j.r.SHA256 {
						if j.exec {
							_ = os.Chmod(j.path, 0o755)
						}
						mu.Lock()
						moved += j.r.Len
						logf("fetched %s [%d, +%d)", filepath.Base(j.path), j.r.Off, j.r.Len)
						mu.Unlock()
						return
					}
					err = fmt.Errorf("%s at %d: SHA-256 differs", filepath.Base(j.path), j.r.Off)
				}
				if try == 2 {
					errs <- err
				}
			}
		}(j)
	}
	wg.Wait()
	close(errs)
	if err := <-errs; err != nil {
		return moved, err
	}
	return moved, nil
}

func poolFetchRange(url, path string, r poolRange, whole bool) error {
	req, _ := http.NewRequest("GET", url, nil)
	if !whole {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", r.Off, r.Off+r.Len-1))
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if (whole && resp.StatusCode != 200) || (!whole && resp.StatusCode != 206) {
		return fmt.Errorf("%s: %s", url, resp.Status)
	}
	flags := os.O_WRONLY
	if whole {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	w := io.NewOffsetWriter(f, r.Off)
	n, err := io.Copy(w, io.LimitReader(resp.Body, r.Len))
	if err != nil {
		return err
	}
	if n != r.Len {
		return fmt.Errorf("%s: %d of %d bytes", url, n, r.Len)
	}
	return nil
}

func runPoolFetchCLI(args []string) int {
	fs := flag.NewFlagSet("chimera pool fetch", flag.ContinueOnError)
	from := fs.String("from", "", "the address pool serve printed (http://host:port/token)")
	dir := fs.String("out", filepath.Join(os.Getenv("HOME"), "ChimeraGPU-stage"), "where the stage's files go")
	conns := fs.Int("conns", 4, "ranges fetched at once")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *from == "" {
		fmt.Fprintln(os.Stderr, "pool fetch: --from is needed")
		return 2
	}
	start := time.Now()
	moved, err := poolFetch(*from, *dir, *conns, func(f string, a ...any) { fmt.Fprintf(os.Stderr, "pool fetch: "+f+"\n", a...) })
	secs := time.Since(start).Seconds()
	if err != nil {
		fmt.Fprintln(os.Stderr, "pool fetch:", err)
		return 1
	}
	fmt.Fprintf(os.Stderr, "pool fetch: %.2f GiB in %.0f s (%.1f MB/s) into %s\n", float64(moved)/(1<<30), secs, float64(moved)/1e6/secs, *dir)
	return 0
}
