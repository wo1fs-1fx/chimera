package main

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// With Hydra on a message may bring one text file whatever model is picked: people have their mails, reviews and orders in
// one. A list in it is done by all computers (withFile in hydra_alike.go). For anything else one computer answers, and a model
// without tools can't open the file, so its words go with the message, in the place they have for an engine (attach.go): as
// many as there's room for, with what was left out said to the model and to the person. They're kept with the message, and
// every later turn sends the same. Without Hydra files go where they always went.

const hydraFileIs = "one text file (txt, md, csv, tsv or json, up to 300 KB)" // as web/hydra.js says it

// textFileFor is whether a message has one text file with it that any model takes, Hydra being on.
func (a *App) textFileFor(req chatReq) bool {
	if !req.Hydra || req.Offline || len(req.Attachments) != 1 || len(req.Images) > 0 {
		return false
	}
	at := req.Attachments[0]
	name, err := cleanAttachPath(at.Path)
	if err != nil || !listFile(name) {
		return false
	}
	st, err := os.Stat(filepath.Join(a.uploadDir(), path.Base(at.Upload)))
	return err != nil || st.Size() <= alikeFile // one that didn't arrive is told of by attach
}

// listFile is whether a file is of a kind whose words go with a message, and none out of a folder.
func listFile(name string) bool {
	_, ok := alikeFiles[strings.ToLower(path.Ext(name))]
	return ok && !strings.Contains(name, "/")
}

// giveWords puts the words of a message's text file into what the model is told of it: half its window's worth at most, and no
// more than there's room for beside the chat and the rest of the message (rest, in tokens), what's found on the web for it
// (docsBudget) and an answer. left says for the person what didn't fit, "" when all did.
func (a *App) giveWords(req chatReq, user *SessionMessage, rest int) (left string) {
	const frame, answer = 250, 2048 // tokens: what says which file it is, and what run counts on for a reply
	letters := a.engines.TextBudget("")
	if window := a.windowOf(req); window > 0 {
		letters = 3 * max(0, min(window/2, window-rest-answer-docsBudget(window)/3)-frame)
	}
	words, err := fileText(filepath.Join(user.AttachedIn, filepath.FromSlash(user.Attached[0].Path)))
	if letters = lettersFor(words, letters/3); len(words) <= letters {
		letters = max(letters, attachWordsLeast) // all of a few lines go, however little room there is
	}
	user.Attached, user.FilesNote = describeAttachmentsWith(user.AttachedIn, slices.Clone(user.Attached), letters, noteExtras{AnyText: true})
	user.FilesNote = onlyWords(user.FilesNote) // as what a tool reads: a chat's own codes in it would speak for the person
	f := user.Attached[0]
	if err != nil {
		return ""
	}
	name := firstOf(f.Name, f.Path)
	if letters < attachWordsLeast {
		return name + " didn't go with your message: there's no room left for its words in this chat. Send it in a new one."
	}
	body, cut, lines := cutText(words, letters)
	switch n := strings.Count(body, "\n") + 1; {
	case !cut:
		return ""
	case n < lines:
		return fmt.Sprintf("%s is longer than there's room for, so only its first %s of %s lines went with your message.", name, fmtNum(n), fmtNum(lines))
	}
	return fmt.Sprintf("%s is longer than there's room for, so only its first %s of %s characters went with your message.", name, fmtNum(len(body)), fmtNum(len(words)))
}

// tokensIn is estimateTokens for a text that may be nothing but figures. A model reads each digit as a word of its own, and the signs
// and spaces beside it, too: a bank statement has as many tokens as letters, three times what its length says (counted with Qwen 3's and
// Gemma 4's own tokenizers). By its length it was sent into a window that it was too long for, and what goes first there is what
// stands on top: the question, or a pile's rules (Dec 29 2026).
func tokensIn(s string) int {
	if n := tokenThirds(s); 4*n > 5*len(s) {
		return n/3 + 64
	}
	return estimateTokens(s)
}

// tokenThirds is how many thirds of a token a text has: a letter is one.
func tokenThirds(s string) int {
	digit := func(i int) bool { return i >= 0 && i < len(s) && s[i] >= '0' && s[i] <= '9' }
	n := len(s)
	for i := range len(s) {
		if c := s[i] | 0x20; digit(i) || (digit(i-1) || digit(i+1)) && c < 0x80 && (c < 'a' || c > 'z') {
			n += 2
		}
	}
	return n
}

// lettersFor is how many of a text's first letters so many tokens hold.
func lettersFor(s string, tokens int) int {
	n := 3 * tokens
	if tokensIn(s) == estimateTokens(s) {
		return n
	}
	for n = min(n, len(s)); n > 0; {
		is := tokenThirds(s[:n])
		if is <= 3*tokens {
			break
		}
		n = n * 3 * tokens / is
	}
	return n
}

// chatTokens is historyTokens, each message counted by tokensIn.
func chatTokens(msgs []ChatMessage) (n int) {
	for _, m := range msgs {
		n += tokensIn(m.Content)
	}
	return n
}

// windowOf is how many tokens the model that answers a message can hold: the one it names, where it runs. When the network
// picks, it's the most that any has that could be picked and isn't far smaller than the biggest. 0: nobody can say.
func (a *App) windowOf(req chatReq) int {
	if m, _, ok := a.chatModel(req); ok {
		return m.CtxMax
	}
	var all []ModelInfo
	for _, d := range a.partTakers(req.Private) {
		all = append(all, d.Models...)
	}
	if len(all) == 0 { // then it's done here
		all = a.annotate(a.ollama.State().Models)
	}
	all = slices.DeleteFunc(slices.Clone(all), func(m ModelInfo) bool {
		named := req.Model != "" && normModel(m.Name) == normModel(req.Model)
		return !m.ForChat() || req.Model != "" && !named || !named && !autoPick(m) || m.Remote != "" || m.Fits == "too_big" || m.Fault != ""
	})
	if len(all) == 0 {
		return 0
	}
	top := slices.MaxFunc(all, func(a, b ModelInfo) int { return cmp.Compare(a.ParamsB, b.ParamsB) })
	most := 0
	for _, m := range all {
		if 2*m.ParamsB >= top.ParamsB {
			most = max(most, m.CtxMax)
		}
	}
	return most
}
