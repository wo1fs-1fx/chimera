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
	bare  bool           // it's about files that aren't named
	first bool           // which have to be looked at first
	know  bool           // what goes in it may have to be found first
	not   *regexp.Regexp // and it doesn't ask for that when it says this
	looks bool           // its call only looks, so a question asks for it too
	sure  *regexp.Regexp // how a request reads for a model to be told of the call, when re at its start isn't enough
}

// What the rules share: files by what people call them, and by their kinds. askAbout is what may follow a document
// that's to be made.
const (
	askFiles   = `(?:files?|folders?|documents?|photos?|pictures?|images?|screenshots?|videos?|movies|clips?|recordings?|songs?|mp3s?|mp4s?|pdfs?|scans?|receipts?|invoices?|spreadsheets?|downloads|episodes?|zips?)`
	askMedia   = `(?:files?|photos?|pictures?|images?|screenshots?|videos?|movies?|clips?|recordings?|songs?|audio|podcasts?|pdfs?|scans?|docx?|heics?|movs?|mp3s?|mp4s?|m4as?|wavs?|pngs?|jpe?gs?|gifs?|webps?)`
	askPapers  = `(?:files?|documents?|docs?|pdfs?|spreadsheets?|photos?|invoices?|receipts?|contract|lease|r[eé]sum[eé]|cv|essay|scans?|passport|certificates?|tax returns?|recipes?|manual|presentation|slides|draft|thesis|homework|notes)`
	askDocs    = `(?:pdf|docx?|xlsx?|csv|tsv|pptx?|rtf|odt|ods|odp|epub|pages|numbers|zip|heic|mov|m4a|wav|mp3|mp4|mkv|eml|ics)`
	askDone    = `(?:$|[?.!,;:]| (?:i|we|and|that|which|in|on|from|by|into|to|with|for|so|please)\b)`
	askEnds    = `(?:$|[?.!,;:)]| (?:i|we|you|and|or|but|that|which|who|whose|in|on|at|of|off|from|by|into|onto|to|as|with|for|so|please|now|then|there|here|again|too|also|is|are|has|have|was|were|it|they|older|newer|bigger|larger|smaller|shorter|longer|wide|high|tall|under|over|using|called|named|like|than|before|after|together|today|\d)\b)`
	askNamed   = `[\w-][\w.-]*\.(?:` + askDocs + `|txt|md|log|png|jpe?g|gif|webp|tiff?|bmp|svg|json|html?|css|js|ts|py|sh|go|c|cpp|h|java|rb|rs|ya?ml|toml|ini|xml|blend|glb|obj|fbx|stl|psd|dmg|tar|gz|rar|7z|bak|tmp|old)`
	askAbout   = `(?: (?:about|containing|listing|showing|comparing|explaining|describing|covering|introducing|titled)\b|` + askEnds + `)`
	askToPaper = `(?:[\w'-]+ ){0,2}?(?:` + askPapers + `|letters?|reports?) (?:to|into) (?:an? )?\.?(?:pdfs?|word|docx?)` + askEnds
	askFormat  = `(?:mp3|mp4|m4a|wav|gif|png|jpe?g|webp|pdf|heic|mov)s?`
	askWhen    = `(?:at (?:\d|noon|midnight)|in (?:\d+|an?|half an?|one|two|three|five|ten|fifteen|twenty|thirty) (?:more )?(?:min|mins|minutes?|hours?|days?|weeks?|secs?|seconds?)|tomorrow|tonight|today|later|(?:mon|tues|wednes|thurs|fri|satur|sun)days?|next (?:week|month)|every (?:day|morning|evening|night|week|month|hour)|\d{1,2}(?::\d\d)? ?(?:am|pm|o'clock)|\d{1,2}:\d\d|this (?:morning|afternoon|evening))`
	askProgram = `(?:finder|safari|chrome|firefox|spotify|apple music|the music app|notes app|the mail app|messages app|calendar app|the calculator|calculator app|the terminal|system settings|photoshop|blender|microsoft word|excel|powerpoint|preview|vs ?code|xcode|slack|discord|zoom|steam|photo booth)`
)

var (
	// askElse: it's what's in the chat, on a page or on something else than this computer that's changed, not files
	// here. askMoved is that for what's moved about, and askAway only what isn't on this computer.
	askAway  = regexp.MustCompile(askAwayRe)
	askCode  = regexp.MustCompile(askCodeRe)
	askElse  = regexp.MustCompile(askElseRe)
	askMoved = regexp.MustCompile(`\b(?:left|right|top|bottom|middle|cent(?:er|re)|side|corner|above|below|under|next to|columns?|rows?|list|pages)\b|` + askElseRe)
	// askWhy is what it's for ("so I can email them", "for Instagram"), or what a document is about: the phone and the
	// mail in there aren't where the files are. Of files that are to go they may well be (askGone).
	askWhy = regexp.MustCompile(`(?:,? so(?: that)? (?:i|we|you|they|it)|\bbefore (?:i|we|you|they|it)|\bto (?:e-?mail|send|share|post|upload|attach)|\bfor (?:use|using|posting|sharing|sending|uploading)|\b(?:pdf|docx|xlsx|pptx|(?:word|excel|powerpoint) \w+) (?:about|containing|listing|showing|comparing|explaining|describing|covering|introducing|titled))\b[^.?!\n]*` +
		`|\bfor (?:(?:my|the|our|your|an?|this|his|her|their) )?(?:[\w'-]+ )?` + askAwayRe)
	askGone = regexp.MustCompile(`\b(?:delete|trash|remove|erase|throw|get rid|free up|clean up|make (?:room|space))\b`)
	// askListed: they're in the message, unless it's only their names (askByName) and not to have those put in order.
	askListed = regexp.MustCompile(`:\s*(?:\S|$)`)
	askByName = regexp.MustCompile(`^:\s*(?:[-*•]\s+|\d{1,2}[.)]\s+)?["'` + "`" + `]?` + askNamed + `["'` + "`" + `]?\s*(?:$|[,;\n]|(?:and|to|into|as)\b)`)
	askOrder  = regexp.MustCompile(`\b(?:sort|order|organi[sz]e|arrange|group|rank|compare)\b`)
	// askHere: it speaks of files on this computer. A picture or a song may be anywhere.
	askHere = regexp.MustCompile(`\b(?:files?|folders?|director(?:y|ies)|downloads|desktop|screenshots?|spreadsheets?|pdfs?|zips?|mp[34]s?|duplicates?|disk|drive|computer|mac|macbook|pc|laptop)\b|~/|/users/|\b(?:my|this|these|those) (?:[\w'-]+ ){0,3}?(?:photos?|pictures?|images?|videos?|clips?|recordings?|documents?|scans?|invoices?|receipts?)\b`)
	// askNo stands right before what isn't to be done.
	askNo = regexp.MustCompile(`\b(?:don'?t|do not|never|no need to|not to|without)\s+(?:[\w']+\s+){0,3}$`)
)

const (
	askElseRe = `\b(?:the|this|that|a|an|each|every|next|web|home|landing) ?page\b|\b(?:section|slides?|header|footer|layout|gallery|background|button|text|paragraph|chapter|story|poem|essay|game|app|playlist|site|website)\b|` + askCodeRe + `|` + askAwayRe
	askCodeRe = `\b(?:code|function|script|loop|query|macro|api|css|html|javascript|typescript|python|pandas|java|rust|golang|php|ruby|perl|sql|regex|bash|zsh|powershell|awk|ffmpeg|imagemagick|latex)\b`
	askAwayRe = `\b(?:phones?|iphone|ipad|android|tablet|tv|television|playstation|xbox|server|vps|google|gmail|dropbox|onedrive|github|instagram|facebook|whatsapp|youtube|inbox|e-?mails?)\b`
)

var toolAsks = []toolAsk{
	// a place on this computer
	{re: regexp.MustCompile(`(?:^|[\s"'(` + "`" + `])(?:~/[\w.]|/users/|/home/\w|/volumes/|[a-z]:\\)`), place: true},
	{re: regexp.MustCompile(`\bmy (?:downloads|documents)\b(?: folder)?`), place: true},
	{re: regexp.MustCompile(`\bmy desktop\b(?: folder)?(?:$|[?.!,;:]| (?:and|that|which|by|into?|to|with|has|is|are|from|so|for|please|right|called|named|looks?|folder)\b)`), place: true},
	{re: regexp.MustCompile(`\b(?:downloads?|documents|desktop|pictures|movies|music|photos|home|icloud(?: drive)?) (?:folder|directory)\b`), place: true, not: regexp.MustCompile(`\b(?:folder|directory) of an?\b`)},
	{re: regexp.MustCompile(`\b(?:in|from|into|to|of|through|inside) (?:my )?(?:downloads|documents|icloud drive)\b`), place: true},
	{re: regexp.MustCompile(`\bmy (?:[\w'-]+ ){1,3}(?:folder|directory)(?: (?:is|has)\b|` + askDone + `)`), place: true},
	{re: regexp.MustCompile(`\b(?:files|photos|pictures|images|videos|documents|pdfs|songs|everything|anything)\b[^.?!\n]{0,30}\bin (?:(?:this|that|my) (?:folder|directory)\b|the (?:folder|directory)` + askDone + `)`)},
	{re: regexp.MustCompile(`\bwhich (?:folder|directory) (?:has|have|holds|is|takes|uses)\b`)},
	{re: regexp.MustCompile(`\b(?:open|read|list|show|look|find|search|sort|organi[sz]e|tidy|clean|rename|move|copy|delete|zip|count|go through|check|what(?:'s| is| are|s)|which|how many|biggest|largest)\b[^.?!\n]{0,60}\b(?:this|that|the|my|each|every) (?:folder|directory)\b(?: (?:$|[^s]))?`)},
	// a file by its name: one a chat has no other way to is enough, a text or a picture has to have something done to it
	{re: regexp.MustCompile(`(?:^|[\s"'(` + "`" + `])[\w-][\w.-]*\.` + askDocs + `\b`)},
	{re: regexp.MustCompile(`\b(?:read|open|summari[sz]e|look|check|what(?:'s| is| are| does|s)|find|fix|edit|change|update|add|remove|tick|sort|translate|compare|merge|count|save|write|put|proofread|go through)\b[^?!\n]{0,80}\b[\w-]+\.(?:txt|md|log)\b`)},
	{re: regexp.MustCompile(`\b(?:open|look at|what(?:'s| is|s) in)\b[^?!\n]{0,60}\b[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp)\b`)},
	{re: regexp.MustCompile(`\b(?:resize|crop|convert|compress|rotate|shrink|trim)\b[^?!\n]{0,60}\b[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp|heic|mov|mp4|mkv|mp3|m4a|wav)\b`), needs: []string{"convert_file"},
		sure: regexp.MustCompile(`^(?:(?:resize|crop|compress|rotate|shrink|trim) (?:[\w%'-]+ ){0,7}?[\w-][\w.-]*\.(?:png|jpe?g|gif|webp|tiff?|bmp|heic|mov|mp4|mkv|mp3|m4a|wav)\b|convert (?:[\w%'-]+ ){0,3}?[\w-][\w.-]*\.\w+ (?:to|into|as) (?:an? )?\.?` + askFormat + `\b)`)},
	{re: regexp.MustCompile(`\bmake (?:the |my )?[\w-]+\.(?:png|jpe?g|gif|webp|tiff?|bmp|heic|mov|mp4|mkv|mp3|m4a|wav)\b[^?!\n]{0,40}\b(?:smaller|bigger|larger|shorter|wide|high|tall|pixels|px)\b`), needs: []string{"convert_file"}},
	{re: regexp.MustCompile(`\b(?:rename|move|delete|trash|remove|copy|duplicate) (?:the file |the |my |this file )?` + askNamed + askEnds), needs: []string{"organize_files", "run_command"},
		not: regexp.MustCompile(`\b(?:node|next|vue|nuxt|three|react|express|d3|chart|p5|ember|backbone|moment|matter|require|socket)\.(?:js|io)\b|\b(?:from|to|in|on|off) (?:the |my |this |a |our )?(?:[\w-]+ )?(?:list|page|site|website|repo|repository|git|bookmarks|playlist|text|table|path)\b|` + askAwayRe)},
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
	{re: regexp.MustCompile(`\brename\b[^.?!\n]{0,60}\b` + askFiles + askEnds), needs: []string{"organize_files", "run_command"}, bare: true, first: true, not: askMoved, sure: askSorted},
	{re: regexp.MustCompile(`\b(?:unzip|untar|unpack) (?:(?:it|them|this|that|these|those)` + askEnds + `|(?:[\w'-]+ ){0,3}?(?:archives?|zips?|files?|folders?|downloads?|backups?|[\w-]+\.(?:zip|tar|gz|tgz|rar|7z))\b)|\bzip (?:up )?(?:the|my|these|those|all|this|that) (?:[\w'-]+ ){0,3}?(?:` + askFiles + `|projects?|things|stuff)\b|\bzip (?:up (?:it|this|that|them|everything)|(?:it|this|that|them|everything) (?:all )?up)\b`), needs: []string{"organize_files", "run_command"}},
	{re: regexp.MustCompile(`\b(?:organi[sz]e|tidy(?: up)?|clean up|sort(?: out| through)?|declutter|move|copy|back up|delete|trash|throw away)\b[^.?!\n]{0,40}\b(?:my|all|these|those|old|duplicate)\b (?:[\w'-]+ ){0,3}` + askFiles + askEnds), needs: []string{"organize_files", "run_command"}, bare: true, first: true, not: askMoved, sure: askSorted},
	{re: regexp.MustCompile(`\b(?:organi[sz]e|tidy(?: up)?|clean up|sort(?: out| through)?|declutter|move|copy|back up|delete|trash)\b the (?:files|folders|photos|pictures|images|videos|documents|downloads|screenshots)(?: (?:there|here|elsewhere)\b|` + askDone + `)`), needs: []string{"organize_files", "run_command"}, bare: true, first: true, not: askMoved, sure: askSorted},
	{re: regexp.MustCompile(`\b(?:resize|compress|shrink|crop|rotate)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}?` + askMedia + askEnds), needs: []string{"convert_file"}, bare: true, not: askElse},
	{re: regexp.MustCompile(`\b(?:convert|transcode)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}?` + askMedia + `\b[^.?!\n]{0,30}\b(?:to|into|as) (?:an? )?\.?` + askFormat + `\b`), needs: []string{"convert_file"}, bare: true, not: askCode},
	{re: regexp.MustCompile(`\b(?:trim|merge|combine|join|split|cut)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}?(?:files?|photos?|pictures?|images?|screenshots?|videos?|clips?|recordings?|audio|podcasts?|pdfs?|scans?|movs?|mp[34]s?|m4as?|wavs?)` + askEnds), needs: []string{"convert_file"}, bare: true, not: askElse},
	{re: regexp.MustCompile(`\b(?:turn|make|change)\b[^.?!\n]{0,50}\b(?:my|all|these|those|this|that|the|two|both|every|each) (?:[\w'-]+ ){0,3}` + askMedia + `\b[^.?!\n]{0,30}\b(?:into|to|an?) (?:an? )?(?:mp3|mp4|m4a|wav|gif|png|jpe?g|webp|pdf|heic|mov)s?\b`), needs: []string{"convert_file"}, bare: true, not: askCode},
	{re: regexp.MustCompile(`\bmake\b[^.?!\n]{0,30}\b(?:(?:my|these|all(?: of)? (?:my|the|these)) (?:[\w'-]+ ){0,2}(?:photos|pictures|images|videos)|(?:photos|pictures|images|videos) in (?:this|my|the) folder)\b[^.?!\n]{0,30}\b(?:smaller|bigger|larger|shorter)\b`), needs: []string{"convert_file"}, bare: true, not: askElse},
	{re: regexp.MustCompile(`\b(?:make|create|build|generate) (?:me )?(?:an?|one) (?:[\w-]+ )?pdf(?: file)? (?:out of|from) (?:all (?:of )?)?(?:my|these|those|the|this|that|two|both) (?:[\w'-]+ ){0,3}?(?:photos?|pictures?|images?|screenshots?|scans?)` + askEnds), needs: []string{"convert_file"}, bare: true, not: askElse},
	{re: regexp.MustCompile(`\bconvert (?:my|the|this|that|these|those) ` + askToPaper), needs: []string{"convert_file"}, first: true, not: askOfPapers, sure: regexp.MustCompile(`^convert (?:my|these|those) ` + askToPaper)},
	// a document made
	{re: regexp.MustCompile(askMaking + `(?:word (?:doc|document|file)|(?:a|an|the) docx(?: file)?|(?:as|into|in) an? word)` + askAbout), needs: []string{"write_file"}, with: `a path that ends in ".docx"`, not: askOfPapers, sure: askPaper(`(?:word (?:doc|document|file)|docx(?: file)?)`, `word`)},
	{re: regexp.MustCompile(askMaking + `(?:excel (?:file|sheet|spreadsheet|workbook)|(?:a|an|the) xlsx(?: file)?|(?:as|into|in) an? excel)` + askAbout), needs: []string{"write_file"}, with: `a path that ends in ".xlsx"`, not: askOfPapers, sure: askPaper(`(?:excel (?:file|sheet|spreadsheet|workbook)|xlsx(?: file)?)`, `excel`)},
	{re: regexp.MustCompile(askMaking + `(?:powerpoint (?:file|presentation|deck)|(?:a|an|the) pptx(?: file)?|(?:as|into|in) an? powerpoint)` + askAbout), needs: []string{"write_file"}, with: `a path that ends in ".pptx"`, not: askOfPapers, sure: askPaper(`(?:powerpoint (?:file|presentation|deck)|pptx(?: file)?)`, `powerpoint`)},
	{re: regexp.MustCompile(askMaking + `(?:(?:as|into|in) an? pdf|an? (?:[\w-]+ )?pdf(?: file)?)` + askAbout), needs: []string{"write_file"}, with: `a path that ends in ".pdf"`, not: askOfPapers, sure: askPaper(`pdf(?: file| document)?`, `pdf`)},
	// commands and code
	{re: regexp.MustCompile(`\brun (?:this|the|my|that|these|its|it)\b[^.?!\n]{0,24}\b(?:script|python|code|program)` + askEnds), needs: []string{"run_script", "run_command"}, not: regexp.MustCompile(`\bin your (?:head|mind)\b`)},
	{re: regexp.MustCompile(`\brun (?:this|the|my|that|these|its|it)\b[^.?!\n]{0,24}\b(?:command|tests?|build|server|project)` + askEnds), needs: []string{"run_command", "run_script"}, not: regexp.MustCompile(`\b(?:by|past|through) (?:me|us|you|him|her|them)\b|\bin your (?:head|mind)\b`)},
	{re: regexp.MustCompile("(?:^|[\\s`])(?:npm (?:run|test|install|start)|pip3? install|brew (?:install|upgrade|update)|cargo (?:build|test|run)|git (?:status|commit|push|pull|diff|log|clone|add|init|checkout)|(?:go (?:test|build|run)|make (?:test|build|install))(?:$|[?.!,;:`]| (?:please|and|then|in|on|for|now|again|with|from|\\.|-|/)))"), needs: []string{"run_command"}, not: regexp.MustCompile(`^(?:is|are|does|do (?:i|we|you|they)|did|has|have|was|were|what)\b`),
		sure: regexp.MustCompile(`^(?:(?:run|do|try|execute|type|call) (?:a |an |the )?)?(?:(?:npm (?:run|test|install|start)|pip3? install|brew (?:install|upgrade|update)|cargo (?:build|test|run)|git (?:status|commit|push|pull|diff|log|clone|add|init|checkout))(?: [\w.@:/+=-]+){0,3}?|go (?:test|build|run)|make (?:test|build|install))(?:$|[.!,;:]| (?:please|and|then|in|on|for|now|again|with|from|\.|-|/))`)},
	{re: regexp.MustCompile(`\bin (?:the|my|a) terminal\b`), needs: []string{"run_command"}, place: true, sure: regexp.MustCompile(`^(?:run|execute|type|do|check|list|show|use|try|start|install|kill|print|look)\b[^.?!\n]{0,60}\bin (?:the|my|a) terminal\b`)},
	// this computer itself
	{re: regexp.MustCompile(`\b(?:copy|put|place)\b[^.?!\n]{0,60}\b(?:to|on|onto|in|into) (?:my|the) clipboard\b`), needs: []string{"computer"}, with: `do "copy" and the words themselves as what`, place: true, know: true, not: regexp.MustCompile(`\b(?:button|app|pages?|site|website|function|script|component|javascript|clicked|pressed)\b`)},
	{re: regexp.MustCompile(`\bmy clipboard\b|\b(?:on|in|from) the clipboard\b|\bwhat (?:did i|i(?:'ve| have)?) (?:just )?cop(?:y|ied)` + askEnds), needs: []string{"computer"}, place: true, with: `do "paste"`, looks: true},
	{re: regexp.MustCompile(`\b(?:what|the|that|this) (?:[\w'-]+ ){0,4}i(?:'ve| have)? just copied(?:$|[?.!,;:]| (?:and|to|into|in|on|earlier|before|just now|a (?:moment|minute|second))\b)|\bthe last (?:[\w'-]+ ){0,3}i copied\b`), needs: []string{"computer"}, with: `do "paste"`, looks: true},
	{re: regexp.MustCompile(`\b(?:what(?:'s| is|s| does)?|see|read|look|check|error|message|shown|showing)\b[^.?!\n]{0,40}\bon my screen\b|\b(?:take|grab) a screenshot(?:$|[?.!,;:]| (?:and|of (?:my|this|the)|now|please|then|so|for me)\b)|\b(?:look at|see|read|check|describe) my screen\b`), needs: []string{"computer"}, place: true, with: `do "screenshot"`, looks: true},
	{re: regexp.MustCompile(`\b(?:open|launch|quit|switch to|bring up|start up) (?:up )?` + askProgram + `(?:$|[?.!,;:]| (?:and|then|for|on|to|with|please|now|app|again|so|in|at)\b)`), needs: []string{"computer"}, with: `do "open"`, not: askAway},
	{re: regexp.MustCompile(`\b(?:which|what) (?:apps?|programs?|applications?|windows)\b(?: \w+){0,2} (?:are|is|do i have) (?:\w+ )?(?:open|running)(?:$|[?.!,;:]| (?:right now|now|on|at the moment|currently)\b)`), needs: []string{"computer"}, with: `do "running"`, looks: true, not: askAway},
	{re: regexp.MustCompile(`^(?:please |can you |could you |hey |ok(?:ay)? )*remind me (?:to\b|(?:at|in|about|that|on|tomorrow|tonight|every)\b[^.?!\n]*\b` + askWhen + `\b|` + askWhen + `\b)|\bset (?:me )?an? (?:reminder|timer|alarm)\b`), needs: []string{"computer"}, with: `do "remind"`, not: askCode},
	{re: regexp.MustCompile(`\b(?:how much|how full|check|what(?:'s| is|s))\b[^.?!\n]{0,40}\b(?:disk|storage|free (?:space|room|memory|ram)|hard drive|drive|battery|ram|memory)\b[^.?!\n]{0,30}\b(?:do i have|left|have i got|on (?:my|this) (?:mac|computer|pc|laptop|macbook|disk|drive)|my (?:mac|computer|pc|laptop|macbook))\b`), needs: []string{"computer", "run_command"}, with: `do "info"`, looks: true, not: regexp.MustCompile(`\b(?:on|with|for|from) an? \w|\bneed\b|` + askAwayRe)},
	{re: regexp.MustCompile(`\b(?:how much|enough|any) (?:[\w-]+ )?space\b[^.?!\n]{0,30}\bon (?:my|this|the) (?:mac|computer|pc|laptop|macbook|disk|drive|ssd)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`, looks: true},
	{re: regexp.MustCompile(`\bhow full is (?:my|this|the) (?:[\w-]+ )?(?:disk|drive|mac|computer|storage|ssd|laptop)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`, looks: true, not: askAway},
	{re: regexp.MustCompile(`\b(?:slowing down|slowing|using (?:so much |all )?(?:my |the )?(?:memory|cpu|ram) on|running on) (?:my|this) (?:mac|computer|pc|laptop|macbook)\b`), needs: []string{"computer", "run_command"}, with: `do "info"`, looks: true},
	{re: regexp.MustCompile(`\bdownload\b[^\n]{0,80}(?:https?://|\bfrom (?:the|this|that) (?:link|page|site|url)\b)`), needs: []string{"download_file"}, place: true},
}

// askSorted is a request to move, rename or throw away files that aren't named.
var askSorted = regexp.MustCompile(`^(?:rename|organi[sz]e|tidy(?: up)?|clean up|sort(?: out| through)?|declutter|move|copy|back up|delete|trash|throw away) (?:(?:all|both|each|every) (?:of )?)?(?:the|my|these|those|this|that|all|both|every|each|old|duplicate) (?:[\w'-]+ ){0,3}?` + askFiles + askEnds)

// askMaking begins a request for a document; askOfPapers is one that speaks of such documents, or wants a program for
// them. askPaper is a request for one beyond doubt: "make me a (new) PDF …", "save this as a PDF".
const askMaking = `\b(?:make|create|write|export|save|turn|put|generate|build|prepare)\b[^.?!\n]{0,80}\b`

var askOfPapers = regexp.MustCompile(`\b(?:viewer|reader|parser|editor|converter|better|worse|difference|than|versus|vs|why|explain|compare)\b|` + askCodeRe + `|` + askAwayRe)

func askPaper(kind, as string) *regexp.Regexp {
	return regexp.MustCompile(`^(?:(?:make|create|write|generate|build|prepare|give)(?: me| us)? (?:an?|the|one|another) (?:(?:new|nice|short|long|simple|small|little|single|blank|empty|clean|proper|printable|one-page) ){0,2}` + kind + askAbout +
		`|(?:save|export|turn|put|make|convert|write|print|give|get)(?: me| us)? (?:it|this|that|them|these|those|the|my|your|everything)\b(?: [\w'-]+){0,8}? (?:as|into|in|to) an? (?:` + kind + `|` + as + `)` + askEnds + `)`)
}

var (
	// howToAsk: the person wants to know how, so words answer it.
	howToAsk = regexp.MustCompile(`^(?:hey|hi|hello|ok|okay|so|please|and|but|quick question|\W)*\b(?:how (?:do|does|can|could|would|should|to|come)\b|what(?:'s| is|s) (?:the )?(?:best|easiest|fastest|quickest|right|safest|difference|a|an)\b|what (?:does|do) (?:the )?\S+(?: \S+){0,3} (?:mean|do|stand for|show|return|print)\b|what (?:happens|would happen)\b|why\b|explain\b|teach me\b|tell me (?:about|how)\b|is (?:it|there) (?:safe|possible|ok|okay|allowed|normal|a way|any way|a good idea|a bad idea)\b|if i\b|did you\b|are you allowed\b|(?:can|could|should|do) i\b|what should (?:i|we)\b|(?:can|could) you (?:explain|tell me how|teach|show me how)\b)`)
	// makingAsk: a page, a program or a piece of writing, which comes in the reply.
	makingAsk = regexp.MustCompile(`\b(?:write|make|create|build|code|generate|design|program|draft|develop|give me|need|want)\b[^.?!\n]{0,60}\b(?:script|function|program|app|page|website|web ?site|site|game|component|class|regex|query|story|poem|lyrics|song|tutorial|guide|macro|formula|extension|plugin|bot|dashboard|shader|outline|ideas|speech|email|letter)\b`)
	// pastedAsk: what it speaks of is in the message.
	pastedAsk  = regexp.MustCompile(`\b(?:here(?:'s| is| are)|below|pasted|attached|following|as follows)\b`)
	codeFences = regexp.MustCompile("(?s)```.*?(?:```|$)")
)

// whereTheyAre is a message with nothing in what it's for (askWhy) that would have the files be somewhere else.
func whereTheyAre(s string) string {
	if askGone.MatchString(s) {
		return s
	}
	return askWhy.ReplaceAllStringFunc(s, func(why string) string { return askAway.ReplaceAllString(why, "there") })
}

// holdsThem says whether the files a message speaks of are in it.
func holdsThem(s string) bool {
	at := askListed.FindStringIndex(s)
	return at != nil && (!askByName.MatchString(s[at[0]:]) || askOrder.MatchString(s))
}

// asksForTools says whether a message plainly asks for something on this computer that one of the chat's tools (has)
// could do.
func asksForTools(text string, has func(string) bool) bool {
	s := whereTheyAre(notInChat(notQuoted(askText(text))))
	if s == "" || howToAsk.MatchString(s) {
		return false
	}
	inReply := makingAsk.MatchString(s) || pastedAsk.MatchString(s)
	return whatsAskedFor(text, has).call != "" || slices.ContainsFunc(toolAsks, func(a toolAsk) bool {
		if inReply && !a.place || a.bare && (!askHere.MatchString(s) || holdsThem(s)) || a.not != nil && a.not.MatchString(s) || len(a.needs) > 0 && !slices.ContainsFunc(a.needs, has) {
			return false
		}
		at := a.re.FindStringIndex(s)
		return at != nil && (len(a.needs) == 0 || !askNo.MatchString(s[:at[0]]))
	})
}

// plainAsk is the call that does what a message asks for.
type plainAsk struct {
	call   string // as a model is told of it; "": it asks for nothing of the kind, or not beyond doubt
	looks  bool   // it only looks
	throws bool   // files are to go
}

var (
	// homeAsk is one of the person's own folders, as a message names it.
	homeAsk = regexp.MustCompile(`(?:\bmy (downloads|documents|desktop)|\b(downloads|documents|desktop|pictures|movies|music) (?:folder|directory))(?:$|[?.!,;:)]| (?:folder|directory|and|that|which|right|now|is|are|has|by|from|into|to|with|for|about|so|then|there|please|i)\b)`)
	// askWonders begins a sentence that wants to know something, or has it looked at. atHome is one that a look through
	// a folder answers, and goHome a request that begins with one.
	askWonders = regexp.MustCompile(`^(?:(?:tell|show) me |check |see |find out |look up )?(?:what|whats|which|how much|how many|how full|how big|is there|are there|do i have|where|who|read|paste|use|look|see|check|take|grab|get|show|describe|translate|fix|clean|explain|summari[sz]e|open|put|save|add|list|count)\b`)
	atHome     = regexp.MustCompile(`^(?:(?:tell|show) me |check |see |find out )?(?:what(?:'s| is| are|s| do i have)|which|how many|how much|how big|is there|are there|do i have|where(?:'s| is| are|s))\b`)
	goHome     = regexp.MustCompile(`^(?:list|show|find|locate|look|check|search|go|count|read|open|see|get|tidy|clean|sort|organi[sz]e|declutter|delete|trash|throw|move|copy|rename|zip|back|summari[sz]e)\b`)
	// askIf: it only thinks about it.
	askIf = regexp.MustCompile(`\b(?:if|should|would|could|might|can i|may i|happens?|safe|idea|normal(?:ly)?|usual(?:ly)?|supposed|default|why)\b`)
	// askLater: not now.
	askLater  = regexp.MustCompile(`\b(?:tomorrow|later|one day|some ?day|eventually|next (?:week|month|year|time)|every (?:day|night|morning|evening|week|month|hour)|daily|nightly|weekly|automatically)\b`)
	askThrows = regexp.MustCompile(`^(?:delete|trash|remove|throw)\b`)
)

// whatsAskedFor is the call that does what a message asks for beyond doubt (ollama_asked.go).
func whatsAskedFor(text string, has func(string) bool) plainAsk {
	s := whereTheyAre(notInChat(askText(text)))
	if s == "" || howToAsk.MatchString(s) {
		return plainAsk{}
	}
	todo, wants := plainAsks(s)
	wants = slices.DeleteFunc(wants, func(w string) bool {
		return !askWonders.MatchString(w) || askHeld.MatchString(w) || askIf.MatchString(w)
	})
	home := func(r string) string { // the folder it speaks of
		m := homeAsk.FindStringSubmatch(r)
		if m == nil || askAway.MatchString(s) {
			return ""
		}
		f := m[1] + m[2]
		return ` with path "~/` + strings.ToUpper(f[:1]) + f[1:] + `"`
	}
	// Files that aren't named may not be files here: they come in the reply, or they're in the message.
	bare := askHere.MatchString(s) && !holdsThem(s) && !askLater.MatchString(s) && !makingAsk.MatchString(s) && !pastedAsk.MatchString(s) && !strings.Contains(text, "```")
	for _, a := range toolAsks {
		if len(a.needs) == 0 || a.bare && !bare || a.not != nil && a.not.MatchString(s) || !slices.ContainsFunc(a.needs, has) {
			continue
		}
		from := todo
		if a.looks {
			from = wants
		}
		for _, r := range from {
			if at := a.re.FindStringIndex(r); a.sure != nil && !a.sure.MatchString(r) || a.sure == nil && (at == nil || !a.looks && at[0] > 0) {
				continue
			}
			n := a.needs[slices.IndexFunc(a.needs, has)]
			switch {
			case a.with != "" && n == a.needs[0]:
				if n += " with " + a.with; a.know {
					n = "search_files for what you don't know, and then " + n
				}
			case a.first:
				n = "list_files" + home(r) + " to see what's there, and then " + n
			}
			return plainAsk{call: n, looks: a.looks, throws: askThrows.MatchString(r)}
		}
	}
	if !has("list_files") { // a chat with nothing but an open program's tools (programs_chat.go)
		return plainAsk{}
	}
	for _, r := range todo {
		if p := home(r); p != "" && goHome.MatchString(r) {
			return plainAsk{call: "list_files" + p, looks: true}
		}
	}
	for _, w := range wants {
		if p := home(w); p != "" && atHome.MatchString(w) {
			return plainAsk{call: "list_files" + p, looks: true}
		}
	}
	return plainAsk{}
}

// callAskedFor is that call as a model is told of it.
func callAskedFor(text string, has func(string) bool) string { return whatsAskedFor(text, has).call }

// ollamaToolRoutes: whether the page offers tools for what's being typed.
func (a *App) ollamaToolRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/tools/suggest", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text  string `json:"text"`
			Sees  bool   `json:"sees"`  // the model picked sees pictures
			Named bool   `json:"named"` // it's one the person picked, not Best available
		}
		if err := readJSON(r, &req, 256<<10); err != nil {
			writeErr(w, 400, "That couldn't be read.")
			return
		}
		var out struct {
			Offer bool   `json:"offer"`
			For   string `json:"for,omitempty"` // which of its tools, when it isn't for something on this computer (asksToReach)
			// Program: an open program the message wants something made in, by its id (programs.go), whether or not a chat can.
			Program string `json:"program,omitempty"`
		}
		if ask := readHeadAsk(req.Text); ask.program != "" && !ask.words { // (a question about Blender, or a script for it, is answered in words)
			if i := slices.IndexFunc(ownPrograms, func(p outsideProgram) bool { return p.Name == ask.program }); i >= 0 {
				out.Program = ownPrograms[i].ID
			}
		}
		if v := a.ollamaToolsView(a.annotate(a.ollama.Offered())); v != nil && v.Best != "" {
			names := v.Names
			if req.Sees {
				names = v.SeeNames
			}
			has := func(n string) bool { return slices.Contains(names, n) }
			if out.Offer = asksForTools(req.Text, has); !out.Offer {
				out.For = asksToReach(req.Text, req.Named, has)
				out.Offer = out.For != ""
			}
		}
		writeJSON(w, 200, out)
	})
}
