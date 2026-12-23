package main

// The host's side of a cable pair (cable.go has what both computers do): the pairs set up here
// (pairs.json), each one an engine of this computer (engines.go makes them from engineSpecs, so a
// pair starts, stops, idles, chats and is lent to the network as the other engines are), the
// helper asked to hold its layers as the pair's server starts, the models this computer can run
// that way or send over the cable, a model or llama.cpp's programs copied from the computer at the
// other end, and the routes Models → Advanced → Cable pairs uses.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// PairSpec is a pair this computer hosts.
type PairSpec struct {
	ID         string  `json:"id"`         // its engine's id, and the model's name in the network
	Name       string  `json:"name"`       // shown: "Qwen4-35B-A3B-Uncensored Q8_0 (FX2 + FX1)"
	ModelName  string  `json:"model_name"` // the model alone: "Qwen4-35B-A3B-Uncensored Q8_0"
	Model      string  `json:"model"`      // its file here (the first part of a split one)
	Peer       string  `json:"peer"`       // the helper's device id
	PeerName   string  `json:"peer_name"`
	Share      int     `json:"share"` // percent of the layers the helper holds
	Port       int     `json:"port"`  // its server, on 127.0.0.1
	Context    int     `json:"context"`
	Lend       bool    `json:"lend"`
	ByNameOnly bool    `json:"by_name_only"`
	ParamsB    float64 `json:"params_b,omitempty"`
	GPUBytes   int64   `json:"gpu_bytes,omitempty"`
}

// PairLink is what an engine of a pair knows of its helper (EngineSpec.Pair).
type PairLink struct {
	Peer     string
	PeerName string
	Share    int
	HoldsGB  float64
}

var pairPortFirst = 8090 // pairs' servers listen on 127.0.0.1 from here (a variable, for tests)

// engineSpecs are the pairs as engines (EngineManager.reloadLocked adds them to engines.json's).
func (c *CableManager) engineSpecs() []EngineSpec {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	pairs := append([]PairSpec(nil), c.st.Pairs...)
	c.mu.Unlock()
	if len(pairs) == 0 {
		return nil
	}
	server := c.programs().Server
	if server == "" {
		server = "llama-server" // its start says it can't be found
	}
	out := make([]EngineSpec, 0, len(pairs))
	for _, p := range pairs {
		peer := c.peerName(p.Peer, p.PeerName)
		holds := round1(float64(p.GPUBytes) * float64(p.Share) / 100 / 1e9)
		out = append(out, EngineSpec{
			ID: p.ID, Name: p.Name,
			Note: fmt.Sprintf("Runs on this computer and %s together, joined by a Thunderbolt cable: %s holds %d%% of its layers.", peer, peer, p.Share),
			// -lv 4: at llama.cpp's default verbosity (3) its log doesn't say which device got
			// what, and pairUsesLayers reads that (Dec 14 2026: a pair that worked on FX2 and FX1
			// was stopped for want of the line).
			Command: []string{server, "-m", "{model}", "--host", "127.0.0.1", "--port", "{port}", "-c", "{context}",
				"-ngl", "99", "--rpc", "{rpc}", "-ts", fmt.Sprintf("%d,%d", p.Share, 100-p.Share), "--jinja", "-np", "1", "-lv", "4"},
			ModelPaths: []string{p.Model}, Port: p.Port, Context: p.Context,
			Thinking: []string{"off", "on"}, DefaultThinking: "on",
			StartSeconds: 900, FreeOllama: true,
			Lend: p.Lend, ByNameOnly: p.ByNameOnly, ParamsB: p.ParamsB,
			Pair: &PairLink{Peer: p.Peer, PeerName: peer, Share: p.Share, HoldsGB: holds},
		})
	}
	return out
}

// peerName is a computer's name as the network has it now (it may have been renamed).
func (c *CableManager) peerName(id, fallback string) string {
	if p, ok := c.peer(id); ok && p.hello.Name != "" {
		return p.hello.Name
	}
	if c.app.node != nil {
		for _, d := range c.app.node.devices() {
			if d.ID == id && d.Name != "" {
				return d.Name
			}
		}
	}
	return fallback
}

// helperReady says whether a pair's helper can hold its layers now, and why not: the engine is
// lent to the network only then (EngineManager.Lent).
func (c *CableManager) helperReady(peer string) (bool, string) {
	if c == nil {
		return false, "no cable here"
	}
	p, ok := c.peer(peer)
	if !ok {
		return false, c.peerName(peer, "The other computer") + " isn't at the other end of a cable now"
	}
	switch {
	case p.hello.Holding != "" && p.hello.Holding != c.app.config().DeviceName:
		return false, p.hello.Name + " is holding layers for " + p.hello.Holding
	case !p.hello.LendsMemory:
		return false, p.hello.Name + " hasn't turned on \"Lend this computer's memory over the cable\""
	case !p.hello.Layers:
		return false, p.hello.Name + " doesn't have llama.cpp's layer server"
	}
	why := c.llamaDiffers(p.hello, true) // cable_llama.go
	return why == "", why
}

// hostView is a pair hosted here, as the heartbeat and the page show it.
func (c *CableManager) hostView(p PairSpec) PairView {
	v := PairView{Role: "host", Peer: p.Peer, PeerName: c.peerName(p.Peer, p.PeerName), Engine: p.ID, Model: p.ModelName,
		Share: p.Share, HoldsGB: round1(float64(p.GPUBytes) * float64(p.Share) / 100 / 1e9), Lent: p.Lend, State: "stopped"}
	if c.app.engines != nil {
		v.State, v.Why = c.app.engines.StatusOf(p.ID)
	}
	if c.app.perf != nil {
		v.TokS = c.app.perf.Get(enginePrefix + p.ID).TokS
	}
	if v.State == "stopped" {
		if ok, why := c.helperReady(p.Peer); !ok {
			v.Why = why
		}
	}
	return v
}

// ---------- the pair's server starting and stopping ----------

// hostLink is a hosted pair's helper while its server runs: told every so often that the
// layers are still wanted, and told to let them go when the server ends.
type hostLink struct {
	c    *CableManager
	id   string
	peer cablePeerSeen
	fwd  *cableForwarder
	stop chan struct{}
	once sync.Once
}

// startHelper has the pair's helper hold its layers, and gives what the server is started with:
// where its layers are (--rpc) and its environment. end lets them go: it's called when the server
// ends, however it ends.
func (c *CableManager) startHelper(ctx context.Context, spec EngineSpec, say func(string)) (rpc string, env []string, end func(), err error) {
	pl := spec.Pair
	p, ok := c.peer(pl.Peer)
	if !ok {
		return "", nil, nil, fmt.Errorf("%s isn't at the other end of a cable now: check the cable, and that Chimera is open on %s", pl.PeerName, pl.PeerName)
	}
	p, differs := c.fitsNow(p) // cable_llama.go
	if differs != "" {
		return "", nil, nil, errors.New(differs + llamaWhere)
	}
	say(fmt.Sprintf("Asking %s to hold %d%% of the layers…", p.hello.Name, pl.Share))
	var got struct {
		Port int `json:"port"`
	}
	if err := c.ask(ctx, p, "POST", "/pair/layers", map[string]any{"model": spec.Name, "holds_gb": pl.HoldsGB}, &got, 90*time.Second); err != nil {
		return "", nil, nil, err
	}
	if got.Port <= 0 {
		return "", nil, nil, errors.New(p.hello.Name + " didn't say where its layer server is")
	}
	target := net.JoinHostPort(p.ip, strconv.Itoa(got.Port))
	h := &hostLink{c: c, id: spec.ID, peer: p, stop: make(chan struct{})}
	if bindsItself(spec.Command[0]) {
		rpc, env = target, []string{"GGML_RPC_BIND=" + p.from}
	} else {
		fwd, err := newCableForwarder(p.from, target)
		if err != nil {
			h.end()
			return "", nil, nil, err
		}
		h.fwd, rpc = fwd, fwd.Addr()
	}
	c.mu.Lock()
	old := c.hosting[spec.ID]
	c.hosting[spec.ID] = h
	c.mu.Unlock()
	if old != nil {
		old.endQuietly() // a server of it that ended without saying so: its helper holds the same layers for this one
	}
	go h.pings()
	return rpc, env, func() {
		c.mu.Lock()
		if c.hosting[spec.ID] == h {
			delete(c.hosting, spec.ID)
		}
		c.mu.Unlock()
		h.end()
	}, nil
}

func (h *hostLink) pings() {
	t := time.NewTicker(pairPingEvery)
	defer t.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-t.C:
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = h.c.ask(ctx, h.peer, "POST", "/pair/ping", map[string]string{}, nil, 10*time.Second)
		cancel()
	}
}

// end lets the helper's layers go.
func (h *hostLink) end() {
	h.once.Do(func() {
		close(h.stop)
		if h.fwd != nil {
			h.fwd.Close()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		_ = h.c.ask(ctx, h.peer, "POST", "/pair/layers/stop", map[string]string{}, nil, 4*time.Second)
		cancel()
	})
}

// endQuietly stops the pings and the forwarder, leaving the helper's layers to the start after it.
func (h *hostLink) endQuietly() {
	h.once.Do(func() {
		close(h.stop)
		if h.fwd != nil {
			h.fwd.Close()
		}
	})
}

// cableForwarder passes the pair's server's connections to the helper's layer server, sending
// them from this computer's address on the cable: for a llama-server that can't (bindsItself).
type cableForwarder struct {
	ln       net.Listener
	from, to string
	mu       sync.Mutex
	conns    map[net.Conn]bool
	closed   bool
	sent     atomic.Int64
}

func newCableForwarder(from, to string) (*cableForwarder, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	f := &cableForwarder{ln: ln, from: from, to: to, conns: map[net.Conn]bool{}}
	go f.serve()
	return f, nil
}

func (f *cableForwarder) Addr() string { return f.ln.Addr().String() }

func (f *cableForwarder) serve() {
	for {
		in, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.pass(in)
	}
}

func (f *cableForwarder) track(cs ...net.Conn) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return false
	}
	for _, c := range cs {
		f.conns[c] = true
	}
	return true
}

func (f *cableForwarder) pass(in net.Conn) {
	d := net.Dialer{Timeout: 5 * time.Second}
	if ip := net.ParseIP(f.from); ip != nil {
		d.LocalAddr = &net.TCPAddr{IP: ip}
	}
	out, err := d.Dial("tcp", f.to)
	if err != nil {
		in.Close()
		return
	}
	for _, c := range []net.Conn{in, out} {
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
	}
	if !f.track(in, out) {
		in.Close()
		out.Close()
		return
	}
	var wg sync.WaitGroup
	copyOne := func(dst, src net.Conn) {
		defer wg.Done()
		buf := make([]byte, 1<<20)
		n, _ := io.CopyBuffer(dst, src, buf)
		f.sent.Add(n)
		if tc, ok := dst.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}
	wg.Add(2)
	go copyOne(out, in)
	go copyOne(in, out)
	wg.Wait()
	in.Close()
	out.Close()
	f.mu.Lock()
	delete(f.conns, in)
	delete(f.conns, out)
	f.mu.Unlock()
}

func (f *cableForwarder) Close() {
	f.mu.Lock()
	f.closed = true
	for c := range f.conns {
		c.Close()
	}
	f.mu.Unlock()
	f.ln.Close()
}

// pairStartTrouble is why a pair's server can't reach its helper's layers, from its log: llama.cpp
// says so and goes on with the whole model on this computer, which wouldn't fit ("" when it doesn't).
func pairStartTrouble(logPath string) string {
	lines, err := logTail(logPath)
	if err != nil {
		return ""
	}
	for _, l := range lines {
		if pairTroubleRe.MatchString(l) {
			return strings.TrimSpace(l)
		}
	}
	return ""
}

var (
	pairTroubleRe = regexp.MustCompile(`(?i)failed to connect|cannot send from|rpc.*version mismatch|rpc hello exchange|rpc handshake failed|failed to (?:get|create) rpc`)
	pairLayersRe  = regexp.MustCompile(`RPC\d*\[[^\]]+\][^\n]*buffer size`)
)

// pairUsesLayers says whether a pair's server put part of the model on the layer server, from
// its log ("load_tensors: RPC0[169.254.37.164:50052] model buffer size = 14694.00 MiB"), which
// llama.cpp writes only at -lv 4 or more (engineSpecs starts it so).
func pairUsesLayers(logPath string) bool {
	f, err := os.Open(logPath)
	if err != nil {
		return false
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 8<<20))
	return pairLayersRe.Match(b)
}

// ---------- the models this computer can run as a pair, or send ----------

// PairModel is a model here that a pair can run (a GGUF llama.cpp reads), or that the computer
// at the other end can copy over the cable.
type PairModel struct {
	Key        string     `json:"key"` // its first file's digest when Ollama has it, else its path's
	Name       string     `json:"name"`
	Path       string     `json:"path"`
	Files      []PairFile `json:"files"`
	Bytes      int64      `json:"bytes"`
	GPUBytes   int64      `json:"gpu_bytes"`
	InputBytes int64      `json:"input_bytes"`
	Arch       string     `json:"arch,omitempty"`
	Quant      string     `json:"quant,omitempty"`
	ParamsB    float64    `json:"params_b,omitempty"`
	Context    int        `json:"context,omitempty"`
	From       string     `json:"from"` // "ollama", "folder" or "copied"
	Ollama     string     `json:"ollama,omitempty"`
	Reading    bool       `json:"reading,omitempty"` // not read yet: listed again soon
	Err        string     `json:"error,omitempty"`
	files      []string   // the files' paths here
}

// PairFile is one of a model's files.
type PairFile struct {
	Name   string `json:"name"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256,omitempty"` // known for Ollama's files: their names are their digests
}

// ollamaGGUF is a model in Ollama's store whose weights are GGUF files.
type ollamaGGUF struct {
	name  string
	files []PairFile
	blobs []string
}

// ollamaGGUFModels lists the models in this computer's Ollama store that llama.cpp can read:
// their weights are GGUF files (an MLX model's aren't).
func ollamaGGUFModels() []ollamaGGUF {
	var out []ollamaGGUF
	seen := map[string]bool{}
	for _, dir := range ollamaModelDirs() {
		for _, root := range []string{filepath.Join(dir, "manifests-v2"), filepath.Join(dir, "manifests")} {
			mans, _ := filepath.Glob(filepath.Join(root, "*", "*", "*", "*"))
			for _, m := range mans {
				rel, _ := filepath.Rel(root, m)
				seg := strings.Split(filepath.ToSlash(rel), "/")
				if len(seg) != 4 || strings.HasPrefix(seg[3], ".") {
					continue
				}
				name := seg[2] + ":" + seg[3]
				if seg[1] != "library" || (seg[0] != "ollama.com" && seg[0] != "registry.ollama.ai") {
					name = seg[0] + "/" + seg[1] + "/" + name
				}
				g, ok := ollamaManifestGGUF(dir, m, 0)
				if !ok || seen[g.blobs[0]] {
					continue
				}
				seen[g.blobs[0]] = true
				g.name = name
				out = append(out, g)
			}
		}
	}
	return out
}

func ollamaManifestGGUF(dir, path string, depth int) (ollamaGGUF, bool) {
	var g ollamaGGUF
	b, err := readSmall(path, 4<<20)
	if err != nil {
		return g, false
	}
	var man struct {
		Layers []struct {
			MediaType string `json:"mediaType"`
			Digest    string `json:"digest"`
			Size      int64  `json:"size"`
			From      string `json:"from"`
		} `json:"layers"`
		Manifests []struct {
			Digest string `json:"digest"`
		} `json:"manifests"`
	}
	if json.Unmarshal(b, &man) != nil {
		return g, false
	}
	for _, l := range man.Layers {
		if l.MediaType != "application/vnd.ollama.image.model" || !digestRe.MatchString(l.Digest) {
			continue
		}
		p := filepath.Join(dir, "blobs", strings.Replace(l.Digest, ":", "-", 1))
		st, err := os.Stat(p)
		if err != nil || !st.Mode().IsRegular() || !isGGUF(p) {
			return ollamaGGUF{}, false // an MLX model, or one not all here
		}
		name := filepath.Base(l.From)
		if name == "." || name == "/" || name == "" || !strings.HasSuffix(strings.ToLower(name), ".gguf") {
			name = ""
		}
		g.files = append(g.files, PairFile{Name: name, Bytes: st.Size(), SHA256: strings.TrimPrefix(l.Digest, "sha256:")})
		g.blobs = append(g.blobs, p)
	}
	if len(g.blobs) > 0 {
		return g, true
	}
	if depth == 0 {
		for _, sub := range man.Manifests {
			if !digestRe.MatchString(sub.Digest) {
				continue
			}
			if s, ok := ollamaManifestGGUF(dir, filepath.Join(dir, "blobs", strings.Replace(sub.Digest, ":", "-", 1)), 1); ok {
				return s, true
			}
		}
	}
	return g, false
}

func isGGUF(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 4)
	_, err = io.ReadFull(f, b)
	return err == nil && string(b) == "GGUF"
}

// pairModelsDir is where models copied over the cable go.
func (c *CableManager) pairModelsDir() string { return filepath.Join(c.app.dataDir, "pairs", "models") }

// ollamaLinks gives a model Ollama keeps in several files the names llama.cpp looks for its parts
// by (name-00001-of-00002.gguf, side by side): links to Ollama's files, in Chimera's data folder.
func (c *CableManager) ollamaLinks(g ollamaGGUF) (string, error) {
	if len(g.blobs) == 1 {
		return g.blobs[0], nil
	}
	dir := filepath.Join(c.app.dataDir, "pairs", "links", g.files[0].SHA256[:16])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	names := make([]string, len(g.blobs))
	base := ""
	if m := splitModelRe.FindStringSubmatch(g.files[0].Name); m != nil {
		base = m[1]
	}
	for i := range g.blobs {
		if base != "" {
			names[i] = fmt.Sprintf("%s-%05d-of-%05d.gguf", base, i+1, len(g.blobs))
		} else {
			names[i] = fmt.Sprintf("model-%05d-of-%05d.gguf", i+1, len(g.blobs))
		}
	}
	for i, b := range g.blobs {
		link := filepath.Join(dir, names[i])
		if cur, err := os.Readlink(link); err == nil && cur == b {
			continue
		}
		_ = os.Remove(link)
		if err := os.Symlink(b, link); err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, names[0]), nil
}

// Models lists the models this computer can run as a pair, or send over the cable: the GGUF
// models in its Ollama, those in folders the person added, and those copied over a cable.
func (c *CableManager) Models(ctx context.Context) []PairModel {
	var out []PairModel
	for _, g := range ollamaGGUFModels() {
		first, err := c.ollamaLinks(g)
		m := PairModel{Key: g.files[0].SHA256, Name: g.name, Path: first, Files: g.files, From: "ollama", Ollama: g.name, files: g.blobs}
		if err != nil {
			m.Err = err.Error()
		}
		out = append(out, m)
	}
	c.mu.Lock()
	folders := append([]string{c.pairModelsDir()}, c.st.Folders...)
	c.mu.Unlock()
	for i, dir := range folders {
		from := "folder"
		if i == 0 {
			from = "copied"
		}
		paths, _ := filepath.Glob(filepath.Join(dir, "*.gguf"))
		more, _ := filepath.Glob(filepath.Join(dir, "*", "*.gguf"))
		paths = append(paths, more...)
		sort.Strings(paths)
		for _, p := range paths {
			b := strings.ToLower(filepath.Base(p))
			if strings.HasPrefix(b, ".") || strings.Contains(b, "mmproj") || strings.HasSuffix(b, ".part") {
				continue
			}
			if m := splitModelRe.FindStringSubmatch(filepath.Base(p)); m != nil && m[2] != "00001" {
				continue
			}
			sum := sha256.Sum256([]byte(p))
			out = append(out, PairModel{Key: hex.EncodeToString(sum[:8]), Path: p, From: from})
		}
	}
	// What each holds, read from its headers (a model not read in a moment is listed as being read).
	seen := map[string]bool{}
	var kept []PairModel
	for _, m := range out {
		if m.Err == "" && m.Path != "" {
			l, parts, err, done := ggufReadSoon(m.Path, 400*time.Millisecond)
			switch {
			case !done:
				m.Reading = true
			case err != nil:
				m.Err = err.Error()
			default:
				if l.Kind == "mmproj" {
					continue // a vision projector, not a model
				}
				m.Bytes, m.GPUBytes, m.InputBytes = l.Bytes, l.gpuBytes(), l.InputBytes
				m.Arch, m.ParamsB, m.Context = l.Arch, l.paramsB(), l.Context
				m.Quant = quantInName(filepath.Base(m.Path))
				if m.From != "ollama" {
					m.Name = modelTitle(l, m.Path)
					m.files = parts
					m.Files = nil
					for _, p := range parts {
						if st, err := os.Stat(p); err == nil {
							m.Files = append(m.Files, PairFile{Name: filepath.Base(p), Bytes: st.Size()})
						}
					}
				}
			}
		}
		if m.Name == "" {
			m.Name = strings.TrimSuffix(filepath.Base(m.Path), ".gguf")
		}
		if m.Bytes == 0 {
			for _, f := range m.Files {
				m.Bytes += f.Bytes
			}
		}
		// The same model in two places (a folder and Ollama, say) once: the one read first.
		k := fmt.Sprintf("%d|%s", m.Bytes, m.Name)
		if m.From == "ollama" && len(m.Files) > 0 {
			k = m.Files[0].SHA256
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		kept = append(kept, m)
	}
	return kept
}

// modelTitle is a model's name from its header ("Qwen4-35B-A3B-Uncensored Q8_0"), else its file's.
func modelTitle(l ggufLayout, path string) string {
	name := strings.TrimSpace(l.Name)
	base := filepath.Base(path)
	if m := splitModelRe.FindStringSubmatch(base); m != nil {
		base = filepath.Base(m[1])
	}
	base = strings.TrimSuffix(base, ".gguf")
	if name == "" {
		return base
	}
	if q := quantInName(filepath.Base(path)); q != "" && !strings.Contains(strings.ToUpper(name), q) {
		name += " " + q
	}
	return name
}

var pairSlugRe = regexp.MustCompile(`[^a-z0-9.]+`)

// pairID is a pair's engine id from its model's name: "qwen4-35b-a3b-uncensored-q8-0-pair".
func pairID(name string, taken func(string) bool) string {
	s := strings.Trim(pairSlugRe.ReplaceAllString(strings.ToLower(name), "-"), "-.")
	if len(s) > 48 {
		s = strings.Trim(s[:48], "-.")
	}
	if s == "" {
		s = "model"
	}
	id := s + "-pair"
	for i := 2; taken(id); i++ {
		id = fmt.Sprintf("%s-pair-%d", s, i)
	}
	return id
}

// modelByKey finds one of this computer's models.
func (c *CableManager) modelByKey(ctx context.Context, key string) (PairModel, bool) {
	for _, m := range c.Models(ctx) {
		if m.Key == key {
			return m, true
		}
	}
	return PairModel{}, false
}

// serveModelFile sends one file of a model to the computer at the other end of the cable, from
// where it asks (a copy that stopped goes on), with a SHA-256 of what was sent after it.
func (c *CableManager) serveModelFile(w http.ResponseWriter, r *http.Request) {
	m, ok := c.modelByKey(r.Context(), r.URL.Query().Get("key"))
	if !ok || m.Reading || m.Err != "" {
		writeErr(w, 404, "No such model here.")
		return
	}
	i, err := strconv.Atoi(r.URL.Query().Get("part"))
	if err != nil || i < 0 || i >= len(m.files) {
		writeErr(w, 404, "No such file.")
		return
	}
	sendFileSummed(w, r, m.files[i])
}

// sendFileSummed sends a file, or the rest of it from a "Range: bytes=N-", with the SHA-256 of
// what it sent in a trailer (X-Chimera-Sum), so the copy knows it got what was read here.
func sendFileSummed(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, 404, "Can't read it here.")
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		writeErr(w, 404, "Can't read it here.")
		return
	}
	from := int64(0)
	if rg := r.Header.Get("Range"); rg != "" {
		n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"), 10, 64)
		if err != nil || n < 0 || n > st.Size() || !strings.HasSuffix(rg, "-") {
			writeErr(w, 416, "Only the rest of a file, from where a copy stopped.")
			return
		}
		from = n
	}
	if _, err := f.Seek(from, io.SeekStart); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	// No Content-Length: the sum comes after the file, in a trailer, which a response of a stated
	// length can't carry. X-Chimera-Size says how big the whole file is.
	w.Header().Set("Trailer", "X-Chimera-Sum")
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Chimera-Size", strconv.FormatInt(st.Size(), 10))
	if from > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, st.Size()-1, st.Size()))
		w.WriteHeader(206)
	} else {
		w.WriteHeader(200)
	}
	h := sha256.New()
	buf := make([]byte, 8<<20)
	if _, err := io.CopyBuffer(io.MultiWriter(w, h), io.LimitReader(f, st.Size()-from), buf); err != nil {
		return
	}
	w.Header().Set("X-Chimera-Sum", hex.EncodeToString(h.Sum(nil)))
}

// serveProgram sends one of llama.cpp's programs to the computer at the other end, when it runs on
// its own (selfContained): a build that loads libraries of its own beside it isn't sent.
func (c *CableManager) serveProgram(w http.ResponseWriter, r *http.Request, name string) {
	pr := c.programs()
	path := ""
	switch name {
	case "llama-server":
		path = pr.Server
	case "ggml-rpc-server":
		path = pr.Layers
	}
	if path == "" {
		writeErr(w, 404, "This computer doesn't have "+name+".")
		return
	}
	if !selfContained(path) {
		writeErr(w, 409, "This computer's "+name+" needs libraries of its own beside it, so it can't be sent alone.")
		return
	}
	sendFileSummed(w, r, path)
}

// ---------- copying over the cable ----------

// CableJob is what a pair setup is copying over the cable: a model, or llama.cpp's programs.
type CableJob struct {
	ID     int     `json:"id"`
	Kind   string  `json:"kind"` // "model", "programs", or "release" (llama.cpp's own build, from GitHub: cable_llama.go)
	Title  string  `json:"title"`
	State  string  `json:"state"` // running, done, failed, stopped
	Done   int64   `json:"done"`
	Total  int64   `json:"total"`
	Rate   float64 `json:"rate"`
	Line   string  `json:"line,omitempty"`
	Result string  `json:"result,omitempty"`
	Error  string  `json:"error,omitempty"`
	Path   string  `json:"path,omitempty"` // the model's first file here, once it's copied
}

// Job is the copy under way or the last one's result (until it's put away).
func (c *CableManager) Job() *CableJob {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.job == nil {
		return nil
	}
	j := *c.job
	return &j
}

func (c *CableManager) beginJob(kind, title string, total int64) (*CableJob, context.Context, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.job != nil && c.job.State == "running" {
		return nil, nil, errors.New("Something is being copied over the cable already.")
	}
	c.jobN++
	ctx, cancel := context.WithCancel(context.Background())
	c.job = &CableJob{ID: c.jobN, Kind: kind, Title: title, State: "running", Total: total}
	c.jobStop = cancel
	return c.job, ctx, nil
}

// jobNow is a job as it is at this moment, for an answer about it: the job goes on meanwhile.
func (c *CableManager) jobNow(j *CableJob) CableJob {
	c.mu.Lock()
	defer c.mu.Unlock()
	return *j
}

func (c *CableManager) finishJob(j *CableJob, ctx context.Context, result, path string, err error) {
	c.mu.Lock()
	switch {
	case err == nil:
		j.State, j.Result, j.Path = "done", result, path
	case ctx.Err() != nil:
		j.State, j.Error = "stopped", "Stopped. What was copied stays, and a copy started again goes on from there."
		if j.Kind == "release" {
			j.Error = "Stopped. What was downloaded stays, and Get llama.cpp goes on from there."
		}
	default:
		j.State, j.Error = "failed", err.Error()
	}
	j.Rate = 0
	c.jobStop = nil
	c.mu.Unlock()
	c.app.notify()
}

// StopJob stops the copy under way.
func (c *CableManager) StopJob() {
	c.mu.Lock()
	stop := c.jobStop
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// DismissJob puts away a finished copy's result.
func (c *CableManager) DismissJob(id int) {
	c.mu.Lock()
	if c.job != nil && c.job.ID == id && c.job.State != "running" {
		c.job = nil
	}
	c.mu.Unlock()
	c.app.notify()
}

// fetchSummed copies one file from the computer at the other end into dst, going on from a part
// copied before (dst+".part") and checking each stretch against the sum the sender sent after it;
// want, when known (Ollama's), is the whole file's SHA-256, checked at the end.
func (c *CableManager) fetchSummed(ctx context.Context, p cablePeerSeen, path, dst string, size int64, want string, progress func(int64)) error {
	part := dst + ".part"
	if st, err := os.Stat(dst); err == nil && st.Size() == size && size > 0 {
		progress(size)
		return nil // copied before, whole: a copy takes its name only once it checked out
	}
	whole := sha256.New()
	var have int64
	if st, err := os.Stat(part); err == nil && st.Size() <= size {
		have = st.Size()
		if want != "" { // the whole file's sum takes in what's there already
			f, err := os.Open(part)
			if err != nil {
				return err
			}
			_, err = io.Copy(whole, f)
			f.Close()
			if err != nil {
				return err
			}
		}
	} else {
		_ = os.Remove(part)
	}
	progress(have)
	cl := boundClient(p.from, 0)
	defer cl.CloseIdleConnections()
	for tries := 0; have < size; tries++ {
		if tries >= 4 {
			return fmt.Errorf("%s kept arriving wrong over the cable", filepath.Base(dst))
		}
		req, err := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort(p.ip, strconv.Itoa(p.port))+path, nil)
		if err != nil {
			return err
		}
		req.Header.Set("X-Chimera-Device", c.app.config().DeviceID)
		if have > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		resp, err := cl.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			time.Sleep(time.Second)
			continue
		}
		if resp.StatusCode != 200 && resp.StatusCode != 206 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			resp.Body.Close()
			var e struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(b, &e)
			if e.Error == "" {
				e.Error = resp.Status
			}
			return errors.New(p.hello.Name + ": " + e.Error)
		}
		f, err := os.OpenFile(part, os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			resp.Body.Close()
			return err
		}
		if _, err := f.Seek(have, io.SeekStart); err != nil {
			f.Close()
			resp.Body.Close()
			return err
		}
		stretch := sha256.New()
		start := have
		buf := make([]byte, 8<<20)
		var werr error
		for {
			n, rerr := resp.Body.Read(buf)
			if n > 0 {
				if _, err := f.Write(buf[:n]); err != nil {
					werr = err
					break
				}
				stretch.Write(buf[:n])
				if want != "" {
					whole.Write(buf[:n])
				}
				have += int64(n)
				progress(have)
			}
			if rerr != nil {
				if rerr != io.EOF {
					werr = rerr
				}
				break
			}
		}
		sum := resp.Trailer.Get("X-Chimera-Sum")
		resp.Body.Close()
		if err := f.Close(); err != nil && werr == nil {
			werr = err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if werr == nil && sum != "" && sum == hex.EncodeToString(stretch.Sum(nil)) {
			continue // this stretch arrived as it was sent
		}
		// It didn't arrive whole, or not as sent: back to where this stretch began.
		if err := os.Truncate(part, start); err != nil {
			return err
		}
		have = start
		if want != "" { // the whole sum again, up to there
			whole.Reset()
			f, err := os.Open(part)
			if err != nil {
				return err
			}
			_, err = io.Copy(whole, io.LimitReader(f, start))
			f.Close()
			if err != nil {
				return err
			}
		}
	}
	if want != "" && hex.EncodeToString(whole.Sum(nil)) != want {
		_ = os.Remove(part)
		return fmt.Errorf("%s isn't what %s has: copy it again", filepath.Base(dst), p.hello.Name)
	}
	return os.Rename(part, dst)
}

// CopyModel copies a model from the computer at the other end of the cable into this computer's
// pair models, in the background.
func (c *CableManager) CopyModel(peerID, key string) (*CableJob, error) {
	p, ok := c.peer(peerID)
	if !ok {
		return nil, errors.New("That computer isn't at the other end of a cable now.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	var models []PairModel
	err := c.ask(ctx, p, "GET", "/pair/models", nil, &models, 30*time.Second)
	cancel()
	if err != nil {
		return nil, err
	}
	var m PairModel
	for _, x := range models {
		if x.Key == key {
			m = x
		}
	}
	if m.Key == "" || len(m.Files) == 0 {
		return nil, errors.New(p.hello.Name + " doesn't have that model now.")
	}
	var total int64
	for _, f := range m.Files {
		total += f.Bytes
	}
	dir := filepath.Join(c.pairModelsDir(), strings.Trim(pairSlugRe.ReplaceAllString(strings.ToLower(m.Name), "-"), "-."))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var already int64
	for _, f := range m.Files {
		if st, err := os.Stat(filepath.Join(dir, copyName(m, f))); err == nil && st.Size() == f.Bytes {
			already += f.Bytes
		} else if st, err := os.Stat(filepath.Join(dir, copyName(m, f)+".part")); err == nil {
			already += st.Size()
		}
	}
	if free := diskFreeBytes(dir); free > 0 && free < total-already+(2<<30) {
		return nil, fmt.Errorf("There isn't room here for %s: it needs %.1f GB more, and %.1f GB is free.", m.Name, float64(total-already+(2<<30))/1e9, float64(free)/1e9)
	}
	j, jctx, err := c.beginJob("model", "Copying "+m.Name+" from "+p.hello.Name, total)
	if err != nil {
		return nil, err
	}
	go func() {
		var base int64
		started, last := time.Now(), time.Time{}
		var first string
		var err error
		for i, f := range m.Files {
			dst := filepath.Join(dir, copyName(m, f))
			if i == 0 {
				first = dst
			}
			err = c.fetchSummed(jctx, p, fmt.Sprintf("/pair/file?key=%s&part=%d", m.Key, i), dst, f.Bytes, f.SHA256, func(n int64) {
				c.mu.Lock()
				j.Done = base + n
				if el := time.Since(started).Seconds(); el > 1 {
					j.Rate = float64(j.Done-already) / el
				}
				j.Line = fmt.Sprintf("%s (%d of %d)", copyName(m, f), i+1, len(m.Files))
				c.mu.Unlock()
				if time.Since(last) > 500*time.Millisecond {
					last = time.Now()
					c.app.notify()
				}
			})
			if err != nil {
				break
			}
			base += f.Bytes
		}
		took := time.Since(started).Round(time.Second)
		c.finishJob(j, jctx, fmt.Sprintf("%s is here now (%.1f GB in %s, every byte checked).", m.Name, float64(total)/1e9, took), first, err)
		if err == nil {
			log.Printf("cable: copied %s from %s over the cable in %s", m.Name, p.hello.Name, took)
		}
	}()
	return j, nil
}

// copyName is a copied file's name here: its own, or for Ollama's files (named by their digests)
// the name it was made with, else one a split model's parts are found by.
func copyName(m PairModel, f PairFile) string {
	if f.Name != "" && !strings.HasPrefix(f.Name, "sha256-") {
		return f.Name
	}
	for i, g := range m.Files {
		if g == f {
			if len(m.Files) == 1 {
				return "model.gguf"
			}
			return fmt.Sprintf("model-%05d-of-%05d.gguf", i+1, len(m.Files))
		}
	}
	return "model.gguf"
}

// GetPrograms copies llama.cpp's programs this computer lacks from the computer at the other end
// into Chimera's own llama.cpp folder: only when the person asks for it here.
func (c *CableManager) GetPrograms(peerID string) (*CableJob, error) {
	p, ok := c.peer(peerID)
	if !ok {
		return nil, errors.New("That computer isn't at the other end of a cable now.")
	}
	have := c.programs()
	var want []string
	if have.Server == "" && p.hello.Server {
		want = append(want, "llama-server")
	}
	if have.Layers == "" && p.hello.Layers {
		want = append(want, "ggml-rpc-server")
	}
	if len(want) == 0 {
		return nil, errors.New("Nothing to get: " + p.hello.Name + " doesn't have the llama.cpp programs this computer lacks.")
	}
	j, jctx, err := c.beginJob("programs", "Getting llama.cpp's "+strings.Join(want, " and ")+" from "+p.hello.Name, 0)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(c.app.dataDir, "llama.cpp")
	go func() {
		var err error
		if err = os.MkdirAll(dir, 0o755); err == nil {
			for _, name := range want {
				dst := filepath.Join(dir, name)
				_ = os.Remove(dst + ".part")
				var size int64
				if size, err = programSize(jctx, c, p, name); err != nil {
					break
				}
				if err = c.fetchSummed(jctx, p, "/pair/program/"+name, dst, size, "", func(n int64) {
					c.mu.Lock()
					j.Done = n
					c.mu.Unlock()
				}); err != nil {
					break
				}
				if err = os.Chmod(dst, 0o755); err != nil {
					break
				}
			}
		}
		c.forgetPrograms()
		c.finishJob(j, jctx, "llama.cpp's "+strings.Join(want, " and ")+" are here now, in Chimera's own folder.", "", err)
	}()
	return j, nil
}

// programSize asks how big one of llama.cpp's programs is at the other end, or why it won't send it.
func programSize(ctx context.Context, c *CableManager, p cablePeerSeen, name string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+net.JoinHostPort(p.ip, strconv.Itoa(p.port))+"/pair/program/"+name, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Chimera-Device", c.app.config().DeviceID)
	cl := boundClient(p.from, 30*time.Second)
	defer cl.CloseIdleConnections()
	resp, err := cl.Do(req)
	if err != nil {
		return 0, fmt.Errorf("%s didn't answer over the cable (%v)", p.hello.Name, err)
	}
	defer resp.Body.Close() // only its size was wanted
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return 0, errors.New(p.hello.Name + ": " + e.Error)
	}
	n, err := strconv.ParseInt(resp.Header.Get("X-Chimera-Size"), 10, 64)
	if err != nil || n <= 0 {
		return 0, errors.New(p.hello.Name + " didn't say how big " + name + " is")
	}
	return n, nil
}

// ---------- setting pairs up ----------

// pairRequest is what the setup sends.
type pairRequest struct {
	Model      string `json:"model"` // a model's path here, as Models lists it
	Peer       string `json:"peer"`
	Share      int    `json:"share"`
	Context    int    `json:"context"`
	Lend       *bool  `json:"lend"`
	ByNameOnly *bool  `json:"by_name_only"`
}

// AddPair sets a pair up: its model here and the computer at the other end of the cable.
func (c *CableManager) AddPair(ctx context.Context, req pairRequest) (PairSpec, error) {
	var m PairModel
	for _, x := range c.Models(ctx) {
		if x.Path == req.Model {
			m = x
		}
	}
	if m.Path == "" {
		return PairSpec{}, errors.New("That model isn't one of this computer's.")
	}
	if m.Reading {
		if l, _, err := readGGUFModel(m.Path); err == nil {
			m.GPUBytes, m.ParamsB, m.Context, m.Reading = l.gpuBytes(), l.paramsB(), l.Context, false
		}
	}
	if m.Err != "" || m.Reading {
		return PairSpec{}, errors.New("That model can't be read: " + m.Err)
	}
	p, ok := c.peer(req.Peer)
	if !ok {
		return PairSpec{}, errors.New("That computer isn't at the other end of a cable now.")
	}
	if req.Share < 5 || req.Share > 95 {
		return PairSpec{}, errors.New("Each computer holds between 5% and 95% of the layers.")
	}
	ctxTokens := req.Context
	if ctxTokens <= 0 {
		ctxTokens = 32768
	}
	if m.Context > 0 && ctxTokens > m.Context {
		ctxTokens = m.Context
	}
	if ctxTokens < 2048 {
		ctxTokens = 2048
	}
	me := c.app.config().DeviceName
	// The engines' ids and ports, asked before the pairs are locked (the engines ask the pairs).
	var taken []string
	ports := map[int]bool{}
	if c.app.engines != nil {
		for _, v := range c.app.engines.Views() {
			taken = append(taken, strings.TrimPrefix(v.Model, enginePrefix))
		}
		ports = c.app.engines.Ports()
	}
	isTaken := func(id string) bool {
		for _, t := range taken {
			if t == id {
				return true
			}
		}
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, x := range c.st.Pairs {
		if x.Model == m.Path && x.Peer == req.Peer {
			return PairSpec{}, fmt.Errorf("%s is set up with %s already.", m.Name, p.hello.Name)
		}
		taken = append(taken, x.ID)
		ports[x.Port] = true
	}
	port := pairPortFirst
	for ports[port] || portBusy(port) {
		port++
	}
	spec := PairSpec{ID: pairID(m.Name, isTaken), ModelName: m.Name, Model: m.Path, Peer: p.hello.ID, PeerName: p.hello.Name,
		Share: req.Share, Port: port, Context: ctxTokens, Lend: req.Lend == nil || *req.Lend,
		ByNameOnly: req.ByNameOnly == nil || *req.ByNameOnly, ParamsB: m.ParamsB, GPUBytes: m.GPUBytes}
	spec.Name = fmt.Sprintf("%s (%s + %s)", m.Name, me, p.hello.Name)
	c.st.Pairs = append(c.st.Pairs, spec)
	c.ver++
	c.saveLocked()
	log.Printf("cable: set up %s with %s (%d%% of its layers there)", m.Name, p.hello.Name, req.Share)
	return spec, nil
}

// ChangePair changes a pair's share, window or lending.
func (c *CableManager) ChangePair(id string, ch map[string]json.RawMessage) (PairSpec, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := range c.st.Pairs {
		p := &c.st.Pairs[i]
		if p.ID != id {
			continue
		}
		if v, ok := ch["share"]; ok {
			var n int
			if json.Unmarshal(v, &n) != nil || n < 5 || n > 95 {
				return PairSpec{}, errors.New("Each computer holds between 5% and 95% of the layers.")
			}
			p.Share = n
		}
		if v, ok := ch["lend"]; ok {
			_ = json.Unmarshal(v, &p.Lend)
		}
		if v, ok := ch["by_name_only"]; ok {
			_ = json.Unmarshal(v, &p.ByNameOnly)
		}
		if v, ok := ch["context"]; ok {
			var n int
			if json.Unmarshal(v, &n) != nil || n < 2048 {
				return PairSpec{}, errors.New("A window of 2,048 tokens or more.")
			}
			p.Context = n
		}
		c.ver++
		c.saveLocked()
		return *p, nil
	}
	return PairSpec{}, errors.New("No such pair here.")
}

// RemovePair takes a pair away (its engine is stopped first; the model stays).
func (c *CableManager) RemovePair(id string) error {
	if c.app.engines != nil {
		c.app.engines.Stop(id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, p := range c.st.Pairs {
		if p.ID == id {
			c.st.Pairs = append(c.st.Pairs[:i], c.st.Pairs[i+1:]...)
			c.ver++
			c.saveLocked()
			return nil
		}
	}
	return errors.New("No such pair here.")
}

// ---------- the page's view and routes ----------

// CableView is Models → Advanced → Cable pairs.
type CableView struct {
	Supported  bool         `json:"supported"`
	Why        string       `json:"why,omitempty"`
	Links      []CableLink  `json:"links"`
	Peers      []PeerView   `json:"peers"`
	LendMemory bool         `json:"lend_memory"`
	Holding    string       `json:"holding,omitempty"` // the computer whose layers this one holds now
	Programs   ProgramsView `json:"programs"`
	Pairs      []PairHosted `json:"pairs"`
	Models     []PairModel  `json:"models"`
	Folders    []string     `json:"folders"`
	Job        *CableJob    `json:"job,omitempty"`
	Me         string       `json:"me"`
	UsableGB   float64      `json:"usable_gb"`
}

// PeerView is a computer at the other end of a cable, as the setup shows it.
type PeerView struct {
	pairHello
	IP   string `json:"ip"`
	From string `json:"from"`

	Differs string `json:"differs,omitempty"` // what to do about a llama.cpp there that doesn't fit this one (cable_llama.go)
}

// ProgramsView is llama.cpp's programs here.
type ProgramsView struct {
	llamaPrograms
	Binds   bool   `json:"binds"`   // its llama-server reaches the cable by itself (bindsItself)
	Picked  string `json:"picked"`  // a folder the person picked
	Servers bool   `json:"servers"` // its programs can be sent over a cable (selfContained)

	Get     string `json:"get,omitempty"`      // the words on the button that gets llama.cpp here, when there's one (cable_llama.go)
	GetNote string `json:"get_note,omitempty"` // and what it does
}

// PairHosted is a pair set up here, with how it's doing.
type PairHosted struct {
	PairSpec
	View PairView `json:"view"`
}

func (c *CableManager) View(ctx context.Context) CableView {
	v := CableView{Supported: cableSupported(), Me: c.app.config().DeviceName}
	if !v.Supported {
		v.Why = "Cable pairs run between Macs with Apple silicon for now."
	}
	v.UsableGB, _ = usableMemory(c.app.sysInfo())
	v.Links, _ = c.Report()
	for _, p := range c.Peers() {
		v.Peers = append(v.Peers, PeerView{pairHello: p.hello, IP: p.ip, From: p.from})
	}
	pr := c.programs()
	v.Programs = ProgramsView{llamaPrograms: pr}
	if pr.Server != "" {
		v.Programs.Binds = bindsItself(pr.Server)
	}
	v.Programs.Servers = (pr.Server == "" || selfContained(pr.Server)) && (pr.Layers == "" || selfContained(pr.Layers))
	c.mu.Lock()
	v.LendMemory = c.st.LendMemory
	v.Folders = append([]string{}, c.st.Folders...)
	v.Programs.Picked = c.st.Programs
	pairs := append([]PairSpec(nil), c.st.Pairs...)
	c.mu.Unlock()
	v.Holding = c.Holding()
	for _, p := range pairs {
		v.Pairs = append(v.Pairs, PairHosted{PairSpec: p, View: c.hostView(p)})
	}
	c.llamaView(&v) // cable_llama.go
	v.Models = c.Models(ctx)
	if v.Links == nil {
		v.Links = []CableLink{}
	}
	v.Job = c.Job()
	return v
}

func (c *CableManager) setLend(on bool) {
	c.mu.Lock()
	c.st.LendMemory = on
	c.saveLocked()
	c.mu.Unlock()
	c.Kick()
	c.app.notify()
}

func (a *App) cableRoutes(mux *http.ServeMux) {
	c := a.cable
	c.llamaRoutes(mux) // cable_llama.go
	mux.HandleFunc("GET /api/cable", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fresh") == "1" { // Check again: the cable and the computers at the other end, now
			c.askAgain()
			c.tick()
		}
		writeJSON(w, 200, c.View(r.Context()))
	})
	mux.HandleFunc("POST /api/cable/lend", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On bool `json:"on"`
		}
		if err := readJSON(r, &req, 1<<10); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		c.setLend(req.On)
		writeJSON(w, 200, c.View(r.Context()))
	})
	mux.HandleFunc("POST /api/cable/folders", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Add    string `json:"add"`
			Remove string `json:"remove"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		c.mu.Lock()
		if p := filepath.Clean(strings.TrimSpace(req.Add)); req.Add != "" {
			if st, err := os.Stat(p); err != nil || !st.IsDir() || !filepath.IsAbs(p) {
				c.mu.Unlock()
				writeErr(w, 400, "That isn't a folder here.")
				return
			}
			found := false
			for _, f := range c.st.Folders {
				found = found || f == p
			}
			if !found {
				c.st.Folders = append(c.st.Folders, p)
			}
		}
		if req.Remove != "" {
			for i, f := range c.st.Folders {
				if f == req.Remove {
					c.st.Folders = append(c.st.Folders[:i], c.st.Folders[i+1:]...)
					break
				}
			}
		}
		c.saveLocked()
		c.mu.Unlock()
		writeJSON(w, 200, c.View(r.Context()))
	})
	mux.HandleFunc("POST /api/cable/programs", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Folder string `json:"folder"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		p := strings.TrimSpace(req.Folder)
		if p != "" {
			p = filepath.Clean(p)
			if st, err := os.Stat(p); err != nil || !st.IsDir() || !filepath.IsAbs(p) {
				writeErr(w, 400, "That isn't a folder here.")
				return
			}
		}
		c.mu.Lock()
		c.st.Programs, c.st.OwnLlama = p, false
		c.saveLocked()
		c.mu.Unlock()
		c.programsChanged()
		writeJSON(w, 200, c.View(r.Context()))
	})
	mux.HandleFunc("GET /api/cable/peer/{id}/models", func(w http.ResponseWriter, r *http.Request) {
		p, ok := c.peer(r.PathValue("id"))
		if !ok {
			writeErr(w, 404, "That computer isn't at the other end of a cable now.")
			return
		}
		var models []PairModel
		if err := c.ask(r.Context(), p, "GET", "/pair/models", nil, &models, 30*time.Second); err != nil {
			writeErr(w, 502, err.Error())
			return
		}
		writeJSON(w, 200, models)
	})
	mux.HandleFunc("POST /api/cable/copy", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Peer string `json:"peer"`
			Key  string `json:"key"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := c.CopyModel(req.Peer, req.Key)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, c.jobNow(j))
	})
	mux.HandleFunc("POST /api/cable/get-programs", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Peer string `json:"peer"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		j, err := c.GetPrograms(req.Peer)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, c.jobNow(j))
	})
	mux.HandleFunc("POST /api/cable/stop", func(w http.ResponseWriter, r *http.Request) {
		c.StopJob()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/cable/dismiss", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID int `json:"id"`
		}
		_ = readJSON(r, &req, 1<<10)
		c.DismissJob(req.ID)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/cable/pairs", func(w http.ResponseWriter, r *http.Request) {
		var req pairRequest
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		p, err := c.AddPair(r.Context(), req)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		a.notify()
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("PATCH /api/cable/pairs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req map[string]json.RawMessage
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		p, err := c.ChangePair(r.PathValue("id"), req)
		if err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		a.notify()
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("DELETE /api/cable/pairs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := c.RemovePair(r.PathValue("id")); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		a.notify()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
