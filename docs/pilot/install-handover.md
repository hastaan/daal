# How the app reaches the person, and how a corrected build follows

**Status: draft for the owner (item FP-1). Written 2026-12-05, wave 2.**
This page is for the owner and the lead. The page the person reads is
`recipient-fa.md` (Persian) and `recipient-en.md` (English).

Decision 2 of the finishing plan is the base: the first install comes
only as an attachment in an end-to-end encrypted chat from the owner's
own known account. The build code goes in the same chat and is never read
over a plain phone call. A stock Android phone cannot show a file's hash
before installing, so the channel itself is the check.

## Open questions for the owner

1. **Which messenger.** It must be end-to-end encrypted, the person must
   already know your account in it, it must carry a file of about 34 MB
   (arm64), and the person must be able to reach it today, before Daal is
   on their phone. Name one. The papers say ‹messenger› until you do.
2. **What the build code is.** Nothing in the code defines it. Proposal:
   the version line the app shows at the bottom of Settings (the version
   and the short commit id, as the APK script expects:
   `tools/release/build-apk.sh`, step 2). You type the same line into the
   chat. The person compares the two after installing. This tells both of
   you which build is on the phone. It does not prove the app is real: a
   fake could show any line. The chat is the proof. The script also prints
   each file's SHA-256 (step 8). Keep that for your own record. A person
   with only a phone cannot check it.
3. **Play Protect's offer to send the app to Google.** On some phones the
   warning offers a scan that uploads the file. The draft page tells the
   person to decline. Reason: the upload tells Google which phone holds
   the file, and a wrong verdict could flag the app for everyone. If you
   prefer the scan, change step 3 of the page.
4. **Which phones the family has.** The script makes two files: arm64 for
   most phones and arm32 for older ones. The app needs Android 7.0 or
   newer (`client-shell/tauri/src-tauri/tauri.conf.json`, `minSdkVersion`
   24). Ask for the phone model first and send only the right file. A
   Huawei phone without Google services has never been tried (item FP-3).
5. **A second hand-over way.** Decision 19 puts offline sharing (one phone
   to the next) after the first session. Until then there is one way only.
   If the messenger is blocked on the day, there is no fallback. Accept?

## What the owner does

### Before sending

1. Build with `tools/release/build-apk.sh` and the real key from outside
   the project folder. The script refuses the debug key and a wrong key,
   checks that Android backup is off and that no "share text" target is
   left, and prints each file's size and SHA-256.
2. Install that exact file on your own spare phone first. Open it, look at
   the version line in Settings, make an address, add a file, connect.
   (Queue step 7 does this on a stock phone, with the Play Protect prompt.)
3. Send the person the page (`recipient-fa.md`) and the consent text
   (`consent-family-test.md`) first, in the same chat. Wait for their yes.

### Sending

4. Send the APK as an attachment in the chat, from your own account, to
   the person's own account. Not through a third person, not in a group,
   not as a link.
5. In the same chat, write the build code.
6. Tell them by text in that chat that it is sent. Do not name the app on
   a plain phone call or by SMS.

### After they install

7. They send their Daal address (it starts with `daal1`). The app makes it
   when "My Daal address" is first opened
   (`client-ui/src/recipient/MyAddress.tsx`). **No file can be made before
   this**: adding a person asks for their name and their address
   (`pub.person.add.where`: "In Daal they choose “My Daal address”.").
8. Check that the address arrived in the same chat and from their account.
   Nothing in the app can check an address. If it is swapped on the way,
   the file is made for the wrong phone.
9. On the relay's page: "Add a person", their name, paste the address.
   Then "Send their file". The file opens only on that phone
   (`specs/sbpx-envelope-v1.md`; the screen no longer says so since CALM-TEXT (2026-12-09)).
10. Write the check words of the relay in the same chat, or read them in a
    voice call inside the messenger. The person compares them when the
    app asks "Is this file from {name}?".
11. Ask them to keep Daal awake. The family's phones are older Samsung
    A-series, and One UI puts unused apps to sleep, which stops Daal
    without a word. On Home, Daal asks once: "Let Daal run in the
    background", then "Allow" (Android's own dialog). On a Samsung, also:
    Settings → Battery → Background usage limits → "Never sleeping apps"
    → add Daal. If Daal is in "Sleeping apps" or "Deep sleeping apps",
    take it out. The recipient page has the same step.

## A second, corrected build

A corrected build is signed with the same key, so it installs over the
first one. The person's address, file and settings stay.

1. Build it with the same script and the same key store. The script stops
   if the key is another one.
2. Before sending, do the release check: install it over the previous
   build on a phone that holds real state, and see the relay page open
   and the file still connect (item SD-2, `docs/release-runbook.md`).
3. Send it the same way as the first: attachment, same chat, new build
   code.
4. Tell the person: open the file and choose install or update. **Do not
   uninstall first.** Uninstalling destroys the address. A reinstalled app
   makes a new address, and they need a new file
   (`recipient.address.footer`: "Reinstalling makes a new address. Send
   the new one again.").
5. If Android says the app cannot be installed or that it conflicts with
   the installed one, the file is not signed with our key. The person
   stops and tells you. They do not uninstall to "make it work".

There is no automatic update. A phone keeps the build it has until the
person installs another.

## What not to do

- No APK on any public page (queue step 3 removes what is there).
- No link to a file host. No forwarding through a friend.
- No Bluetooth, Nearby Share or memory card for now (decision 19).
- No build signed with any other key, even for a quick test on a family
  phone.

## Where each claim was checked

| Claim | Read from |
|---|---|
| The address is made when the sheet opens, and can be sent with another app | `client-ui/src/recipient/MyAddress.tsx` |
| A file needs the person's address first | `pub.person.add.where` and `add.err.identity_missing` in `client-shared/i18n/d2-extra.en.json` |
| The file opens only on that phone | `specs/sbpx-envelope-v1.md` (the line `pub.send.only` was removed in CALM-TEXT, 2026-12-09) |
| Reinstalling makes a new address | `recipient.address.footer` in `client-ui/src/i18n/en.json` |
| The script refuses the debug key and a wrong key, and checks backup and the share target | `tools/release/build-apk.sh`, header steps 1 and 7 (in progress in this wave; not run by this lane) |
| Two files, arm64 and arm32 | `tools/release/build-apk.sh`, header step 5 |
| Android 7.0 or newer | `client-shell/tauri/src-tauri/tauri.conf.json` |
| The app shows its version in Settings | `client-ui/src/d2pages/SettingsPage.tsx` (`settings.version`) |
| Android refuses an update signed with another key | Android's own rule; item KEY-1 |
| Nothing in the app warns about Play Protect | searched the strings and the Kotlin for "Play Protect", "unknown app": no match |
| Home asks once to leave Daal out of battery optimisation | `home.always_on.battery`, `home.battery.allow`; `client-ui/src/lib/alwaysOnNudge.ts`; `openBatterySettings` in the platform plugin (F17-D, owner 2026-12-11) |
| "Never sleeping apps" is a Samsung setting the app cannot change | One UI's own setting; names not yet checked on a family phone (`docs/phone-checklist.md`, "The battery setting") |
