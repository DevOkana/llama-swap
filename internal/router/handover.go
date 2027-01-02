package router

import (
	"context"
	"fmt"
	"maps"
	"slices"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

// launchConfigs returns the configuration each process of a placement router
// is created from, second copies included.
func launchConfigs(models map[string]config.ModelConfig, startPort int) (map[string]config.ModelConfig, error) {
	replicas, err := config.PlacementReplicaCommands(models, startPort)
	if err != nil {
		return nil, err
	}
	out := maps.Clone(models)
	for _, id := range placementReplicaIDs(models) {
		out[scheduler.ReplicaKey(id)] = replicas[id]
	}
	return out, nil
}

// sameProcesses returns the processes of c that conf would launch the same
// way, on the same GPUs. They can outlive a reload to conf.
func (c *Capacity) sameProcesses(conf config.Config, launch map[string]config.ModelConfig, gpus []scheduler.GPU) map[string]bool {
	same := map[string]bool{}
	// A child keeps the environment it started with, which could hold a
	// variable that only the new configuration calls a credential.
	if !slices.Equal(c.config.ChildCredentials(), conf.ChildCredentials()) ||
		!slices.EqualFunc(c.placementGPUs, gpus, func(a, b scheduler.GPU) bool { return a.UUID == b.UUID }) {
		return same
	}
	for id, model := range c.launch {
		if next, ok := launch[id]; ok && process.SameLaunch(model, next) {
			same[id] = true
		}
	}
	return same
}

// ReloadStops returns the loaded models that a reload to conf would stop.
func (c *Capacity) ReloadStops(conf config.Config) []string {
	var same map[string]bool
	if capacity := conf.Routing.Router.Settings.Capacity; c.launch != nil && conf.Routing.Router.Use == "capacity" && capacity != nil && capacity.Placement != nil {
		placement := *capacity.Placement
		placement.GPUs = slices.Clone(placement.GPUs)
		models, err := config.WithContextDefaults(conf.Models, conf.Store)
		if err == nil {
			err = config.ResolveAutomaticPlacementGPUs(&placement)
		}
		if err == nil {
			var launch map[string]config.ModelConfig
			if launch, err = launchConfigs(models, conf.StartPort); err == nil {
				same = c.sameProcesses(conf, launch, placementGPUList(&placement))
			}
		}
	}
	stops := map[string]bool{}
	for id, p := range c.processes {
		if state := p.State(); state != process.StateStopped && state != process.StateShutdown && (!same[id] || state != process.StateReady) {
			stops[c.logicalModelID(id)] = true
		}
	}
	return slices.Sorted(maps.Keys(stops))
}

// TakeOver moves the idle loaded models that both routers share from old to c,
// so shutting old down leaves them running. It returns their process IDs.
func (c *Capacity) TakeOver(old *Capacity) ([]string, error) {
	if len(c.shared) == 0 {
		return nil, nil
	}
	var residents scheduler.Residents
	memory := map[string]map[string]int64{}
	if err := old.runControl(context.Background(), func() {
		old.leased = c.shared
		residents = old.schedule.(*scheduler.FIFO).ReleaseResidents(c.shared)
		old.placementMu.Lock()
		defer old.placementMu.Unlock()
		for _, id := range residents.IDs() {
			old.handedOver[id] = true
			memory[id] = old.placementMemory[id]
			delete(old.placementMemory, id)
		}
	}); err != nil {
		return nil, fmt.Errorf("keeping loaded models: %w", err)
	}
	err := c.runControl(context.Background(), func() {
		c.placementMu.Lock()
		if c.placementMemory == nil {
			c.placementMemory = map[string]map[string]int64{}
		}
		maps.Copy(c.placementMemory, memory)
		c.placementMu.Unlock()
		c.schedule.(*scheduler.FIFO).AdoptResidents(residents)
	})
	return residents.IDs(), err
}
