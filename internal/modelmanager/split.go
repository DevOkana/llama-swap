package modelmanager

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mostlygeek/llama-swap/internal/config"
)

// SplitPlan shares one model between two GPUs.
type SplitPlan struct {
	GPUs []SplitGPU `json:"gpus"`
}

// SplitGPU is one GPU's part of a SplitPlan, in launch order.
type SplitGPU struct {
	UUID       string `json:"uuid"`
	Layers     int    `json:"layers"` // the output layer counts as one
	NeedMiB    int64  `json:"needMiB"`
	ReserveMiB int64  `json:"reserveMiB"`
	UsableMiB  int64  `json:"usableMiB"`
}

func (p *SplitPlan) splitMiB() map[string]int64 {
	out := make(map[string]int64, len(p.GPUs))
	for _, gpu := range p.GPUs {
		out[gpu.UUID] = gpu.ReserveMiB
	}
	return out
}

// splitCosts is where the memory of an Estimate goes when llama.cpp divides
// the model by layers.
type splitCosts struct {
	layers  []float64 // weights, KV cache and recurrent state; the output layer is last
	first   float64   // the projector runs on the first device
	each    float64   // buffers every device allocates
	nextN   int       // trailing prediction layers, which some versions do not count as layers
	blocked string    // why the model cannot be divided
}

// splitRuntimeMiB covers what the driver keeps per GPU for the process. About
// 190 MiB were measured with CUDA.
const splitRuntimeMiB = 256

// splitComputeBytes bounds the compute buffer of each GPU. A model divided by
// layers runs as a pipeline: llama.cpp keeps four copies of its inputs, and the
// attention mask alone is two bytes per context token and batch token. Each GPU
// also unpacks the keys of one layer, and its work buffers follow the width of
// the model. The factor for those bounds what llama.cpp reported for dense, MoE
// and hybrid models.
func splitComputeBytes(ctx, seqCtx, ubatch, embd, keySize int64) float64 {
	const copies, maskBytes, floatBytes, widths = 4, 2, 4, 28
	return float64(copies*maskBytes)*float64(seqCtx)*float64(ubatch) +
		float64(floatBytes)*float64(keySize)*float64(ctx) +
		float64(widths*floatBytes)*float64(embd)*float64(ubatch)
}

// splitBlocked reports launch options that change where layers go, which the
// planner does not model.
func splitBlocked(cmd string, pl placement, layers int) string {
	switch {
	case pl.cpuOnly || pl.ngl >= 0 && pl.ngl <= layers:
		return "the command keeps layers on the CPU"
	case pl.kvCPU:
		return "the command keeps the KV cache on the CPU"
	case len(pl.overrides) > 0:
		return "the command places tensors by hand"
	}
	args, err := config.SanitizeCommand(cmd)
	if err != nil {
		return "the command cannot be parsed"
	}
	for i, arg := range args {
		flag, value, inline := strings.Cut(arg, "=")
		if !inline && i+1 < len(args) {
			value = args[i+1]
		}
		switch flag {
		case "-sm", "--split-mode":
			if value != "layer" {
				return "the command uses split mode " + value
			}
		case "-ts", "--tensor-split", "-mg", "--main-gpu":
			return "the command divides the model by hand"
		case "-md", "--model-draft", "--spec-draft-model", "--draft-model":
			return "the command loads a draft model"
		}
	}
	return ""
}

// firstLayers is how many of n layers llama.cpp gives the first of two devices
// when its share of --tensor-split is share.
func firstLayers(share float64, n int) int {
	return min(n, int(math.Ceil(share*float64(n))))
}

func usableMiB(gpu config.PlacementGPU) int64 {
	return gpu.CapacityMiB - gpu.MarginMiB - gpu.ExternalMiB
}

// planSplit divides a model between the two GPUs that keep most room free.
// splitMiB is both the reservation and the --tensor-split ratio, so the amounts
// it returns cover each GPU's need and also make llama.cpp cut at that layer.
func planSplit(e *Estimate, gpus []config.PlacementGPU) (*SplitPlan, error) {
	c := e.split
	if c.blocked != "" {
		return nil, fmt.Errorf("the model cannot be divided: %s", c.blocked)
	}
	if len(gpus) < 2 {
		return nil, errors.New("dividing a model needs two GPUs")
	}
	if config.IsPCIGPU(gpus[0].UUID) {
		return nil, errors.New("dividing a model needs NVIDIA GPUs")
	}
	n := len(c.layers)
	before := make([]float64, n+1)
	for i, bytes := range c.layers {
		before[i+1] = before[i] + bytes
	}
	var best *SplitPlan
	var bestFree, smallestLack int64
	smallestLack = math.MaxInt64
	for a := range gpus {
		for b := a + 1; b < len(gpus); b++ {
			usable := [2]int64{usableMiB(gpus[a]), usableMiB(gpus[b])}
			margin := [2]int64{gpus[a].MarginMiB, gpus[b].MarginMiB}
			for cut := 1; cut < n; cut++ {
				needs := func(share float64) [2]int64 {
					other := cut
					if c.nextN > 0 && c.nextN < n-1 {
						other = firstLayers(share, n-c.nextN)
					}
					return [2]int64{
						placementReservationMiB((before[max(cut, other)]+c.first+c.each)/(1<<20), margin[0]),
						placementReservationMiB((before[n]-before[min(cut, other)]+c.each)/(1<<20), margin[1]),
					}
				}
				// Any share between these cuts at this layer. The one closest to
				// the real need reserves the least.
				low, high := (float64(cut)-0.9)/float64(n), (float64(cut)-0.1)/float64(n)
				need := needs((low + high) / 2)
				share := min(max(float64(need[0])/float64(need[0]+need[1]), low), high)
				need = needs(share)
				total := math.Max(float64(need[0])/share, float64(need[1])/(1-share))
				reserve := [2]int64{int64(math.Ceil(total * share)), int64(math.Ceil(total * (1 - share)))}
				free := min(usable[0]-reserve[0], usable[1]-reserve[1])
				if free < 0 {
					smallestLack = min(smallestLack, -free)
					continue
				}
				if best != nil && free <= bestFree {
					continue
				}
				bestFree = free
				best = &SplitPlan{GPUs: []SplitGPU{
					{UUID: gpus[a].UUID, Layers: cut, NeedMiB: need[0], ReserveMiB: reserve[0], UsableMiB: usable[0]},
					{UUID: gpus[b].UUID, Layers: n - cut, NeedMiB: need[1], ReserveMiB: reserve[1], UsableMiB: usable[1]},
				}}
			}
		}
	}
	if best == nil {
		if smallestLack == math.MaxInt64 {
			return nil, errors.New("the model cannot be divided: it has one layer")
		}
		return nil, fmt.Errorf("the model does not fit divided by layers between two GPUs: %d MiB short", smallestLack)
	}
	return best, nil
}

func placementGPUs(cfg config.Config) []config.PlacementGPU {
	cp := cfg.Routing.Router.Settings.Capacity
	if cfg.Routing.Router.Use != "capacity" || cp == nil || cp.Placement == nil {
		return nil
	}
	return cp.Placement.GPUs
}

// chooseSplitContext returns the largest context that fits divided between two GPUs.
func chooseSplitContext(cfg config.Config, templateMax int, parts []*ggufHeader, proj int64, kv string, ram float64, cmd string) (int, error) {
	seqs := max(1, parsePlacement(cmd).seqs)
	var reason error
	for _, perRequest := range slices.Backward(contextCandidates(contextLimit(parts, templateMax), max(512, (8192+seqs-1)/seqs))) {
		e, err := estimate(parts, proj, perRequest*seqs, kv, 0, ram, cmd)
		if err != nil {
			return 0, err
		}
		if e.Fit == "no" {
			reason = fmt.Errorf("the model needs %.1f GiB of RAM", e.RAMGiB)
			continue
		}
		if _, reason = planSplit(e, placementGPUs(cfg)); reason == nil {
			return perRequest * seqs, nil
		}
	}
	if reason == nil {
		reason = errors.New("no context size is available")
	}
	return 0, registerAPIError{code: "split_not_possible", msg: reason.Error()}
}

// offerSplit replaces the error of a model that does not fit on one GPU when it
// would fit on two. Dividing a model stays an explicit choice.
func offerSplit(single error, split error) error {
	if split != nil {
		return single
	}
	return registerAPIError{code: "split_available", msg: single.Error() + "; it fits divided between two GPUs"}
}
