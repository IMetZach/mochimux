package config

// Command is one inventory entry. Name is the config/dispatcher string,
// including flags when the binding is flag-specific.
type Command struct {
	Name       string
	DefaultKey string // empty means unbound
	Bound      bool   // true when the example file leaves the binding active
}

// Inventory is every command the generated config must list. Bound flags
// match config.example.toml: suggested keys that stay commented are Bound=false.
var Inventory = []Command{
	{Name: "new-session"},
	{Name: "attach-session"},
	{Name: "detach-client", DefaultKey: "d", Bound: true},
	{Name: "kill-session"},
	{Name: "rename-session"},
	{Name: "list-sessions"},
	{Name: "choose-tree", DefaultKey: "s", Bound: true},
	{Name: "new-window", DefaultKey: "c", Bound: true},
	{Name: "next-window", DefaultKey: "n", Bound: true},
	{Name: "previous-window", DefaultKey: "p", Bound: true},
	{Name: "kill-window", DefaultKey: "&", Bound: true},
	{Name: "rename-window", DefaultKey: ","},
	{Name: "choose-window", DefaultKey: "w", Bound: true},
	{Name: "last-window", DefaultKey: "l"},
	{Name: "split-window -h", DefaultKey: "%", Bound: true},
	{Name: "split-window -v", DefaultKey: "\"", Bound: true},
	{Name: "kill-pane", DefaultKey: "x", Bound: true},
	{Name: "break-pane", DefaultKey: "!"},
	{Name: "join-pane"},
	{Name: "resize-pane -Z", DefaultKey: "z", Bound: true},
	{Name: "select-pane -L", DefaultKey: "Left", Bound: true},
	{Name: "select-pane -R", DefaultKey: "Right", Bound: true},
	{Name: "select-pane -U", DefaultKey: "Up", Bound: true},
	{Name: "select-pane -D", DefaultKey: "Down", Bound: true},
	{Name: "select-pane -t :.+", DefaultKey: "o", Bound: true},
	{Name: "display-panes", DefaultKey: "q"},
	{Name: "copy-mode", DefaultKey: "[", Bound: true},
	{Name: "paste-buffer", DefaultKey: "]", Bound: true},
	{Name: "list-buffers"},
	{Name: "play-notifications", DefaultKey: "N"},
	{Name: "clear-notifications"},
	{Name: "list-notifications"},
	{Name: "command-prompt", DefaultKey: ":", Bound: true},
	{Name: "list-keys", DefaultKey: "?", Bound: true},
	{Name: "source-file"},
	{Name: "show-messages"},
	{Name: "clock-mode"},
}

// InventoryNames returns every inventory command string.
func InventoryNames() []string {
	out := make([]string, len(Inventory))
	for i, c := range Inventory {
		out[i] = c.Name
	}
	return out
}

// ActiveDefaults returns the uncommented default bindings: command → key.
func ActiveDefaults() map[string]string {
	out := make(map[string]string)
	for _, c := range Inventory {
		if c.Bound {
			out[c.Name] = c.DefaultKey
		}
	}
	return out
}

// KnownCommand reports whether name is an inventory command string.
func KnownCommand(name string) bool {
	for _, c := range Inventory {
		if c.Name == name {
			return true
		}
	}
	return false
}
