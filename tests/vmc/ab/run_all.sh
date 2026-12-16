#!/bin/sh
# The regression A/B, again: the runs (until STOP, default 07:30), then the tables.
#   sh run_all.sh                         # 8 runs a machine, arms A B B2 C
#   RUNS=2 ARMS=A,B STOP=23:59 sh run_all.sh
#   VMC_AB_DIR=/a/folder VMC_AB_CHIMERA=/path/to/chimera sh run_all.sh
# Needs Ollama with qwen3.8:27b, Blender 5.2 (BLENDER, default /Applications/Blender 3.app), and a chimera
# build with `chimera vmc` (copy it to a fresh path first: macOS kills a signed binary overwritten in place).
set -e
cd "$(dirname "$0")"
python3 schedule.py --runs "${RUNS:-8}" --stop "${STOP:-07:30}" --arms "${ARMS:-A,B,B2,C}"
python3 score.py --json "${VMC_AB_DIR:-/tmp/chimera-vmc/ab}/results.json" \
                 --md "${VMC_AB_DIR:-/tmp/chimera-vmc/ab}/tables.md"
python3 ab.py unload
