#!/usr/bin/env python3
"""The SHIPPED desktop engine, driven headless: libdaalcore.so as
tools/build-engine-desktop.sh builds it, with libcronet.so beside it,
loaded with dlopen() and called through its C ABI exactly as the desktop
shell calls it. No TUN, no protect callback.

It speaks the subset of wb-client's --auto --proxy protocol that op proxy
uses (driver/ops_proxy.go, the `so` desktop): one JSON event per line on
stdout, commands on stdin.

    connect <family>    engine_set_route on that family's route
    disconnect          engine_clear_route
    diag                engine_export_diagnostics
    proxy on|off [port] engine_set_proxy_mode
    stop                clear, shut down, exit

usage: desktop-so.py --so DIR --state-dir D --pack P [--proof-targets a,b]
                     [--proxy-port N] [--experimental]
"""
import argparse
import ctypes
import json
import os
import sys
import time

BUF = 1 << 20


def emit(name, **kv):
    kv["event"] = name
    sys.stdout.write(json.dumps(kv) + "\n")
    sys.stdout.flush()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--so", required=True)
    ap.add_argument("--state-dir", required=True)
    ap.add_argument("--pack", required=True)
    ap.add_argument("--proof-targets", default="")
    ap.add_argument("--proxy-port", type=int, default=0)
    ap.add_argument("--experimental", action="store_true")
    a = ap.parse_args()

    if a.proof_targets:
        with open(os.path.join(a.state_dir, "engine-config.json"), "w") as f:
            json.dump({"connection_check": {"targets": a.proof_targets.split(",")}}, f)

    lib = ctypes.CDLL(os.path.join(a.so, "libdaalcore.so"))
    cp, vp, ci = ctypes.c_char_p, ctypes.c_void_p, ctypes.c_int
    sig = {
        "engine_init": [cp, cp],
        "engine_import_sbp": [cp, vp, ci],
        "engine_resolve_trust_prompt": [cp, ci, vp, ci],
        "engine_available_routes": [vp, ci],
        "engine_set_route": [cp],
        "engine_clear_route": [],
        "engine_export_diagnostics": [vp, ci],
        "engine_set_proxy_mode": [cp, vp, ci],
        "engine_set_experimental_families_enabled": [ci],
        "engine_shutdown": [],
    }
    for name, args in sig.items():
        fn = getattr(lib, name, None)
        if fn is not None:
            fn.argtypes, fn.restype = args, ci
    buf = ctypes.create_string_buffer(BUF)

    def call_out(fn, *args):
        rc = fn(*args, buf, BUF)
        return rc, buf.value.decode() if rc >= 0 else ""

    def js(s):
        try:
            return json.loads(s)
        except Exception:
            return s

    def fatal(stage, err):
        emit("error", stage=stage, error=err)
        sys.exit(1)

    if lib.engine_init(a.state_dir.encode(), b"warn") != 0:
        fatal("init", "engine_init failed")
    rc, diag = call_out(lib.engine_export_diagnostics)
    dd = js(diag)
    emit("init", data_plane=dd.get("data_plane", "") if isinstance(dd, dict) else "", so=a.so)

    rc, v = call_out(lib.engine_import_sbp, a.pack.encode())
    verdict = js(v) if v else {}
    emit("import", rc=rc, verdict=verdict)
    if isinstance(verdict, dict) and verdict.get("Kind") == 1:
        rc, r = call_out(lib.engine_resolve_trust_prompt, verdict["Fingerprint"].encode(), 0)
        emit("trust", rc=rc, verdict=js(r))
        if rc < 0:
            fatal("trust", "trust prompt refused")
    elif rc < 0:
        fatal("import", "import refused")
    if a.experimental:
        lib.engine_set_experimental_families_enabled(1)

    def proxy(args):
        req = {}
        if args:
            req["enabled"] = args[0] != "off"
        if len(args) > 1:
            req["port"] = int(args[1])
        t0 = time.time()
        rc, out = call_out(lib.engine_set_proxy_mode, json.dumps(req).encode())
        st = js(out) if out else {}
        ev = {"answer": st, "rc": rc, "ms": int((time.time() - t0) * 1000)}
        if isinstance(st, dict):
            for k in ("result", "enabled", "listen", "port_moved"):
                ev[k] = st.get(k)
        _, d = call_out(lib.engine_export_diagnostics)
        dd = js(d)
        ev["diag_proxy_mode"] = dd.get("proxy_mode") if isinstance(dd, dict) else None
        return ev

    on = ["on"] + ([str(a.proxy_port)] if a.proxy_port else [])
    st = proxy(on)
    emit("proxy", **st)
    if st.get("result") != "ok":
        fatal("proxy", "engine_set_proxy_mode: %s" % st.get("answer"))
    _, routes = call_out(lib.engine_available_routes)
    emit("routes", routes=js(routes))
    emit("ready")

    why = "eof"
    for line in sys.stdin:
        f = line.split()
        if not f:
            continue
        if f[0] == "connect" and len(f) > 1:
            _, routes = call_out(lib.engine_available_routes)
            rows = (js(routes) or {}).get("routes", [])
            rid = next((r["route_id"] for r in rows if r.get("family") == f[1]), "")
            if not rid:
                emit("set", family=f[1], stage="pick", error="no route of family " + f[1])
                continue
            t0 = time.time()
            rc = lib.engine_set_route(rid.encode())
            ev = {"family": f[1], "route_id": rid, "set_route_ms": int((time.time() - t0) * 1000)}
            if rc != 0:
                ev["stage"], ev["error"] = "set_route", "engine_set_route rc=%d" % rc
            # Which Cronet this process mapped, if any: the one beside
            # the library is the only right answer.
            with open("/proc/self/maps") as m:
                ev["cronet_mapped"] = sorted({l.split()[-1] for l in m if l.rstrip().endswith("libcronet.so")})
            emit("set", **ev)
        elif f[0] == "disconnect":
            rc = lib.engine_clear_route()
            emit("down", error="" if rc == 0 else "rc=%d" % rc, after={})
        elif f[0] == "diag":
            _, d = call_out(lib.engine_export_diagnostics)
            emit("diag", diag=js(d))
        elif f[0] == "proxy":
            emit("proxy", **proxy(f[1:]))
        elif f[0] == "stop":
            why = "stop"
            break
    _, d = call_out(lib.engine_export_diagnostics)
    lib.engine_clear_route()
    lib.engine_shutdown()
    emit("disconnected", why=why, diag=js(d), after={})


if __name__ == "__main__":
    main()
