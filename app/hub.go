package main

// The hub is the network's switchboard. One person hosts it; everyone's
// Chimera connects to it. It tracks who is online and what they lend, hands
// out work to the device that should finish it soonest, relays the streamed
// answers back, keeps the credit ledger, tracks what the network is waiting
// for, and runs the shared library (see library.go). It never stores prompts
// beyond the life of a step.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	hubProto = 1
	// TESTING: everyone starts with a million credits so credits never get in
	// the way while we try things out. Set back to 100 before real use.
	starterCredits   = 1_000_000.0
	starterMigration = 1 // bump when starterCredits changes and existing owners should be topped up
	offlineAfter     = 15 * time.Second
	ackAfter         = 20 * time.Second // assigned but never picked up
	stallAfter       = 30 * time.Second // running but silent
	maxAttempts      = 3
	// From this version the computer running a Head reads its options from the
	// request; older ones run the Head on its defaults when the asker leaves them out.
	optionsOnWorkerSince = "0.6.1"
	softFloor            = -50.0
	queueTimeout         = 20 * time.Minute
	recentKeep           = 60
	ledgerKeep           = 2000
	demandWindow         = time.Hour
	libraryBigWait       = 10 * time.Minute // library jobs wait this long for the biggest model
	discoveryPort        = 7479             // UDP: devices find hosts on the same network here
)

type hubDevice struct {
	ID     string    `json:"id"`
	Token  string    `json:"token"`
	Owner  string    `json:"owner"`
	Name   string    `json:"name"`
	Joined time.Time `json:"joined"`
	Info   SysInfo   `json:"info"`
	// Local is the hosting computer itself (it joined over loopback). Only it
	// reviews the library and only it may test-run library scripts.
	Local bool `json:"local"`
	// Upd is its build, and how an update to a newer one goes (update_hub.go).
	Upd *deviceUpdate `json:"update,omitempty"`
	// EyesOrder is the host's word to it to add its models' vision files, and eyes what it says of them (eyes_net.go).
	EyesOrder *EyesOrder `json:"eyes_order,omitempty"`
	eyes      *EyesStatus

	lastSeen    time.Time
	online      bool
	lending     bool
	draining    bool
	lendsSoon   bool // it lends again in a moment (heartbeatReq.LendsSoon)
	givesWay    bool // its person's own programs come first just now (heartbeatReq.GivesWay)
	slots       int
	ollamaOK    bool
	ollamaVer   string
	models      []ModelInfo
	appVer      string
	appBuilt    string // when its build was made
	platform    string // darwin/arm64, linux/amd64, windows/amd64
	profile     DeviceProfile
	runTests    bool
	lendPlugins bool     // its owner lets the network run its plugins
	can         []string // what its build does that older ones don't (chimeraCan)
	cable       []CableLink
	pairs       []PairView
	load        *Load // how hard it's working, by its last heartbeat (load.go); nil: it doesn't say
	lastWork    time.Time
	lastHead    time.Time // when a Head last finished there for the network
	ownCPU      float64   // how busy its processor was with its own work, at ownAt (load.go's ownWorkLocked)
	ownAt       time.Time
	beat        *hubBeat // the last exchange with it (beat.go); nil for an older build
}

func (d *hubDevice) hasTool(id string) bool {
	for _, t := range d.profile.Tools {
		if t.ID == id && t.Have {
			return true
		}
	}
	return false
}

// usable says whether the device can run model m now. An engine it lends runs
// outside Ollama (engines.go), so a computer whose Ollama isn't ready may still
// lend one.
func (d *hubDevice) usable(m ModelInfo) bool { return m.Engine || d.ollamaOK }

// serving says whether the device can run anything: Ollama is ready, or it lends an engine.
func (d *hubDevice) serving() bool {
	if d.ollamaOK {
		return true
	}
	for _, m := range d.models {
		if m.Engine {
			return true
		}
	}
	return false
}

// lendsEngine says whether the device lends an engine by this name.
func (d *hubDevice) lendsEngine(name string) bool {
	for _, m := range d.models {
		if m.Engine && name != "" && normModel(m.Name) == normModel(name) {
			return true
		}
	}
	return false
}

// plugin returns what the device says about one of its plugins.
func (d *hubDevice) plugin(id string) (PluginInfo, bool) {
	for _, p := range d.profile.Plugins {
		if p.ID == id {
			return p, p.Have
		}
	}
	return PluginInfo{}, false
}

type LedgerTx struct {
	At     time.Time `json:"at"`
	From   string    `json:"from"`
	To     string    `json:"to"`
	Amount float64   `json:"amount"`
	Note   string    `json:"note"`
	StepID string    `json:"step_id,omitempty"`
}

type StepSummary struct {
	ID              string    `json:"id"`
	At              time.Time `json:"at"`
	Requester       string    `json:"requester"`
	RequesterDevice string    `json:"requester_device"`
	RequesterID     string    `json:"requester_id"`
	Worker          string    `json:"worker"`
	WorkerDevice    string    `json:"worker_device"`
	WorkerID        string    `json:"worker_id"`
	Model           string    `json:"model"`
	Purpose         string    `json:"purpose,omitempty"`
	Tokens          int       `json:"tokens"`
	PromptTokens    int       `json:"prompt_tokens"`
	TokPerSec       float64   `json:"tok_s"`
	WaitSec         float64   `json:"wait_s"`
	Credits         float64   `json:"credits"`
	Free            bool      `json:"free"`
	Status          string    `json:"status"`
	Error           string    `json:"error,omitempty"`
}

type hubState struct {
	HubID    string                `json:"hub_id"`
	Name     string                `json:"name"`
	NameOwn  bool                  `json:"name_own,omitempty"` // given by the person (SetName): it doesn't follow the host's computer name
	Invite   string                `json:"invite"`
	Owner    string                `json:"owner"` // who hosts; reviews the library
	Created  time.Time             `json:"created"`
	Devices  map[string]*hubDevice `json:"devices"`
	Balances map[string]float64    `json:"balances"`
	Owners   map[string]string     `json:"owners"` // owner key -> display name
	Ledger   []LedgerTx            `json:"ledger"`
	Recent   []StepSummary         `json:"recent"`
	// How long a lending device must sit idle before it helps check the library.
	VerifyIdleMin int `json:"verify_idle_min"`
	// Which starter-credit grant has been applied (for one-time top-ups).
	StarterMigration int `json:"starter_migration"`
	// Let devices on the same network join automatically (no code/IP typed).
	AutoJoin bool `json:"auto_join"`
	// Seconds a long task's worker step really takes, by computer and model.
	WorkerSecs map[string]float64 `json:"worker_secs,omitempty"`
}

type hubEvent struct {
	Type       string     `json:"type"`             // queued, assigned, delta, requeued, done, error, cancelled
	Device     string     `json:"device,omitempty"` // with requeued: this one goes on with it, from its start again (anewLocked)
	DeviceName string     `json:"device_name,omitempty"`
	Owner      string     `json:"owner,omitempty"`
	Model      string     `json:"model,omitempty"`
	Content    string     `json:"content,omitempty"`
	Thinking   string     `json:"thinking,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	Error      string     `json:"error,omitempty"`
	Stats      *ChatStats `json:"stats,omitempty"`
	Credits    float64    `json:"credits,omitempty"`
	Free       bool       `json:"free,omitempty"`
	Position   int        `json:"position,omitempty"`
	Fraction   float64    `json:"fraction,omitempty"` // status: how far a plugin step is, 0..1
	File       *StepFile  `json:"file,omitempty"`     // file: something a plugin step made
	Beside     int        `json:"beside,omitempty"`   // delta: progressReq.Beside
}

type hubStep struct {
	ID             string
	RequesterID    string
	RequesterOwner string
	RequesterName  string
	Model          string // requested; "" means pick automatically
	RunModel       string // what actually ran
	Target         string // device id or ""
	Private        bool
	Messages       []ChatMessage
	Options        map[string]any
	Prefer         string   // "", "largest", "fastest", "worker" (a long task's step: see hub_workers.go), "part" (a pile's: partScoreLocked)
	PreferModel    string   // a computer with this model gets the step first (the helper); else Prefer decides
	NeedCaps       []string // e.g. vision
	NeedCtx        int      // tokens of context the step needs
	Format         json.RawMessage
	KeepAlive      string // how long the worker's Ollama keeps the model after it ("" is its usual 15 minutes)
	Kind           string // chat (default), run_python, run_blender, run_plugin
	Script         string
	Plugin         string          // run_plugin: which plugin
	Input          json.RawMessage // run_plugin: its input
	Files          []StepFile      // run_plugin: what it made
	StatusMsg      string          // run_plugin: what it's doing now
	Fraction       float64
	Note           string  // the worker's line for the asker (a Head's options it read; a Thinking choice it can't pass on)
	optionsLeft    bool    // run_plugin: the input has no options, for the worker to read (0.6.1 and newer)
	Think          string  // a chat's Thinking choice (submitReq.Think)
	NoShift        bool    // a chat stops when its window is full (submitReq.NoShift)
	Answer         int     // the room for its answer (submitReq.Answer; 0: what NeedCtx leaves)
	Purpose        string  // shown to the worker
	Internal       bool    // made by the hub itself (library jobs); free
	HostOnly       bool    // only the hosting computer may run it (library review)
	TaskWork       bool    // part of a Hydra long task (for owner auto-help)
	Person         bool    // somebody sent it and waits for it (submitReq.Person)
	Led            bool    // or it's a step of a run (submitReq.Led)
	TaskID         string  // which long task, to spread its steps
	likely         float64 // how many tokens a step takes, as far as the hub knew when it was first weighed (stepTokensLocked)
	onDone         func(h *Hub, st *hubStep)

	Status       string // queued, assigned, running, done, failed, cancelled
	Assigned     string
	Attempts     int
	Exclude      map[string]bool
	Created      time.Time
	AssignedAt   time.Time
	LastProgress time.Time
	Finished     time.Time
	unrunnable   time.Time
	stillAt      time.Time // since when it stands still for its computer's own person (movesOnLocked), zero while it works
	placeAt      time.Time // when it last waited for a place, and not for a computer (waitsForPlaceLocked), or came back from one
	gaveUp       string    // why the computer that had it last hasn't any more (requeueLocked)
	Text         strings.Builder
	Thinking     strings.Builder
	Stats        ChatStats
	Credits      float64
	Free         bool
	Err          string
	CancelReq    bool

	subs map[chan hubEvent]struct{}
}

type waiter struct {
	deviceID string
	ch       chan *hubStep
}

// dropWaiterLocked has a computer's wait for work end now: it asks again if it still lends. Its heartbeat from just
// before it began to can come after its first poll, and that poll would go on for 25 s with nobody to give it a step.
func (h *Hub) dropWaiterLocked(id string) {
	if wt := h.waiters[id]; wt != nil {
		delete(h.waiters, id)
		close(wt.ch)
	}
}

type demandEvent struct {
	At    time.Time
	Model string // "" = any model
	Caps  []string
	Unmet bool
	Wait  float64 // seconds from submit to assignment; -1 if not assigned yet
}

type Hub struct {
	path string
	port int
	srv  *http.Server

	mu      sync.Mutex
	elected bool // hosting because auto-pool picked us, not because the person chose it
	st      hubState
	tokens  map[string]string // token -> device id
	steps   map[string]*hubStep
	queue   []*hubStep
	waiters map[string]*waiter
	demand  []demandEvent
	lib     *library
	dirty   bool
	unsaved unsaved
	stop    chan struct{}
	running bool
	rest    hubRest // when its own loops look next (pace.go)

	disco net.PacketConn // UDP discovery listener

	helperSource  func() *HelperOffer // the helper model this host hands out (helper_share.go)
	helperSending int                 // computers it's being sent to now
	upd           hubUpdates          // a newer Chimera this host hands out (update_hub.go)

	// The ways its computers can reach this hub, which it tells them with every heartbeat
	// (NetInfo.Addrs, hub_reach.go): this computer's Tailscale and home-network addresses,
	// looked at again every half-minute. addrsHere is hubAddrsHere for real hubs.
	addrsHere func() []HubAddr
	addrs     []HubAddr
	addrsAt   time.Time
}

func NewHub(path string, port int) *Hub {
	h := &Hub{
		path:    path,
		port:    port,
		tokens:  map[string]string{},
		steps:   map[string]*hubStep{},
		waiters: map[string]*waiter{},
	}
	h.addrsHere = func() []HubAddr { return hubAddrsHere(h.port) }
	readOrLast(path, &h.st)
	if h.st.HubID == "" {
		h.st.HubID = randomID(6)
		h.st.Invite = randomInvite()
		h.st.Name = "Chimera network"
		h.st.Created = time.Now()
		h.dirty = true
	}
	if h.st.Devices == nil {
		h.st.Devices = map[string]*hubDevice{}
	}
	if h.st.Balances == nil {
		h.st.Balances = map[string]float64{}
	}
	if h.st.Owners == nil {
		h.st.Owners = map[string]string{}
	}
	if h.st.VerifyIdleMin == 0 {
		h.st.VerifyIdleMin = 10
	}
	// One-time top-up when the starter amount changes, so people who already
	// joined get the new balance too (used for the 1,000,000 testing grant).
	if h.st.StarterMigration < starterMigration {
		for key := range h.st.Owners {
			if h.st.Balances[key] < starterCredits {
				h.st.Balances[key] = starterCredits
			}
		}
		h.st.StarterMigration = starterMigration
		h.dirty = true
	}
	for id, d := range h.st.Devices {
		if d.Token != "" {
			h.tokens[d.Token] = id
		}
		d.slots = 1
	}
	h.lib = loadLibrary(filepath.Join(filepath.Dir(path), "library.json"))
	return h
}

func (h *Hub) Invite() string { h.mu.Lock(); defer h.mu.Unlock(); return h.st.Invite }
func (h *Hub) HubID() string  { h.mu.Lock(); defer h.mu.Unlock(); return h.st.HubID }
func (h *Hub) AutoJoin() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.st.AutoJoin }

// SetElected records that this computer chose to host on its own (auto-pool),
// rather than the person starting it or it being restored from settings. When
// two open hosts meet, an elected one gives way to a chosen one.
func (h *Hub) SetElected(on bool) { h.mu.Lock(); h.elected = on; h.mu.Unlock() }

// Standing is what a host advertises so two open hosts can agree which one
// keeps hosting: chosen-by-a-person first, then more devices online, then the
// one that has been up longer, then the smaller id. Read under h.mu.
func (h *Hub) standingLocked() hostStanding {
	n := 0
	now := time.Now()
	for _, d := range h.st.Devices {
		if now.Sub(d.lastSeen) < offlineAfter {
			n++
		}
	}
	return hostStanding{ID: h.st.HubID, Chosen: !h.elected, Members: n, Since: h.st.Created.Unix()}
}

func (h *Hub) Standing() hostStanding { h.mu.Lock(); defer h.mu.Unlock(); return h.standingLocked() }
func (h *Hub) Name() string           { h.mu.Lock(); defer h.mu.Unlock(); return h.st.Name }
func (h *Hub) Port() int              { return h.port }

func (h *Hub) EnsureName(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.st.Name == "" || h.st.Name == "Chimera network" {
		h.st.Name = name
		h.dirty = true
	}
}

// EnsureOwner records who hosts the network (they review the library).
func (h *Hub) EnsureOwner(owner string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if strings.TrimSpace(owner) != "" && h.st.Owner == "" {
		h.st.Owner = strings.TrimSpace(owner)
		h.dirty = true
	}
}

func (h *Hub) SetName(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if name = strings.TrimSpace(name); name != "" {
		h.st.Name, h.st.NameOwn = name, true
		h.dirty = true
	}
}

// FollowName names the network after the computer that hosts it ("FX3's network"; the
// user's ask, Nov 27), so renaming that computer renames the network, unless the person
// gave the network a name of its own (SetName). A network named before this (after its
// host's owner, say) follows the computer from now on.
func (h *Hub) FollowName(computer string) {
	computer = strings.TrimSpace(computer)
	if computer == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if n := computer + "'s network"; !h.st.NameOwn && h.st.Name != n {
		h.st.Name = n
		h.dirty = true
	}
}

// NewInvite replaces the invite code. Devices already in keep working.
func (h *Hub) NewInvite() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.Invite = randomInvite()
	h.dirty = true
	h.saveLocked()
	return h.st.Invite
}

// SetAutoJoin controls whether devices on the same network can join without a code.
func (h *Hub) SetAutoJoin(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.st.AutoJoin != on {
		h.st.AutoJoin = on
		h.dirty = true
		h.saveLocked()
		h.rest.lookOut.give()
	}
}

// EnsureAutoJoin sets the default for a freshly created hub.
func (h *Hub) EnsureAutoJoin(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.st.AutoJoin = on
}

func (h *Hub) Start() error {
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", h.port))
	if err != nil {
		return fmt.Errorf("port %d is already in use on this computer (is another hub running?)", h.port)
	}
	h.stop = make(chan struct{})
	h.srv = &http.Server{Handler: h.routes(), ReadHeaderTimeout: 10 * time.Second}
	h.running = true
	go func() {
		if err := h.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("hub server: %v", err)
		}
	}()
	go h.monitor()
	h.startDiscovery()
	h.mu.Lock()
	h.saveLocked()
	h.mu.Unlock()
	log.Printf("Hub %q listening on port %d", h.Name(), h.port)
	return nil
}

func (h *Hub) Stop() {
	if !h.running {
		return
	}
	h.running = false
	close(h.stop)
	h.stopDiscovery()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = h.srv.Shutdown(ctx)
	h.mu.Lock()
	h.saveLocked()
	h.lib.save()
	h.mu.Unlock()
	log.Printf("Hub stopped")
}

func (h *Hub) saveLocked() {
	b, err := json.MarshalIndent(h.st, "", "  ")
	if err != nil {
		return
	}
	if err := writeFileAtomic(h.path, b); err != nil {
		h.unsaved.log("hub: saving state: %v", err)
		return
	}
	h.dirty, h.unsaved = false, unsaved{}
}

// unsaved is when the log last said that a file can't be written. It's tried again every two seconds, on a
// full drive for days, so the log says it once, then once an hour.
type unsaved struct{ said time.Time }

func (u *unsaved) log(format string, args ...any) {
	if time.Since(u.said) >= time.Hour {
		u.said = time.Now()
		log.Printf(format, args...)
	}
}

func (h *Hub) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/ping", h.handlePing)
	mux.HandleFunc("POST /v1/join", h.handleJoin)
	mux.HandleFunc("POST /v1/leave", h.auth(h.handleLeave))
	mux.HandleFunc("POST /v1/heartbeat", h.auth(h.handleHeartbeat))
	mux.HandleFunc("POST /v1/beat", h.auth(h.handleHeartbeat)) // only what changed (beat.go)
	mux.HandleFunc("GET /v1/network", h.auth(h.handleNetwork))
	mux.HandleFunc("GET /v1/work", h.auth(h.handleWork))
	mux.HandleFunc("POST /v1/steps", h.auth(h.handleSubmit))
	mux.HandleFunc("GET /v1/steps/{id}/events", h.auth(h.handleEvents))
	mux.HandleFunc("POST /v1/steps/{id}/cancel", h.auth(h.handleCancel))
	mux.HandleFunc("POST /v1/steps/{id}/progress", h.auth(h.handleProgress))
	mux.HandleFunc("POST /v1/steps/{id}/complete", h.auth(h.handleComplete))
	mux.HandleFunc("POST /v1/steps/{id}/fail", h.auth(h.handleFail))
	mux.HandleFunc("POST /v1/admin/settings", h.auth(h.handleAdminSettings))
	mux.HandleFunc("GET /v1/plugins", h.auth(h.handlePlugins))
	mux.HandleFunc("GET /v1/helper", h.auth(h.handleHelper))
	mux.HandleFunc("GET /v1/helper/model", h.auth(h.handleHelperModel))
	h.updateRoutes(mux)
	h.libraryRoutes(mux)
	return mux
}

func (h *Hub) auth(fn func(http.ResponseWriter, *http.Request, *hubDevice)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		h.mu.Lock()
		var d *hubDevice
		if id, ok := h.tokens[tok]; ok && tok != "" {
			d = h.st.Devices[id]
		}
		h.mu.Unlock()
		if d == nil {
			if r.URL.Path == "/v1/work" { // a computer from before 1.3.0 that lends asks again at once
				select {
				case <-r.Context().Done():
				case <-h.stop:
				case <-time.After(time.Second):
				}
			}
			writeErr(w, 401, "This device isn't a member of this network anymore. Join again with the invite code.")
			return
		}
		fn(w, r, d)
	}
}

// isAdminLocked is true for the hosting computer itself. Names aren't
// authenticated (anyone with the invite could join as the host's name), so
// admin rights follow the machine, not the name.
func (h *Hub) isAdminLocked(d *hubDevice) bool { return d != nil && d.Local }

func isLoopback(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// handleAdminSettings lets the host change network-wide settings.
func (h *Hub) handleAdminSettings(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req struct {
		VerifyIdleMin *int `json:"verify_idle_min"`
	}
	if err := readJSON(r, &req, 4096); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.isAdminLocked(d) {
		writeErr(w, 403, "Only the network's host can change this.")
		return
	}
	if req.VerifyIdleMin != nil {
		h.st.VerifyIdleMin = clampInt(*req.VerifyIdleMin, 1, 24*60)
		h.dirty = true
	}
	writeJSON(w, 200, map[string]int{"verify_idle_min": h.st.VerifyIdleMin})
}

// ---------- membership ----------

func (h *Hub) handlePing(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	name, id := h.st.Name, h.st.HubID
	h.mu.Unlock()
	// hub_id lets a computer that's looking for its network at another address tell it's the
	// same one before it sends its token there (hub_reach.go). Discovery's answers carry it too.
	writeJSON(w, 200, map[string]any{"app": "chimera-hub", "proto": hubProto, "version": Version, "name": name, "hub_id": id})
}

type joinReq struct {
	Invite     string  `json:"invite"`
	DeviceID   string  `json:"device_id"`
	DeviceName string  `json:"device_name"`
	Owner      string  `json:"owner"`
	Info       SysInfo `json:"info"`
	AppVersion string  `json:"app_version"`
	Proto      int     `json:"proto"`
}

type joinResp struct {
	Token       string `json:"token"`
	HubID       string `json:"hub_id"`
	NetworkName string `json:"network_name"`
}

func (h *Hub) handleJoin(w http.ResponseWriter, r *http.Request) {
	var req joinReq
	if err := readJSON(r, &req, 1<<20); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	req.Owner = strings.TrimSpace(req.Owner)
	req.DeviceName = strings.TrimSpace(req.DeviceName)
	if req.Proto != 0 && req.Proto != hubProto {
		writeErr(w, 409, "This hub runs a different Chimera version. Update both to the same version.")
		return
	}
	if req.Owner == "" || req.DeviceName == "" || req.DeviceID == "" {
		writeErr(w, 400, "Your name and a device name are required.")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	// An open pool (auto-join on) lets anyone join with no code; otherwise the
	// invite code must match.
	if !h.st.AutoJoin && normalizeInvite(req.Invite) != normalizeInvite(h.st.Invite) {
		writeErr(w, 403, "That invite code doesn't match this network.")
		return
	}
	d := h.st.Devices[req.DeviceID]
	if d == nil {
		d = &hubDevice{ID: req.DeviceID, Joined: time.Now(), slots: 1}
		h.st.Devices[req.DeviceID] = d
	} else if d.Token != "" {
		delete(h.tokens, d.Token)
	}
	d.Token = randomID(16)
	d.Name = req.DeviceName
	d.Owner = req.Owner
	d.Local = isLoopback(r.RemoteAddr)
	d.Info = req.Info
	d.appVer = req.AppVersion
	d.lastSeen = time.Now()
	h.tokens[d.Token] = d.ID
	key := ownerKey(req.Owner)
	if _, ok := h.st.Owners[key]; !ok {
		h.st.Owners[key] = req.Owner
		h.st.Balances[key] += starterCredits
		h.addTxLocked(LedgerTx{At: time.Now(), From: "network", To: req.Owner, Amount: starterCredits, Note: "starter credits"})
	}
	h.saveLocked()
	log.Printf("hub: %s joined (owner %s)", d.Name, d.Owner)
	writeJSON(w, 200, joinResp{Token: d.Token, HubID: h.st.HubID, NetworkName: h.st.Name})
}

func (h *Hub) handleLeave(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, st := range h.steps {
		if st.Assigned == d.ID && (st.Status == "assigned" || st.Status == "running") {
			h.requeueLocked(st, d.Name+" left the network", true)
		}
	}
	for _, st := range h.steps { // and what was asked for it is for nobody now
		if st.RequesterID != d.ID {
			continue
		}
		switch st.Status {
		case "queued":
			h.removeFromQueueLocked(st)
			h.finishLocked(st, nil, "cancelled", "")
		case "assigned", "running":
			st.CancelReq = true // its computer hears of it with its next word
		}
	}
	delete(h.tokens, d.Token)
	delete(h.st.Devices, d.ID)
	delete(h.waiters, d.ID)
	h.saveLocked()
	writeJSON(w, 200, map[string]bool{"ok": true})
}

type heartbeatReq struct {
	Name          string        `json:"name"`
	Lending       bool          `json:"lending"`
	Draining      bool          `json:"draining"`
	Slots         int           `json:"slots"`
	OllamaOK      bool          `json:"ollama_ok"`
	OllamaVersion string        `json:"ollama_version"`
	Models        []ModelInfo   `json:"models"`
	Info          *SysInfo      `json:"info,omitempty"`
	Profile       DeviceProfile `json:"profile"`
	RunTests      bool          `json:"run_tests"`
	LendPlugins   bool          `json:"lend_plugins"`
	AppVersion    string        `json:"app_version"`
	Built         string        `json:"built,omitempty"`    // when its build was made; an older one doesn't say
	Platform      string        `json:"platform,omitempty"` // what it runs on, as Go names it: darwin/arm64
	Can           []string      `json:"can,omitempty"`      // chimeraCan: what its build does that older ones don't
	// Its Thunderbolt cables and the pairs it's part of (cable.go): the Network page draws two
	// computers joined by a cable, running one model as one, together.
	Cable []CableLink `json:"cable,omitempty"`
	Pairs []PairView  `json:"pairs,omitempty"`
	Load  *Load       `json:"load,omitempty"` // how hard it's working now (load.go)
	// It doesn't lend just now, for an update of its Chimera or because it has only started, and does again
	// by itself: steps wait for it (backSoonLocked).
	LendsSoon bool `json:"lends_soon,omitempty"`
	GivesWay  bool `json:"gives_way,omitempty"` // for its person's own programs (yours.go), which may take a while

	updateBeat // how an update of its Chimera goes (update_hub.go)
	eyesBeat   // and its models' vision files (eyes_net.go)
}

func (h *Hub) handleHeartbeat(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	hb, was, ok := h.readBeat(w, r, d)
	if !ok {
		return
	}
	h.mu.Lock()
	if !d.online {
		log.Printf("hub: %s is online", d.Name)
	}
	d.lastSeen = time.Now()
	d.online = true
	if hb.Lending && !d.lending {
		d.lastWork = time.Now()
	}
	d.lending = hb.Lending
	d.draining, d.lendsSoon, d.givesWay = hb.Draining, hb.LendsSoon, hb.GivesWay
	d.slots = clampInt(hb.Slots, 1, 8)
	d.ollamaOK = hb.OllamaOK
	d.ollamaVer = hb.OllamaVersion
	d.models = hb.Models
	d.appVer, d.appBuilt, d.platform = hb.AppVersion, hb.Built, hb.Platform
	if len(hb.Profile.Plugins) > maxPluginsPerDevice {
		hb.Profile.Plugins = hb.Profile.Plugins[:maxPluginsPerDevice]
	}
	d.profile = hb.Profile
	d.runTests = hb.RunTests
	d.lendPlugins = hb.LendPlugins
	d.can = hb.Can
	d.cable, d.pairs = trimCable(hb.Cable, hb.Pairs)
	d.load = hb.Load
	h.ownWorkLocked(d)
	h.heardUpdateLocked(d, &hb)
	h.heardEyesLocked(d, &hb)
	h.syncPluginEntriesLocked(d)
	if hb.Info != nil && hb.Info.OS != "" {
		d.Info = *hb.Info
	}
	if n := strings.TrimSpace(hb.Name); n != "" && n != d.Name {
		d.Name = n
		h.dirty = true
	}
	if !d.lending || d.draining {
		h.dropWaiterLocked(d.ID)
	}
	snap := h.snapshotLocked(d)
	h.mu.Unlock()
	snap.Network.Helper, snap.Network.Update = h.helperSummary(), h.netUpdate()
	h.answerBeat(w, r, d, hb, was, snap)
}

func (h *Hub) handleNetwork(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	h.mu.Lock()
	snap := h.snapshotLocked(d)
	h.mu.Unlock()
	snap.Network.Helper, snap.Network.Update = h.helperSummary(), h.netUpdate()
	writeJSON(w, 200, snap)
}

// ---------- snapshot ----------

type NetInfo struct {
	HubID         string `json:"hub_id"`
	Name          string `json:"name"`
	Owner         string `json:"owner"`
	Version       string `json:"version"`
	VerifyIdleMin int    `json:"verify_idle_min"`

	Helper *HelperSummary `json:"helper,omitempty"` // the helper model the host hands out
	Update *NetUpdate     `json:"update,omitempty"` // the Chimera the host has for its computers (update_hub.go)

	// Can is what the hub's own build carries that older ones don't (chimeraCan): an asker
	// sends pictures through it only when it says "images" (an older hub drops them).
	Can []string `json:"can,omitempty"`

	// Addrs is every way to reach the hub (its Tailscale and home-network addresses), so a
	// computer in the network can use the Tailscale one and find the hub again when the
	// address it uses stops answering (hub_reach.go). An older hub sends none.
	Addrs []HubAddr `json:"addrs,omitempty"`
}

type DeviceView struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	Owner         string        `json:"owner"`
	Joined        time.Time     `json:"joined"` // when it joined the network: the page gives its computers their colors in that order
	Info          SysInfo       `json:"info"`
	Online        bool          `json:"online"`
	Lending       bool          `json:"lending"`
	Draining      bool          `json:"draining"`
	OllamaOK      bool          `json:"ollama_ok"`
	OllamaVersion string        `json:"ollama_version"`
	Slots         int           `json:"slots"`
	Busy          int           `json:"busy"`
	Models        []ModelInfo   `json:"models"`
	Profile       DeviceProfile `json:"profile"`
	LendPlugins   bool          `json:"lend_plugins,omitempty"` // whether it runs its Heads for other people's computers
	RunTests      bool          `json:"run_tests"`
	LastSeenSec   int           `json:"last_seen_sec"`
	AppVersion    string        `json:"app_version"`
	Built         string        `json:"built,omitempty"`    // when its build was made
	Platform      string        `json:"platform,omitempty"` // darwin/arm64, linux/amd64, windows/amd64
	Can           []string      `json:"can,omitempty"`      // what its build does that older ones don't (chimeraCan)
	Cable         []CableLink   `json:"cable,omitempty"`    // its Thunderbolt cables (cable.go)
	Pairs         []PairView    `json:"pairs,omitempty"`    // the cable pairs it's part of
	Load          *Load         `json:"load,omitempty"`     // how hard it's working (load.go); an older build says nothing
	// Elsewhere is how much of it something other than the network's work uses, 0 when it's free
	// or nobody knows (elsewhereLocked): steps go to free computers first.
	Elsewhere int `json:"elsewhere,omitempty"`
	// GivesWay: its person's own programs need it now, so what runs there waits and nothing new begins (yours.go).
	GivesWay bool `json:"gives_way,omitempty"`
	updateDeviceView
	eyesDeviceView
}

// atOnce is how many chats this computer answers side by side: its steps at once, or fewer where none of the models that
// Chimera picks there gives so many answers at once (ModelInfo.Places).
func (d DeviceView) atOnce() int {
	steps, most := max(1, d.Slots), 0
	for _, m := range d.Models {
		if !m.ForChat() || !autoPick(m) {
			continue
		}
		if m.Places <= 0 {
			return steps // it doesn't say
		}
		most = max(most, m.Places)
	}
	if most == 0 {
		return steps
	}
	return min(steps, most)
}

// runsModels says whether the computer can take chats now: its Ollama is ready,
// or it lends an engine, which doesn't need Ollama (hubDevice.serving).
func (d DeviceView) runsModels() bool {
	if d.OllamaOK {
		return true
	}
	for _, m := range d.Models {
		if m.Engine {
			return true
		}
	}
	return false
}

type DemandView struct {
	Model    string   `json:"model"` // "" = any model
	Caps     []string `json:"caps,omitempty"`
	Requests int      `json:"requests"`
	Unmet    int      `json:"unmet"`
	AvgWait  float64  `json:"avg_wait_s"`
	MaxWait  float64  `json:"max_wait_s"`
	Waiting  int      `json:"waiting"` // queued right now
}

type NetSnapshot struct {
	Network   NetInfo            `json:"network"`
	Devices   []DeviceView       `json:"devices"`
	Balances  map[string]float64 `json:"balances"`
	Recent    []StepSummary      `json:"recent"`
	Queue     int                `json:"queue"`
	Demand    []DemandView       `json:"demand"`
	Library   LibraryStats       `json:"library"`
	Admin     bool               `json:"admin"`
	OwnerBusy bool               `json:"owner_busy"` // the viewer's owner has a long task running

	Update *UpdateOrder `json:"update,omitempty"`     // the Chimera the viewer is asked to update to (update_hub.go)
	Eyes   *EyesOrder   `json:"eyes_order,omitempty"` // and that it's asked to add its models' vision files (eyes_net.go)
}

// ownerTaskActiveLocked reports whether this owner has Hydra task work queued
// or running right now (used so their other devices can auto-connect to help).
func (h *Hub) ownerTaskActiveLocked(owner string) bool {
	if owner == "" {
		return false
	}
	for _, st := range h.steps {
		if st.TaskWork && sameOwner(st.RequesterOwner, owner) && (st.Status == "queued" || st.Status == "assigned" || st.Status == "running") {
			return true
		}
	}
	return false
}

func (h *Hub) snapshotLocked(viewer *hubDevice) NetSnapshot {
	now := time.Now()
	snap := NetSnapshot{
		Network: NetInfo{HubID: h.st.HubID, Name: h.st.Name, Owner: h.st.Owner, Version: Version, VerifyIdleMin: h.st.VerifyIdleMin, Can: chimeraCan,
			Addrs: h.addrsLocked()},
		Balances: map[string]float64{},
		Admin:    h.isAdminLocked(viewer),
	}
	if viewer != nil {
		snap.OwnerBusy = h.ownerTaskActiveLocked(viewer.Owner)
		snap.Update, snap.Eyes = viewer.orderLocked(), viewer.eyesOrderLocked()
	}
	for _, d := range h.st.Devices {
		online := now.Sub(d.lastSeen) < offlineAfter
		v := DeviceView{
			ID: d.ID, Name: d.Name, Owner: d.Owner, Joined: d.Joined, Info: d.Info,
			Online: online, Lending: online && d.lending, Draining: online && d.draining,
			OllamaOK: online && d.ollamaOK, OllamaVersion: d.ollamaVer,
			Slots: d.slots, Busy: h.activeLocked(d.ID), AppVersion: d.appVer, Built: d.appBuilt, Platform: d.platform,
			LastSeenSec: int(now.Sub(d.lastSeen).Seconds()), RunTests: d.runTests,
		}
		if online {
			v.Models = d.models
			v.Profile, v.LendPlugins = d.profile, d.lendPlugins
			v.Can = d.can
			v.Cable, v.Pairs = d.cable, d.pairs
			v.Load, v.Elsewhere, v.GivesWay = d.load, h.elsewhereLocked(d), d.givesWay
			v.Eyes = d.eyesViewLocked()
		}
		if d.lastSeen.IsZero() {
			v.LastSeenSec = -1
		}
		d.updateViewLocked(&v, now)
		snap.Devices = append(snap.Devices, v)
	}
	sort.Slice(snap.Devices, func(i, j int) bool {
		a, b := snap.Devices[i], snap.Devices[j]
		if a.Online != b.Online {
			return a.Online
		}
		if x, y := strings.ToLower(a.Name), strings.ToLower(b.Name); x != y {
			return x < y
		}
		return a.ID < b.ID // two of one name keep their places
	})
	for k, v := range h.st.Balances {
		name := h.st.Owners[k]
		if name == "" {
			name = k
		}
		snap.Balances[name] = round2(v)
	}
	n := len(h.st.Recent)
	for i := n - 1; i >= 0 && len(snap.Recent) < 30; i-- {
		snap.Recent = append(snap.Recent, h.st.Recent[i])
	}
	for _, st := range h.queue {
		if st.Status == "queued" && !st.Internal {
			snap.Queue++
		}
	}
	snap.Demand = h.demandLocked()
	snap.Library = h.lib.stats()
	return snap
}

// demandLocked summarises the last hour: what people asked for, what found
// no device, and how long things waited.
func (h *Hub) demandLocked() []DemandView {
	cut := time.Now().Add(-demandWindow)
	agg := map[string]*DemandView{}
	waits := map[string]int{}
	for _, e := range h.demand {
		if e.At.Before(cut) {
			continue
		}
		key := normModel(e.Model) + "|" + strings.Join(e.Caps, ",")
		v := agg[key]
		if v == nil {
			v = &DemandView{Model: e.Model, Caps: e.Caps}
			agg[key] = v
		}
		switch {
		case e.Unmet:
			v.Unmet++
			v.Requests++
		case e.Wait >= 0:
			v.AvgWait += e.Wait
			waits[key]++
			if e.Wait > v.MaxWait {
				v.MaxWait = e.Wait
			}
		default:
			v.Requests++
		}
	}
	for _, st := range h.queue {
		if st.Status == "queued" && !st.Internal {
			key := normModel(st.Model) + "|" + strings.Join(st.NeedCaps, ",")
			if v := agg[key]; v != nil {
				v.Waiting++
			}
		}
	}
	var out []DemandView
	for key, v := range agg {
		if waits[key] > 0 {
			v.AvgWait = round1(v.AvgWait / float64(waits[key]))
		}
		v.MaxWait = round1(v.MaxWait)
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		si := float64(out[i].Unmet*3+out[i].Waiting*2) + out[i].AvgWait/10
		sj := float64(out[j].Unmet*3+out[j].Waiting*2) + out[j].AvgWait/10
		if si != sj {
			return si > sj
		}
		return out[i].Requests > out[j].Requests
	})
	if len(out) > 12 {
		out = out[:12]
	}
	if out == nil {
		out = []DemandView{}
	}
	return out
}

func (h *Hub) noteDemandLocked(e demandEvent) {
	e.At = time.Now()
	h.demand = append(h.demand, e)
	if len(h.demand) > 2000 {
		h.demand = h.demand[len(h.demand)-2000:]
	}
}

// ---------- matching ----------

func (h *Hub) activeLocked(deviceID string) int {
	n := 0
	for _, st := range h.steps {
		if st.Assigned == deviceID && (st.Status == "assigned" || st.Status == "running") {
			n++
		}
	}
	return n
}

func (h *Hub) onlineLocked(d *hubDevice) bool {
	return time.Since(d.lastSeen) < offlineAfter
}

// eta guesses how many seconds a model would take to answer on its device.
func eta(m ModelInfo) float64 {
	speed := m.Speed()
	if speed <= 0 {
		speed = 15
	}
	return loadSecs(m) + 500/speed
}

// etaFor is eta with the time m takes to read what st sends it first, where its computer
// has timed that (timing.go). A model that runs partly on the processor reads a long text
// for minutes.
func etaFor(m ModelInfo, st *hubStep) float64 {
	if m.ReadS <= 0 {
		return eta(m)
	}
	chars := 0
	for _, x := range st.Messages {
		chars += len(x.Content)
	}
	return eta(m) + float64(chars)/4/m.ReadS
}

// loadSecs is how long a model takes to be ready on its device: nothing when it's
// loaded; else as long as it last took there, or a guess from its size.
func loadSecs(m ModelInfo) float64 {
	switch {
	case m.Loaded:
		return 0
	case m.StartSecs > 0:
		return m.StartSecs
	}
	return m.SizeGB() / 2.5
}

// sizeFor is what a model's size counts for when the biggest is wanted: one that runs partly on its computer's
// processor is slow, so one that isn't much smaller goes first (as for one close to its memory's limit).
func sizeFor(m ModelInfo) float64 {
	if m.Spill != "" {
		return m.ParamsB * 0.6
	}
	return m.ParamsB
}

func modelOK(m ModelInfo, st *hubStep) bool {
	if m.Fits == "too_big" || !engineTakes(m, st) {
		return false
	}
	for _, c := range st.NeedCaps {
		if !m.HasCap(c) {
			return false
		}
	}
	if st.NeedCtx > 0 && m.CtxMax > 0 && m.CtxMax < st.NeedCtx {
		return false
	}
	return true
}

// autoPick says whether the hub may choose model m itself, for a step that doesn't
// name a model (Best available, Largest, Fastest, a long task's step): not an engine
// its computer lends by name only (engines.json "by_name_only"), nor a model that
// Ollama has run somewhere else (ModelInfo.Remote). A step that names it still runs
// on it. What Chimera picks on this computer goes by it as well.
func autoPick(m ModelInfo) bool { return !m.ByNameOnly }

// engineTakes says whether model m can take step st as far as being an engine
// goes: an engine's server can't be held to a format (JSON), as Ollama can, and only one that
// says it sees passes a step's pictures on.
func engineTakes(m ModelInfo, st *hubStep) bool {
	return !m.Engine || (len(st.Format) == 0 || string(st.Format) == "null") && (m.HasCap("vision") || !stepImages(st.Messages))
}

// fits reports whether device d could run step st, with which model, and how
// good a choice it is (higher is better).
func (h *Hub) fits(d *hubDevice, st *hubStep) (model string, score float64, ok bool) {
	if st.Exclude[d.ID] {
		return "", 0, false
	}
	if st.Kind == "" && !contains(d.can, "images") && stepImages(st.Messages) {
		return "", 0, false // it would drop the pictures and answer blind
	}
	if st.Target != "" && st.Target != d.ID {
		return "", 0, false
	}
	if st.Private && !sameOwner(d.Owner, st.RequesterOwner) {
		return "", 0, false
	}
	if st.HostOnly && !h.isAdminLocked(d) {
		return "", 0, false
	}
	switch st.Kind {
	case "run_plugin":
		// Only devices with the plugin installed, and whose owner lends their
		// plugins and this one (or that belong to the person asking).
		pi, ok := d.plugin(st.Plugin)
		if !ok || !d.hasTool("plugin:"+st.Plugin) {
			return "", 0, false
		}
		own := sameOwner(d.Owner, st.RequesterOwner)
		if (!d.lendPlugins || pi.NotLent) && !own {
			return "", 0, false
		}
		for _, c := range st.NeedCaps {
			if !contains(pi.Caps, c) {
				return "", 0, false
			}
		}
		score := 1.0
		if own {
			score += 0.5 // free, and the person's own computer
		}
		if h.activeLocked(d.ID) == 0 {
			score += 0.25
		}
		score -= 0.6 * float64(h.elsewhereLocked(d)) / 100 // busy with something else: another computer's, if it's there
		return "", score, true
	case "run_python", "run_blender":
		// Only the hosting computer, when its owner opted in, ever runs library scripts.
		if !d.runTests || !h.isAdminLocked(d) {
			return "", 0, false
		}
		need := "python"
		if st.Kind == "run_blender" {
			need = "blender"
		}
		if !d.hasTool(need) {
			return "", 0, false
		}
		return "", 1, true
	}
	away := h.elsewhereLocked(d) // what isn't the network's work there makes it slower (load.go)
	if st.Model != "" {
		for _, m := range d.models {
			if normModel(m.Name) == normModel(st.Model) {
				if !d.usable(m) || !engineTakes(m, st) {
					return "", 0, false
				}
				if st.NeedCtx > 0 && m.CtxMax > 0 && m.CtxMax < st.NeedCtx {
					return "", 0, false
				}
				return m.Name, 10000 - slowedBy(etaFor(m, st), away), true
			}
		}
		return "", 0, false
	}
	// The helper's jobs: a computer that has the helper beats every other
	// choice, the one that answers soonest first. Without it, Prefer decides.
	if st.PreferModel != "" {
		for _, m := range d.models {
			if normModel(m.Name) == normModel(st.PreferModel) && m.CanChat() && autoPick(m) && d.usable(m) && modelOK(m, st) {
				return m.Name, preferredScore - slowedBy(etaFor(m, st), away), true
			}
		}
		// A free computer that has the helper is about to ask for work (it has
		// just finished a step, like the combine before a review): give it a
		// moment instead of settling for another model. A busy one isn't
		// waited for.
		if time.Since(st.Created) < helperWait && h.helperFreeLocked(st, d) {
			return "", 0, false
		}
	}
	best, bestParams := -1e18, 0.0
	for _, m := range d.models {
		if !m.ForChat() || !d.usable(m) || !modelOK(m, st) || !autoPick(m) {
			continue
		}
		var s float64
		loaded := 0.0
		if m.Loaded {
			loaded = 1
		}
		switch st.Prefer {
		case "largest":
			s = sizedBy(sizeFor(m), away)*100 + loaded*50 - slowedBy(etaFor(m, st), away)
		case "fastest":
			s = 10000 - slowedBy(etaFor(m, st), away)
		case "worker":
			s = h.workerScoreLocked(st, d, m)
		case "part":
			s = h.partScoreLocked(st, d, m)
		default:
			size := m.ParamsB
			if m.Fits == "tight" {
				size *= 0.6 // works, but close to the memory limit: prefer roomier choices
			}
			s = sizedBy(size, away)*10 + loaded*30 - slowedBy(etaFor(m, st), away)
		}
		if s > best {
			best, model, bestParams = s, m.Name, sizeFor(m)
		}
	}
	// Library work isn't urgent: give the network's biggest model a while to
	// come free instead of settling for a much smaller one.
	if model != "" && st.Internal && st.Prefer == "largest" && time.Since(st.Created) < libraryBigWait {
		if top := h.largestLocked(st); bestParams < top*0.5 {
			return "", 0, false
		}
	}
	if model != "" && st.Prefer == "worker" && h.workerAboutToAskLocked(st, d, best) {
		return "", 0, false
	}
	return model, best, model != ""
}

// helperFreeLocked says whether a computer other than except that has st's
// preferred model is free to take st now (ready, allowed, room for it).
func (h *Hub) helperFreeLocked(st *hubStep, except *hubDevice) bool {
	for _, o := range h.st.Devices {
		if o == except || st.Exclude[o.ID] || !h.readyLocked(o) {
			continue
		}
		if (st.Target != "" && st.Target != o.ID) || (st.Private && !sameOwner(o.Owner, st.RequesterOwner)) {
			continue
		}
		for _, m := range o.models {
			if normModel(m.Name) == normModel(st.PreferModel) && m.CanChat() && autoPick(m) && o.usable(m) && modelOK(m, st) && !h.fullLocked(o, m.Name) {
				return true
			}
		}
	}
	return false
}

// largestLocked is the biggest model any lending device could run st with.
func (h *Hub) largestLocked(st *hubStep) float64 {
	top := 0.0
	for _, d := range h.st.Devices {
		if !h.onlineLocked(d) || !d.lending || d.draining || !d.serving() || st.Exclude[d.ID] {
			continue
		}
		if st.HostOnly && !h.isAdminLocked(d) {
			continue
		}
		for _, m := range d.models {
			if m.ForChat() && d.usable(m) && modelOK(m, st) && autoPick(m) {
				top = max(top, sizeFor(m))
			}
		}
	}
	return top
}

func (h *Hub) readyLocked(d *hubDevice) bool {
	return h.onlineLocked(d) && d.lending && !d.draining && d.serving() && h.activeLocked(d.ID) < d.slots
}

// fullLocked says whether a model on d is at as many answers as it gives there at once (ModelInfo.Places): one more would only
// wait in that computer's Ollama, though the computer takes more steps at once. Here another computer may take it first, and
// that one can still make a picture meanwhile. An older Chimera doesn't say, nor one that can't tell: they're given steps as
// before.
func (h *Hub) fullLocked(d *hubDevice, model string) bool {
	places := 0
	for _, m := range d.models {
		if normModel(m.Name) == normModel(model) {
			places = m.Places
		}
	}
	if places <= 0 || model == "" {
		return false
	}
	n := 0
	for _, st := range h.steps {
		if st.Assigned == d.ID && (st.Status == "assigned" || st.Status == "running") && normModel(st.RunModel) == normModel(model) {
			n++
		}
	}
	return n >= places
}

func (h *Hub) possibleLocked(st *hubStep) bool {
	for _, d := range h.st.Devices {
		if !h.onlineLocked(d) || !d.lending || d.draining || !d.serving() {
			continue
		}
		if _, _, ok := h.fits(d, st); ok {
			return true
		}
	}
	return false
}

func (h *Hub) balanceLocked(owner string) float64 { return h.st.Balances[ownerKey(owner)] }

func (h *Hub) sortQueueLocked() {
	sort.SliceStable(h.queue, func(i, j int) bool {
		a, b := h.queue[i], h.queue[j]
		if a.Internal != b.Internal {
			return !a.Internal // people first, library jobs after
		}
		la := h.balanceLocked(a.RequesterOwner) < softFloor
		lb := h.balanceLocked(b.RequesterOwner) < softFloor
		if la != lb {
			return !la
		}
		return a.Created.Before(b.Created)
	})
}

func (h *Hub) removeFromQueueLocked(st *hubStep) {
	out := h.queue[:0]
	for _, q := range h.queue {
		if q != st {
			out = append(out, q)
		}
	}
	h.queue = out
}

func (h *Hub) assignLocked(st *hubStep, d *hubDevice, model string) {
	h.removeFromQueueLocked(st)
	st.Status = "assigned"
	st.Assigned = d.ID
	st.RunModel = model
	if st.Kind == "run_plugin" {
		model = st.Plugin + " Head"
		if pi, ok := d.plugin(st.Plugin); ok && pi.Name != "" {
			model = pi.Name
		}
		st.RunModel = model
		if st.optionsLeft && versionLess(d.appVer, optionsOnWorkerSince) { // it won't read them: say so
			st.Note = d.Name + " runs an older Chimera that doesn't read options from the request, so the Head uses its defaults. Update it to " + Version + "."
		}
	} else if st.Think != "" && !contains(d.can, "think") {
		st.Note = d.Name + " runs an older Chimera that can't pass the Thinking choice on, so " + model + " thinks as it always does there. Update Chimera on " + d.Name + " to have it."
	}
	st.Attempts++
	st.AssignedAt = time.Now()
	st.LastProgress = time.Now()
	d.lastWork = time.Now()
	if !st.Internal && st.Attempts == 1 && st.Kind != "run_plugin" {
		h.noteDemandLocked(demandEvent{Model: st.Model, Caps: st.NeedCaps, Wait: time.Since(st.Created).Seconds()})
	}
	st.emit(hubEvent{Type: "assigned", Device: d.ID, DeviceName: d.Name, Owner: d.Owner, Model: model})
	if st.Note != "" {
		st.emit(hubEvent{Type: "note", Reason: st.Note})
	}
}

// dispatchLocked hands queued steps to the waiting device that suits them best.
func (h *Hub) dispatchLocked() {
	if len(h.queue) == 0 || len(h.waiters) == 0 {
		return
	}
	h.sortQueueLocked()
	for _, st := range append([]*hubStep(nil), h.queue...) {
		if st.Status != "queued" || len(h.waiters) == 0 {
			continue
		}
		var bestW *waiter
		var bestD *hubDevice
		bestModel, bestScore := "", -1e18
		for id, w := range h.waiters {
			d := h.st.Devices[id]
			if d == nil || !h.readyLocked(d) {
				continue
			}
			model, score, ok := h.fits(d, st)
			if !ok || h.fullLocked(d, model) || h.keptFreeLocked(d, st) {
				continue
			}
			if score > bestScore {
				bestW, bestD, bestModel, bestScore = w, d, model, score
			}
		}
		if bestW == nil {
			continue
		}
		delete(h.waiters, bestD.ID)
		h.assignLocked(st, bestD, bestModel)
		bestW.ch <- st
	}
}

// ---------- worker endpoints ----------

type Assignment struct {
	StepID    string          `json:"step_id"`
	Kind      string          `json:"kind,omitempty"`
	Model     string          `json:"model"`
	Messages  []ChatMessage   `json:"messages"`
	Options   map[string]any  `json:"options,omitempty"`
	Format    json.RawMessage `json:"format,omitempty"`
	NumCtx    int             `json:"num_ctx,omitempty"`
	Answer    int             `json:"answer,omitempty"`     // the tokens its asker counted on for the answer, its thinking with it: a lent engine keeps as many beside the other replies it writes (engine_places.go)
	Think     string          `json:"think,omitempty"`      // a chat's Thinking choice (chatTurn)
	NoShift   bool            `json:"no_shift,omitempty"`   // stop when the window is full (chatTurn)
	KeepAlive string          `json:"keep_alive,omitempty"` // hubStep.KeepAlive
	Script    string          `json:"script,omitempty"`
	Plugin    string          `json:"plugin,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Purpose   string          `json:"purpose,omitempty"`
	// TaskWork: part of a Hydra long task, not a chat. A lent engine runs such a step with
	// its least Thinking when the step names none (engineRunFor), since the step's room is
	// sized for its answer; a chat on Thinking "on" names none either.
	TaskWork        bool   `json:"task_work,omitempty"`
	Person          bool   `json:"person,omitempty"` // somebody waits for it there (submitReq.Person)
	Led             bool   `json:"led,omitempty"`    // or it's a step of a run (submitReq.Led)
	Requester       string `json:"requester"`
	RequesterDevice string `json:"requester_device"`
}

// ctxBucket rounds a context need up to a few fixed sizes, so Ollama doesn't
// reload the model for every slightly different prompt.
func ctxBucket(need, max int) int {
	b := 8192
	switch {
	case need > 65536:
		b = 131072
	case need > 30000:
		b = 65536
	case need > 7000:
		b = 32768
	}
	if max > 0 && b > max {
		b = max
	}
	return b
}

func (h *Hub) assignmentFor(st *hubStep, d *hubDevice) Assignment {
	a := Assignment{StepID: st.ID, Kind: st.Kind, Model: st.RunModel, Messages: st.Messages, Options: st.Options,
		Format: st.Format, KeepAlive: st.KeepAlive, Script: st.Script, Plugin: st.Plugin, Input: st.Input, Purpose: st.Purpose,
		TaskWork: st.TaskWork, Person: st.Person, Led: st.Led, Requester: st.RequesterOwner, RequesterDevice: st.RequesterName}
	if st.Internal {
		a.Requester, a.RequesterDevice = "the network", "library"
	}
	if st.Kind == "" || st.Kind == "chat" {
		max, engine, roomy := 0, false, 0
		for _, m := range d.models {
			if normModel(m.Name) == normModel(st.RunModel) {
				max, engine, roomy = m.CtxMax, m.Engine, m.CtxRoomy
			}
		}
		a.NumCtx = ctxBucket(st.NeedCtx, max)
		// A chat gets the room to spare its computer works out for the model (roomyCtx); an older
		// computer says none, and a chat there gets the window its estimate fits, as before.
		if st.NoShift && roomy > a.NumCtx {
			a.NumCtx = roomy
		}
		if a.Answer = st.Answer; a.Answer <= 0 {
			if left := st.NeedCtx - historyTokens(st.Messages); left > 0 {
				a.Answer = left
			}
		}
		a.Think = st.Think
		// Only where the window holds what the step needs: a chat longer than this
		// computer's window is still answered, its start dropped as before.
		a.NoShift = st.NoShift && st.NeedCtx <= a.NumCtx
		// And a chat's reply stops at its window even where that computer's Ollama
		// doesn't (replyCap); options reach every worker's Ollama, older ones too. Not
		// for a lent engine, whose num_predict is the asker's Longest reply.
		if st.NoShift && !engine {
			a.Options = withReplyCap(a.Options, a.NumCtx, st.Messages)
		}
	}
	return a
}

func (h *Hub) handleWork(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	wait := clampInt(atoiDefault(r.URL.Query().Get("wait"), 25), 0, 30)
	h.mu.Lock()
	if !d.lastSeen.IsZero() { // else this hub was just started, and its heartbeat is yet to say what it lends
		d.lastSeen = time.Now()
		d.online = true
		d.lending = true
	}
	h.neverGotLocked(d)
	if !h.readyLocked(d) {
		h.mu.Unlock()
		// There's nothing for it until its heartbeat comes, or a step the hub still counts there is given up.
		// An older build that's told so at once asks again at once, thousands of times a second.
		select {
		case <-time.After(time.Duration(min(wait, 1)) * time.Second):
		case <-r.Context().Done():
		case <-h.stop:
		}
		w.WriteHeader(204)
		return
	}
	h.sortQueueLocked()
	for _, st := range h.queue {
		if st.Status != "queued" {
			continue
		}
		if model, _, ok := h.fits(d, st); ok && !h.fullLocked(d, model) && !h.keptFreeLocked(d, st) {
			h.assignLocked(st, d, model)
			a := h.assignmentFor(st, d)
			h.mu.Unlock()
			writeJSON(w, 200, a)
			return
		}
	}
	if wait == 0 {
		h.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	wt := &waiter{deviceID: d.ID, ch: make(chan *hubStep, 1)}
	h.waiters[d.ID] = wt
	h.mu.Unlock()

	timer := time.NewTimer(time.Duration(wait) * time.Second)
	defer timer.Stop()
	select {
	case st := <-wt.ch:
		if st == nil { // dropWaiterLocked
			break
		}
		h.mu.Lock()
		a := h.assignmentFor(st, d)
		h.mu.Unlock()
		writeJSON(w, 200, a)
		return
	case <-timer.C:
	case <-r.Context().Done():
	case <-h.stop: // the hub stops: it doesn't wait for this
	}
	h.mu.Lock()
	if h.waiters[d.ID] == wt {
		delete(h.waiters, d.ID)
	}
	select {
	case st := <-wt.ch: // assigned at the last moment
		if st == nil {
			break
		}
		if r.Context().Err() != nil {
			st.Attempts-- // not the device's fault
			h.requeueLocked(st, "device stopped listening", false)
			h.mu.Unlock()
			return
		}
		a := h.assignmentFor(st, d)
		h.mu.Unlock()
		writeJSON(w, 200, a)
		return
	default:
	}
	h.mu.Unlock()
	w.WriteHeader(204)
}

type progressReq struct {
	Content  string  `json:"content"`
	Thinking string  `json:"thinking"`
	Status   string  `json:"status,omitempty"`   // a plugin step: what it's doing now
	Fraction float64 `json:"fraction,omitempty"` // and how far along, 0..1
	Note     string  `json:"note,omitempty"`     // a plugin step: a line for the asker (the options it read)
	Waits    bool    `json:"waits,omitempty"`    // it stands still: its computer's own person comes first (yours.go)
	Beside   int     `json:"beside,omitempty"`   // its engine writes so many replies at once now, this one among them (engine_places.go)
	Anew     bool    `json:"anew,omitempty"`     // it's written from its start again: what came before is void (relay.startOver)

	At *saidSoFar `json:"at,omitempty"` // what of the words came before these (hand_in.go)
}

func (h *Hub) handleProgress(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req progressReq
	if err := readJSON(r, &req, 8<<20); err != nil {
		writeErr(w, 400, "bad progress")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	d.lastSeen = time.Now()
	st := h.steps[r.PathValue("id")]
	if st == nil || st.Assigned != d.ID || (st.Status != "assigned" && st.Status != "running") {
		writeJSON(w, 200, map[string]bool{"cancel": true})
		return
	}
	if st.Status == "assigned" {
		st.Status = "running"
	}
	st.LastProgress = time.Now()
	d.lastWork = time.Now()
	if !req.Waits {
		st.stillAt = time.Time{}
	} else if st.stillAt.IsZero() {
		st.stillAt = time.Now()
	}
	if req.Anew {
		h.anewLocked(st, d)
	}
	if req.At != nil {
		req.Content = passOver(req.Content, st.Text.Len(), req.At.Content)
		req.Thinking = passOver(req.Thinking, st.Thinking.Len(), req.At.Thinking)
	}
	if req.Content != "" || req.Thinking != "" {
		st.Text.WriteString(req.Content)
		st.Thinking.WriteString(req.Thinking)
		st.emit(hubEvent{Type: "delta", Content: req.Content, Thinking: req.Thinking, Beside: req.Beside})
	}
	if req.Status != "" && (req.Status != st.StatusMsg || req.Fraction != st.Fraction) {
		st.StatusMsg, st.Fraction = truncate(req.Status, 200), clampFloat(req.Fraction, 0, 1)
		st.emit(hubEvent{Type: "status", Reason: st.StatusMsg, Fraction: st.Fraction})
	}
	if req.Note != "" && req.Note != st.Note {
		st.Note = truncate(req.Note, 500)
		st.emit(hubEvent{Type: "note", Reason: st.Note})
	}
	writeJSON(w, 200, map[string]bool{"cancel": st.CancelReq})
}

// anewLocked has whoever asked for a step let go of its words: d, which has it, writes it from its start again. To them that's as
// when a step comes back and is given out once more, but for the computer (hubEvent.Device), which is the same.
func (h *Hub) anewLocked(st *hubStep, d *hubDevice) {
	if st.Text.Len()+st.Thinking.Len() == 0 {
		return // they have none
	}
	st.Text.Reset()
	st.Thinking.Reset()
	st.StatusMsg, st.Fraction = "", 0
	st.emit(hubEvent{Type: "requeued", Reason: d.Name + " writes it anew", Device: d.ID})
	st.emit(hubEvent{Type: "assigned", Device: d.ID, DeviceName: d.Name, Owner: d.Owner, Model: st.RunModel})
}

type completeReq struct {
	Stats ChatStats  `json:"stats"`
	Files []StepFile `json:"files,omitempty"` // what a plugin step made
}

func (h *Hub) handleComplete(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req completeReq
	if err := readJSON(r, &req, pluginFilesMax*4/3+(1<<20)); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.steps[r.PathValue("id")]
	if st == nil || st.Assigned != d.ID || (st.Status != "assigned" && st.Status != "running") {
		writeErr(w, 409, "step isn't assigned to this device")
		return
	}
	if len(req.Files) > 0 {
		if st.Kind != "run_plugin" {
			writeErr(w, 400, "only plugin steps return files")
			return
		}
		total := 0
		for i := range req.Files {
			f := &req.Files[i]
			total += len(f.Data)
			f.Bytes = len(f.Data)
			f.Name = filepath.Base(strings.ReplaceAll(f.Name, "\\", "/"))
			if f.Name == "." || f.Name == "/" || f.Name == "" {
				f.Name = fmt.Sprintf("file-%d", i+1)
			}
		}
		if total > pluginFilesMax {
			writeErr(w, 413, "files too large")
			return
		}
		st.Files = req.Files
		for i := range st.Files {
			st.emit(hubEvent{Type: "file", File: &st.Files[i]})
		}
	}
	st.Stats = req.Stats
	d.lastWork = time.Now()
	h.finishLocked(st, d, "done", "")
	h.placeFreeLocked(d)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// waitsForPlaceLocked says whether a computer would take st now if its model there had a place free. It has always waited in
// that computer's Ollama then, for as long as that took. So does a message that somebody waits for, or a run's step, while a
// computer's places are taken and one of those that have them only waits there itself: a script sends its step to nobody else.
func (h *Hub) waitsForPlaceLocked(st *hubStep) bool {
	for _, d := range h.st.Devices {
		ready := h.readyLocked(d)
		if !ready && !((st.Person || st.Led) && h.heldUpLocked(d)) {
			continue
		}
		if model, _, ok := h.fits(d, st); ok && (!ready || h.fullLocked(d, model) || h.keptFreeLocked(d, st)) {
			return true
		}
	}
	return false
}

// heldUpLocked says whether a step stands still on d, which lends: it keeps one of the places there and waits for a reply of that
// computer's own person, for as long as that takes (ollamaQueue.turn).
func (h *Hub) heldUpLocked(d *hubDevice) bool {
	if !h.onlineLocked(d) || !d.lending || d.draining || !d.serving() {
		return false
	}
	for _, st := range h.steps {
		if st.Assigned == d.ID && st.Status == "running" && !st.stillAt.IsZero() {
			return true
		}
	}
	return false
}

// keptFreeLocked says whether d's last free place is kept from st: on a computer where a message stands still, a run's step
// doesn't take it. Such steps only let the message go first (ollamaQueue.turn), for as long as it takes, and with every place
// taken by them no other message came through any more, not even one for the model that's loaded there (Dec 31 2026).
func (h *Hub) keptFreeLocked(d *hubDevice, st *hubStep) bool {
	if !st.Led && !st.TaskWork || h.activeLocked(d.ID)+1 < d.slots {
		return false
	}
	for _, x := range h.steps {
		if x.Person && x.Assigned == d.ID && x.Status == "running" && !x.stillAt.IsZero() {
			return true
		}
	}
	return false
}

// placeFreeLocked hands out what waited for a place on d, where a step has just ended, when d waits for work already: one that
// takes several steps at once does so while it's at some, and nobody would look at the queue before the next round.
func (h *Hub) placeFreeLocked(d *hubDevice) {
	if h.waiters[d.ID] != nil {
		h.dispatchLocked()
	}
}

type failReq struct {
	Error        string `json:"error"`
	Retryable    bool   `json:"retryable"`
	Cancelled    bool   `json:"cancelled"`
	ApproxTokens int    `json:"approx_tokens"`
}

func (h *Hub) handleFail(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req failReq
	if err := readJSON(r, &req, 1<<20); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.steps[r.PathValue("id")]
	if st == nil || st.Assigned != d.ID || (st.Status != "assigned" && st.Status != "running") {
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	d.lastWork = time.Now()
	switch {
	case req.Cancelled || st.CancelReq:
		st.Stats = ChatStats{EvalCount: req.ApproxTokens}
		h.finishLocked(st, d, "cancelled", "")
	case req.Retryable:
		h.requeueLocked(st, req.Error, true)
	default:
		h.finishLocked(st, d, "failed", req.Error)
	}
	h.placeFreeLocked(d)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// ---------- requester endpoints ----------

type submitReq struct {
	Model    string          `json:"model"`
	Target   string          `json:"target"`
	Private  bool            `json:"private"`
	Messages []ChatMessage   `json:"messages"`
	Options  map[string]any  `json:"options"`
	Prefer   string          `json:"prefer,omitempty"`
	NeedCaps []string        `json:"need_caps,omitempty"`
	NeedCtx  int             `json:"need_ctx,omitempty"`
	Answer   int             `json:"answer,omitempty"` // how much of that is for this answer, when the rest isn't only what there is to read
	Format   json.RawMessage `json:"format,omitempty"`
	Purpose  string          `json:"purpose,omitempty"`
	TaskWork bool            `json:"task_work,omitempty"` // part of a Hydra long task
	TaskID   string          `json:"task_id,omitempty"`   // which one, to spread its steps
	Kind     string          `json:"kind,omitempty"`      // "" (chat) or run_plugin
	Plugin   string          `json:"plugin,omitempty"`    // run_plugin: which plugin
	Input    json.RawMessage `json:"input,omitempty"`     // run_plugin: its input
	NotHere  bool            `json:"not_here,omitempty"`  // never on the asking device (work for someone else's Head)
	Except   []string        `json:"except,omitempty"`    // nor on these: they're at it already, or it came to nothing there (hydra_pile_parts.go)

	// Person: somebody has sent this and waits for it, so a computer that's busy with replies of its own keeps it until its turn
	// comes, however long that takes, and lets no step of a run go in ahead of it (ollamaQueue.turn). What Chimera asks by itself
	// (Remus's questions, a model's to another one, the library's checks) and a script's steps go without it, and come back after a
	// while. So does everything from an older Chimera, which doesn't know the word, or through a host with one, which drops it.
	Person bool `json:"person,omitempty"`
	// Led: it's a step of a run (generation.led), whose next one is ready as soon as there's a place. On its own computer it goes
	// ahead of others as a chat here does, but not of a message that somebody waits for.
	Led bool `json:"led,omitempty"`

	// PreferModel: run on a computer that has this model when there is one (the
	// helper, for its three jobs); otherwise route as Prefer says. Older hubs
	// ignore it and route as Prefer says.
	PreferModel string `json:"prefer_model,omitempty"`

	// A chat's Thinking choice and its stop at a full window (chatTurn in ollama.go). A
	// worker from before them runs the model as it always did, and the hub says so.
	Think   string `json:"think,omitempty"`
	NoShift bool   `json:"no_shift,omitempty"`

	// KeepAlive asks the worker to let its model go sooner than its usual 15 minutes after a
	// chat step ("0s": straight after), when the model wasn't loaded before the step: a
	// character's drawing checked on another computer mustn't leave a vision model in its
	// memory beside its next 3D job (assets_check.go). Older workers keep their 15 minutes.
	KeepAlive string `json:"keep_alive,omitempty"`

	again   bool // a long task's that was lost with its host once already (runPrompt)
	offline bool // a chat's sent Offline (runLocalPrompt)
	alone   bool // in the network or not at all: another computer is at it anyway (hydra_pile_parts.go)
}

// chimeraCan is what this build's workers do that older ones don't, so the hub can say
// when an older one will run a step differently than asked (DeviceView.Can). "images": it
// passes a message's pictures on to Ollama (ChatMessage.Images, Dec 2), so only such a
// computer is given a step that has them. "update": it takes a newer Chimera from its network's
// host, and hands one out as a host (update_hub.go). "eyes": it adds its models' vision files
// when the host asks (eyes_net.go). "anew": as a host it takes back a step's words when its computer
// writes it from its start again (anewLocked).
var chimeraCan = []string{"think", "no_shift", "images", canUpdate, canEyes, canAnew}

const canAnew = "anew"

// keepAliveOK is a step's keep_alive if it's a duration of an hour or less, else "".
func keepAliveOK(s string) string {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d < 0 || d > time.Hour {
		return ""
	}
	return d.String()
}

// stepImages says whether a step's messages carry pictures.
func stepImages(msgs []ChatMessage) bool {
	for _, m := range msgs {
		if m.imageCount() > 0 {
			return true
		}
	}
	return false
}

// imagesNote is why a computer can't be given a step with pictures.
func imagesNote(name string) string {
	return name + " runs an older Chimera that can't take pictures. Update Chimera on " + name + " to send it pictures."
}

// usesOthers reports whether a step would run on someone else's device (and so
// would cost the requester credits).
func (h *Hub) usesOthers(st *hubStep) bool {
	if st.Private {
		return false
	}
	if st.Target != "" {
		if t := h.st.Devices[st.Target]; t != nil && sameOwner(t.Owner, st.RequesterOwner) {
			return false
		}
	}
	return true
}

func (h *Hub) handleSubmit(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	var req submitReq
	if err := readJSON(r, &req, pluginInputMax+(1<<20)); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	switch req.Kind {
	case "", "chat":
		req.Kind = ""
		if len(req.Messages) == 0 {
			writeErr(w, 400, "nothing to send")
			return
		}
	case "run_plugin":
		if !pluginIDRe.MatchString(req.Plugin) || len(req.Input) == 0 {
			writeErr(w, 400, "which plugin, with what input?")
			return
		}
		if len(req.Input) > pluginInputMax {
			writeErr(w, 413, "That's too large for a Head.")
			return
		}
		req.Model, req.Messages, req.NeedCtx, req.Format = "", nil, 0, nil
	default:
		writeErr(w, 400, "unknown kind of step")
		return
	}
	model := strings.TrimSpace(req.Model)
	if strings.EqualFold(model, "auto") {
		model = ""
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	st := &hubStep{
		ID: randomID(8), RequesterID: d.ID, RequesterOwner: d.Owner, RequesterName: d.Name,
		Model: model, Target: req.Target, Private: req.Private,
		Messages: req.Messages, Options: req.Options, Prefer: req.Prefer, PreferModel: strings.TrimSpace(req.PreferModel), NeedCaps: req.NeedCaps,
		NeedCtx: req.NeedCtx, Answer: req.Answer, Format: req.Format, Purpose: req.Purpose, TaskWork: req.TaskWork, TaskID: req.TaskID, Person: req.Person, Led: req.Led,
		Kind: req.Kind, Plugin: req.Plugin, Input: req.Input, Think: req.Think, NoShift: req.NoShift, KeepAlive: keepAliveOK(req.KeepAlive),
		Status: "queued", Created: time.Now(), Exclude: map[string]bool{},
		subs: map[chan hubEvent]struct{}{},
	}
	if req.NotHere {
		st.Exclude[d.ID] = true
	}
	for _, id := range req.Except {
		st.Exclude[id] = true
	}
	if st.Kind == "run_plugin" {
		_, _, st.optionsLeft = optionsWanted(req.Input)
	}
	demand := func(e demandEvent) { // plugin steps aren't demand for models
		if st.Kind != "run_plugin" {
			h.noteDemandLocked(e)
		}
	}
	// Out of credits: you can still use your own devices (free), but not others'.
	if h.usesOthers(st) && h.balanceLocked(d.Owner) < 0 {
		demand(demandEvent{Model: model, Caps: req.NeedCaps, Unmet: true, Wait: -1})
		writeErr(w, 402, "You're out of credits. Lend your GPU to earn more, or switch on \"Only my devices\" to use your own for free.")
		return
	}
	if msg := h.runnableLocked(st); msg != "" && !h.awayLocked(st) {
		demand(demandEvent{Model: model, Caps: req.NeedCaps, Unmet: true, Wait: -1})
		writeErr(w, 409, msg)
		return
	}
	demand(demandEvent{Model: model, Caps: req.NeedCaps, Wait: -1})
	h.steps[st.ID] = st
	h.rest.stepIn.give()
	h.queue = append(h.queue, st)
	h.dispatchLocked()
	if (st.PreferModel != "" || st.Prefer == "worker") && st.Status == "queued" { // if the computer it's waiting for doesn't ask in time, hand it on then
		time.AfterFunc(helperWait+50*time.Millisecond, h.dispatchNow)
	}
	writeJSON(w, 200, map[string]any{"id": st.ID, "status": st.Status})
}

func (h *Hub) dispatchNow() {
	h.mu.Lock()
	h.dispatchLocked()
	h.mu.Unlock()
}

// submitInternalLocked queues a step on the hub's own behalf (library work).
func (h *Hub) submitInternalLocked(st *hubStep) bool {
	st.ID = randomID(8)
	st.Internal = true
	st.RequesterID, st.RequesterOwner, st.RequesterName = "hub", "", "library"
	st.Status, st.Created, st.Exclude = "queued", time.Now(), map[string]bool{}
	st.subs = map[chan hubEvent]struct{}{}
	if !h.possibleLocked(st) {
		return false
	}
	h.steps[st.ID] = st
	h.rest.stepIn.give()
	h.queue = append(h.queue, st)
	h.dispatchLocked()
	return true
}

func (h *Hub) runnableLocked(st *hubStep) string {
	if st.Kind == "run_plugin" {
		if st.Target != "" {
			t := h.st.Devices[st.Target]
			if t == nil || !h.onlineLocked(t) || !t.lending {
				return "That device isn't lending right now."
			}
			if _, _, ok := h.fits(t, st); !ok {
				return t.Name + " can't run the " + st.Plugin + " Head."
			}
			return ""
		}
		if !h.possibleLocked(st) {
			if st.Private {
				return "None of your own devices with the " + st.Plugin + " Head is lending right now."
			}
			return "No device with the " + st.Plugin + " Head is lending right now."
		}
		return ""
	}
	what := st.Model
	if what == "" {
		what = "a model"
		if len(st.NeedCaps) > 0 {
			what = "a model with " + strings.Join(st.NeedCaps, " and ")
		}
	}
	if st.Target != "" {
		t := h.st.Devices[st.Target]
		switch {
		case t == nil:
			return "That device isn't in this network anymore."
		case !h.onlineLocked(t):
			return t.Name + " is offline."
		case !t.lending || t.draining:
			return t.Name + " isn't lending right now."
		case !t.serving():
			return t.Name + "'s Ollama isn't running."
		case st.Private && !sameOwner(t.Owner, st.RequesterOwner):
			return t.Name + " belongs to " + t.Owner + ". Private chats only run on your own devices."
		case !contains(t.can, "images") && stepImages(st.Messages):
			return imagesNote(t.Name)
		}
		if _, _, ok := h.fits(t, st); !ok {
			if !t.ollamaOK && !t.lendsEngine(st.Model) { // it lends only its engines now
				return t.Name + "'s Ollama isn't running."
			}
			roomy := &hubStep{Model: st.Model, Target: st.Target, Private: st.Private, RequesterOwner: st.RequesterOwner, NeedCaps: st.NeedCaps, Kind: st.Kind, Exclude: st.Exclude}
			if _, _, ok := h.fits(t, roomy); ok && st.NeedCtx > 0 {
				return t.Name + " doesn't lend " + what + " with enough room for this much text."
			}
			return t.Name + " doesn't lend " + what + "."
		}
		return ""
	}
	if !h.possibleLocked(st) {
		roomy := &hubStep{Model: st.Model, Private: st.Private, RequesterOwner: st.RequesterOwner, NeedCaps: st.NeedCaps, Kind: st.Kind, Exclude: st.Exclude}
		if st.NeedCtx > 0 && h.possibleLocked(roomy) {
			return fmt.Sprintf("No device lending %s has room for this much text (about %dK tokens).", what, (st.NeedCtx+999)/1000)
		}
		if st.Private {
			return "None of your own devices is lending " + what + " right now."
		}
		return "No device is lending " + what + " right now."
	}
	return ""
}

func (h *Hub) handleCancel(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.steps[r.PathValue("id")]
	if st == nil || st.RequesterID != d.ID {
		writeErr(w, 404, "unknown step")
		return
	}
	switch st.Status {
	case "queued", "assigned": // a computer that has just been given it hears so with its first word, if it ever got it
		h.finishLocked(st, nil, "cancelled", "")
	case "running":
		st.CancelReq = true
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (h *Hub) handleEvents(w http.ResponseWriter, r *http.Request, d *hubDevice) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	h.mu.Lock()
	st := h.steps[r.PathValue("id")]
	if st == nil || st.RequesterID != d.ID {
		h.mu.Unlock()
		writeErr(w, 404, "unknown step")
		return
	}
	replay := h.replayLocked(st)
	terminal := isTerminal(st.Status)
	ch := make(chan hubEvent, 4096)
	if !terminal {
		st.subs[ch] = struct{}{}
	}
	h.mu.Unlock()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	for _, ev := range replay {
		writeSSE(w, "", ev)
	}
	fl.Flush()
	if terminal {
		return
	}
	defer func() {
		h.mu.Lock()
		delete(st.subs, ch)
		h.mu.Unlock()
	}()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeSSE(w, "", ev)
			fl.Flush()
			if ev.Type == "done" || ev.Type == "error" || ev.Type == "cancelled" {
				return
			}
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		case <-h.stop:
			return
		}
	}
}

func writeSSE(w http.ResponseWriter, event string, v any) {
	b, _ := json.Marshal(v)
	if event != "" {
		fmt.Fprintf(w, "event: %s\n", event)
	}
	fmt.Fprintf(w, "data: %s\n\n", b)
}

func (h *Hub) replayLocked(st *hubStep) []hubEvent {
	var out []hubEvent
	if st.Assigned != "" && st.Status != "queued" {
		if d := h.st.Devices[st.Assigned]; d != nil {
			out = append(out, hubEvent{Type: "assigned", Device: d.ID, DeviceName: d.Name, Owner: d.Owner, Model: st.RunModel})
		}
	}
	if st.Note != "" {
		out = append(out, hubEvent{Type: "note", Reason: st.Note})
	}
	if st.Text.Len() > 0 || st.Thinking.Len() > 0 {
		out = append(out, hubEvent{Type: "delta", Content: st.Text.String(), Thinking: st.Thinking.String()})
	}
	if st.StatusMsg != "" && !isTerminal(st.Status) {
		out = append(out, hubEvent{Type: "status", Reason: st.StatusMsg, Fraction: st.Fraction})
	}
	for i := range st.Files {
		out = append(out, hubEvent{Type: "file", File: &st.Files[i]})
	}
	switch st.Status {
	case "queued":
		out = append(out, hubEvent{Type: "queued"})
	case "done":
		stats := st.Stats
		out = append(out, hubEvent{Type: "done", Stats: &stats, Credits: st.Credits, Free: st.Free})
	case "failed":
		out = append(out, hubEvent{Type: "error", Error: st.Err})
	case "cancelled":
		stats := st.Stats
		out = append(out, hubEvent{Type: "cancelled", Stats: &stats, Credits: st.Credits, Free: st.Free})
	}
	return out
}

func isTerminal(s string) bool { return s == "done" || s == "failed" || s == "cancelled" }

func (st *hubStep) emit(ev hubEvent) {
	for ch := range st.subs {
		select {
		case ch <- ev:
		default: // reader is hopelessly behind; it can reconnect and replay
			close(ch)
			delete(st.subs, ch)
		}
	}
}

func (st *hubStep) closeSubs() {
	for ch := range st.subs {
		close(ch)
	}
	st.subs = map[chan hubEvent]struct{}{}
}

// ---------- lifecycle ----------

func (h *Hub) requeueLocked(st *hubStep, reason string, exclude bool) {
	if st.CancelReq { // whoever asked doesn't want it any more: no other computer need begin it
		h.finishLocked(st, nil, "cancelled", "")
		return
	}
	if exclude && st.Assigned != "" {
		st.Exclude[st.Assigned] = true
		if st.Target == st.Assigned {
			// It was for that computer alone, so nobody else may take it: its asker hears why at once
			// (Dec 22 2026: a picture FX1 had no memory for waited 30 s for nobody, and then failed as
			// something no device can run).
			h.finishLocked(st, nil, "failed", h.saidByLocked(st.Assigned, reason))
			return
		}
	}
	if st.Attempts >= maxAttempts {
		h.finishLocked(st, nil, "failed", "Gave up after "+fmt.Sprint(st.Attempts)+" tries. Last problem: "+reason)
		return
	}
	st.Status, st.gaveUp = "queued", ""
	if exclude {
		st.gaveUp = h.saidByLocked(st.Assigned, reason)
	}
	st.Assigned = ""
	st.Text.Reset()
	st.Thinking.Reset()
	st.StatusMsg, st.Fraction, st.Files, st.Note = "", 0, nil, ""
	st.unrunnable, st.stillAt = time.Time{}, time.Time{}
	st.placeAt = time.Now() // only from here on it waits for a computer: a message may have been at that one for longer than queueTimeout
	h.queue = append(h.queue, st)
	st.emit(hubEvent{Type: "requeued", Reason: reason})
	h.dispatchLocked()
}

// movesOnLocked says whether a step has stood still long enough for its computer's own person, with another computer free that
// can do it as well: that one begins anew what the first may be hours from ending. One that's for that computer alone waits.
func (h *Hub) movesOnLocked(st *hubStep, now time.Time) bool {
	if st.stillAt.IsZero() || now.Sub(st.stillAt) < yoursMovesOn || st.Target != "" || st.Attempts >= maxAttempts {
		return false
	}
	for id, d := range h.st.Devices {
		if id == st.Assigned || !h.readyLocked(d) || h.elsewhereLocked(d) > 0 {
			continue
		}
		if model, _, ok := h.fits(d, st); ok && !h.fullLocked(d, model) && !h.keptFreeLocked(d, st) {
			return true
		}
	}
	return false
}

// notPickedUpLocked is for a step that was handed to a computer and never taken up. That happens when the computer
// calls its waiting request off in that very moment (its Ollama has just stopped, say): one that's for it alone is
// handed to it once more.
func (h *Hub) notPickedUpLocked(st *hubStep, d *hubDevice) {
	h.requeueLocked(st, d.Name+" didn't pick it up", st.Target != d.ID || st.Attempts > 1)
}

// neverGotLocked gives out again what d was given and never got: its question for work was called off in that very
// moment. A computer that does one step at a time asks for another only when it's at none, and says so within a second
// when it has begun one. Without this the step waited until ackAfter, and so did everything else for d.
func (h *Hub) neverGotLocked(d *hubDevice) {
	if d.slots > 1 {
		return
	}
	for _, st := range h.steps {
		if st.Assigned == d.ID && st.Status == "assigned" && time.Since(st.LastProgress) > time.Second {
			h.requeueLocked(st, d.Name+" never got it", st.Attempts > 1)
		}
	}
}

// saidByLocked is why a computer gave a step back, as a sentence that names it.
func (h *Hub) saidByLocked(id, reason string) string {
	reason = strings.TrimSpace(reason)
	d := h.st.Devices[id]
	switch {
	case d == nil || strings.Contains(reason, d.Name):
	case reason == "":
		reason = d.Name + " gave it back"
	default:
		reason = d.Name + ": " + reason
	}
	if reason != "" && !strings.ContainsAny(reason[len(reason)-1:], ".!?…") {
		reason += "."
	}
	return reason
}

// finishLocked ends a step, charges credits and records it.
func (h *Hub) finishLocked(st *hubStep, worker *hubDevice, status, errMsg string) {
	st.Status = status
	st.Err = errMsg
	st.Finished = time.Now()
	h.removeFromQueueLocked(st)
	if worker != nil && st.Kind == "run_plugin" {
		worker.lastHead = st.Finished
	}
	if worker != nil && (status == "done" || status == "cancelled") {
		h.noteWorkerStepLocked(st, worker, status)
	}
	if worker != nil && !st.Internal && (status == "done" || status == "cancelled") {
		st.Credits, st.Free = h.chargeLocked(st, worker)
	}
	if st.Internal {
		st.Free = true
	}
	stats := st.Stats
	switch status {
	case "done":
		st.emit(hubEvent{Type: "done", Stats: &stats, Credits: st.Credits, Free: st.Free})
	case "cancelled":
		st.emit(hubEvent{Type: "cancelled", Stats: &stats, Credits: st.Credits, Free: st.Free})
	default:
		st.emit(hubEvent{Type: "error", Error: errMsg})
	}
	st.closeSubs()
	if st.onDone != nil {
		st.onDone(h, st)
	}
	sum := StepSummary{
		ID: st.ID, At: st.Finished, Requester: st.RequesterOwner, RequesterDevice: st.RequesterName, RequesterID: st.RequesterID,
		Model: st.RunModel, Purpose: st.Purpose, Tokens: st.Stats.EvalCount, PromptTokens: st.Stats.PromptEvalCount,
		TokPerSec: st.Stats.TokPerSec(), Credits: st.Credits, Free: st.Free, Status: status, Error: errMsg,
	}
	if st.Internal {
		sum.Requester = "network"
	}
	if !st.AssignedAt.IsZero() {
		sum.WaitSec = round1(st.AssignedAt.Sub(st.Created).Seconds())
	}
	if sum.Model == "" {
		sum.Model = st.Model
	}
	if st.Kind == "run_plugin" {
		if sum.Model == "" {
			sum.Model = st.Plugin + " Head"
		}
		h.pluginStepDoneLocked(st, worker, status)
	} else if sum.Model == "" && st.Kind != "" && st.Kind != "chat" {
		sum.Model = strings.Replace(st.Kind, "run_", "test run: ", 1)
	}
	if worker != nil {
		sum.Worker, sum.WorkerDevice, sum.WorkerID = worker.Owner, worker.Name, worker.ID
	}
	h.st.Recent = append(h.st.Recent, sum)
	if len(h.st.Recent) > recentKeep {
		h.st.Recent = h.st.Recent[len(h.st.Recent)-recentKeep:]
	}
	h.dirty = true
}

// modelWeight makes bigger models cost more per token: 8B is the reference.
func modelWeight(paramsB float64) float64 {
	if paramsB <= 8 {
		return 1
	}
	return round2(paramsB / 8)
}

func (h *Hub) chargeLocked(st *hubStep, worker *hubDevice) (float64, bool) {
	params := 0.0
	for _, m := range worker.models {
		if normModel(m.Name) == normModel(st.RunModel) {
			params = m.ParamsB
		}
	}
	credits := round2((float64(st.Stats.EvalCount) + 0.1*float64(st.Stats.PromptEvalCount)) / 1000 * modelWeight(params))
	note := fmt.Sprintf("%s on %s", st.RunModel, worker.Name)
	if st.Kind == "run_plugin" {
		// Plugins are priced by the time they hold the device: 2 credits a minute, never more
		// than the hub itself saw pass between handing the step out and its end.
		secs := float64(st.Stats.TotalDuration) / 1e9
		if wall := time.Since(st.AssignedAt).Seconds(); secs < 0 || secs > wall {
			secs = wall
		}
		credits = round2(secs / 30)
		note = fmt.Sprintf("%s Head on %s", st.Plugin, worker.Name)
	}
	if sameOwner(worker.Owner, st.RequesterOwner) {
		return 0, true // your own devices are free
	}
	if credits > 0 {
		h.st.Balances[ownerKey(st.RequesterOwner)] -= credits
		h.st.Balances[ownerKey(worker.Owner)] += credits
		h.addTxLocked(LedgerTx{At: time.Now(), From: st.RequesterOwner, To: worker.Owner, Amount: credits,
			Note: note, StepID: st.ID})
	}
	if st.Kind == "run_plugin" {
		// A Head bridges what models can't do well with a deterministic tool, so its owner
		// earns extra whenever it runs for someone else: half the time charge again, and never
		// less than a small flat amount (a tool that finishes in a second still did the job).
		// The network mints the bonus; the asker pays only the normal charge.
		bonus := round2(math.Max(pluginBonusMin, credits*pluginBonusShare))
		h.st.Balances[ownerKey(worker.Owner)] += bonus
		h.addTxLocked(LedgerTx{At: time.Now(), From: "network", To: worker.Owner, Amount: bonus,
			Note: "Head bonus: " + st.Plugin, StepID: st.ID})
	}
	if credits <= 0 {
		return 0, false
	}
	return credits, false
}

func (h *Hub) addTxLocked(tx LedgerTx) {
	h.st.Ledger = append(h.st.Ledger, tx)
	if len(h.st.Ledger) > ledgerKeep {
		h.st.Ledger = h.st.Ledger[len(h.st.Ledger)-ledgerKeep:]
	}
	h.dirty = true
}

func (h *Hub) monitor() {
	next := time.Now().Add(monitorEvery)
	for h.waitMonitor(next) { // pace.go
		h.mu.Lock()
		now := time.Now()
		for _, d := range h.st.Devices {
			if d.online && now.Sub(d.lastSeen) >= offlineAfter {
				d.online = false
				d.lending = false
				h.dropWaiterLocked(d.ID)
				log.Printf("hub: %s went offline", d.Name)
			}
		}
		for id, st := range h.steps {
			switch st.Status {
			case "assigned", "running":
				d := h.st.Devices[st.Assigned]
				switch {
				case d == nil || !h.onlineLocked(d):
					gone := "the device went offline"
					if d != nil {
						gone = d.Name + " went offline"
					}
					h.requeueLocked(st, gone, true)
				case st.Status == "assigned" && now.Sub(st.LastProgress) > ackAfter:
					h.notPickedUpLocked(st, d)
				case st.Status == "running" && now.Sub(st.LastProgress) > stallAfter:
					h.requeueLocked(st, d.Name+" stopped responding", true)
				case st.Status == "running" && h.movesOnLocked(st, now):
					h.requeueLocked(st, d.Name+"'s own programs need it", true)
				}
			case "queued":
				if h.possibleLocked(st) || h.backSoonLocked(st) {
					st.unrunnable = time.Time{}
				} else if st.unrunnable.IsZero() {
					st.unrunnable = now
				} else if now.Sub(st.unrunnable) > 30*time.Second {
					why := "No device that can run this is lending right now."
					if st.gaveUp != "" { // it had one: which, and what became of it
						why = st.gaveUp + " No other device that can run this is lending right now."
					}
					h.finishLocked(st, nil, "failed", why)
				}
				if h.waitsForPlaceLocked(st) { // that time doesn't count, also not later on, when whoever held it up is at work there
					st.placeAt = now
				}
				if st.Status == "queued" && min(now.Sub(st.Created), now.Sub(st.placeAt)) > queueTimeout {
					h.finishLocked(st, nil, "failed", "Waited too long for a free device.")
				}
			default:
				if now.Sub(st.Finished) > 10*time.Minute {
					delete(h.steps, id)
				}
			}
		}
		h.libraryTickLocked(now)
		h.dispatchLocked()
		if h.dirty {
			h.saveLocked()
		}
		next = now.Add(h.monitorPaceLocked())
		h.mu.Unlock()
	}
}

func atoiDefault(s string, def int) int {
	var v int
	if _, err := fmt.Sscan(s, &v); err != nil {
		return def
	}
	return v
}
