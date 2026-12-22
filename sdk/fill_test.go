package sdk

import "testing"

func TestCheckFill(t *testing.T) {
	field := func(label, value string, password bool) []AXNode {
		return []AXNode{{Role: "text-field", Label: label, Value: value, Password: password, Focused: true}}
	}
	cases := []struct {
		name, platform, text string
		nodes                []AXNode
		want                 FillStatus
	}{
		{"exact", "android", "me@x.com", field("me@x.com", "", false), FillVerified},
		{"ios reads value", "ios", "bob", field("Name", "bob", false), FillVerified},
		{"appended", "android", "bob", field("alicebob", "", false), FillMismatch},
		{"label equal is not the ios value", "ios", "Name", field("Name", "x", false), FillMismatch},
		{"phone", "android", "5551234567", field("(555) 123-4567", "", false), FillReformatted},
		{"masked", "android", "abc", field("•••", "", true), FillUnverified},
		{"masked appended", "android", "abc", field("••••••", "", true), FillMismatch},
		{"hint after clearing", "android", "", field("Email", "", false), FillUnverified},
		{"no field", "android", "a", nil, FillUnverified},
	}
	for _, c := range cases {
		got := checkFill(c.platform, c.nodes, AXNode{}, c.text)
		if got.Status != c.want {
			t.Errorf("%s: got %+v, want %s", c.name, got, c.want)
		}
		if c.want == FillUnverified && c.name == "masked" && got.Got != "" {
			t.Errorf("masked value leaked: %q", got.Got)
		}
	}
}
