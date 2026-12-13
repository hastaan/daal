#!/usr/bin/env bash
# tools/check-vendored-crates.sh — the patched Rust crates under
# client-shell/tauri/vendor/ are still in use and still exactly what their
# PATCHES.md says.
#
# Why. Wave 11 (lane D) patches wry and tao through [patch.crates-io] in
# client-shell/tauri/src-tauri/Cargo.toml. If a Tauri update moves either
# crate to another version, cargo ignores the patch with only a "patch was
# not used" warning, and the fixes (a relaunched activity's page, a thread
# and two fds per re-created activity) are silently gone. And the vendored
# code must stay a crates.io copy plus the listed hunks (supply chain).
#
# For each client-shell/tauri/vendor/<name>-<version>/ it fails when:
#   - src-tauri/Cargo.lock has no <name> <version> entry without a
#     `source` line (that is, the patch is not the one in use);
#   - src-tauri/Cargo.toml's [patch.crates-io] does not point at it;
#   - (when ~/.cargo/registry/cache holds the .crate) the .crate's sha256
#     is not the one PATCHES.md names, or the diff from the .crate to this
#     copy differs from the diff kept in PATCHES.md.
# Light: no compile. Usage: tools/check-vendored-crates.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VENDOR="$ROOT/client-shell/tauri/vendor"
LOCK="$ROOT/client-shell/tauri/src-tauri/Cargo.lock"
MANIFEST="$ROOT/client-shell/tauri/src-tauri/Cargo.toml"
CACHE="${CARGO_HOME:-$HOME/.cargo}/registry/cache"

fail=0
bad() { echo "check-vendored-crates: $*" >&2; fail=1; }

[[ -d "$VENDOR" ]] || { echo "check-vendored-crates: no vendored crates"; exit 0; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

for dir in "$VENDOR"/*/; do
  dir="${dir%/}"
  base="$(basename "$dir")"
  toml="$dir/Cargo.toml"
  [[ -f "$toml" ]] || { bad "$base: no Cargo.toml"; continue; }
  # The normalized Cargo.toml of a published crate: [package] comes first.
  name="$(awk '/^\[package\]/{p=1;next} /^\[/{p=0} p && /^name = /{gsub(/"/,"",$3); print $3; exit}' "$toml")"
  version="$(awk '/^\[package\]/{p=1;next} /^\[/{p=0} p && /^version = /{gsub(/"/,"",$3); print $3; exit}' "$toml")"
  if [[ "$base" != "$name-$version" ]]; then
    bad "$base: Cargo.toml says $name $version"
    continue
  fi
  [[ -f "$dir/PATCHES.md" ]] || bad "$base: no PATCHES.md"

  # 1. The lock uses this copy: name + version with no source line.
  entry="$(awk -v RS= -v n="$name" -v v="$version" '
    index($0, "\nname = \"" n "\"\n") && index($0, "\nversion = \"" v "\"\n") { print; exit }' "$LOCK")"
  if [[ -z "$entry" ]]; then
    bad "$base: Cargo.lock has no $name $version (a dependency moved off it; re-vendor)"
  elif grep -q '^source = ' <<<"$entry"; then
    bad "$base: Cargo.lock takes $name $version from a registry, not this copy"
  fi

  # 2. The manifest's patch points here.
  if ! grep -Eq "^$name = \{ path = \"\.\./vendor/$base\" \}" "$MANIFEST"; then
    bad "$base: $MANIFEST [patch.crates-io] does not point at ../vendor/$base"
  fi

  # 3. The copy is the .crate plus exactly the diff PATCHES.md keeps.
  crate="$(ls "$CACHE"/*/"$base.crate" 2>/dev/null | head -1 || true)"
  if [[ -z "$crate" ]]; then
    echo "check-vendored-crates: $base: no $base.crate in $CACHE; source check skipped"
    continue
  fi
  sum="$(sha256sum "$crate" | cut -d' ' -f1)"
  grep -q "$sum" "$dir/PATCHES.md" || bad "$base: the .crate's sha256 $sum is not the one PATCHES.md names"
  mkdir -p "$work/$base"
  tar -xzf "$crate" -C "$work/$base"
  ln -s "$work/$base/$base" "$work/$base/registry"
  ln -s "$dir" "$work/$base/vendored"
  (cd "$work/$base" && diff -ru -x PATCHES.md -x .cargo-ok registry/ vendored/ \
     | sed -E 's/^(---|\+\+\+) ([^\t]+)\t.*$/\1 \2/') > "$work/$base.now" || true
  # The kept diff: the last ```diff block of PATCHES.md.
  awk '/^```diff$/{p=1; out=""; next} /^```$/{if(p){p=0; keep=out}; next} p{out = out $0 "\n"} END{printf "%s", keep}' \
    "$dir/PATCHES.md" > "$work/$base.kept"
  if ! cmp -s "$work/$base.now" "$work/$base.kept"; then
    bad "$base: the copy differs from the .crate by more (or less) than PATCHES.md lists:"
    diff "$work/$base.kept" "$work/$base.now" | head -40 >&2 || true
  fi
done

if [[ $fail -eq 0 ]]; then
  echo "check-vendored-crates: OK ($(ls -d "$VENDOR"/*/ | wc -l) crates)"
fi
exit $fail
