package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTriedOnPages tries out pages that are somewhere on this computer, and says what it finds, for whoever works on the
// round: CHIMERA_TRIED_PAGES holds them, one or more of a line each, and "before.html => after.html" holds each against
// the one before it. It judges nothing.
func TestTriedOnPages(t *testing.T) {
	list := strings.Split(strings.TrimSpace(os.Getenv("CHIMERA_TRIED_PAGES")), "\n")
	if list[0] == "" || chromePath() == "" {
		t.Skip("CHIMERA_TRIED_PAGES names no pages, or there's no Chrome here")
	}
	page := func(file string) triedPage {
		file = strings.TrimSpace(file)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return triedPage{html: string(b), rel: filepath.Base(file), folder: filepath.Dir(file)}
	}
	ctx := context.Background()
	for _, l := range list {
		pages := strings.Split(l, "=>")
		was := tryPage(ctx, page(pages[0]), nil)
		fmt.Println(triedReport(pages[0], was))
		for _, next := range pages[1:] {
			t0 := time.Now()
			is := tryPage(ctx, page(next), was)
			fmt.Println(triedReport(next, is))
			v := compareTried(was, is, lookAgain(ctx, was, is, nil))
			fmt.Printf("  VERDICT kept=%v further=%v gone=%d still=%d came=%d lost=%d in %.1f s\n", v.kept(), v.further(), len(v.Gone), len(v.Still), len(v.Came), len(v.Lost), time.Since(t0).Seconds())
			for _, f := range v.Gone {
				fmt.Println("    gone:", f.Key)
			}
			for _, f := range v.Still {
				fmt.Println("    still:", f.Key)
			}
			for _, f := range v.Came {
				fmt.Println("    CAME:", f.Key)
			}
			for _, l := range v.Lost {
				fmt.Printf("    LOST (walk %d, step %d): %s | %s\n", l.Walk, l.Step, l.Said, l.short())
			}
			was = is
		}
	}
}

func triedReport(name string, r *triedRound) string {
	var b strings.Builder
	n := 0
	for _, w := range r.Walks {
		n += len(w.Steps)
	}
	fmt.Fprintf(&b, "== %s: %.1f s, %d walks, %d steps, %d used, %d faults, restless %v, about code %v %s", strings.TrimSpace(name), r.Secs, len(r.Walks), n, r.used(), len(r.Faults), r.Restless, r.odd, r.Why)
	for _, f := range r.Faults {
		fmt.Fprintf(&b, "\n  FAULT %s narrow=%v | %s\n     %s\n     key: %s", f.Kind, f.Narrow, f.Short, strings.ReplaceAll(f.What, "\n", " "), f.Key)
		for _, s := range f.Steps {
			b.WriteString("\n       - " + s.said())
		}
	}
	if os.Getenv("CHIMERA_TRIED_STEPS") != "" {
		for i, w := range r.Walks {
			fmt.Fprintf(&b, "\n  walk %d narrow=%v broke=%v cant=%q found=%v at %v", i, w.Narrow, w.Broke, w.Cant, w.Found, w.FoundAt)
			for _, s := range w.Steps {
				b.WriteString("\n       - " + s.said())
			}
		}
	}
	return b.String()
}
