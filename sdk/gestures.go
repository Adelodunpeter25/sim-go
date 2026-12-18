package sdk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

// Direction names a scroll or swipe direction.
//
// For Scroll it is the direction content is revealed: ScrollDown shows what is
// below the fold (the finger moves up). For Swipe it is the finger direction.
type Direction string

var (
	Up    Direction = "up"
	Down  Direction = "down"
	Left  Direction = "left"
	Right Direction = "right"
)

// ErrAlertNotFound is returned by Alert when no dialog is on screen.
var ErrAlertNotFound = errors.New("no alert or permission dialog found")

var (
	swipeMs         = 300
	defaultLongHold = 800 * time.Millisecond
	defaultAmount   = 0.6
)

func (d Direction) valid() bool {
	return d == Up || d == Down || d == Left || d == Right
}

func (t Target) empty() bool { return t.Ref == "" && t.Selector == "" && t.Point == nil }

// swipeVector returns the finger path inside r for a finger direction. amount
// is the fraction of the region extent to travel, centered on the region.
func swipeVector(r ax.Rect, finger Direction, amount float64) (x1, y1, x2, y2 float64) {
	if amount <= 0 || amount > 1 {
		amount = defaultAmount
	}
	cx, cy := r.Center()
	dx, dy := r.W*amount/2, r.H*amount/2
	switch finger {
	case Up:
		return cx, cy + dy, cx, cy - dy
	case Down:
		return cx, cy - dy, cx, cy + dy
	case Left:
		return cx + dx, cy, cx - dx, cy
	default: // Right
		return cx - dx, cy, cx + dx, cy
	}
}

func opposite(d Direction) Direction {
	switch d {
	case Up:
		return Down
	case Down:
		return Up
	case Left:
		return Right
	default:
		return Left
	}
}

// screenRegion is the default gesture area: the screen minus edge margins so
// system gestures (back, home, notification shade) are not triggered.
var screenRegion = ax.Rect{X: 0.1, Y: 0.2, W: 0.8, H: 0.6}

// gesture expires the frame, dispatches a normalized swipe, then settles.
func (s *Session) gesture(ctx context.Context, region ax.Rect, finger Direction, amount float64, ms int, opts ActionOptions) (*ActionResult, error) {
	d, err := s.client.Driver(s.platform)
	if err != nil {
		return nil, err
	}
	x1, y1, x2, y2 := swipeVector(region, finger, amount)
	if err := d.SwipeNormalized(ctx, s.id, x1, y1, x2, y2, ms); err != nil {
		return &ActionResult{Applied: false}, err
	}
	return s.afterAction(ctx, true, opts)
}

func (s *Session) regionFor(t Target) (ax.Rect, error) {
	if t.empty() {
		return screenRegion, nil
	}
	n, err := s.resolveTarget(t)
	if err != nil {
		return ax.Rect{}, err
	}
	if t.Point != nil {
		return screenRegion, nil
	}
	return n.Bounds, nil
}

// Scroll scrolls the region of target t (an empty Target means the screen) so
// that content in direction dir is revealed. amount is the fraction of the
// region to travel (0 = 0.6). It expires the ref frame like any action.
func (s *Session) Scroll(ctx context.Context, t Target, dir Direction, amount float64, opts ActionOptions) (*ActionResult, error) {
	if !dir.valid() {
		return nil, fmt.Errorf("invalid direction %q (want up, down, left, right)", dir)
	}
	s.mu.Lock()
	region, err := s.regionFor(t)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.expireFrame()
	s.mu.Unlock()
	return s.gesture(ctx, region, opposite(dir), amount, swipeMs, opts)
}

// Swipe moves a finger across the screen (or target t) in direction dir.
func (s *Session) Swipe(ctx context.Context, t Target, dir Direction, opts ActionOptions) (*ActionResult, error) {
	if !dir.valid() {
		return nil, fmt.Errorf("invalid direction %q (want up, down, left, right)", dir)
	}
	s.mu.Lock()
	region, err := s.regionFor(t)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.expireFrame()
	s.mu.Unlock()
	return s.gesture(ctx, region, dir, 0, swipeMs, opts)
}

// LongPress presses a target for hold (0 = 800ms).
func (s *Session) LongPress(ctx context.Context, t Target, hold time.Duration, opts ActionOptions) (*ActionResult, error) {
	if hold <= 0 {
		hold = defaultLongHold
	}
	s.mu.Lock()
	n, err := s.resolveTarget(t)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.expireFrame()
	s.mu.Unlock()
	d, err := s.client.Driver(s.platform)
	if err != nil {
		return nil, err
	}
	x, y := n.Bounds.Center()
	if err := d.SwipeNormalized(ctx, s.id, x, y, x, y, int(hold/time.Millisecond)); err != nil {
		return &ActionResult{Applied: false}, err
	}
	return s.afterAction(ctx, true, opts)
}

// Back sends the platform back action (Android back button).
func (s *Session) Back(ctx context.Context, opts ActionOptions) (*ActionResult, error) {
	return s.Press(ctx, "back", opts)
}

// onScreen reports whether a node's center is inside the visible screen.
func onScreen(n ax.Node) bool {
	if !n.Bounds.Valid() {
		return false
	}
	x, y := n.Bounds.Center()
	return x >= 0 && x <= 1 && y >= 0 && y <= 1
}

// ScrollTo scrolls in dir (content-reveal direction) until a node matching
// selText is on screen, at most maxScrolls times (0 = 10). It stops early when
// a scroll no longer changes the screen. The returned observation holds a
// fresh full frame in which the match is addressable. ErrTargetNotFound is
// returned if the element never appears.
func (s *Session) ScrollTo(ctx context.Context, selText string, dir Direction, maxScrolls int) (*Observation, error) {
	if !dir.valid() {
		return nil, fmt.Errorf("invalid direction %q (want up, down, left, right)", dir)
	}
	sel, err := ax.ParseSelector(selText)
	if err != nil {
		return nil, err
	}
	if maxScrolls <= 0 {
		maxScrolls = 10
	}
	prev := ""
	for i := 0; ; i++ {
		obs, err := s.Snapshot(ctx)
		if err != nil {
			return nil, err
		}
		for _, n := range obs.Nodes {
			if sel.Matches(n) && onScreen(n) {
				return obs, nil
			}
		}
		sig := treeSig(obs.Nodes)
		if i >= maxScrolls || sig == prev {
			return nil, fmt.Errorf("%w: %s (after %d scrolls)", ErrTargetNotFound, selText, i)
		}
		prev = sig
		if _, err := s.Scroll(ctx, Target{}, dir, 0, ActionOptions{Settle: true, Timeout: 2 * time.Second}); err != nil {
			return nil, err
		}
	}
}

// Alert choices.
var (
	AlertAccept  = "accept"
	AlertDismiss = "dismiss"
)

// AlertInfo describes a detected system or app dialog.
type AlertInfo struct {
	Title   string   `json:"title,omitempty"`
	Buttons []string `json:"buttons"`
}

var (
	acceptWords  = []string{"allow while using", "while using the app", "allow", "ok", "yes", "continue", "accept", "open", "done"}
	dismissWords = []string{"don't allow", "don\u2019t allow", "dont allow", "deny", "cancel", "no", "not now", "dismiss", "close"}
)

// alertButtons finds the buttons of a visible dialog. Android dialogs are
// recognized by their framework resource ids; iOS alerts by an alert/sheet
// container whose bounds contain the buttons.
func alertButtons(nodes []ax.Node) (title string, buttons []ax.Node) {
	for _, n := range nodes {
		id := strings.ToLower(n.Identifier)
		switch {
		case strings.HasSuffix(id, ":id/alerttitle"), strings.HasSuffix(id, "permission_message"):
			if title == "" {
				title = n.Label
			}
		case n.Bounds.Valid() && (strings.HasSuffix(id, ":id/button1") || strings.HasSuffix(id, ":id/button2") ||
			strings.HasSuffix(id, ":id/button3") || (strings.Contains(id, "permission_") && strings.HasSuffix(id, "_button"))):
			buttons = append(buttons, n)
		}
	}
	if len(buttons) > 0 {
		return title, buttons
	}
	for _, c := range nodes {
		if (c.Role == "alert" || c.Role == "sheet" || c.Role == "dialog") && c.Bounds.Valid() {
			for _, n := range nodes {
				if n.Role == "button" && n.Bounds.Valid() && contains(c.Bounds, n.Bounds) {
					buttons = append(buttons, n)
				}
			}
			if len(buttons) > 0 {
				return firstLabelIn(nodes, c.Bounds), buttons
			}
		}
	}
	return "", nil
}

func contains(outer, inner ax.Rect) bool {
	const e = 0.001
	return inner.X >= outer.X-e && inner.Y >= outer.Y-e &&
		inner.X+inner.W <= outer.X+outer.W+e && inner.Y+inner.H <= outer.Y+outer.H+e
}

func firstLabelIn(nodes []ax.Node, r ax.Rect) string {
	for _, n := range nodes {
		if n.Role == "static-text" && n.Label != "" && n.Bounds.Valid() && contains(r, n.Bounds) {
			return n.Label
		}
	}
	return ""
}

func wordIndex(label string, words []string) int {
	l := strings.ToLower(strings.TrimSpace(label))
	for i, w := range words {
		if l == w || strings.HasPrefix(l, w+" ") || strings.HasPrefix(l, w) && len(w) > 3 {
			return i
		}
	}
	return -1
}

// pickAlertButton chooses the button for a choice: "accept", "dismiss", or a
// label substring. Resource ids decide first, then label words.
func pickAlertButton(buttons []ax.Node, choice string) (ax.Node, bool) {
	c := strings.ToLower(strings.TrimSpace(choice))
	if c == AlertAccept || c == AlertDismiss {
		best, bestScore := ax.Node{}, -1
		for _, b := range buttons {
			id := strings.ToLower(b.Identifier)
			score := -1
			switch {
			case strings.Contains(id, "deny"), strings.HasSuffix(id, ":id/button2"):
				if c == AlertDismiss {
					score = 100
				}
			case strings.Contains(id, "permission_allow"), strings.HasSuffix(id, ":id/button1"):
				if c == AlertAccept {
					score = 100
					if strings.Contains(id, "one_time") {
						score = 90
					}
				}
			case wordIndex(b.Label, dismissWords) >= 0:
				if c == AlertDismiss {
					score = 50 - wordIndex(b.Label, dismissWords)
				}
			case wordIndex(b.Label, acceptWords) >= 0:
				if c == AlertAccept {
					score = 50 - wordIndex(b.Label, acceptWords)
				}
			}
			if score > bestScore {
				best, bestScore = b, score
			}
		}
		return best, bestScore >= 0
	}
	for _, b := range buttons {
		if strings.EqualFold(b.Label, choice) {
			return b, true
		}
	}
	for _, b := range buttons {
		if strings.Contains(strings.ToLower(b.Label), c) {
			return b, true
		}
	}
	return ax.Node{}, false
}

// Alert reports the dialog on screen without acting.
func (s *Session) Alert(ctx context.Context) (*AlertInfo, error) {
	s.mu.Lock()
	tree, err := s.snapshotLocked(ctx)
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	title, buttons := alertButtons(tree.Nodes)
	if len(buttons) == 0 {
		return nil, ErrAlertNotFound
	}
	info := &AlertInfo{Title: title}
	for _, b := range buttons {
		info.Buttons = append(info.Buttons, b.Label)
	}
	return info, nil
}

// HandleAlert taps a dialog button. choice is AlertAccept, AlertDismiss, or a
// button label (case-insensitive, substring). It returns ErrAlertNotFound when
// no dialog is showing, and ErrTargetNotFound when the choice matches no button.
func (s *Session) HandleAlert(ctx context.Context, choice string, opts ActionOptions) (*ActionResult, error) {
	if strings.TrimSpace(choice) == "" {
		return nil, fmt.Errorf("empty alert choice (want %q, %q or a button label)", AlertAccept, AlertDismiss)
	}
	s.mu.Lock()
	tree, err := s.snapshotLocked(ctx)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	_, buttons := alertButtons(tree.Nodes)
	if len(buttons) == 0 {
		s.mu.Unlock()
		return nil, ErrAlertNotFound
	}
	btn, ok := pickAlertButton(buttons, choice)
	if !ok {
		s.mu.Unlock()
		return nil, fmt.Errorf("%w: alert button %q", ErrTargetNotFound, choice)
	}
	s.expireFrame()
	s.mu.Unlock()
	if err := s.dispatchTap(ctx, btn); err != nil {
		return &ActionResult{Applied: false}, err
	}
	return s.afterAction(ctx, true, opts)
}
