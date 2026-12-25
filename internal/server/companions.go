package server

import (
	"net/http"
	"slices"
	"sync"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/event"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

type companionLoad struct{ model, with string }

// companionLoads holds the loadWith loads still to do and, for each model
// that did not fit, the model it was wanted with.
type companionLoads struct {
	mu      sync.Mutex
	pending []companionLoad
	noRoom  map[string]string
}

func (c *companionLoads) add(loads ...companionLoad) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, load := range loads {
		if !slices.Contains(c.pending, load) {
			c.pending = append(c.pending, load)
		}
	}
}

func (c *companionLoads) take() []companionLoad {
	c.mu.Lock()
	defer c.mu.Unlock()
	batch := c.pending
	c.pending = nil
	return batch
}

func (c *companionLoads) setNoRoom(load companionLoad) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.noRoom == nil {
		c.noRoom = map[string]string{}
	}
	c.noRoom[load.model] = load.with
}

// noRoomWith returns the loaded model that modelID last failed to fit next
// to. It is empty once either of them changes state.
func (c *companionLoads) noRoomWith(modelID string, running map[string]process.Status) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	with := c.noRoom[modelID]
	if _, loaded := running[modelID]; loaded || running[with].State != process.StateReady {
		delete(c.noRoom, modelID)
		return ""
	}
	return with
}

// startCompanionLoads loads each model's loadWith list after that model
// becomes ready. Companions load one at a time and only into free memory. One
// that finds another load running waits for the next load to finish.
func (s *Server) startCompanionLoads() {
	if !anyLoadWith(s.cfg.Models) {
		return
	}
	wake := make(chan struct{}, 1)
	cancel := event.On(func(e swaputil.SwapDoneEvent) {
		if e.Ready {
			for _, id := range s.cfg.Models[e.ProcessName].LoadWith {
				s.companions.add(companionLoad{model: id, with: e.ProcessName})
			}
		}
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
			for _, load := range s.companions.take() {
				if s.shutdownCtx.Err() != nil {
					return
				}
				if s.loadCompanion(load) {
					s.companions.add(load)
				}
			}
		}
	}()
}

func anyLoadWith(models map[string]config.ModelConfig) bool {
	for _, model := range models {
		if len(model.LoadWith) > 0 {
			return true
		}
	}
	return false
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
	log := s.logs.ProxyLogs
	if err := s.locks.Check(load.model); err != nil {
		log.Infof("loadWith: skipping %s: %v", load.model, err)
		return false
	}

	status := s.warm(load.model, true)
	ready := s.local.RunningModels()[load.model] == process.StateReady
	switch {
	case s.shutdownCtx.Err() != nil:
		return false
	case !ready && status == http.StatusTooEarly:
		return true
	case ready:
		log.Infof("loadWith: loaded %s with %s", load.model, load.with)
	case status == http.StatusConflict:
		log.Infof("loadWith: not loading %s with %s: it does not fit without unloading another model", load.model, load.with)
		s.companions.setNoRoom(load)
	default:
		log.Warnf("loadWith: failed to load %s with %s (status %d)", load.model, load.with, status)
	}
	event.Emit(swaputil.ModelPreloadedEvent{ModelName: load.model, Success: ready})
	return false
}
