# mochimux

A client/server terminal multiplexer written in Go, built on the Daifuku TUI library. Classic tmux/screen-style sessions, panes, and detachable clients, with a configurable notification region.

## Phase 04

This tree implements Phase 04 on top of Phases 01–03. On first run MochiMux writes a TOML config that lists every command. The prefix is **C-a**. Default bindings match `config.example.toml`. The server owns prefix state per client. `C-a :` opens a status-line command prompt; `C-a ?` lists keys; `source-file` reloads a TOML file without restarting.

Config search order: `-f`, `$MOCHIMUX_CONFIG`, `$XDG_CONFIG_HOME/mochimux/config.toml`, `$HOME/.config/mochimux/config.toml`.

The server owns a Daifuku compositor (`WithoutTTY`): each pane's pty output is fed through an in-tree terminal emulator onto a plane, nested splits are drawn with single-line borders (on by default), and a bottom, right-aligned status line expands `#{time}  [#{notification_count}]`. `#{time}` is local `15:04`. The client stays thin: it opens Daifuku on the real tty only to blit cell-grid frames and to read input events.

A client larger than the session size draws the session at the origin, fills the remainder with a dotted cell, and keeps the status line on the client's bottom row, right-aligned to the client width.

Window indices are stable (killing a window does not renumber). Killing the last session exits the server.

```
go build -o mochimux ./cmd/mochimux
./mochimux                  # start a server if needed and attach
./mochimux attach           # attach to a live session
./mochimux new-session -d   # create a detached session
./mochimux ls               # list sessions
./mochimux split-window -h  # split the current pane left/right
./mochimux new-window
./mochimux list-keys        # print the current prefix table
./mochimux list-layout      # debug: print the layout tree and rectangles
./mochimux kill-server      # stop the server
```

Detach with **C-a d**, **Ctrl-\\**, or by sending `SIGUSR1` to the client. Splits show single-line borders; the status line sits on the bottom row.

TCP flags (`--tcp`, `-H`) are parsed and refused. The default carrier is a Unix socket under a `0700` directory (`$XDG_RUNTIME_DIR/mochimux-<uid>/` or `/tmp/mochimux-<uid>/`), mode `0600`.
