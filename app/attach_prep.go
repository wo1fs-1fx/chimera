package main

// Before an engine is asked about a message's files: turntables of its 3D models
// (turntable.go), then a line on what each picture shows (describe.go), the
// turntables' first frames included. Both are on by default, each with a switch on
// the composer for the message (the user's choice, Nov 9). This runs in the reply's
// own goroutine, so Stop ends it, and its progress is the reply's status line. What
// it finished is kept with the message (its files and what the model is told), also
// when it's stopped, so Write again and the chat's later turns have it.
//
// For a chat whose engine sees pictures (Dec 1, engine_pictures.go) the pictures
// themselves go instead of the lines: copies kept with the chat (showPictures), the
// same switch, which needs no memory and loads nothing.

import (
	"context"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

type attachPrep struct {
	text       string // the message's words
	turntables bool
	describe   bool
	webGLB     bool
	// show: the pictures themselves go to the engine, which sees (its chat's note says so):
	// in place of describe, never with it. For an Ollama model that sees (engine "",
	// ollama_pictures.go), to is the model they're shown to ("" when the network picks it).
	show      bool
	to        string
	notesLine string // the line on your notes it goes with (chat_notes.go), after the files' note
	skillLine string // and what the message called with /names (skills_command.go), after that
	// loads: something here loads that wants memory (Blender, or the vision model to describe):
	// typing starts wait meanwhile, and an engine started by typing gives way (free). Making
	// copies for an engine that sees loads nothing.
	loads bool
	// free is called just before something loads that wants the memory an engine started by
	// typing would hold: the vision model for a picture not looked at before, or Blender for a
	// turntable not made before (nil: nothing to free). Pictures shown to an engine that sees
	// never need it.
	free     func()
	editLine string // and the line asking for the whole page, for a change to it (page_edit.go)
	was      string // what the model is told of the files until they're readied, as it stands in the message sent
	// again: pictures of a message written again, or changed, that no model was shown (pictures_again.go);
	// told says that one which doesn't see was told of them.
	again, told bool
}

// with is the newest message as it's sent, once its files are readied: the new note on them in the place of the one from
// before. All else it goes with stays: the page as it stands now, say, which no other message holds after a change by edits.
func (p attachPrep) with(sent, note string) string {
	if p.was != "" && strings.Contains(sent, p.was) {
		return strings.Replace(sent, p.was, note, 1)
	}
	return withNotesLine(withNotesLine(withNotesLine(withFilesNote(p.text, note), p.notesLine), p.skillLine), p.editLine)
}

// wantsPrep says whether a message's files need any of it.
func wantsPrep(files []AttachedFile, p attachPrep) bool {
	for _, f := range files {
		if (p.turntables && turnable(f)) || ((p.describe || p.show) && f.Kind == "picture") || (p.webGLB && webable(f)) {
			return true
		}
	}
	return false
}

// prepAttachments makes the turntables and descriptions (or the copies an engine that sees
// is shown), saves them with the message and returns what the model is told about its files
// now, and the files as saved ("" and nil if nothing changed).
func (g *GenManager) prepAttachments(ctx context.Context, gen *generation, engine string, p attachPrep) (string, []AttachedFile) {
	a := g.app
	sess, err := a.sessions.Get(gen.sessionID)
	if err != nil {
		return "", nil
	}
	ui := -1
	for i, m := range sess.Messages {
		if m.GenID == gen.id && i > 0 && sess.Messages[i-1].Role == "user" {
			ui = i - 1
		}
	}
	if ui < 0 || sess.Messages[ui].AttachedIn == "" {
		return "", nil
	}
	user := sess.Messages[ui]
	folder := user.AttachedIn
	files := append([]AttachedFile(nil), user.Attached...)
	status := func(s string, f float64) { gen.emit(genEvent{Type: "status", Reason: s, Fraction: f}) }
	var notes []string
	var ex noteExtras
	if p.webGLB { // first: quick, and a model's copy is then no model of its own to turn
		var n []string
		files, n = a.addWebGLBs(ctx, folder, files, status)
		notes = append(notes, n...)
	}
	if p.turntables && ctx.Err() == nil {
		var n []string
		files, n = a.addTurntables(ctx, folder, files, p.free, status)
		notes = append(notes, n...)
	}
	switch {
	case p.show && ctx.Err() == nil: // after the turntables: a turntable's first frame is shown too
		if engine == "" {
			notes = append(notes, a.showPicturesTo(ctx, gen.sessionID, p.to, ollamaPictureLimit, folder, files, &ex, status)...)
		} else {
			notes = append(notes, a.showPictures(ctx, gen.sessionID, engine, folder, files, &ex, status)...)
		}
	case p.describe && ctx.Err() == nil:
		notes = append(notes, a.describePictures(ctx, engine, folder, p.text, files, &ex, p.free, status)...)
	}
	ex.Tools = g.readsFiles(sess, engine)
	if p.again && !picturesGained(files, user.Attached) { // what was said of them stands
		if p.show && len(notes) == 0 {
			notes = []string{"This message's pictures couldn't be shown to the model: Chimera couldn't read them in " + folder + "."}
		}
		if len(notes) > 0 && ctx.Err() == nil {
			gen.addNote(strings.Join(notes, " "))
		}
		return "", nil
	}
	files, note := describeAttachmentsWith(folder, files, a.engines.TextBudget(engine), ex)
	if note == user.FilesNote && len(files) == len(user.Attached) {
		changed := false
		for i := range files {
			changed = changed || files[i] != user.Attached[i]
		}
		if !changed {
			if len(notes) > 0 {
				gen.addNote(strings.Join(notes, " ")) // after the message's own (its /names'), not in their place
			}
			return "", nil
		}
	}
	_, _ = a.sessions.Update(gen.sessionID, func(s *Session) {
		for i := range s.Messages {
			if s.Messages[i].GenID == gen.id && i > 0 && s.Messages[i-1].Role == "user" {
				s.Messages[i-1].Attached, s.Messages[i-1].FilesNote = files, note
			}
		}
	})
	gen.emit(genEvent{Type: "attached"})
	if len(notes) > 0 {
		gen.addNote(strings.Join(notes, " "))
	}
	return note, files
}

// addTurntables renders the turntables of a message's 3D models (the first
// turnMaxModels, in the list's order) and adds their frames to its files.
func (a *App) addTurntables(ctx context.Context, folder string, files []AttachedFile, free func(), status func(string, float64)) ([]AttachedFile, []string) {
	var models []int
	for i, f := range files {
		if turnable(f) {
			models = append(models, i)
		}
	}
	if len(models) == 0 {
		return files, nil
	}
	sort.SliceStable(models, func(i, j int) bool { return natLess(files[models[i]].Path, files[models[j]].Path) })
	blender, why := a.turntableBlender()
	if why != "" {
		return files, []string{"No turntables: " + why + "."}
	}
	var notes []string
	if len(models) > turnMaxModels {
		notes = append(notes, fmt.Sprintf("Turntables were made of the first %d of its %d 3D models (one message gets up to %d).", turnMaxModels, len(models), turnMaxModels))
		models = models[:turnMaxModels]
	}
	select { // one turntable at a time on this computer
	case turnOne <- struct{}{}:
	default:
		status("Waiting for another chat's turntable to finish…", 0)
		select {
		case turnOne <- struct{}{}:
		case <-ctx.Done():
			return files, notes
		}
	}
	defer func() { <-turnOne }()
	also := make([]string, 0, len(files))
	at := map[string]int{}
	for i, f := range files {
		also = append(also, f.Path)
		at[strings.ToLower(f.Path)] = i
	}
	var failed []string
	for n, i := range models {
		m := files[i]
		if strings.EqualFold(path.Ext(m.Path), ".fbx") && !isBinaryFBX(folder, m.Path) {
			files[i].NoTurn = "Blender can't read a text (ASCII) FBX; save it as a binary FBX or as glTF"
			failed = append(failed, fmt.Sprintf("%s (%s)", m.Path, files[i].NoTurn))
			continue
		}
		name := path.Base(m.Path)
		res, err := renderTurntable(ctx, blender, a.turnCache(), folder, m.Path, also, defaultTurn(), func(p turnProgress) {
			if free != nil {
				free() // a turntable not made before: Blender is about to start (the first progress comes after the reuse check)
			}
			part := 0.0
			if p.Total > 0 {
				part = float64(p.Done) / float64(p.Total)
			}
			status(turnStatus(name, p, n+1, len(models)), (float64(n)+part)/float64(len(models)))
		})
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			files[i].NoTurn = err.Error()
			failed = append(failed, fmt.Sprintf("%s (%s)", m.Path, strings.TrimSuffix(err.Error(), ".")))
			continue
		}
		files[i].Turntable, files[i].NoTurn = res.Dir, ""
		for _, p := range append(append([]string(nil), res.Frames...), res.Poster) {
			var size int64
			if full, err := insideFolder(folder, p); err == nil {
				if st, err := os.Stat(full); err == nil {
					size = st.Size()
				}
			}
			af := AttachedFile{Path: p, Bytes: size, Kind: "picture", Made: "turntable", From: m.Path}
			if j, ok := at[strings.ToLower(p)]; ok {
				af.Name = files[j].Name
				files[j] = af // attached again (the folder had it from before): it's the turntable's frame
				continue
			}
			at[strings.ToLower(p)] = len(files)
			files = append(files, af)
		}
	}
	switch {
	case len(failed) == 1:
		notes = append(notes, "No turntable of "+failed[0]+".")
	case len(failed) > 1 && len(failed) <= 3:
		notes = append(notes, "No turntables of "+strings.Join(failed, ", ")+".")
	case len(failed) > 3:
		notes = append(notes, fmt.Sprintf("%d of the 3D models couldn't be turned: what the model was told says why for each.", len(failed)))
	}
	return files, notes
}

// addWebGLBs saves a message's OBJ, FBX, STL and PLY models as GLBs for web pages (the
// first webMaxModels, in the list's order) and adds them to its files.
func (a *App) addWebGLBs(ctx context.Context, folder string, files []AttachedFile, status func(string, float64)) ([]AttachedFile, []string) {
	var models []int
	for i, f := range files {
		if webable(f) {
			models = append(models, i)
		}
	}
	if len(models) == 0 {
		return files, nil
	}
	sort.SliceStable(models, func(i, j int) bool { return natLess(files[models[i]].Path, files[models[j]].Path) })
	blender, why := a.turntableBlender()
	if why != "" {
		return files, []string{"No GLBs for web pages: " + why + "."}
	}
	var notes []string
	if len(models) > webMaxModels {
		notes = append(notes, fmt.Sprintf("GLBs for web pages were made of the first %d of its %d models (one message gets up to %d).", webMaxModels, len(models), webMaxModels))
		models = models[:webMaxModels]
	}
	select { // one Blender at a time on this computer
	case turnOne <- struct{}{}:
	default:
		status("Waiting for another chat's Blender to finish…", 0)
		select {
		case turnOne <- struct{}{}:
		case <-ctx.Done():
			return files, notes
		}
	}
	defer func() { <-turnOne }()
	also := make([]string, 0, len(files))
	at := map[string]int{}
	for i, f := range files {
		also = append(also, f.Path)
		at[strings.ToLower(f.Path)] = i
	}
	var failed []string
	for n, i := range models {
		m := files[i]
		if strings.EqualFold(path.Ext(m.Path), ".fbx") && !isBinaryFBX(folder, m.Path) {
			files[i].NoGLB = "Blender can't read a text (ASCII) FBX; save it as a binary FBX or as glTF"
			failed = append(failed, fmt.Sprintf("%s (%s)", m.Path, files[i].NoGLB))
			continue
		}
		status(fmt.Sprintf("Saving %s as a GLB for web pages (%d of %d)…", path.Base(m.Path), n+1, len(models)), float64(n)/float64(len(models)))
		rel, _, err := webGLB(ctx, blender, a.turnCache(), folder, m.Path, also)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			files[i].NoGLB = err.Error()
			failed = append(failed, fmt.Sprintf("%s (%s)", m.Path, strings.TrimSuffix(err.Error(), ".")))
			continue
		}
		files[i].GLB, files[i].NoGLB = rel, ""
		var size int64
		if full, err := insideFolder(folder, rel); err == nil {
			if st, err := os.Stat(full); err == nil {
				size = st.Size()
			}
		}
		g := AttachedFile{Path: rel, Bytes: size, Kind: "3d", Made: "glb", From: m.Path}
		if j, ok := at[strings.ToLower(rel)]; ok {
			g.Name = files[j].Name
			files[j] = g // attached again (the folder had it from before): it's the copy
			continue
		}
		at[strings.ToLower(rel)] = len(files)
		files = append(files, g)
	}
	switch {
	case len(failed) == 1:
		notes = append(notes, "No GLB for web pages of "+failed[0]+".")
	case len(failed) > 1 && len(failed) <= 3:
		notes = append(notes, "No GLBs for web pages of "+strings.Join(failed, ", ")+".")
	case len(failed) > 3:
		notes = append(notes, fmt.Sprintf("%d of the models couldn't be saved as GLBs for web pages: what the model was told says why for each.", len(failed)))
	}
	return files, notes
}

func isBinaryFBX(folder, rel string) bool {
	full, err := insideFolder(folder, rel)
	if err != nil {
		return false
	}
	return strings.HasPrefix(string(readHead(full, 32)), "Kaydara FBX Binary")
}

// pictureLines are a message's pictures, one per line of the list the model gets (a numbered
// run's first frame; not a turntable's poster, which is its frame 0 again), in the list's
// order as far as it goes, with every file's facts.
func pictureLines(folder string, files []AttachedFile) ([]int, []fileFacts) {
	facts := attachFacts(folder, files)
	lines := attachLines(files, facts, attachOrder(files))
	if len(lines) > attachListMax {
		lines = lines[:attachListMax] // the list stops there
	}
	var pics []int
	for _, l := range lines {
		f := files[l.idx]
		if facts[l.idx].Kind != "picture" || (f.Made == "turntable" && !l.seq) {
			continue
		}
		pics = append(pics, l.idx)
	}
	return pics, facts
}

// showPictures makes the copies of a message's pictures that an engine that sees is shown with
// it, into files[i].Seen: one per line of the list (pictureLines), in its order, the first
// showMax that can be shown (one that can't be read leaves its place to the next), each a copy
// kept with the chat (engineCopy). No vision model and nothing to wait for: it loads nothing.
// An SVG's code goes as text instead. The rest go by their facts, and the note says why
// (ex.NotShown).
func (a *App) showPictures(ctx context.Context, chat, engine, folder string, files []AttachedFile, ex *noteExtras, status func(string, float64)) []string {
	spec, _ := a.engines.Spec(engine)
	return a.showPicturesTo(ctx, chat, spec.Name, spec.visionMax(), folder, files, ex, status)
}

// showPicturesTo is showPictures for the model named to (or "the model", when the network picks
// it), each picture counted at most limit tokens of its window.
func (a *App) showPicturesTo(ctx context.Context, chat, to string, limit int, folder string, files []AttachedFile, ex *noteExtras, status func(string, float64)) []string {
	all, facts := pictureLines(folder, files)
	var pics []int
	for _, i := range all {
		if facts[i].Format != "SVG" && files[i].Seen.Sum == "" {
			pics = append(pics, i)
		}
	}
	if len(pics) == 0 {
		return nil
	}
	ex.ShownTo = to
	name := to
	if name == "" {
		name = "the model"
	}
	store := a.picturesOf(chat)
	sctx, cancel := context.WithTimeout(ctx, showTime)
	defer cancel()
	// The cap is on the pictures shown. When the time runs out (or the reply is stopped) at
	// pics[k], late is what the places still free would have taken, and over the rest.
	want := min(len(pics), showMax) // what the status line counts to
	shown, unread, late, over := 0, 0, 0, 0
	ranOut := func(k int) {
		late = min(len(pics)-k, showMax-shown)
		over = len(pics) - k - late
	}
	for k, i := range pics {
		if shown == showMax {
			over = len(pics) - k
			break
		}
		if sctx.Err() != nil {
			ranOut(k)
			break
		}
		status(fmt.Sprintf("Getting your pictures ready for %s: %d of %d…", name, shown+1, want), float64(shown)/float64(want))
		full, err := insideFolder(folder, files[i].Path)
		if err != nil {
			unread++
			continue
		}
		data, w, h, filled, err := engineCopy(sctx, full, facts[i])
		if err != nil {
			if sctx.Err() != nil {
				ranOut(k)
				break
			}
			unread++
			continue
		}
		p, err := store.keep(data, w, h, filled, limit)
		if err != nil {
			unread++
			continue
		}
		shown++
		p.N = shown // numbered as they go, so the ones made are 1 to shown whatever was left out
		files[i].Seen = p
	}
	var why []string
	if over > 0 { // only pictures the cap really left out
		why = append(why, fmt.Sprintf("a message shows up to %d", showMax))
	}
	if late > 0 && ctx.Err() == nil { // the minute ran out: a Stop isn't a reason to tell the model
		why = append(why, fmt.Sprintf("%s left when the time for them ran out", fmtNum(late)))
	}
	if unread > 0 {
		why = append(why, fmt.Sprintf("%s that can't be read here", fmtNum(unread)))
	}
	if late > 0 && ctx.Err() != nil {
		// A Stop cut some off: the other reasons would read as theirs too, so none is given (the
		// note says only that they weren't shown).
		why = nil
	}
	ex.NotShown = strings.Join(why, "; ")
	switch {
	case ctx.Err() != nil || shown == len(pics):
		return nil
	case shown == 0:
		return []string{fmt.Sprintf("No picture could be shown to %s (%s): they went with their facts.", name, ex.NotShown)}
	}
	return []string{fmt.Sprintf("Only %d of the %d pictures were shown to %s (%s); the rest went with their facts.", shown, len(pics), name, ex.NotShown)}
}

// describePictures has the vision model write what each picture shows (one per line
// of the list: a numbered run's first frame), into files[i].Shows. When words (the
// message's) ask for something made like what they show (asksForLikeness), the first
// pictures it can look at, as many as detailCount gives for the engine's window, are
// described in detail instead, into files[i].ShowsDetail too (Shows then sums it up),
// and the rest get their line as before.
func (a *App) describePictures(ctx context.Context, engine, folder, words string, files []AttachedFile, ex *noteExtras, free func(), status func(string, float64)) []string {
	all, facts := pictureLines(folder, files)
	detail := map[int]bool{} // the pictures to describe in detail
	if asksForLikeness(words) {
		n, rest := detailCount(a.engines.TextBudget(engine)), 0
		for _, i := range all {
			switch {
			case facts[i].Format == "SVG": // its code goes as text: nothing to look at
			case len(detail) < n:
				detail[i] = true
			default:
				rest++
			}
		}
		switch {
		case rest > 0 && n < describeDetailMax:
			ex.NotInDetail = fmt.Sprintf("%s's window has room for %d described in detail", a.engines.Name(engine), n)
		case rest > 0:
			ex.NotInDetail = fmt.Sprintf("a message gets up to %d described in detail", n)
		}
	}
	var pics []int
	for _, i := range all {
		if files[i].Shows == "" || (detail[i] && files[i].ShowsDetail == "") {
			pics = append(pics, i)
		}
	}
	if len(pics) == 0 {
		return nil
	}
	a.ollama.soon(ctx, func(string) {})
	m, ok := a.describeModel()
	if !ok {
		return nil // no vision model here: the note says only facts come
	}
	ex.DescribedBy = m.Name
	// Pictures this model has looked at before (by their bytes), the same way (a line, or in
	// detail), aren't looked at again.
	cache := seenCacheFor(a.dataDir)
	sums := map[int]string{}
	var fresh []int
	for _, i := range pics {
		if full, err := insideFolder(folder, files[i].Path); err == nil {
			sums[i] = fileSum(full)
		}
		if it, ok := cache.get(m.Name, sums[i], detail[i]); ok && sums[i] != "" {
			files[i].Shows, files[i].ShowsDetail = it.Line, it.Detail
			continue
		}
		fresh = append(fresh, i)
	}
	if pics = fresh; len(pics) == 0 {
		return nil
	}
	looks := false // a picture the vision model will look at (it's given no SVG)
	for _, i := range pics {
		looks = looks || facts[i].Format != "SVG"
	}
	if looks && free != nil {
		free()
	}
	defer cache.save()
	client := a.ollama.Client()
	loaded := false
	pctx, pcancel := context.WithTimeout(ctx, 5*time.Second)
	if ps, err := client.PS(pctx); err == nil {
		for _, x := range ps {
			loaded = loaded || normModel(x.Name) == normModel(m.Name)
		}
	}
	pcancel()
	// Beside any running engine (this chat's or another's) only memory that isn't the engine's counts.
	if looks && a.engines.AnyRunning() && !loaded {
		if ok, why := a.roomBesideEngines(m.SizeBytes); !ok {
			name := a.engines.RunningName(engine)
			ex.NotDescribed = fmt.Sprintf("%s was running, without room beside it for %s", name, m.Name)
			return []string{fmt.Sprintf("Pictures not described: %s was running and there wasn't room for %s beside it (%s).", name, m.Name, why)}
		}
	}
	// The time cap is for them all, those described in detail too (they come first, in the list's
	// order), and the status line's fraction counts one in detail as about three lines' time.
	dctx, cancel := context.WithTimeout(ctx, describeTime)
	defer cancel()
	todo := min(len(pics), describeMax)
	weight := func(i int) float64 {
		if detail[i] {
			return 3
		}
		return 1
	}
	var total, done float64
	for _, i := range pics[:todo] {
		total += weight(i)
	}
	var unread, wrong, late, plain int
	for n, i := range pics[:todo] {
		if dctx.Err() != nil {
			late = todo - n
			break
		}
		how := "Looking at your pictures"
		if detail[i] {
			how = "Describing your pictures in detail"
		}
		status(fmt.Sprintf("%s with %s: %d of %d…", how, m.Name, n+1, todo), done/total)
		done += weight(i)
		full, err := insideFolder(folder, files[i].Path)
		if err != nil {
			unread++
			continue
		}
		data, filled, tone, err := visionCopy(dctx, full, facts[i])
		if err != nil {
			unread++
			continue
		}
		if detail[i] {
			actx, acancel := context.WithTimeout(dctx, describeDetailEach)
			ans, err := askDescribeDetail(actx, client, m.Name, data, filled)
			acancel()
			if err == nil {
				files[i].Shows, files[i].ShowsDetail = detailLine(ans, tone), detailText(ans)
				if sums[i] != "" {
					cache.put(m.Name, sums[i], true, seenItem{Line: files[i].Shows, Detail: files[i].ShowsDetail})
				}
				continue
			}
			if dctx.Err() != nil {
				late = todo - n
				break
			}
			// Not in detail (its answer was cut off, say): its line instead, as any other picture gets.
			if it, ok := cache.get(m.Name, sums[i], false); ok && sums[i] != "" {
				files[i].Shows = it.Line
				plain++
				continue
			}
		}
		actx, acancel := context.WithTimeout(dctx, describeEach)
		ans, err := askDescribe(actx, client, m.Name, data, filled)
		acancel()
		if err != nil {
			if dctx.Err() != nil {
				late = todo - n
				break
			}
			wrong++
			continue
		}
		files[i].Shows = showsLine(ans, tone)
		if sums[i] != "" {
			cache.put(m.Name, sums[i], false, seenItem{Line: files[i].Shows})
		}
		if detail[i] {
			plain++
		}
	}
	// It goes again unless it was loaded before or something else is using it now.
	if !loaded && !a.ollamaBusy(m.Name) {
		uctx, ucancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = client.Unload(uctx, m.Name)
		ucancel()
	}
	var why []string
	if over := len(pics) - todo; over > 0 {
		why = append(why, fmt.Sprintf("%s over the %d a message gets looked at", fmtNum(over), describeMax))
	}
	if late > 0 && ctx.Err() == nil { // the minutes ran out: a Stop isn't a reason to tell the model
		why = append(why, fmt.Sprintf("%s left when the %d minutes for looking ran out", fmtNum(late), int(describeTime.Minutes())))
	}
	if unread > 0 {
		why = append(why, fmt.Sprintf("%s that can't be read here", fmtNum(unread)))
	}
	if wrong > 0 {
		why = append(why, fmt.Sprintf("%s %s couldn't answer about", fmtNum(wrong), m.Name))
	}
	ex.NotDescribed = strings.Join(why, "; ")
	var notes []string
	if ctx.Err() == nil && (late > 0 || wrong > 0) {
		notes = append(notes, fmt.Sprintf("Some pictures weren't described: %s.", ex.NotDescribed))
	}
	if plain > 0 {
		couldnt := fmt.Sprintf("%s %s couldn't describe in detail", fmtNum(plain), m.Name)
		if ex.NotInDetail != "" {
			couldnt = ex.NotInDetail + "; " + couldnt
		}
		ex.NotInDetail = couldnt
		what := "they show"
		if plain == 1 {
			what = "it shows"
		}
		notes = append(notes, fmt.Sprintf("%s couldn't describe %s in detail, so the model got only a line on what %s.", m.Name, countOf(plain, "picture", "pictures"), what))
	}
	return notes
}

// detailCount is how many of a message's pictures are described in detail for an engine whose
// attached text may take budget characters (TextBudget): describeDetailRoom each, at most
// describeDetailMax, and always one.
func detailCount(budget int) int {
	return max(1, min(describeDetailMax, budget/describeDetailRoom))
}
