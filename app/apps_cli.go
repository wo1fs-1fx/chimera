package main

// chimera --try-app <an app's id, or a folder with a card.json> '{"action": "..."}': one call to an app's tool, the
// way a model's goes, for whoever writes a card. It prints what a model reads of the app, puts the question the
// person would get in the terminal, and prints what the model would get back. New files go in the folder it's run in.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
)

// unknownField names the first field of a card that Chimera doesn't know: one that's spelled another way does nothing.
func unknownField(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(&appCard{})
}

func runTryAppCLI(dataDir, which string, args []string) int {
	// Of the person's own Chimera only their cards are read. This one has a folder of its own, kept from one try to
	// the next, as what an app keeps is.
	own := filepath.Join(os.TempDir(), "chimera-try-app")
	if err := os.MkdirAll(own, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	a := NewApp(own, 0, 0, "http://127.0.0.1:1")
	a.tools.refreshPython()
	s := NewAppStore(a, dataDir)
	a.apps = s
	if fi, err := os.Stat(which); err == nil && fi.IsDir() {
		file := filepath.Join(which, "card.json")
		if !fileExists(file) {
			file = filepath.Join(which, "chimera-card.json")
		}
		b, err := os.ReadFile(file)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		c, err := readCard(b)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", file, err)
			return 2
		}
		c.dir, _ = filepath.Abs(filepath.Dir(file))
		if err := unknownField(b); err != nil {
			fmt.Fprintf(os.Stderr, "Note: %v. Chimera passes over it.\n", err)
		}
		h, ok := s.findApp(c, spotlight(c.Find[thisSystem()].Bundle))
		if !ok {
			fmt.Fprintf(os.Stderr, "%s isn't on this computer.\n", c.Name)
			return 1
		}
		s.here, s.set = []appHere{h}, appsSet{On: map[string]string{c.ID: h.path}}
		which = c.ID
	} else {
		s.here = s.look()
	}
	h, _, ok := s.get(which)
	if !ok {
		fmt.Fprintf(os.Stderr, "There's no app called %q here. These are:\n", which)
		for _, h := range s.here {
			fmt.Fprintf(os.Stderr, "  %s (%s), %s\n", h.card.ID, h.card.Name, h.path)
		}
		return 1
	}
	def := h.card.def(h.works)
	fmt.Printf("%s %s, %s\n%s\nWhat a model reads of it (%d bytes):\n%s\n", h.card.Name, h.version, h.path, h.why, len(def), def)
	call := strings.TrimSpace(strings.Join(args, " "))
	if call == "" {
		return 0
	}
	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	sess := a.sessions.New()
	sess.Title, sess.Folder = "Trying "+h.card.Name, cwd
	if err := a.sessions.Save(sess); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	defer func() { _ = a.sessions.Delete(sess.ID) }()
	gen := &generation{id: randomID(6), sessionID: sess.ID, status: "running", subs: map[chan genEvent]struct{}{}}
	_, events := gen.Subscribe()
	go func() {
		in := bufio.NewReader(os.Stdin)
		for ev := range events {
			if ev.Type != "ask" || ev.Ask == nil {
				continue
			}
			fmt.Printf("\n%s\n", ev.Ask.Title)
			for _, l := range ev.Ask.Lines {
				fmt.Println("  " + l)
			}
			if ev.Ask.Code != "" {
				fmt.Println("  ---\n" + ev.Ask.Code + "\n  ---")
			}
			fmt.Printf("[y] %s, [n] Don't allow: ", ev.Ask.Yes)
			said, _ := in.ReadString('\n')
			_ = gen.answer(ev.Ask.ID, AskAnswer{Yes: strings.HasPrefix(strings.ToLower(strings.TrimSpace(said)), "y")})
		}
	}()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ts := &toolSet{app: a, engine: "a model", folder: cwd, set: toolSetDesk, names: []string{}, cards: []ToolCard{{ID: h.card.ID, Def: def}},
		permits: &permits{app: a, gen: gen, chat: sess.ID}, status: func(s string) { fmt.Fprintln(os.Stderr, "  "+s) }, emit: func(genEvent) {}}
	words, shown, bad := ts.run(ctx, h.card.ID, json.RawMessage(call))
	fmt.Printf("\nWhat the model gets:\n%s\n\nThe chat's line: %s\n", words, shown)
	if bad {
		return 1
	}
	return 0
}
