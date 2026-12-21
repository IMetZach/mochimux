# mochimux

A client/server terminal multiplexer written in Go, built on the Daifuku TUI library. Classic tmux/screen-style sessions, panes, and detachable clients, with a configurable notification region.

## Phase 02

This tree implements Phase 02 on top of Phase 01: sessions, windows, and panes with tmux-style `%N` IDs, a nested split tree, multi-client shared view, and minimum-size session geometry. Drawing with Daifuku is Phase 03; until then the client still dumps the active pane's bytes.

Window indices are stable (killing a window does not renumber). Killing the last session exits the server. Layout reserves one status row and, by default, 1-cell border slots so Phase 03 can paint without a surprise pty resize.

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

Detach with **Ctrl-\\** or by sending `SIGUSR1` to the client. The prefix key arrives in a later phase; commands are invoked by name.

TCP flags (`--tcp`, `-H`) are parsed and refused. The default carrier is a Unix socket under a `0700` directory (`$XDG_RUNTIME_DIR/mochimux-<uid>/` or `/tmp/mochimux-<uid>/`), mode `0600`.
