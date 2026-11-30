"""The test prompts: one per kind of machine, with its real size and the parts that make it
recognisable. Every prompt gives the same building blocks (kit.py) and the same worked example
of a different machine, so results compare."""
import os

from spec import text as sheet

MACHINES = {
    "excavator": ("excavator",
                  "two crawler tracks, an engine deck and a heavy counterweight at the rear of a rotating upper house, a cab with windows on the left side, "
                  "a two-piece boom and stick reaching forward with hydraulic rams, and a bucket with teeth resting on the ground in front",
                  "about 9.5 m long including the arm, 2.8 m wide and 3 m tall at the cab"),
    "skid-steer": ("skid steer loader",
                   "four small wheels close together, a compact orange body, an open cab (open=True) in the middle, two lift arms that start behind the cab and run forward "
                   "along both sides to a wide bucket in front",
                   "about 3.5 m long with the bucket, 1.8 m wide and 2 m tall"),
    "backhoe": ("backhoe loader",
                "large rear wheels and clearly smaller front wheels, a tall cab with windows in the middle, a front loader bucket on two arms, a rear digging arm with "
                "boom, stick and a small bucket behind the machine, and two stabiliser legs at the rear",
                "about 7 m long, 2.3 m wide and 3.5 m tall"),
    "wheel-loader": ("wheel loader",
                     "four very large wheels, a front frame and a rear frame joined in the middle, a cab with windows high up, an engine hood and counterweight at the "
                     "rear, and two lift arms to a very wide bucket in front",
                     "about 8 m long, 2.8 m wide and 3.4 m tall"),
    "bulldozer": ("bulldozer",
                  "two crawler tracks, a long engine hood in front, a cab with windows behind it, a wide curved blade in front on push arms, and a ripper at the rear",
                  "about 5.5 m long, the blade 3.3 m wide, 3 m tall"),
    "telehandler": ("telehandler",
                    "four large wheels, a low chassis, a cab with windows on the left side, a long telescopic boom hinged at the rear that runs forward past the cab, and "
                    "forks at its end",
                    "about 6 m long, 2.4 m wide and 2.5 m tall"),
    "dump-truck": ("articulated dump truck",
                   "six wheels: a cab with windows at the front over two wheels, four wheels under the back, a pivot joint behind the cab, and a large open tipping body "
                   "behind it",
                   "about 10 m long, 3 m wide and 3.6 m tall"),
}

# The worked example (example.py): a machine that is none of the seven.
with open(os.path.join(os.path.dirname(os.path.abspath(__file__)), "example.py")) as f:
    EXAMPLE = f.read().strip()

HELPERS = """Building blocks (use these for the machine's parts):
  k.wheels(x, radius, width, spread)  # a left and a right wheel with their axle, standing on the ground; x = where along the machine; spread = distance between the two wheel centres
  k.tracks(length, height, width, spread, x=0)  # two crawler tracks standing on the ground, joined by a frame; their tops are at z = height
  k.block(x0, x1, z0, z1, width, color=k.ORANGE, y=0)  # a solid from x0 to x1 and from height z0 to z1: frames, hoods, engine decks, counterweights
  k.cab(x0, x1, z0, height, width, y=0, open=False)  # a cab with windows, its floor at z0 (open=True: posts and a roof only)
  k.arm(points=[(x, z), ...], y=0, width=0.22, height=0.3)  # a jointed boom through these side-view points, with pins; returns the last point
  k.arms(points=[(x, z), ...], spread, width=0.18, height=0.25)  # a matching left and right arm, joined by cross tubes; returns the last point
  k.hydraulic(start=(x, y, z), end=(x, y, z))  # a hydraulic ram from one part to another
  k.bucket(at=(x, z), width, depth=1.0, height=0.8, facing=1)  # 'at' is the pin it hangs on (its back); the floor is 0.75*height below the pin; facing=1 opens toward +X, -1 toward -X
  k.blade(x, width, height=1.2)  # a curved dozer blade standing on the ground, its back at x, pushing toward +X
  k.forks(at=(x, z), width=1.2, length=1.2)  # a fork carriage at x, from height z up 0.95 m, with two tines going forward
  k.dump_body(x0, x1, z0, width, height=1.6)  # an open tipping body, floor at z0, from x0 (rear) to x1 (front)
  k.stabilisers(x, width, z0)  # two outrigger legs with pads, from height z0 out to the ground
  k.ripper(x, z0)  # a ripper behind the machine: x = the rear face it bolts to, z0 = mounting height
Plain shapes for details: k.box(size, at, color, tilt), k.beam(start, end, width, height, color), k.cylinder(start, end, radius, color), k.shape(points=[(x, z), ...], y, width, color)."""


def article(name):
    return "an" if name[0] in "aeiou" else "a"


def prompt(kind):
    name, parts, size = MACHINES[kind]
    return f"""Write one Python function for Blender that builds {article(name)} {name}, painted orange like real construction equipment. This runs inside Blender, not in a web page.

Answer with one Python code block containing only:

def build(k):
    ...

Rules:
- Units are metres. The machine stands on the ground (z = 0), centred on x = 0, y = 0, and faces +X: the front (where the bucket, blade or forks are) points to +X. +Y is the machine's left. Z is up.
- Use only these helpers. Don't import bpy, and don't make cameras, lights or ground.

{HELPERS}
Colours: k.ORANGE (paint), k.DARK (frame and undercarriage), k.BLACK (rubber), k.STEEL (rods, teeth), k.GLASS (windows).

- It must have: {parts}.
- Real proportions: {size}.
- Follow this spec sheet (metres, in your coordinates; add the frame, rams and details around it):
{sheet(kind)}
- Nothing may float: every part must touch or overlap another. Build in this order: wheels or tracks; a frame on them (overlapping the axles); the hood, deck and cab standing on the frame (their z0 = the frame's top); arms that start inside the frame or body; the tool at the arm's last point (k.arm returns it).

Here is a worked example for a different machine, a small forestry forwarder. Place your parts the same way:

```python
{EXAMPLE}
```

Think briefly about the layout first, without writing the code while you think. Your whole reply is one ```python block with def build(k): in it: never HTML, never a web page."""


# What the photo should show, said positively: the image model follows the words over a rough
# render, so they name the machine's wheels and parts (it ignores "no tracks").
PHOTO = {
    "excavator": "crawler excavator on two tracks with a long boom, stick and bucket",
    "skid-steer": "skid steer loader rolling on four small rubber tyres, with lift arms and a broad front bucket",
    "backhoe": "backhoe loader on rubber tyres, big rear wheels and smaller front wheels, a front loader bucket and a rear digging arm",
    "wheel-loader": "wheel loader on four very large rubber tyres with a broad front bucket",
    "bulldozer": "bulldozer on tracks with a broad front blade and a rear ripper",
    "telehandler": "telehandler on four large rubber tyres with a long telescopic boom carrying pallet forks",
    "dump-truck": "articulated dump truck on six large tyres with an open tipping bed",
}


# How each machine is seen in the render its photo is made from (on the job site). The default is
# front left; the backhoe is seen side on (az 100), or its rear digging arm hides behind its cab,
# and the telehandler from front right (az -55), or its cab hides the boom beside it.
VIEWS = {"backhoe": {"az": 100}, "telehandler": {"az": -55}}


def photo_words(kind, keep="keep it loose"):
    return f"turn this into a photograph of an orange {PHOTO[kind]}, on a gravel construction site, overcast daylight, {keep}"
