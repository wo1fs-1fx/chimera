package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The host decides on an entry while a check of it is still going (the biggest model can take minutes): that stands,
// whatever the check says then. It didn't: an entry flagged by hand came back verified, and long tasks used it.
func TestTheHostsWordOnAnEntryStands(t *testing.T) {
	h := helperTestHub(t)
	host := lender("aaaa", "Studio", "Alex", bigM)
	h.st.Owner, host.Local = "Alex", true
	h.st.Devices["aaaa"] = host
	add := func(kind, content string) (*LibEntry, *libJob, *hubStep) {
		t.Helper()
		e := h.newEntryLocked(libAddReq{Kind: kind, Title: "Grease " + content, Content: content, Language: "python"}, LibSource{Owner: "Alex"})
		j := h.lib.Jobs[len(h.lib.Jobs)-1]
		st := h.jobStepLocked(j)
		st.Assigned, st.Status = "aaaa", "done"
		return e, j, st
	}
	review := func(e *LibEntry, action string) {
		t.Helper()
		rr := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/v1/library/"+e.ID+"/review", strings.NewReader(`{"action":"`+action+`"}`))
		r.SetPathValue("id", e.ID)
		h.handleLibReview(rr, r, host)
		if rr.Code != 200 {
			t.Fatalf("%s: %d %s", action, rr.Code, rr.Body)
		}
	}
	pass, fail := `{"verdict":"pass","reasons":"fine"}`, `{"verdict":"fail","reasons":"wrong"}`

	e, _, st := add("lesson", "one")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if e.Status != "verified" || len(h.lib.Jobs) != 0 {
		t.Fatalf("a check nobody got ahead of: %+v", e)
	}
	e, _, st = add("lesson", "two")
	review(e, "flag")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if e.Status != "flagged" || len(h.lib.Jobs) != 0 || len(e.Checks) != 0 {
		t.Fatalf("flagged by the host, then passed by the check that was going: %+v", e)
	}
	e, _, st = add("lesson", "three")
	review(e, "approve")
	st.Text.WriteString(fail)
	st.onDone(h, st)
	if e.Status != "verified" || e.Flag != "" {
		t.Fatalf("approved by the host, then failed: %+v", e)
	}
	// A script's test run is a check too.
	e, _, st = add("snippet", "print(1)")
	st.Text.WriteString(pass)
	st.onDone(h, st)
	if len(h.lib.Jobs) != 1 || h.lib.Jobs[0].Kind != "run" {
		t.Fatalf("a script that passed its review is test-run: %+v", h.lib.Jobs)
	}
	st = h.jobStepLocked(h.lib.Jobs[0])
	st.Assigned, st.Status = "aaaa", "done"
	review(e, "flag")
	st.Text.WriteString(`{"ok":true,"summary":"ran"}`)
	st.onDone(h, st)
	if e.Status != "flagged" {
		t.Fatalf("flagged while it was test-run: %+v", e)
	}
	// Check again starts one new check, whatever was going.
	e, old, st := add("lesson", "four")
	review(e, "recheck")
	review(e, "recheck")
	if len(h.lib.Jobs) != 1 || h.lib.Jobs[0] == old {
		t.Fatalf("checked again: %d checks waiting", len(h.lib.Jobs))
	}
	st.Text.WriteString(fail)
	st.onDone(h, st)
	if e.Status != "unverified" || len(h.lib.Jobs) != 1 {
		t.Fatalf("the check from before was heard: %+v", e)
	}
}
