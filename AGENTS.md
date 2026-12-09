# Rules for agents and contributors

These rules bind every coding agent and every human who changes this
repository. `CLAUDE.md` imports this file.

The project is a Prometheus exporter for Technitium DNS Server: one binary,
two packages. `internal/technitium` talks to the API, and `internal/collector`
turns the answers into metrics. The design decisions, and the facts they rest
on, are in [docs/design.md](docs/design.md).

## Commands

| Command | Use |
|---|---|
| `make check` | The gate. A change is done when this exits 0 |
| `make test` | Tests with the race detector |
| `make fmt` | Format the code |
| `make golden` | Rewrite the expected metric output after an intended change |
| `lefthook install` | Once per clone: runs `make check` before every commit |

Before you say that a change is done, run `make check` and quote its last
line. If it fails, say so and show the failing output.

## Hard rules

Each rule has a check that fails when the rule is broken. Fix the code, never
the check.

| Rule | Check |
|---|---|
| Every finalised minute is counted exactly once. The newest chart entry is never counted | Guard tests "Exactly-once counting" |
| The API token never appears in a URL, an error or a log. Redirects are not followed | Guard tests "Token secrecy" |
| Technitium is queried only during a scrape: no `time.NewTicker`, `time.Tick` or `time.AfterFunc` outside tests | `forbidigo` in `.golangci.yml` |
| `README.md` lists every exported metric. The dashboard and the alert rules name only metrics that exist | `TestDocumentedMetricsMatchTheGoldenOutput` |
| A pull request that changes `testdata/*.prom` has a `feat`, `fix`, `perf` or `revert` title, so that the change reaches `CHANGELOG.md` | Workflow `Metric changes` |
| No guard test is deleted, renamed or skipped | `make guards`, from `scripts/guard-tests.txt` |
| No new Go dependency | `depguard` allow-list in `.golangci.yml` |
| Code style is what the linter accepts. A `//nolint` names its linter and gives the reason | `make lint` |
| The coverage of each package stays above its floor | `make cover-check` |
| This file has at most 100 lines | `make agents-check` |

## Gate files

These files hold the checks. Change one only when the maintainer asked for
that change in the current task; never change one to make a check pass.

`Makefile`, `.golangci.yml`, `lefthook.yml`, `codecov.yml`, `scripts/`,
`.github/`, `.claude/`, `AGENTS.md`, `CLAUDE.md`, `.goreleaser.yaml`,
`release-please-config.json`, `.release-please-manifest.json`.

Claude Code asks the maintainer before it edits them
(`.claude/settings.json`), and `.github/CODEOWNERS` lists them.

## Git

- Commit only when the maintainer asks. Work on a branch, never on `main`.
- Push only when the maintainer asks.
- Never use `--no-verify`, never force-push, never create a tag or a release.
  release-please creates the tags and the releases.
- Commit messages and pull request titles follow
  [Conventional Commits](https://www.conventionalcommits.org/). release-please
  writes `CHANGELOG.md` from them; do not edit that file by hand.

## Judgment

No machine checks these five. They matter as much as the hard rules.

1. **Personal data.** A new metric that carries a client IP address, a host
   name or a domain name goes behind an opt-in `--collector.*` flag. Ask
   before you change a default.
2. **Cite Technitium's source.** Read [docs/design.md](docs/design.md) before
   you change the counting logic. A claim about how Technitium behaves cites
   its source file or a recorded response, never memory.
3. **Honest verification.** Say "verified" only with the command and its
   output. Mark everything else as unverified. Never claim a check against a
   live Technitium server that you did not run.
4. **Scope.** Do what was asked. Add no flag, environment variable, metric or
   feature that nobody asked for. One exporter monitors one server.
5. **Golden files.** After `make golden`, read the diff and explain every
   changed line in your final message.
