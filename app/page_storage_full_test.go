package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What's too big to keep is refused as in a browser, and the page's own line that asked is told: the round finds it, and
// check_page says where it is.
func TestASaveThatDoesntFitIsAFaultOfThePage(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const page = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Sketch</title></head>
<body><h1>Sketch</h1><button id="save">Save</button><p id="said"></p>
<script>
const picture = () => "data:image/png;base64," + "A".repeat(6 * 1024 * 1024);
document.getElementById("save").onclick = () => {
  localStorage.setItem("sketch", picture());
  document.getElementById("said").textContent = "Saved";
};
</script></body></html>`
	if r := triedAlone(triedPage{html: page}); len(r.Faults) != 1 || !strings.Contains(faultsSaid(r), "exceeded the quota") || !strings.Contains(faultsSaid(r), "line 7") {
		t.Errorf("the round, Save pressed: %d faults: %s", len(r.Faults), faultsSaid(r))
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "index.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1"), folder: folder, set: toolSetVersion}
	if got, _, _ := toolCall(t, ts, "check_page", `{"path":"index.html","steps":[{"click":"Save"}]}`); !strings.Contains(got, "exceeded the quota. (`index.html`, line 7, column 16)") {
		t.Errorf("check_page: %.900s", got)
	}
}
