# Release runbook: from this tree to a phone

A procedure to follow again for each release, by the OWNER and the LEAD.
Every step needs something only they have: the release key, the APK key
store, the GitHub account, the billed hosting account, the phones.

Rewritten 2026-12-05 (finish plan, wave 2). The first version walked
through relay-v1.5.1 as a one-time event; that release and relay-v1.6.0
are both published and pinned. The next relay release is **relay-v1.7.0**
(finish plan, wave 3). Where this page says `$TAG`, use the tag being cut.

2026-12-09 (wave 3): one release script takes the tag as an argument and
never replaces a published file; Parts 6 to 9 hold relay-v1.7.0 in
order, the repository move, relay-v1.6.0's tags and the download page.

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
6. relay-v1.7.0, in order, owner steps included.
7. Moving the repository.
8. relay-v1.6.0's tags.
9. The public download page.

For the family relays, the order of switches and files is in
`docs/family-relay-recipe.md`. Follow it; a file made too early can never
learn where to look for updates.

Why the order of Part 1 matters: a relay downloads three programs at its
first boot and checks each against a hash and a signature compiled into
the app (`publisher/deploy/cloudinit/artifacts.go`). The pins and the
published files must agree, so the upload comes before the push (CI
downloads the published tag), and a file published under a tag is never
replaced (`tools/release/README.md`, "Rules"; the script refuses).

---

## Part 1: a relay release

Skip Part 1 when nothing changed under `cmd/daal-relay-mgmt/`,
`cmd/daal-relay-health/` or `publisher/deploy/health/` since the last
release. Then only Part 3 is needed.

One script does every release from relay-v1.7.0 on:
`tools/release/relay-release.sh --tag $TAG` (`relay-v1.7.0.sh` is the same
with the tag filled in). It never replaces a published file: if a file is
already published under the tag with other bytes, it stops before
uploading anything. Its rules: `tools/release/README.md`. For
relay-v1.7.0 itself, Part 6 is the whole order, owner steps included.

### 1. Check the machine and the branch

```
TAG=relay-v1.7.0                # the tag you are cutting
go version                      # the toolchain of the last release: see dist-release/<last tag>/toolchain.txt
gh auth status                  # logged in to the account that owns the code repository
git status --short | wc -l      # 0: everything committed
git branch --show-current       # a release branch, not main
ls -l "$DAAL_RELEASE_KEY"       # the release key, outside the project folder
tools/release/repo.sh           # the repository the release goes to
```

relay-v1.5.1 and relay-v1.6.0 were built with go1.26.8. The same source
under another Go patch release gives other bytes and so other pins. That
is allowed, but then step 7 is the only proof those bytes have.

### 2. Push the source commit

The tag is created on the commit the programs are built from, so GitHub
must have that commit first:

```
tools/heavy.sh --wait-max 900 git push -u origin "$(git branch --show-current)"
```

This commit still pins the previous release, so CI stays green.

### 3. Stage the candidate (uploads nothing)

```
bash tools/release/relay-release.sh --tag $TAG
cat dist-release/$TAG/SOURCE_COMMIT dist-release/$TAG/toolchain.txt
```

Pass: the script prints `Staged $TAG under …/dist-release/$TAG.
Nothing was uploaded.` and `Signed with the pinned release key: yes`, and
the source commit has no ` dirty` after it. It builds `daal-relay-health`
and `daal-relay-mgmt` from this tree (the second with
`-X main.relayRelease=$TAG`, so the relay states its release), takes
`sing-box` from the checked tarball in `tools/vendor/` and checks it is
the pinned bytes, and signs all three. It also prints the three files
with their sizes and SHA-256 for the second host (Part 6).

### 4. Apply the pin bump (edits files, commits nothing)

In `tools/release/pin-bump.py`, set `RELEASED_FINDINGS` to the rig
entries this release fixes (empty if none). Then:

```
python3 tools/release/pin-bump.py --tag $TAG
gofmt -l publisher/deploy/cloudinit/
git diff --stat
```

Pass: `gofmt` prints nothing, and the diff touches `artifacts.go` and the
files in `TAGGED`. The places in `PREVIOUS` (CI's `PREVIOUS_RELEASE`, the
rig's `previous.*` default) now name the OUTGOING tag, not `$TAG`: relays
built from it stay in the field, and the rig proves this tree still
manages them. Do not rename them by hand. The script refuses staged files
that were not signed with the pinned key. Also edit the RELEASE COUPLING comment in
`artifacts.go` by hand for anything this release resolves.

If the script stops with a message, nothing was written. Read the
message; do not edit around it.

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
saying why it moved, and add its words that name the tag to `KEEP` in
`tools/release/pin-bump.py`. Pass: `ok  daal/publisher/deploy/cloudinit`. The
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
The `previous.*` worlds build a box from the outgoing release, so
`dist-release/<outgoing tag>/` must still be there (it is, if the rig ran
before the bump; if not: `gh release download <outgoing tag> --dir
dist-release/<outgoing tag>`). CI downloads it in its own step,
"Previous relay release".

Pass, both times: `RESULT: PASS`, exit status 0, no row saying
`STOPPED`, `release.lifecycle` and `release.all-families` pass for every
family, `previous.lifecycle`, `previous.standby`, `previous.hello`
and the three `previous.oldtemplate.*` worlds (`lifecycle`, `standby`,
`l2`: the relays in the field today) pass, and the only `KNOWN` lines are the ones in
`test-rigs/worldbox/known-findings.json`.

If it is red: fix the cause, commit, go back to step 2 (a change under
the three relay folders changes the pins), and repeat; in step 3 add
`--restage`, since the folder already holds the earlier staging. Do not
go on.

### 8. Publish: THE release command (owner's account)

```
bash tools/release/relay-release.sh --tag $TAG --upload
```

It uploads the staged files exactly as they were proven (nothing is
built again) to two releases, `$TAG` and `$TAG-mirror`, each with the
three programs and their `.sig` files, and the notes name the source
commit. Nothing else: no source, no key, no app. Older tags are not
touched and must stay published: relays and builds pin them.

Pass: for both tags, `new release, tag on <source commit>`, then
`Every staged file is published under $TAG and $TAG-mirror … with the
same bytes.` (the script downloads each file back and compares it).

It refuses, and uploads nothing, when: a file is published under the tag
with other bytes; the tag exists on another commit; the release is a
draft (an earlier upload was stopped: delete the draft on GitHub, then run
it again); the source commit is not on GitHub (step 2); the files were
built from uncommitted changes or signed with another key; a staged file
changed after staging; the folder was staged for another tag. Never work
around a refusal. New bytes need a new tag.

To check again later, from any machine with the staged folder:
`bash tools/release/relay-release.sh --tag $TAG --check-published`.

### 9. Commit the pin bump

```
git add -A
git status --short              # the files of steps 4 to 6 (and of Part 6.7 for relay-v1.7.0), nothing else
git commit -m "Pin $TAG"
```

### 10. Push (upload first, push second)

```
tools/heavy.sh --wait-max 900 git push
```

The pre-push hook runs the gate. Open the pull request, wait for the
`gate` workflow to be green, merge. CI downloads the pinned release from
the repository it runs in (or from the repository variable
`DAAL_RELEASE_REPO`, see Part 7).

---

## Part 2: what the pin commit holds (reference)

One commit (step 9). A test or the rig fails on any half of it alone.

| item | file | value comes from |
|---|---|---|
| the pins (hash and signature of each of three files, `PinnedRelayRelease`) | `publisher/deploy/cloudinit/artifacts.go` | `dist-release/$TAG/*.sha256` and `*.sig.hex`, through `pin-bump.py --tag` |
| the repository and the second host, when they move | `ReleaseRepo`, `SecondHost` in the same file | `pin-bump.py --repo`, `--second-host` (Parts 6 and 7) |
| the rig entries this release fixes, deleted | `test-rigs/worldbox/known-findings.json` | `RELEASED_FINDINGS` in `pin-bump.py` |
| the old tag replaced by `$TAG` | the files in `TAGGED` of `tools/release/pin-bump.py` | fixed list |
| `want` in `TestRender_GoldenSHA256` | `publisher/deploy/cloudinit/template_test.go` | step 5 |
| findings and backlog marks | `test-rigs/worldbox/FINDINGS.md`, `docs/backlog-finish.md` | step 6 |

The download addresses are not written out: `mirrorsFor` builds them
from `ReleaseRepo`, `PinnedRelayRelease` and `SecondHost`.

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
  `gen/android`, because that keeps a password in the project folder,
  and refuses a key store kept anywhere inside the project folder;
* new files that are not added to git make the tree dirty, the same as
  changed ones (add them, or move them out, before a release);
* a second run while one is building is refused (one lock per clone;
  without `flock` installed it says so and stops);
* Gradle's own APKs under `gen/android` are deleted after every run,
  whatever happened, so only the checked copies in `dist-release/apk`
  are left;
* the finished APK's merged manifest must hold the stay-on parts (F17):
  `RECEIVE_BOOT_COMPLETED`, the `StayOnReceiver` for `BOOT_COMPLETED`
  and `MY_PACKAGE_REPLACED`, and the `StayOnJob` guarded by
  `BIND_JOB_SERVICE`.

The first run after 2026-12-09 rebuilds the Android Rust once; it takes
longer than later runs.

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

What an old relay keeps until it is rebuilt (backlog RELAY-LOGS-OLD,
TW-11b-OLD): a relay from relay-v1.6.0 or older writes every client's
address to its journal, with no limit, and its certificate is never
renewed, so naive stops working on it about 90 days after it was built
unless the disguise was changed. The health panel says when the
certificate has 30 days or less left, and once the pin is relay-v1.7.0
it says in Details that the relay runs older software. Plan rebuilds of
the family relays with that in mind.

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
listed (three on a default relay).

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

---

## Part 6: relay-v1.7.0, in order (finish plan, queue step 11)

Who does what, after wave 3 is merged. The pin stays at relay-v1.6.0
until step 6.7, and CI stays green until then. Between the upload (6.4)
and the push of the pin commit (6.7) nothing breaks either: the upload
only adds new tags. Keep that window short all the same.

**6.1 Before (owner, queue step 10).** Create the new repository with
exactly one commit that holds only a README (the stub). Make it public:
it holds no source, and a relay can only download release files from a
public repository. Choose the second download host, one that is not
GitHub. Give the lead: the new repository's `owner/name`, the stub
commit's full id (`git ls-remote https://github.com/OWNER/NAME HEAD`), and
the second host's address pattern, for example
`https://dl.example.org/daal/{tag}/{file}`.

**6.2 Stage (lead).** On a release branch from `main` with everything
committed, Part 1 steps 1 to 3 with the real key from outside the tree:

```
export DAAL_RELEASE_KEY=/path/outside/the/tree/release.key
bash tools/release/relay-release.sh --tag relay-v1.7.0
```

Pass: `Signed with the pinned release key: yes`; the source commit has no
` dirty`; the sing-box line shows
`989e848637725005fdac7f1d3fa3d6eeb16992c5e0a68789da96b6b3fde06ea2` (the
same bytes as relay-v1.6.0). Keep the printed list of three files, sizes
and SHA-256: the owner needs it in 6.5.

**6.3 Prove (lead).** Part 1 steps 4 to 7: `pin-bump.py --tag
relay-v1.7.0`, the golden, `./daal test`, `./daal e2e full` twice. After
the bump `PREVIOUS_RELEASE` in gate.yml and the rig's `previous.*` worlds
still name relay-v1.6.0, and `dist-release/relay-v1.6.0/` must still be
there: those worlds prove the relays in the field are still managed. Do
not commit yet. Wave 3 already ran the staged release world with a throwaway
key (`test-rigs/worldbox`, `release.next`); this run is the one with the
real signature.

**6.4 Upload to the old repository (owner).** Logged in to the account of
the current repository:

```
bash tools/release/relay-release.sh --tag relay-v1.7.0 --upload
```

Pass as in Part 1 step 8: both tags created on the source commit, every
file read back with the same bytes. CI needs these files until the move.
Then check one file the way a relay gets it, with no login:

```
curl -fsSL https://github.com/OWNER/NAME/releases/download/relay-v1.7.0/daal-relay-mgmt-0.1.0-linux-amd64 | sha256sum
curl -fsSL https://github.com/OWNER/NAME/releases/download/relay-v1.7.0-mirror/daal-relay-mgmt-0.1.0-linux-amd64 | sha256sum
```

Pass: both hashes equal the one printed in 6.2. A failed download means
the release is not public (a draft, or a private repository): stop.

**6.5 Upload to the new repository (owner).** Logged in to the new
repository's account, from the same staged folder:

```
bash tools/release/relay-release.sh --tag relay-v1.7.0 --upload \
  --repo NEW_OWNER/NAME --tag-commit <stub commit id>
```

The tags sit on the stub commit, so no source is published before the
secret scan (queue step 15). The release notes say the tag marks a stub
and name the true source commit. Pass: both tags created `on <stub>`,
every file read back with the same bytes, and the two `curl` lines of
6.4 with `NEW_OWNER/NAME` give the hash printed in 6.2.

**6.6 Upload to the second host (owner).** Upload the three files (not
the `.sig` files; the app carries the signatures) so that each is at the
address the pattern gives for `{tag}` = `relay-v1.7.0`. Then check each
one from outside:

```
curl -fsSL 'https://dl.example.org/daal/relay-v1.7.0/daal-relay-mgmt-0.1.0-linux-amd64' | sha256sum
```

Pass: each hash equals the one printed in 6.2. If the host changes or
re-encodes files (some do for "optimisation"), the hash will differ:
choose another host.

**For now (owner, 2026-12-10): the second host is a second GitHub
repository.** Until a host that is not GitHub is chosen, the new
repository of 6.5 serves as the second host: 6.6 is then 6.5 itself, and
6.7 runs `pin-bump.py --github-for-now --second-host
'https://github.com/NEW_OWNER/NAME/releases/download/{tag}/{file}'`. The
script refuses ReleaseRepo's own address and sets `SecondHostIsGitHub`.
This keeps an address if one repository is deleted or renamed, but not if
the account is closed or GitHub is blocked where the relay is rented
(backlog SECOND-HOST-GITHUB). When a real second host exists, upload the
files there as above and run 6.7 again without `--github-for-now`.

**6.7 The pin commit (lead).** Add the second host to the pins only now,
when its files are there and checked (6.6). The address list is lane
3B's data (`artifacts.go`), and adding a host changes the first-boot
file:

```
python3 tools/release/pin-bump.py --second-host 'https://dl.example.org/daal/{tag}/{file}'
```

The golden moves again: repeat Part 1 step 5 (re-pin `want`, with a
dated line; the user data must stay under 32 KiB). Then run the tests
again, since the pins changed after the last run:

```
tools/heavy.sh --wait-max 900 ./daal test
```

Pass: ends without `FAIL`. Leave `ReleaseRepo` on the old repository in
this commit: the move is Part 7. Then Part 1 steps 9 and 10 (commit,
push). The pin commit holds the edits of 6.3 and 6.7, and the Part 1
step 6 marks (what relay-v1.7.0 fixes, in `test-rigs/worldbox/FINDINGS.md`
and `docs/backlog-finish.md`). Then Part 3: rebuild
the helper library and the APK; an app built before this commit still
sets up relay-v1.6.0 relays.

**6.8 One throwaway relay for a day (owner and lead, about 3 euros plus
server hours, on the dedicated accounts).** With the new APK: set up one
relay and one standby address. Check: setup finishes; health; a connect
on every way to connect, with the site name on and off; the relay page's
Details do not say "older relay software". Switch to the standby and see
a real micro note through DNS and the tag; type the 26-character code;
time the switch. Block the first address for one phone and see it
recover by itself. Read one full note. Change the address on the same
server and see the phones follow (not a rebuild: a rebuild makes new
credentials, so every person needs a new file). Then give the old
address back from the relay's card once it says it is safe.
Try the Cloudflare door on the real zone. Then delete the relay and the
standby address. A fault found here goes into relay-v1.7.1 (a new tag;
never a second upload under relay-v1.7.0).

---

## Part 7: moving the repository (REPO-MOVE)

The repository is named in one place: `ReleaseRepo` in
`publisher/deploy/cloudinit/artifacts.go`. The release scripts, the
landing page and its deploy script read it (through
`tools/release/repo.sh`, or `DAAL_RELEASE_REPO` when set), and CI reads
the repository it runs in (or the repository variable
`DAAL_RELEASE_REPO`). No Go import path names it.

In order:

1. **The new repository has relay-v1.7.0** (Part 6.5), is public, and
   holds only the stub README. Nothing else from this tree is pushed
   there before the secret scan of the whole history and the snapshot
   (queue step 15).
2. **Pin commit (lead).** First check, with no login, that a relay can
   download from the new repository: the two `curl` lines of Part 6.4
   with `NEW_OWNER/NAME` must give the hash printed in 6.2. Then
   `python3 tools/release/pin-bump.py --repo NEW_OWNER/NAME`, the golden,
   `./daal test`, commit, push to the OLD repository. While the second
   host is the stopgap GitHub repository (6.6, today `hastaan/assets`)
   and that is the new repository, the same run must also move
   `SecondHost`, or two of the three addresses would be one repository
   and `TestReleaseSettings_AreWellFormed` fails; `pin-bump.py --repo`
   refuses it alone. Either keep the old repository as the stopgap:

   ```
   python3 tools/release/pin-bump.py --repo NEW_OWNER/NAME --github-for-now \
       --second-host 'https://github.com/OLD_OWNER/NAME/releases/download/{tag}/{file}'
   ```

   (that address dies when step 5 makes the old repository private, so
   pin a real host before then), or give a real host off GitHub
   (`--second-host 'https://HOST/PATH/{tag}/{file}'`, files checked as
   in 6.6). Then rebuild the helper library and the APK, and install it
   on both phones. From then on a new relay downloads from the new
   repository (and the second host). An app built before this commit
   still downloads from the old repository: keep the old repository's
   releases public until no such app is in use.
3. **The snapshot (owner, queue step 19).** After the secret scan, push
   the clean snapshot to the new repository as one commit on top of the
   stub. Its relay release tags stay on the stub commit; their notes name
   the true source commits. Copy relay-v1.6.0 there too, because CI's
   `PREVIOUS_RELEASE` names it after the bump (Part 8 step 4): its tag
   on the stub, its notes naming `53daa98`. Copy no other older relay
   release unless something still pins it or names it.
4. **CI in the new repository.** It downloads the pinned release and
   the previous one (`PREVIOUS_RELEASE` in `gate.yml`) from the
   repository it runs in, so relay-v1.7.0 (step 1) and relay-v1.6.0
   (step 3) must be there before the first run. If the pin is ever
   older than what the new repository holds, set the repository
   variable `DAAL_RELEASE_REPO` to a repository that has it.
5. **The old repository** is made private only when CI and both phones
   use the new pins (queue step 19). A private repository's release files
   cannot be downloaded by a relay.

Places that still name the old repository and are edited at the move
(backlog REPO-REST): `README.md`, `CHANGELOG.md`,
`docs/build-and-release.md` (which also prints a name and mail
address), `docs/release-snapshot-policy.md`, the history notes under
`development-phases/`, the Rust test
`client-shell/tauri/daal-desktop-core/tests/engine_load.rs`, and the
placeholder in `client-shell/tauri/Cargo.toml`. (`appveyor.yml` and
`tools/watch-appveyor.sh` were deleted in wave 2.) The landing deploy pushes
to `origin` and refuses when `origin` is not the repository the setting
names.

---

## Part 8: relay-v1.6.0's tags (REL-TAG, RELAY-tag-drift)

What is true, checked 2026-12-09:

* The tags `relay-v1.6.0` and `relay-v1.6.0-mirror` point at `53b6499`
  (2026-11-20). That commit does not hold the released relay code (no
  `cmd/daal-relay-mgmt/singbox_cdn.go`, for one). The relay script of
  that time created the release without naming a commit, so the tag went
  on whatever the default branch was.
* The published programs rebuild byte for byte from `53daa98`
  (`53daa98cc390f99cef4c0be08da6a0a110744d7b`, 2026-11-21, the pin
  commit) with go1.26.8: `daal-relay-health` gives
  `9c480da22a7a6c343f47a579001154859a7c511c2c1e437657b9b279c308301f` and
  `daal-relay-mgmt` gives
  `73f84c2668c396bbcb9eb656454327e17ce11d1ab7b42a265cc211f20669bee1`,
  both equal to the pins. (Rebuilt from `git archive 53daa98` with
  `-trimpath -buildvcs=false -ldflags="-s -w"`, `CGO_ENABLED=0`.) The
  relay code last changed in `896f730`; `53daa98` changed only a test
  there.

What the lead does (the tag cannot be fixed from this tree; agents make
no tags):

1. **Do not move the published tags.** Relays and builds pin addresses
   under them. Moving a tag on GitHub does not change the files, but it
   is a public change of what the release claims, for no gain.
2. **Record the source in the release notes (owner's account).** For
   both tags:

   ```
   gh release edit relay-v1.6.0 --repo OWNER/NAME --notes "Daal relay artifacts relay-v1.6.0.
   The tag marks 53b6499. The programs were built from 53daa98cc390f99cef4c0be08da6a0a110744d7b (go1.26.8) and rebuild byte for byte from it."
   ```

   and the same for `relay-v1.6.0-mirror`. Editing the notes does not
   touch the files.
3. **From relay-v1.7.0 on** the release script creates the tag on the
   source commit itself (`--target`), and refuses a tag that already
   exists on another commit, so this cannot happen again.
4. **At the move**, relay-v1.6.0 is copied to the new repository
   (Part 7 step 3). After Part 7 step 2 nothing pins it, but CI's
   `PREVIOUS_RELEASE` still names it and the nightly e2e-full job
   downloads it from the repository it runs in. Put its tag on the
   stub, and write in its notes that the programs were built from
   `53daa98` (step 2 above). Copy the same files, unchanged.

---

## Part 9: the public download page (PUB-DL)

Desktop builds made before 2026-08-18 could say "Connected" while traffic
went out in the clear. The page published from this tree in May
(`v0.1.0`) links to desktop files of that time.

Owner decision of 2026-12-17: Android, Windows and Linux files in one
release, v0.3.0, offered on the page with guides in Persian and English
(`landing/PLAN.md`, `landing/README.md`). Desktop proxy mode (2026-12-16,
#55) makes Linux and Windows carry traffic through the system proxy.

* **Owner, now (queue step 3).** Open the release pages and write down
  every app file that can be downloaded. Remove every desktop installer
  and every APK from before this release. Do not redeploy the landing page
  until the preview is approved.
* **The page in the tree** offers only the files listed in
  `landing/src/published.json`, which stays empty until the release
  exists. `landing/check-downloads.mjs` allows Android files, Windows
  files only once a connect through a relay on Windows is recorded
  (`WINDOWS_CONNECT_WALKED` in `landing/src/kinds.mjs`), and Linux files
  only once the packaged deb (and AppImage) are walked through a relay
  (`LINUX_PACKAGE_WALKED`, packaging spec M2.3 / M5 Linux). Each
  file has a kind that fixes its platform and exact name for the tag;
  never a desktop file built before 2026-12-16 (or 2026-08-18); never a
  `-ft` or `-test` APK; size, SHA-256 and build date always, and the
  clean commit of each desktop file.
  `tools/deploy-landing.sh` checks that the listed release exists and
  holds every file before it publishes.
* **Uploading the release.** Android, Linux and Windows each make a file
  called `SHA256SUMS`: upload them as `SHA256SUMS-android`,
  `SHA256SUMS-linux` and `SHA256SUMS-windows`. Only release builds: the
  APKs from `tools/release/build-apk.sh` without `-ft`/`-test`, the
  desktop files from `tools/release/build-desktop.sh` (branch
  `feat/desktop-packaging` until it merges). Then fill
  `published.json` (kind, name, bytes, sha256, built, and commit for
  desktop files), commit it, and deploy.
* The encrypted chat stays the first way for the family (decision 2): the
  guides start from "the file from the person helping you".
* **Owner, at the move (queue step 19).** Check the public page and the
  release pages again. If the page is redeployed, it is from this tree
  with `tools/heavy.sh bash tools/deploy-landing.sh`, by the owner.
