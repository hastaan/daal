# landing/

Standalone Vite + React build for the project's GitHub Pages site,
`https://<owner>.github.io/<name>/`. The repository comes from one setting,
`tools/release/repo.sh` (`DAAL_RELEASE_REPO`, else `ReleaseRepo` in
`publisher/deploy/cloudinit/artifacts.go`).

## Why a separate project (not part of `client-ui/`)?

`client-ui/` is the in-app shell that ships inside the Tauri / Android / iOS
binary. It assumes Tauri's IPC bridge, the connection state machine, and the
i18n harness. The landing/download page needs **none** of that — it's a static
brochure with download links.

Mixing them would force every visitor of the landing page to pull the
full in-app bundle (~344 KB + Tauri stubs). Splitting keeps the landing page
under 80 KB gzipped while sharing the same design tokens and brand assets via
the `@branding` alias (`../client-shared/branding/`).

## Layout

```
landing/
  index.html              # entry; <title>, OG tags, favicon links
  public/                 # static files (favicon.svg)
  src/
    main.tsx              # createRoot
    App.tsx               # one-page layout
    published.json        # the files the page offers (empty today); checked by check-downloads.mjs
    downloads.ts          # download addresses, built from published.json and the repository setting
    styles.css            # tokens copied from client-ui/src/design/tokens.css
    vite-env.d.ts         # module declarations for `@branding/...?url`
  vite.config.ts          # base = '/<repository name>/' (set VITE_BASE='/' for dev/preview)
  check-downloads.mjs     # the PUB-DL rules; deploy-landing.sh runs it
  tsconfig.json
  package.json
```

## Build / preview

```bash
cd landing
npm install
npm run build      # → dist/
npm run preview    # serves dist/ on http://localhost:4173
```

For local dev with hot reload:

```bash
VITE_BASE=/ npm run dev
# opens at http://127.0.0.1:1421/
```

## What the page offers (PUB-DL)

The page offers exactly the files in `src/published.json`, and nothing
else. Today the list is empty, so the page offers no download.

```json
{
  "tag": "v0.3.0",
  "files": [
    {"platform": "android", "name": "daal-0.3.0-abc1234-arm64.apk", "label": "Android phones",
     "bytes": 41000000, "sha256": "<64 hex>", "built": "2026-12-09"}
  ]
}
```

`node landing/check-downloads.mjs` checks it (tests:
`node --test landing/check-downloads.test.mjs`):

* only Android files: the desktop and iOS apps carry no traffic
  (`docs/platform-reality.md`);
* never a desktop file built before 2026-08-18: those builds could say
  "Connected" while traffic went out in the clear;
* every file has its size, SHA-256 and build date; the page shows the
  SHA-256.

`tools/deploy-landing.sh` also checks the real release (`gh release view`):
the tag exists, is not a draft, and holds every listed file with the
listed size. Add a file to the list only after it is published.

The family gets the app as an attachment in an end-to-end encrypted chat,
never from this page (finish plan, decision 2).

## Deploying to GitHub Pages

We use the **`gh-pages` branch** method (not `/docs` on main) because
`docs/` already contains markdown documentation that must not collide
with the static landing site.

The helper `tools/deploy-landing.sh` does the whole dance via a
temporary git worktree, so the working tree of `main` is never touched:

```bash
bash tools/deploy-landing.sh           # build + commit + push gh-pages
bash tools/deploy-landing.sh --dry-run # build only, skip git work
```

First-time setup on github.com (only once per repo):

```
Settings → Pages → Source: "Deploy from a branch"
                → Branch: gh-pages / (root) → Save
```

After the first push the site goes live in about a minute.

This deploy path does **not** depend on GitHub Actions, so it works even
while the Actions queue is throttled.
