# Design

Why the exporter is built the way it is. Read this before you change how
minutes are counted.

## Decisions

| Topic | Decision | Reason |
|---|---|---|
| Language | Go | The standard for exporters; one static binary |
| Name | `technitium_exporter`, metric prefix `technitium_` | Prometheus naming practice |
| Licence | Apache-2.0 | The same as Prometheus and its client library |
| Layout | `main.go` in the root, code in `internal/` | [Go module layout](https://go.dev/doc/modules/layout): one command with supporting packages |
| Scope | One exporter monitors one Technitium server | [Prometheus guide for writing exporters](https://prometheus.io/docs/instrumenting/writing_exporters/) |
| Collection | On scrape, with a custom collector; no timer | Prometheus guide |
| Authentication | API token only, from `TECHNITIUM_API_TOKEN` or a token file | No admin password is needed. There is no flag for the token, because command-line arguments are visible to other users of the machine |
| Token transport | `Authorization: Bearer` header and POST form field, never the URL | The header is required from Technitium 15; the form field keeps older versions working |
| Personal data | Per-client and per-domain metrics are off by default | Client IP addresses and domain names are personal data, and they cost series |
| Last-hour query gauges | Not exported | They follow from the counters: `increase(...[1h])` |
| Update check | Off by default. A result is kept for an interval, and a scrape renews it | A check makes Technitium call the internet, so it is opt-in and not made on every scrape. A scrape renews it because there is no timer |
| Default port | `10064` | The first unallocated port in the [Prometheus port list](https://github.com/prometheus/prometheus/wiki/Default-port-allocations) on 2026-12-07 |
| Server setup | `exporter-toolkit/bootstrap` | Gives flags, logging, the landing page, `/-/healthy`, TLS and basic auth |
| Build and release | Plain `Makefile`, GoReleaser for the binaries, Docker Buildx for the image, release-please for versions and the changelog | `promu` and `Makefile.common` are tooling of the Prometheus organisation |

## Facts from Technitium's source

These were read in `StatsManager.cs` and `WebServiceDashboardApi.cs` of
[TechnitiumSoftware/DnsServer](https://github.com/TechnitiumSoftware/DnsServer)
on 2026-12-07. The counting logic rests on them. If Technitium changes one of
them, the exporter must follow.

- **A chart label is the end of its minute.** The value at label `10:38`
  covers `10:37:00` to `10:38:00`. A `Custom` request with
  `start = end = label` returns that same minute.
- **A minute is finalised late.** A maintenance task that runs every 10
  seconds finalises ("locks") a minute. Until then the chart shows 0 for it.
  The exporter therefore never counts the newest chart entry; it counts it on
  the next scrape.
- **The total is not the sum of the response codes.** `Total` includes dropped
  queries. A dropped query has no response code, and only four response codes
  are tracked. This is why `technitium_queries_total` is exported.
- **Blocked overlaps with the resolutions.** A query blocked by the upstream
  server is counted as blocked and also as recursive or cached. This is why
  blocked is a metric of its own and not a value of the `resolution` label.
- **Per-client statistics leave out most dropped queries.** They count
  answered queries and rate-limited dropped queries. A minute with only other
  dropped queries has a total above 0 and no clients.
- **Per-minute requests need statistics on disk.** `Custom` per-minute
  requests read the hourly statistics files. They return nothing when
  Technitium keeps its statistics in memory only.

These were read in `WebServiceAuthApi.cs`, `WebServiceApi.cs` and
`DnsWebService.cs` on 2026-12-10, and checked against Technitium 15.6.2. The
recorded responses are in `internal/technitium/testdata`.

- **The statistics do not hold the server version.** The session details
  (`/api/user/session/get`) do, as `info.version`. They need a valid token and
  no permission. Their fields are beside the `response` object, not inside it,
  and they repeat the API token.
- **The session details hold the start time.** `info.uptimestamp` is the UTC
  time at which Technitium's web service was created (`_uptimestamp` in
  `DnsWebService.cs`), for example `2026-12-10T01:11:37.5042141Z`. It does
  not change until Technitium restarts. Read on 2026-12-29. The response
  recorded from Technitium 15.6.2 holds it (`session_get.json`). Technitium
  14.3.0, 13.6.0 and 11.5.3 were checked by hand in throwaway containers;
  no response of theirs is recorded.
- **An update check that was not made still answers `ok`.** When update checks
  are turned off, or when Technitium cannot reach its update server,
  `/api/user/checkForUpdate` answers `ok` with `updateAvailable: false` and
  without the versions. The exporter reads an answer without versions as a
  failed check, not as "no update".
- **The update check needs no permission**, only a valid token.
