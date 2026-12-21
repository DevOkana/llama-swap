package main

import (
	"context"
	"testing"
	"time"
)

func TestReload_DrainsBothActiveRequests(t *testing.T) {
	gate := newRequestDrainGate()
	releasePrimary, err := gate.enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	releaseReplica, err := gate.enter(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		done <- gate.beginDrain(ctx)
	}()
	deadline := time.After(time.Second)
	for {
		gate.mu.Lock()
		draining := gate.draining
		gate.mu.Unlock()
		if draining {
			break
		}
		select {
		case <-deadline:
			t.Fatal("drain did not begin")
		default:
			time.Sleep(time.Millisecond)
		}
	}
	releasePrimary()
	select {
	case <-done:
		t.Fatal("drain finished while second request was active")
	default:
	}
	releaseReplica()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("drain failed")
		}
	case <-time.After(time.Second):
		t.Fatal("drain did not complete")
	}
}
