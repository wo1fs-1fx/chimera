package main

// Cable pairs (Dec 13 2026, the user's ask after a Thunderbolt 5 cable joined their two laptops):
// two computers joined by a Thunderbolt cable run one model as one. llama.cpp's RPC does the work:
// the helper runs llama.cpp's layer server (ggml-rpc-server), which holds part of the model's layers
// in its memory and runs them, and the host runs llama-server with the rest, reaching the helper over
// the cable. On FX2 (36 GB) and FX1 (24 GB), Qwen4 35B at 8 bits (60 GB on disk) wrote 30 tokens a
// second that way, where neither could hold it alone; over Wi-Fi the same split stalled every half
// second (Thunderbolt: 0.6 ms a round trip, 64 Gb/s; Wi-Fi: 8-15 ms, with stalls of 250 ms).
//
// This file is what both computers do: find the cable (a Thunderbolt Bridge with the address macOS
// gives itself when nothing hands it one, 169.254.x.x), listen on that address alone (pairListenPort,
// so only the computer at the other end reaches it), say so in the heartbeat (CableLink), find which
// of the network's computers is at the other end (/pair/hello, sent from this computer's own cable
// address: macOS sends 169.254 traffic out the Wi-Fi unless a socket is bound to the cable's), and,
// on the helper, run the layer server for the host when the person has allowed it there ("Lend this
// computer's memory over the cable"). The host's side (the pair as one of its engines, the setup,
// copying a model over the cable) is cable_pair.go.

import (
	"bytes"
	"context"
	"debug/macho"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	pairListenPort = 7476             // the pair listener, on the cable's own address
	pairPingEvery  = 20 * time.Second // a host tells its helper it still wants the layers
	pairPingLapse  = 90 * time.Second // a helper whose host hasn't said so for this long lets them go
	pairPeerEvery  = 10 * time.Second // how often the computer found at the other end is asked again
	pairProbeEvery = 30 * time.Second // and a computer not found there
)

var pairLayersPort = 50052 // the layer server's own default port, another when it's taken (a variable, for tests)

// cableSupported: pairs run on Macs with Apple silicon (llama.cpp's Metal build), where a
// Thunderbolt Bridge joins two computers with no setup at all.
func cableSupported() bool { return runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" }

// CableLink is a cable on this computer, as the heartbeat tells the network: its address on the
// cable, its pair listener's port, and the computers found at the other end.
type CableLink struct {
	IP          string      `json:"ip"`
	Port        int         `json:"port"`
	Iface       string      `json:"iface,omitempty"`
	Peers       []CablePeer `json:"peers,omitempty"`
	LendsMemory bool        `json:"lends_memory,omitempty"` // a computer at the other end may use this one's memory
}

// CablePeer is a computer found at the other end of a cable.
type CablePeer struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

// PairView is a pair this computer is part of, as the heartbeat tells the network (the Network
// page draws the two as one).
type PairView struct {
	Role     string  `json:"role"` // "host" (runs the model's server) or "helper" (holds some of its layers)
	Peer     string  `json:"peer"`
	PeerName string  `json:"peer_name"`
	Engine   string  `json:"engine,omitempty"` // the host's engine: the model's name in the network
	Model    string  `json:"model"`
	State    string  `json:"state"`           // a host's engine: stopped, starting, ready, stopping, error; a helper: holding
	Share    int     `json:"share,omitempty"` // the helper's share of the layers, percent
	HoldsGB  float64 `json:"holds_gb,omitempty"`
	TokS     float64 `json:"tok_s,omitempty"`
	Lent     bool    `json:"lent,omitempty"` // the network may use it
	Why      string  `json:"why,omitempty"`  // why it can't run now
}

// pairHello is what a computer says of itself over the cable.
type pairHello struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	LendsMemory bool    `json:"lends_memory"`
	Layers      bool    `json:"layers"` // it has llama.cpp's layer server
	Server      bool    `json:"server"` // it has llama-server
	UsableGB    float64 `json:"usable_gb"`
	RAMGB       float64 `json:"ram_gb"`
	Chip        string  `json:"chip"`
	Holding     string  `json:"holding,omitempty"` // the computer whose layers it holds now

	Llama llamaHello `json:"llama"` // which llama.cpp it has (cable_llama.go)
}

type cableAddr struct{ IP, Iface string }

// cableAddrs are this computer's addresses on Thunderbolt cables: a Thunderbolt Bridge (bridge0
// on a Mac) with the address it gives itself when nothing hands it one, as on a cable between two
// computers. With no cable plugged in the bridge has no address.
func cableAddrs() []cableAddr {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []cableAddr
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagUp == 0 || !(strings.HasPrefix(ifc.Name, "bridge") || strings.HasPrefix(ifc.Name, "thunderbolt")) {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			if ip4 := ipn.IP.To4(); ip4 != nil && ip4.IsLinkLocalUnicast() {
				out = append(out, cableAddr{ip4.String(), ifc.Name})
			}
		}
	}
	return out
}

// cableSaved is pairs.json: what the person set here.
type cableSaved struct {
	LendMemory bool       `json:"lend_memory,omitempty"` // a computer at the other end of a cable may use this one's memory
	Folders    []string   `json:"folders,omitempty"`     // folders of models the person added
	Programs   string     `json:"programs,omitempty"`    // a folder holding llama.cpp's programs, picked by the person
	OwnLlama   bool       `json:"own_llama,omitempty"`   // the person asked for Chimera's own instead (cable_llama.go)
	Pairs      []PairSpec `json:"pairs,omitempty"`       // the pairs this computer hosts
}

// CableManager is this computer's cables and pairs.
type CableManager struct {
	app    *App
	path   string // pairs.json
	port   int    // the pair listener's port (pairListenPort; tests use their own)
	addrsF func() []cableAddr

	mu       sync.Mutex
	st       cableSaved
	ver      int // counts changes to st.Pairs (the engines' list follows it)
	addrs    []cableAddr
	peers    map[string]cablePeerSeen // the computers at the other end, by device id
	tried    map[string]time.Time     // when a computer's cable address was last asked
	servers  map[string]*http.Server  // the listeners, by address
	layers   *layerServer             // the layer server this computer runs for a host
	layersMu sync.Mutex               // one layer server start at a time
	hosting  map[string]*hostLink     // the pairs hosted here whose helper holds layers now, by engine id
	job      *CableJob
	jobN     int
	jobStop  context.CancelFunc
	progs    llamaPrograms
	progsAt  time.Time
	unfit    map[string]unfitLayers // device id → the layer server there that the llama-server here couldn't use (cable_llama.go)
	noRPC    string                 // the llama-server here that was built without RPC (programKey)
	kick     chan struct{}
	stopping bool
}

type cablePeerSeen struct {
	hello pairHello
	ip    string // its cable address
	port  int    // its listener
	from  string // this computer's cable address it answered on
	at    time.Time
}

func NewCableManager(app *App, dataDir string) *CableManager {
	c := &CableManager{app: app, path: filepath.Join(dataDir, "pairs.json"), port: pairListenPort,
		peers: map[string]cablePeerSeen{}, tried: map[string]time.Time{}, servers: map[string]*http.Server{},
		hosting: map[string]*hostLink{}, kick: make(chan struct{}, 1)}
	if cableSupported() {
		c.addrsF = cableAddrs // elsewhere none are looked for (tests give their own)
	}
	// A test copy of Chimera: a pretend cable on this address and port (two copies on one computer,
	// each its own port), so a pair can be tried without a second computer.
	if v := os.Getenv("CHIMERA_TEST_CABLE"); v != "" {
		if host, port, err := net.SplitHostPort(v); err == nil && net.ParseIP(host) != nil {
			if n, err := strconv.Atoi(port); err == nil && n > 0 {
				c.port = n
				c.addrsF = func() []cableAddr { return []cableAddr{{IP: host, Iface: "test"}} }
			}
		}
	}
	if b, err := os.ReadFile(c.path); err == nil {
		if err := json.Unmarshal(b, &c.st); err != nil {
			log.Printf("cable: pairs.json: %v", err)
		}
	}
	c.ver = 1
	return c
}

func (c *CableManager) saveLocked() {
	b, _ := json.MarshalIndent(c.st, "", "  ")
	tmp := c.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err == nil {
		_ = os.Rename(tmp, c.path)
	}
}

// version counts changes to the pairs hosted here: the engines' list is made again when it moves.
func (c *CableManager) version() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ver
}

func (c *CableManager) Start() {
	if c.addrsF == nil {
		return
	}
	c.dropOldLlamas() // cable_llama.go
	go c.loop()
}

// Kick has the next look come now.
func (c *CableManager) Kick() {
	if c == nil {
		return
	}
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

func (c *CableManager) loop() {
	for {
		c.mu.Lock()
		stop := c.stopping
		c.mu.Unlock()
		if stop {
			return
		}
		c.tick()
		select {
		case <-time.After(c.rest()): // pace.go
		case <-c.kick:
		}
	}
}

func (c *CableManager) tick() {
	var addrs []cableAddr
	if c.addrsF != nil {
		addrs = c.addrsF()
	}
	changed := c.syncListeners(addrs)
	if c.findPeers(addrs) {
		changed = true
	}
	if c.watchLayers(addrs) {
		changed = true
	}
	if c.llamaMovedOn() { // cable_llama.go
		changed = true
	}
	if changed {
		c.app.notify()
	}
}

// syncListeners listens on each cable address, and stops listening on one that's gone.
func (c *CableManager) syncListeners(addrs []cableAddr) bool {
	want := map[string]cableAddr{}
	for _, a := range addrs {
		want[a.IP] = a
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := len(addrs) != len(c.addrs)
	for i := range addrs {
		if i < len(c.addrs) && c.addrs[i] != addrs[i] {
			changed = true
		}
	}
	c.addrs = addrs
	for ip, s := range c.servers {
		if _, ok := want[ip]; !ok {
			s.Close()
			delete(c.servers, ip)
			changed = true
		}
	}
	for ip := range want {
		if c.servers[ip] != nil {
			continue
		}
		ln, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(c.port)))
		if err != nil {
			log.Printf("cable: can't listen on %s: %v", ip, err)
			continue
		}
		srv := &http.Server{Handler: c.handler(), ReadHeaderTimeout: 10 * time.Second}
		go srv.Serve(ln)
		c.servers[ip] = srv
		log.Printf("cable: a cable on %s (%s); listening for the computer at the other end", ip, want[ip].Iface)
		changed = true
	}
	if len(addrs) == 0 && len(c.peers) > 0 {
		c.peers = map[string]cablePeerSeen{}
		changed = true
	}
	return changed
}

// boundClient is a client whose connections leave from this computer's address on the cable:
// macOS sends 169.254 traffic out the Wi-Fi unless a socket is bound to the cable's own address.
func boundClient(from string, timeout time.Duration) *http.Client {
	d := &net.Dialer{Timeout: 3 * time.Second}
	if ip := net.ParseIP(from); ip != nil {
		d.LocalAddr = &net.TCPAddr{IP: ip}
	}
	return &http.Client{Timeout: timeout, Transport: &http.Transport{Proxy: nil, DialContext: d.DialContext,
		MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second, DisableCompression: true}}
}

// findPeers asks the network's computers that have a cable, at their cable addresses, who they
// are: those that answer over this computer's cable are at the other end of it.
func (c *CableManager) findPeers(addrs []cableAddr) bool {
	if len(addrs) == 0 || c.app.node == nil {
		return false
	}
	me := c.app.config().DeviceID
	type try struct {
		id, ip, from string
		port         int
	}
	var tries []try
	now := time.Now()
	c.mu.Lock()
	for _, d := range c.app.node.devices() {
		if d.ID == me || !d.Online {
			continue
		}
		for _, l := range d.Cable {
			if net.ParseIP(l.IP) == nil || l.Port <= 0 {
				continue
			}
			key := l.IP + ":" + strconv.Itoa(l.Port)
			if p, ok := c.peers[d.ID]; ok && p.ip == l.IP && p.port == l.Port {
				if now.Sub(p.at) < pairPeerEvery {
					continue
				}
				tries = append(tries, try{d.ID, l.IP, p.from, l.Port})
				continue
			}
			if now.Sub(c.tried[key]) < pairProbeEvery {
				continue
			}
			c.tried[key] = now
			for _, a := range addrs {
				tries = append(tries, try{d.ID, l.IP, a.IP, l.Port})
			}
		}
	}
	c.mu.Unlock()
	if len(tries) == 0 {
		return false
	}
	type got struct {
		try
		h   pairHello
		err error
	}
	res := make(chan got, len(tries))
	for _, t := range tries {
		go func(t try) {
			h, err := c.askHello(t.from, t.ip, t.port)
			res <- got{t, h, err}
		}(t)
	}
	// Every answer first, then the lock: a computer asked who it is takes its own lock to answer,
	// and two computers asking each other at once while holding theirs would each wait out the other.
	answers := make([]got, 0, len(tries))
	for range tries {
		answers = append(answers, <-res)
	}
	changed := false
	found := map[string]bool{}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, g := range answers {
		if g.err != nil || g.h.ID != g.id {
			continue
		}
		found[g.id] = true
		old, had := c.peers[g.id]
		if !had || old.hello != g.h || old.ip != g.ip {
			changed = true
			if !had {
				log.Printf("cable: %s is at the other end of the cable (%s, from %s)", g.h.Name, g.ip, g.from)
			}
		}
		c.peers[g.id] = cablePeerSeen{hello: g.h, ip: g.ip, port: g.port, from: g.from, at: time.Now()}
	}
	// One that was found and didn't answer now is gone.
	for _, t := range tries {
		if p, ok := c.peers[t.id]; ok && !found[t.id] && p.ip == t.ip && p.from == t.from {
			delete(c.peers, t.id)
			log.Printf("cable: %s no longer answers over the cable", p.hello.Name)
			changed = true
		}
	}
	return changed
}

func (c *CableManager) askHello(from, ip string, port int) (pairHello, error) {
	var h pairHello
	cl := boundClient(from, 3*time.Second)
	defer cl.CloseIdleConnections()
	resp, err := cl.Get("http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + "/pair/hello")
	if err != nil {
		return h, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return h, fmt.Errorf("hello: %s", resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&h)
	return h, err
}

// askAgain has the computers at the other end of the cables asked again at the next look ("Check
// again"; a computer that just allowed its memory to be used says so then).
func (c *CableManager) askAgain() {
	c.mu.Lock()
	for id, p := range c.peers {
		p.at = time.Time{}
		c.peers[id] = p
	}
	c.tried = map[string]time.Time{}
	c.unfit, c.noRPC = nil, "" // a pair whose programs didn't fit may be tried again
	c.mu.Unlock()
}

// peer is the computer with this device id at the other end of a cable, if it's there now.
func (c *CableManager) peer(id string) (cablePeerSeen, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.peers[id]
	return p, ok
}

// Peers are the computers at the other end of this computer's cables, by name.
func (c *CableManager) Peers() []cablePeerSeen {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]cablePeerSeen, 0, len(c.peers))
	for _, p := range c.peers {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].hello.Name < out[j].hello.Name })
	return out
}

// Report is what the heartbeat says of this computer's cables and pairs.
func (c *CableManager) Report() ([]CableLink, []PairView) {
	if c == nil {
		return nil, nil
	}
	c.mu.Lock()
	var links []CableLink
	for _, a := range c.addrs {
		l := CableLink{IP: a.IP, Port: c.port, Iface: a.Iface, LendsMemory: c.st.LendMemory}
		for _, p := range c.peers {
			if p.from == a.IP {
				l.Peers = append(l.Peers, CablePeer{ID: p.hello.ID, Name: p.hello.Name, IP: p.ip, Port: p.port})
			}
		}
		sort.Slice(l.Peers, func(i, j int) bool { return l.Peers[i].Name < l.Peers[j].Name })
		links = append(links, l)
	}
	var pairs []PairView
	if ls := c.layers; ls != nil && ls.running() {
		pairs = append(pairs, PairView{Role: "helper", Peer: ls.host, PeerName: ls.hostName, Model: ls.model, State: "holding", HoldsGB: ls.holdsGB})
	}
	specs := append([]PairSpec(nil), c.st.Pairs...)
	c.mu.Unlock()
	for _, p := range specs {
		pairs = append(pairs, c.hostView(p))
	}
	return links, pairs
}

// ---------- the pair listener ----------

func (c *CableManager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /pair/hello", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, c.hello())
	})
	mux.HandleFunc("POST /pair/layers", func(w http.ResponseWriter, r *http.Request) {
		d, ok := c.caller(w, r)
		if !ok {
			return
		}
		var req struct {
			Model   string  `json:"model"`
			HoldsGB float64 `json:"holds_gb"`
		}
		_ = readJSON(r, &req, 1<<14)
		local, _, _ := net.SplitHostPort(r.Context().Value(http.LocalAddrContextKey).(net.Addr).String())
		port, err := c.startLayers(r.Context(), local, d.ID, d.Name, req.Model, req.HoldsGB)
		if err != nil {
			code := 500
			var ce *cableErr
			if errors.As(err, &ce) {
				code = ce.code
			}
			writeErr(w, code, err.Error())
			return
		}
		writeJSON(w, 200, map[string]any{"port": port})
	})
	mux.HandleFunc("POST /pair/ping", func(w http.ResponseWriter, r *http.Request) {
		d, ok := c.caller(w, r)
		if !ok {
			return
		}
		c.mu.Lock()
		ls := c.layers
		holding := ls != nil && ls.host == d.ID && ls.running()
		if holding {
			ls.ping = time.Now()
		}
		c.mu.Unlock()
		if !holding {
			writeErr(w, 404, "Not holding layers for "+d.Name+" now.")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /pair/layers/stop", func(w http.ResponseWriter, r *http.Request) {
		d, ok := c.caller(w, r)
		if !ok {
			return
		}
		c.stopLayersFor(d.ID, d.Name+" let them go")
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /pair/models", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := c.caller(w, r); !ok {
			return
		}
		writeJSON(w, 200, c.Models(r.Context()))
	})
	mux.HandleFunc("GET /pair/file", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := c.caller(w, r); !ok {
			return
		}
		c.serveModelFile(w, r)
	})
	mux.HandleFunc("GET /pair/program/{name}", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := c.caller(w, r); !ok {
			return
		}
		c.serveProgram(w, r, r.PathValue("name"))
	})
	return mux
}

type cableErr struct {
	code int
	msg  string
}

func (e *cableErr) Error() string { return e.msg }

func (c *CableManager) hello() pairHello {
	cfg := c.app.config()
	sys := c.app.sysInfo()
	usable, _ := usableMemory(sys)
	pr := c.programs()
	llama := c.llamaSays(pr)
	c.mu.Lock()
	defer c.mu.Unlock()
	h := pairHello{Llama: llama, ID: cfg.DeviceID, Name: cfg.DeviceName, Version: Version, LendsMemory: c.st.LendMemory,
		Layers: pr.Layers != "", Server: pr.Server != "", UsableGB: usable, RAMGB: sys.RAMGB, Chip: sys.Chip}
	if ls := c.layers; ls != nil && ls.running() {
		h.Holding = ls.hostName
	}
	return h
}

// caller is the computer asking: one of this computer's network (as its latest view of the
// network has it), online, asking from the cable address it says is its own. Anything else is
// refused: only hello answers anyone at the other end of the cable.
func (c *CableManager) caller(w http.ResponseWriter, r *http.Request) (DeviceView, bool) {
	id := r.Header.Get("X-Chimera-Device")
	from, _, _ := net.SplitHostPort(r.RemoteAddr)
	if id != "" && c.app.node != nil {
		for _, d := range c.app.node.devices() {
			if d.ID != id || !d.Online {
				continue
			}
			for _, l := range d.Cable {
				if l.IP == from {
					return d, true
				}
			}
		}
	}
	writeErr(w, 403, "Only a computer of this computer's network, at the other end of the cable, may ask that.")
	return DeviceView{}, false
}

// noAnswer is what a person is told when nothing answers at the other end of the cable.
func noAnswer(p cablePeerSeen) error {
	return fmt.Errorf("%s didn't answer over the cable. Is Chimera open there?", p.hello.Name)
}

// ask sends a request to a computer at the other end of the cable, as this computer.
func (c *CableManager) ask(ctx context.Context, p cablePeerSeen, method, path string, body any, out any, timeout time.Duration) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+net.JoinHostPort(p.ip, strconv.Itoa(p.port))+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("X-Chimera-Device", c.app.config().DeviceID)
	req.Header.Set("Content-Type", "application/json")
	cl := boundClient(p.from, timeout)
	defer cl.CloseIdleConnections()
	resp, err := cl.Do(req)
	if err != nil {
		return noAnswer(p)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return &cableErr{resp.StatusCode, e.Error}
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// ---------- the layer server, on the helper ----------

// layerServer is llama.cpp's layer server, run here for a host at the other end of the cable.
type layerServer struct {
	host, hostName, model string
	ip                    string
	port                  int
	holdsGB               float64
	cmd                   *exec.Cmd
	watch                 *childWatch
	exited                chan struct{}
	ping                  time.Time
	started               time.Time
}

func (ls *layerServer) running() bool {
	if ls == nil || ls.exited == nil {
		return false
	}
	select {
	case <-ls.exited:
		return false
	default:
		return true
	}
}

// startLayers starts the layer server on this computer's cable address ip for host, or finds
// it running for it, and gives its port.
func (c *CableManager) startLayers(ctx context.Context, ip, host, hostName, model string, holdsGB float64) (int, error) {
	c.layersMu.Lock()
	defer c.layersMu.Unlock()
	name := c.app.config().DeviceName
	c.mu.Lock()
	lend := c.st.LendMemory
	ls := c.layers
	c.mu.Unlock()
	if !lend {
		return 0, &cableErr{403, name + " hasn't turned on \"Lend this computer's memory over the cable\": in Chimera on " + name + ", Models → Advanced → Cable pairs."}
	}
	if ls.running() {
		if ls.host != host {
			return 0, &cableErr{409, name + " is holding layers for " + ls.hostName + " now."}
		}
		c.mu.Lock()
		ls.ping, ls.model, ls.holdsGB = time.Now(), model, holdsGB
		c.mu.Unlock()
		return ls.port, nil
	}
	prog := c.programs().Layers
	if prog == "" {
		return 0, &cableErr{412, name + " doesn't have llama.cpp's layer server (ggml-rpc-server): in Chimera on " + name + ", Models → Advanced → Cable pairs gets it."}
	}
	if c.app.ollama != nil {
		c.app.unloadIdleOllama(ctx) // the layers need its memory: Ollama's idle models go
	}
	c.app.comfy.LetGo(nil) // and Chimera's own ComfyUI, if it's idle
	port := pairLayersPort
	if ln, err := net.Listen("tcp", net.JoinHostPort(ip, strconv.Itoa(port))); err == nil {
		ln.Close()
	} else if ln, err := net.Listen("tcp", net.JoinHostPort(ip, "0")); err == nil {
		port = ln.Addr().(*net.TCPAddr).Port
		ln.Close()
	} else {
		return 0, fmt.Errorf("can't listen on the cable (%s): %v", ip, err)
	}
	logs := filepath.Join(c.app.dataDir, "engines")
	_ = os.MkdirAll(logs, 0o755)
	logPath := filepath.Join(logs, "cable-layers.log")
	logf, err := os.Create(logPath)
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(prog, "-H", ip, "-p", strconv.Itoa(port))
	cmd.Dir = filepath.Dir(prog)
	cmd.Env = engineEnv()
	cmd.Stdout, cmd.Stderr = logf, logf
	newProcessGroup(cmd)
	hideWindow(cmd)
	started := time.Now()
	if err := cmd.Start(); err != nil {
		logf.Close()
		return 0, fmt.Errorf("couldn't start the layer server: %v", err)
	}
	exited := make(chan struct{})
	watch := startWatchdog(cmd, "")
	go func() {
		_ = cmd.Wait()
		logf.Close()
		close(exited)
	}()
	ls = &layerServer{host: host, hostName: hostName, model: model, ip: ip, port: port, holdsGB: holdsGB, cmd: cmd,
		watch: watch, exited: exited, ping: time.Now(), started: started}
	// Ready once it takes a connection on the cable.
	deadline := time.Now().Add(layersStart)
	for {
		d := net.Dialer{Timeout: time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}
		if conn, err := d.Dial("tcp", net.JoinHostPort(ip, strconv.Itoa(port))); err == nil {
			conn.Close()
			break
		}
		select {
		case <-exited:
			last := endLine(logPath, started)
			if last == "" {
				last = "no word why"
			}
			stopLayerProc(ls)
			return 0, fmt.Errorf("the layer server stopped as it started: %s", last)
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			stopLayerProc(ls)
			return 0, errors.New("the layer server didn't start taking connections")
		}
	}
	c.mu.Lock()
	c.layers = ls
	c.mu.Unlock()
	log.Printf("cable: holding layers for %s (%s) on %s:%d", hostName, model, ip, port)
	c.app.notify()
	return port, nil
}

func stopLayerProc(ls *layerServer) {
	if ls == nil || ls.cmd == nil {
		return
	}
	ls.watch.stop()
	_ = interruptGroup(ls.cmd)
	select {
	case <-ls.exited:
	case <-time.After(5 * time.Second):
		killGroup(ls.cmd)
		<-ls.exited
	}
}

// stopLayersFor stops the layer server if it holds host's layers.
func (c *CableManager) stopLayersFor(host, why string) {
	c.mu.Lock()
	ls := c.layers
	if ls == nil || ls.host != host {
		c.mu.Unlock()
		return
	}
	c.layers = nil
	c.mu.Unlock()
	stopLayerProc(ls)
	log.Printf("cable: let go of %s's layers: %s", ls.hostName, why)
	c.app.notify()
}

// watchLayers lets the layers go when their host stopped asking for them, the person took back
// this computer's memory, or the cable went.
func (c *CableManager) watchLayers(addrs []cableAddr) bool {
	c.mu.Lock()
	ls := c.layers
	if ls == nil {
		c.mu.Unlock()
		return false
	}
	why := ""
	onCable := false
	for _, a := range addrs {
		if a.IP == ls.ip {
			onCable = true
		}
	}
	switch {
	case !ls.running():
		why = "the layer server stopped by itself"
	case !c.st.LendMemory:
		why = "this computer's memory isn't lent over the cable now"
	case !onCable:
		why = "the cable is gone"
	case time.Since(ls.ping) > pairPingLapse:
		why = ls.hostName + " stopped asking for them"
	}
	if why == "" {
		c.mu.Unlock()
		return false
	}
	c.layers = nil
	c.mu.Unlock()
	stopLayerProc(ls)
	log.Printf("cable: let go of %s's layers: %s", ls.hostName, why)
	return true
}

// Holding is the computer whose layers this one holds now ("" for none): it lends none of its
// own models meanwhile (node.go), since they'd need the memory the layers have.
func (c *CableManager) Holding() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ls := c.layers; ls.running() {
		return ls.hostName
	}
	return ""
}

// Stop ends the listeners, the layer server and the pairs' links (Chimera is quitting).
func (c *CableManager) Stop() {
	defer c.Kick() // its loop ends too
	c.mu.Lock()
	c.stopping = true
	ls := c.layers
	c.layers = nil
	for ip, s := range c.servers {
		s.Close()
		delete(c.servers, ip)
	}
	if c.jobStop != nil {
		c.jobStop()
	}
	hosts := make([]*hostLink, 0, len(c.hosting))
	for _, h := range c.hosting {
		hosts = append(hosts, h)
	}
	c.mu.Unlock()
	stopLayerProc(ls)
	for _, h := range hosts {
		h.end()
	}
}

// ---------- llama.cpp's programs ----------

// llamaPrograms are llama.cpp's programs a pair runs: llama-server on the host, the layer server
// on the helper. A build of the same commit on both computers: their wire format has to match.
type llamaPrograms struct {
	Server string `json:"server,omitempty"`
	Layers string `json:"layers,omitempty"`
}

// programs finds llama.cpp's programs here (kept 10 seconds).
func (c *CableManager) programs() llamaPrograms {
	c.mu.Lock()
	if time.Since(c.progsAt) < 10*time.Second {
		p := c.progs
		c.mu.Unlock()
		return p
	}
	picked, own, ver := c.st.Programs, c.st.OwnLlama, c.ver
	c.mu.Unlock()
	p := withOwnLlama(c.app.dataDir, picked, own, findLlamaPrograms(c.app.dataDir, picked)) // cable_llama.go
	c.mu.Lock()
	if c.ver == ver { // else they changed while they were looked for
		c.progs, c.progsAt = p, time.Now()
	}
	c.mu.Unlock()
	return p
}

func (c *CableManager) forgetPrograms() {
	c.mu.Lock()
	c.progsAt = time.Time{}
	c.mu.Unlock()
}

// llamaFolders are where llama.cpp's programs are looked for, in order: Chimera's own copy
// (what a pair got from the computer at the other end), a folder the person picked, CHIMERA_LLAMA_CPP,
// builds in ~/chimera-tools, then the command path and Homebrew's.
func llamaFolders(dataDir, picked string) []string {
	dirs := append(placedLlamas(dataDir, picked), filepath.SplitList(os.Getenv("PATH"))...)
	return append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
}

// placedLlamas are those of them where a llama.cpp was put for pairs.
func placedLlamas(dataDir, picked string) []string {
	dirs := []string{filepath.Join(dataDir, "llama.cpp")}
	if picked != "" {
		dirs = append(dirs, picked, filepath.Join(picked, "bin"), filepath.Join(picked, "build", "bin"))
	}
	if d := os.Getenv("CHIMERA_LLAMA_CPP"); d != "" {
		dirs = append(dirs, d, filepath.Join(d, "bin"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		builds, _ := filepath.Glob(filepath.Join(home, "chimera-tools", "llama.cpp*", "build*", "bin"))
		more, _ := filepath.Glob(filepath.Join(home, "chimera-tools", "llama.cpp*", "bin"))
		builds = append(builds, more...)
		sort.Slice(builds, func(i, j int) bool { return modTime(builds[i]).After(modTime(builds[j])) })
		dirs = append(dirs, builds...)
	}
	return dirs
}

func modTime(p string) time.Time {
	if st, err := os.Stat(p); err == nil {
		return st.ModTime()
	}
	return time.Time{}
}

func isProgram(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0
}

func findLlamaPrograms(dataDir, picked string) llamaPrograms {
	var both, server, layers llamaPrograms
	for _, d := range llamaFolders(dataDir, picked) {
		if d == "" {
			continue
		}
		s := filepath.Join(d, "llama-server")
		l := ""
		for _, n := range []string{"ggml-rpc-server", "rpc-server"} {
			if isProgram(filepath.Join(d, n)) {
				l = filepath.Join(d, n)
				break
			}
		}
		hasS := isProgram(s)
		if hasS && l != "" && both.Server == "" {
			both = llamaPrograms{s, l}
		}
		if hasS && server.Server == "" {
			server.Server = s
		}
		if l != "" && layers.Layers == "" {
			layers.Layers = l
		}
	}
	if both.Server != "" { // both from one build, when there's one
		return both
	}
	return llamaPrograms{Server: server.Server, Layers: layers.Layers}
}

// bindsItself says whether a llama-server sends its layer server connections from the address
// GGML_RPC_BIND names (a local change to llama.cpp's RPC transport, made Dec 13 2026): then it
// reaches the helper straight over the cable. Without it, Chimera passes the connection on
// (cableForwarder).
func bindsItself(server string) bool {
	files := []string{server}
	more, _ := filepath.Glob(filepath.Join(filepath.Dir(server), "libggml-rpc*.dylib"))
	files = append(files, more...)
	for _, f := range files {
		if fileHasBytes(f, []byte("GGML_RPC_BIND")) {
			return true
		}
	}
	return false
}

var bytesSeen = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

func fileHasBytes(path string, want []byte) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 512<<20 {
		return false
	}
	key := fmt.Sprintf("%s|%d|%d|%s", path, st.Size(), st.ModTime().UnixNano(), want)
	bytesSeen.Lock()
	v, ok := bytesSeen.m[key]
	bytesSeen.Unlock()
	if ok {
		return v
	}
	b, err := os.ReadFile(path)
	v = err == nil && bytes.Contains(b, want)
	bytesSeen.Lock()
	bytesSeen.m[key] = v
	bytesSeen.Unlock()
	return v
}

// selfContained says whether a program runs on its own: it loads only the system's libraries, so
// a copy of it alone runs on another Mac (llama.cpp built with BUILD_SHARED_LIBS=OFF; the official
// releases load their own libraries beside them).
func selfContained(path string) bool {
	var libs []string
	if f, err := macho.Open(path); err == nil {
		libs, err = f.ImportedLibraries()
		f.Close()
		if err != nil {
			return false
		}
	} else if ff, err := macho.OpenFat(path); err == nil {
		defer ff.Close()
		found := false
		for _, a := range ff.Arches {
			if a.Cpu == macho.CpuArm64 {
				if libs, err = a.ImportedLibraries(); err != nil {
					return false
				}
				found = true
			}
		}
		if !found {
			return false
		}
	} else {
		return false
	}
	for _, l := range libs {
		if !strings.HasPrefix(l, "/usr/lib/") && !strings.HasPrefix(l, "/System/") {
			return false
		}
	}
	return true
}

// trimCable keeps what a heartbeat says of cables and pairs to sizes a hub keeps for everyone.
func trimCable(links []CableLink, pairs []PairView) ([]CableLink, []PairView) {
	if len(links) > 8 {
		links = links[:8]
	}
	for i := range links {
		if len(links[i].Peers) > 16 {
			links[i].Peers = links[i].Peers[:16]
		}
	}
	if len(pairs) > 8 {
		pairs = pairs[:8]
	}
	return links, pairs
}
