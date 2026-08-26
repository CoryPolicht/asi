# Catalog Overrides

Override files supply **target-specific frontmatter** for an agent or skill (tools, model hints, etc.). Body content lives in the shared master files under `catalog/agents/{id}.md` and `catalog/skills/{id}/SKILL.md` unless an override provides its own.

## `_all.md` (this sample catalog's setup)

An empty `_all.md` file (just `---\n---\n`) in an override directory installs **every** catalog agent or skill for that target, using fallback frontmatter from `agents.json` / `skills.json`:

- `catalog/overrides/{target}/agents/_all.md` — install all agents
- `catalog/overrides/{target}/skills/_all.md` — install all skills

This sample catalog ships `_all.md` for every target (`claude`, `copilot`, `openai`, `gemini`) so `asi install <target>` works out of the box for the whole sample set. Without `_all.md`, a target's override directory is opt-in: only agents/skills with an individual override file get installed for that target.

## Per-agent overrides

Add a real override file to customize one agent/skill for one target:

```yaml
# catalog/overrides/claude/agents/code-reviewer.md
---
tools: Read, Grep
---
```

File naming: `claude`/`openai`/`gemini` use `{id}.md`; `copilot` uses `{displayName}.md`. The `agnostic` target has no overrides — it renders neutral `name:`/`description:` frontmatter only, from the master body.

See the main `CLAUDE.md` for the full render pipeline (registries → master bodies → overrides → resolved bodies → rendered targets).
