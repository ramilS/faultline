# Sending events

## SDK setup

The dashboard's project setup screen offers a snippet per platform: browser and
JavaScript frameworks, Android, Python (Django, FastAPI, Flask), Go, Ruby (Rails),
PHP (Laravel, Symfony), Rust, and Scala (through the Java SDK). Python, Go, Ruby,
PHP, Rust and Scala were verified with events captured from the real SDKs, replayed
in the Go tests; see
[internal/ingest/testdata/sdk/README.md](../internal/ingest/testdata/sdk/README.md)
for how that works and what it does not cover, notably framework-specific payloads.

## How a request is authenticated

The key is read from the `X-Sentry-Auth` header first, then from the
`sentry_key` query parameter. A request with neither, which is what an SDK
configured with the `tunnel` option sends once your own endpoint forwards the
envelope unchanged to `/api/<project id>/envelope/`, is authenticated by the
`dsn` in the envelope header: its public key is used, and its project id must
match the one in the path, otherwise the request is rejected with `401`. The
DSN's host is not compared, so the tunnel may forward through any proxy.

SDKs released before envelopes post one JSON event to the legacy
`POST /api/<project id>/store/` instead. Polundra accepts it as a one-event
envelope: the same key authentication (`X-Sentry-Auth` or `sentry_key`; a store
body has no `dsn`, so a request with neither gets `401`), allowed domains, rate
limits, inbound filters, durable ingestion and metrics, and the same `200`
`{"id":"…"}`. The body may be sent plain or with `Content-Encoding: gzip` or
`deflate` (zlib); any other encoding gets `415`, and the base64-wrapped bodies of
very old raven clients are not read. An event without an `event_id` is given
one, and an event with `"type":"transaction"` is stored as a transaction.

## Durable ingestion

With `POLUNDRA_SPILL_ENABLED=true` an event is written to a log on disk before the SDK gets
its `200`, and stored from there, so it survives a database outage or a restart. Off by
default.

## CSP reports

Browsers report Content Security Policy violations to
`POST /api/<project id>/security/?sentry_key=<public key>`, the endpoint
Sentry's *Security Headers* setup points them at. Point the policy at it with
either directive, or both while browsers move from one to the other:

```http
Content-Security-Policy: default-src 'self'; report-uri https://polundra.example.com/api/1/security/?sentry_key=<public key>; report-to csp-endpoint
Reporting-Endpoints: csp-endpoint="https://polundra.example.com/api/1/security/?sentry_key=<public key>"
```

Use `Content-Security-Policy-Report-Only` to collect violations without
blocking anything. `report-uri` posts one `application/csp-report` body
(`{"csp-report": {…}}`); `report-to` posts an `application/reports+json` batch
of Reporting API reports, of which those with `"type":"csp-violation"` are read
and the rest skipped. `application/json` is accepted too; any other content type
gets `415`. Add `&sentry_environment=<name>` and `&sentry_release=<version>` to
the URL to tag every report from that page.

Each violation becomes an event titled as Sentry titles it (`Blocked 'script'
from 'cdn.example.com'`, `Blocked inline 'style'`), tagged `effective-directive`,
`blocked-uri` (without its query string) and `blocked-host`, with the page in
`request.url` and the report under `csp`. Events group on the directive and the
blocked host (or scheme, or `'self'` for inline code), so a third-party script
that a policy blocks on every page is one issue, not one per page or per file.
The issue page shows the effective directive, the blocked and document URIs, the
source file and line, the disposition and the policy.

Violations caused by browser extensions and browser-internal pages are dropped
before anything else: a report whose blocked URI, source file or document URI
uses an extension or browser scheme (`chrome-extension`, `moz-extension`,
`safari-extension`, `safari-web-extension`, `ms-browser-extension`,
`edge-extension`, `chrome`, `about`, `resource` and the others in Sentry's
default CSP filter list) is never stored and costs no rate-limit unit; a
request that holds nothing else still costs the one unit every request does.
Everything else goes
through the same admission as an SDK event: key authentication, allowed
domains, the key's and the project's rate limits (one unit per violation),
inbound filters, data scrubbing and durable ingestion. The body is capped at
1 MiB, as in Sentry; a larger one gets `413`, a body that is not JSON or not a
security report gets `400`, and a report naming no known directive is refused
when sent alone and skipped inside a batch. The CORS preflight a `report-to`
batch needs is answered like the envelope endpoint's.
