#!/usr/bin/env bash
# e2e — the whole worldbox matrix from one command: every family, every
# censor scenario, every publisher-side operation, one report, one exit
# status. `./daal e2e` calls this.
#
#   ./e2e.sh                 quick. What the pre-push hook runs.
#   ./e2e.sh full            everything.
#   ./e2e.sh full -j 4       worlds at a time (default: see "Worlds at a time")
#   ./e2e.sh --plan full     print the worlds a mode runs, and stop
#   ./e2e.sh quick --only clean,sni-rst      just these worlds of the plan
#
# How long a run takes depends on how many worlds run at a time. On the
# 16-core, 14 GB laptop at 2 worlds (the default there), quick takes
# about 4 minutes and full about 35 minutes, plus the build (full: 44
# worlds in 1993 s on 2026-12-05). The two update-ladder worlds add about
# 300 s to addons and to full (ladder ~235 s, ladder-dns ~65 s alone), so
# about 2.5 minutes at 2 worlds at a time.
#
# Worlds at a time. Each world runs a real engine, sing-box and Cronet, so
# memory runs out before the cores do (a 14 GB laptop froze under parallel
# load). The default is the smaller of two numbers: half the cores (at
# most 8), and one world per 6 GB of memory (MemTotal in /proc/meminfo).
# Never less than 1. On a 16-core, 14 GB laptop that is 2.
#   WB_JOBS=N ./e2e.sh full  sets the number from the environment
#   -j N                     sets it on the command line; beats WB_JOBS
# --plan prints the number on stderr, so the plan on stdout stays clean.
#
# quick   no censor × all 7 families (tree daemon) with a live route switch
#         (TCP family ↔ QUIC family), revoke, L1 rotation, mgmt-auth and
#         tamper; the automatic connect (the one button: pick, try two at
#         a time, move on, remember, measure, explain, fall over) on a
#         default relay's four routes; the desktop engine's proxy mode
#         (desktop: no TUN, a loopback proxy, three families, the one
#         button); the pinned RELEASE artefacts × the default
#         families; and every censor scenario × one TCP and one QUIC family.
# full    every censor scenario × all 7 families; the whole lifecycle
#         (recipients, revoke, L1, L2, L3, freshness, mgmt-auth, capability
#         honesty, tamper, wrong credentials, repeated relay restarts) on the
#         tree daemon and again (bar the restarts) on
#         the pinned release artefacts; rotation under a censor; a live
#         route switch between every ordered pair of families; the
#         automatic connect on all 7 families' routes and under the
#         scenarios where nothing, or only QUIC, is stopped, and what it
#         does on its own clock (grade a slow route, move for speed and
#         hold, per-network memory, network_down on the host's word); and the
#         pinned artefacts × all 7 families (FINDINGS F-002, kept visible);
#         and a relay provisioned with two opt-in families only (FAM-4);
#         test mode's report delivery to the lab's report inbox
#         (report-drop: through the tunnel, direct, the recovery slot,
#         and the guards on direct dials);
#         the previous release's box managed by this tree's helper, with
#         and without a site name (previous.*, previous.oldtemplate.*);
#         and the add-on worlds below.
# addons  the publisher add-ons (docs/optional-addons-plan.md): standby
#         address (rent, sign sealed, switch under a connected phone, no
#         key → no dial, typed key, open variant, stale address), the CDN
#         front (provisioning against the lab's Cloudflare, every cdn-*
#         censor) and the Google channel (Path A/B, every refresh-google-*
#         censor) on the tree daemon; then the standby ops and one cdn-*
#         world again on the PINNED release box (standby.pinned,
#         cdn-sni-block-ech.pinned). Also the update ladder's two
#         worlds: ladder (rungs 1, 2 and 4, the wave gate) and ladder-dns
#         (rung 3). Parts that wait on engine code still landing report
#         SKIPPED "WAITS ON <lane> <item>" (driver/addons_net.go).
#
# Each world is one ./run.sh (own namespaces, own evidence directory under
# out/). A world is rootless and hermetic; several run side by side.
#
# Exit status:
#    0  every world ran and nothing is red that an open finding
#       (known-findings.json → FINDINGS.md) does not explain
#    1  an unexpected red check, or a known finding that did not reproduce
#    2  a world did not run (run.sh died, or recorded nothing to judge):
#       the rig is broken, not Daal. A world stopped early by a red check
#       of its own is NOT this: it is judged, and exits 1
#   77  SKIPPED — this machine cannot host the rig. Not a pass.
set -uo pipefail
RIG="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

mode=quick; jobs=""; only=""; plan_only=""
while (($#)); do
  case "$1" in
    quick|full|addons) mode="$1" ;;
    -j) jobs="$2"; shift ;;
    --only) only="$2"; shift ;;
    --plan) plan_only=1 ;;
    -h|--help) sed -n '2,/^set /{/^#/p}' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;   # the whole header, however long
    *) echo "e2e: unknown argument $1 (see --help)" >&2; exit 2 ;;
  esac
  shift
done
# Worlds at a time: -j, then WB_JOBS, then the default (see the header).
jobs_from="-j"
if [[ -z "$jobs" && -n "${WB_JOBS:-}" ]]; then jobs="$WB_JOBS"; jobs_from="WB_JOBS"; fi
if [[ -n "$jobs" ]]; then
  [[ "$jobs" =~ ^[1-9][0-9]*$ ]] || { echo "e2e: $jobs_from wants a whole number of worlds, at least 1 (got '$jobs')" >&2; exit 2; }
  jobs_why="set by $jobs_from"
else
  core_jobs=$(( $(nproc) / 2 )); (( core_jobs > 8 )) && core_jobs=8; (( core_jobs < 1 )) && core_jobs=1
  mem_kb=$(awk '/^MemTotal:/ {print $2; exit}' /proc/meminfo 2>/dev/null)
  if [[ "$mem_kb" =~ ^[0-9]+$ ]]; then
    mem_jobs=$(( mem_kb / (6 * 1024 * 1024) )); (( mem_jobs < 1 )) && mem_jobs=1
    jobs=$(( mem_jobs < core_jobs ? mem_jobs : core_jobs ))
    jobs_why="default: cores allow $core_jobs, memory ($(( mem_kb / 1024 / 1024 )) GB, one world per 6 GB) allows $mem_jobs"
  else
    # No /proc/meminfo: assume the smallest machine rather than the largest.
    jobs=1
    jobs_why="default: memory unknown, so 1"
  fi
fi

# ---- the plan: label <TAB> run.sh arguments ------------------------------
# The longest worlds first, so the short ones fill in around them.
# The add-on scenarios (cdn-*, refresh-google-*) are about the CDN route
# and the Google channel, which only their ops exercise: they are not in
# the generic loop below but in the add-on worlds (addons, and full).
scenarios=(); addon_scenarios=()
for f in "$RIG"/scenarios/*.json; do
  s="$(basename "$f" .json)"
  case "$s" in clean) ;; cdn-*|refresh-google-*) addon_scenarios+=("$s") ;; *) scenarios+=("$s") ;; esac
done
addon_worlds() { # [family…] for the scenario worlds; none = every family (full)
  local fams="$*"
  plan+=("standby"$'\t'"--mgmt=tree --ops standby,standby-promote,standby-sealed,standby-open,standby-stale clean vless-reality hysteria2")   # add-on 1: rent, sign sealed, switch under a connected phone (freshness), no key → no dial, typed key, open-mode variant, stale address to a stranger
  plan+=("standby-google"$'\t'"--mgmt=tree --ops standby-google clean vless-reality")   # add-on 1 + 3: the switch and the key through the Google channel with the ordinary mirrors cut
  plan+=("cdn-provision"$'\t'"--mgmt=tree --ops cdn-provision clean vless-reality")   # add-on 2, publisher side: token verdicts, rollback, zone state, firewall, ECH config, posture, front test, removal
  plan+=("google-channel"$'\t'"--mgmt=tree --ops google-channel clean vless-reality")   # add-on 3, publisher side: Path A (API off, half-way failure, resume), update through the front, refusals, Path B
  plan+=("ladder"$'\t'"--mgmt=tree --ops ladder clean vless-reality")   # the update ladder's gate (LAD-8), here so every gate that runs addons runs it: a relay with no mirror moves address; the helper writes a sealed note to GitHub; a phone finds it, checks it, applies it, connects at the new address. Same pack = no change; wrong audience, week, name and pack refused; walk order and budget; nothing while a route is up; "connect with this file" (scope)
  plan+=("ladder-dns"$'\t'"--mgmt=tree --ops ladder-dns clean vless-reality")   # rung 3 of the update ladder (2E-DNS): note-dns writes the sealed standby key into the zone through the API; a phone with its primary dead asks the network's resolver (profiles: recurses / does not recurse abroad / a public one it must not keep) and connects on the standby
  for s in "${addon_scenarios[@]}"; do
    case "$s" in
      cdn-*) plan+=("$s"$'\t'"--mgmt=tree --ops cdn $s${fams:+ $fams}") ;;   # the CDN route under this censor (scenario's cdn.expect)
      refresh-google-*) plan+=("$s"$'\t'"--mgmt=tree --ops google-refresh $s${fams:+ $fams}") ;;   # the walk through the Google front under this censor (google_expect)
    esac
  done
  # The add-ons on the PINNED box (no --mgmt=tree: the box downloads the
  # release this tree pins from the lab mirror, as a real relay does). The
  # box side of both add-ons is the release's daal-relay-mgmt — the standby
  # bound with `scope link`, the door at POST /cdn — so the tree daemon
  # above cannot speak for what people's relays actually run.
  plan+=("standby.pinned"$'\t'"--ops standby,standby-promote,standby-sealed,standby-open,standby-stale clean vless-reality hysteria2")   # add-on 1 on the released relay
  plan+=("cdn-sni-block-ech.pinned"$'\t'"--ops cdn cdn-sni-block-ech${fams:+ $fams}")   # add-on 2 on the released relay: the door, the route through the edge with ECH, one censor
}
plan=()
# The PREVIOUS release (rule 8 of wave 3): relays built from it stay in
# the field until their publisher rebuilds them, and this tree's helper
# and app must keep managing, health-checking, rotating and connecting
# to them. run.sh --mgmt=previous:<dir> builds the box from <dir>'s
# programs, signed with the real release key, then manages it with this
# tree's helper. Until the pin moves past it, this is the same release as
# the pinned worlds above. WB_PREVIOUS_DIR names another folder. A
# missing folder makes these worlds SKIPPED (exit 77), never green.
#
# The previous.* worlds are set up by this tree's helper, which draws a
# site name: a relay set up before the pin moves. The relays in the
# field today were set up before wave 3, with no site name (the old
# first-boot template, a certificate naming the address and the cover
# host): the previous.oldtemplate.* worlds (run.sh --old-template,
# driver/old_template.go) are those.
previous_worlds() {
  local prev="${WB_PREVIOUS_DIR:-$(cd "$RIG/../.." && pwd)/dist-release/relay-v1.7.0}"
  plan+=("previous.lifecycle"$'\t'"--mgmt=previous:$prev --ops release,lifecycle clean @default")   # an old relay: the release it states (none), then recipients, revoke and the rotation rungs L1, L3, L2 by this tree's helper
  plan+=("previous.standby"$'\t'"--mgmt=previous:$prev --ops standby,standby-promote clean vless-reality hysteria2")   # an old relay: rent a standby, switch to it under a connected phone
  plan+=("previous.hello"$'\t'"--mgmt=previous:$prev --ops hello clean websocket-tls anytls hysteria2 tuic")   # an old relay: both hello forms on every pinned family
  plan+=("previous.oldtemplate.lifecycle"$'\t'"--mgmt=previous:$prev --old-template --ops release,lifecycle clean @default")   # a relay as it is in the field today (no site name): recipients, revoke, L1, L3, L2 by this tree's helper
  plan+=("previous.oldtemplate.standby"$'\t'"--mgmt=previous:$prev --old-template --ops standby,standby-promote clean vless-reality hysteria2")   # the same relay: rent a standby, switch to it under a connected phone
  plan+=("previous.oldtemplate.l2"$'\t'"--mgmt=previous:$prev --old-template --ops l2,l3,hello,prober clean @default")   # the same relay: the cover host moves, then the address (naive follows the cover host); the hello switch changes nothing; a stranger sees the cover-named certificate
}
if [[ "$mode" == addons ]]; then
  addon_worlds vless-reality hysteria2
elif [[ "$mode" == quick ]]; then
  plan+=("auto"$'\t'"--mgmt=tree --ops auto clean vless-reality hysteria2")   # the one button, on the four routes a default relay serves: ~70 s, the longest world of this mode, so it is its own and first
  plan+=("clean"$'\t'"--mgmt=tree --ops switch,revoke,l1,mgmtauth,tamper clean")   # switch first: it uses r1's pack as minted
  plan+=("release"$'\t'"--ops revoke,mgmtauth clean @default")
  plan+=("gate.moves"$'\t'"--mgmt=tree --ops release,standby-promote,l3,renew,reboot,journal clean vless-reality websocket-tls")   # wave 3 gate lines: the tree daemon states relay_release "tree" (the switch every new behaviour is keyed on); phones follow a switch to the standby and an address move on the same server (hello on); a short-life certificate is renewed by itself; a rebooted box brings its standby back; the journal holds no client address after a connect
  plan+=("desktop"$'\t'"--mgmt=tree --ops proxy,proxy-auto clean vless-reality websocket-tls naive")   # the desktop engine's way in (specs/desktop-proxy-mode-v1.md): no TUN, a loopback HTTP/SOCKS proxy; fetches by name through CONNECT, SOCKS5 and absolute form, what it must refuse, and the one button with its fall-over
  for s in "${scenarios[@]}"; do plan+=("$s"$'\t'"--mgmt=tree $s vless-reality hysteria2"); done
else
  plan+=("release.lifecycle"$'\t'"--ops lifecycle,tamper,wrongcreds clean @default")
  plan+=("clean.rotation"$'\t'"--mgmt=tree --ops l1,l2,l3,freshness,caps clean")   # l2 THEN l3: the cover host moves, then the address (naive, FINDINGS LC-3); the other order runs under udp-blackhole and in release.lifecycle
  plan+=("clean.recipients"$'\t'"--mgmt=tree --ops recipients,revoke,wrongcreds,tamper,mgmtauth,restarts clean")
  plan+=("clean.switch"$'\t'"--mgmt=tree --ops switch,switch-all clean")   # one phone, many routes: every ordered pair of families (FINDINGS SW-0, SW-1, SW-2)
  plan+=("clean.auto"$'\t'"--mgmt=tree --ops auto clean")   # the one button: pick, try, move on, remember, explain, fall over
  plan+=("blocked-while-connected"$'\t'"--mgmt=tree --ops blocked-while-connected clean vless-reality hysteria2")   # blackout plan C0: the relay's address is null-routed UNDER a connected phone; the engine finds the publisher's new address by itself (one direct walk with the instance stopped) and reconnects; a phone that cannot see the mirrors says so
  plan+=("report-drop"$'\t'"--mgmt=tree --ops report-drop,report-drop-blackout clean vless-reality")   # test mode's report delivery (specs/field-test-v1.md §5-§7): a tester's phone uploads through the tunnel while connected, direct through the Google front with no route, and in the recovery window's one slot when failed-but-running; the publisher pulls, joins, opens and acks from the lab's report inbox (Drop.gs)
  plan+=("report-drop-guard"$'\t'"--mgmt=tree --ops report-drop-guard clean vless-reality")   # the guards on test mode's uploads: no direct dial to Google while a route is active and not carrying, none at all in lifeline-strict, each with a control that the same watch sees a delivery. A world of its own: with its two 100 s watches the three ops in one world took 10 of its 15 minutes on an idle laptop, and ran out of them when anything was slow
  plan+=("desktop"$'\t'"--mgmt=tree --ops proxy,proxy-auto clean vless-reality websocket-tls naive")   # the desktop engine's way in (specs/desktop-proxy-mode-v1.md), as in quick
  plan+=("desktop.sni-drop"$'\t'"--mgmt=tree --ops proxy-auto sni-drop vless-reality websocket-tls naive")   # the desktop's one button where the censor swallows the REALITY hello: it moves on (or cuts the hello) and the proxy carries
  plan+=("auto-deep"$'\t'"--mgmt=tree --ops auto-deep clean vless-reality hysteria2")   # …and what it does on its own clock or at the cost of a whole failed pass: grade a slow route, move off one for speed and hold, stay put on a metered network, keep each network's memory apart, say network_down when the host says so, leave nothing of a side instance behind
  plan+=("spare-names"$'\t'"--mgmt=tree --ops auto sni-rst-site websocket-tls anytls")   # the pack's spare names: both routes are stopped under the relay's own site name, and the one button finds a name that passes
  for s in "${scenarios[@]}"; do
    if [[ "$s" == udp-blackhole ]]; then
      plan+=("$s"$'\t'"--mgmt=tree --ops recipients,l1,l3,l2,caps $s")   # rotation under a censor
    elif [[ "$s" == relay-ip-block || "$s" == total-blackout || "$s" == quic-drop ]]; then
      plan+=("$s"$'\t'"--mgmt=tree --ops auto $s")   # the one button where nothing can carry (and the verdict it must give), and where only the QUIC routes are stopped
    elif [[ "$s" == sni-rst-stateless || "$s" == sni-rst-first-two ]]; then
      plan+=("$s"$'\t'"--mgmt=tree --ops desync $s")   # the engine's own ClientHello split (core/desync) against a box that reads one / two packets: which presets slip through, and that the split is on the wire
    else
      plan+=("$s"$'\t'"--mgmt=tree $s")
    fi
  done
  addon_worlds
  plan+=("release.all-families"$'\t'"clean")
  plan+=("clean.prober"$'\t'"--mgmt=tree --ops prober clean vless-reality websocket-tls hysteria2 tuic")   # W1-E, docs/prober-audit.md: the engine's ClientHello and its JA4 against Chrome's, and what a stranger's handshake to every relay port shows, 443/udp and tuic's port included (PROBER-QUIC); on a relay with a site name no port but 443/tcp shows the cover host (wave 3 SITE-NAME)
  plan+=("prober.pinned"$'\t'"--ops prober clean @default")   # PROBER-5: the same stranger's look at the PINNED release box (its own daemons, the tree's first-boot file)
  plan+=("hello"$'\t'"--mgmt=tree --ops hello clean websocket-tls anytls hysteria2 tuic")   # wave 3 NAME-HELLO: every pinned family connects with the hello switch on (the site name in the hello, read at the censor) and off (no name), then on again
  plan+=("hello.pinned"$'\t'"--ops hello clean websocket-tls anytls hysteria2 tuic")   # the same switch on the PINNED release programs (relay-v1.7.0 since 2026-12-10; until then relay-v1.6.0, as on a relay this tree's helper set up before the pin moved), every pinned family (the pinned management program serves the opt-in ones, PinnedMgmtServesOptInFamilies): the site-name hello still connects
  plan+=("journal"$'\t'"--mgmt=tree --ops journal clean vless-reality websocket-tls hysteria2")   # wave 3 RELAY-LOGS (design 7.2): after real connects the box's logs hold no client address and no destination; sing-box logs at fatal; journald keeps nothing on disk
  plan+=("journal.pinned"$'\t'"--ops journal clean @default")   # the same look at the PINNED release box
  plan+=("renew"$'\t'"--mgmt=tree --ops release,renew,prober clean naive websocket-tls hysteria2 anytls")   # CERT-90D (design 7.4): with the daemon's test seam the certificate lives two minutes and is renewed twice by itself; same key and name; r1's file still connects on every TLS family. `release`: the tree daemon must state "tree". `prober` after the renewals: what a stranger sees on every port, the cover host on 443/tcp only
  plan+=("renew.pinned"$'\t'"--ops renew clean @default")   # the same on the PINNED release box: judged when the pin is relay-v1.7.0 or later, recorded while it is relay-v1.6.0 (whose daemon renews nothing)
  plan+=("reboot"$'\t'"--mgmt=tree --ops reboot,l3-fail clean vless-reality websocket-tls")   # RIG-REBOOT (design 7.7): the daemon restarts and the provider reboots the box; the bound standby comes back, the certificate stays, a used address token stays used; then an address move whose probe fails is undone
  plan+=("reboot.pinned"$'\t'"--ops reboot clean vless-reality")   # the same on the PINNED release box (its standby boot unit; its used tokens are judged from relay-v1.7.0 on: relay-v1.6.0 keeps them in memory)
  if [[ -n "${WB_STAGED_DIR:-}" ]]; then
    # A staged release (built and signed, not uploaded), when one is named:
    # WB_STAGED_DIR and WB_STAGED_PUBKEY (see run.sh). Design 3.14 / 7.5.
    plan+=("release.next"$'\t'"--mgmt=staged:$WB_STAGED_DIR --ops release,prober,hello,renew,reboot,journal clean @default")
  fi
  plan+=("rotation.anytls"$'\t'"--mgmt=tree --ops l2 clean anytls websocket-tls")   # wave 3 (design 3.6): a cover move ("Change the disguise") draws a new AnyTLS padding scheme; r1's file from before it still connects on anytls, and the new one too
  previous_worlds
  plan+=("certanchor"$'\t'"--ops certanchor clean vless-reality")   # CERT-ANCHOR (design 3.4/7.1): which held certificate Cronet accepts once the relay renews; the controls must refuse
  plan+=("narrow-relay"$'\t'"--mgmt=tree --relay-families=shadowsocks,anytls clean shadowsocks anytls")   # FINDINGS FAM-4
fi
if [[ -n "$only" ]]; then
  kept=()
  for p in "${plan[@]}"; do [[ ",$only," == *",${p%%$'\t'*},"* ]] && kept+=("$p"); done
  plan=("${kept[@]}")
  (( ${#plan[@]} )) || { echo "e2e: --only $only matches no world of the $mode plan (see --plan)" >&2; exit 2; }
fi
if [[ -n "$plan_only" ]]; then
  echo "e2e: $mode — ${#plan[@]} worlds, $jobs at a time ($jobs_why)" >&2
  printf '%s\n' "${plan[@]}"; exit 0
fi

# ---- can this machine host it at all? ------------------------------------
"$RIG/run.sh" --preflight >/dev/null || exit $?

# ---- one build, shared by every world ------------------------------------
# Under a lock: a second e2e.sh (the pre-push hook, while somebody is
# running the full matrix) must not relink a directory mid-build. Running
# worlds are not disturbed by a rebuild: every file is replaced by rename.
export WB_BIN="${WB_BIN:-$RIG/out/.e2e-bin}"
mkdir -p "$WB_BIN"
t_start=$(date +%s)
flock "$WB_BIN/.lock" "$RIG/run.sh" --mgmt=tree --build-only >&2 || { echo "e2e: build failed" >&2; exit 2; }
export WB_NO_BUILD=1
# Worlds run side by side: keep enough evidence directories that none is
# pruned while this matrix is still being read.
export WB_KEEP_RUNS="${WB_KEEP_RUNS:-60}"

# Reports are pruned per kind, never across kinds: the quick matrix runs on
# every push, and must not evict the last full report (the only evidence for
# the families and rungs quick does not reach). A --only run is a partial
# matrix and is its own kind, so it cannot evict a whole one either.
kind="$mode"; [[ -n "$only" ]] && kind="$mode-only"
out="$RIG/out/e2e/$(date +%Y%m%d-%H%M%S)-$kind-$$"
mkdir -p "$out"
prune_reports() { # kind keep
  ls -1dt "$RIG"/out/e2e/2*-"$1"-[0-9]* 2>/dev/null | tail -n +$(( $2 + 1 )) | xargs -r rm -rf
}
prune_reports quick 8
prune_reports full 4
prune_reports quick-only 4
prune_reports full-only 4
prune_reports addons 4
prune_reports addons-only 4
printf '%s\n' "${plan[@]}" >"$out/plan.tsv"

# A world that hangs must not hang a push: the driver gives itself 15
# minutes, and this is the belt to that pair of braces. Killing run.sh
# kills the world (the driver is PID 1 of its pid namespace).
cap=1200
run_one() { # label args…
  local label="$1"; shift
  local t0; t0=$(date +%s)
  # shellcheck disable=SC2086
  timeout -k 10 "$cap" "$RIG/run.sh" --json "$@" >"$out/$label.jsonl" 2>"$out/$label.log"
  local rc=$?
  echo "$rc" >"$out/$label.rc"; echo $(( $(date +%s) - t0 )) >"$out/$label.secs"
  printf '  %-24s exit %s  %3ss\n' "$label" "$rc" "$(cat "$out/$label.secs")" >&2
}
echo "e2e: $mode — ${#plan[@]} worlds, $jobs at a time ($jobs_why); per-world logs in $out" >&2
# Interrupted: take every world down with us. Each job is a subshell whose
# child is `timeout`; TERM to that reaches run.sh (by then `unshare`), and
# when it dies the kernel kills the world's PID 1 and everything in it.
stop_worlds() {
  local p
  for p in $(jobs -rp); do pkill -TERM -P "$p" 2>/dev/null; kill "$p" 2>/dev/null; done
  wait
  echo "e2e: interrupted — every world was torn down" >&2
  exit 130
}
trap stop_worlds INT TERM
for p in "${plan[@]}"; do
  while (( $(jobs -rp | wc -l) >= jobs )); do wait -n; done
  # shellcheck disable=SC2086
  run_one "${p%%$'\t'*}" ${p#*$'\t'} &
done
wait
trap - INT TERM

"$WB_BIN/wb" summary --rig "$RIG" --dir "$out" --mode "$mode" --title "worldbox e2e ($mode)" | tee "$out/report.txt"
rc=${PIPESTATUS[0]}
# A gate that runs this (pre-push) repeats the race counts in its own
# one-line result: "passed" with a race at its budget is not "passed at 0".
if [[ -n "${WB_INTERMITTENT_FILE:-}" ]]; then
  grep -m1 '^INTERMITTENT' "$out/report.txt" >"$WB_INTERMITTENT_FILE" 2>/dev/null || :
fi
echo "elapsed: $(( $(date +%s) - t_start ))s   report: $out/report.txt   evidence per world: $RIG/out/<run>/ (path at the top of each $out/<world>.log)"
exit "$rc"
