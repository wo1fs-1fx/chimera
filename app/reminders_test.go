//go:build !windows

package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWhenAReminderIsDue(t *testing.T) {
	loc := time.FixedZone("here", -6*3600)
	now := time.Date(2026, 12, 23, 14, 30, 20, 0, loc) // a Wednesday
	for s, want := range map[string]string{
		"17:30": "2026-12-23 17:30:00", "at 17:30": "2026-12-23 17:30:00", "5pm": "2026-12-23 17:00:00", "5:15 p.m.": "2026-12-23 17:15:00", "9:00": "2026-12-24 09:00:00", "9 am": "2026-12-24 09:00:00",
		"in 20 minutes": "2026-12-23 14:50:20", "20 min": "2026-12-23 14:50:20", "in an hour": "2026-12-23 15:30:20", "in half an hour": "2026-12-23 15:00:20", "in 1h30": "2026-12-23 16:00:20", "in 1h30m": "2026-12-23 16:00:20", "in 1h05min": "2026-12-23 15:35:20", "in 10h30": "2026-12-24 01:00:20", "in 1:30 hours": "2026-12-23 16:00:20", "1h30": "2026-12-24 01:30:00", "1h 30m": "2026-12-23 16:00:20", "in 1.5 hours": "2026-12-23 16:00:20", "in 2 hours and 15 minutes": "2026-12-23 16:45:20", "in 3 days": "2026-12-26 14:30:20", "in a week": "2026-12-30 14:30:20", "in 90 seconds": "2026-12-23 14:31:50",
		"tomorrow": "2026-12-24 09:00:00", "tomorrow 9:00": "2026-12-24 09:00:00", "tomorrow at 7pm": "2026-12-24 19:00:00", "tomorrow morning": "2026-12-24 09:00:00", "tomorrow at 8 in the evening": "2026-12-24 20:00:00", "today at 18:00": "2026-12-23 18:00:00", "tonight": "2026-12-23 20:00:00", "tonight at 9": "2026-12-23 21:00:00", "this evening": "2026-12-23 19:00:00",
		"friday 14:00": "2026-12-25 14:00:00", "on Friday at 2 pm": "2026-12-25 14:00:00", "next monday": "2026-12-28 09:00:00", "wednesday 10:00": "2026-12-30 10:00:00", "Thursday, 8:30": "2026-12-24 08:30:00",
		"2026-12-24 09:00": "2026-12-24 09:00:00", "2026-12-24T09:00": "2026-12-24 09:00:00", "2026-12-24T09:00:00Z": "2026-12-24 03:00:00", "2026-12-24": "2026-12-24 09:00:00", "Dec 25 at 8am": "2026-12-25 08:00:00", "25 December, 10:30": "2026-12-25 10:30:00", "January 3rd": "2027-01-03 09:00:00", "March 1, 2027 at 12:00": "2027-03-01 12:00:00",
		"noon": "2026-12-24 12:00:00", "tomorrow at noon": "2026-12-24 12:00:00", "midnight": "2026-12-24 00:00:00", "12am": "2026-12-24 00:00:00", "12 pm": "2026-12-24 12:00:00", "tomorrow at 5": "2026-12-24 05:00:00", "7 o'clock tomorrow": "2026-12-24 07:00:00",
	} {
		got, err := parseWhen(s, now)
		if err != nil || got.Format("2006-01-02 15:04:05") != want {
			t.Errorf("%q: %s, %v; want %s", s, got.Format("2006-01-02 15:04:05"), err, want)
		}
	}
	for s, says := range map[string]string{
		"": "Say when with at", "5": "Say when with at", "soon": "Say when with at", "25:00": "Say when with at", "17:75": "Say when with at", "13 pm": "Say when with at", "every day at 9:00": "Say when with at", "17:30 and 18:30": "Say when with at", "in 20": "Say when with at", "after lunch": "Say when with at", "when the build is done": "Say when with at",
		"today at 9:00": "That's past already: it's 2:30 PM now", "2026-12-23 14:00": "That's past already", "2024-01-01": "That's past already", "Feb 30": "There's no such day", "2026-13-40": "There's no such day", "in 500 days": "a year ahead at most", "in 0 minutes": "Say when with at",
	} {
		if got, err := parseWhen(s, now); err == nil || !strings.Contains(err.Error(), says) || strings.HasSuffix(err.Error(), ".") { // (its full stop comes with the rest)
			t.Errorf("%q: %s, %v; want %s", s, got, err, says)
		}
	}
	for d, want := range map[time.Duration]string{2 * time.Hour: "today at 4:30 PM", 20 * time.Hour: "tomorrow at 10:30 AM", -20 * time.Hour: "yesterday at 6:30 PM", 50 * time.Hour: "on Friday, December 25, at 4:30 PM", 20 * 24 * time.Hour: "on Tuesday, January 12, 2027, at 2:30 PM"} {
		if got := whenWords(now.Add(d), now); got != want {
			t.Errorf("in %s: %q, want %q", d, got, want)
		}
	}
	// A night when the clocks change is still "9 tomorrow".
	if berlin, err := time.LoadLocation("Europe/Berlin"); err == nil {
		eve := time.Date(2026, 3, 28, 20, 0, 0, 0, berlin)
		if got, err := parseWhen("tomorrow 9:00", eve); err != nil || got.Format("2006-01-02 15:04 -0700") != "2026-03-29 09:00 +0200" {
			t.Errorf("over the change of the clocks: %s, %v", got, err)
		}
	}
}

func TestARemindersLife(t *testing.T) {
	b := newDeskBench(t)
	calls := deskPrograms(t, "darwin", map[string]string{"osascript": `[ -f "$OUT/fail" ] && { echo "no" >&2; exit 1; }; exit 0`})
	res, shown, bad, asked := b.comp("remind", "Take out the bins", "in 2 hours")
	if bad || len(asked) != 0 || !strings.HasPrefix(res, "Set for ") || !strings.Contains(res, "If Chimera isn't open at that time, it shows when it's next opened.") || !strings.Contains(shown, "“Take out the bins”") {
		t.Fatalf("%s (%s)", res, shown)
	}
	b.comp("remind", "Call Alex", "in 1 hour")
	list := b.a.reminderList().all()
	if len(list) != 2 || list[0].Text != "Call Alex" || list[1].Session != b.ts.permits.chat {
		t.Fatalf("kept: %+v", list)
	}
	file := filepath.Join(b.a.dataDir, "reminders.json")
	if on, _ := os.ReadFile(file); !strings.Contains(string(on), "Call Alex") || !strings.Contains(string(on), "Take out the bins") {
		t.Fatalf("on the disk: %s", on)
	}
	if v := b.a.buildState().Reminders; len(v) != 2 || v[0].Text != "Call Alex" || v[0].Session != b.ts.permits.chat || !strings.Contains(v[0].When, " at ") {
		t.Fatalf("the page gets %+v", v)
	}
	if k := b.kept(); !strings.HasPrefix(k[len(k)-1].What, "set a reminder for ") {
		t.Errorf("kept: %+v", k[len(k)-1])
	}
	// One without a time that can be read sets nothing.
	if res, _, bad, _ = b.comp("remind", "x", "soon"); !bad || !strings.Contains(res, `"in 20 minutes"`) || len(b.a.reminderList().all()) != 2 {
		t.Errorf("no time: %s", res)
	}
	// Cancelled from the page.
	rec := httptest.NewRecorder()
	b.a.handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/reminders/"+list[0].ID+"/cancel", nil))
	if rec.Code != http.StatusOK || len(b.a.reminderList().all()) != 1 {
		t.Fatalf("cancelled: %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	b.a.handler().ServeHTTP(rec, httptest.NewRequest("POST", "/api/reminders/"+list[0].ID+"/cancel", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("cancelled twice: %d", rec.Code)
	}

	// A file that can't be read is set aside, not written over.
	bad2 := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	os.WriteFile(filepath.Join(bad2.dataDir, "reminders.json"), []byte("[{"), 0o600)
	if n := len(bad2.reminderList().all()); n != 0 || !fileOrDir(filepath.Join(bad2.dataDir, "reminders.json.broken")) {
		t.Errorf("a file that can't be read: %d reminders", n)
	}

	// Another copy of Chimera on the same folder, later: it shows what was missed with its time, and what's due then.
	s := b.a.reminderList()
	s.mu.Lock()
	s.list[0].At = time.Now().Add(-26 * time.Hour)
	s.list = append(s.list, reminder{ID: "soon", Session: "s", Text: "Now", At: time.Now().Add(150 * time.Millisecond)}, reminder{ID: "far", Session: "s", Text: "Later", At: time.Now().Add(time.Hour)})
	s.saveLocked()
	s.mu.Unlock()
	was := remindLook
	remindLook = 50 * time.Millisecond
	calls()
	a := NewApp(b.a.dataDir, 0, 0, "http://127.0.0.1:1")
	over := make(chan struct{})
	go func() { a.remindLoop(); close(over) }()
	t.Cleanup(func() { close(a.quit); <-over; remindLook = was })
	waitFor(t, "both to show", func() bool { return len(a.reminderList().all()) == 1 })
	got := calls()
	if len(got) != 2 || !strings.HasSuffix(got[0], "[--] [Take out the bins] [Reminder from “Sort my files”, for "+strings.TrimPrefix(whenWords(time.Now().Add(-26*time.Hour), time.Now()), "on ")+"]") || !strings.HasSuffix(got[1], "[--] [Now] [Reminder]") {
		t.Fatalf("shown: %q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(a.dataDir, "reminders.json")); strings.Contains(string(b), "bins") || !strings.Contains(string(b), "Later") {
		t.Errorf("the file: %s", b)
	}
	// One the system won't show stays in its chat until it's been seen.
	os.WriteFile(filepath.Join(os.Getenv("CHIMERA_DESK_PROGRAMS"), "fail"), nil, 0o644)
	for _, r := range []reminder{{ID: "missed", Session: b.ts.permits.chat, Text: "Unseen", At: time.Now().Add(50 * time.Millisecond)}, {ID: "nowhere", Session: "deleted", Text: "Its chat is gone", At: time.Now().Add(20 * time.Millisecond)}} {
		if err := a.reminderList().add(r); err != nil {
			t.Fatal(err)
		}
	}
	waitFor(t, "it to be marked", func() bool { v := a.reminderList().views(time.Now()); return len(v) == 2 && v[0].Missed })
	time.Sleep(200 * time.Millisecond)
	if n := len(calls()); n != 2 {
		t.Errorf("the two were tried %d times", n)
	}
	// So many and no more.
	for i := len(a.reminderList().all()); i < remindersMax; i++ {
		if err := a.reminderList().add(reminder{ID: randomID(4), At: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.reminderList().add(reminder{ID: "over", At: time.Now().Add(time.Hour)}); err == nil || len(a.reminderList().all()) != remindersMax {
		t.Errorf("one too many: %v", err)
	}
}

// One that's set while none is waiting, or for sooner than the next, comes when it's due.
func TestAReminderSetNowComesInTime(t *testing.T) {
	newDeskBench(t)
	calls := deskPrograms(t, "darwin", map[string]string{"osascript": ""})
	a := NewApp(t.TempDir(), 0, 0, "http://127.0.0.1:1")
	over := make(chan struct{})
	go func() { a.remindLoop(); close(over) }()
	t.Cleanup(func() { close(a.quit); <-over })
	for _, text := range []string{"The first", "Before the next"} {
		time.Sleep(100 * time.Millisecond) // it's waiting by now, for nothing or for the one in an hour
		if err := a.reminderList().add(reminder{ID: randomID(4), Text: text, At: time.Now().Add(100 * time.Millisecond)}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "it to show", func() bool {
			return !slices.ContainsFunc(a.reminderList().all(), func(r reminder) bool { return r.Text == text })
		})
		if got := calls(); len(got) != 1 || !strings.Contains(got[0], "["+text+"]") {
			t.Errorf("shown: %q", got)
		}
		if err := a.reminderList().add(reminder{ID: randomID(4), Text: "Later", At: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMessagesFromAReplyAreCounted(t *testing.T) {
	b := newDeskBench(t)
	calls := deskPrograms(t, "darwin", map[string]string{"osascript": ""})
	for range messagesMax {
		if res, _, bad, asked := b.comp("notify", `Done" & (do shell script "x") & "`); bad || len(asked) != 0 {
			t.Fatal(res)
		}
	}
	got := calls()
	if len(got) != messagesMax || !strings.HasSuffix(got[0], `[--] [Done" & (do shell script "x") & "] [Fake Flash in “Sort my files”]`) {
		t.Fatalf("started %q", got)
	}
	if res, _, bad, _ := b.comp("notify", "one more"); !bad || !strings.Contains(res, "the most one can") || len(calls()) != 0 {
		t.Errorf("one more: %s", res)
	}
	for range messagesMax {
		b.comp("remind", "x", "in 1 hour")
	}
	if res, _, bad, _ := b.comp("remind", "x", "in 1 hour"); !bad || !strings.Contains(res, "the most one can") || len(b.a.reminderList().all()) != messagesMax {
		t.Errorf("one reminder more: %s", res)
	}
}

func TestHowTheComputerIsDoing(t *testing.T) {
	b := newDeskBench(t)
	deskPrograms(t, "darwin", map[string]string{"ps": `printf ' 80.5 Blender\n 40.0 Google Chrome He\n 30.0 Google Chrome He\n 2.0 idle thing\n'`, "pmset": `printf 'Now drawing from '"'"'Battery Power'"'"'\n -InternalBattery-0 (id=1)\t64%%; discharging; 3:12 remaining present: true\n'`})
	b.comp("remind", "Call Alex", "in 1 hour")
	res, shown, bad, asked := b.comp("info", "")
	if bad || len(asked) != 0 || shown != "Looked at how this computer is doing" {
		t.Fatalf("%s (%s)", res, shown)
	}
	for _, want := range []string{"Disk: ", " free of ", "The programs that use the processor most (100% is one core): Blender 80%, Google Chrome He 70%.", "Battery: 64%, on battery, about 3:12 left.", "Reminders of this chat: ", ": Call Alex."} {
		if !strings.Contains(res, want) {
			t.Errorf("no %q in:\n%s", want, res)
		}
	}
	if strings.Contains(res, "idle thing") {
		t.Error("what does next to nothing is named")
	}
	for s, want := range map[string]string{
		" -InternalBattery-0 (id=1)\t100%; charged; 0:00 remaining present: true":  "100%, plugged in",
		" -InternalBattery-0 (id=1)\t51%; charging; 1:05 remaining present: true":  "51%, charging, 1:05 until it's full",
		" -InternalBattery-0 (id=1)\t80%; discharging; (no estimate) present: tr":  "80%, on battery",
		" -InternalBattery-0 (id=1)\t80%; AC attached; not charging present: true": "80%, plugged in",
		"Now drawing from 'AC Power'\n":                                            "",
	} {
		if got := macBattery(s); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
	// Linux says it in files.
	was := powerSupplies
	powerSupplies = t.TempDir()
	defer func() { powerSupplies = was }()
	os.MkdirAll(filepath.Join(powerSupplies, "BAT0"), 0o755)
	os.WriteFile(filepath.Join(powerSupplies, "BAT0", "capacity"), []byte("72\n"), 0o644)
	os.WriteFile(filepath.Join(powerSupplies, "BAT0", "status"), []byte("Charging\n"), 0o644)
	if got := (desk{os: "linux"}).battery(t.Context()); got != "72%, charging" {
		t.Errorf("Linux: %q", got)
	}
}
