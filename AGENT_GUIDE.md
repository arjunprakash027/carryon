# carryon — Agent Authoring Guide

> **Direct raw URL (fetch without installing `carryon`):**
> `https://raw.githubusercontent.com/arjunprakash027/carryon/main/AGENT_GUIDE.md`
>
> **Full formal spec:**
> `https://raw.githubusercontent.com/arjunprakash027/carryon/main/GRAMMAR.md`

This document gives coding agents everything required to author a valid, idiomatic `carryon.yml` (or `carryon.yaml`) for any repository **without downloading `carryon` first**.

**Important:** You can write a manifest using this guide alone, but **testing and verification MUST be performed with `carryon`** (`carryon validate`, `carryon check --json`, and a sandboxed `carryon --answers` run) before shipping the manifest.

---

## 1. Mental Model

`carryon` is a single static Go binary that automates repository and machine setup across **macOS**, **Linux / WSL**, and **Windows**.

When run in a repository containing `carryon.yml` (or `carryon.yaml`), `carryon` executes a deterministic 4-stage pipeline:

1. **Detect** — evaluates `detect:` rules and built-in facts (`os`, `arch`).
2. **Prompt** — loads saved answers from `.carryon.state` (gitignored), asks any missing `prompts:` interactively (or reads `--answers <file.json>` in non-interactive/CI mode), and persists choices.
3. **Evaluate** — walks `steps:` in order; evaluates each step's structured `when:` condition against `os`, `detect` facts, and prompt answers.
4. **Execute (`check -> apply -> verify`)** — skips already-satisfied steps, applies only missing steps, and re-checks after apply (except `agent`, which launches a background Herdr session directly). Fails loudly on the first error.

---

## 2. Top-Level Schema (`version: 1`)

- **Filename:** `carryon.yml` or `carryon.yaml` at the repository root. Never commit both (having both fails validation).
- **Strict parsing:** Unknown fields anywhere in the YAML are rejected.
- **No secrets:** Never put API keys, tokens, or personal credentials in `carryon.yml`. Use `run` with `interactive: true` for auth/login handoffs.

```yaml
version: 1
name: my-project

detect:
  # key: { cmd | app | path | env }

prompts:
  # - id, type, message, options, default, when

steps:
  # - name, when, and EXACTLY ONE of: dir | link | pkg | run | git | agent
```

### Built-in facts
- `os`: `"darwin"` (macOS), `"linux"` (Linux / WSL), or `"windows"` — matched via `when: { os: ... }`
- `arch`: `"arm64"` or `"amd64"` (reserved built-in name)

---

## 3. `detect:` Rules

Each key must be a valid identifier (`[a-zA-Z_][a-zA-Z0-9_]*`), cannot collide with `os`/`arch` or any prompt `id`, and must set **exactly one** of:

| Field | What it checks (returns `bool`) |
|---|---|
| `cmd` | Binary exists on `PATH` (`exec.LookPath`) |
| `app` | GUI app installed (macOS `/Applications` + `~/Applications` case-insensitive; Linux `.desktop` / `PATH`; Windows `Program Files` / `LOCALAPPDATA\Programs` / `PATH`) |
| `path` | File or directory exists (`~/` expands to `$HOME`; relative paths resolve from the manifest directory) |
| `env` | Environment variable is set and non-empty |

---

## 4. `prompts:` Rules

| Field | Required | Semantics |
|---|---|---|
| `id` | yes | Identifier stored in `.carryon.state` and referenced by `when:` conditions |
| `type` | yes | `select`, `multiselect`, `confirm`, or `input` |
| `message` | yes | Prompt text shown to the user |
| `options` | `select`/`multiselect` only | Non-empty list of unique strings (forbidden on `confirm`/`input`) |
| `when` | no | Structured `when:` condition controlling whether the prompt is asked |
| `default` | no | Plain YAML value matching the prompt type: `string` (`select`/`input`), `[]string` (`multiselect`), or `bool` (`confirm`). No expression strings. |

---

## 5. `steps:` — The 6 Primitives

Every step requires `name` and **exactly one** primitive (`dir`, `link`, `pkg`, `run`, `git`, or `agent`), plus optional structured `when:`.

### 5.1 `dir` — Ensure directories exist
```yaml
- name: Create workspace folders
  dir:
    paths: [./output, ./data]
```
Relative paths resolve from the manifest directory; `~/` expands to `$HOME`.

### 5.2 `link` — Symlink (default) or copy files/folders/skills
```yaml
- name: Install repo skills
  link:
    source: ./skills
    mode: symlink          # optional: "symlink" (default) or "copy"
    targets:
      - when:
          selected:
            agents: claude-code
        path: ~/.claude/skills
      - when:
          selected:
            agents: codex
        path: ~/.agents/skills
```
- When `source` is a directory, `carryon` creates **one link per immediate child** inside `target.path` (unrelated user files/skills survive; `.DS_Store` and `._*` are automatically ignored).
- **Conflict safety:** If a target path already exists as a real file/dir or a symlink pointing elsewhere, `carryon` fails loudly and never overwrites it.
- Tip for Windows: use `mode: copy` if users may not have Windows Developer Mode enabled for symlinks.

### 5.3 `pkg` — Cross-platform package / app installer
Define at least one OS block (`macos`, `linux`, `windows`). Each OS block allows **exactly one** adapter (+ optional `version`):

| OS key | Allowed adapters |
|---|---|
| `macos` | `brew`, `cask`, `dmg` (requires `app_name`, optional `sha256`), `npm`, `uv`, `mise` |
| `linux` | `apt`, `brew`, `npm`, `uv`, `mise` |
| `windows` | `winget`, `npm`, `uv`, `mise` |

```yaml
- name: Install Claude Code
  when:
    selected:
      agents: claude-code
    not: [has_claude]
  pkg:
    macos: { brew: claude-code }
    linux: { npm: "@anthropic-ai/claude-code" }
    windows: { npm: "@anthropic-ai/claude-code" }
```
- Using a disallowed adapter under an OS key (e.g. `linux: { dmg: ... }` or `macos: { winget: ... }`) fails `carryon validate`.
- If a `pkg` step has no block for the current OS, `carryon` marks it `SKIPPED (not for <os>)`.

### 5.4 `run` — Checked command / interactive login handoff
Executes `sh -c` on macOS/Linux and `powershell -NoProfile -ExecutionPolicy Bypass -Command` on Windows.

| Field | Semantics |
|---|---|
| `cmd` | Cross-platform command (cannot combine with `macos`, `linux`, or `windows`) |
| `macos` / `linux` / `windows` | OS-specific commands |
| `check` | Command that exits `0` when already satisfied (run before and after apply) |
| `message` | Text printed before running (e.g. instructions for login handoffs) |
| `interactive` | `true` attaches stdin/stdout/stderr for user login; fails fast under `--answers` if unverified |

```yaml
- name: Log in to Codex in Pi
  when:
    selected:
      agents: codex
  run:
    message: "Complete Codex login in Pi, then return here."
    interactive: true
    check: "pi auth check --provider openai"
    cmd: "pi auth login openai"
```

### 5.5 `git` — Clone and optionally sync a GitHub / Git repository
```yaml
- name: Clone companion skills repo
  git:
    repo: "owner/repo"        # GitHub shorthand -> https://github.com/owner/repo.git, or full URL
    path: ~/projects/repo
    ref: main                 # optional branch or tag
    update: false             # optional: true runs git pull --ff-only if already cloned
```
- If `path` is already a non-empty non-git directory or points to a different `origin`, `carryon` fails loudly.

### 5.6 `agent` — Launch a Herdr-managed coding agent session
Launches a background agent terminal via `hc run --bg --outlive-parent --json`. No `check` and no `wait`.

| Field | Required | Semantics |
|---|---|---|
| `harness` | yes | One of `claude`, `pi`, `codex` (passes `--no-daemon`), or `agy` (passes `--prompt-interactive`) |
| `prompt` | one of `prompt` / `prompt_file` | Inline prompt string (mutually exclusive with `prompt_file`) |
| `prompt_file` | one of `prompt` / `prompt_file` | Path to prompt file (manifest-relative or `~/`); read and embedded on launch (mutually exclusive with `prompt`) |
| `model` | no | Optional model identifier (`--model <model>`) |
| `cwd` | no | Working directory (manifest-relative or `~/`, defaults to manifest directory) |

```yaml
- name: Verify setup with Codex
  agent:
    harness: codex
    model: gpt-5.3-codex
    cwd: .
    prompt_file: ./prompts/verify.md
```
- Requires `hc` and the configured `harness` binary to exist on `PATH`; fails loudly if either is missing.

---

## 6. Structured `when:` Grammar

`when:` is a structured YAML object. String `when:` expressions are **rejected**. Multiple fields in one `when:` block are **ANDed** together, and at least one field must be set:

| Field | Value | Semantics |
|---|---|---|
| `os` | string or list of strings (`darwin`, `linux`, `windows`) | Current OS matches |
| `all` | list of boolean facts (`detect` keys or `confirm` prompt IDs) | All are `true` |
| `any` | list of boolean facts | At least one is `true` |
| `one_of` | list of boolean facts | Exactly one is `true` (XOR) |
| `not` | list of boolean facts | All are `false` |
| `selected` | map of `prompt_id: value` | `confirm` -> `bool`; `select`/`multiselect`/`input` -> string or list of strings (matches if any listed value matches) |

---

## 7. Complete Example Manifest

```yaml
version: 1
name: my-agent-project

detect:
  has_claude: { cmd: claude }
  has_pi:     { cmd: pi }
  has_uv:     { cmd: uv }

prompts:
  - id: agents
    type: multiselect
    message: "Which coding agents do you use?"
    options: [claude-code, codex]
    default: [claude-code]

steps:
  - name: Create workspace folders
    dir:
      paths: [./data, ./output]

  - name: Clone shared templates
    git:
      repo: "example-org/shared-templates"
      path: ./templates

  - name: Install uv
    when:
      not: [has_uv]
    pkg:
      macos: { brew: uv }
      linux: { brew: uv }
      windows: { winget: astral-sh.uv }

  - name: Install Claude Code
    when:
      selected:
        agents: claude-code
      not: [has_claude]
    pkg:
      macos: { brew: claude-code }
      linux: { npm: "@anthropic-ai/claude-code" }
      windows: { npm: "@anthropic-ai/claude-code" }

  - name: Link repo skills
    link:
      source: ./skills
      targets:
        - when:
            selected:
              agents: claude-code
          path: ~/.claude/skills
        - when:
            selected:
              agents: codex
          path: ~/.agents/skills

  - name: Launch onboarding agent
    when:
      any: [has_pi, has_claude]
    agent:
      harness: pi
      cwd: .
      prompt_file: ./prompts/onboard.md
```

---

## 8. Common Mistakes (Caught by `carryon validate`)

1. Setting more than one action on a single step (e.g. both `dir:` and `run:`).
2. Combining `cmd:` with `macos:` / `linux:` / `windows:` on a `run:` step.
3. Using a wrong OS adapter (e.g. `cask`/`dmg` under `linux:`, `apt` under `macos:`, `winget` under `linux:`).
4. Using a string for `when:` (must be a structured object with `os`, `all`, `any`, `one_of`, `not`, or `selected`), or referencing an undeclared fact/prompt.
5. Having both `carryon.yml` and `carryon.yaml` in the same directory.
6. Putting `options:` on a `confirm` or `input` prompt, or using a mismatched YAML type for `default:`.
7. Using `dmg:` without `app_name:`.
8. Setting both `prompt` and `prompt_file` (or neither) on an `agent:` step, or using an unsupported `harness`.

---

## 9. Mandatory Verification Workflow (With `carryon` Installed)

After authoring `carryon.yml`, verify it with `carryon` before shipping:

```sh
carryon validate .                         # static schema + expression check (runs zero commands)
carryon check --json .                     # non-destructive dry-run (never prompts)
carryon --answers /tmp/answers.json        # non-interactive sandboxed apply
carryon check --json .                     # confirm second run is idempotent (0 missing steps)
```
