# carryon — Architecture & Implementation Plan (v2)

Revised after Plannotator review + independent 2nd opinions from **Astra 6.2** and **Opus 5.5**.

## 1. Goal & Principles

**Goal:** Build `carryon`, the simplest possible **single static Go binary** that any repository can use (like a `Makefile`) by adding a `carryon.yml` or `carryon.yaml` manifest.

**Core principles:**
1. **As simple as possible, yet gets the work done** — one sequential Go interpreter, zero external runtime dependencies, no `go-task` translation layer.
2. **Agent-first** — ships a complete **Grammar Book (`GRAMMAR.md`)**, machine-readable JSON Schema (`carryon schema`), static linter (`carryon validate`), JSON plan output (`carryon check --json`), and non-interactive `--answers` mode so any coding agent can author, validate, and test a `carryon.yml` for any project.
3. **One universal step rule:** `check -> apply (only if missing) -> verify`. Every step is idempotent by construction.
4. **Bootstrap:** `curl -fsSL ... | sh` only for v0 (Homebrew deferred).
5. **Platforms (v0):** macOS (Apple Silicon & Intel), Linux, Windows/WSL (native Windows deferred to v1).
6. **Version pinning:** Optional per step.

**Non-Goals (v0):**
- No `go-task/task/v3` dependency (both Astra 6.2 and Opus 5.5 flagged it as redundant weight).
- No separate `gum` binary (use `charmbracelet/huh` directly in Go — the library `gum` is built on).
- No `patch_json` built-in in v0 (can be done via a checked `run` step; promote to built-in in v1 if repeated).
- No 3-way dotfile merging, no secrets in manifests, no remote URL execution (`carryon github:...`) in v0.

---

## 2. Simplified Architecture (Single Static Go Binary)

```
carryon (single static Go binary — ~5 small packages)
├── CLI
│   ├── carryon [--reconfigure] [--answers file.json]   # detect -> prompt -> apply
│   ├── carryon check [--json]                          # dry-run using same checks as apply
│   ├── carryon validate [file]                         # static schema + expr lint (runs zero commands)
│   ├── carryon schema                                  # emits JSON Schema from Go structs
│   └── carryon version
│
├── Core Engine
│   ├── internal/manifest    # parse carryon.yml / carryon.yaml + strict validation + JSON Schema
│   ├── internal/detect      # cmd, app (macOS /Applications + ~/Applications), path, env, os/arch
│   ├── internal/state       # persist prompt choices in gitignored .carryon.state (never completion flags)
│   ├── internal/prompt      # charmbracelet/huh TUI (select, multiselect, confirm, input) + --answers file
│   ├── internal/expr        # deterministic `when:` evaluator (expr-lang/expr)
│   └── internal/engine      # sequential runner: check -> apply -> verify (plain Go os/exec)
│
└── 4 Orthogonal Step Primitives (internal/steps)
    ├── dir                  # ensure directories exist
    ├── link                 # symlink (default) or copy files/folders/skills into target dirs
    ├── pkg                  # brew, cask, apt, npm, uv, mise, macOS .dmg (optional version)
    └── run                  # check + command (per-OS) + optional interactive: true & message: (login handoffs)
```

### Why this is dramatically simpler than v1
- **Dropped `go-task/task/v3`:** `carryon` already owns step order, `when:`, and idempotency checks. Plain Go `os/exec` is ~50 lines instead of embedding a second task runner.
- **Cut 8 actions to 4 primitives (`dir`, `link`, `pkg`, `run`):**
  - `handoff` is just `run` with `interactive: true`, `message:`, and `check:`.
  - `skills` and `file` are both `link` (defaults to `symlink`).
  - `app` (`.dmg`) is a `macos: { dmg: ... }` target under `pkg`.
  - `patch_json` is deferred to v1.
- **No separate planner:** `carryon check` executes the exact same `check` logic as `apply` (reporting `unknown` if a prerequisite step hasn't run yet).

---

## 3. Agent-First Grammar Book (`GRAMMAR.md`)

Shipped at the root of the repo and embedded in the binary (`carryon schema` + `GRAMMAR.md`), written specifically so coding agents (Claude Code, Pi, Codex, Antigravity) can read one file and generate valid manifests for any repo:

- Complete field-by-field grammar (`version`, `name`, `detect`, `prompts`, `steps`).
- Exact `when:` expression syntax and built-in facts (`os`, `arch`).
- Step semantics (`check -> apply -> verify`, `interactive: true` handoffs, symlink conflict rules).
- 3 worked examples: (1) agent workflow (`resume-curator`), (2) pure skills repo, (3) standard Python/Node dev repo.
- Invalid manifest examples + exact `carryon validate` error messages.

---

## 4. Manifest Example (`carryon.yml` / `carryon.yaml` v1)

```yaml
version: 1
name: resume-curator

detect:
  has_claude:  { cmd: claude }
  has_pi:      { cmd: pi }
  has_herdr:   { app: Herdr }
  has_egolite: { app: "ego lite" }

prompts:
  - id: agents
    type: multiselect
    message: "Which coding agents do you use?"
    options: [claude-code, antigravity, codex]
    default: "has_claude ? ['claude-code'] : []"

steps:
  - name: Create workspace folders
    dir:
      paths: [./output, ./job_applications, ./knowledge_base]

  - name: Install Ego Lite
    when: "os == 'darwin' && !has_egolite"
    pkg:
      macos:
        dmg: "https://cdn.ego.app/..."
        app_name: "ego lite.app"

  - name: Install Herdr
    when: "os == 'darwin' && !has_herdr"
    pkg:
      macos: { cask: herdr-app }

  - name: Install Claude Code
    when: "'claude-code' in agents && !has_claude"
    pkg:
      macos: { brew: claude-code }
      linux: { npm: "@anthropic-ai/claude-code" }

  - name: Install Pi
    when: "('antigravity' in agents || 'codex' in agents) && !has_pi"
    pkg:
      macos: { brew: pi-coding-agent }
      linux: { npm: "@mariozechner/pi-coding-agent" }

  - name: Log in to Codex in Pi
    when: "'codex' in agents"
    run:
      message: "Complete Codex login in Pi, then return here."
      interactive: true
      check: "pi auth check --provider openai"
      cmd: "pi auth login openai"

  - name: Link repo skills
    link:
      source: ./skills
      mode: symlink    # default
      targets:
        - when: "'claude-code' in agents || has_claude"
          path: ~/.claude/skills
        - when: "'antigravity' in agents || 'codex' in agents || has_pi"
          path: ~/.agents/skills
```

---

## 5. Phased Build Plan (Loop-Ready Milestones)

### M1: Skeleton, Manifest Parser, Grammar Book & Agent Tooling
- `git init`, `go.mod`, CLI routing (`carryon`, `check`, `validate`, `schema`, `version`).
- `internal/manifest` (supports both `carryon.yml` and `carryon.yaml`, strict unknown-field rejection).
- `internal/expr` (`expr-lang/expr` wrapper + static reference checker for `validate`).
- `carryon schema` (JSON Schema generated from Go structs) and `GRAMMAR.md` (the agent-first grammar book).
- **Tests:** valid/invalid manifests, both filenames, unknown fields, bad `when:` expressions, undefined variable errors, schema output validity.

### M2: Detection Engine, State Store & `huh` Prompts
- `internal/detect`: `cmd` (`LookPath`), `app` (macOS `/Applications` + `~/Applications` case-insensitive; Linux `.desktop`/`LookPath`), `path` (`~` expansion), `env`, built-in `os`/`arch`.
- `internal/state`: atomic `.carryon.state` read/write (choices only, never completion flags), `--reconfigure` flag, `.gitignore` warning.
- `internal/prompt`: `charmbracelet/huh` (`select`, `multiselect`, `confirm`, `input`) + `--answers <file.json>` non-interactive mode.
- **Tests:** all detectors, case-insensitive macOS app detection, state round-trip, corrupt state file failure mode, non-interactive answers.

### M3: Core Engine (`check -> apply -> verify`) & `dir` / `link` / `run` Primitives
- `internal/engine`: sequential execution, `carryon check` (human table + `--json`), `apply` with `check -> apply -> verify`.
  - Under `check`, steps whose `when:` depends on unanswered prompts report `unknown` without prompting.
  - Under `--answers` (non-interactive mode), an unverified `interactive: true` step exits promptly with an actionable message instead of hanging on stdin.
- `dir`: ensure directories exist.
- `link`: symlink (default) or copy. When `source` is a directory (e.g. `./skills`), creates **one symlink per immediate child** inside `target.path` (so unrelated user skills survive and deleting a target link never deletes repo source). Fail fast on non-symlink conflict (never silently clobber).
- `run`: per-OS command execution via `os/exec`, `check:` idempotency, `interactive: true` + `message:` for login handoffs.
- **Tests:** temp-dir first run -> no-op second run -> drift repair (deleting a target symlink leaves source intact and rerunning restores it, unrelated skills survive) -> conflict failure mode -> interactive handoff skip-when-verified / fail-fast in `--answers` mode / fail-when-still-unverified.

### M4: `pkg` Primitive (`brew`, `cask`, `apt`, `npm`, `uv`, `mise`, macOS `.dmg`)
- Pluggable `CommandRunner` interface for deterministic unit tests.
- Adapters for `brew`, `cask`, `apt`, `npm`, `uv`, `mise` (each with optional `version`).
- macOS `.dmg` installer (`hdiutil attach -nobrowse -quiet`, copy `.app` to `/Applications` or `~/Applications`, `hdiutil detach`, optional sha256 check).
- **Tests:** mocked `CommandRunner` tests for every adapter, missing OS target error, sha256 mismatch failure mode.

### M5: Bootstrap (`curl` Installer & Cross-Compile)
- `install.sh` (detects OS/arch, downloads binary, verifies checksum, installs to `~/.local/bin/carryon`).
- `.goreleaser.yaml` for `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`.

### M6: OrbStack Sandbox E2E Test with `resume-curator`
- Create a clean, zero-secrets `sandbox/resume-curator/` fixture modeled after `~/Drive/workflows/resume-cv` (manifest + sample skills + folders).
- **OrbStack Linux container test (fresh machine simulation):**
  1. Spin up a clean OrbStack container (`ubuntu` or `debian` with `node`/`git`).
  2. Install `carryon` via `install.sh` / built Linux binary.
  3. Run `carryon validate` and `carryon check --json`.
  4. Run `carryon --answers ...` (fresh install: folders, CLIs, skills symlinked).
  5. Run `carryon` a second time -> verify 0 steps executed (100% idempotent).
  6. Delete a symlinked skill and run `carryon` -> verify drift repair.
  7. Run `carryon --reconfigure` switching agent choice -> verify branch switch.
- **macOS sandbox test (temp `HOME`, non-destructive):**
  - Run `carryon check` against `sandbox/resume-curator/` on this Mac to verify accurate detection of `ego lite.app`, `Herdr.app`, `claude`, `pi` without mutating this Mac.

---

## 6. Invariants & Edge Cases (v0)

1. **Manifest discovery:** Support `carryon.yml` and `carryon.yaml`. If **both** exist in the same directory, fail loudly with an error.
2. **Path resolution:** Relative paths (`./skills`, `./output`) always resolve relative to the directory containing the manifest file (not the caller's cwd). `~/` expands to `$HOME`.
3. **Symlink conflicts:**
   - Target already symlinks to the exact same source -> `SKIP (satisfied)`.
   - Target does not exist -> create symlink.
   - Target is an existing file, directory, or symlink pointing elsewhere -> **fail loudly** with the conflicting path; never silently overwrite.
4. **OS detection & OS-only steps:** Detected natively via Go's `runtime.GOOS` (`darwin` = macOS, `linux` = Linux/WSL, `windows` = Windows). The schema restricts OS-specific adapters (`macos:` allows `brew`/`cask`/`dmg`/`npm`/`uv`/`mise`; `linux:` allows `apt`/`brew`/`npm`/`uv`/`mise`) so OS/adapter mismatches fail `carryon validate`. At runtime, if a `pkg:` or `run:` step only defines `macos:` (e.g., `Herdr` cask) and runs on `linux`, mark it `SKIP (not for linux)` rather than crashing; if a required package manager is missing or install fails, fail loudly. Empty `pkg:`/`run:` blocks fail `validate`.
5. **Fail loudly:** Sequential execution stops immediately on the first failed step with a non-zero exit code, printing the failing step name and command stderr. Never fail silently.

## 7. Verification & Safety Rules

- `go test -race ./...` passes at every milestone (happy path, boundary cases, invalid input, failure modes).
- Never mutate Arjun's live `~/.claude`, `~/.agents`, `/Applications`, or `~/Drive/workflows/resume-cv`.
- Never copy secrets or personal data into this repo.

## 8. Deferred to v1 (TODO)

- Stale `.carryon.state` detection (e.g., checksum/invalidation when manifest prompt options change).
- Homebrew tap/formula (`brew install carryon`).
- Native Windows support (v0 covers macOS, Linux, WSL).
- `patch_json` built-in primitive.
- Remote repo shorthand (`carryon github:user/repo`).
