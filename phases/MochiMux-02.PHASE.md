# MochiMux Phase 02 — Session, window, and pane model

**Phase:** 02 of 07  
**Depends on:** Phase 01 (binary, protocol, Unix transport, pty spawn, attach/detach)  
**Authoritative sources:** `MochiMux-Design-Brief.md`, `config.example.toml`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku)

Phase 01 proved a single pty behind a detachable client. This phase introduces the real multiplexer data model: sessions, windows, panes with tmux-style IDs, a nested split tree, and multi-client shared view with tmux-style sizing. Drawing that tree with Daifuku is Phase 03; this phase must compute geometry and keep ptys in sync so Phase 03 only has to paint.

---

## Goal

The server owns a tree:

```
Server
 └── Session          (name, current window, attached clients)
      └── Window      (index, name, layout tree, active pane, zoom)
           └── Layout (leaf pane | horizontal split | vertical split)
                └── Pane  (id %N, pty, size, title)
```

Users (via protocol commands; default keys arrive in Phase 04) can create windows, split panes, select panes, kill panes/windows/sessions, and attach more than one client to the same session. All attached clients see the same current window and the same pane contents. Differing client sizes are handled the usual tmux way.

---

## Prerequisites / Dependencies

- Phase 01 acceptance criteria still pass.
- Protocol framing and `Command` messages exist. This phase adds commands and layout/state messages; it does not change the length-prefix framing.
- Pty spawn accepts an initial size and a later `Resize`.

---

## Locked Decisions & Constraints

| Topic | Decision |
| --- | --- |
| Pane IDs | tmux-style `%0`, `%1`, `%2`, … |
| Layout | Tree of windows and nested splits (horizontal/vertical) |
| Multi-client | Classic shared view; handle differing client sizes in the usual tmux way |
| Command names | tmux-style: `new-window`, `split-window`, `select-pane`, `kill-pane`, etc. |
| Server owns | Sessions, ptys, layout (Daifuku planes join this list in Phase 03) |
| Client | Thin. Does not compute layout. |
| Config scopes (later) | `[session]`, `[window]`, `[pane]` exist in the example config; honor their defaults when those options are implemented |

From `config.example.toml`, these commands belong to the session/window/pane surface and must exist as server commands by the end of this phase (bindings may still be unbound until Phase 04):

**Session:** `new-session`, `attach-session`, `detach-client`, `kill-session`, `rename-session`, `list-sessions`, `choose-tree`  
**Window:** `new-window`, `next-window`, `previous-window`, `kill-window`, `rename-window`, `choose-window`, `last-window`  
**Pane:** `split-window -h`, `split-window -v`, `kill-pane`, `break-pane`, `join-pane`, `resize-pane -Z`, `select-pane -L/-R/-U/-D`, `select-pane -t :.+`, `display-panes`

`choose-tree`, `choose-window`, and `display-panes` need a UI. If Phase 03 is not done, implement the command as a server operation that returns a structured list, and finish the on-screen chooser in Phase 03 or 04. Do not invent a pop-up/modal style that Phase 05 forbids for notifications; a full-screen chooser that replaces the pane view (tmux-style) is acceptable.

Scope defaults from the example config (apply when the option is implemented; full TOML loading is Phase 04):

- `[session] default-command`, `default-shell` — empty means `$SHELL` / login shell.
- `[window] automatic-rename` — default `true` (rename from the active pane's foreground command or title).
- `[pane] remain-on-exit` — default `false` (pane closes when its child exits).

---

## Detailed Scope & Architecture

### Packages

```
internal/session/     # Server, Session, Window, Pane, IDs
internal/layout/      # split tree, geometry, min size, zoom
internal/server/      # command dispatch against the model
internal/protocol/    # new messages: Layout, PaneOutput routing, Command args
```

Keep layout math free of I/O so it can be table-tested.

### Identifiers

| Object | ID / name | Rules |
| --- | --- | --- |
| Session | string name; default `"0"`, `"1"`, … | Unique per server. `rename-session` changes the name. |
| Window | integer index `0`, `1`, … plus optional name | Index is per session. Killing a window does not renumber unless you document tmux-like `renumber-windows`; prefer stable indices for v1 and document the choice. |
| Pane | `%0`, `%1`, `%2`, … | Allocated from a **server-global** counter starting at 0. IDs are never reused for the life of the server. Format is exactly `%` followed by decimal digits, no padding. |

`MOCHIMUX_PANE` in Phase 07 is this `%N` string.

Targets in commands follow tmux where practical: `-t %3`, `-t session:window.pane`. Phase 02 must parse pane IDs and the current-pane default (`:.` / omitted `-t`). Full tmux target grammar can be a documented subset.

### Pane

```go
type PaneID uint32 // rendered as %0, %1, …

type Pane struct {
    ID     PaneID
    PTY    ptyx.Pty
    Cols   int
    Rows   int
    Title  string
    Dead   bool // child exited; only kept if remain-on-exit
}
```

- One pty per pane. Creating a pane spawns a shell (or `default-command` when set).
- Killing a pane closes the pty and removes the leaf from the layout tree. If it was the last pane in the window, the window closes. If it was the last window in the session, the session closes. If it was the last session, the server may stay up with zero sessions (tmux does) or exit; pick one, document it, and make `kill-server` still work.
- `remain-on-exit false`: child exit is treated as `kill-pane`.
- Active pane receives client input. Inactive panes still run and their output is retained for Phase 03/06.

### Window and split tree

```go
type SplitDir int

const (
    SplitHorizontal SplitDir = iota // tmux split-window -h: panes side by side
    SplitVertical                   // tmux split-window -v: panes stacked
)

type Node struct {
    Pane  *Pane   // leaf if non-nil
    Dir   SplitDir
    A, B  *Node   // children when Pane == nil
    Ratio float64 // share of A; default 0.5
}
```

**tmux flag meaning (do not invert):**

- `split-window -h` (default key `%`): split **horizontally**, left/right, vertical divider.
- `split-window -v` (default key `"`): split **vertically**, top/bottom, horizontal divider.

Splits are nested: splitting the right pane of a horizontal split produces a tree, not a flat grid. Geometry:

- Input: window content size in cells (client size minus status line and, once Phase 03 lands, borders).
- Output: each leaf gets a rectangle `(x, y, w, h)` and each internal edge gets a 1-cell border slot when borders are on.
- Minimum pane size: 1×1 content, or 2×2 if that avoids degenerate ptys. A split that cannot satisfy the minimum fails with a command error; it does not create a zero-size pane.
- After any layout change, call `Resize` on every affected pty with the **content** size (inside borders).

`resize-pane -Z` toggles zoom: the active pane occupies the whole window content area; other panes keep running at their last size or at a documented zoom size. Unzoom restores the tree geometry.

`select-pane -L/-R/-U/-D` moves to the nearest pane in that direction. `select-pane -t :.+` cycles panes in layout order (left-to-right, top-to-bottom, or tree order — document which).

`break-pane` moves the active pane into a new window. `join-pane` is listed unbound in the example config; implement a minimal form (`join-pane -s %N` splits the current window and attaches that pane) or stub it with a clear "not implemented" error **and** keep it in the command table so Phase 04 can list it. Prefer implementing it.

### Session and windows

- A session has an ordered list of windows and a current window index.
- `new-window` appends a window with one pane and selects it.
- `next-window` / `previous-window` wrap around.
- `last-window` toggles to the previously current window.
- `rename-window` sets a manual name and disables automatic rename for that window until the name is cleared (tmux-like).
- `kill-window` kills every pane in the window.
- `choose-window` / `choose-tree` select among windows/sessions.

`detach-client` detaches the requesting client only. Other clients stay attached. `kill-session` detaches everyone and destroys ptys.

### Multi-client shared view and sizing

Classic tmux behavior:

- All clients attached to a session share one current window, one active pane, and one layout. A split done by client A is immediately visible to client B.
- Input from any attached client goes to the session's active pane (v1: no per-client active pane). Document this.
- **Size:** the session's window size is the minimum width and minimum height among attached clients (after subtracting each client's status-line row, once the status line exists). A larger client shows the shared window in the top-left (or centered — pick one and document it; tmux uses the top-left) and leaves the unused cells blank or dotted.
- When the smallest client detaches, recompute the size and resize panes.
- A client that attaches with a size sends `Resize`; the server recomputes.
- Zero attached clients: keep the last size; ptys keep running. Do not shrink to 0×0.

Protocol additions:

| Message | Direction | Purpose |
| --- | --- | --- |
| `Layout` | S→C | Current window tree, pane IDs, rectangles, active pane, zoom flag, session size |
| `ClientSize` | C→S | May be the existing `Resize` |
| `SessionList` | S→C | Reply to `list-sessions` |

Until Phase 03, clients may still dump the active pane's bytes; they must already apply `Layout` sizes to… nothing visible is fine, but the server must resize ptys correctly. Add a debug command or test hook that prints the layout tree.

### Command dispatch

Every command is a named server operation with parsed flags, not a keybinding. Phase 04 maps keys to these names. CLI subcommands (`mochimux split-window -h`, `mochimux list-sessions`) should invoke the same dispatcher over the socket so the command table has one implementation.

Suggested dispatcher signature:

```go
type Command struct {
    Name string   // "split-window"
    Args []string // "-h", "-t", "%1"
}

func (srv *Server) Run(client *Client, cmd Command) error
```

Unknown commands return an error to that client only.

### Tests (minimum)

- Pane ID allocator: first pane `%0`, next `%1`, kill `%0`, next is `%2` (no reuse).
- Parse/format `%0`, `%12`; reject `%`, `0`, `%x`.
- Layout: single pane fills the window; `-h` then `-v` nest; rectangles do not overlap; widths/heights sum with border slots; minimum-size split fails cleanly.
- Zoom on/off restores previous rectangles.
- `select-pane` directional cases on a 2×2 nest.
- Two clients of sizes 80×24 and 100×40: session size becomes 80×24 (minus status if already reserved). Detach the 80×24 client: size grows to 100×40.
- Kill last pane closes window; kill last window closes session.
- `remain-on-exit` false: child exit removes the pane.

---

## Explicit Non-Goals

- Daifuku planes, borders, status line (Phase 03). Geometry must still reserve a status row if that avoids a Phase 03 resize bug; document the reservation.
- TOML loading and default keybindings (Phase 04). Commands are invoked by name.
- Notifications (Phase 05).
- Scrollback, copy mode, paste buffers (Phase 06). Pane output may be discarded or held in a small ring; do not build the 1000-line history yet unless it falls out of the pty reader for free.
- Full `MOCHIMUX_*` environment (Phase 07). Spawn may already pass a placeholder env slice.
- Per-client independent window selection (not in the brief; shared view is locked).
- Session resurrection, TCP attach, plugins, graphics, scripting.

---

## Acceptance Criteria / Verification Plan

- [ ] Creating a session yields pane `%0`. Each new pane gets the next `%N`. IDs survive detach/reattach and are not reused after kill.
- [ ] `split-window -h` and `split-window -v` match tmux orientation and nest.
- [ ] `select-pane` arrows and cycle change the active pane; input follows the active pane.
- [ ] `new-window`, `next-window`, `previous-window`, `last-window`, `kill-window`, `rename-window` work.
- [ ] `kill-pane`, `kill-session`, `rename-session`, `list-sessions`, `detach-client` work.
- [ ] `resize-pane -Z` zooms and unzooms.
- [ ] Two clients attached to one session see the same splits and the same active pane. Closing a pane on one client is visible to the other.
- [ ] Differing client sizes: session uses the minimum; ptys receive that content size; enlarging after the small client detaches works.
- [ ] Layout unit tests cover nesting, zoom, and min-size failure without a terminal.
- [ ] Phase 01 detach/reattach still works with the new model.
- [ ] `go 1.27`, no `toolchain` line, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, permissive licenses.
