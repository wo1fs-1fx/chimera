package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type App struct {
	dataDir        string
	uiPort         int
	hubPortFlag    int
	ollamaOverride string
	poolBusy       int32 // 1 while autoPool is running, so overlapping calls don't race each other

	cfgMu sync.Mutex
	cfg   Config

	stepsMu sync.Mutex
	steps   map[string]bool // what other computers are doing for this one now, by its id on the hub (callOffSteps)

	sysMu sync.Mutex
	sys   SysInfo

	ollama      *OllamaMonitor
	namesMu     sync.Mutex
	names       string // the Blender here's names
	namesOf     string // and which Blender that was
	node        *Node
	sessions    *SessionStore
	gens        *GenManager
	hydraGoing  sync.Map            // the chats whose run Chimera leads now (hydra_lead.go)
	hydraPlaces func(ModelInfo) int // how many answers at once a model gives here, as a test wants it; nil: as it is
	hydraLeadAs func(*hydraLead)    // a test gives every new lead its computers, and who speaks for them; nil: as they are
	// how long the phases of long runs take (long_run.go)
	runTimesOnce sync.Once
	runTimesAll  *runTimes
	runBringing  sync.Mutex // what a run made is on its way into its chat (long_run_made.go)
	// one set of characters is made at a time (characters.go)
	charactersTurn chan struct{}
	shelf          *Shelf // assets made before, to use again (shelf.go)
	// tests stand in their own Head steps and Blender finisher (assets_reply.go)
	assetSteps    assetHeadRunner
	assetFinisher func(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error)
	tasks         *TaskManager
	perf          *PerfStore
	jobPace       *JobPaceStore // what jobs take on each other computer (job_pace.go)
	tools         *ToolScanner
	engines       *EngineManager // models of this computer's own, outside Ollama (engines.go)
	gpuHeads      gpuHeadRuns    // the Heads running here that need the GPU (gpu_heads.go)
	comfyWork     comfyAtWork    // and those that work in the person's own ComfyUI (gpu_letgo.go)
	drives        *DriveManager  // drives and stripes for engines' models (drives.go)
	previews      previewStore   // pages from chats, shown sandboxed (api_chat.go)
	diagrams      diagramDrawer  // diagrams in chats (diagram.go)
	memory        *MemoryStore   // your memory, which new chats start with (memory.go, chat_notes.go)
	skills        *SkillStore    // tested starting points models pull from (skills.go)
	styles        *StyleStore    // the style lab's rounds and grades (styles.go)
	docs          *DocStore      // the person's documents, indexed for chats to answer from (docs.go)
	assetTools    *AssetTools    // installs of the picture and 3D tools game assets use (asset_tools.go)
	ssd           ssdProgram     // InferSSD inside Chimera, for models bigger than the memory (ssd_program.go; nil: this build has none)
	bigs          *BigModels     // those models: here, or on their way (bigmodels.go)
	pulls         *modelPulls    // models on their way into Ollama (pulls.go)
	eyes          *eyesWork      // models' vision files (eyes.go)
	pdfCounts     sync.Map       // PDFs' pages, by path, size and time (pdfPageCount)
	phones        *PhoneManager  // phones paired to use Chimera over Wi-Fi (phone.go)
	cable         *CableManager  // computers joined by a Thunderbolt cable, running one model as one (cable.go)
	edit3d        *Edit3D        // a chat's 3D models edited by hand, in Chimera3D Studio (edit3d.go)
	updates       *Updater       // newer Chimeras, for this computer and its network (update.go)
	comfy         *ComfyUI       // Chimera's own ComfyUI, for the Heads that make 3D models through it (comfy.go)
	load          loadMeter      // how hard this computer is working (load.go)
	yours         *yoursFirst    // its person's own programs go first (yours.go)
	timing        modelTimer     // how fast each model is here (timing.go)
	grants        *GrantStore    // what models may do without asking, in every chat (permit.go)
	hubWatch      nudge          // tells staleHubWatch that the network, or the way to it, changed (pace.go)
	hubMoved      atomic.Bool    // this computer slept or is on another network: the hub is looked for at once
	commands      commandStore   // commands models left running: servers (command_left.go)
	scriptPy      scriptPython   // Chimera's own Python for scripts (script_python.go)
	reminders     reminderStore  // the computer tool's reminders (reminders.go)
	askPics       askPictures    // pictures in open questions (ask_picture.go)
	deskNow       deskCans       // which of a new chat's tools can work here, as the page last asked (engine_tools_desk.go)
	toolsNow      toolsKept      // and what a model in Ollama would get of them (ollama_tools_chat.go)
	apps          *AppStore      // the person's other apps a model may use as tools (apps.go)
	programs      *ProgramStore  // open programs reached through a server of their own: Blender (programs.go)

	muxOnce sync.Once
	mux     *http.ServeMux // the interface's routes, shared by the local and phone listeners

	hubMu  sync.Mutex
	hub    *Hub
	hubErr string

	helper helperShare // the helper model: shared as a host, fetched from the host (helper_share.go)

	subMu sync.Mutex
	subs  map[chan struct{}]struct{}
	revs  revs     // what changed of all that a window asks for by itself (revs.go)
	live  liveFeed // and the state, in the parts that changed (live.go)

	// This process as the one that runs here (instance.go, shell.go, resume.go, work.go).
	holdsFolder  bool         // it holds the data folder's lock and writes running.json (main does; tests don't)
	shell        *shellLine   // the window program that started it, if one did
	own          ownWindow    // the one on Linux, which runs beside it (linux_window.go)
	resume       *resumeState // what the copy it took the place of was doing
	runMu        sync.Mutex
	runNote      runFile      // running.json as last written
	alone        atomic.Bool  // its window program has gone: it's finishing up
	aloneLending atomic.Bool  // and it was lending then
	lendSoon     atomic.Bool  // it's about to start lending (lendAtStart)
	windows      atomic.Int32 // windows on this computer that show it (a phone's isn't counted)
	wayMu        sync.Mutex
	way          map[int]string // long requests under way (underWay)
	wayNext      int

	quit     chan struct{}
	quitOnce sync.Once
	quitWhy  string // set before quit closes

	windowTook atomic.Bool // the window has what the one before left (live_left.go)
}

func NewApp(dataDir string, uiPort, hubPort int, ollamaURL string) *App {
	a := &App{
		dataDir:        dataDir,
		uiPort:         uiPort,
		hubPortFlag:    hubPort,
		ollamaOverride: ollamaURL,
		subs:           map[chan struct{}]struct{}{},
		quit:           make(chan struct{}),
	}
	a.cfg = loadConfig(dataDir)
	keepOwnChromeIn(dataDir) // asset_tools_chrome.go
	if hubPort != 0 {
		a.cfg.HostPort = hubPort
	}
	url := a.cfg.OllamaURL
	if ollamaURL != "" {
		url = ollamaURL
	}
	a.ollama = NewOllamaMonitor(a, url)
	a.node, a.yours = NewNode(a), &yoursFirst{app: a}
	a.sessions = NewSessionStore(dataDir)
	a.sessions.revs = &a.revs
	a.gens = NewGenManager(a)
	a.charactersTurn = make(chan struct{}, 1)
	a.shelf = newShelf(dataDir)
	a.shelf.revs = &a.revs
	a.tasks = NewTaskManager(a)
	a.perf = NewPerfStore(dataDir)
	a.jobPace = NewJobPaceStore(dataDir)
	a.tools = NewToolScanner(a)
	a.ssd = NewInferSSD(a, dataDir)
	a.cable = NewCableManager(a, dataDir)
	a.bigs = NewBigModels(a, dataDir)
	a.pulls, a.eyes = &modelPulls{app: a}, &eyesWork{app: a}
	a.engines = NewEngineManager(a, dataDir)
	a.drives = NewDriveManager(a, dataDir)
	a.memory = NewMemoryStore(dataDir)
	a.skills = NewSkillStore(a, dataDir)
	a.styles = NewStyleStore(dataDir)
	a.styles.revs = &a.revs
	a.docs = NewDocStore(a, dataDir)
	a.assetTools = NewAssetTools(a)
	a.comfy = NewComfyUI(a)
	a.phones = newPhoneManager(a)
	a.edit3d = NewEdit3D(a, dataDir)
	a.grants = NewGrantStore(dataDir)
	a.updates = NewUpdater(a)
	a.apps = NewAppStore(a, dataDir)
	a.programs = NewProgramStore(dataDir)
	a.programs.own.app = a
	_ = saveConfig(dataDir, a.cfg)
	return a
}

// skillIndexFor is the list of skills an engine's chat with this tool set starts with
// (none without a store): from set 5, the skills that ask for assets too.
func (a *App) skillIndexFor(set int) []string {
	if a == nil || a.skills == nil {
		return nil
	}
	return a.skills.IndexLinesFor(set)
}

func (a *App) Start() {
	go func() {
		s := detectSysInfo()
		if path := os.Getenv("CHIMERA_SYSINFO"); path != "" { // for testing: pretend to be other hardware
			if b, err := os.ReadFile(path); err == nil {
				_ = json.Unmarshal(b, &s)
			}
		}
		a.sysMu.Lock()
		a.sys = s
		a.sysMu.Unlock()
		a.updateConfig(func(c *Config) {
			if !c.DefaultsApplied {
				c.MaxModelGB = defaultLendLimitGB(s)
				c.DefaultsApplied = true
			}
		})
		log.Printf("This computer: %s %s, %s, %.0f GB RAM", s.OS, s.OSVersion, s.Chip, s.RAMGB)
		a.notify()
	}()
	go a.ollama.loop()
	// Chimera's own Heads that belong here (heads_builtin.go: Mixxer's, on a Mac with Mixxer)
	// go into the heads folder before the first look for Heads.
	installBuiltinHeads(a.dataDir)
	go a.tools.loop()
	if a.holdsFolder {
		go a.sweepChromesSoon() // what older copies' hidden Chromes left behind (chromes.go)
		a.ssdStart()            // and what one that was killed left of a big model's run (inferssd_engine.go)
		a.comfy.clearLeft()     // and of a 3D model it was making: the picture (comfy.go)
	}
	a.phones.sync() // Settings → Your phone: the listener for paired phones, if it's on
	a.cable.Start() // a Thunderbolt cable to another computer: its listener, and the computer at the other end
	go a.engines.idleLoop()
	a.bigs.Start() // big models whose download wasn't done go on
	a.apps.Start() // the person's other apps, for the tools a chat starts with (apps.go)
	// Chimera's own skills into the skills folder, then each skill not tested as it is
	// now tested in a hidden Chrome, a little after start (skills.go, skills_check.go).
	a.skills.installBuiltins()
	go a.skills.checkLoop(20 * time.Second)
	// The Heads the picture and 3D installs put in, brought up to date once the first scan
	// has found Python (asset_tools.go).
	time.AfterFunc(15*time.Second, a.assetTools.UpdateHeads)
	go a.updates.Start()
	time.AfterFunc(time.Minute, a.tidyCommandCache)
	time.AfterFunc(time.Minute, func() { sweepParts(filepath.Join(a.dataDir, "downloads")) }) // half downloads nobody went on with
	go a.remindLoop()
	go a.node.membershipLoop()
	go a.loadLoop()
	go a.timingLoop()
	go a.staleHubWatch()

	cfg := a.config()
	if cfg.Hosting {
		if err := a.startHosting(); err != nil {
			log.Printf("couldn't start hosting: %v", err)
		}
	}
	// Lending: as "connect on launch" says, unless this copy takes another's place: then as that
	// one was (resume.go).
	lend := cfg.ConnectOnLaunch
	if a.resume != nil {
		lend = a.resume.Lending
	}
	if lend && cfg.Joined() {
		a.lendSoon.Store(true)
		go a.lendAtStart(a.resume != nil)
	}
	// Not in a network and not hosting: get into the pool on our own — a baked
	// or configured pool address first (works across networks), then the local
	// Wi-Fi, electing a host if nobody is hosting yet.
	if !cfg.Joined() && !cfg.Hosting {
		go a.autoPool()
	}
}

// autoPool joins the shared pool with no setup: a pool address if there is one,
// otherwise a host found on the Wi-Fi, otherwise it becomes the host.
//
// Every stage is best-effort and racy — a host we elect may clash with another
// fresh device, and a discovery sweep can miss a host that announced a moment
// later — so this is a bounded retry loop. A device that loses the host race
// (or whose first sweep came up empty) comes back around and joins the winner
// instead of giving up, so no device is ever left orphaned outside the pool.
func (a *App) autoPool() {
	if keepsToItself() { // scripted tests drive host/join themselves
		return
	}
	if !atomic.CompareAndSwapInt32(&a.poolBusy, 0, 1) {
		return // already running
	}
	defer atomic.StoreInt32(&a.poolBusy, 0)
	time.Sleep(2 * time.Second)
	a.ensureOwner()

	for attempt := 0; attempt < 8; attempt++ {
		if a.config().Joined() || a.config().Hosting {
			return
		}

		// 1. A pool hub (any network). Open pools accept a code-less join.
		if addr := a.config().pool(); addr != "" {
			cfg := a.config()
			if err := a.joinNetwork(addr, cfg.Invite, cfg.Owner, cfg.DeviceName); err == nil {
				log.Printf("Auto-joined the pool at %s", addr)
				a.lendIfWanted()
				return
			}
		}

		// 2. A host already up on the local Wi-Fi.
		a.discoverAndMaybeJoin(true)
		if a.config().Joined() {
			a.lendIfWanted()
			return
		}

		// 3. Nobody is hosting here: wait a random moment (so two fresh devices
		// don't both grab it), look once more, then host the pool ourselves.
		time.Sleep(time.Duration(300+randInt(1500)) * time.Millisecond)
		a.discoverAndMaybeJoin(true)
		if a.config().Joined() {
			a.lendIfWanted()
			return
		}
		log.Printf("No pool found on this network; hosting one")
		if err := a.startHostingWith(true); err != nil {
			// Almost always means another device won the host race a moment ago
			// and its hub is already up. Loop back and join it.
			log.Printf("auto-host: %v; looking for a pool to join instead", err)
			time.Sleep(time.Duration(500+randInt(1500)) * time.Millisecond)
			continue
		}
		a.lendIfWanted()
		// If another open host turns out to exist, mergeLoop (started by
		// startHosting) folds the two pools into one.
		return
	}
	log.Printf("auto-pool: couldn't join or host after several tries; open the Network tab to connect manually")
}

// lendIfWanted starts lending our spare capacity if the person left that on.
func (a *App) lendIfWanted() {
	if a.config().ConnectOnLaunch {
		go func() { _ = a.node.Connect() }()
	}
}

// ensureOwner gives this computer a name for credits if it doesn't have one, so
// joining or hosting never stalls waiting for the person to type it.
func (a *App) ensureOwner() {
	if strings.TrimSpace(a.config().Owner) == "" {
		a.updateConfig(func(c *Config) {
			if strings.TrimSpace(c.DeviceName) != "" {
				c.Owner = c.DeviceName
			} else {
				c.Owner = friendlyComputerName()
			}
		})
	}
}

// mergeLoop keeps an open host from sitting next to another open host on the
// same network. Every so often it looks around; if it finds an open host that
// outranks this one (see outranks), it steps down and joins it, so two people
// who both opened Chimera — or a laptop that woke up later — end up in one pool
// rather than two. Closed hosts (invite code required) are left alone, in both
// directions. It stops when this hub stops.
func (a *App) mergeLoop(h *Hub) {
	for h.waitMerge() { // pace.go
		a.hubMu.Lock()
		cur := a.hub
		a.hubMu.Unlock()
		if cur != h {
			return // stopped, or replaced
		}
		if !h.AutoJoin() {
			continue // a private pool: never merged
		}
		me := h.Standing()
		n := pickMergeTarget(me, discoverNetworks(1200*time.Millisecond, me.ID))
		if n == nil {
			continue
		}
		log.Printf("Another open pool (%s, %d online) outranks this one; stepping down to join it", n.Name, n.Members)
		a.stopHosting()
		cfg := a.config()
		if err := a.joinNetwork(n.Address, n.Invite, cfg.Owner, cfg.DeviceName); err != nil {
			// Couldn't reach it after stepping down — don't sit orphaned. Take
			// hosting back; the next sweep will try again.
			log.Printf("merge join failed (%v); resuming hosting", err)
			if herr := a.startHostingWith(!me.Chosen); herr != nil {
				log.Printf("resume hosting: %v", herr)
			}
			return // the resumed hub starts its own mergeLoop
		}
		a.lendIfWanted()
		return
	}
}

// pickMergeTarget returns the open host this one should step down for — the
// best-ranked open host that outranks us — or nil to keep hosting. With every
// host able to see every other, exactly one (the top-ranked) keeps hosting and
// all the rest join it directly, with no chains through middle hosts.
func pickMergeTarget(me hostStanding, nets []DiscoveredNet) *DiscoveredNet {
	var best *DiscoveredNet
	for i := range nets {
		n := nets[i]
		if n.SameApp || !n.AutoJoin || n.HubID == "" || n.Invite == "" {
			continue
		}
		them := hostStanding{ID: n.HubID, Chosen: n.Chosen, Members: n.Members, Since: n.Since}
		if !outranks(them, me) {
			continue
		}
		if best == nil || outranks(them, hostStanding{ID: best.HubID, Chosen: best.Chosen, Members: best.Members, Since: best.Since}) {
			best = &nets[i]
		}
	}
	return best
}

// staleHubWatch keeps this computer in its network and makes sure "not in the pool" is
// never where a device rests. In a network it doesn't host, it moves to the hub's Tailscale
// address when both computers have Tailscale (preferTailscale), and when the hub hasn't
// answered for a while it looks for it at its other addresses, the pool address and on
// this Wi-Fi, again every half-minute, later every two (findHubAgain, hub_reach.go): it never leaves the
// network or hosts one of its own for that. A device that's neither in a network nor
// hosting (its launch-time attempt failed, or the person left one) retries autoPool every
// half-minute.
func (a *App) staleHubWatch() {
	var lastFix, lastLook, lastTailscale time.Time
	said := false                                                    // "can't reach it, staying in it" logged since it was last reached
	for a.waitWatch(a.watchRest(lastFix, lastLook, lastTailscale)) { // pace.go
		if a.hubMoved.Swap(false) {
			lastLook, lastTailscale = time.Time{}, time.Time{}
		}
		cfg := a.config()
		if !cfg.Joined() && !cfg.Hosting {
			if time.Since(lastFix) >= autoPoolEvery {
				lastFix = time.Now()
				go a.autoPool() // bounded, and a no-op if one is already running
			}
			continue
		}
		if cfg.Hosting {
			continue
		}
		down := a.node.hubDownFor()
		if down == 0 {
			said = false
			if time.Since(lastTailscale) >= tailscaleEvery && a.node.hubReached() {
				lastTailscale = time.Now()
				a.preferTailscale(cfg)
			}
			continue
		}
		if down < hubLookAfter || time.Since(lastLook) < lookPace(down) {
			continue
		}
		lastLook = time.Now()
		if !said {
			log.Printf("Haven't reached the hub at %s for %s; looking for it at its other addresses", cfg.HubAddress, down.Round(time.Second))
		}
		a.findHubAgain(cfg, &said)
	}
}

// Shutdown stops everything, as Chimera quits. What's being written is kept first; then the parts
// that take their time to stop (an engine has 20 seconds) stop side by side. The hub goes last: the
// other parts still tell it what they give back.
func (a *App) Shutdown() {
	a.hydraQuits(shutdownKeepsWait)   // a run gives out nothing more, and its reply has what's done
	a.tasks.CancelAll()               // a long task keeps its best result so far
	a.gens.StopAll(shutdownKeepsWait) // and a reply what it has written
	a.tasks.waitKept(shutdownKeepsWait)
	a.callOffSteps()
	a.node.Disconnect("now")
	a.drives.StopAll()     // a model being copied: its part files go
	a.assetTools.StopAll() // an install: what it downloaded stays for the next one
	a.stopHydra()          // and Hydra 1.0's download: the same (helper_github.go)
	a.bigs.StopAll()       // a big model's download goes on from where it is next time
	a.pulls.StopAll()      // so does one into Ollama
	a.eyes.StopAll()       // and a vision file
	var wg sync.WaitGroup
	for _, stop := range []func(){
		// What's typed in a window that closes with it (update_window.go).
		a.updates.lastWords,
		a.phones.stop,
		a.engines.StopAll, // they hold a lot of memory: never leave one running
		a.cable.Stop,      // a layer server held for a computer at the other end of a cable, and the listeners
		a.edit3d.Stop,     // Chimera3D Studio's server, if a model was edited
		// Chimera's own Ollama, now that nothing here asks it for anything (ollama_builtin.go).
		a.ollama.builtin.stop,
		// An install puts away what it was in the middle of (asset_tools.go).
		a.assetTools.waitStopped,
		a.programs.Stop,   // the servers beside other programs
		a.stopChromes,     // the hidden ones that check pages
		a.comfy.Stop,      // ComfyUI, if a 3D model was made lately
		a.stopAllCommands, // servers models left running
		a.stopTiming,      // a model that's being timed: it may be tried again (timing.go)
	} {
		wg.Add(1)
		go func() { defer wg.Done(); stop() }()
	}
	wg.Wait()
	a.node.waitGivenBack(2 * time.Second)
	a.hubMu.Lock()
	if a.hub != nil {
		a.hub.Stop()
	}
	a.hubMu.Unlock()
}

// How long quitting waits for the replies and tasks it stopped to be in their chats.
const shutdownKeepsWait = 3 * time.Second

func (a *App) Quit() { a.QuitFor("asked") }

// QuitFor quits Chimera and says why: asked, newer, update, signal or alone (running.json's Ended).
func (a *App) QuitFor(why string) {
	a.quitOnce.Do(func() {
		a.quitWhy = a.updates.endsFor(why)
		close(a.quit)
	})
}

func (a *App) config() Config {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	c := a.cfg
	c.Unshared = append([]string(nil), a.cfg.Unshared...)
	return c
}

func (a *App) updateConfig(fn func(*Config)) Config {
	a.cfgMu.Lock()
	fn(&a.cfg)
	c := a.cfg
	err := saveConfig(a.dataDir, a.cfg)
	a.cfgMu.Unlock()
	if err != nil {
		log.Printf("saving settings: %v", err)
	}
	a.hubWatch.give()
	a.notify()
	return c
}

func (a *App) sysInfo() SysInfo {
	a.sysMu.Lock()
	defer a.sysMu.Unlock()
	return a.sys
}

// ---------- change notifications for the interface ----------

func (a *App) notify() {
	if a.node != nil {
		signal1(a.node.stirred) // the network may want to hear it (pace.go)
		a.node.paused.give()
	}
	a.notifyPages()
}

// notifyPages tells the open pages alone: what the network just said isn't news to it.
func (a *App) notifyPages() {
	a.subMu.Lock()
	defer a.subMu.Unlock()
	for ch := range a.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (a *App) subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	a.subMu.Lock()
	a.subs[ch] = struct{}{}
	a.subMu.Unlock()
	a.looked()      // pace.go
	a.ollama.Kick() // it may not have been looked at for a while (nextLook)
	return ch
}

func (a *App) unsubscribe(ch chan struct{}) {
	a.subMu.Lock()
	delete(a.subs, ch)
	a.subMu.Unlock()
}

// ---------- networks ----------

func (a *App) joinNetwork(address, invite, owner, deviceName string) error {
	owner = strings.TrimSpace(owner)
	deviceName = strings.TrimSpace(deviceName)
	if owner == "" {
		return errors.New("enter your name (it's how friends see your credits)")
	}
	if deviceName == "" {
		return errors.New("give this computer a name")
	}
	c, err := NewHubClient(address, "")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err := c.Ping(ctx); err != nil {
		return errors.New(friendlyNetErr(err, address))
	}
	cfg := a.config()
	resp, err := c.Join(ctx, joinReq{
		Invite: invite, DeviceID: cfg.DeviceID, DeviceName: deviceName, Owner: owner,
		Info: a.sysInfo(), AppVersion: Version, Proto: hubProto,
	})
	if err != nil {
		return errors.New(friendlyNetErr(err, address))
	}
	if a.node != nil {
		a.node.Disconnect("now")
	}
	another := false
	a.updateConfig(func(c *Config) {
		if another = resp.HubID == "" || resp.HubID != c.HubID; another {
			c.HubAddrs = nil // another network's addresses (the heartbeat brings this one's)
		}
		c.HubAddress = strings.TrimSpace(address)
		c.Invite = invite
		c.Token = resp.Token
		c.NetworkName = resp.NetworkName
		c.HubID = resp.HubID
		c.Owner = owner
		c.DeviceName = deviceName
		c.SetupDone = true
	})
	if another {
		a.updates.leftNetwork()
		a.eyes.leftNetwork()
	}
	log.Printf("Joined network %q at %s", resp.NetworkName, address)
	signal1(a.node.beatNow)
	return nil
}

func (a *App) leaveNetwork() {
	a.node.byHand()  // lending ends with it, also where an update or the start would take it up again
	a.callOffSteps() // while the hub still knows this computer
	a.node.Disconnect("now")
	cfg := a.config()
	if cfg.Joined() {
		if c, err := NewHubClient(cfg.HubAddress, cfg.Token); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			_ = c.Leave(ctx)
			cancel()
		}
	}
	a.updateConfig(func(c *Config) { c.leaveNet() })
	a.updates.leftNetwork()
	a.eyes.leftNetwork()
	a.stopHosting()
	signal1(a.node.beatNow)
}

// startHosting hosts because the person asked (or hosting was on last time).
func (a *App) startHosting() error { return a.startHostingWith(false) }

// startHostingWith hosts the pool; elected says auto-pool picked this computer
// rather than the person, which decides who gives way when two open hosts meet.
func (a *App) startHostingWith(elected bool) error {
	cfg := a.config()
	if strings.TrimSpace(cfg.Owner) == "" {
		return errors.New("enter your name first")
	}
	a.hubMu.Lock()
	var started *Hub
	if a.hub == nil {
		h := NewHub(filepath.Join(a.dataDir, "hub.json"), cfg.HostPort)
		h.EnsureName(cfg.Owner + "'s network")
		h.FollowName(cfg.DeviceName)
		h.EnsureOwner(cfg.Owner)
		h.EnsureAutoJoin(cfg.AutoJoin)
		h.SetElected(elected)
		h.SetHelperSource(a.sharedHelper) // hand out this computer's Hydra 1.0
		h.SetUpdates(cfg.DeviceID, a.updates.store, a.updates.ready, a.updates.mayTake, a.updates.Look)
		if err := h.Start(); err != nil {
			a.hubErr = err.Error()
			a.hubMu.Unlock()
			a.notify()
			return err
		}
		a.hub = h
		started = h
	}
	h := a.hub
	a.hubErr = ""
	a.hubMu.Unlock()
	if started != nil {
		go a.mergeLoop(started)
	}

	a.updateConfig(func(c *Config) { c.Hosting = true })
	// The host's own Chimera joins its hub like everyone else.
	local := fmt.Sprintf("127.0.0.1:%d", h.Port())
	if cfg.HubAddress != local || !cfg.Joined() {
		if err := a.joinNetwork(local, h.Invite(), cfg.Owner, cfg.DeviceName); err != nil {
			if !hubAnswers(local) { // it listens, but another program has the port at this address
				log.Printf("hub: this computer can't reach its own network at %s: %v", local, err)
				return fmt.Errorf("another program on this computer uses port %d too, so nobody can reach a network hosted here. Close it, then try again", h.Port())
			}
			return err
		}
	}
	a.notify()
	return nil
}

// inOwnNetwork says whether the network this computer is in is the one it hosts.
func (a *App) inOwnNetwork() bool {
	a.hubMu.Lock()
	h := a.hub
	a.hubMu.Unlock()
	return h != nil && h.HubID() == a.config().HubID
}

// hubAnswers says whether a Chimera's hub answers at an address.
func hubAnswers(address string) bool {
	c, err := NewHubClient(address, "")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	_, err = c.Ping(ctx)
	return err == nil
}

func (a *App) stopHosting() {
	a.hubMu.Lock()
	h := a.hub
	a.hub = nil
	a.hubMu.Unlock()
	if h == nil {
		a.updateConfig(func(c *Config) { c.Hosting = false })
		return
	}
	cfg := a.config()
	if cfg.HubAddress == fmt.Sprintf("127.0.0.1:%d", h.Port()) {
		a.node.Disconnect("now")
		a.updateConfig(func(c *Config) { c.leaveNet() })
		a.updates.leftNetwork()
		a.eyes.leftNetwork()
	}
	h.Stop()
	a.updateConfig(func(c *Config) { c.Hosting = false })
}

func (a *App) hostingView() HostingView {
	a.hubMu.Lock()
	h := a.hub
	errMsg := a.hubErr
	a.hubMu.Unlock()
	cfg := a.config()
	v := HostingView{Enabled: h != nil, Port: cfg.HostPort, Error: errMsg}
	if h != nil {
		v.Invite = h.Invite()
		v.Name = h.Name()
		v.Port = h.Port()
		v.Addresses = localAddresses()
	}
	return v
}
