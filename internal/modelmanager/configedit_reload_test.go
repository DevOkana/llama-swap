package modelmanager

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A reload starts only when no request is left, and registration waits for the
// reload, so it must stop counting as a request first.
func TestRegister_DoesNotBlockItsOwnReload(t *testing.T) {
	m, _, models, _ := newTestManager(t, true, []string{"secret"})
	file := filepath.Join(models, "org", "repo", "m-Q4_K_M.gguf")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
	require.NoError(t, os.WriteFile(file, []byte("x"), 0o644))
	released := make(chan struct{})
	reload := m.reload
	m.reload = func() { <-released; reload() }

	req := RegisterRequest{Name: "new-model", Template: "p40", Dir: "cold", Repo: "org/repo", File: "m-Q4_K_M.gguf", Ctx: 8192}
	w := call(m, "POST", "/api/manager/register/preview", "secret", req, nil)
	require.Equal(t, http.StatusOK, w.Code, w.Body)
	var plan RegisterPlan
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &plan))
	req.ConfigSHA, req.PlanSHA = plan.ConfigSHA, plan.PlanSHA

	body, err := json.Marshal(req)
	require.NoError(t, err)
	r := httptest.NewRequest("POST", "/api/manager/register/apply", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Manager-Key", "secret")
	w = httptest.NewRecorder()
	m.ServeHTTP(w, r.WithContext(WithReloadRelease(context.Background(), func() { close(released) })))
	require.Equal(t, http.StatusOK, w.Code, w.Body)
}
