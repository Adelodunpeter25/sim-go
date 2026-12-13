package ax

import (
	"strings"
	"testing"
)

func TestParseSelector(t *testing.T) {
	s, err := ParseSelector("id=submit, role=button")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Terms) != 2 || s.Terms["id"] != "submit" || s.Terms["role"] != "button" {
		t.Fatalf("bad selector: %+v", s)
	}
	if _, err := ParseSelector("bogus=x"); err == nil {
		t.Fatal("expected error for unsupported field")
	}
	if _, err := ParseSelector(""); err == nil {
		t.Fatal("expected error for empty selector")
	}
}

func TestSelectorMatches(t *testing.T) {
	s := Selector{Terms: map[string]string{"label": "save", "role": "button"}}
	n := Node{Role: "button", Label: "Save changes"}
	if !s.Matches(n) {
		t.Fatal("expected match")
	}
	if s.Matches(Node{Role: "text-field", Label: "Save changes"}) {
		t.Fatal("role should not match")
	}
}

func TestRenderCompactAndInteractiveFirst(t *testing.T) {
	nodes := []Node{
		{Ref: "@e1", Role: "static-text", Label: "Header"},
		{Ref: "@e2", Role: "button", Label: "Save"},
	}
	out := Render(nodes, 10)
	if !strings.HasPrefix(out, "@e2 [button]") {
		t.Fatalf("interactive node should come first: %q", out)
	}
	if strings.Count(out, "\n") != 2 {
		t.Fatalf("expected 2 lines: %q", out)
	}
}

func TestRenderLimit(t *testing.T) {
	nodes := []Node{
		{Ref: "@e1", Role: "button", Label: "A"},
		{Ref: "@e2", Role: "button", Label: "B"},
	}
	out := Render(nodes, 1)
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("limit not applied: %q", out)
	}
}
