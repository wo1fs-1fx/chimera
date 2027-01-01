package main

// Compacting a chat (Session → Context; the roadmap's 2.4, "shorten by hand", Nov 27, the user's
// ask). What's sent to the model gets shorter; the whole chat stays on the page and in its file.
// The chat's first message and its newest exchanges go as they are, and the messages between go
// as one summary, written under Hermes's headings by the chat's engine itself or, for another
// model's chat, by a model in this computer's Ollama, followed by the person's own words from that
// part, kept word for word. A summary that fails is never used, and Undo sends the whole chat again.
//
// It's a button and a switch (the user's ask, Dec 22 2026: "all we need is a 'compact' button to
// compact the chat whenever with just a click; then an 'auto compact' feature that allows chats to get
// compacted after a set amount of chats"). Compact does it at once, picking by itself how much stays
// whole (compactPick). Auto compact does it before the person's next message each time as many of
// theirs as they set have been answered (Session.CompactEvery, sinceCompacted).

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Compaction is a chat's summary of its middle: messages[1:Upto] go to the model as it.
type Compaction struct {
	Upto    int       `json:"upto"`
	Summary string    `json:"summary"`        // the model's summary
	Asks    string    `json:"asks,omitempty"` // the person's own messages in that part, newest first
	Model   string    `json:"model"`
	At      time.Time `json:"at"`
	Before  int       `json:"before"` // what those messages took, in tokens as Chimera counts
	After   int       `json:"after"`  // what the summary takes
	// Len is how many messages the chat had then, the one being answered not counted: Auto compact
	// counts the person's messages from here.
	Len int `json:"len,omitempty"`
}

const (
	compactKeepDefault = 2      // newest exchanges kept whole
	compactReadMax     = 72_000 // characters of the chat the summarizer reads (about 24K tokens)
	compactMsgMax      = 8_000  // characters of one message it reads
	compactJobsMax     = 3_000  // of which what its jobs on other computers gave back (engine_tools_jobs.go)
	compactAsksMax     = 6_000  // characters of the person's own words kept with it
	compactWords       = 900    // the summary's length, about
)

// text is what the model gets in place of the compacted messages.
func (c *Compaction) text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Chimera: to save room, messages 2 to %d of this chat were shortened to the summary below, written by %s on %s. It's background: the person's newest message is the one to answer.]\n\n%s",
		c.Upto, c.Model, c.At.Format("Jan 2, 15:04"), strings.TrimSpace(c.Summary))
	if c.Asks != "" {
		b.WriteString("\n\n## The person's own messages in that part, newest first\n\n")
		b.WriteString(c.Asks)
	}
	return b.String()
}

// compactedMessages is what's sent of a chat: with a compaction, its first message, then the
// summary in place of messages[1:Upto] (as the model's turn, so the turns still alternate),
// then messages[Upto:] as they are. The visual memory's briefs of the messages from before the
// compaction go no more (briefAfter): the next message's brief covers them.
func compactedMessages(sess *Session) []SessionMessage {
	c := sess.Compact
	if c == nil || c.Upto < 2 || c.Upto > len(sess.Messages) {
		return withoutTaken(sess.Messages)
	}
	out := make([]SessionMessage, 0, len(sess.Messages)-c.Upto+2)
	out = append(out, sess.Messages[0], SessionMessage{Role: "assistant", Content: c.text(), At: c.At})
	out = append(out, sess.Messages[c.Upto:]...)
	for i := range out {
		out[i] = briefAfter(c, out[i])
	}
	out[0].OrchLine = "" // what pieces gave for its answer is in the summary, with the answer (compactTranscript)
	return withoutTaken(out)
}

// withoutTaken is a chat without what a tool took and a model then did (chatReq.ByModel): the message as it went to the tool, and
// the tool's reply. The model is told of any other such reply that it can't make that itself (chatHeadsNote), and with it here
// it would have said so of the very thing it was asked to do.
func withoutTaken(msgs []SessionMessage) []SessionMessage {
	if !slices.ContainsFunc(msgs, func(m SessionMessage) bool { return m.Again }) {
		return msgs
	}
	out := make([]SessionMessage, 0, len(msgs))
	for _, m := range msgs {
		if m.Again && takenByTool(out) {
			out = out[:len(out)-2]
		}
		out = append(out, m)
	}
	return out
}

// takenByTool says whether a chat's last message went to a tool (a Head).
func takenByTool(msgs []SessionMessage) bool {
	n := len(msgs)
	return n >= 2 && msgs[n-1].Role == "assistant" && msgs[n-1].Plugin != "" && msgs[n-2].Role == "user"
}

const compactPrompt = `You summarize the middle of a chat between a person and an AI model, so the chat can go on with less text. The chat's first message and its newest messages are kept as they are; you get what lies between.

Write the summary under these headings, in this order, and leave out a heading with nothing under it:

## Goal
## Constraints and preferences
## Completed actions
## Active state
## Blocked
## Key decisions
## Errors and fixes
## Resolved questions
## Relevant files
## Critical context
## Unverified

Rules:
- Begin with the person's latest ask that isn't finished yet.
- Copy names, numbers, file paths, commands and error messages exactly.
- Write finished work in the past tense. Under Completed actions, say what was done, where, and what came of it.
- Under Key decisions, say why each was made.
- Under Unverified, put each claim that was never checked, with what it rests on. Never turn a guess into a fact.
- For code, say what each file or block is for and its main names and settings; don't copy whole files.
- Plain Markdown, no preamble and no closing remarks. At most about %d words.`

var fenceRe = regexp.MustCompile("(?s)```([^\\n`]*)\\n(.*?)```")

// shortenForSummary cuts a long message for the summarizer: long code blocks to their first
// and last lines, and the whole to its head and tail.
func shortenForSummary(s string, max int) string {
	s = fenceRe.ReplaceAllStringFunc(s, func(block string) string {
		m := fenceRe.FindStringSubmatch(block)
		lines := strings.Split(strings.TrimRight(m[2], "\n"), "\n")
		if len(lines) <= 40 {
			return block
		}
		return "```" + m[1] + "\n" + strings.Join(lines[:18], "\n") + fmt.Sprintf("\n[… %d lines left out here …]\n", len(lines)-24) + strings.Join(lines[len(lines)-6:], "\n") + "\n```"
	})
	if r := []rune(s); len(r) > max {
		head, tail := max*3/4, max/4
		s = string(r[:head]) + fmt.Sprintf("\n[… %s characters left out here …]\n", fmtNum(len(r)-head-tail)) + string(r[len(r)-tail:])
	}
	return s
}

// compactTranscript is what the summarizer reads: the earlier summary, if the chat was
// compacted before, then the messages in order, newest kept fullest. Older ones past the
// budget (characters) shrink to their first line.
func compactTranscript(sess *Session, from, upto, budget int) string {
	type part struct{ head, body string }
	var parts []part
	for i := from; i < upto; i++ {
		m := sess.Messages[i]
		who := "The person"
		if m.Role == "assistant" {
			who = "The model"
			if m.Model != "" {
				who += " (" + m.Model + ")"
			}
			if m.Plugin != "" { // a Head's reply: its tool's work, not the model's (headReplyLine)
				who = "Chimera's tool " + m.Model + " (a Head), not the model"
			}
		}
		body := m.Content
		if m.Role == "user" && m.FilesNote != "" {
			body += "\n\n[Files attached with it: " + shortenForSummary(m.FilesNote, 1500) + "]"
		}
		if m.Role == "user" && len(m.Skills) > 0 {
			body += "\n\n[Chimera gave it these skills, tested templates to start from: " + strings.Join(m.Skills, ", ") + "]"
		}
		var used, jobs []string
		for _, r := range m.Rounds {
			for _, c := range r.Calls {
				used = append(used, strings.ReplaceAll(c.Shown, "`", ""))
				if c.Name == "job_results" && !c.Error {
					jobs = append(jobs, c.Result)
				} else if _, back, has := strings.Cut(c.Result, jobsBackHead); has {
					jobs = append(jobs, strings.TrimSpace(back))
				}
			}
		}
		if len(jobs) > 0 { // given to the model once, and not to be had again: what matters of them goes on in the summary
			body = "[What its jobs on the person's other computers gave back: " + shortenForSummary(strings.Join(jobs, "\n\n"), compactJobsMax) + "]\n\n" + body
		}
		if len(used) > 0 {
			body = "[It used its tools: " + strings.Join(used, "; ") + "]\n\n" + body
		}
		if m.Role == "assistant" && i > 0 && sess.Messages[i-1].OrchLine != "" { // the same goes for the pieces an orchestrator had made
			_, back, _ := strings.Cut(sess.Messages[i-1].OrchLine, "\n")
			files := ""
			if made := madeIn(SessionMessage{Orchestra: m.Orchestra}); len(made) > 0 {
				files = "\nThe files they made: " + strings.Join(made, ", ")
			}
			had := "[It split this into pieces, which other models and tools made before it built. " + shortenForSummary(strings.TrimSpace(back), compactJobsMax) + files + "]"
			body = firstOf(factsSummed(back, m.Orchestra), had) + "\n\n" + body // (or for what was looked up for its page: hydra_facts_reply.go)
		}
		if m.Status == "error" && m.Error != "" {
			body += "\n\n[This reply failed: " + m.Error + "]"
		}
		parts = append(parts, part{fmt.Sprintf("### Message %d, %s", i+1, who), body})
	}
	out := make([]string, len(parts))
	for i := len(parts) - 1; i >= 0; i-- { // newest first, while there's room
		full := parts[i].head + "\n\n" + shortenForSummary(parts[i].body, compactMsgMax)
		if len(full) <= budget {
			out[i], budget = full, budget-len(full)
			continue
		}
		line := strings.TrimSpace(strings.SplitN(parts[i].body, "\n", 2)[0])
		if r := []rune(line); len(r) > 200 {
			line = string(r[:200]) + "…"
		}
		out[i] = parts[i].head + " (cut for length): " + line
		budget -= len(out[i])
	}
	var b strings.Builder
	if c := sess.Compact; c != nil && c.Upto <= upto && from == c.Upto {
		b.WriteString("### The summary of the part before these messages (keep what still matters)\n\n")
		b.WriteString(c.Summary)
		b.WriteString("\n\n")
	}
	b.WriteString(strings.Join(out, "\n\n"))
	return b.String()
}

// compactAsks is the person's own messages in [from, upto), newest first, word for word up to a cap.
func compactAsks(sess *Session, from, upto int) string {
	var out []string
	left := compactAsksMax
	for i := upto - 1; i >= from && left > 0; i-- {
		m := sess.Messages[i]
		if m.Role != "user" || m.By != "" || strings.TrimSpace(m.Content) == "" {
			continue
		}
		t := strings.TrimSpace(m.Content)
		if r := []rune(t); len(r) > 1000 {
			t = string(r[:1000]) + "…"
		}
		if len(t) > left {
			break
		}
		out = append(out, fmt.Sprintf("- (message %d) %s", i+1, strings.ReplaceAll(t, "\n", "\n  ")))
		left -= len(t)
	}
	return strings.Join(out, "\n")
}

// compactModel picks who writes a summary: the fastest chat model of 7B or more already in
// memory here (no wait to load one; a slow reasoning model took 92 s for a short chat on the
// Studio), else the fastest of 7B or more that fits; never the helper or an engine. With an
// engine running, a model that isn't loaded must have room beside it (look_at's rule).
func (a *App) compactModel() (ModelInfo, error) {
	if err := a.ollama.wake(context.Background()); err != nil {
		return ModelInfo{}, errors.New(offWords(err, "compacting needs Ollama running on this computer: one of its models writes the summary"))
	}
	// Right after launch the hardware check may not be done, and until it is every model
	// looks too big (as Connect waits for it, node.go).
	for i := 0; i < 40 && a.sysInfo().OS == ""; i++ {
		time.Sleep(250 * time.Millisecond)
	}
	models := a.annotate(a.ollama.State().Models)
	pick := func(loaded bool) (ModelInfo, bool) {
		var best ModelInfo
		found := false
		for _, m := range models {
			if (!loaded || m.Loaded) && m.ForChat() && autoPick(m) && m.ParamsB >= 7 && m.Fits != "too_big" && m.Fault == "" && (!found || m.Speed() > best.Speed()) {
				best, found = m, true
			}
		}
		return best, found
	}
	if m, ok := pick(true); ok {
		return m, nil
	}
	m, ok := pick(false)
	if !ok {
		if m, ok = a.bestLocalModel("", nil, "", ""); !ok {
			return ModelInfo{}, errors.New("there's no chat model in Ollama here that fits: download one in Models")
		}
	}
	if a.engines.AnyRunning() {
		if ok, why := a.roomBesideEngines(m.SizeBytes); !ok {
			return ModelInfo{}, noRoomError{fmt.Errorf("there's no room beside the running engine to load %s for the summary (%s): stop the engine first, or compact once a model is in memory", m.Name, why)}
		}
	}
	return m, nil
}

// compactModelNow is compactModel, with an engine that started only because someone typed to
// it, and that nothing has used, giving way when there's no room beside it (and one still
// stopping waited for), as it does for a message's pictures. It starts again with the next message.
func (a *App) compactModelNow(ctx context.Context) (ModelInfo, error) {
	m, err := a.compactModel()
	var nr noRoomError
	if errors.As(err, &nr) && (len(a.engines.typedOthers("")) > 0 || a.engines.windingDown("") != "") {
		a.engines.StopAllTyped(ctx, nil, true)
		m, err = a.compactModel()
	}
	return m, err
}

// noRoomError is compactModel's error when a running engine holds the memory the summary's model needs.
type noRoomError struct{ error }

// compactSentMost is about how many tokens messages[from:upto] take as the chat sends them now, at
// most: compactBefore's count, with, in an engine's chat, the thinking and tool rounds of the replies,
// which go to the engine again until its window fills (keepsReplyWork). A compaction asked for (the
// switch) sums up at least compactAskedLeast of it, only into less, and says it stood for that much.
func (a *App) compactSentMost(sess *Session, from, upto int) int {
	n := a.compactBefore(sess, upto) - a.compactBefore(sess, from)
	if st := sess.Start; st == nil || st.Engine == "" {
		return n // another model's chat: its replies go as their words
	}
	for _, m := range sess.Messages[from:upto] {
		if m.Role != "assistant" {
			continue
		}
		n += estimateTokens(m.Thinking)
		for _, r := range sentRounds(m) {
			if r.PickUp != "" { // the line it went on from (roundMessagesWith), as short as it goes again
				r.PickUp = enoughAlone(r.PickUp)
				n += roundTokens(r)
				continue
			}
			n += estimateTokens(r.Thinking + r.Text)
			for _, c := range r.Calls {
				n += estimateTokens(c.Name+string(c.Args)+c.Result) + 16
			}
		}
	}
	return n
}

// compactBefore is what a chat's messages 2 to upto take as the chat sends them. The pictures an
// engine was shown go as the chat's own engine is to get them next (RunWith): as pictures while
// it sees, else as the lines in their place; a call's picture only with the chat's tools, which
// send its rounds; a chat whose start isn't an engine's sends neither. The page's Compact dialog
// (compactSpan in app.js) counts the pictures the same way. Neither can tell a copy kept with the
// chat is gone (RunWith then sends the line in its place), so such a copy counts at its tokens.
// A message's visual memory's brief counts as it's sent (briefAfter): its words, and its pictures,
// which were made only for a model that takes them (in an engine's chat, while it sees), and which
// go only with the newest message that has any (briefPicturesNewest).
func (a *App) compactBefore(sess *Session, upto int) int {
	engine, tools, sees := "", false, false
	if st := sess.Start; st != nil && st.Engine != "" {
		engine, tools = st.Engine, st.Tools > 0
		if st.Sees {
			sees, _ = a.engines.Sees(engine)
		}
	}
	compacted := func(msg SessionMessage) SessionMessage {
		if c := sess.Compact; c != nil && c.Upto >= 2 && c.Upto <= len(sess.Messages) {
			return briefAfter(c, msg) // as compactedMessages sends it
		}
		return msg
	}
	newest := -1 // the one message whose brief's pictures go
	for i := len(sess.Messages) - 1; i >= 0; i-- {
		if len(compacted(sess.Messages[i]).VMCPictures) > 0 {
			newest = i
			break
		}
	}
	before := 0
	if first := sess.Messages[0].OrchLine; first != "" && sess.Compact == nil {
		before = estimateTokens(first)
	}
	for i, msg := range sess.Messages[1:upto] {
		msg = compacted(msg)
		if i+1 != newest {
			msg.VMCPictures = nil // its brief's words still go; its pictures don't
		}
		before += estimateTokens(msg.Content+msg.FilesNote+msg.NotesLine+msg.TimeLine+msg.NetLine+msg.SkillLine+msg.DocsLine+msg.VMCLine+msg.JobsLine+msg.GameLine) + 64
		if engine == "" {
			before += picturesTokens(briefPictures(msg), true)
			continue
		}
		before += picturesTokens(sentPictures(msg), sees)
		if msg.OrchLine != "" {
			before += estimateTokens(msg.OrchLine)
		}
		if !tools {
			continue
		}
		for _, r := range msg.Rounds {
			for _, c := range r.Calls {
				before += callPictureTokens(c, sees)
			}
		}
	}
	return before
}

// summaryWriter writes a chat's summary from what the summarizer is given (compactPrompt and the
// chat's middle), at most maxTokens long.
type summaryWriter func(ctx context.Context, msgs []ChatMessage, maxTokens int) (string, error)

// compactBy is who writes a summary (compactChatWith). With no write, a model in this computer's
// Ollama (compactModel), as in a chat on an Ollama model. A chat that no longer fits the biggest window
// its model has here is compacted by itself (engine_ladder.go): write is its engine, model its name,
// readMax the most of the chat it reads (characters: what its window holds), and reply the reply
// being written meanwhile (its GenID), which the chat is compacted for.
type compactBy struct {
	write   summaryWriter
	model   string
	readMax int
	reply   string
	asked   bool // the person asked for it (the Compact button, Auto compact, or a message that asks)
	auto    bool // asked for by the chat's Auto compact (Session.CompactEvery)
	manual  bool // the Compact button: no reply is being written, and keep is exactly what stays whole
	keep    int  // asked for: the newest exchanges kept whole, the one being answered counted (0: Chimera's pick)
	// started is told the name of the model writing the summary as it begins (the status says so).
	started func(model string)
}

// keeps is how many of the newest exchanges a compaction keeps whole, tried in turn: what the button's
// pick or a message that asks says, else two, or one when two leave nothing to sum up.
func (by compactBy) keeps() []int {
	if by.manual || by.asked && by.keep > 0 {
		return []int{by.keep}
	}
	return []int{compactKeepDefault, 1}
}

// msgSpan names messages 2 to upto (counted from 1) in a note: "messages 2 to 9", or "message 2".
func msgSpan(from, upto int) string {
	if upto-from <= 1 {
		return fmt.Sprintf("message %d", from+1)
	}
	return fmt.Sprintf("messages %d to %d", from+1, upto)
}

// compactSumOut is the room a summary has (tokens), and compactSumNeed about the window its writer
// needs: what it reads at most, the chat's first message, the prompt, and the summary.
const (
	compactSumOut  = 3000
	compactSumNeed = compactReadMax/3 + 2000 + compactSumOut + 512
	// compactLeast is the least of a chat a compaction by itself sums up (tokens): a shorter part
	// isn't worth a summary, and it keeps fewer exchanges whole instead (autoCompact).
	compactLeast = 2000
	// compactAskedLeast is the least a compaction the person asked for (the button, the switch) sums up: a
	// summary of less would come out about as long as what it stands for.
	compactAskedLeast = 1000
)

// compactChat writes a chat's summary and keeps it, leaving its first message and its newest
// keep exchanges whole.
func (a *App) compactChat(ctx context.Context, id string, keep int) (*Compaction, error) {
	return a.compactChatWith(ctx, id, keep, compactBy{})
}

// compactChatWith is compactChat with the summary written by by.
func (a *App) compactChatWith(ctx context.Context, id string, keep int, by compactBy) (*Compaction, error) {
	sess, err := a.sessions.Get(id)
	if err != nil {
		return nil, errors.New("no such chat")
	}
	part, err := a.compactPartOf(sess, keep, by)
	if err != nil {
		return nil, err
	}
	from, upto := part.from, part.upto
	name, budget := by.model, compactReadMax
	if by.write == nil {
		defer a.engines.HoldTypingStarts()() // typing starts no engine while the summary's model works
		m, err := a.compactModelNow(ctx)
		if err != nil {
			return nil, err
		}
		name = m.Name
	} else if by.readMax > 0 {
		budget = min(budget, by.readMax)
	}
	if by.started != nil {
		by.started(name)
	}
	msgs := []ChatMessage{
		{Role: "system", Content: fmt.Sprintf(compactPrompt, compactWords)},
		{Role: "user", Content: "The chat's first message, kept as it is (for context only, don't summarize it):\n\n" + shortenForSummary(sess.Messages[0].Content, 4000) +
			"\n\n---\n\nThe messages to summarize:\n\n" + compactTranscript(sess, from, upto, budget)},
	}
	sctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
	defer cancel()
	var out string
	if by.write != nil {
		out, err = by.write(sctx, msgs, compactSumOut)
	} else {
		out, err = a.ollama.Client().ChatPlain(sctx, name, msgs, map[string]any{"temperature": 0.2, "num_ctx": 32768, "num_predict": compactSumOut})
	}
	if err != nil {
		return nil, fmt.Errorf("%s couldn't write the summary: %v", name, err)
	}
	out = strings.TrimSpace(out)
	if len([]rune(out)) < 200 || !strings.Contains(out, "## ") {
		return nil, fmt.Errorf("%s's summary came out too short to use, so nothing was changed", name)
	}
	c := &Compaction{Upto: upto, Summary: out, Asks: compactAsks(sess, 1, upto), Model: name, At: time.Now(), Before: part.before, Len: compactLen(sess, by.reply)}
	c.After = estimateTokens(c.text()) + 64
	if by.asked && c.After >= part.sentNow {
		return nil, fmt.Errorf("%s's summary came out no shorter than the messages it would stand for (about %s tokens), so nothing was changed", name, fmtNum(part.sentNow))
	}
	if _, err := a.sessions.Update(id, func(s *Session) {
		if len(s.Messages) >= upto { // the chat didn't shrink meanwhile
			s.Compact = c
		}
	}); err != nil {
		return nil, err
	}
	return c, nil
}

// compactLen is how many messages a chat has as it's compacted, for Compaction.Len: up to the message
// being answered by reply (its GenID), or all of them.
func compactLen(sess *Session, reply string) int {
	for i := len(sess.Messages) - 1; i > 0 && reply != ""; i-- {
		if sess.Messages[i].GenID == reply {
			return i - 1
		}
	}
	return len(sess.Messages)
}

// sinceCompacted is how many of the person's messages a chat holds since it was last compacted, or since
// it began: what Auto compact counts. Chimera's own (characters it hands over) aren't theirs.
func sinceCompacted(sess *Session) int {
	from := 0
	if c := sess.Compact; c != nil {
		from = max(c.Len, c.Upto) // one from before Len counts from where its summary ends
	}
	n := 0
	for _, m := range sess.Messages[min(from, len(sess.Messages)):] {
		if m.Role == "user" && m.By != byChimera {
			n++
		}
	}
	return n
}

// compactEveryOK is a setting for Auto compact as it's kept: 0 is off, 200 messages the most.
func compactEveryOK(n int) int { return min(max(n, 0), 200) }

// compactPick is how many of a chat's newest exchanges stay whole when the person presses Compact, or Auto
// compact is due (by.reply, the message being answered, counted as one): the newest two or one while they're
// small beside the rest, at most a quarter of what there is to sum up or compactStays tokens, else they're
// summed up with it, so a chat is short after it however long its newest run was. Another model's chat keeps
// its newest exchange all the same: the page or code it's working on may be nowhere but there, where an engine
// has it in the chat's folder. An error says why there's nothing to do. The page works out the same
// (compactPick in app.js).
func (a *App) compactPick(sess *Session, by compactBy) (int, error) {
	if by.manual && sess.Compact != nil && sinceCompacted(sess) == 0 {
		return 0, errors.New("there's nothing new to sum up since it was last compacted")
	}
	least := 0
	if by.reply != "" {
		least++ // the message being answered always goes as it is
	}
	if st := sess.Start; st == nil || st.Engine == "" || st.inOllama() {
		least++
	}
	all, err := a.compactPartOf(sess, least, by)
	if err != nil {
		return 0, err
	}
	if all.fresh < compactAskedLeast {
		return 0, fmt.Errorf("there are only about %s tokens to sum up, too few to be worth it yet", fmtNum(all.fresh))
	}
	for keep := compactKeepDefault; keep > least; keep-- {
		part, err := a.compactPartOf(sess, keep, by)
		if err == nil && sess.Compact != nil && part.upto < sess.Compact.Upto {
			continue // what's summed up already stays so
		}
		if err == nil && part.fresh >= compactAskedLeast && all.fresh-part.fresh <= max(compactStays, all.fresh/4) {
			return keep, nil
		}
	}
	return least, nil
}

// compactStays is how many tokens the newest exchanges may take and stay whole, however little the rest is.
const compactStays = 4000

// compactPart is what a compaction sums up: messages[from:upto] (from past an earlier summary, which
// is read with them), about before tokens as they'd go whole, and for one asked for, fresh as they go now
// and sentNow with that earlier summary.
type compactPart struct{ from, upto, before, sentNow, fresh int }

// compactPartOf is what compacting sess, keeping its newest keep exchanges whole, would sum up, or why
// there's nothing to: a reply still being written, nothing between, compacted there already, or (asked
// for) too little for a summary to come out shorter.
func (a *App) compactPartOf(sess *Session, keep int, by compactBy) (compactPart, error) {
	for _, m := range sess.Messages {
		if m.Status == "pending" && (by.reply == "" || m.GenID != by.reply) {
			return compactPart{}, errors.New("a reply is still being written in this chat: compact it when that's done")
		}
	}
	if a.hydraLeads(sess.ID) {
		return compactPart{}, errors.New("your computers are still at work in this chat: compact it when they're done")
	}
	if keep < 0 {
		keep = compactKeepDefault
	}
	var users []int
	for i, m := range sess.Messages {
		if m.Role == "user" {
			users = append(users, i)
		}
	}
	upto := len(sess.Messages)
	if keep > 0 {
		if len(users) <= keep {
			return compactPart{}, errors.New("there's nothing between the first message and the ones kept whole yet")
		}
		upto = users[len(users)-keep]
	}
	if upto < 2 {
		return compactPart{}, errors.New("there's nothing between the first message and the ones kept whole yet")
	}
	from := 1
	if c := sess.Compact; c != nil && c.Upto > upto && by.write != nil && !by.asked {
		return compactPart{}, errors.New("this chat is already compacted past there") // by itself, it never sums up less than it had
	} else if c != nil && c.Upto <= upto {
		from = c.Upto // the earlier summary is read with what came after it
		if from >= upto {
			return compactPart{}, errors.New("this chat is already compacted up to there")
		}
	}
	sentNow, fresh := 0, 0 // asked for: about what the part to be summed up takes as it's sent now, at most
	if by.asked {
		fresh = a.compactSentMost(sess, from, upto)
		if fresh < compactAskedLeast && !by.manual {
			if from > 1 {
				return compactPart{}, fmt.Errorf("only about %s tokens have come since it was last compacted, too little to sum up yet", fmtNum(fresh))
			}
			verb := "are"
			if upto-from <= 1 {
				verb = "is"
			}
			return compactPart{}, fmt.Errorf("%s %s only about %s tokens, too little to sum up yet", msgSpan(1, upto), verb, fmtNum(fresh))
		}
		sentNow = fresh
		if c := sess.Compact; c != nil && from > 1 {
			sentNow += c.After // the earlier summary, summed up again with them
		}
	}
	before, whole := a.compactBefore(sess, upto), sentWhole(sess, upto)
	if by.write != nil && !by.asked && before+whole < compactLeast {
		return compactPart{}, errors.New("too little of the chat to sum up there")
	}
	if by.asked { // what it stands for, with the replies' work, which goes until it's summed up
		before = max(before, a.compactSentMost(sess, 1, upto))
	} else if manySteps(sess) {
		before += whole
	}
	return compactPart{from: from, upto: upto, before: before, sentNow: sentNow, fresh: fresh}, nil
}

// sentWhole is about what the tool rounds of messages 1 to upto still take once room is made for a
// reply: results that go whole however long (staysWhole, such as jobs' answers), which a summary
// then stands for. An engine's chat with tools has them; compactBefore counts the words alone. In one with a
// reply of very many steps (manySteps) each of its steps counts, as small as it goes by then.
func sentWhole(sess *Session, upto int) int {
	if st := sess.Start; st == nil || st.Engine == "" || st.Tools == 0 {
		return 0
	}
	n, many := 0, manySteps(sess)
	for _, m := range sess.Messages[1:upto] {
		for _, r := range m.Rounds {
			if many {
				n += roundTokens(compactRound(r, true))
				continue
			}
			for _, c := range r.Calls {
				if staysWhole(c, true) {
					n += estimateTokens(c.Result)
				} else if _, back, has := strings.Cut(c.Result, jobsBackHead); has {
					n += estimateTokens(back)
				}
			}
		}
	}
	return n
}

// compactable says whether chat id, which no longer fits, has a part that a compaction by itself
// would sum up before reply (nil), keeping whole what one keeps (keeps).
func (a *App) compactable(id, reply string) error {
	sess, err := a.sessions.Get(id)
	if err != nil {
		return err
	}
	by := compactBy{reply: reply, write: func(context.Context, []ChatMessage, int) (string, error) { return "", nil }}
	for _, keep := range by.keeps() {
		if _, err = a.compactPartOf(sess, keep, by); err == nil {
			return nil
		}
	}
	return err
}

// autoPick is compactPick for Auto compact, due before reply: an error when there's too little to sum up yet, and
// the chat goes as it is, without a word (the next message asks again).
func (a *App) autoPick(id, reply string) (int, error) {
	sess, err := a.sessions.Get(id)
	if err != nil {
		return 0, err
	}
	return a.compactPick(sess, compactBy{asked: true, auto: true, reply: reply})
}
