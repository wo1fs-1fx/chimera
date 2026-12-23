"""A song's sound: read, measured, brought to a usual loudness, cut, played faster or in another key, and written as an MP3
that knows what it was made from. PyAV (FFmpeg inside it) and numpy, which ComfyUI's own Python has.

A sound here is a float32 array of 2 rows (left, right) at 48,000 samples a second, ACE-Step's own rate.
"""
import io, json, math
from fractions import Fraction

import av
import numpy as np

RATE = 48000
LOUD, PEAK = -14.0, 10 ** (-1 / 20)  # LUFS, what music services play songs at; and nothing over -1 dBFS
SILENT = -52.0                       # LUFS: under it there's nothing to hear
MADE = "Made with ACE-Step 1.5 in Chimera"


# ---------- in and out ----------

def read(data):
    """A sound file's sound and the notes in it."""
    with av.open(io.BytesIO(data)) as box:
        if not box.streams.audio:
            raise ValueError("there's no sound in it")
        notes = {k.lower(): v for k, v in list(box.metadata.items()) + list(box.streams.audio[0].metadata.items())}
        to, out = av.AudioResampler(format="fltp", layout="stereo", rate=RATE), []
        for frame in box.decode(audio=0):
            out += [f.to_ndarray() for f in to.resample(frame)]
        out += [f.to_ndarray() for f in to.resample(None)]
    out = [o for o in out if o.size]
    if not out:
        raise ValueError("there's no sound in it")
    return np.nan_to_num(np.concatenate(out, axis=1).astype(np.float32)), notes


def _frame(x):
    f = av.AudioFrame.from_ndarray(np.ascontiguousarray(x, dtype=np.float32), format="fltp", layout="stereo")
    f.sample_rate, f.pts, f.time_base = RATE, 0, Fraction(1, RATE)
    return f


def mp3(x, title, recipe):
    """The sound as an MP3 of the best variable quality, with its title and what it was made from in its notes. An MP3 comes
    out a little different, and its sharpest moments can go past what fits: then it's written again, that much quieter."""
    for _ in range(3):
        out = _mp3(x, title, recipe)
        top = float(np.abs(read(out)[0]).max())
        if top <= 1.0:
            break
        x = x * np.float32(0.985 / top)
    return out


def _mp3(x, title, recipe):
    b = io.BytesIO()
    with av.open(b, "w", format="mp3", options={"id3v2_version": "4"}) as box:
        box.metadata["title"] = title
        box.metadata["comment"] = MADE
        box.metadata["chimera_song"] = json.dumps(recipe, ensure_ascii=False)
        out = box.add_stream("libmp3lame", rate=RATE, layout="stereo")
        out.codec_context.qscale = 1  # V0, as ComfyUI itself asks for it
        box.mux(out.encode(_frame(x)))
        box.mux(out.encode(None))
    return b.getvalue()


def recipe_of(notes):
    """What a song of this Head's was made from (None: it's from something else, or can't be read)."""
    try:
        r = json.loads(notes.get("chimera_song") or "")
        if isinstance(r, dict) and isinstance(r.get("tags"), str) and isinstance(r.get("lyrics"), str) and isinstance(r.get("bpm"), int):
            return r
    except ValueError:
        pass
    return None


def wav(x):
    """The sound as a 16-bit WAV, for ComfyUI to read."""
    pcm = (np.clip(x, -1, 1) * 32767).astype("<i2").T.tobytes()
    head = b"RIFF" + (36 + len(pcm)).to_bytes(4, "little") + b"WAVEfmt " + (16).to_bytes(4, "little") + (1).to_bytes(2, "little") + (2).to_bytes(2, "little")
    return head + RATE.to_bytes(4, "little") + (RATE * 4).to_bytes(4, "little") + (4).to_bytes(2, "little") + (16).to_bytes(2, "little") + b"data" + len(pcm).to_bytes(4, "little") + pcm


def seconds(x):
    return x.shape[1] / RATE


# ---------- how loud it is ----------

def _heard(x):
    """The sound as an ear weighs it (the K-weighting of ITU-R BS.1770), by its two filters' response."""
    n, more = x.shape[1], RATE // 2  # (half a second of nothing after it, for what the filters still ring with)
    f = np.fft.rfftfreq(n + more, 1 / RATE)
    z = np.exp(-2j * np.pi * f / 48000)

    def h(b, a):
        return (b[0] + b[1] * z + b[2] * z * z) / (1 + a[0] * z + a[1] * z * z)
    w = h((1.53512485958697, -2.69169618940638, 1.19839281085285), (-1.69065929318241, 0.73248077421585)) * h((1.0, -2.0, 1.0), (-1.99004745483398, 0.99007225036621))
    return np.fft.irfft(np.fft.rfft(x, n + more, axis=1) * w, n + more, axis=1)[:, :n]


def loudness(x):
    """Its loudness from start to end in LUFS (BS.1770: blocks of 0.4 s, one each 0.1 s, the quiet ones left out). It's
    worked out 20 seconds at a time, each with the second before it: five minutes at once would take 2 GB."""
    hop, piece = RATE // 10, 20 * RATE
    if x.shape[1] < 4 * hop:
        x = np.pad(x, ((0, 0), (0, 4 * hop - x.shape[1])))
    end, e = x.shape[1] // hop * hop, []
    for a in range(0, end, piece):
        before = min(a, RATE)
        h = _heard(x[:, a - before:min(a + piece, end)])[:, before:]
        e.append((h * h).reshape(2, -1, hop).sum(axis=(0, 2)))
    e = np.concatenate(e)
    p = (e[:-3] + e[1:-2] + e[2:-1] + e[3:]) / (4 * hop)
    keep = p[p > 10 ** ((-70 + 0.691) / 10)]
    if not len(keep):
        return -99.0
    keep = keep[keep > keep.mean() / 10]
    return float(-0.691 + 10 * math.log10(keep.mean()))


def held(x, top=PEAK):
    """The sound with nothing over top: its loud moments are turned down smoothly, a few thousandths of a second round them."""
    if np.abs(x).max() <= top:
        return x
    n, reach = 48, 6  # blocks of 1 ms, and how many beside one it looks at
    size = math.ceil(x.shape[1] / n)
    p = np.abs(np.pad(x, ((0, 0), (0, size * n - x.shape[1])))).max(axis=0).reshape(size, n).max(axis=1)
    g = np.minimum(1, top / np.maximum(p, 1e-9))
    wide = np.pad(g, reach, mode="edge")
    low = np.lib.stride_tricks.sliding_window_view(wide, 2 * reach + 1).min(axis=1)
    bell = np.hanning(2 * reach + 3)[1:-1]
    smooth = np.convolve(np.pad(low, reach, mode="edge"), bell / bell.sum(), mode="valid")
    g, at, out = np.minimum(smooth, 1), np.arange(size) * n + n / 2, np.empty_like(x)
    for a in range(0, x.shape[1], 20 * RATE):  # a piece at a time, as loudness does it
        b = min(a + 20 * RATE, x.shape[1])
        out[:, a:b] = np.clip(x[:, a:b] * np.interp(np.arange(a, b), at, g).astype(np.float32), -top, top)
    return out


def level(x, to=LOUD):
    """The song at a usual loudness, never clipped: raised by 20 dB at most, and no further than its loudest moments can be
    held back by 6."""
    now = loudness(x)
    if now <= -90:
        return x
    gain = min(to - now, 20.0, 20 * math.log10(PEAK / max(1e-9, float(np.abs(x).max()))) + 6)
    return held(x * np.float32(10 ** (gain / 20)))


# ---------- changes to the sound as it is ----------

def _through(x, *filters):
    """The sound through FFmpeg's filters: (name, options)."""
    g = av.filter.Graph()
    first = last = g.add_abuffer(format="fltp", sample_rate=RATE, layout="stereo", time_base=Fraction(1, RATE))
    for name, options in filters + (("aformat", "sample_fmts=fltp:sample_rates=%d:channel_layouts=stereo" % RATE),):
        f = g.add(name, options)
        last.link_to(f)
        last = f
    sink = g.add("abuffersink")
    last.link_to(sink)
    g.configure()
    first.push(_frame(x))
    first.push(None)
    out = []
    while True:
        try:
            out.append(sink.pull().to_ndarray())
        except (av.error.BlockingIOError, av.error.EOFError):
            break
    return np.concatenate(out, axis=1).astype(np.float32)


def _tempo(f):
    """atempo takes 0.5 to 2 at once."""
    out = []
    while f > 2.0 or f < 0.5:
        out.append(("atempo", "2.0" if f > 2 else "0.5"))
        f /= 2.0 if f > 2 else 0.5
    return tuple(out) + (("atempo", "%.6f" % f),)


def played(x, speed=1.0, semitones=0):
    """The sound faster or slower, or in another key at the same speed."""
    steps = ()
    if semitones:
        up = 2 ** (semitones / 12)
        steps += (("asetrate", "%d" % round(RATE * up)), ("aresample", "%d" % RATE))
        speed /= up
    if abs(speed - 1) > 1e-4:
        steps += _tempo(speed)
    return _through(x, *steps) if steps else x


def faded(x, start=0.0, end=0.0):
    x = x.copy()
    for n, at in ((int(start * RATE), "start"), (int(end * RATE), "end")):
        n = min(n, x.shape[1])
        if n > 1:
            ramp = np.sin(np.linspace(0, math.pi / 2, n, dtype=np.float32)) ** 2
            if at == "start":
                x[:, :n] *= ramp
            else:
                x[:, -n:] *= ramp[::-1]
    return x


def cut(x, start, end):
    """A stretch of the song, faded where it was cut."""
    a, b = max(0, int(start * RATE)), min(x.shape[1], int(end * RATE))
    out = x[:, a:b]
    return faded(out, 0.05 if a else 0, min(4.0, seconds(out) / 6) if b < x.shape[1] else 0)


def stops_short(x):
    """Whether it ends in the middle of things: ACE-Step plays to the last moment it was given."""
    n = int(0.4 * RATE)
    if x.shape[1] < 4 * n:
        return False
    return float(np.sqrt((x[:, -n:] ** 2).mean())) > 0.12 * float(np.sqrt((x ** 2).mean()) + 1e-9)


def finished(x):
    """A new song ready to be heard: what's silent at its start cut to a breath, an end that doesn't stop dead, and its
    loudness."""
    loud = np.abs(x).max(axis=0) > 0.004
    first = int(np.argmax(loud)) if loud.any() else 0
    if first > 0.6 * RATE:
        x = x[:, first - int(0.15 * RATE):]
    if stops_short(x):
        x = faded(x, end=min(2.5, seconds(x) / 8))
    return level(x)


# ---------- what's in it ----------

def _spectrum(x, size=2048, hop=512):
    mono = x.mean(axis=0)
    if len(mono) < size:
        mono = np.pad(mono, (0, size - len(mono)))
    frames = np.lib.stride_tricks.sliding_window_view(mono, size)[::hop]
    out = np.empty((len(frames), size // 2 + 1), dtype=np.float32)
    window = np.hanning(size).astype(np.float32)
    for i in range(0, len(frames), 1024):
        out[i:i + 1024] = np.abs(np.fft.rfft(frames[i:i + 1024] * window, axis=1))
    return out


def tempo_of(x):
    """The beats per minute heard in it: how often its attacks come back. A guess: half or twice the tempo sounds alike."""
    s = np.log1p(30 * _spectrum(x[:, :RATE * 120]))
    rise = np.maximum(0, s[1:] - s[:-1]).sum(axis=1)
    rise = rise - np.convolve(rise, np.ones(43) / 43, mode="same")
    n = 1 << (2 * len(rise) - 1).bit_length()
    f = np.fft.rfft(rise, n)
    auto = np.fft.irfft(f * np.conj(f), n)[:len(rise)]
    fps = RATE / 512
    best, said = 0.0, 0
    for bpm in np.arange(55, 201, 0.5):
        lag = 60 * fps / bpm
        score = 0.0
        for k in (1, 2, 4):
            at = lag * k
            if at + 1 < len(auto):
                i = int(at)
                score += (auto[i] * (i + 1 - at) + auto[i + 1] * (at - i)) / k ** 0.5
        score *= math.exp(-0.5 * (math.log2(bpm / 115) / 0.9) ** 2)
        if score > best:
            best, said = score, bpm
    return int(round(said))


_MAJOR = np.array([6.35, 2.23, 3.48, 2.33, 4.38, 4.09, 2.52, 5.19, 2.39, 3.66, 2.29, 2.88])
_MINOR = np.array([6.33, 2.68, 3.52, 5.38, 2.60, 3.53, 2.54, 4.75, 3.98, 2.69, 3.34, 3.17])


def key_of(x):
    """The key it sounds in (Krumhansl's profiles against how strong each of the twelve notes is)."""
    s = _spectrum(x[:, :RATE * 120], 8192, 4096) ** 2
    f = np.fft.rfftfreq(8192, 1 / RATE)
    on = (f > 80) & (f < 2500)
    note = (np.round(12 * np.log2(f[on] / 440)).astype(int) + 9) % 12
    s = s[:, on]
    s /= s.sum(axis=1, keepdims=True) + 1e-9
    strong = np.bincount(note, weights=s.sum(axis=0), minlength=12)
    best, said = -2.0, "C major"
    for profile, quality in ((_MAJOR, "major"), (_MINOR, "minor")):
        for i, name in enumerate(["C", "C#", "D", "Eb", "E", "F", "F#", "G", "Ab", "A", "Bb", "B"]):
            r = float(np.corrcoef(np.roll(profile, i), strong)[0, 1])
            if r > best:
                best, said = r, name + " " + quality
    return said
