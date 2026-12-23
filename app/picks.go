package main

// What somebody picked in the page of a Chimera from before 1.3.0 (the model, how much it thinks, how wide the
// chat's sides are, the section they were in) is kept by the browser that Chimera opened in then, and nowhere else.
// Chimera's own window on a Mac starts without it. So the first time it opens on a data folder that an older Chimera
// made, its page offers to bring it (web/bring.js): that browser opens Chimera's page once, which hands over what only
// it had, as it always does (web/page-settings.js), and the window's page is loaded again with it. Where that stands is
// kept among the page's own settings, by the name below: "offer" and the browser's name, "came", or "no" when it was
// turned down.

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const picksName = "chimera.picks"

// pageSettingsReader reads the page's settings as Chimera starts. When there are none yet beside a data folder that an
// older Chimera made, and this one has a window of its own on a Mac, they begin with the offer.
func (a *App) pageSettingsReader() func(string) ([]byte, error) {
	cfg := a.config()
	_, ran := readRunFile(a.dataDir) // asked now: this Chimera writes one in a moment, and one from before 1.3.0 never did
	if a.shell.kindNow() != "mac" || ran || !cfg.SetupDone && !cfg.Joined() {
		return os.ReadFile
	}
	return func(path string) ([]byte, error) {
		b, err := os.ReadFile(path)
		if !errors.Is(err, os.ErrNotExist) {
			return b, err
		}
		offer := "offer " + oldPageBrowser(cfg.AppWindow)
		if b, err = json.MarshalIndent(pageSettingsFile{map[string]*string{picksName: &offer}}, "", " "); err == nil {
			err = writeFileAtomic(path, b)
		}
		return b, err
	}
}

// offersPicks says whether the window still waits for them.
func (s *pageSettings) offersPicks() bool {
	kept, _ := s.all()
	v := kept[picksName]
	return v != nil && strings.HasPrefix(*v, "offer ")
}

// take keeps what a page says. A browser that hands over what only it had has brought the picks with that; the window
// itself may do the same, with something it couldn't say as Chimera last quit.
func (s *pageSettings) take(r *http.Request, settings map[string]*string, onlyNew bool) error {
	if err := s.change(settings, onlyNew); err != nil {
		return err
	}
	if onlyNew && len(settings) > 0 && !strings.Contains(r.UserAgent(), " Chimera/") && s.offersPicks() {
		came := "came"
		return s.change(map[string]*string{picksName: &came}, false)
	}
	return nil
}

// bringPicks opens Chimera's page once in the browser it opened in before.
func (a *App) bringPicks(s *pageSettings) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.offersPicks() {
			writeErr(w, 409, "there's nothing left to bring")
			return
		}
		log.Printf("Opening the page in the browser of before, for what was picked there")
		openInWeb(fmt.Sprintf("http://127.0.0.1:%d/", a.uiPort), a.config().AppWindow)
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

// appBrowser is the browser on this Mac that shows Chimera's page as an app's window (openAppWindow), "" for none.
func appBrowser() string {
	for _, name := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} { // (Arc has no such windows)
		for _, dir := range []string{"/Applications", filepath.Join(homeDir(), "Applications")} {
			if fileExists(filepath.Join(dir, name+".app")) {
				return name
			}
		}
	}
	return ""
}

// oldPageBrowser is what the person calls the browser Chimera opened in before.
func oldPageBrowser(appWindow bool) string {
	name := ""
	if appWindow {
		name = appBrowser()
	}
	name = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(name, "Google "), "Microsoft "), " Browser")
	return firstOf(name, "your browser")
}
