# The family relay recipe

Written 2026-12-05 (finish plan wave 2, item RECIPE) for the app as it
is after wave 2. The words in quotes are the app's own English words
(`client-ui/src/i18n/d2/d2-extra.en.json`).

This is the order to set up a relay for family. Do the steps in this
order, on the dedicated accounts, and do not hand out a file before the
last step that says so.

## Why the order matters

A person's file carries, sealed inside it, everything their phone will
ever know about this relay: its ways to connect, the standby address,
and where to look for update notes. The phone learns nothing later
except through those places. So:

- a file made **before the standby is on** has no standby address. If
  the relay is blocked, the standby code does not help that person, and
  their app says "None of your files has a standby address, so a code
  cannot help. Ask for a new file."
- a file made **before the Cloudflare way in** has no Cloudflare route.
- a file made **before a note switch is ready** does not know where the
  notes are. It never reads them. In a total cut where GitHub and Google
  are both gone, the DNS note is the only thing that can still reach a
  phone, and only phones whose file was made after "Updates through DNS"
  was ready can read it.

In each case the only repair is a new file for that person, handed over
again. That is hardest exactly when it is needed, during a block.

Checked in the code (2026-12-05):

- The standby: the next signature after the standby is turned on writes
  it into every route (`client-shell/tauri/daal-wizard/src/addon_standby.rs`,
  module comment).
- The Cloudflare way in is one more signed route in the pack
  (`client-shell/tauri/daal-wizard/src/addon_cdn.rs`, module comment).
- The note places go into a file only from switches whose state is
  "ready", that is after their first write went through
  (`carriers_member` in `client-shell/tauri/daal-wizard/src/addon_notes.rs`,
  called from `people_secret_for_file` in `addon_standby.rs`). Files
  made before do not have them.
- The DNS note carries only the standby code, and only for people added
  one by one; the helper refuses to write it for the file for everyone
  (`addon_notes.rs`, module comment). The GitHub note is written only for
  the people generation the newest files carry
  (`current_people_secret` in `addon_standby.rs`).

## Before you start

Have these ready, all made only for this (none of them a personal
account):

- the hosting account (Hetzner) with a key made for these relays;
- a Cloudflare account with its own domain (about $10 a year);
- a GitHub account for the notes;
- optional: a Google account, for "Updates through Google".

Connect them once in **Publisher, Accounts**. On the publisher home, the
Accounts card then names every company that is connected, for example
"Connected: Hetzner Cloud · Cloudflare · Google · GitHub".

## The steps

### 1. Rent the relay

**Publisher, New relay**: the hosting key, a plan. Keep the app open and
the screen on until the finished screen. If something goes wrong half
way, follow `docs/release-runbook.md` step 15; do not start a second
setup.

Ready when: the relay is listed, and on its page "Check now" says
"Working, as far as this phone can tell."

### 2. Turn the standby address on

On the relay's page, section "More protection": "Standby address" ("A
second address, ready if the first one is blocked.", "€3 a month +
VAT"). The setup screen may already offer it; then it turns on when the
relay is ready ("Turns on when the relay is ready").

Ready when: the row shows "On".

If it says "Hetzner does not give this account a second address yet.
Ask Hetzner support to raise the limit.", nothing was rented. Ask
Hetzner, then turn it on again. Do not go on to people without it.

### 3. Set up the Cloudflare way in

Same section: "Hide behind Cloudflare" ("People reach the relay through
Cloudflare, so it is harder to block.").

Ready when: the row says "Cloudflare is set up. It starts working once
you add the first person to this relay." That is right at this point:
the route is already signed; the relay opens its door with the first
person. After step 6 the row shows "On".

### 4. Turn on both note switches

Same section:

- "Updates through GitHub" ("If the other ways are blocked, new
  addresses reach the apps of people you added one by one through
  GitHub.")
- "Updates through DNS" ("The last resort when everything else is
  blocked. Carries only the standby address, and only to people you
  added one by one."). It needs the standby address of step 2 and the
  Cloudflare account.
- Optional: "Updates through Google", if you use it. Turn it on now too,
  for the same reason.

### 5. See both note switches ready

Do not go on until BOTH rows show all of this:

- "Updates through GitHub": "On", "Last updated …", and under it "The
  last note carries a real update. Phones that read it learn about this
  relay's latest file."
- "Updates through DNS": "On", "Last updated …", and under it "Nothing
  to send yet. This note carries only the standby address, so it stays
  empty until you switch to the standby." (This is right: the DNS note
  stays empty until a switch to the standby.)

Not ready: "Setup did not finish." (press "Try again"), "Could not
update this time. Daal will try again." on a switch that never showed
"Last updated", or no "On". A file made now would not carry that place.

### 6. Add people, one by one

**Add a person** for each family member. Do NOT make a "File for
everyone" for a family relay: "The file for everyone does not get these
updates." It cannot read the DNS note, and while one exists the standby
code is sent in its plain form.

Each person must install the app first and send you their address; the
pilot papers (`docs/pilot/`) say how.

### 7. Make and send each file

Make each person's file and send it the way the pilot papers say. Check
the check words with them by phone or in person.

### 8. After the files are out

- Make a backup (**Backup**, "Make a backup") and keep the 12 words on
  paper, away from the file.
- On a test phone with a file made in step 7, not connected: the file's
  card, "Test the backup update routes". Expect "GitHub": "Works" and
  "Your file is up to date."

## If a step was done out of order

A switch that went on after people already had files says so on its
row: "People who already have a file need a new one for this: «Give a
new file» in each person's menu." Give each of them a new file. Until
they have it, their old file works as before but does not use the new
place.

Removing a person does the same to everyone else. After "Remove access"
for anyone, the relay moves to a new set of people, and the note rows
under "More protection" say "N people need a new file before their
phone can read this note." (for one person: "1 person needs a new file
before their phone can read this note."). Give each person who is left a
new file: "Give a new file" in that person's ⋯. Until they have it,
their old file still connects but no longer reads the notes, so it does
not learn a new address by itself (checked in the code 2026-12-08:
`refresh_people_behind` in
`client-shell/tauri/daal-wizard/src/addon_notes.rs`).

From finish plan wave 5 on, the app also warns when a file is made while
a note switch is on but has not written yet (RECIPE-WARN). Until then
this page is the only guard.

## When the relay is blocked

Do not wait for word from inside. On the relay's page, go down to
"More protection" and open the fold "Protection details" (it is closed
until you open it). There press "Switch to standby", then "Switch now".
Then, in the same fold, "Show the standby code". Before you send it,
read the sentence under the code and follow docs/pilot/publisher.md,
"If you think the relay is blocked", step 2: only the code whose
sentence starts "This code works only together with each person's own
file" may go by SMS or a plain call. The other form is the address
itself and goes only into the encrypted chat. In their app people choose
"I was sent a code". People whose file was made by this recipe also
learn the new address by themselves through the notes.

After a switch or an address change, the relay's card on the Relays
page may list an old address that still answers and costs money. Leave
it until the line under it says "The new address went out. You can give
this one back.", then press "Give it back".
