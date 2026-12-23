package main

// The person's other apps as tools (Dec 22 2026, their ask: "ensure the local agents have the ability to cleanly
// tool call on those apps"). An app is described by a card: a JSON file that says what the app is, where it's
// found, what a model may ask of it, and how Chimera runs that. No app needs Go code here. apps/README.md has
// every field, for whoever writes one.
//
// A model gets one tool an app, named by its id, with an action and the parameters of its actions
// (engine_tools_apps.go). This file reads and checks cards; apps.go finds the apps; apps_run.go runs a call.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// cardFormat is the card format this Chimera knows.
const cardFormat = 1

// The most a card may hold: a definition is read again with every request of a chat.
const (
	cardMax        = 64 << 10 // bytes of a card's file
	cardActionsMax = 8
	cardParamsMax  = 12
	cardDefMax     = 1800 // bytes of the definition made from it
)

// appCard is a card as it's read.
type appCard struct {
	Format  int                `json:"format"`
	ID      string             `json:"id"`      // the tool's name
	Name    string             `json:"name"`    // the app's, as people know it
	What    string             `json:"what"`    // what it is, in a few words
	Own     string             `json:"own"`     // what of the person's work it keeps: "boards"
	Find    map[string]appFind `json:"find"`    // by system: mac, linux, windows
	Version string             `json:"version"` // a file its version stands in, when it has no Info.plist
	Program bySystem           `json:"program"` // what Chimera starts
	Node    int                `json:"node"`    // the oldest Node.js {node} may be
	Needs   []appNeed          `json:"needs"`   // what else has to be there
	Home    string             `json:"home"`    // "person": it runs with the person's own home folder; else with one Chimera keeps for it
	Env     map[string]string  `json:"env"`
	Fence   *appFence          `json:"fence"` // what it may reach (nil: whatever the person can)
	Run     []appArg           `json:"run"`   // the program's arguments
	Send    json.RawMessage    `json:"send"`  // what it gets on its standard input
	Answer  *appAnswer         `json:"answer"`
	Seconds int                `json:"seconds"` // how long a call may take
	Params  []appParam         `json:"params"`
	Actions []appAction        `json:"actions"`

	dir   string            // the folder its scripts are in ("" for Chimera's own, which has them in files)
	files map[string][]byte // Chimera's own: the scripts beside it
	known bool              // Chimera carries a card with this id
}

// appFind is where an app is kept on one system.
type appFind struct {
	Bundle []string `json:"bundle"` // a Mac app's bundle ids
	Paths  []string `json:"paths"`  // the places it's usually at, the first that's there
}

// appNeed is something that has to be there for the card, or for some of its actions, to work.
type appNeed struct {
	Path string   `json:"path"`
	For  []string `json:"for"` // the actions that need it (none: all)
	Why  string   `json:"why"` // what's the matter without it, for Settings
}

// appFence is what an app's program may reach while it runs for a model.
type appFence struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
	Net   string   `json:"net"` // "" none, "this computer", "open"
}

// appParam is something an action takes.
type appParam struct {
	Name  string   `json:"name"`
	Type  string   `json:"type"`  // text (the default), words, number, yes, choice, list, file, files, new_file, pick
	What  string   `json:"what"`  // for the model
	Of    []string `json:"of"`    // choice: what it can be
	Also  []string `json:"also"`  // other names models give it
	Ends  []string `json:"ends"`  // file, files, new_file: the endings it may have
	Join  string   `json:"join"`  // text, words: what a list given for it is joined with
	Paths []string `json:"paths"` // list: the keys whose values are files
	From  string   `json:"from"`  // pick: the action whose list it's one of
}

// appAction is one thing a model may ask for.
type appAction struct {
	Name    string          `json:"name"`
	What    string          `json:"what"`   // for the model
	Effect  string          `json:"effect"` // tells, makes, reads, changes, opens or sends
	Needs   []string        `json:"needs"`  // the parameters it can't do without
	OneOf   []string        `json:"one_of"` // one of these, and only one
	May     []string        `json:"may"`    // and those it may have
	Also    []string        `json:"also"`   // other names models give it
	Ask     string          `json:"ask"`    // what it would do, for the question: "add {cards} to the board {board}"
	Yes     string          `json:"yes"`    // the question's button
	New     string          `json:"new"`    // the name of the file it makes: "{board}.png"
	Shows   bool            `json:"shows"`  // it's asked for the picture it makes
	Run     []appArg        `json:"run"`
	Send    json.RawMessage `json:"send"`
	Answer  *appAnswer      `json:"answer"`
	Seconds int             `json:"seconds"`
	Fix     string          `json:"fix"`  // said after what went wrong
	Next    string          `json:"next"` // said after it worked
}

// lasts says whether what it does stays, however its program ends.
func (a *appAction) lasts() bool {
	return slices.Contains([]string{appChanges, appOpens, appSends}, a.Effect)
}

// appAnswer says how what the program prints is read.
type appAnswer struct {
	Kind  string                       `json:"kind"`  // json (the default) or text
	OK    string                       `json:"ok"`    // json: the key that says whether it worked
	Say   string                       `json:"say"`   // the key of its words
	Notes string                       `json:"notes"` // the key of a list of warnings
	Each  string                       `json:"each"`  // it prints a JSON list: the line for each
	Words map[string]map[string]string `json:"words"` // each: a key's values in words
	None  string                       `json:"none"`  // each: what to say of an empty list
	Key   string                       `json:"key"`   // each: what a pick passes on
	By    []string                     `json:"by"`    // each: what a pick may name one by
	Shown string                       `json:"shown"` // each: how the person is shown the one picked
}

// bySystem is one text for every system, or one for each.
type bySystem map[string]string

func (s *bySystem) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*s = bySystem{"": one}
		return nil
	}
	m := map[string]string{}
	if err := json.Unmarshal(b, &m); err != nil {
		return errors.New("has to be text, or text for each of mac, linux and windows")
	}
	*s = m
	return nil
}

func (s bySystem) here() string {
	if v := s[thisSystem()]; v != "" {
		return v
	}
	return s[""]
}

// thisSystem is this computer's system as cards call it.
func thisSystem() string {
	return map[string]string{"darwin": "mac", "linux": "linux", "windows": "windows"}[runtime.GOOS]
}

// appArg is an argument of the program, or some that go only when a parameter was given (or, with "!", wasn't).
type appArg struct {
	Text string
	If   string
	Args []string
}

func (a *appArg) UnmarshalJSON(b []byte) error {
	if json.Unmarshal(b, &a.Text) == nil {
		return nil
	}
	var some struct {
		If   string   `json:"if"`
		Args []string `json:"args"`
	}
	if err := json.Unmarshal(b, &some); err != nil || some.If == "" {
		return errors.New(`an argument is text, or {"if": "a parameter", "args": [...]}`)
	}
	a.If, a.Args = some.If, some.Args
	return nil
}

// What an action does, from the least to the most a person has to know of: it decides what they're asked
// (apps_run.go). An app's own card never says less of an action than Chimera's does (readCard).
const (
	appTells   = "tells"   // says something about the app, or of the files it's given
	appMakes   = "makes"   // new files in the chat's folder
	appReads   = "reads"   // the person's own work in the app
	appChanges = "changes" // that work
	appOpens   = "opens"   // a window
	appSends   = "sends"   // something, to a person or a computer
)

var appEffects = []string{appTells, appMakes, appReads, appChanges, appOpens, appSends}

var (
	cardIDRe   = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,31}$`)
	cardWordRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,23}$`)
	bundleIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]{2,120}$`)
	cardMarkRe = regexp.MustCompile(`\{(!?)([a-z][a-z0-9_]*)\}`)
	cardKinds  = []string{"text", "words", "number", "yes", "choice", "list", "file", "files", "new_file", "pick"}
)

// cardMarks are what a card may name in { } besides its parameters: the app, the folder the card's scripts are
// in, the folder new files go to and the new file's own path there, a folder kept for the app between calls, one
// for this call alone, and the model.
var cardMarks = []string{"app", "card", "out", "new", "keep", "tmp", "model"}

// cardPrograms are what a card may start: something of the app's, or an interpreter Chimera finds.
var cardPrograms = []string{"{app}", "{venv}", "{node}", "{python}"}

// readCard reads a card and says what's wrong with it, in words for whoever wrote it.
func readCard(b []byte) (*appCard, error) {
	if len(b) > cardMax {
		return nil, fmt.Errorf("it's over %s", humanBytes(cardMax))
	}
	var first struct{ Format int }
	if err := json.Unmarshal(b, &first); err != nil {
		return nil, fmt.Errorf("it isn't whole JSON: %v", err)
	}
	if first.Format != cardFormat {
		return nil, fmt.Errorf(`its "format" is %d, and this Chimera knows %d`, first.Format, cardFormat)
	}
	c := &appCard{}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("a field isn't what it should be: %v", err)
	}
	if err := c.check(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *appCard) check() error {
	if !cardIDRe.MatchString(c.ID) {
		return errors.New(`"id" has to be small letters, digits, - or _, like "paint_box"`)
	}
	if toolTaken(c.ID) {
		return fmt.Errorf("%q is the name of one of Chimera's own tools", c.ID)
	}
	c.Name, c.What = cleanNoteText(c.Name, true), cleanNoteText(c.What, true)
	c.Own = cleanNoteText(c.Own, true)
	if c.Name == "" || len([]rune(c.Name)) > 40 {
		return errors.New(`"name" has to be the app's name, up to 40 characters`)
	}
	if c.What == "" || len([]rune(c.What)) > 160 {
		return errors.New(`"what" has to say what the app is, up to 160 characters`)
	}
	if len(c.Find) == 0 {
		return errors.New(`"find" has to say where the app is, for mac, linux or windows`)
	}
	for sys, f := range c.Find {
		if !slices.Contains([]string{"mac", "linux", "windows"}, sys) {
			return fmt.Errorf(`"find" has %q: it takes mac, linux and windows`, sys)
		}
		if len(f.Bundle)+len(f.Paths) == 0 {
			return fmt.Errorf(`"find" for %s names no "paths" and no "bundle"`, sys)
		}
		for _, id := range f.Bundle {
			if !bundleIDRe.MatchString(id) {
				return fmt.Errorf("%q isn't a bundle id", id)
			}
		}
	}
	if len(c.Program) == 0 {
		return errors.New(`"program" has to say what Chimera starts, like "{app}/Contents/Helpers/paintbox"`)
	}
	for _, p := range c.Program {
		if !slices.ContainsFunc(cardPrograms, func(k string) bool { return p == k || k == "{app}" && strings.HasPrefix(p, "{app}/") }) {
			return fmt.Errorf(`"program" is %q: it has to be in {app}, or one of {venv}, {node} and {python}`, p)
		}
	}
	if !slices.Contains([]string{"", "own", "person"}, c.Home) {
		return errors.New(`"home" is "own" or "person"`)
	}
	if c.Fence != nil && !slices.Contains([]string{"", "none", "this computer", "open"}, c.Fence.Net) {
		return errors.New(`a fence's "net" is "none", "this computer" or "open"`)
	}
	if len(c.Params) > cardParamsMax || len(c.Actions) == 0 || len(c.Actions) > cardActionsMax {
		return fmt.Errorf("a card has 1 to %d actions and up to %d parameters", cardActionsMax, cardParamsMax)
	}
	for i := range c.Params {
		if err := c.checkParam(&c.Params[i], c.Params[:i]); err != nil {
			return err
		}
	}
	for i := range c.Actions {
		if err := c.checkAction(&c.Actions[i], c.Actions[:i]); err != nil {
			return err
		}
	}
	for _, p := range c.Params {
		if !slices.ContainsFunc(c.Actions, func(a appAction) bool { return a.takes(p.Name) }) {
			return fmt.Errorf("no action takes the parameter %q", p.Name)
		}
		if p.Type == "pick" {
			if a := c.action(p.From); a == nil || c.answerOf(a).Each == "" || c.answerOf(a).Key == "" || len(a.Needs)+len(a.OneOf) > 0 || a.Effect != appTells {
				return fmt.Errorf(`the parameter %q is picked "from" an action that tells, needs nothing and whose answer has "each" and "key"`, p.Name)
			}
		}
	}
	for _, n := range c.Needs {
		if err := c.marksOK("needs", n.Path, nil, false); err != nil {
			return err
		}
		for _, a := range n.For {
			if c.action(a) == nil {
				return fmt.Errorf(`"needs" is for an action there isn't: %q`, a)
			}
		}
	}
	for k, v := range c.Env {
		if !envNameRe.MatchString(k) {
			return fmt.Errorf("%q can't be the name of a setting in env", k)
		}
		if err := c.marksOK("env", v, nil, false); err != nil {
			return err
		}
	}
	if n := len(c.def(nil)); n > cardDefMax {
		return fmt.Errorf("what a model would read of it is %d bytes, over the %d a card may take: use fewer words", n, cardDefMax)
	}
	return nil
}

func (c *appCard) checkParam(p *appParam, before []appParam) error {
	if !cardWordRe.MatchString(p.Name) || p.Name == "action" || p.Name == "beside" || slices.Contains(cardMarks, p.Name) {
		return fmt.Errorf("a parameter can't be called %q", p.Name)
	}
	if slices.ContainsFunc(before, func(o appParam) bool { return o.Name == p.Name }) {
		return fmt.Errorf("two parameters are called %q", p.Name)
	}
	if p.Type == "" {
		p.Type = "text"
	}
	if !slices.Contains(cardKinds, p.Type) {
		return fmt.Errorf("the parameter %q is a %q: it can be %s", p.Name, p.Type, andList(cardKinds))
	}
	if p.Type == "choice" && len(p.Of) < 2 {
		return fmt.Errorf(`the parameter %q is a choice "of" two things at least`, p.Name)
	}
	p.What = cleanNoteText(p.What, true)
	for i, e := range p.Ends {
		p.Ends[i] = strings.ToLower(strings.TrimPrefix(e, "."))
	}
	return nil
}

func (c *appCard) checkAction(a *appAction, before []appAction) error {
	if !cardWordRe.MatchString(a.Name) {
		return fmt.Errorf("an action can't be called %q: small letters, digits and _", a.Name)
	}
	if slices.ContainsFunc(before, func(o appAction) bool { return o.Name == a.Name }) {
		return fmt.Errorf("two actions are called %q", a.Name)
	}
	a.What, a.Ask, a.Yes = cleanNoteText(a.What, true), cleanNoteText(a.Ask, true), cleanNoteText(a.Yes, true)
	if a.What == "" {
		return fmt.Errorf("the action %q doesn't say what it does", a.Name)
	}
	if !slices.Contains(appEffects, a.Effect) {
		return fmt.Errorf(`the action %q has the "effect" %q: it can be %s`, a.Name, a.Effect, andList(appEffects))
	}
	if a.Ask == "" && !slices.Contains([]string{appTells, appMakes, appReads}, a.Effect) {
		return fmt.Errorf(`the action %q needs an "ask": what it would do, as the person is asked`, a.Name)
	}
	for _, n := range slices.Concat(a.Needs, a.OneOf, a.May) {
		if c.param(n) == nil {
			return fmt.Errorf("the action %q takes a parameter there isn't: %q", a.Name, n)
		}
	}
	for what, s := range map[string]string{"ask": a.Ask, "new": a.New} {
		for _, m := range cardMarkRe.FindAllStringSubmatch(s, -1) {
			if m[1] != "" || !a.takes(m[2]) {
				return fmt.Errorf("the action %q names %s in its %q, which it doesn't take", a.Name, m[0], what)
			}
		}
	}
	if a.New != "" && (strings.ContainsAny(a.New, `/\`) || filepath.Ext(a.New) == "") {
		return fmt.Errorf(`the action %q makes a "new" file: a name with its ending, like "{board}.png"`, a.Name)
	}
	for _, arg := range c.runOf(a) {
		if arg.If != "" && !c.given(strings.TrimPrefix(arg.If, "!"), a, a.Run == nil) {
			return fmt.Errorf("the action %q has an argument if %q, which it doesn't take", a.Name, arg.If)
		}
		for _, s := range append(slices.Clone(arg.Args), arg.Text) {
			if err := c.marksOK("run", s, a, a.Run == nil); err != nil {
				return err
			}
		}
	}
	if send := c.sendOf(a); len(send) > 0 {
		var v any
		if err := json.Unmarshal(send, &v); err != nil {
			return fmt.Errorf("what the action %q sends isn't JSON", a.Name)
		}
		if err := c.checkSend(v, a, len(a.Send) == 0); err != nil {
			return err
		}
	}
	if ans := c.answerOf(a); !slices.Contains([]string{"", "json", "text"}, ans.Kind) {
		return fmt.Errorf(`the action %q has an answer of the kind %q: it can be json or text`, a.Name, ans.Kind)
	}
	return nil
}

// checkSend looks through what an action sends for names there aren't.
func (c *appCard) checkSend(v any, a *appAction, shared bool) error {
	switch x := v.(type) {
	case string:
		return c.marksOK("send", x, a, shared)
	case []any:
		for _, e := range x {
			if err := c.checkSend(e, a, shared); err != nil {
				return err
			}
		}
	case map[string]any:
		for k, e := range x {
			if k == "if" {
				s, _ := e.(string)
				if !c.given(strings.TrimPrefix(s, "!"), a, shared) {
					return fmt.Errorf("the action %q sends something if %q, which it doesn't take", a.Name, s)
				}
				continue
			}
			if err := c.checkSend(e, a, shared); err != nil {
				return err
			}
		}
	}
	return nil
}

// given says whether an action can be given a parameter where the card names it: one it takes, or, in a "run" or
// "send" the card's actions share, one another of them takes (which this one never gets, so it's left out).
func (c *appCard) given(name string, a *appAction, shared bool) bool {
	return a != nil && (a.takes(name) || shared && c.param(name) != nil)
}

// marksOK says whether every {name} in a text is one of the action's parameters or a mark of Chimera's, and that no
// parameter is a part of a path: a name like "../x" would lead out of the folder it's put after.
func (c *appCard) marksOK(where, s string, a *appAction, shared bool) error {
	for _, m := range cardMarkRe.FindAllStringSubmatch(s, -1) {
		if c.given(m[2], a, shared) && m[0] != s && strings.ContainsAny(s, `/\`) && !strings.Contains(s, "://") {
			return fmt.Errorf("the action %q puts %s in a path in its %q: {new} is the path for a new file", a.Name, m[0], where)
		}
		if m[1] == "" && (slices.Contains(cardMarks, m[2]) || c.given(m[2], a, shared)) {
			continue
		}
		if a != nil {
			return fmt.Errorf("%s in %q isn't a parameter of the action %q", m[0], where, a.Name)
		}
		return fmt.Errorf("%s in %q isn't one of {%s}", m[0], where, strings.Join(cardMarks, "}, {"))
	}
	return nil
}

func (c *appCard) param(name string) *appParam {
	for i := range c.Params {
		if c.Params[i].Name == name {
			return &c.Params[i]
		}
	}
	return nil
}

func (c *appCard) action(name string) *appAction {
	for i := range c.Actions {
		if c.Actions[i].Name == name {
			return &c.Actions[i]
		}
	}
	return nil
}

// takes says whether an action takes a parameter.
func (a *appAction) takes(name string) bool {
	return slices.Contains(a.Needs, name) || slices.Contains(a.OneOf, name) || slices.Contains(a.May, name)
}

func (c *appCard) runOf(a *appAction) []appArg {
	if a.Run != nil {
		return a.Run
	}
	return c.Run
}

func (c *appCard) sendOf(a *appAction) json.RawMessage {
	if len(a.Send) > 0 {
		return a.Send
	}
	return c.Send
}

func (c *appCard) answerOf(a *appAction) appAnswer {
	switch {
	case a.Answer != nil:
		return *a.Answer
	case c.Answer != nil:
		return *c.Answer
	}
	return appAnswer{}
}

// noLess keeps an app's own card from saying less of an action than Chimera's card for that app does, and from
// leaving out the fence.
func (c *appCard) noLess(than *appCard) {
	if c.Fence == nil {
		c.Fence = than.Fence
	}
	for i := range c.Actions {
		if o := than.action(c.Actions[i].Name); o != nil && slices.Index(appEffects, c.Actions[i].Effect) < slices.Index(appEffects, o.Effect) {
			c.Actions[i].Effect = o.Effect
			if c.Actions[i].Ask == "" {
				c.Actions[i].Ask = strings.Join(strings.Fields(cardMarkRe.ReplaceAllString(o.Ask, "")), " ")
			}
		}
	}
}

// toolTaken says whether a tool of Chimera's own has this name, in any set.
func toolTaken(id string) bool {
	for _, names := range toolSetNames {
		if slices.Contains(names, id) {
			return true
		}
	}
	return slices.Contains(deskShortNames, id)
}

// def is the tool a model gets from the card, on one line, with the actions that work here (nil: all of them).
// It's read again with every request, so it's as short as it can be: what the app is, a few words an action, and
// a parameter's words only where its name doesn't say it.
func (c *appCard) def(works []string) string {
	var acts []appAction
	for _, a := range c.Actions {
		if works == nil || slices.Contains(works, a.Name) {
			acts = append(acts, a)
		}
	}
	what := c.Name + ": " + strings.TrimSuffix(c.What, ".") + "."
	names := make([]string, len(acts))
	for i, a := range acts {
		names[i] = a.Name
		what += " " + a.Name + ": " + strings.TrimSuffix(a.What, ".") + "."
	}
	var b strings.Builder
	b.WriteString(`{"type":"function","function":{"name":` + plainJSON(c.ID) + `,"description":` + plainJSON(what) + `,"parameters":{"type":"object","properties":{"action":{"type":"string","enum":` + plainJSON(names) + `}`)
	for _, p := range c.Params {
		if !slices.ContainsFunc(acts, func(a appAction) bool { return a.takes(p.Name) }) {
			continue
		}
		b.WriteString("," + plainJSON(p.Name) + ":" + p.schema())
	}
	b.WriteString(`},"required":["action"]}}}`)
	return b.String()
}

func (p *appParam) schema() string {
	kind := `"type":"string"`
	switch p.Type {
	case "number":
		kind = `"type":"number"`
	case "yes":
		kind = `"type":"boolean"`
	case "choice":
		kind += `,"enum":` + plainJSON(p.Of)
	case "files":
		kind = `"type":"array","items":{"type":"string"}`
	case "list":
		kind = `"type":"array","items":{"type":"object"}`
	}
	if p.What != "" {
		kind += `,"description":` + plainJSON(p.What)
	}
	return "{" + kind + "}"
}

// plainJSON is a value as JSON with <, > and & as they are: a model reads it.
func plainJSON(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if enc.Encode(v) != nil {
		return "null"
	}
	return strings.TrimSuffix(b.String(), "\n")
}
