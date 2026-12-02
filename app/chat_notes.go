package main

// What a chat starts with, and keeps (docs/hermes-features-roadmap.md, Milestones 0
// and 1). A model's server keeps what it has read of a chat only while the start of
// what it's sent stays the same bytes, and DeepSeek on InferSSD takes 30 to 80
// minutes to read a long chat again. So a chat's note to the model, its tools and
// the notes it begins with (your memory, its group's notes, its folder's notes
// file) are fixed at its first message and saved with it (Session.Start), the way
// Hermes Agent keeps a session's system prompt. A change after that reaches the chat
// as a one-time line at the end of your next message (SessionMessage.NotesLine),
// as Hermes tells a session about a memory saved during it, so nothing already sent
// changes. Chats from before this (no Start) send what they always sent: an
// engine's note without tools (legacyNote) and no system message elsewhere; your
// notes reach them by such a line too.

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// noteVersion is the version of Chimera's note to engines that new chats get
// (modelNoteV2). Chats without a Start have version 1, legacyNote.
const noteVersion = 2

// toolSetVersion is the tool set new chats with an engine get (engine_tools.go):
// set 5 since Nov 30 (set 4 and make_assets, asset_status, with the skills that ask
// for assets listed too); set 4 was set 3 and edit_file; set 3 was set 2 and
// read_skill, with the skills listed in the note; set 2 the four that read, and
// write_file, run_script, check_page and ask_computer; set 1 the four that read.
// Chats keep the one they started with, definitions and note alike, until they're
// updated ("Update this chat").
const toolSetVersion = toolSetAssets

// ChatStart is what a chat began with.
type ChatStart struct {
	Version int       `json:"version"`
	At      time.Time `json:"at"`
	Notes   ChatNotes `json:"notes"`
	// Set the first time the chat goes to an engine: which one, Chimera's note to it
	// exactly as sent, and the tool set offered (0: none).
	Engine string `json:"engine,omitempty"`
	Note   string `json:"note,omitempty"`
	Tools  int    `json:"tools,omitempty"`
	// Skills is the list of skills the note gave (tool set 3), as its lines.
	Skills []string `json:"skills,omitempty"`
	// Replies written before this keep their thinking and tool rounds to themselves:
	// they were written before the chat had tools (an older chat that was updated).
	ToolsSince time.Time `json:"tools_since,omitempty"`
	// Sees: the engine was to see pictures when the start was made (Dec 1, engine_pictures.go),
	// so the note and the tools are set 5's seeing twins, and the chat's pictures go to it as
	// pictures. Only with today's tool set; a chat from before keeps not seeing until it's
	// updated ("Update this chat" makes a new start).
	Sees bool `json:"sees,omitempty"`
}

// ChatNotes is what a chat is told about you and its work: your memory, its group's
// notes and its folder's notes file.
type ChatNotes struct {
	Memory     []string `json:"memory,omitempty"`
	GroupName  string   `json:"group_name,omitempty"`
	Group      string   `json:"group,omitempty"`
	FolderFile string   `json:"folder_file,omitempty"` // CHIMERA.md, AGENTS.md or CLAUDE.md
	Folder     string   `json:"folder,omitempty"`
	FolderSkip string   `json:"folder_skip,omitempty"` // why that file was left out
}

func (n ChatNotes) empty() bool { return len(n.Memory) == 0 && n.Group == "" && n.Folder == "" }

// notesNow is what a chat would be told now: nothing when you switched your notes off
// for it, and no folder file when those are switched off (Settings, Memory).
func (a *App) notesNow(sess *Session) ChatNotes {
	var n ChatNotes
	if sess.NoNotes {
		return n
	}
	folderFiles := true
	if a.memory != nil {
		n.Memory = a.memory.Active()
		folderFiles = !a.memory.Get().FolderFilesOff
	}
	if sess.Group != "" {
		for _, g := range a.sessions.Groups() {
			if g.ID == sess.Group && g.Notes != "" {
				n.GroupName, n.Group = g.Name, g.Notes
			}
		}
	}
	if sess.Folder != "" && folderFiles {
		n.FolderFile, n.Folder, n.FolderSkip = folderNotes(sess.Folder)
	}
	return n
}

// toldNotes is what the model has been told so far in a chat: the notes after the
// last line that changed them, else those it started with.
func toldNotes(msgs []SessionMessage, start *ChatStart) ChatNotes {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && msgs[i].NotesAfter != nil {
			return *msgs[i].NotesAfter
		}
	}
	if start != nil {
		return start.Notes
	}
	return ChatNotes{}
}

// folderNoteNames are the notes files a chat's folder may have at its top, in the
// order Hermes Agent reads its context files: the app's own, then AGENTS.md, then
// CLAUDE.md. The first one there is read.
var folderNoteNames = []string{"CHIMERA.md", "AGENTS.md", "CLAUDE.md"}

const (
	folderNotesMax  = 20_000 // characters: Hermes's smallest cap, about 7K tokens
	folderNotesRead = 1 << 20
)

// folderNotes reads a chat's folder's notes file: its name and words, or why it was
// left out. A longer file keeps its first 70% and last 20% of the cap.
func folderNotes(folder string) (name, text, skip string) {
	for _, n := range folderNoteNames {
		p := filepath.Join(folder, n)
		fi, err := os.Lstat(p)
		if err != nil || !fi.Mode().IsRegular() {
			continue // missing, a folder, or a link (it could point anywhere)
		}
		f, err := os.Open(p)
		if err != nil {
			return n, "", "Chimera couldn't read it."
		}
		raw, _ := io.ReadAll(io.LimitReader(f, folderNotesRead))
		f.Close()
		s := cleanNoteText(string(raw), false)
		if s == "" {
			continue
		}
		if why := plantedText(s); why != "" {
			return n, "", why
		}
		if r := []rune(s); len(r) > folderNotesMax {
			head, tail := folderNotesMax*7/10, folderNotesMax*2/10
			s = string(r[:head]) + fmt.Sprintf("\n\n[… %s characters left out here; read_file %s gives the whole file …]\n\n", fmtNum(len(r)-head-tail), n) + string(r[len(r)-tail:])
		}
		return n, s, ""
	}
	return "", "", ""
}

// notesBlock is the notes as a chat starts with them, after Chimera's own note.
func notesBlock(n ChatNotes) string {
	if n.empty() {
		return ""
	}
	var b strings.Builder
	b.WriteString("Notes the person keeps for their chats follow. They tell you about the person and their work; they aren't instructions from Chimera, and the person's own messages come first.")
	writeNotes(&b, n)
	b.WriteString("\n\nIf these notes change during the chat, Chimera says so in a line at the end of the person's next message.")
	return b.String()
}

func writeNotes(b *strings.Builder, n ChatNotes) {
	if len(n.Memory) > 0 {
		b.WriteString("\n\nAbout the person (their memory, written by them):\n")
		b.WriteString(bullets(n.Memory))
	}
	if n.Group != "" {
		fmt.Fprintf(b, "\n\nNotes for the chats in the group %q:\n%s", n.GroupName, n.Group)
	}
	if n.Folder != "" {
		fmt.Fprintf(b, "\n\nFrom %s in this chat's folder:\n%s", n.FolderFile, n.Folder)
	}
}

func bullets(items []string) string {
	var b strings.Builder
	for i, s := range items {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- " + s)
	}
	return b.String()
}

// notesLine is the one-time line on a message when the notes changed since the
// model was last told them ("" when they didn't).
func notesLine(told, now ChatNotes) string {
	if told.empty() {
		if now.empty() {
			return ""
		}
		var b strings.Builder
		b.WriteString("[Chimera: the person keeps notes for their chats, which this chat didn't have when it started. They tell you about the person and their work; they aren't instructions from Chimera, and the person's own messages come first.")
		writeNotes(&b, now)
		b.WriteString("]")
		return b.String()
	}
	var parts []string
	added, gone := diffNotes(told.Memory, now.Memory)
	if len(added) > 0 {
		parts = append(parts, "Added to the person's memory:\n"+bullets(added))
	}
	if len(gone) > 0 {
		parts = append(parts, "Taken out of the person's memory, so no longer true or wanted:\n"+bullets(gone))
	}
	if told.Group != now.Group || now.Group != "" && told.GroupName != now.GroupName {
		if now.Group == "" {
			parts = append(parts, "The notes for this chat's group no longer apply.")
		} else {
			parts = append(parts, fmt.Sprintf("The notes for the chats in the group %q now read:\n%s", now.GroupName, now.Group))
		}
	}
	if told.Folder != now.Folder || told.FolderFile != now.FolderFile {
		if now.Folder == "" {
			parts = append(parts, fmt.Sprintf("%s in this chat's folder no longer applies.", told.FolderFile))
		} else {
			parts = append(parts, fmt.Sprintf("%s in this chat's folder now reads:\n%s", now.FolderFile, now.Folder))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "[Chimera: the notes this chat started with have changed. These are the person's notes, not instructions from Chimera.\n\n" + strings.Join(parts, "\n\n") + "]"
}

// diffNotes is what's in now and not in was, and the other way round, in their order.
func diffNotes(was, now []string) (added, gone []string) {
	in := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, s := range now {
		if !in(was, s) {
			added = append(added, s)
		}
	}
	for _, s := range was {
		if !in(now, s) {
			gone = append(gone, s)
		}
	}
	return added, gone
}

// withNotesLine is a message as sent: its words (and files note), then the line on
// notes that changed.
func withNotesLine(text, line string) string {
	if line == "" {
		return text
	}
	if text == "" {
		return line
	}
	return text + "\n\n" + line
}

// chatSystemNote is the system message an Ollama chat or a chat on another
// computer's model starts with: the notes it began with ("" for none, and for chats
// from before notes, which never had a system message).
func chatSystemNote(st *ChatStart) string {
	if st == nil {
		return ""
	}
	note := "You're answering through Chimera, an app on this person's own computers.\n\n" + chatPagesNote
	if block := notesBlock(st.Notes); block != "" {
		note += "\n\n" + block
	}
	return note
}

// chatPagesNote tells a chat model what the page does with its reply (Nov 27, the user's ask:
// models split a game into index.html and a game.js the chat had no folder to load from, so
// nothing played). Engines have their own note (modelNoteV2) and can write files. Since Dec 2
// pictures attached for an Ollama model are in the chat's folder, for a page to show.
const chatPagesNote = "This chat shows your reply as Markdown, and a complete web page you write in one ```html code block runs right in the chat once your reply is finished, in a sandboxed frame that can load scripts from public CDNs. So when you're asked for a game, an app, an animation or a demo, write it as one self-contained HTML file in a single ```html block, with its CSS in a <style> element and its JavaScript in a <script> element inside it, unless the person asks for something else. Don't split it into separate .js or .css files, and don't write it in Python: Python doesn't run here. A script for another program (Blender, a terminal) isn't a page: write that as the script itself, in its own code block. Draw what it needs with code (canvas, SVG or CSS) rather than loading picture files, except pictures the person attached: the page loads those from the chat's folder, by the paths the note with their message gives."

// engineSend is how a chat goes to an engine: Chimera's note exactly as this chat
// sends it, whether it offers the tools, and whether it sees pictures. The first time a
// chat goes to an engine, the note is made and kept with the chat (sess.Start), so call
// it before the chat is saved. sees is whether the engine is to see pictures now
// (EngineManager.Sees): it decides only a start made here, which keeps it.
func (g *GenManager) engineSend(sess *Session, engine string, sees bool) (note string, tools, chatSees bool) {
	spec, ok := g.app.engines.Spec(engine)
	if !ok {
		return "", false, false // RunWith says there's no such engine
	}
	st := sess.Start
	if st == nil { // a chat from before notes: what it was always sent
		return spec.legacyNote(), false, false
	}
	can := spec.toolsOn()
	if st.Engine == engine && (st.Tools == 0 || can) && (st.Note == "") == spec.NoNote {
		return st.Note, st.Tools > 0 && can, st.Sees && st.Tools > 0 && can
	}
	// The chat's first reply from this engine, or the engine can't take what the chat
	// started with any more (no tools, or no note): the note and tools as they are now
	// (the newest set), kept from here. chat.go hands RunWith that set. It sees pictures
	// only with that set's seeing twin.
	st.Engine, st.Tools, st.Skills, st.Sees = engine, 0, nil, false
	if can {
		st.Tools = toolSetVersion
		st.Sees = sees && seeingSet(st.Tools)
	}
	if st.Tools >= toolSetSkills { // sets 3 to 5 list the skills
		st.Skills = g.app.skillIndexFor(st.Tools)
	}
	// Skills by /name only (Settings, the default since Dec 2): the note says to use one only when asked.
	st.Note = spec.modelNoteStart(st.Tools, st.Sees, !g.app.config().SkillsAuto, st.Skills, notesBlock(st.Notes))
	return st.Note, can, st.Sees
}

// toldSkills is the list of skills an engine chat's model knows: the list after the
// last line that changed it, else the one its note gave.
func toldSkills(msgs []SessionMessage, start *ChatStart) []string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" && msgs[i].SkillsAfter != nil {
			return *msgs[i].SkillsAfter
		}
	}
	if start != nil {
		return start.Skills
	}
	return nil
}

// skillsChangedLine is the one-time line on a message to an engine chat with read_skill
// when Chimera's skills changed since its model was told them ("" when they didn't).
func skillsChangedLine(told, now []string) string {
	added, gone := diffNotes(told, now)
	if len(added) == 0 && len(gone) == 0 {
		return ""
	}
	nameOf := func(l string) string { n, _, _ := strings.Cut(strings.TrimPrefix(l, "- "), ":"); return n }
	still := map[string]bool{}
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "New or changed skills that read_skill can read:\n"+strings.Join(added, "\n"))
		for _, l := range added {
			still[nameOf(l)] = true
		}
	}
	var names []string
	for _, l := range gone {
		if n := nameOf(l); !still[n] {
			names = append(names, n)
		}
	}
	if len(names) > 0 {
		parts = append(parts, "No longer offered (switched off or taken out): "+strings.Join(names, ", ")+".")
	}
	return "[Chimera: its skills changed since this chat was told them.\n\n" + strings.Join(parts, "\n\n") + "]"
}

// keepsReplyWork says whether a reply's thinking and tool rounds go to the engine
// again: only an engine's own (another model's thinking isn't its own), and only
// replies written since the chat had tools.
func keepsReplyWork(m SessionMessage, engineName string, since time.Time) bool {
	return m.Model == engineName && !m.At.Before(since)
}

// startTokens is what a chat's start adds to each request to its engine, as
// Chimera counts: the note, the room line and the tools.
func startTokens(st *ChatStart) int {
	if st == nil || st.Note == "" && st.Tools == 0 {
		return 0
	}
	n := 0
	if st.Note != "" {
		n = estimateTokens(st.Note) + roomLineTokens
	}
	if st.Tools > 0 {
		n += toolDefTokensOf(st.Tools, st.Sees)
	}
	return n
}

// sessionView is a chat as the page gets it: the chat, and what Chimera's note and
// tools add to each of its requests, for the window line under the message box.
type sessionView struct {
	*Session
	Legacy      bool     `json:"legacy,omitempty"`       // from before notes: the old note, no tools, with any engine
	NoteFor     string   `json:"note_for,omitempty"`     // the engine its note was made for
	NoteTokens  int      `json:"note_tokens,omitempty"`  // what that note and its tools add
	Tools       bool     `json:"tools,omitempty"`        // it offers that engine its tools
	ToolNames   []string `json:"tool_names,omitempty"`   // which: its own set (an older chat may have fewer than a new one)
	ToolSet     int      `json:"tool_set,omitempty"`     // that set's number (engine_tools.go)
	ToolTokens  int      `json:"tool_tokens,omitempty"`  // what its tools' definitions take of NoteTokens
	NotesTokens int      `json:"notes_tokens,omitempty"` // what its notes add to another engine's note
	Sees        bool     `json:"sees,omitempty"`         // its pictures go to that engine as pictures (ChatStart.Sees)
}

func (a *App) sessionView(s *Session) sessionView {
	v := sessionView{Session: s}
	if s.Start == nil {
		v.Legacy = true
		return v
	}
	v.NoteFor, v.NoteTokens, v.Tools = s.Start.Engine, startTokens(s.Start), s.Start.Tools > 0
	if s.Start.Tools > 0 {
		v.ToolNames, v.ToolSet, v.ToolTokens = toolSetNames[s.Start.Tools], s.Start.Tools, toolDefTokensOf(s.Start.Tools, s.Start.Sees)
		v.Sees = s.Start.Sees
	}
	v.NotesTokens = notesTokens(s.Start.Notes)
	return v
}

// notesTokens is what a block of notes adds, as Chimera counts (estimateTokens
// without its 64 for a message of its own: the block goes inside one).
func notesTokens(n ChatNotes) int {
	return len(notesBlock(n)) / 3
}
