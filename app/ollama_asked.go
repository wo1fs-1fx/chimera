package main

// What a message plainly asks to be done, for the lines that have a model in Ollama do it (ollama_slips.go and
// ollama_meant.go). A small model does what such a line says, so a message that only speaks of deleting files must
// never bring one that says to. What counts is a sentence that begins with what's to be done, after its manners ("Ok,
// could you please rename these?"), or that goes on with it ("Make a folder and move the pictures there"). A question
// about it, an "if", a "don't" anywhere in the message and somebody else's words don't count. English only. Where
// there's doubt nothing was asked for: that's a nudge less, and the other way round it's the person's files.

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// askVerbs are what a request begins with: what the rules know how to do, and what goes before it ("find … and …").
const askVerbs = `(?:add|append|archive|back|brew|bring|call|cargo|change|check|clean|combine|compress|convert|copy|correct|count|create|crop|cross|cut|declutter|delete|discard|do|download|duplicate|edit|erase|execute|export|extract|find|fix|generate|get|git|give|go|grab|group|insert|install|join|jot|kill|launch|list|locate|look|make|mark|merge|move|name|npm|open|organi[sz]e|paste|pip3?|place|prepare|build|print|put|quit|read|remind|remove|rename|replace|resize|revert|rewrite|rotate|run|save|search|see|set|show|shrink|sort|split|start|switch|take|throw|tick|tidy|transcode|translate|summari[sz]e|trash|trim|try|turn|type|undo|unpack|untar|unzip|update|use|write|zip)`

var (
	// askSaid is what's in quotes, a name or somebody's words.
	askSaid = regexp.MustCompile(`"[^"\n]*"|(?:^|[\s(])'[^'\n]+'(?:$|[\s).,;:!?])`)
	// askManners is what stands before a request.
	askManners = regexp.MustCompile(`^(?:[\s,!…]+|[-–—]\s|(?:hey|hi|hello|ok|okay|alright|all right|right|well|so|now|then|next|also|and|first|finally|lastly|afterwards|thanks|thank you|thx|great|good|perfect|nice|cool|yes|yeah|yep|no|sure|oh|hmm|sorry|actually|please|pls|plz|kindly|just|simply|quickly|again|chimera|computer|go ahead and|let's|lets|i(?:'d| would) like you to|i (?:want|need) you to)\b[\s,!…]*)+`)
	askPolite  = regexp.MustCompile(`^(can|could|would|will) (?:you|u|ya)\b`)
	askPlease  = regexp.MustCompile(`\b(?:please|pls|plz)\b`)
	// askMine is all that's left of "can you delete my files?", which may well be asked by someone who fears it.
	askMine = regexp.MustCompile(`^(?:\w+ ){1,3}(?:all )?(?:of )?my (?:own )?(?:files?|folders?|photos?|pictures?|images?|videos?|documents?|stuff|things|data)\W*$`)
	// askHeld: something in the message isn't to be done, or not for real.
	askHeld = regexp.MustCompile(`\b(?:don'?t|do not|doesn'?t|does not|didn'?t|did not|never|not|nothing|no need|cannot|can'?t|won'?t|shouldn'?t|mustn'?t|wouldn'?t|isn'?t|aren'?t|wasn'?t|haven'?t|hasn'?t|without|instead of|rather than|unless|hypothetical(?:ly)?|pretend|imagine|suppose|what if|in theory|hold on|wait|stop|afraid|scared|worried|nervous|joking|kidding|(?:for|an|as) example|for instance|by accident|accidentally|on click|each time|every time)\b|\be\.g|\bi\.e|\b(?:and|or) (?:i|you|we|they)(?:'ll|'re| will| are| would)\b|\bwhen(?:ever)? (?:i|the|an?|it's|it is|someone|users?|clicked|pressed)\b`)
	// askItem is a line of a list or a quote: it may be what somebody has to do, or did.
	askItem  = regexp.MustCompile(`^(?:[-*•>#|–—]|\d{1,3}[.)]\s|\w[.)]\s)`)
	askEnd   = regexp.MustCompile(`[.!?;]+(?:["')]*\s+|["')]*$)`)
	askBegin = regexp.MustCompile(`^` + askVerbs + `\b`)
	askNext  = regexp.MustCompile(`(?:,\s*(?:and then |and |then )?|;\s*|\s(?:and then|and|then|&) )(?:please |also |just |now )*(` + askVerbs + `)\b`)
	// askUnder: a verb after one of these may belong to it ("tell me what happens when I open it and delete …").
	askUnder = regexp.MustCompile(`\b(?:when(?:ever)?|if|after|before|once|until|while|because|since|that|which|who|whose|what|how|why|whether|where)\b|\bto ` + askVerbs + `\b`)
	// askReport: "git push fails" tells of it.
	askReport = regexp.MustCompile(`^(?:\S+ ){1,3}?(?:fails|failed|failing|says|gives|gave|throws|threw|hangs|hung|crashes|crashed|prints|shows|returns|breaks|broke|complains)\b`)
)

// askText is a message as the rules read it: in small letters, with straight quotes and without its code. Of long text
// they read its beginning and its end, since what's asked stands before what's pasted or after it.
func askText(text string) string {
	s := strings.ToLower(askQuotes.Replace(text))
	s = strings.TrimSpace(codeFences.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > 1000 {
		s = string(r[:500]) + "\n" + string(r[len(r)-300:])
	}
	return s
}

var askQuotes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`)

// notQuoted is text without what's said in it in quotes. Two words or fewer are a name.
func notQuoted(s string) string {
	return askSaid.ReplaceAllStringFunc(askQuotes.Replace(s), func(q string) string {
		if strings.Count(strings.TrimSpace(q), " ") < 2 {
			return q
		}
		return " … "
	})
}

// askWay is what requests of one kind begin with, what goes on with one, and what holds a whole message back.
type askWay struct{ begin, next, held *regexp.Regexp }

// plainAsks reads what a message (askText) asks for. todo is what's to be done, each from its verb on; wants are its
// sentences without their manners, for the questions that something here answers.
func plainAsks(s string) (todo, wants []string) { return asksOf(s, askWay{askBegin, askNext, askHeld}) }

// asksOf is plainAsks for requests of another kind: those for an open program's work (programs_slips.go).
func asksOf(s string, way askWay) (todo, wants []string) {
	s = strings.NewReplacer(`"`, "", "`", "").Replace(notQuoted(s))
	held, listed := way.held.MatchString(s), false
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || listed || askItem.MatchString(line) {
			continue
		}
		listed = strings.HasSuffix(line, ":") // what follows is what it speaks of
		for line != "" {
			one := line
			if at := askEnd.FindStringIndex(line); at != nil {
				one = line[:at[1]]
			}
			line, one = line[len(one):], strings.TrimSpace(one)
			b := askManners.ReplaceAllString(one, "")
			asked := !strings.Contains(one, "?") || askPlease.MatchString(one)
			if m := askPolite.FindStringSubmatch(b); m != nil {
				b = askManners.ReplaceAllString(b[len(m[0]):], "")
				asked = askPlease.MatchString(one) || (m[1] == "can" || m[1] == "could") && !askMine.MatchString(b)
			}
			if b == "" {
				continue
			}
			wants = append(wants, b)
			if asked && !held && way.begin.MatchString(b) {
				todo = append(todo, askParts(b, way.next)...)
			}
		}
	}
	return todo, wants
}

// askParts are the things one sentence asks for, one after the other: "zip up the folder and put it on my desktop".
func askParts(s string, next *regexp.Regexp) []string {
	from := []int{0}
	till := []int{}
	for _, m := range next.FindAllStringSubmatchIndex(s, 20) {
		if askUnder.MatchString(s[:m[0]]) {
			break
		}
		from, till = append(from, m[2]), append(till, m[0])
	}
	till = append(till, len(s))
	var out []string
	for i := range from {
		if part := strings.TrimSpace(s[from[i]:till[i]]); part != "" && !askReport.MatchString(part) {
			out = append(out, part)
		}
	}
	return out
}

// ---------- files there aren't ----------

// What files are said to be in: up to what it is, and with a word after it that makes it a place.
const (
	askThings = `\b(?:(?:files?|file ?names?|names|folders?|director(?:y|ies)|photos?|pictures?|images?|videos?|songs?|documents?|pdfs?)(?: [\w'-]+){0,2}?|` + askNamed + `) (?:in|from|inside|within) `
	askThis   = `(?:(?:your|that|this|these|those) (?:[\w'-]+ ){0,2}?|the (?:(?:first|second|third|last|previous|above|earlier|made-up|whole|entire) )?)`
	askPlace  = `\b(?: (?:folders?|director(?:y|ies)|projects?|repo(?:sitory)?|disk|drive)\b)?`
)

var (
	// askMadeUp: the files it speaks of are in something made up ("the files in your example", "the folders in that
	// tree"), and askExample in a folder or a project that is. askSaidIn: they're in something that was said, and may
	// be files here or not.
	askMadeUp  = regexp.MustCompile(askThings + askThis + `(?:examples?|samples?|exercises?|structures?|hierarchy|trees?|diagrams?|outlines?|layouts?|puzzles?|scenarios?|questions?|sketch(?:es)?|mock-?ups?|illustrations?)` + askPlace)
	askExample = regexp.MustCompile(`(?:` + askThings + `)?\byour (?:[\w'-]+ ){0,2}?(?:example|sample|made-up|imaginary|fictional|mock) (?:files?|folders?|director(?:y|ies)|projects?|structure|names?)\b`)
	askSaidIn  = regexp.MustCompile(askThings + askThis + `(?:tables?|answers?|repl(?:y|ies)|messages?|suggestions?|listings?)` + askPlace + `|\b(?:sort|order|rank|group) [^.?!\n]{0,30}?\byou(?:'ve| have)?(?: just)? (?:listed|named|gave|given|showed|shown|mentioned|wrote)\b`)
	endsPlace  = regexp.MustCompile(`(?:folders?|director(?:y|ies)|projects?|repo(?:sitory)?|disk|drive)$`)
)

// notMadeUp is a message (askText) without the files it speaks of that are made up, and notInChat without those too
// that may only have been spoken of. Asked to shorten the names in its own example, a model that did so in words would
// be sent to the person's files.
func notMadeUp(s string) string { return askLess(askMadeUp, askExample.ReplaceAllString(s, " … ")) }

func notInChat(s string) string { return askLess(askSaidIn, notMadeUp(s)) }

// askLess leaves out what re finds, unless it's a place: the examples folder may well be here.
func askLess(re *regexp.Regexp, s string) string {
	return re.ReplaceAllStringFunc(s, func(m string) string {
		if endsPlace.MatchString(m) {
			return m
		}
		return " … "
	})
}

// ofMadeUp says whether a message speaks of files that are made up.
func ofMadeUp(text string) bool {
	s := askText(text)
	return notMadeUp(s) != s
}

// ---------- a change to something ----------

var (
	askChange = regexp.MustCompile(`^(?:tick|(?:check|cross) off|put|jot|undo|add|append|insert|fix|correct|rename|change|update|delete|remove|move|copy|edit|replace|save|sort|mark|tidy|clean|rewrite)\b`)
	// askNoChange: said that way it's something else ("add up the amounts", "correct me if I'm wrong").
	askNoChange = regexp.MustCompile(`^(?:put (?:simply|differently|briefly|another way|yourself)|add (?:up\b|\d|(?:all )?(?:of )?(?:the |these |those )?(?:numbers|amounts|figures|values))|(?:correct|save|fix|update) (?:me|us|yourself)\b|mark my|copy that|move on\b|change the (?:subject|topic))`)
	askPuts     = regexp.MustCompile(`^(?:add|append|check|cross|insert|jot|put|save|tick|undo)\b`)
	askSaves    = regexp.MustCompile(`^save (?:it|this|that|them|these|those|everything)\b`)
	// askKept is something the person keeps somewhere ("my letter", "the shopping list"). A text, a story or a table
	// that isn't said to be theirs may be the one in the chat, and what askOurs names is.
	askKept = regexp.MustCompile(`\b(?:my|our) (?:[\w'-]+ ){0,3}?(?:` + askPaperwork + `|texts?|tables?|scripts?|code|programs?|stor(?:y|ies)|poems?|books?|chapters?|manuscript|presentations?|slides|projects?|plans?|drafts?|pages?|sites?)\b|\b(?:the|this|that|these|those) (?:[\w'-]+ ){0,2}?(?:` + askPaperwork + `)\b`)
	askOurs = regexp.MustCompile(`\byou(?:'ve| have)?(?: just)? (?:wrote|written|gave|given|made|drafted|sent|said|suggested|showed|shown|came up with)\b|\byour (?:own |last |first |second |third |previous |earlier |new )*(?:answers?|reply|replies|response|code|text|story|poem|version|message|draft|e-?mail|letter|table|list|script|function|summary|words|sentences?|paragraphs?|ideas?|suggestions?)\b|\babove\b`)
	// askNames: it speaks of a file or a folder.
	askNames = regexp.MustCompile(`\b(?:files?|folders?)\b|~/|\b[\w-]+\.` + askDocs + `\b|\b[\w-]+\.(?:txt|md|log|json|html?|css|js|ts|py|go|ya?ml|toml|ini|xml|png|jpe?g|gif|webp|svg)\b`)
)

// askPaperwork is what people keep in files, by what they call it.
const askPaperwork = `(?:lists?|letters?|notes?|documents?|docs?|spreadsheets?|sheets?|config(?:uration)?|settings|readme|to-?dos?|diary|journal|calendar|budget|reports?|invoices?|receipts?|contracts?|lease|essays?|thesis|homework|r[eé]sum[eé]|cv|recipes?|websites?|web ?pages?|logs?|schedule|expenses|inventory)`

// holdsText says whether a message (askText) holds what it speaks of: a colon with a good deal of text after it. A
// few things to put on a list aren't that.
func holdsText(s string) bool {
	_, rest, _ := strings.Cut(strings.ReplaceAll(s, ":\n", ": "), ": ")
	if len(strings.Fields(rest)) >= 40 {
		return true
	}
	for _, line := range strings.Split(rest, "\n") {
		if len(strings.Fields(line)) >= 12 {
			return true
		}
	}
	return false
}

// asksForChange says whether a message plainly asks for something to be changed that's neither in the message itself
// nor in the chat.
func asksForChange(text string) bool {
	s := askText(text)
	if pastedAsk.MatchString(s) || holdsText(s) || strings.Contains(text, "```") {
		return false
	}
	s = notMadeUp(s)
	todo, _ := plainAsks(s)
	for _, r := range todo {
		if !askChange.MatchString(r) || askNoChange.MatchString(r) || !askNames.MatchString(s) && (askOurs.MatchString(r) || !askKept.MatchString(s) && !askSaves.MatchString(r)) {
			continue
		}
		// "Fix the grammar: he go to school" holds it, "add to my list: milk" doesn't, nor what names a file.
		if in, it, _ := strings.Cut(r, ":"); strings.TrimSpace(it) == "" || askPuts.MatchString(in) || askNames.MatchString(in) {
			return true
		}
	}
	return false
}

// ---------- words asked for ----------

var (
	// askWords begins a request for a piece of writing. What it says of "I" may be anybody's.
	askWords = regexp.MustCompile(`^(?:write|draft|compose|translate|make up|invent|imagine|pretend|act as|role-?play|come up with|tell (?:me|us) (?:an?|some|another)|(?:give|show) (?:me|us) (?:\w+ ){1,3}(?:examples?|jokes?|stor(?:y|ies)|riddles?|names?|quotes?|ideas?|words?|sentences?))\b`)
	// askHow begins a question that's answered with how it's done or why it's so, whoever's files it is about.
	askHow = regexp.MustCompile(`^(?:how (?:do|does|did|can|could|would|should|to|come)\b|why\b|(?:what|which)(?:'s| is|s|) (?:the |a )?(?:\w+ )?(?:way|difference)\b|is (?:it|there) (?:\w+ )?(?:safe|possible|ok|okay|allowed|normal|way|risk|danger(?:ous)?)\b|(?:should|what should|where should|when should|may|must) i\b|(?:tell|teach|show) me how\b|(?:can|could) you (?:tell|teach|show) me how\b)`)
)

// wantsWords says whether a message asks for a piece of writing, or how something is done, and for nothing that's in
// the person's files.
func wantsWords(text string) bool {
	s := askText(text)
	_, wants := plainAsks(s)
	return slices.ContainsFunc(wants, askHow.MatchString) || !askKept.MatchString(s) && !askNames.MatchString(s) && slices.ContainsFunc(wants, askWords.MatchString)
}

// ---------- a file that's to go, or to have another name ----------

var (
	askThrow  = regexp.MustCompile(`^(?:(?:delete|trash|discard|erase|remove|get rid of|throw (?:away|out)) (.+)|throw (.+?) (?:away|out)\b.*)$`)
	askRename = regexp.MustCompile(`^(?:rename|name|call|(?:change|give) .*\bname)\b`)
	askObject = regexp.MustCompile(`^(.*?)(?: (?:from|in|on|at|of|to|with|for|because|since|so|as|please|now|then|again|too|instead|there|here|and then)\b.*|[,;:!?].*|\.)?$`)
)

// asksToThrow says whether a message plainly asks for this file to be thrown away, by its name with its ending or
// without ("delete recipe.txt", "get rid of the old recipe").
func asksToThrow(text, p string) bool {
	todo, _ := plainAsks(askText(text))
	for _, r := range todo {
		m := askThrow.FindStringSubmatch(r)
		if m == nil || askAway.MatchString(r) {
			continue
		}
		if m = askObject.FindStringSubmatch(m[1] + m[2]); m != nil && namesFile(m[1], p) {
			return true
		}
	}
	return false
}

// asksToRename says whether a message plainly asks for a file to have another name, and gives the one or the other.
func asksToRename(text, p, now string) bool {
	todo, _ := plainAsks(askText(text))
	for _, r := range todo {
		if askRename.MatchString(r) && (hasName(r, p) || hasName(r, now)) {
			return true
		}
	}
	return false
}

// hasName says whether words hold a file's whole name.
func hasName(words, p string) bool {
	name, in := strings.ToLower(path.Base(p)), " "+strings.TrimSpace(askMarks.ReplaceAllString(words, " "))+" "
	return strings.Contains(in, " "+name+" ") || strings.Contains(in, "/"+name+" ")
}

// askKinds are files by their kind: "the old photos" isn't photos.zip.
var askKinds = regexp.MustCompile(`^` + askFiles + `$`)

// namesFile says whether words name a file: by its whole name, or as what they end in without its ending.
func namesFile(words, p string) bool {
	if hasName(words, p) {
		return true
	}
	bare := strings.NewReplacer("-", " ", "_", " ")
	name := strings.ToLower(path.Base(p))
	stem := strings.TrimSpace(bare.Replace(strings.TrimSuffix(name, path.Ext(name))))
	return len(stem) > 2 && !askKinds.MatchString(stem) && strings.HasSuffix(" "+strings.TrimSpace(bare.Replace(words)), " "+stem)
}

// askMarks are the marks after a word.
var askMarks = regexp.MustCompile(`[,;:!?]+(?:\s|$)|\.+(?:\s|$)`)
