package main

// An engine somebody else is using (Dec 23 2026). Chimera stops an engine that has written nothing for a while,
// and it only knows of what went through Chimera: a program of the person's that asks the engine's own port was
// cut off in the middle of an answer, 20 minutes after the engine had started (chimeraNODE's tests of its tools
// with a local model). llama.cpp's servers, InferSSD's too, list what they're at under /slots, so they're asked
// before they're stopped.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"slices"
	"time"
)

// slotsWait is how long a server has to say what it's at; one that reads a long text says nothing till it's done.
var slotsWait = 5 * time.Second

// serverPlace is one of a server's places as it lists them: whether it's at work there, and the tokens it holds for that.
type serverPlace struct {
	Busy  bool `json:"is_processing"`
	Holds int  `json:"n_prompt_tokens"`
}

// placesAt is what the server on a port is at, nil for one that doesn't list it. err: it didn't answer.
func placesAt(ctx context.Context, port int) ([]serverPlace, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("http://127.0.0.1:%d/slots", port), nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var places []serverPlace
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&places) != nil {
		return nil, nil // a server without it
	}
	return places, nil
}

// othersAsk says whether the server on a port is working though Chimera asks nothing of it. mute: it didn't say.
func othersAsk(port int) (busy, mute bool) {
	ctx, cancel := context.WithTimeout(context.Background(), slotsWait)
	defer cancel()
	places, err := placesAt(ctx, port)
	return slices.ContainsFunc(places, func(p serverPlace) bool { return p.Busy }), errors.Is(err, context.DeadlineExceeded)
}

// answersAt is the port an engine's server is on (with the manager's mu held).
func (e *engine) answersAt() int {
	if e.spec.SSD != nil {
		return e.spec.SSD.port(e.spec.Port) // another program may have had its own as it started
	}
	return e.spec.Port
}

// inUse says whether an engine that looks idle is somebody else's just now: it then counts as used, and is looked
// at again once it has been idle as long as before. One that doesn't say is given that twice, not for ever.
func (m *EngineManager) inUse(id string) bool {
	m.mu.Lock()
	e := m.engines[id]
	if e == nil {
		m.mu.Unlock()
		return false
	}
	cmd, port := e.cmd, e.answersAt()
	m.mu.Unlock()
	busy, mute := othersAsk(port)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.engines[id] != e || e.cmd != cmd {
		return true // stopped or started again meanwhile
	}
	if e.mute++; !mute {
		e.mute = 0
	}
	if !busy && (!mute || e.mute > 2) {
		return e.busy > 0 // or Chimera's own by now
	}
	log.Printf("engines: %s would be stopped for being idle, but another program is using it", id)
	e.lastUsed = time.Now()
	return true
}
