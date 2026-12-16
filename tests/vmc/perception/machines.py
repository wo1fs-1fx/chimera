"""The three machines of the perception study and the changes made to them.

Each machine is a build(k) for tests/blender-machines/kit.py, plus the name of each part in the order
its k.<call>s run (kit.py keeps one record per outer call; vmc_scene.py joins each record's objects into
one object with that name). The forwarder is the kit's own worked example, unchanged; the excavator and
the wheel loader follow their spec sheets (spec.py).

A change is one edit to one part, the pair's ground truth:
  moved     vec [dx, dy, dz] in metres (+X is the machine's front, +Y its left, +Z up)
  turned    axis "X", "Y" or "Z" (world axes through the part's centre) and deg
  resized   factor (uniform, about the part's centre)
  removed   the part isn't rendered
  mirrored  the part flipped front to back about its own centre (scale -1 along X)
  repainted the part's colour changes, shown only in the parts pass (the clay pass is one grey)
Each change has the view it is asked in ("threequarter" or "side"). "none" states are the base
rendered a second time.
"""
import os

KIT_DIR = os.path.normpath(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", "blender-machines"))

with open(os.path.join(KIT_DIR, "example.py")) as f:
    FORWARDER = f.read()

FORWARDER_NAMES = [
    "Front_Wheels", "Rear_Wheels", "Frame", "Engine_Hood", "Cab", "Log_Bunk",
    # the four stakes, in the example's loop order: x = -2.75 then -0.7, y = -1.02 (right) then 1.02 (left)
    "Stake_Rear_Right", "Stake_Rear_Left", "Stake_Front_Right", "Stake_Front_Left",
    "Crane_Column", "Crane_Arm", "Crane_Ram", "Grapple",
]

EXCAVATOR = '''def build(k):
    # A crawler excavator to the spec sheet: about 9.5 m long with the arm, 2.8 m wide, 3 m tall at the cab.
    k.tracks(length=4.2, height=0.9, width=0.55, spread=2.25, x=0.0)
    k.cylinder((0, 0, 0.85), (0, 0, 1.05), 1.05, k.DARK)
    k.block(x0=-2.6, x1=1.4, z0=1.05, z1=1.35, width=2.5)
    k.block(x0=-2.3, x1=-0.2, z0=1.35, z1=2.3, width=2.4)
    k.block(x0=-2.9, x1=-2.3, z0=1.1, z1=2.3, width=2.5, color=k.DARK)
    k.cab(x0=-0.1, x1=1.45, z0=1.35, height=1.65, width=1.0, y=0.85)
    k.arm(points=[(0.9, 1.6), (2.9, 4.0), (5.2, 2.6)], width=0.34, height=0.42)
    k.arm(points=[(5.2, 2.6), (5.6, 0.86)], width=0.28, height=0.34)
    k.hydraulic(start=(1.3, 0.32, 1.5), end=(2.4, 0.32, 3.3))
    k.hydraulic(start=(2.5, 0, 4.25), end=(5.0, 0, 3.05))
    k.bucket(at=(5.6, 0.86), width=1.2, depth=1.1, height=1.1, facing=-1)
    k.hydraulic(start=(5.05, 0, 2.3), end=(5.45, 0, 1.25), radius=0.05)
    k.cylinder((-1.2, -0.7, 2.3), (-1.2, -0.7, 2.85), 0.08, k.DARK)
    k.box(size=(0.16, 0.16, 0.14), at=(0.6, 0.85, 3.07))
'''
EXCAVATOR_NAMES = [
    "Tracks", "Swing_Ring", "Deck", "Engine_House", "Counterweight", "Cab", "Boom", "Stick",
    "Boom_Ram", "Stick_Ram", "Bucket", "Bucket_Ram", "Exhaust", "Beacon",
]

WHEEL_LOADER = '''def build(k):
    # A wheel loader to the spec sheet: about 8 m long, 2.8 m wide, 3.4 m tall.
    k.wheels(x=1.5, radius=0.85, width=0.65, spread=2.1)
    k.wheels(x=-1.6, radius=0.85, width=0.65, spread=2.1)
    k.block(x0=0.4, x1=2.2, z0=0.7, z1=1.3, width=1.1, color=k.DARK)
    k.block(x0=-2.9, x1=0.0, z0=0.7, z1=1.3, width=1.2, color=k.DARK)
    k.cylinder((0.2, 0, 0.75), (0.2, 0, 1.25), 0.18, k.DARK)
    k.block(x0=0.4, x1=1.0, z0=1.3, z1=2.15, width=1.0)
    k.block(x0=-2.9, x1=-1.15, z0=1.3, z1=2.15, width=1.6)
    k.block(x0=-3.2, x1=-2.8, z0=0.75, z1=1.9, width=2.0)
    k.cab(x0=-1.15, x1=0.15, z0=1.35, height=1.95, width=1.5)
    k.arms(points=[(0.8, 2.0), (1.35, 2.05), (3.35, 1.0)], spread=1.3, width=0.2, height=0.3)
    k.bucket(at=(3.35, 1.0), width=2.8, depth=1.25, height=1.2, facing=1)
    k.hydraulic(start=(1.0, 0.45, 1.0), end=(2.3, 0.45, 1.65))
    k.hydraulic(start=(1.0, 0, 2.1), end=(3.0, 0, 1.9))
    k.cylinder((-2.3, -0.45, 2.15), (-2.3, -0.45, 2.75), 0.08, k.DARK)
    k.box(size=(0.16, 0.16, 0.14), at=(-0.5, 0, 3.37))
'''
WHEEL_LOADER_NAMES = [
    "Front_Wheels", "Rear_Wheels", "Front_Frame", "Rear_Frame", "Joint", "Loader_Tower", "Engine_Hood",
    "Counterweight", "Cab", "Lift_Arms", "Bucket", "Lift_Ram", "Tilt_Ram", "Exhaust", "Beacon",
]

T, S = "threequarter", "side"

# id, part, kind, view, parameters. Sizes noted as big / small for the report's split.
CHANGES = {
    "forwarder": [
        ("c01", "Grapple", "turned", S, {"axis": "Y", "deg": 90}),
        ("c02", "Log_Bunk", "moved", T, {"vec": [-0.5, 0, 0]}),
        ("c03", "Cab", "resized", S, {"factor": 1.25}),
        ("c04", "Stake_Front_Left", "removed", T, {}),
        ("c05", "Engine_Hood", "moved", S, {"vec": [0, 0, 0.22]}),
        ("c06", "Crane_Ram", "removed", S, {}),
        ("c07", "Crane_Arm", "mirrored", S, {}),
        ("c08", "Front_Wheels", "resized", T, {"factor": 0.8}),
        ("c09", "Log_Bunk", "turned", T, {"axis": "Z", "deg": 45}),
        ("c10", "Grapple", "repainted", T, {}),
        ("c11", "Cab", "repainted", S, {}),
        ("c12", "Rear_Wheels", "moved", S, {"vec": [0.3, 0, 0]}),
        ("c13", "Stake_Rear_Left", "resized", T, {"factor": 1.35}),
        ("c14", "Cab", "mirrored", T, {}),
        ("n01", None, "none", S, {}),
        ("n02", None, "none", T, {}),
        ("n03", None, "none", S, {}),
    ],
    "excavator": [
        ("c01", "Bucket", "turned", S, {"axis": "Y", "deg": 90}),
        ("c02", "Boom", "moved", T, {"vec": [0, 0, 0.6]}),
        ("c03", "Counterweight", "resized", S, {"factor": 1.3}),
        ("c04", "Stick_Ram", "removed", T, {}),
        ("c05", "Cab", "moved", S, {"vec": [-0.3, 0, 0]}),
        ("c06", "Exhaust", "removed", S, {}),
        ("c07", "Bucket", "mirrored", S, {}),
        ("c08", "Engine_House", "resized", T, {"factor": 0.8}),
        ("c09", "Beacon", "removed", T, {}),
        ("c10", "Stick", "turned", S, {"axis": "Y", "deg": 45}),
        ("c11", "Swing_Ring", "resized", T, {"factor": 1.3}),
        ("c12", "Tracks", "moved", S, {"vec": [0.45, 0, 0]}),
        ("c13", "Counterweight", "repainted", T, {}),
        ("c14", "Bucket", "repainted", S, {}),
        ("c15", "Boom", "mirrored", T, {}),
        ("n01", None, "none", T, {}),
        ("n02", None, "none", S, {}),
        ("n03", None, "none", T, {}),
    ],
    "wheel-loader": [
        ("c01", "Bucket", "turned", S, {"axis": "Y", "deg": 45}),
        ("c02", "Cab", "moved", T, {"vec": [0.35, 0, 0]}),
        ("c03", "Engine_Hood", "resized", S, {"factor": 1.25}),
        ("c04", "Counterweight", "removed", T, {}),
        ("c05", "Rear_Wheels", "moved", S, {"vec": [-0.4, 0, 0]}),
        ("c06", "Tilt_Ram", "removed", S, {}),
        ("c07", "Lift_Arms", "mirrored", S, {}),
        ("c08", "Bucket", "resized", T, {"factor": 0.7}),
        ("c09", "Exhaust", "moved", S, {"vec": [0, 0, 0.15]}),
        ("c10", "Beacon", "resized", S, {"factor": 1.4}),
        ("c11", "Loader_Tower", "turned", T, {"axis": "Z", "deg": 90}),
        ("c12", "Joint", "removed", S, {}),
        ("c13", "Engine_Hood", "repainted", T, {}),
        ("c14", "Lift_Arms", "repainted", S, {}),
        ("c15", "Lift_Ram", "turned", T, {"axis": "Y", "deg": 90}),
        ("n01", None, "none", S, {}),
        ("n02", None, "none", T, {}),
        ("n03", None, "none", S, {}),
    ],
}

# Filmstrip changes: from one round on, a part is removed or turned (rendered as states of their own).
STRIP_CHANGES = {
    "excavator": [
        ("s01", "Bucket", "removed", T, {}),
        ("s02", "Counterweight", "removed", S, {}),
    ],
    "wheel-loader": [
        ("s01", "Bucket", "turned", S, {"axis": "Y", "deg": 90}),
        ("s02", "Cab", "removed", T, {}),
    ],
    "forwarder": [
        ("s01", "Crane_Arm", "turned", T, {"axis": "Y", "deg": 45}),
    ],
}

MACHINES = {
    "forwarder": dict(title="forestry forwarder", build=FORWARDER, names=FORWARDER_NAMES),
    "excavator": dict(title="crawler excavator", build=EXCAVATOR, names=EXCAVATOR_NAMES),
    "wheel-loader": dict(title="wheel loader", build=WHEEL_LOADER, names=WHEEL_LOADER_NAMES),
}

AXIS_WORDS = {"X": "the front-to-back axis (X)", "Y": "the side-to-side axis (Y)", "Z": "the vertical axis (Z)"}


def measured_line(part, kind, p):
    """The line Chimera's measurement would give, in the brief's words."""
    if kind == "none":
        return "No part changed."
    if kind == "moved":
        dx, dy, dz = p["vec"]
        bits = []
        for v, pos, neg in ((dx, "forward", "back"), (dy, "to the left", "to the right"), (dz, "up", "down")):
            if abs(v) > 1e-9:
                bits.append("%.2f m %s" % (abs(v), pos if v > 0 else neg))
        return "%s moved %s." % (part, " and ".join(bits))
    if kind == "turned":
        return "%s turned %d degrees about %s." % (part, p["deg"], AXIS_WORDS[p["axis"]])
    if kind == "resized":
        f = p["factor"]
        return "%s resized: %d%% %s." % (part, round(abs(f - 1) * 100), "bigger" if f > 1 else "smaller")
    if kind == "removed":
        return "%s removed." % part
    if kind == "mirrored":
        return "%s mirrored front to back." % part
    if kind == "repainted":
        return "%s repainted: its colour changed." % part
    raise ValueError(kind)
