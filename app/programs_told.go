package main

// What a program's tool gave, as the model of a chat that works in the program can use it (programs_chat.go). A server
// answers for whoever programs with it: Blender's wraps a result in two layers of JSON, writes 0.7 as 0.699999988079071 and
// gives a script's error with the add-on's own lines in front of it. A small model reads that badly, and it fills its window.
// So what came back is unwrapped and written small, a script's error is the line that went wrong with its words, and what's
// too long loses its middle.

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// cutMiddle is s without its middle when it's longer than most characters, with a line there that says so: how something
// begins and how it ends tell the most. ask is how to have the rest ("": there's no way).
func cutMiddle(s string, most int, ask string) string {
	if len(s) <= most {
		return s
	}
	head, tail := s[:most*2/3], s[len(s)-most/3:]
	for _, end := range []string{"\n", " ", ","} { // at the end of a line, or of a word where the lines are long
		if i := strings.LastIndex(head, end); i > len(head)*3/4 {
			head = head[:i+len(end)]
			break
		}
	}
	for _, end := range []string{"\n", " ", ","} {
		if i := strings.Index(tail, end); i >= 0 && i < len(tail)/4 {
			tail = tail[i+len(end):]
			break
		}
	}
	head, tail = strings.ToValidUTF8(head, ""), strings.ToValidUTF8(tail, "")
	if ask != "" {
		ask = " " + ask
	}
	return strings.TrimRight(head, "\n") + "\n[Chimera: " + fmtNum(len(s)-len(head)-len(tail)) + " characters are left out here, since it was too long." + ask + "]\n" + strings.TrimLeft(tail, "\n")
}

// ---------- an answer ----------

// programAnswer is what a program's server said, unwrapped.
type programAnswer struct {
	gave    string // what the tool gave ("": nothing)
	printed string // what a script printed
	wrong   string // why it went wrong, in the server's words
}

// serverSaysTool is how a server of Blender's kind begins an error of one of its tools.
var serverSaysTool = regexp.MustCompile(`^Error executing tool [\w.-]+: `)

// readProgramAnswer reads such an answer. mute is what goes without saying in it (programWords.Mute).
func readProgramAnswer(words string, failed bool, mute map[string]string) (a programAnswer) {
	words = strings.TrimSpace(words)
	var in struct {
		Status  string          `json:"status"`
		Message string          `json:"message"`
		Result  json.RawMessage `json:"result"`
		Stdout  string          `json:"stdout"`
		Stderr  string          `json:"stderr"`
	}
	wrapped := json.Unmarshal([]byte(words), &in) == nil && in.Status != ""
	inner := json.RawMessage(words)
	if wrapped {
		inner = in.Result
		a.printed = strings.TrimSpace(in.Stdout)
		if e := strings.TrimSpace(in.Stderr); e != "" {
			a.printed = strings.TrimSpace(a.printed + "\n" + e)
		}
	}
	thing, ok := readSaid(inner)
	if ok && thing.kind == '{' { // its own word on how it went
		status, message := thing.take("status"), thing.take("message")
		if status == "error" && in.Message == "" {
			in.Message = message
		} else if message != "" {
			thing.keys, thing.of = append(thing.keys, "message"), append(thing.of, saidThing{word: message, text: true})
		}
		if status != "" && status != "ok" && status != "error" {
			thing.keys, thing.of = slices.Insert(thing.keys, 0, "status"), slices.Insert(thing.of, 0, saidThing{word: status, text: true})
		}
	}
	if failed {
		a.wrong = strings.TrimSpace(firstNonEmpty(in.Message, serverSaysTool.ReplaceAllString(words, "")))
		return a
	}
	if a.gave = thing.without(mute).words(); !ok && !wrapped {
		a.gave = words
	}
	return a
}

// ---------- a value in few words ----------

// saidThing is a value of an answer, the parts of an object in the order they came.
type saidThing struct {
	kind byte        // '{', '[', 0 for a word and '-' for nothing at all (null)
	keys []string    // an object's
	of   []saidThing // its values, or a list's
	word string
	text bool // it's words, not a number or a yes
}

func readSaid(raw json.RawMessage) (saidThing, bool) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.UseNumber()
	t, err := nextThing(d)
	if err == nil {
		_, err = d.Token()
	}
	return t, errors.Is(err, io.EOF) // else it's words that begin like a value: "3 objects"
}

func nextThing(d *json.Decoder) (t saidThing, err error) {
	tok, err := d.Token()
	if err != nil {
		return t, err
	}
	switch v := tok.(type) {
	case json.Delim:
		t.kind = byte(v)
		for d.More() {
			if v == '{' {
				k, err := d.Token()
				if err != nil {
					return t, err
				}
				t.keys = append(t.keys, k.(string))
			}
			x, err := nextThing(d)
			if err != nil {
				return t, err
			}
			t.of = append(t.of, x)
		}
		_, err = d.Token() // its end
	case json.Number:
		t.word = fewDigits(string(v))
	case string:
		t.word, t.text = v, true
	case bool:
		t.word = strconv.FormatBool(v)
	default:
		t.kind = '-'
	}
	return t, err
}

// fewDigits is a number with the digits that mean something: a program that counts in fewer writes 0.7 as 0.699999988079071.
func fewDigits(s string) string {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !strings.ContainsAny(s, ".eE") {
		return s
	}
	if a := math.Abs(f); a != 0 && a < 0.0001 || a >= 1e7 {
		return strconv.FormatFloat(f, 'g', 4, 64)
	}
	return strconv.FormatFloat(math.Round(f*1e4)/1e4+0, 'f', -1, 64) // (+0: there's no minus nothing)
}

// take takes one of an object's words out of it.
func (t *saidThing) take(key string) string {
	i := slices.Index(t.keys, key)
	if i < 0 || t.of[i].kind != 0 && t.of[i].kind != '-' {
		return ""
	}
	word := t.of[i].word
	t.keys, t.of = slices.Delete(slices.Clone(t.keys), i, i+1), slices.Delete(slices.Clone(t.of), i, i+1)
	return word
}

// without is it with no word of what goes without saying: a scene lists for each of its objects that it's visible, and not
// selected.
func (t saidThing) without(mute map[string]string) saidThing {
	if len(mute) == 0 || t.kind != '{' && t.kind != '[' {
		return t
	}
	out := saidThing{kind: t.kind}
	for i, x := range t.of {
		if t.kind == '{' {
			if v, ok := mute[t.keys[i]]; ok && (v == "*" || x.line() == v) {
				continue
			}
			out.keys = append(out.keys, t.keys[i])
		}
		out.of = append(out.of, x.without(mute))
	}
	return out
}

// words writes it down: what has only words and numbers in it on one line, the rest a line for each of its parts, and
// nothing of what's null.
func (t saidThing) words() string {
	var b strings.Builder
	t.write(&b, "")
	return strings.TrimSpace(b.String())
}

// plain says whether it goes on one line: a word, or a list or an object with nothing but those in it.
func (t saidThing) plain(deep int) bool {
	if t.kind == 0 || t.kind == '-' {
		return !strings.Contains(t.word, "\n")
	}
	return deep > 0 && !slices.ContainsFunc(t.of, func(x saidThing) bool { return !x.plain(deep - 1) })
}

func (t saidThing) line() string {
	switch t.kind {
	case 0:
		if t.text && (t.word == "" || strings.ContainsAny(t.word, ",[]") || strings.Contains(t.word, ": ")) {
			return strconv.Quote(t.word)
		}
		return t.word
	case '-':
		return "none"
	}
	var parts []string
	for i, x := range t.of {
		switch {
		case t.kind == '[':
			parts = append(parts, x.line())
		case x.kind != '-':
			parts = append(parts, t.keys[i]+": "+x.line())
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	if t.kind == '[' {
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return strings.Join(parts, ", ")
}

func (t saidThing) write(b *strings.Builder, in string) {
	switch {
	case t.kind == 0:
		b.WriteString(in + strings.ReplaceAll(strings.TrimSpace(t.word), "\n", "\n"+in) + "\n")
	case t.kind == '-':
	case t.kind == '[':
		for _, x := range t.of {
			if x.plain(2) {
				b.WriteString(in + "- " + x.line() + "\n")
				continue
			}
			var one strings.Builder
			x.write(&one, in+"  ")
			b.WriteString(in + "- " + strings.TrimPrefix(one.String(), in+"  "))
		}
	default:
		for i, x := range t.of {
			switch {
			case x.kind == '-':
			case x.kind == '{' && len(x.of) > 0 && x.plain(1):
				b.WriteString(in + t.keys[i] + ": {" + x.line() + "}\n")
			case x.plain(1) || x.kind != 0 && len(x.of) == 0:
				b.WriteString(in + t.keys[i] + ": " + x.line() + "\n")
			default:
				b.WriteString(in + t.keys[i] + ":\n")
				x.write(b, in+"  ")
			}
		}
	}
}

// ---------- a script that went wrong ----------

// ownScript is how Python names a script that came without a file: the one that was sent.
const ownScript = "<string>"

const noDictBack = "The `result` variable must be a dict"

var (
	wrongName   = regexp.MustCompile(`unrecognized|has no attribute|could not be found`)
	wrongSocket = regexp.MustCompile(`(\w+(?:\.\w+|\[[^\[\]]*\]|\([^()]*\))*\.(?:inputs|outputs))\[`)
	onlyImports = regexp.MustCompile(`^(?:import|from)\s`)
)

// scriptHalfDone begins what's said of a script that had done something when it went wrong.
const scriptHalfDone = "What stands before that was done"

// scriptWrong is a script's error as whoever wrote the script can use it: the line that went wrong, by its number and its
// words, and what was done by then. short is that for the page's line. look is the tool that finds a name in the program's
// documentation ("": the chat has none).
func scriptWrong(code, message, look string) (told, short string) {
	e, ok := lastPyError(message)
	var own []pyFrame // the places in the script itself, from the outside in
	for _, f := range e.Frames {
		if f.File == ownScript && f.Line > 0 {
			own = append(own, f)
		}
	}
	if !ok || len(own) == 0 {
		if strings.HasPrefix(message, noDictBack) {
			return cutMiddle(message, 600, "") + "\nThe script itself ran to its end, so what it made is there: don't run it again for this.", "what it gave back couldn't be used"
		}
		return "It went wrong: " + cutMiddle(message, 1200, ""), "it went wrong"
	}
	lines := strings.Split(strings.ReplaceAll(code, "\r\n", "\n"), "\n")
	first, at := own[0], own[len(own)-1]
	var b strings.Builder
	b.WriteString("It went wrong at line " + strconv.Itoa(at.Line))
	if len(own) > 1 {
		if at.Func != "" && at.Func != "<module>" {
			b.WriteString(" (in " + at.Func + ", called at line " + strconv.Itoa(own[len(own)-2].Line) + ")")
		} else {
			b.WriteString(" (called at line " + strconv.Itoa(own[len(own)-2].Line) + ")")
		}
	}
	words := strings.Join(strings.Fields(statementAt(strings.Join(lines, "\n"), at.Line)), " ")
	if words != "" {
		b.WriteString(": `" + capRunes(words, 300) + "`")
	}
	b.WriteString("\n" + e.Type)
	if e.Msg != "" {
		b.WriteString(": " + capRunes(e.Msg, 700))
	}
	if _, rest, more := strings.Cut(message, e.Type+": "+e.Msg+"\n"); more && e.Msg != "" { // an error that has more lines
		if rest = strings.TrimSpace(rest); rest != "" {
			b.WriteString("\n" + capRunes(rest, 400))
		}
	}
	made := slices.ContainsFunc(lines[:min(max(first.Line-1, 0), len(lines))], func(l string) bool {
		l = strings.TrimSpace(l)
		return l != "" && l[0] != '#' && !onlyImports.MatchString(l)
	})
	switch {
	case slices.Contains([]string{"SyntaxError", "IndentationError", "TabError"}, e.Type) && at.Func == "":
		b.WriteString("\nNone of the script ran. Mend that line and send it again.")
	case made:
		b.WriteString("\n" + scriptHalfDone + ", and it's there now. Mend the line and go on from there: all of the script once more would make those things twice.")
	default:
		b.WriteString("\nNothing was done before it. Mend the line and send the script again.")
	}
	switch m := wrongSocket.FindStringSubmatch(words); { // most of what goes wrong is a name from an older Blender
	case e.Type == "KeyError" && m != nil:
		b.WriteString(" To see the names it has: print([i.name for i in " + m[1] + "])")
	case look != "" && wrongName.MatchString(e.Msg):
		b.WriteString(" " + look + " finds the right name.")
	}
	return b.String(), "it went wrong at line " + strconv.Itoa(at.Line) + " (" + e.Type + ")"
}
