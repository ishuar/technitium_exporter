# Changelog

All notable changes to this project are documented here.
[release-please](https://github.com/googleapis/release-please) writes the
entries from the commit messages, and the project uses
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.1.1](https://github.com/ishuar/technitium_exporter/compare/v0.1.0...v0.1.1) (2026-12-29)


### ✨ Features

* export the Technitium version and an optional update check ([#16](https://github.com/ishuar/technitium_exporter/issues/16)) ([@ishuar](https://github.com/ishuar)) ([3745a7c](https://github.com/ishuar/technitium_exporter/commit/3745a7c211b31205d463430ada307092c0d0b0a9))


### 🐞 Bug Fixes

* **deps:** update busybox docker tag to v1.38.0 ([#24](https://github.com/ishuar/technitium_exporter/issues/24)) ([@renovate](https://github.com/renovate)[bot]) ([26197de](https://github.com/ishuar/technitium_exporter/commit/26197de008f44c9b3d672fa3027ae2a2edd0ca64))
* **deps:** update go toolchain to v1.27.5 ([#20](https://github.com/ishuar/technitium_exporter/issues/20)) ([@renovate](https://github.com/renovate)[bot]) ([a69501e](https://github.com/ishuar/technitium_exporter/commit/a69501e3058af626181a010d945385ac0dc5adb9))
* **deps:** update module github.com/prometheus/common to v0.75.0 ([#25](https://github.com/ishuar/technitium_exporter/issues/25)) ([@renovate](https://github.com/renovate)[bot]) ([fc84233](https://github.com/ishuar/technitium_exporter/commit/fc8423364d402aae48a6c7c1c1b4822734c60c65))

## 0.1.0 (2026-12-08)


### ✨ Features

* API token from an environment variable or a file ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* cumulative technitium_queries_total, technitium_responses_total, technitium_query_resolutions_total, technitium_blocked_queries_total and technitium_dropped_queries_total from per-minute statistics ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* optional per-client counters (--collector.clients) and per-domain gauges (--collector.top-domains) ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* server gauges for zones, cache entries, allow and block lists, and distinct clients of the last hour ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* Technitium API client ([#1](https://github.com/ishuar/technitium_exporter/issues/1)) ([0a5e44b](https://github.com/ishuar/technitium_exporter/commit/0a5e44b752b514cf0aa9b87d7bab69a236ce78b3))
* technitium_last_counted_minute_timestamp_seconds and technitium_missed_seconds_total to show counter completeness ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
* TLS and basic auth for the metrics endpoint through the Prometheus exporter toolkit ([2d63bfa](https://github.com/ishuar/technitium_exporter/commit/2d63bfa9a335963055b96c4f69c6a925da967fbd))
