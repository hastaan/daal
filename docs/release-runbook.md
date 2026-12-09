# Release runbook: from this tree to a phone

A procedure to follow again for each release, by the OWNER and the LEAD.
Every step needs something only they have: the release key, the APK key
store, the GitHub account, the billed hosting account, the phones.

Rewritten 2026-12-05 (finish plan, wave 2). The first version walked
through relay-v1.5.1 as a one-time event; that release and relay-v1.6.0
are both published and pinned. The next relay release is **relay-v1.7.0**
(finish plan, wave 3). Where this page says `$TAG`, use the tag being cut.

Run every command from the repository root:

```
cd /path/to/daal
```

**The keys never live in this folder.** The release key and the APK key
store are kept outside the project (moved out 2026-12-04). Commands below
take their paths from you each time: `DAAL_RELEASE_KEY` for the relay
release key, and the APK script asks for the key store path and its
password when it runs. Never write a key, a password or a
`keystore.properties` with a password into a tracked file. A password
that was ever written into a tracked file stays in the history: change it.

The parts:

1. A relay release, and the pin commit that goes with it.
2. The commit, for reference.
3. The APK.
4. A fresh relay.
5. The phone checklist: `docs/phone-checklist.md`, section "Release
   check" (it used to be Part 5 of this page).

For the family relays, the order of switches and files is in
`docs/family-relay-recipe.md`. Follow it; a file made too early can never
learn where to look for updates.

Why the order of Part 1 matters: a relay downloads three programs at its
first boot and checks each against a hash and a signature compiled into
the app (`publisher/deploy/cloudinit/artifacts.go`). The pins and the
published files must agree, so the upload comes before the push (CI
downloads the published tag), and a tag that is pinned anywhere is never
uploaded to again (`tools/release/README.md`, "Rules").

---

## Part 1: a relay release

Skip Part 1 when nothing changed under `cmd/daal-relay-mgmt/`,
`cmd/daal-relay-health/` or `publisher/deploy/health/` since the last
release. Then only Part 3 is needed.

### 1. Check the machine and the branch

```
TAG=relay-v1.7.0                # the tag you are cutting
go version                      # the toolchain of the last release: see dist-release/<last tag>/toolchain.txt
gh auth status                  # logged in to the account that owns the code repository
git status --short | wc -l      # 0: everything committed
git branch --show-current       # a release branch, not main
ls -l "$DAAL_RELEASE_KEY"       # the release key, outside the project folder
```

relay-v1.5.1 and relay-v1.6.0 were built with go1.26.8. The same source
under another Go patch release gives other bytes and so other pins. That
is allowed, but then step 7 is the only proof those bytes have.

### 2. The release script for this tag

Each release has its own script: `tools/release/<tag>.sh`. If
`tools/release/$TAG.sh` does not exist yet, copy the newest one, change
`TAG` and `MIRROR_TAG`, and rewrite its "WHAT MOVED" comment. In
`tools/release/pin-bump.py` set `OLD` to the last pinned tag and `NEW` to
`$TAG`, and set `RELEASED_FINDINGS` to the rig entries this release
fixes (empty if none). Commit both. (Wave 3 of the finish plan may turn
this into one script with a tag argument; if it did, use that and its
`--help`.)

### 3. Stage the candidate (uploads nothing)

```
bash tools/release/$TAG.sh
cat dist-release/$TAG/toolchain.txt
sha256sum dist-release/$TAG/*-linux-amd64
```

Pass: the script ends with `Staged under …/dist-release/$TAG (nothing was
uploaded)`. It builds `daal-relay-health` and `daal-relay-mgmt` from this
tree, takes `sing-box` from the checked tarball in `tools/vendor/`, signs
all three with the key at `DAAL_RELEASE_KEY`, and writes the new pins to
`dist-release/$TAG/artifacts.snippet.go`.

### 4. Apply the pin bump (edits files, commits nothing)

```
python3 tools/release/pin-bump.py
gofmt -w publisher/deploy/cloudinit/artifacts.go
git diff --stat
```

What moves, and how to check it, is in `tools/release/README.md`, "The
pin bump" (steps 1 to 4 there). The quick check that the pins went in:

```
for f in dist-release/$TAG/*.sha256; do grep -c "$(cat $f)" publisher/deploy/cloudinit/artifacts.go; done
```

Pass: three numbers, none of them 0. Also edit the RELEASE COUPLING
comment in `artifacts.go` by hand for anything this release resolves.

If the script stops with a message, nothing it had not yet written was
touched. Read the message; do not edit around it.

### 5. Re-pin the cloud-init golden

```
OUT=$(cd publisher/deploy && go test ./cloudinit/ -run TestRender_GoldenSHA256 2>&1)
OLD=$(printf '%s\n' "$OUT" | sed -n 's/.*want \([0-9a-f]\{64\}\).*/\1/p')
NEW=$(printf '%s\n' "$OUT" | sed -n 's/.*got \([0-9a-f]\{64\}\) want.*/\1/p')
echo "old=$OLD new=$NEW"        # both must be 64 hex characters
sed -i "s/$OLD/$NEW/" publisher/deploy/cloudinit/template_test.go
(cd publisher/deploy && go test ./cloudinit/)
```

Add one dated comment line above `want` in `TestRender_GoldenSHA256`
saying why it moved. Pass: `ok  daal/publisher/deploy/cloudinit`. The
same run checks every staged file against its pinned signature
(`TestArtifacts_AllSigsVerifyAgainstPubkey`).

### 6. Mark the findings, run the tests

Mark what this release fixes in `test-rigs/worldbox/FINDINGS.md` and in
`docs/backlog-finish.md`. Then:

```
tools/heavy.sh --wait-max 900 ./daal test
```

Pass: ends without `FAIL`.

### 7. Prove the candidate before anything is uploaded

```
tools/heavy.sh --wait-max 900 ./daal e2e full
```

Run it twice. The rig's "pinned" box downloads from `dist-release/$TAG/`
through a lab mirror and checks the real hashes and the real signature.

Pass, both times: `RESULT: PASS`, exit status 0, no row saying
`STOPPED`, `release.lifecycle` and `release.all-families` pass for every
family, and the only `KNOWN` lines are the ones in
`test-rigs/worldbox/known-findings.json`.

If it is red: fix the cause, go back to step 3 (a change under the three
relay folders changes the pins), and repeat. Do not go on.

### 8. Publish: THE release command

```
cp dist-release/$TAG/artifacts.snippet.go /tmp/snippet.proven.go
bash tools/release/$TAG.sh --upload
diff /tmp/snippet.proven.go dist-release/$TAG/artifacts.snippet.go && echo SAME-BYTES
```

It uploads two GitHub releases, `$TAG` and `$TAG-mirror`, each with the
three programs and their `.sig` files. Nothing else: no source, no key,
no app. Older tags are not touched and must stay published: relays and
builds pin them.

Pass: `SAME-BYTES` is printed, and each file downloaded back from both
tags has the staged hash:

```
for f in $(cd dist-release/$TAG && ls *-linux-amd64); do
  for t in $TAG $TAG-mirror; do
    printf '%s  %s/%s\n' "$(curl -fsSL "https://github.com/<owner>/<repo>/releases/download/$t/$f" | sha256sum | cut -d' ' -f1)" "$t" "$f"
  done
done
cat dist-release/$TAG/*.sha256
```

If `SAME-BYTES` is not printed, or a hash differs: **do not push.**
Nothing pins the tag yet, so it is still safe to find the cause and run
this step again. After step 10 the tag is frozen for good: new bytes need
a new tag, never a second upload.

(Finish plan, queue step 11: relay-v1.7.0 also goes to the new code
repository and to a second host that is not GitHub. Wave 3 writes those
steps here.)

### 9. Commit the pin bump

```
git add -A
git status --short              # the files of steps 2 to 6, nothing else
git commit -m "Pin $TAG"
```

### 10. Push (upload first, push second)

```
tools/heavy.sh --wait-max 900 git push -u origin "$(git branch --show-current)"
```

The pre-push hook runs the gate. Open the pull request, wait for the
`gate` workflow to be green, merge.

---

## Part 2: what the pin commit holds (reference)

One commit (step 9). A test or the rig fails on any half of it alone.

| item | file | value comes from |
|---|---|---|
| the pins (hash, signature, two addresses for each of three files) | `publisher/deploy/cloudinit/artifacts.go` | `dist-release/$TAG/artifacts.snippet.go` |
| the rig entries this release fixes, deleted | `test-rigs/worldbox/known-findings.json` | `RELEASED_FINDINGS` in `pin-bump.py` |
| the old tag replaced by `$TAG` | the files in `TAGGED` of `tools/release/pin-bump.py` | fixed list |
| `want` in `TestRender_GoldenSHA256` | `publisher/deploy/cloudinit/template_test.go` | step 5 |
| findings and backlog marks | `test-rigs/worldbox/FINDINGS.md`, `docs/backlog-finish.md` | step 6 |

---

## Part 3: the APK

After a relay release, do this AFTER step 9: the publisher library inside
the APK carries the pins, and one built before the pin bump sets up
relays from the old pins.

### 11. Environment

```
export ANDROID_HOME=$HOME/Android/sdk
export JAVA_HOME=$HOME/Android/jdk21
export ANDROID_NDK_HOME=$HOME/Android/android-ndk-r27
export NDK_HOME=$ANDROID_NDK_HOME
export PATH=$JAVA_HOME/bin:$PATH
```

Stop Gradle daemons after the build (`./gradlew --stop` in
`client-shell/tauri/src-tauri/gen/android`, or kill the leftover Java
process). This laptop has frozen under parallel builds.

### 12. Build with the APK script

First, line 1 of `bundle/go/publisher/wordlists/STATUS` says `approved`.
If it says `candidate`, stop: the owner has not approved the check-word
lists (decision 5), and a family build waits for that. The script
refuses too. Only for a test build that no family gets, set
`DAAL_ALLOW_CANDIDATE_WORDS=1`; the files are then named `...-test-...`.

Commit first. A release from a tree with uncommitted changes is refused
(`DAAL_APK_ALLOW_DIRTY=1` overrides it), so the commit id shown in
Settings names the build. `tools/release/build-apk.sh --dry-run` runs
every check that needs no compile; run it before the build.

```
tools/heavy.sh --wait-max 900 tools/release/build-apk.sh
```

`npm run android:build` alone is not a release build: it rebuilds none of
the native libraries and, with no key store, signs with the Android
debug key while still calling the file "release". The script
(`tools/release/build-apk.sh`, finish plan wave 2) does the whole
sequence and stops at the first thing that is wrong:

* it asks for the key store path and its password, and never writes them
  into the tree;
* it rebuilds the engine library (`libdaalcore.so`, `libcronet.so`) and
  the publisher library (`libdaal_deploy.so`) and runs both manifest
  checks (`tools/check-android-so-manifest.sh`,
  `tools/check-deploy-so-manifest.sh`);
* it checks that the merged Android manifest turns Android backup off;
* it builds one APK per processor (64-bit and 32-bit ARM), not the large
  universal file;
* it refuses an APK signed with the debug key, and prints each file's
  size and SHA-256;
* it refuses to run while a `keystore.properties` sits in
  `gen/android`, because that keeps a password in the project folder.

Pass: two files in `dist-release/apk/<version>-<commit>/`,
`daal-<version>-<commit>-arm64.apk` and `daal-<version>-<commit>-arm32.apk`,
each with its size and SHA-256 printed and written to `SHA256SUMS` there.

`tools/release/build-apk.sh --compile-only` rebuilds the arm64 libraries
and builds one arm64 APK signed with the key store given (a throwaway
one is fine; the debug key is refused), checks it, then deletes it.
Agents use it as a compile check. See `tools/release/build-apk.sh
--help` for the rest.

Which file to send: the 64-bit ARM file (`arm64-v8a`) fits almost every
phone from the last eight years. The 32-bit file (`armeabi-v7a`) is only
for an old phone that refuses the first.

### 13. Check the signature before the file goes anywhere

```
$ANDROID_HOME/build-tools/35.0.0/apksigner verify --print-certs <the APK the script printed> | grep 'SHA-256'
```

Pass, exactly:

```
Signer #1 certificate SHA-256 digest: 6026ec39c12cedc3112c9693b6cd2e6ba9c502fcb3716ee43261890977bb4796
```

That is the key the phones' Daal is signed with. Anything else (in
particular `c1024abe…`, the debug key): do not install. An APK signed
with another key is refused with `INSTALL_FAILED_UPDATE_INCOMPATIBLE`,
and the only way past that is to uninstall, which **destroys the
operator database**: the relay records and the keys that manage every
relay. Never uninstall the publisher's phone's Daal.

### 14. Install as an UPDATE over real state (SD-2)

Before installing, the phone holds the previous build with real state:
at least one relay that is live (its page says "Working, as far as this
phone can tell.") and a person's file imported on the other phone that
connects.

```
adb -s <phone serial> install -r <the APK>
```

Pass: `Success`.

* `INSTALL_FAILED_UPDATE_INCOMPATIBLE`: wrong key. Back to step 13.
  **Do not uninstall.**
* `INSTALL_FAILED_VERSION_DOWNGRADE`: the installed app has a higher
  version. Raise `VERSION` and `version` in
  `client-shell/tauri/src-tauri/tauri.conf.json` together, rebuild.
  **Do not uninstall.**

Then, on the phone (release check rows R1 to R4 in
`docs/phone-checklist.md`):

* the app opens on its existing state: the same relays and people are
  listed;
* the version line at the bottom of Settings shows the new version;
* the live relay's page opens and "Check now" says "Working, as far as
  this phone can tell.";
* on the person's phone, the file it already held still connects
  ("Connected"), with no new file.

If the relay list is empty after the update, stop: do not set anything
up again, do not uninstall. Keep the phone as it is and capture
`adb -s <serial> logcat -d`. An empty list after an update happened once
(a state folder move, SD-1) and the rig cannot see it.

---

## Part 4: a fresh relay

A relay cannot be upgraded. Its programs and service files are written
once, at its first boot. A relay set up from older pins keeps them for
its life; to get a new relay release onto it, rebuild it or set up a new
one, and every person on it needs a new file.

Setting up a relay rents a server. It bills from the moment it is
created until it is deleted.

### 15. Set it up

In the app: **Publisher**, **New relay**, the hosting key, a plan.
Keep the app open and the screen on until it finishes. For a family
relay, follow `docs/family-relay-recipe.md` from here.

Pass: the setup reaches its finished screen and the relay is listed.

If you press Cancel during the build, Daal asks "Cancel this setup?" and
"Cancel and delete" removes the server and everything Daal made for it.

If the app is killed half-way (swiped away, phone restarted), do NOT
start a new setup from scratch. Open the unfinished relay: the setup
card checks the hosting account first ("Checking your hosting account…")
and says what it finds. Choose by what it says:

* "A server for this relay is already running and costing money …":
  "Finish setting up on this server" (no second server is rented), or
  "Delete this server".
* "Your server finished setting up while the app was closed.":
  "Continue" saves it; nothing new is rented.
* "No server has been rented yet. Starting will rent one.": "Start".
* "We couldn't check your hosting account, so a server may still be
  costing money.": fix what it names (internet, key) and "Check again"
  before anything else.

Still look in the hosting company's console once afterwards: a server
named for this relay should exist exactly once, or not at all. A killed
setup followed by a retry is not yet proven to leave at most one server
(finish plan, wave 5, KILL-RETRY).

Known ways a first setup fails:

| message contains | meaning |
|---|---|
| `does not recognise this provisioning secret` | the server downloaded an older health program: the app was built before the pin bump, or the APK script was not used |
| `artifact verification failed` | the pins in the app do not match what is published: check step 8's download, then rebuild with step 12 |
| `401` / `malformed token` on the first person | the server runs an older management program: same causes |

In each case delete the server (the relay's "Delete the server too", or
the console), fix the cause, start again.

### 16. First person

On the relay: **Add a person**, make their file, send it, import it on
the other phone. Pass: "File added", and the relay's ways to connect are
listed (four on a default relay).

### 17. Removing a relay

**Delete the server too** removes the server and what Daal made with it,
and the result says, add-on by add-on, what was removed and what still
bills. Then look in the console: no server and no SSH key of this relay
are left. "Remove from Daal only" is for a server that no longer exists.

---

## Part 5: the phone checklist

Moved to `docs/phone-checklist.md`, section "Release check". Run it on
both phones after every APK that goes to anyone, in English and in
Persian.
