package config

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	testPCIGPU    = "PCI-0000:c4:00.0"
	testNvidiaGPU = "GPU-11111111-1111-1111-1111-111111111111"
)

func TestGPUID_Selector(t *testing.T) {
	require.Equal(t, "DRI_PRIME=pci-0000_c4_00_0!", GPUSelector([]string{testPCIGPU}))
	require.Equal(t, "CUDA_VISIBLE_DEVICES="+testNvidiaGPU+",GPU-b", GPUSelector([]string{testNvidiaGPU, "GPU-b"}))
	for _, id := range []string{testPCIGPU, testNvidiaGPU} {
		got, ok := SelectedGPU(GPUSelector([]string{id}))
		require.True(t, ok)
		require.Equal(t, id, got)
	}
	for _, entry := range []string{"DRI_PRIME=1", "DRI_PRIME=1002:15bf!", "FOO=pci-0000_c4_00_0!"} {
		_, ok := SelectedGPU(entry)
		require.False(t, ok, entry)
	}
}

func TestGPUID_Placement(t *testing.T) {
	gpu := func(id string) PlacementGPU { return PlacementGPU{UUID: id, CapacityMiB: 8192} }
	budgets := func(gpus ...PlacementGPU) error {
		_, err := validatePlacementBudget(&PlacementConfig{GPUs: gpus})
		return err
	}
	require.NoError(t, budgets(gpu(testPCIGPU), gpu("PCI-0000:03:00.0")))
	require.ErrorContains(t, budgets(gpu(testPCIGPU), gpu(testNvidiaGPU)), "cannot mix")
	for _, bad := range []string{"PCI-0000:C4:00.0", "PCI-c4:00.0", "PCI-0000:c4:00.8", "0000:c4:00.0"} {
		require.ErrorContains(t, budgets(gpu(bad)), "must match format", bad)
	}
}
