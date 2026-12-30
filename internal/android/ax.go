package android

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

// Snapshot captures the Android accessibility tree via uiautomator dump.
// It is deliberately bounded: a hung dump is a real failure mode and must
// return an explicit error rather than stall an agent loop.
func (d Driver) Snapshot(ctx context.Context, id string) (ax.Tree, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	type size struct {
		w, h int
		err  error
	}
	sc := make(chan size, 1)
	go func() {
		w, h, err := d.displaySize(ctx, id)
		sc <- size{w, h, err}
	}()
	out, err := adb(ctx, "-s", id, "exec-out", "uiautomator", "dump", "/dev/tty")
	if err != nil {
		return ax.Tree{}, fmt.Errorf("uiautomator dump: %w", err)
	}
	sz := <-sc
	if sz.err != nil {
		return ax.Tree{}, sz.err
	}
	if !bytes.Contains(out, []byte("<hierarchy")) {
		// e.g. "ERROR: could not get idle state." while the UI is animating.
		return ax.Tree{}, fmt.Errorf("uiautomator dump: %s", strings.TrimSpace(string(out)))
	}
	return ParseUIAutomator(bytes.NewReader(out), sz.w, sz.h)
}

// SnapshotWaitsForIdle: uiautomator dump only returns once the UI has sent no
// accessibility event for a second, so one capture is already a settled one.
func (Driver) SnapshotWaitsForIdle() bool { return true }

// TapNormalized taps at normalized coordinates in the current display space.
func (d Driver) TapNormalized(ctx context.Context, id string, x, y float64) error {
	w, h, err := d.DisplaySize(ctx, id)
	if err != nil {
		return err
	}
	return d.Tap(ctx, id, int(x*float64(w)+0.5), int(y*float64(h)+0.5))
}

// SwipeNormalized swipes between normalized points in device pixels.
func (d Driver) SwipeNormalized(ctx context.Context, id string, x1, y1, x2, y2 float64, ms int) error {
	w, h, err := d.DisplaySize(ctx, id)
	if err != nil {
		return err
	}
	px := func(v float64, n int) int { return int(v*float64(n) + 0.5) }
	return d.Swipe(ctx, id, px(x1, w), px(y1, h), px(x2, w), px(y2, h), ms)
}

// DisplaySize returns the device screen size in pixels.
func (d Driver) DisplaySize(ctx context.Context, id string) (int, int, error) {
	return d.displaySize(ctx, id)
}

type cachedSize struct {
	w, h int
	at   time.Time
}

var (
	sizeMu    sync.Mutex
	sizeCache = map[string]cachedSize{}
)

var sizeTTL = 30 * time.Second

func (d Driver) displaySize(ctx context.Context, id string) (int, int, error) {
	sizeMu.Lock()
	c, ok := sizeCache[id]
	sizeMu.Unlock()
	if ok && time.Since(c.at) < sizeTTL {
		return c.w, c.h, nil
	}
	w, h, err := d.queryDisplaySize(ctx, id)
	if err == nil {
		sizeMu.Lock()
		sizeCache[id] = cachedSize{w, h, time.Now()}
		sizeMu.Unlock()
	}
	return w, h, err
}

func (d Driver) queryDisplaySize(ctx context.Context, id string) (int, int, error) {
	out, err := adb(ctx, "-s", id, "shell", "wm", "size")
	if err != nil {
		return 0, 0, fmt.Errorf("wm size: %w", err)
	}
	// "Physical size: 1080x1920" may be followed by "Override size: ...".
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	i := strings.LastIndexByte(line, ' ')
	if i < 0 {
		return 0, 0, fmt.Errorf("wm size: unexpected output %q", line)
	}
	wh := strings.Split(line[i+1:], "x")
	if len(wh) != 2 {
		return 0, 0, fmt.Errorf("wm size: unexpected output %q", line)
	}
	w, e1 := strconv.Atoi(wh[0])
	h, e2 := strconv.Atoi(wh[1])
	if e1 != nil || e2 != nil || w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("wm size: unexpected output %q", line)
	}
	return w, h, nil
}

type uiElement struct {
	Class         string `xml:"class,attr"`
	Text          string `xml:"text,attr"`
	Package       string `xml:"package,attr"`
	ContentDesc   string `xml:"content-desc,attr"`
	ResourceID    string `xml:"resource-id,attr"`
	Checkable     string `xml:"checkable,attr"`
	Checked       string `xml:"checked,attr"`
	Clickable     string `xml:"clickable,attr"`
	Enabled       string `xml:"enabled,attr"`
	Focusable     string `xml:"focusable,attr"`
	Focused       string `xml:"focused,attr"`
	Scrollable    string `xml:"scrollable,attr"`
	LongClickable string `xml:"long-clickable,attr"`
	Password      string `xml:"password,attr"`
	Bounds        string `xml:"bounds,attr"`
}

// ParseUIAutomator parses uiautomator XML into the shared AX model.
// It handles nested nodes by walking the raw token stream for depth.
func ParseUIAutomator(r io.Reader, w, h int) (ax.Tree, error) {
	dec := xml.NewDecoder(r)
	out := ax.Tree{Quality: ax.QualityFull}
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return ax.Tree{}, fmt.Errorf("uiautomator xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "node" {
				e := elementFromAttrs(t.Attr)
				n, err := normalizeAndroid(e, depth, w, h)
				if err != nil {
					return ax.Tree{}, err
				}
				out.Nodes = append(out.Nodes, n)
				depth++
			}
		case xml.EndElement:
			if t.Name.Local == "node" && depth > 0 {
				depth--
			}
		}
	}
	if len(out.Nodes) == 0 {
		out.Quality = ax.QualityUnavailable
		out.Warning = "uiautomator returned no nodes"
	}
	return out, nil
}

func elementFromAttrs(attrs []xml.Attr) uiElement {
	var e uiElement
	for _, a := range attrs {
		v := a.Value
		switch a.Name.Local {
		case "class":
			e.Class = v
		case "text":
			e.Text = v
		case "package":
			e.Package = v
		case "content-desc":
			e.ContentDesc = v
		case "resource-id":
			e.ResourceID = v
		case "checkable":
			e.Checkable = v
		case "checked":
			e.Checked = v
		case "clickable":
			e.Clickable = v
		case "enabled":
			e.Enabled = v
		case "focusable":
			e.Focusable = v
		case "focused":
			e.Focused = v
		case "scrollable":
			e.Scrollable = v
		case "long-clickable":
			e.LongClickable = v
		case "password":
			e.Password = v
		case "bounds":
			e.Bounds = v
		}
	}
	return e
}

func normalizeAndroid(e uiElement, depth, w, h int) (ax.Node, error) {
	n := ax.Node{
		Role:       androidRole(e.Class),
		Label:      e.Text,
		Identifier: e.ResourceID,
		Value:      e.ContentDesc,
		Enabled:    e.Enabled != "false",
		Focused:    e.Focused == "true",
		Password:   e.Password == "true",
		Targetable: e.Clickable == "true" || e.Focusable == "true" || e.Checkable == "true" || e.Scrollable == "true",
		Depth:      depth,
	}
	if n.Label == "" {
		n.Label = e.ContentDesc
	} else if e.ContentDesc != "" && e.ContentDesc != e.Text {
		n.Value = e.ContentDesc
	}
	rect, err := parseBounds(e.Bounds, w, h)
	if err != nil {
		return ax.Node{}, err
	}
	n.Bounds = rect
	return n, nil
}

func androidRole(class string) string {
	lower := strings.ToLower(class)
	switch {
	case strings.Contains(lower, "edittext"):
		return "text-field"
	case strings.Contains(lower, "button"):
		return "button"
	case strings.Contains(lower, "switch"):
		return "switch"
	case strings.Contains(lower, "checkbox"):
		return "checkbox"
	case strings.Contains(lower, "radiobutton"):
		return "radio"
	case strings.Contains(lower, "image"):
		return "image"
	case strings.Contains(lower, "text"):
		return "static-text"
	default:
		return "view"
	}
}

func parseBounds(s string, w, h int) (ax.Rect, error) {
	// bounds="[x1,y1][x2,y2]"
	s = strings.TrimSpace(s)
	if len(s) < 9 || s[0] != '[' {
		return ax.Rect{}, nil
	}
	s = strings.ReplaceAll(s, "][", ",")
	s = strings.Trim(s, "[]")
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return ax.Rect{}, nil
	}
	nums := make([]int, 4)
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil {
			return ax.Rect{}, nil
		}
		nums[i] = v
	}
	if w <= 0 || h <= 0 {
		return ax.Rect{}, nil
	}
	return ax.Rect{
		X: float64(nums[0]) / float64(w),
		Y: float64(nums[1]) / float64(h),
		W: float64(nums[2]-nums[0]) / float64(w),
		H: float64(nums[3]-nums[1]) / float64(h),
	}, nil
}
