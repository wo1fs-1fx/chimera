package main

// eyes.go: a model's vision file. A model that can see pictures keeps the part that does it in a file of its own (a vision
// projector, "mmproj"). What's downloaded on the Models page brings that along; one that somebody trained further, imported
// into Ollama from a file or wrote into engines.json by hand often came without it: on Dec 25 2026 seven models on the
// user's five computers had none. The Models page's row of such a model offers it, and the page of the network's host
// offers it for all its computers (eyes_net.go).
//
// Which file fits goes by the design and the width in the model's own header, so one that goes by another name is known
// too. The files are pinned, as the big models' are (bigmodels.json).

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// eyesFits are the designs whose vision file Chimera knows, by the model of its list that comes with one.
var eyesFits = []struct {
	arch  string // general.architecture
	width int    // <arch>.embedding_length, in which its vision file gives it what it sees
	offer string
}{
	{"qwen4exp", 2048, "qwen4-35b"},
	{"qwen4exp", 2560, "qwen3.8-flash-next"},
	{"nemochonk", 3072, "mistral-5-nano"},
}

// eyesFor is the vision file for a model of that design and width: of two that a model of the list has, the bigger build's.
func eyesFor(d modelHead) (f bigFileSpec, ok bool) {
	for _, e := range eyesFits {
		if e.arch != d.Arch || e.width != d.Width {
			continue
		}
		o, _ := bigOfferOf(e.offer)
		for _, b := range slices.Backward(o.Builds) {
			for _, f := range b.Files {
				if f.Role == "projector" {
					return f, true
				}
			}
		}
	}
	return f, false
}

func hasEyes(files []bigFileSpec) bool {
	return slices.ContainsFunc(files, func(f bigFileSpec) bool { return f.Role == "projector" })
}

// eyesModel is a model here that a vision file is known for: one that has none, or one that Chimera gave it to.
type eyesModel struct {
	Key  string // eyesOllama or eyesEngine, and its name or id there
	Name string
	File bigFileSpec
	Has  bool
}

const (
	eyesOllama = "ollama:"
	eyesEngine = "engine:"
)

// EyesRow is what the Models page says of one of them.
type EyesRow struct {
	Bytes int64   `json:"bytes"` // the file's
	State string  `json:"state"` // missing, waiting, getting, adding, failed, added (just now) or has
	Done  int64   `json:"done,omitempty"`
	Rate  float64 `json:"rate,omitempty"`
	Error string  `json:"error,omitempty"`
}

// EyesView is the state's part about them.
type EyesView struct {
	Rows map[string]EyesRow `json:"rows,omitempty"` // by key
	Host bool               `json:"host,omitempty"` // this page can send them to the network's other computers
}

// eyesWork gives models their vision files, one after the other.
type eyesWork struct {
	app *App

	mu      sync.Mutex
	list    []*eyesJob         // the first is under way
	ended   map[string]eyesEnd // how it went last, by key
	running bool
	taking  map[string]bool // those whose file is being taken out, by key
	shut    bool            // Chimera is quitting
	idle    chan struct{}

	order eyesTurn // the host's (eyes_net.go)
}

type eyesJob struct {
	eyesModel
	order  string // the host's, "" for one that was pressed here
	prog   dlProgress
	adding bool // the file is here, and goes into the model
	ctx    context.Context
	cancel context.CancelFunc
}

type eyesEnd struct {
	err string // "": it went well
	at  time.Time
}

var (
	eyesSaid = 10 * time.Minute // how long a row says that its file was added
	eyesPace = time.Second      // how often the pages hear how far one is
)

// models are this computer's that a vision file is known for, as far as their headers have been read.
func (w *eyesWork) models() []eyesModel {
	out := w.app.engines.eyesModels()
	for _, m := range w.app.ollama.State().Models {
		if f, ok := eyesFor(m.head); ok && m.Remote == "" && (!m.HasCap("vision") || m.ownEyes) {
			out = append(out, eyesModel{Key: eyesOllama + m.Name, Name: m.Name, File: f, Has: m.ownEyes})
		}
	}
	return out
}

func (w *eyesWork) View(host bool) EyesView {
	v := EyesView{Rows: map[string]EyesRow{}, Host: host}
	if w == nil {
		return v
	}
	models := w.models()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range models {
		r := EyesRow{Bytes: m.File.Size, State: map[bool]string{true: "has", false: "missing"}[m.Has]}
		if e, ok := w.ended[m.Key]; ok && e.err != "" && !m.Has {
			r.State, r.Error = "failed", e.err
		} else if ok && e.err == "" && m.Has && time.Since(e.at) < eyesSaid {
			r.State = "added"
		}
		if i := w.indexLocked(m.Key); i >= 0 {
			j := w.list[i]
			switch r.Error = ""; {
			case i > 0:
				r.State = "waiting"
			case j.adding:
				r.State = "adding"
			default:
				r.State = "getting"
				r.Done, _, r.Rate = j.prog.get()
			}
		}
		v.Rows[m.Key] = r
	}
	return v
}

func (w *eyesWork) indexLocked(key string) int {
	return slices.IndexFunc(w.list, func(j *eyesJob) bool { return j.Key == key })
}

var errNoEyes = errors.New("there's no vision file to add to that one")

// Add gives a model its vision file, or with no key every one that has none, and says how many it takes on.
func (w *eyesWork) Add(key, order string) (int, error) {
	n := 0
	for _, m := range w.models() {
		if m.Has || key != "" && m.Key != key {
			continue
		}
		w.mu.Lock()
		if w.shut {
			w.mu.Unlock()
			return n, errors.New("Chimera is quitting")
		}
		if i := w.indexLocked(m.Key); i < 0 {
			j := &eyesJob{eyesModel: m, order: order}
			j.ctx, j.cancel = context.WithCancel(context.Background())
			w.list = append(w.list, j)
			delete(w.ended, m.Key)
		} else if order == "" {
			w.list[i].order = "" // its own person wants it too: it goes on when the host calls it off
		}
		n++
		if !w.running {
			w.running, w.idle = true, make(chan struct{})
			go w.work()
		}
		w.mu.Unlock()
	}
	if n == 0 && key != "" {
		return 0, errNoEyes
	}
	w.app.notifyPages()
	return n, nil
}

// Stop calls one off, or with no key all that the host's order asked for. What has come of a file stays for the next time.
func (w *eyesWork) Stop(key, order string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	stopped := false
	for i := len(w.list) - 1; i >= 0; i-- {
		j := w.list[i]
		if key != "" && j.Key != key || key == "" && (order == "" || j.order != order) {
			continue
		}
		stopped = true
		j.cancel()
		if i > 0 { // the first one's end is seen to by work
			w.list = slices.Delete(w.list, i, i+1)
		}
	}
	return stopped
}

// StopAll ends them as Chimera quits.
func (w *eyesWork) StopAll() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.shut = true
	for _, j := range w.list {
		j.cancel()
	}
	idle, running := w.idle, w.running
	w.mu.Unlock()
	if running {
		select {
		case <-idle:
		case <-time.After(5 * time.Second):
		}
	}
}

func (w *eyesWork) work() {
	for {
		w.mu.Lock()
		if len(w.list) == 0 || w.shut {
			w.list, w.running = nil, false
			close(w.idle)
			w.mu.Unlock()
			w.tidy()
			w.app.notifyPages()
			signal1(w.app.node.beatNow)
			return
		}
		j := w.list[0]
		w.mu.Unlock()

		over := w.app.underWay("a vision file is being added to " + j.Name)
		told, tell := make(chan struct{}), time.NewTicker(eyesPace)
		go func() { // the pages, and the host's, see how far it is
			for {
				select {
				case <-tell.C:
					w.app.notifyPages()
					if j.order != "" {
						signal1(w.app.node.beatNow)
					}
				case <-told:
					return
				}
			}
		}()
		err := w.give(j)
		tell.Stop()
		close(told)
		over()

		w.mu.Lock()
		stopped := j.ctx.Err() != nil && err != nil
		j.cancel()
		if w.ended == nil {
			w.ended = map[string]eyesEnd{}
		}
		switch {
		case stopped:
		case err != nil:
			w.ended[j.Key] = eyesEnd{err: eyesWords(err), at: time.Now()}
			log.Printf("vision files: %s didn't get one: %v", j.Name, err)
		default:
			w.ended[j.Key] = eyesEnd{at: time.Now()}
			log.Printf("vision files: %s has its own now (%s)", j.Name, j.File.SaveAs)
		}
		w.list = slices.Delete(w.list, 0, 1)
		w.endedLocked(j, stopped)
		w.mu.Unlock()
		w.app.notifyPages()
	}
}

func (w *eyesWork) give(j *eyesJob) error {
	if id, ok := strings.CutPrefix(j.Key, eyesEngine); ok {
		at, err := w.file(j)
		if err != nil {
			return err
		}
		return w.app.engines.giveEyes(id, at)
	}
	return w.app.giveOllamaEyes(j.ctx, strings.TrimPrefix(j.Key, eyesOllama), j.File, func() (string, error) { return w.file(j) }, func() {
		w.mu.Lock()
		j.adding = true
		w.mu.Unlock()
		w.app.notifyPages()
	})
}

func (w *eyesWork) dir() string { return filepath.Join(w.app.dataDir, "eyes") }

// eyesSpare is what stays free on the drive beside a vision file.
const eyesSpare = 1 << 30

// file is a job's vision file on this computer: the one that's here already, else downloaded and checked.
func (w *eyesWork) file(j *eyesJob) (string, error) {
	f := j.File
	at := filepath.Join(w.dir(), f.SaveAs)
	j.prog.reset(f.Size)
	if sizeIs(at, f.Size) && checkSum(at, f.Size, f.SHA256, false) == nil {
		return at, nil
	}
	if err := os.MkdirAll(w.dir(), 0o755); err != nil {
		return "", err
	}
	need := f.Size - partSize(at+".incomplete", f.Size) + eyesSpare
	if strings.HasPrefix(j.Key, eyesOllama) {
		need += f.Size // it lies beside Ollama's own copy for a moment
	}
	if free := freeBytesAt(w.dir()); free > 0 && free < need {
		return "", fmt.Errorf("this computer's drive is too full: it needs %s more", gbWords(need-free))
	}
	return at, fetchChecked(j.ctx, f.url(), at, f.Size, f.SHA256, false, &j.prog)
}

// eyesWords is what a person is told when it didn't work.
func eyesWords(err error) string {
	say := strings.Replace(firstOf(fetchWords(err), err.Error()), " (install again to fetch it again)", "", 1) // its button says so
	return strings.TrimSuffix(capFirst(say), ".") + "."
}

// tidy lets go of the files no model loads from there: Ollama has a copy of its own. A download that was stopped keeps
// what it has for a week.
func (w *eyesWork) tidy() {
	list, _ := os.ReadDir(w.dir())
	used := w.app.engines.eyesFiles()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, e := range list {
		st, err := e.Info()
		if err != nil || !st.Mode().IsRegular() || w.running || used[e.Name()] || strings.HasSuffix(e.Name(), ".incomplete") && time.Since(st.ModTime()) < partKept {
			continue
		}
		_ = os.Remove(filepath.Join(w.dir(), e.Name()))
	}
}

// Take takes a vision file that was added here out of its model again.
func (w *eyesWork) Take(ctx context.Context, key string) error {
	i := slices.IndexFunc(w.models(), func(m eyesModel) bool { return m.Key == key && m.Has })
	if i < 0 {
		return errors.New("Chimera didn't add a vision file to that one")
	}
	w.mu.Lock()
	if w.taking[key] || w.shut {
		w.mu.Unlock()
		return errors.New("something is being done with it just now")
	}
	delete(w.ended, key)
	if w.taking == nil {
		w.taking = map[string]bool{}
	}
	w.taking[key] = true
	w.mu.Unlock()
	over := w.app.underWay("a vision file is being taken out of " + strings.TrimPrefix(strings.TrimPrefix(key, eyesEngine), eyesOllama))
	defer func() {
		over()
		w.mu.Lock()
		delete(w.taking, key)
		w.mu.Unlock()
	}()
	if id, ok := strings.CutPrefix(key, eyesEngine); ok {
		if err := w.app.engines.giveEyes(id, ""); err != nil {
			return err
		}
	} else if err := w.app.takeOllamaEyes(ctx, strings.TrimPrefix(key, eyesOllama)); err != nil {
		return err
	}
	log.Printf("vision files: %s's was taken out again", strings.TrimPrefix(strings.TrimPrefix(key, eyesEngine), eyesOllama))
	w.tidy()
	w.app.notifyPages()
	return nil
}

// unfit takes a vision file out again that the program running its model can't use, and has its row say why.
func (w *eyesWork) unfit(s EngineSpec, why string) {
	if w == nil || w.app.engines.giveEyes(s.ID, "") != nil {
		return
	}
	if why == cacheAbortWhy {
		why = "it's an InferSSD from before a model that sees could keep its chats on the drive, and a newer one can"
	}
	why = strings.TrimSuffix(strings.ReplaceAll(why, w.dir()+string(filepath.Separator), ""), ".")
	end := eyesEnd{err: "The program that runs this model can't use it: " + why + ".", at: time.Now()}
	w.tidy()
	w.mu.Lock()
	if w.ended == nil {
		w.ended = map[string]eyesEnd{}
	}
	w.ended[eyesEngine+s.ID] = end
	if w.order.state == eyesDone { // the host hears of it too
		w.order.state, w.order.err, w.order.at = eyesFailed, s.Name+": "+end.err, end.at
	}
	w.mu.Unlock()
	log.Printf("vision files: %s's was taken out again: %s", s.Name, why)
	w.app.notifyPages()
	signal1(w.app.node.beatNow)
}

// ---------- the ones outside Ollama ----------

// eyesModels are this computer's own that a vision file is known for: those without one, and those that have it from here.
func (m *EngineManager) eyesModels() []eyesModel {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	var out []eyesModel
	for _, s := range m.specs {
		if s.Pair != nil || s.Vision != "" && !s.OwnEyes {
			continue
		}
		p, _ := s.modelPath()
		if p == "" {
			continue
		}
		if f, ok := eyesFor(m.modelHeadLocked(p)); ok {
			out = append(out, eyesModel{Key: eyesEngine + s.ID, Name: s.Name, File: f, Has: s.OwnEyes})
		}
	}
	return out
}

// giveEyes has an engine, and every other one that loads the same model, start with the vision file at that path from now
// on ("": without one again). It's kept in engine-settings.json: engines.json stays the person's.
func (m *EngineManager) giveEyes(id, at string) error {
	m.mu.Lock()
	e, ok := m.getLocked(id)
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("there's no engine called %s here any more", id)
	}
	model, _ := e.spec.modelPath()
	var keys []string
	for _, s := range m.specs {
		if p, _ := s.modelPath(); s.Pair == nil && (s.ID == id || p != "" && p == model) && (s.Vision == "" || s.OwnEyes) {
			keys = append(keys, s.settingKey())
		}
	}
	var err error
	for _, k := range keys {
		if err == nil {
			err = m.changeSettingLocked(k, func(set *engineSetting) { set.Vision = at })
		}
	}
	m.blind = map[string]blindStart{} // one that didn't work before is tried again
	m.mu.Unlock()
	if err == nil {
		m.changed()
	}
	return err
}

// eyesFiles are the vision files the engines load from Chimera's own folder, by name.
func (m *EngineManager) eyesFiles() map[string]bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reloadLocked()
	out := map[string]bool{}
	for _, set := range m.settings {
		if set.Vision != "" {
			out[filepath.Base(set.Vision)] = true
		}
	}
	return out
}
