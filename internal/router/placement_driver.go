package router

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mostlygeek/llama-swap/internal/hw"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

type placementDriverQuery func(context.Context, []string) ([]hw.NvidiaPlacementGPU, error)

type placementDriverSource struct {
	base           func() []scheduler.GPU
	query          placementDriverQuery
	instanceIDs    func() map[int]string
	expectedMemory func() map[string]map[string]int64
	warnf          func(string, ...any)
	mu             sync.RWMutex
	lastWarning    time.Time
	observed       map[string]hw.NvidiaPlacementGPU
	ownedMiB       map[string]int64
	// expectedMiB is what our instances were expected to use when the last
	// sample was requested. An instance stopped since then still shows in the
	// sample and must not pass for another program's memory.
	expectedMiB map[string]int64
	sampleErr   string
	sampled     bool
	instances   map[string]map[string]int64
	started     atomic.Bool
}

const (
	placementDriverPollInterval = time.Second
	placementDriverQueryTimeout = 8 * time.Second
	// A reading outlives three queries that time out, so a slow nvidia-smi on
	// a busy host does not block loads; a longer failure does.
	placementDriverMaxAge = 3 * (placementDriverQueryTimeout + placementDriverPollInterval)
)

// placementGPUsWithDriver is a synchronous helper for unit tests. Production
// uses Start so scheduling snapshots never wait for nvidia-smi.
func placementGPUsWithDriver(
	base func() []scheduler.GPU,
	query placementDriverQuery,
	instanceIDs func() map[int]string,
	warnf func(string, ...any),
) func() []scheduler.GPU {
	source := &placementDriverSource{base: base, query: query, instanceIDs: instanceIDs, warnf: warnf}
	return func() []scheduler.GPU {
		_ = source.refresh(context.Background())
		return source.GPUs()
	}
}

func (s *placementDriverSource) Start(ctx context.Context, onChange func()) {
	if !s.started.CompareAndSwap(false, true) {
		return
	}
	go func() {
		for {
			before := s.GPUs()
			if err := s.refreshCtx(ctx); err != nil {
				s.warn("NVIDIA driver sample failed: " + err.Error())
			}
			after := s.GPUs()
			if onChange != nil && placementDriverStateChanged(before, after) {
				onChange()
			}
			timer := time.NewTimer(placementDriverPollInterval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}()
}

func (s *placementDriverSource) refreshCtx(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, placementDriverQueryTimeout)
	defer cancel()
	return s.refresh(ctx)
}

func placementDriverStateChanged(before, after []scheduler.GPU) bool {
	if len(before) != len(after) {
		return true
	}
	for i := range before {
		if before[i].UUID != after[i].UUID || before[i].Capacity != after[i].Capacity || before[i].External != after[i].External || before[i].Offline != after[i].Offline || before[i].Suspect != after[i].Suspect || before[i].UnavailableReason != after[i].UnavailableReason || before[i].MemoryFresh != after[i].MemoryFresh {
			return true
		}
	}
	return false
}

func (s *placementDriverSource) refresh(ctx context.Context) error {
	gpus := s.base()
	uuidList := make([]string, len(gpus))
	for i, gpu := range gpus {
		uuidList[i] = gpu.UUID
	}
	expectedMiB := s.expectedByGPU()
	observed, err := s.query(ctx, uuidList)
	if err != nil {
		s.mu.Lock()
		s.sampleErr = err.Error()
		s.sampled = true
		s.mu.Unlock()
		return err
	}
	byUUID := make(map[string]hw.NvidiaPlacementGPU, len(observed))
	ownedMiB := make(map[string]int64)
	instancesByPID := map[int]string(nil)
	if s.instanceIDs != nil {
		instancesByPID = s.instanceIDs()
	}
	instanceMemory := make(map[string]map[string]int64)
	for _, device := range observed {
		byUUID[device.UUID] = device
		if device.Err != "" {
			continue
		}
		for _, process := range device.Processes {
			if instanceID := instancesByPID[process.PID]; instanceID != "" {
				ownedMiB[device.UUID] += process.UsedMiB
				if instanceMemory[instanceID] == nil {
					instanceMemory[instanceID] = make(map[string]int64)
				}
				instanceMemory[instanceID][device.UUID] += process.UsedMiB * (1 << 20)
			}
		}
	}
	s.mu.Lock()
	s.observed = byUUID
	s.ownedMiB = ownedMiB
	s.expectedMiB = expectedMiB
	s.sampleErr = ""
	s.sampled = true
	s.instances = instanceMemory
	s.mu.Unlock()
	return nil
}

func (s *placementDriverSource) warn(reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.warnf != nil && (s.lastWarning.IsZero() || time.Since(s.lastWarning) >= 30*time.Second) {
		s.warnf("GPU placement: %s", reason)
		s.lastWarning = time.Now()
	}
}

func placementSampleFresh(at time.Time) bool {
	age := time.Since(at)
	return age >= 0 && age <= placementDriverMaxAge
}

func (s *placementDriverSource) GPUs() []scheduler.GPU {
	gpus := append([]scheduler.GPU(nil), s.base()...)
	s.mu.RLock()
	observed := make(map[string]hw.NvidiaPlacementGPU, len(s.observed))
	for uuid, device := range s.observed {
		observed[uuid] = device
	}
	sampleErr := s.sampleErr
	sampled := s.sampled
	ownedMiB := make(map[string]int64, len(s.ownedMiB))
	for uuid, used := range s.ownedMiB {
		ownedMiB[uuid] = used
	}
	sampledExpectedMiB := s.expectedMiB
	s.mu.RUnlock()
	expectedMiB := s.expectedByGPU()
	for uuid, expected := range sampledExpectedMiB {
		expectedMiB[uuid] = max(expectedMiB[uuid], expected)
	}

	for i := range gpus {
		if !sampled {
			gpus[i].MemoryFresh = false
			continue
		}
		device, ok := observed[gpus[i].UUID]
		reason := ""
		switch {
		case !ok && sampleErr != "":
			reason = "driver sample failed: " + sampleErr
		case !ok:
			reason = "GPU UUID is absent from the current driver inventory"
		case device.Err != "":
			reason = "driver sample failed: " + device.Err
		case device.MemoryUnavailable && gpus[i].AutoCapacity:
			reason = "driver does not report memory required for automatic capacity"
		case !placementSampleFresh(device.SampledAt):
			reason = "driver memory sample is stale"
			if sampleErr != "" {
				reason = "driver sample failed: " + sampleErr
			}
		}
		if reason != "" {
			gpus[i].Suspect = true
			gpus[i].UnavailableReason = reason
			gpus[i].MemoryFresh = false
			s.warn(reason)
			continue
		}
		if device.MemoryUnavailable {
			gpus[i].MemoryFresh = false
			continue
		}
		if gpus[i].AutoCapacity {
			gpus[i].Capacity = (device.TotalMiB - device.ReservedMiB) * (1 << 20)
		}
		externalMiB := unmatchedDriverMemoryMiB(device.UsedMiB, ownedMiB[device.UUID], expectedMiB[device.UUID])
		measuredExternal := externalMiB * (1 << 20)
		if gpus[i].External > measuredExternal {
			measuredExternal = gpus[i].External
		}
		gpus[i].External = measuredExternal
		gpus[i].UnavailableReason = ""
		gpus[i].MemoryFresh = true
	}
	return gpus
}

func (s *placementDriverSource) expectedByGPU() map[string]int64 {
	expectedMiB := make(map[string]int64)
	if s.expectedMemory == nil {
		return expectedMiB
	}
	for _, byGPU := range s.expectedMemory() {
		for uuid, bytes := range byGPU {
			if bytes > 0 {
				expectedMiB[uuid] += bytes / placementBytesPerMiB
			}
		}
	}
	return expectedMiB
}

func unmatchedDriverMemoryMiB(used, mappedOwned, expectedOwned int64) int64 {
	unmatched := used - mappedOwned
	if unmatched < 0 {
		unmatched = 0
	}
	expectedUnmatched := expectedOwned - mappedOwned
	if expectedUnmatched < 0 {
		expectedUnmatched = 0
	}
	if expectedUnmatched > unmatched {
		expectedUnmatched = unmatched
	}
	return unmatched - expectedUnmatched
}

func (s *placementDriverSource) InstanceMemory() map[string]map[string]int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]map[string]int64, len(s.instances))
	for instance, byGPU := range s.instances {
		copyByGPU := make(map[string]int64, len(byGPU))
		for uuid, used := range byGPU {
			if placementSampleFresh(s.observed[uuid].SampledAt) {
				copyByGPU[uuid] = used
			}
		}
		if len(copyByGPU) > 0 {
			out[instance] = copyByGPU
		}
	}
	return out
}
