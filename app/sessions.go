package main

// Chats live on your own computer, in the data folder. The hub and the
// devices that run your steps never keep them.

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type SessionMessage struct {
	Role      string    `json:"role"`
	By        string    `json:"by,omitempty"` // "chimera" for a message Chimera wrote (characters.go)
	Content   string    `json:"content"`
	Thinking  string    `json:"thinking,omitempty"`
	Model     string    `json:"model,omitempty"`
	Device    string    `json:"device,omitempty"`
	Owner     string    `json:"owner,omitempty"`
	Tokens    int       `json:"tokens,omitempty"`
	TokPerSec float64   `json:"tok_s,omitempty"`
	Credits   float64   `json:"credits,omitempty"`
	Free      bool      `json:"free,omitempty"`
	Local     bool      `json:"local,omitempty"`
	At        time.Time `json:"at"`
	Status    string    `json:"status,omitempty"` // "", pending, error, cancelled
	Error     string    `json:"error,omitempty"`
	GenID     string    `json:"gen_id,omitempty"`
	Note      string    `json:"note,omitempty"` // e.g. "nobody was lending, so it ran here"
	// Offline: this reply was written Offline (chatReq.Offline), so rating it sends nothing to the
	// network's hub (sendFeedback). Replies from before Dec 20 2026 don't say.
	Offline bool `json:"offline,omitempty"`
	// Hydra: why one computer wrote this reply although Hydra was on (hydra_way.go).
	Hydra string `json:"hydra,omitempty"`

	Rating     int         `json:"rating,omitempty"`
	RatingNote string      `json:"rating_note,omitempty"`
	RatingSent bool        `json:"rating_sent,omitempty"` // sent to the network's library
	Task       *TaskRecord `json:"task,omitempty"`        // a Hydra long task
	TaskID     string      `json:"task_id,omitempty"`

	Files  []SessionFile `json:"files,omitempty"`  // pictures sent with a message, or made by a plugin
	Makers []makerNow    `json:"makers,omitempty"` // the other computers that made things for its game (helper_now.go)
	Plugin string        `json:"plugin,omitempty"` // the plugin that made this reply (its rating goes there)
	Drawn  string        `json:"drawn,omitempty"`  // the words a Head that can only draw got for the picture above (picture_above.go)
	Again  bool          `json:"again,omitempty"`  // on your message: the one before it once more, for a model, since a Head had taken it (chatReq.ByModel)
	// Surface: on a reply that changed what a 3D model is made of (model_above.go), what it did, so it can be put back.
	Surface *SurfaceChange `json:"surface,omitempty"`
	StepID  string         `json:"step_id,omitempty"` // the network step that ran it (rated once, by its asker)

	// Files attached for an engine (attach.go): copied into AttachedIn (the chat's
	// folder then), and FilesNote is what the model is told about them, after your words.
	Attached   []AttachedFile `json:"attached,omitempty"`
	AttachedIn string         `json:"attached_in,omitempty"`
	FilesNote  string         `json:"files_note,omitempty"`
	NoPics     bool           `json:"no_pics,omitempty"`  // its pictures were switched off: no model is shown them, or told what they show
	FileCut    string         `json:"file_cut,omitempty"` // what of its text file had no room (giveWords), as every reply to it says it

	PromptTokens int     `json:"prompt_tokens,omitempty"`
	ThinkLevel   string  `json:"think_level,omitempty"` // the thinking asked of an engine
	ThinkSecs    float64 `json:"think_s,omitempty"`     // how long it thought before answering
	WaitSecs     float64 `json:"wait_s,omitempty"`      // how long until its first word
	Cut          bool    `json:"cut,omitempty"`         // it stopped at its output limit

	// An engine's reply that used its tools (engine_tools.go): the rounds of calls
	// before its answer (Content and Thinking are the answer's own). On your message,
	// the line on the room left it was first sent with, so later turns send it the
	// same and the server can keep what it read.
	Rounds   []ToolRound `json:"rounds,omitempty"`
	RoomLine string      `json:"room_line,omitempty"`

	// On a reply written in place of others (Write again, a message changed): what they had changed in files, which
	// can still be put back (leftToUndo, engine_tools_files.go). Its Undo shows under this one. On a reply that Chimera's
	// own end cut off: what the call at it then had changed (untold, files_undo.go).
	Undos []fileChange `json:"undos,omitempty"`

	// On your message, when your notes changed since the model was last told them
	// (chat_notes.go): the line it went with, sent the same on later turns, and the
	// notes as the model knew them after it.
	NotesLine  string     `json:"notes_line,omitempty"`
	NotesAfter *ChatNotes `json:"notes_after,omitempty"`

	// On your message, the skills Chimera picked for it (skills_pick.go: chats whose model
	// has no tools) or that you called with /names (skills_command.go): their names, and
	// the line with their notes and templates that went after your words, sent the same on
	// later turns; Style is the one of them that's a style. SkillsAfter is an engine chat's
	// list of skills as its model knew it after this message's line said they'd changed.
	SkillLine   string    `json:"skill_line,omitempty"`
	Skills      []string  `json:"skills,omitempty"`
	Style       string    `json:"style,omitempty"`
	SkillsAfter *[]string `json:"skills_after,omitempty"`

	// On your message, with the chat's Docs switch on (docs_chat.go): the passages found for
	// it, numbered, and the line they went in after your words, sent the same on later turns.
	// On a reply to one: the numbers it cited of them.
	DocsLine string   `json:"docs_line,omitempty"`
	DocHits  []DocHit `json:"doc_hits,omitempty"`
	// WebQueries are the searches made for it (web_chat.go): their results are among DocHits,
	// collection "web", and their line is in DocsLine.
	WebQueries []string `json:"web_queries,omitempty"`
	// WebNone: a small model said it needs nothing from the web, and isn't asked again when it's written again.
	WebNone bool `json:"web_none,omitempty"`
	// TimeLine is the date and time it was sent, on this computer (timeLine), sent after its words
	// in chats that have a start, kept so later turns send it the same.
	TimeLine string `json:"time_line,omitempty"`
	// NetLine: on your message to an engine that can hand out jobs, what it was told of your computers then
	// (network_line.go), sent after the time line on every later turn as it first went.
	NetLine string `json:"net_line,omitempty"`
	// GameLine: on your message in a chat with a pixel game of Hydra's, to a model that can't open its files, what was in the
	// game then (hydra_game_told.go), sent the same on later turns.
	GameLine string `json:"game_line,omitempty"`
	Cites    []int  `json:"cites,omitempty"`
	// The visual memory (vmc_chat.go), only in a chat that has it on: VMCLine is its brief, sent after
	// the time line on every later turn as it first went; VMCPictures are the brief's pictures, kept
	// with the chat like a message's own; VMCRound is the round a reply's work became.
	VMCLine     string        `json:"vmc_line,omitempty"`
	VMCPictures []SentPicture `json:"vmc_pictures,omitempty"`
	VMCRound    int           `json:"vmc_round,omitempty"`
	// JobsReply: on a reply that had the chat's jobs on the other computers to hand out and collect
	// (engine_tools_jobs.go), its id (GenID's, which goes once it's saved): written again, or cut off by
	// a changed message, it takes the jobs it handed over with it, and the answers it had are unread.
	JobsReply string `json:"jobs_reply,omitempty"`
	// JobsLine: on your message to an engine, what it was told of the jobs its earlier replies had
	// handed to the other computers, which went on after them (engine_tools_jobs.go' carriedLine),
	// sent after the visual memory's brief on every later turn as it first went.
	JobsLine string `json:"jobs_line,omitempty"`

	// On a reply to a message that went with a skill: how the play of the page it wrote
	// went (page_play.go).
	PageCheck *PageCheck `json:"page_check,omitempty"`
	Twins     *TwinWork  `json:"twins,omitempty"` // what Romulus and Remus did with it (twins.go)

	// An orchestrator's reply (orchestra_chat.go): the pieces that were made for it first, with the files they left. On
	// the message it answers: what came back of them and the prompt it was built from, sent after everything else on every
	// later turn of a model with tools. Or what other computers looked up for its page, and what it was told of that
	// (hydra_facts_reply.go).
	Orchestra *OrchWork `json:"orchestra,omitempty"`
	OrchLine  string    `json:"orch_line,omitempty"`

	// On a reply that asked for pictures with ![what it shows](picture) (web_pictures.go): what
	// Chimera found for each, the copies kept with the chat.
	Pictures []ReplyPicture `json:"pictures,omitempty"`

	// On a reply whose code you changed by hand (code_edit.go): what the model wrote,
	// to put back. Content is your version, which is what later turns send.
	AsWritten string `json:"as_written,omitempty"`

	// The drawing the person made of the plan in this reply (plan_board.go).
	Drawing *PlanDrawing `json:"drawing,omitempty"`

	// Edits to the page instead of the whole page again (page_edit.go). On your message that
	// asked for a change to the page (Ask it to fix that, Change it): the line it went with,
	// asking for edits, or for the whole page when edits weren't used, sent the same on
	// later turns. On a reply whose edits went into the page: Edits is the reply as the model
	// wrote it, which later turns send (Content is its words with the whole page, which you
	// see); EditsFailed is edits that didn't fit, before the whole page was asked for.
	EditLine    string `json:"edit_line,omitempty"`
	Edits       string `json:"edits,omitempty"`
	EditsFailed string `json:"edits_failed,omitempty"`
	// LeftOut: about how many tokens of earlier thinking, tool results and file contents an
	// engine's reply was sent without, to make room (engine_compact.go); the chat keeps them all.
	LeftOut int `json:"left_out,omitempty"`
	// Compacted: the chat's middle was summed up for this reply (engine_ladder.go).
	Compacted bool `json:"compacted,omitempty"`
	// LongRun: a piece of work in many steps over several computers, each a chat of its own (long_run.go).
	LongRun *LongRun `json:"long_run,omitempty"`
	// Pages: pages in the chat's folder that show under it, though no tool of its own wrote them: what a run made (long_run_made.go).
	Pages []string `json:"pages,omitempty"`
}

// SessionFile is a file kept with a chat (in sessions/files/<chat>/<id>).
type SessionFile struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	MIME   string `json:"mime"`
	Bytes  int    `json:"bytes"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	// Path: where a model made for the chat's game was saved in its folder (assets.go), which an edit by
	// hand writes too (edit3d.go). Was: the file it was before you edited it by hand, its first version.
	Path string `json:"path,omitempty"`
	Was  string `json:"was,omitempty"`
	By   string `json:"by,omitempty"` // the app of the person's that made it (apps_run.go)
	// Tool: a model wrote or made it with its tools, and it's a copy of the file itself (engine_tools_made.go).
	Tool bool `json:"tool,omitempty"`
	// Note: what Chimera found on looking over a 3D model, shown under it (assets_rig.go, assets_stands.go).
	Note string `json:"note,omitempty"`
	// Layer: what it is in the chat's painting in layers (assets_layers_chat.go).
	Layer *keptLayer `json:"layer,omitempty"`
}

type Session struct {
	ID       string           `json:"id"`
	Title    string           `json:"title"`
	Named    bool             `json:"named,omitempty"`  // the title was given by hand: keep it
	Group    string           `json:"group,omitempty"`  // the sidebar group it's in
	Folder   string           `json:"folder,omitempty"` // where its pages load their pictures and files from
	Created  time.Time        `json:"created"`
	Updated  time.Time        `json:"updated"`
	Messages []SessionMessage `json:"messages"`
	// What the chat began with and keeps (chat_notes.go); nil for chats from before that.
	Start *ChatStart `json:"start,omitempty"`
	// NoNotes: you switched your notes off for this chat. It starts without them, or
	// (switched off later) keeps what it started with and is told of no change since.
	NoNotes bool `json:"no_notes,omitempty"`
	// Compact: its middle goes to the model as a summary (compact.go); nil sends it all.
	Compact *Compaction `json:"compact,omitempty"`
	// VMC: the chat's visual memory (vmc_chat_types.go); nil, as for every chat before it, is off.
	VMC *ChatVMC `json:"vmc,omitempty"`
	// Docs: the collections of your documents it answers from (docs_chat.go); none, off.
	Docs []string `json:"docs,omitempty"`
	// NoWeb: this chat's messages go without the web. Otherwise a small model picks those that
	// need it, and Chimera searches for them before the reply (web_chat.go): on by default since
	// Dec 2, so a chat that had "web" (on) from before is on as it was, and one without it is now.
	NoWeb bool `json:"no_web,omitempty"`
	// CompactEvery: Auto compact is on for this chat (the switch under Session → Context): once this many
	// of the person's messages have been answered since it began or was last compacted, the next one has
	// it compacted first (sinceCompacted, compact.go). 0: off. The user's ask, Dec 22 2026; until then
	// "auto_compact" had it done before every reply.
	CompactEvery int `json:"compact_every,omitempty"`
	// ToolsOn: "Let it use this computer" is on for this chat (Session → Connectors): a model in this computer's
	// Ollama that can has tools in it (ollama_tools_chat.go).
	ToolsOn bool `json:"tools_on,omitempty"`
	// WorkIn: the open programs this chat's model may work in, by their ids: "Work in Blender" under Session → Connectors
	// (programs_chat.go). None, unless the person says so for this chat.
	WorkIn []string `json:"work_in,omitempty"`
	// OwnScene: what the Blender of the chat's own keeps in the chat's folder (programs_own.go).
	OwnScene *OwnScene `json:"own_scene,omitempty"`
	// Allowed is what the person said its model may do past its folder without being asked again (permit.go).
	Allowed []Grant `json:"allowed,omitempty"`
	// StepOf: this chat is a step of a long run, the chat with this id, which shows it: the list leaves it out (long_run.go).
	StepOf string `json:"step_of,omitempty"`
	// OwnFolder: its folder is the one Chimera made for its replies, and the person hasn't picked another since (itsOwnFolder in hydra_facts.go).
	OwnFolder bool `json:"own_folder,omitempty"`
}

type SessionSummary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Count   int       `json:"count"`
	Group   string    `json:"group,omitempty"`
	Folder  string    `json:"folder,omitempty"`
	Model   string    `json:"model,omitempty"`    // the last reply's model
	Pending bool      `json:"pending,omitempty"`  // its last reply is still being written (or was cut off by a restart)
	Snippet string    `json:"snippet,omitempty"`  // for a search: the text around the first match
	NoNotes bool      `json:"no_notes,omitempty"` // your notes are switched off for it (chat_notes.go)
	StepOf  string    `json:"step_of,omitempty"`  // the long run it's a step of (long_run.go)
	Run     bool      `json:"run,omitempty"`      // or it's a run itself
	Steps   int       `json:"steps,omitempty"`    // with so many steps so far
	Hydra   bool      `json:"hydra,omitempty"`    // Chimera led it, for a message of yours (hydra_lead.go)
}

// ChatGroup is a group of chats in the sidebar.
type ChatGroup struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Collapsed bool   `json:"collapsed,omitempty"`
	Notes     string `json:"notes,omitempty"` // what its new chats start with (chat_notes.go)
}

type SessionStore struct {
	dir string
	mu  sync.Mutex
	// What List last read of each chat file, so it only rereads the ones that changed.
	cache map[string]cachedSummary
	revs  *revs      // counts each change for the open windows (revs.go)
	watch *chatWatch // and finds those made from outside Chimera
	// The folders given to chats since the start (NewFolder), in lower case.
	giving sync.Mutex
	given  map[string]bool
}

type cachedSummary struct {
	mod     time.Time
	size    int64
	sum     SessionSummary
	spoiled bool // the file can't be read as a chat: said in the log once, and left as it is
}

func NewSessionStore(dataDir string) *SessionStore {
	d := filepath.Join(dataDir, "sessions")
	_ = os.MkdirAll(d, 0o755)
	return &SessionStore{dir: d, cache: map[string]cachedSummary{}}
}

func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}

func (s *SessionStore) path(id string) string { return filepath.Join(s.dir, id+".json") }

func (s *SessionStore) Get(id string) (*Session, error) {
	if !validID(id) {
		return nil, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *SessionStore) Save(sess *Session) error { return s.SaveAt(sess, time.Now()) }

// SaveAt is Save for a chat whose place in the list is that of an earlier time.
func (s *SessionStore) SaveAt(sess *Session, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess.Updated = at
	b, err := marshalChat(sess)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(s.path(sess.ID), b); err != nil {
		return err
	}
	s.wroteLocked(sess.ID+".json", false)
	return nil
}

// refusedWords is why something asked of a chat wasn't done. When the chat couldn't be written (a full disk) that's Go's
// own error, which names a call and a path: said in words here.
func refusedWords(err error) string {
	if notWritten(err) {
		return "This chat couldn't be saved: " + osWords(err) + "."
	}
	return err.Error()
}

// notWritten is whether a chat's change was turned away by the disk, not by Chimera.
func notWritten(err error) bool {
	var pe *fs.PathError
	var le *os.LinkError
	return errors.As(err, &pe) || errors.As(err, &le)
}

// marshalChat is a chat's file: indented, with <, > and & written as they are. A tool
// call's arguments are kept as raw JSON, and Go's usual escaping wrote those three
// as six-character escapes (backslash, u, 003c and the like), so later turns sent
// the call back changed and the engine's server read the chat again from there.
func marshalChat(sess *Session) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sess); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// Update loads, changes and saves a session atomically.
func (s *SessionStore) Update(id string, fn func(*Session)) (*Session, error) {
	return s.update(id, fn, true, false)
}

// UpdateQuietly is Update for what a reply or a long task has so far, saved every so often as it's
// written: the windows don't hear of it (revs.go), since they have it from the reply itself.
func (s *SessionStore) UpdateQuietly(id string, fn func(*Session)) (*Session, error) {
	return s.update(id, fn, true, true)
}

// Edit is Update without moving the chat to the top of the list (renaming, moving it to a group).
func (s *SessionStore) Edit(id string, fn func(*Session)) (*Session, error) {
	return s.update(id, fn, false, false)
}

func (s *SessionStore) update(id string, fn func(*Session), touch, quiet bool) (*Session, error) {
	if !validID(id) {
		return nil, os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.path(id))
	if err != nil {
		return nil, err
	}
	var sess Session
	if err := json.Unmarshal(b, &sess); err != nil {
		return nil, err
	}
	fn(&sess)
	if touch {
		sess.Updated = time.Now()
	}
	out, err := marshalChat(&sess)
	if err != nil {
		return nil, err
	}
	if err := writeFileAtomic(s.path(id), out); err != nil {
		return nil, err
	}
	s.wroteLocked(id+".json", quiet)
	return &sess, nil
}

func (s *SessionStore) New() *Session {
	now := time.Now()
	return &Session{ID: randomID(6), Title: "New chat", Created: now, Updated: now, Messages: []SessionMessage{}}
}

func (s *SessionStore) Delete(id string) error {
	if !validID(id) {
		return os.ErrNotExist
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := os.Remove(s.path(id))
	if err == nil || errors.Is(err, os.ErrNotExist) { // a chat that has to stay keeps its pictures
		_ = os.RemoveAll(filepath.Join(s.dir, "files", id))
	}
	if err == nil {
		s.wroteLocked(id+".json", false)
	}
	return err
}

// SaveFile keeps a file with a chat and describes it.
func (s *SessionStore) SaveFile(sessionID, name, mime string, data []byte) (SessionFile, error) {
	if !validID(sessionID) {
		return SessionFile{}, os.ErrNotExist
	}
	dir := filepath.Join(s.dir, "files", sessionID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return SessionFile{}, err
	}
	f := SessionFile{ID: randomID(8), Name: cleanFileName(name), MIME: mime, Bytes: len(data)}
	f.Width, f.Height = imageSize(data)
	f.Note = rigTrouble(data) // nothing for whatever has no skeleton
	if err := writeFileAtomic(filepath.Join(dir, f.ID), data); err != nil {
		return SessionFile{}, err
	}
	return f, nil
}

// FilePath is where a chat's file lives, or "" for a bad id.
func (s *SessionStore) FilePath(sessionID, fileID string) string {
	if !validID(sessionID) || !validID(fileID) {
		return ""
	}
	return filepath.Join(s.dir, "files", sessionID, fileID)
}

func cleanFileName(name string) string {
	name = filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '/' || r == ':' {
			return '_'
		}
		return r
	}, name)
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	if r := []rune(name); len(r) > 100 {
		name = string(r[:100])
	}
	return name
}

func summaryOf(sess *Session) SessionSummary {
	sum := SessionSummary{ID: sess.ID, Title: sess.Title, Created: sess.Created, Updated: sess.Updated,
		Count: len(sess.Messages), Group: sess.Group, Folder: sess.Folder, NoNotes: sess.NoNotes, StepOf: sess.StepOf}
	if r := longRunOf(sess); r != nil {
		sum.Run, sum.Steps, sum.Hydra = true, len(r.Steps), r.Hydra
	}
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if m := sess.Messages[i]; m.Role == "assistant" {
			sum.Model = m.Model
			if i == len(sess.Messages)-1 && m.Status == "pending" {
				sum.Pending = true
			}
			break
		}
	}
	return sum
}

// isChatFile says whether a name in the folder is a chat (not groups.json).
func isChatFile(name string) bool {
	return name != "groups.json" && strings.HasSuffix(name, ".json") && validID(strings.TrimSuffix(name, ".json"))
}

// List is the chats, newest first, without the steps of long runs: the run's chat shows those (long_run.go).
func (s *SessionStore) List() []SessionSummary {
	return slices.DeleteFunc(s.ListAll(), func(c SessionSummary) bool { return c.StepOf != "" })
}

// ListAll is every chat there is, newest first.
func (s *SessionStore) ListAll() []SessionSummary {
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, _ := os.ReadDir(s.dir)
	out := []SessionSummary{}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !isChatFile(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		name := e.Name()
		seen[name] = true
		if c, ok := s.cache[name]; ok && c.mod.Equal(info.ModTime()) && c.size == info.Size() {
			if !c.spoiled {
				out = append(out, c.sum)
			}
			continue
		}
		b, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			continue
		}
		var sess Session
		if err := json.Unmarshal(b, &sess); err != nil {
			log.Printf("sessions/%s can't be read, so its chat isn't in the list; the file is left as it is: %v", name, err)
			s.cache[name] = cachedSummary{mod: info.ModTime(), size: info.Size(), spoiled: true}
			continue
		}
		sum := summaryOf(&sess)
		s.cache[name] = cachedSummary{mod: info.ModTime(), size: info.Size(), sum: sum}
		out = append(out, sum)
	}
	for name := range s.cache {
		if !seen[name] {
			delete(s.cache, name)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

// Search finds the chats whose title or messages hold q (any case), newest first. A long run is found by what its steps
// hold: it's in the list, and they aren't. Nor is a step that's a run itself, as what's looked up for a reply is (hydra_facts.go): its steps are
// found in the chat above it.
func (s *SessionStore) Search(q string) []SessionSummary {
	q = strings.ToLower(strings.TrimSpace(q))
	out := []SessionSummary{}
	if q == "" {
		return out
	}
	s.mu.Lock()
	entries, _ := os.ReadDir(s.dir)
	s.mu.Unlock()
	inStep := map[string]string{} // what was found in a run's steps, by the run
	stepOf := map[string]string{} // and which step is whose
	for _, e := range entries {
		if e.IsDir() || !isChatFile(e.Name()) {
			continue
		}
		sess, err := s.Get(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			continue
		}
		if sess.StepOf != "" {
			stepOf[sess.ID] = sess.StepOf
		}
		snippet, hit := "", strings.Contains(strings.ToLower(sess.Title), q)
		for _, m := range sess.Messages {
			if snippet != "" {
				break
			}
			low := strings.ToLower(m.Content)
			if i := strings.Index(low, q); i >= 0 {
				from := beforeLower(m.Content, i)
				hit, snippet = true, snippetAround(m.Content, from, beforeLower(m.Content, i+len(q))-from)
			}
		}
		if !hit {
			continue
		}
		if sess.StepOf != "" {
			if _, ok := inStep[sess.StepOf]; !ok {
				inStep[sess.StepOf] = "In its step “" + shortLine(sess.Title, 60) + "”: " + firstOf(snippet, sess.Title)
			}
			continue
		}
		sum := summaryOf(sess)
		sum.Snippet = snippet
		out = append(out, sum)
	}
	for _, id := range slices.SortedFunc(maps.Keys(inStep), func(a, b string) int { return cmp.Or(cmp.Compare(stepOf[a], stepOf[b]), cmp.Compare(a, b)) }) { // what's nearest to that one first
		said := inStep[id]
		for range 4 { // up to the chat that's in the list
			if up := stepOf[id]; up != "" {
				id = up
			}
		}
		if i := slices.IndexFunc(out, func(c SessionSummary) bool { return c.ID == id }); i >= 0 {
			out[i].Snippet = firstOf(out[i].Snippet, said)
		} else if run, err := s.Get(id); err == nil {
			sum := summaryOf(run)
			sum.Snippet = said
			out = append(out, sum)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

// beforeLower is where byte at of strings.ToLower(text) stands in text itself: a few letters (İ, Ⱥ,
// the Kelvin sign) take more bytes or fewer in lower case.
func beforeLower(text string, at int) int {
	n := 0
	for i, r := range text {
		if n >= at {
			return i
		}
		n += utf8.RuneLen(unicode.ToLower(r))
	}
	return len(text)
}

// snippetAround is a short piece of text around a match at byte i (of n bytes).
func snippetAround(text string, i, n int) string {
	from, to := i-50, i+n+70
	if from < 0 {
		from = 0
	}
	if to > len(text) {
		to = len(text)
	}
	for from > 0 && !utf8RuneStart(text[from]) {
		from--
	}
	for to < len(text) && !utf8RuneStart(text[to]) {
		to++
	}
	out := strings.Join(strings.Fields(text[from:to]), " ")
	if from > 0 {
		out = "…" + out
	}
	if to < len(text) {
		out += "…"
	}
	return out
}

func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// cleanChatFolder checks a folder for a chat's pages: an existing folder, given by its full path.
func cleanChatFolder(p string) (string, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return "", errors.New("no folder")
	}
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(h, p[2:])
		}
	}
	if !filepath.IsAbs(p) {
		return "", errors.New("give the folder's full path")
	}
	p = filepath.Clean(p)
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() {
		return "", errors.New("there's no folder at " + p)
	}
	return p, nil
}

// ---------- groups (sessions/groups.json) ----------

func (s *SessionStore) groupsPath() string { return filepath.Join(s.dir, "groups.json") }

func (s *SessionStore) groupsLocked() []ChatGroup {
	var gs []ChatGroup
	readKept(s.groupsPath(), &gs)
	if gs == nil {
		gs = []ChatGroup{}
	}
	return gs
}

func (s *SessionStore) saveGroupsLocked(gs []ChatGroup) error {
	b, _ := json.MarshalIndent(gs, "", "  ")
	err := writeFileAtomic(s.groupsPath(), b)
	if err == nil {
		s.wroteLocked("groups.json", false)
	}
	return err
}

func (s *SessionStore) Groups() []ChatGroup {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.groupsLocked()
}

func (s *SessionStore) HasGroup(id string) bool {
	for _, g := range s.Groups() {
		if g.ID == id {
			return true
		}
	}
	return false
}

func cleanGroupName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	return name
}

func (s *SessionStore) AddGroup(name string) (ChatGroup, error) {
	name = cleanGroupName(name)
	if name == "" {
		return ChatGroup{}, errors.New("give the group a name")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	gs := s.groupsLocked()
	g := ChatGroup{ID: randomID(5), Name: name}
	gs = append(gs, g)
	return g, s.saveGroupsLocked(gs)
}

// UpdateGroup renames, folds or moves a group (to position at, when it's 0 or more).
func (s *SessionStore) UpdateGroup(id string, name *string, collapsed *bool, at *int) (ChatGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	gs := s.groupsLocked()
	for i := range gs {
		if gs[i].ID != id {
			continue
		}
		if name != nil {
			n := cleanGroupName(*name)
			if n == "" {
				return ChatGroup{}, errors.New("give the group a name")
			}
			gs[i].Name = n
		}
		if collapsed != nil {
			gs[i].Collapsed = *collapsed
		}
		g := gs[i]
		if at != nil && *at >= 0 {
			gs = append(gs[:i], gs[i+1:]...)
			k := *at
			if k > len(gs) {
				k = len(gs)
			}
			gs = append(gs[:k], append([]ChatGroup{g}, gs[k:]...)...)
		}
		return g, s.saveGroupsLocked(gs)
	}
	return ChatGroup{}, os.ErrNotExist
}

// SetGroupNotes keeps what the group's new chats start with (chat_notes.go), up to
// groupNotesMax characters, without the characters a reader can't see.
func (s *SessionStore) SetGroupNotes(id, notes string) (ChatGroup, error) {
	notes = cleanNoteText(notes, false)
	if n := utf8.RuneCountInString(notes); n > groupNotesMax {
		return ChatGroup{}, fmt.Errorf("A group's notes hold up to %s characters (these have %s): shorten them, or put the details in a notes file in the chat's folder.", fmtNum(groupNotesMax), fmtNum(n))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	gs := s.groupsLocked()
	for i := range gs {
		if gs[i].ID == id {
			gs[i].Notes = notes
			return gs[i], s.saveGroupsLocked(gs)
		}
	}
	return ChatGroup{}, os.ErrNotExist
}

// DeleteGroup removes a group; its chats stay, out of any group.
func (s *SessionStore) DeleteGroup(id string) error {
	s.mu.Lock()
	gs := s.groupsLocked()
	kept := gs[:0]
	found := false
	for _, g := range gs {
		if g.ID == id {
			found = true
			continue
		}
		kept = append(kept, g)
	}
	if !found {
		s.mu.Unlock()
		return os.ErrNotExist
	}
	err := s.saveGroupsLocked(kept)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for _, sum := range s.List() {
		if sum.Group == id {
			_, _ = s.Edit(sum.ID, func(x *Session) { x.Group = "" })
		}
	}
	return nil
}

func titleFrom(text string) string {
	t := strings.Join(strings.Fields(text), " ")
	if r := []rune(t); len(r) > 48 {
		t = string(r[:48]) + "…"
	}
	if t == "" {
		t = "New chat"
	}
	return t
}
