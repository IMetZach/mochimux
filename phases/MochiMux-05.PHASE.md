# MochiMux Phase 05 — Notification system

**Phase:** 05 of 07  
**Depends on:** Phase 03 (status line, Daifuku planes, `#{notification_count}`), Phase 04 (`[notifications]` config, command table, `command-prompt`)  
**Authoritative sources:** `MochiMux-Design-Brief.md`, `config.example.toml`  
**Library:** [Daifuku](https://github.com/IMetZach/daifuku)

MochiMux-specific notifications: a small dedicated region, a server-side queue that survives detach, auto or manual playback, and discovery through `MOCHIMUX_NOTIFY_SOCKET`. No pop-ups and no modal overlays. Daifuku only draws; the queue and playback policy live in the multiplexer.

---

## Goal

1. Listen on a Unix socket whose path is exported to panes as `MOCHIMUX_NOTIFY_SOCKET`.
2. Accept notification messages from programs inside (or outside) panes and enqueue them on the server.
3. Show the queue length on the status line (`#{notification_count}`).
4. Play notifications in a width-limited region: `small` 25%, `medium` 30%, `large` 50% of screen width.
5. Honor `mode = "auto"` (play as they arrive) and `mode = "manual"` (count only until the user runs `play-notifications`).
6. Honor configurable `duration` (example default `5s`).
7. Implement `play-notifications`, `clear-notifications`, `list-notifications`.
8. Queue survives client detach and reattach. It does not survive server restart (no resurrection).

---

## Prerequisites / Dependencies

- Status line format expander already understands `#{notification_count}`.
- Phase 04 loads:

```toml
[notifications]
mode = "manual"
size = "medium"
duration = "5s"
# max_queue = 50
# format = "#{title}: #{body}"
```

- Command inventory already lists `play-notifications`, `clear-notifications`, `list-notifications`. The example leaves all three **unbound**; users invoke them from `command-prompt` or by adding a binding. Do not silently bind `N` unless the example changes — the example comments `# play-notifications = "N"`.
- Pane spawn accepts an environment slice (Phase 01). Full `MOCHIMUX_*` set is Phase 07, but **`MOCHIMUX_NOTIFY_SOCKET` must be injected in this phase** so apps can discover the socket. Phase 07 re-checks the complete set.

---

## Locked Decisions & Constraints

| Topic | Decision |
| --- | --- |
| Region | Small dedicated region, part of or adjacent to the status line |
| Mode `auto` | Scroll/play notifications as they arrive |
| Mode `manual` | Show count only; user explicitly plays them via keybinding/command |
| Size `small` | 25% of screen width |
| Size `medium` | 30% of screen width |
| Size `large` | 50% of screen width |
| Duration | Configurable |
| Queue | Server-side; survives detach |
| UI | **No pop-ups or modal overlays** |
| Discovery | Apps write to the socket path exposed via `MOCHIMUX_NOTIFY_SOCKET` |
| Rendering | Daifuku draws the region. Queue/policy are not Daifuku's job. A generic marquee helper in Daifuku is optional and later; do not block on it. |

Default mode in `config.example.toml` is **`manual`**. Default size is **`medium`**. Default duration is **`5s`**.

---

## Detailed Scope & Architecture

### Notify socket

- Path: alongside the client socket, e.g. `$XDG_RUNTIME_DIR/mochimux-<uid>/notify` or `/tmp/mochimux-<uid>/notify`. Mode `0600`, directory `0700`.
- One notify socket per server (not per pane). Every pane gets the same `MOCHIMUX_NOTIFY_SOCKET` value.
- Protocol on this socket is **not** the client attach protocol. Keep it simple so a shell script can use it:

```
# one notification per connection, or newline-delimited JSON
{"title":"Build","body":"ok"}
```

Also accept a single line of plain text as `body` with an empty title, so `echo hello | nc -U "$MOCHIMUX_NOTIFY_SOCKET"` works. Document the exact wire format in README during Phase 07; implement it here.

- Reject empty payloads and payloads over a fixed cap (for example 8 KiB). Do not execute notification text.
- The notify listener is independent of attached clients. A detached session still accepts notifications and increments the queue.

Optional helper binary is **not** required. Document `mochimux notify` as a CLI that writes one message to the socket if that is easier for users; the socket remains the integration surface.

### Queue

```go
type Notification struct {
    ID        uint64
    Title     string
    Body      string
    CreatedAt time.Time
}

type Queue struct {
    items []Notification // newest at tail or head; document order
    max   int            // default 50 if unset
}
```

- FIFO playback: oldest unplayed first, unless you document newest-first and stick to it. Prefer oldest-first so nothing starves.
- When `len > max_queue`, drop the oldest and continue. Dropped items disappear from the count.
- `clear-notifications` empties the queue and stops playback.
- `list-notifications` returns the queued items as text to the requesting client (status-line message or a non-modal full-screen list dismissed by a key — not a pop-up dialog).
- Count is `len(queue)` including items waiting and, if you keep the currently playing item in the queue until it finishes, that item too. Document whether the playing item is included; status `#{notification_count}` must be stable and tested.
- Detach: queue unchanged. Reattach: count reappears on the status line. Manual mode does not auto-play on attach.
- Server exit: queue is gone.

### Playback and region

The region is part of or adjacent to the bottom status line. It must not cover pane content with a floating box, toast, or modal.

Suggested layout (pick one, document it, keep it):

```
[ pane area                                              ]
[ notification region (size% width)     |  time  [count] ]  ← status row
```

or a dedicated row immediately above the status line. Adjacent-to-status is preferred so pane geometry from Phase 02/03 stays stable. If a dedicated row is used, subtract it from pane height the same way as the status line.

Width:

- `small` → `floor(0.25 * screen_width)`
- `medium` → `floor(0.30 * screen_width)`
- `large` → `floor(0.50 * screen_width)`

Use the **client** screen width when painting that client, or the session width — document which. Prefer session width so two clients see the same region content; clip to the client's width if needed.

Text: expand `notifications.format` (default `#{title}: #{body}`). If the string is wider than the region, scroll it (marquee) for `duration`, then advance. If it fits, show it for `duration`, then advance.

Modes:

- **`auto`:** when a notification arrives and nothing is playing, start playing. When one finishes, play the next. Count still shows.
- **`manual`:** arrivals only bump the count. `play-notifications` starts playback of the queue (or of the next item — document; prefer playing through the queue until empty or until `clear-notifications`). After the queue is played, items may be removed or kept until clear; prefer removing played items so the count falls. Document the choice.

`play-notifications` in auto mode is a no-op or restarts the current item; do not error.

Drawing: a Daifuku plane for the region, `SetString` / cells only. If text must scroll, the multiplexer implements the marquee (shift the visible window each tick). Do not wait for a Daifuku marquee helper.

Tick: reuse the status-line clock timer or a dedicated timer. Playback must stop cleanly on `clear-notifications` and on server shutdown.

### Commands

| Command | Behavior |
| --- | --- |
| `play-notifications` | Start or continue playback |
| `clear-notifications` | Drop the queue, hide the region text, count → 0 |
| `list-notifications` | Show queued title/body lines to the client |

All three work from `command-prompt` even when unbound.

### Multi-client

Shared session view: all attached clients see the same count and the same playing text. Playback is server-global, not per client.

### Environment

At pane spawn (and for panes created after this phase):

```
MOCHIMUX_NOTIFY_SOCKET=/path/to/notify
```

Phase 07 adds the rest of the variables. Do not inject a TCP notify endpoint.

### Tests (minimum)

- Socket: write JSON, queue length 1; write plain text, length 2.
- `max_queue = 2`: third message drops the oldest.
- Detach/reattach: length unchanged; notify while detached still enqueues.
- `mode = manual`: arrival does not start playback; `play-notifications` does.
- `mode = auto`: arrival starts playback without a command.
- Width math: 80 columns → small 20, medium 24, large 40.
- Duration: with a fake clock, an item leaves the region after `5s`.
- `clear-notifications` zeroes the count and stops the marquee.
- Status format `#{notification_count}` tracks the queue.
- No code path draws a centered overlay or a Daifuku plane that covers panes for a notification.
- Oversize and empty payloads are rejected; the server stays up.

---

## Explicit Non-Goals

- Desktop notification daemons (`notify-send`, D-Bus, macOS Notification Center). The region is inside the multiplexer.
- Pop-ups, modals, click-to-dismiss toasts.
- Per-pane notification sockets.
- Persistence across server restart.
- Binding `play-notifications` to `N` by default (the example leaves it unbound).
- TCP notify, plugins, scripting hooks on notify (v1 non-goal: no scripting language beyond config + basic hooks; a hook can wait).
- Full `MOCHIMUX_*` set (Phase 07), except the notify socket path.

---

## Acceptance Criteria / Verification Plan

- [ ] With a live session, `echo '{"title":"hi","body":"there"}' |` write to `$MOCHIMUX_NOTIFY_SOCKET` increments the status count.
- [ ] Default config (`manual`, `medium`, `5s`): count updates, region stays idle until `play-notifications`.
- [ ] `mode = "auto"`: the region plays without a command.
- [ ] Region width is 25% / 30% / 50% for small / medium / large.
- [ ] Each item respects `duration`.
- [ ] Detach, send another notification, reattach: count includes both; queue was not lost.
- [ ] `list-notifications` shows queued items. `clear-notifications` empties them.
- [ ] No pop-up or modal appears at any point.
- [ ] Notify socket is Unix, `0600`, path matches the env var injected into a new pane.
- [ ] Daifuku draws the region; the queue lives in server code.
- [ ] Standards: `go 1.27`, no `toolchain`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, permissive licenses.
