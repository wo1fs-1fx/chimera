package main

// A page in a chat keeps things as a page anywhere does, for as long as it's shown (Dec 29 2026).
//
// Such a page runs in a sandbox, on an origin of its own (previewCSP), so that it can't reach Chimera. A browser gives a page
// like that no storage: touching localStorage throws. A page that works in every browser died in the chat as it opened, two of
// eleven that a model wrote that day. The sandbox stays as it is. But before its first script a page gets a stand-in in memory
// (page_storage.js), where the real ones can't be had, and nowhere else. What it holds is gone when the page is loaded again,
// and the chat says so once a page keeps something (web/page-tabs.js).
//
// Every place that shows or plays a page has the same: the previews in a chat, full screen, in a window of their own and on a
// phone get it with the page (servePreview), a hidden Chrome of Chimera's (the play, check_page, the round of hydra_tried.go,
// the twins' checks) as it opens one, so that an error there still stands in the line and column where the page has it. What
// the chat holds of a page, what's saved, copied or sent to a model, never has it in it, nor what a page's own script reads.

import (
	"context"
	_ "embed"
	"net/http"
	"strings"
)

//go:embed page_storage.js
var pageStorageSource string

// pageStorageJS is that script on one line, so that the lines of a page it stands in keep their numbers.
var pageStorageJS = onOneLine(pageStorageSource)

// onOneLine leaves out the comments of a script, which stand on lines of their own, and its breaks.
func onOneLine(js string) string {
	var out []string
	for _, l := range strings.Split(js, "\n") {
		if l = strings.TrimSpace(l); l != "" && !strings.HasPrefix(l, "//") {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

// withStorage is a page with it first. It takes itself out of the page as it runs.
func withStorage(page string) string {
	return firstInHead(page, "<script>"+pageStorageJS+"</script>")
}

type asWrittenKey struct{}

// servePlayed is servePreview for a hidden Chrome, which gets a page as it's written: what's given to it comes by the browser
// there (pageRig.open, checkPage).
func (a *App) servePlayed(w http.ResponseWriter, r *http.Request) {
	a.servePreview(w, r.WithContext(context.WithValue(r.Context(), asWrittenKey{}, true)))
}

// opensPage says whether a page is asked for to be shown, in a window or in a frame, and not by a script that reads it. A
// browser says so, but not on a phone, which has no https to this computer: there it's in what it would like to get.
func opensPage(r *http.Request) bool {
	if r.Context().Value(asWrittenKey{}) != nil {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "document", "iframe", "frame", "embed", "object":
		return true
	case "":
		return strings.Contains(r.Header.Get("Accept"), "text/html")
	}
	return false
}
