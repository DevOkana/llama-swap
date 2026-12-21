package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPlacement_EmbeddingAndControlClassification(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		inference    bool
	}{
		{http.MethodPost, "/v1/embeddings", true},
		{http.MethodPost, "/embeddings", true},
		{http.MethodGet, "/props", false},
		{http.MethodGet, "/health", false},
		{http.MethodGet, "/v1/models", false},
	} {
		got := placementInferenceRequest(httptest.NewRequest(tc.method, tc.path, nil))
		if got != tc.inference {
			t.Errorf("%s %s: got %v want %v", tc.method, tc.path, got, tc.inference)
		}
	}
}
