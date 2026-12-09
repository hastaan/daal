# Study: a second direct TCP route on port 443 (or 80)

Written 2026-12-05 (finish plan wave 2, item PORT-443, decision 33). A
written study only; no code was changed. Read against the tree at
`676b630` and sing-box v1.13.12 (the version the relay ships, from the
Go module cache).

## The answer first

**Not small enough for wave 3.** Building it is a large relay change
(size L) with open questions that only a rig spike and a reading from
Iran can settle. Recommendation: do not put it in relay-v1.7.0. If wave
3's rig lane has room, it may run the spike below as a measurement only
(nothing shipped). Reopen the build after the first Iran session, and
only if that session shows REALITY stopped while 443/tcp stays open.

## The problem

Under the port whitelist Iran has used in crisis (only 53, 80 and 443
leave the network), a relay's direct routes on other ports are worth
nothing. Today, on the relay's own address:

| family | port | under a 53/80/443 whitelist |
|---|---|---|
| vless-reality | 443/tcp | passes |
| hysteria2 | 443/udp | passes only while UDP/443 is allowed (the 2025-26 posture is not); off by default in the Iran profile (decision 9) |
| naive | 8444/tcp | dropped |
| websocket-tls | 8445/tcp | dropped |
| shadowsocks | 8446/tcp | dropped |
| anytls | 8447/tcp | dropped |
| tuic | 8443/udp | dropped |

Source: `publisher/deploy/relayports/relayports.go` (`declaredFor`); the
rig scenario `test-rigs/worldbox/scenarios/port-whitelist.json` expects
exactly this (`"*": "blocked"`, vless-reality and hysteria2 pass).

So a block aimed at REALITY alone leaves no direct TCP route. Two routes
are not affected and should be counted before anything is built:

- **The Cloudflare way in** (add-on 2). The phone dials a Cloudflare
  edge on 443/tcp; Cloudflare dials the relay on 8448, a port open only
  to Cloudflare's ranges (`relayports.go`, `CDNOrigin`). Under a port
  whitelist this passes as long as Cloudflare itself is reachable. The
  family recipe (`docs/family-relay-recipe.md`) turns it on for every
  family relay.
- **The standby address and the update notes**, which move a person to
  a new address but do not change which families work there.

What is missing is a second route on 443/tcp to the relay's own address
that does not depend on REALITY or on Cloudflare.

## Option A: a TLS family on port 80

Put naive, websocket-tls or anytls on 80/tcp instead of its 844x port.

- Simple on the relay: one number in `relayports.go`, the firewall list
  follows.
- But TLS on port 80 is rare on the wire. A censor that whitelists by
  protocol, not only by port (the rig's `protocol-whitelist.json`
  models this), drops TLS on 80 at once. A port-only whitelister lets it
  pass.
- Plain (no TLS) WebSocket on 80 would pass a protocol check, but VLESS
  has no encryption of its own: the header would show the account id
  and each destination in clear text. Not acceptable.
- Port 80 is also the port a certificate authority checks for
  certificate renewal (wave 3, CERT-90D, if it uses the HTTP check).
  Sharing it needs care.

Verdict: cheap to build, weak against the censor it is meant for. Only
worth it if an Iran reading shows a port-only whitelist with TLS on 80
passing.

## Option B: share 443/tcp with a name-reading splitter

Today sing-box's REALITY inbound (`vless-in`) owns 443/tcp, and sing-box
refuses a second listener on a port. REALITY's own fallback sends a
hello that fails its check to the cover HOST, not to a local listener,
so it cannot carry a second Daal service (the anytls comment in
`relayports.go` says the same).

The way that does work with sing-box v1.13.12:

1. A `direct` inbound listens on 443/tcp.
2. A route rule on that inbound sniffs the TLS hello (rule action
   `sniff`, `option/rule_action.go`).
3. A hello naming the relay's own site name (wave 3, SITE-NAME) is
   routed to a local naive or anytls listener on loopback (rule action
   `route` with `override_address` / `override_port`,
   `option/rule_action.go`, `RawRouteOptionsActionOptions`).
4. Every other hello goes to the REALITY inbound, moved to loopback,
   which behaves as today (cover site for strangers).

What it touches:

| where | change |
|---|---|
| `publisher/deploy/relayconf/relayconf.go` | the base config: `vless-in` moves to loopback; the `direct` inbound and the two route rules are added |
| `cmd/daal-relay-mgmt/` (`singbox_users.go`, `singbox_anytls.go`, `main.go`, the CDN and shadowsocks files that rewrite inbounds) | every config rewrite must keep the splitter and the loopback ports. The daemon picks inbounds by tag, not by position (`main.go`, "SINGLE-INDEX RULE"), so an added inbound does not break that |
| `publisher/deploy/relayports/relayports.go` | a family gets a public port and a separate local port; the collision test must cover both |
| `publisher/deploy/relaypack/client_outbound.go` and the binder | the moved family's route says 443 and must carry the site name |
| `publisher/deploy/cloudinit/v2.yaml.tmpl` | firewall: 844x can close for that family |
| `test-rigs/worldbox/` | the two whitelist worlds must expect the moved family to pass; an active-probe world must show a stranger still gets the cover site |
| release | a relay release and fresh relays for every person (a relay cannot be upgraded) |

Open questions, each one a reason it is not small:

- **Split hellos.** The phone's connect ladder cuts the hello into
  pieces when the first try is reset (`core/abi/connect_ladder.go`; the
  `sni-cut` and `tlsrec-sni` variants). Whether sing-box's sniffer reads
  a name spread over several records or segments is not known. If it
  does not, a cut hello falls through to REALITY and the naive route
  fails exactly on the networks that need cutting.
- **What a prober learns.** Today a prober on 443 always meets REALITY.
  With the splitter, a prober that sends the relay's own name meets a
  naive or anytls server on 443. Wave 3 already puts that name in the
  certificate on the other ports (SITE-NAME), so the name is not
  secret, but 443 would now answer two ways depending on the name. The
  prober rig world must measure this before anyone relies on it.
- **The REALITY inbound sees every client as loopback.** Anything that
  reads the client address there (limits, the logs wave 3 quiets) sees
  127.0.0.1. Probably harmless; not checked.
- **A wait before REALITY.** The sniffer waits for the hello before
  routing. Small, but it changes REALITY's timing, which a censor can
  fingerprint.
- **No reading from Iran** says REALITY is the thing being stopped while
  443 stays open. The first session (queue step 19) can tell.

Size: L (it was M only as a spike). It lands in the relay release, so a
fault found after relay-v1.7.0 costs a relay-v1.7.1 and new files for
everyone.

## The spike, if wave 3 has room

Agent work in the rig, with the tree's daemon (`--mgmt=tree`), nothing
shipped:

1. A config with the `direct` splitter on 443 and anytls on loopback.
2. The port-whitelist and protocol-whitelist worlds: anytls on 443
   should pass in both.
3. The same with each hello-cutting variant of the connect ladder.
4. The prober world: a stranger's hello with the cover name still gets
   the cover site; record what a hello with the relay's name gets.

If step 3 fails, Option B is not worth building until the sniffer is
fixed upstream. If all four pass, the build is still a relay release and
should wait for the first Iran session.
