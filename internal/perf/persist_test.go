package perf

import (
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestController_HistorySurvivesARestart(t *testing.T) {
	controller := func() *Controller {
		c, err := NewController(config.PerformanceConfig{Every: time.Minute}, func(config.PerformanceConfig, config.MonitorConfig, *logmon.Monitor) (Monitor, error) {
			return nil, assert.AnError
		}, logmon.NewWriter(t.Output()))
		require.NoError(t, err)
		return c
	}
	now := time.Now()
	at := func(value float64, age time.Duration) []Metric {
		return []Metric{NewMetricAt(MetricGPUTemp, gpu0, value, UnitCelsius, now.Add(-age))}
	}

	before := controller()
	before.history.Push(at(40, 2*time.Hour))
	before.history.Push(at(50, 10*time.Minute))
	data, err := before.SaveHistory()
	require.NoError(t, err)

	after := controller()
	after.history.Push(at(60, 0))
	require.NoError(t, after.RestoreHistory(data))
	require.NoError(t, after.RestoreHistory(data), "a config reload restores again")

	history, err := after.History(t.Context())
	require.NoError(t, err)
	var values []float64
	for _, m := range history {
		values = append(values, m.Value())
		assert.Equal(t, gpu0, m.Device())
	}
	assert.Equal(t, []float64{50, 60}, values, "older than the window is dropped, nothing is repeated")

	assert.Error(t, controller().RestoreHistory([]byte("not a history")))
}
