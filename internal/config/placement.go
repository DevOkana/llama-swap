package config

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

var uuidRegexp = regexp.MustCompile(`^GPU-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

const (
	defaultPlacementQueueTimeoutSeconds       = 120
	defaultPlacementLoadMaxAgeSeconds         = 5
	defaultPlacementMaxQueuedRequestsPerModel = 10
	placementBytesPerMiB                      = int64(1 << 20)
	maxPlacementContextTokens                 = math.MaxInt32
)

var (
	maxPlacementMiB             = int64(math.MaxInt64) / placementBytesPerMiB
	maxPlacementDurationSeconds = int64(math.MaxInt64) / int64(time.Second)
)

// maxProactiveRequests bounds the request times kept in memory per model.
const maxProactiveRequests = 1000

// PlacementConfig describes ordered GPU budgets for the placement capacity
// router. GPU identities are stable UUIDs rather than positional indices.
type PlacementConfig struct {
	CheckHostMemory           bool           `yaml:"checkHostMemory,omitempty"`
	GPUs                      []PlacementGPU `yaml:"gpus"`
	EvictionPolicy            string         `yaml:"evictionPolicy"`
	QueueTimeoutSeconds       int            `yaml:"queueTimeoutSeconds"`
	LoadMaxAgeSeconds         int            `yaml:"loadMaxAgeSeconds"`
	MaxQueuedRequestsPerModel int            `yaml:"maxQueuedRequestsPerModel"`
}

// PlacementGPU declares one GPU's effective memory budget in MiB.
type PlacementGPU struct {
	UUID                 string `yaml:"uuid"`
	CapacityMiB          int64  `yaml:"capacityMiB"`
	MarginMiB            int64  `yaml:"marginMiB"`
	ExternalMiB          int64  `yaml:"externalMiB"`
	CapacityExplicitZero bool   `yaml:"-" json:"-"`
	AutoCapacity         bool   `yaml:"-" json:"capacityAuto,omitempty"`
}

// ModelPlacement declares how a model may be placed on configured GPUs.
type ModelPlacement struct {
	Policy                     *ManualPlacementPolicy `yaml:"policy,omitempty"`
	SingleMiB                  int64                  `yaml:"singleMiB"`
	SplitMiB                   map[string]int64       `yaml:"splitMiB,omitempty"`
	Protected                  bool                   `yaml:"protected"`
	MaxReplicas                int                    `yaml:"maxReplicas,omitempty"`
	ReplicaMinSavingsSeconds   int                    `yaml:"replicaMinSavingsSeconds,omitempty"`
	ReplicaQueueThreshold      int                    `yaml:"replicaQueueThreshold,omitempty"`
	ReplicaQueueExplicitZero   bool                   `yaml:"-" json:"-"`
	ReplicaTTLExplicitZero     bool                   `yaml:"-" json:"-"`
	ReplicaSavingsExplicitZero bool                   `yaml:"-" json:"-"`
	ReplicaTTLSeconds          int                    `yaml:"replicaTTLSeconds,omitempty"`
	// ReplicaProactiveRequests opens the second copy before a request has to
	// wait: once the first copy is full and the model got this many requests
	// within ReplicaProactiveWindowSeconds. Zero, the default, disables it.
	ReplicaProactiveRequests      int `yaml:"replicaProactiveRequests,omitempty"`
	ReplicaProactiveWindowSeconds int `yaml:"replicaProactiveWindowSeconds,omitempty"`
	// MaxContextTokens caps authorized per-request context overrides; 0
	// disables them. The operator's GPU budgets must cover this context.
	MaxContextTokens int `yaml:"maxContextTokens,omitempty"`
	// ContextsInRAM allows llama-server's prompt cache and context checkpoints,
	// which can use several GB of host RAM. False, the
	// default, keeps only what a hybrid model needs to roll back.
	ContextsInRAM bool `yaml:"contextsInRAM,omitempty"`
	// SavedContextsMiB is how much disk the contexts of conversations that
	// lose their slot may use in the directory the command gives to
	// --slot-save-path. Zero, the default, saves nothing.
	SavedContextsMiB int64 `yaml:"savedContextsMiB,omitempty"`
}

// ManualPlacementPolicy is a persistent placement preference. GPU values are
// stable device UUIDs, never CUDA ordinals.
type ManualPlacementPolicy struct {
	Mode string   `yaml:"mode"`
	GPUs []string `yaml:"gpus,omitempty"`
}

// UnmarshalYAML accepts only known placement fields with integer values and
// applies defaults to omitted or zero queue timeout and load max age.
func (p *PlacementConfig) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("capacity.placement must be a mapping")
	}
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Tag != "!!str" {
			return fmt.Errorf("capacity.placement keys must be strings")
		}
		if _, duplicate := seen[key.Value]; duplicate {
			return fmt.Errorf("capacity.placement.%s is already defined", key.Value)
		}
		seen[key.Value] = struct{}{}
		switch key.Value {
		case "gpus":
			if value.Kind != yaml.SequenceNode {
				return fmt.Errorf("capacity.placement.gpus must be a sequence")
			}
			for index, gpu := range value.Content {
				if gpu.Kind != yaml.MappingNode {
					return fmt.Errorf("capacity.placement.gpus[%d] must be a mapping", index)
				}
			}
		case "queueTimeoutSeconds", "loadMaxAgeSeconds", "maxQueuedRequestsPerModel":
			if err := requirePlacementInteger(value, "capacity.placement."+key.Value); err != nil {
				return err
			}
		case "checkHostMemory":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!bool" {
				return fmt.Errorf("capacity.placement.checkHostMemory must be a boolean")
			}
		case "evictionPolicy":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" || (value.Value != "lru" && value.Value != "demand") {
				return fmt.Errorf("capacity.placement.evictionPolicy must be lru or demand")
			}
		default:
			return fmt.Errorf("unknown capacity placement setting %q", key.Value)
		}
	}

	type rawPlacementConfig PlacementConfig
	raw := rawPlacementConfig{
		EvictionPolicy:            "lru",
		QueueTimeoutSeconds:       defaultPlacementQueueTimeoutSeconds,
		LoadMaxAgeSeconds:         defaultPlacementLoadMaxAgeSeconds,
		MaxQueuedRequestsPerModel: defaultPlacementMaxQueuedRequestsPerModel,
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	if raw.QueueTimeoutSeconds == 0 {
		raw.QueueTimeoutSeconds = defaultPlacementQueueTimeoutSeconds
	}
	if raw.EvictionPolicy == "" {
		raw.EvictionPolicy = "lru"
	}
	if raw.LoadMaxAgeSeconds == 0 {
		raw.LoadMaxAgeSeconds = defaultPlacementLoadMaxAgeSeconds
	}
	*p = PlacementConfig(raw)
	return nil
}

// UnmarshalYAML rejects unknown GPU fields, non-string UUIDs, and non-integer
// memory values before yaml.v3 can truncate fractional numbers.
func (g *PlacementGPU) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("GPU placement must be a mapping")
	}
	seen := make(map[string]struct{}, len(node.Content)/2)
	capacitySet := false
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Tag != "!!str" {
			return fmt.Errorf("GPU placement keys must be strings")
		}
		if _, duplicate := seen[key.Value]; duplicate {
			return fmt.Errorf("GPU placement setting %s is already defined", key.Value)
		}
		seen[key.Value] = struct{}{}
		switch key.Value {
		case "uuid":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!str" {
				return fmt.Errorf("GPU placement uuid must be a string")
			}
			if strings.TrimSpace(value.Value) == "" {
				return fmt.Errorf("GPU placement uuid must be a nonempty string")
			}
		case "capacityMiB", "marginMiB", "externalMiB":
			if err := requirePlacementInteger(value, "GPU placement "+key.Value); err != nil {
				return err
			}
			if key.Value == "capacityMiB" {
				capacitySet = true
			}
		default:
			return fmt.Errorf("unknown GPU placement setting %q", key.Value)
		}
	}
	type rawPlacementGPU PlacementGPU
	if err := node.Decode((*rawPlacementGPU)(g)); err != nil {
		return err
	}
	g.CapacityExplicitZero = capacitySet && g.CapacityMiB == 0
	return nil
}

// UnmarshalYAML rejects unknown model placement fields and non-integer memory
// values, and requires splitMiB entries to map string UUIDs to integers.
func (m *ModelPlacement) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("model placement must be a mapping")
	}
	decoded := *node
	decoded.Content = nil
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i], node.Content[i+1]
		if key.Tag != "!!str" {
			return fmt.Errorf("model placement keys must be strings")
		}
		if _, duplicate := seen[key.Value]; duplicate {
			return fmt.Errorf("model placement setting %s is already defined", key.Value)
		}
		seen[key.Value] = struct{}{}
		switch key.Value {
		case "singleMiB":
			if err := requirePlacementInteger(value, "model placement singleMiB"); err != nil {
				return err
			}
		case "maxReplicas":
			if err := requirePlacementInteger(value, "model placement maxReplicas"); err != nil {
				return err
			}
		case "replicaMinSavingsSeconds", "replicaQueueThreshold", "replicaTTLSeconds":
			if value.Tag == "!!str" && value.Value == "auto" {
				continue
			}
			switch key.Value {
			case "replicaQueueThreshold":
				m.ReplicaQueueExplicitZero = placementExplicitZero(value)
			case "replicaTTLSeconds":
				m.ReplicaTTLExplicitZero = placementExplicitZero(value)
			case "replicaMinSavingsSeconds":
				m.ReplicaSavingsExplicitZero = placementExplicitZero(value)
			}
			if err := requirePlacementInteger(value, "model placement "+key.Value); err != nil {
				return err
			}
		case "maxContextTokens", "savedContextsMiB", "replicaProactiveRequests", "replicaProactiveWindowSeconds":
			if err := requirePlacementInteger(value, "model placement "+key.Value); err != nil {
				return err
			}
		case "policy":
			if value.Kind != yaml.MappingNode {
				return fmt.Errorf("model placement policy must be a mapping")
			}
			for j := 0; j+1 < len(value.Content); j += 2 {
				field, fieldValue := value.Content[j], value.Content[j+1]
				if field.Tag != "!!str" || (field.Value != "mode" && field.Value != "gpus") {
					return fmt.Errorf("unknown model placement policy field %q", field.Value)
				}
				if field.Value == "mode" && (fieldValue.Kind != yaml.ScalarNode || fieldValue.Tag != "!!str") {
					return fmt.Errorf("model placement policy.mode must be a string")
				}
				if field.Value == "gpus" {
					if fieldValue.Kind != yaml.SequenceNode {
						return fmt.Errorf("model placement policy.gpus must be a sequence")
					}
					for _, uuid := range fieldValue.Content {
						if uuid.Kind != yaml.ScalarNode || uuid.Tag != "!!str" {
							return fmt.Errorf("model placement policy.gpus entries must be strings")
						}
					}
				}
			}
		case "splitMiB":
			if value.Kind != yaml.MappingNode {
				return fmt.Errorf("model placement splitMiB must be a mapping")
			}
			splitSeen := make(map[string]struct{}, len(value.Content)/2)
			for j := 0; j+1 < len(value.Content); j += 2 {
				splitKey, splitValue := value.Content[j], value.Content[j+1]
				if splitKey.Tag != "!!str" || strings.TrimSpace(splitKey.Value) == "" {
					return fmt.Errorf("model placement splitMiB UUIDs must be nonempty strings")
				}
				if _, duplicate := splitSeen[splitKey.Value]; duplicate {
					return fmt.Errorf("model placement splitMiB.%s is already defined", splitKey.Value)
				}
				splitSeen[splitKey.Value] = struct{}{}
				if err := requirePlacementInteger(splitValue, "model placement splitMiB."+splitKey.Value); err != nil {
					return err
				}
			}
		case "protected", "contextsInRAM":
			if value.Kind != yaml.ScalarNode || value.Tag != "!!bool" {
				return fmt.Errorf("model placement %s must be a boolean", key.Value)
			}
		default:
			return fmt.Errorf("unknown model placement setting %q", key.Value)
		}
		decoded.Content = append(decoded.Content, key, value)
	}
	type rawModelPlacement ModelPlacement
	return decoded.Decode((*rawModelPlacement)(m))
}

// MarshalYAML preserves explicitly configured zero values across config rewrites.
func (m ModelPlacement) MarshalYAML() (any, error) {
	type rawModelPlacement ModelPlacement
	var node yaml.Node
	if err := node.Encode(rawModelPlacement(m)); err != nil {
		return nil, err
	}
	for _, setting := range []struct {
		name string
		zero bool
	}{
		{"replicaQueueThreshold", m.ReplicaQueueExplicitZero && m.ReplicaQueueThreshold == 0},
		{"replicaTTLSeconds", m.ReplicaTTLExplicitZero && m.ReplicaTTLSeconds == 0},
		{"replicaMinSavingsSeconds", m.ReplicaSavingsExplicitZero && m.ReplicaMinSavingsSeconds == 0},
	} {
		if setting.zero {
			node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: setting.name}, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: "0"})
		}
	}
	return &node, nil
}

func placementExplicitZero(node *yaml.Node) bool {
	var value int
	return node.Decode(&value) == nil && value == 0
}

func requirePlacementInteger(node *yaml.Node, path string) error {
	if node.Kind != yaml.ScalarNode || node.Tag != "!!int" {
		return fmt.Errorf("%s must be an integer", path)
	}
	return nil
}

// validatePlacementBudget validates GPU identities and budgets and returns
// each GPU's usable MiB after external memory and margin.
func validatePlacementBudget(p *PlacementConfig) (map[string]int64, error) {
	if p == nil {
		return nil, fmt.Errorf("capacity.placement configuration is required")
	}
	if p.QueueTimeoutSeconds < 0 {
		return nil, fmt.Errorf("capacity.placement.queueTimeoutSeconds must be a nonnegative integer")
	}
	if p.MaxQueuedRequestsPerModel < 0 {
		return nil, fmt.Errorf("capacity.placement.maxQueuedRequestsPerModel must be a nonnegative integer")
	}
	if p.MaxQueuedRequestsPerModel > 10000 {
		return nil, fmt.Errorf("capacity.placement.maxQueuedRequestsPerModel must not exceed 10000")
	}
	if int64(p.QueueTimeoutSeconds) > maxPlacementDurationSeconds {
		return nil, fmt.Errorf("capacity.placement.queueTimeoutSeconds overflows time.Duration")
	}
	if p.LoadMaxAgeSeconds < 0 {
		return nil, fmt.Errorf("capacity.placement.loadMaxAgeSeconds must be a nonnegative integer")
	}
	if int64(p.LoadMaxAgeSeconds) > maxPlacementDurationSeconds {
		return nil, fmt.Errorf("capacity.placement.loadMaxAgeSeconds overflows time.Duration")
	}
	if len(p.GPUs) == 0 {
		return nil, fmt.Errorf("capacity.placement.gpus must contain at least one GPU")
	}

	budgets := make(map[string]int64, len(p.GPUs))
	for i, gpu := range p.GPUs {
		if strings.TrimSpace(gpu.UUID) == "" {
			return nil, fmt.Errorf("capacity.placement.gpus[%d].uuid must be a nonempty string", i)
		}
		if _, duplicate := budgets[gpu.UUID]; duplicate {
			return nil, fmt.Errorf("duplicate GPU uuid %q in capacity.placement.gpus", gpu.UUID)
		}
		if !validGPUID(gpu.UUID) {
			return nil, fmt.Errorf("GPU uuid %q must match format %s", gpu.UUID, gpuIDFormat)
		}
		if IsPCIGPU(gpu.UUID) != IsPCIGPU(p.GPUs[0].UUID) {
			return nil, fmt.Errorf("capacity.placement.gpus cannot mix NVIDIA GPUs with GPUs named by PCI address")
		}
		if gpu.CapacityMiB <= 0 {
			return nil, fmt.Errorf("GPU %q capacityMiB must be a positive integer after driver detection", gpu.UUID)
		}
		if gpu.CapacityMiB > maxPlacementMiB {
			return nil, fmt.Errorf("GPU %q capacityMiB overflows byte conversion", gpu.UUID)
		}
		if gpu.MarginMiB < 0 {
			return nil, fmt.Errorf("GPU %q marginMiB must be a nonnegative integer", gpu.UUID)
		}
		if gpu.MarginMiB > maxPlacementMiB {
			return nil, fmt.Errorf("GPU %q marginMiB overflows byte conversion", gpu.UUID)
		}
		if gpu.ExternalMiB < 0 {
			return nil, fmt.Errorf("GPU %q externalMiB must be a nonnegative integer", gpu.UUID)
		}
		if gpu.ExternalMiB > maxPlacementMiB {
			return nil, fmt.Errorf("GPU %q externalMiB overflows byte conversion", gpu.UUID)
		}
		overhead := gpu.MarginMiB + gpu.ExternalMiB
		if overhead >= gpu.CapacityMiB {
			return nil, fmt.Errorf("GPU %q has an invalid budget: marginMiB + externalMiB must be less than capacityMiB", gpu.UUID)
		}
		budgets[gpu.UUID] = gpu.CapacityMiB - overhead
	}
	return budgets, nil
}

// SlotSavePath returns the directory a llama-server command saves slots in, or
// "" when it does not.
func SlotSavePath(model ModelConfig) string {
	args, err := model.SanitizedCommand()
	if err != nil || len(args) == 0 || !isLlamaServerCommand(args[0]) {
		return ""
	}
	path := ""
	for i, arg := range args {
		if value, ok := strings.CutPrefix(arg, "--slot-save-path="); ok {
			path = value
		} else if arg == "--slot-save-path" && i+1 < len(args) {
			path = args[i+1]
		}
	}
	return path
}

// CanSaveContexts reports whether cmd starts llama-server directly, the only
// backend whose slots can be saved.
func CanSaveContexts(model ModelConfig) bool {
	args, err := model.SanitizedCommand()
	return err == nil && len(args) > 0 && isLlamaServerCommand(args[0])
}

func contextRAMKey(name string) string {
	switch name {
	case "--cache-ram", "-cram":
		return "LLAMA_ARG_CACHE_RAM"
	case "--ctx-checkpoints", "-ctxcp", "--swa-checkpoints":
		return "LLAMA_ARG_CTX_CHECKPOINTS"
	case "--cache-idle-slots", "--no-cache-idle-slots":
		return "LLAMA_ARG_CACHE_IDLE_SLOTS"
	case "--cache-disk", "-cdisk":
		return "LLAMA_ARG_CACHE_DISK"
	}
	return ""
}

func IsContextRAMFlag(arg string) bool {
	name, _, _ := strings.Cut(arg, "=")
	return contextRAMKey(name) != ""
}

func removeContextRAM(key, value string, enabled bool) bool {
	n, err := strconv.Atoi(value)
	switch key {
	case "LLAMA_ARG_CACHE_RAM":
		return !enabled || err == nil && n == 0
	case "LLAMA_ARG_CTX_CHECKPOINTS":
		return !enabled || err == nil && (n == 0 || n == 1)
	case "LLAMA_ARG_CACHE_IDLE_SLOTS":
		switch strings.ToLower(value) {
		case "0", "false", "off", "no":
			return true
		}
		return !enabled
	case "LLAMA_ARG_CACHE_DISK":
		return !enabled
	}
	return false
}

// FilterContextEnv applies the same RAM policy to inherited and model variables.
func FilterContextEnv(env []string, enabled bool) []string {
	return slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		key, value, _ := strings.Cut(entry, "=")
		return removeContextRAM(key, value, enabled)
	})
}

var commandFields = regexp.MustCompile(`\S+`)

// Locate the original spelling by round-tripping the deletion through the
// command splitter. Rejoining argv would lose quoting and line breaks.
func removeCommandArg(cmd string, args []string, index int) (string, error) {
	want := slices.Delete(slices.Clone(args), index, index+1)
	for _, span := range commandFields.FindAllStringIndex(cmd, -1) {
		start, end := span[0], span[1]
		if field, _ := SanitizeCommand(cmd[start:end]); len(field) != 1 || field[0] != args[index] {
			continue
		}
		if start > 0 && cmd[start-1] == ' ' {
			start--
		}
		candidate := cmd[:start] + cmd[end:]
		if got, err := SanitizeCommand(candidate); err == nil && slices.Equal(got, want) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("cannot remove context RAM argument %d without changing other arguments", index)
}

func contextRAMCommand(cmd string, args []string, enabled bool) (string, error) {
	for i := 1; i < len(args); {
		name, value, inline := strings.Cut(args[i], "=")
		key := contextRAMKey(name)
		if key == "" {
			i++
			continue
		}
		end := i + 1
		if !inline && end < len(args) {
			next := args[end]
			if key == "LLAMA_ARG_CACHE_IDLE_SLOTS" {
				switch strings.ToLower(next) {
				case "0", "1", "true", "false", "on", "off", "yes", "no":
					value = next
					end++
				}
			} else if _, err := strconv.Atoi(next); err == nil || !strings.HasPrefix(next, "-") {
				value = next
				end++
			}
		}
		if name == "--no-cache-idle-slots" {
			value = "false"
		}
		if !removeContextRAM(key, value, enabled) {
			i = end
			continue
		}
		for end > i {
			end--
			var err error
			cmd, err = removeCommandArg(cmd, args, end)
			if err != nil {
				return "", err
			}
			args = slices.Delete(args, end, end+1)
		}
	}
	return cmd, nil
}

// WithContextDefaults returns models as their processes are started: without
// contexts in RAM unless ContextsInRAM is set, and with --slot-save-path added
// to the commands that save contexts without naming a directory, which use
// Store.ContextsPath.
func WithContextDefaults(models map[string]ModelConfig, store *Store) (map[string]ModelConfig, error) {
	out := maps.Clone(models)
	for id, model := range models {
		if model.Placement == nil {
			continue
		}
		if args, err := model.SanitizedCommand(); err == nil && isLlamaServerCommand(args[0]) {
			enabled := model.Placement.ContextsInRAM
			model.Cmd, err = contextRAMCommand(model.Cmd, args, enabled)
			if err != nil {
				return nil, fmt.Errorf("model %q: %w", id, err)
			}
			model.Env = FilterContextEnv(model.Env, enabled)
			if !enabled {
				model.Env = append(model.Env, "LLAMA_ARG_CACHE_RAM=0", "LLAMA_ARG_CTX_CHECKPOINTS=1")
			}
			out[id] = model
		}
		if model.Placement.SavedContextsMiB <= 0 || SlotSavePath(model) != "" {
			continue
		}
		dir := store.ContextsPath()
		if dir == "" {
			return nil, fmt.Errorf("model %q: placement.savedContextsMiB requires store.path or --slot-save-path in cmd", id)
		}
		// On its own line: the command may end in a comment.
		model.Cmd = strings.TrimRight(model.Cmd, " \t\r\n") + "\n--slot-save-path " + strconv.Quote(filepath.ToSlash(dir))
		out[id] = model
	}
	return out, nil
}

func validatePlacementModels(budgets map[string]int64, models map[string]ModelConfig) error {
	ids := make([]string, 0, len(models))
	for id := range models {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		model := models[id]
		if model.Placement == nil {
			return fmt.Errorf("model %q: placement is required when capacity placement is active", id)
		}
		if len(model.Capacities) > 0 || model.EvictCost != 0 {
			return fmt.Errorf("model %q: placement cannot be mixed with legacy capacities or evict_cost", id)
		}
		if err := validateModelPlacement(id, model.Placement, budgets); err != nil {
			return err
		}
		if model.Placement.SavedContextsMiB > 0 && !CanSaveContexts(model) {
			return fmt.Errorf("model %q: placement.savedContextsMiB requires a llama-server cmd", id)
		}
		if err := validateModelPlacementUnloadAfter(id, int64(model.UnloadAfter)); err != nil {
			return err
		}
	}
	return nil
}

func validateModelPlacement(id string, p *ModelPlacement, budgets map[string]int64) error {
	if p.Policy != nil {
		policy := p.Policy
		seen := make(map[string]bool, len(policy.GPUs))
		for _, uuid := range policy.GPUs {
			if _, ok := budgets[uuid]; !ok || seen[uuid] {
				return fmt.Errorf("model %q: placement.policy references an unknown or duplicate GPU UUID %q", id, uuid)
			}
			seen[uuid] = true
		}
		switch policy.Mode {
		case "auto":
			if len(policy.GPUs) != 0 {
				return fmt.Errorf("model %q: auto placement.policy must not name GPUs", id)
			}
		case "prefer", "force":
			if len(policy.GPUs) != 1 {
				return fmt.Errorf("model %q: placement.policy %s requires exactly one GPU UUID", id, policy.Mode)
			}
			if p.SingleMiB <= 0 {
				return fmt.Errorf("model %q: placement.policy %s requires singleMiB", id, policy.Mode)
			}
		case "split":
			if len(policy.GPUs) < 2 {
				return fmt.Errorf("model %q: split placement.policy requires at least two GPU UUIDs", id)
			}
			selected := 0
			for _, uuid := range policy.GPUs {
				if p.SplitMiB[uuid] > 0 {
					selected++
				}
			}
			if selected != len(policy.GPUs) || selected != len(p.SplitMiB) {
				return fmt.Errorf("model %q: split placement.policy must match the complete splitMiB GPU set", id)
			}
		default:
			return fmt.Errorf("model %q: placement.policy.mode must be auto, prefer, force or split", id)
		}
	}
	if p.SingleMiB < 0 {
		return fmt.Errorf("model %q: placement.singleMiB must be a nonnegative integer", id)
	}
	if p.SingleMiB > maxPlacementMiB {
		return fmt.Errorf("model %q: placement.singleMiB overflows byte conversion", id)
	}
	if p.MaxReplicas < 0 || p.MaxReplicas > 2 {
		return fmt.Errorf("model %q: placement.maxReplicas must be 0, 1 or 2", id)
	}
	if p.ReplicaMinSavingsSeconds < 0 || int64(p.ReplicaMinSavingsSeconds) > maxPlacementDurationSeconds {
		return fmt.Errorf("model %q: placement.replicaMinSavingsSeconds must be nonnegative and fit in time.Duration", id)
	}
	if p.ReplicaQueueThreshold < 0 {
		return fmt.Errorf("model %q: placement.replicaQueueThreshold must be nonnegative", id)
	}
	if p.ReplicaTTLSeconds < 0 || int64(p.ReplicaTTLSeconds) > maxPlacementDurationSeconds {
		return fmt.Errorf("model %q: placement.replicaTTLSeconds must be nonnegative and fit in time.Duration", id)
	}
	if p.MaxReplicas < 2 && (p.ReplicaMinSavingsSeconds > 0 || p.ReplicaQueueThreshold > 0 || p.ReplicaTTLSeconds > 0) {
		return fmt.Errorf("model %q: replica policy settings require placement.maxReplicas: 2", id)
	}
	if p.ReplicaProactiveRequests < 0 || p.ReplicaProactiveRequests > maxProactiveRequests {
		return fmt.Errorf("model %q: placement.replicaProactiveRequests must be between 0 and %d", id, maxProactiveRequests)
	}
	if p.ReplicaProactiveWindowSeconds < 0 || int64(p.ReplicaProactiveWindowSeconds) > maxPlacementDurationSeconds {
		return fmt.Errorf("model %q: placement.replicaProactiveWindowSeconds must be nonnegative and fit in time.Duration", id)
	}
	if (p.ReplicaProactiveRequests > 0) != (p.ReplicaProactiveWindowSeconds > 0) {
		return fmt.Errorf("model %q: placement.replicaProactiveRequests and placement.replicaProactiveWindowSeconds must be set together", id)
	}
	if p.ReplicaProactiveRequests > 0 && p.MaxReplicas < 2 {
		return fmt.Errorf("model %q: placement.replicaProactiveRequests requires placement.maxReplicas: 2", id)
	}
	if p.ReplicaProactiveRequests > 0 && p.Protected {
		return fmt.Errorf("model %q: placement.replicaProactiveRequests cannot be used with placement.protected, since a protected copy never makes room for other models", id)
	}
	if p.MaxContextTokens < 0 || p.MaxContextTokens > maxPlacementContextTokens {
		return fmt.Errorf("model %q: placement.maxContextTokens must be between 0 and %d", id, maxPlacementContextTokens)
	}

	if p.SavedContextsMiB < 0 || p.SavedContextsMiB > maxPlacementMiB {
		return fmt.Errorf("model %q: placement.savedContextsMiB must be between 0 and %d", id, int64(maxPlacementMiB))
	}

	singleViable := false
	if p.SingleMiB > 0 {
		for _, budget := range budgets {
			if p.SingleMiB <= budget {
				singleViable = true
				break
			}
		}
	}
	if p.Policy != nil {
		switch p.Policy.Mode {
		case "force":
			singleViable = p.SingleMiB <= budgets[p.Policy.GPUs[0]]
		case "split":
			singleViable = false
		}
	}
	if p.MaxReplicas == 2 {
		if p.SingleMiB <= 0 {
			return fmt.Errorf("model %q: placement.maxReplicas 2 requires a positive singleMiB", id)
		}
		fittingGPUs := 0
		for _, budget := range budgets {
			if p.SingleMiB <= budget {
				fittingGPUs++
			}
		}
		if fittingGPUs < 2 {
			return fmt.Errorf("model %q: placement.maxReplicas 2 requires singleMiB to fit on at least 2 GPU budgets", id)
		}
	}

	splitViable := false
	if p.SplitMiB != nil {
		if len(p.SplitMiB) < 2 {
			return fmt.Errorf("model %q: placement.splitMiB must contain at least 2 GPU participants", id)
		}
		uuids := make([]string, 0, 2)
		for uuid := range p.SplitMiB {
			uuids = append(uuids, uuid)
		}
		sort.Strings(uuids)
		splitViable = true
		for _, uuid := range uuids {
			need := p.SplitMiB[uuid]
			if need <= 0 {
				return fmt.Errorf("model %q: placement.splitMiB.%s must be a positive integer", id, uuid)
			}
			if need > maxPlacementMiB {
				return fmt.Errorf("model %q: placement.splitMiB.%s overflows byte conversion", id, uuid)
			}
			if !validGPUID(uuid) {
				return fmt.Errorf("model %q: placement.splitMiB key %q must match format %s", id, uuid, gpuIDFormat)
			}
			if IsPCIGPU(uuid) {
				return fmt.Errorf("model %q: placement.splitMiB supports NVIDIA GPUs only", id)
			}
			budget, found := budgets[uuid]
			if !found {
				return fmt.Errorf("model %q: placement.splitMiB references unknown GPU uuid %q", id, uuid)
			}
			if need > budget {
				splitViable = false
			}
		}
	}
	if p.Policy != nil && p.Policy.Mode == "force" {
		splitViable = false
	}

	if !singleViable && !splitViable {
		return fmt.Errorf("model %q: no viable plan for placement", id)
	}
	return nil
}

func validateModelPlacementUnloadAfter(id string, unloadAfter int64) error {
	if unloadAfter > maxPlacementDurationSeconds {
		return fmt.Errorf("model %q: ttl %d overflows time.Duration in placement mode (max %d seconds)", id, unloadAfter, maxPlacementDurationSeconds)
	}
	return nil
}
