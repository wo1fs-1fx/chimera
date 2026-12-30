package main

// A page in a chat keeps things as a page anywhere does, for as long as it's shown (Dec 29 2026).
//
// Such a page runs in a sandbox, on an origin of its own (previewCSP), so that it can't reach Chimera. A browser gives a page
// like that no storage: touching localStorage throws. A page that works in every browser died in the chat as it opened, two of
// eleven that a model wrote that day. The sandbox stays as it is. But before its first script a page gets a stand-in in memory
// (page_storage.js), where the real ones can't be had, and nowhere else. What it holds goes along when the page loads itself
// again or leads to another of its pages, so that a site's sign-in is passed and its cart holds something. It's gone once Chimera
// opens the page again (Reload, the chat opened anew), and whoever uses a page that keeps something is told so (web/page-tabs.js).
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
	"time"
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

func asWritten(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), asWrittenKey{}, true))
}

// servePlayed is servePreview for a hidden Chrome, which gets a page as it's written: what's given to it comes by the browser
// there (pageRig.open, checkPage).
func (a *App) servePlayed(w http.ResponseWriter, r *http.Request) { a.servePreview(w, asWritten(r)) }

// spins says whether a page in a window of its own only loads itself again and again: eight times within three seconds. Safari
// and Chimera's window on a Mac empty a window's name at each load, and with it goes what the page kept, so one that loads
// itself again until it finds that would never end there. It's given as it's written then: it goes on without a storage.
func (p *previewStore) spins(pg *previewPage) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	pg.opened = append(pg.opened[max(0, len(pg.opened)-7):], time.Now())
	return len(pg.opened) == 8 && time.Since(pg.opened[0]) < 3*time.Second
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
