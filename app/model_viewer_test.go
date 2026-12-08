package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
)

// The 3D preview's page runs a model's bytes from any computer, so it must always go out as a
// sandbox on its own origin that can reach nothing but three.js, and never as a plain page.
func TestTheModelViewerIsSandboxed(t *testing.T) {
	w := httptest.NewRecorder()
	serveViewer3D(w, httptest.NewRequest(http.MethodGet, "/model-viewer", nil))
	csp := w.Header().Get("Content-Security-Policy")
	for _, want := range []string{"sandbox allow-scripts;", "default-src 'none'", "connect-src blob: data:"} {
		if !strings.Contains(csp, want) {
			t.Errorf("Content-Security-Policy %q lacks %q", csp, want)
		}
	}
	if strings.Contains(csp, "allow-same-origin") || !strings.Contains(w.Body.String(), "chimera-3d-ready") {
		t.Errorf("unexpected page or policy: %q", csp)
	}
	if _, err := webFS.Open("web/viewer3d.html"); err == nil {
		t.Error("the viewer is also served as a plain page from web/")
	}
}

// The 3D preview draws a frame only when something changes (the model arrives, the camera
// turns, the frame is resized) and keeps drawing only while a clip plays or the camera eases
// after a drag; a second model message is ignored (testdata/web_viewer3d_test.js, with Node).
// Drawn at every refresh, a still room kept FX4's GPU about 45% busy on its 360 Hz screen.
func TestTheModelViewerDrawsOnlyWhenSomethingChanges(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node to run the viewer's code with")
	}
	out, err := exec.Command(node, "testdata/web_viewer3d_test.js").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
