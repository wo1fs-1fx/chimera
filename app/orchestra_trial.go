package main

// A trial build (orchestra_try.go) can be let into its person's network for an hour, beside the Chimera that's in use
// (orchestrator/trial.py). They say which computers it may ask, and it neither sees nor asks another. In a release none of
// this does anything.

import (
	"errors"
	"slices"
	"strings"
	"sync/atomic"
)

// trialOnly are the computers a trial may ask, by name: none until it's told. nil, as in every release, is all there are.
var trialOnly []string

// trialIDs are their ids, as the network last said them.
var trialIDs atomic.Pointer[map[string]bool]

// trialNames reads them, with commas between: never nil, so it's a trial's list even with nobody on it.
func trialNames(s string) []string {
	out := []string{}
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// trialSees is what a trial sees of its network: itself, and the computers it may ask.
func trialSees(snap *NetSnapshot, me string) *NetSnapshot {
	if trialOnly == nil || snap == nil {
		return snap
	}
	s, ids := *snap, map[string]bool{}
	s.Devices = slices.DeleteFunc(slices.Clone(snap.Devices), func(d DeviceView) bool {
		if d.ID != me && slices.ContainsFunc(trialOnly, func(n string) bool { return strings.EqualFold(n, d.Name) }) {
			ids[d.ID] = true
		}
		return d.ID != me && !ids[d.ID]
	})
	trialIDs.Store(&ids)
	return &s
}

// trialMay says why something can't be sent to a computer from here. What names none might go to any.
func trialMay(target string) error {
	if trialOnly == nil {
		return nil
	}
	if ids := trialIDs.Load(); ids != nil && (*ids)[target] {
		return nil
	}
	return errors.New("this trial of the orchestrator may only ask " + firstNonEmpty(andList(trialOnly), "this computer"))
}
