package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- stand-ins ----------

// eyesGGUF is a model file (or, for arch "clip", a vision file) with nothing in it but its header.
func eyesGGUF(t *testing.T, arch string, width int, more map[string]any) []byte {
	t.Helper()
	g := &ggufMaker{}
	g.set("general.architecture", arch)
	if arch == "clip" {
		g.set("general.type", "mmproj")
		g.set("clip.vision.projection_dim", width)
	} else {
		g.set(arch+".context_length", 262144)
		g.set(arch+".embedding_length", width)
	}
	for k, v := range more {
		g.set(k, v)
	}
	p := filepath.Join(t.TempDir(), "x.gguf")
	g.write(t, p)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// eyesHub gives the vision files of the list, small ones, from a page of its own.
type eyesHub struct {
	*bigHub
	file bigFileSpec // Qwen 4's
}

func newEyesHub(t *testing.T) *eyesHub {
	h := &eyesHub{bigHub: newBigHub(t)}
	was := bigOffers
	offers := slices.Clone(was())
	for i, o := range offers {
		offers[i].Builds = slices.Clone(o.Builds)
		for j, b := range o.Builds {
			b.Files = slices.Clone(b.Files)
			for k, f := range b.Files {
				if f.Role != "projector" {
					continue
				}
				data := append(eyesGGUF(t, "clip", 2048, map[string]any{"general.name": f.SaveAs}), bytes.Repeat([]byte(f.SaveAs), 200<<10/len(f.SaveAs))...)
				sum := sha256.Sum256(data)
				f.Size, f.SHA256 = int64(len(data)), hex.EncodeToString(sum[:])
				h.mu.Lock()
				h.files["/"+f.Repo+"/resolve/"+f.Rev+"/"+f.Path] = data
				h.mu.Unlock()
				b.Files[k] = f
				if o.ID == "qwen4-35b" {
					h.file = f
				}
			}
			offers[i].Builds[j] = b
		}
	}
	bigOffers = func() []bigOffer { return offers }
	t.Cleanup(func() { bigOffers = was })
	return h
}

// asks is how often the file was asked for, and from where on.
func (h *eyesHub) asks(f bigFileSpec) (out []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range h.asked {
		if at, ok := strings.CutPrefix(a, "/"+f.Repo+"/resolve/"+f.Rev+"/"+f.Path+" "); ok {
			out = append(out, at)
		}
	}
	return out
}

// eyesOllamaServer is an Ollama with a store on disk, as far as making models goes. As the real one does it names the first
// of a model's files alone, takes none beside "from", and tells a vision file by its header.
type eyesOllamaServer struct {
	t     *testing.T
	store modelStore
	srv   *httptest.Server

	mu      sync.Mutex
	made    []map[string]any // what /api/create was asked
	pushed  int
	spoils  func(m map[string]any) // changes a manifest before it's written
	hold    chan struct{}          // a model is made only once this is closed
	noSight bool                   // it never says that a model sees
	removed []string
}

func newEyesOllama(t *testing.T) *eyesOllamaServer {
	o := &eyesOllamaServer{t: t, store: newModelStore(t)}
	t.Setenv("OLLAMA_MODELS", o.store.dir)
	o.srv = httptest.NewServer(http.HandlerFunc(o.serve))
	t.Cleanup(o.srv.Close)
	return o
}

func (o *eyesOllamaServer) path(name string) string {
	n, tag, _ := strings.Cut(name, ":")
	return filepath.Join(o.store.dir, "manifests-v2", "ollama.com", "library", n, tag)
}

func (o *eyesOllamaServer) manifest(name string) map[string]any {
	b, err := os.ReadFile(o.path(name))
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

type eyesLayer struct{ kind, digest, from string }

func (o *eyesOllamaServer) layers(name string) (out []eyesLayer) {
	m := o.manifest(name)
	if m == nil {
		return nil
	}
	for _, l := range m["layers"].([]any) {
		x := l.(map[string]any)
		from, _ := x["from"].(string)
		out = append(out, eyesLayer{strings.TrimPrefix(x["mediaType"].(string), ollamaLayer), x["digest"].(string), from})
	}
	return out
}

func (o *eyesOllamaServer) write(name string, m map[string]any) {
	p := o.path(name)
	_ = os.Remove(p)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(mustJSON(m)), 0o644); err != nil {
		o.t.Error(err)
	}
}

func (o *eyesOllamaServer) text(digest string) []byte {
	b, _ := os.ReadFile(filepath.Join(o.store.dir, "blobs", strings.Replace(digest, ":", "-", 1)))
	return b
}

// make writes a model down as /api/create does.
func (o *eyesOllamaServer) make(q map[string]any) error {
	var ls []any
	add := func(kind, digest, from string) {
		l := map[string]any{"mediaType": ollamaLayer + kind, "digest": digest, "size": len(o.text(digest))}
		if from != "" {
			l["from"] = from
		}
		ls = append(ls, l)
	}
	files, _ := q["files"].(map[string]any)
	var names []string
	for n := range files {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		d := files[n].(string)
		b := o.text(d)
		if len(b) == 0 {
			return os.ErrNotExist
		}
		kind := "model"
		if bytes.Contains(b[:min(200, len(b))], []byte("clip")) {
			kind = "projector"
		}
		add(kind, d, n)
	}
	for _, k := range []string{"template", "system"} {
		if s, _ := q[k].(string); s != "" {
			add(k, o.store.blob(s), "")
		}
	}
	if l, _ := q["license"].([]any); len(l) > 0 {
		for _, x := range l {
			add("license", o.store.blob(x.(string)), "")
		}
	}
	if p, ok := q["parameters"]; ok {
		add("params", o.store.blob(mustJSON(p)), "")
	}
	if p, ok := q["messages"]; ok {
		add("messages", o.store.blob(mustJSON(p)), "")
	}
	cfg := map[string]any{"model_format": "gguf"}
	for _, k := range []string{"renderer", "parser", "requires"} {
		if v, ok := q[k]; ok {
			cfg[k] = v
		}
	}
	m := map[string]any{"schemaVersion": 2, "config": map[string]any{"mediaType": "application/vnd.docker.container.image.v1+json", "digest": o.store.blob(mustJSON(cfg))}, "layers": ls}
	if o.spoils != nil {
		o.spoils(m)
	}
	o.write(q["model"].(string), m)
	return nil
}

func (o *eyesOllamaServer) serve(w http.ResponseWriter, r *http.Request) {
	var q map[string]any
	if r.Method != "HEAD" && !strings.HasPrefix(r.URL.Path, "/api/blobs/") {
		_ = json.NewDecoder(r.Body).Decode(&q)
	}
	named := func() string { s, _ := q["model"].(string); return s }
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case r.URL.Path == "/api/version":
		writeJSON(w, 200, map[string]string{"version": "0.40.21"})
	case r.URL.Path == "/api/ps":
		writeJSON(w, 200, map[string]any{"models": []any{}})
	case r.URL.Path == "/api/tags":
		var out []any
		all, _ := filepath.Glob(filepath.Join(o.store.dir, "manifests-v2", "ollama.com", "library", "*", "*"))
		for _, p := range all {
			b, _ := os.ReadFile(p)
			sum := sha256.Sum256(b)
			out = append(out, map[string]any{"name": filepath.Base(filepath.Dir(p)) + ":" + filepath.Base(p), "digest": hex.EncodeToString(sum[:]), "size": 4_000_000_000,
				"details": map[string]any{"family": "qwen4exp", "parameter_size": "35B", "quantization_level": "Q4_K_M"}})
			var m map[string]any
			if json.Unmarshal(b, &m); m["remote_host"] != nil {
				out[len(out)-1].(map[string]any)["remote_host"], out[len(out)-1].(map[string]any)["remote_model"] = m["remote_host"], m["remote_model"]
			}
		}
		writeJSON(w, 200, map[string]any{"models": out})
	case r.URL.Path == "/api/show":
		ls := o.layers(named())
		if ls == nil {
			writeErr(w, 404, "model not found")
			return
		}
		var cfg map[string]any
		_ = json.Unmarshal(o.text(o.manifest(named())["config"].(map[string]any)["digest"].(string)), &cfg)
		show := map[string]any{"details": map[string]any{"format": cfg["model_format"]}, "renderer": cfg["renderer"], "parser": cfg["parser"]}
		caps, from, info := []string{"completion", "tools"}, "", map[string]any{}
		for _, l := range ls {
			p := filepath.Join(o.store.dir, "blobs", strings.Replace(l.digest, ":", "-", 1))
			switch l.kind {
			case "model":
				if from == "" {
					from = "FROM " + p + "\n"
					h := ggufHead(p)
					info["general.architecture"], info[h.Arch+".embedding_length"], info[h.Arch+".context_length"] = h.Arch, h.Width, h.Context
				} else {
					info["split.count"] = 2
				}
			case "projector":
				if !o.noSight {
					caps = append(caps, "vision")
				}
				from += "FROM " + p + "\n"
			case "system":
				show["system"] = string(o.text(l.digest))
			case "template":
				show["template"], show["template_source"] = string(o.text(l.digest)), "template"
			}
		}
		show["capabilities"], show["modelfile"], show["model_info"] = caps, "# Modelfile\n"+from+"PARSER qwen4\n", info
		writeJSON(w, 200, show)
	case strings.HasPrefix(r.URL.Path, "/api/blobs/"):
		d := strings.TrimPrefix(r.URL.Path, "/api/blobs/")
		if r.Method == "HEAD" {
			if o.text(d) == nil {
				w.WriteHeader(404)
			}
			return
		}
		b, _ := io.ReadAll(r.Body)
		if o.store.blob(string(b)) != d {
			writeErr(w, 400, "digest mismatch")
			return
		}
		o.pushed++
		w.WriteHeader(201)
	case r.URL.Path == "/api/create":
		if h := o.hold; h != nil {
			o.mu.Unlock()
			select {
			case <-h:
			case <-r.Context().Done():
			}
			o.mu.Lock()
			if r.Context().Err() != nil {
				return
			}
		}
		o.made = append(o.made, q)
		if err := o.make(q); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		_, _ = io.WriteString(w, `{"status":"writing manifest"}`+"\n"+`{"status":"success"}`+"\n")
	case r.URL.Path == "/api/copy":
		m := o.manifest(q["source"].(string))
		o.write(q["destination"].(string), m)
	case r.URL.Path == "/api/delete":
		o.removed = append(o.removed, named())
		if os.Remove(o.path(named())) != nil {
			writeErr(w, 404, "model not found")
		}
	default:
		writeErr(w, 404, r.URL.Path)
	}
}

// eyesApp is an app on that Ollama.
func eyesApp(t *testing.T, o *eyesOllamaServer) *App {
	t.Helper()
	a := NewApp(t.TempDir(), 0, 0, o.srv.URL)
	a.cfg.AutoStartOllama = false
	t.Cleanup(func() { a.QuitFor("test") })
	a.ollama.check()
	return a
}

func (w *eyesWork) stateOf(key string) string { return w.View(false).Rows[key].State }

// look has the app look at Ollama's models again.
func look(a *App) { a.ollama.Refresh(); a.ollama.check() }

// twoPartModel is a model in two files that was made from another, as an uncensored one with a prompt of its own is.
func twoPartModel(o *eyesOllamaServer, name string) []eyesLayer {
	t := o.t
	one := o.store.blob(string(eyesGGUF(t, "qwen4exp", 2048, map[string]any{"split.count": 2})))
	two := o.store.blob(string(eyesGGUF(t, "qwen4exp", 2048, map[string]any{"split.no": 1})))
	layer := func(kind, digest, from string) map[string]any {
		return map[string]any{"mediaType": ollamaLayer + kind, "digest": digest, "from": from}
	}
	o.write(name, map[string]any{"config": map[string]any{"digest": o.store.blob(`{"model_format":"gguf","renderer":"qwen4","parser":"qwen4","requires":"0.35.0"}`)}, "layers": []any{
		layer("model", one, "qwen4-uncensored:q4"), layer("model", two, "qwen4-uncensored:q4"), layer("system", o.store.blob("You write code."), "qwen4-uncensored:q4"),
		layer("license", o.store.blob("Apache 2.0"), ""), layer("license", o.store.blob("and the maker's own"), ""),
		layer("params", o.store.blob(`{"num_ctx":8192,"stop":["<|im_end|>"],"temperature":0.2}`), ""), layer("messages", o.store.blob(`[{"role":"user","content":"hi"}]`), "")}})
	return o.layers(name)
}

// ---------- the tests ----------

// The file for a model goes by the design and width in its header, whatever it's called, and is pinned.
func TestWhichVisionFileFits(t *testing.T) {
	for _, c := range []struct {
		h    modelHead
		file string
	}{
		{modelHead{Arch: "qwen4exp", Width: 2048}, "mmproj-Qwen4-35B-A3B-BF16.gguf"},
		{modelHead{Arch: "qwen4exp", Width: 2560}, "mmproj-Qwen3.8-Flash-Next-f16.gguf"},
		{modelHead{Arch: "nemochonk", Width: 3072}, "mmproj-NemoChonk-Nano-95B-A7B-Preview-Q8_0.gguf"},
		{modelHead{Arch: "qwen4exp", Width: 4096}, ""}, {modelHead{Arch: "qwen3", Width: 2048}, ""}, {modelHead{}, ""},
	} {
		f, ok := eyesFor(c.h)
		if ok != (c.file != "") || f.SaveAs != c.file || ok && (len(f.SHA256) != 64 || f.Size < 500<<20 || len(f.Rev) != 40) {
			t.Errorf("%+v: %+v", c.h, f)
		}
		if got, known := eyesByDigest("sha256:" + f.SHA256); ok && (!known || got.SaveAs != c.file) {
			t.Errorf("%s by its digest: %+v", c.file, got)
		}
	}
	p := filepath.Join(t.TempDir(), "m.gguf")
	os.WriteFile(p, eyesGGUF(t, "qwen4exp", 2048, nil), 0o644)
	if h := ggufHead(p); h != (modelHead{Context: 262144, Arch: "qwen4exp", Width: 2048}) {
		t.Errorf("read from a file: %+v", h)
	}
}

// A model in Ollama gets its vision file with one press: everything else about it stays as it was, a second one that takes
// the same file doesn't download it again, and it can be taken out.
func TestAModelInOllamaGetsItsVisionFile(t *testing.T) {
	hub, o := newEyesHub(t), newEyesOllama(t)
	was := twoPartModel(o, "qwen4-code:latest")
	twoPartModel(o, "qwen4-uncensored:q4")
	dense := o.store.blob(string(eyesGGUF(t, "qwen3", 2560, nil)))
	o.write("plain:4b", map[string]any{"config": map[string]any{"digest": o.store.blob(`{"model_format":"gguf"}`)}, "layers": []any{map[string]any{"mediaType": ollamaLayer + "model", "digest": dense}}})
	o.write("mlx:35b", map[string]any{"config": map[string]any{"digest": o.store.blob(`{"model_format":"safetensors"}`)}, "layers": []any{map[string]any{"mediaType": ollamaLayer + "model", "digest": was[0].digest}}})
	o.write("sees:35b", map[string]any{"config": map[string]any{"digest": o.store.blob(`{"model_format":"gguf"}`)}, "layers": []any{map[string]any{"mediaType": ollamaLayer + "model", "digest": was[0].digest},
		map[string]any{"mediaType": ollamaLayer + "projector", "digest": o.store.blob(string(eyesGGUF(t, "clip", 2048, map[string]any{"general.name": "another"})))}}}) // it sees with one of its own
	a := eyesApp(t, o)
	v := a.eyes.View(false)
	const code, other = eyesOllama + "qwen4-code:latest", eyesOllama + "qwen4-uncensored:q4"
	if len(v.Rows) != 2 || v.Rows[code].State != "missing" || v.Rows[code].Bytes != hub.file.Size || v.Rows[other].State != "missing" {
		t.Fatalf("what lacks one: %+v", v.Rows)
	}
	if _, err := a.eyes.Add(eyesOllama+"plain:4b", ""); err == nil {
		t.Error("a model that no vision file is known for takes one")
	}

	// One of them has been timed as it is, the other as the file that had its name before.
	digest := func(name string) (m ModelInfo) {
		tags, err := a.ollama.Client().Tags(context.Background())
		for _, x := range tags {
			if x.Name == name {
				m = ModelInfo{Name: name, Digest: x.Digest}
			}
		}
		if err != nil || m.Digest == "" {
			t.Fatalf("Ollama doesn't list %s: %v", name, err)
		}
		return m
	}
	timed, not := digest("qwen4-code:latest"), digest("qwen4-uncensored:q4")
	a.perf.RecordTest(timed.Name, modelTest{Of: timedOf(timed, "0.40.21", anIMac), TokS: 25}, ChatStats{EvalCount: 100, EvalDuration: 4e9})
	a.perf.RecordTest(not.Name, modelTest{Of: timedOf(ModelInfo{Digest: "sha256:0123456789abcdef"}, "0.40.21", anIMac), TokS: 25}, ChatStats{EvalCount: 100, EvalDuration: 4e9})

	hub.hold.Store(64 << 10)
	if n, err := a.eyes.Add("", ""); n != 2 || err != nil { // every one that lacks it
		t.Fatal(n, err)
	}
	eventually(t, "the first to come", func() bool { return a.eyes.stateOf(code) == "getting" || a.eyes.stateOf(other) == "getting" })
	if x, y := a.eyes.stateOf(code), a.eyes.stateOf(other); x == y || x != "waiting" && y != "waiting" {
		t.Errorf("one after the other: %s, %s", x, y)
	}
	a.eyes.Add(code, "") // pressed once more
	a.eyes.mu.Lock()
	n := len(a.eyes.list)
	a.eyes.mu.Unlock()
	if n != 2 {
		t.Errorf("%d on the list", n)
	}
	hub.hold.Store(0)
	eventually(t, "both to have it", a.eyes.atRest)
	if left, _ := filepath.Glob(o.path(eyesTry + ":*")); len(left) > 0 {
		t.Errorf("what it was tried on is left: %v", left)
	}
	look(a)
	if x, y := a.eyes.stateOf(code), a.eyes.stateOf(other); x != "added" || y != "added" {
		t.Fatalf("afterwards: %s, %s (%+v)", x, y, a.eyes.View(false).Rows)
	}
	if n := hub.asks(hub.file); len(n) != 1 || o.pushed != 1 {
		t.Errorf("downloaded %d times, given to Ollama %d times", len(n), o.pushed)
	}
	// What it was timed at goes on counting: it's the same model.
	is := digest(timed.Name)
	if x := a.perf.Get(timed.Name).Test.fits(is); is.Digest == timed.Digest || x == nil || x.Of != timedOf(is, "0.40.21", anIMac) || x.TokS != 25 {
		t.Errorf("timed before it got its file: %+v", x)
	}
	if x := NewPerfStore(a.dataDir).Get(timed.Name).Test.fits(is); x == nil {
		t.Error("it isn't kept on the drive")
	}
	if x := a.perf.Get(not.Name).Test.fits(digest(not.Name)); x != nil {
		t.Errorf("another file's timing counts for it: %+v", x)
	}
	now := o.layers("qwen4-code:latest")
	var plain []eyesLayer
	for _, l := range now {
		if l.kind == "projector" {
			if l.digest != "sha256:"+hub.file.SHA256 {
				t.Errorf("another file: %+v", l)
			}
			continue
		}
		plain = append(plain, l)
	}
	same := func(a, b []eyesLayer) bool { // but for what its files are called, and their order
		key := func(ls []eyesLayer) (out []string) {
			for _, l := range ls {
				if l.kind == "params" || l.kind == "messages" {
					var v any
					_ = json.Unmarshal(o.text(l.digest), &v)
					l.digest = mustJSON(v)
				}
				out = append(out, l.kind+" "+l.digest)
			}
			slices.Sort(out)
			return out
		}
		return slices.Equal(key(a), key(b))
	}
	if !same(plain, was) || now[0].kind != "model" || now[0].from != "model-00001-of-00002.gguf" || now[0].digest != was[0].digest || now[1].digest != was[1].digest {
		t.Errorf("more of it changed than its eyes:\n%+v\nwas\n%+v", now, was)
	}
	var cfg map[string]any
	json.Unmarshal(o.text(o.manifest("qwen4-code:latest")["config"].(map[string]any)["digest"].(string)), &cfg)
	if cfg["renderer"] != "qwen4" || cfg["parser"] != "qwen4" || cfg["requires"] != "0.35.0" {
		t.Errorf("how it's spoken to: %v", cfg)
	}
	m := a.ollama.State().Models
	if i := slices.IndexFunc(m, func(m ModelInfo) bool { return m.Name == "qwen4-code:latest" }); i < 0 || !m[i].HasCap("vision") {
		t.Errorf("it isn't listed as seeing: %+v", m)
	}
	for _, x := range m {
		if isEyesTry(x.Name) {
			t.Error("the one it was tried on is listed")
		}
	}
	if left, _ := os.ReadDir(a.eyes.dir()); len(left) > 0 {
		t.Errorf("a second copy is left: %v", left)
	}
	if err := a.giveOllamaEyes(context.Background(), "sees:35b", hub.file, nil, func() {}); err == nil || len(o.layers("sees:35b")) != 2 {
		t.Errorf("one with a vision file of its own gets a second: %v, %v", err, o.layers("sees:35b"))
	}
	if _, err := a.eyes.Add(code, ""); err == nil {
		t.Error("it's offered another")
	}

	hold := make(chan struct{})
	goOn := sync.OnceFunc(func() { close(hold) })
	t.Cleanup(goOn)
	o.mu.Lock()
	o.hold = hold
	o.mu.Unlock()
	took := make(chan error, 1)
	go func() { took <- a.eyes.Take(context.Background(), code) }()
	eventually(t, "it to be under way", func() bool { return !a.eyes.atRest() })
	second := make(chan error, 1)
	go func() { second <- a.eyes.Take(context.Background(), code) }()
	select {
	case err := <-second:
		if err == nil {
			t.Error("two took it out at once")
		}
	case <-time.After(3 * time.Second):
		t.Error("two take it out at once")
	}
	if work := a.inTheWay(); !slices.ContainsFunc(work, func(w workItem) bool {
		return strings.Contains(w.What, "a vision file is being taken out of qwen4-code:latest")
	}) {
		t.Errorf("quitting would cut off: %v", work)
	}
	goOn()
	if err := <-took; err != nil {
		t.Fatal(err)
	}
	look(a)
	if back := o.layers("qwen4-code:latest"); !same(back, was) || a.eyes.stateOf(code) != "missing" || a.eyes.stateOf(other) != "added" {
		t.Errorf("taken out: %+v; %+v", back, a.eyes.View(false).Rows)
	}
	if err := a.eyes.Take(context.Background(), code); err == nil {
		t.Error("taken out twice")
	}
	if tries := o.made; len(tries) != 3 || slices.ContainsFunc(tries, func(q map[string]any) bool { return !isEyesTry(q["model"].(string)) }) {
		t.Errorf("a model was made in the place of the one that's there: %v", tries)
	}
}

// What goes wrong leaves the model as it was, and says why. A stopped download goes on where it was.
func TestAVisionFileThatDoesntGoInLeavesTheModelAlone(t *testing.T) {
	hub, o := newEyesHub(t), newEyesOllama(t)
	was := twoPartModel(o, "qwen4:q4")
	dlAgainWas := dlAgain
	dlAgain = time.Millisecond
	t.Cleanup(func() { dlAgain = dlAgainWas })
	a := eyesApp(t, o)
	const key = eyesOllama + "qwen4:q4"
	untouched := func(what string) {
		t.Helper()
		look(a)
		if now := o.layers("qwen4:q4"); !slices.Equal(now, was) {
			t.Errorf("%s: it changed: %+v", what, now)
		}
		all, _ := filepath.Glob(filepath.Join(o.store.dir, "manifests-v2", "ollama.com", "library", "*", "*"))
		if len(all) != 1 {
			t.Errorf("%s: %v is left", what, all)
		}
	}
	add := func(what string) EyesRow {
		t.Helper()
		if _, err := a.eyes.Add(key, ""); err != nil {
			t.Fatal(what, err)
		}
		eventually(t, what, a.eyes.atRest)
		return a.eyes.View(false).Rows[key]
	}

	hub.gone.Store(hub.file.Path)
	if r := add("a file that's gone"); r.State != "failed" || !strings.Contains(r.Error, "404") {
		t.Errorf("a file that's gone from its page: %+v", r)
	}
	hub.gone.Store("")
	hub.wrong.Store(1)
	if r := add("a wrong file"); r.State != "failed" || r.Error != "It came out different from the published file, so it was thrown away." {
		t.Errorf("a file that came out wrong: %+v", r)
	}
	untouched("a file that came out wrong")

	hub.anew()
	hub.hold.Store(64 << 10) // it stops coming there
	a.eyes.Add(key, "")
	eventually(t, "some of it to come", func() bool { r := a.eyes.View(false).Rows[key]; return r.State == "getting" && r.Done >= 64<<10 })
	if work := a.inTheWay(); !slices.ContainsFunc(work, func(w workItem) bool { return strings.Contains(w.What, "a vision file is being added to qwen4:q4") }) {
		t.Errorf("quitting would cut off: %v", work)
	}
	if !a.eyes.Stop(key, "") {
		t.Error("it can't be stopped")
	}
	eventually(t, "the stop", a.eyes.atRest)
	hub.hold.Store(0)
	if s := a.eyes.stateOf(key); s != "missing" {
		t.Errorf("stopped: %s", s)
	}
	o.spoils = func(m map[string]any) { m["layers"] = m["layers"].([]any)[1:] } // an Ollama that makes it of less
	n := len(hub.asks(hub.file))
	if r := add("one that's made differently"); r.State != "failed" || !strings.Contains(r.Error, "left as it is") {
		t.Errorf("made differently: %+v", r)
	}
	untouched("made differently")
	if asks := hub.asks(hub.file); len(asks) != n+1 || !strings.HasPrefix(asks[n], "bytes=") || strings.HasPrefix(asks[n], "bytes=0-") {
		t.Errorf("it doesn't go on from what it had: %q", asks[n:])
	}
	o.spoils, o.noSight = nil, true // one that takes the file and still can't see with it
	if r := add("one that can't use it"); r.State != "failed" || !strings.Contains(r.Error, "left as it is") {
		t.Errorf("one that can't use it: %+v", r)
	}
	untouched("one that can't use it")
	o.noSight = false
	if r := add("again"); r.State != "failed" && r.State != "missing" && r.State != "added" {
		t.Errorf("again: %+v", r)
	}
	look(a)
	if s := a.eyes.stateOf(key); s != "added" {
		t.Errorf("in the end: %s", s)
	}
	// What a Chimera that was killed in the middle left behind goes when the next one looks, never one that's being used.
	o.make(map[string]any{"model": eyesTry + ":abc", "files": map[string]any{"a.gguf": was[0].digest}})
	busy := func(on bool) {
		a.eyes.mu.Lock()
		a.eyes.taking = map[string]bool{}
		if on {
			a.eyes.taking["something"] = true
		}
		a.eyes.mu.Unlock()
	}
	busy(true)
	look(a)
	if o.manifest(eyesTry+":abc") == nil || slices.ContainsFunc(a.ollama.State().Models, func(m ModelInfo) bool { return isEyesTry(m.Name) }) {
		t.Error("a try that's being used is gone, or it's listed as a model")
	}
	busy(false)
	look(a)
	if o.manifest(eyesTry+":abc") != nil || !slices.Contains(o.removed, eyesTry+":abc") {
		t.Error("a try is left behind")
	}
}

// Where Ollama keeps its folder to itself, a model in one file can still be made again from what Ollama says of it; one in
// two can't, and its person is told what to do.
func TestAVisionFileWhereOllamasFolderCantBeRead(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("nothing is closed to this user")
	}
	newEyesHub(t)
	o := newEyesOllama(t)
	twoPartModel(o, "two:q4")
	one := o.store.blob(string(eyesGGUF(t, "qwen4exp", 2048, map[string]any{"general.name": "one"})))
	o.write("one:q4", map[string]any{"config": map[string]any{"digest": o.store.blob(`{"model_format":"gguf","renderer":"qwen4","parser":"qwen4"}`)}, "layers": []any{
		map[string]any{"mediaType": ollamaLayer + "model", "digest": one, "from": "one.gguf"}, map[string]any{"mediaType": ollamaLayer + "system", "digest": o.store.blob("Be brief.")}}})
	a := eyesApp(t, o)
	// The server reads its store under another name, as another user would.
	real := o.store.dir
	shut := filepath.Join(t.TempDir(), "shut")
	os.MkdirAll(filepath.Join(shut, "manifests-v2", "ollama.com", "library", "two"), 0o755)
	os.MkdirAll(filepath.Join(shut, "manifests-v2", "ollama.com", "library", "one"), 0o755)
	os.WriteFile(filepath.Join(shut, "manifests-v2", "ollama.com", "library", "two", "q4"), nil, 0)
	os.WriteFile(filepath.Join(shut, "manifests-v2", "ollama.com", "library", "one", "q4"), nil, 0)
	t.Setenv("OLLAMA_MODELS", shut)
	if o.store.dir != real {
		t.Fatal("the server's own store moved")
	}
	a.eyes.Add("", "")
	eventually(t, "both to be tried", a.eyes.atRest)
	look(a)
	v := a.eyes.View(false).Rows
	if r := v[eyesOllama+"one:q4"]; r.State != "added" {
		t.Errorf("in one file: %+v", r)
	}
	if r := v[eyesOllama+"two:q4"]; r.State != "failed" || !strings.Contains(r.Error, "usermod -aG ollama") || !strings.Contains(r.Error, shut) {
		t.Errorf("in two files: %+v", r)
	}
	if ls := o.layers("one:q4"); len(ls) != 3 || ls[0].digest != one || ls[1].kind != "projector" || ls[2].kind != "system" {
		t.Errorf("what it's made of: %+v", ls)
	}
}

// One outside Ollama gets its file as a setting beside engines.json, for all the versions of its model, and starts with it.
func TestAnEngineGetsItsVisionFile(t *testing.T) {
	hub := newEyesHub(t)
	model := filepath.Join(t.TempDir(), "Qwen4-35B-A3B-Q4_K_XL.gguf")
	os.WriteFile(model, eyesGGUF(t, "qwen4exp", 2048, nil), 0o644)
	a, _ := engineApp(t, nil)
	file := filepath.Join(a.dataDir, "engines.json")
	var specs []EngineSpec
	b, _ := os.ReadFile(file)
	json.Unmarshal(b, &specs)
	specs[0].ModelPaths, specs[0].Vision = []string{model}, ""
	another := filepath.Join(t.TempDir(), "tuned.gguf")
	os.WriteFile(another, eyesGGUF(t, "qwen4exp", 2048, map[string]any{"general.name": "tuned"}), 0o644)
	long, own, other, tuned := specs[0], specs[0], specs[0], specs[0]
	long.ID, long.Port, long.Context = "fake-long", freePort(t), 131072
	own.ID, own.Port, own.Vision = "own-eyes", freePort(t), fakeProjector(t, "mine.gguf", true)
	other.ID, other.Port, other.ModelPaths = "words", freePort(t), nil
	tuned.ID, tuned.Port, tuned.ModelPaths = "tuned", freePort(t), []string{another}
	specs = append(specs, long, own, other, tuned)
	b, _ = json.Marshal(specs)
	os.WriteFile(file, b, 0o644)
	touch(t, file)
	rows := func() map[string]EyesRow { return a.eyes.View(false).Rows }
	if v := rows(); len(v) != 3 || v["engine:fake"].State != "missing" || v["engine:fake-long"].State != "missing" || v["engine:tuned"].State != "missing" {
		t.Fatalf("what lacks one: %+v", v)
	}
	if sees, _ := a.engines.Sees("fake"); sees {
		t.Fatal("it sees without one")
	}
	if _, err := a.eyes.Add("engine:fake", ""); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the file", a.eyes.atRest)
	at := filepath.Join(a.eyes.dir(), hub.file.SaveAs)
	if v := rows(); v["engine:fake"].State != "added" || v["engine:fake-long"].State != "has" || v["engine:tuned"].State != "missing" || !sizeIs(at, hub.file.Size) {
		t.Fatalf("afterwards: %+v", v)
	}
	if now, _ := os.ReadFile(file); !bytes.Equal(now, b) {
		t.Error("engines.json was changed")
	}
	if s, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json")); !strings.Contains(string(s), `"fake-long"`) || strings.Contains(string(s), "own-eyes") || strings.Contains(string(s), "tuned") {
		t.Errorf("its settings: %s", s)
	}
	a.engines.mu.Lock() // the person names one in engines.json themselves, after one was added
	a.engines.changeSettingLocked("own-eyes", func(s *engineSetting) { s.Vision = at })
	a.engines.mu.Unlock()
	for id, want := range map[string]string{"fake": at, "fake-long": at, "own-eyes": own.Vision, "words": "", "tuned": ""} {
		if s, _ := a.engines.Spec(id); s.Vision != want {
			t.Errorf("%s starts with %q", id, s.Vision)
		}
	}
	if err := a.engines.Start(context.Background(), "fake", func(string) {}); err != nil {
		t.Fatal(err)
	}
	a.engines.mu.Lock()
	sees := a.engines.engines["fake"].sees
	a.engines.mu.Unlock()
	if v, _ := a.engines.Sees("fake"); !sees || !v {
		t.Error("its server doesn't see with it")
	}

	// Another model that takes the same file: it's here already, unless something has happened to it.
	add := func() []string {
		t.Helper()
		if _, err := a.eyes.Add("engine:tuned", ""); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the other's", a.eyes.atRest)
		if s := a.eyes.stateOf("engine:tuned"); s != "added" || checkSum(at, hub.file.Size, hub.file.SHA256, false) != nil {
			t.Fatalf("the other's: %s", s)
		}
		return hub.asks(hub.file)
	}
	if n := add(); len(n) != 1 {
		t.Errorf("downloaded again: %q", n)
	}
	if err := a.eyes.Take(context.Background(), "engine:tuned"); err != nil || !fileExists(at) {
		t.Fatalf("taken out of one, the file another loads is gone: %v", err)
	}
	os.WriteFile(at, bytes.Repeat([]byte("x"), int(hub.file.Size)), 0o644)
	if n := add(); len(n) != 2 {
		t.Errorf("a file that isn't what it was is used: %q", n)
	}
	a.eyes.Take(context.Background(), "engine:tuned")
	a.engines.mu.Lock() // one that runs on two computers has none of its own
	for i := range a.engines.specs {
		if a.engines.specs[i].ID == "tuned" {
			a.engines.specs[i].Pair = &PairLink{}
		}
	}
	a.engines.mu.Unlock()
	if s := a.eyes.stateOf("engine:tuned"); s != "" {
		t.Errorf("a cable pair's: %s", s)
	}
	a.engines.mu.Lock()
	a.engines.changeSettingLocked("own-eyes", func(s *engineSetting) { s.Vision = "" })
	a.engines.mu.Unlock()

	if err := a.eyes.Take(context.Background(), "engine:fake-long"); err != nil { // for both again
		t.Fatal(err)
	}
	if v := rows(); v["engine:fake"].State != "missing" || v["engine:fake-long"].State != "missing" || fileExists(at) {
		t.Errorf("taken out: %+v, the file is there: %v", v, fileExists(at))
	}
	if s, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json")); strings.Contains(string(s), "vision") {
		t.Errorf("its settings still say: %s", s)
	}
}

// ---------- over the network ----------

// eyesBeatOf is a computer's heartbeat about vision files, and what the host's answer has it do.
func (r *updateRig) eyesBeatOf(t *testing.T, a *App) *NetSnapshot {
	t.Helper()
	hb := r.says(a)
	hb.eyesBeat = a.eyes.beat()
	c, err := a.node.client()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	snap, err := a.node.beats.exchange(ctx, c, hb, true)
	if err != nil {
		t.Fatal(err)
	}
	a.eyes.heard(snap.Eyes)
	return snap
}

// The host's page sees which computers have models without their vision file, and a press there has them added: nobody has to
// go to that computer. It's the host's page alone that can, and a computer that takes no updates from its network declines.
func TestTheHostHasTheOthersAddTheirVisionFiles(t *testing.T) {
	r := newUpdateRig(t)
	hub := newEyesHub(t)
	away := r.app(t, stampA)
	model := filepath.Join(t.TempDir(), "Qwen4-35B-A3B-Q4_K_M.gguf")
	os.WriteFile(model, eyesGGUF(t, "qwen4exp", 2048, nil), 0o644)
	spec := func(id string, port int) EngineSpec {
		return EngineSpec{ID: id, Name: "Qwen 4 " + id, Port: port, Context: 32768, Command: []string{"/bin/true"}, ModelPaths: []string{model}}
	}
	os.WriteFile(filepath.Join(away.dataDir, "engines.json"), []byte(mustJSON([]EngineSpec{spec("small", 9101), spec("long", 9102)})), 0o644)
	r.join(t, away, "FX4")
	id := away.config().DeviceID
	seen := func() *EyesStatus {
		t.Helper()
		snap := r.eyesBeatOf(t, r.host)
		for _, d := range snap.Devices {
			if d.ID == id {
				return cmp.Or(d.Eyes, &EyesStatus{})
			}
		}
		t.Fatal("it isn't in the network")
		return nil
	}
	r.eyesBeatOf(t, away)
	if s := seen(); s.Lack != 2 || s.Bytes != hub.file.Size || !slices.Equal(s.Models, []string{"Qwen 4 small", "Qwen 4 long"}) || s.State != "" {
		t.Fatalf("the host's page: %+v", s)
	}
	mux := http.NewServeMux()
	r.host.eyesRoutes(mux)
	post := func(mux *http.ServeMux, path, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/eyes/"+path, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	theirs := http.NewServeMux()
	away.eyesRoutes(theirs)
	if code, say := post(theirs, "send", `{"devices":["`+r.host.config().DeviceID+`"]}`); code != 409 || !strings.Contains(say, "Only the computer that hosts") {
		t.Errorf("another computer asks: %d %s", code, say)
	}

	hub.hold.Store(32 << 10)
	if code, say := post(mux, "send", `{"devices":["`+id+`"]}`); code != 200 {
		t.Fatal(code, say)
	}
	if s := seen(); s.State != eyesAsked || s.Lack != 2 {
		t.Errorf("before it has heard: %+v", s)
	}
	r.eyesBeatOf(t, away)
	eventually(t, "some of the file", func() bool { return away.eyes.beat().Eyes.Done >= 32<<10 })
	r.eyesBeatOf(t, away)
	if s := seen(); s.State != eyesGetting || s.Done < 32<<10 || s.Total != hub.file.Size {
		t.Errorf("on its way: %+v", s)
	}
	// Called off, then asked again.
	if code, _ := post(mux, "cancel", `{"devices":["`+id+`"]}`); code != 200 {
		t.Error("can't be called off")
	}
	r.eyesBeatOf(t, away)
	eventually(t, "the end of it", away.eyes.atRest)
	r.eyesBeatOf(t, away)
	if s := seen(); s.State != "" || s.Lack != 2 {
		t.Errorf("called off: %+v", s)
	}
	hub.hold.Store(0)
	post(mux, "send", `{"devices":["`+id+`"]}`)
	r.eyesBeatOf(t, away)
	eventually(t, "both", func() bool { return away.eyes.atRest() && len(away.eyes.models()) == 2 })
	r.eyesBeatOf(t, away)
	if s := seen(); s.State != eyesDone || s.Lack != 0 {
		t.Errorf("done: %+v", s)
	}
	if away.eyes.stateOf("engine:small") != "added" || away.eyes.stateOf("engine:long") == "missing" {
		t.Errorf("there: %+v", away.eyes.View(false).Rows)
	}
	r.hub.mu.Lock()
	left := r.hub.st.Devices[id].EyesOrder
	r.hub.mu.Unlock()
	if left != nil {
		t.Error("the order stands on")
	}
	if code, say := post(mux, "send", `{"devices":["`+id+`"]}`); code != 409 || !strings.Contains(say, "none of its models lacks") {
		t.Errorf("asked when nothing lacks one: %d %s", code, say)
	}

	// One whose person takes nothing from the network.
	if err := away.eyes.Take(context.Background(), "engine:small"); err != nil {
		t.Fatal(err)
	}
	away.updateConfig(func(c *Config) { c.UpdatesOff = true })
	r.eyesBeatOf(t, away)
	post(mux, "send", `{"devices":["`+id+`"]}`)
	r.eyesBeatOf(t, away)
	r.eyesBeatOf(t, away)
	if s := seen(); s.State != eyesDeclined || s.Lack != 2 {
		t.Errorf("declined: %+v", s)
	}
	// What can't be added says why, there and at the host.
	away.updateConfig(func(c *Config) { c.UpdatesOff = false })
	hub.gone.Store(hub.file.Path)
	post(mux, "send", `{"devices":["`+id+`"]}`)
	r.eyesBeatOf(t, away)
	eventually(t, "the failure", away.eyes.atRest)
	r.eyesBeatOf(t, away)
	if s := seen(); s.State != eyesFailed || s.Lack != 2 || !strings.Contains(s.Error, "404") {
		t.Errorf("failed: %+v", s)
	}
}

// ---------- a shared model outside Ollama that sees ----------

// A step's pictures go to an engine as a chat's own do, those that aren't as an engine takes them made over; what isn't a
// picture is said.
func TestAStepsPicturesForAnEngine(t *testing.T) {
	jpg, png := testPicture(t, "jpeg", 640, 416), testPicture(t, "png", 100, 50)
	b64 := base64.StdEncoding.EncodeToString
	msgs := []ChatMessage{{Role: "system", Content: "s"}, {Role: "user", Content: "look", Images: &pictureData{b64(jpg), b64(png)}}, {Role: "user", Content: "and?"}}
	out, load, err := stepPictures(msgs, 1024)
	if err != nil || load == nil || msgs[1].Images == nil {
		t.Fatal(err, load, msgs[1].Images)
	}
	sent := engineMessages(out, false, load)
	parts, ok := sent[1]["content"].([]map[string]any)
	if !ok || len(parts) != 3 || parts[2]["text"] != "look" || sent[2]["content"] != "and?" {
		t.Fatalf("sent: %v", sent)
	}
	first := parts[0]["image_url"].(map[string]any)["url"].(string)
	if first != "data:image/jpeg;base64,"+b64(jpg) {
		t.Error("a picture that's as it should be was made over")
	}
	second, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(parts[1]["image_url"].(map[string]any)["url"].(string), "data:image/jpeg;base64,"))
	if x, kind, err := image.DecodeConfig(bytes.NewReader(second)); err != nil || kind != "jpeg" || x.Width != 96 || x.Height != 64 {
		t.Errorf("a small PNG goes as %s, %d × %d, %v", kind, x.Width, x.Height, err)
	}
	if n := engineTokensWith(out, false, false, load) - engineTokensWith(msgs, false, false, nil); n != pictureTokens(640, 416, 1024)+pictureTokens(96, 64, 1024) {
		t.Errorf("counted as %d tokens", n)
	}
	msgs[1].Images = &pictureData{b64([]byte("no picture"))}
	if _, _, err := stepPictures(msgs, 1024); err == nil {
		t.Error("something that isn't a picture went through")
	}
	if _, err := asEngineTakes([]byte("no picture")); err == nil || err.Error() != "not a picture" { // seen by its first bytes, before it's opened
		t.Error(err)
	}
	if same, load, err := stepPictures(msgs[:1], 1024); err != nil || load != nil || len(same) != 1 {
		t.Error("a step without any was changed")
	}
}

// An engine that sees says so to the network, is given a step's pictures and shown them; one that doesn't is never given
// such a step, and one whose server can't see after all hands it back.
func TestASharedEngineIsShownPictures(t *testing.T) {
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	a, logPath, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.Vision, s.Tools = true, proj, nil })
	lent := func() ModelInfo {
		ms := a.node.lentModels()
		return ms[slices.IndexFunc(ms, func(m ModelInfo) bool { return m.Name == "fake" })]
	}
	if m := lent(); !m.HasCap("vision") {
		t.Fatalf("the network hears: %+v", m)
	}
	step := &hubStep{Model: "fake", Messages: []ChatMessage{{Role: "user", Content: "what is it?", Images: &pictureData{"x"}}}}
	if !engineTakes(lent(), step) || engineTakes(ModelInfo{Name: "fake", Engine: true, Caps: []string{"completion"}}, step) || !engineTakes(ModelInfo{Name: "o", Caps: []string{"completion"}}, step) {
		t.Error("who is given a step with pictures")
	}
	jpg := testPicture(t, "jpeg", 640, 416)
	asked := &Assignment{StepID: "s", Model: "fake", Messages: []ChatMessage{{Role: "user", Content: "what is it?", Images: &pictureData{base64.StdEncoding.EncodeToString(jpg)}}}}
	run, why := a.node.engineRunFor("fake", asked)
	if why != "" {
		t.Fatal(why)
	}
	msgs, load, err := stepPictures(asked.Messages, 1024)
	if err != nil {
		t.Fatal(err)
	}
	run.Shown = load
	if ev := a.engines.RunWith(context.Background(), "fake", msgs, run, func(genEvent) {}); ev.Type != "done" {
		t.Fatalf("the step: %+v", ev)
	}
	got := lastRequest(t, logPath)
	ms := got["messages"].([]any)
	parts, _ := ms[len(ms)-1].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["type"] != "image_url" {
		t.Fatalf("its server got: %v", ms)
	}
	// Its projector turns out not to be one: the next start leaves it out, and the step goes back.
	a.engines.StopAll()
	os.WriteFile(proj, []byte("not a projector any more"), 0o644)
	if ev := a.engines.RunWith(context.Background(), "fake", msgs, run, func(genEvent) {}); ev.Type != "error" || !strings.Contains(ev.Error, "can't be shown pictures there now") {
		t.Errorf("one that can't see answered: %+v", ev)
	}
	if m := lent(); m.HasCap("vision") {
		t.Errorf("it still says that it sees: %+v", m)
	}
}

// What the pages say and ask for (testdata/web_eyes_test.js, run with Node).
func TestThePageOffersVisionFiles(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	if out, err := exec.Command(node, "testdata/web_eyes_test.js").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// For real: a picture in one computer's chat, through a real hub, shown to another's engine that sees.
func TestAPictureGoesToASharedEngine(t *testing.T) {
	hub := helperTestHub(t)
	hubSrv := httptest.NewServer(hub.routes())
	defer hubSrv.Close()
	me, up := pictureApp(t, "http://127.0.0.1:1")
	me.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-a", "Studio", "Sam" })
	proj := fakeProjector(t, "mmproj-fake.gguf", true)
	lend, logPath, _ := lendingApp(t, func(s *EngineSpec) { s.Lend, s.ParamsB, s.Vision, s.Tools = true, 125, proj, nil })
	lend.updateConfig(func(c *Config) { c.HubAddress, c.Token, c.DeviceName, c.Owner = hubSrv.URL, "tok-w", "FX4", "Sam" })
	hub.mu.Lock()
	hub.st.Devices["a"] = &hubDevice{ID: "a", Name: "Studio", Owner: "Sam", Token: "tok-a", online: true, lastSeen: time.Now()}
	hub.st.Devices["w"] = &hubDevice{ID: "w", Name: "FX4", Owner: "Sam", Token: "tok-w", lastSeen: time.Now()}
	hub.tokens["tok-a"], hub.tokens["tok-w"] = "a", "w"
	hub.mu.Unlock()
	go lend.node.membershipLoop()
	t.Cleanup(func() { lend.quitOnce.Do(func() { close(lend.quit) }) })
	if err := lend.node.Connect(); err != nil {
		t.Fatal(err)
	}
	defer lend.node.Disconnect("now")
	eventually(t, "the hub to hear of an engine that sees", func() bool {
		hub.mu.Lock()
		defer hub.mu.Unlock()
		d := hub.st.Devices["w"]
		return d.lending && slices.ContainsFunc(d.models, func(m ModelInfo) bool { return m.Name == "fake" && m.Engine && m.HasCap("vision") })
	})
	me.node.heartbeat() // the asker reads the network: who sees
	gen, err := me.gens.Start(chatReq{Message: "what is in this picture?", Model: "fake", Target: "w", Attachments: []chatAttachment{up("p.png", circlePNG(t, 640, 416))}})
	if err != nil {
		t.Fatal(err)
	}
	waitSaved(t, me, gen)
	s, _ := me.sessions.Get(gen.sessionID)
	m := s.Messages[len(s.Messages)-1]
	if m.Status != "" || m.Device != "FX4" || m.Model != "fake" || strings.Contains(m.Note, "as words") {
		t.Fatalf("the reply: %+v", m)
	}
	kept, err := me.sessions.Copy(gen.sessionID, s.Messages[0].Attached[0].Seen.Sum)
	if err != nil {
		t.Fatal(err)
	}
	ms := lastRequest(t, logPath)["messages"].([]any)
	parts, _ := ms[len(ms)-1].(map[string]any)["content"].([]any)
	if len(parts) != 2 || parts[0].(map[string]any)["image_url"].(map[string]any)["url"] != "data:image/jpeg;base64,"+base64.StdEncoding.EncodeToString(kept) {
		t.Fatalf("FX4's engine got %.300s", mustJSON(ms))
	}

	// And as the one that asked for what's being made, it's asked to look at that too: with the form of its answer in
	// words, since its server can't be held to one.
	t.Setenv("CHIMERA_DESCRIBE_MODEL", "fake")
	eventually(t, "the asker to hear that it's in memory", func() bool {
		me.node.heartbeat()
		return slices.ContainsFunc(me.node.devices(), func(d DeviceView) bool {
			return d.ID == "w" && slices.ContainsFunc(d.Models, func(m ModelInfo) bool { return m.Name == "fake" && m.Loaded })
		})
	})
	scope := pluginScope{Target: "w"}
	if me.canCheckCharacters(scope) {
		t.Error("a big model outside Ollama is asked to look at what another one asked for")
	}
	scope.writer = characterChecker{Device: "w", Model: "fake"}
	said, by := "", ""
	if !me.askOfPicture(t.Context(), scope, circlePNG(t, 320, 200), assetQuestion(kindVehicle), func(reply, who string) bool { said, by = reply, who; return true }) || said == "" || by != "fake on FX4" {
		t.Fatalf("it said %q (%s)", said, by)
	}
	req := lastRequest(t, logPath)
	ms = req["messages"].([]any)
	last := mustJSON(ms[len(ms)-1])
	if req["response_format"] != nil || !strings.Contains(last, "Which way does its front point") || !strings.Contains(last, "Answer with JSON only, by this schema: {") || !strings.Contains(last, "side_on") || !strings.Contains(last, "data:image/jpeg;base64,") {
		t.Errorf("the look asked for %.900s", mustJSON(req))
	}
}

// How a model is made is read from its manifest, wherever its name puts that; what this Chimera doesn't know how to make
// again is left alone.
func TestHowAModelIsMade(t *testing.T) {
	s := newModelStore(t)
	layer := func(kind, digest string) map[string]any {
		return map[string]any{"mediaType": ollamaLayer + kind, "digest": digest}
	}
	weights, plain := s.blob("weights"), map[string]any{"digest": s.blob(`{"model_format":"gguf"}`)}
	made := func(m map[string]any) error { _, err := madeOfManifest(s.dir, []byte(mustJSON(m)), 0); return err }
	if err := made(map[string]any{"config": plain, "layers": []any{layer("model", weights)}}); err != nil {
		t.Error("a plain one:", err)
	}
	for what, m := range map[string]map[string]any{
		"one that runs on MLX":     {"config": map[string]any{"digest": s.blob(`{"model_format":"safetensors"}`)}, "layers": []any{layer("model", weights)}},
		"one with an adapter":      {"config": plain, "layers": []any{layer("model", weights), layer("adapter", weights)}},
		"another kind of layer":    {"config": plain, "layers": []any{layer("model", weights), map[string]any{"mediaType": "text/plain", "digest": weights}}},
		"one that leads elsewhere": {"config": plain, "layers": []any{layer("model", "sha256:../../../etc/passwd")}},
		"one with a part missing":  {"config": plain, "layers": []any{layer("model", weights), layer("system", "sha256:"+strings.Repeat("ab", 32))}},
		"one without weights":      {"config": plain, "layers": []any{layer("system", weights)}},
		"no manifest at all":       {},
	} {
		if made(m) == nil {
			t.Errorf("%s is taken for one it can make again", what)
		}
	}
	one := s.blob(mustJSON(map[string]any{"config": plain, "layers": []any{layer("model", weights)}}))
	mlx := s.blob(mustJSON(map[string]any{"config": map[string]any{"digest": s.blob(`{"model_format":"safetensors"}`)}, "layers": []any{layer("model", weights)}}))
	if m, err := madeOfManifest(s.dir, []byte(mustJSON(map[string]any{"manifests": []any{map[string]any{"digest": mlx}, map[string]any{"digest": one}}})), 0); err != nil || len(m.Files) != 1 {
		t.Errorf("one of a list for several kinds of engine: %+v, %v", m, err)
	}
	for name, want := range map[string]string{
		"qwen4:35b":              "manifests-v2/ollama.com/library/qwen4/35b manifests/registry.ollama.ai/library/qwen4/35b",
		"qwen4":                  "manifests-v2/ollama.com/library/qwen4/latest manifests/registry.ollama.ai/library/qwen4/latest",
		"alex/qwen4:35b":         "manifests-v2/ollama.com/alex/qwen4/35b manifests/registry.ollama.ai/alex/qwen4/35b",
		"hf.co/acme/Q4-GGUF:Q8":  "manifests-v2/hf.co/acme/Q4-GGUF/Q8 manifests/hf.co/acme/Q4-GGUF/Q8",
		"../../etc:x":            "",
		"a:..":                   "",
		"localhost:5000/a/b:tag": "",
	} {
		var got []string
		for _, p := range manifestPaths("/m", name) {
			got = append(got, filepath.ToSlash(strings.TrimPrefix(p, "/m/")))
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s is looked for at %q", name, got)
		}
	}
}

// Quitting ends it, and none begins after; a drive that's too full is said before anything is downloaded; a model that runs
// elsewhere has no file to put one into.
func TestVisionFilesWhenThereIsNoRoomOrNoTime(t *testing.T) {
	hub, o := newEyesHub(t), newEyesOllama(t)
	twoPartModel(o, "qwen4:q4")
	head := o.store.blob(string(eyesGGUF(t, "qwen4exp", 2048, nil)))
	o.write("away:35b", map[string]any{"remote_host": "https://ollama.com:443", "remote_model": "away", "config": map[string]any{"digest": o.store.blob(`{"model_format":"gguf"}`)},
		"layers": []any{map[string]any{"mediaType": ollamaLayer + "model", "digest": head}}})
	a := eyesApp(t, o)
	const key = eyesOllama + "qwen4:q4"
	if v := a.eyes.View(false).Rows; len(v) != 1 || v[key].State != "missing" {
		t.Fatalf("what lacks one: %+v", v)
	}
	was := freeBytesAt
	t.Cleanup(func() { freeBytesAt = was })
	free := hub.file.Size*2 + eyesSpare - 1 // the file, Ollama's copy of it, and what stays free
	freeBytesAt = func(string) int64 { return free }
	a.eyes.Add(key, "")
	eventually(t, "the refusal", a.eyes.atRest)
	if r := a.eyes.View(false).Rows[key]; r.State != "failed" || !strings.Contains(r.Error, "too full") || len(hub.asks(hub.file)) != 0 {
		t.Errorf("a full drive: %+v, asked %v", r, hub.asks(hub.file))
	}
	free++
	hub.hold.Store(64 << 10)
	a.eyes.Add(key, "")
	eventually(t, "some of it", func() bool { return a.eyes.View(false).Rows[key].Done >= 64<<10 })
	free -= 60 << 10 // what has come needs no room any more
	a.eyes.Stop(key, "")
	eventually(t, "the stop", a.eyes.atRest)
	a.eyes.Add(key, "")
	eventually(t, "more of it", func() bool { r := a.eyes.View(false).Rows[key]; return r.State == "getting" && r.Done >= 64<<10 })
	n, start := len(hub.asks(hub.file)), time.Now()
	a.eyes.StopAll()
	if !a.eyes.atRest() || time.Since(start) > 4*time.Second {
		t.Errorf("quitting didn't end it (%s)", time.Since(start))
	}
	if _, err := a.eyes.Add(key, ""); err == nil || a.eyes.Take(context.Background(), key) == nil {
		t.Error("one more begins as Chimera quits")
	}
	time.Sleep(50 * time.Millisecond)
	if len(hub.asks(hub.file)) != n {
		t.Error("it went on")
	}
}

// Whom the host asks, and what becomes of its order: the ones named, once, over a restart too; and a computer's own person
// may want the same, which the host doesn't call off.
func TestTheHostsOrderForVisionFiles(t *testing.T) {
	r := newUpdateRig(t)
	hub := newEyesHub(t)
	dev := func(name string) (*App, string) {
		a := r.app(t, stampA)
		model := filepath.Join(t.TempDir(), "m.gguf")
		os.WriteFile(model, eyesGGUF(t, "qwen4exp", 2048, nil), 0o644)
		os.WriteFile(filepath.Join(a.dataDir, "engines.json"), []byte(mustJSON([]EngineSpec{{ID: "one", Name: "One", Port: 9101, Context: 32768, Command: []string{"/bin/true"}, ModelPaths: []string{model}}})), 0o644)
		r.join(t, a, name)
		r.eyesBeatOf(t, a)
		return a, a.config().DeviceID
	}
	first, one := dev("FX1")
	_, two := dev("FX2")
	_, old := dev("FX4")
	// The host's own lack is its own page's.
	own, _ := os.ReadFile(filepath.Join(first.dataDir, "engines.json"))
	os.WriteFile(filepath.Join(r.host.dataDir, "engines.json"), own, 0o644)
	r.eyesBeatOf(t, r.host)
	r.hub.mu.Lock()
	r.hub.st.Devices[old].can = []string{"think", "images", canUpdate}
	r.hub.mu.Unlock()
	order := func(id string) string {
		r.hub.mu.Lock()
		defer r.hub.mu.Unlock()
		if o := r.hub.st.Devices[id].EyesOrder; o != nil {
			return o.ID
		}
		return ""
	}
	if n, err := r.hub.OrderEyes([]string{one}); n != 1 || err != nil || order(one) == "" || order(two) != "" {
		t.Errorf("the one that was named: %d, %v", n, err)
	}
	was := order(one)
	if n, err := r.hub.OrderEyes(nil); n != 2 || err != nil || order(one) != was || order(two) == "" || order(old) != "" || order(r.host.config().DeviceID) != "" {
		t.Errorf("all of them: %d, %v", n, err)
	}
	if n, err := r.hub.OrderEyes([]string{old}); n != 0 || err == nil || !strings.Contains(err.Error(), "FX4: its Chimera is too old for that") {
		t.Errorf("one that can't: %d, %v", n, err)
	}
	if again := NewHub(r.hub.path, 0); again.st.Devices[two].EyesOrder == nil || again.st.Devices[two].EyesOrder.ID != order(two) {
		t.Error("an order is gone with the host's restart")
	}

	hub.hold.Store(32 << 10)
	r.eyesBeatOf(t, first)
	eventually(t, "it to begin there", func() bool { return first.eyes.stateOf("engine:one") == "getting" })
	if n, err := first.eyes.Add("engine:one", ""); n != 1 || err != nil { // its own person presses it too
		t.Error(n, err)
	}
	r.hub.CancelEyes([]string{one})
	r.eyesBeatOf(t, first)
	time.Sleep(30 * time.Millisecond)
	if s := first.eyes.stateOf("engine:one"); s != "getting" {
		t.Errorf("the host called off what its own person wants: %s", s)
	}
	hub.hold.Store(0)
	first.eyes.Stop("engine:one", "")
	eventually(t, "the stop", first.eyes.atRest)

	// One that leaves the network does no more for its host.
	hub.anew()
	hub.hold.Store(32 << 10)
	r.hub.OrderEyes([]string{one})
	r.eyesBeatOf(t, first)
	eventually(t, "it to begin again", func() bool { return first.eyes.stateOf("engine:one") == "getting" })
	first.eyes.leftNetwork()
	eventually(t, "its end", first.eyes.atRest)
	if s, b := first.eyes.stateOf("engine:one"), first.eyes.beat(); s != "missing" || b.Eyes == nil || b.Eyes.Order != "" {
		t.Errorf("after it left: %s, %+v", s, b.Eyes)
	}
	hub.hold.Store(0)

	// It's over once the last of its models is through, and one that didn't work makes it a failure.
	w := &eyesWork{ended: map[string]eyesEnd{}, order: eyesTurn{id: "o"}}
	a, b, theirs := &eyesJob{eyesModel: eyesModel{Key: "a", Name: "A"}, order: "o"}, &eyesJob{eyesModel: eyesModel{Key: "b", Name: "B"}, order: "o"}, &eyesJob{eyesModel: eyesModel{Key: "c"}}
	w.list, w.ended["a"] = []*eyesJob{theirs, b}, eyesEnd{err: "No room."}
	if w.endedLocked(a, false); w.order.state != "" {
		t.Errorf("over after the first of two: %+v", w.order)
	}
	w.list, w.ended["b"] = []*eyesJob{theirs}, eyesEnd{}
	if w.endedLocked(b, false); w.order.state != eyesFailed || w.order.err != "A: No room." {
		t.Errorf("after the last: %+v", w.order)
	}
	w.order = eyesTurn{id: "o"}
	if w.endedLocked(b, false); w.order.state != eyesDone {
		t.Errorf("when all went well: %+v", w.order)
	}

	// An order that comes when nothing lacks one any more is done.
	none := r.app(t, stampA)
	none.eyes.heard(&EyesOrder{ID: "late"})
	if b := none.eyes.beat(); b.Eyes == nil || b.Eyes.Order != "late" || b.Eyes.State != eyesDone {
		t.Errorf("an order with nothing to do: %+v", b.Eyes)
	}

	// What another computer says of itself is cut to what a page can show.
	long := (&EyesStatus{Models: slices.Repeat([]string{strings.Repeat("m", 500)}, 50), Lack: 1 << 40, State: strings.Repeat("s", 90), Error: strings.Repeat("e", 9000)}).clean()
	if len(long.Models) != eyesNamed || len(long.Models[0]) > 100 || long.Lack > 999 || len(long.State) > 30 || len(long.Error) > 400 {
		t.Errorf("%d names, %d, %d, %d", len(long.Models), long.Lack, len(long.State), len(long.Error))
	}
}

// A vision file that the program running the model can't use comes out again by itself, its row says why, and the host that
// asked for it hears so: Chimera forgets a start that failed when it ends, and would run into it anew each time.
func TestAVisionFileItsProgramCantUseComesOutAgain(t *testing.T) {
	hub := newEyesHub(t)
	model := filepath.Join(t.TempDir(), "Qwen4-35B-A3B-Q4_K_XL.gguf")
	os.WriteFile(model, eyesGGUF(t, "qwen4exp", 2048, nil), 0o644)
	const key = "engine:fake"
	other := filepath.Join(t.TempDir(), "tuned.gguf")
	os.WriteFile(other, eyesGGUF(t, "qwen4exp", 2048, map[string]any{"general.name": "tuned"}), 0o644)
	given := func(edit func(*EngineSpec, string), beside bool) (*App, string) {
		t.Helper()
		count := filepath.Join(t.TempDir(), "starts")
		a, _ := engineApp(t, func(s *EngineSpec) { s.ModelPaths = []string{model}; edit(s, count) })
		if beside { // another model takes the same file
			var specs []EngineSpec
			file := filepath.Join(a.dataDir, "engines.json")
			b, _ := os.ReadFile(file)
			json.Unmarshal(b, &specs)
			two := specs[0]
			two.ID, two.Port, two.ModelPaths = "two", freePort(t), []string{other}
			os.WriteFile(file, []byte(mustJSON(append(specs, two))), 0o644)
			touch(t, file)
			a.eyes.Add("engine:two", "")
			eventually(t, "the other's file", a.eyes.atRest)
		}
		a.eyes.mu.Lock()
		a.eyes.order = eyesTurn{id: "the-hosts"}
		a.eyes.mu.Unlock()
		if n, err := a.eyes.Add("", "the-hosts"); n != 1 || err != nil {
			t.Fatal(n, err)
		}
		eventually(t, "the file", a.eyes.atRest)
		if s := a.eyes.stateOf(key); s != "added" || a.eyes.beat().Eyes.State != eyesDone {
			t.Fatalf("given: %s, the host hears %+v", s, a.eyes.beat().Eyes)
		}
		return a, count
	}
	out := func(what string, a *App, count string, starts int, why string, beside bool) {
		t.Helper()
		eventually(t, what, func() bool { return a.eyes.stateOf(key) == "failed" })
		r, b := a.eyes.View(false).Rows[key], a.eyes.beat().Eyes
		if !strings.HasPrefix(r.Error, "The program that runs this model can't use it: ") || !strings.Contains(r.Error, why) || strings.Contains(r.Error, "engines.json") {
			t.Errorf("%s: its row says %q", what, r.Error)
		}
		if b == nil || b.State != eyesFailed || b.Lack != 1 || b.Error != "Fake Flash: "+r.Error {
			t.Errorf("%s: the host hears %+v", what, b)
		}
		set, _ := os.ReadFile(filepath.Join(a.dataDir, "engine-settings.json"))
		if strings.Contains(string(set), "vision") != beside || fileExists(filepath.Join(a.eyes.dir(), hub.file.SaveAs)) != beside {
			t.Errorf("%s: it's still there, or the other's is gone: %s", what, set)
		}
		if f := runHi(t, a); f.Type != "done" || startsIn(count) != starts {
			t.Errorf("%s: its next reply: %+v, %d starts", what, f, startsIn(count))
		}
	}
	a, count := given(func(s *EngineSpec, count string) { shWrapped(s, count, failsWithProjector) }, true)
	if f := runHi(t, a); f.Type != "done" || startsIn(count) != 2 {
		t.Fatalf("a server that can't load it: %+v, %d starts", f, startsIn(count))
	}
	out("one its server can't load", a, count, 2, "couldn't load its vision projector", true)
	a.engines.Stop("fake")
	if n, err := a.eyes.Add(key, ""); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	eventually(t, "it to be there again", a.eyes.atRest)
	if f := runHi(t, a); f.Type != "done" || startsIn(count) != 4 {
		t.Errorf("pressed again, it isn't tried again: %+v, %d starts", f, startsIn(count))
	}

	b, count := given(func(s *EngineSpec, count string) { // it aborts as it saves its chat, an InferSSD from before #490 was fixed
		s.Command = []string{"/bin/sh", "-c", "echo start >> " + shQuote(count) + "; abort() { " + shPrint(ggmlAbort) + " >&2; }; " +
			`trap 'kill $pid 2>/dev/null; wait $pid; [ -n "$LLAMA_ARG_MMPROJ" ] && abort; exit 134' INT TERM; ` + standInWords(s) + " & pid=$!; wait $pid"}
	}, false)
	if f := runHi(t, b); f.Type != "done" || b.eyes.stateOf(key) != "added" {
		t.Fatalf("a server that can load it: %+v", f)
	}
	b.engines.Stop("fake")
	out("one that ends its server", b, count, 2, "it's an InferSSD from before", false)
}
