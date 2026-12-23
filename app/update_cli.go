package main

// What Chimera's program does about updates from a terminal, or for itself:
//
//	chimera --add-update <folder or zip>    takes an update; the Chimera that's running offers it
//	chimera --update-key make <file>        makes the key updates are signed with
//	chimera --update-key public <file>      prints its public half
//	chimera --make-update <key file> <build stamp> <folder> <zip> <system>=<app or program> ...
//	                                        makes an update from builds (build.sh does this)
//	chimera --finish-update <plan>          puts an update in place while Chimera isn't running
//	                                        (update_swap.go starts it, nobody else)

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// updateFlags names them for --help. runUpdateCLI takes them first.
func updateFlags(flags *flag.FlagSet) {
	flags.String("add-update", "", "take an update for Chimera (the folder or zip build.sh made); the Chimera that's running on the data folder offers it on its Network page, and exit")
	flags.String("update-key", "", "\"make <file>\" makes the key updates are signed with, \"public <file>\" prints its public half, and exit")
}

// runUpdateCLI does what the arguments ask for about updates: false when they ask for something else.
func runUpdateCLI(args []string, out, errs io.Writer) (code int, ok bool) {
	word, rest := "", []string(nil)
	for i, arg := range args {
		name, value, given := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(arg, "-"), "-"), "=")
		if strings.HasPrefix(arg, "-") && slices.Contains([]string{"add-update", "update-key", "make-update", "finish-update"}, name) {
			word = name
			if given {
				rest = append(rest, value)
			}
			rest = append(rest, args[i+1:]...)
			rest = append(rest, args[:i]...)
			break
		}
	}
	if word == "" {
		return 0, false
	}
	fail := func(err error) (int, bool) {
		fmt.Fprintln(errs, sentence(err.Error()))
		return 1, true
	}
	switch word {
	case "add-update":
		dir := defaultDataDir()
		var file string
		for i := 0; i < len(rest); i++ {
			switch {
			case strings.TrimLeft(rest[i], "-") == "data-dir" && i+1 < len(rest):
				i++
				dir = rest[i]
			case strings.HasPrefix(strings.TrimLeft(rest[i], "-"), "data-dir="):
				_, dir, _ = strings.Cut(rest[i], "=")
			case file == "":
				file = rest[i]
			}
		}
		if file == "" {
			return fail(fmt.Errorf("which update? chimera --add-update <the folder or zip build.sh made>"))
		}
		return addUpdateCLI(dir, file, out, errs), true

	case "update-key":
		if len(rest) != 2 || rest[0] != "make" && rest[0] != "public" {
			return fail(fmt.Errorf("say chimera --update-key make <file>, or chimera --update-key public <file>"))
		}
		if rest[0] == "make" {
			key, err := makeUpdateKey(rest[1])
			if err != nil {
				return fail(err)
			}
			fmt.Fprintf(out, "The key is in %s. Keep it to yourself, and keep a copy somewhere safe: updates can only be signed with it.\nIts public half: %s\n", rest[1], publicWords(key))
			return 0, true
		}
		key, err := readUpdateKey(rest[1])
		if err != nil {
			return fail(err)
		}
		fmt.Fprintln(out, publicWords(key))
		return 0, true

	case "make-update":
		if len(rest) < 5 {
			return fail(fmt.Errorf("say chimera --make-update <key file> <build stamp> <folder> <zip> <system>=<app or program> ..."))
		}
		key, err := readUpdateKey(rest[0])
		if err != nil {
			return fail(err)
		}
		systems := map[string]string{}
		for _, s := range rest[4:] {
			name, from, ok := strings.Cut(s, "=")
			if !ok {
				return fail(fmt.Errorf("%s doesn't say which system it's for", s))
			}
			systems[name] = from
		}
		m, err := makeUpdate(key, rest[1], rest[2], systems)
		if err == nil {
			err = zipUpdate(rest[2], rest[3], m.builtTime())
		}
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(out, "An update to %s (built %s) for %s is in %s, and as one file in %s\n", m.name(), m.Built, strings.Join(m.platforms(), ", "), rest[2], rest[3])
		return 0, true

	case "finish-update":
		if len(rest) == 0 {
			return 1, true
		}
		return runFinishUpdate(rest[0], len(rest) > 1 && rest[1] == finishGoOn), true
	}
	return 0, false
}

// addUpdateCLI puts an update into a data folder and tells the Chimera that runs on it.
func addUpdateCLI(dir, file string, out, errs io.Writer) int {
	s := newUpdateStore(dir)
	m, err := s.add(file, Version, buildStamp)
	if err != nil {
		fmt.Fprintf(errs, "%s can't be taken: %s\n", filepath.Base(file), sentence(err.Error()))
		return 1
	}
	if p := s.offered(); p != nil && p.manifest.Built != m.Built {
		fmt.Fprintf(errs, "%s was built %s, and a newer one is here already, built %s. Chimera offers that one.\n", filepath.Base(file), m.Built, p.manifest.Built)
		return 1
	}
	fmt.Fprintf(out, "%s, built %s, is ready.\n", m.name(), m.Built)
	c, running := findRunning(dir, defaultUIPort)
	if !running {
		fmt.Fprintln(out, "Open Chimera to update this computer, and the others in its network.")
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := localCall(ctx, c.Port, http.MethodPost, "/api/updates/look", nil, nil); err != nil {
		fmt.Fprintf(out, "%s is running, and will notice it in a while (%v).\n", c.name(), err)
		return 0
	}
	fmt.Fprintln(out, "Chimera offers it now, on its Network page.")
	return 0
}
