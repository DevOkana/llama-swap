package main

import (
	"context"
	"testing"
	"time"
)

func TestRequestDrainGate_ReloadClosesStreamsFirst(t *testing.T) {
	gate := newRequestDrainGate()
	release, err := gate.enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	reconnected := make(chan func(), 1)
	drained := gate.drainForReload(ctx, func() {
		// The stream ends and its client reconnects immediately.
		go func() {
			next, err := gate.enter(context.Background())
			if err == nil {
				reconnected <- next
			}
		}()
		release()
	})
	if !drained {
		t.Fatal("an open event stream blocked the reload")
	}
	select {
	case <-reconnected:
		t.Fatal("a request entered before the reload finished")
	case <-time.After(20 * time.Millisecond):
	}
	gate.endDrain()
	select {
	case next := <-reconnected:
		next()
	case <-time.After(5 * time.Second):
		t.Fatal("the held request never continued")
	}
}
