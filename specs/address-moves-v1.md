# Address moves: what a rotation answers, and old addresses Daal keeps

Status: as built, 2026-12-05 (finish plan wave 1 closing round and wave
2, lane 2G); part B brought in line with the code on 2026-12-09
(decisions D-A and D-B). Where this file and the code disagree, the code
is right.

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
| `prior_address_kept_why` | string | wave 2: the first carrier not confirmed: `note_unconfirmed`, `note_not_written`, `note_not_signed`, `note_no_pack` (written without the pack inside, D-B), `note_people_need_files` (written with the pack, and some people cannot open the note), `pack_not_seen` (the note is off or confirmed, and only the file at the download address is missing: wait word `pack`) or `mirrors_unconfirmed` (the note is off or confirmed and the refresh side waits on something else; also when no carrier is on and the old address is still kept, see A3); '' when not kept |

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
is confirmed out on every carrier that is on; otherwise it is kept (part
B, D4).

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
- `<mirrors>`: `mirrors_ok`, `mirrors_short`, `mirrors_unconfirmed`
  (none took it, one may hold it), `mirrors_none`, counting only the
  refresh addresses the files people hold name; `-` when neither the new
  pack nor those files name a refresh address; `not_tried` as above.
- Both words follow the shared rule of part B (A2), not the raw write
  result (D-C2): `written` and `mirrors_ok` only when the update is
  confirmed out. A note write that went through is `unconfirmed`, and
  enough uploads are `mirrors_unconfirmed`, when the rule does not
  confirm it. The sentence after the words says "went out" only when
  confirmed, and promises that Daal will say the old address is safe
  only when the card's word is not `none`.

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
| `pack_too_big` | helper: the pack does not fit a full note and the document names no address | set a download address under Keep files working; saving it clears this code and the next app-open pass signs a document that names it. Such a note names the pack address and confirms nothing for a kept old address (D-B) |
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
by itself only when the update is confirmed out. When the relay has a way
to tell people and the update is not confirmed, the old address keeps
answering, is listed on the relay's card, and only the person gives it
back** (D4; D5 is the exception with no way to tell anybody). A skipped release costs the price of one address;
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
address is given back only when the update is confirmed out (A2). When
the relay has a way to tell people (a GitHub switch on, or refresh
addresses in the new pack or in the files people hold) and the update is
not confirmed, the old address is kept. Before 2026-12-09 either carrier
was enough; D-A replaced that.

D5. **A relay with no way to tell anybody** (no GitHub switch, no refresh
address anywhere) gives the old address back as before. The sheet says
every file stops working. Keeping it is backlog row KEPT-NO-CARRIER.

D6. **Where it is recorded.** In `operators.unreleased_addresses_json`,
the column the card already reads. It stays one JSON array with four
kinds of element: a string is a left address (as before); an object with
`kept` is a kept address; an object with `removed_refresh` is a removed
refresh address (D-B2); an object with `pack_seen` is the pack-seen fact
(D-P2), at most one. No migration. The column is in every backup and
goes with the row on a wipe. An app from before wave 2 reading a mixed
array gets an empty list: it shows nothing and releases nothing. A build
at 2f4a550 reads the strings and the kept entries, skips the two newer
kinds and drops them, and a kept entry's `note_on`, at its next write of
the column. Dropped, they read as absent in a later build: no removed
address (backlog KEPT-REMOVED-OLD-BUILD), the pack not seen, the switch
as it is now.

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

D-A (2026-12-09, review G-2). **Every carrier that is on must be
confirmed.** Why: people's files differ, and a file that learns a new
address only from the carrier that was not confirmed is cut off.

D-B (2026-12-09, review G-4). **Only a carrier that brings the pack
itself confirms.** Why: an R2 or GitHub Pages document, or a note without
the pack, only names the pack address, and Daal could not know the file
uploaded there by hand is in place. Since PACK-FETCH (below) Daal looks:
an R2 or Pages address brings the pack while the file is seen there
(D-P4), and so does a note that only names the pack address, while the
file is seen at the address it names (lead answer Q2 of 2026-12-09).

D-B2 (2026-12-09, reviews CARD-1, GB-1, K-1, GB-2). **One asked refresh
address that does not bring the pack spoils the refresh side.** Why: a
phone asks its refresh addresses in order, ordinary ones first and the
Google channel last (`core/refresh/frontmirror.go` 281-302), takes the
first document that verifies (`relaypack_refresh.go` 1081-1129) and
stops there: a failed fetch of the pack address ends the refresh
(927-939), and an older document that still verifies ends it as
unchanged (919-925). So an R2 or Pages pointer, or a removed address
whose last document stays up, stops a phone before the Google channel.
The addresses a phone asks are the ones its file names and, once it can
read a document (its file names a refresh address or the note is on):
every configured one when the kinds meet the floor, because every
document names them all; and every configured or removed one whose last
upload is at most 96 hours old (review RR-1). A phone keeps an address
it adopted, and the document there stays up when the floor is lost or
the address is removed (`freshness::delete_endpoint` leaves it, and so
does taking away or replacing the Google channel unless its clear was
answered, P7 a); a phone
takes such a document for 96 hours after its signing
(`MirrorDocumentMaxLife`, `core/refresh/relaypack.go` 190). So removing
an address does not make an old address safe until then. A removed
address and its last upload time are stored as an object
`{"removed_refresh": url, "at": unix}` in the same JSON column as the
kept addresses. It is COUNTED only while that document may verify (96
hours, read with the clock in `polled_refresh_urls`), but it stays in the
column, and in every backup, until the eight newest push it out (R2R-3:
the write path does not trust the clock). Not seen: an address removed
by a build before this one, and an address removed more than 96 hours
after its last upload (no phone takes its document).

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

    {"kept":"not_told","ip":"203.0.113.5","fip_id":"12345678","at":1765000000,
     "files_mirrors":["https://…"],"failed":true}

Read as a list of JSON values: a string is a left address, an object
with string `kept`, `ip` and `fip_id` is a kept address, anything else is
skipped. `files_mirrors`: the refresh addresses the files named when it
was kept (absent: the current pack's). `failed`: a give-back failed.
`unreleased_addresses()` returns the strings only,
`set_unreleased_addresses()` keeps the objects, `kept_addresses()` and
`set_kept_addresses()` work on the objects and keep the strings. One
entry per `fip_id`.

| `kept` | set by | meaning | safe to give back |
|---|---|---|---|
| `not_told` | A3 | old address after a move whose update is not confirmed out | when confirmed |
| `not_recorded` | A6 | old address after a move that stands but has no history row | when confirmed |
| `undo_failed` | A5 | old address after a move that could neither finish nor be put back | never by confirmation: the signed pack may still be the one from before the move (review G-1). A later move's history row makes it `not_told` |
| `standby_switch` | A11 | the address the relay left when it switched to its standby | when confirmed |
| `leaked_new` | A7 | the NEW address of a move that was put back, which could not be given back | always |
| `release_failed` | an older build's A4 | a give-back was started and failed | always |

An L3 lists the address it leaves as `undo_failed` from the record write
until its own history row (review RR-1).

Confirmed out (`carriers_verdict`, commands.rs, for the move and the
card): at least one carrier is on and every one that is on is confirmed
(D-A).

- The note is on when the GitHub switch is ready; confirmed when its last
  write went through with a document for the current pack
  (`carried_pack_sha`), the pack inside (`carried_pack_inside`, D-B), in
  this week's epoch or the last one (phones find no older note, review
  GB-6), and no person on the row is in `people_before` or
  `people_behind` (they cannot open the note, review K-5). A row from
  before `carried_pack_inside` reads as not confirmed; the app-open pass
  writes such a note at the next open, and that write records the fact.
  A note that went out without the pack inside, only naming the download
  address, is confirmed while the pack is SEEN there (lead answer Q2 of
  2026-12-09): the row's `carried_pack_url` (the address its document
  names, recorded at the write; absent reads as none) is the current
  download address, and the stored `pack_seen` element names the current
  signed hash at that address. A phone reads such a note and fetches the
  pack there, as from an R2 or Pages document. At a move, THIS event's
  look decides, as for R2 and Pages.
- The refresh side is on when phones ask at least one refresh address
  (D-B2): the ones the files name (`files_mirrors`), and, when the files
  name one or the note is on, every configured one when the kinds meet
  the floor and every configured or removed one uploaded to in the last
  96 hours (review RR-1). Confirmed when every asked address is a configured one that
  brings the pack and each took the document: its last upload went
  through, at or after `signed_sbp_at_unix`, not after the clock, and
  under 72 hours ago (the document's life, `DefaultTTL`; S-1). One in
  nobody's file confirms nothing (review G-3). Endpoints that cannot be
  read, and a column that is not a JSON array, count as an asked address
  that never confirms (R2R-4).
- Which addresses bring the pack (PACK-FETCH, D-P4, 2026-12-09). The
  Google channel brings it when the helper said the container of its
  last upload carried the current pack (`pack_inside`, recorded on the
  Google row with the upload time and the hash handed over; a Google
  send outside `Send the update` clears these, S-8). An R2 or Pages
  address brings it while the pack is SEEN: the stored `pack_seen`
  element names the current signed hash and the current download
  address, its `event_at` equals that row's last upload time (the event
  that looked is the one whose document the row holds), and its
  `doc_sha` equals the current signed hash (those documents name the
  current pack; review REV-1: an upload at or after the signing time
  does not prove it when the clock moved back or a pack row was put
  back). A pack past its end date brings nothing anywhere, and confirms
  no note either (P7 e). The Google channel may bring the pack only
  while the signed pack is at hand (review W-1): a send without it
  carries no pack.

Confirmed means out where phones look, not read by every phone; the
give-back stays the person's. An R2 or Pages relay turns safe once the
file is seen at its download address (below, "The pack seen at the
download address").

The card lists `KeptAddressSummary { ip, fip_id, kept, at_unix,
safe_to_release, wait_on, failed }`. `wait_on`, per entry, when not
safe: `none` when no carrier is on, for `undo_failed`, or when a carrier
that is on can never be confirmed in the app; else `pack` when the
refresh side is not confirmed and an asked R2 or Pages address could
bring the pack once the file is at the download address (the address is
set and usable, the last look there did not answer `redirect` or
`bad_address`, the helper can look (not `helper_too_old`, review REV-4)
or the file is already seen (review RR2-2), and the pack is at hand
within the phone's 8 MiB cap (review W-4) or already seen), or when the
note only names the download address, the file is not seen there, and
the same holds with the pack at hand (Q2: a send signs the note again);
else `github` when the note is not confirmed and the app-open pass
writes it again; else `refresh`. A note that only names a download
address, while the file is already seen at the current one but the note
names no address or another one, reads `refresh`, not `pack` (review
WAIT-PACK-SEEN): the file step is done, and a send writes the note again
naming the current address. Not `github`: the app-open pass does not
write again a note written this week for the current pack. The
order is the order of the steps: put the file in place, then the note,
then send the update (D-P5). The note can never be confirmed
when some people cannot open it, when it went out without the pack and
no step can put the file at its address, when
the pack is too big to sign beside (`sign_code` `pack_too_big`), or when
the signed pack is not at the app's path or is past its end date (no
note carries it until the file is back; review K-3). The refresh side
can never be confirmed when an asked address does not bring the pack
(D-B2) or "Send" under "Send the update" would not upload. A kept entry made while the
note switch was on carries `note_on`; when the switch is gone later, its
note never confirms (P7 b). An entry without the member reads the switch
as it is now.

A `standby_switch` entry whose word is `none` reads `code` instead when
no Everyone file is out, the last switch went to a sealed standby, and
every live person's latest file note (`<op>.<name>.sbpx.made.json`)
names the current address as its address or its standby, at least one
only as its standby (wave 9 KEPT-CODE). The person sends the switch code
(Show the code). Not safe: nobody confirms the code arrived, so
`safe_to_release` stays false and the give-back still asks "anyway". A
person with no note keeps `none`. An entry that failed or is a mismatch
keeps its own line.

A3. **The rotation.** Before the hosting company is touched, an L3 is
refused with `E_ADDRESS_IS_STANDBY` when the id (or address) typed is
the record's standby, with `E_ADDRESS_IS_KEPT` when the id typed is a
kept one, and with `E_RELAY_ADDRESSES_FULL` when kept entries plus the
standby plus the current floating address already make four (a kept
entry for the very floating IP the relay uses is not counted). The undo
of a failed L3 never lists or gives back the floating IP the restored
record names as its current address or standby (`pair_is_relays_own`:
by id when both sides have one, by address only where an id is
missing). The same address under another id is a separate floating IP
that bills: it is listed and named as a leak, also when the helper
refuses its give-back with `E_ADDRESS_IN_USE`. The card hides (on read,
never deletes) a kept entry for the relay's own floating IP by the same
rule. After the publish:

    confirmed_out = carriers_verdict(note of this write, the refresh
                    addresses phones ask, each of which took it and
                    brings the pack)
    has_carrier   = note switch on || new pack has mirrors || prior pack had mirrors
    keep_old      = L3 && prior floating id not empty && prior id != new id
                    && has_carrier && !confirmed_out

With no switch, files that name no refresh address and a new pack that
names some, no carrier is on, nothing is confirmed, and the old address
is kept with why `mirrors_unconfirmed`. When `keep_old`: the release leg is skipped, the entry `not_told` is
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
| any other failure | `release_failed` with the redacted text | entry stays with its reason, `failed` set (review G-10) |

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
`standby_switch` with `files_mirrors`, and drops the helper's warning
that told the person to run a release command. Its safety is the card's
rule.

## The screens (`client-ui/src/publisher`)

S1. **The relay's card** (`RelayListPage.tsx`, `DestroyAddresses.tsx`):
under the left addresses, one group per kept entry: the line
(`pub.relays.kept.old`, `.spare` for `leaked_new`, `.failed_line` for
`release_failed`), the state line once under the first old address
(`pub.relays.kept.wait.<wait_on>`: `.pack`, `.github`, `.refresh`,
`.code`, `.everyone`, `.everyone_made`, `.none`; `made` maps to
`pub.relays.kept.still_needed`; a safe entry has no state line, its button says it), and the button: "Give it back"
when safe, else "Give it back anyway", which first opens a confirm sheet
(`pub.relays.kept.anyway.title`, `.anyway.body`). (The safe line
`pub.relays.kept.safe` and the "Details" text `pub.relays.kept.details`
were removed in the CALM-TEXT pass, 6d5885e.) Only for a relay that
is set up.

S2. **The address sheets** (`AddressSwap.tsx`, `failureText.ts`): the
confirm line `pub.danger.address.confirm.old_ip`; the result's first
line `pub.danger.address.done.body_held` when the old address was kept;
`E_ADDRESS_IS_KEPT`, `E_ADDRESS_IS_STANDBY` (field lines that clear when
the field changes), `E_RELAY_ADDRESSES_FULL` and `E_ADDRESS_STILL_NEEDED`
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
the new pack or the files people hold name refresh addresses. "Took it"
counts only an address the files name; "confirmed" is A2's rule.

| S | M | what happened | move | old address A |
|---|---|---|---|---|
| no | no | nothing to publish | stands | given back |
| yes | no | note `written` with the pack inside, nobody behind | stands | given back |
| yes | no | note `written` with the pack inside, an R2 or Pages address phones may ask: configured and named by the note's document, or uploaded to in the last 96 hours, removed or not (D-B2, RR-1) | stands | **kept** |
| yes | no | note `written` with the pack inside, some people cannot open it | stands | **kept** |
| yes | no | note `written`, only naming the pack address | stands | **kept** |
| yes | no | note `unconfirmed` | stands | **kept** |
| yes | no | note `not_written` or `not_signed` | stands, warning | **kept** |
| no | yes | every asked address is the Google channel, and it took it with the pack | stands, warning if short | given back |
| no | yes | every asked address took it, the Google ones with the pack inside, the R2 and Pages ones with the pack seen at the download address by this move's look | stands, warning if short | given back |
| no | yes | an asked R2 or Pages address, and the file is not seen at the download address (why `pack_not_seen`, word `pack`) | stands, warning if short | **kept** |
| no | yes | an asked address is removed (D-B2), or only addresses no file names took it | stands, warning if short | **kept** |
| no | yes | none took it, one may hold it (no answer, older helper, helper killed) | stands, warning | **kept** |
| no | yes | none took it and none can hold it | **undone**, N given back | never touched |
| yes | yes | both carriers confirmed | stands, warnings if short | given back |
| yes | yes | one or neither confirmed, something may have left | stands, warnings | **kept** |
| yes | yes | nothing can have left | **undone** | never touched |
| any | any | over the 15 second budget | **undone** | never touched |
| any | any | failed before the update step, and the record or signed state cannot be put back | stands, unfinished | **kept**, N kept too |
| any | any | history row not written after the update step | stands, not recorded | **kept**, listed on the card |

A first L3 off the server's own address has no release leg. The switch to
the standby never gave the old address back; since wave 2 it lists it
(A11).

## The pack seen at the download address (PACK-FETCH)

Decisions D-P1 to D-P7, taken 2026-12-09; the design is
`build/finish/wave-2/pack-seen-design.md`.

- D-P1. The helper verb `pack-look` fetches the download address the
  way a phone does and answers with the file's hash or a reason word
  (`specs/update-ladder-v2.md` §6.6). The wizard and the helper share one
  address rule, kept as one table both test suites read.
- D-P2. The fact lives in the column `unreleased_addresses_json` as one
  element per relay: `{"pack_seen": HEX or "", "url", "at", "event_at",
  "doc_sha", "word"}`. `doc_sha` is the pack the recorded event's
  documents name; absent reads as another pack. No migration: an older row has none, which reads as not
  seen. Every write of the column goes through one writer, so no writer
  drops an element it does not know (R2R-5).
- D-P3. Daal looks in three places, never in a fourth:
  L1, at the end of every `Send the update` that uploads to an R2 or
  Pages address (the event first records `event_at` on its element, then
  looks after the notes; a failed look never fails the event);
  L2, in the app-open pass, only while a kept address waits on `pack`,
  the element is about the current address, a pointer row was uploaded
  by the recorded event under 72 hours ago, and the last answered look
  is 10 minutes old or more; L3, at a plain give-back from the card that
  rests on the file being seen (`not_told`, `not_recorded`,
  `standby_switch`): only a fresh `yes` lets it go on. L4: the card's
  listing never looks. Only a real answer about the file erases a seen
  fact (another file, none, `too_big`, `redirect`, `wrong_answer`,
  `bad_address`); `network` and a helper that cannot look leave it.
  `wrong_answer` (401, 403, 451, a 304) erases but keeps the word `pack`,
  so L2 looks again (review H-1): a host can turn public access on.
  `redirect` and `bad_address` make the word `none` until the address
  changes or a send looks again. `helper_too_old` is kept in the word
  only, and makes it `none` while the file is not seen, until a newer
  helper looks (review RR2-1): an old helper can never see the file. A
  seen file stays seen and keeps its word (review RR2-2). L2 also looks
  when the stored word is `helper_too_old` and some kept entry is not
  safe, so an app updated later clears the word by itself; a still-old
  helper fails on the device at once and changes nothing. A
  plain give-back refused by L3 carries the look's word in its text
  (`E_ADDRESS_STILL_NEEDED: look=W: ...`, review W-3), never the
  address. Both rules refuse a host only this device's network reaches
  (`localhost`, loopback, private, link-local, unspecified, and the
  shared address space 100.64.0.0/10 of carrier NAT and Tailscale; reviews
  H-2, RR2-3). After the name is resolved the helper applies the same rule
  to the IPv6 forms of an IPv4 address: IPv4-mapped `::ffff:0:0/96` and
  NAT64 `64:ff9b::/96`.
  Q2 adds to L1 and L2: a send looks when the GitHub note's container
  named the download address without the pack inside (decided from the
  container, so a failed write still looks), and the app-open pass looks
  while a kept address waits on `pack` and the note's last write names
  the current download address for the current pack. L3 also looks when
  the note counts by the file seen.
- D-P4. Which addresses bring the pack: A2 above.
- D-P5. The wait word `pack` and its place in the order: A2 above.
- D-P6. Three decisions of the lead, 2026-12-09, taken over from the
  builder of the carrier change:
  (1) A GitHub note does not count while anyone on the relay cannot
  open it (`people_before`, `people_behind`; review K-5). Why: those
  people learn nothing from it, and only a new file each helps them.
  (2) A note older than last week's epoch does not count until it is
  written again (review GB-6). Why: phones look for a note only in its
  own week and the next, so nobody finds an older one.
  (3) The refresh addresses phones ask are the configured ones the
  document names (all of them when the kinds meet the floor) and every
  one uploaded to or removed in the last 96 hours (D-B2, review RR-1).
  Why: a phone keeps an address it adopted, and the last document there
  verifies for 96 hours after its signing.
  Beside them, as before: the safe side is always to keep the old
  address; a new "confirmed" implies "confirmed" at 2f4a550 (tested as a
  table); the rule is looser than 19a9e7b only where a pointer, or a
  note that names the download address (Q2), has the pack seen there, or
  the helper says a Google pack rode inside; `kept_is_safe` keeps its treatment of `undo_failed`,
  `leaked_new` and `release_failed`; no `?` between a move's publish and
  its keep decision.
- D-P7. Leftovers built with it: a replaced or removed Google address is
  remembered as a removed refresh address until its slot is cleared
  (a), a first send that failed leaves nothing to remember; `note_on` on
  kept entries (b); `mirrors_unconfirmed` before `mirrors_short` when
  every address the files name took it (c, RR-5); the Google pack fact
  replaces the 30 KiB guess (d); a pack past its end date confirms
  nothing (e). Removed refresh entries: the column keeps the eight newest
  by time and no clock drops them at the write (R2R-3); an upload whose
  row write fails is remembered as removed at its time (R2R-2); an entry
  with a missing or bad time counts as asked (R2R-4).
- The lead's answers of 2026-12-09 to the design's open questions:
  Q1. No redirect is followed, because phones follow none.
  Q2. A GitHub note that only names the download address counts while the
  pack is seen there (current hash, current address), as a pointer does.
  Q3. The fresh look at a plain give-back (L3) stays.
  Q4. "Took" ends 72 hours after the upload for every kind, the Google
  channel too: a phone cannot verify an expired document.
  Q5. A wait word of its own for an address no phone can use: later (W-7).
  Q6. A settle time and a look at each pointer's own document: later.
  Q7. KEPT-RESTORE-TIMES is filed, not built.
- Repair 2 (reviews RR2-1 to RR2-5): `helper_too_old` no longer outlives
  the helper (L2 looks again) and rules the address out only while the
  file is not seen; 100.64.0.0/10 and the IPv6 forms of a local IPv4
  address are refused; the signed pack is read and hashed once per
  card (review RR2-5-PER-ENTRY: the Relays page reads the row and the
  pack once for all its kept addresses). "Send the update", the move,
  and the commands that may sign
  again (`wizard_recipient_provision`, `wizard_produce_shared_sbp`,
  `wizard_recipient_repack_sbpx`, `wizard_rotate_credentials`) run on the
  blocking pool (review H-3), so the look never freezes the window.
- One change to a relay at a time (reviews S-1, H3-RACE). On the pool,
  a move and a send could run side by side: a send that read the old
  pack could upload its document after the move's, and R2 would serve
  the old pack again; the app-open pass could send documents for a move's
  new pack that the move then undoes; a give-back could write the kept
  list over an entry a move had just added. So the wizard holds a lock
  per relay (and per database; `relay_lock`) for the whole of a move
  (`rotate_execute`), a standby switch (`addon_standby::promote`), a
  give-back of a kept address (`release_kept_address`), every signing
  (`sign_relaypack_with`, `resign_and_republish`) and every event
  (`freshness::run_event`, which "Send the update" runs), and a revert
  of the signed pack (`rotate_revert`). The thread that holds it may
  take it again, so a move that signs and sends does not wait for
  itself. The app-open pass (`addon_notes::tick`) does not wait: it
  skips a relay whose lock is held and comes back at the next open. A
  command that waits for the lock runs on the blocking pool, so the
  window never freezes while it waits: besides those of H-3,
  `wizard_rotate_tls` (it signs and sends) and `wizard_rotate_revert`
  moved there. The commands left on the main thread take no lock;
  changing a refresh address or the download address during a send
  reads as not seen or as a removed address, the safe side.
- Where each change takes the lock (review REV4-1). Taking it only at
  the signing or the event was too late: a command that read the
  record before a move committed its new address could write the old
  one back, or build a person's file that dials the old address, which
  a give-back then cuts off. So every change that reads the record and
  later writes it, signs, sends, or builds a file from it takes the
  lock as its first step, before any read:
  `rotate_execute`, `rotate_revert`, `release_kept_address`,
  `release_address` (the left list), `addon_standby::promote`, `add`
  and `remove`, `addon_cdn::build`, `set_plain_fallback` and `remove`,
  `addon_google::turn_on` and `remove`, `addon_notes::gittag_on` and
  `dnsnote_on`, `relay_rotation::rotate_tls` and `rotate_credentials`,
  `recipient_book::recipient_provision`, `recipient_repack_sbpx` and
  `produce_shared_sbp`, `report_key::set_test_relay`,
  `refile::refile_people` and `refile_removals`,
  `renew::renew_everyone`, `relay_identity::heal_after_reply`,
  `relay_destroy_with` (so a relay delete, review LIVE-5), and
  `freshness::run_event` (so "Send the update"). `addons::remove`
  takes it, then reads the add-on row again, so a standby switched to
  while it waited is never given back. The signings
  (`sign_relaypack_with`, `resign_and_republish`) take it too, for
  their other callers. A removal of a person
  (`recipient_book::recipient_revoke`) takes it first as well (review
  LOCK-REV-C1): "new files for everyone" and the renew read the people
  list and then ask the relay to make each live person again, so a
  removal in between was undone on the relay while the phone showed
  the person removed. `wizard_recipient_revoke` moved to the blocking
  pool for this, and so did `wizard_relay_destroy` (the Android app
  runs the same command list, so both shells wait there). A delete
  that waits then hands the teardown the record the move made, with
  its new address. The Cloudflare check (`addon_cdn::posture`) takes
  the lock only to open a door that waited for the first person
  (review LOCK-REV3-1): that call reads the record and acts on the
  relay. Under the lock it reads the add-on row again and opens the
  door only if it still waits. The door step still reads the detail
  again after its test and sets only `door_waits` and the three test
  fields, so a write it did not wait for is kept. A move that waited
  for a delete refuses a row the delete kept as decommissioned (review
  LOCK-REV5-2): the server is gone, and a rebuild would rent a new one.
  The standby add and adding a person do not check the status yet, so
  one that waited for such a delete still runs (filed,
  LOCK-DELETED-ROW-REST).
  The changes named here wait for each other: a second press waits for
  the first. Each takes the lock of one relay only, never two. None
  waits, while it holds a relay's lock, on another thread that takes a
  relay's lock (the helper's output readers take none). The long
  network steps of a change (a cover host rotation, a Cloudflare
  setup) run under the lock; the app-open pass skips the relay
  meanwhile.
- Every helper run that can run beside a locked change stages the
  record, the Cloudflare front or the standby record in a file of its
  own, removed when the run ends (review LOCK-REV5-1). With one file
  name per relay, a check that holds no lock could write the record it
  read before a move over the file a locked signing had just staged,
  and the pack was signed with the old address. The record files that
  keep a fixed name (the identity record, and the kept, unwind, rotate
  and release records) are written only under the lock.
- Not under the lock, and why each is still safe or still open. The
  setup steps before a relay is provisioned, where no move can run.
  The read-only helper calls: the health check (`relay_health`), the
  relay's people list (`recipient_list_remote`), the reads after a
  restore (`restore_unsettled`, `relay_only_users`), the move advice
  (`rotate_recommend`) and the standby price. Each stages its own
  file, so it never changes what a locked change hands its helper,
  and it writes no record. Forgetting a relay on this phone
  (`wizard_cancel_and_cleanup`) stays on the main thread with no
  lock: its callers are the setup steps and the custody screen, which
  shows only when custody needs moving, so no move can run.
  Restoring a backup (`publisher_backup_restore`) takes no relay lock;
  no harm is shown, and it is filed (BACKUP-RESTORE-UNLOCKED).
  The Cloudflare check (`addon_cdn::posture`, outside the door step)
  and the Google check (`addon_google::check`) write only their own
  fields in the add-on detail: each reads the detail again just before
  it writes (reviews LOCK-REV-C2, C4), and the Google check saves
  nothing when a send posted a newer document meanwhile. Deleting a
  removed person from the list (`recipient_delete`) touches only this
  phone's row of someone already removed. A relay-only removal
  (`relay_only_revoke`) names a person this phone's list does not
  hold, and no locked change makes such a person again. Changing a
  refresh address or the download address on the main thread reads as
  not seen or as a removed address, the safe side. A person's plain
  links (`share_links::recipient_share_links`, command
  `wizard_recipient_share_links`, main thread) read `public_ip` and
  `cover_sni` from the record with no lock and write nothing. Plain
  links have no refresh path, so a move breaks them whenever they were
  made, and the lock would not help (SHARE-LINKS-UNLOCKED).
- The address rule removes one trailing dot before its checks, refuses
  an empty label, and refuses a name whose last label is all digits or
  starts with `0x` unless it is a plain dotted quad (review
  ADDR-NUMERIC-FORMS): `127.0.0.1.`, `127.1`, `2130706433`, `0x7f.0.0.1`
  and `010.0.0.1` are local or unknown to the rule, and a look there
  answers `network` forever. A stored `pack_seen` element counts only at
  an address the rule accepts now (review S-2).

`PublishReport.pack_seen` says what the event's look found: `` (no
look), `yes`, `different`, `not_found`, `too_big`, `redirect`,
`wrong_answer`, `bad_address`, `network`, `helper_too_old`, `helper`.
`NotesTickReport.packs_seen` counts the app-open looks that changed the
fact. `prior_address_kept_why` gains `pack_not_seen`.

Not in this work: Daal uploading the signed file itself (the upload
half of W3-9); it should call `packlook.Look` after its PUT.

## Not tested by anything yet

- The real helper's exit status and stderr for `floating-ip release`, as
  read by the real `SubprocessRunner` on the kept give-back path (the
  mock reads it).
- A whole L3 with the real helper: assign, sign, a lost tag answer, the
  skipped release, the later give-back.
- A relay rebooted while it keeps an old address.
- GitHub applying a tag write whose answer was lost, against the real
  GitHub (the fake's `DropAnswer` stands in).

A kept address can be made on purpose on a phone since the carrier
change (D-A, D-B): an L3 off a floating address on a relay with an R2
or Pages refresh address, or a GitHub note that only names the download
address, keeps the old address. The move signs a new pack, and Daal does
not put it at the download address itself (W3-9), so the move's look
cannot see it there yet. The harness scenarios are listed in
`docs/harness-scenarios.md` and the phone checks in
`docs/phone-checklist.md` (Wave 2, lane 2G-app).

## Left for later

Filed in `docs/backlog-finish.md`, "Left open after wave 2":
FAKEWORLD-L3, KEPT-NO-CARRIER, KEPT-AUTO-HINT, KEPT-ID-CHECK,
KEPT-REVERT, KEPT-L5, KEPT-MIRROR-CHAIN, PUB-4 (rest), ROW-SIGN-CODE,
HELPER-KILLED-NOTE, UNDO-UNFINISHED-REPAIR.

Left after PACK-FETCH (2026-12-09), to file:
- The upload half of W3-9: Daal puts the signed file at the download
  address itself, then calls `packlook.Look`.
- KEPT-RESTORE-TIMES (R2R-6): a backup restores upload times and the
  pack-seen element as they were; the 72 hours and L3's fresh look bound
  what such a fact can do.
- KEPT-REMOVED-OLD-BUILD: a build at 2f4a550 drops removed entries at
  its next write (D6).
- The Android helper: `libdaal_deploy.so` for both ABIs must be rebuilt
  (`tools/build-deploy-android.sh`) before any APK; until then
  `tools/check-deploy-so-manifest.sh` and the pre-push hook refuse it.
- A wait word and line of their own for an address no phone can use
  (`redirect`, `bad_address`; reviews W-7, REV-3).
- A settle time and a look at each pointer's own document (Q6).
- The app-open pass may send the update again by itself before the 72
  hours run out, so a safe card does not fall back to `refresh` (Q4).
- A Google container whose pack does not fit stays never;
  `FreshnessStatus` does not show the stored fact; `set_pack_url` does
  not refuse an address no phone can use when it is typed.
- Other reserved IPv4 ranges (198.18.0.0/15, 240.0.0.0/4) and the
  local-use NAT64 prefix `64:ff9b:1::/48` are not refused. 198.18/15 is
  also the fake-IP range of some proxy tools, so refusing it could make
  every look answer `network` on such a device.
- The why word at a move whose note only names the download address
  stays `note_no_pack`; `pack_not_seen` would say more (a screen word).
- The screens should not send twice: a remounted "Keep files working"
  panel or address-move sheet can start a second send or move. The
  relay lock makes the second wait, it does not drop it (H3-RACE).
- The app-open pass skips a relay a change holds and does not say so;
  it comes back at the next open (10-minute floor on the screen).
