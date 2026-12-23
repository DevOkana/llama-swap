package scheduler

import (
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFIFOPlacement_LearnedTimesSurviveARestart(t *testing.T) {
	before, _, _ := elasticFixture(t, 2, 1, 1)
	before.observeReplicaLoad("m", 20*time.Second)
	before.observeReplicaService("m", "m", 4*time.Second)
	before.placement.reads["m"] = promptReads{ms: 100, tokens: 50, kept: 9, expected: 10}

	data, err := json.Marshal(before.Learned())
	require.NoError(t, err)
	var saved map[string]LearnedTimes
	require.NoError(t, json.Unmarshal(data, &saved))
	saved["gone"] = LearnedTimes{Loads: 1}

	after, _, _ := elasticFixture(t, 2, 1, 1)
	after.RestoreLearned(saved)
	assert.Equal(t, before.placement.timings, after.placement.timings)
	assert.Equal(t, before.placement.reads, after.placement.reads)

	measured, _, _ := elasticFixture(t, 2, 1, 1)
	measured.observeReplicaLoad("m", time.Second)
	measured.RestoreLearned(saved)
	assert.Equal(t, time.Second, measured.placement.timings["m"].load, "a new measurement wins")
}
