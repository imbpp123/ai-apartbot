#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 || ! "${1-}" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf 'Expected a stable release tag: vX.Y.Z\n' >&2
  exit 1
fi
