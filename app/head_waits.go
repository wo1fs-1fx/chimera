package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// head_waits.go: a picture or 3D tool takes turns with models for its computer's graphics card (gpu_heads.go), and isn't
// offered to the network meanwhile. When nothing else can do what's asked, a chat waits for its turn. Until 1.3.7 it was
// told that the computer had no such tool, though that was only writing an answer for another chat (FX4, Dec 25 2026).
// What a game asks for waits as well: when the model that asked runs on the computer that draws, it has only just let go
// of the card, and all the work went to the others.

var (
	headWaitLook = 1500 * time.Millisecond // how often it's looked whether the tool is back
	headWaitMost = 30 * time.Minute        // longer than most answers take
)

// cardBusy is what has the graphics card a Head waits for, as the network hears of it (pauseGPUHeads).
func cardBusy(p PluginInfo) (by string, waits bool) {
	by, ok := strings.CutPrefix(p.Note, headPaused)
	by, waits = strings.CutSuffix(by, headPausedBy)
	return by, ok && waits
}

// cardTaken says whether another computer's graphics card is with a model now, so that its picture and 3D tools wait.
func (a *App) cardTaken(m assetMaker) bool {
	return m.Device != "" && a.node != nil && slices.ContainsFunc(a.node.devices(), func(d DeviceView) bool {
		return d.ID == m.Device && slices.ContainsFunc(d.Profile.Plugins, func(p PluginInfo) bool { _, waits := cardBusy(p); return waits })
	})
}

// mayRunHeads says whether a request may go to a computer's Heads, and whether the computer is the person's own.
func mayRunHeads(d DeviceView, owner string, scope pluginScope) (may, mine bool) {
	mine = sameOwner(d.Owner, owner)
	return d.Online && d.Lending && (scope.Target == "" || d.ID == scope.Target) && (mine || !scope.Private && d.LendPlugins), mine
}

// waitingHeads is the Heads that could take a request but for the model that has their computer's graphics card now, on
// the computers it may go to, the best one first.
func waitingHeads(devs []DeviceView, owner, text, mime string, scope pluginScope) []PluginCandidate {
	var out []PluginCandidate
	for _, d := range devs {
		may, mine := mayRunHeads(d, owner, scope)
		var ps []PluginInfo
		for _, p := range d.Profile.Plugins {
			if _, waits := cardBusy(p); may && waits && (mine || !p.NotLent) {
				p.Have = true
				ps = append(ps, p)
			}
		}
		for _, c := range pluginCandidatesFrom(ps, text, mime) {
			c.waits = true
			out = append(out, c)
		}
	}
	rankPluginCandidates(out)
	return out
}

// headsInNetwork asks the hub which Heads could take a request, and when there are none, which could once their
// computer's graphics card is free.
func (a *App) headsInNetwork(ctx context.Context, c *HubClient, text, mime string, scope pluginScope) ([]PluginCandidate, error) {
	cands, err := c.Plugins(ctx, text, mime, scope)
	if err == nil && len(cands) == 0 {
		cands = waitingHeads(a.node.devices(), a.config().Owner, text, mime, scope)
	}
	return cands, err
}

// waitForHead waits while the only computers with a Head have their graphics card with something else, and says so.
func (a *App) waitForHead(ctx context.Context, id string, scope pluginScope, status func(string)) error {
	busy := ""
	for begun := time.Now(); ; {
		there := false
		for _, d := range a.node.devices() {
			may, mine := mayRunHeads(d, a.config().Owner, scope)
			for _, p := range d.Profile.Plugins {
				by, waits := cardBusy(p)
				if !may || p.ID != id || !mine && p.NotLent {
					continue
				} else if p.Have {
					return nil
				} else if waits {
					busy, there = fmt.Sprintf("%s's graphics card is with %s right now", d.Name, by), true
					status(busy + ". " + p.Name + " comes after it.")
				}
			}
		}
		switch {
		case busy == "": // it didn't wait for that: whoever is asked for it says what's wrong
			return nil
		case !there:
			return errors.New("The computer with the tool for this has gone or can't run it any more. Try again, or pick another one.")
		case time.Since(begun) > headWaitMost:
			return fmt.Errorf("%s, and that for more than %d minutes. Try again later, or pick another computer.", busy, int(headWaitMost.Minutes()))
		}
		if rest(ctx, headWaitLook) != nil {
			return ctx.Err()
		}
	}
}
