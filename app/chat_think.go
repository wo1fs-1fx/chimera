package main

// Thinking and the longest reply for chats on Ollama models (the user's "Yes, add them",
// Nov 28). The night's 204 test replies thought a median 2,400 to 2,800 characters, but
// two ran away: a cat platformer on the Studio's qwen3.8:27b thought 130,792 characters
// and ran to 54,771 tokens in a 32K window (Ollama 0.40.1 drops the start of the chat to
// make room, so it went on with its request out of view), and a chess game on FX4's
// qwen3.5:9b thought 76,949 characters and never answered. Until then an Ollama chat sent
// no think (a model that thinks always did; the Thinking picker was the engines' alone)
// and no limit. Now the composer's Thinking picker also shows for a model that can think
// (off or on; gpt-oss, which can't stop, low, medium or high), a reply stops when its
// window is full instead of going on (chatTurn.NoShift), and Settings → Chats → Longest
// reply caps it lower (num_predict, thinking included), which reaches every worker,
// older ones too, since options pass straight through to their Ollama.

import (
	"fmt"
	"slices"
	"strings"
)

// thinksInLevels says whether a model's thinking is set by level rather than on or off:
// gpt-oss can't stop thinking, Ollama takes low, medium or high for it.
func thinksInLevels(model string) bool {
	name := strings.ToLower(model)
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return strings.HasPrefix(name, "gpt-oss")
}

// ollamaThink is the Thinking choice a chat on an Ollama model sends (chatTurn.Think):
// "off", one of gpt-oss's levels (its "off" asks for "low"), or "" to leave the model as
// it is ("on", and anything else).
func ollamaThink(model, choice string) string {
	levels := thinksInLevels(model)
	switch choice {
	case "off":
		if levels {
			return "low"
		}
		return "off"
	case "low", "medium", "high":
		if levels {
			return choice
		}
	}
	return ""
}

// thinkLevelsOf is how a model's thinking can be set, from what /api/show says (Ollama
// 0.40.21 and newer): each value as a choice, false as "off", true as "on" and a level by
// its name, in Ollama's order; and the one it uses when asked nothing. On the Studio on
// Dec 4 2026: qwen4:35b-a3b gave [false, low, medium, high, xhigh, max] with high,
// qwen3.8:27b [false, low, medium, xhigh] with medium, gemma4 [false, true], qwen3:4b
// [true] alone (it can't stop thinking), and older models nothing.
func thinkLevelsOf(values []any, def any) ([]string, string) {
	word := func(v any) string {
		switch t := v.(type) {
		case bool:
			if t {
				return "on"
			}
			return "off"
		case string:
			if w := strings.ToLower(strings.TrimSpace(t)); thinkWord(w) {
				return w
			}
		}
		return ""
	}
	var levels []string
	for _, v := range values {
		if w := word(v); w != "" && !slices.Contains(levels, w) {
			levels = append(levels, w)
		}
	}
	return levels, word(def)
}

// thinkWord says whether a choice reads as a thinking level: a word of lower-case letters,
// 16 at most ("low", "xhigh", "max"), never "on" or "off", which aren't levels.
func thinkWord(s string) bool {
	if s == "" || len(s) > 16 || s == "on" || s == "off" {
		return false
	}
	for _, r := range s {
		if r < 'a' || r > 'z' {
			return false
		}
	}
	return true
}

// ollamaThinkWith is ollamaThink for a model whose levels its Ollama gave (ThinkLevels):
// "off" where it can stop, else its lowest level (as gpt-oss's off asks for low); a level
// it has; or "" for the model as it is ("on", a level it doesn't have, or nothing). With
// no levels it's ollamaThink, by the model's name.
func ollamaThinkWith(levels []string, model, choice string) string {
	if len(levels) == 0 {
		return ollamaThink(model, choice)
	}
	switch {
	case choice == "off":
		if slices.Contains(levels, "off") {
			return "off"
		}
		for _, l := range levels {
			if l != "on" {
				return l
			}
		}
		return ""
	case choice == "" || choice == "on":
		return ""
	case slices.Contains(levels, choice):
		return choice
	}
	return ""
}

// chatThink is the Thinking choice a chat on an Ollama model sends: by the levels its model
// has where it was picked (here, or on another computer, which says them with its models),
// else by its name.
func (a *App) chatThink(req chatReq) string {
	if m, _, ok := a.chatModel(req); ok {
		return ollamaThinkWith(m.ThinkLevels, req.Model, req.Thinking)
	}
	return ollamaThink(req.Model, req.Thinking)
}

// pageRoom is the room a later reply in a chat that had a skill needs to write its page
// again (a fix, or a change asked for): the biggest whole page an earlier reply holds.
// Without it only the message that went with the skill had room for its page, and now
// that a reply stops when its window is full, the next one could be cut off short of it.
func pageRoom(history []ChatMessage) int {
	most := 0
	for _, m := range history {
		if m.Role != "assistant" {
			continue
		}
		if p, ok := pageInReply(m.Content); ok {
			most = max(most, estimateTokens(p))
		}
	}
	return most
}

// cutNote says why a chat's reply on an Ollama model stopped short (done_reason
// "length"): the longest reply set in Settings, or its window filling up; and, when it
// had only thought, what to change.
func cutNote(noAnswer bool, replyMax, tokens int) string {
	byLimit := replyMax > 0 && tokens >= replyMax-16
	switch {
	case noAnswer && byLimit:
		return fmt.Sprintf("It was still thinking when it reached the longest reply set in Settings (%s tokens), so it never answered. Turn Thinking off for this model, or allow a longer reply in Settings.", fmtK(replyMax))
	case noAnswer:
		return "It was still thinking when its window filled up, so it never answered. Turn Thinking off for this model and send it again."
	case byLimit:
		return fmt.Sprintf("It stopped at the longest reply set in Settings (%s tokens, thinking included). Ask it to go on, or allow a longer reply in Settings.", fmtK(replyMax))
	}
	return "It stopped where its window filled up. Ask it to go on."
}

// replyCap is the longest a chat's reply on an Ollama model may run when nothing else caps
// it (no Longest reply in Settings): what its window leaves after the chat. Ollama's shift
// false alone doesn't stop every model there: on Dec 4 2026, with Ollama 0.40.21, the
// Studio's qwen3.8:27b (an MLX model, whose runner ignores num_ctx) wrote 8,892 tokens in a
// 512-token window with shift false, and a bench chat with Thinking off repeated its five
// answers for 11 minutes (about 60,000 tokens) in an 8K one; num_predict stopped it where
// asked. The chat is counted at 4 bytes a token, fewer tokens than Ollama counts (on
// qwen3.8, prose was 3.9 bytes a token, Go 3.5, HTML 2.9), so the cap is never short of
// what the window holds: where shift false works the window still decides. A chat longer
// than its window keeps a quarter of it for the reply.
func replyCap(numCtx int, msgs []ChatMessage) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content) / 4
	}
	return max(numCtx-n, numCtx/4)
}

// withReplyCap is opts with num_predict set to replyCap when nothing has set one (a copy:
// opts may be a step's own map), for a chat that asked to stop at its window.
func withReplyCap(opts map[string]any, numCtx int, msgs []ChatMessage) map[string]any {
	if _, ok := opts["num_predict"]; ok || numCtx <= 0 {
		return opts
	}
	out := make(map[string]any, len(opts)+1)
	for k, v := range opts {
		out[k] = v
	}
	out["num_predict"] = replyCap(numCtx, msgs)
	return out
}

// replyMaxOK is a Longest reply setting as it's kept: 0 (up to its window), else 1,024 to
// 262,144 tokens.
func replyMaxOK(n int) int {
	if n <= 0 {
		return 0
	}
	return clampInt(n, 1024, 262144)
}

// thinkRoom is the extra window a chat asks for when its model thinks before it answers.
// Without it qwen3.5:9b on FX4 filled an 8K window with thinking and never answered
// (Nov 28); with it, the hub gives 32K where the model can hold it.
const thinkRoom = 16384

// thinkingRoom is what to add to the window of a chat that needs need tokens, for the
// model's thinking: none when the model isn't known to think, or thinking is off and the
// computer can be told so; never past what the model can hold there.
func (a *App) thinkingRoom(req chatReq, need int) int {
	m, where, ok := a.chatModel(req)
	if !ok || !m.HasCap("thinking") {
		return 0
	}
	if ollamaThinkWith(m.ThinkLevels, req.Model, req.Thinking) == "off" && (where == "" || slices.Contains(a.deviceCan(req.Target), "think")) {
		return 0
	}
	room := thinkRoom
	if m.CtxMax > 0 && need+room > m.CtxMax {
		room = m.CtxMax - need
	}
	return max(room, 0)
}

// deviceCan is what the computer with this ID says it can pass on (DeviceView.Can).
func (a *App) deviceCan(id string) []string {
	if a.node != nil {
		for _, d := range a.node.devices() {
			if d.ID == id {
				return d.Can
			}
		}
	}
	return nil
}

// addNote puts a line after the reply's note, if it has one.
func (gen *generation) addNote(s string) {
	gen.mu.Lock()
	prev := gen.note
	gen.mu.Unlock()
	if prev != "" {
		s = prev + " " + s
	}
	gen.emit(genEvent{Type: "note", Reason: s})
}
