# The family test: plan and result sheet

**Status: draft for the owner (item PILOT-1). Written 2026-12-05, wave
2.** This replaces the three older pilot templates in this folder
(`frp-7-pilot-template.md`, `frp-9-pilot-template.md`,
`v2-pilot-template.md`), which describe other pilots and stay as history.

The test is small on purpose: one publisher abroad, one person inside
Iran, an Android phone, observe only. Nobody's internet depends on it.

## Open questions for the owner

The scope is yours to set. The draft fills in the smallest answer.

1. **Who.** One person, an adult who has read the page and the consent
   text and said yes. Which mobile operator and which home internet do
   they have? One run per kind of network answers most questions.
2. **How long.** Draft: the early reading is one sitting of about half an
   hour. The first full session is seven days.
3. **What comes back.** Draft: (a) connected or not, and the sentence on
   the screen; (b) the sealed network-test report; (c) nothing else. No
   screenshots with names, no phone model beyond the maker, no location.
4. **The early reading (decision 7).** You said yes: after queue step 9,
   one short observe-only run of the network test and at most one
   connect, on a throwaway relay that is deleted afterwards. That relay
   will still be relay-v1.6.0, which logs the phone's address and the
   sites opened (`../threat-model/threat-model-v1.md`, 3.4). Draft rule
   for that session: connect once, open one harmless page, disconnect.
   The server is deleted the same day. Agree?
5. **Stop rules.** The draft has four. Add or remove.
6. **Where the filled sheet lives.** Not in git. `.gitignore` already
   keeps `docs/pilot/private/`, `docs/pilot/signed/` and
   `docs/pilot/*.filled.md` out. Keep it on your own disk, encrypted.

## Before any session

All of these must be true. Each is a step in the owner and lead queue of
the finishing plan.

- [ ] The owner has read the threat model, the Persian page and the
      consent text, and answered their open questions (queue step 8).
- [ ] The APK was made by `tools/release/build-apk.sh` with the real key,
      and installed over real state on the owner's phone (queue step 7).
- [ ] Android backup is off on that build, seen with adb (queue step 7).
- [ ] The network test was rehearsed abroad on both test phones, one
      sealed report was opened in the publisher app, and the outside
      baseline is written down (queue step 9).
- [ ] The relay the person's file points at was built from the current
      release pins. **No file points at the old test relay** (built
      2026-11-19, before relay-v1.6.0; item OLD-RELAY). For the full
      session: relay-v1.7.0 or later, set up by
      `../family-relay-recipe.md`.
- [ ] The network test has **its own test relay**, separate from the
      relay the person connects with. The app refuses otherwise:
      "This test needs a test file from {name}."
- [ ] The person has the page and the consent text, and has said yes in
      the chat.
- [ ] The accounts behind the relay are the ones made for this, none
      personal (decision 13).

## The sessions

### Session 0: the early reading (after queue step 9)

Purpose: learn whether the hosting company's addresses and the carriers
pass at all, before everything else is built on them.

1. Hand-over as in `install-handover.md`. The person sends their address.
2. The publisher makes a file from the **test relay** ("Test relay…"
   was chosen first, so the file offers the test).
3. The person runs "Network test" (Settings → Advanced) once on mobile
   data and, if they agree, once on home internet. Every VPN is off for
   those minutes, and no other VPN app is set to "Always-on VPN" (Android's
   VPN settings, the gear next to it): with one on, Daal cannot connect.
   They press "Send report" and send the file in the chat.
4. At most one connect: "Connect", wait for "Connected" or for the
   sentence that says why not, open one page, "Disconnect".
5. The publisher opens the report ("Open a network test report") and
   fills the sheet below.
6. The throwaway relay is deleted the same day.

### Session 1: the first full session (queue step 19)

Purpose: see Daal carry ordinary use for a week, and compare the two
hello forms on one route.

1. A fresh file from a family relay set up by the recipe.
2. The person uses Daal as they like. They do the battery step once.
3. One check-in a day in the chat: connected or not, and the sentence on
   the screen if not.
4. Once during the week, at a time you both pick: the publisher switches
   to the standby and sends the code. The person enters it under "I was
   sent a code" and says whether it connected.
5. Once: the person presses "Update test" while not
   connected and says what each row showed ("Works",
   "Nothing new", "No answer").
6. The network test, once per kind of network, as in session 0.

Observe only: nothing is changed on the person's phone to "fix" a
failure during the week, except what the app itself asks for.

## Stop rules

Stop the session, and tell the person to stop, when any of these happens:

1. The person says they want to stop. No reason needed.
2. The person's phone is taken, inspected or lost. The publisher removes
   their access at once ("Remove access").
3. Anything suggests the install file or a Daal file reached them from
   another source.
4. The publisher's phone is lost or taken.

## What is never written down

Not in the sheet, not in the chat beyond what the hand-over needs: real
names, phone numbers, the city, the relay's address, account names, the
person's Daal address, anything the person visited.

## Result sheet

Copy this part to `docs/pilot/private/‹date›.filled.md`. It is not
committed.

| Question | Answer |
|---|---|
| Session | 0 / 1 |
| Date (day only) | |
| App version line from Settings | |
| Relay release (v1.6.0 / v1.7.0 / …) | |
| Phone maker and Android version | |
| Network kind for this row | mobile / home / other |
| Play Protect warned at install | yes / no / not seen |
| Install over the first build worked (if a second build was sent) | yes / no / not tried |
| Address arrived, file made, file added | yes / no, and where it stopped |
| Check words compared | yes / no |
| First connect | "Connected" / the sentence shown |
| Which way Daal used ("Using …") | |
| Network test: finished or stopped early | |
| Network test report received and opened | yes / no |
| Update test: GitHub row | Works / Nothing new / No answer / not run |
| Update test: DNS row | same |
| Standby code entered: result | "Code accepted…" then connected / other |
| Days connected out of days tried (session 1) | |
| Battery step done; did the phone still close Daal | |
| Every sentence the app showed on a failure | |
| Anything the person did not understand on the page | |

## The older templates

| File | What it described | Why it does not fit |
|---|---|---|
| `frp-7-pilot-template.md` | Five publishers for seven days on a desktop wizard | The app is phone-first; the test is one person |
| `frp-9-pilot-template.md` | A Cloudflare-fronted pilot | Another setup and other measures |
| `v2-pilot-template.md` | Two publishers, 14 days, three hosting companies | It lists a company the app no longer offers and forbids rotations from the phone |
| `consent-template.md` | Consent of a publisher for those pilots | Replaced by `consent-family-test.md` |

## Where each claim was checked

| Claim | Read from |
|---|---|
| The network test needs its own test relay | `netTest.refused.test_relay_shared`, `pub.testRelay.cost` |
| Where the test is and what it asks first | `client-ui/src/d2pages/SettingsPage.tsx`; `netTest.consent.*` |
| "Open a network test report" on the publisher side | `specs/field-probe-v2.md`, status section |
| The rows of the backup-routes check | `files.check.word.*` |
| The old test relay predates relay-v1.6.0 | item OLD-RELAY: `docs/backlog-finish.md`, "Owner and lead queue", steps 5 and 16 (the tree cannot show which relays exist) |
| Filled sheets stay out of git | `.gitignore:83-88` |
| The older templates' contents | the files themselves; item PILOT-1 |
