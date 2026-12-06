#!/usr/bin/env bash
# Installs the room-3d Head into Chimera (copies this folder) and asks Chimera to look at its Heads again.
# On a Mac it also puts chimera_mps_fixes into ComfyUI's custom_nodes ($COMFYUI_DIR, default ~/.local/share/comfyui):
# without it TRELLIS.2 makes no shapes on Apple's GPU (restart ComfyUI after the first install).
set -euo pipefail
src="$(cd "$(dirname "$0")" && pwd)"
if [ -z "${CHIMERA_PLUGINS:-}" ]; then
  if [ "$(uname)" = "Darwin" ]; then CHIMERA_PLUGINS="$HOME/Library/Application Support/Chimera/plugins"; else CHIMERA_PLUGINS="$HOME/.config/Chimera/plugins"; fi
fi
dest="$CHIMERA_PLUGINS/room-3d"
mkdir -p "$dest/blender" "$dest/workflows" "$dest/comfyui/chimera_mps_fixes"
cp "$src"/plugin.json "$src"/run.py "$src"/pipeline.py "$src"/comfy.py "$src"/README.md "$dest/"
cp "$src"/blender/*.py "$dest/blender/"
cp "$src"/workflows/*.json "$dest/workflows/"
cp "$src"/comfyui/start-comfyui-mac.sh "$dest/comfyui/"
cp "$src"/comfyui/chimera_mps_fixes/__init__.py "$dest/comfyui/chimera_mps_fixes/"
echo "Copied to $dest"
if [ "$(uname)" = "Darwin" ]; then
  comfy="${COMFYUI_DIR:-$HOME/.local/share/comfyui}"
  if [ -d "$comfy/custom_nodes" ]; then
    mkdir -p "$comfy/custom_nodes/chimera_mps_fixes"
    if ! cmp -s "$src/comfyui/chimera_mps_fixes/__init__.py" "$comfy/custom_nodes/chimera_mps_fixes/__init__.py"; then
      cp "$src/comfyui/chimera_mps_fixes/__init__.py" "$comfy/custom_nodes/chimera_mps_fixes/"
      echo "Put chimera_mps_fixes into $comfy/custom_nodes: restart ComfyUI to load it."
    fi
  else
    echo "No ComfyUI at $comfy (set COMFYUI_DIR): once it's there, run this again."
  fi
fi
python3 "$dest/run.py" --probe
curl -s -X POST -H 'X-Chimera: 1' http://127.0.0.1:7470/api/tools/rescan >/dev/null && echo "Chimera is looking at its Heads again." || echo "Chimera isn't running; it finds the Head when it starts."
