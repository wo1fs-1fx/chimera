package main

// When this build was made, shown in small text beside the logo (the user's ask, Nov 28:
// every build that night said 0.9.0, so the version alone couldn't tell them apart).
// build.sh sets buildStamp (-X main.buildStamp=<UTC time>); a build without it, a test's
// say, uses its own file's time.

import (
	"os"
	"sync"
	"time"
)

var buildStamp string

var (
	builtOnce sync.Once
	builtTime time.Time
)

// builtAt is when this build was made (zero when it can't be told).
func builtAt() time.Time {
	builtOnce.Do(func() {
		if t, err := time.Parse(time.RFC3339, buildStamp); err == nil {
			builtTime = t
			return
		}
		if exe, err := os.Executable(); err == nil {
			if fi, err := os.Stat(exe); err == nil {
				builtTime = fi.ModTime()
			}
		}
	})
	return builtTime
}

// trialBuild is what a copy that's no release says of itself after its version ("" in a release): it can do something that
// isn't ready (orchestra_try.go). With a word there it isn't taken for a release, by a person or by the tool that packs one.
var trialBuild = ""

// versionWords is the version as --version and the log give it.
func versionWords() string {
	s := Version
	if b := builtWords(); b != "" {
		s += " built " + b
	}
	if trialBuild != "" {
		s += " (" + trialBuild + ")"
	}
	return s
}

// builtWords is builtAt for the state: RFC 3339, or "".
func builtWords() string {
	if t := builtAt(); !t.IsZero() {
		return t.UTC().Format(time.RFC3339)
	}
	return ""
}
