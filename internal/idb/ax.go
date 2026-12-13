package idb

import (
	"context"
	"fmt"

	gen "github.com/Adelodunpeter25/sim-go/internal/idb/gen"
)

// AccessibilityInfo returns the companion's accessibility tree as raw JSON.
// Format NESTED (1) requests the structured tree; LEGACY (0) is the older
// point-oriented form. Callers normalize the JSON in internal/ios.
func (s *Session) AccessibilityInfo(ctx context.Context, nested bool) (string, error) {
	format := gen.AccessibilityInfoRequest_LEGACY
	if nested {
		format = gen.AccessibilityInfoRequest_NESTED
	}
	resp, err := s.client.AccessibilityInfo(ctx, &gen.AccessibilityInfoRequest{Format: format})
	if err != nil {
		return "", fmt.Errorf("idb accessibility_info: %w", err)
	}
	return resp.GetJson(), nil
}
