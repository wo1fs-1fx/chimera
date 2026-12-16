#!/bin/sh
# The whole perception study, from nothing: render, compose, plan, ask each model in turn (one loaded
# at a time, each let go after), score. ask.py waits while anyone else uses Ollama or Chimera.
set -e
cd "$(dirname "$0")"
[ "$1" = "--skip-render" ] || python3 make_study.py
DIR="${VMC_PERCEPTION_DIR:-/tmp/chimera-vmc/perception}"
[ -f "$DIR/run.json" ] || python3 ask.py plan
for m in qwen4-uncensored:q8 qwen3.8:27b gemma4:12b-it-q4_K_M; do
  python3 ask.py run --model "$m"
  python3 ask.py unload --model "$m"
done
python3 ask.py status
python3 repeat.py      # 15 more calls: the same five tasks again, for reproducibility
python3 score.py
python3 details.py
