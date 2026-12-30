package main

import (
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// What a hidden Chrome of a pixel game may hold (hydra_game_chrome.go). A model forgets to count up, a list grows in a loop
// that never ends, and the page takes a gigabyte and a half a second: on Dec 29 2026 four of them had 24 GB, and a Mac that's
// out of memory starts again. runaway.go ends a program only when half of the memory has gone to the disk, which is too late
// for this. So each of these Chromes is looked at twenty times a second. One that holds much more than any whole game does
// (300 MB) is stopped where it is, and the place told; one that goes on is ended.

// Tests put smaller ones in.
var (
	gameMuch     = int64(650 << 20)  // then it's asked where it is, and stopped there; and gamePieceHolds for each piece
	gameTooMuch  = int64(1500 << 20) // then it's ended
	gameAllHold  = int64(3000 << 20) // all of them together: then the one that holds the most is ended
	gameHoldLook = 50 * time.Millisecond
	gameHeld     = gameHolds // (hydra_game_memory_darwin.go and the others)
)

// gamePieceHolds is more than a piece adds: a game with 33 of them had 334 MB, one with 78 had 420.
const gamePieceHolds = 4 << 20

// gameHeap is what a page's own lists and texts may take. Chrome gives a page up that has several times as much, where nobody
// measures it too (with 700 it grew to 3 GB, with 250 to 1.2).
const gameHeap = "--js-flags=--max-old-space-size=250"

// gameHolder watches one Chrome.
type gameHolder struct {
	pid  int
	may  int64        // before it's much
	much func()       // it holds much: whoever waits for an answer gives up waiting
	end  func()       // it holds too much
	now  atomic.Int64 // what it holds
	most atomic.Int64 // and held at most
	was  atomic.Int64 // what it held as it was stopped or ended, 0 for never
}

var gameHolders struct {
	sync.Mutex
	list    map[*gameHolder]bool
	looking bool
}

func (h *gameHolder) watch() {
	gameHolders.Lock()
	defer gameHolders.Unlock()
	if gameHolders.list == nil {
		gameHolders.list = map[*gameHolder]bool{}
	}
	gameHolders.list[h] = true
	if !gameHolders.looking {
		gameHolders.looking = true
		go lookAtHolders()
	}
}

func (h *gameHolder) stop() {
	gameHolders.Lock()
	defer gameHolders.Unlock()
	delete(gameHolders.list, h)
}

func lookAtHolders() {
	for {
		time.Sleep(gameHoldLook)
		gameHolders.Lock()
		if len(gameHolders.list) == 0 {
			gameHolders.looking = false
			gameHolders.Unlock()
			return
		}
		all, most := int64(0), (*gameHolder)(nil)
		for h := range gameHolders.list {
			n := gameHeld(h.pid)
			h.now.Store(n)
			h.most.Store(max(h.most.Load(), n))
			if all += n; most == nil || n > most.now.Load() {
				most = h
			}
			if n > h.may && h.was.CompareAndSwap(0, n) {
				h.much()
			}
			if n > h.may+gameTooMuch-gameMuch {
				h.was.Store(n)
				h.end()
				delete(gameHolders.list, h)
			}
		}
		if all > gameAllHold && gameHolders.list[most] {
			most.was.Store(most.now.Load())
			most.end()
			delete(gameHolders.list, most)
		}
		gameHolders.Unlock()
	}
}

// ---------- on Linux ----------

// gameProc reads what programs hold where Linux says it, in a folder for each (hydra_game_memory_linux.go). They're listed once
// for all the Chromes that are looked at together, and which group a program is in is read only when its number is new: read
// anew for each of four Chromes, twenty times a second and of four hundred programs, that kept half a processor's core busy.
type gameProc struct {
	dir  string
	read func(name string) ([]byte, error)

	mu       sync.Mutex
	at, anew time.Time         // when they were listed last, and when all of them were asked for their group
	group    map[string]string // by their numbers
}

// list is who runs now. All are asked again every second: a number may go to another program, and a program to another group.
func (p *gameProc) list() {
	if time.Since(p.anew) > time.Second {
		p.anew, p.group = time.Now(), nil
	}
	now := map[string]string{}
	files, _ := os.ReadDir(p.dir)
	for _, f := range files {
		pid := f.Name()
		if _, err := strconv.Atoi(pid); err != nil {
			continue
		}
		group, known := p.group[pid]
		if !known {
			b, err := p.read(p.dir + "/" + pid + "/stat")
			if err != nil {
				continue
			}
			if w := strings.Fields(string(b[strings.LastIndexByte(string(b), ')')+1:])); len(w) > 2 { // its name may have spaces and brackets
				group = w[2]
			}
		}
		now[pid] = group
	}
	p.group, p.at = now, time.Now()
}

func (p *gameProc) holds(group int) (n int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.at) > gameHoldLook/2 {
		p.list()
	}
	for pid, g := range p.group {
		if g != strconv.Itoa(group) {
			continue
		}
		b, err := p.read(p.dir + "/" + pid + "/status")
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(b), "\n") {
			if name, v, _ := strings.Cut(l, ":"); name == "RssAnon" || name == "VmSwap" {
				kb, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
				n += kb << 10
			}
		}
	}
	return n
}
