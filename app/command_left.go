package main

// Commands left running (run_command): a server a model started goes on after its call, and after the reply, so the
// person can use the page it serves and the model can look at it. Each has a number in its chat, its address and a
// Stop: under the chat's newest reply, and in the list of what's under way (work.go). One ends by itself, with
// Stop, with its chat, when nothing has been heard of it for some hours, and with Chimera.

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	commandIdle  = 4 * time.Hour  // how long one is left when nobody uses it (tests set their own)
	commandGone  = time.Hour      // and how long one that ended can still be asked about
	commandCache = int64(6 << 30) // what the tools' caches may take in all, as Chimera starts
)

const (
	commandsAChat = 4  // left running in one chat
	commandsAll   = 12 // and in all of them
)

// leftCommand is one.
type leftCommand struct {
	id     string
	n      int // its number in its chat
	chat   string
	line   string
	folder string // its real path
	run    *cmdRun
	used   time.Time // when it was last asked about, by the model or by its page being checked
	unused bool      // nobody used it for commandIdle, so Chimera stopped it
}

// url is where it serves.
func (l *leftCommand) url() string {
	if l.run.port == 0 {
		return ""
	}
	return fmt.Sprintf("http://localhost:%d", l.run.port)
}

// commandStore is every command left running. Its zero value is an empty one.
type commandStore struct {
	mu    sync.Mutex
	list  []*leftCommand
	given map[string]int    // each chat's last number
	hint  map[string]string // what the next question about a command offers: it failed for want of it (commandKey)
}

// commandView is one, for the page.
type commandView struct {
	ID      string    `json:"id"`
	N       int       `json:"n"`
	Session string    `json:"session"`
	Command string    `json:"command"`
	Folder  string    `json:"folder"`
	URL     string    `json:"url,omitempty"`
	Wide    bool      `json:"wide,omitempty"` // other devices on the network can reach it: the person let them
	Since   time.Time `json:"since"`
}

func (s *commandStore) views() []commandView {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []commandView
	for _, l := range s.list {
		if !l.run.over() {
			out = append(out, commandView{ID: l.id, N: l.n, Session: l.chat, Command: visibleCode(l.line), Folder: tellPath(l.folder), URL: l.url(), Wide: l.run.wide, Since: l.run.began})
		}
	}
	return out
}

// keep adds a command that's left running, with the next number of its chat.
func (a *App) keepCommand(chat, line, folder string, run *cmdRun) *leftCommand {
	s := &a.commands
	s.mu.Lock()
	if s.given == nil {
		s.given = map[string]int{}
	}
	s.given[chat]++
	l := &leftCommand{id: run.id, n: s.given[chat], chat: chat, line: line, folder: folder, run: run, used: time.Now()}
	s.list = append(s.list, l)
	s.mu.Unlock()
	run.mem.stop() // it may run for hours: no looking every second for that long
	go a.watchCommand(l, commandIdle, commandGone)
	a.notify()
	return l
}

// watchCommand waits for one to end, or to have been of no use for idle; gone later it's forgotten.
func (a *App) watchCommand(l *leftCommand, idle, gone time.Duration) {
	defer func() { time.AfterFunc(gone, func() { a.commands.forget(l) }) }()
	every := min(time.Minute, max(idle/8, 10*time.Millisecond))
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-l.run.exited:
			if !groupThere(l.run.cmd) {
				l.run.stop() // what's left of it: its folder, its doors
				a.notify()
				return
			}
			<-t.C // its shell went and the server goes on
			if l.run.port == 0 || !answersHere(l.run.port) {
				l.run.stop()
				a.notify()
				return
			}
		case <-t.C:
		}
		a.commands.mu.Lock()
		l.unused = l.run.out.quiet() > idle && time.Since(l.used) > idle
		stop := l.unused
		a.commands.mu.Unlock()
		if stop {
			l.run.stop()
			a.notify()
			return
		}
	}
}

// commandsOf are a chat's, those that have ended and weren't told of yet included.
func (s *commandStore) of(chat string) (out []*leftCommand) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.list {
		if l.chat == chat {
			out = append(out, l)
		}
	}
	return out
}

// wasUnused says whether one was stopped since nobody used it.
func (s *commandStore) wasUnused(l *leftCommand) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return l.unused
}

// touch keeps one from counting as idle.
func (s *commandStore) touch(l *leftCommand) {
	s.mu.Lock()
	l.used = time.Now()
	s.mu.Unlock()
}

// going is how many run on, in a chat ("": in all of them).
func (s *commandStore) going(chat string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, l := range s.list {
		if (chat == "" || l.chat == chat) && !l.run.over() {
			n++
		}
	}
	return n
}

// forget takes one out of the list.
func (s *commandStore) forget(l *leftCommand) {
	s.mu.Lock()
	s.list = slices.DeleteFunc(s.list, func(o *leftCommand) bool { return o == l })
	s.mu.Unlock()
}

// stopCommands stops the ones pick says, side by side, and forgets them.
func (a *App) stopCommands(pick func(*leftCommand) bool) (n int) {
	a.commands.mu.Lock()
	list := slices.Clone(a.commands.list)
	a.commands.mu.Unlock()
	var wg sync.WaitGroup
	for _, l := range list {
		if pick(l) {
			n++
			wg.Add(1)
			go func() { defer wg.Done(); l.run.stop(); a.commands.forget(l) }()
		}
	}
	wg.Wait()
	if n > 0 {
		a.notify()
	}
	return n
}

// stopAllCommands is for the end of Chimera.
func (a *App) stopAllCommands() { a.stopCommands(func(*leftCommand) bool { return true }) }

// stopChatCommands is for a chat that's deleted.
func (a *App) stopChatCommands(chat string) {
	a.stopCommands(func(l *leftCommand) bool { return l.chat == chat })
}

// commandsGoing are the ones left running, by chat, for work.go.
func (a *App) commandsGoing() []*leftCommand {
	a.commands.mu.Lock()
	defer a.commands.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(a.commands.list), func(l *leftCommand) bool { return l.run.over() })
}

func commandKey(chat, line string) string { return chat + "\n" + line }

// wanted keeps, or gives, what a command failed for want of ("internet", "wide"), so the next question about it
// offers that rather than an old yes running it the same way again.
func (s *commandStore) wanted(chat, line string, now *string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hint == nil {
		s.hint = map[string]string{}
	}
	k := commandKey(chat, line)
	if now != nil {
		if *now == "" {
			delete(s.hint, k)
		} else {
			s.hint[k] = *now
		}
	}
	return s.hint[k]
}

func (a *App) commandRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/commands/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		if a.stopCommands(func(l *leftCommand) bool { return l.id == id }) == 0 {
			writeErr(w, http.StatusNotFound, "it has stopped already")
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// ---------- its page ----------

// servedPage is a page a command left running serves, for check_page.
type servedPage struct {
	url  string // as the hidden Chrome opens it
	base string // what starts every address of its own
	port int    // the one port of this computer the page may reach
	name string // as the model and the page's line are told it
	done func()
}

// leftPage reads an address a model gave check_page. Only the address of a command left running in this chat is
// opened: anything else on this computer is another program's, Chimera's own page among them.
func (ts *toolSet) leftPage(given string) (*servedPage, error) {
	at := strings.TrimSpace(given)
	low := strings.ToLower(at)
	if !strings.Contains(low, "://") && !localNamed.MatchString(low) {
		return nil, nil // a file
	}
	if !strings.Contains(low, "://") {
		at = "http://" + at
	}
	var mine []string
	var list []*leftCommand
	if ts.app != nil && ts.permits != nil && ts.permits.chat != "" {
		for _, l := range ts.app.commands.of(ts.permits.chat) {
			if l.url() != "" {
				list = append(list, l)
				mine = append(mine, l.url())
			}
		}
	}
	g := localAddress.FindStringSubmatch(at)
	if g == nil {
		return nil, errors.New("check_page opens a page of this chat's folder, or the address of a server run_command left running here. For a page on the web there is read_url.")
	}
	for _, l := range list {
		if g[1] != fmt.Sprint(l.run.port) {
			continue
		}
		ts.app.commands.touch(l)
		if l.run.over() && !answersHere(l.run.port) {
			out, _ := l.run.out.tell(2000, false)
			return nil, fmt.Errorf("Nothing answers at %s any more: number %d (`%s`) has ended, with exit status %d. The end of what it printed:\n%s", l.url(), l.n, l.line, l.run.exit, out)
		}
		return openLeft(l, g[2])
	}
	if len(mine) == 0 {
		return nil, errors.New("No server is running in this chat, so there's nothing at that address for check_page. Start it with run_command, which leaves it running and gives its address.")
	}
	return nil, fmt.Errorf("That isn't the address of a server left running in this chat: here there is %s.", andList(mine))
}

// localAddress is an address on this computer: its port, and what comes after.
var localAddress = regexp.MustCompile(`(?i)^https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\]):(\d{1,5})(/.*|[?#].*)?$`)

// openLeft is a page at rest of a server's address, reached at 127.0.0.1 whichever of this computer's own addresses
// it listens on.
func openLeft(l *leftCommand, rest string) (*servedPage, error) {
	if rest == "" {
		rest = "/"
	} else if rest[0] != '/' {
		rest = "/" + rest
	}
	p := &servedPage{port: l.run.port, name: l.url() + rest, done: func() {}}
	if !answers4(l.run.port) {
		ln, err := passThrough(l.run.port)
		if err != nil {
			return nil, fmt.Errorf("Nothing answers at %s (%v).", l.url(), err)
		}
		_, port, _ := splitPort(ln.Addr().String())
		p.port, p.done = port, func() { ln.Close() }
	}
	p.base = fmt.Sprintf("http://127.0.0.1:%d/", p.port)
	p.url = strings.TrimSuffix(p.base, "/") + rest
	return p, nil
}

// commandCacheOf is where the tools of the commands in one folder keep their caches. Every folder has its own: what's in
// them runs with the next command (Python's compiled files, Go's built packages, cargo's settings), so one for all
// would carry a command's code into folders it was never let into.
func commandCacheOf(dataDir, folder string) string {
	return filepath.Join(dataDir, "command-cache", sumOf([]byte(folder))[:16])
}

var aFoldersCache = regexp.MustCompile(`^[0-9a-f]{16}$`) // its name

// tidyCommandCache takes away the caches commands filled (npm's, Go's, pip's and the like), the longest unused first,
// once they take too much in all. What they hold comes again when it's needed. What an earlier Chimera kept there for
// every folder together goes too.
func (a *App) tidyCommandCache() {
	dir := filepath.Join(a.dataDir, "command-cache")
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() || a.commands.going("") > 0 {
		return
	}
	drop := func(p string) bool {
		_ = filepath.WalkDir(p, func(p string, d fs.DirEntry, err error) error { // Go leaves its own unwritable
			if err == nil && d.IsDir() {
				_ = os.Chmod(p, 0o700)
			}
			return nil
		})
		err := os.RemoveAll(p)
		if err != nil {
			log.Printf("command: a cache couldn't be taken away: %v", err)
		}
		return err == nil
	}
	type cache struct {
		path string
		size int64
		used time.Time
	}
	var all []cache
	var total, gone int64
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		c := cache{path: filepath.Join(dir, e.Name())}
		if !e.IsDir() || !aFoldersCache.MatchString(e.Name()) {
			drop(c.path)
			continue
		}
		if st, err := e.Info(); err == nil {
			c.used = st.ModTime() // as its last command started (startCommand)
		}
		_ = filepath.WalkDir(c.path, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				if st, err := d.Info(); err == nil {
					c.size += st.Size()
				}
			}
			return nil
		})
		all, total = append(all, c), total+c.size
	}
	slices.SortFunc(all, func(x, y cache) int { return x.used.Compare(y.used) })
	for _, c := range all {
		if total-gone > commandCache && drop(c.path) {
			gone += c.size
		}
	}
	if gone > 0 {
		log.Printf("command: took away the caches commands hadn't used for the longest (%s)", humanBytes(gone))
	}
}
