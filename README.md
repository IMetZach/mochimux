# mochimux

A client/server terminal multiplexer written in Go, built on the Daifuku TUI library. Classic tmux/screen-style sessions, panes, and detachable clients, with a configurable notification region.

## Phase 01

This tree implements Phase 01: a single `mochimux` binary, Unix-socket client/server protocol, one pty per session, and attach/detach.

```
go build -o mochimux ./cmd/mochimux
./mochimux                  # start a server if needed and attach
./mochimux attach           # attach to a live session
./mochimux new-session -d   # create a detached session
./mochimux ls               # list sessions
./mochimux kill-server      # stop the server
```

Detach in Phase 01 with **Ctrl-\\** or by sending `SIGUSR1` to the client. The prefix key arrives in a later phase; `detach-client` is already a protocol command.

TCP flags (`--tcp`, `-H`) are parsed and refused. The default carrier is a Unix socket under a `0700` directory (`$XDG_RUNTIME_DIR/mochimux-<uid>/` or `/tmp/mochimux-<uid>/`), mode `0600`.
