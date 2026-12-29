package main

// read_skill (tool set 3, skills.go): an engine's model reads one of Chimera's skills,
// listed in its note, before it starts that kind of job: the SKILL.md with the list of
// its files, or one of the files (its template, say). Only skills offered now (on,
// readable and tested) can be read, and a file read once in a reply isn't sent again.

import (
	"fmt"
	"strings"
)

func (ts *toolSet) readSkill(a toolArgs) (string, string, bool) {
	name := strings.ToLower(strings.TrimSpace(strings.Trim(a.Name, "`\"' ")))
	file := strings.TrimSpace(strings.Trim(a.File, "`\"' "))
	if name == "" && a.Path != "" { // a model may name it as a path: "platformer" or "platformer/templates/x.html"
		p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(a.Path), "\\", "/"), "/")
		name, file, _ = strings.Cut(p, "/")
	}
	if name == "" {
		return "Say which skill: read_skill needs its name, from the list in your instructions.", "Asked for a skill without saying which", true
	}
	if ts.app == nil || ts.app.skills == nil {
		return "There are no skills on this computer.", "Asked for the skill " + name + ": there are none", true
	}
	offered := ts.app.skills.Offered()
	var names []string
	for _, sk := range offered {
		names = append(names, sk.Name)
	}
	sk, ok := ts.app.skills.Get(name)
	if !ok {
		if len(names) == 0 {
			return fmt.Sprintf("There's no skill called %q, and no skills are switched on now.", name), "Asked for a skill there isn't: " + name, true
		}
		return fmt.Sprintf("There's no skill called %q. The skills are %s.", name, strings.Join(names, ", ")), "Asked for a skill there isn't: " + name, true
	}
	if !sk.Offered {
		return fmt.Sprintf("The skill %s can't be used now: %s.", name, sk.Why), "The skill " + name + " can't be used now", true
	}
	if file == "SKILL.md" {
		file = ""
	}
	key := name + "/" + file
	if ts.skills[key] {
		what := "its SKILL.md"
		if file != "" {
			what = file
		}
		return fmt.Sprintf("Already read in this reply: %s of the skill %s is above.", what, name), "Already read the skill " + name, false
	}
	if ts.skills == nil {
		ts.skills = map[string]bool{}
	}
	if file == "" {
		md, err := ts.app.skills.Read(name, "SKILL.md")
		if err != nil {
			return "Its SKILL.md can't be read: " + err.Error(), "Couldn't read the skill " + name, true
		}
		var b strings.Builder
		fmt.Fprintf(&b, "The skill %s (%s).\n\n%s\n\nIts files:\n", name, skillTested(sk), strings.TrimSpace(md))
		for _, f := range sk.Files {
			if f.Path != "SKILL.md" {
				fmt.Fprintf(&b, "- %s (%s)\n", f.Path, humanBytes(f.Bytes))
			}
		}
		b.WriteString("Read a template with read_skill and its file, and build from it: it runs as it is. " + ts.planLine())
		if w := ts.putBeside(sk); w != "" { // duo.js beside the page (skills_beside.go)
			b.WriteString("\n\n" + w)
		}
		if sk.Layers && (ts.assets == nil || !ts.has("make_assets")) { // a painting in layers (assets_layers.go)
			b.WriteString("\n\n" + layersCant)
		} else if sk.Layers {
			ts.assets.painting.read, ts.assets.scene = true, false
			b.WriteString("\n\n" + ts.assetsWords())
		} else if sk.Assets || sk.Characters { // its models: make_assets in set 5 (engine_tools_assets.go)
			ts.assets.leavesPainting()
			b.WriteString("\n\n" + ts.assetsWords())
		} else if ts.assets != nil && !ts.short && ofScene(sk, ts.assets.detail) { // a scene full of things (assets_scene.go)
			ts.assets.leavesPainting()
			ts.assets.scene = true
			if w := ts.assetsWords(); w != "" {
				b.WriteString("\n\n" + w)
			}
		}
		ts.skills[key] = true
		ts.markUsed(name)
		return capResult(b.String()), "Read the skill " + name, false
	}
	text, err := ts.app.skills.Read(name, file)
	if err != nil {
		var files []string
		for _, f := range sk.Files {
			files = append(files, f.Path)
		}
		return fmt.Sprintf("%s. Its files are %s.", upperFirst(err.Error()), strings.Join(files, ", ")), "Couldn't read " + file + " from the skill " + name, true
	}
	ts.skills[key] = true
	ts.markUsed(name)
	lines := strings.Count(text, "\n") + 1
	head := fmt.Sprintf("`%s` from the skill %s (%s, %s), as it was tested.", file, name, countOf(lines, "line", "lines"), humanBytes(int64(len(text))))
	if strings.HasPrefix(file, "templates/") {
		head += " Build from it: keep what works and change what you're asked to. " + ts.planLine()
		if w := ts.putBeside(sk); w != "" {
			head += " " + w
		}
	}
	return capResult(head + "\n" + text), fmt.Sprintf("Read %s from the skill %s", file, name), false
}

// skillPlanLine is what an engine is told with a skill it reads, as an Ollama chat's
// skill line tells it (skillLine): on Nov 29 Qwen3.8 Flash Next, reading the
// platformer skill without it, thought for 19 minutes (37,000 characters, the game
// drafted in its thinking) before it wrote anything.
const skillPlanLine = "Plan in a few lines; don't write the code out while you think: write it once, as a file with write_file (then check it), or in your answer."

// skillTested says how a skill was tested, for what a model and the page are told.
func skillTested(sk Skill) string {
	if c := sk.Check; c != nil {
		switch c.Status {
		case "passed":
			return "its templates passed their test on this computer " + c.At.Format("Jan 2")
		case "none":
			return "it has no pages to test"
		}
	}
	if sk.Builtin && !sk.Edited {
		return "one of Chimera's own, tested when Chimera was built"
	}
	return "not tested"
}

// markUsed counts a skill as used once in a reply, however many of its files it reads.
func (ts *toolSet) markUsed(name string) {
	if !ts.skills["used:"+name] {
		ts.skills["used:"+name] = true
		ts.app.skills.MarkUsed(name)
	}
}
