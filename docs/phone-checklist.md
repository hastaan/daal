# Phone checklist

Checks a person runs on a phone for what each wave built. The words in
quotes are the exact words on screen. Newest wave last.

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
7. NEEDS THE REAL GITHUB NOTES ACCOUNT. Sony, not connected: on the file's
   card tap "Check for a new address". Expect "Looking for a new address…"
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
18. Harness only, no phone (build/finish/wave-1b/harness-how.md; these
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
2. Open the file's card and tap "Check for a new address".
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
   - Harness only (build/finish/wave-1b/harness-how.md): scenario `pub-relay-notes-pack-missing` (`sign_code` `pack_missing`) shows "The relay's signed file is missing from this phone, so the note cannot carry an update. Restoring a backup of this phone puts it back; changing the relay's address signs a new one." and no "Daal will try again". Scenario `pub-relay-notes-filler-pack-too-big` shows, under the `pack_too_big` line, the next step "Fill in the download address under “Keep files working” and press Save. Daal then signs a note that points there."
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
