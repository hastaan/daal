# Landing page v2: site plan

Branch `feat/landing-v2`, 2026-12-17. Owner decisions of 2026-12-17:
downloads for Android, Windows and Linux in one release (v0.3.0); two
guide paths; Persian and English, Persian first; static, no runtime
fetches; preview first, nothing published.

Nothing here is deployed. `tools/deploy-landing.sh` runs only with
`--dry-run`. No push, no gh-pages, no release, no tag.

---

## 1. Pages and addresses

Every page exists twice, with the same slug in both languages. Slugs are
ASCII so a link survives copying into any chat.

| Page | Persian | English |
|---|---|---|
| Home (what it is, two paths, downloads) | `/daal/fa/` | `/daal/en/` |
| I'm in Iran | `/daal/fa/iran/` | `/daal/en/iran/` |
| I'm helping from abroad | `/daal/fa/abroad/` | `/daal/en/abroad/` |
| Install on Android | `/daal/fa/install/android/` | `/daal/en/install/android/` |
| Install on Windows | `/daal/fa/install/windows/` | `/daal/en/install/windows/` |
| Install on Linux | `/daal/fa/install/linux/` | `/daal/en/install/linux/` |
| Check a download (SHA-256) | `/daal/fa/verify/` | `/daal/en/verify/` |
| The `daal` command on Linux | `/daal/fa/linux-cli/` | `/daal/en/linux-cli/` |
| Root | `/daal/` = a copy of the Persian home | |
| Not found | `/daal/404.html`, one line in both languages, links to both homes | |

**Default language: Persian.** `/daal/` serves the Persian home, with
`<link rel="canonical" href="/daal/fa/">` and `hreflang` alternates.
Why: the people who need the page most read Persian, and many are on old
phones and slow links. A first screen in their language with no redirect
is the fastest path. No language guessing: that needs JavaScript or a
redirect, both of which fail or cost a round trip where links are slow.
Helpers abroad find "English" in the first line of every page.

**Language switch.** A plain link at the top of every page to the same
page in the other language: «English» on Persian pages, «فارسی» on
English pages (`lang` and `hreflang` set on the link). English pages do
not declare the Vazirmatn `@font-face`, so the word «فارسی» draws in a
system font and the 111 KB font is never fetched there.

**How pages are made.** Pages stay React components (TSX), but React runs
only at build time: each page is rendered to finished HTML
(`react-dom/server`), one `index.html` per address, with a static
`<html lang="fa" dir="rtl">` or `<html lang="en" dir="ltr">`, its own
`<title>` and description. **No JavaScript is shipped.** Folds use
`<details>`. The page reads the same with JavaScript off (Tor Browser
"Safest") and does nothing on load.

Build rules that follow from nested pages:
- Public files are linked root-absolute (`/daal-favicon.ico`), so Vite adds
  the base. The `./` links in today's `index.html` break under `/fa/…`.
- Internal links are built from the base (`import.meta.env.BASE_URL`), never
  hard-coded.
- `appType: 'mpa'` for dev and preview, so a wrong path is a 404, not the
  home page.

## 2. Navigation

- **Header** (all pages): eagle + «دال» / "Daal" (to home), «در ایران هستم» /
  "I'm in Iran", «از خارج کمک می‌کنم» / "Helping from abroad",
  «دانلود» / "Download" (only when the catalog has files), language link.
  On a phone the links wrap to a second row. No menu button (no JS).
- **Home:** one line of what Daal is, then two large cards for the two
  paths, then Downloads, then "What Daal is and is not".
- **Guides:** a short step list. Each step names the exact app label.
  Problems are `<details>`, closed. Each guide ends with links to the
  install page for each platform and to "Check a download".
- **Footer:** GPL-3.0-or-later · source code (GitHub link) · «این صفحه
  آماری جمع نمی‌کند.» / "This page collects nothing." The Vazirmatn licence
  (OFL) is linked from the Persian footer.

## 3. Downloads

Source of truth: `landing/src/published.json`, read at build time. It
stays `{"tag":"","files":[]}` in every commit until the release exists.

### Platform cards (no detection, no JS)

Three cards in this order: Android, Windows, Linux. Each card has one
main button (the recommended file) and an «فایل‌های دیگر» / "Other files"
fold. A card with no files in the catalog is not shown.

| Platform | Main button | Other files | Line under the card |
|---|---|---|---|
| Android | `daal-<v>-<commit>-arm64.apk` "Most phones" / «بیشتر گوشی‌ها» | `…-arm32.apk` "Older phones, if the first one does not install" | Android 7 or newer |
| Windows | `Daal_<v>_x64-setup-full.exe` (WebView2 inside, works offline) | `Daal_<v>_x64-setup.exe` "Smaller. Needs internet to install." | Windows 10 and 11, 64-bit |
| Linux | `Daal_<v>_amd64.deb` "Ubuntu, Debian, Mint" | `Daal-<v>-1.x86_64.rpm` "Fedora, openSUSE"; `Daal_<v>_amd64.AppImage` "No install" | 64-bit, Ubuntu 22.04 / Debian 12 or newer |

The full Windows installer is the default because the small one installs
nothing on a PC without WebView2 that cannot reach Microsoft, which is
likely in Iran (packaging spec D3, §5.11).

Which file is "main" comes from its **kind** (see §6), not from the
catalog, so a catalog edit cannot change the advice by accident. The
visible bilingual labels live in the page; the catalog's `label` is an
English note for the release only.

Each card also says, once: computer = «فقط برای وصل شدن؛ سرور را با برنامهٔ
اندروید راه بیندازید.» / "For connecting. Set up servers with the Android
app."

### What each file shows

- Button: platform label + size («۳۰ مگابایت» / "30 MB") + version.
- Under it a `<details>` «SHA-256»: the full 64-character hash in a
  monospace, `dir="ltr"`, selectable block that may wrap; the build date;
  a link to "Check a download".
- One small link under all cards: "All files on GitHub" (the release page).

### When the catalog is empty (today)

- Downloads section: one line, «فعلاً فایلی اینجا نیست. دال را از کسی بگیرید
  که به شما کمک می‌کند.» / "No downloads here yet. Get Daal from the person
  helping you."
- The header "Download" link is hidden.
- Install pages still render; their first step says to get the file from
  the person helping you. No dead link anywhere.

### Download source, said plainly

Links go to `github.com/<repo>/releases/download/<tag>/<file>`, which may
be blocked or slow inside Iran. The Iran guide starts from "the file you
were sent"; the page never promises that a download works from Iran.

### Release-side notes (for the release, not the page)

- Android, Linux and Windows each make a file called `SHA256SUMS`. One
  release cannot hold three assets with that name: upload them as
  `SHA256SUMS-android`, `SHA256SUMS-linux`, `SHA256SUMS-windows` (or one
  merged file). The page shows each file's hash from the catalog and does
  not depend on a sums file.
- A published file is never replaced. A rebuild at the same version needs
  a new version (desktop names carry no commit id).
- **Windows files go into the catalog only after a connect through a relay
  on Windows has passed** (packaging spec S3 / M5 item 2, proxy-mode §8
  Q3). Today only window, tray, hint and wipe are recorded for Windows.
- Signature checking (`SHA256SUMS.sig`) is not mentioned on the page until
  a desktop public key is published.

## 4. What Daal is and is not (home page)

One line under the logo:
«دال شما را از راه سروری که یکی از نزدیکانتان در خارج اجاره کرده به
اینترنت آزاد وصل می‌کند.» / "Daal connects you to the open internet through
a server that someone close to you rents abroad."

The paragraph (its own short section, the same on both homes):

> Daal connects you to the open internet through a server that someone you
> trust rents abroad. It encrypts the traffic between your device and that
> server and tries to make it look like ordinary web browsing. It does not
> hide that you use a server abroad, and it does not make you anonymous:
> the server and its hosting company see the names of the sites you open.
> It is not Tor. Daal collects nothing and sends no report by itself.

> دال شما را از راه سروری به اینترنت آزاد وصل می‌کند که کسی که به او اعتماد
> دارید در خارج اجاره کرده. ارتباط گوشی یا کامپیوتر شما با این سرور
> رمزگذاری می‌شود و دال سعی می‌کند آن را شبیه وب‌گردی معمولی نشان دهد. دال
> پنهان نمی‌کند که به سروری در خارج وصل هستید و شما را ناشناس نمی‌کند: سرور
> و شرکت میزبانی‌اش نام سایت‌هایی را که باز می‌کنید می‌بینند. دال Tor نیست.
> دال چیزی جمع نمی‌کند و خودش گزارشی نمی‌فرستد.

Behind «جزئیات» / "Details" (closed): on a computer only apps that use the
system proxy go through Daal; when Daal is not connected everything goes
out directly; if the international internet is cut completely Daal cannot
work. Source: `docs/threat-model/threat-model-v1.md` §2, §3, §6;
`specs/desktop-proxy-mode-v1.md`.

Never on the page: anonymous, untraceable, invisible, unblockable,
military-grade, "whole device protected", «ناشناس» as a promise,
«غیرقابل فیلتر».

## 5. Guides

Labels are quoted exactly as the app shows them. The page does not copy
them by hand: the build reads them by key from `client-ui/src/i18n`
(`en.json`, `fa.json`, `d2/*.json`, the same overlay as `lib/i18n.ts`),
so a renamed label changes the page or fails the build. Desktop-only keys
that exist only on `feat/desktop-packaging` sit in
`landing/src/labels-pending.json` until that branch merges, then move to
the same lookup. Below, "key" names the source.

Persian rules for guide text: `docs/style/farsi.md` (never «بزنید»; use
«انتخاب کنید» or no gesture at all; «کامپیوتر», never «رایانه»;
«فیلترشکن» for another VPN app; menu paths with «←»). Each step is one
line. Problems are folds.

### 5.1 I'm in Iran (`/iran/`)

1. **Get Daal.** Best: the app file from the person helping you, in an
   end-to-end encrypted chat. Or download it here and compare its SHA-256
   with the one they send you. → install pages, "Check a download".
2. **Choose who it is for.** "Who is this for?" / «دال برای چه کسی است؟»
   (`onboarding.branch.title`) → "I want to connect" / «می‌خواهم وصل شوم»
   (`onboarding.branch.recipient`).
3. **Add your file.** "Add my file" / «افزودن فایل» (`auto.add_file`) →
   "Choose a file" / «انتخاب فایل» (`add.choose.file`). Or open the file
   from the chat and pick Daal. Then "File added" / «فایل اضافه شد»
   (`add.done`).
   - No file yet: "No file yet? Send my address" / «فایل ندارید؟ آدرستان را
     بفرستید» (`auto.no_file_link`) → "Send address" / «ارسال آدرس»
     (`recipient.address.send`, phone) or "Copy address" / «کپی آدرس»
     (`recipient.address.copy`, computer). Send it to your helper.
4. **Check the words.** "Is this file from {name}?" / «این فایل را {name}
   فرستاده؟» (`trust.title`). Compare the words with the sender in a call
   in the same chat app, or in person. They match: "Yes, I know them" /
   «بله، او را می‌شناسم» (`trust.trust`). They don't: "No" / «نه»
   (`trust.cancel`).
5. **Connect.** "Connect" / «اتصال» (`conn.connect`). On Android, allow
   Android's VPN request. Then "Connected" / «وصل است» (`conn.connected`).
   On a computer: "Browsers and apps that use the system proxy go through
   Daal." (`conn.proxy.on`).

Problems (folds, title = the app's own line):
- "Another VPN app is blocking Daal. Turn off its Always-on VPN." /
  «یک فیلترشکن دیگر جلوی دال را گرفته. «VPN همیشه روشن» آن را خاموش کنید.»
  (`vpn.consent.other_vpn`) → "VPN settings" / «تنظیمات VPN»
  (`vpn.consent.settings`) → the gear next to the other app → turn off
  Always-on. Closing the other app is not enough.
- "Daal needs permission to connect. Try again and allow it."
  (`vpn.consent.denied`).
- "This file has expired. Ask for a new file." / «این فایل منقضی شده. فایل
  تازه بخواهید.» (`add.err.ErrExpiredBundle`). Ask your helper for a new
  file. (A file already added keeps working; do not say files stop after a
  number of days.)
- "The sender removed this file. Ask for a new file."
  (`add.err.reason.publisher_revoked`).
- "This phone has no internet right now." / «این گوشی الان اینترنت ندارد.»
  (`auto.verdict.network_down`). Check the internet first.
- **Nothing connects:** "None of the ways in your file worked on this
  network." / «هیچ‌کدام از راه‌های فایل شما در این شبکه کار نکرد.»
  (`auto.verdict.all_failed`). In order: try the other network (mobile data
  or Wi-Fi) → "Try again" / «تلاش دوباره» (`common.retry`) → "Files" /
  «فایل‌ها» (`nav.network`) → ⋯ → "Check for a new address" / «بررسی آدرس
  جدید» (`files.refresh.action`) → if your helper sent a code: "Add my
  file" → "I was sent a code" / «کدی برایم فرستاده‌اند» (`add.choose.code`)
  → "Use the code" / «ثبت کد» (`add.code.go`) → otherwise ask for a new
  file. A failed round can take about a minute and a half.
- Daal stops in the background: "Let Daal run in the background" / «دال در
  پس‌زمینه هم کار کند؟» (`home.always_on.battery`) → "Allow" / «اجازه
  دادن» (`home.battery.allow`).
- On a computer, one app does not connect: it ignores the system proxy.
  Put Daal's address in that app's own proxy setting (Telegram Desktop is
  one). On KDE, XFCE or LXQt: "Set the proxy by hand: {address}"
  (`conn.proxy.not_set`).
- Updating: install the new version over the old one. Do not uninstall
  first: that makes a new address and you need a new file.

### 5.2 I'm helping from abroad (`/abroad/`)

Setting up a server is done with the **Android app** (owner decision).
Wording: "Set up servers with the Android app." Never "the computer app
cannot".

1. **Install Daal on your Android phone.** → install page. Choose "I'm
   helping family connect" / «خانواده‌ام را وصل می‌کنم»
   (`onboarding.branch.publisher`).
2. **Hosting account.** "Connect your hosting account" / «اتصال حساب
   میزبانی» (`wiz.step.cloud.title`). Only Hetzner works today. "About
   €5–8 a month, paid to Hetzner." / «Hetzner ماهی حدود ۵ تا ۸ یورو
   می‌گیرد.» (`wiz.step.cloud.line`). "Sign up" / «ثبت‌نام»
   (`wiz.provider.signup`). Then "In your Hetzner project: Security → API
   tokens → Generate, with Read & Write." (`wiz.guide.2`) and paste it into
   "Access key" / «توکن» (`wiz.provider.token`).
3. **Make the relay.** "Publisher" / «ناشر» → "Relays" / «رله‌ها» → "New
   relay" / «رلهٔ جدید» (`pub.relays.new`) → "Name this relay" / «نام این
   رله» (`wiz.plan.name.label`) → "Create my relay" / «ساخت رلهٔ من»
   (`wiz.plan.next`). "Keep Daal open." / «دال باز بماند.»
   (`wiz.build.hint`). A few minutes. "Your relay is ready" / «رلهٔ شما
   آماده است» (`wiz.build.done.eyebrow`).
4. **Back it up.** "Make a backup" / «پشتیبان‌گیری» (`pub.backup.card.make`).
   Write the 12 recovery words on paper and keep them away from the backup
   file. Until then the relay shows "Not backed up" / «بدون پشتیبان». Only
   this phone can manage the relay.
5. **Add a person.** Ask them for their Daal address ("My Daal address" /
   «آدرس دال من»). "Add a person" / «افزودن یک نفر» (`pub.people.add`) →
   "Their Daal address" / «آدرس دال او» (`pub.recipients.add.address`).
6. **Send their file.** "Send their file" / «ارسال فایلش»
   (`pub.person.send_their`) → "Share" / «اشتراک‌گذاری» (`pub.send.share`).
   Send it in an end-to-end encrypted chat. Do not use "File for everyone" /
   «فایل همگانی» for family: you cannot cut off one person.
7. **Check words.** "Check words" / «کلمه‌های تأیید» (`pub.send.words`).
   Read them together in a call in that chat app, or in person. They choose
   "Yes, I know them" when the words match.
8. **Cost and cleanup.** "Accounts" / «حساب‌ها» → "Servers" / «سرورها»
   lists each server with its monthly price, total "{money}/month" /
   «ماهی {money}». "Backups, snapshots and traffic are not counted."
   (`pub.servers.not_counted`). "Delete" / «حذف» → "Delete server" / «حذف
   سرور». To remove a relay: "Danger zone" / «کارهای پرخطر» → "Remove this
   relay" / «حذف این رله» → "Delete the server too" / «سرور هم حذف شود».
   "Remove from Daal only" / «فقط از دال حذف شود» keeps the server running
   and billing.

Fold, "What 'Working' means": "This phone can't see blocking inside Iran."
/ «این گوشی مسدود شدن در ایران را نمی‌بیند.» (`pub.health.hedge`). Ask
your family whether it connects.

No standby address, Cloudflare or update-note steps on this page: they
have a strict order (`docs/family-relay-recipe.md`) and the page must not
suggest files learn new addresses by themselves.

### 5.3 Install on Android (`/install/android/`)

1. Get the file: from your helper, or the main button on the home page
   (arm64; arm32 only if the first one does not install). Android 7 or newer.
2. Open it. Android asks whether the app you opened it from (browser or
   chat) may install apps: allow it.
3. Google Play Protect may warn: "More details" → "Install anyway". Say no
   to sending the app to Google. (System labels quoted in English with a
   short Persian gloss; their Persian wording is not checked on a phone.)
4. If Daal shows "To use Daal, update Chrome and Android System WebView.",
   update both from the store.
5. Updates: install over the old version, never uninstall first. If
   Android refuses the update, stop: the file is not from the same source.
6. The version is at the bottom of Settings: "Daal 0.3.0 (…)".

### 5.4 Install on Windows (`/install/windows/`)

1. Download the main file (`…-setup-full.exe`). 64-bit Windows 10 or 11
   only.
2. "Windows protected your PC": choose "More info" → "Run anyway". Daal is
   not signed by a company, so Windows warns. Do this only for a file from
   this page or from your helper, after checking its SHA-256.
3. No admin password is needed. It installs for your user only.
4. Closing the window keeps Daal running: "Daal is still running. Its icon
   is by the clock." / «دال هنوز باز است. آیکونش کنار ساعت است.» On
   Windows 11 the icon may be under the ^ arrow by the clock. "Quit Daal" /
   «خروج از دال» in that icon's menu really closes it.
5. "Start with the computer" / «اجرا با روشن شدن کامپیوتر» (Settings) is on
   after install. Daal starts hidden and connects only if it was connected
   last time.

Folds: antivirus removed a file (Kaspersky, ESET, Padvish and others may);
a new Windows 11 with Smart App Control blocks unsigned apps and has no
override; the internet stopped after Daal was closed by force → open Daal
once; the small installer stops without internet → use the full one.

### 5.5 Install on Linux (`/install/linux/`)

1. Pick the package: `.deb` (Ubuntu, Debian, Mint), `.rpm` (Fedora,
   openSUSE), or the `.AppImage` (no install). Needs Ubuntu 22.04 /
   Debian 12 or newer, 64-bit.
2. Install: `sudo apt install ./Daal_<v>_amd64.deb` or
   `sudo dnf install ./Daal-<v>-1.x86_64.rpm`. AppImage: `chmod +x` then
   run it; on Ubuntu 24.04 or newer install `libfuse2` first.
3. Open "Daal" / «دال» from the app menu. Do not expect a desktop icon on
   every system (open owner choice, §5.13).
4. Tray: GNOME needs the AppIndicator extension (Ubuntu has it). Without a
   tray, closing the window quits Daal and disconnects. With one: "Daal is
   still running." / «دال هنوز باز است.»
5. The system proxy is set for you on GNOME, Unity, Cinnamon, Budgie and
   MATE. On KDE, XFCE or LXQt Daal shows the address to set by hand.
6. The packages add the `daal` command → Linux CLI page.

### 5.6 Check a download (`/verify/`)

One line of what it proves: the file you have is the same file this page
(or your helper) lists. It does not prove more than the place you got the
hash from.
- Windows: `Get-FileHash .\Daal_<v>_x64-setup-full.exe` (PowerShell) or
  `certutil -hashfile <file> SHA256`.
- Linux: `sha256sum <file>`.
- Android: a phone cannot show a file's hash before installing. Check it on
  a computer, or rely on getting the file from your helper in an
  end-to-end encrypted chat.
Compare with the SHA-256 under the file on the home page, or the one your
helper sent. Different: do not install.

### 5.7 The `daal` command on Linux (`/linux-cli/`)

Short reference, commands in LTR code blocks, one line each. Windows has
no command in this version.
- `daal status` (`--check` for scripts: exit 0 connected, 1 not, 3 not
  running)
- `daal connect` / `daal disconnect`
- `daal import FILE` (prints the check words when the sender is new; then
  `daal trust FP` if they match)
- `daal routes`, `daal use auto|ROUTE`
- `daal proxy` (prints `127.0.0.1:PORT` for apps you set by hand)
- `daal open`, `daal quit`
- `daal run` (no window), and as a user service:
  `systemctl --user enable --now daal`; it stops at logout unless
  `loginctl enable-linger "$USER"`. Use the service or "Start with the
  computer", not both.
- `daal restore-proxy` if the internet stops after a crash.
- Global: `--json`, `--lang fa|en`.
- AppImage: `./Daal_<v>_amd64.AppImage --appimage-extract-and-run status`.
Source: packaging spec M2.2 and "M2 as built"; recheck after merge.

## 6. check-downloads.mjs changes (PUB-DL)

| Rule | Change | Reason (goes in the code comment) |
|---|---|---|
| Platforms | `WORKING_PLATFORMS = ['android','windows','linux']` | Desktop proxy mode merged 2026-12-16 (#55): Windows and Linux carry traffic through the system proxy. |
| macOS, iOS | Still refused | No data plane (`docs/platform-reality.md`). |
| Before 2026-08-18 | **Kept**: refuse any desktop file built before it | Those builds could say Connected while traffic went out in the clear. |
| Before 2026-12-16 | New: refuse windows/linux built before `DESKTOP_PROXY_DATE = '2026-12-16'` | Desktop builds before proxy mode connect nothing. |
| Kind | New required field `kind`, bound to platform and name pattern: `apk-arm64`/`apk-arm32` → `daal-<ver>-<hex7+>-arm64|arm32.apk`; `win-full`/`win-small` → `Daal_<ver>_x64-setup-full.exe` / `Daal_<ver>_x64-setup.exe`; `deb`, `rpm`, `appimage` → `Daal_<ver>_amd64.deb`, `Daal-<ver>-1.x86_64.rpm`, `Daal_<ver>_amd64.AppImage` | A desktop file cannot pass as Android; the page's advice depends on kind. Patterns live in one table (`landing/src/kinds.mjs`), shared by the checker and the page, because names may still change (spec §5.16). |
| Version | `<ver>` in the name equals the tag without `v` | A file from another build cannot slip into the release's list. |
| Field-test | Refuse `-ft` and `-test` in APK names | Field-test builds carry report sending; candidate-word builds are not for people. |
| Fixture | Refuse a catalog with `"fixture": true` | A preview catalog can never be published. |
| One per kind | Refuse two files of the same kind | One main button per card. |

Tests (`check-downloads.test.mjs`): the "carries no traffic" test covers
only macos and ios; add passing windows and linux files built
2026-12-17; refuse a windows file built 2026-10-01 (proxy reason) and
2026-08-01 (old reason); refuse an `.exe` marked android, a `-ft` APK, a
version mismatch, a duplicate kind, the fixture marker. The committed
empty catalog still passes.

Docs to match in this branch: the comment in `check-downloads.mjs`,
`landing/README.md` ("What the page offers", the preview address
`http://localhost:4173/daal/`, the missing `@tokens` alias),
`docs/release-runbook.md` Part 9, `docs/build-and-release.md`
("handed over directly", "Desktop installers are not released"),
`docs/threat-model/threat-model-v1.md` §4.10 (public page now offers
files; the encrypted chat stays the preferred path), and
`docs/platform-reality.md` (a dated 2026-12-17 note at the top and the
one-line table: Linux and Windows carry traffic in proxy mode, HTTP/HTTPS
system proxy only, GNOME-family and Windows automatic, Windows relay
connect not yet recorded; cite `specs/desktop-proxy-mode-v1.md`). Keep the
platform-reality edit small: the desktop branch may touch that file too.

## 7. Text checks

New `landing/check-text.test.mjs`, run by `tools/hooks/pre-push` next to
the download tests:
- every page has fa and en with the same sections and steps;
- every label key used by a guide exists in both languages;
- Persian: no «بزنید», no «رایانه», no ي or ك;
- no banned claim words (§4) in either language;
- no IPv4 address and no relay names copied from test notes.

## 8. Page weight

- **Zero JavaScript.**
- Per page, HTML + CSS: under 20 KB gzipped.
- Home with images: under 60 KB gzipped, excluding the font (today's live
  page ships about 49 KB gzipped of JS alone).
- Eagle: the SVG (9.3 KB gz) once, cached; no large PNG.
- Font: `Vazirmatn-Variable.woff2` (111 KB) imported from
  `client-ui/src/assets/fonts/vazirmatn/`, hashed by Vite, declared only in
  the Persian stylesheet, `font-display: swap`, same `unicode-range` as
  `client-ui`. `OFL.txt` is copied next to it in `dist`.
- No external request of any kind: no CDN, no font service, no analytics,
  no GitHub API. The only off-site links are the download links and the
  source link.
- `landing/check-size.mjs` reads `dist` after a build and fails over
  budget; run in the preview step.

## 9. Accessibility and RTL

- `lang` and `dir` are in the HTML file, never set by script.
- CSS uses logical properties only (`margin-inline-start`, `inset-inline`,
  `text-align: start`); no `left`/`right` in layout.
- Latin inside Persian (file names, hashes, commands, `Hetzner`, `VPN`,
  paths) sits in `<bdi>` or `dir="ltr"`; code blocks are LTR.
- Persian digits in prose; Latin digits in hashes, commands, file names.
- `letter-spacing: 0` on RTL text (as in `client-ui`).
- Menu paths use «←» in Persian and "→" in English.
- Contrast WCAG AA from the copied tokens, in light and dark
  (`prefers-color-scheme`); visible focus ring; skip link to content;
  one `h1`, ordered headings; tap targets at least 44 px; readable at
  200 % zoom and at 320 px wide; nothing told by colour alone.
- The eagle is decorative (`alt=""`); buttons say what they download and
  its size in text.
- `prefers-reduced-motion`: no motion at all anyway.

## 10. Preview

- `published.json` stays empty in every commit. The test "the catalog in
  the tree may be published" keeps it empty and valid.
- `landing/fixtures/catalog.preview.json`: a v0.3.0 catalog with all seven
  kinds, made-up hashes and sizes, `"fixture": true`.
- `DAAL_LANDING_FIXTURE=1` makes the build read the fixture instead of
  `published.json` (Vite alias) and write to `dist-preview/` (git-ignored).
  Every page then shows a top banner: «پیش‌نمایش: این فایل‌ها واقعی
  نیستند.» / "Preview: these files are not real."
- `tools/deploy-landing.sh` refuses to run when `DAAL_LANDING_FIXTURE` is
  set, and builds only from `published.json`.
- Commands, one at a time:
  `tools/heavy.sh npm --prefix landing ci`;
  `tools/heavy.sh npm --prefix landing run build`;
  `DAAL_LANDING_FIXTURE=1 tools/heavy.sh npm --prefix landing run build`;
  `tools/heavy.sh bash tools/deploy-landing.sh --dry-run`.
- Look at: both states (empty, fixture) × fa/en × 375 px and desktop width ×
  JavaScript off. Check the network panel: English pages fetch no font;
  no request leaves the site.
- Nothing is pushed or deployed until the owner has seen the preview.

## 11. Open points for the owner

- Check words: the app says "by phone or in person"; decision 2 says a call
  inside the encrypted messenger, never a plain call (RECIPE-WORDS-CALL).
  The page follows decision 2 until this is settled.
- Windows files wait for a recorded relay connect on Windows (§3).
- Decision 2 and threat model §4.10 said no APK on a public page; the
  2026-12-17 decision changes that. The page keeps "from your helper in an
  encrypted chat" as the first choice.
- The live site still links v0.1.0 desktop builds from before 2026-08-18
  (queue step 3); this branch fixes it only when deployed.
- The planned move to a new repository (decision 14) changes the page
  address and every download link; both come from `ReleaseRepo`.
- Linux desktop icon (§5.13) and installer names (§5.16) are still open.
