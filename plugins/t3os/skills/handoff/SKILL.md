---
name: handoff
description: Send a job from this checkout to a T3OS machine over SSH and bring the result back.
---

# Hand a job to a T3OS machine

Replace `<box>` with one of the SSH names in your context, and `<job>` with a short unique name such as `myrepo-tests-0412`. Commands run on this machine, in the repository.

The machine is not a second development machine. It has none of the user's credentials, its disk is not encrypted, and other agents share it. Send code there and bring results back. Commit, push and open pull requests from here.

## 1. Check it

```sh
ssh -o BatchMode=yes -o ConnectTimeout=8 <box> 'nproc; free -h | sed -n 2p; df -h ~ | tail -1; cat /proc/pressure/cpu'
```

With several machines, check them all at once and take the least busy one that has what the job needs. Keep follow-up runs of a job on the same machine, because its files and caches are only there. Independent jobs can go to different machines.

If one does not answer, use another and mention it. If none answers, tell the user and work here. If all are busy, use fewer workers or wait.

## 2. Send the code

Look at `git status` first. This sends the current commit and every uncommitted and new file, but no ignored ones such as `.env`. It does not touch your index, branch or stash.

```sh
index=$(mktemp -u)
GIT_INDEX_FILE=$index git read-tree HEAD
GIT_INDEX_FILE=$index git add -A
commit=$(git commit-tree -p HEAD -m handoff "$(GIT_INDEX_FILE=$index git write-tree)")
rm -f "$index"
ssh <box> 'git init -q ~/Code/<job>'
git push -q --force "ssh://<box>/~/Code/<job>" "${commit}:refs/heads/handoff"
ssh <box> 'cd ~/Code/<job> && git checkout -q -f --detach handoff'
```

After more edits here, run the same block again. Only the changes travel. If the job needs an ignored file or a secret, ask the user.

## 3. Run it

A short job:

```sh
ssh <box> 'cd ~/Code/<job> && <command>'
```

A job longer than your shell's time limit keeps running after you disconnect:

```sh
ssh <box> 'cd ~/Code/<job> && systemd-run --user -q -d -E PATH --expand-environment=no --unit=<job> bash -c "<command> >.git/job.log 2>&1; echo \$? >.git/job.exit"'
ssh <box> 'cd ~/Code/<job>/.git && cat job.exit 2>/dev/null || echo running; tail -n 20 job.log'
```

- A missing tool: install it with `sudo apt-get install -y <package>`. `sudo` needs no password.
- A download that times out there: use a mirror for that one command, or download it here and copy it over. Do not change the machine's configuration.
- A Python script: send it on stdin, `ssh <box> 'python3 -' < script.py`.
- A web page: test it with headless Chrome there, or open the server here with `ssh -L 3000:localhost:3000 <box>`.
- A visible app: only Claude Code and Codex running on the machine itself have its screen tools. If you can start an agent there, for example through a linked T3 Code environment, give it that job.

## 4. Bring the result back

Files:

```sh
scp -r <box>:Code/<job>/<path> .
```

Changes the job made to the code, as a patch on top of what you sent:

```sh
ssh <box> 'cd ~/Code/<job> && git add -A && git diff --cached --binary HEAD' > <job>.patch
git apply <job>.patch
```

Say in your answer which machine ran the job and for which commit.

## 5. Clean up

When nobody needs the job any more, remove only the directory you made:

```sh
ssh <box> 'rm -rf ~/Code/<job>'
```
