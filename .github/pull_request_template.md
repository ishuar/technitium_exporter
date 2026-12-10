## What and why

<!-- What changed and why? Link to issue if applicable. -->

Fixes #

## Notes for reviewers

<!-- Anything non-obvious: breaking changes, renamed or removed metrics, areas to focus review, manual testing done (say whether it ran against a live Technitium server). Leave empty if straightforward. -->

## Checks

<!-- Delete the lines that do not apply. -->

- [ ] `make check` exits 0
- [ ] Metric output changed: ran `make golden`, explained every changed line of `testdata/*.prom` above, updated the metric list in `README.md`, and the title is `feat`, `fix`, `perf` or `revert`
- [ ] Behavior changed: updated `README.md` and, for the counting logic, `docs/design.md`
