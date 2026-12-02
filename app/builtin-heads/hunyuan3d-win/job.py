#!/usr/bin/env python3
r"""One Hunyuan3D 2.1 shape job, run by run.py with the tool's own Python (its venv):

    venv\Scripts\python.exe job.py   < {"input", "work", "repo", "weights", "u2net", "octree",
                                        "steps", "guidance", "seed", "remove_bg"}

Its own messages go to stdout, one JSON object per line: {"stage"}, then {"done": {"glb", "faces",
"seconds"}} or {"error", "oom"?, "bad_input"?}. What the libraries print goes to stderr (run.py
keeps it as the log, and reads the diffusion's progress bar from it). It does what the Mac Head's
job.py does for an untextured shape, with Tencent's code as it is (CUDA needs none of the Mac
port's patches): cut the object out with rembg, centre it on a square, build the shape, export a GLB.
Without a CUDA card (a test on a Mac) it runs on the CPU."""
import gc, json, os, sys, time, traceback

ev = os.fdopen(os.dup(1), "w", buffering=1)  # the events keep the real stdout...
os.dup2(2, 1)  # ...and anything printed after this goes to stderr
sys.stdout = sys.stderr


def send(**kw):
    ev.write(json.dumps(kw) + "\n")
    ev.flush()


def main():
    job = json.load(sys.stdin)
    t0 = time.time()
    repo = job["repo"]
    sys.path[:0] = [repo, os.path.join(repo, "hy3dshape")]
    send(stage="load")
    import torch
    import trimesh
    from PIL import Image

    dev = "cuda" if torch.cuda.is_available() else "cpu"
    dtype = torch.float16 if dev == "cuda" else torch.float32
    try:
        image = Image.open(job["input"])
        image.load()
    except Exception as e:
        send(error="That file isn't a picture Hunyuan3D can read (%s)." % type(e).__name__, bad_input=True)
        return 2
    image = image.convert("RGBA")
    if job.get("remove_bg", True):
        send(stage="cutout")
        os.environ.setdefault("U2NET_HOME", job["u2net"])
        from rembg import new_session, remove

        image = remove(image, session=new_session("u2net"))
    # centred on a square, 512 px, as the Mac Head and the port's gradio_app do
    w, h = image.size
    side = max(w, h)
    canvas = Image.new("RGBA", (side, side), (0, 0, 0, 0))
    canvas.paste(image, ((side - w) // 2, (side - h) // 2), image)
    image = canvas.resize((512, 512), Image.LANCZOS)
    if image.getchannel("A").getbbox() is None:
        send(error="Nothing was left after cutting out the background: use a picture with one clear object in it.", bad_input=True)
        return 2

    send(stage="shape")
    from hy3dshape.pipelines import Hunyuan3DDiTFlowMatchingPipeline

    pipe = Hunyuan3DDiTFlowMatchingPipeline.from_pretrained(job["weights"], subfolder="hunyuan3d-dit-v2-1",
                                                            use_safetensors=False, variant="fp16", device=dev, dtype=dtype)
    try:
        pipe.to(dev)  # upstream's .to() returns None: called for its side effect only
    except Exception:
        for attr in ("model", "vae", "conditioner"):
            obj = getattr(pipe, attr, None)
            if obj is not None and hasattr(obj, "to"):
                obj.to(dev)
    with torch.inference_mode():
        result = pipe(image=image, num_inference_steps=int(job["steps"]), guidance_scale=float(job["guidance"]),
                      octree_resolution=int(job["octree"]), generator=torch.Generator(device="cpu").manual_seed(int(job["seed"])))
    mesh = result[0] if isinstance(result, (list, tuple)) else result
    if not isinstance(mesh, trimesh.Trimesh):
        mesh = getattr(mesh, "mesh", mesh)
    faces = int(len(mesh.faces))
    if faces == 0:
        send(error="Hunyuan3D made an empty shape from this picture.")
        return 1
    glb = os.path.join(job["work"], "mesh.glb")
    mesh.export(glb)
    del pipe, result
    gc.collect()
    if dev == "cuda":
        torch.cuda.empty_cache()
    send(done={"glb": glb, "faces": faces, "seconds": round(time.time() - t0, 1)})
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as e:  # noqa: BLE001 — every failure is said back to run.py
        traceback.print_exc()
        text = str(e)
        send(error="%s: %s" % (type(e).__name__, text[:400]), oom="out of memory" in text.lower() or type(e).__name__ == "OutOfMemoryError")
        sys.exit(1)
