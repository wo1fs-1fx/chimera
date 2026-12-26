package main

// The line between Chimera's program and the window it's shown in. On a Mac the app that opens is
// a small window program (window/mac: a real window, the menus, the Dock icon); it starts this
// program with --shell mac and holds both ends of its standard input and output. This program
// writes lines that start with "CHIMERA " and go on as JSON (shellSays); the window program writes
// single words (shellWords). The line also ties their lives together: when the window program ends
// without a word (it was forced to quit, or it crashed) this one finishes what it's in the middle
// of and quits too, rather than going on lending the computer with nothing on the screen to say so.
//
// A Chimera started without --shell (from a terminal, by systemd, a test) has no line, and every
// method here does nothing on a nil *shellLine.

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// shellSays is a line to the window program.
type shellSays struct {
	// Type: "ready" (the interface answers on Port), "other" (another copy runs on this data folder:
	// show that one), "busy" (an older copy does, and it's in the middle of Work: "replace" or "leave"
	// answers it, and it's asked again until it's free), "waiting" (for a copy that's still ending, or doesn't
	// answer: hangs.go), "show" (come forward), "pick" (a folder, with
	// the system's own dialog: Text is what it's for, and "picked" with ID and the path answers it),
	// "asking" (Count chats wait for the person's answer, Text is the first question), "updating" (may an
	// update close the window? update_window.go), "desk" (something of this Mac's for the computer tool: Why
	// says what, and "did" with ID answers it: desk.go), "quitting" (Why), or "stuck" (Text says why it can't
	// start, PID which copy doesn't answer and may be ended: hangs.go).
	Type    string `json:"type"`
	Port    int    `json:"port,omitempty"`
	PID     int    `json:"pid,omitempty"`
	Version string `json:"version,omitempty"`
	Built   string `json:"built,omitempty"`
	Name    string `json:"name,omitempty"`
	Shell   string `json:"shell,omitempty"` // the other copy has a window program of its own
	Hidden  bool   `json:"hidden,omitempty"`
	Behind  bool   `json:"behind,omitempty"` // "ready" after an update: the window opens, but doesn't come forward
	Full    bool   `json:"full,omitempty"`   // or it fills the screen, as it did
	// "ready" after an update: the windows that were open beside it, to be opened again (live_beside.go).
	Beside []besideWindow `json:"beside,omitempty"`
	Work   []string       `json:"work,omitempty"`
	Why    string         `json:"why,omitempty"`
	Text   string         `json:"text,omitempty"`
	File   bool           `json:"file,omitempty"` // "pick": a file, not a folder
	ID     int            `json:"id,omitempty"`
	Count  int            `json:"count,omitempty"`
}

type shellLine struct {
	kind string // mac, linux, windows
	out  io.Writer

	mu       sync.Mutex
	gone     bool // the window program has ended
	isHidden bool // its window is put away
	picks    map[int]chan string
	pickNext int
	updating chan string          // who waits for its answer to "updating"
	did      map[int]chan deskDid // what askDesk waits for, numbered with the picks

	quitAsked chan struct{} // closed when it asks this program to quit
	lost      chan struct{} // closed when it ends without a word
	answers   chan string   // its answers to "busy"
}

// newShellLine takes the line up: kind is --shell's, in and out are its two pipes.
func newShellLine(kind string, in io.Reader, out io.Writer) *shellLine {
	s := &shellLine{kind: kind, out: out, quitAsked: make(chan struct{}), lost: make(chan struct{}), answers: make(chan string, 4)}
	go s.listen(in)
	return s
}

// stdShellLine is the line for a program started with --shell.
func stdShellLine(kind string) *shellLine {
	if kind == "" {
		return nil
	}
	// A write to a standard output nobody reads any more ends a program by default: here it only
	// means that the window has gone. (Asked for rather than ignored: programs Chimera starts would
	// go on ignoring it too.)
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	return newShellLine(kind, os.Stdin, os.Stdout)
}

func (s *shellLine) listen(in io.Reader) {
	asked := false
	sc := bufio.NewScanner(in)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		word, rest, _ := strings.Cut(strings.TrimSpace(sc.Text()), " ")
		switch word {
		case "quit":
			if !asked {
				asked = true
				close(s.quitAsked)
			}
		case "replace", "leave":
			select {
			case s.answers <- word:
			default:
			}
		case "shown", "hidden":
			s.mu.Lock()
			s.isHidden = word == "hidden"
			s.mu.Unlock()
		case "picked":
			var p struct {
				ID   int    `json:"id"`
				Path string `json:"path"`
			}
			if json.Unmarshal([]byte(rest), &p) == nil {
				s.mu.Lock()
				if ch := s.picks[p.ID]; ch != nil {
					ch <- p.Path
					delete(s.picks, p.ID)
				}
				s.mu.Unlock()
			}
		case "updating":
			s.heardUpdating(rest)
		case "did":
			s.heardDesk(rest)
		}
	}
	s.mu.Lock()
	s.gone = true
	for id, ch := range s.picks {
		ch <- ""
		delete(s.picks, id)
	}
	for id, ch := range s.did {
		close(ch)
		delete(s.did, id)
	}
	s.mu.Unlock()
	if !asked {
		close(s.lost)
	}
}

// say writes a line to the window program: false when there's none to hear it.
func (s *shellLine) say(m shellSays) bool {
	if s == nil {
		return false
	}
	b, err := json.Marshal(m)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone {
		return false
	}
	_, err = s.out.Write(append(append([]byte("CHIMERA "), b...), '\n'))
	return err == nil
}

// kindNow is the window program that runs this one, "" when there's none (any more).
func (s *shellLine) kindNow() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone {
		return ""
	}
	return s.kind
}

func (s *shellLine) hidden() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isHidden && !s.gone
}

// askReplace asks the window program whether an older copy that's in the middle of something may be
// cut off, and gives it a few seconds to answer: "replace", "leave", or "" (not yet: claimFolder
// looks at the copy again, and takes its place by itself once it's free).
func (s *shellLine) askReplace(c runningCopy, work []string) string {
	s.say(shellSays{Type: "busy", Port: c.Port, PID: c.PID, Version: c.Version, Built: c.Built, Name: c.name(), Work: work})
	select {
	case a := <-s.answers:
		return a
	case <-s.quitAsked:
		return "leave"
	case <-s.lost:
		return "leave"
	case <-time.After(3 * time.Second):
		return ""
	}
}

// pickFolder has the window program show the system's own folder dialog: "" when it's cancelled, ok
// false when there's no window program to show it.
func (s *shellLine) pickFolder(ctx context.Context, what string) (path string, ok bool) {
	return s.pick(ctx, what, false)
}

// pick is pickFolder, or the same dialog for a file.
func (s *shellLine) pick(ctx context.Context, what string, file bool) (path string, ok bool) {
	if s.kindNow() != "mac" {
		return "", false
	}
	ch := make(chan string, 1)
	s.mu.Lock()
	if s.picks == nil {
		s.picks = map[int]chan string{}
	}
	s.pickNext++
	id := s.pickNext
	s.picks[id] = ch
	s.mu.Unlock()
	if s.say(shellSays{Type: "pick", ID: id, Text: what, File: file}) {
		select {
		case path = <-ch:
			return path, true
		case <-ctx.Done():
		}
	}
	s.mu.Lock()
	delete(s.picks, id)
	s.mu.Unlock()
	return "", ctx.Err() != nil
}

// ---------- with a running Chimera ----------

// followShell does what the window program asks for until Chimera quits.
func (a *App) followShell() {
	if a.shell == nil {
		return
	}
	select {
	case <-a.shell.quitAsked:
		log.Printf("The window asked Chimera to quit")
		a.QuitFor("asked")
	case <-a.shell.lost:
		a.leftAlone()
	case <-a.quit:
	}
}

// How long a Chimera whose window program has gone waits for another to take it up, how long nothing
// may be under way before it quits, and how long it finishes things at most.
var (
	aloneGrace = 10 * time.Second
	aloneFree  = 5 * time.Second
	aloneMost  = 20 * time.Minute
	aloneLook  = time.Second
)

// leftAlone winds Chimera down after its window program ended without a word: it takes no new work
// for the network, finishes what it's in the middle of and quits. Opening Chimera again meanwhile
// starts a new copy, which takes this one's place and goes on lending if this one was. As long as a
// window on this computer shows it (a browser, say), it stays.
func (a *App) leftAlone() {
	lending, draining := a.node.Lending()
	a.aloneLending.Store(lending && !draining)
	a.alone.Store(true)
	log.Printf("Chimera's window program has ended; finishing what's under way, then quitting")
	a.noteRunning()
	free, most := time.Now().Add(aloneGrace), time.Now().Add(aloneMost)
	drained := false
	for {
		select {
		case <-a.quit:
			return
		case <-time.After(aloneLook):
		}
		if a.windows.Load() > 0 || time.Now().Before(free) && !drained {
			if a.windows.Load() > 0 {
				free = time.Now().Add(aloneFree)
			}
			continue
		}
		if !drained {
			drained = true
			a.node.Disconnect("finish")
			free = time.Now().Add(aloneFree)
			continue
		}
		if work := a.inTheWay(); len(work) > 0 && (time.Now().Before(most) || slices.ContainsFunc(work, func(it workItem) bool { return it.Never })) {
			free = time.Now().Add(aloneFree)
			continue
		}
		if time.Now().Before(free) {
			continue
		}
		log.Printf("Nothing is left to finish; quitting")
		a.QuitFor("alone")
		return
	}
}

// showWindow brings Chimera's own window forward: false when it has none to bring.
func (a *App) showWindow() bool { return a.shell.say(shellSays{Type: "show"}) }
