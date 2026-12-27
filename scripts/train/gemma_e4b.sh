#!/usr/bin/env bash
# A LoRA for the Gemma 4 E4B base, run ON a GPU box (24 GB is enough for E4B; 48 GB for texts up to 16K tokens):
#   nohup bash scripts/train/gemma_e4b.sh RUN TRAIN.jsonl[.gz] [VAL.jsonl[.gz]] > train.log 2>&1 < /dev/null &
# TRAIN holds one question per line: {"state", "question", "target"} (docs/finetune.md); the released Qwen adapter was
# trained on runs/jev_all/train.jsonl.gz (scripts/train/jev_soft_targets.py), which works here unchanged.
# Steps:
#   1. preflight: the bare base on data/ova/eval.jsonl (the 398 questions with every option listed, as `cvs-d1 serve`
#      sends them) must reproduce reports/competitors/eval_local: 86.9%, at least 84.9% here. A wrong chat template,
#      tokenizer or readout shows at this step, before any GPU hour is spent on training
#   2. cvs-d1 finetune --base gemma-4-e4b: a new LoRA r64 on the attention projections -> runs/RUN
#   3. the same 398 questions for the best and the last checkpoint -> reports/RUN[_last]/eval
# TRAIN should list the options in each question too (cvs_d1.core.options.with_option_lists), since the server does.
# Needs HF_TOKEN of an account that accepted the Gemma licence. Nothing here calls a paid API.
set -uo pipefail
RUN=${1:?run name}; TRAIN=${2:?training JSONL}; VAL=${3:-}
BASE=gemma-4-e4b
mkdir -p runs reports
export PATH="$HOME/.local/bin:$PATH" PYTHONUNBUFFERED=1 PYTORCH_CUDA_ALLOC_CONF=expandable_segments:True
log() { echo "[$(date +%H:%M:%S)] $RUN: $*"; }
command -v uv > /dev/null || curl -LsSf https://astral.sh/uv/install.sh | sh
nvidia-smi --query-gpu=name,memory.total --format=csv,noheader
uv sync --quiet --extra gpu && log "env ready"
PY=.venv/bin/python

EVAL=data/ova/eval.jsonl
log "preflight: bare $BASE on $EVAL"
$PY -m cvs_d1.cli eval --base $BASE --data $EVAL --out runs/preflight_gemma > runs/preflight_gemma.log 2>&1 \
  || { log "PREFLIGHT FAILED"; tail -30 runs/preflight_gemma.log; exit 1; }
$PY - runs/preflight_gemma/report.json <<'EOF' || { log "PREFLIGHT MISMATCH: not training"; exit 1; }
import json, sys
preds = json.load(open(sys.argv[1]))["predictions"]
acc = 100 * sum(p["correct"] for p in preds) / len(preds)
print(f"preflight: {len(preds)} questions, {acc:.1f}% correct (recorded: see reports/competitors/eval_local/README.md)")
sys.exit(not 84.9 <= acc <= 100)
EOF

log "train"
$PY -m cvs_d1.cli finetune --base $BASE --data "$TRAIN" ${VAL:+--val "$VAL"} --lr 2e-4 --soft-weight 0.5 \
  --max-length 8192 --batch-tokens 8192 --grad-accum 2 --out runs/$RUN > runs/$RUN.log 2>&1 || { log "TRAIN FAILED"; tail -30 runs/$RUN.log; exit 1; }

for ad in adapter adapter_last; do
  [[ $ad == adapter_last ]] && cmp -s runs/$RUN/adapter/adapter_model.safetensors runs/$RUN/adapter_last/adapter_model.safetensors && continue
  R=reports/$RUN${ad#adapter}
  $PY -m cvs_d1.cli eval --adapter runs/$RUN/$ad --data $EVAL --out $R/eval > /dev/null 2>> runs/$RUN.eval.log \
    && log "EVAL $R/eval done" || log "EVAL $R/eval FAILED"
done
log "ALL DONE: serve with  cvs-d1 serve --adapter runs/$RUN/adapter   (or mount it at /adapter in deploy/Dockerfile.gemma)"
