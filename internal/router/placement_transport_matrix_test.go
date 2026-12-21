package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRouterPlacement_NoRetryAfterUnknownTransportOutcome(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusOK)
			return
		}
		calls.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	defer upstream.Close()
	f := newFakeLlamaServer(t)
	conf := placementConf(f, upstream.URL, config.ModelConfig{ConcurrencyLimit: 1, Placement: &config.ModelPlacement{SingleMiB: 8000}})
	router := newPlacementCapacity(t, conf)
	code := waitCode(t, serveAsync(router, "m"), "transport failure")
	require.Equal(t, http.StatusBadGateway, code)
	require.Equal(t, int32(1), calls.Load(), "unknown execution outcome must not be retried")
}
