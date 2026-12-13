#!/usr/bin/env bash
# Refresh the checked-in evergreen demo (demo/demo.gif and demo/demo.mp4) from
# a verified stable release. A thin wrapper: all logic lives in build.py.
#
#   bash demo/record.sh               # latest stable release
#   bash demo/record.sh --tag v0.5.0  # one tagged release
#
# The transcript, stills and manifest of the build land in demo/out/ (ignored).

set -euo pipefail

here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
if [[ $# -eq 0 ]]; then
  set -- --latest
fi
exec python3 "$here/build.py" --variant evergreen --out "$here/out" --install "$here" "$@"
