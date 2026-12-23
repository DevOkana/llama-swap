package server

import (
	"context"
	"time"

	"github.com/mostlygeek/llama-swap/internal/perf"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

// Activity rows are written as they happen. What the process only holds in
// memory is written on this interval and at shutdown, so a crash loses at most
// one interval.
const persistEvery = 5 * time.Minute

const (
	perfHistoryKey    = "performance.history"
	placementTimesKey = "placement.times"
)

type learner interface {
	Learned(context.Context) (map[string]scheduler.LearnedTimes, error)
	RestoreLearned(context.Context, map[string]scheduler.LearnedTimes) error
}

// restoreState loads what an earlier process saved. A failure only costs
// starting without it.
func (s *Server) restoreState(ctx context.Context) {
	if l, ok := s.local.(learner); ok {
		var times map[string]scheduler.LearnedTimes
		found, err := s.store.KeyValue().Get(ctx, placementTimesKey, &times)
		if err == nil && found {
			err = l.RestoreLearned(ctx, times)
		}
		if err != nil {
			s.logs.ProxyLogs.Warnf("placement times not restored: %v", err)
		}
	}
	if c, ok := s.perf.(*perf.Controller); ok && !s.store.IsInMemory() {
		var history []byte
		found, err := s.store.KeyValue().Get(ctx, perfHistoryKey, &history)
		if err == nil && found {
			err = c.RestoreHistory(history)
		}
		if err != nil {
			s.logs.ProxyLogs.Warnf("performance history not restored: %v", err)
		}
	}
}

func (s *Server) saveState(ctx context.Context) {
	if l, ok := s.local.(learner); ok {
		times, err := l.Learned(ctx)
		if err == nil && len(times) > 0 {
			err = s.store.KeyValue().Set(ctx, placementTimesKey, times)
		}
		if err != nil {
			s.logs.ProxyLogs.Warnf("placement times not saved: %v", err)
		}
	}
	if c, ok := s.perf.(*perf.Controller); ok && !s.store.IsInMemory() {
		history, err := c.SaveHistory()
		if err == nil {
			err = s.store.KeyValue().Set(ctx, perfHistoryKey, history)
		}
		if err != nil {
			s.logs.ProxyLogs.Warnf("performance history not saved: %v", err)
		}
	}
}

// persistState saves until the server shuts down; Shutdown does the last save.
func (s *Server) persistState() {
	defer close(s.persistDone)
	ticker := time.NewTicker(persistEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.saveState(s.shutdownCtx)
		case <-s.shutdownCtx.Done():
			return
		}
	}
}
