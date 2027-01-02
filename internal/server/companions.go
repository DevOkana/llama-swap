package server

import (
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/mostlygeek/llama-swap/internal/event"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

type companionLoad struct{ model, with string }

// companionLoads holds the loadTogether loads still to do and, for each model
// that did not fit, the model it was wanted with.
type companionLoads struct {
	mu      sync.Mutex
	pending []companionLoad
	noRoom  map[string]string

	// brought is when each model loaded as a companion became ready, so that
	// load does not ask for the group again. Only the loader uses it.
	brought map[string]time.Time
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

// companionsOf returns the models that load together with modelID.
func (s *Server) companionsOf(modelID string) []string {
	return slices.DeleteFunc(slices.Clone(s.cfg.LoadTogether[modelID]), func(id string) bool { return id == modelID })
}

// startCompanionLoads loads the rest of a loadTogether group after one member
// becomes ready. Companions load one at a time and only into free memory. One
// that finds another load running waits for the next load to finish.
func (s *Server) startCompanionLoads() {
	if len(s.cfg.LoadTogether) == 0 {
		return
	}
	wake := make(chan struct{}, 1)
	cancel := event.On(func(e swaputil.SwapDoneEvent) {
		if e.Ready {
			for _, id := range s.companionsOf(e.ProcessName) {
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

// loadCompanion reports whether the load should be tried again once the load
// that is running now has finished.
func (s *Server) loadCompanion(load companionLoad) bool {
	running := s.local.RunningStatus()
	with := running[load.with]
	// Events are shared by every server in the process, so during a reload
	// this one may be about the server being replaced.
	if with.State != process.StateReady {
		return false
	}
	if since, found := s.companions.brought[load.with]; found && since.Equal(with.ReadySince) {
		return false
	}
	if _, loaded := running[load.model]; loaded {
		return false
	}
	log := s.logs.ProxyLogs
	if err := s.locks.Check(load.model); err != nil {
		log.Infof("loadTogether: skipping %s: %v", load.model, err)
		return false
	}

	status := s.warm(load.model, true)
	loaded := s.local.RunningStatus()[load.model]
	ready := loaded.State == process.StateReady
	if ready {
		if s.companions.brought == nil {
			s.companions.brought = map[string]time.Time{}
		}
		s.companions.brought[load.model] = loaded.ReadySince
	}
	switch {
	case s.shutdownCtx.Err() != nil:
		return false
	case !ready && status == http.StatusTooEarly:
		return true
	case ready:
		log.Infof("loadTogether: loaded %s with %s", load.model, load.with)
	case status == http.StatusConflict:
		log.Infof("loadTogether: not loading %s with %s: it does not fit without unloading another model", load.model, load.with)
		s.companions.setNoRoom(load)
	default:
		log.Warnf("loadTogether: failed to load %s with %s (status %d)", load.model, load.with, status)
	}
	event.Emit(swaputil.ModelPreloadedEvent{ModelName: load.model, Success: ready})
	return false
}
