package main

// Asking Chimera's window whether an update may close it. The window program (shell.go) gets the word
// "updating" and answers with what would be lost with it, whether it's the window the person works in, and
// how long ago they last touched the keyboard or the mouse. The program then says that it's quitting for an
// update, and the window goes with it, without a question; the new build opens one in the same place.
//
// What's typed in it and the chat that's open aren't lost: its page leaves them here as it hears that
// Chimera quits for a newer one (live_left.go), and the new window's page takes them up again. Nor are the
// windows beside it: the new build opens them again (live_beside.go).

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// closeSays is what the window says to that.
type closeSays struct {
	Lost  string  `json:"lost"`  // in words, "" for nothing
	Front bool    `json:"front"` // it's in front of everything else
	Full  bool    `json:"full"`  // it fills the screen
	Idle  float64 `json:"idle"`  // seconds since somebody typed, clicked or moved the mouse
	// The windows open beside it, which the new build opens again.
	Beside []besideWindow `json:"beside"`
}

// askUpdate asks the window: ok is false when it doesn't answer in time. Without a window there's nothing
// to lose.
func (s *shellLine) askUpdate(most time.Duration) (says closeSays, ok bool) {
	if s.kindNow() == "" {
		return closeSays{}, true
	}
	ch := make(chan string, 1)
	s.mu.Lock()
	s.updating = ch
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.updating = nil
		s.mu.Unlock()
	}()
	if !s.say(shellSays{Type: "updating"}) {
		return closeSays{}, s.kindNow() == ""
	}
	select {
	case words := <-ch:
		err := json.Unmarshal([]byte(words), &says)
		return says, err == nil
	case <-s.lost: // it has ended meanwhile
		return closeSays{}, true
	case <-time.After(most):
		return closeSays{}, false
	}
}

// heardUpdating is the window's answer.
func (s *shellLine) heardUpdating(words string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.updating != nil {
		s.updating <- words
		s.updating = nil
	}
}

const (
	windowLeaves   = "/api/live/leave"
	windowWaitMost = time.Second
)

// windowWords is whether the window's page has left what was typed in it.
type windowWords struct {
	once sync.Once
	left chan struct{}
}

func (l *windowWords) C() chan struct{} {
	l.once.Do(func() { l.left = make(chan struct{}, 1) })
	return l.left
}

// heardOut passes the page's last words on, and notes that they've come.
func (l *windowWords) heardOut(next http.Handler, w http.ResponseWriter, r *http.Request) {
	next.ServeHTTP(w, r)
	signal1(l.C())
}

// lastWords keeps Chimera there until the page of a window that closes with it has left its words, for a
// second at most: with nothing else to stop, Chimera would be gone before they come.
func (u *Updater) lastWords() {
	if u == nil || u.app.shell.kindNow() == "" || u.app.quitWhy != "update" && u.app.quitWhy != "newer" {
		return
	}
	select {
	case <-u.words.C():
	case <-u.app.shell.lost: // the window has gone already
	case <-time.After(windowWaitMost):
	}
}
