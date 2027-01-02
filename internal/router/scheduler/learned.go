package scheduler

import (
	"maps"
	"time"
)

// LearnedTimes is what placement measured about one model. It is kept across
// restarts, so the first decisions afterwards are not blind.
type LearnedTimes struct {
	HostCommand string        `json:"hostCommand,omitempty"`
	HostPeaks   map[int]int64 `json:"hostPeaks,omitempty"`
	LoadNs      int64         `json:"loadNs"`
	Loads       int           `json:"loads"`
	ServiceNs   int64         `json:"serviceNs"`
	Services    int           `json:"services"`

	ReadMs       float64 `json:"readMs"`
	ReadTokens   float64 `json:"readTokens"`
	KeptTokens   float64 `json:"keptTokens"`
	ExpectTokens float64 `json:"expectTokens"`
}

func (l LearnedTimes) valid() bool {
	return l.LoadNs >= 0 && l.Loads >= 0 && l.ServiceNs >= 0 && l.Services >= 0 &&
		l.ReadMs >= 0 && l.ReadTokens >= 0 && l.KeptTokens >= 0 && l.ExpectTokens >= 0
}

// Learned returns the measured times by model.
func (s *FIFO) Learned() map[string]LearnedTimes {
	if s.placement == nil {
		return nil
	}
	out := make(map[string]LearnedTimes)
	for id := range s.placement.cfg.Models {
		timing, reads := s.placement.timings[id], s.placement.reads[id]
		if timing == (replicaTiming{}) && reads == (promptReads{}) && len(s.placement.host.peaks[id]) == 0 {
			continue
		}
		l := LearnedTimes{
			HostPeaks: maps.Clone(s.placement.host.peaks[id]),
			LoadNs:    int64(timing.load), Loads: timing.loads, ServiceNs: int64(timing.service), Services: timing.services,
			ReadMs: reads.ms, ReadTokens: reads.tokens, KeptTokens: reads.kept, ExpectTokens: reads.expected,
		}
		if len(l.HostPeaks) > 0 {
			l.HostCommand = s.placement.cfg.Models[id].Request.Signature.Options
		}
		out[id] = l
	}
	return out
}

// RestoreLearned fills in times saved earlier. Anything measured since wins,
// and models that are no longer configured are dropped.
func (s *FIFO) RestoreLearned(saved map[string]LearnedTimes) {
	if s.placement == nil {
		return
	}
	for id, l := range saved {
		if _, ok := s.placement.cfg.Models[id]; !ok || !l.valid() {
			continue
		}
		if l.HostCommand == s.placement.cfg.Models[id].Request.Signature.Options {
			for ctx, n := range l.HostPeaks {
				s.placement.host.learn(id, ctx, n)
			}
		}
		if s.placement.timings[id] == (replicaTiming{}) {
			s.placement.timings[id] = replicaTiming{load: time.Duration(l.LoadNs), loads: l.Loads, service: time.Duration(l.ServiceNs), services: l.Services}
		}
		if s.placement.reads[id] == (promptReads{}) {
			s.placement.reads[id] = promptReads{ms: l.ReadMs, tokens: l.ReadTokens, kept: l.KeptTokens, expected: l.ExpectTokens}
		}
	}
}
