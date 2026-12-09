# Address moves: what a rotation answers, and old addresses Daal keeps

Status: as built, 2026-12-05 (finish plan wave 1 closing round and wave
2, lane 2G). Where this file and the code disagree, the code is right.

This spec keeps, in a tracked place, two working notes that git ignores:

- Part A is the wave 1 closing round's shapes file
  (`build/finish/wave-1b/shapes.md`): what `wizard_rotate_execute`
  answers, the warning codes, and the two error codes of a failed
  rotation. Its section numbers (§1 to §6) are kept, because code
  comments cite them.
- Part B is lane 2G's design note (`build/finish/wave-2/design-2G.md`):
  when an address move keeps the old address, and how the person gives
  it back. Its labels (D1 to D12, G1 to G5, A1 to A11, S1 to S3) are
  kept for the same reason.

A code comment that says `design-2G A3` means part B, A3. One that says
`build/finish/wave-1b/shapes.md §1a` means part A, §1a.

The ladder side (what a phone reads) is `specs/update-ladder-v2.md`; the
helper's verbs and flags are its §6.6.

---------------------------------------------------------------------------

# Part A. What a rotation answers (wave 1 closing round)

Every member below has a serde default, so an older answer reads as the
empty value. Older shapes (note rows, `filler_reason`, `last_error`
words) are in the code of `client-shell/tauri/daal-wizard/src/addon_notes.rs`.

## §1. `RotateExecuteOutput` (answer of `wizard_rotate_execute`)

Rust: `daal_wizard::commands::RotateExecuteOutput`. Members: `level`,
`signed_sbp_id`, `bind_result`, `signed_at_unix`, `warnings`,
`prior_address_still_serves`, and:

| member | type | meaning |
|---|---|---|
| `warning_codes` | string[] | same length as `warnings`; the stable code of `warnings[i]`, '' where there is none |
| `warning_reasons` | string[] | same length as `warnings`; the reason word of `warnings[i]`, '' where there is none |
| `note_outcome` | string | what this rotation did to the relay's GitHub note (§1b) |
| `note_reason` | string | the word behind a `note_outcome` other than `written`, else '' |
| `prior_address_kept` | string or null | wave 2: the old address, when Daal kept it (part B, A3) |
| `prior_address_kept_why` | string | wave 2: `note_unconfirmed`, `note_not_written`, `note_not_signed` or `mirrors_unconfirmed`; '' when not kept |

The three lists always have the same length. A screen shows a warning by
its code when it knows the code (English and Persian), and by
`warnings[i]` when the code is '' or unknown. It never parses the text.

### §1a. Warning codes and their reason words

| code | reason word | when | next step for the publisher |
|---|---|---|---|
| `note_not_signed` | a `sign_code` (§4), or `helper_too_old`, `sign_failed`, `signed_pack_changed`, `no_signed_pack`; since wave 2 also a lower-case wizard code such as `e_custody_locked` (part B, A8) | the GitHub note switch is on and no note document for the new pack could be signed; the note keeps the old pack (or filler) | per reason: `helper_too_old` update the app; `pack_too_big` set a download address under Keep files working; `pack_missing` see §4; a locked key store: unlock it; others: Daal tries again at the next app open, 10 minutes or more later |
| `note_not_written` | the GitHub write's `last_error` word, a `filler_reason` value, or `not_on` | the document was signed and the note surely does not carry it: GitHub refused (`invalid_token`, `missing_permission`, `repo_*`, `other_account`, `rate_limited`, `tag_taken`, `seq_behind`, `bad_input`, `exit_2`), the helper could not run (`helper`, `helper_too_old`), the app had no key (`e_github_no_account`), the tag request was never sent (wave 2: `tag_tried` false), or the note went out as filler | fix what the word says; Daal writes the note again at the next app open, 10 minutes or more after this try |
| `note_write_unconfirmed` | `network`, `github`, `exit_<n>` (n not 2), `helper`, or a word a later helper adds | the write failed in a way that does not prove the tag was not written | open the app again later; Daal writes the note again 10 minutes or more after this try |
| `mirrors_short` | '' or a lower-case custody code (`e_secret_missing`, `e_custody_locked`, `e_custody_backend`, `e_legacy_pin_required`) when every failed mirror failed for that one cause | the pack names refresh addresses and fewer than the floor took the document. On an L3 see §1c. On every other rung it is a warning: a rebuild cannot be undone | `e_secret_missing`: enter the mirror's key again and publish; `e_custody_locked`: unlock the key store; '': look at the mirror rows |
| `mirrors_blocked` | the publish's `blocked_reason` (`no_signed_pack`, `signed_pack_changed`, `pack_too_big`, `sign_failed`, `no_pack_url`, `too_few_providers`), or the publish failure word (part B, A8) | the pack names refresh addresses and nothing could be signed or sent for them. Same keep or undo rule as `mirrors_short` | as for `note_not_signed` with the same word |
| `mirrors_skipped` | `no_pack_url` or `too_few_providers` | the upload did not run; or the files people hold name refresh addresses and the new pack names none (a refresh address was removed and fewer than two companies are left) | `no_pack_url`: fill in the download address; `too_few_providers`: add a refresh address of another company |
| `prior_address_not_released` | the floating-IP id | the previous address could not be released (or, wave 2, it was kept and could not be listed) | release it in the provider's console |
| `prior_address_release_not_staged` | the floating-IP id | the release could not even be started | same |
| `fip_other_provider` | the floating-IP id | rebuild on another provider (L5): the reserved address stays on the old account | release it in that provider's console |
| `fip_not_attached` | the floating-IP id | rebuild in the same region: the reserved address is not on the new relay | re-attach it with an address swap, or release it |
| `fip_other_location` | the floating-IP id | rebuild in another region: the reserved address cannot follow | release it, or reserve a new one there |
| `standby_other_provider`, `standby_not_attached`, `standby_other_location` | the standby floating-IP id | the same three cases for the standby address | remove the standby and rent a new one (or release it at the old provider) |
| `mgmt_key_not_recorded` | '' | the new server's management key could not be recorded | none in the app |
| '' | '' | text from the helper's own release answer | show the text |

A floating-IP id in a reason is a provider's id, never an address.

### §1b. `note_outcome` and `note_reason`

Set from the GitHub write of this rotation itself, never from a row read
later.

| `note_outcome` | `note_reason` | meaning |
|---|---|---|
| '' | '' | no GitHub note switch on, or the rotation published nothing |
| `written` | '' | the note was written and carries the document of the new pack |
| `unconfirmed` | `network`, `github`, `exit_<n>`, `helper`, ... | the write carried the document and failed in a way that may still have published it |
| `not_written` | a `last_error` word, a `filler_reason` value, or `not_on` | the note surely does not carry the new pack |
| `not_signed` | a `sign_code`, `helper_too_old`, `sign_failed`, `signed_pack_changed`, `no_signed_pack`, or a lower-case wizard code | no note document for the new pack was signed |

An outcome other than `written` always comes with exactly one note
warning (`note_not_signed`, `note_not_written` or
`note_write_unconfirmed`).

### §1c. When an L3 stands and when it is undone

An L3 that fails after its new address landed is undone (the new
address is given back; the record, the signed pack, the pack file and
the note document are put back) only while nothing naming the new pack
can have left the device. Something may have left when:

- the note outcome is `written` or `unconfirmed`, or
- a refresh address took the upload, or may hold it (wave 2, part B
  D3: sent and not answered, a row from an older helper with no such
  member, or a helper killed before it printed its result).

When the move stands, the old address is given back only when the update
is confirmed out; otherwise it is kept (part B, D4).

Only an L3 is ever undone. A rebuild rung (L1, L2, L4, L5, L6) and an L7
or L8 cannot be undone (the old server is deleted, the CDN has changed):
a shortfall there is a warning, the record names the new server and the
history row is written.

### §1d. Error codes of a failed rotation

Both are coded errors: the text starts with the code, then `: `, then
the tail. The screen maps the code to a sentence in both languages; the
English sentence of the tail is for "Details".

`E_ADDRESS_MOVE_UNDONE: <cause> <reason> <leaked fip id|->: The address was not changed. <detail>`

The L3 was undone. `<cause>`: `mirrors_short`, `mirrors_blocked`,
`mirrors_skipped` (the next step is the warning's of that code and
reason, §1a), `over_budget` (the move took longer than its 15 second
budget; try again), an inner `E_` code taken before the undo wrapped the
error (for example `E_CUSTODY_LOCKED`), or `error`. `<reason>`: the
reason word, or `-`. The third word (wave 2, UNDO-LEAKED): the id of the
new address when it could not be given back, else `-`; never an address.
An older build sends two words. Errors before the new address landed
(`E_RELAY_TOO_OLD`, `E_HELPER_IP_STALE`, ...) are not wrapped.

`E_ROTATION_NOT_RECORDED: <level> <fip id|-> <address|-> <note> <mirrors>: <sentence> Cause: <inner>`

The rotation failed after its update was published (or, for an L3,
could neither finish nor be put back), so it was not undone, and no
history row was written. For an L3, `<fip id>` and `<address>` name the
previous floating IP, still attached and billing; `-` for the id on an
L3 off the server's own address, and `-` for both on every other rung.
The two last words (wave 2, NOT-RECORDED-FACTS), sent on every rung:

- `<note>`: `written`, `unconfirmed`, `not_written`, `not_signed`; `-`
  when no GitHub switch is on; `not_tried` when the update step did not
  run (part B, A5).
- `<mirrors>`: `mirrors_ok`, `mirrors_short`, `mirrors_none`; `-` when
  neither the new pack nor the files people hold name a refresh
  address; `not_tried` as above.

An older build sends three words; the screen reads three or five.

## §2. `PackResigned` (inside the add-on answers that sign again)

Rust: `daal_wizard::relay_identity::PackResigned`.

| member | type | meaning |
|---|---|---|
| `refresh_note_problem_code` | string | '' when `refresh_note_problem` is ''. Else `no_pack_url`, `too_few_providers`, `sign_failed`, `pack_too_big`, `signed_pack_changed`, `no_signed_pack`, `mirrors_short`, a lower-case wizard code (`e_deploy_too_old`, `e_custody_locked`, ...), else `error` |
| `note_outcome`, `note_reason` | string | as §1b, for this publish |

`StandbyPromoteResult` (`wizard_addon_standby_promote`) carries the same
two members. Since wave 2 they fold in the second GitHub write of the
switch (part B, A9), and the result also carries
`prior_pack_had_refresh_addresses`.

`refresh_note_published` still means "enough mirrors, or a relay with no
mirror whose note document was signed". It does not mean the note was
written: read `note_outcome` for that (backlog PUB-4 (rest)).

## §3. The address-change screen: which members answer each question

No wizard call of its own. The screen holds `Addons.list(operatorId)`,
`FreshnessStatus` and, after the move, `RotateExecuteOutput`. Let `g` be
the add-on row with `kind === 'gittag'` and `d = g.detail`.

Before the move:

1. Full notes on: `g.state === 'ready'`.
2. The last note carries a real update for the current pack:
   `d.last_error === ''`, `d.carried_document === true`,
   `d.sign_code === ''`, and phones still find it:
   `Math.floor(nowUnix / 604800) - d.epoch <= 1`. Any part false or
   missing: the screen cannot tell and keeps the no-self-heal sentence.
3. Refresh addresses: `FreshnessStatus.mirrors_in_pack.length > 0`.
4. People behind (cannot open the next note): `d.people_behind`.
5. People who had a file before the switch went on and have not had a
   new one since: `d.people_before`. Only
   `d.people_before === 0 && d.people_behind === 0` makes "everyone you
   added one by one" true.

After the move: was the note for the new pack written?
`RotateExecuteOutput.note_outcome` (§1b). Do not read the add-on row for
this, and do not take the absence of a warning as proof.

## §4. `sign_code`

Where: `NotesDetail.sign_code` of the gittag row.

| value | from | remedy the person can do |
|---|---|---|
| '' | the last signing went through | none needed |
| `pack_too_big` | helper: the pack does not fit a full note and the document names no address | set a download address under Keep files working; saving it clears this code and the next app-open pass signs a document that names it |
| `io`, `bad_input`, `seq_behind`, `exit_<n>`, `helper` | helper | none; Daal tries again at the next app open, 10 minutes or more after the try |
| `pack_mismatch` | helper: the pack file is not the one the row says was signed | none; a new signing repairs it |
| `helper_too_old` | the bundled helper has no `sign-freshness` | update the app |
| `sign_failed` | an address move could not sign the note document for a reason of the app's own | none; same retry. A locked key store: unlock it |
| `pack_missing` | the app: no file at `<staging>/<relay id>.sbp` for the pack the row says is signed | below |

`pack_missing`: Daal does not repair it by itself. What repairs it is any
action that signs the relay's pack again into the app's own place (an
address move, turning the standby or the Cloudflare way in on or off),
or restoring a backup that holds the file. A true sentence: "The relay's
signed file is missing from this phone, so the note cannot carry an
update. Restoring a backup of this phone puts it back; changing the
relay's address signs a new one." A one-tap "sign this relay again" is
backlog row PACK-MISSING-RESIGN.

## §5. Mirror rows: `last_publish_detail`

A mirror row whose upload failed because its credential could not be
staged holds the bare code (`E_SECRET_MISSING`, `E_CUSTODY_LOCKED`,
`E_CUSTODY_BACKEND`, `E_LEGACY_PIN_REQUIRED`). Any other detail is the
helper's redacted text. `E_SECRET_MISSING` means: enter this mirror's
key again.

## §6. Progress steps of a rotation

`publish_freshness_note_failed` and `publish_freshness_short` carry the
reason word of their warning; they repeat what the result carries, so a
screen reads the result. `publish_freshness_skipped` is not shown as a
warning.

---------------------------------------------------------------------------

# Part B. Old addresses Daal keeps (wave 2, lane 2G)

## The rule

An address move (rotation level L3) used to give the old address back at
its end. People inside Iran learn the new address only from the relay's
GitHub note or from a refresh address. If Daal gives the old address back
while that update is not out, everyone on the old address is cut off, and
they cannot be reached to be told. So: **Daal gives the old address back
by itself only when the update is confirmed out. In every other case the
old address keeps answering, is listed on the relay's card, and only the
person gives it back.** A skipped release costs the price of one address;
a wrong release cuts people off.

Facts this rests on (checked 2026-12-05):

- The relay keeps answering on every address it bound until it gets a
  signed `/unbind-address` (`cmd/daal-relay-mgmt/address.go`; the boot
  unit binds them again). The worldbox world `l3` shows the old file
  still connects after a move.
- A relay binds at most four addresses (`maxBoundAddresses`, and
  `MAX_BOUND_ADDRESSES` in the wizard). The server's own address is not
  one of them; the current floating address, the standby and kept
  addresses all count.
- Phones find the note by the tag only (`core/refresh/carrier_gittag.go`),
  so "was the tag request sent" is the exact fact for GitHub.
- `release-address` refuses any attached address; the verb that can give
  back an attached address is `floating-ip release`.

## Decisions

D1. **Tag write fact.** The `note-gittag publish` lines carry
`"tag_tried"`. False is a proven fact: the request that makes the tag was
never sent. Absent (an older helper) is read by the old rule, which
counts `network`, `github` and an exit with no code as "may have been
written".

D2. **Read the tag back.** When the tag request gets no answer or a 5xx,
the helper reads the tag once. If it is there on our commit, the publish
succeeded. A missing tag is not proof (the lost request may still land),
so only the positive answer is used. No read-back after a 4xx.

D3. **Upload facts.** Each row of `publish-freshness` carries `"sent"`
and `"answered"`. A row that is not `ok` may hold the document only when
it was sent and not answered. Absent members (an older helper) read as
"may hold". A helper killed by a signal, or one that exits 0 with no
readable result, reads as "every mirror may hold".

D4. **The keep rule.** After an L3 off a floating address, the old
address is given back only when the update is confirmed out: the note
outcome is `written`, or at least one refresh address took the document.
When the relay has a way to tell people (a GitHub switch on, or refresh
addresses in the new pack or in the files people hold) and nothing is
confirmed, the old address is kept. This is the wide rule: it also keeps
the address when the note was surely not written or not signed.

D5. **A relay with no way to tell anybody** (no GitHub switch, no refresh
address anywhere) gives the old address back as before. The sheet says
every file stops working. Keeping it is backlog row KEPT-NO-CARRIER.

D6. **Where it is recorded.** In `operators.unreleased_addresses_json`,
the column the card already reads. It stays one JSON array: a string
element is a left address (as before), an object element is a kept
address. No migration. The column is in every backup and goes with the
row on a wipe. An older app reading a mixed array gets an empty list: it
shows nothing and releases nothing.

D7. **Who gives it back.** Only the person, from the relay's card. The
app-open pass never releases anything: a confirmed write says GitHub
holds the note, not that a phone has read it.

D8. **Give back before it is safe.** Allowed, behind a confirm sheet that
says who is cut off, so a person whose GitHub key is gone for good can
stop paying without deleting the relay.

D9. **The verb.** The give-back of a kept address is `floating-ip
release` with the stored id and address: the relay drops it first
(signed), then the hosting company takes it back.

D10. **A second L3 while an old address is kept** is allowed. It never
touches the kept address. It is refused before the hosting company is
touched when the relay could not hold one more address, and when the id
typed is a kept one.

D11. **The undo gives the new address back only after the record and the
signed state are back.** If either cannot be put back, nothing is given
back, the move stands, the old address is listed as kept, and the error
says so.

D12. **fakeworld has no floating-address endpoints yet.** The decisions
that can cut people off are in the wizard and covered by its mock
runner; the helper's refusals by Go fakes; "the relay answers on both
addresses" by the worldbox world `l3`. Backlog row FAKEWORLD-L3.

## The helper (Go, `publisher/deploy`)

G1. `note-gittag publish`: every publish line carries `tag_tried`, on
success too, except a `bad_input` failure; `check` never carries it.
After a tag request with no answer or a 5xx, one read-back; a tag that
is there turns the line into a plain success
(`"ok":true,"changed":true,"tag_tried":true`). Example failure lines:

    {"ok":false,"verb":"publish","code":"network","tag_tried":true}
    {"ok":false,"verb":"publish","code":"seq_behind","highest_seq":7,"tag_tried":false}

G2. `publish-freshness`: each row carries `sent` and `answered`, always
written. A request that failed before it was sent is `false,false`; a
refusal that was answered is `true,true`; an error nobody classified is
`true,false` (the safe default). The disabled ipfs backend reads
`sent:true, answered:false`. Exit statuses unchanged.

    {"provider":"r2","url":"https://…","ok":false,"error":"r2: PUT: …","sent":true,"answered":false}

G3. `floating-ip release` refuses with exit 2, empty stdout and a first
stderr line `E_ADDRESS_IN_USE:` when given another id together with the
relay's current address, or the relay's standby by id or by address. The
refusal comes before any provider or relay call; `--skip-unbind` does
not lift it; the text names no address.

G4. `standby add` and `standby remove` take `--keep-fip-id ID`
(repeatable). Such an address is never released or adopted as a stray
standby. `standby promote` and `standby price` do not take the flag
(exit 2, as an older helper does on add and remove).
`tools/check-deploy-so-manifest.sh` requires the strings `tag_tried` and
`keep-fip-id` in every staged Android helper.

G5. The comment above `MaxSupersedes` (`publisher/deploy/freshness/document.go`) no longer
names the removed bootstrap-pointer layer.

## The wizard (Rust, `client-shell/tauri/daal-wizard`)

A1. **Reading the new facts.** `NoteFail::gittag_may_have_written`
(`addon_notes.rs`): `tag_tried` false makes it false; true or absent
keeps the old answer. `PublishedMirror::may_hold` (`cli_bridge.rs`): ok,
or not proven unsent and not proven refused. A `publish-freshness`
helper killed by a signal (negative exit) or one that exits 0 with an
unreadable result: every mirror may hold. One that exits 1 or more with
no result, or that did not start: nothing may hold.

A2. **The kept list.** `operator_db.rs` `KeptAddress`:

    {"kept":"not_told","ip":"203.0.113.5","fip_id":"12345678","at":1765000000}

Read as a list of JSON values: a string is a left address, an object
with string `kept`, `ip` and `fip_id` is a kept address, anything else is
skipped. `unreleased_addresses()` returns the strings only,
`set_unreleased_addresses()` keeps the objects, `kept_addresses()` and
`set_kept_addresses()` work on the objects and keep the strings. One
entry per `fip_id`.

| `kept` | set by | meaning | safe to give back |
|---|---|---|---|
| `not_told` | A3 | old address after a move whose update is not confirmed out | when confirmed |
| `not_recorded` | A6 | old address after a move that stands but has no history row | when confirmed |
| `undo_failed` | A5 | old address after a move that could neither finish nor be put back | never by confirmation (`kept_is_safe`): the signed pack row may still be the pack from before the move, so a note sent earlier for it would count as confirmed while every file still names this address (review G-1, fixed 2026-12-08). It becomes `not_told` when a later move records its history row, and is then safe when confirmed |
| `standby_switch` | A11 | the address the relay left when it switched to its standby | when confirmed |
| `leaked_new` | A7 | the NEW address of a move that was put back, which could not be given back | always |
| `release_failed` | A4 | a give-back was started and failed | always |

Confirmed out (`update_confirmed_out`, commands.rs), either is enough:

- GitHub: the relay's gittag row is ready, `last_error` is empty,
  `carried_document` is true, and `carried_pack_sha` equals (ignoring
  case) the row's `signed_sbp_sha256`. A row written by an older build
  has no `carried_pack_sha` and reads as not confirmed until the next
  write.
- Refresh addresses: at least one endpoint row whose address the files
  people hold name has `last_publish_ok` with `last_publish_at_unix` at
  or after `signed_sbp_at_unix`. Those addresses are stored on the kept
  entry (`files_mirrors`, the pack's refresh addresses when the address
  was kept); an entry of an older build uses the current pack's. A
  refresh address in nobody's file confirms nothing, because no phone
  polls it (review G-3, fixed 2026-12-08).

Confirmed means the update is out where phones look, not that every
phone read it; that is why the give-back stays the person's.

Known limits of this rule, each a cut-off case (review of 2026-12-08):
backlog rows KEPT-ONE-CARRIER and KEPT-PACK-NOT-UP in
`docs/backlog-finish.md`.

The card's view, `OperatorSummary.kept_addresses`, lists
`KeptAddressSummary { ip, fip_id, kept, at_unix, safe_to_release,
wait_on }`; `wait_on` is `github` when the gittag row is ready, else
`refresh` when the pack names refresh addresses, else `none`.

A3. **The rotation.** Before the hosting company is touched, an L3 is
refused with `E_ADDRESS_IS_KEPT` when the id typed is a kept one, and
with `E_RELAY_ADDRESSES_FULL` when kept entries plus the standby plus the
current floating address already make four. After the publish:

    confirmed_out = note_outcome == "written" || mirrors_ok >= 1
    has_carrier   = note switch on || new pack has mirrors || prior pack had mirrors
    keep_old      = L3 && prior floating id not empty && prior id != new id
                    && has_carrier && !confirmed_out

When `keep_old`: the release leg is skipped, the entry `not_told` is
added, and `prior_address_kept` and `prior_address_kept_why` are set
(§1). If the entry cannot be saved, the warning
`prior_address_not_released` carries the id. A rebuild rung (L1, L2, L4,
L5, L6) turns every kept entry into a left address once the old server
is deleted (`move_kept_to_left`); the card's "Try again" then gives them
back with `release-address`. `standby add` and `remove` pass
`--keep-fip-id` for every kept entry; a helper that does not know the
flag gives `E_DEPLOY_TOO_OLD`, and the verb is never run without it.

A4. **Give back from the card.** `release_kept_address(operator, address,
anyway)`, Tauri command `wizard_release_kept_address`. In order: find
the entry by address; if the relay uses that id or address now (its
current or standby address), drop the entry and answer `in_use` with no
helper call; compute "safe" again (never from the screen) and refuse with
`E_ADDRESS_STILL_NEEDED` when not safe and `anyway` is false; run
`floating-ip release` with the stored id and address.

| helper | answer `code` | kept list |
|---|---|---|
| exit 0, no warning | `released` | entry removed |
| exit 0 with a "left reserved" warning (the person reserved it) | `detached_only` | entry removed |
| exit 2 and `E_ADDRESS_IN_USE` | `in_use` | entry removed |
| exit 3 (the relay cannot drop addresses) | error `E_RELAY_TOO_OLD` | unchanged |
| the verb is unknown | error `E_DEPLOY_TOO_OLD` | unchanged |
| any other failure | `release_failed` with the redacted text | entry becomes `release_failed` |

A record the helper writes back is stored only when it names the same
current address: this call never moves the relay. The address is never
logged.

A5. **The undo that cannot put things back.** The undo puts the record
back and reads it again, then the signed state. If the record cannot be
put back, the signed state is not tried either. If either failed,
nothing is given back, the stored state is made to name the new address
again, the old address becomes a kept entry `undo_failed`, and the answer
is `E_ROTATION_NOT_RECORDED` with the words `not_tried not_tried`. Both
addresses answer.

A6. **Not recorded.** The five-word tail of §1d. On an L3 that stands
with no history row, the previous floating address becomes a kept entry
`not_recorded`.

A7. **The undo error.** The three-word tail of §1d. When the new address
could not be given back, its id is the third word and it becomes a kept
entry `leaked_new`. The helper's "left reserved" warning is not a leak.

A8. **The reason word of a failed publish.** `helper_too_old` for
`E_DEPLOY_TOO_OLD`, the code in lower case for any other coded error
(`e_custody_locked`, `e_secret_missing`, ...), else `sign_failed`. The
GitHub row's `sign_code` keeps only `helper_too_old` and `sign_failed`
(backlog ROW-SIGN-CODE).

A9. **The standby switch.** `promote()` folds the second GitHub write
into `note_outcome`: written if it went through with a document;
`unconfirmed` if it may have written and the first was not written; else
the first outcome. An empty outcome (no switch) stays empty.

A10. **The publish report** carries `note_outcome` and `note_reason`
when the gittag row is ready. Nothing else of PUB-4 changed.

A11. **The standby switch lists the address it left** as a kept entry
`standby_switch`, and drops the helper's warning that told the person to
run a release command.

## The screens (`client-ui/src/publisher`)

S1. **The relay's card** (`RelayListPage.tsx`, `DestroyAddresses.tsx`):
under the left addresses, one group per kept entry: the line
(`pub.relays.kept.old`, `.spare` for `leaked_new`, `.failed_line` for
`release_failed`), the state line once under the first old address
(`pub.relays.kept.safe` or `pub.relays.kept.wait.<wait_on>`), a closed
"Details" (`pub.relays.kept.details`), and the button: "Give it back"
when safe, else "Give it back anyway", which first opens a confirm sheet
(`pub.relays.kept.anyway.title`, `.anyway.body`). Only for a relay that
is set up.

S2. **The address sheets** (`AddressSwap.tsx`, `failureText.ts`): the
confirm line `pub.danger.address.confirm.old_ip`; the result's first
line `pub.danger.address.done.body_held` when the old address was kept;
`E_ADDRESS_IS_KEPT`, `E_RELAY_ADDRESSES_FULL` and `E_ADDRESS_STILL_NEEDED`
mapped; the three-word and five-word tails read as §1d. An undone move
whose publish was blocked by the key store shows the key store sentence
alone.

S3. **The standby code sheet** reads
`prior_pack_had_refresh_addresses` from the result, and the publish
result reads `note_outcome` when it is there.

The English and Persian text of these keys is in
`client-shared/i18n/d2-extra.en.json` and `d2-extra.fa.json`. Screen text
follows `docs/style/screen-text.md`.

## Every L3 path, in one table

The relay moves off floating address A to N. S: a GitHub switch is on. M:
the new pack or the files people hold name refresh addresses.

| S | M | what happened | move | old address A |
|---|---|---|---|---|
| no | no | nothing to publish | stands | given back |
| yes | no | note `written` | stands | given back |
| yes | no | note `unconfirmed` | stands | **kept** |
| yes | no | note `not_written` or `not_signed` | stands, warning | **kept** |
| no | yes | enough refresh addresses took it | stands | given back |
| no | yes | at least one took it, fewer than the floor | stands, warning | given back |
| no | yes | none took it, one may hold it (no answer, older helper, helper killed) | stands, warning | **kept** |
| no | yes | none took it and none can hold it | **undone**, N given back | never touched |
| yes | yes | anything confirmed (note written, or one refresh address ok) | stands, warnings if short | given back |
| yes | yes | nothing confirmed, something may have left | stands, warnings | **kept** |
| yes | yes | nothing can have left | **undone** | never touched |
| any | any | over the 15 second budget | **undone** | never touched |
| any | any | failed before the update step, and the record or signed state cannot be put back | stands, unfinished | **kept**, N kept too |
| any | any | history row not written after the update step | stands, not recorded | **kept**, listed on the card |

A first L3 off the server's own address has no release leg. The switch to
the standby never gave the old address back; since wave 2 it lists it
(A11).

## Not tested by anything yet

- The real helper's exit status and stderr for `floating-ip release`, as
  read by the real `SubprocessRunner` on the kept give-back path (the
  mock reads it).
- A whole L3 with the real helper: assign, sign, a lost tag answer, the
  skipped release, the later give-back.
- A relay rebooted while it keeps an old address.
- GitHub applying a tag write whose answer was lost, against the real
  GitHub (the fake's `DropAnswer` stands in).

A kept address cannot be made on purpose on a phone; the harness
scenarios are listed in `docs/harness-scenarios.md` and the phone checks
in `docs/phone-checklist.md` (Wave 2, lane 2G-app).

## Left for later

Filed in `docs/backlog-finish.md`, "Left open after wave 2":
FAKEWORLD-L3, KEPT-NO-CARRIER, KEPT-AUTO-HINT, KEPT-ID-CHECK,
KEPT-REVERT, KEPT-L5, KEPT-MIRROR-CHAIN, PUB-4 (rest), ROW-SIGN-CODE,
HELPER-KILLED-NOTE, UNDO-UNFINISHED-REPAIR.
