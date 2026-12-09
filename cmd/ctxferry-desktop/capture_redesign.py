#!/usr/bin/env python3
"""Capture the reformed native desktop (ADR 0004/0005 IA) with isolated synthetic Workspace data."""

import argparse
import base64
import hashlib
import http.server
import json
import os
from pathlib import Path
import socket
import sqlite3
import subprocess
import tempfile
import threading
import time

DESKTOP = Path(__file__).resolve().parent
REPO = DESKTOP.parents[1]
REMOTE = "https://github.com/example/redesign.git"
SENTINEL = "synthetic-provider-session-not-a-secret"
DEVICE_OVERLAY = "workstation-rules"
DEVICE_BODY = "# Workstation rules\n\n- Use the local preview database on this workstation."
# The bw fixture (tests/testdata/bw) serves one synthetic entry for this item.
BW_ITEM = "32f7cf3b-cb32-4944-8eeb-17d088b5a588"
BW_VALUE = "ctxferry-synthetic-entry-value"
BW_SESSION = "ctxferry-synthetic-provider-session"


def run(*args, **kwargs):
    return subprocess.check_output(args, text=True, **kwargs).strip()


def wait_for(check, timeout=25):
    until = time.monotonic() + timeout
    while time.monotonic() < until:
        try:
            if result := check():
                return result
        except (ConnectionError, FileNotFoundError, OSError):
            pass
        time.sleep(0.1)
    raise AssertionError("Timed out waiting for " + check.__name__)


class Metadata(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/repos/example/redesign" or self.headers.get("Authorization") != "Bearer synthetic-git":
            self.send_error(404)
            return
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b'{"id":42,"full_name":"example/redesign","private":true}')

    def log_message(self, *args):
        pass


class Window:
    def __init__(self, endpoint, images, states):
        self.endpoint = str(endpoint)
        self.images = images
        self.states = states

    def call(self, method, **params):
        with socket.socket(socket.AF_UNIX) as conn:
            conn.settimeout(25)
            conn.connect(self.endpoint)
            request = json.dumps({"id": 1, "method": method, "params": params})
            conn.sendall(request.encode() + b"\n")
            line = conn.makefile("rb").readline()
            if not line:
                raise ConnectionError("The desktop closed its automation connection")
            reply = json.loads(line)
        if "error" in reply:
            if reply["error"]["code"] == "no_window":
                raise ConnectionError("Native window is not ready")
            raise AssertionError(reply["error"])
        return reply["result"]

    def nodes(self):
        return self.call("tree")["nodes"]

    def label(self, text, timeout=25):
        def find():
            return next((node for node in self.nodes() if node.get("label") == text), None)
        try:
            return wait_for(find, timeout)
        except AssertionError:
            names = sorted({n.get("label", "") for n in self.nodes() if n.get("label")})
            raise AssertionError(f"no element labelled {text!r}; present: {names}") from None

    def nav(self, name, expect=None):
        """Click a sidebar destination, whose label may carry its badge."""
        def find():
            return next((n for n in self.nodes() if n.get("bounds", {}).get("x", 999) < 30 and n.get("bounds", {}).get("y", 0) > 40 and
                         (n.get("label") == name or n.get("label", "").startswith((name + " " + name + ":", name + " · ")))), None)
        try:
            node = wait_for(find, 10)
        except AssertionError:
            rail = [(n.get("label"), n.get("bounds")) for n in self.nodes() if n.get("bounds", {}).get("x", 999) < 80]
            raise AssertionError(f"no destination {name!r}; rail: {rail}") from None
        self.call("act", id=node["id"], action="press")
        time.sleep(0.3)
        if expect and not any(n.get("label") == expect for n in self.nodes()):
            time.sleep(0.5)
            self.call("act", id=find()["id"], action="press")
            time.sleep(0.3)

    def reveal(self, text):
        node = self.label(text)
        self.call("act", id=node["id"], action="scrollIntoView")
        time.sleep(0.3)

    def has(self, text):
        return any(node.get("label") == text for node in self.nodes())

    def click(self, text):
        node = self.label(text)
        self.call("act", id=node["id"], action="scrollIntoView")
        time.sleep(0.2)
        self.call("act", id=node["id"], action="press")
        time.sleep(0.2)

    def label_prefix(self, prefix):
        return wait_for(lambda: next((node for node in self.nodes() if node.get("label", "").startswith(prefix)), None))

    def click_prefix(self, prefix):
        node = self.label_prefix(prefix)
        self.call("act", id=node["id"], action="scrollIntoView")
        time.sleep(0.2)
        self.call("act", id=node["id"], action="press")
        time.sleep(0.2)

    def scroll_to_bottom(self):
        page = self.label("Page content")
        bounds = page["bounds"]
        for _ in range(4):
            self.call("input", events=[{"type": "wheel", "x": bounds["x"] + bounds["width"] / 2,
                                        "y": bounds["y"] + bounds["height"] / 2, "dy": 1200}])
            time.sleep(0.15)

    def set_value(self, label, text):
        field = self.label(label)
        self.call("act", id=field["id"], action="setValue", text=text)

    def capture(self, root, name, state):
        nodes = self.nodes()
        assert SENTINEL not in json.dumps(nodes)
        assert all(node["role"] != "webView" for node in nodes)
        native = self.call("windows")["windows"][0]
        assert native["kind"] == "content" and native["visible"], native
        frame = self.call("capture")
        png = base64.b64decode(frame["png"])
        assert png.startswith(b"\x89PNG\r\n\x1a\n")
        path = root / (name + ".png")
        path.write_bytes(png)
        self.images[name] = {"sha256": hashlib.sha256(png).hexdigest(),
                             "width": frame["width"], "height": frame["height"], "state": state}


def cli_fixture(root, server_port, binary, home, store):
    origin = root / "remote.git"
    run("git", "init", "--bare", "--quiet", origin)
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "GH_TOKEN": "synthetic-git",
           "CTXFERRY_TEST_API": f"http://127.0.0.1:{server_port}", "CTXFERRY_TEST_REMOTE": str(origin)}
    if "TMPDIR" in os.environ:
        env["TMPDIR"] = os.environ["TMPDIR"]
    checkout = {"a": root / "peer-checkout", "b": root / "atlas-api"}
    data = {"a": root / "peer-workspace", "b": root / "workspace"}
    for directory in checkout.values():
        directory.mkdir()
        run("git", "init", "-q", directory)
        run("git", "-C", directory, "-c", "user.email=synthetic@example.invalid", "-c", "user.name=Synthetic",
            "commit", "-q", "--allow-empty", "-m", "Synthetic fixture")

    envs = {"a": env, "b": env}

    def call(side, *args, cwd=None):
        proc = subprocess.run([binary, "--data-dir", data[side], "--json", *args],
                              cwd=cwd or checkout[side], env=envs[side], capture_output=True)
        wire = json.loads(proc.stdout or proc.stderr)
        assert wire["ok"] and proc.returncode == 0, (args, wire)
        return wire.get("data")

    def exec_result(side, *args):
        proc = subprocess.run([binary, "--data-dir", data[side], "--json", "exec", *args],
                              cwd=checkout[side], env=envs[side], capture_output=True, text=True)
        result = json.loads(proc.stdout.strip().splitlines()[-1])
        assert result["type"] == "result" and result["origin"] == "child", result
        return result

    def document(side, name, title, body, prior=None):
        source = root / (side + "-document.md")
        source.write_text(body)
        update = ["--if-revision", prior["revision"]] if prior else []
        return call(side, "context", "put", name, *update, "--title", title,
                    "--summary", "How the preview environment is deployed", "--file", str(source))["document"]

    call("a", "init")
    call("a", "project", "bind", ".", "--slug", "atlas-api", "--summary", "Atlas public API")
    call("a", "project", "tag", "add", "dotnet", "backend")
    call("a", "project", "remote", "add", "git@gitlab.example.com:platform/atlas-api.git")
    web = root / "web-a"
    web.mkdir()
    call("a", "project", "bind", str(web), "--slug", "atlas-web", "--summary", "Atlas web frontend")
    call("a", "project", "link", "add", "atlas-web", "--purpose", "Frontend used for end-to-end checks")
    resource = call("a", "resource", "add", "postgres-primary", "--purpose", "Preview database",
                    "--endpoint", "postgres://atlas@db.example.com:5432/atlas", "--attr", "engine=postgres16")["resource"]
    call("a", "provider", "add", "synthetic", "--provider", "infisical", "--method", "universal-auth",
         "--backend-project", "synthetic-backend", "--environment", "dev")
    call("a", "secret", "bind", "password", "--from", "infisical://synthetic/db#DATABASE_PASSWORD",
         "--resource", "postgres-primary", "--purpose", "Preview database login")
    call("a", "env", "set", "LOG_LEVEL", "info")
    call("a", "env", "set", "DATABASE_URL", "{{res.postgres-primary.url}}")
    call("a", "env", "set", "--variant", "staging", "--branch", "staging/*", "LOG_LEVEL", "debug")
    call("a", "env", "set", "--variant", "staging", "PGPASSWORD", "{{secret.postgres-primary:password}}")
    call("a", "env", "auto", "add", "go", "test")
    rules = root / "house-rules.md"
    rules.write_text("# House rules\n\n- Run `go test ./...` before proposing a change.\n- Never print the database password.\n")
    call("a", "context", "put", "house-rules", "--overlay", "--title", "House rules", "--file", str(rules))
    base = document("a", "deployment-runbook", "Deployment runbook", "# Deployment\n\n1. Review the candidate.\n2. Deploy the preview.\n")

    skill = root / "skill"
    skill.mkdir()
    (skill / "SKILL.md").write_text("---\nname: release-notes\nlicense: MIT\n---\n# Release notes\n\nInstalled version.\n")
    (skill / "template.md").write_text("# Candidate template\n")
    call("a", "skill", "add", "--share", "private", "--local", str(skill))
    call("a", "skill", "group", "set", "project:atlas-api", "release-notes")
    call("a", "sync", "enable", "--remote", REMOTE)
    preview = call("a", "sync", "preview")["previewId"]
    call("a", "sync", "init", "--preview", preview)

    call("b", "join", REMOTE, "--all-projects")
    call("b", "project", "bind", ".", "--project", "atlas-api")

    # Artifacts: an R2 fake behind an Access-style login, with the R2 key in
    # a synthetic Bitwarden entry scoped to device b.
    with sqlite3.connect(f"file:{data['b'] / 'workspaces' / 'default' / 'catalog.sqlite'}?mode=ro", uri=True) as db:
        workspace, device = db.execute("SELECT (SELECT id FROM workspace), (SELECT id FROM device)").fetchone()
    appdata = root / "bw-appdata"
    appdata.mkdir()
    envs["b"] = {**env, "PATH": str(store["bw"]) + os.pathsep + env["PATH"], "BITWARDENCLI_APPDATA_DIR": str(appdata),
                 "BW_SESSION": BW_SESSION, "BW_CLEANEXIT": "1", "CTXFERRY_BITWARDEN_PROFILE": "vault",
                 "CTXFERRY_BITWARDEN_WORKSPACE_ID": workspace, "CTXFERRY_BITWARDEN_DEVICE_ID": device}
    call("b", "provider", "add", "vault", "--provider", "bitwarden", "--method", "personal")
    call("b", "artifact", "store", "set", "--endpoint", store["api"], "--bucket", "atlas-blobs",
         "--access-key-id-from", "bitwarden://vault/" + BW_ITEM, "--secret-access-key-from", "bitwarden://vault/" + BW_ITEM,
         "--site-bucket", "atlas-site", "--site-url", store["edge"])
    check = call("b", "artifact", "store", "check")
    assert check["ready"] and check["site"] == "protected", check
    (checkout["b"] / "deploy.log").write_text("Synthetic deployment completed\n")
    call("b", "artifact", "add", "deploy.log", "--kind", "trace", "--local", "--summary", "Preview deployment log")
    bench = exec_result("b", "--run", "--label", "latency-bench", "--collect", "bench/**/*.json", "--", "python3", "-c",
                        "import os; os.makedirs('bench/results', exist_ok=True); "
                        "open('bench/results/p95.json', 'w').write('{\"p95_ms\": 212, \"budget_ms\": 180}\\n'); "
                        "print('p95 212 ms exceeds the 180 ms budget'); raise SystemExit(1)")
    assert bench["exitCode"] == 1 and [a["state"] for a in bench["artifacts"]] == ["stored"], bench
    call("b", "run", "note", bench["runId"], "--summary", "p95 regressed after the connection pool change")
    review = checkout["b"] / "reports" / "latency-review"
    review.mkdir(parents=True)
    (review / "index.md").write_text("# Latency review\n\nThe p95 regression comes from pool exhaustion. See [the evidence](evidence.md).\n")
    (review / "evidence.md").write_text("# Evidence\n\n| Run | p95 |\n| --- | --- |\n| before | 164 ms |\n| after | 212 ms |\n")
    report = call("b", "artifact", "add", "reports/latency-review", "--summary", "Why p95 latency regressed on preview")["artifact"]
    assert report["state"] == "stored" and report["url"].startswith(store["edge"]), report
    run("git", "-C", checkout["b"], "checkout", "-q", "-b", "staging/preview")
    call("b", "resource", "override", "postgres-primary", "postgres://atlas@127.0.0.1:15432/atlas")
    # ADR 0004: an auto-exec rule, shims enabled but not on PATH, and trust
    # enabled for staging before a synchronized change invalidates it.
    call("b", "shim", "enable")
    trust = call("b", "trust", "preview", "--variant", "staging")
    call("b", "trust", "enable", "--variant", "staging", "--preview", trust["preview"])
    call("b", "skill", "apply", "release-notes", "--target", "codex")
    installed = home / ".agents" / "skills" / "release-notes" / "SKILL.md"
    installed.write_text(installed.read_text() + "\nLocal drift for review.\n")

    (skill / "SKILL.md").write_text("---\nname: release-notes\nlicense: MIT\n---\n# Release notes\n\nApproved candidate version.\n")
    (skill / "template.md").write_text("# Approved candidate template\n")
    call("a", "skill", "add", "--share", "private", "--local", str(skill))
    call("a", "env", "set", "--variant", "staging", "LOG_LEVEL", "trace")
    document("a", "deployment-runbook", "Deployment runbook", "# Deployment\n\n1. Review the candidate.\n2. Deploy with the remote revision.\n", base)
    call("a", "sync")
    document("b", "deployment-runbook", "Deployment runbook", "# Deployment\n\n1. Review the candidate.\n2. Deploy with the local revision.\n", base)
    call("b", "sync")
    status = call("b", "sync", "status")
    assert len(status["conflicts"]) == 1 and status["head"]
    changed = call("b", "trust", "preview", "--variant", "staging")
    assert changed["state"] == "execution-definition-changed", changed
    return data["b"], call, {"confirmedHead": status["head"], "pending": status["pending"], "conflicts": 1,
                       "resource": resource, "endpointOverride": "postgres://atlas@127.0.0.1:15432/atlas",
                       "skill": "release-notes", "projects": ["atlas-api"], "autoExec": ["go test"],
                       "shims": "enabled, not on PATH", "trust": "staging: execution-definition-changed (LOG_LEVEL debug → trace from peer)", "branch": "staging/preview", "variant": "staging",
                       "overlay": "project/house-rules",
                       "artifacts": {"count": 3, "report": report["url"], "run": bench["runId"], "runExit": 1,
                                     "store": "R2 fake behind an Access-style login redirect"}}


def native_env(data_dir, home, endpoint, compact):
    env = {"PATH": os.environ["PATH"], "HOME": str(home), "CTXFERRY_DATA_DIR": str(data_dir),
           "MYGO_AUTOMATION": str(endpoint), "DISPLAY": ":0", "WAYLAND_DISPLAY": "wayland-0",
           "XDG_RUNTIME_DIR": "/mnt/wslg/runtime-dir", "LIBGL_ALWAYS_SOFTWARE": "1",
           "CTXFERRY_INFISICAL_ACCESS_TOKEN": SENTINEL}
    for key in ("GH_TOKEN", "CTXFERRY_TEST_API", "CTXFERRY_TEST_REMOTE"):
        if key in os.environ:
            env[key] = os.environ[key]
    if compact:
        env["CTXFERRY_DESKTOP_COMPACT"] = "1"
    return env


def open_native(binary, data_dir, home, endpoint, compact, ready="Home"):
    log_path = endpoint.with_suffix(".log")
    log = log_path.open("w")
    proc = subprocess.Popen([binary], env=native_env(data_dir, home, endpoint, compact), stdout=log, stderr=log)
    return proc, log


def capture_wide(binary, data_dir, home, root, images, states):
    endpoint = root / "wide.sock"
    proc, log = open_native(binary, data_dir, home, endpoint, False)
    w = Window(endpoint, images, states)
    try:
        w.label("Home")
        w.label("Attention")
        wait_for(lambda: not w.has("reading device evidence…"))
        w.label("Hosted page live")
        w.reveal("Sync service")
        w.capture(root, "02-home-attention", "Home: one conflict, waiting records, staging trust changed, shims not routed")
        w.nav("Projects")
        w.label("atlas-api")
        w.capture(root, "04-project-list", "Subscribed Projects: atlas-api (bound) and atlas-web")
        w.click("Open Project atlas-api")
        w.label("Overview")
        w.capture(root, "05-project-overview", "atlas-api overview: Checkout on staging/preview, variant staging, trust changed")

        w.click("Environment")
        w.label("Add rule…")
        w.reveal("Matches go test · go test --more-args")
        w.capture(root, "06-environment-trust-changed", "Base env and staging variant, auto-exec rule go test, trust changed by the peer's LOG_LEVEL edit")
        w.click("Add rule…")
        w.set_value("Program and leading arguments", "dotnet test")
        w.click("Review")
        w.reveal("Add rule")
        w.capture(root, "07-rule-review", "Review before adding the auto-exec rule dotnet test")
        w.click("Cancel")

        w.click("Context")
        w.label("Private AGENTS.md overlay")
        w.capture(root, "10-context-injection", "Context documents beside the injected private AGENTS.md overlay preview")
        w.click("New overlay document…")
        w.set_value("Document name", DEVICE_OVERLAY)
        w.set_value("Overlay Markdown", DEVICE_BODY)
        w.click("Overlay scope")
        w.click("This device only (never synced)")
        w.click("Review change")
        w.label("Review: save overlay device/" + DEVICE_OVERLAY)
        w.capture(root, "11-context-overlay-review", "Review before saving an overlay that stays on this device")
        w.click("Save overlay")
        w.label("Edit overlay document device/" + DEVICE_OVERLAY)
        w.label("Saved locally")

        w.click("Resources")
        w.label("Endpoint on this device")
        assert not w.has("Saved locally"), "Context receipt persisted on Resources"
        w.capture(root, "12-resources-override", "postgres-primary with its shared URI and this device's endpoint override")
        w.click("Credentials")
        w.label("postgres-primary:password")
        assert not w.has("Saved locally"), "Context receipt persisted on Credentials"
        w.capture(root, "13-credentials-checks", "SecretBinding with its source, the staging variant using it and unknown sign-in")
        w.click("Runs & artifacts")
        w.label_prefix("latency-bench")
        assert not w.has("Saved locally"), "Context receipt persisted on Runs & artifacts"
        w.capture(root, "14-runs-artifacts", "atlas-api runs and artifacts on this device")

        w.nav("Artifacts")
        w.label("Library")
        w.label("Hosted page live")
        w.reveal("Delete this version…")
        w.capture(root, "15-library-all-projects", "Library across subscribed Projects, newest version first")
        w.click_prefix("deploy@")
        w.click("Review the upload in Uploads")
        w.label_prefix("Upload deploy@")
        w.reveal("Upload this artifact")
        w.capture(root, "19-upload-local-review", "Library opens the exact local deploy version for upload review; cancelled without uploading")
        w.click("Cancel")
        w.click("Runs")
        w.label_prefix("latency-bench")
        w.capture(root, "17-runs-provenance", "Failed latency-bench run with its note, inputs and collected results")
        w.click("Uploads")
        w.label("Queued")
        w.capture(root, "18-uploads", "Uploads: nothing queued, deploy.log kept on this device only")
        w.click("Store")
        w.label("Check now")
        w.capture(root, "21-store-site", "R2 fake store behind an Access-style site, Bitwarden-held keys shown as sources only")
        w.click("Retention")
        w.capture(root, "23-retention", "Retention without a Project: prune needs a Project")

        w.nav("This device")
        w.label("Identity")
        w.capture(root, "26-device-identity", "This device: name, platform and tags")
        for section, name, state in [
            ("Shims", "27-device-shims", "Shims enabled but not on PATH, with the PATH fix under the not-routed row"),
            ("Agent delivery", "28-device-agent-delivery", "Skill, instruction blocks and hook state with --dry-run handoffs"),
            ("Providers", "29-device-providers", "Named providers synthetic (Infisical) and vault (Bitwarden)"),
            ("Device context", "29b-device-context", "Device-scope overlay saved earlier in this capture"),
            ("Endpoint overrides", "29c-device-endpoint-overrides", "The postgres-primary override on this device"),
            ("Artifact cache", "29d-device-artifact-cache", "Artifact cache size and pins"),
        ]:
            w.click(section)
            time.sleep(0.6)
            w.capture(root, name, state)

        w.nav("Sync")
        w.click("Check remote")
        wait_for(lambda: any("private repository verified" in node.get("label", "") for node in w.nodes()))
        w.capture(root, "30-sync-repository", "Confirmed history and a reachability/privacy check")
        w.nav("Home", expect="Attention")
        w.click("Queue · Conflicts")
        w.label("Publication queue")
        w.capture(root, "31-queue-conflicts", "Queue opened from Home's conflict item: the conflicting Context record and its local revision")
        w.click("Open comparison")
        w.label("Three-way comparison")
        w.click("Keep local version")
        w.scroll_to_bottom()
        w.capture(root, "32-conflict-resolution", "Keep local version preview with its conflict token, unconfirmed")
        w.click("Cancel")
        w.nav("Sync")
        w.click("Backup")
        w.set_value("Backup destination", str(root / "wide-backup"))
        w.click("Review backup")
        w.scroll_to_bottom()
        w.capture(root, "33-backup-review", "Backup scope, exclusions and plaintext exposure before writing; Write backup disabled until acknowledged")
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)
        log.close()


def capture_compact(binary, data_dir, home, root, images, states):
    endpoint = root / "compact.sock"
    proc, log = open_native(binary, data_dir, home, endpoint, True)
    w = Window(endpoint, images, states)
    try:
        w.label("Home")
        wait_for(lambda: not w.has("reading device evidence…"))
        w.capture(root, "C1-compact-home", "1024x680 Home with the icon rail")
        w.nav("Projects", expect="Open Project atlas-api")
        w.click("Open Project atlas-api")
        w.click("Environment")
        w.click("Add rule…")
        w.set_value("Program and leading arguments", "dotnet test")
        w.click("Review")
        w.label("Confirmation actions")
        w.capture(root, "C2-compact-rule-review", "1024x680 rule review with pinned confirmation, cancelled")
        w.click("Cancel")
        w.nav("Artifacts")
        w.label("Library")
        w.capture(root, "C3-compact-library", "1024x680 Library")
        w.nav("This device")
        w.click("Shims")
        time.sleep(0.6)
        w.capture(root, "C4-compact-shims", "1024x680 Shims not on PATH")
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)
        log.close()


def capture_readiness(binary, home, root, images, states):
    fresh = root / "fresh-data"
    endpoint = root / "readiness.sock"
    proc, log = open_native(binary, fresh, home, endpoint, False, "Welcome to CtxFerry")
    window = Window(endpoint, images, states)
    try:
        window.label("Welcome to CtxFerry")
        window.capture(root, "01-readiness", "Fresh isolated data root with real create and join choices")
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)
        log.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("evidence_directory", type=Path, help="A new isolated directory under /tmp")
    parser.add_argument("--revision", default=run("git", "rev-parse", "HEAD", cwd=REPO))
    args = parser.parse_args()
    root = args.evidence_directory.resolve()
    assert Path("/tmp").resolve() in root.parents and not root.exists(), root
    root.mkdir(mode=0o700)
    home = root / "home"
    home.mkdir()
    cli = root / "ctxferry"
    desktop = root / "desktop"
    run("go", "build", "-tags", "ctxferry_test", "-o", cli, "./cmd/ctxferry", cwd=REPO)
    run("go", "build", "-tags", "desktop_smoke,ctxferry_test", "-o", desktop, ".", cwd=DESKTOP)
    bw = root / "bw-bin"
    run("go", "build", "-o", bw / "bw", "./tests/testdata/bw", cwd=REPO)
    objectserver = root / "objectserver"
    run("go", "build", "-o", objectserver, "./internal/objectstore/objecttest/objectserver", cwd=REPO)
    store_proc = subprocess.Popen([objectserver, "-credential", BW_VALUE, "atlas-blobs", "atlas-site"],
                                  stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    store = {**json.loads(store_proc.stdout.readline()), "bw": bw}
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Metadata) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            data_dir, call, fixture = cli_fixture(root, server.server_port, cli, home, store)
            os.environ.update(GH_TOKEN="synthetic-git", CTXFERRY_TEST_API=f"http://127.0.0.1:{server.server_port}",
                              CTXFERRY_TEST_REMOTE=str(root / "remote.git"))
            images, states = {}, {}
            capture_readiness(desktop, home, root, images, states)
            capture_wide(desktop, data_dir, home, root, images, states)
            document = call("b", "context", "get", DEVICE_OVERLAY, "--scope", "device")["document"]
            assert document["scope"]["kind"] == "device" and document["policy"]["storage"] == "local-only", document
            assert document["overlay"] and document["body"].rstrip() == DEVICE_BODY, document
            overlay_ref = "device/" + DEVICE_OVERLAY
            assert overlay_ref in call("b", "context", "inject", cwd=root)["overlays"]
            assert call("b", "sync", "status")["pending"] == fixture["pending"]
            assert overlay_ref not in call("a", "context", "inject")["overlays"]
            fixture["deviceOverlay"] = {"ref": overlay_ref, "storage": document["policy"]["storage"],
                                        "revision": document["revision"], "body": DEVICE_BODY}
            capture_compact(desktop, data_dir, home, root, images, states)
        finally:
            server.shutdown()
            thread.join()
            store_proc.stdin.close()
            store_proc.wait()
    manifest = {"implementationRevision": args.revision, "renderer": "Running MyGo native window via desktop_smoke automation",
                "isolatedDataDir": str(data_dir), "fixture": fixture, "images": images}
    (root / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    print(json.dumps(manifest, indent=2))


if __name__ == "__main__":
    main()
