package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// hostsItsOwn is an app that hosts a closed network of its own, on a port of its own and unseen from outside.
func hostsItsOwn(t *testing.T, port int) (*App, error) {
	t.Helper()
	t.Setenv("CHIMERA_NO_AUTOPOOL", "1")
	a := NewApp(t.TempDir(), 0, port, "http://127.0.0.1:1")
	t.Cleanup(func() { a.stopHosting(); a.quitOnce.Do(func() { close(a.quit) }) })
	a.updateConfig(func(c *Config) { c.Owner, c.DeviceName, c.AutoJoin, c.HostPort = "Alex", "Host", false, port })
	return a, a.startHosting()
}

// Joining another network with a wrong address, a computer that hosts one keeps its own. It had been stopped before the
// address was tried, and everybody in it was without one.
func TestAWrongAddressLeavesAHostItsNetwork(t *testing.T) {
	port := freePort(t)
	a, err := hostsItsOwn(t, port)
	if err != nil {
		t.Fatal(err)
	}
	own := a.config().HubID
	join := func(address, invite string) (int, string) {
		b, _ := json.Marshal(map[string]string{"address": address, "invite": invite, "owner": "Alex", "device_name": "Host"})
		req := httptest.NewRequest("POST", "/api/network/join", bytes.NewReader(b))
		req.Host = "127.0.0.1:7470"
		req.Header.Set("X-Chimera", "1")
		w := httptest.NewRecorder()
		a.routes().ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	hosts := func() bool { return a.hostingView().Enabled && a.config().Hosting }
	if code, body := join("127.0.0.1:1", "x"); code != 409 {
		t.Errorf("a wrong address: %d %s", code, body)
	}
	other := newReachRig(t)
	if code, body := join(other.homeAddr, "not it"); code != 409 {
		t.Errorf("a wrong code: %d %s", code, body)
	}
	if !hosts() || a.config().HubID != own || !a.config().Joined() {
		t.Errorf("its own network is gone: hosting %v, in %q", hosts(), a.config().HubID)
	}
	// Its own network by another of its addresses is still its own.
	if code, body := join(fmt.Sprintf("localhost:%d", port), a.hostingView().Invite); code != 200 || !hosts() {
		t.Errorf("its own: %d %s, hosting %v", code, body, hosts())
	}
	if code, body := join(other.homeAddr, other.hub.Invite()); code != 200 {
		t.Fatalf("another one: %d %s", code, body)
	}
	if hosts() || a.config().HubID != other.hub.HubID() || !a.config().Joined() {
		t.Errorf("in the other one: hosting %v, in %q", hosts(), a.config().HubID)
	}
}

// Another program has the port at this computer's own address alone: the hub gets the rest of it, and nobody comes
// through. That's said, not that this computer may be on another network than the host.
func TestAPortAnotherProgramHasToo(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	other := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "not me", 404) })}
	go func() { _ = other.Serve(ln) }()
	defer other.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	if _, err := hostsItsOwn(t, port); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("port %d", port)) || strings.Contains(err.Error(), "same network") {
		t.Errorf("hosting ends with %v", err)
	}
}
