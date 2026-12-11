<p align="center">
  <img src="assets/logo.svg" alt="carryon logo" width="112" height="112" />
</p>

<h1 align="center">carryon</h1>

<p align="center">
  <strong>A single-binary, agent-first setup runner for any repository.</strong><br/>
  Drop a <code>carryon.yml</code> in your repo — detect what is installed, ask what the user needs, install only what is missing, and keep machines in sync across macOS, Linux/WSL, and Windows.
</p>

---

> **Pre-release notice (`v0.1.0-alpha`):** `carryon` is in active pre-release development. Test your manifests with `carryon validate` and `carryon check` (ideally in a container or sandbox first) before relying on it on a primary machine. Community feedback, bug reports, platform testing (especially Windows & Linux distros), and PRs are very welcome.

---

## Why carryon?

READMEs rot and 20-step setup instructions break on different machines. `carryon` gives any repo — an AI agent/skills workflow, a software project, a team handoff, or a personal workstation setup — a declarative `carryon.yml` that runs the same predictable pipeline everywhere:

```
detect machine  -->  ask branching prompts  -->  check  -->  apply missing  -->  verify
```

- **Single static Go binary** — zero runtime dependencies (no Python, Node, `jq`, or `gum` required on the target machine).
- **Idempotent by construction** — every step follows `check -> apply (only if missing) -> verify`. Re-running `carryon` skips what is already done and repairs drift.
- **Interactive when needed, scriptable for CI & agents** — built-in TUI prompts (`charmbracelet/huh`) for humans, plus `--answers <file.json>` and `carryon check --json` for automation.
- **Fail-loud safety** — never silently overwrites existing files or conflicting symlinks; stops on the first failed step with clear stderr.
- **Agent-first** — designed so coding agents can read one internet-accessible guide and write valid manifests for any repo.

---

## For AI Agents (No Download Required to Author)

Coding agents (Claude Code, Pi, Codex, Cursor, etc.) can read the full authoring guide directly from the internet without installing `carryon` first:

- **Agent Authoring Guide (raw Markdown):**
  `https://raw.githubusercontent.com/arjunprakash027/carryon/main/AGENT_GUIDE.md`
- **Formal Manifest Grammar:**
  `https://raw.githubusercontent.com/arjunprakash027/carryon/main/GRAMMAR.md`

> Agents can write `carryon.yml` from `AGENT_GUIDE.md` alone, **but testing and validation must be done with `carryon`** (`carryon validate`, `carryon check --json`, and a sandboxed run).

---

## Install

### macOS & Linux / WSL (bash / curl)
```sh
curl -fsSL https://raw.githubusercontent.com/arjunprakash027/carryon/main/install.sh | sh
```
Installs `carryon` to `~/.local/bin/carryon` and verifies its SHA-256 checksum.

### Windows (PowerShell)
```powershell
irm https://raw.githubusercontent.com/arjunprakash027/carryon/main/install.ps1 | iex
```
Installs `carryon.exe` to `%USERPROFILE%\.local\bin\carryon.exe`, verifies its SHA-256 checksum, and adds it to your user `PATH`.

### From source (Go 1.24+)
```sh
go install github.com/arjunprakash027/carryon/cmd/carryon@latest
```

---

## Quickstart

```sh
cd your-repo
carryon validate .         # static schema + expression check (runs zero commands)
carryon check .            # dry-run preview (never mutates anything)
carryon                    # detect -> prompt -> apply -> verify
carryon --reconfigure      # re-ask prompts, ignoring saved .carryon.state
carryon schema             # emit versioned JSON Schema
```

---

## Example `carryon.yml`

```yaml
version: 1
name: resume-curator

detect:
  has_claude:  { cmd: claude }
  has_pi:      { cmd: pi }
  has_herdr:   { app: Herdr }
  has_egolite: { cmd: ego-browser }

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

  - name: Clone shared templates
    git:
      repo: "example-org/shared-templates"
      path: ./templates

  - name: Install Claude Code
    when: "'claude-code' in agents && !has_claude"
    pkg:
      macos: { brew: claude-code }
      linux: { npm: "@anthropic-ai/claude-code" }
      windows: { npm: "@anthropic-ai/claude-code" }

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
      targets:
        - when: "'claude-code' in agents || has_claude"
          path: ~/.claude/skills
        - when: "'antigravity' in agents || 'codex' in agents || has_pi"
          path: ~/.agents/skills
```

---

## The 5 Primitives

| Primitive | Purpose |
|---|---|
| `dir` | Ensure workspace directories exist |
| `link` | Symlink (default, one link per child) or copy files, folders, and agent skills without clobbering existing files |
| `pkg` | Install packages/apps per OS (`macos`: `brew`, `cask`, `dmg`, `npm`, `uv`, `mise`; `linux`: `apt`, `brew`, `npm`, `uv`, `mise`; `windows`: `winget`, `npm`, `uv`, `mise`) |
| `run` | Run checked shell commands (`sh` on Unix, PowerShell on Windows) and `interactive: true` login handoffs |
| `git` | Clone (and optionally fast-forward update) GitHub / Git repositories (`owner/repo` shorthand or full URL) |

---

## Contributing & Community Help

`carryon` is an early pre-release and community help is genuinely appreciated:
- Try writing a `carryon.yml` for one of your repos and report rough edges or confusing error messages.
- Test on different Linux distros, WSL2, and native Windows setups.
- Open issues for missing package adapters or manifest ergonomics, or submit PRs with tests (`go test -race ./...`).

---

## License

[MIT](LICENSE)
