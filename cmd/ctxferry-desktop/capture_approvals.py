#!/usr/bin/env python3
"""Exercise the native Approvals and Sync views against an isolated, synthetic CLI catalog."""

import argparse
import hashlib
import http.server
import json
import os
from pathlib import Path
import shlex
import subprocess
import tempfile
import threading

from capture_redesign import DESKTOP, REPO, REMOTE, Metadata, Window, native_env, run

ENTRY = "infisical://team · project atlas · env dev · /db#API_TOKEN"
SOURCE = "infisical://team/db#API_TOKEN"


def fixture(root):
    home, data, cwd = root / "home", root / "data", root / "atlas-api"
    home.mkdir()
    cwd.mkdir()
    cli, desktop = root / "ctxferry", root / "ctxferry-desktop"
    run("go", "build", "-tags", "ctxferry_test", "-o", cli, "./cmd/ctxferry", cwd=REPO)
    run("go", "build", "-tags", "desktop_smoke", "-o", desktop, ".", cwd=DESKTOP)
    env = {"HOME": str(home), "PATH": os.environ["PATH"], "GIT_CONFIG_NOSYSTEM": "1",
           "CTXFERRY_AUTO_SYNC": "off", "CTXFERRY_DATA_DIR": str(data)}
    run("git", "init", "-q", cwd, env=env)
    run("git", "-C", cwd, "-c", "user.email=synthetic@example.invalid", "-c", "user.name=Synthetic",
        "commit", "-q", "--allow-empty", "-m", "Synthetic checkout", env=env)

    def call(*args, expected=None):
        proc = subprocess.run([cli, "--json", *args], cwd=cwd, env=env, capture_output=True, text=True)
        wire = json.loads((proc.stdout or proc.stderr).strip().splitlines()[-1])
        if expected:
            assert proc.returncode and wire["error"]["code"] == expected, (args, wire)
            return wire["error"]["details"]
        assert proc.returncode == 0 and wire["ok"], (args, wire)
        return wire.get("data")

    call("init")
    call("project", "bind", ".", "--slug", "atlas-api")
    call("provider", "add", "team", "--provider", "infisical", "--method", "universal-auth",
         "--backend-project", "atlas", "--environment", "dev")
    call("secret", "bind", "api", "--from", SOURCE, "--confirm-each-run")
    call("env", "set", "API_TOKEN", "{{secret.api}}")
    call("env", "set", "--variant", "staging", "LOG_LEVEL", "info")
    call("skill", "bootstrap", "install", "--instructions")
    call("hook", "install", "pi")
    call("hook", "install", "codex")
    # Model an existing installation that predates managed auto-sync hooks.
    hooks = home / ".codex" / "hooks.json"
    hooks.write_text(hooks.read_text().replace(" inject --auto-sync", " inject"))

    # Only the test CLI sees a loopback metadata service and a local bare Git remote.
    remote = root / "remote.git"
    run("git", "init", "-q", "--bare", remote, env=env)
    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Metadata) as server:
        env.update(GH_TOKEN="synthetic-git", CTXFERRY_TEST_REMOTE=str(remote),
                   CTXFERRY_TEST_API=f"http://127.0.0.1:{server.server_port}")
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            call("sync", "enable", "--remote", REMOTE)
            preview = call("sync", "preview")["previewId"]
            call("sync", "init", "--preview", preview)
        finally:
            server.shutdown()
    assert call("sync", "auto", "on")["auto"] == "on"
    preview = call("trust", "preview")["preview"]
    call("trust", "enable", "--preview", preview)
    # Each exec stops before provider access or a child launch.
    call("exec", "--", "go", "test", "./internal/...", expected="approval-required")
    deny = call("trust", "pending")["leases"][0]
    call("trust", "deny", deny["token"], "--request", deny["requestId"])
    call("exec", "--variant", "staging", "--", "go", "test", "./...", expected="trust-required")
    call("exec", "--", "go", "test", "-run", "TestSession", "./api/...", expected="approval-required")
    pending = call("trust", "pending")
    assert len(pending["leases"]) == len(pending["reviews"]) == 1
    return desktop, data, home, call, pending


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="A new directory under /tmp")
    parser.add_argument("--revision", required=True, help="Revision of the exact implementation being built")
    args = parser.parse_args()
    root = args.output.resolve()
    assert Path("/tmp").resolve() in root.parents and not root.exists()
    root.mkdir(mode=0o700)
    desktop, data, home, call, pending = fixture(root)
    images = {}

    def session(compact):
        with tempfile.TemporaryDirectory(prefix="cf-") as tmp:
            sock = Path(tmp) / "app.sock"
            env = native_env(data, home, sock, compact)
            for key in ("GH_TOKEN", "CTXFERRY_TEST_API", "CTXFERRY_TEST_REMOTE"):
                env.pop(key, None)
            with (root / ("compact.log" if compact else "wide.log")).open("w") as log:
                proc = subprocess.Popen([desktop], env=env, stdout=log, stderr=log)
                w = Window(sock, images, {})
                try:
                    w.label("2 requests need approval")
                    w.label_prefix("2 items · grouped by owner")
                    if compact:
                        w.click("Approvals")
                        w.label("Home: 2 items need attention")
                        w.label("Command approval")
                        w.label(ENTRY)
                        w.label("Selected request ID")
                        w.label(pending["leases"][0]["requestId"])
                        bounds = w.label_prefix("ctxferry trust grant ")["bounds"]
                        assert bounds["y"] + bounds["height"] <= 648, bounds
                        w.capture(root, "C1-command", "Compact 1024x680, same two pending requests, exact run selected")
                        w.click("1 hour")
                        w.label("Any command")
                        w.scroll_to_bottom()
                        w.capture(root, "C2-timed", "Compact, 1 hour shown with binding scope and request ID, no grant made")
                        w.nav("Sync")
                        w.label("Turn off automatic triggers")
                        w.capture(root, "C3-sync", "Compact, auto-sync enabled, local Git publication confirmed")
                        w.nav("This device")
                        w.click("Agent delivery")
                        w.label("Preview the Codex hook update")
                        w.label("~/.pi/agent/extensions/ctxferry.ts")
                        w.capture(root, "C4-delivery", "Compact, per-agent delivery and stale Codex hook")
                        return
                    w.capture(root, "01-home", "Local atlas-api, one command and one definition pending, no queue")
                    w.click("Approvals")
                    w.label("Command approval")
                    w.label(ENTRY)
                    w.label("Selected request ID")
                    lease = pending["leases"][0]
                    def check_command(*args):
                        commands = [n["label"].removeprefix("Copy command: ") for n in w.nodes()
                                    if n.get("label", "").startswith("Copy command: ")]
                        assert ["ctxferry", *args, "--data-dir", str(data)] in [shlex.split(c) for c in commands], commands

                    check_command("trust", "grant", lease["token"], "--request", lease["requestId"])
                    w.capture(root, "02-command", "Base env, exact argv and directory, grant pinned to the unanswered request")
                    w.click("15 min")
                    w.label("Any command")
                    check_command("trust", "grant", lease["token"], "--request", lease["requestId"], "--ttl", "15m")
                    w.capture(root, "03-timed", "15-minute scope exceeds a single command, no grant made")
                    w.click("Deny")
                    w.label("Deny blocks this request for two minutes. Closing this view records no decision.")
                    check_command("trust", "deny", lease["token"], "--request", lease["requestId"])
                    w.capture(root, "03b-deny", "Deny selected for the same request, two-minute scope, no decision sent")
                    w.click_prefix("atlas-api · staging · Trust review")
                    w.label("Persistent trust")
                    w.label(ENTRY)
                    w.label("Selected preview digest")
                    w.label(pending["reviews"][0]["digest"])
                    w.label("1. Preview the definition in your terminal")
                    w.label("2. Enable only if the preview matches this definition")
                    w.capture(root, "04-review", "Staging definition, never enabled, review before enabling")
                    w.scroll_to_bottom()
                    w.capture(root, "05-preview", "Same review scrolled to checkout, variant, project and digest-bound enable command")
                    w.click("Decision log")
                    w.label("Recorded decision")
                    w.label(ENTRY)
                    w.capture(root, "06-log", "One prior denial and one prior trust enable, both through the CLI")
                    w.click("Ways to approve")
                    w.label("Watch in a terminal")
                    w.capture(root, "07-methods", "Pi installed, watcher and MCP handoffs only, no claim about client registration")
                    w.click("Agent delivery")
                    w.label("Preview the Codex hook update")
                    w.capture(root, "08-delivery", "Instructions installed, Pi current, Codex hook predates --auto-sync")
                    w.click("Sync settings")
                    w.label("Turn off automatic triggers")
                    w.capture(root, "09-sync", "Auto-sync on in this local catalog, no OS service installed by the fixture")
                    call("sync", "auto", "off")
                    w.click("Refresh local view")
                    w.label("Turn on automatic triggers")
                    w.capture(root, "10-sync-off", "Same publication, auto-sync off after external CLI change and Refresh")
                    call("sync", "auto", "on")
                    w.nav("Projects")
                    w.click("Open Project atlas-api")
                    w.click("Environment")
                    w.label("Confirm each run")
                    w.reveal("Confirm each run")
                    w.capture(root, "11-trust", "Trusted base env still has a confirm-each-run binding")
                    w.click("Approvals")
                    w.label("Show all Projects")
                    w.label("Project · atlas-api")
                    w.label("Command approval")
                    w.capture(root, "12-project", "Reached from Environment with Project filter and return path")
                    w.click("Back to atlas-api · Environment")
                    w.label("Confirm each run")
                    w.click("Credentials")
                    w.label("Project approvals")
                    w.label("Provider entry")
                    w.label(ENTRY)
                    w.label("CLI --from")
                    w.label(SOURCE)
                    w.capture(root, "13-credentials", "Same provider entry as the request, CLI --from inherits atlas and dev, no provider access")
                    w.click("Project approvals")
                    w.label("Show all Projects")
                    w.label("Command approval")
                    w.label(ENTRY)
                    w.click("Back to atlas-api · Credentials")
                    w.label("Project approvals")
                finally:
                    if proc.poll() is None:
                        proc.terminate()
                    proc.wait(timeout=10)

    session(False)
    session(True)
    assert call("trust", "pending") == pending
    assert len(call("trust", "log")["decisions"]) == 2
    for name, meta in images.items():
        assert hashlib.sha256((root / (name + ".png")).read_bytes()).hexdigest() == meta["sha256"]
    manifest = {"implementationRevision": args.revision, "renderer": "Running MyGo native window via desktop_smoke",
                "isolation": "Fresh HOME and data root, synthetic CLI catalog, loopback GitHub metadata, local bare remote",
                "images": images}
    (root / "manifest.json").write_text(json.dumps(manifest, indent=2, ensure_ascii=False) + "\n")
    print(root / "manifest.json")


if __name__ == "__main__":
    main()
