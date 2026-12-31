package main

// ComfyUI keeps the models of its last picture on the graphics card, so the next one starts at once. On a
// computer whose card has memory of its own nothing else fits beside them: on Dec 22 2026 FX4 drew one
// picture at 3:37 in the morning, and from then on its Qwen4 "didn't start: exiting due to model loading
// error", three tries a job, with the card idle and 76% full. So before an engine, a model of Ollama's
// that isn't loaded, or a Head that does without ComfyUI starts there, ComfyUI is asked to let go of them
// (its own POST /free), unless it's at work. Its next picture loads them again.
//
// What it holds is told by the card, not by its PyTorch's count alone: a newer ComfyUI keeps models that the count leaves
// out. In the night to Dec 31 2026 a picture on FX4 was called off halfway, and for a quarter of an hour, until the next
// whole job, its Qwen4 didn't start, with 6.7 GB of the card taken and next to nothing owned up to.
//
// On a Mac the GPU shares the computer's memory, and what runs there is checked by what's free.

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	comfyHolds = 1 << 30         // less than this on the card isn't worth asking for
	comfyWait  = 8 * time.Second // for it to let go
	comfyHides = 3 << 30         // so much taken on the card, by whomever, may be models it doesn't own up to
	comfyShows = 2 * time.Second // and if they're its own, some of it comes free within this
	comfyStill = 450 * time.Millisecond
)

// comfyFree is what ComfyUI is sent to let go of its models.
const comfyFree = `{"unload_models": true, "free_memory": true}`

// comfyAt is where ComfyUI answers on this computer: where its Heads look for it (COMFYUI_URL), if that's here.
func comfyAt() string {
	at := strings.TrimRight(firstOf(strings.TrimSpace(os.Getenv("COMFYUI_URL")), "http://127.0.0.1:8188"), "/")
	if u, err := url.Parse(at); err != nil || u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" && u.Hostname() != "::1" {
		return ""
	}
	return at
}

// comfyAsk puts a question to the ComfyUI at an address.
func comfyAsk(ctx context.Context, at, method, p, body string, out any) bool {
	hc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, method, at+p, strings.NewReader(body))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return out == nil || json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out) == nil
}

// comfyQueued are the jobs in the person's own ComfyUI, by their ids: true for one at work, false for one that waits.
// What they put there themselves, on ComfyUI's page, isn't among them. nil: none answers.
func comfyQueued(ctx context.Context) map[string]bool {
	at := comfyAt()
	var q struct {
		Running []json.RawMessage `json:"queue_running"`
		Pending []json.RawMessage `json:"queue_pending"`
	}
	if at == "" || !comfyAsk(ctx, at, "GET", "/queue", "", &q) {
		return nil
	}
	all := map[string]bool{}
	for i, raw := range append(q.Running, q.Pending...) { // [its number, its id, the workflow, {"client_id", "extra_pnginfo", …}, …]
		var item []json.RawMessage
		var id string
		var extra struct {
			Page *struct {
				Workflow json.RawMessage `json:"workflow"`
			} `json:"extra_pnginfo"`
		}
		if json.Unmarshal(raw, &item) != nil || len(item) < 4 || json.Unmarshal(item[1], &id) != nil || json.Unmarshal(item[3], &extra) != nil || extra.Page != nil && extra.Page.Workflow != nil {
			continue
		}
		all[id] = i < len(q.Running)
	}
	return all
}

// comfyAtWork is what's known here of the Heads that work in the person's own ComfyUI now: for each, what stood in its queue as
// the Head began. And which jobs there were called off and may still be at their last step.
type comfyAtWork struct {
	mu   sync.Mutex
	here []*comfyHead
	off  []string
}

type comfyHead struct{ was map[string]bool }

func (c *comfyAtWork) begin(was map[string]bool) *comfyHead {
	h := &comfyHead{was}
	c.mu.Lock()
	c.here = append(c.here, h)
	c.mu.Unlock()
	return h
}

func (c *comfyAtWork) end(h *comfyHead) {
	c.mu.Lock()
	c.here = slices.DeleteFunc(c.here, func(x *comfyHead) bool { return x == h })
	c.mu.Unlock()
}

// others says whether a job may be another Head's that's there now: all of them, unless it stood there before that one began.
func (c *comfyAtWork) others(h *comfyHead, id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.ContainsFunc(c.here, func(x *comfyHead) bool {
		_, before := x.was[id]
		return x != h && !before
	})
}

// comfyCallOff has the person's own ComfyUI drop what a Head that was stopped has left there. Without it ComfyUI goes on with
// a job nobody waits for, and the next ones wait behind it: on Dec 26 2026 a pile of books kept FX4's card busy long after its
// twelve minutes were up, and so did all that came after. What may be another Head's stays: with two at work, for two chats,
// a stopped job may go on to its end, which is better than the other chat's picture gone. itsOwn: the Head works through
// ComfyUI, so its models may be there even when it was stopped between two jobs.
func (a *App) comfyCallOff(h *comfyHead, itsOwn bool) {
	ctx, cancel := context.WithTimeout(context.Background(), comfyWait)
	defer cancel()
	at := comfyAt()
	var stopped, waiting []string
	for id, atWork := range comfyQueued(ctx) {
		if _, had := h.was[id]; had || a.comfyWork.others(h, id) {
			continue
		}
		body, _ := json.Marshal(map[string]string{"prompt_id": id})
		if !atWork {
			waiting = append(waiting, id)
		} else if comfyAsk(ctx, at, "POST", "/interrupt", string(body), nil) {
			stopped = append(stopped, id)
			log.Printf("gpu: a Head was stopped, so ComfyUI was told to stop its job")
		}
	}
	if waiting != nil {
		body, _ := json.Marshal(map[string][]string{"delete": waiting})
		comfyAsk(ctx, at, "POST", "/queue", string(body), nil)
	}
	if a.separateGPU() && (stopped != nil || itsOwn) {
		a.comfyWork.mu.Lock()
		a.comfyWork.off = append(a.comfyWork.off, stopped...)
		a.comfyWork.mu.Unlock()
		go a.comfyAfterStop(at, stopped) // whoever pressed Stop doesn't wait for it: a step may take a while
	}
}

// comfyAfterStop has ComfyUI let go of the models that a stopped Head had it load, once its job has ended there. A Head does
// that itself as its last act, and this one never came to it. Whoever has a job there meanwhile keeps them.
func (a *App) comfyAfterStop(at string, stopped []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*comfyWait)
	defer cancel()
	defer func() {
		a.comfyWork.mu.Lock()
		a.comfyWork.off = slices.DeleteFunc(a.comfyWork.off, func(id string) bool { return slices.Contains(stopped, id) })
		a.comfyWork.mu.Unlock()
	}()
	if a.comfyEnds(ctx, at) {
		comfyAsk(ctx, at, "POST", "/free", comfyFree, nil)
	}
}

// comfyEnds waits until nothing is at work in the ComfyUI at an address, when all that's there was called off. It says no when
// somebody else has a job there, or it can't be asked.
func (a *App) comfyEnds(ctx context.Context, at string) bool {
	for {
		var q struct {
			Running []json.RawMessage `json:"queue_running"`
			Pending []json.RawMessage `json:"queue_pending"`
		}
		if !comfyAsk(ctx, at, "GET", "/queue", "", &q) || len(q.Pending) > 0 {
			return false
		}
		if len(q.Running) == 0 {
			return true
		}
		for _, raw := range q.Running {
			var item []json.RawMessage
			var id string
			if json.Unmarshal(raw, &item) != nil || len(item) < 2 || json.Unmarshal(item[1], &id) != nil {
				return false
			}
			a.comfyWork.mu.Lock()
			off := slices.Contains(a.comfyWork.off, id)
			a.comfyWork.mu.Unlock()
			if !off {
				return false
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// ollamaMakesRoom has Ollama let go of the models nobody is using before a Head that makes pictures or 3D models starts:
// on a card with memory of its own, and on a computer that has less than want free (roomFor). On Dec 25 2026 the network asked
// Hydra 1.0 on FX4 whether FX4's picture tool should take a request. Hydra stayed loaded for its usual quarter of an hour,
// with 3.5 GB of the card, and the tool it had just said yes to ran out of memory: four requests, four times.
func (a *App) ollamaMakesRoom(ctx context.Context, want int64) {
	if a.ollama == nil {
		return
	}
	if free, known := freeMemoryNow(); !a.separateGPU() && (!known || free >= want) {
		return
	}
	gone := a.unloadIdleOllama(ctx)
	for end := time.Now().Add(freeBesideWait); len(gone) > 0 && time.Now().Before(end); { // Ollama answers before its program has ended
		select {
		case <-ctx.Done():
			return
		case <-time.After(freeBesideWait / 25):
		}
		left, err := a.ollama.Client().PS(ctx)
		if err != nil || !slices.ContainsFunc(left, func(p ollamaPS) bool { return slices.Contains(gone, p.Name) }) {
			return
		}
	}
}

// comfyLetGo has ComfyUI let go of the card's memory, when there's a card of its own, ComfyUI runs here and
// holds some, and nothing is being made with it. It comes back once it has, or after comfyWait. say is told.
func (a *App) comfyLetGo(ctx context.Context, say func(string)) {
	at := comfyAt()
	if at == "" || !a.separateGPU() {
		return
	}
	ask := func(method, p, body string, out any) bool { return comfyAsk(ctx, at, method, p, body, out) }
	held := func() (own, card int64) { // what its PyTorch has of the cards, and what's taken of them by anybody (0: it doesn't say)
		var s struct {
			Devices []struct {
				Torch int64  `json:"torch_vram_total"`
				Total int64  `json:"vram_total"`
				Free  *int64 `json:"vram_free"`
			} `json:"devices"`
		}
		if !ask("GET", "/system_stats", "", &s) {
			return 0, 0
		}
		for _, d := range s.Devices {
			own += d.Torch
			if d.Free != nil {
				card += max(0, d.Total-*d.Free)
			}
		}
		return own, card
	}
	was, taken := held()
	if was < comfyHolds && taken < comfyHides {
		return
	}
	ends, cancel := context.WithTimeout(ctx, comfyWait)
	defer cancel()
	if !a.comfyEnds(ends, at) { // it's at work
		return
	}
	if say != nil {
		say("Having ComfyUI let go of the graphics card…")
	}
	if !ask("POST", "/free", comfyFree, nil) {
		return
	}
	// It's done once its own count is down and the card has stopped coming free. What was somebody else's all along stays.
	began, low, fell := time.Now(), taken, time.Now()
	own, card := was, taken
	for time.Since(began) < comfyWait && ctx.Err() == nil {
		if own, card = held(); card < low {
			low, fell = card, time.Now()
		}
		came, still := max(was, taken-low), time.Since(fell)
		if own < comfyHolds && (card < comfyHides || still > comfyShows || came >= comfyHolds && still > comfyStill) {
			if came >= comfyHolds {
				log.Printf("gpu: ComfyUI let go of %s of the graphics card for other work", humanBytes(came))
			}
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(150 * time.Millisecond):
		}
	}
	log.Printf("gpu: ComfyUI still holds %s of the graphics card", humanBytes(own))
}
