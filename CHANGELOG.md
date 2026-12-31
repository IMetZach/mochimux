# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `CHANGELOG.md` in Keep a Changelog format, with a convention that every pull request updates Unreleased.

### Changed

- Depend on Daifuku v0.8.0 (#22). The bump is additive; MochiMux still rebuilds `ui.Bar` on every paint.

## [0.2.0] - 2026-12-30

### Added

- GitHub Actions CI for tests, cross-builds, and package verification (#13).
- Homebrew, `.deb` (`amd64` / `arm64` / `armhf`), and `x86_64` RPM packaging (#13).
- Tag-triggered release workflow that stamps the tag version and attaches packages (#13).
- `VERSION` file and `-ldflags` stamps for version, commit, and build date (#13).
- tmux-style window list on the status row (`index:name`, `*` current, `-` last), with `status_windows`, `status_window_format`, and `status_window_current_format` (#11).
- Tokyo Night themes: `tokyo-night` (default), `tokyo-night-storm`, and `tokyo-night-light` (#15).
- `status_position` `bottom` or `top` (#15).
- `pane_border` and `pane_border_style` (`single` or `none`) (#15).
- Window-list docking on any edge via `status_windows_position` and `status_windows_max_width` (#16).

### Changed

- Unified status bar on Daifuku `ui.Bar`: session ID, window list, date/time, hostname, and notification panel in one bar (#19).
- `notifications.size` caps the notification panel inside that bar (#19).
- Legacy `status_align` and `status_format` still load (#19).
- Pane borders stay single-line by default. `pane_border = false` or `pane_border_style = "none"` removes dividers and gives those cells to pane content (#15).
- Depend on Daifuku v0.3.0 (#12), then v0.5.0 (#18), then v0.6.0 (#21).
- README rewritten as a developer-facing reference (#12).

### Fixed

- Window list stays visible beside long hostnames (#20).
- Terminal restore tests read Darwin termios with `TIOCGETA` (#14).
- Unix test sockets stay under Darwin's `sun_path` limit (#17).

### Removed

- Separate notification region on the status row; played notifications sit in the unified bar's status section (#19).

## [0.1.0] - 2026-12-21

Initial MochiMux release. GitHub has tag `v0.1.0` (`v0.1.0: initial MochiMux release`) and no GitHub Release object.

### Added

- Client/server terminal multiplexer: one `mochimux` binary owns sessions, windows, panes, and ptys. Clients attach, detach, and share the same view (#2, #4).
- Unix-socket transport. `--tcp` and `-H` are parsed and refused (#2).
- Named sessions, stable window indices, split panes, and tmux-style targets (#4).
- Daifuku rendering, single-line pane borders, and a bottom status line (#5).
- TOML configuration, first-run config file, prefix-key table, and status-line command prompt (#6).
- Notification queue, Unix notify socket, `MOCHIMUX_NOTIFY_SOCKET`, and `mochimux notify` (#7).
- Server-side scrollback, vi copy mode, paste-buffer stack, and OSC 52 clipboard writes (#8).
- Pane environment: `MOCHIMUX`, `MOCHIMUX_SESSION`, `MOCHIMUX_WINDOW`, `MOCHIMUX_PANE`, `MOCHIMUX_PANE_PID`, and `MOCHIMUX_NOTIFY_SOCKET` (#9).
- README, `docs/config.md`, and `docs/notify.md` (#9).
- Depend on Daifuku v0.2.1, including the signal-restore race fix (#10).

### Fixed

- `SIGINT` / `SIGTERM` terminal restore runs under the race detector after the Daifuku v0.2.1 bump (#10).

[Unreleased]: https://github.com/IMetZach/mochimux/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/IMetZach/mochimux/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/IMetZach/mochimux/releases/tag/v0.1.0
