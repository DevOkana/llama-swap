package main

import (
	"context"
	"sync"
)

type requestDrainGate struct {
	mu       sync.Mutex
	draining bool
	active   int
	changed  chan struct{}
}

func newRequestDrainGate() *requestDrainGate {
	return &requestDrainGate{changed: make(chan struct{})}
}

func (g *requestDrainGate) enter(ctx context.Context) (func(), error) {
	for {
		g.mu.Lock()
		if !g.draining {
			g.active++
			g.mu.Unlock()
			var once sync.Once
			return func() {
				once.Do(func() {
					g.mu.Lock()
					g.active--
					g.signalLocked()
					g.mu.Unlock()
				})
			}, nil
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-changed:
		}
	}
}

// hold makes new requests wait for endDrain without waiting for the active ones.
func (g *requestDrainGate) hold() {
	g.mu.Lock()
	g.draining = true
	g.signalLocked()
	g.mu.Unlock()
}

// drainForReload waits for the old server's active requests to finish. Event
// streams never finish on their own, so one open UI tab would otherwise block
// every request until ctx expires. New requests are held first: a client that
// reconnects its stream at once must reach the next server, not the old one.
func (g *requestDrainGate) drainForReload(ctx context.Context, closeStreams func()) bool {
	g.hold()
	closeStreams()
	return g.beginDrain(ctx)
}

func (g *requestDrainGate) beginDrain(ctx context.Context) bool {
	g.hold()
	for {
		g.mu.Lock()
		if g.active == 0 {
			g.mu.Unlock()
			return true
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return false
		case <-changed:
		}
	}
}

func (g *requestDrainGate) endDrain() {
	g.mu.Lock()
	g.draining = false
	g.signalLocked()
	g.mu.Unlock()
}

func (g *requestDrainGate) signalLocked() {
	close(g.changed)
	g.changed = make(chan struct{})
}
