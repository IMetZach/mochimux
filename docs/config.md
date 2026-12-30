# Config reference

`config.example.toml` is the documented skeleton. The first run writes the same file to the config path when that file does not exist. A later start leaves an existing file alone.

Search order: `-f`, `$MOCHIMUX_CONFIG`, `$XDG_CONFIG_HOME/mochimux/config.toml`, `$HOME/.config/mochimux/config.toml`.

Reload with `source-file /path/to/config.toml` from the command prompt. Unknown sections and unknown keys are errors.

## `[global]`

| Key | Default | Notes |
| --- | --- | --- |
| `prefix` | `C-a` | Prefix key |
| `theme` | `tokyo-night` | `tokyo-night`, `tokyo-night-storm`, or `tokyo-night-light` |
| `status_position` | `bottom` | `top` or `bottom`. Moves the unified bar; pane layout gives up that row |
| `status_align` | `right` | Accepted for older configs; the unified bar uses a fixed layout |
| `status_format` | `#{time}  [#{notification_count}]` | Accepted for older configs. Also `#{session_name}`, `#{window_index}`, `#{window_name}`, `#{window_flags}`, `#{window_list}`, `#{pane_id}` |
| `status_windows` | `true` | Draw the session window list |
| `status_windows_position` | follows `status_position` | `top`, `bottom`, `left`, or `right` |
| `status_windows_max_width` | `24` | Positive integer; max columns when the list is on the left or right |
| `status_window_format` | `#{window_index}:#{window_name}#{window_flags}` | Inactive window entry |
| `status_window_current_format` | `#{window_index}:#{window_name}#{window_flags}` | Current window entry |
| `pane_border` | `true` | |
| `pane_border_style` | `single` | `single` or `none` |
| `history_limit` | `1000` | Must be at least 1 |
| `copy_mode_keys` | `vi` | Only `vi` is implemented |
| `clipboard_method` | `osc52` | Only `osc52` is implemented |

`#{time}` is local time in `15:04`. The unified status bar shows the session ID, the window list, `YYYY-MM-DD`, the hostname, and notifications. `#{window_flags}` is `*` for the current window and `-` for the last window. `#{window_list}` expands to the untruncated list; when `status_format` contains that token, the separate window list is omitted so the two do not duplicate. When `status_windows_position` matches `status_position`, the list sits after the session ID. The opposite horizontal edge draws its own full-width window-list row. `left` and `right` draw a sidebar capped by `status_windows_max_width`. Existing files without the new keys keep the default list on the status bar, bottom status row, single borders, and `tokyo-night`. `status_align` and `status_format` remain accepted so older files still load.

## `[notifications]`

| Key | Default |
| --- | --- |
| `mode` | `manual` (`auto` or `manual`) |
| `size` | `medium` (`small` 25%, `medium` 30%, `large` 50%). Caps the notification panel in the status section |
| `duration` | `5s` |
| `max_queue` | `50` |
| `format` | `#{title}: #{body}` |

## `[session]`

| Key | Default |
| --- | --- |
| `default-command` | empty (login/interactive shell) |
| `default-shell` | empty (`$SHELL`, otherwise `/bin/sh`) |

When `default-command` is set, the pane runs `default-shell -c default-command`. That process still receives the six `MOCHIMUX*` variables. `MOCHIMUX_PANE_PID` is the shell that owns the pty.

## `[window]`

| Key | Default |
| --- | --- |
| `automatic-rename` | `true` |

## `[pane]`

| Key | Default |
| --- | --- |
| `remain-on-exit` | `false` |

A dead pane is removed. v1 does not respawn it.

## `[keybindings]`

Every command is listed. A commented line is unbound. An active line maps a key, pressed after the prefix, to a command. Duplicate keys are rejected.

```toml
[keybindings]
detach-client = "d"
"split-window -h" = "%"
# play-notifications = "N"
```

The command strings are the same names the CLI sends (`split-window`, `new-window`, `select-pane`, `copy-mode`, and the rest of the inventory in `config.example.toml`).
