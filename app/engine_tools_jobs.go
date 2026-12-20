package main

// start_jobs and job_results (tool set 9, Dec 20 2026; the user's ask): an engine's model
// hands several jobs to the person's other computers at once and goes on with its own part
// while they work, as make_assets does for models and pictures. ask_computer, which stays,
// hands over one and waits for it.
//
// start_jobs answers at once. Chimera gives each computer one job at a time, spreading the
// ones that name no computer over those lending now, and gives a job whose computer failed
// it to another. A job can take files of the chat's folder with it (their text goes into its
// words: only words travel) and can have the file it writes saved straight into that folder
// (save_as), so the engine, the slowest writer here, doesn't write it out again. job_results
// says how they're going, or waits, and gives each answer once. When the reply is over, jobs
// with a file to save are waited for and the rest are stopped; Stop stops them all.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	jobsMax        = 24               // jobs one reply may hand over
	jobTime        = 45 * time.Minute // one job on one computer
	jobTries       = 3                // computers a job is tried on
	jobsWaitMax    = 900              // seconds one job_results call waits
	jobFilesMax    = 120_000          // characters of files one job takes with it
	jobAroundMax   = 1_500            // characters of what a job said around the file it wrote
	jobRoom        = 16_384           // tokens a job has to think and answer in, where its model has that
	jobRoomLeast   = 4_096
	jobAnswerLeast = 4_000 // characters each answer gets of one result, however many come at once
)

var (
	jobsTick    = 3 * time.Second  // how often waiting jobs look for a free computer (tests: shorter)
	jobsNoneFor = 90 * time.Second // how long a job waits with no computer lending at all
)

// jobSystem is what the other computer's model is told before a job.
const jobSystem = "You're helping another AI model, which handed you this job through Chimera, an app on this person's computers. " +
	"You're doing one part of something bigger, beside other models doing theirs. You get only the words of the job and the files shown in it: no pictures, no earlier chat and no tools. " +
	"Do exactly what it asks, with the names, sizes and units it gives, as well as you can, and answer with the result itself."

// jobSaveSystem follows it for a job whose file Chimera saves.
const jobSaveSystem = " Your answer is one file, saved as %s: give the whole file in a single code block, complete, with nothing left out and no placeholders. Anything you want to say about it goes outside the block, in a sentence or two."

// engineJobs is the jobs one engine reply hands over.
type engineJobs struct {
	app    *App
	gen    *generation
	engine string

	mu      sync.Mutex
	ctx     context.Context // the reply's: Stop ends them (runEngine sets it)
	jobs    []*remoteJob
	busy    map[string]bool // computers working on one now, by device id
	looping bool
	noneAt  time.Time     // since when no computer has been lending
	changed chan struct{} // closed and made again whenever a job moves on
	said    string
}

// remoteJob is one job: waiting, running, done or failed.
type remoteJob struct {
	Name, Task  string
	Files       string // the files it takes with it, as they go into its words
	Computer    string // the device it's for, by id ("": any)
	ComputerWas string // and its name
	Model       string
	SaveAs      string
	root        string // the chat's folder, links resolved
	base        string // the sum of what's at SaveAs as it starts ("" when nothing is)

	state   string
	not     map[string]bool // computers that failed it
	tries   int
	noThink bool // asked again with its thinking off
	stop    context.CancelFunc
	device  string // who does it, or did: its name
	ran     string
	t0      time.Time
	took    time.Duration
	tokens  int
	speed   float64
	answer  string
	cut     bool
	saved   string // where its file went
	sum     string
	told    bool // the file is known to the reply's tools (takeSaved)
	lines   int
	note    string
	why     string
	given   bool
}

func (j *remoteJob) over() bool { return j.state == "done" || j.state == "failed" }

func (g *GenManager) newEngineJobs(gen *generation, engine string) *engineJobs {
	return &engineJobs{app: g.app, gen: gen, engine: engine}
}

// jobAsk is a job as the model writes it; the other names are ones models use for the same.
type jobAsk struct {
	Name     string          `json:"name"`
	ID       string          `json:"id"`
	Task     string          `json:"task"`
	Text     string          `json:"text"`
	Computer string          `json:"computer"`
	Model    string          `json:"model"`
	Files    json.RawMessage `json:"files"`
	SaveAs   string          `json:"save_as"`
	Path     string          `json:"path"`
}

// wordList reads a list of strings, or one string, spaces and all.
func wordList(b json.RawMessage) ([]string, error) {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil, nil
	}
	var list []string
	if json.Unmarshal(b, &list) == nil {
		return list, nil
	}
	var one string
	if err := json.Unmarshal(b, &one); err != nil {
		return nil, errors.New("not a list of strings")
	}
	if json.Unmarshal([]byte(one), &list) == nil { // a list written as a string
		return list, nil
	}
	return []string{one}, nil
}

// readJobAsks reads start_jobs' list: a list, one job, or either written as a string.
func readJobAsks(b json.RawMessage) ([]jobAsk, error) {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil, nil
	}
	if s[0] == '"' {
		var in string
		if err := json.Unmarshal(b, &in); err != nil {
			return nil, err
		}
		if s = strings.TrimSpace(in); s == "" {
			return nil, nil
		}
	}
	if s[0] == '{' {
		s = "[" + s + "]"
	}
	var asks []jobAsk
	err := json.Unmarshal([]byte(s), &asks)
	return asks, err
}

// lenders is the other computers that can take a chat now, as this one last saw the network.
func (a *App) lenders() []DeviceView {
	if a == nil || a.node == nil {
		return nil
	}
	me := a.config().DeviceID
	var out []DeviceView
	if _, _, _, snap := a.node.view(a.ollama != nil && a.ollama.Running()); snap != nil {
		for _, d := range snap.Devices {
			if d.ID != me && d.Online && d.Lending && !d.Draining && d.runsModels() {
				out = append(out, d)
			}
		}
	}
	return out
}

// jobLenders is lenders (a variable, for tests).
var jobLenders = func(a *App) []DeviceView { return a.lenders() }

// jobModel is the model the hub would pick on a computer for a job that names none: the
// biggest with room to spare, as its own pick for a chat. An engine lent by name only is
// never picked: its person said so.
func jobModel(d DeviceView) (ModelInfo, bool) {
	var best ModelInfo
	found, top := false, -1e18
	for _, m := range d.Models {
		if !m.ForChat() || m.ByNameOnly || m.Fits == "too_big" || !d.OllamaOK && !m.Engine {
			continue
		}
		size := m.ParamsB
		if m.Fits == "tight" {
			size *= 0.6
		}
		if s := size*10 - eta(m); s > top {
			best, top, found = m, s, true
		}
	}
	return best, found
}

func deviceModel(d DeviceView, name string) (ModelInfo, bool) {
	for _, m := range d.Models {
		if normModel(m.Name) == normModel(name) && (d.OllamaOK || m.Engine) {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// rosterWords lists the computers with their chat models, for the model to hand jobs out by.
func rosterWords(ds []DeviceView) string {
	if len(ds) == 0 {
		return "No other computer is lending right now: the person's other computers have to be Connected in Chimera (the switch on its Network page) to take jobs."
	}
	var b strings.Builder
	b.WriteString("Computers that can take jobs now:")
	for _, d := range ds {
		pick, auto := jobModel(d)
		var ms []string
		for _, m := range d.Models {
			if !m.ForChat() || m.Fits == "too_big" || !d.OllamaOK && !m.Engine {
				continue
			}
			w := m.Name
			var facts []string
			if m.ParamsB > 0 {
				facts = append(facts, fmt.Sprintf("%.3gB", m.ParamsB))
			}
			if s := m.Speed(); s > 0 {
				facts = append(facts, fmt.Sprintf("about %.0f tokens a second", s))
			}
			if m.CtxMax > 0 {
				facts = append(facts, "up to "+fmtK(m.CtxMax)+" of context")
			}
			if auto && m.Name == pick.Name {
				facts = append(facts, "used when you name no model")
			}
			if m.ByNameOnly {
				facts = append(facts, "only when you name it")
			}
			if len(facts) > 0 {
				w += " (" + strings.Join(facts, ", ") + ")"
			}
			ms = append(ms, w)
		}
		fmt.Fprintf(&b, "\n- %s", d.Name)
		if d.Busy > 0 {
			b.WriteString(", busy with something now")
		}
		b.WriteString(": " + strings.Join(ms, "; "))
	}
	return b.String()
}

func (ts *toolSet) startJobs(ctx context.Context, a toolArgs) (string, string, bool) {
	const couldnt = "Couldn't hand over jobs"
	if ts.offline {
		return "The person set this chat to Offline: only this computer is used, so no other computer can take jobs. Do the work yourself.", "Didn't hand over jobs: Offline", true
	}
	ej := ts.jobs
	if ej == nil {
		return "Chimera can't hand out jobs in this reply.", couldnt, true
	}
	if ts.app == nil || !ts.app.config().Joined() {
		return "There's no other computer to give jobs to: this computer isn't in a Chimera network. (The person's other computers join one from Chimera's Network page, and lend from it.)",
			couldnt + ": not in a network", true
	}
	asks, err := readJobAsks(a.Jobs)
	if err != nil {
		return `Nothing was started: jobs couldn't be read (` + err.Error() + `). Give a list like [{"name": "lion-head", "task": "…", "save_as": "heads/lion.py"}].`, couldnt, true
	}
	ds := jobLenders(ts.app)
	if len(asks) == 0 {
		return rosterWords(ds) + "\nNothing was started: give start_jobs the jobs when you know them.", "Looked at which computers can take jobs", false
	}
	if len(ds) == 0 {
		return "Nothing was started. " + rosterWords(ds), couldnt + ": no other computer is lending", true
	}
	ej.mu.Lock()
	had, taken, files := len(ej.jobs), map[string]bool{}, map[string]bool{}
	for _, j := range ej.jobs {
		taken[strings.ToLower(j.Name)] = true
		if !j.over() && j.SaveAs != "" {
			files[strings.ToLower(j.SaveAs)] = true
		}
	}
	ej.mu.Unlock()
	if had+len(asks) > jobsMax {
		return fmt.Sprintf("Nothing was started: one reply can hand over %d jobs, and this one has handed over %d already.", jobsMax, had), couldnt + ": too many", true
	}
	// Everything is checked before anything starts, so a call half right starts nothing.
	var wrong []string
	var jobs []*remoteJob
	bad := func(name, format string, args ...any) {
		wrong = append(wrong, fmt.Sprintf("%q: ", name)+fmt.Sprintf(format, args...))
	}
	for i, k := range asks {
		j := &remoteJob{state: "waiting", not: map[string]bool{}, Model: strings.TrimSpace(k.Model)}
		j.Name = shortLine(firstOf(k.Name, k.ID, fmt.Sprintf("job %d", had+i+1)), 60)
		j.Task = strings.TrimSpace(firstOf(k.Task, k.Text))
		for base, n := j.Name, 2; taken[strings.ToLower(j.Name)]; n++ {
			j.Name = fmt.Sprintf("%s %d", base, n)
		}
		taken[strings.ToLower(j.Name)] = true
		if j.Task == "" {
			bad(j.Name, "it has no task")
			continue
		}
		if len(j.Task) > askTaskMax {
			bad(j.Name, "its task is over the %s one may be", countOf(askTaskMax, "character", "characters"))
			continue
		}
		if j.Model != "" && (isHelperModel(j.Model) || strings.HasPrefix(j.Model, enginePrefix)) {
			bad(j.Name, "%s can't take jobs", j.Model)
			continue
		}
		if c := strings.TrimSpace(k.Computer); c != "" {
			for _, d := range ds {
				if strings.EqualFold(d.Name, c) || d.ID == c {
					j.Computer, j.ComputerWas = d.ID, d.Name
				}
			}
			if j.Computer == "" {
				bad(j.Name, "%s isn't another computer that's lending now", c)
				continue
			}
		}
		if !slices.ContainsFunc(ds, j.fitsOn) {
			switch {
			case j.Model != "" && j.Computer != "":
				bad(j.Name, "%s doesn't have %s", j.ComputerWas, j.Model)
			case j.Model != "":
				bad(j.Name, "no computer lending now has %s", j.Model)
			case j.Computer != "":
				bad(j.Name, "%s's models only take jobs that name them: give model too", j.ComputerWas)
			default:
				bad(j.Name, "every model lent now only takes jobs that name it: give computer and model")
			}
			continue
		}
		list, err := wordList(k.Files)
		if err != nil {
			bad(j.Name, "files has to be a list of paths")
			continue
		}
		if j.Files, err = ts.jobFiles(list); err != nil {
			bad(j.Name, "%v", err)
			continue
		}
		if p := strings.TrimSpace(firstOf(k.SaveAs, k.Path)); p != "" {
			if err := ts.jobTarget(j, p); err != nil {
				bad(j.Name, "save_as `%s`: %v", p, err)
				continue
			}
			if low := strings.ToLower(j.SaveAs); files[low] {
				bad(j.Name, "another job is already writing `%s`", j.SaveAs)
				continue
			} else {
				files[low] = true
			}
		}
		jobs = append(jobs, j)
	}
	if len(wrong) > 0 {
		return "Nothing was started. Fix these and call start_jobs again:\n- " + strings.Join(wrong, "\n- ") + "\n" + rosterWords(ds), couldnt, true
	}
	ej.start(ctx, jobs)
	var b strings.Builder
	fmt.Fprintf(&b, "%s started. Each computer does one at a time:", countOf(len(jobs), "job is", "jobs are"))
	ej.mu.Lock()
	for _, j := range jobs {
		b.WriteString("\n- " + j.line())
	}
	ej.mu.Unlock()
	b.WriteString("\nThey work while you go on: do your own part now. Then call job_results with wait_seconds (up to 900) for what came back, and don't finish your answer before you've had them all.")
	var named []string // what it won't get without asking for it
	for _, d := range ds {
		for _, m := range d.Models {
			if m.ByNameOnly && m.ForChat() && m.Fits != "too_big" && !slices.ContainsFunc(jobs, func(j *remoteJob) bool { return normModel(j.Model) == normModel(m.Name) }) {
				named = append(named, fmt.Sprintf("%s on %s", m.Name, d.Name))
			}
		}
	}
	if len(named) > 0 {
		b.WriteString("\nUsed only when a job names it (model): " + andList(named) + ".")
	}
	for _, j := range jobs {
		if askPicture.MatchString(j.Task) {
			b.WriteString("\nOnly words go with a job: a picture a task names isn't seen there.")
			break
		}
	}
	names := make([]string, len(jobs))
	for i, j := range jobs {
		names[i] = j.Name
	}
	return b.String(), shortLine(fmt.Sprintf("Handed %s to your other computers: %s", countOf(len(jobs), "job", "jobs"), andList(names)), 160), false
}

func firstOf(s ...string) string {
	for _, x := range s {
		if strings.TrimSpace(x) != "" {
			return strings.TrimSpace(x)
		}
	}
	return ""
}

// fitsOn says whether a computer can do the job at all.
func (j *remoteJob) fitsOn(d DeviceView) bool {
	if j.Computer != "" && d.ID != j.Computer || j.not[d.ID] {
		return false
	}
	if j.Model != "" {
		_, ok := deviceModel(d, j.Model)
		return ok
	}
	_, ok := jobModel(d)
	return ok
}

// jobFiles is the text of files a job takes with it.
func (ts *toolSet) jobFiles(list []string) (string, error) {
	var b strings.Builder
	for _, p := range list {
		if strings.TrimSpace(p) == "" {
			continue
		}
		full, rel, err := ts.where(p)
		if err != nil {
			return "", errors.New(strings.TrimSuffix(err.Error(), "."))
		}
		st, err := os.Stat(full)
		if err != nil || !st.Mode().IsRegular() {
			return "", fmt.Errorf("`%s` isn't a file that can be read", rel)
		}
		if st.Size() > jobFilesMax {
			return "", fmt.Errorf("`%s` is %s, too big to go with a job", rel, humanBytes(st.Size()))
		}
		data, err := os.ReadFile(full)
		if err != nil {
			return "", fmt.Errorf("`%s` can't be read: %v", rel, err)
		}
		if !looksText(data[:min(len(data), 64<<10)]) {
			return "", fmt.Errorf("`%s` isn't text, and only words go with a job", rel)
		}
		text := strings.ToValidUTF8(string(data), "�")
		fence := tickFence(text)
		fmt.Fprintf(&b, "\n\nThe file `%s`:\n%s\n%s\n%s", rel, fence, strings.TrimRight(text, "\n"), fence)
		if b.Len() > jobFilesMax {
			return "", fmt.Errorf("its files come to more than the %s one job takes", countOf(jobFilesMax, "character", "characters"))
		}
	}
	return b.String(), nil
}

// jobTarget checks where a job's file is to go, by write_file's rules, and what's there now.
func (ts *toolSet) jobTarget(j *remoteJob, p string) error {
	if ts.notesFileRefused(p) != "" {
		return errors.New("that's a notes file, written only when the person asks for it by name")
	}
	switch strings.ToLower(path.Ext(p)) {
	case ".glb", ".gltf", ".blend", ".fbx", ".obj", ".stl", ".ply", ".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".mp3", ".wav", ".pdf", ".zip", ".docx":
		return errors.New("a job gives back words, so it can only write a text file, such as a Blender script (.py) that makes the model when you run it")
	}
	if ts.folder == "" {
		if ts.makeFolder == nil {
			return errors.New("this chat has no folder to save in")
		}
		folder, err := ts.makeFolder()
		if err != nil {
			return fmt.Errorf("this chat has no folder, and one couldn't be made (%v)", err)
		}
		ts.folder = folder
	}
	rel, err := cleanToolPath(ts.folder, p)
	if err == nil {
		rel, err = cleanSavePath(rel)
	}
	if errors.Is(err, errOutside) {
		return errors.New("it's outside this chat's folder")
	} else if err != nil {
		return err
	}
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return errors.New("the chat's folder isn't there any more")
	}
	dst, err := saveTarget(root, rel, false)
	if err != nil {
		return err
	}
	if other := caseTwin(dst); other != "" {
		return fmt.Errorf("there's `%s` beside it, whose name differs only in capitals", other)
	}
	if st, err := os.Lstat(dst); err == nil {
		if !st.Mode().IsRegular() {
			return errors.New("there's a folder or a link by that name")
		}
		old, err := os.ReadFile(dst)
		if err != nil {
			return errors.New("what's there can't be read")
		}
		j.base = bytesSum(old)
		// Written over only when this chat's model, or a job of its, left it as it is.
		if ts.wrote[strings.ToLower(rel)] != j.base {
			return errors.New("there's a file there already that you didn't write, or that has changed since: use another name")
		}
	}
	j.SaveAs, j.root = rel, root
	return nil
}

// start puts jobs in the queue and sees that it's worked through.
func (ej *engineJobs) start(ctx context.Context, jobs []*remoteJob) {
	ej.mu.Lock()
	defer ej.mu.Unlock()
	if ej.ctx == nil {
		ej.ctx = ctx
	}
	if ej.busy == nil {
		ej.busy = map[string]bool{}
	}
	if ej.changed == nil {
		ej.changed = make(chan struct{})
	}
	ej.jobs = append(ej.jobs, jobs...)
	ej.handOutLocked()
	if !ej.looping {
		ej.looping = true
		go ej.loop(ej.ctx, jobsTick)
	}
	ej.movedLocked()
}

// loop looks for free computers until every job is over.
func (ej *engineJobs) loop(ctx context.Context, tick time.Duration) {
	t := time.NewTicker(tick)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
		case <-t.C:
		}
		ej.mu.Lock()
		waiting := 0
		for _, j := range ej.jobs {
			if j.state == "waiting" && ctx.Err() != nil {
				j.state, j.why = "failed", "the reply was stopped"
			} else if j.state == "waiting" {
				waiting++
			}
		}
		if waiting > 0 {
			ej.handOutLocked()
		} else {
			ej.looping = false
			ej.movedLocked()
			ej.mu.Unlock()
			return
		}
		ej.mu.Unlock()
	}
}

// movedLocked tells whoever waits that a job moved on, and the line under the reply.
func (ej *engineJobs) movedLocked() {
	if ej.changed != nil {
		close(ej.changed)
	}
	ej.changed = make(chan struct{})
	line := ""
	if slices.ContainsFunc(ej.jobs, func(j *remoteJob) bool { return !j.over() }) {
		var ws []string
		for _, j := range ej.jobs {
			w := j.Name + " "
			switch j.state {
			case "running":
				w += "on " + j.device
			case "done":
				w += "✓"
			case "failed":
				w += "✗"
			default:
				w += "waiting"
			}
			ws = append(ws, w)
		}
		line = "Your other computers: " + strings.Join(ws, " · ")
	}
	if line != ej.said && ej.gen != nil {
		ej.gen.emit(genEvent{Type: "jobs", Reason: line})
	}
	ej.said = line
}

// handOutLocked gives each free computer a waiting job it can do: first the jobs that name
// their computer, then the rest, in order, the best free computer first.
func (ej *engineJobs) handOutLocked() {
	if ej.ctx.Err() != nil {
		return
	}
	ds := jobLenders(ej.app)
	if len(ds) == 0 {
		if ej.noneAt.IsZero() {
			ej.noneAt = time.Now()
		}
	} else {
		ej.noneAt = time.Time{}
	}
	gone := !ej.noneAt.IsZero() && time.Since(ej.noneAt) > jobsNoneFor
	for _, named := range []bool{true, false} {
		for _, j := range ej.jobs {
			if j.state != "waiting" || (j.Computer != "") != named {
				continue
			}
			best, top, could := -1, -1e18, false
			for i, d := range ds {
				if !j.fitsOn(d) {
					continue
				}
				could = true
				if ej.busy[d.ID] {
					continue
				}
				m, ok := deviceModel(d, j.Model)
				if j.Model == "" {
					m, ok = jobModel(d)
				}
				if !ok {
					continue
				}
				s := m.ParamsB*10 - eta(m)
				if d.Busy > 0 { // someone else's work there: only when nothing else is free
					s -= 1e6
				}
				if s > top {
					best, top = i, s
				}
			}
			switch {
			case best >= 0:
				ej.beginLocked(j, ds[best])
			case gone, !could && len(ds) > 0 && j.tries > 0:
				// No computer to wait for: the ones that could have failed it, or none is lending.
				j.state = "failed"
				if j.why == "" {
					j.why = "no computer was lending to do it"
				}
				ej.movedLocked()
			case !could && len(ds) > 0:
				if j.t0.IsZero() {
					j.t0 = time.Now()
				} else if time.Since(j.t0) > jobsNoneFor {
					j.state, j.why = "failed", "the computer it was for stopped lending"
					ej.movedLocked()
				}
			case could:
				j.t0 = time.Time{}
			}
		}
	}
}

func (ej *engineJobs) beginLocked(j *remoteJob, d DeviceView) {
	ctx, stop := context.WithTimeout(ej.ctx, jobTime)
	j.state, j.device, j.ran, j.stop, j.t0, j.why = "running", d.Name, j.Model, stop, time.Now(), ""
	j.tries++
	ej.busy[d.ID] = true
	m, ok := deviceModel(d, j.Model)
	if j.Model == "" {
		m, ok = jobModel(d)
	}
	ctxMax := 0
	if ok {
		ctxMax = m.CtxMax
	}
	go ej.do(ctx, j, d, ctxMax)
	ej.movedLocked()
}

// do has one computer do one job.
func (ej *engineJobs) do(ctx context.Context, j *remoteJob, d DeviceView, ctxMax int) {
	system := jobSystem
	if j.SaveAs != "" {
		system += fmt.Sprintf(jobSaveSystem, "`"+j.SaveAs+"`")
	}
	if words := j.Task + j.SaveAs; blenderTaskRe.MatchString(words) { // it runs here, in this computer's Blender
		system += ej.app.namesBlock(ctx, "blender", hydraPlan{}, "")
	}
	user := j.Task + j.Files
	est := estimateTokens(system + user)
	room := jobRoom
	if ctxMax > 0 {
		room = max(min(room, ctxMax-est), jobRoomLeast)
	}
	ej.mu.Lock()
	think := ""
	if j.noThink {
		think = "off"
	}
	ej.mu.Unlock()
	req := submitReq{Model: j.Model, Target: d.ID, NotHere: true, NoShift: true, Think: think,
		Messages: []ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}},
		NeedCtx:  est + room, Purpose: "A job " + ej.engine + " handed over: " + j.Name}
	var answer strings.Builder
	final := askRunPrompt(ej.app, ctx, req, func(ev genEvent) {
		switch ev.Type {
		case "assigned":
			ej.mu.Lock()
			j.ran = ev.Model
			ej.mu.Unlock()
		case "delta":
			answer.WriteString(ev.Content)
		case "replay":
			answer.Reset()
			answer.WriteString(ev.Content)
		}
	})
	text := strings.TrimSpace(answer.String())
	timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
	stopped := ctx.Err() != nil && !timedOut

	ej.mu.Lock()
	defer ej.mu.Unlock()
	j.stop()
	delete(ej.busy, d.ID)
	j.took = time.Since(j.t0)
	j.t0 = time.Time{}
	again := func(why string) {
		j.why = why
		if j.Computer == "" {
			j.not[d.ID] = true
		}
		if j.tries < jobTries && !timedOut {
			j.state = "waiting"
		} else {
			j.state = "failed"
		}
	}
	switch {
	case stopped:
		j.state, j.why = "failed", firstOf(j.why, "it was stopped")
	case final.Type == "cancelled":
		again(fmt.Sprintf("%s hadn't answered after %s", d.Name, durWords(jobTime)))
		if !timedOut {
			j.why = "it was stopped on " + d.Name
		}
	case final.Type == "error":
		again(strings.TrimSuffix(strings.TrimSpace(final.Error), "."))
	case text == "":
		// It only thought, or its window ran out first: asked once more with thinking off,
		// on the same computer.
		if !j.noThink && j.tries < jobTries {
			j.noThink, j.state, j.why = true, "waiting", d.Name+" answered with nothing"
		} else {
			again(d.Name + " answered with nothing")
		}
	default:
		j.state, j.answer, j.tokens, j.speed, j.cut = "done", text, final.Tokens, final.TokPerSec, final.DoneReason == "length"
		if j.SaveAs != "" {
			j.save(ej.app)
		}
	}
	ej.handOutLocked()
	if j.state == "waiting" && !ej.looping {
		ej.looping = true
		go ej.loop(ej.ctx, jobsTick)
	}
	ej.movedLocked()
}

// jobFileOf is the file in a job's answer, what it said around it, and what to mind.
func jobFileOf(answer, rel string) (body, around, note string, ok bool) {
	blocks := codeBlocks(answer)
	best, closed := -1, 0
	for i, b := range blocks {
		if !b.Closed {
			continue
		}
		closed++
		if best < 0 || len(b.Body) > len(blocks[best].Body) {
			best = i
		}
	}
	doc := false
	switch strings.ToLower(path.Ext(rel)) {
	case ".md", ".markdown", ".txt", ".rst", "":
		doc = true
	}
	if best >= 0 && !(doc && len(blocks[best].Body) < len(answer)/2) {
		b := blocks[best]
		if closed > 1 {
			note = fmt.Sprintf("its answer had %d code blocks, and the longest was saved", closed)
		}
		lines := strings.Split(answer, "\n")
		around = strings.TrimSpace(strings.Join(append(append([]string(nil), lines[:max(b.Start-1, 0)]...), lines[min(b.End+1, len(lines)):]...), "\n"))
		return strings.TrimRight(b.Body, "\n") + "\n", around, note, strings.TrimSpace(b.Body) != ""
	}
	if slices.ContainsFunc(blocks, func(b codeBlock) bool { return !b.Closed }) && !doc {
		return "", answer, "its code block never ended", false
	}
	if !doc {
		note = "it came without a code block, so its whole answer was saved: check that it's only the file"
	}
	return strings.TrimRight(answer, "\n") + "\n", "", note, true
}

// save puts the file a job wrote into the chat's folder (its state's lock is held).
func (j *remoteJob) save(app *App) {
	body, around, note, ok := jobFileOf(j.answer, j.SaveAs)
	if j.cut || !ok {
		j.note = "`" + j.SaveAs + "` wasn't saved: " + firstOf(map[bool]string{true: "the answer was cut off at its length limit"}[j.cut], note, "the answer held no file")
		return
	}
	data := []byte(body)
	rel := j.SaveAs
	dst, err := saveTarget(j.root, rel, true)
	if err == nil {
		now, rerr := os.ReadFile(dst)
		if rerr == nil && bytesSum(now) == j.base { // this chat's own, done again: the version before is kept, as write_file does
			_, err = (&toolSet{app: app}).keepVersion(j.root, rel, now)
		} else if !errors.Is(rerr, os.ErrNotExist) {
			// Something else was put there meanwhile: this goes beside it.
			ext := path.Ext(rel)
			stem := strings.TrimSuffix(rel, ext)
			for n := 2; ; n++ {
				rel = fmt.Sprintf("%s-%d%s", stem, n, ext)
				if dst, err = saveTarget(j.root, rel, true); err != nil {
					break
				}
				if _, lerr := os.Lstat(dst); errors.Is(lerr, os.ErrNotExist) {
					break
				}
			}
			note = strings.TrimPrefix(note+"; ", "; ") + "`" + j.SaveAs + "` had changed meanwhile, so it was saved beside it"
		}
	}
	if err == nil {
		err = writeSaved(dst, data, 0o644)
	}
	if err != nil {
		j.note = fmt.Sprintf("`%s` couldn't be saved: %v", j.SaveAs, err)
		return
	}
	j.saved, j.sum, j.lines, j.note, j.answer = rel, bytesSum(data), lineCount(data), note, around
}

// takeSaved tells the reply's tools of files jobs saved since the last call: the model's own
// now, and kept on this call for later replies (ToolCall.Saved).
func (ej *engineJobs) takeSaved(ts *toolSet) map[string]string {
	if ej == nil {
		return nil
	}
	ej.mu.Lock()
	defer ej.mu.Unlock()
	var out map[string]string
	for _, j := range ej.jobs {
		if j.saved == "" || j.told {
			continue
		}
		j.told = true
		if out == nil {
			out = map[string]string{}
		}
		out[j.saved] = j.sum
		if ts.wrote == nil {
			ts.wrote = map[string]string{}
		}
		ts.wrote[strings.ToLower(j.saved)] = j.sum
	}
	return out
}

// keepSaved puts files its jobs saved after its last call with that call, where the ones before are
// (ToolCall.Saved): the model's own for a later write, and among the chat's files.
func (gen *generation) keepSaved(files map[string]string) {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	for i := len(gen.rounds) - 1; i >= 0; i-- {
		n := len(gen.rounds[i].Calls)
		if n == 0 {
			continue
		}
		calls := append([]ToolCall(nil), gen.rounds[i].Calls...) // the round as it was sent is someone else's to read
		saved := map[string]string{}
		for _, m := range []map[string]string{calls[n-1].Saved, files} {
			for p, sum := range m {
				saved[p] = sum
			}
		}
		calls[n-1].Saved = saved
		gen.rounds[i].Calls = calls
		return
	}
}

// line says in a few words how a job is going.
func (j *remoteJob) line() string {
	who := j.device
	if j.ran != "" && who != "" {
		who = j.ran + " on " + j.device
	}
	switch j.state {
	case "running":
		s := fmt.Sprintf("%s: %s is working on it (%s so far)", j.Name, who, fmtDurShort(time.Since(j.t0)))
		if j.SaveAs != "" {
			s += ", to be saved as `" + j.SaveAs + "`"
		}
		return s
	case "failed":
		return fmt.Sprintf("%s: not done: %s", j.Name, j.why)
	case "done":
		s := fmt.Sprintf("%s: done by %s in %s", j.Name, who, fmtDurShort(j.took))
		if j.tokens > 0 {
			s += fmt.Sprintf(" (%s", countOf(j.tokens, "token", "tokens"))
			if j.speed > 0 {
				s += fmt.Sprintf(" at %.1f a second", j.speed)
			}
			s += ")"
		}
		if j.saved != "" {
			s += fmt.Sprintf(", saved as `%s` (%s)", j.saved, countOf(j.lines, "line", "lines"))
		} else if j.cut {
			s += ", cut off at its length limit"
		}
		if j.note != "" {
			s += "; " + j.note
		}
		return s
	}
	s := j.Name + ": waiting for "
	if j.ComputerWas != "" {
		s += j.ComputerWas
	} else {
		s += "a free computer"
	}
	if j.why != "" {
		s += " to try again (" + j.why + ")"
	}
	return s
}

func (ts *toolSet) jobResults(ctx context.Context, a toolArgs) (string, string, bool) {
	ej := ts.jobs
	if ej == nil {
		return "Chimera can't hand out jobs in this reply.", "Asked how jobs were going here", true
	}
	names, err := wordList(a.Names)
	if err != nil {
		return "names has to be a list of jobs' names.", "Couldn't read which jobs it asked about", true
	}
	ej.mu.Lock()
	var want []*remoteJob
	var unknown []string
	for _, n := range names {
		i := slices.IndexFunc(ej.jobs, func(j *remoteJob) bool { return strings.EqualFold(j.Name, strings.TrimSpace(n)) })
		if i < 0 {
			unknown = append(unknown, n)
		} else if !slices.Contains(want, ej.jobs[i]) {
			want = append(want, ej.jobs[i])
		}
	}
	if len(names) == 0 {
		want = append(want, ej.jobs...)
	}
	all := len(ej.jobs)
	ej.mu.Unlock()
	if all == 0 {
		return "No jobs were started in this reply: call start_jobs first.", "Asked for jobs' results before starting any", true
	}
	if len(unknown) > 0 {
		return fmt.Sprintf("There's no job called %s in this reply.", andList(unknown)), "Asked for a job there isn't", true
	}
	first := strings.EqualFold(strings.TrimSpace(a.WaitFor), "any")
	wait := time.Duration(math.Min(math.Max(float64(a.WaitSeconds), 0), jobsWaitMax) * float64(time.Second))
	t0 := time.Now()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for waiting := wait > 0; waiting; {
		ej.mu.Lock()
		over, fresh := 0, false
		for _, j := range want {
			if j.over() {
				over++
				fresh = fresh || !j.given
			}
		}
		changed := ej.changed
		ej.mu.Unlock()
		if over == len(want) || first && fresh {
			break
		}
		select {
		case <-changed:
		case <-timer.C:
			waiting = false
		case <-ctx.Done():
			waiting = false
		}
	}
	ej.mu.Lock()
	defer ej.mu.Unlock()
	var b strings.Builder
	over, answers := 0, 0
	for _, j := range want {
		if j.over() {
			over++
		}
		if j.state == "done" && j.answer != "" && (!j.given || len(names) > 0) {
			answers++
		}
	}
	fmt.Fprintf(&b, "%d of %s over.", over, countOf(len(want), "job is", "jobs are"))
	share := max((toolResultMax-4000)/max(answers, 1), jobAnswerLeast)
	for _, j := range want {
		b.WriteString("\n- " + j.line())
		if !j.over() {
			continue
		}
		show := j.state == "done" && j.answer != "" && (!j.given || len(names) > 0)
		if j.given && !show && j.answer != "" {
			b.WriteString(" (you've had its answer; ask for it by name to have it again)")
		}
		j.given = true
		if !show {
			continue
		}
		text, limit := j.answer, share
		if j.saved != "" {
			limit = min(limit, jobAroundMax)
			b.WriteString("\n  It said beside the file:")
		}
		if len(text) > limit {
			text = strings.ToValidUTF8(text[:limit], "") + fmt.Sprintf("\n[Chimera: cut here; it's %s in all]", countOf(len(j.answer), "character", "characters"))
		}
		fence := tickFence(text)
		b.WriteString("\n" + fence + "\n" + text + "\n" + fence)
	}
	switch {
	case over < len(want):
		b.WriteString("\nThe rest are still going: do more of your own part, or call job_results again with wait_seconds.")
	case slices.ContainsFunc(want, func(j *remoteJob) bool { return j.saved != "" }):
		b.WriteString("\nThe files are in the chat's folder, written by models that saw only their own job: run or read each one before you build on it, and fix small slips with edit_file.")
	default:
		b.WriteString("\nOther models wrote these from their own job alone: check them before you build on them.")
	}
	shown := fmt.Sprintf("Asked how the jobs are going: %d of %d done", over, len(want))
	if wait > 0 {
		shown = fmt.Sprintf("Waited %s for the jobs: %d of %d done", fmtDurShort(time.Since(t0)), over, len(want))
	}
	return capResult(b.String()), shown, false
}

// settle ends a reply's jobs once the engine has answered (or failed): those with a file to
// save are waited for, the rest stopped, since nothing reads their answers any more.
func (ej *engineJobs) settle(ctx context.Context, final genEvent) genEvent {
	ej.mu.Lock()
	if len(ej.jobs) == 0 {
		ej.mu.Unlock()
		return final
	}
	var dropped, late []string
	var waited []*remoteJob
	for _, j := range ej.jobs {
		switch {
		case j.over():
		case j.SaveAs == "" || ctx.Err() != nil:
			dropped = append(dropped, j.Name)
			if j.state == "waiting" {
				j.state = "failed"
			} else if j.stop != nil {
				j.stop()
			}
			j.why = "the reply was over"
		default:
			waited = append(waited, j)
		}
	}
	ej.movedLocked()
	if len(waited) > 0 && ej.gen != nil {
		ej.gen.emit(genEvent{Type: "status", Reason: "Waiting for the files your other computers are writing…"})
	}
	for slices.ContainsFunc(ej.jobs, func(j *remoteJob) bool { return !j.over() }) {
		changed := ej.changed
		ej.mu.Unlock()
		<-changed // Stop ends the jobs too: their context is the reply's
		ej.mu.Lock()
	}
	for _, j := range waited {
		if j.saved != "" {
			late = append(late, "`"+j.saved+"`")
		} else {
			late = append(late, fmt.Sprintf("%s (%s)", j.Name, firstOf(j.why, j.note, "nothing saved")))
		}
	}
	ej.movedLocked()
	ej.mu.Unlock()
	if files := ej.takeSaved(&toolSet{}); len(files) > 0 && ej.gen != nil {
		ej.gen.keepSaved(files)
	}
	if ej.gen != nil && ctx.Err() == nil {
		if len(late) > 0 {
			ej.gen.addNote("It answered before its other computers had finished, so it hasn't seen what came after: " + andList(late) + ".")
		}
		if len(dropped) > 0 {
			ej.gen.addNote("It answered without waiting for " + countOf(len(dropped), "job", "jobs") + " on your other computers, so Chimera stopped them: " + andList(dropped) + ".")
		}
	}
	if ctx.Err() != nil && final.Type == "done" {
		final.Type = "cancelled"
	}
	return final
}
