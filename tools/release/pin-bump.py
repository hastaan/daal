#!/usr/bin/env python3
"""Move the relay pins in this tree: to a new release, to a new
repository, or to a second download host.

    python3 tools/release/pin-bump.py --tag relay-v1.7.0     # a staged release (steps 1-4 of README.md "The pin bump")
    python3 tools/release/pin-bump.py --repo OWNER/NAME      # the repository moved (no new tag)
    python3 tools/release/pin-bump.py --second-host 'https://HOST/PATH/{tag}/{file}'
    python3 tools/release/pin-bump.py --github-for-now \
        --second-host 'https://github.com/OTHER/REPO/releases/download/{tag}/{file}'

The three can be given together. It edits files; it uploads nothing,
commits nothing and runs no test. Every edit is asserted: if the tree is
not in the shape this script expects it stops before writing anything.
Read `git diff` afterwards, then do the steps it prints.

What it edits, in publisher/deploy/cloudinit/artifacts.go:

  * --tag: the Sha256 and SigHex of every pinned artefact, from the
    staged .sha256 and .sig.hex files, and PinnedRelayRelease. The staged
    files must verify against DaalReleasePubKeyPEM (a file signed with a
    test key would be refused by every relay). Also every other file that
    names the pinned tag or its staging folder (TAGGED below). The places
    that name the release before it (PREVIOUS below: CI's
    PREVIOUS_RELEASE, the rig's previous.* default) get the outgoing tag.
  * --repo: ReleaseRepo. A repository the GitHub SecondHost already
    names is refused unless --second-host moves SecondHost in the same
    run (the old repository with --github-for-now, or a host off GitHub).
  * --second-host: SecondHost. It must be https, have {tag} and {file},
    and not be on GitHub: it is there for the day the GitHub repository
    is gone. With --github-for-now (a stopgap the owner chose on
    2026-12-10) it may be the release address of ANOTHER GitHub
    repository than ReleaseRepo; SecondHostIsGitHub then says so, and
    the protection against losing GitHub itself is not there.

The download addresses themselves are built by mirrorsFor() from these
constants, so they move with them. A new repository or a second host
needs no new tag (the bytes and their signatures stay the same), but
like a tag bump it changes the first-boot file: re-pin the golden and
rebuild everything that embeds the pins.
"""
import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
from urllib.parse import urlsplit

DEFAULT_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
ARTIFACTS = "publisher/deploy/cloudinit/artifacts.go"
NAMES = (
    "sing-box-1.13.12-linux-amd64",
    "daal-relay-health-0.1.0-linux-amd64",
    "daal-relay-mgmt-0.1.0-linux-amd64",
)
# Rig entries that say "fixed in the tree, not on a released relay"
# (box=pinned) and that this release fixes. Set them before a --tag run.
RELEASED_FINDINGS = ()
# Files that name the tag / staging directory of the PINNED artefacts.
TAGGED = [
    "daal",
    "test-rigs/worldbox/run.sh",
    "test-rigs/worldbox/driver/run.go",
    "test-rigs/worldbox/README.md",
    "test-rigs/worldbox/repro/int2-naive-alpn-race.sh",
    "cmd/daal-relay-mgmt/singbox_mux_test.go",
    "publisher/deploy/cloudinit/template_test.go",
    "publisher/deploy/providers/hetzner/cover_sni_singbox_test.go",
    ".github/workflows/gate.yml",
]
# Mentions of a tag in TAGGED files that are history, not the name of
# the pinned tag: kept exactly as they are. Only the entries that hold
# the tag being replaced are looked for, and each must be there once.
KEEP = {
    # A spec file name: section 3.1 is in the relay-v1.7.0 spec whatever
    # the pin (PIN-KEEP-HISTORY). The rig README says "the first wave 3
    # release" for its history lines, so it needs no entry here.
    "test-rigs/worldbox/driver/run.go": [
        "site name for every build (specs/relay-v1.7.0.md 3.1)",
    ],
    "publisher/deploy/cloudinit/template_test.go": [
        "2026-11-19: the pin bump to relay-v1.5.1",
        "2026-11-21: the pin bump to relay-v1.6.0",
        "2026-12-10: the pin bump to relay-v1.7.0",
        "2026-12-12: the pin bump to relay-v1.7.1",
    ],
}
# Places that name the release BEFORE the pinned one: relays built from
# it stay in the field until rebuilt, and the rig's previous.* worlds
# prove this tree still manages them (wave 3, rule 8). On --tag each is
# set to the OUTGOING tag and kept out of the rename: renaming them to
# the new tag would make those worlds quietly run the new release. Each
# pattern has one group, the tag, and must match exactly once.
_T = r"(relay-v\d+\.\d+\.\d+)"
PREVIOUS = {
    ".github/workflows/gate.yml": [r"^ +PREVIOUS_RELEASE: " + _T + r"$"],
    "test-rigs/worldbox/e2e.sh": [r"\$\{WB_PREVIOUS_DIR:-[^}\n]*/dist-release/" + _T + r"\}"],
    "test-rigs/worldbox/run.sh": [r"dist-release/" + _T + r" after the pin moved on"],
    "test-rigs/worldbox/README.md": [
        r"--mgmt=previous:\.\./\.\./dist-release/" + _T + r" --ops release,lifecycle ",
        r"--mgmt=previous:\.\./\.\./dist-release/" + _T + r" --old-template ",
        r"`WB_PREVIOUS_DIR` \(default\s+`dist-release/" + _T + r"`\)",
    ],
}
TAG_RE = re.compile(r"^relay-v(\d+)\.(\d+)\.(\d+)$")
REPO_RE = re.compile(r"^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$")


def die(msg):
    sys.exit("pin-bump: " + msg)


class Tree:
    def __init__(self, root):
        self.root = root

    def path(self, rel):
        return os.path.join(self.root, rel)

    def read(self, rel):
        with open(self.path(rel), encoding="utf-8") as f:
            return f.read()


def const_value(s, name):
    found = re.findall(r'^const %s = "([^"]*)"$' % name, s, re.M)
    if len(found) != 1:
        die("%s: const %s is not there exactly once (lane 3B's mirror settings, specs/relay-v1.7.0.md section 11)"
            % (ARTIFACTS, name))
    return found[0]


def set_const(s, name, value):
    s2, n = re.subn(r'^const %s = "[^"]*"$' % name, 'const %s = "%s"' % (name, value), s, flags=re.M)
    if n != 1:
        die("%s: could not set %s" % (ARTIFACTS, name))
    return s2


def tag_tuple(tag):
    m = TAG_RE.match(tag)
    if not m:
        die("%r is not a relay tag like relay-v1.7.0" % tag)
    return tuple(int(x) for x in m.groups())


GITHUB_HOSTS = ("github.com", "githubusercontent.com", "github.io")
GITHUB_RELEASE_RE = re.compile(r"^https://github\.com/([A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+)/releases/download/\{tag\}/\{file\}$")


def check_second_host(pattern, github_for_now=False, release_repo=""):
    """Return (pattern, is_github)."""
    if any(c in pattern for c in ' "\\`\n\t'):
        die("--second-host must not hold spaces, quotes or backslashes")
    u = urlsplit(pattern)
    if u.scheme != "https" or not u.hostname:
        die("--second-host must be an https address (got %r)" % pattern)
    host = u.hostname.lower()
    on_github = any(host == gh or host.endswith("." + gh) for gh in GITHUB_HOSTS)
    if "{tag}" not in pattern or "{file}" not in pattern:
        die("--second-host must contain {tag} and {file}")
    if u.query or u.fragment:
        die("--second-host must have no query and no fragment")
    if on_github and not github_for_now:
        die("--second-host is on GitHub (%s); it is there for the day GitHub is gone "
            "(--github-for-now allows another repository's releases as a stopgap)" % host)
    if github_for_now:
        m = GITHUB_RELEASE_RE.match(pattern)
        if not m:
            die("--github-for-now needs https://github.com/OWNER/NAME/releases/download/{tag}/{file} (got %r)" % pattern)
        if m.group(1).lower() == release_repo.lower():
            die("--second-host names ReleaseRepo %s itself; it must be another repository" % release_repo)
    return pattern, on_github


def pubkey_pem(artifacts_src):
    m = re.search(r"const DaalReleasePubKeyPEM = `(-----BEGIN PUBLIC KEY-----\n.*?\n-----END PUBLIC KEY-----)`",
                  artifacts_src, re.S)
    if not m:
        die(ARTIFACTS + ": DaalReleasePubKeyPEM not found")
    return m.group(1) + "\n"


def verify_sig(pub_pem, data_path, sig_path):
    with tempfile.NamedTemporaryFile("w", suffix=".pem", delete=False) as f:
        f.write(pub_pem)
        pub = f.name
    try:
        r = subprocess.run(["openssl", "pkeyutl", "-verify", "-pubin", "-inkey", pub, "-rawin",
                            "-in", data_path, "-sigfile", sig_path],
                           stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        return r.returncode == 0
    finally:
        os.unlink(pub)


def staged_pins(staged, pub_pem, tag):
    # The staging folder says which tag it was built for (relay-release.sh
    # writes TAG). The management program states that tag in /identity, so
    # pinning it under another one would make every new relay look out of
    # date, for good (2026-12-09, review R2).
    tag_file = os.path.join(staged, "TAG")
    if not os.path.isfile(tag_file):
        die("%s has no TAG file: stage %s with tools/release/relay-release.sh --tag %s" % (staged, tag, tag))
    staged_tag = open(tag_file).read().strip()
    if staged_tag != tag:
        die("%s was staged for %s, not %s. Stage %s into its own folder." % (staged, staged_tag, tag, tag))
    pins = {}
    for name in NAMES:
        f = os.path.join(staged, name)
        for p in (f, f + ".sha256", f + ".sig", f + ".sig.hex"):
            if not os.path.isfile(p):
                die("%s is missing: stage the release first (tools/release/relay-release.sh --tag ...)" % p)
        sha = open(f + ".sha256").read().strip()
        sig = open(f + ".sig.hex").read().strip()
        if not re.fullmatch(r"[0-9a-f]{64}", sha) or not re.fullmatch(r"[0-9a-f]{128}", sig):
            die("%s: .sha256 or .sig.hex is not well formed" % name)
        with open(f, "rb") as fh:
            got = hashlib.sha256(fh.read()).hexdigest()
        if got != sha:
            die("%s changed after it was staged (sha256 %s, staged %s)" % (name, got, sha))
        if open(f + ".sig", "rb").read().hex() != sig:
            die("%s: .sig and .sig.hex disagree" % name)
        if not verify_sig(pub_pem, f, f + ".sig"):
            die("%s is not signed by the release key pinned in %s (a test key?). Every relay would refuse it."
                % (name, ARTIFACTS))
        pins[name] = (sha, sig)
    return pins


def repin(s, pins):
    for name, (sha, sig) in pins.items():
        pat = re.compile(r'(Name:\s*"%s",.*?Sha256:\s*")[0-9a-f]{64}(",\s*SigHex:\s*")[0-9a-f]+(")'
                         % re.escape(name), re.S)
        s, n = pat.subn(lambda m: m.group(1) + sha + m.group(2) + sig + m.group(3), s)
        if n < 1:
            die("%s: no pinned entry for %s" % (ARTIFACTS, name))
    return s


def hold_previous(rel, s):
    """Put a placeholder where each PREVIOUS pattern names a tag, so the
    rename cannot touch it; set_previous() fills in the outgoing tag."""
    for i, pat in enumerate(PREVIOUS.get(rel, [])):
        found = list(re.finditer(pat, s, re.M))
        if len(found) != 1:
            die("%s: the previous release is not named exactly once by %r (reworded? update PREVIOUS)" % (rel, pat))
        m = found[0]
        s = s[:m.start(1)] + "\x00PREV%d\x00" % i + s[m.end(1):]
    return s


def set_previous(rel, s, tag):
    for i in range(len(PREVIOUS.get(rel, []))):
        s = s.replace("\x00PREV%d\x00" % i, tag)
    return s


def rename_tag(tree, rel, s, old, new):
    keep = [k for k in KEEP.get(rel, []) if old in k]
    for i, k in enumerate(keep):
        if s.count(k) != 1:
            die("%s: the history line to keep is not there exactly once: %r" % (rel, k))
        s = s.replace(k, "\x00KEEP%d\x00" % i)
    if old not in s:
        die(rel + " does not mention " + old)
    s = s.replace(old, new)
    for i, k in enumerate(keep):
        s = s.replace("\x00KEEP%d\x00" % i, k)
    return s


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    ap.add_argument("--tag", help="the staged release to pin, e.g. relay-v1.7.0")
    ap.add_argument("--staged", help="its staging folder (default $DAAL_RELEASE_OUT or dist-release/TAG)")
    ap.add_argument("--repo", help="the GitHub repository the releases are in, OWNER/NAME")
    ap.add_argument("--second-host", help="https address pattern with {tag} and {file}, not on GitHub")
    ap.add_argument("--github-for-now", action="store_true",
                    help="allow --second-host to be another GitHub repository's release address (a stopgap)")
    ap.add_argument("--root", default=DEFAULT_ROOT, help=argparse.SUPPRESS)  # tests run on a copy
    a = ap.parse_args(argv)
    if not (a.tag or a.repo or a.second_host is not None):
        ap.error("give --tag, --repo or --second-host")

    tree = Tree(a.root)
    out = {}
    src = tree.read(ARTIFACTS)
    old = const_value(src, "PinnedRelayRelease")
    tag_tuple(old)
    s = src
    notes = []

    if a.repo:
        if not REPO_RE.match(a.repo):
            die("--repo must look like owner/name (got %r)" % a.repo)
        if const_value(s, "ReleaseRepo") == a.repo:
            die("ReleaseRepo is already " + a.repo)
        # Moving ReleaseRepo onto the repository the stopgap second host
        # names would leave one repository behind two of the three
        # addresses (and TestReleaseSettings_AreWellFormed fails). The
        # same run must move SecondHost too (docs/release-runbook.md,
        # Part 7 step 2).
        m = GITHUB_RELEASE_RE.match(const_value(s, "SecondHost"))
        if m and m.group(1).lower() == a.repo.lower() and a.second_host is None:
            die("--repo %s is the repository the second host names; give --second-host in the same run "
                "(the old repository with --github-for-now, or a host off GitHub)" % a.repo)
        s = set_const(s, "ReleaseRepo", a.repo)
        notes.append("ReleaseRepo = %s" % a.repo)

    if a.github_for_now and a.second_host is None:
        die("--github-for-now goes with --second-host")
    if a.second_host is not None:
        pattern, on_github = check_second_host(a.second_host, a.github_for_now, const_value(s, "ReleaseRepo"))
        if const_value(s, "SecondHost") == pattern:
            die("SecondHost is already " + pattern)
        s = set_const(s, "SecondHost", pattern)
        s2, n = re.subn(r"^const SecondHostIsGitHub = (true|false)$",
                        "const SecondHostIsGitHub = %s" % ("true" if on_github else "false"), s, flags=re.M)
        if n != 1:
            die("%s: could not set SecondHostIsGitHub" % ARTIFACTS)
        s = s2
        notes.append("SecondHost = %s" % pattern)
        if on_github:
            notes.append("SecondHostIsGitHub = true: a stopgap; nothing is left if the GitHub account or GitHub itself is lost (backlog SECOND-HOST-GITHUB)")

    new = old
    if a.tag and a.tag != old:
        new = a.tag
        if tag_tuple(new) <= tag_tuple(old):
            die("%s is not newer than the pinned %s" % (new, old))
        staged = a.staged or os.environ.get("DAAL_RELEASE_OUT") or tree.path(os.path.join("dist-release", new))
        pins = staged_pins(staged, pubkey_pem(src), new)
        s = repin(s, pins)
        s = set_const(s, "PinnedRelayRelease", new)
        a0, b0 = s.find("var V15Artifacts"), s.find("const PinnedMgmtServesOptInFamilies")
        if a0 < 0 or b0 < a0:
            die(ARTIFACTS + ": cannot find the manifest block")
        if re.search(re.escape(old) + r"[/\"-]", s[a0:b0]):
            die("%s still names %s inside the manifests (an address written out by hand?)" % (ARTIFACTS, old))
        if s.count("const PinnedMgmtServesOptInFamilies = true") != 1:
            die(ARTIFACTS + ": PinnedMgmtServesOptInFamilies is not true exactly once")
        notes.append("PinnedRelayRelease = %s, hashes and signatures from %s" % (new, staged))

        rel = "client-ui/src/publisher/extraFamilies.ts"
        if tree.read(rel).count("export const RELEASED_RELAY_SERVES_EXTRA_FAMILIES = true;") != 1:
            die(rel + ": RELEASED_RELAY_SERVES_EXTRA_FAMILIES is not true exactly once")

        rel = "test-rigs/worldbox/known-findings.json"
        known = json.loads(tree.read(rel))
        if RELEASED_FINDINGS:
            have = {e["id"] for e in known}
            missing = [i for i in RELEASED_FINDINGS if i not in have]
            if missing:
                die("%s has no entry %s: already removed?" % (rel, ", ".join(missing)))
            for e in known:
                if e["id"] in RELEASED_FINDINGS and e.get("when", {}).get("box") != "pinned":
                    die("%s: %s is not restricted to box=pinned; not deleting it blindly" % (rel, e["id"]))
            known = [e for e in known if e["id"] not in RELEASED_FINDINGS]
            out[rel] = json.dumps(known, indent=2, ensure_ascii=False) + "\n"
        else:
            pinned = [e["id"] for e in known if e.get("when", {}).get("box") == "pinned"]
            if pinned:
                die("%s has box=pinned entries %s and RELEASED_FINDINGS is empty; decide which this release fixes"
                    % (rel, ", ".join(pinned)))

        for rel in TAGGED + [p for p in PREVIOUS if p not in TAGGED]:
            if not os.path.isfile(tree.path(rel)):
                die(rel + " does not exist (moved? update TAGGED or PREVIOUS)")
            body = hold_previous(rel, tree.read(rel))
            if rel in TAGGED:
                body = rename_tag(tree, rel, body, old, new)
            out[rel] = set_previous(rel, body, old)
        notes.append("the previous release (rig worlds previous.*, CI's PREVIOUS_RELEASE) = %s" % old)
    elif a.tag:
        die("%s is already the pinned release" % a.tag)

    out[ARTIFACTS] = s
    for rel, body in out.items():
        with open(tree.path(rel), "w", encoding="utf-8") as f:
            f.write(body)
        print("edited", rel)
    for n in notes:
        print("  " + n)
    print("""
Now, by hand (tools/release/README.md, "The pin bump"; docs/release-runbook.md, Part 1):
  gofmt -l publisher/deploy/cloudinit/                 # prints nothing
  the RELEASE COUPLING notes in artifacts.go: what %s carries
  (cd publisher/deploy && go test ./cloudinit/)       # set TestRender_GoldenSHA256's `want` to the hash it prints, with a dated line
  tools/heavy.sh ./daal test && tools/heavy.sh ./daal e2e full
  then rebuild what embeds the pins: daal-deploy, libdaal_deploy.so, the APK
""" % new)


if __name__ == "__main__":
    main()
