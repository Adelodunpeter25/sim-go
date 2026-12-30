package sdk

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Adelodunpeter25/sim-go/internal/android"
	"github.com/Adelodunpeter25/sim-go/internal/ax"
)

// AX quality and node types are re-exported so consumers never import internal.
type AXQuality = ax.Quality

var (
	AXFull        = ax.QualityFull
	AXSparse      = ax.QualitySparse
	AXUnavailable = ax.QualityUnavailable
)

type (
	AXNode   = ax.Node
	AXRect   = ax.Rect
	AXTree   = ax.Tree
	Selector = ax.Selector
)

// Typed errors. hosts match with errors.Is.
var (
	ErrRefExpired            = errors.New("ref frame expired")
	ErrRefGenerationMismatch = errors.New("ref generation mismatch")
	ErrRefNotIssued          = errors.New("ref not issued by current frame")
	ErrAXUnavailable         = errors.New("accessibility tree unavailable")
	ErrAXSparse              = errors.New("accessibility tree sparse")
	ErrTargetAmbiguous       = errors.New("target matches multiple nodes")
	ErrTargetNotFound        = errors.New("target not found")
	ErrTargetOffscreen       = errors.New("target has no usable bounds")
)

// Session is the per-device agent state. Each Session owns exactly one ref
// frame, separate from its latest observation, so a mutation can expire refs
// without an intervening capture being mistaken for fresh authority.
type Session struct {
	client   *Client
	platform string
	id       string

	mu     sync.Mutex
	frame  refFrame
	last   *Observation
	gen    int64
	nextID int
}

type refFrame struct {
	generation int64
	active     bool
	partial    bool            // partial frame: only issued refs, pinned
	scope      map[string]bool // nil = all refs authorized
}

// Observation is a compact AX snapshot. No image bytes, by design.
type Observation struct {
	Generation int64     `json:"generation"`
	Quality    AXQuality `json:"quality"`
	Nodes      []AXNode  `json:"nodes"`
	Warning    string    `json:"warning,omitempty"`
}

// Text renders the observation compactly, interactive nodes first.
func (o *Observation) Text(limit int) string { return ax.Render(o.Nodes, limit) }

// Target is the unified action target. Preference order: ref, selector, point.
type Target struct {
	Ref      string   `json:"ref,omitempty"`
	Selector string   `json:"selector,omitempty"`
	Point    *AXPoint `json:"point,omitempty"`
}

type AXPoint struct {
	X float64 `json:"x"` // normalized 0..1
	Y float64 `json:"y"`
}

func Ref(v string) Target    { return Target{Ref: v} }
func Select(v string) Target { return Target{Selector: v} }
func At(x, y float64) Target { return Target{Point: &AXPoint{X: x, Y: y}} }

// ActionOptions tunes an action. Settle=true waits for the AX tree to stop
// changing after dispatch (two consecutive identical captures, or one where the
// platform itself waits for an idle UI, as Android does), then returns a
// diff with freshly minted refs. Timeout bounds the wait (default 5s); on
// timeout the last capture is returned with Settled=false.
type ActionOptions struct {
	Settle  bool
	Timeout time.Duration
}

// ActionResult is what an action returns. Applied is true when dispatch happened.
// Settled is true only when the UI was observed stable before the timeout.
type ActionResult struct {
	Applied     bool         `json:"applied"`
	Settled     bool         `json:"settled,omitempty"`
	Generation  int64        `json:"generation,omitempty"`
	Diff        *AXDiff      `json:"diff,omitempty"`
	Observation *Observation `json:"observation,omitempty"`
	Fill        *FillCheck   `json:"fill,omitempty"`
}

// AXDiff is the compact settled change set. Added holds nodes that are new,
// Changed holds nodes present before whose value/state changed (both with
// fresh refs). Removed describes vanished nodes as `@old [role] "label"`; the
// old ref is informational only, since it is no longer valid.
type AXDiff struct {
	Added   []AXNode `json:"added,omitempty"`
	Changed []AXNode `json:"changed,omitempty"`
	Removed []string `json:"removed,omitempty"`
}

// Session opens per-device agent state. It resolves the device but does not
// boot it: use Client.Boot first as with all other verbs.
func (c *Client) Session(ctx context.Context, platform, id string) (*Session, error) {
	d, err := c.Driver(platform)
	if err != nil {
		return nil, err
	}
	// Canonicalize: callers may pass an AVD name (Pixel_5_API_35) or the
	// live serial (emulator-5554); drivers need the serial (adb -s).
	canonical, err := c.ResolveID(ctx, platform, id)
	if err != nil {
		// Preserve IsBooted's precise not-booted vs unknown distinction.
		booted, berr := c.IsBooted(ctx, platform, id)
		if berr != nil {
			return nil, berr
		}
		if !booted {
			if died := android.ExitError(id); platform == "android" && died != nil {
				return nil, fmt.Errorf("%s device %q is not booted: %w", platform, id, died)
			}
			return nil, fmt.Errorf("%s device %q is not booted", platform, id)
		}
		return nil, err
	}
	_ = d
	return &Session{client: c, platform: platform, id: canonical}, nil
}

// Snapshot captures a fresh AX tree and activates a full ref frame. Every ref
// in the returned observation is authorized for mutation until the next action.
func (s *Session) Snapshot(ctx context.Context) (*Observation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tree, err := s.snapshotRetryLocked(ctx)
	if err != nil {
		return nil, err
	}
	obs, err := s.publishLocked(tree, nil)
	if err != nil {
		return nil, err
	}
	return obs, nil
}

// Find returns nodes matching a selector. It activates a PARTIAL frame: only
// the returned refs are authorized for mutation, and only at its generation.
func (s *Session) Find(ctx context.Context, selText string) (*Observation, error) {
	sel, err := ax.ParseSelector(selText)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tree, err := s.snapshotRetryLocked(ctx)
	if err != nil {
		return nil, err
	}
	var matches []ax.Node
	for _, n := range tree.Nodes {
		if sel.Matches(n) {
			matches = append(matches, n)
		}
	}
	if len(matches) == 0 {
		// An empty partial result does not supersede existing authority.
		return &Observation{Generation: s.gen, Quality: tree.Quality, Warning: "no matches"}, nil
	}
	tree.Nodes = matches
	return s.publishLocked(tree, nil)
}

// snapshotAttempts bounds direct captures: uiautomator routinely fails with
// "could not get idle state" while the UI animates.
const snapshotAttempts = 3

func (s *Session) snapshotRetryLocked(ctx context.Context) (tree ax.Tree, err error) {
	for attempt := 1; ; attempt++ {
		tree, err = s.snapshotLocked(ctx)
		if err == nil {
			return tree, nil
		}
		if attempt == snapshotAttempts {
			return tree, fmt.Errorf("%w (failed %d times; take a screenshot instead)", err, attempt)
		}
		select {
		case <-ctx.Done():
			return tree, err
		case <-time.After(time.Duration(attempt) * settleInterval):
		}
	}
}

func (s *Session) snapshotLocked(ctx context.Context) (ax.Tree, error) {
	d, err := s.client.Driver(s.platform)
	if err != nil {
		return ax.Tree{}, err
	}
	tree, err := d.Snapshot(ctx, s.id)
	if err != nil {
		return ax.Tree{}, fmt.Errorf("%s snapshot: %w", s.platform, err)
	}
	// A sparse tree is returned, not silently treated as a failure: callers
	// decide their own fallback. Mark it explicitly so it is never mistaken
	// for a complete authoritative frame.
	if tree.Quality == "" {
		tree.Quality = ax.QualityFull
	}
	return tree, nil
}

// publishLocked mints refs, advances the generation and installs a new frame.
// If only is non-nil the frame authorizes exactly those ref bodies.
func (s *Session) publishLocked(tree ax.Tree, only map[string]bool) (*Observation, error) {
	s.gen++
	nodes := make([]ax.Node, len(tree.Nodes))
	scope := make(map[string]bool, len(tree.Nodes))
	for i, n := range tree.Nodes {
		s.nextID++
		n.Ref = fmt.Sprintf("@e%d", s.nextID)
		nodes[i] = n
		scope[n.Ref] = true
	}
	partial := only != nil
	if only != nil {
		filtered := make(map[string]bool, len(only))
		for r := range only {
			filtered[r] = true
		}
		scope = filtered
	}
	s.frame = refFrame{generation: s.gen, active: true, partial: partial, scope: scope}
	obs := &Observation{Generation: s.gen, Quality: tree.Quality, Nodes: nodes, Warning: tree.Warning}
	s.last = obs
	return obs, nil
}

// parseRef strips an optional -sN pin and returns the body and generation.
func parseRef(ref string) (string, int64, bool) {
	if len(ref) < 2 || ref[0] != '@' {
		return ref, 0, false
	}
	for i := len(ref) - 1; i > 0; i-- {
		if ref[i] == '-' && i+1 < len(ref) && ref[i+1] == 's' {
			var g int64
			if _, err := fmt.Sscanf(ref[i+2:], "%d", &g); err == nil {
				return ref[:i], g, true
			}
			return ref, 0, false
		}
	}
	return ref, 0, false
}

// admitRef enforces the frame rules in order: expired, generation mismatch,
// partial frame with plain ref, unissued ref.
func (s *Session) admitRef(ref string) (ax.Node, error) {
	body, pinned, hasPin := parseRef(ref)
	f := s.frame
	if !f.active {
		return ax.Node{}, fmt.Errorf("%w: %s (capture a fresh snapshot)", ErrRefExpired, ref)
	}
	if hasPin && pinned != f.generation {
		return ax.Node{}, fmt.Errorf("%w: %s is from generation %d, current %d", ErrRefGenerationMismatch, ref, pinned, f.generation)
	}
	if f.partial && !hasPin {
		return ax.Node{}, fmt.Errorf("%w: %s needs a pinned ref from its issuing result", ErrRefNotIssued, ref)
	}
	if f.partial && !f.scope[body] {
		return ax.Node{}, fmt.Errorf("%w: %s was not issued by generation %d", ErrRefNotIssued, ref, f.generation)
	}
	if s.last != nil {
		for _, n := range s.last.Nodes {
			if n.Ref == body {
				return n, nil
			}
		}
	}
	return ax.Node{}, fmt.Errorf("%w: %s not in current observation", ErrTargetNotFound, ref)
}

// resolveTarget finds the authorized node for a target. Point targets do not
// require a frame and carry normalized coordinates directly.
func (s *Session) resolveTarget(t Target) (ax.Node, error) {
	if t.Point != nil {
		return ax.Node{Bounds: ax.Rect{X: t.Point.X, Y: t.Point.Y, W: 0.0001, H: 0.0001}}, nil
	}
	if t.Ref != "" {
		n, err := s.admitRef(t.Ref)
		if err != nil {
			return ax.Node{}, err
		}
		if !n.Bounds.Valid() {
			return ax.Node{}, ErrTargetOffscreen
		}
		return n, nil
	}
	if t.Selector == "" {
		return ax.Node{}, fmt.Errorf("empty target (want ref, selector or point)")
	}
	sel, err := ax.ParseSelector(t.Selector)
	if err != nil {
		return ax.Node{}, err
	}
	if s.last == nil {
		return ax.Node{}, fmt.Errorf("no observation; call Snapshot first")
	}
	var found []ax.Node
	for _, n := range s.last.Nodes {
		if sel.Matches(n) {
			found = append(found, n)
		}
	}
	if len(found) == 0 {
		return ax.Node{}, fmt.Errorf("%w: %s", ErrTargetNotFound, t.Selector)
	}
	if len(found) > 1 {
		return ax.Node{}, fmt.Errorf("%w: %s matched %d nodes; use a ref", ErrTargetAmbiguous, t.Selector, len(found))
	}
	if !found[0].Bounds.Valid() {
		return ax.Node{}, ErrTargetOffscreen
	}
	return found[0], nil
}

// expireFrame is called at the side-effect seam: after all guards pass, before
// dispatch. No success-only rollback: an ambiguous failure still expires.
func (s *Session) expireFrame() {
	s.frame.active = false
}

// dispatchTap sends a normalized center to the platform driver.
func (s *Session) dispatchTap(ctx context.Context, n ax.Node) error {
	d, err := s.client.Driver(s.platform)
	if err != nil {
		return err
	}
	x, y := n.Bounds.Center()
	return d.TapNormalized(ctx, s.id, x, y)
}

// Tap resolves a target and taps it. Prefer refs over selectors over points.
func (s *Session) Tap(ctx context.Context, t Target, opts ActionOptions) (*ActionResult, error) {
	s.mu.Lock()
	n, err := s.resolveTarget(t)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.expireFrame()
	s.mu.Unlock()

	if err := s.dispatchTap(ctx, n); err != nil {
		return &ActionResult{Applied: false}, err
	}
	return s.afterAction(ctx, true, opts)
}

// Fill taps a target and replaces its contents with text. It expires the frame
// once, before the first side effect. With Settle set, ActionResult.Fill
// reports what the field shows afterwards.
func (s *Session) Fill(ctx context.Context, t Target, text string, opts ActionOptions) (*ActionResult, error) {
	s.mu.Lock()
	n, err := s.resolveTarget(t)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	// A point target carries no text, so take it from the node under it.
	current := n
	if t.Point != nil && s.last != nil {
		if f, ok := findField(s.last.Nodes, n); ok {
			current = f
		}
	}
	s.expireFrame()
	s.mu.Unlock()

	if err := s.dispatchTap(ctx, n); err != nil {
		return &ActionResult{Applied: false}, err
	}
	if err := s.client.ClearText(ctx, s.platform, s.id, fieldLength(current)); err != nil {
		return &ActionResult{Applied: true}, fmt.Errorf("clear field: %w", err)
	}
	if text != "" {
		if err := s.client.Type(ctx, s.platform, s.id, text); err != nil {
			return &ActionResult{Applied: true}, err
		}
	}
	res, err := s.afterAction(ctx, true, opts)
	if err == nil && res.Observation != nil {
		res.Fill = checkFill(s.platform, res.Observation.Nodes, n, text)
	}
	return res, err
}

// Press sends a hardware/soft button. It expires the frame at dispatch.
func (s *Session) Press(ctx context.Context, button string, opts ActionOptions) (*ActionResult, error) {
	s.mu.Lock()
	s.expireFrame()
	s.mu.Unlock()
	if err := s.client.Press(ctx, s.platform, s.id, button); err != nil {
		return &ActionResult{Applied: false}, err
	}
	return s.afterAction(ctx, true, opts)
}

var (
	settleInterval = 150 * time.Millisecond
	settleDefault  = 5 * time.Second
)

// treeSig fingerprints what an agent can observe, so two equal signatures mean
// the UI stopped changing.
func treeSig(nodes []ax.Node) string {
	var b strings.Builder
	for _, n := range nodes {
		fmt.Fprintf(&b, "%s|%s|%s|%s|%t|%t|%.3f,%.3f,%.3f,%.3f\n", n.Role, n.Label, n.Identifier, n.Value,
			n.Enabled, n.Focused, n.Bounds.X, n.Bounds.Y, n.Bounds.W, n.Bounds.H)
	}
	return b.String()
}

// idleSnapshotter is implemented by drivers whose Snapshot itself waits until
// the UI stops changing, so a second capture proves nothing more.
type idleSnapshotter interface{ SnapshotWaitsForIdle() bool }

func (s *Session) snapshotSettles() bool {
	d, err := s.client.Driver(s.platform)
	if err != nil {
		return false
	}
	i, ok := d.(idleSnapshotter)
	return ok && i.SnapshotWaitsForIdle()
}

// settleTree polls until two consecutive captures match (one is enough if the
// driver's capture waits for an idle UI) or the timeout hits.
// It always returns at least one capture; settled reports stability.
func (s *Session) settleTree(ctx context.Context, timeout time.Duration) (ax.Tree, bool, error) {
	if timeout <= 0 {
		timeout = settleDefault
	}
	deadline := time.Now().Add(timeout)
	var prev string
	havePrev := false
	once := s.snapshotSettles()
	var tree ax.Tree
	var lastErr error
	for {
		s.mu.Lock()
		t, err := s.snapshotLocked(ctx)
		s.mu.Unlock()
		switch {
		case err != nil:
			// Transient capture failures (e.g. uiautomator "could not get idle
			// state" mid-animation) mean the UI is not stable yet: keep polling.
			lastErr = err
			havePrev = false
		case t.Quality == ax.QualityUnavailable && len(t.Nodes) == 0:
			lastErr = ErrAXUnavailable
			havePrev = false
		default:
			tree, lastErr = t, nil
			if once {
				return tree, true, nil
			}
			sig := treeSig(t.Nodes)
			if havePrev && sig == prev {
				return tree, true, nil
			}
			prev, havePrev = sig, true
		}
		if !time.Now().Add(settleInterval).Before(deadline) {
			if len(tree.Nodes) == 0 && lastErr != nil {
				return ax.Tree{}, false, lastErr
			}
			return tree, false, nil
		}
		select {
		case <-ctx.Done():
			return tree, false, ctx.Err()
		case <-time.After(settleInterval):
		}
	}
}

// afterAction waits for the UI to settle when requested and computes a diff.
func (s *Session) afterAction(ctx context.Context, applied bool, opts ActionOptions) (*ActionResult, error) {
	res := &ActionResult{Applied: applied}
	if !opts.Settle {
		return res, nil
	}
	tree, settled, err := s.settleTree(ctx, opts.Timeout)
	if err != nil {
		return res, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	oldNodes := []ax.Node(nil)
	if s.last != nil {
		oldNodes = s.last.Nodes
	}
	obs, err := s.publishLocked(tree, nil)
	if err != nil {
		return res, err
	}
	res.Settled = settled
	res.Generation = obs.Generation
	res.Diff = diffAX(oldNodes, obs.Nodes)
	res.Observation = obs
	return res, nil
}

func nodeKeys(nodes []ax.Node) []string {
	seen := map[string]int{}
	keys := make([]string, len(nodes))
	for i, n := range nodes {
		k := n.Role + "|" + n.Label + "|" + n.Identifier
		keys[i] = fmt.Sprintf("%s#%d", k, seen[k])
		seen[k]++
	}
	return keys
}

// diffAX matches nodes by role|label|id plus occurrence ordinal, so duplicate
// controls are tracked separately. newNodes carry the freshly minted refs.
func diffAX(old, newNodes []ax.Node) *AXDiff {
	d := &AXDiff{}
	oldKeys, newKeys := nodeKeys(old), nodeKeys(newNodes)
	oldMap := make(map[string]ax.Node, len(old))
	for i, n := range old {
		oldMap[oldKeys[i]] = n
	}
	seen := make(map[string]bool, len(newNodes))
	for i, n := range newNodes {
		seen[newKeys[i]] = true
		o, ok := oldMap[newKeys[i]]
		switch {
		case !ok:
			d.Added = append(d.Added, n)
		case o.Value != n.Value || o.Enabled != n.Enabled || o.Focused != n.Focused:
			d.Changed = append(d.Changed, n)
		}
	}
	for i, n := range old {
		if !seen[oldKeys[i]] {
			d.Removed = append(d.Removed, strings.TrimSpace(fmt.Sprintf("%s [%s] %q", n.Ref, n.Role, n.Label)))
		}
	}
	return d
}

// Wait polls AX until cond matches (or timeout). No screenshots involved.
func (s *Session) Wait(ctx context.Context, selText string, timeout time.Duration) (*Observation, error) {
	sel, err := ax.ParseSelector(selText)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var lastErr error
	for {
		obs, err := s.Snapshot(ctx)
		if err == nil {
			for _, n := range obs.Nodes {
				if sel.Matches(n) {
					return obs, nil
				}
			}
			lastErr = ErrTargetNotFound
		} else {
			lastErr = err
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, fmt.Errorf("wait %s timed out: %w", selText, lastErr)
			}
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// Assert checks a selector against the current AX state without mutating.
func (s *Session) Assert(ctx context.Context, selText string) error {
	sel, err := ax.ParseSelector(selText)
	if err != nil {
		return err
	}
	obs, err := s.Snapshot(ctx)
	if err != nil {
		return err
	}
	for _, n := range obs.Nodes {
		if sel.Matches(n) {
			return nil
		}
	}
	return fmt.Errorf("%w: %s", ErrTargetNotFound, selText)
}

// Current returns the last observation (read-only copy).
func (s *Session) Current() *Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}
