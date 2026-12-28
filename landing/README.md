# landing/

The project's GitHub Pages site, `https://<owner>.github.io/<name>/`: what
Daal is, guides in Persian and English, and the downloads. The repository
comes from one setting, `tools/release/repo.sh` (`DAAL_RELEASE_REPO`, else
`ReleaseRepo` in `publisher/deploy/cloudinit/artifacts.go`). The plan the
site was built from is `PLAN.md`.

## How it is made

Pages are React components, but React runs **only at build time**: each
page is rendered to finished HTML, one `index.html` per address, with a
static `<html lang dir>`, its own title and description. **The site ships
no JavaScript.** Folds are `<details>`. It reads the same with JavaScript
off, makes no request outside its own files (a Content-Security-Policy
in every page refuses anything else), and has no analytics.

Every page exists in Persian and English with the same slug:

| Page | Address |
|---|---|
| Home | `/daal/fa/`, `/daal/en/`; `/daal/` is a copy of the Persian home |
| I'm in Iran | `/daal/fa/iran/` |
| I'm helping from abroad | `/daal/fa/abroad/` |
| Install on Android / Windows / Linux | `/daal/fa/install/android/` … |
| Check a download (SHA-256) | `/daal/fa/verify/` |
| The `daal` command on Linux | `/daal/fa/linux-cli/` |
| Not found | `/daal/404.html` (both languages, absolute links) |

Persian is the default and first-class: right to left, Vazirmatn
self-hosted from `client-ui/src/assets/fonts/vazirmatn/` (declared only in
the Persian stylesheet, so English pages never fetch it; its licence,
`OFL.txt`, is copied next to it). Persian follows
`docs/style/farsi.md`; all text follows `docs/style/screen-text.md`.

The guides quote the app's own labels **by key** from the overlay the app
loads (`client-ui/src/i18n/{en,fa}.json`, then `d2/desktop`,
`d2/onboarding`, `d2/d2-extra`; see `src/labels.ts`). A renamed label
fails the build; an empty Persian value fails it too. Desktop labels that
exist only on the unmerged `feat/desktop-packaging` branch are in
`src/labels-pending.json` until it merges.

## Layout

```
landing/
  PLAN.md                 # the site plan (owner decisions of 2026-12-17)
  build.mjs               # the build: SSR-builds src/render.tsx, writes the pages, checks them
  check-downloads.mjs     # the PUB-DL rules for the catalog; deploy-landing.sh runs it
  check-text.mjs          # text rules (Persian, claims, personal data, fa/en parity, built pages)
  check-size.mjs          # weight budgets on the built site
  fixtures/catalog.preview.json   # made-up catalog for the preview, "fixture": true
  public/                 # favicons, copied as they are
  shots/                  # guide screenshots (WebP), made by shots/make-shots.py
  src/
    render.tsx            # every page → HTML (build time only)
    layout.tsx            # <html>, head, header, footer
    pages/*.tsx           # one component per page, both languages side by side
    downloads.tsx         # the download cards
    shots.tsx             # the screenshots: size, alt text, the <Shot> image
    catalog.ts            # reads the catalog, download addresses
    kinds.mjs             # the kinds of file and their exact names (one place)
    size.mjs              # a file size as the page shows it (binary MB)
    labels.ts             # the app's labels by key
    labels-pending.json   # desktop labels not merged yet
    text-rules.mjs        # banned words and claims, the preview banner
    published.json        # the files the page offers (v0.3.0 since 2026-12-28)
    styles/base.css       # every page; logical properties only
    styles/fa.css         # Persian pages only: the font
  vite.config.ts          # base, aliases, the fixture switch
```

## Build / preview

Heavy jobs go through `tools/heavy.sh`, one at a time.

```bash
tools/heavy.sh npm --prefix landing ci
tools/heavy.sh npm --prefix landing run build        # → landing/dist/
DAAL_LANDING_FIXTURE=1 tools/heavy.sh npm --prefix landing run build   # → landing/dist-preview/
npm --prefix landing run preview                      # dist/ on http://127.0.0.1:4173/daal/
DAAL_LANDING_FIXTURE=1 npm --prefix landing run preview   # dist-preview/
```

The preview (`DAAL_LANDING_FIXTURE=1`) reads
`fixtures/catalog.preview.json` instead of `src/published.json`, shows
"Preview: these files are not real." on every page, shows the Linux files (offered only after
the Linux walk), and writes to `dist-preview/`, never
`dist/`. `published.json` lists only files of a published release;
`tools/deploy-landing.sh` refuses to run with `DAAL_LANDING_FIXTURE` set.

Every build checks what it built and fails on a problem: text rules,
fa/en structure, `lang`/`dir`, no script, no outside asset, every local
address present, the preview banner exactly where it belongs, and the
weight budgets (no JavaScript; each page's HTML and CSS under 20 KB
gzipped, under 60 KB with images, screenshots included; the font not
counted). Every screenshot in `shots/` is listed in `src/shots.tsx` with
its width and height, and the build checks both. `node --test
landing/check-downloads.test.mjs landing/check-text.test.mjs` runs in
`tools/hooks/pre-push` (no `npm ci` needed for them).

A deny-list of names is never written into the repository; to check for
names too, set `DAAL_LANDING_DENYLIST` to a file outside it.

## What the page offers (PUB-DL)

The page offers exactly the files in `src/published.json`, and nothing
else. Today it lists the seven files of v0.3.0. With an empty list the
page offers no download and says to get Daal from the person helping you.

```json
{
  "tag": "v0.3.0",
  "files": [
    {"platform": "android", "kind": "apk-arm64", "name": "daal-0.3.0-abc1234-arm64.apk",
     "label": "Android, most phones", "bytes": 30313455, "sha256": "<64 hex>", "built": "2026-12-17"}
  ]
}
```

`node landing/check-downloads.mjs` checks it:

* Android files. **Windows files only once a connect through a relay on
  Windows is recorded** (`WINDOWS_CONNECT_WALKED` in `src/kinds.mjs`; set
  2026-12-17 from `docs/desktop-m5-results.md`, Windows item 2). With it
  empty the Windows install page says "Not ready yet" and no guide links
  to it. **Linux files only once
  the packaged files (the deb, and the AppImage if offered) are walked
  through a relay** (desktop packaging spec M2.3 accept run and the M5
  Linux items): `LINUX_PACKAGE_WALKED` in the same file, set 2026-12-28
  from `docs/desktop-m5-results.md`, M8. With it
  empty the Linux guide says to get the file from the person helping
  you. macOS and iOS are refused: no data plane
  (`docs/platform-reality.md`).
* Never a desktop file built before 2026-08-18 (those builds could say
  "Connected" while traffic went out in the clear), and never one built
  before 2026-12-16 (before desktop proxy mode, #55, desktop builds
  connect nothing).
* Every file has a **kind** (`src/kinds.mjs`): `apk-arm64`, `apk-arm32`,
  `win-full`, `win-small`, `deb`, `rpm`, `appimage`. The kind fixes the
  platform and the exact file name for the tag's version, and which file
  is the card's main button (arm64, the full Windows installer, the deb).
  One file per kind.
* No `-ft` (field test) or `-test` (candidate words) APK, no `-dirty`
  commit. Desktop file names carry no commit, so each desktop file names
  it in `"commit"` (7 to 40 hex characters; a dirty tree has none).
* Every file has its size, SHA-256 and build date; the page shows the
  SHA-256 under each file and on the check page.
* The preview catalog (`"fixture": true`) is refused.

`tools/deploy-landing.sh` also checks the real release (`gh release
view`): the tag exists, is not a draft, and holds every listed file with
the listed size. Add a file to the list only after it is published.
The release commit fills `published.json`; its test only asks that the
list passes this check and is never the preview catalog.

Release notes for the files themselves: Android, Linux and Windows each
make a file called `SHA256SUMS`; one release cannot hold three assets
with one name, so upload them as `SHA256SUMS-android`, `-linux`,
`-windows` (the page does not depend on them). A published file is never
replaced: a rebuild needs a new version.

The encrypted chat stays the first way to get the app: every guide
starts from "the file from the person helping you", and the page says
Daal is in no store.

## Deploying to GitHub Pages

Only the owner publishes. We use the **`gh-pages` branch** method (not
`/docs` on main) because `docs/` already holds the project's
documentation.

`tools/deploy-landing.sh` builds through a temporary git worktree, so the
working tree is never touched:

```bash
tools/heavy.sh bash tools/deploy-landing.sh --dry-run # check + build only
tools/heavy.sh bash tools/deploy-landing.sh           # build + commit gh-pages, asks before pushing
```

First-time setup on github.com (only once per repo):

```
Settings → Pages → Source: "Deploy from a branch"
                → Branch: gh-pages / (root) → Save
```

This deploy path does **not** depend on GitHub Actions.
