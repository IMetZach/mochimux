# mochimux

A client/server terminal multiplexer written in Go, built on the Daifuku TUI library. Classic tmux/screen-style sessions, panes, and detachable clients, with a configurable notification region.

## Phase 03

This tree implements Phase 03 on top of Phases 01 and 02. The server owns a Daifuku compositor (`WithoutTTY`): each pane's pty output is fed through an in-tree terminal emulator onto a plane, nested splits are drawn with single-line borders (on by default), and a bottom, right-aligned status line expands `#{time}  [#{notification_count}]`. `#{time}` is local `15:04`. The client stays thin: it opens Daifuku on the real tty only to blit cell-grid frames and to read input events.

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
./mochimux list-layout      # debug: print the layout tree and rectangles
./mochimux kill-server      # stop the server
```

Detach with **Ctrl-\\** or by sending `SIGUSR1` to the client. The prefix key arrives in a later phase; commands are invoked by name. Splits show single-line borders; the status line sits on the bottom row.

TCP flags (`--tcp`, `-H`) are parsed and refused. The default carrier is a Unix socket under a `0700` directory (`$XDG_RUNTIME_DIR/mochimux-<uid>/` or `/tmp/mochimux-<uid>/`), mode `0600`.
