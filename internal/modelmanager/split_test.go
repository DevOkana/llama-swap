package modelmanager

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
)

const (
	splitGPU0 = "GPU-11111111-1111-1111-1111-111111111111"
	splitGPU1 = "GPU-22222222-2222-2222-2222-222222222222"
)

func splitGPUs(a, b int64) []config.PlacementGPU {
	return []config.PlacementGPU{
		{UUID: splitGPU0, CapacityMiB: a + 1024, MarginMiB: 1024},
		{UUID: splitGPU1, CapacityMiB: b + 1024, MarginMiB: 1024},
	}
}

// splitModel has layers of the given GiB, with no output layer weights.
func splitModel(gibPerLayer ...int64) *ggufHeader {
	h := &ggufHeader{Arch: "q", Meta: map[string]any{
		"q.block_count": int64(len(gibPerLayer)), "q.attention.head_count": int64(8),
		"q.embedding_length": int64(1024), "q.context_length": int64(262144),
	}}
	for i, size := range gibPerLayer {
		h.Tensors = append(h.Tensors, ggufTensor{Name: "blk." + strconv.Itoa(i) + ".w", Size: size << 30})
	}
	return h
}

func even(layers int, gibPerLayer int64) []int64 {
	out := make([]int64, layers)
	for i := range out {
		out[i] = gibPerLayer
	}
	return out
}

func splitEstimate(t *testing.T, h *ggufHeader, cmd string) *Estimate {
	t.Helper()
	e, err := estimate([]*ggufHeader{h}, 0, 4096, "q8_0", 0, 0, cmd)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// checkSplit verifies a plan the way the launch uses it: the amounts are the
// reservation and, as they are, the --tensor-split ratios.
func checkSplit(t *testing.T, e *Estimate, p *SplitPlan) {
	t.Helper()
	a, b := p.GPUs[0], p.GPUs[1]
	n := len(e.split.layers)
	share := float64(a.ReserveMiB) / float64(a.ReserveMiB+b.ReserveMiB)
	first := 0
	for il := range n {
		if float32(il)/float32(n) < float32(share) {
			first++
		}
	}
	if first != a.Layers || a.Layers+b.Layers != n {
		t.Fatalf("llama.cpp puts %d layers on the first GPU, plan says %d and %d of %d", first, a.Layers, b.Layers, n)
	}
	used := [2]float64{e.split.first + e.split.each, e.split.each}
	for il, bytes := range e.split.layers {
		if il < first {
			used[0] += bytes
		} else {
			used[1] += bytes
		}
	}
	for i, gpu := range p.GPUs {
		if used[i]/(1<<20) > float64(gpu.ReserveMiB) || gpu.ReserveMiB > gpu.UsableMiB || gpu.NeedMiB > gpu.ReserveMiB {
			t.Fatalf("GPU %d uses %.0f MiB of %+v", i, used[i]/(1<<20), gpu)
		}
	}
}

func TestSplit_CostsMatchTheEstimate(t *testing.T) {
	h := splitModel(even(8, 2)...)
	h.Meta["q.nextn_predict_layers"] = int64(1)
	h.Tensors = append(h.Tensors, ggufTensor{Name: "token_embd.weight", Size: 1 << 30}, ggufTensor{Name: "output_norm.weight", Size: 1 << 20})
	e, err := estimate([]*ggufHeader{h}, 1<<30, 65536, "q8_0", 0, 0, "llama-server -ngl all -np 2 --spec-type draft-mtp")
	if err != nil {
		t.Fatal(err)
	}
	total := e.split.first + e.split.each
	for _, bytes := range e.split.layers {
		total += bytes
	}
	if math.Abs(total/gib-e.VRAMGiB) > 0.001 {
		t.Fatalf("split costs add up to %.3f GiB, the estimate is %.3f GiB", total/gib, e.VRAMGiB)
	}
	if e.split.layers[8] != 1<<30+1<<20 {
		t.Fatalf("output layer %v: the tied output stays with the last layer", e.split.layers[8])
	}
}

// What llama.cpp reported for the first of two GPUs, in MiB.
func TestSplit_ComputeCoversMeasuredBuffers(t *testing.T) {
	for _, m := range []struct {
		name                       string
		ctx, seqs, ubatch, embd, k int64
		measured                   float64
	}{
		{"hybrid 27B", 262144, 1, 1024, 5120, 1024, 3492.16},
		{"hybrid 27B", 262144, 1, 256, 5120, 1024, 1641.04},
		{"hybrid 27B", 32768, 1, 512, 5120, 1024, 466.08},
		{"hybrid 27B", 262144, 2, 1024, 5120, 1024, 2468.16},
		{"hybrid 27B", 131072, 4, 512, 5120, 1024, 850.08},
		{"MoE 30B", 131072, 1, 1024, 2048, 512, 1496.11},
		{"MoE 30B", 32768, 1, 512, 2048, 512, 300.05},
		{"sliding window 26B", 131072, 1, 1024, 2816, 1024, 1805.44},
		{"sliding window 26B", 32768, 1, 1024, 2816, 1024, 690.69},
		{"dense 14B", 131072, 1, 1024, 5120, 1024, 1876.11},
		{"dense 7B", 32768, 1, 512, 4096, 1024, 392.05},
	} {
		got := splitComputeBytes(m.ctx, m.ctx/m.seqs, m.ubatch, m.embd, m.k) / (1 << 20)
		if got < m.measured || got > m.measured*1.3 {
			t.Errorf("%s, context %d, %d sequences, batch %d: %.0f MiB, measured %.0f", m.name, m.ctx, m.seqs, m.ubatch, got, m.measured)
		}
	}
}

func TestSplit_BuffersFollowTheBatch(t *testing.T) {
	each := func(cmd string) float64 {
		e, err := estimate([]*ggufHeader{splitModel(even(40, 1)...)}, 0, 262144, "q8_0", 0, 0, cmd)
		if err != nil {
			t.Fatal(err)
		}
		return e.split.each / (1 << 20)
	}
	small, large := each("llama-server -ngl all -np 1 -ub 512"), each("llama-server -ngl all -np 1 -ub 1024")
	if large-small < 1024 {
		t.Fatalf("batch 512 reserves %.0f MiB, batch 1024 %.0f", small, large)
	}
	if two := each("llama-server -ngl all -np 2 -ub 1024"); two >= large {
		t.Fatalf("two sequences share the context: %.0f MiB, one alone %.0f", two, large)
	}
	if shared := each("llama-server -ngl all -np 2 -kvu -ub 1024"); shared != large {
		t.Fatalf("unified context: %.0f MiB, want %.0f", shared, large)
	}
}

func TestSplit_Plan(t *testing.T) {
	for name, tc := range map[string]struct {
		model  *ggufHeader
		a, b   int64
		layers int // on the first GPU, 0 = any
	}{
		"equal GPUs":         {splitModel(even(40, 1)...), 23000, 23000, 0},
		"asymmetric GPUs":    {splitModel(even(32, 1)...), 23000, 15000, 0},
		"small GPU first":    {splitModel(even(32, 1)...), 15000, 23000, 0},
		"many layers, tight": {splitModel(even(40, 1)...), 22800, 22800, 0},
		"two layers":         {splitModel(8, 8), 12000, 23000, 1},
	} {
		t.Run(name, func(t *testing.T) {
			e := splitEstimate(t, tc.model, "llama-server -ngl all")
			p, err := planSplit(e, splitGPUs(tc.a, tc.b))
			if err != nil {
				t.Fatal(err)
			}
			checkSplit(t, e, p)
			if tc.layers != 0 && p.GPUs[0].Layers != tc.layers {
				t.Fatalf("%d layers on the first GPU, want %d", p.GPUs[0].Layers, tc.layers)
			}
		})
	}
}

func TestSplit_PicksTheRoomiestPair(t *testing.T) {
	gpus := append(splitGPUs(11000, 23000), config.PlacementGPU{UUID: "GPU-33333333-3333-3333-3333-333333333333", CapacityMiB: 23000})
	e := splitEstimate(t, splitModel(even(28, 1)...), "llama-server -ngl all")
	p, err := planSplit(e, gpus)
	if err != nil {
		t.Fatal(err)
	}
	if p.GPUs[0].UUID != splitGPU1 || p.GPUs[1].UUID != gpus[2].UUID {
		t.Fatalf("chose %+v", p.GPUs)
	}
}

func TestSplit_Refuses(t *testing.T) {
	enough := splitGPUs(23000, 23000)
	for name, tc := range map[string]struct {
		model *ggufHeader
		cmd   string
		gpus  []config.PlacementGPU
		want  string
	}{
		"too large":          {splitModel(even(50, 1)...), "llama-server -ngl all", enough, "MiB short"},
		"no legal layer cut": {splitModel(20, 2, 20), "llama-server -ngl all", splitGPUs(22000, 22000), "MiB short"},
		// Reserving for the heavy layers would also hand that GPU more layers.
		"heavy layers first":     {splitModel(9, 9, 1, 1, 1, 1, 1, 1, 1, 1), "llama-server -ngl all", enough, "MiB short"},
		"one GPU":                {splitModel(even(30, 1)...), "llama-server -ngl all", enough[:1], "two GPUs"},
		"layers on the CPU":      {splitModel(even(30, 1)...), "llama-server -ngl 10", enough, "on the CPU"},
		"experts on the CPU":     {splitModel(even(30, 1)...), "llama-server -ngl all --n-cpu-moe 4", enough, "by hand"},
		"KV cache on the CPU":    {splitModel(even(30, 1)...), "llama-server -ngl all -nkvo", enough, "KV cache"},
		"row mode":               {splitModel(even(30, 1)...), "llama-server -ngl all --split-mode=row", enough, "split mode row"},
		"divided by hand":        {splitModel(even(30, 1)...), "llama-server -ngl all -ts 1,1", enough, "by hand"},
		"draft model":            {splitModel(even(30, 1)...), "llama-server -ngl all -md d.gguf", enough, "draft"},
		"no attention metadata":  {&ggufHeader{Arch: "q", Meta: map[string]any{"q.block_count": int64(2)}}, "llama-server -ngl all", enough, "KV cache"},
		"GPU taken by something": {splitModel(even(30, 1)...), "llama-server -ngl all", []config.PlacementGPU{enough[0], {UUID: splitGPU1, CapacityMiB: 24000, ExternalMiB: 23000}}, "MiB short"},
	} {
		t.Run(name, func(t *testing.T) {
			p, err := planSplit(splitEstimate(t, tc.model, tc.cmd), tc.gpus)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("plan %+v, error %v, want %q", p, err, tc.want)
			}
		})
	}
}

// Versions of llama.cpp differ in whether prediction layers count as layers,
// which moves the cut. Both must fit.
func TestSplit_CoversBothCutsWithPredictionLayers(t *testing.T) {
	h := splitModel(even(36, 1)...)
	h.Meta["q.nextn_predict_layers"] = int64(3)
	e := splitEstimate(t, h, "llama-server -ngl all")
	p, err := planSplit(e, splitGPUs(23000, 23000))
	if err != nil {
		t.Fatal(err)
	}
	checkSplit(t, e, p)
	share := float64(p.GPUs[0].ReserveMiB) / float64(p.GPUs[0].ReserveMiB+p.GPUs[1].ReserveMiB)
	cut := firstLayers(share, len(e.split.layers)-3)
	second := e.split.each
	for _, bytes := range e.split.layers[cut:] {
		second += bytes
	}
	if second/(1<<20) > float64(p.GPUs[1].ReserveMiB) {
		t.Fatalf("with %d layers first the second GPU needs %.0f MiB of %d", cut, second/(1<<20), p.GPUs[1].ReserveMiB)
	}
}

func TestSplit_Registration(t *testing.T) {
	m, cfgPath, models, _ := newTestManager(t, true, []string{"secret"})
	text := fmt.Sprintf(`models:
  first:
    cmd: llama-server --port ${PORT} -m /m/a.gguf
    placement: {singleMiB: 1000}
routing:
  router:
    use: capacity
    settings:
      capacity:
        placement:
          gpus:
            - {uuid: %s, capacityMiB: 4600, marginMiB: 600}
            - {uuid: %s, capacityMiB: 4600, marginMiB: 600}
`, splitGPU0, splitGPU1)
	if err := os.WriteFile(cfgPath, []byte(text), 0o640); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ModelManager = config.ModelManagerConfig{
		Enabled: true, APIKeys: []string{"secret"}, AuditLog: filepath.Join(filepath.Dir(cfgPath), "audit.jsonl"),
		Dirs:      []config.ModelManagerDir{{ID: "cold", Path: models}},
		Templates: map[string]config.ModelManagerTemplate{"p40": {Cmd: "llama-server --port ${PORT} -ngl all -np 1", DefaultCtx: 32768, MaxCtx: 65536, KVTypes: []string{"f16"}}},
	}.WithDefaults()
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
	// 8 layers that keep 16 KiB of KV cache per token: 4 GiB at 32K.
	file := filepath.Join(models, "org", "repo", "m.gguf")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, buildGGUF(t, []kv{
		{"general.architecture", 8, "test"},
		{"test.block_count", 4, uint32(8)},
		{"test.embedding_length", 4, uint32(4096)},
		{"test.attention.head_count", 4, uint32(32)},
		{"test.context_length", 4, uint32(65536)},
	}, []struct {
		name string
		size int
	}{{"token_embd.weight", 4096}, {"blk.0.attn_q.weight", 1000}}), 0o644); err != nil {
		t.Fatal(err)
	}

	post := func(req RegisterRequest) (RegisterPlan, string, int) {
		t.Helper()
		w := call(m, "POST", "/api/manager/register/preview", "secret", req, nil)
		var body struct {
			RegisterPlan
			Code string `json:"code"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%v: %s", err, w.Body)
		}
		return body.RegisterPlan, body.Code, w.Code
	}
	req := RegisterRequest{Name: "big", Template: "p40", Dir: "cold", Repo: "org/repo", File: "m.gguf", Ctx: 32768, KVType: "f16", Policy: "gpu"}
	if _, code, status := post(req); status != http.StatusBadRequest || code != "split_available" {
		t.Fatalf("without asking for a split: %d %q", status, code)
	}

	req.Split = true
	plan, code, status := post(req)
	if status != http.StatusOK || plan.Split == nil || plan.PlacementSingleMiB != 0 {
		t.Fatalf("split preview: %d %s", status, call(m, "POST", "/api/manager/register/preview", "secret", req, nil).Body)
	}
	if want := "splitMiB:"; !strings.Contains(plan.Diff, want) || strings.Contains(plan.Diff, "singleMiB") {
		t.Fatalf("diff:\n%s", plan.Diff)
	}

	req.Ctx = 65536
	if _, code, status := post(req); status != http.StatusBadRequest || code != "split_not_possible" {
		t.Fatalf("a context too large for both: %d %q", status, code)
	}
	req.Ctx = 8192
	if _, code, status := post(req); status != http.StatusBadRequest || code != "split_not_needed" {
		t.Fatalf("a model that fits on one GPU: %d %q", status, code)
	}

	req.Ctx, req.CtxAuto = 0, true
	plan, code, status = post(req)
	if status != http.StatusOK || plan.Split == nil || plan.Ctx < 32768 {
		t.Fatalf("automatic context: %d %q %+v", status, code, plan)
	}

	req.ConfigSHA, req.PlanSHA = plan.ConfigSHA, plan.PlanSHA
	if w := call(m, "POST", "/api/manager/register/apply", "secret", req, nil); w.Code != http.StatusOK {
		t.Fatalf("apply: %d %s", w.Code, w.Body)
	}
	saved, err := config.LoadConfig(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if got := saved.Models["big"].Placement; got == nil || !maps.Equal(got.SplitMiB, plan.Split.splitMiB()) {
		t.Fatalf("saved %+v, want %v", got, plan.Split.splitMiB())
	}
}

func TestSplit_SuggestedForConfiguredModels(t *testing.T) {
	cfg := config.Config{Models: map[string]config.ModelConfig{}}
	cfg.Routing.Router.Use = "capacity"
	placement := &config.PlacementConfig{GPUs: splitGPUs(3800, 3800)}
	cfg.Routing.Router.Settings.Capacity = &config.CapacityConfig{Placement: placement}
	file := filepath.Join(tempDir(t), "m.gguf")
	if err := os.WriteFile(file, buildGGUF(t, []kv{
		{"general.architecture", 8, "test"},
		{"test.block_count", 4, uint32(8)},
		{"test.embedding_length", 4, uint32(4096)},
		{"test.attention.head_count", 4, uint32(32)},
	}, nil), 0o644); err != nil {
		t.Fatal(err)
	}
	m := New("", "", nil)
	row := func(ctx int, p *config.ModelPlacement) modelCapacity {
		t.Helper()
		cfg.Models["big"] = config.ModelConfig{Cmd: fmt.Sprintf("llama-server -m %s -ngl all -c %d", file, ctx), Placement: p}
		return m.capacities(cfg, nil, false, 0, 0)[0]
	}
	if c := row(32768, nil); c.SuggestedSplit == nil || c.SplitNote != "" {
		t.Fatalf("no split suggested: %+v", c)
	}
	if c := row(4096, nil); c.SuggestedSplit != nil || c.SplitNote != "" {
		t.Fatalf("a model that fits on one GPU got %+v %q", c.SuggestedSplit, c.SplitNote)
	}
	if c := row(131072, nil); c.SuggestedSplit != nil || !strings.Contains(c.SplitNote, "MiB short") {
		t.Fatalf("a model too large for both got %+v %q", c.SuggestedSplit, c.SplitNote)
	}
	if c := row(32768, &config.ModelPlacement{SplitMiB: map[string]int64{splitGPU0: 1, splitGPU1: 1}}); c.SuggestedSplit != nil {
		t.Fatal("an explicit split must win")
	}
}

func TestSplit_RefusesGPUsNamedByPCIAddress(t *testing.T) {
	gpus := splitGPUs(23000, 23000)
	gpus[0].UUID, gpus[1].UUID = "PCI-0000:03:00.0", "PCI-0000:04:00.0"
	p, err := planSplit(splitEstimate(t, splitModel(even(36, 1)...), "llama-server -ngl all"), gpus)
	if err == nil || !strings.Contains(err.Error(), "NVIDIA") {
		t.Fatalf("plan %+v, error %v", p, err)
	}
}
