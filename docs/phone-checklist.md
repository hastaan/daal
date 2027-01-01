# Phone checklist

Checks a person runs on a phone. The words in quotes are the exact words
on screen.

The first section, "Release check", is the standing list: run it on both
phones for every APK that goes to anyone. After it come the checks of
what each wave built, newest wave last.

## Release check (every APK that goes to anyone)

Written 2026-12-05 (finish plan wave 2, items CHK-1, SD-2,
PHONE-CHECKLIST, TW-4, FIELD-PHONE, OP-2). It replaces Part 5 of
`docs/release-runbook.md` (lines P1 to P19, written 2026-11-19 for the
relay-v1.5.1 hand-over). Each old line is kept under a new number and
named in brackets, so earlier notes can still be matched.

How to use it:

- Two phones. The Samsung is the publisher (real keys; never uninstall
  Daal on it). The Sony is the person's phone (free to wipe). `adb` needs
  `-s <serial>` because both are plugged in.
- The quoted words are the app's own, copied by script from
  `client-ui/src/i18n/d2/*.en.json` and `*.fa.json` on 2026-12-05, and
  brought in line with the screens after the CALM-TEXT pass on
  2026-12-09. Where
  a sentence has `{n}`, `{name}` or `{when}`, the screen shows a number,
  a name or a time.
- Write the date and "pass", or the exact words seen, in the result
  column of a copy of this table. A row with no result was not seen.
  "Freeze" means the app stops answering touches or Android shows "isn't
  responding".
- "Seen" says when a row was last recorded as seen on a phone, as far as
  the papers in the tree say (`docs/backlog-post-45.md`, TW-4). "not
  recorded" means no paper says it was seen; it may still have been.
- On the rows "Updates through GitHub" and "Updates through DNS" the
  words after "On" say how the last update went. Many checks below rest
  on them: since CALM-TEXT (2026-12-09) no separate line says it.
  "On" alone: nothing written yet. "On · Updated {when}" with
  nothing in amber after it: the last update went out and, on the GitHub
  row, carried the relay's file (the real-note state). "Last update empty" or
  "Last update incomplete" in amber after "On": it went out without
  the relay's file. "Last update not sent": the last write failed.
- Run the whole list in English first, then section G in Persian.
- The checks of each wave's new screens are in the wave sections below
  this one. Walk the newest wave's section too.

Needs: one relay set up from the current pins, ideally by the recipe
(`docs/family-relay-recipe.md`), with a standby address, the Cloudflare
way in and both note switches on; a person's file made after that; the
hosting company's console open in a browser (to switch the server off and
on).

### A. The new build over the old one (SD-2)

Before the update: the previous build is on both phones, the relay is
live, and the Sony's file connects.

| # | do | pass | seen |
|---|---|---|---|
| R1 | Build with `tools/release/build-apk.sh` (runbook Part 3). Install over the old build with `adb -s <serial> install -r`, on both phones | `Success`. Never uninstall to get past an error (runbook step 14). | not recorded |
| R2 | Samsung: open Daal | The same relays and the same people are listed as before. An empty list is a stop: do nothing else, capture `adb logcat -d` (SD-1). | not recorded |
| R3 | Samsung: open the live relay's page, press "Check now" | The badge "Working", and under "Details" "The relay answers Daal.". Not "This server shows a different key. Rebuild it, then give people new files." | not recorded |
| R4 | Sony: connect with the file it already held, no new file | "Connected", and a website opens. | not recorded |
| R5 | Both phones: Settings, the version line at the bottom of the page | "Daal 0.3.0 (xxxxxxx)", where xxxxxxx is the commit id in the APK file name (on a test build the id ends in -test). The same on both phones. | not recorded |
| R6 | Samsung: the publisher backup card | The date of the last backup is still there; nothing asks to set up the keys again. | not recorded |

### B. What this build must not leave behind (wave 2)

| # | do | pass | seen |
|---|---|---|---|
| R7 | `adb -s <serial> shell bmgr backupnow org.daal.desktop` on each phone | Android does not back up Daal: the answer says the package is not eligible or has backup turned off. Nothing of Daal is copied to the Google account or to a new phone (ANDROID-BACKUP). | not recorded |
| R8 | In another app (a note, a browser page), share some text | Daal is NOT in the share list. | not recorded |
| R9 | Send a person's file to the Sony in Telegram, then in WhatsApp; tap it | "Open with" offers Daal, and Daal opens it to be added (UX-19). | not recorded |
| R10 | Samsung: a relay's danger zone, with developer tools off | No way to save a plain, unencrypted key file. The page points to the encrypted backup. With developer tools on, the row "Save a recovery key" with "Save" is there and still asks "Save an unencrypted recovery key?" first (PB-21). | not recorded |
| R11 | Make a new person's file on the Samsung; read the check words on the Samsung's send sheet and on the Sony when it adds the file | The same words, in the same order, in English and in Persian (WORDS-mismatch, UX-28). Write the first two words down. | not recorded |

The exact words for R7 to R11 come from the wave 2 lanes' own checks
(the section "Wave 2" below). Where they differ from this table, theirs
are right.

### C. The person's phone: connecting

On the Sony, the person's file imported, Private DNS on "Automatic"
unless the row says otherwise. Page names: "Files" is the
list of files and their ways to connect.

| # | do | pass | seen |
|---|---|---|---|
| R12 (P1) | Tap Connect on the home screen | "Checking the connection…" for a moment, then "Connected". A website opens. Not "The server has no internet. Tell whoever sent your file." (write down the hosting company and region if it is). | 2026-11 (truth wave) |
| R13 (P2) | Disconnect | "Connect" within a second. | 2026-11 (truth wave) |
| R14 | On "Files", the file's card: "Connect with this file" | Connects; the home screen says why this way was used, for example "The first way Daal tried worked" or "{family} did not get through here, so Daal used this one". | not recorded |
| R15 | Switch between every way of the file, one after another, from "Files" | Each one connects, or says in words why not. | 2026-11 (truth wave, four routes) |
| R16 (P5) | Switch the server OFF in the console. Tap Connect | "Connecting…" with the way being tried, then a red "Couldn't connect" with a reason in words ("If other apps work, ask for a new file."). No freeze. Not a bare "Connect" with no reason. Today this takes about 90 s (every way, then the standby); the try counter must not count past its own total. | 2026-12-12 (W9 home): no freeze, honest end, but 92 s and the counter said "of 7" for 11 tries |
| R17 (P6) | Right away, from "Files", "Connect with this file" | A new pass over the file's ways starts (the old per-way "failed a moment ago" refusal is gone); it ends the same way as R16. After an all-ways failure with a cool-down: "Try again in about 3 min." | 2026-12-12 (W9 home): new pass, as described |
| R18 (P7) | Connect, and tap the button again while it says "Connecting…" | The button reads "Cancel"; the check stops at once, no freeze, no error left behind. | 2026-12-12 (W9 home): stopped in 0.4 s, tunnel released |
| R19 (P8) | Server ON, wait a minute, connect. Then switch the server OFF while connected | Within about a minute "Reconnecting…" ("Connection lost"). "Disconnect" stops the retrying. | 2026-12-12 (W9 home): FAIL, noticed only at the 3-min liveness check, and the screen said "Connecting… · 4 of 5", not "Reconnecting…" (DEAD-RELAY-3MIN, FALLOVER-SAYS-CONNECTING); Cancel stopped the retrying. 2026-12-12 (W10, 0.3.0-afb4c3e): PASS, stall check ~20 s after the first stalled flow, "Reconnecting…", fall-over tries end in 5 s each |
| R20 (P18) | Whenever a connect ends with "The network is too slow right now." or "The server has no internet. Tell whoever sent your file." | The main button tries the SAME way again. Cannot be forced; tick it if it happens. | not recorded |
| R21 (P17) | Import the same person's file made BEFORE a disguise change (R33), or a file missing some ways | Either "File added" with the list "Some ways to connect are not in this file", each line in plain words, or a plain refusal. Never raw text from inside the file, never a code. Write down what you saw. | not recorded |
| R22 (P19) | The whole session | No freeze; Android never offered "Close app / Wait". | |

One-time rows. P3 and P4 checked that a file made by the app before
relay-v1.5.1 is refused ("This file can't be used. Ask for a new file."). They only
matter on a phone that still holds such a file. Skip them unless it does.

### D. The person's phone: when the relay is blocked or moved

| # | do | pass | seen |
|---|---|---|---|
| R23 | Sony, not connected: the file's card, "Update test" | The sheet "Update test" says "Testing… Up to two minutes.". Then the rows "GitHub" and "DNS" (and "Google" if that switch is on). GitHub: "Works", and "Your file is up to date.". Wrong: "Nothing new" with "No update found." (the note is empty or did not open). | not recorded (wave 1 walk step 8 is the first) |
| R24 | Samsung, the relay's page, "More protection", the row "Standby address": "Switch to standby", "Switch now". Then, on the same row, "Show the code" (the "Protection details" fold is gone since CALM-TEXT (2026-12-09)) | The row says "In use"; the sheet "Send this code to everyone" shows the code of 26 letters and numbers. No line "People's apps were not told." | not recorded |
| R25 | Sony, not connected: "Check for a new address" | "File updated", then it connects on the standby address with the file it had. | not recorded |
| R26 | A second test phone or the Sony after re-importing the old file: Add, "I was sent a code", type the code | "Code accepted.", then it connects. | not recorded |
| R27 | Only with the owner's yes (a small cost): move the relay's address and follow the wave 1 walk, steps 10 to 12 | As written there. | not recorded |

### E. The publisher's phone

| # | do | pass | seen |
|---|---|---|---|
| R28 | The relay's "More protection" section | "Standby address", "Hide behind Cloudflare", "Updates through GitHub" and "Updates through DNS" each show "On". The GitHub row: "On · Updated {when}" with no amber words after it (the line about what the note carries is gone since CALM-TEXT (2026-12-09); this is the real-note state). The DNS row before any switch: "On", with no amber words after it. No "Setup did not finish.". | not recorded |
| R29 | Before anyone is on the relay, the Cloudflare row | "Starts with the first person you add.". After the first person is added it shows "On". | not recorded |
| R30 | The Sony connects on the Cloudflare way only (pick it on "Files") | "Connected"; a website opens. | not recorded |
| R31 (P14) | Add a second person, then remove them | Both finish; no message containing `401` or `unauthorized`. | not recorded |
| R32 | Make a backup on the Samsung ("Make a backup"). On the Sony, before it is wiped for a publisher test: "Restore from a backup", the file and the 12 words | The Sony lists the same relays and people. Its relay page "Check now" shows the badge "Working". No relay page on the Sony shows "Your check words changed" (W-1). Then wipe the Sony's Daal (the backup holds the keys to the family's relays; never leave it restored on a test phone). | not recorded |
| R33 (P15) | Danger zone, "Change the disguise", "Change", then "Change disguise" | It finishes; the result says in words who needs a new file. R12 still passes with the file already held, on another way. | 2026-12-12 (W9 home): pass on the 2nd try; the 1st, under a minute after a power-on, failed with E_HELPER_IP_STALE (MGMT-LATE-AFTER-BOOT) |
| R34 (P16) | After R33, give a new file, import it, connect on naive | "Connected" (the certificate followed the new disguise). | 2026-12-12 (W9 home): pass, 1.6 s |
| R35 (P13) | Only with the owner's yes (a server for an hour): a second relay with "More ways to connect" switched on, a person, a file | The extra ways are listed and connect. Delete it with "Delete the server too" and check the console. A remove pressed while a move runs on that relay (either choice) waits until the move ends, then goes on; the window stays live. | not recorded |

### F. Checks the field findings still wait on (FIELD-PHONE, TW-4)

These come from `test-rigs/worldbox/FINDINGS.md` and the truth wave. The
rig cannot see them; only a phone can.

| # | do | pass | seen |
|---|---|---|---|
| R36 (P9) | Android settings, Private DNS **Off**. Connect on **naive**; open a site you have not opened today, by name. Then the same on any second way | The page loads on both. | 2026-12-12 (W9 home): naive pass; second way not run |
| R37 (P10) | Still on naive: a one-minute voice call in any messenger (calls are UDP) | Sound both ways. Note delay or battery. | 2026-12-12 (W9 home): pass, Telegram voice 2 min and video |
| R38 (P12) | Leave naive connected for a day of normal use. Then `adb -s <serial> logcat -b crash -d > crash.txt; grep -i -c -e libdaalcore -e libcronet crash.txt` | Prints `0`. | not recorded |
| R39 | Connected, switch to another way from "Files" without disconnecting first | The new way carries traffic; no gap longer than a few seconds; no freeze. | not recorded |
| R40 (P11) | If you have Tor bridges: Add, "Add Tor bridges", paste them (no screen offers "Add Tor bridges": its strings were unread already at 2f4a550 and were removed in CALM-TEXT, 2026-12-09; write down where bridges can be given) | Daal says plainly what it can do with them ("Your Tor bridges": "Daal cannot use your Tor bridges. Orbot can."). Write down what you saw. | not recorded |
| R41 | After a disguise change (R33): connect on naive with the new file | "Connected". | not recorded |
| R42 | A DNS log on the hotspot or router. Connect, browse for five minutes | Every question goes through the tunnel: the log shows no name the phone asked outside it. The VPN sends all IPv4 and IPv6 traffic into the tunnel and names to 1.1.1.1 and 9.9.9.9 inside it (`DaalVpnService.kt`, `addRoute` and `addDnsServer`). On a network with IPv6, check an IPv6 test page (for example one that shows "your IPv6 address"): it shows the relay's address or none, never the phone's own. | not recorded |
| R43 | Sony, Settings, Advanced, the row "Network test" (shown only once the publisher has sent a test file) | The consent text first; "Start the test"; it ends with "The test finished" and a summary in plain words. "Send report" makes a locked file; on the Samsung "Open a network test report" opens it. | not recorded |

### G. Persian, and how it looks (OP-2, FA)

Switch Settings, "Language" to "فارسی".

| # | do | pass | seen |
|---|---|---|---|
| R44 | R12, R13, R16, R23 and R28 again | The same steps read: «وصل است», «اتصال», «این راه وصل نشد. راه دیگری امتحان کنید.», «تست به‌روزرسانی» with «کار می‌کند» and «فایل شما به‌روز است.», «محافظت بیشتر» with «روشن» and «آخرین به‌روزرسانی: …» on the row «به‌روزرسانی از راه GitHub», nothing in amber after them. No English left on those screens except names (GitHub, Google, Cloudflare). Numbers in Persian digits. | not recorded |
| R45 | Every screen of the walk, on the Samsung | Nothing sits under Android's own buttons at the bottom or the status bar at the top; the keyboard does not cover the field being typed in; Persian labels have no extra letter spacing; colours are the same as on the Sony; rows start on the right from the first screen (not after a restart). | not recorded (captures of 2026-11-20 exist, no written verdict) |
| R46 | Samsung, when a card lists an old address (Wave 2 walk steps 13 and 14, or lane 2G-app checks G1 step 4, G5 and G9): the Relays page. After a move on an R2, Pages or Q2 relay the «فایل رله را روی آدرس دانلودتان بگذارید…» line is the one seen first | The card reads «آدرس قدیمی {ip} هنوز جواب می‌دهد و هزینه دارد.» with the address in Latin digits, left to right and whole. Under it one of: «اول در «سالم نگه‌داشتن فایل‌ها» به‌روزرسانی را بفرستید.», «اول به هر نفر فایل تازه بدهید.», «برنامهٔ افراد شاید هنوز آدرس جدید را نداشته باشد.», «فایل رله را روی آدرس دانلودتان بگذارید، بعد به‌روزرسانی را بفرستید.», or no line (when it is safe). No «جزئیات» on the card (removed in CALM-TEXT, 2026-12-09). The button is «آزاد کردن» only when it is safe, otherwise «همین حالا آزاد شود»; the second opens «آدرس قدیمی همین حالا آزاد شود؟» with two lines and «لغو». Press «لغو»: nothing changes. No English on the card. | not recorded |

### What a failed row means

- R2 empty list: the state folder did not carry over (SD-1). Stop.
- R3 not the badge "Working" right after an update: the
  publisher library in the APK is stale (runbook step 12) or the relay
  is down; R4 tells which.
- R12 fails on every way right after setup: the table in runbook step 15.
- R16 or R18 freezes: the Android threading change does not hold on a
  real phone. Capture `adb logcat -d`.
- R16 ends on a bare "Connect": the service's
  teardown is still erasing the reason. Export the diagnostics.
- R36 loads with Private DNS "Automatic" and not with "Off": name lookups
  on naive (FAM-1, TW-8).
- R38 shows a crash: keep the whole `adb logcat -b crash -d` output (INT-1).
- R7 shows Daal can be backed up: do not hand the build over.

## Wave 1 (2026-12-05)

Merged from build/finish/wave-1/phone-checks-1B.md, phone-checks-1C.md and
phone-checks-1D.md. Run 1D's screens in English first, then in Persian.

Walk the numbered list under the next heading first. The lane sections after
it hold the detail behind each step and the checks that are not on the walk.
Words in quotes are from `client-ui/src/i18n/d2/d2-extra.en.json` and
`.fa.json` as they stand after the closing round of wave 1 (2026-12-05),
which changed the address-change sheet, the rotation warnings and the
publish banner, and again after the CALM-TEXT pass (2026-12-09). Each quoted sentence was checked against those files by
script. Where the file has `{n}`, `{ip}` or `{when}`, the screen shows the
number, the address or the time.

### The walk, in order

The Sony is the person's phone (free to wipe). The Samsung is the publisher
(it holds real keys; build with the release key from outside the tree, or
the app must be uninstalled and its operator database is gone).

0. Build, no phone yet. Rebuild BOTH Android libraries:
   `tools/build-engine-android.sh` and `tools/build-deploy-android.sh`.
   Then both manifest checks must pass: `tools/check-android-so-manifest.sh`
   and `tools/check-deploy-so-manifest.sh` exit 0. (The first refuses an
   engine built before wave 1 and a `libdaal_deploy.so` with no
   `sign-freshness` verb; the second also checks the relay release pins.)
   Sign with the same key as the build already on each phone. Install on
   the Sony and on the Samsung.
1. Sony, no file imported, a DNS log running (PC hotspot or router). Open
   Daal, leave it open and not connected for 30 minutes, lock and unlock
   once. Expect: no question for any name ending in `.example` and none
   holding "daal". No GitHub account needed. Detail: lane 1C check 4.
2. Sony: Status, developer tools on, open the fold "Bootstrap". Expect
   read-only JSON only. The two buttons that installed seeds and refreshed
   the pointers are gone.
   No GitHub account needed.
3. Sony: Settings, Advanced, the switch for experimental families. The help
   line reads "Off: Daal does not choose experimental ways by itself." No GitHub
   account needed.
4. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: Accounts, GitHub
   ("Updates through GitHub"), paste the key. Expect "✓ Connected as {name}".
   On the publisher home the Accounts card reads "Connected: Hetzner Cloud
   · Cloudflare · Google · GitHub" (only the companies that are connected
   are named).
5. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: open a relay that has no
   refresh address (nothing under "Keep files working", no Google channel).
   In "More protection" turn on "Updates through GitHub". Expect the row
   to read "On · Updated {when}" with nothing in amber after it: this is the
   real-note state (the grey line about what the note carries is gone
   since CALM-TEXT (2026-12-09)).
   Wrong result: "Last update empty" in amber after
   "On". If it is followed by "Update Daal to do this.", the
   helper library in the APK is stale (step 0). Detail: lane 1B check 1,
   lane 1D check 1.
6. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: make a file for one person
   AFTER step 5 (a person added one by one, not "File for everyone": "The
   file for everyone does not get these updates."). Sony: import it,
   connect once, disconnect.
7. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: Files, ⋯,
   "Check for a new address". Expect "Looking for a new address…"
   then "No new address". Wrong results:
   "Your file cannot get a new address. Ask for a new file." (for this file the ladder must run; this sentence is only for
   a file with nothing to walk, or for a ladder that is backing off after
   failed tries: wait a few minutes and try again), or
   "Could not check. Try later, or ask for a new file." (the note did not open, or GitHub did not
   answer on this network). If the Sony is connected, the answer is
   "Not needed while you are connected."
   That is not true for this file (nothing checks a file with no mirror
   while a route is up; backlog L5-SENTENCE): disconnect and tap again.
   Detail: lane 1C check 1.
8. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: tap
   "Update test". The sheet "Update test" says
   "Testing… Up to two minutes."
   Expect the row "GitHub" to say "Works", and under the rows "Your file is
   up to date." This is the LAD-2 proof. Wrong result:
   "Nothing new" on the GitHub row, with
   "No update found." (the note is filler or did not open). If it
   says "Tested a few minutes ago. Try later." or "You can test again at {time}.", wait and
   try again. Detail: lane
   1C check 3.
9. Nothing has to be done before the move. Every signing with this build,
   the move's own signing included, first adds the id of the pack on the
   relay's row to the list `daal.pack_ids_before.<op>`, so the first move
   supersedes it. The one limit: a relay that an older build signed again without an
   address move (a standby switch, the standby address or the Cloudflare
   way in turned on or off) has lost the ids of its packs from before
   that. Phones that still hold such a file refuse the note of step 10 and
   need a new file. The Sony's file from step 6 is not one of them: if the
   Sony refuses the note in step 10 or 11, that is a fault, not this limit.
10. NEEDS THE REAL GITHUB NOTES ACCOUNT, and reserves an address at the
    hosting company (a small cost; ask the owner first). This is the third
    case of the address change: no refresh address, but a real GitHub
    note. Samsung: relay page, "Danger zone", "Change the address",
    "Change". The sheet "Change the address of {relay}?"
    must count only the people who may not have a file made after you
    turned on “Updates through GitHub”: "{n} people need a new file."
    or "Up to {n} people need a new file." (on a later move:
    "{n} people may lose the connection at once."). When nobody had a file
    before the switch and nobody is behind, it says instead:
    "People's apps can find the new address themselves." When a file for everyone
    exists, after it (or alone): "The file for everyone needs replacing."
    Wrong result: a count of every person on the relay, as on a relay with
    no update at all (since CALM-TEXT both states use the same words; only
    the number tells them apart). The "Change address" button
    stays off until the sheet has read the GitHub row. Press
    "Change address", wait through "Changing…". Expect
    "Address changed". On a relay's first move (no reserved address
    before), under "Details": "Old address {ip} still answers. It is the server's own."; on a
    later move: "The old address may no longer work." (in view when people
    need a new file, otherwise under "Details"). Then:
    "{n} people need a new file." or
    "Up to {n} people need a new file.", with
    "Give each person a new file." under it (or, when everyone you
    added one by one has a file made after the switch,
    "People's apps can find the new address themselves."). Expect no warning line.
    Wrong results: a count of every person on the relay, or
    "The update may not have gone out." The GitHub row still shows
    the real-note state of step 5.
11. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected, no new file
    given: tap "Check for a new address". Expect "File updated".
    Then connect: it connects on the new address with the
    file it already had. (If the Sony was left connected during step 10,
    the engine should find the note by itself after the route drops, and
    connect again.) Detail: lane 1C check 2.
12. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected:
    "Update test" again. Expect "GitHub" "Works" and "Your file is
    up to date." (If step 11 was skipped, expect "File updated.")
13. NEEDS THE REAL GITHUB NOTES ACCOUNT, a relay WITH two refresh
    addresses at two companies (R2 and GitHub Pages) and a reserved
    address (a small cost; ask the owner first). A move that keeps going
    when a refresh address fails: this is the coded warning. Make the
    token of one refresh address dead first (revoke it at the company, or
    replace it in Accounts with a key that has no rights). The GitHub
    switch is on and its row shows the real-note state (step 5). Move the address as
    in step 10. Expect: "Address changed", the line about the old address
    as in step 10, then "The update did not go out everywhere."
    and under it "See what failed under “Keep files working”." (the heading "Not
    everything finished:" is gone since CALM-TEXT (2026-12-09)). No line in raw English. The relay stays on the new address: open the
    relay page again and check its address is the new one, and the move
    was not undone. A phone that reads the GitHub note follows to the new
    address. Wrong results: the move is undone after the note was written;
    the warning is missing; or the result says
    "Put the relay's new file at your download address." although a refresh address
    refused it.
14. NEEDS THE REAL GITHUB NOTES ACCOUNT. Optional, people behind: on a
    relay with three people whose files were made after step 5, remove one
    person and make no new files. Expect at once, in amber on the
    GitHub row: "2 people need a new file." Give one of them a new file: the line
    changes to "1 person needs a new file." at once,
    without waiting for a note. Detail: lane 1B check 5.
15. Optional, needs a Cloudflare zone and a standby address (monthly
    charge), not GitHub: in "More protection" turn on "Updates through
    DNS". Before any switch expect "On", with nothing in amber after it. After
    "Switch to standby" and "Switch now": "On · Updated {when}". (The DNS
    row no longer says what its note carries since CALM-TEXT, 2026-12-09.)
16. Optional, no GitHub account: Sony with a file whose pack has a 30-day
    life. Set the phone's date 31, then 45, then 181 days ahead (automatic
    date off). Expect the routes still show and still connect; no route
    says it has expired. Put the date back to automatic. Detail: lane 1C
    check 5.
17. NEEDS THE REAL GITHUB NOTES ACCOUNT. The note-only publish on a relay
    with no refresh address (the relay of step 10). Samsung: relay ⋯,
    "Keep files working". The first line says
    "Newer files update through GitHub." (the row "Only the GitHub note can repair
    the files people are holding" is gone since CALM-TEXT (2026-12-09)). The row
    "Send the update" is shown for this relay. Tap
    "Send". Expect the row's result "Sent" in
    green (a result has no banner since CALM-TEXT). Wrong results: a red
    banner, or "Not sent to your update addresses" (that line is only for a
    relay that has refresh addresses). If the write did not go through, the
    row says "Not confirmed on GitHub", not in green.
18. Harness only, no phone (`docs/harness-scenarios.md`; these
    states cannot be made by hand). `pub-relay-notes-pack-missing`: the
    GitHub row says "The relay's file is lost. Restore a backup." and never
    that Daal tries again. `pub-relay-notes-filler-pack-too-big`: under
    "On · Last update empty",
    "Add a download address under “Keep files working”."
    `pub-address-done-not-signed`: "The relay's file is lost. Restore a backup." in
    view, and under "Details" the coded warning
    "The update for GitHub could not be made."
    `pub-keep-note-only-addresses`: "Not sent to your update addresses" with
    "Add a download address first."
    Repeat each in Persian (switch as the
    file says).
19. Persian pass (same account needs as the steps above): switch the app to
    Persian and repeat steps 5, 7, 8, 10, 11, 13 and 17. Step 5 reads
    «روشن» and «آخرین به‌روزرسانی: …», nothing in amber after them, in
    the section «محافظت بیشتر», switch «به‌روزرسانی از راه GitHub». Step 8:
    row «GitHub» says «کار می‌کند», and under it «فایل شما به‌روز است.».
    Step 10, the sheet: «{n} نفر فایل تازه لازم دارند.» or
    «حداکثر {n} نفر فایل تازه لازم دارند.», and the result: the same
    count with «به هر نفر فایل تازه بدهید.» under it. Step 13: the
    warning reads «به‌روزرسانی به همه‌جا نرسید.» with
    «در «سالم نگه‌داشتن فایل‌ها» ببینید مشکل کجاست.» under it, in Persian, not raw
    English. Step 17: «فرستاده شد». Step 18 in
    the harness: «فایل رله گم شده. از پشتیبان بازگردانی کنید.» as the
    pack_missing line. Every count reads in Persian digits. The owner reads
    these on the phone.

### Phone checks, lane 1B (publisher app core, wave 1)

What lane 1B built is under the screens: the app now signs a note document
for a relay's GitHub switch, even with no update mirror. The words a person
sees come from lane 1D (`filler_reason`, `people_behind`, the two new
`blocked_reason` sentences). The checks below quote them and name the state
and the member the screen reads.

Needs: a build with waves 1A, 1B, 1C and 1D; the main Samsung as publisher;
the spare Sony as the person's phone; a relay with no update mirror (no R2,
no GitHub Pages, no Google channel) and the GitHub account connected.

#### 1. Turning the GitHub switch on writes a real note at once

1. Publisher phone: open the relay, in the section "More protection" turn
   on "Updates through GitHub".
2. Expect: the switch turns on and shows "On · Updated {when}".
3. Expect nothing in amber after it (the grey real-note line is gone
   since CALM-TEXT (2026-12-09); this is the real-note state). Behind it:
   `carried_document` is true and `filler_reason` is ''.
4. No mirror was set up, and nothing asked for one.

#### 2. A relay that was moved reaches the person's phone through the note

1. Make a file for the person, import it on the Sony, connect once.
2. Publisher phone: move the relay to a new address on the same server
   (rotation, address move, rung L3), or switch to the standby.
3. Expect on the publisher: the rotation finishes with no warning, and in
   particular no "The update for GitHub could not be made." and no
   "The update was not written to GitHub." (both under "Details" since CALM-TEXT (2026-12-09)).
4. Sony: cut its ordinary refresh path (or wait for the ladder), open the
   app. Expect: it applies the new pack and connects to the new address,
   with no new file handed over.
5. Not expected to work: a rebuild (rungs L4 to L6). The app already says
   after a rebuild that every person needs a new file; that stays true.

#### 3. A note that cannot be real says why

1. With a pack too large for a note (not expected on a family relay; test
   packs are 4 to 7 KB): the switch says "On · Last update empty" (`filler_reason`
   `pack_too_big`; every empty-note reason shows these words since CALM-TEXT (2026-12-09)). Opening the app again does not try again.
2. With a bundled helper that has no `sign-freshness` (an old helper next to
   a new app; only on a test build): publishing says the app must be
   updated (E_DEPLOY_TOO_OLD), and the switch says "On · Last update empty" then
   "Update Daal to do this." (`filler_reason` `sign_failed`,
   `sign_code` `helper_too_old`). On the walk this means the APK has a
   stale `libdaal_deploy.so` (walk step 0).

#### 4. A switch that was on before this build gets a real note on app open

1. On a phone that had the GitHub switch on before installing this build:
   open the app and go to the Publisher page (that runs the app-open pass).
2. Expect: within a moment the switch shows the real-note state, "On ·
   Updated {when}" with nothing in amber after it. Behind it: a new tag in the relay's repository, and `carried_document`
   true.
3. Leave the publisher app closed for 16 days, then open it (or set the
   phone's clock 16 days ahead on the spare phone only): the note is signed
   again on open, and the switch shows the real-note state again.

#### 5. People who need a new file after a removal

1. A relay with three people, all with files made after the switch was on.
2. Remove one person. Make no new files.
3. Expect at once, in amber on the GitHub row: "2 people need a new file."
   (`people_behind` 2).
   The count is taken again on the removal itself; no note write is
   needed.
4. Make a new file for one of them: the line changes at once to
   "1 person needs a new file."
   `people_behind` is counted again when a file is given, too.

#### 6. Google channel as the only mirror

1. A relay with only the Google update channel turned on (no R2, no Pages)
   and no pack address set in the advanced Freshness panel.
2. Sign the pack again (any change that re-signs, or a rotation).
3. Expect: under "Keep files working" the Google channel has its own row,
   titled "Updates through Google", with no Remove button, and the publish
   counts 1 of 1 places that accepted it. Nothing asks for a download
   address.

#### 7. File life

1. Make a file for a person today. On the Sony, import it.
2. Expect: the pack inside lives 180 days from the day the relay's pack was
   signed (not from the day the file was made). Not visible on screen in
   wave 1; checked in the app's tests and by lane 1C on the phone side.

### Phone checks, lane 1C (engine, wave 1)

What lane 1C built is under the screens: the engine reads a note document
that names no address, checks a document's life by where it came from,
reads the first document after an import as no change, and no longer
asks the retired pointer hosts anything. The words below are the English
strings in `client-ui/src/i18n/d2/d2-extra.en.json` today. Lane 1D owns
them and may change them; if it does, its file has the new words.

Needs: a build with waves 1A, 1B, 1C and 1D; the main Samsung as
publisher; the spare Sony as the person's phone; a relay with no update
mirror (no R2, no GitHub Pages, no Google channel) and the GitHub switch
on. For check 4, a way to see the Sony's DNS questions (a PC hotspot with
a DNS log, or the router's log).

#### 1. A fresh import reads as no change

1. Make a file for the person, import it on the Sony. Do not connect.
2. On the Files page open ⋯ and tap "Check for a new address".
3. Expect: "Looking for a new address…", then "No new address".
4. Not expected: "File updated". The file was
   just imported; nothing newer exists.
5. Tap it again: the same "No new address".

#### 2. A move reaches the person through the note, with no mirror

1. Publisher phone: move the relay to a new address on the same server
   (rotation, rung L3).
2. Sony, not connected: tap "Check for a new address".
3. Expect: "File updated". Then connect: it
   connects to the new address.
4. Nothing was downloaded from a mirror: there is none. The pack came
   inside the note.

#### 3. The backup route check shows GitHub answering

1. Sony, not connected: tap "Update test".
2. Expect a "GitHub" row. Before the move of check 2, with a real note
   that names the pack the Sony holds: "Works" and "Your file is up to
   date." (the engine says `verified` for that row; rig check
   `ladder-name-control.check.verified_no_change`). After a move the Sony
   has not seen: "Works" and "File updated."
3. Wrong result: "Nothing new" on the GitHub row, with
   "No update found." That means the note is filler or
   did not open on the phone, which is the failure this wave fixes. Look
   at the GitHub row on the Samsung (lane 1B check 1).

#### 4. No question about bootstrap-primary.daal.example

1. With the DNS log running, open Daal on the Sony with no file imported,
   and leave it open, not connected, for 30 minutes. Lock and unlock it
   once.
2. Open Status, then the developer section, and open the fold
   "Bootstrap". It shows read-only JSON; there is no refresh button.
3. Expect: the DNS log has no question for any name ending in
   `daal.example`, and no name ending in `.example` at all.
4. Repeat with a file imported, before and after a tap on "Check for a
   new address". Still no `.example` name in the log.
5. The APK must be built with freshly rebuilt Android libraries
   (tools/build-engine-android.sh and tools/build-deploy-android.sh). An
   engine built before wave 1 still makes the pointer lookups, and a helper
   built before wave 1 has no `sign-freshness` verb;
   tools/check-android-so-manifest.sh refuses both.

#### 5. An old file still connects after its end date

1. On the Sony, keep a file whose pack was made with a 30-day life
   (`--expiry-days 30`). Set the phone's date 31 days ahead (Settings,
   Date and time, automatic off). Leave the date set for steps 2 and 3.
2. Expect: the routes still show and still connect. No route says it
   has expired.
3. Set the date 45 days ahead, then 181 days ahead: the same.
4. Put the date back to automatic.
   Background: `docs/stored-route-life.md`.

### Phone checks, wave 1, lane 1D (publisher screens)

Run in English first, then the same screens in Persian (Persian strings arrive from the Persian agent; until then the new lines fall back to English). Publisher app on the main Samsung or the spare Sony.

#### 1. GitHub note switch: real note or empty (LAD-6 / NOTE-2)

Where: a relay page, section 'More protection', switch 'Updates through GitHub' turned on. What the note carries is said after "On" on the row: "On · Updated {when}" for a real note, a word in amber otherwise (the separate grey or amber line is gone since CALM-TEXT (2026-12-09)).

1. A relay with no mirror and the GitHub switch on, after the app has run once with this build (B4 signs a note document on open). Expect "On · Updated {when}" with nothing in amber after it.
2. Same relay after a person was removed while others kept their old files. Expect under it, in amber: "2 people need a new file." (the count is the real number; with one person: "1 person needs a new file."). Give those people new files: the amber line goes away at once (the count is taken again when a file is given), without waiting for the next note.
3. Empty notes: every reason below now shows the same words in amber after "On", "Last update empty" (since CALM-TEXT (2026-12-09)); the reason itself is not on the screen. Each needs a state lane 1B makes; check the ones you can reach:
   - `no_signed_pack`: "Last update empty" (a relay whose build stopped before signing (hard to reach on a phone; the harness scenario covers it))
   - `signed_pack_changed`: "Last update empty" (the signed file on the phone is not the one that was signed (not reachable by hand; harness only))
   - `pack_expired`: "Last update empty" (a relay signed more than 180 days ago (not reachable now))
   - `pack_too_big`: "Last update empty" (a relay whose file is larger than about 47 KB with no download address. Harness scenario 'pub-relay-notes-filler' shows it)
   - `sign_failed`: "Last update empty" (signing failed for another reason; a short code word in grey monospace (for example "io") is in the section's "Details" fold)
   - `document_expired`: "Last update empty" (the note update is older than 15 days and the app was not opened since. Open the app: after the next note write the row should show the real-note state)
   - `no_document`: "Last update empty" (a relay whose GitHub switch was on before this build, at the first open of the new build, before the note pass has run)
   - `unknown`: "Last update empty" (a row written by an older app build (before this build writes its first note))
   - Harness only (`docs/harness-scenarios.md`): scenario `pub-relay-notes-pack-missing` (`sign_code` `pack_missing`) shows "The relay's file is lost. Restore a backup." and nothing that says Daal tries again. Scenario `pub-relay-notes-filler-pack-too-big` shows, under the `pack_too_big` row, the next step "Add a download address under “Keep files working”."
4. A switch that was just turned on and has not written yet: nothing after "On" about the note at all.
5. While the last write failed: "On · Last update not sent", and nothing after it about what the last note carried (no real or empty word): that note may name a file from before a move, so the row does not claim it (`noteCarriesOf`, review S-7).
6. After a switch to the standby while the GitHub note is filler (for example a relay signed more than 30 days ago): "Last update incomplete" in amber after "On", not "Last update empty".
7. A bundled helper too old to sign (unit test only): "Last update empty" then "Update Daal to do this."
8. A GitHub row whose last good write is from before last week (the note week, so 7 to 14 days old) shows only "On · Updated {when}" and nothing about what the note carries. 14 days is only the limit for a row written by an older build, which has no week stored.
9. Persian: the real-note state reads «روشن» and «آخرین به‌روزرسانی: …», with nothing in amber after them (the real-note line is gone since CALM-TEXT (2026-12-09)).

#### 2. DNS note switch

Where: same section, switch 'Updates through DNS'.

1. A relay with a standby address, DNS switch on, no switch to the standby yet. Expect "On" with nothing in amber after it (the grey "nothing to send yet" line is gone since CALM-TEXT (2026-12-09)).
2. After 'Switch to standby' and the next DNS write: "On · Updated {when}". If people hold old files, the amber line of 1.2 shows here too.

#### 3. Publish result on the update addresses page

Where: relay ⋯, "Keep files working", the "Send" button of the row "Send the update", then that row's result line. A result has no banner since CALM-TEXT (2026-12-09); a banner shows only when the send itself fails. When the send looked at the download address, one more line under the result says what it saw, for example "The relay's file is at your download address." or "Your download address has no file yet." (the pack check, 2026-12-09; harness `pub-keep-pack-seen-yes`, `pub-keep-pack-seen-not-found`).

1. A relay with a GitHub switch, two refresh addresses at two companies, and no download address (with too few companies the "Send" button is not shown). Expect "Not sent to your update addresses" and under it "Add a download address first." The result is amber, not green. It must not show a "0/0" count.
2. Covered by unit tests only (not reachable by hand). A relay with no GitHub switch and whose file is too big for the Google channel: result "Nothing sent", line "Add a download address first."
3. Covered by unit tests only (not reachable by hand). Signing failed and no upload could run: result "Nothing sent" with no line under it ("Send" is the retry; the sign-failed sentence is gone since CALM-TEXT (2026-12-09)).
4. Refresh addresses updated but the GitHub note could not be signed: a second result line "Not sent to GitHub" under the first; each company's result is the chip on its own address row since CALM-TEXT (2026-12-09).
5. A relay with NO refresh address and the GitHub switch on (L8; walk step 17). The row "Send the update" is shown. After "Send" with the note written: the result "Sent" in green. With the write not confirmed: "Not confirmed on GitHub", not in green.

#### 4. Accounts summary line (TOUCH-1)

Where: publisher home (the relay list), the 'Accounts' card. With Hetzner, Cloudflare, Google and GitHub connected the line reads "Connected: Hetzner Cloud · Cloudflare · Google · GitHub" (the exact lead-in is the existing 'pub.accounts.summary.on' sentence). Disconnect GitHub in Accounts: 'GitHub' leaves the line.

#### 5. Developer block of the Status page (LAD-3B, screen half)

Where: Status page with developer tools on, fold 'Bootstrap'. Expect only the read-only JSON. The two buttons that installed seeds and refreshed the pointers are gone.

#### 6. Settings help line

Where: Settings, Advanced (developer area), switch 'Experimental families'. The help line reads: "Off: Daal does not choose experimental ways by itself."

## Wave 2 (2026-12-05)

Merged from build/finish/wave-2/phone-checks-2A.md, -2B.md, -2C.md,
-2G.md and -2F.md. Words in quotes are from `client-ui/src/i18n/en.json`
and `client-ui/src/i18n/d2/d2-extra.en.json` as they stand at the end of
wave 2; the quotes of lanes 2A, 2B, 2C and 2G were checked against those
files by script. A Persian phone shows the Persian text of the same
keys; the Persian of every wave 2 key is written (2278 of 2278 keys of
`d2-extra.fa.json`), and section G, row R46 checks the one new screen
where a wrong Persian word leads to a release. Where a sentence has `{name}`,
`{ip}` or `{n}`, the screen shows the name, the address or the number.

Walk the numbered list under the next heading first. The lane sections
after it hold the detail behind each step. Lane 2F's checks (the pilot
papers against a phone) are a separate walk for queue step 7.

### The walk, in order

The Sony is the person's phone (free to wipe). The Samsung is the
publisher (real keys; never uninstall Daal on it).

0. Build, no phone yet. `tools/release/build-apk.sh --dry-run`, then
   `tools/release/build-apk.sh` with the release key from outside the
   tree. While line 1 of `bundle/go/publisher/wordlists/STATUS` says
   `candidate`, a release is refused; a test build needs
   `DAAL_ALLOW_CANDIDATE_WORDS=1` and its files are named `...-test-...`
   (not for a family). Pass: two files in
   `dist-release/apk/<version>-<commit>/`, the arm64 one about 34 MB, not
   about 110 MB. Detail: lane 2A check 6.
1. Both phones: install the arm64 file over the previous build,
   `adb -s <serial> install -r`. Pass: `Success`; the same relays,
   people and files are listed. Never uninstall to get past an error.
   Lane 2A check 1, lane 2G check G4.
2. Both phones: start Daal. Pass: no PIN screen ever shows; the app opens
   to Home (or onboarding). Lane 2C check C10.
3. Both phones: Settings, the bottom line. Pass: "Daal 0.3.0 (xxxxxxx)",
   where xxxxxxx is the commit id in the APK file name (on a test build
   the id ends in -test). Lane 2A check 2,
   lane 2C check C11.
4. Both phones: Android backup is off (adb, `dumpsys package` and
   `bmgr backupnow`). Lane 2A check 5.
5. Sony: share some text from another app. Pass: Daal is not in the list.
   Then tap a Daal file in Telegram or WhatsApp. Pass: Daal is offered and
   opens the file. Lane 2A checks 3 and 4, lane 2C check C8.
6. Samsung: open a relay made before this build. Pass: the notice "Your
   check words changed", four English and four Persian words, and
   "OK" (the line "Use these from now on." is gone since CALM-TEXT (2026-12-09)). Tap it, leave, open again: the notice is
   gone. Lane 2C check C2 steps 1 to 3, lane 2B check W3.
7. Samsung, a relay with no backup: the notice "Not backed up" and
   "Make a backup" (no line under the title since CALM-TEXT (2026-12-09)). On a relay
   made before this build, "Your check words changed" (step 6) shows
   first; "Not backed up" shows after "OK". Lane 2C check C5 step 2
   and C14.
8. Samsung: relay page, Danger zone. Pass: no "Save a recovery key" row
   with developer tools off; there with them on. Lane 2C check C6.
9. Samsung: tap a person, then send. Pass: the label "Check words"
   and the words. Send the file to the Sony and open it
   there: "Is this file from {name}?" shows the same four English and
   four Persian words in the same order. The words are ordinary words,
   none alpha, bravo or a Persian number word. Lane 2C check C1, lane 2B
   checks W1 and W2.
10. Both phones, in English and in Persian: the words on the send sheet,
    the setup-done screen and "Is this file from {name}?" are whole, none
    cut, none with "…". Lane 2C check C3.
11. Sony, spare phone only: after the sheet of step 9 closed, and with
    the app still open, the staging folder's `opened/`, `sbpx/` and
    `picked/` are all empty (no `opened-*` file, no unsealed copy, no
    picked copy). Lane 2C check C7.
12. Samsung: set up a new relay. Pass: the setup-done screen shows "Your
    check words" with four and four words, and "Not backed up" beside
    "Make a backup". Its relay page never shows "Your
    check words changed". Lane 2C checks C2 step 4 and C5 step 1.
13. Samsung, a relay with a floating address: open Change the address.
    Pass: under "Details", the line
    "The old address may stop working at once." Then a move on a relay
    with no R2 or Pages refresh address (none set, and none sent to or
    removed in the last 96 hours) whose GitHub note works with the pack
    inside and where nobody needs a new file, or whose files name only
    the Google channel and the channel took the update; and one move on
    a relay with no way to tell anybody. Pass: the card lists no old
    address and the control panel shows one floating address. A move on
    a relay with an R2 or Pages refresh address keeps the old address by
    design: the card shows "Old address … still answers and costs
    money." and "Put the relay's file at your download address, then
    send the update." Put the new file there and send the update: the
    card turns safe. Lane 2G checks G3, G1, G2 and G8.
14. Samsung, a relay on a floating address with a standby: switch to the
    standby. Pass: the card lists the previous address as an old address;
    "Give it back" when it is safe (then no line under the address), "Give it back anyway"
    (with a line under the address that says why it is not safe yet) asks "Give the old address back now?" first. On a relay with an R2 or
    Pages refresh address, or where someone needs a new file, expect the
    not-safe line first; the safe case without a file step is seen only
    on a relay of the kinds named in step 13. Then backup and restore
    on the spare phone keeps the list. Lane 2G checks G5 and G6. Then
    the same card in Persian: Release check, row R46.
15. Not reachable on a phone, seen in the harness only
    (`docs/harness-scenarios.md`): `rcp-trust-no-words` (lane 2C
    C4), `settings-erase-failed` (C9), and the kept-address states of
    lane 2G that a phone cannot make (a note write that failed at the
    wrong second, the two-carrier states).


### Phone checks, lane 2A (the APK and the Android manifest)

Install the arm64 file the script made (dist-release/apk/<version>-<commit>/daal-<version>-<commit>-arm64.apk) as an update, `adb -s <phone> install -r`, on each of the two phones.

1. **It installs as an update.** Expected: `Success`. Not `INSTALL_FAILED_UPDATE_INCOMPATIBLE` (wrong key: do NOT uninstall). The relays and connections that were there before are still listed.
2. **Version.** Settings, the last line. Expected: `0.3.0`, and the short commit id the script printed (for example `0.3.0 (676b630)`; on a test build the id ends in -test).
3. **Not in the share menu for text.** In any app (Notes, a chat), select some text, tap Share. Expected: Daal is NOT in the list.
4. **Still offered for a Daal file.** In Telegram or WhatsApp, tap a received .sbpx file, or long-press it and pick Share or Open with. Expected: Daal is offered; tapping it opens Daal on the screen that shows the file before anything is added.
5. **Android backup is off.** With adb: `adb -s <phone> shell dumpsys package org.daal.desktop | grep -i -E 'ALLOW_BACKUP|flags='`. Expected: the flags line does not contain `ALLOW_BACKUP`. Then `adb -s <phone> shell bmgr list transports` and `adb -s <phone> shell bmgr backupnow org.daal.desktop`. Expected: the backup is refused or reports the package as not eligible; nothing of Daal's is backed up. On the phone: Settings > Google > Backup (Samsung: Settings > Accounts and backup > Back up data) does not list Daal's data.
6. **Size.** The arm64 file is about 34 MB, not about 110 MB. The arm32 file installs on an older 32-bit phone if one is at hand (optional).

### Phone checks, lane 2B (check words)

Lane 2B changed only how the words are worked out. The screens are lane
2C's. These checks need both test phones and one build with this wave.

Before: the publisher's words came from a 16-word list (alpha, bravo, ...
for English; یک، دو، ... for Persian) and never matched the family's
phone.

W1. Same words on both phones (WORDS-mismatch).
1. Publisher phone: set up a publisher key, or open "Your check words"
   (the setup-done screen, lines "English words" and "Persian words").
   Write down the four English and the four Persian words.
2. Make a file for the other phone and open it there. The screen asks
   "Is this file from {name}?" and shows "Check words in English" and
   "Check words in Persian".
3. Pass: the four English words are the same, in the same order, on both
   phones; the four Persian words too. No word is alpha, bravo, charlie,
   delta, or a Persian number word (یک، دو، سه، ...).

W2. The words come from the long lists (SWEEP-checkwords).
- Pass: the English words are ordinary words such as "sawdust" or
  "begonia", up to seven letters; the Persian words are ordinary Persian
  words, up to seven letters, none of them a number.

W3. The words changed once (spec: "Phones that showed the old words").
- On a test phone that showed words before this build: after installing
  over it, the same publisher shows new words. Pass: the new words match
  between the two phones (W1). The key and the person's routes are
  unchanged; nothing else asks to be redone.

W4. Words for a publisher who opens the app again, and the send sheet
(UX-28): see lane 2C's checks; the words there must equal the words of
W1 for the same publisher.

### Phone checks, lane 2C (phone hygiene and screens)

These need one build with this wave on both test phones. English words
are given; on a Persian phone the same places show the Persian text.
"Publisher phone" is the one that runs relays, "family phone" the other.

C1. Check words on the send sheet (UX-28, with 2B's W1).
1. Publisher phone: open a relay, tap a person, then the send button.
2. Pass: under "Share", "Show QR code", "Copy as text" and
   "Save to phone" there is the label "Check words" and four
   English and four Persian words.
3. Send the file to the family phone and open it there. The screen
   "Is this file from {name}?" shows "Check words in English" and
   "Check words in Persian". Pass: the same four words in the same order
   in each language as on the send sheet.
4. The file for everyone (relay ⋯ → the file for everyone → send): the
   same line and the same words.

C2. Words shown again to a publisher who set up before (WORDS-mismatch).
1. On the publisher phone that had a relay before this build, install
   this build over it and open that relay.
2. Pass: one notice at the top, "Your check words changed", the four
   and four words, and the button "OK" (the line "Use these from now
   on." is gone since CALM-TEXT (2026-12-09)). The words equal the send sheet's (C1).
3. Tap "OK", leave the relay and open it again. Pass: the notice is
   gone and does not come back.
4. Set up a new relay on this build. Pass: its setup-done screen shows
   "Your check words" with four and four words, and its relay page never
   shows "Your check words changed".

C3. Words fit (seven letters, both directions).
- On both phones, in English and in Persian (Settings, language): the
  check words on the setup-done screen, the send sheet and "Is this file
  from {name}?" are whole words, none cut, none with "…", in even rows
  (2 or 4 across). The Persian set reads right to left, the English set
  left to right, in both page languages.

C4. No words, no question (H1). Not reachable on a normal phone: the
engine always gives words. Harness scenario `rcp-trust-no-words` shows
the screen: "Daal cannot show the check words for this file." and only
the button "No".

C5. Not backed up (SD-3).
1. Publisher phone with a relay and no backup (or after "Erase Daal" and
   a new setup): finish a setup. Pass: the setup-done screen shows
   "Not backed up" beside the button "Make a backup",
   which opens the backup page.
2. Open the relay. Pass: the notice at the top reads "Not backed up"
   and the button "Make a backup" (no line under the title since CALM-TEXT (2026-12-09)). After a backup is saved to the phone, the notice is gone.

C6. Plain key file only for developers (PB-21, decision 4).
1. Relay page → Danger zone. Pass: no row "Save a recovery key" (the
   plain .daalkey file).
2. Settings: tap the version line seven times (developer tools on).
   Relay page → Danger zone. Pass: the row is there.
3. Developer tools off again (Settings → Developer tools → off). Pass:
   the row is gone.

C7. A file opened with Daal does not stay on the phone (UX-16).
1. Family phone: in a messenger, open a Daal file with Daal. Add it, or
   answer "No", or close the sheet.
2. With adb on the spare phone only:
   `adb -s <spare> shell run-as org.daal.desktop ls files/` and the
   staging folder's `opened/`, `sbpx/` and `picked/` directories (the
   path the app's data folder holds): pass when all three are empty after
   the sheet closed, without restarting the app. `sbpx/` holds the
   unsealed copy of a sealed file and `picked/` the copy of a file chosen
   with "Choose a file" (repair 2C-R1).
3. On the spare phone, receive a sealed per-person file (.sbpx). Add to
   Daal, "Choose a file", pick it, answer the trust question or let it
   add. Pass: the same three directories are empty while the app is
   still open. Close the sheet without adding a second file: still
   empty.

C8. Daal is not in the share menu for text (UX-15, with 2A).
- In any app, select some text and tap Share. Pass: Daal is not in the
  list. A Daal file sent in a messenger still offers "Open with Daal".

C9. A failed erase says so (UX-26). Not reachable on purpose on a phone;
harness scenario `settings-erase-failed` shows it: after the hold, the
red line "Daal could not confirm the erase.", then "To be sure, uninstall
Daal in the phone's settings.", and the buttons "Try again" and "Close". The
sheet does not close by itself.

C10. No PIN screen (decision 22).
- Start the app on both phones. Pass: no PIN screen ("Vault locked" /
  "Enter your PIN" in builds before decision 22; those strings no longer
  exist) ever shows; the app opens to Home (or onboarding).

C11. Version line (decision 24).
- Settings, bottom line. Pass: "Daal 0.3.0 (xxxxxxx)" where xxxxxxx is
  the short commit id the build was made from (the same id as in the APK
  file name; on a test build the id ends in -test). The commit id comes from client-ui/vite.config.ts
  (`__APP_COMMIT__`, added at the wave 2 integration).

C12. Key-store card (2C-R2). Not reachable on purpose on a healthy
phone. If it shows, it reads "Daal cannot read its keys" and
"Close Daal and open it again." with "Try again" and
no "Make a backup" button.

C13. A restore shows no word change (W-1). On the Sony, Settings,
"Restore from a backup", restore a backup made on the
Samsung. Open each relay. Pass: no "Your check words changed" notice.
(Also Release check row R32.)

C14. Notice order (2C-R3). On a phone that set up a relay before this
build and never made a backup: the relay page shows "Your check words
changed" first; after "OK", "Not backed up" shows.

C15. Check words in a notice (2C-R5). On a phone (any width) the words
in the send sheet and in "Your check words changed" sit two across, none
cut off at the edge, in English and in Persian.

### Phone checks, lane 2G-app (kept old addresses)

These need one build with this wave on the publisher phone and a relay
with a floating address (one that has had its address changed once).
English words are given; a Persian phone shows the Persian text.

Daal keeps the old address when a move cannot confirm that people's
apps were told and can fetch the new pack. Since the carrier rule and
the pack check (2026-12-09) every carrier that is on must be
confirmed. An R2 or Pages pointer, or a GitHub note that only names
the download address, counts only while the current signed pack is
seen at a usable download address. Daal does not put the file there
itself (W3-9), so any move on a relay with an R2 or Pages refresh
address, or with such a note, keeps the old address until the person
puts the file there and sends the update. Such an entry waits on the
pack, and its card says so: "Put the relay's file at your download
address, then send the update." (`pub.relays.kept.wait.pack`).

Before any pack step: the APK carries a `libdaal_deploy.so` rebuilt
after the pack check (`check-deploy-so-manifest` green), and the
relay-lock repair (REV4-1) is in. With a stale helper every look says
the helper is too old, and the card stays on "Give each person a new
file first." until a newer helper looks at app open.

The harness covers the states a phone cannot make on purpose.
Harness scenarios (`docs/harness-scenarios.md`):
`pub-relay-kept-wait`, `pub-relay-kept-wait-confirm`,
`pub-relay-kept-safe`, `pub-relay-kept-pack`, `pub-address-done-held`,
`pub-address-undone-leaked-id`, `pub-address-not-recorded-told`.

G1. A move that went out gives the old address back (D4, as before).
1. One of these relays, with no R2 or Pages refresh address (none set,
   none sent to or removed in the last 96 hours): (a) "Updates through
   GitHub" on and working, the pack inside the note, and no amber line
   "1 person needs a new file." or "{n} people need a new file." under
   the switch; (b) files that name only the Google channel, and the
   channel takes the update. Change the address (relay ⋯ → Danger zone
   → Change the address), leave the ID empty.
2. Pass: the result says "The old address may no longer work." (in view, or
   under "Details"), and the Relays page card lists no old address.
3. In the hosting company's control panel: one floating address for the
   relay, not two.
4. The main case now, kept by design: a relay with an R2 or Pages
   refresh address, with or without GitHub. Change the address. Pass:
   the result sheet "Address changed" shows "Old address {ip} still
   answers and costs money." and, under "Details", "If the Relays page
   lists it, give it back there when it says you can." The Relays card
   shows "Old address {ip} still answers and costs money.", under it
   "Put the relay's file at your download address, then send the
   update.", and the button "Give it back anyway". The control panel
   shows two floating addresses. This is not a failure of G1; G8 goes
   on from here.

G2. A relay with no way to tell anybody (D5, as before).
1. A relay with no GitHub switch and no refresh address, with a floating
   address. Change the address.
2. Pass: the result is as before this build, the card lists no old
   address, and the control panel shows one floating address.

G3. The confirm sheet line (changed text).
1. Open Change the address on a relay with a floating address.
2. Pass: under "Details", the line about the old address is one short
   sentence: "The old address may stop working at once."

G4. After an update from the previous build (older state stays readable).
1. Install this build over the previous one on the publisher phone.
2. Pass: the Relays page opens, every relay card looks as before, and no
   card lists an old address. A relay whose delete earlier left an
   address reserved still shows it, with "Try again".
3. A card that listed an old address as safe before the update, on a
   relay with GitHub on, may read "People's apps may not have the new
   address yet." at the first open: Daal writes the note once for every
   relay with the switch on. Leave the Relays page and open it again
   after the app has been open a moment. On a relay of the kinds in G1
   step 1 it is safe again ("Give it back"). On a relay with an R2 or
   Pages address it reads "Put the relay's file at your download
   address, then send the update." until the file is there (G8).

G5. A standby switch lists the address it left (A11), when the switch
    can be made.
1. A relay on a floating address (its address changed once) with a
   standby address. On a relay still on the server's own address there
   is nothing to list. Switch to the standby (the relay's
   page, "More protection", the row "Standby address", "Switch to
   standby", then "Switch now").
2. Pass: the code sheet shows as before, and its warnings no longer tell
   you to run a release command. The Relays page card lists the
   relay's previous address as an old address, with a line under it.
3. When it is safe (no line under the address), press "Give it back". Pass: the line
   under the card says it was given back, the card no longer lists it,
   and the control panel shows the address gone.
4. If it is not safe yet, press "Give it back anyway". Pass: a sheet
   asks "Give the old address back now?" with "Anyone still on it is
   cut off." and "This cannot be undone." first; "Cancel" changes
   nothing.
5. On a relay with an R2 or Pages refresh address expect "Put the
   relay's file at your download address, then send the update."; where
   someone needs a new file, "Give each person a new file first." Only
   a relay of the kinds in G1 step 1 can be safe without a file step.

G6. Backup and restore keep the list (test 11).
1. With an old address listed on a card (G5), make a backup and restore
   it on the spare phone.
2. Pass: the same card on the spare phone lists the same address.

G7. Spare and failed addresses on the card (repair G-9, G-10).
1. A spare address on the card ("Unused address … costs money.") has no "Details" under it.
2. An old address whose give-back failed reads "Address … could not be
   given back and costs money." and still shows "Give it back anyway"
   with its sheet until the update is confirmed out. On an R2 or Pages
   relay that means until the file is seen at the download address.

G8. The file at the download address turns the card safe (the pack
    check).
1. Go on from G1 step 4. Put the NEW signed file at the download
   address, then under "Keep files working" press "Send" on "Send the
   update". Pass: the send result says "The relay's file is at your
   download address.", and the card shows no line under the old
   address and the button "Give it back".
2. Press "Give it back" (it may take up to 10 seconds: Daal looks at
   the download address again). Pass: the card no longer lists the
   address and the control panel shows it gone.
3. Without the file there, the send result says "Your download address
   has no file yet." and the card stays on the line "Put the relay's
   file at your download address, then send the update." with only
   "Give it back anyway".

G9. A GitHub-only relay whose pack is too big for the note (Q2).
1. GitHub on, no R2 or Pages address, a download address set, and a
   pack too big to ride inside the note (the note then names only the
   download address). Change the address.
2. Pass: the old address is kept, and the card shows "Put the relay's
   file at your download address, then send the update."
3. Put the file at the download address and send the update. Pass: the
   card turns safe. With the file not there it stays on that line, and
   "Give it back" (without "anyway") is not offered.

G10. The file goes away after the card turned safe.
1. With a safe card from G8 or G9, delete the file at the download
   address, then press "Give it back". Pass: refused with "Your download
   address has no file yet.", and nothing is given back.
2. The same in flight mode. Pass: refused with "Daal could not check
   your download address."

G11. The app-open pass turns the card safe by itself.
1. After a kept move, put the file at the download address WITHOUT
   sending. Wait 10 minutes or more, then close and open the app.
2. Pass: the card turns safe by itself while the move's documents are
   under 72 hours old. If the Relays page was open during the pass, open
   it again (row KEPT-RELOAD-PACKS-SEEN in `docs/backlog-finish.md`).

G12. A safe card turns back after 72 hours.
1. Leave a safe card for 72 hours after the last send, on any relay
   kind, the Google channel too.
2. Pass: the card reads "Send the update under “Keep files working”
   first." One send makes it safe again.

G13. A person who needs a new file (the card turns safe by the person's
     own step).
1. A relay with GitHub on, no R2 or Pages address, and one person who
   needs a new file: under the switch, "1 person needs a new file."
   Change the address.
2. Pass: the old address is kept, and the card shows "Give each person a
   new file first." with "Give it back anyway".
3. Give that person a new file ("Give a new file"), then open the
   Relays page again. Pass: no line under the address, and the button
   "Give it back". Press it: the card no longer lists the address and
   the control panel shows it gone.

G14. Removing a refresh address does not turn the card safe.
1. With an old address listed and a not-safe line, remove the R2 or
   Pages address under "Keep files working".
2. Pass: the line does not change for 96 hours after that address's
   last upload. After that it may change only if every other carrier is
   confirmed.

G15. The limit of four addresses.
1. On a relay that keeps old addresses, a third move (the second with a
   standby) is refused before anything is rented: "Nothing was changed.
   Give back an old address first."
2. Give one back with "Give it back anyway". Pass: the move then goes
   through.

G16. Changes on the same relay wait for a move (REV4-1, repaired
     2026-12-09).
1. During an address move, add a person ("Add a person") on the same
   relay. Pass: the add waits for the move. The new person's file
   connects to the NEW address on the Sony, and the relay card shows the
   new address.
2. During another move, change the disguise (relay ⋯ → Danger zone →
   "Change the disguise"). Pass: it waits for the move, and afterwards
   the card and the control panel show the new address, not the old.
3. During a move, press "Remove access" for a person on the same relay.
   Pass: the removal waits until the move ends (it can take minutes),
   then the person is removed. The window stays live while it waits.
4. Press "Send" under "Keep files working" on a slow download host.
   Pass: the app can still be scrolled and moved around while it runs,
   and the result shows when it ends. Start an address move, switch to
   another app and back. Pass: the move ends normally.

G17. Download addresses phones cannot use.
1. Set a download address on a home or carrier network (192.168.x.x,
   or 100.64.x.x as Tailscale gives), or one written as `127.1` or with
   a trailing dot. A host behind a redirect reads the same. After a
   move the card shows "Give each person a new file first.", not the
   "Put the relay's file …" line. Do not expect the file line there.

G18. Two carriers (only if a relay with both GitHub and the Google
     channel is at hand and the channel can be made to fail once).
1. When only the note went out, the card says "Send the update under
   “Keep files working” first."; one send there that reaches the
   channel turns it safe.
2. When only the channel took it, the card says "People's apps may not
   have the new address yet."
3. Otherwise these two states stay harness-only. The Google channel
   counts only when the helper said the pack rode inside its last
   upload; a relay last sent by an older build reads "Send the update
   under “Keep files working” first." until one send.

### Phone checks, lane 2F (pilot papers against a phone, queue step 7)

Lane 2F built no screen. These checks prove that what the papers tell a
person to do matches what a phone shows. The papers are
`docs/pilot/recipient-fa.md`, `docs/pilot/recipient-en.md`,
`docs/pilot/install-handover.md` and `docs/pilot/publisher.md`. Where a
check finds other words on the phone, the paper changes, not the phone.

Needs: the wave 2 APK made by `tools/release/build-apk.sh` with the real
key; the Samsung as publisher; the Sony as the person's phone, stock, with
no Daal on it (it is free to wipe). The Xiaomi rows need a Xiaomi phone
and stay open without one (item FP-3). No real account is needed except
where a row says so.

Run every row once with the phone set to English and once set to Persian,
and write the exact words down. Words in quotes are the app's own.

##### 1. The hand-over (queue step 7)

1. Samsung: send the arm64 APK as an attachment in the chosen messenger
   to the account on the Sony. Write down its size as the messenger shows
   it.
2. Sony: open the file from inside the chat. Expect Android to ask whether
   the messenger may install apps. Write down the title and the switch
   text of that screen (English and Persian).
3. Expect a Play Protect window. Write down: its title, each button, and
   whether it offers to send the app to Google. The page says «جزئیات
   بیشتر» then «در هر صورت نصب شود» ("More details", "Install anyway")
   and to decline the scan. If the phone shows other words, or no window
   at all, note that.
4. After install: open Daal. Expect the two language buttons, then "Who
   is this for?" with "I want to connect" («می‌خواهم وصل شوم»).
5. Settings, bottom of the page: the version line. Write it down exactly.
   The page tells the person to compare this line with the build code in
   the chat. If the line has no commit id, say so (decision 24).

##### 2. The address goes out first

1. Sony, no file: the home screen says "Add your file" with the button
   "Add my file" and the link "No file yet? Send my address" («فایل
   ندارید؟ آدرستان را بفرستید»).
2. Follow the link. Expect the sheet "My Daal address" with an address
   that starts `daal1`, and the button "Send address" («ارسال آدرس»).
   It opens Android's share list. Send it into the same chat.
3. Later, with a file added: Files, ⋯, "My Daal address" shows the same
   address.
4. Samsung: on a relay's page, "Add a person". Expect a field for their
   name and one for the address, and the line
   "In Daal they choose “My Daal address”." Expect that no file can be sent before
   the address is in.

##### 3. The file, the words, the first connect

1. Samsung: "Send their file", "Share", into the chat. (The
   line "Only {name}'s phone can open it." is gone since CALM-TEXT (2026-12-09); the sheet of a
   person's file has no line.)
2. Sony: open the file from the chat. Expect Daal in "open with". Expect
   "Is this file from {name}?" («این فایل را {name} فرستاده؟»), where
   {name} is the relay's name, with check words under it. Compare them
   with the words the Samsung shows for that relay. Then "Yes, I know
   them" («بله، او را می‌شناسم»).
3. Expect "File added", then "Connect". Android asks to set up a VPN:
   write down that dialog's words. Then "Connected" («وصل است»).
4. Also try "Copy as text" on the Samsung and "Add my file", "Paste text"
   on the Sony.
5. Daal must not be offered when sharing plain text from another app
   (decision 3). It must be offered for opening a Daal file.

##### 4. What someone holding the phone sees

1. Sony connected, screen locked: write down what the lock screen shows
   (the page says: a notification named "Daal").
2. Unlocked: the status bar shows the VPN key. Phone Settings, VPN: "Daal"
   is listed.
3. Recent apps: a picture of Daal's screen is there.
4. Downloads and the messenger's own folder: is the APK there, and the
   file that was sent?

##### 5. The battery setting

1. Samsung, phone set to English: Settings, Apps, Daal, Battery. Write
   down the three choices. The page says "Unrestricted". Then the same
   with the phone set to Persian (the page says «نامحدود»).
2. Sony (stock Android): write down where the same setting is, for the
   record. The page names Samsung and Xiaomi only.
3. Xiaomi (open, needs the phone): Settings, Apps, Manage apps, Daal,
   "Battery saver", "No restrictions", and "Autostart". Persian: «صرفه‌جویی
   در باتری», «بدون محدودیت», «شروع خودکار».
4. Samsung with the setting left at its default, Daal connected, screen
   off for two hours: is it still connected? Then the same with
   "Unrestricted". This tells whether the step on the page is needed at
   all on that phone.
5. Samsung (One UI), English then Persian: Settings, Battery, Background
   usage limits. Write down the exact names of "Never sleeping apps",
   "Sleeping apps" and "Deep sleeping apps", and check that Daal can be
   added to the first. The recipient pages name them (owner, 2026-12-11:
   the family's phones are older A-series).
6. Home's one-time line "Let Daal run in the background" → "Allow": does
   Android's dialog open, and is the line gone after either answer?

##### 6. A second build over the first

1. Build again with the same key (a later commit). Send it the same way.
2. Sony: open it from the chat. Expect an update prompt, not a fresh
   install. After it: the address under "My Daal address" is the same,
   the file is still listed, "Connect" works.
3. Sony only: make a build with a throwaway key and try to install it over
   the real one. Expect Android to refuse, and Daal with its file to be
   untouched. Write down Android's words: the page says "If Android says
   the file cannot be installed, stop".

##### 7. When it stops

1. NEEDS A RELAY WITH A STANDBY ADDRESS (a monthly charge; ask the owner).
   Samsung, the relay's page, "More protection", the row "Standby
   address": "Switch to standby", "Switch now", "Show the code".
   Sony: "Add my file", "I was sent a code" («کدی برایم فرستاده‌اند»),
   type the 26 characters. Expect "Code accepted."
2. Sony, not connected: on the Files page find "Check for a new address"
   («بررسی آدرس جدید»). Write down where it is (on the file's card or
   under ⋯). The page says "on the Files page".
3. Sony with mobile data and Wi-Fi off: "Connect". Expect "This phone has
   no internet right now." and "Check Wi-Fi or mobile data."

##### 8. Leaving

1. Sony: Settings, "Erase Daal from this phone". Write down the steps (a
   word to type, a button to hold). After it: the app is still installed
   and empty; the APK and the chat are still there.
2. Sony: uninstall Daal from Android. Phone Settings, VPN: "Daal" is gone.
   Install again: "My Daal address" shows a new address, and the old file
   from the chat no longer opens.

##### 9. The Persian page on a phone

1. The owner reads `docs/pilot/recipient-fa.md` and
   `docs/pilot/consent-family-test.md` part 1 on a phone, as the person
   would get them in the chat.
2. With the app set to Persian, walk the page top to bottom. Every word in
   «…» that names a button or a line must be on the screen as written.
   The table at the end of `recipient-fa.md` lists them with their keys.

##### 10. The code's two forms, new files after a removal (repair round 1, 2026-12-08)

Rows 1 to 4 NEED A RELAY WITH A STANDBY ADDRESS and two people on it (a
monthly charge; ask the owner). The Sony is person A. Person B can be a
second address made on the Samsung's own recipient side or on any spare
install.

1. Samsung, relay page, "More protection": the buttons "Switch to
   standby" and "Show the code" sit on the row "Standby address" (the
   "Protection details" fold is gone since CALM-TEXT (2026-12-09)). Write down where they are.
   The publisher page says "on the row “Standby address”".
2. Both people hold a file made after the note switches went on. Samsung:
   "Show the code" on that row. Expect the sheet "Send this code to everyone"
   and, under the code, "SMS or a call is fine." and
   "In Daal they choose “I was sent a code”." Expect the link
   "The code doesn't work for someone?".
3. Samsung: person B's ⋯, "Remove access". Expect the card
   "New files keep the standby code useless to anyone else." with the buttons "New files for everyone" and
   "Not now". Choose "Not now". Then "Show the code"
   again. Expect the sheet without "SMS or a call is fine.": only
   "In Daal they choose “I was sent a code”." It names no
   channel and carries no warning; this code is the address itself, so
   it goes by encrypted chat only. Expect on the row "Updates through
   GitHub": "1 person needs a new file." Write down both, word for
   word. If either differs, `docs/pilot/publisher.md` and
   `docs/family-relay-recipe.md` change.
4. Samsung: people list ⋯, "New files for everyone", "Make new files".
   Expect "1 person loses the connection and needs a new file." (with more people:
   "{n} people lose the connection. Each needs a new file.") before it starts. Sony: the old file no longer
   connects; the new file from the chat does. Samsung, after "Sent":
   "Everyone has their new file."
   The "1 person needs a new file." line is gone, and "Show the code"
   shows "SMS or a call is fine." again.
5. After a switch on a relay whose address had been changed before
   (NEEDS A REAL ACCOUNT; do it together with queue step 11): the relay's
   card on the Relays page. Write down the line about the old address and
   the line under it. Expect "Old address … still answers and costs
   money." and either no line under it with "Give it back" (the line "The
   new address went out. You can give this one back." is gone since CALM-TEXT (2026-12-09)), or
   a line under it with the red "Give it back anyway".
   Before the walk, write down which kind of relay it is (lane 2G-app,
   G1 step 1 and G5 step 5). On one with an R2 or Pages refresh address
   the line is "Put the relay's file at your download address, then
   send the update." until the file is there and the update is sent.
   Where someone needs a new file it is "Give each person a new file
   first."
6. Sony, Files page: "Check for a new address" («بررسی آدرس جدید») is
   under ⋯, beside "My Daal address". The pages now say so. This closes
   row 2 of section 7.

## Wave 3 (2026-12-09)

Merged from build/finish/wave-3/phone-checks-3A.md, -3B.md, -3C.md,
-3D.md and -3E.md. Nothing here has been run on a phone. Words in quotes
are from `client-ui/src/i18n/d2/d2-extra.en.json` as it stands at the end
of wave 3, checked against that file by script. Where the file has
`{days}`, the screen shows the number. A Persian phone shows the same
places in Persian (the 22 new keys, written by an Opus stand-in; Fable
re-reads them, backlog CALM-FA-FABLE).

Two kinds of new relay, and when each exists:

- **A relay with a site name.** Every relay this build sets up at Hetzner
  gets a made-up site name. Relays at Vultr and Stark do not, and relays
  built before this wave do not. One set up before queue step 11 (the pin
  stayed at relay-v1.6.0 for the whole wave, until 2026-12-10) runs the
  relay-v1.6.0 programs.
- **A relay-v1.7.0 relay.** Only after queue step 11 (the owner uploads
  relay-v1.7.0, the lead bumps the pin and rebuilds the helper library
  and the APK; uploaded and pinned 2026-12-10). Only such a relay renews its own certificate ("Renews by
  itself."), and only after that bump does an older relay show "This
  relay runs older relay software.".

Lanes 3A (relay programs) and 3D (release tools and the download page)
add no phone checks of their own. Lane 3E (rig) adds one, step 12.

### The walk, in order

The Sony is the person's phone (free to wipe). The Samsung is the
publisher (real keys; never uninstall Daal on it).

0. Build, no phone yet. Rebuild both Android libraries (this wave changed
   the helper's sources a lot and touched one engine file):
   `tools/build-engine-android.sh` and `tools/build-deploy-android.sh`,
   then both manifest checks pass. Then the APK, as in the wave 2 walk,
   step 0.
1. Old APK first (lane 3B check 5). Before installing the new build on
   the Sony, keep the build from before wave 3 on it for step 6.
2. Samsung, new build installed over the old one (Release check A).
   Start a new relay. On the second step open "More ways to connect".
   Pass: four switches, "Hysteria 2" first with "Fast. Often blocked in
   Iran.", then "Shadowsocks", "AnyTLS", "TUIC"; none on. Lane 3C H1
   steps 1 and 2.
3. Samsung: build the relay with no extra way (Hetzner, a small cost:
   ask the owner). Pass: it finishes as before, and its page fills in on
   the first "Check now" (the REALITY key and the certificate pin now
   come from the relay itself, not from the build's SSH window). If the
   build log mentions a refused host key, report it; do not work around
   it. Lane 3B checks 1 and 7.
4. Samsung, the new relay: Danger zone, "Change the ways". Pass: three
   ways on (REALITY, WebSocket, Naive); Hysteria 2 off. Lane 3B check 1.
5. Samsung, the new relay: tap ⋯. Pass: "Site name…" is in the menu.
   On a relay built before this wave: no "Site name…". Lane 3C N1.
6. Give the Sony a file from the new relay. With the old APK (step 1):
   it imports and connects on REALITY, WebSocket and Naive. Then install
   the new build over it: the same file still connects on those three.
   The file is still good for about 180 days (unchanged; files made by
   the app were 180 days before this wave too). Lane 3B checks 3, 5
   and 6.
7. Samsung, the new relay: ⋯, "Keep files working". The Sony takes a
   site name change with no new file only when this relay's files update
   themselves: set up an update address or the GitHub note there, until
   the page says "People's apps can update themselves." or "Newer files
   update through GitHub.". A file made before that cannot update itself:
   if the Sony's file from step 6 is older, give it a new file now.
   Then ⋯, "Site name…". Pass: the sheet "Site name" says "Change this
   only if WebSocket, Hysteria 2, AnyTLS or TUIC stop working." with one
   button "Turn off" and a closed "Details"; Details hold only "Some ways
   connect with a site name.". Turn it off, then on again. Pass, after
   each change: "Changed. People get it with their next update."; let the
   Sony take its next update, and it connects on WebSocket with no new
   file. On a relay without "Keep files working" set up the sheet says
   "Changed." and "These files cannot update themselves. “Keep files
   working” can change that for new files." instead. That is right too,
   but no update reaches the Sony: give it a new file after each change,
   then it connects on WebSocket. Lane 3C N2 steps 1 to 6, lane 3B
   check 4.
8. Samsung, the new relay: "Check now", open Details. Pass: "Certificate:
   {days} days left."; on the card, no line about the certificate while
   more than 30 days are left. Lane 3C C1 steps 1 and 2.
9. Samsung, a relay built before this wave that serves Hysteria 2: it
   still lists Hysteria 2 among its ways on the health card, its people
   still connect with it, and nothing asks for a rebuild. Its Details
   show "Certificate: {days} days left." too, with no "Renews by
   itself.". Lane 3B check 2, lane 3C H1 step 3 and C1 step 4.
10. Samsung: the new relay switched off at the cloud company, ⋯, "Site
    name…", "Turn off". Pass: a red line, and the sheet still says
    "Change this only if WebSocket, Hysteria 2, AnyTLS or TUIC stop
    working." and "Turn off" after closing and opening it again. Lane 3C
    N2 step 7.
11. Only after queue step 11 (a relay-v1.7.0 relay, runbook Part 6.8):
    on the relay-v1.7.0 relay, Details show "Renews by itself." and never
    "This relay runs older relay software."; on a relay built before
    wave 3, "Check now", Details show "This relay runs older relay
    software." and "Only a rebuild updates it.", and nothing about it
    on the card. Lane 3C C1 step 2 and R1.
12. Only after queue step 11, and only when one is left running long
    enough: a relay-v1.7.0 relay whose first-boot certificate has passed
    its date (more than 90 days old), renewed by the relay. Pass: the
    Sony, holding a file made at the start, still connects on Naive.
    This is the phone proof of CERT-ANCHOR outcome A (lane 3E); the rig
    showed it with Cronet for linux/amd64 only.
13. The smaller phone (the Sony), the app in Persian, with a relay on it
    (the from-zero publisher walk of queue step 17 puts one there): the
    "Site name" sheet in both states (walk step 7), the certificate lines
    in the health Details (walk step 8) and "More ways to connect" with
    its four switches (walk step 2). Pass: no line is cut, and no
    button wraps onto two lines or is pushed off the sheet. Asked for by
    the wave 3 design; lane 3C's own list did not have it.
14. Seen in the harness only (`docs/harness-scenarios.md`, "Open one";
    scenarios `pub-relay-cert-soon`, `pub-relay-cert-soon-no-refresh`
    and `pub-relay-cert-ended` in `client-ui/src/harness/scenarios.ts`):
    the certificate line on the card within 30 days ("The relay's
    certificate ends within {days} days.", "The relay's certificate ends
    within a day.", "The relay's certificate has ended."), and Details
    say "Naive does not work after that. Changing the disguise renews
    it.". On a relay whose files update themselves, or with no people and
    no file for everyone yet (`pub-relay-cert-soon`), the line has the
    button "Change the
    disguise", which opens the same confirm sheet as Danger zone,
    "Change the disguise". On a relay with people whose files cannot
    update themselves (`pub-relay-cert-soon-no-refresh`): no button.
    On a real relay it needs a relay-v1.6.0 relay more than 60 days old,
    or the rig's renewal seam. Lane 3C C1 step 3.

### Phone checks, lane 3B (the relay's first boot, the pack, the hello name)

1. New relay, defaults. Danger zone, "Change the ways": three ways on
   (REALITY, WebSocket, Naive). Hysteria 2 is off and is offered under
   "More ways to connect" when a relay is set up. The relay's firewall
   has no 443/udp.
2. A relay already serving Hysteria 2 (built before this wave) keeps
   Hysteria 2 on. Nothing asks to rebuild.
3. Site name, hello on (the default). On a relay built from this build,
   give a person a file. On the phone the WebSocket and Naive ways
   connect. The relay's Details show nothing new except the certificate
   date.
4. Hello switch off, then on (the relay's ⋯ menu, "Site name…"). After
   each change the app signs again. The phone, after its next update,
   still connects on WebSocket and Naive. No new file is needed on a
   relay whose files update themselves ("Keep files working" set up, and
   the phone's file made after that); on any other relay no update
   reaches the phone, so it needs a new file (walk step 7).
5. Old phone build (the APK from before wave 3) with a file from a relay
   built from this build: it imports, connects on REALITY, WebSocket and
   Naive, and takes the hello switch through its update like a new phone
   (`bundle/go/importer/compat_hello_test.go` proves this on the frozen
   old rules; this check is the same on a real phone).
6. Pack expiry. A file made now is still good for about 180 days
   (unchanged: the app asked for 180 days before this wave too). The
   wave's change in `binder.go` reaches only a caller that passes no
   life, and no shipped caller does; `binder_expiry_test.go` covers it.
7. Provisioning window. Building a relay finishes as before, and the new
   relay's Details fill in the REALITY key and certificate pin (they now
   come from the relay's authenticated identity, not from SSH). If the
   build log mentions a refused host key, report it; do not work around
   it.

### Phone checks, lane 3C (the site name, the certificate, older relays)

N1. "Site name…" only on a relay that has one.
1. Samsung: open the relay built with this build, tap ⋯.
2. Pass: the menu has "Site name…".
3. Open a relay built before this wave, tap ⋯.
4. Pass: no "Site name…" in that menu.

N2. Turning it off and on.
1. On the new relay: ⋯, "Site name…".
2. Pass: the sheet "Site name" says "Change this only if WebSocket,
   Hysteria 2, AnyTLS or TUIC stop working." with one button "Turn off"
   and a closed "Details".
3. Open Details. Pass: "Some ways connect with a site name." and nothing
   else.
4. Tap "Turn off". Pass: "Changing…" shows, then "Some ways connect
   without a name." and the button "Turn on". Under it, on a relay whose
   files update themselves ("Keep files working" set up): "Changed.
   People get it with their next update." On a relay without it:
   "Changed." and "These files cannot update themselves. “Keep files
   working” can change that for new files." If the update did not go
   out: "Changed." and "The update did not go out. Send it under “Keep
   files working”."
5. On the Sony, update from this relay (or, on a relay without "Keep
   files working", send a new file). Pass: it connects on WebSocket.
6. Tap "Turn on". Pass: "Change this only if WebSocket, Hysteria 2,
   AnyTLS or TUIC stop working." and the same result lines as step 4.
   The Sony connects again after its next update (or a new file, as in
   step 5).
7. With the relay switched off at the cloud company, tap "Turn off".
   Pass: a red line (the relay could not be reached), the line still
   says "Change this only if WebSocket, Hysteria 2, AnyTLS or TUIC stop
   working.", and closing and opening the sheet again shows the same.

C1. The certificate on the health card.
1. Open the new relay. Pass: the card says "Working" and, as long as more
   than 30 days are left or the relay renews, no line about a
   certificate.
2. Open Details. Pass: "Certificate: {days} days left." and, on a
   relay-v1.7.0 relay only, "Renews by itself.".
3. Only in the harness or the rig (renewal seam), or with a relay whose
   certificate ends within 30 days (20 for a relay that renews it, whose
   renewal then failed): on the card, "The relay's certificate ends
   within {days} days." (or "The relay's certificate ends within a day."
   or "The relay's certificate has ended."), and Details no longer
   repeat the days left or say "Renews by itself.". Details say "Naive
   does not work after that. Changing the disguise renews it." and never
   "Naive does not work after that. People need a new file." (the same
   on "The relay's certificate has ended."). On a relay whose files
   update themselves ("Keep files working" set up) the line has the
   button "Change the disguise", which opens the same confirm sheet as
   Danger zone, "Change the disguise". The same button shows on a relay
   with no people and no file for everyone yet. On a relay with people,
   or with a file for everyone, and without "Keep files working": no
   button.
4. A relay built before this wave: Details show "Certificate: {days} days
   left." (its date is read from the check), and no "Renews by itself.".

R1. An older relay (only after queue step 11, when the pin is
relay-v1.7.0).
1. Open a relay built before this wave, tap "Check now", open Details.
2. Pass: "This relay runs older relay software." and "Only a rebuild
   updates it." Nothing about it on the card.
3. A relay-v1.7.0 relay: Pass: neither line.

H1. Hysteria 2 off by default.
1. Start a new relay. On the second step, open "More ways to connect".
2. Pass: four switches, "Hysteria 2" first with "Fast. Often blocked in
   Iran.", then "Shadowsocks", "AnyTLS", "TUIC"; none on.
3. A relay built before this wave still lists Hysteria 2 among its ways
   on the health card, and its people still connect with it.

### Lane 3E (rig): what the rig proved, and the one phone check it leaves

CERT-ANCHOR, outcome A: Cronet (the linux/amd64 build the engine's
`go.mod` pins) holding the first-boot certificate as its only root still
connects after that certificate's own date has passed, as long as the
certificate the relay serves is in date. Controls refuse an unrelated
certificate and an expired served certificate. Not run with the Android
Cronet build: walk step 12 is the phone proof. The case table is kept in
`specs/relay-v1.7.0.md` section 6.1. The worlds that passed are listed
in `docs/backlog-finish.md`, Wave 3 table; the rig's own record is
`test-rigs/worldbox/README.md`.

## Wave 7 walk on relay-v1.7.1 (2026-12-12)

Results and new findings are in `docs/backlog-post-45.md` section 26.
Rows to run again on the next build (each was a fail or not run):

W7-1. Panic wipe while connected (PANIC-WIPE-CRASH).
1. Connect on the spare phone. Settings, panic wipe, type the word, hold.
2. Pass: the app lands on Home (first-run state, no files) with no error
   card; after a force-stop and reopen, still no files.
3. Wave 8 (lane A): no crash, no red «دال راه نیفتاد…» card, no restart
   needed. Afterwards `adb -s <sony> shell run-as org.daal.desktop ls files`
   shows no daal state and no `daal.wipe-pending`. A `daal.webview-wipe-pending`
   may stay until the page has cleared its own traces; it is not a failure.

W7-2. Change the address with the in-use address dead (F19-SWAP-OVER-BUDGET).
1. On a throwaway relay, switch to the standby, then (owner's OK) unassign
   that floating IP at Hetzner.
2. Danger zone, Change the address, empty ID, Change address.
3. Pass: "Address changed" and the new address answers on 443/8444/8445;
   Hetzner shows no extra address afterwards.
4. Wave 8 (lane B): no over_budget error; note the time from tap to sheet
   (must be under 15 s; the model says 8-12 s). The old address is listed
   as kept. While it runs, Hetzner shows one daal-eph firewall rule, gone
   afterwards (not two in turn).

W7-3. Compare the list with the relay (COMPARE-ALWAYS-DIFFERS).
1. Relay page, People, Compare with one person added.
2. Pass: "The lists match" (or the real difference), and no green check
   on a difference.
3. Wave 8 (lane C): with one person and an everyone file, "The list here
   matches the relay." with the green tick. Remove a person on the relay
   side (or add one on the other phone): amber result with the yellow !,
   the difference counted, stays until closed.

W7-4. Owner-only, still open: router block of the first address,
Always-on on and "Don't keep activities", R36 with Private DNS off, R37
voice call, R16-R19 power off and on, P1 fresh-install consent, the
publisher phone on mobile data, R33/R34 after a disguise change.

Wave 8 rows (2026-12-12, branch `wave8`). Walked the same day on APK
0.3.0-df6cb7e with relay RT-W8; results are in `docs/backlog-post-45.md`
section 26, "Wave 8 re-walk". Not yet run: W7-3, W8-A4, the W8-B1 undo
path, the W8-B3 standby switch with the in-use address dead, W8-C2 step 4.
Delete the test relay right after, and read Hetzner (read-only): no stray
floating IPs or daal-eph rules.

W8-A1. A wipe cut off (Sony).
1. Connected, start Erase everything and at once `adb -s <sony> shell am
   force-stop org.daal.desktop`.
2. Pass: the next start is a clean first run, no old files or relays, no
   `daal.wipe-pending` file.

W8-A2. Erase while disconnected, and with the VPN never started.
1. Pass: both finish quickly. Logcat shows "vpnStop: the teardown did not
   finish in time" at most once, and no wait over about 4 s.

W8-A3. Connect after an erase without a restart.
1. After W7-1 or W8-A2, add a new file and connect, without closing Daal.
2. Pass: it connects (fresh engine, empty operator database).

W8-A4. A code that matches nothing (COLD-CODE-WORDING).
1. Hold an older file with no standby; paste a code that matches nothing.
2. Pass: «این کد به فایل‌های شما نمی‌خورد. با فرستنده چک کنید یا فایل تازه
   بخواهید.»

W8-A5. Works here after the relay is gone (REUSED-IP-ALIVE).
1. Connect on a relay, disconnect, delete the relay, Connect again (one
   failed check).
2. Pass: the file card says «قبلاً کار کرده» / "Worked before", not "Works
   here", and its glyph and way rows are not green.

W8-B1. Change the address, other cases (F19).
1. In-use address alive: Change the address finishes, all ports answer,
   faster than before.
2. Undo path, if it can be forced (block the new address at Hetzner right
   after attach): the rented address is gone within about 40 s and no
   daal-eph rule is left.

W8-B2. Health with a dead address (HEALTH-SLOW-DEAD).
1. In-use address unassigned at Hetzner; relay page, Check now.
2. Pass: settles well under 30 s (expect 10-20 s): "Address … does not
   answer.", server and relay ticked, the server address answering, the ways
   listed. With every address alive it settles in a few seconds.

W8-B3. Standby and kept addresses with a dead in-use address.
1. Standby add with the in-use address alive still works.
2. With it dead: giving back a kept address, and the standby switch, still
   work.

W8-C2. A person's row after a move (PERSON-READY-AFTER-CHANGE).
1. On the new APK make a fresh file first (add a person or Give a new
   file): files from the old APK carry no note.
2. Danger zone, Change the address, on a relay with no refresh addresses:
   the sheet says "1 person needs a new file" and the row shows the amber
   "Needs a new file" (no Ready, no send icon). Tap it: Give a new file
   opens; after it the row is Ready.
3. Switch to standby: a person added before the standby turns to "Needs a
   new file"; one added after the standby was on stays Ready.
4. On a relay whose pack has refresh addresses, Change the address leaves
   the row Ready.

W8-C3. Help me choose (HELP-CHOOSE-BLIND).
1. In-use address unassigned at Hetzner, run the health check, then Danger
   zone, Help me choose.
2. Pass: "Daal suggests: change the address · Fairly sure" with the same
   address line; or "Switch to standby first." when the standby answers.
   With everything working: "The relay answers from this phone."

W8-C4. The old address after a switch to standby (BOUND-UNUSED-FIP).
1. Change the address, then Switch to standby.
2. Pass: the relay page (under the health card) and the Relays list both
   show "Old address … still answers and costs money." with Give it back.
   Give it back from the relay page: "Given back.", gone at Hetzner. If
   neither place shows the card, report it: the kept entry was not written.

W8-C5. Address and delete sheets (small).
1. Change the address, Details, type a kept address ID, Change: the red
   line shows; clear the field: it goes. Typing any ID hides "A new address
   costs money every month."; clearing the field brings it back.
2. Delete relay with a floating address plus a kept one: "Remove from Daal
   only" says "Write these addresses down." («این آدرس‌ها را یادداشت
   کنید.»).

Wave 9 rows (2026-12-12, branch `wave9`). Results in
`docs/backlog-post-45.md` section 26, "Wave 9".

W9-1. The standby id is not a new address (STANDBY-ID-AS-NEW).
1. Relay with a standby: Danger zone, Change the address, Details, type the
   standby's floating IP id, Change.
2. Pass: the red field line "That is this relay's standby address. Enter
   another."; edit the field: it goes. Hetzner unchanged, no daal-eph rule,
   no "Unused address" line on the relay page.

W9-2. Grades after a normal Disconnect (Sony).
1. Connect, Disconnect, open Files at once.
2. Pass: "Works here" with green bars; Home's way list keeps its grade.
3. Disconnect, then move from Wi-Fi to mobile data: no "Works here" from
   the Wi-Fi record.

W9-3. A deleted relay (re-walk of W8-A5).
1. Connect on a relay, disconnect, delete the relay, Connect again (cancel
   after the ways are tried). Also with a phone holding only that file.
2. Pass: "Worked before", grey dot and grey bars; no green.

W9-4. The kept card after a switch to standby (KEPT-CODE).
1. On a relay with no file for everyone (one held by unknown people makes
   the step-3 line the right one), change the address, give everyone a new
   file, Switch to standby, add one person.
2. Pass: "Old address … still answers and costs money." / "Send the standby
   code to everyone first." / red "Give it back anyway".
3. With one person whose file predates the standby: "Give each person a new
   file first."

## Wave 10 walk (2026-12-12/13, APK 0.3.0-afb4c3e, relay RT-W10)

Results are in `docs/backlog-post-45.md` section 26, "Wave 10 walk".
Rows for the next build:

W10-1. The standby code mid-outage (STANDBY-CODE-NO-KICK).
1. Person's phone connected through the moved-to address; on the
   publisher phone Switch to standby, then Give it back anyway.
2. When the person's phone says "Reconnecting…", Files, +, I was sent a
   code, type the code, Use the code.
3. Pass: within a few seconds a pass starts and connects on the standby
   (`auto try … variant=a:standby` first), not 5 minutes later.
   2026-12-13 (W11, 0.3.0-08ea04c): PASS, connected on the standby 0.5 s
   after the code ("standby key kick=pass").

W10-2. Give-back under a connected phone (GIVEBACK-STALL-MISSED).
1. Before step 1 of W10-1: `adb logcat -G 16M`, Chrome open on the
   person's phone.
2. Give it back anyway; load two pages.
3. Pass: "liveness check now reason=stalled" within a minute of the first
   hung page. If not, keep the log from the give-back on (survey,
   "auto best stay", any check result) for the bug.
   2026-12-13 (W11, 0.3.0-08ea04c): PASS, stall check 11 s after the
   first new page (18 s after the unassign).

W10-3. Remembered standby on an unattended pass (wave 10 lane B, not run).
1. Owner turns on Always-on for Daal; person's phone connected on
   `a:standby` (W10-1).
2. Reboot; unlock.
3. Pass: "engine is up; telling it again" before "auto start", and the
   first try is `variant=a:standby`. Owner turns Always-on off again.


## Wave 11 walk (2026-12-13, APK 0.3.0-08ea04c, relay RT-W11)

W11-1. Reopen after a Recents swipe (REOPEN-BLANK).
1. Person's phone connected. Swipe Daal away in Recents, reopen it; ten
   times, a few seconds apart.
2. Pass: every reopen shows the live page ("activity re-created: page
   attached" each time, never "window failed: … already exists"); same
   process; VPN up; thread count (`ps -T -p <pid> | wc -l`) flat.
   2026-12-13 (W11): 2 of 11 reopens blank (the next one recovered);
   threads flat, VPN up.
   **PASS 2026-12-13 (W12, APK 0.3.0-4e69439, relay RT-W12, Sony):** 40 of
   40 reopens showed the page (20 at 3 s gaps, 20 at 10 s); "plugins
   reloaded", "page attached" and "activity gone" 40 times each; no
   "already exists", "page build never ran" or "second wake"; one pid, VPN
   up throughout; threads 82 to 87, flat over the last 15 cycles. Three
   reopens while disconnected also showed the page.

W11-2. Create before destroy (Android 11, wave 11 tao D-T2; not run).
1. On an Android 11 phone, connected: Back on the root screen, reopen
   Daal at once.
2. Pass: same pid, VPN up, live page; in the log "tao: create before the
   older activity's destroy: context replaced", then "destroy of an older
   activity: its window ends, the current one kept", then "activity
   re-created: page attached to the running app".


## Field test

Test mode (`specs/field-test-v1.md`): a TEST phone records what happens
and sends sealed reports to the owner's report inbox. Test phones only:
the field-test APK goes on the Sony, never on a family phone. The
Samsung keeps the release APK and the publisher's keys.

Needs: both APKs of this wave, built from one commit:
`DAAL_FIELD_TEST=1 tools/release/build-apk.sh` (files end in
`-ft-<label>.apk`) for the Sony and `tools/release/build-apk.sh` for the
Samsung; the Google account made for Daal for the inbox, as a project of its own
(never inside the update channel's script);
the testers' daily relay and a SEPARATE test relay, both rented for this
walk; on the Samsung, the Reports inbox connected and the Sony's person
marked "Test phone" (a new file made after that, opened on the Sony).

The lab runs the same paths against its own Google (`./e2e.sh full`,
worlds `report-drop` and `report-drop-guard`); these rows are what only
a real phone and the real Google can show.

| # | do | pass | seen |
|---|---|---|---|
| FT-0 | **G-2, before any field use (owner or lead).** Outside Iran, Sony on the field-test APK, the owner's real inbox: one network test run (a GET through the Google front) and one report sent (a POST through the front, `ft.report` then wait for the upload). | The Samsung's "Get new reports" shows the report; it opens. Until this row passes, only the copied text and the shared file are relied on. | PASS 2026-12-13 outside Iran (home network): network_test report sent direct through the Google front with Daal disconnected (TLS ok, HTTP 200, 2 parts); later person and pass_failed reports also went direct. Repeat inside Iran. |
| FT-1 | Settings on both phones; the APK file names. Then on the laptop: a release build whose engine carries the sentinel. | Sony: version line ends in `-ft` (e.g. "0.3.0 (676b630-ft)"); its file is `daal-<ver>-<commit>-ft-<label>.apk`. Samsung: no `-ft`. `./daal release-check` and `build-apk.sh` without `DAAL_FIELD_TEST=1` refuse an engine with the sentinel (`build-apk.sh --self-test` covers both directions). | PASS 2026-12-13 |
| FT-2 | Sony: open the tester file. Samsung (release APK): open a file of a person marked as tester too. | Sony: the badge "Test mode until {date}" on the main screen and the Status page, date as on the Samsung's person row. Samsung: nothing new anywhere. | PASS 2026-12-13 |
| FT-3 | Sony connected. Status, "Copy a report only the publisher can read"; wait two minutes. Samsung: Reports inbox, "Get new reports". | The report arrives, opens; the row shows the Sony's person name, the trigger `person`, "Sender not verified". Status Details on the Sony: "0 waiting, last sent {time}". | PASS 2026-12-13. "Last sent" shows the UTC hour as an exact time (finding f). |
| FT-4 | The daily relay blocked (owner's firewall rule on the relay, or the server off). (a) Sony disconnected, press Connect once. (b) Sony connected first, then block; leave it running. Then unblock. | (a) A `pass_failed` report arrives with the app disconnected (direct through the front). (b) A `pass_failed` report arrives while the main screen says it cannot connect (the recovery window's one try); after unblocking, a `reconnected` report whose Sending section shows the recovery try as ok. | (a) PASS 2026-12-13: both relays powered off, all 6 ways timed out, pass_failed arrived. (b) 2026-12-14 on 0.3.0-f7eae68-ft, test relay FT-D: with the default relay (no update places) the Sony held «Reconnecting…» with 1 report waiting and sent nothing until the server came back (`skipped why=tunnel_required`; no recovery walk, the pack had no recover targets): FINDING a. With Updates through Google and GitHub on: PASS, the recovery walk at 23:33 sent the waiting `pass_failed` while the relay was still off, and the `reconnected` report shows `recovery ok, path: recovery, parts_sent: 1`. |
| FT-5 | Sony: "Copy a report…", paste it into a messenger, send it to the Samsung's owner; on the Samsung, "Paste a report", paste. | It opens as a short report from this person. The pasted text begins with letters and digits, never `{`. | PASS 2026-12-14 without a messenger (copied on the Sony, typed into the Samsung's paste field): 84 lines of base32, no `{`; it opened as «person · … · short» from Sony4. |
| FT-6 | Sony connected; kill Daal (Settings, Apps, Force stop), then open it again. | A `restart` report arrives; App and phone shows the process start with its exit reason, `user_requested` since finding g's fix. The report still fires on a Force stop because the VPN was wanted and is not running (`vpn_wanted && !vpn_running`, field-test spec §4.1 `restart`); with the VPN off before the Force stop, none fires. | PASS 2026-12-13 (after the 30-min cap). Exit reason reads "other": the newest exit record is the WebView sandbox process, not Daal (finding g). |
| FT-7 | Sony connected on mobile data for a few minutes, then on Wi-Fi; "Copy a report…". | One report shows both networks in order, with their resolvers in the named fields only. | PASS 2026-12-15 on 0.3.0-f7eae68-ft, home Wi-Fi then the Samsung's hotspot (Wi-Fi, not mobile data: the Sony has no SIM): Networks (2) in order, home `metered: no` then hotspot `metered: yes`, both `validated: yes`; `dns_servers` empty and no resolver anywhere else in the short report. The engine said `network changed: connections from the old network dropped` and reconnected by itself. |
| FT-8 | NT-REHEARSE (R43 again): on the Sony, Settings, Advanced, "Network test", against the SEPARATE test relay. | It ends with "The test finished"; "Also queued for the publisher" shows; "Send report" still opens; on the Samsung a `network_test` report arrives with its test block (`relay_hellos` above 0). A test relay that is the daily relay is refused. | PASS 2026-12-13: 22 steps, relay_hellos 7, ~103 s, after the protect() fix (PR #46). Daily-relay refusal not tried. |
| FT-9 | Samsung: turn "Test phone" off for the Sony's person; re-sign; revoke the slot; the Sony takes the new file. | The marker is gone on the Sony; Status Details no longer shows a queue; a report copied before is not sent. | PASS 2026-12-13 through the inbox: the queued report came back `revoked`, test mode off (`fieldtest off why=revoked`), nothing delivered. BUT importing the new file did not end test mode by itself (finding j). Re-walk 2026-12-14 on 0.3.0-7d93b70-ft: a new file after OFF ended test mode at import (`fieldtest off why=no_gate`). Found: after a same-server new file, every way cooled down for 10+ min and Try again was off; fixed on fix/servers-walk (6ae409a3, ab77636b, b2f88267). Re-walk PASS 2026-12-14 on 0.3.0-bde8dbe: with the old file the Sony failed `category=unknown` and Try again stayed on; after the new file (`route refreshed … reason=new_profile`) it connected through SV-C in 6 s. |
| FT-10 | A tester file whose `until` has passed (or the Sony's date set past it, then back). | Test mode off by itself: no marker, nothing queued or sent. | PASS 2026-12-14: Sony date set to 2027-02-13 (auto time off): `fieldtest off why=expired` within a minute, the marker gone, Status showed «Copy a report for my helper»; date set back (auto time on), test mode stayed off. |
| FT-11 | Samsung: Reports inbox, paste the update channel's address (the Google account's web app). | Refused: "This is the update channel's script. Add the inbox as a new project." Nothing changes. | not done 2026-12-14: needs the update channel's web-app address, which the app does not show and the owner has. |
| FT-12 | FT-G3, at the paste: connect the inbox (its own project on the Daal account). | It connects ("Inbox connected"): the test part was written, read back and deleted under the full Drive scope (FT-G3: `drive.file` was refused by DriveApp on 2026-12-13; the owner chose the full scope on the Daal account). If it says "The script could not save a file.", check that appsscript.json names `auth/drive` and setup was run again. | PASS 2026-12-13 (full Drive scope). |
| FT-13 | Both APKs from this wave: a report fetched on a Samsung still on the old build. | The old Publisher says the report is not ours; the new one opens it. | not done: needs an older build on the Samsung, which means uninstalling it (never on the main phone). Covered by engine tests only. |
| FT-14 | After the walk: delete both test relays at the hosting company; turn off "Test phone" for every person. | The hosting console lists no test server; no person row shows "Test until". | PASS 2026-12-13: both relays deleted, Hetzner lists no server and no IP; Sony1 is no longer a test phone. |
| FT-15 | **Another VPN set to Always-on (field finding 2026-12-15, fix/other-vpn).** Sony on the field-test APK, test mode on: install another VPN app, connect it once, and set it to "Always-on VPN" (Android's VPN settings, the gear next to it). If Daal was allowed before, reset that first (`adb shell appops set org.daal.desktop ACTIVATE_VPN default`) so step (c) shows the permission screen. With Daal disconnected: (a) Connect on the main screen; (b) Files → the file → "Connect with this file". Then switch Always-on off and disconnect the other app (its key icon gone from the status bar): (c) Connect; leave Android's permission screen up for about 5 s, then Cancel; (c2, optional, to calibrate the guess) Connect again and Cancel at once, and note which line shows and its elapsed_ms in FT-16; (d) Connect again and allow it. | (a) and (b): one short line, "Another VPN app is blocking Daal. Turn off its Always-on VPN.", with "VPN settings", which opens Android's VPN list; Details shows `consent_blocked_other_vpn`; no Psiphon/Lantern/Tor card on the main screen; Try again stays on. Not «مشکلی پیش آمد.». (c) "Daal needs permission to connect. Try again and allow it.", Details `consent_denied`. (c2) May show the other-VPN line: a Cancel under 1.5 s counts as blocked (`FAST_MS` is a guess); not a FAIL. (d) Connects. | PASS 2026-12-16 (Sony, 0.3.0-350f444-ft, test mode off; other VPN Psiphon 2.5.18, Always-on; test relay DT1). (a) and (b) showed the line and "VPN settings" (opens Android's VPN list, Psiphon "Connected / Always on"); Details `consent_blocked_other_vpn`; Try again stayed. (b) also shows the line on the Files page behind the sheet, so it appears twice. (c) The first Connect asked nothing and connected: Android keeps an earlier OK. Reset it with `adb shell appops set org.daal.desktop ACTIVATE_VPN default` to get the permission screen. Cancel after ~5 s then gave `consent_denied`. (c2) A Cancel at ~1.2 s gave the other-VPN line, as expected. (d) Connected through DT1, VLESS Reality, 0.2 s. FT-16/17 skipped by the owner (they need test mode, which needs the Samsung's inbox). |
| FT-16 | After FT-15: Status, "Copy a report…"; open it on the Samsung (it must run this build too: an older Publisher refuses a report holding `consent_*` entries as not ours), App and phone. | Life holds `vpn consent_asked` (other_vpn yes) and `vpn consent_blocked` with `elapsed_ms` and other_vpn, then `consent_asked` / `consent_denied` for (c). The blocked one's why says what caught it: `always_on_other` (Android let Daal read the setting), else `fast_return` or `other_vpn_quick` (timing). Write down its elapsed_ms: the 1.5 s and 2 s limits in `vpn/ConsentVerdict.kt` are guesses, so a Cancel under 2 s while another VPN is up is reported as blocked (`other_vpn_quick`), and (c2) may be too. The Networks row from while the other VPN was up shows other_vpn yes. Nowhere the other app's name or address. | not yet walked |
| FT-17 | **process_start after test mode comes on mid-process (fix/other-vpn).** Sony with test mode off (a file without the test slot): open Daal and leave it running. Then open the tester file, so test mode comes on in the running process; connect; a few minutes later, "Copy a report…". | App and phone shows the device (maker Sony, its model, sdk not 0) and a power row from when test mode came on. No process start row at that time and no `restart` report: the copy sent again only fills the device. | not yet walked |

Found on the 2026-12-14/15 FT walk (0.3.0-f7eae68-ft, test relay FT-D), to fix:

- a. A relay built with the defaults has no update places, so a held phone gets no recovery window and its failure report waits until the relay is back. Field-test relays need Updates through Google or GitHub on; say so where the test phone is switched on, or turn one on by default for them. Fixed on fix/walk-findings (3f52a1c4): a test phone on a relay with neither update place gets one line under its switch and «Turn on» (Google when connected, else GitHub), and a test phone whose file predates Google is «Needs a new file». Fixed on fix/walk-findings (cffefc76): the Persian line names the row in guillemets, «به‌روزرسانی از راه Google», so it does not read as updating the phone.
- b. After an update place is turned on, the relay says «1 person needs a new file» but the person row still says «Ready» and «Send» gives the old file (byte-identical). Only «Give a new file» gives one with the update places. Fixed on fix/walk-findings (3f52a1c4): a person the note switch counts is «Needs a new file» on their row, so the row's step is «Give a new file», not «Send».
- c. For a person just switched to a test phone, «Send» asks «Give Sony4 a new file? Sony4's current file stops working.», which reads oddly when the point is to add test mode. Fixed on fix/walk-findings (3f52a1c4): for a test phone whose file lacks the slot the sheet says «The new file turns on test mode. The old one stops working.»
- d. The inbox says «1 new reports». Fixed on fix/walk-findings (d539bfbc): one report reads «1 new report»; Persian keeps «۱ گزارش تازه».
- e. Reports from an earlier person with the same tester address now show under the new person's name. Fixed on fix/walk-findings (340e5952): a report is named after the person row its slot was made for; older slots name the person live that day, or no name when unsure. Fixed on fix/walk-findings (cffefc76): a removed person's slot is no longer given to the next person with the same address (file, gate, People row), and «Remove from list» stops a reused row id from taking the earlier person's reports.
- f. «Copy a report» on the phone gives no visible sign that it copied. Fixed on fix/walk-findings (696734db): the Status button itself turns to «Copied» with a tick for 4 s (and is off while the report is made); the toast stays.
- g. Turning off Updates through GitHub leaves the public repository in the GitHub account («Repository … stays in your GitHub account.»); there is no way to delete it from Daal. Fixed on fix/walk-findings (453a68e4): a «Delete on GitHub» button under that line opens github.com/<owner>/<repo>/settings; Daal's key still cannot delete it.
- h. The build wizard's wait line read «تلاش ۱ از ۶۰ ۰:۰۰:» in Persian. Fixed on fix/walk-findings (425decca): the m:ss is isolated and Persian takes «،» instead of the middle dot.

Found in the field 2026-12-15 (Iran, the first testers on IR-T1):

- Readings from Maman and Baba exist (reports in the inbox; notes kept outside the repository): both connected and made calls through IR-T1. Maman's `pass_failed` report shows all three families failing together for about two minutes, then recovering, and the Google recovery path worked from inside Iran. Baba's auto pick took WebSocket-TLS on the standby address and his call was slow; VLESS Reality chosen by hand was smooth (to look at later: why the pass chose it first).
- A third tester's phone had Psiphon set as Android's "Always-on VPN". "Connect with this file" stopped at once with «مشکلی پیش آمد.» and no tries: Android closed its VPN permission screen unseen. Her report held nothing about it, and its device block was empty (maker and model blank, sdk 0), because test mode came on after the app had started. Switching Always-on off in Android's VPN settings fixed it (turning Psiphon off in its own app does not). Fixed on fix/other-vpn: Daal says why, with a button to Android's VPN settings (F1); the permission step is in the report (F2); process_start is sent again when test mode comes on (F3); the recipient pages tell people to switch the other VPN's Always-on off first (F4). Walk FT-15 to FT-17.

## Server visibility (SV)

Spec: `specs/server-visibility-v1.md` (§11). New relay → "Your existing
servers" lists every server on the account with its label; Accounts →
Servers lists every server with its price and deletes one no relay on
this phone uses; the Publisher page shows "N servers not on this phone ·
€X/month" at most once a day.

Devices: the spare Sony (wipeable) is "this phone" for every destructive
row; the desktop is "another device"; the main Samsung does the
read-only rows only (SV-1, SV-2, SV-10). Needs an APK whose engine `.so`
carries `account-audit --with-servers` and `account-delete-server` (W5),
and the matching desktop helper. Every test server is deleted right after
its row: no idle servers. The Persian is written (reviewed on Opus,
2026-12-14): Persian screens show no English stand-ins.

| ID | step | expected | result |
|---|---|---|---|
| SV-1 | Samsung: Accounts → Servers. | Every Hetzner server in the project is listed. Location, created date and monthly price match the Hetzner console (gross, including the IPv4). The top total equals the sum. The Samsung's own relays read "{name} on this phone". | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-2 | Samsung: open Details on one server. | id, type, IPs and price parts are shown. "Backups, snapshots and traffic are not counted." is in the fold only. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-3 | Desktop: make test relay B. Sony: Accounts → Servers. | B reads "Made by Daal, not on this phone". The desktop shows the Sony's relay as "… not on this computer". | not run (needs the desktop) |
| SV-4 | Hetzner console: create a plain server C. Sony: Servers. | C reads "Not made by Daal" with its price. | FAIL 2026-12-14: a plain server got a gone relay's recycled IPv4 and read as that relay's; fixed on fix/servers-walk (cbfdb1f5, 3232a0e3). Re-walk PASS 2026-12-14 on 0.3.0-bde8dbe: plain-d took relay SV-C's recycled IPv4 (SV-C's server deleted at Hetzner), read "Not made by Daal" on Servers and in the wizard list; removing SV-C with "Delete the server too" said "Server was already gone" (sheet: "The server is already gone.") and left plain-d running. |
| SV-5 | Sony: Delete C. | The confirm title is "Delete <C name>?", with two lines (warning, "Stops €X/month…"). After the confirm: "Deleted.", C is gone in the console, the list reloads and the total drops. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-6 | Sony: Delete B. | Confirm line "It may run a relay elsewhere…". After the delete: B's server, its `daal-relay-<id>` firewall and its one-shot keys are gone in the console. The desktop's relay B soon shows "The server is gone." | not run (needs the desktop) |
| SV-7 | Console: turn on delete protection on a test server. Sony: Servers. | It shows "Protected" and no Delete. Turn protection off, then delete the server from the console. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-8 | Sony, airplane mode: Servers. | "Could not read Hetzner." with Try again. No "0 servers", no Delete, no total. Back online, Try again lists everything. | not run (airplane mode) |
| SV-9 | Sony: with a not-here server present, clear app data or wait 24 h, then open the Publisher page. | The line "1 server not on this phone · €X/month" shows in the Accounts card. A tap opens Servers. Back on the Publisher page, the line is gone, and it stays gone on reopening until the set of servers changes. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-10 | Samsung: Publisher page with only its own relays on the account. | No reminder line. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-11 | Sony: New relay → step 2. | Every server is listed with its label. The Sony's own relay A reads "A on this phone". Nothing is selected. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-12 | Sony: tap A's server. | The sheet "Use A's server?" opens with no choice selected and the button disabled. Pick "Rebuild A": the Confirm opens A's page with the Danger zone open on "Same place". Cancel there. The draft relay is not left in the relay list. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-13 | Sony: run the "Same place" rebuild on A to the end. | A has a new server in the same location and a new address. The renew banner appears. A person file renewed from it connects. The old server is gone in the console. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner): the old server's firewall `daal-relay-180789208` was left on the account; fixed on fix/servers-walk (dd31b2a1) |
| SV-14 | Sony: New relay → tap A's server → Start fresh → Build. | A leaves the relay list. The new relay is built on the same server id (console). The console shows a `daal-uses` label on it. Servers lists it once, as "<new> on this phone". A's old files stop working. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |
| SV-15 | Desktop (holding a restored backup that still has A): Remove A → "Delete the server too". | The server is NOT deleted: "Another relay now uses this server. Daal kept it." | not run (needs the desktop) |
| SV-16 | Sony: give a relay a standby address, then New relay → tap that relay's server. | "Start fresh" is replaced by "{relay} has extra addresses. Remove them first." | not run (would rent a standby address) |
| SV-17 | Sony: start a New relay build and kill the app during Build. Reopen → Servers. | That server reads "Unfinished setup on this phone", with no Delete. The wizard resumes with it chosen. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner): first resume was refused E_SERVER_IN_USE_HERE by the same recycled-IPv4 claim (old relay RT-FT); passed after RT-FT was removed |
| SV-18 | Sony, Persian: Servers and the wizard list. | Every line is Persian (no English left) in an RTL layout and reads naturally. Server names, IPs and prices are kept LTR and are not garbled («ماهی ۴٫۵۹ یورو»). | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) with nits (fixed: separators, ماهی/ماهانه, digits) |
| SV-19 | After the walk. | The console lists no test server, no floating or primary IP and no volume. | PASS 2026-12-14 (Samsung release 7d93b70, Hetzner) |

## Old Android and APK size (OA, 2026-12-15, APK 0.3.0-1b98ef6)

Phones: Galaxy S8+ SM-G955F, Android 9, Chrome 72 never updated, then Chrome 101 (it runs 32-bit apps too); Sony XQ-AS52, Android 12, 64-bit and 32-bit APK (`adb install -r --abi armeabi-v7a`); emulators daal-old7 (Android 7.0) and daal-old9 (Android 9), x86_64 test build signed with the debug key, never on a phone.

| Row | Steps | Expected | Result |
|---|---|---|---|
| OA-1 | APK size | Smaller download and install, nothing lost | PASS: arm64 35.2 → 30.3 MB download, about 127 → 103 MB installed; arm32 34.5 → 29.9 MB, about 113 → 95 MB. |
| OA-2 | Old web view: open Daal on a never-updated Chrome | One line in Persian and English telling what to update, not a blank screen | PASS on the S8+ (Chrome 72) and both emulators (web view 69): «برای استفاده از دال، Chrome و Android System WebView را به‌روز کنید.» |
| OA-3 | Same phone after Chrome is updated (101) | The app runs; Persian right-to-left screens look right | PASS on the S8+. |
| OA-4 | Android 7.0/7.1: open Daal | It starts | Was broken in every release: "Daal has stopped" before any screen (Jackson checks a class Android has only from 8). Fixed (611e6dd6); PASS on daal-old7. |
| OA-5 | 32-bit APK on Android 8 or later: Connect | It connects | Was broken in every release: the engine was killed by Android's system-call filter (ARM call 49, geteuid, from the SQLite C port), seen on the Sony with 0.3.0-bde8dbe. Fixed (modernc libc patch + gate). PASS: the Sony on the 32-bit build connected through S8-T with VLESS Reality (0.2 s), Naive (0.4 s, 32-bit Cronet) and WebSocket TLS; the 64-bit build reconnected after the reinstall. The x86_64 version of the same crash also passes on daal-old9. |
| OA-6 | Publisher on Android 9 in 32-bit: rent a relay from the S8+ (new server helper without prometheus) | The relay is built | PASS: S8-T built in about 4 minutes, Hetzner cpx02 fsn1; deleted afterwards with "Delete the server too" («سرور حذف شد»); Hetzner then listed nothing. |
| OA-7 | Android 9: «Save to phone» for a person's file | One storage prompt, then the file in Download; a second save does not overwrite | PASS on the S8+: the prompt came once, the first save worked, the second became «Sony5 (1).sbpx». |
| OA-8 | A 32-bit ARM emulator | — | Not possible: emulator 37 refuses ARM images on this machine. Covered by OA-5 on real phones. |

Seen on the way, small: the wizard's attempt line reads «تلاش ۱ از ۶۰ ۰:۰۰:» (the colon lands at the wrong end in right-to-left).

## Opening a file from another app (2027-01-01, Sony, Android 12)

OF-1. Daal running in the background, tap a `.sbpx` in Google's Files,
choose Daal. Pass: the running page shows the file's own answer; `dumpsys
activity activities` lists one MainActivity, in Daal's task.
0.3.1-121db6c: **FAIL**, a white page, a second MainActivity inside Files'
task (`resultTo` set), "the old window is still there" after 30 s.
0.3.1-8d72032: **PASS** (junk file, and a real file made for another phone).
OF-2. The same with Daal swiped away in Recents first. **PASS** (8d72032).
OF-3. Files, Share, Daal. **PASS** (8d72032).
Not tried: a messenger, Android 9.
