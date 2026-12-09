# One page for the publisher

**Status: draft for the owner (item FP-7, publisher half). Written
2026-12-05, wave 2.** For the relative abroad who rents the relay and
makes the files. Words in "quotes" are the app's own English words
(`client-ui/src/i18n/d2/d2-extra.en.json`). The order of setting a relay
up is in `../family-relay-recipe.md`; this page does not repeat it.

## Open questions for the owner

1. **A Persian version of this page.** In the family test the publisher
   is you, so the draft is in English only. If another relative abroad
   will publish, this page needs Persian. Say so and it is written.
2. **The check-in routine.** The app cannot see a block from abroad. The
   draft proposes an agreed check-in ("one short message a day") and a
   rule for when it is missed. Set the real interval, or drop the routine.
3. **When to switch to the standby.** The draft says: on a missed
   check-in plus any second sign, switch without waiting. A switch costs
   one address (about €3 a month for the next one) and does not cut
   anyone off as far as the spec says. This was not seen on a real
   account yet (queue step 11). Is the rule right?
4. **The relay's name.** See the threat model, open question 4. The draft
   says: a name that names nobody.

---

## Before anyone gets a file

- **Follow the recipe in order** (`../family-relay-recipe.md`): rent the
  relay, turn the standby on, set up the Cloudflare way in, see "Updates
  through GitHub" and "Updates through DNS" both ready, then add people,
  then send files. A file made too early never learns where the notes
  are, and the only repair is a new file.
- **Name the relay so that it names nobody.** What you type in "Name this
  relay" is shown on each person's phone ("From …") and stays stored
  there (`client-shell/tauri/daal-wizard/src/commands.rs:2569-2615`). No
  family name, no city.
- **Use only the accounts made for this**: hosting, Cloudflare, GitHub.
  None of them personal. Each person's file names the notes account.
- **Make the backup** as soon as the relay is live ("Make a backup") and
  write the 12 recovery words on paper. "Only this phone can manage your
  relays. If you lose it, nobody can add or remove people."
- **Keep your own phone locked.** It holds every person's name and file
  and the key to the hosting account.

## Getting one person started

1. Send them the page (`recipient-fa.md`) and the consent text
   (`consent-family-test.md`) in ‹messenger›. Wait for their yes.
2. Send the app the way `install-handover.md` says. One chat, your own
   account, the build code in the same chat.
3. **They install first and send you their address.** It starts with
   `daal1`. You cannot make their file before you have it. They find it
   under "No file yet? Send my address", or under Files → ⋯ → "My Daal
   address".
4. On the relay's page: "Add a person". Type a name for them. This name
   stays on your phone and in your backup. The relay itself knows each
   person only as a number such as `r17`
   (`cmd/daal-relay-mgmt/users.go:40-44`).
5. "Send their file": "Send with an app" into the same chat. The app says
   "Only {name}'s phone can open it." If files cannot be sent, "Copy as
   text" and paste it into the chat.
6. Write the relay's check words in the chat, or read them in a voice
   call inside the messenger. They compare them when their app asks "Is
   this file from …?". Do not make a "File for everyone" for family.
7. Ask them to do the battery step on their page. The app cannot do it
   for them.

## While it runs

- Agree on a check-in: ‹one short message a day› in the chat.
- The relay page's "Check now" tells you the relay answers **from where
  you are**. It cannot tell you whether it is blocked inside Iran. Nothing
  in the app can (item BLOCK-SEEN).
- What the relay keeps: each person's number and access keys, and with
  today's relay release a log of each connection with the person's
  internet address and the sites opened
  (`../threat-model/threat-model-v1.md`, 3.4). You cannot read that log.
  The hosting company could. Do not promise the family that nothing is
  kept.

## If you think the relay is blocked

**Do not wait for word from inside.** A person who is blocked may have no
way to tell you. Signs: a missed check-in, news of a new wave of blocking
or of a cut, or a message that Daal says "This network is blocking the
address of the server in your file."

1. On the relay's page, section "More protection": open "Protection
   details" at the bottom of that section. It is closed until you press
   it, and the switch is inside. There: "Switch to standby", then "Switch
   now". ("Do this when the relay's address is blocked. You get a code to
   send to people. Their apps are also told if this relay has a working
   update route.")
2. The app shows "The standby code": 26 letters and numbers. Later you
   find it again in the same place, under "Show the standby code". **Read
   the sentence under the code before you send it.** There are two, and
   they are not the same code:
   - "This code works only together with each person's own file, so it is
     useless to anyone else. You can send it by SMS, a phone call or any
     messenger." Then send it any way that still works.
   - "Send this code to the people on this relay." This sentence does
     not say how to send it, and it does not warn you. This code **is
     the new address itself**. Anyone who reads the message has the
     address. Send it only in the encrypted chat in ‹messenger›. By SMS
     or on a plain call it hands the new address to the operator before
     the family uses it. You get this form when you removed a person
     and the others did not get new files yet (see "When someone
     leaves" below), or when the relay has a "File for everyone".

   Under the first form there is a link "The code doesn't work for
   someone?". It shows the second form. The same rule goes for it:
   encrypted chat only.

   In their app the person chooses "Add my file", then "I was sent a
   code".
3. Read the result on your screen. If it says "People's apps were not
   told about the switch this time. Send everyone the code above.", the
   code is the only way they learn.
4. Turn "Standby address" on again for the next time. A relay that moved
   to its standby has none left until you rent another
   (`specs/optional-addons-v1.md`, section 2: "a new standby may be
   rented beside it").
5. Look at the relay's card on the Relays page. After a switch or an
   address change it may list an old address that "still answers and
   costs money". Leave it until the line under it says "The new address
   went out. You can give this one back.", then press "Give it back".
   While the line says anything else, the button is "Give it back
   anyway". Do not press that one: "Anyone still on it is cut off."

What the standby does not help against: a block of the whole hosting
company, a block of the cover name, or a cut of the international
internet. For the first two the next step is a new file from the second
relay. For the third there is nothing to do but wait.

If you guessed wrong and the first address was never blocked, little is
lost: by the spec the switch only signs the new address into the file and
publishes it, and the server's own first address keeps answering
(`specs/optional-addons-v1.md`, 3.1). Not yet seen on a real account.

## When someone leaves, or a phone is lost or taken

- In the person's ⋯: "Remove access". They "will not be able to connect
  any more: their file stops working."
- **Then give every other person on that relay a new file, the same
  day.** The others still connect with the file they have. But from the
  removal on, their phones can no longer read the notes that carry a new
  address, and the next standby code comes out in the form that is the
  address itself (step 2 above). The app offers this right after the
  removal: "Give the others new files", then "New files for everyone".
  You find the same action later in the ⋯ of the people list, or one
  person at a time with "Give a new file" in that person's ⋯.
- A person's old file stops working the moment their new one is made
  ("Their current files stop working, so send each person their new
  one."). So do this while the chat with each person works, and send
  each file at once. Do not leave it for the day of a block.
- You are done when, under "More protection", the row "Updates through
  GitHub" no longer shows "N people need a new file before their phone
  can read this note." (or "1 person needs a new file…"). "New files for
  everyone" ends with "Everyone has their new file. The standby code now
  works only with these files."
- If their phone was taken, treat the relay's address as known to whoever
  has the phone. Their own keys are closed by "Remove access". Think
  about moving the others to the second relay.
- If **your** phone is lost: restore the backup on a new phone with the
  12 words, then change the hosting key ("Enter a new hosting key").
  Changing the hosting key does not take the signing keys back. The lost
  phone "can still make connection files your family's phones trust, and
  can still connect through your relays. Daal cannot change that key
  yet." If the phone may be in someone's hands, set up a new relay from
  the new phone, give everyone a new file, compare the check words again,
  and delete the old relay.

## Names you must keep for 180 days

If you ever set up a refresh address (a bucket, a GitHub Pages
repository, a Google script) under "Keep files working", **keep that
name for 180 days after the last file that named it**, and never release
it for someone else to register. Phones keep asking a name that is in
their file for up to 180 days, even after you moved on. Whoever takes
over a released name learns which phones in Iran ask it, and can answer
with an old captured statement for up to 96 hours
(`specs/update-ladder-v2.md`, 6.2 and 6.3). The same care goes for the
GitHub account that holds the notes: do not delete it while any file
names it.

The app does not stop you. On removal it only says "Files you have
already handed out still name this address and will keep trying it."

A family relay set up by the recipe has no refresh address, only notes,
so today this costs nothing. It matters the day you add one.

## What not to do

- Do not send the app or a file any other way than the one agreed.
- Do not name the app on a plain phone call or by SMS. The standby code
  is the one thing made to travel that way, and only in its first form
  ("This code works only together with each person's own file…").
- Do not keep a list of who has a file outside the app.
- Do not use the family's relay as the test relay for the network test.
  "The test makes unusual connections to it."
- Do not delete and rebuild a relay to "refresh" it. A rebuild makes new
  keys and every person needs a new file.

## Where each claim was checked

| Claim | Read from |
|---|---|
| The order of the recipe and why | `docs/family-relay-recipe.md` (lane 2E, this wave) |
| The relay's name reaches the person's phone | `client-shell/tauri/daal-wizard/src/commands.rs:2569-2615`; `add.done.from`, `trust.title` |
| A person is added by name and address | `pub.person.add.name`, `pub.person.add.where` |
| The relay knows people by number only | `cmd/daal-relay-mgmt/users.go:40-44` |
| What the relay logs today | `publisher/deploy/relayconf/relayconf.go:233`; sing-box 1.13.12 source; threat model 3.4 |
| "Check now" runs from the publisher's phone only | `pub.health.check_now`, `pub.health.overall.working` ("Working, as far as this phone can tell."); item BLOCK-SEEN; `docs/blackout-tier-plan.md` ("Detection gap remains") |
| The switch is inside the closed "Protection details" fold | `client-ui/src/publisher/addons/AddonsSection.tsx:364-380`; `pub.addons.details` |
| The switch, the code and their words | `pub.addons.standby.switch.*`, `pub.addons.standby.key.*`, `standby.wrap.body`, `add.code.malformed` |
| The two forms of the code, and when the plain one is sent | `client-shell/tauri/daal-wizard/src/addon_standby.rs`, `code_to_send`; `specs/update-ladder-v2.md` ("`standby_key` is `salt ‖ ipv4`"); `docs/update-ladder-v2.md` ("the plain key over SMS hands the standby address to the operator"); `standby.wrap.body`, `pub.addons.standby.key.body`, `standby.wrap.fallback` |
| The kept old address and when to give it back | `client-ui/src/publisher/DestroyAddresses.tsx`; `pub.relays.kept.old`, `pub.relays.kept.safe`, `pub.relays.kept.give_back`, `pub.relays.kept.give_back_anyway`, `pub.relays.kept.anyway.body`; `docs/family-relay-recipe.md`, "When the relay is blocked" |
| A new standby can be rented after a switch | `specs/optional-addons-v1.md` section 2 |
| The switch does not turn the first address off | `specs/optional-addons-v1.md` 3.1 (read, not seen on a real account) |
| "Remove access" ends that person's file | `pub.people.relay_only.confirm.body`, `pub.people.state.removed` |
| A removal moves the relay to a new generation: the others' files no longer read the notes, and the code goes plain | `addon_standby.rs`, `load_update_state` (the generation moves when a holder of the current one is gone); `addon_notes.rs`, `secret` (notes are sealed under the current people secret only); `specs/update-ladder-v2.md`, "Removal"; `pub.addons.notes.behind` |
| The app offers new files for the others after a removal, and the old files stop at once | `client-ui/src/publisher/refile/refile.ts`, `RefileOffer.tsx`; `client-shell/tauri/daal-wizard/src/refile.rs`; `pub.refile.offer.title`, `pub.refile.menu`, `pub.refile.old_stop`, `pub.refile.all_sent`, `pub.people.replace`, `pub.people.replace.hint` |
| A restored backup does not take the signing keys back | `pub.restore.oldphone.body1` to `body3`, `pub.restore.oldphone.newkey`; threat model 4.3 |
| The 180 days and the 96 hours | `specs/update-ladder-v2.md` 6.2, 6.3 |
| The removal warning | `pub.fresh.remove.confirm` |
| A rebuild needs new files for everyone | `docs/phone-checklist.md`, lane 1B check 2, point 5 |
