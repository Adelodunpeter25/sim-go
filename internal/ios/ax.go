package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
	"github.com/Adelodunpeter25/sim-go/internal/idb"
)

// TapNormalized taps at normalized coordinates. Driver.Tap expects video
// pixels, so multiply by the companion's reported pixels-per-point scale.
func (d Driver) TapNormalized(ctx context.Context, udid string, x, y float64) error {
	return withSession(ctx, udid, func(s *idb.Session) error {
		w, h := s.Points()
		return s.Tap(ctx, x*w, y*h)
	})
}

// DisplaySize returns the simulator screen size in points, taken from the
// companion's target description when available, else a standard iPhone frame.
func (d Driver) DisplaySize(ctx context.Context, udid string) (int, int, error) {
	var w, h int
	err := withSession(ctx, udid, func(s *idb.Session) error {
		if sd := s.Desc.GetTargetDescription().GetScreenDimensions(); sd != nil {
			w = int(sd.WidthPoints)
			h = int(sd.HeightPoints)
			if w <= 0 || h <= 0 {
				w, h = int(sd.Width), int(sd.Height)
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	if w <= 0 || h <= 0 {
		w, h = 375, 667
	}
	return w, h, nil
}

// Snapshot captures the iOS accessibility tree through the pooled companion.
// idb_companion's describe-all returns a flat JSON array of AX entries in
// traversal order (LEGACY format). NESTED is available via idb.Session but
// the pinned companion's stable, documented contract is the flat form.
func (d Driver) Snapshot(ctx context.Context, udid string) (ax.Tree, error) {
	var tree ax.Tree
	err := withSession(ctx, udid, func(s *idb.Session) error {
		raw, err := s.AccessibilityInfo(ctx, false)
		if err != nil {
			return err
		}
		tree, err = ParseIDBAccessibility(raw)
		return err
	})
	if err != nil {
		return ax.Tree{}, err
	}
	return tree, nil
}

// idbAXFrame is the "frame" object in idb's JSON.
type idbAXFrame struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// idbAXEntry is one element from idb ui describe-all.
type idbAXEntry struct {
	Frame         idbAXFrame `json:"frame"`
	Role          string     `json:"role"`
	RoleDesc      string     `json:"role_description"`
	Type          string     `json:"type"`
	Label         string     `json:"AXLabel"`
	UniqueID      string     `json:"AXUniqueId"`
	Value         string     `json:"AXValue"`
	Enabled       bool       `json:"enabled"`
	Title         string     `json:"title"`
	Help          string     `json:"help"`
	CustomActions []string   `json:"custom_actions"`
}

// ParseIDBAccessibility normalizes idb's JSON into the shared AX model.
func ParseIDBAccessibility(raw string) (ax.Tree, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return ax.Tree{Quality: ax.QualityUnavailable, Warning: "idb returned no accessibility data"}, nil
	}
	var entries []idbAXEntry
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return ax.Tree{}, fmt.Errorf("idb accessibility json: %w", err)
	}
	out := ax.Tree{Quality: ax.QualityFull}
	// idb's frames are in points. Normalize by the application's root frame,
	// which is always the first entry (AXApplication) and covers the screen.
	vw, vh := 0.0, 0.0
	if len(entries) > 0 {
		vw, vh = entries[0].Frame.Width, entries[0].Frame.Height
	}
	for _, e := range entries {
		n := ax.Node{
			Role:       iosRole(e.Role, e.RoleDesc, e.Type),
			Label:      firstNonEmpty(e.Label, e.Title, e.Help),
			Identifier: e.UniqueID,
			Value:      e.Value,
			Enabled:    e.Enabled,
			Targetable: isIOSTargetable(e),
		}
		if vw > 0 && vh > 0 {
			n.Bounds = ax.Rect{
				X: e.Frame.X / vw,
				Y: e.Frame.Y / vh,
				W: e.Frame.Width / vw,
				H: e.Frame.Height / vh,
			}
		}
		out.Nodes = append(out.Nodes, n)
	}
	if len(out.Nodes) == 0 {
		out.Quality = ax.QualityUnavailable
		out.Warning = "idb returned an empty accessibility tree"
	}
	return out, nil
}

func isIOSTargetable(e idbAXEntry) bool {
	switch e.Role {
	case "AXButton", "AXTextField", "AXTextView", "AXSwitch", "AXCheckBox",
		"AXRadioButton", "AXSlider", "AXLink", "AXTabButton", "AXSegmentedControl",
		"AXSearchField", "AXStepper", "AXPopUpButton":
		return true
	}
	return len(e.CustomActions) > 0
}

func iosRole(role, desc, typ string) string {
	switch role {
	case "AXButton":
		return "button"
	case "AXTextField", "AXTextView", "AXSearchField":
		return "text-field"
	case "AXStaticText":
		return "static-text"
	case "AXSwitch":
		return "switch"
	case "AXCheckBox":
		return "checkbox"
	case "AXRadioButton":
		return "radio"
	case "AXSlider":
		return "slider"
	case "AXLink":
		return "link"
	case "AXTabButton":
		return "tab"
	case "AXSegmentedControl":
		return "segment"
	case "AXStepper":
		return "stepper"
	case "AXImage":
		return "image"
	case "AXApplication":
		return "application"
	case "AXGroup":
		return "group"
	}
	if desc != "" {
		return strings.ToLower(desc)
	}
	if typ != "" {
		return strings.ToLower(typ)
	}
	return "view"
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
