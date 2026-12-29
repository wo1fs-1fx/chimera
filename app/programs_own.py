# Runs in a chat's own Blender (programs_own.go), which has no window and stands behind Chimera's fence. Chimera starts
# it with begin(), and calls the rest through Blender's MCP server, as it does with the scripts a chat's model writes:
#   after()  once such a script ran: saves the scene, and measures what's wrong in it when something was built or moved
#   look()   a picture of the scene, or of one thing in it, from a side; the scene is as it was afterwards
#   model()  the scene as one file a page can show (.glb)
# A script can do here whatever Blender's Python can, to these functions too: what they give is only words for Chimera.
import base64
import builtins
import ctypes
import difflib
import os
import re
import shutil
import signal
import stat
import sys
import time

import bpy
import numpy as np
from mathutils import Vector
from mathutils.bvhtree import BVHTree

GEOMETRY = {"MESH", "CURVE", "SURFACE", "META", "FONT"}
RENDER_SECONDS = 50  # a render stops sampling then: a script has two minutes in all
RENDER_SIDE = 1920
PICTURES = (".png", ".jpg", ".jpeg", ".webp")


class Told(Exception):
    """Something's not to be had, in words for whoever asked."""


here = {"folder": "", "name": "scene", "saved": None, "seen": None, "looks": None, "files": {}, "rendered": [], "used": set()}


# ---------- how it starts ----------

def no_crash_window():
    """A Blender that crashes ends, and nothing more: macOS would put a window about it on the person's screen."""
    try:
        libc = ctypes.CDLL(None)
        libc.signal.restype, libc.signal.argtypes = ctypes.c_void_p, [ctypes.c_int, ctypes.c_void_p]
        for name in ("SIGSEGV", "SIGBUS", "SIGILL", "SIGFPE", "SIGABRT", "SIGTRAP"):
            libc.signal(getattr(signal, name), ctypes.cast(libc._exit, ctypes.c_void_p))
    except (AttributeError, OSError, ValueError) as e:
        print("chimera: a crash may show a window here:", e)


class Held:
    """An operator that Chimera has something to do before and after."""

    def __init__(self, op, before, after=None):
        self._op, self._before, self._after = op, before, after

    def __call__(self, *args, **kw):
        kept = self._before(kw)
        try:
            return self._op(*args, **kw)
        finally:
            if self._after:
                self._after(kept)

    def __getattr__(self, name):
        return getattr(self._op, name)


def on_the_processor():
    """Whatever a script set, a render goes through Cycles on the processor and stops in time: EEVEE and Workbench need a window's
    graphics, and end a Blender without one. Gives what to put back afterwards: the scene's own settings are the person's to have."""
    undo = []

    def hold(of, name, value):
        if hasattr(of, name) and getattr(of, name) != value:
            undo.append((of, name, getattr(of, name)))
            setattr(of, name, value)
    for s in bpy.data.scenes:
        hold(s.render, "engine", "CYCLES")
        hold(s.cycles, "device", "CPU")
        if not 0 < s.cycles.time_limit <= RENDER_SECONDS:
            hold(s.cycles, "time_limit", RENDER_SECONDS)
        hold(s.cycles, "denoising_use_gpu", False)
        hold(s.render, "compositor_device", "CPU")
        side = max(s.render.resolution_x, s.render.resolution_y) * s.render.resolution_percentage / 100
        if side > RENDER_SIDE:
            hold(s.render, "resolution_percentage", max(1, int(s.render.resolution_percentage * RENDER_SIDE / side)))
    return undo


def put_back(undo):
    for of, name, value in reversed(undo or []):
        try:
            setattr(of, name, value)
        except (AttributeError, ReferenceError, TypeError):
            pass


def inside(path):
    top = os.path.realpath(here["folder"])
    at = os.path.realpath(path)
    return at == top or at.startswith(top + os.sep)


def may_write(path):
    """Whether a file can be written there: what was in the chat's folder before stays as it is."""
    try:
        if os.path.exists(path):
            with open(path, "r+b"):
                return True
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "xb"):
            pass
        os.remove(path)
        return True
    except OSError:
        return False


def before_render(kw):
    if kw.get("animation"):
        raise RuntimeError("An animation takes longer than a script may run here (two minutes). Render single frames: "
                           "scene.frame_set(24), then bpy.ops.render.render(write_still=True).")
    scene = bpy.data.scenes.get(kw.get("scene", "")) or bpy.context.scene
    r, asked = scene.render, scene.render.resolution_percentage
    undo = on_the_processor()
    if r.resolution_percentage != asked:
        print("The picture is made at %d x %d: a larger one takes too long here. The scene keeps the size it's set to." % tuple(x * r.resolution_percentage // 100 for x in (r.resolution_x, r.resolution_y)))
    if not kw.get("write_still"):
        return undo
    was = scene.render.filepath
    at = os.path.join(here["folder"], was[2:] if was.startswith("//") else was)  # (a scene that isn't saved has no folder for "//")
    name = os.path.basename(at) or "picture"
    if os.path.basename(at) and inside(os.path.dirname(at)) and may_write(with_ending(scene, at)):
        scene.render.filepath = at
    else:
        stem, end = os.path.splitext(name)
        for n in range(1, 100):
            to = os.path.join(here["folder"], (stem if n == 1 else "%s-%d" % (stem, n)) + end)
            if may_write(with_ending(scene, to)):
                break
        scene.render.filepath = to
        print("The picture is %s in this chat's folder" % os.path.basename(with_ending(scene, to)) + (": a script can't write to %s." % was if name != "picture" else "."))
    undo.append((scene.render, "filepath", was))
    here["rendered"].append(with_ending(scene, scene.render.filepath))
    return undo


def with_ending(scene, path):
    """The name Blender gives the file: with the ending of its format, in the place of another picture's."""
    root, end = os.path.splitext(path)
    right = scene.render.file_extension
    if not scene.render.use_file_extension or end.lower() == right or end.lower() in (".jpg", ".jpeg") and right == ".jpg":
        return path
    return (root if end.lower() in PICTURES + (".exr", ".tif", ".tiff", ".bmp", ".tga") else path) + right


real_op = getattr(bpy.ops, "_op_create_function", None) or (lambda module, func: getattr(getattr(bpy.ops, module), func))


def hold_operators():
    if not hasattr(bpy.ops, "_op_create_function"):
        return  # another Blender than those this was written for: only_cycles is left

    def create(module, func):
        op = real_op(module, func)
        if (module, func) == ("render", "render"):
            return Held(op, before_render, put_back)
        if (module, func) in (("object", "bake"), ("object", "bake_image")):
            return Held(op, lambda kw: on_the_processor(), put_back)
        if (module, func) in (("render", "opengl"), ("render", "play_rendered_anim")):
            def refused(*args, **kw):
                raise RuntimeError("bpy.ops.render.%s needs a window, which this Blender doesn't have: use bpy.ops.render.render(write_still=True)" % func)
            return refused
        return op

    bpy.ops._op_create_function = create


@bpy.app.handlers.persistent
def only_cycles(scene, *_):
    """The last thing that keeps another engine from ending Blender, when a render didn't come by its operator."""
    if scene.render.engine != "CYCLES":
        print("chimera: a render with", scene.render.engine, "would have ended this Blender badly, so it ends now", flush=True)
        os._exit(3)


def in_the_folder():
    """Scripts run in the chat's folder. In between Blender is in its own temporary one: the drive a folder is on couldn't be taken
    out otherwise, as long as it's there."""
    server = sys.modules.get("bl_ext.user_default.mcp.mcp_to_blender_server")
    run = getattr(server, "_execute_code", None)
    if run is None:
        return

    def there(*args, **kw):
        go_to(here["folder"])
        try:
            return run(*args, **kw)
        except SystemExit:  # exit() or quit(), as at the end of a script one runs by itself: it would take Blender along
            return server._ExecResult({"status": "ok", "result": {}, "stdout": "The script ended itself, with exit() or the like. What it printed before isn't here.\n"})
        finally:
            go_to(bpy.app.tempdir)
    server._execute_code = there
    builtins.__name__ = "__main__"  # its scripts have no name of their own, and this is where theirs is looked up: many begin their work under "if __name__ == '__main__'"
    go_to(bpy.app.tempdir)


def go_to(folder):
    try:
        os.chdir(folder)
    except OSError as e:
        print("chimera:", e)


def scene_file():
    return os.path.join(here["folder"], here["name"] + ".blend")


def stamp():
    """When the scene's file was written, and how large it is: another one is somebody else's."""
    try:
        st = os.stat(scene_file())
        return st.st_mtime_ns, st.st_size
    except OSError:
        return None


def is_scene(path):
    return os.path.realpath(path or "") == os.path.realpath(scene_file())


@bpy.app.handlers.persistent
def before_save(path="", *_):
    """What somebody else has saved as the scene since it was opened or saved here stays, under another name (ownAside): the person has
    it open in their own Blender, say, and saved it while a script ran."""
    now = stamp()
    if now is None or now == here["saved"] or not is_scene(path):
        return
    for n in range(1, 1000):
        other = os.path.join(here["folder"], here["name"] + " saved meanwhile" + (" %d" % n if n > 1 else "") + ".blend")
        if not os.path.lexists(other):
            os.rename(scene_file(), other)
            return


@bpy.app.handlers.persistent
def after_save(path="", *_):
    """A script may save the scene itself."""
    if is_scene(path):
        here["saved"] = stamp()


def open_scene():
    """Opens the scene that's saved in the chat's folder. One that can't be opened stays there, under another name, which is given."""
    at = scene_file()
    try:
        bpy.ops.wm.open_mainfile(filepath=at, load_ui=False, use_scripts=False)
        here["saved"] = stamp()
        return ""
    except RuntimeError as e:
        print("chimera: couldn't open", at, e)
    for n in range(1, 1000):
        other = here["name"] + " that can't be opened" + (" %d" % n if n > 1 else "") + ".blend"
        if not os.path.lexists(os.path.join(here["folder"], other)):
            os.rename(at, os.path.join(here["folder"], other))
            return other
    raise RuntimeError("the scene in the chat's folder can't be opened")


def begin(folder, name):
    no_crash_window()
    here["folder"], here["name"] = folder, name
    hold_operators()
    in_the_folder()
    bpy.app.handlers.render_init.append(only_cycles)
    bpy.app.handlers.save_pre.append(before_save)
    bpy.app.handlers.save_post.append(after_save)
    files = bpy.context.preferences.filepaths
    files.save_version = 0  # no scene.blend1 beside it
    files.use_scripts_auto_execute = False
    other = open_scene() if os.path.isfile(scene_file()) else None
    if other != "":
        empty_scene()
        bpy.ops.wm.save_as_mainfile(filepath=scene_file(), check_existing=False)  # so that "//" is the chat's folder from the first script on
        os.remove(scene_file())
        here["saved"] = None
    notice()
    print("chimera: the chat's Blender is ready:", {None: "new", "": "opened"}.get(other) or "unreadable: " + other, flush=True)


def notice():
    """What the scene is now, to tell what the next script does to it."""
    bpy.context.view_layer.update()
    in_use()
    here["seen"], here["looks"], here["files"] = digest(), appearance(), pictures_there()


def fresh():
    """Goes on from what's in the chat's folder when somebody else has saved the scene there since: the person, in their own Blender."""
    now = stamp()
    if now is None or now == here["saved"]:
        here["files"] = pictures_there()  # one that came there since is no script's
        return {"how": ""}
    other = open_scene()
    notice()
    return {"how": "unreadable" if other else "opened", "other": other}


def empty_scene():
    """Nothing in it but a dark world: the cube, the lamp and the camera Blender begins with would stay in the way."""
    for o in list(bpy.data.objects):
        bpy.data.objects.remove(o)
    for kind in (bpy.data.meshes, bpy.data.lights, bpy.data.cameras, bpy.data.materials):
        for x in list(kind):
            kind.remove(x)
    s = bpy.context.scene
    s.unit_settings.system, s.unit_settings.scale_length = "METRIC", 1.0
    s.render.engine, s.cycles.device, s.cycles.samples, s.cycles.use_denoising = "CYCLES", "CPU", 64, True
    s.render.resolution_x, s.render.resolution_y, s.render.resolution_percentage = 1280, 800, 100
    s.render.filepath = "//picture.png"


# ---------- what's in the scene ----------

def rendered(scene, layer):
    """The objects that a render shows, as far as their switches go."""
    live = set()

    def walk(l):
        if not l.exclude and not l.collection.hide_render and not l.indirect_only:
            live.update(l.collection.objects)  # (asked for its collections, each object looks through all that's in every one)
            for c in l.children:
                walk(c)
    walk(layer.layer_collection)
    return [o for o in scene.objects if not o.hide_render and o in live]


def digest():
    """What stands where, to tell whether a script built or moved something."""
    out = {}
    for s in bpy.data.scenes:
        for o in s.objects:
            data = o.data
            count = len(data.vertices) if o.type == "MESH" and data else 0
            out[o.name] = (o.type, count, o.hide_render, data.name if data else "", len(o.modifiers), tuple(round(x, 4) for row in o.matrix_world for x in row),
                           tuple(round(x, 4) for c in (o.bound_box if o.type in GEOMETRY else ()) for x in c))
    return out


def settings(x, but=("execution_time", "name", "persistent_uid", "show_expanded", "is_active")):
    """What something is set to, in a row."""
    out = []
    for p in x.bl_rna.properties:
        if p.identifier in but or p.type not in ("BOOLEAN", "INT", "FLOAT", "ENUM", "STRING"):
            continue
        try:
            v = getattr(x, p.identifier)
            out.append(tuple(v) if getattr(p, "is_array", False) or isinstance(v, set) else v)
        except (AttributeError, TypeError, ValueError):
            pass
    return tuple(out)


def appearance():
    """And how it looks: materials, lights, and what's only a little rounder than before. No measuring is needed for that."""
    out = []
    for o in bpy.data.objects:
        for m in o.modifiers:
            out.append(settings(m))
            if m.type == "NODES":  # what its node group is given
                try:
                    out += [(k, str(m[k].to_list() if hasattr(m[k], "to_list") else m[k])[:80]) for k in m.keys()]
                except TypeError:
                    pass
    for me in bpy.data.meshes:
        n = len(me.vertices)
        if 0 < n <= 500_000:
            at = np.empty(n * 3, "f")
            me.vertices.foreach_get("co", at)
            out.append(hash(at.tobytes()))
    for c in bpy.data.curves:
        out.append((c.name, settings(c)))
    for m in bpy.data.materials:
        out.append(m.name)
        for n in m.node_tree.nodes if m.node_tree else []:
            out.append(n.bl_idname)
            for i in n.inputs:
                v = getattr(i, "default_value", None)
                try:
                    out.append(tuple(round(x, 3) for x in v))
                except TypeError:
                    out.append(round(v, 3) if isinstance(v, float) else str(v)[:40])
    for l in bpy.data.lights:
        out.append((l.name, l.type, round(l.energy, 3), tuple(round(x, 3) for x in l.color)))
    for o in bpy.data.objects:
        out.append((o.name, tuple(s.material.name if s.material else "" for s in o.material_slots)))
    return hash(tuple(out))


def pictures_there():
    """The pictures in the chat's folder, with when they were written, and those that were rendered into one below. (What a script
    paints for its materials it puts below, and nobody asked to see it.)"""
    top, out = here["folder"], {}
    try:
        at = [e.path for e in os.scandir(top) if e.name.lower().endswith(PICTURES)]
    except OSError:
        return out
    for p in at + here["rendered"]:
        try:
            st = os.lstat(p)
        except OSError:
            continue
        if stat.S_ISREG(st.st_mode) and inside(p):
            out[os.path.relpath(os.path.realpath(p), os.path.realpath(top))] = (st.st_mtime_ns, st.st_size)
    return out


# ---------- once a script ran, and once a reply is done ----------

def in_use():
    """Notes the meshes that something in the scene has. One that loses it later went with it, and isn't one that's made for later."""
    here["used"].update(m.session_uid for m in bpy.data.meshes if m.users > m.use_fake_user)


def keep():
    """Saves the scene in the chat's folder: why not, or nothing."""
    in_use()
    painted = [i for i in bpy.data.images if i.type not in ("RENDER_RESULT", "COMPOSITING")]
    for i in painted:
        if i.is_dirty and i.has_data:
            i.pack()  # what a script painted isn't saved otherwise
    for kind in (bpy.data.materials, bpy.data.node_groups, bpy.data.meshes, bpy.data.collections, painted):  # made, and not in use yet: a file leaves such things out
        for x in kind:
            if not x.users and x.session_uid not in here["used"]:
                x.use_fake_user = True
    try:
        if bpy.data.filepath == scene_file():
            bpy.ops.file.make_paths_relative()  # the folder can move, with the pictures in it that a scene uses
    except RuntimeError as e:
        print("chimera:", e)
    try:
        before_save(scene_file())  # whatever a script did to what Blender calls as it saves
        bpy.ops.wm.save_as_mainfile(filepath=scene_file(), check_existing=False, compress=True)
    except (RuntimeError, OSError) as e:
        return str(e).strip().removeprefix("Error: ")[:300]
    here["saved"] = stamp()
    return ""


def after(measured=True):
    """Once a script ran: the scene is saved before anything else, so that it is whatever comes of the rest."""
    bpy.context.view_layer.update()
    out = {"new": 0, "gone": 0, "moved": 0, "built": False, "changed": True, "pictures": [], "unsaved": keep()}
    try:
        was, now, looks, files = here["seen"] or {}, digest(), appearance(), pictures_there()
        out["new"], out["gone"] = sum(n not in was for n in now), sum(n not in now for n in was)
        out["moved"] = sum(n in was and now[n] != was[n] for n in now)
        out["built"] = bool(out["new"] or out["gone"] or out["moved"])
        out["changed"] = out["built"] or looks != here["looks"]
        out["pictures"] = [f[:200] for f in files if here["files"].get(f) != files[f]][:12]
        here["seen"], here["looks"], here["files"] = now, looks, files
        if out["built"] and measured:
            out["measured"] = measure()
    except Exception as e:  # what can't be told or measured is nobody's fault
        print("chimera: couldn't look the scene over:", type(e).__name__, e)
    return out


def answer(what, *args):
    """What Chimera calls."""
    try:
        return {"gave": {"after": after, "fresh": fresh, "keep": keep, "look": look, "model": model, "measure": measure}[what](*args)}
    except Told as e:
        return {"why": str(e)}


def one_colour(socket, deep=0):
    """What colour a socket gives on the whole, when it comes from nodes that only Blender can work out (None: from a picture)."""
    if not socket.is_linked or deep > 8:
        v = socket.default_value
        return np.array(v[:3] if hasattr(v, "__len__") else (v, v, v), "d")
    n = socket.links[0].from_node
    if n.type == "TEX_IMAGE":
        return None
    if n.type == "VALTORGB":
        return np.mean([list(e.color)[:3] for e in n.color_ramp.elements], 0)
    if n.type == "RGB":
        return np.array(n.outputs[0].default_value[:3], "d")
    of = [i for i in n.inputs if i.enabled and i.type == "RGBA"]
    if not of:
        return np.array((0.5, 0.5, 0.5))
    got = [one_colour(i, deep + 1) for i in of]
    return None if any(g is None for g in got) else np.mean(got, 0)


def model(name="", most=2_500_000):
    """The scene as one file (.glb) of that name, for the page to show and for other programs. It has no lamps and no cameras, and a colour
    that only Blender can work out is one colour there."""
    t0, name = time.time(), os.path.basename(name) or here["name"] + ".glb"
    if bpy.context.mode != "OBJECT":
        bpy.ops.object.mode_set(mode="OBJECT")
    dg, tris, some = bpy.context.evaluated_depsgraph_get(), 0, False
    for o in rendered(bpy.context.scene, bpy.context.view_layer):
        if o.type in GEOMETRY:
            some = True
            tris += len(o.evaluated_get(dg).data.polygons) * 2 if o.type == "MESH" else 500
    if not some:
        return {"why": "there's nothing in the scene that it could show"}
    if tris > most:
        return {"why": "the scene is too detailed for one (over %d million faces)" % (most // 1_000_000)}
    undo, marked = [], []
    try:
        all_things = things(bpy.context.scene, bpy.context.view_layer)[0]
        space = space_inside(all_things) if into(all_things) else None
        if space is not None:  # the page looks into a room by this: what's beyond that space on its side of the walls isn't drawn (viewer3d.html)
            (x0, y0, z0), (x1, y1, z1) = space
            all_sides = sides(all_things)
            for t in all_things:
                on = hangs(t, all_sides)
                if t.part in ("wall", "room", "ceiling"):
                    t.o["chimera_room"] = [float(v) for v in (x0, z0, -y1, x1, z1, -y0)]  # a .glb has y for up and -z for y
                elif on:
                    t.o["chimera_side"] = [0, on[1]] if on[0] == 0 else [2, -on[1]]
                else:
                    continue
                marked.append(t.o)
        for m in bpy.data.materials:
            for n in m.node_tree.nodes if m.node_tree else []:
                if n.type != "BSDF_PRINCIPLED":
                    continue
                for k in ("Base Color", "Roughness", "Metallic"):
                    i = n.inputs.get(k)
                    if i is None or not i.is_linked:
                        continue
                    c = one_colour(i)
                    if c is not None:
                        link = i.links[0]
                        v = i.default_value
                        undo.append((m.node_tree, link.from_socket, i, tuple(v) if hasattr(v, "__len__") else v))
                        m.node_tree.links.remove(link)
                        i.default_value = (*c, 1) if hasattr(v, "__len__") else float(np.mean(c))
        kw = {"export_format": "GLB", "export_apply": True, "use_renderable": True, "export_yup": True, "export_cameras": False, "export_lights": False,
              "export_animations": bool(bpy.data.actions), "export_extras": bool(marked), "export_image_format": "AUTO"}
        op = bpy.ops.export_scene.gltf
        known = op.get_rna_type().properties.keys()
        to = os.path.join(bpy.app.tempdir, name)
        op(filepath=to, **{k: v for k, v in kw.items() if k in known})
    except RuntimeError as e:
        return {"why": str(e).strip().splitlines()[-1][:300]}
    finally:
        for tree, out, i, v in undo:
            i.default_value = v
            tree.links.new(out, i)
        for o in marked:
            for k in ("chimera_room", "chimera_side"):
                if k in o:
                    del o[k]
    at = os.path.join(here["folder"], name)
    part = at + ".part"
    shutil.copyfile(to, part)
    os.replace(part, at)
    os.remove(to)
    return {"file": name, "bytes": os.path.getsize(at), "secs": round(time.time() - t0, 2)}


# ---------- things, as they're measured ----------

WORD = re.compile(r"[A-Z]+(?![a-z])|[A-Z]?[a-z]+")


def words(name):
    out = set()
    for w in WORD.findall(name):
        w = w.lower()
        out.add(w)
        if w.endswith("ies") and len(w) > 4:
            out.add(w[:-3] + "y")
        elif w.endswith("s") and not w.endswith("ss") and len(w) > 3:
            out.add(w[:-1])
            if w.endswith(("shes", "ches", "xes", "sses")):
                out.add(w[:-2])
    return out


FLOORS = {"floor", "ground", "terrain", "land", "lawn", "yard", "street", "road", "pavement", "deck", "patio", "slab", "base", "platform", "stage"}
WALLS = {"wall", "partition"}
CEILINGS = {"ceiling", "roof"}
ROOMS = {"room", "interior", "shell", "house", "building", "walls"}


class Thing:
    """An object as it renders: its corners in the world, its triangles, the box round it, and what part of a room it is."""

    def __init__(self, o, pts, tris):
        self.o, self.name, self.pts, self.tris = o, o.name, pts, tris
        self.words = words(o.name)
        self.low, self.high = pts.min(0), pts.max(0)
        self.size = self.high - self.low
        self.mid = (self.low + self.high) / 2
        self.part = ""  # floor, wall, ceiling, room; "" for what stands in it
        self._bvh = self._closed = None

    @property
    def bvh(self):
        if self._bvh is None:
            self._bvh = BVHTree.FromPolygons(self.pts.tolist(), self.tris.tolist(), all_triangles=True)
        return self._bvh

    @property
    def closed(self):
        """Whether it has an inside: every edge of it has two sides."""
        if self._closed is None:
            p = np.round(self.pts, 5)
            _, at = np.unique(p, axis=0, return_inverse=True)
            t = at.reshape(-1)[self.tris]
            t = t[(t[:, 0] != t[:, 1]) & (t[:, 1] != t[:, 2]) & (t[:, 2] != t[:, 0])]
            e = np.sort(np.concatenate([t[:, [0, 1]], t[:, [1, 2]], t[:, [2, 0]]]), axis=1)
            _, n = np.unique(e, axis=0, return_counts=True)
            self._closed = bool(len(n)) and float((n % 2 != 0).mean()) < 0.02
        return self._closed

    def holds(self, q):
        """Whether a point is inside it: a line from there goes through it an odd number of times, whichever way it goes."""
        for way in (Vector((0.0123, 0.0456, 1)).normalized(), Vector((1, 0.0321, 0.0654)).normalized()):
            n, at = 0, Vector(q)
            while n < 64:
                hit = self.bvh.ray_cast(at, way)
                if hit[0] is None:
                    break
                n, at = n + 1, hit[0] + way * 1e-4
            if n % 2 == 0:
                return False
        return True


def shape(o, dg):
    """The corners and triangles of an object as it renders (None: it has no surface)."""
    e = o.evaluated_get(dg)
    me = None
    try:
        me = e.to_mesh()
        if me is None or not me.polygons:
            return None
        pts = np.empty(len(me.vertices) * 3, "f")
        me.vertices.foreach_get("co", pts)
        me.calc_loop_triangles()
        tris = np.empty(len(me.loop_triangles) * 3, "i")
        me.loop_triangles.foreach_get("vertices", tris)
    except RuntimeError:
        return None
    finally:
        if me is not None:
            e.to_mesh_clear()
    m = np.array(e.matrix_world, "d")
    pts = pts.reshape(-1, 3).astype("d") @ m[:3, :3].T + m[:3, 3]
    return (pts, tris.reshape(-1, 3)) if np.isfinite(pts).all() else None


THINGS_MOST, TRIANGLES_MOST = 700, 900_000


def things(scene, layer):
    """Everything with a surface that a render shows, and whether that's all there is (more would take too long)."""
    dg = bpy.context.evaluated_depsgraph_get()
    out, tris, all_of_it = [], 0, True
    for o in rendered(scene, layer):
        if o.type not in GEOMETRY:
            continue
        if len(out) >= THINGS_MOST or tris > TRIANGLES_MOST:
            all_of_it = False
            break
        got = shape(o, dg)
        if got:
            out.append(Thing(o, *got))
            tris += len(got[1])
    parts(out)
    return out, all_of_it


def parts(all_things):
    """Says of each thing whether it's the floor, a wall or the ceiling: by how it's shaped and lies, and by its name."""
    if not all_things:
        return
    sizes = np.array([t.size for t in all_things])
    usual = float(np.median(sizes.max(1)))
    near = [t for t in all_things if t.size.max() <= max(40.0, 12 * usual)] or all_things  # without a sky, or a plain as far as one sees
    low, high = np.min([t.low for t in near], 0), np.max([t.high for t in near], 0)
    span = np.maximum(high - low, 1e-6)
    for t in all_things:
        w, d, h = t.size
        flat = h <= 0.08 * max(w, d) or h <= 0.4 and max(w, d) >= 2.5
        broad = w * d >= 0.3 * span[0] * span[1]
        if flat and (broad or t.words & FLOORS and w * d >= 0.1 * span[0] * span[1]):
            if t.words & CEILINGS or t.low[2] >= low[2] + 0.6 * span[2] and t.low[2] - low[2] >= 1.8 and not t.words & FLOORS:
                t.part = "ceiling"
            elif t.low[2] <= low[2] + 0.4 * span[2] or t.words & FLOORS:
                t.part = "floor"
        elif min(w, d) <= max(0.36, 0.08 * max(w, d)) and not flat and (
                t.words & WALLS and h >= 0.8 or h >= max(1.6, 0.6 * span[2]) and max(w, d) >= 0.4 * max(span[0], span[1])):
            t.part = "wall"
        elif t.words & WALLS and h >= 0.8 or t.words & ROOMS and (t.size >= 0.6 * span).all() or (t.size >= 0.85 * span).all() and max(w, d) >= 2 and holds_others(t, all_things):
            t.part = "room"  # several walls, or all of a room, in one
        elif t.words & CEILINGS and broad:
            t.part = "ceiling"


def holds_others(t, all_things):
    n = sum(1 for x in all_things if x is not t and (x.low >= t.low - 0.05).all() and (x.high <= t.high + 0.05).all())
    return n >= 2 or len(all_things) == 1 and t.size.min() >= 1.8


# ---------- a look ----------

SIDES = {"corner": (0.62, -0.70, 0.56), "front": (0, -1, 0.2), "back": (0, 1, 0.2), "left": (-1, 0, 0.2), "right": (1, 0, 0.2), "above": (0, -0.0005, 1)}
WIDE, TALL = 640, 400


def named(of, scene):
    """The objects meant by a name: that one, those in a collection of that name, or all whose names begin with it or have its words."""
    want = of.strip().strip("\"'`").lower()
    if want in ("", "everything", "all", "scene", "the scene", "room", "the room", "whole scene", "entire scene"):
        if not any(o.name.lower() == want for o in scene.objects):
            return None
    every, some = list(scene.objects), [p for p in re.split(r"\s*[,;]\s*|\s+and\s+", of.strip()) if p]
    if len(some) > 1 and not any(o.name.lower() == want for o in every):  # several of them
        return [o for p in some for o in named(p, scene) or []]
    inside = {o for c in (*bpy.data.collections, scene.collection) if c.name.lower() == want for o in c.objects}  # (asked one by one, each looks through all there are)
    for test in (lambda o: o.name.lower() == want, lambda o: o in inside,
                 lambda o: re.sub(r"[\W_]+", " ", o.name.lower()).startswith(re.sub(r"[\W_]+", " ", want)), lambda o: words(want) and words(want) <= words(o.name)):
        got = [o for o in every if test(o)]
        if got:
            hang, seen = {}, set(got)
            for o in bpy.data.objects:
                hang.setdefault(o.parent, []).append(o)
            for o in got:  # and what hangs on them, and on that
                more = [c for c in hang.get(o, ()) if c not in seen]
                seen.update(more)
                got += more
            return got
    close = difflib.get_close_matches(of, [o.name for o in every], 5, 0.4)
    raise Told("There's nothing called \"%s\" in the scene." % of[:60] + (" Did you mean " + ", ".join(close) + "?" if close else " blender_list_objects lists what's there."))


def glows(o):
    for slot in o.material_slots:
        tree = slot.material.node_tree if slot.material else None
        for n in tree.nodes if tree else []:
            strength = n.inputs.get("Emission Strength") if n.type == "BSDF_PRINCIPLED" else n.inputs.get("Strength") if n.type == "EMISSION" else None
            if strength is not None and (strength.is_linked or strength.default_value > 0) and (n.type == "EMISSION" and n.outputs[0].is_linked or n.type != "EMISSION"):
                return True
    return False


def has_light(scene, shown):
    """Whether anything in the scene lights it: a lamp, something that glows, or a sky brighter than Blender's own."""
    if any(o.type == "LIGHT" and o.data.energy > 0 for o in shown) or any(o.type in GEOMETRY and glows(o) for o in shown):
        return True
    w = scene.world
    if not w:
        return False
    for n in w.node_tree.nodes if w.node_tree else []:
        if n.type == "BACKGROUND":
            c, s = n.inputs["Color"], n.inputs["Strength"]
            if c.is_linked or s.is_linked or s.default_value * max(c.default_value[:3]) > 0.15:
                return True
    return False


def fits(corners, way, half_w, half_h):
    """How far away along way a camera sees all these corners, and what it looks at."""
    mid = (corners.min(0) + corners.max(0)) / 2
    ahead = -way
    side = np.cross(ahead, (0, 1, 0) if abs(way[2]) > 0.99 else (0, 0, 1))
    side /= np.linalg.norm(side)
    up = np.cross(side, ahead)
    d = corners - mid
    x, y, z = d @ side, d @ up, d @ ahead
    for _ in range(3):  # what's nearer looks larger, so the middle of the picture isn't the middle of the box
        far = float(np.max(np.maximum(np.abs(x) / half_w, np.abs(y) / half_h) - z))
        w = z + far
        mx, my = ((x / w).max() + (x / w).min()) / 2 * far, ((y / w).max() + (y / w).min()) / 2 * far
        x, y, mid = x - mx, y - my, mid + side * mx + up * my
    return mid, far * 1.06


def in_the_way(eye, points, all_things, own, most):
    """What hides much of what's to be seen, whatever it is: of these points it stands before at least so many."""
    out = []
    for t in all_things:
        if t in own or t.part == "floor" and eye[2] > t.high[2]:
            continue
        hits = 0
        for p in points:
            way = Vector(p) - Vector(eye)
            hits += t.bvh.ray_cast(Vector(eye), way.normalized(), max(way.length - 0.05, 0.01))[0] is not None
        if hits >= most * max(len(points), 1):
            out.append(t)
    return out


def sides(all_things):
    """The sides of a room one looks into: its walls and its ceiling, each with the direction it lies in from the middle, as an axis and
    1 or -1. A room in one piece has all of them."""
    shell = [t for t in all_things if t.part in ("wall", "room", "ceiling")]
    walls = [t for t in shell if t.part != "ceiling"] or shell
    low, high = np.min([t.low for t in walls], 0), np.max([t.high for t in walls], 0)
    mid, half = (low + high) / 2, np.maximum((high - low) / 2, 1e-6)
    out = []
    for t in shell:
        if t.part == "ceiling":
            out.append((t, 2, 1))
        elif t.part == "room":
            out += [(Side(t, a, 1), a, 1) for a in range(3)] + [(Side(t, a, -1), a, -1) for a in range(2)]
        else:
            a = int(np.argmin(t.size[:2]))
            aside = (t.mid[a] - mid[a]) / half[a]
            if abs(aside) > 0.5:
                out.append((t, a, 1 if aside > 0 else -1))
    return out


class Side:
    """A side of a room that's in one piece."""

    def __init__(self, t, a, side):
        self.low, self.high = t.low.copy(), t.high.copy()
        self.low[a] = self.high[a] = t.high[a] if side > 0 else t.low[a]


def hangs(t, all_sides):
    """Which wall a thing hangs on, as an axis and a direction: a window, a curtain, a picture (None: it doesn't)."""
    if t.part:
        return None
    for w, a, side in all_sides:
        if a < 2 and (t.mid >= w.low - 0.15).all() and (t.mid <= w.high + 0.15).all() and t.size[a] <= 0.35:
            return a, side
    return None


def near_sides(all_things, way):
    """Of a room one looks into, the walls on the camera's side and the ceiling, with what hangs on them, and the rooms in one piece,
    which lose those sides."""
    near = [x for x in sides(all_things) if x[2] * way[x[1]] > 0.25]
    gone = [t for t, _, _ in near if isinstance(t, Thing)] + [t for t in all_things if hangs(t, near)]
    return gone, [t for t in all_things if t.part == "room"]


def without_sides(t, way):
    """A copy of a room in one piece without the sides on the camera's side."""
    import bmesh
    dg = bpy.context.evaluated_depsgraph_get()
    me = bpy.data.meshes.new_from_object(t.o.evaluated_get(dg), preserve_all_data_layers=True, depsgraph=dg)
    b = bmesh.new()
    b.from_mesh(me)
    m = np.array(t.o.matrix_world, "d")
    turn = np.linalg.inv(m[:3, :3]).T
    half = t.size / 2
    drop = []
    for f in b.faces:
        n = turn @ np.array(f.normal, "d")
        n /= max(np.linalg.norm(n), 1e-12)
        d = m[:3, :3] @ np.array(f.calc_center_median(), "d") + m[:3, 3] - t.mid
        if d @ n < 0:
            n = -n
        if n @ way > 0.25 and d @ n >= 0.7 * (np.abs(n) @ half):
            drop.append(f)
    bmesh.ops.delete(b, geom=drop, context="FACES_ONLY")
    b.to_mesh(me)
    b.free()
    o = bpy.data.objects.new("chimera-look", me)
    o.matrix_world = t.o.matrix_world.copy()
    return o


def even_light(s, way):
    """Light that reaches everywhere, also into a closed room: dim where things meet, and from the camera's side without shadows."""
    w = bpy.data.worlds.new("chimera-look")
    if not w.node_tree:
        w.use_nodes = True
    for n in w.node_tree.nodes:
        if n.type == "BACKGROUND":
            n.inputs["Color"].default_value, n.inputs["Strength"].default_value = (0.8, 0.86, 1, 1), 0.12
    w.light_settings.distance, w.light_settings.ao_factor = 1.0, 0.2
    s.world = w
    s.cycles.use_fast_gi, s.cycles.fast_gi_method = True, "ADD"
    made = [w]
    side = np.cross(way, (0, 0, 1))
    side = side / np.linalg.norm(side) if np.linalg.norm(side) > 1e-6 else np.array((1.0, 0, 0))
    for d, power in ((way + 0.7 * side + np.array((0, 0, 0.8)), 1.3), (way - 1.2 * side, 0.25), (np.array((0.1, 0.1, 1.0)), 0.45)):
        l = bpy.data.lights.new("chimera-look", "SUN")
        l.energy, l.angle, l.use_shadow = power, 0.3, False
        o = bpy.data.objects.new("chimera-look", l)
        o.rotation_euler = Vector(d).to_track_quat("Z", "Y").to_euler()
        s.collection.objects.link(o)
        made += [o, l]
    return made


def pixels(path):
    im = bpy.data.images.load(path)
    try:
        px = np.empty(im.size[0] * im.size[1] * im.channels, "f")
        im.pixels.foreach_get(px)
        return px.reshape(im.size[1], im.size[0], im.channels)
    finally:
        bpy.data.images.remove(im)


def picture(s, to, as_it_is):
    """Renders it, and gives how bright it came out: the mean, and how much of it is nearly black and nearly white. Unless it's to
    stay as it is, it's then made light enough to see by, and what's behind the things is grey."""
    s.render.filepath, s.render.film_transparent = to, not as_it_is
    s.render.image_settings.color_mode = "RGB" if as_it_is else "RGBA"
    real_op("render", "render")(write_still=True, scene=s.name)
    px = pixels(to)
    there = px[:, :, 3] > 0.5 if px.shape[2] == 4 else np.ones(px.shape[:2], bool)
    light = (px[:, :, :3] @ np.array((0.2126, 0.7152, 0.0722), "f"))[there]
    if not len(light):
        light = np.zeros(1, "f")
    told = float(light.mean()), float((light < 0.03).mean()), float((light > 0.97).mean())
    if as_it_is:
        return told
    now = told[0]
    for _ in range(3):  # not in proportion: it's the picture as one sees it that's measured
        if 0.38 <= now <= 0.68 or abs(s.view_settings.exposure) > 9:
            break
        s.view_settings.exposure += min(max(((0.46 if now < 0.38 else 0.6) - now) / 0.12, -2.0), 3.0)
        bpy.data.images["Render Result"].save_render(to, scene=s)
        px = pixels(to)
        now = float((px[:, :, :3] @ np.array((0.2126, 0.7152, 0.0722), "f"))[there].mean()) if there.any() else 0.5
    a = px[:, :, 3:4]
    px[:, :, :3] = px[:, :, :3] * a + np.array((0.23, 0.25, 0.28), "f") * (1 - a)
    px[:, :, 3] = 1
    im = bpy.data.images.new("chimera-look", px.shape[1], px.shape[0])
    try:
        im.pixels.foreach_set(px.ravel())
        im.file_format = "PNG"
        im.save(filepath=to)
    finally:
        bpy.data.images.remove(im)
    return told


def look(side="corner", of="", samples=20):
    side = (side or "corner").strip().lower().replace("top", "above")
    scene, layer = bpy.context.scene, bpy.context.view_layer
    layer.update()
    shown = rendered(scene, layer)
    only = named(of or "", scene)
    if side == "camera":
        if not scene.camera or scene.camera.type != "CAMERA":
            raise Told("The scene has no camera yet, so nothing can be seen through it: add one and set scene.camera to it, or look from the corner.")
    elif side not in SIDES:
        raise Told("from is one of corner, front, left, right, back, above, camera.")
    t0, all_things, _ = time.time(), *things(scene, layer)
    if not all_things:
        raise Told("There's nothing in the scene yet that a picture could show.")
    own = [t for t in all_things if only is None or t.o in only]
    if not own:
        raise Told("\"%s\" has no surface that a picture could show, or it's hidden from renders." % of[:60])

    s = bpy.data.scenes.new("chimera-look")
    made, out, dim = [], {"from": side, "left_out": [], "objects": len(all_things)}, False
    images = {i.name for i in bpy.data.images}
    to = os.path.join(bpy.app.tempdir, "chimera-look.png")
    try:
        r, c = s.render, s.cycles
        r.engine, c.device, c.samples, c.use_denoising, c.use_adaptive_sampling, c.time_limit = "CYCLES", "CPU", samples, True, True, 12
        c.max_bounces = 5
        r.image_settings.file_format, r.image_settings.color_mode, r.use_file_extension = "PNG", "RGB", False
        r.resolution_x, r.resolution_y, r.resolution_percentage = WIDE, TALL, 100
        r.use_simplify, r.simplify_subdivision_render = True, 3
        s.frame_set(scene.frame_current)
        v, w = s.view_settings, scene.view_settings
        v.view_transform, v.look, v.exposure, v.gamma = w.view_transform, w.look, w.exposure, w.gamma
        s.world = scene.world
        drop, way = [], None
        if side == "camera":
            s.camera = scene.camera
            k = max(scene.render.resolution_x * scene.render.pixel_aspect_x, scene.render.resolution_y * scene.render.pixel_aspect_y)
            k = max(WIDE, TALL) / k
            r.resolution_x, r.resolution_y = max(16, round(scene.render.resolution_x * k)), max(16, round(scene.render.resolution_y * k))
            m = scene.camera.matrix_world
            way = np.array(m.to_quaternion() @ Vector((0, 0, 1)), "d")
        else:
            cam = bpy.data.cameras.new("chimera-look")
            cam.lens = 40 if only is None else 50
            at = bpy.data.objects.new("chimera-look", cam)
            made += [at, cam]
            way = np.array(SIDES[side], "d")
            way /= np.linalg.norm(way)
            half_w = cam.sensor_width / 2 / cam.lens
            corners, inner = framed(own, all_things, only is not None)
            mid, far = fits(corners, way, half_w, half_w * TALL / WIDE)
            eye = mid + way * far
            points = sample(own, inner, only is not None)
            gone, cut = near_sides([t for t in all_things if only is None or t not in own], way) if inner else ([], [])
            if only is not None:
                gone += in_the_way(eye, points, [t for t in all_things if t not in gone and t not in cut], own, 0.4)
            drop = gone + cut
            out["left_out"] = [t.name for t in gone if t.part or only is not None] + ["the near sides of " + t.name for t in cut]
            for t in cut:
                o = without_sides(t, way)
                s.collection.objects.link(o)
                made += [o, o.data]
            at.location = eye
            at.rotation_euler = Vector(-way).to_track_quat("-Z", "Y").to_euler()
            cam.clip_start, cam.clip_end = max(0.01, far / 1000), far * 20 + 200
            s.collection.objects.link(at)
            s.camera = at
        off = {t.o for t in drop}
        for o in shown:
            if o not in off and o.name not in s.collection.objects:
                s.collection.objects.link(o)
        lit = has_light(scene, shown)
        if not lit:
            made += even_light(s, way)
        mean, black, white = picture(s, to, side == "camera" and lit)
        out["light"], out["bright"], out["white"] = "own" if lit else "none", round(mean, 3), round(white, 3)
        if lit and mean < 0.06 and black > 0.4:
            made += even_light(s, way)
            picture(s, to, False)
            out["light"] = "weak"
        with open(to, "rb") as f:
            out["picture"] = base64.b64encode(f.read()).decode()
        out["wide"], out["tall"] = r.resolution_x, r.resolution_y
    finally:
        for o in list(s.collection.objects):
            s.collection.objects.unlink(o)
        s.camera = None
        bpy.data.scenes.remove(s)
        for x in made:
            try:
                {"Object": bpy.data.objects, "Camera": bpy.data.cameras, "World": bpy.data.worlds, "Mesh": bpy.data.meshes}.get(type(x).__name__, bpy.data.lights).remove(x)
            except ReferenceError:
                pass
        for i in list(bpy.data.images):  # "Render Result"
            if i.name not in images:
                bpy.data.images.remove(i)
        if os.path.exists(to):
            os.remove(to)
    out["secs"] = round(time.time() - t0, 2)
    return out


def framed(own, all_things, one):
    """The corners a picture has to hold, and whether the scene is one to look into: a room with things in it, or an empty one."""
    inner = into(all_things)
    if one:
        return np.concatenate([box(t) for t in own]), inner
    stand = [t for t in all_things if not t.part]
    room = [t for t in all_things if t.part]
    if not stand:
        return np.concatenate([box(t) for t in all_things]), inner
    c = np.concatenate([box(t) for t in stand])
    low, high = c.min(0), c.max(0)
    more = max((high - low).max() * 0.6, 1.0)
    for t in room:  # the room round them, and of a wide ground only what's near
        if (t.low >= low - more).all() and (t.high <= high + more).all():
            c = np.concatenate([c, box(t)])
    if inner:
        c = np.concatenate([c] + [box(t) for t in room if t.size.max() <= 3 * more + (high - low).max()])
    return c, inner


def box(t):
    return np.array([[(t.low, t.high)[i & 1][0], (t.low, t.high)[i >> 1 & 1][1], (t.low, t.high)[i >> 2 & 1][2]] for i in range(8)])


def into(all_things):
    """Whether it's a room one looks into: what's in the scene stands between its walls."""
    walls = [t for t in all_things if t.part in ("wall", "room")]
    if not walls or not any(t.part == "room" for t in walls) and len(walls) < 2:
        return False
    low, high = np.min([t.low for t in walls], 0), np.max([t.high for t in walls], 0)
    stand = [t for t in all_things if not t.part]
    within = [t for t in stand if (t.mid[:2] > low[:2] + 0.25).all() and (t.mid[:2] < high[:2] - 0.25).all() and t.mid[2] < high[2]]
    if within:
        return len(within) * 2 >= len(stand)
    return not any(t.words & {"roof", "house", "building", "facade", "cottage", "hut", "barn", "cabin", "castle", "tower"} for t in all_things)


def space_inside(all_things):
    """The space between the walls of a room, a little less than up to them: from there lines go to every side, and most end at one
    distance. Where there's no wall or ceiling it's without end."""
    shell = [t for t in all_things if t.part in ("wall", "room", "ceiling")]
    walls = [t for t in shell if t.part != "ceiling"]
    low, high = np.min([t.low for t in walls], 0), np.max([t.high for t in walls], 0)
    mid, size = (low + high) / 2, high - low
    out = [np.full(3, -1e6), np.full(3, 1e6)]
    for a, side in ((0, -1), (0, 1), (1, -1), (1, 1), (2, 1)):
        way = Vector([side if i == a else 0 for i in range(3)])
        b, c = [i for i in range(3) if i != a]
        far = []
        for u in (-0.3, -0.15, 0, 0.15, 0.3):
            for v in (-0.3, 0, 0.3):
                p = mid.copy()
                p[b] += u * size[b]
                p[c] += v * size[c]
                hits = [h[3] for h in (t.bvh.ray_cast(Vector(p), way) for t in shell) if h[0] is not None]
                if hits:
                    far.append(min(hits))
        if len(far) >= 5:
            out[1 if side > 0 else 0][a] = mid[a] + side * (float(np.median(far)) - 0.004)
    return out


def sample(own, inner, one):
    """Points that ought to be seen: some of each thing's own, and of the floor."""
    pts = []
    stand = own if one else [t for t in own if not t.part][:60]
    for t in stand:
        step = max(1, len(t.pts) // 4)
        pts += [t.mid] + list(t.pts[::step][:4]) if len(t.pts) > 8 else [t.mid, t.mid + (t.high - t.mid) * 0.9]
    if not one:
        for t in own:
            if t.part in ("floor", "room"):
                z = t.high[2] if t.part == "floor" else t.low[2] + 0.02
                for x in (0.2, 0.5, 0.8):
                    for y in (0.2, 0.5, 0.8):
                        pts.append(np.array((t.low[0] + x * t.size[0], t.low[1] + y * t.size[1], z + 0.02)))
    return pts[:240]


# ---------- what's wrong in a scene, as far as it can be measured ----------
#
# Rather nothing than something false: a repair that isn't needed costs a good scene. So what may well be meant is passed over, by how
# it's made (it hangs, it glows, it moves, it lies on a wall) and by its name.

NEAR = 0.02  # what's no further apart touches

# Nothing is said of these when they're in the air:
IN_THE_AIR = set("""lamp light pendant chandelier bulb lantern spot spotlight led neon glow lampshade shade cord cable wire rope chain string hang hanging hanger
swing hammock mobile fan vent duct pipe rail rod beam rafter truss curtain drape blind canopy awning bird bee butterfly insect dragon bat wing plane airplane aircraft
jet drone ufo helicopter rocket spaceship ship satellite balloon kite cloud sun moon star planet asteroid comet meteor sky skybox dome backdrop background smoke steam
fog mist haze fire flame spark ember dust particle snow snowflake rain drop droplet splash bubble leaf petal foliage flower blossom branch twig crown vine ivy ghost
spirit angel magic portal hologram holo floating flying hover hovering levitating target aim focus helper guide dummy proxy title text label logo sign letter halo
aura orbit ring ball projectile bullet arrow emitter volume camera window opening reflection glass pane frond palm pier dock jetty bridge""".split())
# nor when they go into the ground:
IN_THE_GROUND = set("""plant tree bush shrub hedge grass flower root stump log rock stone boulder pebble cliff hill mound mountain dune terrain ground land island soil
dirt mud sand snow gravel path road curb pole post pillar column pier pile foundation plinth footing pylon stake fence railing stair step ramp skirting baseboard
moulding molding trim pipe drain pool pond water sea ocean lake river bath basin pit hole well hatch door doorway gate window frame wall rug carpet mat tile
board plank buried sunken chimney tower building house castle anchor trunk palm pine foliage frond leaf canopy campfire bonfire firepit fire pier dock jetty
bridge boat ship""".split())
# nor when they're in a wall:
IN_A_WALL = set("""door doorway window frame opening pane curtain drape blind shutter radiator heater shelf ledge niche alcove chimney fireplace hearth mantel vent
pipe duct socket outlet switch sill lintel beam trim skirting baseboard moulding molding panel paneling pillar column rail rod hook mirror painting picture poster art
clock tv television screen monitor sconce sign stair step roof ceiling cornice arch gate fence hedge ivy vine plant tile brick wallpaper hood tank bracket ac
conditioner cable wire wall floor lamp light board""".split())
# and nothing of these in one another:
IN_OTHERS = set("""sink basin tap faucet hob stove cooktop oven dishwasher microwave fridge refrigerator hood drawer door handle knob hinge pillow cushion blanket duvet
quilt sheet throw towel cloth mattress bedding plant soil pot planter vase flower leaf water liquid coffee tea food fruit book cable wire rug carpet mat glass pane
screen panel frame trim plank board shelf counter countertop worktop cabinet cupboard island plinth wheel rock stone tree bush grass snow sand body hair eye head arm
hand cloth clothes hat shoe wing tail""".split())
# Names that say nothing: Blender's own, and what a part is called without what it's a part of.
NO_NAME = set("""cube cylinder plane sphere cone torus mesh object icosphere uvsphere ico uv circle grid curve text suzanne monkey part piece shape box empty""".split())

# How large the largest side of a thing is, by what it's called: from, to, in metres.
SIZES = {"chair": (0.4, 1.6), "armchair": (0.5, 1.7), "stool": (0.25, 1.3), "sofa": (0.9, 4.5), "couch": (0.9, 4.5), "bed": (1.0, 3.0), "desk": (0.6, 3.5),
         "table": (0.3, 5.0), "nightstand": (0.25, 1.2), "wardrobe": (0.9, 4.5), "bookcase": (0.4, 4.5), "bookshelf": (0.4, 4.5), "mug": (0.05, 0.25), "cup": (0.04, 0.3),
         "plate": (0.1, 0.5), "bottle": (0.1, 0.6), "vase": (0.08, 1.2), "book": (0.1, 0.6), "pillow": (0.2, 1.2), "cushion": (0.2, 1.4), "toilet": (0.4, 1.3),
         "bathtub": (0.9, 2.6), "fridge": (0.5, 2.5), "television": (0.3, 2.8), "tv": (0.3, 2.8), "laptop": (0.2, 0.6), "person": (0.8, 2.3), "car": (2.0, 7.0)}
PARTS = set("""leg seat back backrest armrest arm foot base top cushion pillow frame rail slat headboard footboard handle knob drawer door shelf support stretcher apron stand
lamp runner cloth mat set area corner group collection side edge cover""".split())


def moves(o):
    """It's animated, simulated or aimed at something: where it is now says little."""
    while o:
        a = o.animation_data
        if a and (a.action or len(a.drivers) or len(a.nla_tracks)) or o.rigid_body or o.constraints or any(m.type in ("CLOTH", "SOFT_BODY", "FLUID", "ARMATURE", "OCEAN") for m in o.modifiers):
            return True
        o = o.parent
    return False


def near(a, b, reach):
    return (a.low - reach <= b.high).all() and (b.low - reach <= a.high).all()


def touches(a, b):
    """Whether two things meet, or one lies in the other as in a bowl."""
    if not a.part and not b.part and ((a.low >= b.low).all() and (a.high <= b.high).all() or (b.low >= a.low).all() and (b.high <= a.high).all()):
        return True
    if a.bvh.overlap(b.bvh):
        return True
    for x, y in ((a, b), (b, a)):
        p = x.pts[((x.pts >= y.low - NEAR) & (x.pts <= y.high + NEAR)).all(1)]
        for q in p[::max(1, len(p) // 160)]:
            if y.bvh.find_nearest(Vector(q), NEAR + 1e-4)[0] is not None:
                return True
    return False


def under(p, others):
    """What's right under a point, and how far."""
    best = None
    for t in others:
        if t.low[0] - 1e-6 <= p[0] <= t.high[0] + 1e-6 and t.low[1] - 1e-6 <= p[1] <= t.high[1] + 1e-6 and t.low[2] <= p[2] + 0.002:
            hit = t.bvh.ray_cast(Vector((p[0], p[1], p[2] + 0.002)), Vector((0, 0, -1)))
            if hit[0] is not None and (best is None or hit[3] < best[0]):
                best = (hit[3], t)
    return best and (max(best[0] - 0.002, 0.0), best[1])


def stem(name):
    """A name without its number, to know what was made twice and what belongs together."""
    s = re.sub(r"\.\d{3,}$", "", name)
    return re.sub(r"[\s_.-]*\d+$", "", s).strip().lower() or s.lower()


def whose(t):
    """What a thing is a part of: "Chair 2" for "Chair 2 leg.003", or what it hangs on."""
    top = t.o
    while top.parent and top.parent.type != "ARMATURE":
        top = top.parent
    if top is not t.o:
        return top.name
    out = []
    for w in re.split(r"[\s_.-]+", re.sub(r"\.\d{3,}$", "", t.name)):
        if out and words(w) & PARTS:
            break
        out.append(w)
    return " ".join(out).lower() or t.name.lower()


def groups(stand, room, late):
    """What touches what: the things that stand together, each group once, and which of them the room holds (None: that takes too long)."""
    of = list(range(len(stand)))

    def root(i):
        while of[i] != i:
            of[i] = of[of[i]]
            i = of[i]
        return i
    held = set()
    for i, a in enumerate(stand):
        if any(near(a, r, NEAR) and touches(a, r) for r in room):
            held.add(i)
        if late():
            return None
        for j in range(i):
            if root(i) != root(j) and near(a, stand[j], NEAR) and touches(a, stand[j]):
                of[root(i)] = root(j)
    out = {}
    for i in range(len(stand)):
        out.setdefault(root(i), []).append(i)
    return [([stand[i] for i in g], any(i in held for i in g)) for g in out.values()]


def call(g):
    """What a few things are called together, and how many they are."""
    big = max(g, key=lambda t: float(np.prod(np.maximum(t.size, 0.01))))
    return {"name": big.name[:60], "with": len(g) - 1}


def num(x):
    return round(float(x), 3)


def measure(seconds=4.0):
    """What's wrong by all that can be measured: a list of faults, each with the names and the numbers of it."""
    t0 = time.time()
    scene, layer = bpy.context.scene, bpy.context.view_layer
    layer.update()
    every, all_of_it = things(scene, layer)
    out = {"objects": len(every), "faults": [], "lamps": sum(1 for o in rendered(scene, layer) if o.type == "LIGHT"), "camera": bool(scene.camera), "lit": has_light(scene, rendered(scene, layer))}
    if not every:
        return out
    late = lambda: time.time() - t0 > seconds
    faults = out["faults"]
    still = [t for t in every if not moves(t.o) and t.o.instance_type == "NONE" and t.o.visible_camera]
    room, stand = [t for t in still if t.part], [t for t in still if not t.part]
    faults += twice(still, scene)
    indoors = into(every)
    if indoors:
        faults += sizes(stand, room)
    floor = [t for t in room if t.part in ("floor", "room")]
    if all_of_it and floor and not late():
        odd = {t for f in faults if f["kind"] == "size" for t in stand if t.name == f["name"]}
        fell = below(stand, floor, odd)
        faults += fell
        if indoors:
            faults += through(stand, room, odd)
        if not late():
            g = groups(stand, room, late)
            if g is not None:
                faults += floats(g, still, room, scene, odd, late)
                faults += wedged([t for x, held in g if held for t in x], floor, odd, late)
    out["secs"] = round(time.time() - t0, 2)
    return out


def twice(still, scene):
    """Two of nearly the same name and size in the same place: built again after an error, most likely."""
    out, seen = {}, {}
    for t in still:
        seen.setdefault(stem(t.name), []).append((t.name, t.mid, t.size, len(t.pts)))
    for o in scene.objects:
        if o.type == "LIGHT" and not moves(o):
            p = np.array(o.matrix_world.translation, "d")
            seen.setdefault(stem(o.name), []).append((o.name, p, np.full(3, 0.05), 0))
    pairs = []
    for same in seen.values():
        gone = set()
        for i, a in enumerate(same):
            for b in same[i + 1:]:
                if b[0] in gone or a[0] in gone or a[3] != b[3]:
                    continue
                far = max(0.001, 0.015 * float(a[2].max()))
                if (np.abs(a[1] - b[1]) <= far).all() and (np.abs(a[2] - b[2]) <= far).all():
                    gone.add(b[0])
                    pairs.append((b[0], a[0]))
    if pairs:
        out = {"kind": "twice", "name": pairs[0][0][:60], "of": pairs[0][1][:60], "more": [p[0][:60] for p in pairs[1:40]], "count": len(pairs)}
        return [out]
    return []


def sizes(stand, room):
    """What's far too large or small in a room for what it's called, or larger than the room itself."""
    out = []
    floor = max((t for t in room if t.part in ("floor", "room")), key=lambda t: t.size[0] * t.size[1], default=None)
    for t in stand:
        big, said = float(t.size.max()), False
        for w, (least, most) in SIZES.items():
            if w not in t.words or "lamp" in t.words or said:
                continue
            if big > 1.8 * most:
                out.append({"kind": "size", "name": t.name[:60], "size": num(big), "usual": most, "what": w, "way": "large"})
                said = True
            elif big < 0.3 * least and not t.words & PARTS and not any(near(t, x, NEAR) for x in stand if x is not t and whose(x) == whose(t)):
                out.append({"kind": "size", "name": t.name[:60], "size": num(big), "usual": least, "what": w, "way": "small"})
                said = True
        if not said and floor is not None and max(t.size[:2]) > 1.25 * max(floor.size[:2]) and not t.words & (IN_THE_AIR | IN_THE_GROUND):
            out.append({"kind": "size", "name": t.name[:60], "size": num(max(t.size[:2])), "usual": num(max(floor.size[:2])), "what": "room", "way": "large"})
    return out


def top_of_floor(t, floor):
    """How high the floor is under the middle of a thing, seen from its top."""
    best = None
    for f in floor:
        for x, y in ((t.mid[0], t.mid[1]), (t.low[0] + 0.1 * t.size[0], t.low[1] + 0.1 * t.size[1]), (t.high[0] - 0.1 * t.size[0], t.high[1] - 0.1 * t.size[1])):
            hit = f.bvh.ray_cast(Vector((x, y, t.high[2] + 0.001)), Vector((0, 0, -1)))
            if hit[0] is not None and (best is None or hit[0].z > best[0]):
                best = (hit[0].z, f)
    return best


def below(stand, floor, odd):
    """What stands partly under the floor."""
    out = []
    for t in stand:
        if t in odd or t.size[2] < 0.04 or t.words & IN_THE_GROUND:
            continue
        top = top_of_floor(t, floor)
        if top is None:
            continue
        deep, level = top[0] - t.low[2], top[1].part == "room" or top[1].size[2] <= 0.4
        if deep > (max(0.03, 0.06 * t.size[2]) if level else max(0.15, 0.4 * t.size[2])) and t.high[2] > top[0] + 0.02:
            out.append({"kind": "sinks", "name": t.name[:60], "deep": num(deep), "over": top[1].name[:60], "top": num(top[0]), "whose": whose(t)})
    return out


def through(stand, room, odd):
    """What stands partly in a wall: a good part of it, from the side it's on."""
    out = []
    for t in stand:
        if t in odd or t.words & IN_A_WALL or t.size[2] < 0.2 or sorted(t.size)[1] < 0.2 or sorted(t.size)[0] < 0.06:
            continue
        for w in room:
            if w.part != "wall" or not near(t, w, 0) or t.low[2] > w.high[2] - 0.05:
                continue
            a = int(np.argmin(w.size[:2]))
            if w.size[a] > 0.4 or abs(t.mid[a] - w.mid[a]) < 1e-3:
                continue
            side = 1 if t.mid[a] > w.mid[a] else -1
            face = w.high[a] if side > 0 else w.low[a]
            b = 1 - a
            p = t.pts[(t.pts[:, b] >= w.low[b] - 0.01) & (t.pts[:, b] <= w.high[b] + 0.01)]
            if not len(p) or side * (t.mid[a] - face) <= 0:
                continue
            deep = float((face - p[:, a].min()) if side > 0 else (p[:, a].max() - face))
            if deep >= max(0.1, 0.2 * t.size[a]) and t.bvh.overlap(w.bvh):
                out.append({"kind": "wall", "name": t.name[:60], "deep": num(deep), "over": w.name[:60], "way": ("+" if side > 0 else "-") + "xy"[a], "whose": whose(t)})
                break
    return out


def floats(g, still, room, scene, odd, late):
    """What stands on nothing and hangs on nothing."""
    out = []
    lamps = [np.array(o.matrix_world.translation, "d") for o in scene.objects if o.type == "LIGHT"]
    walls = [t for t in room if t.part in ("wall", "ceiling", "room")]
    for things_, held in g:
        if late():
            break
        if held or any(t in odd or t.words & IN_THE_AIR or glows(t.o) or t.o.parent and t.o.parent.type in GEOMETRY and all(t.o.parent is not x.o for x in things_) for t in things_):
            continue  # (what hangs on another thing was put where it is for that)
        low, high = np.min([t.low for t in things_], 0), np.max([t.high for t in things_], 0)
        if any((p >= low - 0.15).all() and (p <= high + 0.15).all() for p in lamps):
            continue
        aside = False
        for w in walls:  # on a wall, or right under the ceiling
            if w.part == "room":
                d = min((low - w.low)[:2].min(), (w.high - high)[:2].min(), w.high[2] - high[2])
                aside = aside or d < 0.15
            else:
                aside = aside or (low - 0.15 <= w.high).all() and (w.low - 0.15 <= high).all()
        if aside:
            continue
        others = [t for t in still if t not in things_]
        pts = np.concatenate([t.pts for t in things_])
        feet = pts[pts[:, 2] <= low[2] + max(0.01, 0.03 * (high[2] - low[2]))]
        feet = list(feet[::max(1, len(feet) // 12)])
        mid = np.mean(feet, 0)
        hits = [h for h in (under(p, others) for p in feet + [mid]) if h]
        if len(hits) * 3 < 2 * len(feet):  # over the edge of what there is
            continue
        gap, over = min(hits, key=lambda h: h[0])
        if gap > NEAR:
            out.append(dict(call(things_), kind="floats", gap=num(gap), over=over.name[:60], low=num(low[2]), whose=whose(max(things_, key=lambda t: float(np.prod(np.maximum(t.size, 0.01)))))))
    return out


def wedged(stand, floor, odd, late):
    """What stands deep in something else, both on the floor: a sofa in a table's legs. A part in its own, a sink in its counter or
    a pillow on its bed are none."""
    all_, of = [], {}
    for t in stand:
        who = whose(t)
        of.setdefault(who, []).append(t)
        if t in odd or t.words & IN_OTHERS or t.words <= NO_NAME or words(who) <= NO_NAME | PARTS or t.size.max() < 0.25 or t.size.min() < 0.015:
            continue
        top = top_of_floor(t, floor)
        if top is not None and t.low[2] <= top[0] + 0.6 and t.closed:
            all_.append((t, who))
    pairs = {}
    for i, (a, who_a) in enumerate(all_):
        for b, who_b in all_[:i]:
            if late() or len(pairs) >= 6:
                break
            key = tuple(sorted((who_a, who_b)))
            if who_a == who_b or key in pairs or min(a.size[2], b.size[2]) < 0.12 or not near(a, b, -0.03) or not a.bvh.overlap(b.bvh):
                continue
            low, high = np.maximum(a.low, b.low), np.minimum(a.high, b.high)
            n = 7
            grid = [low + (high - low) * (np.array((x, y, z)) + 0.5) / n for x in range(n) for y in range(n) for z in range(n)]
            both = [q for q in grid if a.holds(q) and b.holds(q)]
            if len(both) < 20:
                continue
            both = np.array(both)
            cell = (high - low) / n
            wide = both.max(0) - both.min(0) + cell
            x, y, who_x, who_y = (a, b, who_a, who_b) if np.prod(a.size) <= np.prod(b.size) else (b, a, who_b, who_a)
            share = len(both) * float(np.prod(cell)) / max(float(np.prod(x.size)), 1e-9)
            thin = x.size.min() < 0.08
            if thin and share >= 0.35 and wide.max() >= 0.12 or not thin and share >= 0.15 and wide.min() >= 0.08:
                pairs[key] = (x, y, who_x, who_y)
    out = []
    for x, y, who_x, who_y in pairs.values():
        a, b = together(x, of[who_x]), together(y, of[who_y])
        low, high = np.maximum(a[0], b[0]), np.minimum(a[1], b[1])
        k = int(np.argmin((high - low)[:2]))
        way = "+" if (a[0] + a[1])[k] >= (b[0] + b[1])[k] else "-"
        out.append({"kind": "wedged", "name": x.name[:60], "over": y.name[:60], "deep": num((high - low)[k]), "way": way + "xy"[k], "whose": who_x, "in": who_y})
    return out


def together(t, same):
    """The box round a thing and the parts of the same that touch it."""
    low, high, left = t.low.copy(), t.high.copy(), [x for x in same if x is not t]
    for _ in range(3):
        for x in list(left):
            if (x.low - 0.05 <= high).all() and (low - 0.05 <= x.high).all():
                low, high = np.minimum(low, x.low), np.maximum(high, x.high)
                left.remove(x)
    return low, high
