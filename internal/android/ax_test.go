package android

import (
	"strings"
	"testing"
)

var uiautomatorXML = `<?xml version='1.0' encoding='UTF-8' standalone='yes'?>
<hierarchy rotation="0">
  <node index="0" text="Save" resource-id="com.example:id/save" class="android.widget.Button" package="com.example" content-desc="" checkable="false" checked="false" clickable="true" enabled="true" focusable="true" focused="false" scrollable="false" long-clickable="false" password="false" bounds="[100,200][500,300]">
    <node index="1" text="Hello" resource-id="com.example:id/title" class="android.widget.TextView" package="com.example" content-desc="" checkable="false" checked="false" clickable="false" enabled="true" focusable="false" focused="false" scrollable="false" long-clickable="false" password="false" bounds="[0,0][1080,100]"/>
  </node>
</hierarchy>`

func TestParseUIAutomator(t *testing.T) {
	tree, err := ParseUIAutomator(strings.NewReader(uiautomatorXML), 1080, 1920)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree.Nodes) != 2 {
		t.Fatalf("want 2 nodes, got %d: %+v", len(tree.Nodes), tree.Nodes)
	}
	save := tree.Nodes[0]
	if save.Role != "button" || save.Label != "Save" || save.Identifier != "com.example:id/save" {
		t.Fatalf("bad save node: %+v", save)
	}
	if !save.Targetable {
		t.Fatal("button should be targetable")
	}
	if save.Bounds.X < 0.09 || save.Bounds.X > 0.1 || save.Bounds.W < 0.36 || save.Bounds.W > 0.38 {
		t.Fatalf("bad normalized bounds: %+v", save.Bounds)
	}
	if tree.Nodes[1].Role != "static-text" {
		t.Fatalf("bad second node: %+v", tree.Nodes[1])
	}
}

func TestParseUIAutomatorEmpty(t *testing.T) {
	tree, err := ParseUIAutomator(strings.NewReader("<hierarchy/>"), 1080, 1920)
	if err != nil {
		t.Fatal(err)
	}
	if tree.Quality != "unavailable" {
		t.Fatalf("want unavailable, got %s", tree.Quality)
	}
}

func TestParseBoundsInvalid(t *testing.T) {
	r, err := parseBounds("garbage", 1080, 1920)
	if err != nil || r.Valid() {
		t.Fatalf("want zero rect, got %+v err=%v", r, err)
	}
}
