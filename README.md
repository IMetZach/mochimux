# MochiMux

MochiMux is a pure Go, `CGO_ENABLED=0` client/server terminal multiplexer. One `mochimux` binary owns sessions, windows, panes, and ptys on the server. Clients attach, detach, and share the same view. Drawing goes through [Daifuku](https://github.com/IMetZach/daifuku). MochiMux is a standalone companion to the NuriNet suite.

The current version string is `0.1.0` (`mochimux -V`). Version, commit, and build date are stamped into the binary with `-ldflags`. See [BUILD.md](BUILD.md).

## Features

- Named sessions, stable window indices, and split panes with single-line borders
- Vi copy mode with a server-side paste-buffer stack and OSC 52 clipboard writes
- TOML configuration, a prefix-key table, and a status-line command prompt
- Full-width Tokyo Night status bar built with Daifuku `ui.Bar`: session ID, window list, date, clock, hostname, and notifications
- Unix-socket notification queue addressed by `MOCHIMUX_NOTIFY_SOCKET`
- Shared attach: two clients can view the same session; detach and reattach keep layout and scrollback

Daifuku mouse tracking is opt-in (`WithMouse`). MochiMux opens the client screen without that option, so mouse events stay off.

## Requirements

- Go 1.27 (`go.mod` is `go 1.27` with no patch version and no `toolchain` line)
- A Unix host with ptys (`/dev/ptmx`)
- `GOTOOLCHAIN=local` so the local Go 1.27 toolchain is used

Builds do not use cgo.

## Install

Packaging ships a static `CGO_ENABLED=0` binary for Homebrew (macOS 13+, `arm64` and `amd64`), RPM (Fedora and openSUSE, `x86_64`), and `.deb` (Debian and Ubuntu, plus Raspberry Pi OS `amd64` / `arm64` / `armhf`). See [BUILD.md](BUILD.md).

### Homebrew

Until a NuriNet tap is published, install the formula from a checkout through a temporary local tap. Homebrew rejects a path such as `./packaging/homebrew/mochimux.rb` as an invalid tap name.

```bash
brew tap-new --no-git local/mochimux
cp packaging/homebrew/mochimux.rb "$(brew --repository local/mochimux)/Formula/mochimux.rb"
brew install --build-from-source --HEAD local/mochimux/mochimux
```

A tagged release attaches `mochimux-<version>-darwin-arm64.tar.gz`, `mochimux-<version>-darwin-amd64.tar.gz`, and a generated `mochimux.rb`. Those filenames and the formula `version` use the tag without a leading `v`.

### RPM (Fedora / openSUSE)

```bash
sudo dnf install ./mochimux-*.x86_64.rpm
sudo zypper install ./mochimux-*.x86_64.rpm
```

One static RPM serves both distributions. The package declares no library dependencies.

### .deb (Debian / Ubuntu)

```bash
sudo apt install ./mochimux_*_amd64.deb
# Raspberry Pi OS: mochimux_*_arm64.deb or mochimux_*_armhf.deb
```

`armhf` is built with `GOARM=6`.

### go install

```bash
GOTOOLCHAIN=local CGO_ENABLED=0 go install github.com/IMetZach/mochimux/cmd/mochimux@latest
```

`go install` does not stamp `-ldflags`. The binary then reads `VERSION` when that file is beside it or in a parent directory, and otherwise reports `unknown` plus any VCS data from the Go build info.

From a checkout:

```bash
GOTOOLCHAIN=local CGO_ENABLED=0 go install ./cmd/mochimux
```

That places `mochimux` in `$(go env GOPATH)/bin` (or `GOBIN` when set).

## Build from a checkout

Offline, cgo-free build:

```bash
git clone https://github.com/IMetZach/mochimux.git
cd mochimux
GOTOOLCHAIN=local CGO_ENABLED=0 go build -o mochimux ./cmd/mochimux
```

`make build` stamps `VERSION` and writes `bin/mochimux`.

After modules are already in the cache:

```bash
GOPROXY=off GOTOOLCHAIN=local CGO_ENABLED=0 go build ./...
```

Tests:

```bash
GOTOOLCHAIN=local CGO_ENABLED=0 go test ./...
GOTOOLCHAIN=local go test -race ./...
make package-dry-run
```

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

Bare `mochimux` starts a server when none is running, creates session `0` when the server has none, and attaches to the most recently used session. `attach` requires a live server.

Detach with **C-a d**, **Ctrl-\\**, or `SIGUSR1` to the client. Detach, last-pane exit, server shutdown, `SIGINT`, `SIGTERM`, and a client panic all restore the outer terminal (cooked mode, visible cursor, leave the alternate screen). The Daifuku screen is closed before the client process exits.

`kill-server` with no server prints an error that names the socket path. A stale socket whose process is gone is removed on the next start. Restarting the server does **not** restore sessions. The server exits when the last session is destroyed.

Window indices are stable: killing a window does not renumber the others. Pane ids are `%0`, `%1`, … and are never reused for the life of the server.

## CLI

Global flags may appear before the subcommand:

| Flag | Meaning |
| --- | --- |
| `-S socket` | Unix socket path. Default: `$XDG_RUNTIME_DIR/mochimux-<uid>/default`, or `/tmp/mochimux-<uid>/default` |
| `-f config` | TOML config path |
| `-h`, `--help`, `help` | Print usage |
| `-V`, `--version`, `version` | Print `mochimux <version>` |
| `--tcp`, `-H host:port` | Parsed, then refused. TCP transport is disabled |

Subcommands:

| Command | Aliases / flags | Behavior |
| --- | --- | --- |
| *(none)* | | Start a server if needed and attach |
| `attach` | `attach-session`, `-t session` | Attach to a live session |
| `new-session` | `new`, `-d`, `-s name` | Create a session; `-d` leaves it detached and prints the name |
| `ls` | `list-sessions` | List sessions |
| `kill-server` | | Stop the server |
| `notify` | `-title` / `--title`, optional body | Write one notification to the notify socket |
| `server` | `-D` | Run the server; `-D` stays in the foreground |
| multiplexer commands | see below | Send one command to a live server |

Any inventory command can also be run from the shell against a live server, for example `mochimux split-window -h` or `mochimux source-file ~/.config/mochimux/config.toml`.

### Multiplexer commands

These names are accepted by the CLI, the command prompt, and `[keybindings]`:

| Command | Flags | Notes |
| --- | --- | --- |
| `detach-client` | | Detach the attached client |
| `new-session` | `-s name` | Create a session |
| `attach-session` | `-t target` | Resolve a session |
| `kill-session` | `-t target` | Destroy a session |
| `rename-session` | `-t target`, new name | Rename a session |
| `list-sessions` | | Same listing as `ls` |
| `choose-tree` | optional target | List sessions and windows, or select a target |
| `has-session` | | Succeeds when at least one session exists |
| `new-window` | `-t target`, `-n name` | Create a window; `-n` sets a manual name |
| `next-window` / `previous-window` | `-t target` | Step through window indices |
| `last-window` | `-t target` | Switch to the previously selected window |
| `kill-window` | `-t target` | Destroy a window and its panes |
| `rename-window` | `-t target`, `-n name` or a name | Empty name restores automatic rename |
| `choose-window` | optional index or target | List windows, or select one |
| `split-window` | `-h` or `-v`, `-t target` | Default split is vertical (`-v`). `-h` splits left/right |
| `kill-pane` | `-t target` | Destroy a pane |
| `break-pane` | `-t target` | Move a pane into a new window |
| `join-pane` | `-s %N`, `-t target` | Move pane `%N` into the target window |
| `resize-pane` | `-Z`, `-t target` | Toggle zoom. Other resize directions are not implemented |
| `select-pane` | `-L` `-R` `-U` `-D`, `-t target` | Move by direction, or select a target (`:.+` cycles) |
| `display-panes` | `-t target` | List panes in the window |
| `list-layout` | `-t target` | Dump session size, window, and pane geometry |
| `copy-mode` | | Enter vi copy mode on the attached client |
| `paste-buffer` | `-t target` | Paste the newest buffer into a pane |
| `list-buffers` | | List the paste-buffer stack |
| `play-notifications` | | Play the oldest queued notification |
| `clear-notifications` | | Drop the queue and the count |
| `list-notifications` | | Print the queue |
| `command-prompt` | | Open the status-line prompt on an attached client |
| `list-keys` | | Show the prefix and bound keys |
| `source-file` | path | Reload a TOML file without restarting |
| `show-messages` | | Show the server message log |
| `clock-mode` | | Show a clock overlay; any key dismisses it |

Targets use a tmux-style subset: `%N`, `:.`, `:.+`, `:.-`, `session`, `session:`, `session:N`, `session:N.M`, and `:N`.

## Socket

The default carrier is a Unix socket. The directory is mode `0700` (`$XDG_RUNTIME_DIR/mochimux-<uid>/`, or `/tmp/mochimux-<uid>/`). The socket is mode `0600`.

```bash
./mochimux -S /tmp/mm.sock
```

A custom `-S /path/to/name` places the notify socket at `/path/to/notify`.

## Config

Search order:

1. `-f path`
2. `$MOCHIMUX_CONFIG`
3. `$XDG_CONFIG_HOME/mochimux/config.toml`
4. `$HOME/.config/mochimux/config.toml`

The first run writes that file only when it is missing. The generated file lists every command. `config.example.toml` at the repo root is the same skeleton (`internal/config/default.toml` is the embedded copy). A later start leaves an existing file alone.

`C-a :` opens a status-line command prompt. `source-file` reloads a TOML file without restarting. `C-a ?` lists keys.

Unknown sections and unknown keys are errors. See also [docs/config.md](docs/config.md).

### `[global]`

| Key | Default | Accepted values |
| --- | --- | --- |
| `prefix` | `C-a` | A key name such as `C-a`, `M-a`, `F1`, `Left`, or a single character |
| `theme` | `tokyo-night` | `tokyo-night`, `tokyo-night-storm`, or `tokyo-night-light` |
| `status_position` | `bottom` | `top` or `bottom`. Moves the unified bar; pane layout gives up that row |
| `status_align` | `right` | Accepted for older configs; the unified bar uses a fixed layout |
| `status_format` | `#{time}  [#{notification_count}]` | Accepted for older configs; see tokens below |
| `status_windows` | `true` | Draw the window list |
| `status_windows_position` | follows `status_position` | `top`, `bottom`, `left`, or `right` |
| `status_windows_max_width` | `24` | Positive integer; max columns for a left or right list |
| `status_window_format` | `#{window_index}:#{window_name}#{window_flags}` | Inactive window entry |
| `status_window_current_format` | `#{window_index}:#{window_name}#{window_flags}` | Current window entry |
| `pane_border` | `true` | `true` or `false` |
| `pane_border_style` | `single` | `single` or `none` |
| `history_limit` | `1000` | Integer `>= 1` |
| `copy_mode_keys` | `vi` | Only `vi` |
| `clipboard_method` | `osc52` | Only `osc52` |

Status format tokens: `#{time}`, `#{notification_count}`, `#{session_name}`, `#{window_index}`, `#{window_name}`, `#{window_flags}`, `#{window_list}`, `#{pane_id}`. Unknown tokens expand to empty. `#{time}` is local `15:04`. `#{window_flags}` is `*` for the current window and `-` for the last window. When `status_format` contains `#{window_list}`, the separate left-side list is omitted.

### `[notifications]`

| Key | Default | Accepted values |
| --- | --- | --- |
| `mode` | `manual` | `auto` or `manual` |
| `size` | `medium` | `small` (25%), `medium` (30%), `large` (50%). Caps the notification panel inside the status section |
| `duration` | `5s` | Go duration, `>= 0` |
| `max_queue` | `50` | Integer `>= 1` |
| `format` | `#{title}: #{body}` | `#{title}` and `#{body}` |

### `[session]`

| Key | Default |
| --- | --- |
| `default-command` | empty (interactive shell) |
| `default-shell` | empty (`$SHELL`, otherwise `/bin/sh`) |

When `default-command` is set, the pane runs `default-shell -c default-command`. That process still receives the six `MOCHIMUX*` variables. `MOCHIMUX_PANE_PID` is the shell that owns the pty.

### `[window]`

| Key | Default |
| --- | --- |
| `automatic-rename` | `true` |

When automatic rename is on, a window name follows the active pane title (OSC 0 / OSC 2), or the foreground command name when the title is empty, unless the window was given a manual name.

### `[pane]`

| Key | Default |
| --- | --- |
| `remain-on-exit` | `false` |

With the default, a pane whose process exits is removed. With `remain-on-exit = true`, the pane stays marked dead. Dead panes are not respawned.

### `[keybindings]`

Every inventory command is listed in the generated file. A commented line is unbound. An active line maps a key, pressed after the prefix, to a command. Duplicate keys are rejected. An empty key is rejected.

```toml
[keybindings]
detach-client = "d"
"split-window -h" = "%"
# play-notifications = "N"
```

## Keys

The prefix is **C-a**. After the prefix, MochiMux waits one second for the next key. Escape cancels. Pressing the prefix twice sends the prefix through to the pane (`send-prefix`).

Defaults match `config.example.toml`:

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
| arrows | `select-pane` (`-L` `-R` `-U` `-D`) |
| `o` | `select-pane -t :.+` |
| `[` | `copy-mode` |
| `]` | `paste-buffer` |
| `:` | `command-prompt` |
| `?` | `list-keys` |

Unbound commands stay in the generated file so you can bind them. Suggested keys that remain commented include `rename-window` (`,`), `last-window` (`l`), `break-pane` (`!`), `display-panes` (`q`), and `play-notifications` (`N`). Run an unbound command from the prompt, for example `play-notifications`.

## Layout and status

Borders are on and single-line by default, including after zoom and resize. `pane_border = false` or `pane_border_style = "none"` removes the divider and gives those cells to pane content. The unified status bar is the bottom row by default; `status_position = "top"` moves it to row 0, like tmux `status-position`. Pane layout gives up that row either way. Command prompts and flash messages follow that row.

The status bar spans the full terminal width with a Tokyo Night background and is drawn with Daifuku `ui.Bar`. The left segment shows the session ID. Window entries follow as bar items. The right status section shows `YYYY-MM-DD` next to the time, then the hostname, then the notification panel. The current window uses the active theme accent. The theme name is not drawn. `#{time}` updates while a client is attached. On a narrow terminal the window list windows around the current entry and status pieces clip or drop so the active window stays visible.

Keystrokes still go to the shell. The bar takes keys or clicks only when MochiMux prefix or mouse mode says so. Mouse tracking stays opt-in (`WithMouse`); the client opens Daifuku without that option.

`status_windows_position` docks the window list. When it matches `status_position`, the window list sits after the session ID as `index:name`, with `*` on the current window and `-` on the last window. When the list does not fit, it windows around the current entry and marks hidden windows with `<` and `>`. When the list is on the opposite horizontal edge, that edge gets its own full-width Tokyo Night row and the status-bar window items stay blank. `left` or `right` draws a shrink-to-fit sidebar in the content area, capped by `status_windows_max_width`, with one window per row, a divider against the panes, truncation for long names, and scrolling that keeps the active window visible. The sidebar never covers the status-bar row. Set `status_windows = false` to hide the list and reserve no extra bar or sidebar.

A client larger than the session draws the session in the content rectangle and fills the remainder with a dotted cell. The status line stays on that client's reserved row. Two clients share one session; the session size follows the smaller client after reserving chrome. Detach and reattach keep layout and scrollback. Input from any attached client goes to the session's active pane.

## Copy mode

Each pane keeps 1000 lines of scrollback (`history_limit`). **C-a [** enters vi copy mode for that client only. Other attached clients can keep typing into the live pty.

| Key | Action |
| --- | --- |
| `h` `j` `k` `l` | Move left, down, up, right |
| `w` `b` | Next / previous word |
| `0` `$` | Start / end of line |
| `g` `G` | Top / bottom of the document |
| `C-u` `C-d` | Half page up / down |
| `C-b` `C-f` | Page up / down |
| `v` | Character selection |
| `V` | Line selection |
| `y` | Yank and leave copy mode |
| `q`, Escape | Leave without yanking |

Search (`/` and `?`) is not implemented. A yank with no selection copies the current logical line. The status line shows a copy indicator while copy mode is active.

**C-a ]** pastes the newest buffer. Bracketed paste is wrapped when the pane asked for it. Buffers are a server-side stack of the last 10 yanks and survive detach. A yank also writes OSC 52 (`ESC ] 52 ; c ; <base64> BEL`) to that client's outer terminal, capped at 100 KiB. MochiMux does not run `xclip`, `wl-copy`, or `pbcopy`.

## Notifications

The server keeps a queue that survives detach. There are no pop-ups. Default mode is `manual`: arrivals bump `#{notification_count}` until `play-notifications`. `mode = "auto"` plays as messages arrive. Played notification text sits in the right-hand status section of the unified bar. Size `small` / `medium` / `large` still caps that panel at 25% / 30% / 50%. Default size is `medium`. Long text marquees. `clear-notifications` drops the queue and the count. `#{notification_count}` includes the item currently on screen. The older separate notification region is gone; `notifications.size` still sizes the panel.

Every pane sees `MOCHIMUX_NOTIFY_SOCKET`, the absolute path of the notify Unix socket (mode `0600`) next to the client socket. Programs inside a pane write to that socket. The parser stores text; it does not execute payloads. See [docs/notify.md](docs/notify.md).

```bash
./mochimux notify -title Build ok
echo '{"title":"Build","body":"ok"}' | nc -U "$MOCHIMUX_NOTIFY_SOCKET"
```

### Notify socket protocol

Default paths:

```text
$XDG_RUNTIME_DIR/mochimux-<uid>/default    # clients
$XDG_RUNTIME_DIR/mochimux-<uid>/notify     # notifications
```

One connection may carry one message or several newline-delimited messages. The payload must be non-empty and at most 8 KiB. The server applies a 2 second read deadline.

JSON object (a trailing newline is optional when it is the only message):

```json
{"title":"Build","body":"ok"}
```

A line that is not a JSON object is a plain-text body with an empty title:

```bash
echo hello | nc -U "$MOCHIMUX_NOTIFY_SOCKET"
```

Empty objects and empty lines are rejected. Invalid JSON that starts with `{` is kept as plain text. With no arguments, `mochimux notify` reads one payload from stdin and writes it to the notify socket.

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

These override any inherited `MOCHIMUX_*` values. They are set on the pane process only, not on the client. Existing panes keep the environment they were born with. `break-pane` and `join-pane` move a live process and do not refresh its environment. A later `new-window`, `split-window`, or `new-session` gets the ids that are current at spawn.

```bash
echo "$MOCHIMUX $MOCHIMUX_PANE $MOCHIMUX_NOTIFY_SOCKET"
```

## Repository layout

| Path | Role |
| --- | --- |
| `cmd/mochimux` | Binary entry point |
| `internal/cli` | Argv parsing and subcommands |
| `internal/client` | Attach loop, Daifuku presenter, OSC 52 |
| `internal/server` | Sessions, ptys, dispatch, notify listener |
| `internal/config` | TOML load, validation, first-run file |
| `internal/protocol` | Client/server messages |
| `config.example.toml` | Documented config skeleton |
| `docs/config.md` | Config reference |
| `docs/notify.md` | Notify socket reference |
| `BUILD.md` | Build, stamp, and package notes |
| `CHANGELOG.md` | Notable changes by release |
| `AGENTS.md` | Changelog convention and build constraints |
| `packaging/` | Homebrew formula, Debian files, RPM spec, nFPM metadata |
| `scripts/package.sh` | Cross-build and package helper |
| `phases/` | Implementation phase notes |

## Not in this release

- Session resurrection after the server exits or crashes
- TCP or remote attach (flags are parsed and refused)
- Plugins or a scripting language beyond the TOML config and `source-file`
- Image, sixel, or kitty graphics passthrough (the client opens Daifuku with graphics disabled)
- Mouse-driven select, resize, or copy (the client does not enable Daifuku mouse tracking)
- A built-in file browser or other embedded apps
- Copy-mode search
- Pane resize other than zoom (`resize-pane -Z`)

## License

MochiMux is released under the [MIT License](LICENSE).

Direct and indirect module dependencies are permissively licensed:

| Module | License |
| --- | --- |
| `github.com/IMetZach/daifuku` | MIT |
| `github.com/BurntSushi/toml` | MIT |
| `github.com/creack/pty` | MIT |
| `github.com/rivo/uniseg` | MIT |
| `golang.org/x/sys` | BSD-3-Clause |
| `golang.org/x/term` | BSD-3-Clause |

Daifuku itself also requires `golang.org/x/image` (BSD-3-Clause) for its widgets package. MochiMux imports only the core Daifuku module.
