package main

import (
	"bytes"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A settings file that a crash left without its words doesn't make this a new computer, nor the host's one a new network.
func TestAComputerStaysItselfWhenItsFilesAreSpoilt(t *testing.T) {
	for name, spoilt := range map[string]string{"empty": "", "zeros": strings.Repeat("\x00", 300), "cut off": `{"device_id": "abc", "tok`} {
		dir := t.TempDir()
		was := loadConfig(dir)
		was.HubAddress, was.Token, was.MaxSlots, was.SetupDone = "100.101.102.103:7480", "secret", 2, true
		if err := saveConfig(dir, was); err != nil {
			t.Fatal(err)
		}
		loadConfig(dir) // a start
		if err := os.WriteFile(configPath(dir), []byte(spoilt), 0o600); err != nil {
			t.Fatal(err)
		}
		if c := loadConfig(dir); c.DeviceID != was.DeviceID || c.Token != "secret" || c.MaxSlots != 2 || !c.SetupDone {
			t.Errorf("%s: %+v", name, c)
		}
		if b, err := os.ReadFile(configPath(dir) + ".unreadable"); err != nil || string(b) != spoilt {
			t.Errorf("%s: the spoilt one isn't kept: %q %v", name, b, err)
		}

		path := filepath.Join(dir, "hub.json")
		h := NewHub(path, 1)
		h.mu.Lock()
		h.st.Devices["d1"] = &hubDevice{ID: "d1", Name: "Mini", Token: "its token"}
		h.saveLocked()
		h.mu.Unlock()
		NewHub(path, 1)
		if err := os.WriteFile(path, []byte(spoilt), 0o600); err != nil {
			t.Fatal(err)
		}
		if again := NewHub(path, 1); again.HubID() != h.HubID() || again.Invite() != h.Invite() || again.tokens["its token"] != "d1" {
			t.Errorf("%s: the host came back as another network", name)
		}
	}

	// Nothing to fall back on: a new computer, with what a new one has.
	dir := t.TempDir()
	if err := os.WriteFile(configPath(dir), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if c := loadConfig(dir); !c.AutoStartOllama || !c.AppWindow || c.MaxSlots != 1 || c.DeviceID == "" {
		t.Errorf("as a new one: %+v", c)
	}
	// One value of another kind (another version's) isn't a spoilt file: the rest counts.
	if err := os.WriteFile(configPath(dir), []byte(`{"device_id": "kept", "max_slots": "two"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c := loadConfig(dir); c.DeviceID != "kept" {
		t.Errorf("another version's: %+v", c)
	}
}

func TestAFilesWordsAreOnTheDriveBeforeItsName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chat.json")
	must(t, writeFileAtomic(path, []byte("before")))
	handed := false
	must(t, writeFileFirst(path, []byte("after"), func(f *os.File) error {
		words, _ := os.ReadFile(f.Name())
		there, _ := os.ReadFile(path)
		handed = f.Name() != path && string(words) == "after" && string(there) == "before"
		return nil
	}))
	if b, _ := os.ReadFile(path); !handed || string(b) != "after" {
		t.Fatalf("handed to the drive first: %v; the file: %q", handed, b)
	}
}

func TestAChatThatCantBeReadIsLeftAsItIsAndSaidOnce(t *testing.T) {
	s := NewSessionStore(t.TempDir())
	good, spoilt := s.New(), s.New()
	good.Title, spoilt.Title = "Pears", "Plums"
	must(t, s.Save(good))
	must(t, s.Save(spoilt))
	whole, _ := os.ReadFile(s.path(spoilt.ID))
	must(t, os.WriteFile(s.path(spoilt.ID), whole[:len(whole)/2], 0o600))
	var said bytes.Buffer
	log.SetOutput(&said)
	defer log.SetOutput(os.Stderr)
	for range 3 {
		if l := s.List(); len(l) != 1 || l[0].Title != "Pears" {
			t.Fatalf("the list: %+v", l)
		}
	}
	if b, _ := os.ReadFile(s.path(spoilt.ID)); strings.Count(said.String(), spoilt.ID+".json can't be read") != 1 || !bytes.Equal(b, whole[:len(whole)/2]) {
		t.Fatalf("the log: %s", &said)
	}
	must(t, os.WriteFile(s.path(spoilt.ID), whole, 0o600)) // put right, from a backup say
	if l := s.List(); len(l) != 2 {
		t.Fatalf("put right it isn't there again: %+v", l)
	}
}

// On Windows a virus scanner or a backup may have a file open just as it's saved again: that takes a moment longer, and
// loses nothing.
func TestAFileThatIsHeldOpenIsSavedAMomentLater(t *testing.T) {
	was, held := rename, holdsOpen
	t.Cleanup(func() { rename, holdsOpen = was, held })
	dir := t.TempDir()
	path := filepath.Join(dir, "chat.json")
	if err := writeFileAtomic(path, []byte("before")); err != nil {
		t.Fatal(err)
	}
	fails := 0
	rename = func(from, to string) error {
		if fails--; fails >= 0 {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("Access is denied.")}
		}
		return os.Rename(from, to)
	}
	for _, one := range []struct {
		windows bool
		fails   int
		want    string
	}{{true, 3, "after"}, {true, 100, "before"}, {false, 1, "before"}} {
		holdsOpen, fails = one.windows, one.fails
		if err := os.WriteFile(path, []byte("before"), 0o600); err != nil {
			t.Fatal(err)
		}
		err := writeFileAtomic(path, []byte("after"))
		if b, _ := os.ReadFile(path); string(b) != one.want || (err == nil) != (one.want == "after") || fileExists(path+".tmp") {
			t.Errorf("%+v: %q, %v", one, b, err)
		}
	}
	// What was downloaded may be read through for longer, and gets that long.
	holdsOpen = true
	tries := 0
	if err := stubborn(func() error {
		if tries++; tries < 3 {
			return errors.New("it's in use")
		}
		return nil
	}); err != nil || tries != 3 {
		t.Errorf("after %d tries: %v", tries, err)
	}
}
