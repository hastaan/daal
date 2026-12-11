#!/usr/bin/env python3
"""staged-pin.py <staged-dir> <tag> <pubkey.pem | --keep-key> <out-dir>

run.sh --mgmt=staged:<dir> (design note 3.14 and 7.5, M-NO-UPGRADE):
a release that is built and signed but NOT uploaded yet, tried on the
rig before anyone uploads it.

The helper pins its relay programs by name, SHA-256 and Ed25519
signature, and the box checks both against the public key the helper
embeds (publisher/deploy/cloudinit/artifacts.go). This script writes a
COPY of that file into <out-dir>, with:

  - PinnedRelayRelease set to <tag>,
  - every pinned artefact's Sha256 and SigHex taken from <staged-dir>
    (<name>.sha256 and <name>.sig.hex, made by tools/release/
    relay-release.sh), after checking that each .sha256 is the file's
    real digest,
  - DaalReleasePubKeyPEM set to <pubkey.pem>, the key that signed the
    staged files (a throwaway key in a scratch folder for a dry run).

With --keep-key in place of the key, DaalReleasePubKeyPEM is left as it
is: run.sh --mgmt=previous:<dir> pins an OLDER release that the real
release key signed (a relay still in the field), and its signatures
must verify against that key, not a throwaway one. Such a folder may be
a plain `gh release download` (the file and its .sig only); the digest
is then taken from the file and the hex from the .sig.

and an overlay.json for `go build -overlay`, so the rig's daal-deploy is
built against the staged release. Nothing in the tree changes. The box
still checks every digest and every signature: a staged file that does
not match, or a signature from another key, stops the box's first boot.
"""
import hashlib
import json
import os
import re
import sys


def main():
    staged, tag, pub, out = sys.argv[1:5]
    keep_key = pub == "--keep-key"
    repo = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
    src = os.path.join(repo, "publisher", "deploy", "cloudinit", "artifacts.go")
    text = open(src).read()

    def sub(pattern, repl, s, want):
        new, n = re.subn(pattern, repl, s, flags=re.S)
        if n != want:
            sys.exit(f"staged-pin: expected {want} match(es) of {pattern!r} in artifacts.go, found {n}")
        return new

    text = sub(r'const PinnedRelayRelease = "[^"]*"', f'const PinnedRelayRelease = "{tag}"', text, 1)
    names = sorted(set(re.findall(r'Name:\s*"([^"]+)"', text)))
    for name in names:
        f = os.path.join(staged, name)
        try:
            body = open(f, "rb").read()
            if keep_key and not os.path.exists(f + ".sha256"):
                # A published release (gh release download) carries only
                # the file and its raw .sig: the .sha256 and .sig.hex are
                # staging-only. Under --keep-key the box still checks the
                # digest and the signature against the real release key.
                want = hashlib.sha256(body).hexdigest()
            else:
                want = open(f + ".sha256").read().split()[0].strip().lower()
            if keep_key and not os.path.exists(f + ".sig.hex"):
                raw = open(f + ".sig", "rb").read()
                if len(raw) != 64:
                    sys.exit(f"staged-pin: {name}: .sig is not an Ed25519 signature")
                sig = raw.hex()
            else:
                sig = open(f + ".sig.hex").read().strip().lower()
        except OSError as e:
            sys.exit(f"staged-pin: {name}: {e}")
        if hashlib.sha256(body).hexdigest() != want:
            sys.exit(f"staged-pin: {name}: its .sha256 does not match the file")
        if not re.fullmatch(r"[0-9a-f]{128}", sig):
            sys.exit(f"staged-pin: {name}: .sig.hex is not an Ed25519 signature")
        block = r'(Name:\s*"' + re.escape(name) + r'",.*?Sha256:\s*)"[0-9a-f]+"(,\s*SigHex:\s*)"[0-9a-f]+"'
        n = len(re.findall(block, text, flags=re.S))
        text = sub(block, r'\g<1>"' + want + r'"\g<2>"' + sig + '"', text, n)
    if pub != "--keep-key":
        pem = open(pub).read().strip()
        if not pem.startswith("-----BEGIN PUBLIC KEY-----"):
            sys.exit("staged-pin: the public key is not a PEM PUBLIC KEY")
        text = sub(r"const DaalReleasePubKeyPEM = `[^`]*`", "const DaalReleasePubKeyPEM = `" + pem + "`", text, 1)

    os.makedirs(out, exist_ok=True)
    dst = os.path.join(out, "artifacts.go")
    open(dst, "w").write(text)
    json.dump({"Replace": {src: dst}}, open(os.path.join(out, "overlay.json"), "w"))
    print(f"staged-pin: {tag}: {', '.join(names)} pinned from {staged}")


if __name__ == "__main__":
    main()
