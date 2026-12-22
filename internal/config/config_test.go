package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFirstRunWritesEveryCommand(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("MOCHIMUX_CONFIG", "")

	cfg, err := Ensure("")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(xdg, "mochimux", "config.toml")
	if cfg.Path != want {
		t.Fatalf("path = %q, want %q", cfg.Path, want)
	}
	info, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("mode = %o, want 0644", info.Mode().Perm())
	}
	dir, err := os.Stat(filepath.Dir(want))
	if err != nil {
		t.Fatal(err)
	}
	if dir.Mode().Perm() != 0o755 {
		t.Fatalf("dir mode = %o, want 0755", dir.Mode().Perm())
	}
	data, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(data, want); err != nil {
		t.Fatalf("generated file does not parse: %v", err)
	}
	text := string(data)
	for _, name := range InventoryNames() {
		if !strings.Contains(text, name) {
			t.Errorf("generated config missing %q", name)
		}
	}
}

func TestEnsureDoesNotOverwriteExistingConfig(t *testing.T) {
	home := t.TempDir()
	xdg := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("MOCHIMUX_CONFIG", "")

	path := filepath.Join(xdg, "mochimux", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const marker = "# user config must survive first-run generation\n"
	if err := os.WriteFile(path, []byte(marker+string(DefaultBytes())), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(""); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(got), marker) {
		t.Fatal("Ensure overwrote an existing config file")
	}
}

func TestGeneratedDefaultsMatchActiveBindings(t *testing.T) {
	cfg, err := DefaultFile()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Prefix != "C-a" {
		t.Fatalf("prefix = %q", cfg.Prefix)
	}
	want := ActiveDefaults()
	if len(cfg.Commands) != len(want) {
		t.Fatalf("bound commands = %d, want %d (%v)", len(cfg.Commands), len(want), cfg.Commands)
	}
	for cmd, key := range want {
		got, ok := cfg.Commands[cmd]
		if !ok {
			t.Errorf("missing binding for %s", cmd)
			continue
		}
		if got != mustCanon(t, key) {
			t.Errorf("%s: key %q, want %q", cmd, got, key)
		}
	}
	for _, cmd := range []string{"rename-window", "last-window", "break-pane", "display-panes", "play-notifications"} {
		if _, ok := cfg.Commands[cmd]; ok {
			t.Errorf("%s should stay unbound in the generated default", cmd)
		}
	}
}

func TestLoadExampleConfig(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Prefix != "C-a" {
		t.Fatalf("prefix = %q", cfg.Prefix)
	}
	if cfg.NotifyMode != "manual" || cfg.NotifySize != "medium" {
		t.Fatalf("notifications = %s %s", cfg.NotifyMode, cfg.NotifySize)
	}
	if cfg.HistoryLimit != 1000 {
		t.Fatalf("history_limit = %d", cfg.HistoryLimit)
	}
	if cfg.StatusFormat != DefaultStatusFormat {
		t.Fatalf("status_format = %q", cfg.StatusFormat)
	}
	if !cfg.StatusWindows {
		t.Fatal("status_windows default should be true")
	}
	if cfg.StatusWindowFormat != DefaultStatusWindowFormat {
		t.Fatalf("status_window_format = %q", cfg.StatusWindowFormat)
	}
}

func TestLegacyConfigKeepsWindowListDefaults(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte("[global]\nprefix = \"C-a\"\nstatus_format = \"#{time}  [#{notification_count}]\"\n"), "legacy")
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.StatusWindows {
		t.Fatal("legacy config should keep the window list enabled")
	}
	if cfg.StatusWindowFormat != DefaultStatusWindowFormat {
		t.Fatalf("format = %q", cfg.StatusWindowFormat)
	}
	if cfg.StatusFormat != DefaultStatusFormat {
		t.Fatalf("status_format = %q", cfg.StatusFormat)
	}
}

func TestStatusPositionTopAndThemeAccepted(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte("[global]\nstatus_position = \"top\"\ntheme = \"tokyo-night-storm\"\npane_border_style = \"none\"\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StatusPosition != "top" {
		t.Fatalf("status_position = %q", cfg.StatusPosition)
	}
	if cfg.Theme != "tokyo-night-storm" {
		t.Fatalf("theme = %q", cfg.Theme)
	}
	if cfg.PaneBorderStyle != "none" {
		t.Fatalf("pane_border_style = %q", cfg.PaneBorderStyle)
	}
	if cfg.Render().BordersEnabled() {
		t.Fatal("none style should disable borders")
	}
}

func TestRejectUnknownThemeAndPosition(t *testing.T) {
	t.Parallel()
	if _, err := Parse([]byte("[global]\ntheme = \"solarized\"\n"), "t"); err == nil {
		t.Fatal("unknown theme should fail")
	}
	if _, err := Parse([]byte("[global]\nstatus_position = \"left\"\n"), "t"); err == nil {
		t.Fatal("unknown status_position should fail")
	}
}

func TestStatusWindowsCanBeDisabled(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte("[global]\nstatus_windows = false\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StatusWindows {
		t.Fatal("status_windows = false was ignored")
	}
}

func TestStatusWindowsPositionFollowsStatusPosition(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte("[global]\nstatus_position = \"top\"\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StatusWindowsPosition != "top" {
		t.Fatalf("status_windows_position = %q, want top", cfg.StatusWindowsPosition)
	}
	if cfg.StatusWindowsMaxWidth != DefaultStatusWindowsMaxWidth {
		t.Fatalf("status_windows_max_width = %d", cfg.StatusWindowsMaxWidth)
	}
	if cfg.Render().StatusWindowsPosition != "top" {
		t.Fatalf("render position = %q", cfg.Render().StatusWindowsPosition)
	}
}

func TestStatusWindowsPositionAndMaxWidthAccepted(t *testing.T) {
	t.Parallel()
	cfg, err := Parse([]byte("[global]\nstatus_windows_position = \"left\"\nstatus_windows_max_width = 16\n"), "t")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.StatusWindowsPosition != "left" {
		t.Fatalf("position = %q", cfg.StatusWindowsPosition)
	}
	if cfg.StatusWindowsMaxWidth != 16 {
		t.Fatalf("max width = %d", cfg.StatusWindowsMaxWidth)
	}
}

func TestRejectInvalidStatusWindowsKeys(t *testing.T) {
	t.Parallel()
	if _, err := Parse([]byte("[global]\nstatus_windows_position = \"middle\"\n"), "t"); err == nil {
		t.Fatal("unknown status_windows_position should fail")
	}
	if _, err := Parse([]byte("[global]\nstatus_windows_max_width = 0\n"), "t"); err == nil {
		t.Fatal("zero status_windows_max_width should fail")
	}
	if _, err := Parse([]byte("[global]\nstatus_windows_max_width = -3\n"), "t"); err == nil {
		t.Fatal("negative status_windows_max_width should fail")
	}
}

func TestEmbeddedDefaultMatchesExample(t *testing.T) {
	example, err := os.ReadFile(filepath.Join("..", "..", "config.example.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(example) != string(DefaultBytes()) {
		t.Fatal("internal/config/default.toml drifted from config.example.toml")
	}
}

func TestRejectInvalidValues(t *testing.T) {
	t.Parallel()
	base := string(DefaultBytes())

	cases := []struct {
		name string
		toml string
		want string
	}{
		{"bad prefix", strings.Replace(base, `prefix = "C-a"`, `prefix = "C-"`, 1), "prefix"},
		{"duplicate percent", strings.Replace(base, `kill-pane = "x"`, `kill-pane = "%"`, 1), "duplicate"},
		{"clipboard", strings.Replace(base, `clipboard_method = "osc52"`, `clipboard_method = "xclip"`, 1), "clipboard_method"},
		{"copy keys", strings.Replace(base, `copy_mode_keys = "vi"`, `copy_mode_keys = "emacs"`, 1), "copy_mode_keys"},
		{"notify mode", strings.Replace(base, `mode = "manual"`, `mode = "popup"`, 1), "notifications.mode"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.toml), tc.name)
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tc.want) && tc.want != "duplicate" {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
			if tc.want == "duplicate" && !strings.Contains(strings.ToLower(err.Error()), "duplicate") {
				t.Fatalf("error %q", err)
			}
		})
	}
}

func TestUnknownSectionAndKeyAreErrors(t *testing.T) {
	t.Parallel()
	if _, err := Parse([]byte("[global]\nprefix = \"C-a\"\n[mystery]\nx = 1\n"), "t"); err == nil {
		t.Fatal("unknown section should fail")
	}
	if _, err := Parse([]byte("[global]\nprefix = \"C-a\"\nnope = 1\n"), "t"); err == nil {
		t.Fatal("unknown key should fail")
	}
}

func TestInventoryMatchesGeneratedFile(t *testing.T) {
	text := string(DefaultBytes())
	found := map[string]bool{}
	for _, name := range InventoryNames() {
		if strings.Contains(text, name) {
			found[name] = true
		} else {
			t.Errorf("generated file missing %q", name)
		}
	}
	if len(found) != len(Inventory) {
		t.Fatalf("found %d inventory names, want %d", len(found), len(Inventory))
	}
}

func TestHistoryLimitZeroRejected(t *testing.T) {
	t.Parallel()
	base := strings.Replace(string(DefaultBytes()), "history_limit = 1000", "history_limit = 0", 1)
	if _, err := Parse([]byte(base), "t"); err == nil {
		t.Fatal("history_limit 0 should fail")
	}
}

func mustCanon(t *testing.T, key string) string {
	t.Helper()
	cfg, err := DefaultFile()
	if err != nil {
		t.Fatal(err)
	}
	_ = cfg
	// Commands stores canonical key names.
	for _, c := range Inventory {
		if c.DefaultKey == key && c.Bound {
			if got := cfg.Commands[c.Name]; got != "" {
				return got
			}
		}
	}
	return key
}
