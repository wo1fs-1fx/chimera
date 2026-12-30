package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A model that tests its contact page has check_page press Send. That opens nobody's mail program: the address in the page is
// one that no program takes there, and the model hears of it as it wrote it. (Nothing is pressed here: with the real address it
// would open.)
func TestCheckPageOpensNoMail(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	folder := t.TempDir()
	page := triedHTML("<a id=a href=\"mailto:hello@example.com\">Write</a>", "const to = 'mailto:hello@example.com';")
	if err := os.WriteFile(filepath.Join(folder, "contact.html"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := &toolSet{app: &App{dataDir: t.TempDir()}, engine: "Fake Flash", folder: folder, set: toolSetSteps}
	res, _, bad := toolCall(t, ts, "check_page", `{"path":"contact.html","wait_seconds":0.2,"steps":[{"do":"read","js":"[a.protocol.length, to.length, a.href].join(' | ')"}]}`)
	if bad || !strings.Contains(res, "9 | 26 | mailto:hello@example.com") {
		t.Errorf("the page has an address that a mail program takes: %s", res)
	}
}
