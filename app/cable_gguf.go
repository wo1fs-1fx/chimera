package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ggufLayout is what a GGUF model holds, read from its headers: enough for a cable pair
// (cable_pair.go) to say how big it is, how much of it goes on the GPUs and how to split that.
type ggufLayout struct {
	Arch      string // general.architecture: "qwen4exp"
	Name      string // general.name: "Qwen4-35B-A3B-Uncensored"
	SizeLabel string // general.size_label: "35B-A3B"
	Kind      string // general.type: "model", or "mmproj" for a vision projector
	Projector string // that one's kind: "qwen3vl_merger"
	Table     bool   // it holds a table of its own for every few words (per_layer_token_embd)
	MadeFor   bool   // it's made to run with one: Qwen4's and DeepSeek V4.1's, which some builds keep in a file apart
	Context   int    // <arch>.context_length
	Parts     int    // files it's split into (1 for one file)
	Tensors   int
	Params    int64 // elements in all its tensors
	Bytes     int64 // its tensors' bytes
	// InputBytes are the tensors llama.cpp keeps in the computer's own memory, never on a GPU:
	// token_embd, and per_layer_token_embd (Gemma 3n's and Qwen4's per-layer table, 21 GB of
	// Qwen4 35B at 8 bits, read a few rows a token from the drive). Bytes less these is what the
	// two computers' GPUs hold between them.
	InputBytes int64
}

// gpuBytes is what the GPUs hold of it.
func (l ggufLayout) gpuBytes() int64 { return l.Bytes - l.InputBytes }

// paramsB is its size in billions of parameters: the size its name gives ("Qwen4-35B-A3B" is 35),
// else a plain size label ("35B-A3B", "1.5B", "135M"), else what its tensors hold. An experts'
// label ("256x23B", "8x7B") is no total: Qwen4 35B's file says 256x23B.
func (l ggufLayout) paramsB() float64 {
	if n := sizeInName(l.Name); n > 0 {
		return n
	}
	label := strings.ToUpper(strings.TrimSpace(l.SizeLabel))
	if i := strings.IndexAny(label, "-_ "); i > 0 {
		label = label[:i]
	}
	if label != "" && !strings.Contains(label, "X") {
		mult := 0.0
		switch {
		case strings.HasSuffix(label, "B"):
			mult = 1
		case strings.HasSuffix(label, "M"):
			mult = 0.001
		case strings.HasSuffix(label, "T"):
			mult = 1000
		}
		if n, err := strconv.ParseFloat(label[:len(label)-1], 64); mult > 0 && err == nil && n > 0 {
			return round1(n * mult)
		}
	}
	return round1(float64(l.Params) / 1e9)
}

// sizeInName is the size a model's name gives, in billions of parameters (0 when it gives none).
func sizeInName(name string) float64 {
	m := sizeInNameRe.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil || n <= 0 {
		return 0
	}
	if strings.EqualFold(m[2], "M") {
		n /= 1000
	}
	return round1(n)
}

// sizeInNameRe finds a size in a model's name: "35B" in "Qwen4-35B-A3B-Uncensored", not "3.1" in
// "Llama-3.1-8B", nor an experts' "8x7B".
var sizeInNameRe = regexp.MustCompile(`(?i)(?:^|[-_ ])(\d+(?:\.\d+)?)([BM])(?:$|[-_ ])`)

// readGGUFFile reads one GGUF file's header and tensor list.
func readGGUFFile(path string) (ggufLayout, error) {
	var out ggufLayout
	f, err := os.Open(path)
	if err != nil {
		return out, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return out, err
	}
	cr := &countingReadr{r: bufio.NewReaderSize(f, 1<<20)}
	var head struct {
		Magic   [4]byte
		Version uint32
		Tensors uint64
		KVs     uint64
	}
	if err := binary.Read(cr, binary.LittleEndian, &head); err != nil || string(head.Magic[:]) != "GGUF" || head.Version < 2 || head.KVs > 1<<20 || head.Tensors > 1<<22 {
		return out, errNotGGUF
	}
	u64 := func() (uint64, error) {
		var n uint64
		err := binary.Read(cr, binary.LittleEndian, &n)
		return n, err
	}
	u32 := func() (uint32, error) {
		var n uint32
		err := binary.Read(cr, binary.LittleEndian, &n)
		return n, err
	}
	str := func() (string, error) {
		n, err := u64()
		if err != nil || n > 1<<24 {
			return "", errNotGGUF
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(cr, b); err != nil {
			return "", errNotGGUF
		}
		return string(b), nil
	}
	widths := map[uint32]int{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}
	var value func(t uint32) (uint64, string, error)
	value = func(t uint32) (uint64, string, error) {
		switch t {
		case 8:
			s, err := str()
			return 0, s, err
		case 9:
			et, err := u32()
			if err != nil {
				return 0, "", errNotGGUF
			}
			n, err := u64()
			if err != nil || n > 1<<28 {
				return 0, "", errNotGGUF
			}
			if w, ok := widths[et]; ok { // a list of numbers: skip it whole
				if _, err := io.CopyN(io.Discard, cr, int64(n)*int64(w)); err != nil {
					return 0, "", errNotGGUF
				}
				return 0, "", nil
			}
			for i := uint64(0); i < n; i++ {
				if _, _, err := value(et); err != nil {
					return 0, "", err
				}
			}
			return 0, "", nil
		}
		w, ok := widths[t]
		if !ok {
			return 0, "", errNotGGUF
		}
		b := make([]byte, 8)
		if _, err := io.ReadFull(cr, b[:w]); err != nil {
			return 0, "", errNotGGUF
		}
		return binary.LittleEndian.Uint64(b), "", nil
	}
	align := uint64(32)
	contexts := map[string]int{}
	for i := uint64(0); i < head.KVs; i++ {
		k, err := str()
		if err != nil {
			return out, err
		}
		t, err := u32()
		if err != nil {
			return out, errNotGGUF
		}
		num, s, err := value(t)
		if err != nil {
			return out, err
		}
		switch {
		case k == "general.architecture":
			out.Arch = s
		case k == "general.name":
			out.Name = s
		case k == "general.size_label":
			out.SizeLabel = s
		case k == "general.type":
			out.Kind = s
		case k == "clip.projector_type" || k == "clip.vision.projector_type":
			out.Projector = s
		case strings.HasSuffix(k, ".ple.layers"):
			out.MadeFor = true
		case k == "general.alignment" && num > 0 && num <= 1<<16:
			align = num
		case k == "split.count" && num > 0 && num < 1000:
			out.Parts = int(num)
		case strings.HasSuffix(k, ".context_length") && t != 8:
			contexts[strings.TrimSuffix(k, ".context_length")] = int(num)
		}
	}
	out.Context = contexts[out.Arch]
	type tinfo struct {
		name   string
		elems  int64
		offset uint64
	}
	ts := make([]tinfo, 0, head.Tensors)
	for i := uint64(0); i < head.Tensors; i++ {
		name, err := str()
		if err != nil {
			return out, err
		}
		nd, err := u32()
		if err != nil || nd > 8 {
			return out, errNotGGUF
		}
		elems := int64(1)
		for d := uint32(0); d < nd; d++ {
			n, err := u64()
			if err != nil {
				return out, errNotGGUF
			}
			elems *= int64(n)
		}
		if _, err := u32(); err != nil { // its type: its size comes from where the next one starts
			return out, errNotGGUF
		}
		off, err := u64()
		if err != nil {
			return out, errNotGGUF
		}
		ts = append(ts, tinfo{name, elems, off})
	}
	data := (uint64(cr.n) + align - 1) / align * align
	if data > uint64(st.Size()) {
		return out, errNotGGUF
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].offset < ts[j].offset })
	end := uint64(st.Size()) - data
	for i, t := range ts {
		next := end
		if i+1 < len(ts) {
			next = ts[i+1].offset
		}
		if next < t.offset || t.offset > end {
			return out, errNotGGUF
		}
		n := int64(next - t.offset)
		out.Bytes += n
		out.Params += t.elems
		if strings.HasPrefix(t.name, "token_embd.") || strings.HasPrefix(t.name, "per_layer_token_embd.") {
			out.InputBytes += n
			out.Table = out.Table || t.name[0] == 'p'
		}
	}
	out.Tensors = len(ts)
	if out.Parts == 0 {
		out.Parts = 1
	}
	return out, nil
}

// countingReadr counts what it read, so the tensors' data can be found after the header.
type countingReadr struct {
	r io.Reader
	n int64
}

func (c *countingReadr) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

// modelParts are a model's files: one, or every part of one split into several
// (name-00001-of-00002.gguf), which have to be side by side.
func modelParts(first string) ([]string, error) {
	m := splitModelRe.FindStringSubmatch(first)
	if m == nil {
		return []string{first}, nil
	}
	n, _ := strconv.Atoi(m[3])
	if m[2] != "00001" {
		return nil, fmt.Errorf("%s is part %s of %d: pick its first part", baseName(first), strings.TrimLeft(m[2], "0"), n)
	}
	var out []string
	for i := 1; i <= n; i++ {
		p := fmt.Sprintf("%s-%05d-of-%s.gguf", m[1], i, m[3])
		if !fileExists(p) {
			return nil, fmt.Errorf("its part %d of %d isn't beside it (%s)", i, n, baseName(p))
		}
		out = append(out, p)
	}
	return out, nil
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// ggufCache keeps what a model's files hold, by their paths, sizes and times: reading a big
// model's tensor list takes a moment.
var ggufCache = struct {
	sync.Mutex
	m map[string]ggufCached
}{m: map[string]ggufCached{}}

type ggufCached struct {
	key string
	l   ggufLayout
	err error
}

// readGGUFModel reads a model's files (every part of a split one) as one.
func readGGUFModel(first string) (ggufLayout, []string, error) {
	parts, err := modelParts(first)
	if err != nil {
		return ggufLayout{}, nil, err
	}
	var key strings.Builder
	for _, p := range parts {
		st, err := os.Stat(p)
		if err != nil {
			return ggufLayout{}, nil, err
		}
		fmt.Fprintf(&key, "%s|%d|%d;", p, st.Size(), st.ModTime().UnixNano())
	}
	ggufCache.Lock()
	c, ok := ggufCache.m[first]
	ggufCache.Unlock()
	if ok && c.key == key.String() {
		return c.l, parts, c.err
	}
	var all ggufLayout
	for i, p := range parts {
		l, err := readGGUFFile(p)
		if err != nil {
			if errors.Is(err, errNotGGUF) {
				err = fmt.Errorf("%s isn't a GGUF model llama.cpp can read", baseName(p))
			}
			all, parts = ggufLayout{}, nil
			ggufCache.Lock()
			ggufCache.m[first] = ggufCached{key.String(), all, err}
			ggufCache.Unlock()
			return all, nil, err
		}
		if i == 0 {
			all = l
			all.Parts = len(parts)
			continue
		}
		all.Tensors += l.Tensors
		all.Params += l.Params
		all.Bytes += l.Bytes
		all.InputBytes += l.InputBytes
	}
	ggufCache.Lock()
	ggufCache.m[first] = ggufCached{key: key.String(), l: all}
	ggufCache.Unlock()
	return all, parts, nil
}

// ggufReadSoon keeps a slow read from holding up a listing: what isn't read within the wait is
// read in the background, and listed once it is.
func ggufReadSoon(first string, wait time.Duration) (ggufLayout, []string, error, bool) {
	type res struct {
		l     ggufLayout
		parts []string
		err   error
	}
	ch := make(chan res, 1)
	go func() {
		l, p, err := readGGUFModel(first)
		ch <- res{l, p, err}
	}()
	select {
	case r := <-ch:
		return r.l, r.parts, r.err, true
	case <-time.After(wait):
		return ggufLayout{}, nil, nil, false
	}
}
