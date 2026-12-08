# Security policy

## Reporting a vulnerability

Please report security problems privately, through
[GitHub security advisories](https://github.com/ishuar/technitium_exporter/security/advisories/new).
Do not open a public issue for them.

Include the exporter version (`technitium_exporter --version`) and the steps
to reproduce the problem.

## Supported versions

Only the latest release receives security fixes.

## Operating the exporter safely

- Give the exporter an API token of a user that may only view the dashboard.
  The README describes how.
- Pass the token through `TECHNITIUM_API_TOKEN` or `--technitium.token-file`.
  The exporter has no flag for the token itself.
- The metrics endpoint has no authentication by default. Restrict who can
  reach it, or enable TLS and basic auth with `--web.config.file`.
- `--collector.clients` and `--collector.top-domains` export client IP
  addresses and queried domain names. Leave them off unless you need them.
- `/debug/pprof/` is enabled by default, as in other Prometheus exporters.
  Disable it with `--no-web.enable-pprof` if the endpoint is reachable by
  people you do not trust.
