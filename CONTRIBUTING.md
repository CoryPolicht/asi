# Contributing to asi

This repository is a **filtered public mirror** of a tool developed and used
privately by its maintainer. The canonical, day-to-day development happens in
a private repository; this mirror is exported periodically so the tool can be
used and improved by people outside that private setup.

## What this means in practice

- **PRs are welcome.** Bug fixes, new catalog renderers, CLI improvements,
  documentation fixes — all fair game.
- **Reviews are manual.** There is a single maintainer, and every PR is read
  and reviewed by hand.
- **Accepted changes are ported upstream.** If a PR is accepted, the
  maintainer applies the equivalent change in the private repository and it
  flows back out to this mirror on the next export. This means merges here
  may sometimes lag, or a change may land here as a differently-shaped commit
  than the one you opened — the content is what's ported, not necessarily the
  commit history.
- **No CI runs on PRs yet.** There is no automated build/test/lint gate on
  this mirror at the moment. That's a known gap, not an oversight — it's
  deferred work. Until it exists, please run `go build ./...`, `go test
  ./...`, and `go run ./cmd/asi validate` locally before opening a PR, and
  say so in the PR description.

## Before you open a PR

1. Make sure `go build ./...` succeeds.
2. Run `go test ./...` and confirm nothing regresses.
3. If you touched the catalog (`catalog/agents.json`, `catalog/skills.json`,
   agent/skill bodies, or overrides), run `go run ./cmd/asi validate` and
   `go run ./cmd/asi sync --targets claude,copilot,openai,gemini` to confirm
   the catalog still renders cleanly.
4. Keep changes focused — smaller, single-purpose PRs are easier to review
   and port.

## Reporting issues

Open a GitHub issue with a clear description, reproduction steps if
applicable, and the output of `asi --version`. Since there's no CI here,
please also include enough context (OS, Go version) to reproduce the problem
locally.

## Code of conduct

Be respectful and constructive. This is a solo-maintained project reviewed
in the maintainer's spare time — patience is appreciated.
