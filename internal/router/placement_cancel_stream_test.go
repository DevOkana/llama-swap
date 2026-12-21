package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRouterPlacement_CancelStreamingReleasesOneSlot(t *testing.T) {
	started := make(chan int32, 4)
	disconnected := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			w.WriteHeader(http.StatusOK)
			return
		}
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: chunk\n\n"))
		w.(http.Flusher).Flush()
		started <- n
		if n == 1 {
			<-r.Context().Done()
			close(disconnected)
			return
		}
		<-release
	}))
	t.Cleanup(func() { close(release); upstream.Close() })
	f := newFakeLlamaServer(t)
	conf := placementConf(f, upstream.URL, config.ModelConfig{ConcurrencyLimit: 1, Placement: &config.ModelPlacement{SingleMiB: 8000}})
	router := newPlacementCapacity(t, conf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := servePlacementAsync(router, newRequestCtx(ctx, "m"))
	select {
	case n := <-started:
		require.Equal(t, int32(1), n)
	case <-time.After(5 * time.Second):
		t.Fatal("first request did not reach backend")
	}
	cancel()
	waitPlacementHTTP(t, first)
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("backend did not observe cancellation")
	}
	require.Eventually(t, func() bool {
		status, err := router.PlacementStatus(context.Background())
		return err == nil && len(status.Instances) == 1 && status.Instances[0].Active == 0
	}, 5*time.Second, 10*time.Millisecond)
	_ = servePlacementAsync(router, newRequest("m"))
	select {
	case n := <-started:
		require.Equal(t, int32(2), n)
	case <-time.After(5 * time.Second):
		t.Fatal("next request did not start")
	}
	status, err := router.PlacementStatus(context.Background())
	require.NoError(t, err)
	require.Len(t, status.Instances, 1)
	require.Equal(t, 1, status.Instances[0].Active)
	_ = servePlacementAsync(router, newRequest("m"))
	select {
	case n := <-started:
		t.Fatalf("request %d reached saturated backend", n)
	case <-time.After(250 * time.Millisecond):
	}
	status, err = router.PlacementStatus(context.Background())
	require.NoError(t, err)
	require.Len(t, status.Instances, 1)
	require.Equal(t, 1, status.Instances[0].Active)
}
