"""A stand-in for Blender, for the tests of the Head dust-3d (heads/dust-3d): it takes what the Head starts Blender with,
and leaves what the Head's build.py and picture.py would have left. What becomes of a program, the program says itself, in a
comment: # blender: {"error": "<why it doesn't build>"}, {"pieces": 3, "apart": ["leg"]} (and "kept": true when the Head is to
keep it all the same), {"dies": "build" or "preview"}, {"waits": <seconds>} or {"runs": true}, which has it run the program as
it is, with out_dir to write into.

Whether llama.cpp's server is still up while the preview is rendered goes into $CHIMERA_CACHE/preview.json.
"""
import json
import os
import re
import signal
import socket
import struct
import sys
import time
import zlib

if sys.argv[1:] == ["--version"]:
    print("Blender 5.2.5\n\tbuild date: 2026-11-24")
    sys.exit(0)
OPTIONS = ["-b", "--factory-startup", "--disable-autoexec", "--python-exit-code", "1", "--python"]
if sys.argv[1:7] != OPTIONS or sys.argv[8] != "--":
    print("Error: the Head started Blender in another way than it should: %s" % sys.argv[1:9])
    sys.exit(1)
script, args = os.path.basename(sys.argv[7]), sys.argv[9:]


def png(w, h):
    def chunk(kind, data):
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data) & 0xFFFFFFFF)
    rows = b"".join(b"\0" + b"\xc8\x40\x20" * w for _ in range(h))
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b"")


def server_up():
    try:
        socket.create_connection(("127.0.0.1", int(os.environ["CHIMERA_PORT"])), 0.2).close()
        return True
    except OSError:
        return False


if script == "picture.py":
    src, dst, turn = args
    if open(src, "rb").read(4) == b"nope":
        print("PICTURE_FAILED Blender couldn't read the picture")
        sys.exit(1)
    with open(dst, "wb") as f:
        f.write(png(512, 384))
    print("PICTURE_OK 640 480 512 384")
    sys.exit(0)

program, out_dir, sand3d, name = args
if not os.path.isfile(os.path.join(sand3d, "sand3d", "__init__.py")):
    print("Error: no Sand3D in %s" % sand3d)
    sys.exit(1)
text = open(program, encoding="utf-8").read()
m = re.search(r"^# blender: (\{.*\})$", text, re.M)
does = json.loads(m.group(1)) if m else {}
facts = {"sand3d": "1.7.0", "lines": len(text.splitlines())}


def keep():
    with open(os.path.join(out_dir, "facts.json"), "w") as f:
        json.dump(facts, f)


print("PROGRESS 0.100 Building the program in Blender", flush=True)
time.sleep(does.get("waits", 0))
if does.get("runs"):
    exec(compile(text, "program.py", "exec"), {"out_dir": out_dir, "name": name})
if does.get("error"):
    facts["error"] = does["error"]
    keep()
    print("BUILD_FAILED", does["error"], flush=True)
    sys.exit(1)
if does.get("dies") == "build":
    os.kill(os.getpid(), signal.SIGKILL)
with open(os.path.join(out_dir, name + ".glb"), "wb") as f:
    f.write(b"glTF" + struct.pack("<II", 2, 12))
with open(os.path.join(out_dir, name + ".trace.json"), "w") as f:
    f.write("{}")
facts.update(pieces=does.get("pieces", 1), apart=does.get("apart", []), size_m=[0.4, 0.5, 0.9], parts=["leg", "seat"], triangles=1200, glb=name + ".glb")
keep()
print("MODEL_OK", json.dumps(facts), flush=True)
for _ in range(40 if facts["pieces"] <= 1 or does.get("kept") else 0):  # a model that's kept: the Head has a moment to let Dust go
    if not server_up():
        break
    time.sleep(0.1)
with open(os.path.join(os.environ["CHIMERA_CACHE"], "preview.json"), "w") as f:
    json.dump({"server": server_up()}, f)
if does.get("dies") == "preview":
    os.kill(os.getpid(), signal.SIGKILL)
with open(os.path.join(out_dir, name + "_preview.png"), "wb") as f:
    f.write(png(8, 8))
facts["preview"] = name + "_preview.png"
keep()
print("BUILD_OK {}", flush=True)
