#!/bin/bash
# Starts ComfyUI for Chimera's room-3d Head on a Mac with Apple silicon: on 127.0.0.1:8188 (this computer only), on the
# GPU through PyTorch's MPS, the few operations MPS lacks on the processor (PYTORCH_ENABLE_MPS_FALLBACK). install.sh puts
# chimera_mps_fixes into ComfyUI's custom_nodes, so its 3D convolutions run on the processor (MPS gets them wrong on
# macOS 26.2). ComfyUI is in $COMFYUI_DIR (default ~/.local/share/comfyui, with its venv inside); its log is
# comfyui.log there. Extra arguments go to ComfyUI.
dir="${COMFYUI_DIR:-$HOME/.local/share/comfyui}"
cd "$dir" || { echo "No ComfyUI at $dir (set COMFYUI_DIR)"; exit 1; }
export PYTORCH_ENABLE_MPS_FALLBACK=1
exec venv/bin/python main.py --listen 127.0.0.1 --port 8188 "$@" >> comfyui.log 2>&1
