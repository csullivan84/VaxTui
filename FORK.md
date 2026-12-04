# VaxTui

VoiceOver-first fork of [boldsoftware/shelley](https://github.com/boldsoftware/shelley) by Christopher Sullivan.

**Product name:** VaxTui  
**Binary:** still `shelley` (upstream-compatible; rename later if needed)  
**Default branch:** `main` (this tree is the product; `fork/lazy-sunday` was the early work branch)

**Purpose:** Screen-reader-friendly coding agent UI for a single-user blind operator.

**Upstream:** `upstream` remote → `boldsoftware/shelley`  
**Origin:** `origin` remote → [`csullivan84/VaxTui`](https://github.com/csullivan84/VaxTui)

## Tracking policy (soft independence)

VaxTui is its own product. It does **not** track every Shelley release.

- Keep the `upstream` remote.
- Merge `upstream/main` on **our cadence** — when a batch has real value (scroll/Safari fixes, models, tools, security) or the merge debt is still manageable.
- Skip pure cosmetic thrash if it only rewrites a11y hot paths for no operator win.
- Prefer merge commits over long-lived rebases of the whole fork history.
- Do **not** hard-split (drop upstream) until a11y is stable *and* merge cost exceeds the value of a few weeks of upstream work.

When resolving conflicts: keep VaxTui a11y contracts (announcer, tool bodies, VO focus hygiene, screen-reader mode) and adopt upstream behavior around them.

## Fork deltas (high level)

- Onboarding accepts an OpenRouter API key, stored in Shelley's own `~/.config/shelley/providers.json` (mode 0600)
- VoiceOver status announcements (agent working / idle / stream faults)
- Tool and transcript a11y (collapsed output stays reachable, live-region hygiene)
- Screen reader mode in the overflow menu (expand tools; markdown still via command palette)
- Herds — durable terminal packs with open/close-all and focus-only PTY attach
- Journal of agent collaboration: `lazy.md` (historical; not product branding)

## Upstream ports: what to cut

The owner set this list on 2026-12-03. It applies to Shelley ports only; Telescope keeps its own list in its `AGENTS.md`, and neither list borrows from the other.

Cut:

- OpenAI: ChatGPT or Codex subscription sign-in, GPT-Live voice calls, and new OpenAI API endpoints. The owner judges them poor value.
- Importing Hermes or OpenCode tokens. People build their own proxy or use an API key.
- Vim mode (the owner's taste).
- PrimeVue past 4.5.5, for its licence baggage.
- ghostty-web terminals (upstream `c6723762`): likely inaccessible, so they stay out until checked with VoiceOver.
- Auto-upgrade: it would replace VaxTui's build with upstream's.
- exe.dev-only features (gateway, VMs, Slack, texting, push): they need exe.dev's servers.
- Workspace mode (upstream's pinned Assistant that routes work into projects). VaxTui keeps its own workspaces.
- Upstream branding.
- LazyCue, upstream's move to a new test framework. Skip the test rewrites, not the features they test.
- AWS and Cloudflare R2.

Parked: MCP Apps (tool views; upstream `0e49dcba`, `15df9e18`). Port them when an MCP server in use offers a view worth having, after a VoiceOver check. MCP connectors (integrations) are already in VaxTui.

Missing features, not cuts: projects, profiles, chapters and secrets tools. VaxTui never took them, so their commits conflict. Drop their parts when porting the rest of a commit, and port one only as a whole feature when the owner asks. The archive store needs no entry: upstream removed it (`691d4e2b`).

Allowed: new dependencies. A licence check matters only when updating a package to its latest version breaks building or running and upstream has declined that version.

## Upstream contributions

Do not pretend this is a CLA-bound upstream contribution unless it is deliberately upstreamed. Upstream PRs should be focused a11y slices without personal journal noise.
