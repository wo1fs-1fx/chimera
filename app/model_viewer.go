package main

// The 3D preview of a GLB a Head returned (viewer3d.html). The model's bytes may come from
// another computer, so the page is a sandbox on an origin of its own, as page previews are, and
// may only load three.js from jsDelivr and the model's own textures (blob: and data:). The chat
// hands it the bytes; it can't reach Chimera, and a model that points at web addresses gets
// nothing from them.

import (
	_ "embed"
	"net/http"
)

//go:embed viewer3d.html
var viewer3dHTML []byte

const viewer3dCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' https://cdn.jsdelivr.net; " +
	"style-src 'unsafe-inline'; img-src blob: data:; connect-src blob: data:"

func serveViewer3D(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", viewer3dCSP)
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	if inChat(r) { // with what the Effects over it need (page_tools.go)
		_, _ = w.Write([]byte(firstInHead(string(viewer3dHTML), "<script>"+pageToolsJS+"</script>")))
		return
	}
	_, _ = w.Write(viewer3dHTML)
}
