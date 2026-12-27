//go:build orchestra

package main

// Built with -tags orchestra, a Chimera lets its orchestrator be switched on before it's ready (orchestratorTried): a copy for
// finding out how well models lead (orchestrator/measure.py whole). No release is built like that.
func init() {
	orchestratorTried = true
	trialBuild = "a trial build, not a release"
}
