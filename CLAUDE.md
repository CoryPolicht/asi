# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Overview

`asi` is a cross-tool packaging system for AI agent and skill assets. It maintains a canonical source of truth that is transformed into tool-specific outputs for:

- Claude Code
- GitHub Copilot
- OpenAI Codex / modern OpenAI agents
- Gemini CLI

## Architecture

The system uses a "canonical to target" flow: master assets in `catalog/` are rendered into `targets/` for each tool.

### Catalog Structure (`catalog/`) — Source of Truth

- `agents.json` — Agent metadata: `id`, `displayName`, `description`, `projectDomains`, `skills`, `toolMappings`
- `skills.json` — Skill metadata: `id`, `description`, `projectDomains`
- `agents/{id}.md` — Master body files, shared across all targets
- `skills/{id}/SKILL.md` — Master skill files (agentskills.io spec: YAML frontmatter + body). Directory names must match the skill ID using lowercase, numbers, and hyphens.
- `categories.json` / `categories/*.md` — Optional instruction bundles injected at render time via `--category`
- `overrides/{target}/agents/` and `overrides/{target}/skills/` — Target-specific frontmatter overrides (tools, modelHint)
- `resolved/{target}/agents/` and `resolved/{target}/skills/` — Body-only target-specific text. Committed to the repo so CI doesn't need LLM access.

### Generated Targets (`targets/`) — Optional Cache

Generated subdirectories: `agnostic/`, `claude/`, `copilot/`, `openai/`, `gemini/`.

**Default: in-memory rendering.** Agents and skills are rendered at install time; no pre-generated files are required. The `targets/` directory is treated as an optional cache — use `--use-targets` to install from it instead of re-rendering.

Developers who want to verify target generation can run:

```bash
go run ./cmd/asi sync --targets claude,copilot,openai,gemini
```

### Content Assembly Pipeline

Each generated file is assembled from three sources in priority order:

1. **Resolved body** — `catalog/resolved/{target}/{type}/{filename}` if it exists (body-only, no frontmatter)
2. **Master body** — `catalog/agents/{id}.md` or `catalog/skills/{id}/SKILL.md`
3. **Frontmatter** — `catalog/overrides/{target}/{type}/{filename}` with a `---` YAML block. Falls back to `toolMappings` in `agents.json`.

### Catalog Resolution

`asi` locates its catalog in this order:

1. `catalog.dir` in `~/.asi/config.json` — an explicit override, if set. Note that this path must be the **parent** of a `catalog/` directory (e.g. set it to `/path/to/repo`, not `/path/to/repo/catalog`).
2. Remote sync — when `catalog.source` is `remote` (or `--source remote` is passed), `asi` clones/pulls the configured `remote.url` into a cache directory and reads `catalog/` from there.
3. The `catalog/` directory shipped beside the running binary (`os.Executable()`'s directory) — the default for a normal install.
4. An upward walk from the current working directory looking for `catalog/` — a dev-loop fallback only (needed because `go run` compiles to a temp dir, so `os.Executable()` can't find the repo).
5. A hard error listing every location probed.

```bash
asi config show                                  # print all resolved settings, including catalog.*
asi config set-catalog-dir /path/to/repo         # pin an explicit local catalog root (pass "" to clear)
asi config set-remote https://github.com/corypolicht/asi.git
asi config set-branch main
asi config set-catalog-source remote             # make every run auto-pull from the remote
```

---

## Codebase Structure

The system is implemented in Go under `cmd/asi` and `internal/`:

- **`cmd/asi/main.go`**: Entrypoint to the CLI application.
- **`internal/catalog`**: Parses catalogs, registries, and schemas.
- **`internal/cli`**: Wires Cobra subcommands (`install`, `uninstall`, `sync`, `status`, `list`, `validate`, `config`, `daemon`, `gateway`, `schedule`, `watch`, `run`, `link-docs`).
- **`internal/config`**: Manages client configuration settings.
- **`internal/fsutil`**: Directory creations, file copy operations, path conversions.
- **`internal/install/agnostic`**: Agnostic installation pipeline (installs to `.agents/`).
- **`internal/install/overlay`**: Target-specific overlay installations (claude, gemini, copilot, openai).
- **`internal/render`**: Composes markdown files merging frontmatter overrides and templates.
- **`internal/runtime`**: Scheduler daemon loop and trigger state store.
- **`internal/schedule`**: Reconciles and registers time-based schedules.
- **`internal/tui`**: Tabular printing and command-line prompting.
- **`internal/validate`**: Semantic schema and catalog validator.

---

## Development Workflow

### Syncing & Generating Targets

```bash
# Synchronize all targets without installing
go run ./cmd/asi sync

# Synchronize specific targets
go run ./cmd/asi sync --targets claude,copilot

# Synchronize with category injection
go run ./cmd/asi sync --targets claude --category codebase
```

### Testing

```bash
# Run all tests
go test -v ./...

# Run a single package's tests
go test -v ./internal/render
```

### Validation

```bash
# Validate catalog schemas
go run ./cmd/asi validate
```

### Installation

```bash
# Interactive (prompts for scope and targets)
go run ./cmd/asi install

# Non-interactive
go run ./cmd/asi install --non-interactive --scope both --targets claude,copilot

# Dry run
go run ./cmd/asi install --scope local --targets claude --dry-run

# Uninstall tracked assets
go run ./cmd/asi uninstall --targets claude

# Show install status
go run ./cmd/asi status
```

---

## PR Workflow

1. Edit `catalog/agents.json`, `catalog/skills.json`, master body files, or overrides.
2. `go run ./cmd/asi sync --targets claude,copilot,openai,gemini` — render locally to eyeball output (optional).
3. `go run ./cmd/asi validate` — runs catalog validation.
4. `go test -v ./...` — executes the test suites.
5. Commit catalog changes only. **Never commit `targets/`** — it is a gitignored render-on-demand cache.
