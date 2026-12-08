# 0004: Auto-exec rules and PATH shims

- Status: accepted
- Date: 2026-12-08
- Issue: #84
- Builds on: [ADR 0003](0003-private-agents-overlay-and-minimal-execution.md) (Project env, variants, Trust v3, harness delivery)

## Context

A Project's rendered env and secrets reach a program only through `ctxferry exec -- <program> [args...]`. Two common flows trip over the prefix:

1. A person runs `dotnet test` or `go test ./...` in a checkout and forgets it.
2. A coding agent writes bare shell commands even when `context inject` and the Skill tell it to use `exec`.

The fix has to keep the invariants that make `exec` worth using:

- Secret values never go to disk, into shell strings or profiles, or into a long-lived process such as an interactive shell or the agent itself (PRD, "凭据值不得拼接到 shell 字符串…").
- Output of a program that received secrets is redacted before anything else, including an LLM, reads it.
- `confirm-each-run` bindings are approved for each run, by a prompt or a trust lease.
- The variant follows the current branch.

We considered these options:

| Option | Outcome |
| --- | --- |
| direnv-style `export` on `cd`, or `ctxferry shell` | Rejected. Secrets would live in a long-lived shell that every child (git, package scripts, curl) inherits. Output can't be redacted, `confirm-each-run` can't be honoured, and the values go stale after a branch switch. |
| Claude Code `CLAUDE_ENV_FILE` from a `SessionStart` hook | Rejected. Plaintext on disk, inside the whole agent process. |
| `PreToolUse` hook rewriting Bash to `ctxferry exec -- bash -c '<cmd>'` | Deferred. Works in one harness only, parses shell strings, and gives secrets to the whole pipeline (`… && curl …`). |
| Shell functions defined on `cd` | Partial. Reaches interactive shells only, not scripts, Makefiles or agents. |
| **PATH shims plus per-Project auto-exec rules** | **Chosen.** |

## Decision

### Auto-exec rules

A Project carries an optional, synced list of **auto-exec rules** (`Project.autoExec`). A rule is one to eight words. It matches an invocation when the program's base name equals the first word, with `.exe` stripped and compared without case on Windows, and the following arguments start with the remaining words. The rule `dotnet` matches every `dotnet` call. The rule `dotnet test` matches `dotnet test --filter X` but not `dotnet build`.

```bash
ctxferry env auto add dotnet test
ctxferry env auto remove dotnet test
ctxferry env list            # shows the rules
```

A Project has at most 32 rules. Words are plain single-line text without whitespace. The first word is a program name, not a path.

Rules belong to the reviewed definition (`ReviewedDefinition.autoExec`, omitted when empty). Adding or removing a rule therefore needs `trust enable` again on every device, so a rule synced from elsewhere (`curl`, say) delivers nothing until someone reviews it. Because the field is omitted when empty, digests of Projects without rules are unchanged, and the trust format stays `ctxferry-execution-trust-v3`.

### Shims

`ctxferry shim enable` creates the **shim directory** (`<data dir>/shims`). It holds one shim for each program that a rule of a subscribed Project names. On Unix a shim is a symlink to the `ctxferry` executable, so it follows upgrades. On Windows it is a copy named `<program>.exe`, refreshed when the executable is newer. The command prints the PATH line to add, and with `--profile <file>` it writes that line between `ctxferry:begin`/`ctxferry:end` markers. `shim disable` removes the directory and the managed block. `shim status` reports the directory, whether it comes first on PATH, and each shim with its rules. After `env auto add|remove`, `sync` or `join`, the shim set refreshes, but only while shims are enabled. Nothing is installed silently.

When the binary starts under a name that does not begin with `ctxferry`, it runs as a shim for that program. A renamed release download such as `ctxferry-linux-amd64` is still the CLI.

1. **Inside an exec.** When `CTXFERRY_EXEC` is set, it passes through. `exec` and every delivering shim set this variable in the child, so a Makefile run by `ctxferry exec -- make test` can call `dotnet` without a second delivery.
2. **Finding the real program.** It searches PATH with the shim directory left out. If the search finds nothing, the shim fails with `program-not-found`.
3. **No match.** If the working directory has no bound checkout, the Project has no matching rule, or the catalog is missing, the shim passes through. On Unix it replaces itself with the real program through `execve`, which keeps the TTY, signals, environment and exit status exactly as they were. On Windows it runs the program and waits. Discovery opens the catalog read-only and never migrates it.
4. **A rule matches.** The shim runs the normal exec plan for the real program's absolute path, with these differences:
   - The working directory stays the caller's.
   - The child inherits the caller's environment, minus credential material CtxFerry knows about: `CTXFERRY_*` except `CTXFERRY_DATA_DIR`, `BW_*`, `INFISICAL_*`, `GH_TOKEN`, `GITHUB_TOKEN`, `GIT_ASKPASS` and `GIT_CONFIG_*`. The rendered env and `CTXFERRY_EXEC=1` are then added. A shim must not leave the program with a poorer environment than running it bare would, or `DOTNET_ROOT`, `GOPATH` and `SSH_AUTH_SOCK` would vanish behind the user's back. An explicit `ctxferry exec` keeps its neutral base environment.
   - Trust, `confirm-each-run` prompts and leases, and redaction work exactly as for `exec`. As with `exec`, trust is checked only when secrets are delivered. A failure such as `trust-required`, `approval-required` or `endpoint-missing` is reported as `ctxferry: <code>: <message>` on stderr with exit status 1. It never falls back to passthrough. A missing real program exits with status 127.

### Agents

Shims need no harness hook. An agent's shell inherits the user's PATH, so every harness gets them. `context inject` adds a line listing the rules that this device's PATH actually routes through a shim, so the agent knows those commands need no prefix.

## Consequences

- People and agents type `dotnet test`. Secrets go only to the matched program, never to the pipeline around it, and its output is redacted before any pipe reads it.
- No secret is exported, written to disk or kept in a long-lived process. The variant is resolved on every run.
- Every matched run pays for one extra process start and one read-only catalog query. Passthrough on Unix costs nothing once `execve` has run.
- Once secrets are delivered, output goes through the redactor's pipe, so the program loses its TTY (colours, progress bars). Rules should name build and test commands rather than interactive ones. A PTY-backed redactor is future work.
- A shim is a convenience, not a security boundary. An absolute path or `command -p` skips it.
- Older CLIs decode Projects strictly. Until they upgrade, a Project that carries rules makes those devices fail sync with `invalid-catalog`. Projects without rules publish exactly as before.

## Implementation notes

- Schema v17 adds `projects.auto_exec` (JSON array, default `[]`).
- A catalog upgraded from before v16 gets the column during the v16 step, because that step's data migration reads Projects the way this build stores them. A v16 catalog gets it from v17.
- Shim dispatch is in `cmd/ctxferry/main.go`. `cli.RunShim` holds the logic, and `app.PrepareShim` (`internal/app/auto_exec.go`) decides between passthrough and delivery. Passthrough uses `execve` on Unix (`replace_unix.go`) and otherwise runs the program as a child.
- A shim reads the catalog of the data root whose `shims` directory holds it, found from the executable (a Windows copy) or from argv[0] or PATH (a Unix symlink), so shims enabled with `--data-dir` work without `CTXFERRY_DATA_DIR`. Any other start uses the usual data root.
- `ctxferry exec` also sets `CTXFERRY_EXEC=1` in its child. So does every tool CtxFerry runs for itself (Git discovery and sync, `gh`, provider CLIs), so a shim for that tool passes straight through: it never re-enters checkout discovery and never receives a Project's env.
- A rule is stored exactly as typed, so a rule synced from one platform validates on every other. Windows folding (case, `.exe`) applies only when matching an invocation and naming the shim file.
- `shim enable --profile` writes POSIX `export PATH=…` by default, `fish_add_path` for a `.fish` profile and `$env:PATH = …` for a `.ps1` profile.
