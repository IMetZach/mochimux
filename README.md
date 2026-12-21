# mochimux

A client/server terminal multiplexer written in Go, built on the Daifuku TUI library. Classic tmux/screen-style sessions, panes, and detachable clients, with a configurable notification region.

## Phase 06

This tree implements Phase 06 on top of Phases 01–05. Each pane keeps 1000 lines of server-side scrollback (`history_limit`). A line is stored when it scrolls off the top of the primary screen. Alternate-screen output does not grow history. Resize does not reflow scrollback: a line keeps the width it had when it was captured, and copy mode clips or pads it to the pane.

**C-a [** enters vi copy mode for that client only. Another attached client stays on the live screen and can type; the pane pty keeps running. `h j k l w b 0 $ g G` and `C-u C-d C-b C-f` move. `v` and `V` select characters or lines. `y` yanks the selection, or the current line when nothing is selected, into the paste buffer and leaves copy mode. `q` or Escape leaves without yanking. `/` and `?` search are not implemented. The viewport stays put when new output arrives unless it is already following the bottom.

**C-a ]** pastes the newest buffer into the active pane. If the pane enabled bracketed paste, the bytes are wrapped in `CSI 200 ~` / `CSI 201 ~`. `list-buffers` is unbound; run it from the command prompt to see index, size, and a preview. Buffers are a server-side stack of the last 10 yanks. They survive detach and are dropped when the server exits.

A yank also asks that client to write OSC 52 (`ESC ] 52 ; c ; <base64> BEL`) to its outer terminal. Text over 100 KiB stays in the paste buffer and is not sent. OSC 52 from a pane application is forwarded to attached clients with the same cap and is not stored in the paste buffer. MochiMux does not run `xclip`, `wl-copy`, or `pbcopy`. `copy_mode_keys` must be `vi`. `clipboard_method` must be `osc52`.

On first run MochiMux writes a TOML config that lists every command. The prefix is **C-a**. Default bindings match `config.example.toml`. The server owns prefix state per client. `C-a :` opens a status-line command prompt; `C-a ?` lists keys; `source-file` reloads a TOML file without restarting.

Notifications use a server-side queue and a Unix socket next to the client socket (`notify`, mode `0600`). Every pane is spawned with `MOCHIMUX_NOTIFY_SOCKET` pointing at that path. Write one JSON object `{"title":"Build","body":"ok"}` or a plain-text line to the socket. Default playback is `manual`: arrivals bump `#{notification_count}` until `play-notifications`. `mode = "auto"` plays as messages arrive. The region sits on the left of the status row at 25% / 30% / 50% of session width. There are no pop-ups. `play-notifications`, `clear-notifications`, and `list-notifications` stay unbound in the example config.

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
./mochimux notify -title Build ok
./mochimux kill-server      # stop the server
```

Detach with **C-a d**, **Ctrl-\\**, or by sending `SIGUSR1` to the client. Splits show single-line borders; the status line sits on the bottom row.

TCP flags (`--tcp`, `-H`) are parsed and refused. The default carrier is a Unix socket under a `0700` directory (`$XDG_RUNTIME_DIR/mochimux-<uid>/` or `/tmp/mochimux-<uid>/`), mode `0600`.
