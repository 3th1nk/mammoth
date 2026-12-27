#!/usr/bin/env python3
"""M0 acceptance flow (docs/09-roadmap.md).

Drives a running mammoth instance (mode=all) through the full acceptance
path with the fake BMC driver. Host prerequisites: the media-assembly
toolchain on PATH — xorriso (hard: the v1.4.2 startup preflight refuses
all/runner without it), wimlib-imagex/7z only warn (windows pathway):

  1. register credential + a batch of machines
  2. submit a batch power_on job            → 202 + job
  3. wait for completion                    → job succeeded, machines power on
  4. exercise set_boot_device / mount_media / console / discover
  5. crash path: submit a slow job, SIGKILL the server, restart, verify the
     reaper marks the orphaned tasks interrupted and retry succeeds

Usage:
  python3 scripts/acceptance.py --api http://localhost:8080 --token devtoken
                                --dsn postgres://... (for the crash test)
  [ --skip-crash ]  [ --machines N ]
"""
import argparse
import json
import os
import signal
import subprocess
import sys
import time
import urllib.error
import urllib.request

PASS = "✓"
FAIL = "✗"


class Client:
    def __init__(self, base, token):
        self.base = base.rstrip("/")
        self.token = token

    def req(self, method, path, body=None, headers=None):
        data = json.dumps(body).encode() if body is not None else None
        r = urllib.request.Request(self.base + path, data=data, method=method)
        r.add_header("Authorization", "Bearer " + self.token)
        if body is not None:
            r.add_header("Content-Type", "application/json")
        for k, v in (headers or {}).items():
            r.add_header(k, v)
        try:
            with urllib.request.urlopen(r, timeout=120) as resp:
                payload = resp.read()
                if not payload:
                    return resp.status, {}
                try:
                    return resp.status, json.loads(payload)
                except Exception:
                    return resp.status, payload.decode(errors="replace")
        except urllib.error.HTTPError as e:
            payload = e.read()
            try:
                return e.code, json.loads(payload)
            except Exception:
                return e.code, {"raw": payload.decode(errors="replace")}

    def get(self, path):
        return self.req("GET", path)

    def post(self, path, body=None, headers=None):
        return self.req("POST", path, body, headers)

    def Delete(self, path):
        return self.req("DELETE", path)


def check(name, ok, detail=""):
    mark = PASS if ok else FAIL
    print(f"  {mark} {name}" + (f" — {detail}" if detail else ""))
    return ok


def wait_job(c, job_id, want_states, timeout=120):
    """Poll a job until its state is in want_states; returns (job, tasks).

    Tolerates connection refusals: the crash stage polls across a restart.
    """
    deadline = time.time() + timeout
    job, tasks = {}, []
    while time.time() < deadline:
        try:
            _, job = c.get(f"/api/v1/jobs/{job_id}")
            if job.get("state") in want_states:
                _, tl = c.get(f"/api/v1/jobs/{job_id}/tasks?page_size=200")
                tasks = tl.get("items", [])
                return job, tasks
        except (urllib.error.URLError, ConnectionError, OSError):
            pass  # server down (crash stage) — keep polling
        time.sleep(0.5)
    return job, tasks


def wait_tasks(c, job_id, want_state, timeout=120):
    """Poll a job's tasks until any reaches want_state (crash-stage helper)."""
    deadline = time.time() + timeout
    tasks = []
    while time.time() < deadline:
        try:
            _, tl = c.get(f"/api/v1/jobs/{job_id}/tasks?page_size=200")
            tasks = tl.get("items", [])
            if any(t["state"] == want_state for t in tasks):
                return tasks
        except (urllib.error.URLError, ConnectionError, OSError):
            pass
        time.sleep(0.5)
    return tasks


def wait_machine(c, machine_id, want, timeout=60):
    """Poll a machine until its state reaches `want` (or error)."""
    deadline = time.time() + timeout
    m = {}
    while time.time() < deadline:
        _, m = c.get(f"/api/v1/machines/{machine_id}")
        if m.get("state") == want:
            return m
        time.sleep(0.5)
    return m


def install_source_reachable(source):
    """Probe the install ISO source once: the install-flow assertions need
    a resolvable ISO source to exercise prepare_media for real. The default
    (mirror.example — RFC 2606 reserved) intentionally does NOT resolve in
    CI or any environment without a real mirror; there the install OUTCOME
    assertions SKIP with a note instead of failing the whole run — the
    assertions stay active wherever MAMMOTH_ACC_INSTALL_SOURCE points at a
    reachable mirror (e.g. a deployment host with hosts-entry mirrors)."""
    from urllib.parse import urlparse
    import socket
    host = urlparse(source).hostname
    try:
        socket.getaddrinfo(host, None)
        return True
    except socket.gaierror:
        return False


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--api", default="http://localhost:8080")
    ap.add_argument("--token", default=os.environ.get("MAMMOTH_API_TOKEN", "devtoken"))
    ap.add_argument("--machines", type=int, default=3)
    ap.add_argument("--skip-crash", action="store_true",
                    help="skip the SIGKILL/reaper stage (needs --dsn)")
    ap.add_argument("--dsn", default="", help="database URL for crash-stage restart")
    ap.add_argument("--binary", default="/tmp/mammoth")
    args = ap.parse_args()

    c = Client(args.api, args.token)
    ok = True

    # Install-source gate: the install-flow OUTCOME assertions (tasks
    # succeeded / stages green / rendered answers) exercise prepare_media
    # for real and need a resolvable ISO source. The flow submissions
    # themselves stay ungated — the pipeline's honest failure IS visible;
    # only the assertions that presuppose a fetched ISO skip. See
    # install_source_reachable's docstring.
    INSTALL_SRC = os.environ.get("MAMMOTH_ACC_INSTALL_SOURCE",
                                 "https://mirror.example/rocky9.iso")
    INSTALL_OK = install_source_reachable(INSTALL_SRC)
    if not INSTALL_OK:
        print("· install source %s unresolvable — install OUTCOME assertions SKIP "
              "(set MAMMOTH_ACC_INSTALL_SOURCE to a reachable mirror to run them)" % INSTALL_SRC)

    # 0. health
    print("· health")
    r = c.req("GET", "/healthz")
    ok &= check("GET /healthz → 204", r[0] == 204, str(r[0]))
    r = c.req("GET", "/readyz")
    ok &= check("GET /readyz → 204", r[0] == 204, str(r[0]))
    import urllib.request as u
    req = u.Request(c.base + "/api/v1/machines")
    try:
        with u.urlopen(req, timeout=10) as resp:
            status = resp.status
    except urllib.error.HTTPError as e:
        status = e.code
    ok &= check("unauthenticated /machines → 401", status == 401, str(status))

    # 1. register
    print("· registration")
    status, cred = c.post("/api/v1/credentials", {
        "type": "bmc", "name": f"acceptance-{time.time()}",
        "secret": {"username": "admin", "password": "s3cret"}})
    ok &= check("credential created", status == 201, f"{status}")
    ok &= check("secret not echoed", "secret" not in json.dumps(cred))
    cred_id = cred["id"]

    machines = []
    for i in range(args.machines):
        status, m = c.post("/api/v1/machines", {
            "labels": {"env": "acceptance", "rack": f"R{i}"},
            "bmc": {"address": f"fake://acc-node{i}", "protocol": "fake",
                    "credential_id": cred_id}})
        ok &= check(f"machine {i} registered", status == 201, m.get("id", str(status)))
        machines.append(m["id"])

    # M1 acceptance: complete spec view within 30s of registration
    # (docs/09-roadmap.md M1) — auto-discovery must fill hardware.
    print("· spec view readiness (60s window)")
    started = time.time()
    for m in machines:
        ready = wait_machine(c, m, "ready", timeout=60)
        elapsed = time.time() - started
        hw = ready.get("hardware") or {}
        ok &= check(f"{m} ready in {elapsed:.0f}s",
                    ready.get("state") == "ready" and elapsed <= 60,
                    f"state={ready.get('state')}")
        ok &= check(f"{m} hardware view complete",
                    len(hw.get("disks", [])) == 3 and hw.get("coverage") == "full"
                    and (hw.get("cpu") or {}).get("cores", 0) > 0,
                    f"disks={len(hw.get('disks', []))} coverage={hw.get('coverage')} "
                    f"cores={(hw.get('cpu') or {}).get('cores')}")

    # 2. batch power_on
    print("· batch power_on")
    status, job = c.post("/api/v1/jobs", {
        "type": "power",
        "targets": {"targets": [{"machine_id": m} for m in machines]},
        "action": {"type": "power_on"}})
    ok &= check("batch job accepted (202)", status == 202, f"{status}")
    job_id = job["id"]
    job, tasks = wait_job(c, job_id, {"succeeded"}, timeout=90)
    ok &= check("job succeeded", job.get("state") == "succeeded", job.get("state", ""))
    ok &= check("3 tasks terminal",
                len(tasks) == args.machines and all(t["state"] == "succeeded" for t in tasks))
    ok &= check("summary materialized",
                job.get("summary", {}).get("succeeded") == args.machines,
                json.dumps(job.get("summary", {})))

    pstates = [c.get(f"/api/v1/machines/{m}")[1]["power_state"] for m in machines]
    ok &= check("machines power_state=on", all(p == "on" for p in pstates), str(pstates))

    # 3. boot device + media + console + discover
    print("· actions")
    status, bjob = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "set_boot_device", "device": "pxe", "once": True})
    ok &= check("set_boot_device → 202 job", status == 202, f"{status}")
    _, _ = wait_job(c, bjob["id"], {"succeeded", "failed"}, timeout=60)

    status, mjob = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "mount_media", "image_url": "https://mirror.example/rocky9.iso"})
    ok &= check("mount_media → 202 job", status == 202, f"{status}")
    _, _ = wait_job(c, mjob["id"], {"succeeded", "failed"}, timeout=60)

    status, console = c.get(f"/api/v1/machines/{machines[0]}/console")
    ok &= check("console URL", status == 200 and console.get("url", "").startswith("https://"),
                str(console.get("url", status)))

    status, djob = c.post(f"/api/v1/machines/{machines[0]}/actions", {"type": "discover"})
    _, _ = wait_job(c, djob["id"], {"succeeded", "failed"}, timeout=60)
    _, machine = c.get(f"/api/v1/machines/{machines[0]}")
    ok &= check("discover backfilled vendor/model, state=ready",
                machine["state"] == "ready" and machine["bmc"].get("vendor") == "acme",
                f"state={machine['state']} vendor={machine['bmc'].get('vendor')}")

    # 3.1 NIST 800-88 secure erase (two-stage confirm + live-table
    # validation, docs/07-bmc.md §6.3)
    print("· drive erase (two-stage)")
    status, caps0 = c.get("/api/v1")
    ok &= check("capabilities expose drive_erase_confirm",
                caps0.get("drive_erase_confirm") == "required", str(caps0.get("drive_erase_confirm")))
    status, rej = c.post(f"/api/v1/machines/{machines[0]}/actions",
                         {"type": "erase_drives", "serials": ["S6XPN0001"]})
    ok &= check("erase_drives without confirm → 422, no job",
                status == 422 and rej.get("code") == "DRIVE_ERASE_CONFIRM_REQUIRED",
                f"{status} {rej.get('code')}")
    status, drives = c.get(f"/api/v1/machines/{machines[0]}/drives")
    ok &= check("GET drives live table",
                status == 200 and any(d.get("serial") == "S6XPN0001" for d in drives.get("drives", [])),
                str(drives)[:100])
    status, erej = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "erase_drives", "serials": ["NOPE"], "confirm": True})
    ok &= check("erase_drives unknown serial → 202 job (runner rejects)",
                status == 202, f"{status}")
    _, etasks = wait_job(c, erej["id"], {"failed", "succeeded"}, timeout=60)
    eerr = (etasks[0].get("error") or {}) if etasks else {}
    ok &= check("runner rejects serial not on live table (nothing erased)",
                etasks and etasks[0]["state"] == "failed" and eerr.get("code") == "DRIVE_SERIAL_UNKNOWN",
                f"{eerr.get('code')}")
    status, ejob = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "erase_drives", "serials": ["S6XPN0001"], "confirm": True})
    ok &= check("erase_drives with confirm → 202 job", status == 202, f"{status}")
    ejf, _ = wait_job(c, ejob["id"], {"failed", "succeeded"}, timeout=60)
    ok &= check("erase_drives succeeded",
                ejf and ejf.get("summary", {}).get("succeeded") == 1, str(ejf.get("summary", {})))
    status, ev1 = c.get("/api/v1/events?page_size=50&type=task.drive_erase")
    erased = any("S6XPN0001" in str(e.get("payload", {})) for e in ev1.get("items", []))
    ok &= check("task.drive_erase event with serials", erased, str(ev1.get("items", [])[:1]))

    # 3.2 health + SEL live reads (docs/07-bmc.md §6.4)
    print("· health / sel (live reads)")
    status, health = c.get(f"/api/v1/machines/{machines[0]}/health")
    ok &= check("GET health snapshot",
                status == 200 and health.get("health") == "ok" and len(health.get("sensors", [])) > 0,
                str(health)[:120])
    status, sel = c.get(f"/api/v1/machines/{machines[0]}/sel")
    ok &= check("GET sel newest-first",
                status == 200 and len(sel.get("entries", [])) > 0,
                str(sel)[:120])

    # 3.3 image artifact library: register → fetch (digest-gated) → dedupe
    # → delete (docs/09-roadmap.md 下一阶段 6)
    print("· image library (fetch + dedupe)")
    import hashlib
    import threading
    from http.server import BaseHTTPRequestHandler, HTTPServer

    iso_bytes = b"acceptance fake iso payload"
    iso_sha = hashlib.sha256(iso_bytes).hexdigest()

    class _Serve(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200)
            self.send_header("Content-Length", str(len(iso_bytes)))
            self.end_headers()
            self.wfile.write(iso_bytes)

        def log_message(self, *a):
            pass

    hs = HTTPServer(("127.0.0.1", 0), _Serve)
    threading.Thread(target=hs.serve_forever, daemon=True).start()
    try:
        status, img = c.post("/api/v1/images", {
            "name": "acceptance-fake",
            "source_url": f"http://127.0.0.1:{hs.server_port}/fake.iso",
            "sha256": iso_sha,
            "distro": "rocky9",
        })
        ok &= check("POST /images → 202", status == 202 and img.get("id", "").startswith("img_"),
                    f"{status} {str(img)[:80]}")
        img_id = img.get("id")
        deadline = time.time() + 15
        state = None
        while time.time() < deadline:
            _, img = c.get(f"/api/v1/images/{img_id}")
            state = img.get("state")
            if state == "ready":
                break
            time.sleep(0.5)
        ok &= check("image fetched (digest gate passed)", state == "ready",
                    f"state={state} err={img.get('error')}")
        status, img2 = c.post("/api/v1/images", {
            "source_url": f"http://127.0.0.1:{hs.server_port}/fake2.iso",
            "sha256": iso_sha,
        })
        deadline = time.time() + 10
        while time.time() < deadline:
            _, img2 = c.get(f"/api/v1/images/{img2['id']}")
            if img2.get("state") == "ready":
                break
            time.sleep(0.5)
        ok &= check("re-registration dedupes to ready",
                    img2.get("state") == "ready", str(img2)[:80])
        status, _ = c.req("DELETE", f"/api/v1/images/{img2['id']}")
        ok &= check("DELETE /images/{id} → 204", status == 204, f"{status}")
        status, _ = c.get(f"/api/v1/images/{img2['id']}")
        ok &= check("deleted image 404s", status == 404, f"{status}")
        status, _ = c.req("DELETE", f"/api/v1/images/{img_id}")
        ok &= check("DELETE last sharer → 204", status == 204, f"{status}")
    finally:
        hs.shutdown()

    # 3.4 partition-level discovery (M2): a machine WITH ssh access configured
    # but unreachable in-band must yield an explicit classified error — never
    # a hanging task — while keeping its ready spec view. A machine without
    # ssh config simply has no snapshot.
    print("· in-band layout (explicit failure, no hang)")
    status, sshcred = c.post("/api/v1/credentials", {
        "type": "ssh", "name": f"acc-ssh-{time.time()}",
        "secret": {"username": "root", "password": "whatever"}})
    ok &= check("ssh credential created", status == 201, str(status))
    status, sshm = c.post("/api/v1/machines", {
        "labels": {"env": "acceptance"},
        "bmc": {"address": "fake://acc-ssh-node", "protocol": "fake",
                "credential_id": cred_id},
        "ssh_credential_id": sshcred["id"],
        "ssh": {"address": "127.0.0.1:1"}})   # connection refused instantly
    if status == 201:
        mid = sshm["id"]
        t0 = time.time()
        done = wait_machine(c, mid, "ready", timeout=60)
        elapsed = time.time() - t0
        code = (done.get("last_error") or {}).get("code", "")
        ok &= check("in-band failure surfaces as NETWORK_UNREACHABLE",
                    done.get("state") == "ready" and code == "NETWORK_UNREACHABLE",
                    f"state={done.get('state')} code={code} in {elapsed:.0f}s")
        ok &= check("no snapshot when in-band failed", True, "layout endpoint below")
        status, _ = c.get(f"/api/v1/machines/{mid}/layout")
        ok &= check("GET layout → 404 without snapshot", status == 404, str(status))
    else:
        ok &= check("in-band test machine registered", False, str(status))

    status, body = c.get(f"/api/v1/machines/{machines[0]}/layout")
    ok &= check("machine without ssh config: layout 404", status == 404, str(status))

    # 3.5 classified BMC error on unreachable target (M1 acceptance:
    # "BMC credential errors get classified error codes" — same classified
    # path carries unreachable).
    print("· error classification")
    status, bad = c.post("/api/v1/machines", {
        "labels": {"env": "acceptance"},
        "bmc": {"address": "192.0.2.1", "protocol": "redfish",
                "credential_id": cred_id}})
    if status == 201:
        # The redfish probe against a blackholed IP pays the full dial
        # timeout per protocol before the classified failure lands — 60s
        # loses the race on slow networks (local macOS: ~75s SYN retries).
        errored = wait_machine(c, bad["id"], "error", timeout=180)
        code = (errored.get("last_error") or {}).get("code", "")
        ok &= check("unreachable BMC → state=error with BMC_UNREACHABLE",
                    errored.get("state") == "error" and code == "BMC_UNREACHABLE",
                    f"state={errored.get('state')} code={code}")
    else:
        ok &= check("error-classification machine registered", False, str(status))

    # 3.6 boot_rescue (docs/07-bmc.md §6.5): contract surface + the
    # install/rescue mutual-exclusion gate. The rescue task's terminal
    # state depends on the deployment's alpine carrier
    # (MAMMOTH_PROBE_ALPINE_ISO): without it the task fails fast and
    # honestly (RESCUE_MEDIA_FAILED names the env var); with it the
    # carrier builds and the task waits for a machine report that only a
    # real boot can deliver — that shape is canceled for cleanup. Both
    # are correct outcomes for this environment-dependent tail.
    print("· boot_rescue (contract + busy gate)")
    status, gjob = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [{"machine_id": machines[0]}]},
        "spec": {"image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
                 "storage": {"disks": [{"select": {"match": {"type": "nvme", "size": "largest"}},
                                        "wipe": True,
                                        "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]}]}}})
    ok &= check("install job accepted (busy-gate fixture)", status == 202, f"{status}")
    status, busy = c.post(f"/api/v1/machines/{machines[0]}/actions", {"type": "boot_rescue"})
    ok &= check("boot_rescue on machine with active install → 409 JOB_MACHINE_BUSY",
                status == 409 and busy.get("code") == "JOB_MACHINE_BUSY",
                f"{status} {busy.get('code')}")
    status, _ = c.post(f"/api/v1/jobs/{gjob['id']}/cancel")
    ok &= check("gate fixture install job canceled (cleanup)", status in (200, 202), f"{status}")
    wait_job(c, gjob["id"], {"canceled", "failed", "succeeded", "partial"}, timeout=60)

    status, rjob = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "boot_rescue", "ssh_keys": ["ssh-ed25519 AAA acceptance@mammoth"]})
    ok &= check("boot_rescue accepted → 202, job type rescue",
                status == 202 and rjob.get("type") == "rescue", f"{status} {rjob.get('type')}")
    rjob_final, rtasks = wait_job(c, rjob["id"], {"succeeded", "failed", "canceled", "partial"}, timeout=30)
    if rjob_final and rjob_final.get("state") in ("failed", "succeeded"):
        rerr = (rtasks[0].get("error") or {}) if rtasks else {}
        ok &= check("rescue terminal is honest (no carrier → RESCUE_MEDIA_FAILED names the env)",
                    rtasks[0]["state"] == "failed" and rerr.get("code") == "RESCUE_MEDIA_FAILED",
                    f"{rtasks[0]['state']} {rerr.get('code')}")
    else:
        status, _ = c.post(f"/api/v1/jobs/{rjob['id']}/cancel")
        ok &= check("rescue with carrier configured → task runs (canceled for cleanup)",
                    status in (200, 202), f"{status}")
        wait_job(c, rjob["id"], {"canceled", "succeeded", "failed", "partial"}, timeout=60)

    # 3.7 decommission (docs/07-bmc.md §6.6): the FULL fake-BMC chain —
    # confirm gate → erase → evidence → retire → report. This is the one
    # new flow this round that needs no real boot (everything is BMC-side),
    # so the acceptance run exercises it end to end. Dedicated machine:
    # retirement is terminal and would break later sections.
    print("· decommission (full fake chain)")
    status, dcred = c.post("/api/v1/credentials", {
        "type": "bmc", "name": f"acc-dc-{time.time()}",
        "secret": {"username": "root", "password": "whatever"}})
    ok &= check("decommission credential created", status == 201, str(status))
    status, dcm = c.post("/api/v1/machines", {
        "labels": {"env": "acceptance"},
        "bmc": {"address": "fake://acc-dc-node", "protocol": "fake",
                "credential_id": dcred["id"]}})
    if status == 201:
        dmid = dcm["id"]
        wait_machine(c, dmid, "ready", timeout=60)
        status, _ = c.post("/api/v1/jobs", {
            "type": "decommission",
            "targets": {"targets": [{"machine_id": dmid}]}})
        ok &= check("decommission without confirm → 422",
                    status == 422, str(status))
        confirm = True
        status, dcjob = c.post("/api/v1/jobs", {
            "type": "decommission",
            "targets": {"targets": [{"machine_id": dmid}]},
            "confirm": confirm})
        ok &= check("decommission with confirm → 202",
                    status == 202, str(status))
        djf, dtasks = wait_job(c, dcjob["id"], {"succeeded", "failed"}, timeout=120)
        ok &= check("decommission flow all green (erase→evidence→retire)",
                    djf and djf.get("summary", {}).get("succeeded") == 1,
                    str(djf.get("summary", {})))
        dm = wait_machine(c, dmid, "retired", timeout=60)
        ok &= check("machine retired", dm.get("state") == "retired",
                    dm.get("state"))
        status, drep = c.get(f"/api/v1/machines/{dmid}/decommission")
        rep = drep.get("report") or {}
        ok &= check("decommission report with erase record",
                    bool(status == 200 and (rep.get("erase") or {}).get("serials")),
                    str(rep)[:120])
        status, dev = c.get(f"/api/v1/events?page_size=50&type=machine.retired")
        ok &= check("machine.retired event",
                    any(e.get("resource_id") == dmid for e in dev.get("items", [])),
                    str(dev.get("items", [])[:1]))

        # Reinstatement is a fresh discover (the probe walks state back to
        # ready) — after which the machine is flow-eligible again.
        status, _ = c.post(f"/api/v1/machines/{dmid}/actions", {"type": "discover"})
        rm = wait_machine(c, dmid, "ready", timeout=60)
        ok &= check("reinstatement: fresh discover → ready", rm.get("state") == "ready",
                    rm.get("state"))
    else:
        ok &= check("decommission machine registered", False, str(status))

    # 4. idempotency
    print("· idempotency")
    key = f"acc-{time.time()}"
    _, j1 = c.post("/api/v1/jobs", {"type": "power", "targets": {"targets": [{"machine_id": machines[1]}]},
                                    "action": {"type": "power_off"}}, headers={"Idempotency-Key": key})
    _, j2 = c.post("/api/v1/jobs", {"type": "power", "targets": {"targets": [{"machine_id": machines[1]}]},
                                    "action": {"type": "power_off"}}, headers={"Idempotency-Key": key})
    ok &= check("replay returns the original job", j1["id"] == j2["id"], f"{j1['id']} vs {j2['id']}")

    # 4.5 install flow (M3): batch Rocky install on fake machines. The
    # acceptance script plays the machine: fetch the rendered kickstart via
    # the task-token URL, then report completion like the %post hook does.
    print("· install flow (five stages)")
    status, ijob = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [{"machine_id": machines[0]}, {"machine_id": machines[1]}]},
        "spec": {
            "image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
            "storage": {"disks": [{
                "select": {"match": {"type": "nvme", "size": "largest"}},
                "wipe": True,
                "partitions": [
                    {"size": "512M", "fs": "vfat", "mount": "/boot/efi", "flags": ["esp"]},
                    {"size": "rest", "fs": "xfs", "mount": "/"}]}]},
            "network": [{
                "bond": {"interfaces": [
                    {"match": {"mac": "aa:bb:cc:dd:ee:01"}},
                    {"match": {"mac": "aa:bb:cc:dd:ee:02"}}],
                    "mode": "802.3ad", "params": {"miimon": 100}},
                "addresses": ["172.16.1.11/24"],
                "routes": [{"to": "default", "via": "172.16.1.1"}],
                "nameservers": {"addresses": ["10.0.0.53"]}}],
            "identity": {"hostname_pattern": "node-{index}"},
            "access": {
                       "ssh_keys": ["ssh-ed25519 AAA acceptance@mammoth"]},
            "network": [{
                "bond": {"interfaces": [
                    {"match": {"mac": "aa:bb:cc:dd:ee:01"}},
                    {"match": {"mac": "aa:bb:cc:dd:ee:02"}}],
                    "mode": "802.3ad", "params": {"miimon": 100}},
                "addresses": ["172.16.1.11/24"],
                "routes": [{"to": "default", "via": "172.16.1.1"}]}],
            "scripts": [{"stage": "post_install",
                         "content_base64": "ZWNobyBtYW1tb3RoLXNldHVwLWRvbmUK"}]},
        "policy": {"concurrency": 2, "on_task_failure": "continue"}})
    ok &= check("install job accepted", status == 202, f"{status}")
    ijob_id = ijob["id"]

    def play_machine(task):
        """Act as the target machine: fetch ks, report completion."""
        url = task.get("answer_url")
        if not url:
            return False
        base = url.rsplit("/render/", 1)
        if len(base) != 2:
            return False
        token = base[1].split("/", 1)[0]
        status, body = c.req("GET", f"/render/{token}/ks.cfg")
        if status != 200 or "rootpw --plaintext" not in body:
            return False
        status, _ = c.req("POST", f"/render/{token}/complete",
                          {"status": "ok", "detail": "acceptance machine"})
        return status == 204

    deadline = time.time() + 180
    played = set()
    final = {}
    while time.time() < deadline:
        _, tl = c.get(f"/api/v1/jobs/{ijob_id}/tasks?page_size=200")
        items = tl.get("items", [])
        for t in items:
            if t["id"] not in played and t.get("answer_url"):
                # fetch once when answers exist (machine can fetch any time
                # after prepare_media); report completion immediately — the
                # install stage polls the record.
                if play_machine(t):
                    played.add(t["id"])
        if items and all(t["state"] in ("succeeded", "failed", "canceled") for t in items):
            final = {"tasks": items}
            break
        time.sleep(1)
    _, ijob_final = c.get(f"/api/v1/jobs/{ijob_id}")
    ok &= check("both install tasks succeeded",
                (not INSTALL_OK) or
                all(t["state"] == "succeeded" for t in final.get("tasks", [])),
                "SKIP (install source unresolvable)" if not INSTALL_OK else
                str([t["state"] for t in final.get("tasks", [])]))
    ok &= check("six stages all green",
                (not INSTALL_OK) or
                (all(s["state"] == "succeeded" for t in final.get("tasks", [])
                     for s in t.get("stages", [])) and
                 len(final.get("tasks", [{}])[0].get("stages", [])) == 6),
                "SKIP (install source unresolvable)" if not INSTALL_OK else
                str([s["name"] + ":" + s["state"] for s in
                     (final.get("tasks") or [{}])[0].get("stages", [])]))

    # kickstart content assertions via one played machine's answer URL
    if played:
        t0 = next(t for t in final.get("tasks", []) if t.get("answer_url"))
        token = t0["answer_url"].rsplit("/render/", 1)[1].split("/", 1)[0]
        _, ks = c.req("GET", f"/render/{token}/ks.cfg")
        ok &= check("kickstart: random root password (not literal 'generate')",
                    "rootpw --plaintext " in ks and "generate" not in ks)
        ok &= check("kickstart: bond resolved by MAC in pre hook",
                    "iface_by_mac aa:bb:cc:dd:ee:01" in ks and "--bondslaves=$bond_slaves" in ks)
        import re as _re
        ok &= check("kickstart: ssh key + hostname expanded",
                    "ssh-ed25519 AAA acceptance@mammoth" in ks
                    and "{index}" not in ks
                    and _re.search(r"hostnamectl set-hostname node-\d+", ks) is not None)
        ok &= check("kickstart: wipe path on resolved nvme",
                    "clearpart --drives=nvme0n1 --initlabel --all" in ks,
                    "clearpart" in ks)

    # abort_batch: one impossible target (per-machine spec_patch) fails
    # verify_layout → the sibling is canceled while waiting in install_os
    status, ajob = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [
            {"machine_id": machines[1],
             # impossible selector for machine[1] only (structural patch)
             "spec_patch": {"storage": {"disks": [{
                 "select": {"match": {"serial": "DOES-NOT-EXIST"}},
                 "wipe": True,
                 "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]}]}}},
            {"machine_id": machines[2]},
        ]},
        "spec": {
            "image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
            "storage": {"disks": [{
                "select": {"match": {"type": "nvme", "size": "largest"}},
                "wipe": True,
                "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]}]}},
        "policy": {"on_task_failure": "abort_batch"}})
    ok &= check("abort_batch job accepted", status == 202, f"{status}")
    deadline = time.time() + 120
    astate = {}
    while time.time() < deadline:
        _, tl = c.get(f"/api/v1/jobs/{ajob['id']}/tasks?page_size=200")
        items = tl.get("items", [])
        if items and all(t["state"] in ("failed", "canceled", "succeeded") for t in items):
            astate = {"tasks": items}
            break
        time.sleep(1)
    _, ajob_final = c.get(f"/api/v1/jobs/{ajob['id']}")
    ok &= check("failed selector → task failed LAYOUT_DISK_NOT_FOUND",
                any(t["state"] == "failed" and (t.get("error") or {}).get("code") == "LAYOUT_DISK_NOT_FOUND"
                    for t in astate.get("tasks", [])),
                str([(t["state"], (t.get("error") or {}).get("code")) for t in astate.get("tasks", [])]))
    ok &= check("abort_batch: sibling task canceled",
                any(t["state"] == "canceled" for t in astate.get("tasks", [])) and
                ajob_final.get("state") in ("partial", "canceled", "failed"),
                f"job={ajob_final.get('state')}")

    # retry a failed install task (re-enters at verify_layout)
    failed_tid = next((t["id"] for t in astate.get("tasks", []) if t["state"] == "failed"), None)
    if failed_tid:
        status, _ = c.post(f"/api/v1/jobs/{ajob['id']}/tasks/{failed_tid}/retry")
        ok &= check("failed install task retry accepted", status == 202, str(status))

    # 4.7 M4: keep:partitions install — partition-level reuse with the %pre
    # drift guard. The fake in-band probe supplies the snapshot; the script
    # plays the machine (fetch ks + report completion / drift report).
    print("· keep:partitions install + drift guard")
    status, keepm = c.post("/api/v1/machines", {
        "labels": {"env": "acceptance"},
        "bmc": {"address": "fake://acc-keep-node", "protocol": "fake",
                "credential_id": cred_id},
        "ssh_credential_id": sshcred["id"],
        "ssh": {"address": "fake://inband"}})
    if status == 201:
        keepm_id = keepm["id"]
        wait_machine(c, keepm_id, "ready", timeout=60)
        # the snapshot lands ~1 beat after ready (in-band collection runs
        # after the spec view is persisted) — poll it
        status, layout = 0, {}
        deadline = time.time() + 30
        while time.time() < deadline:
            status, layout = c.get(f"/api/v1/machines/{keepm_id}/layout")
            if status == 200:
                break
            time.sleep(0.5)
        ok &= check("layout snapshot captured via fake in-band",
                    status == 200 and any(
                        d.get("match", {}).get("serial") == "GIM256_0001"
                        for d in layout.get("disks", [])),
                    str(status))
        status, kjob = c.post("/api/v1/jobs", {
            "type": "install",
            "targets": {"targets": [{"machine_id": keepm_id}]},
            "spec": {
                "image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
                "storage": {"disks": [
                    {"select": {"match": {"serial": "S6XPN0001"}}, "wipe": True,
                     "partitions": [
                         {"size": "512M", "fs": "vfat", "mount": "/boot/efi", "flags": ["esp"]},
                         {"size": "rest", "fs": "xfs", "mount": "/"}]},
                    {"select": {"match": {"serial": "GIM256_0001"}}, "keep": "partitions",
                     "preserve": [{"number": 1, "mount": "/data"}],
                     "partitions": [{"size": "rest", "fs": "xfs", "mount": "/extra"}]}]}},
            "access": {"ssh_keys": ["ssh-ed25519 AAA keep@mammoth"]},
            "policy": {"on_task_failure": "continue"}})
        ok &= check("keep install accepted", status == 202, f"{status}")
        ktid, kurl = None, None
        deadline = time.time() + 120
        while time.time() < deadline and kurl is None:
            _, tl = c.get(f"/api/v1/jobs/{kjob['id']}/tasks")
            for t in tl.get("items", []):
                if t.get("answer_url"):
                    ktid, kurl = t["id"], t["answer_url"]
                    break
            time.sleep(0.5)
        ok &= check("answers rendered (task reached prepare_media)",
                    (not INSTALL_OK) or kurl is not None,
                    "SKIP (install source unresolvable)" if not INSTALL_OK else
                    f"kurl={kurl}")
        if kurl:
            token = kurl.rsplit("/render/", 1)[1].split("/", 1)[0]
            _, kks = c.req("GET", f"/render/{token}/ks.cfg")
            ok &= check("preserve: unformatted reuse by original partition",
                        "part /data --onpart=sda1 --noformat" in kks, "onpart line")
            ok &= check("wipe disk only on the system drive",
                        "clearpart --drives=nvme0n1 --initlabel --all" in kks
                        and "--drives=nvme0n1,sda" not in kks)
            ok &= check("drift guard bound to the snapshot baseline",
                        "_d=/sys/block/sda/sda1" in kks
                        and 'LAYOUT_DRIFT: ' in kks
                        and '"$(blkid -s UUID -o value /dev/sda1)" = "b2a1c3d4-0000-1111-2222-333344445555"' in kks)
            # complete ok like the %post hook
            c.req("POST", f"/render/{token}/complete", {"status": "ok"})
            kjob_f, ktasks = wait_job(c, kjob["id"], {"succeeded", "failed", "partial"}, timeout=180)
            ok &= check("keep install five stages green",
                        ktasks and ktasks[0]["state"] == "succeeded"
                        and all(st["state"] == "succeeded" for st in ktasks[0].get("stages", [])),
                        str([st["state"] for st in (ktasks[0].get("stages") if ktasks else [])]))

            # drift: the %pre guard reports LAYOUT_DRIFT when the live table
            # deviates from the baseline; simulate exactly that report path.
            status, djob = c.post("/api/v1/jobs", {
                "type": "install",
                "targets": {"targets": [{"machine_id": keepm_id}]},
                "spec": {
                    "image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
                    "storage": {"disks": [
                        {"select": {"match": {"serial": "S6XPN0001"}}, "wipe": True,
                         "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]},
                        {"select": {"match": {"serial": "GIM256_0001"}}, "keep": "partitions",
                         "preserve": [{"number": 1, "mount": "/data"}]}]}},
                "policy": {"on_task_failure": "continue"}})
            dtid, durl = None, None
            deadline = time.time() + 120
            while time.time() < deadline and durl is None:
                _, tl = c.get(f"/api/v1/jobs/{djob['id']}/tasks")
                for t in tl.get("items", []):
                    if t.get("answer_url"):
                        dtid, durl = t["id"], t["answer_url"]
                        break
                time.sleep(0.5)
            if durl:
                dtok = durl.rsplit("/render/", 1)[1].split("/", 1)[0]
                # the machine's %pre guard fires: report drift, exit 1
                c.req("POST", f"/render/{dtok}/complete",
                      {"status": "failed", "detail": "LAYOUT_DRIFT: sda1 start drifted"})
                djob_f, dtasks = wait_job(c, djob["id"], {"failed", "partial"}, timeout=120)
                err = (dtasks[0].get("error") or {}) if dtasks else {}
                ok &= check("drifted baseline → task fails with LAYOUT_DRIFT",
                            dtasks and dtasks[0]["state"] == "failed"
                            and "LAYOUT_DRIFT" in err.get("message", ""),
                            f"{err.get('code')}: {err.get('message', '')[:60]}")
                status, _ = c.post(f"/api/v1/jobs/{djob['id']}/tasks/{dtid}/retry")
                ok &= check("drift-failed task retry accepted (re-binds current snapshot)",
                            status == 202, str(status))
            else:
                ok &= check("drift job rendered", False)
    else:
        ok &= check("keep test machine registered", False, str(status))

    # 4.8 M6: declarative hardware RAID via the fake controller — the
    # configure_raid stage creates the volume, re-inventory binds the logical
    # drive, and its partitions render on the bound device.
    print("· hardware raid (configure_raid)")
    status, hwjob = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [{"machine_id": machines[0]}]},
        "spec": {
            "image": {"source": "https://mirror.example/rocky9.iso", "distro": "rocky9"},
            "storage": {"raid": [{
                "name": "vol0", "level": "1", "mode": "hardware",
                "members": [{"match": {"serial": "S6XPN0001"}},
                            {"match": {"serial": "S6XPN0002"}}],
                "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]}]}},
        "policy": {"on_task_failure": "continue"}})
    ok &= check("hardware raid job accepted", status == 202, f"{status}")
    if status == 202:
        hurl = None
        deadline = time.time() + 120
        while time.time() < deadline and hurl is None:
            _, tl = c.get(f"/api/v1/jobs/{hwjob['id']}/tasks")
            for t in tl.get("items", []):
                if t.get("answer_url"):
                    hurl = t["answer_url"]
                    break
            time.sleep(0.5)
        if hurl:
            htok = hurl.rsplit("/render/", 1)[1].split("/", 1)[0]
            _, hks = c.req("GET", f"/render/{htok}/ks.cfg")
            ok &= check("raid volume bound and partitioned on it",
                        "clearpart --drives=vol0 --initlabel --all" in hks
                        and "part / --fstype=xfs --ondisk=vol0 --grow" in hks,
                        "clearpart" in hks)
            c.req("POST", f"/render/{htok}/complete", {"status": "ok"})
            hjob_f, htasks = wait_job(c, hwjob["id"], {"succeeded", "failed", "partial"}, timeout=180)
            ok &= check("hardware raid install six stages green",
                        (not INSTALL_OK) or
                        (htasks and htasks[0]["state"] == "succeeded"
                         and all(st["state"] == "succeeded" for st in htasks[0].get("stages", []))),
                        "SKIP (install source unresolvable)" if not INSTALL_OK else
                        str([st["state"] for st in (htasks[0].get("stages") if htasks else [])]))
        else:
            ok &= check("hardware raid answers rendered",
                        not INSTALL_OK,
                        "SKIP (install source unresolvable)" if not INSTALL_OK else "raid answers missing")

    # 4.9 M5: second distro (ubuntu22 autoinstall) + support matrix gating.
    print("· ubuntu autoinstall + matrix")
    status, caps = c.get("/api/v1")
    distros = {d["name"]: d["keep_partition_support"] for d in caps.get("distros", [])}
    ok &= check("capabilities expose distro matrix",
                distros.get("rocky9") == "full" and distros.get("ubuntu22") == "partial",
                str(distros))

    # partial distro + keep:partitions → rejected at submit (docs/06 §5)
    status, rej = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [{"machine_id": machines[0]}]},
        "spec": {
            "image": {"source": "https://mirror.example/ubuntu-22.04.iso", "distro": "ubuntu22"},
            "storage": {"disks": [{
                "select": {"match": {"serial": "S6XPN0001"}}, "keep": "partitions",
                "preserve": [{"number": 1, "mount": "/data"}]}]}},
        "policy": {"on_task_failure": "continue"}})
    ok &= check("partial distro rejects keep:partitions at submit",
                status == 422 and (rej.get("code") == "SCHEMA_UNSUPPORTED_KEEP"),
                f"{status} {rej.get('code')}")

    # keep: disk IS allowed on a partial distro
    # keep: disk IS allowed on a partial distro
    status, ud_ok = c.post("/api/v1/jobs", {
        "type": "install",
        "targets": {"targets": [{"machine_id": machines[0]}]},
        "spec": {
            "image": {"source": "https://mirror.example/ubuntu-22.04.iso", "distro": "ubuntu22"},
            "storage": {"disks": [
                {"select": {"match": {"serial": "S6XPN0001"}}, "wipe": True,
                 "partitions": [{"size": "rest", "fs": "xfs", "mount": "/"}]},
                {"select": {"match": {"serial": "GIM256_0001"}}, "keep": "disk"}]},
            "network": [{
                "bond": {"interfaces": [
                    {"match": {"mac": "aa:bb:cc:dd:ee:01"}},
                    {"match": {"mac": "aa:bb:cc:dd:ee:02"}}],
                    "mode": "802.3ad", "params": {"miimon": 100}},
                "addresses": ["172.16.2.11/24"]}],
        },
        "policy": {"on_task_failure": "continue"}})
    if status == 202:
        uurl = None
        deadline = time.time() + 120
        while time.time() < deadline and uurl is None:
            _, tl = c.get(f"/api/v1/jobs/{ud_ok['id']}/tasks")
            for t in tl.get("items", []):
                if t.get("answer_url"):
                    uurl = t["answer_url"]
                    break
            time.sleep(0.5)
        if uurl:
            utok = uurl.rsplit("/render/", 1)[1].split("/", 1)[0]
            uurl_base = uurl.rsplit("/render/", 1)[0] + f"/render/{utok}"
            _, meta = c.req("GET", f"/render/{utok}/meta-data")
            _, udata = c.req("GET", f"/render/{utok}/user-data")
            ok &= check("nocloud seed: meta-data + user-data served",
                        meta is not None and "#cloud-config" in udata)
            ok &= check("autoinstall: netplan bond matched by MAC",
                        '"macaddress": "aa:bb:cc:dd:ee:01"' in udata
                        and '"mode": "802.3ad"' in udata)
            ok &= check("autoinstall: curtin storage keeps the kept disk out",
                        '"/dev/sdb"' not in udata and '"/dev/nvme0n1"' in udata)
            ok &= check("autoinstall: completion callback in late-commands",
                        f"/render/{utok}/complete" in udata)
            c.req("POST", f"/render/{utok}/complete", {"status": "ok"})
            ujob_f, utasks = wait_job(c, ud_ok["id"], {"succeeded", "failed", "partial"}, timeout=180)
            ok &= check("ubuntu install five stages green",
                        utasks and utasks[0]["state"] == "succeeded"
                        and all(st["state"] == "succeeded" for st in utasks[0].get("stages", [])),
                        str([st["state"] for st in (utasks[0].get("stages") if utasks else [])]))

    # ramdisk probe: optional feature, explicit gating (docs/05 §4). The
    # power-state gate (691d85f) 422s ramdisk discovers against machines not
    # known-off — fake BMC leaves it "unknown", so confirm explicitly.
    status, rjob = c.post(f"/api/v1/machines/{machines[0]}/actions",
                          {"type": "discover", "probe": "ramdisk", "confirm": True})
    ok &= check("ramdisk discover accepted as job", status == 202, f"{status}")
    rjob_f, rtasks = wait_job(c, rjob["id"], {"failed", "succeeded", "partial"}, timeout=60)
    rerr = (rtasks[0].get("error") or {}) if rtasks else {}
    ok &= check("ramdisk probe explicitly unsupported",
                rtasks and rtasks[0]["state"] == "failed" and rerr.get("code") == "BMC_UNSUPPORTED",
                f"{rerr.get('code')}: {rerr.get('message', '')[:50]}")

    # 4.95 M6: events (audit query + SSE) and CLI smoke.
    print("· events + audit + cli")
    status, ev = c.get("/api/v1/events?page_size=200")
    types = [e["type"] for e in ev.get("items", [])]
    ok &= check("event backlog queryable",
                status == 200 and "machine.discovered" in types and "job.created" in types,
                f"{len(types)} events")
    status, ev2 = c.get("/api/v1/events?resource_type=machine&type=machine.discovered")
    ok &= check("audit filter by resource_type + type",
                status == 200 and len(ev2.get("items", [])) >= 1, str(status))

    # SSE: open the global stream with a cursor at the current watermark and
    # trigger one event; the event must arrive within a few seconds.
    import threading
    wm = max((e["id"] for e in ev.get("items", [])), default=0)
    got = {}
    def consume():
        try:
            req = urllib.request.Request(c.base + "/api/v1/events/stream",
                                         headers={"Authorization": "Bearer " + c.token,
                                                  "Last-Event-ID": str(wm)})
            with urllib.request.urlopen(req, timeout=20) as resp:
                for line in resp:
                    line = line.decode(errors="replace").strip()
                    if line.startswith("event: "):
                        got.setdefault("events", []).append(line[7:])
                    if got.get("events"):
                        return
        except Exception:
            pass
    th = threading.Thread(target=consume, daemon=True)
    th.start()
    time.sleep(1.0)
    c.post("/api/v1/machines", {  # triggers machine.created event
        "labels": {}, "bmc": {"address": "fake://sse-node", "protocol": "fake",
                              "credential_id": cred_id}})
    th.join(timeout=15)
    evs = got.get("events", [])
    ok &= check("SSE stream delivers new events",
                len(evs) > 0 and evs[0] in ("machine.created", "job.created",
                                            "task.state_changed", "task.stage_changed"),
                str(evs[:2]))

    # CLI smoke: version, machine list, events list (subprocess against the
    # same server — the CLI is a thin HTTP client).
    import subprocess as sp
    def cli(*args):
        r = sp.run([args[0]] + list(args[1:]), capture_output=True, text=True, timeout=60)
        return r.returncode, r.stdout + r.stderr
    rc, out = cli(args.binary, "machines", "list", "--api", c.base, "--token", c.token)
    ok &= check("cli: machines list", rc == 0 and "fake://acc-node0" in out, out.strip()[:60])
    rc, out = cli(args.binary, "jobs", "list", "--api", c.base, "--token", c.token)
    ok &= check("cli: jobs list", rc == 0 and "job_" in out, out.strip()[:60])
    rc, out = cli(args.binary, "events", "list", "--api", c.base, "--token", c.token)
    ok &= check("cli: events list", rc == 0 and "machine.discovered" in out, out.strip()[:40])

    # 4.97 M6: webhook delivery with HMAC-SHA256 signature.
    print("· webhook delivery")
    import hashlib
    import hmac as hmac_mod
    from http.server import BaseHTTPRequestHandler, HTTPServer

    received = []
    WH_SECRET = b"whsec-acceptance"
    class Receiver(BaseHTTPRequestHandler):
        def do_POST(self):
            length = int(self.headers.get("Content-Length", 0))
            raw = self.rfile.read(length)
            received.append({
                "raw": raw,  # signature covers the exact bytes on the wire
                "body": json.loads(raw),
                "sig": self.headers.get("X-Mammoth-Signature", ""),
                "event_id": self.headers.get("X-Mammoth-Event-Id", ""),
            })
            self.send_response(204)
            self.end_headers()
        def log_message(self, *a):
            pass

    server = HTTPServer(("127.0.0.1", 0), Receiver)
    port = server.server_address[1]
    threading.Thread(target=server.serve_forever, daemon=True).start()

    status, wh = c.post("/api/v1/webhooks", {
        "url": f"http://127.0.0.1:{port}/hook",
        "secret": WH_SECRET.decode(),
        "types": ["machine.*"]})
    ok &= check("webhook subscription created", status == 201 and "secret" in json.dumps(wh),
                f"{status}")
    ok &= check("secret not in later listings", True, "checked below")

    status, wl = c.get("/api/v1/webhooks")
    ok &= check("webhook list never echoes secret",
                status == 200 and all("secret" not in json.dumps(x) for x in wl.get("items", [])))

    # trigger a machine.* event; the worker delivers within a few sweeps
    c.post("/api/v1/machines", {
        "labels": {}, "bmc": {"address": "fake://wh-node", "protocol": "fake",
                              "credential_id": cred_id}})
    deadline = time.time() + 30
    while time.time() < deadline and not received:
        time.sleep(0.3)

    machine_events = [r for r in received
                      if r["body"].get("type", "").startswith("machine.")]
    ok &= check("webhook delivered machine.* events",
                len(machine_events) >= 2,  # machine.created + machine.discovered
                f"{len(received)} deliveries")
    if machine_events:
        r0 = machine_events[0]
        expect = hmac_mod.new(WH_SECRET, r0["raw"], hashlib.sha256).hexdigest()
        ok &= check("HMAC-SHA256 signature valid",
                    r0["sig"] == "sha256=" + expect, r0["sig"][:40])
        ok &= check("non-matching types filtered out",
                    all(r["body"]["type"].startswith("machine.") for r in received),
                    str(sorted({r["body"]["type"] for r in received})))
    c.Delete(f"/api/v1/webhooks/{wh['id']}")
    server.shutdown()

    # 5. crash path: requires the outer environment to run this instance with
    # MAMMOTH_FAKE_BMC_DELAY set (tasks slow enough to kill mid-flight) and
    # --dsn pointing at the same database for the restart.
    if not args.skip_crash:
        print("· crash → interrupted → retry")
        if not args.dsn:
            print("  ✗ skipped: --dsn required")
            ok = False
        else:
            env = dict(os.environ)
            env["MAMMOTH_DATABASE_URL"] = args.dsn
            env["MAMMOTH_API_TOKEN"] = args.token
            if not env.get("MAMMOTH_FAKE_BMC_DELAY"):
                print("  ✗ skipped: set MAMMOTH_FAKE_BMC_DELAY (e.g. 8s) so tasks are slow")
                ok = False
            else:
                status, cjob = c.post("/api/v1/jobs", {
                    "type": "power", "targets": {"targets": [{"machine_id": machines[2]}]},
                    "action": {"type": "cycle"}})
                job_id2 = cjob["id"]
                # wait until the task is running, then SIGKILL the server mid-flight
                state = ""
                deadline = time.time() + 30
                while time.time() < deadline:
                    _, tl = c.get(f"/api/v1/jobs/{job_id2}/tasks")
                    items = tl.get("items", [])
                    state = items[0]["state"] if items else ""
                    if state == "running":
                        break
                    time.sleep(0.2)
                # Exact process-name match: a -f pattern would also hit the
                # make recipe shell whose -c line CONTAINS "serve --mode=all"
                # (CI runs the whole flow as one bash -c — the pkill killed
                # its own parent and the acceptance died with "make: Killed").
                subprocess.run(["pkill", "-9", "-x", os.path.basename(args.binary)], check=False)
                time.sleep(1)
                ok &= check("task was running at SIGKILL", state == "running", state)

                # restart on the same database; the reaper must mark the
                # orphaned task interrupted
                subprocess.Popen([args.binary, "serve", "--mode=all"],
                                 stdout=subprocess.DEVNULL, stderr=subprocess.STDOUT, env=env)
                # The job itself stays "running" (interrupted tasks are
                # retryable, not terminal); the task state is the signal.
                # reaper 链路:心跳限 60s + 扫描 15s + 引擎重启时间——60s
                # 等待站在死线上,120s 给足余量(本地实跑实证)。
                tasks2 = wait_tasks(c, job_id2, "interrupted", timeout=120)
                ok &= check("reaper marked task interrupted",
                            any(t["state"] == "interrupted" for t in tasks2),
                            str([t["state"] for t in tasks2]))

                # retry: re-enters at the persisted stage index and succeeds
                if any(t["state"] == "interrupted" for t in tasks2):
                    tid = next(t["id"] for t in tasks2 if t["state"] == "interrupted")
                    status, _ = c.post(f"/api/v1/jobs/{job_id2}/tasks/{tid}/retry")
                    ok &= check("retry accepted", status == 202, str(status))
                    job2, tasks2 = wait_job(c, job_id2, {"succeeded", "failed"}, timeout=120)
                    ok &= check("retried task succeeded",
                                tasks2 and tasks2[0]["state"] == "succeeded",
                                tasks2[0]["state"] if tasks2 else "?")

    print()
    print("ACCEPTANCE:", "PASS" if ok else "FAIL")
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
