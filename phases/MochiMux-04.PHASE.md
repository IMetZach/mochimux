# MochiMux Phase 04 — TOML configuration and keybindings

**Phase:** 04 of 07  
**Depends on:** Phase 01 (CLI, paths), Phase 02 (command dispatcher), Phase 03 (status/borders read defaults from a config struct)  
**Authoritative sources:** `MochiMux-Design-Brief.md`, **`config.example.toml` (command list and default bindings)**  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku)

This phase makes the multiplexer configurable and discoverable. On first run MochiMux writes a default TOML file that lists **every** command, bound and unbound. The prefix is `C-a`. Default bindings match `config.example.toml`.

---

## Goal

1. Load TOML from the user config path, with sections `[global]`, `[session]`, `[window]`, `[pane]`, `[notifications]`, `[keybindings]`.
2. If no config exists, generate a complete default that documents every command.
3. Implement the keybinding table: prefix `C-a`, tmux-style command names, defaults exactly as in `config.example.toml`.
4. Wire prefix + key → command dispatcher from Phase 02/03. Unbound commands remain invocable from `command-prompt` and the CLI.
5. `list-keys` and `source-file` work.

Notification keys (`play-notifications`, etc.) are **listed** now and become live in Phase 05. Copy-mode keys are listed now and become live in Phase 06. The generated file must already mention them.

---

## Prerequisites / Dependencies

- `config.example.toml` at the repository root is the skeleton the generated file must match in structure, comments, defaults, and command inventory.
- Command dispatcher accepts tmux-style names and flag strings (`split-window -h`, `select-pane -L`, `resize-pane -Z`).
- TOML parser: prefer `github.com/BurntSushi/toml` (MIT) or another MIT/BSD/Apache/ISC library. Do not add a copyleft parser.

---

## Locked Decisions & Constraints

| Topic | Decision |
| --- | --- |
| Format | TOML |
| Sections | `[global]`, `[session]`, `[window]`, `[pane]`, `[notifications]`, `[keybindings]` |
| Default/generated config | Includes **every** command |
| Prefix | `C-a` |
| Default bindings | Mirror the most commonly used tmux keys; **the example file is the source of truth** |
| Command names | tmux-style |
| First-run | Generate a complete default config that documents every command |

`[notifications]` is loaded in this phase (mode, size, duration, optional `max_queue` and `format`) even though playback is Phase 05. Invalid values fail config load with a clear error; they do not silently fall back, except where this document says "unknown → default".

---

## Detailed Scope & Architecture

### Config path

Search order (first hit wins):

1. `-f <path>` if provided
2. `$MOCHIMUX_CONFIG` if set
3. `$XDG_CONFIG_HOME/mochimux/config.toml`
4. `$HOME/.config/mochimux/config.toml`

First run: if none of these files exist, create `$XDG_CONFIG_HOME/mochimux/config.toml` (or the `$HOME/.config/...` fallback), mode `0644`, directories `0755`. Write the generated default. Do not overwrite an existing file.

The generated file must be valid TOML and must list every command in the inventory below. Bound commands are uncommented assignments. Unbound commands are present as comments with an empty or suggested key, matching `config.example.toml`.

Ship `config.example.toml` in the repo as the documented skeleton. The generator may embed that file (`//go:embed`) so the example and the first-run output cannot drift. A test must fail if a command exists in the dispatcher but not in the generated file, or vice versa.

### Section reference

#### `[global]`

| Key | Default | Notes |
| --- | --- | --- |
| `prefix` | `"C-a"` | Prefix key. Syntax: `C-a`, `C-b`, `M-a`, `F1`, … |
| `status_position` | `"bottom"` | Locked default. v1 implements bottom. |
| `status_align` | `"right"` | Locked default. |
| `status_format` | `"#{time}  [#{notification_count}]"` | Phase 03 expander. |
| `pane_border` | `true` | |
| `pane_border_style` | `"single"` | |
| `history_limit` | `1000` | Consumed in Phase 06; store it now. |
| `copy_mode_keys` | `"vi"` | Consumed in Phase 06. |
| `clipboard_method` | `"osc52"` | v1 only legal value. |

#### `[notifications]`

| Key | Default | Notes |
| --- | --- | --- |
| `mode` | `"manual"` | `"auto"` or `"manual"` |
| `size` | `"medium"` | `small` 25%, `medium` 30%, `large` 50% of screen width |
| `duration` | `"5s"` | Go duration string |
| `max_queue` | `50` (commented in the example) | Oldest dropped when exceeded |
| `format` | `"#{title}: #{body}"` (commented) | Playback text |

#### `[session]`

| Key | Default |
| --- | --- |
| `default-command` | `""` (shell) |
| `default-shell` | `""` (`$SHELL`) |

#### `[window]`

| Key | Default |
| --- | --- |
| `automatic-rename` | `true` |

#### `[pane]`

| Key | Default |
| --- | --- |
| `remain-on-exit` | `false` |

#### `[keybindings]`

Keys are the second key of the prefix chord (after `C-a`), except where noted. Values are command strings, including flags, exactly as in the example:

```toml
"split-window -h" = "%"
"split-window -v" = "\""
"resize-pane -Z" = "z"
"select-pane -L" = "Left"
"select-pane -R" = "Right"
"select-pane -U" = "Up"
"select-pane -D" = "Down"
"select-pane -t :.+" = "o"
```

TOML quoted keys are required when the command contains spaces or flags.

### Complete command inventory

Every name below must appear in the generated config. "Default key" is the key **after** the prefix. Empty means unbound (commented in the example).

| Command | Default key | Phase that implements behavior |
| --- | --- | --- |
| `new-session` | *(unbound)* | 02 |
| `attach-session` | *(unbound)* | 01/02 |
| `detach-client` | `d` | 01/02 |
| `kill-session` | *(unbound)* | 02 |
| `rename-session` | *(unbound)* | 02 |
| `list-sessions` | *(unbound)* | 02 |
| `choose-tree` | `s` | 02/03 |
| `new-window` | `c` | 02 |
| `next-window` | `n` | 02 |
| `previous-window` | `p` | 02 |
| `kill-window` | `&` | 02 |
| `rename-window` | `,` *(unbound in example)* | 02 |
| `choose-window` | `w` | 02/03 |
| `last-window` | `l` *(unbound in example)* | 02 |
| `split-window -h` | `%` | 02 |
| `split-window -v` | `"` | 02 |
| `kill-pane` | `x` | 02 |
| `break-pane` | `!` *(unbound in example)* | 02 |
| `join-pane` | *(unbound)* | 02 |
| `resize-pane -Z` | `z` | 02 |
| `select-pane -L` | `Left` | 02 |
| `select-pane -R` | `Right` | 02 |
| `select-pane -U` | `Up` | 02 |
| `select-pane -D` | `Down` | 02 |
| `select-pane -t :.+` | `o` | 02 |
| `display-panes` | `q` *(unbound in example)* | 02/03 |
| `copy-mode` | `[` | 06 |
| `paste-buffer` | `]` | 06 |
| `list-buffers` | *(unbound)* | 06 |
| `play-notifications` | `N` *(unbound in example)* | 05 |
| `clear-notifications` | *(unbound)* | 05 |
| `list-notifications` | *(unbound)* | 05 |
| `command-prompt` | `:` | 04 |
| `list-keys` | `?` | 04 |
| `source-file` | *(unbound)* | 04 |
| `show-messages` | *(unbound)* | 04 |
| `clock-mode` | *(unbound)* | 04 |

If a command is listed in `config.example.toml` and not yet fully implemented, the binding still loads; invoking it returns a clear error until its phase lands. Do not drop it from the generated file.

`rename-window`, `last-window`, `break-pane`, `display-panes`, and `play-notifications` are commented in the example even though a suggested key is shown. **Match the example:** those stay commented/unbound in the generated default unless Zach later changes the example. The keys in the comments (`","`, `"l"`, `"!"`, `"q"`, `"N"`) are documentation of the tmux-like suggestion, not active bindings.

Active defaults (uncommented in `config.example.toml`):

```
prefix C-a
detach-client          d
choose-tree            s
new-window             c
next-window            n
previous-window        p
kill-window            &
choose-window          w
split-window -h        %
split-window -v        "
kill-pane              x
resize-pane -Z         z
select-pane -L         Left
select-pane -R         Right
select-pane -U         Up
select-pane -D         Down
select-pane -t :.+     o
copy-mode              [
paste-buffer           ]
command-prompt         :
list-keys              ?
```

### Key input state machine

```
Normal  --prefix-->  PrefixWait  --bound key-->  run command → Normal
                         │
                         └── unbound / Escape / timeout → Normal
Normal  --other key-->  active pane pty
```

- Prefix is not sent to the pane.
- `C-a C-a` should send a literal prefix to the pane (tmux `send-prefix` behavior). If `send-prefix` is not in the example inventory, still implement the double-prefix passthrough and mention it in `list-keys`.
- Arrow keys after prefix match `Left`/`Right`/`Up`/`Down`.
- `"` is the key for `split-window -v`.
- Copy mode (Phase 06) uses a separate table; those keys are **not** prefix chords. This phase only binds `copy-mode` and `paste-buffer`.

Key decoding uses Daifuku `KeyEvent` on the client; the client sends a structured key or the raw bytes. Prefer structured keys so `C-a` is unambiguous. The server owns the prefix state **per client** (one client sitting in prefix-wait must not steal another client's keys). Shared session state still applies once a command runs.

### `command-prompt`, `list-keys`, `source-file`, `show-messages`, `clock-mode`

- `command-prompt` (`C-a :`): status-line prompt (not a modal overlay). User types a command string; Enter runs it; Escape cancels. This is the discovery path for unbound commands.
- `list-keys` (`C-a ?`): show the current table (prefix chords and copy-mode keys once they exist). A full-screen view that any key dismisses is acceptable; it is not a notification pop-up.
- `source-file`: reload a TOML file into the running server (at least keybindings and global display options). Parse errors leave the previous config in place.
- `show-messages`: server message log, last N lines.
- `clock-mode`: optional; if unimplemented, keep it listed and return "not implemented". Prefer a simple full-pane clock dismissed by any key.

### Reload and validation

- Unknown section: warn or error; prefer error so typos are visible.
- Unknown key in a known section: error.
- Duplicate keybinding (two commands, same key): error at load.
- `clipboard_method` other than `osc52`: error in v1.
- `notifications.mode` other than `auto`/`manual`: error.
- `notifications.size` other than `small`/`medium`/`large`: error.
- `history_limit` < 0: error. `0` may mean "no scrollback" if Phase 06 supports it; otherwise reject 0 and require ≥ 1.

### Packages

```
internal/config/     # load, validate, defaults, first-run generate
internal/keys/       # parse "C-a", "Left", "%"; prefix state machine
internal/config/default.toml   # optional embed of config.example.toml
```

### Tests (minimum)

- First run in a temp `HOME`/`XDG_CONFIG_HOME` writes a file that parses and contains every inventory command.
- Generated defaults match the active bindings listed above.
- Round-trip: load `config.example.toml` from the repo root.
- Reject `prefix = "C-"` , duplicate `%`, `clipboard_method = "xclip"`, `mode = "popup"`.
- Prefix state machine table: `C-a d` → detach; `C-a %` → split-window -h; `C-a C-a` → literal; `x` without prefix → pane input.
- `source-file` with a bad file does not clobber the live table.
- Inventory test: dispatcher names ≡ generated config names.

---

## Explicit Non-Goals

- Implementing notification playback (Phase 05) or copy-mode vi keys (Phase 06). Load their config and bindings only.
- Per-session config files. Scope sections exist so later overrides are possible; v1 may apply `[session]`/`[window]`/`[pane]` as server-wide defaults.
- A scripting language, hooks beyond `source-file`, plugins.
- Changing the locked prefix default away from `C-a`.
- TCP, resurrection, graphics.

---

## Acceptance Criteria / Verification Plan

- [ ] Fresh user with no config: first `mochimux` creates a TOML file listing every command, bound and unbound, with comments in the spirit of `config.example.toml`.
- [ ] Loaded defaults: prefix `C-a`; `C-a d` detaches; `C-a c` new window; `C-a %` / `C-a "` split; `C-a` arrows select panes; `C-a z` zoom; `C-a [` / `]` copy/paste commands are bound (behavior may no-op until Phase 06 only if that phase is not merged — if Phase 04 is reviewed alone, the commands must at least be recognized).
- [ ] `[global]`, `[session]`, `[window]`, `[pane]`, `[notifications]`, `[keybindings]` all parse.
- [ ] `status_format`, borders, `history_limit`, notification mode/size/duration are stored on the server config object.
- [ ] `C-a :` runs an unbound command by name. `C-a ?` lists keys.
- [ ] Editing the config and `source-file` changes a binding without restarting the server.
- [ ] Repo `config.example.toml` loads without error.
- [ ] Standards: `go 1.27`, no `toolchain`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, permissive licenses.
