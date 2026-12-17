#!/usr/bin/env bash
# tools/check-cli-linkage.sh: the `daal` command links no window library
# (desktop packaging spec M2.2): it runs on a server with no GTK, WebKit
# or GUI stack, and `daal run` is how Daal runs there.
#
#   tools/check-cli-linkage.sh [path/to/daal]
#
# Default path: client-shell/tauri/target/release/daal. Fails when
# `readelf -d` lists a NEEDED library matching
# gtk|webkit|soup|javascriptcore|gdk|cairo|pango, or when the file is not
# a dynamic ELF readelf can read.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
bin="${1:-$ROOT/client-shell/tauri/target/release/daal}"

[ -f "$bin" ] || { echo "check-cli-linkage: no file $bin (build it: cargo build --release -p daal-cli)" >&2; exit 1; }
needed="$(readelf -d "$bin" 2>/dev/null | awk '/\(NEEDED\)/ {gsub(/[\[\]]/, "", $NF); print $NF}')" \
  || { echo "check-cli-linkage: readelf could not read $bin" >&2; exit 1; }
[ -n "$needed" ] || { echo "check-cli-linkage: $bin lists no NEEDED libraries (not a dynamic ELF?)" >&2; exit 1; }
bad="$(printf '%s\n' "$needed" | grep -Ei 'gtk|webkit|soup|javascriptcore|gdk|cairo|pango' || true)"
if [ -n "$bad" ]; then
  echo "check-cli-linkage: $(basename "$bin") links a window library:" >&2
  printf '  %s\n' $bad >&2
  exit 1
fi
echo "check-cli-linkage: $(basename "$bin") links only: $(printf '%s ' $needed)"
