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
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// noteVersion is the version of Chimera's note that new chats get: 3 since Dec 26 2026, which also tells of diagrams
// (diagramNote); 2 was the note without (modelNoteV2 for engines). Chats without a Start have version 1, legacyNote.
const noteVersion = 3

// toolSetVersion is the tool set new chats with an engine get (engine_tools.go):
// set 18 since Dec 30 (set 17's, with other words on pages and on facts: engine_tools_facts.go);
// set 17 was set 16's, with two more in the short wording (Dec 28: engine_tools_reach.go);
// set 16 was set 15's and change_surface (Dec 27: engine_tools_surface.go); set 15 was set 14's and look_up,
// find_pictures (Dec 24: engine_tools_hands.go); set 14 set 13's with a look_at that shows a part larger;
// set 13 since Dec 22, night (set 12's tools, past the chat's folder once the person allows it, and five new
// ones: engine_tools_desk.go); set 12 was set 11 and check_site (Dec 22: engine_tools_site.go);
// set 11 since Dec 21, later (set 10's tools, with a check_page that opens a page at a phone's size
// and uses it, and a job_results that gives each answer as it lands: engine_tools_page_steps.go);
// set 10 was set 9's with a start_jobs that takes a thinking level per job and a
// check_page that takes a query; set 9 was set 8 and start_jobs, job_results (Dec 20:
// engine_tools_jobs.go); set 8 was set 7's tools, with a read_file and a look_at that say they read
// PDFs (Dec 16: pdf_read.go); set 7 was set 6's tools with a check_page that scrolls and says how
// tall a page is (Dec 9); set 6 was set 5 and web_search, read_url (Dec 2); set 5 was set 4 and make_assets,
// asset_status (Nov 30, with the skills that ask for assets listed too); set 4 was set 3 and edit_file; set 3 was set 2 and
// read_skill, with the skills listed in the note; set 2 the four that read, and
// write_file, run_script, check_page and ask_computer; set 1 the four that read.
// Chats keep the one they started with, definitions and note alike, until they're
// updated ("Update this chat").
const toolSetVersion = toolSetFacts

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
	// From tool set 13 on (engine_tools_desk.go): the short wording of the tools; which of the wording's tools
	// the chat got (nil: all of them), those that could work here when it began; and the cards of the person's
	// apps, each with its definition as it was sent.
	Short     bool       `json:"short,omitempty"`
	ToolNames []string   `json:"tool_names,omitempty"`
	Cards     []ToolCard `json:"cards,omitempty"`
	// Programs are the open programs the chat works in (Session.WorkIn), each with its tools and what's said of it as they
	// were sent: they go after the rest. OnlyPrograms: a model in Ollama has nothing but those (programs_chat.go).
	Programs     []ChatProgram `json:"programs,omitempty"`
	OnlyPrograms bool          `json:"only_programs,omitempty"`
}

// Going back to 1.2.0: it refuses every call of a tool set it doesn't know. So a chat on a newer one than its last,
// 12, is saved as being on 12, with its own set beside it, and goes on there with the tools 1.2.0 has.

func (st ChatStart) MarshalJSON() ([]byte, error) {
	type plain ChatStart
	out := struct {
		plain
		Set int `json:"tool_set,omitempty"`
	}{plain: plain(st)}
	if st.Tools > toolSetSite {
		out.Tools, out.Set = toolSetSite, st.Tools
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // as marshalChat
	err := enc.Encode(out)
	return b.Bytes(), err
}

func (st *ChatStart) UnmarshalJSON(b []byte) error {
	type plain ChatStart
	var in struct {
		plain
		Set int `json:"tool_set"`
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return err
	}
	*st = ChatStart(in.plain)
	short := strings.Contains(st.Note, "You can work on this computer with your tools: its files") // deskNoteShort
	switch {
	case in.Set > 0:
		st.Tools = in.Set
	case st.Tools == toolSetSite && strings.Contains(st.Note, toolsSentenceFacts):
		st.Tools = toolSetFacts
	case st.Tools == toolSetSite && strings.Contains(st.Note, toolsSentenceReach):
		st.Tools = toolSetReach
	case st.Tools == toolSetSite && strings.Contains(st.Note, toolsSentenceSurface):
		st.Tools = toolSetSurface
	case st.Tools == toolSetSite && strings.Contains(st.Note, toolsSentenceHands):
		st.Tools = toolSetHands
	case st.Tools == toolSetSite && strings.Contains(st.Note, toolsSentencePart):
		st.Tools = toolSetPart
	case st.Tools == toolSetSite && (short || strings.Contains(st.Note, toolsSentenceDesk)):
		// 1.2.0 saved the chat since, without what it doesn't know: the note still says which tools it's about.
		st.Tools, st.Short = toolSetDesk, short
	}
	return nil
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
	group := sess.Group
	if group == "" && sess.StepOf != "" { // a step of a run stands in no group: its run's chat does
		if run, err := a.sessions.Get(sess.StepOf); err == nil {
			group = run.Group
		}
	}
	if group != "" {
		for _, g := range a.sessions.Groups() {
			if g.ID == group && g.Notes != "" {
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
// timeLine is the date and time on this computer, as a message tells a model (a model knows them
// no other way: asked the date on Dec 2, qwen3.8:27b said it has no clock).
func timeLine(t time.Time) string {
	return "[Chimera: on the person's computer it's " + t.Format("Monday, January 2, 2006, 3:04 PM MST") + ".]"
}

// sentNotes is what goes after a message's words and files note: the line on your notes it went
// with, if any, the date and time it was sent (timeLine), which computers there are (NetLine), the
// visual memory's brief it went with (VMCLine, only in a chat with the visual memory on; empty for
// every other message), and what it told an engine of the jobs its earlier replies left going
// (JobsLine; empty for every other). Last comes what's in the chat's pixel game, where it has one (GameLine).
func sentNotes(m SessionMessage) string {
	return withNotesLine(withNotesLine(withNotesLine(withNotesLine(withNotesLine(m.NotesLine, m.TimeLine), m.NetLine), m.VMCLine), m.JobsLine), m.GameLine)
}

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
func chatSystemNote(st *ChatStart) string { return chatSystemNoteFor(st, false) }

// chatSystemNoteFor is chatSystemNote for a chat that may show pictures from the web, or not
// (chatPicturesOn): such a chat is also told how to ask for one (chatPicturesNote).
func chatSystemNoteFor(st *ChatStart, pictures bool) string {
	return chatSystemNoteHeads(st, pictures, false)
}

// chatSystemNoteHeads is chatSystemNoteFor for a chat whose messages hold a Head's reply
// (heads, hasHeadReply): such a chat is also told that the Heads' work isn't the model's
// (chatHeadsNote).
func chatSystemNoteHeads(st *ChatStart, pictures, heads bool) string {
	if st == nil {
		return ""
	}
	note := "You're answering through Chimera, an app on this person's own computers.\n\n" + chatPagesNote
	if pictures {
		note += "\n\n" + chatPicturesNote
	}
	if st.Version >= 3 && canDrawDiagrams() {
		note += "\n\n" + diagramNote
	}
	if heads {
		note += "\n\n" + chatHeadsNote
		if pictures {
			note += chatHeadsPicturesNote
		}
		note += chatHeadsAskedNote
	}
	if block := notesBlock(st.Notes); block != "" {
		note += "\n\n" + block
	}
	return note
}

// chatPicturesNote tells a chat model it can show pictures from the web in its reply (Dec 2, the
// user's ask: answers like Gemini's, a film's poster by each film it suggests). Chimera finds
// each one and shows it where the words ask (web_pictures.go). Only for a chat that may use the
// web (chatPicturesOn). Since Dec 2, night (the user's "Yes, fix both"), it says the model should
// show them: qwen3.8:27b, asked for 10 films with Thinking off, asked for posters in 13 of 20
// replies with the words before ("Where one would help, such as…") and 8 of 10 with these, and
// for books, albums, shows, an animal, places and machines in 13 of 21 replies against 9 of 24,
// with none in a Python answer, a game or an explanation. Since Dec 3 (the user's "Yes, build
// them", after their chat about new films showed few posters) it says naming the thing is all it
// takes, with no link or search result needed: a model with web results in front of it took them
// for where pictures come from. Measured the same way, it did about as well as the words before,
// not clearly better: pictures in 17 of 25 replies to the standard prompts (117 asked) against 9 of
// 13 (56), and in 12 of 14 replays of that chat's turns (with the list and the reminder in its web
// line, webLine) against 5 of 6, none in an answer that needs none; asked for "10 cool looking
// posters" after the list, its films were all the list's (0 of 39 off it, against 10 of 20), but
// about one reply in three to that still says it can't show posters, whatever the words. A longer
// wording ("…so you never need a link, a file or a picture in search results…", and "You won't see
// the picture, so don't describe how it looks") did no better and named its example film twice.
const chatPicturesNote = "Your reply can show pictures from the web, too, and should wherever a picture helps: a poster or cover for each film, show, book or album you suggest, and a picture of an animal, a place, a building or a product you describe. Start the line or list item about it with ![name](picture), naming the one thing it shows the way an encyclopedia names it (a film with its year, a product with its maker and model), for example: 1. ![The Odyssey (2026 film)](picture) **The Odyssey** (2026): … Chimera finds a picture of it on the web and shows it there (naming it is all it takes, with no link or search result needed); one on a line of its own is shown bigger. Don't write a link to a picture yourself, don't use this inside code or a page you write, and show at most 10 pictures in a reply."

// chatHeadsNote tells a chat model, in a chat that holds a Head's reply, that the Heads' work
// isn't its own (Dec 3). That day deepseek-r1:70b, given "add a goblin driving it" after two
// Z-Image Turbo pictures, answered with a Head's reply of its own, a goblin in its words, and no
// picture was made (the user's "Picture above test 4"): a Head's reply went to it as its own turn.
// Replayed straight to Ollama as Chimera sent it, deepseek-r1:70b faked one in 19 of 20 replies (in
// the Head's own form, or with a made-up picture link) and qwen3.8:27b in 20 of 20, thinking or not.
// With this and each Head's reply as Chimera's line after the person's message (headReplyLine),
// none did: qwen3.8:27b in 20 replies thinking and 20 not, gemma4:12b in 10 (10 of 10 before), each
// saying it can't and giving words a picture tool could draw it from, and "nice, thanks!" still got
// an ordinary answer. deepseek-r1:70b, gone from the Studio by then, wasn't asked with these words;
// with the same line and the sentence worded a little differently it faked none in 10. Each alone
// did much less (10 replies each, deepseek-r1:70b, qwen3.8:27b and qwen3.8:27b with thinking off:
// the sentence alone faked in 1, 4 and 10, the line alone in 7, 6 and at least 5). The part on
// ![name](picture) goes only where the chat is told it can show pictures from the web
// (chatPicturesNote): with no such line a model wrote one for the goblin, which Chimera would look
// for on the web.
const (
	chatHeadsNote         = "In this chat, some of the person's messages went to one of Chimera's tools (a Head) instead of you, and a line from Chimera after each says what the tool made. That work was the tool's, not yours: you can't make or change such pictures or 3D models yourself, or hand a request to a tool. When the person asks for one, never write a reply that says one was made"
	chatHeadsPicturesNote = ", and don't use ![name](picture) for it (that only finds pictures of real things on the web)"
	chatHeadsAskedNote    = ": say you can't make it yourself, and you may give the words a picture tool could draw it from."
)

// headReplyLine is a Head's reply as a chat model gets it in a chat with a start
// (chatHistoryFor): Chimera's line, after the person's message the Head answered, saying which of
// its tools that was and what it made, with the Head's own words quoted. It isn't a turn of the
// model's own: whatever stands in its turn, the model writes again. As the model's turn, this very
// line came back from deepseek-r1:70b in 10 of 10 replies, a goblin's picture in it.
func headReplyLine(m SessionMessage) string {
	name := m.Model
	if name == "" {
		name = m.Plugin
	}
	var files []string
	for _, f := range m.Files {
		files = append(files, f.Name+" ("+headFileWord(f)+")")
	}
	line := "[Chimera: this message went to " + name + ", one of Chimera's tools (a Head), not to you."
	if len(files) > 0 {
		return line + " It made " + andList(files) + " and said: “" + strings.TrimSpace(m.Content) + "”]"
	}
	return line + " It said: “" + strings.TrimSpace(m.Content) + "”]"
}

// headFileWord is what a file a Head made is, in a few words.
func headFileWord(f SessionFile) string {
	name := strings.ToLower(f.Name)
	switch {
	case strings.HasPrefix(f.MIME, "image/") && f.Width > 0 && f.Height > 0:
		return fmt.Sprintf("a %d×%d picture", f.Width, f.Height)
	case strings.HasPrefix(f.MIME, "image/"):
		return "a picture"
	case strings.HasPrefix(f.MIME, "video/") || strings.HasSuffix(name, ".mp4") || strings.HasSuffix(name, ".webm") || strings.HasSuffix(name, ".mov"):
		return "a video"
	case modelOrVideo(f):
		return "a 3D model"
	case strings.HasPrefix(f.MIME, "audio/"):
		return "a sound"
	case strings.HasPrefix(f.MIME, "text/html"):
		return "a page"
	}
	return "a file"
}

// hasHeadReply says whether a chat's messages, as they're sent, hold a Head's finished reply.
func hasHeadReply(msgs []SessionMessage) bool {
	for _, m := range msgs {
		if m.Role == "assistant" && m.Plugin != "" && m.Status != "pending" && m.Status != "error" && m.Content != "" {
			return true
		}
	}
	return false
}

// chatPicturesOn says whether a chat's replies may show pictures from the web: web search on in
// Settings, the chat not kept off the web, and the message not sent Offline.
func (a *App) chatPicturesOn(sess *Session, req chatReq) bool {
	return a.webOn() && sess != nil && !sess.NoWeb && !req.Offline && !req.plain // (a run puts only the words together)
}

// chatPagesNote tells a chat model what the page does with its reply (Nov 27, the user's ask:
// models split a game into index.html and a game.js the chat had no folder to load from, so
// nothing played). Engines have their own note (modelNoteV2) and can write files. Since Dec 2
// pictures attached for an Ollama model are in the chat's folder, for a page to show.
// That words are the ordinary answer comes first: with pages first, qwen3.5:9b answered 18 of 26 plain
// questions ("What is 15% of 240?") with a web page, and with this none of 26 (Dec 23).
const chatPagesNote = "This chat shows your reply as Markdown. Answer in words: a question, a fact, a sum, advice, a list, a story or a translation needs no web page. Only when you're asked for a page, a game, an app, an animation or a demo, write it as one self-contained HTML file in a single ```html code block, with its CSS in a <style> element and its JavaScript in a <script> element inside it, unless the person asks for something else: a complete page like that runs here in the chat once your reply is finished, in a sandboxed frame that can load scripts from public CDNs. Don't split it into separate .js or .css files, and don't write it in Python: Python doesn't run here. A script for another program (Blender, a terminal) isn't a page: write that as the script itself, in its own code block. Draw what it needs with code (canvas, SVG or CSS) rather than loading picture files, except pictures the person attached: the page loads those from the chat's folder, by the paths the note with their message gives."

// engineSend is how a chat goes to an engine: Chimera's note exactly as this chat
// sends it, whether it offers the tools, and whether it sees pictures. The first time a
// chat goes to an engine, the note is made and kept with the chat (sess.Start), so call
// it before the chat is saved. sees is whether the engine is to see pictures now
// (EngineManager.Sees), offline whether the message is sent Offline: they decide only a
// start made here, which keeps them.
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
	// Another version of the model it started with (its ladder, engine_ladder.go) goes on with what
	// the chat started with: it moves between them as it grows.
	if g.app.engines.SameModel(st.Engine, engine) && (st.Tools == 0 || can) && (st.Note == "") == spec.NoNote {
		return st.Note, st.Tools > 0 && can, st.Sees && st.Tools > 0 && can
	}
	// The chat's first reply from this engine, or the engine can't take what the chat
	// started with any more (no tools, or no note): the note and tools as they are now
	// (the newest set), kept from here. chat.go hands RunWith that set. It sees pictures
	// only with that set's seeing twin.
	st.Engine, st.Tools, st.Skills, st.Sees, st.Short, st.ToolNames, st.Cards, st.OnlyPrograms = engine, 0, nil, false, false, nil, nil, false
	kit := toolKit{}
	if can { // the tools that can work here, now
		kit = g.app.startKit(g.app.engines.mostContext(engine), sees)
		st.Tools, st.Sees, st.Short, st.ToolNames, st.Cards = kit.set, kit.sees, kit.short, kit.names, kit.cards
	}
	if kit.has("read_skill") { // sets 3 and on list the skills
		st.Skills = g.app.kitSkills(kit)
	}
	// Skills by /name only (Settings, the default since Dec 2): the note says to use one only when asked.
	st.Note = spec.noteFor(kit, !g.app.config().SkillsAuto, g.app.deskFacts(), st.Skills, withDiagrams(diagramsFor(kit), notesBlock(st.Notes)))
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
// again: only an engine's own, its model's other versions' too (names: engine_ladder.go;
// another model's thinking isn't its own), and only replies written since the chat had tools.
func keepsReplyWork(m SessionMessage, names []string, since time.Time) bool {
	return slices.Contains(names, m.Model) && !m.At.Before(since)
}

// startTokens is what a chat's start adds to each request to its engine, as
// Chimera counts: the note, the room line and the tools.
func startTokens(st *ChatStart) int {
	if st == nil || st.Note == "" && st.Tools == 0 {
		return 0
	}
	n := 0
	if note := st.told(); note != "" {
		n = estimateTokens(note) + roomLineTokens
	}
	if st.Tools > 0 {
		n += kitOf(st).tokens()
	}
	return n
}

// sessionView is a chat as the page gets it: the chat, and what Chimera's note and
// tools add to each of its requests, for the window line under the message box.
type sessionView struct {
	*Session
	Legacy      bool     `json:"legacy,omitempty"`       // from before notes: the old note, no tools, with any engine
	NoteFor     string   `json:"note_for,omitempty"`     // the engine its note was made for
	NoteFamily  string   `json:"note_family,omitempty"`  // that engine's model: its other versions go on with the note too (engine_ladder.go)
	NoteTokens  int      `json:"note_tokens,omitempty"`  // what that note and its tools add
	Tools       bool     `json:"tools,omitempty"`        // it offers that engine its tools
	ToolNames   []string `json:"tool_names,omitempty"`   // which: its own set (an older chat may have fewer than a new one)
	ToolSet     int      `json:"tool_set,omitempty"`     // that set's number (engine_tools.go)
	ToolTokens  int      `json:"tool_tokens,omitempty"`  // what its tools' definitions take of NoteTokens
	NotesTokens int      `json:"notes_tokens,omitempty"` // what its notes add to another engine's note
	Sees        bool     `json:"sees,omitempty"`         // its pictures go to that engine as pictures (ChatStart.Sees)
	RunTitle    string   `json:"run_title,omitempty"`    // a step's chat: the long run it's a step of (long_run.go)
	FreeIn      []string `json:"free_in,omitempty"`      // the open programs its model does anything in without asking now (programs_chat.go)
}

func (a *App) sessionView(s *Session) sessionView {
	v := sessionView{Session: s, FreeIn: a.freeIn(s)}
	if s.StepOf != "" {
		if run, err := a.sessions.Get(s.StepOf); err == nil {
			v.RunTitle = run.Title
		}
	}
	if s.Start == nil {
		v.Legacy = true
		return v
	}
	v.NoteFor, v.NoteTokens, v.Tools = s.Start.Engine, startTokens(s.Start), s.Start.Tools > 0
	if s.Start.Engine != "" && a.engines != nil {
		v.NoteFamily = a.engines.FamilyOf(s.Start.Engine)
	}
	if s.Start.Tools > 0 {
		kit := kitOf(s.Start)
		v.ToolNames, v.ToolSet, v.ToolTokens = kit.list(), s.Start.Tools, kit.tokens()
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
