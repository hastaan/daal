#!/usr/bin/env bash
# Makes an Ed25519 release key pair in the folder given:
#
#   tools/release/keygen.sh DIR      # writes DIR/release.key and DIR/release.pub
#
# DIR must be outside this project folder: the release key never lives in
# the tree (moved out 2026-12-04). For a throwaway test key, give a
# scratch folder and pass DIR/release.key through DAAL_RELEASE_KEY.
#
# The real key's public half is cloudinit.DaalReleasePubKeyPEM; a new
# real key would orphan every file ever signed. This script never
# replaces a key that is there.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
if [[ $# -ne 1 ]]; then
  echo "usage: $0 DIR   (a folder outside $ROOT)" >&2
  exit 2
fi
KEY_DIR="$(realpath -m "$1")"
case "$KEY_DIR/" in
  "$(realpath "$ROOT")/"*) echo "refusing to make a key inside the project folder: $KEY_DIR" >&2; exit 1 ;;
esac
mkdir -p "$KEY_DIR"
KEY="$KEY_DIR/release.key"
PUB="$KEY_DIR/release.pub"

chmod 700 "$KEY_DIR"
umask 077

if [[ -e "$KEY" ]]; then
  echo "release key already exists: $KEY" >&2
else
  openssl genpkey -algorithm ed25519 -out "$KEY"
fi

openssl pkey -in "$KEY" -pubout -out "$PUB" >/dev/null 2>&1

echo "public key PEM:"
cat "$PUB"
echo
echo "public key DER sha256:"
openssl pkey -pubin -in "$PUB" -outform DER 2>/dev/null | sha256sum | awk '{print $1}'
