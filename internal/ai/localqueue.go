package ai

import (
	"context"

	"github.com/crate-docs/crate/internal/gate"
)

// newRoleSlots builds one concurrency-1 gate per model role. A call uses the
// gate only when that role's one-at-a-time switch is on. Matching and the
// assistant each have their own slot, so they may run at the same time.
// Vision OCR uses the assistant model, so it waits on the assistant slot.
// The server address is not consulted: a public name can be a tunnel to a
// local box, and a local-looking URL can be a gateway.
func newRoleSlots() map[string]*gate.Gate {
	return map[string]*gate.Gate{
		RoleEmbedding: gate.New(1),
		RoleLanguage:  gate.New(1),
	}
}

func (s *Service) roleSlot(role string) *gate.Gate {
	if s == nil || s.roleSlots == nil {
		return nil
	}
	return s.roleSlots[role]
}

// queuedProvider runs one call at a time on a role's slot. The slot is
// released when the call returns, including errors, panics, timeouts, and
// cancellation. The service HTTP client times out after 90s, so a call that
// stops responding gives the slot back instead of stalling the queue. A
// cancelled waiter leaves the slot for the call that holds it.
type queuedProvider struct {
	inner Provider
	q     *gate.Gate
}

func (p queuedProvider) Name() string { return p.inner.Name() }

func (p queuedProvider) Complete(ctx context.Context, c Completion) (string, error) {
	if p.q == nil {
		return p.inner.Complete(ctx, c)
	}
	if err := p.q.Acquire(ctx); err != nil {
		return "", err
	}
	defer p.q.Release()
	return p.inner.Complete(ctx, c)
}

func (p queuedProvider) Embed(ctx context.Context, model string, texts []string) ([][]float32, error) {
	if p.q == nil {
		return p.inner.Embed(ctx, model, texts)
	}
	if err := p.q.Acquire(ctx); err != nil {
		return nil, err
	}
	defer p.q.Release()
	return p.inner.Embed(ctx, model, texts)
}
