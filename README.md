<p align="center">
  <img src="chimera_icon.png" width="110" alt="Chimera: three metal triangles on dark grey">
</p>

<h1 align="center">Chimera 1.3.0</h1>

<p align="center">
  <b>Split the task, not the model.</b><br>
  Share your computers' GPUs with friends and run AI jobs across all of them.
</p>

<p align="center">
  <a href="https://github.com/wo1fs-1fx/chimera/releases/latest"><b>Download</b></a> ·
  <a href="docs/guide.md">Guide</a> ·
  <a href="CHANGELOG.md">What's new</a> ·
  <a href="https://chimera.engineering/">Website</a>
</p>

## What it does

Chimera is a free app for Mac, Windows and Linux. It runs AI models on your own computer, and links computers into one shared **pool**, like a render farm for AI.

- **Lend** your computer when you like, and earn credits.
- **Ask** a question in Chat. The best model the pool has free answers it.
- **Split big jobs.** A long task runs its steps on several computers at once, then combines them.
- **Have replies checked, even on one computer.** With **Romulus & Remus** on, one agent writes the reply, a second tries it out and looks for faults in it, and the first puts them right.
- **Share tools.** An image maker, a tool that turns a picture into a 3D model, or Blender on one computer works for everyone. Chimera calls these **Heads**.
- **Make games, apps and websites** from tested starting points, and play them right in the chat.
- **Let a model work on your computer.** It can read a folder you name, make a spreadsheet, sort your downloads or run a script, and asks you before it touches anything outside its chat's own folder.
- **Run a model bigger than your memory.** One click gets one, and Chimera reads it from the SSD while it writes. Or run one across two Macs joined by a cable.

> [!IMPORTANT]
> **Only use it on networks and with people you trust.** Pools aren't encrypted, so the host can read every message, and Chimera joins an open pool it finds on your Wi-Fi by itself.

<p align="center">
  <img src="docs/screenshots/network.png" width="860" alt="Chimera's Network tab: three computers in one pool, each lending its own models">
</p>

## Get started

Chimera is the only thing to download. [Ollama](https://ollama.com), which runs most of its models, is inside the Mac app, and Chimera fetches it by itself on Windows and Linux. If you have Ollama already, Chimera uses yours, with the models you have.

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

**5. Say hello.** Open **Chat** and send a message. One computer is enough to try it.

**6. Add more computers.** Repeat on each one. On the same Wi-Fi they find each other. Press **Connect** on **Network** to lend.

Chimera keeps running after you close its window, so it goes on lending. **Settings → Quit Chimera** stops it (on a Mac, **⌘Q** does too).

Built a newer Chimera, or changed it? Put it on one computer, and **Network** offers it to your others: one click updates them ([how](docs/guide.md#updating)).

## Long tasks

In a chat's **Session** panel, under **Model**, turn on **Send my messages as long tasks** and describe a bigger job, such as *"Write a Python script that sorts my photos into folders by year."* You can watch which computer does each step.

<p align="center">
  <img src="docs/screenshots/long-task-done.png" width="760" alt="A finished long task: four steps on three computers, then the combined result">
</p>

## More

- [Guide](docs/guide.md): everything Chimera does, internet setup, troubleshooting, safety and limits
- [What's new](CHANGELOG.md): changes in each version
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
