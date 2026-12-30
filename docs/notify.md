# Notify socket

MochiMux listens on one Unix socket per server. The path is the absolute value of `MOCHIMUX_NOTIFY_SOCKET` inside every pane, and it sits next to the client socket:

```text
$XDG_RUNTIME_DIR/mochimux-<uid>/default    # clients
$XDG_RUNTIME_DIR/mochimux-<uid>/notify     # notifications
```

The socket is mode `0600`. The directory is mode `0700`. A custom `-S /path/to/name` uses `/path/to/notify`.

The queue lives in the server. It survives client detach and is discarded when the server exits. Payloads are stored as text. They are never executed.

## Wire format

One connection may carry one message or several newline-delimited messages. The payload must be non-empty and at most 8 KiB.

JSON object (a trailing newline is optional when it is the only message):

```json
{"title":"Build","body":"ok"}
```

A line that is not a JSON object is a plain-text body with an empty title:

```bash
echo hello | nc -U "$MOCHIMUX_NOTIFY_SOCKET"
```

Empty objects and empty lines are rejected. Invalid JSON that starts with `{` is kept as plain text.

The default display format is `#{title}: #{body}`.

## Playback

`[notifications] mode` is `manual` or `auto`.

- `manual` (default): arrivals increment `#{notification_count}` and wait for `play-notifications`.
- `auto`: the oldest queued item plays as soon as the region is free.

`size` is `small` (25%), `medium` (30%), or `large` (50%) of the session width. The notification panel sits in the right-hand status section of the unified bar, after the date, time, and hostname. The older separate region is gone; this key still caps the panel width. `duration` (default `5s`) is how long a played item stays up. `max_queue` (default 50) drops the oldest item when full.

`clear-notifications` empties the queue and the count. `list-notifications` prints the queue. None of these commands are bound by default; run them from `C-a :`.

There is no pop-up and no modal.

## CLI

```bash
mochimux notify -title Build ok
mochimux notify 'plain body'
```

With no arguments, `mochimux notify` reads one payload from stdin and writes it to the notify socket.
