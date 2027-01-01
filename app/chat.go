package main

// Generations: one reply being written for one of your chats. A generation
// keeps going even if you close the window, and saves into the chat when done.

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

type genEvent struct {
	Type         string  `json:"type"` // started, note, queued, assigned, delta, replay, requeued, done, error, cancelled, folder (the chat got one: Reason), too (a long task's own computer does a piece too, or no longer: Local; hydra_here.go)
	GenID        string  `json:"gen_id,omitempty"`
	SessionID    string  `json:"session_id,omitempty"`
	Content      string  `json:"content,omitempty"`
	Thinking     string  `json:"thinking,omitempty"`
	Device       string  `json:"device,omitempty"`
	DeviceName   string  `json:"device_name,omitempty"`
	Owner        string  `json:"owner,omitempty"`
	Model        string  `json:"model,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	Error        string  `json:"error,omitempty"`
	Tokens       int     `json:"tokens,omitempty"`
	PromptTokens int     `json:"prompt_tokens,omitempty"`
	TokPerSec    float64 `json:"tok_s,omitempty"`
	Credits      float64 `json:"credits,omitempty"`
	Free         bool    `json:"free,omitempty"`
	Local        bool    `json:"local,omitempty"`
	DoneReason   string  `json:"done_reason,omitempty"` // "length": the model stopped at its output limit
	Circles      bool    `json:"circles,omitempty"`     // or Chimera stopped it, since it went round in circles (job_circles.go)
	ThinkSecs    float64 `json:"think_s,omitempty"`     // how long it thought before answering
	ThinkAt      string  `json:"think_at,omitempty"`    // when it started thinking (on a replay, for a window that opens the chat later)
	WaitSecs     float64 `json:"wait_s,omitempty"`      // how long until its first word (reading the prompt)
	// Plugin replies: which plugin, how far along it is, and the files it made.
	Plugin   string       `json:"plugin,omitempty"`
	Fraction float64      `json:"fraction,omitempty"`
	File     *SessionFile `json:"file,omitempty"`
	// An engine's tool round, finished ("round": what was written so far goes with it),
	// or all of them so far (on a replay, "rounds").
	Round  *ToolRound  `json:"round,omitempty"`
	Rounds []ToolRound `json:"rounds,omitempty"`
	// How the play of a page it wrote from a skill went (page_play.go).
	PageCheck *PageCheck `json:"page_check,omitempty"`
	// The pictures the reply asked for, and what's been found for each so far (web_pictures.go).
	Pictures []ReplyPicture `json:"pictures,omitempty"`
	// What Romulus and Remus have done with it so far ("twins"; twins.go).
	Twins *TwinWork `json:"twins,omitempty"`
	// How the pieces an orchestrator had made for it stand ("orchestra"; orchestra_chat.go).
	Orchestra *OrchWork `json:"orchestra,omitempty"`
	// The reply Chimera started next, after making characters this one asked for (characters.go).
	Next string `json:"next,omitempty"`
	// On a replay of a reply whose edits went into the page: the reply as the model wrote it;
	// or, when they didn't fit and the whole page is being asked for, those edits (page_edit.go).
	Edits       string `json:"edits,omitempty"`
	EditsFailed string `json:"edits_failed,omitempty"`
	// An engine's reply made room (engine_ladder.go): LeftOut, the tokens of earlier thinking and
	// tool results it was sent without; Compacted, the chat's middle was summed up for it, so the
	// page draws the chat again with its summary marked.
	LeftOut   int  `json:"left_out,omitempty"`
	Compacted bool `json:"compacted,omitempty"`
	// Phase marks a status that's about making room: "compacting" while the chat's middle is summed
	// up, "growing" while the window grows or the chat moves up its model's ladder and the server
	// reads it again; the page shows those apart from thinking and reading. A "compacted" event
	// carries the summary as soon as it's kept (Compaction), so the page marks it at once.
	Phase string `json:"phase,omitempty"`
	// CanAnswer, with the status of a model that thinks: Answer now would end that (think_enough.go).
	CanAnswer bool `json:"can_answer,omitempty"`
	// Beside, with a "delta": how many replies its engine writes at once now, this one among them, when it's more than one
	// (engine_places.go): how fast it's written then says nothing of how fast its computer is.
	Beside     int         `json:"beside,omitempty"`
	Compaction *Compaction `json:"compaction,omitempty"`
	// What the helpers do right now, for their small screens in the page's Helpers panel (helper_now.go):
	// Doing, with a "jobs" event, by job, and Began, when each at work began (in milliseconds since 1970, for its clock
	// there); Makers, the other computers making things for a game ("makers");
	// Asking, a question one is answering, or that's answered now ("asking").
	Doing  map[string]string `json:"doing,omitempty"`
	Began  map[string]int64  `json:"began,omitempty"`
	Makers []makerNow        `json:"makers,omitempty"`
	Asking *askNow           `json:"asking,omitempty"`
	// A question for the person ("ask"; none: it's answered, or over) from a tool that reaches past the
	// chat's folder (permit.go).
	Ask *Ask `json:"ask,omitempty"`
	// Hydra, with "done": the reply has become a run of all your computers, which its chat has now (hydra_lead.go).
	// HydraWhy: or one computer wrote it, and why, with the switch on (SessionMessage.Hydra).
	Hydra    bool   `json:"hydra,omitempty"`
	HydraWhy string `json:"hydra_why,omitempty"`
	// Undos are what the reply it's written in place of had changed in files ("started"; SessionMessage.Undos).
	Undos []fileChange `json:"undos,omitempty"`

	raw *StepFile // a file as it came from the hub, before it's saved with the chat
	// broke: a reply that had gone on by itself ended here in an error, and is done all the same (ollama_goes_on.go): what it was
	// writing isn't whole.
	broke bool
}

type generation struct {
	id, sessionID string
	run           string         // the long run its chat is a step of (long_run.go)
	onStep        func(genEvent) // tells it which computer has the step
	led           bool           // by whoever leads the run, and not something you write on there

	mu        sync.Mutex
	content   strings.Builder
	thinking  strings.Builder
	meta      genEvent // last "assigned"
	elsewhere bool     // pinned to another computer: it loads no model here (anyLocal)
	note      string
	status    string // running, done, error, cancelled
	final     *genEvent
	subs      map[chan genEvent]struct{}
	stepID    string
	stepOver  bool // its step on the network has ended: Stop stops what follows here (its pictures, a page's play)
	cancelFn  func()
	cancelled bool

	plugin     string // the plugin making this reply, if any
	pluginName string
	gates      *time.Duration // how long its message may still wait to hear whether a Head should take it (gateTime)
	statusMsg  string         // what the plugin is doing now
	statusPh   string         // and whether that's making room (genEvent.Phase)
	statusCan  bool           // or thinking that Answer now would end (genEvent.CanAnswer)
	fraction   float64
	files      []SessionFile  // what it made
	thinkAt    time.Time      // its first thinking
	thought    float64        // and for how many seconds, once its answer has begun
	thinks     *thinkWatch    // what ends its thinking (think_enough.go); nil: nothing does
	rounds     []ToolRound    // an engine's tool rounds before what it's writing now
	roomLine   string         // the line on the room left its message went with (engines with tools)
	webNone    bool           // a small model said its message needs nothing from the web (web_chat.go)
	skills     *skillJob      // skills its message's words point at, to pick from first (skills_pick.go)
	skillNames []string       // the skills its message went with, else its chat's (chatSkills, page_play.go)
	pageCheck  *PageCheck     // how the play of its page went (page_play.go)
	pictures   []ReplyPicture // the pictures it asked for, as found so far (web_pictures.go)
	twins      *TwinWork      // what Romulus and Remus have done with it so far (twins.go)
	orch       *orchReply     // the orchestrator's run it's written after (orchestra_chat.go)
	orchestra  *OrchWork      // and how that stands
	facts      *hydraFacts    // what the other computers look up for its page meanwhile (hydra_facts_reply.go)
	minRoom    int            // room this reply needs for a page it rewrites (characters.go)
	assetsMsg  string         // how the assets an engine asked for are going (engine_tools_assets.go)
	assetsFrac float64
	helpers    struct { // what its helpers do now (helper_now.go), for a window that opens the chat meanwhile
		jobs   genEvent
		asking []genEvent // the questions of the step that's going on, each by its number (askNow.ID)
		makers []makerNow
	}
	pics       *attachPrep    // pictures attached for an Ollama model, readied as the reply starts (ollama_pictures.go)
	tools      *toolJob       // it goes to a model in Ollama with its tools (ollama_tools_chat.go)
	drawn      string         // the words a Head that can only draw got for the picture above (picture_above.go)
	surface    *SurfaceChange // what the reply did to a 3D model's surface (model_above.go)
	edit       *pageEditJob   // its message asked for edits to the page (page_edit.go)
	editAnyway *pageEditJob   // or it didn't, in a chat that shows the model edits: edits it sends all the same go in
	pageAfter  int            // tokens of the page sent after its message, which it may write again
	kept       bool           // finished, and in its chat (saveResult)
	unsaved    error          // finished, but why its chat couldn't be written: tried again until it can (saveResult)
	jobs       bool           // its chat's jobs on the other computers were its to hand out and collect (engine_tools_jobs.go)
	waits      bool           // its model has nothing to do until something it asked for is made (engine_tools_reach.go)
	undos      []fileChange   // SessionMessage.Undos
	hydra      string         // why one computer writes it, with Hydra on (hydra_way.go)
	tried      *triedFiles    // and the page it leaves in the chat's folder, as it's tried out (hydra_tried.go)
	part       bool           // it only shows a part of a pile, which is handed out like a long task's (hydra_alike.go)
	// The question it has open for the person (permit.go): one at a time, and none any more once one of its
	// questions went unanswered.
	ask     *openAsk
	askTurn chan struct{}
	nobody  bool
}

type GenManager struct {
	app  *App
	mu   sync.Mutex
	gens map[string]*generation
	// Each chat's jobs on the other computers, by chat (engine_tools_jobs.go): they go on
	// between its replies.
	jobsMu   sync.Mutex
	chatJobs map[string]*engineJobs
	starts   sync.Map // the chats a message is being started in (one_start.go)
}

func NewGenManager(app *App) *GenManager {
	return &GenManager{app: app, gens: map[string]*generation{}, chatJobs: map[string]*engineJobs{}}
}

func (g *GenManager) Get(id string) *generation {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.gens[id]
}

type chatReq struct {
	SessionID string `json:"session_id"`
	Message   string `json:"message"`
	Model     string `json:"model"`
	Target    string `json:"target"`
	Private   bool   `json:"private"`
	// Here runs Model in this computer's own Ollama, not through the network, even in one
	// (the model picker's "this computer" models, Nov 27).
	Here bool `json:"here,omitempty"`
	// Offline (Session → Model): this computer only, its models and Heads, nothing through
	// the network. Best available means the best model here. The reply keeps that it was
	// (SessionMessage.Offline), so its rating stays here as well.
	Offline bool        `json:"offline,omitempty"`
	Images  []chatImage `json:"images,omitempty"` // a picture for a plugin to work on
	// Files for an engine, uploaded first (POST /api/uploads): they're copied into the
	// chat's folder and the model is told what each one is (attach.go).
	Attachments []chatAttachment `json:"attachments,omitempty"`
	// For those files, both on unless set false: turntables of the 3D models, and a
	// line on what each picture shows (attach_prep.go), or, in a chat whose engine sees,
	// the pictures themselves ("Show pictures" on the page: the same switch).
	Turntables *bool  `json:"turntables,omitempty"`
	Describe   *bool  `json:"describe,omitempty"`
	WebGLB     *bool  `json:"web_glb,omitempty"`  // and a GLB of each OBJ, FBX, STL or PLY for web pages
	Thinking   string `json:"thinking,omitempty"` // an engine's thinking level (off, low, medium, high, max), or an Ollama model's (off, on; gpt-oss low, medium, high)
	// Detail is how much a model may have Chimera make for this message (assets.go). Nobody has to say: it goes by the
	// computers that are here. A script may send off, low, medium, high or max.
	Detail string `json:"detail,omitempty"`
	// Regenerate writes the chat's last reply again (Message is ignored); EditAt
	// replaces the message at that index, and everything after it, with Message.
	Regenerate bool `json:"regenerate,omitempty"`
	EditAt     *int `json:"edit_at,omitempty"`
	// ByModel: the chat's last message, at that index, went to a tool (a Head), and is to be done by a model instead: it's
	// sent once more, with its files, and no Head is asked. What the tool made stays in the chat (SessionMessage.Again).
	ByModel *int `json:"by_model,omitempty"`
	// For a new chat: the group it goes in, the folder its pages load files from, and
	// no_notes to start it without your notes (chat_notes.go).
	Group   string   `json:"group,omitempty"`
	Folder  string   `json:"folder,omitempty"`
	NoNotes bool     `json:"no_notes,omitempty"`
	Docs    []string `json:"docs,omitempty"`   // and the collections it answers from (docs_chat.go)
	NoWeb   bool     `json:"no_web,omitempty"` // and no_web to keep its messages off the web (web_chat.go)
	// CompactEvery: and Auto compact, on from its start (Session.CompactEvery).
	CompactEvery int `json:"compact_every,omitempty"`
	// ToolsOn: and tools for a model in Ollama here (Session.ToolsOn).
	ToolsOn bool `json:"tools_on,omitempty"`
	// WorkIn: and the open programs its model may work in (Session.WorkIn).
	WorkIn []string `json:"work_in,omitempty"`
	// Edits: the message is a change to the page the chat has (Change it under a page), to be
	// answered with edits to it (page_edit.go). Ask it to fix that's message is one too.
	Edits bool `json:"edits,omitempty"`
	// Compact: sum up the chat's middle before this message's reply, as Auto compact does when it's
	// due: an engine writes the summary itself (engine_ladder.go), and for a chat on another model, a
	// model in Ollama here.
	Compact bool `json:"compact,omitempty"`
	// CompactKeep, with Compact: how many of the newest exchanges stay whole, the one being
	// answered counted (1 keeps only it). 0 leaves it to Chimera: two, else one.
	CompactKeep int `json:"compact_keep,omitempty"`
	// Twins: Romulus & Remus (twins.go): once the reply is written a second agent goes over it, and what he
	// finds is put right.
	Twins bool `json:"twins,omitempty"`
	// Orchestra: the model that answers plans first and has pieces made by the other computers, Heads and tools, then
	// builds from them (orchestra_chat.go). Only while the settings have the orchestrator on.
	Orchestra bool `json:"orchestra,omitempty"`
	// Hydra: Chimera looks how your computers do it best, and has all of them do what's better cut up (hydra_lead.go).
	// Better, with it: more tries and repairs, which take longer.
	Hydra  bool `json:"hydra,omitempty"`
	Better bool `json:"better,omitempty"`
	// Step: the message is a step of a long run, whose chat shows it (long_run.go). A later message in the step's chat
	// goes on with it.
	Step *runStepReq `json:"step,omitempty"`
	// plain: Hydra's own prompt to one of the computers. A /name in it is only quoted, and calls no skill. lookUp: what's asked
	// in it, the last of these, where something may have to be looked up on the web for it.
	plain  bool
	lookUp []SessionMessage

	phone bool // it came from a paired phone (phoneOf)
}

type chatImage struct {
	Name string `json:"name"`
	Data string `json:"data"` // base64
}

const chatImageMax = 25 << 20

// decodeChatImage checks a picture sent with a message.
func decodeChatImage(img chatImage) ([]byte, string, error) {
	data, err := base64.StdEncoding.DecodeString(img.Data)
	if err != nil {
		return nil, "", errors.New("that picture didn't arrive in one piece")
	}
	if len(data) > chatImageMax {
		return nil, "", fmt.Errorf("pictures can be up to %d MB", chatImageMax>>20)
	}
	mime := http.DetectContentType(data)
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return nil, "", errors.New("send a PNG, JPEG or WebP picture")
	}
	return data, mime, nil
}

// Start adds the message to the chat and begins writing a reply.
func (g *GenManager) Start(req chatReq) (*generation, error) {
	if req.Offline {
		req.Here, req.Target, req.Private = true, "", false
		for _, m := range g.app.ollama.Offered() {
			if m.Remote != "" && normModel(m.Name) == normModel(req.Model) {
				return nil, errors.New(notOffline(m))
			}
		}
	}
	if err := g.orchestraAsked(req); err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.Message)
	engine, isEngine := engineID(req.Model)
	if req.Regenerate || req.ByModel != nil {
		req.Images, req.Attachments, text = nil, nil, ""
	} else if text == "" && len(req.Images) == 0 && len(req.Attachments) == 0 {
		return nil, errors.New("type a message first")
	}
	textFile := false // it goes with any model, Hydra being on (hydra_file.go)
	if len(req.Attachments) > 0 {
		pictures := true
		for _, at := range req.Attachments {
			pictures = pictures && pictureFile(at.Path)
		}
		anyFile := isEngine || (!pictures || len(req.Attachments) > ollamaPicturesMax) && g.takesFiles(req)
		if !anyFile && !pictures && g.app.textFileFor(req) {
			anyFile, textFile = true, true
		}
		switch {
		case !anyFile && !pictures && req.Hydra && !req.Offline:
			return nil, errors.New("pictures go with a message to any model, and with Hydra on so does " + hydraFileIs + "; other files go to a model on this computer that can read them: pick one in Model")
		case !anyFile && !pictures:
			return nil, errors.New("pictures go with a message to any model; other files go to a model on this computer that can read them: pick one in Model")
		case !anyFile && len(req.Attachments) > ollamaPicturesMax:
			return nil, fmt.Errorf("send up to %d pictures with one message", ollamaPicturesMax)
		case len(req.Images) > 0:
			return nil, errors.New("send the picture as one of the files")
		case len(req.Attachments) > attachCountMax:
			return nil, fmt.Errorf("attach up to %s files at once", fmtNum(attachCountMax))
		case req.EditAt != nil:
			return nil, errors.New("a changed message keeps its files: send new ones with a new message")
		}
	}
	if len(req.Images) > 1 {
		return nil, errors.New("send one picture at a time for now")
	}
	var imgData []byte
	var imgMIME string
	if len(req.Images) == 1 {
		var err error
		if imgData, imgMIME, err = decodeChatImage(req.Images[0]); err != nil {
			return nil, err
		}
	}
	store := g.app.sessions
	started, mine := g.oneStart(req.SessionID)
	defer started()
	if mine {
		if err := g.app.afterRun(req.SessionID); err != nil {
			return nil, err
		}
	}
	var sess *Session
	if req.SessionID != "" {
		if s, err := store.Get(req.SessionID); err == nil {
			sess = s
		}
	}
	if !mine {
		return nil, startedMeanwhile(sess)
	}
	// A chat with its visual memory on starts one message at a time, which waits for the snap of its last
	// reply first, so this message's brief has that round, and is read again after it, as the snap saved its
	// round; Stop ends it meanwhile (vmc_chat_brief.go).
	sess, start, err := g.briefStart(sess, req)
	if err != nil {
		return nil, err
	}
	defer start.done()
	if sess != nil && len(sess.WorkIn) > 0 { // an open program's server may take a while to say which tools it has (programs_chat.go)
		sess = g.app.programsReady(sess, req)
	}
	folderRead := ""
	if sess != nil {
		folderRead = sess.Folder
	}
	if sess == nil {
		if req.Regenerate || req.EditAt != nil || req.ByModel != nil {
			return nil, errors.New("can't find that chat")
		}
		sess = store.New()
		if req.Step != nil {
			if err := g.app.stepOK(req.Step); err != nil {
				return nil, err
			}
			sess.StepOf, sess.Title, sess.Named = req.Step.Run, shortLine(firstOf(strings.TrimSpace(req.Step.Title), titleFrom(text)), 160), true
		} else if req.Group != "" && store.HasGroup(req.Group) {
			sess.Group = req.Group
		}
		if f, err := cleanChatFolder(req.Folder); err == nil {
			sess.Folder = f
		}
		sess.NoNotes = req.NoNotes
		sess.Docs = g.app.docs.validIDs(req.Docs)
		sess.NoWeb = req.NoWeb
		sess.CompactEvery = compactEveryOK(req.CompactEvery)
		sess.ToolsOn = req.ToolsOn
		in, err := g.app.workIn(req.WorkIn, req.phone)
		if err != nil {
			return nil, err
		}
		sess.WorkIn = in
	} else if req.Step != nil { // a chat that's there already goes on for the run
		if err := g.app.stepOK(req.Step); err != nil {
			return nil, err
		}
		if longRunOf(sess) != nil {
			return nil, errors.New("a run's own chat can't be a step of one")
		}
		if sess.StepOf == "" { // another run's step stays that one's, and shows in both
			sess.StepOf, sess.Group = req.Step.Run, ""
		}
	}
	for _, m := range sess.Messages {
		if gen := g.Get(m.GenID); m.Status == "pending" && gen != nil {
			gen.mu.Lock()
			why := gen.unsaved
			gen.mu.Unlock()
			if why != nil { // it's written, but not in the chat yet: the disk is full
				return nil, why
			}
		}
		if m.Status == "pending" && (g.Get(m.GenID) != nil || g.app.tasks.Get(m.TaskID) != nil) {
			return nil, errors.New("a reply is still being written in this chat")
		}
	}
	if g.app.hydraLeads(sess.ID) {
		return nil, errHydraAtWork
	}
	userAt := time.Now()
	var kept SessionMessage   // the message answered again, or changed: it keeps its files
	cut := len(sess.Messages) // the messages from here on go: their replies' jobs go with them
	switch {
	case req.Regenerate:
		// Write the last reply again: drop it, then answer the message before it once more.
		if i := len(sess.Messages) - 1; i >= 0 && sess.Messages[i].Role == "assistant" {
			last := sess.Messages[i]
			if last.Task != nil || last.TaskID != "" {
				return nil, errors.New("a long task's result can't be written again from here: start the task again")
			}
			if last.Plugin != "" {
				return nil, errors.New("a Head made that reply: send your request again to run it again")
			}
		}
		j := len(sess.Messages) - 1
		if j >= 0 && sess.Messages[j].Role == "assistant" {
			j-- // the reply written again
		}
		if j < 0 || sess.Messages[j].Role != "user" {
			return nil, errors.New("there's no message to answer again")
		}
		if len(sess.Messages[j].Files) > 0 {
			return nil, errors.New("that message has a picture: send it again for a Head to work on")
		}
		text, userAt, kept = sess.Messages[j].Content, sess.Messages[j].At, sess.Messages[j]
		cut = j
	case req.EditAt != nil:
		k := *req.EditAt
		if k < 0 || k >= len(sess.Messages) || sess.Messages[k].Role != "user" {
			return nil, errors.New("can't find that message to change")
		}
		kept = sess.Messages[k]
		cut = k
	case req.ByModel != nil:
		k := *req.ByModel
		if k < 0 || k != len(sess.Messages)-2 || sess.Messages[k].Role != "user" || sess.Messages[k+1].Plugin == "" {
			return nil, errors.New("that isn't the chat's last message, or no tool answered it")
		}
		was := sess.Messages[k]
		if len(was.Files) > 0 {
			return nil, errors.New("that message has a picture of its own: send it again, for a model")
		}
		text = was.Content
		kept = SessionMessage{Attached: was.Attached, AttachedIn: was.AttachedIn, FilesNote: was.FilesNote, FileCut: was.FileCut, NoPics: was.NoPics} // a message of its own otherwise
	}
	var steps []string // of a run that nothing came of: their chats go with it, and so do those of what was looked up for a reply
	for i := range sess.Messages[cut:] {
		if m := &sess.Messages[cut+i]; m.LongRun != nil && !m.ranForNothing() {
			return nil, errors.New("this chat holds a run and its steps, which would go with it: send a new message instead, or start the run again")
		} else if m.LongRun != nil {
			steps = append(steps, g.app.stepsOf(sess.ID, m.LongRun)...)
		} else {
			steps = append(steps, g.app.factsOf(sess.ID, m)...)
		}
	}
	req.Detail = g.app.detailNow(req, text) // the same from here to what it has made
	var undos []fileChange                  // what they changed in files, while it can still be put back
	var again map[string]string             // and the files they made, which an orchestrator may make anew
	if cut < len(sess.Messages) {
		g.dropJobs(sess.ID, replyIDs(sess.Messages[cut:])) // engine_tools_jobs.go
		undos = g.app.leftToUndo(sess.Messages[cut:])
		again = modelWrote(sess.Messages[cut:])
		sess.Messages = sess.Messages[:cut]
	}
	if sess.Compact != nil && len(sess.Messages) < sess.Compact.Upto {
		sess.Compact = nil // what it summed up changed: the chat goes whole again
	}
	// A message that a tool took and a model is to do (or to do again): what the tool made of it stays in the chat, and
	// no model is sent it, now or later (withoutTaken). To one it's as if the message had come straight to it.
	byModel := req.ByModel != nil || req.Regenerate && kept.Again
	var aside []SessionMessage
	if n := len(sess.Messages); byModel && takenByTool(sess.Messages) {
		aside, sess.Messages = slices.Clone(sess.Messages[n-2:]), sess.Messages[:n-2]
	}
	// What the message calls by name (/signal, /kanban-board: skills_command.go).
	var called []Skill
	if g.app.skills != nil && kept.By != byChimera && !req.plain {
		called = calledIn(text, g.app.skills.List())
	}
	if why := g.app.noLayersWhy(sess, req, called); why != "" { // /parallax without a picture tool (assets_layers.go)
		return nil, errors.New(why)
	}
	asksWith := calledNames(called) // the skills it goes with
	if req.Regenerate && (kept.SkillLine != "" || len(called) == 0) {
		asksWith = kept.Skills
	}
	paints := g.app.paintingIn(sess.Messages, asksWith, text) // what of its requests is a layer of a painting (assets_layers_chat.go)
	if len(called) > 0 && imgData != nil {
		return nil, fmt.Errorf("/%s is for a model's reply, and a picture goes to a Head: send it without the /name, or without the picture", called[0].Name)
	}
	gen := &generation{id: randomID(6), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{},
		elsewhere: req.Target != "" && !req.Here && !req.Offline, undos: undos}
	if !sess.Named && (len(sess.Messages)+len(aside) == 0 || sess.Title == "New chat") {
		sess.Title = titleFrom(text)
		if rest := withoutCalls(text, called); len(called) > 0 && rest != "" {
			sess.Title = titleFrom(rest)
		}
		if text == "" && len(req.Images) == 1 {
			sess.Title = titleFrom(req.Images[0].Name)
		}
		if text == "" && len(req.Attachments) > 0 {
			sess.Title = titleFrom(strings.Split(strings.Trim(strings.ReplaceAll(req.Attachments[0].Path, "\\", "/"), "/"), "/")[0])
		}
	}
	now := time.Now()
	// A model in Ollama here with its tools, in a chat that has them on (ollama_tools_chat.go).
	toolModel, withTools := g.app.toolsFor(sess, req, text, kept, called)
	// The open programs the chat works in: what it was given of them, or is now (programs_chat.go).
	var programs []ChatProgram
	if len(sess.WorkIn) > 0 && imgData == nil {
		if withTools || isEngine {
			var why []string
			programs, why = g.app.programsFor(sess, text)
			for _, w := range why {
				gen.addNote(w)
			}
			withTools = withTools && (sess.ToolsOn || len(programs) > 0)
		} else if _, can := g.app.toolsModel(req); !can {
			gen.addNote(programsNeed)
		}
	}
	// A model that can't open the files of the chat's game is told what's in it (hydra_game_told.go), and you're told that it can't,
	// once in a chat. With Hydra on that's said when Hydra has left the message to this model (below).
	noFiles := !isEngine && !withTools && req.Step == nil && kept.By == "" && imgData == nil && len(gamesOfChat(sess)) > 0
	shut := noFiles && !slices.ContainsFunc(sess.Messages, func(m SessionMessage) bool { return strings.Contains(m.Note, gameShut) })
	if shut && !req.Hydra {
		gen.addNote(gameShut + gameShutSwitch)
	}
	filesFor := engine
	if withTools {
		filesFor = ollamaEngine + toolModel.Name
		g.app.startOlder(sess, now)
	}
	user := SessionMessage{Role: "user", Content: text, At: userAt, Again: byModel,
		Attached: kept.Attached, AttachedIn: kept.AttachedIn, FilesNote: kept.FilesNote, FileCut: kept.FileCut, NoPics: kept.NoPics}
	if req.Regenerate {
		user.By = kept.By // Chimera's message stays Chimera's
	}
	if noFiles {
		user.GameLine = gameLineOf(sess, text)
	}
	if len(req.Attachments) > 0 {
		if err := g.attach(sess, &user, req.Attachments, filesFor); err != nil {
			return nil, err
		}
		user.NoPics = filesFor != "" && req.Describe != nil && !*req.Describe // the switch by the files (an engine's, or a model's with tools)
	}
	// Your notes (chat_notes.go). A chat that starts here begins with them as they are
	// now, kept with it; otherwise a change since the model was last told them goes as
	// a line at the end of this message, kept with the message.
	notes := g.app.notesNow(sess)
	// A chat that saw pictures and starts again from its first message (Write again of its first
	// reply, or that message changed) keeps its sight with the same engine: a moment that engine
	// can't see is that reply's (RunWith sends lines in its pictures' place, and says why), not
	// the chat's for good.
	sawWith := ""
	if len(sess.Messages) == 0 && sess.Start != nil && sess.Start.Sees {
		sawWith = sess.Start.Engine
	}
	if len(sess.Messages) == 0 {
		sess.Start = &ChatStart{Version: noteVersion, At: now, Notes: notes, ToolsSince: now}
	} else {
		told := toldNotes(sess.Messages, sess.Start)
		if kept.NotesAfter != nil { // a message answered again, or changed, keeps the line it went with
			user.NotesLine, user.NotesAfter, told = kept.NotesLine, kept.NotesAfter, *kept.NotesAfter
		}
		// Off (your memory, folder files, or your notes for this chat) means a chat starts
		// without them, not that what a chat already has is wrong: nothing is said of it.
		mem := g.app.memory.Get()
		if mem.Off {
			notes.Memory = told.Memory
		}
		if mem.FolderFilesOff {
			notes.FolderFile, notes.Folder, notes.FolderSkip = told.FolderFile, told.Folder, told.FolderSkip
		}
		if sess.NoNotes {
			notes = told
		}
		if line := notesLine(told, notes); line != "" {
			user.NotesLine = withNotesLine(user.NotesLine, line)
			n := notes
			user.NotesAfter = &n
		}
	}
	// The date and time on this computer, after the message's words, in every chat that has a start
	// (chats from before notes send what they always did): kept with the message, so later turns
	// send the same, and a message answered again keeps the one it went with.
	if sess.Start != nil {
		user.TimeLine = timeLine(userAt)
		if req.Regenerate {
			user.TimeLine = kept.TimeLine
		}
	}
	toEngine := isEngine && imgData == nil
	// Auto compact (Session.CompactEvery): once that many of the person's messages have been answered since
	// the last summary, this one has the chat compacted first, when there's enough to sum up; a message
	// that asks for compaction itself goes as it asks.
	auto := false
	if sess.CompactEvery > 0 && !req.Compact && sinceCompacted(sess) >= sess.CompactEvery {
		req.Compact, req.CompactKeep, auto = true, 0, true
	}
	run := engineRun{Thinking: req.Thinking, Folder: sess.Folder, Offline: req.Offline, ForceCompact: req.Compact, CompactKeep: min(max(req.CompactKeep, 0), 50), AutoCompact: auto}
	if req.Twins {
		run.Twin = g.twinRounds(gen, req) // Romulus & Remus, for a reply with tools (twins_tools.go)
	}
	if req.Hydra { // what one computer builds is tried out (hydra_tried.go)
		run.Twin, run.TwinSays = g.triesFiles(gen, req.Better, g.factsFirst(gen, run.Twin)), triedSays
	}
	if req.Orchestra {
		gen.orch = &orchReply{req: req, again: again} // the pieces are made before it's written (orchestra_chat.go)
	}
	pageChange := false // a change asked for to the page the chat has (another model's chat): for compactFirst
	// A change asked for to the page the chat has, besides Ask it to fix that's own words: Change it,
	// or such a message answered again or changed (page_edit.go).
	changeAsked := req.Edits || (req.Regenerate || req.EditAt != nil) && changeLine(kept.EditLine)
	var history []ChatMessage
	var skills *skillJob
	predicted := false // the engine is to see pictures now (engine_pictures.go): decided once for this message
	var sent pageNow   // the page as it stands now in what's sent (page_edit.go)
	if toEngine {
		predicted, _ = g.app.engines.Sees(engine)
		note, tools, sees := g.engineSend(sess, engine, predicted || sawWith == engine)
		run.Note, run.NoTools = &note, !tools
		if tools && sess.Start != nil && sess.Start.Tools > 0 {
			run.ToolSet = sess.Start.Tools // the set it started with, named outright (no_note engines too)
			run.Short, run.ToolNames, run.Cards = sess.Start.Short, sess.Start.ToolNames, sess.Start.Cards
			if len(programs) > 0 {
				sess.Start.Programs = programs
				run.Programs, note = programs, sess.Start.told()
			}
		} else if len(programs) > 0 {
			gen.addNote(g.app.whyNotThere(engine))
		}
		run.AddNote = gen.addNote
		if tools {
			run.MakeFolder = g.folderMaker(gen, sess)
			run.Wrote, run.Changes = modelWrote(sess.Messages), append(changesIn(sess.Messages), undos...)
			run.Runs = runsOf(sess.Messages)
			run.ReadWeb = readTheWeb(sess.Messages) // check_page keeps pages off the internet (web_guard.go)
			run.ReadPast = readPast(sess.Messages)  // and here too
			run.WebLinks = piecesLinks(sess.Messages)
			run.Asked = personsWords(sess.Messages, user) // the notes files they name (web_guard.go)
			run.Permits = &permits{app: g.app, gen: gen, chat: sess.ID}
			run.Sees, run.Pictures = sees, g.app.picturesOf(sess.ID) // the chat's own sight, from its start
			if set := run.ToolSet; !run.Short && (set >= toolSetAssets || set == 0 && toolSetOfNote(note) >= toolSetAssets) {
				run.Assets = g.newEngineAssets(gen, sess.ID, req) // make_assets (engine_tools_assets.go)
				run.Assets.painting = paints
				run.Assets.scene = !paints.called && g.app.sceneChat(chatSkills(sess), req.Detail)
				if set >= toolSetJobs || set == 0 && toolSetOfNote(note) >= toolSetJobs {
					run.Jobs = g.newEngineJobs(gen, g.app.engines.Name(engine)) // start_jobs (engine_tools_jobs.go)
					user.JobsLine = run.Jobs.carriedLine()                      // what earlier replies left going, or unread
					user.NetLine = g.netLineOf(sess, req, kept)                 // and which computers there are (network_line.go)
				}
			} else if run.Short && set >= toolSetReach { // the two that reach the others (engine_tools_reach.go)
				if kitOf(sess.Start).has("make_assets") {
					run.Assets = g.newEngineAssets(gen, sess.ID, req)
					run.Assets.painting = paints
				}
				user.NetLine = g.netLineOf(sess, req, kept)
			}
		}
		// A chat whose note lists the skills hears once when they've changed since.
		if st := sess.Start; tools && st != nil && st.Tools >= toolSetSkills && kitOf(st).has("read_skill") && len(sess.Messages) > 0 {
			told := toldSkills(sess.Messages, st)
			if kept.SkillsAfter != nil { // answered again or changed: it keeps the line it went with
				user.SkillsAfter, told = kept.SkillsAfter, *kept.SkillsAfter
				if kept.NotesAfter == nil {
					user.NotesLine = kept.NotesLine
				}
			}
			now := g.app.kitSkills(kitOf(st))
			if line := skillsChangedLine(told, now); line != "" && kept.SkillsAfter == nil {
				user.NotesLine = withNotesLine(user.NotesLine, line)
				user.SkillsAfter = &now
			}
		}
		since := time.Time{}
		if sess.Start != nil {
			since = sess.Start.ToolsSince
		}
		// The other versions of its model (its ladder, engine_ladder.go) wrote their replies as it would.
		history = engineHistoryOf(compactedMessages(sess), g.app.engines.ModelNames(engine), since)
		run.Compact = g.autoCompact(sess.ID, gen.id, engine, since)
		run.Compactable = func() error { return g.app.compactable(sess.ID, gen.id) }
		if auto {
			run.CompactPick = func() (int, error) { return g.app.autoPick(sess.ID, gen.id) }
		}
		// What it called by name goes with the message; an engine reads more itself.
		if req.Regenerate && (kept.SkillLine != "" || len(called) == 0) {
			user.SkillLine, user.Skills, user.Style = kept.SkillLine, kept.Skills, kept.Style
		} else if len(called) > 0 {
			j := g.app.calledJob(sess, text, req, called)
			user.SkillLine, user.Skills, _ = g.app.calledLine(j, nil, false)
			if st := calledStyle(j); st != nil && user.SkillLine != "" {
				user.Style = st.Name
			}
			// A skill that asks for models says to write a block and stop, which only a model
			// with no tools does: an engine is told to call make_assets, as read_skill tells it.
			if paints = g.app.paintingIn(sess.Messages, user.Skills, text); run.Assets != nil { // without one skill too many
				run.Assets.painting = paints
			}
			if user.SkillLine != "" && paints.called { // a painting in layers (assets_layers.go)
				if run.Assets == nil {
					return nil, errors.New(noLayersHere(called, tools))
				}
				user.SkillLine += "\n\n" + engineAssetsWords(g.app, run.Assets, sess.Folder, run.Short)
			} else if user.SkillLine != "" && run.Assets != nil && !run.Short && g.app.sceneChat(user.Skills, req.Detail) { // a scene full of things (assets_scene.go)
				run.Assets.scene = true
				if words := engineAssetsWords(g.app, run.Assets, sess.Folder, false); words != "" {
					user.SkillLine += "\n\n" + words
				}
			} else if user.SkillLine != "" && slices.ContainsFunc(j.called, func(sk Skill) bool { return sk.Assets || sk.Characters }) {
				if run.Assets == nil {
					gen.addNote("That skill builds from models Chimera makes on request, which this chat can't ask for: start a new chat for it, or pick an Ollama model.")
				}
				words := noModelsLine
				if !run.Short || run.Assets != nil {
					words = engineAssetsWords(g.app, run.Assets, sess.Folder, run.Short)
				}
				user.SkillLine += "\n\n" + words
			}
			for _, n := range j.notes {
				gen.addNote(n)
			}
			g.app.skills.MarkUsed(user.Skills...)
		}
		// Its reply isn't edits put into the page: a change asks for the whole page (page_edit.go).
		user.EditLine = wholePageLine(text, changeAsked)
	} else if withTools {
		sess.Start.Programs = programs
		history = g.ollamaSend(gen, sess, req, toolModel, user, run, now)
		if made := gen.tools.run.Assets; made != nil {
			made.painting = paints
		}
		user.NetLine = g.netLineOf(sess, req, kept) // whom it can ask (network_line.go)
		if req.Regenerate {
			user.SkillLine, user.Skills, user.Style = kept.SkillLine, kept.Skills, kept.Style
			user.keepFound(kept)
		}
		if len(called) > 0 && user.SkillLine == "" {
			skills = g.app.calledJob(sess, text, req, called)
		}
	} else {
		// A change asked for to the page the chat has (Ask it to fix that, Change it, or such a
		// message answered again or changed) is answered with edits to the page as the model is
		// sent it, when it's sent one (page_edit.go). A picture goes to a Head, and a /name call
		// writes from its skill. Ask it to fix that's message in words that ask for the whole page
		// (as the version before edits wrote them) goes as it is.
		whole := fixAsksWholePage(text)
		msgs := compactedMessages(sess)
		// One that adds to a page (/fx) goes onto the page the chat has, so it's a change to that one.
		onto := allAdd(called) && newestPage(msgs).Page != ""
		change := !whole && (asksForFix(text) || changeAsked || onto) && imgData == nil && (len(called) == 0 || onto)
		// Ask it to fix that about another page than the one a change goes into asks for the whole
		// page, as before edits: its edits went into the newest page (page_edit.go).
		if change && !req.Edits && asksForFix(text) && !fixesNewest(msgs, text) {
			change = false
		}
		pageChange = change
		history, sent = g.app.chatSent(sess, req, change)
		switch {
		case change && sent.Page != "":
			user.EditLine = pageEditAsk
			gen.edit = &pageEditJob{base: sent.Page, label: pageLabel(msgs[sent.At].Content), line: pageEditAsk, think: g.app.chatThink(req)}
			if g.app.bigEnoughForEdits(req) {
				off := req
				off.Thinking = "off"
				gen.edit.think = g.app.chatThink(off)
			}
		default: // no page sent to put edits in, a picture, or a /name call: the whole page
			user.EditLine = wholePageLine(text, change)
		}
		// Any other message, in a chat whose model is shown its own edits and the page as it stands
		// now, asks for the whole page if its reply changes the page (pageTypedAsk), and edits it
		// sends all the same go into that page, not kept as written (page_edit.go). Its words aren't
		// taken for a request for edits. Chimera's own ask for the whole game themselves.
		if gen.edit == nil && sent.OnePage && sent.Page != "" && imgData == nil {
			if user.EditLine == "" && user.By != byChimera && !whole {
				user.EditLine = pageTypedAsk
			}
			gen.editAnyway = &pageEditJob{base: sent.Page, label: pageLabel(msgs[sent.At].Content), line: user.EditLine, others: sent.Others}
		}
		if sent.Attach {
			gen.pageAfter = estimateTokens(sent.Page)
		}
		// Skills for a model with no tools (skills_pick.go): a message answered again keeps
		// what it went with (skills or none); a new or changed one is looked at before its reply.
		// One that called skills by name and went without (the model couldn't hold them) is
		// tried again, perhaps with a bigger model.
		if req.Regenerate {
			user.SkillLine, user.Skills, user.Style = kept.SkillLine, kept.Skills, kept.Style
			user.keepFound(kept) // and what was found for it in the docs and on the web
		}
		// Skills go only when called by /name, unless Settings lets them be picked by the
		// message's words (the user's choice, Dec 2: a website picked dark-ui by itself and
		// its look took over the request).
		switch {
		case len(called) > 0 && user.SkillLine == "":
			skills = g.app.calledJob(sess, text, req, called)
			skills.onto, skills.whole = skills.onto && gen.edit != nil, false // it answers with edits
		case !req.Regenerate && imgData == nil && gen.edit == nil && g.app.config().SkillsAuto && !req.plain:
			skills = g.app.skillJobFor(sess, text, req, false)
		}
	}
	// The visual memory's brief, in a chat that has it on (vmc_chat_brief.go): its words go after the
	// time line (sentNotes), its pictures after the message's own, both kept with the message so later
	// turns send them as they went; written again, the message keeps the brief it went with.
	briefTo := ""
	if toEngine {
		briefTo = engine
	}
	g.giveBrief(gen, sess, req, &user, kept, start, briefTo, run.Sees && predicted)
	beside := estimateTokens(text + sentNotes(user) + user.SkillLine + sent.line() + user.EditLine)
	if textFile {
		user.FileCut = g.app.giveWords(req, &user, chatTokens(history)+beside)
	}
	last := ChatMessage{Role: "user", Content: withNotesLine(withNotesLine(withNotesLine(withNotesLine(withNotesLine(
		withFilesNote(text, user.FilesNote), sentNotes(user)), user.SkillLine), user.DocsLine), sent.line()), user.EditLine)}
	if pics := sentPictures(user); len(pics) > 0 {
		last.extra = &engineExtra{pictures: pics} // written again, or changed: it keeps the pictures it went with
	}
	history = append(history, last)
	if toEngine {
		history = briefPicturesNewest(history) // only the newest brief's pictures go (an Ollama model's: run)
	}
	var img *SessionFile
	if imgData != nil {
		f, err := store.SaveFile(sess.ID, req.Images[0].Name, imgMIME, imgData)
		if err != nil {
			return nil, err
		}
		user.Files = []SessionFile{f}
		img = &f
	}
	reply := SessionMessage{Role: "assistant", At: now, Status: "pending", GenID: gen.id, Model: req.Model, Offline: req.Offline, Undos: undos}
	if toEngine {
		reply.Model, reply.ThinkLevel = g.app.engines.Name(engine), req.Thinking
	} else if imgData == nil { // a picture goes to a Head, which doesn't think
		reply.ThinkLevel = g.app.chatThink(req)
		if gen.edit != nil {
			reply.ThinkLevel = gen.edit.think
		}
	}
	var lastPic *SessionFile // a picture a Head just made, which these words may be asking to change
	var lastWords string     // and the words it was drawn from
	// or a song a Head just made (song_above.go)
	var lastSong *SessionFile
	if imgData == nil && len(req.Attachments) == 0 {
		if lastPic = headPicture(sess.Messages); lastPic != nil {
			lastWords = headPictureWords(sess.Messages)
		}
		lastSong = headSong(sess.Messages)
	}
	if start.stopped() { // stopped while it waited for the visual memory: never sent
		return nil, errBriefStopped
	}
	sess.Messages = append(sess.Messages, aside...)
	keptN := len(sess.Messages)
	sess.Messages = append(sess.Messages, user, reply)
	if gen.run = sess.StepOf; req.Step != nil {
		gen.run, gen.led = req.Step.Run, true
	}
	if gen.run != "" {
		gen.onStep = func(ev genEvent) { go g.app.stepOn(gen.run, sess.ID, ev) }
	}
	if gen.orch != nil && gen.tools == nil && (!toEngine || run.NoTools) {
		gen.orch = nil
		gen.addNote("The orchestrator needs a model with Chimera's tools, so this was answered without it.")
	}
	gen.skills, gen.skillNames = skills, user.Skills
	if len(gen.skillNames) == 0 && !toEngine {
		gen.skillNames = chatSkills(sess) // a page written again later in the chat: its room, its characters
	}
	if user.By == byChimera {
		gen.minRoom = skillRoom(sess.Messages) // writing again after Chimera's message
	}
	// Known as being written before the chat is saved: another window reads the chat the moment it's
	// saved (revs.go), and a reply nobody is writing reads as one Chimera was closed on.
	g.mu.Lock()
	g.gens[gen.id] = gen
	g.mu.Unlock()
	if err := g.briefSave(sess, keptN, folderRead); err != nil {
		g.mu.Lock()
		delete(g.gens, gen.id)
		g.mu.Unlock()
		return nil, err
	}
	for _, id := range steps {
		_ = g.app.deleteChat(id)
	}
	if gen.run != "" {
		g.app.stepBegins(gen.run, sess.ID, req.Step, sess.Title, lastAsked(sess.Messages))
	}
	// The pictures themselves go to an engine that sees, in a chat that started seeing (its
	// note says so), in place of a vision model's lines: the same switch (describe).
	var prep *attachPrep
	describe := req.Describe == nil || *req.Describe
	show := describe && run.Sees && predicted
	if p := (attachPrep{text: text, turntables: req.Turntables == nil || *req.Turntables, describe: describe && !show, show: show,
		webGLB: req.WebGLB == nil || *req.WebGLB, notesLine: sentNotes(user), skillLine: user.SkillLine, editLine: user.EditLine, was: user.FilesNote}); len(req.Attachments) > 0 && wantsPrep(user.Attached, p) {
		p.loads = wantsPrep(user.Attached, attachPrep{turntables: p.turntables, describe: p.describe, webGLB: p.webGLB})
		prep = &p
	} else if toEngine && len(req.Attachments) == 0 { // written again, or changed: the pictures no model was shown
		prep = picturesAgain(user, run.Sees && predicted)
	}
	// An engine that started as someone typed to it, and that nothing has used, gives way to a
	// message for another model (the page stops it when another is picked, but not when the
	// pick changes another way, a switch to Offline, say). One still stopping is waited for
	// only when the reply may load a model here. Stop works meanwhile: the reply then ends as
	// soon as it starts (each run checks gen.cancelled as it sets its own cancel).
	here := req.Here || req.Offline || req.Target == ""
	ready := func(ctx context.Context) {
		if req.Step != nil && !here { // a run's step on another computer: nothing begins here
			return
		}
		say := func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }
		g.app.engines.StopAllTyped(ctx, say, here)
		if here { // how a reply goes is decided by the models there are, so Chimera's own Ollama is up first
			g.app.ollama.soon(ctx, say)
		}
	}
	giveWay := func() {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		gen.mu.Lock()
		if gen.cancelFn == nil {
			gen.cancelFn = cancel
		}
		if gen.cancelled { // while Hydra looked at it, say
			cancel()
		}
		gen.mu.Unlock()
		ready(ctx)
	}
	// Pictures for an Ollama model are readied as the reply starts (run), once it's known
	// whether they go as pictures or as lines; with Best available and one picture, a Head may
	// take it first (runPicturesOrHead). A message written again, or changed, whose picture went to a
	// Head the last time has it readied now (picturesAgain): no model was shown it, or told what it shows.
	onePicture := len(user.Attached) == 1 && pictureFile(user.Attached[0].Path)
	if !isEngine && len(req.Attachments) > 0 && !textFile {
		gen.pics = &attachPrep{text: text, notesLine: sentNotes(user), skillLine: user.SkillLine}
		if gen.tools != nil { // its files are readied as an engine's are, by the same switches
			gen.pics.turntables, gen.pics.webGLB, gen.tools.noPics = req.Turntables == nil || *req.Turntables, req.WebGLB == nil || *req.WebGLB, !describe
		}
	}
	if gen.pics != nil {
		gen.pics.was = user.FilesNote
	} else if !isEngine && len(req.Attachments) == 0 {
		gen.pics = picturesAgain(user, true)
	}
	// Another model's reply to a message that asked for the chat to be compacted first has it compacted
	// before it starts (an engine's does in RunWith, with the engine writing the summary).
	compacts := req.Compact && !isEngine && gen.tools == nil
	fileCut := func() {
		if user.FileCut != "" {
			gen.addNote(user.FileCut)
		}
	}
	compactFirst := func() {
		if !compacts {
			return
		}
		history = g.compactFirst(gen, req, history, pageChange, sent, auto)
		if n := len(history) - 1; textFile && n >= 0 { // there may be room for the file's words now
			was := user.FilesNote
			user.FileCut = g.app.giveWords(req, &user, chatTokens(history[:n])+beside)
			history[n].Content = strings.Replace(history[n].Content, was, user.FilesNote, 1)
			_, _ = g.app.sessions.Update(sess.ID, func(s *Session) {
				for i := 1; i < len(s.Messages); i++ {
					if s.Messages[i].GenID == gen.id {
						s.Messages[i-1].FilesNote, s.Messages[i-1].FileCut = user.FilesNote, user.FileCut
					}
				}
			})
		}
		fileCut()
	}
	// Words that ask for a model of the chat to be of another material, where the reply would come from a model without
	// tools (model_above.go).
	covers := gen.tools == nil && !byModel && user.By == "" && len(called) == 0 && len(req.Attachments) == 0 && !req.Edits && !pageChange
	var write func()
	switch {
	case img != nil:
		write = func() { giveWay(); g.runPlugin(gen, req, text, img, imgData, nil) }
	case isEngine: // a model of this computer's own, outside Ollama: never through the network
		write = func() { g.runEngine(gen, engine, history, prep, run) }
	case len(programs) > 0 && gen.tools != nil: // it's to be done in the open program: no Head takes it
		write = func() { giveWay(); g.run(gen, req, history) }
	case onePicture && req.Model == "" && len(called) == 0 && !byModel:
		write = func() {
			giveWay()
			compactFirst()
			g.runPicturesOrHead(gen, req, text, history, user.Attached[0], user.AttachedIn)
		}
	case req.Model == "" && len(called) == 0 && gen.pics == nil && !textFile && !byModel: // "Best available": a Head may be the best available, but not with a file, whose words it isn't given
		write = func() {
			giveWay()
			if covers && g.coverFirst(gen, req, text) {
				return
			}
			compactFirst()
			g.runWordsOrHead(gen, req, text, history, lastPic, lastWords, lastSong)
		}
	default:
		write = func() {
			giveWay()
			if covers && g.coverFirst(gen, req, text) {
				return
			}
			compactFirst()
			g.run(gen, req, history)
		}
	}
	go func() {
		if req.Hydra && !req.Offline && img == nil && g.hydraTakes(gen, req, hydraMessage{text: text, called: calledNames(called), history: history, ready: ready,
			facts: func(f *hydraFacts) { gen.facts = f }}) { // all your computers do it (hydra_lead.go)
			return
		}
		if !compacts {
			fileCut()
		}
		if shut && req.Hydra {
			gen.addNote(gameShut + gameShutSay)
		}
		write()
		gen.factsLeft()
	}()
	return gen, nil
}

// runEngine writes a reply with one of this computer's engines (engines.go).
// These replies can take hours, so what's written so far is kept in the chat as
// it goes: if Chimera stops halfway, the chat still has it. A message's files may
// first get turntables and descriptions (prep, attach_prep.go). run has the chat's
// folder, which the engine's tools read, and the note and tools the chat goes with.
func (g *GenManager) runEngine(gen *generation, engine string, history []ChatMessage, prep *attachPrep, run engineRun) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far
		cancel()
	}
	gen.mu.Unlock()
	if prep != nil {
		// While the files are readied, typing starts no engine (it would load beside the vision
		// model or Blender). An engine that started only because someone typed to it gives way
		// once something is about to load, so pictures are looked at and turntables made with its
		// memory free, as before it started (it starts again for the reply). Copies of pictures
		// for an engine that sees load nothing: one typing started stays up for them.
		release := func() {}
		if prep.loads {
			release = g.app.engines.HoldTypingStarts()
			var once sync.Once
			prep.free = func() {
				once.Do(func() {
					g.app.engines.StopAllTyped(ctx, func(s string) {
						gen.emit(genEvent{Type: "status", Reason: strings.TrimSuffix(s, "…") + ", so your files can be looked at first…"})
					}, true)
				})
			}
		}
		note, files := g.prepAttachments(ctx, gen, engine, *prep)
		release()
		if note != "" && len(history) > 0 {
			history[len(history)-1].Content = prep.with(history[len(history)-1].Content, note)
		}
		if pics := shownPictures(files); len(pics) > 0 && len(history) > 0 {
			history[len(history)-1].extra = shownWith(history[len(history)-1], pics) // as engineHistory gives it on later turns
		}
		if ctx.Err() != nil {
			if run.Jobs != nil { // Stop stops the chat's jobs too
				run.Jobs.settle(ctx, genEvent{})
			}
			gen.emit(genEvent{Type: "cancelled", Local: true})
			g.saveResult(gen)
			g.forgetLater(gen)
			return
		}
	}
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		saved := -1
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				saved = g.savePartial(gen, saved)
			}
		}
	}()
	if run.Assets != nil {
		run.Assets.ctx = ctx // Stop stops what it asked Chimera to make, too
	}
	history = g.orchestrate(ctx, gen, engine, history, &run) // its pieces first, when it has any (orchestra_chat.go)
	history = g.factsBegin(ctx, gen, history, &run)          // or what the other computers look up meanwhile (hydra_facts_reply.go)
	final := g.app.engines.RunWith(ctx, engine, history, run, gen.emit)
	close(stop)
	g.twinKeep(gen, final)
	final = g.triedOver(ctx, gen, final)
	final = g.factsOver(ctx, gen, final)
	final = g.orchestrated(ctx, gen, final)
	if gen.tried != nil && final.Type == "done" && final.DoneReason != "length" && ctx.Err() == nil { // a page in its answer
		g.tryReply(ctx, gen, gen.tried.better, g.mendsBeside(engine, run.Thinking, history))
	}
	if run.Jobs != nil { // the files other computers are still writing; the rest go on (engine_tools_jobs.go)
		final = run.Jobs.settle(ctx, final)
	}
	if run.Assets != nil { // done once what it asked for is made (engine_tools_assets.go)
		final = run.Assets.settle(ctx, final)
	}
	gen.emit(final)
	g.saveResult(gen)
	g.forgetLater(gen)
}

// compactFirst compacts a chat before another model's reply, when Auto compact is due or its message
// asked for it: a model in this computer's Ollama writes the summary, as the Compact button has it,
// with the newest two exchanges kept whole, or only the message being answered. Its status
// shows as compacting, the page marks the summed-up part at once ("compacted"), and the reply's note
// says so. It gives the chat as the model is to be sent it then, with the message being answered as
// this reply built it; the chat as it was when the summary couldn't be made, with a note saying why.
// A page this reply changes (sent) whose reply went into the summary goes after the message instead.
func (g *GenManager) compactFirst(gen *generation, req chatReq, history []ChatMessage, change bool, sent pageNow, auto bool) []ChatMessage {
	by := compactBy{reply: gen.id, asked: true, auto: auto, keep: min(max(req.CompactKeep, 0), 50)}
	if auto {
		keep, err := g.app.autoPick(gen.sessionID, gen.id)
		if err != nil {
			return history // too little to sum up yet: the chat goes as it is
		}
		by.keep = keep
	}
	by.started = func(model string) {
		gen.emit(genEvent{Type: "status", Reason: fmt.Sprintf("Auto compact: %s is summarizing the context", model), Phase: "compacting"})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel // Stop stops the summary too: a model may take a minute or more over it
	if gen.cancelled {
		cancel()
	}
	gen.mu.Unlock()
	var c *Compaction
	var err error
	for _, keep := range by.keeps() {
		if c, err = g.app.compactChatWith(ctx, gen.sessionID, keep, by); err == nil || ctx.Err() != nil {
			break
		}
	}
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		return history // stopped: the reply ends as it starts, and the chat stays whole
	}
	if err != nil {
		if auto {
			gen.addNote(fmt.Sprintf("Auto compact couldn't sum up this chat: %s.", strings.TrimSuffix(err.Error(), ".")))
		} else {
			gen.addNote(fmt.Sprintf("Chimera couldn't compact this chat as you asked: %s.", strings.TrimSuffix(err.Error(), ".")))
		}
		gen.emit(genEvent{Type: "status", Reason: "Sending the chat as it is…"})
		return history
	}
	gen.emit(genEvent{Type: "compacted", Compaction: c})
	gen.addNote(compactedNote(by, c))
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil || len(history) == 0 {
		return history
	}
	h, now := g.app.chatSent(sess, req, change)
	last := history[len(history)-1]
	if sent.Page != "" && !sent.Attach && now.Page != sent.Page && (gen.edit != nil || gen.editAnyway != nil) {
		last.Content = withNotesLine(last.Content, pageNow{Page: sent.Page, Attach: true}.line())
		gen.pageAfter = estimateTokens(sent.Page)
	}
	if n := len(h); n > 0 && h[n-1].Role == "user" {
		h[n-1] = last // the message being answered, as this reply built it
	} else {
		h = append(h, last)
	}
	return h
}

// autoCompact compacts an engine chat by itself once it no longer fits the biggest window its model
// has here (engine_ladder.go): its middle is summed up as the Compact button has it (compact.go), written
// by the engine (by), keeping the newest two exchanges whole, or only the message being answered
// when that's all there is to keep. It gives the chat as the engine is sent it from then on, with
// the message being answered (last) as this reply built it, and the reply's note.
func (g *GenManager) autoCompact(id, genID, engine string, since time.Time) func(ctx context.Context, by compactBy, last ChatMessage) ([]ChatMessage, *Compaction, string, error) {
	return func(ctx context.Context, by compactBy, last ChatMessage) ([]ChatMessage, *Compaction, string, error) {
		by.reply = genID
		var c *Compaction
		var err error
		for _, keep := range by.keeps() {
			if c, err = g.app.compactChatWith(ctx, id, keep, by); err == nil || ctx.Err() != nil {
				break
			}
		}
		if err != nil {
			return nil, nil, "", err
		}
		sess, err := g.app.sessions.Get(id)
		if err != nil {
			return nil, nil, "", err
		}
		h := engineHistoryOf(compactedMessages(sess), g.app.engines.ModelNames(engine), since)
		if n := len(h); n > 0 && h[n-1].Role == "user" {
			h[n-1] = last
		} else {
			h = append(h, last)
		}
		return h, c, compactedNote(by, c), nil
	}
}

// compactedNote is a reply's note on the chat compacted before it: by Auto compact, as asked, or because
// it no longer fit.
func compactedNote(by compactBy, c *Compaction) string {
	why := "This chat no longer fit in the biggest window its model has here, so Chimera had"
	switch {
	case by.auto:
		why = "Auto compact had"
	case by.asked:
		why = "As you asked, Chimera had"
	}
	return fmt.Sprintf("%s %s sum up %s (about %s tokens, now about %s) and sent that in their place. They're all still in the chat: Session → Context shows the summary, and Undo there sends them whole again.",
		why, c.Model, msgSpan(1, c.Upto), fmtNum(c.Before), fmtNum(c.After))
}

// compactNow compacts a chat at once (the Compact button), keeping its newest keep exchanges whole, or
// as many as compactPick says when keep is under 0. In an engine's chat the engine writes the
// summary itself, its thinking off, taking its turn as a reply would (RunWith, CompactOnly), so no
// model in Ollama needs room beside it; in another model's chat, a model in Ollama here does.
func (g *GenManager) compactNow(ctx context.Context, id string, keep int) (*Compaction, error) {
	sess, err := g.app.sessions.Get(id)
	if err != nil {
		return nil, errors.New("no such chat")
	}
	if keep < 0 {
		if keep, err = g.app.compactPick(sess, compactBy{asked: true, manual: true}); err != nil {
			return nil, err
		}
	}
	engine := ""
	if sess.Start != nil {
		engine = sess.Start.Engine
	}
	if _, ok := g.app.engines.Spec(engine); engine == "" || !ok {
		return g.app.compactChatWith(ctx, id, keep, compactBy{asked: true, manual: true, keep: keep})
	}
	msgs := engineHistoryOf(compactedMessages(sess), g.app.engines.ModelNames(engine), time.Time{})
	if len(msgs) == 0 {
		return nil, errors.New("there's nothing to compact yet")
	}
	run := engineRun{Thinking: "off", Folder: sess.Folder, ForceCompact: true, CompactKeep: keep, CompactOnly: true}
	run.Compact = g.autoCompact(id, "", engine, time.Time{})
	var c *Compaction
	ev := g.app.engines.RunWith(ctx, engine, msgs, run, func(e genEvent) {
		if e.Type == "compacted" && e.Compaction != nil {
			c = e.Compaction
		}
	})
	if c != nil {
		return c, nil
	}
	if ev.Error != "" {
		return nil, errors.New(ev.Error)
	}
	return nil, errors.New("the chat couldn't be compacted")
}

// folderMaker makes a chat a folder when an engine's write_file needs one (Nov 29):
// in Documents/Chimera, named after the chat, as Save files and attachments make
// one, kept with the chat, and told to a window following the reply (a "folder"
// event). A folder picked meanwhile is used instead.
func (g *GenManager) folderMaker(gen *generation, sess *Session) func() (string, error) {
	id, chat := sess.ID, &Session{Title: sess.Title, StepOf: sess.StepOf} // as it is now: the reply goes on while sess is changed
	return func() (string, error) {
		made, err := g.app.sessions.NewFolder(chat)
		if err != nil {
			return "", err
		}
		folder := made
		if _, err := g.app.sessions.Edit(id, func(s *Session) {
			if s.Folder == "" {
				s.Folder, s.OwnFolder = made, true
			} else {
				folder = s.Folder
			}
		}); err != nil {
			return "", err
		}
		gen.emit(genEvent{Type: "folder", Reason: folder})
		return folder, nil
	}
}

// modelWrote is what an engine's replies in a chat left in its folder with write_file
// and edit_file: each file's lower-cased path and the sum it had when the last of them
// left it (ToolCall.File and Sum), so write_file knows the model's own files.
func modelWrote(msgs []SessionMessage) map[string]string {
	out := map[string]string{}
	for _, m := range msgs {
		if m.Orchestra != nil { // what its pieces made, before it was written
			for _, p := range m.Orchestra.Pieces {
				for f, sum := range p.Files {
					out[strings.ToLower(f)] = sum
				}
			}
		}
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				if c.File != "" && c.Sum != "" && !c.Error {
					out[strings.ToLower(c.File)] = c.Sum
				}
				for p, sum := range c.Saved { // what its jobs on other computers wrote
					out[strings.ToLower(p)] = sum
				}
			}
		}
	}
	return out
}

// forgetLater drops a finished reply from the ones a window can still follow, once it's in its chat.
func (g *GenManager) forgetLater(gen *generation) {
	time.AfterFunc(2*time.Minute, func() {
		gen.mu.Lock()
		kept := gen.kept
		gen.mu.Unlock()
		if !kept {
			g.forgetLater(gen)
			return
		}
		g.mu.Lock()
		delete(g.gens, gen.id)
		g.mu.Unlock()
	})
}

// savePartial keeps what a reply has written so far in its chat (it stays pending).
// It returns the length saved, and does nothing if that hasn't changed.
func (g *GenManager) savePartial(gen *generation, saved int) int {
	content, thinking, _ := gen.Snapshot()
	rounds := gen.Rounds()
	gen.mu.Lock()
	orchestra := gen.orchestra
	gen.mu.Unlock()
	n := len(content) + len(thinking) + orchestra.weight()
	for _, r := range rounds {
		n += 1 + len(r.Thinking) + len(r.Text) + len(r.Calls)
	}
	if n == saved {
		return saved
	}
	_, err := g.app.sessions.UpdateQuietly(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if m := &s.Messages[i]; m.GenID == gen.id && m.Status == "pending" {
				m.Content, m.Thinking, m.Rounds, m.Orchestra = content, thinking, rounds, orchestra
			}
		}
	})
	if err != nil {
		return saved
	}
	return n
}

// anyLocal says whether a reply is being written on this computer right now (one of its own
// models or an engine).
func (g *GenManager) anyLocal() bool { return g.anyLocalBut(nil) }

// anyLocalBut is anyLocal without the replies skip passes over (nil: none). It's called with a reply's lock held.
func (g *GenManager) anyLocalBut(skip func(gen *generation) bool) bool {
	g.mu.Lock()
	gens := make([]*generation, 0, len(g.gens))
	for _, gen := range g.gens {
		gens = append(gens, gen)
	}
	g.mu.Unlock()
	for _, gen := range gens {
		gen.mu.Lock()
		busy := gen.status == "running" && !gen.part && (gen.meta.Local || (gen.meta.Type == "" && !gen.elsewhere)) // not yet sent anywhere: it may load a model here
		if busy && skip != nil && skip(gen) {
			busy = false
		}
		gen.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}

// usingLocal says whether one of this computer's chats is writing with this Ollama model now. One whose model only waits
// for something to be made isn't: a tool here may need the memory.
func (g *GenManager) usingLocal(model string, except ...string) bool {
	g.mu.Lock()
	gens := make([]*generation, 0, len(g.gens))
	for _, gen := range g.gens {
		gens = append(gens, gen)
	}
	g.mu.Unlock()
	for _, gen := range gens {
		gen.mu.Lock()
		busy := gen.status == "running" && !gen.waits && gen.meta.Local && normModel(gen.meta.Model) == normModel(model) && !slices.Contains(except, gen.id)
		gen.mu.Unlock()
		if busy {
			return true
		}
	}
	return false
}

// attach copies a message's files into its chat's folder (making one when the
// chat has none) and writes what the model is told about them.
func (g *GenManager) attach(sess *Session, user *SessionMessage, atts []chatAttachment, engine string) error {
	if sess.Folder == "" {
		f, err := g.app.sessions.NewFolder(sess)
		if err != nil {
			return fmt.Errorf("couldn't make a folder for this chat's files: %v", err)
		}
		sess.Folder = f
	} else if err := os.MkdirAll(sess.Folder, 0o755); err != nil {
		return fmt.Errorf("couldn't open the chat's folder: %v", err)
	}
	files, err := placeAttachments(g.app.uploadDir(), sess.Folder, atts)
	if err != nil {
		return err
	}
	user.Attached, user.FilesNote = describeAttachmentsWith(sess.Folder, files, g.app.engines.TextBudget(engine), noteExtras{Tools: g.readsFiles(sess, engine)})
	user.AttachedIn = sess.Folder
	return nil
}

// readsFiles says whether the engine's tools read the chat's files: its engines.json entry has
// them on, and the chat isn't one from before tools (which gets none until it's updated). A
// chat's first message starts it, with tools.
func (g *GenManager) readsFiles(sess *Session, engine string) bool {
	spec, ok := g.app.engines.Spec(engine)
	return ok && spec.toolsOn() && (sess.Start != nil || len(sess.Messages) == 0)
}

// engineHistory is the chat as an engine gets it: as chatHistory has it, with each
// reply's thinking and tool rounds and each of your messages' room line, which
// engineMessages sends when the engine has tools (its template then keeps them all,
// so sending them as they first went lets the server keep what it read). Only this
// engine's own replies since the chat had tools keep their thinking and rounds
// (keepsReplyWork): another model's thinking isn't the engine's. A message's line asking
// for the whole page goes with it; one asking for edits doesn't, since each reply goes as
// the chat shows it, with the whole page (page_edit.go).
func engineHistory(msgs []SessionMessage, engineName string, since time.Time) []ChatMessage {
	return engineHistoryOf(msgs, []string{engineName}, since)
}

// engineHistoryOf is engineHistory for an engine named any of names: the versions of its model,
// whose replies are its own work (engine_ladder.go).
func engineHistoryOf(msgs []SessionMessage, names []string, since time.Time) []ChatMessage {
	var out []ChatMessage
	for i, m := range msgs {
		m.Content = runSaid(m)
		m.Rounds = sentRounds(m)
		if i+1 < len(msgs) {
			m.OrchLine = factsLater(m, msgs[i+1], names, since) // where the reply to it doesn't go along, how its facts came out does
		}
		if m.Role == "assistant" && (m.Status == "pending" || m.Status == "error" || m.Content == "" && len(m.Rounds) == 0) {
			continue
		}
		c := ChatMessage{Role: m.Role, Content: m.Content}
		if m.Role == "user" {
			edit := m.EditLine
			if edit == pageEditAsk {
				edit = ""
			}
			c.Content = withNotesLine(withNotesLine(withNotesLine(withNotesLine(withNotesLine(withFilesNote(m.Content, m.FilesNote), sentNotes(m)), m.SkillLine), m.DocsLine), edit), m.OrchLine)
			// The pictures it was shown with (its visual memory's brief's after them), to an engine
			// that sees: the request sends them, or lines in their place (engineMessages).
			if pics := sentPictures(m); m.RoomLine != "" || len(pics) > 0 {
				c.extra = &engineExtra{room: m.RoomLine, pictures: pics}
			}
		} else if keepsReplyWork(m, names, since) {
			c.Thinking = m.Thinking
			if len(m.Rounds) > 0 {
				c.extra = &engineExtra{rounds: m.Rounds}
			}
		} else if m.Content == "" {
			continue // only tool rounds, which don't go (as chatHistory leaves it out)
		}
		out = append(out, c)
	}
	return lastForty(out)
}

// buildHistory is the chat as a long task's planner reads it (hydra.go): your words
// with their files notes, and the replies. Never your notes: Hydra 1.0 was trained
// on its prompts as they are.
func buildHistory(msgs []SessionMessage) []ChatMessage {
	var out []ChatMessage
	for _, m := range msgs {
		m.Content = runSaid(m)
		if m.Role == "assistant" && (m.Status == "pending" || m.Status == "error" || m.Content == "") {
			continue
		}
		content := m.Content
		if m.Role == "user" {
			content = withFilesNote(content, m.FilesNote)
		}
		out = append(out, ChatMessage{Role: m.Role, Content: content})
	}
	if len(out) > 40 {
		out = out[len(out)-40:]
	}
	return out
}

// chatHistory is the chat as a chat model gets it: buildHistory's, with the line
// each of your messages went with when your notes had changed, and the skills
// Chimera gave it. It's what a chat from before notes gets (chatHistoryFor with no start).
func chatHistory(msgs []SessionMessage) []ChatMessage { return chatHistoryFor(msgs, nil) }

// chatSent is a chat as a chat model gets it (on Ollama, here or on another computer): the system
// note it starts with, if any, then its messages (chatHistoryPage), for a message sent as req;
// change says the message asks for edits to the chat's page, and the page it goes with is given
// (page_edit.go).
func (a *App) chatSent(sess *Session, req chatReq, change bool) ([]ChatMessage, pageNow) {
	sent := compactedMessages(sess)
	history, page := chatHistoryPage(sent, sess.Start, change)
	if sys := chatSystemNoteHeads(sess.Start, a.chatPicturesOn(sess, req), hasHeadReply(sent)); sys != "" {
		history = append([]ChatMessage{{Role: "system", Content: sys}}, history...)
	}
	return history, page
}

// chatHistoryFor is chatHistory for a chat with this start: in a chat that has one, a Head's
// reply isn't a turn of the model's own but Chimera's line after the message it answered
// (headReplyLine). A chat from before notes (no start) gets what it always got. In a chat with
// edits to its page it's as chatHistoryPage says (page_edit.go).
func chatHistoryFor(msgs []SessionMessage, st *ChatStart) []ChatMessage {
	out, _ := chatHistoryPage(msgs, st, false)
	return out
}

// lastForty is the last 40 messages, starting with one of yours: a chat sent
// starting with a reply is one DeepSeek's template renders wrong.
func lastForty(out []ChatMessage) []ChatMessage {
	if len(out) > 40 {
		out = out[len(out)-40:]
		for len(out) > 0 && out[0].Role != "user" {
			out = out[1:]
		}
	}
	return out
}

func (gen *generation) emit(ev genEvent) {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	ev.GenID = gen.id
	switch ev.Type {
	case "assigned":
		gen.meta = ev
		gen.statusMsg, gen.fraction, gen.statusPh = "", 0, "" // what was looked at before is over: a window that comes later said so all the while it was written
		if gen.run != "" && gen.onStep != nil {
			gen.onStep(ev)
		}
	case "note":
		gen.note = ev.Reason
	case "delta":
		if ev.Thinking != "" && gen.thinkAt.IsZero() {
			gen.thinkAt = time.Now()
		}
		if ev.Content != "" && gen.content.Len() == 0 && !gen.thinkAt.IsZero() {
			gen.thought = time.Since(gen.thinkAt).Seconds()
			gen.statusCan = false
		}
		gen.content.WriteString(ev.Content)
		gen.thinking.WriteString(ev.Thinking)
	case "replay":
		gen.content.Reset()
		gen.thinking.Reset()
		gen.content.WriteString(ev.Content)
		gen.thinking.WriteString(ev.Thinking)
		if ev.Content+ev.Thinking == "" { // it's written anew (engine_places.go), its thinking too
			gen.thinkAt, gen.thought = time.Time{}, 0
		}
	case "round":
		// What it wrote before its tool calls goes with them; it starts afresh after.
		if ev.Round != nil {
			gen.rounds = append(gen.rounds, *ev.Round)
		}
		gen.content.Reset()
		gen.thinking.Reset()
		gen.thinkAt, gen.thought = time.Time{}, 0
		gen.helpers.asking = nil // its calls say what came of them
	case "room":
		gen.roomLine = ev.Reason
	case "page_check":
		gen.pageCheck = ev.PageCheck
	case "pictures":
		gen.pictures = ev.Pictures
	case "twins":
		gen.twins = ev.Twins
	case "orchestra":
		gen.orchestra = ev.Orchestra
	case "requeued":
		gen.content.Reset()
		gen.thinking.Reset()
		gen.thinkAt, gen.thought = time.Time{}, 0
		gen.meta = genEvent{}
		gen.statusMsg, gen.fraction, gen.statusPh = "", 0, ""
	case "plugin":
		gen.plugin, gen.pluginName = ev.Plugin, ev.Model
	case "status":
		if ev.Ask == nil { // askStatus isn't what the reply does
			gen.statusMsg, gen.fraction, gen.statusPh, gen.statusCan = ev.Reason, ev.Fraction, ev.Phase, ev.CanAnswer
		}
	case "assets":
		gen.assetsMsg, gen.assetsFrac = ev.Reason, ev.Fraction
	case "jobs":
		gen.helpers.jobs = ev
	case "asking":
		gen.helpers.asking = withAsking(gen.helpers.asking, ev)
	case "makers":
		gen.helpers.makers = ev.Makers
	case "file":
		if ev.File != nil {
			gen.files = append(gen.files, *ev.File)
		}
	case "done", "error", "cancelled":
		ev.HydraWhy = gen.hydra
		e := ev
		gen.final = &e
		gen.status = ev.Type
	}
	for ch := range gen.subs {
		select {
		case ch <- ev:
		default:
			close(ch)
			delete(gen.subs, ch)
		}
	}
	if gen.final != nil {
		for ch := range gen.subs {
			close(ch)
		}
		gen.subs = map[chan genEvent]struct{}{}
	}
}

// Subscribe returns past events (so a reopened window catches up) and a
// channel of new ones. The channel is nil if the reply is already finished.
func (gen *generation) Subscribe() ([]genEvent, chan genEvent) {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	replay := []genEvent{{Type: "started", GenID: gen.id, SessionID: gen.sessionID, Undos: gen.undos}}
	if gen.plugin != "" {
		replay = append(replay, genEvent{Type: "plugin", GenID: gen.id, Plugin: gen.plugin, Model: gen.pluginName})
	}
	if gen.note != "" {
		replay = append(replay, genEvent{Type: "note", GenID: gen.id, Reason: gen.note})
	}
	if gen.meta.Type != "" {
		replay = append(replay, gen.meta)
	}
	if gen.statusMsg != "" && gen.final == nil {
		replay = append(replay, genEvent{Type: "status", GenID: gen.id, Reason: gen.statusMsg, Fraction: gen.fraction, Phase: gen.statusPh, CanAnswer: gen.statusCan})
	}
	if gen.assetsMsg != "" && gen.final == nil {
		replay = append(replay, genEvent{Type: "assets", GenID: gen.id, Reason: gen.assetsMsg, Fraction: gen.assetsFrac})
	}
	for i := range gen.files {
		replay = append(replay, genEvent{Type: "file", GenID: gen.id, File: &gen.files[i]})
	}
	if len(gen.rounds) > 0 {
		replay = append(replay, genEvent{Type: "rounds", GenID: gen.id, Rounds: append([]ToolRound(nil), gen.rounds...)})
	}
	if gen.helpers.jobs.Reason != "" && gen.final == nil {
		replay = append(replay, gen.helpers.jobs)
	}
	if gen.final == nil {
		replay = append(replay, gen.helpers.asking...)
	}
	if len(gen.helpers.makers) > 0 {
		replay = append(replay, genEvent{Type: "makers", GenID: gen.id, Makers: gen.helpers.makers})
	}
	if gen.ask != nil && gen.final == nil {
		replay = append(replay, askStatus(&gen.ask.ask), genEvent{Type: "ask", GenID: gen.id, Ask: &gen.ask.ask})
	}
	if gen.content.Len() > 0 || gen.thinking.Len() > 0 {
		d := genEvent{Type: "delta", GenID: gen.id, Content: gen.content.String(), Thinking: gen.thinking.String()}
		if !gen.thinkAt.IsZero() {
			d.ThinkAt, d.ThinkSecs = gen.thinkAt.Format(time.RFC3339Nano), gen.thought
		}
		replay = append(replay, d)
	}
	if gen.pageCheck != nil {
		replay = append(replay, genEvent{Type: "page_check", GenID: gen.id, PageCheck: gen.pageCheck})
	}
	if len(gen.pictures) > 0 {
		replay = append(replay, genEvent{Type: "pictures", GenID: gen.id, Pictures: append([]ReplyPicture(nil), gen.pictures...)})
	}
	if gen.twins != nil {
		replay = append(replay, genEvent{Type: "twins", GenID: gen.id, Twins: gen.twins})
	}
	if gen.orchestra != nil {
		replay = append(replay, genEvent{Type: "orchestra", GenID: gen.id, Orchestra: gen.orchestra})
	}
	if gen.final != nil {
		return append(replay, *gen.final), nil
	}
	ch := make(chan genEvent, 4096)
	gen.subs[ch] = struct{}{}
	return replay, ch
}

func (gen *generation) Unsubscribe(ch chan genEvent) {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	delete(gen.subs, ch)
}

func (gen *generation) Snapshot() (content, thinking string, meta genEvent) {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	return gen.content.String(), gen.thinking.String(), gen.meta
}

// Rounds is an engine reply's tool rounds so far.
func (gen *generation) Rounds() []ToolRound {
	gen.mu.Lock()
	defer gen.mu.Unlock()
	return append([]ToolRound(nil), gen.rounds...)
}

func (g *GenManager) Cancel(id string) error {
	gen := g.Get(id)
	if gen == nil {
		return errors.New("that reply already finished")
	}
	gen.mu.Lock()
	gen.cancelled = true
	if gen.final != nil && gen.final.Hydra { // it has just become a run
		gen.mu.Unlock()
		return g.app.stopRun(gen.sessionID)
	}
	fn := gen.cancelFn
	stepID := gen.stepID
	if gen.stepOver {
		stepID = "" // the hub says yes to calling off a step that's over, and nothing would stop here
	}
	gen.mu.Unlock()
	if stepID != "" {
		if c, err := g.app.node.client(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := c.Cancel(ctx, stepID); err == nil {
				return nil
			}
		}
	}
	if fn != nil {
		fn()
	}
	return nil
}

func (g *GenManager) run(gen *generation, req chatReq, history []ChatMessage) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far (while an engine gave way, say)
		cancel()
	}
	gen.mu.Unlock()
	if gen.tools != nil { // the model picked for it as the message was taken
		req.Model, req.Here, req.Target = gen.tools.model, true, ""
	}
	// Pictures (ollama_pictures.go): those attached to this message are readied once, as copies
	// for a model that sees or a vision model's lines for one that doesn't; then the chat's go
	// with it as Ollama takes them, or a line in their place. The visual memory's pictures go only
	// to a model its brief makes pictures for (vmc_chat_brief.go).
	history = g.app.briefPicturesFor(history, req)
	var route pictureRoute
	gen.mu.Lock()
	pics := gen.pics
	gen.pics = nil
	gen.mu.Unlock()
	if pics != nil || hasChatPictures(history) {
		route = g.app.picturesRoute(req)
	}
	if pics != nil && pics.told && !route.sees {
		pics = nil // a model that doesn't see was told of them already
	}
	if pics != nil {
		pics.show, pics.describe, pics.to = route.sees, !route.sees, route.model
		if gen.tools != nil && gen.tools.noPics {
			pics.show, pics.describe = false, false
		}
		note, files := g.prepAttachments(ctx, gen, gen.toolEngine(), *pics)
		if note != "" && len(history) > 0 {
			history[len(history)-1].Content = pics.with(history[len(history)-1].Content, note)
		}
		if p := shownPictures(files); len(p) > 0 && len(history) > 0 {
			history[len(history)-1].extra = shownWith(history[len(history)-1], p)
		}
		if route.why != "" && ctx.Err() == nil && (gen.tools == nil || !gen.tools.noPics && pictureAmong(files)) {
			gen.addNote(picturesAsWords(route.why, files))
		}
	} else if route.why != "" && hasChatPictures(history) && gen.tools == nil {
		gen.addNote("The chat's earlier pictures didn't go with it: " + route.why + ".")
	}
	if ctx.Err() != nil {
		gen.emit(genEvent{Type: "cancelled", Local: true})
		g.saveResult(gen)
		g.forgetLater(gen)
		return
	}
	history, room := g.applySkills(ctx, gen, gen.skills, history, req)
	docHits := 0
	if gen.edit == nil { // a change to the page is about the page, and its edit line goes last
		var webHits int
		history, docHits = g.applyDocs(ctx, gen, history, req) // the chat's documents (docs_chat.go)
		history, webHits = g.applyWeb(ctx, gen, history, req)  // and the web (web_chat.go), numbered after them
		docHits += webHits
		if gen.tools != nil && webHits > 0 { // its tools ask as in any chat that has read the web
			gen.tools.run.ReadWeb = true
		}
	}
	if ctx.Err() != nil {
		gen.emit(genEvent{Type: "cancelled", Local: true})
		g.saveResult(gen)
		g.forgetLater(gen)
		return
	}
	if room == 0 && (len(gen.skillNames) > 0 || gen.edit != nil || gen.editAnyway != nil || gen.pageAfter > 0) {
		// a later reply in a chat that had a skill, or one asked to change the page or asked for
		// the whole page if it does, may write the page again (edits that don't fit end in the
		// whole page)
		room = max(pageRoom(history), gen.pageAfter)
	}
	room = max(room, gen.minRoom)
	// room: rewriting a skill's template, or the page. Think, NoShift and the longest reply
	// in Settings: chat_think.go. Edits go with thinking off on a 12B or bigger (page_edit.go),
	// in the window the chat's other replies have, so the model isn't loaded again for them.
	cfg := g.app.config()
	picTokens := 0
	if hasChatPictures(history) && gen.tools == nil {
		history, picTokens = ollamaPictures(history, newPicLoader(g.app.picturesOf(gen.sessionID)), route.sees)
	}
	need := chatTokens(history) + 2048 + room + picTokens
	for _, job := range []*pageEditJob{gen.edit, gen.editAnyway} {
		if job != nil {
			job.need, job.alone = need, historyTokens(pageAlone(history, job.base))+2048+estimateTokens(job.base)+picTokens
		}
	}
	if gen.edit != nil {
		history, need = g.fitEdits(gen, req, history, need, picTokens)
	}
	sreq := submitReq{Model: req.Model, Target: req.Target, Private: req.Private, Messages: history,
		NeedCtx: need + g.app.thinkingRoom(req, need), Think: g.app.chatThink(req), NoShift: true, offline: req.Offline,
		TaskWork: req.plain, // a step of a big job: the owner's other computers connect for it (Settings, Lending)
		Person:   !gen.led}  // (nobody sits in front of a run's step: whoever leads that has the next one ready)
	if route.sees && req.Model == "" && stepImages(history) {
		sreq.NeedCaps = []string{"vision"} // Best available: a model that sees
	}
	if gen.edit != nil {
		sreq.Think = gen.edit.think
	}
	if cfg.ReplyMax > 0 {
		sreq.Options = map[string]any{"num_predict": cfg.ReplyMax}
	}
	short := req.Step != nil && req.Step.Tokens > 0 // whoever leads its run says how long it may be (long_run.go)
	if short {
		sreq.Options = map[string]any{"num_predict": req.Step.Tokens}
	}
	// Pictures it asks for in its words are looked for as it writes them (web_pictures.go).
	finder := g.newPicFinder(ctx, gen, req)
	emit := finder.watch(gen.emit)
	// A request goes here or through the network; a pick-up's go to the model that answered,
	// where it answered (pickup.go).
	gen.thinksHere(req) // and its thinking ends in writing (think_enough.go)
	ask := func(r submitReq, local bool, emit func(genEvent)) genEvent {
		return g.promptThinking(ctx, gen, r, local, emit)
	}
	var final genEvent
	if gen.tools != nil { // in rounds, with its tools
		final = g.runTools(ctx, gen, history, emit)
	} else {
		final = ask(sreq, req.Offline || req.Here && req.Model != "" || route.local && stepImages(history), emit)
		final = g.pickUp(ctx, gen, sreq, final, emit, ask) // a reply that filled its window while still thinking goes on
	}
	gen.mu.Lock()
	gen.stepOver = true
	gen.mu.Unlock()
	finder.finish(final)
	// Characters it asked for are made before it's done, and Chimera's message about them
	// and the next reply follow it (characters.go).
	var next *followUp
	asked := false
	if final.Type == "done" && ctx.Err() == nil {
		if next, asked = g.assetsFor(ctx, gen, req); asked && ctx.Err() != nil {
			final.Type, next = "cancelled", nil
		}
	}
	// Edits sent for a message that didn't ask for them go into the page as it stands now all the
	// same: they were kept as written, and the next change went into the page without them (the
	// review, Dec 3).
	if final.Type == "done" && gen.edit == nil && gen.editAnyway != nil && ctx.Err() == nil {
		if content, _, _ := gen.Snapshot(); editsInstead(content, gen.editAnyway.label) {
			gen.mu.Lock()
			gen.edit = gen.editAnyway
			gen.mu.Unlock()
		}
	}
	// Edits to the page go into it, or the whole page is asked for (page_edit.go); also in a reply
	// that asked for things to be made, whose edits were lost when nothing was (the review, Dec 3).
	// When something was, Chimera's next message asks for the whole game with it.
	if final.Type == "done" && gen.edit != nil && ctx.Err() == nil {
		final = g.applyPageEdits(ctx, gen, req, sreq, final, next != nil)
	}
	// Stopped before its edits went into the page (Stop as the step that wrote them finished, which
	// the hub had done): it's kept as stopped, and says so. It was kept as a finished reply of raw
	// edits, with no note, and later turns showed it to the model as if they had gone in (Dec 4).
	job := gen.edit
	if job == nil {
		job = gen.editAnyway
	}
	if final.Type == "done" && ctx.Err() != nil && job != nil {
		if content, _, _ := gen.Snapshot(); editsInstead(content, job.label) {
			final.Type = "cancelled"
			gen.addNote("Stopped before its edits went into the page, so the page stays as it was.")
		}
	}
	if final.Type == "done" && ctx.Err() == nil {
		g.mendReplySlips(gen) // "#2b3category", a clock asked twice (colour_slips.go, page_clock.go)
	}
	// A whole page in the reply is played before the reply is done (page_play.go): from a skill
	// or not (on Dec 8 a game written from scratch died as it started, and nothing said so), if
	// it runs code (runsCode) or a line of backticks in it cut it short; not one in a reply that
	// asked for things to be made, which it needs. Engines check their own (check_page): their
	// replies don't come here.
	if final.Type == "done" && !asked && ctx.Err() == nil {
		g.playReply(ctx, gen)
		// Then Remus goes over it and Romulus puts right what he finds, in turns (twins.go); a reply with tools
		// had them before it ended.
		if req.Twins && gen.tools == nil && final.DoneReason != "length" && ctx.Err() == nil {
			g.twinTurns(ctx, gen, req, sreq)
		}
		if req.Hydra && final.DoneReason != "length" && ctx.Err() == nil { // hydra_tried.go
			mend := g.mendsReply(gen, req, sreq)
			if gen.tools != nil {
				mend = g.mendsBeside(gen.tools.engine, "on", history)
			}
			g.tryReply(ctx, gen, req.Better, mend)
		}
	}
	if final.Type == "done" && docHits > 0 {
		content, _, _ := gen.Snapshot()
		if _, unknown := docCites(content, docHits); len(unknown) > 0 {
			gen.addNote(docsCiteNote(unknown, docHits))
		}
	}
	if final.Type == "done" && final.DoneReason == "length" && !short && gen.tools == nil && (gen.edit == nil || !gen.edit.kept) { // edits kept say why themselves
		content, _, _ := gen.Snapshot()
		if final.Circles {
			gen.addNote(circlesNote)
		} else {
			gen.addNote(cutNote(strings.TrimSpace(content) == "", cfg.ReplyMax, final.Tokens))
		}
	}
	if next != nil {
		g.startNext(gen, final, next)
	} else {
		gen.emit(final)
		g.saveResult(gen)
	}
	g.forgetLater(gen)
}

// playReply plays the page a finished reply holds, if it runs code or was cut short (page_play.go), and says how that
// went: nil when there's none to play, or it was stopped.
func (g *GenManager) playReply(ctx context.Context, gen *generation) *PageCheck {
	content, _, _ := gen.Snapshot()
	page, ok := pageInReply(content)
	if !ok || !runsCode(page) && !fenceInPage(content, page) {
		return nil
	}
	gen.mu.Lock()
	pieces := gen.orchestra
	gen.mu.Unlock()
	folder, read := "", []SessionMessage{{Rounds: gen.Rounds(), Orchestra: pieces}} // what this reply read with its tools, and the chat before it
	asked, game := "", false
	if s, err := g.app.sessions.Get(gen.sessionID); err == nil {
		folder, read = s.Folder, append(read, s.Messages...)
		for _, m := range s.Messages { // but for what Ask it to fix that said, which names what Chimera saw
			if m.Role == "user" && m.By == "" && !asksForFix(m.Content) {
				asked += m.Content + "\n"
			}
		}
		game = g.app.gameChat(s)
	}
	web, past := readTheWeb(read), readPast(read) // played off the internet then (web_guard.go)
	gen.emit(genEvent{Type: "status", Reason: "Playing the page it wrote in a hidden Chrome…"})
	pc := playPage(ctx, page, folder, web || past)
	if past && !web {
		pc.HeldFor = "files"
	}
	if !game { // a player's camera goes everywhere
		pc.missed(asked)
	}
	if fenceInPage(content, page) && pc.Why == "" {
		pc.OK, pc.Problems = false, append([]string{fenceInPageProblem(page)}, pc.Problems...)
	}
	if ctx.Err() != nil {
		return nil
	}
	pc.Skills = gen.skillNames
	gen.emit(genEvent{Type: "page_check", PageCheck: &pc})
	return &pc
}

// startNext saves a finished reply with Chimera's message after it and the reply to that,
// then tells the window, which follows the new one, and writes it.
func (g *GenManager) startNext(gen *generation, final genEvent, next *followUp) {
	final.Next = next.gen.id
	gen.mu.Lock()
	final.GenID = gen.id
	gen.final = &final // saved before anyone is told, so the next reply is there to follow
	gen.mu.Unlock()
	g.mu.Lock()
	g.gens[next.gen.id] = next.gen
	g.mu.Unlock()
	g.saveResult(gen, next.user, next.reply)
	gen.emit(final)
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		next.gen.emit(genEvent{Type: "error", Error: err.Error()})
		g.saveResult(next.gen)
		g.forgetLater(next.gen)
		return
	}
	msgs := compactedMessages(sess)
	history, sent := g.app.chatSent(sess, next.req, false)
	if n := len(history) - 1; sent.Attach && n >= 0 && history[n].Role == "user" { // the page as it stands now (page_edit.go)
		history[n].Content = withNotesLine(history[n].Content, sent.line())
		next.gen.pageAfter = estimateTokens(sent.Page)
	}
	if sent.OnePage && sent.Page != "" { // edits sent for the whole game go into that page (page_edit.go)
		next.gen.editAnyway = &pageEditJob{base: sent.Page, label: pageLabel(msgs[sent.At].Content), others: sent.Others}
	}
	next.gen.minRoom = skillRoom(sess.Messages)
	go g.run(next.gen, next.req, history)
}

// saveAgainIn is how long a finished reply whose chat couldn't be written waits before it's tried again.
var saveAgainIn = 5 * time.Second

// saveResult writes a finished reply into its chat; then are added after it. When the chat can't be written (a full
// disk) it's tried again until it can: a window has the reply from gen meanwhile, and quitting asks first (writing).
func (g *GenManager) saveResult(gen *generation, then ...SessionMessage) {
	gen.mu.Lock()
	again := gen.unsaved != nil
	content, thinking, meta, note := gen.content.String(), gen.thinking.String(), gen.meta, gen.note
	files, plugin, stepID, hydra := append([]SessionFile(nil), gen.files...), gen.plugin, gen.stepID, gen.hydra
	rounds, roomLine, pageCheck := append([]ToolRound(nil), gen.rounds...), gen.roomLine, gen.pageCheck
	pictures, drawn, jobs, makers := append([]ReplyPicture(nil), gen.pictures...), gen.drawn, gen.jobs, atRest(gen.helpers.makers)
	surface := gen.surface
	pair, orchestra := gen.twins, gen.orchestra
	if pair != nil && pair.Over == "" { // it ended while they were at it
		cut := *pair
		cut.Doing, cut.Over = "", "stopped"
		pair = &cut
	}
	var edit pageEditJob
	if gen.edit != nil {
		edit = *gen.edit
	}
	final := genEvent{Type: "error", Error: "stopped"}
	if gen.final != nil {
		final = *gen.final
	}
	gen.mu.Unlock()
	ended := time.Now()
	saved, err := g.app.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			m := &s.Messages[i]
			if m.GenID != gen.id {
				continue
			}
			if roomLine != "" && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].RoomLine = roomLine // later turns send it as it went (engineHistory)
			}
			if gen.webNone && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].WebNone = true
			}
			// Edits that went into the page are what later turns send of it; a message answered
			// with the whole page is sent asking for one, so the model isn't shown answering a
			// request for edits with a page (page_edit.go).
			m.Edits, m.EditsFailed = edit.edits, edit.failed
			if edit.whole && i > 0 && s.Messages[i-1].Role == "user" && s.Messages[i-1].EditLine == pageEditAsk {
				s.Messages[i-1].EditLine = pageWholeAsk
			}
			m.Content = content
			m.Thinking = thinking
			m.Rounds = rounds
			m.PageCheck = pageCheck
			m.Pictures = pictures
			m.Twins = pair
			m.Orchestra = orchestra
			m.Makers = makers
			if i > 0 && len(s.Messages[i-1].DocHits) > 0 {
				m.Cites, _ = docCites(content, len(s.Messages[i-1].DocHits))
			}
			m.Files, m.Plugin, m.Drawn, m.Surface = files, plugin, drawn, surface
			if plugin != "" {
				m.StepID = stepID
			}
			if meta.Model != "" {
				m.Model = meta.Model
			}
			m.Device, m.Owner, m.Local, m.Note = meta.DeviceName, meta.Owner, meta.Local, note
			m.Hydra = hydra
			m.Tokens, m.TokPerSec, m.Credits, m.Free = final.Tokens, final.TokPerSec, final.Credits, final.Free
			m.ThinkSecs, m.WaitSecs, m.Cut = final.ThinkSecs, final.WaitSecs, final.DoneReason == "length" && !final.Circles
			if final.PromptTokens > 0 {
				m.PromptTokens = final.PromptTokens
			}
			m.LeftOut, m.Compacted = final.LeftOut, final.Compacted
			m.At = ended
			switch final.Type {
			case "done":
				m.Status = ""
			case "cancelled":
				m.Status = "cancelled"
			default:
				m.Status, m.Error = "error", final.Error
			}
			if !again {
				g.vmcSnapAfterReply(s, i) // a chat with a visual memory pictures what the reply changed (vmc_chat.go)
			}
			if jobs {
				m.JobsReply = gen.id // written again, it takes its jobs with it (dropJobs)
			}
			m.GenID = ""
		}
		s.Messages = append(s.Messages, then...)
	})
	if err != nil && !again {
		log.Printf("saving chat %s: %v", gen.sessionID, err)
	}
	gen.mu.Lock()
	gen.unsaved = nil
	if notWritten(err) && !errors.Is(err, os.ErrNotExist) {
		gen.unsaved = err
		time.AfterFunc(saveAgainIn, func() { g.saveResult(gen, then...) })
	}
	gen.kept = gen.unsaved == nil
	gen.mu.Unlock()
	if gen.run != "" && err == nil {
		if i := slices.IndexFunc(saved.Messages, func(m SessionMessage) bool { return m.Role == "assistant" && m.At.Equal(ended) }); i >= 0 {
			g.app.stepEnds(gen.run, gen.sessionID, saved.Messages[i])
		}
	}
	g.app.notify()
}

// StopAll stops every reply being written, as Chimera quits, and waits a moment for each to be in
// its chat with what it has so far. (Until 1.3.0 a reply from Ollama or the network lost its words
// when Chimera quit: only an engine's were kept as it went.)
func (g *GenManager) StopAll(wait time.Duration) {
	g.mu.Lock()
	var going []*generation
	for _, gen := range g.gens {
		gen.mu.Lock()
		if gen.status == "running" || !gen.kept {
			going = append(going, gen)
		}
		gen.mu.Unlock()
	}
	g.mu.Unlock()
	for _, gen := range going {
		g.savePartial(gen, -1) // first: whatever comes next, the chat has this much
		gen.mu.Lock()
		gen.cancelled = true
		stop := gen.cancelFn
		gen.mu.Unlock()
		if stop != nil {
			stop()
		}
	}
	for end := time.Now().Add(wait); len(going) > 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		going = slices.DeleteFunc(going, func(gen *generation) bool {
			gen.mu.Lock()
			defer gen.mu.Unlock()
			return gen.status != "running" && gen.kept
		})
	}
}

// runWordsOrHead answers a message made of words: with a Head when one is the
// right tool for it (see headForText), otherwise with a model as usual. When the
// reply before was a picture a Head made (lastPic), the words may ask to change it
// ("add a goblin driving") or to make something from it ("turn it into a 3D model",
// "make it a video", "as an SVG please"): then that picture goes to a Head that does that
// (headForEdit), the same as if it had been attached. A song a Head made (lastSong)
// goes the same way to a Head that changes songs ("add a rap vocal", song_above.go).
func (g *GenManager) runWordsOrHead(gen *generation, req chatReq, text string, history []ChatMessage, lastPic *SessionFile, lastWords string, lastSong *SessionFile) {
	ctx, cancel := context.WithCancel(context.Background())
	gen.mu.Lock()
	gen.cancelFn = cancel
	if gen.cancelled { // stopped before it got this far (while an engine gave way, say)
		cancel()
	}
	gen.mu.Unlock()
	ctx = gen.gateTime(ctx)
	if lastPic != nil {
		if data, err := os.ReadFile(g.app.sessions.FilePath(gen.sessionID, lastPic.ID)); err == nil {
			if choice := g.app.headForEdit(ctx, text, lastPic.MIME, req.pluginScope(), lastWords != ""); choice != nil {
				words, pic, picData := g.pictureAbove(ctx, gen, choice, text, lastPic, data, lastWords)
				cancel()
				g.runPlugin(gen, req, words, pic, picData, choice)
				return
			}
		}
	}
	if lastSong != nil {
		if song, data, choice := g.songForHead(ctx, gen, req, text, lastSong); choice != nil {
			cancel()
			g.runPlugin(gen, req, text, song, data, choice)
			return
		}
	}
	choice := g.app.headForText(ctx, text, req.pluginScope())
	cancel()
	if choice == nil {
		g.run(gen, req, history)
		return
	}
	g.runPlugin(gen, req, text, nil, nil, choice)
}
