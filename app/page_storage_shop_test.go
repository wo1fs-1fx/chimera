package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shop as Chimera 1.5.5 brought it, and changed by somebody since: its own old test, which says that storage is refused
// here, doesn't take it from the models.
func TestAChangedShopPassesItsOldTest(t *testing.T) {
	if chromePath() == "" {
		t.Skip("no Chrome here")
	}
	const old = `T.assert((() => { try { localStorage.length; return false; } catch (e) { return true; } })() && save() === false, "here the sandbox refuses storage, and the shop works without it");
const real = Object.getOwnPropertyDescriptor(window, "localStorage"), kept = {};
`
	dir := filepath.Join(t.TempDir(), "storefront")
	if err := os.CopyFS(dir, os.DirFS("skills/storefront")); err != nil {
		t.Fatal(err)
	}
	test, md := filepath.Join(dir, "tests", "storefront.test.js"), filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(test)
	if err != nil {
		t.Fatal(err)
	}
	from, to := strings.Index(string(b), "const real = Object.getOwnPropertyDescriptor"), strings.Index(string(b), "Object.defineProperty(window, \"localStorage\", { configurable: true, get: () => ({")
	if from < 0 || to < from {
		t.Fatal("its test has changed: put the old lines in another way")
	}
	if err := os.WriteFile(test, []byte(string(b[:from])+old+string(b[to:])), 0o644); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(md)
	if err := os.WriteFile(md, append(b, "\nOur shop is called Acme Mugs.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	if c := checkSkillDir(nil, dir); c.Status != "passed" {
		t.Errorf("it isn't given to models any more: %s %s", c.Status, c.Why)
	}
}
