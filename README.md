# Polundra

**Self-hosted, Sentry-compatible error tracking in one Go binary.** Keep your Sentry
SDKs, point their `dsn` at Polundra, and get grouped issues, readable stack traces and
alerts.

You run one container and a TimescaleDB database. The dashboard is compiled into the
binary, so there is no separate frontend, queue or worker.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/issues-dark.png">
  <img alt="All issues across projects, with 14-day trends" src="docs/screenshots/issues-light.png">
</picture>

## What you get

- **Any Sentry SDK** reports unchanged: browser, Python, Go, Ruby, PHP, Rust, Java,
  Scala, Android and others.
- **Issues** grouped by fingerprint, with your own rules when the default is wrong.
- **Readable stack traces** from source maps, ProGuard/R8 mappings and Apple dSYMs.
- **Alerts** in Telegram, Slack, Discord, Teams, Google Chat, ntfy, Gotify, Zulip or a
  webhook.
- **Tasks** in Linear, GitHub, GitLab, Jira, YouTrack or any tracker with an HTTP API.
- **AI assistants** that read and triage issues over MCP.
- **Sign-in** with a password and two-factor authentication, or any OpenID Connect
  provider.
- **Control over what is stored**: data scrubbing is on by default; filters, rate limits
  and spike protection keep noise out.

Polundra tracks errors and nothing else: no performance dashboards, uptime checks, session
replay, profiling, release health, email notifications or hosted plan. If you need those,
Sentry or GlitchTip may suit you better.

## Quickstart

You need only Docker. Start Polundra and create the owner's account:

```sh
cp .env.example .env
docker compose up --build -d
docker compose exec polundra polundra user create --email admin@example.com --name "Administrator"
```

The last command asks for a password of at least 12 characters. The rest happens in the
dashboard at **http://localhost:8080**:

1. Sign in and create a project.
2. Create an ingest key under **Project settings → SDK setup & keys** and copy its DSN
   into your Sentry SDK. The same page has a snippet for each platform.
3. To let others in, add them under **Administration → Users** and give them projects
   under **Administration → Groups**: a member sees only the projects of their groups.

To check a key without an SDK, send an event with its public value, replacing `1` with
the project id, the last segment of the DSN:

```sh
curl -i "http://localhost:8080/api/1/envelope/?sentry_key=$POLUNDRA_KEY" \
  --data-binary $'{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc"}\n{"type":"event"}\n{"event_id":"9ec79c33ec9942ab8353589fcb2e04dc","level":"error","message":"hello from curl","exception":{"values":[{"type":"DemoError","value":"hello from curl"}]}}\n'
```

To upgrade, pull the new version and run `docker compose up --build -d` again: Compose
applies pending migrations before the server starts. `docker-compose.coolify.yml` does the
same on [Coolify](https://coolify.io) with the prebuilt image. If you run the binary
without Compose, run `polundra migrate up` before starting it.

## Documentation

- [Sending events](docs/sending-events.md): SDKs, authentication, CSP reports
- [Issues and user feedback](docs/issues.md): triage, filters, history
- [Readable stack traces](docs/debug-files.md): source maps, Android, Apple
- [What is stored](docs/data-control.md): scrubbing, retention, allowed domains, rate
  limits, spike protection, inbound filters
- [Notifications](docs/notifications.md) and [issue trackers](docs/issue-trackers.md)
- [AI assistants and MCP](docs/mcp.md): connections, access, agents
- [Accounts and access](docs/accounts.md): groups, invites, two-factor authentication
- [Single sign-on](docs/single-sign-on.md): any OpenID Connect provider
- [Metrics](docs/metrics.md): Prometheus

To build from source or send a change, see [CONTRIBUTING.md](CONTRIBUTING.md).

## License

Polundra is released under the [MIT License](LICENSE).
