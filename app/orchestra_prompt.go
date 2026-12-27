package main

// What an orchestrator's model is sent (Dec 26 2026). The same words go to any model that leads, to the ones measured
// with the test requests, and into the examples a model of its own is trained on: a model trained on other words than
// it's sent later has learned something else. So they stand here alone, they have a version, and whatever keeps a run,
// an example or a trained model keeps the version with it. Any change to them, also to how a catalogue reads
// (orchCatalogue.words) or a check (orchCheckKinds), is a new version, and TestTheOrchestratorsWordsAreKept says so.
//
// It's a talk of up to four turns, each with the turns before it:
//   the rules, and what there is with the request    -> a plan (again, with what's wrong, while it can't work)
//   what came back of its pieces                     -> the prompt it builds from
// What there is comes first and the request last: the beginning is then the same from request to request, and a
// server that keeps what it has read needn't read it again.

import (
	"fmt"
	"path/filepath"
	"strings"
)

const orchPromptVersion = 3

const (
	orchBeforeMax  = 12_000 // characters of the chat before the request
	orchGivenMax   = 60     // the person's files that are named
	orchFileShown  = 6_000  // characters of a text a piece wrote that are shown whole
	orchFileBegins = 1_500  // and of a longer one, its beginning
	orchBackMax    = 40_000 // characters of all that came back
)

// orchSystem is the rules. The checks' list and the example are filled in from the code that reads them.
const orchSystem = `You are the orchestrator of Chimera, an app that shares AI models and tools across one person's computers. You get what there is to call on right now, and a request. You decide how it gets done: which pieces there are, who does each one, with which tools and which prompt, and how a program can tell that it came out right. Chimera then runs the pieces. When they're back, you write the prompt for the build, and build the result from them.

Answer with one JSON object, and nothing before or after it.

What one model does best in one go, such as an answer, a text, or a page or script for which nothing has to be made or looked up first:
{"title": "...", "alone": true, "why": "..."}

Everything else:
{"title": "...", "pieces": [...], "build": {...}}

# A piece
Each has "id" (a short name of its own), "by" (job, head or tool), and "checks".
"makes": the files it gives, by their paths in the chat's folder, such as "facts.md" or "assets/boat.glb".
"uses": the files it takes, the person's or those of other pieces. It starts once they're there. Pieces that don't wait for each other run at the same time.
"depends_on": only for a piece whose answer in words this one needs: its id. The answer goes along with the prompt.

"by": "job" is a model on another computer. "prompt" is all it knows: not the request, not the chat, not the other pieces. So say in it what to make and what for, how long or how big, and every name, number and wish of the request that it needs. "tools" are the ones it may use, "show" those files of "uses" that it has to see. Give "computer" and "model" only when it matters which. It writes one text file, or answers in words when "makes" is left out.
"by": "head" is the Head in "head". It works from "prompt", or from one file in "uses", with "options", and makes the one file in "makes".
"by": "tool" is one call to "tool" on this computer, with the "args" that tool takes. An app's args name its "action".

# The build
"build" is what you make yourself when the pieces are back, with this computer's tools: its "makes" and "checks". What has to fit together, such as a page or a game's code, is one piece of work, and it's yours. Leave "build" out when the pieces are all that was asked for.

# How to split
- A picture, a 3D model, a song or a film comes from a Head or from make_assets, also when it's all that was asked for: "alone" can't make one. A script draws charts and plain shapes, and nothing that anybody would call a painting or a photo.
- As few pieces as will do, and never more than 12. A piece is worth having when it needs a tool that the build doesn't have, or when it takes long and can go on beside others.
- Use only what's there now, by the names it has there.
- A computer does one job at a time, so more jobs than computers wait for each other.
- Files that the request names keep their names.

# Checks
They're how a program finds out whether something came out right, so choose ones that only hold when it did. A program is tried, not read: have whoever writes it end it with a line that prints what it gives for an example you know the answer to, and check for that answer. Each is {"kind": "..."} with what that kind takes, and with "file" when there are several files:
%s

# An example
The request: %s
The plan:
%s`

const (
	orchExampleAsk = `Make a page about beehives on city roofs, bees.html, with a photo of one and what a hive needs in each season, with links to where that comes from.`

	orchExample = `{"title": "Beehives on city roofs", "pieces": [
 {"id": "photo", "by": "tool", "tool": "make_assets", "args": {"assets": [{"kind": "picture", "look": "photo of two wooden beehives on a flat city roof in warm evening light, skyline behind them", "name": "roof-hive"}]}, "makes": ["assets/roof-hive.jpg"], "checks": [{"kind": "look", "ask": "Does the picture show beehives on a roof?"}]},
 {"id": "seasons", "by": "job", "tools": ["web_search", "read_url"], "prompt": "Find out what a honey bee hive on a city roof needs in spring, summer, autumn and winter. Read at least three good sources, such as beekeepers' associations. Write a Markdown text of 250 to 400 words with one heading for each season and two to four short points under it, and after each point the link it comes from.", "makes": ["seasons.md"], "checks": [{"kind": "links", "min": 3}, {"kind": "has", "words": ["spring", "summer", "autumn", "winter"]}]}],
 "build": {"makes": ["bees.html"], "checks": [{"kind": "page"}, {"kind": "has", "words": ["assets/roof-hive.jpg", "winter"]}, {"kind": "links", "min": 3}]}}`
)

// orchChecksTold lists the kinds of check for a plan's writer.
func orchChecksTold() string {
	var b strings.Builder
	for i, k := range orchCheckKinds {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- %s", k.kind)
		if k.files != nil {
			fmt.Fprintf(&b, " (%s)", strings.Join(k.files, " "))
		}
		fmt.Fprintf(&b, ": %s", k.does)
		if k.like != "" {
			fmt.Fprintf(&b, ". Like %s", k.like)
		}
	}
	return b.String()
}

// orchRules is the first message.
func orchRules() string {
	return fmt.Sprintf(orchSystem, orchChecksTold(), orchExampleAsk, orchExample)
}

// orchRequest is what a plan is written for.
type orchRequest struct {
	Text   string     `json:"text"`
	Files  []orchFile `json:"files,omitempty"`  // the person's, by their paths in the chat's folder
	Made   []orchFile `json:"made,omitempty"`   // those this chat's replies made before
	Before string     `json:"before,omitempty"` // the chat before it, in words
}

// orchFile is a file in the chat's folder with what it is.
type orchFile struct {
	Path string `json:"path"`
	What string `json:"what,omitempty"` // "picture, PNG, 1200 × 800, 1.1 MB"
	Sum  string `json:"sum,omitempty"`  // SHA-256, for the files pieces made
}

// orchPaths are the paths of files.
func orchPaths(files []orchFile) (out []string) {
	for _, f := range files {
		out = append(out, f.Path)
	}
	return out
}

// orchFileAt is a file of the folder, with what it is.
func orchFileAt(folder, rel string, size int64, has func(string) bool) orchFile {
	return orchFile{Path: rel, What: factsWords(readFacts(filepath.Join(folder, filepath.FromSlash(rel)), rel, size, has), size, 1)}
}

// orchAskPlan is the talk that a plan is the answer to.
func orchAskPlan(c *orchCatalogue, r orchRequest) []ChatMessage {
	var b strings.Builder
	b.WriteString("# What there is now\n" + c.words())
	if before := strings.TrimSpace(r.Before); before != "" {
		b.WriteString("\n\n# The chat before\n" + capTail(before, orchBeforeMax))
	}
	b.WriteString(orchFilesTold("The person's files", r.Files))
	b.WriteString(orchFilesTold("Files your earlier replies made, which may be changed or made anew", r.Made))
	return []ChatMessage{{Role: "system", Content: orchRules()},
		{Role: "user", Content: strings.TrimRight(b.String(), "\n") + "\n\n# The request\n" + strings.TrimSpace(r.Text)}}
}

// orchFilesTold lists files under a heading.
func orchFilesTold(head string, files []orchFile) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n\n# %s", head)
	for i, f := range files {
		if i == orchGivenMax {
			fmt.Fprintf(&b, "\n- and %d more", len(files)-i)
			break
		}
		b.WriteString("\n- " + f.Path)
		if f.What != "" {
			b.WriteString(": " + f.What)
		}
	}
	return b.String()
}

// orchAskAgain follows a plan that can't work: the model's own words, and what's wrong with them.
func orchAskAgain(talk []ChatMessage, said, wrong string) []ChatMessage {
	return append(talk[:len(talk):len(talk)], ChatMessage{Role: "assistant", Content: said}, ChatMessage{Role: "user", Content: wrong})
}

// orchAskBuild follows a plan whose pieces are over: what came back, and the ask for the prompt to build from.
func orchAskBuild(talk []ChatMessage, plan, back string) []ChatMessage {
	return append(talk[:len(talk):len(talk)], ChatMessage{Role: "assistant", Content: plan},
		ChatMessage{Role: "user", Content: "The pieces are over. What came back:\n\n" + back + "\n\n" + orchBuildAsk})
}

const orchBuildAsk = `Now write the prompt for the build. You'll get it together with the request, what's above and this computer's tools, and with nothing else of this. Say what to make and how it should look, read or work; what goes into it from what came back, each file by its path; what to do about what didn't come or came out wrong; and what to try out before it's done. Write plain words to yourself, with no more of them than the work needs, and answer with that prompt alone.`

// orchTalkTokens is about how much room a talk takes.
func orchTalkTokens(talk []ChatMessage) (n int) {
	for _, m := range talk {
		n += estimateTokens(m.Content)
	}
	return n
}
