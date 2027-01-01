package main

// make_assets and asset_status (tool set 5, Nov 30): an engine's model asks Chimera to
// make what a game needs (assets.go: rigged characters, weapons, vehicles, objects,
// plants, the ground and the sky) and goes on writing while it's made. The user's ask:
// have the other computers make the pictures and 3D shapes "while the main agent codes
// the game slowly on the SSD". make_assets answers at once with each file's path in the
// chat's folder and what it will hold, and the making starts in the background: on the
// other lending computers that have the Heads for it (this one leaves its pictures and
// 3D shapes to them while the engine writes, and rigs the characters, whose rig Head is
// its own), and here too once the engine waits for them or has answered. Each one is
// saved into the folder as soon as it's made, so a page check finds those that are
// ready; asset_status says how they're going, or waits for them. The reply is done only
// once everything it asked for is made (or Stop, which stops the making too).

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// engineAssetsWaitMax is the longest one asset_status call waits.
const engineAssetsWaitMax = 900

// engineAssets is what one engine reply asks Chimera to make.
type engineAssets struct {
	g      *GenManager
	gen    *generation
	sessID string
	detail string // the message's Detail (assets.go)
	scope  pluginScope
	sees   bool // the engine sees pictures in this reply: it's shown a page's (assets_picture.go)
	scene  bool // it's a scene full of things it asks for them for, not a game (assets_scene.go)
	// painting says what of it is a layer of the chat's painting (assets_layers_chat.go).
	painting painting

	waiting  atomic.Int32 // asset_status calls waiting for them: this computer helps too
	answered atomic.Bool  // the engine has answered: this computer helps too

	mu   sync.Mutex
	ctx  context.Context // the reply's: Stop ends the making (runEngine sets it)
	jobs []*engineAssetJob
	used assetBudget // what this reply's earlier make_assets calls took of the Detail

	style  string // how this reply's last call had a page's pictures painted: later ones match
	redone int    // pictures made again under their names, which the Detail doesn't count
	dry    bool   // its last call was turned down, since earlier ones had used up what a message may have made (ranDry)

	makers []makerNow // what other computers made for its earlier calls (helper_now.go)
}

// engineAssetJob is what one make_assets call started.
type engineAssetJob struct {
	t0    time.Time
	asks  []assetAsk        // what it kept of the call (within the Detail), in the order asked
	paths map[string]string // each one's path in the chat's folder
	root  string            // the chat's folder, links resolved
	run   *assetRun         // nil when everything came from the shelf
	over  chan struct{}     // closed once the making is over

	mu     sync.Mutex
	made   map[string]assetMade // by name, once it's saved in the folder
	failed map[string]string    // by name: why it wasn't made
	where  []string             // the computers that made them
	took   time.Duration
	seen   map[string]bool // by name: a page's pictures the engine has been shown (showNewPictures)

	told  []string // what was left out of the call, and why
	whole bool     // it's a whole painting in layers, or the first of one (assets_layers_chat.go)

	again   map[string]paintedBefore // by name: a page's pictures made again, and the ones they take the place of
	counted map[string]int           // by name: what the Detail counted, by its class (budgetClass)
}

// paintedBefore is a page's picture as this reply had it made before.
type paintedBefore struct {
	path string
	sum  [sha256.Size]byte
}

// newEngineAssets is what an engine reply with tool set 5 can ask Chimera to make.
func (g *GenManager) newEngineAssets(gen *generation, sessID string, req chatReq) *engineAssets {
	return &engineAssets{g: g, gen: gen, sessID: sessID, detail: detailOf(req.Detail), scope: req.pluginScope()}
}

// usedLocked is what this reply's earlier calls took of the Detail. One that came to nothing gives its place back, up
// to half of what the Detail allows: what can't be made isn't tried all night.
func (ea *engineAssets) usedLocked() assetBudget {
	used, full := ea.used.byClass(), budgetFor(ea.scene, ea.detail).byClass()
	var back [4]int
	for _, j := range ea.jobs {
		j.mu.Lock()
		for name, class := range j.counted {
			if j.failed[name] != "" {
				back[class]++
			}
		}
		j.mu.Unlock()
	}
	for i, n := range back {
		used[i] -= min(n, max(2, full[i]/2))
	}
	return budgetOf(used)
}

// ranDry says whether a reply's last calls were to make_assets and came to nothing for that reason alone: with a new allowance
// they'd be made. A reply that ended there goes on with one (ollama_goes_on.go).
func (ea *engineAssets) ranDry(rounds []ToolRound) bool {
	if ea == nil {
		return false
	}
	ea.mu.Lock()
	dry := ea.dry
	ea.mu.Unlock()
	for i := len(rounds) - 1; dry && i >= 0; i-- {
		if len(rounds[i].Calls) > 0 {
			return slices.ContainsFunc(rounds[i].Calls, func(c ToolCall) bool { return c.Name == "make_assets" && c.Error })
		}
	}
	return false
}

// allowAnew lets a reply have as much made again as one message may.
func (ea *engineAssets) allowAnew() {
	ea.mu.Lock()
	defer ea.mu.Unlock()
	ea.used, ea.redone, ea.dry = assetBudget{}, 0, false
	for _, j := range ea.jobs { // what came to nothing of those gives no place back any more
		j.mu.Lock()
		j.counted = nil
		j.mu.Unlock()
	}
}

// spare says whether this computer should leave its pictures and 3D shapes to the other
// computers: its engine is writing, and nothing waits on them yet.
func (ea *engineAssets) spare() bool { return ea.waiting.Load() == 0 && !ea.answered.Load() }

func (ea *engineAssets) wakeRuns() {
	ea.mu.Lock()
	jobs := append([]*engineAssetJob(nil), ea.jobs...)
	ea.mu.Unlock()
	for _, j := range jobs {
		if j.run != nil {
			j.run.wake()
		}
	}
}

// progress is the line under the reply that says how the making goes (a reply's own
// status line says what its engine is doing).
func (ea *engineAssets) progress(msg string, f float64) {
	if ea.gen != nil {
		ea.gen.emit(genEvent{Type: "assets", Reason: msg, Fraction: f})
	}
}

// tellMakers shows what the other computers are making, with what they made for this reply's earlier calls.
func (ea *engineAssets) tellMakers(now []makerNow) {
	if ea.gen == nil {
		return
	}
	ea.mu.Lock()
	before := ea.makers
	ea.mu.Unlock()
	ea.gen.emit(genEvent{Type: "makers", Makers: joinMakers(before, now)})
}

// assetsWords is what an engine is told with a skill that asks for models: its block
// is make_assets here, how many it may have made, who makes them, what the folder
// has and what's on the shelf (assetsWords' facts for an Ollama chat).
func (ts *toolSet) assetsWords() string {
	if ts.short && !ts.has("make_assets") {
		return noModelsLine // before set 17 the short wording had none (engine_tools_reach.go)
	}
	return engineAssetsWords(ts.app, ts.assets, ts.folder, ts.short)
}

// engineAssetsWords is assetsWords for an engine's chat: with read_skill, and with a skill
// called by /name, whose own notes say to write a block and stop (Dec 4 2026: Qwen3.8
// Flash Next did, in the Souls game test, and as Chimera reads that block only from a
// model with no tools, nothing was made and no game was written). waits: its make_assets
// comes back once they're made (engine_tools_reach.go).
func engineAssetsWords(a *App, ea *engineAssets, folder string, waits bool) string {
	if ea == nil || a == nil {
		return "[Chimera: this chat's tools can't ask Chimera for models (it started before make_assets), so build the models in code; the person can update the chat from its menu to have them made.]"
	}
	if ea.detail == "off" {
		return "[Chimera: this one is to be all in code, so make_assets makes nothing for it: build the models yourself.]"
	}
	if ea.painting.called || ea.painting.read {
		return a.layersWords(ea.detail, ea.scope, folder, true, waits)
	}
	if ea.scene {
		return a.sceneWords(ea.detail, ea.scope, folder, true)
	}
	picture, mesh, character, names := assetAbilities(a.assetMakers(ea.scope))
	if _, why := a.turntableBlender(); why != "" {
		mesh = false
	}
	ea.mu.Lock()
	used := ea.usedLocked()
	ea.mu.Unlock()
	b := budgetFor(ea.scene, ea.detail)
	var s strings.Builder
	fmt.Fprintf(&s, "[Chimera: this skill was written for models that ask with a ```%s or ```%s block and stop. You don't: call make_assets with that list (the same names, kinds, looks and sizes), "+
		"and it %s. %s it may make up to %s. "+
		"Use them as fully as the game can show (vehicles and objects as cover, plants, the ground, walls and sky make a real place); never more than that.",
		assetsFence, charactersFence, map[bool]string{true: "comes back with each file's path once they're made", false: "answers at once with each file's path while they're made"}[waits], capFirst(allowedBy(ea.detail)), budgetWords(b))
	if !waits {
		s.WriteString(" Only make_assets makes models, pictures and textures: ask_computer gets words back from another computer's chat model, which can't make them.")
	}
	if used != (assetBudget{}) {
		fmt.Fprintf(&s, " This reply has asked for %s already.", budgetWords(used))
	}
	if !character {
		s.WriteString(" No computer can make characters now, so don't ask for any.")
	}
	if !mesh {
		s.WriteString(" No 3D tool is online, so don't ask for weapons, vehicles or objects: build those in code.")
	}
	if !picture {
		s.WriteString(" No picture tool is online, so don't ask for plants, ground, walls or sky.")
	}
	if len(names) > 0 {
		fmt.Fprintf(&s, " Chimera makes them on %s.", andList(names))
	}
	if have := assetsInFolder(folder); len(have) > 0 {
		fmt.Fprintf(&s, " This chat's folder already has %s: use those by their paths, and ask only for new ones.", andList(have))
	} else {
		s.WriteString(" This chat has no models yet, so ask for every one the game will use, in one call.")
	}
	if a.shelf != nil {
		if items := a.shelf.List(); len(items) > 0 {
			fmt.Fprintf(&s, " Chimera's shelf holds models made in other chats. They aren't in this chat's folder: to use one, give its id as \"shelf\" in its entry, and it's copied in without being made again or counted.\n%s\n", shelfLines(items))
		}
	}
	if waits {
		s.WriteString(" Then write the game with them.]")
		return s.String()
	}
	s.WriteString(" Then write the game while they're made, and call asset_status with wait_seconds before you check the page.]")
	return s.String()
}

// assetsFromArgs reads make_assets' list: {"assets": [...]}, a bare list, an object of
// kinds, or any of them written as a string.
func assetsFromArgs(raw json.RawMessage) ([]assetAsk, error) {
	b := []byte(strings.TrimSpace(string(raw)))
	var s string
	if len(b) > 0 && b[0] == '"' && json.Unmarshal(b, &s) == nil {
		b = []byte(strings.TrimSpace(s))
	}
	const want = `make_assets needs a list like {"assets": [{"name": "rifle", "kind": "weapon", "look": "a black assault rifle with a scope", "size": 0.9}]}: each with a name, a kind (character, weapon, vehicle, object, plant, ground, wall or sky) and a look.`
	if len(b) == 0 || string(b) == "null" {
		return nil, errors.New(want)
	}
	entries, ok := assetEntries(b)
	if !ok {
		return nil, errors.New(want)
	}
	asks := assetsFrom(entries)
	if len(asks) == 0 {
		return nil, errors.New(want)
	}
	return asks, nil
}

func (ts *toolSet) makeAssets(a toolArgs) (string, string, bool) {
	ea := ts.assets
	if ea == nil || ts.app == nil {
		return "Chimera can't make assets in this reply.", "Asked for assets it can't have here", true
	}
	asks, err := assetsFromArgs(a.Assets)
	if err != nil {
		want := err.Error()
		if ts.set >= toolSetSite { // the sets before have no pictures for a page
			want = strings.Replace(want, "a kind (character, ", "a kind (picture, character, ", 1)
		}
		return want, "Couldn't read what it asked make_assets for", true
	}
	ea.styled(asks, capRunes(strings.Join(strings.Fields(cleanNoteText(a.Style, false)), " "), pictureStyleMax))
	if ea.detail == "off" {
		return "This one is to be all in code, so Chimera makes nothing for it: build its models yourself (shapes and boxes).", "Asked for assets for something that's to be all in code", true
	}
	if ts.folder == "" && ts.makeFolder != nil {
		folder, err := ts.makeFolder()
		if err != nil {
			return fmt.Sprintf("This chat has no folder, and Chimera couldn't make one for it (%v), so nothing can be made: build the models in code.", err),
				"Couldn't make the assets: the chat has no folder", true
		}
		ts.folder = folder
	}
	if ts.folder == "" {
		return "This chat has no folder to put them in, so nothing can be made: build the models in code.", "Couldn't make the assets: the chat has no folder", true
	}
	return ea.start(asks, ts.folder)
}

// styled gives a page's pictures the style of their call, or that of the reply's call before it, unless one says
// its own.
func (ea *engineAssets) styled(asks []assetAsk, style string) {
	ea.mu.Lock()
	defer ea.mu.Unlock()
	if style != "" {
		ea.style = style
	}
	for i, a := range asks {
		if isPicture(a) && a.Style == "" && (style != "" || !styleRe.MatchString(a.Look)) {
			asks[i].Style = ea.style
		}
	}
}

// before is which of a call's pictures this reply had made already, by name: one that came out wrong is asked for
// again under its name and takes the old one's place, so no page has to change. Up to half as many as the Detail
// allows don't count toward it.
func (ea *engineAssets) before(asks []assetAsk) map[string]paintedBefore {
	ea.mu.Lock()
	defer ea.mu.Unlock()
	out := map[string]paintedBefore{}
	for _, a := range asks {
		if !isPicture(a) || ea.redone+len(out) >= max(2, budgetFor(ea.scene, ea.detail).Pictures/2) {
			continue
		}
		for _, j := range ea.jobs {
			j.mu.Lock()
			if m, ok := j.made[a.Name]; ok && isPicture(m.assetAsk) {
				out[a.Name] = paintedBefore{m.Path, sha256.Sum256(m.Data)}
			}
			j.mu.Unlock()
		}
	}
	return out
}

// canPaint is how many more pictures for a page this reply can have made: none with Detail off, or with no
// picture tool online.
func (ea *engineAssets) canPaint() int {
	if ea == nil || ea.g == nil {
		return 0
	}
	ea.mu.Lock()
	used := ea.usedLocked().Pictures
	ea.mu.Unlock()
	n := budgetFor(ea.scene, ea.detail).Pictures - used
	if n <= 0 {
		return 0
	}
	if picture, _, _, _ := assetAbilities(ea.g.app.assetMakers(ea.scope)); !picture {
		return 0
	}
	return n
}

// start begins making what one make_assets call asks for, and says where each file
// will be. It doesn't wait for any of them.
func (ea *engineAssets) start(asks []assetAsk, folder string) (string, string, bool) {
	app := ea.g.app
	asks, layers, whole := ea.layered(asks) // assets_layers_chat.go
	if ea.scene {
		asks = app.forAScene(asks)
	}
	ea.mu.Lock()
	ctx, used, earlier := ea.ctx, ea.usedLocked().byClass(), len(ea.jobs)
	ea.mu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	full := budgetFor(ea.scene, ea.detail)
	if layers > 0 { // a scene has no pictures of its own
		full.Pictures = budgetFor(false, ea.detail).Pictures
	}
	left := full.byClass()
	for i := range left {
		left[i] = max(0, left[i]-used[i])
	}
	if layers > 0 && layers == len(asks) {
		left[budgetClass(kindPicture)] = min(left[budgetClass(kindPicture)], layersMost)
	}
	hits := map[string]shelfItem{}
	if app.shelf != nil {
		for _, a := range asks {
			if it, ok := app.shelf.Find(a); ok {
				hits[a.Name] = it
			}
		}
	}
	again := ea.before(asks)
	kept, cut := withinBudget(asks, budgetOf(left), func(a assetAsk) bool { _, shelf := hits[a.Name]; _, redo := again[a.Name]; return shelf || redo })
	dry := false
	if len(kept) == 0 && earlier > 0 {
		anew, _ := withinBudget(asks, full, nil)
		dry = len(anew) > 0
	}
	ea.mu.Lock()
	ea.dry = dry
	ea.mu.Unlock()
	var told []string
	if cut != "" {
		if earlier > 0 {
			cut = strings.TrimSuffix(cut, ".") + ", after what this reply's earlier make_assets took."
		}
		told = append(told, cut)
	}
	if whole {
		inDepth(kept)
	}

	if n := len(slices.DeleteFunc(slices.Clone(kept), func(a assetAsk) bool { return !isPicture(a) || a.Style != "" || styleRe.MatchString(a.Look) })); n > 1 {
		told = append(told, "The pictures came without a style, so they may not look like one set: give style with the next ones.")
	}

	// What can't be made now is said at once, so the game isn't planned around it.
	blender, blenderWhy := app.turntableBlender()
	makers := app.assetMakers(ea.scope)
	picture, mesh, character, _ := assetAbilities(makers)
	var pose []byte
	var rig characterFacts
	poseWhy := "the rigging tool isn't ready on this computer"
	if slices.ContainsFunc(kept, func(a assetAsk) bool { _, shelf := hits[a.Name]; return a.Kind == kindCharacter && !shelf }) {
		if id := app.rigHead(); id != "" {
			if p := app.tools.Plugin(id); p != nil {
				pose, poseWhy = rigPose(p)
				rig, _ = rigTemplateFacts(p)
			}
		}
	}
	failed := map[string]string{}
	looks := sync.OnceValue(func() bool { return app.couldLook(ea.scope) })
	var toMake []assetAsk
	for _, a := range kept {
		if _, ok := hits[a.Name]; ok {
			continue
		}
		why := ""
		switch {
		case a.Kind == kindCharacter && pose == nil:
			why = poseWhy
		case a.Kind == kindCharacter && !character:
			why = "no computer can make characters now"
		case budgetClass(a.Kind) == 1 && blender == "":
			why = blenderWhy
		case budgetClass(a.Kind) == 1 && !mesh:
			why = "no 3D tool is online"
		case budgetClass(a.Kind) >= 2 && !picture:
			why = "no picture tool is online"
		case namesChild(a.Look) && !looks(): // it would be drawn, and then not used (pictures_children.go)
			why = childCantLook
		}
		if why != "" {
			failed[a.Name] = why
			continue
		}
		toMake = append(toMake, a)
	}
	if len(toMake) == 0 && len(hits) == 0 {
		var b strings.Builder
		b.WriteString("Nothing was made")
		for _, a := range kept {
			fmt.Fprintf(&b, "; %q: %s", a.Name, failed[a.Name])
		}
		switch {
		case slices.ContainsFunc(kept, func(a assetAsk) bool { return failed[a.Name] == childCantLook }):
			b.WriteString(".")
		case allPictures(asks):
			b.WriteString(". Go on without them.")
		default:
			b.WriteString(". Build those models in code instead.")
		}
		for _, t := range told {
			b.WriteString(" " + t)
		}
		return b.String(), "Asked for assets that can't be made now", true
	}
	root, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return "Nothing can be made: this chat's folder can't be opened. Build the models in code.", "Couldn't make the assets: the folder can't be opened", true
	}

	job := &engineAssetJob{t0: time.Now(), paths: map[string]string{}, root: root, over: make(chan struct{}),
		made: map[string]assetMade{}, failed: failed, told: told, again: again, counted: map[string]int{}, whole: whole}
	taken := map[string]bool{}
	for _, a := range kept {
		job.asks = append(job.asks, a)
		if failed[a.Name] != "" {
			continue
		}
		if it, ok := hits[a.Name]; ok { // from the shelf: in the folder at once
			m, err := ea.fromShelf(a, it, root)
			if err != nil {
				job.failed[a.Name] = err.Error()
				continue
			}
			job.paths[a.Name], job.made[a.Name] = m.Path, m
			taken[strings.ToLower(m.Path)] = true
			continue
		}
		p := again[a.Name].path
		if p == "" {
			p = freeAssetPath(root, ea.place(a), taken)
		}
		job.paths[a.Name] = p
		taken[strings.ToLower(p)] = true
	}
	var spent [4]int
	redone := 0
	for _, a := range toMake {
		if _, ok := again[a.Name]; ok {
			redone++
			continue
		}
		job.counted[a.Name] = budgetClass(a.Kind)
		spent[budgetClass(a.Kind)]++
	}
	ea.mu.Lock()
	ea.jobs = append(ea.jobs, job)
	ea.redone += redone
	took := ea.used.byClass()
	for i := range took {
		took[i] += spent[i]
	}
	ea.used = budgetOf(took)
	ea.mu.Unlock()

	if len(toMake) == 0 {
		close(job.over)
	} else {
		run := &assetRun{run: app.assetStep, makers: makers, blender: blender, pose: pose, taken: app.cardTaken,
			finish: func(ctx context.Context, mesh, photo []byte, fj finishJob, line func(string)) ([]byte, finishFacts, error) {
				return app.finishAsset(ctx, blender, mesh, photo, fj, line)
			},
			progress: ea.progress, spare: ea.spare, roomy: app.roomForMaterials, tell: ea.tellMakers,
			onDone: func(j *assetJob) { ea.save(job, j.made) }}
		app.looksFor(run, ea.scope)
		app.coversFor(run, ea.scope)
		run.setup()
		job.run = run
		go ea.make(ctx, job, toMake)
	}
	return ea.plan(job, toMake, makers, rig, told), "Asked Chimera for " + assetCount(kept), false
}

// assetCount is "3 assets", or "3 pictures" when that's all they are.
func assetCount(asks []assetAsk) string {
	if allPictures(asks) {
		return plural(len(asks), "picture")
	}
	return plural(len(asks), "asset")
}

// make makes one call's assets, one set at a time on the computer (each step takes
// most of a GPU).
func (ea *engineAssets) make(ctx context.Context, job *engineAssetJob, asks []assetAsk) {
	defer close(job.over)
	app := ea.g.app
	select {
	case app.charactersTurn <- struct{}{}:
	default:
		ea.progress("Waiting for other things being made first…", 0)
		select {
		case app.charactersTurn <- struct{}{}:
		case <-ctx.Done():
			return
		}
	}
	defer func() { <-app.charactersTurn }()
	jobs := job.run.Make(ctx, asks)
	made := job.run.makersOver()
	ea.mu.Lock()
	ea.makers = joinMakers(ea.makers, made)
	ea.mu.Unlock()
	job.mu.Lock()
	defer job.mu.Unlock()
	for _, j := range jobs {
		if j.err != nil && !errors.Is(j.err, context.Canceled) && job.failed[j.made.Name] == "" {
			log.Printf("assets: %s failed: %v", j.made.Name, j.err)
			job.failed[j.made.Name] = j.err.Error()
		}
		for _, w := range j.where {
			if !slices.Contains(job.where, w) {
				job.where = append(job.where, w)
			}
		}
	}
	job.took = time.Since(job.t0)
}

// save puts an asset that's just been made into the chat's folder at its path, on the
// shelf, and on the reply, where the chat shows it.
func (ea *engineAssets) save(job *engineAssetJob, m assetMade) {
	app := ea.g.app
	if app.shelf != nil && m.Kind != kindPicture { // a page's picture is that page's own
		if it, err := app.shelf.Add(m); err != nil {
			log.Printf("assets: %s isn't on the shelf: %v", m.Name, err)
		} else {
			m.ShelfID = it.ID
		}
	}
	job.mu.Lock()
	planned := job.paths[m.Name]
	was, redo := job.again[m.Name]
	job.mu.Unlock()
	rel, err := "", error(nil)
	if redo {
		rel, err = saveInPlace(job.root, planned, m.Data, was.sum)
	} else {
		rel, err = saveAssetAt(job.root, planned, m.Data, m.Also...)
	}
	job.mu.Lock()
	if err != nil {
		job.failed[m.Name] = "it couldn't be saved: " + err.Error()
		job.mu.Unlock()
		return
	}
	m.Path = rel
	job.paths[m.Name], job.made[m.Name] = rel, m
	job.mu.Unlock()
	if redo { // the one before it is gone
		ea.mu.Lock()
		for _, j := range ea.jobs {
			if j != job {
				j.mu.Lock()
				j.asks = slices.DeleteFunc(j.asks, func(a assetAsk) bool { return a.Name == m.Name && j.made[a.Name].Path == rel })
				j.mu.Unlock()
			}
		}
		ea.mu.Unlock()
	}
	ea.keepFiles(m)
}

// fromShelf copies one made before into the chat's folder.
// place is where an asset goes in the chat's folder.
func (ea *engineAssets) place(a assetAsk) string {
	if ea.scene {
		return scenePath(a)
	}
	return assetPath(a)
}

func (ea *engineAssets) fromShelf(a assetAsk, it shelfItem, root string) (assetMade, error) {
	data, thumb, err := ea.g.app.shelf.Use(it)
	if err != nil {
		return assetMade{}, fmt.Errorf("it couldn't be taken from the shelf: %w", err)
	}
	also, err := ea.g.app.shelf.With(it)
	if err != nil {
		return assetMade{}, fmt.Errorf("it couldn't be taken from the shelf: %w", err)
	}
	m, err := offShelf(a, it, data, thumb, also...)
	if err != nil {
		return assetMade{}, err
	}
	m = ea.g.app.inMaterial(m, a.Material)
	rel, err := saveAsset(root, ea.place(m.assetAsk), m.Data, m.Also...)
	if err != nil {
		return assetMade{}, fmt.Errorf("it couldn't be saved: %w", err)
	}
	m.Path = rel
	ea.keepFiles(m)
	return m, nil
}

// keepFiles puts an asset, the drawing it was built from and a character's pose sheet
// on the reply.
func (ea *engineAssets) keepFiles(m assetMade) {
	if ea.gen == nil {
		return
	}
	ext := path.Ext(m.Path)
	type file struct {
		name, mime string
		data       []byte
	}
	files := []file{{m.Name + ext, m.MIME, m.Data}}
	if ext != ".png" && m.Picture != nil && m.Kind != kindPicture && !isSurface(m.Kind) {
		files = append(files, file{m.Name + "-drawing.png", "image/png", m.Picture})
	}
	if m.Poses != nil {
		files = append(files, file{m.Name + "-poses.png", "image/png", m.Poses})
	}
	for _, f := range files {
		sf, err := ea.g.app.sessions.SaveFile(ea.sessID, f.name, f.mime, f.data)
		if err != nil {
			ea.gen.addNote("Couldn't keep " + f.name + " with the chat: " + err.Error())
			continue
		}
		if f.name == m.Name+ext {
			sf.Path, sf.Layer = m.Path, m.kept() // the game's copy, which an edit by hand writes too (edit3d.go)
		}
		ea.gen.emit(genEvent{Type: "file", File: &sf})
	}
}

// freeAssetPath is where an asset will be saved: its own name, or numbered when the
// folder has another file of that name or this call gave it to another asset.
func freeAssetPath(root, rel string, taken map[string]bool) string {
	ext := path.Ext(rel)
	stem := strings.TrimSuffix(rel, ext)
	for n := 1; n < 100; n++ {
		try := rel
		if n > 1 {
			try = fmt.Sprintf("%s-%d%s", stem, n, ext)
		}
		if taken[strings.ToLower(try)] {
			continue
		}
		if dst, err := saveTarget(root, try, false); err == nil {
			if _, err := os.Lstat(dst); err == nil {
				continue
			}
		}
		return try
	}
	return rel
}

// saveAssetAt writes an asset at the path it was given, unless another file has come
// there meanwhile; then it's numbered (saveAsset).
func saveAssetAt(root, rel string, data []byte, also ...assetFile) (string, error) {
	return saveAsset(root, rel, data, also...)
}

// saveInPlace writes a picture made again over the one before it, unless that has changed since; then it's numbered.
func saveInPlace(root, rel string, data []byte, was [sha256.Size]byte) (string, error) {
	if dst, err := saveTarget(root, rel, true); err == nil {
		if b, err := readReal(dst); err == nil && sha256.Sum256(b) == was {
			return rel, writeReal(dst, data, 0o644)
		}
	}
	return saveAssetAt(root, rel, data)
}

// rigTemplateFacts is what a rig Head's characters will be, from its template beside
// its pose picture: the height and the animations, in their order.
func rigTemplateFacts(p *installedPlugin) (characterFacts, bool) {
	var f characterFacts
	if p == nil || p.Manifest.PosePicture == "" {
		return f, false
	}
	b, err := os.ReadFile(filepath.Join(p.Dir, filepath.Dir(filepath.FromSlash(p.Manifest.PosePicture)), "template.json"))
	if err != nil || len(b) > 4<<20 {
		return f, false
	}
	var t struct {
		Lo, Hi []float64
		FPS    float64 `json:"fps"`
		Clips  json.RawMessage
	}
	if json.Unmarshal(b, &t) != nil {
		return f, false
	}
	if len(t.Lo) == 3 && len(t.Hi) == 3 && t.Hi[2] > t.Lo[2] { // Blender's +Z is up
		f.Height = t.Hi[2] - t.Lo[2]
	}
	fps := t.FPS
	if fps <= 0 {
		fps = 24
	}
	dec := json.NewDecoder(strings.NewReader(string(t.Clips)))
	if tok, err := dec.Token(); err == nil && tok == json.Delim('{') {
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				break
			}
			var frames float64
			if dec.Decode(&frames) != nil {
				break
			}
			if name, ok := k.(string); ok && name != "" {
				f.Clips = append(f.Clips, fmt.Sprintf("%s %.2f s", name, math.Max(0, frames-1)/fps))
			}
		}
	}
	return f, f.Height > 0 || len(f.Clips) > 0
}

// plan is what make_assets answers: where each file will be and what it will hold, and
// how to go on meanwhile.
func (ea *engineAssets) plan(job *engineAssetJob, toMake []assetAsk, makers []assetMaker, rig characterFacts, told []string) string {
	var b strings.Builder
	job.mu.Lock()
	defer job.mu.Unlock()
	reused := 0
	for _, a := range job.asks {
		if job.made[a.Name].Reused {
			reused++
		}
	}
	switch {
	case len(toMake) > 0 && reused > 0:
		fmt.Fprintf(&b, "Chimera is making %s %s and took %s from the shelf.", assetCount(toMake), makersWords(toMake, makers, ea.spare()), plural(reused, "more"))
	case len(toMake) > 0:
		fmt.Fprintf(&b, "Chimera is making %s %s.", assetCount(toMake), makersWords(toMake, makers, ea.spare()))
	default:
		fmt.Fprintf(&b, "Chimera took %s from the shelf: they're in the folder now.", plural(reused, "asset"))
	}
	pics := allPictures(job.asks)
	b.WriteString(" Each is saved into this chat's folder as soon as it's ready, at these paths, which your page loads them by")
	if pics {
		b.WriteString(".")
	} else if ea.scene {
		b.WriteString(" (things with the kit's `glb()`, grounds and walls with its `surface()`), each at its real size, in metres. Build none of them a second time in code.")
	} else {
		b.WriteString(" (models with three.js's GLTFLoader, pictures with TextureLoader, set colorSpace = THREE.SRGBColorSpace). Sizes are in metres; +Y is up.")
	}
	kinds := map[string]bool{}
	for _, a := range job.asks {
		if why, ok := job.failed[a.Name]; ok {
			instead := map[bool]string{true: " Go on without it.", false: " Build it in code."}[a.Kind == kindPicture]
			if why == childCantLook { // which says what to do
				instead = ""
			}
			fmt.Fprintf(&b, "\n- %q (%s) won't be made: %s.%s", a.Name, a.Kind, why, instead)
			continue
		}
		kinds[a.Kind] = true
		if m, ok := job.made[a.Name]; ok {
			b.WriteString("\n- " + ea.lineOf(m) + " Ready now, from the shelf.")
			continue
		}
		b.WriteString("\n- " + ticked(plannedLine(a, job.paths[a.Name], rig), job.paths[a.Name]))
		if _, ok := job.again[a.Name]; ok {
			b.WriteString(" It takes the place of the one there.")
		}
	}
	for _, t := range told {
		b.WriteString("\n" + t)
	}
	if kinds[kindCharacter] && kinds[kindWeapon] {
		b.WriteString("\nTo put a weapon in a character's hand: clone it, add it to hand_r, and set its world rotation so its +Z points the way the character faces while aiming (keep that local rotation).")
	}
	if ea.scene {
		b.WriteString("\n\n" + sceneHow)
	} else {
		b.WriteString(surfacesSaid(kinds))
	}
	if len(toMake) > 0 && slices.ContainsFunc(job.asks, func(a assetAsk) bool { return a.Layer != "" }) { // assets_layers_chat.go
		b.WriteString("\nThey aren't in the folder yet: each takes about half a minute, and the computers make several at once. Call asset_status with wait_seconds now: it gives you the layers as the page's list takes them, with what's measured in each. Write the page after that.")
	} else if pics && len(toMake) > 0 {
		b.WriteString("\nThey aren't in the folder yet: each takes about half a minute, and the computers make several at once. Go on with the page meanwhile, against these paths. " +
			"Then call asset_status with wait_seconds before you check the page")
		if ea.sees {
			b.WriteString(": it shows you all of them at once, so you see whether one came out wrong")
		}
		b.WriteString(". Make the page cope with one that never comes: a colour behind it, and its alt text.")
	} else if len(toMake) > 0 && ea.scene {
		b.WriteString("\n\nThey aren't in the folder yet: a thing takes two to five minutes, a ground or a wall under three, a character about four, and the computers make several at once. Write the page now, against these paths, with the big things and the light. " +
			"Then call asset_status with wait_seconds (up to 900): it says how wide, how high and how deep each came out and where something can stand on it. Put the small ones on after that, and only then check the page with check_page: a file that isn't ready doesn't load.")
	} else if len(toMake) > 0 {
		b.WriteString("\nThey aren't in the folder yet: a character takes about 4 minutes, " + propTime(toMake, makers) +
			"Write the game now, against these paths. Then call asset_status with wait_seconds (up to 900) before you check the page with check_page: a file that isn't ready doesn't load. " +
			"Make the page cope with one that never comes (leave it out, or a plain shape in its place).")
	}
	return capResult(b.String())
}

// lineOf is what an engine hears of a thing that's made.
func (ea *engineAssets) lineOf(m assetMade) string {
	if ea.scene {
		return sceneLine(m)
	}
	return ticked(assetLine(m), m.Path)
}

// ticked is a line that begins with a file's path, with that in backticks: where it ends is plain then.
func ticked(line, rel string) string {
	if rest, ok := strings.CutPrefix(line, rel); ok && rel != "" {
		return "`" + rel + "`" + rest
	}
	return line
}

// makersWords says who makes them: what each other computer does (pictures, 3D shapes),
// and the rest here. On Nov 30 it said "the pictures and 3D shapes on FX2" when FX2
// could only make 3D shapes and this computer drew every picture.
func makersWords(toMake []assetAsk, makers []assetMaker, spare bool) string {
	painters := shapesByPainters(toMake, makers)
	var pics, shapes []string // the other computers that draw, and that make 3D shapes
	here := false
	for _, m := range makers {
		switch {
		case m.Looker:
		case m.Device == "":
			here = true
		default:
			if m.Image != "" || m.Draw != "" {
				pics = append(pics, m.Name)
			}
			if m.Mesh != "" && (m.Paints || !painters) {
				shapes = append(shapes, m.Name)
			}
		}
	}
	models := modelsCharacters(makers)
	if !slices.ContainsFunc(toMake, func(a assetAsk) bool { return budgetClass(a.Kind) == 1 || a.Kind == kindCharacter && models }) {
		shapes = nil // nothing 3D to make but characters, which are made and rigged here
	}
	var parts []string
	switch {
	case len(pics) > 0 && slices.Equal(pics, shapes):
		parts = append(parts, "the pictures and 3D shapes on "+andList(pics))
	default:
		if len(pics) > 0 {
			parts = append(parts, "the pictures on "+andList(pics))
		}
		if len(shapes) > 0 {
			parts = append(parts, "the 3D shapes on "+andList(shapes))
		}
	}
	if len(parts) == 0 {
		return "on this computer"
	}
	s := "(" + strings.Join(parts, " and ")
	if spare && here {
		s += " while you write here"
	}
	if allPictures(toMake) && (spare || !here) {
		return s + ")"
	}
	if slices.ContainsFunc(toMake, func(a assetAsk) bool { return a.Kind == kindCharacter }) {
		return s + "; the characters rigged and the rest on this computer)"
	}
	return s + "; the rest on this computer)"
}

// shapesByPainters says whether all the 3D props are left to the computers whose 3D Head paints well (paintersKeepUp).
func shapesByPainters(toMake []assetAsk, makers []assetMaker) bool {
	props, painters := 0, 0
	for _, a := range toMake {
		if budgetClass(a.Kind) == 1 {
			props++
		}
	}
	for _, m := range makers {
		if m.Paints && m.Mesh != "" {
			painters++
		}
	}
	return painters > 0 && props <= painters*(paintersAhead+1)
}

// propTime says how long a 3D prop and the rest take.
func propTime(toMake []assetAsk, makers []assetMaker) string {
	if shapesByPainters(toMake, makers) {
		return "a 3D prop about 3, one after the other, a plant, the ground or the sky under one. "
	}
	return "a 3D prop about 2, a plant, the ground or the sky under one, and the computers make several at once. "
}

// plannedLine is what one asset being made will be, from what was asked.
func plannedLine(a assetAsk, rel string, rig characterFacts) string {
	switch a.Kind {
	case kindPicture:
		wh := pictureShapes[shapeAsked(a.Shape)]
		return fmt.Sprintf("%s (picture %q): about %d × %d pixels.", rel, a.Name, wh[0], wh[1])
	case kindCharacter:
		h := rig.Height
		if h <= 0 {
			h = 1.8
		}
		s := fmt.Sprintf("%s (character %q: %s): rigged and painted, about %.1f m tall, standing on y = 0, facing +Z, nothing in its hands.", rel, a.Name, a.Look, h)
		if len(rig.Clips) > 0 {
			s += fmt.Sprintf(" Animations by name: %s. They play in place.", strings.Join(rig.Clips, ", "))
		}
		return s + " Its bones include hand_r and hand_l."
	case kindWeapon:
		return fmt.Sprintf("%s (weapon %q: %s): %.2f m long, the tip or muzzle pointing +Z, top +Y, its grip at the origin (asset_status says if it couldn't find the grip).", rel, a.Name, a.Look, a.Size)
	case kindVehicle:
		return fmt.Sprintf("%s (vehicle %q: %s): %.2f m long (z), front facing +Z, standing on y = 0 at the origin. Its wheels don't turn: it's scenery or cover.", rel, a.Name, a.Look, a.Size)
	case kindObject:
		return fmt.Sprintf("%s (object %q: %s): %.2f m on its longest side, facing +Z, standing on y = 0 at the origin.", rel, a.Name, a.Look, a.Size)
	case kindPlant:
		return fmt.Sprintf("%s (plant %q: %s): %.1f m tall, two crossed picture cards with alphaTest, standing on y = 0; only 8 triangles, so clone it freely.", rel, a.Name, a.Look, a.Size)
	case kindGround, kindWall:
		return surfaceLine(rel, a, a.Size)
	case kindSky:
		return fmt.Sprintf("%s (sky %q: %s): %s", rel, a.Name, a.Look, skyWords)
	}
	return rel
}

var stepWordsNow = map[string]string{"draw": "drawing it", "check": "checking its drawing for extra arms", "rig": "rigging it", "picture": "its picture", "surface": "its texture", "mesh": "its 3D shape",
	"look": "a look at its picture", "finish": "finishing it in Blender", "coat": "the material it's covered with"}

func (ts *toolSet) assetStatus(ctx context.Context, a toolArgs) (string, string, bool) {
	ea := ts.assets
	if ea == nil {
		return "Chimera can't make assets in this reply.", "Asked how assets were going here", true
	}
	ea.mu.Lock()
	jobs := append([]*engineAssetJob(nil), ea.jobs...)
	ea.mu.Unlock()
	if len(jobs) == 0 {
		return "Nothing has been asked for in this reply: call make_assets first.", "Asked how assets were going before asking for any", true
	}
	wait := time.Duration(math.Min(math.Max(float64(a.WaitSeconds), 0), engineAssetsWaitMax) * float64(time.Second))
	t0 := time.Now()
	ea.waitFor(ctx, jobs, wait)
	text, ready, all := ea.report(jobs, false)
	text += ts.showNewPictures(jobs)
	shown := fmt.Sprintf("Asked how the assets are going: %d of %d ready", ready, all)
	if waited := time.Since(t0); wait > 0 {
		shown = fmt.Sprintf("Waited %s for the assets: %d of %d ready", fmtDurShort(waited), ready, all)
	}
	return text, shown, false
}

// waitFor waits until these are made, or for as long as that at most. This computer helps with them meanwhile.
func (ea *engineAssets) waitFor(ctx context.Context, jobs []*engineAssetJob, most time.Duration) {
	if most <= 0 || jobsOver(jobs) {
		return
	}
	ea.waiting.Add(1)
	ea.wakeRuns()
	timer := time.NewTimer(most)
waiting:
	for _, j := range jobs {
		select {
		case <-j.over:
		case <-timer.C:
			break waiting
		case <-ctx.Done():
			break waiting
		}
	}
	timer.Stop()
	ea.waiting.Add(-1)
	ea.wakeRuns()
}

func jobsOver(jobs []*engineAssetJob) bool {
	for _, j := range jobs {
		select {
		case <-j.over:
		default:
			return false
		}
	}
	return true
}

// report says how each asset of this reply is going. waited: make_assets says it itself, having waited for them, in a
// chat that has no asset_status to ask with (engine_tools_reach.go).
func (ea *engineAssets) report(jobs []*engineAssetJob, waited bool) (text string, ready, all int) {
	var lines []string
	var failed []string
	being := 0
	kinds := map[string]bool{}
	for _, j := range jobs {
		states := map[string]assetState{}
		if j.run != nil {
			for _, s := range j.run.States() {
				states[s.Name] = s
			}
		}
		j.mu.Lock()
		for _, a := range j.asks {
			all++
			if m, ok := j.made[a.Name]; ok {
				ready++
				kinds[m.Kind] = true
				line := ea.lineOf(m)
				if m.Reused {
					line += " (From the shelf.)"
				}
				if m.Warning != "" {
					line += " Note: " + m.Warning
				}
				by := states[a.Name].Where // each says who made it: told them all at the end, a model guessed who made what
				if len(by) > 0 && !m.Reused {
					line += " Ready, made on " + andList(by) + "."
				} else {
					line += " Ready."
				}
				lines = append(lines, line)
				continue
			}
			if why, ok := j.failed[a.Name]; ok {
				failed = append(failed, fmt.Sprintf("%q (%s) wasn't made: %s.", a.Name, a.Kind, strings.TrimSuffix(why, ".")))
				continue
			}
			select {
			case <-j.over:
				failed = append(failed, fmt.Sprintf("%q (%s) wasn't made: it was stopped.", a.Name, a.Kind))
				continue
			default:
			}
			being++
			st := states[a.Name]
			now := "waiting for a computer"
			if st.Step != "" {
				now = stepWordsNow[st.Step] + " on " + st.On
			}
			lines = append(lines, fmt.Sprintf("`%s` (%s %q): being made, %d%% done: %s.", j.paths[a.Name], a.Kind, a.Name, int(math.Round(st.Part*100)), now))
		}
		j.mu.Unlock()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %s ready", ready, plural(all, "asset"))
	if being > 0 {
		fmt.Fprintf(&b, ", %d being made", being)
	}
	if len(failed) > 0 {
		fmt.Fprintf(&b, ", %d not made", len(failed))
	}
	b.WriteString(":")
	for _, l := range lines {
		b.WriteString("\n- " + l)
	}
	for _, f := range failed {
		b.WriteString("\n- " + f)
	}
	if being == 0 {
		b.WriteString(ea.layersNow(jobs)) // assets_layers_chat.go
	}
	if kinds[kindCharacter] && kinds[kindWeapon] {
		b.WriteString("\nTo put a weapon in a character's hand: clone it, add it to hand_r, and set its world rotation so its +Z points the way the character faces while aiming (keep that local rotation).")
	}
	if waited {
		for _, j := range jobs {
			for _, t := range j.told {
				b.WriteString("\n" + t)
			}
		}
		b.WriteString(madeHow(kinds, ready, being, len(failed)))
		return capResult(b.String()), ready, all
	}
	switch {
	case being > 0:
		b.WriteString("\nCall asset_status again with wait_seconds to wait for the rest; meanwhile a page that loads one that isn't ready won't find it.")
	case len(failed) > 0:
		b.WriteString("\nThe rest are in this chat's folder now: make the page work without the ones that weren't made, then check it with check_page.")
	default:
		b.WriteString("\nThey're all in this chat's folder now: check the page that loads them with check_page.")
	}
	return capResult(b.String()), ready, all
}

// settle waits, once the engine has answered (or failed), for what its reply asked
// for, and puts the line on the reply saying what was made and where. Stop stops it.
func (ea *engineAssets) settle(ctx context.Context, final genEvent) genEvent {
	ea.answered.Store(true)
	ea.wakeRuns() // this computer helps with the rest now
	ea.mu.Lock()
	jobs := append([]*engineAssetJob(nil), ea.jobs...)
	ea.mu.Unlock()
	if len(jobs) == 0 {
		return final
	}
	if !jobsOver(jobs) && ea.gen != nil {
		ea.gen.emit(genEvent{Type: "status", Reason: "Making the assets it asked for…"})
	}
	ea.gen.standBy(true) // its answer is written: whoever waits for the model needn't wait for these as well, which may take half an hour
	for _, j := range jobs {
		<-j.over // Stop ends the making too: its context is the reply's
	}
	ea.gen.standBy(false) // (what came of it may still be mended)
	var names, reused, where []string
	var made []assetMade
	var failed []string
	took := time.Duration(0)
	for _, j := range jobs {
		j.mu.Lock()
		for _, a := range j.asks {
			if m, ok := j.made[a.Name]; ok {
				made = append(made, m)
				if m.Reused {
					reused = append(reused, m.Name)
				} else {
					names = append(names, m.Name)
				}
			} else if why, ok := j.failed[a.Name]; ok {
				failed = append(failed, fmt.Sprintf("%q couldn't be made: %s", a.Name, why))
			}
		}
		for _, w := range j.where {
			if !slices.Contains(where, w) {
				where = append(where, w)
			}
		}
		took = max(took, j.took)
		j.mu.Unlock()
	}
	ea.progress("", 0)
	if ea.gen != nil {
		if len(made) > 0 {
			ea.gen.addNote(madeNote(names, reused, where, took, made))
		}
		for _, f := range failed {
			ea.gen.addNote(strings.TrimSuffix(f, ".") + ".")
		}
	}
	if ctx.Err() != nil && final.Type == "done" {
		final.Type = "cancelled"
	}
	return final
}

// fmtDurShort is "45 s", "3 min" or "1 h 5 min".
func fmtDurShort(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Round(time.Second)/time.Second))
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Round(time.Minute)/time.Minute))
	}
	return fmt.Sprintf("%d h %d min", int(d/time.Hour), int((d%time.Hour).Round(time.Minute)/time.Minute))
}
