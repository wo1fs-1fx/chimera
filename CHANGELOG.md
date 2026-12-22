# What's new

Newest first. Dates are given where the project's history records them. Every release has its downloads on the [Releases page](https://github.com/wo1fs-1fx/chimera/releases).

| Version | Released | What changed, in a line |
|---|---|---|
| **1.2.0** | Dec 20, 2026 | Two Macs run one model, 3D models edited by hand, a visual memory, PDFs, networks that travel |
| **1.1.0** | Dec 5, 2026 | Web search, pictures, phones, edits to pages, room for long replies, Linux and new Heads |
| **0.10.0** | Nov 30, 2026 | Skills for games, apps and websites, 3D models for games, your documents, a simpler chat |
| **0.9.0** | Nov 9, 2026 | Engines (models outside Ollama), a new chat page, files and 3D turntables |
| **0.8.0** | Nov 1, 2026 | Long tasks spread across computers, scripts repaired, scene and render checked |
| **0.7.0** | Oct 30, 2026 | Hydra 1.0 helper model, script checks, Make a Head without code |
| **0.6.1** | Oct 25, 2026 | Heads run entirely on the computer that hosts them |
| **0.6.0** | Oct 24, 2026 | Heads: tools the whole pool can call; Quit really quits |
| **0.5.0** | | Plugins, later renamed Heads: the first tools the pool could call |
| **0.4.1** | | A new version replaces the running one; two hosts become one pool |
| **0.4.0** | | One open pool that anyone, on any network, joins automatically |
| **0.3.0** | | Auto-join on Wi-Fi, Keep going until done, your devices pitch in, Add to Dock |
| **0.2.0** | | Models tab, context limits, long tasks (Hydra), ratings and the library |

### Not released yet

- **See how busy each computer is.** The **Network** page shows how hard every computer's graphics and processor are working, as two numbers beside its name, each with a small icon that fills up with it and turns orange past 65% and red past 75%. New work goes to a free computer before one that's busy with a game or a render ([how](docs/guide.md#using-chimera)). Every computer needs this version to show its numbers.
- **Icons in blocks.** The glowing dots, thin line icons and smooth spinners are pixel drawings now, in one 8-bit set, and loading bars are made of the same blocks. Laptops and desktops each have an icon. Each state of a light has its own shape, so it reads without its color. A chat being summed up, two Macs joined by a cable and a picture on its way have small animations of their own, and everything holds still when your system asks for less motion.
- **An engine uses the pages it makes.** `check_page` used to open a page and take its picture. Now it can click, type, hold keys, drag and turn the mouse first, and open the page at a phone's size, so an engine can press its own Start button, play its game, send its form and see whether the page fits a phone. Each step says what came of it, down to the button that does nothing and the script error a click brought. A page that opens a dialog no longer holds the check.
- **Reviews from your other computers come back.** A job that thinks gets room for it. One that uses that up without answering is asked to answer from the thinking it did, where it used to come back empty and be started over. An engine also gets each job's answer as soon as it's there, not when the last one is done.
- **An idle engine gives way.** On a computer with a graphics card of its own, an engine the network left running kept the card for up to 20 minutes. Now it stops as soon as other work needs the card: another engine, an Ollama model, or a picture or 3D tool. On a Mac, where it holds memory rather than a card, it stops when a picture or 3D tool, or a model, has too little left. One you're using yourself still has it to itself.
- **A slow computer no longer holds up a game's models.** When a picture or 3D shape takes far too long on one computer, another with nothing to do makes it too, and the first one done counts. A computer that couldn't make something says so on its row in the **Helpers** panel, with why.
- **Each helper has its own color, and a small screen.** The calls that give your other computers work, their answers and the **Helpers** panel take a color per computer (and per model, when one computer runs two), which stays the same when another computer joins, and what this computer thinks is outlined in blue. The panel has a row per job: the computer's icon, who does it and with which model, what it's doing, how long it has taken, and its speed or the file it saved. While it works, a small screen shows what it's doing (reading, thinking, writing, drawing a picture or making a 3D model): it plays a few times, closes into the helper's status light, and opens again. Computers asked a question, or making a game's pictures and models, have rows too. A row opens to the whole job and what came back.
- **Jobs that outlive their reply, think as asked and go to the quickest computer.** After a night of tests where an engine handed critiques to the other computers: jobs still going when a reply ends go on, and the chat's next reply is told of them and gets what they gave back; a job can ask how much its model thinks, and one on an engine another computer lends thinks as little as it can unless asked; Chimera learns how long jobs really take on each computer and gives the next to the quickest, and one writing far slower than it lists gets none that don't name it for a while (a job it's crawling through moves elsewhere). **check_page** takes a query after a page's name (`index.html?debug`), and a step that ends after thinking with nothing done is asked once to carry on. See [Your own big model and files](docs/guide.md#your-own-big-model-and-files).
- **Your other computers work while the engine does.** An engine can now hand several jobs to your other computers at once, go on with its own part, and get what they made when it's ready: *"Build a three-headed creature in Blender. Make the body yourself and have each of my other computers model one head."* Each computer does one job at a time, one that fails is tried on another, and a job can save its file straight into the chat's folder. A line under the reply shows who is doing what, and **Stop** stops them all. Chats that started before this get it with **Update this chat**.
- **One model, several windows.** Versions of one model with different windows (say, Qwen 4 with MTP up to 96K, and without it up to 128K) work as one. Each reply starts on the fastest version that holds the chat. When its tool rounds fill the window, the engine starts again with its `max_context`, or the chat moves to the next version up, with everything it holds, and the reply goes on. Rounds are cut down only once the biggest window is full. For such a model the Context slider sets how far a chat grows before it's compacted, the most it holds by default, so a chat always starts small. A lent engine offers the pool its biggest lent window. The model picker shows a model's versions as one entry. See [One model, several windows](docs/guide.md#one-model-several-windows).
- **Chats compact themselves when they outgrow an engine.** A message that won't fit an engine's biggest window has Chimera sum up the chat's middle first, written by the engine itself, as you can ask for with the next point. Undo sends the whole chat again. The window line shows what's actually sent beside the whole chat, a reply that made room says so in a *Made room* box, a summed-up part is marked in the chat as soon as it happens, and while a chat is compacted (or its window grows) its status shows a grid of blocks packing together instead of Chimera's mark.
- **Compact with one click.** The **Compact this chat** button under Session → Context needed a model in Ollama, which seldom had room beside a running engine, and asked how much to keep. Now **Compact** is one button: in an engine's chat the engine writes the summary itself, so nothing else has to fit beside it, and Chimera picks which of the newest messages stay whole. **Auto compact** does it by itself, each time you've sent as many messages as you set (10 to begin with). A summed-up part is marked in the chat, and **Undo** sends it all again ([how](docs/guide.md#using-chimera)).
- **Finished replies fold up.** Once an engine's reply is done, its thinking and everything it did go into one bar that says how long it thought, how many tokens it took in all and how many actions. **Show** opens it, **Minimize** puts it away. The answer, the **Helpers** panel, and the pages and files it made stay in view, and a finished long task folds into its title.
- **The whole window.** Every page grows with the window. In a wide one, lists stand in more columns and a chat's pages, code and tables get the extra room.
- **Smaller fixes.** When a helper's computer goes away half way through a job, the answer that comes back from the next one no longer starts with the first one's half. Work meant for one computer that hands it back ends at once with that computer's own reason, instead of half a minute later with *No device that can run this is lending right now*. **Stop**, pressed on an engine just as it gets ready, keeps it stopped.

### 1.2.0: two Macs as one, 3D models you can edit, and a memory for long jobs (Dec 20, 2026)

This release is about **bigger jobs on your own computers**. Two Macs can run one model together, long visual work keeps a memory of what you already approved, and a laptop stays in your network wherever it goes.

- **Two Macs, one model.** Join two Macs with a Thunderbolt cable and they run a model too big for either: one runs it while the other holds part of it in memory. **Models → Advanced → Cable pairs** sets it up ([how](docs/guide.md#two-computers-joined-by-a-cable)), and **Network** draws the two as one. A 60 GB Qwen 4 on a 36 GB and a 24 GB MacBook writes about 29 tokens a second.
- **3D models edited by hand.** **Edit** on a 3D model in a chat, on the shelf or attached to a chat opens it in [Chimera3D](https://github.com/wo1fs-1fx/chimera3D) over the chat. Turn it, resize it, recolor it or cut a piece away, and each save goes into the game that uses it, the reply and, if you tick it, the shelf. **Put back the original** undoes it everywhere. With Chimera3D's newest version a rigged character keeps its skeleton and animations, so you can fix an arm or a hand.
- **A visual memory for long jobs.** After many rounds a model starts undoing its own fixes. With **Session → Visual memory** on, Chimera takes the same pictures of a Blender scene, a web page or a 3D model every round, measures what changed, and tells the model when it breaks something you'd accepted ([how](docs/guide.md#visual-memory)). `chimera vmc` does it from a terminal, for other tools too.
- **Your network goes with you.** A laptop stays in its network on any Wi-Fi. With [Tailscale](https://tailscale.com) it reaches the host from anywhere. With no connection, its chats run on its own models while it keeps looking for the same host. It no longer starts a network of its own or joins a stranger's.
- **Offline stays offline.** Two leaks are closed. Rating a reply written **Offline** no longer copies it to the computer that hosts your network, and a model that runs outside Ollama no longer searches the web from an Offline chat. Replies written Offline in 1.1.0 or older aren't marked, so rating one of those still copies it.
- **PDFs, scans included.** An engine reads a PDF page by page and can look at a page for its charts, and **Docs** indexes scanned ones. It uses macOS's own text recognition, on your computer.
- **Every page gets a test run.** When one of your Ollama models writes a page with code in it, Chimera plays it in a hidden Chrome first, whether or not it started from a skill. A line under the reply says whether it ran or what broke, with **Ask it to fix that**.
- **Any model shared with a switch.** A model that runs outside Ollama has the same **Shared** box as the others on **Network**. It's used only when someone picks it by name, until you untick that.
- **A fresher model list.** Each model says when it came out and its licence, ones from the last 60 days are marked **New**, and **Newest first** sorts them. Qwen 4 is now the pick for most jobs on computers with room to spare for it. **For an engine** lists builds for llama.cpp and ds4.
- **Better game characters.** Chimera counts a drawing's arms before rigging it, and has it drawn again when there are extra ones. Characters drawn with their arms down are fitted properly, and generated hands no longer fold into claws.
- **Pictures described in detail.** Ask a model that can't see for something made like your photo, and it gets a full description (the view, every part, proportions, colors) instead of one line.
- **Dust 3D.** A new Head in [`heads/`](heads/) that writes an object as a small program of named parts, which Blender builds. The program comes back too, so you can change a number and build again.
- **Smaller things.** An engine can check any part of a page it wrote, not only the top. Numbers in a reply's code are no longer read as citations. A 3D preview draws only when something moves, so one left on screen no longer keeps the graphics card busy. The **Mixxer** Head looks for chimeraMX, Mixxer's new name; it still needs a toolkit that the public chimeraMX doesn't have yet.

**Needs:** a cable pair needs two Macs with Apple silicon, a Thunderbolt 4 or 5 cable, and llama.cpp built with RPC on both. Editing 3D models needs Chimera3D on the Mac you chat from, and keeping a character's skeleton needs its `bench-r6` branch for now. Reading PDFs needs a Mac with Apple's command line tools. The visual memory needs Blender for 3D work and Google Chrome for pages. Dust 3D needs a Mac, the Dust model (free for noncommercial use), llama.cpp and Blender.

**Not tested:** cable pairs have run on one pair of MacBooks, with one model. Editing by hand, PDFs and Dust 3D have only been used on Macs, and the visual memory on one.

**Updating:** update the computer that hosts the network first. Computers on 1.1.0 can still join. Cable pairs need 1.2.0 on the host and on both Macs, and a laptop that travels needs it on the host and the laptop.

### 1.1.0: web search, pictures, phones and faster fixes (Dec 5, 2026)

Chats can now look things up on the web and show pictures, Chimera works from a phone and on Linux, and a broken page is fixed with small edits instead of being written out again.

- **Web search, built in.** Chats look things up on the web when a message needs it (a small model decides, so most messages go as they are), read the best pages, and cite them as [1], [2]. No account or key: Chimera reads DuckDuckGo's plain page itself. Every message also tells the model today's date and time. Words on a page meant to steer an AI are left out, and a page a model makes after reading the web shows only when you click it. **Settings → Web search** turns it off; **Session → Web** does for one chat.
- **Pictures, both ways.** Attach a picture with any model that can see (`qwen3.8:27b`, `gemma4`), on this computer or another, and it's shown the picture itself, so a website can use your photo as its header. Replies can show pictures too: a film's poster, an animal, a place, found on Wikipedia and the web and kept with the chat. Qwen3.8 Flash Next, as an engine, sees pictures itself (this needs an InferSSD build with vision fixes that aren't in an InferSSD release yet).
- **Your phone.** **Settings → Your phone** lets a phone on the same Wi-Fi use Chimera, paired once with a code or a QR code. Two skills, `duo-game` and `duo-3d`, fit games to the iPhone Duo's screens and fold, with thumb sticks. Each chat now keeps the model it was answered with, on every device.
- **Fixes as edits.** **Ask it to fix that**, and the new **Change it** under a page, have the model send only the lines to change; Chimera puts them into the page and plays it again, so a fix takes seconds instead of the whole page written out again.
- **Room for long replies.** Ollama chats get bigger windows where the model has room for them. An engine's own tool rounds are made smaller between steps when its window fills. A reply that runs out of room while still thinking sums up what it worked out and goes on from there instead of stopping with nothing.
- **Thinking levels.** The Thinking menu offers each model's own levels as Ollama lists them (Qwen4's six, for one), and a reply stops at its window even where Ollama wouldn't.
- **Skills only when you call them.** A skill goes with a message only when you type its `/name`; a chip under the message box suggests one that fits. **Settings → Chats → Pick skills by themselves** brings the old way back.
- **Install the picture, 3D and rig tools in one click.** **Models → Browse → Picture and 3D tools** installs Z-Image Turbo, Hunyuan3D, the background remover, **Rigged characters** (the rig Head with its open template) and **Blender**, on a Mac and on a Windows or Linux PC with an NVIDIA card.
- **Linux PCs and lending an engine.** Chimera runs on Linux, with its Heads in bubblewrap using the NVIDIA card. A computer can lend its engine (say, Qwen3.8 Flash Next) to the network, or lend it only when a chat names it. On a PC with its own graphics card, Ollama's models and the GPU Heads take turns with a running engine.
- **New Heads.** **Mixxer** (built in on a Mac with Mixxer): music visualizers, covers, tempo, key, beat grids and stems of a song named in the words. **room-3d** (in `heads/`, needs ComfyUI): a photo of a room, or any scene, becomes one 3D scene with each object its own piece. Videos and songs a Head returns play in the chat.
- **Heads, better picked.** The Head that fits a request best is asked first, stars deciding only between close ones, and when one says no the next is asked. Words after a Head's picture or song (*"turn it into a 3D model"*, *"make it slower"*) go back to a Head with it. A chat model is told that a Head's work isn't its own. Heads that need Ollama are checked again as soon as it answers.
- **Lend Heads one by one.** **Settings → Heads → Lend** keeps a single Head to your own computers while you lend the rest. A Head can be given only the local ports it needs.
- **Engines start sooner.** An engine starts as you type to it, and gives way if the message goes elsewhere.

**Updating:** update the computer that hosts the network first. Computers on 0.10.0 can still join, but they can't pass on Thinking levels, pictures, web search or edits.

### 0.10.0: games, apps and websites that start from something that works (Nov 30, 2026)

This release is about **making things in the chat**: games, apps and websites that start from tested templates and get played before you see them, with their own 3D models when a game needs them.

- **Skills.** Chimera comes with 37 tested starting points for games, apps and websites, and 8 page styles ([the list](docs/guide.md#skills)). When a message points at one, such as *"make a platformer"*, the skill's notes and working template go with it, so the model builds from something that runs. Type `/` to call a style or a skill by name: *"/signal a landing page for my farm"*. Every template is tested in a hidden Chrome before any model gets it. When a model writes a page from one, Chimera plays it for a few seconds before the reply is done, and a line under the reply says whether it ran or quotes the line that broke, with **Ask it to fix that**. **Library → Skills** shows them, plays them, and lets you change them or add your own.
- **Games with their own 3D models.** Ask for a third-person shooter or a sword duel, and the model first asks Chimera for what's in the game: rigged, animated characters, weapons, vehicles, props, trees, the ground and the sky. The picture, 3D and rig Heads make them, on any of your computers that has them. Everything made is kept on a shelf for next time. **Detail**, beside Thinking, says how many.
- **Your documents.** **Library → Docs** indexes folders of PDFs, Word files, Markdown and more on your computer. With **Docs** on in a chat, the model answers from the best passages and cites them as [1], [2], which you can click to read.
- **A simpler chat.** A **Session** panel beside each chat holds the less everyday controls: what answers, what fills the context window (with **Compact this chat** for long ones), the chat's folder, the files the model has seen, your notes, Docs and what the model can reach. **Hydra 1.0** or **Offline** says whether a chat may use your other computers. The model menu lists models by computer. Replies get a thumbs up or down. Code is in color, and **Edit** on a code block lets you fix a line yourself. The logo is in 3D.
- **Your memory and notes.** A few lines about you in **Settings → Memory** (or type *remember that …*), notes for a group of chats, and a notes file in a chat's folder go to the models your chats use.
- **Thinking for Ollama models.** **Thinking** now appears for Ollama models that can think, so you can turn it off or choose how much. A reply stops when its window is full, instead of quietly dropping the start of the chat. **Settings → Chats → Longest reply** caps it lower.
- **More for engines.** An engine like DeepSeek is told which model it is, that it runs on your computer and how much room each reply has, and a **Window** slider in **Session → Context** sets its size. It can read, search, write and edit the files in its chat's folder, run Python or Blender scripts there in a sandbox, open the pages it writes in a hidden Chrome to check them, ask `qwen3.8` about a picture, and hand smaller jobs to a model on another of your computers. The pages it writes show under its reply, and **Save files** saves the files written out in a message into the chat's folder.
- **New Heads.** `zimage-mac` makes pictures from words, or reworks a picture, with Z-Image Turbo on a Mac. `rig-transfer` turns a picture of a character into a rigged, animated 3D model for three.js games.
- **Smaller things.** The network is named after the computer that hosts it. Resting the pointer on the version beside the logo shows when that build was made. **Models** has **On this computer** (with **Remove**), **Browse** and **Advanced**, where a Mac can set up striped drives for an engine's model.

**Needs:** testing skills and playing pages need Google Chrome, Chromium or Edge on the computer you chat from. Pages built from some skills load their library from the internet (three.js, Matter.js, ECharts). Games' 3D models need the picture, 3D and rig Heads, and Blender on the computer you chat from. Searching documents by meaning needs `qwen3-embedding:0.6b`.

**Not tested:** skills and Docs have only been used from one Mac (with a Windows PC's models lending), never from Windows or Linux. Games' 3D models have only been made on one Mac. The chat page has only been checked in Chrome.

**Updating:** 0.10.0 shares a pool with computers on 0.6.1 or newer. Update the host first. A computer on 0.9.0 or older can't pass on a chat's Thinking choice, so its models think as they always did until it's updated, and the reply says so.

### 0.9.0: your own big model in the chat, and your files (Nov 9, 2026)

This release is about **your own big model in the chat**, and handing it your files.

- **Engines: models outside Ollama.** A model that runs from its own server, like DeepSeek V4.1 Flash streamed from an SSD by a program called InferSSD, can be listed in `engines.json` in Chimera's data folder ([how](docs/guide.md#your-own-big-model-and-files)). It shows in the chat's model picker under "This computer's own", starts on your first message to it, and stops after a while unused, when you press Stop, or when Chimera quits. Only this computer's own chats use it, never the pool, long tasks or Heads. Long replies are saved as they're written.
- **A new chat page.** Tables, lists and code blocks with Copy and Download; the model's thinking in a box that folds away when it answers; Write again and Edit; search (Cmd-K); groups to drag chats into; select and delete old chats. A web page or SVG the model writes can be shown right in the chat, sandboxed, and saved to the chat's folder.
- **Files for the engine.** With an engine picked, attach files or whole folders (**+ Files**, drop them, or paste). They're copied into the chat's folder, keeping their paths, and the model gets a note of facts about each: sizes, see-through backgrounds, lengths, a 3D model's parts by name and its size, and the words of text files. Before it reads them, Chimera makes a compressed GLB of each OBJ, FBX, STL or PLY model for web pages, a 72-frame turntable of each 3D model with your Blender, and a line on what each picture shows from `qwen3.8`, since the engine itself may read only text. Each has a switch by the attachments. In the chat, a turntable's thumbnail is a 360° viewer of the frames the model got.
- **Long tasks: Blender steps get Blender's real names.** Workers now see the names your Blender really has, so fewer scripts crash on a wrong one. In real tasks, the crashes it covers fell from 1.2 to 0.3 a task.

**Needs:** an engine needs its own server on the same computer, answering `/health` and speaking the OpenAI chat API, streamed. Turntables and GLBs need Blender on the computer you chat from, in the same sandbox as the script checks: macOS, or Linux with bubblewrap (not yet tried), not Windows. Picture lines need `qwen3.8`.

**Not tested:** engines and attached files have only been used on one Mac, with one engine. Dropping a folder from the Finder has only been tried against a made-up folder tree. The chat page has only been checked in Chrome.

**Updating:** 0.9.0 shares a pool with computers on 0.6.1 or newer. Update the computers you chat from or start long tasks from; the others can wait.

### 0.8.0: long tasks that finish the job (Nov 1, 2026)

This release is about **Keep going until done**: long tasks that used to look finished without being finished.

- **Long tasks spread across your computers.** Each step now goes to the computer that will finish it soonest, going by how long steps have really taken there, not to the biggest model. Chats and the final combine work as before.
- **Scripts get repaired, not rewritten.** When a script crashes, a model gets the error and Blender's real names and fixes that spot, up to 8 times in a round. Later rounds edit the result instead of starting again, and the best round is the one you get.
- **The scene is checked as well as the script.** A task that asks for a scene needs a camera, and that camera has to show what you named, whether or not you mentioned a camera. Empty objects and a leftover default cube are caught too.
- **A model looks at the picture.** Once a scene passes everything else, a small render goes to a vision model on your computer, which says what it can make out. If the picture is blank or most of what you asked for can't be seen, the script goes back for repair. If it still can't be fixed, the reply says so in a note.

A reply with no note has been run, measured and looked at. It doesn't mean the picture is good.

**Needs:** script checks run on the computer that starts the task, on macOS or Linux, with Blender installed. The picture check also needs `qwen3.8` on that computer. Windows gets the routing but no script checks.

**Updating:** update the host first, because that's where routing lives. A computer needs 0.8.0 to get the new checks on tasks it starts, and computers on 0.6.1 or newer can stay in the same pool.

### 0.7.0: a helper model, script checks, Make a Head (Oct 30, 2026)

- **Hydra 1.0, the pool's own helper model.** Planning a long task, the review in Keep going until done, and the "should a Head do this?" check now run on Hydra 1.0, a small model trained for exactly those jobs. Long tasks no longer wait for the biggest model to plan or review. If no computer has it, or a task is too big for it (roughly 13,000 characters going into a plan, 16,000 into a review), the jobs go to the biggest model as before, and if Chimera can't read Hydra's answer it asks once more without it. The task card says which computer and model planned, combined and reviewed. [How to get it.](docs/guide.md#the-helper-model-hydra-10)
- **Get it from the host, inside Chimera.** **Models → Helper → Get from host** copies the host's Hydra 1.0 into that computer's Ollama.
- **Long tasks check their own scripts.** In Keep going until done, a round's Blender or Python script runs before the review, in a sandbox on the computer that started the task. If it crashes, or the result was cut off, the next round is told exactly what went wrong. Turn it off with **Settings → Lending → Run my long tasks' scripts here to check them**. Not on Windows.
- **Make a Head without code.** **Settings → Heads → Make a Head** turns a program or a local server on your computer into a Head from a form, and **Try** runs it once, the way the pool would.
- **Fixes.** "Run on" and "Only my devices" now apply when Chimera picks a Head (before, a better-rated Head on a computer you hadn't allowed could win, and the step failed). Pressing Connect just after launch no longer says none of your models are shared.
- **Updating:** every computer needs 0.6.1 or newer. Only put Hydra 1.0 on computers running 0.7.0 or newer.

### 0.6.1: Heads run where they live (Oct 25, 2026)

- **Head work stays off the asking computer.** Before, the asking computer used a model to turn your request into a Head's settings (and to decide whether a Head should answer a words-only request). That call often went to the asker's own lending laptop, so its GPU spun up before the job was even handed off. Now the computer that runs the Head does it, with its own fastest model, unloads that model afterwards if nothing else was using it, and counts the time in the Head's charge.
- **Updating:** every computer in the pool needs 0.6.1 or newer. A 0.6.0 computer runs such Heads on their default settings, and the reply says so.

### 0.6.0: Heads (Oct 24, 2026)

- **Heads: your tools, callable by the whole pool.** A Head is a tool installed on one computer: studio shadows in Blender, image generation in ComfyUI, Hunyuan3D meshes. Anyone in the pool can use it without installing anything. Ask in Chat the way you'd ask a person. Chimera prefers a Head over an AI model when a Head does that job. Results come back into your chat with a Save link.
- **Words alone work.** Before, a Head was only considered when a picture was attached. Now a request in plain words goes to a Head when it's clearly asking for what that Head makes. The pool's fastest model double-checks, so *"how does image generation work?"* stays a conversation. Picking a specific model always uses that model.
- **Ratings decide, and Heads earn.** When several Heads could do a job, the best-rated one is picked. The owner earns bonus credits each time their Head does a job for someone else (half the run's charge again, at least 0.1), plus 1 credit each time someone else rates the result 4 or 5 stars.
- **Heads that wrap a local server** (ComfyUI, a 3D-model server) can reach it from inside the sandbox when they say so.
- **Ready to install:** `comfyui-image`, `hunyuan3d-mac`, `hunyuan3d-mesh` and a `TEMPLATE` in [`heads/`](heads/).
- **Quit really quits, and opening Chimera again brings the window back (Mac).** Chimera lives in the background and closing its window never quit it. On a Mac, double-clicking the app while it was running did nothing, which looked like "it says it's already running" with no way back in. Now opening Chimera again always brings the window back, and **Settings → Quit Chimera** ends it for real.
- **A bigger model list.** More curated models in **Models**: small fast ones, coders for 16 GB cards, vision, reasoning, and big ones for 48 to 96 GB, with a note on what an Nvidia/CUDA PC adds. Picture and 3D generation aren't Ollama models; they're Heads.

### 0.5.0: plugins, later renamed Heads

- **Tools the network can call.** Install one on your computer (**Settings → Heads → Open heads folder**, then drop its folder in) and anyone in the pool can use it: attach a picture in Chat (**+ Picture**, or paste or drop it), say what you want, and the result comes back into your chat with a Save link. The first one was **Perspective studio shadow**: send a picture of a machine and get it back on white with a realistic shadow, rendered in Blender on the computer that has Perspective. (That Head isn't in this repository.)
- **Ratings pick the plugin.** If several could do a job, Chimera uses the best-rated one. Your stars count toward it.
- **Plugins run sandboxed.** No network, your home folder and Chimera's own data hidden except the plugin's own folders, writes only to a throwaway folder. On Linux, install bubblewrap for that. Turn lending them off under Settings.
- Chimera now uses the newest Blender on a Mac with more than one installed.

### 0.4.1

- **Opening a new version now actually runs it.** Chimera lives in the background and only quits from Settings, so opening a newer Chimera while an old one was still running used to bring the old one's window back, and nothing changed. Now the new one tells the old one to quit and takes its place. Settings shows the version at the bottom.
- **Two hosts on one Wi-Fi become one pool.** If both computers ended up hosting, they used to sit there as two separate pools that couldn't see each other. Now any open host that finds another open host on the network merges into the better-established one. It checks every 20 seconds, so a laptop that wakes up later still merges.
- **Lost the host? It finds the pool again.** A computer that can't reach its hub for a minute looks for the pool again (the pool address, then an open host on the Wi-Fi), and if there's nothing, it starts a pool so the others aren't stranded. When the original host comes back, they merge.

### 0.4.0

- **One open pool: anyone, any network, joins automatically.** No more passing around codes. The host leaves the pool **open** (**Settings → Network → Let anyone join this pool**), and every other computer lands in it by itself: first by a **pool address** if one is set (works across the internet), then by finding the host on the local Wi-Fi, and if nobody is hosting yet, one computer elects itself the host so the pool always exists. Credits, not codes, stop anyone from asking questions without contributing.
- **Pool address, set once.** For friends in other houses, the host runs on an address reachable from anywhere (the simplest is Tailscale) and everyone puts it in **Settings → Network → Pool address** (`100.x.x.x:7480`). After that their Chimera joins the pool on every launch, wherever they are.
- **Fix: computers on the same Wi-Fi now actually see each other.** Discovery had been silently dropping its "who's hosting?" broadcasts.

### 0.3.0

- **Auto-join on the same Wi-Fi.** The host leaves auto-join on, and other computers find the network and join by themselves. The invite code still works for friends in other houses, and you can turn auto-join off to require it.
- **Keep going until done (looping tasks).** In Chat, turn on **Long task** and then **Keep going until done**. After each round the biggest model reviews the result against your goal and runs another round to improve it, up to six, stopping as soon as it's good enough. The card shows the round it's on.
- **Your devices pitch in.** When you start a long task, your other computers connect on their own to help, then stand down when it's finished (**Settings → Lending → Let my devices help my long tasks**).
- **Add to Dock.** Install Chimera so it sits in your Dock with the Chimera icon, in its own window with no browser tabs: **Settings → App → Add to Dock** (Chrome or Edge).
- **Testing credits.** Everyone starts with 1,000,000 credits so credits stay out of the way while you try things. Running out now actually stops you using other people's GPUs; your own devices stay free.

### 0.2.0

- **Models tab.** Shows how much memory this computer has for models, where each installed model sits on that gauge, and a recommended download for each job (planning, coding, vision and so on). Recommendations only include models that fit with room to spare. Models too big for a computer aren't lent at all.
- **Context limits.** Each model's longest context that fits on its computer is worked out from the model's architecture, and steps only go to devices with room for them.
- **Tools.** Each computer lists what it can do beyond chat: vision, audio, image, video, 3D mesh and audio generation (through Ollama or ComfyUI), Blender, and computer use (shown, but never lent to the network).
- **Runs anyway.** If nobody is lending, a chat runs on your own best model and says so.
- **Help wanted.** The Network tab compares what the pool waited for in the last hour with what your computer has, and suggests connecting, sharing a model, or downloading one that fits.
- **Long tasks (Hydra).** Turn on Long task in Chat. The biggest model plans the work as a few small steps, the steps run at the same time on different computers (each worker is told it's one piece of a bigger project), and the biggest model combines the results.
- **Ratings and the library.** Rate any reply out of 5 stars. For 4 or 5 stars Chimera asks what worked, and the pool's biggest model turns it into a reusable library entry. Long tasks reuse checked entries instead of asking a model again.
- **Checking the library, and exporting ratings.** When a lending computer has been idle for a while, the pool re-checks entries. The host can let their own computer test-run Python and Blender scripts, and can export every rated reply as a JSON-lines file for fine-tuning a small model later.


