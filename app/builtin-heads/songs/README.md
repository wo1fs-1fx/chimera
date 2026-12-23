# songs: words to a song, and new versions of it

A Chimera Head. Ask for a song or a piece of music ("a sad piano ballad about the sea, two minutes", "a lofi beat to
study to", "a birthday song for Alex, sung by a woman", "techno, 130 bpm, in A minor") and the reply holds it as an MP3
that plays in the chat, with its tempo and key, and the words it sings.

What it reads in your words:

- **How long**: ten seconds to five minutes; a minute and a half when you don't say, half a minute for a jingle.
- **Sung or not**: a song about something is sung, a beat or background music isn't; "instrumental" or "with a female
  voice" decide it.
- **Style, mood and instruments**, a tempo ("90 bpm", "slow"), a key ("in D minor"), a waltz or a jig, a language.
- **Your own words**, sung as they are: "with these words:" and the lines under it, or a verse pasted under your first
  line. `[Verse]` and `[Chorus]` over them help. Else a model in Ollama writes them, and the reply says which; with none
  there, the song is instrumental and says so.

After a song, say what should be different:

- Done to the sound itself, in a moment: "faster", "a bit slower", "at 120 bpm", "up two semitones", "make it a minute",
  "cut the first 10 seconds", "fade out at the end", "louder".
- Its tune played again: "as jazz", "add a saxophone", "sing about my cat instead", "with these words: …".
- A new take, with another tune: "another take", "make it longer", "without vocals". A finished song can't be stretched
  or have its voice taken out, and the reply says so.

## What it won't do

- **It never copies an artist, a real song's words or a real voice.** A request that names one gets the style in general
  words, and the name goes nowhere: not into the song's style, its words, its title or its notes.
- A song from elsewhere (another tool's, or a file) can be cut, made faster, slower, higher or lower, and its tune played
  in another style, **without a voice**: ACE-Step takes the sound of what it's shown, and the voice in it may be somebody's.
  For a new take it would have to know what it was made from.
- It can't redo one part, such as the chorus, and leave the rest as it is, or make a song loop without a gap.

## How it works

ACE-Step 1.5 makes it, through ComfyUI. Its language model composes the song from the style, the words, the tempo and
the key, and its other half plays it in 8 steps (`workflows/song_api.json`). To play a tune anew, the song goes back in
as what to play and how it sounds, half a minute at a time (`workflows/cover_api.json`).

`words.py` reads a request and `changes.py` what's asked after a song, both without a model. `writer.py` asks a model in
Ollama for the style in ACE-Step's words and for the lyrics: one that's in memory already, else the biggest that fits
beside the song, and it goes again right after. `sound.py` measures the song, brings it to the loudness music is played
at without clipping, and writes the MP3. The MP3 keeps what it was made from in its notes, so a change can start there.
A song that comes out silent is played once more from another seed. "with seed 1234" makes the same song again.

## Needs

Models → Browse → Picture and 3D tools → **Songs** installs all of it: a ComfyUI of Chimera's own (started for a song,
stopped after) and one model file, 10 GB (`ace_step_1.5_turbo_aio`, from Comfy-Org on Hugging Face). On a Mac it needs
macOS 15.1 or newer, and about 16 GB of memory free while it works: with less than 12 it says so and starts nothing.

ACE-Step 1.5 is under the MIT licence, and the Qwen3 models inside its file, which read the style and compose, are under
the Apache 2.0 one.

`comfy.py` is the same file as in trellis-3d, and `kit.py` as in picture-edit (a test checks both): change them together.
