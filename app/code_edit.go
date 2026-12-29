package main

// Changing a reply's code by hand (Nov 29): Edit on a code block in a chat. The page puts
// your code into the reply (it reads messages the same way it draws them, messageParts in
// app.js) and sends the whole reply back with the one it was made from, so a reply that
// changed meanwhile isn't overwritten. Your version is then the reply: Copy, Download, the
// preview, Save files and the model on your next message all get it. What the model wrote
// is kept beside it (AsWritten), to put back.

import (
	"net/http"
	"strconv"
)

const replyEditMax = 8 << 20 // a reply's size, far past what a model writes

func (a *App) handleEditReply(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Before  string `json:"before"`  // the reply the change was made to
		Content string `json:"content"` // and the reply with it
		Restore bool   `json:"restore"` // or: what the model wrote, back
		Twins   bool   `json:"twins"`   // or: the reply from before Romulus and Remus changed it, or after, in its place (twins.go)
	}
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeErr(w, 404, "no such message")
		return
	}
	if err := readJSON(r, &req, 2*replyEditMax+(1<<16)); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if !req.Restore && !req.Twins && (req.Content == "" || len(req.Content) > replyEditMax) {
		writeErr(w, 400, "That's not a reply Chimera can keep.")
		return
	}
	id := r.PathValue("id")
	if _, err := a.sessions.Get(id); err != nil {
		writeErr(w, 404, "no such chat")
		return
	}
	var refused string
	var reply SessionMessage
	summarized := false
	// Edit, not Update: changing a reply's code leaves the chat where it is in the list.
	_, err = a.sessions.Edit(id, func(s *Session) {
		if idx < 0 || idx >= len(s.Messages) || s.Messages[idx].Role != "assistant" {
			refused = "Only a model's reply can be changed this way."
			return
		}
		m := &s.Messages[idx]
		switch {
		case m.Status == "pending" || m.LongRun != nil && m.LongRun.State == "working" && a.hydraLeadsRun(id, m.LongRun):
			refused = "That reply is still being written."
		case m.Content != req.Before:
			refused = "That reply has changed since. Open the chat again, then change it."
		case req.Restore && m.AsWritten == "":
			refused = "That reply is already as the model wrote it."
		case req.Twins && (m.Twins == nil || m.Twins.First == "" || m.AsWritten != ""):
			refused = "There's no other version of that reply."
		default:
			if req.Twins { // the two change places: no change of the person's own, so nothing for AsWritten
				w := *m.Twins
				m.Content, w.First = w.First, m.Content
				m.PageCheck, w.Check, w.Old = w.Check, m.PageCheck, !w.Old
				m.Twins = &w
			} else {
				content := req.Content
				if req.Restore {
					content = m.AsWritten
				}
				if m.AsWritten == "" && content != m.Content {
					m.AsWritten = m.Content
				}
				m.Content = content
				if m.AsWritten == m.Content {
					m.AsWritten = ""
				}
			}
			if idx > 0 && len(s.Messages[idx-1].DocHits) > 0 {
				m.Cites, _ = docCites(m.Content, len(s.Messages[idx-1].DocHits))
			}
			reply = *m
			// A compacted chat sends a summary of its middle: a change there doesn't reach the model.
			summarized = s.Compact != nil && idx >= 1 && idx < s.Compact.Upto
		}
	})
	switch {
	case err != nil:
		writeErr(w, 500, refusedWords(err))
	case refused != "":
		writeErr(w, 409, refused)
	default:
		writeJSON(w, 200, map[string]any{"content": reply.Content, "as_written": reply.AsWritten, "summarized": summarized, "twins": reply.Twins, "page_check": reply.PageCheck})
	}
}
