package hw

import (
	"context"
	"errors"
	"strings"
)

const pciGPUPrefix = "PCI-"

// QueryPlacement reads every GPU that placement can use: the NVIDIA ones or,
// without an NVIDIA driver, the AMD ones.
func QueryPlacement(ctx context.Context) ([]NvidiaPlacementGPU, error) {
	gpus, err := QueryNvidiaPlacement(ctx)
	if !IsNvidiaSMIUnavailable(err) {
		return gpus, err
	}
	amd, amdErr := defaultAMDGPU.query(nil)
	if amdErr != nil {
		return nil, errors.Join(err, amdErr)
	}
	return amd, nil
}

// QueryPlacementFor refreshes the given GPUs, which are all of one kind.
func QueryPlacementFor(ctx context.Context, ids []string) ([]NvidiaPlacementGPU, error) {
	if len(ids) > 0 && strings.HasPrefix(ids[0], pciGPUPrefix) {
		return defaultAMDGPU.query(ids)
	}
	return QueryNvidiaPlacementFor(ctx, ids)
}

// ProbePCIGPU reports whether the GPU is present and answers.
func ProbePCIGPU(id string) error { return defaultAMDGPU.probe(id) }
