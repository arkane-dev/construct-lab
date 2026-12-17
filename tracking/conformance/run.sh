#!/usr/bin/env bash
# Conformance: the same client script against our tracking server and a real MLflow server.
#   tracking/conformance/run.sh ours       # ours against expected.json, the real server's output
#   tracking/conformance/run.sh            # refresh expected.json from a real MLflow server, then
#                                          # compare (needs full MLflow: ~600 MB, dev only). Do this
#                                          # for each new mlflow client release.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'kill $(jobs -p) 2>/dev/null || true; rm -rf "$work"' EXIT
export MLFLOW_DISABLE_AGENT_HINT=1
CLIENT="uv run -q --no-project --python 3.12 --with mlflow-skinny --with numpy"

wait_up() { for _ in $(seq 1 120); do curl -sf "$1/health" >/dev/null && return 0; sleep 0.5; done; echo "no server at $1" >&2; return 1; }

(cd "$here/../.." && go build -o "$work/trackingd" ./tracking/cmd/trackingd)
"$work/trackingd" -db "$work/ours.db" -artifacts "$work/ours-art" -addr 127.0.0.1:5197 >"$work/ours.log" 2>&1 &
wait_up http://127.0.0.1:5197
MLFLOW_TRACKING_URI=http://127.0.0.1:5197 $CLIENT python "$here/conformance.py" "$work/ours.json" >/dev/null
cp "$work/ours.json" "$here/ours.json"
if [ "${1:-}" = ours ]; then
  if diff -u "$here/expected.json" "$here/ours.json"; then echo "conformance: identical to expected.json"; exit 0; fi
  echo "conformance: differences above (expected -, ours +)"; exit 1
fi

uv run -q --no-project --python 3.12 --with mlflow mlflow server --backend-store-uri "sqlite:///$work/real.db" \
  --artifacts-destination "$work/real-art" --host 127.0.0.1 --port 5198 >"$work/real.log" 2>&1 &
wait_up http://127.0.0.1:5198
MLFLOW_TRACKING_URI=http://127.0.0.1:5198 $CLIENT python "$here/conformance.py" "$work/real.json" >/dev/null
cp "$work/real.json" "$here/expected.json"
uv run -q --no-project --python 3.12 --with mlflow python -c "import mlflow; print('real MLflow', mlflow.__version__)"
if diff -u "$here/expected.json" "$here/ours.json"; then echo "conformance: identical"; else echo "conformance: differences above (real MLflow -, ours +)"; exit 1; fi
