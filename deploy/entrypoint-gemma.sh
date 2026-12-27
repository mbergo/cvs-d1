#!/usr/bin/env bash
# Starts `cvs-d1 serve` on the Gemma 4 E4B base. PORT is honoured (Cloud Run sets it). /adapter, when mounted, is served.
set -euo pipefail
if [[ -z "${CVS_D1_API_KEYS:-}" && "${CVS_D1_ALLOW_OPEN:-0}" != 1 ]]; then
  echo "refusing to start: CVS_D1_API_KEYS is empty, so the API would answer anyone. Set it, or CVS_D1_ALLOW_OPEN=1 on a private network." >&2
  exit 64
fi
args=(--host 0.0.0.0 --port "${PORT:-8000}")
if [[ -f /adapter/adapter_config.json ]]; then
  args+=(--adapter /adapter)   # the base is read from the adapter's own config
else
  args+=(--base gemma-4-e4b)   # bare base, zero-shot
fi
exec uv run --no-sync cvs-d1 serve "${args[@]}" "$@"
