package main

// The local interface's API. It only listens on 127.0.0.1, and every change
// needs an X-Chimera header so other websites can't poke at it.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (a *App) routes() http.Handler {
	return a.guard(a.handler())
}

// handler is the interface's routes, made once: the local listener serves them through
// guard, and paired phones get them through the phone listener's guard (phone.go).
func (a *App) handler() http.Handler {
	a.muxOnce.Do(func() { a.mux = a.buildRoutes() })
	return a.live.pokes(a.updates.doorway(a.mux))
}

func (a *App) buildRoutes() *http.ServeMux {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	// The 3D logo's clips (web/chimera-3d): not every system's MIME table knows these,
	// and a browser won't play a video sent as application/octet-stream.
	_ = mime.AddExtensionType(".webm", "video/webm")
	_ = mime.AddExtensionType(".mov", "video/quicktime")
	files := http.FileServer(http.FS(static))
	mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /model-viewer", serveViewer3D)
	mux.HandleFunc("GET /plan-board", servePlanBoard)
	mux.HandleFunc("GET /plan-board/licences", servePlanBoardLicences)
	mux.HandleFunc("POST /api/diagram", a.handleDiagram)

	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.ping())
	})
	mux.HandleFunc("GET /api/work", a.handleWork) // what Chimera is in the middle of (work.go)
	mux.HandleFunc("POST /api/show", a.handleShow)
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.buildState())
	})
	mux.HandleFunc("GET /api/stream", a.handleStream)

	mux.HandleFunc("POST /api/connect", func(w http.ResponseWriter, r *http.Request) {
		a.node.byHand()
		if err := a.node.Connect(); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/disconnect", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Mode string `json:"mode"`
		}
		_ = readJSON(r, &req, 4096)
		if req.Mode != "now" {
			req.Mode = "finish"
		}
		a.node.byHand()
		a.node.Disconnect(req.Mode)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})

	a.ollamaRoutes(mux)                                               // Ollama started, or downloaded first (ollama_builtin.go)
	a.placesRoutes(mux)                                               // and how many answers at once it gives (ollama_places.go)
	a.pullRoutes(mux)                                                 // models downloaded into it (pulls.go)
	a.eyesRoutes(mux)                                                 // and their vision files (eyes_api.go)
	mux.HandleFunc("POST /api/ollama/remove", a.handleRemoveModel)    // Models → Installed → Remove
	mux.HandleFunc("POST /api/helper/install", a.handleHelperInstall) // get Hydra 1.0 from the network's host
	a.hydraRoutes(mux)                                                // or from its release (helper_github.go)

	mux.HandleFunc("POST /api/settings", a.handleSettings)

	mux.HandleFunc("POST /api/network/join", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Address    string `json:"address"`
			Invite     string `json:"invite"`
			Owner      string `json:"owner"`
			DeviceName string `json:"device_name"`
		}
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if err := a.joinNetwork(req.Address, req.Invite, req.Owner, req.DeviceName); err != nil {
			writeErr(w, 409, err.Error()) // a network of its own goes on: a wrong address doesn't cost it that
			return
		}
		if !a.inOwnNetwork() {
			a.stopHosting()
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/network/leave", func(w http.ResponseWriter, r *http.Request) {
		a.leaveNetwork()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/network/host", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled    bool   `json:"enabled"`
			Owner      string `json:"owner"`
			DeviceName string `json:"device_name"`
			Name       string `json:"name"`
		}
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if !req.Enabled {
			a.stopHosting()
			writeJSON(w, 200, a.hostingView())
			return
		}
		if o := strings.TrimSpace(req.Owner); o != "" {
			a.updateConfig(func(c *Config) { c.Owner = o })
		}
		if d := strings.TrimSpace(req.DeviceName); d != "" {
			a.updateConfig(func(c *Config) { c.DeviceName = d })
		}
		if err := a.startHosting(); err != nil {
			writeErr(w, 409, err.Error())
			return
		}
		if n := strings.TrimSpace(req.Name); n != "" {
			a.hubMu.Lock()
			if a.hub != nil {
				a.hub.SetName(n)
			}
			a.hubMu.Unlock()
		}
		writeJSON(w, 200, a.hostingView())
	})
	mux.HandleFunc("POST /api/network/new-invite", func(w http.ResponseWriter, r *http.Request) {
		a.hubMu.Lock()
		h := a.hub
		a.hubMu.Unlock()
		if h == nil {
			writeErr(w, 409, "you're not hosting")
			return
		}
		inv := h.NewInvite()
		a.updateConfig(func(c *Config) { c.Invite = inv })
		writeJSON(w, 200, a.hostingView())
	})
	mux.HandleFunc("POST /api/network/test", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Address string `json:"address"`
		}
		_ = readJSON(r, &req, 4096)
		c, err := NewHubClient(req.Address, "")
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
		defer cancel()
		name, err := c.Ping(ctx)
		if err != nil {
			writeErr(w, 409, friendlyNetErr(err, req.Address))
			return
		}
		writeJSON(w, 200, map[string]string{"name": name})
	})

	mux.HandleFunc("GET /api/sessions", func(w http.ResponseWriter, r *http.Request) {
		list := a.beingWritten(a.sessions.List())
		if list == nil {
			list = []SessionSummary{}
		}
		writeJSON(w, 200, list)
	})
	mux.HandleFunc("GET /api/sessions/{id}", a.handleGetSession)
	mux.HandleFunc("GET /api/told", a.handleTold)
	mux.HandleFunc("DELETE /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := a.deleteChat(r.PathValue("id")); err != nil {
			writeErr(w, 404, "no such chat")
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/chat", a.handleChat)
	// Settings → Web search → Try a search: one search, to see DuckDuckGo answers (websearch.go).
	mux.HandleFunc("POST /api/web/check", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
		defer cancel()
		if err := a.tryWebSearch(ctx); err != nil {
			writeJSON(w, 200, map[string]any{"ok": false, "error": err.Error(), "web": a.webView()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "web": a.webView()})
	})
	mux.HandleFunc("POST /api/uploads", a.handleUpload)                          // a file for a message about to be sent (attach.go)
	mux.HandleFunc("GET /api/sessions/{id}/attached/{path...}", a.serveAttached) // a picture attached to one of its messages
	mux.HandleFunc("GET /api/chat/{gen}/stream", a.handleChatStream)
	mux.HandleFunc("POST /api/chat/{gen}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := a.gens.Cancel(r.PathValue("gen")); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	})

	a.thinkRoutes(mux) // Answer now (think_enough.go)
	a.moreRoutes(mux)
	a.chatRoutes(mux)
	a.longRunRoutes(mux)
	a.driveRoutes(mux)
	a.cableRoutes(mux)
	a.memoryRoutes(mux)
	a.pageSettingsRoutes(mux) // what the page remembers (page_settings.go)
	a.skillRoutes(mux)
	a.ollamaToolRoutes(mux) // tools offered to a model in Ollama (ollama_tools_offer.go)
	a.styleRoutes(mux)
	a.docRoutes(mux)
	a.shelfRoutes(mux)
	a.assetToolRoutes(mux)
	a.bigModelRoutes(mux) // models bigger than the memory, run from the drive (bigmodels_api.go)
	a.edit3dRoutes(mux)
	a.pageToolRoutes(mux) // the tabs over a page's preview: Effects and C3D assets (page_tools.go)
	a.windowRoutes(mux)
	a.vmcRoutes(mux) // a chat's visual memory (vmc_chat.go)
	a.permitRoutes(mux)
	a.commandRoutes(mux)
	a.appsRoutes(mux)
	a.programRoutes(mux)
	a.filesRoutes(mux)
	a.reminderRoutes(mux)
	a.askPictureRoutes(mux)

	mux.HandleFunc("POST /api/open-folder", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Which string `json:"which"`
			ID    string `json:"id"`
		}
		_ = readJSON(r, &req, 1<<10)
		dir := a.dataDir
		switch req.Which {
		case "plugins": // where plugins get installed
			dir = filepath.Join(a.dataDir, "plugins")
			_ = os.MkdirAll(dir, 0o755)
		case "skills": // the skills folder (skills.go)
			dir = a.skills.dir
			_ = os.MkdirAll(dir, 0o755)
		case "shelf": // the assets kept to use again (shelf.go)
			dir = a.shelf.dir
			_ = os.MkdirAll(dir, 0o755)
		case "styles": // the style lab's rounds and grades (styles.go)
			dir = a.styles.dir
			_ = os.MkdirAll(dir, 0o755)
		case "skill":
			sk, ok := a.skills.Get(req.ID)
			if !ok {
				writeErr(w, 404, "There's no skill of that name.")
				return
			}
			dir = sk.Dir
		case "plugin", "head-try": // one Head's folder, or what trying it made
			p := a.tools.Plugin(req.ID)
			if p == nil {
				writeErr(w, 404, "That Head isn't installed on this computer.")
				return
			}
			dir = p.Dir
			if req.Which == "head-try" {
				dir = filepath.Join(a.dataDir, "head-tries", p.Manifest.ID)
			}
			if !fileExists(dir) {
				writeErr(w, 404, "Nothing there yet.")
				return
			}
		}
		a.openFolder(dir)
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	a.fileRoutes(mux)
	a.headRoutes(mux)
	mux.HandleFunc("POST /api/quit", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Why string `json:"why"` // "newer" from a build taking this one's place, "update" from an updater
		}
		_ = readJSON(r, &req, 4096)
		if req.Why != "newer" && req.Why != "update" {
			req.Why = "asked"
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		go func() {
			time.Sleep(200 * time.Millisecond)
			a.QuitFor(req.Why)
		}()
	})
	a.phoneRoutes(mux)
	a.liveRoutes(mux)
	a.updateAppRoutes(mux) // newer Chimeras for this computer and its network (update_api.go)
	return mux
}

func (a *App) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if host != "127.0.0.1" && host != "localhost" && host != "::1" && host != "[::1]" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/preview/") { // no other page may lay this one unseen under a person's click (a question's Allow)
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Header.Get("X-Chimera") != "1" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleStream sends the whole state with every change: to a page of an older build. Today's asks for
// what changed (live.go).
func (a *App) handleStream(w http.ResponseWriter, r *http.Request) {
	if q := r.URL.Query(); q.Has("live") || q.Has("rest") {
		a.handleLive(w, r)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	if phoneOf(r) == nil { // a window on this computer (leftAlone stays for one)
		a.windows.Add(1)
		defer a.windows.Add(-1)
	}
	ch := a.subscribe()
	defer a.unsubscribe(ch)
	var last []byte
	lastSent := time.Now()
	send := func(force bool) {
		b, err := json.Marshal(a.buildState())
		if err != nil {
			return
		}
		if force || !bytes.Equal(b, last) {
			last = b
			lastSent = time.Now()
			fmt.Fprintf(w, "event: state\ndata: %s\n\n", b)
			fl.Flush()
		} else if time.Since(lastSent) > 15*time.Second {
			lastSent = time.Now()
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		}
	}
	send(true)
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ch:
			time.Sleep(60 * time.Millisecond) // gather bursts of changes
			select {
			case <-ch:
			default:
			}
			send(false)
		case <-tick.C:
			send(false)
		case <-r.Context().Done():
			return
		case <-a.quit:
			return
		}
	}
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DeviceName             *string   `json:"device_name"`
		Owner                  *string   `json:"owner"`
		OllamaURL              *string   `json:"ollama_url"`
		MaxSlots               *int      `json:"max_slots"`
		MaxModelGB             *float64  `json:"max_model_gb"`
		Unshared               *[]string `json:"unshared"`
		AutoStartOllama        *bool     `json:"auto_start_ollama"`
		FreeMemoryOnDisconnect *bool     `json:"free_memory_on_disconnect"`
		ConnectOnLaunch        *bool     `json:"connect_on_launch"`
		AppWindow              *bool     `json:"app_window"`
		HostPort               *int      `json:"host_port"`
		SetupDone              *bool     `json:"setup_done"`
		RunTests               *bool     `json:"run_tests"`
		CheckResults           *bool     `json:"check_results"`
		AutoHelp               *bool     `json:"auto_help"`
		YoursFirst             *bool     `json:"yours_first"` // yours.go
		AutoJoin               *bool     `json:"auto_join"`
		PoolAddr               *string   `json:"pool_addr"`
		LendPlugins            *bool     `json:"lend_plugins"`
		UnsandboxedHeads       *bool     `json:"unsandboxed_heads"`
		ReplyMax               *int      `json:"reply_max"`
		SkillsAuto             *bool     `json:"skills_auto"`
		Orchestrator           *bool     `json:"orchestrator"` // orchestra_chat.go
		WebOff                 *bool     `json:"web_off"`      // web search switched off (websearch.go)

		HeadLending map[string]bool `json:"head_lending"` // single Heads lent or kept back, by ID
	}
	if err := readJSON(r, &req, 1<<16); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	cfg := a.config()
	if req.Owner != nil && cfg.Joined() && !sameOwner(*req.Owner, cfg.Owner) && strings.TrimSpace(*req.Owner) != "" {
		writeErr(w, 409, "Your name is tied to your credits in this network. Leave and rejoin to change it.")
		return
	}
	if req.Orchestrator != nil && *req.Orchestrator && !orchestratorTried {
		writeErr(w, 409, errOrchestratorUntried.Error())
		return
	}
	newURL := ""
	if req.DeviceName != nil && strings.TrimSpace(*req.DeviceName) != "" {
		defer func() { // the network this computer hosts is named after it (Hub.FollowName)
			a.hubMu.Lock()
			if a.hub != nil {
				a.hub.FollowName(a.config().DeviceName)
			}
			a.hubMu.Unlock()
		}()
	}
	a.updateConfig(func(c *Config) {
		if req.DeviceName != nil && strings.TrimSpace(*req.DeviceName) != "" {
			c.DeviceName = strings.TrimSpace(*req.DeviceName)
		}
		if req.Owner != nil {
			c.Owner = strings.TrimSpace(*req.Owner)
		}
		if req.OllamaURL != nil {
			c.OllamaURL = strings.TrimSpace(*req.OllamaURL)
			newURL = c.OllamaURL
		}
		if req.MaxSlots != nil {
			c.MaxSlots = clampInt(*req.MaxSlots, 1, 8)
		}
		if req.MaxModelGB != nil && *req.MaxModelGB >= 0 {
			c.MaxModelGB = *req.MaxModelGB
		}
		if req.Unshared != nil {
			c.Unshared = append([]string{}, (*req.Unshared)...)
		}
		if req.AutoStartOllama != nil {
			c.AutoStartOllama = *req.AutoStartOllama
		}
		if req.FreeMemoryOnDisconnect != nil {
			c.FreeMemoryOnDisconnect = *req.FreeMemoryOnDisconnect
		}
		if req.ConnectOnLaunch != nil {
			c.ConnectOnLaunch = *req.ConnectOnLaunch
		}
		if req.AppWindow != nil {
			c.AppWindow = *req.AppWindow
		}
		if req.HostPort != nil && *req.HostPort > 1024 && *req.HostPort < 65536 {
			c.HostPort = *req.HostPort
		}
		if req.SetupDone != nil {
			c.SetupDone = *req.SetupDone
		}
		if req.RunTests != nil {
			c.RunTests = *req.RunTests
		}
		if req.CheckResults != nil {
			c.CheckResults = *req.CheckResults
		}
		if req.AutoHelp != nil {
			c.AutoHelp = *req.AutoHelp
		}
		if req.YoursFirst != nil {
			c.YoursLast = !*req.YoursFirst
		}
		if req.AutoJoin != nil {
			c.AutoJoin = *req.AutoJoin
		}
		if req.PoolAddr != nil {
			c.PoolAddr = strings.TrimSpace(*req.PoolAddr)
		}
		if req.UnsandboxedHeads != nil {
			c.UnsandboxedHeads = *req.UnsandboxedHeads
		}
		if req.ReplyMax != nil {
			c.ReplyMax = replyMaxOK(*req.ReplyMax)
		}
		if req.SkillsAuto != nil {
			c.SkillsAuto = *req.SkillsAuto
		}
		if req.Orchestrator != nil {
			c.Orchestrator = *req.Orchestrator
		}
		if req.WebOff != nil {
			c.WebOff = *req.WebOff
		}
		if req.LendPlugins != nil {
			c.LendPlugins = *req.LendPlugins
		}
		for id, lend := range req.HeadLending {
			if pluginIDRe.MatchString(id) {
				if c.HeadLending == nil {
					c.HeadLending = map[string]bool{}
				}
				c.HeadLending[id] = lend
			}
		}
	})
	if req.AutoJoin != nil {
		a.hubMu.Lock()
		if a.hub != nil {
			a.hub.SetAutoJoin(*req.AutoJoin)
		}
		a.hubMu.Unlock()
	}
	if req.OllamaURL != nil {
		a.ollama.SetURL(newURL)
	}
	if req.MaxSlots != nil {
		a.engines.placesChanged() // replies that wait may go on beside others now
	}
	a.node.clearLendError()
	signal1(a.node.beatNow)
	a.timing.turn.give()                   // one may be shared now that wasn't
	a.ollama.places.stepsSet(cfg.MaxSlots) // as it was before: Ollama may have to give another number of answers at once
	writeJSON(w, 200, a.buildState().Settings)
}

// handleRemoveModel deletes a model from this computer's Ollama ({name}), unless a step
// or a chat here is using it right now. It's unloaded first; its files go for good.
func (a *App) handleRemoveModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &req, 4096); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, 400, "which model?")
		return
	}
	if err := a.ollama.wake(r.Context()); err != nil {
		writeErr(w, 409, offWords(err, "Ollama isn't running, so nothing can be removed now."))
		return
	}
	var have ModelInfo
	found := false
	for _, m := range a.ollama.State().Models {
		if normModel(m.Name) == normModel(req.Name) {
			have, found = m, true
		}
	}
	if !found {
		writeErr(w, 404, "That model isn't on this computer.")
		return
	}
	if a.node != nil && a.node.runningModel(have.Name) {
		writeErr(w, 409, have.Name+" is working on a step right now. Try again when it's done.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	c := a.ollama.Client()
	_ = c.Unload(ctx, have.Name) // a chat that has it loaded loses it; that's what removing means
	if err := c.Delete(ctx, have.Name); err != nil {
		writeErr(w, 409, "Ollama couldn't remove it: "+err.Error())
		return
	}
	log.Printf("Removed %s (%.1f GB)", have.Name, float64(have.SizeBytes)/1e9)
	a.ollama.Refresh()
	a.ollama.check() // the list is new before the page hears back
	writeJSON(w, 200, map[string]any{"removed": have.Name, "freed": have.SizeBytes})
}

func (a *App) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := a.sessions.Get(id)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	alive := func(m *SessionMessage) bool {
		return (m.GenID != "" && a.gens.Get(m.GenID) != nil) || (m.TaskID != "" && a.tasks.Get(m.TaskID) != nil)
	}
	for _, r := range longRunsOf(sess) {
		a.settleRun(sess.ID, r)
	}
	stale := false
	var changed []fileChange // in files, by the call that was at it: its Undo shows under the reply
	for i := range sess.Messages {
		m := &sess.Messages[i]
		if m.Status != "pending" {
			continue
		}
		if gen := a.gens.Get(m.GenID); m.GenID != "" && gen != nil {
			content, thinking, meta := gen.Snapshot()
			m.Content, m.Thinking = content, thinking
			if meta.Model != "" {
				m.Model, m.Device, m.Owner = meta.Model, meta.DeviceName, meta.Owner
			}
		} else if run := a.tasks.Get(m.TaskID); m.TaskID != "" && run != nil {
			run.mu.Lock()
			rec := run.snapshot()
			m.Content = run.final.String()
			run.mu.Unlock()
			m.Task = &rec
		} else {
			m.Status, m.Error = "error", "Interrupted (Chimera was closed while this was being written)."
			if m.Task != nil && m.Task.Phase != "done" {
				m.Task.Phase = "error"
			}
			interruptChecks(m.Task)
			if !stale {
				changed = a.undos().untold(sess)
				m.Undos = append(m.Undos, changed...)
			}
			stale = true
		}
	}
	if stale {
		_, _ = a.sessions.Update(id, func(s *Session) {
			for i := range s.Messages {
				if m := &s.Messages[i]; m.Status == "pending" && !alive(m) {
					m.Status = "error"
					m.Error = "Interrupted (Chimera was closed while this was being written)."
					if m.Task != nil && m.Task.Phase != "done" {
						m.Task.Phase = "error"
					}
					interruptChecks(m.Task)
					m.Undos, changed = append(m.Undos, changed...), nil
				}
			}
		})
	}
	writeJSON(w, 200, a.sessionView(sess))
}

func (a *App) handleChat(w http.ResponseWriter, r *http.Request) {
	var req chatReq
	if err := readJSON(r, &req, chatImageMax*4/3+(4<<20)); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	req.phone = phoneOf(r) != nil
	gen, err := a.gens.Start(req)
	if err != nil {
		writeErr(w, 409, refusedWords(err))
		return
	}
	a.streamGen(w, r, gen)
}

func (a *App) handleChatStream(w http.ResponseWriter, r *http.Request) {
	gen := a.gens.Get(r.PathValue("gen"))
	if gen == nil {
		writeErr(w, 404, "that reply already finished")
		return
	}
	a.streamGen(w, r, gen)
}

func (a *App) streamGen(w http.ResponseWriter, r *http.Request, gen *generation) {
	fl, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, 500, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	replay, ch := gen.Subscribe()
	for _, ev := range replay {
		writeSSE(w, "", ev)
	}
	fl.Flush()
	if ch == nil {
		return
	}
	defer gen.Unsubscribe(ch)
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				return
			}
			writeSSE(w, "", ev)
			fl.Flush()
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
			fl.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func openFolder(p string) {
	switch deskOS {
	case "darwin":
		_ = letGo("open", p)
	case "windows":
		_ = letGo("explorer", p)
	default:
		_ = letGo(staying(deskProgram(deskOS, "xdg-open"), p)...)
	}
}

var _ = os.Getenv

// servedFileType is the Content-Type a chat's file is served with, from its bytes alone: a raster
// image, or a sound or video the browser can play, else application/octet-stream (a download).
func servedFileType(data []byte) string {
	switch t := http.DetectContentType(data); t {
	case "image/png", "image/jpeg", "image/webp", "image/gif", "audio/mpeg", "audio/wave", "audio/aiff", "video/mp4", "video/webm":
		return t
	case "application/ogg":
		return "audio/ogg"
	}
	if bytes.HasPrefix(data, []byte("fLaC")) {
		return "audio/flac"
	}
	if isSVG(data) {
		return "image/svg+xml" // shown as a picture only (fileRoutes): opened by itself it could run
	}
	return "application/octet-stream"
}

// fileRoutes serves the files kept with chats.
func (a *App) fileRoutes(mux *http.ServeMux) {
	// Files kept with a chat: pictures sent with a message, or made by a plugin.
	mux.HandleFunc("GET /api/files/{session}/{file}", func(w http.ResponseWriter, r *http.Request) {
		p := a.sessions.FilePath(r.PathValue("session"), r.PathValue("file"))
		data, err := os.ReadFile(p)
		if p == "" || err != nil {
			writeErr(w, 404, "no such file")
			return
		}
		// These bytes may come from another computer's plugin: only raster images and sound are
		// shown inline (sound in the chat's player, with ranges so it can seek), anything else
		// downloads, and nothing can run as a page on this origin. An SVG is a picture in the
		// chat, where a browser runs none of its scripts, and a download everywhere else.
		w.Header().Set("Content-Type", servedFileType(data))
		if t := w.Header().Get("Content-Type"); t == "application/octet-stream" || t == "image/svg+xml" {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
		w.Header().Set("Cache-Control", "private, max-age=86400")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
	})
}
