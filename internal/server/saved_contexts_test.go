package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mostlygeek/llama-swap/internal/router"
	"github.com/mostlygeek/llama-swap/internal/router/scheduler"
)

type savedContextsStub struct {
	manualStubRouter
	deleted []string
}

func (m *savedContextsStub) SavedContexts(_ context.Context, model string) (router.SavedContextsStatus, error) {
	if model != "m" {
		return router.SavedContextsStatus{}, scheduler.ErrContextsNotSaved
	}
	return router.SavedContextsStatus{Model: model, LimitBytes: 100, Slots: []scheduler.ContextSlot{}, Saved: []router.SavedContextFile{{Conversation: "00000000000000ff", Tokens: 7, Bytes: 9}}}, nil
}

func (m *savedContextsStub) DeleteSavedContext(_ context.Context, model, conversation string) error {
	if conversation != "00000000000000ff" {
		return router.ErrSavedContextNotFound
	}
	m.deleted = append(m.deleted, model+"/"+conversation)
	return nil
}

func (m *savedContextsStub) DeleteSavedContexts(_ context.Context, model string) error {
	m.deleted = append(m.deleted, model+"/all")
	return nil
}

func TestServer_SavedContextsAPI(t *testing.T) {
	stub := &savedContextsStub{}
	s := &Server{local: stub}
	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		s.handleAPISavedContexts(w, httptest.NewRequest(http.MethodGet, "/api/placement/contexts"+query, nil))
		return w
	}
	w := get("?model=m")
	require.Equal(t, http.StatusOK, w.Code)
	var status router.SavedContextsStatus
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &status))
	assert.Equal(t, 7, status.Saved[0].Tokens)
	assert.Equal(t, http.StatusNotFound, get("?model=off").Code)
	assert.Equal(t, http.StatusBadRequest, get("").Code)

	for body, code := range map[string]int{
		`{"model":"m"}`: http.StatusBadRequest,
		`{"model":"m","all":true,"conversation":"00000000000000ff"}`: http.StatusBadRequest,
		`{"all":true}`: http.StatusBadRequest,
		`{"model":"m","conversation":"0000000000000001"}`: http.StatusNotFound,
		`{"model":"m","conversation":"00000000000000ff"}`: http.StatusNoContent,
		`{"model":"m","all":true}`:                        http.StatusNoContent,
	} {
		w := httptest.NewRecorder()
		s.handleAPIDeleteSavedContexts(w, jsonRequest(http.MethodDelete, "/api/placement/contexts", body))
		assert.Equal(t, code, w.Code, body)
	}
	assert.ElementsMatch(t, []string{"m/00000000000000ff", "m/all"}, stub.deleted)

	off := httptest.NewRecorder()
	(&Server{local: &manualStubRouter{}}).handleAPISavedContexts(off, httptest.NewRequest(http.MethodGet, "/api/placement/contexts?model=m", nil))
	assert.Equal(t, http.StatusNotFound, off.Code)
}
