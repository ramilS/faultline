# Working on Polundra

Self-hosted, Sentry-compatible error tracker: one Go binary with an embedded React
dashboard, and TimescaleDB. A change that needs another service, queue or worker
needs a strong case.

Read [CONTRIBUTING.md](CONTRIBUTING.md) for checks, commit messages and migration rules.
What follows is what it does not say.

## Commands

- `make test` — linters, Go and dashboard tests; no Docker.
- `go test ./internal/<package>` — one package. Dashboard: `npm test --workspace web -- <file>`.
- `make test-integration` — needs Docker. Files carry `//go:build integration`, so
  `go test` and `go vet` skip them without `-tags=integration`.
- `make test-e2e` — after a change to the ingest path.
- The dashboard is embedded at compile time: run `make build-web` before `make build-go`.

## Where things are

- `cmd/polundra`, `internal/command` — the CLI and the wiring of the server.
- `internal/app` — routes and their access. Every route is listed in the access case
  table of its tests; add a new one there.
- `internal/api` — HTTP handlers of the dashboard and the MCP server (`mcp*.go`).
- `internal/ingest`, `pipeline`, `spill`, `durable` — accepting events and writing them.
- `internal/storage/postgres` — every SQL query. Other packages define the interfaces.
- `internal/auth`, `access`, `apitoken`, `oauth` — sign-in, project access, credentials.
- `internal/issue` — issue queries and triage; `issuedigest` — its Markdown for assistants.
- `web/src/features` — dashboard screens; `web/src/api.ts` — the client of the API.
- `migrations` — numbered SQL files, applied only by `polundra migrate up`.

## Rules

- What an SDK, a visitor or a tracker sent is untrusted. In Markdown it goes inside
  inline code or a fenced block, never next to our own text.
- Project access comes from `access.Scope`. A query that reads project data takes the
  scope and answers "not found" for what it does not cover.
- Users, groups, tokens and single sign-on are never managed over MCP.
- `docs/` describes every MCP tool, endpoint and setting; tests compare part of it. README
  stays an overview that links there.
