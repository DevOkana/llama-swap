package scheduler

import (
	"fmt"
	"maps"
	"sort"
	"time"
)

const ReasonHostMemory Reason = "host-memory"

// hostReadingMaxAge covers a reader that is slow because memory is short, which
// is when the check matters most.
const hostReadingMaxAge = 15 * time.Second

// HostUse is the host memory of one instance. Code is the part of its programs
// that must stay in memory; the kernel can drop it, so it is not Held, but it is
// then read from disk over and over.
type HostUse struct{ Held, Code int64 }

type hostMemory struct {
	at    time.Time
	free  int64
	most  int64
	rss   map[string]HostUse
	peaks map[string]map[int]int64
	// loaded holds when each load finished, until a reading taken later shows
	// its memory.
	loaded map[string]time.Time
}

func (h *hostMemory) learn(id string, context int, n int64) {
	if n <= h.peaks[id][context] {
		return
	}
	if h.peaks == nil {
		h.peaks = make(map[string]map[int]int64)
	}
	if h.peaks[id] == nil {
		h.peaks[id] = make(map[int]int64)
	}
	h.peaks[id][context] = n
}

// OnHostMemory consumes an immutable sample on the scheduler loop.
func (s *FIFO) OnHostMemory(at time.Time, free, most int64, rss map[string]HostUse) {
	p := s.placement
	h := &p.host
	h.at, h.free, h.most, h.rss = at, free, most, rss
	for key, n := range rss {
		if r := p.residents[key]; r != nil && !at.Before(r.loadStarted) {
			h.learn(r.logicalID, r.signature.Context, n.Held+n.Code)
		}
	}
	maps.DeleteFunc(h.loaded, func(_ string, done time.Time) bool { return at.After(done) })
	if len(s.queued) > 0 && !p.placementRetryAt.IsZero() {
		s.drainQueuePlacement()
	}
}

func (h *hostMemory) onLoaded(key string) {
	if h.at.IsZero() {
		return
	}
	if h.loaded == nil {
		h.loaded = make(map[string]time.Time)
	}
	h.loaded[key] = time.Now()
}

func (s *FIFO) hostPlan(req HandlerReq, id string, d Decision, snap Snapshot) Decision {
	p := s.placement
	h := &p.host
	if d.Action != ActionLoad || h.at.IsZero() || time.Since(h.at) > hostReadingMaxAge {
		return d
	}
	need := h.peaks[id][d.Context]
	unknown := need == 0
	free := h.free
	exclusive := false
	for key, r := range p.residents {
		_, loading := s.active[key]
		_, unread := h.loaded[key]
		if !loading && !unread {
			continue
		}
		n := h.peaks[r.logicalID][r.signature.Context]
		exclusive = exclusive || n == 0 || loading && (r.unknownHost || unknown)
		// The reading already lacks what this load held by then.
		if !h.at.Before(r.loadStarted) {
			n -= h.rss[key].Held
		}
		free -= max(0, n)
	}
	if unknown {
		// Make room as for the largest model measured so far.
		for _, contexts := range h.peaks {
			for _, n := range contexts {
				need = max(need, min(n, h.most))
			}
		}
	}
	if !exclusive && free >= need {
		return d
	}
	wait := Decision{
		Action: ActionWait, Reason: ReasonHostMemory, Context: d.Context,
		Detail: fmt.Sprintf("free %d MiB, need %d MiB", max(0, free)>>20, 1+((need-1)>>20)),
	}
	if unknown {
		wait.Detail = fmt.Sprintf("free %d MiB, need unknown", max(0, free)>>20)
	}
	if exclusive {
		wait.Detail += " (unmeasured load requires exclusive startup)"
	}
	if need > h.most {
		wait.Action = ActionReject
		wait.Detail = fmt.Sprintf("need %d MiB, there are only %d MiB", 1+((need-1)>>20), h.most>>20)
		return wait
	}
	if exclusive || len(h.loaded) > 0 || req.SpareOnly || s.residentCount(id) > 0 || len(p.pendingEvictions) > 0 {
		return wait
	}
	// A stopped process still in this sample has not yet returned its memory
	// to the measured free budget. Replan after the next reading.
	for key := range h.rss {
		if p.residents[key] == nil {
			return wait
		}
	}
	waiting := map[string]bool{}
	for _, q := range s.queued {
		if !reqCancelled(q) {
			waiting[p.canonical(q.Model)] = true
		}
	}
	selected := map[string]bool{}
	victimNeeded := false
	for _, v := range d.Victims {
		if waiting[v.LogicalID] {
			victimNeeded = true
		}
		selected[v.Instance] = true
		free += h.rss[v.Instance].Held
	}
	var idle []Instance
	for _, inst := range snap.Instances {
		if h.rss[inst.Key].Held > 0 && !selected[inst.Key] && evictable(inst) && !waiting[inst.LogicalID] && !s.placementVictimizes(inst.Key) {
			idle = append(idle, inst)
		}
	}
	if victimNeeded {
		return wait
	}
	sort.SliceStable(idle, func(i, j int) bool { return idle[i].LastActive.Before(idle[j].LastActive) })
	for _, inst := range idle {
		if free >= need {
			break
		}
		free += h.rss[inst.Key].Held
		d.Victims = append(d.Victims, Victim{Instance: inst.Key, LogicalID: inst.LogicalID, Vector: inst.Vector, LastActive: inst.LastActive})
	}
	if free < need && !unknown {
		return wait
	}
	if len(d.Victims) == 0 {
		return d
	}
	d.Reason = ReasonEvictSingle
	if len(d.GPUs) > 1 {
		d.Reason = ReasonEvictSplit
	}
	return d
}
