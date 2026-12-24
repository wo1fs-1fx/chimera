package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// The signature that has macOS take every build for one app (packaging/signature.sh) is made once, can be read by its
// owner alone and says nothing but "Chimera". Two programs signed with it are the same app to macOS, and signing leaves
// the person's keychains, and the temporary folder, as they were.
func TestEveryBuildCarriesOneSignature(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("macOS's alone")
	}
	said := func(name string, args ...string) (string, error) {
		out, err := exec.Command(name, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	keychains := func() string {
		list, _ := said("security", "list-keychains", "-d", "user")
		first, _ := said("security", "default-keychain", "-d", "user")
		return list + "\n" + first
	}
	was, tmp, dir := keychains(), t.TempDir(), t.TempDir()
	t.Setenv("TMPDIR", tmp)
	const script = "packaging/signature.sh"
	file := filepath.Join(dir, "my signature.pem")
	if out, err := said(script, "make", file); err != nil {
		t.Fatalf("make: %v %s", err, out)
	}
	made, err := os.ReadFile(file)
	if fi, serr := os.Stat(file); err != nil || serr != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("it's for its owner alone: %v %v %v", err, serr, fi)
	}
	if out, err := said(script, "make", file); err == nil || !strings.Contains(out, "is there already") {
		t.Errorf("made a second time: %v %s", err, out)
	}
	if now, _ := os.ReadFile(file); string(now) != string(made) {
		t.Error("the second try changed it")
	}
	if out, _ := said("/usr/bin/openssl", "x509", "-in", file, "-noout", "-subject", "-issuer"); regexp.MustCompile(`\s`).ReplaceAllString(out, "") != "subject=/CN=Chimeraissuer=/CN=Chimera" {
		t.Errorf("it says %q", out)
	}
	name, err := said(script, "name", file)
	if err != nil || !regexp.MustCompile(`^[0-9A-F]{40}$`).MatchString(name) {
		t.Fatalf("its name: %q %v", name, err)
	}

	program := func(of, as string, sign ...string) string { // one build of an app, signed
		p := filepath.Join(dir, as)
		b, err := os.ReadFile(of)
		if err == nil {
			err = os.WriteFile(p, b, 0o755)
		}
		if err != nil {
			t.Fatal(err)
		}
		if out, err := said(sign[0], append(sign[1:], "-i", "local.chimera.try", p)...); err != nil {
			t.Fatalf("%s: %v %s", as, err, out)
		}
		return p
	}
	first, second := program("/usr/bin/true", "first build", script, "with", file), program("/usr/bin/false", "second build", script, "with", file)
	adHoc := program("/usr/bin/true", "signed ad hoc", "codesign", "--force", "-s", "-")
	// What macOS keeps with a permission: what it knows the app by.
	out, _ := said("codesign", "-d", "-r-", first)
	_, known, _ := strings.Cut(out, "designated => ")
	known, _, _ = strings.Cut(known, "\n")
	if want := `identifier "local.chimera.try" and certificate leaf = H"` + strings.ToLower(name) + `"`; known != want {
		t.Fatalf("macOS knows it by %q, not %q", known, want)
	}
	for p, same := range map[string]bool{first: true, second: true, adHoc: false} {
		if out, err := said("codesign", "--verify", "--strict", "-R="+known, p); (err == nil) != same {
			t.Errorf("%s is the same app: %v, %s", filepath.Base(p), err == nil, out)
		}
	}
	if now := keychains(); now != was {
		t.Errorf("the person's keychains were %s\nand are %s", was, now)
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	if out, err := said(script, "with", filepath.Join(dir, "none.pem"), first); err == nil || !strings.Contains(out, "There's no signature in") {
		t.Errorf("without one: %v %s", err, out)
	}
}
