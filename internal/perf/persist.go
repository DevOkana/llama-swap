package perf

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"time"

	"github.com/mostlygeek/llama-swap/internal/ring"
)

type savedMetric struct {
	Name   string
	Device int // index in savedHistory.Devices
	Value  float64
	Unit   Unit
	Source string
	Time   time.Time
}

type savedHistory struct {
	Devices []Device
	Ticks   [][]savedMetric
}

// SaveHistory encodes the stored history for RestoreHistory.
func (c *Controller) SaveHistory() ([]byte, error) {
	c.mu.Lock()
	ticks := c.history.Slice()
	c.mu.Unlock()

	var saved savedHistory
	devices := make(map[Device]int)
	for _, tick := range ticks {
		out := make([]savedMetric, 0, len(tick))
		for _, m := range tick {
			index, ok := devices[m.Device()]
			if !ok {
				index = len(saved.Devices)
				devices[m.Device()] = index
				saved.Devices = append(saved.Devices, m.Device())
			}
			out = append(out, savedMetric{m.Name(), index, m.Value(), m.Unit(), m.Source(), m.Time()})
		}
		saved.Ticks = append(saved.Ticks, out)
	}

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := gob.NewEncoder(zw).Encode(saved); err != nil {
		return nil, fmt.Errorf("encode performance history: %w", err)
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("compress performance history: %w", err)
	}
	return buf.Bytes(), nil
}

// RestoreHistory puts history saved by an earlier process before what this one
// has read so far. Only the first call does anything: the Controller outlives
// config reloads, and its own history is newer than the saved one.
func (c *Controller) RestoreHistory(data []byte) error {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("open performance history: %w", err)
	}
	defer zr.Close()
	var saved savedHistory
	if err := gob.NewDecoder(zr).Decode(&saved); err != nil {
		return fmt.Errorf("decode performance history: %w", err)
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.restored {
		return nil
	}
	c.restored = true
	cutoff := time.Now().Add(-historyWindow)
	history := ring.NewBuffer[[]Metric](historyCapacity(c.conf.Every))
	for _, tick := range saved.Ticks {
		var metrics []Metric
		for _, m := range tick {
			if m.Device < 0 || m.Device >= len(saved.Devices) || m.Time.Before(cutoff) {
				continue
			}
			metrics = append(metrics, &sample{
				name: m.Name, device: saved.Devices[m.Device], value: m.Value,
				unit: m.Unit, source: m.Source, time: m.Time,
			})
		}
		if len(metrics) > 0 {
			history.Push(metrics)
		}
	}
	for _, tick := range c.history.Slice() {
		history.Push(tick)
	}
	c.history = history
	return nil
}
