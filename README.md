<div align="center">

# technitium_exporter

**Prometheus counters for [Technitium DNS Server](https://technitium.com/dns/) that `rate()` and `increase()` can use.**

[![CI][ci-img]][ci]
[![GitHub Release][release-img]][release]
[![codecov][codecov-img]][codecov]
[![Go Version][go-version-img]][go-version]
[![License: Apache 2.0][license-img]][license]
[![Stargazers][stars-shield]][stars-url]

[Quick start](#quick-start) ·
[Configuration](#configuration) ·
[Metrics](#metrics) ·
[How counting works](#how-counting-works) ·
[Example queries](#example-queries) ·
[Development](#development)

</div>

## Why

Technitium reports query statistics per time window: "1,500 queries in the last
hour". A window count rises and falls, so `rate()` and `increase()` do not work
on it.

This exporter adds every finalised minute of Technitium's statistics to a
cumulative counter exactly once. Prometheus gets the counters it expects.

## Quick start

About 5 minutes.

1. **Create an API token** in Technitium. Steps: [API token](#api-token).
2. **Start the exporter** next to the Technitium server.

   With Docker:

   ```bash
   docker run -d --name technitium_exporter \
     -p 10064:10064 \
     -e TECHNITIUM_URL=http://technitium:5380 \
     -e TECHNITIUM_API_TOKEN=your-token \
     ghcr.io/ishuar/technitium_exporter:latest
   ```

   Or with a binary from the [releases page][release]:

   ```bash
   export TECHNITIUM_API_TOKEN=your-token
   ./technitium_exporter --technitium.url=http://localhost:5380
   ```

3. **Check it.** Open `http://localhost:10064/metrics` and look for
   `technitium_up 1`. A `0` means the exporter cannot reach Technitium or the
   token is wrong.
4. **Add it to Prometheus.** Replace `exporter-host` with the address at
   which Prometheus reaches the exporter: its host name or IP, or its
   container name when both run in the same Docker network. Use `localhost`
   only when Prometheus runs on the same host, outside a container.

   ```yaml
   scrape_configs:
     - job_name: technitium
       static_configs:
         - targets: ["exporter-host:10064"]
   ```

## API token

The exporter reads the dashboard statistics and the server version. Give it a
token that can do nothing else:

1. In the Technitium web console, open **Administration → Groups** and add a
   group, for example `monitoring`.
2. Open **Administration → Permissions**, edit **Dashboard**, and give the
   group **View** permission. Give it no other permission.
3. Open **Administration → Users**, add a user, for example `exporter`, and
   make it a member of that group only.
4. Open **Administration → Sessions**, choose **Create Token**, and select
   that user.
5. Open **Administration → Permissions** again and remove the `Everyone` group
   from every section except **Dashboard**. Read the note below first.

> [!IMPORTANT]
> Step 5 is what limits the token. Every Technitium user also belongs to the
> built-in `Everyone` group, whatever groups you select in step 3. On a default
> installation that group has **View** permission on `Zones`, `Cache`,
> `Allowed`, `Blocked`, `Apps`, `DnsClient`, `DhcpServer` and `Logs`. Without
> step 5 the token can read all of them.
>
> Step 5 changes the server for all users: every other user loses **View** on
> those sections too, unless another group of that user grants it. The
> exporter works with or without step 5.

> [!NOTE]
> The token is sent in the `Authorization` header and as a form field, never in
> a URL. There is no command-line flag for the token, because command-line
> arguments are visible to other users of the machine.

## Configuration

Every flag in this table can also be set with the environment variable shown.

| Flag | Environment variable | Default | Meaning |
|---|---|---|---|
| `--technitium.url` | `TECHNITIUM_URL` | `http://localhost:5380` | Base URL of the Technitium web service |
| (none) | `TECHNITIUM_API_TOKEN` | | The API token |
| `--technitium.token-file` | `TECHNITIUM_API_TOKEN_FILE` | | File containing the token; use this or the variable above, not both |
| `--technitium.timeout` | `TECHNITIUM_TIMEOUT` | `8s` | Longest time all Technitium requests of one scrape may take |
| `--collector.clients` | `TECHNITIUM_COLLECTOR_CLIENTS` | off | Export per-client metrics |
| `--collector.clients.limit` | `TECHNITIUM_COLLECTOR_CLIENTS_LIMIT` | `100` | Top clients counted per minute |
| `--collector.top-domains` | `TECHNITIUM_COLLECTOR_TOP_DOMAINS` | off | Export per-domain metrics |
| `--collector.top-domains.limit` | `TECHNITIUM_COLLECTOR_TOP_DOMAINS_LIMIT` | `20` | Domains exported per list |
| `--collector.update-check` | `TECHNITIUM_COLLECTOR_UPDATE_CHECK` | off | Export whether a newer Technitium version exists |
| `--collector.update-check.interval` | `TECHNITIUM_COLLECTOR_UPDATE_CHECK_INTERVAL` | `1h` | Time an update check result is kept |
| `--web.listen-address` | | `:10064` | Address to listen on |
| `--web.config.file` | | | TLS and basic-auth configuration, see the [exporter toolkit](https://github.com/prometheus/exporter-toolkit/blob/master/docs/web-configuration.md) |

Run `technitium_exporter --help` for the full list, including logging flags.

> [!IMPORTANT]
> Keep `--technitium.timeout` below the scrape timeout of Prometheus, which is
> 10 seconds by default.

One exporter monitors one Technitium server. For several servers, run one
exporter beside each.

## Metrics

### Always exported

| Metric | Type | Meaning |
|---|---|---|
| `technitium_up` | gauge | 1 if the statistics request to Technitium succeeded |
| `technitium_scrape_duration_seconds` | gauge | Time spent querying Technitium for this scrape |
| `technitium_scrape_collector_success{collector}` | gauge | 1 if that part of the scrape succeeded: `queries`, `clients`, `top_domains` |
| `technitium_queries_total` | counter | Queries received, including dropped ones |
| `technitium_responses_total{rcode}` | counter | Responses by code: `NOERROR`, `SERVFAIL`, `NXDOMAIN`, `REFUSED` |
| `technitium_query_resolutions_total{resolution}` | counter | Queries by how they were answered: `authoritative`, `recursive`, `cached` |
| `technitium_blocked_queries_total` | counter | Blocked queries |
| `technitium_dropped_queries_total` | counter | Queries dropped without a response |
| `technitium_last_counted_minute_timestamp_seconds{scope}` | gauge | End of the last minute added to the counters |
| `technitium_missed_seconds_total{scope}` | counter | Time whose statistics could no longer be counted |
| `technitium_zones` | gauge | Hosted zones |
| `technitium_cache_entries` | gauge | Entries in the DNS cache |
| `technitium_allowed_zones`, `technitium_blocked_zones` | gauge | Manually allowed and blocked zones |
| `technitium_allow_list_zones`, `technitium_block_list_zones` | gauge | Zones loaded from allow lists and block lists |
| `technitium_clients_last_hour` | gauge | Distinct clients in the last hour |
| `technitium_dns_server_info{version}` | gauge | Always 1; carries the version of Technitium. Left out if Technitium does not report it |
| `technitium_dns_server_start_time_seconds` | gauge | When Technitium started. It changes when Technitium restarts. Left out if Technitium does not report it |
| `technitium_exporter_build_info{version,revision,branch,goversion,...}` | gauge | Always 1; carries the version of the exporter |

> [!IMPORTANT]
> Three things follow from how Technitium counts, and are easy to get wrong:
>
> - **The response codes do not add up to the total.** Technitium tracks only
>   four response codes, and a dropped query has none. Use
>   `technitium_queries_total` for the total.
> - **Blocked overlaps with the resolutions.** A query blocked by the upstream
>   server is counted as blocked and also as recursive or cached.
> - **The counters start at 0 when the exporter starts.** Queries from before
>   that are not counted. See [Restarts and upgrades](#restarts-and-upgrades).

### Optional: per client (`--collector.clients`)

| Metric | Type | Meaning |
|---|---|---|
| `technitium_client_queries_total{client_ip}` | counter | Queries per client. A new client is first sent at 0 |
| `technitium_client_info{client_ip,client_name}` | gauge | Always 1; carries the client's reverse-lookup host name |
| `technitium_client_rate_limited{client_ip,client_name}` | gauge | 1 if a top client of the last hour is being rate limited |

> [!WARNING]
> These metrics contain client IP addresses and host names, which are personal
> data in many settings.

They also have limits:

- Only the top clients of each minute are counted
  (`--collector.clients.limit`). On a network with more active clients than
  that in one minute, the rest are not counted for that minute.
- Each pending minute needs one extra request. A scrape makes at most 10 of
  them; after an outage the exporter catches up over the following scrapes.
- A client that is idle for 24 hours is removed, and at most 500 clients are
  kept (or the limit, if that is higher).
- Technitium must store its statistics on disk, which is its default. With
  in-memory statistics it cannot answer per-minute requests: every minute is
  then added to `technitium_missed_seconds_total{scope="clients"}` and the
  per-client counters stay at 0.

Technitium decides whether a client is rate limited, from its own
queries-per-minute limits. The exporter only passes that on.

### Optional: per domain (`--collector.top-domains`)

| Metric | Type | Meaning |
|---|---|---|
| `technitium_domain_queries_last_hour{domain}` | gauge | Answered queries for the most queried domains |
| `technitium_domain_blocked_queries_last_hour{domain}` | gauge | Blocked queries for the most blocked domains |

> [!WARNING]
> These metrics contain the names your clients look up.

They are rolling one-hour counts, so they are gauges: do not use `rate()` on
them.

### Optional: update check (`--collector.update-check`)

| Metric | Type | Meaning |
|---|---|---|
| `technitium_dns_server_update_available{current_version,latest_version}` | gauge | 1 if the last successful check found a newer version. Without one, `latest_version` equals `current_version` |
| `technitium_dns_server_update_check_success` | gauge | 1 if the last check succeeded. 0 until the first check |
| `technitium_dns_server_update_check_last_timestamp_seconds` | gauge | Time of the last successful check |

> [!NOTE]
> For every check, Technitium requests its update server on the internet.
> This is why the collector is off by default.

- **A check runs during a scrape, not on a timer.** The result is kept for
  `--collector.update-check.interval`. The first scrape after that asks
  Technitium again, and waits at most 5 seconds for the answer.
- **A failed check keeps the last result.**
  `technitium_dns_server_update_check_success` becomes 0, and the next check
  follows after the interval. The check also fails when update checks are
  turned off in Technitium's settings.
- **The versions are as old as the last check.** After an upgrade of
  Technitium, the metric shows the old `current_version` until the next check.

## How counting works

Technitium's last-hour chart has one entry per minute. On every scrape the
exporter reads the chart and adds each minute it has not counted yet.

- **One minute behind.** Technitium finalises a minute up to 10 seconds after
  it ends, and reports 0 for it until then. The exporter never counts the
  newest entry; it counts it on the next scrape. The counters are therefore
  one to two minutes behind real time.
  `time() - technitium_last_counted_minute_timestamp_seconds` shows the lag.
- **Technitium's clock is used**, not the exporter's, to tell minutes apart.
- **Two Prometheus servers may scrape the same exporter.** A minute is still
  counted once.

> [!IMPORTANT]
> **Scrape at least once an hour.** The chart holds 60 minutes. Minutes that
> leave it before a scrape are lost, and `technitium_missed_seconds_total`
> counts them.

### Restarts and upgrades

The exporter keeps its counters in memory and writes nothing to disk. After a
restart:

- **The counters start again at 0.** `rate()` and `increase()` handle this
  reset.
- **Up to about a minute of queries is lost.** The minutes that end between
  the last scrape before the restart and the first scrape after it are not
  counted. With a 30-second scrape interval and a quick restart, that is 0 or
  1 minute. A longer downtime loses more.
- **The loss is not reported.** `technitium_missed_seconds_total` also starts
  again at 0 and does not include it.

> [!CAUTION]
> Run one exporter per Technitium server, and replace it on an upgrade: stop
> the old one, then start the new one. Two exporters behind one scrape address
> have separate counters. Prometheus reads the difference between them as
> counter resets, and `increase()` becomes too high.

## Example queries

```promql
# Queries per second
rate(technitium_queries_total[5m])

# Share of blocked queries
rate(technitium_blocked_queries_total[5m]) / rate(technitium_queries_total[5m])

# Share of queries answered from the cache
rate(technitium_query_resolutions_total{resolution="cached"}[5m])
  / rate(technitium_queries_total[5m])

# Queries in the last hour, as the Technitium dashboard shows them
increase(technitium_queries_total[1h])

# Ten busiest clients of the last hour (needs --collector.clients)
topk(10, increase(technitium_client_queries_total[1h]))
  * on(client_ip) group_left(client_name) technitium_client_info

# Version of the exporter, in the label "version"
technitium_exporter_build_info

# Version of Technitium, in the label "version"
technitium_dns_server_info

# Seconds since Technitium started
time() - technitium_dns_server_start_time_seconds

# Technitium restarted in the last hour
changes(technitium_dns_server_start_time_seconds[1h]) > 0

# Servers with a newer version available (needs --collector.update-check)
technitium_dns_server_update_available == 1
```

> [!NOTE]
> `increase(...[1h])` can differ slightly from the number in the Technitium
> console: Prometheus estimates the edges of the window, and the counters are a
> minute or two behind.

## Development

```bash
make check        # the gate: format, lint, tests, coverage floors, guard tests, build
make test         # tests with the race detector
make golden       # rewrite the expected metric output after an intended change
make help         # all targets
lefthook install  # once per clone: run the gate before a commit that changes Go code
```

The code is two packages: `internal/technitium` talks to the API, and
`internal/collector` turns the answers into metrics.

[AGENTS.md](AGENTS.md) holds the rules for every change, for coding agents and
for people, and names the check behind each rule.
[docs/design.md](docs/design.md) explains the design decisions.

<details>
<summary><b>Releases and verifying downloads</b></summary>

Commit messages follow [Conventional Commits](https://www.conventionalcommits.org/).
[release-please](https://github.com/googleapis/release-please) reads them and
keeps a release pull request open, which raises the version and writes
`CHANGELOG.md`. Merging that pull request creates the tag and the GitHub
release, and publishes the binaries and the container image.

| Commit type | Version change before 1.0 |
|---|---|
| `fix:`, `feat:` | patch, for example 0.1.0 to 0.1.1 |
| `feat!:`, `fix!:` (breaking change) | minor, for example 0.1.1 to 0.2.0 |
| `docs:`, `chore:`, `ci:`, `test:` and others | no release |

Every archive and image has a signed build provenance. Check it with the
[GitHub CLI](https://cli.github.com/):

```bash
gh attestation verify technitium_exporter_<version>_linux_amd64.tar.gz --repo ishuar/technitium_exporter
gh attestation verify oci://ghcr.io/ishuar/technitium_exporter:v<version> --owner ishuar
```

</details>

## AI assistance

> [!NOTE]
> Most of the code, tests and documentation in this repository were written
> with [Claude Code](https://claude.com/claude-code), an AI coding assistant
> from Anthropic, under the direction of the maintainer.

- **How it is checked.** Every change must pass CI: the format check, the
  linter, the tests with the race detector, and a vulnerability scan. `make`
  runs the format check, the linter and the tests locally before a push. The
  counters have also been compared with the statistics of a real Technitium
  DNS Server.
- **Who is responsible.** The maintainer decides what is merged and is
  responsible for it, however it was written.
- **If something is wrong.** Open an issue. For a security problem, follow
  [SECURITY.md](SECURITY.md).

## Licence

[Apache License 2.0](LICENSE).

<p align="right"><a href="#top">Back To Top ⬆️</a></p>

<!-- MARKDOWN LINKS & IMAGES -->
<!-- https://www.markdownguide.org/basic-syntax/#reference-style-links -->

[ci]: https://github.com/ishuar/technitium_exporter/actions/workflows/ci.yml
[ci-img]: https://github.com/ishuar/technitium_exporter/actions/workflows/ci.yml/badge.svg?branch=main
[release]: https://github.com/ishuar/technitium_exporter/releases
[release-img]: https://img.shields.io/github/release/ishuar/technitium_exporter.svg?logo=github
[codecov]: https://codecov.io/gh/ishuar/technitium_exporter
[codecov-img]: https://codecov.io/gh/ishuar/technitium_exporter/graph/badge.svg
[go-version]: https://go.dev/dl/
[go-version-img]: https://img.shields.io/github/go-mod/go-version/ishuar/technitium_exporter?logo=go
[license]: https://github.com/ishuar/technitium_exporter/blob/main/LICENSE
[license-img]: https://img.shields.io/github/license/ishuar/technitium_exporter?color=blue
[stars-url]: https://github.com/ishuar/technitium_exporter/stargazers
[stars-shield]: https://img.shields.io/github/stars/ishuar/technitium_exporter?style=flat&logo=github
