#!/usr/bin/env bash
# F18 release gate: does systemd-networkd drop a bound address, and does
# relay-v1.7.1's keep rule (plus the keep loop) stop it? Runs one local KVM
# VM on the Ubuntu 24.04 cloud image. Nothing is rented, nothing leaves the
# laptop except the VM's own apt traffic in step E. HEAVY: one VM, 1 GiB,
# 2 vCPU; run it alone (G14 load cap) and it stops the VM on exit.
#
#   NK_IMAGE=/path/noble-server-cloudimg-amd64.img \
#   DAAL_MGMT_BIN=/path/daal-relay-mgmt          \
#     bash test-rigs/networkd-keep-vm/run.sh
#
# NK_IMAGE: the Ubuntu 24.04 cloud image (not downloaded by this script;
#   see README.md for where it comes from and how to check it). It is never
#   written: the VM runs on a throwaway overlay.
# DAAL_MGMT_BIN: a linux-amd64 build of cmd/daal-relay-mgmt from this tree:
#   (cd cmd/daal-relay-mgmt && CGO_ENABLED=0 go build -trimpath -o /tmp/daal-relay-mgmt .)
# NK_SKIP_UPGRADE=1 skips step E (no apt traffic).
#
# Steps (README.md says what each proves):
#   A  mechanism: a foreign /32 is gone after `systemctl restart systemd-networkd`
#   B  keep rule: written by the real binary (-reapply-addresses), then the
#      address survives a networkd restart, `networkctl reload` and
#      `netplan apply` (judged); `networkctl reconfigure` is recorded only
#   C  keep loop: the real daemon puts a deleted address back within 40 s,
#      and its journal names no address
#   D  `netplan generate` leaves the drop-in alone
#   T  RELAY-TIME-SYNC: the wait unit exists, the 90 s drop-in applies, it
#      is not enabled into boot, and a unit ordered like mgmt starts
#   E  trigger: `unattended-upgrade -d` on the fresh image; whether networkd
#      restarted (recorded, not judged) and whether the address survived
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ADDR=203.0.113.7          # documentation range: nobody answers on it
SSH_PORT="${NK_SSH_PORT:-2229}"
MGMT_PORT=12345

die() { echo "networkd-keep-vm: $*" >&2; exit 2; }
[[ -n "${NK_IMAGE:-}" && -f "$NK_IMAGE" ]] || die "set NK_IMAGE to the Ubuntu 24.04 cloud image (README.md)"
[[ -n "${DAAL_MGMT_BIN:-}" && -x "$DAAL_MGMT_BIN" ]] || die "set DAAL_MGMT_BIN to a linux-amd64 build of cmd/daal-relay-mgmt"
[[ -w /dev/kvm ]] || die "/dev/kvm is not usable"
for t in qemu-system-x86_64 qemu-img ssh ssh-keygen scp; do command -v "$t" >/dev/null || die "$t is missing"; done
MKISO=""
for t in cloud-localds genisoimage mkisofs xorriso; do command -v "$t" >/dev/null && { MKISO=$t; break; }; done
[[ -n "$MKISO" ]] || die "need cloud-localds, genisoimage, mkisofs or xorriso for the seed"

WORK="$(mktemp -d "${TMPDIR:-/tmp}/networkd-keep-vm.XXXXXX")"
QPID=""
cleanup() {
  if [[ -n "$QPID" ]] && kill -0 "$QPID" 2>/dev/null; then kill "$QPID" 2>/dev/null || true; wait "$QPID" 2>/dev/null || true; fi
  rm -rf "$WORK"
}
trap cleanup EXIT

ssh-keygen -q -t ed25519 -N "" -f "$WORK/key"
cat > "$WORK/user-data" <<UD
#cloud-config
users:
  - name: nk
    sudo: ALL=(ALL) NOPASSWD:ALL
    shell: /bin/bash
    ssh_authorized_keys:
      - $(cat "$WORK/key.pub")
package_update: false
package_upgrade: false
UD
printf 'instance-id: nk-%s\nlocal-hostname: nk\n' "$$" > "$WORK/meta-data"
case "$MKISO" in
  cloud-localds) cloud-localds "$WORK/seed.iso" "$WORK/user-data" "$WORK/meta-data" ;;
  xorriso) xorriso -as mkisofs -quiet -output "$WORK/seed.iso" -volid cidata -joliet -rock "$WORK/user-data" "$WORK/meta-data" ;;
  *) "$MKISO" -quiet -output "$WORK/seed.iso" -volid cidata -joliet -rock "$WORK/user-data" "$WORK/meta-data" ;;
esac
qemu-img create -q -f qcow2 -F qcow2 -b "$(readlink -f "$NK_IMAGE")" "$WORK/disk.qcow2" 8G

nice -n 10 qemu-system-x86_64 -enable-kvm -cpu host -m 1024 -smp 2 -display none -daemonize \
  -pidfile "$WORK/qemu.pid" \
  -drive "file=$WORK/disk.qcow2,if=virtio" -drive "file=$WORK/seed.iso,if=virtio,media=cdrom" \
  -netdev "user,id=n0,hostfwd=tcp:127.0.0.1:$SSH_PORT-:22" -device virtio-net-pci,netdev=n0
QPID="$(cat "$WORK/qemu.pid")"

SSH=(ssh -q -i "$WORK/key" -p "$SSH_PORT" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=5 nk@127.0.0.1)
vm() { "${SSH[@]}" "sudo bash -c $(printf '%q' "$1")"; }
for i in $(seq 1 90); do "${SSH[@]}" true 2>/dev/null && break; sleep 2; [[ $i -eq 90 ]] && die "the VM did not answer on ssh"; done
vm "cloud-init status --wait >/dev/null 2>&1 || true"

RESULTS="$HERE/results-$(date -u +%Y%m%dT%H%M%SZ).txt"
: > "$RESULTS"
say() { echo "$*" | tee -a "$RESULTS"; }
judge() { if [[ "$2" == yes ]]; then say "PASS $1"; else say "FAIL $1"; fi; }
held() { vm "ip -4 -o addr show dev $IF | grep -qw '$ADDR/32'" && echo yes || echo no; }
started() { vm "systemctl show systemd-networkd -p ActiveEnterTimestamp --value --timestamp=unix"; }

IF="$(vm "ip -o route show default | awk '{print \$5; exit}'")"
IDX="$(vm "cat /sys/class/net/$IF/ifindex")"
NETFILE="$(vm "sed -n 's/^NETWORK_FILE=//p' /run/systemd/netif/links/$IDX")"
UNIT="$(basename "$NETFILE")"
say "image $(basename "$NK_IMAGE"); systemd $(vm "systemctl --version | head -1"); interface $IF; unit $NETFILE"

# A. The mechanism, with no keep rule.
vm "ip addr add $ADDR/32 dev $IF scope link"
judge "A0 the address is on $IF after ip addr add" "$(held)"
vm "systemctl restart systemd-networkd"; sleep 5
[[ "$(held)" == no ]] && judge "A1 a networkd restart drops a foreign address (the F18 mechanism)" yes \
                      || judge "A1 a networkd restart drops a foreign address (the F18 mechanism)" no

# B. The keep rule, written by the real binary's boot path.
scp -q -i "$WORK/key" -P "$SSH_PORT" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$DAAL_MGMT_BIN" nk@127.0.0.1:/tmp/daal-relay-mgmt
vm "install -m 0755 /tmp/daal-relay-mgmt /usr/local/bin/daal-relay-mgmt"
vm "install -d -m 0700 /etc/daal/bound-addresses && echo $ADDR > /etc/daal/bound-addresses/$ADDR.addr && chmod 0600 /etc/daal/bound-addresses/$ADDR.addr"
vm "/usr/local/bin/daal-relay-mgmt -reapply-addresses" >> "$RESULTS" 2>&1 || true
DROPIN="/etc/systemd/network/$UNIT.d/60-daal-keep-bound.conf"
judge "B0 -reapply-addresses wrote $DROPIN" "$(vm "test -f $DROPIN" && echo yes || echo no)"
judge "B0 the drop-in names no address" "$(vm "grep -q '$ADDR' $DROPIN" && echo no || echo yes)"
judge "B0 -reapply-addresses put the address on $IF" "$(held)"
vm "networkctl reload"; sleep 5
judge "B1 networkd lists the drop-in for $IF (NETWORK_FILE_DROPINS)" \
  "$(vm "grep -q 60-daal-keep-bound.conf /run/systemd/netif/links/$IDX" && echo yes || echo no)"
for ev in "systemctl restart systemd-networkd" "networkctl reload" "netplan apply" "networkctl reconfigure $IF"; do
  [[ "$(held)" == yes ]] || vm "ip addr add $ADDR/32 dev $IF scope link"
  vm "$ev"; sleep 6
  if [[ "$ev" == networkctl\ reconfigure* ]]; then
    say "INFO B2 after '$ev' the address is held: $(held) (recorded only: the keep loop covers this one)"
  else
    judge "B2 the address survives '$ev'" "$(held)"
  fi
done
judge "B3 the DHCP address is back after all of it" "$(vm "ip -4 -o addr show dev $IF | grep -q 'scope global'" && echo yes || echo no)"

# C. The keep loop, in the real daemon.
vm "install -d /etc/daal/mgmt /var/log/daal && printf '%064d\n' 0 > /etc/daal/mgmt/pubkey && echo $MGMT_PORT > /etc/daal/mgmt/port"
vm "cat > /etc/systemd/system/nk-mgmt.service <<'U'
[Service]
ExecStart=/usr/local/bin/daal-relay-mgmt
AmbientCapabilities=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_ADMIN CAP_NET_BIND_SERVICE
NoNewPrivileges=true
U
systemctl daemon-reload && systemctl start nk-mgmt"
sleep 3
[[ "$(held)" == yes ]] || vm "ip addr add $ADDR/32 dev $IF scope link"
vm "ip addr del $ADDR/32 dev $IF"
back=no
for i in $(seq 1 20); do sleep 2; [[ "$(held)" == yes ]] && { back=yes; say "INFO C1 back after about $((i * 2)) s"; break; }; done
judge "C1 the keep loop put a deleted address back within 40 s" "$back"
judge "C2 the daemon's journal says it put one back" "$(vm "journalctl -u nk-mgmt --no-pager | grep -q 'put back 1 bound address'" && echo yes || echo no)"
judge "C3 the daemon's journal names no bound address" "$(vm "journalctl -u nk-mgmt --no-pager | grep -q '$ADDR'" && echo no || echo yes)"

# D. netplan generate does not touch /etc/systemd/network.
before="$(vm "sha256sum $DROPIN")"
vm "netplan generate"
judge "D1 netplan generate leaves the drop-in alone" "$([[ "$(vm "sha256sum $DROPIN" 2>/dev/null)" == "$before" ]] && echo yes || echo no)"

# T. RELAY-TIME-SYNC: the first-boot file's wait on the real image. The
#    drop-in and the Wants=/After= pair are copied from v2.yaml.tmpl.
judge "T0 the image ships systemd-time-wait-sync.service" "$(vm "systemctl cat systemd-time-wait-sync.service >/dev/null 2>&1" && echo yes || echo no)"
vm "install -d /etc/systemd/system/systemd-time-wait-sync.service.d && printf '[Service]\nTimeoutStartSec=90s\n' > /etc/systemd/system/systemd-time-wait-sync.service.d/50-daal.conf
cat > /etc/systemd/system/nk-ts.service <<'U'
[Unit]
After=time-sync.target systemd-time-wait-sync.service
Wants=systemd-time-wait-sync.service
[Service]
Type=oneshot
ExecStart=/bin/true
U
systemctl daemon-reload"
judge "T1 the drop-in bounds the wait to 90 s" "$([[ "$(vm "systemctl show systemd-time-wait-sync -p TimeoutStartUSec --value")" == "1min 30s" ]] && echo yes || echo no)"
judge "T1 the wait is not enabled into boot" "$([[ "$(vm "systemctl is-enabled systemd-time-wait-sync 2>/dev/null || true")" != enabled ]] && echo yes || echo no)"
s0=$SECONDS
vm "timeout 120 systemctl start nk-ts.service" || true
judge "T2 a unit with the mgmt Wants=/After= starts within 100 s" "$([[ $((SECONDS - s0)) -le 100 ]] && vm "systemctl show nk-ts -p Result --value | grep -qx success" && echo yes || echo no)"
say "INFO T2 took $((SECONDS - s0)) s; wait $(vm "systemctl show systemd-time-wait-sync -p ActiveState,Result --value | tr '\n' ' '"); time-sync.target $(vm "systemctl is-active time-sync.target || true")"

# E. The likely trigger: Ubuntu's own unattended upgrade on a fresh image.
if [[ "${NK_SKIP_UPGRADE:-}" != 1 ]]; then
  t0="$(started)"
  vm "apt-get update -qq >/dev/null 2>&1; unattended-upgrade -d > /var/log/nk-uu.log 2>&1 || true"
  t1="$(started)"
  say "INFO E1 networkd started at $t0 before and $t1 after unattended-upgrade ($( [[ "$t0" != "$t1" ]] && echo RESTARTED || echo 'not restarted'))"
  say "INFO E1 upgraded: $(vm "grep -h '^Upgrade:' /var/log/apt/history.log 2>/dev/null | tr '\n' ' ' | cut -c1-600")"
  judge "E2 the address is held after the upgrade (keep rule and loop)" "$(held)"
fi

vm "systemctl stop nk-mgmt" || true
echo "results: $RESULTS"
! grep -q '^FAIL' "$RESULTS"
