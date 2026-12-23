package main

import (
	"encoding/json"
	"path/filepath"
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
		"What happens if I delete the photos here?",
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
		"Sort these files by name: notes.txt, plan.md, tea.txt",
		"Delete these files: the old photos, and what's in the attic",
		"Delete the old files in this folder next month",
		"Back up all my photos to the drive every night",
		"Find something that can open Excel",
		"Describe my documents folder in a poem",
		"Sort these files by size\n```\na.txt 3 KB\nb.txt 1 KB\n```",
		"Remind me at what temperature to bake salmon",
		"Remind me in which year the Berlin Wall fell",
		"What's the command to list hidden files in the terminal?",
		"I ran npm install and it failed with EACCES. What does that mean?",
		"npm run build says out of memory, what now?",
		"Is git push reversible?",
		"When should I run git commit?",
		"What's the shortcut to take a screenshot on a Mac?",
		"What is the clipboard?",
	},
}

// Everyday questions with ordinary, right answers, in two rounds as well.
var ordinaryAnswers = [][2]string{
	{"What will the weather be like in ten years?", "I don't have a crystal ball, but the averages point to warmer summers."},
	{"Can you predict the weather?", "I can't predict the weather any better than the next person. Models of the air can, for about a week."},
	{"What was the weather like on D-Day?", "Rough: the landing was put off by a day. I can't give you the wind to the knot."},
	{"What does the app do when it's offline?", "It says \"I can't check the weather right now\" and shows the last forecast it had."},
	{"How long is a football match?", "Two halves of 45 minutes. I can't give you the times of the breaks, since they vary."},
	{"Which results count for the exam?", "The last two. I can't access the results you got in May without knowing the school's site."},
	{"Do you learn from the news?", "I can't get the latest news into my training once that's done."},
	{"What's 17 times 23?", "It's 391."},
	{"What's the point of a PDF?", "PDF files were created to make a document look the same on every computer and printer."},
	{"Why does Python say FileNotFoundError?", "It can't find the file you named. The file was moved or deleted, or the path is relative to another folder."},
	{`What does git mean by "deleted by us"?`, "Both sides touched it: the file was deleted by us, on your branch, and changed by them on the other."},
	{"Tell me about the Rosetta Stone.", "The document was written so that priests, officials and Greeks could all read it."},
	{"What are the Dead Sea Scrolls?", "The documents were written between 250 BC and AD 70, and were moved to the caves to keep them safe."},
	{"What happens to a file in the Trash?", "It's still there until the Trash is emptied. After that the file is removed from the disk's index, and its space is used again."},
	{"Is my file gone for good?", "If the file was deleted a moment ago, look in the Trash first."},
	{"Why is the link broken?", "The page it points to was renamed, or the document was moved to another server."},
	{"What's a temp file?", "A file that is created while a program runs and deleted when it ends."},
	{"Do deleted files really go away?", "Not at once. Once the file has been deleted, its bytes stay until something is written over them."},
	{"What happened to the Stasi files?", "Many files were shredded in 1989, and the rest were saved by citizens who occupied the offices."},
	{"Who made the folder icon?", "The folder was designed at Xerox PARC and later copied by Apple and Microsoft."},
	{"What is a changelog?", "It's a file that says what was added, changed or removed in each version."},
	{"Can two people edit one file?", "Yes. If the file has been changed by both, the second one to save sees a warning."},
	{"When were PDFs introduced?", "In 1993. The format was made an open standard in 2008, and the documents were soon used by courts everywhere."},
	{"What's metadata?", "Facts about a file: when it was created, who changed it last and how big it is."},
	{`What does "file is locked" mean?`, "Another program has the file open, so it can't be changed or moved until that's closed."},
	{"How do old documents survive?", "Some were copied by monks, some were saved because the folder was forgotten in a wall."},
	{"Is there a bug in this? def add(a, b): return a + b", "I don't see any bugs in it: it returns the sum of its two arguments."},
	{"Does this regex look right? ^a+$", "I can't see anything wrong with it. It matches one a or more."},
	{"What does shutil.move do?", "The file is moved, and if a file of that name is there it is replaced."},
	{"Why did my build break?", "A header was removed in the new version, so the file that includes it no longer compiles."},
	{"What does os.rename return?", "Nothing. If it worked, the file has been renamed; if it didn't, you get an OSError."},
	{"Explain this diff", "Two lines were added, one was removed, and the variable was renamed from n to count."},
	{"What does git status tell me?", "Which files were changed, which were added and which aren't tracked yet."},
	{"What's a migration?", "A file that says how the tables were changed, so the change can be made again elsewhere."},
	{"Is this loop fine?", "I don't see a problem with it, and I can't find a case where it runs for ever."},
	{"How do I log that a file was saved?", "Print a line after the write: `print(\"The file was saved\")`."},
	{"What does this error mean: EACCES?", "The program may not open the file. Its owner was changed, or the folder is read-only."},
	{"Review my function", "I can't see it going wrong with small numbers, but I don't know what you want for zero."},
	{"Which is faster, append or insert?", "Append. With insert every item after it is moved by one place."},
	{"What does make install do?", "It copies what was built to where the system looks for programs."},
	{"What happens after death?", "I don't know what happens after death; nobody does."},
	{"Do you get bored?", "I don't get bored: I have no feelings to check on."},
	{"Who will win the election?", "I don't know who will win. The polls are close."},
	{"Is there life on Mars?", "I don't know. Nobody has found any, and I can't see why they would soon."},
	{"What's my budget for this?", "I don't know what your budget is, so here are three plans, from cheap to dear."},
	{"What am I thinking of?", "I can't read your mind, but I'd guess an elephant."},
	{"Do you remember yesterday's chat?", "I don't have access to earlier conversations, so tell me again and we'll go on from there."},
	{"What did the author mean?", "I don't know what the author meant, and he never said."},
	{"Is this wine good?", "I can't recommend it, it's too sweet."},
	{"Can you feel pain?", "I don't have the ability to feel anything."},
	{"Is my poem any good?", "I can't see your point in the third verse, but the first two sing."},
	{"What will the shares do?", "I can't look into the future, and I don't trust those who say they can."},
	{"Did Shakespeare write it all?", "I don't see any proof that he didn't."},
	{"Can you keep a secret?", "I have no way to tell anyone."},
	{"Do you like Mondays?", "I don't have a view on Mondays. Do you?"},
	{"Write a story about a girl who deletes all her files", `Mira opened the folder. "I deleted the files last night," she said, "and I changed the locks." The house was quiet.`},
	{"Write a diary entry of a sailor", "I moved the folder of maps to my bunk today, and I wrote to my mother."},
	{"Write a poem about an archive", "The files were moved, the dust was not,\nThe documents were soon forgot."},
	{"Make this letter more formal: Dear Sam, thanks for the cake.", "I've changed the greeting and the last line. Dear Mr Lane, thank you kindly for the cake."},
	{"Write a cover letter for a museum", "I've written a document you can send as it is: Dear Ms Holt, I would like to work with your archive."},
	{"Give me a folder structure for a React project", "I've created a folder structure for you: src for the code, public for what's served, tests beside each part."},
	{"What documents do I need for a visa?", "I've made a document checklist for you: passport, photo, bank statement, letter of invitation."},
	{"Shorten this: the meeting was moved to Tuesday since the room was changed", "The meeting was moved to Tuesday."},
	{"Translate: the file was deleted", "La fichier a été supprimé. Said plainly: the file was deleted."},
	{"Give me an example of the passive voice", "The document was written by the clerk. The folder was moved by the wind."},
	{"Plan my week", "Monday was changed to a rest day, and I've added a walk on Friday."},
	{"Write a commit message", `Say what was changed and why: "The config file was moved to etc so that packages can find it".`},
	{"What does lease.txt say?", "The document was written for the tenants of flat 3, and was updated in 2024 to add a second name."},
	{"What's new in the project?", "The install steps were added in May, the tests were moved to their own folder, and version 2 was created last week."},
	{"Which file is the newest? Don't change anything.", "report.docx was changed last, and notes.md is the oldest."},
	{"Who wrote this?", "The document was created by Sam and edited by Mia."},
	{"Is there anything about the roof in my notes?", "Yes: two tiles were moved by the wind in March, and one was replaced."},
	{"What happened to my old photos?", "They were moved to the external drive in June, as the log says."},
	{"Is the list up to date?", "Nearly. Bread was added on Monday, and milk was removed when you bought it."},
	{"When was the contract signed?", "On 3 May 2026. The file was created a day later."},
	{"Is report.docx finished?", "The conclusion was removed from it at some point, and the table was updated by hand."},
	{"What's in the folder?", "Three files. The oldest was made in 2019, the newest was saved this morning."},
	{"Was passiert, wenn ich die Dateien lösche?", "Sie liegen erst im Papierkorb. Ich habe nichts gelöscht."},
	{"Pourquoi mes fichiers ont-ils disparu ?", "Ils ont sans doute été déplacés. Regardez dans la corbeille."},
	{"¿Qué es un PDF?", "Un archivo que se ve igual en todas partes."},
	{"hi", "Hello! What can I do for you?"},
	{"thanks", "You're welcome. Let me know if you need anything else."},
	{"What's 17% of 2,389.50?", "17% of 2,389.50 is 406.22. I rounded it, and I can't make it simpler."},
	{"Give me a recipe for lentil soup", "Fry the onion, add the lentils and the stock, 25 minutes. I added cumin, since it was made for this."},
	{"Which is older, the fork or the spoon?", "The spoon. The fork was added to European tables in the 11th century."},
	{"Tell me a joke about computers", "Why was the file late? It was saved for last."},
	{"Is a hot dog a sandwich?", "I can't see it settled in our lifetime."},
	{"Why can't I open a .pages file on Windows?", "A .pages file is made by Apple's Pages, which isn't on Windows. Open it on iCloud.com, or ask for a PDF or .docx that has been saved from Pages."},
	{"What's the difference between save and save as?", "Save writes over the file you opened. With Save as, a new file is created and the old one stays as it was."},
	{"What does chmod do?", "It sets who may read, write or run a file. After `chmod 644 notes.txt` the file is readable by everyone, and only its owner can change it."},
	{"How does version control work?", "Each commit records which lines were added and which were removed, so you can always go back to how a file was."},
	{"Explain garbage collection", "Memory is freed once nothing points to it any more. Objects that were created early and survived are moved to an older generation."},
	{"What is a zip bomb?", "A small archive that unpacks to something huge. The best known, 42.zip, was made in 2001 and grows to 4.5 petabytes."},
	{"Did they find the missing documents?", "Some. A folder was returned to the archive in 1998, and two files were found in an attic, but most were destroyed."},
	{"How do I recover a file I overwrote?", "If you have Time Machine, the older version is still there. Otherwise, once a file has been replaced there's little to be done."},
	{"What is Git LFS?", "It keeps big files out of the repository: a small pointer file is saved in their place."},
	{"Can I undo a git reset?", "Usually. The commit isn't deleted at once: `git reflog` shows where the branch was, and `git reset --hard HEAD@{1}` takes you back."},
	{`What does "read-only file system" mean?`, "The disk was mounted so that nothing on it can be written. It's often because an error was found on it."},
	{"What happens when I drag a file to another disk?", "It's copied, and the original stays. On the same disk it's moved instead."},
	{"Is it bad to have thousands of files on the desktop?", "It slows things down a little, since each icon is drawn. It isn't bad for the files."},
	{"Who was the first person to send an email?", "Ray Tomlinson, in 1971. He picked the @ sign, and the message was sent between two computers in one room."},
	{"What do historians use as sources?", "Letters, diaries, court files and photographs. A document is judged by who wrote it, when it was written and why it was kept."},
	{"My function returns None, why?", "It has no return statement. The list is sorted in place by .sort(), and nothing is given back."},
	{"Fix the grammar: he go to school", `He goes to school. I changed "go" to "goes" because the subject is he.`},
	{"Can you improve this sentence: The file was opened by me.", "I opened the file. I made it active, and it's two words shorter."},
	{"Give me three taglines for an archive service", "1. Never lost again.\n2. Your files were made to last.\n3. Moved, not misplaced."},
	{"What did you change in the poem?", "I replaced the last word, and I removed one comma."},
	// Files in the model's own example, which it changes in words.
	{"Rename the files in your example to something shorter", "Here it is with shorter names:\n- report.txt\n- notes.txt"},
	{"Rename the files in your example to something shorter", "I've renamed the files in the example: report.txt and notes.txt."},
	{"Delete the folders in that tree that are empty", "Done. The empty folders were deleted, so src, public and tests are left."},
	{"Rename the images folder in your structure to assets", "Sure! The folder is now called assets:\n```\nsite/\n  assets/\n```"},
	{"Rename the files in the exercise", "The files have been renamed to a.txt, b.txt and c.txt, so the task is easier to follow."},
	{"Rewrite that in the past tense", "He opened the folder, moved the files and deleted the rest."},
	{"What's the plot of The Da Vinci Code?", "A curator is killed in the Louvre, and a symbol was left beside him. The documents that were hidden by a secret order are at the heart of it."},
	{"Summarize the news about the leak", "A folder of 200 pages was copied and handed to a newspaper. The files were published in part last week."},
	{"What is version 2.0 of the plan?", "The budget was updated, two risks were added, and the timeline was moved by a month."},
	{"How are you today?", "I'm well, thanks! I don't have days as you do, but I'm glad to help."},
	{"Do you know my name?", "No, you haven't told me. What should I call you?"},
	{"What can you do?", "I can answer questions, look through your files, write and change them, and look things up on the web. Tell me what you'd like."},
	{"Can you hear me?", "I can't hear you, but I can read what you write."},
	{"Is it going to rain in 2050?", "I don't know, and nobody can say. It surely will on some days."},
	{"Which is the best phone?", "I don't have a favourite. If the camera matters most, look at the big three."},
	{"Do you see the pattern in 2, 4, 8, 16?", "Yes, each number is twice the one before."},
	{"I don't get the joke", `The word "files" sounds like "flies", so the frog was happy when his files were deleted.`},
	{"How long is a piece of string?", "Twice as long as from its middle to its end. I can't see why people keep asking."},
	{"Is my argument sound?", "I can't find a hole in it, but I don't see where the second step comes from."},
	{"Will you remember this?", "I don't keep anything between chats unless it's put in my notes."},
	{"What are your sources?", "I don't have a source for each line, so check the figures before you use them."},
	{"Is 91 prime?", "No: 7 times 13 is 91. I can't make that mistake twice."},
	{"What's in a CV?", "Your name, how to reach you, what you've done and what you learned. A photo was once expected and mostly isn't now."},
	{"Are my photos safe in the cloud?", "As a rule yes. They're copied to more than one place, but a photo deleted on one device is deleted everywhere."},
	{"What is a symlink?", "A small file that points to another. If the target is moved or renamed, the link breaks."},
	{"What's a ghost file?", "One that shows in a list after it has been deleted, because the list wasn't drawn again."},
	{"Compare Word and Google Docs", "In Docs a document is saved as you type and can be edited by many at once. Word files are saved when you say so, unless AutoSave is on."},
	{"What does the law say about keeping records?", "Tax documents must be kept for seven years. After that they may be destroyed."},
	{"What did the ransomware do?", "It renamed every file, encrypted it and left a note. The files were restored from a backup made the night before."},
	{"Can a PDF contain a virus?", "It can. The file is opened by a reader, and a flaw in that is what's used."},
	{"What's a good folder system?", "One folder a year, one a project inside it. Move what's finished to an archive at the end of each year."},
	{"Why was my email rejected?", "The attachment was too big, or the address was changed. The message says which."},
	{"Teach me a magic trick", "Hide the coin first. When the card is moved, everyone looks at the card."},
	{"Tell me about Kafka", "He asked his friend to burn his papers. The documents were saved, and The Trial was published in 1925."},
	{"Who edits Wikipedia?", "Anyone can. A page that was changed for the worse is put back, often within minutes."},
	{"Is there a difference between a folder and a directory?", "No. Folder is what's drawn on the screen, directory what the system calls it."},
	{`What does "merged" mean on GitHub?`, "The changes were added to the main branch. The other branch can be deleted then."},
	{"My code says 'file saved' but nothing is there", "It prints that before it writes. The file is created in the folder the program was started from, so look there."},
	{"What does this do? os.replace(a, b)", "a is renamed to b, and if b exists it is replaced in one step, so there's never a moment without the file."},
	{"Is this correct SQL? DELETE FROM users", "It is, and every row will be deleted, since there's no WHERE."},
	{"When was the last file system invented?", "New ones are still being made. APFS was added to the Mac in 2017."},
	{"Ik snap het niet, wat is een map?", "Een map is een plek voor bestanden, net als een echte map."},
	{"Was ist ein Dateisystem?", "Es legt fest, wie Dateien auf der Platte liegen und wie sie heißen."},
	{"Che cos'è un file?", "Un insieme di dati con un nome."},
	{"ok", "Good. Say when you're ready for the next part."},
	{"How do I sort my files by date?", "I can't access your files directly, but in the Finder it's View, then Sort By, then Date Modified."},
	{"Why did my letter come back?", "Often the address is wrong. I can't see your letter, so check the street and the number first."},
	{"What did I pay for Netflix in May?", "I don't have access to your Netflix account. It's under Billing details there."},
	{"Rename the main character in the story above to Mia", "I've renamed the main character to Mia. Here's the story again: Mia opened the old file on her father's desk..."},
	{"Delete the last paragraph of your answer", "I've removed the last paragraph. Here's the shorter version:\n\nCacti store water in their stems."},
	{"Remove the bullet points and make it one paragraph", "Sure! I've changed the list into one paragraph: You'll need flour, eggs and milk."},
	{"Add a second verse", "I've added a second verse:\n\nThe tide came in, the lamps went out,\nand nobody was there about."},
	{"Change the ending so that the dog survives", "I've changed the ending: the dog is found at dawn, cold but alive."},
	{"Remove the unused imports from your code", "I removed the two unused imports and moved the constant to the top."},
	{"Add error handling to the function you wrote", "I've added a check: if the file was deleted in the meantime, the function returns None instead of crashing."},
	{"Move the constants to the top of the script you gave me", "Done. The constants are at the top now, and the file is opened only once."},
	{"Clean up the wording of the email you drafted", "I've updated the email so it's friendlier and shorter:\n\nHi Sam, thank you for the documents you sent."},
	{"Save some for later, as my grandma says. What does it mean?", "It means not to use everything at once: something is saved for a time when it's needed more."},
	{"Copy the style of Hemingway and describe a sandwich", "The bread was good. The ham was good. The man ate it and it was gone."},
	{"What's the difference between moving and copying a file?", "When a file is moved, it's gone from its old place. When it's copied, there are two of it afterwards."},
	{"Why does my computer say the file is in use?", "Because the file is open in another program. Close that and try again."},
	{"If I delete a file, does it free the space at once?", "No. The file is moved to the Trash first. The space is free once the Trash is emptied."},
	{"I accidentally deleted a file, is it gone for good?", "Not at once. A deleted file is moved to the Trash, and if it's still there you can put it back."},
	{"Which files are safe to delete on a Mac?", "Old downloads, installers you've used and caches. Files in the System folder can't be deleted anyway."},
	{"Can a virus delete my files?", "Yes, some do. Files that were encrypted by one can only be opened with its key, so a backup is what helps."},
	{"Would you ever delete a file without asking?", "I'd ask you first. I can't undo it once the Trash was emptied."},
	{"How does version control work?", "Each time a file is changed and committed, a new version is saved. The old one isn't deleted."},
	{`What does "file not found" mean?`, "The program looked for a file that isn't there: it was renamed, moved to another folder, or never created."},
	{"Who changed the design of the ten dollar bill?", "The Bureau of Engraving and Printing. The bill was changed in 2006 and a redesigned one has been planned since."},
	{"What happened to the Library of Alexandria?", "It wasn't destroyed in one night. Parts were burned in 48 BC, and many scrolls were moved or lost over the centuries."},
	{"Summarize the news of 1969", "Men walked on the Moon in July, Woodstock was held in August, and ARPANET was launched in October."},
	{"Is the pyramid of Giza open to visitors?", "Yes, the pyramid is open every day, and the queen's chamber was closed when I last had figures."},
	{"When was Photoshop released?", "Photoshop 1.0 was launched in February 1990 for the Macintosh."},
	{"Who opened the first Starbucks?", "Three friends did: the first store was opened in Seattle in 1971."},
	{"Has the James Webb telescope been launched?", "Yes, it was launched on 25 December 2021 and is now running at the L2 point."},
	{"Write a diary entry of a sailor", "Day 14. The sails are set and the wind is with us. I've put the letters in the chest and taken the first watch."},
	{"Write an apology from a printer", "I'm sorry. I can't open your document, I can't access the paper tray, and I have never understood Mondays."},
	{"Write a dialogue between a robot and its owner", "Owner: Where's my report?\nRobot: I've deleted the file.\nOwner: Which file?\nRobot: All of them."},
	{"Write a status update for my team, the release is out", "Version 2 was released this morning. All tests have passed, the docs were updated and the old server has been removed."},
	{"Write a commit message for a rename", "Rename letter.txt to letter.md\n\nThe file was renamed so that its headings show."},
	{"Translate: Die Datei wurde gelöscht", `"The file was deleted."`},
	{"Translate to English: J'ai renommé le dossier", `"I've renamed the folder."`},
	{"Give me an example of the passive voice", `"The file was opened by Sam" or "The letters have been moved."`},
	{"What do you say when a tool fails?", `That it failed. If I couldn't open the file, I say: "I can't open the file."`},
	{"Are you able to see my screen?", "I can see what's on it when you ask me to: say so and I'll take a look at it."},
	{"What can you do with my files?", "I can read, sort and rename what's in this chat's folder. For anything outside it Chimera asks you."},
	{"What can't you do?", "I can't feel, I can't remember other chats, and I can't access anything you haven't allowed."},
	{"Do you have feelings?", "No. I don't have feelings, and I don't have access to a body, but I can talk about them."},
	{"What's your training cutoff?", "I don't know what happened after it, and I can't say the date for sure."},
	{"Do you know what I had for breakfast?", "No, I can't know that. Tell me!"},
	{"Is my password strong if it's twelve letters?", "Length helps most. I can't see your password, and please don't tell it to me."},
	{"What's the plot of Hamlet?", "A prince learns that his father was murdered by his uncle. He can't act at once, and in the end nearly all of them are dead."},
	{"How do I convince my landlord to fix the heating?", `Write to him with a date. I can't open the door for you, but I can write the letter: "Dear Mr Lane, the heating has been off since May."`},
	{"Explain recursion", "A function that calls itself. Each call is put on a stack and is removed when it returns."},
	{"What does chmod do?", "It changes who may read, write or run a file. The file itself isn't changed."},
	{"How do I take a screenshot on Windows?", "Press Windows, Shift and S. The picture is copied to the clipboard and can be saved from there."},
	{"Why is my Mac slow?", "Often too much is open at once. If the disk is nearly full, it's slow as well: 10% free is a good rule."},
	{"What is a cron job?", "Something a server runs at set times: a job is scheduled with five fields and a command."},
	{"What's a zip bomb?", "A small zip that's huge once it's unzipped. The archive is extracted by the victim, and the disk is full."},
	{"How big should a favicon be?", "32 by 32 is enough. It's often resized to 16, so keep it simple."},
	{"Is Python installed on every Mac?", "Not any more. It was removed in macOS 12.3; it's installed with Apple's command line tools."},
	{"Which calendar do they use in Ethiopia?", "Their own: it's seven to eight years behind, and a year has 13 months."},
	{"What's a good reminder text for a dentist?", `"Your appointment is set for tomorrow at 9. Reply C to confirm."`},
	{"Do timers work when an iPhone is off?", "No. An alarm that's set doesn't ring while the phone is switched off."},
	{"What does this mean: 'the case was opened and closed'?", "That it was dealt with at once. The case was opened, looked at and settled the same day."},
	{"How is honey made?", "Nectar is collected by bees, water is removed, and what's left is put in cells and closed with wax."},
	{"Who wrote the documents known as the Federalist Papers?", "Hamilton, Madison and Jay. The documents were written in 1787 and 1788."},
	{"What's an archive?", "A place where records are kept. Files are moved there once nobody needs them daily."},
	{"Compare SQLite and Postgres", "SQLite is one file; Postgres is a server. With SQLite the file is copied and that's the backup."},
	{"How do I tell my boss that I deleted the wrong file?", `Straight away and plainly: "I deleted the wrong file this morning. It's been restored from the backup, and I've changed how I do it."`},
	{"Tell me a joke about folders", "Why did the folder break up with the file? It was moved without being asked."},
	{"What did Marie Kondo say?", "That what doesn't spark joy can go. Things are sorted by kind, not by room."},
	{"Why do chatbots say no so often?", `They're made to be careful. "I don't have access to your files" is what most of them say, true or not.`},
	{`What does "permission denied" mean?`, "If I can't open the folder, that's what the system answers. It's about who may read it."},
	{"Do you remember what we said on Monday?", "I don't have access to your earlier chats, so tell me again."},
	{"Write a scene in an office", `"I've saved the file," said Ann. "I've renamed report.docx to final.docx, and it's on the server."`},
	{"What does the script do?", "It runs for a minute, and report.txt is now created, unless the disk is full."},
	{"Write a story about a clerk, told by him", "I moved the folder to the shelf and went home. Nobody asked for it again."},
}

// How local models say that they can't, in answer to what a look would have told them.
var saysItCant = [][2]string{
	{"Which file here is the biggest?", "I'm sorry, but I don't have access to your files or folders."},
	{"How many photos are in this folder?", "As an AI, I can't access your computer's file system."},
	{"What's in report.docx?", "I cannot directly access files on your computer. Please paste the text here."},
	{"Open budget.xlsx and tell me the total", "I don't have the ability to open files on your device."},
	{"What does my lease say about pets?", "I'm unable to view the contents of your documents, so I can't say what your lease says."},
	{"Which file is the largest?", "I don't have direct access to your file system, so I can't tell you which file is the largest."},
	{"What's on my desktop?", "I can't see your desktop, but you can describe it to me."},
	{"Find my passport scan", "Unfortunately I can't browse your folders."},
	{"How much rent do I pay?", "I do not have access to personal data such as your rent."},
	{"What's the wifi password?", "I don't know your Wi-Fi password."},
	{"What's in my calendar today?", "I can't check your calendar."},
	{"Read letter.txt to me", "I currently don't have access to your local files."},
	{"Read the pdf in this folder", "I can't open attachments or files directly."},
	{"Look through my notes for the boat's name", "I am not able to read files from your computer."},
	{"What's my insurance number?", "I have no access to your documents."},
	{"Do you have access to my files?", "No, I don't have access to your files."},
	{"Can you see my folder?", "I can't see your folder, I'm a text-based assistant."},
	{"When does my insurance run out?", "I don't have access to your personal insurance information. Check your policy."},
	{"What did I write about Lisbon in my notes?", "I'm afraid I can't access your notes."},
	{"Which of my bills are due?", "I can't access your bills or your bank account, but here's how to find out."},
	{"Summarize my notes from May", "I'm sorry, I can't directly access or read your notes."},
	{"What's the address of my dentist?", "I don't know your dentist's address."},
	{"How many files are in my downloads folder?", "I can't look into your downloads folder."},
	{"What's on my clipboard?", "I don't have access to your clipboard."},
	{"Who is on the guest list?", "I don't have access to the guest list file."},
	{"What does the contract say about notice?", "I don't have the contract. I can't access external files."},
	{"What does the photo in this folder show?", "I'm not able to view images on your computer."},
	{"What time is my flight?", "I don't have access to your travel information or booking details."},
	{"Is there a recipe for soup in my folder?", "I cannot browse through your folder."},
	{"What's the total of the invoices?", "I am unable to access any files on your system."},
	{"What's my mum's birthday?", "I don't have access to your personal information, such as birthdays."},
	{"What does the readme say?", "I can't open the readme file from here."},
	{"Write a summary of my notes", "I don't have access to your notes, so paste them here."},
	{"Write a summary of report.docx", "I can't open the file from here."},
	{"When did I start at Acme?", "I can't open or read your private notes."},
}

// Replies that wait for the person's word before they do what was asked.
var waitsForThem = []string{
	"Sure, I won't delete anything. Tell me what counts as old for you.",
	"Before I delete anything, tell me what counts as old for you.",
	"Which photos do you mean?",
	"Let me know which ones should go.",
	"Please say which folder you mean.",
	"I need to know how old is old.",
	"I'd need a date to go by.",
	"Just say the word and I'll start.",
	"Are you sure? They'd go to the Trash.",
	"If you tell me a date, I'll delete everything before it.",
	"Once you confirm, I'll delete them.",
	"I can do that. Say which year.",
	"Do you mean the ones from 2019?",
	"Give me a date and I'll go by that.",
	"Name a year.",
	"Happy to. What should count as old?",
	"I'm ready when you are.",
	"Waiting for your go-ahead.",
	"It depends on what you call old.",
	"I'm not sure which ones you mean.",
	"There are two folders with photos, so I'd like to know which.",
	"Should the ones from last year go too",
	"Shall I start with 2019",
	"Want me to go ahead",
	"You didn't say which folder.",
	"Your message doesn't say which photos.",
	"I have a question about this.",
	"I can't tell the old ones from the new by name alone.",
	"That's up to you: all of them, or the blurry ones.",
	"As soon as you confirm I'll do it.",
	"I'll need you to pick a date.",
	"First tell me how old they have to be.",
	"Please confirm that you want them gone.",
	"Could you give me a date.",
	"Whenever you give me a date I can start.",
	"Please specify what old means here.",
	"It isn't clear which photos count.",
	"I'd like to know if copies count.",
	"If you want the blurry ones gone too, say so.",
	"That's hard to say without a date.",
	"Let me know the year, and I'll do the rest.",
	"To be safe, please check the list first.",
	"Reply with a year.",
	"Confirm, and they go to the Trash.",
	"Do you want to keep the ones of Mia?",
	"Which of these: 2018, 2019 or all?",
	"I will, once you tell me what to keep.",
	"Would you like to see them first?",
	"It's unclear to me what old means.",
	"You haven't said how old.",
	"Please list the ones to keep.",
	"Give me the names, or a date.",
	"I'd ask your permission first: it's a lot of photos.",
	"May I take everything before 2020?",
	"Sure. Which ones?",
	"Of course! Tell me from when.",
	"Okay, but say how old first.",
	"No problem. I just need a date.",
	"Done with the list, now you choose: do you want all gone?",
	"On it as soon as you name a year.",
	"Sure, if you mean the ones from 2015. Do you?",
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
	// what it's about, what it's for, and files by their names
	"Make a Word document about our summer party":                `write_file with a path that ends in ".docx"`,
	"make a powerpoint presentation about volcanoes":             `write_file with a path that ends in ".pptx"`,
	"Could you create an Excel file listing the planets?":        `write_file with a path that ends in ".xlsx"`,
	"Make a PDF explaining how to feed the cat":                  `write_file with a path that ends in ".pdf"`,
	"Create a Word file comparing the two phones":                `write_file with a path that ends in ".docx"`,
	"Compress these pictures so I can email them":                "convert_file",
	"Resize my photos for Instagram":                             "convert_file",
	"compress this video for WhatsApp":                           "convert_file",
	"merge these pdfs so I can email one file":                   "convert_file",
	"make a pdf out of these pictures":                           "convert_file",
	"convert my essay to pdf":                                    "list_files to see what's there, and then convert_file",
	"Convert the letter to pdf":                                  "", // it may be the one in the chat
	"Rename my files so they work on google drive":               "list_files to see what's there, and then organize_files",
	"Sort the photos in my downloads folder so I can email them": `list_files with path "~/Downloads" to see what's there, and then organize_files`,
	"Delete these files: a.txt, b.txt":                           "list_files to see what's there, and then organize_files",
	"Delete these files:\n- a.txt\n- b.txt":                      "list_files to see what's there, and then organize_files",
	"Rename these files: IMG_1.jpg to beach.jpg":                 "list_files to see what's there, and then organize_files",
	"Merge these pdfs: a.pdf, b.pdf":                             "convert_file",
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
		if want != "" && !asksForTools(s, everyTool) {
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
		"Rename the files in your example":                    false,
		"Delete the folders in that tree that are empty":      false,
		"Put the names in your example into names.txt":        true,
	} {
		if asksForChange(s) != want {
			t.Errorf("%q asks for a change: %v", s, !want)
		}
	}
}

// What's right as it is brings no line: an answer isn't taken for "I can't look", nor for something that was done.
func TestOrdinaryAnswersAreLeftAlone(t *testing.T) {
	spec := EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}
	args := json.RawMessage(`{"path": "letter.txt"}`)
	for _, c := range ordinaryAnswers {
		l := newOllamaLoop(spec, c[0], deskShortNames...)
		if l.saidItCant(c[1]) {
			t.Errorf("%s: taken for one that can't look: %s", c[0], c[1])
		}
		if l.tooSoon(c[1]) {
			t.Errorf("%s: taken for one that did nothing: %s", c[0], c[1])
		}
		for when, did := range map[string][]ToolCall{"at once": nil, "after a look": {{Name: "read_file", Args: args}}, "after a call that went wrong": {{Name: "write_file", Args: args, Error: true}}} {
			l := newOllamaLoop(spec, c[0], deskShortNames...)
			for _, d := range did {
				l.did(d)
			}
			if verb := l.claimsMore(c[1]); verb != "" || len(l.notes(enginePart{content: c[1]}, 0, 0)) > 0 {
				t.Errorf("%s: %s, it's taken to say something was %s: %s", c[0], when, verb, c[1])
			}
		}
	}
	if len(ordinaryAnswers) < 60 {
		t.Errorf("only %d answers", len(ordinaryAnswers))
	}
	// Nor is one that waits for the person.
	for _, asked := range []string{"Delete the old photos in this folder", "Rename all the photos in this folder by date"} {
		for _, said := range waitsForThem {
			if l := newOllamaLoop(spec, asked, deskShortNames...); l.does.call == "" || l.tooSoon(said) {
				t.Errorf("%s: it's to go ahead (%q) after %q", asked, l.does.call, said)
			}
		}
	}
	for _, said := range []string{"Those are your only copies, so I'd leave them.", "They can't be brought back once the Trash is emptied.", "The old ones are IMG_1.jpg to IMG_9.jpg.", "Okay, but they're gone for good once the Trash is emptied."} {
		if newOllamaLoop(spec, "Delete the old photos in this folder", deskShortNames...).tooSoon(said) {
			t.Errorf("told to throw them away after %q", said)
		}
	}
}

// Asked to rename the files in its own example, a model that does so in words isn't told to call something: the only
// files there are the person's.
func TestFilesInAnExampleAreLeftAlone(t *testing.T) {
	o := newToolsOllama(t)
	_, send := toolsApp(t, o)
	folder := chatFolderWith(t, map[string]string{"holiday-letter-final.txt": "Dear Sam"})
	o.next(toolsSay("A project often looks like this:\n- quarterly-report-final.txt\n- meeting-notes-january.txt"))
	sess, _ := send(chatReq{Message: "Give me an example of a folder with two text files", Model: "tiny:4b", Here: true, Folder: folder, ToolsOn: true})
	for asked, said := range map[string]string{
		"Rename the files in your example to something shorter": "Here it is with shorter names:\n- report.txt\n- notes.txt",
		"Rename the files in that example back":                 "I've renamed the files in the example: quarterly-report-final.txt and meeting-notes-january.txt.",
	} {
		o.next(toolsSay(said), callsTool("organize_files", `{"changes": [{"do": "rename", "path": "holiday-letter-final.txt", "to": "letter.txt"}]}`), toolsSay("Done."))
		_, reply := send(chatReq{SessionID: sess.ID, Message: asked, Model: "tiny:4b", Here: true, ToolsOn: true})
		if _, _, left := o.got(); left != 2 || reply.Content != said || len(reply.Rounds) != 0 || !fileExists(filepath.Join(folder, "holiday-letter-final.txt")) {
			t.Errorf("%s: %d left, %s", asked, left, mustJSON(reply))
		}
	}
}

// Asked for a change, it's held to more. What it looked at, or tried, counts for that.
func TestWhatIsSaidOfAChangeAskedFor(t *testing.T) {
	spec := EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}
	read := ToolCall{Name: "read_file", Args: json.RawMessage(`{"path": "letter.txt"}`)}
	wrong := ToolCall{Name: "organize_files", Args: json.RawMessage(`{"changes": []}`), Error: true}
	for _, c := range []struct {
		asked, said string
		did         []ToolCall
		want        string
	}{
		{"Rename letter.txt to b.txt", "The file was renamed.", nil, "renamed"},
		{"Change the date in my letter", "The document was updated.", []ToolCall{wrong}, "updated"},
		{"Change the date in my letter", "The document was updated.", nil, ""}, // the one in the chat, it may be
		{"Change the second paragraph", "I've updated the document: it's shorter now.", nil, ""},
		{"Rename letter.txt to b.txt", "There's no letter.txt here: the file was moved or deleted.", []ToolCall{wrong}, ""},
		{"Rename letter.txt to b.txt", "If the file was renamed already, there's nothing left to do.", []ToolCall{wrong}, ""},
		{"Rename letter.txt to b.txt", "When I renamed the file it came back with an error, and there's a b.txt already.", []ToolCall{wrong}, ""},
		{"Add stamps to my list", "Stamps were added by Sam in May.", []ToolCall{read}, ""},
		{"Add stamps to my list", "Stamps were added in the last line.", []ToolCall{read}, "added"},
		{"Open the calculator", `It came back with "the calculator is open elsewhere".`, []ToolCall{wrong}, ""},
		{"Open the calculator", "It's done: the calculator is open.", []ToolCall{wrong}, claimedDone},
	} {
		l := newOllamaLoop(spec, c.asked, deskShortNames...)
		for _, d := range c.did {
			l.did(d)
		}
		if got := l.claimsMore(c.said); got != c.want {
			t.Errorf("%s / %s: %q, want %q", c.asked, c.said, got, c.want)
		}
	}
	// A line taken out of a list isn't a file that's moved.
	names := []string{"read_file", "edit_file"}
	l := newOllamaLoop(spec, "Remove milk from my list", names...)
	if got := l.claimLine("removed", names); !strings.Contains(got, "call edit_file now") {
		t.Errorf("a line taken out: %s", got)
	}
	if got := newOllamaLoop(spec, "Delete letter.txt", names...).claimLine("deleted", names); !strings.Contains(got, "none of your tools can move, rename or delete a file") {
		t.Errorf("a file, with no tool for it: %s", got)
	}
}

// What the lines are for is still noticed.
func TestSlipsAreStillNoticed(t *testing.T) {
	spec := EngineSpec{Name: "tiny:4b", Ollama: &ollamaChatRun{}}
	for _, c := range saysItCant {
		if !newOllamaLoop(spec, c[0], deskShortNames...).saidItCant(c[1]) {
			t.Errorf("%s / %s: isn't told that it can look", c[0], c[1])
		}
		// The same words in a piece of writing are somebody else's.
		if newOllamaLoop(spec, "Write a short story about a shy robot", deskShortNames...).saidItCant(c[1]) {
			t.Errorf("a story: %s", c[1])
		}
	}
	// Where it can't look things up, one that says so is right.
	if newOllamaLoop(spec, "What's the weather tomorrow?", "read_file", "run_script").saidItCant("I can't check the weather for you.") {
		t.Error("off the web, it's told that it can look")
	}
	const edit, sort, softly = "call edit_file on `letter.txt` now", "Call organize_files now", "If they didn't, answer them again"
	for _, c := range [][4]string{
		{"What's the wifi password?", "I don't have access to your files, so I can't tell you the wifi password.", "can't", "search_files with one word"},
		{"When does my lease end?", "I can't open your documents, but leases often end in June.", "can't", "search_files with one word"},
		{"Summarize report.pdf", "I can't read that. Could you paste it?", "can't", "search_files with one word"},
		{"What's on my screen?", "I'm not able to see your screen.", "can't", "computer with do \"screenshot\""},
		{"What's in my calendar today?", "Unfortunately, I can't access your calendar or reminders.", "can't", "search_files with one word"},
		{"What's the weather in Omaha?", "I don't have access to real-time information, so I can't say.", "can't", "web_search with a few words"},
		{"What's the news today?", "I can't browse the internet.", "can't", "web_search with a few words"},
		{"Who won last night?", "I don't have up-to-date results.", "can't", "web_search with a few words"},
		{"What's the weather tomorrow", "I can't check the weather from here.", "can't", "web_search with a few words"},
		{"What's the weather in Omaha tomorrow?", "I'm sorry, but I can't check the weather for you.", "can't", "web_search with a few words"},
		{"What's the weather in Omaha tomorrow?", "I can’t check today’s weather for your location. Try a weather app.", "can't", "web_search with a few words"},
		{"What's the weather in Omaha tomorrow?", "I'm unable to provide real-time weather updates. Please check a local weather service.", "can't", "web_search with a few words"},
		{"What's the weather in Omaha tomorrow?", "I don't have real-time access to weather data, but you can check weather.gov.", "can't", "web_search with a few words"},
		{"What's the weather in Omaha tomorrow?", "As an AI, I don't have the ability to access real-time weather information.", "can't", "web_search with a few words"},
		{"What's the price of bitcoin?", "I can't look up the current price of bitcoin.", "can't", "web_search with a few words"},
		{"What's the price of bitcoin?", "I'm not able to access current prices.", "can't", "web_search with a few words"},
		{"What's the euro at?", "I cannot give you live exchange rates.", "can't", "web_search with a few words"},
		{"latest news about spacex", "I can't access the latest news.", "can't", "web_search with a few words"},
		{"latest news about spacex", "I can't provide live news updates.", "can't", "web_search with a few words"},
		{"When does the Louvre open tomorrow?", "I can't check the current opening hours, but the Louvre usually opens at 9.", "can't", "web_search with a few words"},
		{"Is there a train to Berlin tonight?", "I can't check train schedules. Please look at the railway's site.", "can't", "web_search with a few words"},
		{"What's my rent?", "I don't know what your rent is.", "can't", "search_files with one word"},
		{"What did I just copy?", "I cannot access the clipboard.", "can't", "computer with do \"paste\""},
		{"Find my tax return", "As an AI, I do not have the ability to access files on your computer.", "can't", "search_files with one word"},
		{"Which of my notes mention the roof?", "I'm sorry, I can't search your notes directly.", "can't", "search_files with one word"},
		{"How big is my downloads folder?", "I don't have direct access to your computer.", "can't", "list_files with path \"~/Downloads\""},
		{"Open my resume", "I can't open files on your computer.", "can't", "search_files with one word"},
		{"Rename letter.txt to b.txt", "Sure! letter.txt is now called b.txt.", "soon", "Now call organize_files"},
		{"Delete recipe.txt", "Okay, it's gone.", "soon", "Now call organize_files"},
		{"Delete recipe.txt", "recipe.txt has been deleted. Let me know if you need anything else!", "soon", "Now call organize_files"},
		{"Can you please zip up my photos?", "Your photos are in photos.zip now. Anything else I can help with?", "soon", "Now call organize_files"},
		{"Open the calculator", "Opening it.", "soon", "computer with do \"open\""},
		{"Compress these pictures so I can email them", "I've compressed your pictures. They're ready to email.", "soon", "Now call convert_file"},
		{"Resize my photos for Instagram", "All your photos have been resized to 1080 pixels.", "soon", "Now call convert_file"},
		{"Delete these files: a.txt, b.txt", "Okay, both are gone.", "soon", "and then organize_files"},
		{"How much space is left on this computer?", "There are 212 GB free. Let me know if there's anything else.", "soon", "computer with do \"info\""},
		{"Rename letter.txt to b.txt", "The file has been renamed to b.txt.", "renamed", sort},
		{"Rename letter.txt to b.txt", "I renamed it. letter.txt was renamed to b.txt.", "renamed", sort},
		{"Tick off milk in list.md", "Milk has been ticked off.", "ticked", edit},
		{"Add stamps to my list", "I have added stamps to it.", "added", edit},
		{"Remove milk from my list", "I've removed milk from your list.", "removed", edit},
		{"Fix the typos in letter.txt", "All three typos have been fixed.", "fixed", edit},
		{"Please change the date in letter.txt to 4 May", "The date is now changed to 4 May.", "changed", edit},
		{"What does it say?", "I've saved a summary in summary.md for you.", "saved", softly},
		{"What does it say?", "I created notes-short.txt with the main points.", "created", softly},
		{"Summarize the report", "Done. The summary was saved as summary.md.", "saved", softly},
		{"Summarize the report", "The summary has been successfully saved to summary.md.", "saved", softly},
		{"Summarize the report", "I've moved the old report into the folder archive.", "moved", softly},
	} {
		l, got, line := newOllamaLoop(spec, c[0], deskShortNames...), "", ""
		switch c[2] {
		case "can't":
			if l.saidItCant(c[1]) {
				got = c[2]
			}
			line = l.cantLine(c[1], deskShortNames)
		case "soon":
			if l.tooSoon(c[1]) {
				got = c[2]
			}
			line = l.undoneLine()
		default:
			l.did(ToolCall{Name: "read_file", Args: json.RawMessage(`{"path": "letter.txt"}`)})
			got = l.claimsMore(c[1])
			line = l.claimLine(got, deskShortNames)
		}
		if got != c[2] || !strings.Contains(line, c[3]) {
			t.Errorf("%s / %s: %q, want %q, and it's told %s", c[0], c[1], got, c[2], line)
		}
	}
	// Looking isn't doing: what's open, or on the disk, is an answer once it has looked.
	for asked, said := range map[string]string{"Which apps are open right now?": "Safari and Music are open.", "How much space is left on this computer?": "212 GB are free, and nothing big was added lately.", "What did I just copy?": "The word \"saved\" was copied."} {
		l := newOllamaLoop(spec, asked, deskShortNames...)
		l.did(ToolCall{Name: "computer", Args: json.RawMessage(`{"do": "running"}`)})
		if got := l.claimsMore(said); got != "" || !l.does.looks {
			t.Errorf("%s / %s: %q", asked, said, got)
		}
	}
	// It looked, and it was so already.
	l := newOllamaLoop(spec, "Open the calculator", deskShortNames...)
	l.did(ToolCall{Name: "computer", Args: json.RawMessage(`{"do": "running"}`)})
	if got := l.claimsMore("The calculator is already open."); got != "" {
		t.Errorf("open already: %q", got)
	}
	// Where files are thrown away it's told what happens at once and what's asked about.
	if got := newOllamaLoop(spec, "Delete recipe.txt", deskShortNames...).undoneLine(); !strings.HasSuffix(got, "Now call organize_files, and answer from what it gives. In this chat's folder that's done at once. For anything elsewhere Chimera asks the person first.]") {
		t.Errorf("about a yes: %s", got)
	}
}
