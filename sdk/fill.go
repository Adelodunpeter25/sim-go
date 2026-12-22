package sdk

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// FillStatus is the outcome of reading a field back after Fill. It is a report,
// not an error: apps may legitimately rewrite input.
type FillStatus string

const (
	FillVerified    FillStatus = "verified"    // field shows exactly the text
	FillReformatted FillStatus = "reformatted" // same letters and digits, different punctuation or case
	FillMismatch    FillStatus = "mismatch"    // field shows something else
	FillUnverified  FillStatus = "unverified"  // masked or not found
)

// FillCheck describes the field after Fill. Got is never set for masked fields.
type FillCheck struct {
	Status FillStatus `json:"status"`
	Got    string     `json:"got,omitempty"`
}

// fieldText returns a field's contents: uiautomator reports them as the text
// (our Label, with Value holding the content description), idb as AXValue.
func fieldText(platform string, n AXNode) string {
	if platform == "ios" {
		return n.Value
	}
	return n.Label
}

func fieldLength(n AXNode) int {
	return max(utf8.RuneCountInString(n.Label), utf8.RuneCountInString(n.Value))
}

// findField picks the text field that was filled: the focused one, else the
// one under the target's center (the keyboard may have shifted the layout).
func findField(nodes []AXNode, target AXNode) (AXNode, bool) {
	x, y := target.Bounds.Center()
	var under *AXNode
	for i, n := range nodes {
		if n.Role != "text-field" {
			continue
		}
		if n.Focused {
			return n, true
		}
		b := n.Bounds
		if x >= b.X && x <= b.X+b.W && y >= b.Y && y <= b.Y+b.H {
			under = &nodes[i]
		}
	}
	if under == nil {
		return AXNode{}, false
	}
	return *under, true
}

func masked(s string) bool {
	return s != "" && strings.Trim(s, "•●*") == ""
}

func alnum(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

func checkFill(platform string, nodes []AXNode, target AXNode, text string) *FillCheck {
	n, ok := findField(nodes, target)
	if !ok {
		return &FillCheck{Status: FillUnverified}
	}
	got := fieldText(platform, n)
	if n.Password || masked(got) {
		// Only the length of a mask is meaningful; it catches appended text.
		if masked(got) && utf8.RuneCountInString(got) != utf8.RuneCountInString(text) {
			return &FillCheck{Status: FillMismatch}
		}
		return &FillCheck{Status: FillUnverified}
	}
	if got == text {
		return &FillCheck{Status: FillVerified}
	}
	// An emptied field often reports its hint as text.
	if text == "" {
		return &FillCheck{Status: FillUnverified, Got: got}
	}
	if a := alnum(text); a != "" && alnum(got) == a {
		return &FillCheck{Status: FillReformatted, Got: got}
	}
	return &FillCheck{Status: FillMismatch, Got: got}
}
