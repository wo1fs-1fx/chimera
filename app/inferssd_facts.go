package main

// inferssd_facts.go: what InferSSD says without running a model: of a model's file (Facts), and of this
// computer and its drives (Measure, DriveSpeed). A model's thinking levels are read from its own chat
// template (thinkingLevels), since the program tells them only once it runs the model.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// ssdFactsSeen is what was read of a file, kept while that file stays as it was.
type ssdFactsSeen struct {
	size  int64
	at    time.Time
	facts ssdFacts
}

// ssdFactsTime is the longest reading a model's headers may take: a drive that has gone to sleep takes a while,
// and macOS holds the first look at another drive until the person allows it.
const ssdFactsTime = 2 * time.Minute

// Facts reads a model's first file, and the headers of the others beside it. An error is in words for the
// person who picked it.
func (p *InferSSD) Facts(ctx context.Context, first string) (ssdFacts, error) {
	st, err := pickedModel(first)
	if err != nil {
		return ssdFacts{}, err
	}
	p.mu.Lock()
	seen, ok := p.facts[first]
	p.mu.Unlock()
	if ok && seen.size == st.Size() && seen.at.Equal(st.ModTime()) {
		return seen.facts, nil
	}
	if err := p.Ready(ctx, nil); err != nil {
		return ssdFacts{}, err
	}
	server := p.server()
	if server == "" {
		return ssdFacts{}, errors.New("Chimera can't find the server of the InferSSD that's installed here.")
	}
	cctx, cancel := context.WithTimeout(ctx, ssdFactsTime)
	defer cancel()
	cmd := exec.CommandContext(cctx, server, "--ssd-model-facts", first)
	cmd.Env = engineEnv(p.env("")...)
	cmd.WaitDelay = 2 * time.Second
	hideWindow(cmd)
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Run(); err != nil {
		switch {
		case ctx.Err() != nil:
			return ssdFacts{}, ctx.Err()
		case cctx.Err() != nil:
			return ssdFacts{}, errors.New("The file couldn't be read in time. If macOS asks whether Chimera may access that drive, click Allow and try again.")
		}
		return ssdFacts{}, factsTrouble(said.String(), first)
	}
	f, err := readSSDFacts(out.Bytes())
	if err != nil {
		log.Printf("inferssd: the facts of %s: %v", first, err)
		return ssdFacts{}, errCantRead
	}
	if f.helper {
		return ssdFacts{}, errHelperFile
	}
	template := chatTemplate(first)
	f.Thinking, f.DefaultLevel = thinkingLevels(template)
	f.ThinkingOff = thinkingOffWord(template)
	p.mu.Lock()
	p.facts[first] = ssdFactsSeen{st.Size(), st.ModTime(), f.ssdFacts}
	p.mu.Unlock()
	return f.ssdFacts, nil
}

var (
	errCantRead   = errors.New("InferSSD can't read this file. It may be made for another program, or cut short.")
	errHelperFile = errors.New("This is only a helper file of a model. Pick the model's own file.")
	errNotAModel  = errors.New("This isn't a model file Chimera can run. It needs a file that ends in .gguf.")

	partNameRe = regexp.MustCompile(`^(.+)-(\d{5})-of-(\d{5})(\.[^.]+)$`)
)

// pickedModel looks at a file someone picked by its name and its neighbours, before anything reads it.
func pickedModel(first string) (os.FileInfo, error) {
	st, err := os.Stat(first)
	switch {
	case errors.Is(err, os.ErrPermission):
		return nil, errors.New("Chimera isn't allowed to read this file.")
	case err != nil:
		return nil, errors.New("This file isn't there any more. Is its drive plugged in?")
	case !st.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(first), ".gguf"):
		return nil, errNotAModel
	}
	m := partNameRe.FindStringSubmatch(filepath.Base(first))
	if m == nil {
		return st, nil
	}
	n, of := atoiDefault(m[2], 0), atoiDefault(m[3], 0)
	if n != 1 {
		return nil, fmt.Errorf("This is part %d of %d. Pick part 1, with the others beside it.", n, of)
	}
	for i := 2; i <= of; i++ {
		name := fmt.Sprintf("%s-%05d-of-%s%s", m[1], i, m[3], m[4])
		if !fileExists(filepath.Join(filepath.Dir(first), name)) {
			return nil, fmt.Errorf("Part %d of %d is missing: %s.", i, of, name)
		}
	}
	return st, nil
}

// factsTrouble is why the program couldn't read a model's file, from what it said, in plain words.
func factsTrouble(said, first string) error {
	if m := regexp.MustCompile(`unknown model architecture: '([^']*)'`).FindStringSubmatch(said); m != nil {
		return fmt.Errorf("InferSSD doesn't know this kind of model yet (%s).", cutLine(m[1]))
	}
	switch {
	case strings.Contains(said, "corrupted or incomplete"), strings.Contains(said, "not within the file bounds"):
		return errors.New("This file isn't complete: the download, or the copy of it, was cut short.")
	case strings.Contains(said, "failed to load GGUF split from"):
		return errors.New("One of the model's parts couldn't be read. Is it complete?")
	}
	kind := ""
	_ = ggufScan(first, func(key string, _ uint32, _ uint64, s string) bool {
		if key == "general.type" {
			kind = s
		}
		return kind != ""
	})
	if kind != "" && kind != "model" {
		return errHelperFile
	}
	log.Printf("inferssd: %s can't be read: %s", first, lastLines(said, 2))
	return errCantRead
}

// server is InferSSD's own server program, which reads the headers.
func (p *InferSSD) server() string {
	switch {
	case p.on("darwin"):
		return filepath.Join(p.dir(), "bin", ssdServerName)
	case p.on("windows"):
		return filepath.Join(p.dir(), "bin", ssdServerName+".exe")
	}
	return installedServer(p.installed())
}

var ssdResourcesRe = regexp.MustCompile(`INFERSSD_RESOURCES:-(?:'([^'\n]+)'|([^}'"\s]+))\}`)

// installedServer is the server of an InferSSD its own installer put on this computer: its command is a
// small script that names a list, and that names the server.
func installedServer(command string) string {
	b, err := os.ReadFile(command)
	if err != nil || len(b) > 64<<10 {
		return ""
	}
	m := ssdResourcesRe.FindSubmatch(b)
	if m == nil {
		return ""
	}
	list := firstOf(string(m[1]), string(m[2]))
	var r struct {
		Binary string `json:"binary"`
	}
	b, err = os.ReadFile(list)
	if err != nil || json.Unmarshal(b, &r) != nil || r.Binary == "" {
		return ""
	}
	if !filepath.IsAbs(r.Binary) {
		r.Binary = filepath.Join(filepath.Dir(list), r.Binary)
	}
	if !sizeIsMore(r.Binary) {
		return ""
	}
	return r.Binary
}

// ---------- what the headers say ----------

type ssdFileFacts struct {
	ssdFacts
	helper bool // no model of its own: a part that goes with one (its picture part, a draft head)
}

// readSSDFacts adds up what the program says of a model's file (inferssd-server --ssd-model-facts).
func readSSDFacts(b []byte) (ssdFileFacts, error) {
	var d struct {
		Architecture string                     `json:"architecture"`
		Layers       int                        `json:"layers"`
		DraftLayers  int                        `json:"draft_layers"`
		Metadata     map[string]json.RawMessage `json:"metadata"`
		Tensors      []struct {
			Name  string `json:"name"`
			Bytes int64  `json:"bytes"`
		} `json:"tensors"`
		Experts *struct {
			Count int64 `json:"count"`
			Used  int64 `json:"used"`
		} `json:"experts"`
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return ssdFileFacts{}, err
	}
	if d.Architecture == "" || len(d.Tensors) == 0 {
		return ssdFileFacts{}, errors.New("no kind of model, or no tensors")
	}
	meta := ssdMeta{d.Metadata, d.Architecture}
	f := ssdFileFacts{}
	f.Kind, f.Name = d.Architecture, meta.text("general.name")
	f.Licence = firstOf(meta.text("general.license.name"), meta.text("general.license"))
	f.Context = int(meta.num("context_length"))
	var words, input int64 // the table of its words, and whether it writes with a table of its own
	output := false
	for _, t := range d.Tensors {
		switch name := t.Name; {
		case strings.Contains(name, "_exps") && !strings.HasSuffix(name, ".scale"):
			f.Experts += t.Bytes
		case name == "token_embd.weight":
			words += t.Bytes
			input++
		case name == "per_layer_token_embd.weight", strings.Contains(name, "engram_embd"), strings.Contains(name, "engram") && t.Bytes > 5e9:
			f.Tables += t.Bytes
		default:
			f.Always += t.Bytes
			output = output || name == "output.weight"
		}
	}
	if output {
		f.Tables += words // read a row a word
	} else {
		f.Always += words // it writes with it too
	}
	f.helper = input == 0
	if d.Experts != nil && d.Experts.Count > 0 {
		f.PerToken = f.Experts / d.Experts.Count * d.Experts.Used
	}
	f.Draft = d.DraftLayers > 0 || meta.num("nextn_predict_layers") > 0
	f.ChatToken = meta.chatToken(d.Layers)
	return f, nil
}

// ssdMeta is a model's settings as its file has them, by name; those of its kind go without that in front.
type ssdMeta struct {
	all  map[string]json.RawMessage
	kind string
}

func (m ssdMeta) raw(key string) json.RawMessage {
	if v, ok := m.all[m.kind+"."+key]; ok {
		return v
	}
	return m.all[key]
}

func (m ssdMeta) text(key string) (s string) {
	_ = json.Unmarshal(m.raw(key), &s)
	return strings.TrimSpace(s)
}

func (m ssdMeta) num(key string) (n float64) {
	if json.Unmarshal(m.raw(key), &n) != nil || n < 0 {
		return 0
	}
	return n
}

// list is a setting given for each layer (nil: it isn't there, or is one number for all).
func (m ssdMeta) list(key string) []float64 {
	var ns []float64
	if json.Unmarshal(m.raw(key), &ns) == nil {
		return ns
	}
	ns = nil // half filled by the try
	var bs []bool
	if json.Unmarshal(m.raw(key), &bs) != nil {
		return nil
	}
	for _, b := range bs {
		n := 0.0
		if b {
			n = 1
		}
		ns = append(ns, n)
	}
	return ns
}

// chatToken is about how many bytes of memory each token of a chat takes: what the layers that look back at
// it keep of it, and a third more for what goes with that, as measured on the models that were tried. 0 when
// the file doesn't say enough.
func (m ssdMeta) chatToken(layers int) int64 {
	if n := int(m.num("block_count") - m.num("nextn_predict_layers")); n > 0 {
		layers = n
	}
	heads := m.num("attention.head_count")
	kv := m.num("attention.head_count_kv")
	if kv == 0 {
		kv = heads
	}
	wide := m.num("embedding_length")
	size := func(key string) float64 {
		if n := m.num(key); n > 0 {
			return n
		}
		if heads > 0 {
			return wide / heads
		}
		return 0
	}
	keeps := kv * float64(layers)
	switch {
	case len(m.list("attention.head_count_kv")) > 0: // each layer's own, 0 where it keeps nothing
		keeps = 0
		for i, n := range m.list("attention.head_count_kv") {
			if i < layers {
				keeps += n
			}
		}
	case len(m.list("attention.recurrent_layers")) > 0:
		keeps = 0
		for i, n := range m.list("attention.recurrent_layers") {
			if i < layers && n == 0 {
				keeps += kv
			}
		}
	case len(m.list("attention.kv_source_layers")) > 0: // the others read what these keep
		keeps = kv * float64(len(m.list("attention.kv_source_layers")))
	case m.num("full_attention_interval") > 1:
		keeps = kv * float64(int(float64(layers)/m.num("full_attention_interval")))
	}
	return int64(keeps * (size("attention.key_length") + size("attention.value_length")) * 2 * 1.3)
}

// ---------- its thinking levels ----------

// chatTemplate is the template in a model's file that its chats are written with ("" for none).
func chatTemplate(first string) string {
	out := ""
	_ = ggufScan(first, func(key string, _ uint32, _ uint64, s string) bool {
		if key == "tokenizer.chat_template" {
			out = s
		}
		return out != ""
	})
	return out
}

var (
	templateNoteRe  = regexp.MustCompile(`(?s)\{#.*?#\}`)
	templateCodeRe  = regexp.MustCompile(`(?s)\{%.*?%\}|\{\{.*?\}\}`)
	templateLevelRe = regexp.MustCompile(`'(minimal|low|medium|high|xhigh|max)'|"(minimal|low|medium|high|xhigh|max)"`)
	templateOffRe   = regexp.MustCompile(`(?:^|[^.\w])enable_thinking\s*(?:[^=\s\w]|==|\s\w)`) // asked for, not only set
	templateNoneRe  = regexp.MustCompile(`'none'|"none"`)
	templateWordRe  = regexp.MustCompile(`'(no_think)'|"(no_think)"`)                                                  // an effort that means none, as Hy4's template has it
	templateSameRe  = regexp.MustCompile(`==\s*['"](\w+)['"]\s*-?%\}\s*\{%-?\s*set\s+\w+\s*=\s*['"](\w+)['"]\s*-?%\}`) // "when it's high, take xhigh"
	templatePrintRe = regexp.MustCompile(`(?s)\{\{(?:[^}]|\}[^}])*?[+~]\s*reasoning_effort`)

	levelOrder = []string{"minimal", "low", "medium", "high", "xhigh", "max"}
)

// templateCode is what a chat template does, without its notes and its words.
func templateCode(template string) string {
	return strings.Join(templateCodeRe.FindAllString(templateNoteRe.ReplaceAllString(template, ""), -1), "\n")
}

// thinkingOffWord is the reasoning_effort a template takes for no thinking, where that's a word of its own (""
// where it isn't).
func thinkingOffWord(template string) string {
	code := templateCode(template)
	if m := templateWordRe.FindStringSubmatch(code); m != nil && strings.Contains(code, "reasoning_effort") {
		return firstOf(m[1], m[2])
	}
	return ""
}

// thinkingLevels are the levels a chat template knows, "off" first where thinking can be switched off, and
// the one to start with: medium where it has that, else the lowest. None for a template that doesn't ask how
// much to think. A template names its levels in its code, each a word in quotes, and may turn down any other
// word, so only what stands there is offered.
func thinkingLevels(template string) (levels []string, start string) {
	code := templateCode(template)
	off, word := templateOffRe.MatchString(code), thinkingOffWord(template)
	var words []string
	if strings.Contains(code, "reasoning_effort") {
		off = off || templateNoneRe.MatchString(code) // InferSSD turns "off" into that one where it's known
		found := map[string]bool{}
		for _, m := range templateLevelRe.FindAllStringSubmatch(code, -1) {
			found[firstOf(m[1], m[2])] = true
		}
		if m := templateSameRe.FindStringSubmatch(code); m != nil && found[m[1]] && m[1] != m[2] {
			delete(found, m[2]) // two words for one level
		}
		for _, w := range levelOrder {
			if found[w] {
				words = append(words, w)
			}
		}
		// One that writes whatever word it's given into the chat, as gpt-oss's does, knows these.
		if p := templatePrintRe.FindString(code); p != "" && !strings.Contains(p, "raise_exception") && slices.Equal(words, []string{"medium"}) {
			words = []string{"low", "medium", "high"}
		}
	}
	switch {
	case word != "" && len(words) > 0:
		levels = append([]string{"off"}, words...)
	case len(words) == 0 && !off:
		return nil, ""
	case len(words) <= 1 && off: // it thinks or doesn't, and may know a word for thinking as much as it can
		levels = append([]string{"off", "on"}, words...)
	case len(words) == 1:
		return nil, "" // no choice
	case off:
		levels = append([]string{"off"}, words...)
	default:
		levels = words
	}
	for _, w := range []string{"medium", "low", "minimal", "high", "on"} {
		if slices.Contains(levels, w) {
			return levels, w
		}
	}
	return levels, levels[0]
}

// ---------- how fast this computer is ----------

// errSSDBusy is Measure's answer when this computer has something else to do: it measures only while nothing
// else does, or what it finds would be wrong.
var errSSDBusy = errors.New("this computer is busy: it's measured another time")

// errMeasuring is Measure's answer while it's under way already.
var errMeasuring = errors.New("this computer is being measured already")

// Measure has InferSSD learn how fast this computer and the drive that model is on are: a few minutes, once,
// which the model's first start then doesn't take. It's called off when ctx ends, when anything here wants to
// work, and when Chimera quits; what was measured by then is lost.
func (p *InferSSD) Measure(ctx context.Context, first string, say func(string)) error {
	if say == nil {
		say = func(string) {}
	}
	if err := p.Ready(ctx, say); err != nil {
		return err
	}
	if p.app != nil && p.app.modelsAtWork() {
		return errSSDBusy
	}
	mctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	var once sync.Once
	over := func() { once.Do(func() { close(done) }) }
	defer over()
	p.mu.Lock()
	if p.measure != nil {
		p.mu.Unlock()
		return errMeasuring
	}
	p.measure = func() { cancel(); <-done }
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.measure = nil
		p.mu.Unlock()
	}()
	if lockedBy(p.profile() + ".lock") { // a model's start is at it
		return errMeasuring
	}
	if err := os.MkdirAll(p.home(), 0o700); err != nil {
		return err
	}
	on := p.fileOn(first)
	if on == "" {
		on = p.program()
	}
	say("Getting it ready: measuring this computer, once (a few minutes)…")
	cmd := exec.Command(p.program(), "profile", "--model", on)
	cmd.Dir, cmd.Env = p.home(), engineEnv(p.env("")...)
	var said bytes.Buffer
	cmd.Stderr = &said
	newProcessGroup(cmd)
	hideWindow(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}
	watch := startWatchdog(cmd, "")
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	stop := func() {
		watch.stop()
		_ = interruptGroup(cmd)
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			killGroup(cmd)
			<-ended
		}
		dropDriveTests(filepath.Dir(on))
	}
	quit := make(<-chan struct{})
	if p.app != nil {
		quit = p.app.quit
	}
	for tick := time.NewTicker(500 * time.Millisecond); ; {
		select {
		case err := <-ended:
			tick.Stop()
			watch.stop()
			if err != nil {
				log.Printf("inferssd: measuring this computer: %v: %s", err, lastLines(said.String(), 3))
				return errors.New("this computer couldn't be measured: the first start tries again")
			}
			log.Printf("inferssd: measured this computer in %.0f s", time.Since(started).Seconds())
			return nil
		case <-mctx.Done():
			tick.Stop()
			stop()
			if ctx.Err() == nil {
				return errSSDBusy // called off for a start (callOff)
			}
			return ctx.Err()
		case <-quit:
			tick.Stop()
			stop()
			return errSSDBusy
		case <-tick.C:
			if p.app != nil && p.app.modelsAtWork() {
				tick.Stop()
				stop()
				return errSSDBusy
			}
		}
	}
}

// fileOn is a file on the drive that path is on, or will be, which is how the program is told which drive is
// meant: a folder it would go through whole, a drive's too ("" when there's no file to name, or no such drive).
func (p *InferSSD) fileOn(path string) string {
	at := nearestThere(path)
	st, err := os.Stat(at)
	switch {
	case err != nil || at == "/Volumes": // that drive isn't plugged in
		return ""
	case st.Mode().IsRegular():
		return at
	}
	own := p.program()
	dev, ok := driveOf(at)
	if mine, _ := driveOf(own); mine == dev && (ok || strings.EqualFold(filepath.VolumeName(at), filepath.VolumeName(own))) && sizeIsMore(own) {
		return own
	}
	entries, _ := os.ReadDir(at)
	for _, e := range entries {
		if e.Type().IsRegular() {
			return filepath.Join(at, e.Name())
		}
	}
	return ""
}

// callOff ends a measuring under way, if there is one, and waits for that.
func (p *InferSSD) callOff() {
	p.mu.Lock()
	stop := p.measure
	p.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// modelsAtWork says whether anything here works with a model now, or is about to: a reply, a step for
// another computer, an engine that starts or stops, a picture or a 3D model being made.
func (a *App) modelsAtWork() bool {
	if a.localWorkBusy() != "" || a.comfy.working() > 0 || len(a.charactersTurn) > 0 {
		return true
	}
	a.engines.mu.Lock()
	defer a.engines.mu.Unlock()
	for _, e := range a.engines.engines {
		if e.busy > 0 || e.starting != nil || e.status == "stopping" {
			return true
		}
	}
	return false
}

// ssdSpeed is how fast InferSSD found a drive, when its measurements were as they were at that time.
type ssdSpeed struct {
	at   time.Time
	gbps float64
}

// DriveSpeed is how fast InferSSD found the drive a model, or a folder, is on, in GB a second (0: it hasn't
// measured it). The page asks all the time, so it's answered at once with what's known; the program itself is
// asked in the background, which takes it a second, once for each drive as long as what it measured stays the
// same. Until its first answer that's 0 too.
func (p *InferSSD) DriveSpeed(first string) float64 {
	st, err := os.Stat(p.profile())
	if err != nil {
		return 0
	}
	at := nearestThere(first)
	if at == "/Volumes" || !sizeIsMore(p.program()) {
		return 0 // its drive isn't plugged in, or there's nothing to ask yet
	}
	dev, _ := driveOf(at) // 0 on Windows, where the path says it
	drive := fmt.Sprintf("%s %d", strings.ToUpper(filepath.VolumeName(at)), dev)
	p.mu.Lock()
	defer p.mu.Unlock()
	got, ok := p.speeds[drive]
	if ok && got.at.Equal(st.ModTime()) || p.asking[drive] {
		return got.gbps
	}
	p.asking[drive] = true
	go func() { // looking into another drive may wait until the person has allowed that
		n := p.askSpeed(p.fileOn(at))
		p.mu.Lock()
		delete(p.asking, drive)
		p.speeds[drive] = ssdSpeed{st.ModTime(), n} // 0: asked again once it has measured something new
		p.mu.Unlock()
		if n > 0 && p.app != nil {
			p.app.notify()
		}
	}()
	return got.gbps
}

// askSpeed asks the program what it measured of the drive a file is on (0: nothing).
func (p *InferSSD) askSpeed(file string) float64 {
	if file == "" {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.program(), "profile", "--show", "--json", "--model", file)
	cmd.Dir, cmd.Env, cmd.WaitDelay = p.home(), engineEnv(p.env("")...), 2*time.Second
	hideWindow(cmd)
	out, _ := cmd.Output()
	var r struct {
		Machine struct {
			Drive struct {
				Read float64 `json:"read_Bps"`
			} `json:"models_drive"`
		} `json:"machine"`
	}
	if json.Unmarshal(out, &r) != nil {
		return 0
	}
	return max(r.Machine.Drive.Read/1e9, 0)
}
