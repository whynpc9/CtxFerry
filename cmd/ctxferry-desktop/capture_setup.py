#!/usr/bin/env python3
"""Capture Home's setup checklist (issue #89) across its read-back states, with an isolated data root and HOME."""

import argparse
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import time

from capture_redesign import DESKTOP, REPO, Window, open_native, run, wait_for


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("evidence_directory", type=Path, help="A new isolated directory under /tmp")
    parser.add_argument("--revision", default=run("git", "rev-parse", "HEAD", cwd=REPO))
    args = parser.parse_args()
    root = args.evidence_directory.resolve()
    assert Path("/tmp").resolve() in root.parents and not root.exists(), root
    root.mkdir(mode=0o700)
    home, data = root / "home", root / "data"
    home.mkdir()
    cli, desktop = root / "ctxferry", root / "desktop"
    run("go", "build", "-o", cli, "./cmd/ctxferry", cwd=REPO)
    run("go", "build", "-tags", "desktop_smoke", "-o", desktop, ".", cwd=DESKTOP)
    env = {"PATH": os.environ["PATH"], "HOME": str(home)}
    checkout = root / "atlas-api"
    checkout.mkdir()
    run("git", "init", "-q", checkout)

    def call(*argv, cwd=root):
        proc = subprocess.run([cli, "--data-dir", data, "--json", *argv], cwd=cwd, env=env, capture_output=True)
        wire = json.loads(proc.stdout or proc.stderr)
        assert wire["ok"] and proc.returncode == 0, (argv, wire)
        return wire.get("data")

    call("init")
    images, states = {}, {}

    def session(compact, steps):
        # A Unix socket path is limited to about 100 bytes.
        endpoint = Path(tempfile.mkdtemp(prefix="cf-")) / ("compact.sock" if compact else "wide.sock")
        proc, log = open_native(desktop, data, home, endpoint, compact)
        w = Window(endpoint, images, states)
        try:
            w.label("Home")
            wait_for(lambda: not w.has("reading device evidence…"))
            time.sleep(0.4)
            steps(w)
        finally:
            if proc.poll() is None:
                proc.terminate()
            proc.wait(timeout=10)
            log.close()
            shutil.copy(endpoint.with_suffix(".log"), root / endpoint.with_suffix(".log").name)
            shutil.rmtree(endpoint.parent)

    def refresh(w):
        w.click("Refresh local view")
        time.sleep(1.2)

    def wide(w):
        w.label("Finish setting up this device")
        w.capture(root, "S1-fresh-workspace", "Fresh Workspace: no binding, no Skill, no delivery; both steps open")
        w.click("Show commands")
        time.sleep(0.4)
        w.capture(root, "S2-delivery-commands", "Fresh Workspace with step 2's handoff unfolded (dry-run first)")
        w.click("Hide commands")
        call("project", "bind", ".", cwd=checkout)
        refresh(w)
        w.label_prefix("1 of 2 steps open")
        w.capture(root, "S3-bound-delivery-open", "After project bind and Refresh: step 1 done, step 2 open, no delivery Attention item")
        call("skill", "bootstrap", "install", "--instructions")
        refresh(w)
        wait_for(lambda: not w.has("Finish setting up this device"))
        w.capture(root, "S4-setup-complete", "After skill bootstrap install --instructions and Refresh: card gone")
        shutil.rmtree(home / ".agents" / "skills" / "ctxferry")
        refresh(w)
        w.label("Finish setting up this device")
        w.capture(root, "S5-skill-removed", "Skill removed, instructions kept, Refresh: card back with step 1 done")
        w.nav("This device")
        w.click("Agent delivery")
        time.sleep(0.5)
        w.label("Reinstall the CtxFerry Skill · preview")
        w.capture(root, "S6-agent-delivery-reinstall", "This device · Agent delivery offers a plain Skill reinstall beside the instructions")
        w.nav("Home")
        call("skill", "bootstrap", "uninstall")
        settings = home / ".claude" / "settings.json"
        settings.parent.mkdir(parents=True, exist_ok=True)
        settings.write_text("{ not json")
        refresh(w)
        w.label("unreadable")
        w.capture(root, "S7-delivery-unreadable", "Delivery uninstalled and ~/.claude/settings.json corrupt: step 2 unreadable, never done")
        settings.unlink()

    def compact(w):
        w.label("Finish setting up this device")
        w.capture(root, "S8-compact-delivery-open", "1024x680: binding done, delivery open; Recent reports stays on screen")

    session(False, wide)
    session(True, compact)
    for name, meta in images.items():
        assert hashlib.sha256((root / (name + ".png")).read_bytes()).hexdigest() == meta["sha256"]
    manifest = {"implementationRevision": args.revision, "issue": 89,
                "renderer": "Running MyGo native window via desktop_smoke automation",
                "isolation": "Fresh data root and HOME under the evidence directory; real CLI writes only",
                "images": images}
    (root / "manifest.json").write_text(json.dumps(manifest, indent=2) + "\n")
    print(json.dumps(manifest, indent=2))


if __name__ == "__main__":
    main()
