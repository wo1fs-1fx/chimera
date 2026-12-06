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
	"strings"
)

// compactKeep is the longest result, or piece of a call's arguments, that goes as it is when
// rounds are made smaller: a short result ("Wrote game.html", an error) is cheap and still useful.
const compactKeep = 400

// workRoom is the window an engine's reply should have left for its next step before Chimera
// makes room: a quarter of the window, from 4,096 to 16,384 tokens (a game page is about 10,000).
func workRoom(window int) int {
	return min(max(window/4, 4096), 16384)
}

// compactRound is a round as it goes to the model once room is short (see the top of the file).
func compactRound(r ToolRound) ToolRound {
	out := ToolRound{Text: r.Text, ThinkSecs: r.ThinkSecs, PickUp: r.PickUp} // a pick-up's line goes whole: it's where the model is
	for _, c := range r.Calls {
		c.Picture = nil
		if len(c.Result) > compactKeep {
			c.Result = fmt.Sprintf("[Chimera: taken out of the chat to make room: %s gave back about %s tokens here. Call it again if you need it.]",
				callLabel(c), fmtNum(estimateTokens(c.Result)))
		}
		c.Args = compactArgs(c.Args)
		out.Calls = append(out.Calls, c)
	}
	return out
}

// compactArgs is a call's arguments with each long string in them a line saying how long it was.
// Arguments that aren't a JSON object go as they are, unless they're long.
func compactArgs(raw json.RawMessage) json.RawMessage {
	if len(raw) <= compactKeep {
		return raw
	}
	var args map[string]any
	if json.Unmarshal(raw, &args) != nil {
		b, _ := json.Marshal(map[string]string{"arguments": fmt.Sprintf("[%s characters, taken out of the chat to make room]", fmtNum(len(raw)))})
		return b
	}
	for k, v := range args {
		if s, ok := v.(string); ok && len(s) > compactKeep {
			args[k] = fmt.Sprintf("[%s characters, taken out of the chat to make room]", fmtNum(len(s)))
		}
	}
	b, err := json.Marshal(args)
	if err != nil {
		return raw
	}
	return b
}

// callLabel names a call in a stub: its tool and the path or query it was given.
func callLabel(c ToolCall) string {
	var args map[string]any
	if json.Unmarshal(c.Args, &args) == nil {
		for _, k := range []string{"path", "name", "query", "url", "task"} {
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
				small[j] = compactRound(r)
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
// many tokens that saves.
func compactRounds(rounds []ToolRound, pics *picLoader) ([]map[string]any, int) {
	var out []map[string]any
	saved := 0
	for i, r := range rounds {
		if i < len(rounds)-1 {
			small := compactRound(r)
			saved += roundTokensWith(r, pics) - roundTokensWith(small, pics)
			r = small
		}
		out = append(out, roundMessagesWith(r, pics)...)
	}
	return out, max(saved, 0)
}

// roomMadeNote is the reply's note when room was made for it.
func roomMadeNote(name string, times, tokens int) string {
	how := "once"
	if times > 1 {
		how = fmt.Sprintf("%d times", times)
	}
	return fmt.Sprintf("To make room in %s's window, Chimera took earlier tool results, file contents and thinking out of what it sent (%s, about %s tokens), so it could go on. This chat still has all of them.",
		name, how, fmtNum(tokens))
}
