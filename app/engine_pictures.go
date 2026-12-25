package main

// Pictures an engine that sees is shown (Dec 1, the user's "Yes, build it"): Qwen3.8
// Flash Next, run by InferSSD with its vision projector, takes pictures in its requests.
// A chat sees when its start says so (ChatStart.Sees, chat_notes.go): then the pictures
// attached to a message go with it (attach_prep.go's showPictures), and look_at and
// check_page show it the picture itself (engine_tools.go, engine_tools_page.go).
//
// A picture is sent as a JPEG copy made once (engineCopy, describe.go) and kept with the
// chat, named by its SHA-256 (sessions/files/<chat>/<sum>, where the chat's other files
// are: deleted with it, and served to the page by GET /api/files/<chat>/<sum>). Every
// later turn sends those very bytes again, checked against the sum: the server knows a
// picture it has read by a hash of its pixels, and a copy made again would differ. A copy
// that's gone, or a server that can't see now, gets a fixed line in its place instead.

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// SentPicture is a picture an engine that sees was shown: the copy kept with the chat
// (by Sum), its size, and what it takes of the window.
type SentPicture struct {
	N      int    `json:"n,omitempty"` // its number among a message's pictures (1, 2…); 0 for a tool's
	Sum    string `json:"sum"`         // SHA-256 of the JPEG sent, its name in the chat's files
	W      int    `json:"w"`
	H      int    `json:"h"`
	Tokens int    `json:"tokens"`           // what it takes of the engine's window (pictureTokens)
	Filled string `json:"filled,omitempty"` // its see-through parts were put on this grey: "light" or "dark"
	// Brief marks, on the way to a request (sentPictures), one of the visual memory's brief's pictures
	// (vmc_chat_brief.go, kept on the message as VMCPictures): it goes after the message's own, and
	// where it can't go nothing goes for a model that doesn't see, since the brief's words carry it.
	Brief bool `json:"-"`
}

// The lines that go in place of pictures that can't reach the engine: its server doesn't
// see now (it runs without its projector, or was started outside Chimera without one),
// or the copy kept with the chat is gone. Fixed from their first release: a chat's later
// turns send them the same way, so its server keeps what it read. A brief's pictures that
// can't go to a request that sees (a copy gone, or no room among Ollama's 8) get their own
// line; to one that doesn't see they go as nothing.
const (
	picturesGoneLine      = "[Chimera: the pictures shown with this message can't reach you now.]"
	pictureGoneLine       = "[Chimera: the picture this showed can't reach you now.]"
	briefPicturesGoneLine = "[Chimera: the visual memory's pictures shown with this message can't reach you now.]"
)

// keptCopyMax is the largest copy kept (a 1,024 px JPEG is well under it).
const keptCopyMax = 8 << 20

// KeepCopy keeps a picture's copy with a chat, named by its SHA-256, and gives that
// sum. The same bytes kept again are the same file; a file of that name that changed
// since (its bytes, whatever its size) is written again. A chat that's gone keeps
// nothing (its files were deleted with it).
func (s *SessionStore) KeepCopy(sessionID string, data []byte) (string, error) {
	if !validID(sessionID) {
		return "", os.ErrNotExist
	}
	if len(data) == 0 || len(data) > keptCopyMax {
		return "", fmt.Errorf("a picture's copy can be up to %d MB", keptCopyMax>>20)
	}
	h := sha256.Sum256(data)
	sum := hex.EncodeToString(h[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(s.path(sessionID)); err != nil {
		return "", errors.New("the chat is gone")
	}
	dir := filepath.Join(s.dir, "files", sessionID)
	p := filepath.Join(dir, sum)
	if st, err := os.Lstat(p); err == nil && st.Mode().IsRegular() && st.Size() == int64(len(data)) {
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, data) {
			return sum, nil
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if err := writeSaved(p, data, 0o600); err != nil {
		return "", err
	}
	return sum, nil
}

// Copy is a picture's copy kept with a chat, read again and checked against its sum.
func (s *SessionStore) Copy(sessionID, sum string) ([]byte, error) {
	if !validID(sessionID) || len(sum) != 64 || !validID(sum) {
		return nil, os.ErrNotExist
	}
	p := filepath.Join(s.dir, "files", sessionID, sum)
	st, err := os.Lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > keptCopyMax {
		return nil, errors.New("not a kept copy")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	if h := sha256.Sum256(data); hex.EncodeToString(h[:]) != sum {
		return nil, errors.New("the copy changed since it was kept")
	}
	return data, nil
}

// pictureStore is where one chat's pictures for its engine are kept.
type pictureStore struct {
	sessions *SessionStore
	chat     string
}

func (a *App) picturesOf(chat string) *pictureStore {
	return &pictureStore{sessions: a.sessions, chat: chat}
}

// keep keeps a copy (engineCopy's JPEG, w × h) and gives its record; limit is what one
// picture may take of the engine's window (EngineSpec.visionMax).
func (p *pictureStore) keep(jpeg []byte, w, h int, filled string, limit int) (SentPicture, error) {
	if p == nil || p.sessions == nil {
		return SentPicture{}, errors.New("this chat has nowhere to keep it")
	}
	sum, err := p.sessions.KeepCopy(p.chat, jpeg)
	if err != nil {
		return SentPicture{}, err
	}
	return SentPicture{Sum: sum, W: w, H: h, Tokens: pictureTokens(w, h, limit), Filled: filled}, nil
}

// picLoader gives a seeing request its pictures, as data URLs of the copies kept with the
// chat (read once a reply). A request that doesn't see has none (a nil loader): its pictures
// go as the fixed lines. missing counts the copies that were gone or changed. Only copies that
// read are remembered: one gone is looked for again, so a copy kept again in the reply (look_at
// of that picture) goes with what's built after it. What's built is kept, so a request never
// changes what an earlier one in the reply sent.
type picLoader struct {
	store   *pictureStore
	urls    map[string]string
	missing int
}

func newPicLoader(store *pictureStore) *picLoader {
	return &picLoader{store: store, urls: map[string]string{}}
}

func (l *picLoader) url(p SentPicture) (string, bool) {
	if l == nil {
		return "", false
	}
	if u, ok := l.urls[p.Sum]; ok {
		return u, true
	}
	if l.store == nil || l.store.sessions == nil {
		return "", false
	}
	data, err := l.store.sessions.Copy(l.store.chat, p.Sum)
	if err != nil || !bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) {
		l.missing++
		return "", false
	}
	u := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
	l.urls[p.Sum] = u
	return u, true
}

// stepPictures are the pictures another computer's step came with (ChatMessage.Images), as an engine here takes them: the
// messages with them as their own, and what gives them to its requests (nil: none came). They stay in memory only.
func stepPictures(msgs []ChatMessage, limit int) ([]ChatMessage, *picLoader, error) {
	if !stepImages(msgs) {
		return msgs, nil, nil
	}
	out, load := slices.Clone(msgs), newPicLoader(nil)
	for i, m := range out {
		if m.imageCount() == 0 {
			continue
		}
		var pics []SentPicture
		for n, s := range *m.Images {
			data, err := base64.StdEncoding.DecodeString(s)
			if err != nil || len(data) > keptCopyMax {
				return nil, nil, errors.New("a picture that came with it can't be read")
			}
			if data, err = asEngineTakes(data); err != nil {
				return nil, nil, errors.New("a picture that came with it can't be read")
			}
			c, _, _ := image.DecodeConfig(bytes.NewReader(data))
			h := sha256.Sum256(data)
			p := SentPicture{N: n + 1, Sum: hex.EncodeToString(h[:]), W: c.Width, H: c.Height, Tokens: pictureTokens(c.Width, c.Height, limit)}
			load.urls[p.Sum] = "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(data)
			pics = append(pics, p)
		}
		out[i].Images, out[i].extra = nil, &engineExtra{pictures: pics}
	}
	return out, load, nil
}

// asEngineTakes is a picture as engineCopy makes one: a JPEG whose sides are multiples of 32 pixels, at most describePx.
// Most that come are already.
func asEngineTakes(data []byte) ([]byte, error) {
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width*c.Height > describePixMax {
		return nil, errors.New("not a picture")
	}
	if kind == "jpeg" && c.Width%32 == 0 && c.Height%32 == 0 && max(c.Width, c.Height) <= describePx {
		return data, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	small := shrink(img, describePx)
	onGrey(small)
	b := small.Bounds()
	if w, h := side32(b.Dx()), side32(b.Dy()); w != b.Dx() || h != b.Dy() {
		small = resample(small, w, h)
	}
	var buf bytes.Buffer
	err = jpeg.Encode(&buf, small, &jpeg.Options{Quality: 88})
	return buf.Bytes(), err
}

func imagePart(url string) map[string]any {
	return map[string]any{"type": "image_url", "image_url": map[string]any{"url": url}}
}

// userContent is a message of yours as its engine gets it: text as it goes today (its words,
// files note and lines, the room line last), or, with pictures shown with it in a request that
// sees, those pictures in their order and then text as one part. Pictures that can't go (a
// request that doesn't see, or a copy that's gone) make the whole message the fixed line and
// its text, so the same thing goes every time. A visual memory's brief's pictures (Brief) go
// after the message's own, all or none: to a request that doesn't see, none and nothing in
// their place (the brief's words carry it); to one that sees but can't have them (a copy
// gone), their own fixed line.
func userContent(text string, pics []SentPicture, load *picLoader) any {
	own, brief := splitBrief(pics)
	if len(brief) == 0 {
		return ownContent(text, own, load)
	}
	var parts []map[string]any
	var lead []string // the fixed lines that go before the words, in place of pictures
	if len(own) > 0 {
		if got, ok := pictureParts(own, load); ok {
			parts = got
		} else {
			lead = append(lead, picturesGoneLine)
		}
	}
	if load != nil {
		if got, ok := pictureParts(brief, load); ok {
			parts = append(parts, got...)
		} else {
			lead = append(lead, briefPicturesGoneLine)
		}
	}
	if len(lead) > 0 {
		text = strings.Join(lead, "\n\n") + "\n\n" + text
	}
	if len(parts) == 0 {
		return text
	}
	return append(parts, map[string]any{"type": "text", "text": text})
}

// ownContent is userContent for a message's own pictures alone, as every message went before the
// visual memory.
func ownContent(text string, pics []SentPicture, load *picLoader) any {
	if len(pics) == 0 {
		return text
	}
	if load == nil {
		return picturesGoneLine + "\n\n" + text
	}
	parts := make([]map[string]any, 0, len(pics)+1)
	for _, p := range pics {
		u, ok := load.url(p)
		if !ok {
			return picturesGoneLine + "\n\n" + text
		}
		parts = append(parts, imagePart(u))
	}
	return append(parts, map[string]any{"type": "text", "text": text})
}

// pictureParts is pictures as image parts when every one's copy goes with load (a request that
// sees); else none.
func pictureParts(pics []SentPicture, load *picLoader) ([]map[string]any, bool) {
	if load == nil {
		return nil, false
	}
	parts := make([]map[string]any, 0, len(pics))
	for _, p := range pics {
		u, ok := load.url(p)
		if !ok {
			return nil, false
		}
		parts = append(parts, imagePart(u))
	}
	return parts, true
}

// splitBrief is a message's pictures as its own (shown with it) and its brief's (Brief), each in
// their order.
func splitBrief(pics []SentPicture) (own, brief []SentPicture) {
	if !slices.ContainsFunc(pics, func(p SentPicture) bool { return p.Brief }) {
		return pics, nil // every message before the visual memory: as it was
	}
	for _, p := range pics {
		if p.Brief {
			brief = append(brief, p)
		} else {
			own = append(own, p)
		}
	}
	return own, brief
}

// sentPictures are the pictures that go with a message: those shown with it (shownPictures), then
// its visual memory's brief's (VMCPictures, vmc_chat_brief.go), marked so they're sent and counted
// as the brief's.
func sentPictures(m SessionMessage) []SentPicture {
	out := shownPictures(m.Attached)
	for _, p := range m.VMCPictures {
		if p.Sum != "" {
			p.Brief = true
			out = append(out, p)
		}
	}
	return out
}

// shownWith is what goes with a message besides its words once its own pictures are readied (pics,
// shown with it): those, then the brief's it already had.
func shownWith(m ChatMessage, pics []SentPicture) *engineExtra {
	_, brief := splitBrief(m.pictures())
	return &engineExtra{pictures: append(append([]SentPicture(nil), pics...), brief...)}
}

// toolContent is what a call gave back as its engine gets it: the result, or, for a call
// that showed a picture (look_at, check_page's screenshot), the picture and then the result.
func toolContent(c ToolCall, load *picLoader) any {
	if c.Picture == nil {
		return c.Result
	}
	if u, ok := load.url(*c.Picture); ok {
		return []map[string]any{imagePart(u), {"type": "text", "text": c.Result}}
	}
	return pictureGoneLine + "\n\n" + c.Result
}

// shownPictures are the pictures that went with a message, in their order (AttachedFile.Seen).
func shownPictures(files []AttachedFile) []SentPicture {
	var out []SentPicture
	for _, f := range files {
		if f.Seen.Sum != "" {
			out = append(out, f.Seen)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].N < out[j].N })
	return out
}

// picturesTokens is what a message's pictures add to a request: their tokens when it sees,
// else the line in their place. It can't tell that a copy is gone, so Compact's figure (as the
// page's) counts such a copy at its tokens; a reply counts with its loader (picturesTokensWith).
// A brief's pictures add their tokens when it sees, else nothing (nothing goes in their place).
func picturesTokens(pics []SentPicture, sees bool) int {
	own, brief := splitBrief(pics)
	n := ownTokens(own, sees)
	if sees {
		for _, p := range brief {
			n += p.Tokens
		}
	}
	return n
}

// ownTokens is picturesTokens for a message's own pictures, as it was before the visual memory.
func ownTokens(pics []SentPicture, sees bool) int {
	if len(pics) == 0 {
		return 0
	}
	if !sees {
		return len(picturesGoneLine)/3 + 1
	}
	n := 0
	for _, p := range pics {
		n += p.Tokens
	}
	return n
}

// callPictureTokens is what a call's picture adds to a request: its tokens when it sees,
// else the line in its place (as picturesTokens, a copy that's gone at its tokens).
func callPictureTokens(c ToolCall, sees bool) int {
	switch {
	case c.Picture == nil:
		return 0
	case sees:
		return c.Picture.Tokens
	}
	return len(pictureGoneLine)/3 + 1
}

// picturesTokensWith is what a message's pictures add to a request as userContent sends them
// with load: their tokens when every one's copy goes, else the line in their place (a request
// that doesn't see, a nil load, or a copy gone or changed). A brief's pictures likewise, except
// that to a request that doesn't see they add nothing.
func picturesTokensWith(pics []SentPicture, load *picLoader) int {
	own, brief := splitBrief(pics)
	n := ownTokensWith(own, load)
	if len(brief) == 0 || load == nil {
		return n
	}
	b := 0
	for _, p := range brief {
		if _, ok := load.url(p); !ok {
			return n + len(briefPicturesGoneLine)/3 + 1
		}
		b += p.Tokens
	}
	return n + b
}

// ownTokensWith is picturesTokensWith for a message's own pictures, as it was before the visual memory.
func ownTokensWith(pics []SentPicture, load *picLoader) int {
	n := 0
	for _, p := range pics {
		if _, ok := load.url(p); !ok {
			return len(picturesGoneLine)/3 + 1
		}
		n += p.Tokens
	}
	return n
}

// callPictureTokensWith is what a call's picture adds to a request as toolContent sends it with
// load: its tokens when its copy goes, else the line in its place.
func callPictureTokensWith(c ToolCall, load *picLoader) int {
	if c.Picture == nil {
		return 0
	}
	if _, ok := load.url(*c.Picture); ok {
		return c.Picture.Tokens
	}
	return len(pictureGoneLine)/3 + 1
}

// hasPictures says whether a chat as sent holds any picture an engine was shown: a message's own
// or a call's. A brief's pictures don't count: where they can't go, nothing goes in their place,
// so a reply's note saying a line went there would be wrong.
func hasPictures(msgs []ChatMessage) bool {
	for _, m := range msgs {
		if own, _ := splitBrief(m.pictures()); len(own) > 0 {
			return true
		}
		for _, r := range m.toolRounds() {
			for _, c := range r.Calls {
				if c.Picture != nil {
					return true
				}
			}
		}
	}
	return false
}
