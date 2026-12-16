#!/usr/bin/env bash
# worldbox — a whole Daal world on one machine: rootless, hermetic, seconds.
#
#   ./run.sh <scenario> [family…]          e.g.  ./run.sh clean vless-reality
#   ./run.sh --ops revoke,wrongcreds clean vless-reality
#   ./run.sh --json clean                  one JSON line per check on stdout
#   ./run.sh --shell clean vless-reality   poke around inside the world afterwards
#   ./run.sh --list                        scenarios, families, ops
#   ./run.sh --mgmt=tree clean             run THIS TREE's daal-relay-mgmt and daal-relay-health instead of the pinned release
#   WB_STAGED_PUBKEY=<pem> ./run.sh --mgmt=staged:<dir> clean
#                                          run a STAGED release (built and signed, not uploaded): the helper pins <dir>'s files
#   ./run.sh --mgmt=previous:<dir> clean   run an OLDER release's programs (one still in the field, e.g.
#                                          dist-release/relay-v1.7.0 after the pin moved on): the box is built
#                                          with <dir>'s files, then this tree's helper manages it
#   ./run.sh --mgmt=previous:<dir> --old-template clean
#                                          ...and set up with no site name, as every relay before wave 3
#                                          (also with no --mgmt: the pinned release). Not with tree or staged
#
#   ./run.sh clean @default               the families a relay serves by default
#
# This is ONE world. ./e2e.sh (and `./daal e2e`) runs the whole matrix of
# them and folds the results into one report.
#
# Exit status:
#    0  nothing unexpected: every check matched its expectation, or is red
#       for an OPEN finding listed in known-findings.json (reported KNOWN)
#    1  an unexpected red check, or a known finding that did not reproduce
#    2  the rig itself could not start (build failure, bad arguments)
#   77  SKIPPED: this machine cannot host the rig (no unprivileged user
#       namespaces, no subuid range, a missing tool or release artefact).
#       Never a pass: callers must say so loudly.
#
# This script only builds and enters the namespaces. Everything else is
# driver/ (see README.md).
set -euo pipefail

RIG="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO="$(cd "$RIG/../.." && pwd)"
BIN="${WB_BIN:-$RIG/bin}"
ART="${WB_ARTIFACTS:-$REPO/dist-release/relay-v1.7.1}"
# The tag set tools/build-engine-android.sh ships (minus cshared): naive is
# part of the phone's engine, so it is part of the lab's. Plus daal_proxy,
# which the DESKTOP engine has (tools/build-engine-desktop.sh) and the
# phone's does not: the loopback proxy inbound (ops proxy, proxy-auto).
# It changes nothing for a phone session (no proxy mode, a TUN as ever).
ENGINE_TAGS="singbox,daal_proxy,with_gvisor,with_quic,with_wireguard,with_utls,with_clash_api,with_naive_outbound,with_purego"
export GOCACHE="${GOCACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/daal-go-build}"
# WB_GO_MOD: the module mode of every build here. The default (-mod=mod)
# is what the rig always used; -mod=readonly builds without touching any
# go.mod / go.sum (what a shared working tree wants).
export GOFLAGS="${GOFLAGS:-} ${WB_GO_MOD:--mod=mod}"

mgmt=pinned
old_template=""
build_only=""
preflight_only=""
pass=()
for a in "$@"; do
  case "$a" in
    --mgmt=tree)   mgmt=tree ;;
    --mgmt=pinned) mgmt=pinned ;;
    --mgmt=staged:*) mgmt=staged; staged_dir="${a#--mgmt=staged:}" ;;
    --mgmt=previous:*) mgmt=previous; staged_dir="${a#--mgmt=previous:}" ;;
    --old-template) old_template=1 ;;
    --build-only)  build_only=1 ;;
    --preflight)   preflight_only=1 ;;
    --list)        mkdir -p "$BIN"; (cd "$RIG/driver" && go build -o "$BIN/wb" .); exec "$BIN/wb" list "$RIG" ;;
    -h|--help)     sed -n '2,/^set /{/^#/p}' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *)             pass+=("$a") ;;
  esac
done

die() { echo "worldbox: $*" >&2; exit 2; }
# --mgmt=staged:<dir>: a release built and signed but not uploaded yet
# (tools/release/relay-release.sh with DAAL_RELEASE_OUT). The box fetches
# <dir>'s files; the helper pins them by digest and signature, against
# WB_STAGED_PUBKEY, the public half of the key that signed them
# (staged-pin.py). WB_STAGED_TAG names the release (default: the
# folder's name without "staged-").
if [[ "$mgmt" == staged ]]; then
  staged_dir="$(cd "$staged_dir" 2>/dev/null && pwd)" || die "--mgmt=staged: no such folder"
  [[ -n "${WB_STAGED_PUBKEY:-}" && -f "${WB_STAGED_PUBKEY:-}" ]] || die "--mgmt=staged needs WB_STAGED_PUBKEY: the PEM public key that signed the staged files"
  staged_tag="${WB_STAGED_TAG:-$(basename "$staged_dir")}"; staged_tag="${staged_tag#staged-}"
  ART="$staged_dir"
  export WB_EXPECT_RELEASE="$staged_tag"   # op release judges /identity against it
fi
# --mgmt=previous:<dir>: an older release, signed with the real release
# key (a dist-release/<tag> folder from `gh release download`). Relays
# built from it stay in the field until their publisher rebuilds them,
# and this tree's helper and app must keep managing them. The box is
# provisioned by a helper that pins <dir>'s files (staged-pin.py, the
# real public key kept); every later verb is this tree's own helper.
# WB_PREVIOUS_TAG names the release (default: the folder's name).
if [[ "$mgmt" == previous ]]; then
  staged_dir="$(cd "$staged_dir" 2>/dev/null && pwd)" || cannot_previous=1
  staged_tag="${WB_PREVIOUS_TAG:-$(basename "${staged_dir:-x}")}"
  ART="${staged_dir:-/nonexistent}"
fi
# --old-template: the box is set up the way the relays in the field were
# set up before wave 3, with no site name (old-template.py). They run
# released programs, so only a previous or pinned box can be one.
if [[ -n "$old_template" && "$mgmt" != previous && "$mgmt" != pinned ]]; then
  die "--old-template models a relay already in the field: use it with --mgmt=previous:<dir> or the pinned release, not --mgmt=$mgmt"
fi
# The release the tree's helper pins: what a box with no --mgmt runs.
pinned_tag="$(sed -n 's/^const PinnedRelayRelease = "\(.*\)"$/\1/p' "$REPO/publisher/deploy/cloudinit/artifacts.go")"
[[ -n "$pinned_tag" ]] || die "no PinnedRelayRelease in publisher/deploy/cloudinit/artifacts.go"
case "$mgmt" in
  tree)     box_release=tree ;;
  pinned)   box_release="pinned:$pinned_tag" ;;
  staged)   box_release="staged:$staged_tag" ;;
  previous) box_release="previous:$staged_tag" ;;
esac
# cannot: this MACHINE cannot host the rig. Distinct from a failure (the
# rig is not broken and Daal was not tested) and from a pass.
cannot() {
  {
    echo "worldbox: ============================ SKIPPED ============================"
    echo "worldbox: the end-to-end rig CANNOT RUN on this machine: $*"
    echo "worldbox: NOTHING was tested. This is not a pass."
    echo "worldbox: ==================================================================="
  } >&2
  exit 77
}

# ---- preflight: say exactly what is missing, never half-run -------------
for t in go gcc unshare ip nft tc python3 openssl ss flock timeout; do
  command -v "$t" >/dev/null || cannot "missing tool: $t"
done
python3 -c 'import yaml' 2>/dev/null || cannot "python3 needs PyYAML (the box's cloud-init stand-in parses the real user-data with it)"
unshare -Urn true 2>/dev/null || cannot "unprivileged user namespaces are not available (kernel.unprivileged_userns_clone / an AppArmor userns restriction)"
# The client namespace needs more than one uid: Android captures traffic
# into a VPN per-uid and excludes the VPN app's own uid, and the rig does
# the same (the engine is uid 0, the probing "app" is uid 10100).
unshare --map-root-user --map-auto true 2>/dev/null || cannot "need a subordinate uid/gid range for $(id -un) (newuidmap + an entry in /etc/subuid and /etc/subgid)"
[[ -c /dev/net/tun ]] || cannot "/dev/net/tun is missing"
# The censor's rules live in a network namespace of our own; they need the
# kernel's nftables, conntrack (the wire tap) and NFQUEUE (the payload box).
unshare -Urn sh -c 'nft add table inet wb_pre && nft add chain inet wb_pre f "{ type filter hook forward priority 0; }" && nft add rule inet wb_pre f ct state new counter && nft add rule inet wb_pre f tcp dport 1 queue num 1' 2>/dev/null \
  || cannot "nftables with conntrack and NFQUEUE is not usable inside a user namespace (modules nf_tables, nf_conntrack, nfnetlink_queue)"
[[ -z "${cannot_previous:-}" ]] || cannot "--mgmt=previous: no such folder (download the older release: gh release download <tag> --dir dist-release/<tag>)"
for f in sing-box-1.13.12-linux-amd64 daal-relay-mgmt-0.1.0-linux-amd64 daal-relay-health-0.1.0-linux-amd64; do
  [[ -f "$ART/$f" ]] || cannot "release artefact $ART/$f is missing — stage the release this tree pins: gh release download relay-v1.7.1 --dir $ART (see tools/release/README.md)"
done
[[ -n "$preflight_only" ]] && { echo "worldbox: this machine can host the rig"; exit 0; }

# ---- build: the real binaries, from this tree ---------------------------
# WB_NO_BUILD=1 skips it (the binaries in $BIN are used as they are) and
# --build-only stops after it: together with WB_BIN they let several worlds
# run side by side without one start relinking — or, for libcronet.so,
# deleting — what another is executing. censor-matrix.sh does exactly that.
mkdir -p "$BIN"
if [[ -z "${WB_NO_BUILD:-}" ]]; then
build() { # dir out [go build args…]
  local dir="$1" out="$2"; shift 2
  (cd "$dir" && go build "$@" -o "$BIN/$out" .) || die "build failed: $out"
}
build "$RIG/driver"            wb
# Host calls into engine code that is still landing (add-ons wave 2) are
# behind a tag, switched on when the engine has the function: until then
# wb-client answers "not built" and the ops that need it record SKIPPED.
LAB_TAGS="$ENGINE_TAGS"
grep -qs '^func StandbyKey(' "$REPO"/core/abi/*.go && LAB_TAGS="$LAB_TAGS,wb_standby_key"
build "$RIG/labclient"         wb-client   -tags "$LAB_TAGS"
# The stranger's QUIC handshake (op prober, 443/udp) and the CERT-ANCHOR
# probe (op certanchor: Cronet against sing-box's naive inbound). Both in
# the lab client's module, which has the engine's QUIC stack and Cronet.
build "$RIG/labclient/quicface"   wb-quicface
build "$RIG/labclient/certanchor" wb-certanchor -tags "$ENGINE_TAGS"
build "$REPO/cmd/daal-deploy"  daal-deploy
# naive rides Cronet, loaded at run time (with_purego) from beside the
# binary — the APK ships it in lib/<abi>/. sing-box's own dependency,
# cronet-go, carries a prebuilt linux/amd64 libcronet.so as a Go module;
# take exactly the version the engine's go.mod resolves, from the module
# cache (no network). If it is not there the naive family is reported
# SKIPPED with this reason — never silently absent.
# Replaced atomically (never removed first): another world may be starting
# a client out of this directory right now.
cronet_dir="$(cd "$RIG/labclient" && GOFLAGS=-mod=mod GOPROXY=off go list -m -f '{{.Dir}}' "github.com/sagernet/cronet-go/lib/linux_$(go env GOARCH)" 2>/dev/null || true)"
if [[ -n "$cronet_dir" && -f "$cronet_dir/libcronet.so" ]]; then
  install -m 0755 "$cronet_dir/libcronet.so" "$BIN/.libcronet.so.$$" && mv -f "$BIN/.libcronet.so.$$" "$BIN/libcronet.so"
  rm -f "$BIN/cronet.missing"
else
  rm -f "$BIN/libcronet.so"
  echo "no libcronet.so for linux/$(go env GOARCH) in the Go module cache (module github.com/sagernet/cronet-go/lib/linux_$(go env GOARCH), which the engine's go.mod pins); run 'go mod download' once in $RIG/labclient" > "$BIN/cronet.missing"
fi
if [[ "$mgmt" == tree ]]; then
  (cd "$REPO/cmd/daal-relay-mgmt" && CGO_ENABLED=0 go build -o "$BIN/daal-relay-mgmt.tree" .) || die "build failed: daal-relay-mgmt"
  # The health endpoint is the other half of the provisioning bootstrap
  # (publisher/deploy/health): the tree's publisher pins a management
  # fingerprint only from a box that authenticates it, which a pinned
  # health binary older than the tree's need not do (relay-v1.5.0's
  # could not). A tree world runs the tree's.
  (cd "$REPO/cmd/daal-relay-health" && CGO_ENABLED=0 go build -o "$BIN/daal-relay-health.tree" .) || die "build failed: daal-relay-health"
fi
fi # WB_NO_BUILD
if [[ "$mgmt" == staged ]]; then
  # Its own bin folder: the shared one's binaries, and a daal-deploy that
  # pins the staged release. Built every time (e2e builds the tree once).
  SBIN="$BIN/staged-$staged_tag"
  mkdir -p "$SBIN"
  for f in "$BIN"/*; do
    [[ -f "$f" && "$(basename "$f")" != daal-deploy ]] && ln -sfn "$f" "$SBIN/$(basename "$f")"
  done
  python3 "$RIG/staged-pin.py" "$staged_dir" "$staged_tag" "$WB_STAGED_PUBKEY" "$SBIN/pin" >&2 || die "staged-pin failed"
  (cd "$REPO/cmd/daal-deploy" && GOFLAGS="$GOFLAGS -overlay=$SBIN/pin/overlay.json" go build -o "$SBIN/daal-deploy" .) || die "build failed: daal-deploy (staged $staged_tag)"
  BIN="$SBIN"
fi
if [[ "$mgmt" == previous || -n "$old_template" ]]; then
  # Its own bin folder too. daal-deploy stays the tree's; the one that
  # pins the older release (and, with --old-template, draws no site
  # name) is daal-deploy.provision, used for the provision verb alone
  # (driver/publisher.go): the box is what an older helper built,
  # everything after is this tree's helper.
  # Several previous.* worlds may start side by side (e2e.sh -j): links
  # are made once, the pin and the binary land by rename, so no world
  # ever runs a half-written file. An old-template box has a folder of
  # its own, so the two kinds of daal-deploy.provision never meet.
  if [[ "$mgmt" == previous ]]; then SBIN="$BIN/previous-$staged_tag"; else SBIN="$BIN/pinned-$pinned_tag"; fi
  [[ -n "$old_template" ]] && SBIN="$SBIN-oldtemplate"
  mkdir -p "$SBIN"
  for f in "$BIN"/*; do
    n="$(basename "$f")"
    if [[ -f "$f" && ! -e "$SBIN/$n" && ! -L "$SBIN/$n" ]]; then
      # A world starting beside this one may make the same link first.
      ln -s "$f" "$SBIN/$n" 2>/dev/null || [[ -L "$SBIN/$n" ]] || die "cannot link $n into $SBIN"
    fi
  done
  pin="$SBIN/pin.$$"
  mkdir -p "$pin"
  if [[ "$mgmt" == previous ]]; then
    python3 "$RIG/staged-pin.py" "$staged_dir" "$staged_tag" --keep-key "$pin" >&2 || die "staged-pin failed (previous $staged_tag)"
  fi
  if [[ -n "$old_template" ]]; then
    python3 "$RIG/old-template.py" "$pin" >&2 || die "old-template failed"
  fi
  (cd "$REPO/cmd/daal-deploy" && GOFLAGS="$GOFLAGS -overlay=$pin/overlay.json" go build -o "$SBIN/.daal-deploy.provision.$$" .) || die "build failed: daal-deploy (${box_release}${old_template:+, old template})"
  mv -f "$SBIN/.daal-deploy.provision.$$" "$SBIN/daal-deploy.provision"
  rm -rf "$pin"
  BIN="$SBIN"
fi
override=()
if [[ "$mgmt" == tree ]]; then
  [[ -x "$BIN/daal-relay-mgmt.tree" ]] || die "WB_NO_BUILD is set but $BIN/daal-relay-mgmt.tree does not exist"
  [[ -x "$BIN/daal-relay-health.tree" ]] || die "WB_NO_BUILD is set but $BIN/daal-relay-health.tree does not exist"
  override=(--override "daal-relay-mgmt=$BIN/daal-relay-mgmt.tree,daal-relay-health=$BIN/daal-relay-health.tree")
fi
[[ -x "$BIN/wb" && -x "$BIN/wb-client" && -x "$BIN/daal-deploy" ]] || die "WB_NO_BUILD is set but $BIN is not fully built"
[[ -n "$build_only" ]] && { echo "worldbox: built into $BIN"; exit 0; }

# ---- evidence directory -------------------------------------------------
RUN="$RIG/out/$(date +%Y%m%d-%H%M%S)-$$"
mkdir -p "$RUN"
ln -sfn "$RUN" "$RIG/out/latest" 2>/dev/null || true   # a convenience; two simultaneous starts may race for it
# Keep the newest runs (WB_KEEP_RUNS, default 10) — but never delete the
# directory of a world that is still running: several run.sh may be going
# at once (censor-matrix.sh -j, or two people), and a slow scenario would
# otherwise have its evidence pulled from under it by a later start. This
# shell is exec'd into the world below, so $$ lives exactly as long as it.
echo "$$" >"$RUN/.running"
# Pruning is best-effort and serialised: two starts pruning at once would
# each see the other's deletions as `ls` errors (which, under pipefail and
# errexit, used to kill a starting world silently with exit 2).
(
  flock -n 9 || exit 0   # somebody else is pruning right now; that is enough
  { ls -1dt "$RIG"/out/2* 2>/dev/null || true; } | tail -n +$(( ${WB_KEEP_RUNS:-10} + 1 )) | while read -r old; do
    pid="$(cat "$old/.running" 2>/dev/null || true)"
    if [[ -n "$pid" ]] && kill -0 "$pid" 2>/dev/null; then continue; fi
    rm -rf "$old" 2>/dev/null || true
  done
) 9>"$RIG/out/.prune.lock" || true

# ---- enter the world ----------------------------------------------------
# user+net+mount+pid namespaces, the driver as PID 1. Teardown is the
# kernel's job, not ours: when PID 1 exits — pass, fail, panic, SIGKILL,
# Ctrl-C (--kill-child) — every process in the pid namespace is killed,
# and the network and mount namespaces vanish with the last of them.
# Nothing is created outside these namespaces except files under out/.
exec unshare --user --map-root-user --map-auto --net --mount --pid --fork --kill-child \
     --mount-proc --propagation private \
     "$BIN/wb" run --repo "$REPO" --rig "$RIG" --bin "$BIN" --run-dir "$RUN" \
     --artifacts "$ART" --box-release "$box_release" ${old_template:+--old-template} "${override[@]}" "${pass[@]}"
