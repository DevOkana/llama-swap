package hw

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var errNoAMDGPU = errors.New("no AMD GPU with the amdgpu driver")

// amdGPU reads AMD GPUs from the files of the Linux amdgpu driver. It needs no
// vendor tool and no root.
type amdGPU struct{ sys, proc string }

var defaultAMDGPU = amdGPU{sys: "/sys", proc: "/proc"}

func (a amdGPU) device(id string) string {
	return filepath.Join(a.sys, "bus", "pci", "devices", strings.TrimPrefix(id, pciGPUPrefix))
}

func (a amdGPU) readMiB(id, name string) (int64, error) {
	raw, err := os.ReadFile(filepath.Join(a.device(id), name))
	if err != nil {
		return 0, err
	}
	bytes, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || bytes < 0 {
		return 0, fmt.Errorf("unexpected %s %q", name, strings.TrimSpace(string(raw)))
	}
	return bytes >> 20, nil
}

func (a amdGPU) list() []string {
	files, _ := filepath.Glob(filepath.Join(a.sys, "bus", "pci", "devices", "*", "mem_info_vram_total"))
	ids := make([]string, 0, len(files))
	for _, file := range files {
		ids = append(ids, pciGPUPrefix+strings.ToLower(filepath.Base(filepath.Dir(file))))
	}
	return ids
}

func (a amdGPU) probe(id string) error {
	if total, err := a.readMiB(id, "mem_info_vram_total"); err != nil {
		return err
	} else if total == 0 {
		return fmt.Errorf("GPU %s reports no memory", id)
	}
	return nil
}

// query reads the given GPUs, or all of them.
func (a amdGPU) query(ids []string) ([]NvidiaPlacementGPU, error) {
	if len(ids) == 0 {
		if ids = a.list(); len(ids) == 0 {
			return nil, errNoAMDGPU
		}
	}
	sampledAt := time.Now()
	processes, moved := a.processes()
	gpus := make([]NvidiaPlacementGPU, len(ids))
	for i, id := range ids {
		gpus[i] = NvidiaPlacementGPU{UUID: id, Processes: processes[id]}
		var err error
		if gpus[i].TotalMiB, err = a.readMiB(id, "mem_info_vram_total"); err == nil {
			gpus[i].UsedMiB, err = a.readMiB(id, "mem_info_vram_used")
		}
		if err != nil {
			gpus[i].Err = fmt.Sprintf("querying GPU: %v", err)
			continue
		}
		gpus[i].UsedMiB += moved[id] >> 10
		gpus[i].SampledAt = sampledAt
	}
	return gpus, nil
}

// processes adds up the video memory of each process this user can read, which
// includes the servers llama-swap starts. Other processes only show in the
// total of the GPU.
//
// A full GPU does not refuse memory: the driver moves part of it to system
// memory. That part still counts as used, and moved holds its KiB per GPU.
func (a amdGPU) processes() (out map[string][]NvidiaPlacementProcess, moved map[string]int64) {
	out = make(map[string][]NvidiaPlacementProcess)
	moved = make(map[string]int64)
	entries, err := os.ReadDir(a.proc)
	if err != nil {
		return out, moved
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		dir := filepath.Join(a.proc, entry.Name())
		fds, err := os.ReadDir(filepath.Join(dir, "fd"))
		if err != nil {
			continue
		}
		kib := make(map[string]int64)
		clients := make(map[string]bool) // duplicated descriptors share a client
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(dir, "fd", fd.Name()))
			if err != nil || !strings.HasPrefix(target, "/dev/dri/") {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, "fdinfo", fd.Name()))
			if err != nil {
				continue
			}
			info := make(map[string]string)
			for line := range strings.Lines(string(raw)) {
				if key, value, ok := strings.Cut(line, ":"); ok {
					info[key] = strings.TrimSpace(value)
				}
			}
			id := pciGPUPrefix + strings.ToLower(info["drm-pdev"])
			client := id + "/" + info["drm-client-id"]
			if info["drm-pdev"] == "" || clients[client] {
				continue
			}
			clients[client] = true
			value, ok := info["drm-memory-vram"]
			if !ok {
				value = info["drm-resident-vram"]
			}
			inVRAM := drmKiB(value)
			requested := max(drmKiB(info["amd-requested-vram"]), inVRAM)
			moved[id] += requested - inVRAM
			kib[id] += requested
		}
		for id, used := range kib {
			if used>>10 > 0 {
				out[id] = append(out[id], NvidiaPlacementProcess{PID: pid, UsedMiB: used >> 10})
			}
		}
	}
	return out, moved
}

// drmKiB parses a DRM fdinfo size: bytes, or a number with KiB or MiB.
func drmKiB(value string) int64 {
	number, unit, _ := strings.Cut(value, " ")
	n, err := strconv.ParseInt(number, 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	switch strings.TrimSpace(unit) {
	case "MiB":
		return n << 10
	case "KiB":
		return n
	default:
		return n >> 10
	}
}
