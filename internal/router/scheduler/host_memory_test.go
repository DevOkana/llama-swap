package scheduler

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestFIFO_HostMemory(t *testing.T) {
	s, f, _ := elasticFixture(t, 3, 1, 1)
	s.OnHostMemory(time.Now(), 10, 1<<30, map[string]HostUse{})
	s.OnRequest(reqCh("m"))
	s.OnRequest(reqCh("other"))
	require.Len(t, f.starts, 1)
	require.Len(t, s.queued, 1)
	s.OnCancel(s.queued[0])
	require.Empty(t, s.queued)
	s.OnHostMemory(time.Now(), 1, 1<<30, map[string]HostUse{"m": {Held: 9}})
	completeReplicaLoad(t, s, f, "m")
	s.OnHostMemory(time.Now(), 1, 1<<30, map[string]HostUse{"m": {Held: 5}})
	s.OnRequest(reqCh("m"))
	require.Len(t, f.starts, 1)
	data, err := json.Marshal(s.Learned())
	require.NoError(t, err)
	var saved map[string]LearnedTimes
	require.NoError(t, json.Unmarshal(data, &saved))
	s, f, _ = elasticFixture(t, 3, 1, 1)
	s.RestoreLearned(saved)
	s.OnHostMemory(time.Now(), 8, 8, nil)
	s.OnRequest(reqCh("m"))
	require.Empty(t, f.starts)
	require.ErrorContains(t, f.grants[0].err, "host-memory")
	// Memory that another program holds for a while is waited for.
	s.OnHostMemory(time.Now(), 8, 9, nil)
	s.OnRequest(reqCh("m"))
	require.Empty(t, f.starts)
	require.Len(t, s.queued, 1)
	s.OnHostMemory(time.Now(), 9, 9, nil)
	require.Len(t, f.starts, 1)
}

func TestFIFO_HostEviction(t *testing.T) {
	s, f, clock := elasticFixture(t, 3, 1, 1)
	f.stopConfirms = true
	for _, id := range []string{"small", "other"} {
		s.OnRequest(reqCh(id))
		completeReplicaLoad(t, s, f, id)
		s.OnServeDone(ServeDoneEvent{ModelID: id})
		*clock = clock.Add(time.Second)
	}
	s.placement.host.learn("m", 4096, 6)
	s.OnHostMemory(time.Now(), 1, 1<<30, map[string]HostUse{"small": {Held: 5}, "other": {Held: 6}})
	companion := reqCh("m")
	companion.SpareOnly = true
	s.OnRequest(companion)
	require.Empty(t, f.stops)
	require.Empty(t, s.queued)
	require.Len(t, f.starts, 2)
	s.placement.residents["small"].protected = true
	s.placement.residents["other"].protected = true
	s.OnRequest(reqCh("m"))
	require.Len(t, s.queued, 1)
	require.Empty(t, f.stops)
	s.placement.residents["small"].protected = false
	s.placement.residents["other"].protected = false
	s.drainQueuePlacement()
	require.Len(t, f.stops, 1)
	require.Equal(t, []string{"small"}, f.stops[0].ids)
	s.OnHostMemory(time.Now(), 6, 1<<30, map[string]HostUse{"other": {Held: 6}})
	require.Len(t, f.starts, 3)
	require.Empty(t, s.queued)
}

func TestFIFO_HostCode(t *testing.T) {
	s, f, _ := elasticFixture(t, 3, 1, 1)
	s.OnRequest(reqCh("small"))
	s.OnHostMemory(time.Now(), 9, 9, map[string]HostUse{"small": {Held: 5, Code: 2}})
	completeReplicaLoad(t, s, f, "small")
	require.Equal(t, int64(7), s.placement.host.peaks["small"][4096])
	s.OnServeDone(ServeDoneEvent{ModelID: "small"})
	// Unloading returns what the instance held; its code was never counted.
	s.placement.host.learn("m", 4096, 7)
	s.OnHostMemory(time.Now(), 1, 9, map[string]HostUse{"small": {Held: 5, Code: 2}})
	s.OnRequest(reqCh("m"))
	require.Empty(t, f.stops)
	require.Len(t, s.queued, 1)
}

func TestFIFO_HostUnmeasured(t *testing.T) {
	for _, idle := range []bool{true, false} {
		s, f, _ := elasticFixture(t, 3, 1, 1)
		s.OnRequest(reqCh("small"))
		s.OnHostMemory(time.Now(), 9, 9, map[string]HostUse{"small": {Held: 6}})
		completeReplicaLoad(t, s, f, "small")
		if idle {
			s.OnServeDone(ServeDoneEvent{ModelID: "small"})
		}
		s.OnHostMemory(time.Now(), 3, 9, map[string]HostUse{"small": {Held: 6}})
		s.OnRequest(reqCh("m"))
		if idle {
			require.Len(t, f.stops, 1, "makes room as for the largest known model")
		} else {
			require.Empty(t, f.stops)
			require.Len(t, f.starts, 2, "is not blocked by a guess")
		}
	}
}

func TestFIFO_HostReservations(t *testing.T) {
	s, f, _ := elasticFixture(t, 3, 1, 1)
	h := &s.placement.host
	h.learn("m", 4096, 6)
	h.learn("small", 4096, 5)
	s.OnHostMemory(time.Now(), 10, 10, nil)
	s.OnRequest(reqCh("m"))
	s.OnRequest(reqCh("small"))
	require.Len(t, f.starts, 1)
	// A finished load stays reserved until a reading shows its memory.
	before := time.Now()
	completeReplicaLoad(t, s, f, "m")
	require.Len(t, f.starts, 1)
	s.OnHostMemory(before, 10, 10, nil)
	require.Len(t, f.starts, 1)
	s.OnHostMemory(time.Now(), 5, 10, map[string]HostUse{"m": {Held: 5}})
	require.Len(t, f.starts, 2)
}

func TestFIFO_HostLoadPartlyRead(t *testing.T) {
	s, f, _ := elasticFixture(t, 3, 1, 1)
	s.OnRequest(reqCh("other"))
	completeReplicaLoad(t, s, f, "other")
	s.OnServeDone(ServeDoneEvent{ModelID: "other"})
	s.placement.host.learn("m", 4096, 6)
	s.placement.host.learn("small", 4096, 5)
	s.OnHostMemory(time.Now(), 12, 20, map[string]HostUse{"other": {Held: 4}})
	s.OnRequest(reqCh("m"))
	s.OnHostMemory(time.Now(), 7, 20, map[string]HostUse{"other": {Held: 4}, "m": {Held: 5}})
	s.OnRequest(reqCh("small"))
	require.Empty(t, f.stops, "only what m still lacks is reserved")
	require.Len(t, f.starts, 3)
}

func TestFIFO_HostDisabledOrStale(t *testing.T) {
	for _, at := range []time.Time{{}, time.Now().Add(-hostReadingMaxAge)} {
		s, f, _ := elasticFixture(t, 3, 1, 1)
		s.placement.host.learn("m", 4096, 99)
		s.placement.host.at = at
		s.OnRequest(reqCh("m"))
		s.OnRequest(reqCh("other"))
		require.Len(t, f.starts, 2)
	}
}

func TestFIFO_HostBusyAndReuse(t *testing.T) {
	s, f, _ := elasticFixture(t, 3, 2, 1)
	s.OnRequest(reqCh("small"))
	completeReplicaLoad(t, s, f, "small")
	s.placement.host.learn("m", 4096, 6<<20)
	s.OnHostMemory(time.Now(), 1<<20, 1<<30, map[string]HostUse{"small": {Held: 5 << 20}})
	req := reqCh("m")
	d, _ := s.placementPlanForRequest(req, "m", placementNow)
	require.Equal(t, ReasonHostMemory, d.Reason)
	require.Contains(t, d.Detail, "free 1 MiB, need 6 MiB")
	s.OnRequest(req)
	require.Len(t, s.queued, 1)
	s.OnRequest(reqCh("small"))
	require.Equal(t, 2, s.inFlight["small"])
	require.Empty(t, f.stops)
	s.OnServeDone(ServeDoneEvent{ModelID: "small"})
	require.Empty(t, f.stops)
	f.stopConfirms = true
	s.OnServeDone(ServeDoneEvent{ModelID: "small"})
	require.Len(t, f.stops, 1)
	s.OnHostMemory(time.Now(), 6<<20, 1<<30, nil)
	require.Len(t, f.starts, 2)
}

func TestFIFO_HostSignature(t *testing.T) {
	s, _, _ := elasticFixture(t, 2, 1, 1)
	s.placement.host.learn("m", 4096, 99)
	saved := s.Learned()
	after, _, _ := elasticFixture(t, 2, 1, 1)
	after.RestoreLearned(saved)
	require.Zero(t, after.placement.host.peaks["m"][8192])
	changed, _, _ := elasticFixture(t, 2, 1, 1)
	model := changed.placement.cfg.Models["m"]
	model.Request.Signature.Options = "another command"
	changed.placement.cfg.Models["m"] = model
	changed.RestoreLearned(saved)
	require.Empty(t, changed.placement.host.peaks)
}
