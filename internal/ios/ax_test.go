package ios

import (
	"testing"
)

var idbJSON = `[{"AXFrame":"{{0, 0}, {375, 667}}","AXUniqueId":null,"frame":{"y":0,"x":0,"width":375,"height":667},"role_description":"application","AXLabel":" ","content_required":false,"type":"Application","title":null,"help":null,"custom_actions":[],"AXValue":null,"enabled":true,"role":"AXApplication","subrole":null},{"AXFrame":"{{112, 28}, {64, 87.5}}","AXUniqueId":"Photos","frame":{"y":28,"x":112,"width":64,"height":87.5},"role_description":"button","AXLabel":"Photos","content_required":false,"type":"Button","title":null,"help":null,"custom_actions":["Edit mode"],"AXValue":"","enabled":true,"role":"AXButton","subrole":null},{"AXFrame":"{{25, 116}, {64, 87.5}}","AXUniqueId":null,"frame":{"y":116,"x":25,"width":64,"height":87.5},"role_description":"static text","AXLabel":"Some text","content_required":false,"type":"StaticText","title":null,"help":null,"custom_actions":[],"AXValue":null,"enabled":true,"role":"AXStaticText","subrole":null}]`

func TestParseIDBAccessibility(t *testing.T) {
	tree, err := ParseIDBAccessibility(idbJSON)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Nodes) != 3 {
		t.Fatalf("want 3 nodes, got %d", len(tree.Nodes))
	}
	photos := tree.Nodes[1]
	if photos.Role != "button" || photos.Label != "Photos" || photos.Identifier != "Photos" {
		t.Fatalf("bad photos node: %+v", photos)
	}
	if !photos.Targetable {
		t.Fatal("button should be targetable")
	}
	// 112/375 = 0.298..., 64/375 = 0.170...
	if photos.Bounds.X < 0.29 || photos.Bounds.X > 0.31 {
		t.Fatalf("bad normalized x: %v", photos.Bounds.X)
	}
	if tree.Nodes[2].Role != "static-text" {
		t.Fatalf("bad third node: %+v", tree.Nodes[2])
	}
}

func TestParseIDBAccessibilityEmpty(t *testing.T) {
	tree, err := ParseIDBAccessibility("")
	if err != nil {
		t.Fatal(err)
	}
	if tree.Quality != "unavailable" {
		t.Fatalf("want unavailable, got %s", tree.Quality)
	}
}
