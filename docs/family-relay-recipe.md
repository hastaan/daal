# The family relay recipe

Written 2026-12-05 (finish plan wave 2, item RECIPE) for the app as it
is after wave 2. The words in quotes are the app's own English words
(`client-ui/src/i18n/d2/d2-extra.en.json`), brought in line with the
screens after the CALM-TEXT pass (2026-12-09).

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
  their app says "Your file cannot use a code. Ask for a new file."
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

Ready when: the relay is listed, and on its page "Check now" shows
"Working".

### 2. Turn the standby address on

On the relay's page, section "More protection": "Standby address"
("€3 a month + VAT"). The setup screen may already offer it;
then it turns on when the relay is ready ("Waiting for the relay").

Ready when: the row shows "On".

If it says "Your Hetzner account cannot rent another address yet. Ask Hetzner support.", nothing was rented. Ask
Hetzner, then turn it on again. Do not go on to people without it.

### 3. Set up the Cloudflare way in

Same section: "Hide behind Cloudflare" ("Domain about $10 a year").

Ready when: the row says "Starts with the first person you add." That is right at this point:
the route is already signed; the relay opens its door with the first
person. After step 6 the row shows "On".

### 4. Turn on both note switches

Same section:

- "Updates through GitHub".
- "Updates through DNS". It carries only the standby address, and only
  to people you added one by one. It needs the standby address of step 2
  and the Cloudflare account.
- Optional: "Updates through Google", if you use it. Turn it on now too,
  for the same reason.

### 5. See both note switches ready

Do not go on until BOTH rows show all of this:

- "Updates through GitHub": "On · Updated …", with nothing in amber after
  it.
- "Updates through DNS": "On · Updated …", with nothing in amber after it.
  (The DNS note stays empty until a switch to the standby; the row does
  not say so since CALM-TEXT (2026-12-09).)

Not ready: "Setup did not finish." (press "Try again"),
"On · Last update not sent" on a switch that never showed
"Updated …", or no "On". A file made now would not carry that place.

### 6. Add people, one by one

**Add a person** for each family member. Do NOT make a "File for
everyone" for a family relay: "The file for everyone does not get these
updates." It cannot read the DNS note, and while one exists the standby
code is sent in its plain form.

Each person must install the app first and send you their address; the
pilot papers (`docs/pilot/`) say how.

### 7. Make and send each file

Make each person's file and send it the way the pilot papers say. Check
the check words with them in the same encrypted chat, or in a voice call
inside that messenger. Never on a plain phone call.

### 8. After the files are out

- Make a backup (**Backup**, "Make a backup") and keep the 12 words on
  paper, away from the file.
- On a test phone with a file made in step 7, not connected: the file's
  card, "Update test". Expect "GitHub": "Works" and
  "Your file is up to date."

## If a step was done out of order

A switch that went on after people already had files says so on its
row: "N people need a new file." with "New files for everyone"
(on a relay with a file for everyone, the count alone).
Give each of them a new file. Until
they have it, their old file works as before but does not use the new
place.

Removing a person does the same to everyone else. After "Remove access"
for anyone, the relay moves to a new set of people, and the note rows
under "More protection" say "N people need a new file." (for one
person: "1 person needs a new file."). Give each person who is left a
new file: "New files for everyone" on that row makes them all at once,
or "Give a new file" in one person's ⋯. Until they have it, their old
file still connects but no longer reads the notes, so it does not learn
a new address by itself (checked in the code 2026-12-08:
`refresh_people_behind` in
`client-shell/tauri/daal-wizard/src/addon_notes.rs`).

A person's old file stops working the moment their new one is made: the
relay changes that person's keys (`client-shell/tauri/daal-wizard/src/refile.rs`).
So make the new files on the same day you can hand them over, and hand
each one over at once. A person whose old file stopped and who has no
new one is cut off.

From finish plan wave 5 on, the app also warns when a file is made while
a note switch is on but has not written yet (RECIPE-WARN). Until then
this page is the only guard.

## When the relay is blocked

Do not wait for word from inside. On the relay's page, go down to
"More protection", the row "Standby address". There press "Switch to
standby", then "Switch now". Then, on the same row,
"Show the code". Before you send it, read the sheet
and follow docs/pilot/publisher.md, "If you think the relay is
blocked", step 2: only the code shown with the line
"SMS or a call is fine." may go by SMS or a plain call. The other form
is the address itself and goes only into the encrypted chat. In their
app people choose "I was sent a code". People whose file was made by
this recipe also learn the new address by themselves through the notes.

After a switch or an address change, the relay's card on the Relays
page may list an old address that still answers and costs money. Leave
it until its button reads "Give it back" (there is then no line under
the address), then press it.
