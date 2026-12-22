// Package config loads, validates, and generates the MochiMux TOML file.
// Phase 03 drawing defaults remain available as Render for the compositor.
package config

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/IMetZach/mochimux/internal/keys"
)

//go:embed default.toml
var defaultTOML []byte

// Render is the drawing subset of the example config.
type Render struct {
	Theme                     string
	StatusPosition            string
	StatusAlign               string
	StatusFormat              string
	StatusWindows             bool
	StatusWindowsPosition     string
	StatusWindowsMaxWidth     int
	StatusWindowFormat        string
	StatusWindowCurrentFormat string
	PaneBorder                bool
	PaneBorderStyle           string
}

const (
	// DefaultStatusFormat matches config.example.toml.
	DefaultStatusFormat = "#{time}  [#{notification_count}]"
	// DefaultStatusWindowFormat is the inactive window-list entry.
	DefaultStatusWindowFormat = "#{window_index}:#{window_name}#{window_flags}"
	// DefaultStatusWindowCurrentFormat is the current window-list entry.
	DefaultStatusWindowCurrentFormat = "#{window_index}:#{window_name}#{window_flags}"
	// DefaultStatusPosition is the backward-compatible status row.
	DefaultStatusPosition = "bottom"
	// DefaultStatusWindowsMaxWidth is the left/right window-list cap.
	DefaultStatusWindowsMaxWidth = 24
	// DefaultStatusAlign is the v1 required alignment.
	DefaultStatusAlign = "right"
	// DefaultPaneBorderStyle is the default border glyph set.
	DefaultPaneBorderStyle = "single"
	// DefaultTheme is the Tokyo Night status-bar palette.
	DefaultTheme = "tokyo-night"
	// TimeLayout is the #{time} clock format (24-hour HH:MM).
	TimeLayout = "15:04"
	// DateLayout is the status-bar calendar date.
	DateLayout = "2006-01-02"

	DefaultPrefix          = "C-a"
	DefaultHistoryLimit    = 1000
	DefaultCopyModeKeys    = "vi"
	DefaultClipboardMethod = "osc52"
	DefaultNotifyMode      = "manual"
	DefaultNotifySize      = "medium"
	DefaultNotifyDuration  = "5s"
	DefaultNotifyMaxQueue  = 50
	DefaultNotifyFormat    = "#{title}: #{body}"

	fileMode = 0o644
	dirMode  = 0o755
)

// DefaultRender returns the example-config drawing defaults.
func DefaultRender() Render {
	return Render{
		Theme:                     DefaultTheme,
		StatusPosition:            DefaultStatusPosition,
		StatusAlign:               DefaultStatusAlign,
		StatusFormat:              DefaultStatusFormat,
		StatusWindows:             true,
		StatusWindowsPosition:     DefaultStatusPosition,
		StatusWindowsMaxWidth:     DefaultStatusWindowsMaxWidth,
		StatusWindowFormat:        DefaultStatusWindowFormat,
		StatusWindowCurrentFormat: DefaultStatusWindowCurrentFormat,
		PaneBorder:                true,
		PaneBorderStyle:           DefaultPaneBorderStyle,
	}
}

// BordersEnabled reports whether split borders occupy a layout slot and
// paint glyphs. pane_border = false or pane_border_style = "none" both
// give those cells to pane content.
func (r Render) BordersEnabled() bool {
	return r.PaneBorder && r.PaneBorderStyle != "none"
}

// Normalize fills empty fields and clamps unknown values to the v1 defaults.
// Config load rejects invalid values; Normalize is for in-memory drawing.
func (r Render) Normalize() Render {
	d := DefaultRender()
	if r.StatusFormat == "" {
		r.StatusFormat = d.StatusFormat
	}
	if r.StatusWindowFormat == "" {
		r.StatusWindowFormat = d.StatusWindowFormat
	}
	if r.StatusWindowCurrentFormat == "" {
		r.StatusWindowCurrentFormat = d.StatusWindowCurrentFormat
	}
	switch r.StatusPosition {
	case "top", "bottom":
	default:
		r.StatusPosition = d.StatusPosition
	}
	switch r.StatusWindowsPosition {
	case "top", "bottom", "left", "right":
	default:
		r.StatusWindowsPosition = r.StatusPosition
	}
	if r.StatusWindowsMaxWidth < 1 {
		r.StatusWindowsMaxWidth = d.StatusWindowsMaxWidth
	}
	switch r.StatusAlign {
	case "left", "center", "right":
	default:
		r.StatusAlign = d.StatusAlign
	}
	switch r.PaneBorderStyle {
	case "single", "none":
	default:
		r.PaneBorderStyle = d.PaneBorderStyle
	}
	switch r.Theme {
	case "tokyo-night", "tokyo-night-storm", "tokyo-night-light":
	default:
		r.Theme = d.Theme
	}
	return r
}

// Global is the [global] section.
type Global struct {
	Prefix                    string `toml:"prefix"`
	Theme                     string `toml:"theme"`
	StatusPosition            string `toml:"status_position"`
	StatusAlign               string `toml:"status_align"`
	StatusFormat              string `toml:"status_format"`
	StatusWindows             *bool  `toml:"status_windows"`
	StatusWindowsPosition     string `toml:"status_windows_position"`
	StatusWindowsMaxWidth     *int   `toml:"status_windows_max_width"`
	StatusWindowFormat        string `toml:"status_window_format"`
	StatusWindowCurrentFormat string `toml:"status_window_current_format"`
	PaneBorder                *bool  `toml:"pane_border"`
	PaneBorderStyle           string `toml:"pane_border_style"`
	HistoryLimit              *int   `toml:"history_limit"`
	CopyModeKeys              string `toml:"copy_mode_keys"`
	ClipboardMethod           string `toml:"clipboard_method"`
}

// Notifications is the [notifications] section.
type Notifications struct {
	Mode     string `toml:"mode"`
	Size     string `toml:"size"`
	Duration string `toml:"duration"`
	MaxQueue *int   `toml:"max_queue"`
	Format   string `toml:"format"`
}

// Session is the [session] section.
type Session struct {
	DefaultCommand string `toml:"default-command"`
	DefaultShell   string `toml:"default-shell"`
}

// Window is the [window] section.
type Window struct {
	AutomaticRename *bool `toml:"automatic-rename"`
}

// Pane is the [pane] section.
type Pane struct {
	RemainOnExit *bool `toml:"remain-on-exit"`
}

// File is a fully loaded and validated configuration.
type File struct {
	Path string

	Prefix                    string
	PrefixKey                 keys.Key
	Theme                     string
	StatusPosition            string
	StatusAlign               string
	StatusFormat              string
	StatusWindows             bool
	StatusWindowsPosition     string
	StatusWindowsMaxWidth     int
	StatusWindowFormat        string
	StatusWindowCurrentFormat string
	PaneBorder                bool
	PaneBorderStyle           string
	HistoryLimit              int
	CopyModeKeys              string
	ClipboardMethod           string

	NotifyMode     string
	NotifySize     string
	NotifyDuration time.Duration
	NotifyMaxQueue int
	NotifyFormat   string

	DefaultCommand  string
	DefaultShell    string
	AutomaticRename bool
	RemainOnExit    bool

	// Bindings maps canonical key name → command string.
	Bindings map[string]string
	// Commands maps command string → key name for bound commands.
	Commands map[string]string
}

type rawFile struct {
	Global        Global            `toml:"global"`
	Notifications Notifications     `toml:"notifications"`
	Session       Session           `toml:"session"`
	Window        Window            `toml:"window"`
	Pane          Pane              `toml:"pane"`
	Keybindings   map[string]string `toml:"keybindings"`
}

// DefaultFile returns the validated defaults from the embedded example.
func DefaultFile() (*File, error) {
	return Parse(defaultTOML, "")
}

// DefaultBytes is the generated first-run file (the embedded example).
func DefaultBytes() []byte {
	out := make([]byte, len(defaultTOML))
	copy(out, defaultTOML)
	return out
}

// Render returns the compositor drawing subset.
func (f *File) Render() Render {
	if f == nil {
		return DefaultRender()
	}
	return Render{
		Theme:                     f.Theme,
		StatusPosition:            f.StatusPosition,
		StatusAlign:               f.StatusAlign,
		StatusFormat:              f.StatusFormat,
		StatusWindows:             f.StatusWindows,
		StatusWindowsPosition:     f.StatusWindowsPosition,
		StatusWindowsMaxWidth:     f.StatusWindowsMaxWidth,
		StatusWindowFormat:        f.StatusWindowFormat,
		StatusWindowCurrentFormat: f.StatusWindowCurrentFormat,
		PaneBorder:                f.PaneBorder,
		PaneBorderStyle:           f.PaneBorderStyle,
	}
}

// Parse decodes and validates TOML bytes.
func Parse(data []byte, path string) (*File, error) {
	var raw rawFile
	md, err := toml.Decode(string(data), &raw)
	if err != nil {
		return nil, fmt.Errorf("config %s: %w", pathLabel(path), err)
	}
	if err := rejectUnknown(md, path); err != nil {
		return nil, err
	}
	return validate(raw, path)
}

// Load reads and validates path.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data, path)
}

func pathLabel(path string) string {
	if path == "" {
		return "<defaults>"
	}
	return path
}

func rejectUnknown(md toml.MetaData, path string) error {
	knownSections := map[string]bool{
		"global": true, "session": true, "window": true,
		"pane": true, "notifications": true, "keybindings": true,
	}
	for _, key := range md.Undecoded() {
		if len(key) == 0 {
			continue
		}
		if !knownSections[key[0]] {
			return fmt.Errorf("config %s: unknown section [%s]", pathLabel(path), key[0])
		}
		return fmt.Errorf("config %s: unknown key %s in [%s]", pathLabel(path), strings.Join(key[1:], "."), key[0])
	}
	return nil
}

func validate(raw rawFile, path string) (*File, error) {
	label := pathLabel(path)
	f := &File{
		Path:                      path,
		Prefix:                    DefaultPrefix,
		Theme:                     DefaultTheme,
		StatusPosition:            DefaultStatusPosition,
		StatusAlign:               DefaultStatusAlign,
		StatusFormat:              DefaultStatusFormat,
		StatusWindows:             true,
		StatusWindowsPosition:     DefaultStatusPosition,
		StatusWindowsMaxWidth:     DefaultStatusWindowsMaxWidth,
		StatusWindowFormat:        DefaultStatusWindowFormat,
		StatusWindowCurrentFormat: DefaultStatusWindowCurrentFormat,
		PaneBorder:                true,
		PaneBorderStyle:           DefaultPaneBorderStyle,
		HistoryLimit:              DefaultHistoryLimit,
		CopyModeKeys:              DefaultCopyModeKeys,
		ClipboardMethod:           DefaultClipboardMethod,
		NotifyMode:                DefaultNotifyMode,
		NotifySize:                DefaultNotifySize,
		NotifyMaxQueue:            DefaultNotifyMaxQueue,
		NotifyFormat:              DefaultNotifyFormat,
		AutomaticRename:           true,
		Bindings:                  make(map[string]string),
		Commands:                  make(map[string]string),
	}

	g := raw.Global
	if g.Prefix != "" {
		f.Prefix = g.Prefix
	}
	pk, err := keys.Parse(f.Prefix)
	if err != nil {
		return nil, fmt.Errorf("config %s: prefix: %w", label, err)
	}
	f.PrefixKey = pk
	f.Prefix = pk.String()

	if g.Theme != "" {
		switch g.Theme {
		case "tokyo-night", "tokyo-night-storm", "tokyo-night-light":
			f.Theme = g.Theme
		default:
			return nil, fmt.Errorf("config %s: theme %q is not supported (want tokyo-night, tokyo-night-storm, or tokyo-night-light)", label, g.Theme)
		}
	}
	if g.StatusPosition != "" {
		if g.StatusPosition != "bottom" && g.StatusPosition != "top" {
			return nil, fmt.Errorf("config %s: status_position %q is not supported (want top or bottom)", label, g.StatusPosition)
		}
		f.StatusPosition = g.StatusPosition
	}
	f.StatusWindowsPosition = f.StatusPosition
	if g.StatusWindowsPosition != "" {
		switch g.StatusWindowsPosition {
		case "top", "bottom", "left", "right":
			f.StatusWindowsPosition = g.StatusWindowsPosition
		default:
			return nil, fmt.Errorf("config %s: status_windows_position %q is not supported (want top, bottom, left, or right)", label, g.StatusWindowsPosition)
		}
	}
	if g.StatusWindowsMaxWidth != nil {
		if *g.StatusWindowsMaxWidth < 1 {
			return nil, fmt.Errorf("config %s: status_windows_max_width must be a positive integer", label)
		}
		f.StatusWindowsMaxWidth = *g.StatusWindowsMaxWidth
	}
	if g.StatusAlign != "" {
		switch g.StatusAlign {
		case "left", "center", "right":
			f.StatusAlign = g.StatusAlign
		default:
			return nil, fmt.Errorf("config %s: invalid status_align %q", label, g.StatusAlign)
		}
	}
	if g.StatusFormat != "" {
		f.StatusFormat = g.StatusFormat
	}
	if g.StatusWindows != nil {
		f.StatusWindows = *g.StatusWindows
	}
	if g.StatusWindowFormat != "" {
		f.StatusWindowFormat = g.StatusWindowFormat
	}
	if g.StatusWindowCurrentFormat != "" {
		f.StatusWindowCurrentFormat = g.StatusWindowCurrentFormat
	}
	if g.PaneBorder != nil {
		f.PaneBorder = *g.PaneBorder
	}
	if g.PaneBorderStyle != "" {
		if g.PaneBorderStyle != "single" && g.PaneBorderStyle != "none" {
			return nil, fmt.Errorf("config %s: pane_border_style %q is not supported (want single or none)", label, g.PaneBorderStyle)
		}
		f.PaneBorderStyle = g.PaneBorderStyle
	}
	if g.HistoryLimit != nil {
		if *g.HistoryLimit < 1 {
			return nil, fmt.Errorf("config %s: history_limit must be >= 1", label)
		}
		f.HistoryLimit = *g.HistoryLimit
	}
	if g.CopyModeKeys != "" {
		if g.CopyModeKeys != "vi" {
			return nil, fmt.Errorf("config %s: copy_mode_keys %q is not supported (v1 implements vi)", label, g.CopyModeKeys)
		}
		f.CopyModeKeys = g.CopyModeKeys
	}
	if g.ClipboardMethod != "" {
		if g.ClipboardMethod != "osc52" {
			return nil, fmt.Errorf("config %s: clipboard_method %q is not supported (v1 implements osc52)", label, g.ClipboardMethod)
		}
		f.ClipboardMethod = g.ClipboardMethod
	}

	n := raw.Notifications
	if n.Mode != "" {
		if n.Mode != "auto" && n.Mode != "manual" {
			return nil, fmt.Errorf("config %s: notifications.mode %q is invalid (want auto or manual)", label, n.Mode)
		}
		f.NotifyMode = n.Mode
	}
	if n.Size != "" {
		switch n.Size {
		case "small", "medium", "large":
			f.NotifySize = n.Size
		default:
			return nil, fmt.Errorf("config %s: notifications.size %q is invalid (want small, medium, or large)", label, n.Size)
		}
	}
	dur := DefaultNotifyDuration
	if n.Duration != "" {
		dur = n.Duration
	}
	parsed, err := time.ParseDuration(dur)
	if err != nil {
		return nil, fmt.Errorf("config %s: notifications.duration: %w", label, err)
	}
	if parsed < 0 {
		return nil, fmt.Errorf("config %s: notifications.duration must be >= 0", label)
	}
	f.NotifyDuration = parsed
	if n.MaxQueue != nil {
		if *n.MaxQueue < 1 {
			return nil, fmt.Errorf("config %s: notifications.max_queue must be >= 1", label)
		}
		f.NotifyMaxQueue = *n.MaxQueue
	}
	if n.Format != "" {
		f.NotifyFormat = n.Format
	}

	f.DefaultCommand = raw.Session.DefaultCommand
	f.DefaultShell = raw.Session.DefaultShell
	if raw.Window.AutomaticRename != nil {
		f.AutomaticRename = *raw.Window.AutomaticRename
	}
	if raw.Pane.RemainOnExit != nil {
		f.RemainOnExit = *raw.Pane.RemainOnExit
	}

	used := make(map[string]string)
	for cmd, keyName := range raw.Keybindings {
		if !KnownCommand(cmd) {
			return nil, fmt.Errorf("config %s: unknown key %q in [keybindings]", label, cmd)
		}
		if strings.TrimSpace(keyName) == "" {
			return nil, fmt.Errorf("config %s: keybindings %q has an empty key", label, cmd)
		}
		k, err := keys.Parse(keyName)
		if err != nil {
			return nil, fmt.Errorf("config %s: keybindings %q: %w", label, cmd, err)
		}
		if prev, ok := used[k.Name]; ok {
			return nil, fmt.Errorf("config %s: duplicate keybinding %q for %q and %q", label, k.Name, prev, cmd)
		}
		used[k.Name] = cmd
		f.Bindings[k.Name] = cmd
		f.Commands[cmd] = k.Name
	}
	return f, nil
}

// SearchPaths returns candidate config files, first hit wins.
func SearchPaths(override string) []string {
	if override != "" {
		return []string{override}
	}
	if env := os.Getenv("MOCHIMUX_CONFIG"); env != "" {
		return []string{env}
	}
	var out []string
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		out = append(out, filepath.Join(xdg, "mochimux", "config.toml"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		homePath := filepath.Join(home, ".config", "mochimux", "config.toml")
		if len(out) == 0 || out[0] != homePath {
			out = append(out, homePath)
		}
	}
	return out
}

// DefaultWritePath is where first-run generation writes when no file exists.
func DefaultWritePath(override string) (string, error) {
	if override != "" {
		return override, nil
	}
	if env := os.Getenv("MOCHIMUX_CONFIG"); env != "" {
		return env, nil
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "mochimux", "config.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", fmt.Errorf("cannot resolve config path: HOME is not set")
	}
	return filepath.Join(home, ".config", "mochimux", "config.toml"), nil
}

// Find returns the first existing config path, or "" if none exist.
func Find(override string) string {
	for _, p := range SearchPaths(override) {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

// Generate writes the default config to path. Existing files are left alone.
func Generate(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	_ = os.Chmod(dir, dirMode)
	if err := os.WriteFile(path, DefaultBytes(), fileMode); err != nil {
		return err
	}
	return os.Chmod(path, fileMode)
}

// Ensure finds or creates the config file and loads it.
func Ensure(override string) (*File, error) {
	if path := Find(override); path != "" {
		return Load(path)
	}
	path, err := DefaultWritePath(override)
	if err != nil {
		return nil, err
	}
	if err := Generate(path); err != nil {
		return nil, fmt.Errorf("write default config %s: %w", path, err)
	}
	return Load(path)
}

// ParseCommand splits a binding string into a dispatcher name and args.
func ParseCommand(s string) (name string, args []string) {
	fields := splitCommand(s)
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], fields[1:]
}

func splitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
		case !inQuote && (r == ' ' || r == '\t'):
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
