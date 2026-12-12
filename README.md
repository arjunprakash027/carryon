# carryon

A single-binary, declarative, idempotent setup runner that ships inside any repository via `carryon.yml` (or `carryon.yaml`).

Run `carryon` in a repo to:
1. **Detect** what is already on the machine (CLIs on `PATH`, macOS/Linux GUI apps, paths, env vars).
2. **Prompt** the user interactively when setup branches on personal choices (and persist those answers in `.carryon.state`).
3. **Install and link only what is missing** using six primitives: `dir`, `link`, `pkg`, `run`, `git`, and `agent` (Herdr-backed coding agent sessions).
4. **Handle interactive handoffs** (such as CLI login flows) with pre/post verification, while failing fast in non-interactive runs (`--answers`).
5. **Audit safely** without mutating the machine (`carryon check --json`) and validate manifests statically (`carryon validate`, `carryon schema`).

## Motivation

Repositories that combine developer tools, GUI apps, coding-agent skills, and authenticated CLIs almost always end up with a brittle `README.md` checklist or an imperative `setup.sh` / `Makefile`.

Those scripts break down quickly:
- They assume a single OS or package manager, or bury platform logic in ad-hoc shell conditionals.
- They re-run blindly or silently overwrite existing user files and symlinks.
- They cannot branch cleanly on user choices (e.g., "which coding agents do you use?") and remember those answers on re-runs.
- They cannot be inspected or dry-run cleanly by humans or AI agents before executing.

Existing tools solve pieces of this problem well, but none combine a **drop-in per-repo manifest**, **machine/GUI-app detection**, **interactive branching prompts**, **cross-platform package + `.dmg`/cask installs**, **conflict-safe symlink fan-out**, and **interactive login handoffs** in a single zero-dependency binary.

## When to use carryon (and when not to)

**Use `carryon` when:**
- A repository needs a single-command onboarding flow that mixes CLIs, macOS GUI apps (Homebrew casks or `.dmg`), workspace folders, conditional symlinks (such as agent skills), and interactive auth handoffs.
- Different users of the same repo need different branches based on what they already have installed or choose at prompt time.
- You want a machine-readable schema (`carryon schema`), static linting (`carryon validate`), and read-only drift checks (`carryon check --json`) for both humans and coding agents.

**Do not use `carryon` when:**
- You only need to pin language runtimes or isolated project toolchains — use `mise`, `devbox`, `flox`, or `devenv`.
- You only need macOS/Linux package installation with no prompts or symlinks — use a `Brewfile` (`brew bundle`).
- You are managing a personal home directory of dotfiles across machines — use `chezmoi` or `dotbot`.
- You already run enterprise infrastructure-as-code and do not mind a Python runtime — use `Ansible`.

## How carryon compares to existing tools

| Tool | Primary focus | What `carryon` does differently |
|---|---|---|
| **Make (`Makefile`)** | File-timestamp build automation and raw shell recipes | `carryon` natively detects CLIs/GUI apps/paths/env, runs interactive branching prompts with saved state, installs packages/DMGs across OSes, checks/applies/verifies every step idempotently, and validates manifests statically. |
| **Task (`Taskfile.yml`)** | Modern YAML task runner with `status:` checks and confirm prompts | `Taskfile` is a general task runner; repos still hand-write shell scripts for OS detection, package/app installs, multiselect wizards, and symlink conflict checks. `carryon` makes those first-class primitives. |
| **just** | Clean per-repo command runner | `just` has no idempotency model, package abstraction, machine detection, or interactive prompt state. |
| **Ansible (`connection: local`)** | Full configuration management in YAML (Python) | Closest in capability (idempotent modules, `vars_prompt`, `--check`), but requires a Python runtime and verbose playbook/role boilerplate. `carryon` is a single static binary built for a 40-line drop-in repo manifest. |
| **Comtrya** | Single-binary Rust localhost provisioner | Strong declarative local provisioning, but no interactive branching prompt wizard, no login handoffs, and no `--answers` non-interactive replay. |
| **Homebrew Bundle (`Brewfile`)** | Declarative macOS/Linux CLI and GUI app (`cask`, `mas`) installs | Packages only. No interactive prompts, no non-cask `.dmg` installs, no conditional symlink fan-out, and no interactive login handoffs. |
| **mise / Devbox / Flox / devenv** | Isolated, reproducible project runtimes and CLI environments | Strictly CLI/headless toolchains. None manage macOS GUI `.app`/`.dmg` installs, interactive branching wizards, or interactive login handoffs. |
| **Chezmoi** | Personal dotfiles templating, prompts, and home-dir sync | Built to manage one user's entire home directory, not as a drop-in setup runner embedded inside third-party repositories. |
| **Dotbot** | Lightweight YAML dotfiles symlink bootstrapper | Specializes in symlinks and raw shell hooks; no built-in machine/app detection, package adapters, or interactive branching prompts. |
| **Metapac** | Declarative multi-backend package synchronization | Strictly package sync across package managers; no prompts, symlinks, app detection, or login handoffs. |
| **Ota (`ota.yaml`)** | Per-repo readiness and execution contract for humans, CI, and agents | Focuses on repo toolchains, tasks, and agent guardrails (`writable_paths`, `safe_tasks`), not macOS GUI apps (`.dmg`/casks), interactive branching prompts, or login handoffs. |
| **pyinfra** | Python-native local and remote infrastructure automation | Requires Python and reads like infrastructure-as-code rather than a drop-in declarative repo manifest with built-in TUI prompts. |
| **gum** | Interactive terminal prompt components for shell scripts | Only provides the prompt UI; it is not a manifest runner, detector, or idempotent provisioner. |

## Install

Prebuilt binary (macOS / Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/arjunprakash027/carryon/main/install.sh | bash
```

Prebuilt binary (Windows, PowerShell):

```powershell
irm https://raw.githubusercontent.com/arjunprakash027/carryon/main/install.ps1 | iex
```

Both installers verify the download against `checksums.txt` and support `CARRYON_REPO`, `CARRYON_VERSION`, and `CARRYON_INSTALL_DIR` overrides.

Or build from source (Go 1.27+):

```sh
go install github.com/arjunprakash027/carryon/cmd/carryon@latest
```

## Usage

```sh
carryon [--reconfigure] [--answers file.json] [path]
carryon check [--json] [path]
carryon validate [path]
carryon schema
carryon version
```

- `carryon [path]` — detect state, run any unanswered prompts, and apply missing steps (`check -> apply -> verify`).
- `carryon --reconfigure [path]` — re-prompt and overwrite choices saved in `.carryon.state`.
- `carryon --answers answers.json [path]` — non-interactive run for CI or agents; fails fast if an unverified `interactive: true` step is reached.
- `carryon check [--json] [path]` — read-only audit of every step (`satisfied`, `missing`, `skipped`, `conflict`, `failed`, or `unknown`). It never executes manifest-provided shell commands and never fetches over the network: a step whose status can only be resolved by running its `check:` command or fetching its Git repo is reported `unknown` instead. Run `carryon` to apply.
- `carryon validate [path]` — statically validate YAML fields, OS/adapter rules, structured `when:` conditions, prompt defaults, and `agent:` configs without running commands.
- `carryon schema` — print the JSON Schema for `carryon.yml`.

### Safe by default

- **Read-only checks:** `carryon check` runs no manifest shell commands and performs no network fetches; anything it cannot verify without side effects is reported `unknown`.
- **Version pins are enforced, not assumed:** a `pkg` `version:` pin is only satisfied on an exact match (brew/apt/npm/uv/mise). A different installed version is reported as a conflict and carryon refuses to replace it; pins on adapters that cannot report versions (cask, winget, dmg) fail loudly.
- **Git refs are conflicts, not surprises:** an existing checkout on the wrong branch/tag is reported as a conflict and left untouched — carryon never switches branches or pulls over it.
- **Copy mode never overwrites:** `link` with `mode: copy` only creates missing files; an existing destination is reused when its content matches and fails loudly ("refusing to overwrite") when it differs.

## Structured `when:` and `agent:` Primitive

- **Structured `when:`** — conditions use a typed YAML mapping with `os`, `all`, `any`, `one_of`, `not`, and `selected` (multiple keys are ANDed; string `when:` expressions are rejected). Prompt `default:` values use plain YAML values.
- **`agent:`** — launches a background Herdr session (`hc run --bg --outlive-parent`) for `claude`, `pi`, `codex` (passing `--no-daemon`), or `agy` (passing `--prompt-interactive`), with mutually exclusive `prompt` or `prompt_file` (read and embedded on launch), plus optional `model` and `cwd`. Verifies `hc` and the harness binary exist on `PATH` and fails loudly if missing.

## Example `carryon.yml`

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
    default: [claude-code]

steps:
  - name: Create workspace folders
    dir:
      paths: [./output, ./job_applications, ./knowledge_base]

  - name: Install Ego Lite
    when:
      os: darwin
      not: [has_egolite]
    pkg:
      macos:
        dmg: "https://cdn.ego.app/ego-lite.dmg"
        app_name: "ego lite.app"

  - name: Install Herdr
    when:
      os: darwin
      not: [has_herdr]
    pkg:
      macos: { cask: herdr-app }

  - name: Install Claude Code
    when:
      selected:
        agents: claude-code
      not: [has_claude]
    pkg:
      macos: { brew: claude-code }
      linux: { npm: "@anthropic-ai/claude-code" }

  - name: Log in to Codex in Pi
    when:
      selected:
        agents: codex
    run:
      message: "Complete Codex login in Pi, then return here."
      interactive: true
      check: "pi auth check --provider openai"
      cmd: "pi auth login openai"

  - name: Link repo skills
    link:
      source: ./skills
      mode: symlink
      targets:
        - when:
            selected:
              agents: claude-code
          path: ~/.claude/skills
        - when:
            selected:
              agents: [antigravity, codex]
          path: ~/.agents/skills

  - name: Verify workspace with Pi
    when:
      any: [has_pi, has_claude]
    agent:
      harness: pi
      cwd: .
      prompt_file: ./prompts/verify.md
```

See [GRAMMAR.md](GRAMMAR.md) for the complete manifest specification and [AGENT_GUIDE.md](AGENT_GUIDE.md) for the coding-agent authoring guide.
