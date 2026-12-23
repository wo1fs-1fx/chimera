package main

import "net/http"

// The person's other apps that models may use (apps.go), for Settings and Session: which are here, and a switch
// for each.
func (a *App) appsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/apps", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"apps": a.apps.View()})
	})
	mux.HandleFunc("POST /api/apps/{id}", func(w http.ResponseWriter, r *http.Request) { // on this computer only (phoneRefused)
		var req struct {
			On *bool `json:"on"`
		}
		if err := readJSON(r, &req, 1<<12); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
		if req.On == nil {
			writeErr(w, 400, "say whether it's on")
			return
		}
		if err := a.apps.Switch(r.PathValue("id"), *req.On); err != nil {
			writeErr(w, 404, err.Error())
			return
		}
		a.changed(revApps)
		writeJSON(w, 200, map[string]any{"apps": a.apps.View()})
	})
}
