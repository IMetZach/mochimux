# MochiMux Phase 06 — Scrollback, vi copy mode, paste buffers, OSC 52

**Phase:** 06 of 07  
**Depends on:** Phase 02 (panes), Phase 03 (emulator + Daifuku paint), Phase 04 (`history_limit`, `copy_mode_keys`, `clipboard_method`, bindings `copy-mode` `[` and `paste-buffer` `]`)  
**Authoritative sources:** `MochiMux-Design-Brief.md`, `config.example.toml`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku)

Each pane keeps server-side history. The user enters copy mode with vi keys, yanks into a paste buffer, pastes into the active pane, and copies to the outer terminal clipboard through OSC 52 only.

---

## Goal

1. Server-side scrollback, default **1000 lines per pane** (`history_limit = 1000`).
2. `copy-mode` (`C-a [` by default) shows history in the pane with **vi keys**.
3. Yank stores text in a paste buffer; `paste-buffer` (`C-a ]`) writes that buffer to the active pane's pty.
4. `list-buffers` lists buffers (unbound by default).
5. Clipboard method **OSC 52 only** in v1 (`clipboard_method = "osc52"`).
6. History and buffers live on the server and survive detach.

---

## Prerequisites / Dependencies

- Pane emulator from Phase 03 can expose the live grid **and** lines that scrolled off the top.
- Config fields from Phase 04 are loaded: `history_limit`, `copy_mode_keys`, `clipboard_method`.
- Prefix bindings for `copy-mode` and `paste-buffer` are active.

---

## Locked Decisions & Constraints

| Topic | Decision |
| --- | --- |
| History limit | 1000 lines per pane, server-side |
| Copy mode keys | vi |
| Clipboard (v1) | OSC 52 only |
| Example | `history_limit = 1000`, `copy_mode_keys = "vi"`, `clipboard_method = "osc52"` |
| Rendering | Copy-mode view is drawn with Daifuku on the pane plane (or a plane stacked on it). No second renderer. |

`copy_mode_keys` other than `vi` is rejected in v1 (emacs copy mode is out of scope).  
`clipboard_method` other than `osc52` is rejected in v1 (no `xclip`, `wl-copy`, `pbcopy`, or tmux `set-clipboard` helpers).

---

## Detailed Scope & Architecture

### Scrollback storage

```go
type History struct {
    Limit int          // default 1000
    Lines []HistoryLine
}

type HistoryLine struct {
    Cells []Cell       // enough to repaint with styles
    Wrapped bool       // soft wrap vs hard newline
}
```

- When the emulator scrolls the live screen up, the line that leaves the top is appended to history.
- When `len(Lines) > Limit`, drop from the front.
- Alternate-screen applications (full-screen vim, less): do **not** append alternate-screen lines to history (tmux behavior). The primary screen history remains available when the app exits.
- Resize: reflow is optional in v1. Acceptable approach: keep history lines at the width they were captured; when viewing, clip or wrap to the current pane width. Document the choice. Live screen resize still follows Phase 02/03.
- History is per pane, owned by the server, not the client. Detach does not clear it. Killing the pane frees it.
- `history_limit` applies per pane. Changing it via `source-file` trims immediately if the new limit is smaller.

Memory: 1000 lines × pane width × cell size is acceptable. Do not store unbounded history.

### Entering and leaving copy mode

- `copy-mode` puts **that client** into copy mode for the session's active pane. Other attached clients may stay in live view or also enter copy mode — document one behavior. Prefer **per-client** copy mode so one user can scroll history while another types. The pane pty keeps running either way.
- The pane plane shows a viewport into history + live screen. A one-line indicator on the pane (or status line) shows copy-mode and the scroll position. Not a modal dialog.
- `q` or `Escape` leaves copy mode and returns to the live screen.
- New pty output while in copy mode does not yank the viewport to the bottom unless the user is already at the bottom (document; prefer "stay put" so reading history is stable). The live screen still updates underneath.

### Vi key set (minimum)

Implement at least this set. Extra vi motions are welcome if tested.

| Key | Action |
| --- | --- |
| `h` `j` `k` `l` | Move cursor left / down / up / right |
| `w` `b` | Next / previous word |
| `0` `$` | Start / end of line |
| `g` | Top of history |
| `G` | Bottom (live) |
| `C-u` `C-d` | Half page up / down |
| `C-b` `C-f` | Page up / down |
| `v` | Start/stop character selection |
| `V` | Start/stop line selection |
| `y` | Yank selection into the paste buffer and OSC 52; leave copy mode or stay — document; prefer leave, like tmux |
| `q` `Escape` | Leave copy mode |
| `/` `?` | Optional search; if omitted, document as later |

Selection is visible (reverse video via Daifuku `Style`). Yank without a selection copies the current line or is a no-op; pick one and document it.

Copy-mode keys are **not** prefix chords. While a client is in copy mode, keys do not go to the pty and do not trigger prefix commands, except a documented escape hatch (`q`).

### Paste buffers

- One default buffer plus a small stack (for example last 10 yanks). `paste-buffer` pastes the top.
- Paste writes the buffer bytes to the **active pane** pty, as if typed. If the pane has bracketed paste enabled, wrap with `CSI 200 ~` / `CSI 201 ~`.
- `list-buffers` shows index, size, and a preview. Unbound by default; reachable from `command-prompt`.
- Buffers are server-side and survive detach. They do not survive server restart.

### OSC 52 clipboard

On yank (and optionally on an explicit copy command):

1. Store the text in the paste buffer (always).
2. Ask each attached client (or the client that yanked) to write OSC 52 to its **outer** tty:

```
ESC ] 52 ; c ; <base64> BEL
```

or ST (`ESC \`) terminator. Support both BEL and ST on the read path if a pane application emits OSC 52; for the outer terminal, BEL is widely accepted. Cap payload size (for example 100 KiB of raw text) and skip OSC 52 if over the cap; still keep the paste buffer.

- The **client** writes OSC 52, because the client owns the outer tty. The server sends a `Clipboard` protocol message with the payload.
- Do not invoke external clipboard tools.
- If the outer terminal ignores OSC 52, paste-buffer still works inside MochiMux.
- Pane applications that emit OSC 52: either honor it (write through to the client) or ignore it. Prefer honor-with-the-same-cap so vim/tmux-like apps can copy out. Document the choice.

### Protocol additions

| Message | Direction | Purpose |
| --- | --- |
| `CopyMode` | S→C | Client should treat keys as copy-mode (if key handling is client-side) **or** server just paints the viewport |
| `Clipboard` | S→C | OSC 52 payload for the client to emit |
| `History` | optional | Not required if the server paints the viewport into frames |

Prefer server-side copy-mode state and server-painted frames so the thin client stays thin.

### Rendering

- Viewport lines come from history + live grid, drawn onto the pane's Daifuku plane.
- Cursor in copy mode is the copy cursor, not the pty cursor.
- Borders and status line stay visible. Status may show a `copy` flag.

### Tests (minimum)

- Feed 1200 newline-terminated lines into a pane with `history_limit = 1000`: history length is 1000; oldest 200 are gone.
- Alternate screen scroll does not grow history.
- Copy mode: `k` moves up into history; `G` returns to the bottom; `q` exits.
- `v` + motion + `y` fills the paste buffer with the selected text.
- `paste-buffer` writes those bytes to a fake pty.
- OSC 52 encoder: known string → expected base64 frame; oversize payload skipped.
- `clipboard_method = "osc52"` accepted; `"xclip"` rejected at config load (Phase 04 test can live here too).
- Detach/reattach: history length unchanged.
- Killing a pane drops its history.

---

## Explicit Non-Goals

- Emacs copy-mode keys.
- System clipboard tools other than OSC 52.
- Searching the entire session, `grep` UI, or a file browser.
- Persisting history to disk / resurrection.
- Mouse selection (optional later; Daifuku mouse stays opt-in and is not required).
- Changing the default 1000-line limit.
- Graphics in history.

---

## Acceptance Criteria / Verification Plan

- [ ] Default history is 1000 lines per pane; `history_limit` is honored.
- [ ] `C-a [` enters copy mode; vi keys move through history; `q` leaves.
- [ ] Yank fills a paste buffer; `C-a ]` pastes into the active pane.
- [ ] Yank also triggers OSC 52 on the client tty. No `xclip`/`pbcopy`/`wl-copy` is executed.
- [ ] `list-buffers` works from the command prompt.
- [ ] History and buffers survive detach.
- [ ] Copy-mode UI is drawn with Daifuku; no modal overlay.
- [ ] `copy_mode_keys = "vi"` is the only accepted value in v1.
- [ ] Standards: `go 1.27`, no `toolchain`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, permissive licenses, Daifuku rendering.
