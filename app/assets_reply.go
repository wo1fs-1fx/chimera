package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// assets_reply.go: after a reply that asks for assets (or characters), Chimera makes
// them, adds them to that reply, saves them into the chat's folder and writes the next
// message itself, so the model goes on with them. Only a reply to one of the person's own
// messages, in a chat that had a skill that asks for them, can ask.

// assetsFor makes what a finished reply asked for and gives the message and reply to
// follow it when anything was made. asked is false when the reply asked for nothing.
func (g *GenManager) assetsFor(ctx context.Context, gen *generation, req chatReq) (next *followUp, asked bool) {
	content, _, _ := gen.Snapshot()
	gen.mu.Lock()
	gen.stepID = "" // the step that wrote it is done; Stop now stops the making
	gen.mu.Unlock()
	asks, note, asked, legacy := assetsAsked(content)
	if !asked {
		return nil, false
	}
	sess, err := g.app.sessions.Get(gen.sessionID)
	if err != nil {
		return nil, true
	}
	var paints painting // assets_layers_chat.go
	i := slices.IndexFunc(sess.Messages, func(m SessionMessage) bool { return m.GenID == gen.id })
	if i > 0 {
		paints = g.app.paintingIn(sess.Messages[:i-1], sess.Messages[i-1].Skills, sess.Messages[i-1].Content)
	}
	layers := !legacy && paints.block(asks)
	scene := !layers && g.app.sceneChat(gen.skillNames, req.Detail)
	if !layers && !scene && !g.app.charactersSkill(gen.skillNames) {
		return nil, false // a block a model wrote unasked is only text
	}
	if i > 0 && sess.Messages[i-1].By == byChimera {
		gen.addNote("It asked for things again after Chimera's own message; that's only done for one of yours. Ask for what you'd like changed.")
		return nil, true
	}
	if note != "" {
		gen.addNote(note)
	}
	if len(asks) == 0 {
		return nil, true
	}
	detail := detailOf(req.Detail)
	if detail == "off" {
		gen.addNote("Nothing was made: this one was to be all in code. Ask again if you'd like 3D models and pictures.")
		return nil, true
	}
	if scene {
		asks = g.app.forAScene(asks)
	}
	budget, whole := budgetFor(scene, detail), false
	if layers {
		paints.called = true // all of it
		asks, _, whole = paints.take(asks, "")
		budget.Pictures = min(budget.Pictures, layersMost)
	}
	if legacy { // a characters block keeps its own limit (charactersMax)
		budget = assetBudget{Characters: charactersMax}
	}
	hits := map[string]shelfItem{}
	for _, a := range asks {
		if it, ok := g.app.shelf.Find(a); ok {
			hits[a.Name] = it
		}
	}
	wanted := asks
	asks, cut := withinBudget(asks, budget, func(a assetAsk) bool { _, ok := hits[a.Name]; return ok })
	if cut != "" {
		gen.addNote(cut)
	}
	if whole {
		inDepth(asks)
	}

	var toMake []assetAsk
	var failed []string
	// What was left out as too many is said in Chimera's message too, not only on the reply: told
	// nothing, a model loads the file it asked for (Duo test 2, Dec 2: assets/dune.glb, a 404).
	var unmade []string
	for _, a := range wanted {
		if !slices.ContainsFunc(asks, func(k assetAsk) bool { return k.Name == a.Name }) {
			unmade = append(unmade, fmt.Sprintf("%q wasn't made: more than a message may have made here (%s).", a.Name, budgetWords(budget)))
		}
	}
	blender, blenderWhy := g.app.turntableBlender()
	for _, a := range asks {
		if _, ok := hits[a.Name]; ok {
			continue
		}
		if blender == "" && budgetClass(a.Kind) == 1 {
			failed = append(failed, fmt.Sprintf("%q couldn't be made: %s", a.Name, blenderWhy))
			continue
		}
		toMake = append(toMake, a)
	}
	scope := req.pluginScope()
	if _, _, meta := gen.Snapshot(); !meta.Local {
		scope.writer = characterChecker{Device: meta.Device, Model: meta.Model}
	}
	makers := g.app.assetMakers(scope)
	var pose []byte
	if slices.ContainsFunc(toMake, func(a assetAsk) bool { return a.Kind == kindCharacter }) {
		why := "the rigging tool isn't ready on this computer"
		if rig := g.app.rigHead(); rig != "" {
			pose, why = rigPose(g.app.tools.Plugin(rig))
		}
		if pose == nil && !slices.ContainsFunc(toMake, func(a assetAsk) bool { return a.Kind != kindCharacter }) && len(hits) == 0 {
			gen.addNote("Couldn't make the characters: " + why + ".")
			return nil, true
		}
	}
	if len(toMake) > 0 && len(makers) == 0 && len(hits) == 0 {
		gen.addNote("Couldn't make them: no picture or 3D tool is ready on this computer or in the network.")
		return nil, true
	}

	// One set at a time: each step takes most of a GPU.
	select {
	case g.app.charactersTurn <- struct{}{}:
	default:
		gen.emit(genEvent{Type: "status", Reason: "Waiting for other things being made…"})
		select {
		case g.app.charactersTurn <- struct{}{}:
		case <-ctx.Done():
			return nil, true
		}
	}
	defer func() { <-g.app.charactersTurn }()
	if len(toMake) > 0 {
		// While they're made here, typing starts no engine, and one typing started gives way:
		// the picture, 3D and rig Heads want the memory.
		defer g.app.engines.HoldTypingStarts()()
		g.app.engines.StopAllTyped(ctx, func(s string) { gen.emit(genEvent{Type: "status", Reason: s}) }, true)
		g.freeOllama(ctx, gen)
	}

	folder := sess.Folder
	if folder == "" {
		if folder, err = g.app.sessions.NewFolder(sess); err == nil {
			_, err = g.app.sessions.Update(gen.sessionID, func(s *Session) {
				if s.Folder == "" {
					s.Folder = folder
				} else {
					folder = s.Folder
				}
			})
		}
		if err != nil {
			gen.addNote("Couldn't make a folder for them: " + err.Error())
			return nil, true
		}
	}
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		gen.addNote("Couldn't make them: this chat's folder can't be opened.")
		return nil, true
	}

	t0 := time.Now()
	var jobs []*assetJob
	if len(toMake) > 0 {
		run := &assetRun{run: g.app.assetStep, makers: makers, blender: blender, pose: pose, taken: g.app.cardTaken,
			finish: func(ctx context.Context, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
				return g.app.finishAsset(ctx, blender, mesh, photo, job, line)
			},
			progress: func(msg string, f float64) { gen.emit(genEvent{Type: "status", Reason: msg, Fraction: f}) },
			tell:     func(now []makerNow) { gen.emit(genEvent{Type: "makers", Makers: now}) }}
		g.app.looksFor(run, scope)
		g.app.coversFor(run, scope)
		jobs = run.Make(ctx, toMake)
		run.makersOver()
	}
	byName := map[string]*assetJob{}
	var where []string
	for _, j := range jobs {
		byName[j.made.Name] = j
		for _, w := range j.where {
			if !slices.Contains(where, w) {
				where = append(where, w)
			}
		}
	}

	var made []assetMade
	var reused []string
	for _, a := range asks {
		var m assetMade
		if it, ok := hits[a.Name]; ok {
			data, thumb, err := g.app.shelf.Use(it)
			if err != nil {
				failed = append(failed, fmt.Sprintf("%q couldn't be taken from the shelf: %s", a.Name, err))
				continue
			}
			also, err := g.app.shelf.With(it)
			if err == nil {
				m, err = offShelf(a, it, data, thumb, also...)
				m = g.app.inMaterial(m, a.Material)
			}
			if err != nil {
				failed = append(failed, fmt.Sprintf("%q couldn't be taken from the shelf: %s", a.Name, err))
				continue
			}
			reused = append(reused, a.Name)
		} else {
			j := byName[a.Name]
			if j == nil {
				continue // it failed before it started (already listed)
			}
			if j.err != nil {
				if !errors.Is(j.err, context.Canceled) {
					log.Printf("assets: %s failed: %v", a.Name, j.err)
					failed = append(failed, fmt.Sprintf("%q couldn't be made: %s", a.Name, j.err))
				}
				continue
			}
			m = j.made
			if m.Kind == kindPicture { // a page's picture is that page's own
			} else if it, err := g.app.shelf.Add(m); err != nil {
				log.Printf("assets: %s isn't on the shelf: %v", m.Name, err)
			} else {
				m.ShelfID = it.ID
			}
		}
		place := assetPath(m.assetAsk)
		if scene {
			place = scenePath(m.assetAsk)
		}
		rel, err := saveAsset(root, place, m.Data, m.Also...)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%q couldn't be saved: %s", a.Name, err))
			continue
		}
		m.Path = rel
		made = append(made, m)
	}

	// The files go on the reply that asked, where the chat shows each model in 3D.
	var names []string
	for _, m := range made {
		if !m.Reused {
			names = append(names, m.Name)
		}
		ext := path.Ext(m.Path)
		files := []struct {
			name, mime string
			data       []byte
		}{{m.Name + ext, m.MIME, m.Data}}
		if ext != ".png" && m.Picture != nil && m.Kind != kindPicture && !isSurface(m.Kind) {
			files = append(files, struct {
				name, mime string
				data       []byte
			}{m.Name + "-drawing.png", "image/png", m.Picture})
		}
		if m.Poses != nil {
			files = append(files, struct {
				name, mime string
				data       []byte
			}{m.Name + "-poses.png", "image/png", m.Poses})
		}
		for _, f := range files {
			sf, err := g.app.sessions.SaveFile(gen.sessionID, f.name, f.mime, f.data)
			if err != nil {
				gen.addNote("Couldn't keep " + f.name + " with the chat: " + err.Error())
				continue
			}
			if f.name == m.Name+ext {
				sf.Path, sf.Layer = m.Path, m.kept() // the game's copy, which an edit by hand writes too (edit3d.go)
			}
			gen.emit(genEvent{Type: "file", File: &sf})
		}
	}
	if len(made) > 0 {
		gen.addNote(madeNote(names, reused, where, time.Since(t0), made))
	}
	for _, f := range failed {
		gen.addNote(strings.TrimSuffix(f, ".") + ".")
	}
	if ctx.Err() != nil || len(made) == 0 {
		return nil, true
	}
	now := time.Now()
	nextReq := chatReq{SessionID: gen.sessionID, Model: req.Model, Target: req.Target, Private: req.Private, Here: req.Here,
		Offline: req.Offline, Thinking: req.Thinking, Detail: detail, Twins: req.Twins, Hydra: req.Hydra, Better: req.Better}
	ngen := &generation{id: randomID(6), sessionID: gen.sessionID, status: "running", subs: map[chan genEvent]struct{}{},
		skillNames: append([]string(nil), gen.skillNames...)}
	sheet := assetSheet(made, append(failed[:len(failed):len(failed)], unmade...))
	if layers {
		sheet = layersSheet(made, append(failed[:len(failed):len(failed)], unmade...), whole)
	} else if scene {
		sheet = sceneSheet(made, append(failed[:len(failed):len(failed)], unmade...))
	} else if legacy {
		sheet = characterSheet(asCharacters(made), append(failed[:len(failed):len(failed)], unmade...))
	}
	return &followUp{gen: ngen, req: nextReq,
		user:  SessionMessage{Role: "user", By: byChimera, Content: sheet, At: now},
		reply: SessionMessage{Role: "assistant", At: now, Status: "pending", GenID: ngen.id, Model: req.Model, ThinkLevel: g.app.chatThink(nextReq), Offline: nextReq.Offline},
	}, true
}

// madeNote is the line on the reply that asked, saying what was made, where and how long
// it took.
func madeNote(names, reused, where []string, took time.Duration, made []assetMade) string {
	var b strings.Builder
	if len(names) > 0 {
		on := "here"
		if len(where) > 1 || len(where) == 1 && where[0] != "this computer" {
			on = "on " + andList(where)
		}
		fmt.Fprintf(&b, "Chimera made %s %s in %s", andList(names), on, took.Round(time.Second))
		if len(reused) > 0 {
			fmt.Fprintf(&b, " (%s from the shelf)", andList(reused))
		}
	} else {
		fmt.Fprintf(&b, "Chimera took %s from the shelf", andList(reused))
	}
	folders := []string{}
	for _, m := range made {
		if d := path.Dir(m.Path) + "/"; !slices.Contains(folders, d) {
			folders = append(folders, d)
		}
	}
	fmt.Fprintf(&b, ", saved in this chat's folder under %s.", andList(folders))
	return b.String()
}

// asCharacters is made characters as characterSheet wants them.
func asCharacters(made []assetMade) []madeCharacter {
	var out []madeCharacter
	for _, m := range made {
		c := madeCharacter{characterAsk: characterAsk{m.Name, m.Look}, Path: m.Path, GLB: m.Data, Warning: m.Warning}
		if m.Facts.Character != nil {
			c.Facts = *m.Facts.Character
		}
		out = append(out, c)
	}
	return out
}

// saveAsset writes data into the chat's folder (root) at rel, with what goes along beside
// it, numbering the name when a different file already has one of theirs.
func saveAsset(root, rel string, data []byte, also ...assetFile) (string, error) {
	ext := path.Ext(rel)
	stem := strings.TrimSuffix(rel, ext)
	for n := 1; n < 100; n++ {
		try := rel
		if n > 1 {
			try = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		if ok, err := saveTogether(root, try, data, also); ok || err != nil {
			return try, err
		}
	}
	return "", errors.New("there are too many files of that name already")
}

// saveTogether writes a file and what goes along with it, unless another file has the place of one of them.
func saveTogether(root, rel string, data []byte, also []assetFile) (bool, error) {
	places := []assetFile{{End: rel, Data: data}}
	for _, f := range also {
		places = append(places, assetFile{fileBeside(rel, f.End), f.Data})
	}
	todo := map[string][]byte{}
	for _, f := range places {
		dst, err := saveTarget(root, f.End, true)
		if err != nil {
			return false, err
		}
		if st, err := os.Lstat(dst); err != nil {
			todo[dst] = f.Data
		} else if have, err := readReal(dst); !st.Mode().IsRegular() || st.Size() != int64(len(f.Data)) || err != nil || string(have) != string(f.Data) {
			return false, nil
		}
	}
	for dst, data := range todo {
		if err := writeReal(dst, data, 0o644); err != nil {
			return false, err
		}
	}
	return true, nil
}

// assetStep runs a Head step on a maker (tests stand in their own).
func (a *App) assetStep(ctx context.Context, m assetMaker, head string, input []byte, progress func(string, float64)) ([]StepFile, string, error) {
	if a.assetSteps != nil {
		return a.assetSteps(ctx, m, head, input, progress)
	}
	return a.runHeadStep(ctx, m, head, input, progress)
}

// finishAsset runs the Blender finisher (tests stand in their own).
func (a *App) finishAsset(ctx context.Context, blender string, mesh, photo []byte, job finishJob, line func(string)) ([]byte, finishFacts, error) {
	if a.assetFinisher != nil {
		return a.assetFinisher(ctx, blender, mesh, photo, job, line)
	}
	return finishProp(ctx, blender, mesh, photo, job, line)
}

// assetsWords is what a model is told, after a skill that asks for assets: how many it may
// have made (budgetFor), who can make them, what the chat's folder has already and what's on the
// shelf. Told only "made before" about the shelf, qwen3.8 took its models for files the
// chat had, asked for nothing and wrote a game against files that weren't there (Nov 29).
func (a *App) assetsWords(detail string, scope pluginScope, folder string) string {
	detail = detailOf(detail)
	if detail == "off" {
		return "[Chimera: this one is to be all in code, so nothing is made for it: don't ask for models, build everything yourself.]"
	}
	makers := a.assetMakers(scope)
	picture, mesh, character, names := assetAbilities(makers)
	if _, why := a.turntableBlender(); why != "" {
		mesh = false
	}
	b := budgetFor(false, detail)
	var s strings.Builder
	fmt.Fprintf(&s, "[Chimera: %s a ```%s block may ask for up to %s. Use them as fully as the game can show (vehicles and objects as cover, plants, the ground, walls and sky make a real place); never more than that.",
		allowedBy(detail), assetsFence, budgetWords(b))
	if !character {
		s.WriteString(" No computer can make characters now, so don't ask for any.")
	}
	if !mesh {
		s.WriteString(" No 3D tool is online, so don't ask for weapons, vehicles or objects: build those in code.")
	}
	if !picture {
		s.WriteString(" No picture tool is online, so don't ask for plants, ground, walls or sky.")
	}
	if mesh {
		s.WriteString(" An object that's all of one stuff can have a \"material\" in its entry, like \"weathered white marble\" or \"rusty iron\": it gets a real one, with its own relief and gloss.")
	}
	if len(names) > 0 {
		fmt.Fprintf(&s, " Chimera makes them on %s.", andList(names))
	}
	if have := assetsInFolder(folder); len(have) > 0 {
		fmt.Fprintf(&s, " This chat's folder already has %s: use those by their paths, and ask only for new ones.", andList(have))
	} else {
		s.WriteString(" This chat has no models yet, so ask for every one the game will use, then stop.")
	}
	if items := a.shelf.List(); len(items) > 0 {
		fmt.Fprintf(&s, " Chimera's shelf holds models made in other chats. They aren't in this chat's folder: to use one, ask for it in your block with \"shelf\": \"<id>\" in its entry, and it's copied in without being made again or counted.\n%s", shelfLines(items))
	}
	s.WriteString("]")
	return s.String()
}

// assetsInFolder is the models and pictures Chimera made for a chat that are in its
// folder (characters/ and assets/), as paths the page loads them by.
func assetsInFolder(folder string) []string {
	if folder == "" {
		return nil
	}
	var have []string
	for _, dir := range []string{"characters", "assets"} {
		entries, err := os.ReadDir(filepath.Join(folder, dir))
		if err != nil {
			continue
		}
		for _, e := range entries {
			ext := strings.ToLower(filepath.Ext(e.Name()))
			if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") || ext != ".glb" && ext != ".png" && ext != ".jpg" {
				continue
			}
			if dir == "characters" && ext != ".glb" {
				continue
			}
			if n := e.Name(); slices.ContainsFunc([]string{reliefEnd, roughEnd}, func(end string) bool { return strings.HasSuffix(n, end) }) {
				continue // it goes with a surface's own file
			}
			have = append(have, dir+"/"+e.Name())
		}
	}
	if len(have) > 40 {
		have = append(have[:40], fmt.Sprintf("%d more", len(have)-40))
	}
	return have
}

// chatFolder is the folder of the chat a reply is in ("" when it has none yet).
func (g *GenManager) chatFolder(gen *generation) string {
	if sess, err := g.app.sessions.Get(gen.sessionID); err == nil {
		return sess.Folder
	}
	return ""
}
