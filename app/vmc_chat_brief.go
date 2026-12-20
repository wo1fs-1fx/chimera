package main

// The visual memory's brief goes out with the next message (docs/vmc-plan.md, section 4; the build's
// contract, docs/vmc-build.md, "The chat parts"). In a chat with its visual memory on (Session.VMC; the
// switch and the snaps after replies are vmc_chat.go's), every message the person sends carries the
// brief: Chimera's words on the subject (what's settled, what changed last round and what was asked,
// what's still open), after the message's time line, and, for a model that reads pictures well, the
// brief's pictures after the message's own. So whatever a summary or the model's own memory lost, each
// round starts with the settled list in front of it. Both are kept with the message (VMCLine,
// VMCPictures); the words go the same on every later turn, so a server keeps what it read, and the
// pictures go only with the newest message that has them (briefPicturesNewest): an older brief's
// pictures, of a round long past, would spend Ollama's 8 pictures a request and an engine's window, and
// push older messages' own pictures out. Write again keeps the brief, and a changed message (Edit) gets
// a new one. Compact this chat drops the briefs of every message from before it (briefAfter): the next
// message's brief covers them.
//
// The brief is written for any reader (brief.md, for Claude Code too); a chat's model gets it as the chat
// stands (vmcBriefForChat): what the ratchet put back said as done, the visual memory's own files (hidden
// from the model's tools) not named, a snap that failed or a change not pictured yet said first, and
// chat-template codes in part names and page texts broken (breakTurnCodes).
//
// Whom the brief is made for comes from tonight's perception study (tests/vmc/perception/REPORT.md):
// given Chimera's measured line every model named the part and the change (81 of 81), from pictures
// alone the best did under half, and gemma4:12b's pictures overrode the words. So the words carry the
// brief for every model, and its pictures go only to a model that reads them well: an engine that sees
// (Qwen3.8 Flash Next), or an Ollama model that sees with 20B parameters or more (qwen3.8:27b, the
// Qwen4 q8), here or on another computer. Best available gets words: its model isn't known until the
// network picks it, and pictures would make it pick a model that sees. A model that doesn't see gets
// the words and nothing for the pictures: they aren't described by the vision model (that would load a
// model every message), and no line goes in their place.
//
// A message in such a chat is started one at a time (briefStart): one sent while another waits for the
// snap of the last reply is refused, rather than both saved over each other, and Stop ends one that waits.
// What the person changed of the visual memory meanwhile stands when the message is saved (briefSave).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	// vmcBriefClosing ends the brief's words on a message: what the snap after the reply reads as the
	// model's own note (vmcNoteIn, vmc_chat.go), to check against what it measures. Short, and once: in the
	// regression study qwen3.8 wrote an open-ended note over and over until it ran out of room.
	vmcBriefClosing = "If you change it, end your reply with one short block fenced as ```vmc: what you changed and why, one line each, five lines at most. Write it once."
	// vmcBriefSnapWait is how long a message waits for the snap of its chat's last reply, still running.
	vmcBriefSnapWait = 60 * time.Second
	// vmcBriefBuildWait is how long the brief then has: the ledger's lock (another writer may hold it,
	// a snap from a terminal say) and the brief itself.
	vmcBriefBuildWait = 20 * time.Second
	// vmcBriefParams is the size from which an Ollama model that sees gets the brief's pictures: the
	// study's 27B and 35B models read them, its 12B didn't.
	vmcBriefParams = 20.0
	// vmcBriefMaxTokens is the most the brief's pictures take together, and never more than a tenth of
	// the model's window.
	vmcBriefMaxTokens = 1500
	// vmcBriefQuality is the brief's pictures' JPEG quality: higher than the attachments' 88 (engineCopy),
	// for the 1 px strokes of its labels and its 2 px boxes, which 4:2:0 JPEG blurs most.
	vmcBriefQuality = 95
	// vmcBriefFileMax is the largest brief picture read (a 1,024 px PNG is well under it).
	vmcBriefFileMax = 16 << 20
)

// briefWords is the brief for a model that gets no pictures.
var briefWords = VMCBudget{Formula: "words"}

// For tests: how a snap still running is waited for (vmc_chat.go's vmcWaitSnapOr), and how the brief is
// made once the ledger is locked (vmc_brief.go's Brief).
var (
	vmcBriefWaitFor = vmcWaitSnapOr
	vmcBriefMake    = func(l *VMCLedger, budget VMCBudget) (VMCBriefOut, error) { return l.Brief(budget) }
)

var (
	errBriefNoFolder  = errors.New("the chat has no folder")
	errBriefNoSubject = errors.New("the visual memory has no subject yet")
	errBriefNoRound   = errors.New("the visual memory has no round yet")
	// errBriefStopped is a message the person stopped while it waited for the visual memory: never sent.
	errBriefStopped = errors.New("stopped before it was sent: it waited for the visual memory to picture the last reply, and nothing was saved")
	// errBriefBusy is a message sent while another is being readied in the same chat.
	errBriefBusy = errors.New("a message is already on its way in this chat (it waits for the visual memory to picture the last reply): send this one once its reply has begun")
)

// briefOn says whether a chat's messages go with the brief: its visual memory is on, and it has a
// start (a chat from before notes isn't offered the switch, and sends what it always sent).
func briefOn(sess *Session) bool {
	return sess != nil && sess.VMC != nil && sess.VMC.On && sess.Start != nil
}

// briefStart readies a message in a chat with its visual memory on (sess, as Start read it): it's the only
// one being started there (another is refused, errBriefBusy: two sent while a snap runs would wake together
// and each save the chat over the other's), it waits for a snap of the chat's last reply that's still
// running (vmcBriefSnapWait at most), and it's stopped when the person stops it meanwhile (errBriefStopped).
// It gives the chat read again after the wait (nil when it went meanwhile, as Start takes one it can't
// find): the snap saves its round on that reply, which a copy read before would write over. Write again
// keeps the brief its message went with, so it waits for nothing. A chat without its visual memory gets
// what it gave, and a nil start (which does nothing). Start calls the start's done as it returns.
func (g *GenManager) briefStart(sess *Session, req chatReq) (*Session, *vmcChatStarting, error) {
	if !briefOn(sess) {
		return sess, nil, nil
	}
	start, ok := vmcChatStartMessage(sess.ID)
	if !ok {
		return nil, nil, errBriefBusy
	}
	if !req.Regenerate {
		done, stopped := vmcBriefWaitFor(sess.ID, vmcBriefSnapWait, start.stopping())
		if stopped || start.stopped() {
			start.done()
			return nil, nil, errBriefStopped
		}
		if start.late = !done; start.late {
			log.Printf("vmc: chat %s's snap was still running after %s; its next message goes without the brief", sess.ID, vmcBriefSnapWait)
		}
	}
	again, err := g.app.sessions.Get(sess.ID)
	if err != nil {
		return nil, start, nil
	}
	return again, start, nil
}

// giveBrief puts the brief on a message of the person's (user) as it's made: written again (Regenerate)
// it keeps the one it went with (kept's); otherwise, in a chat with its visual memory on, the brief as
// it is now, made for the model the message goes to (an engine's id in engine when it goes to one, and
// whether that engine's chat sees in engineSees). One that can't be made leaves both empty and says why
// in the reply's note. A start that was late (the snap of the last reply still running) goes without it.
func (g *GenManager) giveBrief(gen *generation, sess *Session, req chatReq, user *SessionMessage, kept SessionMessage, start *vmcChatStarting, engine string, engineSees bool) {
	if req.Regenerate {
		user.VMCLine, user.VMCPictures = kept.VMCLine, kept.VMCPictures
		return
	}
	if !briefOn(sess) || user.By == byChimera {
		return
	}
	if start != nil && start.late {
		gen.addNote("The visual memory was still taking its snap of the last reply after a minute, so this message went without its brief.")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), vmcBriefBuildWait)
	defer cancel()
	if stop := start.stopping(); stop != nil {
		go func() {
			select {
			case <-stop:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	line, pics, why := g.app.makeBrief(ctx, sess, req, engine, engineSees)
	user.VMCLine, user.VMCPictures = line, pics
	if why != "" && !start.stopped() {
		gen.addNote(why)
	}
}

// makeBrief is the brief of a chat's visual memory as a message takes it: its words for the chat
// (vmcBriefForChat) with the closing sentence (vmcBriefLine), and its pictures kept with the chat
// (KeepCopy), in the brief's order. why is the reply's note when it couldn't all be made: no line, or
// the words without the pictures.
func (a *App) makeBrief(ctx context.Context, sess *Session, req chatReq, engine string, engineSees bool) (line string, pics []SentPicture, why string) {
	defer func() { // another part's code runs here (Brief): a failure in it costs this message its brief, not Chimera
		if r := recover(); r != nil {
			log.Printf("vmc: chat %s's brief: %v", sess.ID, r)
			line, pics, why = "", nil, "The visual memory's brief couldn't be made (it failed), so this message went without it."
		}
	}()
	if err := a.vmcChatTaken(sess); err != nil {
		return "", nil, "The visual memory couldn't be used (" + strings.TrimSuffix(err.Error(), ".") + "), so this message went without its brief."
	}
	budget, limit := a.briefBudget(req, engine, engineSees)
	l, err := briefLedger(sess.Folder, sess.VMC)
	switch {
	case errors.Is(err, errBriefNoFolder):
		return "", nil, "This chat's visual memory has no folder, so this message went without its brief."
	case errors.Is(err, errBriefNoSubject):
		return "", nil, "The visual memory has nothing to picture yet, so this message went without its brief."
	case errors.Is(err, errBriefNoRound):
		return "", nil, "The visual memory has no round yet, so this message went without its brief."
	case err != nil:
		log.Printf("vmc: chat %s's visual memory: %v", sess.ID, err)
		return "", nil, fmt.Sprintf("The visual memory couldn't be used (%v), so this message went without its brief.", err)
	}
	out, files, picErr, err := briefUnderLock(ctx, l, budget)
	if errors.Is(err, errBriefNoRound) {
		return "", nil, "The visual memory has no round yet, so this message went without its brief."
	}
	if err != nil {
		log.Printf("vmc: chat %s's brief: %v", sess.ID, err)
		return "", nil, fmt.Sprintf("The visual memory's brief couldn't be made (%v), so this message went without it.", err)
	}
	if picErr == nil {
		for i, data := range files {
			jpg, w, h, err := briefCopy(data)
			sum := ""
			if err == nil {
				sum, err = a.sessions.KeepCopy(sess.ID, jpg)
			}
			if err != nil {
				picErr, pics = err, nil
				break
			}
			pics = append(pics, SentPicture{N: i + 1, Sum: sum, W: w, H: h, Tokens: pictureTokens(w, h, limit)})
		}
	}
	text := vmcBriefForChat(ctx, out.Text, l, sess, vmcChatReadRecord(sess.Folder), picErr == nil && len(pics) > 0)
	if line = vmcBriefLine(text); line == "" {
		return "", nil, "The visual memory's brief came out empty, so this message went without it."
	}
	if picErr != nil {
		log.Printf("vmc: chat %s's brief pictures: %v", sess.ID, picErr)
		return line, nil, fmt.Sprintf("The visual memory's pictures couldn't be kept with the chat (%v), so its words went alone.", picErr)
	}
	return line, pics, ""
}

// vmcBriefLine is the brief's words as a message takes them: as Brief wrote them, then the closing
// sentence. "" when there are none.
func vmcBriefLine(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return ""
	}
	return t + "\n" + vmcBriefClosing
}

// ---------- the brief, as the chat stands ----------

// vmcBriefForChat is a brief's words (Brief's, written for any reader, brief.md) as a chat's model takes
// them: a round the ratchet didn't keep said with what Chimera put back of it, and what that undid no longer
// called broken (vmcBriefRejected); no file of the visual memory's own named (they're hidden from the model's
// tools); the pictures said to come after the message's own, or nothing said of them when none go; a snap of
// the last reply that failed, or a change to the subject not pictured yet, said first (vmcBriefLead); and the
// part names, page texts and requests it quotes made harmless (vmcBriefClean, breakTurnCodes).
func vmcBriefForChat(ctx context.Context, text string, l *VMCLedger, sess *Session, rec vmcChatRecord, pictures bool) string {
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), "\n")
	if rec.Chat != "" && rec.Chat != sess.ID {
		rec = vmcChatRecord{} // another chat's says nothing of this one's (vmcChatTaken stops it before)
	}
	subject := ""
	if sess.VMC != nil {
		subject = sess.VMC.Subject
	}
	lastN, last, err := l.Last()
	said := false // the line on a round not kept says the subject changed since already
	if err == nil && last.Rejected {
		lines, said = vmcBriefRejected(lines, l, last, rec, subject)
	}
	lines = vmcBriefNoHiddenPaths(lines)
	lines = vmcBriefPicturesLine(lines, pictures)
	if err == nil && !said {
		if lead := vmcBriefLead(ctx, l, lastN, rec, subject); lead != "" {
			at := 0
			if len(lines) > 0 && strings.HasPrefix(lines[0], "[Chimera VMC:") {
				at = 1
			}
			lines = slices.Insert(lines, at, lead)
		}
	}
	return breakTurnCodes(vmcBriefClean(strings.Join(lines, "\n")))
}

// vmcBriefRejected says, for a chat, what became of the newest round when the ratchet didn't keep it, in
// place of the brief's own line on it ("Round 3 wasn't kept: … Work from round 2's state, kept at .vmc/…",
// which tells any tool to put it back, and points to a file the chat's model can't read): its reason, and
// what Chimera put back as the chat's record has it (vmcChatPutBackNote). When it put back everything the
// round changed and that still holds, the round's own breaks are undone: their BROKEN lines go, since
// telling the model to put back what's back already would undo the asked work. A break that stood from
// before stays. A reply's page isn't written back: the model builds on the round kept. changed: it says the
// subject changed again since what Chimera put back.
func vmcBriefRejected(lines []string, l *VMCLedger, last VMCRound, rec vmcChatRecord, subject string) (_ []string, changed bool) {
	why := vmcChatWhyRejected(last)
	pb := rec.putBack(last.N)
	undone := false
	var mine string
	switch {
	case subject == vmcChatReplyPage:
		mine = fmt.Sprintf("Round %d wasn't kept: %s. Its page isn't the one to build on: the next round is compared with round %d's.", last.N, why, last.Base)
	case pb == nil:
		mine = fmt.Sprintf("Round %d wasn't kept: %s.", last.N, why)
	case len(pb.Files) > 0 && !vmcChatPutBackHolds(l.Project, pb):
		changed = true
		mine = fmt.Sprintf("Round %d wasn't kept: %s. Chimera put %s back as round %d had %s, but %s changed again since.",
			last.N, why, vmcChatAnd(vmcChatPaths(pb.Files)), pb.Back, vmcPick(len(pb.Files), "it", "them"), vmcPick(len(pb.Files), "it has", "they have"))
	case len(pb.Files) > 0 && len(pb.Left) == 0:
		undone = true
		mine = fmt.Sprintf("Round %d wasn't kept: %s. Chimera put %s back as round %d had %s, so what round %d changed is undone already%s.",
			last.N, why, vmcChatAnd(vmcChatPaths(pb.Files)), pb.Back, vmcPick(len(pb.Files), "it", "them"), last.N, vmcBriefHoldsAgain(last))
	case len(pb.Files) > 0:
		mine = fmt.Sprintf("Round %d wasn't kept: %s. Chimera put %s back as round %d had %s; %s", last.N, why, vmcChatAnd(vmcChatPaths(pb.Files)),
			pb.Back, vmcPick(len(pb.Files), "it", "them"), vmcChatLeftWordsFor(pb.Left, pb.Round, pb.Back, fmt.Sprintf("round %d's reply", pb.Round)))
	default:
		mine = fmt.Sprintf("Round %d wasn't kept: %s. Chimera put nothing back: %s. So %s is still as round %d left it.", last.N, why,
			vmcBriefNothingBack(pb), l.Rig.Subject, last.N)
	}
	out := make([]string, 0, len(lines)+1)
	put := false
	fresh := vmcBriefFreshBreaks(last)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if !put && strings.HasPrefix(line, fmt.Sprintf("Round %d wasn't kept", last.N)) {
			out = append(out, mine)
			put = true
			continue
		}
		if undone && vmcBriefBrokenOf(line, fresh) {
			for i+1 < len(lines) && strings.HasPrefix(lines[i+1], "  ") {
				i++ // the block's lines under it (what to do about it)
			}
			continue
		}
		out = append(out, line)
	}
	if !put {
		at := 0
		if len(out) > 0 && strings.HasPrefix(out[0], "[Chimera VMC:") {
			at = 1
		}
		out = slices.Insert(out, at, mine)
	}
	return out, changed
}

// vmcBriefNothingBack is why the ratchet's undo of a round put nothing back, for the brief: "round 3's reply
// didn't write machine.blend itself, and Chimera puts back only what a reply wrote".
func vmcBriefNothingBack(pb *vmcChatPutBackNote) string {
	if pb.Why != "" {
		return pb.Why
	}
	by := map[string][]string{}
	var order []string
	for _, f := range pb.Left {
		if by[f.Why] == nil {
			order = append(order, f.Why)
		}
		by[f.Why] = append(by[f.Why], f.Path)
	}
	var out []string
	for _, why := range order {
		what := vmcChatAnd(by[why])
		switch why {
		case vmcChatLeftNotWritten:
			out = append(out, fmt.Sprintf("round %d's reply didn't write %s itself, and Chimera puts back only what a reply wrote", pb.Round, what))
		case vmcChatLeftChanged:
			out = append(out, fmt.Sprintf("%s changed after round %d's reply wrote %s", what, pb.Round, vmcPick(len(by[why]), "it", "them")))
		case vmcChatLeftNew:
			out = append(out, fmt.Sprintf("round %d made %s (round %d had no such file)", pb.Round, what, pb.Back))
		case vmcChatLeftGone:
			out = append(out, fmt.Sprintf("%s %s gone", what, vmcPick(len(by[why]), "is", "are")))
		default:
			out = append(out, fmt.Sprintf("%s %s a link, which Chimera never writes through", what, vmcPick(len(by[why]), "is", "are")))
		}
	}
	if len(out) == 0 {
		return fmt.Sprintf("round %d's reply didn't write any of its files itself", pb.Round)
	}
	return strings.Join(out, "; ")
}

func vmcPick(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func vmcChatPaths(files []vmcChatFileSum) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

// vmcChatPutBackHolds says whether every file the ratchet's undo put back still holds what it was given.
func vmcChatPutBackHolds(project string, pb *vmcChatPutBackNote) bool {
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return false
	}
	for _, f := range pb.Files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil || vmcChatSum(b) != f.Sum {
			return false
		}
	}
	return true
}

// vmcBriefFreshBreaks are the settled parts a round broke itself (it changed them), not a break that stood
// from before, and the spaces kept empty it filled (as their parts are named, "empty:" and the name).
func vmcBriefFreshBreaks(r VMCRound) []string {
	var out []string
	for _, b := range r.Broken {
		if vmcBrokenFresh(r, b) && !slices.Contains(out, b.Part) {
			out = append(out, b.Part)
		}
	}
	return out
}

// vmcBriefHoldsAgain is ", and Bucket holds again" for the parts a round broke itself, once it's undone (a
// space kept empty that it filled named as one: "the space kept empty "gap"").
func vmcBriefHoldsAgain(r VMCRound) string {
	parts := vmcBriefFreshBreaks(r)
	for i, p := range parts {
		if name, ok := strings.CutPrefix(p, vmcEmptyPrefix); ok {
			parts[i] = fmt.Sprintf("the space kept empty %q", name)
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return ", and " + parts[0] + " holds again"
	}
	return ", and " + vmcChatAnd(parts) + " hold again"
}

// vmcBriefBrokenOf says whether a brief's line is the head of a BROKEN line about parts in fresh: "BROKEN:
// Bucket turned …", "BROKEN? Stick resized …", "BROKEN: A, B and C moved … together", "BROKEN too: A, B …".
func vmcBriefBrokenOf(line string, fresh []string) bool {
	// A space kept empty that the round filled: "BROKEN: something now fills the space kept empty "NAME" …".
	if r, ok := strings.CutPrefix(line, "BROKEN: something now fills the space kept empty "); ok {
		for _, p := range fresh {
			if name, ok := strings.CutPrefix(p, vmcEmptyPrefix); ok && strings.HasPrefix(r, strconv.Quote(name)+" ") {
				return true
			}
		}
		return false
	}
	rest := ""
	for _, label := range []string{"BROKEN: ", "BROKEN? ", "BROKEN too: "} {
		if r, ok := strings.CutPrefix(line, label); ok {
			rest = r
			break
		}
	}
	if rest == "" {
		return false
	}
	for _, p := range fresh {
		if name, ok := strings.CutPrefix(p, vmcEmptyPrefix); ok {
			p = fmt.Sprintf("the space kept empty %q", name) // as "BROKEN too:" names it
		}
		if r, ok := strings.CutPrefix(rest, p); ok && (r == "" || strings.HasPrefix(r, " ") || strings.HasPrefix(r, ",") || strings.HasPrefix(r, ".")) {
			return true
		}
	}
	return false
}

var vmcBriefPictureNameRe = regexp.MustCompile(`\s*\(brief-[0-9]+\.png\)`)

// vmcBriefNoHiddenPaths takes out of the brief the files of the visual memory's own it names: hidden from
// the model's tools, they'd only make it try them ("Work from round 2's state, kept at .vmc/rounds/0002/…").
func vmcBriefNoHiddenPaths(lines []string) []string {
	for i, line := range lines {
		if at := strings.Index(line, ", kept at .vmc/"); at >= 0 {
			end := strings.LastIndex(line, ".")
			if end > at {
				lines[i] = line[:at] + line[end:]
			} else {
				lines[i] = line[:at] + "."
			}
		}
	}
	return lines
}

// vmcBriefPicturesLine is the brief's line on its pictures as the chat sends them: after any of the
// message's own (so not by their files' names, which the model can't open), or none when none go.
func vmcBriefPicturesLine(lines []string, pictures bool) []string {
	out := lines[:0]
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, "Pictures: "); ok {
			if !pictures {
				continue
			}
			line = "The visual memory's pictures, after any of this message's own: " + vmcBriefPictureNameRe.ReplaceAllString(rest, "")
		}
		out = append(out, line)
	}
	return out
}

// vmcBriefLead is what the brief says first, after its first line, when its record isn't the subject as it is
// now: the snap of the last reply failed (the chat's record keeps why), or the subject changed since the
// round the visual memory stands at (the person's own change between messages, say) and isn't pictured yet.
// "" when neither.
func vmcBriefLead(ctx context.Context, l *VMCLedger, lastN int, rec vmcChatRecord, subject string) string {
	if f := rec.Failed; f != nil && f.Round >= lastN {
		return fmt.Sprintf("Chimera couldn't picture the last reply's work (%s): this record stops at round %d, before it.",
			strings.TrimSuffix(vmcChatShort(f.Why, 200), "."), lastN)
	}
	if subject == vmcChatReplyPage {
		return "" // the page is in the replies themselves
	}
	if vmcChatChangedSince(ctx, l, rec) {
		what := l.Rig.Subject + " has"
		if l.Rig.Kind == "page" || l.Rig.Kind == "script" { // kept with the files of its folder
			what = l.Rig.Subject + " or the files beside it have"
		}
		return fmt.Sprintf("%s changed since round %d, and this record doesn't show that yet: Chimera pictures it after the next reply.", what, lastN)
	}
	return ""
}

// vmcChatChangedSince says whether the subject changed since the chat's visual memory last left it
// (vmcChatStandsAt). It's kept again (as a snap keeps it) only when the times of its files, or of its folder,
// say it may have: a message's brief mustn't copy a big project every time.
func vmcChatChangedSince(ctx context.Context, l *VMCLedger, rec vmcChatRecord) bool {
	n, last, err := l.Last()
	if err != nil {
		return false
	}
	since := last.At // what it kept is older than the round; a file written since is newer, or as new
	maybe := false
	dirs := map[string]bool{path.Dir(path.Clean(strings.ReplaceAll(l.Rig.Subject, "\\", "/"))): true}
	for _, rel := range vmcChatFilesIn(l.StateDir(n)) {
		if rel == "state.blend" && l.Rig.Kind != "blend" {
			continue // a script's or a model's built scene: not a file of the project's
		}
		st, err := os.Lstat(filepath.Join(l.Project, filepath.FromSlash(rel)))
		if err != nil || !st.ModTime().Before(since) {
			maybe = true
			break
		}
	}
	if !maybe && (l.Rig.Kind == "page" || l.Rig.Kind == "script") {
		for d := range dirs {
			if st, err := os.Lstat(filepath.Join(l.Project, filepath.FromSlash(d))); err == nil && !st.ModTime().Before(since) {
				maybe = true // a file added beside it, or taken away
			}
		}
	}
	if !maybe {
		return false
	}
	sum, err := vmcChatSumNow(ctx, l)
	if err != nil {
		return ctx.Err() == nil // it can't be kept as it is: it changed (a snap will say why)
	}
	at, err := vmcChatStandsAt(l, rec)
	return err == nil && sum != at
}

// vmcBriefClean is the brief's words with what isn't text made spaces: control characters (a part named with
// an escape sequence would reach a terminal as one) and the marks that turn text's direction, so no quoted
// name or page text can hide or reorder words. Lines and tabs stay.
func vmcBriefClean(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f || r >= 0x80 && r <= 0x9f, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x2028 || r == 0x2029:
			return ' '
		}
		return r
	}, s)
}

// ---------- saving the message ----------

// briefSave saves a chat as Start made it (sess, with this message and its reply). For a chat that has a
// visual memory, or had one when it was read, it's saved over the chat as it is now, so what changed of it
// meanwhile stands: its switches, subject and round (the person can change them while a brief is made, up to
// a minute and more), its Auto compact and its summary (Compact this chat, or Undo), a folder it was given
// meanwhile, and the messages before this one as they're saved now
// (a snap's round and line on a reply). kept is how many of sess's messages are from the chat as it was read
// (the rest are this message and its reply); folder is the folder it had then. Every other chat is saved as
// Start always saved it.
func (g *GenManager) briefSave(sess *Session, kept int, folder string) error {
	store := g.app.sessions
	_, err := store.Update(sess.ID, func(s *Session) {
		if s.VMC == nil && sess.VMC == nil {
			*s = *sess
			return
		}
		merged := *sess
		merged.VMC = s.VMC
		merged.AutoCompact = s.AutoCompact
		if s.Compact == nil || s.Compact.Upto <= kept {
			merged.Compact = s.Compact // compacted, or undone, meanwhile; Start drops one that its cut went into
		}
		if sess.Folder == folder && s.Folder != "" {
			merged.Folder = s.Folder
		}
		merged.Messages = slices.Clone(sess.Messages)
		for i := 0; i < kept && i < len(s.Messages) && i < len(merged.Messages); i++ {
			if s.Messages[i].Role == merged.Messages[i].Role && s.Messages[i].At.Equal(merged.Messages[i].At) {
				merged.Messages[i] = s.Messages[i]
			}
		}
		*s = merged
	})
	if errors.Is(err, fs.ErrNotExist) {
		return store.Save(sess) // a new chat, or one taken away meanwhile: as it always was
	}
	return err
}

// briefLedger opens a chat's visual memory, where vmc_chat.go keeps it (vmcChatPlace): its folder's .vmc
// (ChatVMC.Dir, relative to the folder), or, for the chat's newest page in a reply (subject "reply-page"),
// the ledger in .vmc/ledger with .vmc/reply-page as its project and index.html as its subject.
// errBriefNoSubject when the chat hasn't picked one, errBriefNoRound when there's no ledger yet; one of
// another subject (the chat's changed and its new ledger isn't made) isn't this chat's brief.
func briefLedger(folder string, v *ChatVMC) (*VMCLedger, error) {
	if strings.TrimSpace(folder) == "" || v == nil {
		return nil, errBriefNoFolder
	}
	if v.Subject == "" {
		return nil, errBriefNoSubject
	}
	project, dir, subject := folder, v.Dir, v.Subject
	if v.Subject == "reply-page" {
		project, subject = filepath.Join(folder, ".vmc", "reply-page"), "index.html"
		if dir == "" {
			dir = ".vmc/ledger"
		}
	}
	if dir == "" {
		dir = ".vmc"
	}
	rel := filepath.Clean(filepath.FromSlash(dir))
	if filepath.IsAbs(rel) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("its folder %q isn't one inside the chat's", dir)
	}
	ldir := filepath.Join(folder, rel)
	if !fileExists(filepath.Join(ldir, "vmc.json")) {
		return nil, errBriefNoRound
	}
	l, err := OpenVMC(project, ldir)
	if err != nil {
		return nil, err
	}
	if path.Clean(filepath.ToSlash(l.Rig.Subject)) != path.Clean(filepath.ToSlash(subject)) {
		return nil, fmt.Errorf("it's of %s, not %s", l.Rig.Subject, subject)
	}
	return l, nil
}

// briefUnderLock is what RebuildBrief does (vmc.go: the ledger read again under its lock, the budget
// kept for later snaps, the brief and ledger.md made), with the brief's pictures read before the lock
// goes: every snap and every brief writes them again, so read after it they could be another brief's.
// picErr is a picture that couldn't be read: the words go without the pictures then.
func briefUnderLock(ctx context.Context, l *VMCLedger, budget VMCBudget) (out VMCBriefOut, files [][]byte, picErr, err error) {
	unlock, err := l.Lock(ctx)
	if err != nil {
		return VMCBriefOut{}, nil, nil, err
	}
	defer unlock()
	if err := l.load(true); err != nil {
		return VMCBriefOut{}, nil, nil, err
	}
	if _, _, err := l.Last(); err != nil {
		return VMCBriefOut{}, nil, nil, errBriefNoRound
	}
	if l.Rig.Budget == nil || *l.Rig.Budget != budget {
		b := budget
		l.Rig.Budget = &b
		if err := l.SaveRig(); err != nil {
			return VMCBriefOut{}, nil, nil, err
		}
	}
	if out, err = vmcBriefMake(l, budget); err != nil {
		return VMCBriefOut{}, nil, nil, err
	}
	if err := l.WriteLedgerMD(); err != nil { // the person's history: the brief goes on without it
		log.Printf("vmc: %s's ledger.md: %v", l.Dir, err)
	}
	for _, p := range out.Pictures {
		data, err := briefFile(l, p)
		if err != nil {
			return out, nil, err, nil
		}
		files = append(files, data)
	}
	return out, files, nil, nil
}

// briefFile reads one of the brief's pictures: a plain file in the ledger's folder.
func briefFile(l *VMCLedger, p string) ([]byte, error) {
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) || !vmcInside(l.Dir, p) || p == l.Dir {
		return nil, fmt.Errorf("its picture %s isn't in its folder", filepath.Base(p))
	}
	st, err := os.Lstat(p)
	switch {
	case err != nil:
		return nil, err
	case !st.Mode().IsRegular() || st.Size() > vmcBriefFileMax:
		return nil, fmt.Errorf("its picture %s isn't a picture file it can read", filepath.Base(p))
	}
	return os.ReadFile(p)
}

// briefCopy is one of the brief's pictures as it's sent and kept: a JPEG (all the picture machinery
// sends, engine_pictures.go), its see-through parts on the brief's own mid grey, at most 1,024 px
// across with both sides multiples of 32 (as Brief makes them; anything else is resampled to that,
// as engineCopy does, so a Qwen gets no black bars), at vmcBriefQuality.
func briefCopy(data []byte) ([]byte, int, int, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > vmcSizeMax*vmcSizeMax {
		return nil, 0, 0, fmt.Errorf("a picture %d × %d is too big to send", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, err
	}
	pic := vmcNRGBA(img)
	if b := pic.Bounds(); b.Dx() > describePx || b.Dy() > describePx {
		pic = shrink(pic, describePx)
	}
	b := pic.Bounds()
	w, h := side32(b.Dx()), side32(b.Dy())
	if w != b.Dx() || h != b.Dy() {
		pic = resample(pic, w, h)
	}
	fillBehind(pic, color.NRGBA{R: 128, G: 128, B: 128, A: 255})
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, pic, &jpeg.Options{Quality: vmcBriefQuality}); err != nil {
		return nil, 0, 0, err
	}
	return buf.Bytes(), w, h, nil
}

// briefBudget is whom a message's brief is made for: an engine's chat that sees, or an Ollama model
// named outright that sees, gets pictures to fit (briefBudgetFor); anything else, words. limit is
// what one picture is counted at most (pictureTokens): the engine's vision_max_tokens, or Ollama's.
func (a *App) briefBudget(req chatReq, engine string, engineSees bool) (VMCBudget, int) {
	if engine != "" {
		spec, ok := a.engines.Spec(engine)
		if !ok {
			return briefWords, 0
		}
		return briefBudgetFor(engineSees, vmcBriefParams, spec.context()), spec.visionMax()
	}
	if _, isEngine := engineID(req.Model); req.Model == "" || isEngine {
		return briefWords, 0 // Best available, or an engine's chat sending a picture to a Head
	}
	route := a.picturesRoute(req)
	if !route.sees {
		return briefWords, 0
	}
	m, _ := a.briefModel(req)
	window := m.CtxRoomy
	if window <= 0 {
		window = m.CtxMax
	}
	return briefBudgetFor(true, briefModelParams(m, req.Model), window), ollamaPictureLimit
}

// briefBudgetFor is the brief for a model that sees or not, of params billion parameters, with a
// window of that many tokens (0: not known): pictures, by Qwen's count, to the smaller of 1,500 tokens
// and a tenth of the window, for a model that sees with vmcBriefParams or more; else words.
func briefBudgetFor(sees bool, params float64, window int) VMCBudget {
	if !sees || params < vmcBriefParams {
		return briefWords
	}
	n := vmcBriefMaxTokens
	if window > 0 {
		n = min(n, window/10)
	}
	return VMCBudget{Sees: true, Formula: "qwen", MaxTokens: n}
}

// briefModel is what's known here of the model a chat names: on the computer it runs on (chatModel),
// else, with no computer named, this computer's copy, else a computer in the network that has it (one
// that sees first).
func (a *App) briefModel(req chatReq) (ModelInfo, bool) {
	if m, _, ok := a.chatModel(req); ok {
		return m, true
	}
	if req.Target == "" && a.ollama != nil {
		for _, m := range a.annotate(a.ollama.State().Models) {
			if normModel(m.Name) == normModel(req.Model) {
				return m, true
			}
		}
	}
	if a.node != nil {
		var found ModelInfo
		ok := false
		for _, d := range a.node.devices() {
			if req.Target != "" && d.ID != req.Target {
				continue
			}
			for _, m := range d.Models {
				if normModel(m.Name) == normModel(req.Model) && (!ok || m.HasCap("vision") && !found.HasCap("vision")) {
					found, ok = m, true
				}
			}
		}
		if ok {
			return found, true
		}
	}
	return ModelInfo{Name: req.Model}, false
}

// briefModelParams is a model's size in billions of parameters, as the app knows it (ModelInfo.ParamsB,
// from Ollama's parameter_size or /api/show's count, else a guess from its file's size), else as its
// name says ("qwen3.8:27b").
func briefModelParams(m ModelInfo, name string) float64 {
	if b := max(m.ParamsB, parseParamsB(m.ParamSize)); b > 0 {
		return b
	}
	if s := modelSizeRe.FindStringSubmatch(strings.ToLower(name)); s != nil {
		return parseParamsB(s[1] + "b")
	}
	return 0
}

// briefPicturesFor is a chat as it's sent to req's model, on Ollama: a brief's pictures go only with the
// newest message that has them (briefPicturesNewest), and only to a model its brief makes pictures for
// (briefBudget), so they never make Best available pick a model that sees, and a model that reads pictures
// worse than words (gemma4:12b), or doesn't see, gets none, with no line in their place.
func (a *App) briefPicturesFor(history []ChatMessage, req chatReq) []ChatMessage {
	if !slices.ContainsFunc(history, func(m ChatMessage) bool { _, b := splitBrief(m.pictures()); return len(b) > 0 }) {
		return history
	}
	if b, _ := a.briefBudget(req, "", false); b.Formula != briefWords.Formula {
		return briefPicturesNewest(history)
	}
	return briefPicturesOnly(history, -1)
}

// briefPicturesNewest is a chat as sent with only the newest brief's pictures: those of the newest message
// that has any, which show the visual memory as it stands. An older message's words go as they went; its
// brief's pictures, of a round long past, don't, so they never take a place among Ollama's 8 pictures a
// request (nor push a message's own out, or swap them for a line), nor an engine's window. Only the message
// before the newest changes from one turn to the next. A chat with no brief pictures goes exactly as it is.
func briefPicturesNewest(history []ChatMessage) []ChatMessage {
	for i := len(history) - 1; i >= 0; i-- {
		if _, b := splitBrief(history[i].pictures()); len(b) > 0 {
			return briefPicturesOnly(history, i)
		}
	}
	return history
}

// briefPicturesOnly is history with the brief's pictures of every message but keep's taken out (-1: all of
// them); each message's own stay, and its words.
func briefPicturesOnly(history []ChatMessage, keep int) []ChatMessage {
	var out []ChatMessage
	for i := range history {
		if i == keep {
			continue
		}
		own, brief := splitBrief(history[i].pictures())
		if len(brief) == 0 {
			continue
		}
		if out == nil {
			out = append([]ChatMessage(nil), history...)
		}
		ex := *out[i].extra
		ex.pictures = own
		if len(ex.pictures) == 0 && ex.room == "" && len(ex.rounds) == 0 {
			out[i].extra = nil // as a message without a brief goes
		} else {
			out[i].extra = &ex
		}
	}
	if out == nil {
		return history
	}
	return out
}

// briefPictures are a message's brief's pictures, marked as the brief's (sentPictures' last ones).
func briefPictures(m SessionMessage) []SentPicture {
	_, brief := splitBrief(sentPictures(SessionMessage{VMCPictures: m.VMCPictures}))
	return brief
}

// briefAfter is a message as a compacted chat sends it: one from before the compaction c (written no
// later than it) goes without its brief, since the next message's brief covers it; one since keeps
// its own, as it went. A message written again keeps its time, so a reply written again after the
// compaction goes as its message went after it: the message itself is sent whole (Start), its brief
// included, and on later turns without it.
func briefAfter(c *Compaction, m SessionMessage) SessionMessage {
	if c == nil || m.At.After(c.At) || m.VMCLine == "" && len(m.VMCPictures) == 0 {
		return m
	}
	m.VMCLine, m.VMCPictures = "", nil
	return m
}
