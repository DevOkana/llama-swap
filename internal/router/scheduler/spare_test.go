package scheduler

import (
	"errors"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/swaputil"
)

func TestFIFO_SpareOnlyNeverEvictsOrWaits(t *testing.T) {
	ask := func(s *FIFO) error {
		r := req("a")
		r.SpareOnly = true
		r.Admit = make(chan error, 1)
		s.OnRequest(r)
		if len(s.queued) != 0 {
			t.Errorf("queued=%d want 0", len(s.queued))
		}
		return <-r.Admit
	}

	t.Run("starts when nothing has to stop", func(t *testing.T) {
		eff := newFakeEffects()
		eff.states["a"] = process.StateStopped
		s := newFIFO(&stubPlanner{}, eff)
		if err := ask(s); err != nil || eff.startsFor("a") != 1 {
			t.Fatalf("err=%v starts=%d", err, eff.startsFor("a"))
		}
	})

	t.Run("refused when another model would stop", func(t *testing.T) {
		eff := newFakeEffects()
		eff.states["a"], eff.states["b"] = process.StateStopped, process.StateReady
		s := newFIFO(&stubPlanner{evict: map[string][]string{"a": {"b"}}}, eff)
		if err := ask(s); !errors.Is(err, swaputil.ErrNoSpareMemory) || eff.startsFor("a") != 0 {
			t.Fatalf("err=%v starts=%d", err, eff.startsFor("a"))
		}
	})

	t.Run("refused while another model loads", func(t *testing.T) {
		eff := newFakeEffects()
		eff.states["a"], eff.states["b"] = process.StateStopped, process.StateStopped
		s := newFIFO(&stubPlanner{}, eff)
		s.OnRequest(req("b"))
		if err := ask(s); !errors.Is(err, swaputil.ErrLoadInProgress) || eff.startsFor("a") != 0 {
			t.Fatalf("err=%v starts=%d", err, eff.startsFor("a"))
		}
	})
}

func TestFIFOPlacement_SpareOnlyNeverEvictsOrWaits(t *testing.T) {
	rig := func(gpus int, companion int64) (*FIFO, *fakePlacementEffects) {
		f := newFakePlacementEffects(fifoReplicaGPUs(placementNow, gpus))
		f.stopConfirms = true
		f.setState("main", process.StateStopped)
		f.setState("extra", process.StateStopped)
		s, _ := newReplicaFIFO(t, f, map[string]PlacementModel{
			"main":  placementModel(15 * placementGiB),
			"extra": placementModel(companion),
		}, nil, 1)
		s.OnRequest(HandlerReq{Model: "main", Ctx: replicaContext("main"), RequestID: "main", Respond: make(chan HandlerResp, 1)})
		return s, f
	}
	ask := func(s *FIFO) error {
		admit := make(chan error, 1)
		s.OnRequest(HandlerReq{Model: "extra", Ctx: replicaContext("extra"), RequestID: "extra", SpareOnly: true, Admit: admit, Respond: make(chan HandlerResp, 1)})
		return <-admit
	}
	idle := func(s *FIFO, f *fakePlacementEffects) {
		completeReplicaLoad(t, s, f, "main")
		s.OnServeDone(ServeDoneEvent{ModelID: "main", RequestID: "main"})
	}

	t.Run("loads into what is left of the same GPU", func(t *testing.T) {
		s, f := rig(1, 4*placementGiB)
		if err := ask(s); !errors.Is(err, swaputil.ErrLoadInProgress) {
			t.Fatalf("while main loads: %v", err)
		}
		idle(s, f)
		if err := ask(s); err != nil {
			t.Fatal(err)
		}
		if len(f.starts) != 2 || f.starts[1].model != "extra" || len(f.stops) != 0 {
			t.Fatalf("starts=%+v stops=%+v", f.starts, f.stops)
		}
	})

	t.Run("does not stop an idle model", func(t *testing.T) {
		s, f := rig(1, 12*placementGiB)
		idle(s, f)
		if err := ask(s); !errors.Is(err, swaputil.ErrNoSpareMemory) {
			t.Fatalf("err=%v", err)
		}
		if len(f.starts) != 1 || len(f.stops) != 0 || len(s.queued) != 0 {
			t.Fatalf("starts=%d stops=%d queued=%d", len(f.starts), len(f.stops), len(s.queued))
		}
		if got := s.reserved["extra"]; got != 0 {
			t.Fatalf("reserved=%d want 0", got)
		}
		s.OnRequest(HandlerReq{Model: "extra", Ctx: replicaContext("real"), RequestID: "real", Respond: make(chan HandlerResp, 1)})
		if len(f.stops) != 1 {
			t.Fatal("an ordinary request must still be able to stop the idle model")
		}
	})

	t.Run("a failed load is not retried by stopping a model", func(t *testing.T) {
		s, f := rig(2, 12*placementGiB)
		idle(s, f)
		if err := ask(s); err != nil {
			t.Fatal(err)
		}
		f.setState("extra", process.StateStopped)
		s.OnSwapDone(f.done("extra", errors.New("exited")))
		if len(f.starts) != 2 || len(f.stops) != 0 || len(s.queued) != 0 {
			t.Fatalf("starts=%d stops=%d queued=%d", len(f.starts), len(f.stops), len(s.queued))
		}
		if f.errored("extra") != 1 || s.reserved["extra"] != 0 {
			t.Fatalf("errored=%d reserved=%d", f.errored("extra"), s.reserved["extra"])
		}
	})
}
