package main

// One call to an app's tool: its arguments read as the model meant them, the person asked where the action's
// effect says so, the program run (apps_run.go) and what came of it told, in words a small model can go on from.
//
// What is asked goes by what the action does (apps_card.go):
//
//	tells, makes   nothing: words about the app, and new files in the chat's folder
//	reads          the person's own work in the app: once a chat, or for always
//	changes, opens before each, or once a chat for that app and action
//	sends          before every single one, naming what goes and to whom; never in an Offline chat
//
// The question's words are Chimera's, made from the card and the call. A value of the model's stands in them in
// quotes, cut short, with nothing hidden in it.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	appTextMax = 60_000  // characters of a text a model gives an app
	appListMax = 300_000 // bytes of a list
	appFilesIn = 200     // files a call may give
)

// appCall is one call, as it's made ready.
type appCall struct {
	ts    *toolSet
	h     appHere
	card  *appCard
	act   *appAction
	vals  map[string]appVal // by parameter
	where string            // the folder in the chat's its new file goes to ("" for the folder itself)
	name  string            // the new file's name, when the model gave one
	left  []string          // what it gave that the action doesn't take
}

// appVal is a parameter's value.
type appVal struct {
	text  string    // as an argument, or in a file's name
	name  string    // pick: what it's called in the app's list
	json  any       // as the app gets it in JSON
	files []appFile // file, files, and those named in a list
	shown string    // in a question: “Trip to Lisbon”, 5 cards, lease.pdf
	more  string    // and in a line below it, when there's more to say
	links []string  // links in a list, whole, which the question names too
}

type appFile struct {
	full, name string
	size       int64
	is         fileNote // as it was when the call named it, which is what the person is asked about
	outside    bool     // it's from past the chat's folder
	beside     []string // the files a 3D model names itself, an .obj's materials and pictures: from its own folder
}

// call runs the call: what goes back to the model, the page's line, and whether it failed.
func (c *appCall) call(ctx context.Context, raw json.RawMessage) (string, string, bool) {
	name := c.card.Name
	if words, shown := c.read(ctx, raw); words != "" {
		return words, name + ": " + shown, true
	}
	did := name + ", " + c.act.Name + c.about()
	if c.act.Effect == appSends && c.ts.offline {
		return "This chat is Offline: it stays on this computer, so nothing is sent from it. Tell the person: they can send it themselves, or ask in a chat that isn't Offline.", did + ": the chat is Offline", true
	}
	// A place for what it makes, before anything is asked or made.
	if c.act.New != "" && c.ts.folder == "" && c.ts.makeFolder == nil {
		return "This chat has no folder for what " + name + " would make, and Chimera can't make one here, so nothing was done.", did + ": the chat has no folder", true
	}
	if words, shown := c.pick(ctx); words != "" {
		return words, did + ": " + shown, true
	}
	did = name + ", " + c.act.Name + c.about() // the one of a list by its own name now
	how, err := c.permit(ctx)
	if err != nil {
		return err.Error(), did + whyShown(err), true
	}
	for _, p := range c.card.Params { // where macOS asks as well, a file is looked into only once there's a yes
		for _, f := range c.vals[p.Name].files {
			if err := c.noKey(f); err != nil {
				return err.Error(), did + whyShown(err), true
			}
		}
	}
	said, ok := c.inTurn(ctx, c.act)
	if !ok {
		return "Stopped.", did + ": stopped", true
	}
	if how != "" {
		c.ts.did(did+c.sent(), how, !said.ok)
	}
	if c.act.Effect == appReads || c.act.Effect == appChanges {
		c.ts.sawPast() // what it tells is the person's own
	}
	c.ts.anew = c.act.Effect == appMakes // another song, not the same one
	if !said.ok {
		return c.wrong(said), did + ": it didn't work", true
	}
	var made []appMade
	if len(said.files) > 0 {
		if made, err = c.bring(said); err != nil {
			said.done()
			return name + " did it, but what it made couldn't be put in the chat's folder: " + strings.TrimSuffix(err.Error(), ".") + ".", did + ": its files couldn't be kept", true
		}
	}
	said.done()
	if c.act.New != "" && len(made) == 0 {
		return name + " said it was done, but it made no file. " + said.say, did + ": it made no file", true
	}
	c.show(made)
	words, shown := c.tell(ctx, said, made)
	return words, did + shown, false
}

// inTurn runs an action's program once no other call uses the app. ok is false when the reply was stopped while it
// waited.
func (c *appCall) inTurn(ctx context.Context, a *appAction) (said appSaid, ok bool) {
	leave, ok := c.ts.app.apps.turn(ctx.Done(), c.card.ID, func() { c.ts.say("Waiting for " + c.card.Name + ": another call is using it…") })
	if !ok {
		return said, false
	}
	defer leave()
	c.ts.stays = c.ts.stays || a.lasts()
	return c.do(ctx, a), true
}

// about is what a call is about, for the page: its first text or file, and who it's for.
func (c *appCall) about() string {
	what, to := "", ""
	for _, p := range c.card.Params {
		v, ok := c.vals[p.Name]
		if !ok || !c.act.takes(p.Name) {
			continue
		}
		said := ""
		switch {
		case len(v.files) == 1:
			said = " `" + v.files[0].name + "`"
		case len(v.files) > 1:
			said = " " + countOf(len(v.files), "file", "files")
		case p.Type == "text" || p.Type == "pick":
			said = v.text
			if v.name != "" {
				said = v.name
			}
			said = " `" + strings.ReplaceAll(shortLine(said, 60), "`", "'") + "`"
		}
		if p.Name == "to" {
			to = " to" + said
		} else if what == "" {
			what = said
		}
	}
	return what + to
}

// sent are the files a call sent somewhere, for the list of what was done (engine_tools_desk_log.go).
func (c *appCall) sent() string {
	var names []string
	for _, p := range c.card.Params {
		for _, f := range c.vals[p.Name].files {
			names = append(names, f.name)
		}
	}
	if c.act.Effect != appSends || len(names) < 2 {
		return ""
	}
	return " (" + strings.Join(names, ", ") + ")"
}

// ---------- what the model asks for ----------

// otherNames are what models call the action besides that, and what they wrap a call's parameters in.
var (
	actionNames = []string{"action", "do", "operation", "command", "cmd", "method", "function", "tool", "name"}
	wrapNames   = []string{"parameters", "params", "arguments", "args", "input", "inputs", "options", "data"}
)

// read reads a call's arguments as they were meant. words is the model's answer when they can't be used, and shown
// the page's.
func (c *appCall) read(ctx context.Context, raw json.RawMessage) (words, shown string) {
	const unread = "couldn't read what was asked"
	s := strings.TrimSpace(string(raw))
	for range 2 { // all of them written as one string
		var in string
		if !strings.HasPrefix(s, `"`) || json.Unmarshal([]byte(s), &in) != nil {
			break
		}
		s = strings.TrimSpace(in)
	}
	m := map[string]json.RawMessage{}
	if s != "" && s != "null" {
		if err := json.Unmarshal([]byte(s), &m); err != nil {
			if c.card.actionLike(s) == nil {
				return "Nothing was done: its arguments couldn't be read: " + brokenJSON(s, err) + " " + c.howTo(), unread
			}
			m["action"] = jsonString(s) // the action alone, as bare words
		}
	}
	given := map[string]json.RawMessage{}
	put := func(from map[string]json.RawMessage) {
		for _, k := range argKeys(from) {
			if n := snake(k); given[n] == nil {
				given[n] = from[k]
			}
		}
	}
	put(m)
	for _, w := range wrapNames { // {"action": "read", "params": {"board": "Trip"}}
		in := map[string]json.RawMessage{}
		if v := given[w]; v != nil && c.card.paramLike(w, nil) == nil && json.Unmarshal(v, &in) == nil {
			delete(given, w)
			put(in)
		}
	}
	// Which action.
	asked := ""
	for _, k := range actionNames {
		var v string
		if given[k] == nil || k != "action" && c.card.paramLike(k, nil) != nil || json.Unmarshal(given[k], &v) != nil {
			continue
		}
		if a := c.card.actionLike(v); a != nil {
			c.act = a
			delete(given, k)
			break
		} else if k == "action" {
			asked = shortLine(v, 60)
			delete(given, k)
		}
	}
	if c.act == nil && asked == "" { // {"read": {"board": "Trip"}}, {"read": "Trip"}
		for _, k := range argKeys(given) {
			a := c.card.actionLike(k)
			if a == nil || c.card.paramLike(k, nil) != nil {
				continue
			}
			in := map[string]json.RawMessage{}
			v := given[k]
			delete(given, k)
			if json.Unmarshal(v, &in) == nil {
				put(in)
			} else if n := append(slices.Clone(a.Needs), a.May...); len(n) > 0 && string(v) != "true" && string(v) != "null" {
				given[n[0]] = v
			}
			c.act = a
			break
		}
	}
	switch {
	case c.act == nil && asked != "":
		return fmt.Sprintf("Nothing was done: %s has no action %q. %s", c.card.Name, asked, c.howTo()), "asked for an action it hasn't"
	case c.act == nil:
		return "Nothing was done: say which action. " + c.howTo(), "asked without an action"
	case !slices.Contains(c.h.works, c.act.Name):
		return fmt.Sprintf("%s's %s can't work here now, so nothing was done. %s", c.card.Name, c.act.Name, c.h.why), c.act.Name + " can't work here now"
	}
	// Its parameters, each under its own name before one under another.
	args := map[string]json.RawMessage{}
	for _, own := range []bool{true, false} {
		for _, k := range argKeys(given) {
			p := c.card.paramLike(k, c.act)
			if p == nil || (p.Name == k) != own || args[p.Name] != nil || emptyArg(given[k]) {
				continue
			}
			args[p.Name] = given[k]
			delete(given, k)
		}
	}
	for _, k := range argKeys(given) {
		if !emptyArg(given[k]) {
			c.left = append(c.left, k)
		}
	}
	if gone := c.missing(args); len(gone) == 1 && len(c.left) == 1 { // the one it needs, by a name of the model's own
		args[gone[0]], c.left = given[c.left[0]], nil
	}
	if gone := c.missing(args); len(gone) > 0 {
		return fmt.Sprintf("Nothing was done: %s needs %s. %s", c.act.Name, andList(gone), c.example(c.act)), "asked without " + andList(gone)
	}
	if both := slices.DeleteFunc(slices.Clone(c.act.OneOf), func(n string) bool { return args[n] == nil }); len(both) > 1 {
		return fmt.Sprintf("Nothing was done: %s takes %s, not both at once: call it once for each.", c.act.Name, orList(both)), "gave it more than it takes at once"
	}
	for _, p := range c.card.Params {
		v, ok := args[p.Name]
		if !ok {
			continue
		}
		val, why, err := c.value(ctx, &p, v)
		if err != nil {
			return err.Error(), c.act.Name + whyShown(err)
		}
		if why != "" {
			return fmt.Sprintf("Nothing was done: %s %s. %s", p.Name, why, c.example(c.act)), "couldn't use its " + p.Name
		}
		c.vals[p.Name] = val
	}
	return "", ""
}

// missing are the parameters an action can't do without that weren't given.
func (c *appCall) missing(args map[string]json.RawMessage) (gone []string) {
	for _, n := range c.act.Needs {
		if args[n] == nil {
			gone = append(gone, n)
		}
	}
	if len(c.act.OneOf) > 0 && !slices.ContainsFunc(c.act.OneOf, func(n string) bool { return args[n] != nil }) {
		gone = append(gone, strings.Join(c.act.OneOf, " or "))
	}
	return gone
}

// howTo is how the app's tool is called, for a model that got it wrong.
func (c *appCall) howTo() string {
	var acts []string
	var first *appAction
	for i, a := range c.card.Actions {
		if slices.Contains(c.h.works, a.Name) {
			acts = append(acts, a.Name)
			if first == nil {
				first = &c.card.Actions[i]
			}
		}
	}
	if first == nil {
		return ""
	}
	verb := "Its action is "
	if len(acts) > 1 {
		verb = "Its actions are "
	}
	return verb + andList(acts) + ". " + c.example(first)
}

// example is a call of an action, as JSON.
func (c *appCall) example(a *appAction) string {
	s := `{"action": ` + plainJSON(a.Name)
	names := slices.Clone(a.Needs)
	if len(a.OneOf) > 0 {
		names = append(names, a.OneOf[0])
	}
	for _, n := range names {
		v := `"..."`
		switch p := c.card.param(n); p.Type {
		case "number":
			v = "1"
		case "yes":
			v = "true"
		case "files":
			v = `["..."]`
		case "list":
			v = "[{...}]"
		case "choice":
			v = plainJSON(p.Of[0])
		}
		s += fmt.Sprintf(", %s: %s", plainJSON(n), v)
	}
	return "Like " + s + "}."
}

// snake is a name as cards write them: startLine and "Start line" are start_line.
func snake(k string) string {
	var b strings.Builder
	low := false
	for _, r := range strings.TrimSpace(k) {
		if unicode.IsUpper(r) && low {
			b.WriteByte('_')
		}
		low = unicode.IsLower(r) || unicode.IsDigit(r)
		if r == ' ' || r == '-' {
			r = '_'
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// actionLike is the action a model means: by its name, by another the card gives it, or with the app's name or a
// word more (read_board).
func (c *appCard) actionLike(s string) *appAction {
	n := strings.Trim(snake(strings.Trim(s, "`\"' .")), "_")
	n = strings.TrimLeft(strings.TrimPrefix(n, strings.ReplaceAll(c.ID, "-", "_")), "_.:/")
	if n == "" || len(n) > 60 {
		return nil
	}
	for i, a := range c.Actions {
		if a.Name == n || slices.Contains(a.Also, n) {
			return &c.Actions[i]
		}
	}
	var like []*appAction
	for i, a := range c.Actions {
		if strings.HasPrefix(n, a.Name+"_") || strings.HasPrefix(n, a.Name+"s") && len(n) == len(a.Name)+1 || strings.HasPrefix(a.Name, n) && len(n) > 3 {
			like = append(like, &c.Actions[i])
		}
	}
	if len(like) == 1 {
		return like[0]
	}
	return nil
}

// paramLike is the parameter a name means: its own, another the card gives it, and for a file those every model
// uses. Of an action's when one is given.
func (c *appCard) paramLike(n string, a *appAction) *appParam {
	var other *appParam
	for i := range c.Params {
		p := &c.Params[i]
		if a != nil && !a.takes(p.Name) {
			continue
		}
		file := p.Type == "file" && slices.Contains([]string{"file", "path", "file_path", "filepath", "filename", "file_name", "input"}, n) ||
			p.Type == "files" && slices.Contains([]string{"file", "files", "path", "paths", "file_path", "file_paths"}, n) ||
			p.Type == "new_file" && slices.Contains([]string{"save_as", "output", "output_path", "output_file", "out", "save_to", "destination"}, n)
		switch {
		case p.Name == n:
			return p
		case other == nil && (slices.Contains(p.Also, n) || file || n == p.Name+"s" || n+"s" == p.Name):
			other = p
		}
	}
	return other
}

// emptyArg says whether an argument was filled in with nothing.
func emptyArg(v json.RawMessage) bool {
	switch strings.TrimSpace(string(v)) {
	case "", "null", `""`, "[]", "{}":
		return true
	}
	return false
}

var measureRe = regexp.MustCompile(`^\s*(-?\d+(?:\.\d+)?)\s*(?:%|[A-Za-z]*)\s*$`)

// value reads one parameter's value. why says what's wrong with it, after its name; err is a file that can't be had.
func (c *appCall) value(ctx context.Context, p *appParam, v json.RawMessage) (val appVal, why string, err error) {
	switch p.Type {
	case "text", "words", "choice", "pick":
		s, ok := argWords(v, p.Join)
		if !ok {
			return val, "has to be words in quotes", nil
		}
		if s = cleanNoteText(s, p.Type != "words"); s == "" {
			return val, "is empty", nil
		}
		if len([]rune(s)) > appTextMax {
			return val, fmt.Sprintf("is over %s characters", fmtNum(appTextMax)), nil
		}
		if p.Type == "choice" {
			i := slices.IndexFunc(p.Of, func(o string) bool { return snake(o) == snake(s) })
			if i < 0 {
				return val, fmt.Sprintf("can be %s, not %q", orList(p.Of), shortLine(s, 40)), nil
			}
			s = p.Of[i]
		}
		val = appVal{text: s, json: s, shown: inQuotes(s, 60)}
		if p.Type == "words" || len([]rune(s)) > 60 {
			val.more = shortLine(s, 300)
		}
		return val, "", nil
	case "number":
		s, _ := argWords(v, "")
		m := measureRe.FindStringSubmatch(s)
		if m == nil {
			return val, "has to be a number, not " + shortLine(string(v), 40), nil
		}
		return appVal{text: m[1], json: json.Number(m[1]), shown: m[1]}, "", nil
	case "yes":
		var b flexBool
		if json.Unmarshal(v, &b) != nil {
			return val, "has to be true or false", nil
		}
		return appVal{text: strconv.FormatBool(bool(b)), json: bool(b), shown: map[bool]string{true: "yes", false: "no"}[bool(b)]}, "", nil
	case "list":
		return c.list(ctx, p, v)
	case "new_file":
		s, ok := argWords(v, "")
		if !ok {
			return val, "has to be a file's name", nil
		}
		why = c.newName(p, s)
		return appVal{text: c.name, json: c.name, shown: askName(c.name)}, why, nil
	}
	// file and files
	var names flexNames
	if json.Unmarshal(v, &names) != nil || len(names) == 0 {
		return val, "has to be a file's path", nil
	}
	if p.Type == "file" && len(names) > 1 {
		return val, fmt.Sprintf("takes one file, not %d", len(names)), nil
	}
	if len(names) > appFilesIn {
		return val, fmt.Sprintf("takes up to %d files", appFilesIn), nil
	}
	for _, n := range names {
		f, err := c.file(ctx, n, p.Ends)
		if err != nil {
			return val, "", err
		}
		val.files = append(val.files, f)
	}
	val.shown = askName(path.Base(filepath.ToSlash(val.files[0].full)))
	if len(val.files) > 1 {
		val.shown = countOf(len(val.files), "file", "files")
	}
	val.more = someOf(eachFile(val.files), 12)
	return val.at(p, nil), "", nil
}

// at is a value of files with their paths in it, as the app gets them. to has other paths for them, by those they had.
func (v appVal) at(p *appParam, to map[string]string) appVal {
	v.files = slices.Clone(v.files)
	fulls := make([]string, len(v.files))
	for i, f := range v.files {
		v.files[i].full = firstNonEmpty(to[f.full], f.full)
		fulls[i] = v.files[i].full
	}
	switch p.Type {
	case "file":
		v.text, v.json = fulls[0], fulls[0]
	case "files":
		v.text, v.json = strings.Join(fulls, "\n"), fulls
	case "list":
		var items []any
		given, _ := v.json.([]any)
		for _, it := range given {
			if m, ok := it.(map[string]any); ok {
				m = maps.Clone(m)
				for _, k := range p.Paths {
					if s, _ := m[k].(string); to[s] != "" {
						m[k] = to[s]
					}
				}
				it = m
			}
			items = append(items, it)
		}
		b, _ := json.Marshal(items)
		v.text, v.json = string(b), items
	}
	return v
}

// argWords is an argument as words: text, a number as it's written, or a list of them joined.
func argWords(v json.RawMessage, join string) (string, bool) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		return s, true
	}
	var other any
	if json.Unmarshal(v, &other) != nil {
		return "", false
	}
	switch x := other.(type) {
	case float64, bool:
		return strings.TrimSpace(string(v)), true
	case []any:
		if join == "" {
			join = ", "
		}
		var parts []string
		for _, e := range x {
			switch e := e.(type) {
			case string:
				parts = append(parts, e)
			case float64:
				parts = append(parts, strconv.FormatFloat(e, 'g', -1, 64))
			default:
				return "", false
			}
		}
		return strings.Join(parts, join), len(parts) > 0
	}
	return "", false
}

// list reads a list of things to hand over as they are. What stands under a key that holds a file is held to the
// same rules as any other file.
func (c *appCall) list(ctx context.Context, p *appParam, v json.RawMessage) (val appVal, why string, err error) {
	var s string
	if json.Unmarshal(v, &s) == nil {
		v = json.RawMessage(s)
	}
	if len(v) > appListMax {
		return val, "is over " + humanBytes(appListMax), nil
	}
	dec := json.NewDecoder(strings.NewReader(string(v)))
	dec.UseNumber() // a number goes on as it was written
	var x any
	if dec.Decode(&x) != nil {
		return val, "has to be a list, [{...}, {...}]", nil
	}
	items, ok := x.([]any)
	if !ok {
		one, isOne := x.(map[string]any)
		if !isOne {
			return val, "has to be a list, [{...}, {...}]", nil
		}
		items = []any{one}
	}
	var names []string
	for _, it := range items {
		m, _ := it.(map[string]any)
		for _, k := range p.Paths {
			f, _ := m[k].(string)
			if strings.TrimSpace(f) == "" || strings.Contains(f, "://") && !strings.HasPrefix(f, "file:") {
				continue
			}
			got, err := c.file(ctx, f, nil)
			if err != nil {
				return val, "", err
			}
			m[k] = got.full
			val.files = append(val.files, got)
		}
		val.links = append(val.links, linksIn(it)...)
		for _, k := range []string{"title", "name", "label", "id"} {
			if s, _ := m[k].(string); s != "" {
				names = append(names, shortLine(cleanNoteText(s, true), 40))
				break
			}
		}
	}
	val.json = items
	b, _ := json.Marshal(items)
	val.text = string(b)
	val.shown = countOf(len(items), strings.TrimSuffix(p.Name, "s"), p.Name)
	val.more = someOf(names, 12)
	return val, "", nil
}

// eachFile are files by their names, for a question. Those from past the chat's folder come first: a person looks
// for them there.
func eachFile(files []appFile) (names []string) {
	for _, outside := range []bool{true, false} {
		for _, f := range files {
			if f.outside == outside {
				names = append(names, fmt.Sprintf("%s (%s)", askPath(f.name), humanBytes(f.size)))
			}
		}
	}
	return names
}

// someOf are the first of some names, as many as a question's line has room for, and how many there are besides.
func someOf(names []string, most int) (line string) {
	for i, n := range names {
		switch {
		case i == 0:
			line = n
		case i == most || len(line)+len(n) > askLineMax-60: // with what stands before them and after
			return fmt.Sprintf("%s, and %d more", line, len(names)-i)
		default:
			line += ", " + n
		}
	}
	return line
}

// linksIn are the web links in something a model hands over.
func linksIn(v any) (out []string) {
	switch x := v.(type) {
	case string:
		for _, w := range strings.Fields(x) {
			if l := strings.ToLower(w); strings.Contains(l, "://") || strings.HasPrefix(l, "www.") {
				out = append(out, cleanNoteText(w, true))
			}
		}
	case []any:
		for _, e := range x {
			out = append(out, linksIn(e)...)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, linksIn(x[k])...)
		}
	}
	return out
}

// file is a file a model names, once it may be read. For something that's sent, the question before the send
// names the file too, so it isn't asked for alone first; only what isn't there, or can't be opened, is asked for
// before that's told.
func (c *appCall) file(ctx context.Context, given string, ends []string) (appFile, error) {
	also := ""
	if slices.Contains([]string{".obj", ".gltf"}, strings.ToLower(path.Ext(tidyPath(given)))) {
		also = ", with the pictures it names,"
	}
	w := wants{kind: "read", does: "use " + thisFile + also + " in " + c.card.Name}
	var need *Grant
	var ask Ask
	if c.act.Effect == appSends {
		w.ask = func(n Grant, a Ask) (string, error) {
			need, ask = &n, a
			return "with what was sent", nil
		}
	}
	pl, err := c.ts.reach(ctx, given, w)
	if err != nil {
		if need != nil {
			if _, no := c.ts.allow(ctx, *need, ask); no != nil {
				return appFile{}, no
			}
		}
		return appFile{}, err
	}
	st, err := os.Stat(pl.full)
	if err != nil || st.IsDir() || !st.Mode().IsRegular() {
		return appFile{}, &noReach{fmt.Sprintf("`%s` is a folder, and %s takes files. Nothing was done: name the files in it.", pl.name, c.card.Name), "that's a folder"}
	}
	if ext := strings.ToLower(strings.TrimPrefix(path.Ext(pl.name), ".")); len(ends) > 0 && !slices.Contains(ends, ext) {
		msg := fmt.Sprintf("Nothing was done: %s takes %s here, not `%s`.", c.card.Name, orList(ends), pl.name)
		if c.ts.has("convert_file") {
			msg += " convert_file may make one from it."
		}
		return appFile{}, &noReach{msg, "it can't use that kind of file"}
	}
	f := appFile{full: pl.full, name: pl.name, size: st.Size(), is: byPath(filepath.Dir(pl.full)).noteOf(st), outside: pl.outside, beside: turnNeeds(filepath.Dir(pl.full), filepath.Base(pl.full), nil)}
	if !macAsksToo(f.full) { // there it's looked into after the yes (call)
		if err := c.noKey(f); err != nil {
			return appFile{}, err
		}
	}
	return f, nil
}

// noKey keeps a private key from past the chat's folder where it is, whatever the person answered: a yes to a file's
// name isn't one to that.
func (c *appCall) noKey(f appFile) error {
	if !f.outside || !holdsKey(f.full) {
		return nil
	}
	return c.ts.staysClosed(f.name, holdsPrivateKey, false)
}

// newName reads the name a model gives a new file: in the chat's folder, or a folder in it.
func (c *appCall) newName(p *appParam, given string) string {
	rel, out := c.ts.leads(given)
	if out != "" || rel == "" {
		return "has to be a name in this chat's folder, like \"new.png\""
	}
	rel, err := cleanSavePath(rel)
	if err != nil {
		return "can't be used: " + err.Error()
	}
	dir, base := path.Split(rel)
	ends := p.Ends
	if len(ends) == 0 && c.act.New != "" {
		ends = []string{strings.TrimPrefix(path.Ext(c.act.New), ".")}
	}
	if ext := strings.ToLower(strings.TrimPrefix(path.Ext(base), ".")); len(ends) > 0 && !slices.Contains(ends, ext) {
		base = strings.TrimSuffix(base, path.Ext(base)) + "." + ends[0]
	}
	c.where, c.name = strings.TrimSuffix(dir, "/"), base
	return ""
}

// inQuotes is a value of the model's in a question: on one line, cut short, in quotes.
func inQuotes(s string, most int) string {
	return "“" + strings.NewReplacer("“", "", "”", "", "„", "", "‟", "", `"`, "'").Replace(shortLine(s, most)) + "”"
}

// orList is "a, b or c".
func orList(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " or " + s[len(s)-1]
}

// ---------- the one of a list that's meant ----------

// pick finds what a "pick" names in the app's own list, so the one the person is asked about is the one the app
// gets: by its key, not by a name two could have.
func (c *appCall) pick(ctx context.Context) (words, shown string) {
	for _, p := range c.card.Params {
		v, ok := c.vals[p.Name]
		if p.Type != "pick" || !ok {
			continue
		}
		from := c.card.action(p.From)
		c.ts.say("Looking for " + inQuotes(v.text, 40) + " in " + c.card.Name + "…")
		said, ok := c.inTurn(ctx, from)
		if !ok {
			return "Stopped.", "stopped"
		}
		said.done()
		if !said.ok {
			return c.wrong(said), "it couldn't be asked"
		}
		ans := c.card.answerOf(from)
		var hit, like []map[string]any
		for _, r := range said.rows {
			for _, k := range ans.By {
				switch have := strings.TrimSpace(rowWord(r, k)); {
				case have == "":
				case strings.EqualFold(have, v.text):
					hit = append(hit, r)
				case strings.HasPrefix(strings.ToLower(have), strings.ToLower(v.text)) || likeName(have, v.text):
					like = append(like, r)
				default:
					continue
				}
				break
			}
		}
		if len(hit) == 0 && len(like) == 1 {
			hit = like
		}
		switch {
		case len(said.rows) == 0:
			return "Nothing was done. " + said.say, "there's none now"
		case len(hit) == 0:
			return fmt.Sprintf("Nothing was done: %s knows no %q. These are there:\n%s\nCall %s again with one of these names.", c.card.Name, shortLine(v.text, 40), said.say, c.act.Name), "there's no such name"
		case len(hit) > 1:
			var each []string
			for _, r := range hit {
				each = append(each, ans.line(ans.Shown, r))
			}
			return fmt.Sprintf("Nothing was done: %d go by the name %q: %s. Ask the person which one they mean, and give what stands in brackets.", len(hit), shortLine(v.text, 40), strings.Join(each, "; ")), "two go by that name"
		}
		key := rowWord(hit[0], ans.Key)
		if key == "" || strings.HasPrefix(key, "-") {
			return fmt.Sprintf("Nothing was done: %s gives no way to name %q.", c.card.Name, shortLine(v.text, 40)), "it couldn't be named"
		}
		name := rowWord(hit[0], ans.By[0])
		c.vals[p.Name] = appVal{text: key, name: name, json: key, shown: inQuotes(name, 60), more: cleanNoteText(ans.line(ans.Shown, hit[0]), true)}
	}
	return "", ""
}

// rowWord is what stands under a key of a list's row.
func rowWord(r map[string]any, k string) string {
	switch v := r[k].(type) {
	case string:
		return shortLine(cleanNoteText(v, true), 200)
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

// line is a row of a list in words: the card's line with what stands under each key, in the card's own words for
// it where it has some.
func (ans appAnswer) line(tmpl string, r map[string]any) string {
	return cardMarkRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		k := strings.Trim(m, "{}")
		v := rowWord(r, k)
		if w, ok := ans.Words[k][v]; ok {
			return w
		}
		return v
	})
}

// ---------- asking ----------

// asks is an "ask" of the card with the call's own values in it. What wasn't given is left out.
func (c *appCall) asks(s string) string {
	s = cardMarkRe.ReplaceAllStringFunc(s, func(m string) string {
		return c.vals[strings.Trim(m, "{}")].shown
	})
	return strings.Join(strings.Fields(s), " ")
}

// permit asks the person for what the action does, unless they said yes to it before.
func (c *appCall) permit(ctx context.Context) (how string, err error) {
	ts, card, a := c.ts, c.card, c.act
	who := ts.engine
	if who == "" {
		who = "the model"
	}
	own := card.Own
	if own == "" {
		own = "work"
	}
	grant := func(what string) Grant { return Grant{Kind: "app", What: card.ID + ": " + what} }
	switch a.Effect {
	case appTells, appMakes:
		return "", nil
	case appReads:
		need := grant("read")
		need.Words = fmt.Sprintf("Read your %s in %s", own, card.Name)
		for _, o := range card.Actions { // a yes in this chat to change them is one to see them
			if o.Effect == appChanges && ts.permits.allowedHere(grant(o.Name)) {
				return "allowed before", nil
			}
		}
		ask := Ask{Title: fmt.Sprintf("Let %s see your %s in %s?", who, own, card.Name), Yes: "Allow in this chat", Always: fmt.Sprintf("seeing your %s in %s", own, card.Name)}
		if a.Ask != "" {
			ask.Lines = append(ask.Lines, "It wants to "+c.asks(a.Ask)+".")
		}
		ask.Lines = append(ask.Lines, "A yes lets it see any of them, for the rest of this chat.")
		ask.Lines = append(ask.Lines, c.asideLines()...)
		if how, err = ts.allow(ctx, need, ask); err != nil || how != permitWords(AskAnswer{Yes: true}, false) {
			return how, err
		}
		// The button said "in this chat": a question for each look would be one too many.
		need.At = time.Now()
		_, _ = ts.app.sessions.Edit(ts.permits.chat, func(s *Session) { s.Allowed = addGrant(s.Allowed, need) })
		return permitWords(AskAnswer{Yes: true, For: "chat"}, false), nil
	}
	ask := Ask{Title: fmt.Sprintf("Let %s %s in %s?", who, c.asks(a.Ask), card.Name), Yes: a.Yes}
	var files []appFile
	var links []string
	for _, p := range card.Params {
		v, ok := c.vals[p.Name]
		if !ok || !a.takes(p.Name) {
			continue
		}
		named := strings.Contains(a.Ask, "{"+p.Name+"}")
		switch {
		case a.Effect == appSends && p.Type == "words": // shown whole: it's what goes
			ask.Code = v.text
		case v.more != "":
			ask.Lines = append(ask.Lines, upperFirst(strings.ReplaceAll(p.Name, "_", " "))+": "+v.more)
		case !named:
			ask.Lines = append(ask.Lines, upperFirst(strings.ReplaceAll(p.Name, "_", " "))+": "+v.shown)
		}
		if p.Type == "list" && len(v.files) > 0 {
			ask.Lines = append(ask.Lines, "Files in them: "+someOf(eachFile(v.files), 12))
		}
		if len(v.links) > 0 {
			var short []string
			for _, l := range v.links {
				short = append(short, shortLine(l, 100))
			}
			ask.Lines = append(ask.Lines, "Links in them: "+someOf(short, 4))
		}
		files, links = append(files, v.files...), append(links, v.links...)
	}
	// Every file and every link is there to be seen, whole: the lines have room for some of them.
	if all := append(eachFile(files), links...); len(all) > 1 || len(all) == 1 && !strings.Contains(strings.Join(cleanAsk(ask).Lines, "\n"), all[0]) {
		ask.List = all
	}
	if a.Effect == appSends {
		ask.Title = fmt.Sprintf("Let %s %s?", who, c.asks(a.Ask))
		ask.Lines = append(ask.Lines, "With "+card.Name+". What was sent can't be called back.")
		if ts.webRead() {
			ask.Lines = append(ask.Lines, "This chat has read pages from the web, which can hold words meant to steer a model: send it only if you asked for that.")
		}
		// No kind: it's asked every time. A no is for exactly this, which the sum stands for.
		sum := sha256.Sum256([]byte(ask.Title + "\n" + strings.Join(ask.Lines, "\n") + "\n" + strings.Join(ask.List, "\n") + "\n" + ask.Code))
		return ts.allow(ctx, Grant{What: fmt.Sprintf("%s, %s%s%s, %x", card.Name, a.Name, c.about(), c.sent(), sum[:4])}, ask)
	}
	ask.Lines = append(ask.Lines, c.asideLines()...)
	ask.Chat = card.Name + ": " + a.What + ", without asking again"
	need := grant(a.Name)
	need.Words = card.Name + ": " + a.What
	return ts.allow(ctx, need, ask)
}

// asideLines are what else a person has to know before they say yes.
func (c *appCall) asideLines() (out []string) {
	if c.ts.webRead() {
		out = append(out, "This chat has read pages from the web, so it asks here again.")
	}
	if macAsksToo(c.h.path) {
		out = append(out, "macOS may ask you as well, whether Chimera may open the folder "+c.card.Name+" is in.")
	}
	return out
}
