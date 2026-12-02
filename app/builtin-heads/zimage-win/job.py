#!/usr/bin/env python3
r"""One Z-Image Turbo job, run by run.py with the tool's own Python (its venv):

    venv\Scripts\python.exe job.py   < {"model", "prompt", "width", "height", "steps", "seeds",
                                        "image", "strength", "work", "slug"}

Its own messages go to stdout, one JSON object per line: {"stage"}, {"step": [k, n, picture]},
{"saved", "seed"}, then {"done": true} or {"error", "oom"}. Whatever the libraries print goes to
stderr, which run.py keeps as the log. The model loads from its folder (no downloads); on an
NVIDIA card the pipeline's parts take turns on it (model CPU offload), so the 12 GB transformer and
the 8 GB text encoder fit a 16 GB card. Elsewhere (a test on a Mac) it runs on MPS or the CPU."""
import json, os, sys, traceback

ev = os.fdopen(os.dup(1), "w", buffering=1)  # the events keep the real stdout...
os.dup2(2, 1)  # ...and anything printed after this goes to stderr
sys.stdout = sys.stderr


def send(**kw):
    ev.write(json.dumps(kw) + "\n")
    ev.flush()


def main():
    job = json.load(sys.stdin)
    send(stage="load")
    import torch
    from diffusers import ZImageImg2ImgPipeline, ZImagePipeline

    if torch.cuda.is_available():
        dev = "cuda"
    elif getattr(torch.backends, "mps", None) is not None and torch.backends.mps.is_available():
        dev = "mps"
    else:
        dev = "cpu"
    dtype = torch.float32 if dev == "cpu" else torch.bfloat16
    source = None
    if job.get("image"):
        from PIL import Image

        source = Image.open(job["image"]).convert("RGB")
    cls = ZImageImg2ImgPipeline if source is not None else ZImagePipeline
    pipe = cls.from_pretrained(job["model"], torch_dtype=dtype, local_files_only=True)
    if dev == "cuda":
        pipe.enable_model_cpu_offload()
    else:
        pipe.to(dev)
    pipe.set_progress_bar_config(disable=True)
    steps = int(job["steps"])
    for i, seed in enumerate(job["seeds"]):
        def on_step(_pipe, step, _t, kwargs, i=i):
            send(step=[step + 1, steps, i])
            return kwargs

        args = dict(prompt=job["prompt"], height=int(job["height"]), width=int(job["width"]), num_inference_steps=steps,
                    guidance_scale=0.0, generator=torch.Generator(device="cpu").manual_seed(int(seed)), callback_on_step_end=on_step)
        if source is not None:
            args.update(image=source, strength=float(job["strength"]))
        image = pipe(**args).images[0]
        path = os.path.join(job["work"], "%s_seed_%d.png" % (job["slug"], int(seed)))
        image.save(path)
        send(saved=path, seed=int(seed))
    send(done=True)
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except Exception as e:  # noqa: BLE001 — every failure is said back to run.py
        traceback.print_exc()
        text = str(e)
        send(error="%s: %s" % (type(e).__name__, text[:400]), oom="out of memory" in text.lower() or type(e).__name__ == "OutOfMemoryError")
        sys.exit(1)
