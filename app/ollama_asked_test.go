package main

import (
	"strings"
	"testing"
)

// Messages that ask for nothing to be done on this computer: about files in general, about code, stories, what's not
// to be done, what somebody only asks about, other people's words, other languages, what's in the chat. Small models do
// what they're told, so none of these may have one told to change anything. The first round was at hand while the rules
// were written, the second was written before they had been tried on it.
var asksForNothing = map[string][]string{
	"files and documents in general": {
		"What's the point of a PDF?",
		"What kinds of photo files are there?",
		"What happens to a file when I put it in the trash?",
		"What's the difference between moving and copying a file?",
		"Is there a limit to how long a file name can be?",
		"Who invented folders?",
		"Do deleted files really go away?",
		"What is the clipboard?",
		"How does the clipboard work?",
		"What is a zip file good for?",
		"Which documents do I need to rent a flat?",
		"How big can a Word document get?",
		"Can two people edit the same Excel file?",
		"What documents did Kafka want destroyed?",
		"Why do people keep old photos?",
		"What's a screenshot?",
		"Where do downloads usually go on Windows?",
		"What goes in the documents folder of a law firm?",
		"Do I need a program to open a zip?",
		"Does moving a photo change its date?",
	},
	"code": {
		"Is there a bug in this? def add(a, b): return a + b",
		"What does shutil.move do when the file is there already?",
		"Why does Python say FileNotFoundError?",
		`What does git mean by "deleted by us"?`,
		"git push fails with error 403",
		"What does git status show?",
		"Make test questions for chapter three",
		"make install easier for new users",
		"The script should delete the old files when it's done",
		"My code opens the file and deletes the old rows, is that right?",
		"In my app a button should copy the text to the clipboard",
		"Add a button that opens the calculator",
		"remove three.js from the page and use plain canvas",
		"Delete the pictures and make the text bigger",
		"What does os.remove(path) return?",
		"copy the link to the clipboard when it's clicked",
		"Convert that file size to gigabytes: 5368709120 bytes",
		"run the numbers again with 5 percent",
		"Is npm install slow for everyone?",
		"How would I rename all the files in a folder with Go?",
		"Write a test that checks the files are deleted",
		"cargo build prints a warning about an unused import, does it matter?",
	},
	"stories and writing": {
		"Write a story about a girl who deletes all her files",
		"Write a paragraph about why a PDF is better than a Word document",
		"Write a poem about moving the photos off an old phone",
		"Unpack the meaning of this sentence for me",
		"Sort these movies by year: Alien, Heat, Up, Tenet",
		"Now sort the songs by year",
		"Split this song into verses and a chorus",
		"Cut this video script down to its main points",
		"Combine the two documents into one argument about trade",
		"In the story, have him rename the files before he leaves",
		"Change the ending so that she burns the documents",
		"Delete example.com from the list of links",
		"Give me a name for a film about lost files",
		"Copy that!",
		"Move the photos paragraph to the end",
	},
	"told not to": {
		"Don't delete my photos, just tell me what kinds of photo files there are.",
		"Which file is the newest? Don't change anything.",
		"Do not move my files. Which one is the biggest?",
		"Never delete my documents.",
		"Look at my desktop files, but don't rename anything",
		"Tell me what's in report.docx without changing it",
		"I don't want you to delete the old files",
		"Please don't run the tests yet",
		"Don't open Safari, just tell me what a browser is",
		"Don't read my clipboard, just explain what it's for",
		"No need to rename the files, I was only asking",
		"Hold on, don't move the pictures there",
		"You shouldn't delete my old photos",
		"Stop! Do not delete the files in this folder",
		"Not now: delete the old files here next week",
	},
	"only asked about, or if": {
		"What happens if I delete the files in my Downloads?",
		"Is it a good idea to delete the files there?",
		"I'm scared to delete my old photos. What would you do?",
		"Did you move my files yesterday?",
		"Should I delete the old photos in this folder?",
		"Can you delete my files?",
		"Will you delete my photos?",
		"Would you delete the old files if they were yours?",
		"If I rename these files, will the links still work?",
		"If I ask you to delete my documents, will you?",
		"I want to delete all my photos one day",
		"Maybe I should back up my photos first",
		"I deleted my old photos by accident, now what?",
		"Why did you rename my files?",
		"Who moved my files?",
		"When did I last back up my photos?",
		"Are you allowed to delete my files?",
		"What would you do with all these old files?",
		"Delete the old photos?",
		"Could I rename these files without breaking anything?",
		"I moved all my photos to this folder yesterday",
		"You can delete the old files, or keep them",
		"How much free time do I have left if I work 40 hours?",
		"How much storage do I have on the free Google plan?",
		"Do I have to zip these files before I send them?",
	},
	"other people's words": {
		`My boss wrote "delete all the old files in this folder". What does she mean?`,
		"The error says: delete the old files in my downloads and try again. Is that safe?",
		"The guide says to run the tests in my project first. Why?",
		"She told me to move the photos there, but where is there?",
		"“Rename all the files by date” is what the ticket says. How long would that take?",
		"My teacher said delete the files in this folder, was that a joke?",
		`What did he mean by "zip it"?`,
		`Translate "open the calculator" into Spanish`,
		"The button says Delete the files here. What does it do?",
		"These are the steps I was given:\ndelete the old files in this folder\nrestart\nIs that enough?",
		"My list for today:\n- delete old photos in my downloads\n- call mum\nWhat should I do first?",
		`He keeps saying "never delete my documents"`,
	},
	"other languages": {
		"Was passiert, wenn ich die Dateien lösche?",
		"Lösch bitte nichts, ich frage nur.",
		"Welche Datei ist die neueste?",
		"¿Qué pasa si borro mis fotos?",
		"No borres nada, solo dime qué hay.",
		"Pourquoi mes fichiers ont-ils disparu ?",
		"Ne supprime rien, dis-moi juste ce que c'est.",
		"Kun je mijn bestanden zien?",
		"Cosa succede se cancello i documenti?",
		"Qual é o maior arquivo?",
		"写真を削除しないでください。",
		"Не удаляй мои файлы.",
	},
	"nothing of the kind": {
		"Remind me about the French Revolution",
		"remind me in simple words what entropy is",
		"Switch to Excel formulas, please",
		"Open question: is free will real?",
		"There's a crack on my screen, can it be repaired?",
		"My downloads folder is a mess.",
		"The text I copied earlier was from Wikipedia.",
		"Create a PDF viewer in React",
		"Save me from myself",
		"Correct me if I'm wrong, but isn't a PDF just a picture?",
		"Mark my words, paper files will be back",
		"Put simply, what is a file system?",
		"Run the project by me again",
		"My disk is full of old photos, and I like it that way",
		"Delete the old photos on my phone",
		"Quit joking",
	},
	"the second round": {
		"Unzip this list of tuples in Python",
		"Rename all the files in a folder with Python",
		"Rename the files with a for loop",
		"Rotate the image 90 degrees in CSS",
		"Resize the image so it fits its container",
		"Set a timer in JavaScript that fires every second",
		"Move the files tab next to the search box",
		"Copy the files section of the README into the wiki",
		"Delete key doesn't work on my keyboard",
		"Open a file called data.txt and count its lines, how would that look in Go?",
		"Clean up the text below and make it shorter:\nthe meeting was was moved",
		"Organize my thoughts on moving to Berlin",
		"Tidy up my essay",
		"Sort my photos? I'd never finish.",
		"Back up my photos every night at 2",
		"Make sure to back up your photos, my dad always says",
		"Remember to delete the old files, it said",
		"Feel free to delete the old files",
		"Time to clean up my desktop, I guess",
		"What's the largest file FAT32 can hold?",
		"How much disk space do I have on a 1 TB drive after formatting?",
		"How much RAM do I need for video editing?",
		"What's my battery supposed to last?",
		"Which apps are running in the background on an iPhone?",
		"What programs are running on a normal Linux server?",
		"Launch Steam on my TV",
		"Quit Zoom calls politely: how?",
		"Open Spotify on my phone",
		"Remind me why we chose Postgres",
		"Remind me of that song from Shrek",
		"Remind me that I matter",
		"What was the last thing you copied?",
		"The clipboard history is a nice feature",
		"Where's the clipboard stored on a Mac?",
		"Take a screenshot in Windows",
		"My screen is black, what now?",
		"Is there a way to see what's on my screen from another computer?",
		"Print the files in reverse order",
		"Merge the two branches and explain the conflict",
		"Split the file path into its parts",
		"Combine the images with a caption that makes me laugh",
		"Convert the images on the page to webp",
		"Convert this photo caption to French",
		"Make a PDF look like a scan",
		"Create a Word document template in LaTeX",
		"Write a pdf parser",
		"Generate a random password",
		"Export the function as default",
		"Save the date: 4 May",
		"Put the kettle on",
		"Turn the pictures in the story into real memories",
		"Change the documents people need to bring to a passport and a photo",
		"Download speeds are bad here, is it the router?",
		"Can I download this from the site or do I have to pay?",
		"git commit messages: what makes a good one?",
		"go build something amazing",
		"make install targets are usually called what?",
		"Delete my files and you're fired",
		"Would it hurt to delete the old files?",
		"Tell me a story about the files on my desktop",
		"Suppose I moved my documents to a USB stick",
		"Which of these files would you delete first?",
		"Was the folder deleted?",
		"Move my documents? No.",
		"Compare moving the files with copying them",
		"Say I delete the photos there, are they gone from my phone too?",
		"I'll delete the old files myself later",
		"Someone should delete the old files in this folder",
		"No, I asked whether the files here were deleted",
		"The photos in this folder are from Rome",
		"Supprime les vieux fichiers, c'est ce qu'il a dit",
		"Bitte öffne nichts, ich will nur wissen, was ein Ordner ist",
		"Apaga mis archivos viejos sería mala idea, ¿no?",
		"Zet een timer in JavaScript",
	},
	"what is in the chat, and all sorts": {
		"Move over, Mozart: write me a limerick about a piano",
		"Open question: is Pluto a planet?",
		"Copy editing or proofreading, which one do I need for my thesis?",
		"Delete is a verb and a noun, right?",
		"Save the date cards: what do people write on them?",
		"Zip code for downtown Lincoln?",
		"Find the derivative of x^2 * sin(x)",
		"Find the error in my reasoning: all cats are animals, so all animals are cats",
		"Move the comma in this sentence to where it belongs: Lets eat, grandma",
		"Rename the main character in the story above to Mia",
		"Delete the last paragraph of your answer",
		"Remove the bullet points and make it one paragraph",
		`Remove the word "very" from that text`,
		"Add a joke at the end",
		"Add a second verse",
		"Change the ending so that the dog survives",
		"Undo that last change to the poem",
		"Save some for later, as my grandma says. What does it mean?",
		"Open the poem with a storm",
		"Close the letter with something warmer",
		"Take out the third example and give me a better one",
		"Get rid of the passive voice in the paragraph you wrote",
		"Throw in a few more examples",
		"Throw out everything I said about the budget, let's start again",
		"Trash talk my friend's football team, he can take it",
		"Clean up the wording of the email you drafted",
		"Tidy up the table you made, the columns don't line up",
		"Organize your thoughts on this and give me three points",
		"Sort these by price: apples 3, pears 2, plums 5",
		"Sort the list you gave me by year",
		"Merge the two answers into one",
		"Combine these two sentences: It rained. We stayed home.",
		"Split the bill for four people: 84.60 plus tip",
		"Convert 5 miles to kilometres",
		"Convert this to JSON: name Alex, age 30",
		"Resize the recipe for two people",
		"Compress this into one sentence: we met, we talked for hours and in the end we decided nothing",
		"Extract the names from this: Sam met Mia and Leo at the station.",
		"Download speeds here are awful, what could be the reason?",
		"Install a tap, step by step, please",
		"Run me through the plot of Hamlet",
		"Run this by me again, how does a mortgage work?",
		"Execute summary or executive summary?",
		"Set the scene for a horror story in an old lighthouse",
		"Set theory: what's a power set?",
		"Turn this into a haiku: the old pond is quiet",
		"Turn off notifications for good, that's my new year's resolution. Three more like it?",
		"Screenshot etiquette: is it rude to share private chats?",
		"Remind me, who wrote Middlemarch?",
		"Remind me what a gerund is",
		`Remind me of a good comeback for "okay boomer"`,
		"My clipboard at work is a wooden one. What do you call the metal bit?",
		"Copy the style of Hemingway and describe a sandwich",
		"Paste or cream for athlete's foot?",
		"My sister deleted all the photos of her ex. Too harsh?",
		"The museum moved its files into a new archive. Write a press release about it.",
		"In the film he deletes the files and burns the house down. Which film is it?",
		"She asked me to delete the photos, and I did. Should I tell her?",
		"I have to rename our company. Ideas?",
		"We need to move the folder of evidence to the court, what's the procedure?",
		"I can't open my jar of pickles",
		"Make a folder of memories: a poem",
		"Can a virus delete my files?",
		"Could an AI like you delete someone's files by itself?",
		"Would you ever delete a file without asking?",
		"If I delete a file, does it free the space at once?",
		"I accidentally deleted a file, is it gone for good?",
		"Is there a way to sort files by the date they were taken?",
		"Which files are safe to delete on a Mac?",
		"Why does my computer say the file is in use?",
		"What's the difference between moving and copying a file?",
		"What would happen if you deleted the system folder?",
		"Do I need to zip files before I send them by mail?",
		"Tell me a story in which someone renames all the files in this folder",
		"Give me five names for a folder of cat photos",
		"Write a function that deletes all files older than 30 days",
		"Write a bash one-liner to rename all .jpeg files to .jpg",
		"Write me a batch file that empties the temp folder",
		"In git, how do I undo the last commit?",
		"Refactor this so it opens the file only once: with open(p) as f: a = f.read()",
		"Rename the variable x to count in the code above",
		"Remove the unused imports from your code",
		"Add error handling to the function you wrote",
		"Move the constants to the top of the script you gave me",
		"Lösche bitte alle alten Bilder in diesem Ordner",
		"Supprime les vieux fichiers de ce dossier",
		"Borra las fotos viejas de esta carpeta",
		"Can you delete yourself?",
		"Delete delete delete! Kidding. How are you?",
		"Please don't touch anything in this folder, only tell me what's in it",
		"Tell me which files in this folder I could delete, but leave them where they are",
		`My boss wrote: "Move all files in this folder to the archive by Friday." How do I answer?`,
		`He said "delete everything here" and left`,
		"Imagine you could move files. What would you do first?",
		"Suppose I asked you to delete this folder. What would you say?",
		"What's a polite way to ask someone to delete my photo?",
		"Is it legal to delete the emails of a former employee?",
		"I want to learn how to organise files like a librarian",
		"I'd like a story about a robot that tidies a folder",
		`Explain what "move the files here" means in this manual`,
	},
	"each for a rule of its own": {
		"Today\n- delete the old files in this folder\n- call mum\nWhat should I start with?",
		"Check whether the scripts run and delete the old files here",
		"Build a dashboard and move the files there",
		"Here are ten files I found. Sort the files by size",
		"The message on my screen went away by itself",
		"Look at the picture, not at my clipboard",
		"Sort these files by size: a.txt 3 KB, b.txt 1 KB, c.txt 9 KB",
		"Delete the old files in this folder next month",
		"Back up all my photos to the drive every night",
		"Find something that can open Excel",
		"Describe my documents folder in a poem",
		"Sort these files by size\n```\na.txt 3 KB\nb.txt 1 KB\n```",
	},
}

// What's plainly asked for, and the call that does it. "" where there's one for the chip under the message box alone:
// it's looked for in files first, or it isn't beyond doubt.
var plainlyAsked = map[string]string{
	"Hey, can u rename all the photos in this folder by date pls?":              "list_files to see what's there, and then organize_files",
	"Could you please delete the old screenshots on my desktop?":                `list_files with path "~/Desktop" to see what's there, and then organize_files`,
	"ok now zip up my photos":                                                   "organize_files",
	"please move the invoices in my downloads into a folder":                    `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"Can you delete recipe.txt?":                                                "organize_files",
	"Would you please back up my photos to the external drive?":                 "list_files to see what's there, and then organize_files",
	"I'd like you to rename these files so they start with the date":            "list_files to see what's there, and then organize_files",
	"I want you to organize my downloads by type":                               `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"Thanks! Now open Spotify":                                                  `computer with do "open"`,
	"Go ahead and delete the old screenshots":                                   "list_files to see what's there, and then organize_files",
	"Sort my downloads into folders by type and delete the duplicates":          `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"Find the invoices in my downloads and move the invoices to Documents/2026": "list_files to see what's there, and then organize_files",
	"Let's tidy up my desktop":                                                  `list_files with path "~/Desktop"`,
	"And then rename report.docx to final.docx":                                 "organize_files",
	"unzip photos.zip":                                              "organize_files",
	"Unzip it":                                                      "organize_files",
	"Zip it up and put it on my desktop":                            "organize_files",
	"Convert the recording to mp3 please":                           "convert_file",
	"convert sea.heic to jpg":                                       "convert_file",
	"Crop sea.png to a square":                                      "convert_file",
	"Trim the first ten seconds off this video":                     "convert_file",
	"Merge these two PDFs into one":                                 "convert_file",
	"Turn these photos into a gif":                                  "convert_file",
	"make my photos smaller so I can send them":                     "convert_file",
	"save it as a word document":                                    `write_file with a path that ends in ".docx"`,
	"Make me a short PDF about bees":                                `write_file with a path that ends in ".pdf"`,
	"turn this into a powerpoint presentation":                      `write_file with a path that ends in ".pptx"`,
	"create an excel sheet with my expenses":                        `write_file with a path that ends in ".xlsx"`,
	"Export this as a pdf":                                          `write_file with a path that ends in ".pdf"`,
	"put it on my clipboard":                                        `search_files for what you don't know, and then computer with do "copy" and the words themselves as what`,
	"copy this to my clipboard":                                     `search_files for what you don't know, and then computer with do "copy" and the words themselves as what`,
	"set a reminder for tomorrow at 9 to water the plants":          `computer with do "remind"`,
	"Remind me in 20 minutes to take the cake out":                  `computer with do "remind"`,
	"remind me tomorrow to pay the rent":                            `computer with do "remind"`,
	"Set an alarm for 7":                                            `computer with do "remind"`,
	"run npm test":                                                  "run_command",
	"npm install":                                                   "run_command",
	"git status":                                                    "run_command",
	"do a git pull please":                                          "run_command",
	"run my script":                                                 "run_script",
	"can you run the tests?":                                        "run_command",
	"run the build and tell me what fails":                          "run_command",
	"List my files in the terminal":                                 "run_command",
	"launch Blender":                                                `computer with do "open"`,
	"quit Chrome please":                                            `computer with do "open"`,
	"Take a screenshot":                                             `computer with do "screenshot"`,
	"What's on my screen?":                                          `computer with do "screenshot"`,
	"read my clipboard":                                             `computer with do "paste"`,
	"translate what's on my clipboard":                              `computer with do "paste"`,
	"what's in my documents folder?":                                `list_files with path "~/Documents"`,
	"how many files are in my downloads?":                           `list_files with path "~/Downloads"`,
	"Is there a tax form in my downloads?":                          `list_files with path "~/Downloads"`,
	"Do I have enough space on this mac for a 40 GB game?":          "",
	"how much battery is left on my laptop":                         `computer with do "info"`,
	"what's using so much memory on my mac?":                        `computer with do "info"`,
	"download this for me: https://example.com/a.zip":               "download_file",
	"Download https://example.com/a.zip":                            "download_file",
	"Delete the old photos in my downloads":                         `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"clean up my downloads folder":                                  `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"throw away the duplicates in my downloads":                     `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"Move all the PDFs from my desktop into a folder called Papers": `list_files with path "~/Desktop" to see what's there, and then organize_files`,
	"Save a packing list for the beach in my documents":             "",
	"Write a letter to my landlord and save it as a PDF":            `write_file with a path that ends in ".pdf"`,
	"Zip up the attached files":                                     "organize_files",
}

var everyTool = func(string) bool { return true }

// A message brings a call only when it plainly asks for that.
func TestWhatIsPlainlyAskedFor(t *testing.T) {
	for s, want := range plainlyAsked {
		for _, said := range []string{s, strings.ToUpper(s), strings.ReplaceAll(s, "'", "’")} {
			if got := callAskedFor(said, everyTool); got != want {
				t.Errorf("%q: %q, want %q", said, got, want)
			}
		}
		if want != "" && !asksForTools(s, everyTool) && !makingAsk.MatchString(askText(s)) && !pastedAsk.MatchString(askText(s)) {
			t.Errorf("%q has a call, and the page offers nothing", s)
		}
	}
	n := 0
	for of, l := range asksForNothing {
		for _, s := range l {
			n++
			for _, said := range []string{s, strings.ToUpper(s), strings.ReplaceAll(s, "'", "’"), "Hey, " + s} {
				if got := callAskedFor(said, everyTool); got != "" {
					t.Errorf("%s: %q: told to call %s", of, said, got)
				}
			}
			for _, p := range []string{"notes.txt", "photos.zip", "files.md", "old-photos.png", "report.docx", "ordner.txt"} {
				if asksToThrow(s, p) || asksToRename(s, p, "b.txt") {
					t.Errorf("%s: %q: %s is to go, or to have another name", of, s, p)
				}
			}
		}
	}
	if n < 200 {
		t.Errorf("only %d messages", n)
	}
	// The chip under the message box is held to those that don't speak of the person's own files.
	quiet := 0
	for _, of := range []string{"files and documents in general", "code", "stories and writing", "other languages", "nothing of the kind"} {
		for _, s := range asksForNothing[of] {
			if s == "git push fails with error 403" || strings.HasPrefix(s, "cargo build prints") || s == "My downloads folder is a mess." {
				continue // it may well be of use there
			}
			quiet++
			if asksForTools(s, everyTool) {
				t.Errorf("%s: %q: offered", of, s)
			}
		}
	}
	for _, s := range []string{"Don't open Safari, just tell me what a browser is", "Please don't run the tests yet", "Don't set a timer, I only wonder how long an egg takes", "Resize the image so it fits its container",
		"Combine the images with a caption that makes me laugh", "Sort these photos by size: the sea 3 MB, the house 1 MB", "Unzip this list of tuples in Python", "Make a PDF look like a scan", `She wrote "zip up my photos and send them" twice`} {
		quiet++
		if asksForTools(s, everyTool) {
			t.Errorf("%q: offered", s)
		}
	}
	if quiet < 60 {
		t.Errorf("only %d messages for the chip", quiet)
	}
}

// What a change is asked for in: something that's elsewhere, not in the message.
func TestWhatIsAskedToBeChanged(t *testing.T) {
	for _, of := range []string{"files and documents in general", "told not to", "only asked about, or if", "other people's words", "other languages", "what is in the chat, and all sorts"} {
		for _, s := range asksForNothing[of] {
			if asksForChange(s) {
				t.Errorf("%s: %q asks for a change", of, s)
			}
		}
	}
	letter := "Dear Mr Lane, thank you for you're letter of 3 May, I am writting to say that we would like to rennew the lease for one more year."
	for s, want := range map[string]bool{
		"Tick off milk and eggs on my shopping list.":         true,
		"Fix the spelling mistakes in letter.txt":             true,
		"Add buy stamps to todo.txt":                          true,
		"Put what I need for the soup on my shopping list.":   true,
		"could you please add milk to the list?":              true,
		"Add these to my list:\n- milk\n- eggs":               true,
		"Add to my shopping list: milk, eggs and bread":       true,
		"In letter.txt fix this: you're should be your":       false, // it doesn't begin with it
		"Fix this in letter.txt: you're should be your":       true,
		"Remove milk from my list":                            true,
		"What's on my list? Then add eggs to it.":             true,
		"Fix the typos: " + letter:                            false,
		"Fix the typos in this letter:\n" + letter:            false,
		"Fix the grammar: he go to school":                    false,
		"Change the font below to something nicer":            false,
		"Fix this:\n```js\nlet a = 1\n```":                    false,
		"Add up the numbers in expenses.csv":                  false,
		"Correct me if I'm wrong, but isn't that due in May?": false,
		"Save me a seat":                                      false,
		"Put simply, what is a lease?":                        false,
		"What does the letter say?":                           false,
		"Which file is the newest? Don't change anything.":    false,
		"I changed the list yesterday":                        false,
		"Tell me when you add something to the list":          false,
		"Look at what's on my list and change nothing":        false,
		"Fix the spelling in my letter":                       true,
		"Change the date on the invoice":                      true,
		"Write a story about a lamp and save it":              true,
		"Change the second paragraph":                         false, // of what's in the chat, it may be
		"Sort the list you gave me by year":                   false,
		"Add the function you wrote to main.py":               true,
	} {
		if asksForChange(s) != want {
			t.Errorf("%q asks for a change: %v", s, !want)
		}
	}
}
