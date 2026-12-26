package main

// ComfyUI keeps the models of its last picture on the graphics card, so the next one starts at once. On a
// computer whose card has memory of its own nothing else fits beside them: on Dec 22 2026 FX4 drew one
// picture at 3:37 in the morning, and from then on its Qwen4 "didn't start: exiting due to model loading
// error", three tries a job, with the card idle and 76% full. So before an engine, a model of Ollama's
// that isn't loaded, or a Head that does without ComfyUI starts there, ComfyUI is asked to let go of them
// (its own POST /free), unless it's at work. Its next picture loads them again.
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
	"time"
)

const (
	comfyHolds = 1 << 30         // less than this on the card isn't worth asking for
	comfyWait  = 8 * time.Second // for it to let go
)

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

// comfyCallOff has the person's own ComfyUI drop what a Head that was stopped has left there. was is what stood in its
// queue as the Head began. Without it ComfyUI goes on with a job nobody waits for, and the next ones wait behind it: on
// Dec 26 2026 a pile of books kept FX4's card busy long after its twelve minutes were up, and so did all that came after.
func comfyCallOff(was map[string]bool) {
	ctx, cancel := context.WithTimeout(context.Background(), comfyWait)
	defer cancel()
	var waiting []string
	for id, atWork := range comfyQueued(ctx) {
		if _, had := was[id]; had {
			continue
		}
		body, _ := json.Marshal(map[string]string{"prompt_id": id})
		if !atWork {
			waiting = append(waiting, id)
		} else if comfyAsk(ctx, comfyAt(), "POST", "/interrupt", string(body), nil) {
			log.Printf("gpu: a Head was stopped, so ComfyUI was told to stop its job")
		}
	}
	if waiting != nil {
		body, _ := json.Marshal(map[string][]string{"delete": waiting})
		comfyAsk(ctx, comfyAt(), "POST", "/queue", string(body), nil)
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
	held := func() (n int64) { // what its PyTorch has of the cards
		var s struct {
			Devices []struct {
				Torch int64 `json:"torch_vram_total"`
			} `json:"devices"`
		}
		if !ask("GET", "/system_stats", "", &s) {
			return 0
		}
		for _, d := range s.Devices {
			n += d.Torch
		}
		return n
	}
	was := held()
	if was < comfyHolds {
		return
	}
	var q struct {
		Running []json.RawMessage `json:"queue_running"`
		Pending []json.RawMessage `json:"queue_pending"`
	}
	if !ask("GET", "/queue", "", &q) || len(q.Running)+len(q.Pending) > 0 {
		return
	}
	if say != nil {
		say("Having ComfyUI let go of the graphics card…")
	}
	if !ask("POST", "/free", `{"unload_models": true, "free_memory": true}`, nil) {
		return
	}
	for end := time.Now().Add(comfyWait); time.Now().Before(end) && ctx.Err() == nil; {
		if held() < comfyHolds {
			log.Printf("gpu: ComfyUI let go of %s of the graphics card for other work", humanBytes(was))
			return
		}
		select {
		case <-ctx.Done():
		case <-time.After(150 * time.Millisecond):
		}
	}
	log.Printf("gpu: ComfyUI still holds %s of the graphics card", humanBytes(held()))
}
