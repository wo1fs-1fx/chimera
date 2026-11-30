package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The network is named after the computer that hosts it, and follows a rename, unless
// it was given a name of its own; one named before this (after its owner) follows too.
func TestTheNetworkIsNamedAfterItsHostsComputer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.json")
	os.WriteFile(path, []byte(`{"hub_id":"abc123","name":"wo1fs's network","invite":"x","owner":"wo1fs"}`), 0o644)
	h := NewHub(path, 0)
	h.EnsureName("wo1fs's network")
	h.FollowName("FX3")
	if h.Name() != "FX3's network" {
		t.Fatalf("a network named after its owner: %q", h.Name())
	}
	h.FollowName("Studio")
	if h.Name() != "Studio's network" {
		t.Fatalf("after a rename: %q", h.Name())
	}
	h.FollowName("  ")
	if h.Name() != "Studio's network" {
		t.Fatalf("an empty name: %q", h.Name())
	}
	h.SetName("Friends")
	h.FollowName("FX3")
	if h.Name() != "Friends" {
		t.Fatalf("a name of its own: %q", h.Name())
	}
	fresh := NewHub(filepath.Join(dir, "new.json"), 0)
	fresh.EnsureName("Me's network")
	fresh.FollowName("FX9")
	if fresh.Name() != "FX9's network" {
		t.Fatalf("a new network: %q", fresh.Name())
	}
}
