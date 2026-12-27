//go:build orchestra

package main

import "os"

// Built with -tags orchestra, a Chimera lets its orchestrator be switched on before it's ready (orchestratorTried): a copy for
// finding out how well models lead (orchestrator/trial.py). In a network it asks no computer but those CHIMERA_TRIAL_ON names,
// with commas between them. No release is built like that.
func init() {
	orchestratorTried = true
	trialBuild = "a trial build, not a release"
	trialOnly = trialNames(os.Getenv("CHIMERA_TRIAL_ON"))
}
