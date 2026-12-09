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
  `client-ui/src/i18n/d2/*.en.json` and `*.fa.json` on 2026-12-05. Where
  a sentence has `{n}`, `{name}` or `{when}`, the screen shows a number,
  a name or a time.
- Write the date and "pass", or the exact words seen, in the result
  column of a copy of this table. A row with no result was not seen.
  "Freeze" means the app stops answering touches or Android shows "isn't
  responding".
- "Seen" says when a row was last recorded as seen on a phone, as far as
  the papers in the tree say (`docs/backlog-post-45.md`, TW-4). "not
  recorded" means no paper says it was seen; it may still have been.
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
| R3 | Samsung: open the live relay's page, press "Check now" | "Working, as far as this phone can tell.", with "The relay answers Daal.". Not "The relay now states different keys from the ones in the file you signed, without having been rebuilt. Nothing legitimate does that: the server, or the way to it, may be someone else's. The way forward is a rebuild." | not recorded |
| R4 | Sony: connect with the file it already held, no new file | "Connected", and a website opens. | not recorded |
| R5 | Both phones: Settings, the version line at the bottom of the page | "Daal 0.3.0 (xxxxxxx)", where xxxxxxx is the commit id in the APK file name (on a test build the id ends in -test). The same on both phones. | not recorded |
| R6 | Samsung: the publisher backup card | The date of the last backup is still there; nothing asks to set up the keys again. | not recorded |

### B. What this build must not leave behind (wave 2)

| # | do | pass | seen |
|---|---|---|---|
| R7 | `adb -s <serial> shell bmgr backupnow org.daal.desktop` on each phone | Android does not back up Daal: the answer says the package is not eligible or has backup turned off. Nothing of Daal is copied to the Google account or to a new phone (ANDROID-BACKUP). | not recorded |
| R8 | In another app (a note, a browser page), share some text | Daal is NOT in the share list. | not recorded |
| R9 | Send a person's file to the Sony in Telegram, then in WhatsApp; tap it | "Open with" offers Daal, and Daal opens it to be added (UX-19). | not recorded |
| R10 | Samsung: a relay's danger zone, with developer tools off | No way to save a plain, unencrypted key file. The page points to the encrypted backup. With developer tools on, "Save recovery key" is there and still asks "Save an unencrypted recovery key?" first (PB-21). | not recorded |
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
| R12 (P1) | Tap Connect on the home screen | "Checking the connection…" for a moment, then "Connected". A website opens. Not "The server can't reach the internet. Tell the person who gave you the file." (write down the hosting company and region if it is). | 2026-11 (truth wave) |
| R13 (P2) | Disconnect | "Tap to connect" within a second. | 2026-11 (truth wave) |
| R14 | On "Files", the file's card: "Connect with this file" | Connects; the home screen says why this way was used, for example "The first way Daal tried worked" or "{family} did not get through here, so Daal used this one". | not recorded |
| R15 | Switch between every way of the file, one after another, from "Files" | Each one connects, or says in words why not. | 2026-11 (truth wave, four routes) |
| R16 (P5) | Switch the server OFF in the console. Tap Connect | "Checking the connection…", then within about 8 seconds "Could not connect on this route. Try another one.". No freeze. Not a bare "Tap to connect" with no reason. | not recorded |
| R17 (P6) | Right away, Connect again on the same way, from "Files" | "This route failed a little while ago, so Daal is giving it a rest. Try another route, or try this one again in a few minutes." | not recorded |
| R18 (P7) | After 5 minutes, Connect, and tap the button again while it says "Checking the connection…" | The button reads "Cancel"; the check stops at once, no freeze, no error left behind. | not recorded |
| R19 (P8) | Server ON, wait a minute, connect. Then switch the server OFF while connected | Within about a minute "Reconnecting…" ("Connection lost"). "Disconnect" stops the retrying. | not recorded |
| R20 (P18) | Whenever a connect ends with "The network is too slow right now." or "The server can't reach the internet. Tell the person who gave you the file." | The main button tries the SAME way again. Cannot be forced; tick it if it happens. | not recorded |
| R21 (P17) | Import the same person's file made BEFORE a disguise change (R33), or a file missing some ways | Either "File added" with the list "Some ways to connect are not in this file", each line in plain words, or a plain refusal. Never raw text from inside the file, never a code. Write down what you saw. | not recorded |
| R22 (P19) | The whole session | No freeze; Android never offered "Close app / Wait". | |

One-time rows. P3 and P4 checked that a file made by the app before
relay-v1.5.1 is refused ("This file was made by an older version of Daal. Ask the person who gave it to you for a new one."). They only
matter on a phone that still holds such a file. Skip them unless it does.

### D. The person's phone: when the relay is blocked or moved

| # | do | pass | seen |
|---|---|---|---|
| R23 | Sony, not connected: the file's card, "Test the backup update routes" | The sheet "Backup update routes" says "Checking each backup route on this network. This can take up to two minutes.". Then the rows "GitHub" and "DNS" (and "Google" if that switch is on). GitHub: "Works", and "Your file is up to date.". Wrong: "Answered, nothing new" with "Nothing new came through the backup routes." (the note is empty or did not open). | not recorded (wave 1 walk step 8 is the first) |
| R24 | Samsung, the relay's page, "More protection", open "Protection details": "Switch to standby", "Switch now". Then, in the same fold, "Show the standby code" | "This relay now uses its standby address." and the code of 26 letters and numbers. No line "People's apps were not told about the switch this time. Send everyone the code above.". | not recorded |
| R25 | Sony, not connected: "Check for a new address" | "Found a new address. Daal is using it now.", then it connects on the standby address with the file it had. | not recorded |
| R26 | A second test phone or the Sony after re-importing the old file: Add, "I was sent a code", type the code | "Code accepted. Your app uses the new address from now on.", then it connects. | not recorded |
| R27 | Only with the owner's yes (a small cost): move the relay's address and follow the wave 1 walk, steps 10 to 12 | As written there. | not recorded |

### E. The publisher's phone

| # | do | pass | seen |
|---|---|---|---|
| R28 | The relay's "More protection" section | "Standby address", "Hide behind Cloudflare", "Updates through GitHub" and "Updates through DNS" each show "On". The GitHub row: "The last note carries a real update. Phones that read it learn about this relay's latest file.". The DNS row before any switch: "Nothing to send yet. This note carries only the standby address, so it stays empty until you switch to the standby.". No "Setup did not finish.". | not recorded |
| R29 | Before anyone is on the relay, the Cloudflare row | "Cloudflare is set up. It starts working once you add the first person to this relay.". After the first person is added it shows "On". | not recorded |
| R30 | The Sony connects on the Cloudflare way only (pick it on "Files") | "Connected"; a website opens. | not recorded |
| R31 (P14) | Add a second person, then remove them | Both finish; no message containing `401` or `unauthorized`. | not recorded |
| R32 | Make a backup on the Samsung ("Make a backup"). On the Sony, before it is wiped for a publisher test: "I have a backup from another phone", the file and the 12 words | The Sony lists the same relays and people. Its relay page "Check now" says "Working, as far as this phone can tell.". No relay page on the Sony shows "Your check words changed" (W-1). Then wipe the Sony's Daal (the backup holds the keys to the family's relays; never leave it restored on a test phone). | not recorded |
| R33 (P15) | Danger zone, "Change this relay's disguise", "Change disguise" | It finishes; the result says in words who needs a new file. R12 still passes with the file already held, on another way. | not recorded |
| R34 (P16) | After R33, give a new file, import it, connect on naive | "Connected" (the certificate followed the new disguise). | not recorded |
| R35 (P13) | Only with the owner's yes (a server for an hour): a second relay with "More ways to connect" switched on, a person, a file | The extra ways are listed and connect. Delete it with "Delete the server too" and check the console. | not recorded |

### F. Checks the field findings still wait on (FIELD-PHONE, TW-4)

These come from `test-rigs/worldbox/FINDINGS.md` and the truth wave. The
rig cannot see them; only a phone can.

| # | do | pass | seen |
|---|---|---|---|
| R36 (P9) | Android settings, Private DNS **Off**. Connect on **naive**; open a site you have not opened today, by name. Then the same on any second way | The page loads on both. | not recorded |
| R37 (P10) | Still on naive: a one-minute voice call in any messenger (calls are UDP) | Sound both ways. Note delay or battery. | not recorded |
| R38 (P12) | Leave naive connected for a day of normal use. Then `adb -s <serial> logcat -b crash -d > crash.txt; grep -i -c -e libdaalcore -e libcronet crash.txt` | Prints `0`. | not recorded |
| R39 | Connected, switch to another way from "Files" without disconnecting first | The new way carries traffic; no gap longer than a few seconds; no freeze. | not recorded |
| R40 (P11) | If you have Tor bridges: Add, "Add Tor bridges", paste them | Daal says plainly what it can do with them ("Your Tor bridges": "This build of Daal cannot use the Tor bridges you have. Orbot can: send them to Orbot, or let Orbot scan them from this screen."). Write down what you saw. | not recorded |
| R41 | After a disguise change (R33): connect on naive with the new file | "Connected". | not recorded |
| R42 | A DNS log on the hotspot or router. Connect, browse for five minutes | Every question goes through the tunnel: the log shows no name the phone asked outside it. The VPN sends all IPv4 and IPv6 traffic into the tunnel and names to 1.1.1.1 and 9.9.9.9 inside it (`DaalVpnService.kt`, `addRoute` and `addDnsServer`). On a network with IPv6, check an IPv6 test page (for example one that shows "your IPv6 address"): it shows the relay's address or none, never the phone's own. | not recorded |
| R43 | Sony, Settings, Advanced, the row "Network test" (shown only once the publisher has sent a test file) | The consent text first; "Start the test"; it ends with "The test is finished" and a summary in plain words. "Send report" makes a locked file; on the Samsung "Open a network test report" opens it. | not recorded |

### G. Persian, and how it looks (OP-2, FA)

Switch Settings, "Language" to "فارسی".

| # | do | pass | seen |
|---|---|---|---|
| R44 | R12, R13, R16, R23 and R28 again | The same steps read: «وصل است», «وصل نیستید», «از این راه وصل نشد. راه دیگری را امتحان کنید.», «راه‌های پشتیبان به‌روزرسانی» with «کار می‌کند» and «فایل شما به‌روز است.», «محافظت بیشتر» with «به‌روزرسانی واقعی در آخرین یادداشت هست. گوشی‌هایی که آن را بخوانند از تازه‌ترین فایل این رله باخبر می‌شوند.». No English left on those screens except names (GitHub, Google, Cloudflare). Numbers in Persian digits. | not recorded |
| R45 | Every screen of the walk, on the Samsung | Nothing sits under Android's own buttons at the bottom or the status bar at the top; the keyboard does not cover the field being typed in; Persian labels have no extra letter spacing; colours are the same as on the Sony; rows start on the right from the first screen (not after a restart). | not recorded (captures of 2026-11-20 exist, no written verdict) |
| R46 | Samsung, when a card lists an old address (Wave 2 walk step 14, or lane 2G-app check G5): the Relays page | The card reads «آدرس قدیمی {ip} هنوز جواب می‌دهد و هزینه دارد.» with the address in Latin digits, left to right and whole. Under it one of: «هنوز زود است: دال مطمئن نشده که برنامهٔ افراد از آدرس جدید باخبر شده است.», «هنوز زود است: اول در «سالم نگه‌داشتن فایل‌ها» «انتشار» را انتخاب کنید.», «اول به هر نفر فایل تازه بدهید، بعد این آدرس را آزاد کنید.» or, when safe, «آدرس جدید منتشر شد. می‌توانید این یکی را آزاد کنید.». A closed «جزئیات». The button is «آزاد کردن» only on the safe line, otherwise «با این حال آزاد شود»; the second opens «آدرس قدیمی همین حالا آزاد شود؟» with two lines and «لغو». Press «لغو»: nothing changes. No English on the card. | not recorded |

### What a failed row means

- R2 empty list: the state folder did not carry over (SD-1). Stop.
- R3 not "Working, as far as this phone can tell." right after an update: the
  publisher library in the APK is stale (runbook step 12) or the relay
  is down; R4 tells which.
- R12 fails on every way right after setup: the table in runbook step 15.
- R16 or R18 freezes: the Android threading change does not hold on a
  real phone. Capture `adb logcat -d`.
- R16 ends on a bare "Tap to connect": the service's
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
publish banner. Each quoted sentence was checked against those files by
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
   line reads "When this is off, Daal leaves experimental routes out when
   it picks a route by itself. You can still choose one by hand." No GitHub
   account needed.
4. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: Accounts, GitHub ("For
   updates through GitHub"), paste the key. Expect "✓ Connected as {name}".
   On the publisher home the Accounts card reads "Connected: Hetzner Cloud
   · Cloudflare · Google · GitHub" (only the companies that are connected
   are named).
5. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: open a relay that has no
   refresh address (nothing under "Keep files working", no Google channel).
   In "More protection" turn on "Updates through GitHub". Expect "Last
   updated ..." and under it, in grey: "The last note carries a real
   update. Phones that read it learn about this relay's latest file." Also
   on the row: "People who already have a file need a new one for this:
   «Give a new file» in each person's menu." Wrong result: any amber line
   that starts "The last note was empty". If it is followed by "This
   version of Daal cannot do this yet. Update the app.", the helper library
   in the APK is stale (step 0). Detail: lane 1B check 1, lane 1D check 1.
6. NEEDS THE REAL GITHUB NOTES ACCOUNT. Samsung: make a file for one person
   AFTER step 5 (a person added one by one, not "File for everyone": "The
   file for everyone does not get these updates."). Sony: import it,
   connect once, disconnect.
7. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: Files, ⋯,
   "Check for a new address". Expect "Looking for a new address…"
   then "No new address. Your file is up to date." Wrong results: "Your
   file has no way to get a new address. Ask the person who sent it for a
   new file." (for this file the ladder must run; this sentence is only for
   a file with nothing to walk, or for a ladder that is backing off after
   failed tries: wait a few minutes and try again), or "Couldn't reach the
   place where new addresses are posted. Try again later, or ask your
   sender for a new file." (the note did not open, or GitHub did not
   answer on this network). If the Sony is connected, the answer is
   "You're connected, so your file is checked by itself. Nothing to do."
   That is not true for this file (nothing checks a file with no mirror
   while a route is up; backlog L5-SENTENCE): disconnect and tap again.
   Detail: lane 1C check 1.
8. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: tap "Test the
   backup update routes". The sheet "Backup update routes" says "Checking
   each backup route on this network. This can take up to two minutes."
   Expect the row "GitHub" to say "Works", and under the rows "Your file is
   up to date." This is the LAD-2 proof. Wrong result: "Answered, nothing
   new" on the GitHub row, with "Nothing new came through the backup
   routes." (the note is filler or did not open). If it says "These routes
   were checked a few minutes ago. ...", wait and try again. Detail: lane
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
    note. Samsung: relay page, "Danger zone", "Change this relay's
    address", "Change address". The sheet "Change the address of {relay}?"
    must say: "This relay has no refresh address, but its GitHub note
    carries the relay's latest file. People whose file you made after you
    turned on “Updates through GitHub” find the new address by themselves
    the next time their app looks. Not instantly, and not while they are
    still connected on the old address. Everyone else needs a new file from
    you." When nobody had a file before the switch and nobody is behind, it
    says instead: "This relay has no refresh address, but its GitHub note
    carries the relay's latest file, and everyone you added one by one has
    a file made after you turned on “Updates through GitHub”. Their apps
    find the new address by themselves the next time they look. Not
    instantly, and not while they are still connected on the old address."
    When a file for everyone exists, under it: "The file for everyone does
    not read the GitHub note. After the move, open “File for everyone” in
    the relay's ⋯ and press “Replace the file”." Wrong result: "The files
    people are holding have no refresh address, so nothing will tell them.
    Every one of those files stops working the moment this finishes, and
    you will have to replace each of them on this page and give the new
    ones out yourself." (or the first-move sentence that starts "The files
    people are holding have no refresh address, so nothing will tell them
    about the new address."). The "Change the address" button stays off
    until the sheet has read the GitHub row. Press "Change the address",
    wait through "Changing…". Expect "Address changed". On a relay's first
    move (no reserved address before) the next line is "The relay now
    answers on the new address. The old address ({ip}) is the server's
    own, so it cannot be released — it is still answering, and anyone who
    has it can still reach this relay."; on a later move it is "The relay
    now answers on the new address. The old one no longer serves." Then:
    "The GitHub note now carries the new address. People whose file you
    made after you turned on “Updates through GitHub” find it by themselves
    the next time their app looks, whenever they are not connected.
    Everyone else needs a new file: choose “Give a new file” in that
    person's ⋯ and give it to them yourself." (or the "everyone you added
    one by one" variant that starts "The GitHub note now carries the new
    address. Everyone you added one by one has a file made after you turned
    on “Updates through GitHub”"). Expect NO line "Not everything
    finished:". Wrong results: "Every file you have handed out has stopped
    working. ..." or "The GitHub note does not carry the new address yet,
    so no app learns of the move by itself until it does. What happened and
    what to do are below." The GitHub row still says "The last note carries
    a real update. Phones that read it learn about this relay's latest
    file."
11. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected, no new file
    given: tap "Check for a new address". Expect "Found a new address. Daal
    is using it now." Then connect: it connects on the new address with the
    file it already had. (If the Sony was left connected during step 10,
    the engine should find the note by itself after the route drops, and
    connect again.) Detail: lane 1C check 2.
12. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: "Test the
    backup update routes" again. Expect "GitHub" "Works" and "Your file is
    up to date." (If step 11 was skipped, expect "A newer file came through
    a backup route. Daal is using it now.")
13. NEEDS THE REAL GITHUB NOTES ACCOUNT, a relay WITH two refresh
    addresses at two companies (R2 and GitHub Pages) and a reserved
    address (a small cost; ask the owner first). A move that keeps going
    when a refresh address fails: this is the coded warning. Make the
    token of one refresh address dead first (revoke it at the company, or
    replace it in Accounts with a key that has no rights). The GitHub
    switch is on and its row shows the real-note line. Move the address as
    in step 10. Expect: "Address changed", the line about the old address
    as in step 10, then "The new note did not reach every refresh address.
    Until it does, apps that can reach only the others do not learn the
    new address. What happened and what to do are below.", then the
    heading "Not everything finished:" with "Fewer refresh addresses than
    needed took the new note." and under it "Under “Keep files working”,
    see which refresh address refused it, then press “Publish now” there."
    No line in raw English. The relay stays on the new address: open the
    relay page again and check its address is the new one, and the move
    was not undone. A phone that reads the GitHub note follows to the new
    address. Wrong results: the move is undone after the note was written;
    the warning is missing; or the result says "A fresh note has been
    published. ..." although a refresh address refused it.
14. NEEDS THE REAL GITHUB NOTES ACCOUNT. Optional, people behind: on a
    relay with three people whose files were made after step 5, remove one
    person and make no new files. Expect at once, in amber beside the
    real-note line: "2 people need a new file before their phone can read
    this note." Give one of them a new file: the line changes to "1 person
    needs a new file before their phone can read this note." at once,
    without waiting for a note. Detail: lane 1B check 5.
15. Optional, needs a Cloudflare zone and a standby address (monthly
    charge), not GitHub: in "More protection" turn on "Updates through
    DNS". Before any switch expect, in grey: "Nothing to send yet. This
    note carries only the standby address, so it stays empty until you
    switch to the standby." After "Switch to standby" and "Switch now":
    "The last note carries the standby address."
16. Optional, no GitHub account: Sony with a file whose pack has a 30-day
    life. Set the phone's date 31, then 45, then 181 days ahead (automatic
    date off). Expect the routes still show and still connect; no route
    says it has expired. Put the date back to automatic. Detail: lane 1C
    check 5.
17. NEEDS THE REAL GITHUB NOTES ACCOUNT. The note-only publish on a relay
    with no refresh address (the relay of step 10). Samsung: relay ⋯,
    "Keep files working". The first line says "People whose file you made
    after you turned on “Updates through GitHub” can repair themselves
    through the GitHub note. Everyone else cannot yet." and the first row
    is "Only the GitHub note can repair the files people are holding". The
    row "Publish the note now" is shown for this relay. Tap "Publish now".
    Expect a green banner and the result row "The GitHub note now carries
    the relay's latest file." Wrong results: a red banner, or "The GitHub
    note was signed. No refresh address was updated." (that red sentence
    is only for a relay that has refresh addresses). If the write did not
    go through, the row says "The GitHub note was signed, but Daal cannot
    confirm it was written. The “Updates through GitHub” row under “More
    protection” says how the last write went. Daal tries again the next
    time it is open." and the banner is not green.
18. Harness only, no phone (`docs/harness-scenarios.md`; these
    states cannot be made by hand). `pub-relay-notes-pack-missing`: the
    GitHub row says "The relay's signed file is missing from this phone,
    so the note cannot carry an update. Restoring a backup of this phone
    puts it back; changing the relay's address signs a new one." and never
    that Daal tries again. `pub-relay-notes-filler-pack-too-big`: under
    the empty-note line, "Fill in the download address under “Keep files
    working” and press Save. Daal then signs a note that points there."
    `pub-address-done-not-signed`: the coded warning "The GitHub note
    could not be signed for the new address, so it still names the old
    one." with the pack_missing sentence under it.
    `pub-keep-note-only-addresses`: the red "The GitHub note was signed. No
    refresh address was updated." with "No download address is set, so
    nothing went to the refresh addresses. Fill it in under “Keep files
    working”, then publish again." Repeat each in Persian (switch as the
    file says).
19. Persian pass (same account needs as the steps above): switch the app to
    Persian and repeat steps 5, 7, 8, 10, 11, 13 and 17. Step 5 reads
    «به‌روزرسانی واقعی در آخرین یادداشت هست. گوشی‌هایی که آن را بخوانند از
    تازه‌ترین فایل این رله باخبر می‌شوند.» under «آخرین به‌روزرسانی: …», in
    the section «محافظت بیشتر», switch «به‌روزرسانی از راه GitHub». Step 8:
    row «GitHub» says «کار می‌کند», and under it «فایل شما به‌روز است.».
    Step 10, the sheet: «این رله آدرس به‌روزرسانی ندارد، ولی تازه‌ترین
    فایلش در یادداشت GitHub هست.» at the start, and the result starts
    «آدرس جدید حالا در یادداشت GitHub هست.». Step 13: under
    «بخشی از کار ناتمام ماند:» the warning reads «یادداشت جدید به تعداد
    لازم از آدرس‌های به‌روزرسانی نرسید.», in Persian, not raw English.
    Step 17: «تازه‌ترین فایل رله حالا در یادداشت GitHub هست.». Step 18 in
    the harness: «فایل امضاشدهٔ رله روی این گوشی نیست، برای همین دال
    نمی‌تواند به‌روزرسانی را در یادداشت بگذارد.» at the start of the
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
2. Expect: the switch turns on and shows "Last updated ..." (the old line,
   kept).
3. Expect, in grey under it: "The last note carries a real update. Phones
   that read it learn about this relay's latest file." Behind it:
   `carried_document` is true and `filler_reason` is ''.
4. No mirror was set up, and nothing asked for one.

#### 2. A relay that was moved reaches the person's phone through the note

1. Make a file for the person, import it on the Sony, connect once.
2. Publisher phone: move the relay to a new address on the same server
   (rotation, address move, rung L3), or switch to the standby.
3. Expect on the publisher: the rotation finishes with no heading "Not
   everything finished:", and in particular no "The GitHub note could not
   be signed for the new address, so it still names the old one." and no
   "The GitHub note was not written, so it still names the old address."
4. Sony: cut its ordinary refresh path (or wait for the ladder), open the
   app. Expect: it applies the new pack and connects to the new address,
   with no new file handed over.
5. Not expected to work: a rebuild (rungs L4 to L6). The app already says
   after a rebuild that every person needs a new file; that stays true.

#### 3. A note that cannot be real says why

1. With a pack too large for a note (not expected on a family relay; test
   packs are 4 to 7 KB): the switch says "The last note was empty: the
   relay's signed file is too big to fit in a note." (`filler_reason`
   `pack_too_big`). Opening the app again does not try again.
2. With a bundled helper that has no `sign-freshness` (an old helper next to
   a new app; only on a test build): publishing says the app must be
   updated (E_DEPLOY_TOO_OLD), and the switch says "The last note was
   empty. Phones learn nothing new from it." then "This version of Daal
   cannot do this yet. Update the app." (`filler_reason` `sign_failed`,
   `sign_code` `helper_too_old`). On the walk this means the APK has a
   stale `libdaal_deploy.so` (walk step 0).

#### 4. A switch that was on before this build gets a real note on app open

1. On a phone that had the GitHub switch on before installing this build:
   open the app and go to the Publisher page (that runs the app-open pass).
2. Expect: within a moment the switch says "The last note carries a real
   update. Phones that read it learn about this relay's latest file."
   Behind it: a new tag in the relay's repository, and `carried_document`
   true.
3. Leave the publisher app closed for 16 days, then open it (or set the
   phone's clock 16 days ahead on the spare phone only): the note is signed
   again on open, and the switch shows the real-note line again.

#### 5. People who need a new file after a removal

1. A relay with three people, all with files made after the switch was on.
2. Remove one person. Make no new files.
3. Expect at once, in amber beside the real-note line: "2 people need a
   new file before their phone can read this note." (`people_behind` 2).
   The count is taken again on the removal itself; no note write is
   needed.
4. Make a new file for one of them: the line changes at once to "1 person
   needs a new file before their phone can read this note."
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
3. Expect: "Looking for a new address…", then "No new address. Your file
   is up to date."
4. Not expected: "Found a new address. Daal is using it now." The file was
   just imported; nothing newer exists.
5. Tap it again: the same "No new address. Your file is up to date."

#### 2. A move reaches the person through the note, with no mirror

1. Publisher phone: move the relay to a new address on the same server
   (rotation, rung L3).
2. Sony, not connected: tap "Check for a new address".
3. Expect: "Found a new address. Daal is using it now." Then connect: it
   connects to the new address.
4. Nothing was downloaded from a mirror: there is none. The pack came
   inside the note.

#### 3. The backup route check shows GitHub answering

1. Sony, not connected: tap "Test the backup update routes".
2. Expect a "GitHub" row. Before the move of check 2, with a real note
   that names the pack the Sony holds: "Works" and "Your file is up to
   date." (the engine says `verified` for that row; rig check
   `ladder-name-control.check.verified_no_change`). After a move the Sony
   has not seen: "Works" and "A newer file came through a backup route.
   Daal is using it now."
3. Wrong result: "Answered, nothing new" on the GitHub row, with "Nothing
   new came through the backup routes." That means the note is filler or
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

Where: a relay page, section 'More protection', switch 'Updates through GitHub' turned on. The new line sits under 'Last updated ...'.

1. A relay with no mirror and the GitHub switch on, after the app has run once with this build (B4 signs a note document on open). Expect, in grey: "The last note carries a real update. Phones that read it learn about this relay's latest file."
2. Same relay after a person was removed while others kept their old files. Expect under it, in amber: "2 people need a new file before their phone can read this note." (the count is the real number; with one person: "1 person needs a new file before their phone can read this note."). Give those people new files: the amber line goes away at once (the count is taken again when a file is given), without waiting for the next note.
3. Empty-note lines, in amber. Each needs a state lane 1B makes; check the ones you can reach:
   - `no_signed_pack`: "The last note was empty: this relay has no signed file yet." (a relay whose build stopped before signing (hard to reach on a phone; the harness scenario covers it))
   - `signed_pack_changed`: "The last note was empty: the relay's file on this phone is no longer the one that was signed." (the signed file on the phone is not the one that was signed (not reachable by hand; harness only))
   - `pack_expired`: "The last note was empty: the relay's signed file has run out, and no phone would accept it." (a relay signed more than 180 days ago (not reachable now))
   - `pack_too_big`: "The last note was empty: the relay's signed file is too big to fit in a note." (a relay whose file is larger than about 47 KB with no download address. Harness scenario 'pub-relay-notes-filler' shows it)
   - `sign_failed`: "The last note was empty: Daal could not sign the update for it. Daal will try again." (signing failed for another reason; a short code word in grey monospace follows the sentence (for example "io"))
   - `document_expired`: "The last note was empty: its update had run out. Daal signs a new one the next time it is open." (the note update is older than 15 days and the app was not opened since. Open the app: after the next note write the line should turn into the real-note line)
   - `no_document`: "The last note was empty: Daal has not signed an update for this relay's file yet. It does so the next time it is open." (a relay whose GitHub switch was on before this build, at the first open of the new build, before the note pass has run)
   - `unknown`: "The last note was empty. Phones learn nothing new from it." (a row written by an older app build (before this build writes its first note))
   - Harness only (`docs/harness-scenarios.md`): scenario `pub-relay-notes-pack-missing` (`sign_code` `pack_missing`) shows "The relay's signed file is missing from this phone, so the note cannot carry an update. Restoring a backup of this phone puts it back; changing the relay's address signs a new one." and no "Daal will try again". Scenario `pub-relay-notes-filler-pack-too-big` shows, under the `pack_too_big` line, the next step "Fill in the download address under “Keep files working” and press Save. Daal then signs a note that points there."
4. A switch that was just turned on and has not written yet: no real/empty line at all, only the existing lines.
5. While the last write failed ('Could not update this time. Daal will try again.'), the real/empty line still describes the last note that did go out.
6. After a switch to the standby while the GitHub note is filler (for example a relay signed more than 30 days ago): "The last note carries the standby address, but not the relay's latest file." in grey, not "The last note was empty".
7. A bundled helper too old to sign (unit test only): "The last note was empty. Phones learn nothing new from it." then "This version of Daal cannot do this yet. Update the app."
8. A GitHub row whose last good write is from before last week (the note week, so 7 to 14 days old) shows only "Last updated ..." and no line about what the note carries. 14 days is only the limit for a row written by an older build, which has no week stored.
9. Persian: the real-note line reads «به‌روزرسانی واقعی در آخرین یادداشت هست. گوشی‌هایی که آن را بخوانند از تازه‌ترین فایل این رله باخبر می‌شوند.»

#### 2. DNS note switch

Where: same section, switch 'Updates through DNS'.

1. A relay with a standby address, DNS switch on, no switch to the standby yet. Expect, in grey (not amber): "Nothing to send yet. This note carries only the standby address, so it stays empty until you switch to the standby."
2. After 'Switch to standby' and the next DNS write: "The last note carries the standby address.". If people hold old files, the amber line of 1.2 shows here too.

#### 3. Publish result on the update addresses page

Where: relay page, update addresses (refresh) sub-page, 'Publish' button, then the result card and the banner.

1. A relay with a GitHub switch, two refresh addresses at two companies, and no download address (with too few companies the Publish button is not shown). Expect the title "The GitHub note was signed. No refresh address was updated." and under it "No download address is set, so nothing went to the refresh addresses. Fill it in under “Keep files working”, then publish again." The banner is red, not green, with the title sentence. It must not say '0 of 0 accepted it'.
2. Covered by unit tests only (not reachable by hand). A relay with no GitHub switch and whose file is too big for the Google channel: title 'Nothing was published', line "The relay's signed file is too big to travel inside the note, and there is no address to download it from. Fill in where it will be downloadable, so the note can point there instead."
3. Covered by unit tests only (not reachable by hand). Signing failed and no upload could run: title 'Nothing was published', line "Daal could not sign the note for this relay, so nothing was sent. Try again in a little while."
4. Refresh addresses updated but the GitHub note could not be signed: a row "Daal could not sign the GitHub note this time. The result for each refresh address is below." above the per-company rows.
5. A relay with NO refresh address and the GitHub switch on (L8; walk step 17). The row "Publish the note now" is shown. After "Publish now" with the note written: the result row "The GitHub note now carries the relay's latest file." and a green banner. With the write not confirmed: "The GitHub note was signed, but Daal cannot confirm it was written. The “Updates through GitHub” row under “More protection” says how the last write went. Daal tries again the next time it is open." and a banner that is not green.

#### 4. Accounts summary line (TOUCH-1)

Where: publisher home (the relay list), the 'Accounts' card. With Hetzner, Cloudflare, Google and GitHub connected the line reads "Connected: Hetzner Cloud · Cloudflare · Google · GitHub" (the exact lead-in is the existing 'pub.accounts.summary.on' sentence). Disconnect GitHub in Accounts: 'GitHub' leaves the line.

#### 5. Developer block of the Status page (LAD-3B, screen half)

Where: Status page with developer tools on, fold 'Bootstrap'. Expect only the read-only JSON. The two buttons that installed seeds and refreshed the pointers are gone.

#### 6. Settings help line

Where: Settings, Advanced (developer area), switch 'Experimental families'. The help line reads: "When this is off, Daal leaves experimental routes out when it picks a route by itself. You can still choose one by hand."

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
   check words changed", "Use these from now on.", four English and four
   Persian words, and "Got it". Tap it, leave, open again: the notice is
   gone. Lane 2C check C2 steps 1 to 3, lane 2B check W3.
7. Samsung, a relay with no backup: the notice "Not backed up", "Only
   this phone can manage your relays." and "Make a backup". On a relay
   made before this build, "Your check words changed" (step 6) shows
   first; "Not backed up" shows after "Got it". Lane 2C check C5 step 2
   and C14.
8. Samsung: relay page, Danger zone. Pass: no "Save a recovery key" row
   with developer tools off; there with them on. Lane 2C check C6.
9. Samsung: tap a person, then send. Pass: "Their phone may ask about
   these words." and the words. Send the file to the Sony and open it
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
    check words" with four and four words, and "This relay is not in a
    backup yet." beside "Make a backup". Its relay page never shows "Your
    check words changed". Lane 2C checks C2 step 4 and C5 step 1.
13. Samsung, a relay with a floating address: open Change the address.
    Pass: the line "The old address stops answering once given back,
    wherever you shared it." Then a move on a relay whose GitHub note
    works or that has a refresh address that people's files name (the
    files were made after it was added), and one on a relay with
    neither: the card lists no old address and the control panel shows
    one floating address. A relay whose only refresh address is in
    nobody's file keeps the old address, by design: the card shows "Old
    address … still answers and costs money." and "Give each person a
    new file first, then give this back." Lane 2G checks G3, G1 and G2.
14. Samsung, a relay on a floating address with a standby: switch to the
    standby. Pass: the card lists the previous address as an old address;
    "Give it back" when the line says it is safe, "Give it back anyway"
    asks "Give the old address back now?" first. Then backup and restore
    on the spare phone keeps the list. Lane 2G checks G5 and G6. Then
    the same card in Persian: Release check, row R46.
15. Not reachable on a phone, seen in the harness only
    (`docs/harness-scenarios.md`): `rcp-trust-no-words` (lane 2C
    C4), `settings-erase-failed` (C9), and the kept-address scenarios of
    lane 2G.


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
2. Pass: under "Send with an app", "Show QR code", "Copy as text" and
   "Save to phone" there is the line "Their phone may ask about these
   words." and four English and four Persian words.
3. Send the file to the family phone and open it there. The screen
   "Is this file from {name}?" shows "Check words in English" and
   "Check words in Persian". Pass: the same four words in the same order
   in each language as on the send sheet.
4. The file for everyone (relay ⋯ → the file for everyone → send): the
   same line and the same words.

C2. Words shown again to a publisher who set up before (WORDS-mismatch).
1. On the publisher phone that had a relay before this build, install
   this build over it and open that relay.
2. Pass: one notice at the top, "Your check words changed", the line
   "Use these from now on.", the four and four words, and the button
   "Got it". The words equal the send sheet's (C1).
3. Tap "Got it", leave the relay and open it again. Pass: the notice is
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
   a new setup): finish a setup. Pass: the setup-done screen shows "This
   relay is not in a backup yet." beside the button "Make a backup",
   which opens the backup page.
2. Open the relay. Pass: the notice at the top reads "Not backed up",
   "Only this phone can manage your relays." and the button "Make a
   backup". After a backup is saved to the phone, the notice is gone.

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
Daal in the phone's settings.", and the buttons "Retry" and "Close". The
sheet does not close by itself.

C10. No PIN screen (decision 22).
- Start the app on both phones. Pass: no "Vault locked" / "Enter your
  PIN" screen ever shows; the app opens to Home (or onboarding).

C11. Version line (decision 24).
- Settings, bottom line. Pass: "Daal 0.3.0 (xxxxxxx)" where xxxxxxx is
  the short commit id the build was made from (the same id as in the APK
  file name; on a test build the id ends in -test). The commit id comes from client-ui/vite.config.ts
  (`__APP_COMMIT__`, added at the wave 2 integration).

C12. Key-store card (2C-R2). Not reachable on purpose on a healthy
phone. If it shows, it reads "Can't reach this device's key store" and
"Daal cannot reach this relay's key. Restart Daal." with "Try again" and
no "Make a backup" button.

C13. A restore shows no word change (W-1). On the Sony, Settings, "I
have a backup from another phone", restore a backup made on the
Samsung. Open each relay. Pass: no "Your check words changed" notice.
(Also Release check row R32.)

C14. Notice order (2C-R3). On a phone that set up a relay before this
build and never made a backup: the relay page shows "Your check words
changed" first; after "Got it", "Not backed up" shows.

C15. Check words in a notice (2C-R5). On a phone (any width) the words
in the send sheet and in "Your check words changed" sit two across, none
cut off at the edge, in English and in Persian.

### Phone checks, lane 2G-app (kept old addresses)

These need one build with this wave on the publisher phone and a relay
with a floating address (one that has had its address changed once).
English words are given; a Persian phone shows the Persian text.

A kept old address cannot be made on purpose on a phone. Daal keeps the
old address only when a move cannot confirm that people's apps were
told: a GitHub note write that fails or may have failed, or a refresh
address that did not answer. That depends on GitHub or a hosting company
failing at the right second. So the card and the result sheet are
checked in the harness, and on the phone only the paths that can be
made are checked.

Harness scenarios (`docs/harness-scenarios.md`):
`pub-relay-kept-wait`, `pub-relay-kept-wait-confirm`,
`pub-relay-kept-safe`, `pub-address-done-held`,
`pub-address-undone-leaked-id`, `pub-address-not-recorded-told`.

G1. A move that went out gives the old address back (D4, as before).
1. A relay with "Updates through GitHub" on and working, or with a
   refresh address that works and that people's files name (the files
   were made after the address was added). Change the address (relay ⋯
   → Danger zone → Change the address), leave the ID empty.
2. Pass: the result's first line is the plain one ("… The old one no
   longer serves."), and the Relays page card lists no old address.
3. In the hosting company's control panel: one floating address for the
   relay, not two.
4. The other case, kept by design (review G-3): a relay with no GitHub
   note whose only working refresh address was added after the files
   were made. A move there keeps the old address. Pass: the card shows
   "Old address … still answers and costs money." and "Give each person
   a new file first, then give this back.", with "Give it back anyway".
   This is not a failure of G1.

G2. A relay with no way to tell anybody (D5, as before).
1. A relay with no GitHub switch and no refresh address, with a floating
   address. Change the address.
2. Pass: the result is as before this build, the card lists no old
   address, and the control panel shows one floating address.

G3. The confirm sheet line (changed text).
1. Open Change the address on a relay with a floating address.
2. Pass: the line about the old address is one short sentence: "The old
   address stops answering once given back, wherever you shared it."

G4. After an update from the previous build (older state stays readable).
1. Install this build over the previous one on the publisher phone.
2. Pass: the Relays page opens, every relay card looks as before, and no
   card lists an old address. A relay whose delete earlier left an
   address reserved still shows it, with "Try again".

G5. A standby switch lists the address it left (A11), when the switch
    can be made.
1. A relay on a floating address (its address changed once) with a
   standby address. On a relay still on the server's own address there
   is nothing to list. Switch to the standby (the relay's
   page, "More protection", open "Protection details", "Switch to
   standby", then "Switch now").
2. Pass: the code sheet shows as before, and its warnings no longer tell
   you to run a release command. The Relays page card lists the
   relay's previous address as an old address, with a line under it.
3. When the line says it is safe, press "Give it back". Pass: the line
   under the card says it was given back, the card no longer lists it,
   and the control panel shows the address gone.
4. If the line says to wait, press "Give it back anyway". Pass: a sheet
   asks "Give the old address back now?" first; "Cancel" changes
   nothing.

G6. Backup and restore keep the list (test 11).
1. With an old address listed on a card (G5), make a backup and restore
   it on the spare phone.
2. Pass: the same card on the spare phone lists the same address.

G7. Spare and failed addresses on the card (repair G-9, G-10).
1. A spare address on the card ("Address … is in nobody's file and
   costs money.") has no "Details" under it.
2. An old address whose give-back failed reads "Address … could not be
   given back and costs money." and still shows "Give it back anyway"
   with its sheet until the update is confirmed out.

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
   name and one for the address, and the line "They find it in Daal under
   Files → ⋯ → My Daal address." Expect that no file can be sent before
   the address is in.

##### 3. The file, the words, the first connect

1. Samsung: "Send their file", "Send with an app", into the chat. Expect
   "Only {name}'s phone can open it."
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
   Samsung, the relay's page, "More protection", open "Protection
   details": "Switch to standby", "Switch now", "Show the standby code".
   Sony: "Add my file", "I was sent a code" («کدی برایم فرستاده‌اند»),
   type the 26 characters. Expect "Code accepted. Your app uses the new
   address from now on."
2. Sony, not connected: on the Files page find "Check for a new address"
   («بررسی آدرس جدید»). Write down where it is (on the file's card or
   under ⋯). The page says "on the Files page".
3. Sony with mobile data and Wi-Fi off: "Connect". Expect "This phone has
   no internet right now." and "Check your Wi-Fi or mobile data, then try
   again."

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

1. Samsung, relay page, "More protection": the switch is not visible
   until "Protection details" is pressed. Write down where the fold is.
   The publisher page says "at the bottom of that section".
2. Both people hold a file made after the note switches went on. Samsung:
   "Protection details", "Show the standby code". Expect under the code:
   "This code works only together with each person's own file, so it is
   useless to anyone else. You can send it by SMS, a phone call or any
   messenger." Expect the link "The code doesn't work for someone?".
3. Samsung: person B's ⋯, "Remove access". Expect the card "Give the
   others new files" with the button "New files for everyone". Choose
   "Not now". Then "Show the standby code" again. Expect the other
   sentence: "Send this code to the people on this relay." It names no
   channel and carries no warning; this code is the address itself, so
   it goes by encrypted chat only. Expect on the row "Updates through
   GitHub": "1 person needs a new file before their phone can read this
   note." Write down both, word for word. If either differs,
   `docs/pilot/publisher.md` and `docs/family-relay-recipe.md` change.
4. Samsung: people list ⋯, "New files for everyone", "Make new files".
   Expect "Their current files stop working, so send each person their
   new one." before it starts. Sony: the old file no longer connects; the
   new file from the chat does. Samsung, after "Sent": "Everyone has
   their new file. The standby code now works only with these files."
   The "1 person needs a new file…" line is gone, and "Show the standby
   code" shows the first sentence again.
5. After a switch on a relay whose address had been changed before
   (NEEDS A REAL ACCOUNT; do it together with queue step 11): the relay's
   card on the Relays page. Write down the line about the old address and
   the line under it. Expect "Old address … still answers and costs
   money." and either "The new address went out. You can give this one
   back." with "Give it back", or another line with the red "Give it back
   anyway".
6. Sony, Files page: "Check for a new address" («بررسی آدرس جدید») is
   under ⋯, beside "My Daal address". The pages now say so. This closes
   row 2 of section 7.
