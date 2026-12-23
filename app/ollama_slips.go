package main

// What small models get wrong with tools, for the models in Ollama that have them (ollama_tools.go). Most people's
// local model has 4 to 14 billion parameters, and in the trials of Dec 22 2026 one of 4 sent the same wrong
// edit_file six times, gave an empty reply after a call Ollama threw away, and would have gone on for ever. So that
// a reply still ends well: a call written into its words is taken for the call it is (writtenCalls), one asked for
// again with nothing changed since isn't run again, an empty reply is asked for once more, one that's going in
// circles is asked for its last word without tools, and a chat Ollama says is too long goes once more, shorter.
// Wrong names and values in a call's arguments are read as they were meant for every model (readArgs).

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	loopRounds  = 60 // the most rounds one reply goes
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
	fresh   bool   // this round had a call that was run
	good    bool   // and one that went well
	last    bool   // it was asked for its last word: no more tools
	why     string // for the person: why it was
	cutAt   int    // how many rounds there were when what's sent was last cut
	asked   string // the person's newest message
	does    string // the call that does what it asks for, when it plainly asks for something to be done (callAskedFor)
	made    int    // calls that went well and changed something, a script's runs aside
	ran     int    // scripts that ran to their end: they work on a copy
	saw     int    // calls that went well and showed it something
	file    string // the file it read last
	claimed bool   // it was asked to do what it said it did
	refused bool   // the person said no to something it asked for
	unread  int    // calls Ollama couldn't read that it was asked for again
}

type pastCall struct {
	at     int // changes when it was made
	times  int
	failed bool
	said   string // what was wrong with it
}

func newOllamaLoop(spec EngineSpec, asked string, tools ...string) *ollamaLoop {
	if spec.Ollama == nil {
		return nil
	}
	return &ollamaLoop{name: spec.Name, past: map[string]pastCall{}, cutAt: -1, asked: asked,
		does: callAskedFor(asked, func(n string) bool { return slices.Contains(tools, n) })}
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

// repeatsFine is how many times a call may be made with the same arguments and nothing changed meanwhile: what the
// screen, the clipboard or a running program says changes by itself. A reminder or a message is made once.
func repeatsFine(tool string, args json.RawMessage) int {
	if tool == "run_command" || tool == "computer" && !changesThings(tool, args) {
		return 3
	}
	return 1
}

// again gives what a call made before comes to when it isn't run once more.
func (l *ollamaLoop) again(c engineCall) (ToolCall, bool) {
	if l == nil {
		return ToolCall{}, false
	}
	p, was := l.past[callKey(c)]
	if !was || p.at != l.changes || p.times < repeatsFine(c.name, c.args) {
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
	return out, true
}

// did notes a call that was run.
func (l *ollamaLoop) did(c ToolCall) {
	if l == nil {
		return
	}
	l.fresh = l.fresh || !strings.HasPrefix(c.Shown, notATool) && !strings.HasPrefix(c.Shown, "Not run:")
	l.refused = l.refused || c.Error && strings.Contains(c.Shown, "you said no")
	k := callKey(engineCall{name: c.Name, args: c.Args})
	p := l.past[k]
	if p.at != l.changes {
		p.times = 0
	}
	if !c.Error {
		l.good = true
		if changesThings(c.Name, c.Args) {
			l.changes++ // what it read before may read otherwise now
			if c.Name == "run_script" {
				l.ran++
			} else {
				l.made++
			}
		} else if l.saw++; c.Name == "read_file" {
			var a struct{ Path string }
			if json.Unmarshal(c.Args, &a) == nil && len(a.Path) < 200 && !strings.ContainsAny(a.Path, "`\n") {
				l.file = a.Path
			}
		}
	}
	l.past[k] = pastCall{at: l.changes, times: p.times + 1, failed: c.Error, said: c.Result}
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
	return true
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
// may go on).
func (l *ollamaLoop) after() string {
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
	l.fresh, l.good = false, false
	told := ""
	switch {
	case l.last:
		return ""
	case l.nowhere >= loopNowhere:
		l.why, told = l.name+" kept asking for the same things again", "you kept asking for the same things again"
	case l.errors >= loopErrors:
		l.why = fmt.Sprintf("The last %d things %s tried all went wrong", loopErrors, l.name)
		told = fmt.Sprintf("the last %d things you tried all went wrong", loopErrors)
	case l.rounds >= loopRounds:
		l.why = fmt.Sprintf("%s had gone back to its tools %d times", l.name, loopRounds)
		told = fmt.Sprintf("you've gone back to them %d times", loopRounds)
	default:
		return ""
	}
	l.last = true
	return lastWordMark + ": " + told + ". Answer the person now, in words. Say what you found or did, and say plainly what you couldn't do. Don't say anything was done unless a result above says it was.]"
}

// over says whether the reply was asked for its last word.
func (l *ollamaLoop) over() bool { return l != nil && l.last }

// notes are the reply's notes as it ends: that it was asked for its last word, and why its last request (part) was
// cut off, if it was. most is the longest reply set in Settings, and written the tokens this one took.
func (l *ollamaLoop) notes(part enginePart, most, written int) []string {
	if l == nil {
		return nil
	}
	var out []string
	if l.last {
		out = append(out, l.why+", so Chimera had it stop and answer with what it had. Look at what it did before you count on it.")
	}
	if part.finish == "length" && part.prompt+part.completion > 0 {
		words, thought := strings.TrimSpace(part.content) != "", strings.TrimSpace(part.thinking) != ""
		if !words && !thought { // a call that's cut off is thrown away, without a word
			out = append(out, l.name+" ran out of room while it was writing a call to one of its tools, so that call was lost. Ask it to go on, in smaller steps.")
		} else {
			out = append(out, cutNote(!words, most, written))
		}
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

// cantSay is how local models say they can't see the person's things: "I don't have access to your files", "I'm
// unable to check your calendar". English only.
var cantSay = regexp.MustCompile(`(?i)\bI(?:['’]m| am)?\s+(?:(?:currently|also|really|actually|personally|directly)\s+)?(?:do not|don['’]?t|can['’]?t|cannot|can not|unable to|not able to|have no)\s+(?:[\w-]+\s+){0,3}?(?:access|ability|see|view|check|look|open|read|browse|retrieve|search|information|real-time|know (?:your|where|what|which|when))\b`)

// saidItCant says whether a reply begins by saying so, before anything was tried in it. In the trials of Dec 22 2026
// Qwen3 4B answered "What's the wifi password?" that way with the password in the chat's own folder.
func (l *ollamaLoop) saidItCant(words string) bool {
	if l == nil || len(l.past) > 0 {
		return false
	}
	words, _, _ = strings.Cut(strings.TrimSpace(words), "```")
	return cantSay.MatchString(words[:min(len(words), 400)])
}

// cantOf is what a model says it can't get at, and the call that gets it there.
var cantOf = []struct {
	re         *regexp.Regexp
	tool, call string
}{
	{regexp.MustCompile(`(?i)\bclipboard\b`), "computer", `computer with do "paste"`},
	{regexp.MustCompile(`(?i)\b(?:your|the) screen\b`), "computer", `computer with do "screenshot"`},
	{regexp.MustCompile(`(?i)\breminders?\b`), "computer", `computer with do "remind"`},
	{regexp.MustCompile(`(?i)\b(?:open|launch|start)(?:ing)? (?:[\w-]+ ){0,2}(?:apps?|applications?|programs?)\b`), "computer", `computer with do "open"`},
}

// cantLine has it look, or do what was asked for. words are what it said, names the chat's tools. It names the call to
// make: told only what its tools could reach, Qwen3 4B still didn't look in 17 of 18 tries, and told this it did in all
// 18.
func (l *ollamaLoop) cantLine(words string, names []string) string {
	call := l.does
	for _, c := range cantOf {
		if call == "" && c.re.MatchString(words[:min(len(words), 400)]) && slices.Contains(names, c.tool) {
			call = c.call
		}
	}
	if call != "" {
		return cantMark + ", and do it: it's the person's own computer, and they want you to. Now call " + call + "." + yesFirst + "]"
	}
	web := ""
	if slices.Contains(names, "web_search") {
		web = " (or web_search, for something on the web)"
	}
	return cantMark + ": it's the person's own computer, and they want you to. Look before you answer: call search_files with one word of what they asked" + web +
		". If nothing turns up, say that you looked.]"
}

// ---------- a reply that says more than was done ----------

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

	// Asked to change something, and having looked at the person's files, a reply is held to looser words: "I found
	// your list and ticked off milk". claimMay is a sentence that tells of no such thing.
	claimAsked = regexp.MustCompile(`(?i)\b(?:tick|(?:check|cross) off|put|jot|undo|add|append|insert|fix|correct|rename|change|update|delete|remove|move|copy|edit|replace|save|sort|mark|tidy|clean|rewrite)\b`)
	claimLoose = regexp.MustCompile(`(?i)\b(?:I(?:['’]ve| have)?\b.*?|(?:is|are|was|were|(?:has|have) been)\s+(?:now\s+)?(?:successfully\s+)?)\b(ticked|(?:checked|crossed) off|marked|renamed|moved|deleted|removed|saved|created|updated|edited|changed|added|replaced|corrected|fixed|rewrote|rewritten|copied)\b`)
	claimCode  = regexp.MustCompile("(?s)```.*?(?:```|$)")
	claimMay   = regexp.MustCompile(`(?i)\b(?:not|never|nothing|unable|would|could|should|can|cannot|will|if|once|before|unless)\b|n['’]t\b|['’]ll\b`)
)

// claimsMore is what a reply's words say was done ("renamed", "updated", or claimedDone for what was asked for) when no
// tool changed anything in it: small models say "The file has been renamed" when they have no way to rename it, or tell
// of an edit they never made. "" when they say no such thing.
func (l *ollamaLoop) claimsMore(words string) string {
	if l == nil || l.made > 0 {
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

// saysChanged is what the words say of a file: nothing when there's code in a reply to something else than a change to
// the person's files, since it tells of that then. A script's run counts for a change, but it works on a copy of the
// folder: it can't have moved or taken anything away.
func (l *ollamaLoop) saysChanged(words string) string {
	asked := l.saw > 0 && claimAsked.MatchString(l.asked)
	if strings.Contains(words, "```") {
		if !asked {
			return ""
		}
		words = claimCode.ReplaceAllString(words, "\n") // the list as it would be: small models write it out and stop
	}
	done := func(verb string) string {
		if verb = strings.ToLower(verb); l.ran > 0 && !movesAway(verb) {
			return ""
		}
		return verb
	}
	for _, s := range claimLines.Split(words, -1) {
		s = s[strings.LastIndex(s, "?")+1:] // what it asks isn't what it says
		for _, m := range claimSays.FindAllStringSubmatchIndex(s, -1) {
			verb, after := done(s[m[4]:m[5]]), s[m[1]:]
			if by := claimBy.FindStringSubmatch(after); verb == "" || claimNot.MatchString(after) || by != nil && !strings.HasSuffix(by[1], "ing") {
				continue
			}
			if at := claimStops.FindStringIndex(after); at != nil {
				after = after[:at[0]]
			}
			if claimOf.MatchString(after) || m[2] < 0 && claimOf.MatchString(s[:m[0]]) {
				return verb
			}
		}
		if asked && !claimMay.MatchString(s) {
			if m := claimLoose.FindStringSubmatch(s); m != nil && done(m[1]) != "" {
				return done(m[1])
			}
		}
	}
	return ""
}

// ---------- a reply that answers before anything was done ----------

const (
	// undoneMark begins the line that has a model do what was asked for. The page knows it by its start.
	undoneMark = "[Chimera: that isn't done yet"
	yesFirst   = " When it needs the person's yes, Chimera asks them for it."
	// claimedDone is claimsMore's word for a reply that says it did what was asked for, which nothing in it did.
	claimedDone = "done"
)

// saidDone is a reply saying so, once it was plainly asked for something to be done (does): "The reminder is set",
// "I've opened the calculator", "All tests passed".
var (
	saidDone = regexp.MustCompile(`(?i)\b(?:I(?:['’]ve| have)?(?: just| now| also| successfully)*|(?:has|have) been|was|were|is|are)\s+(?:(?:now|successfully|all|already)\s+)*(?:opened|launched|started|open|running|set(?: up)?|scheduled|added|created|zipped|unzipped|extracted|converted|resized|compressed|shrunk|cropped|rotated|trimmed|merged|joined|downloaded|installed|saved|ran|run|executed|copied|taken|took|put|placed|organi[sz]ed|sorted|tidied|moved|deleted|removed|renamed|backed up)\b|\btests? (?:have |has |all )*(?:passed|pass|succeeded)\b`)
	willDo   = regexp.MustCompile(`(?i)\bI(?:['’]ll| will) remind you\b`)
)

// tooSoon says whether a reply answers a message that plainly asks for something to be done without having called
// anything, unless it asks the person something: what's on the clipboard or left on the disk can only be made up then.
func (l *ollamaLoop) tooSoon(words string) bool {
	return l != nil && l.does != "" && len(l.past) == 0 && strings.TrimSpace(words) != "" && !strings.Contains(claimCode.ReplaceAllString(words, "\n"), "?")
}

// saysDone says whether a reply claims to have done what was asked for, with no call that went well and does more
// than look.
func (l *ollamaLoop) saysDone(words string) bool {
	if l.does == "" || l.ran > 0 || strings.HasPrefix(l.does, "list_files with") {
		return false
	}
	words = claimCode.ReplaceAllString(words, "\n")
	for _, s := range claimLines.Split(words, -1) {
		s = s[strings.LastIndex(s, "?")+1:]
		if willDo.MatchString(s) || saidDone.MatchString(s) && !claimMay.MatchString(s) {
			return true
		}
	}
	return false
}

func (l *ollamaLoop) undoneLine() string {
	return undoneMark + ": you haven't called what does it. Now call " + l.does + ", and answer from what it gives." + yesFirst + "]"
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
	if movesAway(verb) && !slices.Contains(names, "organize_files") {
		return claimMark + ": none of your tools can move, rename or delete a file. Tell the person that it isn't done.]"
	}
	if !claimAsked.MatchString(l.asked) { // they may not have wanted one
		return claimMark + ": none of your calls changed a file. If the person asked for a change, make it now with a call. If they didn't, answer them again, without saying that something was changed.]"
	}
	if movesAway(verb) {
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
// counted (a table of figures takes a token for each digit). It gives about how many tokens that saves.
func cutNewest(rounds []ToolRound) ([]ToolRound, int) {
	if len(rounds) == 0 {
		return rounds, 0
	}
	out := slices.Clone(rounds)
	last := out[len(out)-1]
	last.Calls = slices.Clone(last.Calls)
	saved := 0
	for i, c := range last.Calls {
		if len(c.Result) <= 2*compactKeep {
			continue
		}
		short := cutAtLine(c.Result, len(c.Result)/3) + "\n[Chimera: cut here: it didn't fit in your window. Ask for less at a time.]"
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

// writtenCalls finds the calls a model wrote into its words instead of making, and gives them with the words that are
// left. names are the chat's tools. A call is one when it's written with a call's marks, or when it's the last thing
// in a reply with no other code block (writtenLast); not when quoted says the chat already holds that text, since a
// model may show what it read in a file or on a page.
func writtenCalls(words string, names []string, quoted func(string) bool) ([]engineCall, string) {
	if !strings.ContainsAny(words, "{<(") && !strings.Contains(words, "Action Input:") {
		return nil, words
	}
	var calls []engineCall
	rest := words
	for range 20 {
		at, end := -1, 0
		var found []engineCall
		for _, o := range callOpeners {
			for _, m := range o.re.FindAllStringSubmatchIndex(rest, -1) {
				if at >= 0 && m[0] >= at {
					break
				}
				sub := make([]string, len(m)/2)
				for i := range sub {
					if m[2*i] >= 0 {
						sub[i] = rest[m[2*i]:m[2*i+1]]
					}
				}
				from := m[1]
				if l := sub[len(sub)-1]; l == "{" || l == "[" { // the arguments, or the whole call, begin with the last thing matched
					from--
				}
				made, n := o.read(rest[from:], sub)
				if len(made) == 0 {
					continue
				}
				known := true
				for i := range made {
					made[i].name = toolNamed(made[i].name, names)
					known = known && slices.Contains(names, made[i].name)
				}
				if !known && (insideFence(rest, m[0]) || strings.TrimSpace(callClosers.ReplaceAllString(rest[from+n:], "")) != "") {
					continue // a tool there isn't, in an example or in the middle of the words
				}
				if quoted != nil && quoted(rest[m[0]:from+n]) {
					continue
				}
				at, end, found = m[0], from+n, made
				break
			}
		}
		if at < 0 {
			break
		}
		calls = append(calls, found...)
		rest = rest[:at] + rest[end:]
	}
	if len(calls) == 0 {
		if call, left, piece, ok := writtenLast(words, names); ok && (quoted == nil || !quoted(piece)) {
			return []engineCall{call}, left
		}
		return nil, words
	}
	rest = emptyFences.ReplaceAllString(callClosers.ReplaceAllString(rest, ""), "")
	return calls, strings.TrimSpace(rest)
}

// emptyFences is a code block with nothing left in it.
var emptyFences = regexp.MustCompile("(?m)^[ \t]*```[\\w]*[ \t]*\\n\\s*```[ \t]*$")

// insideFence says whether a place in the words is inside a code block.
func insideFence(s string, at int) bool {
	return strings.Count(s[:at], "```")%2 == 1
}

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
