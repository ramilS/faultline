# Metrics

Polundra can serve Prometheus metrics at `GET /metrics`. It is off by default
and never served on the public listener: set `POLUNDRA_METRICS_ADDR` to a
second address, and only that listener answers `/metrics`.

```sh
POLUNDRA_METRICS_ADDR=:9090
POLUNDRA_METRICS_TOKEN=$(openssl rand -hex 24)   # optional, 16 characters minimum
```

With a token set, a scrape must send `Authorization: Bearer <token>`; anything
else gets `401`. Without one, whoever can reach the address can read the
metrics, so leave the token empty only when the address is reachable by your
scraper alone. Compose passes both variables through but does not publish the
port: a Prometheus on the same Docker network scrapes `polundra:9090`.

```yaml
scrape_configs:
  - job_name: polundra
    static_configs:
      - targets: ["polundra:9090"]
    authorization:
      credentials_file: /etc/prometheus/polundra-token
```

No metric carries a project, issue or key label, so nothing tenant-specific is
published and the number of series is fixed:

- `polundra_ingest_envelopes_accepted_total`, and
  `polundra_ingest_envelopes_rejected_total{reason}` with `reason` one of
  `auth`, `origin`, `size`, `parse`, `rate_limit`, `spike_protection`, `spill_full`, `internal`.
- `polundra_ingest_events_accepted_total`: error events in accepted
  envelopes, counted before deduplication.
- `polundra_ingest_envelope_items_total{type,outcome}`: items of accepted
  envelopes. `outcome` is `stored` for `event`, `transaction`, `feedback` and
  `user_report`, and `dropped`
  for every other type (sessions, client reports, attachments…); a type outside
  Sentry's documented list is counted as `other`.
- `polundra_ingest_request_duration_seconds{outcome}`: a histogram of the
  ingest endpoint's own time per request, `accepted` or `rejected`.
- `polundra_spill_sealed_segments`, `polundra_spill_bytes`,
  `polundra_spill_max_bytes`: the durable spill log's replay backlog, present
  only with `POLUNDRA_SPILL_ENABLED=true`. Ingest answers `429` once
  `polundra_spill_bytes` would pass the maximum.
- `polundra_notification_deliveries_total{outcome}`: deliveries that were
  `sent`, `retried`, `abandoned`, or `muted` by a mute rule and dropped unsent,
  and `polundra_notification_deliveries_pending`,
  the outbox size, read from the database on each scrape.
- `polundra_tracker_create_total{kind,outcome}`: tasks asked of issue trackers:
  `linked`, `failed`, or `conflict` when the issue already had one, and
  `polundra_tracker_create_duration_seconds{kind}`, a histogram of the time the
  tracker took.
- `polundra_db_pool_*`: the connection pool: connections in use, idle and in
  total against the limit, and how often and how long acquires waited.
- The standard `go_*` and `process_*` collectors.

A failed outbox query drops only `polundra_notification_deliveries_pending`
from that scrape and is logged; the rest is still served. If the metrics
address cannot be bound, the process stops instead of running without it.
