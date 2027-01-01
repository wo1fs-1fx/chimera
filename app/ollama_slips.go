package main

// What small models get wrong with tools, for the models in Ollama that have them (ollama_tools.go). Most people's
// local model has 4 to 14 billion parameters, and in the trials of Dec 22 2026 one of 4 sent the same wrong
// edit_file six times, gave an empty reply after a call Ollama threw away, and would have gone on for ever. So that
// a reply still ends well: a call written into its words is taken for the call it is (writtenCalls), one asked for
// again with nothing changed since isn't run again, an empty reply is asked for once more, one that's going in
// circles is asked for its last word without tools, and a chat Ollama says is too long goes once more, shorter.
// A long job that gets somewhere goes on instead (ollama_goes_on.go).
// Wrong names and values in a call's arguments are read as they were meant for every model (readArgs).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	loopRounds  = 60 // the most rounds one reply goes, or goes on for (ollama_goes_on.go)
	loopNowhere = 3  // rounds in a row whose calls came to nothing new
	loopErrors  = 6  // rounds in a row in which every call went wrong
)

// ollamaLoop watches one reply. An engine's has none (nil), and every method of that does nothing.
type ollamaLoop struct {
	name    string
	past    map[string]pastCall // the calls it made, by tool and arguments
	changes int                 // how often something was changed or taken out of what it sees since
	rounds  int
	nowhere int
	errors  int
	fresh   bool     // this round had a call that was run
	good    bool     // and one that went well
	last    bool     // it was asked for its last word: no more tools
	why     string   // for the person: why it was,
	says    string   // and how the status line begins then
	cutAt   int      // how many rounds there were when what's sent was last cut
	asked   string   // the person's newest message
	web     bool     // it can look things up on the web
	paints  bool     // it can have pictures and models made (engine_tools_reach.go)
	does    plainAsk // the call that does what they plainly asked for (whatsAskedFor)
	moves   bool     // files are to be moved, renamed or thrown away
	wants   bool     // something is to be changed (asksForChange)
	madeUp  bool     // it's about files that are made up, and asks for nothing here
	made    int      // calls that went well and changed something, a script's runs aside
	ran     int      // scripts that ran to their end: they work on a copy
	saw     int      // calls that went well and showed it something
	file    string   // the file it read last
	claimed bool     // it was asked to do what it said it did
	refused bool     // the person said no to something it asked for
	unread  int      // calls Ollama couldn't read that it was asked for again
	program *programLoop

	// Going on where it would have stopped (ollama_goes_on.go): when the reply began, the rounds there were when it last did and the
	// calls since that brought it further, the calls that were cut off in a row, what the files it wrote have held, why it went on,
	// and what gives it its limits anew.
	began       time.Time
	from, newer int
	lost        int
	sums        map[string]bool
	on          []string
	anew        func()
	may         func() bool // whether it may, as its chat is by then (nil: yes),
	mending     bool        // and whether its answer is there, and it only puts something right any more
}

type pastCall struct {
	at     int // changes when it was made
	times  int
	failed bool
	said   string  // what was wrong with it
	anew   bool    // it makes something else each time
	read   fileNow // what it read
}

// fileNow is a file or a folder as it was when it was read.
type fileNow struct {
	full string
	size int64
	at   time.Time
}

// changed says whether it's another one by now: a log that's being written, say.
func (f fileNow) changed() bool {
	if f.full == "" {
		return false
	}
	st, err := os.Stat(f.full)
	return err != nil || st.Size() != f.size || !st.ModTime().Equal(f.at)
}

func newOllamaLoop(spec EngineSpec, asked string, tools ...string) *ollamaLoop {
	if spec.Ollama == nil {
		return nil
	}
	l := &ollamaLoop{name: spec.Name, past: map[string]pastCall{}, cutAt: -1, asked: asked, web: slices.Contains(tools, "web_search"), paints: slices.Contains(tools, "make_assets"),
		does:  whatsAskedFor(asked, func(n string) bool { return slices.Contains(tools, n) }),
		moves: strings.HasSuffix(callAskedFor(asked, func(string) bool { return true }), "organize_files"),
		wants: asksForChange(asked), program: newProgramLoop(asked, tools), began: time.Now(), sums: map[string]bool{}}
	l.madeUp = ofMadeUp(asked) && l.does.call == "" && !l.wants
	return l
}

// ---------- the same call again ----------

func callKey(c engineCall) string {
	var v any
	if json.Unmarshal(c.args, &v) != nil {
		return c.name + " " + string(c.args)
	}
	b, _ := json.Marshal(v) // its keys in one order
	return c.name + " " + string(b)
}

const loopRepeats = 3

// repeatsFine is how many times a call may be made with the same arguments and nothing changed meanwhile, p being the
// last time. What the screen, the clipboard or a running program says changes by itself, a script may throw dice, and
// an app that makes a song makes another one. A line is added to a file once, unless the person asks for more, and a
// reminder or a message is always made once. How many changes are undone organize_files looks after (undoAsked).
func (l *ollamaLoop) repeatsFine(c engineCall, p pastCall) int {
	switch looks := !changesThings(c.name, c.args); {
	case looksInProgram(c.name) && !p.failed: // the person may be at work in it, too
		return loopRepeats
	case c.name == "run_command":
		return max(loopRepeats, timesAsked(l.asked))
	case c.name == "computer" && looks:
		return loopRepeats
	case looks || p.failed || c.name == "computer":
		return 1
	case c.name == "organize_files" && onlyUndoes(c.args):
		return loopRounds
	case p.anew:
		return max(loopRepeats, timesAsked(l.asked), piecesAsked(l.asked))
	case c.name == "run_script":
		return max(loopRepeats, timesAsked(l.asked))
	}
	return timesAsked(l.asked)
}

func onlyUndoes(args json.RawMessage) bool {
	a, _ := readArgs("organize_files", args)
	asks, _ := readChanges(a.Changes)
	return len(asks) > 0 && undosIn(asks) == len(asks)
}

// How often something is to be done: "run it three times", "add the line twice", but not "twice a week". And how many
// of a kind: "four short songs".
var (
	askTimes  = regexp.MustCompile(`\b(?:(twice)|(\d{1,2}|two|three|four|five|six|seven|eight|nine|ten) (?:(?:more|different|separate|random) )?(?:times|copies|versions|variations|takes|runs|rolls|tries|rounds))\b( (?:a|an|per|each|every|as)\b)?`)
	askPieces = regexp.MustCompile(`\b(\d{1,2}|two|three|four|five|six|seven|eight|nine|ten) (?:[\w-]+ ){0,2}?(?:songs?|tracks|beats|loops|melodies|tunes|sounds|samples|pictures|images|drawings|sketches|signs|models|renders|videos|clips|versions|variations|ones)\b`)
)

const askTimesMost = 20

// timesAsked is how often a message asks for something to be done, once if it doesn't say.
func timesAsked(text string) int {
	s := notQuoted(askText(text))
	if askHeld.MatchString(s) {
		return 1
	}
	for _, m := range askTimes.FindAllStringSubmatch(s, -1) {
		switch {
		case m[3] != "": // a week, say
		case m[1] != "":
			return 2
		default:
			return min(max(countOfWord(m[2]), 1), askTimesMost)
		}
	}
	return 1
}

func piecesAsked(text string) int {
	m := askPieces.FindStringSubmatch(notQuoted(askText(text)))
	if m == nil {
		return 1
	}
	return min(max(countOfWord(m[1]), 1), askTimesMost)
}

// again gives what a call made before comes to when it isn't run once more.
func (l *ollamaLoop) again(c engineCall) (ToolCall, bool) {
	if l == nil {
		return ToolCall{}, false
	}
	p, was := l.past[callKey(c)]
	if !was || p.at != l.changes || p.times < l.repeatsFine(c, p) || p.read.changed() {
		return ToolCall{}, false
	}
	p.times++
	l.past[callKey(c)] = p
	out := ToolCall{ID: c.id, Name: c.name, Args: c.args, Error: true, Shown: "Asked for " + c.name + " again, just as before: not run"}
	if p.failed {
		out.Result = "Not run: you made this very call before and it went wrong. It said: " + shortLine(p.said, 400) +
			"\nChange the call, try another way, or tell the person what you couldn't do."
		return out, true
	}
	out.Result = "Not run: you made this very call before in this reply, and nothing has changed since. What it gave is above: use that, and answer the person."
	if changesThings(c.name, c.args) {
		out.Result = "Not run: you made this very call before in this reply, and it's done: what it gave is above. Go on with what else they asked for, or answer the person."
	}
	return out, true
}

// did notes a call that was run.
func (l *ollamaLoop) did(c ToolCall) {
	if l == nil {
		return
	}
	l.fresh = l.fresh || !strings.HasPrefix(c.Shown, notATool) && !strings.HasPrefix(c.Shown, "Not run:")
	l.refused = l.refused || c.Error && strings.Contains(c.Shown, "you said no")
	l.program.did(c)
	k := callKey(engineCall{name: c.Name, args: c.Args})
	p := l.past[k]
	if p.at != l.changes {
		p.times = 0
	}
	if !c.Error {
		l.good = true
		if changesThings(c.Name, c.Args) {
			if !slices.Contains(goBeside, c.Name) { // (those only ask somebody: engine_tools_together.go)
				l.changes++ // what it read before may read otherwise now
			}
			if c.Name == "run_script" {
				l.ran++
			} else if l.made++; l.isNew(c) {
				l.newer++
			}
		} else if l.saw++; c.Name == "read_file" {
			var a struct{ Path string }
			if json.Unmarshal(c.Args, &a) == nil && len(a.Path) < 200 && !strings.ContainsAny(a.Path, "`\n") {
				l.file = a.Path
			}
		}
	} else if c.partly { // it changed something all the same
		l.changes++
	}
	l.past[k] = pastCall{at: l.changes, times: p.times + 1, failed: c.Error, said: c.Result, anew: c.anew, read: c.read}
	if strings.Contains(c.Result, jobsBackHead) { // what came back from the others may be in a file it has read, or on a page it has opened (hydra_facts_out.go)
		l.forget()
	}
}

// notATool begins the page's line for a call to a tool that isn't there, or isn't in the chat (toolSet.runOne).
const notATool = "Asked for a tool "

// changesThings says whether a call that went well may have changed something, or what another one gives.
func changesThings(tool string, args json.RawMessage) bool {
	switch tool {
	case "list_files", "read_file", "search_files", "look_at", "check_page", "check_site", "web_search", "read_url", "read_skill":
		return false
	case "computer":
		var a struct{ Do string }
		if json.Unmarshal(args, &a) != nil {
			return true
		}
		do := strings.ToLower(strings.TrimSpace(a.Do))
		if also := deskAlso[do]; also != "" {
			do = also
		}
		return !slices.Contains([]string{"running", "paste", "screenshot", "info"}, do)
	}
	return !looksInProgram(tool)
}

// forget has every call be new again: what they gave was taken out of what the model sees.
func (l *ollamaLoop) forget() {
	if l != nil {
		l.changes++
	}
}

// ---------- a reply that goes in circles ----------

// lastWordMark begins the line that asks a reply for its last word. The page knows it by its start (roundHTML).
const lastWordMark = "[Chimera: no more tools in this reply"

// after is told of each round of calls, and gives the line that ends the reply when it's getting nowhere ("" when it
// may go on). roomy says whether its window still has working room.
func (l *ollamaLoop) after(roomy bool) string {
	if l == nil {
		return ""
	}
	l.rounds++
	if l.fresh {
		l.nowhere = 0
	} else {
		l.nowhere++
	}
	if l.good {
		l.errors = 0
	} else {
		l.errors++
	}
	l.fresh, l.good, l.says = false, false, "It's going in circles"
	told := ""
	switch {
	case l.last:
		return ""
	case l.nowhere >= loopNowhere:
		l.why, told = l.name+" kept asking for the same things again", "you kept asking for the same things again"
	case l.errors >= loopErrors:
		l.why = fmt.Sprintf("The last %d things %s tried all went wrong", loopErrors, l.name)
		told = fmt.Sprintf("the last %d things you tried all went wrong", loopErrors)
	case l.wentOn() && time.Since(l.began) >= goesEnd:
		l.why, l.says, told = l.name+" had worked at it for two hours", "It has worked at it for two hours", "you've worked at it for two hours"
	case l.rounds-l.from >= loopRounds:
		if roomy && l.goesOn(fmt.Sprintf(onSteps, l.rounds)) {
			return ""
		}
		l.why = fmt.Sprintf("%s had gone back to its tools %d times", l.name, l.rounds)
		told = fmt.Sprintf("you've gone back to them %d times", l.rounds)
	default:
		return ""
	}
	l.last = true
	return lastWordMark + ": " + told + ". Answer the person now, in words. Say what you found or did, and say plainly what you couldn't do. Don't say anything was done unless a result above says it was.]"
}

// over says whether the reply was asked for its last word.
func (l *ollamaLoop) over() bool { return l != nil && l.last }

// notes are the reply's notes as it ends: that it went on where it would have stopped, that it was asked for its last word, and why
// its last request (part) was cut off, if it was. most is the longest reply set in Settings, and written the tokens this one took.
func (l *ollamaLoop) notes(part enginePart, most, written int) []string {
	if l == nil {
		return nil
	}
	var out []string
	if n := len(l.on); n > 0 {
		out = append(out, "Chimera had it go on "+map[bool]string{true: "once", false: fmt.Sprintf("%d times", n)}[n == 1]+" where it would have stopped: "+andList(slices.Compact(slices.Clone(l.on)))+".")
	}
	if l.last {
		out = append(out, l.why+", so Chimera had it stop and answer with what it had. Look at what it did before you count on it.")
	}
	if part.finish == "length" && part.prompt+part.completion > 0 {
		lost := part.lostCall() // a call that's cut off is thrown away, without a word
		none := !lost && strings.TrimSpace(part.content) == ""
		switch byWindow := most <= 0 || written < most-16; {
		case lost && byWindow:
			out = append(out, l.name+" ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps.")
		case none && byWindow && (l.mending || slices.Contains(l.on, onMade)): // the person has the answer it gave before (answerStands)
			out = append(out, "Its window filled up while it was still going over its answer, so you have the one it had given before that.")
		case none && byWindow && l.rounds > 0: // (sent again, all its steps did would be done anew)
			out = append(out, "It was still thinking when its window filled up, so it never answered. What it did with its tools is above: ask it to go on, and it carries on from there.")
		default:
			out = append(out, cutNote(none, most, written))
		}
	}
	if l.program.claimsStill(part.content, l.made > 0) {
		out = append(out, "Nothing in "+l.program.name+" was changed in this reply, whatever "+l.name+" says of it.")
	}
	switch l.claimsMore(part.content) {
	case "":
	case claimedDone:
		out = append(out, "That wasn't done in this reply, whatever "+l.name+" says of it.")
	default:
		out = append(out, "Nothing on this computer was changed in this reply, whatever "+l.name+" says of it.")
	}
	return out
}

// ---------- an empty reply ----------

// emptyMark begins the line that asks for a reply again that came back empty. The page knows it by its start.
const (
	emptyMark = "[Chimera: your reply was empty"
	emptyNote = "Its reply came back empty, so Chimera asked it once more."
)

// emptyLine asks for a reply that came back with no words, no thinking and no call. Ollama throws a call away when
// the model's template is a plain one and the tool isn't in the chat, without a word, so the tools there are go
// with it.
func emptyLine(names []string) string {
	return emptyMark + ": if you called something, it isn't one of your tools. They are " + andList(names) + ". Call one of those, or answer the person in words.]"
}

// ---------- a call Ollama can't read ----------

// badCallSay is Ollama giving up on a reply whose call it couldn't read: Gemma 4 12B wrote text:\"insurance<|"|>, and
// all the person got was "repair failed to produce valid JSON arguments".
var badCallSay = regexp.MustCompile(`(?i)invalid arguments in call to tool|(?:error|failed|failure) (?:to )?pars(?:e|ing)\b.{0,40}\btool[ _]call|tool[ _]call parsing failed|repair failed to produce`)

func saysBadCall(s string) bool { return badCallSay.MatchString(s) }

func badCallWords(spec EngineSpec) string {
	return spec.Name + " wrote a call to one of its tools that couldn't be read. Write again, or pick another model."
}

const (
	badCallMark = "[Chimera: your last call couldn't be read"
	badCallMost = 2 // how many times a reply is asked for such a call again
)

// badCallLine asks for the call again.
func badCallLine() string {
	return badCallMark + ", so nothing was done: what you gave it wasn't valid JSON. Make that call again, with plain text in quotes.]"
}

// mayRepeat says whether a reply may be asked for a call that couldn't be read once more.
func (l *ollamaLoop) mayRepeat() bool {
	if l == nil || l.over() || l.unread >= badCallMost {
		return false
	}
	l.unread++
	return true
}

// ---------- a reply that says it can't look ----------

// cantMark begins the line that tells a model it can look, after it said it can't without trying. The page knows it
// by its start.
const cantMark = "[Chimera: you can look"

// How local models say they can't get at the person's things: "I don't have access to your files", "I'm unable to
// check your calendar". What they don't see in what's before them ("I don't see any bugs in it"), or don't know of
// the world, is an answer. English only.
const (
	cantNot = `(?i)\bI(?:['’]m| am)?\s+(?:(?:currently|also|really|actually|personally|directly|still)\s+)?(?:do not|don['’]?t|can['’]?t|cannot|can not|unable to|not able to|have no)\s+(?:(?:currently|actually|really|directly|even)\s+)?`
	cantOwn = `(?:files?|folders?|director(?:y|ies)|documents?|photos?|pictures?|attachments?|computer|machine|laptop|device|system|disk|drive|desktop|screen|display|clipboard|calendar|reminders?|notes?|downloads|e-?mails?|messages|contacts|records|apps?|applications?|programs?|bills?|invoices?|receipts?|contracts?|letters?)`
	cantDo  = `(?:view|check|look (?:at|into|in|through)|open|read|access|retrieve|search|browse|use|set|launch|start)`
	cantEnd = `(?:$|[.,;:!?)]|\s+(?:on|in|from|or|and|so|but|because|since|unless|without|until|as|to|through|like|including|that|which|right now|directly|here|there|at|for|if|myself|yet)\b)`
	cantIt  = `(?:it|that|this|them|those|these)(?:$|[.,;:!?)]|\s+(?:from here|directly|right now|so|but|because|since|unless|without|until|myself|yet)\b)`
	cantAny = `(?:any |the |a |direct |full |real-time |live |physical )*`
	cantArt = `(?:create|generate|draw|make|produce|paint|render|design|illustrate)(?:,? (?:or|and) (?:create|generate|draw|make|produce|paint|render|design|illustrate|edit))*(?: you| for you)? ` +
		`(?:(?:an?|any|the|this|that|new|actual|real|such|visual|digital) )*(?:[\w'-]+ ){0,2}?(?:images?|pictures?|photos?|photographs?|illustrations?|drawings?|paintings?|artworks?|portraits?|watercolou?rs?|3d models?)\b`
	// What's looked up on the web: the weather and the news by their names, the rest when it's today's or says whose.
	cantNow  = `(?:(?:real-time|live|current|up-to-date|latest|recent|today['’]?s|tomorrow['’]?s) )`
	cantNews = `(?:(?:[\w'’-]+ )?(?:weather|forecasts?|news|headlines|exchange rates?|opening (?:hours|times)|traffic)|` + cantNow + `+(?:[\w-]+ )?(?:information|data|prices?|rates?|results?|scores?|schedules?|timetables?|times|hours|events)|(?:train|bus|flight|ferry|tv|cinema|stock|share|market|bitcoin|crypto|gas|fuel|ticket) (?:prices?|rates?|schedules?|timetables?|times|departures|quotes))\b`
)

var (
	cantSay = []*regexp.Regexp{
		regexp.MustCompile(cantNot + `(?:have )?` + cantAny + `access to ` + cantAny + `(?:your\b|(?:my|sensitive|personal|private|local|external) |` + cantOwn + cantEnd + `|the (?:[\w-]+ ){1,2}(?:file|folder)` + cantEnd + `|` + cantIt + `)`),
		regexp.MustCompile(cantNot + `(?:have )?` + cantAny + `(?:ability|capability|capabilities|permission|tools?|means) to (?:directly )?(?:see|view|check|look|open|read|access|retrieve|search|set|take|run|control|launch|copy)\b[^.!?\n]{0,30}\b(?:your|` + cantOwn + `)\b`),
		regexp.MustCompile(cantNot + `(?:see|` + cantDo + `)(?:,? (?:or|and) (?:see|` + cantDo + `))*(?: inside| through| (?:the )?contents? of| what['’]?s (?:on|in)| what is (?:on|in))? (?:your (?:[\w'’-]+ ){0,3}?` + cantOwn + cantEnd + `|` + cantIt + `)`),
		regexp.MustCompile(cantNot + cantDo + `(?:,? (?:or|and) ` + cantDo + `)* (?:the |any |local |external )*(?:[\w-]+ )?` + cantOwn + cantEnd),
		regexp.MustCompile(cantNot + `(?:see|` + cantDo + `) (?:[\w-]+ ){1,3}(?:on|in|from) your (?:[\w-]+ )?(?:computer|device|machine|system|laptop|mac|pc|desktop|drive|disk|files|folders?)\b`),
		regexp.MustCompile(cantNot + `know (?:(?:what|where|which|when|who|how much) )?your (?:[\w'’-]+ ){0,3}?(?:name|password|passcode|pin|address|number|e-?mail|account|balance|salary|income|rent|lease|policy|insurance|appointments?|schedule|calendar|flight|booking|birthday|bill|contract|wi-?fi|files?|folders?|documents?|notes?)\b`),
	}
	// cantWeb is that for what's on the web.
	cantWeb = regexp.MustCompile(cantNot + `(?:(?:have )?` + cantAny + `(?:(?:access to |ability to (?:browse|access|search|use) )?` + cantAny + `(?:internet|web)\b|(?:access to )?` + cantAny + `(?:real-time|live|current|up-to-date|latest) (?:information|data|news|prices?|weather|results?|scores?)|access to ` + cantAny + cantNews + `)|(?:browse|surf|search|access|use) the (?:internet|web)\b|(?:browse|search) online\b|look (?:(?:it|that|this|them|things) up\b|up (?:the |today['’]?s |current )?(?:weather|news|prices?|scores?|results?|exchange rates?)\b)` +
		`|(?:have (?:the |any )?(?:ability|capability|means|way) to )?(?:check|look up|access|provide|retrieve|fetch|get|give)(?: you)?(?: with)? ` + cantAny + cantNews + `)`)
	// cantMake is that for a picture or a 3D model, which such a model can have made: "I can't generate images", and
	// "I don't have the ability to draw pictures" (cantArt is what it's about).
	cantMake = regexp.MustCompile(cantNot + `(?:(?:have )?` + cantAny + `(?:ability|capability|capabilities|means|tools?|way) to (?:directly |actually )?|directly |actually )?` + cantArt)
	// cantElse: nothing here holds that. What cantFar names is somewhere else, unless it names something here as well.
	cantElse = regexp.MustCompile(`(?i)\b(?:conversations?|chats?|history|memor(?:y|ies)|thoughts?|mind|feelings|training)\b`)
	cantFar  = regexp.MustCompile(`(?i)\b(?:accounts?|subscriptions?|memberships?|orders?|profile|phone|location|camera|microphone|inbox|bank)\b`)
	cantHere = regexp.MustCompile(`(?i)\b(?:files?|folders?|director(?:y|ies)|documents?|photos?|pictures?|notes?|computer|machine|laptop|device|system|disk|drive|desktop|screen|clipboard|records|bills?|information|data|details)\b`)
	cantIf   = regexp.MustCompile(`(?i)\b(?:if|when|whenever|unless|where|says?|means?)\s*$`)
)

// saidItCant says whether a reply begins by saying so, before anything was tried in it. In the trials of Dec 22 2026
// Qwen3 4B answered "What's the wifi password?" that way with the password in the chat's own folder.
func (l *ollamaLoop) saidItCant(words string) bool {
	if l == nil || len(l.past) > 0 || l.does.call == "" && wantsWords(l.asked) {
		return false
	}
	words = cantBegins(words)
	if l.program.saidItCant(words) {
		return true
	}
	if l.program.onlyIt() { // it's right: the rest of this computer is closed to it (programs_slips.go)
		return false
	}
	return l.paints && cantMake.MatchString(words) || l.web && cantFind(cantWeb, words) || slices.ContainsFunc(cantSay, func(re *regexp.Regexp) bool { return cantFind(re, words) })
}

// cantBegins is the part of a reply where it would say so.
func cantBegins(words string) string {
	words, _, _ = strings.Cut(strings.TrimSpace(words), "```")
	return notQuoted(words[:min(len(words), 400)])
}

func cantFind(re *regexp.Regexp, words string) bool {
	for _, at := range re.FindAllStringIndex(words, -1) {
		rest, _, _ := strings.Cut(words[at[0]:], ".")
		if re == cantWeb { // the weather for where they are is on the web
			rest = strings.ReplaceAll(rest, "location", "")
		}
		if !cantIf.MatchString(words[:at[0]]) && !cantElse.MatchString(rest) && (!cantFar.MatchString(rest) || cantHere.MatchString(rest)) {
			return true
		}
	}
	return false
}

// cantOf is what a model says it can't get at, and the call that gets it there. acts: it does something, which the
// person may not have asked for.
var cantOf = []struct {
	re         *regexp.Regexp
	tool, call string
	acts       string
}{
	{regexp.MustCompile(`(?i)\bclipboard\b`), "computer", `computer with do "paste"`, ""},
	{regexp.MustCompile(`(?i)\b(?:your|the) screen\b`), "computer", `computer with do "screenshot"`, ""},
	{regexp.MustCompile(`(?i)\b(?:set|create|make|add|give)(?:ting|ing)? (?:[\w-]+ ){0,2}reminders?\b`), "computer", `computer with do "remind"`, "set a reminder"},
	{regexp.MustCompile(`(?i)\b(?:open|launch|start)(?:ing)? (?:[\w-]+ ){0,2}(?:apps?|applications?|programs?)\b`), "computer", `computer with do "open"`, "open an app"},
	{cantMake, "make_assets", "make_assets with what it shows", "have a picture or a 3D model made"},
}

// cantLine has it look, or do what was asked for. words are what it said, names the chat's tools. It names the call to
// make: told only what its tools could reach, Qwen3 4B still didn't look in 17 of 18 tries, and told this it did in all
// 18.
func (l *ollamaLoop) cantLine(words string, names []string) string {
	call := l.does.call
	words = cantBegins(words)
	if call == "" && l.program.saidItCant(words) {
		where := map[bool]string{false: " is open on the person's computer, and your tools work in it. Call ", true: " runs for this chat, and your tools work in it. Call "}[l.program.own]
		return cantMark + ": " + l.program.name + where + l.program.looks + " now to see what's there, and then do what they asked.]"
	}
	for _, c := range cantOf {
		if call == "" && c.re.MatchString(words) && slices.Contains(names, c.tool) {
			if c.acts != "" {
				return cantMark + " and do things on this computer: to " + c.acts + ", call " + c.call + ". If that's what they asked for, call it now. If it isn't, answer them again.]"
			}
			call = c.call
		}
	}
	if call != "" {
		return cantMark + ", and do it: it's the person's own computer, and they want you to. Now call " + call + "." + yesFirst(call) + "]"
	}
	if l.web && cantFind(cantWeb, words) && slices.Contains(names, "web_search") {
		return cantMark + ` things up on the web. Do that before you answer: call web_search with a few words of what they asked. If nothing turns up, say that you looked.]`
	}
	web := ""
	if slices.Contains(names, "web_search") {
		web = " (or web_search, for something on the web)"
	}
	return cantMark + ": it's the person's own computer, and they want you to. Look before you answer: call search_files with one word of what they asked" + web +
		". If nothing turns up, say that you looked.]"
}

// ---------- a reply that says more than was done ----------

// claimEnd is what stands after what was changed: "the file is", not "the file system".
const claimEnd = `(?:$|[.,;:!?)]|\s+(?:is|are|was|were|has|have|and|but|so|to|into|in|as|at|on|for|you|called|named|now|successfully|there|here)\b)`

// claimSays is a reply saying that something was changed; claimOf is what it says it of, a file or a folder. What
// follows a word of claimStops isn't what was changed ("I've written a summary of the file"), nor is there a change
// where claimNot follows ("was created on 3 May", "I added up the amounts").
var (
	claimSays  = regexp.MustCompile(`(?i)\b(?:(I(?:['’]ve| have)?(?: just| now| also)?)|(?:has|have) been|was|were|is now|are now)\s+(?:now\s+)?(?:successfully\s+)?(renamed|moved|deleted|removed|saved|created|updated|written|wrote|copied|edited|changed|added|replaced|corrected|made)\b`)
	claimOf    = regexp.MustCompile("(?i)\\b(?:files?|folders?|documents?)\\b|[\\w-]\\.(?:txt|md|csv|json|html?|py|js|docx?|xlsx?|pptx?|pdf|png|jpe?g)\\b")
	claimStops = regexp.MustCompile(`(?i)\b(?:of|from|about|for|with|showing|listing|based|using|that|which|where)\b`)
	claimBy    = regexp.MustCompile(`(?i)^\s+by\s+([\p{L}'’-]+)`) // "by Sam" is who it was, "by replacing its words" is how it says it did it
	claimNot   = regexp.MustCompile(`(?i)^\s+(?:up\b|since\b|before\b|last\b|earlier\b|yesterday\b|(?:on|in|at)\s+(?:\d|(?:jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec|mon|tue|wed|thu|fri|sat|sun))|(?:all\s+)?(?:(?:the|these|those|your)\s+)?(?:numbers|amounts|values|rows|figures|prices|costs|totals|entries)\b)`)
	claimLines = regexp.MustCompile(`[.!:]\s+|\n+`)

	// Where the person asked for no change, words of that kind mostly tell of files in general, or of what became of
	// one ("PDF files were created to look the same everywhere", "the file was moved or deleted"). They're a claim
	// when the model says it of itself (claimSays' first group), or as something just done (claimNow), of a file by
	// its name (claimNamed) or of the one file there is (claimThing).
	claimNow   = regexp.MustCompile(`(?i)\b(?:is|are) now\s+(?:successfully\s+)?$|\bsuccessfully\b`)
	claimDone  = regexp.MustCompile(`(?i)^\W*(?:all )?(?:done|set|finished)\b\W`)
	claimNamed = regexp.MustCompile("(?i)[\\w-]\\.(?:txt|md|csv|json|html?|py|js|docx?|xlsx?|pptx?|pdf|png|jpe?g)\\b")
	claimThing = regexp.MustCompile(`(?i)\b(?:the|your|this|that|a|an|new)\s+(?:[\w'’-]+\s+){0,2}?(?:file|folder)` + claimEnd)
	claimMine  = regexp.MustCompile(`(?i)\b(?:files?|folders?)` + claimEnd + `|\b(?:in|into|to) (?:the |a |your |this )?(?:folder|trash|bin|desktop|downloads)\b`)
	claimInto  = regexp.MustCompile(`(?i)^\s+(?:to|as|in|into)\s+\S*[\w-]\.\w{2,5}\b`)
	claimOr    = regexp.MustCompile(`(?i)^(?:,[^.]{0,30})?\s+or\b`)
	claimIf    = regexp.MustCompile(`(?i)\b(?:if|once|when|after|until|unless|or|whether)\b`)
	claimIfI   = regexp.MustCompile(`(?i)\b(?:if|once|when|after|until|unless|or|whether)$`)

	// Asked to change something, and having looked at the person's files, a reply is held to looser words: "I found
	// your list and ticked off milk". claimMay is a sentence that tells of no such thing.
	claimLoose = regexp.MustCompile(`(?i)\b(?:I(?:['’]ve| have)?\b.*?|(?:is|are|was|were|(?:has|have) been)\s+(?:now\s+)?(?:successfully\s+)?)\b(ticked|(?:checked|crossed) off|marked|renamed|moved|deleted|removed|saved|created|updated|edited|changed|added|replaced|corrected|fixed|rewrote|rewritten|copied)\b`)
	claimCode  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	claimMay   = regexp.MustCompile(`(?i)\b(?:not|never|nothing|unable|would|could|should|can|cannot|will|if|once|before|unless)\b|n['’]t\b|['’]ll\b`)
)

// claimsMore is what a reply's words say was done ("renamed", "updated", or claimedDone for what was asked for) when no
// tool changed anything in it: small models say "The file has been renamed" when they have no way to rename it, or tell
// of an edit they never made. "" when they say no such thing.
func (l *ollamaLoop) claimsMore(words string) string {
	if l == nil || l.made > 0 || l.madeUp { // "I've renamed the files in the example" is true
		return ""
	}
	if l.program.isAsked() { // it's no file that was to change (programLoop.tooSoon)
		return ""
	}
	if verb := l.saysChanged(words); verb != "" {
		return verb
	}
	if l.saysDone(words) {
		return claimedDone
	}
	return ""
}

// notNow says whether what stands after such a word tells of when that was, who did it, or what may have happened
// instead ("was moved or deleted").
func notNow(after string) bool {
	by := claimBy.FindStringSubmatch(after)
	return claimNot.MatchString(after) || claimOr.MatchString(after) || by != nil && !strings.HasSuffix(by[1], "ing")
}

// saysChanged is what the words say of a file: nothing when there's code in a reply to something else than a change to
// the person's files, since it tells of that then. A script's run counts for a change, but it works on a copy of the
// folder: it can't have moved or taken anything away.
func (l *ollamaLoop) saysChanged(words string) string {
	loose := l.saw > 0 && l.wants
	if strings.Contains(words, "```") {
		if !loose {
			return ""
		}
		words = claimCode.ReplaceAllString(words, "\n") // the list as it would be: small models write it out and stop
	}
	words = notQuoted(words)
	done := func(verb string) string {
		if verb = strings.ToLower(verb); l.ran > 0 && !movesAway(verb) {
			return ""
		}
		return verb
	}
	asked := l.wants && (len(l.past) > 0 || askNames.MatchString(askText(l.asked)))
	just := claimDone.MatchString(words)
	for _, s := range claimLines.Split(words, -1) {
		s = s[strings.LastIndex(s, "?")+1:] // what it asks isn't what it says
		for _, m := range claimSays.FindAllStringSubmatchIndex(s, -1) {
			verb, before, after := done(s[m[4]:m[5]]), strings.TrimSpace(s[:m[0]]), s[m[1]:]
			mine := m[2] >= 0
			if verb == "" || notNow(after) || claimIfI.MatchString(before) || !mine && claimIf.MatchString(before) {
				continue
			}
			into := claimInto.MatchString(after)
			if at := claimStops.FindStringIndex(after); at != nil {
				after = after[:at[0]]
			}
			of, one := claimOf, claimOf
			if !asked { // surer words, then
				of, one = claimMine, claimThing
				if !mine && (!just && !into && !claimNow.MatchString(s[:m[4]]) && !claimNow.MatchString(s[m[5]:]) || claimMay.MatchString(s)) {
					continue
				}
				if mine && (makingAsk.MatchString(askText(l.asked)) || wantsWords(l.asked)) {
					of = claimNamed
				}
			}
			switch {
			case claimNamed.MatchString(after), !mine && claimNamed.MatchString(before), mine && of.MatchString(after), !mine && (one.MatchString(after) || one.MatchString(before)):
				return verb
			}
		}
		if loose && !claimMay.MatchString(s) {
			if m := claimLoose.FindStringSubmatchIndex(s); m != nil && !notNow(s[m[1]:]) && done(s[m[2]:m[3]]) != "" {
				return done(s[m[2]:m[3]])
			}
		}
	}
	return ""
}

// ---------- a reply that answers before anything was done ----------

const (
	// undoneMark begins the line that has a model do what was asked for. The page knows it by its start.
	undoneMark = "[Chimera: that isn't done yet"
	// claimedDone is claimsMore's word for a reply that says it did what was asked for, which nothing in it did.
	claimedDone = "done"
)

// yesFirst is about the person's yes, for a model that's told to make a call: some ask for it themselves and wait.
func yesFirst(call string) string {
	if strings.HasSuffix(call, "organize_files") {
		return " In this chat's folder that's done at once. For anything elsewhere Chimera asks the person first."
	}
	return " When it needs the person's yes, Chimera asks them for it."
}

// saidDone is a reply saying so, once it was plainly asked for something to be done (does): "The reminder is set",
// "I've opened the calculator", "All tests passed".
var (
	saidDone = regexp.MustCompile(`(?i)\b(?:I(?:['’]ve| have)?(?: just| now| also| successfully)*|(?:has|have) been|was|were|is|are)\s+(?:(?:now|successfully|all|already)\s+)*(?:opened|launched|started|open|running|set(?: up)?|scheduled|added|created|zipped|unzipped|extracted|converted|resized|compressed|shrunk|cropped|rotated|trimmed|merged|joined|downloaded|installed|saved|ran|run|executed|copied|taken|took|put|placed|organi[sz]ed|sorted|tidied|moved|deleted|removed|renamed|backed up)\b|\btests? (?:have |has |all )*(?:passed|pass|succeeded)\b`)
	willDo   = regexp.MustCompile(`(?i)\bI(?:['’]ll| will) remind you\b`)

	// asksBack is a reply that waits for the person: a question, or "tell me which ones you mean". What many replies
	// end on (offersMore) isn't that.
	asksBack = regexp.MustCompile(`(?i)\?|n['’]t (?:sure|certain|clear)\b|(?:^|[.!:\n]\s*)(?:pick|name|give|say|specify|confirm|reply|answer)\b|\b(?:` +
		`(?:tell|give|show|send) me|let me know|please (?:say|tell|give|share|send|provide|specify|confirm|clarify|choose|pick|paste|upload|attach|list|name|check|reply|answer|describe)|say (?:which|what|when|where|how|yes|so|the word)|(?:need|want|like|have) to know|` +
		`I(?:['’]ll| will|['’]d| would)?(?: just| only| still)? need (?:you|your|to|more|some|one|a|an|the)|could you|can you|would you|do you|are you|(?:should|shall) (?:I|we|it|they|the)|want me to|which (?:one|ones|files?|of)|(?:once|when(?:ever)?|as soon as) you|` +
		`if you(?:['’]d)? (?:want|like|wish|agree|prefer|confirm|tell|say|give|share|mean)|before I|just say|waiting for|up to you|your (?:go-ahead|ok|okay|confirmation|permission|choice|call)|depends|question|unclear|unsure|not (?:sure|certain|clear)|` +
		`(?:can['’]t|cannot|hard to|couldn['’]t) (?:tell|say)|(?:does|did|have|has)(?:n['’]t| not) (?:say|said|tell|told|mention(?:ed)?|give|given|specify|specified|name|named))\b`)
	offersMore = regexp.MustCompile(`(?i)\b(?:(?:and |please |just )*let me know if (?:you (?:need|have|want) (?:any|more|further|help|something|other|additional)|there(?:['’]s| is) anything|I can|that)[^.!?\n]*|(?:is there |do you need |can I help (?:you )?with )?(?:any(?:thing| other| further| more)?)(?: \w+)? (?:else|help|questions?)\b[^.!?\n]*|if you (?:need|have|want) (?:any|more|further|help|something)[^.!?\n]*|(?:how|what) (?:else )?can I (?:help|do)[^.!?\n]*)[.!?]*`)
	// Of files that are to go it says that they are, or will be (goes), and has nothing to say against it (doubts).
	goes   = regexp.MustCompile(`(?i)\b(?:sure|ok|okay|done|gone|certainly|of course|no problem|right away|on it|deleted|removed|trashed|thrown|moved|cleaned|deleting|removing|moving|cleaning)\b|\bI(?:['’]ll| will)(?: now)? (?:delete|remove|move|throw|clean|get|take|do|start|go)\b`)
	doubts = regexp.MustCompile(`(?i)\b(?:not|cannot|never|careful(?:ly)?|permanent(?:ly)?|undone|undo|recover|back ?up|warning|risk(?:y)?|instead|rather|however|but|hold on|only cop(?:y|ies))\b|n['’]t\b`)
)

// tooSoon says whether a reply answers a message that plainly asks for something to be done without having called
// anything, unless it asks the person something: what's on the clipboard or left on the disk can only be made up then.
func (l *ollamaLoop) tooSoon(words string) bool {
	if l != nil && !l.refused && l.program.tooSoon(words, len(l.past) > 0, l.made > 0) {
		return true
	}
	if l == nil || l.does.call == "" || len(l.past) > 0 || strings.TrimSpace(words) == "" {
		return false
	}
	words = offersMore.ReplaceAllString(claimCode.ReplaceAllString(words, "\n"), " ")
	return !asksBack.MatchString(words) && (!l.does.throws || goes.MatchString(words) && !doubts.MatchString(words))
}

// saysDone says whether a reply claims to have done what was asked for, with no call that went well and does more
// than look.
func (l *ollamaLoop) saysDone(words string) bool {
	if l.does.call == "" || l.does.looks || l.ran > 0 {
		return false
	}
	words = notQuoted(claimCode.ReplaceAllString(words, "\n"))
	for _, s := range claimLines.Split(words, -1) {
		s = s[strings.LastIndex(s, "?")+1:]
		if l.saw > 0 && strings.Contains(strings.ToLower(s), "already") { // it looked, and it was so
			continue
		}
		if at := saidDone.FindStringIndex(s); willDo.MatchString(s) || at != nil && !claimMay.MatchString(s) && !claimIfI.MatchString(strings.TrimSpace(s[:at[0]])) && !notNow(s[at[1]:]) {
			return true
		}
	}
	return false
}

func (l *ollamaLoop) undoneLine() string {
	if l.program != nil && l.program.soon != "" {
		return l.program.undoneLine()
	}
	return undoneMark + ": you haven't called what does it. Now call " + l.does.call + ", and answer from what it gives." + yesFirst(l.does.call) + "]"
}

func movesAway(verb string) bool {
	return verb == "renamed" || verb == "moved" || verb == "deleted" || verb == "removed"
}

// claimMark begins the line that has a model do what it said it did. The page knows it by its start.
const claimMark = "[Chimera: nothing was changed"

// claimLine asks it to, once a reply: names are the chat's tools. As with cantLine it's the call to make that does it:
// of nine tries each on Qwen3 4B, "if the person asked for a change, make it now" had none made and this all nine.
func (l *ollamaLoop) claimLine(verb string, names []string) string {
	if l.refused {
		return claimMark + ": the person said no to what you asked for. Don't ask again. Tell them that it isn't done.]"
	}
	if verb == claimedDone {
		return l.undoneLine()
	}
	if l.program.onlyIt() {
		return claimMark + ": this chat works in " + l.program.name + " alone, not on the person's files. Tell them that it isn't done.]"
	}
	if movesAway(verb) && !slices.Contains(names, "organize_files") && (l.moves || !l.wants) {
		return claimMark + ": none of your tools can move, rename or delete a file. Tell the person that it isn't done.]"
	}
	if !l.wants { // they may not have wanted one
		return claimMark + ": none of your calls changed a file. If the person asked for a change, make it now with a call. If they didn't, answer them again, without saying that something was changed.]"
	}
	if movesAway(verb) && l.moves { // or it says that it took a line out of a list
		return claimMark + ". Call organize_files now, and answer once its result says it's done.]"
	}
	on := ""
	if l.file != "" {
		on = " on `" + l.file + "`"
	}
	return claimMark + ". Don't write it out in your reply: call edit_file" + on + " now (or write_file for all of it), and answer once its result says it's done.]"
}

// ---------- what's written ----------

// onItsOwnLine is content as it's added to a file: after a last line that has no end, it starts a new one, as the
// file's lines end. Models leave the end off the last line they write.
func onItsOwnLine(old []byte, content string) string {
	if len(old) == 0 || content == "" || old[len(old)-1] == '\n' || content[0] == '\n' || content[0] == '\r' {
		return content
	}
	if bytes.Contains(old, []byte("\r\n")) {
		return "\r\n" + content
	}
	return "\n" + content
}

// givesAllOfIt says whether what's to be added to a file is all of the file already, with more after it: small models
// ask to append and give the whole list again. It's written over then, rather than having its lines twice.
func givesAllOfIt(old []byte, content string) bool {
	was, now := strings.TrimSpace(strings.ReplaceAll(string(old), "\r\n", "\n")), strings.TrimSpace(strings.ReplaceAll(content, "\r\n", "\n"))
	return strings.Contains(was, "\n") && strings.HasPrefix(now, was+"\n")
}

// indentSpan is where the lines of find stand in text, once, with other spaces in front of them than find gives, and put
// with its lines moved as the file's are: small models put a space in front of a list's lines.
func indentSpan(text, find, put string) (span [2]int, moved string, ok bool) {
	want := strings.Split(strings.Trim(find, "\r\n"), "\n")
	lines := strings.SplitAfter(text, "\n")
	bare := func(l string) string { return strings.TrimSpace(l) }
	if bare(want[0]) == "" {
		return span, "", false
	}
	at := 0
	for i := 0; i+len(want) <= len(lines); i++ {
		if n := len(want); slices.EqualFunc(lines[i:i+n], want, func(a, b string) bool { return bare(a) == bare(b) }) {
			if ok {
				return span, "", false // twice
			}
			got := make([]string, n)
			for k, l := range lines[i : i+n] {
				got[k] = strings.TrimRight(l, "\r\n")
			}
			size := len(strings.Join(lines[i:i+n], ""))
			span, ok = [2]int{at, at + size - (len(lines[i+n-1]) - len(got[n-1]))}, true
			end := "\n"
			if strings.Contains(text, "\r\n") {
				end = "\r\n"
			}
			for k := range want {
				want[k] = strings.TrimRight(want[k], "\r")
			}
			moved = strings.Join(reindented(strings.Split(strings.ReplaceAll(strings.Trim(put, "\r\n"), "\r\n", "\n"), "\n"), want, got), end)
		}
		at += len(lines[i])
	}
	return span, moved, ok
}

// readsNow is how the lines an edit changed read now, so a model sees what it did and what it left: told only that a
// line was changed, Qwen3 4B said it had ticked off milk and eggs where it had ticked off milk.
func readsNow(text string, from, until int) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	from, until = max(from-2, 1), min(until+1, len(lines))
	if from > until || until-from > 14 {
		return ""
	}
	now := strings.Join(lines[from-1:until], "\n")
	if len(now) > 1500 {
		return ""
	}
	return fmt.Sprintf("\nLines %d to %d read now:\n```\n%s\n```", from, until, now)
}

// countWithScript is a line after a table in the chat's folder that has a script open it for sums and counts: a small
// model types the numbers it read into its script instead, and leaves some out.
func (ts *toolSet) countWithScript(pl place, rel, format string) string {
	if !ts.inOllama || pl.outside || format != "CSV" && format != "TSV" || !ts.has("run_script") {
		return ""
	}
	return fmt.Sprintf("[Chimera: for a sum, a count or a table of these, have run_script open %q itself. Don't copy the numbers.]", rel)
}

// ---------- a chat too long for its window ----------

// mayCut says whether what's sent may be cut once more after Ollama refused it: once for each round there is, since
// each may bring a long result.
func (l *ollamaLoop) mayCut(rounds int) bool {
	if l == nil || l.cutAt == rounds {
		return false
	}
	l.cutAt = rounds
	return true
}

// cutNewest is rounds with what the newest one's calls gave cut to a third, for a window that's fuller than Chimera
// counted (a table of figures takes a token for each digit). What came back from the other computers with one stays whole:
// it's said only once. It gives about how many tokens that saves.
func cutNewest(rounds []ToolRound) ([]ToolRound, int) {
	if len(rounds) == 0 {
		return rounds, 0
	}
	out := slices.Clone(rounds)
	last := out[len(out)-1]
	last.Calls = slices.Clone(last.Calls)
	saved := 0
	for i, c := range last.Calls {
		own, back, has := strings.Cut(c.Result, jobsBackHead)
		if len(own) <= 2*compactKeep {
			continue
		}
		short := cutAtLine(own, len(own)/3) + "\n[Chimera: cut here: it didn't fit in your window. Ask for less at a time.]"
		if has {
			short += jobsBackHead + back
		}
		saved += estimateTokens(c.Result) - estimateTokens(short)
		last.Calls[i].Result = short
	}
	out[len(out)-1] = last
	return out, max(saved, 0)
}

// cutAtLine is the first most bytes of s, to the end of a line when there's one near.
func cutAtLine(s string, most int) string {
	if len(s) <= most {
		return s
	}
	cut := s[:most]
	if i := strings.LastIndex(cut, "\n"); i > most/2 {
		cut = cut[:i]
	}
	return strings.ToValidUTF8(cut, "")
}

// ---------- calls written into the words ----------

// toolNamed is the tool a model meant by a name: one of names, however it's spelled ("readFile", "read-file",
// "functions.read_file"), else the name as it is.
func toolNamed(name string, names []string) string {
	name = strings.TrimSpace(name)
	if slices.Contains(names, name) {
		return name
	}
	bare := name
	if i := strings.LastIndexAny(bare, ".:/"); i >= 0 && i < len(bare)-1 {
		bare = bare[i+1:]
	}
	fold := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, s)
	}
	for _, n := range names {
		if fold(n) == fold(bare) {
			return n
		}
	}
	return name
}

// callOpeners are the ways models begin a call they write out: each server's own marks, which end up among the words
// when the model gets one of them wrong, or when Ollama has a plain template for it.
var callOpeners = []struct {
	re   *regexp.Regexp
	read func(rest string, m []string) ([]engineCall, int) // the calls there, and how many bytes they take
}{
	// <tool_call>{"name": "read_file", "arguments": {…}}</tool_call>, one or a list of them, and with other marks
	{regexp.MustCompile(`(?:<\|?/?tool_calls?(?:_begin|_start)?\|?>|\[/?TOOL_CALLS?\]|<\|python_tag\|>)\s*([\[{])`), readJSONCalls},
	// <function=read_file><parameter=path>notes.txt</parameter></function>, or with JSON inside
	{regexp.MustCompile(`<function=["']?([\w.:/-]+)["']?>\s*`), readTagCall},
	// <invoke name="read_file"><parameter name="path">notes.txt</parameter></invoke>
	{regexp.MustCompile(`<invoke name=["']([\w.:/-]+)["']>\s*`), readTagCall},
	// [TOOL_CALLS]read_file[ARGS]{…}, <|tool_call>call:read_file{path:<|"|>notes.txt<|"|>}<tool_call|>, functions.read_file:0{…},
	// <|channel|>commentary to=functions.read_file <|constrain|>json<|message|>{…}
	{regexp.MustCompile(`(?:\[TOOL_CALLS?\]|<\|tool_call>\s*call:|<\|tool_call_begin\|>\s*(?:functions\.)?|\bto=functions\.|\bfunctions\.)([\w-]+)(?::\d+)?(?:\s*(?:\[ARGS\]|\[CALL_ID\]\w+|<\|[\w]+\|>|json))*\s*(\{)`), readNamedCall},
	// Action: read_file, then Action Input: {…}
	{regexp.MustCompile(`(?m)^\s*Action:\s*([\w-]+)\s*\n\s*Action Input:\s*`), readActionCall},
}

// callClosers are marks left behind once a call is taken out of the words.
var callClosers = regexp.MustCompile(`</?tool_calls?>|<\|?/?tool_calls?\|?>|<\|tool_calls?(?:_section)?_(?:begin|end)\|>|<\|tool_call_argument_begin\|>|\[/?TOOL_CALLS?\]|</function(?:_calls)?>|<function_calls>|<\|(?:call|eom_id|eot_id|python_tag)\|>|<\|"\|>`)

// writtenCall is a call found in a reply's words, from at to end.
type writtenCall struct {
	at, end int
	made    []engineCall
	known   bool // the chat has the tools it calls
	fenced  bool // it stands in a code block
}

// callsIn finds what's written with a call's marks, in its order. names are the chat's tools.
func callsIn(words string, names []string) (out []writtenCall) {
	var all []writtenCall
	for _, o := range callOpeners {
		for _, m := range o.re.FindAllStringSubmatchIndex(words, -1) {
			sub := make([]string, len(m)/2)
			for i := range sub {
				if m[2*i] >= 0 {
					sub[i] = words[m[2*i]:m[2*i+1]]
				}
			}
			from := m[1]
			if l := sub[len(sub)-1]; l == "{" || l == "[" { // the arguments, or the whole call, begin with the last thing matched
				from--
			}
			made, n := o.read(words[from:], sub)
			if len(made) == 0 {
				continue
			}
			c := writtenCall{at: m[0], end: from + n, made: made, known: true}
			for i := range made {
				made[i] = insideCall(made[i], names)
				c.known = c.known && slices.Contains(names, made[i].name)
			}
			all = append(all, c)
		}
	}
	slices.SortStableFunc(all, func(a, b writtenCall) int { return a.at - b.at })
	from, fences := 0, 0
	for _, c := range all {
		if c.at < from { // in the arguments of the one before
			continue
		}
		fences += strings.Count(words[from:c.at], "```")
		c.fenced, from = fences%2 == 1, c.end
		out = append(out, c)
	}
	return out
}

// insideCall is a call under the name the chat has for its tool. One to a tool there isn't, whose arguments are a call
// themselves, is that one: told to write <call>{"name": …}</call>, a job's model called "call" with its server's own marks
// on Dec 24 2026, a "name" and "arguments" for it, and that went into a file as the chapter it was to write.
func insideCall(c engineCall, names []string) engineCall {
	c.name = toolNamed(c.name, names)
	if slices.Contains(names, c.name) {
		return c
	}
	if name, args, ok := namedCall(c.args); ok {
		if name = toolNamed(strings.TrimSpace(name), names); slices.Contains(names, name) {
			return engineCall{name: name, args: args}
		}
	}
	return c
}

// writtenCalls finds the calls a model wrote into its words instead of making, and gives them with the words that are
// left. names are the chat's tools. A call is one when it's written with a call's marks, or when it's the last thing
// in a reply with no other code block (writtenLast); not when quoted says the chat already holds that text, since a
// model may show what it read in a file or on a page. Nor is an example one, which it may show to somebody who asks
// what calls look like (asked is their newest message): then it would be done instead of shown.
func writtenCalls(words string, names []string, quoted func(string) bool, asked string) ([]engineCall, string) {
	if !strings.ContainsAny(words, "{<(") && !strings.Contains(words, "Action Input:") || wantsCallsShown(asked, names) {
		return nil, words
	}
	held := heldBack(asked)
	example := func(before, piece string, made []engineCall) bool {
		return quoted != nil && quoted(piece) || saysLikeThis(before) ||
			slices.ContainsFunc(made, func(c engineCall) bool { return held(c) })
	}
	var calls []engineCall
	var left strings.Builder
	from, shown, found := 0, false, callsIn(words, names)
	for i, c := range found {
		if len(calls) >= 20 {
			break
		}
		switch {
		case !c.known && (c.fenced || strings.TrimSpace(callClosers.ReplaceAllString(words[c.end:], "")) != ""):
			continue // a tool there isn't, in an example or in the middle of the words
		case c.fenced && (shown || wordsAfter(words, found[i:])):
			shown = true // it speaks of the call it shows, and of the others then
			continue
		case example(words[:c.at], words[c.at:c.end], c.made):
			continue
		}
		calls = append(calls, c.made...)
		left.WriteString(words[from:c.at])
		from = c.end
	}
	if len(found) == 0 {
		if call, before, piece, ok := writtenLast(words, names); ok && !example(before, piece, []engineCall{call}) {
			return []engineCall{call}, before
		}
	}
	if len(calls) == 0 {
		return nil, words
	}
	left.WriteString(words[from:])
	return calls, strings.TrimSpace(emptyFences.ReplaceAllString(callClosers.ReplaceAllString(left.String(), ""), ""))
}

// wordsAfter says whether words follow the first of these calls, and not only more calls and the marks around them.
func wordsAfter(words string, found []writtenCall) bool {
	for i, c := range found {
		to := len(words)
		if i+1 < len(found) {
			to = found[i+1].at
		}
		if strings.TrimSpace(fenceMarks.ReplaceAllString(callClosers.ReplaceAllString(words[c.end:to], ""), "")) != "" {
			return true
		}
	}
	return false
}

var fenceMarks = regexp.MustCompile("(?m)^[ \t]*```[\\w-]*[ \t]*$")

var (
	// callTalk is a message that speaks of tool calls, and callShown asks for one to be shown. \x00 stands for the name of
	// one of the chat's tools: the person's functions and tables are written like those (build_index, user_accounts).
	// callIn is a message about the calls in the person's own code.
	callTalk  = regexp.MustCompile(`\b(?:tool|function)[- ]?(?:calls?|calling|use)\b|<tool_call|\bcall(?:s|ing)?\b[^.?!\n]{0,20}\x00|\x00 (?:tool|call|function)\b|\b(?:arguments?|parameters?|json|xml|syntax|schema|format|examples?|samples?)\b[^.?!\n]{0,30}\x00`)
	snakeCase = regexp.MustCompile(`\b[a-z]+_[a-z_]+\b`)
	callShown = regexp.MustCompile(`\b(?:examples?|samples?|looks? like|syntax|format|schema|json|xml|template|document(?:ation)?|guide|tutorial|explain|describe|show (?:me|us|one|an?)|write out|spell out|written)\b|\b(?:what|how|which)\b[^.?!\n]*\?`)
	callIn    = regexp.MustCompile(`\b[\w-]+\.[a-z]\w{0,4}\b|\bin (?:my|this|the|our|that) (?:\w+ )?(?:code|file|script|project|folder|repo|app|page|program|module|class)\b|\bcalls? (?:are |is )?(?:\w+ )?in (?:here|line \d+|(?:my|our) (?:notes|documents?))\b|\b(?:this|that|these|those) function calls? (?:do|does|mean|means|return|returns|for)\b|\bcalls? (?:does|do) (?:my|this|the|our|that) (?:\w+ )?(?:code|script|app|page|program|game)\b`)
	// callHeld: they say not to run it.
	callHeld = regexp.MustCompile(`\b(?:don'?t|do not|never|without|rather than|instead of) (?:actually |really |yet )?(?:run(?:ning)?|call(?:ing)?|execut(?:e|ing)|invok(?:e|ing)|perform(?:ing)?|do(?:ing)?)(?: (?:it|that|this|them|one|anything|any of (?:it|them)|(?:the|any) (?:calls?|tools?|commands?|scripts?))\b|\W*$|[.,;!?])`)
	// likeThis is what a model says before an example. When it speaks of itself it's about to do it.
	likeThis = regexp.MustCompile(`(?i)\b(?:for (?:example|instance)|e\.g\.|an? (?:\w+ )?(?:example|sample)|examples?|(?:would|could|might|should|can) look|looks? (?:something )?like|you(?:['’]d| would| could| can) (?:write|call|send|use|say))\b[^\n.!?]*[:.,]?\s*$`)
	itsOwn   = regexp.MustCompile(`(?i)\b(?:I(?:['’]ll| will|['’]m| am| need| should| have| can|['’]d)|let me|let['’]s)\b`)
)

// wantsCallsShown says whether the person asks what a call looks like. names are the chat's tools.
func wantsCallsShown(asked string, names []string) bool {
	s := askText(asked)
	talk := snakeCase.ReplaceAllStringFunc(s, func(w string) string {
		if slices.Contains(names, w) {
			return "\x00"
		}
		return w
	})
	return callTalk.MatchString(talk) && callShown.MatchString(s) && !callIn.MatchString(s)
}

var (
	// elseHeld: nothing besides what they ask for ("rename it, and don't run anything else").
	elseHeld = regexp.MustCompile(`\b(?:anything|any (?:calls?|tools?|commands?|scripts?)) else\b`)
	// callDone is a callHeld that speaks of what they ask for itself, and not of a program.
	callDone = regexp.MustCompile(`\b(?:perform|do)(?:ing)?(?: (?:it|that|this|them|one|any|anything|the)\b|\W*$)`)
	// textAsked asks for something to be written, which is what it says up to its first "that" or the like. callAsked:
	// that's only the call, or how it's done.
	textAsked = regexp.MustCompile(`^((?:write|make|create|generate|build|prepare|save|put|add|append|insert|jot|fix|correct|change|update|edit|replace|rewrite)\b.*?)(?:$|[.,;:!?](?:\s|$)| (?:that|which|to|for|of|with|in|from|on|as|so|and|but|i|you|we|it)\b)`)
	callAsked = regexp.MustCompile(`\b(?:calls?|commands?|json|xml|syntax|examples?|arguments?|parameters?|steps?|instructions?|how|what)$`)
)

// heldBack says which calls the person said not to make: whatever would change something. But who wants a program
// written and not run gets it written.
func heldBack(asked string) func(engineCall) bool {
	s := elseHeld.ReplaceAllString(askText(asked), "the rest")
	held := callHeld.FindAllString(s, -1)
	written := false
	if len(held) > 0 && !slices.ContainsFunc(held, callDone.MatchString) {
		todo, _ := plainAsks(callHeld.ReplaceAllString(s, " "))
		written = slices.ContainsFunc(todo, func(r string) bool {
			m := textAsked.FindStringSubmatch(r)
			return m != nil && !callAsked.MatchString(m[1])
		})
	}
	return func(c engineCall) bool {
		return len(held) > 0 && changesThings(c.name, c.args) && !(written && (c.name == "write_file" || c.name == "edit_file"))
	}
}

// saysLikeThis says whether the words before a call end in saying that it's an example.
func saysLikeThis(before string) bool {
	before = strings.TrimSpace(fenceMarks.ReplaceAllString(before, ""))
	line := before[strings.LastIndex(before, "\n")+1:]
	return likeThis.MatchString(line) && !itsOwn.MatchString(line)
}

// emptyFences is a code block with nothing left in it.
var emptyFences = regexp.MustCompile("(?m)^[ \t]*```[\\w]*[ \t]*\\n\\s*```[ \t]*$")

// readJSONCalls reads {"name": …, "arguments": {…}}, or a list of those.
func readJSONCalls(rest string, _ []string) ([]engineCall, int) {
	dec := json.NewDecoder(strings.NewReader(rest))
	var raw json.RawMessage
	if dec.Decode(&raw) != nil {
		return nil, 0
	}
	list := []json.RawMessage{raw}
	if strings.HasPrefix(rest, "[") && json.Unmarshal(raw, &list) != nil {
		return nil, 0
	}
	var out []engineCall
	for _, one := range list {
		name, args, ok := namedCall(one)
		if !ok {
			return nil, 0
		}
		out = append(out, engineCall{name: name, args: args})
	}
	return out, int(dec.InputOffset())
}

// namedCall reads a call written as one JSON object, in the shapes models give it.
func namedCall(raw json.RawMessage) (string, json.RawMessage, bool) {
	var c struct {
		Name       string          `json:"name"`
		Tool       string          `json:"tool"`
		ToolName   string          `json:"tool_name"`
		Function   json.RawMessage `json:"function"`
		Arguments  json.RawMessage `json:"arguments"`
		Parameters json.RawMessage `json:"parameters"`
		Args       json.RawMessage `json:"args"`
		Input      json.RawMessage `json:"input"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return "", nil, false
	}
	name := firstOf(c.Name, c.ToolName, c.Tool)
	if name == "" && len(c.Function) > 0 { // {"function": "read_file", "arguments": …} or {"function": {"name": …}}
		if json.Unmarshal(c.Function, &name) != nil {
			return namedCall(c.Function)
		}
	}
	for _, a := range []json.RawMessage{c.Arguments, c.Parameters, c.Args, c.Input} {
		if len(a) == 0 || string(a) == "null" {
			continue
		}
		var o map[string]any
		if s := argsText(a); json.Unmarshal([]byte(s), &o) == nil {
			return name, callArgs(s), name != ""
		}
	}
	return "", nil, false
}

var paramRe = regexp.MustCompile(`(?s)^\s*<parameter(?:=| name=)["']?([\w-]+)["']?(?: string="(?:true|false)")?>(.*?)</parameter>`)

// readTagCall reads what follows <function=name>: its parameters, each in tags of its own, or JSON.
func readTagCall(rest string, m []string) ([]engineCall, int) {
	if args, n := jsonArgs(rest); n > 0 {
		return []engineCall{{name: m[1], args: args}}, n
	}
	args := map[string]json.RawMessage{}
	n := 0
	for {
		p := paramRe.FindStringSubmatch(rest[n:])
		if p == nil {
			break
		}
		args[p[1]] = paramValue(p[2])
		n += len(p[0])
	}
	if !strings.Contains(rest[n:], "</function>") && !strings.Contains(rest[n:], "</invoke>") {
		return nil, 0 // it was cut off
	}
	b, _ := json.Marshal(args)
	return []engineCall{{name: m[1], args: b}}, n + strings.Index(rest[n:], ">") + 1
}

// jsonArgs reads arguments written as a JSON object, and how many bytes it takes (0: there's none).
func jsonArgs(rest string) (json.RawMessage, int) {
	if !strings.HasPrefix(rest, "{") {
		return nil, 0
	}
	dec := json.NewDecoder(strings.NewReader(rest))
	var o map[string]json.RawMessage
	if dec.Decode(&o) != nil {
		return nil, 0
	}
	b, _ := json.Marshal(o)
	return b, int(dec.InputOffset())
}

// paramValue is a parameter's words as JSON: a list or an object when that's what they are, else a string, without
// the line breaks the tags stand on.
func paramValue(s string) json.RawMessage {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "\n"), "\n")
	if t := strings.TrimSpace(s); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		if json.Valid([]byte(t)) {
			return json.RawMessage(t)
		}
	}
	return jsonString(s)
}

// readNamedCall reads a call whose name went before its arguments: JSON, or Gemma's own form of it, whose quotes are
// marks (<|"|>) and whose keys have none.
func readNamedCall(rest string, m []string) ([]engineCall, int) {
	if args, n := jsonArgs(rest); n > 0 {
		return []engineCall{{name: m[1], args: args}}, n
	}
	const quote = `<|"|>`
	end := strings.Index(rest, "}<tool_call|>")
	if end < 0 || !strings.Contains(rest, quote) {
		return nil, 0
	}
	var b strings.Builder
	for i, part := range strings.Split(rest[:end+1], quote) {
		if i%2 == 1 {
			b.Write(jsonString(part))
			continue
		}
		b.WriteString(bareKeys.ReplaceAllString(part, `$1"$2":`))
	}
	if _, n := jsonArgs(b.String()); n == 0 {
		return nil, 0
	}
	return []engineCall{{name: m[1], args: callArgs(b.String())}}, end + 1
}

var bareKeys = regexp.MustCompile(`([{,]\s*)([A-Za-z_]\w*)\s*:`)

// readActionCall reads what follows "Action Input:": JSON, or a line of words.
func readActionCall(rest string, m []string) ([]engineCall, int) {
	if args, n := jsonArgs(rest); n > 0 {
		return []engineCall{{name: m[1], args: args}}, n
	}
	line, _, _ := strings.Cut(rest, "\n")
	if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "{") {
		return nil, 0
	}
	return []engineCall{{name: m[1], args: jsonString(strings.TrimSpace(line))}}, len(line) // readArgs reads bare words as the one thing it needs
}

var (
	lastFenceRe = regexp.MustCompile("(?s)```([\\w-]*)[ \t]*\\n(.*?)\\n?[ \t]*(?:```)?\\s*$")
	pyCallRe    = regexp.MustCompile(`(?s)^\s*(?:print\()?\s*(?:default_api\.|functions\.)?([A-Za-z_]\w*)\((.*?)\)\)?\s*$`)
	pyArgRe     = regexp.MustCompile(`(?s)^\s*([A-Za-z_]\w*)\s*=\s*("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|-?\d+(?:\.\d+)?|True|False|None)\s*(?:,|$)`)
)

// writtenLast finds a call that has no marks: JSON that names one of the chat's tools and gives its arguments, or a
// tool_code block with a call as Python writes one, as the last thing of a reply that has no other code block. It
// gives the words before it, and the call as it was written.
func writtenLast(words string, names []string) (call engineCall, before, body string, ok bool) {
	lang := ""
	switch strings.Count(words, "```") {
	case 0:
		i := strings.Index(words, "{") // the words before it hold no brace
		if i < 0 {
			return call, "", "", false
		}
		if j := strings.LastIndex(words[:i], "["); j >= 0 && strings.TrimSpace(words[j+1:i]) == "" {
			i = j
		}
		before, body = words[:i], strings.TrimSpace(words[i:])
	case 1, 2:
		m := lastFenceRe.FindStringSubmatchIndex(words)
		if m == nil {
			return call, "", "", false
		}
		before, lang, body = words[:m[0]], strings.ToLower(words[m[2]:m[3]]), strings.TrimSpace(words[m[4]:m[5]])
	default:
		return call, "", "", false
	}
	before = strings.TrimSpace(before)
	if strings.HasPrefix(body, "{") || strings.HasPrefix(body, "[") {
		made, n := readJSONCalls(body, nil)
		if len(made) != 1 || strings.TrimSpace(body[n:]) != "" {
			return call, "", "", false
		}
		call = engineCall{name: toolNamed(made[0].name, names), args: made[0].args}
		return call, before, body, slices.Contains(names, call.name)
	}
	if m := pyCallRe.FindStringSubmatch(body); m != nil && (lang == "tool_code" || lang == "tool_call") {
		call.name = toolNamed(m[1], names)
		call.args, ok = pythonArgs(m[2])
		return call, before, body, ok && slices.Contains(names, call.name)
	}
	return call, "", "", false
}

// pythonArgs reads path="notes.txt", max_lines=40 as JSON.
func pythonArgs(s string) (json.RawMessage, bool) {
	args := map[string]any{}
	for strings.TrimSpace(s) != "" {
		m := pyArgRe.FindStringSubmatch(s)
		if m == nil {
			return nil, false
		}
		switch v := m[2]; {
		case v == "True", v == "False":
			args[m[1]] = v == "True"
		case v == "None":
		case v[0] == '"' || v[0] == '\'':
			args[m[1]] = pythonString(v)
		default:
			args[m[1]] = json.Number(v)
		}
		s = s[len(m[0]):]
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(args)
	return json.RawMessage(bytes.TrimSpace(b.Bytes())), true
}

// pythonString is a Python string's words.
func pythonString(v string) string {
	in := v[1 : len(v)-1]
	if v[0] == '\'' {
		in = strings.ReplaceAll(strings.ReplaceAll(in, `\'`, `'`), `"`, `\"`)
	}
	if s, err := strconv.Unquote(`"` + strings.ReplaceAll(in, "\n", `\n`) + `"`); err == nil {
		return s
	}
	return in
}

// quotedIn says of a piece of a reply whether the chat it answers already holds it, apart from its spaces: a model
// showing what a file or a page says isn't calling anything.
func quotedIn(req map[string]any) func(string) bool {
	squeeze := func(s string) string { return strings.Join(strings.Fields(s), "") }
	var held []string
	return func(piece string) bool {
		if held == nil {
			held = []string{}
			msgs, _ := req["messages"].([]map[string]any)
			for _, m := range msgs {
				if role, _ := m["role"].(string); role == "user" || role == "tool" {
					s, _ := m["content"].(string)
					held = append(held, squeeze(s))
				}
			}
		}
		p := squeeze(piece)
		return p != "" && slices.ContainsFunc(held, func(s string) bool { return strings.Contains(s, p) })
	}
}
