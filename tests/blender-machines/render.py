"""Renders a model's build(k) file with kit.py, inside a macOS sandbox: no network, no home or
volumes to read, writes only in its own run folder, no other programs.

    python3 render.py <build.py> <out.png> [<run folder>] [<view JSON>]      # prints the info as JSON

The view is kit.py's: {"site": true, "az": 100} for the job site, seen from the side.

The run folder must be outside /Users and /Volumes (Blender's GPU kernels need a path the
sandbox can resolve); kernels are cached in macOS's per-user cache folder."""
import json, os, shutil, subprocess, sys, tempfile

HERE = os.path.dirname(os.path.abspath(__file__))
BLENDER = os.environ.get("BLENDER", "/Applications/Blender.app/Contents/MacOS/Blender")


def render(build_path, out, base=None, timeout=420, view=None):
    run = os.path.realpath(tempfile.mkdtemp(prefix="machine-", dir=base))
    for name in ("kit.py", "backdrop.py"):
        shutil.copy(os.path.join(HERE, name), run)
    shutil.copy(build_path, os.path.join(run, "build.py"))
    for d in ("home", "tmp"):
        os.makedirs(os.path.join(run, d))
    cache = subprocess.run(["/usr/bin/getconf", "DARWIN_USER_CACHE_DIR"], capture_output=True, text=True).stdout.strip() or "/private/var/tmp/"
    kernels = os.path.realpath(os.path.join(cache, "chimera-blender-kernels"))
    os.makedirs(kernels, exist_ok=True)
    q = lambda p: '"%s"' % p.replace('"', '\\"')
    profile = "\n".join([
        "(version 1)", "(allow default)", "(deny network*)",
        '(deny file-read* (subpath "/Users") (subpath "/Volumes"))',
        "(allow file-read* (subpath %s))" % q(run),
        "(deny file-write*)",
        # Metal also writes its own compiler cache under the temporary folders (as Chimera's sandbox allows).
        '(allow file-write* (subpath %s) (subpath "/private/var/folders") (literal "/dev/null"))' % q(run),
        "(deny process-fork)", "(deny process-exec*)", "(allow process-exec (literal %s))" % q(BLENDER),
    ])
    env = {"HOME": os.path.join(run, "home"), "TMPDIR": os.path.join(run, "tmp") + "/", "XDG_CACHE_HOME": kernels, "PATH": "/usr/bin:/bin"}
    cmd = ["/usr/bin/sandbox-exec", "-p", profile, BLENDER, "-b", "--factory-startup", "--python-exit-code", "1",
           "--python", os.path.join(run, "kit.py"), "--", os.path.join(run, "build.py"), os.path.join(run, "out.png"), os.path.join(run, "info.json")]
    if view:
        cmd.append(json.dumps(view))
    for attempt in (1, 2):
        try:
            p = subprocess.run(cmd, capture_output=True, text=True, env=env, cwd=run, timeout=timeout)
            log = p.stdout + p.stderr
        except subprocess.TimeoutExpired as e:
            log = "timed out after %d s\n%s" % (timeout, (e.stdout or "")[-2000:] if isinstance(e.stdout, str) else "")
        try:
            with open(os.path.join(run, "info.json")) as f:
                info = json.load(f)
        except (OSError, ValueError):
            info = {"ok": False, "error": "Blender stopped before finishing: " + "\n".join(log.strip().splitlines()[-6:])}
        # Blender's GPU crashes now and then under the sandbox, sometimes without a trace;
        # a second go works.
        if attempt == 2 or not info.get("error", "").startswith("Blender stopped") or log.startswith("timed out"):
            break
    if info.get("ok") and os.path.exists(os.path.join(run, "out.png")):
        shutil.copy(os.path.join(run, "out.png"), out)
    else:
        info["ok"] = False
        with open(out + ".log", "w") as f:
            f.write(log)
    shutil.rmtree(run, ignore_errors=True)
    return info


if __name__ == "__main__":
    print(json.dumps(render(sys.argv[1], os.path.abspath(sys.argv[2]), sys.argv[3] if len(sys.argv) > 3 else None,
                            view=json.loads(sys.argv[4]) if len(sys.argv) > 4 else None)))
