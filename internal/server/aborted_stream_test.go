package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mostlygeek/llama-swap/internal/chain"
	"github.com/mostlygeek/llama-swap/internal/config"
	"github.com/mostlygeek/llama-swap/internal/hint"
	"github.com/mostlygeek/llama-swap/internal/logmon"
	"github.com/mostlygeek/llama-swap/internal/process"
	"github.com/mostlygeek/llama-swap/internal/router"
	"github.com/stretchr/testify/require"
)

func TestServer_AbortedStream(t *testing.T) {
	for _, route := range []string{"local", "peer", "loading"} {
		t.Run(route, func(t *testing.T) { testAbortedStream(t, route) })
	}
}

func testAbortedStream(t *testing.T, route string) {
	usePeer := route == "peer"
	t.Helper()
	const events = "data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: {\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":3}}\n\ndata: {\"choices\":[]}\n\n"
	for _, tc := range []struct {
		name    string
		events  bool
		status  int
		message string
	}{
		{"client-headers", false, 499, "client disconnected during response"},
		{"client-events", true, 499, "client disconnected during response"},
		{"client-done", true, 200, ""},
		{"upstream", true, 502, "upstream disconnected during response"},
		{"complete", true, 200, ""},
		{"operator", true, 502, "request cancelled during response"},
	} {
		if route == "loading" && tc.name != "client-headers" && tc.name != "client-events" && tc.name != "client-done" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			releaseUpstream := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					w.WriteHeader(http.StatusOK)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				w.WriteHeader(200)
				if tc.events {
					io.WriteString(w, events)
				}
				if tc.name == "client-done" {
					io.WriteString(w, "data: [DONE]\n\n")
				}
				w.(http.Flusher).Flush()
				switch tc.name {
				case "complete":
					return
				case "upstream":
					panic(http.ErrAbortHandler)
				default:
					<-releaseUpstream
				}
			}))
			defer upstream.Close()
			defer close(releaseUpstream)
			u, _ := url.Parse(upstream.URL)
			cfg := config.Config{Peers: config.PeerDictionaryConfig{"peer": {Proxy: upstream.URL, ProxyURL: u, Models: []string{"m"}}}}
			logger := logmon.NewWriter(io.Discard)
			logger.SetLogLevel(logmon.LevelDebug)
			accessLog := logmon.NewWriter(io.Discard)
			var proxy http.Handler
			if usePeer {
				peer, err := router.NewPeer(cfg, logger)
				require.NoError(t, err)
				defer peer.Shutdown(0)
				proxy = peer
			} else {
				model := config.ModelConfig{
					Cmd: abortedStreamResponder(t), Proxy: upstream.URL,
					CheckEndpoint: "/health", HealthCheckTimeout: 10,
				}
				cfg = config.Config{Models: map[string]config.ModelConfig{"m": model}}
				if route == "loading" {
					enabled := true
					model.SendLoadingState = &enabled
					cfg.Models["m"] = model
					cfg.HealthCheckTimeout = 5
					cfg.Routing.Router.Settings.Groups = map[string]config.GroupConfig{"default": {Members: []string{"m"}}}
					group, err := router.NewGroup(cfg, logmon.NewGroup(io.Discard, true, true, true))
					require.NoError(t, err)
					defer group.Shutdown(2 * time.Second)
					proxy = group
				} else {
					p, err := process.New(context.Background(), "m", model, logger, logger)
					require.NoError(t, err)
					defer p.Stop(2 * time.Second)
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					go p.Run(5 * time.Second)
					require.NoError(t, p.WaitReady(ctx))
					proxy = p
				}
			}
			mm := newTestMetricsMonitor(t, logger, 10, 5)
			deadline, cancelDeadline := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancelDeadline()
			client, cancelClient := context.WithCancel(deadline)
			defer cancelClient()
			tracker := newInflightTracker()
			handler := chain.New(
				CreateRequestLogMiddleware(accessLog),
				CreateInflightMiddleware(tracker, cfg),
				CreateMetricsMiddleware(mm, cfg),
			).ThenFunc(func(w http.ResponseWriter, r *http.Request) {
				proxy.ServeHTTP(w, r)
				if tc.name == "complete" {
					cancelClient()
				}
			})
			req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","stream":true}`))
			req.Header.Set("Content-Type", "application/json")
			req = req.WithContext(context.WithValue(client, http.ServerContextKey, &http.Server{}))
			rec := &abortTestWriter{ResponseRecorder: httptest.NewRecorder(), onFlush: func() {
				if tc.name == "client-headers" || tc.name == "client-events" || tc.name == "client-done" {
					cancelClient()
				}
				if tc.name == "operator" {
					requests := tracker.Current().Requests
					if len(requests) != 1 || !tracker.Cancel(requests[0].ID) {
						t.Error("could not cancel tracked request")
						cancelClient()
					}
				}
			}}
			if tc.events {
				rec.waitFor = "data: {\"choices\":[]}\n\n"
			}
			if tc.name == "client-done" {
				rec.waitFor = "data: [DONE]\n\n"
			}
			if !usePeer || tc.name == "complete" {
				handler.ServeHTTP(rec, req)
			} else {
				require.PanicsWithValue(t, http.ErrAbortHandler, func() { handler.ServeHTTP(rec, req) })
			}
			if strings.HasPrefix(tc.name, "client-") {
				require.ErrorIs(t, client.Err(), context.Canceled)
			}
			entries := metricsEntries(t, mm)
			require.Len(t, entries, 1)
			require.Equal(t, tc.status, entries[0].RespStatusCode)
			require.Equal(t, tc.message, entries[0].ErrorMsg)
			require.Equal(t, 200, rec.Code)
			if tc.events {
				require.EqualValues(t, 3, entries[0].Tokens.OutputTokens)
			}
			require.Contains(t, string(accessLog.GetHistory()), fmt.Sprintf(" %d ", tc.status))
			if tc.status == 499 {
				require.False(t, entries[0].HasCapture)
			} else if tc.status == 502 {
				require.True(t, entries[0].HasCapture)
				capture := mm.getCaptureByID(entries[0].CaptureID)
				require.NotNil(t, capture)
				require.NotEmpty(t, capture.ReqBody)
				require.Empty(t, capture.RespBody)
			}
			if tc.name == "client-done" {
				require.True(t, entries[0].HasCapture)
				capture := mm.getCaptureByID(entries[0].CaptureID)
				require.NotNil(t, capture)
				require.Contains(t, string(capture.RespBody), "data: [DONE]")
			}
			if route == "loading" && tc.events {
				require.Contains(t, rec.Body.String(), "reasoning_content")
			}
			if tc.name == "upstream" {
				require.Contains(t, string(logger.GetHistory()), "upstream disconnected during response")
			} else {
				require.NotContains(t, string(logger.GetHistory()), "upstream disconnected during response")
			}
		})
	}
}

type abortTestWriter struct {
	*httptest.ResponseRecorder
	onFlush func()
	waitFor string
}

func (w *abortTestWriter) Flush() {
	w.ResponseRecorder.Flush()
	if strings.Contains(w.Body.String(), w.waitFor) {
		w.onFlush()
	}
}

func abortedStreamResponder(t *testing.T) string {
	t.Helper()
	name := fmt.Sprintf("simple-responder_%s_%s", runtime.GOOS, runtime.GOARCH)
	if runtime.GOOS == "windows" {
		name = "simple-responder.exe"
	}
	binary, err := filepath.Abs(filepath.Join("..", "..", "build", name))
	require.NoError(t, err)
	if _, err := os.Stat(binary); os.IsNotExist(err) {
		t.Skip("run make simple-responder to test real processes")
	}
	return fmt.Sprintf("%q -port 0 -silent", binary)
}

func TestMetricsMonitor_CompletedClientAbort(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		want             int
	}{
		{"chat", "/v1/chat/completions", "data: [DONE]\n\n", 200},
		{"completions", "/v1/completions", "data: [DONE]\n\n", 200},
		{"anthropic", "/v1/messages", "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n", 200},
		{"responses", "/v1/responses", "event: response.completed\ndata: {\"type\":\"response.completed\"}\n\n", 200},
		{"incomplete", "/v1/chat/completions", "data: [DONE]\n", 499},
		{"tokens-only", "/v1/chat/completions", "data: {\"usage\":{\"completion_tokens\":3}}\n\n", 499},
		{"wrong-protocol", "/v1/messages", "data: [DONE]\n\n", 499},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mm := newTestMetricsMonitor(t, logmon.NewWriter(io.Discard), 10, 5)
			r := httptest.NewRequest(http.MethodPost, tc.path, nil)
			access := &statusRecorder{ResponseWriter: httptest.NewRecorder(), status: 200}
			copier := newBodyCopier(access)
			copier.Header().Set("Content-Type", "text/event-stream")
			copier.Write([]byte(tc.body))
			copier.MarkResponseAbort(499, "client disconnected during response")
			mm.record("m", hint.TaskChat, r, copier, captureAll, []byte("request"), nil)
			entries := metricsEntries(t, mm)
			require.Len(t, entries, 1)
			require.Equal(t, tc.want, entries[0].RespStatusCode)
			require.Equal(t, tc.want, access.status)
			if tc.want == 200 {
				require.Empty(t, entries[0].ErrorMsg)
			}
		})
	}
}
