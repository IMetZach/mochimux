# Agent notes for MochiMux

## Changelog

`CHANGELOG.md` is the running log of notable changes. It follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/). Versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Newest entries come first. Dates are ISO 8601 (`YYYY-MM-DD`).

Every pull request adds an entry under `## [Unreleased]`. Put each bullet in `Added`, `Changed`, `Deprecated`, `Removed`, `Fixed`, or `Security`. Describe the user-visible or operator-visible change. Do not paste a commit list.

At release time, move the Unreleased bullets under a new `## [X.Y.Z] - YYYY-MM-DD` heading that matches the git tag `vX.Y.Z` without the leading `v`. Leave `## [Unreleased]` in place, empty of bullets, for the next cycle. Update the compare links at the bottom:

```text
[Unreleased]: https://github.com/IMetZach/mochimux/compare/vX.Y.Z...HEAD
[X.Y.Z]: https://github.com/IMetZach/mochimux/compare/vPREV...vX.Y.Z
```

The first release keeps a tag link instead of a compare link.

The tag-triggered release workflow may copy that version's `CHANGELOG.md` section into the GitHub Release notes. It must never overwrite, rewrite, or commit `CHANGELOG.md`. If the version section is missing, the workflow falls back to GitHub generated notes.

## Build constraints

Keep the MIT license. Keep `go.mod` on `go 1.27` with no patch version and no `toolchain` line. Builds and tests must pass offline with `GOTOOLCHAIN=local` and `CGO_ENABLED=0`. See [BUILD.md](BUILD.md).
