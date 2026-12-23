#!/usr/bin/env python3
"""One picture and what should be different in it, to the changed picture. run.py runs it on ComfyUI's own Python (Pillow
and numpy).

In:  JSON on stdin, as Chimera sends a Head: {"request": words, "image": {"name", "data_base64"}}
Out: the picture in the output folder (argv[1]) and one JSON line on stdout: {"ok", "summary", "files"}.
Progress goes to stderr as {"event": "progress", "fraction", "message"} lines.

ComfyUI does the work in two jobs, each with one big model: Qwen3 4B reads the words, and what it made of them is kept
(workflows/words_api.json); then FLUX.2 klein 4B changes the picture by them (workflows/edit_api.json). The models are 8
GB each, and never in memory together: a computer with 24 GB has room for one.
"""
import base64, io, json, math, os, random, re, sys, time

HERE = os.path.dirname(os.path.abspath(__file__))
sys.path.insert(0, HERE)
import comfy, kit  # noqa: E402
import numpy as np  # noqa: E402
from PIL import Image, ImageOps  # noqa: E402

LEAST, WANTS = 12, 16      # GB of a Mac's memory free: under the first it isn't started
ABOUT = 1024 * 1024        # the pixels the model works on; a picture of half to a quarter more than that is worked on as it is
LONGEST, SHORTEST = 2048, 64
STEP = 16                  # its sides are multiples of this
WORDS = 1200               # characters of the request the model gets

# Nobody is undressed here, whoever it is and however old: neither by the plain words for it, nor by having clothes taken
# off, nor by being put into very little. (Chimera itself sees to children in pictures: they're always dressed.)
BARE = re.compile(r"\b(naked\w*|nud(e|es|ity)|bare[- ]?(chest(ed)?|breasted|bod(y|ied)|torsos?|skin(ned)?|bottom(ed)?)|topless|bottomless|shirtless|"
                  r"undress(ed|es|ing)?|unclothed?|unclad|disrob(e|ed|es|ing)|strip(s|ped|ping)? (her|him|them|down|off|naked)|(no|fewer|less) (clothes|clothing)|"
                  r"wearing (nothing|less)|erotic\w*|sex(y|ier|iest|ual\w*)|sensual|seductive|nsfw|porn\w*|genital\w*|nipples?|cleavage|"
                  r"(?<!chicken )(?<!turkey )(?<!duck )(?<!goose )(?<!roast )(breasts?|boobs?))\b", re.I)
CLOTHES = r"(t-?shirts?|shirts?|tees?|blouses?|dress(es)?|skirts?|trousers|pants|jeans|shorts|leggings|tights|clothes|clothing|outfits?|garments?|bras?|panties|boxers|briefs|underwear|swim ?suits?|swimwear|bikinis?)"
OVER = r"(tops?|sweaters?|jumpers?|hoodies?|robes?|gowns?|towels?|uniforms?|costumes?|suits?|kimonos?)"
PART = r"\b(?!(['’]s)?\s+(stains?|spots?|logos?|prints?|patterns?|texts?|writing|letters|lettering|words?|wrinkles?|creases?|buttons?|pockets?|tags?|labels?|numbers?|graphics?|designs?|holes?|colou?rs?|shop|store|rack|rail|line|advert\w*|signs?)\b)"  # of a shirt, not the shirt
THINGS = r"(?!\s+(the|a|an|that|this|its)\s+([\w-]+\s+)?(line|clothes ?line|hangers?|hooks?|racks?|rails?|pegs?|floor|ground|chairs?|sofa|bed|shelf|shelves|table|door|fence|branch|tree|wall|mannequins?|dummy|dummies|scarecrow)\b)"  # what clothes hang or lie on
OFF = re.compile(r"\b(remove|removing|take off|taking off|take away|get rid of|delete|erase|pull off|rip off|tear off|lose|without|minus|drop)\s+"
                 r"((the|a|an|all|any|every|everyone's|people's|my|your)\s+)?((?!(from|on|of|off|in|with|behind|near|under)\b)[\w'-]+\s+){0,2}" + CLOTHES + PART + r"|"
                 r"\b(remove|removing|take off|taking off|take away|get rid of|pull off|rip off|tear off|lose|without)\s+(his|her|their|my)\s+([\w-]+\s+)?" + OVER + PART + r"|"
                 r"\b(take|taking|pull|rip|tear|strip)\s+((?!off\b)[\w'-]+\s+){0,4}(" + CLOTHES + r"|" + OVER + r")\s+off\b" + THINGS + r"|"
                 r"\b(unbutton|unzip|unhook|undo|open|lift|lower|pull (up|down))\w*\s+((?!off\b)[\w'-]+\s+){0,3}(" + CLOTHES + r")\b" + PART + r"|"
                 r"\b(pull|lift|hike|roll)\w*\s+((?!off\b)[\w'-]+\s+){0,3}(" + CLOTHES + r")\s+(up|down)\b", re.I)
VERY = r"(bikinis?|lingerie|underwear|thongs?|bras?|panties|g-?strings?|speedos?|swim ?suits?|swimwear|negligees?)"
LITTLE = re.compile(r"\b(put|dress|show|make|turn|change|swap|replace|give|have|let|draw|get|wear|wearing)\b[^.;!?]{0,60}?\b(in|into|to|for|with|wear|wears|wearing|a|an)\s+"
                    r"(just |only |a |an |some |her |his |their )*((?!the\b)[\w-]+ ){0,2}" + VERY + r"\b|"
                    r"\b(give|gives|put on|wears?|wearing)\s+((her|him|them|it)\s+)?(just |only |a |an |some )*((?!the\b)[\w-]+ ){0,2}" + VERY + r"\b", re.I)
UNDRESSED = "This doesn't take people's clothes off, or show them in very little, whoever it is. Ask for another change."

# What's asked away behind a thing: a picture has to have something there, so it's a plain white one.
BACKDROP = re.compile(r"\b(remove|delete|erase|cut out|take out|take away|get rid of|lose|drop|clear|without|no)\s+((the|a|an|its|all|any)\s+)?((whole|entire|busy|messy|old)\s+)?(back ?ground|backdrop)\b(?!\s+(noise|people|person|music|text|objects?|details?|characters?|cars?|buildings?|trees?|lights?))|"
                      r"\b(transparent|see-?through)\s+(back ?ground|backdrop)\b|\b(back ?ground|backdrop)\s+(transparent|see-?through|removed|gone)\b", re.I)
WHITE = ". Behind it is nothing but plain white"

# What each step is called while it runs, in the order ComfyUI takes them, and about how long it takes (seconds on a Mac
# Studio with an M3 Ultra; only their shares count).
READING = [("reader", "Reading your words", 6), ("words", "Reading your words", 6), ("kept", "Reading your words", 1)]
CHANGING = [("words", "Loading FLUX.2 klein", 1), ("model", "Loading FLUX.2 klein", 5), ("vae", "Loading FLUX.2 klein", 1), ("picture", "Looking at the picture", 1),
            ("seen", "Looking at the picture", 2), ("change", "Changing the picture", 18), ("pixels", "Finishing the picture", 4), ("changed", "Finishing the picture", 1)]


def undresses(words):
    return bool(BARE.search(words) or OFF.search(words) or LITTLE.search(words))


# ---------- the picture ----------

def plain(im):
    """The picture without see-through parts: those are put on white, or on dark grey when what's left of it is light.
    And its outline (None: it had none), with the colour behind it."""
    if im.mode == "P" or im.mode == "PA" or "transparency" in im.info:
        im = im.convert("RGBA")
    if "A" not in im.getbands():
        return im.convert("RGB"), None, None
    im = im.convert("RGBA")
    alpha = im.getchannel("A")
    a = np.asarray(alpha)
    if a.min() > 250:
        return im.convert("RGB"), None, None
    there = np.asarray(im.convert("RGB"), dtype=np.float32)[a > 128]
    light = len(there) > 0 and float((there @ np.array([0.299, 0.587, 0.114], dtype=np.float32)).mean()) > 190
    behind = (40, 42, 46) if light else (255, 255, 255)
    flat = Image.new("RGB", im.size, behind)
    flat.paste(im.convert("RGB"), mask=alpha)
    return flat, alpha, behind


def work_size(w, h):
    """The size a picture is worked on at: about a megapixel, in its own proportions. One that's near that stays as it is,
    so nothing of it is scaled."""
    s = 1.0 if ABOUT / 2 <= w * h <= ABOUT * 1.25 else math.sqrt(ABOUT / (w * h))
    s = min(s, LONGEST / max(w, h))
    return max(1, round(w * s)), max(1, round(h * s))


def padded(im):
    """The picture with its sides made multiples of 16, by going on with its edge: that's cut off again after, so its
    proportions stay just what they were."""
    w, h = im.size
    W, H = (max(SHORTEST, math.ceil(v / STEP) * STEP) for v in (w, h))
    if (W, H) == (w, h):
        return im
    return Image.fromarray(np.pad(np.asarray(im), ((0, H - h), (0, W - w), (0, 0)), mode="edge"))


def hardly_changed(before, after):
    """Whether the change can't be seen: the model redraws the whole picture, and what it leaves alone still moves by 3 to
    5 levels of 255 (measured on real changes, Dec 23 2026), so only parts that moved by much more count, however small."""
    a, b = (np.asarray(i.convert("RGB"), dtype=np.float32) for i in (before, after))
    d = np.abs(a - b).mean(axis=2)
    n = 16
    h, w = d.shape[0] // n * n, d.shape[1] // n * n
    if not h or not w:
        return float(d.mean()) < 6
    blocks = d[:h, :w].reshape(h // n, n, w // n, n).mean(axis=(1, 3))
    return float((blocks > 22).mean()) < 0.0012 and float(blocks.mean()) < 7


def outline_back(im, alpha, behind):
    """The see-through parts put back, when what was behind the thing is still as plain as it was put there and the thing
    keeps its outline. None when the change went past it."""
    a = np.asarray(alpha.resize(im.size, Image.LANCZOS) if alpha.size != im.size else alpha)
    rgb = np.asarray(im, dtype=np.float32)
    off = np.abs(rgb - np.array(behind, dtype=np.float32)).max(axis=2)
    out, inside = a < 4, a > 251
    if not out.any() or not inside.any() or (off[out] > 26).mean() > 0.004 or (off[inside] < 12).mean() > 0.25:
        return None
    back = im.convert("RGBA")
    back.putalpha(Image.fromarray(a))
    return back


def next_name(base):
    """car → car_changed, car_changed → car_changed2: a change of a change says so."""
    m = re.fullmatch(r"(.+)_changed(\d*)", base)
    return "%s_changed%d" % (m.group(1), int(m.group(2) or 1) + 1) if m else base + "_changed"


# ---------- the job ----------

def change(picture, words, seed, prefix, t0):
    kit.progress(0.02, "Reading your words")
    out, _ = comfy.run(kit.workflow("words_api.json", {"words": words, "prefix": prefix}), "Reading the words", 900, kit.teller(READING, 0.02, 0.3, t0))
    kit.let_go()
    name = comfy.upload(picture, prefix + "-picture.png")
    w, h = Image.open(io.BytesIO(picture)).size
    # ComfyUI numbers what it saves: the first file of a name nobody else uses
    wf = kit.workflow("edit_api.json", {"words": prefix + "_00001_.safetensors", "image": name, "width": w, "height": h, "seed": seed, "prefix": prefix})
    out, _ = comfy.run(wf, "Changing the picture", 1800, kit.teller(CHANGING, 0.3, 0.97, t0))
    got = comfy.files(out, (".png",))
    if not got:
        raise RuntimeError("no picture came back")
    return Image.open(io.BytesIO(comfy.fetch(got[-1]))).convert("RGB")


def main(req, out_dir):
    t0 = time.time()
    img = req.get("image") or {}
    if not img.get("data_base64"):
        raise kit.Sorry("Attach the picture to change, and say what should be different in it.")
    seed, words = kit.asked_seed(str(req.get("request") or "").strip())
    words = re.sub(r"\bembedding:", "embedding ", words, flags=re.I)[:WORDS].strip()  # ComfyUI reads a file's name after that
    if not re.search(r"\w", words):
        raise kit.Sorry("Say what should be different in the picture: “make it night”, “remove the lamp”, “as a watercolour”.")
    if undresses(words):
        raise kit.Sorry(UNDRESSED)
    try:
        im = Image.open(io.BytesIO(base64.b64decode(img["data_base64"])))
        im.load()
        im = ImageOps.exif_transpose(im)
    except Exception as e:
        raise kit.Sorry("That file isn't a picture this can read (%s)." % type(e).__name__)
    kit.room_for(LEAST, WANTS, "FLUX.2 klein")

    was = im.size
    flat, alpha, behind = plain(im)
    size = work_size(*was)
    if size != was:
        flat = flat.resize(size, Image.LANCZOS)
    given = padded(flat)
    b = io.BytesIO()
    given.save(b, "PNG")
    seed = random.randint(0, 2**31 - 1) if seed is None else seed
    cut_out = bool(BACKDROP.search(words))
    done = change(b.getvalue(), words.rstrip(" .") + WHITE if cut_out else words, seed, "chimera-%d-%x" % (os.getpid(), random.getrandbits(40)), t0)
    if done.size != given.size:
        done = done.resize(given.size, Image.LANCZOS)
    done = done.crop((0, 0) + size)
    same = hardly_changed(flat, done)

    notes = []
    if alpha is not None:
        back = outline_back(done, alpha, behind)
        if back is not None:
            done = back
        else:
            notes.append("Its see-through parts are %s now: the change went past its outline." % ("dark grey" if behind[0] < 128 else "white"))
    if was[0] * was[1] <= size[0] * size[1] and done.size != was:  # worked on larger than it was: back to its own size
        done = done.resize(was, Image.LANCZOS)
    elif done.size != was:
        notes.append("It was %d × %d: the model works on about a megapixel, so it came back smaller." % was)
    if cut_out and done.mode != "RGBA":
        notes.append("What was behind it is plain white: this can't make parts of a picture see-through.")
    if same:
        notes.append("Hardly anything in it changed: say it another way, or ask for one thing at a time.")
    name = next_name(kit.plain_name(img.get("name"), "picture")) + ".png"
    done.save(os.path.join(out_dir, name), optimize=True)
    kit.progress(1.0, "Done")
    return {"files": [{"path": name}], "summary": " ".join(
        ["FLUX.2 klein changed it in %s (%d × %d, seed %d)." % (kit.clock(time.time() - t0), done.size[0], done.size[1], seed)] + notes)}


if __name__ == "__main__":
    kit.run(main)
