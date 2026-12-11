# networkd-keep-vm: the F18 release gate

`run.sh` boots one throwaway KVM VM from the Ubuntu 24.04 cloud image (the
image Hetzner relays run) and checks, against the real systemd-networkd and
the real `daal-relay-mgmt` from this tree, what relay-v1.7.1's F18 fix
claims (`cmd/daal-relay-mgmt/address_keep.go`, `specs/relay-v1.7.1.md`).
The worldbox rig cannot: its systemctl shim has no networkd.

Run it before relay-v1.7.1 is staged. It is a heavy job: one at a time on
the laptop, and it stops the VM when it ends (or fails).

```
# the image (Canonical's, checked against its SHA256SUMS and their signature):
#   https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-amd64.img
(cd cmd/daal-relay-mgmt && CGO_ENABLED=0 go build -trimpath -o /tmp/daal-relay-mgmt .)
NK_IMAGE=~/images/noble-server-cloudimg-amd64.img DAAL_MGMT_BIN=/tmp/daal-relay-mgmt \
  bash test-rigs/networkd-keep-vm/run.sh
```

Each line of `results-<time>.txt` is PASS, FAIL or INFO; the exit status is
non-zero on any FAIL.

| Step | Proves | If it fails |
|---|---|---|
| A1 | a networkd restart drops an address added with `ip addr add` (the F18 mechanism) | the cause is something else; the keep loop still covers, and `/identity`'s `last_lost_unix` and `networkd_started_unix` will say what |
| B0 | the boot path (`-reapply-addresses`) finds the unit through `NETWORK_FILE=` and writes the constant drop-in, with no address in it | `networkdUnitFor` on a real link state file |
| B1 | networkd loads the drop-in (`NETWORK_FILE_DROPINS=`), so `/identity` can say `loaded` | the file name or folder |
| B2 | with `KeepConfiguration=static` the address survives a networkd restart, `networkctl reload` and `netplan apply`; `networkctl reconfigure` is recorded only | the systemd 255 semantics in `address_keep.go` are wrong: fall back to an `[Address]` drop-in (spec, "Risks") |
| C1-C3 | the daemon's keep loop puts a deleted address back within 40 s and its journal names no address | `keepBoundOnce` / `boundAddrKeepLoop` |
| D1 | `netplan generate` leaves `/etc/systemd/network/*.network.d` alone | netplan owns the folder after all |
| T0-T2 | RELAY-TIME-SYNC on the real image: `systemd-time-wait-sync.service` exists, the first-boot drop-in bounds it to 90 s, it is not enabled into boot, and a unit with mgmt's `Wants=`/`After=` starts within 100 s whether or not NTP answers (INFO says which) | the unit name or the drop-in in `v2.yaml.tmpl`; a T2 hang means mgmt would not start on a box with no NTP |
| E1-E2 | whether Ubuntu's unattended upgrade restarts networkd on a fresh image (recorded), and that the address is still held after it | E2 is the field case end to end |

`NK_SKIP_UPGRADE=1` skips E (no apt traffic from the VM).
