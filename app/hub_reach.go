package main

// Keeping to a network (Dec 10 2026, for a weekend away with the laptop). A computer that's
// in a network stays in it. The host tells its computers every way to reach it with each
// heartbeat (NetInfo.Addrs: its Tailscale address and its home-network one), and a computer
// that has Tailscale itself moves to the host's Tailscale address, which works from
// anywhere, so taking a laptop away from home changes nothing. When the address a computer
// uses stops answering, it looks for the same host (by its hub id) at the host's other
// addresses, at the pool address and on the Wi-Fi it's on, and keeps looking every
// half-minute, after ten minutes every two; meanwhile chats run on its own models without waiting on the host (hubAway).
//
// Before, a minute without its host made a computer leave the network and, finding no open
// host on the Wi-Fi it was on, host a network of its own there, open to anyone on that
// Wi-Fi (a hotel's), and lend to it; or join a stranger's open network found on it. It
// never moved back on its own, and a restart of the host longer than a minute split the
// pool. Now a computer leaves only when the person says so (Leave network, Join a
// different network); one that was never in a network still finds or hosts one as before
// (autoPool).
//
// A computer sends its token only to an address that answered as its own hub: an
// unauthenticated ping first, whose hub_id must be the one it knows (sameHubAt).

import (
	"context"
	"errors"
	"log"
	"net"
	"strconv"
	"strings"
	"time"
)

// HubAddr is one way to reach a hub: an ip:port and what kind of address it is.
type HubAddr struct {
	Addr string `json:"addr"`
	Kind string `json:"kind"` // "tailscale" or "lan"
}

// How a computer keeps to its network (variables, so tests can run it faster).
var (
	hubAwayAfter   = 20 * time.Second // the hub this long out of reach: chats run here without waiting on it
	hubLookAfter   = 20 * time.Second // ...and the computer starts looking for it at its other addresses
	hubLookEvery   = 30 * time.Second // ...and goes on looking this often
	tailscaleEvery = 2 * time.Minute  // a computer on the hub's home address tries its Tailscale one this often
	watchTick      = 5 * time.Second  // staleHubWatch's looks come at least this far apart (watchRest, pace.go)
	beatEvery      = 3 * time.Second  // the heartbeat (membershipLoop)
)

const hubAskTimeout = 4 * time.Second // one ping of a candidate address

// hubAddrsHere is how this computer's hub on port can be reached: its Tailscale and
// home-network addresses (localAddresses' labels), not other networks'.
func hubAddrsHere(port int) []HubAddr {
	var out []HubAddr
	for _, a := range localAddresses() {
		kind := ""
		switch a.Label {
		case "Tailscale":
			kind = "tailscale"
		case "Same Wi-Fi / local network":
			kind = "lan"
		default:
			continue
		}
		out = append(out, HubAddr{Addr: net.JoinHostPort(a.IP, strconv.Itoa(port)), Kind: kind})
	}
	return out
}

// addrsLocked is the hub's addresses as it tells them, looked at again every half-minute
// (a Tailscale address comes and goes with Tailscale).
func (h *Hub) addrsLocked() []HubAddr {
	if h.addrsHere == nil {
		return nil
	}
	if h.addrsAt.IsZero() || time.Since(h.addrsAt) > 30*time.Second {
		h.addrs, h.addrsAt = h.addrsHere(), time.Now()
	}
	return h.addrs
}

// haveTailscale says this computer has a Tailscale address now. A variable, so tests can
// say yes or no.
var haveTailscale = func() bool {
	for _, a := range localAddresses() {
		if a.Label == "Tailscale" {
			return true
		}
	}
	return false
}

// discoverHubs finds the hosts on this Wi-Fi (discoverNetworks). A variable, so tests can
// stand a host in without the real discovery port.
var discoverHubs = func() []DiscoveredNet { return discoverNetworks(1200*time.Millisecond, "") }

// hubHello is what a hub's ping says.
type hubHello struct {
	App     string `json:"app"`
	Name    string `json:"name"`
	Proto   int    `json:"proto"`
	Version string `json:"version"`
	HubID   string `json:"hub_id"` // "" from hubs before Dec 10 2026
}

// Hello asks what answers at the client's address, sending no token.
func (c *HubClient) Hello(ctx context.Context) (hubHello, error) {
	var v hubHello
	if _, err := c.call(ctx, "GET", "/v1/ping", nil, &v); err != nil {
		return v, err
	}
	if v.App != "chimera-hub" {
		return v, errors.New("something answered at that address, but it isn't a Chimera hub")
	}
	return v, nil
}

// sameHubAt says the hub with this id answers at addr. Only then is the computer's token sent
// there: a stranger's computer at the home network's address on another Wi-Fi gets a ping
// with no token, and a stranger's hub isn't taken for ours.
func sameHubAt(addr, hubID string) bool {
	if addr == "" || hubID == "" {
		return false
	}
	c, err := NewHubClient(addr, "")
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), hubAskTimeout)
	defer cancel()
	v, err := c.Hello(ctx)
	return err == nil && v.HubID == hubID
}

// hostOf is an address's host part (the address itself when it has no port).
func hostOf(addr string) string {
	addr = strings.TrimSpace(addr)
	if i := strings.Index(addr, "://"); i >= 0 {
		addr = addr[i+3:]
	}
	addr = strings.TrimRight(addr, "/")
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return addr
}

// viaTailscale says addr is a Tailscale address: one the hub calls so, an address in
// Tailscale's 100.64.0.0/10 or fd7a:115c:a1e0::/48, or a MagicDNS name (….ts.net).
func viaTailscale(addr string, known []HubAddr) bool {
	for _, k := range known {
		if k.Addr == addr && k.Kind == "tailscale" {
			return true
		}
	}
	h := strings.ToLower(hostOf(addr))
	if strings.HasSuffix(h, ".ts.net") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		return tailscaleNet.Contains(v4)
	}
	return tailscaleNet6.Contains(ip)
}

var tailscaleNet6 = mustCIDR("fd7a:115c:a1e0::/48")

// hubVia is how this computer reaches its network now, for Settings: "tailscale", "lan" or "".
func hubVia(cfg Config) string {
	if !cfg.Joined() || cfg.Hosting {
		return ""
	}
	if viaTailscale(cfg.HubAddress, cfg.HubAddrs) {
		return "tailscale"
	}
	for _, k := range cfg.HubAddrs {
		if k.Addr == cfg.HubAddress && k.Kind == "lan" {
			return "lan"
		}
	}
	if ip := net.ParseIP(hostOf(cfg.HubAddress)); ip != nil && ip.IsPrivate() {
		return "lan"
	}
	return ""
}

// hubAway says this computer is in a network whose host hasn't answered for a while (and
// isn't the host itself), so a chat runs here without waiting on it, and the Heads are
// looked for here.
func (a *App) hubAway() bool {
	cfg := a.config()
	return cfg.Joined() && !cfg.Hosting && a.node.hubDownFor() >= hubAwayAfter
}

// askHub says a request should go through the network's hub: this computer is in a network,
// the request isn't kept here (Offline), and the hub answers.
func (a *App) askHub(offline bool) bool {
	return a.config().Joined() && !offline && !a.hubAway()
}

// moveHub has this computer reach its network at addr from now on, keeping its token, if it's
// still in the network it was in (from). The heartbeat goes at once, and, when the old address
// is dead, the lending loop's wait for work there is called off.
func (a *App) moveHub(from Config, addr, why string, dead bool) bool {
	moved := false
	a.updateConfig(func(c *Config) {
		if c.HubAddress == from.HubAddress && c.Token == from.Token && c.HubID == from.HubID {
			c.HubAddress, moved = addr, true
		}
	})
	if !moved {
		return false
	}
	name := from.NetworkName
	if name == "" {
		name = "the network"
	}
	log.Printf("Reaching %s at %s now (%s)", name, addr, why)
	if dead {
		a.node.interruptPoll()
	} else {
		signal1(a.node.beatNow)
	}
	return true
}

// preferTailscale moves a computer that reaches its hub at the host's home-network address to
// the host's Tailscale address, when both have Tailscale and the hub answers there: the
// address that keeps working when a laptop leaves home.
func (a *App) preferTailscale(cfg Config) bool {
	if !cfg.Joined() || cfg.Hosting || cfg.HubID == "" || viaTailscale(cfg.HubAddress, cfg.HubAddrs) || !haveTailscale() {
		return false
	}
	for _, k := range cfg.HubAddrs {
		if k.Kind != "tailscale" || k.Addr == cfg.HubAddress {
			continue
		}
		if sameHubAt(k.Addr, cfg.HubID) {
			return a.moveHub(cfg, k.Addr, "over Tailscale, which works away from home too", false)
		}
	}
	return false
}

// findHubAgain looks for the network's hub when the address this computer uses for it has
// stopped answering: the hub's Tailscale addresses (with Tailscale here), the pool address,
// the hub on this Wi-Fi (discovery, by its id), then its home-network addresses. It moves
// only to the same hub, keeping its token, and never leaves the network or hosts one: when
// nothing answers it says so once and the next look comes in half a minute.
func (a *App) findHubAgain(cfg Config, said *bool) bool {
	if !cfg.Joined() || cfg.Hosting {
		return false
	}
	// The hub at the address answers but no longer knows this computer's token (its record
	// went): join it again there with the invite, since it's the same network.
	if a.node.hubRefused() {
		if sameHubAt(cfg.HubAddress, cfg.HubID) || cfg.HubID == "" && cfg.HubAddress == cfg.pool() {
			err := a.joinNetwork(cfg.HubAddress, cfg.Invite, cfg.Owner, cfg.DeviceName)
			if err == nil {
				log.Printf("Joined %s again at %s (it had forgotten this computer)", cfg.NetworkName, cfg.HubAddress)
				a.lendIfWanted()
				return true
			}
			log.Printf("Couldn't join %s again at %s: %v", cfg.NetworkName, cfg.HubAddress, err)
			return false
		}
		a.node.hubStrange()
		if cfg.HubID == "" {
			a.sayKeeping(cfg, said)
			return false
		}
		// Another network's hub answers there now. Its own may have moved, and is looked for below.
	}
	if cfg.HubID == "" {
		// In the network since before hubs said their id, and not heard from it since: the
		// pool address is the only place it's looked for, as before (with the invite).
		if p := cfg.pool(); p != "" && p != cfg.HubAddress {
			if err := a.joinNetwork(p, cfg.Invite, cfg.Owner, cfg.DeviceName); err == nil {
				log.Printf("Rejoined the pool at %s", p)
				a.lendIfWanted()
				return true
			}
		}
		a.sayKeeping(cfg, said)
		return false
	}
	tried := map[string]bool{cfg.HubAddress: true}
	try := func(addr, why string) bool {
		if addr == "" || tried[addr] {
			return false
		}
		tried[addr] = true
		return sameHubAt(addr, cfg.HubID) && a.moveHub(cfg, addr, why, true)
	}
	if haveTailscale() {
		for _, k := range cfg.HubAddrs {
			if k.Kind == "tailscale" && try(k.Addr, "over Tailscale") {
				return true
			}
		}
	}
	if try(cfg.pool(), "the pool address") {
		return true
	}
	for _, n := range discoverHubs() {
		if n.HubID == cfg.HubID && try(n.Address, "found on this Wi-Fi") {
			return true
		}
	}
	for _, k := range cfg.HubAddrs {
		if k.Kind != "tailscale" && try(k.Addr, "on the home network") {
			return true
		}
	}
	a.sayKeeping(cfg, said)
	return false
}

// sayKeeping logs once, until the hub is reached again, that this computer keeps to its
// network rather than leaving it.
func (a *App) sayKeeping(cfg Config, said *bool) {
	if said != nil && *said {
		return
	}
	if said != nil {
		*said = true
	}
	name := cfg.NetworkName
	if name == "" {
		name = "its network"
	}
	log.Printf("Can't reach %s at %s or anywhere else it's been; staying in it and looking again every half-minute, later every two (chats run on this computer meanwhile)", name, cfg.HubAddress)
}
