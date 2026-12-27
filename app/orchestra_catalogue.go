package main

// What an orchestrator can call on right now (Dec 26 2026; the user's "an orchestrator that knows chimera well"): the
// computers that take jobs, with their models and speeds, the tools a job's model has, the Heads, this computer's own
// tools and the person's apps. It's written anew for each request from what is there at that moment, so a model never
// has to know any of it by heart, and a plan is checked against the very thing it was written from (orchestra_plan.go).
//
// It goes to JSON and back whole: a run kept with its catalogue can be checked again later, and the test requests in
// orchestrator/ all use one kept catalogue. Nothing of today's chats or long tasks uses any of this yet.

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// orchCatalogue is what there is for one request.
type orchCatalogue struct {
	Here     string       `json:"here"`                // this computer, on which the orchestrator runs and builds
	Lending  []DeviceView `json:"lending"`             // the others that take jobs now, with no more than a plan needs of each
	NotNow   []string     `json:"not_now,omitempty"`   // and those that don't, in words
	JobTools []string     `json:"job_tools,omitempty"` // what a job's model can use (handWords)
	Heads    []orchHead   `json:"heads,omitempty"`
	Tools    []ToolCard   `json:"tools,omitempty"`  // this computer's own, each with its definition
	Assets   []string     `json:"assets,omitempty"` // the kinds make_assets can make now
	Apps     []orchApp    `json:"apps,omitempty"`

	Outside []orchOutside `json:"outside,omitempty"` // tools of other programs (orchestra_outside.go), which addPrograms adds

	pace *JobPaceStore // how jobs went there before (nil: not known)

	asked string // the request, for the files it names: they keep their names (settleNames)
}

// orchHead is a Head and the computers that run it.
type orchHead struct {
	PluginInfo
	On    []string `json:"on"`
	Waits []string `json:"waits,omitempty"` // those of them whose graphics card is with a model now: it comes after that
}

// orchApp is one of the person's apps, with the actions that work here.
type orchApp struct {
	ToolCard
	Name    string      `json:"name"`
	What    string      `json:"what"`
	Actions []appAction `json:"actions"`
	Params  []appParam  `json:"params"`
}

// orchNotPlanned are tools that have no place in a plan: what they do its pieces do, or the plan's own run.
var orchNotPlanned = []string{"start_jobs", "job_results", "ask_computer", "asset_status", "read_skill"}

// orchCatalogueNow is the catalogue at this moment, for a request that may go where scope says.
func (a *App) orchCatalogueNow(scope pluginScope) *orchCatalogue {
	cfg := a.config()
	can := a.deskCan(scope.Offline)
	kit := a.kitWith(can, false, false)
	c := &orchCatalogue{Here: firstNonEmpty(cfg.DeviceName, "this computer"), Lending: []DeviceView{}, pace: a.jobPaceOf()}

	var all []DeviceView
	if !scope.Offline && cfg.Joined() && a.node != nil {
		all = a.node.devices()
		taken := map[string]bool{cfg.DeviceID: true}
		for _, d := range jobLenders(a) {
			if !scope.takes(d, cfg.Owner) {
				continue
			}
			if d = orchComputer(d); len(d.Models) > 0 {
				c.Lending = append(c.Lending, d)
				taken[d.ID] = true
			}
		}
		if scope.Target == "" && !scope.Private { // else others may well be lending, only not for this request
			c.NotNow = netNotNow(all, taken)
		}
	}
	if len(c.Lending) > 0 {
		has := map[string]bool{
			"web_search": can["web_search"], "look_up": can["look_up"], "read_url": can["read_url"],
			"look_at": slices.ContainsFunc(c.Lending, func(d DeviceView) bool {
				return slices.ContainsFunc(d.Models, func(m ModelInfo) bool { return seesFor(d, m) })
			}),
			"check_page": can["check_page"], "run_script": can["run_script"], "read_file": true, "search_files": true,
		}
		for _, h := range handWords {
			if has[h.name] {
				c.JobTools = append(c.JobTools, h.name)
			}
		}
	}

	if !a.elsewhere(scope) && a.tools != nil {
		for _, p := range a.tools.PluginInfos() {
			if _, waits := cardBusy(p); waits || p.Have && a.headRunsHere(p.ID) {
				c.addHead(p, c.Here)
			}
		}
	}
	for _, d := range all {
		for _, p := range headsThere(d, cfg, scope) {
			c.addHead(p, d.Name)
		}
	}
	slices.SortFunc(c.Heads, func(x, y orchHead) int { return strings.Compare(x.ID, y.ID) })

	if kit.has("make_assets") {
		picture, mesh, character, _ := assetAbilities(a.assetMakers(scope))
		if _, why := a.turntableBlender(); why != "" {
			mesh = false
		}
		c.Assets = orchAssetKinds(picture, mesh, character)
	}
	for _, l := range strings.Split(string(kit.defs()), "\n") {
		l = strings.TrimSuffix(l, ",")
		name := toolOfDef(l)
		if _, app := kit.card(name); name == "" || app || slices.Contains(orchNotPlanned, name) || name == "make_assets" && len(c.Assets) == 0 {
			continue
		}
		c.Tools = append(c.Tools, ToolCard{ID: name, Def: l})
	}
	for _, card := range kit.cards {
		if h, off, ok := a.apps.get(card.ID); ok && !off {
			c.Apps = append(c.Apps, orchAppOf(card, h.card, h.works))
		}
	}
	return c
}

// orchComputer is a computer with what a plan needs to know of it, and only the models that can take a job.
func orchComputer(d DeviceView) DeviceView {
	return DeviceView{ID: d.ID, Name: d.Name, Online: d.Online, Lending: d.Lending, OllamaOK: d.OllamaOK, Slots: d.Slots, Busy: d.Busy, Elsewhere: d.Elsewhere, Can: d.Can,
		Models: slices.DeleteFunc(slices.Clone(d.Models), func(m ModelInfo) bool {
			return !m.ForChat() || m.Remote != "" || m.Fits == "too_big" || !d.OllamaOK && !m.Engine
		})}
}

// headsThere are the Heads of another computer that may make something for a request that may go where scope says.
func headsThere(d DeviceView, cfg Config, scope pluginScope) (out []PluginInfo) {
	may, mine := mayRunHeads(d, cfg.Owner, scope)
	if !may || d.ID == cfg.DeviceID {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(d.Profile.Plugins), func(p PluginInfo) bool { return !mine && p.NotLent })
}

// addHead notes that a computer has a Head that can run now, or once its graphics card is free.
func (c *orchCatalogue) addHead(p PluginInfo, on string) {
	_, waits := cardBusy(p)
	if !p.Have && !waits {
		return
	}
	i := slices.IndexFunc(c.Heads, func(h orchHead) bool { return h.ID == p.ID })
	if i < 0 {
		i = len(c.Heads)
		h := orchHead{PluginInfo: p}
		h.Have, h.Note, h.NotLent = true, "", false
		c.Heads = append(c.Heads, h)
	}
	h := &c.Heads[i]
	h.On = append(h.On, on)
	if waits {
		h.Waits = append(h.Waits, on)
	}
}

// orchAssetKinds are the kinds make_assets can make with what the network has.
func orchAssetKinds(picture, mesh, character bool) (kinds []string) {
	if picture {
		kinds = append(kinds, kindPicture, kindPlant, kindGround, kindWall, kindSky)
	}
	if mesh {
		kinds = append(kinds, kindObject, kindWeapon, kindVehicle)
	}
	if character {
		kinds = append(kinds, kindCharacter)
	}
	return kinds
}

// orchAppOf is an app as a plan sees it: its actions that work here, without how Chimera runs them.
func orchAppOf(tool ToolCard, card *appCard, works []string) orchApp {
	o := orchApp{ToolCard: tool, Name: card.Name, What: card.What, Params: card.Params}
	for _, x := range card.Actions {
		if slices.Contains(works, x.Name) {
			o.Actions = append(o.Actions, appAction{Name: x.Name, What: x.What, Effect: x.Effect, Needs: x.Needs, OneOf: x.OneOf, May: x.May, New: x.New})
		}
	}
	return o
}

func (c *orchCatalogue) head(id string) *orchHead {
	for i := range c.Heads {
		if strings.EqualFold(c.Heads[i].ID, id) {
			return &c.Heads[i]
		}
	}
	return nil
}

func (c *orchCatalogue) app(id string) *orchApp {
	for i := range c.Apps {
		if c.Apps[i].ID == id {
			return &c.Apps[i]
		}
	}
	return nil
}

func (c *orchCatalogue) tool(id string) (ToolCard, bool) {
	for _, t := range c.Tools {
		if t.ID == id {
			return t, true
		}
	}
	return ToolCard{}, false
}

// ---------- in words ----------

// words is the catalogue as the orchestrator reads it.
func (c *orchCatalogue) words() string {
	var b strings.Builder
	fmt.Fprintf(&b, "You run on %s, the person's own computer.\n\n## Computers\n", c.Here)
	if len(c.Lending) == 0 {
		b.WriteString("None of the person's other computers takes jobs right now.")
	} else {
		b.WriteString(rosterOf(c.Lending, c.pace, true) + "\nEach does one job at a time.")
	}
	if len(c.NotNow) > 0 {
		b.WriteString("\nNot now: " + strings.Join(c.NotNow, ", ") + ".")
	}
	if len(c.JobTools) > 0 {
		b.WriteString("\n\n## What a job's model can use\n")
		for _, h := range handWords {
			if slices.Contains(c.JobTools, h.name) {
				_, does, _ := strings.Cut(h.words, "}: ")
				fmt.Fprintf(&b, "- %s: %s\n", h.name, orchFirst(does))
			}
		}
		b.WriteString("One that writes a file can use only the web and look_at. It gives back words, so what it writes is a text file, and it knows nothing but its prompt and the files that go with it.")
	}
	if len(c.Heads) > 0 {
		b.WriteString("\n\n## Heads: tools that make things, each on the computers named\n")
		for _, h := range c.Heads {
			b.WriteString(h.words() + "\n")
		}
	}
	if len(c.Tools) > 0 {
		fmt.Fprintf(&b, "\n\n## Tools on %s\n", c.Here)
		for _, t := range c.Tools {
			b.WriteString("- " + orchToolWords(t.Def))
			if t.ID == "make_assets" {
				fmt.Fprintf(&b, " Kinds that can be made now: %s. It shares them out over the computers by itself.", strings.Join(c.Assets, ", "))
			}
			b.WriteByte('\n')
		}
	}
	if len(c.Apps) > 0 {
		fmt.Fprintf(&b, "\n\n## The person's apps on %s, called as tools with an action\n", c.Here)
		for _, a := range c.Apps {
			b.WriteString(a.words())
		}
	}
	b.WriteString(c.outsideWords())
	return strings.TrimSpace(strings.ReplaceAll(b.String(), "\n\n\n", "\n\n"))
}

func (h orchHead) words() string {
	takes := "words"
	if len(h.Accepts) > 0 {
		takes = "a file (" + strings.Join(h.Accepts, ", ") + ")"
		if h.OptionalInput {
			takes = "words, or words and " + takes
		}
	}
	s := fmt.Sprintf("- %s: %s Takes %s. Gives %s. On %s", h.ID, orchFirst(h.Summary), takes, strings.Join(h.Produces, ", "), andList(h.On))
	if len(h.Waits) > 0 {
		s += " (" + andList(h.Waits) + "'s graphics card is with a model now, so it waits there)"
	}
	s += "."
	var o optionSchema
	if json.Unmarshal(h.Options, &o) == nil && len(o.Properties) > 0 {
		s += " Options: " + orchFields(o.Properties, nil) + "."
	}
	return s
}

func (a orchApp) words() string {
	var b strings.Builder
	fmt.Fprintf(&b, "- %s (%s): %s.\n", a.ID, a.Name, strings.TrimSuffix(a.What, "."))
	params := map[string]optionSchema{}
	for _, p := range a.Params {
		var s optionSchema
		_ = json.Unmarshal([]byte(p.schema()), &s)
		params[p.Name] = s
	}
	fields := func(names []string) string {
		some := map[string]optionSchema{}
		for _, n := range names {
			some[n] = params[n]
		}
		return orchFields(some, nil)
	}
	for _, x := range a.Actions {
		fmt.Fprintf(&b, "  - %s: %s.", x.Name, strings.TrimSuffix(x.What, "."))
		if len(x.Needs) > 0 {
			b.WriteString(" Needs " + fields(x.Needs) + ".")
		}
		if len(x.OneOf) > 0 {
			b.WriteString(" Takes one of " + fields(x.OneOf) + ".")
		}
		if len(x.May) > 0 {
			b.WriteString(" May have " + fields(x.May) + ".")
		}
		if x.Effect != appTells && x.Effect != appMakes {
			b.WriteString(" The person is asked first.")
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// orchDef is a tool's definition, read.
type orchDef struct {
	Function struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Parameters  struct {
			optionSchema
			Required []string `json:"required"`
		} `json:"parameters"`
	} `json:"function"`
}

// orchToolWords is a tool as a call and what it does: "read_file(path, start_line?): Read a file's words."
func orchToolWords(def string) string {
	var d orchDef
	if json.Unmarshal([]byte(def), &d) != nil {
		return toolOfDef(def)
	}
	return fmt.Sprintf("%s(%s): %s", d.Function.Name, orchFields(d.Function.Parameters.Properties, d.Function.Parameters.Required), orchFirst(d.Function.Description))
}

// orchFields are a call's arguments with what kind each is, the needed ones first. With need nil none is marked.
func orchFields(props map[string]optionSchema, need []string) string {
	names := make([]string, 0, len(props))
	for n := range props {
		names = append(names, n)
	}
	must := func(n string) int { return boolRank(!slices.Contains(need, n)) }
	slices.SortFunc(names, func(x, y string) int {
		if d := must(x) - must(y); d != 0 {
			return d
		}
		return strings.Compare(x, y)
	})
	for i, n := range names {
		s, kind := props[n], ""
		switch {
		case len(s.Enum) > 0:
			var of []string
			for _, e := range s.Enum {
				of = append(of, fmt.Sprint(e))
			}
			kind = " = " + strings.Join(of, "|")
		case s.Minimum != nil && s.Maximum != nil:
			kind = fmt.Sprintf(" = %.10g to %.10g", *s.Minimum, *s.Maximum)
		case s.Type != "" && s.Type != "string":
			kind = " = " + map[string]string{"array": "a list", "boolean": "true or false", "integer": "a number", "object": "an object"}[s.Type]
			if s.Type == "number" {
				kind = " = a number"
			}
			if s.Type == "array" && s.Items != nil && len(s.Items.Properties) > 0 {
				kind = " = a list of {" + orchFields(s.Items.Properties, nil) + "}"
			}
		}
		if need != nil && must(n) > 0 {
			names[i] = n + "?"
		}
		names[i] += kind
	}
	return strings.Join(names, ", ")
}

// orchFirst is the first sentence of some words, 260 characters at most.
func orchFirst(s string) string {
	s = strings.TrimSpace(s)
	if at := strings.Index(s, ". "); at >= 0 {
		s = s[:at+1]
	}
	return shortLine(s, 260)
}
