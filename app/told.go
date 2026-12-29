package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// What a model is told before and beside the person's words, for them to read (Session → Context → What the model is
// told): Chimera's note, which a chat keeps as it began with it, the lines that go along with a message, and its tools.

type toldView struct {
	Note  string     `json:"note"`            // Chimera's note with the person's own notes in it ("": none, a chat from before notes)
	Lines string     `json:"lines,omitempty"` // what went along with the newest message, or would with the first
	Tools []toldTool `json:"tools,omitempty"`
	Fresh bool       `json:"fresh,omitempty"` // of a new chat, as it would be told now
	Older bool       `json:"older,omitempty"` // the chat keeps a note from an earlier Chimera, or for another model
}

type toldTool struct {
	Name string `json:"name"`
	What string `json:"what"`
}

// toldFor is what a chat's model is told: the engine's, or the Ollama model's here when it's given (with tools when the
// chat has them on). A chat without messages is a new one, in its group and with its switches.
func (a *App) toldFor(sess *Session, engine, ollama string) toldView {
	now := time.Now()
	v := toldView{Fresh: len(sess.Messages) == 0}
	if v.Fresh {
		sess.Start = &ChatStart{Version: noteVersion, At: now, Notes: a.notesNow(sess), ToolsSince: now}
	}
	kit := toolKit{}
	switch {
	case engine != "":
		was := sess.Start != nil && sess.Start.Note != ""
		sees, _ := a.engines.Sees(engine)
		note, tools, _ := a.gens.engineSend(sess, engine, sees)
		if v.Note = note; tools {
			sess.Start.Programs, _ = a.programsFor(sess, "")
			v.Note, kit = sess.Start.told(), kitOf(sess.Start)
		}
		v.Older = !v.Fresh && was && kit.set < toolSetVersion
	case ollama != "" && sess.Start != nil:
		programs, _ := a.programsFor(sess, "")
		if m, ok := a.toolsFor(sess, chatReq{Model: ollama, Here: true}, "", SessionMessage{}, nil); ok && (sess.ToolsOn || len(programs) > 0) {
			sess.Start.Programs = programs
			v.Note = a.ollamaStart(sess, ollamaSpec(m), chatReq{}, now).told()
			kit = kitOf(sess.Start)
			break
		}
		fallthrough
	default:
		v.Note = chatSystemNoteHeads(sess.Start, a.chatPicturesOn(sess, chatReq{}), hasHeadReply(sess.Messages))
	}
	if v.Fresh {
		v.Lines = sentNotes(SessionMessage{TimeLine: timeLine(now), NetLine: a.networkLine(kit, !sess.NoWeb, false)})
	}
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if m := sess.Messages[i]; m.Role == "user" {
			m.VMCLine = "" // the visual memory's brief shows in Session by itself
			v.Lines = withNotesLine(sentNotes(m), m.RoomLine)
			break
		}
	}
	v.Tools = toldTools(kit)
	return v
}

func toldTools(kit toolKit) (out []toldTool) {
	if kit.set == 0 {
		return nil
	}
	var defs []struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"function"`
	}
	if json.Unmarshal(kit.defs(), &defs) != nil {
		return nil
	}
	for _, d := range defs {
		out = append(out, toldTool{d.Function.Name, d.Function.Description})
	}
	return out
}

// handleTold answers GET /api/told?chat=…, or for a new chat with its group and switches (work_in=… for each open program
// it's to work in), and engine=… or ollama=….
func (a *App) handleTold(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sess := &Session{Group: q.Get("group"), NoNotes: q.Get("no_notes") != "", NoWeb: q.Get("no_web") != "", ToolsOn: q.Get("tools") != "", WorkIn: q["work_in"]}
	if id := q.Get("chat"); id != "" {
		s, err := a.sessions.Get(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, "That chat isn't there any more.")
			return
		}
		sess = s
	}
	writeJSON(w, http.StatusOK, a.toldFor(sess, strings.TrimPrefix(q.Get("engine"), "engine:"), q.Get("ollama")))
}
