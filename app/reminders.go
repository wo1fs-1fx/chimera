package main

// Reminders (the computer tool's remind): a message on the screen at a time. They're Chimera's own, kept in the
// data folder (reminders.json), so they need no permission of another app and survive a restart. One that was due
// while Chimera was closed shows at its next start, with its time. Under the chat it was set in stands a line with
// Cancel; one the system couldn't show stays there until it's been seen.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	remindersMax  = 50
	reminderAhead = 366 * 24 * time.Hour
)

// reminder is one.
type reminder struct {
	ID      string    `json:"id"`
	Session string    `json:"session"`
	Who     string    `json:"who,omitempty"` // the model that set it
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Set     time.Time `json:"set"`
	Missed  bool      `json:"missed,omitempty"` // it was due, and the system couldn't show it
}

type reminderStore struct {
	mu     sync.Mutex
	path   string
	list   []reminder
	loaded bool
	kick   chan struct{}
}

// reminderView is one for the page.
type reminderView struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	When    string `json:"when"`
	Text    string `json:"text"`
	Missed  bool   `json:"missed,omitempty"`
}

func (a *App) reminderList() *reminderStore {
	s := &a.reminders
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.loaded {
		s.loaded, s.kick = true, make(chan struct{}, 1)
		s.path = filepath.Join(a.dataDir, "reminders.json")
		if b, err := os.ReadFile(s.path); err == nil {
			if err := json.Unmarshal(b, &s.list); err != nil {
				log.Printf("reminders: %s can't be read: %v", s.path, err)
				_ = os.Rename(s.path, s.path+".broken")
			}
		}
	}
	return s
}

func (s *reminderStore) saveLocked() error {
	b, err := json.MarshalIndent(s.list, "", " ")
	if err != nil {
		return err
	}
	return writeFileAtomic(s.path, b)
}

func (s *reminderStore) all() []reminder {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.list)
}

func (s *reminderStore) views(now time.Time) (out []reminderView) {
	for _, r := range s.all() {
		out = append(out, reminderView{ID: r.ID, Session: r.Session, When: whenWords(r.At, now), Text: r.Text, Missed: r.Missed})
	}
	return out
}

// add keeps a new one.
func (s *reminderStore) add(r reminder) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.list) >= remindersMax {
		return fmt.Errorf("there are %d reminders waiting already, the most Chimera keeps", remindersMax)
	}
	s.list = append(s.list, r)
	sort.SliceStable(s.list, func(i, j int) bool { return s.list[i].At.Before(s.list[j].At) })
	if err := s.saveLocked(); err != nil {
		s.list = slices.DeleteFunc(s.list, func(o reminder) bool { return o.ID == r.ID })
		return err
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

// remove takes one out: it was cancelled, shown or seen.
func (s *reminderStore) remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.list)
	s.list = slices.DeleteFunc(s.list, func(o reminder) bool { return o.ID == id })
	if len(s.list) == n {
		return false
	}
	if err := s.saveLocked(); err != nil {
		log.Printf("reminders: %v", err)
	}
	return true
}

// next is the first one that's still to come.
func (s *reminderStore) next() (r reminder, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.list {
		if !r.Missed {
			return r, true
		}
	}
	return r, false
}

// remindLook is how often the clock is looked at while one waits: a timer alone stands still while a computer sleeps.
var remindLook = time.Minute

// remindLoop shows each reminder when it's due.
func (a *App) remindLoop() {
	s := a.reminderList()
	for {
		r, ok := s.next()
		wait := time.Duration(1<<62 - 1) // none: until one is set
		if ok {
			if wait = time.Until(r.At.Round(0)); wait <= 0 {
				a.remind(r)
				continue
			}
			wait = min(wait, remindLook)
		}
		t := time.NewTimer(wait)
		select {
		case <-t.C:
		case <-s.kick:
			t.Stop()
		case <-a.quit:
			t.Stop()
			return
		}
	}
}

// remind shows one, and keeps it for the page when the system can't.
func (a *App) remind(r reminder) {
	title, text := "Reminder", r.Text
	chat, gone := a.sessions.Get(r.Session)
	if gone == nil && chat.Title != "" { // which chat it's from: the words are a model's
		title += " from “" + shortLine(chat.Title, 40) + "”"
	}
	if late := time.Since(r.At.Round(0)); late > 2*time.Minute {
		title += ", for " + strings.TrimPrefix(whenWords(r.At, time.Now()), "on ")
	}
	ctx, cancel := context.WithTimeout(context.Background(), deskTime)
	defer cancel()
	s := a.reminderList()
	err := a.desk(ctx).message(ctx, title, text, true)
	if err != nil {
		log.Printf("reminders: one that was due %s couldn't be shown: %v", r.At.Format("Jan 2 15:04"), err)
	}
	if err != nil && gone == nil { // its chat says so until it's been seen
		s.mu.Lock()
		for i := range s.list {
			if s.list[i].ID == r.ID {
				s.list[i].Missed = true
			}
		}
		if err := s.saveLocked(); err != nil {
			log.Printf("reminders: %v", err)
		}
		s.mu.Unlock()
	} else {
		s.remove(r.ID)
	}
	a.notify()
}

func (a *App) reminderRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/reminders/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if !a.reminderList().remove(r.PathValue("id")) {
			writeErr(w, http.StatusNotFound, "that reminder isn't there any more")
			return
		}
		a.notify()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
}

// ---------- when ----------

var (
	inWords   = regexp.MustCompile(`^(?:in\s+)?(\d+(?:[.,]\d+)?|an?|half an?|a quarter of an)\s*(seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d|weeks?|w)\b\s*(?:and\s+|,\s*)?`)
	inClock   = regexp.MustCompile(`^in (?:(\d):(\d{2})(?: ?h(?:ours?|rs?)?)?|(\d{1,2})h(\d{2})(?: ?m(?:in(?:ute)?s?)?)?)$`) // "in 1h30": a while, not half past one ("in 10:30" may mean the clock)
	isoDay    = regexp.MustCompile(`\b(\d{4})-(\d{1,2})-(\d{1,2})\b`)
	monthDay  = regexp.MustCompile(`\b(?:(\d{1,2})(?:st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*|(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+(\d{1,2})(?:st|nd|rd|th)?)(?:,?\s+(\d{4}))?\b`)
	nearDay   = regexp.MustCompile(`\b(today|tomorrow|sun(?:day)?|mon(?:day)?|tue(?:s|sday)?|wed(?:nesday)?|thu(?:rs|rsday)?|fri(?:day)?|sat(?:urday)?)\b`)
	clockTime = regexp.MustCompile(`\b(\d{1,2})(?:[:.h](\d{2}))?(?::\d{2})?\s*(am|pm)?\b`)
	clockWord = regexp.MustCompile(`\b(noon|midday|midnight)\b`)
	partOfDay = regexp.MustCompile(`\b(morning|afternoon|evening|tonight|night)\b`)
	whenFill  = regexp.MustCompile(`\b(?:at|on|the|next|this|in|by|of|o'clock)\b|,`)
)

// errWhen is what a model reads of a time Chimera can't take.
var errWhen = errors.New(`Say when with at: "17:30", "in 20 minutes", "tomorrow 9:00", "friday 14:00" or "2026-12-24 09:00"`)

// parseWhen reads a time in words, always one to come. A time of day alone is the next one there is; a day alone is
// nine in the morning.
func parseWhen(s string, now time.Time) (time.Time, error) {
	here := now.Location()
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04"} { // with its zone, or as it is here
		if t, err := time.ParseInLocation(f, strings.ToUpper(s), here); err == nil {
			return checkWhen(t.In(here), now)
		}
	}
	s = strings.NewReplacer("a.m.", "am", "p.m.", "pm", "a.m", "am", "p.m", "pm").Replace(s)
	if d, ok := howLong(inClock.ReplaceAllString(s, "in $1$3 h $2$4 m")); ok {
		return checkWhen(now.Add(d), now)
	}
	take := func(re *regexp.Regexp) []string { // finds it and cuts it out
		at := re.FindStringSubmatchIndex(s)
		if at == nil {
			return nil
		}
		g := re.FindStringSubmatch(s)
		s = s[:at[0]] + " " + s[at[1]:]
		return g
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }

	day, dated, today := now, false, false
	date := func(y, m, d int) error {
		day, dated = time.Date(y, time.Month(m), d, 0, 0, 0, 0, here), true
		if day.Day() != d || int(day.Month()) != m {
			return fmt.Errorf("There's no such day. %w", errWhen)
		}
		return nil
	}
	if g := take(isoDay); g != nil {
		if err := date(num(g[1]), num(g[2]), num(g[3])); err != nil {
			return now, err
		}
	} else if g := take(monthDay); g != nil {
		months := []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
		y := num(g[5])
		if y == 0 {
			y = now.Year()
		}
		if err := date(y, slices.Index(months, g[2]+g[3])+1, num(g[1]+g[4])); err != nil {
			return now, err
		}
		if g[5] == "" && day.Before(now.AddDate(0, 0, -1)) { // the next one there is
			day = day.AddDate(1, 0, 0)
		}
	} else if g := take(nearDay); g != nil {
		switch g[1] {
		case "today":
			today = true
		case "tomorrow":
			day, dated = now.AddDate(0, 0, 1), true
		default:
			ahead := (slices.Index([]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}, g[1][:3]) - int(now.Weekday()) + 7) % 7
			if ahead == 0 {
				ahead = 7
			}
			day, dated = now.AddDate(0, 0, ahead), true
		}
	}

	part := ""
	if g := take(partOfDay); g != nil {
		part = g[1]
		today = today || part == "tonight"
	}
	hour, minute, clock := map[string]int{"morning": 9, "afternoon": 15, "evening": 19, "night": 21, "tonight": 20}[part], 0, false
	if g := take(clockWord); g != nil {
		hour, clock = map[string]int{"noon": 12, "midday": 12, "midnight": 24}[g[1]], true
	} else if g := take(clockTime); g != nil {
		hour, minute, clock = num(g[1]), num(g[2]), true
		switch {
		case hour > 24 || minute > 59 || g[3] != "" && (hour < 1 || hour > 12), g[2] == "" && g[3] == "" && part == "" && !dated && !today: // "5" alone: five of what?
			return now, errWhen
		case (g[3] == "pm" || g[3] == "" && slices.Contains([]string{"afternoon", "evening", "tonight", "night"}, part)) && hour < 12:
			hour += 12
		case g[3] == "am" && hour == 12:
			hour = 0
		}
	} else if part == "" {
		if !dated {
			return now, errWhen
		}
		hour = 9
	}
	if strings.TrimSpace(whenFill.ReplaceAllString(s, " ")) != "" { // words it doesn't know: better asked again than wrong
		return now, errWhen
	}
	t := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, here)
	if !dated && !t.After(now) {
		if today && clock {
			return now, fmt.Errorf("That's past already: it's %s now. %w", now.Format("3:04 PM"), errWhen)
		}
		t = time.Date(day.Year(), day.Month(), day.Day()+1, hour, minute, 0, 0, here)
	}
	return checkWhen(t, now)
}

// howLong reads "in 20 minutes", "1h 30m", "in half an hour".
func howLong(s string) (time.Duration, bool) {
	var sum time.Duration
	first := true
	for s != "" {
		g := inWords.FindStringSubmatch(s)
		if g == nil || !first && strings.HasPrefix(s, "in ") {
			return 0, false
		}
		n := 1.0
		switch {
		case strings.HasPrefix(g[1], "half"):
			n = 0.5
		case strings.HasPrefix(g[1], "a quarter"):
			n = 0.25
		case g[1][0] != 'a':
			n, _ = strconv.ParseFloat(strings.ReplaceAll(g[1], ",", "."), 64)
		}
		unit := map[byte]time.Duration{'s': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour}[g[2][0]]
		if n > 100_000 {
			return 0, false
		}
		sum += time.Duration(n * float64(unit))
		s, first = s[len(g[0]):], false
	}
	return sum, sum > 0
}

func checkWhen(t, now time.Time) (time.Time, error) {
	switch {
	case !t.After(now):
		return t, fmt.Errorf("That's past already: it's %s now. %w", now.Format("Monday, January 2, 3:04 PM"), errWhen)
	case t.Sub(now) > reminderAhead:
		return t, errors.New("A reminder can be a year ahead at most")
	}
	return t, nil
}

// whenWords is a time as a person says it: "today at 5:30 PM", "tomorrow at 9:00 AM", "on Friday, December 25, at 9:00 AM".
func whenWords(t, now time.Time) string {
	t = t.In(now.Location())
	day := func(x time.Time) time.Time { return time.Date(x.Year(), x.Month(), x.Day(), 12, 0, 0, 0, time.UTC) }
	switch days := int(day(t).Sub(day(now)).Hours() / 24); {
	case days == 0:
		return "today at " + t.Format("3:04 PM")
	case days == 1:
		return "tomorrow at " + t.Format("3:04 PM")
	case days == -1:
		return "yesterday at " + t.Format("3:04 PM")
	case t.Year() != now.Year():
		return "on " + t.Format("Monday, January 2, 2006, at 3:04 PM")
	}
	return "on " + t.Format("Monday, January 2, at 3:04 PM")
}
