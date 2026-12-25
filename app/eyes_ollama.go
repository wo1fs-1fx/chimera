package main

// eyes_ollama.go: a vision file put into a model in Ollama, or taken out of it. Ollama has no way to add one: the model is
// made again from its own files and that one. It's made beside the one that's there and looked over; only when nothing but
// the vision file differs does it take the other's place, which is never touched before.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

// eyesTry is what a model is called while it's looked over. The lists leave it out.
const eyesTry = "chimera-adds-a-vision-file"

func isEyesTry(name string) bool { return strings.HasPrefix(name, eyesTry+":") }

// ollamaMade is how a model in this computer's Ollama is made: what /api/create takes to make it again.
type ollamaMade struct {
	Files    []ollamaFile // the model's own, in their order
	Eyes     []string     // the digests of its vision files
	Template string
	System   string
	Params   map[string]any
	Licenses []string
	Messages []any
	Renderer string
	Parser   string
	Requires string
}

type ollamaFile struct{ Name, Digest string }

const ollamaLayer = "application/vnd.ollama.image."

// ollamaMadeOf reads a model's manifest, the only place that says all of it: of a model in two files /api/show names the
// first alone. Where Ollama's folder can't be read (its own service on Linux keeps it to itself), what /api/show says has
// to do, for a model in one file.
func ollamaMadeOf(ctx context.Context, oc *OllamaClient, model string) (ollamaMade, error) {
	shut := ""
	for _, dir := range ollamaModelDirs() {
		for _, p := range manifestPaths(dir, model) {
			b, err := readSmall(p, 4<<20)
			if err == nil {
				return madeOfManifest(dir, b, 0)
			}
			if errors.Is(err, fs.ErrPermission) {
				shut = dir
			}
		}
	}
	m, err := madeOfShow(ctx, oc, model)
	if errors.Is(err, errMadeOfMore) && shut != "" {
		return m, fmt.Errorf("Chimera can't read Ollama's folder there (%s), and has to for this model. Add yourself to the group \"ollama\" (sudo usermod -aG ollama $USER), restart the computer, then try again", shut)
	}
	return m, err
}

// manifestPaths are where Ollama's newer and older stores keep a model's manifest.
func manifestPaths(dir, model string) []string {
	name, tag, _ := strings.Cut(model, ":")
	if i := strings.LastIndex(model, ":"); i > strings.LastIndex(model, "/") {
		name, tag = model[:i], model[i+1:]
	}
	tag = firstOf(tag, "latest")
	parts := strings.Split(name, "/")
	for _, p := range append(slices.Clone(parts), tag) {
		if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `\:`) {
			return nil
		}
	}
	hosts := [2]string{"ollama.com", "registry.ollama.ai"}
	switch {
	case len(parts) == 1:
		parts = []string{"library", parts[0]}
	case len(parts) > 2: // hf.co/<who>/<model>
		hosts = [2]string{parts[0], parts[0]}
		parts = parts[1:]
	}
	at := filepath.Join(append(parts, tag)...)
	return []string{filepath.Join(dir, "manifests-v2", hosts[0], at), filepath.Join(dir, "manifests", hosts[1], at)}
}

var (
	errMadeOfMore  = errors.New("Ollama doesn't say what all of it is made of")
	errMadeUnknown = errors.New("it's made in a way that this Chimera doesn't know")
)

func madeOfManifest(dir string, b []byte, deep int) (m ollamaMade, err error) {
	type layer struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
		From      string `json:"from"`
	}
	var man struct {
		Config    layer   `json:"config"`
		Layers    []layer `json:"layers"`
		Manifests []layer `json:"manifests"`
	}
	if json.Unmarshal(b, &man) != nil {
		return m, errMadeUnknown
	}
	blob := func(l layer) string {
		if !digestRe.MatchString(l.Digest) {
			return ""
		}
		return filepath.Join(dir, "blobs", strings.Replace(l.Digest, ":", "-", 1))
	}
	if len(man.Layers) == 0 && deep == 0 { // one for each kind of engine: the one that was pulled
		for _, x := range man.Manifests {
			if b, err := readSmall(blob(x), 4<<20); err == nil {
				if m, err = madeOfManifest(dir, b, 1); err == nil {
					return m, nil
				}
			}
		}
		return m, errMadeUnknown
	}
	small := func(l layer) []byte {
		b, e := readSmall(blob(l), 8<<20)
		if e != nil && err == nil {
			err = fmt.Errorf("a part of it can't be read in Ollama's folder (%v)", e)
		}
		return b
	}
	var cfg struct {
		Format   string `json:"model_format"`
		Renderer string `json:"renderer"`
		Parser   string `json:"parser"`
		Requires string `json:"requires"`
	}
	if json.Unmarshal(small(man.Config), &cfg); err != nil || cfg.Format != "gguf" {
		return m, firstError(err, errMadeUnknown)
	}
	m.Renderer, m.Parser, m.Requires = cfg.Renderer, cfg.Parser, cfg.Requires
	for _, l := range man.Layers {
		kind, ok := strings.CutPrefix(l.MediaType, ollamaLayer)
		if !ok || blob(l) == "" {
			return m, errMadeUnknown
		}
		switch kind {
		case "model":
			m.Files = append(m.Files, ollamaFile{Name: l.From, Digest: l.Digest})
		case "projector":
			m.Eyes = append(m.Eyes, l.Digest)
		case "template":
			m.Template = string(small(l))
		case "system":
			m.System = string(small(l))
		case "license":
			m.Licenses = append(m.Licenses, string(small(l)))
		case "params":
			if b := small(l); err == nil && json.Unmarshal(b, &m.Params) != nil {
				err = errMadeUnknown
			}
		case "messages":
			if b := small(l); err == nil && json.Unmarshal(b, &m.Messages) != nil {
				err = errMadeUnknown
			}
		default: // an adapter, say
			return m, errMadeUnknown
		}
	}
	if len(m.Files) == 0 && err == nil {
		err = errMadeUnknown
	}
	return m, err
}

func firstError(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}

// madeOfShow is ollamaMadeOf as far as /api/show goes: a model in one file, with nothing it doesn't tell.
func madeOfShow(ctx context.Context, oc *OllamaClient, model string) (m ollamaMade, err error) {
	s, err := oc.ShowFull(ctx, model)
	if err != nil {
		return m, err
	}
	for _, line := range strings.Split(s.Modelfile, "\n") {
		word, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch strings.ToUpper(word) {
		case "FROM":
			d := blobDigest(strings.Trim(strings.TrimSpace(rest), `"`))
			if d == "" {
				return m, errMadeOfMore
			}
			if _, ours := eyesByDigest(d); ours {
				m.Eyes = append(m.Eyes, d)
			} else {
				m.Files = append(m.Files, ollamaFile{Digest: d})
			}
		case "ADAPTER", "MESSAGE":
			return m, errMadeOfMore
		}
	}
	if parts, _ := s.ModelInfo["split.count"].(float64); len(m.Files) != 1 || parts > 1 || s.Details.Format != "gguf" {
		return m, errMadeOfMore
	}
	if s.TemplateSource == "" || s.TemplateSource == "template" {
		m.Template = s.Template
	}
	m.System, m.Renderer, m.Parser = s.System, s.Renderer, s.Parser
	m.Params = parseOllamaParameters(s.Parameters)
	if s.License != "" {
		m.Licenses = []string{s.License}
	}
	return m, nil
}

// eyesByDigest is the vision file of the list with that digest.
func eyesByDigest(digest string) (f bigFileSpec, ok bool) {
	for _, e := range eyesFits {
		if f, ok = eyesFor(modelHead{Arch: e.arch, Width: e.width}); ok && digest == "sha256:"+f.SHA256 {
			return f, true
		}
	}
	return bigFileSpec{}, false
}

// request is what /api/create is asked for: the model under that name, with these vision files (their names by digest).
func (m ollamaMade) request(name string, eyes map[string]string) map[string]any {
	files := map[string]string{}
	named := true
	for i, f := range m.Files { // the names they came with, when they're names of files, in this order
		named = named && strings.HasSuffix(strings.ToLower(f.Name), ".gguf") && !strings.ContainsAny(f.Name, `/\`) && (i == 0 || m.Files[i-1].Name < f.Name)
	}
	for i, f := range m.Files {
		n := f.Name
		if !named {
			n = fmt.Sprintf("model-%05d-of-%05d.gguf", i+1, len(m.Files))
		}
		files[n] = f.Digest
	}
	for digest, n := range eyes {
		files["vision-"+n] = digest // sorted after the model's own
	}
	req := map[string]any{"model": name, "files": files}
	add := func(k string, v any, has bool) {
		if has {
			req[k] = v
		}
	}
	add("template", m.Template, m.Template != "")
	add("system", m.System, m.System != "")
	add("parameters", m.Params, len(m.Params) > 0)
	add("license", m.Licenses, len(m.Licenses) > 0)
	add("messages", m.Messages, len(m.Messages) > 0)
	add("renderer", m.Renderer, m.Renderer != "")
	add("parser", m.Parser, m.Parser != "")
	add("requires", m.Requires, m.Requires != "")
	return req
}

// sameBut says whether two models are made of the same but for their vision files and what their files are called.
func (m ollamaMade) sameBut(o ollamaMade) bool {
	plain := func(m ollamaMade) ollamaMade {
		m.Files = slices.Clone(m.Files)
		for i := range m.Files {
			m.Files[i].Name = ""
		}
		m.Eyes = nil
		return m
	}
	return reflect.DeepEqual(plain(m), plain(o))
}

// giveOllamaEyes puts a vision file into a model in Ollama. file fetches it when Ollama hasn't got it; adding is called
// once it's there.
func (a *App) giveOllamaEyes(ctx context.Context, model string, f bigFileSpec, file func() (string, error), adding func()) error {
	oc := a.ollama.Client()
	was, err := ollamaMadeOf(ctx, oc, model)
	if err != nil {
		return err
	}
	if len(was.Eyes) > 0 {
		return errors.New("it has a vision file already")
	}
	digest := "sha256:" + f.SHA256
	has, err := oc.HasBlob(ctx, digest)
	if err != nil {
		return err
	}
	if !has {
		at, err := file()
		if err != nil {
			return err
		}
		adding()
		r, err := os.Open(at)
		if err != nil {
			return err
		}
		err = oc.PushBlob(ctx, digest, r, f.Size)
		r.Close()
		if err != nil {
			return err
		}
	}
	adding()
	return a.remakeOllama(ctx, oc, model, was, map[string]string{digest: f.SaveAs})
}

// takeOllamaEyes takes a vision file from the list out of a model in Ollama.
func (a *App) takeOllamaEyes(ctx context.Context, model string) error {
	oc := a.ollama.Client()
	was, err := ollamaMadeOf(ctx, oc, model)
	if err != nil {
		return err
	}
	left := map[string]string{}
	for i, d := range was.Eyes {
		if _, ours := eyesByDigest(d); !ours {
			left[d] = fmt.Sprintf("%d.gguf", i+1)
		}
	}
	return a.remakeOllama(ctx, oc, model, was, left)
}

// remakeOllama makes a model of what it was, with these vision files, and puts it in its place.
func (a *App) remakeOllama(ctx context.Context, oc *OllamaClient, model string, was ollamaMade, eyes map[string]string) error {
	try := eyesTry + ":" + randomID(6)
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = oc.Delete(ctx, try)
	}()
	if err := oc.Create(ctx, was.request(try, eyes), nil); err != nil {
		return err
	}
	now, err := ollamaMadeOf(ctx, oc, try)
	if err != nil {
		return err
	}
	sh, err := oc.Show(ctx, try)
	if err != nil {
		return err
	}
	if !was.sameBut(now) || len(now.Eyes) != len(eyes) || slices.Contains(sh.Capabilities, "vision") != (len(eyes) > 0) {
		return errors.New("Ollama made it differently than it was, so the one that's there was left as it is")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	digest := func() string { // "" when Ollama doesn't say: then it's timed again
		tags, _ := oc.Tags(ctx)
		for _, t := range tags {
			if normModel(t.Name) == normModel(model) {
				return t.Digest
			}
		}
		return ""
	}
	before := digest()
	if err := oc.Copy(ctx, try, model); err != nil {
		return err
	}
	a.perf.SameUnder(model, before, digest())
	a.ollama.Refresh()
	signal1(a.node.beatNow)
	return nil
}

// dropEyesTries removes what a Chimera that was killed in the middle left in Ollama.
func (a *App) dropEyesTries(oc *OllamaClient, tags []ollamaTag) {
	for _, t := range tags {
		if isEyesTry(t.Name) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = oc.Delete(ctx, t.Name)
			cancel()
		}
	}
}
