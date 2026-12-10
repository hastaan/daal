#!/usr/bin/env python3
"""old-template.py <out-dir>

run.sh --old-template (review finding RR-R1): a box set up the way every
relay in the field was set up before wave 3, with no site name.

This tree's helper draws a site name for every build
(publisher/deploy/cli/cli.go, sni.NewSiteName). This script writes a
COPY of cli.go into <out-dir> with one line added right after the draw:
the name is thrown away. The first-boot template
(publisher/deploy/cloudinit/v2.yaml.tmpl) then does what it did before
wave 3: no /etc/daal/site-name, and a data-plane certificate that names
the address and the cover host. The record holds no site_name.

It adds the copy to <out-dir>/overlay.json for `go build -overlay`,
next to whatever is there already (staged-pin.py's artifacts.go for a
previous release), so one daal-deploy.provision carries both. Nothing in
the tree changes.

The draw must be found exactly once, or the script stops: a helper that
draws the name some other way must not quietly build a box WITH one and
call it old.
"""
import json
import os
import re
import sys

DRAW = re.compile(
    r'(\n\tsiteName, err := sni\.NewSiteName\(rand\.Reader\)\n'
    r'\tif err != nil \{\n[^\n]*\n\t\treturn 1\n\t\}\n)'
)
ADDED = '\tsiteName = "" // worldbox --old-template: a relay set up before wave 3 has no site name\n'


def patch(text):
    new, n = DRAW.subn(lambda m: m.group(1) + ADDED, text)
    if n != 1:
        sys.exit(f"old-template: expected the site name draw once in cli.go, found it {n} times")
    return new


def main():
    if len(sys.argv) != 2:
        sys.exit("usage: old-template.py <out-dir>")
    out = sys.argv[1]
    repo = os.path.abspath(os.path.join(os.path.dirname(__file__), "..", ".."))
    src = os.path.join(repo, "publisher", "deploy", "cli", "cli.go")
    text = patch(open(src).read())
    os.makedirs(out, exist_ok=True)
    dst = os.path.join(out, "cli.go")
    open(dst, "w").write(text)
    ov = os.path.join(out, "overlay.json")
    doc = {"Replace": {}}
    if os.path.exists(ov):
        doc = json.load(open(ov))
    doc.setdefault("Replace", {})[src] = dst
    json.dump(doc, open(ov, "w"))
    print("old-template: the provisioning helper draws no site name")


if __name__ == "__main__":
    main()
