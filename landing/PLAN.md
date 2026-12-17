# Landing page v2: site plan

Branch `feat/landing-v2`, 2026-12-17. Owner decisions of 2026-12-17:
downloads for Android, Windows and Linux in one release (v0.3.0); two
guide paths; Persian and English, Persian first; static, no runtime
fetches; preview first, nothing published.

Nothing here is deployed. `tools/deploy-landing.sh` runs only with
`--dry-run`. No push, no gh-pages, no release, no tag.

**Built 2026-12-17 on `feat/landing-v2`** (see `landing/README.md`).
Differences from the text below:
- Build: Vite builds `src/render.tsx` for Node (SSR), `build.mjs` writes
  the pages and hashed assets and checks them; `vite preview` serves the
  result. No MPA inputs and no `npm run dev` (no hot reload).
- Windows: `windows` stays out of the allowed platforms until
  `WINDOWS_CONNECT_WALKED` (`src/kinds.mjs`) is set; while it is empty the
  real build's Windows page says "Not ready yet" and no guide links to it.
  **Set 2026-12-17**: a connect through a relay on Windows is recorded
  (`docs/desktop-m5-results.md` on `feat/desktop-packaging`, Windows 11
  VM item 2), so the Windows card, guide and links show.
- Android `.ir`: no bypass on Android (proxy mode §3.3, "Android
  parity"), so the Iran fold says to disconnect for Iranian sites.
- Text checks: the source half runs in the pre-push hook; the built-HTML
  half runs inside every build (CI has no `landing/node_modules`).
- Not done: the Arabic-range font subset (needs `fonttools`); the
  Samsung/Xiaomi battery paths (not checked on a phone).
- Added: a Content-Security-Policy and `no-referrer` in every page; a
  light colour scheme; per-file hashes on the check page.
- Persian: «اندروید»، «ویندوز»، «لینوکس»; «دستور» for a terminal command;
  Windows and Play Protect buttons quoted in English as the system shows
  them.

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
- (critic) `404.html` is served by GitHub Pages at *any* missing path, so
  every link and asset in it must be absolute (`/daal/...`), and it holds
  Persian: give its Persian block `dir="rtl" lang="fa"` and draw it in the
  system font (no Vazirmatn on that page), or declare the font there too.
- (critic) Build order: pages that import `?url` assets and CSS must be
  rendered with Vite's resolution, not plain Node. Simplest: `vite build
  --ssr src/render.tsx` (gets hashed asset names), then a small writer that
  fills each page's HTML shell, then the MPA build, or one Vite plugin
  doing the same in `transformIndexHtml`. Decide before writing pages.
- (critic) Every `<title>` and `<meta name="description">`/`og:` text is
  page text: today's "privacy-first", "VPN client", "Desktop, Android,
  iOS" go, and the §7 checks run on them too.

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
  (critic) "This page collects nothing" is not true as written: GitHub
  hosts the page and the downloads and sees every visit and download
  (address, time; release assets also count downloads). Say what the page
  itself does: "No analytics or trackers on this page. GitHub, which hosts
  it, sees visits like any website." / «این صفحه آمار و ردیاب ندارد.
  GitHub که میزبان آن است، مثل هر سایتی بازدیدها را می‌بیند.»
- (critic) Home also says, in one line: "No Mac or iPhone version." /
  «نسخهٔ Mac و iPhone ندارد.» People will ask; macOS/iOS carry no traffic.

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

(critic) Two labels in that table are wrong or loose:
- "works offline" on the full installer reads as "Daal works offline".
  Say "Installs without internet" / «بدون اینترنت نصب می‌شود».
- "Smaller. Needs internet to install." is not the real condition: on a
  PC without WebView2 the small one must reach *Microsoft*, which Iran's
  filtering or Microsoft's own block can stop even when the internet
  works. Say "Smaller. Only for an up-to-date Windows 11." / «کم‌حجم‌تر.
  فقط برای Windows 11 به‌روز.»
- Linux "Fedora, openSUSE": the rpm was built on Ubuntu with only soname
  Requires and was never install-tested on any rpm system (packaging spec
  S7, M3 as built). Drop openSUSE (different package names); write
  "Fedora (not tested yet)" until a Fedora install is walked. Fedora
  Workstation is plain GNOME: no tray without the AppIndicator extension,
  so Close quits Daal there (§5.5).
- Also say on the Windows card: "No 32-bit Windows." / «برای Windows
  ۳۲بیتی نسخه‌ای نیست.» Old family PCs may run 32-bit Windows 10.

Which file is "main" comes from its **kind** (see §6), not from a
"main" flag in the catalog, so a catalog edit cannot change the advice by
accident. (critic: wording; `kind` itself is a catalog field.) The
visible bilingual labels live in the page; the catalog's `label` is an
English note for the release only.

Each card also says, once: computer = «فقط برای وصل شدن؛ سرور را با برنامهٔ
اندروید راه بیندازید.» / "For connecting. Set up servers with the Android
app."

### What each file shows

- Button: platform label + size («۲۹ مگابایت» / "29 MB", binary megabytes
  as Windows and browsers show them: bytes / 1024 / 1024) + version.
- Under it a `<details>` «SHA-256»: the full 64-character hash in a
  monospace, `dir="ltr"`, selectable block that may wrap; the build date;
  a link to "Check a download". (critic) The build date stays in ISO form
  (`2026-12-17`) inside that LTR block on both pages; a Gregorian date in
  Persian prose reads oddly to people who use the Jalali calendar.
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

(critic) Fakes. A public APK makes a fake "Daal" easier to pass around
(threat model §4.10: "the worst case"). Every download section and the
Iran guide say once: "Daal is in no app store. A Daal from a store, a
channel or another site is not this one." / «دال در هیچ فروشگاه
برنامه‌ای نیست. دالی که از فروشگاه، کانال یا سایت دیگری بیاید، این دال
نیست.» The page never tells anyone to search for Daal.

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
  Q3). Recorded 2026-12-17 (`docs/desktop-m5-results.md`, Windows item 2).
  (critic) Make this a code rule, not a memory: keep `windows` out of
  `WORKING_PLATFORMS` (or gate it on a `WINDOWS_CONNECT_WALKED` date
  constant left empty) until the walk is recorded, with a test. And until
  then the Windows install page says "Not ready yet." / «هنوز آماده
  نیست.» and is not linked from the guides: today its "get the file from
  the person helping you" would invite handing out a Windows build that
  has never carried traffic through a relay.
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

(critic) Corrections to the statement above:
- **It leaves out the safety point that matters most at a checkpoint:**
  threat model §2 "It does not hide the app on the phone", §3.1 "the app
  has no lock of its own". Add: "Anyone who looks at your phone or
  computer can see Daal." / «هر کسی گوشی یا کامپیوترتان را ببیند، دال را
  می‌بیند.»
- "the server and its hosting company see the names of the sites you
  open": the server also sees your device's internet address, and the
  person who runs it can see both. Say "The server, the person who runs
  it and its hosting company can see your address and the names of the
  sites you open." / «سرور، کسی که آن را راه انداخته و شرکت میزبانی‌اش
  آدرس اینترنت شما و نام سایت‌هایی را که باز می‌کنید می‌بینند.»
- "Daal collects nothing": the relay *is* part of Daal and sees the above.
  Say what is true: "The Daal project runs no server and collects nothing.
  The app sends no report by itself." / «سازندگان دال سروری ندارند و
  چیزی جمع نمی‌کنند. برنامه خودش گزارشی نمی‌فرستد.»
- The one-line intro says "someone close to you", the paragraph "someone
  you trust": pick one ("someone close to you" matches the threat model's
  "their own relative"), and do not repeat the intro as the paragraph's
  first sentence.
- Persian «به اینترنت آزاد وصل می‌کند که کسی که به او اعتماد دارید» (two
  «که» in a row) reads translated. Rewrite, e.g. «دال شما را از راه سروری
  در خارج به اینترنت آزاد وصل می‌کند؛ سروری که یکی از نزدیکانتان اجاره
  کرده.»
- Too long for `screen-text.md` as one block: make it two short lists,
  "Daal does" (2 lines) and "Daal does not" (4 lines), with the rest in
  Details.
- Details, add for computers: "Iranian sites (`.ir`) and your home
  network go direct, not through Daal." (proxy-mode §3.3 bypass list).
- Details, add: when Daal looks for a new address it contacts public
  places such as GitHub directly (docs/pilot/recipient-en.md "What others
  can see").

Never on the page: anonymous, untraceable, invisible, unblockable,
military-grade, "whole device protected", «ناشناس» as a promise,
«غیرقابل فیلتر». (critic) Add "VPN" for the desktop app ("like a VPN",
"VPN client"): on a computer Daal is a system proxy, not a VPN.

## 5. Guides

Labels are quoted exactly as the app shows them. The page does not copy
them by hand: the build reads them by key from `client-ui/src/i18n`
(`en.json`, `fa.json`, `d2/*.json`, the same overlay as `lib/i18n.ts`),
so a renamed label changes the page or fails the build. Desktop-only keys
that exist only on `feat/desktop-packaging` sit in
`landing/src/labels-pending.json` until that branch merges, then move to
the same lookup. Below, "key" names the source.

(critic) "`d2/*.json`" is wrong: `lib/i18n.ts` loads exactly `en.json`,
`d2/desktop`, `d2/onboarding`, `d2/d2-extra` (in that order) and **not**
`d2/mobile.*.json`. `onboarding.fa.json` holds many `""` values, which the
app treats as missing and shows in English. The page's lookup must load
the same four files in the same order and **fail the build** on an empty
or missing Persian value instead of falling back to English. All keys
quoted in §5.1–5.2 were checked against that overlay on 2026-12-17 and
exist; the Persian values quoted match. Labels quoted without a key in
this plan also exist: `nav.publisher`, `pub.relays.title`,
`pub.accounts.title`, `pub.servers.title`, `pub.servers.delete`,
`pub.servers.delete.go`, `pub.danger.title`,
`pub.danger.decommission.title`, `pub.relays.destroy.server.title`,
`pub.relays.destroy.local.title`, `pub.backup.badge.never`,
`recipient.address.title`, `pub.everyone.title`, `tray_quit`,
`conn.proxy.address`. Desktop-branch only (→ `labels-pending.json`):
`settings.autostart`, `tray_still_running`, `tray_still_running_linux`,
`file_type`.

(critic) Persian Latin runs: reuse the app's Persian strings with their
FSI/PDI isolates intact (e.g. `wiz.guide.2` wraps each Latin menu name in
U+2068…U+2069); never put `dir="auto"` on Persian prose (a line that
starts with «Hetzner» would turn LTR).

Persian rules for guide text: `docs/style/farsi.md` (never «بزنید»; use
«انتخاب کنید» or no gesture at all; «کامپیوتر», never «رایانه»;
«فیلترشکن» for another VPN app; menu paths with «←»). Each step is one
line. Problems are folds.

### 5.1 I'm in Iran (`/iran/`)

1. **Get Daal.** Best: the app file from the person helping you, in an
   end-to-end encrypted chat. Or download it here and compare its SHA-256
   with the one they send you. → install pages, "Check a download".
   (critic) A phone cannot show a file's hash (threat model §4.10): this
   "or" works only with a computer. On a phone the chat is the check.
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
   فرستاده؟» (`trust.title`). Compare the words with the sender in the
   same chat app, by message or by a call in that app; never a plain phone
   call. They match: "Yes, I know them" /
   «بله، او را می‌شناسم» (`trust.trust`). They don't: "No" / «نه»
   (`trust.cancel`).

(critic) **The order of steps 1–4 is wrong for a first-time person.** A
helper cannot make a file before they have the person's Daal address
(`pub.recipients.add.address`; "no file before the address"); only the
"File for everyone", which this page tells helpers not to use, needs no
address. So the address is the normal first step, not a sub-bullet of
"Add your file". Use:
1. Get Daal (as above).
2. Open it, choose «فارسی» or "English", then "I want to connect".
3. **Send your address.** "No file yet? Send my address" →
   "Send address" (phone) / "Copy address" (computer). Send it to your
   helper in the same encrypted chat. (`recipient.address.footer`:
   "Reinstalling makes a new address. Send the new one again.")
4. **Add the file they send back.** "Add my file" → "Choose a file", or
   open it from the chat and choose Daal.
5. Check the words. 6. Connect.

(critic) **Which chat.** "End-to-end encrypted chat" means nothing to most
readers. Say it once, plainly, on the Iran and abroad pages: "Use a chat
that is end-to-end encrypted, such as Signal or WhatsApp. An ordinary
Telegram chat is not. Never SMS, email or an Iranian messenger." /
«از پیام‌رسانی استفاده کنید که رمزگذاری سرتاسری دارد، مثل Signal یا
WhatsApp. گفت‌وگوی معمولی Telegram این‌طور نیست. هرگز پیامک، ایمیل یا
پیام‌رسان ایرانی.» Plus the pilot line "Do not name Daal on a plain phone
call or by SMS." (docs/pilot/recipient-en.md; it is the pilot's open
question 7, so the owner confirms the exact wording.) Naming apps is the
owner's call; without names the advice is not usable.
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
  (critic) As one line this chain is too long for `screen-text.md`.
  Lead with what is always true: "Under the message, Daal says the next
  step. Do that first." The app has a specific line for most failures
  (`auto.verdict.address_blocked`, `name_blocked`, `relay_unreachable`,
  `all_cooling_down.do_in` …, each with a `.do` line). Then, as a short
  numbered list: other network → "Try again" → "Check for a new address"
  → the code (only if your helper sent one; it exists only for relays
  with a standby address, which the abroad page does not set up) → ask for
  a new file.
- Daal stops in the background: "Let Daal run in the background" / «دال در
  پس‌زمینه هم کار کند؟» (`home.always_on.battery`) → "Allow" / «اجازه
  دادن» (`home.battery.allow`).
- On a computer, one app does not connect: it ignores the system proxy.
  Put Daal's address in that app's own proxy setting (Telegram Desktop is
  one). On KDE, XFCE or LXQt: "Set the proxy by hand: {address}"
  (`conn.proxy.not_set`).
  (critic) Say where the address is: Home → Details → "Proxy address" /
  «آدرس پروکسی» (`conn.proxy.address`) → "Copy" / «کپی»
  (`conn.proxy.copy`), and that it is an **HTTP** proxy (never SOCKS).
- Updating: install the new version over the old one. Do not uninstall
  first: that makes a new address and you need a new file.
  (critic) Scope it "On a phone": a Windows uninstall keeps
  `%APPDATA%\daal`, so the computer rule differs.
- (critic) New fold, "An Iranian site does not open": banks, payment
  pages and government sites often refuse foreign addresses. On a
  computer `.ir` sites already go direct. On a phone everything goes
  through Daal: disconnect for those sites, then connect again. Logging
  into an Iranian site through your helper's server can also flag that
  server (proxy-mode §3.3). (Verify on Android that no `.ir` bypass
  exists before writing the phone half.)
- (critic) New fold, "If your phone may be checked": after installing,
  delete the install file from Downloads and the chat; anyone who opens
  the phone still sees Daal; to stop, remove the app and tell your helper
  so your access is closed (docs/pilot/recipient-en.md "If you want to
  stop"). Short, no fear wording.

### 5.2 I'm helping from abroad (`/abroad/`)

Setting up a server is done with the **Android app** (owner decision).
Wording: "Set up servers with the Android app." Never "the computer app
cannot".

1. **Install Daal on your Android phone.** → install page. Choose "I'm
   helping family connect" / «خانواده‌ام را وصل می‌کنم»
   (`onboarding.branch.publisher`).
   (critic) First run: after this choice the Publisher tab opens with
   the relay wizard already showing (`Onboarding.tsx` `chooseLane`: "the
   wizard is its empty state"). "New relay" is only for a second relay.
2. **Hosting account.** "Connect your hosting account" / «اتصال حساب
   میزبانی» (`wiz.step.cloud.title`). Only Hetzner works today. "About
   €5–8 a month, paid to Hetzner." / «Hetzner ماهی حدود ۵ تا ۸ یورو
   می‌گیرد.» (`wiz.step.cloud.line`). "Sign up" / «ثبت‌نام»
   (`wiz.provider.signup`). Then "In your Hetzner project: Security → API
   tokens → Generate, with Read & Write." (`wiz.guide.2`) and paste it into
   "Access key" / «توکن» (`wiz.provider.token`).
   (critic) Add: "Never send this key to anyone. It controls your servers
   and your bill." / «این توکن را برای هیچ‌کس نفرستید. سرورها و هزینه‌تان
   دست آن است.»
3. **Make the relay.** "Publisher" / «ناشر» → "Relays" / «رله‌ها» → "New
   relay" / «رلهٔ جدید» (`pub.relays.new`) → "Name this relay" / «نام این
   رله» (`wiz.plan.name.label`) → "Create my relay" / «ساخت رلهٔ من»
   (`wiz.plan.next`). "Keep Daal open." / «دال باز بماند.»
   (`wiz.build.hint`). A few minutes. "Your relay is ready" / «رلهٔ شما
   آماده است» (`wiz.build.done.eyebrow`).
   (critic) **This step misses two screens and names the wrong button.**
   The wizard is cloud → "Name and size" / «نام و اندازه»
   (`wiz.step.plan.title`) → "More protection (optional)" / «محافظت بیشتر
   (اختیاری)» (`wiz.step.extras.title`) → build. On "Name and size" the
   helper also picks a server ("Your existing servers" or "Or rent a new
   server") and the button is "Continue" / «ادامه» (`common.continue`),
   not "Create my relay". "Create my relay" (`wiz.plan.next`) is the
   button on the *extras* screen. The page must say what to do there:
   "Leave these off for now. → Create my relay." (all extras start off:
   `addonChoices` defaults to `[]`). Without that line a helper either
   stalls or turns on extras this page deliberately does not cover.
   Also: the relay name may show on the family's phone in "Is this file
   from {name}?" (`trust.title`, `preview.publisherName`; verify it is the
   relay name). Say: "Pick a name they will recognise. No full names."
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
   (critic) Add: "Only to that person. Never in a group or a channel." The
   file carries the server's address; once it leaks the address can be
   blocked.
7. **Check words.** "Check words" / «کلمه‌های تأیید» (`pub.send.words`).
   Compare them together in the same chat app, by message or by a call in
   that app; never a plain phone call. They choose
   "Yes, I know them" when the words match.
8. **Cost and cleanup.** "Accounts" / «حساب‌ها» → "Servers" / «سرورها»
   lists each server with its monthly price, total "{money}/month" /
   «ماهی {money}». "Backups, snapshots and traffic are not counted."
   (`pub.servers.not_counted`). "Delete" / «حذف» → "Delete server" / «حذف
   سرور». To remove a relay: "Danger zone" / «کارهای پرخطر» → "Remove this
   relay" / «حذف این رله» → "Delete the server too" / «سرور هم حذف شود».
   "Remove from Daal only" / «فقط از دال حذف شود» keeps the server running
   and billing.
   (critic) The path starts at the Publisher tab: "Publisher" → "Accounts"
   → "Servers". And deleting a server someone still uses cuts them off;
   say so next to "Delete" (the app's own line for the relay case:
   "Everyone using it loses the connection. This cannot be undone.").

(critic) Missing fold, "It stopped working for them": without the extras
there is no standby address, so a blocked relay address does not heal by
itself. Say what the helper can do with only the steps on this page:
make a new relay, send each person a new file, then delete the old
server. Point to `docs/family-relay-recipe.md` for the standby set-up
(English only, for technical helpers) rather than half-explaining it.
Check this advice with the owner: it is the first thing helpers will
need after a block.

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
   (critic) Google Play limits downloads from Iranian addresses
   (sanctions), so "update from the store" often fails inside Iran without
   a working connection, which is what Daal was meant to give. Do not
   send them to third-party APK sites for WebView. Say: "Do it before you
   need Daal, or ask your helper." and record it as a known limit
   (Android 7–9 old phones are the ones that hit it).
4b. (critic) After installing, Android may keep "Install unknown apps"
   allowed for the browser or chat. Optional line: turn it off again in
   Settings.
5. Updates: install over the old version, never uninstall first. If
   Android refuses the update, stop: the file is not from the same source.
6. The version is at the bottom of Settings: "Daal 0.3.0 (…)".

### 5.4 Install on Windows (`/install/windows/`)

1. Download the main file (`…-setup-full.exe`). 64-bit Windows 10 or 11
   only.
2. Windows warns in one of two ways. With internet: "Windows protected
   your PC" → "More info" → "Run anyway". Without internet: "SmartScreen
   can't be reached right now" → "Run". Both say "Unknown Publisher": Daal
   is not signed by a company. Do this only for a file from this page or
   from your helper, after checking its SHA-256.
3. The installer's pages (Persian on a Persian Windows, English otherwise;
   checked on a clean Windows 11 VM, build 09815cc): "Install Daal" → Next;
   "Install location" → Next; "Installed" → Next; "Daal is installed" →
   Finish ("Open Daal" and "Desktop shortcut" ticked), and Daal opens. No
   admin password is needed. It installs for your user only.
3b. Uninstall: Windows Settings → Apps → Installed apps → "…" next to
   Daal → Uninstall (Windows 10: Apps & features); "Uninstall Daal" →
   Uninstall; "Uninstalled" → Close. Routes and keys stay; "Erase Daal
   from this computer" in Daal's Settings removes them.
3c. Screenshots: the real installer's dialogs from the VM runs, small
   palette WebP in `landing/shots/` (`make-shots.py` makes them), listed
   in `src/shots.tsx`; English dialogs on the English page, Persian ones
   on the Persian page; Windows' own SmartScreen window (English) on
   both. Lazy-loaded, width and height set, alt text in both languages.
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

(critic) Folds: the antivirus fold must not teach adding exclusions or
turning protection off (that habit is what attackers ask for); say "Daal
may not work on that computer. Tell your helper." The Smart App Control
fold says the same: Daal does not run there; do not advise turning Smart
App Control off. Persian Windows labels (SmartScreen, «رایانه» in
Windows' own Persian UI) are quoted as Windows shows them, English first;
our own text still says «کامپیوتر».
(critic) Until a Windows relay connect is recorded this whole page is
"Not ready yet" (§3). Recorded 2026-12-17.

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

(critic) Corrections:
- Step 2, AppImage: on Ubuntu 24.04+ the package is **`libfuse2t64`**
  (`libfuse2` is only a virtual name there). And whether Ubuntu 22.04
  ships libfuse2 by default is doubtful (the packaging README says it
  does; 22.04 moved to fuse3 and many AppImages fail on a fresh 22.04):
  write "If the AppImage does not open: `sudo apt install libfuse2`
  (22.04) or `libfuse2t64` (24.04 and newer), or run it with
  `--appimage-extract-and-run`." **Never write `apt install fuse`**: on
  Ubuntu 22.04 that removes `fuse3` and can take `ubuntu-desktop` with it.
- Step 3, desktop icon: stale. On `feat/desktop-packaging` the code now
  writes a desktop shortcut on the first start of a release build (if the
  desktop folder exists) and the AppImage writes its own menu entry and
  icons (`daal-desktop-core/src/launcher.rs`, "owner decision of
  2026-12-17"; spec D22 text is older than the code). Keep "open Daal
  from the app menu" as the step; drop "open owner choice §5.13". A
  desktop icon only shows where the desktop shows icons (not on plain
  GNOME/Fedora), so still promise only the menu entry. Re-check after the
  branch merges.
- Step 5: only GNOME (Wayland, Ubuntu) was walked (proxy-mode §6.3);
  Unity, Cinnamon, Budgie and MATE are by code only. The list may stay,
  but do not add any desktop that is not in `sysproxy/mod.rs`.
- New fold, "Daal asks for a password": a system with no keyring (Secret
  Service) keeps Daal's address key under a password instead: "Protected
  by a password" / «با رمز محافظت می‌شود»
  (`recipient.address.custody.session_passphrase`), 6 characters or more
  (`daal-host/src/custody.rs`). Verify how often it is asked before
  writing "each time".
- The rpm line: see §3 (not tested on Fedora).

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
(critic) Add: "Capital or small letters do not matter." `Get-FileHash`
and `certutil` print upper case; the page prints lower case, and people
will think they differ. Say where the file is (`cd ~\Downloads` /
`cd ~/Downloads`). The honest line must also say the hash on this page
comes from the same GitHub as the file: it catches a broken or swapped
download, not a changed GitHub account.

### 5.7 The `daal` command on Linux (`/linux-cli/`)

Short reference, commands in LTR code blocks, one line each. Windows has
no command in this version.
- `daal status` (`--check` for scripts: exit 0 connected, 1 not, 3 not
  running)
- `daal connect` / `daal disconnect`
- `daal import FILE` (prints the check words when the sender is new; then
  `daal trust FP` if they match)
  (critic) Wrong for the normal case: when the window app runs (and
  `import` starts it hidden if it is not running), the file is **handed
  to the window** and the words are checked there: exit 10, "opened in
  the window" (`daal-cli/src/client.rs` `import_verb`, `exit::HANDED`).
  The words and `daal trust FP` (exit 5) appear only under `daal run`.
  Stdin (`daal import -`) needs `daal run` as well.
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
| Linux walk | (review) Linux files only once `LINUX_PACKAGE_WALKED` is set in `kinds.mjs`, like Windows | The GNOME walk was of a development build; the packaged deb/AppImage have no recorded connect through a relay (packaging spec M2.3 accept, M5 Linux). |
| Desktop commit | (review) Each desktop file names a clean `commit` | Desktop file names carry no commit, so the `-dirty` refusal could not reach them. |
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
files; the encrypted chat stays the preferred path; (critic) as a dated
note citing the owner decision of 2026-12-17, keeping the existing
"the channel is the check" reasoning, not a rewrite of a security
section in a landing branch), and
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

(critic) Fixes to these checks:
- The claim-word ban collides with the page's own honest sentences ("does
  not make you anonymous", «ناشناس نمی‌کند», "is not a VPN"). Match the
  banned words everywhere **except** inside an allow-listed set of
  negated sentences (by key), or the check fails on day one, or someone
  weakens it.
- Run the checks on the **built HTML** in `dist/` (titles, meta, og:,
  alt text, the 404 page), not only on the TSX/JSON sources.
- Persian ZWNJ: flag «می » and «نمی » followed by a verb (should be
  «می‌»/«نمی‌»), and «ها» written after a space.
- Personal data: also refuse `daal1` addresses longer than a placeholder,
  64-hex strings outside the catalog/fixture, IPv6 addresses, server
  host names, and the names in a deny-list file kept outside the
  repo (family and relay names must not be written into the repo even as
  a deny-list).
- The fixture banner text must be present in every `dist-preview` page
  and absent from every `dist` page.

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
- (critic) The 111 KB font is the biggest thing a Persian visitor on a
  slow Iranian link downloads, and it carries Latin glyphs the page draws
  in system fonts anyway. Optional later: an Arabic-range subset. The
  Vazirmatn OFL names no Reserved Font Name (checked `OFL.txt`), so a
  subset may keep the name; it needs a font tool (`fonttools`), which is
  a new download and needs approval. `<link rel="preload">` for the font
  is **not** wanted: on a slow link it competes with the page itself, and
  `font-display: swap` already shows the text first.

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
  `published.json` (Vite alias) and write to `dist-preview/` (git-ignored;
  (critic) `landing/.gitignore` ignores only `dist/` today: add
  `dist-preview/`).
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

- Check words: settled 2026-12-17 (RECIPE-WORDS-CALL, #58). The app's
  `trust.body` says in the same chat app, by message or call; the guides
  say the same and never a plain phone call or in person
  (LANDING-WORDS-CALL).
- Windows files waited for a recorded relay connect on Windows (§3):
  recorded 2026-12-17, `WINDOWS_CONNECT_WALKED` set.
- Decision 2 and threat model §4.10 said no APK on a public page; the
  2026-12-17 decision changes that. The page keeps "from your helper in an
  encrypted chat" as the first choice.
- The live site still links v0.1.0 desktop builds from before 2026-08-18
  (queue step 3); this branch fixes it only when deployed.
- The planned move to a new repository (decision 14) changes the page
  address and every download link; both come from `ReleaseRepo`.
- Linux desktop icon (§5.13) and installer names (§5.16) are still open.
  (critic) §5.13 looks settled in code (`launcher.rs`, "owner decision of
  2026-12-17": desktop shortcut + AppImage menu entry); only the
  installer names stay open.
- (critic) Messenger names: may the page name Signal and WhatsApp, say an
  ordinary Telegram chat is not end-to-end encrypted, and warn off
  Iranian messengers and SMS (pilot open question 7)? Without names the
  "encrypted chat" advice is not usable by the people it is for.
  (review) The page no longer bans email outright: WhatsApp and Telegram
  are observed blocked and email was the courier that got through
  (`docs/update-ladder-v2.md` §4.9). It now says an encrypted chat is
  best, and if none works, email is better than SMS or an Iranian
  messenger. Owner to confirm before publishing.
- (critic) Android signer certificate: publish its SHA-256 on the verify
  page for people who can run `apksigner`? It is a public value and
  checks every future APK, unlike a per-file hash. Owner decides.
- (critic) What a helper does after a block without the extras (§5.2
  new fold): confirm "new relay, new files, delete the old server".
- (critic) Android and `.ir` sites: confirm there is no bypass on Android
  before the Iran page's "Iranian site does not open" fold is written.
- (critic) GitHub sees visits and downloads (footer wording, §2).
