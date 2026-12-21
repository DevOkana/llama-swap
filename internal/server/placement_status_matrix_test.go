package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
	"github.com/stretchr/testify/require"
)

func TestServer_PlacementStatusCapacityAndQueue(t *testing.T) {
	local := &manualStubRouter{stubRouter: newStubRouter([]string{"m"}, ""), status: scheduler.ManualPlacementStatus{
		Instances: []scheduler.ManualInstanceStatus{{Model: "m", ID: "m", State: scheduler.InstanceSaturated, Active: 2, Slots: 2, AdministrativeLimit: 10, SlotsSource: "backend"}},
		Requests:  []scheduler.ManualRequestStatus{{ID: "waiting", Model: "m", State: "pending", Reason: "compatible instance saturated"}},
	}}
	cfg := config.Config{Routing: config.RoutingConfig{Router: config.RouterConfig{Use: "capacity", Settings: config.RouterSettings{Capacity: &config.CapacityConfig{Placement: &config.PlacementConfig{}}}}}}
	s := newTestServerWithConfig(cfg, local, newStubRouter(nil, ""))
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/placement", nil))
	require.Equal(t, http.StatusOK, w.Code)
	var payload struct {
		Instances []struct {
			Slots  int    `json:"slots"`
			Limit  int    `json:"administrativeLimit"`
			Active int    `json:"active"`
			Source string `json:"slotsSource"`
			State  string `json:"state"`
		} `json:"instances"`
		Requests []struct {
			State  string `json:"state"`
			Reason string `json:"reason"`
		} `json:"requests"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &payload))
	require.Len(t, payload.Instances, 1)
	require.Len(t, payload.Requests, 1)
	require.Equal(t, 2, payload.Instances[0].Slots)
	require.Equal(t, 10, payload.Instances[0].Limit)
	require.Equal(t, 2, payload.Instances[0].Active)
	require.Equal(t, "backend", payload.Instances[0].Source)
	require.Equal(t, string(scheduler.InstanceSaturated), payload.Instances[0].State)
	require.Equal(t, "pending", payload.Requests[0].State)
	require.NotEmpty(t, payload.Requests[0].Reason)
}
