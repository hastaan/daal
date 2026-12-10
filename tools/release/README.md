# Relay artefact releases

`relay-release.sh --tag <tag>` builds the three programs a relay downloads
at its first boot (`sing-box`, `daal-relay-health`, `daal-relay-mgmt`),
signs each with the release key and stages them, for every release from
relay-v1.7.0 on. `relay-v1.7.0.sh` is the same script with the tag filled
in. `relay-v1.6.0.sh` and `relay-v1.5.1.sh` are kept as the record of
those releases. Their upload only adds a missing file to a release that
is there, and only when the tree pins that tag and the file has the
pinned bytes; a missing release is never made again.

```
DAAL_RELEASE_KEY=/outside/the/tree/release.key \
  bash tools/release/relay-release.sh --tag relay-v1.7.0                 # build + sign + stage. Nothing leaves the machine.
bash tools/release/relay-release.sh --tag relay-v1.7.0 --upload        # publish what is staged (no rebuild)
bash tools/release/relay-release.sh --tag relay-v1.7.0 --check-published
bash tools/release/test/run.sh                                         # the tests, with a fake gh and a fake go
```

Staging writes to `dist-release/<tag>/` (or `DAAL_RELEASE_OUT`): the
three files, their `.sig`, `.sig.hex` and `.sha256`, `SHA256SUMS`,
`SOURCE_COMMIT` (the commit built from, with ` dirty` after it when the
tree had uncommitted changes), `TAG` (the tag it was staged for;
`--upload`, `--check-published` and `pin-bump.py --tag` refuse another
tag), `toolchain.txt`, `release-notes.md` and
`artifacts.snippet.go` (for reading; `pin-bump.py` takes the values from
the `.sha256` and `.sig.hex` files). `--sing-box-from FILE` takes sing-box
from a local file instead of the vendored tarball; its hash must be the
one pinned in `artifacts.go`. A folder that already holds a staging is
not built over unless `--restage` is given: its files may be the ones
that were proven.

`keygen.sh DIR` makes a release key pair in a folder outside the project
(it refuses one inside). The real key's public half is
`cloudinit.DaalReleasePubKeyPEM`; changing it orphans every artefact ever
signed. For a test, make a throwaway key in a scratch folder: staging with
it works and says "Signed with the pinned release key: no"; `--upload`
and `pin-bump.py --tag` refuse such files.

`repo.sh` prints the GitHub repository every script uses:
`DAAL_RELEASE_REPO` when set, else `ReleaseRepo` in `artifacts.go`.

## Rules

* **A published file is never replaced.** A pin is (address, SHA-256,
  signature). New bytes under an old address break every relay set up
  from the old hash (CI stages the published files by those addresses)
  and let a cache answer a new pin with the old bytes, which the box
  refuses on a server somebody is already paying for. `--upload`
  (through `publish.sh`) therefore compares each published file with the
  staged one: the same bytes are left alone, a missing file is added,
  and other bytes stop the upload of both tags before anything is sent.
  A release that is still a draft (an upload that was stopped half way)
  is refused too, by `--upload` and `--check-published`: nothing in it is
  public. Delete the draft on GitHub and upload again.
  gh's overwrite flag appears nowhere in this folder; the tests check
  that. A release that changes bytes gets a new tag.
* **The tag sits on the commit the programs were built from.** `--upload`
  creates the release with `gh release create --target <source commit>`
  and the notes name that commit. It refuses files built from a tree with
  uncommitted changes, files not signed with the pinned key, and a tag
  that already exists on another commit (whether or not the release is
  there). The source commit must already
  be on GitHub (push it first; it still pins the old release, so CI stays
  green). In a repository where the source is not published yet, pass
  `--tag-commit <stub commit>`: the notes then say the tag marks a stub
  and name the true source commit.
* **The build is reproducible, for one toolchain.** `-trimpath
  -buildvcs=false -ldflags="-s -w"`, `CGO_ENABLED=0`: the same tree under
  the same `go version` gives the same bytes at any path, and Ed25519
  signatures are deterministic. A different Go patch release gives
  different bytes (relay-v1.5.0 was go1.26.0; the same source under
  go1.26.8 hashes differently). The build runs with `GOFLAGS` cleared,
  `GOWORK=off` and `GOTOOLCHAIN=local`, so nothing in the shell changes
  what is compiled, and it refuses a `GOFLAGS` set with `go env -w`. The
  toolchain and those settings are written to `toolchain.txt`. From relay-v1.7.0 on, `daal-relay-mgmt` also gets
  `-X main.relayRelease=<tag>`, so a relay states its release in
  `/identity`; `-trimpath` keeps the flag out of the build information.
* **`daal-relay-mgmt` must be built from the tree the publisher is built
  from.** The two halves of the management API are released on opposite
  sides of this pin (see RELEASE COUPLING in `artifacts.go`). Any change
  under `cmd/daal-relay-mgmt/` after the script ran means: run it again.
* **So must `daal-relay-health`.** It is the box half of the
  authenticated bootstrap (`publisher/deploy/health/bootstrap.go`, spec
  `daal-relay-mgmt-v1.md` §2.1). Any change under `cmd/daal-relay-health/`
  or `publisher/deploy/health/` after the script ran means: run it again.

## The pin bump

One commit. Everything below moves together; a test or the end-to-end rig
fails on any half alone. `python3 tools/release/pin-bump.py --tag <tag>`
makes the edits of steps 1 to 4 from the staged files (it asserts every
edit, and uploads, commits and tests nothing); 5 to 9 are by hand.
`docs/release-runbook.md`, Part 1, is the order for the lead and owner.

1. `publisher/deploy/cloudinit/artifacts.go`: the `Sha256` and `SigHex`
   of every artefact entry, and `PinnedRelayRelease`. The download
   addresses come from `mirrorsFor(PinnedRelayRelease, ...)`, so they
   move with it. The staged files must verify against
   `DaalReleasePubKeyPEM`. Edit the RELEASE COUPLING notes by hand.
2. `client-ui/src/publisher/extraFamilies.ts`:
   `RELEASED_RELAY_SERVES_EXTRA_FAMILIES` must already be true (checked).
3. `test-rigs/worldbox/known-findings.json`: the `box=pinned` entries
   this release fixes (`RELEASED_FINDINGS` in `pin-bump.py`; it stops if
   there are such entries and the list is empty).
4. Everything that names the tag or staging folder of the pinned
   artefacts (`TAGGED` in `pin-bump.py`): `daal`, the rig's `run.sh`,
   `driver/run.go`, `README.md` and the int2 repro, the mux test, the
   cloud-init and cover-SNI tests, and `.github/workflows/gate.yml`.
   History lines in `KEEP` are left as they are. The places that name
   the release before the pinned one (`PREVIOUS`: `PREVIOUS_RELEASE` in
   gate.yml, the rig's `previous.*` default in `e2e.sh` and the lines
   that name it in `run.sh` and the rig README) get the OUTGOING tag.
5. The golden that embeds the pins: `TestRender_GoldenSHA256` in
   `publisher/deploy/cloudinit/template_test.go`; run
   `(cd publisher/deploy && go test ./cloudinit/)` and set `want` to the
   hash it prints, with a dated line saying why. Add the words of that
   line that name the tag (for example "the pin bump to relay-v1.7.0") to
   `KEEP` in `pin-bump.py`, so the next bump leaves the history alone
   (`tools/release/test/run.sh` checks it).
6. **Prove it before uploading.** With 1 to 5 applied, the rig's
   "pinned" box downloads from `dist-release/<tag>/`:
   `./daal test`, then `./daal e2e full`. The release worlds must be
   green.
7. Then `relay-release.sh --tag <tag> --upload`. It uploads the staged,
   proven files, nothing rebuilt.
8. Rebuild everything that EMBEDS the pins: `daal-deploy`, the publisher
   library the apps load (`libdaal_deploy.so`, through the APK script)
   and the desktop build. An app built before the commit provisions
   relays from the old pins whatever the tree says.
9. A relay cannot be upgraded. Relays built from an older release keep
   it until they are rebuilt; the health panel says so in Details.

### Moving the repository, adding a second host

Neither needs a new tag: the bytes and their signatures stay the same.

```
python3 tools/release/pin-bump.py --repo NEW_OWNER/NAME
python3 tools/release/pin-bump.py --second-host 'https://HOST/PATH/{tag}/{file}'
```

`--second-host` refuses an address that is not https, lacks `{tag}` or
`{file}`, or is on GitHub (unless `--github-for-now`, the stopgap of
2026-12-10). `--repo` refuses the repository the GitHub second host
names unless `--second-host` moves it in the same run (runbook Part 7
step 2). Both change the first-boot file, so step 5
(the golden) and step 8 (rebuild what embeds the pins) follow, and the
files must already be at the new place before the commit is pushed.
`docs/release-runbook.md`, Part 6, has the order.

## What relay-v1.7.0 carries (since relay-v1.6.0)

The formats are in `specs/relay-v1.7.0.md`. In short: certificate renewal (and
rotate-tls keeps the relay's site name instead of adding the cover host),
the site name for ws-in, `relay_release` and
three more members in `/identity`, address-verb nonces kept across a
restart, anytls padding drawn again on rotate-tls, ws ALPN `http/1.1`,
sing-box log level `fatal` and no HTTP error log. `sing-box` is
byte-identical to relay-v1.6.0's. The first-boot file changes (site name,
logs, SSH host key) reach every new relay whatever the pin.

## What relay-v1.6.0 carries (since relay-v1.5.1)

Built with go1.26.8, like relay-v1.5.1. `sing-box` is byte-identical to
relay-v1.5.1's (same tarball, same signature). Not a protocol break: a
publisher from this tree still manages a relay-v1.5.1 box (see RELEASE
COUPLING in `artifacts.go` for what such a box lacks).

| change | where | add-on / finding |
|---|---|---|
| the CDN door: `POST /cdn`, the `ws-cdn-in` inbound kept in step with provision and revoke, the `cdn` capability on `/health` | `cmd/daal-relay-mgmt` (`singbox_cdn.go`, `main.go`, `families.go`, `singbox_users.go`) | add-on 2 |
| the door's port opened at the box firewall to Cloudflare's ranges only, and closed again on disable | `singbox_cdn_ufw.go` | add-on 2 |
| a bound standby address is `scope link`: answered on, never a source | `address.go` | add-on 1 |
| rotate-tls gives a `CN=daal-relay` certificate a neutral subject; the mgmt certificate is `CN=localhost`; a 401 names no scheme | `tlscert.go`, `main.go` | review C1 |
| `daal-relay-health` rebuilt: it links `publisher/deploy/health`, which gained `ways.go` (bootstrap unchanged) | `publisher/deploy/health` | — |

Template-only (fresh relays, whatever the pin): `hostname: ubuntu`, the
data-plane certificate's subject, the optional `CDNUFWRules`.

## What relay-v1.5.1 carries (since relay-v1.5.0)

| change | where | finding / backlog |
|---|---|---|
| shadowsocks, anytls, tuic on the box | `cmd/daal-relay-mgmt` (`families.go`, `singbox_*.go`) | F-002 |
| a relay binds and opens only the families it serves | `families.go` + cloud-init | FAM-4, W5-1 |
| mutating tokens are single-use | `main.go` | LC-1 |
| **token format v2: the signature covers the relay (its mgmt TLS fingerprint), method, path and body** — v1 refused | `main.go` (`tokenSigningInput`), `publisher/deploy/mgmt/token.go` | LC-1 residual, TW-12 |
| `alpn` written into `naive-in` (no start-up race) | `singbox_users.go` | INT-2 |
| one in-process reload per verb | `main.go`, cloud-init | INT-O1 |
| `rotate-tls` re-issues the TLS certificate for the new cover host, same key | `tlscert.go` | LC-3 remainder, TW-11 |
| `GET /identity` | `identity.go` | F-005 (another lane; rides this release) |

Not in the artefacts, but minted differently from the same commit on: the
naive outbound carries `udp_over_tcp` (FAM-6 / TW-8). The released
sing-box already accepts it; packs must be re-minted to get it.
