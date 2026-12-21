// Package config holds the in-memory multiplexer settings that Phase 04
// will load from disk. Phase 03 hard-codes the config.example.toml defaults.
package config

// Render is the drawing subset of the example config.
type Render struct {
	StatusPosition  string
	StatusAlign     string
	StatusFormat    string
	PaneBorder      bool
	PaneBorderStyle string
}

const (
	// DefaultStatusFormat matches config.example.toml.
	DefaultStatusFormat = "#{time}  [#{notification_count}]"
	// DefaultStatusPosition is the only v1 position.
	DefaultStatusPosition = "bottom"
	// DefaultStatusAlign is the v1 required alignment.
	DefaultStatusAlign = "right"
	// DefaultPaneBorderStyle is the only v1 border glyph set.
	DefaultPaneBorderStyle = "single"
	// TimeLayout is the #{time} clock format (24-hour HH:MM).
	TimeLayout = "15:04"
)

// DefaultRender returns the example-config drawing defaults.
func DefaultRender() Render {
	return Render{
		StatusPosition:  DefaultStatusPosition,
		StatusAlign:     DefaultStatusAlign,
		StatusFormat:    DefaultStatusFormat,
		PaneBorder:      true,
		PaneBorderStyle: DefaultPaneBorderStyle,
	}
}

// Normalize fills empty fields and clamps unknown values to the v1 defaults.
// Unknown status_position values stay at the bottom. Unknown pane_border_style
// values fall back to single. Left/center alignment may be parsed later; v1
// drawing still right-aligns unless Align is explicitly "left" or "center"
// for tests of the placer.
func (r Render) Normalize() Render {
	d := DefaultRender()
	if r.StatusFormat == "" {
		r.StatusFormat = d.StatusFormat
	}
	if r.StatusPosition != "bottom" {
		r.StatusPosition = d.StatusPosition
	}
	switch r.StatusAlign {
	case "left", "center", "right":
	default:
		r.StatusAlign = d.StatusAlign
	}
	if r.PaneBorderStyle != "single" {
		r.PaneBorderStyle = d.PaneBorderStyle
	}
	return r
}
