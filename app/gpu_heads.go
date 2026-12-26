package main

import (
	"slices"
	"sync"
)

// A Head that declares "gpu": true in its plugin.json (it makes pictures, video or
// 3D models) needs most of the graphics card while it runs, and so does an engine
// (engines.go): on a card like a 16 GB laptop's, the two can't both fit. So they
// take turns. While an engine has the GPU, such a Head isn't offered to the
// network and doesn't run here; and an engine that's starting waits for those
// running to finish, as it waits for the network's steps on Ollama (node.go).
// One that only other computers' steps used, and is idle, stops for the Head
// instead (engine_giveway.go).

// gpuHeadRuns is the Heads running here now that need the GPU, one name per run:
// the network's steps and this computer's own jobs alike.
type gpuHeadRuns struct {
	mu    sync.Mutex
	names []string
}

// useGPU is called as a Head that needs the GPU starts here. It says why the Head
// can't run now (an engine has the GPU), or counts it as running until done.
func (a *App) useGPU(head string) (done func(), why string) {
	r := &a.gpuHeads
	r.mu.Lock()
	r.names = append(r.names, head) // first, so an engine starting from now on waits for it...
	r.mu.Unlock()
	end := func() {
		r.mu.Lock()
		if i := slices.Index(r.names, head); i >= 0 {
			r.names = slices.Delete(r.names, i, i+1)
		}
		r.mu.Unlock()
	}
	if why := a.gpuTaken(head); why != "" { // ...then this sees one that started before it
		end()
		return nil, why
	}
	var once sync.Once
	return func() { once.Do(end) }, ""
}

// gpuTaken says why a Head that needs the GPU can't run here now: an engine has
// it, or a step for the network is about to start one. "" when it can, also when
// an engine is up that gives way to it (GiveWay stops it first).
func (a *App) gpuTaken(head string) string {
	if a.node == nil {
		return ""
	}
	held := a.node.gpuKeepers(true)
	if len(held) == 0 {
		return ""
	}
	name := a.config().DeviceName
	if name == "" {
		name = "This computer"
	}
	return name + " is running " + held[0].Name + ", which has its GPU until it stops, so " + head + " can't run there now."
}

// runningGPUHeads is the names of the Heads running here now that need the GPU.
func (a *App) runningGPUHeads() []string {
	a.gpuHeads.mu.Lock()
	defer a.gpuHeads.mu.Unlock()
	return slices.Clone(a.gpuHeads.names)
}

// What a Head's note says while an engine has the GPU; a chat reads from it that the Head comes back (head_waits.go).
const headPaused, headPausedBy = "paused while ", " has the GPU"

// pauseGPUHeads marks the Heads that need the GPU as unable to run in this
// computer's profile for the network, while engine has the GPU, so the hub sends
// their jobs elsewhere until it stops. Their library entries stay as they are.
func pauseGPUHeads(p *DeviceProfile, engine string) {
	paused := map[string]bool{}
	for i := range p.Plugins {
		if pi := &p.Plugins[i]; pi.GPU && pi.Have {
			pi.Have, pi.Note = false, headPaused+engine+headPausedBy
			paused["plugin:"+pi.ID] = true
		}
	}
	for i := range p.Tools {
		if t := &p.Tools[i]; paused[t.ID] {
			t.Have, t.Note = false, "Paused while "+engine+" has this computer's GPU"
		}
	}
}

// pauseAllHeads marks every Head here unable to run for the network, while a cable pair has
// this computer's memory (pauseLentHeads).
func pauseAllHeads(p *DeviceProfile, while string) {
	paused := map[string]bool{}
	for i := range p.Plugins {
		if pi := &p.Plugins[i]; pi.Have {
			pi.Have, pi.Note = false, "paused while "+while
			paused["plugin:"+pi.ID] = true
		}
	}
	for i := range p.Tools {
		if t := &p.Tools[i]; paused[t.ID] {
			t.Have, t.Note = false, "Paused while "+while
		}
	}
}

// hasGPUHeads says whether a Head that needs the GPU is installed here and can run.
func (t *ToolScanner) hasGPUHeads() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, p := range t.plugins {
		if p.Manifest.GPU && p.Probe.Have && p.Err == "" {
			return true
		}
	}
	return false
}
