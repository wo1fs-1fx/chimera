package main

import (
	"testing"
	"time"
)

// A test's copy keeps to itself: it doesn't look for networks on the Wi-Fi it runs on, and doesn't answer who does.
// An open test host once found the real network that way and joined it.
func TestATestsCopyFindsNoNetworksAndIsntFound(t *testing.T) {
	t.Setenv("CHIMERA_NO_AUTOPOOL", "1")
	t0 := time.Now()
	if nets := discoverNetworks(2*time.Second, ""); len(nets) != 0 || time.Since(t0) > time.Second {
		t.Errorf("it looked around for %s and found %d", time.Since(t0), len(nets))
	}
	h := &Hub{}
	h.startDiscovery()
	defer h.stopDiscovery()
	if h.disco != nil {
		t.Error("it answers who looks for networks")
	}
}
