# mochimux

MochiMux is a client/server terminal multiplexer. One `mochimux` binary owns sessions, windows, panes, and ptys on the server. Clients attach, detach, and share the same view. Drawing goes through [Daifuku](https://github.com/IMetZach/daifuku).

## Build

```bash
GOTOOLCHAIN=local CGO_ENABLED=0 go build -o mochimux ./cmd/mochimux
```

The module is `go 1.27` with no `toolchain` line. Builds are offline (`GOTOOLCHAIN=local`) and do not use cgo.

## Start, attach, detach, stop

```bash
./mochimux                  # start a server if needed and attach
./mochimux attach           # attach to a live session
./mochimux attach -t 0      # attach to a named session
./mochimux new-session -d   # create a detached session
./mochimux new-session -s work
./mochimux ls               # list sessions
./mochimux kill-server      # stop the server and remove the socket
```

`mochimux -h` lists `attach`, `new-session`, `ls`, `kill-server`, and `-S`. `mochimux -V` prints a non-empty version.

Detach with **C-a d**, **Ctrl-\\**, or `SIGUSR1` to the client. Detach, last-pane exit, server shutdown, `SIGINT`, `SIGTERM`, and a client panic all restore the outer terminal (cooked mode, visible cursor, leave the alternate screen). The Daifuku screen is closed before the client process exits.

`kill-server` with no server prints an error that names the socket path. A stale socket whose process is gone is removed on the next start. Restarting the server does **not** restore sessions.

## Socket

The default carrier is a Unix socket. The directory is mode `0700` (`$XDG_RUNTIME_DIR/mochimux-<uid>/`, or `/tmp/mochimux-<uid>/`). The socket is mode `0600`.

```bash
./mochimux -S /tmp/mm.sock
```

`--tcp` and `-H` are parsed and refused. There is no TCP listener and no remote attach.

## Config

Search order:

1. `-f path`
2. `$MOCHIMUX_CONFIG`
3. `$XDG_CONFIG_HOME/mochimux/config.toml`
4. `$HOME/.config/mochimux/config.toml`

The first run writes that file only when it is missing. The generated file lists every command. `config.example.toml` at the repo root is the same skeleton.

Sections: `[global]`, `[session]`, `[window]`, `[pane]`, `[notifications]`, `[keybindings]`. See [docs/config.md](docs/config.md).

`C-a :` opens a status-line command prompt. `source-file` reloads a TOML file without restarting. `C-a ?` lists keys.

## Keys

The prefix is **C-a**. Defaults match `config.example.toml`.

| Key | Command |
| --- | --- |
| `d` | `detach-client` |
| `s` | `choose-tree` |
| `c` | `new-window` |
| `n` / `p` | `next-window` / `previous-window` |
| `&` | `kill-window` |
| `w` | `choose-window` |
| `%` | `split-window -h` |
| `"` | `split-window -v` |
| `x` | `kill-pane` |
| `z` | `resize-pane -Z` |
| arrows | `select-pane` |
| `o` | `select-pane -t :.+` |
| `[` | `copy-mode` |
| `]` | `paste-buffer` |
| `:` | `command-prompt` |
| `?` | `list-keys` |

Unbound commands (including `play-notifications`, `clear-notifications`, `list-notifications`, `break-pane`, `join-pane`, `list-buffers`) stay in the generated file so you can bind them. Run an unbound command from the prompt, for example `play-notifications`.

Window indices are stable. Killing the last session exits the server.

## Layout and status

Borders are on and single-line, including after zoom and resize. The status line is the bottom row, right-aligned. The default format is `#{time}  [#{notification_count}]`. `#{time}` is local `15:04` and updates while a client is attached.

The left of the status row lists the session windows as `index:name`, with `*` on the current window and `-` on the last window. The current entry is bold reverse. When the list does not fit, it windows around the current entry and marks hidden windows with `<` and `>`. The list yields to a playing notification region on the left and never overwrites the right-aligned clock. Set `status_windows = false` to hide it.

A client larger than the session draws the session at the origin and fills the remainder with a dotted cell. The status line stays on that client's bottom row. Two clients share one session; the session size follows the smaller client. Detach and reattach keep layout and scrollback.

## Copy mode

Each pane keeps 1000 lines of scrollback (`history_limit`). **C-a [** enters vi copy mode for that client only. `h j k l w b 0 $ g G` and `C-u C-d C-b C-f` move. `v` and `V` select. `y` yanks and leaves copy mode. `q` or Escape leaves without yanking. The status line shows a copy indicator while copy mode is active and returns to the configured format when it ends.

**C-a ]** pastes the newest buffer. Bracketed paste is wrapped when the pane asked for it. Buffers are a server-side stack of the last 10 yanks. A yank also writes OSC 52 (`ESC ] 52 ; c ; <base64> BEL`) to that client's outer terminal, capped at 100 KiB. MochiMux does not run `xclip`, `wl-copy`, or `pbcopy`.

## Notifications

The server keeps a queue that survives detach. There are no pop-ups. Default mode is `manual`: arrivals bump `#{notification_count}` until `play-notifications`. `mode = "auto"` plays as messages arrive. The region is on the left of the status row at 25% / 30% / 50% (`small` / `medium` / `large`). Default size is `medium`. `clear-notifications` drops the queue and the count.

Every pane sees `MOCHIMUX_NOTIFY_SOCKET`, the absolute path of the notify Unix socket (mode `0600`) next to the client socket. Programs inside a pane write to that socket. The parser stores text; it does not execute payloads. See [docs/notify.md](docs/notify.md).

```bash
./mochimux notify -title Build ok
echo '{"title":"Build","body":"ok"}' | nc -U "$MOCHIMUX_NOTIFY_SOCKET"
```

## Pane environment

Each new pane process gets:

| Variable | Value |
| --- | --- |
| `MOCHIMUX` | `1` |
| `MOCHIMUX_SESSION` | Session name |
| `MOCHIMUX_WINDOW` | Window index |
| `MOCHIMUX_PANE` | Pane id, `%0`, `%1`, … |
| `MOCHIMUX_PANE_PID` | PID of the pane child (the shell or `default-command` process that owns the pty) |
| `MOCHIMUX_NOTIFY_SOCKET` | Absolute notify-socket path |

These override any inherited `MOCHIMUX_*` values. They are set on the pane process only, not on the client. Existing panes keep the environment they were born with. `break-pane` and `join-pane` move a live process and do not refresh its environment. A later `new-window`, `split-window`, or `new-session` gets the ids that are current at spawn. `default-shell` and `default-command` use the same helper.

```bash
echo "$MOCHIMUX $MOCHIMUX_PANE $MOCHIMUX_NOTIFY_SOCKET"
```

## Not in v1

- Session resurrection after the server exits or crashes
- TCP or remote attach (flags are parsed and refused)
- Plugins or a scripting language beyond the TOML config and `source-file`
- Image, sixel, or kitty graphics passthrough (the client opens Daifuku with graphics disabled)
- A built-in file browser or other embedded apps
