# Build and package MochiMux

## Go version

The `go` line in `go.mod` is major.minor only (`go 1.27`). Do not add a patch (`go 1.27.4`) and do not add a `toolchain` line. CI and packaging set `GOTOOLCHAIN=local` and `CGO_ENABLED=0`. Never bump the `go` line in this repository alone; every NuriNet module moves together.

## Binary

```bash
make build
./bin/mochimux -V
```

`make build` stamps `VERSION`, the git commit, and the UTC build date. A tagged release passes `VERSION` from the git tag with the leading `v` removed (`v0.2.0` stamps `0.2.0`). Untagged builds keep the `VERSION` file.

```text
-X github.com/IMetZach/mochimux/internal/version.stamped=$(VERSION)
-X github.com/IMetZach/mochimux/internal/version.commit=<git>
-X github.com/IMetZach/mochimux/internal/version.date=<YYYY-MM-DD>
```

A packaged binary in `/usr/bin` has no `VERSION` file beside it, so the stamp is required. An unstamped binary reads `VERSION` from the working directory, the executable directory, and their parents.

## Packages

| Target | Command | Architectures |
|--------|---------|---------------|
| Cross binaries | `make dist` | darwin `arm64`/`amd64`, linux `amd64`/`arm64`/`arm` (`GOARM=6`) |
| `.deb` | `make deb` | `amd64`, `arm64`, `armhf` |
| RPM | `make rpm` | `x86_64` (Fedora and openSUSE) |
| Homebrew | `make homebrew` | darwin `arm64`/`amd64` tarballs and `dist/mochimux.rb` |
| Verify | `make package-dry-run` | host `.deb`, RPM, Homebrew formula, stamped `-V`. Override with `VERSION=0.2.0` to match a tag. |

Packages install `/usr/bin/mochimux`, `LICENSE`, and `README.md`. License metadata is MIT. Distro source builds use `packaging/debian/` and `packaging/rpm/mochimux.spec` with `GOTOOLCHAIN=local` and `CGO_ENABLED=0`. `packaging/nfpm.yaml` records the same file list.

Pull request CI verifies those artifacts and does not publish a Release. The macOS Homebrew job taps `local/mochimux`, copies `packaging/homebrew/mochimux.rb` into that tap, and runs `brew install --build-from-source --HEAD`. A `v*` tag runs `.github/workflows/release.yml`, stamps the tag version into every package, and attaches the artifacts.

## Changelog

Every pull request adds a bullet under `## [Unreleased]` in `CHANGELOG.md`. A release moves those bullets under `## [X.Y.Z] - YYYY-MM-DD` for tag `vX.Y.Z` and updates the compare links. See [AGENTS.md](AGENTS.md).

The release workflow may copy that version's changelog section into the GitHub Release notes. It must never overwrite `CHANGELOG.md`. If the version section is missing, it falls back to GitHub generated notes.
