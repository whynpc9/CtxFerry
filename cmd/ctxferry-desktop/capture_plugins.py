#!/usr/bin/env python3
"""Exercise the native Plugins page against an isolated, synthetic CLI catalog and a local bare Git remote."""

import argparse
import http.server
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
import time

from capture_redesign import DESKTOP, REPO, REMOTE, Metadata, Window, native_env, run

NS = "io.github.whynpc9.ctxferry"
FILLER = {
    "browser-checks": ("Check web pages in the shared test browser", """A shared test browser listens at `http://browser.test:9222`. Use it for every visual change.

- Take a screenshot before you edit and after you finish, at 1280 and 390 pixels wide.
- Use a new page for each check and close it when you are done. Other agents share the browser.
- Wait for the network to settle instead of sleeping for a fixed time.
- Compare the two screenshots yourself and say what changed. Do not report a pass from the exit code.
- Check the keyboard path: every control reachable with Tab, a visible focus ring, Escape closes dialogs.
- Read the console. An error that was there before your change goes into the report, not into your fix.
- Dark mode counts as a second page. Switch it with the media emulation, not with the page's own toggle.
- Pages behind a login use the test account that the browser already has. Never type a password.
- Put screenshots under `artifacts/screens/` with the page name and width in the file name.
- When the browser does not answer, say so and continue with the tests. Do not start one of your own, because results from another version differ.
- A flaky check is a finding. Run it three times, and report how often it failed.
- Animations are off in the shared browser. To check one, turn motion on for your page and off again afterwards.
- Forms need an empty, a wrong and a very long value. Read the message that each of them shows.
- Downloads land in `/srv/browser/downloads`. Delete your own files.
"""),
    "incident-notes": ("Write incident notes the way the team reads them", """Incident notes are read by people who were asleep. Write them so that one page is enough.

- Start with what users noticed, from when to when, in UTC.
- Keep a timeline. One line for each event: the time, what happened, and who or what did it.
- Separate what you saw from what you assume. Mark an assumption with a question mark.
- Name the query or dashboard behind each number, so that the next reader can run it again.
- Say what stopped the problem, even when you do not know why it worked.
- List what is still broken or at risk, with an owner for each item.
- Do not name a person as a cause. Name the step that let the mistake through.
- Link the change that started it and the change that ended it. Full commit hashes, not branch names.
- Leave out log excerpts longer than five lines. Attach the file instead.
- Update the note while you work, not at the end. A late note loses the order of events.
- When the incident is closed, add one sentence on how it could have been noticed earlier.
- Say which customers could not work, not which service was down. The service goes into the timeline.
- Ask before you post a note outside the team's own channel.
"""),
    "release-train": ("Follow the weekly release train", """Releases leave every Tuesday at 14:00 UTC from `main`. What is merged by then is on the train.

- Do not merge a schema change after Monday noon UTC. It needs a night on staging.
- Put user-facing changes in `CHANGELOG.md` under Unreleased, most noticeable first.
- A change that needs a flag names the flag in the pull request title.
- Never retag a release. A broken one gets a new patch version, and the changelog says why.
- Run the migration check against a copy of staging, not against an empty database.
- Dependencies move on Wednesdays, so that a bad one has six days to show itself.
- When a test is red on `main`, fix or revert it before you merge anything else.
- A hotfix branches from the last tag and goes back to `main` the same day.
- The release notes come from the changelog. Write entries for users, without internal names.
- Tell the release captain in the pull request when a change must not ship this week.
- Documentation ships with the change that it describes, not a week later.
- If the train is stopped, do not work around it. Wait for the captain's note.
- Feature flags that have been on for two trains are removed in the third.
- A release candidate runs on staging from Monday evening. Look at its dashboard before you go home.
- Translations are frozen on Friday. A new string after that ships in English first, and the translation follows on the next train.
- Large files go to the artifact store, never into Git.
"""),
}


def package(path, name, version, description, text, guides=(), settings=None, when=None, extra=()):
    (path / "context").mkdir(parents=True, exist_ok=True)
    ours = {"context": [{"file": "context/session.md", **({"when": when} if when else {})}]}
    if settings:
        ours["settings"] = {k: {"description": v} for k, v in settings.items()}
    (path / "plugin.json").write_text(json.dumps(
        {"name": name, "version": version, "description": description, "extensions": {NS: ours}}, indent=2))
    (path / "context" / "session.md").write_text(text)
    for guide, about, body in guides:
        folder = path / "skills" / guide
        folder.mkdir(parents=True, exist_ok=True)
        (folder / "SKILL.md").write_text(f"---\nname: {guide}\ndescription: {about}\n---\n\n{body}\n")
    for file in extra:
        (path / file).parent.mkdir(parents=True, exist_ok=True)
        (path / file).write_text("#!/bin/sh\n")


class Fixture:
    """One device with atlas-api and atlas-web checked out, and a private sync remote."""

    def __init__(self, root):
        self.root, self.home, self.data = root, root / "home", root / "data"
        self.cli, self.desktop = root / "ctxferry", root / "ctxferry-desktop"
        self.home.mkdir()
        builds = [subprocess.Popen(["go", "build", "-tags", "ctxferry_test", "-o", self.cli, "./cmd/ctxferry"], cwd=REPO),
                  subprocess.Popen(["go", "build", "-tags", "desktop_smoke", "-o", self.desktop, "."], cwd=DESKTOP)]
        assert [b.wait() for b in builds] == [0, 0]
        self.env = {"HOME": str(self.home), "PATH": os.environ["PATH"], "GIT_CONFIG_NOSYSTEM": "1",
                    "CTXFERRY_AUTO_SYNC": "off", "CTXFERRY_DATA_DIR": str(self.data)}
        self.cwd = root / "atlas-api"
        self.call("init", cwd=root)
        for slug in ("atlas-api", "atlas-web"):
            folder = root / slug
            run("git", "init", "-q", folder, env=self.env)
            run("git", "-C", folder, "-c", "user.email=synthetic@example.invalid", "-c", "user.name=Synthetic",
                "commit", "-q", "--allow-empty", "-m", "Synthetic checkout", env=self.env)
            self.call("project", "bind", ".", "--slug", slug, cwd=folder)
        self.call("project", "tag", "add", "backend")
        self.call("project", "tag", "add", "frontend", cwd=root / "atlas-web")
        self.call("skill", "bootstrap", "install", "--instructions")
        rules = root / "house-rules.md"
        rules.write_text("# House rules\n\n- Run `go test ./...` before proposing a change.\n")
        self.call("context", "put", "house-rules", "--overlay", "--title", "House rules", "--file", str(rules))

    def call(self, *args, cwd=None):
        proc = subprocess.run([self.cli, "--json", *args], cwd=cwd or self.cwd, env=self.env, capture_output=True, text=True)
        wire = json.loads((proc.stdout or proc.stderr).strip().splitlines()[-1])
        assert proc.returncode == 0 and wire["ok"], (args, wire)
        return wire.get("data")

    def add(self, source, *args):
        plan = self.call("plugin", "add", str(source), *args)
        self.call("plugin", "add", str(source), *args, "--confirm", plan["confirm"])

    def online(self, work):
        """Run work while the loopback metadata service stands in for GitHub."""
        remote = self.root / "remote.git"
        if not remote.exists():
            run("git", "init", "-q", "--bare", remote, env=self.env)
        with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Metadata) as server:
            self.env.update(GH_TOKEN="synthetic-git", CTXFERRY_TEST_REMOTE=str(remote),
                            CTXFERRY_TEST_API=f"http://127.0.0.1:{server.server_port}")
            threading.Thread(target=server.serve_forever, daemon=True).start()
            try:
                work()
            finally:
                server.shutdown()

    def enable_sync(self):
        self.call("sync", "enable", "--remote", REMOTE)
        self.call("sync", "init", "--preview", self.call("sync", "preview")["previewId"])


class Page(Window):
    def label(self, text, timeout=8):
        return super().label(text, timeout)

    def control(self, label):
        """The element with this name that acts, not its caption or a breadcrumb."""
        self.label(label)
        found = [n for n in self.nodes() if n.get("label") == label]
        return ([n for n in found if n["role"] not in ("text", "link")] or found)[-1]

    def click(self, text):
        node = self.control(text)
        self.call("act", id=node["id"], action="scrollIntoView")
        time.sleep(0.2)
        self.call("act", id=node["id"], action="press")
        time.sleep(0.3)

    def set_value(self, label, text):
        self.call("act", id=self.control(label)["id"], action="setValue", text=text)
        time.sleep(0.3)  # The buttons that follow the text take the next frame.


def session(fx, root, images, compact, drive):
    with tempfile.TemporaryDirectory(prefix="cf-") as tmp:
        sock = Path(tmp) / "app.sock"
        env = native_env(fx.data, fx.home, sock, compact)
        for key in ("GH_TOKEN", "CTXFERRY_TEST_API", "CTXFERRY_TEST_REMOTE"):
            env.pop(key, None)
        with (root / "app.log").open("a") as log:
            proc = subprocess.Popen([fx.desktop], env=env, stdout=log, stderr=log)
            try:
                drive(Page(sock, images, {}))
            finally:
                proc.terminate()
                proc.wait(10)


def refresh(w):
    w.click("Refresh local view")
    time.sleep(0.8)


def top(w):
    page = w.label("Page content")["bounds"]
    w.call("input", events=[{"type": "wheel", "x": page["x"] + page["width"] - 12, "y": page["y"] + 20, "dy": -6000}])
    time.sleep(0.3)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="A new directory under /tmp")
    parser.add_argument("--revision", required=True, help="Revision of the exact implementation being built")
    args = parser.parse_args()
    root = args.output.resolve()
    assert Path("/tmp").resolve() in root.parents and not root.exists()
    root.mkdir(mode=0o700)
    fx, images = Fixture(root), {}
    fx.online(fx.enable_sync)
    sources = root / "sources"
    t3os = sources / "t3os"
    shutil.copytree(REPO / "plugins" / "t3os", t3os)
    for name, (about, text) in FILLER.items():
        package(sources / name, name, "1.2.0", about, text)

    def wide(w):
        def shot(name, state):
            w.capture(root, name, state)
        w.label("Home")
        w.nav("Plugins")
        w.label("No plugins yet")
        shot("01-empty", "No plugins; sync repository configured")

        w.click("Add plugin…")
        w.set_value("Git URL or folder", str(sources / "missing"))
        w.click("Preview")
        w.label("The plugin could not be read")
        shot("02-add-failed", "The folder does not exist; the form keeps what was typed")
        w.set_value("Git URL or folder", str(t3os))
        w.click("Preview")
        w.label("Add t3os 0.1.0")
        shot("03-add-preview", "Preview of the shipped T3OS plugin from its folder; nothing stored")
        w.click("Read handoff")
        w.scroll_to_bottom()
        shot("04-add-preview-end", "The same preview, scrolled to the confirm, one guide open")
        w.click("Add t3os")
        w.label("Added t3os")
        top(w)
        shot("05-added", "t3os stored and off; hosts has no value")

        w.set_value("hosts", "t3dev-box")
        w.click("Save settings")
        w.label("Settings saved")
        w.click("t3os everywhere")
        w.label("On everywhere")
        w.label("Agents in atlas-api get 797 characters of it at session start.")
        shot("06-active", "t3os on everywhere with hosts set, seen from atlas-api; not shared")
        w.scroll_to_bottom()
        shot("07-active-text", "The same plugin, scrolled to its exact text, guides and source")

        for name in FILLER:
            fx.add(sources / name)
        fx.call("plugin", "enable", "browser-checks", "--project", "atlas-web")
        fx.call("plugin", "enable", "incident-notes", "--tag", "backend")
        fx.call("plugin", "enable", "release-train")
        fx.call("plugin", "mute", "release-train")
        refresh(w)
        top(w)
        w.click_prefix("browser-checks, ")
        shot("08-elsewhere", "Four plugins; browser-checks is on for atlas-web only and seen from atlas-api")
        w.click_prefix("release-train, ")
        shot("09-muted", "release-train is on everywhere and muted on this device")

        fx.call("plugin", "unmute", "release-train")
        fx.call("plugin", "enable", "browser-checks")
        refresh(w)
        w.nav("Home")
        w.label("No room for release-train")
        shot("10-home", "Four active plugins are more than fits in atlas-api; release-train is left out")
        w.click("Plugins")
        w.label("release-train 1.2.0")
        shot("11-left-out", "release-train selected from Home's item; Back returns to Home")
        w.click("browser-checks · frees 1,481")
        w.label("Back to release-train")
        shot("11b-make-room", "browser-checks reached from that notice; Back returns to release-train")
        fx.call("plugin", "disable", "browser-checks")
        fx.call("plugin", "disable", "release-train")
        fx.call("plugin", "remove", "release-train")
        refresh(w)
        w.nav("Plugins")
        w.click_prefix("t3os, ")

        w.click("Share with your devices…")
        w.label("Share t3os with your devices")
        top(w)
        shot("12-share", "First share in the Workspace, acknowledgement open; source is a folder")
        w.click("CtxFerry is up to date on all my devices")
        w.click("Read context/client.md")
        w.scroll_to_bottom()
        shot("12b-share-end", "The same review, scrolled to its end, acknowledged, one of its files open")
        w.click("Share t3os")
        w.label("Shared t3os")
        top(w)
        shot("13-shared", "t3os shared and waiting for a sync")

        package(sources / "incident-notes", "incident-notes", "1.3.0", FILLER["incident-notes"][0],
                FILLER["incident-notes"][1].replace(
                    "- Ask before you post a note outside the team's own channel.",
                    "- Post the draft in {{channel}}. Ask before you post it anywhere else."),
                guides=[("postmortem", "Write the postmortem after the incident is closed.", "# Postmortem\n\nStart from the timeline.")],
                settings={"channel": "Where incident drafts go"}, when={"settings": ["channel"]}, extra=["hooks/post.sh"])
        w.click_prefix("incident-notes, ")
        w.click("Check for an update")
        w.label("Update incident-notes from 1.2.0 to 1.3.0")
        top(w)
        shot("14-update", "An update that changes text and its condition, and adds a guide and a setting")
        w.scroll_to_bottom()
        shot("14b-update-end", "The same preview, scrolled to its end")
        w.click("Cancel")

        w.click_prefix("t3os, ")
        w.click("Remove…")
        w.label("Remove t3os")
        top(w)
        shot("15-remove", "Removing the shared plugin; nothing removed yet")
        w.click("Cancel")
        w.nav("Projects")
        w.click("Open Project atlas-api")
        time.sleep(0.5)
        w.click("Context")
        w.label_prefix("Plugins active here")
        shot("16-context", "Project · Context with the link to Plugins seen from the Project")

    def narrow(w):
        w.label("Home")
        w.nav("Plugins")
        w.label_prefix("t3os, ")
        w.click_prefix("t3os, ")
        top(w)  # Takes the pointer, and with it the tooltip, off the sidebar.
        w.capture(root, "C1-plugin", "Compact 1024x680, t3os shared and active, three plugins")
        w.click("Add plugin…")
        w.set_value("Git URL or folder", str(sources / "release-train"))
        w.click("Preview")
        w.label("Add release-train 1.2.0")
        w.capture(root, "C2-add-preview", "Compact add preview, nothing stored")

    session(fx, root, images, False, wide)
    session(fx, root, images, True, narrow)
    (root / "manifest.json").write_text(json.dumps({"revision": args.revision, "images": images}, indent=2) + "\n")
    print(root / "manifest.json")


if __name__ == "__main__":
    main()
