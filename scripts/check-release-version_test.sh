#!/usr/bin/env bash
set -euo pipefail

validator="$(dirname "$0")/check-release-version.sh"

for tag in v0.0.0 v0.1.2 v1.0.0 v12.34.567; do
  bash "$validator" "$tag"
done

for tag in '' 1.2.3 v1.2 v1.2.3.4 v01.2.3 v1.02.3 v1.2.03 v1.2.3-rc.1 v1.2.3+build latest 'v1.2.3;exit 0' '$(exit 0)' ' v1.2.3' 'v1.2.3 ' $'v1.2.3\n' $'bad\nv1.2.3'; do
  if bash "$validator" "$tag" >/dev/null 2>&1; then
    printf 'Invalid release tag was accepted: %q\n' "$tag" >&2
    exit 1
  fi
done

if bash "$validator" >/dev/null 2>&1; then
  printf 'Missing release tag was accepted.\n' >&2
  exit 1
fi

if bash "$validator" v1.2.3 extra >/dev/null 2>&1; then
  printf 'Extra arguments were accepted.\n' >&2
  exit 1
fi
