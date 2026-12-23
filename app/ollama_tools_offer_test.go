package main

import (
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Messages that need this computer, and messages that don't, in three rounds: the first was at hand while the rules
// were written, the other two were written before the rules had been tried on them, and what those got wrong was then
// put right (ollama_tools_offer.go says how that went).
var (
	needsTools = []string{
		"what's the biggest file in my downloads?",
		"Can you look in ~/Documents/taxes and tell me which receipts are missing?",
		"rename all the photos in this folder by the date they were taken",
		"convert these HEIC photos to jpg",
		"find my lease and tell me when it ends",
		"summarize budget.xlsx for me",
		"read notes.txt and make a to-do list out of it",
		"what's on my desktop right now",
		"tidy up my desktop",
		"open spotify",
		"what did I just copy?",
		"take a screenshot and tell me what's wrong with it",
		"how much disk space do I have left?",
		"run the tests in my project and tell me what fails",
		"git status please",
		"unzip archive.zip into my documents folder",
		"make me a word document with this week's meal plan",
		"save this as a PDF",
		"where did I put my resume",
		"search my notes for the wifi password",
		"add up the numbers in expenses.csv",
		"delete all the old screenshots on my desktop",
		"remind me to call the dentist at 3pm",
		"download the video from https://example.com/v/123",
		"which folder has the most files in it",
		"resize logo.png to 512 pixels wide",
		"merge these two PDFs into one",
		"move the invoices from my downloads to Documents/2026",
		"run this python script and tell me what it prints",
		"what's slowing down my mac",
	}
	needsNoTools = []string{
		"hi",
		"what's the capital of Australia?",
		"write a poem about my desktop computer",
		"how do I rename multiple files at once on a mac?",
		"make a platformer game where a fox collects gems",
		"convert 5 miles to kilometres",
		"explain what git rebase does",
		"build me a landing page for a bakery with a hero picture",
		"write a python script that renames files by date",
		"is it safe to delete system32?",
		"translate this to French: where is the library?",
		"what are some good movies like Arrival?",
		"make a folder structure for a React project",
		"what's the best way to back up my photos?",
		"sort these names alphabetically: Zoe, Adam, Mia",
		"give me a recipe for lentil soup",
		"write an email to my landlord about the broken window",
		"can you shorten this paragraph?",
		"what does chmod 755 mean",
		"my desktop PC has 16 GB of RAM, is that enough for Blender?",
		"make the title bigger and the background dark",
		"plan a 3 day trip to Lisbon",
		"fix the bug in this function: function add(a,b){return a-b}",
		"how much memory does a 7B model need?",
		"write a story where a boy finds an old file in his desk",
		"which laptop should I buy for university?",
		"create a kanban board app with drag and drop",
		"turn this into a haiku",
		"who won the world cup in 2018",
		"what's the weather in Omaha tomorrow",
	}
	needsToolsToo = []string{
		"can u check my downloads folder for duplicates",
		"list everything in /Users/alex/projects/shop",
		"what does invoice-0142.pdf say the total is?",
		"compress all my videos from the trip so they're under 100 mb",
		"I can't find my passport scan, where is it?",
		"copy my shopping list to the clipboard",
		"open the calculator",
		"are there any photos of the dog in my pictures folder?",
		"count how many words are in thesis.docx",
		"turn my notes folder into one long document",
		"what files do I have on this computer from last week?",
		"make a spreadsheet file, an xlsx, of these numbers: 3, 5, 9",
		"compare contract_v1.docx and contract_v2.docx",
		"npm install fails, can you run it and look?",
		"look at my screen and tell me what this error means",
		"sort my downloads by type into folders",
		"how full is my hard drive?",
		"trim the first ten seconds off this video",
		"go through my documents and find anything about insurance",
		"set a timer for 20 minutes",
		"extract the text from scan003.pdf",
		"clean up the files I don't need any more",
		"what was the last file I downloaded?",
		"fix the typos in readme.md",
		"zip up the project folder and put it on my desktop",
	}
	needsNoToolsToo = []string{
		"thanks, that's great!",
		"what should I put in my documents for a visa application?",
		"make it look more like the picture I sent",
		"design a file upload page with a progress bar",
		"how can I convert a pdf to word for free",
		"make a memory card game with 12 pictures",
		"what is a zip file?",
		"I want to organize my life better, any tips?",
		"write a regex that matches file names ending in .pdf",
		"create a dashboard that shows disk usage as a donut chart",
		"tell me about the history of photography",
		"move the button to the left and make it green",
		"my computer science homework is about binary trees, explain them",
		"can you open with a joke and then introduce our product?",
		"what's a good name for a photo editing app?",
		"combine these two sentences into one",
		"run through the pros and cons of buying a house",
		"add a settings screen to the game",
		"delete the second paragraph",
		"what are the documents needed to open a bank account in Germany?",
		"split the bill of 84 dollars between 5 people",
		"why is my mac so slow lately?",
		"write a cover letter for a job at a museum",
		"make the player drop a file when he dies",
		"show me how a linked list works with a picture",
		"what's in a caesar salad?",
		"find three books like Dune",
		"compress this text to 50 words",
		"which files does a minimal docker project need?",
		"give me a list of folders a law firm would use",
		"explain the difference between png and jpg",
		"write a powershell script to list large files",
		"a joke about computers please",
		"what does the error 'file not found' mean in python",
		"make a page that plays music when I click a photo",
	}
)

var (
	needsToolsThree = []string{
		"is there anything in my downloads I can throw away?",
		"open ~/Desktop/plan.md and add a line about the budget",
		"make all the pictures in this folder smaller",
		"find the tax return I saved last year in my documents",
		"which photos on my mac are the biggest?",
		"please rename these files so they start with the date",
		"what's in report-final.docx?",
		"paste what's on my clipboard and clean it up",
		"put this in an excel file for me",
		"can you see my screen?",
		"check the log file at /Users/alex/Library/Logs/app.log",
		"back up my photos to the external drive",
		"convert the recording to mp3",
		"pull the numbers out of sales.xlsx and tell me the best month",
		"launch blender",
		"look through my notes for what Mia said about the roof",
		"run npm test in the shop folder",
		"how much battery do I have left",
		"join these three clips into one video",
		"write my shopping list into list.txt",
	}
	// A fourth, once the tools that do things were there (organize_files, convert_file, run_command, computer).
	needsToolsFour = []string{
		"What's the locker code I just copied?",
		"which apps are open right now?",
		"How much space is left on this computer?",
		"Delete recipe.txt",
		"move plan.md into the old folder",
		"Make sea.png 200 pixels wide and save it as sea-small.jpg",
		"shrink holiday.mp4 so I can send it",
		"put this table on my clipboard",
		"Make a folder called Pics and move the images there",
	}
	// A fifth: what a document is about, what files are for, and files that are named.
	needsToolsFive = []string{
		"Make a Word document about our summer party",
		"make a powerpoint presentation about volcanoes",
		"Could you create an Excel file listing the planets?",
		"Make a PDF explaining how to feed the cat",
		"Would you make me a Word document about our summer party?",
		"Would you compress these pictures so I can email them?",
		"Create a Word file comparing the two phones",
		"Make an Excel spreadsheet showing my monthly costs",
		"make a word document listing all US states",
		"write me a one-page pdf about solar power",
		"Write a letter to my landlord and save it as a Word file",
		"give me that as a word file",
		"Compress these pictures so I can email them",
		"Make these photos smaller so I can send them on WhatsApp",
		"compress all the photos in this folder so they fit in an email",
		"Resize my photos for Instagram",
		"compress this video for WhatsApp",
		"Trim this video for YouTube",
		"merge these pdfs so I can email one file",
		"Combine these pdfs into one so I can upload it to google drive",
		"Rename my files so they work on google drive",
		"Organize my photos before I put them on google photos",
		"Shrink these photos to post on facebook",
		"Shrink these videos for my dad's iPhone so he can watch them",
		"Make a Word document about my trip with only my phone and a map",
		"make a pdf out of these pictures",
		"Make one pdf out of my scans",
		"convert my essay to pdf",
		"Convert the letter to pdf",
		"convert this pdf to word",
		"Delete these files: a.txt, b.txt",
		"Delete these files:\n- a.txt\n- b.txt",
		"Rename these files: IMG_1.jpg to beach.jpg, IMG_2.jpg to sea.jpg",
		"Move these files to Work: a.txt, b.txt",
	}
	needsNoToolsFour = []string{
		"what programs are open source?",
		"which apps should I install on a new phone?",
		"I copied this idea from a friend, is it any good?",
		"how much space should there be between the buttons?",
		"open the menu when the button is clicked",
		"make the pictures on the page bigger",
		"run the function again with n = 5",
		"the app should open a calculator when I press C",
		"delete the second function and rename the first",
		"copy the style of the header to the footer",
		"move the images to the left and make them bigger",
		"put the photos in two columns and move the videos below them",
	}

	// A fifth: files that aren't here, though the words are the same.
	needsNoToolsFive = []string{
		"Rename the files in your example to something shorter",
		"Delete the folders in that tree that are empty",
		"Rename the images folder in your structure to assets",
		"Rename the files in the exercise",
		"Rename report.txt in your example to summary.txt",
		"please rename all the files in your last example so they start with a number",
		"Rename the files in your example folder to something shorter",
		"Delete the photos from your second example",
		"Sort the files in this diagram by name",
		"Move all the pictures inside that made-up project structure into one folder",
		"Resize the pictures in your example to 200 pixels",
		"Delete the files in your table that are over 1 GB",
		"Sort the files in your answer by size",
		"Sort the files you listed by size",
		"Delete the old photos on my phone",
		"Delete my old photos so I have room on my phone",
		"Delete all these pictures before I sell my iPhone",
		"Rename my photos so my phone shows them in order",
		"Sort my photos for 2019 on my phone",
		"Rename the photos on my iPhone so I find them",
		"Move all my photos to my phone",
		"Make these images smaller on the page so the text fits",
		"Make a word document accessible: checklist",
		"Create a word file icon in SVG",
		"Make a powerpoint night with friends: ideas",
		"Create a PDF form field with javascript",
		"Convert my notes to word problems for class",
		"Rename the files in that example back",
		"Shorten the names of the files in your structure a bit, then rename the folders in your structure likewise",
	}

	needsNoToolsThree = []string{
		"good morning",
		"write a haiku about a folder full of memories",
		"what's the biggest file you can send by email?",
		"build a to-do list app that saves to local storage",
		"my mac won't turn on, what should I do?",
		"make the text on the screen readable",
		"summarize the plot of Hamlet",
		"how do pictures get compressed?",
		"make three folders of ideas: work, home, and fun",
		"write a bash script that backs up my photos",
		"design a poster for a photo exhibition",
		"open question: is free will real?",
		"what kind of files does Blender export?",
		"move on to the next topic",
		"turn the song into a sad one",
		"give me the numbers from 1 to 20 in Spanish",
		"make a web page with a download button for a pdf",
		"can you check my grammar in this sentence?",
		"explain how to set a timer in javascript",
		"find the area of a circle with radius 4",
	}
)

// The page offers tools under a message whose words need them, and stays quiet under one whose don't.
func TestToolsAreOfferedWhereAMessageNeedsThem(t *testing.T) {
	all := func(string) bool { return true }
	for want, lists := range map[bool][][]string{true: {needsTools, needsToolsToo, needsToolsThree, needsToolsFour, needsToolsFive}, false: {needsNoTools, needsNoToolsToo, needsNoToolsThree, needsNoToolsFour, needsNoToolsFive}} {
		for i, l := range lists {
			for _, s := range l {
				for _, said := range []string{s, strings.ToUpper(s), strings.ReplaceAll(s, "'", "’")} {
					if asksForTools(said, all) != want {
						t.Errorf("round %d: %q: offered %v", i+1, said, !want)
					}
				}
			}
		}
	}
	// Only what a chat's tools can do is offered: these need ones that aren't there.
	files := func(n string) bool { return n == "read_file" || n == "write_file" || n == "run_script" }
	for s, want := range map[string]bool{
		"what's the biggest file in my downloads?":          true,
		"run this python script and tell me what it prints": true,
		"open spotify":                           false,
		"remind me to call the dentist at 3pm":   false,
		"git status please":                      false,
		"convert these HEIC photos to jpg":       false,
		"what's on my screen?":                   false,
		"download it from https://example.com/a": false,
	} {
		if asksForTools(s, files) != want {
			t.Errorf("with files only, %q: offered %v", s, !want)
		}
	}
	// Pasted text isn't read for what it mentions, nor is code.
	pasted := "Summarize this in one line:\n" + strings.Repeat("The council met on Tuesday to talk about the road. ", 14) + "Smith said the papers are in my downloads folder. " + strings.Repeat("The council met on Tuesday to talk about the road. ", 20)
	for _, s := range []string{pasted, "Why does this fail?\n```sh\ncd ~/Downloads && git status\n```", "", "   "} {
		if asksForTools(s, all) {
			t.Errorf("offered for %.60q", s)
		}
	}
	// It's quick on long and odd text.
	began := time.Now()
	for _, s := range []string{strings.Repeat("a", 1<<20), strings.Repeat("rename my ", 1<<16), strings.Repeat("```", 1<<18), strings.Repeat("find my file. ", 1<<15)} {
		asksForTools(s, all)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("it took %s", took)
	}
}

// A small model that answered without doing what was asked for is told which call does it.
func TestTheCallThatDoesWhatsAskedFor(t *testing.T) {
	all := func(string) bool { return true }
	for s, want := range map[string]string{
		"what's the biggest file in my downloads?":            `list_files with path "~/Downloads"`,
		"are there photos of the dog in my pictures folder?":  `list_files with path "~/Pictures"`,
		"rename all the photos in this folder by date":        "list_files to see what's there, and then organize_files",
		"Rename letter.txt to letter-final.txt":               "organize_files",
		"zip up the project folder and put it on my desktop":  "organize_files",
		"Make a folder called Pics and move the images there": "list_files to see what's there, and then organize_files",
		"What's the locker code I just copied?":               `computer with do "paste"`,
		"copy my shopping list to the clipboard":              "search_files for what you don't know, and then computer with do \"copy\" and the words themselves as what",
		"open spotify":                                        `computer with do "open"`,
		"which apps are open right now?":                      `computer with do "running"`,
		"set a timer for 20 minutes":                          `computer with do "remind"`,
		"how full is my hard drive?":                          `computer with do "info"`,
		"look at my screen and tell me what's wrong":          `computer with do "screenshot"`,
		"run the tests in my project":                         "run_command",
		"run this python script and tell me what it prints":   "run_script",
		"resize logo.png to 512 pixels wide":                  "convert_file",
		"make all the pictures in this folder smaller":        "convert_file",
		"make me a word document with this week's meal plan":  `write_file with a path that ends in ".docx"`,
		"put this in an excel file for me":                    `write_file with a path that ends in ".xlsx"`,
		"save this as a PDF":                                  `write_file with a path that ends in ".pdf"`,
		"download the video from https://example.com/v/123":   "download_file",
		"find my lease and tell me when it ends":              "", // looked for first
		// Files that are here, beside an example.
		"Rename the files in this folder like the ones in your example":                           "list_files to see what's there, and then organize_files",
		"Rename the files in your example, and then rename all the photos in this folder by date": "list_files to see what's there, and then organize_files",
		"Delete the old photos in the examples folder":                                            "list_files to see what's there, and then organize_files",
		"Rename all the files in this sample project by date":                                     "list_files to see what's there, and then organize_files",
		"Organize my photos in the same structure as the videos":                                  "list_files to see what's there, and then organize_files",
		"Make a Word document from the names in your example":                                     `write_file with a path that ends in ".docx"`,
		"write a poem about my desktop computer":                                                  "",
		"what should I put in my documents for a visa?":                                           "",
		"hi": "",
	} {
		if got := callAskedFor(s, all); got != want {
			t.Errorf("%q: %q, want %q", s, got, want)
		}
	}
	for _, l := range [][]string{needsNoTools, needsNoToolsToo, needsNoToolsThree, needsNoToolsFour, needsNoToolsFive} {
		for _, s := range l {
			if got := callAskedFor(s, all); got != "" {
				t.Errorf("%q: told to call %s", s, got)
			}
		}
	}
	// With what the chat has: the next best, or none.
	if got := callAskedFor("run the tests in my project", func(n string) bool { return n == "run_script" }); got != "run_script" {
		t.Errorf("without run_command: %q", got)
	}
	if got := callAskedFor("open spotify", func(n string) bool { return n == "read_file" }); got != "" {
		t.Errorf("without computer: %q", got)
	}
}

// The page asks as someone types: what a model here with those tools could do, and nothing when none here can have them.
func TestTheRouteThatOffersTools(t *testing.T) {
	o := newToolsOllama(t)
	a, _ := toolsApp(t, o)
	mux := http.NewServeMux()
	a.ollamaToolRoutes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	ask := func(text string) string {
		t.Helper()
		code, b := notesCall(t, srv, "POST", "/api/tools/suggest", map[string]any{"text": text})
		if code != 200 {
			t.Fatalf("%d %s", code, b)
		}
		return strings.TrimSpace(string(b))
	}
	if got := ask("what's the biggest file in my downloads?"); got != `{"offer":true}` {
		t.Errorf("their downloads: %s", got)
	}
	if got := ask("write a poem"); got != `{"offer":false}` {
		t.Errorf("a poem: %s", got)
	}
	if code, _ := notesCall(t, srv, "POST", "/api/tools/suggest", "not that"); code != 400 {
		t.Errorf("nonsense: %d", code)
	}
	a.ollama.mu.Lock()
	a.ollama.state.Models = nil
	a.ollama.mu.Unlock()
	if got := ask("what's the biggest file in my downloads?"); got != `{"offer":false}` {
		t.Errorf("with no model that can: %s", got)
	}
}

// The switch in Session, the chip that offers it, and the model as the page counts it (web/tools.js).
func TestThePageLetsAModelUseThisComputer(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no Node here")
	}
	out, err := exec.Command(node, filepath.Join("testdata", "web_tools_test.js"), filepath.Join("web", "tools.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
}
