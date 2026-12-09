# Daal

Daal (Persian: **دال**) is an anti-censorship app for Android and a way
for someone abroad to run a private relay for their own family from
their phone. The person abroad (the publisher) rents a small server from
the app, and gives each family member a signed connection file. The
family member's phone connects through that relay.

It is in a closed family test. It is not a public product.

## What works, and on what

| Platform | Carries traffic? | Notes |
| --- | --- | --- |
| Android | Yes | The only platform with a working connection, and the only one tested on real phones. |
| Linux, Windows, macOS desktop | No | The desktop app builds, but it has no working connection. It refuses to connect rather than pretend. |
| iOS | No | There is no iOS app in this repository. |

The details, with the files behind each claim, are in
`docs/platform-reality.md`.

## Getting the app

There are no public downloads. During the family test, the app is sent
directly, as an attachment in an end-to-end encrypted chat, from an
account the person already knows. Do not install a Daal file from any
other source, including any old file on a download page: an app like
this is worth copying with something harmful inside.

The Android build is made by `tools/release/build-apk.sh`, which signs
with the project's key and refuses the debug key. How a build is made
and checked: `docs/release-runbook.md`.

## Tests and checks

The gate is `tools/hooks/pre-push`. Turn it on in a fresh clone with:

```bash
git config core.hooksPath tools/hooks
```

The same gate runs on GitHub Actions (`.github/workflows/gate.yml`) on
every push to `main`, on every pull request, and once a night.

The root script runs the parts by hand:

```bash
./daal doctor
./daal test
DAAL_RELEASE_STRICT=1 ./daal release-check
```

Heavy jobs on a small machine go through `tools/heavy.sh`, which runs
one at a time. The end-to-end test lab is in `test-rigs/worldbox/`.

## Where things are

- `core/`: the Go engine and its C ABI (`specs/engine-abi-v1.md`).
- `bundle/go/`: the signed connection file format and its checks.
- `publisher/` and `cmd/daal-deploy/`: the relay tools the publisher app
  runs (renting, setting up, managing a relay).
- `cmd/daal-relay-mgmt/`, `cmd/daal-relay-health/`: the programs that
  run on a relay.
- `client-ui/`: the React screens, the same on every platform.
- `client-shell/tauri/`: the Rust and Tauri app around the screens,
  with `daal-wizard` (the publisher's logic) and the Android parts.
- `specs/`: formats and protocols. `docs/`: plans, runbooks, checklists.
- `development-phases/`: the history of the project's phases.

## Papers to read first

- `docs/backlog-finish.md`: the current work list and the owner's
  decisions.
- `docs/release-runbook.md`: how a relay release and an APK are made.
- `docs/phone-checklist.md`: what to check on a phone before a build is
  handed over.
- `docs/family-relay-recipe.md`: the order to set up a relay for family.
- `docs/build-and-release.md`: the build script and the version numbers.
