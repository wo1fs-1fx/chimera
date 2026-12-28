package main

// Tool set 16 (Dec 27 2026). The person's "make the statue marble" in a chat whose model has tools: change_surface lays a
// real material on a 3D model that's there (assets_coat.go), in its place, so the page that loads it needs no change.
// Before, a model that was asked for that had the whole thing made anew, or put a colour over it in the page. And
// make_assets takes a thing's material as a word of its own (assets_covered.go). Everything else is set 15's.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// surfaceToolNames are set 16's tools, in the order they're sent; surfaceShortNames the short wording's, where it's the only
// tool that has another computer at work: the words for a new material go there, and nothing that was read here.
var (
	surfaceToolNames  = append(slices.Clone(handsToolNames), "change_surface")
	surfaceShortNames = append(slices.Clone(handsShortNames), "change_surface")
)

var (
	engineToolDefsSurface     = addDef(swapDefs(engineToolDefsHands, map[string]string{"make_assets": makeAssetsOfDef}), changeSurfaceDef)
	engineToolDefsSeesSurface = addDef(swapDefs(engineToolDefsSeesHands, map[string]string{"make_assets": makeAssetsOfDef}), changeSurfaceDef)
	deskShortDefsSurface      = addDef(deskShortDefsHands, changeSurfaceShortDef)

	// make_assets with a word for what a thing is made of.
	makeAssetsOfDef = strings.Replace(makeAssetsPageDef, `"shelf":{"type":"string"`,
		`"material":{"type":"string","description":"For a weapon, vehicle or object that's all of one material, such as a statue, a column or a gate: which, with its colour and age, like \"weathered white marble\" or \"rusty iron\". It then gets a real one, with its own relief and gloss. Leave it out for whatever has parts, colours or a pattern of its own."},"shelf":{"type":"string"`, 1)
)

const (
	changeSurfaceDef      = `{"type":"function","function":{"name":"change_surface","description":"Change what a 3D model in this chat's folder is made of: it gets a real material, with its own relief and gloss, and keeps its shape, size, place, bones and movements. The file is changed where it lies, so a page that loads it needs no change, and the version before is kept. For when the person wants a model to be of another material, or when one that's all of one stuff came with poor paint. A model is one piece: all of it changes. A new material takes a few minutes to make, one that was made before is there at once.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The model, a .glb, by its path in the chat's folder."},"material":{"type":"string","description":"What it's to be made of, with its colour and age, like \"weathered white marble\", \"rusty iron\" or \"dark oak\". Or the path of a surface or a picture of one in the folder. Or \"as before\", to have back what it had."}},"required":["path","material"]}}}`
	changeSurfaceShortDef = `{"type":"function","function":{"name":"change_surface","description":"Change what a 3D model (.glb) in this chat's folder is made of, like marble, iron or oak. Its shape stays, and the old one is kept.","parameters":{"type":"object","properties":{"path":{"type":"string","description":"The model: its name in this chat's folder."},"material":{"type":"string","description":"The material with its colour, like \"white marble\" or \"rusty iron\". Or \"as before\", to have the old one back."}},"required":["path","material"]}}}`

	// toolsSentenceSurface is how set 16's notes name their tools: words no older note holds (toolSetOfNote).
	toolsSentenceSurface = "Your tools work in this chat's folder and, after the person has said yes, on the rest of this computer"

	surfaceNote = "change_surface gives a 3D model in the folder another material, such as marble, iron or oak, and leaves its shape as it is. "
)

// coatsMost is how many new materials one reply may have made: each takes a computer's graphics chip for a minute or more.
const coatsMost = 6

var asBefore = []string{"as before", "before", "as it was", "original", "the original", "old", "the old one", "previous", "undo"}

func (ts *toolSet) changeSurface(ctx context.Context, a toolArgs) (string, string, bool) {
	bad := func(tell, shown string) (string, string, bool) { return tell, shown, true }
	if ts.app == nil || ts.folder == "" {
		return bad("This chat has no folder, so there's no model in it to change.", "Couldn't change a model: the chat has no folder")
	}
	given, material := strings.TrimSpace(strings.Trim(a.Path, "`\"'")), strings.Join(strings.Fields(cleanNoteText(a.Material, false)), " ")
	if given == "" || material == "" {
		return bad(`change_surface needs a model and what it's to be made of, like {"path": "assets/statue.glb", "material": "white marble"}.`, "Asked to change a model, but not which or how")
	}
	to, data, tell := ts.modelAt(given)
	if tell != "" {
		return bad(tell, "Couldn't change `"+given+"`")
	}
	shownP := "`" + to.rel + "`"
	if slices.Contains(asBefore, strings.ToLower(strings.Trim(material, ". "))) {
		return ts.surfaceBefore(to, data)
	}
	if have := coveredWith(data); have != "" && ts.surfaceFile(material) == "" && stuffNamed(material).covers(have) {
		return fmt.Sprintf("`%s` is %s already, so it stays as it is.", to.rel, have), shownP + " was " + have + " already", false
	}
	stuff, c, made, err := ts.coatNamed(ctx, material)
	if ctx.Err() != nil {
		return bad("Stopped.", "Stopped changing "+shownP)
	}
	if err != nil {
		return bad(fmt.Sprintf("`%s` stays as it is: %v.", to.rel, err), "Couldn't change "+shownP+": "+err.Error())
	}
	ts.say("Laying it on " + to.rel + "…")
	now, facts, err := covered(data, c, false)
	if err != nil {
		return bad(fmt.Sprintf("`%s` stays as it is: %v.", to.rel, err), "Couldn't change "+shownP+": "+err.Error())
	}
	now = oneSided(now)
	kept, err := ts.modelWritten(to, data, now)
	if err != nil {
		return bad(fmt.Sprintf("`%s` couldn't be written: %s.", to.rel, osWords(err)), "Couldn't write "+shownP)
	}
	ts.app.shelveCovered(data, now, stuff, facts)
	out := fmt.Sprintf("`%s` is %s now. Its shape, size and place are as they were", to.rel, stuff.words)
	if bones, _ := glbRig(now); bones > 0 {
		out += ", and so are its bones and movements"
	}
	out += "."
	if facts.Kept > 0 {
		out += " Its glass, or what else is see-through in it, kept what it had."
	}
	if pages := pagesLoading(ts.folder, to.rel); len(pages) > 0 {
		verb := "loads"
		if len(pages) > 1 {
			verb = "load"
		}
		out += " `" + strings.Join(pages, "`, `") + "` " + verb + " it by that path: nothing to change there."
	}
	if made != "" {
		out += " The material is new, made on " + made + ", and kept for the next thing of it."
	}
	return out + ts.keptWords(kept), fmt.Sprintf("Made %s of %s", shownP, stuff.words), false
}

// modelAt finds the model a call names in the chat's folder: by its path, or by its name. tell is why there's none.
func (ts *toolSet) modelAt(given string) (to writeTo, data []byte, tell string) {
	root, err := filepath.EvalSymlinks(ts.folder)
	if err != nil {
		return to, nil, "This chat's folder isn't there any more."
	}
	rel, err := cleanToolPath(ts.folder, given)
	if err != nil {
		return to, nil, fmt.Sprintf("`%s` isn't in this chat's folder. change_surface changes only models that are: bring it in with organize_files first.", given)
	}
	models := modelsIn(&Session{Folder: ts.folder})
	if rel == "" || !slices.ContainsFunc(models, func(m chatModel) bool { return strings.EqualFold(m.rel, rel) }) {
		if full, err := insideFolder(ts.folder, rel); rel == "" || err != nil || !fileExists(full) {
			one, several, _ := whichModel(models, "the "+strings.ToLower(strings.TrimSuffix(path.Base(given), path.Ext(given))))
			switch {
			case one != nil:
				rel = one.rel
			case len(several) > 0:
				return to, nil, fmt.Sprintf("Which one is meant: %s?", orList(several))
			case len(models) == 0:
				return to, nil, "There's no 3D model (.glb) in this chat's folder."
			default:
				var have []string
				for _, m := range models[:min(len(models), 20)] {
					have = append(have, "`"+m.rel+"`")
				}
				return to, nil, fmt.Sprintf("There's no `%s` in this chat's folder. Its models are %s.", given, andList(have))
			}
		}
	}
	if !strings.EqualFold(path.Ext(rel), ".glb") {
		return to, nil, fmt.Sprintf("`%s` isn't a 3D model in one file (.glb), so its surface can't be changed.", rel)
	}
	dst, err := saveTarget(root, rel, false)
	if err == nil {
		if why := ts.closedHere(dst); why != "" {
			err = errors.New(why)
		} else {
			data, err = readPlainFile(dst, assetGLBMax)
		}
	}
	if err != nil {
		return to, nil, fmt.Sprintf("`%s` can't be read: %s.", rel, osWords(err))
	}
	return writeTo{name: rel, root: root, rel: rel, dst: dst, file: rel}, data, ""
}

// modelWritten writes a model in the place of the one that was there, whose bytes are kept, and shows it on the reply.
func (ts *toolSet) modelWritten(to writeTo, was, now []byte) (kept string, err error) {
	if kept, err = ts.keepVersion(to.root, to.rel, was); err != nil {
		return "", err
	}
	if err := ts.save(to, now, 0o644, true); err != nil {
		return "", err
	}
	ts.left(to.file, now)
	ts.forThem(to.dst)
	return kept, nil
}

// surfaceBefore puts the version of a model back that was there before its surface was changed last.
func (ts *toolSet) surfaceBefore(to writeTo, now []byte) (string, string, bool) {
	entries, _ := os.ReadDir(ts.writeHistoryDir(to.root))
	var names []string
	for _, e := range entries {
		if n := strings.SplitN(e.Name(), "-", 4); len(n) == 4 && n[3] == strings.ReplaceAll(to.rel, "/", "__") {
			names = append(names, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(names)))
	for _, n := range names {
		was, err := readPlainFile(filepath.Join(ts.writeHistoryDir(to.root), n), assetGLBMax)
		if err != nil || bytesSum(was) == bytesSum(now) || modelBytesOK(".glb", was) != "" {
			continue
		}
		if _, err := ts.modelWritten(to, now, was); err != nil {
			return fmt.Sprintf("`%s` couldn't be written: %s.", to.rel, osWords(err)), "Couldn't write `" + to.rel + "`", true
		}
		of := "its first surface"
		if c := coveredWith(was); c != "" {
			of = c
		}
		return fmt.Sprintf("`%s` is as it was before, with %s.", to.rel, of), "Put `" + to.rel + "` back as it was", false
	}
	return fmt.Sprintf("There's no earlier version of `%s` kept, so it stays as it is.", to.rel), "Found no earlier `" + to.rel + "`", true
}

// surfaceFile is the picture a call names as a material, given with or without its ending ("": it names no file).
func (ts *toolSet) surfaceFile(material string) string {
	if slices.Contains([]string{".jpg", ".jpeg", ".png"}, strings.ToLower(path.Ext(material))) {
		return material
	}
	if fileExists(filepath.Join(ts.folder, filepath.FromSlash(material+".jpg"))) {
		return material + ".jpg"
	}
	return ""
}

// coatNamed is the material a call names: a surface or a picture in the folder, one that's kept, or a new one.
func (ts *toolSet) coatNamed(ctx context.Context, material string) (s itsStuff, c coat, made string, err error) {
	if f := ts.surfaceFile(material); f != "" {
		return ts.coatFromFile(f)
	}
	s = stuffNamed(capRunes(material, materialMax))
	if s.kin == kinClear {
		return s, c, "", fmt.Errorf("light goes through %s, and a surface that's laid on a model can't do that. In a page, three.js's MeshPhysicalMaterial with transmission can", s.name)
	}
	if ts.coats >= coatsMost {
		if _, there := ts.app.shelfCoat(s); !there {
			return s, c, "", fmt.Errorf("this reply has had %d new materials made, the most one can", coatsMost)
		}
	}
	scope := pluginScope{Offline: ts.offline}
	c, made, err = ts.app.coatFor(ctx, scope, s, func(m string, _ float64) { ts.say(m) })
	if made != "" {
		ts.coats++
	}
	return s, c, made, err
}

// coatFromFile makes a material of a surface in the folder, or of a picture of one.
func (ts *toolSet) coatFromFile(given string) (s itsStuff, c coat, made string, err error) {
	rel, err := cleanToolPath(ts.folder, given)
	if err != nil || rel == "" {
		return s, c, "", fmt.Errorf("`%s` isn't in this chat's folder", given)
	}
	read := func(rel string) ([]byte, error) {
		full, err := insideFolder(ts.folder, rel)
		if err != nil {
			return nil, err
		}
		return readPlainFile(full, 64<<20)
	}
	pic, err := read(rel)
	if err != nil {
		return s, c, "", fmt.Errorf("there's no `%s` in this chat's folder to make a material of", rel)
	}
	name := strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	said := strings.Join(strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' }), " ")
	s = stuffNamed(said)
	var also []assetFile
	for _, end := range []string{reliefEnd, roughEnd} {
		if b, err := read(fileBeside(rel, end)); err == nil {
			also = append(also, assetFile{end, b})
		}
	}
	every := s.every
	if len(also) < 2 { // a picture alone
		if conf, _, err := image.DecodeConfig(strings.NewReader(string(pic))); err != nil || conf.Width*conf.Height > 64<<20 {
			return s, c, "", fmt.Errorf("`%s` can't be read as a picture", rel)
		}
		var share float64
		if pic, also, share, err = surfaceDrawn(pic); err != nil {
			return s, c, "", err
		}
		every = everyFor(s.every, share)
	}
	s.words = said
	c, ok := s.coat(pic, also, every)
	if !ok {
		return s, c, "", fmt.Errorf("`%s` can't be made a material of", rel)
	}
	return s, c, "", nil
}
