# Harness scenarios for screens a phone cannot reach on purpose

Some screen states need a fault at the right second (a lost GitHub
answer, a refresh address that does not answer, an engine that refuses
an erase). They are checked in the harness: the real screens in a
browser, with a fake shell behind them. Everything is fake
(`client-ui/src/harness/publisherFake.ts`): no relay, no GitHub, no
network. `docs/phone-checklist.md` points here for those states.

The scenarios live in `client-ui/src/harness/scenarios.ts`; that file is
the source. This page was copied on 2026-12-05 from two working notes
that git ignores (`build/finish/wave-1b/harness-how.md` and
`build/finish/wave-2/harness-how.md`). Screen text has changed since some
of those notes were written, so the words a scenario shows are the ones
in the string files, not any quoted here.

## Open one

    cd client-ui && npm run dev

Then open `http://127.0.0.1:1420/?harness=<id>` (add `&dev=1` for
developer tools). Each scenario drives itself: it opens the right tab and
taps through the steps. When the taps are done the page root carries
`data-harness-drive="done"`. The scenario adds its own URL parameters
(`notes=`, `behind=`, `move=`, `kept=` and so on); you do not type them.

For captures of every scenario: `node tools/screenshot-harness.mjs`. It
builds and serves the app; it is heavy, so run it through
`tools/heavy.sh`.

## Switch the language

The harness has no URL switch for the language. In the browser console:

    localStorage.setItem('daal.locale_pref', 'fa'); location.reload()

and back with `'en'` (or `localStorage.removeItem('daal.locale_pref')`
for the browser's own language). A key with no Persian shows its English.

## Wave 2 (2026-12-05)

### Lane 2C, phone hygiene and screens

| id | shows | item |
|---|---|---|
| `pub-send-words-long` | A person's send sheet with the check-words line, seven-letter words in both languages (the worst case for the layout) | UX-28 |
| `pub-words-changed` | The relay page of a relay set up before 0.3.0: "Your check words changed", the words, "OK" | WORDS-mismatch |
| `pub-relay-not-backed-up` | The relay page of a live relay with no backup: "Not backed up" and "Make a backup" | SD-3 |
| `pub-wizard-3-done-backup` | The setup-done screen: the check words (four and four) and "Not backed up" with "Make a backup" | SD-3, WORDS-mismatch |
| `pub-danger-no-plain-key` | Danger zone with developer tools off: no "Save a recovery key" row | PB-21 |
| `pub-danger-plain-key-dev` | Danger zone with developer tools on: the row is there | PB-21 |
| `rcp-trust-no-words` | "Is this file from …?" when the engine gave no check words: one red line and only "No" | H1 |
| `settings-erase-failed` | The erase sheet after the engine refused the erase, with "Try again" and "Close" | UX-26 |

Also: `vault-locked` is gone with the PIN screen (decision 22);
`rcp-opened-text` shows text that is not a Daal file. Every relay-page
scenario opens with the "Not backed up" notice unless it passes
`params: { backup: ... }`. The fake shell's words are four and four real
list words (the "key of sevens" vector). Fake-shell options: `words:
'long'`, `wordsChanged: true`, `importVerdict: 'trust_no_words'`;
scenario field `panicWipeFails: true`; drive step `{ hold: '<matcher>',
ms }` (`client-ui/src/harness/driver.ts`).

### Lane 2G-app, kept old addresses (`specs/address-moves-v1.md` part B)

| id | shows | item |
|---|---|---|
| `pub-relay-kept-wait` | Relay list: the card lists a kept old address with "Give it back anyway" and beside it "People's apps may not have the new address yet.", and a spare address an undone move could not give back with "Give it back"; no "Details" on the card since CALM-TEXT (2026-12-09) | S1, L1A-UNCONFIRMED |
| `pub-relay-kept-wait-confirm` | The same, after "Give it back anyway": the sheet "Give the old address back now?" | S1 |
| `pub-relay-kept-safe` | The card when the update is confirmed out: no line under the address (the safe line is gone since CALM-TEXT (2026-12-09)) and "Give it back"; pressing it gives the address back in the fake and the card reloads without it | S1 |
| `pub-relay-kept-pack` | Relay list: a kept old address that waits for the relay's file at the download address, with "Put the relay's file at your download address, then send the update." beside "Give it back anyway" | the pack check (2026-12-09) |
| `pub-address-done-held` | Change the address, result: the relay moved and the old address still answers, with a closed "Details" | S2, D4 |
| `pub-address-undone-leaked-id` | Change the address, failed and undone, the new address could not be given back: the last line names its ID (three-word tail) | S2, UNDO-LEAKED |
| `pub-address-not-recorded-told` | Change the address, failed but stands: the update went out, and the previous address with its ID (five-word tail) | S2, NOT-RECORDED-FACTS |

The older `pub-address-undone-leaked` and `pub-address-not-recorded`
stay: they show what an older app's tails read as.

## Wave 1 closing rounds (2026-12-05)

Taps for the relay rows: relay card, then scroll to the GitHub row under
"More protection".

### A relay with no refresh address and a real GitHub note

| id | case |
|---|---|
| `pub-relay-notes-real` | "Updates through GitHub" on, last note real, nobody behind |
| `pub-relay-notes-behind-2` | the same, two people need a new file |
| `pub-relay-notes-behind-1` | the same, one person |

### Each filler reason (the last note carried no document)

| id | `filler_reason` or sign code |
|---|---|
| `pub-relay-notes-filler-no-signed-pack` | no_signed_pack |
| `pub-relay-notes-filler-signed-pack-changed` | signed_pack_changed |
| `pub-relay-notes-filler-pack-expired` | pack_expired |
| `pub-relay-notes-filler-pack-too-big` | pack_too_big, with the step "Add a download address under “Keep files working”." |
| `pub-relay-notes-filler-sign-failed` | sign_failed, sign code `io` |
| `pub-relay-notes-filler-document-expired` | document_expired |
| `pub-relay-notes-filler-no-document` | no_document |
| `pub-relay-notes-pack-missing` | sign code `pack_missing`: no "try again" |
| `pub-relay-notes-helper-too-old` | sign code `helper_too_old`: "Update Daal to do this." |
| `pub-relay-notes-filler` | pack_too_big (older scenario) |
| `pub-relay-notes-retry` | the last write failed with `network`: the retry line alone |
| `pub-relay-notes-refused` | `missing_permission`: the amber line and "Use a new key" |

### The address change, confirm sheet

Taps: relay card, "Danger zone", "Change the address",
"Change".

| id | case |
|---|---|
| `pub-address-note` | no refresh address, real note, some people covered |
| `pub-address-note-all` | no refresh address, real note, everyone covered |
| `pub-address-self-heal` | two refresh addresses in the signed pack |
| `pub-address-no-heal` | nothing can tell people; a first move off the server's own address |

### The address change, result

Same taps, then "Change address".

| id | case |
|---|---|
| `pub-address-done-note` | note written, one person behind |
| `pub-address-done-not-written` | `note_not_written` / `missing_permission` |
| `pub-address-done-unconfirmed` | `note_write_unconfirmed` / `network` |
| `pub-address-done-not-signed` | `note_not_signed` / `pack_missing` |
| `pub-address-done-mirrors-short` | two refresh addresses, `mirrors_short` / `e_secret_missing` |
| `pub-address-done-raw` | a warning with no code: the wizard's text, left to right |
| `pub-address-undone-mirrors` | `E_ADDRESS_MOVE_UNDONE: mirrors_short e_secret_missing` |
| `pub-address-undone-locked` | `E_ADDRESS_MOVE_UNDONE: E_CUSTODY_LOCKED -` |
| `pub-address-not-recorded` | `E_ROTATION_NOT_RECORDED` with three words (an older app's tail) |

### Publishing the note only

Taps: relay card, ⋯, "Keep files working", "Send".

| id | case |
|---|---|
| `pub-keep-note-publish` | no refresh address, GitHub switch on, note written |
| `pub-keep-note-publish-failed` | the same, the GitHub write failed |
| `pub-keep-note-only-addresses` | two refresh addresses, no download address |

### What a send saw at the download address (the pack check, 2026-12-09)

Same taps. Two refresh addresses and a download address.

| id | case |
|---|---|
| `pub-keep-pack-seen-yes` | "Sent", then "The relay's file is at your download address." and no step line under it |
| `pub-keep-pack-seen-not-found` | "Sent", then "Your download address has no file yet." in amber and the step "Put the relay's file at your download address first." |

### The standby code sheet reads `note_outcome`

The relay has no refresh address, its GitHub switch is on and the
standby is ready. Taps: relay card, "More protection", on the row
"Standby address" "Switch to standby", confirm (the
"Protection details" fold is gone since CALM-TEXT (2026-12-09)).

| id | case |
|---|---|
| `pub-standby-switch-not-written` | the switch was not told: amber line |
| `pub-standby-switch-unconfirmed` | not confirmed: amber line |
| `pub-standby-switch-written` | no amber line |

## Not in the harness

- The disguise-change sheets: the fake shell has no `wizard_rotate_tls`.
  Covered by `client-ui/src/publisher/rotateTlsVerdict.test.ts` only.
- The Google-only panel: no scenario has the Google channel.
- See also backlog row HARNESS-GAPS in `docs/backlog-finish.md`.
