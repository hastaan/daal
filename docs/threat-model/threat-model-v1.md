# Daal threat model, version 1

**Status: draft for the owner's first read (queue step 8). Not accepted yet.**
Written 2026-12-05 in wave 2 of the finishing plan, against the tree at
`676b630` plus the wave 2 working tree. Corrected 2026-12-08 in repair
round 1 of wave 2, after the review. It replaces
`threat-model-v1-skeleton.md`, which stays as history.

Every claim about the code names the file it was read from. Where this
paper and the code disagree, the code is right. Line numbers are from the
day of writing.

This paper describes the family test: Android only, one publisher abroad,
family members inside Iran, relays rented at Hetzner.

## Open questions for the owner

Answer these before the family test. Each one changes a sentence in this
paper, in the page the person reads, or in the consent text.

1. **Relay logs.** A relay built from relay-v1.6.0 or older (the pinned
   release until 2026-12-10) writes each phone's internet address and the
   name of each site it opens into the server's journal, with the
   person's number on the relay (section 3.4), until it is rebuilt.
   relay-v1.7.0, pinned since 2026-12-10, stops this (wave 3, RELAY-LOGS).
   Proposed rule: no family file
   points at a relay older than relay-v1.7.0, and the wave 3 gate ("the
   journal holds no client address") is seen green before any family file
   is made. Do you agree? The early reading of decision 7 would still run
   on a relay that logs. Is that acceptable for one short session on a
   throwaway relay?
2. **The Cloudflare way in.** On that route Cloudflare ends the outer
   encryption, so Cloudflare can see what the relay sees: the person's
   address and the names of the sites they open (section 3.5). The family
   recipe turns it on for every family relay, so the page and the consent
   text now name Cloudflare. Do you accept that? The sentence comes out
   only if the Cloudflare step leaves the recipe. What the censor sees of
   this route is in section 3.1.
3. **Readers at goproxy.cn and goproxy.io.** A phone that looks for an
   update note may ask these two hosts directly (section 3.1). One is run
   from China. Decision 12 waits for the measurement of queue step 5. Until
   it is settled this paper says the phone may ask them.
4. **The name of the relay.** The name the publisher types in "Name this
   relay" is shown on the person's phone ("From {name}") and is stored
   there. Proposed rule: a name that names no person, place or family.
   Agree?
5. **Check words and plain phone calls.** Decided 2026-12-17 by the
   owner: yes. The check words are written in the same encrypted chat, or
   read in a voice call inside that messenger, never on a plain phone call
   (decision 2). The app says so: "Check these words with them in the same
   chat app, by message or call." The family recipe and the pilot papers
   say the same.
6. **Always-on VPN.** Android has a setting "Block connections without
   VPN". The papers do not tell the person to turn it on: if Daal cannot
   connect, the phone then has no internet at all. Without it, traffic
   goes out directly whenever Daal is disconnected. Leave it out?
7. **The known limits of section 6.** They are stated as accepted for the
   family test. Please read that list as a decision, not as background.

## 1. Who is in the picture

- **The person**: a family member inside Iran with an Android phone.
- **The publisher**: a relative abroad. Rents the relay from a phone, adds
  people, sends each one a file.
- **The relay**: a small rented server abroad. The person's phone connects
  to it, and the relay passes the traffic on to the internet.
- **The file**: the signed connection file made for one person's phone.
  The app also calls its inside a pack.
- **The update ladder**: the places a phone asks for news when its relay
  is blocked: GitHub, the Go proxy through Google, DNS. Each place is a
  carrier. What the publisher writes there is a note.
- **The censor**: the filtering system inside Iran and the internet
  companies that must obey it.

## 2. What Daal is for, and what it is not for

Daal is for one thing: a family member inside Iran reaches the open
internet through a server their own relative controls, and keeps reaching
it when that server's address is blocked.

Daal encrypts the traffic between the phone and the relay. It tries to
make that traffic look like ordinary web browsing.

Daal does not hide that the phone talks to a server abroad. It does not
hide the app on the phone. It does not make the person anonymous to the
relay, to the hosting company or to the sites they visit after logging in.
It is not Tor.

The project runs no server of its own and collects nothing. There is no
telemetry, no analytics and no crash upload in the code
(`docs/security/project-security-principles.md`). A report leaves a phone
only when the person presses a button and picks an app to send it with.

## 3. Who can see what

### 3.1 The censor and the internet company inside Iran

**While Daal is connected** they can see:

- That the phone holds a long connection to one address abroad, at what
  times and with how much data. The address belongs to Hetzner in Germany
  (the app rents in one location, `fsn1`:
  `client-ui/src/publisher/PublisherWizard.tsx:299`).
- The start of the connection (the hello). What it looks like depends on
  the route (`docs/prober-audit.md`, run 2026-11-22):
  - *VLESS Reality, port 443.* The hello names a well-known website (the
    cover name). The address is not that website's address. A censor that
    compares the name with the owner of the address can tell. The hello
    also claims to be a current Chrome but lacks one part a current Chrome
    sends (finding H-1). This cannot be fixed in Daal's own code.
  - *WebSocket TLS and naive, ports 8445 and 8444.* The hello carries no
    site name at all (finding H-2), which is rare for a browser.
  - *Hysteria 2, UDP.* A QUIC flow to the relay. Each failed try is
    visible. Decision 9 turns it off by default for Iran in wave 3.
  - *The Cloudflare way in ("Hide behind Cloudflare").* The recipe turns
    it on for every family relay. The app tries it last, after every
    direct route and the standby (`specs/relaypack-v1.md`, "Hello
    order"), so it is the route a phone ends up on when the direct ones
    are blocked. The phone connects to an address of Cloudflare, not of Hetzner, and never
    asks DNS for the publisher's host name. The hello uses ECH
    (Encrypted Client Hello): the publisher's host name is hidden inside
    it, and the name that shows is the one Cloudflare uses for every ECH
    site (`cloudflare-ech.com`). The censor cannot read the host name.
    It can see that the hello uses ECH, and it can single out, slow or
    block every such hello to Cloudflare. If the first try fails, the
    app sends the same hello cut into pieces, then stops. Whether that
    second try gets past Iran's boxes is not known
    (`specs/optional-addons-v1.md` §8). A plain hello, which shows the
    publisher's own host name, is sent only when the signed plain
    fallback is on for that relay. It is off by default and no screen
    turns it on today
    (`client-shell/tauri/daal-wizard/src/addon_cdn.rs:1-27` and
    `CdnPlainFallbackInput`). That host name sits under the same domain
    the DNS note uses (`addon_notes.rs`, `dns_zone`). So with the
    fallback on, one domain would tie this route and the note questions
    below together. Nothing of this route was tried inside Iran.
- If the censor connects to the relay itself (a probe): nothing it gets
  back names Daal (finding S-0). But one address shows the same site name
  with two different certificates on two ports (finding S-1), and the
  WebSocket port answers like a bare proxy (finding S-2). That pattern is
  the same on every Daal relay today. Wave 3 (SITE-NAME, WS-FACE) is meant
  to remove S-1, S-2 and H-2. H-1 stays.

They cannot see: what is inside the connection, which sites are opened,
or the DNS questions. All traffic and DNS go into the tunnel: the VPN
takes every IPv4 and IPv6 route and sets its own DNS servers
(`client-shell/tauri/plugins/daal-platform/android/src/main/java/org/daal/desktop/vpn/DaalVpnService.kt:406-414`).

**While Daal is not connected** the phone is an ordinary phone: everything
goes out directly, as with any VPN that is off. The app has no setting of
its own that blocks traffic when it is disconnected. While it is
reconnecting it holds the tunnel, and the screen says "Other apps have no
internet until Daal reconnects or you stop."

**When Daal looks for a new address** (by itself after a route fails, or
when the person presses "Check for a new address" or
"Update test"), the phone asks the carriers directly, not through the
relay. The censor can see:

- Connections to `github.com`, `raw.githubusercontent.com`, jsDelivr,
  `proxy.golang.org` (direct and through `www.google.com`), and possibly
  `goproxy.cn` and `goproxy.io` (`specs/update-ladder-v2.md` §4.2; open
  question 3). These are hosts that developers use every day. The censor
  sees the host, not which repository was read.
- For the DNS carrier: six questions, sent to the name server the
  network gave the phone, for 13-character names (12 characters and a
  digit) under the publisher's own domain
  (`core/refresh/carrier_dns.go:1-12`; `specs/update-ladder-v2.md` §4.1,
  §4.2). The operator's name server
  sees those names. They are derived from a secret in the file and
  change every 7 days. Daal asks them in a walk of the ladder while it
  is not connected, also in the walk it starts by itself, unless an
  earlier place already gave it something newer
  (`core/refresh/ladder.go`, the rung order). It stops asking once a
  route is up (`carrier_dns.go:26-28`). Queue step 6 checks on a phone
  that no question holds the word "daal". The domain itself is whatever
  the publisher registered, so it must not name the family either. It
  is the same domain as the Cloudflare way in.
- A phone with no file imported asks nothing at all. Wave 1 removed the
  old lookups, and a test pins that a tick with no route makes no dial
  and no lookup. On a real phone this is still to be seen
  (`docs/phone-checklist.md`, walk step 1).

**During the network test** the phone must have every VPN off. It makes a
few short connections to the test relay and to a short list of names. The
consent screen in the app says so before the person starts, and says
"Your internet company can see the test." (`netTest.consent.seen` in
`client-shared/i18n/d2-extra.en.json`). The test makes unusual connections
to the test relay, which can get that address blocked. That is why the
app wants a separate test relay (`pub.testRelay.cost`).

**What a censor can do with this.** Block the relay's address or name.
Slow or cut whole kinds of traffic. Cut the international internet. Daal
has an answer to the first (section 4.5), a partial answer to the second
(several routes), and none to the third.

### 3.2 Someone who inspects the phone

This is a checkpoint, a border, an arrest, or a person at home.

**Without unlocking the phone**, while Daal is connected: the status bar
shows Android's VPN key, and a notification with the title "Daal" may show
on the lock screen (`.../android/src/main/res/values/strings.xml:13`, the
title is the same in every language).

**With the phone unlocked** (or with the person made to unlock it):

- The app is on the phone under its own name and icon. The app label is
  "Daal" and the package is `org.daal.desktop`
  (`client-shell/tauri/src-tauri/tauri.conf.json`). Android's own VPN
  settings list it too.
- **The app has no lock of its own, and no PIN screen.** Anyone can open
  it. The old PIN screen was a shell that nothing could turn on. It was
  removed in wave 2 (decision 22, item VAULT-shell: the file
  `client-ui/src/components/VaultUnlock.tsx` is gone, and
  `client-ui/src/App.tsx` says why). The only lock is the phone's screen
  lock.
- Inside the app they see: that a file is installed, the name the
  publisher gave the relay, which routes exist, which ones worked on this
  kind of network, when it was last connected, and the person's own Daal
  address.
- With tools that copy the app's private folder they get more: the relay's
  address and port, the person's own access keys, the publisher's public
  key, the names of the update carriers (the notes repository at GitHub,
  the publisher's DNS zone, any mirror address). The route store encrypts
  its secrets, but the key is a plain file in the same folder
  (`core/routestore/store.go:59`, `core/routestore/secrets.go:95-117`).
  So this encryption stops nobody who has the folder.
- History kept on the phone: one row per update try, in hour steps,
  for 72 hours at most (`core/routestore/subscriptions.go:170-190`). A
  hashed mark for each network the phone was on (`core/netmem`). On
  Android the Wi-Fi name is not read (the comment in the plugin's
  `AndroidManifest.xml`), so the mark cannot name a Wi-Fi network. I did
  not check whether the mobile operator's name goes into it.
- **The app does not record which sites were visited.** The engine on the
  phone logs warnings only (`core/engine/config.go:120`). I did not check
  whether any warning can name a site. The browser and the other apps on
  the phone keep their own history as always.
- Outside the app: the install file (APK) wherever the messenger saved it,
  the chat with the publisher (the address `daal1…`, the file, the build
  code, the check words), any network-test report that was saved, and any
  screenshot. Daal cannot delete these. The app no longer says so for
  the report: `netTest.send.copiesStay` was removed in CALM-TEXT
  (2026-12-09).
- The diagnostics report. "Export diagnostics" copies a report
  ("Report copied", `conn.export_copied`) that the person pastes
  into a message to the person helping them. Lane 2D found in this wave that it carries
  times finer than the hour: failures to the second and a rest time to
  the nanosecond (`docs/backlog-finish.md`, row DIAG-1-TIMES;
  `core/abi/abi.go`, `ExportDiagnostics`). A pasted report could be lined
  up with a network's or a relay's records by those times. Not fixed in
  this wave. The page for the person does not ask for this report.
- A file that was opened with Daal was kept in the app's staging folder
  until the next start. Wave 2 (UX-16, lane 2C) removes it after import.
  Not yet seen on a phone.

**What "Erase Daal from this phone" does.** It removes the app's keys,
files, staging folder and databases
(`client-shell/tauri/src-tauri/src/lib.rs`, `panic_wipe`, the seven steps
in its comment). It does not remove the app itself, the APK, the chat or
Android's VPN entry. Uninstalling the app removes the app and its private
data. It cannot be undone, and reinstalling gives a new address
(`recipient.address.footer`).

**What this means.** Having the app is itself the risk. Nothing in Daal
makes the app deniable. The person must be told this before they install.

### 3.3 The hosting company (Hetzner)

It knows the publisher: the account, how it is paid, and the internet
address the publisher's phone had when it set the relay up. That address
is written into the setup script the app hands over at creation
(`publisher/deploy/cloudinit/v2.yaml.tmpl:280-281`), and the script stays
stored at the company (`cmd/daal-relay-mgmt/singbox_cdn.go:36-39`).

It can see, on its own network: which addresses in Iran connect to the
server, when, and how much. It can see where the server connects onward.

It owns the machine. It can copy the disk or read the memory. The disk
holds every person's access keys on that relay and the journal of section
3.4. It answers to German and European law. This paper assumes it will
not hand anything to Iran, and that a court order in Germany is possible.

It can delete the server or close the account at any time, for any
reason. All family relays are at this one company (decision 8). A block
of the whole company's address ranges inside Iran ends every route and
the standby address together.

### 3.4 The relay itself

The relay is the exit: it must see each phone's internet address and the
address or name of each site that phone opens. It does not see inside
HTTPS connections.

**What it stores about people.**

- For each person: a short number such as `r17`, the time they were
  added, and that person's access keys
  (`cmd/daal-relay-mgmt/users.go:40-56`). The person's real name is not on
  the relay. It is only in the publisher's app.
- **A log line for each connection.** The relay's proxy runs with log
  level "info" (`publisher/deploy/relayconf/relayconf.go:233`,
  `cmd/daal-relay-mgmt/singbox_users.go:929`). In the pinned version,
  sing-box 1.13.12, that level writes "inbound connection from" with the
  phone's address (`common/listener/listener_tcp.go:108`) and, for each
  site, the person's number and the destination
  (`protocol/vless/inbound.go:181`; the same in
  `protocol/naive/inbound.go:203-204` and
  `protocol/hysteria2/inbound.go:157-161`). I read this in the pinned
  source. I did not run a relay to look at a real journal.
- The proxy runs as a system service
  (`publisher/deploy/cloudinit/v2.yaml.tmpl:172`), so these lines go to
  the system journal. The setup script sets no size or time limit for the
  journal. So today a relay keeps, for as long as the system's default
  allows: who (by number) connected from which address in Iran, when, and
  to which sites.

**Who can read it.** Not a stranger: SSH is switched off after setup and
the management port is closed to everyone but the publisher's key
(`v2.yaml.tmpl:422-427`, `docs/prober-audit.md` section 2). Not the
publisher either: the management service has no call that reads logs
(`cmd/daal-relay-mgmt/main.go:491-523`), and SSH is off. The hosting
company can, and so can anyone who breaks into the server.

**What is planned.** Wave 3, item RELAY-LOGS: lower the log level, cap the
journal, and a test that the journal holds no client address after a
connect. Released as relay-v1.7.0 on 2026-12-10. A relay in the field
cannot be upgraded. Only a relay built from relay-v1.7.0 or later gets
this. See open question 1.

### 3.5 The other companies

- **GitHub** (when "Updates through GitHub" is on). The publisher's app
  writes a note to a public repository in an account made for this. GitHub
  knows that account. It sees the address of every phone that reads the
  note. The note is sealed: its name and key come from a secret inside
  each person's file (`specs/update-ladder-v2.md` §4.1), so GitHub and a
  passer-by see random-looking bytes. But the repository is public and
  has the same shape for every publisher: a `go.mod` and numbered tags
  (`publisher/deploy/freshness/backends/gittag/repo.go`, `baseGoMod` and
  `EnsureRepo`). Anyone can list such repositories. The time of each
  write is visible. One write a week is filler, so a write outside the
  weekly one marks a change: a move, a new disguise or a switch to the
  standby (`gittag/publish.go`, `ReasonEpochWritten`). The watcher learns
  when, not who or where. Queue step 5 measures whether such a
  repository also shows up in Google's public index of Go modules.
- **Google** (when the Google channel or the Go proxy reader is used).
  Sees the phone's address asking a Google host.
- **Cloudflare, as DNS host** ("Updates through DNS"). Holds the
  publisher's domain. The note is six address records at a name derived
  from the same secret. Cloudflare sees the questions that reach it from
  name servers, not from phones.
- **Cloudflare, as the way in** ("Hide behind Cloudflare"). The phone
  connects to Cloudflare, and Cloudflare connects to the relay. Cloudflare
  ends the outer TLS. The route inside is VLESS over WebSocket
  (`cmd/daal-relay-mgmt/singbox_cdn.go:13-19`), and VLESS adds no
  encryption of its own. So Cloudflare can see what the relay sees: the
  phone's address, and the address or name of every site opened. It still
  cannot see inside HTTPS. See open question 2.
- **The messenger** that carries the APK, the address and the file. With
  end-to-end encryption the company cannot read them, but it knows who
  talks to whom and when. The chat on both phones holds everything.
- **Cloudflare's and Quad9's public DNS.** While connected, the phone's
  DNS questions are sent to 1.1.1.1 and 9.9.9.9 through the tunnel
  (`DaalVpnService.kt:411-412`). Those services see the questions coming
  from the relay's address, not from the phone's.

### 3.6 The publisher's phone

It is abroad, but it holds the most: each relay's signing key, the hosting
key that can delete the servers, every person's name as the publisher
typed it, and every person's file. The keys sit in the phone's protected
key store (`client-shell/tauri/daal-wizard/src/device_custody.rs`). The
backup holds all of it too, encrypted with 12 recovery words written on
paper (`pub.backup.has`, `pub.backup.words.body`).

Whoever has that phone unlocked can add themselves to the relay, remove
anyone, and read the list of names. Whoever has the backup file and the
12 words has the same.

## 4. Risk areas

For each area: what the code does today, what is open, and what the family
is told. The first ten are the areas the skeleton listed.

### 4.1 Route import and trust

**Today.** A file is accepted only if its signature matches the
publisher's key inside it (`bundle/go/bundle/sbp.go`, `VerifyBundle`). A
person's file is sealed to that phone's Daal address, so another phone
cannot open it (`specs/sbpx-envelope-v1.md`). The first file from a
publisher brings up "Is this file from {name}?" with check words made
from the publisher's key (`specs/fingerprint-rendering-v1.md`). Later
files and updates must carry the same key, or the app refuses them:
"It does not match the sender this phone trusts. Ask them in your chat." A file that
was changed so that it leads somewhere else is refused
(`add.err.reason.endpoint_mismatch`).

**Open.** The check words protect only if the person compares them, over
a way the attacker does not control. Wave 2 ships the real 2048-word lists
and one rule for the words in Go and Rust (WORDS-mismatch,
SWEEP-checkwords), and stops the app from ever showing made-up words
(H1). Both lists, English and Persian, are still candidates and need the
owner's approval (`bundle/go/publisher/wordlists/STATUS`, line 1;
backlog row WORDS-APPROVE). The Daal address
is not checked by anything: if someone swaps the address on its way out,
the publisher makes a file for the wrong phone. The channel of decision 2
is the only guard.

**Told to the family.** Compare the words the first time, in the known
chat or a voice call inside it, never on a plain phone call. Never accept
a file that did not come from the known chat.

### 4.2 The publisher is compromised, or loses the phone

**Today.** Only the publisher's phone can manage the relays. A lost phone
with no backup means nobody can add or remove a person (the relay page
then shows "Not backed up", `pub.backup.badge.never`). Wave 2 asks for the first backup as soon as a
relay is live (SD-3). A backup restored on a new phone brings everything
back (first tried on real phones in queue step 8).

**Open.** A publisher who is pressured, or whose unlocked phone is taken,
exposes the list of people and can be made to remove or add anyone.
Nothing in the design limits that.

**Told to the family.** The publisher page says: keep the screen lock on,
make the backup, keep the 12 words on paper and away from the phone.

### 4.3 Signing keys

There are three keys. None of them can be replaced today.

- **The publisher's signing key** (one per relay). Whoever holds it can
  sign files and updates that the family's phones accept for that relay.
  There is no way to change it (item PB-19; the app says, under
  "Details" of the restore notice, "A new access key does not stop the files. Only a new relay and new files do."). The way out is a new relay and a new file for
  every person, with the check words compared again.
- **The release key.** It signs the three programs a relay downloads at
  first boot. Its public half is compiled into every app. "Changing it
  orphans every artefact ever signed" (`tools/release/README.md:15-17`).
  Each download is also pinned in the app by its address and SHA-256
  (`publisher/deploy/cloudinit/artifacts.go`). I did not trace everything
  a stolen release key would allow. There is no plan to rotate it.
- **The APK key.** Android installs an update only if it is signed with
  the same key as the installed app. Whoever holds this key can make an
  "update" that installs over the real app and reads its data. If the key
  is lost, every person must uninstall, which gives them a new address and
  needs a new file (`recipient.address.footer`). Decision 1 keeps the
  present key, with two offline copies outside the project folder.

**Told to the family.** Nothing about keys. They are told: a new version
installs over the old one, and if Android refuses to install it, stop and
ask.

### 4.4 The update ladder is blocked (was: bootstrap-directory blocking)

**Today.** The old project-wide directory is retired (decision 25, wave
1). A phone learns of a moved relay from the update ladder: a note at
GitHub, readers of that note through Google and other hosts, and a small
note in DNS that carries only the standby address
(`specs/update-ladder-v2.md` §4). A file that names no carrier, or a file
made before the carriers were turned on, learns nothing by itself. That
is why the family recipe has a fixed order.

**Open.** In a total cut where GitHub and Google are both unreachable,
only the DNS note can still arrive, and only while name servers inside
still answer for foreign names. After that, the only way is a person
passing on 26 characters. Nothing of this has been tried from inside Iran.

**Told to the family.** If the internet to the outside is cut completely,
Daal does not work either.

### 4.5 The relay's address is blocked (was: emergency-route burn)

**Today.** The publisher can rent a standby address on the same server
and switch to it. The address is sealed inside each person's file and is
opened by a 26-character code, or by a note (`specs/optional-addons-v1.md`
§3). The publisher cannot see a block from abroad: the relay check runs
from outside Iran only (item BLOCK-SEEN).

The code has two forms, and they look alike
(`client-shell/tauri/daal-wizard/src/addon_standby.rs`, `code_to_send`):

- *Wrapped.* It works only together with a person's own current file
  (`standby.wrap.body`). Whoever reads the message learns nothing. This
  form can go by SMS or a plain call.
- *Plain.* It is the address itself: a salt and the IPv4 address
  (`specs/update-ladder-v2.md`, "`standby_key` is `salt ‖ ipv4`").
  Whoever reads the message has the standby address. Over SMS that is
  the operator (`docs/update-ladder-v2.md`: "the plain key over SMS hands
  the standby address to the operator").

The app sends the plain form when a "File for everyone" exists, when the
relay has no person, or when any person has no file of the relay's
current generation. The last case happens after every removal:
removing a person who held the current generation moves the relay to the
next one (`addon_standby.rs`, `load_update_state`;
`specs/update-ladder-v2.md`, "Removal"). Until each remaining person has
a new file, the code is plain, and those people's phones cannot read the
notes either, because notes are sealed under the new secret only
(`addon_notes.rs`, `secret`). The app offers "New files for everyone"
after a removal and shows "N people need a new file." on the update rows.

**Open.** Under a plain code the sheet says only
"Send this code to everyone" and "In Daal they choose “I was sent a code”."
(`pub.addons.standby.key.title`, `pub.addons.standby.key.where`); the
wrapped form adds "SMS or a call is fine." It does not warn that the
plain form is the address, and it does not name a channel. The pass over
all screen text (CALM-TEXT, 2026-12-09) did not add the caution; the
publisher page is the only guard. The standby is at the same
company and in the same data centre. It does not help against a block of
the company, or of the cover name. A rebuild of the relay makes new keys,
so every person needs a new file. A relay cannot be upgraded in place. A
second relay in another location comes in wave 5 (decision 8).

**Told to the family.** If Daal stops, try another network, press "Check
for a new address", and wait for a code or a new file. Do not pass the
code on. The publisher page says: on a suspected block, switch without
waiting for word from inside; read which form the code has before
sending it; and after every removal give the others new files the same
day.

### 4.6 Mirror names and notes repositories (was: subscription URL leakage)

**Today.** A file may name ordinary web addresses that serve the "newest
file" statement (mirrors: a bucket, a Pages repository, a Google script).
That list inside the file lives 180 days from the day the relay's file
was signed, and the phone keeps asking those addresses until then, even
after the publisher has moved to others
(`specs/update-ladder-v2.md` §6.2).

**The rule.** A publisher keeps every mirror name for 180 days after the
last file that named it, and never lets someone else register it. Whoever
takes over a released name learns which addresses in Iran ask it, and can
serve an old captured statement again for up to 96 hours. The same care
applies to the GitHub account that holds the notes: do not delete it or
let the name go while any file still names it. Family relays in the test
use no ordinary mirror, only notes, so for them the cost today is nil.

**Open.** The app does not enforce the rule. On removal it only asks
"Remove this update address?" (`pub.fresh.remove.confirm`); the
sentence that handed-out files keep trying the address was removed in
CALM-TEXT (2026-12-09). A sentence about the 180
days is proposed for that screen (hand-over note of lane 2F).

A "File for everyone" is one shared key that anyone can pass on. It is
not used in the family test.

### 4.7 The network test

**Today.** The test is offered only to a phone whose file comes from a
relay marked as a test relay (`netTest.refused.no_test_relay`). It runs
with every VPN off. Nothing leaves the phone by itself. "Send report"
makes a sealed file that only the publisher's report key opens
(`specs/sealed-report-v1.md`). The report holds no host name, address,
Wi-Fi name or operator name: every field is a fixed word, a bucket or the
person's own note (`bundle/go/fieldreport/report.go:13-14`, `:43-58`). The
time is the hour, not the minute. Wave 2 moves the redaction gate onto a
report built from a real store (DIAG-1).

**Open.** The person's own note is free text and can say anything. The
report can be made by anyone who has the file, so the publisher treats it
as a hint. The test has run on phones abroad only.

**Told to the family.** The consent screen in the app, and the consent
text: what the operator can see, and that not running it changes nothing.

### 4.8 What the phone keeps (local database)

Covered in 3.2. In short: the app keeps what it needs to connect, 72
hours of update history, and coarse marks of which route worked on which
kind of network. The secrets are encrypted with a key that lies beside
them. Read this as "not protected against someone who can copy the
folder". Android protects the folder from other apps on a phone that is
not rooted.

### 4.9 DNS, IPv6 and WebRTC leaks

**Today.** While connected, the VPN takes all IPv4 and IPv6 routes and
sets its own DNS servers (`DaalVpnService.kt:406-414`). Only Daal itself
is left outside the tunnel, so that it can reach the relay
(`DaalVpnService.kt:393-414`). While connected, Daal's own update checks
go through the tunnel or do not go at all
(`DaalVpnService.kt`, "REFRESH EGRESS").

**Open.** Not tested on a phone for this paper: whether IPv6 is carried or
dropped, what a browser's WebRTC shows, and what an app does that ignores
the system DNS. When Daal is off, everything is direct (open question 6).

### 4.10 How the app reaches people (was: Apple and Google distribution failure)

**Today.** The app is in no store. Decision 2: the first install comes
only as an attachment in an end-to-end encrypted chat from the owner's
own known account, with the build code in the same chat. A stock Android
phone cannot show a file's hash before installing, so the channel is the
check. Wave 2 builds one script that makes the APK and refuses to make a
wrong one (`tools/release/build-apk.sh`, lane 2A).

**Open.** A fake "Daal" from any other source is the worst case: it would
hold the person's traffic. Nothing on the phone can tell a fake from the
real app before the first install. After it, Android refuses an update
signed with another key. Play Protect may warn about, or later remove, an
app it does not know. The public download page must offer no APK (queue
step 3). iOS and desktop are not part of the test.

**Told to the family.** Install only the file that came in that one chat.

> **2026-12-17, owner decision.** The public download page will offer the
> APKs (and the Linux and, once a relay connect on Windows is recorded,
> the Windows files) of release v0.3.0, with their SHA-256
> (`landing/PLAN.md`). The reasoning above stands: a phone cannot show a
> hash before installing, so for the family the encrypted chat stays the
> check and the first way. The page's guides start from "the file from
> the person helping you", say Daal is in no store and that a Daal from
> any store, channel or other site is not this one, and say the hash on
> the page comes from the same GitHub as the file. "The public download
> page must offer no APK" above is replaced by this note.

### 4.11 Android's own backup

Until this wave nothing switched it off, so Android could copy the app's
private folder into the person's Google backup or onto a new phone (item
ANDROID-BACKUP). Wave 2 sets `allowBackup="false"` and data-extraction
rules that exclude everything, and the script fails if they are missing
(`tools/patch-android-manifest.sh`, lane 2A). Not yet seen on a phone:
queue step 7 checks with adb that nothing is backed up. Until that check
is done, treat the earlier test builds as backed up.

One effect to know: with backup off, a person who changes phones starts
from nothing. New address, new file.

### 4.12 Being seen to have the app

The name and icon are plain. Wave 2 removes Daal from the "share text"
menu of every app (decision 3, `tools/patch-android-manifest.sh`). It
stays in "open with" and in the share list for files of unknown type
(`application/octet-stream`), which includes Daal files
(`tools/patch-android-manifest.sh`, the VIEW and SEND filters). So
Daal's name still shows in other apps' menus for some ordinary files.
Screenshots and the recent-apps picture are blocked only on a few
publisher screens, such as the recovery words
(`.../vpn/SecureScreen.kt`, used by `BackupPage.tsx` and
`RestorePage.tsx`). So a picture of Daal's home screen can sit in the
recent-apps list of the person's phone.

## 5. Things that cannot change after the family installs

From the plan: the note format, the sealed Google container, the check
word lists, the per-relay site name, and the APK key. To these this paper
adds: the publisher's signing key of each relay (4.3) and the name of the
relay as stored on each phone (open question 4).

## 6. Known limits, stated as accepted for the family test

1. Having the app on the phone is visible and cannot be denied (3.2).
2. The app has no lock of its own (3.2).
3. A censor can tell a Daal connection from real browsing if it looks
   closely (3.1). How closely it looks is not known. No reading from
   inside Iran exists.
4. The relay sees each phone's address and the names of the sites it
   opens, and today it logs them (3.4, open question 1).
5. The hosting company can read the relay and can end it (3.3).
6. One hosting company for everything (3.3).
7. None of the three keys can be replaced (4.3).
8. The publisher cannot see a block from abroad (4.5).
9. In a total cut nothing automatic is dependable (4.4).
10. The engine cannot tell every kind of block apart, and makes no extra
    probes to find out (decision 18, item CEN-4).
11. On the Cloudflare way in, Cloudflare sees what the relay sees (3.5),
    and the censor can single out the hello (3.1).
12. The notes repository is public, and the time of a write shows when a
    publisher changed something (3.5). The operator's name server sees
    the note questions under the publisher's domain (3.1).
13. After a removal, and whenever a "File for everyone" exists, the
    standby code is the address itself and must not travel by SMS or a
    plain call (4.5). The app does not stop it.

## 7. What later waves are meant to change

Lane 6D rewrites this paper after wave 6 and lists what changed. Expected:

| Section | Change | Wave |
|---|---|---|
| 3.1 | Per-relay site name in the hello and on the certificate; the WebSocket port answers like a web server; Hysteria 2 off by default | 3 |
| 3.4 | Quiet relay log and a capped journal | 3 |
| 4.4 | The blackout sentence; the DNS-only path proven in the lab; notes written a week ahead | 4 |
| 4.5 | A second relay in another location | 5 |
| 4.7 | The carriers run and its own consent sentence | 4 |
| 4.2 | The hosting key of existing relays can be replaced | 5 |

## 8. What was not checked for this paper

- No phone was used. Every statement about what a phone shows is read
  from code or strings.
- No relay was run. The log statement in 3.4 is read from the pinned
  source.
- Nothing here was measured from inside Iran.
- The wave 2 changes named above (backup off, share menu, staging
  folder, word lists, no PIN screen) are built in this tree. None of
  them was seen on a phone yet. The backlog rows ANDROID-BACKUP, UX-16
  and WORDS-APPROVE in `docs/backlog-finish.md` say how far each was
  checked.
