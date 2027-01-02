<p align="center">
  <img src="chimera_icon.png" width="110" alt="Chimera: three metal triangles on dark grey">
</p>

<h1 align="center">Chimera 1.6.4</h1>

<p align="center">
  <b>Local AI, across all your computers.</b><br>
  A free app that runs AI models on the computers you own, and lets them work together.
</p>

<p align="center">
  <a href="https://github.com/wo1fs-1fx/chimera/releases/latest"><b>Download</b></a> ·
  <a href="docs/guide.md">Guide</a> ·
  <a href="CHANGELOG.md">What's new</a> ·
  <a href="#what-weve-tried">What we've tried</a> ·
  <a href="https://chimera.engineering/">Website</a>
</p>

## What it does

Chimera runs on Mac, Windows and Linux. One computer is enough: the models run there, with no account and no cloud. Add more, and they share their models and tools. Chimera calls that a **pool**.

- **Ask anything in Chat.** It can look things up on the web, read your documents and see your pictures. The best model that isn't busy answers, or the one you pick.
- **Make games, apps, websites and 3D scenes.** They start from tested templates and play right in the chat. When one breaks, Chimera tells the model which line did it.
- **Have characters and props made for a game.** Say what you need, and your computers draw it, model it in 3D and give characters their bones.
- **Let a model work on your computer.** It can read a folder you name, make a spreadsheet, sort your downloads or run a script. It asks before it touches anything outside its chat's own folder.
- **Run a model bigger than your memory.** One click gets one, and it's read from the SSD as it writes. Two Macs joined by a cable can also run one together.
- **Split big jobs.** A long task runs its steps on several computers at once and joins the results. Or a big model takes the lead, and your other computers do research, checks and pictures for it.
- **Have replies checked, even on one computer.** With **Romulus & Remus** on, one agent writes, a second tries it out, and the first puts right what broke.
- **Share tools.** An image maker, a tool that turns a picture into a 3D model, or Blender on one computer works for all of them. Chimera calls these **Heads**.
- **Use it from your phone,** over your own Wi-Fi.

Friends can join your pool too. [Credits](docs/guide.md#credits) keep that fair.

> [!IMPORTANT]
> **Only use it on networks and with people you trust.** Pools aren't encrypted, so the host can read every message, and Chimera joins an open pool it finds on your Wi-Fi by itself.

<p align="center">
  <img src="docs/screenshots/network.png" width="860" alt="Chimera's Network tab: three computers in one pool, each lending its own models">
</p>

## New in 1.6

- **One switch for all your computers.** With **Hydra** on, Chimera looks at each message and shares out what's better shared out ([more below](#hydra-all-your-computers-on-one-message)).
- **Long jobs go on by themselves.** A model that works on your computer no longer stops halfway and waits for "go on".
- **Facts for a page, looked up meanwhile.** While one computer builds a page about real things, the others look up its facts on the web, each with the page it stands on.
- **Your other computers, asked from a chat.** A model in Ollama can have pictures and 3D models made there, and ask several other models at once.
- **Several replies at once** from a computer that can hold them.
- **A model that builds in Blender,** on a Mac: in one of its own behind a fence, or in the one you have open.
- **Real stone, metal and wood** on 3D models, and `/parallax` for a painting in layers that a slow camera moves through.

## New in 1.4

- **Answers you can see.** How something works comes with a diagram, and a plan can be changed by dragging its steps.
- **A look for any game or picture.** `/fx` turns it into old film, a video tape, a Game Boy or moving letters. The **Effects** tab over a game does it without a model, with a slider for everything.
- **Pixel art.** `/pixel-art` has a model draw sprites, tiles and whole pictures that move.
- **3D scenes full of things.** All your computers make the models, floors and walls, and a model dresses the scene with them. The **C3D assets** tab makes each model in it larger or smaller.
- **Games that can be won.** Romulus & Remus find the condition that never comes true, and the line behind it.
- **Pages that get mended more often.** A model hears what broke, what hangs in the air and what isn't in the picture, and its small slips are put right for it.
- **Your own programs go first.** When your game or your render needs the graphics chip, a model that works there for another computer waits. On Windows it finishes its reply first.

<p align="center">
  <img src="docs/screenshots/fx.jpg" width="860" alt="A train on a viaduct at sunset, as it is and in fifteen of the looks of /fx, from film and noir to a Game Boy, printed dots and letters">
</p>

**Coming from 1.2.0?** Then 1.3 is new to you as well, and that was nearly a full rebuild: a window of its own with Ollama inside, updates over your network, big models with one click, models that use your computer and ask first, helpers that look and try things out, and every model timed where it runs. [Every change](CHANGELOG.md)

## Get started

Chimera is the only thing to download. [Ollama](https://ollama.com), which runs most of its models, is inside the Mac app (it needs macOS 14 or newer), and Chimera fetches it by itself on Windows and Linux. If you have Ollama already, Chimera uses yours, with the models you have.

**1. Download** the file for your computer from the [latest release](https://github.com/wo1fs-1fx/chimera/releases/latest).

| Your computer | File | Then |
|---|---|---|
| Mac with Apple silicon, macOS 13 or newer | `Chimera-mac.zip` | Unzip, move Chimera to Applications, open it |
| Windows, 64-bit | `Chimera-windows.zip` | Unzip and run `Chimera.exe` |
| Linux, 64-bit | `Chimera-linux.tar.gz` | `tar xzf Chimera-linux.tar.gz`, then `./chimera` |

**2. Get past the first-time warning.**
- **Mac:** click **Done**, then go to **System Settings → Privacy & Security → Open Anyway**. Click **Allow** when asked about devices on your local network.
- **Windows:** click **More info**, then **Run anyway**.

**3. Set it up.** Type your name and a name for the computer. **Skip for now** finds a pool on your Wi-Fi, or starts one. On a shared network that pool may be someone else's.

**4. Get a model.** Open **Models** and download one it recommends.

**5. Say hello.** Open **Chat** and send a message.

**6. Add more computers.** Repeat on each one. On the same Wi-Fi they find each other. Press **Connect** on **Network** to lend.

Chimera keeps running after you close its window, so it goes on lending. **Settings → Quit Chimera** stops it (on a Mac, **⌘Q** does too).

**Already have 1.2.0 or older?** Open the new one, and it takes the old one's place. Your chats and settings stay.

## Hydra: all your computers on one message

Split the task, not the model: every step runs whole on one computer that fits it, so ordinary Wi-Fi is plenty. Click **Hydra** below the message box and leave it on. A question, a letter or a website comes from one computer, as always. A set of texts, a pile of mails, a big table from the web or a pixel game with many worlds goes to all of them, and you can watch who does what.

<p align="center">
  <img src="docs/screenshots/hydra.png" width="760" alt="A message that three computers work on: the steps, what each computer is writing, and the first texts below">
</p>

## What we've tried

More than 4,000 test chats on five computers at home, and plenty that went wrong. This is what worked, what sort of worked and what didn't, so you can skip our dead ends. Every number was measured, most of them once. **[All of it, with every mistake and its fix](docs/what-we-tried.md)**

<details>
<summary><b>Orchestration: one model, or a team?</b></summary>

| What we tried | Works? | What happened |
|---|---|---|
| One strong model alone, looking at its own screenshots | **Yes** | It beat every team on the first night: 7.0 to 7.5 points of 10, against 3.0 to 6.0. |
| Other computers making pictures and 3D models meanwhile | **Yes** | Eight 3D models in 4½ minutes, while the lead goes on writing. |
| A pile of equal pieces, shared by five computers | **Yes** | Two to three times as fast: 96 customer mails in 3.3 minutes instead of 9.8, and just as good. |
| Two answers that have to agree, after a program's check | **Yes** | 95 of those 96 mails right, in 6.8 minutes. One answer each got 85 to 93. |
| Several tries of the same thing, then a pick | **Yes** | Sixteen small programs: 14 right, against 8.8 on average with one try. Tests that the other computers wrote did the picking. |
| A second reader for finished work | **Yes** | It found 16 slips on four websites and 16 faults in two games. All were real. |
| Helpers that can look and try things out | **Yes** | One found all 4 faults planted in a PDF in 8 seconds. Another played a game 20 times and found all 5. |
| One model in two roles, writing and testing | **Yes** | Four scripts went from 19 failed tests to 3. |
| A long task split over three computers | **Sort of** | The same mails took 16.6 minutes, against 11.1 on the quickest computer alone. The last step writes every answer out again. |
| A relay: one model designs, another builds | **Sort of** | As good as one model alone, in more than twice the time. |
| Critics that only get words | **No** | They judged a page's looks from its code. Every team with them lost to the model alone. |
| Helpers writing whole pages | **No** | 4.5 and 5.5 points, below the model alone each time. |
| Waiting for helpers | **No** | More than a third of the teams' time went on it. |

The pile, the two answers and the several tries ran from a script of ours. Since 1.4.8 a long task that's a pile is shared out like this by Chimera itself. The other two it can't do yet.

</details>

<details>
<summary><b>Models: which ones, and how fast</b></summary>

| Model | Works? | Tokens a second, and what it's good for |
|---|---|---|
| **Qwen 4 35B** | **Yes** | 68 to 91 on a 96 GB Mac, 82 to 87 on a 36 GB one, 22 to 34 on a gaming laptop. Our everyday model. |
| **Qwen 3.8 Flash Next**, 125B | **Yes** | 32 to 38 from a 96 GB Mac's SSD. It leads long jobs and reads chats of 500,000 tokens. |
| **Hy4.1 Flash**, 220B | **Yes** | 19 on the same Mac. It beat Flash Next in all six 3D scenes, in half the time. |
| **Gemma 4 26B** | **Yes** | 31 on a 2017 iMac Pro with an 8 GB card, the best pick there. |
| **Qwen 3.5 9B** | **Sort of** | 49 on the gaming laptop. 55 of 78 pages ran when it had a template. Without one it gets lost. |
| **DeepSeek V4.1 Flash** | **Sort of** | 3 to 8 from the SSD. Good answers, but the longest took ten hours. |
| **Kimi K3.1 Pro** | **No** | 1.3 from the SSD. |
| **Qwen 3.5 2B**, **Nanbeige 4.3 3B** | **No** | Too small: 13 and 11 of 20 questions right. |

With a little thinking, Qwen 4 35B got all 40 of our questions right at 4 bits, at 8 bits and at full precision. Only the speed changed.

</details>

<details>
<summary><b>Games, websites and 3D</b></summary>

| What we tried | Works? | What happened |
|---|---|---|
| Starting from a template that already works | **Yes** | 123 of 151 games and pages ran the first time, made in one night by two models. |
| Pictures painted for a website | **Yes** | 8.0 points of 10 on average with them, 5.3 without. |
| 3D models from words | **Yes** | Two to four minutes each, with their textures. |
| A game from one sentence | **Yes**, with help | Playable after 12 minutes, from a template and with eight new characters and props. |
| 3D scenes in three.js | **Yes** | A person gave 81 of them stars without knowing who had made what. Qwen 4 35B got the most, 3.8 to 4.1 of 5, ahead of two models several times its size. |
| A scene full of ready 3D models | **Yes**, so far | It takes many: 41 pieces stood there after three minutes. With only a few among shapes built in code, a scene looks worse than without. |
| Pixel art from a kit of shapes | **Yes** | A person called 20 of 66 sprites good, and none of 43 when small models set every point themselves. A small pixel game takes a MacBook 3 to 7 minutes. |
| A 3D game from one picture | **Sort of** | 3.75 to 6.25 points of 10. None gave an error, and each had faults only a player sees. |
| A room or a landscape from one photo | **Sort of** | It looks right from the photo's own side. The rest is a guess. |
| A whole book from one message | **Sort of** | It took ten messages and close to five hours. The first version had games in it that don't exist. |
| A platform game from one prompt, by eight small models | **No** | None of the eight could be played to the end. |
| A 3D library that no model has learned | **No** | Still black after 45 minutes. |

</details>

<details>
<summary><b>Checking the work, speed and memory</b></summary>

| What we tried | Works? | What happened |
|---|---|---|
| Quoting the line that broke | **Yes** | Two 3D pages were mended 4 times out of 4 with it, and 0 out of 4 without. |
| Checking one fact at a time, with its source beside it | **Yes** | It found 151 things its sources don't say, in a book that two helpers had passed. |
| Telling a model in words what changed | **Yes** | 81 of 81 right. From pictures, 48% at best. |
| Giving each step to whoever will finish it first | **Yes** | One long task went from 342 seconds to 178. |
| Two MacBooks joined by a cable | **Yes** | A 60 GB model that neither can hold alone writes about 29 tokens a second. |
| Four answers at once from one computer | **Yes** | The 96 mails in 5.5 minutes instead of 9.8. Since 1.5.5 Chimera can have it do that. |
| A window twice as long as the model was trained on | **Yes** | It found 108 of 110 things in 521,000 tokens of code. |
| Saying what isn't in the picture, and where to put it | **Yes** | The place is tried out first. Told it, models had everything in the picture after one try, in five scenes of five. Told only what's missing, they got nothing right in four tries. |
| Finding why a game doesn't do what it should | **Sort of** | Ten of twelve planted faults were found at least once, and 33 of 63 tries were right. |
| A model that looks at the finished picture | **Sort of** | It caught 15 of 27 broken scenes and flagged no good one. |
| Judging motion from still pictures | **No** | Two models named a fault in 15 of 16 answers, also where there was none. |
| One model split over Wi-Fi | **No** | 18 to 22% slower than one computer alone. |

</details>

<details>
<summary><b>The mistakes that cost us most</b></summary>

- **Critics that couldn't see.** They judged a page's looks from its code. Give them the page, the picture or the PDF itself.
- **Listed speeds.** A model listed 52 tokens a second and wrote 4.7, since its window was far too big for the memory. Time every model where it runs.
- **Helpers that never saw the text.** Their plan said "answer mails 1 to 8", and they had no mails. Send the whole text along.
- **An idle model left on the graphics card.** It kept a laptop out of a whole night's 3D work. Let idle models go when something else needs the card.
- **Checkers that stop at the date.** It was right, so they passed the rest, a mission that doesn't exist included. Have one fact checked at a time.
- **No room left to answer.** Eight reviews used it up thinking and came back empty, after 125 minutes. Give a model that thinks more room.
- **Two graphics programs at once.** They filled the memory, and the Mac restarted in the middle of the night. Run one at a time.

[All of them, with what fixed each](docs/what-we-tried.md#mistakes-and-what-fixed-them)

</details>

## More

- [Guide](docs/guide.md): everything Chimera does, internet setup, troubleshooting, safety and limits
- [What's new](CHANGELOG.md): changes in each version
- [What we've tried](docs/what-we-tried.md): every test, with what came of it
- [Make a Head](heads/MAKE-A-HEAD.md): turn a program on your computer into a shared tool, no code needed
- [How long tasks work](hydra1/README.md): the planner, the workers and the checks

Chimera is an early, fast-moving project, mostly tested on Apple-silicon Macs.

## Build from source

With Go 1.24 or newer:

```bash
cd app
./build.sh                    # builds Mac, Windows and Linux into ../dist
go test -timeout 120m ./...   # about an hour
```

It's one Go program using only the standard library, with a plain HTML, CSS and JavaScript interface, and a small window program around it on a Mac and on Linux. It's meant to be copied and changed: start with [app/README.md](app/README.md).
