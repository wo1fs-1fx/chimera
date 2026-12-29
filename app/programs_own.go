package main

// A Blender of a chat's own (Dec 29 2026; "Work in Blender" under Session → Connectors, then "One of its own"): the second way for a
// chat's model to work in Blender, beside the one the person has open (programs_chat.go). Chimera starts it without a window, behind
// the fence that scripts have (programs_own_run.go), and the model builds in it with the same server and the same tools. The fence
// holds it to the chat's folder, so nothing has to be asked: that's the rule run_script goes by. Nobody has to click "Allow"
// thirty times for a room, and what the person has open in Blender stays theirs.
//
// What's different for the model:
//
//   - There's no window to take a picture of. blender_look shows it the scene from a side it picks, also before there's a lamp or a
//     camera, and a room without the walls that stand in the way.
//   - After a script that built or moved something Chimera measures the scene (measure in programs_own.py), and says only what's
//     wrong, by name and number: a chair that floats, a table that was built twice. Models mended what a program had named; what
//     somebody had only seen in a picture they mostly made worse (the tests of Dec 27).
//   - The scene is saved in the chat's folder after each script, and once a reply that changed it is over there's a 3D model of it
//     too, which shows under the reply.
//
// As a program it's one more, with an ID of its own in Session.WorkIn, and a chat has the one or the other. Its server is started for
// each such Blender, and once more, for no Blender at all, to hear which tools it has.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	ownBlenderID = "blender-own"
	ownLookTool  = "look" // Chimera's own tool there, beside the server's
)

// ownBlenderProgram is that Blender as a program Chimera knows. Nothing listens on port 1, so the server that's asked which tools it
// has finds no Blender, and no call can go the way of an open program, whose server would find the person's own where that usually
// listens.
var ownBlenderProgram = outsideProgram{
	ID: ownBlenderID, Of: "blender", Name: "Blender", Port: 1, PortIn: ownPortIn,
	Server: map[string][]string{"mac": ownPrograms[0].Server["mac"]},
	About:  []string{"blender", "blend", "3d", "render", "mesh", "viewport", "sculpt", "bpy"},
	First:  []string{"get_objects_summary", "get_object_detail_summary", "execute_blender_code", ownLookTool},
	Then:   []string{"search_api_docs", "get_python_api_docs"},
	Looks:  []string{"get_objects_summary", "get_object_detail_summary", "search_api_docs", "get_python_api_docs", "search_manual_docs", ownLookTool},
	Tools:  ownBlenderWords, Runs: "execute_blender_code", Script: "bpy", Things: blenderThings, InFile: blenderFile, Note: ownBlenderNote,
	Ours: []mcpTool{{Name: ownLookTool, Schema: json.RawMessage(`{"type":"object","properties":{"from":{"type":"string","enum":["corner","above","front","back","left","right","camera"]},"of":{"type":"string"}},"required":[]}`)}},
}

// ownBlenderWords are the tools there, in Chimera's words: those of the open one that work without a window, by the same names, and
// the look. What isn't here isn't used: what else a server may come to do outside the fence nobody here has seen.
var ownBlenderWords = func() map[string]programWords {
	out := map[string]programWords{}
	for _, tool := range []string{"get_objects_summary", "get_object_detail_summary", "execute_blender_code", "search_api_docs", "get_python_api_docs", "search_manual_docs"} {
		w := blenderWords[tool]
		w.Name = cmp.Or(w.Name, tool)
		out[tool] = w
	}
	with := func(tool string, change func(w *programWords)) {
		w := out[tool]
		change(&w)
		out[tool] = w
	}
	with("get_objects_summary", func(w *programWords) {
		w.What = "List what's in the scene: its collections, and each object's name, type and parent. Look here first."
		w.Did = "Looked at what's in its own Blender's scene"
	})
	with("get_object_detail_summary", func(w *programWords) {
		w.What = "Look closely at one object: where it is, its rotation, its scale, its size in metres, its modifiers and materials."
		w.Did = "Looked at `{name}` in its own Blender"
	})
	with("execute_blender_code", func(w *programWords) {
		w.What = "Run Python (bpy) in this chat's own Blender: it's the only way to change the scene. One part of the work to a script. " +
			"To hear something back, print it, or put a dict in result, like result = {\"objects\": len(bpy.data.objects)}. When it goes wrong you're told at which line."
		w.Did, w.Does = "Ran a script in its own Blender", "runs scripts in a Blender of its own"
	})
	out[ownLookTool] = programWords{
		Name: "blender_look", Also: []string{"get_viewport_screenshot", "get_screenshot_of_area_as_image", "blender_screenshot", "render_viewport_to_path", "render_thumbnail_to_path", "blender_render", "blender_quick_render"},
		What: "See the scene: a picture from the side you pick, of everything or of one thing. It works before there's a lamp or a camera, and changes nothing. " +
			"In a room the walls on that side and the ceiling are left out, so that you see in.",
		Args: map[string]string{"from": "Where to look from. corner, above one corner, is the default and shows the most; above is like a floor plan; camera is what the scene's own camera sees.",
			"of": "One object's name, or how the names of its parts begin, to see it from close by. Leave it out for everything."},
		Do: "look at the scene", Now: "Looking at its scene…", Did: "Looked at its scene", Does: "sees its scene, from a side or through its camera"}
	return out
}()

// ownBlenderNote is what a chat's model is told of a Blender of its own: what the open one's note says, and what's different here.
func ownBlenderNote(called func(tool string) string) string {
	list, run, look := called("get_objects_summary"), called("execute_blender_code"), called(ownLookTool)
	parts := []string{
		"You work in a Blender of this chat's own. It runs on the person's computer without a window: nobody sees it but you, and nothing you do in it has to be approved.",
		"Build in small steps, one part to a script: the floor and the walls, then a table, then its chairs. Blender counts in metres and z is up: give things their real size (a door is 2 m high, a table 0.75 m) and stand them on the floor, z = 0. Name everything you make, and find it again by that name.",
	}
	if list != "" {
		parts[0] += " Look first: " + list + " lists what's in its scene, which is empty at the start."
	}
	if run != "" {
		parts[0] += " Only " + run + " changes anything there: code you just write in your reply does nothing."
	}
	seen := "After a script that built or moved something you're told what Chimera measured to be wrong in the scene, by name and number: put that right first."
	if look != "" {
		seen = "After each step look at what came of it with " + look + ": from the corner, from above or from any side, at all of it or at one thing by its name. Put right what looks wrong before you go on. " + seen
	}
	return strings.Join(append(parts, seen,
		"When a script goes wrong you're told the line. What stands before it was done, so mend that line and go on from there: all of it once more would make things twice.",
		"The scene is saved in the chat's folder by itself after each script, and the person gets it with a 3D model of it: don't save or export it yourself. "+
			"For a finished picture give the scene lamps and a camera and render it to \"//picture.png\". A script has two minutes and no internet. It reads and writes only in the chat's folder, where what was there before stays as it is."), "\n\n")
}

// ownToolNamed is the tool that only a Blender of a chat's own has, by its name in a chat.
func ownToolNamed(name string) string {
	if name == ownBlenderWords[ownLookTool].Name {
		return ownLookTool
	}
	return ""
}

// given are the tools a chat can be given of a program: its server's, and where Chimera has some of its own too, those and only the
// server's that it has words for.
func (p *outsideProgram) given(tools []mcpTool) []mcpTool {
	if p.Of == "" {
		return tools
	}
	out := slices.DeleteFunc(slices.Clone(tools), func(t mcpTool) bool { _, ok := p.Tools[t.Name]; return !ok })
	return append(out, p.Ours...)
}

// oneWay leaves of two ways to work in one program the one that came last.
func (s *ProgramStore) oneWay(in []string) (out []string) {
	of := func(id string) string {
		if p := s.program(id); p != nil {
			return cmp.Or(p.Of, p.ID)
		}
		return id
	}
	for i, id := range in {
		if !slices.ContainsFunc(in[i+1:], func(later string) bool { return of(later) == of(id) }) {
			out = append(out, id)
		}
	}
	return out
}

// ---------- a reply that works in one ----------

// ownUse is what a reply does in its chat's own Blender.
type ownUse struct {
	done     func()         // lets go of it (ownBlenders.uses)
	asked    string         // the person's newest message
	built    int            // scripts that built or moved something
	changed  bool           // the scene is another than before
	pictures []string       // those its scripts left in the chat's folder
	told     map[string]int // how often each fault was told
	open     bool           // some were told and not put right yet
	missing  int            // and that there's no lamp or no camera: 1 while it built, 2 as it rendered
	named    bool           // where the scene is saved
}

// ownWorks is the chat, while it works in a Blender of its own: the switch counts at once, and a chat can be gone.
func (ts *toolSet) ownWorks() (*Session, bool) {
	sess, err := ts.app.sessions.Get(ts.permits.chat)
	return sess, err == nil && slices.Contains(sess.WorkIn, ownBlenderID)
}

// ownBlender has the chat's own Blender ready for a call, for the caller alone until leave. script: it's one of the model's. news is
// what the model is to know of how it began.
func (ts *toolSet) ownBlender(ctx context.Context, p *outsideProgram, script bool) (b *ownBlender, leave func(), news string, err error) {
	o := &ts.app.programs.own
	chat := ts.permits.chat
	if _, ok := ts.ownWorks(); !ok {
		return nil, nil, "", errOwnOff
	}
	folder, err := ts.ownFolder()
	if err != nil {
		return nil, nil, "", err
	}
	if ts.blender == nil {
		ts.blender = &ownUse{done: o.uses(chat), told: map[string]int{}}
		if sess, err := ts.app.sessions.Get(chat); err == nil {
			for _, m := range sess.Messages {
				if m.Role == "user" && m.By == "" {
					ts.blender.asked = m.Content
				}
			}
		}
	}
	for {
		if b, err = o.place(ctx, chat, ts.say); err != nil {
			return nil, nil, "", err
		}
		select {
		case b.live.turn <- struct{}{}:
		case <-b.live.off.Done(): // it's being ended: another takes its place
			continue
		case <-ctx.Done():
			return nil, nil, "", ctx.Err()
		}
		if b.live.off.Err() == nil {
			break
		}
		<-b.live.turn
	}
	if b.sleeper != nil {
		b.sleeper.Stop()
	}
	leave = func() {
		o.sleeps(b)
		<-b.live.turn
	}
	if sess, ok := ts.ownWorks(); !ok {
		err = errOwnOff
	} else if b.runs() && b.folder == folder {
		if news, err = b.goesOn(ctx, ts.app.programs.use(p), p); err == nil && script {
			err = ts.ownFencedAnew(ctx, b, p)
		}
	} else {
		b.close() // for the folder the chat had
		sc := o.scene(chat, folder, sess.OwnScene)
		ts.say("Starting a Blender for this chat…")
		if err = b.start(ctx, ts.app, p, sc); err == nil {
			switch {
			case strings.HasPrefix(b.began, "unreadable"):
				news = "The scene that was saved before can't be opened, so this one begins empty. The old file is still there, as " + nameInWords(strings.TrimPrefix(b.began, "unreadable: ")) + "."
			case b.began == "new" && sess.OwnScene != nil:
				news = "The scene from before isn't in this chat's folder any more, so this one begins empty."
			}
		}
	}
	if err != nil {
		b.close()
		o.lets(b)
		return nil, nil, "", err
	}
	return b, leave, news, nil
}

// goesOn has one that runs ready for the next call: its server, should that have ended, and the scene as it's in the chat's folder,
// which the person may have opened in their own Blender and changed.
func (b *ownBlender) goesOn(ctx context.Context, at string, p *outsideProgram) (news string, err error) {
	if at == "" {
		return "", errOwnOff
	}
	if err := b.live.ready(ctx, append([]string{at}, p.Args...), nil); err != nil || !b.saved {
		return "", err
	}
	var x struct {
		How   string `json:"how"`
		Other string `json:"other"` // where one lies now that can't be opened
	}
	if err := b.ask(ctx, &x, ownAsideMost, "fresh"); err != nil {
		return "", err
	}
	switch x.How {
	case "opened":
		news = "The scene's file in the chat's folder was changed since your last script, by the person or by another program: this goes on from there, so look at it before you change it."
	case "unreadable":
		news = "The scene's file in the chat's folder was changed since your last script, and can't be opened any more. It's still there, as " + nameInWords(x.Other) + "; this goes on from what was here."
	}
	return news, nil
}

// newThere says whether something is in the chat's folder that its fence doesn't keep a script from, and that's neither its scene nor
// what its scripts made: it came there since the fence was made, or somebody else has changed it.
func (b *ownBlender) newThere() bool {
	for n := range thingsIn(b.folder) {
		if !b.kept[n] && (!b.scene.itsOwn(n) || b.scene.owns(n) && !b.saved) {
			return true
		}
	}
	return false
}

// ownFencedAnew starts the chat's Blender again when something new is in the chat's folder, a picture the person attached to this
// message say, or one of its scripts' that they have drawn on since: the next script would write over it. What's in it is saved
// before that, if it's nowhere else.
func (ts *toolSet) ownFencedAnew(ctx context.Context, b *ownBlender, p *outsideProgram) error {
	if !b.newThere() {
		return nil
	}
	if b.unsaved || b.saved && !fileOrDir(filepath.Join(b.folder, b.name+".blend")) {
		var why string
		if err := b.ask(ctx, &why, ownAsideMost, "keep"); err != nil {
			return err
		}
		if why != "" { // it can't be, and would be lost
			return nil
		}
		b.saved = true
		ts.ownNoted(b, b.scene)
	}
	var had *OwnScene
	if b.saved {
		had = &b.scene
	}
	ts.say("Starting this chat's Blender again, since there's something new in the chat's folder…")
	b.close()
	return b.start(ctx, ts.app, p, ts.app.programs.own.scene(b.chat, b.folder, had))
}

// scene is what a chat's scene is called in a folder, a name no other chat's Blender writes there at the time.
func (o *ownBlenders) scene(chat, folder string, had *OwnScene) OwnScene {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.names == nil {
		o.names = map[string]string{}
	}
	sc := had.sceneIn(folder, func(name string) bool {
		whose := o.names[filepath.Join(folder, name)]
		return whose != "" && whose != chat
	})
	o.names[filepath.Join(folder, sc.Name)] = chat
	return sc
}

// ownFolder is the chat's folder by its real path, made when it has none: a Blender of the chat's own is held to it, so it can't be
// one that private things are in.
func (ts *toolSet) ownFolder() (string, error) {
	if ts.folder == "" {
		if ts.makeFolder == nil {
			return "", errors.New("this chat has no folder, and Chimera can't make one here")
		}
		folder, err := ts.makeFolder()
		if err != nil {
			return "", fmt.Errorf("this chat has no folder, and Chimera couldn't make one (%s)", osWords(err))
		}
		ts.folder = folder
	}
	real, err := filepath.EvalSymlinks(ts.folder)
	if st, serr := os.Stat(ts.folder); err != nil || serr != nil || !st.IsDir() {
		return "", fmt.Errorf("this chat's folder, `%s`, isn't there now (is it on a drive that isn't connected?)", tellPath(ts.folder))
	}
	if holdsHome(real) || diskTop(real) || ts.holdsShut(real) != "" {
		return "", fmt.Errorf("this chat's folder, `%s`, holds private things, and a Blender of its own could read all of it: the person can give the chat another folder (Session → Files)", tellPath(ts.folder))
	}
	return real, nil
}

// ownTool runs a call in the chat's own Blender.
func (ts *toolSet) ownTool(ctx context.Context, p *outsideProgram, t ProgramTool, raw json.RawMessage) (string, string, bool) {
	w := p.Tools[t.Name]
	args, _, wrong := programMeant(raw, t.Def, t.Name == p.Runs)
	couldnt := "Couldn't " + cmp.Or(w.Do, "use "+t.Name) + " in its own Blender"
	switch {
	case wrong != "":
		return wrong, "Couldn't read what it asked " + p.Name + " for", true
	case w.Do == "":
		return "Nothing was done: there's no " + t.ID + " in a Blender of a chat's own any more.", couldnt, true
	case ts.permits == nil || ts.permits.gen == nil || ts.permits.chat == "": // a job, a step for somebody else
		return errNobodyHere.Error(), couldnt, true
	case t.Name == p.Runs && strings.TrimSpace(fmt.Sprint(args["code"])) == "":
		return "Nothing was run: code was empty.", couldnt, true
	}
	b, leave, news, err := ts.ownBlender(ctx, p, t.Name == p.Runs)
	if err != nil {
		return ownWrong(fmt.Errorf("%w: %w", errOwnStart, err), couldnt)
	}
	defer leave()
	tell, shown, bad := "", "", false
	switch t.Name {
	case ownLookTool:
		tell, shown, bad = ts.ownLook(ctx, b, p, args, couldnt)
	case p.Runs:
		tell, shown, bad = ts.ownScript(ctx, b, p, t, w, args, couldnt)
	default:
		i := slices.IndexFunc(b.live.tools, func(x mcpTool) bool { return x.Name == t.Name })
		if i < 0 {
			return "Nothing was done: Blender's server has no " + t.Name + " any more.", couldnt, true
		}
		said, err := b.call(ctx, t.Name, p.filled(b.live.tools[i], args), ownAsideMost)
		if err != nil {
			return ownWrong(err, couldnt)
		}
		tell, shown, bad = ts.programSaid(ctx, p, t, w, args, said)
	}
	if news != "" {
		tell = news + "\n" + tell
	}
	return tell, shown, bad
}

// errOwnStart is that Blender couldn't be had at all, so that nothing was done.
var errOwnStart = errors.New("this chat's own Blender couldn't be had")

// ownWrong is what came of a call that Blender didn't get to the end of, for the model and in a line for the page.
func ownWrong(err error, couldnt string) (string, string, bool) {
	const again = " The next call starts it again, with the scene as it was after the last script that ran to its end: nothing of this one is in it."
	var slow errOwnSlow
	switch {
	case errors.Is(err, errOwnOff):
		return "The person has switched Work in Blender off for this chat, or changed what it works in, so nothing was done. Go on without it, and don't ask for it.", couldnt + programOff, true
	case errors.Is(err, context.Canceled):
		return "Stopped: the person stopped the reply. What wasn't saved by then isn't in the scene.", couldnt + ": you stopped it", true
	case errors.Is(err, errOwnStart):
		why := strings.TrimPrefix(err.Error(), errOwnStart.Error()+": ")
		return "Nothing was done: this chat's own Blender couldn't be had: " + strings.TrimSuffix(why, ".") + ". Tell the person, and go on without it.", couldnt + ": " + shortLine(why, 160), true
	case errors.As(err, &slow):
		return "It was still running after " + durWords(slow.most) + ", so its Blender was ended." + again + " Do less at a time: fewer or simpler things, a smaller picture, fewer samples, and no loop that may not end.",
			couldnt + ": " + slow.Error(), true
	case errors.Is(err, errTooBig):
		return "It took more memory than this computer has, so its Blender was ended." + again + " Make what it builds coarser: fewer subdivisions, fewer copies.", couldnt + ": it took too much memory", true
	case errors.Is(err, errOwnDrive):
		return "It was filling the drive, so its Blender was ended." + again + " What it had written in the chat's folder is still there: tell the person.", couldnt + ": it was filling the drive", true
	case errors.Is(err, errOwnGone):
		return "Its Blender ended while that ran: it crashed, the script quit it, or it printed far too much." + again + " Don't send the same script once more: do it another way, in smaller parts.", couldnt + ": Blender ended", true
	}
	words, _ := guardWebText(err.Error())
	return "It didn't work: " + words, couldnt, true
}

// ---------- a script ----------

// ownAfter is what programs_own.py's after() found once a script had run.
type ownAfter struct {
	New      int      `json:"new"`
	Gone     int      `json:"gone"`
	Moved    int      `json:"moved"`
	Built    bool     `json:"built"`
	Changed  bool     `json:"changed"`
	Pictures []string `json:"pictures"`
	Unsaved  string   `json:"unsaved"`
	Measured struct {
		Objects int        `json:"objects"`
		Faults  []ownFault `json:"faults"`
		Lit     bool       `json:"lit"`
		Camera  bool       `json:"camera"`
	} `json:"measured"`
}

func (ts *toolSet) ownScript(ctx context.Context, b *ownBlender, p *outsideProgram, t ProgramTool, w programWords, args orchArgs, couldnt string) (string, string, bool) {
	had, was, unsaved := thingsIn(b.folder), leftAs(b.folder, b.name+".blend"), b.unsaved
	b.unsaved = true
	said, err := b.call(ctx, t.Name, args, ownCallMost)
	if err != nil {
		if b.saved { // the files it wrote by then are its own all the same
			ts.ownKeep(b, had)
		}
		words, shown, bad := ownWrong(err, couldnt)
		return words + ts.ownMeanwhile(b, had), shown, bad
	}
	tell, shown, bad := ts.programSaid(ctx, p, t, w, args, said)
	code, _ := args["code"].(string)
	if bad {
		if ownFenced.MatchString(cmp.Or(said.whole, said.Words)) {
			tell += "\nThis Blender is kept to the chat's folder: a script can read there, and write new files and change those it made, but not what was there before. Outside of it it can do nothing, start no other program and reach no internet."
		}
		if strings.Contains(tell, "None of the script ran") {
			b.unsaved = unsaved
			return tell, shown, true
		}
	}
	var x ownAfter
	if err := b.ask(ctx, &x, ownAsideMost, "after", !bad); err != nil {
		if now := leftAs(b.folder, b.name+".blend"); now != "" && now != was { // it's saved before anything else (after in programs_own.py)
			b.saved, b.unsaved, ts.blender.changed = true, false, true
			ts.ownKeep(b, had)
			return tell + ts.ownMeanwhile(b, had) + "\nThe scene is saved with that in it, but it couldn't be looked over (" + strings.TrimSuffix(shortLine(err.Error(), 160), ".") + "). Don't do this once more: go on from there. If the scene holds thousands of things, make them fewer, or join them into one.",
				shown + ", and the scene couldn't be looked over after it", true
		}
		words, _, _ := ownWrong(err, couldnt)
		return tell + "\nThe scene couldn't be saved after it. " + words + ts.ownMeanwhile(b, had), shown + ", and the scene couldn't be saved", true
	}
	b.saved, b.unsaved = b.saved || x.Unsaved == "", x.Unsaved != ""
	ts.ownKeep(b, had)
	tell += ts.ownMeanwhile(b, had)
	u := ts.blender
	x.Pictures, x.Measured.Faults = x.Pictures[:min(len(x.Pictures), madeShown)], x.Measured.Faults[:min(len(x.Measured.Faults), 1000)] // whatever a script made of what measures them
	u.changed = u.changed || x.Changed
	if x.Built {
		u.built++
	}
	for _, f := range x.Pictures {
		u.pictures = append(slices.DeleteFunc(u.pictures, func(o string) bool { return o == f }), f)
	}
	var more []string
	if x.Built && !bad {
		more = append(more, x.words())
	}
	if x.Unsaved != "" {
		more = append(more, "The scene couldn't be saved in the chat's folder: "+shortLine(x.Unsaved, 200)+". Tell the person.")
	} else if !u.named {
		u.named = true
		more = append(more, "It's saved in this chat's folder as `"+b.name+".blend`.")
	}
	if !bad {
		if s := u.faults(x.Measured.Faults); s != "" {
			more = append(more, s)
			shown += ": something is wrong in the scene"
			u.open = true
		} else {
			if x.Built && u.open && len(x.Measured.Faults) == 0 && x.Measured.Objects > 0 {
				u.open = false
				more = append(more, "What was measured wrong before is right now.")
			}
			if s := u.unlit(code, x); s != "" {
				more = append(more, s)
			}
		}
	}
	if len(more) > 0 {
		words, _ := guardWebText(strings.Join(more, " "))
		tell += "\n" + words
	}
	if n := len(x.Pictures); n > 0 { // it sees what it rendered, and the person gets it
		if pic, ok := ownPicture(b.folder, x.Pictures[n-1]); ok {
			tell += "\nIt left the picture `" + x.Pictures[n-1] + "` in the chat's folder, and the person gets it. " + ts.programPicture(ctx, p, pic)
		}
	}
	return tell, shown, bad
}

// ownFenced is an error that comes from the fence.
var ownFenced = regexp.MustCompile(`Operation not permitted|PermissionError|nodename nor servname|Read-only file system`)

// words says what a script did to the scene.
func (x ownAfter) words() string {
	var did []string
	for _, d := range []struct {
		n  int
		of string
	}{{x.New, "made %s"}, {x.Moved, "changed %s"}, {x.Gone, "took out %s"}} {
		if d.n > 0 {
			did = append(did, fmt.Sprintf(d.of, countOf(d.n, "object", "objects")))
		}
	}
	s := "It " + andList(did)
	if x.Measured.Objects > 0 {
		s += fmt.Sprintf("; the scene shows %d now", x.Measured.Objects)
	}
	return s + "."
}

// wantsPicture is a message that asks for a picture of the scene.
var wantsPicture = regexp.MustCompile(`(?i)\b(?:pictures?|images?|photos?|render(?:s|ed|ing|ings)?|stills?|wallpaper|poster)\b`)

// unlit says that there's no lamp or no camera for the picture the person asked for: once after the third script that built something,
// since before that they're simply still to come, and once when one renders it.
func (u *ownUse) unlit(code string, x ownAfter) string {
	when := 1
	if strings.Contains(code, "render.render") {
		when = 2
	}
	if u.missing >= when || !x.Built || x.Measured.Lit && x.Measured.Camera || !wantsPicture.MatchString(u.asked) || u.built < 3 && when == 1 {
		return ""
	}
	u.missing = when
	var no []string
	if !x.Measured.Lit {
		no = append(no, "no lamp")
	}
	if !x.Measured.Camera {
		no = append(no, "no camera (bpy.context.scene.camera)")
	}
	return "The person asked for a picture, and the scene has " + andList(no) + " yet."
}

// ownFault is one thing that's wrong in the scene, as it was measured.
type ownFault struct {
	Kind  string   `json:"kind"` // twice, floats, sinks, wall, wedged, size
	Name  string   `json:"name"`
	With  int      `json:"with"`  // floats: so many things touch it
	Over  string   `json:"over"`  // what it's over, or in
	Of    string   `json:"of"`    // twice: what it's the second of
	More  []string `json:"more"`  // twice: the others
	Count int      `json:"count"` // and how many there are
	Gap   float64  `json:"gap"`
	Deep  float64  `json:"deep"`
	Top   float64  `json:"top"`
	Way   string   `json:"way"` // where to move it: "+x"; size: large or small
	Size  float64  `json:"size"`
	Usual float64  `json:"usual"`
	What  string   `json:"what"` // size: what it's called
	Whose string   `json:"whose"`
}

const (
	ownFaultsMost = 4 // told at a time
	ownFaultAgain = 3 // times that one is told: by then the model may want it so
)

var ownFaultOrder = []string{"twice", "size", "sinks", "wall", "wedged", "floats"}

// metres is a length as it's told.
func metres(x float64) string {
	if x > -0.1 && x < 0.1 {
		return strconv.FormatFloat(x, 'f', 3, 64) + " m"
	}
	return strconv.FormatFloat(x, 'f', 2, 64) + " m"
}

// nameInWords is a name out of the scene or its folder as it's told.
func nameInWords(s string) string {
	return "`" + strings.ReplaceAll(shortLine(cleanNoteText(s, true), 60), "`", "'") + "`"
}

// words says what's wrong and what would put it right. same are others of its kind that go with it: the parts of one thing, or all
// that stands on one floor.
func (f ownFault) words(same []ownFault) string {
	name := nameInWords
	who, one := name(f.Name), true
	if len(same) > 0 {
		one = false
		var all []string
		for _, s := range same[:min(len(same), 3)] {
			all = append(all, name(s.Name))
		}
		if n := len(same) - len(all); n > 0 {
			all = append(all, fmt.Sprintf("%d more", n))
		}
		who = andList(append([]string{who}, all...))
	}
	is := func(a, b string) string { return map[bool]string{true: a, false: b}[one] }
	switch f.Kind {
	case "twice":
		s := who + " stands exactly where " + name(f.Of) + " does"
		if f.Count > 1 {
			var all []string
			for _, m := range f.More[:min(len(f.More), 5)] {
				all = append(all, name(m))
			}
			if n := f.Count - 1 - len(all); n > 0 {
				all = append(all, fmt.Sprintf("%d more", n))
			}
			s += ", and it's the same with " + andList(all)
		}
		return s + ": built twice. Delete the second ones."
	case "floats":
		if f.With > 0 {
			who += " and the " + countOf(f.With, "part that touches", "parts that touch") + " it"
			one = false
		}
		return who + is(" floats ", " float ") + metres(f.Gap) + " above " + name(f.Over) + " and touch" + is("es", "") + " nothing else: lower " + is("it", "them") + " by " + metres(f.Gap) + "."
	case "sinks":
		if len(same) > 1 && slices.ContainsFunc(same, func(s ownFault) bool { return s.Whose != f.Whose }) { // it isn't they that are wrong
			return fmt.Sprintf("%s go %s into %s, whose top is at z = %s: lower %s by %s, or raise all of them.", who, metres(f.Deep), name(f.Over), strings.TrimSuffix(metres(f.Top), " m"), name(f.Over), metres(f.Deep))
		}
		return fmt.Sprintf("%s %s %s into %s, whose top is at z = %s: raise %s by %s.", who, is("goes", "go"), metres(f.Deep), name(f.Over), strings.TrimSuffix(metres(f.Top), " m"), is("it", "them"), metres(f.Deep))
	case "wall":
		return fmt.Sprintf("%s %s %s deep in %s: move %s by %s towards %s.", who, is("stands", "stand"), metres(f.Deep), name(f.Over), is("it", "them"), metres(f.Deep), f.Way)
	case "wedged":
		return fmt.Sprintf("%s %s in %s: move the one or the other apart, by about %s along %s.", who, is("stands", "stand"), name(f.Over), metres(f.Deep), strings.TrimLeft(f.Way, "+-"))
	case "size":
		switch {
		case f.What == "room":
			return fmt.Sprintf("%s is %s long, and the room it's in %s.", who, metres(f.Size), metres(f.Usual))
		case f.Way == "small":
			return fmt.Sprintf("%s is only %s large: %s has %s at the least.", who, metres(f.Size), aOr(f.What), metres(f.Usual))
		}
		return fmt.Sprintf("%s is %s large: %s has %s at the most.", who, metres(f.Size), aOr(f.What), metres(f.Usual))
	}
	return ""
}

// faults says what's wrong in the scene, the worst first, and each only a few times in a reply.
func (u *ownUse) faults(all []ownFault) string {
	type told struct {
		f    ownFault
		same []ownFault
	}
	var out []*told
	for _, kind := range ownFaultOrder {
		for _, f := range all {
			if f.Kind != kind {
				continue
			}
			key := f.Kind + "\n" + f.Name
			if u.told[key]++; u.told[key] > ownFaultAgain {
				continue
			}
			i := slices.IndexFunc(out, func(t *told) bool {
				d := t.f.Deep - f.Deep
				return f.Kind == t.f.Kind && (f.Kind == "sinks" || f.Kind == "wall" && f.Whose == t.f.Whose) && f.Over == t.f.Over && f.Way == t.f.Way && d < 0.006 && d > -0.006
			})
			if i >= 0 { // the legs of one table, or all that stands on a floor that's too high
				out[i].same = append(out[i].same, f)
				continue
			}
			out = append(out, &told{f: f})
		}
	}
	if len(out) == 0 {
		return ""
	}
	var s []string
	for _, t := range out[:min(len(out), ownFaultsMost)] {
		s = append(s, t.f.words(t.same))
	}
	if n := len(out) - len(s); n > 0 {
		s = append(s, map[bool]string{true: "There's one more like that.", false: fmt.Sprintf("There are %d more like that.", n)}[n == 1])
	}
	return "Measured, and wrong: " + strings.Join(s, " ") + " Put that right before you go on."
}

// ownAside is how programs_own.py calls what somebody else saved as the scene while a script ran (before_save), after the scene's name.
const ownAside = " saved meanwhile"

// ownMeanwhile tells the model of that, and the person, whose work it is.
func (ts *toolSet) ownMeanwhile(b *ownBlender, had map[string]bool) string {
	for _, n := range slices.Sorted(maps.Keys(thingsIn(b.folder))) {
		if !had[n] && strings.HasPrefix(n, b.name+ownAside) {
			ts.permits.gen.addNote("The scene was saved by you or another program while a script ran in this chat's Blender. That version is in the chat's folder, as " + n + ".")
			return "\nThe scene's file was changed while that ran, by the person or by another program: theirs is in the chat's folder now, as " + nameInWords(n) + ", and this goes on from what's here. Tell the person."
		}
	}
	return ""
}

// ownKeep is for once a script has run: what's in the folder now and wasn't before it (had) it made, and how the files are that scripts
// made is as it left them. What its fence keeps from them isn't theirs any more: somebody else has changed it.
func (ts *toolSet) ownKeep(b *ownBlender, had map[string]bool) {
	sc, there := OwnScene{Name: b.name, Folder: b.folder, Left: map[string]string{}}, thingsIn(b.folder)
	for _, n := range b.scene.Made {
		if there[n] && !b.kept[n] {
			sc.Made = append(sc.Made, n)
		}
	}
	for _, n := range slices.Sorted(maps.Keys(there)) {
		if !had[n] && !sc.owns(n) && !strings.HasPrefix(n, ".") && !strings.HasPrefix(n, sc.Name+ownAside) && !slices.Contains(sc.Made, n) {
			sc.Made = append(sc.Made, n)
		}
	}
	sc.Made = sc.Made[max(0, len(sc.Made)-ownMadeKept):]
	for _, n := range sc.Made {
		if s := leftAs(b.folder, n); s != "" {
			sc.Left[n] = s
		}
	}
	ts.ownNoted(b, sc)
}

// ownNoted keeps with the chat what its scene is called, and what its Blender made in the folder.
func (ts *toolSet) ownNoted(b *ownBlender, sc OwnScene) {
	b.scene = sc
	sess, err := ts.app.sessions.Get(ts.permits.chat)
	if err != nil {
		return
	}
	if now := sess.OwnScene; now != nil && now.Name == sc.Name && now.Folder == sc.Folder && slices.Equal(now.Made, sc.Made) && maps.Equal(now.Left, sc.Left) {
		return
	}
	_, _ = ts.app.sessions.Edit(ts.permits.chat, func(s *Session) { s.OwnScene = &sc })
}

func thingsIn(folder string) map[string]bool {
	out := map[string]bool{}
	entries, _ := readDir(folder)
	for _, e := range entries {
		out[e.Name()] = true
	}
	return out
}

// ownPicture is a picture a script left in the chat's folder, by its path there. A script wrote that name and what lies there: it's a
// picture in the folder itself, not where a link leads.
func ownPicture(folder, rel string) (mcpPicture, bool) {
	full := filepath.Join(folder, filepath.FromSlash(rel))
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return mcpPicture{}, false
	}
	st, err := os.Lstat(full)
	if err != nil || !st.Mode().IsRegular() || st.Size() > madeBytes || st.Size() == 0 {
		return mcpPicture{}, false
	}
	b, err := readReal(full) // which goes through no link either
	if err != nil {
		return mcpPicture{}, false
	}
	kind := sniffMIME(full, b)
	return mcpPicture{kind, b}, strings.HasPrefix(kind, "image/")
}

// ask has a function of programs_own.py do something, and reads what it gives into out.
func (b *ownBlender) ask(ctx context.Context, out any, most time.Duration, what string, args ...any) error {
	code := "import chimera_own\nresult = chimera_own.answer(" + pyString(what)
	for _, a := range args {
		switch v := a.(type) {
		case string:
			code += ", " + pyString(v)
		case bool:
			code += ", " + map[bool]string{true: "True", false: "False"}[v]
		}
	}
	said, err := b.call(ctx, ownBlenderProgram.Runs, orchArgs{"code": code + ")"}, most)
	if err != nil {
		return err
	}
	var got struct {
		Message string `json:"message"`
		Result  struct {
			Why  string          `json:"why"`
			Gave json.RawMessage `json:"gave"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(cmp.Or(said.whole, said.Words)), &got); err != nil {
		return errors.New("Blender's answer can't be read")
	}
	switch {
	case got.Result.Why != "":
		return errors.New(shortLine(got.Result.Why, 400))
	case said.Failed:
		if e, ok := lastPyError(got.Message); ok {
			return errors.New(shortLine(e.Type+": "+e.Msg, 300))
		}
		return errors.New(shortLine(cmp.Or(got.Message, said.Words), 300))
	}
	if json.Unmarshal(got.Result.Gave, out) != nil {
		return errors.New("Blender's answer can't be read")
	}
	return nil
}

// ---------- a look ----------

// ownSides are the sides one may look from, and what else models call them.
var ownSides = map[string]string{"corner": "corner", "perspective": "corner", "isometric": "corner", "iso": "corner", "3d": "corner", "angle": "corner",
	"above": "above", "top": "above", "overhead": "above", "plan": "above", "up": "above",
	"front": "front", "back": "back", "behind": "back", "rear": "back", "left": "left", "right": "right", "side": "right",
	"camera": "camera", "cam": "camera", "render": "camera", "active camera": "camera", "scene camera": "camera"}

func (ts *toolSet) ownLook(ctx context.Context, b *ownBlender, p *outsideProgram, args orchArgs, couldnt string) (string, string, bool) {
	from, _ := args["from"].(string)
	from = cmp.Or(ownSides[strings.ToLower(strings.TrimSpace(from))], "corner")
	of, _ := args["of"].(string)
	var x struct {
		Picture []byte   `json:"picture"`
		LeftOut []string `json:"left_out"`
		Light   string   `json:"light"` // own, none or weak
		Bright  float64  `json:"bright"`
		White   float64  `json:"white"`
	}
	if err := b.ask(ctx, &x, ownAsideMost, "look", from, of); err != nil {
		if b.runs() { // it said why
			words, _ := guardWebText(err.Error())
			return "There's no picture: " + words, couldnt + ": " + shortLine(words, 120), true
		}
		return ownWrong(err, couldnt)
	}
	shown := "Looked at its scene " + map[bool]string{true: "through its camera", false: "from " + map[bool]string{true: "above", false: "the " + from}[from == "above"]}[from == "camera"]
	if of = strings.TrimSpace(of); of != "" {
		shown = strings.Replace(shown, "its scene", nameInWords(of)+" in its scene", 1)
	}
	tell := ts.programPicture(ctx, p, mcpPicture{"image/png", x.Picture})
	if n := len(x.LeftOut); n > 0 {
		var all []string
		for _, l := range x.LeftOut[:min(n, 6)] {
			all = append(all, nameInWords(l))
		}
		if n > len(all) {
			all = append(all, fmt.Sprintf("%d more", n-len(all)))
		}
		words, _ := guardWebText("\nLeft out of the picture, since it would stand in the way: " + andList(all) + ".")
		tell += words
	}
	per := func(x float64) string { return fmt.Sprintf("%.0f %%", 100*x) }
	switch {
	case x.Light == "none":
		tell += "\nThe scene has no lamp yet, so even light was put in for this picture alone."
	case x.Light == "weak":
		tell += "\nThe scene's own lamps give next to no light (its picture would have " + per(x.Bright) + " of full brightness), so even light was put in for this picture alone: make them stronger."
	case from != "camera": // it's made light enough to see by
	case x.Bright < 0.12:
		tell += "\nIt's dark: " + per(x.Bright) + " of full brightness on the whole. Stronger lamps would help."
	case x.White > 0.3:
		tell += "\nIt's far too bright: " + per(x.White) + " of it is plain white. Make the lamps weaker."
	}
	return tell, shown, false
}

// ---------- once the reply is over ----------

// leaveBlender lets go of the chat's own Blender as a reply ends: the person gets the pictures its scripts left, and, when it changed
// the scene, that as a 3D model.
func (ts *toolSet) leaveBlender() {
	if ts == nil || ts.blender == nil {
		return
	}
	u := ts.blender
	defer func() { ts.blender = nil; u.done() }()
	folder, err := ts.ownFolder()
	if err != nil {
		return
	}
	for _, f := range u.pictures {
		if _, ok := ownPicture(folder, f); ok {
			ts.forThem(filepath.Join(folder, filepath.FromSlash(f)))
		}
	}
	g := ts.permits.gen
	g.mu.Lock()
	stopped := g.cancelled
	g.mu.Unlock()
	p := ts.app.programs.program(ownBlenderID)
	if _, works := ts.ownWorks(); !u.changed || stopped || !works || p == nil {
		return
	}
	ts.say("Leaving the scene as a 3D model too…")
	ctx, cancel := context.WithTimeout(context.Background(), ownStartMost+ownAsideMost) // it may have to be started first
	defer cancel()
	b, leave, _, err := ts.ownBlender(ctx, p, false)
	if err != nil {
		return
	}
	defer leave()
	var x struct {
		File  string `json:"file"`
		Bytes int64  `json:"bytes"`
		Why   string `json:"why"`
	}
	name := b.name + ".glb"
	for n := 2; fileOrDir(filepath.Join(b.folder, name)) && !b.scene.itsOwn(name); n++ { // somebody else's
		name = fmt.Sprintf("%s-%d.glb", b.name, n)
	}
	err = b.ask(ctx, &x, ownAsideMost, "model", name)
	if s := leftAs(b.folder, name); s != "" { // it's one of those its Blender made; the others may have been drawn on since the last script
		sc := b.scene
		sc.Made, sc.Left = append(slices.DeleteFunc(slices.Clone(sc.Made), func(n string) bool { return n == name }), name), maps.Clone(sc.Left)
		if sc.Left == nil {
			sc.Left = map[string]string{}
		}
		sc.Left[name] = s
		ts.ownNoted(b, sc)
	}
	switch {
	case err != nil:
		g.addNote("The scene is in the chat's folder, as " + b.name + ".blend, but it couldn't be left as a 3D model to turn here: " + strings.TrimSuffix(shortLine(err.Error(), 200), ".") + ".")
	case x.Why != "":
		g.addNote("There's no 3D model of the scene to turn here: " + shortLine(x.Why, 200) + ". It's in the chat's folder, as " + b.name + ".blend.")
	case x.Bytes > madeBytes:
		g.addNote(fmt.Sprintf("The scene as a 3D model, %s, has %s: too much to show here. It's in the chat's folder.", name, humanBytes(x.Bytes)))
	default:
		ts.forThem(filepath.Join(b.folder, name))
	}
}
