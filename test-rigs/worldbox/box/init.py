#!/usr/bin/env python3
"""worldbox box init — PID 1 of one simulated VPS.

Plays the part of "Ubuntu 24.04 + cloud-init first boot" for the REAL
user-data the REAL provisioning code sent to the (fake) cloud API. It does
not know what Daal is: it mounts a private root-ish filesystem view,
executes the cloud-config modules the template uses (bootcmd, write_files,
runcmd) and then reaps children forever, like an init.

What is real here: every byte of user-data, the runcmd script, openssl,
python3, ip, and every binary the script downloads and verifies.
What is stubbed (see box/shims/): systemctl, ufw, sleep, chown, sshd.

Invoked as PID 1 of a fresh pid+mount namespace, inside the box's netns:
    init.py --box-dir D --user-data F --shims S [--ca PEM] [--hosts LINE]...

With --reboot it plays a LATER boot of the same box (the fake cloud's
reboot action, RIG-REBOOT): the disk (D's etc-upper, rootfs/var, rootfs/usr
/local, ...) is what the last boot left; /run is empty again; cloud-init
runs only its per-boot module (bootcmd), not write_files or runcmd, which
are per-instance; then every unit enabled for multi-user.target is started,
in After= order, as systemd would. Before all of that the box firewall is
rebuilt from what ufw saved on disk (ufw.service runs early in a boot): a
rule that only lived in the kernel is gone. It writes state/boot-done when that is
over (state/boot.rc holds the result).
"""
import argparse, os, signal, subprocess, sys, time

import yaml


def sh(*argv):
    subprocess.run(argv, check=True)


def mounts(box, hosts_lines, write_dirs, binds, resolver):
    """Assemble the box's private root filesystem and chroot into it.

    <box>/rootfs is a small "base image" built from this laptop:

      /usr/<x>            symlink → /.host/usr/<x>   (read-only bind of the laptop's /usr)
      /bin /lib /sbin …   the laptop's own symlinks into /usr, copied
      /etc                overlay: the laptop's /etc underneath, <box>/etc-upper on top
      /usr/local /tmp /var /root /run(tmpfs)   plain directories — the box's own disk

    The last line is the point. Everything the box writes outside /etc
    sits on ONE mount, like a VPS's single disk, so rename(2) from /tmp
    to /usr/local/bin works (the verifier shim relies on it; FINDINGS.md
    F-001). A plain overlay of / would be simpler, but an unprivileged
    user namespace may not use a lower layer that has mounts under it.
    """
    root = os.path.join(box, "rootfs")
    up, work = os.path.join(box, "etc-upper"), os.path.join(box, "etc-work")
    for d in (up, work, os.path.join(box, "state")):
        os.makedirs(d, exist_ok=True)
    for d in ("etc", ".host/usr", "usr/local/bin", "usr/local/lib", "usr/local/sbin", "tmp", "root",
              "var/log", "var/lib", "run", "dev", "proc", "sys"):
        os.makedirs(os.path.join(root, d), exist_ok=True)
    os.chmod(os.path.join(root, "tmp"), 0o1777)
    def link(target, path):
        # A later boot (--reboot) finds the links of the first one.
        if not os.path.lexists(path):
            os.symlink(target, path)
    for name in os.listdir("/usr"):
        if name != "local":
            link("/.host/usr/" + name, os.path.join(root, "usr", name))
    for name in os.listdir("/"):
        src = "/" + name
        if os.path.islink(src):  # merged-/usr symlinks: /bin → usr/bin, /lib64 → usr/lib64, …
            link(os.readlink(src), os.path.join(root, name))

    # /etc: directories that exist on this laptop are owned by the REAL
    # root, which a user namespace cannot write into even through an
    # overlay. A directory created in the upper layer first is ours and
    # merges over the laptop's, so pre-create each one the box writes in.
    etc_dirs = {d[len("etc/"):] for d in write_dirs if d.startswith("etc/")}
    for d in etc_dirs | {"ssh", "systemd/system/multi-user.target.wants"}:
        os.makedirs(os.path.join(up, d), exist_ok=True)
    # Files the Ubuntu image would have and this laptop may not.
    with open("/etc/hosts") as f:
        hosts = f.read()
    with open(os.path.join(up, "hosts"), "w") as f:
        f.write(hosts.rstrip("\n") + "\n" + "\n".join(hosts_lines) + "\n")
    if resolver:
        # A cloud image boots with the provider's resolvers configured.
        with open(os.path.join(up, "resolv.conf"), "w") as f:
            f.write(f"nameserver {resolver}\n")
    with open(os.path.join(up, "ssh/sshd_config"), "w") as f:
        f.write("#PermitRootLogin prohibit-password\n#PasswordAuthentication yes\n")

    sh("mount", "-t", "overlay", "overlay", "-o", f"lowerdir=/etc,upperdir={up},workdir={work}", root + "/etc")
    sh("mount", "--bind", "-o", "ro", "/usr", root + "/.host/usr")
    sh("mount", "--rbind", "/dev", root + "/dev")
    sh("mount", "--rbind", "/sys", root + "/sys")
    sh("mount", "-t", "proc", "proc", root + "/proc")
    sh("mount", "-t", "tmpfs", "tmpfs", root + "/run")
    # The rig's own files (shims, lab CA, this box's state dir) at the
    # same absolute paths as outside.
    for b in binds:
        os.makedirs(root + b, exist_ok=True)
        sh("mount", "--bind", b, root + b)
    os.chroot(root)
    os.chdir("/")
    os.makedirs("/run/wb-systemd", exist_ok=True)


def parents(path):
    out, d = [], os.path.dirname(path)
    while d not in ("", "/"):
        out.append(d.lstrip("/"))
        d = os.path.dirname(d)
    return out


def write_files(cfg):
    for wf in cfg.get("write_files") or []:
        path = wf["path"]
        os.makedirs(os.path.dirname(path), exist_ok=True)
        content = wf.get("content", "")
        with open(path, "w") as f:
            f.write(content)
        os.chmod(path, int(str(wf.get("permissions", "0644")), 8))


def run_list(items, log, label):
    """cloud-init runs each list item as its own shell command."""
    for i, item in enumerate(items or []):
        argv = item if isinstance(item, list) else ["/bin/sh", "-c", item]
        log.write(f"--- {label}[{i}] ---\n".encode())
        log.flush()
        rc = subprocess.run(argv, stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL).returncode
        if rc != 0:
            log.write(f"--- {label}[{i}] exited {rc} ---\n".encode())
            log.flush()
            return rc
    return 0


def enabled_units(names):
    """The units a boot starts: the box's multi-user.target.wants,
    ordered so that a unit comes after every unit it names in After=
    (ties: oneshots first, then by name). The shim's `enable` keeps
    these links. names is read from the box's OWN layer of /etc (its
    etc-upper) before the overlay is mounted: the lower layer is the
    laptop's /etc, whose enabled units are not the box's to start."""
    names = sorted(names)
    after, oneshot = {}, {}
    for n in names:
        deps, typ = set(), "simple"
        try:
            with open(os.path.join("/etc/systemd/system", n)) as f:
                for line in f:
                    k, _, v = line.strip().partition("=")
                    if k == "After":
                        deps |= set(v.split())
                    elif k == "Type":
                        typ = v.strip()
        except OSError:
            continue
        after[n], oneshot[n] = deps & set(names), typ == "oneshot"
    order, done = [], set()
    while len(done) < len(after):
        ready = [n for n in after if n not in done and after[n] <= done]
        if not ready:  # a cycle: start the rest as they come
            ready = [n for n in after if n not in done]
        ready.sort(key=lambda n: (not oneshot[n], n))
        order.append(ready[0])
        done.add(ready[0])
    return order


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--box-dir", required=True)
    ap.add_argument("--user-data", required=True)
    ap.add_argument("--shims", required=True)
    ap.add_argument("--ca", default="")
    ap.add_argument("--hosts", action="append", default=[])
    ap.add_argument("--timescale", default="20")
    ap.add_argument("--resolver", default="")
    ap.add_argument("--reboot", action="store_true")
    a = ap.parse_args()

    box = os.path.abspath(a.box_dir)
    state = os.path.join(box, "state")
    with open(a.user_data) as f:
        raw = f.read()
    if not raw.startswith("#cloud-config"):
        sys.exit("user-data is not a #cloud-config document")
    cfg = yaml.safe_load(raw)

    box_wants = []
    if a.reboot:
        try:
            box_wants = os.listdir(os.path.join(box, "etc-upper", "systemd", "system", "multi-user.target.wants"))
        except OSError:
            pass
        # The shim's view of running units lived in memory on a real box
        # (systemd's): pid files and oneshot markers of the last boot
        # name processes that no longer exist, and a pid number may be
        # reused in the new pid namespace.
        for name in os.listdir(state):
            if name.endswith(".pid") or name.endswith(".exited-ok"):
                os.remove(os.path.join(state, name))
    write_dirs = [d for wf in cfg.get("write_files") or [] for d in parents(wf["path"])]
    binds = ([os.path.dirname(os.path.abspath(a.ca))] if a.ca else []) + [os.path.abspath(a.shims), state]
    mounts(box, a.hosts, write_dirs, binds, a.resolver)
    os.environ["PATH"] = a.shims + ":/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
    os.environ["HOME"] = "/root"
    os.environ["WB_BOX_STATE"] = state
    os.environ["WB_TIMESCALE"] = a.timescale
    if a.ca:
        # The box fetches its artefacts over TLS from the lab's stand-in
        # for the release mirror; this is the lab CA, and it is the ONLY
        # trust change — the sha256 + Ed25519 pins are checked by the
        # unmodified verifier shim against the real release key.
        os.environ["SSL_CERT_FILE"] = a.ca
    os.chdir("/")

    # PID 1: adopt and reap everything the "units" leave behind.
    signal.signal(signal.SIGTERM, lambda *_: os._exit(0))

    pid = os.fork()
    if pid == 0 and a.reboot:
        os.setsid()
        log = open("/var/log/cloud-init-output.log", "ab", buffering=0)
        log.write(b"--- reboot: the firewall from ufw's files, bootcmd, then the enabled units ---\n")
        rc = subprocess.run(["ufw", "wb-boot"], stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL).returncode
        if rc != 0:
            log.write(f"ufw wb-boot failed: {rc}\n".encode())
        rc = run_list(cfg.get("bootcmd"), log, "bootcmd") or rc
        started = []
        for unit in enabled_units(box_wants):
            r = subprocess.run(["systemctl", "start", unit], stdout=log, stderr=subprocess.STDOUT, stdin=subprocess.DEVNULL).returncode
            started.append(f"{unit}={r}")
            rc = rc or r
        log.write(("--- reboot: started " + " ".join(started) + " ---\n").encode())
        with open(os.path.join(state, "boot.rc"), "w") as f:
            f.write(str(rc) + "\n" + "\n".join(started) + "\n")
        open(os.path.join(state, "boot-done"), "w").close()
        os._exit(rc)
    if pid == 0:
        os.setsid()
        log = open("/var/log/cloud-init-output.log", "ab", buffering=0)
        rc = run_list(cfg.get("bootcmd"), log, "bootcmd")
        if rc == 0:
            try:
                write_files(cfg)
            except Exception as e:  # noqa: BLE001
                log.write(f"write_files failed: {e}\n".encode())
                rc = 1
        if rc == 0:
            open(os.path.join(state, "write-files-done"), "w").close()
            rc = run_list(cfg.get("runcmd"), log, "runcmd")
        with open(os.path.join(state, "cloud-init.rc"), "w") as f:
            f.write(str(rc))
        os._exit(rc)

    while True:
        try:
            os.wait()
        except ChildProcessError:
            time.sleep(0.2)
        except InterruptedError:
            pass


if __name__ == "__main__":
    main()
