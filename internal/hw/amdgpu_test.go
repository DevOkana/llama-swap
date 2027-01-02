package hw

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func fakeAMDGPU(t *testing.T) amdGPU {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("PCI addresses are not valid Windows file names")
	}
	root := t.TempDir()
	return amdGPU{sys: filepath.Join(root, "sys"), proc: filepath.Join(root, "proc")}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
}

func (a amdGPU) add(t *testing.T, address, total, used string) {
	t.Helper()
	dir := filepath.Join(a.sys, "bus", "pci", "devices", address)
	write(t, filepath.Join(dir, "mem_info_vram_total"), total+"\n")
	write(t, filepath.Join(dir, "mem_info_vram_used"), used+"\n")
}

func (a amdGPU) open(t *testing.T, pid, fd, target, info string) {
	t.Helper()
	dir := filepath.Join(a.proc, pid)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "fd"), 0o755))
	require.NoError(t, os.Symlink(target, filepath.Join(dir, "fd", fd)))
	write(t, filepath.Join(dir, "fdinfo", fd), info)
}

func TestAMDGPU_Query(t *testing.T) {
	a := fakeAMDGPU(t)
	_, err := a.query(nil)
	require.ErrorIs(t, err, errNoAMDGPU)

	a.add(t, "0000:03:00.0", "17163091968", "3221225472")
	a.add(t, "0000:c4:00.0", "8589934592", "1073741824")
	render := "/dev/dri/renderD128"
	info := func(pdev, client, memory string) string {
		return "drm-driver:\tamdgpu\ndrm-client-id:\t" + client + "\ndrm-pdev:\t" + pdev + "\n" + memory + "\n"
	}
	a.open(t, "100", "5", render, info("0000:03:00.0", "7", "drm-memory-vram:\t2097152 KiB"))
	a.open(t, "100", "6", render, info("0000:03:00.0", "7", "drm-memory-vram:\t2097152 KiB")) // same client
	a.open(t, "100", "7", render, info("0000:03:00.0", "8", "drm-resident-vram:\t512 MiB"))
	a.open(t, "100", "8", render, info("0000:c4:00.0", "9", "drm-memory-vram:\t12 KiB"))
	a.open(t, "200", "3", "/dev/null", "pos:\t0\n")

	gpus, err := a.query(nil)
	require.NoError(t, err)
	require.Len(t, gpus, 2)
	require.Equal(t, "PCI-0000:03:00.0", gpus[0].UUID)
	require.Equal(t, int64(16368), gpus[0].TotalMiB)
	require.Equal(t, int64(3072), gpus[0].UsedMiB)
	require.Equal(t, []NvidiaPlacementProcess{{PID: 100, UsedMiB: 2560}}, gpus[0].Processes)
	require.Empty(t, gpus[1].Processes)
	require.False(t, gpus[0].SampledAt.IsZero())

	// Memory the driver moved out of a full GPU still counts.
	a.open(t, "300", "4", render, info("0000:c4:00.0", "10", "drm-memory-vram:\t1048576 KiB\namd-requested-vram:\t1572864 KiB"))
	gpus, err = a.query([]string{"PCI-0000:c4:00.0"})
	require.NoError(t, err)
	require.Equal(t, []NvidiaPlacementProcess{{PID: 300, UsedMiB: 1536}}, gpus[0].Processes)
	require.Equal(t, int64(1536), gpus[0].UsedMiB)

	// A GPU that is gone is an error of that GPU only.
	gpus, err = a.query([]string{"PCI-0000:03:00.0", "PCI-0000:99:00.0"})
	require.NoError(t, err)
	require.Empty(t, gpus[0].Err)
	require.NotEmpty(t, gpus[1].Err)
	require.NoError(t, a.probe("PCI-0000:03:00.0"))
	require.Error(t, a.probe("PCI-0000:99:00.0"))
}

func TestAMDGPU_ThisMachine(t *testing.T) {
	gpus, err := defaultAMDGPU.query(nil)
	if err != nil {
		t.Skip(err)
	}
	require.False(t, slices.ContainsFunc(gpus, func(gpu NvidiaPlacementGPU) bool { return gpu.Err != "" || gpu.TotalMiB <= 0 }), "%+v", gpus)
	t.Logf("%+v", gpus)
}
