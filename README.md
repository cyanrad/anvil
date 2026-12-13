# Steel

An agentic coding harness built for long-running projects where quality matters.

![Steel](docs/screenshot.png)

## Highlights

- **Multi-provider agents** — Run Claude, Cursor, and Gemini side by side with seamless context handoffs.
- **Safe parallel threads** — Hard per-file write locks and shared decision history prevent concurrent agents from colliding.
- **Projects, tasks & docs** — Kanban tickets, Obsidian-style `[[wiki-linked]]` knowledge pages, and approval gates built in.
- **Git & GitHub workflow** — Manage branches, worktrees, diffs, PRs, and issues directly inside the app.

## Running

Requires [Go](https://go.dev/), [Node.js](https://nodejs.org/), and [Wails v3](https://v3.wails.io/).

```bash
# Development mode (hot reload)
wails3 dev

# Production build (outputs to build/release/steel.exe)
wails3 build
```
