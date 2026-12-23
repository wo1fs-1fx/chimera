"""Starts ComfyUI for Chimera (comfy.go): start.py <ComfyUI's main.py> <its options>.

Chimera holds the other end of standard input for as long as ComfyUI should live. When that closes, because Chimera
stopped it, quit, or died, this ends at once: a ComfyUI nobody uses would keep gigabytes of the computer's memory.
Windows ends it with Chimera by itself (exec_windows.go), and nothing may wait on standard input there: while one read
does, any other question about that pipe waits behind it, and numpy asks one as it's loaded, so ComfyUI would never start.
"""
import os
import runpy
import sys
import threading


def lifeline():
    try:
        while os.read(0, 4096):
            pass
    except OSError:
        pass
    os._exit(0)


if os.name != "nt":
    threading.Thread(target=lifeline, daemon=True).start()
sys.argv = sys.argv[1:]
sys.path[0] = os.path.dirname(os.path.abspath(sys.argv[0]))  # as if main.py had been started itself
runpy.run_path(sys.argv[0], run_name="__main__")
