// Package gate bounds how many heavy maintenance tasks (integrity scrubs,
// backups, sidecar rebuilds) run at once. In low-resource mode only one runs
// at a time so a small machine is never asked to hash and compress together.
package gate

import "context"

// Gate is a counting semaphore.
type Gate struct{ sem chan struct{} }

// New returns a Gate admitting n concurrent holders (minimum 1).
func New(n int) *Gate {
	if n < 1 {
		n = 1
	}
	return &Gate{sem: make(chan struct{}, n)}
}

// ForMode returns the shared gate for the resource mode.
func ForMode(lowResource bool) *Gate {
	if lowResource {
		return New(1)
	}
	return New(2)
}

// Acquire waits for a slot or the context to end.
func (g *Gate) Acquire(ctx context.Context) error {
	select {
	case g.sem <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Release frees a slot taken by Acquire.
func (g *Gate) Release() { <-g.sem }

// Cap returns the number of slots.
func (g *Gate) Cap() int { return cap(g.sem) }
