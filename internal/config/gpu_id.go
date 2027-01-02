package config

import (
	"fmt"
	"regexp"
	"strings"
)

// GPUs are named by NVIDIA UUID, or by PCI address for the ones used through
// Vulkan, which have no UUID that every tool agrees on.
var pciGPURegexp = regexp.MustCompile(`^PCI-[0-9a-f]{4}:[0-9a-f]{2}:[0-9a-f]{2}\.[0-7]$`)

const gpuIDFormat = "GPU-xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx or PCI-xxxx:xx:xx.x (lowercase hex)"

// IsPCIGPU reports whether id names a GPU by PCI address.
func IsPCIGPU(id string) bool { return pciGPURegexp.MatchString(id) }

func validGPUID(id string) bool { return uuidRegexp.MatchString(id) || IsPCIGPU(id) }

// GPUSelector returns the environment variable that makes only these GPUs
// visible to a process. Mesa shows every GPU when the one named in DRI_PRIME is
// missing, so check that it is present first.
func GPUSelector(ids []string) string {
	if len(ids) == 1 && IsPCIGPU(ids[0]) {
		tag := strings.NewReplacer(":", "_", ".", "_").Replace(strings.TrimPrefix(ids[0], "PCI-"))
		return "DRI_PRIME=pci-" + tag + "!"
	}
	return "CUDA_VISIBLE_DEVICES=" + strings.Join(ids, ",")
}

// SelectedGPU returns the GPUs that an environment entry selects.
func SelectedGPU(entry string) (ids string, ok bool) {
	key, value, _ := strings.Cut(entry, "=")
	switch key {
	case "CUDA_VISIBLE_DEVICES":
		return value, true
	case "DRI_PRIME":
		tag := strings.Split(strings.TrimSuffix(strings.TrimPrefix(value, "pci-"), "!"), "_")
		if len(tag) == 4 {
			if id := fmt.Sprintf("PCI-%s:%s:%s.%s", tag[0], tag[1], tag[2], tag[3]); IsPCIGPU(id) {
				return id, true
			}
		}
	}
	return "", false
}

// GPUIDs returns the configured GPUs in order.
func (p *PlacementConfig) GPUIDs() []string {
	ids := make([]string, len(p.GPUs))
	for i, gpu := range p.GPUs {
		ids[i] = gpu.UUID
	}
	return ids
}
