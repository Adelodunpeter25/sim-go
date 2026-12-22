// Package ax is the shared, transport-independent accessibility model.
//
// Both platform backends (Android uiautomator, iOS idb_companion) normalize
// their native trees into these values. sdk builds sessions, refs and diffs on
// top. No pixels are stored: bounds are normalized 0..1 so an action can be
// mapped back into each platform's coordinate space at dispatch time.
package ax

import (
	"fmt"
	"sort"
	"strings"
)

// Quality is an explicit observation verdict. A sparse tree must be reported,
// never silently treated as complete: callers choose their own fallback.
type Quality string

const (
	QualityFull        Quality = "full"
	QualitySparse      Quality = "sparse"
	QualityUnavailable Quality = "unavailable"
)

// Rect is normalized to the display: 0..1 on both axes.
type Rect struct {
	X, Y, W, H float64
}

// Valid reports whether the rect has positive extent.
func (r Rect) Valid() bool { return r.W > 0 && r.H > 0 }

// Center returns the normalized center point.
func (r Rect) Center() (float64, float64) { return r.X + r.W/2, r.Y + r.H/2 }

// Node is one accessibility element. Ref is a positional token (@eN) minted
// by sdk when a frame is published; backends leave it empty.
type Node struct {
	Ref        string `json:"ref,omitempty"`
	Role       string `json:"role,omitempty"`
	Label      string `json:"label,omitempty"`
	Identifier string `json:"identifier,omitempty"`
	Value      string `json:"value,omitempty"`
	Enabled    bool   `json:"enabled,omitempty"`
	Focused    bool   `json:"focused,omitempty"`
	Password   bool   `json:"password,omitempty"` // value is masked on screen
	Targetable bool   `json:"targetable,omitempty"`
	Bounds     Rect   `json:"bounds,omitempty"`
	Depth      int    `json:"depth,omitempty"`
}

// Tree is one normalized capture before refs are minted.
type Tree struct {
	Quality Quality
	Warning string
	Nodes   []Node
}

// IsInteractive reports the platform-neutral interactive hint used to build
// compact, interactive-first snapshots.
func (n Node) IsInteractive() bool {
	if n.Targetable || n.Focused {
		return true
	}
	switch n.Role {
	case "button", "text-field", "switch", "checkbox", "radio", "slider",
		"link", "tab", "menu-item", "segment", "search-field", "stepper":
		return true
	}
	return false
}

// Selector is a simple field=value predicate. Supported fields: id, text,
// label, role, ref. Multiple terms are ANDed, comma-separated.
type Selector struct {
	Terms map[string]string
}

// ParseSelector parses "id=submit,role=button". Values may be quoted; they are
// trimmed of quotes and whitespace. Empty selectors are rejected.
func ParseSelector(s string) (Selector, error) {
	out := Selector{Terms: map[string]string{}}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.IndexByte(part, '=')
		if i <= 0 {
			return Selector{}, fmt.Errorf("invalid selector term %q (want field=value)", part)
		}
		key := strings.ToLower(strings.TrimSpace(part[:i]))
		val := strings.Trim(strings.TrimSpace(part[i+1:]), "\"'")
		switch key {
		case "id", "text", "label", "role", "ref":
		default:
			return Selector{}, fmt.Errorf("unsupported selector field %q (want id,text,label,role,ref)", key)
		}
		if val == "" {
			return Selector{}, fmt.Errorf("selector field %q has empty value", key)
		}
		out.Terms[key] = val
	}
	if len(out.Terms) == 0 {
		return Selector{}, fmt.Errorf("empty selector")
	}
	return out, nil
}

// String renders the selector canonically.
func (s Selector) String() string {
	keys := make([]string, 0, len(s.Terms))
	for k := range s.Terms {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+s.Terms[k])
	}
	return strings.Join(parts, ",")
}

// Matches reports whether n satisfies every term. Matching is case-insensitive
// substrings except ref, which is exact.
func (s Selector) Matches(n Node) bool {
	for k, v := range s.Terms {
		want := strings.ToLower(v)
		var have string
		switch k {
		case "id":
			have = n.Identifier
		case "text":
			have = n.Label
			if !strings.Contains(strings.ToLower(have), want) {
				have = n.Value
			}
		case "label":
			have = n.Label
		case "role":
			have = n.Role
		case "ref":
			return n.Ref == v
		}
		if k == "ref" {
			continue
		}
		if !strings.Contains(strings.ToLower(have), want) {
			return false
		}
	}
	return true
}

// Render produces a compact text view of the nodes: one line per element,
// interactive elements first. It is intentionally token-cheap: no geometry,
// no wrappers, one label per node.
func Render(nodes []Node, limit int) string {
	ordered := make([]Node, 0, len(nodes))
	// Contentless wrappers (no label, value or identifier) are not useful to a
	// model and dominate Android trees. They stay in Nodes for targeting but
	// are omitted from the compact text view.
	visible := func(n Node) bool {
		if n.IsInteractive() || n.Label != "" || n.Value != "" {
			return true
		}
		// A bare resource-id on a non-interactive view is structural noise.
		return n.Identifier != "" && n.Targetable
	}
	for _, n := range nodes {
		if visible(n) && n.IsInteractive() {
			ordered = append(ordered, n)
		}
	}
	for _, n := range nodes {
		if visible(n) && !n.IsInteractive() {
			ordered = append(ordered, n)
		}
	}
	if limit > 0 && len(ordered) > limit {
		ordered = ordered[:limit]
	}
	var b strings.Builder
	for _, n := range ordered {
		b.WriteString(n.Ref)
		b.WriteByte(' ')
		b.WriteByte('[')
		b.WriteString(n.Role)
		b.WriteByte(']')
		if n.Label != "" {
			b.WriteString(" \"" + n.Label + "\"")
		}
		if n.Identifier != "" && n.Identifier != n.Label {
			b.WriteString(" id=" + n.Identifier)
		}
		if n.Value != "" && n.Value != n.Label {
			b.WriteString(" value=" + n.Value)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
