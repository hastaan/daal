# Phone checklist

Checks a person runs on a phone for what each wave built. The words in
quotes are the exact words on screen. Newest wave last.

## Wave 1 (2026-12-05)

Merged from build/finish/wave-1/phone-checks-1B.md, phone-checks-1C.md and
phone-checks-1D.md. Run 1D's screens in English first, then in Persian.

### Phone checks, lane 1B (publisher app core, wave 1)

What lane 1B built is under the screens: the app now signs a note document
for a relay's GitHub switch, even with no update mirror. The words a person
sees come from lane 1D (`filler_reason`, `people_behind`, the two new
`blocked_reason` sentences); lane 1B does not own those strings, so the
checks below name the state and the member the screen reads, and quote only
words that exist today. Lane 1D's file gives the exact new sentences; the
review step joins the two.

Needs: a build with waves 1A, 1B, 1C and 1D; the main Samsung as publisher;
the spare Sony as the person's phone; a relay with no update mirror (no R2,
no GitHub Pages, no Google channel) and the GitHub account connected.

#### 1. Turning the GitHub switch on writes a real note at once

1. Publisher phone: open the relay, Add-ons, turn on «Updates through GitHub».
2. Expect: the switch turns on and shows "Last updated" (the old line, kept).
3. Expect (lane 1D's line): the switch says it carries a real note, not
   filler. Behind it: `carried_document` is true and `filler_reason` is ''.
4. No mirror was set up, and nothing asked for one.

#### 2. A relay that was moved reaches the person's phone through the note

1. Make a file for the person, import it on the Sony, connect once.
2. Publisher phone: move the relay to a new address on the same server
   (rotation, address move, rung L3), or switch to the standby.
3. Expect on the publisher: the rotation finishes with no line saying people
   "will not learn about this rotation over the network".
4. Sony: cut its ordinary refresh path (or wait for the ladder), open the
   app. Expect: it applies the new pack and connects to the new address,
   with no new file handed over.
5. Not expected to work: a rebuild (rungs L4 to L6). The app already says
   after a rebuild that every person needs a new file; that stays true.

#### 3. A note that cannot be real says why

1. With a pack too large for a note (not expected on a family relay; test
   packs are 4 to 7 KB): the switch says the pack is too big
   (`filler_reason` `pack_too_big`). Opening the app again does not try again.
2. With a bundled helper that has no `sign-freshness` (an old helper next to
   a new app; only on a test build): publishing says the app must be
   updated (E_DEPLOY_TOO_OLD), and the switch says signing failed
   (`filler_reason` `sign_failed`, `sign_code` `helper_too_old`).

#### 4. A switch that was on before this build gets a real note on app open

1. On a phone that had the GitHub switch on before installing this build:
   open the app and go to the Publisher page (that runs the app-open pass).
2. Expect: within a moment the switch says real note. Behind it: a new tag
   in the relay's repository, and `carried_document` true.
3. Leave the publisher app closed for 16 days, then open it (or set the
   phone's clock 16 days ahead on the spare phone only): the note is signed
   again on open, and the switch says real note again.

#### 5. People who need a new file after a removal

1. A relay with three people, all with files made after the switch was on.
2. Remove one person. Make no new files.
3. Publisher phone: open the app (or rotate), so a note is written.
4. Expect (lane 1D's line beside "real note"): 2 people need a new file
   before their phone can read it (`people_behind` 2).
5. Make a new file for one of them: the next write says 1.

#### 6. Google channel as the only mirror

1. A relay with only the Google update channel turned on (no R2, no Pages)
   and no pack address set in the advanced Freshness panel.
2. Sign the pack again (any change that re-signs, or a rotation).
3. Expect: the freshness panel lists the Google channel in "mirrors in
   pack", and the publish shows 1 of 1 places accepted it. Nothing asks for
   a pack address.

#### 7. File life

1. Make a file for a person today. On the Sony, import it.
2. Expect: the pack inside lives 180 days from the day the relay's pack was
   signed (not from the day the file was made). Not visible on screen in
   wave 1; checked in the app's tests and by lane 1C on the phone side.

### Phone checks, lane 1C (engine, wave 1)

What lane 1C built is under the screens: the engine reads a note document
that names no address, checks a document's life by where it came from,
reads the first document after an import as "no change", and no longer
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
2. Expect a "GitHub" row. Before the move of check 2: "Answered, nothing
   new" and "Your file is up to date." (or "Nothing new came through the
   backup routes."). After a move the Sony has not seen: "Works" and "A
   newer file came through a backup route. Daal is using it now."

#### 4. No question about bootstrap-primary.daal.example

1. With the DNS log running, open Daal on the Sony with no file imported,
   and leave it open, not connected, for 30 minutes. Lock and unlock it
   once.
2. Open Status, then the developer section, and open the "bootstrap"
   fold. It shows read-only JSON; there is no refresh button.
3. Expect: the DNS log has no question for any name ending in
   `daal.example`, and no name ending in `.example` at all.
4. Repeat with a file imported, before and after a tap on "Check for a
   new address". Still no `.example` name in the log.
5. The APK must be built with a freshly rebuilt engine
   (tools/build-engine-android.sh). An engine built before wave 1 still
   makes the pointer lookups; tools/check-android-so-manifest.sh refuses it.

#### 5. An old file still connects after its end date

1. On the Sony, keep a file whose pack was made with a 30-day life
   (`--expiry-days 30`). Set the phone's date 31 days ahead (Settings,
   Date and time, automatic off). Leave the date set for steps 2 and 3.
2. Expect: the routes still show and still connect. No route says it
   has expired.
3. Set the date 45 days ahead, then 181 days ahead: the same.
4. Put the date back to automatic.
   Background: `build/finish/wave-1/stored-route-answer.md`.

### Phone checks, wave 1, lane 1D (publisher screens)

Run in English first, then the same screens in Persian (Persian strings arrive from the Persian agent; until then the new lines fall back to English). Publisher app on the main Samsung or the spare Sony.

#### 1. GitHub note switch: real note or empty (LAD-6 / NOTE-2)

Where: a relay page, section 'More protection', switch 'Updates through GitHub' turned on. The new line sits under 'Last updated ...'.

1. A relay with no mirror and the GitHub switch on, after the app has run once with this build (B4 signs a note document on open). Expect, in grey: "The last note carries a real update. Phones that read it learn about this relay's latest file."
2. Same relay after a person was removed while others kept their old files. Expect under it, in amber: "2 people need a new file before their phone can read this note." (the count is the real number; with one person: "1 person needs a new file before their phone can read this note."). Give those people new files: after the next note the amber line goes away.
3. Empty-note lines, in amber. Each needs a state lane 1B makes; check the ones you can reach:
   - `no_signed_pack`: "The last note was empty: this relay has no signed file yet." (a relay whose build stopped before signing (hard to reach on a phone; the harness scenario covers it))
   - `signed_pack_changed`: "The last note was empty: the relay's file on this phone is no longer the one that was signed." (the signed file on the phone is not the one that was signed (not reachable by hand; harness only))
   - `pack_expired`: "The last note was empty: the relay's signed file has run out, and no phone would accept it." (a relay signed more than 180 days ago (not reachable now))
   - `pack_too_big`: "The last note was empty: the relay's signed file is too big to fit in a note." (a relay whose file is larger than about 47 KB with no download address. Harness scenario 'pub-relay-notes-filler' shows it)
   - `sign_failed`: "The last note was empty: Daal could not sign the update for it. Daal will try again." (signing failed for another reason; a short code word in grey monospace follows the sentence (for example "io"))
   - `document_expired`: "The last note was empty: its update had run out. Daal signs a new one the next time it is open." (the note update is older than 15 days and the app was not opened since. Open the app: after the next note write the line should turn into the real-note line)
   - `no_document`: "The last note was empty: Daal has not signed an update for this relay's file yet. It does so the next time it is open." (a relay whose GitHub switch was on before this build, at the first open of the new build, before the note pass has run)
   - `unknown`: "The last note was empty. Phones learn nothing new from it." (a row written by an older app build (before this build writes its first note))
4. A switch that was just turned on and has not written yet: no real/empty line at all, only the existing lines.
5. While the last write failed ('Could not update this time. Daal will try again.'), the real/empty line still describes the last note that did go out.
6. After a switch to the standby while the GitHub note is filler (for example a relay signed more than 30 days ago): "The last note carries the standby address, but not the relay's latest file." in grey, not "The last note was empty".
7. A bundled helper too old to sign (unit test only): "The last note was empty. Phones learn nothing new from it." then "This version of Daal cannot do this yet. Update the app."
8. A GitHub row whose last good write is over 14 days old shows only "Last updated ..." and no line about what the note carries.
9. Persian: the real-note line reads «به‌روزرسانی واقعی در آخرین یادداشت هست. گوشی‌هایی که آن را بخوانند از تازه‌ترین فایل این رله باخبر می‌شوند.»

#### 2. DNS note switch

Where: same section, switch 'Updates through DNS'.

1. A relay with a standby address, DNS switch on, no switch to the standby yet. Expect, in grey (not amber): "Nothing to send yet. This note carries only the standby address, so it stays empty until you switch to the standby."
2. After 'Switch to standby' and the next DNS write: "The last note carries the standby address.". If people hold old files, the amber line of 1.2 shows here too.

#### 3. Publish result on the update addresses page

Where: relay page, update addresses (refresh) sub-page, 'Publish' button, then the result card and the banner.

1. A relay with a GitHub switch, two refresh addresses at two companies, and no download address (with too few companies the Publish button is not shown). Expect the title "The GitHub note was signed. No refresh address was updated." and NO line under it. The banner is red, not green, with the same sentence. It must not say '0 of 0 accepted it'.
2. Covered by unit tests only (not reachable by hand). A relay with no GitHub switch and whose file is too big for the Google channel: title 'Nothing was published', line "The relay's signed file is too big to travel inside the note, and there is no address to download it from. Fill in where it will be downloadable, so the note can point there instead."
3. Covered by unit tests only (not reachable by hand). Signing failed and no upload could run: title 'Nothing was published', line "Daal could not sign the note for this relay, so nothing was sent. Try again in a little while."
4. Refresh addresses updated but the GitHub note could not be signed: a row "Daal could not sign the GitHub note this time. The result for each refresh address is below." above the per-company rows.

#### 4. Accounts summary line (TOUCH-1)

Where: publisher home (the relay list), the 'Accounts' card. With Hetzner, Cloudflare, Google and GitHub connected the line reads "Connected: Hetzner Cloud · Cloudflare · Google · GitHub" (the exact lead-in is the existing 'pub.accounts.summary.on' sentence). Disconnect GitHub in Accounts: 'GitHub' leaves the line.

#### 5. Developer block of the Status page (LAD-3B, screen half)

Where: Status page with developer tools on, fold 'Bootstrap'. Expect only the read-only JSON. The buttons 'Install seeds' and 'Refresh' are gone.

#### 6. Settings help line

Where: Settings, Advanced (developer area), switch 'Experimental families'. The help line reads: "When this is off, Daal leaves experimental routes out when it picks a route by itself. You can still choose one by hand."
