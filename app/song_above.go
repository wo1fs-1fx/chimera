package main

// song_above.go: words after a song a Head made may ask to change it ("add a rap vocal over it",
// "make the drop heavier", "make it 30 seconds longer"): then the song goes with the words to a
// Head that takes songs and gives songs back, the way the picture above goes to a Head that
// changes pictures (picture_above.go, headForEdit). FX4, Dec 4: "can u take this existing song
// we just made and add a lil wayne style rap vocal over it?" after comfyui-music's song went to a
// chat model on another computer, which said it couldn't open the MP3; comfyui-music 0.2.0 takes
// a song and restyles it, makes a new take with vocals, redoes a part or makes it longer.

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"
)

// songAboveMax is the biggest song that goes to a Head with the words after it (base64 in the step's
// input, under pluginInputMax): a 4-minute MP3 is about 8 MB.
const songAboveMax = 32 << 20

// songAbove is the gate's question about the words after a song.
const songAbove = "The reply just before in this chat was a song (a piece of music). Now the person says: %q. " +
	"Answer yes only if they are asking to change that song or make a new version of it (add, remove or change " +
	"vocals, rap, lyrics, instruments, style, mood, tempo or key; remix it; redo or replace a part of it, such as " +
	"the drop or the intro; make it longer), not if they ask a question about it, comment on it, or want " +
	"something that isn't music."

const songAboveWhy = "Changing the song above."

// songExts are the file names a song is known by when its type isn't.
var songExts = []string{".mp3", ".wav", ".flac", ".ogg", ".oga", ".opus", ".m4a", ".aac", ".aif", ".aiff", ".aifc"}

// headSong is the song the chat's last reply was, when a Head made it and it finished: the one a
// message of words alone may be asking to change. nil otherwise, so a song from further back is
// never picked up again (the same rule as headPicture).
func headSong(msgs []SessionMessage) *SessionFile {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != "assistant" {
			continue
		}
		if m.Plugin == "" || m.Status != "" {
			return nil
		}
		for j := len(m.Files) - 1; j >= 0; j-- {
			if songMIME(m.Files[j]) != "" {
				f := m.Files[j]
				return &f
			}
		}
		return nil
	}
	return nil
}

// songMIME is a file's type when it's a song (by its type, or its name when the type is unknown),
// else "".
func songMIME(f SessionFile) string {
	if strings.HasPrefix(mimeBase(f.MIME), "audio/") {
		return mimeBase(f.MIME)
	}
	if t := mimeBase(f.MIME); t != "" && t != "application/octet-stream" {
		return ""
	}
	switch ext := strings.ToLower(path.Ext(f.Name)); {
	case ext == ".mp3":
		return "audio/mpeg"
	case ext == ".wav":
		return "audio/wav"
	case slices.Contains(songExts, ext):
		return "audio/" + strings.TrimPrefix(ext, ".")
	}
	return ""
}

// makesSongs says whether a Head gives back songs.
func makesSongs(p PluginCandidate) bool { return producesKind(p, "audio/") }

// headForSong decides whether a message of words alone, sent right after a song a Head made, asks
// for a change to that song. If so it returns a Head that takes the song (mime) and gives back
// songs: the best one asked by the gate. nil when the words are about something else, no Head takes
// songs, or no model is there to ask.
func (a *App) headForSong(ctx context.Context, text, mime string, scope pluginScope) *pluginChoice {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var cands []PluginCandidate
	local := false
	if a.askHub(scope.Offline) { // not while the hub is out of reach (hub_reach.go)
		if c, err := a.node.client(); err == nil {
			sctx, sc := context.WithTimeout(ctx, 8*time.Second)
			cands, _ = a.headsInNetwork(sctx, c, text, mime, scope)
			if all, err := a.headsInNetwork(sctx, c, "", mime, scope); err == nil {
				cands = withRest(cands, all)
			}
			sc()
		}
	}
	if len(cands) == 0 && !a.elsewhere(scope) {
		cands, local = withRest(a.localPluginCandidates(text, mime), a.localPluginCandidates("", mime)), true
	}
	group := slices.DeleteFunc(slices.Clone(cands), func(p PluginCandidate) bool { return !makesSongs(p) })
	if len(group) == 0 {
		return nil
	}
	best := group[0]
	mine := local || a.headRunsHere(best.ID)
	if ok, asked := a.headGate(ctx, best, fmt.Sprintf(songAbove, text), !mine, scope.Offline); !asked || !ok {
		return nil
	}
	choice := &pluginChoice{PluginCandidate: best, local: local, why: songAboveWhy, use: "song"}
	if len(group) > 1 {
		choice.why = fmt.Sprintf("%s %d Heads could do this; %s fits it best.", songAboveWhy, len(group), best.Name)
	}
	return choice
}

// songForHead is the song above as a Head takes it (its bytes and its type), when the words after
// it ask for a change it makes: (nil, nil, nil) when they don't, or the song can't be read.
func (g *GenManager) songForHead(ctx context.Context, gen *generation, req chatReq, text string, song *SessionFile) (*SessionFile, []byte, *pluginChoice) {
	mime := songMIME(*song)
	full := g.app.sessions.FilePath(gen.sessionID, song.ID)
	data, err := readCapped(full, songAboveMax)
	if err != nil || mime == "" {
		return nil, nil, nil
	}
	choice := g.app.headForSong(ctx, text, mime, req.pluginScope())
	if choice == nil {
		return nil, nil, nil
	}
	f := *song
	f.MIME = mime
	return &f, data, choice
}
