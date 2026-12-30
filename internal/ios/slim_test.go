package ios

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestForEachLabelRunsAll(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	err := forEachLabel(context.Background(), []string{"a", "b", "c", "d", "e"}, 2, func(_ context.Context, l string) error {
		mu.Lock()
		defer mu.Unlock()
		seen[l]++
		return nil
	})
	if err != nil || len(seen) != 5 {
		t.Fatalf("err=%v seen=%v", err, seen)
	}
}

func TestForEachLabelStopsOnError(t *testing.T) {
	boom := errors.New("boom")
	var mu sync.Mutex
	n := 0
	err := forEachLabel(context.Background(), make([]string, 100), 2, func(context.Context, string) error {
		mu.Lock()
		defer mu.Unlock()
		n++
		return boom
	})
	if !errors.Is(err, boom) || n == 100 {
		t.Fatalf("err=%v after %d labels", err, n)
	}
}
