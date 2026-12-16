# The page a person reads before installing Daal (English)

**Status: draft for the owner (items FP-1 and FP-7). Written 2026-12-05,
wave 2.** The Persian page is `recipient-fa.md`. It was written in
Persian, not translated from this one, but it says the same things in the
same order. The person gets everything below the line "The page starts
here". The part above it is for the owner.

Words in ‹…› are for the owner to fill in. Words in "quotes" are the
exact words on the app's screen (`client-ui/src/i18n/en.json` and
`client-ui/src/i18n/d2/d2-extra.en.json`).

## Open questions for the owner

1. **‹messenger›, ‹name› and ‹relay name›.** Which messenger, what the
   person calls you, and the name you typed in "Name this relay" (the app
   shows that one in "Is this file from …?"). See `install-handover.md`,
   question 1, and the threat model, open question 4.
2. **"It has not been tried inside Iran."** True today. Change the
   sentence after the first session.
3. **The relay log sentence** ("For now it also keeps these in its own
   log"). True for today's relay release. If the family relays are built
   only from relay-v1.7.0 and the wave 3 gate shows a quiet journal, this
   sentence comes out. See `../threat-model/threat-model-v1.md`, open
   question 1.
4. **The build code step** (step 5 of "Install"). It assumes Settings
   shows the version and the short commit id. See `install-handover.md`,
   question 2.
5. **Play Protect and the battery steps.** The exact words on the phone
   were not checked on a real phone. Samsung and Xiaomi name these
   settings differently between versions. The lead checks them in queue
   step 7 (`docs/phone-checklist.md`, "Phone checks, lane 2F").
6. **Declining Play Protect's scan.** See `install-handover.md`, question
   3.
7. **"Do not name Daal on a plain phone call, by SMS or in a domestic
   messenger."** This is advice the draft adds. Keep it?
8. **The Cloudflare sentence.** The page names Cloudflare ("On one of
   the ways Daal uses, a company called Cloudflare sees the same as the
   server."), because the recipe sets the Cloudflare way in up for every
   family relay (`../family-relay-recipe.md`, step 3). Delete the
   sentence only if that step leaves the recipe. See the threat model,
   open question 2.
9. **The domain sentence.** The page says that the operator's name
   server can see a question for a name under your own domain whenever
   Daal looks for a new address. That is true for a relay with "Updates
   through DNS" on, which the recipe turns on. Is "‹name›'s own domain"
   the right way to say it to your family?
10. **How the standby code travels.** The page no longer says the code
   may come by SMS or that it is useless to others. That is true for
   only one of its two forms (`publisher.md`, "If you think the relay is
   blocked", step 2). The page now only says what to do with a code, and
   not to pass it on.

---

**The page starts here.**

# Daal: read this before you install

‹name› sent you this. Please read it to the end, then decide. Saying no
is fine.

## What Daal is

Daal is an Android app. It connects your phone to a small server outside
Iran. ‹name› rented that server, and it is for the family only. While
Daal is connected, the internet of every app on your phone goes through
that server.

Daal has not been tried inside Iran yet. This is a test. It may not
connect, or it may work for some days and then stop.

## What others can see

Daal encrypts your internet. It does not make you invisible. Please know
this:

- **Your internet company and the filtering system** see that your phone
  is connected to a server abroad, at what times, and how much data
  passes. They do not see what is inside, or which sites you open. Daal
  tries to make the connection look like opening an ordinary website. We
  cannot promise that it is never recognised.
- **Anyone who holds your phone.** Daal has no lock of its own. Whoever
  opens your phone's screen lock sees the app with its own name and icon,
  and can open it. While Daal is connected, the top of the screen shows a
  key (VPN) and a notification named "Daal". The install file and your
  messages with ‹name› also stay on the phone until you delete them.
- **The server.** It sees your phone's internet address and the names of
  the sites you open. For now it also keeps these in its own log. It does
  not see inside secure (https) sites. The server is in ‹name›'s hands.
  The company that rents it out can also get into it if it wants to. On
  one of the ways Daal uses, a company called Cloudflare sees the same as
  the server.
- **When Daal looks for a new address.** It does this by itself whenever
  it cannot connect. It asks GitHub and a few other public places
  directly, and your internet company sees that your phone visited them.
  Your operator's name server (DNS) can also see that your phone asked
  for a name under ‹name›'s own domain.
- Daal itself sends no report to anyone. Something leaves your phone
  only when you choose to send it.

Keep your phone's screen lock on.

## Install

1. The install file reaches you one way only: ‹name› sends it in
   ‹messenger›, from the account you always talk to. In the same chat
   there is a "build code". Do not install a file that came from anywhere
   else (a channel, a group, a website, a number you do not know), even
   if it is called Daal.
2. Open the file from inside that chat. Android asks whether this app
   (the messenger) may install apps. Allow it and go back.
3. Play Protect may warn that it does not know this app. The reason is
   that Daal is not in Google Play. Choose "More details", then "Install
   anyway". If it offers to send the app to Google for a check, choose
   not to send it. The words differ from phone to phone.
4. Open Daal. Choose your language, then "I want to connect".
5. At the bottom of Daal's Settings there is a version line. Compare it
   with the build code in the chat, so that we both know which version
   you have. If they differ, stop and tell ‹name›.

## Send your address

Each phone needs its own file, and that file can be made only after your
Daal address reaches ‹name›.

1. On Daal's first screen choose "No file yet? Send my address". (Later
   you find it under Files → ⋯ → "My Daal address".)
2. The address starts with daal1. With "Send address", send it to ‹name›
   in the same chat.

The address is not a password. Nobody can connect in your place with it.

## Add the file and connect

1. ‹name› sends you a file. It opens only on your phone.
2. Open the file from the chat and choose Daal. Or, in Daal: "Add my
   file", then "Choose a file". If it came as a long block of text, copy
   all of it and choose "Paste text".
3. The first time, Daal asks "Is this file from ‹relay name›?" and shows
   a few words. ‹relay name› is the name ‹name› gave the server, and
   ‹name› wrote the same words in the chat. If the words are the same,
   choose "Yes, I know them". If not, choose "No" and tell ‹name›.
4. If another VPN app (Psiphon, for example) is on, turn it off. If it is
   set to "Always-on VPN", switch that off too, or Android will not let
   Daal connect. On Samsung: phone Settings → Connections → More
   connection settings → VPN → the gear next to that app.
5. Choose "Connect". The first time, Android asks for permission to set
   up a VPN. Accept. When Daal says "Connected", you are done.

## The battery setting (important)

Some phones close apps that work in the background, and Daal's connection
then drops without a word. Daal asks once, on its first screen: "Let Daal
run in the background". Tap "Allow", then allow it in the box Android
shows. Then, once:

- **Samsung:** phone Settings → Apps → Daal → Battery → "Unrestricted".
  Then phone Settings → Battery → Background usage limits → "Never
  sleeping apps" → add Daal. If Daal is under "Sleeping apps" or "Deep
  sleeping apps", take it out.
- **Xiaomi, Redmi, POCO:** phone Settings → Apps → Manage apps → Daal →
  "Battery saver" → "No restrictions". On the same page turn "Autostart"
  on.

The names differ a little between models.

## If it does not connect, or stops

- First see whether the phone's internet works with Daal disconnected.
- Daal tries several ways by itself. Wait until it says what happened.
  The sentence on the screen says what to do, for example
  "Try another network, or ask for a new file."
- On the "Files" page: ⋯, then "Check for a new address". If ‹name› has
  moved the server, Daal finds the new address by itself.
- If ‹name› sends you a code of 26 letters and numbers: in Daal choose
  "Add my file", then "I was sent a code", and type it. Do not pass the
  code on to anyone. ‹name› sends it to each person.
- If nothing helps, tell ‹name›, and say which sentence Daal showed.
- If the internet to the outside world is cut completely, Daal does not
  work either.

## A new version of the app

If ‹name› sends a corrected version, it comes in the same chat and
installs over the one you have. Your file and your address stay. Do not
remove Daal first: if you remove it and install again, your address
changes and you need a new file. If Android says the file cannot be
installed, stop and tell ‹name›. That file may not be from ‹name›.

## What to tell ‹name›

- Whether it connected, and the sentence Daal showed (the words, or a
  picture of the screen).
- If ‹name› asks for it: the "Network test" under Settings → Advanced.
  Before it starts, the app itself says what the test does and what
  others can see.
- Do not name Daal on a plain phone call, by SMS or in a domestic
  messenger.

## If you want to stop

Remove the app from your phone. Everything Daal kept goes with it. Then
delete the install file from Downloads and the messages in the chat
yourself, and tell ‹name›, so that your access is closed on the server
too. (If you want to keep the app but empty it: Settings → "Erase Daal
from this phone".)

**The page ends here.**

---

## Where each claim was checked

| Claim on the page | Read from |
|---|---|
| All apps' traffic goes through the server while connected | `client-shell/tauri/plugins/daal-platform/android/src/main/java/org/daal/desktop/vpn/DaalVpnService.kt:406-414` |
| Not tried inside Iran | items FP-5 and NT-IRAN: `docs/backlog-finish.md`, "Owner and lead queue", step 19 (the first session inside Iran is still ahead) |
| What the internet company sees | `docs/prober-audit.md`; `../threat-model/threat-model-v1.md` 3.1 |
| No lock of its own | `core/abi/abi.go:341-357`; item VAULT-shell; decision 22 |
| Notification named "Daal" | `.../android/src/main/res/values/strings.xml:13` |
| The server sees addresses and site names, and logs them today | `publisher/deploy/relayconf/relayconf.go:233`; sing-box 1.13.12 `common/listener/listener_tcp.go:108`, `protocol/vless/inbound.go:181` |
| The hosting company can get into the server | it owns the machine; threat model 3.3 |
| Cloudflare sees the same as the server on one route | `specs/relaypack-v1.md`, "Stated limit" of the CDN endpoint; `cmd/daal-relay-mgmt/singbox_cdn.go`; threat model 3.5; `docs/family-relay-recipe.md` step 3 |
| Daal asks GitHub and other public places directly for a new address | `specs/update-ladder-v2.md` §4.2 |
| It does so by itself when it cannot connect, and the operator's name server sees a name under the publisher's domain | `core/refresh/carrier_dns.go:1-12` (the network's own resolver, the real note name under the zone) and `:26-28`; `bundle/go/bundle/update_note.go`, `DNSNoteNames`; threat model 3.1 |
| Daal sends no report by itself | `docs/security/project-security-principles.md`; `netTest.send` (the report leaves only with this button; `netTest.consent.leaves` was removed in CALM-TEXT, 2026-12-09) |
| First screens: language, then "I want to connect" | `client-ui/src/onboarding/Onboarding.tsx` |
| "No file yet? Send my address", "My Daal address", "Send address" | `auto.no_file_link`, `recipient.address.title`, `recipient.address.send` |
| The file opens only on that phone | `specs/sbpx-envelope-v1.md`; `network.badge.sealed` |
| "Add my file", "Choose a file", "Paste text", "I was sent a code" | `auto.add_file`, `add.choose.file`, `add.choose.paste`, `add.choose.code` |
| "Is this file from {name}?", "Yes, I know them", "No" | `trust.title`, `trust.trust`, `trust.cancel` |
| Another app's "Always-on VPN" keeps Daal from connecting | field finding 2026-12-15 (Psiphon set always on; Android's permission screen closed unseen); `docs/phone-checklist.md`, Field test, "Found in the field 2026-12-15"; Daal then says so: `vpn.consent.other_vpn` |
| Daal asks once to run in the background, and cannot change "Never sleeping apps" itself | `home.always_on.battery`, `home.battery.allow`; `client-ui/src/lib/alwaysOnNudge.ts` (asked once, not again after an answer) |
| Daal tries several ways and then says what to do | `auto.verdict.*` strings |
| "Check for a new address" is in the ⋯ of the "Files" page | `files.refresh.action`; `client-ui/src/d2pages/NetworkPage.tsx`, `moreItems`; `docs/phone-checklist.md` step 7 |
| The code is 26 letters and numbers | `add.code.malformed`; `specs/optional-addons-v1.md` §3 |
| Why the page does not call the code harmless | one of its two forms is the address itself: `client-shell/tauri/daal-wizard/src/addon_standby.rs`, `code_to_send`; `specs/update-ladder-v2.md` ("`standby_key` is `salt ‖ ipv4`") |
| A new version installs over the old one; removing the app changes the address | `recipient.address.footer`; Android's signing rule (item KEY-1) |
| The network test is under Settings → Advanced and explains itself first | `client-ui/src/d2pages/SettingsPage.tsx`; `netTest.consent.*` |
| "Erase Daal from this phone" | `settings.erase.row`; `panic_wipe` in `client-shell/tauri/src-tauri/src/lib.rs` |
| Removing the app removes what it kept | Android removes an app's private folder on uninstall; backup is off in the wave 2 build (`tools/patch-android-manifest.sh`), not yet seen on a phone |
