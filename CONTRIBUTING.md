# Contributing to Polundra

Bug reports, SDK compatibility reports and pull requests are welcome.

## Reporting

- **Bugs and feature requests**: open an issue from one of the templates.
- **An SDK that does not work with Polundra**: use the bug template and name the
  SDK, its version and the integration (Django, Laravel, the Android Gradle
  plugin…). If you can, attach the envelope the SDK sent, with secrets removed.
- **Security vulnerabilities**: do not open a public issue. Report them privately
  through the repository's *Security* tab (*Report a vulnerability*).

## Before you write code

Open an issue first for anything larger than a bug fix, so we can agree on the
approach before you spend time on it. Polundra deliberately stays one binary plus
TimescaleDB: a change that needs another service, queue or worker needs a strong
case.

## Development setup

You need Go (the version in `go.mod`), Node.js 22+ and Docker:

```sh
make install   # npm ci
make build     # dashboard, then the server binary that embeds it
make help      # every target
```

- `cmd/polundra`: the entrypoint of the server and the command line
- `internal`: the backend
- `web`: the embedded React dashboard
- `migrations`: PostgreSQL and TimescaleDB migrations
- `skills`: agent skills for assistants connected over [MCP](docs/mcp.md)
- `e2e`: real Sentry SDKs run against a disposable Polundra; see
  [e2e/README.md](e2e/README.md)

To run the whole stack locally, follow the [Quickstart](README.md#quickstart).

## Checks

Run before opening a pull request:

```sh
make test              # Go linters, Go tests, dashboard type-check and tests
make test-integration  # real PostgreSQL/TimescaleDB; needs Docker
```

Integration tests share one TimescaleDB container. A killed run leaves it behind for the
next one to reuse; `make test-integration-clean` removes it.

If you touched the ingest path (envelope parsing, grouping, symbolication,
uploads), also run:

```sh
make test-e2e          # real Sentry SDKs against a disposable stack
```

The unit tests check our own reading of the Sentry protocol; only the e2e suite
catches a misreading of it.

## Pull requests

- One change per pull request, with tests for the behaviour it adds or fixes.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/):
  `feat:`, `fix:`, `docs:`, `refactor:`, `test:`, `chore:`, then a short sentence
  in the imperative mood about what changes for the user, for example
  `fix: keep the issue link when a webhook is retried`.
- A schema change is a new numbered migration in `migrations/` with both `up` and
  `down` files. Never edit a migration that has shipped in a release: existing
  deployments have already applied it. A migration must also succeed on data an
  older release could have written.
- Update the page in `docs/` when behaviour, configuration or an endpoint changes.

By contributing you agree that your contribution is released under the
[MIT License](LICENSE).
