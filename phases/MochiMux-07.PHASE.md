# MochiMux Phase 07 — Pane environment, polish, docs, and verification

**Phase:** 07 of 07  
**Depends on:** Phases 01–06  
**Authoritative sources:** `MochiMux-Design-Brief.md`, `config.example.toml`, `README.md`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku)

This phase finishes v1: every pane sees the locked environment variables, remaining rough edges are closed, user documentation matches the product, and a verification pass proves the design brief.

---

## Goal

1. Inject the v1 environment block into every pane at spawn.
2. End-to-end polish: error messages, tty restore, first-run config, help text, version.
3. README and related docs describe install, CLI, config, keybindings, notifications, copy mode, and the notify socket.
4. A verification plan that re-checks every locked decision and every v1 non-goal.

---

## Prerequisites / Dependencies

- Phases 01–06 acceptance criteria pass on the integration branch.
- Notify socket from Phase 05 already exists; this phase guarantees the env var is set even if a pane was spawned through a less common path (`new-window`, `split-window`, `break-pane`, `default-command`).
- `config.example.toml` and the generated first-run config still list every command.

---

## Locked Decisions & Constraints

### Environment variables injected into panes (v1)

Every new pane process must see:

| Variable | Value |
| --- | --- |
| `MOCHIMUX` | `1` |
| `MOCHIMUX_SESSION` | Session name (for example `0`) |
| `MOCHIMUX_WINDOW` | Window index (for example `0`) |
| `MOCHIMUX_PANE` | Pane ID, tmux-style, for example `%3` |
| `MOCHIMUX_PANE_PID` | PID of the pane's child process (decimal) |
| `MOCHIMUX_NOTIFY_SOCKET` | Absolute path of the server notify Unix socket |

Rules:

- Set these **after** copying the server/client environment so they override any inherited `MOCHIMUX_*` from an outer multiplexer. Nested MochiMux is not a v1 feature, but a nested shell must not see stale outer IDs.
- `MOCHIMUX_PANE_PID` is the child that owns the pty slave (the shell or `default-command`), not the server pid.
- Values update for the **new** pane only. Existing panes keep the env they were born with. If a pane moves (`break-pane` / `join-pane`), document whether env is refreshed; the process cannot see a changed environ after start, so do not pretend otherwise. New spawns always get current IDs.
- Do not inject these into the client process as a substitute. Detection is for programs **inside** panes.

### Other locked decisions that polish must not regress

- Binary `mochimux`; primary attach `mochimux attach`.
- Single binary, client/server, Unix socket default, TCP groundwork only.
- Server owns sessions, ptys, layout, Daifuku planes; thin client.
- Pane IDs `%0`, `%1`, …; tmux-style command names; prefix `C-a`.
- Status bottom, right-aligned, time + notification count, format string.
- Borders on, single line.
- History 1000, vi copy mode, OSC 52 only.
- Notifications: auto/manual, 25/30/50% width, duration, server queue surviving detach, no pop-ups/modals, `MOCHIMUX_NOTIFY_SOCKET`.
- TOML sections `[global]`, `[session]`, `[window]`, `[pane]`, `[notifications]`, `[keybindings]`; generated config lists every command.

### v1 explicit non-goals (must still be absent)

- Session resurrection after server restart/crash
- TCP/remote attach (groundwork only)
- Plugin system
- Image / sixel / kitty graphics passthrough
- Built-in file browser or other embedded apps
- Full scripting language beyond config + basic hooks

### Project standards (re-check)

- `go.mod`: `go 1.27`, no `toolchain` line, no patch on the `go` line
- Offline build: `GOTOOLCHAIN=local`
- `CGO_ENABLED=0`
- Permissive dependency licenses only (MIT, BSD, Apache-2.0, ISC)
- All terminal rendering through Daifuku (`https://github.com/IMetZach/daifuku`)

---

## Detailed Scope & Architecture

### Spawn path audit

Find every call that starts a pane child:

- first pane of `new-session`
- `new-window`
- `split-window -h` / `-v`
- `break-pane` if it respawns (it should not; it moves a live pane)
- `default-command` / `default-shell`
- remain-on-exit respawn, if added

Each path calls one helper:

```go
func PaneEnviron(base []string, ids PaneIDs, notifySocket string) []string
```

Unit-test the helper: all six keys present, `MOCHIMUX=1`, pane id matches `%` + digits, notify path is absolute, inherited stale `MOCHIMUX_PANE=%99` is replaced.

Integration test: spawn a pane running `env`, capture output, assert the six variables.

### Polish checklist

Work through these; file fixes in this phase rather than leaving them as "later":

**CLI / process**

- `mochimux -h` lists `attach`, `new-session`, `ls`, `kill-server`, and `-S`.
- Errors name the socket path when connect fails.
- `kill-server` with no server is a clear error, not a panic.
- Stale socket recovery still works.
- Version string is non-empty.

**Client tty**

- Detach, last-pane exit, server kill, panic, SIGINT, SIGTERM all restore the outer terminal (cooked mode, cursor visible, leave alternate screen).
- No `os.Exit` while a Daifuku screen is open on the client (Daifuku `Close` must run).

**Config**

- First-run file is created only when missing.
- Generated file still matches the command inventory after Phases 05–06 added live behavior.
- `config.example.toml` at repo root stays the documented skeleton.

**UI**

- Status clock ticks while attached.
- Notification count matches the queue after play/clear.
- Borders remain single-line after zoom and resize.
- Copy mode indicator does not permanently clobber the status format.

**Multi-client**

- Two clients, split, detach one, reattach: layout and history intact.
- Notify while all clients are detached: count is correct on reattach.

**Security / hygiene**

- Socket dir `0700`, sockets `0600`.
- Notify parser does not execute payloads.
- TCP still disabled.
- No secrets logged.

### Documentation

Update `README.md` (the repo currently has a short stub; replace or expand it) so a new user can:

- Build: `GOTOOLCHAIN=local CGO_ENABLED=0 go build -o mochimux ./cmd/mochimux`
- Start / attach / detach / kill-server
- Find the config path and that first run generates a full command list
- See default prefix `C-a` and the default binding table
- Point programs at `$MOCHIMUX_NOTIFY_SOCKET` with the wire format from Phase 05
- Read the six pane environment variables
- See v1 non-goals (no TCP attach, no resurrection, no plugins, no graphics passthrough)

Link Daifuku as `https://github.com/IMetZach/daifuku`.

Optional short docs:

- `docs/notify.md` — socket protocol
- `docs/config.md` — section reference

Keep docs accurate; do not document unimplemented TCP attach as available.

### Verification plan (full v1)

Run on Linux at minimum. Skip pty tests if `/dev/ptmx` is missing.

**Automated**

```bash
gofmt -l .
GOTOOLCHAIN=local CGO_ENABLED=0 go test ./...
GOTOOLCHAIN=local CGO_ENABLED=0 go vet ./...
GOTOOLCHAIN=local CGO_ENABLED=0 go build -o mochimux ./cmd/mochimux
test -z "$(go list -f '{{join .CgoFiles ","}}' ./...)"
# go.mod: go 1.27, no toolchain line
```

License check (same spirit as Daifuku CI):

```bash
go install github.com/google/go-licenses@v1.6.0
go-licenses check ./... --allowed_licenses=MIT,BSD-2-Clause,BSD-3-Clause,Apache-2.0,ISC,MIT-0,0BSD,Unlicense,Zlib
```

**Manual / scripted session**

1. Fresh config dir → start `mochimux` → default config appears and lists unbound commands.
2. `C-a %`, `C-a "`, `C-a` arrows, `C-a z`, `C-a c`, `C-a n`, `C-a d`.
3. `mochimux attach` → same panes, same history.
4. Second terminal, `mochimux attach` → shared view; resize one client → session follows the smaller size.
5. In a pane: `echo $MOCHIMUX $MOCHIMUX_PANE $MOCHIMUX_NOTIFY_SOCKET`.
6. Write a notification to that socket → count increments; `manual` mode waits for `play-notifications`; region width matches `medium`.
7. `C-a [` , scroll with `k`, yank, `C-a ]`, confirm OSC 52 on a terminal that supports it.
8. `mochimux kill-server` → processes gone, socket gone. Restart does **not** restore the session.

**Non-goal audit**

- `ss`/`lsof`: no TCP listen.
- No plugin load path, no image protocol forwarded to the outer tty.
- No session file that would resurrect panes after `kill-server`.

### Coverage matrix (brief → phase)

| Locked item | Phase |
| --- | --- |
| Single binary, `mochimux` / `mochimux attach` | 01 |
| Unix socket default, Transport interface, TCP opt-in + auth groundwork | 01 |
| Pty per pane | 01–02 |
| Session / window / nested splits | 02 |
| Pane IDs `%0`, `%1`, … | 02 |
| Multi-client shared view and sizing | 02–03 |
| Daifuku rendering; server owns planes | 03 |
| Borders on, single line | 03 |
| Status bottom, right, time + count, format string | 03 |
| TOML sections, first-run full command list | 04 |
| Prefix `C-a`, tmux-style names, example bindings | 04 |
| Notifications queue, modes, sizes, duration, commands, no modals | 05 |
| `MOCHIMUX_NOTIFY_SOCKET` | 05, confirmed 07 |
| Scrollback 1000, vi copy mode, OSC 52 | 06 |
| Full `MOCHIMUX_*` env block | 07 |
| v1 non-goals | all phases; audited 07 |

---

## Explicit Non-Goals

This phase does not add:

- TCP attach, authentication UX, or remote sessions
- Session resurrection
- Plugins, scripting, hooks beyond `source-file`
- Graphics passthrough
- File browser or embedded apps
- New commands that are not already in `config.example.toml`
- Changing locked defaults (prefix, history, border style, OSC 52, notification sizes)

---

## Acceptance Criteria / Verification Plan

- [ ] Every pane spawn path injects all six variables with correct values. `MOCHIMUX_PANE` looks like `%0`, `%1`, …
- [ ] `MOCHIMUX_NOTIFY_SOCKET` is the same path the notify listener uses; a write from inside a pane increments the queue.
- [ ] README documents build, CLI, config, keys, notify socket, env vars, and v1 non-goals, and links `https://github.com/IMetZach/daifuku`.
- [ ] Full automated suite passes with `GOTOOLCHAIN=local` and `CGO_ENABLED=0`.
- [ ] `go.mod` is `go 1.27` with no `toolchain` line.
- [ ] Dependency licenses are permissive only.
- [ ] Manual session script above succeeds.
- [ ] Non-goal audit finds no TCP listener, no resurrection, no graphics passthrough, no plugin system.
- [ ] Phases 01–06 acceptance criteria still pass (no regressions).
- [ ] v1 is feature-complete against `MochiMux-Design-Brief.md` and `config.example.toml`.
