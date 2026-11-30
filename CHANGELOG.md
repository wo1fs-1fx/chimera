# What's new

Newest first. Dates are given where the project's history records them. Every release has its downloads on the [Releases page](https://github.com/wo1fs-1fx/chimera/releases).

| Version | Released | What changed, in a line |
|---|---|---|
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


