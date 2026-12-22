// Package cli parses argv, dispatches subcommands, and returns process exit codes.
package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/IMetZach/mochimux/internal/client"
	"github.com/IMetZach/mochimux/internal/config"
	"github.com/IMetZach/mochimux/internal/notify"
	"github.com/IMetZach/mochimux/internal/paths"
	"github.com/IMetZach/mochimux/internal/protocol"
	"github.com/IMetZach/mochimux/internal/server"
	"github.com/IMetZach/mochimux/internal/transport"
	"github.com/IMetZach/mochimux/internal/version"
)

const (
	ExitOK    = 0
	ExitError = 1
	ExitUsage = 2
)

// Main is the CLI entry point. args is os.Args[1:].
func Main(args []string) int {
	return MainIO(args, os.Stdin, os.Stdout, os.Stderr)
}

// MainIO is Main with explicit stdio, used by tests.
func MainIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	opts, rest, err := parseGlobal(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		fmt.Fprint(stderr, usage())
		return ExitUsage
	}
	if opts.help {
		fmt.Fprint(stdout, usage())
		return ExitOK
	}
	if opts.version {
		fmt.Fprintf(stdout, "mochimux %s\n", version.String())
		return ExitOK
	}
	if opts.tcp || opts.host != "" {
		fmt.Fprintln(stderr, "mochimux: TCP transport is disabled")
		return ExitError
	}

	socket, err := paths.SocketPath(opts.socket)
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}

	cmd := ""
	if len(rest) > 0 {
		cmd = rest[0]
		rest = rest[1:]
	}

	switch cmd {
	case "", "attach", "attach-session":
		return cmdAttach(socket, opts.config, rest, stdin, stdout, stderr, cmd == "")
	case "new-session", "new":
		return cmdNewSession(socket, opts.config, rest, stdin, stdout, stderr)
	case "ls", "list-sessions":
		return cmdList(socket, stdout, stderr)
	case "kill-server":
		return cmdKillServer(socket, stdout, stderr)
	case "server":
		return cmdServer(socket, opts.config, rest, stderr)
	case "notify":
		return cmdNotify(socket, rest, stdin, stdout, stderr)
	case "version":
		fmt.Fprintf(stdout, "mochimux %s\n", version.String())
		return ExitOK
	case "help":
		fmt.Fprint(stdout, usage())
		return ExitOK
	default:
		if isMuxCommand(cmd) {
			return cmdDispatch(socket, cmd, rest, stdout, stderr)
		}
		fmt.Fprintf(stderr, "mochimux: unknown command %q\n", cmd)
		fmt.Fprint(stderr, usage())
		return ExitUsage
	}
}

func isMuxCommand(name string) bool {
	switch name {
	case "detach-client", "kill-session", "rename-session", "choose-tree",
		"new-window", "next-window", "previous-window", "kill-window",
		"rename-window", "choose-window", "last-window",
		"split-window", "kill-pane", "break-pane", "join-pane",
		"resize-pane", "select-pane", "display-panes", "list-layout",
		"has-session",
		"copy-mode", "paste-buffer", "list-buffers",
		"play-notifications", "clear-notifications", "list-notifications",
		"command-prompt", "list-keys", "source-file", "show-messages",
		"clock-mode":
		return true
	default:
		return false
	}
}

func cmdDispatch(socket, name string, args []string, stdout, stderr io.Writer) int {
	if !server.Alive(socket) {
		fmt.Fprintf(stderr, "mochimux: no server running on %s\n", socket)
		return ExitError
	}
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: name, Args: args})
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	if !res.OK {
		fmt.Fprintf(stderr, "mochimux: %s\n", res.Error)
		return ExitError
	}
	if res.Text != "" {
		fmt.Fprintln(stdout, res.Text)
	}
	return ExitOK
}

type globalOpts struct {
	socket  string
	config  string
	host    string
	tcp     bool
	help    bool
	version bool
}

func parseGlobal(args []string) (globalOpts, []string, error) {
	var opts globalOpts
	var rest []string
	seenCmd := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			rest = append(rest, args[i+1:]...)
			return opts, rest, nil
		case !seenCmd && (a == "-h" || a == "--help"):
			opts.help = true
		case !seenCmd && (a == "-V" || a == "--version"):
			opts.version = true
		case a == "--tcp":
			opts.tcp = true
		case a == "-S":
			if i+1 >= len(args) {
				return opts, nil, fmt.Errorf("mochimux: -S requires a socket path")
			}
			i++
			opts.socket = args[i]
		case strings.HasPrefix(a, "-S") && len(a) > 2:
			opts.socket = a[2:]
		case a == "-f":
			if i+1 >= len(args) {
				return opts, nil, fmt.Errorf("mochimux: -f requires a config path")
			}
			i++
			opts.config = args[i]
		case strings.HasPrefix(a, "-f") && len(a) > 2:
			opts.config = a[2:]
		case a == "-H":
			if i+1 >= len(args) {
				return opts, nil, fmt.Errorf("mochimux: -H requires host:port")
			}
			i++
			opts.host = args[i]
		case strings.HasPrefix(a, "-H") && len(a) > 2:
			opts.host = a[2:]
		default:
			rest = append(rest, a)
			if !strings.HasPrefix(a, "-") {
				seenCmd = true
			}
		}
	}
	return opts, rest, nil
}

func loadConfig(configPath string, stderr io.Writer) (*config.File, int) {
	cfg, err := config.Ensure(configPath)
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return nil, ExitError
	}
	return cfg, ExitOK
}

func cmdAttach(socket, configPath string, args []string, stdin io.Reader, stdout, stderr io.Writer, defaultCmd bool) int {
	session, err := parseAttachFlags(args)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return ExitUsage
	}

	cfg, code := loadConfig(configPath, stderr)
	if code != ExitOK {
		return code
	}

	if defaultCmd {
		if !server.Alive(socket) {
			if err := server.EnsureRunning(socket, cfg.Path); err != nil {
				fmt.Fprintf(stderr, "mochimux: start server: %v\n", err)
				return ExitError
			}
		}
		if err := ensureDefaultSession(socket); err != nil {
			fmt.Fprintf(stderr, "mochimux: %v\n", err)
			return ExitError
		}
	} else if !server.Alive(socket) {
		fmt.Fprintf(stderr, "mochimux: no server running on %s\n", socket)
		return ExitError
	}

	return runAttach(socket, session, stdin, stdout, stderr)
}

func ensureDefaultSession(socket string) error {
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "has-session"})
	if err != nil {
		return err
	}
	if res.OK {
		return nil
	}
	res, err = client.Control(transport.Unix{}, socket, protocol.Command{Name: "new-session", Args: []string{"0"}})
	if err != nil {
		return err
	}
	if !res.OK {
		return fmt.Errorf("%s", res.Error)
	}
	return nil
}

func parseAttachFlags(args []string) (string, error) {
	session := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-t":
			if i+1 >= len(args) {
				return "", fmt.Errorf("mochimux: -t requires a session name")
			}
			i++
			session = args[i]
		default:
			return "", fmt.Errorf("mochimux: unexpected argument %q", args[i])
		}
	}
	return session, nil
}

func runAttach(socket, session string, stdin io.Reader, stdout, stderr io.Writer) int {
	cfg := client.Config{
		Transport: transport.Unix{},
		Endpoint:  socket,
		Session:   session,
		In:        stdin,
		Out:       stdout,
	}
	if f, ok := stdin.(*os.File); ok {
		cfg.TTY = f
	}
	if err := client.Attach(cfg); err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func cmdNewSession(socket, configPath string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	detached := false
	name := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-d":
			detached = true
		case "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "mochimux: -s requires a session name")
				return ExitUsage
			}
			i++
			name = args[i]
		default:
			fmt.Fprintf(stderr, "mochimux: unexpected argument %q\n", args[i])
			return ExitUsage
		}
	}

	cfg, code := loadConfig(configPath, stderr)
	if code != ExitOK {
		return code
	}
	if err := server.EnsureRunning(socket, cfg.Path); err != nil {
		fmt.Fprintf(stderr, "mochimux: start server: %v\n", err)
		return ExitError
	}
	cmd := protocol.Command{Name: "new-session"}
	if name != "" {
		cmd.Args = []string{name}
	}
	res, err := client.Control(transport.Unix{}, socket, cmd)
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	if !res.OK {
		fmt.Fprintf(stderr, "mochimux: %s\n", res.Error)
		return ExitError
	}
	if detached {
		fmt.Fprintln(stdout, res.Text)
		return ExitOK
	}
	return runAttach(socket, res.Text, stdin, stdout, stderr)
}

func cmdList(socket string, stdout, stderr io.Writer) int {
	if !server.Alive(socket) {
		fmt.Fprintf(stderr, "mochimux: no server running on %s\n", socket)
		return ExitError
	}
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "list-sessions"})
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	if !res.OK {
		fmt.Fprintf(stderr, "mochimux: %s\n", res.Error)
		return ExitError
	}
	if res.Text != "" {
		fmt.Fprintln(stdout, res.Text)
	}
	return ExitOK
}

func cmdKillServer(socket string, stdout, stderr io.Writer) int {
	if !server.Alive(socket) {
		fmt.Fprintf(stderr, "mochimux: no server running on %s\n", socket)
		return ExitError
	}
	res, err := client.Control(transport.Unix{}, socket, protocol.Command{Name: "kill-server"})
	if err != nil {
		if !server.Alive(socket) {
			return ExitOK
		}
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	if !res.OK {
		fmt.Fprintf(stderr, "mochimux: %s\n", res.Error)
		return ExitError
	}
	return ExitOK
}

func cmdNotify(socket string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	_ = stdout
	title := ""
	var bodyParts []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-title", "--title":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "mochimux: notify -title requires a value")
				return ExitUsage
			}
			i++
			title = args[i]
		default:
			if strings.HasPrefix(args[i], "-") {
				fmt.Fprintf(stderr, "mochimux: unexpected argument %q\n", args[i])
				return ExitUsage
			}
			bodyParts = append(bodyParts, args[i])
		}
	}
	body := strings.Join(bodyParts, " ")
	if body == "" && title == "" {
		data, err := io.ReadAll(io.LimitReader(stdin, notify.MaxPayload+1))
		if err != nil {
			fmt.Fprintf(stderr, "mochimux: %v\n", err)
			return ExitError
		}
		if len(data) > notify.MaxPayload {
			fmt.Fprintln(stderr, "mochimux: notification payload exceeds 8 KiB")
			return ExitError
		}
		return writeNotify(socket, data, stderr)
	}
	var payload []byte
	if title != "" {
		enc, err := json.Marshal(struct {
			Title string `json:"title"`
			Body  string `json:"body"`
		}{Title: title, Body: body})
		if err != nil {
			fmt.Fprintf(stderr, "mochimux: %v\n", err)
			return ExitError
		}
		payload = enc
	} else {
		payload = []byte(body)
	}
	return writeNotify(socket, payload, stderr)
}

func writeNotify(socket string, payload []byte, stderr io.Writer) int {
	if len(bytes.TrimSpace(payload)) == 0 {
		fmt.Fprintln(stderr, "mochimux: empty notification")
		return ExitError
	}
	path := paths.NotifyPath(socket)
	conn, err := transport.Unix{}.Dial(path)
	if err != nil {
		fmt.Fprintf(stderr, "mochimux: notify socket: %v\n", err)
		return ExitError
	}
	defer conn.Close()
	if _, err := conn.Write(payload); err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func cmdServer(socket, configPath string, args []string, stderr io.Writer) int {
	foreground := false
	for _, a := range args {
		switch a {
		case "-D":
			foreground = true
		default:
			fmt.Fprintf(stderr, "mochimux: unexpected argument %q\n", a)
			return ExitUsage
		}
	}
	loaded, code := loadConfig(configPath, stderr)
	if code != ExitOK {
		return code
	}
	cfg := server.Config{SocketPath: socket, ConfigPath: loaded.Path, Foreground: foreground, File: loaded}
	if err := server.Run(cfg); err != nil {
		fmt.Fprintf(stderr, "mochimux: %v\n", err)
		return ExitError
	}
	return ExitOK
}

func usage() string {
	return `mochimux — detachable terminal multiplexer

Usage:
  mochimux [-S socket] [-f config]     start a server if needed and attach
  mochimux attach [-t session]         attach to a live session
  mochimux new-session [-d] [-s name]  create a session
  mochimux ls | list-sessions          list sessions
  mochimux kill-server                 stop the server
  mochimux notify [-title T] [text]    write one notification to the notify socket
  mochimux <command> [flags]           run a multiplexer command on the server
                                       (split-window, new-window, select-pane, …)
  mochimux version | -V                print version
  mochimux help | -h                   show this help

Flags:
  -S socket     Unix socket path (default: $XDG_RUNTIME_DIR/mochimux-<uid>/default)
  -f config     TOML config path (default: $MOCHIMUX_CONFIG, then XDG/HOME)
  --tcp, -H     parsed, but TCP is disabled in this release

If a server is already running, bare mochimux attaches to the most recently
used session (creating session 0 when the server has none).

On first run MochiMux writes a default config listing every command.
The prefix is C-a. Detach with C-a d, Ctrl-\, or SIGUSR1 to the client.
C-a : opens the command prompt; C-a ? lists keys.

Window indices are stable (killing a window does not renumber). The server
exits when the last session is destroyed. Splits use single-line borders.
The status line is on the bottom row, right-aligned.

Internal:
  mochimux server [-D]                 run the server (-D foreground)
`
}
