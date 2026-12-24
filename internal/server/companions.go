package server

import (
	"net/http"
	"slices"
	"sync"

	"github.com/mostlygeek/llama-swap/internal/event"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

type companionLoad struct{ model, with string }

// startCompanionLoads loads each model's loadWith list after that model
// becomes ready. Companions load one at a time and only into free memory. One
// that finds another load running waits for the next load to finish.
func (s *Server) startCompanionLoads() {
	wanted := false
	for _, model := range s.cfg.Models {
		wanted = wanted || len(model.LoadWith) > 0
	}
	if !wanted {
		return
	}

	var mu sync.Mutex
	var pending []companionLoad
	wake := make(chan struct{}, 1)
	cancel := event.On(func(e swaputil.SwapDoneEvent) {
		mu.Lock()
		if e.Ready {
			for _, id := range s.cfg.Models[e.ProcessName].LoadWith {
				if load := (companionLoad{model: id, with: e.ProcessName}); !slices.Contains(pending, load) {
					pending = append(pending, load)
				}
			}
		}
		mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
	})

	s.preloadWg.Add(1)
	go func() {
		defer s.preloadWg.Done()
		defer cancel()
		for {
			select {
			case <-s.shutdownCtx.Done():
				return
			case <-wake:
			}
			mu.Lock()
			batch := pending
			pending = nil
			mu.Unlock()
			for _, load := range batch {
				if s.shutdownCtx.Err() != nil {
					return
				}
				if s.loadCompanion(load) {
					mu.Lock()
					if !slices.Contains(pending, load) {
						pending = append(pending, load)
					}
					mu.Unlock()
				}
			}
		}
	}()
}

// loadCompanion reports whether the load should be tried again once the load
// that is running now has finished.
func (s *Server) loadCompanion(load companionLoad) bool {
	running := s.local.RunningModels()
	// Events are shared by every server in the process, so during a reload
	// this one may be about the server being replaced.
	if running[load.with] != process.StateReady {
		return false
	}
	if _, loaded := running[load.model]; loaded {
		return false
	}
	if err := s.locks.Check(load.model); err != nil {
		s.logs.ProxyLogs.Infof("loadWith: skipping %s: %v", load.model, err)
		return false
	}

	status := s.warm(load.model, true)
	switch {
	case s.shutdownCtx.Err() != nil:
		return false
	case s.local.RunningModels()[load.model] == process.StateReady:
		s.logs.ProxyLogs.Infof("loadWith: loaded %s with %s", load.model, load.with)
	case status == http.StatusTooEarly:
		return true
	case status == http.StatusConflict:
		s.logs.ProxyLogs.Infof("loadWith: not loading %s with %s: it does not fit without unloading another model", load.model, load.with)
	default:
		s.logs.ProxyLogs.Warnf("loadWith: failed to load %s with %s (status %d)", load.model, load.with, status)
	}
	return false
}
