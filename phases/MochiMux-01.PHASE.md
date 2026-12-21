# MochiMux Phase 01 — Project skeleton, CLI, protocol, and pty spawn

**Phase:** 01 of 07  
**Depends on:** nothing (first implementation phase)  
**Authoritative sources:** `MochiMux-Design-Brief.md` (locked decisions), `config.example.toml` (command surface and defaults), `README.md`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku) (`github.com/IMetZach/daifuku`)

This phase stands up a single `mochimux` binary that can start a server, accept a Unix-socket client, spawn one pty, and keep that pty alive across detach. Rendering, splits, config, notifications, copy mode, and pane environment variables land in later phases. The protocol, transport, and process model introduced here must not need a rewrite when those phases arrive.

---

## Goal

Deliver a buildable Go module and a working client/server loop:

1. One binary named `mochimux` that acts as server or client depending on argv.
2. A transport-agnostic client↔server protocol whose default carrier is a Unix domain socket.
3. TCP defined behind the same `Transport` interface, disabled by default, with an authentication hook and no working remote attach.
4. A server that daemonizes (or otherwise stays up after the launching client exits), owns a session, and spawns a pty running the user's shell.
5. `mochimux attach` that reconnects to a live server after the original client has detached.
6. Zach's Go/Daifuku project standards applied from the first commit (see below).

A developer should be able to run `mochimux`, see the shell's bytes arrive on the client, detach, reattach, and still talk to the same shell process.

---

## Prerequisites / Dependencies

- Empty (or nearly empty) repository: `README.md`, `LICENSE` (MIT), `.gitignore`. No Go module yet.
- Go 1.27 available locally. Builds must succeed with `GOTOOLCHAIN=local` and `CGO_ENABLED=0`.
- Daifuku is the rendering library for the product. Phase 01 does **not** have to draw panes yet, but `go.mod` must be ready to depend on `github.com/IMetZach/daifuku` and must not introduce a second TUI stack.
- Later phases assume the packages and interfaces named in this document. Prefer these names unless a rename is required for a compile error.

Suggested module path: `github.com/IMetZach/mochimux` (repository owner is `IMetZach`; the design brief also writes `imetzach/mochimux`).

---

## Locked Decisions & Constraints

From the design brief (do not reopen):

| Topic | Decision |
| --- | --- |
| Binary / command | `mochimux` |
| Primary attach | `mochimux attach` |
| Process model | Single binary; classic detachable sessions; server stays running until explicitly exited |
| Transport | Unix domain socket by default. Protocol behind a small `Transport` interface so TCP can be added later without major rework. TCP must be explicitly opt-in and require authentication when implemented. |
| Rendering (later) | All drawing via Daifuku. Server owns layout and Daifuku planes. Client is thin. |
| Pty | Each pane owns a pty. Server reads/writes the pty. |
| Command names | tmux-style (`new-window`, `split-window`, `select-pane`, `kill-pane`, …) |
| Config format | TOML (loaded in Phase 04; do not invent a second format) |

v1 non-goals that already constrain this phase:

- No session resurrection after server restart/crash.
- No working TCP/remote attach (groundwork only).
- No plugin system, no graphics passthrough, no embedded apps, no scripting language.

### Zach's Go / Daifuku project standards (apply in every phase)

These match Daifuku's own `go.mod`, `CONTRIBUTING.md`, and CI. MochiMux must follow them.

1. **`go.mod` targets `go 1.27` with no `toolchain` line.** The `go` directive is major.minor only (`go 1.27`). Do not write a patch (`go 1.27.4`). Do not add `toolchain`. A patch or `toolchain` line makes `GOTOOLCHAIN=local` fail on an older 1.27.x and causes `GOTOOLCHAIN=auto` to download a toolchain, which breaks offline distro builds.
2. **Offline-buildable.** CI and local verification use `GOTOOLCHAIN=local`. After `go mod download`, the tree must build with no network.
3. **`CGO_ENABLED=0`.** Do not import `C`. Do not add a dependency that requires cgo. Daifuku itself is cgo-free.
4. **Permissive dependency licenses only:** MIT, BSD, Apache-2.0, ISC. Daifuku's CI also allows MIT-0, 0BSD, Unlicense, and Zlib, and rejects GPL, LGPL, AGPL, MPL, and unrecognized licenses. Prefer the standard library. Every module in `go.mod`, direct and transitive, must pass that check.
5. **Daifuku for all terminal rendering.** Do not draw with ncurses, tcell, bubbletea, termbox, or raw ANSI written by application code for the UI. Phase 03 is where Daifuku is wired in; Phase 01 must not paint itself into a different renderer.
6. **`gofmt` clean, `go vet` clean, tests pass.** Prefer table tests that do not need a real terminal.

Suggested first-party / likely third-party modules (confirm licenses before adding):

| Need | Prefer | License note |
| --- | --- | --- |
| Pty | `github.com/creack/pty` or `golang.org/x/sys` + `os/exec` | creack/pty is MIT; `x/sys` is BSD-3-Clause |
| TOML (Phase 04) | `github.com/BurntSushi/toml` | MIT |
| Terminal UI | `github.com/IMetZach/daifuku` | MIT |

Do not vendor unless a later packaging decision requires it. `.gitignore` already ignores `vendor/` only when uncommented; leave that as-is.

---

## Detailed Scope & Architecture

### Repository layout to create

```
go.mod
go.sum
cmd/mochimux/main.go          # argv dispatch only
internal/cli/                 # flag parsing, subcommands, exit codes
internal/server/              # accept loop, session lifetime, daemon
internal/client/              # connect, attach loop, detach
internal/protocol/            # message types, encode/decode, version
internal/transport/           # Transport interface, Unix impl, TCP stub
internal/ptyx/                # spawn, resize, read/write, wait
internal/paths/               # socket dir, pid file, config dir (XDG)
```

`internal/` is the right home: nothing here is a public library API. Keep `main` tiny.

Daifuku packages (`daifuku`, `widgets`) are imported starting in Phase 03. Do not import `github.com/IMetZach/daifuku/internal/...`.

### CLI

Implement at least:

| Invocation | Behavior in Phase 01 |
| --- | --- |
| `mochimux` | If no server is running, start one, create a default session with one pane, attach. If a server is already running, attach to the most recently used session (document the choice; tmux-like "attach if exists, else new" is acceptable if `mochimux new-session` also exists). |
| `mochimux attach` | Attach to the default/current session. Fail with a clear error if no server is running. |
| `mochimux attach -t <session>` | Attach to a named session. Session naming can be numeric (`0`) or a string; pick one scheme and keep it. |
| `mochimux new-session` | Start server if needed, create a session, attach unless `-d` is passed. |
| `mochimux new-session -d` | Create a detached session. |
| `mochimux ls` / `mochimux list-sessions` | Print sessions the server knows about. |
| `mochimux kill-server` | Ask the server to exit; sessions and ptys die. No resurrection. |
| `mochimux -V` / `mochimux version` | Print version. |
| `mochimux -h` / `mochimux help` | Usage. |

Flags that must exist even if they only prepare later work:

- `-S <socket-path>` override the default Unix socket (tmux-compatible spelling is fine).
- `--tcp` / `-H <host:port>` may be parsed, but must refuse to listen or dial unless a later explicit enable is present. Default builds never open a TCP port.

Exit codes: `0` success, `1` runtime error, `2` usage error.

The CLI uses tmux-style command names when a subcommand maps to a multiplexer command (`list-sessions`, `kill-session` can wait until Phase 02 if the data model is not ready, but `attach` and server start must work now).

### Process model

```
user tty
   │
   ▼
mochimux (client)  ──Unix socket──►  mochimux server (no controlling tty)
                                         │
                                         ▼
                                      pty + shell
```

Rules:

- The server process does not own the user's terminal. It must survive client exit.
- Starting the server from a client: fork/exec the same binary with an internal argv such as `mochimux server` (undocumented or documented as internal). The child detaches from the tty (`setsid` on Unix).
- Socket directory: `$XDG_RUNTIME_DIR/mochimux-<uid>/` when `XDG_RUNTIME_DIR` is set, otherwise `/tmp/mochimux-<uid>/`. Directory mode `0700`. Socket mode `0600`.
- Default socket name: `default`.
- Stale socket: if connect fails with `ECONNREFUSED` and no live pid, unlink and recreate. If a live server holds the socket, do not steal it.
- Server shutdown (`kill-server`, or last session killed once sessions exist): close ptys, unlink socket, exit.
- No state is written for resurrection. A crashed server means those sessions are gone.

Phase 01 may run a single session with a single pane. The server struct should still be a map of sessions so Phase 02 does not replace the process model.

### Transport interface

Keep the interface small and independent of message types:

```go
package transport

// Conn is a bidirectional, message-oriented or byte-stream connection.
// Pick one style and use it for every carrier.
type Conn interface {
    Read(p []byte) (int, error)
    Write(p []byte) (int, error)
    Close() error
    // Optional: LocalAddr/RemoteAddr for logs. Do not put Unix-only
    // methods on this interface.
}

type Listener interface {
    Accept() (Conn, error)
    Close() error
    Addr() string
}

type Transport interface {
    Listen(endpoint string) (Listener, error)
    Dial(endpoint string) (Conn, error)
}
```

Implementations:

- `UnixTransport` — default. Endpoint is a filesystem path.
- `TCPTransport` — compile the type, unit-test encode/decode over `net.Pipe` or localhost, **do not** enable it from the CLI in v1. `Listen`/`Dial` return a clear "TCP transport is disabled" error unless an explicit, documented opt-in is set **and** authentication succeeds.

Authentication groundwork (no remote product in v1):

```go
type Authenticator interface {
    // Authenticate is called on every accepted TCP connection before
    // any protocol message other than the auth handshake is processed.
    Authenticate(conn Conn) error
}
```

Unix sockets rely on filesystem permissions (`0700`/`0600`) and do not need a password. TCP, when someone later implements it, must call `Authenticator` and must not fall back to anonymous attach. A `RejectAll` authenticator is the correct v1 TCP default.

### Protocol

The protocol is transport-agnostic: the same frames run on Unix, on `net.Pipe` in tests, and (later) on TCP.

Requirements:

- Versioned handshake. Client sends `Hello{Version, ClientSize, Term, ...}`. Server replies `HelloOK` or `HelloReject`.
- Length-prefixed frames. A 4-byte big-endian length plus payload is enough. Cap payload size (for example 16 MiB) and close the connection on violation.
- Payload encoding: a simple, explicit encoding. Length-prefixed JSON is acceptable for v1 if message types are a closed set; a small binary codec is also fine. Do not use `encoding/gob` across process versions without a version field.
- Messages Phase 01 must define (unused fields may be zero until later phases):

| Message | Direction | Purpose |
| --- | --- | --- |
| `Hello` | C→S | Version, terminal size, `TERM`, client pid |
| `HelloOK` | S→C | Server version, session id/name |
| `HelloReject` | S→C | Reason string |
| `Input` | C→S | Raw bytes from the client tty (keys, paste) |
| `Resize` | C→S | Client rows/cols |
| `Output` | S→C | Bytes or, after Phase 03, frame updates. Phase 01 may forward pty output for the single pane so attach is testable before Daifuku. |
| `Command` | C→S | Named command (`detach-client`, later the full table) |
| `CommandResult` | S→C | OK / error text |
| `Detach` | S→C | Server tells client to restore the tty and exit |
| `Exit` | S→C | Session or server is gone |
| `Error` | S→C | Protocol or request error |

Forward-compatibility: unknown message types are a protocol error in v1 (fail closed), but the type enum and struct tags must leave room for Phase 02–06 messages (`Layout`, `Notify`, `CopyMode`, …) without changing the framing.

The client is thin: it puts the tty in raw mode, forwards input and resize, writes server output, and restores the tty on detach, error, or signal. It does not own layout or ptys.

Until Phase 03, the client may write pty bytes straight to the tty so the loop is demonstrable. Isolate that path behind an interface (`Display`) so Phase 03 can replace it with Daifuku without touching the protocol.

### Basic pty spawn

`internal/ptyx` (name flexible) must:

- Allocate a pty, start `$SHELL` or `/bin/sh` as the child, set `TERM` to a reasonable default (`screen-256color` or the client's `TERM` if known).
- Expose master read/write, `Resize(cols, rows)`, child pid, and `Wait`.
- Propagate window size with `TIOCSWINSZ`.
- On child exit, notify the server. With a single pane, the session ends and attached clients receive `Exit`.
- Not leak fds. Closing a pane closes the master and reaps the child.

Phase 07 adds the full `MOCHIMUX_*` environment. Phase 01 may set nothing beyond a normal login/interactive shell environment, but the spawn API should accept `[]string` env so later phases do not change the signature.

### Paths and logging

- Socket path helper used by both client and server.
- Server log: stderr when run in foreground (`mochimux server -D` or equivalent); otherwise a file under the runtime dir or `$XDG_STATE_HOME/mochimux/`. Do not log to the client tty.
- No secrets in logs.

### Tests (minimum)

- Protocol round-trip for every Phase 01 message, including oversize-frame rejection.
- Unix transport: listen, dial, echo, close. Use a temp dir, not the real runtime dir.
- TCP transport: `Listen`/`Dial` fail closed; authenticator is invoked in the unit test that exercises the TCP accept path.
- Pty: spawn `echo hello` or `/bin/sh -c 'echo hello'`, read `hello`, wait for exit. Skip if `/dev/ptmx` cannot be opened.
- CLI: `version` and `help` do not need a server. `attach` with no server exits non-zero.
- Handshake over `net.Pipe`: client hello, server hello-ok, detach.

---

## Explicit Non-Goals

This phase does **not**:

- Draw panes, borders, or a status line (Phase 03).
- Implement splits, windows, pane IDs, or multi-client sizing (Phase 02). A single pane is enough.
- Load TOML or install keybindings (Phase 04). Detach may be a hard-coded escape for testing (document it, for example a debug key or `mochimux` sending `detach-client` on a signal). Prefer implementing `detach-client` as a protocol command even if the prefix key is not wired yet.
- Notifications, scrollback, copy mode, OSC 52, or pane environment variables (Phases 05–07).
- Session resurrection, TCP attach, plugins, image/sixel/kitty passthrough, file browser, scripting.

v1 non-goals remain in force for the whole project.

---

## Acceptance Criteria / Verification Plan

Phase 01 is done when all of the following hold.

### Build standards

- [ ] `go.mod` contains `go 1.27` and does **not** contain a `toolchain` line or a patch version.
- [ ] `GOTOOLCHAIN=local CGO_ENABLED=0 go test ./...` passes.
- [ ] `GOTOOLCHAIN=local CGO_ENABLED=0 go build -o mochimux ./cmd/mochimux` produces the binary.
- [ ] `gofmt -l .` prints nothing. `go vet ./...` is clean.
- [ ] `go list -f '{{join .CgoFiles ","}}' ./...` is empty.
- [ ] Every dependency license is MIT, BSD, Apache-2.0, or ISC (or another Daifuku-allowed permissive license). No copyleft.

### Behavior

- [ ] `mochimux` starts a server and attaches; the shell prompt appears (raw pty bytes are acceptable until Phase 03).
- [ ] Detach leaves the server and the shell running. `mochimux attach` reconnects to the same shell (a file created before detach is still visible, or `echo $$` matches).
- [ ] `mochimux ls` shows the session. `mochimux kill-server` stops the server and removes the socket.
- [ ] Default carrier is a Unix socket under a `0700` directory; the socket is `0600`.
- [ ] No TCP port is opened by default. TCP dial/listen is refused.
- [ ] Protocol handshake rejects a mismatched version.
- [ ] Client restores the tty on detach, server exit, and SIGINT/SIGTERM.

### Architecture checks

- [ ] Client and server share `internal/protocol` and `internal/transport`; neither package imports Unix-only types in its public API.
- [ ] Server owns the pty. Client never opens the pty master.
- [ ] Replacing the temporary byte-forward `Display` with a Daifuku display in Phase 03 does not require a protocol break.
