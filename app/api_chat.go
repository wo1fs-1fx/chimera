package main

// The chat sidebar's API (rename, groups, a chat's folder, delete, search), the
// previews of pages written in chats, and this computer's engines.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (a *App) chatRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/chat-groups", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.sessions.Groups())
	})
	mux.HandleFunc("POST /api/chat-groups", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string   `json:"name"`
			Move []string `json:"move"` // chats to put in it straight away
		}
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		g, err := a.sessions.AddGroup(req.Name)
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		for _, id := range req.Move {
			_, _ = a.sessions.Edit(id, func(s *Session) { s.Group = g.ID })
		}
		writeJSON(w, 200, g)
	})
	mux.HandleFunc("PATCH /api/chat-groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name      *string `json:"name"`
			Collapsed *bool   `json:"collapsed"`
			At        *int    `json:"at"`
			Notes     *string `json:"notes"`   // what its new chats start with (chat_notes.go)
			Confirm   bool    `json:"confirm"` // keep notes that read like instructions to a model
		}
		if err := readJSON(r, &req, 1<<16); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		if req.Notes != nil {
			if why := plantedText(cleanNoteText(*req.Notes, false)); why != "" && !req.Confirm {
				writeJSON(w, 200, map[string]any{"warn": why})
				return
			}
			g, err := a.sessions.SetGroupNotes(r.PathValue("id"), *req.Notes)
			if errors.Is(err, os.ErrNotExist) {
				writeErr(w, 404, "no such group")
				return
			} else if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			if req.Name == nil && req.Collapsed == nil && req.At == nil {
				writeJSON(w, 200, g)
				return
			}
		}
		g, err := a.sessions.UpdateGroup(r.PathValue("id"), req.Name, req.Collapsed, req.At)
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, 404, "no such group")
			return
		} else if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, g)
	})
	mux.HandleFunc("DELETE /api/chat-groups/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		deleted := 0
		if r.URL.Query().Get("chats") == "delete" { // the group and every chat in it
			for _, s := range a.sessions.List() {
				if s.Group == id && a.deleteChat(s.ID) == nil {
					deleted++
				}
			}
		}
		if err := a.sessions.DeleteGroup(id); err != nil {
			writeErr(w, 404, "no such group")
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "deleted": deleted})
	})

	// Update this chat: it starts again with the note, tools and notes a new chat gets
	// now (chat_notes.go). Its engine reads the whole chat again on the next message.
	// Compact a chat (compact.go): {keep} newest exchanges whole; DELETE sends it all again.
	mux.HandleFunc("POST /api/sessions/{id}/compact", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Keep *int `json:"keep"`
		}
		_ = readJSON(r, &req, 4096)
		keep := -1 // the Compact button: Chimera picks what stays whole (compactPick)
		if req.Keep != nil {
			keep = max(*req.Keep, 0)
		}
		defer a.underWay("a chat is being made shorter")()
		if _, err := a.gens.compactNow(r.Context(), r.PathValue("id"), keep); err != nil {
			writeErr(w, 409, refusedWords(err))
			return
		}
		sess, err := a.sessions.Get(r.PathValue("id"))
		if err != nil {
			writeErr(w, 404, "no such chat")
			return
		}
		writeJSON(w, 200, a.sessionView(sess))
	})
	mux.HandleFunc("DELETE /api/sessions/{id}/compact", func(w http.ResponseWriter, r *http.Request) {
		sess, err := a.sessions.Update(r.PathValue("id"), func(s *Session) { s.Compact = nil })
		if err != nil {
			writeNotKept(w, err)
			return
		}
		writeJSON(w, 200, a.sessionView(sess))
	})
	mux.HandleFunc("POST /api/sessions/{id}/update-start", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		cur, err := a.sessions.Get(id)
		if err != nil {
			writeErr(w, 404, "no such chat")
			return
		}
		for _, m := range cur.Messages {
			if m.Status == "pending" && (a.gens.Get(m.GenID) != nil || a.tasks.Get(m.TaskID) != nil) {
				writeErr(w, 409, "A reply is still being written in this chat: update it when that's done.")
				return
			}
		}
		notes := a.notesNow(cur) // outside Edit: it reads the groups, which takes the store's lock
		now := time.Now()
		sess, err := a.sessions.Edit(id, func(s *Session) {
			s.Start = &ChatStart{Version: noteVersion, At: now, Notes: notes, ToolsSince: now}
			for i := range s.Messages { // the new start has the notes as they are: the lines would say less
				s.Messages[i].NotesLine, s.Messages[i].NotesAfter = "", nil
			}
		})
		if err != nil {
			writeNotKept(w, err)
			return
		}
		writeJSON(w, 200, a.sessionView(sess))
	})
	mux.HandleFunc("GET /api/sessions/search", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.beingWritten(a.sessions.Search(r.URL.Query().Get("q"))))
	})
	mux.HandleFunc("PATCH /api/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Title   *string   `json:"title"`
			Group   *string   `json:"group"`
			Folder  *string   `json:"folder"`
			NoNotes *bool     `json:"no_notes"` // your notes switched off (or on again) for this chat
			Docs    *[]string `json:"docs"`     // the collections it answers from (docs_chat.go); [] for none
			Web     *bool     `json:"web"`      // its messages searched for on the web when they need it (web_chat.go), or not
			// Auto compact: after how many of your messages it's compacted; 0 off (Session.CompactEvery)
			CompactEvery *int  `json:"compact_every"`
			ToolsOn      *bool `json:"tools_on"` // tools for a model in Ollama here, or not (Session.ToolsOn)
			// The open programs its model may work in; [] for none (Session.WorkIn)
			WorkIn *[]string `json:"work_in"`
		}
		if err := readJSON(r, &req, 1<<14); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		folder := ""
		if req.Folder != nil && strings.TrimSpace(*req.Folder) != "" {
			f, err := cleanChatFolder(*req.Folder)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			folder = f
		}
		if req.Group != nil && *req.Group != "" && !a.sessions.HasGroup(*req.Group) {
			writeErr(w, 404, "no such group")
			return
		}
		var workIn []string
		if req.WorkIn != nil {
			in, err := a.workIn(*req.WorkIn, phoneOf(r) != nil)
			if err != nil {
				writeErr(w, 409, refusedWords(err))
				return
			}
			workIn = in
		}
		sess, err := a.sessions.Edit(r.PathValue("id"), func(s *Session) {
			if req.Title != nil {
				if t := strings.Join(strings.Fields(*req.Title), " "); t != "" {
					if rs := []rune(t); len(rs) > 120 {
						t = string(rs[:120])
					}
					s.Title, s.Named = t, true
				}
			}
			if req.Group != nil {
				s.Group = *req.Group
			}
			if req.Folder != nil {
				s.setFolder(folder)
			}
			if req.Docs != nil {
				s.Docs = a.docs.validIDs(*req.Docs)
			}
			if req.NoNotes != nil {
				s.NoNotes = *req.NoNotes
			}
			if req.Web != nil {
				s.NoWeb = !*req.Web
			}
			if req.CompactEvery != nil {
				s.CompactEvery = compactEveryOK(*req.CompactEvery)
			}
			if req.ToolsOn != nil {
				if s.ToolsOn = *req.ToolsOn; !s.ToolsOn {
					s.Start.dropTools()
				}
			}
			if req.WorkIn != nil {
				s.workIn(workIn)
			}
		})
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, 404, "no such chat")
			return
		} else if err != nil { // it's there, but couldn't be written: a full disk
			writeErr(w, 500, refusedWords(err))
			return
		}
		a.programs.own.keepTo(sess)
		writeJSON(w, 200, summaryOf(sess))
	})
	mux.HandleFunc("POST /api/sessions/delete", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []string `json:"ids"`
		}
		if err := readJSON(r, &req, 1<<18); err != nil {
			writeErr(w, 400, "bad request")
			return
		}
		n := 0
		var why error
		for _, id := range req.IDs {
			if err := a.deleteChat(id); err == nil {
				n++
			} else if !errors.Is(err, os.ErrNotExist) {
				why = err
			}
		}
		if n == 0 && why != nil {
			writeErr(w, 500, "Couldn't delete that: "+osWords(why)+".")
			return
		}
		writeJSON(w, 200, map[string]int{"deleted": n})
	})
	mux.HandleFunc("PUT /api/sessions/{id}/messages/{index}/content", a.handleEditReply)   // a reply's code changed by hand (code_edit.go)
	mux.HandleFunc("PUT /api/sessions/{id}/messages/{index}/drawing", a.handlePlanDrawing) // the drawing of a reply's plan (plan_board.go)
	mux.HandleFunc("POST /api/sessions/{id}/save-page", a.handleSavePage)
	mux.HandleFunc("POST /api/sessions/{id}/save-files", a.handleSaveFiles) // a message's files (save_files.go)
	mux.HandleFunc("GET /api/sessions/{id}/notes-file", a.handleNotesFile)  // its folder's notes file (notes_file.go)
	mux.HandleFunc("PUT /api/sessions/{id}/notes-file", a.handleNotesFile)
	mux.HandleFunc("POST /api/sessions/{id}/open-page", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name string `json:"name"`
		}
		_ = readJSON(r, &req, 1<<12)
		sess, err := a.sessions.Get(r.PathValue("id"))
		if err != nil || sess.Folder == "" {
			writeErr(w, 404, "This chat has no folder.")
			return
		}
		target := sess.Folder
		if req.Name != "" {
			name, err := pageName(req.Name)
			if err != nil {
				writeErr(w, 400, err.Error())
				return
			}
			target = filepath.Join(sess.Folder, name)
			if !fileExists(target) {
				writeErr(w, 404, "There's no "+name+" in the chat's folder yet.")
				return
			}
		}
		a.openFolder(target) // `open` shows a folder in the Finder and opens a page in the browser
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/pick-folder", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			For string `json:"for"`
		}
		_ = readJSON(r, &req, 1<<10)
		prompt := "A folder for this chat's pages: they load their pictures and files from it"
		if req.For == "skill" {
			prompt = "A skill's folder to import: the one with its SKILL.md in it"
		}
		if req.For == "docs" {
			prompt = "A folder of your documents for Docs: manuals, spec sheets, notes"
		}
		if req.For == "models" {
			prompt = "A folder of GGUF models to run across two computers joined by a cable"
		}
		if req.For == "llama" {
			prompt = "The folder with llama.cpp's llama-server or ggml-rpc-server in it"
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		if path, ok := a.pickInWindow(ctx, prompt); ok { // on Chimera's own window
			writeJSON(w, 200, map[string]string{"path": strings.TrimRight(path, "/")})
			return
		}
		if runtime.GOOS != "darwin" {
			writeErr(w, 501, "Type the folder's path instead.")
			return
		}
		out, err := exec.CommandContext(ctx, "osascript", "-e",
			`POSIX path of (choose folder with prompt "`+prompt+`")`).Output()
		if err != nil {
			writeJSON(w, 200, map[string]string{"path": ""}) // cancelled
			return
		}
		writeJSON(w, 200, map[string]string{"path": strings.TrimRight(strings.TrimSpace(string(out)), "/")})
	})

	// Previews of pages in chats. The page and the files next to it are served from
	// a path only this window knows, always sandboxed (an origin of its own), so a
	// page a model wrote can't use Chimera's API, even when opened in its own tab.
	mux.HandleFunc("POST /api/preview", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SessionID string `json:"session_id"`
			HTML      string `json:"html"`
			Path      string `json:"path"`    // a page in the chat's folder, as it is there now (previewFile)
			Skill     string `json:"skill"`   // a skill's template, played in its dialog: its assets/ are the page's folder
			Instead   string `json:"instead"` // the preview it takes the place of, by its address: the same page, changed over it (page-tabs.js)
		}
		err := readJSON(r, &req, previewMax+(1<<16))
		if err == nil && strings.TrimSpace(req.Path) != "" {
			a.previewFile(w, req.SessionID, req.Path)
			return
		}
		if err != nil || strings.TrimSpace(req.HTML) == "" {
			writeErr(w, 400, "no page")
			return
		}
		folder := ""
		if sess, err := a.sessions.Get(req.SessionID); err == nil {
			folder = sess.Folder
		}
		if sk, ok := a.skills.Get(req.Skill); ok && req.Skill != "" {
			if d := filepath.Join(sk.Dir, "assets"); fileExists(d) {
				folder = d
			}
		}
		tok, page := strings.Trim(strings.TrimPrefix(req.Instead, "/preview/"), "/"), &previewPage{html: req.HTML, folder: folder, at: time.Now()}
		if old := a.previews.get(tok); old != nil && old.file == "" { // so that moving a slider fifty times doesn't push the others out
			a.previews.again(tok, page)
		} else {
			tok = a.previews.put(page)
		}
		writeJSON(w, 200, map[string]any{"url": "/preview/" + tok + "/", "folder": folder != ""})
	})
	mux.HandleFunc("GET /preview/{token}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/preview/"+r.PathValue("token")+"/", http.StatusFound)
	})
	mux.HandleFunc("GET /preview/{token}/{path...}", a.servePreview)

	mux.HandleFunc("POST /api/engines/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		// ?when=typing: the page starts a stopped engine as someone begins typing to it, so it's
		// up by the time the message goes (19 of 35 engine replies waited 9-14 s for a start, Nov 30).
		// That goes ahead only when nothing is in its way (TypingStart).
		// need (tokens) and think say what the chat takes and its Thinking, for an engine with a
		// ladder: the version and window its message is to get start (engine_ladder.go).
		if q := r.URL.Query(); q.Get("when") == "typing" {
			need, _ := strconv.Atoi(q.Get("need"))
			started, why := a.engines.TypingStartFor(id, max(need, 0), q.Get("think"))
			writeJSON(w, 200, map[string]any{"ok": true, "started": started, "why": why})
			return
		}
		go func() {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			// As a message does: an engine typing started gives way, and one still stopping is
			// waited for, so this one doesn't run into InferSSD's device lock (makeWay).
			_ = a.engines.makeWay(ctx, id, nil, false)
			if err := a.engines.StartByHand(ctx, id); err != nil {
				log.Printf("engines: %s: %v", id, err)
			}
		}()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/engines/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		// ?when=unpicked: another model was picked after typing had started this one; it stops
		// only if that's why it runs and nothing has used it (StopTyped).
		if r.URL.Query().Get("when") == "unpicked" {
			writeJSON(w, 200, map[string]any{"ok": true, "stopped": a.engines.StopTyped(r.PathValue("id"))})
			return
		}
		a.engines.StopByHand(r.PathValue("id")) // a Stop button: typing doesn't start it again until it's used
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	// The chat's Context slider: an engine's window in tokens. A running server keeps
	// its window until the next reply, which starts it again with this one. Or its Shared
	// switch: whether the network may use it, and only when someone picks it by name.
	mux.HandleFunc("POST /api/engines/{id}/settings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Context    int   `json:"context"`
			Lend       *bool `json:"lend"`
			ByNameOnly *bool `json:"by_name_only"`
		}
		err := readJSON(r, &req, 1<<10)
		share := req.Lend != nil || req.ByNameOnly != nil
		if err != nil || (req.Context > 0) == share { // one or the other
			writeErr(w, 400, "say how many tokens, or whether to share it")
			return
		}
		var v EngineView
		if share {
			v, err = a.engines.SetLend(r.PathValue("id"), req.Lend, req.ByNameOnly)
		} else {
			v, err = a.engines.SetContext(r.PathValue("id"), req.Context)
		}
		if err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, v)
	})
}

// deleteChat stops anything still being written in a chat, then deletes it.
func (a *App) deleteChat(id string) error {
	if a.hydraLeads(id) { // its run ends first, or it would go on for a chat that's gone
		a.hydraDrops(id)
		a.hydraGone(id, 15*time.Second)
	}
	sess, err := a.sessions.Get(id)
	if err != nil {
		return err
	}
	for _, r := range longRunsOf(sess) { // its steps' chats show nowhere else
		for _, c := range a.stepsOf(id, r) {
			_ = a.deleteChat(c)
		}
	}
	for _, m := range sess.Messages {
		if m.Status != "pending" {
			continue
		}
		if m.GenID != "" && a.gens.Get(m.GenID) != nil {
			_ = a.gens.Cancel(m.GenID)
		}
		if m.TaskID != "" && a.tasks.Get(m.TaskID) != nil {
			_ = a.tasks.Cancel(m.TaskID)
		}
	}
	for i := range sess.Messages { // what was looked up for its replies shows nowhere else either (one that's still being written has just been told to stop, and has its lists stop)
		for _, c := range a.factsOf(id, &sess.Messages[i]) {
			_ = a.deleteChat(c)
		}
	}
	go a.gens.forgetJobs(id)    // the jobs its replies left going on other computers (engine_tools_jobs.go)
	go a.stopChatCommands(id)   // and the commands they left running here (command_left.go)
	go a.programs.own.endOf(id) // and the chat's own Blender (programs_own_run.go)
	err = a.sessions.Delete(id)
	if err == nil { // a chat that has to stay keeps them
		go a.forgetOrchestra(id) // what's kept of its orchestrator's runs (orchestra_record.go)
	}
	return err
}

// writeNotKept answers a change to a chat that didn't take: the chat couldn't be written, or there's no such chat.
func writeNotKept(w http.ResponseWriter, err error) {
	if notWritten(err) && !errors.Is(err, os.ErrNotExist) {
		writeErr(w, 500, refusedWords(err))
		return
	}
	writeErr(w, 404, "no such chat")
}

// pageName checks a page's file name for a chat's folder.
func pageName(name string) (string, error) {
	name = cleanFileName(name)
	low := strings.ToLower(name)
	if !strings.HasSuffix(low, ".html") && !strings.HasSuffix(low, ".htm") {
		name += ".html"
	}
	if strings.HasPrefix(name, ".") {
		return "", errors.New("pick another name")
	}
	return name, nil
}

func (a *App) handleSavePage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string `json:"name"`
		HTML      string `json:"html"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := readJSON(r, &req, previewMax+(1<<16)); err != nil || strings.TrimSpace(req.HTML) == "" {
		writeErr(w, 400, "no page")
		return
	}
	sess, err := a.sessions.Get(r.PathValue("id"))
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if sess.Folder == "" {
		writeErr(w, 409, "Pick a folder for this chat first.")
		return
	}
	if req.Name == "" {
		req.Name = "index.html"
	}
	name, err := pageName(req.Name)
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	target := filepath.Join(sess.Folder, name)
	if fileExists(target) && !req.Overwrite {
		writeJSON(w, 409, map[string]any{"error": name + " is already in that folder.", "exists": true, "name": name})
		return
	}
	if err := writeFileAtomic(target, []byte(req.HTML)); err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	_ = a.putPageFiles(sess.Folder, req.HTML) // a look or sizes set by hand need theirs beside it (page_tools.go)
	writeJSON(w, 200, map[string]string{"path": target, "name": name})
}

// ---------- page previews ----------

const previewMax = 16 << 20

type previewPage struct {
	html   string
	file   string // a page in the folder, read from it each time (previewFile); html is then unused
	folder string
	at     time.Time
	opened []time.Time // when it was last opened in a window of its own (spins, page_storage.go)
}

type previewStore struct {
	mu    sync.Mutex
	pages map[string]*previewPage
}

func (p *previewStore) add(html, folder string) string {
	return p.put(&previewPage{html: html, folder: folder})
}

// addFile is a preview of a page in a folder, by its path there.
func (p *previewStore) addFile(file, folder string) string {
	return p.put(&previewPage{file: file, folder: folder})
}

func (p *previewStore) put(pg *previewPage) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pages == nil {
		p.pages = map[string]*previewPage{}
	}
	// Keep the newest 40 (a few big pages at most), and none older than a day.
	for len(p.pages) >= 40 {
		oldest := ""
		for k, v := range p.pages {
			if oldest == "" || v.at.Before(p.pages[oldest].at) {
				oldest = k
			}
		}
		delete(p.pages, oldest)
	}
	for k, v := range p.pages {
		if time.Since(v.at) > 24*time.Hour {
			delete(p.pages, k)
		}
	}
	tok := randomID(16)
	pg.at = time.Now()
	p.pages[tok] = pg
	return tok
}

// again puts a preview back under the address it had (live_beside.go).
func (p *previewStore) again(tok string, pg *previewPage) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pages == nil {
		p.pages = map[string]*previewPage{}
	}
	p.pages[tok] = pg
}

// previewFile shows a page in a chat's folder as it is there now: a page an engine
// wrote with write_file or changed with edit_file is shown under its reply that way,
// with no tokens spent writing it out again. Everything is read from the folder when
// asked for (servePreview), so Reload shows the newest version.
func (a *App) previewFile(w http.ResponseWriter, sessionID, p string) {
	sess, err := a.sessions.Get(sessionID)
	if err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	if sess.Folder == "" {
		writeErr(w, 404, "This chat has no folder now, so its pages can't be shown.")
		return
	}
	rel, err := cleanToolPath(sess.Folder, p)
	if err != nil || rel == "" {
		writeErr(w, 400, "That page isn't in this chat's folder.")
		return
	}
	if ext := fileExt(rel); ext != ".html" && ext != ".htm" {
		writeErr(w, 400, "`"+rel+"` isn't a page.")
		return
	}
	full, err := insideFolder(sess.Folder, rel)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			writeErr(w, 404, "`"+rel+"` isn't in this chat's folder any more.")
		} else {
			writeErr(w, 403, "`"+rel+"` is hidden or leads out of this chat's folder.")
		}
		return
	}
	st, err := os.Stat(full)
	switch {
	case err != nil || !st.Mode().IsRegular():
		writeErr(w, 404, "`"+rel+"` isn't in this chat's folder any more.")
		return
	case st.Size() > previewMax:
		writeErr(w, 413, fmt.Sprintf("`%s` is %s, over the %s a page may be here.", rel, humanBytes(st.Size()), humanBytes(previewMax)))
		return
	}
	tok := a.previews.addFile(rel, sess.Folder)
	writeJSON(w, 200, map[string]any{"url": "/preview/" + tok + "/" + escapePath(rel), "folder": true, "path": rel,
		"bytes": st.Size(), "modified": st.ModTime()})
}

func (p *previewStore) get(tok string) *previewPage {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pages[tok]
}

// previewCSP makes a preview's page a sandbox: scripts run, but on an origin of
// their own, with no reach into Chimera or its storage.
const previewCSP = "sandbox allow-scripts allow-forms allow-popups allow-modals allow-pointer-lock allow-downloads"

func (a *App) servePreview(w http.ResponseWriter, r *http.Request) {
	pg := a.previews.get(r.PathValue("token"))
	if pg == nil {
		http.Error(w, "This preview has expired: show it again from the chat.", http.StatusNotFound)
		return
	}
	if r.Header.Get("Sec-Fetch-Dest") == "document" && a.previews.spins(pg) {
		r = asWritten(r)
	}
	w.Header().Set("Content-Security-Policy", previewCSP)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Access-Control-Allow-Origin", "*") // the sandboxed page's own fetches (its origin is "null")
	rel := r.PathValue("path")
	if rel == "" && pg.file != "" {
		rel = pg.file
	}
	if (rel == "" || rel == "index.html") && pg.file == "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(shownPage(r, pg.html)))
		return
	}
	full, err := "", errors.New("no folder")
	if pg.folder != "" {
		full, err = insideFolder(pg.folder, rel)
	}
	if err != nil {
		if b, ok := a.besideFile(rel); ok { // it belongs beside the page and isn't there (page_tools.go)
			w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(rel)))
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write(b)
			return
		}
		if pg.folder == "" {
			http.Error(w, "This chat has no folder, so the page's files can't be found.", http.StatusNotFound)
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f, err := openReal(full)
	if err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(full))); ct != "" {
		w.Header().Set("Content-Type", ct)
	} else {
		switch strings.ToLower(filepath.Ext(full)) {
		case ".obj", ".mtl", ".gltf":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		case ".glb":
			w.Header().Set("Content-Type", "model/gltf-binary")
		}
	}
	switch strings.ToLower(filepath.Ext(full)) {
	case ".html", ".htm", ".js", ".mjs", ".css", ".json":
		// What a page runs is read afresh, so Reload shows the newest (after a model's edit_file, say).
		w.Header().Set("Cache-Control", "no-store")
	case ".glb", ".gltf", ".bin", ".obj", ".mtl", ".stl", ".ply", ".fbx":
		// A model is asked about again each time (a 304 while it's the same), so a game shows the model
		// as it is now after an edit by hand (edit3d.go).
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "private, max-age=300")
	}
	if (onPhonePreview(r) || inChat(r) || opensPage(r)) && isPageFile(full) && st.Size() <= previewMax {
		if b, err := io.ReadAll(io.LimitReader(f, previewMax+1)); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Last-Modified", st.ModTime().UTC().Format(http.TimeFormat)) // document.lastModified
			_, _ = w.Write([]byte(shownPage(r, string(b))))
			return
		}
	}
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

// insideFolder joins a page's relative path to its folder, and refuses anything
// that would leave the folder (also through a link) or names a hidden file.
func insideFolder(folder, rel string) (string, error) {
	rel = filepath.FromSlash(strings.TrimPrefix(rel, "/"))
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".." || strings.HasPrefix(part, ".") {
			return "", fmt.Errorf("refused")
		}
	}
	folder, err := filepath.Abs(folder) // (one given to chimera --check-skill may not be whole, and openReal compares whole ones)
	if err != nil {
		return "", err
	}
	full := filepath.Join(folder, rel)
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(full)
	if err != nil {
		return "", err
	}
	if real != root && !strings.HasPrefix(real, root+string(filepath.Separator)) {
		return "", fmt.Errorf("refused")
	}
	if st, err := os.Lstat(real); err == nil && !st.IsDir() && !st.Mode().IsRegular() {
		return "", errNotOrdinary
	}
	return real, nil
}

// errNotOrdinary is for a pipe or a device, which a command can leave where a file should be: opening a pipe waits for
// whoever writes it, for good when nobody does.
var errNotOrdinary = errors.New("it isn't an ordinary file")
