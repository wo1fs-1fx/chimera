package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// characters.go: characters a model asks Chimera for. A skill that uses 3D characters
// (third-person-duel) tells the model to ask with a ```chimera-characters block naming
// each one and how it looks, and then to stop. When that reply is done, Chimera draws
// each in the rig template's pose with a picture Head, rigs it with the rig Head, saves
// it into the chat's folder as characters/<name>.glb, and writes the next message
// itself, saying what each file holds, so the model goes on with them. Only a reply to
// one of the person's own messages, in a chat that had such a skill, can ask.

const (
	charactersFence  = "chimera-characters"
	charactersMax    = 4
	characterLookMax = 400
	byChimera        = "chimera" // a SessionMessage Chimera wrote, not the person
	// What the picture Head is asked, after the look: the rig needs the template's pose. At
	// "keep it 35%" a ghillie-suited marine stayed the grey mannequin (Nov 29); 22% dresses it.
	poseWords = "Full body, front view, standing straight in the same pose, arms out to the sides, empty hands, plain light background, keep it 22%"
	// A tool that changes a picture by an instruction hears where the two arms are and that there's nothing beside the
	// body: told only to keep the pose it gave a skeleton a second pair in 3 of 6 drawings, with this in none of 10. The
	// head and hands are named since a lamplighter and a wizard were left with the mannequin's grey ones (Dec 25 2026).
	poseEdit = "Its two arms stay exactly where they are, stretched straight out to the left and to the right at shoulder height, and become the arms of the new figure, with empty hands; beside its chest, waist and legs there is only the plain light background. " + poseFace + ": nothing grey of the mannequin is left. Keep the same pose, size and place in the picture, the full body from head to feet seen from the front."
	poseFace = "Its head, face and hands become the new figure's own, in natural colours"
	// Where no face is to be seen it's told of the hands alone: an astronaut's gold visor was opened for one.
	poseHands = "Its hands become the new figure's own"
	// What it's told of a figure that's to have more than two arms.
	poseEditMore = "Keep exactly the same pose, the arms straight out to the sides with empty hands, the same size and place in the picture, the full body from head to feet seen from the front, and the plain light background."
)

type characterAsk struct {
	Name, Look string
}

// charactersAsked is the characters a reply asks for, in its last ```chimera-characters
// block. asked is false when it has none; note says what couldn't be used.
func charactersAsked(content string) (asks []characterAsk, note string, asked bool) {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	block := ""
	for i := 0; i < len(lines); i++ {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "```") && !strings.HasPrefix(l, "~~~") {
			continue
		}
		ch := l[:1]
		fence := l[:len(l)-len(strings.TrimLeft(l, ch))]
		lang := strings.ToLower(strings.TrimSpace(strings.TrimLeft(l, ch)))
		j := i + 1
		for ; j < len(lines); j++ {
			if t := strings.TrimSpace(lines[j]); strings.HasPrefix(t, fence) && strings.Trim(t, ch) == "" {
				break
			}
		}
		if lang == charactersFence {
			block, asked = strings.Join(lines[i+1:min(j, len(lines))], "\n"), true
		}
		i = j
	}
	if !asked {
		return nil, "", false
	}
	const unreadable = "The request for characters couldn't be read: it has to be a list like [{\"name\": \"knight\", \"look\": \"…\"}]."
	var list []map[string]any
	if json.Unmarshal([]byte(block), &list) != nil {
		var obj struct {
			Characters []map[string]any `json:"characters"`
		}
		if json.Unmarshal([]byte(block), &obj) != nil {
			return nil, unreadable, true
		}
		list = obj.Characters
	}
	str := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.Join(strings.Fields(cleanNoteText(s, false)), " ")
			}
		}
		return ""
	}
	seen := map[string]bool{}
	for _, c := range list {
		look := str(c, "look", "description")
		if look == "" {
			continue
		}
		if r := []rune(look); len(r) > characterLookMax {
			look = string(r[:characterLookMax])
		}
		base := characterName(str(c, "name"))
		name := base
		for n := 2; seen[name]; n++ {
			name = fmt.Sprintf("%s-%d", base, n)
		}
		seen[name] = true
		asks = append(asks, characterAsk{name, look})
	}
	if len(asks) == 0 {
		return nil, unreadable, true
	}
	if len(asks) > charactersMax {
		note = fmt.Sprintf("Only the first %d characters were made (it asked for %d).", charactersMax, len(asks))
		asks = asks[:charactersMax]
	}
	return asks, note, true
}

// characterName makes a name safe for a file: lowercase letters, digits and dashes.
func characterName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
		if b.Len() >= 24 {
			break
		}
	}
	if n := strings.Trim(b.String(), "-"); n != "" {
		return n
	}
	return "character"
}

// ---------- the Heads that make them ----------

type characterMakers struct {
	picture, rig *installedPlugin
	pose         []byte // the rig's pose picture, which each character is drawn over
}

// rigPose reads a rig Head's pose picture, which characters are drawn over.
func rigPose(rig *installedPlugin) ([]byte, string) {
	pose := filepath.Join(rig.Dir, filepath.FromSlash(rig.Manifest.PosePicture))
	if rel, err := filepath.Rel(rig.Dir, pose); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, "the rigging tool's pose picture is outside its folder"
	}
	fi, err := os.Lstat(pose)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() > 20<<20 {
		return nil, "the rigging tool's pose picture can't be read"
	}
	data, err := os.ReadFile(pose)
	if err != nil {
		return nil, "the rigging tool's pose picture can't be read"
	}
	return data, ""
}

// characterMakers is the Heads on this computer that make characters: a rig Head that
// names its pose picture, and a picture Head that can rework a picture. why says what's
// missing.
func (a *App) characterMakers() (mk characterMakers, why string) {
	for _, p := range a.tools.installed() {
		if !p.Probe.Have || p.Err != "" {
			continue
		}
		m := p.Manifest
		if mk.rig == nil && m.PosePicture != "" && slices.Contains(m.Produces, "model/gltf-binary") {
			mk.rig = p
		}
		if mk.picture == nil && slices.Contains(m.TaskKinds, "image-generation") && m.OptionalInput &&
			slices.Contains(m.Accepts, "image/png") && slices.Contains(m.Produces, "image/png") {
			mk.picture = p
		}
	}
	switch {
	case mk.rig == nil:
		return mk, "the rigging tool isn't ready on this computer"
	case mk.picture == nil:
		return mk, "no picture tool that can rework a picture is ready on this computer"
	}
	mk.pose, why = rigPose(mk.rig)
	return mk, why
}

type madeCharacter struct {
	characterAsk
	Path       string // in the chat's folder
	Drawing    []byte // the picture it was built from
	GLB, Poses []byte
	Warning    string
	Facts      characterFacts
}

func characterInput(request, name string, picture []byte) []byte {
	b, _ := json.Marshal(map[string]any{"request": request, "return": "files",
		"image": map[string]string{"name": name, "data_base64": base64.StdEncoding.EncodeToString(picture)}})
	return b
}

// makeCharacter draws one character over the pose picture and rigs it. step says how far
// it is (0 to 1).
func (a *App) makeCharacter(ctx context.Context, job string, mk characterMakers, ask characterAsk, step func(string, float64)) (madeCharacter, error) {
	c := madeCharacter{characterAsk: ask}
	run := func(id string, input []byte, from, to float64, what string) (pluginRunResult, error) {
		step(what, from)
		res := a.runPlugin(ctx, job+"-"+id, id, input, func(msg string, f float64) {
			step(msg, from+(to-from)*max(0, min(1, f)))
		})
		switch {
		case res.Cancelled || ctx.Err() != nil:
			return res, context.Canceled
		case !res.OK:
			return res, errors.New(res.Error)
		}
		return res, nil
	}
	res, err := run(mk.picture.Manifest.ID, characterInput(characterPicture(ask.Look, slices.Contains(mk.picture.Probe.Caps, "image-edit")), "pose.png", mk.pose), 0, 0.2, "Drawing it in the rig's pose")
	if err != nil {
		return c, err
	}
	var picture []byte
	for _, f := range res.Files {
		if sniffMIME(f.Name, f.Data) == "image/png" {
			picture = f.Data
			break
		}
	}
	if picture == nil {
		return c, errors.New("the picture tool made no picture")
	}
	c.Drawing = picture
	res, err = run(mk.rig.Manifest.ID, characterInput("rig this character", ask.Name+".png", picture), 0.2, 1, "Rigging it")
	if err != nil {
		return c, err
	}
	for _, f := range res.Files {
		switch {
		case strings.HasSuffix(strings.ToLower(f.Name), ".glb"):
			c.GLB = f.Data
		case strings.HasSuffix(strings.ToLower(f.Name), "_poses.png"):
			c.Poses = f.Data
		}
	}
	if c.GLB == nil {
		return c, errors.New("the rigging tool made no model")
	}
	if i := strings.Index(res.Summary, "Warning: "); i >= 0 {
		c.Warning = strings.TrimSpace(res.Summary[i+len("Warning: "):])
	}
	c.Facts, err = readCharacterGLB(c.GLB)
	if err != nil {
		return c, fmt.Errorf("its model can't be read: %w", err)
	}
	return c, nil
}

// ---------- what a model's file holds ----------

type characterFacts struct {
	Height float64
	Clips  []string // "Walk 1.33 s"
	Bones  map[string]bool
}

// readCharacterGLB reads a rigged GLB's height, animations and node names.
func readCharacterGLB(b []byte) (characterFacts, error) {
	var f characterFacts
	if len(b) < 20 || string(b[:4]) != "glTF" || string(b[16:20]) != "JSON" {
		return f, errors.New("not a GLB")
	}
	n := int(binary.LittleEndian.Uint32(b[12:]))
	if n <= 0 || 20+n > len(b) {
		return f, errors.New("its header is cut short")
	}
	var d struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
		Meshes []struct {
			Primitives []struct {
				Attributes map[string]int `json:"attributes"`
			} `json:"primitives"`
		} `json:"meshes"`
		Accessors []struct {
			Min []float64 `json:"min"`
			Max []float64 `json:"max"`
		} `json:"accessors"`
		Animations []struct {
			Name     string `json:"name"`
			Samplers []struct {
				Input int `json:"input"`
			} `json:"samplers"`
		} `json:"animations"`
	}
	if err := json.Unmarshal(b[20:20+n], &d); err != nil {
		return f, err
	}
	lo, hi := math.Inf(1), math.Inf(-1)
	for _, m := range d.Meshes {
		for _, p := range m.Primitives {
			if i, ok := p.Attributes["POSITION"]; ok && i >= 0 && i < len(d.Accessors) && len(d.Accessors[i].Min) == 3 && len(d.Accessors[i].Max) == 3 {
				lo, hi = min(lo, d.Accessors[i].Min[1]), max(hi, d.Accessors[i].Max[1])
			}
		}
	}
	if hi > lo {
		f.Height = hi - lo
	}
	for _, a := range d.Animations {
		secs := 0.0
		for _, s := range a.Samplers {
			if s.Input >= 0 && s.Input < len(d.Accessors) && len(d.Accessors[s.Input].Max) > 0 {
				secs = max(secs, d.Accessors[s.Input].Max[0])
			}
		}
		f.Clips = append(f.Clips, fmt.Sprintf("%s %.2f s", a.Name, secs))
	}
	f.Bones = map[string]bool{}
	for _, nd := range d.Nodes {
		f.Bones[nd.Name] = true
	}
	return f, nil
}

// characterSheet is Chimera's message after making the characters: what each file holds.
func characterSheet(made []madeCharacter, failed []string) string {
	var b strings.Builder
	b.WriteString("[Chimera: your characters are ready. They're in this chat's folder, which your page runs from, so load them with three.js's GLTFLoader by these relative paths:")
	for _, c := range made {
		fmt.Fprintf(&b, "\n- %s (%q: %s): rigged and painted, %.1f MB, %.2f m tall, stands on y = 0 and faces +Z, nothing in its hands.",
			c.Path, c.Name, c.Look, float64(len(c.GLB))/1e6, c.Facts.Height)
		if len(c.Facts.Clips) > 0 {
			fmt.Fprintf(&b, " Animations (gltf.animations, by name): %s. They play in place (no root motion), so move the character in code.", strings.Join(c.Facts.Clips, ", "))
		}
		var bones []string
		for _, n := range []string{"hand_r", "hand_l", "Head", "spine_02"} {
			if c.Facts.Bones[n] {
				bones = append(bones, n)
			}
		}
		if len(bones) > 0 {
			fmt.Fprintf(&b, " Bones include %s.", strings.Join(bones, ", "))
		}
		if c.Warning != "" { // the rigging tool's warning, and what the check of its drawing said
			fmt.Fprintf(&b, " Note: %s", c.Warning)
		}
	}
	for _, f := range failed {
		b.WriteString("\n- " + f)
	}
	if len(failed) > 0 {
		b.WriteString("\nLoad only the files listed above: what wasn't made has no file, so leave it out of the game.")
	}
	b.WriteString("\nNow write the whole game with these files, as one complete HTML file in a single ```html code block.]")
	return b.String()
}

// ---------- making them for a reply ----------

// followUp is the message Chimera adds after a reply that asked for characters, and the
// reply to it.
type followUp struct {
	gen         *generation
	req         chatReq
	user, reply SessionMessage
}

// charactersSkill says whether any of these skills is one that asks for characters or
// other assets.
func (a *App) charactersSkill(names []string) bool {
	if a.skills == nil {
		return false
	}
	for _, n := range names {
		if sk, ok := a.skills.Get(n); ok && (sk.Characters || sk.Assets) {
			return true
		}
	}
	return false
}

func andList(s []string) string {
	if len(s) < 2 {
		return strings.Join(s, "")
	}
	return strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// freeOllama unloads Ollama's models that nothing is using, this reply's included (it's
// written), so making characters has the memory; the next reply loads its model again.
func (g *GenManager) freeOllama(ctx context.Context, gen *generation) {
	a := g.app
	if !a.ollama.Running() {
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	c := a.ollama.Client()
	loaded, err := c.PS(cctx)
	if err != nil {
		return
	}
	for _, p := range loaded {
		if a.node != nil && a.node.runningModel(p.Name) || g.usingLocal(p.Name, gen.id) {
			continue
		}
		if err := c.Unload(cctx, p.Name); err == nil {
			log.Printf("characters: unloaded %s from Ollama to make room", p.Name)
		}
	}
}

// skillRoom is the room a chat's newest skill line took: a reply that writes its page
// after Chimera's message needs as much again.
func skillRoom(msgs []SessionMessage) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].SkillLine != "" {
			return estimateTokens(msgs[i].SkillLine)
		}
	}
	return 0
}
