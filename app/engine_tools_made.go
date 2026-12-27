package main

// Files a model's tools made for the person (a document, a picture in another format), shown on its reply once
// it's done: a picture as one, sound and video to play, the rest with a Download button, as what a Head makes is.
// The file itself is where the model put it; the reply has a copy, so an older reply still shows what it made.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	madeShown = 12       // files shown on one reply
	madeBytes = 25 << 20 // a bigger one is only told of
)

// forThem notes a file a call made for the person.
func (ts *toolSet) forThem(full string) {
	ts.made = append(slices.DeleteFunc(ts.made, func(o string) bool { return o == full }), full)
}

// showMade puts the files made on the reply, each as it is now.
func (ts *toolSet) showMade() {
	if ts == nil || len(ts.made) == 0 {
		return
	}
	made := ts.made
	ts.made = nil
	p := ts.permits
	if p == nil || p.gen == nil || p.app == nil || p.app.sessions == nil || p.chat == "" {
		return
	}
	for _, full := range made[:min(len(made), madeShown)] {
		st, err := os.Lstat(full)
		if err != nil || !st.Mode().IsRegular() || st.Size() > madeBytes || st.Size() == 0 {
			continue
		}
		data, err := readReal(full)
		if err != nil {
			continue
		}
		f, err := p.app.sessions.SaveFile(p.chat, filepath.Base(full), madeMIME(full), data)
		if f.Tool = true; err == nil {
			p.gen.emit(genEvent{Type: "file", File: &f})
		}
	}
}

var madeMIMEs = map[string]string{".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation", ".pdf": "application/pdf", ".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".wav": "audio/wav", ".aiff": "audio/aiff", ".flac": "audio/flac", ".ogg": "audio/ogg", ".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm",
	".glb": "model/gltf-binary", ".txt": "text/plain", ".md": "text/markdown", ".csv": "text/csv", ".html": "text/html"}

func madeMIME(name string) string {
	if m := madeMIMEs[strings.ToLower(filepath.Ext(name))]; m != "" {
		return m
	}
	return "application/octet-stream" // a card with a Download button
}
