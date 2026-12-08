#!/usr/bin/env python3
"""Capture the production native desktop with isolated synthetic Workspace data."""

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

    def label(self, text):
        return wait_for(lambda: next((node for node in self.nodes() if node.get("label") == text), None))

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
    call("b", "skill", "apply", "release-notes", "--target", "codex")
    installed = home / ".agents" / "skills" / "release-notes" / "SKILL.md"
    installed.write_text(installed.read_text() + "\nLocal drift for review.\n")

    (skill / "SKILL.md").write_text("---\nname: release-notes\nlicense: MIT\n---\n# Release notes\n\nApproved candidate version.\n")
    (skill / "template.md").write_text("# Approved candidate template\n")
    call("a", "skill", "add", "--share", "private", "--local", str(skill))
    document("a", "deployment-runbook", "Deployment runbook", "# Deployment\n\n1. Review the candidate.\n2. Deploy with the remote revision.\n", base)
    call("a", "sync")
    document("b", "deployment-runbook", "Deployment runbook", "# Deployment\n\n1. Review the candidate.\n2. Deploy with the local revision.\n", base)
    call("b", "sync")
    status = call("b", "sync", "status")
    assert len(status["conflicts"]) == 1 and status["head"]
    return data["b"], call, {"confirmedHead": status["head"], "pending": status["pending"], "conflicts": 1,
                       "resource": resource, "endpointOverride": "postgres://atlas@127.0.0.1:15432/atlas",
                       "skill": "release-notes", "projects": ["atlas-api"], "branch": "staging/preview", "variant": "staging",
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
    window = Window(endpoint, images, states)
    try:
        window.label("Home")
        window.capture(root, "01-home", "Real Home: one active conflict, local queue evidence and one bound Project")
        window.click("Projects")
        window.label("atlas-api")
        window.capture(root, "02-projects", "Real subscribed Project list")
        window.click("Open Project atlas-api")
        window.label("Checkouts on this device")
        window.capture(root, "03-project-overview", "atlas-api overview with its local Checkout, staging variant, tags, remote and linked atlas-web Project")
        window.click("Environment")
        window.label("Execution environment")
        window.capture(root, "04-environment", "Real base env and staging variant (branch staging/* matches staging/preview), with the private AGENTS.md overlay preview")
        window.click("Remove LOG_LEVEL from variant staging")
        window.label("Review: remove from variant staging")
        window.scroll_to_bottom()
        window.capture(root, "05-environment-preview", "Unconfirmed removal of the variant's LOG_LEVEL, showing the base value that would apply")
        window.click("Cancel")
        window.click("Edit overlay document project/house-rules")
        window.label("Overlay Markdown")
        window.capture(root, "05b-overlay-editor", "The project/house-rules overlay document open in the native editor, before review")
        window.click("Cancel")
        window.click("New overlay document…")
        window.set_value("Document name", DEVICE_OVERLAY)
        window.set_value("Overlay Markdown", DEVICE_BODY)
        window.click("Overlay scope")
        window.click("This device only (never synced)")
        window.click("Review change")
        window.label("Review: save overlay device/" + DEVICE_OVERLAY)
        window.label("Stays on this device and never syncs.")
        window.capture(root, "05c-device-overlay-review", "Review before saving a new overlay that stays on this device")
        window.click("Save overlay")
        window.label("Edit overlay document device/" + DEVICE_OVERLAY)
        markdown = window.label_prefix("<!-- Private AGENTS.md overlay for Project atlas-api")["label"]
        assert DEVICE_BODY in markdown, markdown
        assert "it delivers DATABASE_URL, LOG_LEVEL, PGPASSWORD" in markdown, markdown
        assert "`postgres-primary` (secrets: `password`)" in markdown, markdown
        assert "ctxferry exec <program> [args...]" in markdown, markdown
        window.click("Context")
        window.label("Context documents")
        window.label("Open Context " + DEVICE_OVERLAY)
        window.capture(root, "06-context", "The shared house-rules overlay, local-only device overlay and reference runbook listed by scope")
        window.click("Open Context " + DEVICE_OVERLAY)
        window.label("local-only")
        window.label(DEVICE_BODY)
        window.capture(root, "06b-device-context", "Device overlay read back with scope, revision, local-only storage and saved Markdown")
        window.click("Back to Context")
        window.click("Resources")
        window.click("Open Resource postgres-primary")
        window.label("Endpoint on this device")
        window.capture(root, "07-resource", "Resource with its shared service URI, device-local endpoint override and engine attribute")
        window.click("Catalog")
        window.click("Open Credential bindings")
        window.label("postgres-primary:password")
        window.capture(root, "08-credentials", "Real SecretBinding, the staging variant using it, and independently unknown provider authentication")
        window.click("Catalog")
        window.label("Tools and records shared across Projects.")
        window.capture(root, "09-catalog", "Catalog directory with atlas-api scope")
        window.click("Open Skills")
        window.click("Preview update…")
        window.label_prefix("Installed version → current local file (drift)")
        window.capture(root, "10-skill-drift", "Blocked Skill update showing installed-to-local drift")
        window.click("View installed → candidate")
        window.capture(root, "11-skill-candidate", "The same file showing installed-to-candidate changes")
        window.click("Catalog")
        window.click("Open Artifacts")
        window.label("Open in browser")
        window.capture(root, "12-artifacts", "Newest artifact selected: a stored report with its hosted Access-protected URL")
        window.click("latency-bench-results")
        window.click("Show provenance")
        window.capture(root, "12b-artifact-run", "Collected results of a failed exec --run with its note and provenance")
        window.click("deploy")
        window.label("Upload to the artifact store")
        window.capture(root, "12c-artifact-local", "A trace kept on this device only, offering upload")
        window.click_prefix("Sync")
        window.click("Check remote")
        wait_for(lambda: any("private repository verified" in node.get("label", "") for node in window.nodes()))
        window.capture(root, "13-repository", "Confirmed repository history and a real reachability/privacy check")
        window.click_prefix("Queue · ")
        window.label("Publication queue")
        window.capture(root, "14-queue", "Conflicting Context record and its local revision")
        window.click("Open comparison")
        window.label("Three-way comparison")
        window.click("Keep local version")
        window.scroll_to_bottom()
        window.capture(root, "15-conflict", "Unresolved real conflict with Keep local version preview and conflict token")
        window.click("Cancel")
        window.click("Backup")
        window.set_value("Backup destination", str(root / "wide-backup"))
        window.click("Review backup")
        window.scroll_to_bottom()
        window.capture(root, "16-backup-review", "Backup destination, data scope, exclusions and plaintext exposure before writing")
        window.click("Acknowledge plaintext backup exposure")
        window.click("Write backup")
        window.label("Backup written")
        window.capture(root, "17-backup-receipt", "Verified new backup and manifest receipt")
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=10)
        log.close()


def capture_compact(binary, data_dir, home, root, images, states):
    endpoint = root / "compact.sock"
    proc, log = open_native(binary, data_dir, home, endpoint, True)
    window = Window(endpoint, images, states)
    try:
        window.label("Home")
        window.capture(root, "18-compact-home", "1024x680 native compact Home with icon rail")
        window.click("Projects")
        window.click("Open Project atlas-api")
        window.click("Environment")
        window.click("Remove LOG_LEVEL from variant staging")
        window.capture(root, "19-compact-environment", "1024x680 env change review with pinned confirmation")
        window.click("Cancel")
        window.click("New overlay document…")
        window.set_value("Document name", "compact-review-only")
        window.set_value("Overlay Markdown", "# Compact review\n")
        window.click("Overlay scope")
        window.click("This device only (never synced)")
        window.click("Review change")
        window.label("Review: save overlay device/compact-review-only")
        window.label("Stays on this device and never syncs.")
        window.label("Save overlay")
        window.capture(root, "22-compact-device-review", "1024x680 device-only overlay review, cancelled without saving")
        window.click("Cancel")
        window.click("Home")
        window.click("Queue · Conflicts")
        window.click("Open comparison")
        window.click("Keep local version")
        window.scroll_to_bottom()
        window.capture(root, "20-compact-conflict", "1024x680 conflict resolution with pinned conflict token and action")
        window.click("Cancel")
        window.click_prefix("Sync")
        window.click("Backup")
        window.set_value("Backup destination", str(root / "compact-backup"))
        window.click("Review backup")
        window.scroll_to_bottom()
        window.capture(root, "21-compact-backup", "1024x680 Backup review with pinned exposure acknowledgement and write")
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
        window.capture(root, "00-readiness", "Fresh isolated data root with real create and join choices")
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
