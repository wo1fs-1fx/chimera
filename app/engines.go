package main

// Engines: models that run on this computer outside Ollama, each from its own
// server that Chimera starts when a chat needs it and stops once it's been idle
// a while (DeepSeek V4.1 Flash read from an SSD by InferSSD, for example). An
// engine is this computer's own: it's never lent, never shown to the network,
// and long tasks and Heads don't use it. Engines are described in engines.json
// in the data folder; the server must speak the OpenAI chat API (streamed).

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EngineSpec is one entry of engines.json.
type EngineSpec struct {
	ID   string `json:"id"`             // lowercase letters, digits, dots and dashes: "deepseek-v4.1-flash"
	Name string `json:"name"`           // shown in the model picker
	Note string `json:"note,omitempty"` // a line shown with it
	// Command starts the server. {port}, {context} and {model} are filled in.
	Command []string `json:"command"`
	Dir     string   `json:"dir,omitempty"` // the command's working folder
	// ModelPaths: the first one that exists is {model} (say, an SSD that may be
	// unplugged, then a copy on the internal drive).
	ModelPaths []string `json:"model_paths,omitempty"`
	Port       int      `json:"port"`    // its API, on 127.0.0.1
	Context    int      `json:"context"` // tokens the server holds: prompt and answer
	MaxTokens  int      `json:"max_tokens,omitempty"`
	// Thinking lists the thinking levels it takes ("off" turns thinking off; the
	// rest go as reasoning_effort). Empty: it doesn't think, or not on request.
	Thinking        []string `json:"thinking,omitempty"`
	DefaultThinking string   `json:"default_thinking,omitempty"`
	IdleMinutes     int      `json:"idle_minutes,omitempty"`  // stop it after this long unused (default 20)
	StartSeconds    int      `json:"start_seconds,omitempty"` // how long it may take to be ready (default 600)
	FreeOllama      bool     `json:"free_ollama,omitempty"`   // unload Ollama's idle models before starting
	ModelName       string   `json:"model_name,omitempty"`    // the request's "model" field, if the server wants one
	// NoNote leaves out what Chimera tells the model about where it runs and its
	// limits (modelNote), for a server whose chat template refuses a system message.
	NoNote bool `json:"no_note,omitempty"`
	// Tools: the model may read the chat's folder and have a picture there looked at
	// (engine_tools.go). On unless set false, for a server that can't take tools.
	Tools *bool `json:"tools,omitempty"`

	// Set from engine-settings.json (the chat's Context slider), not from engines.json:
	BaseContext int  `json:"-"` // the window engines.json gives it
	FillAnswer  bool `json:"-"` // the window was set by hand: an answer may use all the room the chat leaves
	// Copies of the model that Chimera made on other drives (drives.go), newest
	// first: tried before ModelPaths.
	Copies []string `json:"-"`
}

// engineSetting is what the person changed for an engine in Chimera, kept in
// engine-settings.json beside engines.json (so engines.json stays as written).
type engineSetting struct {
	Context int      `json:"context,omitempty"`
	Copies  []string `json:"copies,omitempty"` // the model copied to faster drives (drives.go)
}

func (s engineSetting) empty() bool { return s.Context == 0 && len(s.Copies) == 0 }

// Context windows the chat's slider offers (tokens), up to what the model takes.
var contextSteps = []int{8192, 16384, 32768, 49152, 65536, 98304, 131072, 196608, 262144, 393216, 524288, 786432, 1048576}

const contextMin = 8192

// EngineView is what the interface shows of an engine.
type EngineView struct {
	ID              string   `json:"id"`
	Model           string   `json:"model"` // what a chat asks for: "engine:<id>"
	Name            string   `json:"name"`
	Note            string   `json:"note,omitempty"`
	Status          string   `json:"status"` // stopped, starting, ready, stopping, error, missing
	Error           string   `json:"error,omitempty"`
	Busy            bool     `json:"busy"`
	External        bool     `json:"external,omitempty"` // was already running: not Chimera's to stop
	ModelPath       string   `json:"model_path,omitempty"`
	Context         int      `json:"context"`
	MaxTokens       int      `json:"max_tokens"`
	Thinking        []string `json:"thinking,omitempty"`
	DefaultThinking string   `json:"default_thinking,omitempty"`
	IdleMinutes     int      `json:"idle_minutes"`
	ReadySecs       float64  `json:"ready_secs,omitempty"` // how long the last start took
	Since           string   `json:"since,omitempty"`      // when it became ready
	// The window: as set (Context), as engines.json gives it, the most the model
	// takes (from its file; 0 when unknown) and the one its server is running with.
	BaseContext    int   `json:"base_context"`
	MaxContext     int   `json:"max_context"`
	RunningContext int   `json:"running_context,omitempty"`
	ContextSteps   []int `json:"context_steps"`
	// What Chimera's note to the model adds to every request (tokens, counted as Chimera counts):
	// for a new chat (with its tools), and for a chat from before notes, which has no tools.
	NoteTokens       int `json:"note_tokens,omitempty"`
	LegacyNoteTokens int `json:"legacy_note_tokens,omitempty"`
	// Tools: it has them, so its replies' thinking and tool rounds stay in the chat it's sent.
	Tools bool `json:"tools,omitempty"`
	// ToolNames are the tools a new chat with it gets (the newest set; none with "tools": false).
	// A chat's own set is in its session view (chat_notes.go). ToolTokens is what their
	// definitions take of NoteTokens (Session's context breakdown).
	ToolNames  []string `json:"tool_names,omitempty"`
	ToolTokens int      `json:"tool_tokens,omitempty"`
	// Waiting: its model file has been waited on a while (macOS asking whether Chimera may read the drive).
	Waiting string `json:"waiting,omitempty"`
}

const enginePrefix = "engine:"

// engineID returns the engine a chat's model names, if it names one.
func engineID(model string) (string, bool) {
	if !strings.HasPrefix(model, enginePrefix) {
		return "", false
	}
	id := strings.TrimPrefix(model, enginePrefix)
	return id, validEngineID(id)
}

var engineIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,47}$`)

func validEngineID(id string) bool { return engineIDRe.MatchString(id) }

func (s EngineSpec) idle() time.Duration {
	if s.IdleMinutes > 0 {
		return time.Duration(s.IdleMinutes) * time.Minute
	}
	return 20 * time.Minute
}

func (s EngineSpec) startTimeout() time.Duration {
	if s.StartSeconds > 0 {
		return time.Duration(s.StartSeconds) * time.Second
	}
	return 10 * time.Minute
}

func (s EngineSpec) context() int {
	if s.Context > 0 {
		return s.Context
	}
	return 32768
}

func (s EngineSpec) toolsOn() bool { return s.Tools == nil || *s.Tools }

func (s EngineSpec) maxTokens() int {
	if s.FillAnswer {
		return s.context() // Run keeps it to the room the chat leaves
	}
	if s.MaxTokens > 0 && s.MaxTokens < s.context() {
		return s.MaxTokens
	}
	return s.context() * 3 / 4
}

// paths are where the model may be, in the order they're tried: the copies
// Chimera made on faster drives, then engines.json's.
func (s EngineSpec) paths() []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range append(append([]string(nil), s.Copies...), s.ModelPaths...) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

// modelPath is the first model file there is, or "" (and the first one wanted).
func (s EngineSpec) modelPath() (string, string) {
	ps := s.paths()
	for _, p := range ps {
		if fileExists(p) {
			return p, ""
		}
	}
	if len(s.ModelPaths) > 0 {
		return "", s.ModelPaths[0]
	}
	if len(ps) > 0 {
		return "", ps[0]
	}
	return "", ""
}

// argv fills in the command's placeholders.
func (s EngineSpec) argv(model string) []string {
	out := make([]string, len(s.Command))
	r := strings.NewReplacer("{port}", strconv.Itoa(s.Port), "{context}", strconv.Itoa(s.context()), "{model}", model)
	for i, a := range s.Command {
		out[i] = r.Replace(a)
	}
	return out
}

// thinkingOn says whether a reply at this level thinks: false only when Chimera turns
// thinking off (the level resolves to "off"); a server that isn't told may think.
func (s EngineSpec) thinkingOn(level string) bool {
	if len(s.Thinking) == 0 {
		return true
	}
	if level == "" {
		level = s.DefaultThinking
	}
	if level != "off" {
		return true
	}
	for _, t := range s.Thinking {
		if t == "off" {
			return false
		}
	}
	return true
}

// thinkingFields turns a thinking level into the request's fields.
func (s EngineSpec) thinkingFields(level string, body map[string]any) {
	if len(s.Thinking) == 0 {
		return
	}
	if level == "" {
		level = s.DefaultThinking
	}
	ok := false
	for _, t := range s.Thinking {
		if t == level {
			ok = true
		}
	}
	if !ok || level == "" {
		return
	}
	if level == "off" {
		body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
		return
	}
	body["chat_template_kwargs"] = map[string]any{"enable_thinking": true}
	body["reasoning_effort"] = level
}

type engine struct {
	spec EngineSpec

	status    string
	err       string
	external  bool
	modelPath string
	cmd       *exec.Cmd
	watch     *exec.Cmd // kills the server if Chimera dies first
	watchPipe *os.File  // its end of the watchdog's pipe
	exited    chan struct{}
	readyIn   time.Duration
	readyAt   time.Time
	lastUsed  time.Time
	busy      int
	ctx       int           // the window its server was started with (0: not Chimera's, or not running)
	starting  chan struct{} // closed when a start finishes (ready or not)
	cancels   map[int]context.CancelFunc
	nextReq   int
	turn      chan struct{} // one reply at a time
}

// EngineManager runs the engines in engines.json.
type EngineManager struct {
	app  *App
	path string
	logs string
	sets string // engine-settings.json: what the chat's Context slider set

	mu       sync.Mutex
	specs    []EngineSpec
	loadErr  string
	modTime  time.Time
	setsTime time.Time
	settings map[string]engineSetting
	modelMax map[string]int       // a model file's own longest window, by path and size
	reading  map[string]time.Time // model files being read for it, since when
	engines  map[string]*engine
	client   *http.Client
}

func NewEngineManager(app *App, dataDir string) *EngineManager {
	m := &EngineManager{app: app, path: filepath.Join(dataDir, "engines.json"), logs: filepath.Join(dataDir, "engines"),
		sets: filepath.Join(dataDir, "engine-settings.json"), settings: map[string]engineSetting{}, modelMax: map[string]int{}, reading: map[string]time.Time{},
		engines: map[string]*engine{},
		client:  &http.Client{Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext}}}
	m.reloadLocked()
	return m
}

// reloadLocked rereads engines.json and engine-settings.json when either changed,
// so edits apply without a restart.
func (m *EngineManager) reloadLocked() {
	st, err := os.Stat(m.path)
	if err != nil {
		m.specs, m.loadErr, m.modTime = nil, "", time.Time{}
		return
	}
	var setsTime time.Time
	if ss, err := os.Stat(m.sets); err == nil {
		setsTime = ss.ModTime()
	}
	if st.ModTime().Equal(m.modTime) && setsTime.Equal(m.setsTime) {
		return
	}
	m.modTime, m.setsTime = st.ModTime(), setsTime
	m.settings = map[string]engineSetting{}
	if b, err := os.ReadFile(m.sets); err == nil {
		_ = json.Unmarshal(b, &m.settings)
	}
	b, err := os.ReadFile(m.path)
	if err != nil {
		m.loadErr = err.Error()
		return
	}
	var specs []EngineSpec
	if err := json.Unmarshal(b, &specs); err != nil {
		m.loadErr = "engines.json: " + err.Error()
		log.Printf("engines: %s", m.loadErr)
		return
	}
	m.loadErr = ""
	m.specs = nil
	seen := map[string]bool{}
	for _, s := range specs {
		if !validEngineID(s.ID) || seen[s.ID] || len(s.Command) == 0 || s.Port <= 0 || s.Port > 65535 {
			log.Printf("engines: skipping an entry with a bad id, no command or no port (%q)", s.ID)
			continue
		}
		if s.Name == "" {
			s.Name = s.ID
		}
		s.BaseContext = s.context()
		if set, ok := m.settings[s.ID]; ok && set.Context >= contextMin {
			s.Context, s.FillAnswer = set.Context, true
		}
		s.Copies = m.settings[s.ID].Copies
		seen[s.ID] = true
		m.specs = append(m.specs, s)
		if e := m.engines[s.ID]; e != nil {
			e.spec = s // a running server keeps going; new settings apply from its next start
		}
	}
}

func (m *EngineManager) getLocked(id string) (*engine, bool) {
	m.reloadLocked()
	for _, s := range m.specs {
		if s.ID != id {
			continue
		}
		e := m.engines[id]
		if e == nil {
			e = &engine{spec: s, status: "stopped", cancels: map[int]context.CancelFunc{}, turn: make(chan struct{}, 1)}
			m.engines[id] = e
		}
		return e, true
	}
	return nil, false
}

// Views lists the engines for the interface.
func (m *EngineManager) Views() []EngineView {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	out := []EngineView{}
	for _, s := range m.specs {
		e, _ := m.getLocked(s.ID)
		v := EngineView{ID: s.ID, Model: enginePrefix + s.ID, Name: s.Name, Note: s.Note, Status: e.status, Error: e.err,
			Busy: e.busy > 0, External: e.external, ModelPath: e.modelPath, Context: s.context(), MaxTokens: s.maxTokens(),
			Thinking: s.Thinking, DefaultThinking: s.DefaultThinking, IdleMinutes: int(s.idle() / time.Minute),
			BaseContext: s.BaseContext, ContextSteps: contextSteps}
		if note := s.modelNoteWith(s.newChatTools(), m.app.skillIndex(), ""); note != "" {
			v.NoteTokens = estimateTokens(note) + roomLineTokens
		}
		if note := s.legacyNote(); note != "" {
			v.LegacyNoteTokens = estimateTokens(note) + roomLineTokens
		}
		if s.toolsOn() {
			v.NoteTokens += toolDefTokens
			v.Tools = true
			v.ToolNames, v.ToolTokens = toolSetNames[toolSetVersion], toolDefTokens
		}
		if p, _ := s.modelPath(); p != "" {
			v.MaxContext = m.modelMaxLocked(p)
			v.Waiting = m.waitingLocked(p)
		}
		if e.cmd != nil && e.status == "ready" {
			v.RunningContext = e.ctx
		}
		if e.status == "stopped" || e.status == "error" {
			if p, want := s.modelPath(); p == "" && want != "" {
				v.Status, v.Error = "missing", "Can't find the model at "+want+" (is the drive plugged in?)"
			} else {
				v.ModelPath = p
			}
		}
		if !e.readyAt.IsZero() && e.status == "ready" {
			v.ReadySecs = round1(e.readyIn.Seconds())
			v.Since = e.readyAt.Format(time.RFC3339)
		}
		out = append(out, v)
	}
	return out
}

// SetContext changes an engine's window (tokens). The setting is kept in
// engine-settings.json; a running server keeps its window until the next reply,
// which starts it again with the new one. Setting it back to what engines.json
// says removes the setting.
func (m *EngineManager) SetContext(id string, tokens int) (EngineView, error) {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	if !ok {
		m.mu.Unlock()
		return EngineView{}, fmt.Errorf("there's no engine called %s here", id)
	}
	limit := 0
	if p, _ := e.spec.modelPath(); p != "" {
		limit = m.modelMaxLocked(p)
	}
	if limit <= 0 {
		limit = contextSteps[len(contextSteps)-1]
	}
	switch {
	case tokens < contextMin:
		m.mu.Unlock()
		return EngineView{}, fmt.Errorf("the window can't be under %s tokens", fmtK(contextMin))
	case tokens > limit:
		m.mu.Unlock()
		return EngineView{}, fmt.Errorf("%s takes at most %s tokens", e.spec.Name, fmtK(limit))
	}
	err := m.changeSettingLocked(id, func(set *engineSetting) {
		set.Context = tokens
		if tokens == e.spec.BaseContext {
			set.Context = 0 // as engines.json says: no setting
		}
	})
	m.mu.Unlock()
	if err != nil {
		return EngineView{}, err
	}
	log.Printf("engines: %s's window set to %d tokens", id, tokens)
	m.app.notify()
	for _, v := range m.Views() {
		if v.ID == id {
			return v, nil
		}
	}
	return EngineView{}, fmt.Errorf("there's no engine called %s here", id)
}

// changeSettingLocked changes an engine's setting in engine-settings.json (an
// empty one is removed) and rereads it.
func (m *EngineManager) changeSettingLocked(id string, fn func(*engineSetting)) error {
	sets := map[string]engineSetting{}
	for k, v := range m.settings {
		sets[k] = v
	}
	set := sets[id]
	set.Copies = append([]string(nil), set.Copies...)
	fn(&set)
	if set.empty() {
		delete(sets, id)
	} else {
		sets[id] = set
	}
	b, _ := json.MarshalIndent(sets, "", "  ")
	if err := writeFileAtomic(m.sets, b); err != nil {
		return err
	}
	m.setsTime = time.Time{} // reread at once
	m.reloadLocked()
	return nil
}

// AddCopy has an engine load its model from path first (a copy made on a
// faster drive: drives.go). The copies it had stay, tried after it.
func (m *EngineManager) AddCopy(id, path string) error {
	m.mu.Lock()
	if _, ok := m.getLocked(id); !ok {
		m.mu.Unlock()
		return fmt.Errorf("there's no engine called %s here", id)
	}
	err := m.changeSettingLocked(id, func(set *engineSetting) {
		keep := []string{path}
		for _, p := range set.Copies {
			if p != path {
				keep = append(keep, p)
			}
		}
		set.Copies = keep
	})
	m.mu.Unlock()
	if err == nil {
		log.Printf("engines: %s now loads its model from %s first", id, path)
		m.app.notify()
	}
	return err
}

// DropCopiesUnder forgets the copies Chimera made on the volumes mounted at
// mounts, once those were erased (drives.go).
func (m *EngineManager) DropCopiesUnder(mounts []string) {
	if len(mounts) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	for id, set := range m.settings {
		var keep []string
		for _, p := range set.Copies {
			gone := false
			for _, mt := range mounts {
				if mt != "/" && inside(p, mt) {
					gone = true
				}
			}
			if !gone {
				keep = append(keep, p)
			}
		}
		if len(keep) != len(set.Copies) {
			_ = m.changeSettingLocked(id, func(s *engineSetting) { s.Copies = keep })
			log.Printf("engines: forgot %s's copies on an erased drive", id)
		}
	}
}

// EngineModel is where an engine's model is, for the drives (drives.go).
type EngineModel struct {
	ID, Name    string
	Paths       []string        // where it may be, in the order tried
	Copies      map[string]bool // the ones Chimera made
	Loads       string          // the one it loads now ("" if none is there)
	Running     bool
	RunningFrom string // the one its running server was started with
}

func (m *EngineManager) Models() []EngineModel {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	var out []EngineModel
	for _, s := range m.specs {
		e, _ := m.getLocked(s.ID)
		em := EngineModel{ID: s.ID, Name: s.Name, Paths: s.paths(), Copies: map[string]bool{}}
		for _, p := range s.Copies {
			em.Copies[p] = true
		}
		em.Loads, _ = s.modelPath()
		if e.cmd != nil || e.status == "starting" || e.status == "ready" || e.status == "stopping" {
			em.Running, em.RunningFrom = true, e.modelPath
			if em.RunningFrom == "" || e.status == "starting" && e.cmd == nil {
				em.RunningFrom = em.Loads // about to start from it, or started outside Chimera: likely the same
			}
		}
		out = append(out, em)
	}
	return out
}

// RunningFrom is the model file each running engine's server reads, by engine.
func (m *EngineManager) RunningFrom() map[string]string {
	out := map[string]string{}
	for _, em := range m.Models() {
		if em.Running && em.RunningFrom != "" {
			out[em.ID] = em.RunningFrom
		}
	}
	return out
}

// A model file's window is waited for this long before the window goes on
// without it, and a read waiting longer than modelWaitNote is said in the window.
var (
	modelReadWait = 250 * time.Millisecond
	modelWaitNote = 3 * time.Second
)

// modelMaxLocked is the longest window a model file says it takes (a GGUF's
// <arch>.context_length), remembered by path and size; 0 while it isn't known.
// The file is read on a goroutine of its own, waited for a quarter of a second
// at most, since this runs with m.mu held: macOS holds the open() of a file on
// an external drive until the person answers its prompt to let Chimera read
// that drive (after every rebuild: an ad-hoc signed app is a new app to it),
// and on Nov 11 the whole window waited with it.
func (m *EngineManager) modelMaxLocked(path string) int {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	key := fmt.Sprintf("%s|%d", path, st.Size())
	if v, ok := m.modelMax[key]; ok {
		return v
	}
	if _, busy := m.reading[key]; busy {
		return 0
	}
	m.reading[key] = time.Now()
	got := make(chan int, 1)
	go func() {
		v := ggufContextLength(path)
		got <- v
		m.mu.Lock()
		m.modelMax[key] = v
		delete(m.reading, key)
		m.mu.Unlock()
		if m.app != nil {
			m.app.notify()
		}
	}()
	select {
	case v := <-got:
		m.modelMax[key] = v
		return v
	case <-time.After(modelReadWait):
		return 0
	}
}

// waitingLocked says so when reading a model file has been waiting a while.
func (m *EngineManager) waitingLocked(path string) string {
	for key, since := range m.reading {
		if strings.HasPrefix(key, path+"|") && time.Since(since) > modelWaitNote {
			return "Waiting to read its model's file on " + volumeLabel(path) + ": if macOS asks whether Chimera may access it, click Allow."
		}
	}
	return ""
}

// WaitingFor is waitingLocked for a caller without the lock.
func (m *EngineManager) WaitingFor(path string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.waitingLocked(path)
}

// ggufContextLength reads a GGUF file's header for its context_length (0 if it
// isn't a GGUF or doesn't say). It reads only the metadata at the start.
func ggufContextLength(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	var head struct {
		Magic   [4]byte
		Version uint32
		Tensors uint64
		KVs     uint64
	}
	if binary.Read(r, binary.LittleEndian, &head) != nil || string(head.Magic[:]) != "GGUF" || head.Version < 2 || head.KVs > 1<<20 {
		return 0
	}
	str := func() (string, bool) {
		var n uint64
		if binary.Read(r, binary.LittleEndian, &n) != nil || n > 1<<24 {
			return "", false
		}
		b := make([]byte, n)
		if _, err := io.ReadFull(r, b); err != nil {
			return "", false
		}
		return string(b), true
	}
	size := map[uint32]int{0: 1, 1: 1, 2: 2, 3: 2, 4: 4, 5: 4, 6: 4, 7: 1, 10: 8, 11: 8, 12: 8}
	var skip func(t uint32) (uint64, bool)
	skip = func(t uint32) (uint64, bool) { // returns an integer value when there is one
		switch t {
		case 8:
			_, ok := str()
			return 0, ok
		case 9:
			var et uint32
			var n uint64
			if binary.Read(r, binary.LittleEndian, &et) != nil || binary.Read(r, binary.LittleEndian, &n) != nil || n > 1<<28 {
				return 0, false
			}
			for i := uint64(0); i < n; i++ {
				if _, ok := skip(et); !ok {
					return 0, false
				}
			}
			return 0, true
		}
		w, ok := size[t]
		if !ok {
			return 0, false
		}
		b := make([]byte, 8)
		if _, err := io.ReadFull(r, b[:w]); err != nil {
			return 0, false
		}
		return binary.LittleEndian.Uint64(b), true
	}
	for i := uint64(0); i < head.KVs; i++ {
		k, ok := str()
		if !ok {
			return 0
		}
		var t uint32
		if binary.Read(r, binary.LittleEndian, &t) != nil {
			return 0
		}
		v, ok := skip(t)
		if !ok {
			return 0
		}
		if strings.HasSuffix(k, ".context_length") && (t == 4 || t == 5 || t == 10 || t == 11) {
			return int(v)
		}
	}
	return 0
}

// TextBudget is how much of attached files' text (in characters) goes with a
// message to this engine: about a quarter of its window, so the chat and the
// answer keep the rest.
func (m *EngineManager) TextBudget(id string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.getLocked(id); ok {
		return e.spec.context() * 3 / 4
	}
	return 24000
}

// Running says whether the engine's server is up or on its way (it holds its memory then).
func (m *EngineManager) Running(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.getLocked(id)
	return ok && (e.status == "ready" || e.status == "starting" || e.status == "stopping")
}

// Spec is an engine's settings as they are now.
func (m *EngineManager) Spec(id string) (EngineSpec, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.getLocked(id); ok {
		return e.spec, true
	}
	return EngineSpec{}, false
}

func (m *EngineManager) Name(id string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e, ok := m.getLocked(id); ok {
		return e.spec.Name
	}
	return id
}

// Start makes sure the engine's server is up, starting it if it isn't.
// status is told what's happening while it waits.
func (m *EngineManager) Start(ctx context.Context, id string, status func(string)) error {
	for {
		m.mu.Lock()
		e, ok := m.getLocked(id)
		if !ok {
			m.mu.Unlock()
			return fmt.Errorf("there's no engine called %s here (see engines.json)", id)
		}
		switch e.status {
		case "ready":
			m.mu.Unlock()
			return nil
		case "starting", "stopping":
			wait := e.starting
			m.mu.Unlock()
			if status != nil {
				status("Waiting for " + e.spec.Name + " to start…")
			}
			if wait == nil {
				time.Sleep(500 * time.Millisecond)
				continue
			}
			select {
			case <-wait:
			case <-ctx.Done():
				return ctx.Err()
			}
			continue
		}
		e.status, e.err = "starting", ""
		e.starting = make(chan struct{})
		spec := e.spec
		m.mu.Unlock()
		m.app.notify()

		err := m.launch(ctx, e, spec, status)
		m.mu.Lock()
		if err != nil {
			e.status, e.err = "error", err.Error()
		}
		close(e.starting)
		e.starting = nil
		m.mu.Unlock()
		m.app.notify()
		return err
	}
}

func (m *EngineManager) health(ctx context.Context, port int) bool {
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(cctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/health", port), nil)
	res, err := m.client.Do(req)
	if err != nil {
		return false
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	res.Body.Close()
	return res.StatusCode == 200
}

func portBusy(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func (m *EngineManager) launch(ctx context.Context, e *engine, spec EngineSpec, status func(string)) error {
	say := func(s string) {
		if status != nil {
			status(s)
		}
	}
	if portBusy(spec.Port) {
		// Something already answers there: use it if it's a healthy server, but it isn't ours to stop.
		if m.health(ctx, spec.Port) {
			m.mu.Lock()
			e.status, e.external, e.readyAt, e.readyIn, e.lastUsed = "ready", true, time.Now(), 0, time.Now()
			e.modelPath = ""
			m.mu.Unlock()
			log.Printf("engines: %s was already running on port %d; using it", spec.ID, spec.Port)
			return nil
		}
		return fmt.Errorf("port %d is in use by another program, so %s can't start", spec.Port, spec.Name)
	}
	model, want := spec.modelPath()
	if model == "" && want != "" {
		return fmt.Errorf("can't find the model at %s (is the drive plugged in?)", want)
	}
	argv := spec.argv(model)
	if _, err := exec.LookPath(argv[0]); err != nil {
		return fmt.Errorf("can't find %s", argv[0])
	}
	if spec.FreeOllama {
		say("Making room: unloading Ollama's idle models…")
		m.app.unloadIdleOllama(ctx)
	}
	where := "this computer"
	if model != "" {
		where = filepath.Dir(model)
		if strings.HasPrefix(model, "/Volumes/") {
			where = strings.SplitN(strings.TrimPrefix(model, "/Volumes/"), "/", 2)[0]
		}
	}
	say(fmt.Sprintf("Starting %s from %s…", spec.Name, where))
	_ = os.MkdirAll(m.logs, 0o755)
	logf, err := os.Create(filepath.Join(m.logs, spec.ID+".log"))
	if err != nil {
		return err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = spec.Dir
	cmd.Env = engineEnv()
	cmd.Stdout, cmd.Stderr = logf, logf
	newProcessGroup(cmd)
	hideWindow(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		logf.Close()
		return fmt.Errorf("couldn't start %s: %v", spec.Name, err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		logf.Close()
		close(exited)
		m.mu.Lock()
		if e.cmd == cmd {
			if e.status != "stopping" && e.status != "stopped" {
				e.status = "error"
				e.err = spec.Name + " stopped by itself: " + lastLogLine(filepath.Join(m.logs, spec.ID+".log"))
				for _, c := range e.cancels {
					c()
				}
			} else {
				e.status = "stopped"
			}
			e.cmd, e.ctx = nil, 0
			if e.watch != nil && e.watch.Process != nil {
				_ = e.watch.Process.Kill()
			}
			e.watch, e.watchPipe = nil, nil
		}
		m.mu.Unlock()
		m.app.notify()
	}()
	watch, pipe := startWatchdog(cmd.Process.Pid)
	m.mu.Lock()
	e.cmd, e.exited, e.watch, e.watchPipe, e.external, e.modelPath, e.ctx = cmd, exited, watch, pipe, false, model, spec.context()
	m.mu.Unlock()
	log.Printf("engines: started %s (pid %d): %s", spec.ID, cmd.Process.Pid, strings.Join(argv, " "))

	deadline := time.Now().Add(spec.startTimeout())
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		if m.health(ctx, spec.Port) {
			m.mu.Lock()
			e.status, e.readyAt, e.readyIn, e.lastUsed = "ready", time.Now(), time.Since(started), time.Now()
			m.mu.Unlock()
			log.Printf("engines: %s is ready after %.0f s", spec.ID, time.Since(started).Seconds())
			return nil
		}
		select {
		case <-exited:
			return fmt.Errorf("%s didn't start: %s", spec.Name, lastLogLine(filepath.Join(m.logs, spec.ID+".log")))
		case <-ctx.Done():
			m.Stop(spec.ID)
			return ctx.Err()
		case <-tick.C:
		}
		if time.Now().After(deadline) {
			m.Stop(spec.ID)
			return fmt.Errorf("%s wasn't ready after %s", spec.Name, spec.startTimeout())
		}
		line := fmt.Sprintf("Starting %s from %s… (%d s)", spec.Name, where, int(time.Since(started).Seconds()))
		if w := m.WaitingFor(model); w != "" {
			line += " " + w
		}
		say(line)
	}
}

// engineEnv is a plain environment for an engine: some servers refuse to start
// when they see variables they don't know (InferSSD refuses CONTEXT, MODEL and others).
func engineEnv() []string {
	var env []string
	for _, k := range []string{"HOME", "USER", "LOGNAME", "PATH", "SHELL", "TMPDIR", "LANG", "LC_ALL", "SYSTEMROOT", "SystemRoot", "WINDIR", "COMSPEC", "USERPROFILE", "APPDATA", "LOCALAPPDATA"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func lastLogLine(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "no log"
	}
	if len(b) > 16<<10 {
		b = b[len(b)-16<<10:]
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if len(l) > 300 {
				l = l[:300] + "…"
			}
			return l
		}
	}
	return "its log is empty"
}

// Stop stops the engine's server if Chimera started it, and ends any reply it's writing.
func (m *EngineManager) Stop(id string) { m.stopExcept(id, -1) }

// stopExcept stops the server and ends every reply but request keep (a reply
// that is restarting it with another window).
func (m *EngineManager) stopExcept(id string, keep int) {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	if !ok {
		m.mu.Unlock()
		return
	}
	for n, c := range e.cancels {
		if n != keep {
			c()
		}
	}
	if e.external {
		e.status, e.external = "stopped", false // just forget it: it isn't ours
		m.mu.Unlock()
		m.app.notify()
		return
	}
	cmd, exited, watch := e.cmd, e.exited, e.watch
	if cmd == nil {
		if e.status != "starting" {
			e.status = "stopped"
		}
		m.mu.Unlock()
		m.app.notify()
		return
	}
	e.status = "stopping"
	m.mu.Unlock()
	m.app.notify()
	if watch != nil && watch.Process != nil {
		_ = watch.Process.Kill() // so it can't later signal a group whose number was reused
	}
	_ = interruptGroup(cmd) // a server shuts down cleanly on Ctrl-C
	select {
	case <-exited:
	case <-time.After(20 * time.Second):
		killGroup(cmd)
		<-exited
	}
	log.Printf("engines: stopped %s", id)
}

// StopAll stops every engine Chimera started, at once (when Chimera quits).
func (m *EngineManager) StopAll() {
	m.mu.Lock()
	var ids []string
	for id, e := range m.engines {
		if e.cmd != nil {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) { defer wg.Done(); m.Stop(id) }(id)
	}
	wg.Wait()
}

// idleLoop stops servers nobody has used for a while: they hold a lot of memory.
func (m *EngineManager) idleLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-m.app.quit:
			return
		case <-t.C:
		}
		m.mu.Lock()
		var stop []string
		for id, e := range m.engines {
			if e.cmd != nil && e.status == "ready" && e.busy == 0 && time.Since(e.lastUsed) > e.spec.idle() {
				stop = append(stop, id)
			}
		}
		m.mu.Unlock()
		for _, id := range stop {
			log.Printf("engines: %s has been idle a while; stopping it to free memory", id)
			m.Stop(id)
		}
	}
}

// engineChunk is one streamed event of the OpenAI chat API.
type engineChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Function struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Timings *struct {
		PromptN            int     `json:"prompt_n"`
		PromptPerSecond    float64 `json:"prompt_per_second"`
		PredictedN         int     `json:"predicted_n"`
		PredictedPerSecond float64 `json:"predicted_per_second"`
	} `json:"timings"`
	Error any `json:"error"`
}

// engineRun is what a reply is asked with besides the chat.
type engineRun struct {
	Thinking string
	Folder   string // the chat's folder, which the engine's tools read ("" when it has none)
	// From the chat (chat_notes.go): Chimera's note exactly as this chat sends it, and
	// no tools for a chat that started without them. A nil Note is the note a new
	// chat would get, with the engine's tools as engines.json says (Run, tests).
	Note    *string
	NoTools bool
	// ToolSet is the chat's tool set (engine_tools.go). 0: the one its Note describes
	// (each set's note names its tools), or the newest for a nil Note.
	ToolSet int
	Offline bool // this computer only: ask_computer asks nobody (chatReq.Offline)
	// MakeFolder makes the chat a folder and keeps it with the chat, for write_file in
	// a chat that has none (nil: write_file refuses there, as before Nov 29).
	MakeFolder func() (string, error)
	// Wrote is what the model's earlier replies left in the folder with write_file
	// and edit_file: lower-cased path to the SHA-256 the file had then (ToolCall.Sum).
	Wrote map[string]string
}

// toolSetOfNote is the tool set a chat's note was made for: each set's note says how
// many tools it has, in words fixed with the set (modelNoteFor). A note that names
// none (no_note, or one without tools) goes with the newest.
func toolSetOfNote(note string) int {
	switch {
	case strings.Contains(note, toolsSentenceEdit):
		return toolSetEdit
	case strings.Contains(note, toolsSentenceSkills):
		return toolSetSkills
	case strings.Contains(note, toolsSentenceMake):
		return toolSetMake
	case strings.Contains(note, toolsSentenceRead):
		return toolSetRead
	}
	return toolSetVersion
}

// Run writes one reply with the engine, starting its server first if needed.
// It returns the final event (done, error or cancelled).
func (m *EngineManager) Run(ctx context.Context, id string, msgs []ChatMessage, thinking string, emit func(genEvent)) genEvent {
	return m.RunWith(ctx, id, msgs, engineRun{Thinking: thinking}, emit)
}

// RunWith is Run with the chat's folder, for the engine's tools. With tools the reply
// goes in rounds: the model thinks and asks for tools, Chimera runs them (engine_tools.go)
// and asks again with what they gave back, until it answers.
func (m *EngineManager) RunWith(ctx context.Context, id string, msgs []ChatMessage, run engineRun, emit func(genEvent)) genEvent {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	if !ok {
		m.mu.Unlock()
		return genEvent{Type: "error", Error: "There's no engine called " + id + " on this computer any more."}
	}
	spec := e.spec
	e.busy++
	e.lastUsed = time.Now()
	n := e.nextReq
	e.nextReq++
	rctx, cancel := context.WithCancel(ctx)
	e.cancels[n] = cancel
	turn := e.turn
	m.mu.Unlock()
	m.app.notify()
	defer func() {
		cancel()
		m.mu.Lock()
		e.busy--
		e.lastUsed = time.Now()
		delete(e.cancels, n)
		m.mu.Unlock()
		m.app.notify()
	}()

	cfg := m.app.config()
	emit(genEvent{Type: "assigned", Device: cfg.DeviceID, DeviceName: cfg.DeviceName, Owner: cfg.Owner, Model: spec.Name, Local: true})
	status := func(s string) { emit(genEvent{Type: "status", Reason: s}) }

	// One reply at a time: the server works on one prompt at once.
	select {
	case turn <- struct{}{}:
	default:
		status("Waiting for " + spec.Name + " to finish another reply…")
		select {
		case turn <- struct{}{}:
		case <-rctx.Done():
			return genEvent{Type: "cancelled", Local: true}
		}
	}
	defer func() { <-turn }()

	m.mu.Lock()
	was := 0
	if e.cmd != nil && !e.external && e.status == "ready" && e.ctx != 0 && e.ctx != spec.context() {
		was = e.ctx
	}
	m.mu.Unlock()
	if was != 0 {
		status(fmt.Sprintf("Restarting %s with a %s-token window (it had %s)…", spec.Name, fmtK(spec.context()), fmtK(was)))
		m.stopExcept(id, n)
	}
	if err := m.Start(rctx, id, status); err != nil {
		if rctx.Err() != nil {
			return genEvent{Type: "cancelled", Local: true}
		}
		return genEvent{Type: "error", Error: err.Error()}
	}
	// Chimera's note to the model goes before the chat, and how much room this reply
	// has at the end of the newest message. With tools, that line is kept with the
	// message, so later turns send it as it was (the template keeps every reply's
	// thinking and tool rounds then, and the server can keep what it read of them).
	tools := spec.toolsOn() && !run.NoTools
	note := spec.modelNote()
	if run.Note != nil {
		note = *run.Note
	}
	set := run.ToolSet
	if set == 0 {
		set = toolSetVersion
		if run.Note != nil {
			set = toolSetOfNote(note)
		}
	}
	prompt := engineTokens(msgs, tools, spec.thinkingOn(run.Thinking))
	if note != "" {
		prompt += estimateTokens(note) + roomLineTokens
	}
	if tools {
		prompt += toolDefTokensFor(set)
	}
	room := spec.context() - prompt - 512
	if room < 1024 {
		return genEvent{Type: "error", Error: fmt.Sprintf("This chat is too long for %s's %s-token window. Raise Context under the message box, or start a new chat.", spec.Name, fmtK(spec.context()))}
	}
	budget := spec.maxTokens() // for the whole reply, every round of it
	if budget > room {
		budget = room
	}
	send := msgs
	if note != "" {
		line := roomLine(prompt, spec.context(), budget)
		send = withModelNote(msgs, note, line)
		if tools {
			emit(genEvent{Type: "room", Reason: line})
		}
	}
	base := engineMessages(send, tools)
	var ts *toolSet
	if tools {
		ts = &toolSet{app: m.app, engine: spec.Name, folder: run.Folder, set: set, status: status, offline: run.Offline, makeFolder: run.MakeFolder,
			wrote: make(map[string]string, len(run.Wrote))}
		for k, v := range run.Wrote {
			ts.wrote[k] = v
		}
		defer ts.finish()
	}
	status(fmt.Sprintf("Reading your message (about %s tokens)…", fmtNum(prompt)))
	var (
		final    = genEvent{Type: "done", Free: true, Local: true}
		extra    []map[string]any // the rounds so far, as messages after the chat
		written  int              // tokens written in this reply so far
		sentEst  = prompt         // what's been sent, as Chimera counts it
		predN    int
		predSecs float64
	)
	finish := func(part enginePart) genEvent {
		final.Tokens = written
		if predSecs > 0 {
			final.TokPerSec = round2(float64(predN) / predSecs)
		}
		final.ThinkSecs = part.thinkSecs
		if part.finish == "length" {
			final.DoneReason = "length"
		}
		if rctx.Err() != nil {
			final.Type = "cancelled"
		}
		return final
	}
	maxTok := budget
	for round := 0; ; round++ {
		body := map[string]any{"messages": append(append([]map[string]any(nil), base...), extra...), "stream": true, "max_tokens": maxTok,
			"stream_options": map[string]any{"include_usage": true}}
		if spec.ModelName != "" {
			body["model"] = spec.ModelName
		}
		if tools {
			body["tools"] = toolDefsFor(set)
		}
		spec.thinkingFields(run.Thinking, body)
		part, failed := m.ask(rctx, e, spec, body, tools, status, emit)
		if failed != nil {
			return *failed
		}
		if part.completion > 0 {
			written += part.completion
		} else {
			written += len(part.thinking+part.content) / 3
		}
		if part.predN > 0 && part.tokPerSec > 0 {
			predN += part.predN
			predSecs += float64(part.predN) / part.tokPerSec
		}
		if part.prompt > 0 {
			final.PromptTokens = part.prompt
		}
		if round == 0 {
			final.WaitSecs = part.waitSecs
		}
		if len(part.calls) == 0 || !tools || rctx.Err() != nil {
			return finish(part)
		}
		// A round of tool calls: run them, then ask again with what they gave back.
		rec := ToolRound{Thinking: part.thinking, Text: part.content, ThinkSecs: part.thinkSecs}
		for _, c := range part.calls {
			vision := ""
			if c.name == "look_at" {
				if vm, ok := m.app.describeModel(); ok {
					vision = vm.Name
				}
			}
			status(toolStatus(c.name, c.args, vision))
			t0 := time.Now()
			ts.lastFile, ts.lastSum = "", ""
			result, shown, bad := ts.run(rctx, c.name, c.args)
			if rctx.Err() != nil {
				break // Stop: the calls that finished are kept with the round
			}
			rec.Calls = append(rec.Calls, ToolCall{ID: c.id, Name: c.name, Args: c.args, Result: result, Error: bad, Shown: shown, Secs: round1(time.Since(t0).Seconds()),
				File: ts.lastFile, Sum: ts.lastSum})
		}
		if len(rec.Calls) > 0 || rec.Thinking != "" || rec.Text != "" {
			emit(genEvent{Type: "round", Round: &rec})
		}
		if rctx.Err() != nil {
			return finish(enginePart{})
		}
		extra = append(extra, roundMessages(rec)...)
		// What the window holds now: what the server read and wrote, and what the
		// calls gave back.
		sentEst += roundTokens(rec)
		used := sentEst
		if part.prompt > 0 {
			used = part.prompt + max(part.completion, 0)
			for _, c := range rec.Calls {
				used += estimateTokens(c.Result) + 16
			}
		}
		maxTok = min(budget-written, spec.context()-used-512)
		if maxTok < 1024 {
			emit(genEvent{Type: "note", Reason: fmt.Sprintf("%s ran out of room before it answered: its tool calls filled the room this reply had. Raise Context under the message box, or ask it to go on.", spec.Name)})
			return finish(enginePart{finish: "length"}) // its thinking went with the round
		}
		status("Reading what the tools gave back…")
	}
}

// enginePart is what one request to an engine's server gave back.
type enginePart struct {
	thinking, content   string
	calls               []engineCall
	finish              string
	prompt, completion  int
	predN               int
	tokPerSec           float64
	waitSecs, thinkSecs float64
}

type engineCall struct {
	id, name string
	args     json.RawMessage
}

// ask sends one request to the engine's server and streams its reply: thinking and
// words go out as they come, tool calls are gathered. failed is the reply's last
// event when the request didn't finish (an error, or Stop before it answered).
func (m *EngineManager) ask(ctx context.Context, e *engine, spec EngineSpec, body map[string]any, tools bool, status func(string), emit func(genEvent)) (enginePart, *genEvent) {
	var part enginePart
	b, _ := json.Marshal(body)
	req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("http://127.0.0.1:%d/v1/chat/completions", spec.Port), bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	start := time.Now()
	res, err := m.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return part, &genEvent{Type: "cancelled", Local: true}
		}
		return part, &genEvent{Type: "error", Error: fmt.Sprintf("%s didn't answer: %v", spec.Name, err)}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		hint := ""
		if tools && res.StatusCode >= 400 && res.StatusCode < 500 {
			hint = ` (If its server can't take tools, "tools": false in engines.json turns them off.)`
		}
		return part, &genEvent{Type: "error", Error: fmt.Sprintf("%s said %d: %s%s", spec.Name, res.StatusCode, strings.TrimSpace(string(msg)), hint)}
	}
	type pending struct {
		id, name string
		args     strings.Builder
	}
	var (
		firstAt, thinkEnd  time.Time
		gotContent, gotAny bool
		sawDone            bool
		thinkText          strings.Builder
		answerText         strings.Builder
		calls              = map[int]*pending{}
		order              []int
	)
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(line[5:])
		if bytes.Equal(data, []byte("[DONE]")) {
			sawDone = true
			break
		}
		var ch engineChunk
		if json.Unmarshal(data, &ch) != nil {
			continue
		}
		if ch.Error != nil {
			return part, &genEvent{Type: "error", Error: fmt.Sprintf("%s: %v", spec.Name, ch.Error)}
		}
		if ch.Usage != nil {
			part.prompt, part.completion = ch.Usage.PromptTokens, ch.Usage.CompletionTokens
		}
		if ch.Timings != nil {
			if ch.Timings.PredictedPerSecond > 0 {
				part.tokPerSec = ch.Timings.PredictedPerSecond
			}
			if ch.Timings.PredictedN > 0 {
				part.predN = ch.Timings.PredictedN
			}
		}
		for _, c := range ch.Choices {
			if c.FinishReason != nil && *c.FinishReason != "" {
				part.finish = *c.FinishReason
			}
			for _, tc := range c.Delta.ToolCalls {
				p := calls[tc.Index]
				if p == nil {
					p = &pending{}
					calls[tc.Index] = p
					order = append(order, tc.Index)
				}
				if tc.ID != "" && p.id == "" {
					p.id = tc.ID
				}
				if tc.Function.Name != "" && p.name == "" {
					p.name = tc.Function.Name
					status("Asking for " + p.name + "…")
				}
				p.args.WriteString(argsText(tc.Function.Arguments))
				if !gotAny {
					gotAny, firstAt = true, time.Now()
				}
				if thinkEnd.IsZero() {
					thinkEnd = time.Now()
				}
			}
			t := c.Delta.ReasoningContent
			if t == "" {
				t = c.Delta.Reasoning
			}
			if t == "" && c.Delta.Content == "" {
				continue
			}
			if !gotAny {
				gotAny, firstAt = true, time.Now()
				if t != "" {
					status("Thinking…")
				} else {
					status("Writing…")
				}
			}
			if c.Delta.Content != "" && !gotContent {
				gotContent = true
				if thinkEnd.IsZero() {
					thinkEnd = time.Now()
				}
			}
			thinkText.WriteString(t)
			answerText.WriteString(c.Delta.Content)
			emit(genEvent{Type: "delta", Content: c.Delta.Content, Thinking: t})
		}
	}
	if ctx.Err() == nil && (sc.Err() != nil || (!sawDone && part.finish == "")) {
		// The server went away mid-reply: say so plainly, with its last words if it died.
		why := "the connection broke"
		time.Sleep(300 * time.Millisecond) // let the exit be noticed
		m.mu.Lock()
		if e.status == "error" && e.err != "" {
			why = e.err
		}
		m.mu.Unlock()
		return part, &genEvent{Type: "error", Error: fmt.Sprintf("%s stopped in the middle of its reply (%s). What it wrote is kept above.", spec.Name, strings.TrimSuffix(why, "."))}
	}
	part.thinking, part.content = thinkText.String(), answerText.String()
	if part.completion == 0 && part.predN > 0 {
		part.completion = part.predN
	}
	// Some servers send the whole thinking again as the answer when they're cut off mid-thought.
	if part.finish == "length" && part.content != "" && part.content == part.thinking {
		emit(genEvent{Type: "replay", Content: "", Thinking: part.thinking})
		part.content = ""
	}
	if !firstAt.IsZero() {
		end := time.Now()
		if !thinkEnd.IsZero() {
			end = thinkEnd
		}
		if part.thinking != "" {
			part.thinkSecs = round1(end.Sub(firstAt).Seconds())
		}
		part.waitSecs = round1(firstAt.Sub(start).Seconds())
	}
	if ctx.Err() != nil {
		return part, nil // Stop: what it wrote is kept
	}
	for i, k := range order {
		p := calls[k]
		if p.name == "" {
			continue
		}
		id := p.id
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1_000_000, i)
		}
		part.calls = append(part.calls, engineCall{id: id, name: p.name, args: callArgs(p.args.String())})
	}
	return part, nil
}

// argsText is a streamed piece of a call's arguments: a string, as the OpenAI API
// sends them, or an object some servers send whole.
func argsText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// callArgs is a call's arguments as JSON to keep: an object as the model wrote it,
// {} for none, or what it wrote as a string when that isn't JSON.
func callArgs(s string) json.RawMessage {
	s = strings.TrimSpace(s)
	if s == "" {
		return json.RawMessage("{}")
	}
	var buf bytes.Buffer
	if json.Compact(&buf, []byte(s)) == nil {
		return json.RawMessage(buf.Bytes())
	}
	b, _ := json.Marshal(s)
	return json.RawMessage(b)
}

// engineMessages is the chat as the server gets it. Without tools, each message's
// words, as before tools; with them also each reply's thinking and its tool rounds
// (the model's template keeps all of those when there are tools), and each earlier
// message of yours with the line on the room left it was first sent with.
func engineMessages(msgs []ChatMessage, tools bool) []map[string]any {
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		if !tools {
			if m.Role == "assistant" && m.Content == "" {
				continue // a reply that only used tools (they were on then): as buildHistory leaves it out
			}
			out = append(out, map[string]any{"role": m.Role, "content": m.Content})
			continue
		}
		switch m.Role {
		case "assistant":
			for _, r := range m.toolRounds() {
				out = append(out, roundMessages(r)...)
			}
			if m.Content != "" || m.Thinking != "" || len(m.toolRounds()) == 0 {
				out = append(out, map[string]any{"role": "assistant", "content": m.Content, "reasoning_content": m.Thinking})
			}
		case "user":
			c := m.Content
			if line := m.roomLine(); line != "" {
				c += "\n\n" + line
			}
			out = append(out, map[string]any{"role": "user", "content": c})
		default:
			out = append(out, map[string]any{"role": m.Role, "content": m.Content})
		}
	}
	return out
}

// roundMessages is a tool round as messages: the model's turn with its calls, then
// what each call gave back.
func roundMessages(r ToolRound) []map[string]any {
	calls := make([]map[string]any, 0, len(r.Calls))
	for _, c := range r.Calls {
		args := "{}"
		var buf bytes.Buffer
		if json.Compact(&buf, c.Args) == nil && buf.Len() > 0 {
			args = buf.String() // as it came: the chat's file keeps it indented
		}
		calls = append(calls, map[string]any{"id": c.ID, "type": "function", "function": map[string]any{"name": c.Name, "arguments": args}})
	}
	out := []map[string]any{{"role": "assistant", "content": r.Text, "reasoning_content": r.Thinking, "tool_calls": calls}}
	for _, c := range r.Calls {
		out = append(out, map[string]any{"role": "tool", "tool_call_id": c.ID, "content": c.Result})
	}
	return out
}

// engineTokens is about how many tokens the chat is as engineMessages sends it.
// Earlier replies' thinking only counts when this reply thinks: with thinking off
// the template leaves it out.
func engineTokens(msgs []ChatMessage, tools, thinking bool) int {
	n := 0
	for _, m := range msgs {
		n += estimateTokens(m.Content)
		if !tools {
			continue
		}
		if m.Thinking != "" && thinking {
			n += estimateTokens(m.Thinking) - 64
		}
		if m.roomLine() != "" {
			n += roomLineTokens
		}
		for _, r := range m.toolRounds() {
			n += roundTokens(r)
		}
	}
	return n
}

// roundTokens is about how many tokens a tool round adds.
func roundTokens(r ToolRound) int {
	n := estimateTokens(r.Thinking + r.Text)
	for _, c := range r.Calls {
		n += estimateTokens(c.Name+string(c.Args)) + estimateTokens(c.Result)
	}
	return n
}

// modelNote is what Chimera tells an engine's model before the chat, as a system
// message: which model it is and where it runs, its window, that it has no tools,
// how attached files reach it and how to hand over files. Without it DeepSeek
// guessed all of that (it took itself for ChatGPT, made up a budget, guessed a 16K
// to 32K answer limit and stopped a game after 5 of its 14 files). It reads the
// same on every turn of a chat, so the server can keep what it has read of the
// chat instead of reading it all again; the room this reply has goes after the
// newest message instead (roomLine). Empty for an engine with no_note.
//
// modelNote is what a new chat gets, with no notes of the person's (chat_notes.go
// adds those, and keeps the note with the chat): version 2, with the newest tool set.
func (s EngineSpec) modelNote() string { return s.modelNoteWith(s.newChatTools(), nil, "") }

// newChatTools is the tool set a new chat with this engine gets (0: none).
func (s EngineSpec) newChatTools() int {
	if s.toolsOn() {
		return toolSetVersion
	}
	return 0
}

// legacyNote is the note a chat from before notes and tools gets (Session.Start is
// nil): word for word what Chimera 0.9 and the Nov 11 build always sent it, without
// tools, so its server can keep what it has read. Don't change it.
func (s EngineSpec) legacyNote() string {
	if s.NoNote {
		return ""
	}
	window := "Your context window is " + fmtNum(s.context()) + " tokens. The chat so far, your thinking and your answer all have to fit in it, " +
		"and a reply that runs out of room is cut off where it is (the person can then ask you to go on). "
	lines := []string{"You are " + s.Name + ", running on this person's own computer through Chimera, an app on it, not on a cloud service.",
		window + "The person's newest message ends with a line from Chimera in square brackets saying how much room this reply has.",
		"You have no tools: you can't open or read files, look at pictures, run code or go online. You get only the text of this chat.",
		"Files the person attaches are copied into this chat's folder. A note after their message lists each one by its path in that folder, " +
			"with what Chimera could read from it (sizes, parts, animations and the like): that note is all you get of them. " +
			"A page or program you write can load them by those paths when it runs.",
		"Your reply is shown as Markdown. An HTML page (or an SVG) in a code block can be shown in the chat, served from the chat's folder.",
		"Nothing you write is saved as a file by itself. To hand over files, put each one in its own fenced code block, with its path in the chat's folder " +
			"in backticks alone on the line just above it (like `src/main.js`): Chimera offers to save them all into the folder."}
	return strings.Join(lines, "\n\n")
}

// modelNoteV2 is the version 2 note with set 1's tools (or none): as chats from Nov 27
// to the second set have it. modelNoteFor makes every version 2 note.
func (s EngineSpec) modelNoteV2(tools bool, notes string) string {
	if tools {
		return s.modelNoteFor(toolSetRead, notes)
	}
	return s.modelNoteFor(0, notes)
}

// The sentence each tool set's note starts its tools with: fixed with the set, and how
// a chat's note says which set it has (toolSetOfNote).
const (
	toolsSentenceRead   = "You have four tools, all for this chat's folder"
	toolsSentenceMake   = "You have eight tools"
	toolsSentenceSkills = "You have nine tools"
	toolsSentenceEdit   = "You have ten tools"
)

// modelNoteWith is modelNoteFor with the skills a new chat starts with (tool sets 3
// and 4 list them: skills.go's IndexLines).
func (s EngineSpec) modelNoteWith(set int, skills []string, notes string) string {
	switch set {
	case toolSetEdit:
		return s.modelNoteSkillsFor(toolSetEdit, skills, notes)
	case toolSetSkills:
		return s.modelNoteSkills(skills, notes)
	}
	return s.modelNoteFor(set, notes)
}

// skillsParagraph is how set 3's note lists Chimera's skills, after its own text.
func skillsParagraph(skills []string) string {
	if len(skills) == 0 {
		return "Chimera's skills, tested starting points for kinds of work that read_skill reads, are all switched off now, so it finds none."
	}
	return "Chimera's skills are tested starting points for kinds of work: notes, and templates that were run in a browser and work as they are. " +
		"When a request matches one, read it with read_skill before you start (its SKILL.md, then its template), build from the template rather than from nothing, " +
		"and say which skill you used. The skills:\n" + strings.Join(skills, "\n")
}

// modelNoteSkills is tool set 3's note: set 2's words with read_skill, and the list of
// skills the chat starts with after Chimera's own text, before the person's notes.
// Fixed from its first release, like the others.
func (s EngineSpec) modelNoteSkills(skills []string, notes string) string {
	return s.modelNoteSkillsFor(toolSetSkills, skills, notes)
}

// modelNoteSkillsFor is the note of tool set 3 (modelNoteSkills, word for word as it
// first went out) or 4, which counts ten tools and says what edit_file does after
// write_file. Fixed from their first releases.
func (s EngineSpec) modelNoteSkillsFor(set int, skills []string, notes string) string {
	if s.NoNote {
		return ""
	}
	count, edit := toolsSentenceSkills, ""
	if set == toolSetEdit {
		count = toolsSentenceEdit
		edit = "edit_file changes part of a file there, swapping an exact stretch of its text for new text, so a fix doesn't mean writing the whole file again. " +
			"A file you wrote in this chat, unchanged since, can be written over without mode replace. "
	}
	room := "The person's newest message ends with a line from Chimera in square brackets saying how big your context window is, how much of it this chat takes " +
		"and how much room this reply has: the chat so far, your thinking and your answer all have to fit. A reply that runs out of room is cut off where it is " +
		"(the person can then ask you to go on)."
	lines := []string{"You are " + s.Name + ", running on this person's own computer through Chimera, an app on it, not on a cloud service.",
		room + " Earlier messages may still end with the line they were first sent with.",
		count + ": list_files lists what's in this chat's folder, read_file reads a text file there (code, pages, Markdown, CSV, JSON, .obj, .mtl and the like), " +
			"search_files finds the lines that hold some text, and look_at has a vision model on this computer look at a picture there and answer your question about it, since you can't see pictures yourself. " +
			"write_file creates or changes a file in the folder; Chimera keeps the version it replaces, so the person can get it back. " + edit +
			"run_script runs a Python script from the folder in a sandbox on this computer (in Blender when it imports bpy), in a copy of the folder with no internet: " +
			"it reads the folder's files, its writes stay in the copy, and the pictures, models and text files it makes come back in the folder's runs/ folder. " +
			"check_page opens a page from the folder in a hidden Chrome, as the chat shows pages, and tells you its errors, what didn't load and what it looks like. " +
			"ask_computer hands a job in words to a model on another of the person's computers and gives you its answer. " +
			"read_skill reads one of Chimera's skills, listed below. " +
			"Use them whenever an answer depends on what's in the folder, rather than guessing, and check what you make before you say it works: run a script you wrote, open a page you wrote. " +
			"What they give back takes room in your window, so ask for what you need.",
		"Files the person attaches are copied into this chat's folder. A note after their message lists each one by its path in that folder, " +
			"with what Chimera could read from it (sizes, parts, animations and the like); your tools can read them, and the rest of the folder. " +
			"A page or program you write can load them by those paths when it runs.",
		"Your reply is shown as Markdown. An HTML page (or an SVG) in a code block can be shown in the chat, served from the chat's folder.",
		"A file you write with write_file is in the folder at once, where the chat's pages, run_script and check_page find it. " +
			"Files you only show in your reply aren't saved by themselves: Chimera offers the person to save a code block that has its path in the chat's folder " +
			"in backticks alone on the line just above it (like `src/main.js`). For files the person needs, write them.",
		skillsParagraph(skills)}
	if notes != "" {
		lines = append(lines, notes)
	}
	return strings.Join(lines, "\n\n")
}

// modelNoteFor is the note new chats get, kept with each chat (Session.Start), so
// nothing in it may change from turn to turn. It doesn't give the window's size,
// which the room line does: a Context change no longer changes it. set is the chat's
// tool set (0: none), and each set's words stay as they first went out: set 1's are
// those of Nov 27, before set 2. notes is the person's notes for the chat
// (notesBlock), after Chimera's own text, so chats with different notes still start
// with the same words.
func (s EngineSpec) modelNoteFor(set int, notes string) string {
	if s.NoNote {
		return ""
	}
	lines := []string{"You are " + s.Name + ", running on this person's own computer through Chimera, an app on it, not on a cloud service."}
	room := "The person's newest message ends with a line from Chimera in square brackets saying how big your context window is, how much of it this chat takes " +
		"and how much room this reply has: the chat so far, your thinking and your answer all have to fit. A reply that runs out of room is cut off where it is " +
		"(the person can then ask you to go on)."
	handOver := "Nothing you write is saved as a file by itself. To hand over files, put each one in its own fenced code block, with its path in the chat's folder " +
		"in backticks alone on the line just above it (like `src/main.js`): Chimera offers to save them all into the folder."
	switch set {
	case toolSetMake:
		lines = append(lines, room+" Earlier messages may still end with the line they were first sent with.",
			toolsSentenceMake+": list_files lists what's in this chat's folder, read_file reads a text file there (code, pages, Markdown, CSV, JSON, .obj, .mtl and the like), "+
				"search_files finds the lines that hold some text, and look_at has a vision model on this computer look at a picture there and answer your question about it, since you can't see pictures yourself. "+
				"write_file creates or changes a file in the folder; Chimera keeps the version it replaces, so the person can get it back. "+
				"run_script runs a Python script from the folder in a sandbox on this computer (in Blender when it imports bpy), in a copy of the folder with no internet: "+
				"it reads the folder's files, its writes stay in the copy, and the pictures, models and text files it makes come back in the folder's runs/ folder. "+
				"check_page opens a page from the folder in a hidden Chrome, as the chat shows pages, and tells you its errors, what didn't load and what it looks like. "+
				"ask_computer hands a job in words to a model on another of the person's computers and gives you its answer. "+
				"Use them whenever an answer depends on what's in the folder, rather than guessing, and check what you make before you say it works: run a script you wrote, open a page you wrote. "+
				"What they give back takes room in your window, so ask for what you need.",
			"Files the person attaches are copied into this chat's folder. A note after their message lists each one by its path in that folder, "+
				"with what Chimera could read from it (sizes, parts, animations and the like); your tools can read them, and the rest of the folder. "+
				"A page or program you write can load them by those paths when it runs.")
		handOver = "A file you write with write_file is in the folder at once, where the chat's pages, run_script and check_page find it. " +
			"Files you only show in your reply aren't saved by themselves: Chimera offers the person to save a code block that has its path in the chat's folder " +
			"in backticks alone on the line just above it (like `src/main.js`). For files the person needs, write them."
	case toolSetRead:
		lines = append(lines, room+" Earlier messages may still end with the line they were first sent with.",
			toolsSentenceRead+": list_files lists what's in it, read_file reads a text file there (code, pages, Markdown, CSV, JSON, .obj, .mtl and the like), "+
				"search_files finds the lines that hold some text, and look_at has a vision model on this computer look at a picture there and answer your question about it, since you can't see pictures yourself. "+
				"Use them whenever an answer depends on what's in the folder, rather than guessing. They only read: nothing can change files, run code or go online. "+
				"What they give back takes room in your window, so ask for what you need.",
			"Files the person attaches are copied into this chat's folder. A note after their message lists each one by its path in that folder, "+
				"with what Chimera could read from it (sizes, parts, animations and the like); your tools can read them, and the rest of the folder. "+
				"A page or program you write can load them by those paths when it runs.")
	default:
		lines = append(lines, room,
			"You have no tools: you can't open or read files, look at pictures, run code or go online. You get only the text of this chat.",
			"Files the person attaches are copied into this chat's folder. A note after their message lists each one by its path in that folder, "+
				"with what Chimera could read from it (sizes, parts, animations and the like): that note is all you get of them. "+
				"A page or program you write can load them by those paths when it runs.")
	}
	lines = append(lines,
		"Your reply is shown as Markdown. An HTML page (or an SVG) in a code block can be shown in the chat, served from the chat's folder.",
		handOver)
	if notes != "" {
		lines = append(lines, notes)
	}
	return strings.Join(lines, "\n\n")
}

// roomLineTokens is about what roomLine adds to a request (Chimera's count).
const roomLineTokens = 64

// roomLine says how much of the window the chat takes and how long this reply may be.
func roomLine(prompt, window, maxTok int) string {
	return fmt.Sprintf("[Chimera: this chat now takes about %s of your %s-token window. This reply can use up to %s tokens, thinking included; it's cut off after that.]",
		fmtNum((prompt+50)/100*100), fmtNum(window), fmtNum(maxTok))
}

// withModelNote is the chat as sent: Chimera's note first, and the room line at
// the end of the person's newest message. The chat itself is left as it is.
func withModelNote(msgs []ChatMessage, note, line string) []ChatMessage {
	out := make([]ChatMessage, 0, len(msgs)+1)
	out = append(out, ChatMessage{Role: "system", Content: note})
	out = append(out, msgs...)
	for i := len(out) - 1; i > 0; i-- {
		if out[i].Role == "user" {
			out[i].Content += "\n\n" + line
			break
		}
	}
	return out
}

func fmtK(n int) string {
	if n >= 1024 {
		return fmt.Sprintf("%dK", n/1024)
	}
	return strconv.Itoa(n)
}

func fmtNum(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// unloadIdleOllama asks Ollama to let go of every loaded model nothing is using,
// to make room in memory for an engine.
func (a *App) unloadIdleOllama(ctx context.Context) {
	if !a.ollama.Running() {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c := a.ollama.Client()
	loaded, err := c.PS(cctx)
	if err != nil {
		return
	}
	for _, p := range loaded {
		if a.ollamaBusy(p.Name) {
			continue
		}
		if err := c.Unload(cctx, p.Name); err == nil {
			log.Printf("engines: unloaded %s from Ollama to make room", p.Name)
		}
	}
}

// ollamaBusy says whether a loaded Ollama model is being used right now: by a
// step this computer is running for the network, or by one of its own chats.
func (a *App) ollamaBusy(model string) bool {
	if a.node != nil && a.node.runningModel(model) {
		return true
	}
	return a.gens.usingLocal(model)
}
