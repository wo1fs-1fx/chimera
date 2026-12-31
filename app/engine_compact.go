package main

// Making room in an engine's window between its steps (the user's "is it possible for some of
// these models that think in steps ... to compact mid thought so they can continue?", Dec 4
// 2026). An engine's reply goes in rounds: it thinks, calls tools, reads what they gave back,
// and every round sends all of that again: the chat, earlier replies' rounds and this reply's.
// In the Souls game test full-precision Qwen4 on InferSSD filled its 32K window with its own
// rounds (a skill's text, file reads, its own 22 KB write) and stopped before it answered.
// Now, when the window left is short of working room, what goes to the model is made smaller:
// each earlier round's thinking is dropped, a long result becomes a line saying what it was,
// and a long piece of a call's arguments (the file write_file wrote, an edit's text) a line
// saying how long it was. The newest round goes whole, since the model is answering it. The
// chat keeps every round as it was (the page shows them, and Write again sends them); only
// what's sent shrinks, and the server reads the smaller chat again before it goes on.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// compactKeep is the longest result, or piece of a call's arguments, that goes as it is when
// rounds are made smaller: a short result ("Wrote game.html", an error) is cheap and still useful.
const compactKeep = 400

// compactHead is how much of a long piece of a call's arguments still shows then.
const compactHead = 160

// takenOutRe is what stands for the rest of it. A model that made room copied such a line into its next call as the words
// themselves (Dec 24 2026: a job whose whole task was "[1,050 characters, taken out of the chat to make room]").
var takenOutRe = regexp.MustCompile(`\[[\d,]+ characters, (?:the rest )?taken out of the chat to make room\]`)

const takenOutCall = "Not done: “%s” in your call is Chimera's mark for words that were taken out of this chat to make room, not the words themselves. Make the call again with what you mean there written out whole."

// workRoom is the window an engine's reply should have left for its next step before Chimera
// makes room: a quarter of the window, from 4,096 to 16,384 tokens (a game page is about 10,000).
func workRoom(window int) int {
	return min(max(window/4, 4096), 16384)
}

// staysWhole says whether a call's result goes as it is however long: one the model couldn't have
// again by calling the tool again. start_jobs and make_assets would start the work a second time,
// and what they said is its names and files. job_results gives each answer once, and asset_status
// speaks of what was asked in its own reply: from an earlier reply, neither can say it again.
func staysWhole(c ToolCall, earlier bool) bool {
	switch c.Name {
	case "start_jobs", "make_assets":
		return !c.Error
	case "job_results", "asset_status":
		return !c.Error && earlier
	}
	return false
}

// didSomething says whether a call did something on the computer: called again to see what it said, it would do
// it again (tool set 13; one of the person's apps, whose name no set has, counts too).
func didSomething(name string) bool {
	switch name {
	case "run_command", "organize_files", "convert_file", "computer", "download_file", "change_surface":
		return true
	}
	return !inToolSet(toolSetVersion, name) && !looksInProgram(name)
}

// compactRound is a round as it goes to the model once room is short (see the top of the file);
// earlier: it's an earlier reply's, not the one being written.
func compactRound(r ToolRound, earlier bool) ToolRound {
	out := ToolRound{Text: r.Text, ThinkSecs: r.ThinkSecs, PickUp: enoughAlone(r.PickUp)} // a pick-up's line goes whole: it's where the model is
	if earlier && r.goneOver() {
		out.Text = "" // the answer that came after it stands
	}
	for _, c := range r.Calls {
		c.Picture = nil
		if len(c.Result) > compactKeep && !staysWhole(c, earlier) {
			again := "Call it again if you need it."
			if c.Name == "job_results" { // it has been given its answers: they come again by name (jobResults)
				again = "Call it again with names, the jobs' names, to have their answers again."
			}
			if didSomething(c.Name) {
				again = "It was done then: don't do it again to see this."
			}
			if strings.HasPrefix(c.Result, pdfInstead) {
				again = "Nothing was saved: read_url with its link gives the PDF's words again."
			}
			own, back, has := strings.Cut(c.Result, jobsBackHead) // what readers found came with it, once
			c.Result = fmt.Sprintf("[Chimera: taken out of the chat to make room: %s gave back about %s tokens here. %s]",
				callLabel(c), fmtNum(estimateTokens(own)), again)
			if has {
				c.Result += jobsBackHead + back
			}
		}
		c.Args = compactArgs(c.Args)
		out.Calls = append(out.Calls, c)
	}
	return out
}

// compactArgs is a call's arguments with each long string in them, at any depth (a job's task in
// start_jobs' list), a line saying how long it was. Arguments that aren't a JSON object go as they
// are, unless they're long.
func compactArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) <= compactKeep {
		return raw
	}
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		b, _ := json.Marshal(map[string]string{"arguments": fmt.Sprintf("[%s characters, taken out of the chat to make room]", fmtNum(len(raw)))})
		return b
	}
	b, err := json.Marshal(shortStrings(args))
	if err != nil {
		return raw
	}
	return b
}

// shortStrings is a value from a call's arguments with each long string in it as how it began and how
// long it was. It changes the maps and lists it's given.
func shortStrings(v any) any {
	switch v := v.(type) {
	case string:
		if len(v) > compactKeep {
			head := strings.ToValidUTF8(v[:compactHead], "")
			if i := strings.LastIndexAny(head, " \n"); i > compactHead/2 {
				head = head[:i]
			}
			return fmt.Sprintf("%s… [%s characters, the rest taken out of the chat to make room]", strings.TrimSpace(head), fmtNum(len(v)))
		}
	case map[string]any:
		for k, x := range v {
			v[k] = shortStrings(x)
		}
	case []any:
		for i, x := range v {
			v[i] = shortStrings(x)
		}
	}
	return v
}

// callLabel names a call in a stub: its tool and the path or query it was given.
func callLabel(c ToolCall) string {
	var args map[string]any
	if json.Unmarshal(c.Args, &args) == nil {
		for _, k := range []string{"path", "name", "query", "url", "task", "command", "do"} {
			if s, ok := args[k].(string); ok && s != "" {
				if len(s) > 80 {
					s = s[:77] + "..."
				}
				return fmt.Sprintf("%s (%s)", c.Name, strings.TrimSpace(s))
			}
		}
	}
	return c.Name
}

// compactChat is the chat as sent with its earlier replies made smaller: each one's rounds
// compacted and its thinking dropped. It gives how many tokens that saves, counted as prompt
// counts them (engineTokensWith).
func compactChat(msgs []ChatMessage, tools, thinking bool, pics *picLoader) ([]ChatMessage, int) {
	out := make([]ChatMessage, len(msgs))
	copy(out, msgs)
	changed := false
	for i, m := range out {
		if m.Role != "assistant" {
			continue
		}
		if m.Thinking != "" {
			out[i].Thinking = ""
			changed = true
		}
		if rounds := m.toolRounds(); len(rounds) > 0 {
			small := make([]ToolRound, len(rounds))
			for j, r := range rounds {
				small[j] = compactRound(r, true)
			}
			ex := *m.extra
			ex.rounds = small
			out[i].extra = &ex
			changed = true
		}
	}
	if !changed {
		return msgs, 0
	}
	return out, max(engineTokensWith(msgs, tools, thinking, pics)-engineTokensWith(out, tools, thinking, pics), 0)
}

// compactRounds is this reply's rounds as messages, all but the newest made smaller, and how
// many tokens that saves. Notes its model has just written for itself (engine_notes.go) stand after the
// newest, and earlier ones go.
func compactRounds(rounds []ToolRound, pics *picLoader) ([]map[string]any, int) {
	var out []map[string]any
	saved, newest, notes := 0, len(rounds)-1, -1
	for i, r := range rounds {
		if isNotes(r) {
			notes = i
		}
	}
	if newest > 0 && notes == newest {
		newest--
	}
	for i, r := range rounds {
		if i < notes && isNotes(r) {
			saved += roundTokensWith(r, pics)
			continue
		}
		if i < newest {
			small := compactRound(r, false)
			saved += roundTokensWith(r, pics) - roundTokensWith(small, pics)
			r = small
		}
		out = append(out, roundMessagesWith(r, pics)...)
	}
	return out, max(saved, 0)
}

// roomMadeNote is the reply's note when room was made for it.
func roomMadeNote(name string, times, tokens, noted int) string {
	how := "once"
	if times > 1 {
		how = fmt.Sprintf("%d times", times)
	}
	wrote := ""
	if noted > 0 {
		wrote = " It had written down what it needed first."
	}
	return fmt.Sprintf("To make room in %s's window, Chimera took earlier tool results, file contents and thinking out of what it sent (%s, about %s tokens), so it could go on.%s This chat still has all of them.",
		name, how, fmtNum(tokens), wrote)
}
