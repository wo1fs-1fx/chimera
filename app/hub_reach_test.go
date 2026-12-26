package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// seenReqs records what reached a server: method, path and the token sent, if any.
type seenReqs struct {
	mu   sync.Mutex
	reqs []string
}

func (s *seenReqs) wrap(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.reqs = append(s.reqs, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		s.mu.Unlock()
		h.ServeHTTP(w, r)
	})
}

func (s *seenReqs) list() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.reqs...)
}

func (s *seenReqs) count(prefix string) int {
	n := 0
	for _, r := range s.list() {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

func addrOf(srv *httptest.Server) string { return strings.TrimPrefix(srv.URL, "http://") }

// reachRig is a hub answering at two addresses, a home-network one and a Tailscale one, as
// the Studio does, and a laptop in its network that joined it at home.
type reachRig struct {
	hub              *Hub
	home, ts         *httptest.Server
	homeAddr, tsAddr string
	homeSeen, tsSeen *seenReqs
	app              *App
}

func newReachRig(t *testing.T) *reachRig {
	t.Helper()
	h := helperTestHub(t)
	r := &reachRig{hub: h, homeSeen: &seenReqs{}, tsSeen: &seenReqs{}}
	r.home = httptest.NewServer(r.homeSeen.wrap(h.routes()))
	r.ts = httptest.NewServer(r.tsSeen.wrap(h.routes()))
	t.Cleanup(r.home.Close)
	t.Cleanup(r.ts.Close)
	r.homeAddr, r.tsAddr = addrOf(r.home), addrOf(r.ts)
	h.mu.Lock()
	h.addrsHere = func() []HubAddr {
		return []HubAddr{{Addr: r.homeAddr, Kind: "lan"}, {Addr: r.tsAddr, Kind: "tailscale"}}
	}
	h.mu.Unlock()
	r.app = NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { r.app.quitOnce.Do(func() { close(r.app.quit) }) })
	if err := r.app.joinNetwork(r.homeAddr, h.Invite(), "Sam", "FX2"); err != nil {
		t.Fatal(err)
	}
	if got := r.app.config().HubID; got != h.HubID() {
		t.Fatalf("joining kept hub id %q, want %q", got, h.HubID())
	}
	r.beat(t)
	waitFor(t, "the hub's addresses kept with the membership", func() bool { return len(r.app.config().HubAddrs) == 2 })
	return r
}

// beat sends one heartbeat and says whether it reached the hub.
func (r *reachRig) beat(t *testing.T) bool {
	t.Helper()
	r.app.node.heartbeat()
	return r.app.node.hubReached()
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	const most = 30 * time.Second // a busy computer takes its time (5 s weren't enough beside nine test programs and a build)
	for end := time.Now().Add(most); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited %s for %s", most, what)
		}
	}
}

func withTailscale(t *testing.T, on bool) {
	old := haveTailscale
	haveTailscale = func() bool { return on }
	t.Cleanup(func() { haveTailscale = old })
}

func withDiscovery(t *testing.T, found func() []DiscoveredNet) {
	old := discoverHubs
	discoverHubs = found
	t.Cleanup(func() { discoverHubs = old })
}

// A hub says its id on its ping and every way to reach it with each heartbeat, and a
// computer keeps them with its membership; Leave forgets them.
func TestAHubSaysItsIDAndAddresses(t *testing.T) {
	r := newReachRig(t)
	c, _ := NewHubClient(r.homeAddr, "")
	v, err := c.Hello(context.Background())
	if err != nil || v.HubID != r.hub.HubID() || v.App != "chimera-hub" {
		t.Fatalf("the ping: %+v %v", v, err)
	}
	cfg := r.app.config()
	if cfg.HubAddrs[0] != (HubAddr{r.homeAddr, "lan"}) || cfg.HubAddrs[1] != (HubAddr{r.tsAddr, "tailscale"}) {
		t.Fatalf("the addresses kept: %+v", cfg.HubAddrs)
	}
	if hubVia(cfg) != "lan" {
		t.Fatalf("joined at home, it's reached %q", hubVia(cfg))
	}
	// A heartbeat that says the same writes nothing; a new address is kept.
	if netChanged(cfg, NetInfo{Name: cfg.NetworkName, HubID: cfg.HubID, Addrs: cfg.HubAddrs}) {
		t.Fatal("the same view counted as a change")
	}
	if netChanged(cfg, NetInfo{HubID: cfg.HubID}) {
		t.Fatal("an older hub's heartbeat, with no addresses, counted as a change")
	}
	if !netChanged(cfg, NetInfo{HubID: cfg.HubID, Addrs: cfg.HubAddrs[:1]}) {
		t.Fatal("a Tailscale address gone wasn't a change")
	}
	r.app.leaveNetwork()
	if cfg := r.app.config(); cfg.HubID != "" || cfg.HubAddrs != nil || cfg.Joined() {
		t.Fatalf("leaving kept %+v", cfg)
	}
}

// With Tailscale on both computers, one that joined at home moves to the hub's Tailscale
// address and works there; without Tailscale here it stays on the home address.
func TestAComputerMovesToItsHubsTailscaleAddress(t *testing.T) {
	r := newReachRig(t)
	withTailscale(t, false)
	if r.app.preferTailscale(r.app.config()) || r.app.config().HubAddress != r.homeAddr {
		t.Fatal("moved to Tailscale with no Tailscale here")
	}
	withTailscale(t, true)
	if !r.app.preferTailscale(r.app.config()) {
		t.Fatal("didn't move to the hub's Tailscale address")
	}
	cfg := r.app.config()
	if cfg.HubAddress != r.tsAddr || hubVia(cfg) != "tailscale" || !cfg.Joined() {
		t.Fatalf("after the move: %+v (via %q)", cfg, hubVia(cfg))
	}
	before := r.tsSeen.count("POST /v1/heartbeat")
	if !r.beat(t) || r.tsSeen.count("POST /v1/heartbeat") != before+1 {
		t.Fatalf("the heartbeat over Tailscale: %v", r.tsSeen.list())
	}
	if r.app.preferTailscale(r.app.config()) {
		t.Fatal("moved again while on the Tailscale address")
	}
	// The ping that checked it sent no token.
	for _, q := range r.tsSeen.list() {
		if strings.HasPrefix(q, "GET /v1/ping") && strings.Contains(q, "Bearer") {
			t.Fatalf("the ping carried the token: %q", q)
		}
	}
}

// Away from home a computer keeps to its network: its home address gone, it moves to the
// hub's Tailscale address; with no address answering it stays in the network, hosts nothing
// and joins nobody else's; a stranger's computer at the home address, at the pool address
// or on the Wi-Fi it's on gets no token; and the hub found again on the Wi-Fi at a new
// address is taken.
func TestAComputerAwayFromHomeKeepsToItsNetwork(t *testing.T) {
	r := newReachRig(t)
	withTailscale(t, true)
	withDiscovery(t, func() []DiscoveredNet { return nil })
	a := r.app
	token := a.config().Token

	r.home.Close() // the laptop leaves home
	if r.beat(t) || a.node.hubDownFor() == 0 || a.node.hubRefused() {
		t.Fatal("the heartbeat to a closed home address reached the hub")
	}
	if a.hubAway() {
		t.Fatal("a moment without the hub counted as away")
	}
	said := false
	if !a.findHubAgain(a.config(), &said) || a.config().HubAddress != r.tsAddr {
		t.Fatalf("didn't move to the Tailscale address: %+v", a.config())
	}
	if !r.beat(t) || a.node.hubDownFor() != 0 {
		t.Fatal("the heartbeat over Tailscale didn't reach the hub")
	}

	// Somewhere with no internet: nothing answers.
	r.ts.Close()
	strangerHub := helperTestHub(t)
	strangerHub.EnsureAutoJoin(true)
	strangerSeen := &seenReqs{}
	stranger := httptest.NewServer(strangerSeen.wrap(strangerHub.routes()))
	defer stranger.Close()
	// A stranger's hub at the address the home network's hub had (on another Wi-Fi), at the
	// pool address and on this Wi-Fi.
	a.updateConfig(func(c *Config) {
		c.HubAddrs = []HubAddr{{Addr: r.tsAddr, Kind: "tailscale"}, {Addr: addrOf(stranger), Kind: "lan"}}
		c.PoolAddr = addrOf(stranger)
	})
	withDiscovery(t, func() []DiscoveredNet {
		return []DiscoveredNet{{HubID: strangerHub.HubID(), Name: "Hotel lobby", Address: addrOf(stranger), AutoJoin: true, Invite: strangerHub.Invite()}}
	})
	for i := 0; i < 3; i++ {
		r.beat(t)
		if a.findHubAgain(a.config(), &said) {
			t.Fatalf("look %d moved to %s", i, a.config().HubAddress)
		}
	}
	cfg := a.config()
	if !cfg.Joined() || cfg.Hosting || cfg.Token != token || cfg.HubID != r.hub.HubID() || cfg.HubAddress != r.tsAddr {
		t.Fatalf("with nothing answering it didn't keep to its network: %+v", cfg)
	}
	a.hubMu.Lock()
	hosting := a.hub != nil
	a.hubMu.Unlock()
	if hosting || !said {
		t.Fatalf("hosting %v, said it's staying %v", hosting, said)
	}
	for _, q := range strangerSeen.list() {
		if q != "GET /v1/ping " {
			t.Fatalf("the stranger's hub got more than a ping with no token: %v", strangerSeen.list())
		}
	}
	strangerHub.mu.Lock()
	joined := len(strangerHub.st.Devices)
	strangerHub.mu.Unlock()
	if joined != 0 {
		t.Fatal("joined the stranger's network")
	}

	// Back home, the hub has a new address on the Wi-Fi, which discovery finds by its id.
	again := httptest.NewServer(r.hub.routes())
	defer again.Close()
	withDiscovery(t, func() []DiscoveredNet {
		return []DiscoveredNet{
			{HubID: strangerHub.HubID(), Address: addrOf(stranger), AutoJoin: true, Invite: strangerHub.Invite()},
			{HubID: r.hub.HubID(), Name: "FX3's network", Address: addrOf(again)},
		}
	})
	if !a.findHubAgain(a.config(), &said) || a.config().HubAddress != addrOf(again) || a.config().Token != token {
		t.Fatalf("didn't take the hub found on the Wi-Fi: %+v", a.config())
	}
	if !r.beat(t) {
		t.Fatal("the heartbeat at the hub's new address didn't reach it")
	}
}

// A hub that answers but has forgotten this computer is joined again with the invite; a
// different hub at the address (another network) isn't joined.
func TestAComputerTheHubForgotJoinsItAgain(t *testing.T) {
	r := newReachRig(t)
	withDiscovery(t, func() []DiscoveredNet { return nil })
	a := r.app
	old := a.config().Token
	r.hub.mu.Lock()
	delete(r.hub.tokens, old)
	r.hub.mu.Unlock()
	if r.beat(t) || !a.node.hubRefused() {
		t.Fatal("the hub that forgot it didn't refuse its heartbeat")
	}
	said := false
	if !a.findHubAgain(a.config(), &said) {
		t.Fatal("didn't join the same network again")
	}
	cfg := a.config()
	if !cfg.Joined() || cfg.Token == old || cfg.HubID != r.hub.HubID() || cfg.HubAddress != r.homeAddr {
		t.Fatalf("after joining again: %+v", cfg)
	}
	if !r.beat(t) {
		t.Fatal("the heartbeat after joining again didn't reach the hub")
	}

	// Another network now answers at the address and doesn't know this computer.
	other := helperTestHub(t)
	other.EnsureAutoJoin(true)
	srv := httptest.NewServer(other.routes())
	defer srv.Close()
	a.updateConfig(func(c *Config) { c.HubAddress, c.HubAddrs = addrOf(srv), nil })
	before := a.config()
	a.node.mu.Lock()
	a.node.lending = true
	a.node.mu.Unlock()
	if r.beat(t) || !a.node.hubRefused() {
		t.Fatal("another network took this computer's token")
	}
	if a.findHubAgain(a.config(), &said) {
		t.Fatal("joined another network that answered at its address")
	}
	if after := a.config(); after.Token != before.Token || after.HubID != r.hub.HubID() {
		t.Fatalf("its membership changed: %+v", after)
	}
	other.mu.Lock()
	n := len(other.st.Devices)
	other.mu.Unlock()
	if n != 0 {
		t.Fatal("the other network has this computer")
	}
	// The page says what that hub said, not that lending goes on once it's back; its own hub is taken
	// where it answers now.
	if v, _, _, _ := a.node.view(true); v.State != "paused" || !strings.Contains(v.Reason, "Join again with the invite code") {
		t.Errorf("the page says %q, %q", v.State, v.Reason)
	}
	a.updateConfig(func(c *Config) { c.HubAddrs = []HubAddr{{Addr: r.tsAddr, Kind: "lan"}} })
	if !a.findHubAgain(a.config(), &said) || a.config().HubAddress != r.tsAddr || !r.beat(t) {
		t.Fatalf("its own hub, at another address, wasn't found: %+v", a.config())
	}
	if v, _, _, _ := a.node.view(true); v.State != "connected" {
		t.Errorf("with its own hub back the page says %q, %q", v.State, v.Reason)
	}
}

// While the network's hub is out of reach a chat runs on this computer at once, with a note,
// rather than wait on the hub; one for another computer's model still asks the hub.
func TestChatsDontWaitOnAHubOutOfReach(t *testing.T) {
	r := newReachRig(t)
	a := r.app
	if !a.askHub(false) || a.askHub(true) || a.hubAway() {
		t.Fatal("with the hub answering, chats should go through it (but not Offline ones)")
	}
	a.node.mu.Lock()
	a.node.downAt = time.Now().Add(-time.Minute)
	a.node.mu.Unlock()
	if !a.hubAway() || a.askHub(false) {
		t.Fatal("a minute without the hub isn't away")
	}
	req := submitReq{Messages: []ChatMessage{{Role: "user", Content: "hello"}}}
	start := time.Now()
	ev := a.runPrompt(context.Background(), req, func(genEvent) {}, nil)
	if time.Since(start) > 2*time.Second || r.homeSeen.count("POST /v1/steps") != 0 {
		t.Fatalf("the chat waited on the hub: %v, %v", time.Since(start), r.homeSeen.list())
	}
	if ev.Type != "error" || !strings.Contains(ev.Error, "Can't reach your network right now") {
		t.Fatalf("with no Ollama here either: %+v", ev)
	}
	req.Target = "fx4"
	a.runPrompt(context.Background(), req, func(genEvent) {}, nil)
	if r.homeSeen.count("POST /v1/steps") != 1 {
		t.Fatalf("a chat for another computer's model didn't ask the hub: %v", r.homeSeen.list())
	}
	// The host itself is never away from its own hub.
	a.updateConfig(func(c *Config) { c.Hosting = true })
	if a.hubAway() {
		t.Fatal("the host counted as away")
	}
}

// The watch itself, faster: a computer moves to the Tailscale address, back to the home one
// when Tailscale stops answering, and with neither answering it stays in its network.
func TestTheWatchKeepsAComputerInItsNetwork(t *testing.T) {
	r := newReachRig(t)
	withTailscale(t, true)
	withDiscovery(t, func() []DiscoveredNet { return nil })
	for _, v := range []struct {
		p *time.Duration
		d time.Duration
	}{{&watchTick, 20 * time.Millisecond}, {&beatEvery, 50 * time.Millisecond}, {&hubLookAfter, 150 * time.Millisecond},
		{&hubLookEvery, 150 * time.Millisecond}, {&tailscaleEvery, 100 * time.Millisecond}, {&hubAwayAfter, 150 * time.Millisecond}} {
		old := *v.p
		*v.p = v.d
		t.Cleanup(func() { *v.p = old })
	}
	a := r.app
	var loops sync.WaitGroup
	t.Cleanup(func() { // stop the loops before the timings go back (cleanups run last first)
		a.quitOnce.Do(func() { close(a.quit) })
		loops.Wait()
	})
	for _, loop := range []func(){a.node.membershipLoop, a.staleHubWatch} {
		loops.Add(1)
		go func() { defer loops.Done(); loop() }()
	}
	waitFor(t, "the move to Tailscale", func() bool { return a.config().HubAddress == r.tsAddr && a.node.hubReached() })
	r.ts.Close() // Tailscale stops at home
	waitFor(t, "the move back to the home address", func() bool { return a.config().HubAddress == r.homeAddr && a.node.hubReached() })
	r.home.Close()
	waitFor(t, "the hub out of reach", func() bool { return a.hubAway() })
	time.Sleep(600 * time.Millisecond) // a few looks
	cfg := a.config()
	a.hubMu.Lock()
	hosting := a.hub != nil
	a.hubMu.Unlock()
	if !cfg.Joined() || cfg.Hosting || hosting || cfg.HubID != r.hub.HubID() {
		t.Fatalf("with no address answering it left or hosted: %+v (hosting %v)", cfg, hosting)
	}
}

// Which addresses are Tailscale's.
func TestWhichAddressesAreTailscales(t *testing.T) {
	known := []HubAddr{{Addr: "10.0.0.5:7480", Kind: "tailscale"}}
	for addr, want := range map[string]bool{
		"100.101.102.103:7480":               true,
		"http://100.64.0.1:7480":             true,
		"[fd7a:115c:a1e0::1]:7480":           true,
		"studio.example-tailnet.ts.net:7480": true,
		"10.0.0.5:7480":                      true, // the hub calls it so
		"192.168.1.20:7480":                  false,
		"100.128.0.1:7480":                   false, // past 100.64.0.0/10
		"studio.local:7480":                  false,
		"127.0.0.1:7480":                     false,
		"":                                   false,
	} {
		if got := viaTailscale(addr, known); got != want {
			t.Errorf("viaTailscale(%q) = %v, want %v", addr, got, want)
		}
	}
	if got := hubVia(Config{HubAddress: "192.168.1.20:7480", Token: "t"}); got != "lan" {
		t.Errorf("a home address: %q", got)
	}
	if got := hubVia(Config{HubAddress: "127.0.0.1:7480", Token: "t", Hosting: true}); got != "" {
		t.Errorf("the host: %q", got)
	}
}

// Started while the way it has kept to its hub is dead, a computer looks for another way at once, not at the watch's next
// look: over Tailscale that was five minutes away, with its network a home address off.
func TestADeadWayAtTheStartIsNoticedAtOnce(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	a.updateConfig(func(c *Config) {
		c.HubAddress, c.Token, c.HubID, c.SetupDone, c.Owner, c.DeviceName = "127.0.0.1:1", "tok", "hub1", true, "Alex", "FX2"
	})
	select { // what the change of settings said
	case <-a.hubWatch.C():
	default:
	}
	a.node.heartbeat()
	select {
	case <-a.hubWatch.C():
	default:
		t.Error("the watch wasn't told that the hub doesn't answer")
	}
	a.node.heartbeat()
	select {
	case <-a.hubWatch.C():
		t.Error("told again and again")
	default:
	}
}

// A computer that starts lending while its network's host is off says so, and not that it lends to it.
func TestLendingToAHostThatIsOffSaysSo(t *testing.T) {
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	t.Cleanup(func() { a.quitOnce.Do(func() { close(a.quit) }) })
	a.updateConfig(func(c *Config) { c.HubAddress, c.Token = "127.0.0.1:1", "tok" })
	a.node.mu.Lock()
	a.node.lending = true
	a.node.mu.Unlock()
	if v, _, _, _ := a.node.view(true); v.State != "connected" {
		t.Errorf("before the first heartbeat: %+v", v)
	}
	a.node.heartbeat()
	if v, _, _, _ := a.node.view(true); v.State != "paused" || v.Reason != "Can't reach the network's host right now. Lending resumes when it's back." {
		t.Errorf("once one got no answer: %+v", v)
	}
}
