# Changelog

## 0.1.0 (2026-12-08)


### ✨ Features

* API token from an environment variable or a file ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* cumulative technitium_queries_total, technitium_responses_total, technitium_query_resolutions_total, technitium_blocked_queries_total and technitium_dropped_queries_total from per-minute statistics ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* optional per-client counters (--collector.clients) and per-domain gauges (--collector.top-domains) ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* server gauges for zones, cache entries, allow and block lists, and distinct clients of the last hour ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* Technitium API client ([#1](https://github.com/ishuar/technitium_exporter/issues/1)) ([0a5e44b](https://github.com/ishuar/technitium_exporter/commit/0a5e44b752b514cf0aa9b87d7bab69a236ce78b3))
* technitium_last_counted_minute_timestamp_seconds and technitium_missed_seconds_total to show counter completeness ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* TLS and basic auth for the metrics endpoint through the Prometheus exporter toolkit ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))

## Changelog

All notable changes to this project are documented here.
[release-please](https://github.com/googleapis/release-please) writes the
entries from the commit messages, and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).
