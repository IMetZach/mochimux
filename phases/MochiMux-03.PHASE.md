# MochiMux Phase 03 — Daifuku rendering, borders, and status line

**Phase:** 03 of 07  
**Depends on:** Phase 01 (protocol, thin client), Phase 02 (session/window/pane tree, multi-client sizing)  
**Authoritative sources:** `MochiMux-Design-Brief.md`, `config.example.toml`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku) — [API overview](https://github.com/IMetZach/daifuku/blob/main/docs/api.md), [getting started](https://github.com/IMetZach/daifuku/blob/main/docs/getting-started.md)

This is the first phase that makes MochiMux look like a multiplexer. The server owns the Daifuku context and planes. Every pane, border, and the status line is drawn with Daifuku. The client stays thin: it owns the real tty, forwards input, and presents frames the server produced.

---

## Goal

Replace the Phase 01 byte-forward display with a Daifuku compositor:

1. Server feeds each pane's pty output through a terminal emulator into a Daifuku plane.
2. Nested splits are laid out with **single-line borders, on by default**.
3. A **bottom** status line, **right-aligned**, default content **time + notification count**, driven by a **format string**.
4. Multi-client shared view from Phase 02 is painted for each attached client (same layout; letterbox if the client is larger than the session size).
5. No second TUI library. Daifuku is the only renderer.

---

## Prerequisites / Dependencies

- Phase 02 layout rectangles are correct, including a reserved status row.
- Daifuku module `github.com/IMetZach/daifuku` at a commit that provides `Screen`, planes, `SetCell`/`SetString`, `Flush`, and events. The library is under active development; pin a commit in `go.mod` and record it in the PR.
- Daifuku constraints that affect architecture:
  - **One `Screen` per process.** A server with several attached clients cannot `Open()` a real tty `Screen` per client inside the server process if Daifuku enforces a process-wide singleton. Design around that (see below).
  - `Open` needs an `*os.File` for input when using a real tty. Tests use `WithoutTTY`, `WithInput`, `WithOutput`, `WithSize`.
  - Planes: `Screen.NewPlane`, `Plane.NewPlane`, `Move`, `Resize`, `SetZ`, `SetBase`, `SetCell`, `SetString`, `Close`.
  - Do not import `github.com/IMetZach/daifuku/internal/...`.
  - Do not use Daifuku graphics (`PutImage`, Kitty/Sixel/iTerm2). Image/sixel/kitty passthrough is a v1 non-goal.
  - Widgets (`github.com/IMetZach/daifuku/widgets`) are optional. Prefer core planes for panes, borders, and the status line. A widget is allowed only if it does not pull a non-permissive license or cgo.

---

## Locked Decisions & Constraints

| Topic | Decision |
| --- | --- |
| Rendering | All drawing (panes, borders, status line, notification region) is done via Daifuku |
| Ownership | The server owns the layout **and** Daifuku planes |
| Client | Thin |
| Borders | On by default; style **single line** |
| Status position | Bottom |
| Status alignment | Right |
| Status default content | Time + notification count |
| Status format | Format string support for later expansion |
| Example format | `status_format = "#{time}  [#{notification_count}]"` |
| Example flags | `status_position = "bottom"`, `status_align = "right"`, `pane_border = true`, `pane_border_style = "single"` |

Notification **region** drawing is specified in Phase 05. This phase must leave a hook: the status line already evaluates `#{notification_count}` (zero until Phase 05) and the compositor must be able to reserve a right-side region adjacent to or part of the status line without covering panes with a modal.

v1 non-goals: no image/sixel/kitty graphics passthrough. Pane programs that emit those sequences are ignored or stripped; they are not forwarded to the client tty.

---

## Detailed Scope & Architecture

### Who opens Daifuku

The brief is explicit: the server owns the Daifuku context and planes. The client has the tty. Reconcile those facts as follows.

**Server (authoritative compositor)**

- Maintains the plane tree: root, status plane, border plane, one plane per pane, later a notification plane.
- Runs a terminal emulator per pane (see below) and writes cells into that pane's plane.
- Composites to a cell grid at the **session size** (Phase 02 minimum of attached clients).
- Sends each client a frame (full grid on attach/resize, then cell diffs).

Because Daifuku allows one `Screen` per process, the server must **not** call `daifuku.Open()` on a real user tty (it has none, and a second attach would fight the singleton). Use Daifuku as the cell/plane engine in off-tty mode:

- `daifuku.Open(daifuku.WithoutTTY, daifuku.WithSize(cols, rows), daifuku.WithInput(...), daifuku.WithOutput(...))` writing to an in-memory sink, **or**
- If the current Daifuku revision cannot composite without a process-wide tty `Screen`, keep an equivalent plane/cell model on the server that uses Daifuku types (`Style`, plane geometry) and document the gap. Prefer actually calling Daifuku. If a library limitation blocks off-tty compositing, fix or wrap it rather than switching to another TUI.

**Client (thin presenter)**

- Owns the real terminal: raw mode, alternate screen, restore on exit.
- May open `daifuku.Open()` on the client tty **only** to blit the server's cell grid and to read `Events` (keys, resize, paste, signals). It does not create pane planes or compute layout.
- Alternative that also satisfies "thin client": server `Flush` produces bytes for a known profile and the client writes those bytes. That path is fragile with multi-client and differing `TERM`s. Prefer cell-grid frames so each client can apply its own Daifuku profile when blitting.

Pick one presenter strategy, document it in code comments, and keep the protocol carrying frames rather than raw pty bytes (raw pty bytes may remain as a debug channel, not the attach path).

### Pane emulator

Each pane needs a virtual terminal that understands enough of xterm to run a shell, vim, and similar:

- Printable text, UTF-8, wide characters (use the same column-width rules Daifuku uses: Unicode width, not C `wcwidth`).
- Cursor motion, CR/LF, backspace, tab, scroll within the pane.
- SGR: bold, dim, italic, underline, reverse, 16/256/truecolor as Daifuku `Style` can represent.
- Alternate screen (`?1049`) so full-screen apps work inside a pane.
- OSC 0/2 title → pane title / `automatic-rename`.
- Ignore or strip: sixel, kitty graphics, iTerm2 images.

Implement the emulator in `internal/vt` (or similar). Do not shell out to another multiplexer. A small in-tree emulator is expected; keep it tested with fixture byte streams.

Pty reader loop (server):

```
pty master → vt.Feed(bytes) → mark pane dirty → compositor redraw → frame to clients
```

Client `Input` bytes go to the active pane's pty master, except prefix/command handling (Phase 04). Until Phase 04, a documented debug chord may still detach.

### Plane tree

Suggested stacking (low to high Z):

1. Root / background
2. Pane content planes (one per visible pane)
3. Border plane (single-line box drawing)
4. Status plane (one row at the bottom)
5. Notification plane (Phase 05; create it now, leave it empty)

Pane plane size equals the pane content rectangle from Phase 02 (inside borders). On layout change: `Move`/`Resize` existing planes; `Close` planes for killed panes; `NewPlane` for new ones.

Active pane: park the hardware cursor on the client at the active pane's cursor, translated into client coordinates. Inactive panes do not show a cursor. `HideCursor` when the active pane hides it.

### Borders

- Default: on, single line.
- Glyphs: `│ ─ ┌ ┐ └ ┘ ├ ┤ ┬ ┴ ┼` (U+2502, U+2500, …). No double-line, rounded, or heavy styles in v1 unless `pane_border_style` is later extended; unknown styles fall back to `single`.
- `pane_border = false`: panes abut with no divider; layout gives the freed cells to pane content.
- Draw borders on the border plane with Daifuku `SetCell`/`SetString`, not by writing Unicode to the tty yourself.
- Active pane may use a distinct border style (bold or a different fg) so the user can see focus. Keep it subtle; do not add a second border line.

### Status line

- One row at the **bottom** of each client's screen (`status_position = "bottom"`). Other positions are out of scope for v1; reject unknown values or ignore them and stay at the bottom.
- Content is produced by expanding `status_format`. Default: `#{time}  [#{notification_count}]`.
- Alignment **right** (`status_align = "right"`): the expanded string is placed so it ends at the right edge (minus one cell of padding if that matches the rest of the UI). Left/center may be parsed later; v1 default and required behavior is right.
- `#{time}`: local time, default `15:04` or `15:04:05` — pick one, document it, update at least once per second while a client is attached.
- `#{notification_count}`: integer queue length (Phase 05). Until then, `0`.
- Also implement at least: `#{session_name}`, `#{window_index}`, `#{window_name}`, `#{pane_id}` so the format string is actually useful. Unknown `#{...}` tokens expand to empty or stay literal; document which.
- The status line is drawn with Daifuku on the status plane. It is not a pane and has no pty.

Format expansion lives in `internal/status` and is unit-tested without a terminal.

### Resize and multi-client paint

- Client `ResizeEvent` → protocol `Resize` → server recomputes session size → layout → pty `TIOCSWINSZ` → plane resize → full frame.
- Client larger than session size: draw the session grid at the origin; fill the remainder with a blank or dotted cell; status line still occupies the client's bottom row, right-aligned to the **client** width (so the clock stays in the corner). Document this.
- Client smaller than the last session size cannot happen if session size is the minimum; if a race occurs, clip.

### Frame protocol

Add messages (names flexible):

| Message | Direction | Purpose |
| --- | --- | --- |
| `FrameFull` | S→C | Size + cells (rune, width, style) |
| `FrameDiff` | S→C | Changed cells only |
| `Cursor` | S→C | Position + visibility |

Styles must round-trip Daifuku attributes the emulator produced. Cap frame size; a full 500×200 grid must still fit under the Phase 01 payload cap or the cap must be raised with a comment.

### Tests (minimum)

- VT fixtures: `hello\r\n`, SGR red, cursor home, alternate screen enter/leave, wide CJK occupying two columns.
- Border geometry: two panes side by side produce a vertical `│` column; stacked panes produce a horizontal `─` row; junctions use the correct `┼`/`┬` glyph.
- `pane_border = false` removes the divider and grows content.
- Status format: default string contains the time and `[0]`; right alignment puts the last character at `width-1` or `width-2`.
- Compositor: with `WithoutTTY`, a 80×24 screen, two panes, borders on, status on — snapshot cell text for a few rows (golden test).
- Client restore: attaching and detaching leaves the outer tty usable (pty-based integration test, skip if no `/dev/ptmx`).

---

## Explicit Non-Goals

- Loading `status_format` from disk (Phase 04). Hard-code the example defaults in this phase; read them from a struct that Phase 04 will fill.
- Keybindings (Phase 04).
- Playing notifications in the status region (Phase 05). Count may stay 0.
- Scrollback viewport (Phase 06). The emulator shows the live screen only.
- Mouse-driven resize/select. Daifuku mouse is opt-in; v1 does not require mouse.
- Graphics passthrough, plugins, TCP attach, session resurrection.

---

## Acceptance Criteria / Verification Plan

- [ ] Attaching shows each pane's shell through Daifuku planes, not a raw byte dump.
- [ ] Splits show **single-line** borders by default. Turning borders off is possible via the in-memory config struct.
- [ ] Status line is at the bottom, right-aligned, default `#{time}  [#{notification_count}]`.
- [ ] Changing the format string (in-memory) changes the status text. Unknown tokens do not crash.
- [ ] Server owns plane create/resize/close. Client does not compute splits.
- [ ] Two clients of different sizes share the view; the smaller size wins; the larger client letterboxes; both status lines show the same time/count.
- [ ] Detach restores the client tty. Reattach redraws a full frame.
- [ ] No imports of ncurses/tcell/bubbletea/termbox. No Daifuku `internal/` imports. No graphics APIs.
- [ ] `go 1.27`, no `toolchain`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, permissive licenses, Daifuku is the renderer.
- [ ] Golden or snapshot tests cover borders + status without a real terminal (`WithoutTTY`).
