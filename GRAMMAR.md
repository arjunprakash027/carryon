# carryon Manifest Grammar (v1)

This document is the authoritative specification for authoring `carryon.yml` / `carryon.yaml` manifests.
Run `carryon schema` to emit the machine-readable JSON Schema and `carryon validate [path]` to lint a manifest without executing any commands.

## 1. File Discovery & Path Resolution

- Accepted filenames: `carryon.yml` or `carryon.yaml` in the target directory.
- If **both** `carryon.yml` and `carryon.yaml` exist in the same directory, `carryon` fails loudly.
- Relative paths (such as `./output` or `./skills`) always resolve relative to the directory containing the manifest, never the caller's working directory.
- Leading `~/` expands to `$HOME`.
- Unknown YAML fields are rejected strictly (`KnownFields`).

## 2. Top-Level Schema

```yaml
version: 1            # required, must be 1
name: my-project      # required, non-empty string
detect: { ... }       # optional map of boolean machine-state probes
prompts: [ ... ]      # optional list of interactive prompts
steps: [ ... ]        # required, non-empty list of setup steps
```

### 2.1 `detect`

Maps a valid identifier (`^[a-zA-Z_][a-zA-Z0-9_]*$`, excluding built-ins `os` and `arch`) to **exactly one** probe:

| Field | Type | Semantics |
|---|---|---|
| `cmd` | string | `true` if executable is found via `PATH` (`exec.LookPath`). |
| `app` | string | `true` if app bundle exists in `/Applications` or `~/Applications` on macOS (case-insensitive, `.app` optional), or via desktop entry / `LookPath` on Linux. |
| `path` | string | `true` if file or directory exists (supports `~/` and manifest-relative paths). |
| `env` | string | `true` if environment variable is set and non-empty. |

### 2.2 `prompts`

Each prompt collects one user choice and persists it in gitignored `.carryon.state` (never completion flags).

| Field | Type | Required | Rules |
|---|---|---|---|
| `id` | string | yes | Valid identifier; must not collide with `os`, `arch`, `detect` keys, or other prompt IDs. |
| `type` | enum | yes | One of `select`, `multiselect`, `confirm`, `input`. |
| `message` | string | yes | Non-empty prompt label. |
| `options` | `[]string` | `select` / `multiselect` | Non-empty unique non-empty strings. Forbidden on `confirm` and `input`. |
| `default` | YAML value | no | Plain YAML value matching the prompt type: `string` (`select`/`input`), `[]string` (`multiselect`), or `bool` (`confirm`). Expression strings are not supported. |
| `when` | `When` object | no | Structured boolean condition evaluated against `os`, `detect`, and earlier prompts. |

Runtime answer types:
- `select` -> `string`
- `multiselect` -> `[]string`
- `confirm` -> `bool`
- `input` -> `string`

### 2.3 Structured Conditions (`when`)

`when` is a structured YAML mapping (string expressions are rejected by `carryon validate`). At least one condition field must be set; multiple fields in the same `when` block are **ANDed** together.

| Field | Type | Semantics |
|---|---|---|
| `os` | `string` or `[]string` | Matches current `runtime.GOOS` (`"darwin"`, `"linux"`, `"windows"`). |
| `all` | `[]string` | All listed boolean facts (`detect` keys or `confirm` prompt IDs) must be `true`. |
| `any` | `[]string` | At least one listed boolean fact must be `true`. |
| `one_of` | `[]string` | Exactly one listed boolean fact must be `true` (XOR). |
| `not` | `[]string` | All listed boolean facts must be `false`. |
| `selected` | `map[string]MatchValue` | Matches prompt answers by prompt ID. `confirm` prompts require a `bool`; `select`, `multiselect`, and `input` prompts accept a `string` or non-empty `[]string` (true if any listed value matches). |

Static validation rules:
- Every key in `all`, `any`, `one_of`, and `not` must be a declared `detect` key or `confirm` prompt ID (for prompt `when`, only earlier prompts are in scope).
- Every key in `selected` must be a declared prompt ID, and for `select`/`multiselect` prompts every listed value must be in the prompt's `options`.
- Empty `when: {}` or string `when:` fails `carryon validate`.

## 3. Step Primitives (`steps`)

Every step (except `agent`, which is launch-only) follows the universal rule: **`check -> apply (only if missing) -> verify`**.
Sequential execution stops immediately on the first failing step with a non-zero exit code.

**Read-only check contract.** `carryon check` is strictly non-mutating: it never executes manifest-provided shell commands (including `run.check:`) and never fetches from the network (no `git fetch`). When a step's status can only be resolved by running or fetching, `carryon check` reports `unknown` instead. Reported statuses are `satisfied`, `missing`, `skipped`, `unknown`, `conflict`, and `failed`.

Common step fields:
- `name` (required): human-readable step title.
- `when` (optional): structured boolean condition; if `false`, step is skipped. Under `carryon check`, if `when` references an unanswered prompt, status is reported as `unknown` without prompting.
- **Exactly one** of `dir`, `link`, `pkg`, `run`, `git`, or `agent` must be set.

### 3.1 `dir`

Ensures one or more directories exist (`mkdir -p`).

```yaml
- name: Create workspace folders
  dir:
    paths: [./output, ./job_applications]
```

### 3.2 `link`

Symlinks (default) or copies a file or directory into one or more target directories.

```yaml
- name: Link repo skills
  link:
    source: ./skills
    mode: symlink       # optional: symlink (default) | copy
    targets:
      - when:
          selected:
            agents: claude-code
        path: ~/.claude/skills
      - when:
          selected:
            agents: [antigravity, codex]
        path: ~/.agents/skills
```

Semantics:
- When `source` is a directory, `carryon` creates **one symlink per immediate child** inside each matching `target.path`. Unrelated user files/skills in `target.path` are preserved, and deleting a target symlink never deletes repo source files.
- Conflict rules (symlink mode):
  - Target already symlinks to the exact same resolved source -> `SKIP (satisfied)`.
  - Target does not exist -> create symlink (creating parent directories as needed).
  - Target is an existing file, directory, or symlink pointing elsewhere -> **fail loudly** with the conflicting path; never silently overwrite.
- Copy-mode safety (`mode: copy`):
  - Only **missing** files and directories are created. Existing destinations are never truncated or overwritten, even if one appears between check and copy.
  - Existing destination with content identical to the source -> `SKIP (satisfied)` (compared in fixed-size chunks, so memory use stays bounded for large files).
  - Existing destination with different content -> **fail loudly** (`refusing to overwrite`), leaving the user's file untouched.

### 3.3 `pkg`

Installs a package or application using an OS-appropriate adapter. At least one of `macos`, `linux`, or `windows` must be defined.

Allowed adapters by OS (enforced by schema and `carryon validate`):
- `macos`: **exactly one** of `brew`, `cask`, `dmg`, `npm`, `uv`, `mise` (+ optional `version`). When `dmg` is used, `app_name` is required and `sha256` is optional. `app_name` and `sha256` are invalid without `dmg`.
- `linux`: **exactly one** of `apt`, `brew`, `npm`, `uv`, `mise` (+ optional `version`). `cask`, `dmg`, and `winget` are rejected by `validate`.
- `windows`: **exactly one** of `winget`, `npm`, `uv`, `mise` (+ optional `version`). `brew`, `cask`, `dmg`, and `apt` are rejected by `validate`.

Runtime behavior:
- If a `pkg` step does not define an adapter for the current OS, it is marked `SKIP (not for <os>)`.
- If the required package manager is missing or installation fails, execution stops loudly.
- **Version pins** (`version:`) are verified on the `brew`, `apt`, `npm`, `uv`, and `mise` adapters: the package is satisfied only when the installed version matches the pin (with normalization for dpkg epochs and `v` prefixes). A different installed version is reported as a **conflict** with both versions named, and the existing install is left untouched. On apply, carryon **refuses to replace** a differently-versioned install (`refusing to replace`) instead of downgrading or upgrading underneath the user.
- **Version verification limitations:** the `cask`, `winget`, and `dmg` adapters cannot reliably report an installed version, so a `version:` pin on them **fails loudly** (remove the pin or switch to an adapter with version support). Without a `version:` pin these adapters check existence only (`cask` installs the latest cask version; `dmg` installs the artifact at the pinned URL).

### 3.4 `run`

Executes a shell command (`sh -c` on macOS/Linux, `powershell -NoProfile -ExecutionPolicy Bypass -Command` on Windows) with optional idempotency `check` and interactive handoff.

| Field | Type | Semantics |
|---|---|---|
| `cmd` | string | Cross-platform shell command. Cannot be combined with `macos`, `linux`, or `windows`. |
| `macos` | string | macOS-only shell command. |
| `linux` | string | Linux/WSL-only shell command. |
| `windows` | string | Windows PowerShell command. |
| `check` | string | Shell command that exits `0` when the step is already satisfied (used before and after apply). It is **never executed** during `carryon check`: in that read-only audit the step is reported `unknown` instead of running the command. |
| `message` | string | Human-readable instruction shown before running (especially for login handoffs). |
| `interactive` | bool | Connects stdin/stdout/stderr directly to the terminal. Under `--answers` (non-interactive mode), an unverified `interactive: true` step fails fast instead of hanging on stdin. |

At least one of `cmd`, `macos`, `linux`, or `windows` must be set.

### 3.5 `git`

Clones (and optionally fast-forward updates) a Git / GitHub repository.

| Field | Type | Semantics |
|---|---|---|
| `repo` | string | GitHub `owner/repo` shorthand (expands to `https://github.com/owner/repo.git`) or full `https://` / `git@` URL. |
| `path` | string | Destination directory (relative to manifest dir or `~/`). |
| `ref` | string | Optional branch or tag. A fresh clone uses `git clone --branch <ref>`. An existing checkout is verified against `ref` with read-only local git commands: satisfied when the current branch is named `ref`, or when `HEAD` sits at `ref`'s commit (e.g. a tag). |
| `update` | bool | Optional. If `true` and already cloned, runs `git pull --ff-only` on apply (fails loudly if dirty/diverged). Fetching happens **only on apply** — `carryon check` never fetches and reports `unknown` about update status. Default `false` (skip once cloned). |

Conflict rules:
- If `path` exists and is a non-empty non-git directory or points to a different `origin` remote, `carryon` fails loudly and never overwrites it.
- If an existing checkout is on a different branch/tag than `ref`, carryon reports a **conflict** (current vs expected ref) and leaves the checkout untouched — it never switches branches or pulls over the user's checkout. Apply fails loudly with the same error. If `ref` cannot be resolved locally, check reports `unknown`; apply fetches once from `origin`, re-verifies, and still fails loudly rather than guessing.
- A failing `git fetch` during apply fails loudly with git's error output (never swallowed into a vague "fetch needed").

### 3.6 `agent`

Launches a background coding agent session managed by Herdr (`hc run --bg --outlive-parent --json`).

| Field | Type | Required | Semantics |
|---|---|---|---|
| `harness` | enum | yes | One of `claude`, `pi`, `codex`, or `agy`. |
| `prompt` | string | one of `prompt` / `prompt_file` | Inline prompt passed to the agent. Mutually exclusive with `prompt_file`. |
| `prompt_file` | string | one of `prompt` / `prompt_file` | Path to a prompt file (manifest-relative or `~/`); read and embedded on launch. Mutually exclusive with `prompt`. |
| `model` | string | no | Optional model identifier passed via `--model <model>`. |
| `cwd` | string | no | Working directory for the agent session (manifest-relative or `~/`, defaults to manifest directory). |

```yaml
- name: Run onboarding verification
  agent:
    harness: codex
    model: gpt-5.3-codex
    cwd: .
    prompt_file: ./prompts/verify.md
```

Runtime behavior:
- **No `check` and no `wait`**: `agent` steps always launch on apply and return immediately after `hc run --bg` succeeds (printing `hc attach <address>` when `hc` returns a terminal address).
- **Binary verification**: both `hc` and the configured `harness` binary must exist on `PATH`; `carryon` fails loudly if either is missing.
- **Harness invocations**:
  - `claude`: `claude [--model <model>] <prompt>`
  - `pi`: `pi [--model <model>] <prompt>`
  - `codex`: `codex --no-daemon [--model <model>] <prompt>`
  - `agy`: `agy [--model <model>] --prompt-interactive <prompt>`
- If `HERDR_SPACE` is set in the environment, `carryon` attaches `--label herdr.space=<value>`.

## 4. Worked Examples

### 4.1 Agent Workflow (`resume-curator`)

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

### 4.2 Pure Skills Repository

```yaml
version: 1
name: team-skills

prompts:
  - id: targets
    type: multiselect
    message: "Install skills for which tools?"
    options: [claude-code, codex]

steps:
  - name: Link skills
    link:
      source: ./skills
      targets:
        - when:
            selected:
              targets: claude-code
          path: ~/.claude/skills
        - when:
            selected:
              targets: codex
          path: ~/.agents/skills
```

### 4.3 Python & Node Dev Repository

```yaml
version: 1
name: web-api

detect:
  has_uv:   { cmd: uv }
  has_node: { cmd: node }

steps:
  - name: Create local data dirs
    dir:
      paths: [./.local/cache, ./logs]

  - name: Install uv
    when:
      not: [has_uv]
    pkg:
      macos: { brew: uv }
      linux: { brew: uv }

  - name: Sync Python dependencies
    run:
      check: "test -d .venv"
      cmd: "uv sync"

  - name: Install Node dependencies
    when:
      all: [has_node]
    run:
      check: "test -d node_modules"
      cmd: "npm ci"
```

## 5. Invalid Manifests & `carryon validate` Diagnostics

1. **Unknown field:**
   ```yaml
   version: 1
   name: bad
   unknown_key: true
   steps:
     - name: d
       dir: { paths: [./x] }
   ```
   Error: `decode manifest YAML: yaml: unmarshal errors: line 3: field unknown_key not found in type manifest.Manifest`

2. **Both `carryon.yml` and `carryon.yaml` present:**
   Error: `ambiguous manifest: both carryon.yml and carryon.yaml exist in <dir>`

3. **OS/adapter mismatch (`dmg` under `linux`):**
   ```yaml
   version: 1
   name: bad3
   steps:
     - name: bad
       pkg:
         linux:
           dmg: https://example.com/a.dmg
   ```
   Error: `decode manifest YAML: yaml: unmarshal errors: line 7: field dmg not found in type manifest.LinuxPkg`

4. **Undefined fact in `when`:**
   ```yaml
   version: 1
   name: bad4
   steps:
     - name: d
       when:
         all: [missing_var]
       dir: { paths: [./x] }
   ```
   Error: `steps[0].when.all[0]: unknown or non-boolean fact "missing_var"`

5. **String `when` (rejected):**
   Using a string value for `when` instead of a structured mapping fails YAML decoding (`cannot unmarshal !!str into manifest.When`).

6. **Invalid `agent` configuration:**
   - Unsupported `harness` (must be `claude`, `pi`, `codex`, or `agy`).
   - Setting both `prompt` and `prompt_file`, or setting neither.
