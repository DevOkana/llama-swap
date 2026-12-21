package router

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRouterPlacement_VerifiedBackendSlots(t *testing.T) {
	for _, endpoint := range []string{"/health", "none"} {
		t.Run(endpoint, func(t *testing.T) {
			f := newFakeLlamaServer(t)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					fmt.Fprint(w, `{"data":[{"id":"m","owned_by":"llamacpp"}]}`)
				case "/props":
					fmt.Fprint(w, `{"total_slots":4}`)
				default:
					w.WriteHeader(http.StatusOK)
				}
			}))
			defer upstream.Close()
			conf := placementConf(f, upstream.URL, config.ModelConfig{CheckEndpoint: endpoint, ConcurrencyLimit: 10, Placement: &config.ModelPlacement{SingleMiB: 8000}})
			m := conf.Models["m"]
			m.Cmd += " -np 2"
			conf.Models["m"] = m
			router := newPlacementCapacity(t, conf)
			require.Equal(t, http.StatusOK, waitCode(t, serveAsync(router, "m"), "request"))
			require.Eventually(t, func() bool {
				status, err := router.PlacementStatus(context.Background())
				return err == nil && len(status.Instances) == 1 && status.Instances[0].Slots == 4 && status.Instances[0].SlotsSource == "backend"
			}, 5*time.Second, 10*time.Millisecond)
		})
	}
}
