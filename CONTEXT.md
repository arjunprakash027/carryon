# carryon: context & design direction

Updated: 2026-12-11 (reframed from a personal dotfiles/agent-workflow repo into a general-purpose setup runner).

## Goal

A drop-in setup runner (like a `Makefile`) that **any repo** can ship with — a skills repo, a resume-curator project, a dev workspace, or a personal machine setup.

Running one command (`carryon`) in a repo:
1. **Detects** what is already on the machine (OS, installed CLIs, apps, agent tools, folders).
2. **Asks** the user when there are choices (e.g. "Do you use Claude Code, Antigravity, or Codex?").
3. **Installs and configures only what is missing** based on detected state + user answers (apps, CLIs, folders, configs, skills placed into the right target).
4. **Handles interactive handoffs** (e.g. pausing for the user to log in to Codex/Antigravity, then resuming).
5. **Stays idempotent** — running it a second time skips satisfied steps and brings the machine back in sync.

## Constraints

| Topic | Requirement |
|---|---|
| Target platforms | macOS (Apple silicon), Linux, Windows (WSL acceptable) |
| Audience | Reusable by other people; never embeds personal data or secrets |
| Secrets / auth | Handled via interactive handoffs (user logs in or pastes keys locally) |
| Re-runs | Idempotent; safe to run repeatedly to sync/repair |
| Specific tools to support | Standard package managers (Homebrew, apt, winget, mise, uv, npm) plus vendor-distributed apps like Ego Lite (DMG) and Herdr (`herdr-app` cask) |

## Tool landscape (checked 2026-12-11)

No single existing tool covers all five capabilities (drop-in per-repo manifest + cross-platform app/CLI detection + interactive branching prompts + login handoffs + idempotent sync):

| Tool | Lang | Stars | What it does well | Where it falls short |
|---|---|---|---|---|
| `go-task/task` (Taskfile) | Go | 16.5k | Drop-in per-repo YAML, `status:` idempotency checks, `interactive: true` | No built-in OS package/app detection or branching wizard; repos must hand-write shell scripts |
| `casey/just` | Rust | 37.2k | Clean per-repo command runner | No idempotency primitives, no OS package abstraction, no prompts |
| `jdx/mise` | Rust | 37.0k | Version-pinned CLIs (`mise.lock`), env vars, task runner | Not for GUI apps, interactive branching wizards, or login handoffs |
| `comtrya/comtrya` | Rust | 611 | Declarative localhost provisioning (`package`, `file`, `directory`, `command`, `macos`, `git`, `binary`) | No interactive prompts/branching, no login handoffs, weak Windows story |
| `twpayne/chezmoi` | Go | 22.5k | Dotfiles templating, prompts, `run_onchange_` scripts, native Windows | Built for one user's home dir, not a drop-in per-repo project runner |
| `pyinfra-dev/pyinfra` | Python | 6.2k | Fast idempotent local provisioning in Python | Requires Python pre-installed; feels like infra-as-code, not a drop-in Makefile |
| `charmbracelet/gum` | Go | 24.9k | Polished interactive TUI prompts for scripts | Only the prompt UI; not a runner or provisioner |

### Architectural options

1. **Thin convention over existing tools (`Taskfile` + `gum` + `mise`):**
   - Zero custom engine to maintain, but every repo repeats boilerplate OS checks and install logic in shell.
2. **Small custom CLI + declarative manifest (`carryon.yaml`):**
   - Single binary (Go or Rust) or `uvx` CLI that reads `carryon.yaml` and provides first-class primitives (`detect`, `prompt`, `pkg`, `app`, `dir`, `file`, `skills`, `handoff`, `run`), delegating actual installs to `brew`/`winget`/`apt`/`mise`/`curl`.
   - Cleanest author UX for dropping into any repo; tradeoff is owning and maintaining the runner + OS adapters.
3. **Python engine (`pyinfra` + interactive front-end):**
   - Full Python flexibility and existing idempotency layer, but heavier bootstrap requirement on fresh machines.

## Manifest sketch (resume-curator example)

```yaml
name: resume-curator
version: 1

detect:
  has_claude:  { cmd: claude }
  has_pi:      { cmd: pi }
  has_herdr:   { app: Herdr }
  has_egolite: { app: "Ego Lite" }

prompts:
  - id: agents
    type: multiselect
    message: "Which coding agents do you use?"
    options: [claude-code, antigravity, codex]
    default: "{{ if has_claude }}[claude-code]{{ end }}"

steps:
  - name: Create workspace folders
    dir:
      paths: [./resumes, ./output, ./notes]

  - name: Install Ego Lite
    when: "!has_egolite"
    app:
      macos: { dmg: "https://cdn.ego.app/..." }

  - name: Install Herdr
    when: "!has_herdr"
    pkg:
      macos: { cask: herdr-app }

  - name: Install Claude Code
    when: "'claude-code' in agents && !has_claude"
    pkg:
      npm: "@anthropic-ai/claude-code"

  - name: Install Pi
    when: "('antigravity' in agents || 'codex' in agents) && !has_pi"
    pkg:
      npm: "@mariozechner/pi-coding-agent"

  - name: Configure Codex in Pi
    when: "'codex' in agents"
    run: "pi config enable codex"
    handoff:
      message: "Log in to Codex in the prompt below, then press Enter to continue."
      run: "pi auth login codex"
      verify: "pi auth status codex"

  - name: Configure Antigravity in Pi
    when: "'antigravity' in agents"
    run: "pi config enable antigravity"
    handoff:
      message: "Log in to Antigravity, then press Enter to continue."
      run: "pi auth login antigravity"
      verify: "pi auth status antigravity"

  - name: Install repo skills
    skills:
      source: ./skills
      targets:
        - when: "'claude-code' in agents || has_claude"
          path: ~/.claude/skills
        - when: "'antigravity' in agents || 'codex' in agents || has_pi"
          path: ~/.agents/skills
```

## Decided direction (2026-12-11)

- **Architecture:** Single static Go binary — sequential interpreter (`os/exec` + `charmbracelet/huh` + `expr-lang/expr`), **no `go-task/task/v3`**, **4 primitives** (`dir`, `link`, `pkg`, `run`). Confirmed by 2nd opinions from Astra 6.2 and Opus 5.5.
- **Agent-first:** Ships `GRAMMAR.md` (full manifest grammar book), `carryon schema` (JSON Schema), `carryon validate`, `carryon check --json`, and `--answers` non-interactive mode.
- **Bootstrap:** `curl ... | sh` only for v0 (Homebrew deferred).
- **Manifest filename:** Both `carryon.yml` and `carryon.yaml`.
- **Skills default mode:** `symlink`.
- **Version pinning:** Optional per step.
- **E2E test:** `sandbox/resume-curator/` tested in a fresh **OrbStack container** (plus non-destructive `carryon check` on macOS for `ego lite.app` and `Herdr.app`).
- **Plan:** Revised in `PLAN.md` (v2) for Plannotator review before building (followed by `loopgen` + Ralph loop).

## Rules for the master agent

- Arjun drives this project. Wait for his direction before building anything.
- Do not install tools or change this machine's config without his approval.
- Never copy secrets or personal data into this repo.
- Follow `~/Drive/CLAUDE.md` and `~/.claude/CLAUDE.md`.
