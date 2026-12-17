# Daal build and release

One contract for building and releasing: the root `./daal` script.

**Where the gates run.** The gate is `tools/hooks/pre-push`. A fresh
clone has it switched off until you run `git config core.hooksPath
tools/hooks`. The same gate runs on GitHub Actions
(`.github/workflows/gate.yml`): on every push to `main`, on every pull
request, and once a night, so a test that goes red on its own (a fixture
signed at a fixed date) is noticed on the day. The old AppVeyor pipeline
built desktop installers that cannot carry traffic and ran no tests; it
is retired (owner's decision 6, finish plan wave 2).

## Quick start

```bash
./daal doctor          # check Go / Cargo / Node / npm / git
./daal test            # run all Go + Rust test suites
./daal build           # build engine + CLIs + Tauri desktop (slow)
./daal package         # collect artifacts under build/release/
./daal release-check   # verify ABI=76, engine version, no bad imports, no field-test engine
./daal manifest        # print build/release/manifest.json
```

Each subcommand can be run independently. The pre-push hook and CI run
`./daal test`, `./daal release-check` and the gates for you; run
`release-check` again with `DAAL_RELEASE_STRICT=1` before a release. On
this laptop, run heavy jobs through `tools/heavy.sh`, which
lets one run at a time.

By default, `test` and `build` are strict: Rust parity failures and Tauri
failures fail the command. During local bring-up only, a developer can opt
into partial behavior with `DAAL_ALLOW_BUNDLE_RS_WARN=1` or
`DAAL_ALLOW_PARTIAL_BUILD=1`.

There is no Android target in `cmd_build`. The Android app is built by
`tools/release/build-apk.sh` (see `docs/release-runbook.md`, Part 3).
`npm run android:dev` and a hand `tauri android build` run none of the
library checks and no path rewriting; only `tools/release/build-apk.sh`,
its `--dry-run` and the pre-push hook do. Never hand out a file built
those other ways (ANDROID-DEV-NO-CHECKS).

The script sets one writable default for Go build state:

```bash
GOCACHE=~/.cache/daal-go-build
```

Desktop packaging defaults to a Linux `.deb` bundle because AppImage packaging needs a less restricted host filesystem than the project sandbox provides. Override it on a full release host:

```bash
DAAL_TAURI_BUNDLES="deb,appimage" ./daal build
```

## The field-test build (`nofieldtest`)

Test mode (`specs/field-test-v1.md`) records what happens on a TEST phone
and sends sealed report bundles to the owner's report inbox. It must
never reach a family phone, so it is a compile-time choice:

- **Every shipped engine is built with the Go tag `nofieldtest`, the
  default.** `tools/build-engine-android.sh`, `tools/build-engine-ios.sh`
  and `./daal build` add it unless `DAAL_FIELD_TEST=1` is set in so many
  words. Under it `core/fieldtest` is a stub (`Compiled = false`) and the
  three `engine_fieldtest_*` exports answer "not compiled".
- **A field-test engine carries the sentinel string
  `daal-fieldtest-compiled-v1`** (in its status JSON, so the linker keeps
  it). A release engine never does.
- **The field-test APK:** `DAAL_FIELD_TEST=1 tools/release/build-apk.sh`.
  The script reads the variable once, before it cleans its environment,
  and hands it to the engine step explicitly. Settings shows the commit
  with `-ft` (e.g. `0.3.0 (676b630-ft)`), the files are named
  `daal-<version>-<commit>-ft-<arm64|arm32>.apk` in a folder ending in
  `-ft`, and every `libdaalcore.so` in the APK must carry the sentinel.
  Without the variable the script refuses an APK whose engine carries it.
  `--self-test` covers both directions on fixture APKs.
- **`./daal release-check`** fails when the sentinel is in
  `build/libdaalcore.so`, `client-shell/tauri/src-tauri/resources/libdaalcore.so`
  or any `gen/android/**/jniLibs/**/libdaalcore.so`. `build/test/` is
  exempt: `./daal test` builds its engine WITHOUT `nofieldtest` on
  purpose, as every `go test` and the rig's lab client do, so the source's
  own tests cover the field-test code. With `DAAL_FIELD_TEST=1` the
  check lists the field-test engines instead of failing.
- **CI** (`.github/workflows/gate.yml`, step "Engine field-test flag")
  vets `core` with and without `nofieldtest`, builds the c-shared engine
  both ways, and checks that the sentinel is absent from the first,
  present in the second, and that both export the same calls. The
  pre-push hook vets `-tags nofieldtest` and `-tags cshared,nofieldtest`
  too.
- **The redaction gate** `tools/check-fieldtest-redaction.sh` (pre-push)
  builds every kind of bundle a test-mode engine makes, from a store
  holding every secret and relay address a phone can hold, and fails if
  any of them, or any address but the tester's own, comes out.

Removing test mode for the release is the default: build without the
opt-in and stop marking testers. Deleting the code later means deleting
`core/fieldtest`, the `fieldtest*.go` files in `core/abi` and the hooks
`specs/field-test-v1.md` §13 L2 names.

## Versioning layers

| Layer            | Source             | Bump when                                                        |
|------------------|--------------------|------------------------------------------------------------------|
| Engine version   | `core/abi/abi.go`  | ABI changes (new C-shared symbol, signature change). Currently `daal-core 0.9.0+v3-share`. |
| SBP spec_version | `bundle/go/...`    | RelayPack format changes. Currently `4`.                         |
| App version      | `VERSION` and `client-shell/tauri/src-tauri/tauri.conf.json`, kept equal | Each build that goes to anyone. Currently `0.3.0`. |
| Build manifest   | `build/release/manifest.json` (generated) | Every `./daal package` run.                |

The first three are independent. Bumping the app version does NOT bump the engine or SBP version. Bumping the engine ABI MUST be a separate phase and is gated by `release-check`.

## Releasing

Two things are released, each with its own procedure in
`docs/release-runbook.md`:

- **A relay release** (`relay-vX.Y.Z`): the three programs a relay
  downloads at its first boot, signed with the release key and published
  as two GitHub releases. Part 1 of the runbook.
- **The Android app**: built and signed by `tools/release/build-apk.sh`.
  Handed over directly in an end-to-end encrypted chat (owner's decision
  2), and, since the owner decision of 2026-12-17, also offered on the
  download page once release v0.3.0 exists (`landing/README.md`, PUB-DL).
  Part 3 of the runbook.

Desktop installers: since desktop proxy mode (2026-12-16, #55) the
desktop app carries traffic through the system proxy
(`docs/platform-reality.md`). Linux and Windows files go into release
v0.3.0 with the Android files (owner decision of 2026-12-17); their
packaging is `specs/desktop-packaging-v1.md` (branch
`feat/desktop-packaging`). The download page offers Windows files only
after a connect through a relay on Windows is recorded (recorded
2026-12-17, `WINDOWS_CONNECT_WALKED` in `landing/src/kinds.mjs`).

For the app version: raise `VERSION` and the `version` in
`client-shell/tauri/src-tauri/tauri.conf.json` together, write the
`CHANGELOG.md` section, and run:

```bash
./daal test
DAAL_RELEASE_STRICT=1 ./daal release-check
```

Nothing is pushed to the public repository automatically. A push is a
person's decision, made when a release is ready.

## What `release-check` enforces

- **Engine version pinned.** `daal-core 0.9.0+v3-share` must appear in `core/` or `specs/`.
- **Asymmetric module guard.** `core/` and `bundle/` must NOT import `daal/publisher`.
- **Locked invariant 52.** No `daal/publisher/directory` references anywhere (FRP-13 closure).
- **Locked invariant 47.** No `CellAdminScreen` / `ModifierAdminScreen` / `publisherAdmin` references anywhere in the tree. This was Android-specific when written; since the Compose tree was removed (`daal:405-407`) it greps every `.kt` / `.java` / `.ts` / `.tsx` / `.rs` source file.
- **`spec_version=4`** pinned in specs / bundle.
- **ABI symbol count.** `nm -D --defined-only` must show 76 `engine_*` exported symbols (the same in both builds: the three `engine_fieldtest_*` exports exist under `nofieldtest` too) in each engine `.so` it counts — the authoritative ledger is at the end of `specs/engine-abi-v1.md`. It never reads the tracked copy under `client-shell/tauri/src-tauri/resources/`. In the pre-push hook (`DAAL_GATE=1`) and in CI it counts only `build/test/libdaalcore.so`, the engine `./daal test` just built, and fails when that engine is missing. Run by hand, it counts every engine present (`build/libdaalcore.so` and `build/test/libdaalcore.so`), and with none it warns, which is not a pass (`DAAL_RELEASE_STRICT=1` makes that a failure). A missing `nm` with an engine present always fails.
- **No field-test engine where a release engine belongs.** The sentinel `daal-fieldtest-compiled-v1` must not be in `build/libdaalcore.so`, the desktop `resources/libdaalcore.so` or any Android `jniLibs` engine; `build/test/` is exempt; `DAAL_FIELD_TEST=1` turns the failure into a list (see "The field-test build").
- **Working tree clean.** A dirty tree is a warn, not a fail — but a dirty tree on a release tag is a problem you should fix.

Set `DAAL_RELEASE_STRICT=1` for release cuts. Strict mode turns a dirty tree or missing built engine binary into a hard failure.

A failure (`exit 2`) means a locked invariant was violated and the release MUST NOT ship.

## What runs where

| | your machine | GitHub Actions (`gate.yml`) |
|-|-|-|
| `./daal doctor` | yes | no |
| `./daal test` | yes, through the pre-push hook | yes |
| the gate scripts under `tools/` | yes, through the pre-push hook | yes |
| the end-to-end rig, quick plan | yes, through the pre-push hook | yes |
| `./daal release-check` | yes, through the pre-push hook; by hand with `DAAL_RELEASE_STRICT=1` for releases | yes |
| the APK | `tools/release/build-apk.sh`, by the lead, with the key from outside the tree | no |
| a relay release | `tools/release/<tag>.sh`, by the owner | no (CI downloads the published tag) |

## What's NOT here

- **Desktop signing.** No Windows Authenticode or macOS signing is set up: the Windows installers are unsigned (SmartScreen shows "More info → Run anyway"; packaging spec §1 decision 7).
- **Reproducible builds.** The relay programs are reproducible for one Go version (`tools/release/README.md`). The Android app is not yet reproducible.

End — root build script, CI and the release runbook.
