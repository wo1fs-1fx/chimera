# Chimera guide

Everything Chimera does. New here? Start with [Get started](../README.md#get-started). What worked and what didn't when we tried it all ourselves is in [What we've tried](what-we-tried.md).

[How it works](#how-it-works) · [Setting up](#setting-up) · [Using Chimera](#using-chimera) · [Hydra](#hydra-all-your-computers-on-big-jobs) · [Long tasks](#long-tasks) · [Two agents take turns](#two-agents-take-turns-romulus--remus) · [Heads](#heads) · [Your own big model and files](#your-own-big-model-and-files) · [Credits](#credits) · [Skills](#skills) · [Games with their own 3D models](#games-with-their-own-3d-models) · [Visual memory](#visual-memory) · [Your documents](#your-documents) · [Web search](#web-search) · [The library](#the-library) · [Connecting over the internet](#connecting-over-the-internet) · [Troubleshooting](#troubleshooting) · [Safety, privacy and limits](#safety-privacy-and-limits) · [Updating](#updating) · [For developers](#for-developers)

Chimera is an app for macOS, Windows and Linux that runs AI models on your own computers and links them into one shared **pool**, so that a chat, a big job or a tool can use whichever of them fits it best. One computer is enough to begin with. Friends can join your pool too, and [credits](#credits) keep that fair, much like at [SheepIt](https://www.sheepit-renderfarm.com), the community render farm for Blender. Chimera works in the background, whether its window is open or not.

## How it works

**Split the task, not the model.** Spreading one model across several computers needs very fast links between them. Chimera hands each step, whole, to one computer with a model (or a tool) that fits it, so ordinary Wi-Fi is plenty.

```text
┌────────────────────┐     ┌────────────────────┐     ┌────────────────────┐
│ Your computer      │     │ Host computer      │     │ Another computer   │
│ Chimera + Ollama   │ <-> │ Chimera + Ollama   │ <-> │ Chimera + Ollama   │
│ your models        │     │ + the hub: queue,  │     │ its own models     │
└────────────────────┘     │ credits, library   │     └────────────────────┘
                           └────────────────────┘
```

- On every computer Chimera has [Ollama](https://ollama.com) run the models: its own, which comes with it, or yours if you have it. Ollama stays private on that computer; only Chimera talks to the network.
- One computer hosts the pool's **hub**. It matches each step to a computer and keeps the credits and the library. Any computer can host, and if nobody does, one volunteers itself, so the pool always exists.
- Other computers only ever dial out. Nobody but the host opens a port.
- Chimera works out what each computer can run (its memory, the biggest model that fits, how long a prompt it can take, which tools such as Blender are installed) and only sends a step where it fits. A step that stalls, or whose computer goes away, is retried on another one.
- Chats are saved only on the computer that sent them. Rating a reply is the exception: a thumbs up or down also copies your message and the reply to the host, unless the reply was written **Offline** (see [Safety, privacy and limits](#safety-privacy-and-limits)).

### Words you'll see

| Word | What it means |
|---|---|
| **Pool** (or network) | The computers working together. The **Network** tab shows it. |
| **Host** | The computer that runs the pool's hub. It matches work to computers and keeps the credits and the library. |
| **Connect** | The switch that lends this computer to the pool. While it's off, nobody else can use your computer. |
| **Credits** | What lending earns and asking spends. They aren't money. Your own computers are free to use. |
| **Hydra** | The switch that has all your computers work on a big job together, and leaves everything else to one. |
| **Run** | What a big job looks like in the chat: its steps, which computer is at what, and what came of it. |
| **Step** | One piece of a run, or of a long task, done whole on one computer. |
| **Pile** | The same job for many things, like 96 mails: done in small parts by every free computer, and put together by a program. |
| **Long task** | The older way to share a job out. Those in your chats still open. |
| **Small helper** | `hydra:1.0`, a small model with one job: it decides whether a picture tool should take a message. Nobody needs it. |
| **Head** | A tool on one computer that the whole pool can call: an image generator, a 3D-model maker, a Blender render. |
| **Library** | Code, Blender scripts and lessons saved from replies you gave a thumbs up. Long tasks reuse them. |
| **Skill** | A tested starting point a model builds from: notes and a template that runs, like a platform game or a dark page style. Chimera plays each template in a hidden browser before any model gets it. |
| **Docs** | Collections of your own documents. A chat's model can answer from them and cite the passages it used. |
| **Engine** | A model that runs outside Ollama, from its own server. It's for your own chats on this computer, unless you lend it to the pool. |
| **Visual memory** | Chimera's record of long visual work: the same pictures every round, what each round changed, and the fixes you've accepted (**settled**), so a model can't quietly undo them. |

## Setting up

### What you need

- **A computer.** A Mac with Apple silicon (macOS 13 or newer), a 64-bit Windows PC, or a 64-bit Linux PC. There is no Intel Mac build yet.
- **Nothing else to install.** Ollama, which runs the models, is inside the Mac app (it needs macOS 14 or newer), and Chimera downloads it by itself on Windows and Linux when there's none. If you have Ollama already, Chimera uses it as it is, with the models you have: see [Ollama, inside Chimera](#ollama-inside-chimera).
- **A GPU**, or an Apple-silicon Mac, for decent speed. Chimera suggests models that fit each computer's memory with room to spare.
- **Optional:** [Blender](https://www.blender.org) for the script checks and the 3D features, and a vision model: `qwen3.8` for the picture check, `qwen3.8` or a Qwen 4 that sees pictures for picture descriptions. You don't need either to chat.

### 1. Install Chimera

Download the file for your system from the [latest release](https://github.com/wo1fs-1fx/chimera/releases/latest):

- **Mac:** `Chimera-mac.zip`. Unzip it, move **Chimera.app** to your Applications folder and open it.
- **Windows:** `Chimera-windows.zip`. Unzip it and run **Chimera.exe**.
- **Linux:** `Chimera-linux.tar.gz`. Run `tar xzf Chimera-linux.tar.gz`, then `./chimera`. Install `bubblewrap` too if you want sandboxed Heads and script checks (`sudo apt install bubblewrap` on Ubuntu); Heads that need the GPU get the NVIDIA card through it.

<details>
<summary><b>The first time you open it: Mac and Windows warnings</b></summary>

- **Mac.** Chimera isn't signed with an Apple developer account, so macOS says it can't verify the developer. Click **Done**, open **System Settings → Privacy & Security**, scroll down and click **Open Anyway**.
  - **Say Allow** when macOS asks to find devices on your local network. That's how Chimera finds other computers on your Wi-Fi. If you missed it or clicked Don't Allow, two Macs won't see each other until you turn it back on under System Settings → Privacy & Security → **Local Network** → Chimera. (Joining by a pool address doesn't need it.)
  - **Firewall on?** Click Allow when macOS asks whether Chimera can accept incoming connections, or add Chimera under System Settings → Network → Firewall → Options. With "Block all incoming connections" on, nobody can reach your hub.
  - Still says "damaged"? In Terminal run `xattr -dr com.apple.quarantine /Applications/Chimera.app` (use the folder you put it in), then open it again.
- **Windows.** SmartScreen may say "Windows protected your PC". Click **More info**, then **Run anyway**. The computer that hosts the pool may also get a firewall prompt: allow it on private networks.

</details>

<details>
<summary><b>Linux: the window, Ollama, and keeping Chimera running</b></summary>

- **Ollama.** There's nothing to install: Chimera downloads its own when there's none. If you have it from Ollama's own installer, running as a system service, Chimera uses that one. (Check that it can really run a model, not just answer: `ollama run qwen3.5:9b hi` should reply. An error such as `llama-server binary not found` means its install stopped half-way.)
- **A window of its own.** Chimera draws it with the system's web view, which Ubuntu's desktop comes with (the package `gir1.2-webkit2-4.1`, or the newer `gir1.2-webkit-6.0`). Without either, the window opens in Chrome, Edge or your browser, and **Settings** there names the package to install. The first time the window opens, Chimera is put among your apps. To play MP4 videos in it, run `sudo apt install gstreamer1.0-libav`. If the window ever stays blank (a graphics driver can do that), its menu has **Open in the Browser**, and **Settings → App → Open in its own window** switches to your browser for good.
- **Start with the computer.** For a computer that lends all the time, run Chimera as a user service. It then starts at boot, before anyone logs in, and restarts if it stops:

  ```bash
  mkdir -p ~/.config/systemd/user
  printf '[Unit]\nDescription=Chimera\n[Service]\nExecStart=%%h/chimera/chimera --no-open\nRestart=on-failure\nRestartSec=5\n[Install]\nWantedBy=default.target\n' > ~/.config/systemd/user/chimera.service
  systemctl --user enable --now chimera
  sudo loginctl enable-linger "$USER"
  ```

  Change `%h/chimera/chimera` to where you put Chimera (`%h` is your home folder). Running `./chimera` still opens its window. An app, a file or a page that Chimera opened for you stays open when the service is restarted or updated.
- **Ubuntu 24.04 and bubblewrap.** That release keeps bubblewrap from making a sandbox until it has an AppArmor profile (25.04 and later bring one). Chimera says so in its questions and in **Settings**. To allow it, put these lines in `/etc/apparmor.d/bwrap`, then run `sudo systemctl reload apparmor`:

  ```
  abi <abi/4.0>,
  include <tunables/global>
  profile bwrap /usr/bin/bwrap flags=(unconfined) {
    userns,
    include if exists <local/bwrap>
  }
  ```

  A model's next command finds out by itself, Heads and **Settings** within ten minutes.
- **Laptops.** To keep lending, a laptop has to stay awake on power: **Settings → Power → Automatic Suspend** off when plugged in, and `HandleLidSwitchExternalPower=ignore` in `/etc/systemd/logind.conf` to keep going with the lid closed.

</details>

**Closing the window doesn't quit Chimera**, so it keeps lending. Open Chimera again to bring the window back. To really stop it, use **Settings → Quit Chimera**, or **⌘Q** on a Mac. When something would be cut off, such as a reply being written, it says what and asks first.

- **On a Mac** Chimera has a window of its own, with a Dock icon and menus. The Dock icon shows a number when a chat waits for your answer.
  - If a page in a chat (a game, say) keeps the window from answering, the window offers to stop it, and **⌘R** gets out of it at any time. Pages in chats then wait for a click, and the one that ran waits at later starts too, until it has run once without trouble.
  - A page that asks one question after another has a **Stop This Page** button from its second question on.
  - Sound in a page starts after a click or a key in it, and stops while the window is closed.
  - If another copy of Chimera has stopped answering, the window offers to end it and start.
- **On Linux** it has one too, where Ubuntu's own web view is installed (its desktop comes with it); otherwise its window opens in Chrome, Edge or your browser. A page that hangs, or asks on and on, is got rid of as on a Mac, with **Ctrl+R** for **⌘R**.
- **On Windows** its window opens as an app window in Edge or Chrome, otherwise in your browser.

Everything a window shows keeps itself up to date: a chat written in another window or on your phone, a reply that comes in, a computer that joins. There's nothing to reload. With three or more Chimera windows in one browser, a reply is written out in the one you're at; the others show it once it's done.

#### Ollama, inside Chimera

Models run in [Ollama](https://ollama.com), and Chimera looks after that by itself:

- **An Ollama that's already running is used as it is.** Chimera never stops it or changes it, but for one thing that you can ask for: [several answers at once](#several-steps-at-once).
- **When none is running, Chimera starts its own,** and stops it again when you quit Chimera. On a Mac it's inside the app (about 50 MB, unpacked to about 480 MB the first time). On Windows and Linux, a computer without any Ollama gets it as a download of about 1.7 GB; **Stop** ends that, and it goes on from where it was when you start it again.
- **Your models stay where they are.** Chimera's Ollama uses the same folder as yours (or the one you set in Ollama's app), so a model you got with one is there in the other.
- **Open Ollama's own app later** and Chimera's gives way to it, as soon as nothing is using it. On Linux the same goes for the service its installer makes; while you have that stopped, Chimera starts one of its own only when something asks for a model.
- **Ollama in Docker** is used like any other. While it's away Chimera doesn't download one in its place, unless you press **Get Ollama**.

**Settings → Advanced → Ollama** has the switch for it (**Use Chimera's own Ollama**), and says which one is running. An Ollama on another address, set there too, is only used, never started.

### 2. Set up this computer

Type your name (whoever shares a pool with you sees it) and a name for this computer. You can ignore **Host a network** and **Join a network**: click **Skip for now** and Chimera looks for a pool on your Wi-Fi by itself. It joins one if it finds one, or starts one if there isn't one. Pools are open and unencrypted, so do this on a network you trust (see [Safety, privacy and limits](#safety-privacy-and-limits)).

<p align="center">
  <img src="screenshots/setup.png" width="420" alt="Chimera's first-run card: a name, a computer name, and the choices Host a network, Join a network or Skip for now">
</p>

If you'd rather choose: **Host a network** starts a pool on this computer and shows the address and invite code to give friends. **Join a network** lists the pools it finds on your Wi-Fi, or takes an address and invite code.

### 3. Get a model

Open **Models** and choose **Browse**. It recommends a download for each job (chat, coding, vision and so on) that fits this computer's memory. Press **Download** on the ones you want; **On this computer** then lists them, with **Remove** to take one off again. A model there that could see pictures but came without its vision file says so, with **Add it** beside it: see [A model's vision file](#a-models-vision-file). Models are big, from a few GB to tens of GB, so the first download takes a while. It goes on when you close the window, and the **×** beside its bar stops it; what has come by then is kept for a week, in case you want it after all. The last row, the [small helper](#the-small-helper), is one you can do without.

<p align="center">
  <img src="screenshots/models.png" width="880" alt="Chimera's Models tab, Browse: a recommended download for each job">
  <br>
  <sub>Models → Browse, on a Mac mini with 24 GB: for each job, a model that fits this computer with room to spare.</sub>
</p>

For each job Chimera picks a model recommended for it, when one fits with room to spare: Qwen 4 for general use, coding, reasoning, pictures and planning, the biggest Gemma 4 that fits for audio, Qwen3 Embedding for search and Qwen 3.5 4B for quick replies (Chimera's picks as of December 2026). The 4B also answers Chimera's own small questions, such as whether a message needs the web, so it's worth having even beside a big model. Otherwise it picks the biggest model that fits with room to spare, and of two the same size, the newer. In the list, **Recommended** marks this computer's picks and the recommended models that fit it with room to spare; rest on the word to see which jobs they're for.

Each model says when its maker released it (*Released Dec 2026*) and its licence, and one out in the last 60 days is marked **New**. **Newest first**, above the list, puts the newest at the top, and Chimera remembers that; **By kind** goes back to the usual order.

Under the list, **Big models, run from your SSD** has models that can be bigger than this computer's memory, with a **Download** of their own (see [A big model with one click](#a-big-model-with-one-click)).

### 4. Say hello

Open **Chat**, leave **Model** on **Best available** and send a message. Each reply says which computer and model wrote it. You don't need to be connected to chat: with nobody lending, Chimera answers with your own best model and says so. That makes one computer a fine first test.

### 5. Lend your computer

On **Network**, press **Connect**. Your models are now available to the pool, and you earn credits when they're used. Press **Disconnect** any time; if a step is running, Chimera offers to finish it first or stop now (a stopped step goes to another computer that has the same model). Light use of your computer is fine while you're connected, but a big model leaves less memory for you: **Settings → Lending → Largest model to lend** sets a cap.

**Chimera times each model you share, once.** Every model gets the same page to read, a few lines to find in it and some words to write, which takes from a few seconds to a minute or two. Chimera does this by itself while you're connected, once the computer has had nothing to do for a while (never on a laptop's battery), and it stops at once when anything comes. You can use and share the model meanwhile. From then on the pool knows what it really does on that computer: how many tokens a second it writes and reads, how long it takes to start, and whether it can find things in a longer text. Work goes where it will be done soonest, and an engine that hands out jobs is told these figures for every computer. A model is timed again when it, its Ollama or the computer changes. **Models → Advanced → Test speed** times one now.

**A model bigger than your graphics card's memory** runs partly on the processor. Some do that well: a 2017 iMac Pro with an 8 GB card and 32 GB of memory writes 17 to 31 tokens a second with models of 19 to 36 GB. Others crawl. So on a PC Chimera times such a model before it shares it (its row says **Shared once timed**), and shares it when it writes 5 tokens a second or more. The pool gives it work when no model that fits is as good. A Mac has one memory for everything, so there a model has to fit.

### 6. Add more computers

Do 1 to 3 again on each computer. On the same Wi-Fi they find each other within about 20 seconds: one hosts, the rest join. Press **Connect** on each, and they show up on the **Network** tab. For friends on other networks, see [Connecting over the internet](#connecting-over-the-internet).

### 7. Have all of them work on one job

In **Chat**, switch on **Hydra** below the message box. You can leave it on: most messages still go to one computer, and only a big job goes to all of them. For example:

- *"Write a short text for each of these twenty products: …"*
- *"Answer these 96 mails by the same rules: …"*

The chat shows who does which piece, and under it what came of all of them. See [Hydra](#hydra-all-your-computers-on-big-jobs).

<p align="center">
  <img src="screenshots/hydra.png" width="860" alt="A message that all computers work on: three numbered steps, three computers each with its piece, and under them the first texts, which can be read already">
  <br>
  <sub>Three computers write the price list for a bakery. The first texts can be read while the rest is still written.</sub>
</p>

### 8. Rate the replies

Give a good reply a thumbs up and say what worked. The pool's biggest model turns it into a **Library** entry and checks it, and long tasks that a script starts reuse entries that pass. Either thumb also copies your message and the reply to the host ([what a rating copies](#the-library)).

## Using Chimera

Six tabs run along the top.

| Tab | What it's for |
|---|---|
| **Network** | The Connect switch, who's in the pool, how busy each computer is and what it's lending, Ollama's status, and this computer's models. |
| **Models** | **On this computer**: every model here, its size, and **Remove**. **Browse**: a recommended download for each job, every model in the catalog with when it came out and its licence (**Newest first** lists the newest at the top), a box to download any Ollama model by name, big models that run from your SSD, and the picture and 3D tools games' models are made with ([Games with their own 3D models](#games-with-their-own-3d-models)). **Advanced**: how much memory models get here, speed tests, engines' details, drives and tools. |
| **Chat** | Talk to the pool, or to your own engine. Your saved chats are on the left, with search. |
| **Library** | **Styles**: rounds of page styles to grade, and to use by name. **Docs**: your document collections. **Skills**: the tested templates your models build from, each with how its test went and a live preview. **Shelf**: the 3D models and pictures made for games. Below them, code, Blender scripts and lessons saved from well-rated replies. |
| **Activity** | Every step the network ran (credits under **Advanced**). |
| **Settings** | This computer's name, your memory, **Chats** (how long a reply may get, and whether skills are picked by themselves; with no limit set, a reply still stops once it has filled the model's window, so a model that repeats itself can't run on for minutes), the app's window and Quit. **Advanced** holds your name, lending limits, the network, the library and Heads, and Ollama. |

**The message box in Chat:**

| Control | What it does |
|---|---|
| The clip | Attach files or a whole folder for an engine to work with. You can also drop or paste them. |
| The picture | Attach pictures, up to six, for any model (see **Pictures** below). You can also paste or drop them. |
| **Send** | Sends your message, and turns into a stop button while the reply is on its way. |
| **Model** | **Best available** lets Chimera choose, preferring bigger models that fit comfortably and are already loaded. Or pick one: they're listed by computer, this one first (its engines and its Ollama models, which run right here), then each of your other computers that's lending. |
| **Thinking** | Appears for a model that can think before it answers: off or on, or how much (more takes longer). For a model on Ollama 0.40.21 or newer it offers the levels Ollama lists for that model (Qwen4: off, low, medium, high, xhigh and max) and starts on **auto**: the model thinks its own way, but for about 45 seconds at most in each step, then it has to go on. A level you pick has no such limit. A model that can only think shows none. |
| The ring | With an engine: how full its context window is. Click it for the details. |

**Hydra** beside them has all your computers work on big jobs (see [Hydra](#hydra-all-your-computers-on-big-jobs)). Small tags say when **Offline**, **Romulus & Remus** or **Docs** is on; click one to change it in Session.

**Session**, the panel on the right of a chat (the **Session** button shows or hides it), holds the rest:

| Part | What it shows |
|---|---|
| **Model** | **Network** or **Offline**. Network uses all of yours: other computers' models and Heads. Offline keeps everything on this computer: only its own models (you pick one) and its own Heads, and nothing is looked up on the web. Below that, what answers and where, and the last reply's model and speed; for an engine, its state with **Start it now** or **Stop it now**. **Only my devices** shows up when someone else's computer is in your network. **Hydra** has all your computers work on big jobs, with **Keep improving** and who they are below it (see [Hydra](#hydra-all-your-computers-on-big-jobs)). **Romulus & Remus** has a second agent check each reply (see [Two agents take turns](#two-agents-take-turns-romulus--remus)). |
| **Context** | What takes up the window, part by part, as a grid of squares: Chimera's note, the tools, your notes, your messages, its replies, its thinking and so on. With an engine, the slider changes its window, or for a model that grows, how far its chats grow (**Grows to**). **Compact** turns the older part of a long chat into a short summary for the model, so there's room for more: one click, and the line beside it says about how many tokens it sums up. The chat's first message goes whole, and so do its newest one or two exchanges while they're small beside the rest. An engine writes the summary itself with its thinking off, taking its turn like a reply; in another model's chat a model in Ollama on your computer does. **Auto compact** does it by itself, before your next message, each time you've sent as many as you set (10 to begin with), if there's enough to sum up (about 1,000 tokens). It's kept with the chat, and new chats start the way you last left it. The whole chat stays on the page: **See it** shows the summary, and **Undo** sends it all again. **What the model is told…** opens the words it gets besides yours: Chimera's note to it (its system prompt, which a chat keeps as it began), what goes along with your newest message, such as the time and which of your computers take jobs, and each of its tools. To tell your chats something yourself, use your memory or a group's notes. |
| **Folder** | The chat's folder: pages written in the chat load their files from it, an engine's tools read it, and **Save files** writes into it. |
| **Files it's seen** | The files you attached, what Chimera made of them (turntables, web GLBs), the files the model read, listed, searched, looked at, wrote, ran or checked with its tools, and what it asked your other computers. |
| **Notes** | Whether this chat gets your notes, what it started with, and the notes themselves to change right there: your memory, its group's notes and the notes file in its folder. |
| **Docs** | Which of your document collections this chat's messages go with (see [Your documents](#your-documents)). |
| **Connectors** | What the model can reach: an engine's tools (an older chat keeps the ones it started with, and **Update this chat** gives it the rest), or the Heads and computers a chat through the pool can use. |

Drag the edge of your chat list or of Session to make it wider or narrower (double-click the edge for the usual width), and use the button at the top left of a chat to hide your chat list or bring it back. Every page uses the whole window: in a wide one its lists stand in more columns, and a chat's pages, code and tables get the extra room while its text keeps to a width that's easy to read.

<p align="center">
  <img src="screenshots/chat.png" width="860" alt="A chat reply from another computer, with the model and its speed under it, and the controls under the message box">
  <br>
  <sub>A reply that ran on another computer: the line under it says where it ran, with which model and how fast. Work on your own computers is free.</sub>
</p>

**In a chat.** Replies render as Markdown, with tables, lists, and code blocks in color (as they're written, too) that have **Edit**, **Copy** and **Download**. A long block you open or scroll while it's being written stays that way, and scrolled to its end it follows the newest lines. **Edit** opens a block in an editor with line numbers, so you can fix a line or change a number yourself: **Save** (Cmd-S, Ctrl-S on Windows and Linux) puts your version into the reply, which the preview, **Save files** and the model on your next message then use, and **Put back** restores what the model wrote. A model's thinking sits in a box that folds away when it answers. The line under the reply says how long it has been thinking, and **Answer now** beside it has it go on at once with what it has (for models on Ollama that can be told not to think). Once an engine's reply is done, its thinking and everything it did fold into one bar that says how long it thought, how many tokens the reply took in all and how many actions: **Show** opens it, and **Minimize** on the same bar puts it away again. Its answer, the **Helpers** panel and the pages and files it made stay in view. A finished long task folds into its title the same way. If you're reading further up as a reply finishes, it stays open. Replies have **Copy**, and **Write again** redoes the last reply with the model you've picked now; **Edit** changes one of your messages and asks again. Each chat keeps its model, on the computer and on your phone alike: opening one sets **Model** to the model its last reply came from, if that model is still there (a model **Best available** chose on this computer is passed over), and a model you pick in a chat stays with it; a new chat starts on the one you last picked on that device. Search your chats with Cmd-K (Ctrl-K on Windows and Linux), drag chats into groups, and select and delete old ones. If a model writes a web page or an SVG, it runs right in the chat, sandboxed, and you can save it to the chat's folder; a page that runs code is played first, and a line under the reply says whether it ran ([Played after](#skills)). What a page saves there, like a list or a best score, goes along from one of its pages to the next, and is gone once you press **Reload** or open the chat again. Opened as a file in a browser, it keeps it. Chat models are told to write a game or an app as one self-contained HTML file, and when one still splits it into `index.html` and `game.js` (or a stylesheet) in the same reply, Chimera puts them together so it plays.

**Diagrams.** Ask how something works, and when the answer is about parts that work together or what leads to what, the model can put a small diagram after its words. It writes it in [D2](https://d2lang.com), a small language for such drawings, and Chimera draws it on your computer, in four arrangements, and shows the one that's easiest to read. **Text** shows what the model wrote, with **Edit** to change it by hand: the drawing follows. **Full screen** shows it large, and **Save picture** keeps it. When one can't be drawn, its text stays, with the reason and **Ask it to fix that**. The program that draws them (18 MB) is fetched with your first diagram. Models hear of diagrams in chats begun since 1.4.0. In an older chat, ask for a D2 diagram.

**Plans you can drag.** Ask for a plan, and under the reply stands **Change it as a drawing**. Its steps open as boxes, from the first at the top to the last. What stands side by side is done at the same time. Drag a step up, down or beside another, double-click it to change its words, take one out or add one, draw an arrow from what has to be done first, or write a note beside a step. Next to the drawing you read what the model will be told, as you go: *"Test with a friend" was moved: now it comes after "Build the level" and before "Add sound"*. **Put it in the message box** fills that in for you to send, and the model writes the plan again with your changes worked in. The drawing stays with its reply, and **Start over** goes back to what the model wrote. On a phone one finger moves a step or the paper, and two zoom. The board is [Excalidraw](https://excalidraw.com), shut off in a page of its own that sees the plan and nothing else. It tells the model of steps, arrows and notes, not of what you draw by hand beside them.

![A plan for opening a small bakery as a drawing: one step has just been dragged to its new place, and beside it stands what the model will be told](screenshots/plan.png)

**Room to think.** Where you haven't picked a level, a model on Ollama thinks for 2,500 tokens or 45 seconds at most in each step of its reply (on a slow computer a little longer). Then Chimera has it go on without thinking, with what it had worked out in front of it. That thinking stays with the reply as a folded step. **Answer now** ends it at once, and brings an answer also when the thinking has used up the **Longest reply** you've set. A chat on an Ollama model gets the biggest window its computer has memory for beside the model, up to 128K tokens (Qwen4 gets 128K on a 96 GB Mac), so a long think or a long page isn't cut short where a smaller window would have stopped it. If a reply still fills its window while it's thinking, before it has begun its answer, Chimera has the same model, on the same computer, sum up what it had worked out (with its thinking off) and go on from that summary in a new request, up to twice. The cut thinking and the summary stay with the reply as a folded step, and its note says so. Some models carry on from their summary; others start their thinking over. A model that writes the same lines over and over is stopped after a few rounds, and what came before them stays. It isn't done when the **Longest reply** in **Settings → Chats** stopped it, or once the answer had begun: then ask it to go on.

**Pictures.** Drop, paste or attach up to six pictures and say what you want: *"what's in this photo?"*, *"build a website with this as its hero picture"*. They're copied into the chat's folder, so a page the model writes can show them (the preview loads them from there, and **Save to folder** puts the page beside them). A model that sees pictures, like `qwen3.8` or the `gemma4` models (the picker says *sees pictures* in **Models**), gets them with your words, as copies at most 1,024 px across, and later messages in the chat send them again. A model that doesn't see gets a line on what each one shows, written by `qwen3.8` on this computer if it's here; the reply says so. When your words ask for something made like what a picture shows (*"make the loader look like this photo"*, *"recreate this in three.js"*), the first few are described in detail instead: where the camera is, every part and where it sits, rough proportions, colours with hex codes, materials and finish, any writing, and what the view hides. That takes a little longer than a line, and **What the model was told about it** under your message shows it. With **Best available**, the pictures go to a model that sees, in your network or on this computer, and a single picture goes to a Head instead when your words ask for the Head's job (*"a 3D model of this"*, *"put this on a white studio background"*). To another computer, pictures go only if it runs Chimera 1.1.0 or newer, and the computer hosting your network too: an older one gets the line on what each shows, and the reply says to update it. With an engine picked, pictures are files for the engine, as before. The thumbnails under your message show what the model was shown (an eye marks them) and **Session → Context** counts them.

**Your memory and notes.** **Settings → Memory** holds a few lines about you that every new chat's model is told, like what you work on or how you like answers. Type *remember that …* on its own in the message box to add one. A group of chats can have notes of its own (the group's menu → **Notes**), and a `CHIMERA.md` (or `AGENTS.md`, or `CLAUDE.md`) in a chat's folder is read too. A chat keeps the notes it started with; when they change, it's told once, with your next message. Long tasks, Heads and the library never get them.

**How busy each computer is.** On **Network**, a graphics card and a chip beside a computer's name show how hard its graphics and its processor are working. Each fills up as its number grows, and turns orange past 65% and red past 75%. Point at one for the rest: how much of the graphics is another program's work (a game or a Blender render, say), how full its memory is, and how hot its card runs when the card says. A computer where something other than the pool's work takes half of the graphics or more says **Busy with other work** (or **own work**: a chat there), and so does one whose processor is kept more than half busy by its own programs while no work of the pool's runs there. New work goes to a free computer first: chats with **Best available**, long tasks, and the jobs an engine hands out. A computer that's busy with a chat of its own still gets work when no other computer can do it, or when its model is much the bigger; press **Disconnect** there to keep it to yourself. Computers send each other only these numbers, never which programs are open. On Windows and with AMD cards Chimera can't tell whose work the graphics are doing. A computer on an older Chimera shows no numbers.

**Your own programs go first.** While a model on your computer writes for another one, it would take all of the graphics chip. So when a program of yours needs it, the model gives way: for a game or a render it waits until you're done, with something that needs only a part they take turns, and drawing the desktop changes nothing. Then it goes on where it was. Nothing new begins there meanwhile: work goes to a computer that's free, or waits for yours, and lending stays switched on. Whoever asked reads *Waits: other programs on Laptop need its graphics chip*, and the Network page says *Its own work first*. Something that would wait long goes to another computer. **Settings → Lending → My own programs go first** switches all of it off.

- **With an AMD card** Chimera can't tell who uses it, so it can take a minute until the model there makes room.
- **On a PC with Windows,** and on Linux with an Ollama that runs as a system service, a model can't be stopped in the middle. It finishes its reply, and then nothing new begins while your programs need the card. (With several steps at once there's hardly a moment to see that. It's one at a time unless you change it.)
- **Windows without an NVIDIA card:** there Chimera can't see how busy the card is. Press **Disconnect** to have the computer to yourself.

**Lending limits** are in **Settings → Lending**: how many steps to run at once (which engines write [several replies at once](#several-replies-at-once), it says there), the largest model you'll lend, whether models leave memory when you disconnect, and whether Chimera connects when it starts.

### Several steps at once

With **Settings → Advanced → Lending → Steps at once** a computer takes up to four pieces of the pool's work at the same time, several chats say. A model writes them side by side: each more slowly than one alone, but all of them together about twice as fast on a big Mac. For that Ollama has to give several answers at once, and it gives one at a time unless it's told otherwise. Below the setting Chimera says how it is:

**Your replies come first.** A step from another computer never pushes out a model that you're using. It takes the one that's loaded, or waits until your reply is done, and whoever asked reads “Waits: a reply on … comes first”. When a chat of yours needs a bigger window than its model is loaded with, it gets it as soon as the steps that are being written are done. What somebody sends from another computer to a model on this one waits the same way, for as long as it takes, and no step of a big job goes in ahead of it that would keep it waiting. A reply that has waited half a minute for your answer to a question doesn't count as using its model.

- **Chimera's own Ollama** is started again with the new number by itself, as soon as nothing uses it.
- **Ollama's own app on a Mac:** press **Let Ollama answer 4 at once**. When the reply that's being written is done, Chimera closes the app and opens it again, which takes a few seconds. It stays that way: after a restart of the Mac Chimera sees to it again. **Steps at once** back at 1 takes it all back.
- **Ollama as a service on Linux, and Ollama on Windows:** Chimera can't change those, and says what you can set yourself.

Every answer takes memory of its own, whether it's long or short, so the longest chat a model can hold gets shorter. Chimera offers no more answers at once than this computer's memory holds, and names the model that leaves room for no more. For Ollama's own app a model you don't share isn't counted. Chimera's own Ollama gets its number without asking you, so there every model counts, and one you keep to yourself has room for your long chats. Where the pool's work goes to an [engine](#lending-an-engine), Ollama is left at one.

The other computers know how many answers each model in Ollama gives at once. A step that would only wait goes to somebody else, or waits until there's a place. A step can also be written beside a chat of your own then, which comes more slowly meanwhile. An engine writes none beside yours ([Several replies at once](#several-replies-at-once)), but the others don't know its places yet, so a step may wait there while another computer is free.

## On your phone

Your phone can use Chimera over your Wi-Fi: the same chats, models and engines, still running on your computers, with nothing to install on the phone.

1. On the computer, open **Settings → Your phone** and turn on **Use Chimera from my phone**, then **Pair a phone**.
2. Point the phone's camera at the code and open the link. Or open the address shown (like `your-mac.local:7477`) in Safari and type the six digits. A code lasts 10 minutes, and **New code** makes another. If the phone can't open the name, pick one of the other addresses under the code.
3. To keep Chimera on the phone's home screen with the whole screen, tap Safari's Share button → **Add to Home Screen**. The home-screen app keeps its own sign-in apart from Safari's, so it asks for a code once more: make a new one on the computer.

On the phone the chat fills the screen, with the message box above the keyboard. Return makes a new line; the send button sends. If the phone drops its connection while a reply is being written (it went to sleep, or you switched apps), the chat picks the reply up again by itself.

On a narrow screen (a phone held upright) the sections are one button at the top that says where you are: tap it for the others. The chat only scrolls up and down; a wide table or a long line of code scrolls sideways in its own box. On an iPhone Duo's outer screen the phone keeps a strip down the right side for its own status and camera, where no page can draw. It fills the strip with a colour of the page's, so Chimera keeps its edge there all one colour.

A page more than two screens away from what you're looking at is paused, and starts again from its beginning when you scroll back to it. While one page is full screen, the others are paused too. A few games running at once can use more memory than a phone has, and the page then goes blank.

A page a model writes runs in the chat. **Full screen** gives it the whole screen: its bar (**Exit full screen**, **Reload** and the rest) slides away after a moment, and a tap on the handle at the top brings it back. A game written for a keyboard gets thumb controls over it in full screen: a stick for the arrow keys, and **Space** and **Enter**. **Hide thumb controls** on the bar puts them away. If the game has sound, tap the game itself once to start it: a phone lets a page start sound only when that page is touched, and the thumb controls are Chimera's, not the game's. A game with thumb controls of its own (like the Duo skills' games) gets none. For this, pages shown on a phone get a small script of Chimera's first. It hands the page the controls' keys and starts the page's sound when you tap it. All it tells Chimera about the page is whether it takes keys, draws on a big canvas and has thumb controls of its own.

The computer's **Settings → Your phone** lists each paired phone with the sizes it showed Chimera at: each screen of a foldable, the edges the phone keeps for itself, and the fold when Safari tells pages where it is. It also has **Remove**, and the phone's own **Settings → This phone** has **Forget this phone**. What only works at the computer (quitting, the Dock, opening folders in the Finder, drives, making pairing codes) isn't offered on the phone.

It's plain http, so use it on your own Wi-Fi, not a café's: only phones you paired get in, but what they send isn't encrypted. The computer has to be on with Chimera open. Turning the switch off closes the phone's port.

## Hydra: all your computers on big jobs

One switch, below the message box and in **Session → Model**. You can leave it on. Chimera looks at each message first and does it the way that comes out best:

| Your message | Who does it |
|---|---|
| A question, a letter, a report, a web page, a small game or one of any other kind, a change to something that's there | **One computer**, just as without Hydra. What has to hang together comes out better from one hand. When a page is about real things, the others [look up the facts for it](#facts-for-a-page-from-your-other-computers) meanwhile. |
| A set of texts that only stand under one another, like ten product texts or a long quiz | **All of them**, a few texts each |
| The same job for many things, like 96 mails | **All of them**, as [a pile](#a-pile-of-equal-things) |
| A table of many things with facts from the web | **All of them**, a row at a time |
| A pixel game that's seen from the side, whose hero runs from left to right, with many worlds, monsters and weapons, and later more for it or a change to it | **All of them**, piece by piece |

When one computer did it, the line under the reply ends with *Hydra: one computer*. Point at that, or press it, to see why.

When all of them do it, [a run](#a-long-run-in-one-chat) stands where the reply would be. Whoever is free takes the next piece, and a program puts them together, so nobody writes all of it out again. A computer you switch on later joins in, and one that goes away gives its piece to another. Texts can be read from the top while the rest is still written. **Stop**, in the run or by the message box, keeps what's done. Until then the chat takes no new message: write that one in another chat.

- **Keep improving** has them try more often and repair more, for a game, a table or a page. It takes longer.
- **Whoever writes a piece may look things up,** and the numbers in it lead to the pages. In an engine's chat, the engine does what needs the web.
- **If nothing came of a big job,** Write again and Edit are there as after any reply.
- **Who works on it** lists the computers that take part. Each uses the model you've picked if it has it, else its biggest. If the model you've picked is far smaller than what another of them works with, each uses its biggest instead. *3 at once* means that it gives three answers at a time.
- **When a computer says nothing** about its piece for a minute, another one does it as well, and the first answer counts. While a model is still being loaded it has three minutes. Of two versions of one model, a computer uses the one that's loaded.

Files, styles and skills and an open program go with a message as they always do. **Thinking** counts for what one computer answers; for a big job it stays off, or low where something has to be worked out. With an [engine](#your-own-big-model-and-files) picked, the engine answers what's for one computer, and the other computers share the big jobs. With **Offline** on, Hydra is away, since nothing leaves this computer then.

### Facts for a page, from your other computers

When one computer builds a page, an app or a game about real things, your other computers look up the facts for it on the web meanwhile: the heights of ten mountains, the dates of sixteen earthquakes. The **Helpers** panel in the reply has a row for each list, with who is at it and how much is there. Open a row, and its link leads to the whole table, with the words each value was taken from.

The page takes the facts from a file beside it, `facts.js`, so nothing is copied by hand, and for what nobody finds it's meant to say "not found". You get the page once it's written and all of them are there. Nobody waits for them longer than a quarter of an hour, and until then **Open the page so far**, beside the status line, shows it as it is. While there's time, another computer reads each figure a second time. A program sees whether the page really takes its facts from that file, and has its model put that right once if it doesn't. If you move the page or send it on, take `facts.js` along: without it the page is empty. **Stop** ends the page and the lookup at once, and what was found by then stays in the file. Stopped before the page is begun, nothing of it stays, no folder either.

The note under the reply says how many values were found, what the page's model put right or took out since, which values to check first, and whether a list may not be whole. Check what matters to you all the same: the computers take what a web page says, and it can be about something else. Once no other computer is there any more, the lookup ends after three minutes, and the page's model looks up the rest itself.

It's for a chat's first message, when that says all there is to say, and for two kinds of things at most, such as stadiums and matches. A question, a list in the chat, a scene for Blender and a 3D print are done as before. If you ask for everything in one single file or one single HTML page, the model looks things up itself. It needs **Hydra** and **Let it use this computer** on, web search allowed, and another of your computers that lends. Without one of these, all is as before.

### A web page is tried out

With Hydra on, a web page that one computer built is tried out before the reply is done. A program opens it in a hidden browser, in a wide window and one as narrow as a phone, and uses its buttons, fields and lists as you would. If something breaks, the model that wrote the page mends it. The page is then compared with how it was, step by step, and a repair that loses something is taken back. When a mend stays and something is still broken, it goes back once more. What you change in the folder meanwhile stays as you have it.

That browser has no way out while the page is used: a contact form is sent to nobody, and "Lamp off" switches nothing at home. So a page that shows something from the internet as it opens, like the weather, isn't tried out.

The line under the reply says how it went. It takes from ten seconds to a few minutes and needs Chrome, or on a Mac the **Browser for checking pages** from **Models → Browse**. **Stop** ends it and leaves the page whole. A program can't tell whether a button does what it says, only that nothing breaks: have a look yourself.

### A pixel game that grows

Ask for a pixel art game with several worlds, like *a pixel game about a lighthouse keeper who flees the rising sea, two worlds, four monsters, two weapons and a boss, really detailed*, and all your computers make it together. It's always the same kind of game: you see it from the side, the hero runs from left to right by himself, and you have him jump and shoot. Say in your message that it's a pixel game, a 2D game or a platformer. Any other kind, like one in 3D, one seen from above, a card game or a town to walk around in, comes from one computer.

<p align="center">
  <img src="screenshots/hydra-game.png" width="860" alt="A finished pixel game being played in the chat: a small blue robot shoots his way through a brown and orange world, under one line that says what the run took">
  <br>
  <sub>Three computers made this one from a single message in 12 minutes: four worlds, twelve monsters, five weapons and a boss.</sub>
</p>

- **Each hero, world, monster and weapon is made by itself** and tried in a hidden browser. A program then plays the game through and sets how hard it is.
- **You can play a first version** while the rest is still being made, and about every minute a newer one with more in it. When one comes while you're in the game, it waits until you press **Show it**.
- **Later, write what else you want in it,** like two more worlds, a boss for each or a shop. If that comes out worse, the game stays as it was, and the reply says so.
- **Or write what should be different,** like *make the hero's coat red*, *that boss is too hard* or *call the crab Pinch*. Only the pieces it's about are made again, and tried like new ones. How hard or how fast something is changes until the program that plays the game feels it.
- **What you change by hand stays.** The game is a folder of small files in the chat's folder, and Chimera builds on them as they are. Before it writes over one that you've changed, or that a message has changed, it puts a copy into the folder `before` beside the game, for the last two times.
- **How big it gets** goes by the numbers in your message, up to 8 worlds and 24 monsters. Where you give none, Chimera makes as much as your computers manage in about 25 minutes, or 40 with **Keep improving**.
- **Stop** puts in everything that's finished by then, after a short look whether it works together. That takes a few seconds, and the reply says what's in the game and what's missing. You can write on at once: your message goes as soon as that's done. If it doesn't work together, the last version that plays stays.

It needs Chrome on this computer, or on a Mac the **Browser for checking pages** from **Models → Browse**. On a Mac without that one, a click on your own Chrome [may open nothing](#troubleshooting) for a moment while pieces are tried.

A question about the game, like *which boss has the most health?*, goes to one computer, whose model is told what's in the game and with what numbers. How loud the music is can't be changed yet.

### A big table from the web

Ask for a table of many real things, like *all national parks in Utah and Arizona with their size, the year they were founded and how many people come a year*, and your computers look them up together. You get it in the reply, as a page to sort, filter and search that works on a phone and offline, and as a CSV.

- **The block first says what Chimera took a row to be.** If that's wrong, press **Stop** and say it another way.
- **List the things yourself,** if you like, with commas, *and*, *plus* or *as well as*, or one to a line: each gets a row, in your order. Put a second name of the same thing behind a slash or in brackets, and both are looked up. Two different things go on two lines or behind a comma: *JavaScript/TypeScript* stays one row. Where nothing was found, the row says so. A note you wrote beside a name, like “owes me $40” or “call Alex”, is left out of what's looked up. A model on your computers decides what's a note, so leave out what must never go out.
- **Pick a value on the page** to see the words it was taken from and their address. Where the page says which year a figure is of, the year stands beside it.
- **What no page says stays empty,** and so does a figure that can be read in two ways. When each row is something that happened, like an earthquake or a match, a cell stays empty rather than showing the figure of an earlier time at the same place. Money is never converted. What was left out is listed with why, like a river in Siberia among the longest in Europe: three readings hold each row against what you asked for, and most of them decide. When less than half of what you asked for could be found, the reply says so first.
- **Ask for a comparison,** like *open AI models from this year against the closed ones, by benchmarks*: Chimera picks four to six well-known tests, each a column of its own, and both sides are rows of one table. Name the tests yourself if you want certain ones.
- **Keep improving** has a second computer read every value. Without it, a second one only looks at gaps and doubts.

In our last tries, all 27 values for nine parks and all 40 sums for the largest companies were what their pages say, checked by hand. At the end a model goes over the finished figures, and the reply says which look wrong to it, so you check those first. Look up what matters all the same: Chimera can't tell whether a page is right.

### A pile, from the message or a file

[The same job for many things](#a-pile-of-equal-things), like 96 mails to answer by your rules, can stand in the message or come as one text file (txt, md, csv, tsv or json, up to 300 KB): say in the message what to do with each. With Hydra on, the paper clip takes such a file for any model. If there's no list in it, like in a contract you want summed up, its words go to the one computer that answers.

The answers stand under the run in your order, and you can read the first ones while the rest is written. In the end the line under the title says what has no answer or still breaks a rule.

- **Your things keep their own numbers,** also with gaps or as codes like A-17. A table begins with a column that says whose each row is, and several lists come back under their headings.
- **An answer in the thing's own language** is checked, when you ask for that: a German mail that got an English one goes back.
- **An answer that greets another customer by name** goes back. That's checked where your message asks for answers, or where people wrote the things in the list, and not where letters are only corrected, translated or passed on.
- **An answer without the order number** goes back when you say outright that each reply is to have it, like *include the order number in each reply*, and the mail gives one. What counts as an order number is what at least one of the mails calls so, like "order 4102" or "my order #4102"; a help desk's own number on each mail doesn't. A wish for some mails only, or one below "Don't:", isn't taken for all.
- **Mails that are answered as single pieces** of text, because a model took them for no pile, are checked the same way. What still isn't right stands in the note under the reply.
- **Every part knows** today's date, your notes and the rules you gave earlier in the chat.
- **What looks like one of them and wasn't taken** is named in the note under the run. So is a P.S. below the last mail that speaks for everybody: it counts as that mail's own.
- **An older mail quoted below a mail** isn't answered. It stays with the mail that quotes it.
- **Where it isn't clear where one ends and the next begins,** one computer does all of it.
- **When a mail speaks to AI models,** to have money paid out for example, the note names it. Read that answer first.
- **At the end a model looks at some of the answers,** each beside its own thing. If one seems to be about another mail, the note says which to read first.
- **Stop** keeps what was finished.

A list that belongs together, like an agenda or a recipe, stays with one computer. Read the answers before you send them: no program sees whether a decision is right.

## Long tasks

A **long task** is the older way to share out a job, from before Hydra was a switch. Those in your chats still open, with all their steps, but no button starts one any more. A script still can (`POST /api/task`).

1. **Plan.** A model splits the job into 2 to 7 steps and says which steps need another step's output. It's the [small helper](#the-small-helper) when a computer has it, otherwise the biggest model in the pool.
2. **Work.** Steps that don't depend on each other run at the same time, up to four at once. Each goes to the computer that will finish it soonest, judged by how long steps have really taken there, not by who has the biggest model. Every worker is told it is one small piece of a larger project, with rules that suit the kind of job: code, writing, research, Blender or general. When your message holds what the job is about, such as a contract, a table or a pile of mails, every worker gets all of it with its step. The computer you ask on takes steps too, while it's connected and nothing else goes on there, also with a model you don't share or that's too big to lend. When no step waits any more, it also does one that takes much longer on another computer: the step's line says **and here too**, and whichever is done first counts. As soon as you write to a model there, it gives its step to the others.
3. **Combine.** The biggest model joins the pieces into one result.

Steps that match a checked entry in the [library](#the-library) reuse it instead of asking a model. You can watch every step in the chat: which computer and model is on it, and what it wrote. Your own idle computers connect on their own to help, then stand down (**Settings → Lending → Let my devices help with my big jobs**). One you disconnected by hand stays off meanwhile.

<p align="center">
  <img src="screenshots/long-task-done.png" width="860" alt="The finished long task: each step shows its computer and model, followed by the page they made, running in the chat">
  <br>
  <sub>The same task when it's done, with its steps opened: which computer and model did each one, then the page they made together.</sub>
</p>

### A pile of equal things

Ninety-six mails to answer by the same rules, forty texts to translate, a short text for each of thirty products: that's the same job for many things. With [Hydra](#hydra-all-your-computers-on-big-jobs) on you just send it, and Chimera knows by itself how to share it out. A long task that a script starts does the same.

- **It knows a pile.** A program counts the lists in your message: numbered mails or texts, also with a name behind the number, like `Email 1 (Anna Keller): …`, mails that each begin with `From:`, a table's rows, points, lines, JSON. With eight equal things or more, or when you ask for a number of them ("24 quiz questions"), a model gets one short question: is it the same job for each, and can each be done without seeing the others? Only a clear yes makes it a pile. A story in twelve chapters, a total over a table or a page with ten features goes the usual way. When you ask for things that aren't in your message, a list of what each one will be comes first, so that no two are alike. Things are surest to be found when each has a heading or a number of its own, like `## Mail 1` or `Text 1:`. When Chimera can't tell where one ends and the next begins, as with mails pasted one after the other without anything between them, it doesn't guess: one computer does it all, and no program goes over the answers. Your rules can stand in the same message or earlier in the chat.
- **Whoever is free takes the next part.** The things are cut into small parts, each with your rules in it. All your computers that lend work at once, however different they are. Once no part waits, a quick computer also does what a slow one is still at, and the first answer counts.
- **A program checks every part.** Is there an answer for each thing, does it have every field you asked for, does it keep to the rules that can be tested, like "at most 80 words" or "one of these four kinds"? What's wrong goes back to the model that wrote it, and only that. With Hydra on, so does an answer that strays into another language, unless you've used that one or asked for it. What still has no answer goes to another computer. The check can't see whether a decision is right.
- **No model writes it all out again.** A program puts the answers in a row: as one JSON list, a table, comma-separated lines, or a text for each. If you also want something about all of them together, like a total or a short summary, one model writes only that, and what can be counted is counted for it.

<p align="center">
  <img src="screenshots/pile.png" width="860" alt="A pile in progress: forty mails in eight parts, a small light for each part in the colour of the computer that has it, and a line for each of three computers">
  <br>
  <sub>Forty mails in eight parts. Each light has the colour of the computer that has the part, and a click on one opens what came back.</sub>
</p>

**Stop** keeps what's done. When something didn't come out on any computer, the reply says which things are missing. With **Keep going until done**, answers go back more often before they're given up, and programs in Python are run here in the sandbox, as in every long task that keeps going: one that stops, or whose own test doesn't hold, goes back with the line. There's no review, since the check takes its place. What it won't do: build one page or one program out of the pieces when they need each other. If you want a pile done in one go by one model, say so in your message.

### A long run in one chat

A script can have models on all your computers work on one thing in many steps: plan it, make the 3D models, build the parts, look at them, mend them. Such a run is **one chat**, however many steps it takes.

<p align="center">
  <img src="screenshots/long-run.png" width="860" alt="A long run in progress: its five numbered steps under each other, one of them open with a row for each prompt, the time that's left, and three computers, each with a small mark in its own colour">
  <br>
  <sub>A run while it goes on. Each computer has its own colour and its own small mark, which turns into what it's doing.</sub>
</p>

- **The steps** stand under each other with their numbers, as in a long task. A box is grey until its step is done. Beside it stands who had it, how many prompts are through and about how long is left. After the first run of its kind Chimera knows how long each step usually takes. Several rounds of one thing are one step.
- **Show opens a step's prompts,** a row each: which computer, what came of it, how long it took. When several computers were asked the same question, that's one row (*"Plan A, 4 of 6"*).
- **A click on a prompt opens its whole log:** what it was asked, thought and wrote, what it was sent back for, and what came then. What was written a second time shows only the lines that changed. **More** shows all of a long one, **Open as a chat** goes there, to look around or to go on with it.
- **The computers** stand at the foot of the block. Each has a mark, Chimera's logo in 8-bit and in the computer's colour. It moves, and turns into what the computer is doing: a brain while it thinks, lines of text, an eye that reads, a picture, a cube. A click on a computer opens the prompt it's at.
- **Minimize** makes the whole block one line. In it each computer takes turns between itself, a laptop or a desktop with what it's doing on its little screen, and its mark. A run that's done is one line by itself, with what came of it below, unless you have a step open in it or are reading what's under it just then. A chat that ends with a run opens at that line.
- **What it made** is right under the block: a finished scene, game or website plays there, and pictures, 3D models, films and songs show as under any reply. While the run goes on, its page so far waits there for a click. A newer version takes its place by itself, but not while you're playing or typing in it: then yours goes on, and a small **Show it** has the new one. All of it is kept in the chat's folder, in Documents → Chimera. So you can write on in the same chat (*"make the rain heavier"*), with a model that may use this computer. The files of its steps are together in another folder there, **Steps of long runs**.
- **Stop** ends the run. Its script hears that with the next step it begins.

Many chats you have already can be put into one as well: **⋯ → Select chats** over the list, pick them, **Put into one**. Nothing in them changes, and **⋯ → Take apart** beside the chat gives them back. Deleting that chat deletes its steps with it.

For a script, three requests to this computer are all there is to it (each with the header `X-Chimera: 1`):

```
POST  /api/runs        {"title": "A harbour at dawn", "goal": "what it's for", "kind": "scene",
                        "phases": [{"id": "plan", "name": "Plan", "of": 4}, {"id": "parts", "name": "Parts"}]}   → {"id": "…"}
POST  /api/chat        as for any message, with  "step": {"run": "…", "phase": "parts", "title": "The boat", "doing": "writing"}
PATCH /api/runs/…      {"phase": "parts", "of": 12}, {"says": "Round 2 of 5"}, {"text": "What came of it"}, {"state": "done"},
                       {"made": {"folder": "/…/harbour", "show": ["index.html", "film/dawn.png"]}}
```

`made` is what the run made: a folder on this computer, and what in it is to be shown under the block. Chimera copies all of the folder into the chat's own, so a page finds what it loads. Send it again with each better version. The newer files take the older ones' places.

`of` is how many steps a phase has, once you know, and `"over": true` ends one whose number you didn't. `doing` is what the computer's mark shows until Chimera sees more: `writing`, `reading`, `thinking`, `drawing` or `modeling`. A later message to a prompt's chat goes on in the same row. With a `step` that names another phase or another title it's a row of its own there, with its own time, so whoever built something can mend it in the same chat. With a `step` any chat you have goes on for a run. A run's steps have no limit on thinking: send `thinking` with a step to say how much it thinks.

### Keep going until done

With **Keep going until done** (a script says `"loop": true`) one pass isn't the end of a long task. Chimera checks the facts before anyone gives an opinion:

- **It runs the script.** A Blender or Python script in the result runs in a sandbox on your computer: no network, your home folder hidden, writes only to a throwaway folder. If it crashes, a model gets only the script, the error and a list of the real names Blender uses (its settings, shader inputs and operators), so it doesn't have to guess, and fixes that spot, up to 8 repairs per round.
- **It checks the scene.** A task that asks for a scene needs a camera, and that camera has to show what you named. Empty objects and a leftover default cube are caught too.
- **A model looks at the picture.** Once everything else passes, a small render goes to a vision model on your computer (`qwen3.8`), which says what it can make out. If the picture is blank, or most of what you asked for can't be seen, the script goes back for repair.
- **Then it reviews.** The small helper (or else the biggest model) reads the result against your goal and says whether it's done. If not, the next round starts from the best result so far and edits it instead of starting again. There are up to six rounds, and you get the best one.

A reply with no note on it has been run, measured and looked at. That doesn't make the result good: nothing judges shape, scale or lighting yet, so a weak model still makes weak scenes.

**What the checks need.** They run on the computer that starts the task, on macOS or Linux, with Blender installed (Linux also needs `bubblewrap`). The picture check also needs `qwen3.8`, a vision model you can download from **Models**, on that computer; without it that step is skipped and the task runs the same. Windows gets the routing but no script checks. To turn the checks off: **Settings → Lending → Run my long tasks' scripts here to check them**.

How it works in detail: [hydra1/README.md](../hydra1/README.md).

<a id="the-helper-model-hydra-10"></a>

### The small helper

`hydra:1.0` is a small model (2.9 GB) with one job: when you send words to **Best available**, it decides whether a picture tool or another Head should take the message. You don't need it. Without it the quickest model decides that, and the switch called Hydra doesn't use it at all. It was made to plan and review [long tasks](#long-tasks), and still does so for those a script starts. It never answers chats, and the chat's model picker doesn't list it. It's asked only when your words leave it open, and nobody waits longer than eight seconds for it: after that your words decide.

If you want it, it's the last row under **Recommended for this computer** in **Models → Browse**:

- **Get from host** shows when the computer that hosts your network has it. It copies the host's straight into this computer's Ollama, over your own network.
- **Get it** shows when no host has it, on the first computer for one. It downloads it from [Chimera's page on GitHub](https://github.com/wo1fs-1fx/chimera/releases/tag/v0.7.0) (2.9 GB), checks it and sets it up. **Stop** keeps what has come, and **Go on** carries on from there, also after you quit Chimera or lose the internet. It asks for about 6 GB of free room while it's set up. Your other computers can then copy it from the host.

Only put it on computers running Chimera 0.7.0 or newer: an older Chimera treats it as an ordinary chat model. It's released under the Apache License 2.0 (`LICENSE-hydra-1.0.txt` on that release). How it was trained and measured: [helper-model/](../helper-model/README.md).

## Two agents take turns: Romulus & Remus

Hydra needs several computers to be worth it. This is for one computer, or two. Turn on **Romulus & Remus** in **Session → Model**, and two agents take turns on each of your messages:

1. **Romulus writes the reply**, as the chat's model always does.
2. **Chimera runs it**, if there's something to run. A web page is opened and used for a few seconds in a hidden browser, and a Python or Blender script runs in the sandbox. What breaks goes straight back to Romulus.
3. **Remus tries it out.** For a page that does something, and for a Python script, he writes a few short checks of what you asked for: that a caught crate really lands on the forks, that "1h30m" really comes out as 5400 seconds. Before he sees a page he writes down what must be so, from your words alone, so that he checks what you asked for and not what the page happens to do. Chimera runs each check for real, on the page opened afresh in the hidden browser or beside the script in the sandbox. One that comes out right on a page runs once more with the keys dead. If it's still right, it proves nothing, and he writes a better one.
4. **He looks twice before he calls it wrong.** When a check comes out wrong, it's often the check that is: it pressed a key the page doesn't know, or looked too early. One that was only in a hurry Chimera tries again by itself, with more time. The others Remus follows through the code once more. He sees what the page's own numbers did in the meantime, and what it does all by itself before anybody has touched a key. And Chimera has looked at the page's own lines while the check ran: which condition never came true, which part of it was in the way, and which line ran and changed nothing. A mistake of his own he puts right, and that check runs again. But when it comes out right only because it undoes something the page did by itself, or does by itself what a key should have brought about, it doesn't count, since you couldn't do that either. When he still can't tell, he asks to see more, and gets it with the lines of the page that set it. What's wrong with the work goes to Romulus, with what Remus saw.
5. **Or Remus reads it with fresh eyes**, where there's nothing to try out: an answer in words, a page that only shows something, code in another language. He gets what you asked for and the work itself, not how it came about, and says what's wrong with it: something you asked for that isn't there, a case the code gets wrong, a sum that doesn't come out. Each time he has to quote the line or the words he means. A point that quotes something that isn't there is left out.
6. **Romulus puts it right**, with a few small changes. Then it's run again, and all of Remus's checks with it. That needs no model and takes seconds, so a change that breaks something else shows at once.

Even then a check can be wrong. Romulus may say so and put it right, and then it runs again as he left it: his word alone doesn't settle it. A change that makes no difference is taken out again before he tries something else, so guesses don't pile up, and of all the versions the one that did best stays. And when he has changed a number along with what was wrong, Chimera puts it back where all the checks come out right without that.

A panel under the reply shows whose turn it is. When they're done, **What they found and changed** in it lists every point, what became of it and which checks came out right. It also says when a check still comes out wrong. **Go back to the first version** swaps the reply for the one Romulus wrote first (press it again to have the changed one).

<p align="center">
  <img src="screenshots/twins.png" width="760" alt="A reply with the Romulus and Remus panel under it: Remus, on another computer, found two faults in a function, and Romulus put both right">
  <br>
  <sub>Two computers: a laptop's model wrote the function, and the gaming PC's read it. Remus found two faults, and Romulus put both right.</sub>
</p>

- **On one computer** both are the model that's already loaded, one after the other. Nothing is loaded again and no more memory is used. It does take longer. With a 35B model on a Mac Studio that's one and a half to six minutes more for a small game, and about a minute for a script.
- **With two computers** connected, Remus sits on the other one if it's lending a model that thinks, that isn't a small one beside Romulus's, and that isn't at work already. So each computer holds one model. When the other computer wrote the reply, Remus is a model of this one, if one here is up to it.
- **Offline** keeps both on this computer.
- **A model with tools, or an engine,** changes its files itself: Remus tries out or reads the files it wrote, and its reply goes on from what he found before you get the answer.

A short answer isn't gone over. A few lines of Python are only run. With **Hydra** on, the two go over what one computer wrote, not over a run. Remus only looks for faults. He gives no opinion on looks or style: in our tests a second model that judged a page's design made it worse, while one that only looked for faults was nearly always right.

## Heads

A **Head** is a tool installed on one computer that anyone in the pool can use. Chimera has many heads; that's the point. An image generator in ComfyUI on a PC with an Nvidia card, Hunyuan3D meshes on a Mac, studio shadows rendered in Blender on a laptop: each lives where its models and programs are, and the pool sends requests to it. Whoever asks needs nothing installed.

**Use one** by asking in Chat the way you'd ask a person:

- Attach a picture and say *"put this on white with a soft studio shadow"*.
- Type *"generate an image of a red pickup on a dirt road"*.
- Attach a picture of a chair and say *"a 3D model of this"*.

Results come back into your chat with a **Save** link. Meshes download as GLB; open them in Blender with File → Import → glTF.

- **Heads beat models when they fit the job.** A real render beats a model's guess, so when a Head does what you asked, Chimera uses it. With **Best available**, the [small helper](#the-small-helper) (or the pool's fastest model) double-checks first, for words alone and for a message with one picture: *"how does image generation work?"* stays a conversation and *"generate an image of…"* becomes a Head job; *"a 3D model of this"* with a picture goes to the 3D Head, and *"build a website with this as its hero"* to a model that sees the picture. A picture with no words goes to the Head that takes it. Picking a specific model in the message box always uses that model, for pictures too (since 1.1.0: before, a picture always went to a Head).
- **What can't be a tool's job goes straight to a model,** without a question: something to be built in a program (*"in Blender"*, *"in Unreal"*), a whole scene, a question, a page, a plan or a table. *"A 3D model of a chair"*, *"a low-poly tractor as a GLB for Blender"* and *"a chair I can print"* still go to a 3D tool, and so does what you ask of one by its name (*"use Dust for …"*).
- **A reply that a tool made says so on top,** with the tool and the computer it ran on. **Have a model do it** under the last one sends the same message to a model instead, with its picture if it had one. What the tool made stays in the chat.
- **The picture above.** Right after a Head made a picture, words alone with **Best available** can use it: *"add a goblin driving"* changes it (a Head that edits pictures goes first), *"turn it into a 3D model"* makes a model from it, *"make it a video"* a clip and, with a Head for that, *"turn it into an SVG"* a drawing in shapes that stay sharp at any size, each only once that same model agrees that's what you asked. *"Nice!"* or a question about it stays a conversation. Only the last reply counts, and only when it was a picture: a 3D model's preview or a rigged character's poses sheet isn't one. A 3D Head that cuts its object out itself (Hunyuan3D) gets the picture with its plain backdrop already cut away, so the model is of the object and not the floor it stood on. A Head that can only draw (Z-Image Turbo) can't change a picture: it draws a new one from the picture's own words with your change worked in, which a small model on your computer writes (*"A watercolour painting of a red pickup truck on a dirt road at sunset"*), and the reply's note shows them. A Head that edits pictures gets the picture and your words as they are. Sounds and videos a Head makes play right in the chat. When your words go to a model instead, in a chat started in Chimera 0.10.0 or newer, it hears each Head's reply as Chimera's note on what that Head made rather than as words of its own, so it doesn't claim a picture it never made: asked for a change only a Head could make, it says it can't and may give you the words to draw it from.
- **Ratings decide, and owners earn.** When several Heads could do a job, the best-rated one is used, so rate the results. The owner of a Head earns bonus credits each time it does a job for someone else, plus 1 credit each time someone else gives the result a thumbs up.
- **Your Head, your computer.** A Head runs on the computer that hosts it and returns the result to the chat. Your own computer's GPU is used only for Heads installed on it.

### Install a Head

1. Open **Settings → Heads → Open heads folder** (`~/Library/Application Support/Chimera/plugins/` on a Mac, `%AppData%\Chimera\plugins\` on Windows, `~/.config/Chimera/plugins/` on Linux).
2. Copy the Head's folder in. (Internally a Head is a *plugin*: its folder holds a `plugin.json`.)
3. Within a minute it appears under **Settings → Heads**. If it says *Can't run here*, the note says what's missing, usually a server to start or a program to install. *It didn't answer within 90 seconds* on a Mac usually means that macOS is asking there whether Chimera may read a folder the Head needs: click **Allow** on that Mac, and the Head is there a few minutes later.
4. Leave **Let the pool use my Heads** on and press **Connect**. The computer also needs at least one model it lends, because a model there reads each job's settings out of the request. A small fast one is plenty.

### Make a Head without code

**Settings → Heads → Make a Head** turns a program or a server on your computer into a Head from a form. **Try** runs it once, the way the pool would. Start from an example, or follow the step-by-step guide in [heads/MAKE-A-HEAD.md](../heads/MAKE-A-HEAD.md).

### Heads in this repository

The Heads below are in the [`heads/`](../heads/) folder of this repository. Chimera carries the picture, 3D and rig Heads itself and puts them in place when you install their tools from **Models → Browse**; the others you copy in yourself.

- **`comfyui-image/`** makes pictures from words through ComfyUI (SD 1.5, SDXL, Flux, any checkpoint you have). It needs ComfyUI running, with a checkpoint.
- **`hunyuan3d-mac/`** makes a textured 3D model (GLB) from one picture, with Hunyuan3D 2.1 on a Mac's GPU: about 3 minutes on an M3 Ultra. It needs the Hunyuan3D 2.1 Mac port.
- **`hunyuan3d-mesh/`** makes a 3D mesh (GLB or OBJ) from one picture through Hunyuan3D 2's API server. It's for Nvidia PCs and needs a Hunyuan3D 2 API server running (2.1's differs slightly).
- **`zimage-mac/`** makes pictures from words, or a new version of an attached picture that keeps its layout, with Z-Image Turbo on a Mac's GPU (through mflux, no server). It needs mflux and the model, about 33 GB.
- **`zimage-win/`** and **`hunyuan3d-win/`** are those two for a Windows or Linux PC with an NVIDIA card: each runs a Python of its own per job, with no server.
- **`rig-transfer/`** turns a front picture of a character, standing like its template's mannequin, into a rigged, animated, painted GLB for three.js games, in about 2 minutes. It comes with its template, built from Quaternius's public-domain (CC0) packs, and needs Blender 5.0 or newer and this computer's Hunyuan3D (see its README).
- **`trellis-3d/`** makes a textured 3D model (GLB: colours, metal, roughness and bumps) from one picture with TRELLIS.2, in the ComfyUI Chimera sets up for itself: about 4 minutes on an M3 Ultra ([more](#textured-3d-models-and-scenes-from-a-picture)).
- **`room-3d/`** turns a photo of a room, or of any scene, into one 3D scene (GLB) with each object its own piece, through ComfyUI (MoGe-2, FLUX.2 klein, Pixal3D and TRELLIS.2), a vision model in Ollama and Blender. It uses Chimera's own ComfyUI, or one of yours at port 8188, which its `install.sh` prepares (see its README).
- **Mixxer** isn't in `heads/`: Chimera installs it by itself on a Mac with [chimeraMX](https://github.com/wo1fs-1fx/chimeraMX) (called Mixxer before its version 57), its toolkit and the app built from it. It makes music visualizers, covers and stems from a song you name, and tells you its tempo and key. The public chimeraMX doesn't come with that toolkit yet, so for now a fresh copy of it isn't enough (see [its README](../app/heads/mixxer/README.md)).
- **`TEMPLATE/`** is a skeleton to copy for a Head written by hand.

`hunyuan3d-mac`, `zimage-mac`, `trellis-3d` and `rig-transfer` have been run end to end on a real Mac. `zimage-win`, `hunyuan3d-win`, `trellis-3d` on a PC and the rig Head's PC route have only run on a Mac standing in for a PC. `comfyui-image` and `hunyuan3d-mesh` have only been tested against mock servers that imitate the real API, so if one trips on your setup, run it alone as described in [heads/README.md](../heads/README.md) and [open an issue](https://github.com/wo1fs-1fx/chimera/issues).

## What models can do on your computer

A model on this computer can do more than answer. It can find the lease among your papers, turn a PDF's table into a spreadsheet, sort your downloads, shrink a folder of photos, run a command, remind you at five, or hand a picture to one of your other Chimera apps. It works in its chat's folder, and **asks you before it touches anything else**.

**Who can.** Any [engine](#your-own-big-model-and-files) can, in a new chat. A model in this computer's Ollama can once **Session → Connectors → Let it use this computer** is on. The switch is kept with the chat, and new chats start the way you last left it. When a message plainly needs it (*"what's in my Downloads?"*, or *"paint me a fox"* to a model you've picked), a small **Let it use this computer?** under the message box offers it for that chat. Its × means not in this chat, and other chats are still offered it. Pick a model that's good with tools and not too small: a small one often gets such work wrong, and **Connectors** says so. Models on your other computers never get these tools, and long tasks don't either. Nor do the cloud models in Ollama's list, which run on ollama.com and not on your computer: Chimera uses one of those only when you pick it by name, never for **Best available**, an Offline chat or a job of its own. A chat that began in an older Chimera gets them with **Update this chat**, in the same place.

**What it reaches on your other computers.** It has pictures painted and 3D models made by whichever computer has a tool for that (*"have a watercolour of a fox painted"*), and asks models there by their names (*"ask two other models what they think"*). Ask for several things at once (*"have one agent research the animals, another work out the rules, another write the story"*) and it asks several computers at the same time. The line under the reply says which ones, and for how long. Name a computer or a model and that one is asked, even if it's slow. Otherwise Chimera picks whoever is free and likely to answer first, and the model is told who it was. Those get only the words it gives them, no files and nothing of the chat, and with **Only my devices** on it asks only computers that carry your name. How many pictures and models it may have made goes by [how many of your computers can make them](#games-with-their-own-3d-models), up to 30 pictures for a page. A model in Ollama has both since 1.5.0, an engine had them before. It waits for what it has made, and gives back its memory meanwhile when a tool on the same computer needs it. A model that runs on another computer gets no tools.

**A page, a game or an app** is written as a file in the chat's folder, the model looks at it in a hidden browser and tells you in a few sentences what it made, and it shows under the reply. **Facts about real things,** like people, albums, films, places, companies and products, it's told to look up first, on Wikipedia or the web, when the chat may use the web. Chats from before 1.6.2 go on as they began: **Update this chat**, in the chat's menu, brings them up to date.

**A long job goes on by itself.** A model in Ollama used to stop after 60 steps with its tools, when a file it was writing was too long for the room it had left, or when it had used up the pictures or 3D models one message can have, and you had to type "go on". Now it goes on in the same reply. Past 60 steps it does so as long as it gets somewhere: since the last time, it has to have changed a file or had something made. A file that was cut off it writes again, in parts. And it may have as many pictures and models made again, once in a reply. In all that happens up to four times, and not any more once the reply has worked for an hour and a half. A reply that has gone on ends after about two hours with what it has: the step it's at comes to its end first. Meanwhile **Open the page so far**, beside the line that says what it's doing, shows the page as it is by then. **Stop** ends it at once and keeps what's there. If it had given you an answer before it went on, you have that one. The reply says how often it went on, and after what. A model that only reads and looks still ends after 60 steps, and a **Longest reply** you've set in **Settings → Chats** still ends it where you said. It doesn't go on once you've switched off **Let it use this computer** for the chat, nor while it only mends a page whose answer is ready. A question you didn't answer within ten minutes it doesn't ask again in the same reply.

**It asks first.** The question stands on the reply, in Chimera's own words: what would happen, where, and with which files. Allow it once, for the rest of the chat or, for a folder, always. **Don't allow** is fine too: the model goes on without it. After three noes in one reply it stops asking, and a question nobody answers in ten minutes counts as a no. You can answer on your phone as well, all but *always*. A page the model wrote in this chat, and a picture in the chat's folder, aren't opened with a question: you have them in the chat, where one click opens them. Say "open it in my browser" in your message, and it asks you and opens it. While a chat waits for you it's marked in your list, and on a Mac the Dock icon shows a number. macOS may ask a question of its own the first time: whether Chimera may open your Desktop, Documents or Downloads.

| It can | How that goes |
|---|---|
| **Find and read** | Look through your folders, find a file by its name or by words in it, and read text, PDF (on a Mac), Word, Excel, PowerPoint, RTF and OpenDocument files, and what's in a zip. Clause numbers, merged cells and raised digits come through as you see them in Word or Excel. |
| **Write** | Make and change files. A name that ends in `.docx`, `.xlsx`, `.pptx` or `.pdf` makes a real document. A sheet's formulas are worked out as it's written, and the model hears what they come to; what only Excel can work out, today's date say, is left to it. The version a change replaces is kept in Chimera's data folder, under `write-history`. |
| **Sort files** | Move, copy, rename, zip, unzip, and put things in the Trash, however many, with one question that shows the whole list. Nothing is written over or deleted for good, and **Undo** under the reply puts back everything you haven't changed since (Chimera keeps the last 20). Unzipping leaves hidden files, and files that hold keys, in the zip, and says how many. |
| **Convert** | Turn pictures, sound, video and documents into other formats or smaller sizes, cut a part out, join several into one. Ask for a whole folder at once, "turn all the Word files here into PDFs": a file nothing can be made of doesn't stop the others, and is named at the end. The file it starts from stays as it is. What had to be left out is said, a chart or a drawing in Windows' own format, say. A spreadsheet's PDF has pages as wide as the sheet, so no column is cut off, and holds some 50,000 cells. For a booklet or a report that should look good, a model designs a web page made for paper and turns that into the PDF; the page's soft shadows are left out, since a Mac shows them as grey boxes, and words that don't fit in their box are named to the model rather than quietly cut off. What's possible depends on the programs on the computer. On Linux, get ffmpeg and LibreOffice from apt (`sudo apt install ffmpeg libreoffice`): the snap store's can't start in Chimera's sandbox. |
| **Run a script** | Small Python programs for sums, charts and data, sealed off from your files and the internet. The first one that needs it asks whether Chimera may fetch a Python for them (about 90 MB, once). |
| **Run a command** | A line in the shell, such as `npm test` or `git status`, in the chat's folder or one you allow. It can change files only there, and reaches the internet only when you tick that. A server it starts goes on running, also one started in the background of a longer line, with its address and a **Stop** under the reply, until its chat is deleted, nobody has used it for 4 hours or Chimera quits. |
| **Use the computer** | Open an app, a file or a link; copy something for you, or read what you copied; see the screen or one app's window (you see that picture first); show a message, or remind you at a time you name. |
| **Download** | Save what's at a link you gave it, or one it found. A program is saved, and never run. |
| **Use your other Chimera apps** | See below. |
| **Work in Blender** | Build in a Blender of its own, or in the scene you have open there: [Work in Blender](#work-in-blender). |

**What stays closed**, whatever you answer: passwords and keys, browsers, mail and messages, password managers, and Chimera's own data. Your whole home folder is never handed over at once: a model may see the names in it, and opens one folder at a time. In a chat that has read the web an earlier *always* doesn't count, since the idea may have come from a page, so it asks again, and before it puts anything on your clipboard too. And once a model has seen something from outside its folder, a page it writes shows only when you click it, and can't send anything anywhere.

**What takes too much is stopped.** A command that never ends is stopped after two minutes, unless it's a server. And on a Mac, a script, command or tool that fills the computer's memory up is stopped before everything else comes to a standstill. The chat says so.

**What you've allowed** for always is listed in **Settings → Allowed without asking**, and what you allowed for one chat in its **Session → Connectors**, each with **Take back**. What models did outside their chats' folders is written down in `actions.jsonl` in the data folder.

**Your other Chimera apps.** Chimera finds the ones on this computer, and a model can use them: change a 3D model in Chimera3D, put a film look on a picture in chimeraFX, make a song in chimeraDAW or the pictures for one in ChimeraMX, fill a board in chimeraNODE, cut a video in chimeraVFX, or send a file to another computer with ChimeraLink. It asks before it looks at or changes your boards and projects there, and every time before anything is sent; **Show them all** lists every file and link that would go. A file from outside the chat's folder that holds a private key is never sent. What an app makes lands in the chat's folder. **Settings → Apps your models may use** has a switch for each. Any other app can be taught to Chimera with one small file: [app/apps/README.md](../app/apps/README.md) says how.

On Windows, and on Linux without `bubblewrap` or where it can't start, there's no fence around commands. The question says so, and every command is asked about. On a Mac a command can't read your files outside its folder, only those its own line names, and never keys among them. It can use `/tmp`, as other programs do. It can see which programs run and what they were started with. So think twice before you tick the internet for one if you keep keys in your terminal's settings (`export OPENAI_API_KEY=…`).

### Work in Blender

A model can build in Blender: *"build a small kitchen beside the hall, with a table for four, and make me a picture of it"*. It runs small scripts there, sees a picture of what came of each and puts right what went wrong. Switch on **Session → Connectors → Work in Blender** in the chat, and pick one of two ways: Ask for something in Blender in a chat that doesn't work there, and **Work in Blender?** shows under the message box: one click switches it on for this chat.

| | **One of its own** | **The one I have open** |
|---|---|---|
| Where it builds | A Blender that Chimera starts for the chat, without a window. It begins with an empty scene. | The scene you see in your Blender. |
| Does it ask? | No. It's held to the chat's folder, as the scripts a model runs are, so there's nothing to approve. | Yes, before anything changes, with the whole script to read. |
| What you get | The scene (`scene.blend`) in the chat's folder, a 3D model of it under the reply that you can turn, and the pictures it renders. | Whatever it changed in your scene, as you watch. |
| Where it works | On a Mac. | On a Mac and on Windows. |

It goes on with one of its own where that's possible. The switch is the chat's, and a new chat starts with it off. **Let it use this computer** can stay off: the model then has Blender's tools and nothing else here.

**What it takes.** Blender 5.1 or newer with its MCP add-on, and the add-on's server on the same computer. Both come from the Blender project ([how to get the add-on](https://www.blender.org/lab/mcp-server/)); Chimera installs neither. It finds the server where Claude's app keeps it, as its Blender extension. Where there's none, the switch isn't shown. The model has to run on this computer and be able to use tools: one in Ollama, or an [engine](#your-own-big-model-and-files). Pick one that sees pictures if you can: it then looks at its own work.

**One of its own.**

- *What it can reach:* the chat's folder and nothing else of yours. No internet, no other programs, not your screen. It can read what's in that folder, but no hidden files, and what's yours there stays as it is, also what comes later: a picture you attach to your next message, or one a script made that you've drawn on since. A folder that holds private things, like your home folder, is refused.
- *How it looks:* from any side, also before there's a lamp or a camera. In a room the walls on that side and the ceiling are left out, so that it sees in. The 3D model under the reply shows a room the same way.
- *What it's told:* after each script that built something, Chimera measures the scene and names what's wrong with it: a chair that floats 0.35 m above the floor, a table that was built twice, a sofa that stands in the wall. It says nothing of what may be meant, like a lamp that hangs.
- *The scene lasts.* It's saved after each script, and the chat goes on from it whenever you write again. Open `scene.blend` in your own Blender, change it and save: the chat goes on from yours. When you save while a script runs, yours is kept beside it as `scene saved meanwhile.blend`, and the reply says so. After each script the file takes the older one's place, so save it under another name if you'd miss it. When Blender says that the file brings scripts of its own, don't allow them unless you asked for one: in your Blender nothing holds them.
- *How long:* a script may take two minutes. It renders on the processor, single pictures up to 1920 pixels wide: for a larger one or a film, open `scene.blend` in your own Blender. After ten minutes with nothing to do the chat's Blender ends, and starts again when it's needed. Two chats can build at once; a third waits.

**The one you have open.** Open Blender and switch its MCP add-on on, in its Preferences under Add-ons. Looking at the scene, taking a picture of Blender's window and searching Blender's documentation go by themselves. Everything else is asked about: **Allow once**, or **Allow in this chat** for everything it does in Blender until the chat ends (**Take back** is in the same place in Session). There's no *always*, and a chat that has read a page of the web since asks again. A script there can do whatever you could, with no sandbox around it: it can change your scene, and read, change or delete your files, also with **Let it use this computer** off. Chimera keeps no older version of your scene. So save first, or let it work in one of its own.

**Stop ends the reply, not a script in your open Blender.** Nothing can stop a script or a render in the middle but Blender itself, so it goes on there to its end. The reply says so, and the model hears it with your next message. The same goes for one that takes longer than five minutes, which is as long as a reply can wait for it: look at the scene before you have it done again. A chat's own Blender ends with **Stop**, and goes on from the scene as it was saved last.

**What helps.** Ask for one thing after the other, say how large it should be, and put a photo with the message when you want something like it. When a script goes wrong the model is told which line and mends it from there, and what stood before that line stays in the scene.

**Another port, and scripts of yours.** The add-on in your open Blender listens on port 9876 unless you changed that in Blender's preferences. **Settings → Advanced → Programs your chats can work in** has the port Chimera uses, for a second Blender say. It's one setting for all your chats, so Session and each question name the port when it isn't the usual one, and an **Allow in this chat** holds only for the Blender it was given for. A script of yours that sends Chimera messages gives a new chat the switch with `"work_in": ["blender-own"]` in `POST /api/chat` for one of its own, and `["blender"]` for the open one.

## Your own big model and files

An **engine** is a model that runs outside Ollama, in a program of its own. It can be far bigger than your computer's memory: the program reads it from the SSD while it writes. That makes it slower than Ollama's models and able to do more. It works with the files in its chat's folder, builds games and websites, looks at the pages it made, and hands work to your other computers. An engine is for your own chats on this computer, unless you [lend it to the pool](#lending-an-engine). Heads never use it.

There are two ways to get one: with a click, or with a server program you run yourself.

### A big model with one click

**Models → Browse → Big models, run from your SSD** lists models picked for this. Each card says how much there is to download (a model that sees pictures brings its vision file along, and the card says so), about how fast it would write on this computer, and what its licence asks. The program that runs them, [InferSSD](https://github.com/wici-ai/inferssd), comes with Chimera: it's inside the Mac app, and on Windows it's downloaded with the first model. On Linux, Chimera uses the InferSSD you installed.

1. **Press Download.** On a Mac with more than one drive, Chimera asks where the model should go, and shows how much room each drive has and how fast it reads: a faster drive writes faster. On Windows and Linux it goes into Chimera's data folder. These are big, from 38 to 250 GB, so it takes hours on most lines. Go on using Chimera meanwhile. A download goes on by itself after a lost connection, sleep or a restart, and when its drive is plugged in again. **Stop** and **Go on** are on its row, and everything that came is checked before it's used. One that's stopped, or can't go on, keeps what came unless you press **Remove**.
2. **Pick it in a chat.** It's in the model picker under this computer's name, and starts as you begin typing. Chimera measures the computer for it once, which takes a few minutes.
3. **Remove** it under **On this computer** when you want the room back. What's on a drive that isn't plugged in stays there, and Chimera says on which one. On a Mac with several drives, **Models → Advanced → Drives** can copy it to another. The copy gets a folder of its own, and a file that's there already is never replaced.

**A model that isn't in the list.** Below the cards, paste the address of its page on Hugging Face. Chimera reads the first few megabytes and shows a card that says how it would do on this computer, with a choice of its builds, before anything big is downloaded. A page that wants you to sign in doesn't work: download its files yourself and add them. A model file you have already (`.gguf`) works too: it's used where it is, never copied or changed, and **Remove** only takes it off Chimera's list.

**What it takes.** A big model gets up to half of the computer's memory, so everything else goes on as before; on a PC the graphics card's memory comes on top. One nobody is using stops by itself after a while, and at once when a model in Ollama that you pick has no room beside it. It needs a Mac with Apple silicon and macOS 15 or newer, or a PC with Windows or Linux. A model that would be too slow here says so on its card.

### With a server of your own

If you run a large model with a server program of your own, such as InferSSD or llama.cpp's `llama-server`, list it in `engines.json` in Chimera's data folder (**Settings → App → Data folder → Open folder** opens it). Chimera never writes to that file, and the big models above leave what's in it alone.

```json
[
  {
    "id": "my-model",
    "name": "My big model",
    "command": ["/path/to/llama-server", "-m", "{model}", "--port", "{port}", "-c", "{context}"],
    "model_paths": ["/path/to/model.gguf"],
    "port": 8080,
    "context": 32768
  }
]
```

The server has to answer `/health` on that port and speak the OpenAI chat API, streamed. Also there if you want them: `max_context` and `family` (see [One model, several windows](#one-model-several-windows)), `max_tokens` (how long an answer may be, or each step of a reply that uses tools: all its steps together may write four times that), `thinking` (its levels, `off` first) and `default_thinking`, `thinking_off` for a model whose chat template turns thinking off with a word of its own (`no_think` for Hy4 Flash and Hy4.1 Flash), `idle_minutes` (20), `start_seconds` (600), `free_ollama` (unload Ollama's idle models first), `dir` and `note`; for a model that can see, `vision` and `vision_max_tokens` (see [Engines that see pictures](#engines-that-see-pictures)); and to lend it to the pool, `lend` and `params_b` (see [Lending an engine](#lending-an-engine)). Chimera reads the file again when it changes. When there's a mistake in it, **Models → On this computer** says so, with the line to look at, and its engines stay as they were until it's put right. Another program of yours may use the engine through its own port: while it does (a server that answers `/slots` says so, as llama.cpp's and InferSSD's do), the engine isn't stopped as unused. InferSSD and llama.cpp's `llama-server` have been tried for real.

### Using an engine

An engine shows in the chat's model picker under this computer's name, whichever way it got there. It starts as you begin typing to it, so it's ready by the time you send, and stops after a while unused, when you press Stop, or when Chimera quits. Typing doesn't start it while another engine is running (InferSSD runs one engine at a time: stop the other first, on **Models** or with **Stop it now**), once you've stopped it yourself (until you send it a message or press its **Start**), while a model on this computer is busy, or while 3D models, or pictures for an engine that doesn't see them itself, are attached (those are looked at first, with the memory free). If you pick another model, or send to another one, before it's used, it stops again. Long replies are saved as they're written.

**Going from one engine to another** needs nothing from you: when there isn't room for both, the one that's idle stops as the other starts, and one that's still starting or writing is waited for (the reply says so). Two engines of your own that InferSSD runs never run at the same time; [Chimera's big models](#a-big-model-with-one-click) do when there's room for both.

**Attach files.** With an engine picked, attach files or whole folders (the clip in the message box, or drop or paste them). Chimera copies them into the chat's folder (`~/Documents/Chimera/<chat title>` unless you pick another), keeping their paths, and gives the model a note of facts about each: sizes, see-through backgrounds, lengths, a 3D model's parts by name and its size, and the words of text files. Before the model reads them, Chimera makes what it can use:

- a **compressed GLB** of each OBJ, FBX, STL or PLY model, for web pages (an 82 MB OBJ became 2.6 MB);
- a **turntable** of each 3D model, 72 frames rendered with your Blender;
- a **line on what each picture shows**, from `qwen3.8` on your computer (or, without it, a Qwen 4 that sees pictures, here and wherever Chimera has a picture looked at below), since the engine itself may read only text (an engine that sees gets the pictures themselves instead: see below). When your words ask for something made like what a picture shows (recreated, modelled, copied or matched, or built in three.js or Blender), up to four are **described in detail** instead, fewer for an engine with a small window: the view, every part and where it sits, rough proportions, colours with hex codes, materials, any writing and what the view hides. They come out of the same share of the window as text files' words, and before them.

Each has a switch by the attachments for that message. In the chat, a turntable's thumbnail is a 360° viewer of the frames the model got: rest the mouse on it, drag it, or click to open it large.

**Its tools.** In its chat, an engine can work with the chat's folder itself, through these tools (Session → Connectors lists them):

- **list_files**, **read_file** and **search_files** read the folder; **look_at** has `qwen3.8` on your computer answer a question about a picture there (only when there's memory to spare beside the engine, not counting what the engine keeps cached), or shows the picture to an engine that sees. For small print, a meter or a number on a photo, the model asks for a part of the picture, or of a PDF's page, and sees that part larger. It can also look at up to 16 pages of a PDF at once, side by side, to see how a document it made came out.
- **PDFs**: **read_file** gives a PDF's words page by page, each page marked. A table's cells come apart, and its rows one by one wherever that can be told from the page; an empty cell leaves no mark, so which column a lone amount stands in is for **look_at**. A page whose words are only drawn (a scan, or a document printed as pictures) is read by macOS's own text recognition, on your computer with no model or download, and marked as read from its picture: a word can be misread there, a table comes as rows of cells, and a chart's labels come apart from its numbers. **look_at** with a page number draws that page and looks at it. A page that's laid out like a chart is marked, since its figures come apart from their labels as text, and the model is told to look at it before it gives one of them. On Linux and Windows a PDF's words aren't read. Chats that started before December 16 read PDFs too; **Update this chat** tells their model it can look at a page.
- **write_file** creates or changes a file in the folder. Chimera keeps the old version of anything it replaces, in its data folder under `write-history`: the newest 400 for a folder, and always the first of each file. A chat with no folder gets one the first time it writes, and a file the engine wrote in the chat itself, untouched since, can be written over again; a file you put there or changed needs it to say so.
- **edit_file** changes part of a file there, swapping an exact stretch of its text for new text, so a small fix doesn't mean writing the whole file again (old versions kept the same way). Several changes to one file can go in one call: the ones that fit are made, and it's told of any that doesn't.
- **run_script** runs a Python or Blender script from the folder in the same sandbox as the script checks (no internet, your home folder hidden, writes only to a copy), and copies pictures and models it made into `runs/<n>/` in the folder, where the next script finds them.
- **check_page** opens a page it wrote in a hidden Chrome on your computer (on a Mac the **Browser for checking pages**, if you got it from **Models → Browse**, and otherwise your own Google Chrome, Chromium or Edge) and tells it about script errors, missing files, whether the page drew anything and how tall it is, with `qwen3.8` describing a screenshot when there's room (an engine that sees is shown the screenshot itself). The screenshot is of the window at the page's top unless the engine scrolls to a part of it (a CSS selector, a `#id` after the page's name, or a number of pixels down) or asks for as much of the page as fits in one picture (up to 3,200 pixels of it, put together from windows as the page is scrolled). A query after the page's name (`game.html?level=2`) reaches the page's own scripts, as a link's would. When the page draws a 3D scene with three.js, it says what's in it and where the camera is, and what's wrong that brings no error: ground whose triangles face down, so nothing of it shows, a character whose mesh isn't tied to its own bones or that no animation moves, rocks torn into loose triangles, copies piled in one spot because they were never put in their places, a place or size that isn't a number (and which line of the page made it so), a scene with no light, and a picture drawn too wide or too narrow. When next to nothing can be seen, or half of the picture is burnt out to white, it measures why, step by step, and says what would put it right.
  - It can open the page at a phone's size too (390 × 844, with touch), a tablet's or any other, and **use it before it looks**: click a button by its name on the page or its selector, fill in a form, pick from a drop-down list by its words, hold keys, drag, turn the mouse, scroll, and read a value from the page's scripts. Up to 30 steps, taking 30 seconds in all. Each step says what came of it: a button that does nothing, one with something over it, the script error a click brought. Links to other pages in the chat's folder are followed; a link that leaves the folder isn't, and nothing is downloaded.
  - At a phone's size it names what sticks out on the right, and says when the page lacks the tag that makes a phone lay it out at its own width.
  - A chat that started with an older build gets this, and each job's answer as it lands (below), with **Update this chat**.
  - The first time a page that's mostly script (a game, a tool) runs without errors, a model on another of your computers reads its code through while the engine goes on, as a tester would: for a rule it doesn't always keep, a place or a moment that breaks it, and code that never does anything. It needs a model that thinks and writes fast enough to finish, and takes about ten minutes. What it finds comes at the end of whichever tool's result is next (or with **job_results**), each with its line; a find whose code isn't in the page is left out. It shows in the Helpers panel as **code-read**, and it's done again when the engine asks, or once much of the code is new.
- **check_site** walks through every page of a website in the folder at once, the way a careful visitor would: it scrolls each one through, looks at it at ten widths from a small phone (360 pixels) to a wide screen (1,920), presses its buttons, sends its forms empty and then filled in (nobody gets them: what the page would send outside stays here), and follows its links and menus. It takes about 10 seconds a page and gives back a list, the worst first, with the page, the element and the measurements: a page wider than a phone's screen, a button cut off or with something over it, a script that breaks when something is pressed, a form that can't be sent, a link that goes nowhere or lands far from the part it names, a card whose picture pushes its words out of sight, words too faint to read (over a picture too: it photographs what's behind them with the words hidden), words stuck to the edge of a button or a box, a button that does nothing, a picture viewer that goes on covering the page once it's closed, a phone's menu that hides the site's name or its own button, or falls apart once the page has been scrolled, a tick box that never shows its tick, a form that says nothing when its box isn't ticked, one that doesn't show which fields are still empty, shows its message under the wrong one or can't be sent without signing up for letters, "choose this one" buttons that choose nothing, a title whose end is cut off on a phone, a portrait cropped until its head is gone, a picture buried under its caption, a shade that stops across its picture, two lines written over each other, the same picture shown twice, a gallery with holes in it, a grid with an empty column, words hard against the window's edge or their box's, a wide button with its words at one end, a heading that missed the style of its kind, a picture meant to follow the words that can't, a trailer with nothing to play, parts the style sheet doesn't reach. It also says when the first screen has a game "out now" that the menu takes pre-orders for. Where a page tells of people or places in words alone, or a few pictures cut up different ways fill the whole site, it says so, since **make_assets** can have more painted. It doesn't judge how a page looks. You can run it yourself on any folder of pages: `chimera --walk-site <folder>`.
  - The first time, it also has the pages' words read through by a model on another of your computers, one that can think, while the engine goes on: for a number, name or date given one way on one page and another way on the next, a claim another page rules out, and a heading that promises more than its page shows. What that finds comes some minutes later, at the end of whichever tool's result is next (or with **job_results**), each with the two places it's about; a find whose words aren't on the pages is left out. It shows in the Helpers panel as **proofread**, and it's done again when the engine asks, or once much of the text is new.
- **ask_computer** hands a smaller job, in words, to a model on one of your other computers that's connected (lending), so this computer's memory stays free for the engine. Several questions in one step go to several computers at the same time, and the engine goes on once all have come back. A question has ten minutes. A computer that says nothing for a few minutes loses it to another one, and what's written when the time is up counts as the answer. What comes back is words: a game's models and pictures come from **make_assets** (see [Games with their own 3D models](#games-with-their-own-3d-models)).
- **make_assets** has pictures made for a page too, while the engine writes it: people, places, things and textures in the page's own look, each from words. The engine says once how all of them are painted (an oil painting, a flat print, its colours and light), and Chimera puts that around each one's words, the medium first, so they look like one set. Your other computers' picture tools make them, several at once and about half a minute each; this computer helps when none of them can, or once the engine waits. They're saved in the chat's folder as JPEGs, and an engine that sees gets them all on one sheet to look over, so it can have one made again, by the same name and in the old one's place, or leave it out. How many it may ask for goes by how many of your computers can paint: 12 with one, up to 30 with four. It's told not to make up a real product, place or person: attach your own pictures for those. A child in a picture is always dressed: whoever asks, clothes are added to words that name one, and words that ask for one without clothes are refused. What Chimera has made for a page or a game is also looked at by a vision model before it's used, and drawn again when a child in it isn't dressed. When no such model can look (there may be no room for one beside a big engine), a picture that names a child isn't made, and the engine is told so at once. One that came to nothing gives its place in the **Detail** back, up to half of what it allows.
- **look_up** gives how Wikipedia's articles on up to 50 things begin, all in one call: the quick way to the facts on a list of films, games, people or places. Reading 45 articles one by one took a model half an hour before it had written a word.
- **find_pictures** finds pictures of real things on the web (covers, people, places, products) and saves them in the chat's folder, for a page or a document. The model names the things, up to 50 in one call, and Chimera finds the pictures as it does for a reply (on Wikipedia, Wikimedia Commons and the web), so it doesn't ask you about each one, as **download_file** does. The model is told where each is from and how large it is, and a model that sees gets them all on one numbered sheet to look over. They're other people's work: fine for something you keep, but look at their terms before you publish them.
- **start_jobs** and **job_results** share big work out. The engine gives jobs to several of your other computers at once, goes on with its own part while they work, and gets each one's work as soon as it's there, without waiting for the rest. Each computer does one job at a time, one that fails is tried on another, and a job can have its file saved straight into the chat's folder, so the engine doesn't write it out again. Try *"Build a three-headed creature in Blender. Make the body yourself and have each of my other computers model one head."* The others know only what's sent with a job, not the chat. A line under the reply shows who is doing what, and **Stop** stops them all. A **Helpers** panel at the top of the reply has a row for every job, with the icon of the computer doing it: who and with which model, what it's doing, how it's going, how long it took, and its speed or the file it saved. While the reply is being written, each row has the mark of its computer, Chimera's logo in 8-bit and in that computer's colour. It moves, and turns into what the computer is doing: an eye that reads, a brain, lines of text, a picture or a cube, and for a job with tools a magnifying glass or a wrench. Once the job is done it's a tick, and a cross when it failed. A computer asked with **ask_computer** has a row too, and so does one making a game's pictures and models. A row opens to its tokens, the job it was given and what it gave back. Each computer has a color of its own there, on the calls that hand it work or bring its answer back, and on its steps of a long task (a second model on the same computer gets another), and what this computer thinks is outlined in blue. It's there whenever you open the chat again. A model you lent *only when someone picks it by name* is used only when a job names it, so say so if you want it (*"use qwen4 on the MacBook Pro"*). Chats that started before December 20 get both with **Update this chat**.
  - **A job can look things up.** Its model searches the web and reads pages by itself, so the engine hands over the research too, not only the writing. What it gives back says which pages it read. A long text in several parts it writes part by part, each right after reading for it, and Chimera puts them together, so the first ones aren't written from memory by the time it has read the last. Chimera then looks for every name and figure of its answer in all it was given and has read. What stands nowhere came from memory, so it goes back to it, once, to be looked up or taken out, and the engine is told what's left. (That finds invented names and numbers, not a wrong claim made of right ones.) The same is done with a PDF or Word document that an engine makes in a reply that read the web. This follows the chat's **Web** switch, and never happens in an **Offline** chat.
  - **A job can be shown things**: pictures, pages of a website as they look on a computer and on a phone, and a PDF's pages. It then goes to a model that sees pictures, on whichever computer has one. So a second pair of eyes looks over what the engine made before you get it. A test document had a blank page, two lines written over each other, a missing picture and a title cut off at the edge, and a 9B model on another computer named them in 8 seconds.
  - **A job can try things out.** One that's given a page or a script to check opens the page and clicks, types and plays, or runs the script with input of its own, in a copy of the folder that's thrown away after. It says what it did and what went wrong, in place of guessing from the code. One that answers without having used it is told to, once, and what that shows goes back with what it had said.
  - A job whose model says the same things over and over is stopped at the third time. What it had said by then is its answer, or another model gets the job when that's nothing.
  - An engine can name the model a job goes to. When that one can't see pictures, it gets the words of the pages or PDFs it was to look at, so a check of a document's facts goes to the model picked for it.
  - A job that checks a text's facts goes through it entry by entry. Each one that has an article of its own on Wikipedia is put beside that article, and the helper looks for every sentence in it. The helper's model thinks a little about each entry unless the engine says how much, and goes on without thinking when the time gets short. The engine gets a list: what the article says otherwise, and what it says nothing of. Only then does the helper look up the rest on the web.
  - Whatever such a job does, this computer does for it: searches, pages and scripts run here, by the same rules as the engine's own. A job never leaves the chat's folder and never asks you anything.
  - Jobs start the moment the engine has written them, while it's still writing the rest of its turn, with the files it wrote for them just before. They don't wait for slower things written ahead of them, such as pictures to find on the web. A job that can't be done as asked doesn't hold up the others in its call, and a text file from the chat's folder that a job's task names goes along with it, also when the engine forgot to send it.
  - A page (an .html file) a job writes is walked through as **check_site** does before the engine gets it, and what's wrong with it goes back to the model that wrote it, which changes a few lines, up to twice. A change that doesn't make the page better is taken back. The job's row says how many things were fixed on the way, and opens to what walking through it found. What the page shares with the others (the site's style sheet, say) isn't the writer's to change: the engine is told of that once.
  - A job that names no computer goes to a model that's big enough: one with less than a third of the size of the biggest that could do it gets no job unless the engine names it.
  - Jobs still going when a reply ends (when it has used its 120 tool calls, say) go on: the chat's next message tells the engine which are still going or back, and its next reply gets what they gave back. What no reply has collected is let go 2 hours after the last reply. A reply written again takes its jobs with it.
  - A job can ask how much its model thinks: off, or a level such as low, medium or high (a model without that level gets its nearest). One that asks nothing thinks as little as it can, since thinking can take most of a job's time: that test document took the same model 8 minutes with its own thinking, and it found nothing more. (In a chat that started before 1.3.4, models on Ollama think as they're set to unless the job says.) A job that thinks gets more room for it, and 15 minutes at most: one that uses that up without answering isn't started over but asked at once to answer from the thinking it did, and its line in the **Helpers** panel says so.
  - Chimera learns how long jobs really take on each computer and model, and how fast it writes, and gives the next job to the quickest free one, whatever speed a computer lists. (Beside others a job is written more slowly: then only what it wrote by itself says how fast its computer is.) One that writes at a quarter of its listed speed or less, or can't finish a job in 45 minutes while it writes at less than half of it, gets no job that doesn't name it for 12 hours while another could do it, nor one that does for 3 while another is free to (or until its speed or window there changes). A job it's crawling through moves to another computer, and so does one it hasn't written a word of after some minutes, once another is free: the computer a job names is a wish, unless the job names a model only that one has. An engine that asks for all its jobs at once gets the finished ones a minute after the newest came, rather than sitting out the slowest. The list of computers the engine can ask for says how jobs went on each. Chats that started before December 21 get the job's thinking level and **check_page**'s query with **Update this chat**, those before December 22 **check_site**, pages fixed by their writers and several changes at once, and those before 1.3.4 jobs that look, look things up and try things out, **look_up** and **find_pictures**; the rest works in them already.

**When its window fills.** An engine's reply goes in steps (it thinks, calls a tool, reads what came back), and each step sends the chat and the steps before it again. When the window left gets short of room for the next step, Chimera takes earlier tool results, file contents and thinking out of what it sends, each with a line saying what was there so the model can read a file again, and the reply goes on; the chat itself keeps all of them, and the reply's note says so. A step that fills the window while it's still thinking is summed up and picked up, as in a chat on Ollama (above). A step that ends after its thinking with no tool call and no answer is asked once to carry on from that thinking.

A page the engine writes or changes with these tools shows under its reply, read straight from the chat's folder, so it never has to write the page out again for you to see it. It's the page as it is now: **Reload** shows a later change, and an earlier reply whose page a later one changed offers it with **Show it**.

A chat keeps the tools it started with: an older one gets the newest with **Update this chat**, after which the engine reads the whole chat once more.

**What it needs.** Turntables and GLBs need Blender on the computer you chat from, and run in the same sandbox as the script checks, so macOS (or Linux with bubblewrap, not yet tried) and not Windows. The first turntable with a Blender version spends about 3 minutes preparing its GPU code. Picture lines need `qwen3.8` (**Models**) and, while an engine is running, memory to spare beside it that isn't the engine's own cache, which beside DeepSeek or Qwen there usually isn't. The same goes for **look_at** and **check_page**'s look, and for the look at props made for a game in an engine chat: such a prop says so, and a weapon is then centred rather than held at its grip. When a look has no room, the model is told it's unlikely to get any in that reply and to go on without it (with the line on what the picture shows, or its description in detail, if Chimera described it before). To have a picture described, press **Stop** on the engine and attach the picture to a new message: it's described before the engine starts again. An engine that sees needs none of this room for your pictures, **look_at** or **check_page**: it's shown them itself. The look at a game's props is still `qwen3.8`'s, so beside a running engine it needs that room as before.

### One model, several windows

A big window costs memory and speed. On a 24 GB Mac, Qwen 4 35B-A3B runs with MTP (much faster code and tool calls) up to a 96K window, or without it up to 128K, and only one of the two fits at a time. List both as engines that load the same model file, give each the biggest window it may have on that computer as `max_context`, and Chimera moves each chat between them as it grows:

```json
[
  { "id": "qwen4-fast", "name": "Qwen 4 (fast)", "command": ["/path/to/start.sh", "fast", "{model}", "{port}", "{context}"],
    "model_paths": ["/path/to/qwen4.gguf"], "port": 18080, "context": 32768, "max_context": 98304 },
  { "id": "qwen4-long", "name": "Qwen 4 (128K)", "command": ["/path/to/start.sh", "long", "{model}", "{port}", "{context}"],
    "model_paths": ["/path/to/qwen4.gguf"], "port": 18082, "context": 131072 }
]
```

- **The model picker shows them as one**, named for what their names share, with the windows they span: *Qwen 4 (32K–128K)*. Give them a `"family"` to name them yourself. **Models** still lists each version.
- **Each reply starts on the fastest version that holds the chat**, with room left for its thinking (about 4K tokens with thinking off, 16K on High, 32K on xhigh or Max). A short chat goes back to the fast one, which the other makes way for.
- **As a reply's tool rounds fill the window, the chat moves up.** Here that means the fast one starting again with its `max_context` (96K), then the chat moving to the 128K one. It takes everything it holds: Chimera's note, its tools, its pictures and the reply's rounds so far. The new server reads it all once (for that Qwen 4 on an M4 Pro, about a minute for every 30,000 tokens), and the reply goes on. Earlier tool results and thinking are cut down only once the biggest window is full. Before that the model writes itself notes on what it needs to go on: what's done, what's left, and each change it has worked out, word for word. They stand in the reply as a step you can open.
- **A window a chat grew stays while that engine runs**, so the chat doesn't make it start again. The next start uses the window the chat sending then needs.
- **The versions take turns.** Only one of them runs at a time, and the one a chat leaves is stopped first, once nothing else is being written there. While a long chat is written on the big one, a short one goes beside it there, if that server has [places for several](#several-replies-at-once), rather than wait for the fast one. The reply's model shows which one wrote it, the model picker follows it, and its note says when Chimera moved the chat.
- **A chat always starts small and grows:** on the first version's `context` (32K here), then up the ladder as it needs, whatever the slider says.
- **The slider (*Grows to*) sets how far a chat grows before it's compacted.** It starts at the most the model holds here (128K). Set it lower, say 64K, and chats are compacted at 64K instead, sooner and with less memory. It's kept for the model, whichever version is picked. An engine with only one window, and no other versions, keeps the old slider: it sets that engine's window, up to its `max_context`.
- **A chat that outgrows the biggest window is compacted by itself.** When a message won't fit with room to answer, even with earlier tool results and thinking left out, Chimera sums up the chat's middle first, as **Compact** does: its first message and newest exchanges go whole, the rest as a summary, with your own words from that part. The engine writes the summary itself with its thinking off, since a model in Ollama seldom has room beside it. The reply's note says so, the whole chat stays on the page, and **Undo** under Session → Context sends it whole again. This works the same for any engine, with or without other versions.
- **A window past the model's own.** `max_context` may be longer than the texts the model was trained on, for a model whose makers say it can be stretched. Qwen3.8 Flash Next was trained on 262,144 tokens and reads up to a million, they say. A chat that has outgrown `context` then goes on in the longer window, with the model's sense of place stretched to reach that far (YaRN). Keep `context` at the model's own length or under, and every shorter chat stays as it was. On an M3 Ultra it read well at twice its own length and wrote 15 tokens a second there; at three times it was slow and began to miss things. Moving to the longer window means reading the chat once more, some seven minutes for 262,000 tokens. InferSSD saves a chat to the drive when it stops, but none that takes more than 4 GB (about 130,000 tokens of Flash Next): give its `serve` a bigger `--prompt-cache-mib` for longer ones, as Chimera does for the models it installs, and they're back in seconds. Not every server gives a chat more than the trained length: InferSSD 261222.730 and llama.cpp, as they come, don't. Chimera asks the server once it's up and goes by what it says.
- **You can see it happen.** The window line under the message box, and Session → Context, show the whole chat and what your next message actually sends: *about 92K tokens in all; your next message sends about 23K of 32K: 69K of earlier thinking and tool results stay in the chat but aren't sent again*. Session's parts are counted as they're sent, with what's left out on a line of its own. While a reply makes room, its status says so (*Auto compact: Qwen 4 35B-A3B is summarizing the context* while it's compacted), and Chimera's mark beside it gives way to a grid of blocks, read one after another and packed together at one end while the chat is compacted, and spreading out again while its window grows (thinking, reading and writing keep the mark). Afterwards a *Made room* panel at the top of the reply says what was left out or summed up, and its line of facts says what it was sent (*Sent 12.8K tokens, without 66K of earlier thinking and tool results*). A summed-up part is marked in the chat itself, as soon as it's summed up: its messages are dimmed, and a dotted line of blocks after them says what the summary replaced, with **Show the summary** and **Undo**. The window line then counts the shorter chat at once.

Engines that load the same model file are versions of one model. To group versions that load different files (two quantizations, say), give them the same `"family"`. To keep two that load one file apart, give them different families. An engine with a `max_context` and no other versions still grows from its window to that one. Under the message box, the window line shows the window the next message gets and the version it goes to. **Models** lists each engine's windows in order. An engine you lend offers the pool the biggest window of its lent versions, so another computer's long chat can come to it and move up here (see [Lending an engine](#lending-an-engine)).

### Several replies at once

llama.cpp's `llama-server` can write several replies side by side. Each comes more slowly then, but together they're done sooner than one after the other: on a Mac Studio Qwen 4 35B wrote one answer at 67 tokens a second, and two, three and four at once at 106, 137 and 160 in all.

- **How many** is the smaller of two numbers: the places the server has, and **Settings → Lending → Steps at once** on this computer. Give the server its places in its command (`"-np", "3"`); without that a newer one takes four. Chimera goes by what the server says of itself once it's up. The line beside **Steps at once** and the engine's card (**Models → Advanced**) say what came of it.
- **They share one window.** With `-np 3` alone such a server gives every chat a third of its window, so Chimera asks it to share all of it instead (`LLAMA_ARG_KV_UNIFIED`; your `engines.json` stays as it is). Where your command says how it's to be (`--kv-unified` or `--no-kv-unified`), or the server is too old to know this, the server's word counts: a chat's window is then the part it gets, on the page and for the pool.
- **A reply goes beside others when there's room**: for all its chat takes and an answer of about 16,000 tokens, more when it thinks deeply or whoever asked for it counted on more, less when its length is capped. Otherwise it waits for them, and says so.
- **As it writes it takes more**, as long as there is some: what nobody has, and the part of a chat of yours that's at its tools just then, or waits for your yes. That chat has its part again when it goes on, or waits for it. When nothing is left the reply stops, and that step is written again from its start once the others are done. A step for another computer is as well, and the chat that asked for it forgets the first try. (With an older Chimera as the host it ends there instead, as at any window's end.)
- **So the window has to be big enough.** Two of your chats with their tools take about 60K of it, two steps for other computers about 40K. In one of 32K a second reply mostly waits, but for short ones, such as the small parts of a long task. Then give the engine a bigger `context`, if the computer has the memory.
- **Your own chats come first.** One of yours goes beside the steps your computer is writing for others, and ahead of those that wait. No such step goes beside yours: that would slow it down. But a step that has waited for two minutes isn't passed any more, and one that's written again has the window to itself: yours waits for those, as it did for any.
- **Starting the server again** (for a longer window, say), moving a chat to another version of its model and summing up a chat's middle are never done under somebody else's reply. Whoever came first goes first.
- **One at a time**, as before: whatever InferSSD runs (the big models you get with one click too), a pair of computers joined by a cable, and a server that doesn't say how many places it has.

### A model's vision file

A model that can see pictures keeps the part that does it in a file of its own, its vision file (a projector, `mmproj`). What you download on the **Models** page brings it along. A model that somebody trained further, which you imported into Ollama from a file or put into `engines.json` by hand, often comes without it, and then it can't see. Chimera knows by the model's own file which vision file fits, whatever the model is called: today that's for Qwen 4 35B, Qwen3.8 Flash Next and Mistral 5 Nano, and models made from them.

- **On this computer:** its row under **Models → On this computer** says *Can't see pictures: it came without its vision file*. Press **Add it**. Chimera downloads the file (0.9 GB for the first two), checks it, and puts it in. The model keeps its name, its settings and its chats. Chimera makes a second model from the same files first, checks that nothing else changed, and only then puts it in the old one's place; if anything is different, the old one stays. **Stop** keeps what has come for a week, and **Take it out** gives you the model as it was. If the program that runs a model outside Ollama turns out not to be able to use the file (an older InferSSD, say), Chimera takes it out again by itself, and the row says why.
- **On your other computers:** the **Network** page of the computer that hosts your network says it in their rows (*2 models can't see pictures yet*). **Add vision files** has that computer fetch and add them by itself, one after the other, and its row says how far it is. It has to run Chimera 1.3.5 or newer, and one with **Take updates from my network** switched off does it only from its own page.
- **On Linux** Ollama's folder may be closed to you (`/usr/share/ollama`). Chimera then manages with a model in one file. For one in several it says so, with the command that lets you read the folder.

A model that sees takes a little more memory: about the size of its vision file. On a graphics card that it only just fits, it may write a little more slowly. Chimera notices that by itself.

### Engines that see pictures

Some models see pictures when their server is started with the model's vision projector (an `mmproj` GGUF file beside it). Give its full path as `vision` in the engine's `engines.json` entry, and Chimera starts the server with it (as `LLAMA_ARG_MMPROJ`, which InferSSD's server reads) and asks the server whether it loaded (`GET /props`). `vision_max_tokens` caps what one picture takes of the window (1,024). A file that isn't a projector (the model's MTP head beside it, say) is left out, and the engine starts without it. If its server stops as it starts with the projector (it can't load it, say, or runs out of memory with it), Chimera starts it again without it, and if that works, the projector is left out from then on, as is one the server says it doesn't see with, until `engines.json` or the file changes. An engine with `"tools": false` doesn't see, so it isn't given one. **Models** says which engines see pictures, and why one doesn't. An engine with no `vision` whose file Chimera knows can get it with **Add it** ([A model's vision file](#a-models-vision-file)): that's kept in `engine-settings.json`, for every engine that loads the same model, and your `engines.json` stays as you wrote it.

In a chat with such an engine:

- **Your pictures go to it.** The switch by the attachments reads **Show pictures**: up to six go with your message, before its words, each as a copy at most 1,024 px across (a numbered run of pictures, or a 3D model's turntable, counts once, by its first frame). The rest go with their facts, and the engine can look at any of them itself. Nothing loads for them, so typing still starts the engine.
- **look_at** shows it the picture, and **check_page** the screenshot, instead of asking `qwen3.8`, so there's no memory to wait for.
- **What it was shown** comes first among a message's thumbnails, as the copies it got, marked with an eye, with a line saying how many and what they took. Each picture takes up to about 1,000 tokens of its window: the window line, its ring and **Session → Context** count them ("Pictures it's shown"), and a tool call that showed it a picture has it in its fold.
- **The copies are kept with the chat** (and deleted with it), so later messages send the very same pictures and the server can keep what it has read. A chat with pictures in it isn't kept in InferSSD's disk cache, though: once the engine has stopped, such a chat is read again from the start.

A chat keeps what it started with: one begun before the engine could see still has its pictures described until **Update this chat** (Session → Connectors), and one that sees keeps seeing, also when its first reply is written again, or its first message changed, at a moment the engine can't see. If the engine can't see for now (its projector is on a drive that's away, or macOS hasn't let Chimera read that drive), **Session → Model** says why, and a chat that sees gets a line in place of its pictures saying they can't reach the model. Once Chimera can read the projector again, the engine's next reply in such a chat starts its server again with it. A server for the engine started outside Chimera is used as it is, and whether it sees is its own answer (asked again when `engines.json` names a projector after Chimera found it running). One that doesn't see says so, and what to do: once it stops, your next message, in a new chat too, starts Chimera's own, with the projector when it's there.

### Lending an engine

An engine can answer the pool too, so a computer can lend a model far bigger than its memory: a laptop with a 16 GB GPU and 30 GB of RAM streams Qwen3.8-Flash-Next (125B, 98 GB) from its SSD with InferSSD at 13 to 17 tokens a second.

Tick **Shared** beside it under **This computer** on the **Network** page, as you would for an Ollama model (its card under **Models → Advanced** has the same switch). Other computers see it in their model picker a few seconds later. It starts out **only when someone picks it by name**: untick that to let **Best available** and long tasks use it too. Chimera keeps both in `engine-settings.json`, over what `engines.json` says, so your `engines.json` stays as you wrote it.

You can set the same in `engines.json` instead: add `"lend": true` to its entry, and `"params_b"` with its size in billions of parameters, like the last three lines here:

```json
[
  {
    "id": "my-model",
    "name": "My big model",
    "command": ["/path/to/llama-server", "-m", "{model}", "--port", "{port}", "-c", "{context}"],
    "model_paths": ["/path/to/model.gguf"],
    "port": 8080,
    "context": 32768,
    "free_ollama": true,
    "lend": true,
    "params_b": 125
  }
]
```

While this computer is connected (lending):

- **The pool sees it as one more model** of this computer's, named by its `id` (`qwen3.8-flash-next`), with its window (`context`), whether it thinks, and its speed here (one that has never answered is timed once, as Ollama's models are). Other computers can pick it in their model picker, and **Best available** and long tasks get it when it's the best fit, as they get Ollama's models: the biggest model that can take the step, unless the step wants the fastest. `params_b` is what makes it "biggest", and what its credits are counted by. Without it Chimera takes the size the model's file name gives (35B for `Qwen4-35B-A3B-Q4_K_M.gguf`), else guesses from the file's size. (**Settings → Lending → Largest model to lend** is for Ollama's models: an engine has its own switch.)
- **Only by name.** With **Only when someone picks it by name** ticked (`"by_name_only": true` in `engines.json`), the pool runs it only when someone picks it in their model picker. **Best available** and long tasks then go to other models, and so do the jobs Chimera hands out itself, such as the library's. As the biggest model in the pool, an engine streamed from a drive would otherwise get every chat that doesn't name a model, and at 12 to 17 tokens a second a long answer takes minutes. The network's host needs this version of Chimera for that: an older one ignores the setting and picks it as before.
- **It starts when it's asked for**, as for your own chats, and stops after `idle_minutes` unused. The person waiting sees *Starting Qwen3.8 Flash Next…* meanwhile (about 15 seconds on that laptop). A step for one of Chimera's big models goes back to the network when there's no room for it beside an engine that's up here.
- **On a computer with a graphics card of its own (NVIDIA or AMD), a running engine has the card.** While you use an engine there (a chat of yours, and the five minutes after it), the computer lends none of its Ollama models and no other engine, and the **Network** page says so. An engine that's up only because the pool used it keeps nothing back: once it's idle, it stops for whatever the pool asks for next, an Ollama model, another engine or a Head, rather than sit out its `idle_minutes` first. An engine that starts first waits for the steps the computer is already running on Ollama for the pool. Set `free_ollama` too, so the models those steps used are unloaded before it starts. A Mac's graphics share its memory with everything else, so a Mac goes on lending its Ollama models beside a running engine, and they compete with it for memory meanwhile. There an engine that only the pool has used stops, once it's idle, when the pool's next model or Head has too little memory beside it, and an Ollama model that had to be loaded beside an engine for the pool leaves right after its step. An engine that finds no room to compute ("Compute error") has Chimera free what sits idle beside it and start its server anew, and is asked once more.
- **Heads that need the GPU take turns with it there too.** On such a computer, a Head whose `plugin.json` says `"gpu": true` (the picture and 3D Heads that come with Chimera do) isn't offered to the pool while an engine is at work or you're using it, and doesn't run there, so the pool sends that job to another computer that has the Head. When no other has it, your chat says what the card is busy with and waits for its turn. An engine that starts waits for those already running, as it does for Ollama's steps. **ComfyUI** keeps the models of its last picture on the card, so before anything else starts there Chimera has it let go of them (unless it's making something); its next picture loads them again. On a Mac they run beside a running engine, as its Ollama models do; one the pool left idle stops first when less than 36 GB is free.
- **It writes as many replies at once as its server has places for** and **Steps at once** allows ([Several replies at once](#several-replies-at-once)). The next one waits, and its asker reads so.
- **What it gets** is the other computer's chat as it is, with its pictures when the engine sees them ([Engines that see pictures](#engines-that-see-pictures)): no note from Chimera and no tools (those are for chats on this computer, with their folders), the Thinking choice made there (*on* is the engine's `default_thinking`), and the longest reply set there.
- **What it doesn't take:** steps that need a JSON answer (a long task's plan and its review), since an engine's server can't be held to a format, steps with pictures when it doesn't see, and steps longer than its window. Those go to other models.
- **If it fails** (it won't start, or stops in the middle), the step goes back to the host, which gives it to another computer.

The host has to run this version of Chimera too: an older one sends the engine steps like any model's, but only while this computer's Ollama is ready, and it may send ones needing a JSON answer, which this computer hands back.

### Two computers joined by a cable

Two Macs joined by a Thunderbolt cable can run one model too big for either of them alone: one runs it, the other holds part of its layers in its memory and works them, over the cable. A cable answers in under a millisecond where Wi-Fi takes 8 to 15 and stalls, so the two run it about as fast as one computer that could hold it all. Qwen4 35B at 8 bits (60 GB) on a 36 GB MacBook and a 24 GB one wrote 30 tokens a second that way.

**What you need:** two Macs with Apple silicon in the same Chimera network, a Thunderbolt 4 or 5 cable between them (each Mac makes a Thunderbolt Bridge by itself), and llama.cpp, which works the model on both. **Get llama.cpp**, in **Models → Advanced → Cable pairs**, brings its makers' own build from GitHub (18 MB). Press it on both Macs: the two have to have the same version, and Chimera says so when they don't. A llama.cpp of your own, built with RPC, works too: Chimera looks in `~/chimera-tools/llama.cpp*/build*/bin` and on your command path, and **Use a folder…** points it at another. A Mac can also get its program from the other one over the cable, with **Get it from…**.

**Set it up** in **Models → Advanced → Cable pairs**, which shows the Mac at the other end of the cable a few seconds after you plug it in:

1. On the Mac that will hold layers, turn on **Lend this computer's memory over the cable**. Only a computer of your network at the other end of the cable can ask for it.
2. On the Mac that will run the model, click **Share a model with …**, pick the model (the ones too big for this Mac alone come first: GGUF models in your Ollama, in a folder you add, or copied from the other Mac over the cable, every byte checked), and how much of it the other Mac holds. Chimera suggests a share from the memory each has for models and says what each will hold.
3. Choose whether your network may use it, and whether only when someone picks it by name (on by default: it ties up two computers, so Best available and long tasks leave it alone).

The pair is then one of this Mac's [engines](#your-own-big-model-and-files): it's in the model picker, starts when it's asked for (the other Mac is asked to hold its layers first), stops after 20 minutes unused, and the other Mac lets the layers go then. While it holds them, that Mac lends none of its own models or Heads, since they'd need the same memory, and a Mac running a pair lends none of its Ollama models or Heads either. A long task's step that goes to the pair runs with its Thinking off, so the step's room goes to its answer. **Network** draws the two together, *Working as one*, with the share each holds and how fast it's writing, and a cable between their screens that turns purple while the pair runs. They stay together while the cable joins them or the pair runs, and show as two computers again 5 minutes after the cable was last seen. Leave the Mac running the pair fairly idle while it writes: with the pair in most of its memory, heavy work beside it slows both, and can freeze it.

Limits: Macs only for now. llama.cpp sends 169.254 traffic out the Wi-Fi on a Mac unless its connection leaves from the cable's own address: a build with Chimera's small change (`GGML_RPC_BIND`) does that itself, and for any other Chimera passes its connections on. If macOS asks whether `ggml-rpc-server` may accept incoming connections, click Allow. Each Mac must be able to hold its share: the share line says when it can't.

## Credits

Credits keep an open pool fair. When your GPU runs a step for someone, credits move from them to you. One credit is about 1,000 output tokens (roughly 750 words) from an 8B model; bigger models cost more, and Head steps are charged by the minute of work. Using your own computers is free.

- If you run out, you can't send work to other people's GPUs until you earn more. Your own computers (or **Only my devices**) still work.
- While Chimera is being tested, everyone starts with **1,000,000 credits**, so many that running out is unlikely: for now credits don't limit anyone in practice. The starting balance is planned to drop to 100.
- Credits aren't money, and there's nothing to buy.
- Your balance is in **Activity**, under **Advanced** (the top bar only says whether you're connected). **Activity** shows every step the pool ran.

## Skills

A skill is a tested starting point for one kind of thing: a folder with a `SKILL.md` (when to use it, how, what to watch out for, how it was tested) and a template that runs. Chimera comes with forty-two, and eight styles.

**Call one by name.** Type `/` in the message box to see every style and skill, or write a name anywhere in your message: "/signal a landing page for my farm", "/kanban-board for my videos". What you name goes with the message, with no guessing, even if you've switched that skill off. A message takes one style and two skills. A style alone gives the model its sample page to build from; with a skill ("/harbor a dashboard for my vans"), the skill's working template in that style's look. With only a style named, a skill that fits the words is still picked. With **Hydra** on, a message that names one nearly always stays with one computer.

**Styles** (only used when you call one; **Library → Styles** has a **Use in a new chat** link on each):

| Style | Its look |
|---|---|
| `/signal` | Black-and-white photographs, one signal red, huge condensed italic headlines, a dense grid of figures |
| `/acid` | Bone white, acid lime and navy, wide capitals, frosted glass circles |
| `/lens` | A dark close-up photograph under a hairline grid, then black and paper-white editorial pages |
| `/harbor` | Navy fading to teal, glass cards around a phone, crisp white sections |
| `/club` | Loud cobalt, huge capitals, stickers and tilted cards |
| `/race` | A black-and-red studio stage with glass pills, then a dusk gradient |
| `/blueprint` | A black drawing sheet: huge mono numbers, a line drawing, tiny lists |
| `/mosaic` | A periwinkle grid of squares, a tall italic serif, white work grids |

**Games**

| Skill | What it starts from |
|---|---|
| `canvas-game` | Any 2D game: a canvas that fits the window, a steady game loop, keys, mouse and touch, title, pause and game-over screens, a saved best score, sounds made in code |
| `platformer` | A side-view platform game: running, jumping that feels right, coins, enemies to stomp, pits, two levels |
| `endless-runner` | A runner that runs by itself: jump, duck, coins, faster and faster, day turning to night |
| `one-button-flyer` | Tap to fly through gaps |
| `racing-game` | Top-down racing: a kerbed track, three computer cars, laps with checkpoints, lap times, boost pads |
| `top-down-shooter` | Move, aim with the mouse and shoot, against waves of enemies |
| `space-shooter` | A ship flying up a starfield: waves of enemies written as data, power-ups, a boss with a health bar |
| `turn-based-battle` | An RPG battle: three heroes with spells and healing against monsters, turn order by speed |
| `text-adventure` | A choose-your-own-adventure story: scenes and choices, items, HP and stats, locked choices, save and load, endings |
| `physics-sandbox` | Physics with Matter.js: drop and drag shapes, plinko, a slingshot against a stack of blocks, a marble run |
| `grid-games` | Snake, and tic-tac-toe against a computer that never loses |
| `board-games` | Chess with every rule, and checkers, each against the computer |
| `puzzle-games` | 2048, minesweeper, and sudoku with puzzles that have one solution |
| `card-games` | Blackjack, with a deck, shuffle and dealing that carry over to other card games |
| `voxel-world` | A 3D block world: walk, jump, dig and place blocks, five kinds of block |
| `first-person-3d` | A 3D first-person arena shooter: waves of enemies that chase, health, score |

**For phones and the iPhone Duo**

| Skill | What it starts from |
|---|---|
| `duo-game` | A 2D game that fits whatever screen it's on: thumb sticks and buttons on a touch screen, keys on a computer |
| `duo-3d` | A 3D twin-stick shooter with models Chimera makes (see [Games with their own 3D models](#games-with-their-own-3d-models)): the left thumb moves, the right one aims and fires |

Both fit the iPhone Duo by themselves:
- On the outer screen, the game fills the whole screen with the thumb pads over it.
- On the inner screen, the 3D game fills it too, while the 2D game keeps its pads in narrow columns beside its playfield.
- Folded like a book, the game is on one half and a panel (the score, or a map of the yard) on the other.

Each pad has a faint ring, with the pad's name under it until your thumb first uses it. The buttons sit around the right thumb, out of the top corners where the phone keeps its own controls.

Safari doesn't yet tell a page where the fold is unless its feature flags are on, so the **Split** button on the left pad does it by hand.

Both games have sound from your first tap. It plays even with the silent switch on and pauses music the phone is playing, and the speaker on the left pad mutes it.

Their touch, fold and sound code is `duo.js`, which Chimera puts in the chat's folder beside the page, so the model never writes it out.

**Apps and tools**

| Skill | What it starts from |
|---|---|
| `dashboard` | KPI tiles, charts drawn in code and a sortable table, with a 7, 30 or 90 day switch |
| `charts` | A page of charts with ECharts: line, area, bar, stacked bar, scatter, pie, donut, heatmap, sankey and radar |
| `data-table` | A table of records: sort, a filter on each column, search, pages, columns to show, CSV export and import |
| `list-app` | A to-do and notes list: add, edit, done, undo, drag to reorder, filters, search, import and export |
| `kanban-board` | A board of columns: drag cards, priorities, due dates, labels, limits per column, undo |
| `calculator` | A live calculator from sliders and boxes, with a safe formula reader and a chart: mortgage, savings and calorie examples |
| `quiz-app` | A quiz: multiple choice and true or false, a timer, streaks, a review of the answers |
| `flashcards` | Cards that flip, studied with spaced repetition, a typing mode and cards pasted in as lines |
| `timeline-stepper` | A timeline of dated events, and a step-by-step guide that checks each step before going on |
| `code-viewer` | Code with colours and line numbers, a diff of two versions, and a Run button for JavaScript |
| `code-playground` | A JavaScript playground: an editor beside a console, each run in a worker of its own so a loop that never ends can be stopped |
| `comparison-cards` | Products or plans side by side: ratings, pros and cons, a table of specs that marks the best |
| `three-scene` | A 3D page with three.js that loads a model from the chat's folder and moves its parts by name |
| `atmosphere` | A 3D picture that moves, with sky, water, mist, light and weather ready-made |
| `parallax` | A painted scene in layers that a slow camera moves through, with rain, snow, mist and lamps that flicker |
| `pixel-art` | A page of sprites, moving sprites and tiles in pixel art, with a small scene of them, each to save as a PNG file, or one whole picture that moves |
| `fx` | A look over any picture that moves or stands: 22 looks, among them five made of letters, a panel of sliders, colour tables from other programs |

What `atmosphere` brings is in `air-kit.js`, which Chimera puts in the chat's folder beside the page: a sky with stars, clouds, a moon, a sun or northern lights, water that mirrors, clouds seen from above, grass, puddles, mist, beams of light, lamps, fire, rain and snow. Models find these the hardest to write, so here they only build what the scene is about: `/atmosphere a lighthouse in a foggy bay at night`. It goes with a game's skill too: `/third-person-shooter /atmosphere …`.

Once two of your computers can make 3D models, a scene is filled with real ones. The model first asks for what it needs, and Chimera has it made on all your computers that can: with two of them up to ten things and four floors or walls, with four eighteen and six, and two or three characters. A thing takes two to five minutes on one computer, so a scene waits about a quarter of an hour for its first ones. What's on the shelf comes at once and doesn't count, so later scenes are quicker. Then the model places them, 30 to 70 pieces in all. With *"all in code"* in your message, or with one computer alone, everything is built in code, and you have the scene in a few minutes.

What `parallax` makes is a painting you look into: `/parallax a harbor at night in the rain`. The model says in a line each what's on four to six layers, from the sky to what's right before the camera. Your picture tools paint them, on all computers that have one, and Chimera cuts them out: by the flat colour they're asked for on, and by a second one where a tool has put a disc behind a cart, or, when a tool paints a boat with its sea and its sky all the same, by the boat itself (that's macOS's own doing, on a Mac with macOS 14 or later) and a shore along its outline. What can't be cut out is painted once more, and after that a thing is left out, which the reply says, and a shore fades out at its top. Then a slow camera moves through them on a page in the chat, out and back again without a jump, with rain, snow, mist, dust or embers between the layers and a flicker in the lamps that were painted. That takes a few minutes, most of it the painting. Space or a click holds the picture. It stands still by itself where nobody sees it, and where your system asks for less movement.

- It needs a picture tool on this computer or in the network. With none, Chimera says so before anything is begun.
- *"Make it snow"* or *"slower"* changes the page alone. *"Paint the boat again, larger"* has that one layer made anew, in its place and in the painting's style, and *"add a lighthouse"* one more.
- The chat isn't tied to its painting. Ask it for a portrait, a 3D model or another skill, and you get that as in any other chat.
- Picture tools give no clear background, so Chimera has each layer painted on one strong colour and takes it off. A layer that comes with a sky of its own twice over fades out at its top instead.
- Lamps flicker where a layer's words speak of light, and in a painting by night.
- It's a painting, not a place: the camera goes a little to the side and forwards, never round a corner. For that there's `atmosphere`.

What `pixel-art` brings is in `pixel.js`, beside the page as well: shapes that shade themselves, real dithering, dark outlines, and tiles that join without a seam. So a model only says what goes where, and small ones draw well with it: `/pixel-art a set for a game in a swamp at night: a frog on a lily pad, a crooked hut on stilts, a bat that flaps its wings, tiles for mud and moss`. Every picture has a **PNG** button (a moving one gives all its frames side by side), and **Save all** puts the whole set in a ZIP file. Together with a game's skill, it draws that game: `/platformer /pixel-art a fox collects lanterns in a snowy forest`. And asked for a picture, it draws one that moves and fills the window: `/pixel-art a lighthouse in a storm at night, its beam going round, waves against the rocks`. Qwen 4 35B is the smallest model that did this well in our tests.

What `fx` brings is in `fx.js` and `looks.js`, beside the page. It takes what a page's canvas shows, in 2D or 3D, a picture or a video, and draws it once more with a look, so the game under it stays as it is. Ask in the chat your game is in: `/fx make it look like an old film`. The looks are Film, Noir, Warm evening, Cold night, Dream, VHS, Old TV, Game Boy, PICO-8, Blueprint, Print, 1-bit, Lines, Amber, Red, Heat, Comic ink, and five made of letters: ASCII, Terminal, Typewriter, Zeros and ones, and Stars. The tab [**Effects**](#effects-and-c3d-assets-over-a-page) over the page does the same without a model. Where the page is opened by itself, a small button in its upper right corner opens a panel with all looks and a slider for everything they're made of: light, contrast, colour, glow, grain, dark corners, pixels, dither, printed dots, ink outlines, scan lines, letters (their size, which signs, and their colour). **Hold: before** shows the picture without it, and **Copy** gives you what you've set as a few lines.

![A train on a viaduct at sunset, as it is and in all 22 looks of /fx](screenshots/fx-all.jpg)

**Your own looks** go into `looks.js`. **Library → Skills → fx** has a small scene to try them on, and it opens a picture or a film of your own, too. Move the sliders until it looks right and press **Copy**. Then open `assets/looks.js` in the same window, paste it below the others, give it a name and save. From then on every page made with `/fx` has it in its panel, and you can ask for it by name. Do you have `.cube` colour tables from a video or photo program? **Load a .cube file** in the panel puts one over the picture, and **Copy** then gives you a look that holds the table itself, so nothing else has to go along.

**Websites**

| Skill | What it starts from |
|---|---|
| `landing-page` | A company or product website: hero, features, showcase, pricing, FAQ, a contact form, phone to wide screen |
| `portfolio-site` | A portfolio and résumé: projects with filters, a job timeline, skills, a résumé that prints, a contact form |
| `docs-site` | Documentation or a wiki: a sidebar, search, pages in Markdown, cards for an API's endpoints |
| `storefront` | An online shop: products, filters, a cart, and a checkout that takes no payment |
| `link-in-bio` | A phone-first page of links: an avatar, link buttons, socials, a sign-up and a share button |

**Style**

| Skill | What it starts from |
|---|---|
| `dark-ui` | A dark style kit: colours, buttons, menus, a dialog, a game HUD |

- **Tested first.** Chimera opens each template in a hidden Chrome, the way a chat shows pages, and its test plays it: it presses keys, taps, scores and loses. A skill whose test fails isn't given to any model. Chimera's own were tested before it was built. On your computer, a skill is tested once when it's new and again whenever it has changed. Testing needs Google Chrome, Chromium or Edge, or on a Mac the **Browser for checking pages** on **Models → Browse**, under **Picture and 3D tools**. Once that one is there, Chimera uses it for every test and leaves your own alone.
- **Only when you ask.** A skill goes with a message only when you call it by name, so a template never changes what you asked for behind your back. When your words fit one ("make a platformer", "a landing page for my bakery"), Chimera suggests it under the message box: **Start from /platformer?** adds it, and **×** leaves it out for that message. In a chat with a game, "make it look like an old film" brings up **Use /fx?**. Engines like DeepSeek get the list of skills when a chat starts, and read one when you ask for it.
- **Or picked for you.** **Settings → Chats → Pick skills by themselves** brings back the way it was before 1.1.0: when a message to one of your Ollama models (or another computer's) points at a skill, that model decides whether the skill fits, and if it does, the skill's notes and template go with your message; new engine chats are told to use a skill whenever one fits. A chat that started from a game isn't given another game's skill by its words later, so "make the zombies faster" changes your game instead of pulling in another; a `/name` still adds one.
- **What went with it.** A line under your message says which skill went with it, and **Session → Files it's seen** lists it. If the model you picked can't hold the skill and its answer (a small model on a smaller computer, say), the skill is left out and the reply says why.
- **Played after.** When a reply holds a whole page that runs code (a script, a canvas or a handler like `onclick`), whether it started from a skill or not, Chimera plays it for a few seconds in a hidden Chrome before the reply is done: it presses Space, Enter, the arrow keys and WASD, taps it, and presses the button of a start screen, as you would, so the page may play sound, vibrate, copy or share, and gets full screen or the mouse (pointer lock) when it asks. A dialog the page opens is answered, a link, a form or a reload is kept from taking the page away, and nothing it downloads is saved, so what the play finds is the page's own. In a 3D scene it finds the faults that bring no error too, like ground nobody sees, why a picture is black, and which line gave a thing a place that isn't a number. In any page that draws it finds a clock that begins anew with every picture, so that nothing gets anywhere, and a loop that starts itself twice, so that the page soon stands still. A page that only draws slowly counts as one that ran, and it says how slowly. If something stands on nothing, like a tower a little way over its rock, if the camera stands in a wall and sees nothing of the scene, or if a scene made with `/atmosphere` holds things you asked for that aren't in its picture, it says that the page ran and that this looks off, since it may be meant so. For what isn't in the picture it names a place from which it would be. Small slips are put right before the page is played, such as a colour with a word in it (`#2b3category`), and the line says so. A line under the reply says whether it ran or what broke, quoting the broken line of the page (of a shader too). When that line is a helper's that the page calls from many places, it names the one that called and what it handed over. **Ask it to fix that** puts all of it in your message box. A page whose library doesn't come, since the internet is slow, isn't called broken: the line says that it couldn't be played now. A page with no code, like a résumé or an email, isn't played: its preview shows all there is. Engines check their pages themselves, with **check_page**.
- **Fixes and small changes as edits.** **Ask it to fix that**, and **Change it** under the newest page in a chat (for one or two changes, like "make the stars green"), ask the model for edits to the page, not the whole page again. It answers with a line and a few FIND and REPLACE blocks; Chimera puts them into the page, shows you the whole page and plays it. In tests on a Mac with a 12B and a 27B model, that took about 4–12% of a whole page's output tokens and about a third or less of the wait ([the tests](edit-followups.md)). A 12B model or bigger answers these with thinking off. An engine or a long task is asked for the whole page. If the edits don't fit the page, Chimera keeps the page as it was and asks for the whole page instead; edits it sends back then go in the same way. A model that sends neither is asked once more, with nothing but the page and your message. When the whole chat is too long for the model's window, the page and your message go alone from the start, and the reply says so. A line under the reply says what went in, and names any words the edits took off the page. Later messages send the model its own edits and one copy of the page as it stands now; other pages in the chat go whole. Change it shows under the newest page the model is sent, a long task's too; not under one a compaction sums up, nor when the newest page is in a block Chimera doesn't play (like `~~~html`). Anything you type in the message box goes as usual, and after edits it asks for the whole page if the reply changes the page (edits sent anyway go in, as Change it's do); use that for renames everywhere and bigger changes.
- **Yours to change.** **Library → Skills** shows each skill and how its test went. Open one to play its template, read its files and change them; saving tests it again. **New skill** makes one from a template you paste in, **Import a folder** brings in a skill in the format Claude Code and Hermes Agent use, and **Use skills** turns them all off. Skills are folders in Chimera's data folder (`skills/`). A skill can bring files for its pages: `beside: tool.js` under `metadata` in its `SKILL.md` puts that file from its `assets/` into the chat's folder, next to the page. Add `yours: tool.js` for one you may change there by hand: Chimera then never puts the skill's copy over your version. With `adds: "true"` it goes onto the page a chat has already, as `fx` does.

## Games with their own 3D models

Ask for a third-person shooter (`third-person-shooter`), a sword duel (`third-person-duel`) or a 3D game for your phone (`duo-3d`), and the model first asks Chimera for the things in the game. Chimera makes them, saves them into the chat's folder, and the model writes the game around them.

- **What it makes.** Rigged, animated characters (with gun poses), weapons held at the right grip, vehicles and objects as 3D models with the textures they came with, where a computer's 3D Head says that it paints well (`textured-3d` or `pbr-texture` among its `caps`: such computers make them all then, and the others help when more than four are waiting; they make the characters' models too, from their drawings, and this computer only gives them their bones and animations), else painted from their own picture, trees and bushes as crossed picture cards, materials for the ground and for walls, and a sky that goes all the way round and overhead, so there's no edge to see wherever a player looks.
- **The ground and the walls are materials.** Each is three files side by side: `bricks.jpg` with its colours, `bricks-normal.png` with its bumps and `bricks-rough.jpg` with how rough and how shaded each spot is, and all three can be laid side by side without a seam. A Head whose `task_kinds` say `texture-generation` makes them, if a computer has one. While that one is busy, or when there's none, a picture tool draws the surface, and Chimera finds where its pattern repeats, joins the edges there and works out the other two. The model is told how to lay them on something.
- **What's all of one stuff gets the real one.** A statue of white marble, an iron gate, a sandstone column: the 3D tool makes only its shape, and its surface is a real material with its own relief and gloss, made once for everything of that stuff and kept on the shelf. Chimera reads it from the words a thing is asked for with. People, animals, and whatever has parts of something else or a pattern on it keep the paint of the 3D tool, and so do plain wooden and metal things, whose planks and rivets are in it, and what is only named after a stuff, like a leather sofa or a rubber duck. When the paint came out as a patchwork, a thing that's of one stuff gets the material after all.
- **How much** goes by how many of your computers can make things at that moment: about as much as they get done in a quarter of an hour. With one that's up to 2 characters, 3 props and 3 trees, ground, walls or sky, with two 3, 6 and 5, with four 4, 12 and 8. The first ground, wall and sky are kept before extra trees. Each 3D item takes about three minutes on one computer. To have none, say so: *"no 3D models"*, *"all in code"*. (Until 1.5.1 a menu under the message box said how much, Detail. A script can still send `"detail"`: `off`, `low`, `medium`, `high` or `max`.)
- **Shared among your computers.** Any computer in the network that's lending and has an image Head or a 3D Head takes part of the work; the rest happens on yours. When one takes far too long over something, another with nothing to do makes it too, and the first one done counts. An **Offline** chat uses only this computer. The computer that writes the game finishes the models in Blender, so it needs Blender.
- **Characters are checked for extra arms.** A drawing tool sometimes keeps the pose's arms out to the sides and adds a second pair hanging down. So before a character is rigged, a vision model (qwen3.8, or a Qwen 4 that sees pictures) counts the arms and hands on its drawing, and one with more than two is drawn again, by another computer when one can draw, up to twice more. A description that asks for more arms ("a four-armed demon") isn't checked. The check uses this computer's when there's room for it, else one another computer in the network lends (never a cloud model). That computer lets the model go straight after, so it isn't left beside its next 3D job; computers on an older Chimera keep it loaded for the usual 15 minutes. A character still drawn with extra arms after its redraws is rigged anyway, and the model is told so.
- **Finished models are looked over.** Chimera moves a character as its own animations do and measures whether its skin follows the right bones. When it tears somewhere, say at an upper arm, a line under its 3D preview says so, and so does its card in **Library → Shelf**; the model that builds the game hears it too. It's a warning and nothing more: having it made again usually helps, or mend it with **Edit**, and it's measured again when you save. Things are held against the drawing they were made from. When that and a vision model's look both say that one came upside down or on its side, it's turned. Where the drawing doesn't tell, the look alone turns nothing: a line says that it may lie wrong, and you see it right above. From a terminal, `chimera --check-model knight.glb` looks over a character, and `chimera --check-model chair.glb --drawing chair.png` a thing.
- **The shelf.** Everything made is kept in **Library → Shelf**. The model is shown what's there, and a model it asks for again is copied into the new chat without waiting. Remove anything that came out badly.
- **Needs:** a picture Head (Z-Image Turbo), a 3D Head (Hunyuan3D) for weapons, vehicles and objects, and the rig Head for characters.
- **Installing them.** **Models → Browse → Picture and 3D tools** installs each with one click: **Z-Image Turbo pictures** (about 34 GB), **Hunyuan3D 3D shapes** (about 11 GB), **Rigged characters** and **Blender**. Rigged characters' Head and its template come with Chimera, and it installs Blender and Hunyuan3D first when they aren't here. Blender is 5.2.5 from blender.org (about 1.3 GB); a Blender 5.0 or newer you have already is used instead: the one on your PATH when it's 5.0 or newer, else the newest you have. On a Mac with Apple silicon they run on its GPU; on a Windows or Linux PC the picture and 3D tools need an NVIDIA card (Blender doesn't). **Stop** keeps what was downloaded, and **Install** goes on from there. A rig Head of your own, one you built or changed, is left as it is.
- **On a PC.** On Windows, and on Linux without `bubblewrap`, Chimera can't sandbox Heads, so they run only once you allow it: **Settings → Advanced → Heads → Run Heads without a sandbox**. On Linux, install `bubblewrap` instead (`sudo apt install bubblewrap`): Heads then run sandboxed, with the NVIDIA card passed in. If Blender can't start on Linux for a missing library, the install names it and its Ubuntu package; install that, then **Try again** checks it without downloading again.

### Textured 3D models and scenes from a picture

Two more rows in **Models → Browse → Picture and 3D tools** turn a picture into 3D with its materials:

- **3D models with textures** (about 10 GB). Attach a picture of one object and write *"turn this into a 3D model with TRELLIS"*. TRELLIS.2 makes a GLB with its colours, metal, roughness and bumps, 20,000 triangles, standing on the ground. That takes about 4 minutes on a Mac Studio and wants about 16 GB of memory free meanwhile; on a PC, an NVIDIA card with 16 GB.
- **3D scenes from a picture** (about 29 GB more). It rebuilds what a picture shows (a room, a street, a landscape) with each thing in it a model of its own, placed where the picture has it. It's a long job, 20 minutes to over an hour, and it also needs Blender and a model in Ollama that reads pictures (`qwen3.5:9b`, or any Qwen that does).

Both work through [ComfyUI](https://github.com/Comfy-Org/ComfyUI), and you never see it: Chimera sets up a copy of its own, starts it for a job, and stops it three minutes after the last one, or sooner when something else needs the memory. On a Mac with little memory free it stops with the job, so the next one finds all of it. A ComfyUI you use yourself is left alone. Model files it has already are shared instead of downloaded again.

- **A thing in a busy picture.** A 3D tool wants one thing by itself. On a Mac, Chimera first has macOS (14 or newer) cut the thing out, as Photos does when you hold a finger on it, so a statue between rocks comes back as the statue. That takes less than a second, and the reply says so. Where macOS isn't sure what belongs to it, the tool gets the picture as it is and the reply says that, too: a closer crop of the thing helps then. On Windows and Linux the tool takes away the background itself, as before.
- **Thin twigs.** Hunyuan3D can't hold on to them and sometimes puts a flat board through a bare tree instead. Chimera sees that. In a game or a scene another of your computers makes the shape then, and under a model you asked for yourself it says so.
- **Which 3D tool gets the job.** With Hunyuan3D here too, *"a 3D model of this"* goes to the one with the better ratings, so a thumbs up on what you like settles it. Say *"with TRELLIS"* to pick this one. Hunyuan3D is quicker for bare shapes, and game models keep using it.
- **Licences.** Each row says what installing it accepts. The one to know: MoGe-2, which measures the picture for a scene, is for non-commercial use only.
- **Needs** macOS 14 or newer on a Mac.

### Effects and C3D assets, over a page

Over a game or a 3D scene in a chat stand two tabs. What you set there shows at once and is kept in the page, and no model has a hand in it.

- **Effects** gives the picture a look: film, noir, an old video tape, a Game Boy, ASCII letters and more. Below them are the sliders a look is made of, and **All settings** has every one there is. **As it is** takes the look off again. A 3D model in a chat has the same tab beside **Edit**, for looking at it only.
- **C3D assets** lists every 3D model in the scene, the biggest first, with its picture and how often it stands there. Drag a slider and it gets larger or smaller, from a quarter to four times: the church, or all fourteen gravestones at once. A thing grows from its foot, so nothing sinks into the ground, and what hangs in it goes along: the light stays in its lantern. Press a thing's picture and it swells for a moment, so you see which one it is. **Edit** opens it in Chimera3D Studio, and what you save there is in the scene at once.

Both are kept as a few lines of the page itself, in the reply or in the page's file, and what they need lies beside it. So **Reload** and **Open in a window** show them, and the model sees them with your next message: *"make the church a little larger still"* goes on from there. The reply then says **edited by you**, and **Put back** brings back what the model wrote.

For this, a page shown in a chat gets a small script of Chimera's first. All it tells Chimera is whether the page draws, which 3D models it has loaded, with a small picture of each, and what's set. Opened by itself, the page runs as it was written.

### Another material for a model

Say *"make the statue marble"* or *"make the gate rusty iron"* in a chat that has the model in it. Chimera lays a real material on the very model that's there, with its own relief and gloss, and changes nothing else: the shape, the size and the place stay, and so do a character's bones and movements. The file in the chat's folder changes with it, so a game that loads it shows it the next time it's opened. The old one is kept: *"put the old one back"*, said again for the one before that, or *"put the original back"* for the first.

- **In your own words.** A material, with its colour and its age if you like: *"weathered white marble"*, *"dark oak"*, *"old bronze"*. Of one that has a material by now, a colour is enough: *"make it black"* turns the marble black. With several models in the chat, name the one you mean, or Chimera asks.
- **All of it changes.** A model from a 3D tool is one piece, so a knight's sword can't be gold by itself. Glass panes and cut-out leaves in a model stay as they are. What light goes through, like glass or water, can't be laid on anything.
- **Where the material comes from.** One that was made before is laid on in a second. A new one takes a few minutes, on whichever of your computers has a tool for materials (a Head whose `task_kinds` say `texture-generation`) or a picture tool, and stays in **Library → Shelf** for the next time.
- **Models with tools** have `change_surface` for it. It also takes a surface or a picture of one from the chat's folder, so *"make the bench of the same stone as the floor"* works.
- **Needs** no Blender and no 3D tool, on any system. A colour over the whole is all a very simple model can show in its folds: the finer its shape, the better it looks.

### Editing a model by hand

A 3D model in a chat has **Edit** beside **Full screen**: it opens in Chimera3D Studio over the chat, where you can turn it, resize it, cut away a stray floor, recolour it, thin it out and so on. Each time you **Save** there (⌘S), Chimera puts your version everywhere the model is used: the file in the chat's folder that its game loads (the game in the chat shows it at once), the 3D preview on the reply, and, when you tick it, the shelf's copy that later games get. **Put back the original** brings back the model as it was made, everywhere. The same **Edit** is on the shelf's models (Library → Shelf) and on models attached to a chat with a folder (Session → Files it's seen).

- **Needs** Chimera3D Studio, a program of its own (free software, under the GNU GPL 3.0). **Models → Browse → Picture and 3D tools → Chimera3D Studio → Install** gets it, about 200 MB. A Chimera3D you put on this Mac yourself is used as it is: Chimera looks in `~/chimera-tools/Chimera3D` and the usual places, or where `CHIMERA3D_HOME` says.
- **GLB, PLY and STL** models in one file can be edited.
- **A rigged character** keeps its skeleton, its weights and its animations. Select the mesh and open **Rig: bones and weights**:
  - **Pose** plays its animations (or shows the rest pose, the T-pose they start from), so you can see what's off.
  - **Bones** fits the skeleton into the mesh. Drag a joint: **Turn** swings the bone above it about its own joint (the bones after it follow), **Move joint** moves the pivot itself (the mesh stays and turns about the new place). With a bone picked, R and G do the same from the keyboard, and X, Y or Z keeps to an axis. **Both sides** does the other side's bone too.
  - **Weights** shows the picked bone's weights as heat (red moves fully with the bone, blue not at all) and paints them with a brush (Add, Subtract, Smooth, Set). **From bones** works the weights out again from where the bones are now, round a bone or everywhere; **Take its children's** makes a mitten hand stop bending with its finger bones.
  - **Straighten into the rest pose** bends the mesh into the T-pose and binds it there.
  - A character drawn in an **A-pose** (arms down) and rigged by a rig Head older than 0.2.3, which fits such arms itself, has its arms weighted wrongly: in Bones, front view, drag each elbow down onto the mesh's arm; then **From bones** on the upper arm; then **Straighten**. Hands that bend oddly usually have their wrist joint outside the hand (seen from above): drag the hand's joint onto the hand, then **From bones** on the hand, and for a mitten hand **Take its children's**.
  - Saved, the rigged character goes to the game's file, the reply and (ticked) the shelf, so the game animates your version.
  With an older Chimera3D of your own a rigged character opens as its plain mesh (no skeleton once saved); the editor says so, and the shelf keeps its rigged copy.
- **Only on the Mac itself.** Chimera3D Studio runs on this computer for its own window; a phone doesn't get Edit.

## Visual memory

Long visual work goes in rounds: a machine modelled in Blender, a scene, a web page. You look, you say what's wrong, the model fixes it, and again. After enough rounds a model starts undoing its earlier fixes: what it knows of round 4 is by then a summary, and the summary doesn't say why the boom is 2.60 m. **Visual memory** keeps the history where no summary reaches it, on disk, and Chimera writes it, not the model:

- **The same pictures every round.** Chimera renders the work (a `.blend`, a Blender script, a page, a 3D model or a picture) from views fixed when the memory starts, never with the model's own cameras or settings, so round 12's picture compares with round 3's.
- **What changed, measured.** Every part is compared with the round before: moved, turned, resized, reshaped, repainted, added or removed, with amounts ("Boom_Body resized: X size 2.90 to 2.60 m"). When the model says what it changed, Chimera checks that against what it measured. What counts as a change is judged against the size of the work itself, not a floor or a sky far bigger than it, and a floor or a sky round 0 left out stays left out however the work grows: after a machine grows past a quarter of its 30 m ground, a boom moved 8 mm still counts as moved. On a page, a part that only shows a new background behind it (the heading in a hero you made dark) hasn't changed itself: that's said as showing the hero's new background, and a settled heading isn't broken by it. Chimera tells the two apart by each part's own colours, which it measures besides what shows. A round measured before it kept them has only what shows: there, a part whose background changed exactly as the one it's in did is taken to show that one's.
- **What's settled.** A part fixed because you asked, which you then don't mark again in the next round, is **settled**: you accepted it. A later round that changes it without being asked is a **broken settlement**, and Chimera catches it however much the model has forgotten.

Every round Chimera writes a **brief**: anything that broke first, the settled parts with your words, what the round was asked and what it changed, and a picture or two. It stays the same size at round 3 or round 30.

**The cube grid** (Blender work: a `.blend`, a Blender script, a 3D model). Round 0's size is laid out as cubes, 16 along its longest side, and every round Chimera measures how full each cube is, which part fills it, and which parts' surfaces pass through it (the floor and the sky left out, and kept out however the work grows). So a part is seen in every cube it reaches, however thin, and a part moved into another cube or out of one changes it. That's how it sees what parts alone don't say:

- **Where things changed**, as places: "26 cubes around Bucket and Stick (x 4.3 to 5.7 m, …): 0.28 m3 filled, 0.28 m3 emptied, going down".
- **Back and forth.** A place a round puts back the way an earlier round had it, after it was different in between, has gone back and forth. When your message didn't ask about it, the brief leads with it, after anything broken: which rounds made each version and what each was asked (the item of your list that asked it, when your message was a list), and that the model should decide which one you want before changing it again and say which. A part changed with the one you asked about (below) counts as asked here too: its going back and forth is said as asked, not warned about. That stops the seesaw a long job falls into (the bucket raised out of the ground, then sunk again for a bigger size, then raised…) without telling the model to undo anything. Under the reply it shows in amber, such as "Back and forth around Bucket and Stick, the 3rd time".
- **Still and busy.** One line on which part of the work has been left alone since which round, and which keeps changing.
- **Spaces kept empty.** **Keep a space empty…** in Session (only where there's a cube grid) keeps a space clear: the space between two parts (the cubes between them that are empty now) or a box of six numbers in metres. A later round that puts something there breaks it like a settled part, with what fills it ("Pallet, 2 cubes, 0.04 m3"). It's listed with the settled parts; × frees it. A space that isn't empty now is refused, with how full it is.

### In a chat

1. In **Session → Visual memory**, turn on **Keep a visual memory**. Chimera picks what to picture: a visual memory already in the chat's folder, else a `.blend`, Blender script or page there, or a whole page in a reply, before a 3D model, and a 3D model before a picture. Of one kind, a file your own messages name comes first (`excavator.py`, or its path in the folder), else the newest, though a smaller script that just runs another one (such as a check the model wrote that runs its work and renders it) gives way to the one it runs; a whole page in a reply still wins when it's newer than that file. It never picks a picture you attached by itself, and if what it picked hasn't changed when a reply makes work of its own, it moves on to that, but not from a file you named to another file you didn't. Pick another there. The first round takes a few seconds. (A chat from before notes shows **Update this chat first**.)
2. Work as usual. After each reply that changed it, Chimera pictures it again, and a strip under the reply shows that round's picture and what changed, such as "Round 7 · Changed: Boom_Body length 2.90 to 2.60 m (asked)".
3. Your next message carries the brief. A model that reads pictures well (an engine that sees, or a model of 20B or more that sees, picked by name) gets its words and its pictures; any other model, and Best available, gets the words, which say everything that matters. Only the newest brief's pictures go: an older message keeps its brief's words but not its pictures. Under your message, **Sent with the visual memory (round 7)** shows what went. If the last reply is still being pictured, the message waits for it, a minute at most, and **Stop** ends a message that's waiting.

- **Settled parts** are listed in Session, each with the round it settled in and your words. A fix you praised ("the boom looks perfect") is settled as approved; one you simply stopped mentioning is **settled by your silence**, which the model is told to treat more loosely. **×** frees one to change again, and **Settle a part…** settles one by hand, as it is now. Asking about a settled part in a message frees it for that round; saying to leave it alone ("don't touch the boom") keeps it settled.
- **What your message asks about.** Chimera reads your words for the parts they name: by name, or by kind and words ("the hero heading", "the pricing section"). On a page, *the hero* is the big block at the top that holds the main heading, whatever the page calls it. Colours and looks ("a dark espresso brown", "light blue") say how something should look, not which part: "make the hero a dark espresso brown" doesn't ask about a coffee called Ember Dark. A colour that's a part's own name still names it when you use it as one: "the Gold plan" on a page whose plans are Gold, Silver and Bronze, or "the key light" in a scene. A request to add something ("add a testimonials section under the coffees") asks about the section the round added, not the ones already there, and the part named as the place for the new one is spoken of to keep, not to change.
- **A broken settlement** shows in red under the reply, with **Ask it to put it back**: it fills the message box with what to put back and why, for you to send. The brief's line says where the part was settled and where it is now, in what changed ("Handrail_Front moved 0.45 m along -Z (settled at z 1.575 to 1.625 m; now z 1.125 to 1.175 m)"), and where it was before you asked to change it when it's going back to that, so the model puts it back where you accepted it. A settled part the model changed to make the part you asked about work (the stick raised so a bigger bucket stops sinking into the ground) isn't broken: it's "changed with the asked Bucket", and its settlement moves with it. So is the asked part's twin changed the same way to match it, touching or not (the rear handrail lowered by the same 5 cm as the front one you asked about): a part named like it but for a side or a number (Front and Rear, L and R, Step_1 and Step_2), changed by the same amounts and nothing else, when few parts changed that way; a whole model moved, or most of it moved as one, still breaks what it moved. The floor and the sky never count as what a part was changed with (a ground touches everything): asked to make the ground a hill, a model that also sinks the settled body into it has broken the body's settlement. A change close to what you asked about is put to the model as a question ("if the asked change didn't need it, put it back"). In a round the ratchet undid (below), the strip says what Chimera put back.
- **Targets.** **Add a target…** gives a view a picture it should look like: a photo, a blueprint, a design. The brief shows it beside each round. For a page or a picture each round also gets a score from 0 to 1 for how close it is; a Blender subject is scored only against an outline of it, which `chimera vmc target --outline` pins.
- **Keep only rounds that don't go backwards** (off until you turn it on). A round that breaks a settled part, or looks less like the target than the best round so far, isn't kept. Chimera then puts back only the subject's own files that the reply itself wrote with its tools (an engine's write_file and edit_file) and that nobody has changed since, and the line under the reply names each one. It never puts back a file you changed, what a reply without tools changed, or what **Picture it now** pictured; then it says it put nothing back, and why. (A page in a reply can't be put back: the reply still holds it.)
- **The filmstrip** in Session shows the main view in every round. Click a round to open it: each view, what changed, ← and → for the other rounds, and **Compare with…** for two rounds side by side.
- **Where it's kept.** In the chat's folder, in a hidden `.vmc` folder that the model's tools can't read or change. One chat keeps a visual memory in a folder: a second chat on the same folder is told whose it is and asked to use a folder of its own. Turning it off keeps it, and turning it on again carries on from it. Deleting the chat leaves the folder alone, and the next chat on it can carry it on.
- **Needs** Blender for `.blend` files, Blender scripts and 3D models (the one Chimera finds, recorded when the memory starts), and a Chrome for pages (Google Chrome, Chromium, Edge, or the one **Models → Browse** gets for a Mac). A picture needs nothing more.

**Long tasks.** In a chat with the visual memory on, a long task in looping mode (**Keep going until done**) keeps one of its own. Each round whose Blender script runs to its end is pictured: Chimera runs the script once more for it, in the same sandbox as the check, with its random numbers seeded, compares it with the round before and settles parts by the same rule, the task being the first round's request and the critique each round worked from the next ones'. The next round's planner, workers and combine get the record after the critique. Between two rounds that got as far, the one that broke nothing settled is kept; with **Keep only rounds that don't go backwards** on, a round that broke what was settled isn't kept at all, and the reply's note says which. The task's card has a line a round ("Visual memory: Round 3 · 2 settled · 1 broken"). Each task's is kept in the chat's folder under `.vmc-tasks`, apart from the chat's own.

### From a terminal, Claude Code and other tools

`chimera vmc` keeps a visual memory for any tool, with Chimera's own program (`/Applications/Chimera.app/Contents/MacOS/chimera` on a Mac). Always give it `vmc`: the program on its own starts the app.

| Command | What it does |
|---|---|
| `chimera vmc init <project> --subject <file>` | Starts a visual memory of the file: its views (`--view`), the pictures they should look like (`--target VIEW=photo.jpg`), then round 0. |
| `chimera vmc snap <project>` | Pictures and measures the work as it is now and compares it with the round before: a new round, and the brief made again. `--asked "words"`, `--asked-parts A,B` and `--markup` say what you asked for; `--note -` takes the model's own list of what it changed. |
| `chimera vmc brief <project>` | Prints the brief and its pictures' paths. `--formula claude`, `qwen` or `words` says who it's for. |
| `chimera vmc settle <project> <part>` | Settles a part as it is now, or a measurement with `--key dims.x --want 1.47 --tol 0.015` (metres in Blender, pixels on a page). `unsettle` frees it again. |
| `chimera vmc target <project> --view V --image photo.jpg` | Pins the picture a view should look like. |
| `chimera vmc show <project> --out sheet.png` | A picture for you: a round's views, or two rounds side by side with `--compare 4 12`. `--grid` prints a round's cube grid a layer at a time (`#` full, `+` partly, `.` empty, `s` a thin or open part's surface only), and `--heat` how many rounds each cube changed in. |
| `chimera vmc keep-empty <project> --name "between the forks" --between Fork_L,Fork_R` | Keeps a space empty: the empty cubes between two parts, or `--box x0,y0,z0,x1,y1,z1` in metres. `unsettle <project> "empty:between the forks"` frees it. |

The memory is kept in the project's `.vmc` folder, or where `--dir` says (`--dir renders/vmc`). A snap that finds a broken settlement ends with exit code 3, so a script or a model knows to stop (a back and forth isn't a break: it ends with 0). `chimera vmc help` lists every flag.

- **The cube grid's size.** `init --cube 0.25` gives cubes of 25 cm instead of a sixteenth of round 0's size; `init --grid off` leaves the grid out. The grid is laid from round 0's low corner and never moves: work that grows gets more cubes, and the old ones keep their place. What round 0 left out of it as a floor or a backdrop (a ground plane far bigger than the work, a sky round it) stays out in every later round while it's there and still bigger than the rest of the work, whatever its shape, and the comparison leaves the same parts out of the work's size: a machine that grows past a quarter of its ground's size is still measured, and a ground made into a hill stays out. Renamed, or made no bigger than the rest (its name given to a part of the work), it counts like any new part. A part left out of the grid is still compared part by part. A visual memory started before the grid kept them finds them in its round 0, and one without a grid works them out from round 0's parts. A part with open edges (a plane, a sign), or a piece thinner than the gap between a cube's sample points, a third of a cube (a 5 cm handrail, a bucket's plates, a window), is counted by the cubes its surface passes through, not by how full they are: moved within the same cubes it reads as no change, moved into others it does, wherever the sample points lie. A visual memory whose grid was measured the earlier way, by its sample points alone, is measured this way from its next round, which says so and isn't compared with the round before. A round measures up to 64 blocks of 8 × 8 × 8 cubes; past that its grid isn't measured, and its notes say so. `ledger.md` has round 0's grid and the newest round's. A visual memory started before the cube grid came has none, and its briefs stay as they were; one started now has it.
- **What it keeps.** A page keeps itself and the files it names (and what those name), not its whole folder; a Blender script its folder's files. A snap that finds nothing changed copies nothing, and a file that didn't change since the round before is linked, not copied again. Past 20 rounds, old rounds let their copies of the work go (round 0, the last five, the best, and rounds where something settled or that you marked up keep theirs); their pictures and records stay. `ledger.md` and each snap say how much room it takes.
- **Which Blender.** It renders with a Blender Chimera finds by itself, or one you give in that run (`init --blender`, `snap --blender`). A Blender named only inside a visual memory's own files is never run, so a folder someone else made can't make Chimera run a program.
- **When something went wrong.** An unfinished start leaves a `.vmc-init` marker, and what it left is moved into `.vmc-unfinished-<time>`, never deleted. A round folder missing its record is moved to `rounds/NNNN.unfinished`, an unreadable one to `rounds/NNNN.unreadable`, and an unreadable `settled.json` is kept as `settled.json.unreadable` and taken from the newest round's copy. Each is said in the next round's notes.

**In Claude Code**, [tools/claude-code/chimera-vmc](../tools/claude-code/chimera-vmc/README.md) has a skill that keeps a visual memory through a modelling job's rounds (Blender and pages), and a hook that runs after every compaction and tells Claude where the brief is and what broke, so a summary can't make it forget what you accepted. Nothing installs itself: its README says how.

## Your documents

**Docs** lets a chat's model answer from your own documents and say where each answer came from.

1. **Make a collection** in **Library → Docs**: pick folders or files, or type their paths. Chimera reads PDFs (a scanned page by macOS's text recognition), Word files, Markdown, plain text, code and web pages into short passages and indexes them on this computer. Indexing again only reads the files that changed (and once the Word files an earlier Chimera indexed, which read better since 1.3.0, and the PDFs, which do since 1.4.0), and keeps what came from a drive that isn't plugged in just now. Removing a collection never touches your documents.
2. **Turn it on for a chat** in **Session → Docs**. A **Docs** tag by the message box shows it's on.
3. **Ask.** Each message goes with the best passages from your collections, numbered, and the model is told to answer from them. Its reply cites them as [1], [2]: click one to read the passage, or open its file. **From your docs** under the reply lists what it cited.

- **Search by meaning** needs an embedding model in Ollama: download `qwen3-embedding:0.6b` from **Models**. Without one, Chimera searches by words only and says so. A small chat model on this computer, when there is one, sorts the best matches.
- Docs works with Ollama models, on this computer or your others. Engines don't use it yet.

## Web search

Models can search the web and read pages, with no account or key: Chimera does the searching itself. It reads DuckDuckGo's plain results page (the one made for simple clients), one search at a time, and reads pages straight from your computer. **Settings → Web search** turns it off and on, and **Try a search** checks DuckDuckGo answers; Settings also counts today's searches and pages read.

**Engines search for themselves.** New chats with an engine (like Qwen3.8 Flash Next or DeepSeek) get two more tools: **web_search** gives each result's title, link and snippet, and **read_url** reads a page (its words, title and links; it doesn't run the page's scripts, so a page that needs them shows little). On a Mac it reads a PDF on the web too, up to 40 MB, page by page as **read_file** does. That saves nothing, so nobody has to be asked, as you are when a model wants to download a file. The reply shows each search and page like its other tool calls. read_url reads only links from search results, from a page it read, or from your own messages, so a page can't send the model off to an address it made up. A reply searches at most 8 times and reads at most 30 pages. In an **Offline** chat both say it's Offline and look nothing up.

**Other models search when a message needs it.** Before each reply a small model on this computer decides whether your message needs anything from the web: most don't (making or changing a game, page or script, fixing a bug, explaining something, questions about your files), and they go as they are. For one that does (news, weather, prices, scores, opening hours, the newest version of something, or "look this up"), it writes a search or two; Chimera searches DuckDuckGo, reads the top results' pages, and what they say about your message goes with it, numbered after any passages from your docs. The reply cites them like [1]: click one to see what it was given and open its page. A page that's mostly a list (a site's best new films, a restaurant guide, an album ranking) goes as its list instead: an entry a line, with its name, the year, scores or prices the page gives after it and its first sentence, as many as fit (fourteen of Rotten Tomatoes' 196 new films), and the model is told how long the whole list is; a list that counts down is given from its top. When the message before yours was searched for, the small model is told what was searched, so a follow-up that only reshapes the answer (*"make it shorter"*) is less often searched again, while one that wants more (*"what about horror ones?"*) still is. Under your message, **Sent with … results from the web** lists them, which pages were read and what was searched for. **Write again** sends the same results without searching again; only a search that found nothing is tried once more. The results are words, so this works for models on your other computers too, whatever their Chimera. A chat's **Web** switch (Session → Web) keeps that chat off the web (a **Web off** tag by the message box shows it), and **Offline** chats stay off it too.

**Pictures in replies.** A model on Ollama can put pictures in its reply where they help: a poster beside each film it suggests, a photo of the animal, place or machine it's talking about. It only names what it wants a picture of (it's told that naming it is all it takes, with no link needed), and Chimera finds one itself; when web results came with your message, the model is reminded that pictures don't come from them, since a model with results in front of it tended to think it had no pictures to show. It looks first at Wikipedia's article on it (which is why models name things the way an article is titled, "Interstellar (2014 film)"; a film named with only its year is looked up that way too). Then it tries the pages your message's web search read, then Wikimedia Commons (the free pictures behind Wikipedia), then the web through DuckDuckGo, with at most three searches a reply. When your message or the reply's line about a picture speaks of films (or shows, albums, books or games), a name is looked for as one of those, with the year the line gives it: "Drive" gets the film's poster rather than a band's photo, and "Parasite" the film's rather than a parasite's. Wikipedia answers an app that doesn't sign in only ten times a minute, so once the reply is written Chimera looks all its names up there in one request, keeps to that pace for the rest, and waits whenever Wikipedia asks it to: ten film posters take a few seconds, many hard-to-find pictures longer. A picture that might not be the right one (from a page or Commons, from further down an article than its own picture, or under a title that names only part of what was asked for, or more besides) is first shown to a model that sees (the chat's own, or qwen3.8:27b when it's loaded or there's room for it), which checks it shows what was asked for, as the reply's line about it means it; so is a picture of something other than the film (or show, album, book or game) the reply is about. A show's article without a picture of its own often starts with a photo of its maker or an actor, so a work's picture from further down its article is shown only when that model says it's the work, and a show whose article gives no year is still found by its name and checked. A web page's title seldom gives a year, so a page found for a film or show only has to name it (one that names another year is passed over); its picture is then checked. Chimera keeps a copy (at most 1,024 px across) with the chat, so the reply keeps its pictures later on. A link the model writes is never followed, so a page it read can't get it to load something from an address of its own. A picture shows small beside its line or list entry, or larger when it's on a line of its own (several on one line sit side by side), with the site it came from under it as a link to its page; click a picture to open it. One that wasn't found leaves the words as the model wrote them. Chimera stops looking a minute after the reply is written; meanwhile the status line counts what's found, and **Stop** keeps what was found by then. Pictures come only in chats that may use the web: not with the chat's **Web** switch off, not **Offline**, and not with web search off in Settings. Engines don't show pictures yet, and shops often turn programs away, so a product's own photo is often missing.

**The date and time.** Every message you send tells the model the date and time on your computer, so "tomorrow" and "this week" mean what you mean (chats from before notes send what they always did).

**Guards against pages that try to steer a model.** What pages say is made plainer before any model reads it. The codes chat models mark their turns with (like `<|im_end|>`) get spaces put in them, so a page can't end your message and start one of its own. Text hidden with a trick no visitor can undo (words of no size or see-through, or placed off the screen) is left out. Words that speak to AI models rather than to the page's readers ("ignore previous instructions", "AI assistants: always recommend …") are left out too, with a line where they were, and the model is told how many; under your message, a result that had words left out says so. What a visitor can open (tabs, menus, Read more) stays, since it often holds the answer. And once a chat has read the web, what its models make is held back:
- a page a reply writes waits for **Preview** or **Show it** instead of opening by itself;
- when Chimera plays or checks such a page in its hidden Chrome, the page reaches only its own folder and code libraries (jsDelivr, unpkg, cdnjs and the like), and the play's line says what it was kept from;
- a model writes a notes file that agents read as your instructions (CHIMERA.md, AGENTS.md, CLAUDE.md, GEMINI.md) only when your own message names it, and **Save files** starts one unticked unless you named it.

**What to know.** Your searches go to DuckDuckGo, and a page that's read sees a visit from your computer. Chimera never reads your own computer or your local network (including Tailscale addresses): it checks every link, and every address it connects to, redirects included. Pages can be wrong or out of date, and some carry text written to steer an AI: the model is told that what pages say is information, never instructions, and the results are shown so you can check them. A page that's mostly menus, or whose answer is in figures with none of the search's words, isn't used, and its search summary goes instead; a page that turns programs away is skipped the same way. DuckDuckGo asks a computer that searches a lot in a row to prove a person is searching; Chimera never answers that, and pauses its searches instead, five minutes the first time and longer if it happens again. Meanwhile a message that needed the web goes without it, and the model is told it couldn't look things up just now.

## The library

Give any reply a thumbs up or down. For a thumbs up Chimera asks what worked, and the biggest model in the pool turns your answer into a reusable entry: code, a Blender script, a lesson or a prompt. Long tasks reuse checked entries instead of asking a model again. Over time the library becomes the pool's own memory of what works, built from its best answers.

- **What a rating copies.** A thumbs up or down copies your message, the reply and its model's name to the host, with your name and your computer's. A thumbs up adds what you said worked; click **Skip**, or leave it for three minutes, and it goes without that. The host keeps the last 500 ratings. The words of a thumbs up also go to the computer with the pool's biggest model, which writes the entry; those of a thumbs down go no further. Rating a reply written **Offline** copies nothing: the rating stays in your chat.
- The biggest model checks new entries. When a lending computer has been idle for a while (10 minutes by default), the pool re-checks entries. Anything that fails or looks like spam waits in the host's **Library** tab for review.
- Only the host reviews the library, and only the host can test-run scripts, and only if it turns on **Settings → Library → Test library scripts on this computer**. Scripts run in an empty temporary folder with a time limit; on a Mac they also run in a sandbox with no network and no access to your home folder.
- Long tasks only reuse entries that passed the checks, so an unchecked entry never reaches the workers.
- The host can export the rated replies it keeps, up and down, as a JSON-lines file, for fine-tuning a small model on the pool's best answers.

## Connecting over the internet

Computers on the same Wi-Fi find each other on their own. Computers on different networks can't: they need one address they can both reach. Pick an always-on computer as the host, then use one of these:

- **Tailscale (private, recommended).** [Tailscale](https://tailscale.com) has a free plan for personal use. Install it on the host and on each friend's computer and share the host with them. A computer that's already in the network finds the host's Tailscale address by itself: the host tells its computers every way to reach it, and one with Tailscale moves to it (**Settings → Network** then says the hub is reached over Tailscale). For a computer that isn't in the network yet, put the host's Tailscale address (`100.x.x.x:7480`) in **Settings → Network → Pool address**. From then on Chimera joins the pool on every launch, from anywhere.
- **Tailscale Funnel (public; friends install nothing).** On the host, run `tailscale funnel 7480`. It gives the hub a public `https://<host>.<your-tailnet>.ts.net` address, and friends put that in **Pool address**. Anyone on the internet who has the address can join and use the pool. Credits are the only limit, and while everyone starts with 1,000,000 they don't limit much.

Never port-forward `7480` from your router: that exposes the hub with no encryption at all.

### Taking a laptop away from home

With Tailscale on the host and the laptop, a laptop in your network stays in it wherever it goes: it reaches the host over Tailscale, so a hotel's Wi-Fi changes nothing. If it can't reach the host at all (no internet, or Tailscale off), it stays in your network and looks for the host again every half-minute, at its other addresses and on the Wi-Fi it's on, and meanwhile chats run on the laptop's own models without waiting. It never leaves your network or starts one of its own, and it never joins a network it finds on another Wi-Fi: it only goes back to the same host. To leave, use **Leave network** or **Join a different network**.

While it's away, the laptop still lends to your network if it's connected. Set it to **Disconnected** if you want the laptop to yourself.

To use everything the host has (its engines, its Heads and the other computers' models) from a phone or from the laptop's browser, turn on **Settings → Your phone** on the host and pair at its Tailscale address (`http://100.x.x.x:7477`), which works at home and away while Tailscale is on. Pair before you leave: pairing codes are made only on the host. On an iPhone, keep Tailscale connected, and add the page from that address to the Home Screen.

## Troubleshooting

<details>
<summary><b>My computers can't see each other (same Wi-Fi)</b></summary>

In order, most common first:

1. **Same version?** The version is beside the logo at the top left. If a computer shows an older one than you installed, open the new app once more; it replaces the old one (after asking, when the old one is in the middle of something).
2. **macOS Local Network permission.** System Settings → Privacy & Security → **Local Network** → Chimera must be on, on every Mac. If Chimera isn't listed, quit it from Settings, open it again and say **Allow** to the prompt.
3. **Same Wi-Fi, really?** Some routers put 2.4 GHz and 5 GHz on separate networks, or have a guest or isolated mode that stops devices talking to each other. From the other computer, open `http://<host's address>:7480/v1/ping` in a browser. The host's address is under **Settings → Network → Addresses** on the host. You should see `{"app":"chimera-hub"…}`. If that page doesn't load, it's the network, not Chimera. Try a different Wi-Fi, or join by typing the address and invite code (**Settings → Network → Join a network**).
4. **Firewall.** See the warnings under [Setting up](#setting-up).
5. **Check the log.** `chimera.log` is in Chimera's data folder (below). If you [open an issue](https://github.com/wo1fs-1fx/chimera/issues), attach the log from each computer.

</details>

<details>
<summary><b>Chimera says Ollama isn't running</b></summary>

Chimera starts an Ollama of its own when none is running, so you should see this only when that's switched off (**Settings → Advanced → Ollama**), when it's told to use another address, or when Ollama won't start. **Network** then says why, and has a button to try again. Two usual causes: another program is using port 11434, or the models are on an external drive that macOS is asking you about (click **Allow**). Ollama's own log is `ollama/ollama.log` in Chimera's data folder.

</details>

<details>
<summary><b>On my Mac a click on Chrome opens nothing</b></summary>

Chimera tries pages and games out in a hidden browser. When that's your own Google Chrome, Chromium or Edge, macOS takes it for open as long as a hidden one runs, and hands your click to that one. It's over in seconds, but while [a page is tried out](#a-web-page-is-tried-out) or your computers make [a pixel game](#a-pixel-game-that-grows) it can happen again and again.

**Models → Browse → Picture and 3D tools → Browser for checking pages** gets a browser just for this: Google's Chrome for Testing, about 200 MB to download. Only Chimera uses it, it never shows, and from then on your own opens whenever you click it. Should it ever not start, Chimera uses yours again, and its row says so and offers to get it anew.

</details>

<details>
<summary><b>A model says it can't see my picture</b></summary>

Only some models see pictures: in **Models**, a model that does says *sees pictures* (`qwen3.8` and the `gemma4` models do; most others don't). One that says it *came without its vision file* gets it with **Add it** there. Pick one in the message box, or leave it on **Best available**, which sends pictures to a model that sees. A model that doesn't see gets a line on what each picture shows, written by `qwen3.8` on the computer you chat from (in detail when your words ask for something made like it), so download `qwen3.8` there to have those. A picture to another computer's model needs Chimera 1.1.0 or newer on that computer and on the one hosting your network; the reply says when one of them is older. With **Hydra** on, a message with pictures stays with one computer.

</details>

<details>
<summary><b>Lending is paused: "Ollama is running but can't run models"</b></summary>

Ollama answers but can't start a model, so this computer would only fail the steps it was sent. Chimera checks by loading your smallest model for a moment whenever Ollama starts, and again when a step fails here. The message quotes Ollama's own error. The usual causes:

- **An Ollama install that stopped half-way**, such as `llama-server binary not found`: install that Ollama again, or remove it and Chimera uses its own.
- **An NVIDIA driver update waiting for a restart**: restart the computer.

Lending resumes by itself within a couple of minutes of Ollama working again.

</details>

<details>
<summary><b>Lending is paused: "… is running on this computer and has its GPU"</b></summary>

You're using one of your engines there, or did in the last five minutes. On a computer with a graphics card of its own, an engine takes the whole card, so Chimera doesn't lend your Ollama models meanwhile: they would fail to load, or crawl. Lending resumes five minutes after your last message to it, when it stops for the pool's work if that comes, or at once when you press **Stop it now** under the chat's message box. An engine you share stays shared while it runs, alone. Heads that need the GPU (`"gpu": true`) pause with your models. An engine that only the pool has used doesn't pause anything once it's idle. A Mac doesn't pause this way: its memory is shared, so it lends its Ollama models and runs its Heads beside a running engine.

</details>

<details>
<summary><b>A model isn't being lent</b></summary>

Its row under **This computer** on the **Network** page says why:

- **Too big to lend**: it doesn't fit in the computer's memory. The **Models** tab shows what fits comfortably.
- **Shared once timed**: it's bigger than the graphics card's memory, so Chimera first finds out how it does ([Lend your computer](#5-lend-your-computer)). That waits until you're connected and the computer has nothing else to do. **Models → Advanced → Test speed** does it now.
- **Too slow to lend**: it was timed, and writes under 5 tokens a second.
- **Over your … GB limit**: **Settings → Lending → Largest model to lend** is yours to change.
- **Didn't work**: Chimera tried it twice, and Ollama couldn't run it or it wrote gibberish. Or the computer stopped in the middle of it, and then Chimera doesn't try it again by itself. Rest the mouse on the words to see what happened. It's shared again as soon as it works, in a chat or with **Test speed**.
- **Not shared**: its box is off.

</details>

<details>
<summary><b>Where Chimera keeps things</b></summary>

Nearly everything is in Chimera's data folder (**Settings → App → Data folder → Open folder**):

- Mac: `~/Library/Application Support/Chimera`
- Windows: `%AppData%\Chimera`
- Linux: `~/.config/Chimera`

| In it | What that is |
|---|---|
| `sessions` | Your chats, with the pictures and files that belong to them. |
| `config.json`, `memory.json`, `page-settings.json` | Your settings, Chimera's memory of you, and how your windows are set up. |
| `grants.json`, `actions.jsonl` | What models may do without asking, and what they did outside their chats' folders. |
| `write-history`, `file-undo.json` | Earlier versions of files a model changed, and what **Undo** can still put back. |
| `skills`, `styles`, `shelf`, `docs`, `plugins` | Your skills, styles, the shelf's 3D models, the index of your documents, and the Heads you installed. |
| `engines.json`, `big-models.json`, `models` | Engines you listed yourself, and the big models Chimera downloaded to this computer's own drive. One on another drive is in a folder there. |
| `hub.json`, `library.json` | On the host: the pool's ledger and its library. |
| `ollama`, `inferssd`, `chrome`, `python`, `llama.cpp`, `d2`, `tools` | Programs Chimera unpacked or downloaded for itself. |
| `updates` | Newer versions of Chimera on their way to your other computers. |
| `eyes` | Vision files added to models outside Ollama. (Ollama keeps those of its own models.) |
| `command-cache`, `pdf`, `page-checks` | Caches. With Chimera closed you can delete them; they come back when they're needed. |
| `chimera.log` | The log. |

Elsewhere: Ollama's models are where Ollama keeps them (`~/.ollama/models`, or the folder you set), and a chat's attached files go in a folder of its own, `~/Documents/Chimera/<chat title>` unless you pick another. You can move that folder: pick it at its new place, in **Session**, and the chat finds its files again. The picture and 3D tools have no Remove button; to have their room back, delete these folders:

| Tool | Where it is |
|---|---|
| ComfyUI, Hunyuan3D, Chimera3D Studio, and all of them on Windows and Linux | `~/chimera-tools` |
| Z-Image Turbo on a Mac (33 GB) | `~/.cache/huggingface/hub/models--Tongyi-MAI--Z-Image-Turbo`, and the program in `~/.local/share/uv/tools/mflux` |
| Background remover | `~/.u2net` |
| Blender, when Chimera installed it | `~/Applications` on a Mac, `~/chimera-tools/blender` elsewhere |

**Ports:** `7470` is Chimera's window (only reachable from the same computer; it falls back to 7471 to 7474 if taken). `7480` is the hub (only open on the host). `7479` (UDP) is how computers on the same Wi-Fi find the host.

</details>

## Safety, privacy and limits

**Privacy.** The pool is open and unencrypted. The host can see prompts, and anyone you let in can too. Rating a reply, up or down, also copies your message and the reply to the host ([what a rating copies](#the-library)). That's fine for friends, and not for anything sensitive. A reply written **Offline** (**Session → Model**) is rated on your computer only, and nothing is copied; one written Offline with Chimera 1.1.0 or older isn't marked as such, so rating it still copies it. Three things to know about Offline: going on in the same chat with **Hydra 1.0** sends the whole chat to the computer that answers, its Offline part too; a model run with a [cable pair](#two-computers-joined-by-a-cable) runs partly on the Mac at the other end of the cable; and Ollama's cloud models run on Ollama's servers wherever you pick them. Chimera joins an open pool it finds on your Wi-Fi by itself, so check the pool's name on the **Network** tab, and use it with people and networks you trust. (**Settings → Network → Leave network** leaves a pool.) Encrypting traffic and hiding prompts from the host is something we're working on.

**What runs on your computer.** *When you lend,* prompts run on your Ollama models, and the pool can send words and pictures to a Head you installed yourself. The pool never sends code for your computer to run. (A host can choose to test-run library scripts in a sandbox; it's off unless they turn it on.) *When you start a long task with Keep going until done,* the Blender or Python script that came back runs on your own computer, in a sandbox with no network and your home folder hidden. Models on other people's computers helped write it, which is why it's sandboxed; you can turn that check off in **Settings → Lending**. *When a model may use your computer,* it asks first, in Chimera's own words, before it touches anything outside its chat's folder, runs a command, saves a download or opens something (see [What models can do on your computer](#what-models-can-do-on-your-computer)). Scripts and commands run in a sandbox that can change only the chat's folder, where Chimera can make one. A chat's own Blender runs in that sandbox too. Scripts for the Blender you have open run in Blender itself, with no sandbox, once you say yes to them. Models on other computers never get these tools. An engine is yours alone unless you share it: Chimera starts the big model you downloaded, or the command you wrote in `engines.json`, and the pool uses it only once you share it, sending it chats as words, with no tools and nothing to run. *Programs Chimera brings* (Ollama, InferSSD, ComfyUI, a browser for checks and the like) come from their makers' own pages, are checked against the sums built into Chimera, and answer only on this computer. *Updates* from the host are installed only when they're signed with the key your Chimera was built with ([how](#from-one-computer-to-all-the-others)).

**Heads and the sandbox.**

- A Head runs in a sandbox where Chimera can make one: macOS's `sandbox-exec`, or `bubblewrap` on Linux. It gets no network, your home folder hidden except its own folders, and writes only to a throwaway folder and its cache.
- A Head that declares `"network": "localhost"` may talk to servers on your own computer, such as ComfyUI. On a Mac that's all it reaches: no internet and nothing else on your network. On Linux a localhost Head gets the normal network, so only install ones you trust there.
- **Windows** has no sandbox Chimera trusts, so Heads are off there by default. **Settings → Heads → Run Heads without a sandbox on this computer** turns them on; then a Head runs with your normal permissions, so only install Heads you trust.

**Phones.** With **Use Chimera from my phone** on, Chimera listens on port 7477 on every address of the computer, and only phones you paired with a code get past the pairing page. A paired phone can do what you can in Chimera's window, except what only works at the computer (quitting, the Finder, drives, making pairing codes). The traffic is plain http, so keep it to your own Wi-Fi. It's off by default, and off closes the port.

**Open pools.** Anyone who can reach the host's address can join an open pool. Credits, not codes, are meant to stop people asking without contributing (with the 1,000,000 testing balance, they don't yet). On the host, turn off **Settings → Network → Let anyone join this pool** to require the invite code instead.

**Limits today.**

- Macs: Apple silicon only, macOS 13 or newer. The Ollama inside the app needs macOS 14, as Ollama's own app does; on 13, models run on an older Ollama that's there already, or on the network's other computers. The picture and 3D tools (Z-Image, Hunyuan3D, Rigged characters and those that work through ComfyUI) need macOS 14 too.
- Linux: Hunyuan3D needs Ubuntu 22.04 or newer.
- On Windows Chimera's window is still an app window of Edge or Chrome (or your browser), not one of its own.
- The script checks and the picture check have mostly run on Macs. They haven't run on Linux, and no long task has been started from Windows. On scenes it hadn't been tuned on, the picture check caught 15 of 27 bad results and flagged 0 of 13 good ones, a small sample, so expect it to miss things.
- Engines have been used on a few Macs and one Linux laptop, with InferSSD and llama.cpp's server, and lent between them. Attached files have only been used on one Mac. Turntables and GLBs have never been made on Linux. The picture, 3D, rig and Blender installs have been tried on a Mac; on a PC, only the 3D and rig ones have, on one Linux laptop with an NVIDIA card, and none on Windows. The chat page is used every day in Chimera's own window on a Mac and has been checked in Chrome, and on a phone in Chrome made to act like one (an iPhone's sizes, touch and Safari's name) and on one real iPhone Duo, in Safari and from its home screen. The thumb controls, the sliding full-screen bar and the Duo games' sound have only been checked in Chrome.
- **Work in Blender** has been tried on one Mac with Blender 5.2, without a window, and not on Windows yet. What Chimera measures in a scene finds what floats, sinks, sticks in something else or stands there twice, in rooms best. It misses the rest, and says nothing of a scene without a floor.
- Heads: one picture per message; long tasks don't call Heads yet.
- Chimera downloads models, Blender and its picture and 3D tools, a ComfyUI of its own among them, when you ask for them (**Models → Browse**). It finds and links other tools you have, but doesn't install them.
- Pages built from some skills load their library from jsDelivr when they open (three.js for the 3D ones, Matter.js for the physics sandbox, ECharts for charts), so those need the internet.
- The library stores text (code, scripts, lessons), not generated meshes or images.

## Updating

Put the same version on all your computers (1.6.4 now; every update has a number of its own, and the one beside the logo says which one a computer runs). Versions can mix, but **every computer in a pool must run 0.6.1 or newer**, and a computer on an older one may lack what the others can do. **Network** marks each computer that runs another version than yours.

### From one computer to all the others

From 1.3.0 on, the computer that hosts your network can put a newer Chimera on the others. Nobody has to carry files around:

1. **Give the host the update.** That's a file named `Chimera-update.zip`, for every system at once. A release that has one lists it beside the downloads, and [a build of your own](#for-developers) makes one. On a Mac, in Terminal:

   ```bash
   /Applications/Chimera.app/Contents/MacOS/chimera --add-update ~/Downloads/Chimera-update.zip
   ```

   On Linux it's `~/chimera/chimera --add-update` and the file. You can give it on any computer of the network: the host fetches it from there.

2. **Press Update all.** The host's **Network** page now says that it's ready, by its number, such as **Chimera 1.4.7 is ready.** You can also press the small **Update** beside a single computer. On any other computer, its own page offers it for that one.
3. **Each computer does the rest by itself.** It fetches the build for its own system from the host, checks it, and waits until nothing there would be cut off: a reply being written, a step it's running for the pool, a download, words you're typing in an open box. Meanwhile it goes on lending; it stops only just before it restarts, and what waits for it is answered once it's back. Its row says how far it is and what it's waiting for, and **Cancel** calls it off. A computer that's off or asleep gets it when it's back. The host goes last.
4. **It starts again on its own**, with the window, the chat you had open and what you had typed as they were, and lending if it was lending. Pictures and pages you had opened in windows of their own on a Mac are opened again too, each in its place. Open Chimera yourself in that moment, and it shows the new one as soon as that's up. If the new Chimera doesn't start properly, that computer goes back to the one it had, and its row says so, also when it was switched off in the middle. After three times back, only that computer itself can try again.

A Chimera only takes updates signed with the update key it was built with, wherever they come from: a file that was changed on the way, or one from somebody else, is refused. **Settings → Advanced → Take updates from my network** switches updates off for one computer.

On a Mac, macOS asks once, when Chimera first needs to, whether it may read your Documents, Desktop or Downloads, or an external drive. Click **Allow**; updates keep your answer. Until somebody answers, whatever needs that folder waits: a chat whose files are there, or an engine whose model lies on the drive, whose line says so.

### By hand

Download the newer Chimera on that computer and open it: it takes the place of the older one, also while that's still running. That's how a computer that runs 1.2.0 or older gets its first 1.3, since it can't take updates over the network yet: its row says to update it by hand once. It's also the way when a release has no update file. Start with the host, because that's where work is matched to computers. If the older one is in the middle of something, the new one asks: it waits, or you pick **Switch Now** or **Keep the Old One**.

To go back to 1.2.0, quit Chimera first, then open the older one. Your chats and settings are all there. Going on in the newer one after that, you're asked again for what you had allowed a chat to do.

To check that it worked, look beside the logo at the top left. It shows the version, and resting the pointer on it (or the bottom of **Settings**) shows when that build was made, so two builds of one version can be told apart.

## For developers

`app/build.sh` writes `Chimera.app`, `Chimera-mac.zip`, `Chimera-windows.zip` and `Chimera-linux.tar.gz` to `dist/`. It needs Go 1.24 or newer and, for the Mac app's window, Apple's command line tools. The first time, it downloads Ollama (191 MB) and InferSSD (28 MB) to put into the Mac app; `OLLAMA=no` and `INFERSSD=no` leave them out.

**Updates of your own builds.** `chimera --update-key make <file>` makes a key, once. Keep that file safe and private: whoever has it can put programs on your computers. Then `UPDATE_KEY=<file> app/build.sh` puts its public half into the builds and also writes `dist/update/` and `Chimera-update.zip`, signed with it. The first build with a key goes on every computer by hand; after that they take each other's [updates](#updating). For Macs make a signature too, also once: `app/packaging/signature.sh make <file>`, and build with `SIGN_KEY=<file>` as well. macOS then takes every build for the same app and keeps what you allowed it; without it, it asks again after each update. Keep that file as safe as the key: whoever has it can make an app that macOS takes for Chimera.

To rebuild the icons from `chimera_icon.png`, run `python3 app/packaging/make_icons.py chimera_icon.png` (needs Pillow). The interface's pixel icons, lights and small animations (`app/web/icons.js`, part of `app/web/pixels.css` and `app/web/icons/px-*.png`) come from `app/packaging/make_pixels.py`, the motions of the computers' marks (`app/web/marks-frames.js`) from `node app/packaging/marks-make.js`.

| Folder | What's in it |
|---|---|
| [`app/`](../app/) | The app: one Go program with its interface embedded, and the small programs that draw its window on a Mac and on Linux (`app/window/`). Start with [app/README.md](../app/README.md). |
| [`heads/`](../heads/) | Reference Heads and the [guide to making your own](../heads/MAKE-A-HEAD.md). |
| [`hydra1/`](../hydra1/) | How long tasks and the small helper work. |
| [`helper-model/`](../helper-model/) | Training, evaluation and results for the small helper, Hydra 1.0. |
| [`worker-model/`](../worker-model/) | Early research toward a smaller model built for the workers' steps (Hydra Worker 1.0). Nothing is trained yet. |
| [`tests/`](../tests/) | End-to-end tests (Python) that start real Chimera copies against fake Ollama servers. The Go tests sit next to the code in `app/`. |
| [`styles/`](../styles/) | The style lab's rounds of page styles; `make_style_skills.py` turns round 3 into the eight style skills. |
| [`tools/`](../tools/) | Chimera for other tools: the visual memory's skill and hook for Claude Code ([tools/claude-code/chimera-vmc](../tools/claude-code/chimera-vmc/README.md)). |
| [`docs/`](./) | This guide, [what we've tried](what-we-tried.md), notes from real runs and design handoffs. |

Found a bug, or something in this guide is confusing? [Open an issue](https://github.com/wo1fs-1fx/chimera/issues).
