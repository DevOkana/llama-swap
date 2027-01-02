package scheduler

import (
	"maps"
	"slices"

	"github.com/mostlygeek/llama-swap/internal/process"
)

// Residents carries loaded instances from one placement scheduler to another
// with the same GPUs in the same order.
type Residents struct {
	residents  map[string]*placementResident
	generation uint64
}

// IDs returns the physical instance keys, sorted.
func (r Residents) IDs() []string { return slices.Sorted(maps.Keys(r.residents)) }

// ReleaseResidents hands over the instances in ids that are ready and idle and
// stops accounting for them. The rest stay with this scheduler.
func (s *FIFO) ReleaseResidents(ids map[string]bool) Residents {
	out := Residents{residents: map[string]*placementResident{}, generation: s.nextGeneration}
	p := s.placement
	if p == nil {
		return out
	}
	for id, r := range p.residents {
		state, ok := s.effects.ModelState(id)
		if !ids[id] || !ok || state != process.StateReady || r.state != InstanceReady || r.committed || r.transitioning || r.draining || s.inFlight[id] > 0 {
			continue
		}
		out.residents[id] = r
		delete(p.residents, id)
	}
	return out
}

// AdoptResidents accounts for instances another scheduler released. It must run
// before this one serves requests.
func (s *FIFO) AdoptResidents(in Residents) {
	p := s.placement
	// Later loads must not repeat a generation the kept processes have used.
	s.nextGeneration = max(s.nextGeneration, in.generation)
	for id, r := range in.residents {
		r.protected = p.cfg.Models[r.logicalID].Protected
		p.residents[id] = r
		p.logicalByPhysical[id] = r.logicalID
	}
	s.reconcileResidents(p.cfg.Clock())
}
