package main

// Offering a model in Ollama its tools when a message needs them. They're off until the person switches them on
// (Session → Connectors), and someone who asks for the biggest file in their Downloads shouldn't have to know that
// switch. So a message whose words plainly ask for something on this computer, which a model with no tools can only
// say it can't do, has the page offer them under the message box, as it offers a skill (POST /api/skills/suggest).
// Nothing is switched on unless the person clicks.
//
// Words decide, not a model: this runs as someone types, on computers with one small model that may be busy. It's
// English only, and leans to silence: a chip under a message that didn't need it is a nuisance each time. A question
// about how something is done is answered with words, and a page, a program or a story asked for is written in the
// reply, so neither is offered tools for what it mentions, unless it says where on this computer. On messages it
// hadn't seen (Dec 22 2026) it noticed 37 of the 45 that needed tools and was wrong about 2 of the 55 that didn't;
// those ten were then put right.

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// toolAsk is one way a message asks for something on this computer.
type toolAsk struct {
	re    *regexp.Regexp
	needs []string       // the tools that do it, any of them (none: reading and writing files, which every such chat has)
	place bool           // it says where on this computer, so it counts in a request for a page or a program too
	with  string         // what goes with the first of needs in the call that does it: `do "open"`
	first bool           // it's about files that aren't named, which have to be looked at first
	know  bool           // what goes in it may have to be found first
	not   *regexp.Regexp // and it doesn't ask for that when it says this
}

// What the rules share: files by what people call them, and by their kinds.
const (
	askFiles   = `(?:files?|folders?|documents?|photos?|pictures?|images?|screenshots?|videos?|movies|clips?|recordings?|songs?|mp3s?|mp4s?|pdfs?|scans?|receipts?|invoices?|spreadsheets?|downloads|episodes?|zips?)`
	askMedia   = `(?:files?|photos?|pictures?|images?|screenshots?|videos?|movies?|clips?|recordings?|songs?|audio|podcasts?|pdfs?|scans?|docx?|heics?|movs?|mp3s?|mp4s?|m4as?|wavs?|pngs?|jpe?gs?|gifs?|webps?)`
	askPapers  = `(?:files?|documents?|docs?|pdfs?|spreadsheets?|photos?|invoices?|receipts?|contract|lease|r[eé]sum[eé]|cv|essay|scans?|passport|certificates?|tax returns?|recipes?|manual|presentation|slides|draft|thesis|homework|notes)`
	askDocs    = `(?:pdf|docx?|xlsx?|csv|tsv|pptx?|rtf|odt|ods|odp|epub|pages|numbers|zip|heic|mov|m4a|wav|mp3|mp4|mkv|eml|ics)`
	askDone    = `(?:$|[?.!,;:]| (?:i|we|and|that|which|in|on|from|by|into|to|with|for|so|please)\b)`
	askProgram = `(?:finder|safari|chrome|firefox|spotify|apple music|the music app|notes app|the mail app|messages app|calendar app|the calculator|calculator app|the terminal|system settings|photoshop|blender|microsoft word|excel|powerpoint|preview|vs ?code|xcode|slack|discord|zoom|steam|photo booth)`
)

// askLayout: it's a page's pictures that are moved, not files.
var askLayout = regexp.MustCompile(`\b(?:left|right|top|bottom|middle|cent(?:er|re)|side|corner|header|footer|page|section|slide|above|below|under|next to|columns?|rows?)\b`)

var toolAsks = []toolAsk{
	// a place on this computer
	{re: regexp.MustCompile(`(?:^|[\s"'(` + "`" + `])(?:~/[\w.]|/users/|/home/\w|/volumes/|[a-z]:\\)`), place: true},
	{re: regexp.MustCompile(`\bmy (?:downloads|documents)\b(?: folder)?`), place: true},
	{re: regexp.MustCompile(`\bmy desktop\b(?: folder)?(?:$|[?.!,;:]| (?:and|that|which|by|into?|to|with|has|is|are|from|so|for|please|right|called|named|looks?|folder)\b)`), place: true},
	{re: regexp.MustCompile(`\b(?:downloads?|documents|desktop|pictures|movies|music|photos|home|icloud(?: drive)?) (?:folder|directory)\b`), place: true},
	{re: regexp.MustCompile(`\b(?:in|from|into|to|of|through|inside) (?:my )?(?:downloads|documents|icloud drive)\b`), place: true},
	{re: regexp.MustCompile(`\bmy (?:[\w'-]+ ){1,3}(?:folder|directory)(?: (?:is|has)\b|` + askDone + `)`), place: true},
	{re: regexp.MustCompile(`\b(?:files|photos|pictures|images|videos|documents|pdfs|songs|everything|anything)\b[^.?!\n]{0,30}\bin (?:(?:this|that|my) (?:folder|directory)\b|the (?:folder|directory)` + askDone + `)`)},
	{re: regexp.MustCompile(`\bwhich (?:folder|directory) (?:has|have|holds|is|takes|uses)\b`)},
	{re: regexp.MustCompile(`\b(?:open|read|list|show|look|find|search|sort|organi[sz]e|tidy|clean|rename|move|copy|delete|zip|count|go through|check|what(?:'s| is| are|s)|which|how many|biggest|largest)\b[^.?!\n]{0,60}\b(?:this|that|the|my|each|every) (?:folder|directory)\b(?: (?:$|[^s]))?`)},
	// a file by its name: one a chat has no other way to is enough, a text or a picture has to have something done to it
	{re: regexp.MustCompile(`(?:^|[\s"'(` + "`" + `])[\w-][\w.-]*\.` + askDocs + `\b`)},
	{re: regexp.MustCompile(`\b(?:read|open|summari[sz]e|look|check|what(?:'s| is| are| does|s)|find|fix|edit|change|update|add|remove|tick|sort|translate|compare|merge|count|save|write|put|proofread|go through)\b[^?!\n]{0,80}\b[\w-]+\.(?:txt|md|log)\b`)},
	{re: regexp.MustCompile(`\b(?:open|look at|what(?:'s| is|s) in)\b[^?!\n]{0,60}\b[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp)\b`)},
	{re: regexp.MustCompile(`\b(?:resize|crop|convert|compress|rotate|shrink|trim)\b[^?!\n]{0,60}\b[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp|heic|mov|mp4|mkv|mp3|m4a|wav)\b`), needs: []string{"convert_file"}},
	{re: regexp.MustCompile(`\bmake (?:the |my )?[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp|heic|mov|mp4|mkv|mp3|m4a|wav)\b[^?!\n]{0,40}\b(?:smaller|bigger|larger|shorter|wide|high|tall|pixels|px)\b`), needs: []string{"convert_file"}},
	{re: regexp.MustCompile(`\b(?:rename|move|delete|trash|remove|copy|duplicate) (?:the file |the |my |this file )?[\w-][\w.-]*\.[a-z][a-z0-9]{1,4}\b`), needs: []string{"organize_files", "run_command"}},
	{re: regexp.MustCompile(`\b(?:run|execute|open|read)\b[^?!\n]{0,30}\b[\w-]+\.(?:py|json|sh|ipynb|blend)\b`)},
	// their own papers and pictures, looked for
	{re: regexp.MustCompile(`\b(?:find|locate|dig up|look for|search for|where(?:'s| is| are|s)|where did i (?:put|save|leave))\b[^.?!\n]{0,20}\bmy (?:[\w'-]+ ){0,4}` + askPapers + `\b`)},
	{re: regexp.MustCompile(`\b(?:search|look|go|check|dig|grep) (?:in |through |inside )?my (?:[\w'-]+ ){0,2}(?:files|notes|documents|folders?|photos|emails?)\b`)},
	{re: regexp.MustCompile(`\b(?:in|from|through) my (?:files|notes folder|notes file)\b`)},
	{re: regexp.MustCompile(`\b(?:find|search|look for|list|show|delete|clean up|free up|organi[sz]e|which|how many|biggest|largest)\b[^.?!\n]{0,60}\b(?:files?|folders?|documents?|photos?|pictures?|videos?|duplicates?)\b[^.?!\n]{0,40}\bon (?:my|this) (?:computer|mac|macbook|pc|laptop|machine|drive|disk)\b`)},
	{re: regexp.MustCompile(`\bwhat (?:files|photos|pictures|videos|documents|apps|programs)\b[^.?!\n]{0,40}\bon (?:my|this) (?:computer|mac|macbook|pc|laptop|machine|drive|disk)\b`)},
	{re: regexp.MustCompile(`\b(?:files?|things?|photos?|pictures?|pdfs?|documents?) (?:that )?i (?:just |last |recently )?(?:downloaded|saved)\b`)},
	{re: regexp.MustCompile(`\b(?:biggest|largest|duplicate|oldest|newest|most recent|latest) (?:files?|downloads?|screenshots?|photos?|recordings?)\b[^.?!\n]{0,40}\b(?:i have|do i have|on my|here|taking up)\b`)},
	// things done to files
	{re: regexp.MustCompile(`\brename\b[^.?!\n]{0,60}\b` + askFiles + `\b`), needs: []string{"organize_files", "run_command"}, first: true},
	{re: regexp.MustCompile(`\b(?:unzip|unpack|untar)\b|\bzip (?:up )?(?:the|my|these|those|all|this|that|it)\b`), needs: []string{"organize_files", "run_command"}},
	{re: regexp.MustCompile(`\b(?:organi[sz]e|tidy(?: up)?|clean up|sort(?: out| through)?|declutter|move|copy|back up|delete|trash|throw away)\b[^.?!\n]{0,40}\b(?:my|all|these|those|old|duplicate)\b (?:[\w'-]+ ){0,3}` + askFiles + `\b`), needs: []string{"organize_files", "run_command"}, first: true},
	{re: regexp.MustCompile(`\b(?:organi[sz]e|tidy(?: up)?|clean up|sort(?: out| through)?|declutter|move|copy|back up|delete|trash)\b the (?:files|folders|photos|pictures|images|videos|songs|documents|downloads|screenshots)(?: (?:there|here|elsewhere)\b|` + askDone + `)`), needs: []string{"organize_files", "run_command"}, first: true, not: askLayout},
	{re: regexp.MustCompile(`\b(?:convert|resize|compress|shrink|crop|rotate|trim|merge|combine|join|split|transcode|cut)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}` + askMedia + `\b`), needs: []string{"convert_file"}},
	{re: regexp.MustCompile(`\b(?:turn|make|change)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}` + askMedia + `\b[^.?!\n]{0,30}\b(?:into|to|an?) (?:an? )?(?:mp3|mp4|m4a|wav|gif|png|jpe?g|webp|pdf|heic|mov)s?\b`), needs: []string{"convert_file"}},
	{re: regexp.MustCompile(`\bmake\b[^.?!\n]{0,30}\b(?:(?:my|these|all(?: of)? (?:my|the|these)) (?:[\w'-]+ ){0,2}(?:photos|pictures|images|videos)|(?:photos|pictures|images|videos) in (?:this|my|the) folder)\b[^.?!\n]{0,30}\b(?:smaller|bigger|larger|shorter)\b`), needs: []string{"convert_file"}},
	// a document made
	{re: regexp.MustCompile(`\b(?:make|create|write|export|save|turn|put|generate|build|prepare)\b[^.?!\n]{0,80}\b(?:word (?:doc|document|file)|(?:a|an|the) docx(?: file)?|(?:as|into|in) an? word\b)`), needs: []string{"write_file"}, with: `a path that ends in ".docx"`},
	{re: regexp.MustCompile(`\b(?:make|create|write|export|save|turn|put|generate|build|prepare)\b[^.?!\n]{0,80}\b(?:excel (?:file|sheet|spreadsheet|workbook)|(?:a|an|the) xlsx(?: file)?|(?:as|into|in) an? excel\b)`), needs: []string{"write_file"}, with: `a path that ends in ".xlsx"`},
	{re: regexp.MustCompile(`\b(?:make|create|write|export|save|turn|put|generate|build|prepare)\b[^.?!\n]{0,80}\b(?:powerpoint (?:file|presentation|deck)|(?:a|an|the) pptx(?: file)?|(?:as|into|in) an? powerpoint\b)`), needs: []string{"write_file"}, with: `a path that ends in ".pptx"`},
	{re: regexp.MustCompile(`\b(?:make|create|write|export|save|turn|put|generate|build|prepare)\b[^.?!\n]{0,80}\b(?:(?:as|into|in) an? pdf|an? pdf(?: file)?)\b`), needs: []string{"write_file"}, with: `a path that ends in ".pdf"`},
	// commands and code
	{re: regexp.MustCompile(`\brun (?:this|the|my|that|these|its|it)\b[^.?!\n]{0,24}\b(?:script|python|code|program)\b`), needs: []string{"run_script", "run_command"}},
	{re: regexp.MustCompile(`\brun (?:this|the|my|that|these|its|it)\b[^.?!\n]{0,24}\b(?:command|tests?|build|server|project)\b`), needs: []string{"run_command", "run_script"}},
	{re: regexp.MustCompile("(?:^|[\\s`])(?:npm (?:run|test|install|start)|pip3? install|brew (?:install|upgrade|update)|cargo (?:build|test|run)|go (?:test|build|run)|make (?:test|build|install)|git (?:status|commit|push|pull|diff|log|clone|add|init|checkout))\\b"), needs: []string{"run_command"}},
	{re: regexp.MustCompile(`\bin (?:the|my|a) terminal\b`), needs: []string{"run_command"}, place: true},
	// this computer itself
	{re: regexp.MustCompile(`\b(?:copy|put|place)\b[^.?!\n]{0,60}\b(?:to|on|onto|in|into) (?:my|the) clipboard\b`), needs: []string{"computer"}, with: `do "copy" and the words themselves as what`, place: true, know: true},
	{re: regexp.MustCompile(`\b(?:my|the) clipboard\b|\bwhat (?:did i|i(?:'ve| have)?) (?:just )?cop(?:y|ied)\b`), needs: []string{"computer"}, place: true, with: `do "paste"`},
	{re: regexp.MustCompile(`\b(?:what|the|that|this) (?:[\w'-]+ ){0,4}i(?:'ve| have)? (?:just |last )?copied(?:$|[?.!,;:]| (?:and|to|into|in|on|earlier|before|just now|a (?:moment|minute|second))\b)`), needs: []string{"computer"}, with: `do "paste"`},
	{re: regexp.MustCompile(`\bon my screen\b|\b(?:take|grab) a screenshot\b|\blook at my screen\b|\bsee my screen\b`), needs: []string{"computer"}, place: true, with: `do "screenshot"`},
	{re: regexp.MustCompile(`\b(?:open|launch|quit|switch to|bring up|start up) (?:up )?` + askProgram + `\b`), needs: []string{"computer"}, with: `do "open"`},
	{re: regexp.MustCompile(`\b(?:which|what) (?:apps?|programs?|applications?|windows)\b(?: \w+){0,2} (?:are|is|do i have) (?:\w+ )?(?:open|running)(?:$|[?.!,;:]| (?:right now|now|on|at the moment|currently)\b)`), needs: []string{"computer"}, with: `do "running"`},
	{re: regexp.MustCompile(`^(?:please |can you |could you |hey |ok(?:ay)? )*remind me (?:to|at|in|about|that)\b|\bset (?:me )?an? (?:reminder|timer|alarm)\b`), needs: []string{"computer"}, with: `do "remind"`},
	{re: regexp.MustCompile(`\b(?:how much|how full|check|what(?:'s| is|s))\b[^.?!\n]{0,40}\b(?:disk|storage|free|hard drive|drive|battery|ram|memory)\b[^.?!\n]{0,30}\b(?:do i have|left|have i got|on (?:my|this) (?:mac|computer|pc|laptop|macbook|disk|drive)|my (?:mac|computer|pc|laptop|macbook))\b`), needs: []string{"computer", "run_command"}, with: `do "info"`},
	{re: regexp.MustCompile(`\b(?:how much|enough|any) (?:[\w-]+ )?space\b[^.?!\n]{0,30}\bon (?:my|this|the) (?:mac|computer|pc|laptop|macbook|disk|drive|ssd)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`},
	{re: regexp.MustCompile(`\bhow full is (?:my|this|the) (?:[\w-]+ )?(?:disk|drive|mac|computer|storage|ssd|laptop)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`},
	{re: regexp.MustCompile(`\b(?:slowing down|slowing|using (?:so much |all )?(?:my |the )?(?:memory|cpu|ram) on|running on) (?:my|this) (?:mac|computer|pc|laptop|macbook)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`},
	{re: regexp.MustCompile(`\bdownload\b[^\n]{0,80}(?:https?://|\bfrom (?:the|this|that) (?:link|page|site|url)\b)`), needs: []string{"download_file"}, place: true},
}

var (
	// howToAsk: the person wants to know how, so words answer it.
	howToAsk = regexp.MustCompile(`^(?:hey|hi|hello|ok|okay|so|please|and|but|quick question|\W)*\b(?:how (?:do|does|can|could|would|should|to|come)\b|what(?:'s| is|s) (?:the )?(?:best|easiest|fastest|quickest|right|safest|difference|a|an)\b|what (?:does|do) (?:the )?\S+(?: \S+){0,3} (?:mean|do|stand for)\b|why\b|explain\b|teach me\b|tell me (?:about|how)\b|is (?:it|there) (?:safe|possible|ok|okay|a way|any way)\b|(?:can|could|should|do) i\b|what should (?:i|we)\b|(?:can|could) you (?:explain|tell me how|teach|show me how)\b)`)
	// makingAsk: a page, a program or a piece of writing, which comes in the reply.
	makingAsk = regexp.MustCompile(`\b(?:write|make|create|build|code|generate|design|program|draft|develop|give me|need|want)\b[^.?!\n]{0,60}\b(?:script|function|program|app|page|website|web ?site|site|game|component|class|regex|query|story|poem|lyrics|song|tutorial|guide|macro|formula|extension|plugin|bot|dashboard|shader|outline|ideas|speech|email|letter)\b`)
	// pastedAsk: what it speaks of is in the message.
	pastedAsk  = regexp.MustCompile(`\b(?:here(?:'s| is| are)|below|pasted|attached|following|as follows)\b`)
	codeFences = regexp.MustCompile("(?s)```.*?(?:```|$)")
)

// asksForTools says whether a message plainly asks for something on this computer that one of the chat's tools (has)
// could do.
func asksForTools(text string, has func(string) bool) bool { return toolAskOf(text, has, false) != nil }

// homeAsk is one of the person's own folders, as a message names it.
var homeAsk = regexp.MustCompile(`(?i)\bmy (downloads|documents|desktop)\b|\b(downloads|documents|desktop|pictures|movies|music) (?:folder|directory)\b`)

// callAskedFor is the call that does what a message asks for, as a model is told of it ("" when it asks for nothing
// of the kind, or for something in files, which are looked for first).
func callAskedFor(text string, has func(string) bool) string {
	if a := toolAskOf(text, has, true); a != nil {
		n := a.needs[slices.IndexFunc(a.needs, has)]
		switch {
		case a.with != "" && n == a.needs[0]:
			if n += " with " + a.with; a.know {
				n = "search_files for what you don't know, and then " + n
			}
		case a.first:
			n = "list_files to see what's there, and then " + n
		}
		return n
	}
	if m := homeAsk.FindStringSubmatch(text); m != nil && asksForTools(text, has) {
		f := strings.ToLower(m[1] + m[2])
		return `list_files with path "~/` + strings.ToUpper(f[:1]) + f[1:] + `"`
	}
	return ""
}

// toolAskOf is the first of toolAsks a message fits; doing: only those that do something, rather than read or write.
func toolAskOf(text string, has func(string) bool, doing bool) *toolAsk {
	s := strings.ToLower(strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`).Replace(text))
	s = strings.TrimSpace(codeFences.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > 1000 { // pasted text: what's asked stands before it or after it
		s = string(r[:500]) + "\n" + string(r[len(r)-300:])
	}
	if s == "" || howToAsk.MatchString(s) {
		return nil
	}
	making, pasted := makingAsk.MatchString(s), pastedAsk.MatchString(s)
	for i, a := range toolAsks {
		if (making || pasted) && !a.place || len(a.needs) > 0 && !slices.ContainsFunc(a.needs, has) || doing && len(a.needs) == 0 {
			continue
		}
		if a.re.MatchString(s) && (a.not == nil || !a.not.MatchString(s)) {
			return &toolAsks[i]
		}
	}
	return nil
}

// ollamaToolRoutes: whether the page offers tools for what's being typed.
func (a *App) ollamaToolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/tools/suggest", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
			Sees bool   `json:"sees"` // the model picked sees pictures
		}
		if err := readJSON(r, &req, 256<<10); err != nil {
			writeErr(w, 400, "That couldn't be read.")
			return
		}
		offer := false
		if v := a.ollamaToolsView(a.annotate(a.ollama.State().Models)); v != nil && v.Best != "" {
			names := v.Names
			if req.Sees {
				names = v.SeeNames
			}
			offer = asksForTools(req.Text, func(n string) bool { return slices.Contains(names, n) })
		}
		writeJSON(w, 200, map[string]bool{"offer": offer})
	})
}
