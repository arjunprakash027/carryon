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
| `default` | expr | no | Expression evaluated against built-ins, `detect`, and earlier prompts. |
| `when` | bool expr | no | Boolean expression evaluated against built-ins, `detect`, and earlier prompts. |

Runtime answer types:
- `select` -> `string`
- `multiselect` -> `[]string`
- `confirm` -> `bool`
- `input` -> `string`

### 2.3 Expressions (`when` and `default`)

Expressions use [`expr-lang/expr`](https://expr-lang.org/docs/language-definition).

Built-in variables (always defined):
- `os`: Go `runtime.GOOS` (`"darwin"`, `"linux"`, `"windows"`).
- `arch`: Go `runtime.GOARCH` (`"arm64"`, `"amd64"`).

Common operators:
- Equality / comparison: `==`, `!=`
- Logical: `&&`, `||`, `!`
- Membership: `'claude-code' in agents`
- Ternary: `has_claude ? ['claude-code'] : []`

Every identifier referenced in `when` or `default` must be declared in built-ins, `detect`, or `prompts` (for prompt `when`/`default`, only earlier prompts are in scope). Undefined variables fail `carryon validate`.

## 3. Step Primitives (`steps`)

Every step follows the universal rule: **`check -> apply (only if missing) -> verify`**.
Sequential execution stops immediately on the first failing step with a non-zero exit code.

Common step fields:
- `name` (required): human-readable step title.
- `when` (optional): boolean expression; if `false`, step is skipped. Under `carryon check`, if `when` references an unanswered prompt, status is reported as `unknown` without prompting.
- **Exactly one** of `dir`, `link`, `pkg`, or `run` must be set.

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
      - when: "'claude-code' in agents || has_claude"
        path: ~/.claude/skills
      - when: "'codex' in agents || has_pi"
        path: ~/.agents/skills
```

Semantics:
- When `source` is a directory, `carryon` creates **one symlink per immediate child** inside each matching `target.path`. Unrelated user files/skills in `target.path` are preserved, and deleting a target symlink never deletes repo source files.
- Conflict rules:
  - Target already symlinks to the exact same resolved source -> `SKIP (satisfied)`.
  - Target does not exist -> create symlink (creating parent directories as needed).
  - Target is an existing file, directory, or symlink pointing elsewhere -> **fail loudly** with the conflicting path; never silently overwrite.

### 3.3 `pkg`

Installs a package or application using an OS-appropriate adapter. At least one of `macos`, `linux`, or `windows` must be defined.

Allowed adapters by OS (enforced by schema and `carryon validate`):
- `macos`: **exactly one** of `brew`, `cask`, `dmg`, `npm`, `uv`, `mise` (+ optional `version`). When `dmg` is used, `app_name` is required and `sha256` is optional. `app_name` and `sha256` are invalid without `dmg`.
- `linux`: **exactly one** of `apt`, `brew`, `npm`, `uv`, `mise` (+ optional `version`). `cask`, `dmg`, and `winget` are rejected by `validate`.
- `windows`: **exactly one** of `winget`, `npm`, `uv`, `mise` (+ optional `version`). `brew`, `cask`, `dmg`, and `apt` are rejected by `validate`.

Runtime behavior:
- If a `pkg` step does not define an adapter for the current OS, it is marked `SKIP (not for <os>)`.
- If the required package manager is missing or installation fails, execution stops loudly.

### 3.4 `run`

Executes a shell command (`sh -c` on macOS/Linux, `powershell -NoProfile -ExecutionPolicy Bypass -Command` on Windows) with optional idempotency `check` and interactive handoff.

| Field | Type | Semantics |
|---|---|---|
| `cmd` | string | Cross-platform shell command. Cannot be combined with `macos`, `linux`, or `windows`. |
| `macos` | string | macOS-only shell command. |
| `linux` | string | Linux/WSL-only shell command. |
| `windows` | string | Windows PowerShell command. |
| `check` | string | Shell command that exits `0` when the step is already satisfied (used before and after apply). |
| `message` | string | Human-readable instruction shown before running (especially for login handoffs). |
| `interactive` | bool | Connects stdin/stdout/stderr directly to the terminal. Under `--answers` (non-interactive mode), an unverified `interactive: true` step fails fast instead of hanging on stdin. |

At least one of `cmd`, `macos`, `linux`, or `windows` must be set.

### 3.5 `git`

Clones (and optionally fast-forward updates) a Git / GitHub repository.

| Field | Type | Semantics |
|---|---|---|
| `repo` | string | GitHub `owner/repo` shorthand (expands to `https://github.com/owner/repo.git`) or full `https://` / `git@` URL. |
| `path` | string | Destination directory (relative to manifest dir or `~/`). |
| `ref` | string | Optional branch or tag (`git clone --branch <ref>`). |
| `update` | bool | Optional. If `true` and already cloned, runs `git pull --ff-only` (fails loudly if dirty/diverged). Default `false` (skip once cloned). |

Conflict rule: if `path` exists and is a non-empty non-git directory or points to a different `origin` remote, `carryon` fails loudly and never overwrites it.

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
    default: "has_claude ? ['claude-code'] : []"

steps:
  - name: Create workspace folders
    dir:
      paths: [./output, ./job_applications, ./knowledge_base]

  - name: Install Ego Lite
    when: "os == 'darwin' && !has_egolite"
    pkg:
      macos:
        dmg: "https://cdn.ego.app/ego-lite.dmg"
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
      mode: symlink
      targets:
        - when: "'claude-code' in agents || has_claude"
          path: ~/.claude/skills
        - when: "'antigravity' in agents || 'codex' in agents || has_pi"
          path: ~/.agents/skills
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
        - when: "'claude-code' in targets"
          path: ~/.claude/skills
        - when: "'codex' in targets"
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
    when: "!has_uv"
    pkg:
      macos: { brew: uv }
      linux: { brew: uv }

  - name: Sync Python dependencies
    run:
      check: "test -d .venv"
      cmd: "uv sync"

  - name: Install Node dependencies
    when: "has_node"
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

4. **Undefined variable in `when`:**
   ```yaml
   version: 1
   name: bad4
   steps:
     - name: d
       when: "missing_var == true"
       dir: { paths: [./x] }
   ```
   Error: `steps[0].when: invalid boolean expression "missing_var == true": unknown name missing_var`
