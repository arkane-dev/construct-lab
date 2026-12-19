#!/bin/sh
# Rebuild reference.json from R. Needs Docker. Run from anywhere.
set -e
cd "$(dirname "$0")"
docker build -q -t rc-stats-r . >/dev/null
docker run --rm -v "$PWD:/out" -w /out rc-stats-r Rscript reference.R
echo "wrote $(pwd)/reference.json"
