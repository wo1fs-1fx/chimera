package main

// The node is this computer's membership in a network: it sends heartbeats,
// and when you're Connected it lends your Ollama models by pulling work from
// the hub, SheepIt style. Disconnecting can either finish the current step
// first or stop right away (the hub hands that step to another device).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type runningStep struct {
	ID              string    `json:"id"`
	Model           string    `json:"model"`
	Purpose         string    `json:"purpose,omitempty"`
	Requester       string    `json:"requester"`
	RequesterDevice string    `json:"requester_device"`
	Started         time.Time `json:"started"`
	Tokens          int       `json:"tokens"`

	cancel     context.CancelFunc
	stopReason string // "disconnect" or "requester"
	engine     string // the lent engine it runs on (engines.go), or ""
	ollama     bool   // a chat on one of Ollama's models
}

type Node struct {
	app *App

	mu       sync.Mutex
	hubOK    bool
	hubErr   string
	snap     *NetSnapshot
	lastBeat time.Time
	downAt   time.Time // the first heartbeat of the run that hasn't reached the hub; zero when it answers
	refused  bool      // the hub answered that it doesn't know this computer's token (401)
	unknown  bool      // and it isn't this computer's network any more (findHubAgain): only its person can join it

	lending      bool
	draining     bool
	connecting   bool
	autoHelped   bool      // we connected this device to help the owner's long task
	taskAt       time.Time // when the hub last said that its owner has a long task
	handsOff     bool      // the person switched lending by hand since: that task doesn't switch it on again
	pausedReason string
	lendErr      string
	running      map[string]*runningStep
	usedModels   map[string]bool
	loopActive   bool
	pollCancel   context.CancelFunc
	own          bool      // a piece of this computer's own long task is on a model here the network doesn't get (hydra_here.go)
	ownFail      time.Time // when one last failed here
	handled      int       // how often lending was switched by hand (byHand)
	ranAt        time.Time // when a step of the network's last ended here

	wake    chan struct{}
	beatNow chan struct{}
	stirred chan struct{} // something here changed: the hub may want to hear it (pace.go)
	paused  nudge         // and so may the lending loop, while it's paused
	freeing int           // models let go after lending, under way (quitting.go)
	around  surroundings  // this computer's addresses, as its heartbeats last saw them
	beats   beats         // what it told the hub last, and what it was told (beat.go)
}

func NewNode(app *App) *Node {
	return &Node{
		app:        app,
		running:    map[string]*runningStep{},
		usedModels: map[string]bool{},
		wake:       make(chan struct{}, 1),
		beatNow:    make(chan struct{}, 1),
		stirred:    make(chan struct{}, 1),
	}
}

func signal1(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (n *Node) client() (*HubClient, error) {
	cfg := n.app.config()
	if !cfg.Joined() {
		return nil, errors.New("not in a network")
	}
	return NewHubClient(cfg.HubAddress, cfg.Token)
}

// ---------- membership ----------

func (n *Node) membershipLoop() {
	for {
		start := time.Now()
		n.heartbeat()
		n.app.load.turn.give()  // time to look how hard this computer works (load.go)
		if !n.waitBeat(start) { // pace.go
			return
		}
	}
}

func (n *Node) sharedModels() []ModelInfo {
	st := n.app.ollama.State()
	if st.Status != "running" {
		return nil
	}
	return n.sharedOf(n.app.annotate(st.Models))
}

// sharedOf are those of this computer's models that it shares, by what's known of them here (annotate).
func (n *Node) sharedOf(models []ModelInfo) []ModelInfo {
	cfg := n.app.config()
	var out []ModelInfo
	for _, m := range models {
		if cfg.IsUnshared(m.Name) || m.OverLimit {
			continue
		}
		if m.CanChat() && (m.Fits == "too_big" || m.Fault != "") {
			continue // it doesn't fit here, and isn't known to run well all the same; or it didn't work when it was tried (timing.go)
		}
		out = append(out, m)
	}
	return out
}

// runningModel says whether a step running here is using the model.
func (n *Node) runningModel(model string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, rs := range n.running {
		if normModel(rs.Model) == normModel(model) {
			return true
		}
	}
	return false
}

// lentModels is what this computer offers the network now: its shared Ollama
// models and the engines that engines.json lends. On a computer with a graphics
// card of its own (separateGPU), an engine that this computer uses itself has the
// card: then that engine alone is offered, if it's lent, and none of Ollama's
// models. One that's up only for other computers' steps gives way to the next
// one, whatever it needs, so everything stays offered (engine_giveway.go).
func (n *Node) lentModels() []ModelInfo {
	if n.app.cable.Holding() != "" {
		return nil // its memory holds a cable pair's layers (cable.go): nothing else fits beside them
	}
	if n.app.engines == nil {
		return n.sharedModels()
	}
	held := n.modelKeepers()
	engines := n.app.engines.Lent()
	var out []ModelInfo
	if len(held) == 0 {
		for _, m := range n.sharedModels() {
			if !hasModel(engines, m.Name) { // an engine by the same name answers for it
				out = append(out, m)
			}
		}
	}
	for _, e := range engines {
		if len(held) == 0 || holds(held, e.Name) {
			out = append(out, e)
		}
	}
	return out
}

// lentProfile is this computer's profile as the network sees it: while an engine
// has the GPU, the Heads that need it can't run here (gpu_heads.go). An idle one
// that gives way to them doesn't count (engine_giveway.go).
func (n *Node) lentProfile() DeviceProfile {
	p := n.app.profile()
	pauseLentHeads(&p, n.app.cable.Holding(), n.gpuKeepers(true))
	return p
}

// pauseLentHeads pauses the Heads the network can't have now. While a cable pair has this
// computer's memory (it holds the pair's layers, or runs the pair) every one is, as lentModels
// lends none of Ollama's models then, whether a Head says it needs the GPU or not: a Head made
// by hand rarely does (Dec 14 2026: FX1, holding the pair's layers, still offered Z-Image and
// Hunyuan3D, and FX2 its own Hunyuan3D Heads beside the pair). Else, while an engine has the
// GPU, those that need it are.
func pauseLentHeads(p *DeviceProfile, holding string, held []EngineSpec) {
	if holding != "" {
		pauseAllHeads(p, "it holds "+holding+"'s layers")
		return
	}
	for _, s := range held {
		if s.Pair != nil {
			pauseAllHeads(p, s.Name+" runs")
			return
		}
	}
	if len(held) > 0 {
		pauseGPUHeads(p, held[0].Name)
	}
}

func hasModel(models []ModelInfo, name string) bool {
	for _, m := range models {
		if normModel(m.Name) == normModel(name) {
			return true
		}
	}
	return false
}

func holds(held []EngineSpec, id string) bool {
	for _, s := range held {
		if s.ID == id {
			return true
		}
	}
	return false
}

// gpuHolders is the engines that have this computer's GPU: those that run or are
// starting, and those a step for the network is about to start. Only a graphics
// card with memory of its own is had that way (separateGPU): a Mac's is shared,
// so there none are, and Ollama's models go on being lent beside its engines.
func (n *Node) gpuHolders() []EngineSpec {
	if n.app.engines == nil {
		return nil
	}
	held := n.app.engines.Holding()
	if !n.app.separateGPU() {
		// A Mac's memory is shared, so its engines leave room for Ollama's models, but a cable
		// pair's takes most of it (cable_pair.go): while one runs, it has the memory as an engine
		// on a graphics card has the card.
		var pairs []EngineSpec
		for _, s := range held {
			if s.Pair != nil {
				pairs = append(pairs, s)
			}
		}
		return pairs
	}
	n.mu.Lock()
	var steps []string
	for _, rs := range n.running {
		if rs.engine != "" {
			steps = append(steps, rs.engine)
		}
	}
	n.mu.Unlock()
	for _, id := range steps {
		if s, ok := n.app.engines.Spec(id); ok && !holds(held, id) {
			held = append(held, s)
		}
	}
	return held
}

// nothingToLend is why this computer lends nothing now.
func (n *Node) nothingToLend() string {
	if h := n.app.cable.Holding(); h != "" {
		return "This computer's memory is holding " + h + "'s layers over the Thunderbolt cable, so your models are paused. Lending resumes when " + h + " lets them go."
	}
	if held := n.modelKeepers(); len(held) > 0 {
		return held[0].Name + " is running on this computer and has its GPU, so your Ollama models are paused. Lending resumes when it stops."
	}
	return "No shared models right now."
}

// lendsEngines says whether engines.json lends any engine.
func (n *Node) lendsEngines() bool {
	return n.app.engines != nil && len(n.app.engines.lentSpecs()) > 0
}

// offersOllama says whether a chat on this Ollama model may run here now.
func (n *Node) offersOllama(model string) bool {
	for _, m := range n.lentModels() {
		if !m.Engine && normModel(m.Name) == normModel(model) {
			return true
		}
	}
	return false
}

// ollamaRoom is the memory a step on one of this computer's Ollama models wants free: none for one
// that's loaded.
func (n *Node) ollamaRoom(model string) int64 {
	for _, m := range n.lentModels() {
		if !m.Engine && normModel(m.Name) == normModel(model) && !m.Loaded {
			return roomFor(m.SizeBytes)
		}
	}
	return 0
}

// ollamaSteps is how many steps this computer is running on Ollama for the network.
func (n *Node) ollamaSteps() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	k := 0
	for _, rs := range n.running {
		if rs.ollama {
			k++
		}
	}
	return k
}

// waitGPUWork waits until nothing else on this computer has the GPU that an engine
// that's starting needs (engines.go): the steps it runs for the network on Ollama,
// and the Heads running here that need the GPU (gpu_heads.go). waiting is told
// what's left each time that changes.
func (n *Node) waitGPUWork(ctx context.Context, waiting func(steps int, heads []string)) error {
	told := ""
	for {
		k, heads := n.ollamaSteps(), n.app.runningGPUHeads()
		if k == 0 && len(heads) == 0 {
			return nil
		}
		if now := fmt.Sprint(k, heads); now != told {
			told = now
			if waiting != nil {
				waiting(k, heads)
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (n *Node) heartbeat() {
	cfg := n.app.config()
	if !cfg.Joined() {
		n.mu.Lock()
		changed := n.hubOK || n.snap != nil || n.hubErr != ""
		n.hubOK, n.snap, n.hubErr = false, nil, ""
		n.downAt, n.refused, n.unknown = time.Time{}, false, false
		n.mu.Unlock()
		if changed {
			n.app.notify()
		}
		return
	}
	c, err := n.client()
	if err != nil {
		return
	}
	n.tell(cfg, c, n.says(cfg))
}

// says is what this computer tells the hub of itself.
func (n *Node) says(cfg Config) heartbeatReq {
	ost := n.app.ollama.State()
	sys := n.app.sysInfo()
	tests := cfg.RunTests && canSandbox()
	n.mu.Lock()
	hb := heartbeatReq{
		Name:          cfg.DeviceName,
		Lending:       n.lending && n.pausedReason == "",
		Draining:      n.draining,
		Slots:         cfg.MaxSlots,
		OllamaOK:      ost.Status == "running" && ost.Error == "", // answering and able to run models
		OllamaVersion: ost.Version,
		AppVersion:    Version,
		Built:         builtWords(),
		Platform:      runtime.GOOS + "/" + runtime.GOARCH,
		Can:           chimeraCan,
		RunTests:      tests,
		LendPlugins:   cfg.LendPlugins,
	}
	lending := n.lending && !n.draining
	n.mu.Unlock()
	hb.Models = n.lentModels()
	hb.Profile = n.lentProfile()
	hb.Cable, hb.Pairs = n.app.cable.Report()
	if hb.Load = n.app.load.Now(); hb.Load != nil {
		hb.Load.Timing = n.app.timing.lately()
	}
	hb.updateBeat, hb.eyesBeat = n.app.updates.beat(), n.app.eyes.beat()
	hb.GivesWay = lending && n.app.yours.waits() != ""                                                                       // its person's programs come first just now (yours.go)
	hb.LendsSoon = hb.GivesWay || n.app.lendSoon.Load() || n.app.updates.lendsAfter() || lending && ost.Status == "starting" // Ollama is on its way back
	if sys.OS != "" {
		hb.Info = &sys
	}
	return hb
}

// tell sends a heartbeat, and keeps the network as the hub answers it is.
func (n *Node) tell(cfg Config, c *HubClient, hb heartbeatReq) {
	watched := n.beats.watched.Load()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	snap, err := n.beats.exchange(ctx, c, hb, n.app.watching())
	cancel()
	if !watched && n.beats.watched.Load() {
		n.app.load.sooner.give() // somebody looks at the network's computers from now on
	}

	n.mu.Lock()
	wasOK, wasErr, wasSnap := n.hubOK, n.hubErr, n.snap
	if err != nil {
		var ae *apiError
		n.refused = errors.As(err, &ae) && ae.Status == 401
		n.unknown = n.unknown && n.refused
		if n.refused {
			n.hubErr = ae.Msg
		} else {
			n.hubErr = friendlyNetErr(err, "the hub ("+cfg.HubAddress+")")
		}
		n.hubOK = false
		if n.downAt.IsZero() {
			n.downAt = time.Now()
			n.app.hubWatch.give() // also when it was never reached since the start
		}
	} else {
		n.hubOK, n.hubErr = true, ""
		n.downAt, n.refused, n.unknown = time.Time{}, false, false
		n.snap = trialSees(snap, cfg.DeviceID)
		n.lastBeat = time.Now()
		if netChanged(cfg, snap.Network) {
			// The network's name, and its hub's id and addresses (hub_reach.go), kept with the
			// membership, if it's still the one this heartbeat went to.
			nw := snap.Network
			go n.app.updateConfig(func(c *Config) {
				if c.HubAddress != cfg.HubAddress || c.Token != cfg.Token {
					return
				}
				if nw.Name != "" {
					c.NetworkName = nw.Name
				}
				if nw.HubID != "" {
					c.HubID = nw.HubID
				}
				if len(nw.Addrs) > 0 {
					c.HubAddrs = nw.Addrs
				}
			})
		}
	}
	changed := n.hubOK != wasOK || n.hubErr != wasErr || n.snap != wasSnap
	if n.hubOK != wasOK {
		n.app.hubWatch.give()
		signal1(n.wake) // the lending loop, which waits longer and longer for a hub that doesn't answer
	}
	n.mu.Unlock()
	if err == nil && n.app.config().Token == cfg.Token { // (else it has left that network meanwhile)
		n.app.updates.heard(snap)
		n.app.eyes.heard(snap.Eyes)
		n.autoHelp(cfg, snap.OwnerBusy)
	}
	if changed {
		n.app.notifyPages()
	}
}

// netChanged says a heartbeat's view of the network differs from what this computer keeps:
// its name, its hub's id or its addresses (an older hub sends no addresses: those stay).
func netChanged(cfg Config, nw NetInfo) bool {
	if nw.Name != "" && nw.Name != cfg.NetworkName || nw.HubID != "" && nw.HubID != cfg.HubID {
		return true
	}
	if len(nw.Addrs) == 0 {
		return false
	}
	if len(nw.Addrs) != len(cfg.HubAddrs) {
		return true
	}
	for i := range nw.Addrs {
		if nw.Addrs[i] != cfg.HubAddrs[i] {
			return true
		}
	}
	return false
}

// hubDownFor is how long the network's hub hasn't answered this computer's heartbeats: 0
// once one does (or before the first fails).
func (n *Node) hubDownFor() time.Duration {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.downAt.IsZero() {
		return 0
	}
	return time.Since(n.downAt)
}

// hubReached says the last heartbeat reached the hub.
func (n *Node) hubReached() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.hubOK
}

// hubStrange keeps that the hub that answered so isn't this computer's any more (it was set up afresh, say):
// the page then says what the hub said, rather than that lending goes on once it's back.
func (n *Node) hubStrange() {
	n.mu.Lock()
	changed := n.refused && !n.unknown
	n.unknown = n.refused
	n.mu.Unlock()
	if changed {
		n.app.notify()
	}
}

// hubRefused says the hub answered the last heartbeat that it doesn't know this computer.
func (n *Node) hubRefused() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.refused
}

// taskOver is how long after a long task's last step the task counts as over: between two steps it may
// check what it has for a while.
var taskOver = 3 * time.Minute

// autoHelp connects this device to pitch in while its owner has a long task
// running, and stands it down again afterwards (only devices it pulled in).
func (n *Node) autoHelp(cfg Config, ownerBusy bool) {
	n.mu.Lock()
	if ownerBusy {
		n.taskAt = time.Now()
	} else if time.Since(n.taskAt) > taskOver {
		n.handsOff = false
	}
	lending, draining, connecting := n.lending, n.draining, n.connecting
	helped, handsOff := n.autoHelped, n.handsOff
	n.mu.Unlock()
	if !cfg.AutoHelp || n.app.updates.holding() {
		return
	}
	switch {
	case ownerBusy && !lending && !connecting && !handsOff && n.app.ollama.Running() && (len(n.sharedModels()) > 0 || n.lendsEngines()):
		n.mu.Lock()
		n.autoHelped = true
		n.mu.Unlock()
		go func() {
			if err := n.Connect(); err != nil {
				n.mu.Lock()
				n.autoHelped = false
				n.mu.Unlock()
			} else {
				log.Printf("Auto-connected to help with your big job")
			}
		}()
	case !ownerBusy && helped && lending && !draining:
		n.mu.Lock()
		n.autoHelped = false
		n.mu.Unlock()
		log.Printf("Your big job is done; standing down")
		n.Disconnect("finish")
	}
}

// ---------- lending ----------

func (n *Node) Lending() (lending, draining bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lending, n.draining
}

// byHand notes that the person switched lending on or off: Chimera's own tries to start it
// (lendAtStart) stop there, and a long task of theirs that's running leaves it as they had it (autoHelp).
func (n *Node) byHand() {
	n.mu.Lock()
	n.handled++
	n.autoHelped = false
	n.handsOff = time.Since(n.taskAt) < taskOver
	n.mu.Unlock()
	n.app.lendSoon.Store(false) // and how it was before counts no more (lendingWish)
	n.app.aloneLending.Store(false)
}

func (n *Node) handLent() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.handled
}

// Connect starts lending this computer's models. Ollama is required, unless
// engines.json lends an engine: if it isn't running we try to open it first.
func (n *Node) Connect() error {
	cfg := n.app.config()
	if !cfg.Joined() {
		return errors.New("Join or host a network first")
	}
	n.mu.Lock()
	if n.lending && !n.draining {
		n.mu.Unlock()
		return nil
	}
	if n.draining {
		// Changed their mind while finishing up: keep lending.
		n.draining = false
		n.mu.Unlock()
		n.app.noteRunning()
		n.app.notify()
		signal1(n.beatNow)
		n.ensureLoop()
		return nil
	}
	n.connecting = true
	n.lendErr = ""
	n.mu.Unlock()
	n.app.notify()

	fail := func(msg string) error {
		n.mu.Lock()
		n.connecting = false
		n.lendErr = msg
		n.mu.Unlock()
		n.app.notify()
		return errors.New(msg)
	}

	engines := n.lendsEngines() // an engine is lent without Ollama
	if !n.app.ollama.Running() {
		switch {
		case !cfg.AutoStartOllama:
			if !engines {
				return fail("Ollama isn't running. Open Ollama first, then Connect.")
			}
		default:
			if err := n.app.ollama.Start(30*time.Second, false); err != nil {
				if !engines {
					return fail(err.Error())
				}
				break
			}
			if len(n.app.ollama.State().Models) == 0 {
				time.Sleep(1200 * time.Millisecond) // let the model list load
				n.app.ollama.Refresh()
				time.Sleep(800 * time.Millisecond)
			}
		}
	}
	// Right after launch the hardware check (system_profiler on a Mac) may not
	// be done yet, and until it is every model looks too big to share.
	for i := 0; i < 40 && n.app.sysInfo().OS == ""; i++ {
		time.Sleep(250 * time.Millisecond)
	}
	if len(n.sharedModels()) == 0 && !engines {
		if len(n.app.ollama.State().Models) == 0 {
			if away := n.app.ollama.State().Away; away != "" {
				return fail("The folder your models are in isn't there now (" + away + "). Plug its drive in, then Connect.")
			}
			return fail("Ollama has no models yet. Download one under Models, then Connect.")
		}
		return fail("None of your models are shared. Turn one on under This computer (or raise your size limit).")
	}

	n.mu.Lock()
	n.connecting = false
	n.lending = true
	n.draining = false
	n.pausedReason = ""
	n.mu.Unlock()
	log.Printf("Connected: lending %d model(s)", len(n.lentModels()))
	n.app.timing.turn.give() // any that nobody has timed are (timing.go)
	n.app.noteRunning()
	n.app.notify()
	signal1(n.beatNow)
	n.ensureLoop()
	return nil
}

// Disconnect stops lending. mode "finish" lets running steps complete first;
// "now" stops them and the hub moves them to another device.
func (n *Node) Disconnect(mode string) {
	n.mu.Lock()
	if !n.lending {
		n.connecting = false
		n.mu.Unlock()
		return
	}
	if n.pollCancel != nil {
		n.pollCancel()
	}
	if mode == "finish" && len(n.running) > 0 {
		n.draining = true
		count := len(n.running)
		n.mu.Unlock()
		log.Printf("Disconnecting after %d running step(s) finish", count)
		n.app.noteRunning()
		n.app.notify()
		signal1(n.beatNow)
		signal1(n.wake)
		return
	}
	for _, rs := range n.running {
		rs.stopReason = "disconnect"
		rs.cancel()
	}
	n.lending = false
	n.draining = false
	n.pausedReason = ""
	n.mu.Unlock()
	log.Printf("Disconnected (%s)", mode)
	n.app.noteRunning()
	n.app.notify()
	signal1(n.beatNow)
	signal1(n.wake)
	n.freeSoon() // quitting.go
}

func (n *Node) finishDrain() {
	n.mu.Lock()
	if !n.draining {
		n.mu.Unlock()
		return
	}
	n.lending = false
	n.draining = false
	n.mu.Unlock()
	log.Printf("Finished the last step; disconnected")
	n.app.noteRunning()
	n.app.notify()
	signal1(n.beatNow)
	n.freeSoon()
}

func (n *Node) freeMemory() {
	if !n.app.config().FreeMemoryOnDisconnect {
		return
	}
	n.mu.Lock()
	used := n.usedModels
	n.usedModels = map[string]bool{}
	n.mu.Unlock()
	if len(used) == 0 {
		return
	}
	st := n.app.ollama.State()
	client := n.app.ollama.Client()
	for _, m := range st.Models {
		if m.Loaded && used[normModel(m.Name)] {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := client.Unload(ctx, m.Name); err == nil {
				log.Printf("Freed memory used by %s", m.Name)
			}
			cancel()
		}
	}
	n.app.ollama.Refresh()
}

func (n *Node) ensureLoop() {
	n.mu.Lock()
	if n.loopActive {
		n.mu.Unlock()
		signal1(n.wake)
		return
	}
	n.loopActive = true
	n.mu.Unlock()
	go n.lendLoop()
}

func (n *Node) waitWake(d time.Duration) {
	select {
	case <-n.wake:
	case <-time.After(d):
	case <-n.app.quit:
	}
}

func (n *Node) lendLoop() {
	backoff := time.Second
	for {
		select {
		case <-n.app.quit:
			return
		default:
		}
		cfg := n.app.config()
		n.mu.Lock()
		lending, draining := n.lending, n.draining
		free := cfg.MaxSlots - len(n.running)
		if n.own || n.app.ollama.places.waits() { // or Ollama is started again as soon as it has a quiet moment
			free = 0
		}
		running := len(n.running)
		n.loopActive = lending // under the same lock: whoever switches lending on from here on starts another loop
		n.mu.Unlock()

		if !lending {
			return
		}
		if draining {
			if running == 0 {
				n.finishDrain()
				continue // it may have been switched on again meanwhile
			}
			n.waitWake(time.Second)
			continue
		}
		if !n.app.ollama.Running() && !n.lendsEngines() {
			n.setPaused("Ollama stopped. Lending resumes when it's back.")
			n.waitChange() // pace.go
			continue
		}
		if !n.app.ollama.CanRun() && !n.lendsEngines() { // it answers but can't run models: the hub knows, and gives no work
			n.waitChange()
			continue
		}
		if len(n.lentModels()) == 0 {
			n.setPaused(n.nothingToLend())
			n.waitChange()
			continue
		}
		if why := n.app.yours.waits(); why != "" {
			n.setPaused(why)
			n.waitChange()
			continue
		}
		n.setPaused("")
		if free <= 0 {
			n.waitWake(2 * time.Second)
			continue
		}
		if n.app.yours.look(running) { // where a model can't stand still: what its person's programs want, between two steps (yours.go)
			continue
		}
		c, err := n.client()
		if err != nil {
			n.waitChange()
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		n.mu.Lock()
		n.pollCancel = cancel
		n.mu.Unlock()
		asked := time.Now()
		a, err := c.Poll(ctx, 25)
		calledOff := errors.Is(ctx.Err(), context.Canceled) // by a pause or Disconnect; after the next line it always says so
		cancel()
		n.mu.Lock()
		n.pollCancel = nil
		stillLending, own := n.lending && !n.draining, n.own
		n.mu.Unlock()

		if a != nil && (!stillLending || own) {
			// Arrived just as we were disconnecting, or began a piece of our own; hand it back.
			why := " is disconnecting"
			if stillLending {
				why = " is at work on its own long task"
			}
			fctx, fc := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.Fail(fctx, a.StepID, failReq{Error: n.app.config().DeviceName + why, Retryable: true})
			fc()
			continue
		}
		if err != nil {
			if calledOff {
				continue
			}
			var ae *apiError
			if errors.As(err, &ae) && ae.Status == 401 {
				n.setPaused(ae.Msg)
			}
			n.waitWake(backoff)
			signal1(n.beatNow) // it may be there again, started anew, and has to hear first what's lent here
			if backoff < 15*time.Second {
				backoff *= 2
			}
			continue
		}
		if backoff > time.Second { // it answers again: a hub that was started again hasn't heard what's lent here
			signal1(n.beatNow)
		}
		backoff = time.Second
		if a != nil {
			n.runStep(c, a)
		} else if time.Since(asked) < time.Second {
			n.waitWake(time.Second) // an older hub that has no use for this computer yet says so at once
		}
	}
}

func (n *Node) setPaused(reason string) {
	n.mu.Lock()
	changed := n.pausedReason != reason
	n.pausedReason = reason
	n.mu.Unlock()
	if changed {
		n.app.notify()
		signal1(n.beatNow)
	}
}

// stepOptions is what a chat step's Ollama gets as options: the step's own, its window (the
// one its model is loaded with, perhaps: stepTurn), and for a chat that stops at its window a
// cap at it (replyCap), which a hub from before replyCap doesn't send.
func stepOptions(a *Assignment, window int) map[string]any {
	opts := map[string]any{}
	for k, v := range a.Options {
		opts[k] = v
	}
	if window > 0 {
		opts["num_ctx"] = window
	}
	if a.NoShift {
		opts = withReplyCap(opts, min(window, a.NumCtx), a.Messages)
		if n, ok := optNumber(opts["num_predict"]); ok && window < a.NumCtx { // the hub's cap is for the window it gave
			opts["num_predict"] = min(int(n), replyCap(window, a.Messages))
		}
	}
	return opts
}

// stepTurn is what a chat step wants of the Ollama here (ollamaQueue.turn). Only a chat of this computer's own person goes
// there whatever is being used: whoever else asks waits outside, and hears so. For as long as it takes only what says that
// somebody waits for it (submitReq.Person): a finished reply that Remus is to read here mustn't wait for him without an end. And
// only a run's steps let what waits like that go first, a long task's and Hydra's (TaskWork) as well as a script's.
func (n *Node) stepTurn(a *Assignment, out *relay) queueTurn {
	here := n.app.config().DeviceName
	own := a.RequesterDevice == here
	t := queueTurn{model: a.Model, window: a.NumCtx, step: a.TaskWork || !own, person: a.Person, led: a.TaskWork || a.Led, says: func(waits bool) {
		if waits {
			out.waits(yoursWaits, queueWaits(here))
		} else {
			out.waits("", "Goes on")
		}
	}}
	if a.TaskWork && a.Answer > 0 {
		t.enough = enoughWindow(a.NumCtx, historyTokens(a.Messages)+a.Answer)
	}
	return t
}

func (n *Node) runStep(c *HubClient, a *Assignment) {
	ctx, cancel := context.WithCancel(context.Background())
	label := a.Model
	if a.Kind == "run_python" || a.Kind == "run_blender" {
		label = "a library test run"
	}
	if a.Kind == "run_plugin" {
		label = "the " + a.Plugin + " Head"
	}
	// A chat on a lent engine is that engine's from now: it has the GPU, so no more
	// of Ollama's steps come (lentModels), and it starts once those running finish.
	chat, engine := a.Kind == "" || a.Kind == "chat", ""
	if chat && n.app.engines != nil {
		if id, ok := n.app.engines.LentID(a.Model); ok {
			engine, label = id, n.app.engines.Name(id)
		}
	}
	rs := &runningStep{ID: a.StepID, Model: label, Purpose: a.Purpose, Requester: a.Requester, RequesterDevice: a.RequesterDevice, Started: time.Now(), cancel: cancel,
		engine: engine, ollama: chat && engine == ""}
	n.mu.Lock()
	n.running[a.StepID] = rs
	if a.Model != "" && rs.ollama {
		n.usedModels[normModel(a.Model)] = true
	}
	n.mu.Unlock()
	log.Printf("Running a step for %s (%s) on %s", a.Requester, a.RequesterDevice, label)
	n.app.notify()
	signal1(n.beatNow)

	go func() {
		defer func() {
			cancel()
			n.mu.Lock()
			delete(n.running, a.StepID)
			n.ranAt = time.Now()
			n.mu.Unlock()
			n.app.notify()
			signal1(n.beatNow)
			signal1(n.wake)
		}()

		out := &relay{c: c, id: a.StepID}
		if a.Kind == "run_plugin" {
			n.runPluginStep(ctx, cancel, c, a, rs)
			return
		}

		if a.Kind == "run_python" || a.Kind == "run_blender" {
			done := make(chan runResult, 1)
			go func() { done <- n.app.runScript(ctx, a.Kind, a.Script) }()
			var res runResult
		wait:
			for {
				select {
				case res = <-done:
					break wait
				case <-time.After(5 * time.Second):
					if out.post() { // the requester asked to stop: cancel the script
						cancel()
					}
				}
			}
			out.add(res.JSON(), "")
			_ = c.handIn(a.StepID, ChatStats{}, nil, out)
			log.Printf("Library test run finished: %s", res.Summary)
			return
		}

		handBack := func(why string) {
			fctx, fc := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.Fail(fctx, a.StepID, failReq{Error: why, Retryable: true})
			fc()
		}
		if rs.engine != "" {
			// Another engine that this computer uses itself keeps the GPU: the step was on its way
			// as that began.
			if kept := n.keptFrom(rs.engine); kept != "" {
				handBack(n.app.config().DeviceName + " is running " + kept + ", which has its GPU")
				return
			}
			n.runEngineStep(ctx, cancel, c, a, rs, out)
			return
		}
		began, stood := time.Now(), n.app.yours.begin(rs, out.waits) // the person's own programs go first (yours.go)

		notOffered := func() string {
			if n.offersOllama(a.Model) {
				return ""
			}
			if held := n.modelKeepers(); len(held) > 0 {
				return n.app.config().DeviceName + " is running " + held[0].Name + ", which has its GPU"
			}
			return a.Model + " isn't shared on " + n.app.config().DeviceName
		}
		if why := notOffered(); why != "" && (n.app.ollama.Running() || len(n.modelKeepers()) > 0) {
			stood()
			handBack(why)
			return
		}

		stopRelay, relayDone := n.relayUntil(out, rs, cancel)
		off := n.app.ollama.wakeFor(ctx, out.say) // it may have stopped as the step was on its way: one is started, as for a chat here
		// An engine another computer's step left idle stops first (engine_giveway.go). It counts as
		// an Ollama step meanwhile, so an engine that starts now waits for it (waitGPUWork).
		need := n.ollamaRoom(a.Model)
		n.app.engines.GiveWay(ctx, need, out.say)
		if need > 0 { // it isn't loaded: ComfyUI may hold the card since its last picture (gpu_letgo.go)
			n.app.comfyLetGo(ctx, out.say)
		}
		if why := notOffered(); why != "" && ctx.Err() == nil { // someone here took the GPU as it stopped
			if off != nil {
				why = n.app.config().DeviceName + ": " + offWords(off, "Ollama isn't running")
			}
			stood()
			close(stopRelay)
			<-relayDone
			handBack(why)
			return
		}
		place := n.app.ollama.queue.turn(ctx, n.stepTurn(a, out))
		if place == nil {
			stood()
			close(stopRelay)
			<-relayDone
			handBack(n.app.config().DeviceName + " has been busy with replies of its own for too long")
			return
		}
		turn := chatTurn{Options: stepOptions(a, place.window), Format: a.Format, KeepAlive: n.stepKeep(a), Think: a.Think, NoShift: a.NoShift, place: place}
		stats, err := n.app.ollama.Client().ChatStreamTurn(ctx, a.Model, a.Messages, turn, func(cs, ts string) {
			out.add(cs, ts)
			n.mu.Lock()
			rs.Tokens++
			n.mu.Unlock()
		})
		held := stood()
		stats.HeldMS = (held + place.outside).Milliseconds()
		close(stopRelay)
		<-relayDone

		n.mu.Lock()
		reason, toks := rs.stopReason, rs.Tokens
		n.mu.Unlock()
		fctx, fc := context.WithTimeout(context.Background(), 10*time.Second)
		defer fc()
		if err == nil {
			if hardlyHeld(held, time.Since(began)-place.outside) { // else it was slower than the model is
				n.app.perf.Record(a.Model, stats)
			}
			if cerr := c.handIn(a.StepID, stats, nil, out); cerr != nil {
				log.Printf("step %s: reporting completion: %v", a.StepID, cerr)
			}
			log.Printf("Finished a step for %s: %d tokens at %.1f tok/s", a.Requester, stats.EvalCount, stats.TokPerSec())
			return
		}
		switch reason {
		case "requester":
			out.post()
			_ = c.Fail(fctx, a.StepID, failReq{Error: "cancelled", Cancelled: true, ApproxTokens: toks})
		case "disconnect":
			_ = c.Fail(fctx, a.StepID, failReq{Error: n.app.config().DeviceName + " disconnected", Retryable: true})
		default:
			log.Printf("step %s failed: %v", a.StepID, err)
			n.app.ollama.RunFailed() // can Ollama still run models at all?
			_ = c.Fail(fctx, a.StepID, failReq{Error: n.app.config().DeviceName + ": " + err.Error(), Retryable: true})
		}
	}()
}

// relay sends what a chat step writes to the hub as it comes: the words since
// the last post, and a line on what it's doing when that changes (a lent engine
// starting, say), which the asker sees as it sees a Head's. A post that fails
// keeps its words for the next.
type relay struct {
	c  *HubClient
	id string

	mu                sync.Mutex
	content, thinking strings.Builder
	status, sent      string    // the line now, and the last one the hub got
	said              saidSoFar // the words it got
	over              bool      // it wants no more of them: the step ended there
	still             bool      // the model waits for this computer's own person (yours.go)
	beside            int       // how many replies the engine wrote at once since then, at most (engine_places.go)
	anew, told        int       // how often the step was begun anew (startOver), and how often of that the hub has heard
}

func (r *relay) add(content, thinking string) {
	r.mu.Lock()
	r.content.WriteString(content)
	r.thinking.WriteString(thinking)
	r.mu.Unlock()
}

// amid is how many replies the engine writes at once now, this step's among them.
func (r *relay) amid(replies int) {
	r.mu.Lock()
	r.beside = max(r.beside, replies)
	r.mu.Unlock()
}

// startOver takes back all the step has said: it's written from its start again. Only for a hub that can do that (canAnew).
func (r *relay) startOver() {
	r.mu.Lock()
	r.content.Reset()
	r.thinking.Reset()
	r.said = saidSoFar{}
	r.anew++
	r.mu.Unlock()
}

func (r *relay) say(status string) {
	r.mu.Lock()
	r.status = status
	r.mu.Unlock()
}

// waits is how the step tells that it gives way to the person's own programs here, and that it goes on.
func (r *relay) waits(how, words string) {
	r.mu.Lock()
	r.status, r.still = words, how == yoursWaits
	r.mu.Unlock()
}

// waiting says whether there's something the hub hasn't been sent.
func (r *relay) waiting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.over && (r.content.Len() > 0 || r.thinking.Len() > 0 || r.status != r.sent || r.anew > r.told)
}

// post sends it, and says whether the requester asked to stop.
func (r *relay) post() bool {
	r.mu.Lock()
	said, anew := r.said, r.anew
	p := progressReq{Content: strings.ToValidUTF8(r.content.String(), "\uFFFD"), Thinking: strings.ToValidUTF8(r.thinking.String(), "\uFFFD"), At: &said, Anew: anew > r.told} // (counted as they arrive)
	if r.status != r.sent {
		p.Status = r.status
	}
	p.Waits, p.Beside = r.still, r.beside
	r.content.Reset()
	r.thinking.Reset()
	r.beside = 0
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	stop, err := r.c.Report(ctx, r.id, p)
	r.mu.Lock()
	defer r.mu.Unlock()
	if err != nil {
		var ae *apiError
		r.over = errors.As(err, &ae)
	}
	if r.anew != anew { // begun anew as they were on their way: whether they came or not, they're void
		return err == nil && stop
	}
	if err != nil { // keep the words for the next try
		rest, restT := r.content.String(), r.thinking.String()
		r.content.Reset()
		r.thinking.Reset()
		r.content.WriteString(p.Content + rest)
		r.thinking.WriteString(p.Thinking + restT)
		r.beside = max(r.beside, p.Beside)
		return false
	}
	r.told = anew
	r.said.Content += len(p.Content)
	r.said.Thinking += len(p.Thinking)
	if p.Status != "" {
		r.sent = p.Status
	}
	return stop
}

// relayUntil posts what the step writes every 150 ms while there's something new,
// and at least once a second, so the hub knows it's alive, until stop is closed;
// done is closed once it has stopped. A requester who asks to stop cancels the step.
func (n *Node) relayUntil(out *relay, rs *runningStep, cancel context.CancelFunc) (stop, done chan struct{}) {
	stop, done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		tk := time.NewTicker(150 * time.Millisecond)
		defer tk.Stop()
		last := time.Now()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
			}
			if out.waiting() || time.Since(last) > time.Second {
				last = time.Now()
				if out.post() {
					n.mu.Lock()
					rs.stopReason = "requester"
					n.mu.Unlock()
					cancel()
					return
				}
			}
		}
	}()
	return stop, done
}

// runEngineStep has a lent engine answer a chat step for another computer. The
// engine starts if it isn't running (after the steps on Ollama here finish), its
// words and what it's doing go back as they come, and anything that goes wrong
// hands the step back to the hub, which tries another computer.
func (n *Node) runEngineStep(ctx context.Context, cancel context.CancelFunc, c *HubClient, a *Assignment, rs *runningStep, out *relay) {
	device := n.app.config().DeviceName
	run, why := n.engineRunFor(rs.engine, a)
	msgs := a.Messages
	if why == "" && stepImages(msgs) {
		spec, _ := n.app.engines.Spec(rs.engine)
		var err error
		if msgs, run.Shown, err = stepPictures(msgs, spec.visionMax()); err != nil {
			why = err.Error()
		}
	}
	stopRelay, relayDone := n.relayUntil(out, rs, cancel)
	stood := n.app.yours.begin(rs, out.waits)
	start := time.Now()
	var firstAt time.Time
	final := genEvent{Type: "error", Error: why}
	if why == "" {
		// Its words and what it's doing go to the hub. (A "replay" with words in it, a server sending
		// its thinking again as its answer, isn't taken back from there: it's rare. One with none is a
		// step that's written anew, engine_places.go.)
		final = n.app.engines.RunWith(ctx, rs.engine, msgs, run, func(ev genEvent) {
			switch ev.Type {
			case "status":
				out.say(ev.Reason)
			case "replay":
				if ev.Content+ev.Thinking == "" {
					out.startOver()
					firstAt = time.Time{}
					n.mu.Lock()
					rs.Tokens = 0
					n.mu.Unlock()
				}
			case "delta":
				if firstAt.IsZero() {
					firstAt = time.Now()
				}
				if ev.Beside > 1 {
					out.amid(ev.Beside)
				}
				out.add(ev.Content, ev.Thinking)
				n.mu.Lock()
				rs.Tokens++
				n.mu.Unlock()
			}
		})
	}
	held := stood()
	close(stopRelay)
	<-relayDone

	n.mu.Lock()
	reason, toks := rs.stopReason, rs.Tokens
	n.mu.Unlock()
	fctx, fc := context.WithTimeout(context.Background(), 10*time.Second)
	defer fc()
	switch {
	case final.Type == "done":
		stats := ChatStats{EvalCount: final.Tokens, PromptEvalCount: final.PromptTokens, DoneReason: final.DoneReason, Circles: final.Circles, TotalDuration: int64(time.Since(start)), HeldMS: held.Milliseconds()}
		switch {
		case final.TokPerSec > 0:
			stats.EvalDuration = int64(float64(final.Tokens) / final.TokPerSec * 1e9)
		case !firstAt.IsZero():
			stats.EvalDuration = int64(time.Since(firstAt)) // a server that doesn't time itself
		}
		if err := c.handIn(a.StepID, stats, nil, out); err != nil {
			log.Printf("step %s: reporting completion: %v", a.StepID, err)
		}
		log.Printf("Finished a step for %s on %s: %d tokens at %.1f tok/s", a.Requester, rs.Model, stats.EvalCount, stats.TokPerSec())
	case reason == "requester":
		out.post()
		_ = c.Fail(fctx, a.StepID, failReq{Error: "cancelled", Cancelled: true, ApproxTokens: toks})
	case reason == "disconnect":
		_ = c.Fail(fctx, a.StepID, failReq{Error: device + " disconnected", Retryable: true})
	default:
		msg := final.Error
		if final.Type == "cancelled" || msg == "" {
			msg = rs.Model + " was stopped there" // from its own chat, or Chimera quitting
		}
		log.Printf("step %s failed on %s: %s", a.StepID, rs.Model, msg)
		_ = c.Fail(fctx, a.StepID, failReq{Error: device + ": " + msg, Retryable: true})
	}
}

// engineRunFor is how an engine answers a step from the network: with the step's
// own messages (no note of Chimera's and no tools: those are for chats here, with
// their folders), its Thinking choice where the engine takes it, the asker's
// longest reply and sampling. why says why it can't take the step at all.
func (n *Node) engineRunFor(id string, a *Assignment) (run engineRun, why string) {
	spec, ok := n.app.engines.Spec(id)
	if !ok {
		return run, "that engine isn't in engines.json any more"
	}
	if len(a.Format) > 0 && string(a.Format) != "null" {
		return run, spec.Name + " can't be held to the answer format this step needs"
	}
	none := ""
	run = engineRun{Lent: true, Note: &none, NoTools: true, Window: a.NumCtx, Answer: a.Answer, Stays: !n.hubCan(canAnew)}
	if slices.Contains(spec.Thinking, a.Think) { // "off" or a level it has; else its own default
		run.Thinking = a.Think
	} else if a.TaskWork && a.Think == "" && len(spec.Thinking) > 0 {
		// A long task's step that names no Thinking goes with the engine's least: the step's
		// room is sized for its answer (Dec 14 2026: the FX2 + FX1 pair, thinking by default,
		// spent about 12,000 of a combine's 16,500 tokens thinking, and the game was cut off).
		run.Thinking = spec.Thinking[0]
		if slices.Contains(spec.Thinking, "off") {
			run.Thinking = "off"
		}
	}
	if v, ok := optNumber(a.Options["num_predict"]); ok && v > 0 {
		run.MaxTokens = int(v)
	}
	if run.Stays { // it can't be written anew, so it has all the room kept that it may ever need: an older hub says only that
		run.Answer = max(run.Answer, run.MaxTokens, a.NumCtx-historyTokens(a.Messages))
	}
	for _, k := range []string{"temperature", "top_p", "seed"} {
		if v, ok := optNumber(a.Options[k]); ok {
			if run.Sampling == nil {
				run.Sampling = map[string]any{}
			}
			run.Sampling[k] = v
		}
	}
	return run, ""
}

// optNumber is a number among a step's options, as JSON or Go left it.
func optNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

// runPluginStep runs a plugin for someone in the network: its progress goes
// back as status lines (every few seconds even when it says nothing, so the hub
// never thinks it stalled), and what it made goes back as files.
func (n *Node) runPluginStep(ctx context.Context, cancel context.CancelFunc, c *HubClient, a *Assignment, rs *runningStep) {
	// A Head that needs the GPU doesn't run while an engine has it. The hub stops
	// offering it then (lentProfile), but this step may have been on its way; it goes
	// back before reading its options, and runPlugin checks again as it starts.
	if p := n.app.tools.Plugin(a.Plugin); p != nil && p.Manifest.GPU {
		if why := n.app.gpuTaken(p.Manifest.Name); why != "" {
			fctx, fc := context.WithTimeout(context.Background(), 5*time.Second)
			_ = c.Fail(fctx, a.StepID, failReq{Error: why, Retryable: true})
			fc()
			return
		}
	}
	var smu sync.Mutex
	status, frac, dirty := "Starting the "+a.Plugin+" Head", 0.0, true
	post := func() {
		smu.Lock()
		msg, f := status, frac
		dirty = false
		smu.Unlock()
		pctx, pc := context.WithTimeout(context.Background(), 8*time.Second)
		defer pc()
		if stop, err := c.Status(pctx, a.StepID, msg, f); err == nil && stop {
			n.mu.Lock()
			rs.stopReason = "requester"
			n.mu.Unlock()
			cancel()
		}
	}
	stop := make(chan struct{})
	ticker := make(chan struct{})
	go func() {
		defer close(ticker)
		last := time.Time{}
		tk := time.NewTicker(time.Second)
		defer tk.Stop()
		for {
			select {
			case <-stop:
				return
			case <-tk.C:
			}
			smu.Lock()
			d := dirty
			smu.Unlock()
			if (d && time.Since(last) > time.Second) || time.Since(last) > 5*time.Second {
				last = time.Now()
				post()
			}
		}
	}()
	// The options come from the request here, with a model on this computer, so
	// the asker's own GPU stays out of it.
	own := sameOwner(a.Requester, n.app.config().Owner)
	if !own && !n.app.headLent(a.Plugin) { // an older hub doesn't know which Heads are kept back
		close(stop)
		<-ticker
		log.Printf("step %s: not running the %s plugin for %s: it isn't lent", a.StepID, a.Plugin, a.Requester)
		fctx, fc := context.WithTimeout(context.Background(), 30*time.Second)
		defer fc()
		_ = c.Fail(fctx, a.StepID, failReq{Error: n.app.config().DeviceName + " doesn't lend its " + a.Plugin + " Head.", Retryable: true})
		return
	}
	starting := status
	if p := n.app.tools.Plugin(a.Plugin); p != nil && p.needsRoom() {
		// An engine another computer's step left idle stops before a model here reads the options.
		n.app.engines.GiveWay(keepComfy(ctx, p), headRoom, func(msg string) {
			smu.Lock()
			status, dirty = msg, true
			smu.Unlock()
		})
	}
	input, note, took := n.app.withPluginOptions(ctx, a.Plugin, a.Input, own, func(msg string) {
		smu.Lock()
		status, dirty = msg, true
		smu.Unlock()
	})
	smu.Lock()
	if status != starting { // the options are read; the plugin itself starts now
		status, dirty = starting, true
	}
	smu.Unlock()
	if note != "" && ctx.Err() == nil {
		nctx, nc := context.WithTimeout(context.Background(), 8*time.Second)
		if stop, err := c.Note(nctx, a.StepID, note); err == nil && stop {
			n.mu.Lock()
			rs.stopReason = "requester"
			n.mu.Unlock()
			cancel()
		}
		nc()
	}
	res := n.app.runPlugin(ctx, a.StepID, a.Plugin, input, func(msg string, f float64) {
		smu.Lock()
		if msg != "" {
			status = msg
		}
		if f >= 0 {
			frac = f
		}
		dirty = true
		smu.Unlock()
	})
	close(stop)
	<-ticker

	n.mu.Lock()
	reason := rs.stopReason
	n.mu.Unlock()
	fctx, fc := context.WithTimeout(context.Background(), 60*time.Second)
	defer fc()
	switch {
	case res.OK:
		if res.Summary == "" {
			res.Summary = fmt.Sprintf("The %s Head made %s.", a.Plugin, plural(len(res.Files), "file"))
		}
		out := &relay{c: c, id: a.StepID}
		out.add(res.Summary, "")
		stats := ChatStats{TotalDuration: int64((res.Seconds + took.Seconds()) * 1e9)} // the options are part of the job
		if err := c.handIn(a.StepID, stats, res.Files, out); err != nil {
			log.Printf("step %s: reporting the plugin's result: %v", a.StepID, err)
			return
		}
		log.Printf("Finished the %s plugin for %s in %.0fs (%d file(s))", a.Plugin, a.Requester, res.Seconds, len(res.Files))
	case reason == "requester" || res.Cancelled && reason != "disconnect":
		_ = c.Fail(fctx, a.StepID, failReq{Error: "cancelled", Cancelled: true})
	case reason == "disconnect":
		_ = c.Fail(fctx, a.StepID, failReq{Error: n.app.config().DeviceName + " disconnected", Retryable: true})
	default:
		log.Printf("step %s: the %s plugin failed: %s", a.StepID, a.Plugin, res.Error)
		_ = c.Fail(fctx, a.StepID, failReq{Error: res.Error, Retryable: res.Retryable})
	}
}

// ---------- state for the interface ----------

type LendingView struct {
	State   string        `json:"state"` // disconnected, connecting, connected, draining, paused
	Reason  string        `json:"reason,omitempty"`
	Note    string        `json:"note,omitempty"` // connected, but lending only engines (lendNote)
	Error   string        `json:"error,omitempty"`
	Running []runningView `json:"running"`
	Shared  int           `json:"shared"`
}

type runningView struct {
	ID              string `json:"id"`
	Model           string `json:"model"`
	Purpose         string `json:"purpose,omitempty"`
	Requester       string `json:"requester"`
	RequesterDevice string `json:"requester_device"`
	Seconds         int    `json:"seconds"`
	Tokens          int    `json:"tokens"`
}

func (n *Node) view(ollamaUp bool) (LendingView, bool, string, *NetSnapshot) {
	var held, working, lent []EngineSpec
	if n.app.engines != nil {
		held, working, lent = n.modelKeepers(), n.gpuKeepers(true), n.app.engines.lentSpecs()
	}
	gpuHeads := len(working) > 0 && n.app.tools.hasGPUHeads()
	n.mu.Lock()
	defer n.mu.Unlock()
	v := LendingView{State: "disconnected", Error: n.lendErr, Running: []runningView{}}
	switch {
	case n.connecting:
		v.State = "connecting"
	case n.draining:
		v.State = "draining"
	case n.lending && !ollamaUp && len(lent) == 0:
		v.State, v.Reason = "paused", "Ollama stopped. Lending resumes when it's back."
	case n.lending && !n.hubOK && n.unknown:
		v.State, v.Reason = "paused", n.hubErr
	case n.lending && !n.hubOK && !n.downAt.IsZero(): // a heartbeat got no answer
		v.State, v.Reason = "paused", "Can't reach the network's host right now. Lending resumes when it's back."
	case n.lending && n.pausedReason != "":
		v.State, v.Reason = "paused", n.pausedReason
	case n.lending:
		v.State, v.Note = "connected", lendNote(held, lent, ollamaUp, gpuHeads)
		if v.Note == "" && gpuHeads { // at work for another computer: only the Heads wait for it
			v.Note = "While " + working[0].Name + " works for another computer it has the GPU, so the Heads that need the GPU wait until it's done."
		}
	}
	for _, rs := range n.running {
		v.Running = append(v.Running, runningView{
			ID: rs.ID, Model: rs.Model, Purpose: rs.Purpose, Requester: rs.Requester, RequesterDevice: rs.RequesterDevice,
			Seconds: int(time.Since(rs.Started).Seconds()), Tokens: rs.Tokens,
		})
	}
	return v, n.hubOK, n.hubErr, n.snap
}

// lendNote says why a computer that's lending offers only its engines now: one
// has the GPU, or Ollama isn't ready. "" when it offers everything it shares.
// gpuHeads says Heads that need the GPU are installed here: they pause too.
func lendNote(held, lent []EngineSpec, ollamaUp, gpuHeads bool) string {
	if len(held) > 0 && gpuHeads {
		return "While " + held[0].Name + " runs it has the GPU, so your Ollama models and the Heads that need the GPU are paused until it stops."
	}
	if len(held) > 0 {
		return "While " + held[0].Name + " runs it has the GPU, so your Ollama models are paused until it stops."
	}
	if !ollamaUp && len(lent) > 0 {
		names := make([]string, len(lent))
		for i, s := range lent {
			names[i] = s.Name
		}
		return "Ollama isn't ready, so only " + strings.Join(names, " and ") + " is lent."
	}
	return ""
}

// devices is the network's computers as the hub last reported them (nil before it has).
func (n *Node) devices() []DeviceView {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.snap == nil {
		return nil
	}
	return n.snap.Devices
}

// interruptPoll makes the lending loop re-check things right away, e.g.
// when Ollama stops.
func (n *Node) interruptPoll() {
	n.mu.Lock()
	if n.pollCancel != nil {
		n.pollCancel()
	}
	n.mu.Unlock()
	signal1(n.wake)
	signal1(n.beatNow)
}

func (n *Node) clearLendError() {
	n.mu.Lock()
	n.lendErr = ""
	n.mu.Unlock()
}
