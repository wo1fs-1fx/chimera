package main

// Docs (Nov 28, the user's ask for "some type of RAG setting ... toggled on to ingest and
// cite certain docs"; plan: docs/docs-and-style-plan.md). A collection is files and
// folders the person picks, read into passages (docs_read.go) and indexed here: each
// passage's words for a word search (BM25), and its meaning as a vector from a small
// local embedding model (qwen3-embedding:0.6b, 1,024 numbers; about 35 passages a second
// on the Studio). A search runs both and merges their ranks (reciprocal rank fusion), so
// a part number is found by its letters and a question by its meaning. A chat with its
// Docs switch on gets the best passages, numbered, with each message (docs_chat.go).
// Indexing again reads only the files that changed. Everything stays on this computer.

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	docFilesMax   = 5000      // files in a collection
	docTextMax    = 200 << 20 // characters of text in one
	docSkipMax    = 200       // files left out that are listed
	docEmbedBatch = 32
	docEmbedText  = 2000 // characters of a passage the model is given
	// The instruction Qwen3-Embedding was trained with for search (its model card's
	// example): on the Blender manual it found the right page in the top 5 for 12 of 20
	// questions, against 9 with one of our own words and 8 with none.
	docQueryPrefix = "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:"
)

// DocCollection is a set of the person's documents, as indexed.
type DocCollection struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Sources  []string  `json:"sources"` // folders and files, in full
	Created  time.Time `json:"created"`
	Indexed  time.Time `json:"indexed,omitempty"`
	Model    string    `json:"model,omitempty"` // the embedding model its vectors came from; "" words only
	Dims     int       `json:"dims,omitempty"`
	Files    int       `json:"files"`
	Passages int       `json:"passages"`
	Chars    int64     `json:"chars"`
	Skipped  []docSkip `json:"skipped,omitempty"`
	Skips    int       `json:"skips,omitempty"` // how many were left out in all
	Note     string    `json:"note,omitempty"`  // what the last indexing said (words only, stopped)
}

type docSkip struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

// docFileRec is what an index keeps of a file, to read it again only when it changes.
type docFileRec struct {
	Size  int64 `json:"size"`
	Mod   int64 `json:"mod"`
	First int   `json:"first"` // its passages' place in the index
	Count int   `json:"count"`
	Read  int   `json:"read,omitempty"` // which way it was read (docReading)
}

// DocJob is the indexing under way, if any (one at a time).
type DocJob struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Phase   string    `json:"phase"` // reading, numbering, saving, done, stopped, failed
	Done    int       `json:"done"`
	Total   int       `json:"total"`
	File    string    `json:"file,omitempty"`
	Started time.Time `json:"started"`
	Ended   time.Time `json:"ended,omitempty"`
	Error   string    `json:"error,omitempty"`
	cancel  context.CancelFunc
}

// docIndex is a collection loaded for searching.
type docIndex struct {
	at    time.Time
	pass  []docPassage
	vecs  []float32 // len(pass) × dims, each of length 1
	dims  int
	terms map[string][]docPosting
	lens  []int
	avg   float64
}

type docPosting struct {
	doc, tf int
}

type DocStore struct {
	app    *App
	dir    string
	mu     sync.Mutex
	cols   []DocCollection
	job    *DocJob
	told   time.Time // when the open windows last heard how it goes (revs.go)
	loaded map[string]*docIndex
	// rerankOn: a small chat model sorts a search's best candidates (docs_rerank.go); the
	// tests of the merged order turn it off.
	rerankOn bool
}

var docIDRe = regexp.MustCompile(`^[a-f0-9]{10}$`)

func NewDocStore(a *App, dataDir string) *DocStore {
	d := &DocStore{app: a, dir: filepath.Join(dataDir, "docs"), loaded: map[string]*docIndex{}, rerankOn: true}
	readKept(filepath.Join(d.dir, "collections.json"), &d.cols)
	return d
}

func (d *DocStore) saveLocked() error {
	b, _ := json.MarshalIndent(d.cols, "", " ")
	d.app.changed(revDocs)
	return writeFileAtomic(filepath.Join(d.dir, "collections.json"), b)
}

// Collections is every collection, and the indexing under way.
func (d *DocStore) Collections() ([]DocCollection, *DocJob) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := append([]DocCollection(nil), d.cols...)
	var job *DocJob
	if d.job != nil {
		j := *d.job
		job = &j
	}
	return out, job
}

func (d *DocStore) Get(id string) (DocCollection, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.cols {
		if c.ID == id {
			return c, true
		}
	}
	return DocCollection{}, false
}

// cleanDocSources checks the folders and files a collection reads: there, in full, and not
// the whole disk or the whole home folder. had: what the collection read before, there now or not.
func cleanDocSources(in []string, had ...string) ([]string, error) {
	home, _ := os.UserHomeDir()
	var out []string
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "~/") {
			s = filepath.Join(home, s[2:])
		}
		if !filepath.IsAbs(s) {
			return nil, fmt.Errorf("%q isn't a full path", s)
		}
		s = filepath.Clean(s)
		if s == "/" || s == home || s == "/Users" || s == "/Volumes" {
			return nil, fmt.Errorf("%s is too much to read: pick the folders with your documents", s)
		}
		if _, err := os.Stat(s); err != nil && !contains(had, s) {
			return nil, fmt.Errorf("%s isn't there", s)
		}
		if !contains(out, s) {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("pick a folder or a file")
	}
	return out, nil
}

// Add makes a collection and starts indexing it.
func (d *DocStore) Add(name string, sources []string) (DocCollection, error) {
	name = strings.Join(strings.Fields(name), " ")
	src, err := cleanDocSources(sources)
	if err != nil {
		return DocCollection{}, err
	}
	if name == "" {
		name = filepath.Base(src[0])
	}
	if r := []rune(name); len(r) > 80 {
		name = string(r[:80])
	}
	c := DocCollection{ID: randomID(5), Name: name, Sources: src, Created: time.Now().UTC()}
	d.mu.Lock()
	if err := d.busyLocked(); err != nil { // nothing's made then: asked for again, it would be there twice
		d.mu.Unlock()
		return DocCollection{}, err
	}
	d.cols = append(d.cols, c)
	err = d.saveLocked()
	d.mu.Unlock()
	if err != nil {
		return c, err
	}
	return c, d.Index(c.ID)
}

// Edit renames a collection or changes what it reads (then it's indexed again).
func (d *DocStore) Edit(id string, name *string, sources []string) (DocCollection, error) {
	var src []string
	if sources != nil {
		var err error
		was, _ := d.Get(id) // what it reads already may be gone, or on a drive that isn't plugged in: that's for the index to say
		if src, err = cleanDocSources(sources, was.Sources...); err != nil {
			return DocCollection{}, err
		}
	}
	d.mu.Lock()
	if src != nil {
		if err := d.busyLocked(); err != nil { // the folder isn't added: it would be listed and never read
			d.mu.Unlock()
			return DocCollection{}, err
		}
	}
	var out DocCollection
	found := false
	for i := range d.cols {
		if d.cols[i].ID != id {
			continue
		}
		found = true
		if name != nil {
			if n := strings.Join(strings.Fields(*name), " "); n != "" {
				d.cols[i].Name = n
				if d.job != nil && d.job.ID == id {
					d.job.Name = n
				}
			}
		}
		if src != nil {
			d.cols[i].Sources = src
		}
		out = d.cols[i]
	}
	if !found {
		d.mu.Unlock()
		return out, errors.New("there's no such collection")
	}
	err := d.saveLocked()
	d.mu.Unlock()
	if err == nil && src != nil {
		err = d.Index(id)
	}
	return out, err
}

// Remove forgets a collection and deletes its index: Chimera's own files, never the
// person's documents.
func (d *DocStore) Remove(id string) error {
	if !docIDRe.MatchString(id) {
		return errors.New("there's no such collection")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job != nil && d.job.ID == id && d.job.Ended.IsZero() {
		d.job.cancel()
	}
	kept := d.cols[:0]
	found := false
	for _, c := range d.cols {
		if c.ID == id {
			found = true
			continue
		}
		kept = append(kept, c)
	}
	if !found {
		return errors.New("there's no such collection")
	}
	d.cols = kept
	delete(d.loaded, id)
	_ = os.RemoveAll(filepath.Join(d.dir, id))
	return d.saveLocked()
}

// Stop ends the indexing under way; what was indexed before stays.
func (d *DocStore) Stop() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job != nil && d.job.Ended.IsZero() {
		d.job.cancel()
	}
}

// embedModel is the embedding model Docs uses here: qwen3-embedding (its smallest first),
// else any model Ollama says embeds; "" when there's none, and Docs searches words only.
func (d *DocStore) embedModel() string {
	if d.app.ollama == nil || !d.app.ollama.Running() {
		return ""
	}
	var any string
	best := ""
	for _, m := range d.app.ollama.State().Models {
		low := strings.ToLower(m.Name)
		if !autoPick(m) { // it gets the documents' words, and it runs elsewhere
			continue
		}
		if strings.HasPrefix(low, "qwen3-embedding") {
			if best == "" || strings.Contains(low, "0.6b") {
				best = m.Name
			}
		} else if m.HasCap("embedding") && any == "" {
			any = m.Name
		}
	}
	if best != "" {
		return best
	}
	return any
}

func (d *DocStore) setJob(f func(j *DocJob)) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.job != nil {
		was := d.job.Phase
		f(d.job)
		if d.job.Phase != was || time.Since(d.told) > docTellEvery {
			d.told = time.Now()
			d.app.changed(revDocs)
		}
	}
}

// busyLocked says which collection is being indexed: one at a time.
func (d *DocStore) busyLocked() error {
	if d.job != nil && d.job.Ended.IsZero() {
		return fmt.Errorf("%s is being indexed: wait for it, or stop it", d.job.Name)
	}
	return nil
}

// docTellEvery is how often the open windows hear how far an indexing is.
const docTellEvery = 700 * time.Millisecond

// Index reads a collection's files again (those that changed), numbers their passages and
// saves the index, in the background.
func (d *DocStore) Index(id string) error {
	c, ok := d.Get(id)
	if !ok {
		return errors.New("there's no such collection")
	}
	d.mu.Lock()
	if err := d.busyLocked(); err != nil {
		d.mu.Unlock()
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.job = &DocJob{ID: id, Name: c.Name, Phase: "reading", Started: time.Now().UTC(), cancel: cancel}
	d.mu.Unlock()
	d.app.changed(revDocs)
	go func() {
		defer cancel()
		err := d.index(ctx, c)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.job == nil {
			return
		}
		d.job.Ended = time.Now().UTC()
		defer d.app.changed(revDocs)
		switch {
		case ctx.Err() != nil:
			d.job.Phase = "stopped"
		case err != nil:
			d.job.Phase, d.job.Error = "failed", err.Error()
			log.Printf("docs: indexing %s: %v", c.Name, err)
		default:
			d.job.Phase = "done"
		}
	}()
	return nil
}

func (d *DocStore) index(ctx context.Context, c DocCollection) error {
	dir := filepath.Join(d.dir, c.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// What the last index had, to keep a file's passages and vectors when it hasn't changed.
	oldFiles := map[string]docFileRec{}
	if b, err := os.ReadFile(filepath.Join(dir, "files.json")); err == nil {
		_ = json.Unmarshal(b, &oldFiles)
	}
	oldPass, oldVecs, oldDims, _ := loadDocIndexFiles(dir)
	var off error // why no Ollama answers: then what it has isn't known
	if d.app.ollama != nil {
		off = d.app.ollama.wake(ctx)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if off != nil && c.Model != "" { // the passages would lose their numbers
		return errors.New(offWords(off, "Ollama isn't running.") + " What was indexed before is kept: index it again once Ollama is there")
	}
	model := d.embedModel()
	sameModel := c.Model == "" || model == c.Model // vectors from another model can't be mixed
	// The files: walk each source, hidden files and links left out.
	type found struct{ path, name string }
	var files []found
	var skipped []docSkip
	skip := func(p, why string) { skipped = append(skipped, docSkip{Path: p, Why: why}) }
	have := map[string]bool{} // a folder and one inside it may both be picked: each file is read once
	add := func(src, p string) {
		if rel, err := filepath.Rel(filepath.Dir(src), p); err == nil && !have[p] {
			have[p], files = true, append(files, found{p, rel})
		}
	}
	// What was indexed from a folder that can't be read just now is kept (docs_away.go).
	kept := map[string]bool{}
	var keptNotes []string
	away := func(src, p string, err error) {
		why, was := awayWhy(p, err), filesUnder(oldFiles, p)
		if why == "" || len(was) == 0 {
			why = firstOf(why, "it isn't there any more")
			if in := letIn(p, err); in != "" {
				why += "." + in
			}
			skip(p, why)
			return
		}
		for _, f := range was {
			kept[f] = true
			add(src, f)
		}
		keptNotes = appendNew(keptNotes, why+", so what was indexed from it before is kept."+letIn(p, err))
	}
	for _, src := range c.Sources {
		st, err := os.Stat(src)
		if err != nil || driveAway(src) != "" {
			away(src, src, err)
			continue
		}
		if !st.IsDir() {
			add(src, src)
			continue
		}
		_ = filepath.WalkDir(src, func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				if !os.IsNotExist(err) {
					away(src, p, err)
				}
				return nil
			}
			if p != src && strings.HasPrefix(e.Name(), ".") {
				if e.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if e.IsDir() || e.Type()&fs.ModeSymlink != 0 || !e.Type().IsRegular() {
				return nil
			}
			if len(files) >= docFilesMax {
				return filepath.SkipAll
			}
			add(src, p)
			return nil
		})
	}
	d.setJob(func(j *DocJob) { j.Total = len(files) })
	var pass []docPassage
	var vecs []float32
	recs := map[string]docFileRec{}
	var todo []int // passages that need vectors
	var chars int64
	for i, f := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		d.setJob(func(j *DocJob) { j.Done, j.File = i, f.name })
		st, err := os.Stat(f.path)
		if err != nil && !kept[f.path] {
			continue
		}
		if old, ok := oldFiles[f.path]; ok && old.First+old.Count <= len(oldPass) && (kept[f.path] || sameModel && old.Size == st.Size() && old.Mod == st.ModTime().UnixNano() && old.Read == docReading(f.path)) {
			first := len(pass)
			for k := old.First; k < old.First+old.Count; k++ {
				p := oldPass[k]
				p.Name = f.name
				pass = append(pass, p)
				chars += int64(len(p.Text))
				if model != "" && sameModel && oldDims > 0 && (k+1)*oldDims <= len(oldVecs) {
					vecs = append(vecs, oldVecs[k*oldDims:(k+1)*oldDims]...)
				} else if model != "" {
					todo = append(todo, len(pass)-1)
				}
			}
			recs[f.path] = docFileRec{Size: old.Size, Mod: old.Mod, First: first, Count: len(pass) - first, Read: old.Read}
			continue
		}
		if err != nil { // kept, but its passages aren't there
			continue
		}
		if kind, why := docKind(f.path); kind == "" {
			if !docQuietSkip(f.path) {
				skip(f.path, why)
			}
			continue
		}
		pages, err := readDocFile(ctx, f.path, d.app.dataDir)
		if err != nil {
			skip(f.path, err.Error())
			continue
		}
		first := len(pass)
		for _, pg := range pages {
			for _, p := range docPassages(f.path, f.name, pg) {
				if chars+int64(len(p.Text)) > docTextMax {
					skip(f.path, "the collection has 200 MB of text already")
					break
				}
				pass = append(pass, p)
				chars += int64(len(p.Text))
				if model != "" {
					todo = append(todo, len(pass)-1)
					vecs = append(vecs, nil...) // filled below
				}
			}
		}
		recs[f.path] = docFileRec{Size: st.Size(), Mod: st.ModTime().UnixNano(), First: first, Count: len(pass) - first, Read: docReading(f.path)}
	}
	// Vectors: the kept ones were copied in order; the new ones go in their places.
	note := ""
	dims := oldDims
	if model != "" && len(todo) > 0 {
		d.setJob(func(j *DocJob) { j.Phase, j.Done, j.Total, j.File = "numbering", 0, len(todo), "" })
		full := make([]float32, 0)
		got := map[int][]float32{}
		for at := 0; at < len(todo); at += docEmbedBatch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			end := min(at+docEmbedBatch, len(todo))
			var in []string
			for _, k := range todo[at:end] {
				in = append(in, docEmbedInput(pass[k]))
			}
			ectx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			out, err := d.app.ollama.Client().Embed(ectx, model, in)
			cancel()
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return fmt.Errorf("the embedding model %s: %v", model, err)
			}
			for i, v := range out {
				got[todo[at+i]] = unitVector(v)
				if dims == 0 || (dims != len(v) && at == 0 && i == 0) {
					dims = len(v)
				}
			}
			d.setJob(func(j *DocJob) { j.Done = end })
		}
		// Lay every vector out in passage order.
		keep := map[int]bool{}
		for _, k := range todo {
			keep[k] = true
		}
		kept := 0
		for k := range pass {
			if keep[k] {
				v := got[k]
				if len(v) != dims {
					return errors.New("the embedding model gave vectors of different lengths")
				}
				full = append(full, v...)
			} else {
				full = append(full, vecs[kept*dims:(kept+1)*dims]...)
				kept++
			}
		}
		vecs = full
	} else if model == "" {
		vecs, dims = nil, 0
		note = "Searched by words only: there's no embedding model in Ollama here. Get qwen3-embedding:0.6b on the Models page to search by meaning too, then index it again."
		if off != nil {
			note = offWords(off, "Ollama isn't running.") + " So it's searched by words only: index it again once Ollama is there, to search by meaning too."
		}
	}
	d.setJob(func(j *DocJob) { j.Phase, j.File = "saving", "" })
	if err := saveDocIndexFiles(dir, pass, vecs); err != nil {
		return err
	}
	b, _ := json.Marshal(recs)
	if err := writeFileAtomic(filepath.Join(dir, "files.json"), b); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.cols {
		if d.cols[i].ID != c.ID {
			continue
		}
		d.cols[i].Indexed, d.cols[i].Files, d.cols[i].Passages, d.cols[i].Chars = time.Now().UTC(), len(recs), len(pass), chars
		d.cols[i].Model, d.cols[i].Dims = model, dims
		if model == "" {
			d.cols[i].Dims = 0
		}
		d.cols[i].Skips = len(skipped)
		if len(skipped) > docSkipMax {
			skipped = skipped[:docSkipMax]
		}
		d.cols[i].Skipped, d.cols[i].Note = skipped, strings.TrimSpace(strings.Join(keptNotes, " ")+" "+note)
	}
	delete(d.loaded, c.ID)
	return d.saveLocked()
}

// docQuietSkip says a file isn't worth a line in what was left out: pictures, sounds,
// archives and the like, which a folder of documents usually has.
func docQuietSkip(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".heic", ".tif", ".tiff", ".bmp", ".svg", ".ico", ".psd",
		".mp4", ".mov", ".m4v", ".webm", ".mp3", ".wav", ".m4a", ".aiff", ".flac", ".ogg",
		".zip", ".gz", ".tgz", ".7z", ".rar", ".dmg", ".pkg", ".exe", ".dll", ".so", ".dylib", ".o", ".a",
		".blend", ".blend1", ".fbx", ".obj", ".glb", ".gltf", ".stl", ".ply", ".usd", ".usdz", ".abc", ".exr", ".hdr",
		".ttf", ".otf", ".woff", ".woff2", ".DS_Store", ".pyc", ".class", ".jar", ".bin", ".dat", ".db", ".sqlite":
		return true
	}
	return false
}

// docEmbedInput is what the embedding model reads of a passage: its headings, then its words.
func docEmbedInput(p docPassage) string {
	s := p.Text
	if p.Heading != "" {
		s = p.Heading + "\n" + s
	}
	if r := []rune(s); len(r) > docEmbedText {
		s = string(r[:docEmbedText])
	}
	return s
}

func unitVector(v []float32) []float32 {
	var n float64
	for _, x := range v {
		n += float64(x) * float64(x)
	}
	n = math.Sqrt(n)
	out := make([]float32, len(v))
	if n == 0 {
		return out
	}
	for i, x := range v {
		out[i] = float32(float64(x) / n)
	}
	return out
}

func saveDocIndexFiles(dir string, pass []docPassage, vecs []float32) error {
	var sb strings.Builder
	enc := json.NewEncoder(&sb)
	enc.SetEscapeHTML(false)
	for _, p := range pass {
		_ = enc.Encode(p)
	}
	if err := writeFileAtomic(filepath.Join(dir, "passages.jsonl"), []byte(sb.String())); err != nil {
		return err
	}
	b := make([]byte, 4*len(vecs))
	for i, x := range vecs {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(x))
	}
	if len(vecs) == 0 {
		_ = os.Remove(filepath.Join(dir, "vectors.f32"))
		return nil
	}
	return writeFileAtomic(filepath.Join(dir, "vectors.f32"), b)
}

func loadDocIndexFiles(dir string) ([]docPassage, []float32, int, error) {
	b, err := os.ReadFile(filepath.Join(dir, "passages.jsonl"))
	if err != nil {
		return nil, nil, 0, err
	}
	var pass []docPassage
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		var p docPassage
		if json.Unmarshal([]byte(l), &p) == nil {
			pass = append(pass, p)
		}
	}
	vb, err := os.ReadFile(filepath.Join(dir, "vectors.f32"))
	if err != nil || len(pass) == 0 || len(vb)%(4*len(pass)) != 0 {
		return pass, nil, 0, nil
	}
	vecs := make([]float32, len(vb)/4)
	for i := range vecs {
		vecs[i] = math.Float32frombits(binary.LittleEndian.Uint32(vb[i*4:]))
	}
	return pass, vecs, len(vecs) / len(pass), nil
}

// ---------- search ----------

var docStop = map[string]bool{"the": true, "an": true, "and": true, "or": true, "of": true, "to": true, "in": true, "on": true,
	"for": true, "with": true, "is": true, "are": true, "be": true, "it": true, "its": true, "this": true, "that": true, "as": true,
	"at": true, "by": true, "from": true, "how": true, "what": true, "when": true, "where": true, "which": true, "who": true, "why": true,
	"do": true, "does": true, "can": true, "you": true, "my": true, "your": true, "me": true, "we": true, "our": true, "if": true,
	"into": true, "about": true, "there": true, "their": true, "they": true, "was": true, "were": true, "has": true, "have": true,
	"not": true, "no": true, "but": true, "so": true, "than": true, "then": true, "will": true, "would": true, "should": true, "could": true}

// docTokens are a text's words for the word search: lower case, letters and digits,
// kept when they're two characters or more or hold a digit, common words left out.
func docTokens(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if docStop[w] || (len([]rune(w)) < 2 && !strings.ContainsAny(w, "0123456789")) {
			continue
		}
		out = append(out, w)
	}
	return out
}

// loadIndex is a collection ready to search, kept until it's indexed again.
func (d *DocStore) loadIndex(c DocCollection) (*docIndex, error) {
	d.mu.Lock()
	if ix := d.loaded[c.ID]; ix != nil && ix.at.Equal(c.Indexed) {
		d.mu.Unlock()
		return ix, nil
	}
	d.mu.Unlock()
	pass, vecs, dims, err := loadDocIndexFiles(filepath.Join(d.dir, c.ID))
	if err != nil {
		return nil, errors.New(c.Name + " hasn't been indexed yet")
	}
	ix := &docIndex{at: c.Indexed, pass: pass, vecs: vecs, dims: dims, terms: map[string][]docPosting{}, lens: make([]int, len(pass))}
	total := 0
	for i, p := range pass {
		tf := map[string]int{}
		toks := docTokens(p.Heading + " " + p.Text)
		for _, t := range toks {
			tf[t]++
		}
		for t, n := range tf {
			ix.terms[t] = append(ix.terms[t], docPosting{i, n})
		}
		ix.lens[i] = len(toks)
		total += len(toks)
	}
	if len(pass) > 0 {
		ix.avg = float64(total) / float64(len(pass))
	}
	d.mu.Lock()
	d.loaded[c.ID] = ix
	d.mu.Unlock()
	return ix, nil
}

// DocHit is a passage a search found.
type DocHit struct {
	N          int     `json:"n,omitempty"` // its number in what a chat was given, from 1
	Collection string  `json:"collection"`
	Index      int     `json:"index"`
	Path       string  `json:"path"`
	Name       string  `json:"name"`
	Page       int     `json:"page,omitempty"`
	Heading    string  `json:"heading,omitempty"`
	Line       int     `json:"line,omitempty"`
	Lines      int     `json:"lines,omitempty"`
	Text       string  `json:"text"`
	Score      float64 `json:"score"`
	Words      bool    `json:"words,omitempty"`   // the word search found it
	Meaning    bool    `json:"meaning,omitempty"` // the meaning search found it
	Picked     bool    `json:"picked,omitempty"`  // the small model sorting the candidates picked it (docs_rerank.go)
	Read       bool    `json:"read,omitempty"`    // a web result whose page was read: Text is what it says (web_chat.go)
	Left       int     `json:"left,omitempty"`    // a web result's parts that spoke to AI models, left out (web_guard.go)
	List       int     `json:"list,omitempty"`    // a web result whose page is mostly a list: its entries, of which Text gives the first Listed (web_chat.go)
	Listed     int     `json:"listed,omitempty"`
}

type docRanked struct {
	col  int
	doc  int
	rank int
}

// docQuery is a text to search by, and how much its ranks count.
type docQuery struct {
	Text   string
	Weight float64
}

// Search finds the passages of the given collections that best answer query.
func (d *DocStore) Search(ctx context.Context, ids []string, query string, k int) ([]DocHit, string, error) {
	return d.SearchQueries(ctx, ids, []docQuery{{query, 1}}, k)
}

// SearchQueries runs the word search and the meaning search for each query and merges
// their ranks (weight/(60 + rank) from each list), the best k, two neighbours of one file
// joined into one.
func (d *DocStore) SearchQueries(ctx context.Context, ids []string, qs []docQuery, k int) ([]DocHit, string, error) {
	var cols []DocCollection
	for _, id := range ids {
		if c, ok := d.Get(id); ok {
			cols = append(cols, c)
		}
	}
	if len(cols) == 0 {
		return nil, "", errors.New("there's no such collection")
	}
	var ixs []*docIndex
	for _, c := range cols {
		ix, err := d.loadIndex(c)
		if err != nil {
			return nil, "", err
		}
		ixs = append(ixs, ix)
	}
	const pool = 60
	score := map[[2]int]float64{}
	words := map[[2]int]bool{}
	meaning := map[[2]int]bool{}
	// Words: BM25 in each collection, one list for all, for each query.
	for _, dq := range qs {
		qt := docTokens(dq.Text)
		var wl []struct {
			key [2]int
			s   float64
		}
		for ci, ix := range ixs {
			n := float64(len(ix.pass))
			acc := map[int]float64{}
			for _, t := range dedupe(qt) {
				posts := ix.terms[t]
				if len(posts) == 0 {
					continue
				}
				idf := math.Log(1 + (n-float64(len(posts))+0.5)/(float64(len(posts))+0.5))
				for _, p := range posts {
					tf := float64(p.tf)
					acc[p.doc] += idf * tf * 2.2 / (tf + 1.2*(0.25+0.75*float64(ix.lens[p.doc])/math.Max(ix.avg, 1)))
				}
			}
			for doc, s := range acc {
				wl = append(wl, struct {
					key [2]int
					s   float64
				}{[2]int{ci, doc}, s})
			}
		}
		sort.Slice(wl, func(i, j int) bool { return wl[i].s > wl[j].s })
		for r, x := range wl {
			if r >= pool {
				break
			}
			score[x.key] += dq.Weight / float64(60+r)
			words[x.key] = true
		}
	}
	// Meaning: the query's vector against each collection's, if it has them.
	how := "words"
	model := ""
	for _, c := range cols {
		if c.Model != "" {
			model = c.Model
		}
	}
	if model != "" && d.app.ollama != nil {
		var in []string
		for _, dq := range qs {
			in = append(in, docQueryPrefix+dq.Text)
		}
		ectx, cancel := context.WithTimeout(ctx, 60*time.Second)
		qv, err := d.app.ollama.Client().Embed(ectx, model, in)
		cancel()
		if err == nil && len(qv) == len(qs) {
			for qi, raw := range qv {
				q := unitVector(raw)
				var vl []struct {
					key [2]int
					s   float32
				}
				for ci, ix := range ixs {
					if ix.dims != len(q) || cols[ci].Model != model {
						continue
					}
					for doc := range ix.pass {
						v := ix.vecs[doc*ix.dims : (doc+1)*ix.dims]
						var s float32
						for i, x := range v {
							s += x * q[i]
						}
						vl = append(vl, struct {
							key [2]int
							s   float32
						}{[2]int{ci, doc}, s})
					}
				}
				sort.Slice(vl, func(i, j int) bool { return vl[i].s > vl[j].s })
				for r, x := range vl {
					if r >= pool {
						break
					}
					score[x.key] += qs[qi].Weight / float64(60+r)
					meaning[x.key] = true
				}
			}
			how = "words and meaning"
		} else if ctx.Err() == nil {
			how = "words only (the embedding model didn't answer)"
		}
	}
	type kv struct {
		key [2]int
		s   float64
	}
	var all []kv
	for key, s := range score {
		all = append(all, kv{key, s})
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].s != all[j].s {
			return all[i].s > all[j].s
		}
		return all[i].key[1] < all[j].key[1]
	})
	// The best candidates sorted by a small chat model here, when there is one (docs_rerank.go).
	picked := map[[2]int]bool{}
	if d.rerankOn && len(all) > 1 && ctx.Err() == nil {
		if model, numCtx := d.rerankModel(ctx); model != "" {
			pool := all[:min(len(all), docsRerankPool)]
			pass := make([]docPassage, len(pool))
			for i, x := range pool {
				pass[i] = ixs[x.key[0]].pass[x.key[1]]
			}
			if order, n, ok := d.rerank(ctx, model, numCtx, rerankQuestion(qs), pass); ok {
				sorted := make([]kv, 0, len(all))
				for at, i := range order {
					sorted = append(sorted, pool[i])
					if at < n {
						picked[pool[i].key] = true
					}
				}
				all = append(sorted, all[len(pool):]...)
				how += ", sorted by " + model
			}
		}
	}
	if len(all) > k {
		all = all[:k]
	}
	var hits []DocHit
	for _, x := range all {
		ix := ixs[x.key[0]]
		p := ix.pass[x.key[1]]
		hits = append(hits, DocHit{Collection: cols[x.key[0]].ID, Index: x.key[1], Path: p.Path, Name: p.Name, Page: p.Page, Heading: p.Heading,
			Line: p.Line, Lines: p.Lines, Text: p.Text, Score: math.Round(x.s*10000) / 10000, Words: words[x.key], Meaning: meaning[x.key], Picked: picked[x.key]})
	}
	return joinNeighbours(hits), how, nil
}

// joinNeighbours makes two hits next to each other in one file, under one heading, one.
func joinNeighbours(hits []DocHit) []DocHit {
	var out []DocHit
	used := map[int]bool{}
	for i, h := range hits {
		if used[i] {
			continue
		}
		for j := i + 1; j < len(hits); j++ {
			g := hits[j]
			if used[j] || g.Collection != h.Collection || g.Path != h.Path || g.Page != h.Page || g.Heading != h.Heading {
				continue
			}
			if g.Index == h.Index+1 {
				h.Text += "\n\n" + g.Text
				h.Lines = g.Line + g.Lines - h.Line
				used[j] = true
			} else if g.Index == h.Index-1 {
				h.Text = g.Text + "\n\n" + h.Text
				h.Lines = h.Line + h.Lines - g.Line
				h.Line, h.Index = g.Line, g.Index
				used[j] = true
			}
		}
		out = append(out, h)
	}
	return out
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// Passage is one passage of a collection, for a citation's popover.
func (d *DocStore) Passage(id string, i int) (docPassage, error) {
	c, ok := d.Get(id)
	if !ok {
		return docPassage{}, errors.New("there's no such collection")
	}
	ix, err := d.loadIndex(c)
	if err != nil {
		return docPassage{}, err
	}
	if i < 0 || i >= len(ix.pass) {
		return docPassage{}, errors.New("there's no such passage")
	}
	return ix.pass[i], nil
}

// known says whether a file is one a collection has indexed, the only ones Open and Show
// in Finder act on.
func (d *DocStore) known(path string) bool {
	cols, _ := d.Collections()
	for _, c := range cols {
		ix, err := d.loadIndex(c)
		if err != nil {
			continue
		}
		for _, p := range ix.pass {
			if p.Path == path {
				return true
			}
		}
	}
	return false
}

// ---------- routes ----------

func (a *App) docRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/docs", func(w http.ResponseWriter, r *http.Request) {
		cols, job := a.docs.Collections()
		if cols == nil {
			cols = []DocCollection{}
		}
		writeJSON(w, 200, map[string]any{"collections": cols, "job": job, "embed_model": a.docs.embedModel(), "mac": runtime.GOOS == "darwin"})
	})
	mux.HandleFunc("POST /api/docs", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name    string   `json:"name"`
			Sources []string `json:"sources"`
		}
		if err := readJSON(r, &in, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		c, err := a.docs.Add(in.Name, in.Sources)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, c)
	})
	mux.HandleFunc("PATCH /api/docs/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name    *string  `json:"name"`
			Sources []string `json:"sources"`
		}
		if err := readJSON(r, &in, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		c, err := a.docs.Edit(r.PathValue("id"), in.Name, in.Sources)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, c)
	})
	mux.HandleFunc("DELETE /api/docs/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.docs.Remove(r.PathValue("id")); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/docs/{id}/index", func(w http.ResponseWriter, r *http.Request) {
		if err := a.docs.Index(r.PathValue("id")); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/docs/stop", func(w http.ResponseWriter, r *http.Request) {
		a.docs.Stop()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/docs/search", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			IDs   []string `json:"ids"`
			Query string   `json:"query"`
			K     int      `json:"k"`
		}
		if err := readJSON(r, &in, 1<<16); err != nil || strings.TrimSpace(in.Query) == "" {
			writeErr(w, 400, "say what to look for")
			return
		}
		hits, how, err := a.docs.Search(r.Context(), in.IDs, in.Query, clampInt(in.K, 1, 20))
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if hits == nil {
			hits = []DocHit{}
		}
		writeJSON(w, 200, map[string]any{"hits": hits, "how": how})
	})
	mux.HandleFunc("GET /api/docs/{id}/passages/{i}", func(w http.ResponseWriter, r *http.Request) {
		i, _ := strconv.Atoi(r.PathValue("i"))
		p, err := a.docs.Passage(r.PathValue("id"), i)
		if err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, p)
	})
	mux.HandleFunc("POST /api/docs/open", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Path   string `json:"path"`
			Reveal bool   `json:"reveal"`
		}
		if err := readJSON(r, &in, 1<<14); err != nil || !a.docs.known(in.Path) {
			writeErr(w, 404, "That file isn't in a collection.")
			return
		}
		if runtime.GOOS != "darwin" {
			a.openFolder(filepath.Dir(in.Path))
		} else if in.Reveal {
			_ = letGo("open", "-R", in.Path)
		} else {
			_ = letGo("open", in.Path)
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
}
