// SPDX-License-Identifier: Apache-2.0

package remote

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

// FakeWaits makes every wait between two attempts instant until the test ends.
// The returned function lists the waits that were asked for.
func FakeWaits(t *testing.T) func() []time.Duration {
	t.Helper()
	var mu sync.Mutex
	var waits []time.Duration
	original := sleep
	t.Cleanup(func() { sleep = original })
	sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, d)
		return ctx.Err()
	}
	return func() []time.Duration {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(waits)
	}
}
